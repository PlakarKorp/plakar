const TEXT_APPLICATION_TYPES = [
  "application/xml",
  "application/javascript",
  "application/x-yaml",
  "application/yaml",
  "application/toml",
];

// The Microsoft 365 integration saves Exchange items as .fts files, which
// kloset stores as application/octet-stream. The UI gives them this type.
export const EXCHANGE_ITEM_TYPE = "application/x-ms-exchange-item";

// kloset types a mail by its first header line: one that starts with
// MIME-Version: or an X- header is stored as text/plain. The name says it is
// a mail.
export function withMailType(name: string, contentType: string) {
  const isBinary =
    contentType === "" || contentType.startsWith("application/octet-stream");
  if (isBinary && /\.fts$/i.test(name)) {
    return EXCHANGE_ITEM_TYPE;
  }
  if (
    (isBinary || contentType.startsWith("text/plain")) &&
    /\.eml$/i.test(name)
  ) {
    return "message/rfc822";
  }
  return contentType;
}

export function ContentType(value: string) {
  // Drop the parameters ("; charset=utf-8") and match on the media type
  // alone: a substring match sent application/x-iso9660-image to the image
  // viewer.
  const mime = value.split(";")[0].trim();
  if (mime.startsWith("text/")) {
    return { resolved: "text", raw: value } as const;
  } else if (
    mime === "application/json" ||
    mime === "application/x-ndjson" ||
    mime.endsWith("+json")
  ) {
    return { resolved: "json", raw: value } as const;
  } else if (mime.startsWith("image/")) {
    return { resolved: "image", raw: value } as const;
  } else if (mime === "application/pdf") {
    return { resolved: "pdf", raw: value } as const;
  } else if (mime.startsWith("video/")) {
    return { resolved: "video", raw: value } as const;
  } else if (mime.startsWith("audio/")) {
    return { resolved: "audio", raw: value } as const;
  } else if (TEXT_APPLICATION_TYPES.includes(mime)) {
    return { resolved: "text", raw: value } as const;
  } else if (mime === "message/rfc822" || mime === EXCHANGE_ITEM_TYPE) {
    return { resolved: "email", raw: value } as const;
  }
  return { resolved: "unknown", raw: value } as const;
}
