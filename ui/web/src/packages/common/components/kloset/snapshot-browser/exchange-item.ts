import {
  type EmailAddress,
  embedParts,
  type ParsedEmail,
} from "./email-message";
import {
  decodeText,
  type FastTransferItem,
  parseFastTransfer,
  type Properties,
} from "./fast-transfer";

export type ExchangeItem = { kind: "email"; email: ParsedEmail };

// MAPI property ids (MS-OXPROPS).
const SUBJECT = 0x0037;
const CLIENT_SUBMIT_TIME = 0x0039;
const SENDER_NAME = 0x0c1a;
const SENDER_ADDRESS_TYPE = 0x0c1e;
const SENDER_ADDRESS = 0x0c1f;
const SENDER_SMTP = 0x5d01;
const DELIVERY_TIME = 0x0e06;
const MESSAGE_FLAGS = 0x0e07;
const BODY = 0x1000;
const HTML = 0x1013;
const INTERNET_MESSAGE_ID = 0x1035;
const FLAG_STATUS = 0x1090;
const INTERNET_CODE_PAGE = 0x3fde;
const RECIPIENT_TYPE = 0x0c15;
const DISPLAY_NAME = 0x3001;
const ADDRESS_TYPE = 0x3002;
const ADDRESS = 0x3003;
const SMTP_ADDRESS = 0x39fe;
const ATTACH_DATA = 0x3701;
const ATTACH_FILENAME = 0x3704;
const ATTACH_LONG_FILENAME = 0x3707;
const ATTACH_MIME_TYPE = 0x370e;
const ATTACH_CONTENT_ID = 0x3712;

const MESSAGE_READ = 0x1;
const FLAGGED = 2;
const TO = 1;
const CC = 2;

// Named properties: property set GUID as stored, then the lid.
const APPOINTMENT_SET = "0220060000000000c000000000000046";
const APPOINTMENT_START = `${APPOINTMENT_SET}:${0x820d}`;
const APPOINTMENT_END = `${APPOINTMENT_SET}:${0x820e}`;
const LOCATION = `${APPOINTMENT_SET}:${0x8208}`;

type Key = number | string;

function text(properties: Properties, key: Key) {
  const value = properties.get(key);
  return typeof value === "string" && value.trim() ? value : undefined;
}

function number(properties: Properties, key: Key) {
  const value = properties.get(key);
  return typeof value === "number" ? value : undefined;
}

function date(properties: Properties, key: Key) {
  const value = properties.get(key);
  return value instanceof Date && !isNaN(value.getTime()) ? value : undefined;
}

function bytes(properties: Properties, key: Key) {
  const value = properties.get(key);
  return value instanceof Uint8Array ? value : undefined;
}

// The SMTP address, or the plain address when its type is SMTP.
function smtp(properties: Properties, smtpKey: Key, typeKey: Key, key: Key) {
  return (
    text(properties, smtpKey) ??
    (text(properties, typeKey)?.toUpperCase() === "SMTP"
      ? text(properties, key)
      : undefined)
  );
}

// An Exchange-only address (/O=EXCHANGELABS/...) means nothing to the user:
// show the name alone then.
function address(name: string | undefined, smtp: string | undefined) {
  return smtp
    ? { name: name ?? "", address: smtp }
    : { name: "", address: name ?? "" };
}

function recipients(list: Properties[], type: number): EmailAddress[] {
  return (
    list
      // The high bits of the type are flags (resend, P1).
      .filter(
        (recipient) =>
          ((number(recipient, RECIPIENT_TYPE) ?? 0) & 0xff) === type
      )
      .map((recipient) =>
        address(
          text(recipient, DISPLAY_NAME),
          smtp(recipient, SMTP_ADDRESS, ADDRESS_TYPE, ADDRESS)
        )
      )
      .filter((recipient) => recipient.address)
  );
}

// When and where a meeting takes place. Only appointments and meeting
// requests carry these properties.
function details(properties: Properties) {
  const start = date(properties, APPOINTMENT_START);
  const end = date(properties, APPOINTMENT_END);
  const location = text(properties, LOCATION);
  return [
    start && {
      label: "When",
      value: end
        ? `${start.toLocaleString()} – ${end.toLocaleString()}`
        : start.toLocaleString(),
    },
    location && { label: "Where", value: location },
  ].filter((detail) => !!detail);
}

function toEmail({
  properties,
  recipients: recipientList,
  attachments,
}: FastTransferItem): ParsedEmail {
  const html = bytes(properties, HTML);
  const parts = attachments.flatMap((attachment) => {
    // An embedded message has no data to download.
    const content = bytes(attachment, ATTACH_DATA);
    return content
      ? [
          {
            filename:
              text(attachment, ATTACH_LONG_FILENAME) ??
              text(attachment, ATTACH_FILENAME) ??
              text(attachment, DISPLAY_NAME) ??
              "attachment",
            mimeType:
              text(attachment, ATTACH_MIME_TYPE) ?? "application/octet-stream",
            contentId: text(attachment, ATTACH_CONTENT_ID),
            content,
          },
        ]
      : [];
  });
  const body = embedParts(
    html && decodeText(html, number(properties, INTERNET_CODE_PAGE) ?? 65001),
    parts
  );
  const messageFlags = number(properties, MESSAGE_FLAGS);
  const from = address(
    text(properties, SENDER_NAME),
    smtp(properties, SENDER_SMTP, SENDER_ADDRESS_TYPE, SENDER_ADDRESS)
  );
  return {
    subject: text(properties, SUBJECT) ?? "",
    // A note has no sender.
    from: from.address ? from : undefined,
    to: recipients(recipientList, TO),
    cc: recipients(recipientList, CC),
    date:
      date(properties, DELIVERY_TIME) ?? date(properties, CLIENT_SUBMIT_TIME),
    messageId: text(properties, INTERNET_MESSAGE_ID),
    html: body.html,
    hasRemoteContent: body.hasRemoteContent,
    text: text(properties, BODY),
    // A copy, so that the cache does not keep the whole file for them.
    attachments: body.attachments.map(({ filename, mimeType, content }) => ({
      filename,
      mimeType,
      content: content.slice(),
    })),
    flags:
      messageFlags === undefined
        ? undefined
        : {
            read: (messageFlags & MESSAGE_READ) !== 0,
            flagged: number(properties, FLAG_STATUS) === FLAGGED,
          },
    details: details(properties),
  };
}

export function parseExchangeItem(file: ArrayBuffer): ExchangeItem {
  return { kind: "email", email: toEmail(parseFastTransfer(file)) };
}
