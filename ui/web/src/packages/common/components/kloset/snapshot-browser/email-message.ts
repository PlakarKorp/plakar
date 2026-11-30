import type { Address } from "postal-mime";

export type EmailAddress = { name: string; address: string };

export type EmailAttachment = {
  filename: string;
  mimeType: string;
  content: Uint8Array<ArrayBuffer>;
};

export type ParsedEmail = {
  subject: string;
  from?: EmailAddress;
  to: EmailAddress[];
  cc: EmailAddress[];
  date?: Date;
  messageId?: string;
  html?: string;
  hasRemoteContent: boolean;
  text?: string;
  attachments: EmailAttachment[];
  // The raw message, decoded only when the Source view asks for it. Exchange
  // items have no readable source.
  bytes?: ArrayBuffer;
  flags?: EmailFlags;
  // Extra facts shown under the recipients, such as when and where a meeting
  // takes place.
  details?: { label: string; value: string }[];
};

type EmailFlags = { read: boolean; flagged: boolean };

type EmbeddablePart = {
  contentId?: string;
  mimeType: string;
  content: ArrayBuffer | Uint8Array | string;
};

function toAddress(a: Address): EmailAddress {
  return a.group ? a.group[0] : { name: a.name, address: a.address };
}

function flatten(addresses: Address[] = []): EmailAddress[] {
  return addresses.flatMap((a) => (a.group ? a.group : [toAddress(a)]));
}

function toBase64(bytes: Uint8Array) {
  let binary = "";
  for (let i = 0; i < bytes.length; i += 0x8000) {
    binary += String.fromCharCode(...bytes.subarray(i, i + 0x8000));
  }
  return btoa(binary);
}

function contentId(part: EmbeddablePart) {
  return part.contentId?.replace(/^<|>$/g, "").toLowerCase();
}

// cid: URLs are percent-encoded (RFC 2392), Content-IDs are not.
function decodeCid(id: string) {
  try {
    return decodeURIComponent(id).toLowerCase();
  } catch {
    return id.toLowerCase();
  }
}

// Only embedded resources (src, background, url()) are inlined: a link to a
// part stays a link, and the part stays in the attachment list.
const EMBEDDED_CID =
  /(\b(?:src|background)\s*=\s*["']?\s*|url\(\s*["']?\s*)cid:([^"'\s)>]+)/gi;

// Replaces each embedded cid: reference with the part it names, as a data:
// URL, and tells which parts were used that way.
function inlineParts<T extends EmbeddablePart>(html: string, parts: T[]) {
  const byId = new Map(parts.map((part) => [contentId(part), part]));
  const urls = new Map<T, string>();
  const inlined = html.replace(
    EMBEDDED_CID,
    (ref, prefix: string, id: string) => {
      const part = byId.get(decodeCid(id));
      if (!part) {
        return ref;
      }
      const content = new Uint8Array(part.content as ArrayBuffer);
      const url =
        urls.get(part) ?? `data:${part.mimeType};base64,${toBase64(content)}`;
      urls.set(part, url);
      return prefix + url;
    }
  );
  return { html: inlined, used: new Set(urls.keys()) };
}

