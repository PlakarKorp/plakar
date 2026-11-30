// Reads the Exchange items that the Microsoft 365 integration saves as .fts
// files. Such a file wraps a FastTransfer stream (MS-OXCFXICS) in frames that
// Microsoft does not document: each frame is a u32 type, a u32 length and
// the payload. Type 1 holds a version, type 4 an unknown constant, and the
// type 2 payloads, joined, form the stream. A frame edge can split a value.

type PropertyValue =
  | number
  | bigint
  | boolean
  | string
  | Date
  | Uint8Array<ArrayBuffer>
  | PropertyValue[];

// Tagged properties are keyed by their id (0x0037 for the subject), named
// properties by "<property set GUID, as stored>:<lid or name>".
export type Properties = Map<number | string, PropertyValue>;

export type FastTransferItem = {
  properties: Properties;
  recipients: Properties[];
  attachments: Properties[];
};

const VERSION_FRAME = 1;
const STREAM_FRAME = 2;
const KNOWN_FRAMES = new Set([VERSION_FRAME, 4, STREAM_FRAME]);
const SUPPORTED_VERSION = "0000000001000000";

const START_MESSAGE = 0x400c0003;
const END_MESSAGE = 0x400d0003;
const START_RECIPIENT = 0x40030003;
const END_RECIPIENT = 0x40040003;
const NEW_ATTACHMENT = 0x40000003;
const END_ATTACHMENT = 0x400e0003;
const START_EMBEDDED = 0x40010003;
const END_EMBEDDED = 0x40020003;
const MARKERS = new Set([
  START_MESSAGE,
  END_MESSAGE,
  START_RECIPIENT,
  END_RECIPIENT,
  NEW_ATTACHMENT,
  END_ATTACHMENT,
  START_EMBEDDED,
  END_EMBEDDED,
]);

const UNICODE = 0x001f;
const STRING8 = 0x001e;
const MULTIPLE = 0x1000;
const CODE_PAGE = 0x8000;

// Windows code pages as TextDecoder labels.
const CODE_PAGE_LABELS: Record<number, string> = {
  932: "shift_jis",
  936: "gbk",
  949: "euc-kr",
  950: "big5",
  1200: "utf-16le",
  1201: "utf-16be",
  20127: "us-ascii",
  20866: "koi8-r",
  21866: "koi8-u",
  50220: "iso-2022-jp",
  51932: "euc-jp",
  54936: "gb18030",
  65001: "utf-8",
};

export function decodeText(bytes: Uint8Array, codePage: number) {
  const label =
    CODE_PAGE_LABELS[codePage] ??
    (codePage >= 28591 && codePage <= 28606
      ? `iso-8859-${codePage - 28590}`
      : `windows-${codePage}`);
  try {
    return new TextDecoder(label).decode(bytes);
  } catch {
    return new TextDecoder().decode(bytes);
  }
}

const toHex = (bytes: Uint8Array) =>
  Array.from(bytes, (b) => b.toString(16).padStart(2, "0")).join("");

function joinStream(file: ArrayBuffer) {
  const view = new DataView(file);
  const chunks: Uint8Array<ArrayBuffer>[] = [];
  let version: string | undefined;
  for (let offset = 0; offset < file.byteLength;) {
    if (offset + 8 > file.byteLength) {
      throw new Error("truncated frame header");
    }
    const type = view.getUint32(offset, true);
    const length = view.getUint32(offset + 4, true);
    offset += 8;
    if (offset + length > file.byteLength) {
      throw new Error("truncated frame");
    }
    if (!KNOWN_FRAMES.has(type)) {
      throw new Error(`unknown frame type ${type}`);
    }
    const payload = new Uint8Array(file, offset, length);
    if (type === VERSION_FRAME) {
      version = toHex(payload);
    } else if (type === STREAM_FRAME) {
      chunks.push(payload);
    }
    offset += length;
  }
  if (version !== SUPPORTED_VERSION) {
    throw new Error(`unsupported version ${version ?? "none"}`);
  }
  if (chunks.length === 1) {
    return chunks[0];
  }
  const stream = new Uint8Array(chunks.reduce((n, c) => n + c.length, 0));
  let offset = 0;
  for (const chunk of chunks) {
    stream.set(chunk, offset);
    offset += chunk.length;
  }
  return stream;
}

class Reader {
  private bytes: Uint8Array<ArrayBuffer>;
  private view: DataView;
  offset = 0;

  constructor(bytes: Uint8Array<ArrayBuffer>) {
    this.bytes = bytes;
    this.view = new DataView(bytes.buffer, bytes.byteOffset, bytes.byteLength);
  }

  get done() {
    return this.offset >= this.bytes.length;
  }

  // Moves past n bytes and returns where they start.
  private advance(n: number) {
    if (this.offset + n > this.bytes.length) {
      throw new Error(`truncated value at ${this.offset}`);
    }
    this.offset += n;
    return this.offset - n;
  }

  peekU32() {
    this.advance(4);
    this.offset -= 4;
    return this.view.getUint32(this.offset, true);
  }

  u32() {
    return this.view.getUint32(this.advance(4), true);
  }