const ABSOLUTE_REMOTE = /^(?:https?:)?\/\//i;
const HAS_SCHEME_OR_FRAGMENT = /^(?:[a-z][a-z0-9+.-]*:|#)/i;
const CSS_URL = /url\(\s*(["']?)(.*?)\1\s*\)/gi;
const CSS_STRING = /(["'])(.*?)\1/g;

// The URLs of a style: url(…), and the plain strings that image-set(…) and
// @import take. A plain string counts only when absolute: it may be a font
// name.
function cssUrls(css: string) {
  return [
    ...Array.from(css.matchAll(CSS_URL), (match) => match[2]),
    ...Array.from(css.matchAll(CSS_STRING), (match) => match[2]).filter(
      (value) => ABSOLUTE_REMOTE.test(value.trim())
    ),
  ];
}

// Tells whether the body loads anything from the network once remote content
// is allowed. It reads the parsed document rather than the markup, so values
// come entity-decoded: url(&quot;https://…&quot;) as Outlook writes it counts.
function hasRemoteContent(html: string) {
  const doc = new DOMParser().parseFromString(html, "text/html");
  const base = doc.querySelector("base[href]")?.getAttribute("href")?.trim();
  const remoteBase = !!base && ABSOLUTE_REMOTE.test(base);

  const isRemote = (url: string) => {
    const value = url.trim();
    if (ABSOLUTE_REMOTE.test(value)) {
      return true;
    }
    // A relative URL resolves against the <base href> of the message.
    return remoteBase && value !== "" && !HAS_SCHEME_OR_FRAGMENT.test(value);
  };

  const urls: string[] = [];
  for (const element of doc.querySelectorAll("*")) {
    for (const name of ["src", "background", "poster"]) {
      const value = element.getAttribute(name);
      if (value) urls.push(value);
    }
    const srcset = element.getAttribute("srcset");
    if (srcset) {
      urls.push(
        ...srcset
          .split(",")
          .map((candidate) => candidate.trim().split(/\s+/)[0])
      );
    }
    if (["link", "image", "use"].includes(element.localName)) {
      for (const name of ["href", "xlink:href"]) {
        const value = element.getAttribute(name);
        if (value) urls.push(value);
      }
    }
    const style = element.getAttribute("style");
    if (style) urls.push(...cssUrls(style));
  }
  for (const style of doc.querySelectorAll("style")) {
    urls.push(...cssUrls(style.textContent ?? ""));
  }
  return urls.some(isRemote);
}

// Inlines the parts that the HTML body embeds, and keeps the others as
// attachments.
export function embedParts<T extends EmbeddablePart>(
  rawHtml: string | undefined,
  parts: T[]
) {
  const { html, used } = rawHtml?.trim()
    ? inlineParts(rawHtml, parts)
    : { html: undefined, used: new Set<T>() };
  return {
    html,
    hasRemoteContent: !!html && hasRemoteContent(html),
    attachments: parts.filter((part) => !used.has(part)),
  };
}

export async function parseEmail(
  bytes: ArrayBuffer,
  fileName: string
): Promise<ParsedEmail> {
  // Loaded on the first email opened, not with the explorer.
  const { default: PostalMime } = await import("postal-mime");
  const email = await PostalMime.parse(bytes);

  const body = embedParts(email.html, email.attachments);
  const date = email.date ? new Date(email.date) : undefined;
  return {
    subject: email.subject ?? "",
    from: email.from && toAddress(email.from),
    to: flatten(email.to),
    cc: flatten(email.cc),
    date: date && !isNaN(date.getTime()) ? date : undefined,
    messageId: email.messageId,
    html: body.html,
    hasRemoteContent: body.hasRemoteContent,
    text: email.text?.trim() ? email.text : undefined,
    attachments: body.attachments.map((part) => ({
      filename: part.filename ?? "attachment",
      mimeType: part.mimeType,
      content: new Uint8Array(part.content as ArrayBuffer),
    })),
    bytes,
    flags: emailFlags(fileName),
  };
}

// The Microsoft 365 integration names a message "<16 hex>.eml" and appends
// its flags only when one is set: "01bca9cde77e7388,RF.eml" is read and
// flagged. Other .eml names carry no flags.
const O365_MESSAGE = /^[0-9a-f]{16}(?:,([A-Z]*))?\.eml$/i;

function emailFlags(fileName: string): EmailFlags | undefined {
  const match = fileName.match(O365_MESSAGE);
  if (!match) {
    return undefined;
  }
  const flags = (match[1] ?? "").toUpperCase();
  return { read: flags.includes("R"), flagged: flags.includes("F") };
}

// The frame runs no script, so the CSP is what keeps remote images, fonts and
// styles (tracking pixels) from loading until the user asks for them.
export function bodyDocument(
  html: string,
  { remoteContent }: { remoteContent: boolean }
) {
  const remote = remoteContent ? " https: http:" : "";
  const csp = `default-src 'none'; img-src data:${remote}; style-src 'unsafe-inline'${remote}; font-src data:${remote};`;
  return `<!doctype html><meta charset="utf-8"><meta http-equiv="Content-Security-Policy" content="${csp}"><meta name="referrer" content="no-referrer"><base target="_blank"><style>body{margin:16px;font-family:system-ui,sans-serif;overflow-wrap:anywhere}img{max-width:100%;height:auto}</style>${html}`;
}