  take(n: number) {
    const at = this.advance(n);
    return this.bytes.subarray(at, at + n);
  }

  utf16z() {
    const start = this.offset;
    let at = this.advance(2);
    while (this.view.getUint16(at, true) !== 0) {
      at = this.advance(2);
    }
    return decodeText(this.bytes.subarray(start, at), 1200);
  }

  // A string value ends with its terminator: drop it before decoding.
  private string(codePage: number) {
    const value = this.take(this.u32());
    const unit = codePage === 1200 || codePage === 1201 ? 2 : 1;
    let end = value.length;
    while (end >= unit && value.subarray(end - unit, end).every((b) => !b)) {
      end -= unit;
    }
    return decodeText(value.subarray(0, end), codePage);
  }

  value(type: number): PropertyValue {
    switch (type) {
      case 0x0002: // PtypInteger16
        return this.view.getInt16(this.advance(2), true);
      case 0x0003: // PtypInteger32
      case 0x000a: // PtypErrorCode
        return this.view.getInt32(this.advance(4), true);
      case 0x0004: // PtypFloating32
        return this.view.getFloat32(this.advance(4), true);
      case 0x0005: // PtypFloating64
      case 0x0007: // PtypFloatingTime
        return this.view.getFloat64(this.advance(8), true);
      case 0x0006: // PtypCurrency
      case 0x0014: // PtypInteger64
        return this.view.getBigInt64(this.advance(8), true);
      case 0x000b: // PtypBoolean, two bytes in a FastTransfer stream
        return this.view.getUint16(this.advance(2), true) !== 0;
      case 0x0040: {
        // PtypTime, a FILETIME: 100 ns intervals since 1601-01-01.
        const ticks = this.view.getBigUint64(this.advance(8), true);
        return new Date(Number(ticks / 10_000n) - 11_644_473_600_000);
      }
      case 0x0048: // PtypGuid
        return this.take(16);
      case 0x000d: // PtypObject
      case 0x00fb: // PtypServerId
      case 0x0102: // PtypBinary
        return this.take(this.u32());
      case UNICODE:
        return this.string(1200);
      case STRING8:
        return this.string(65001);
    }
    if (type & CODE_PAGE) {
      return this.string(type & 0x7fff);
    }
    throw new Error(
      `unknown property type 0x${type.toString(16)} at ${this.offset}`
    );
  }
}

function readProperty(reader: Reader, tag: number, properties: Properties) {
  const type = tag & 0xffff;
  const id = tag >>> 16;
  let key: number | string = id;
  if (id >= 0x8000) {
    const set = toHex(reader.take(16));
    const kind = reader.take(1)[0];
    key = `${set}:${kind === 0 ? reader.u32() : reader.utf16z()}`;
  }
  // 0x1000 marks a multi-valued property, but it is also a bit of some code
  // pages: a koi8-r (20866) string has the type 0xd182.
  const isCodePage = type & CODE_PAGE && CODE_PAGE_LABELS[type & 0x7fff];
  if (type & MULTIPLE && !isCodePage) {
    const values: PropertyValue[] = [];
    for (let count = reader.u32(); count > 0; count--) {
      values.push(reader.value(type & ~MULTIPLE));
    }
    properties.set(key, values);
  } else {
    properties.set(key, reader.value(type));
  }
}

// Reads properties up to the next marker, which it leaves unread. Besides
// the leading list, meta-properties such as PidTagFXDelProp may sit between
// the recipients and the attachments.
function readProperties(reader: Reader, properties: Properties = new Map()) {
  while (!reader.done && !MARKERS.has(reader.peekU32())) {
    readProperty(reader, reader.u32(), properties);
  }
  return properties;
}

function expect(reader: Reader, marker: number) {
  if (reader.u32() !== marker) {
    throw new Error(`missing marker at ${reader.offset - 4}`);
  }
}

function readItem(reader: Reader, end?: number): FastTransferItem {
  const item: FastTransferItem = {
    properties: new Map(),
    recipients: [],
    attachments: [],
  };
  for (;;) {
    readProperties(reader, item.properties);
    if (reader.done || reader.peekU32() === end) {
      break;
    }
    const marker = reader.u32();
    if (marker === START_RECIPIENT) {
      item.recipients.push(readProperties(reader));
      expect(reader, END_RECIPIENT);
    } else if (marker === NEW_ATTACHMENT) {
      const attachment = readProperties(reader);
      if (reader.peekU32() === START_EMBEDDED) {
        // Read to move past it: the viewer does not show embedded messages.
        reader.u32();
        readItem(reader, END_EMBEDDED);
        expect(reader, END_EMBEDDED);
        readProperties(reader, attachment);
      }
      expect(reader, END_ATTACHMENT);
      item.attachments.push(attachment);
    } else if (marker !== START_MESSAGE && marker !== END_MESSAGE) {
      throw new Error(`unexpected marker at ${reader.offset - 4}`);
    }
  }
  if (end !== undefined && reader.done) {
    throw new Error("truncated embedded message");
  }
  return item;
}

export function parseFastTransfer(file: ArrayBuffer): FastTransferItem {
  return readItem(new Reader(joinStream(file)));
}
