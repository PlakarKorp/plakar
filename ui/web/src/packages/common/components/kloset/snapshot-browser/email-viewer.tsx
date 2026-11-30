import {
  Alert,
  Avatar,
  Button,
  DescriptionList,
  Disclosure,
  Icon,
  SegmentedControl,
  Spinner,
  Tag,
  Typography,
} from "@plakar-ui/ui/components";
import { useQuery } from "@tanstack/react-query";
import clsx from "clsx";
import { useEffect, useMemo, useState } from "react";

import { EXCHANGE_ITEM_TYPE, Size } from "@plakar-ui/common/api/enrich";
import { readSnapshotFile } from "@plakar-ui/common/api/kloset";
import { triggerBlobDownload } from "@plakar-ui/common/utils";

import {
  bodyDocument,
  EmailAddress,
  EmailAttachment,
  parseEmail,
  ParsedEmail,
} from "./email-message";
import type { ExchangeItem, ParsedContact } from "./exchange-item";

type EmailViewerProps = {
  variant: "panel" | "stage";
  name: string;
  contentType: string;
  url: string;
  onError: () => void;
  onExpand?: () => void;
};

type BodyView = "html" | "text" | "source";

const PANEL_RECIPIENTS = 2;

async function parseItem(
  bytes: ArrayBuffer,
  contentType: string,
  name: string
): Promise<ExchangeItem> {
  if (contentType === EXCHANGE_ITEM_TYPE) {
    // Loaded on the first Exchange item opened, not with the explorer.
    const { parseExchangeItem } = await import("./exchange-item");
    return parseExchangeItem(bytes);
  }
  return { kind: "email", email: await parseEmail(bytes, name) };
}

function OpenInViewerButton({ onExpand }: { onExpand: () => void }) {
  return (
    <Button
      size="xs"
      variant="tertiary"
      leftIcon="arrow-up-right"
      onPress={onExpand}
    >
      Open in viewer
    </Button>
  );
}

export function EmailViewer({
  variant,
  name,
  contentType,
  url,
  onError,
  onExpand,
}: EmailViewerProps) {
  const { data: item, isError } = useQuery({
    queryKey: ["email", url],
    queryFn: async ({ signal }) =>
      parseItem(await readSnapshotFile(url, signal), contentType, name),
    staleTime: Infinity,
    // A parse error fails again, so retrying only downloads the file again.
    retry: false,
    // A parsed message holds its attachments in memory. Keep it long enough
    // for the panel to lightbox switch, not for every message browsed.
    gcTime: 30_000,
  });
  useEffect(() => {
    if (isError) onError();
  }, [isError, onError]);

  if (!item) {
    return <Spinner />;
  }
  if (item.kind === "contact") {
    return (
      <ContactCard
        variant={variant}
        contact={item.contact}
        onExpand={onExpand}
      />
    );
  }
  // Keyed so that the view and "Load images" reset on the next message.
  return (
    <EmailMessage
      key={url}
      variant={variant}
      email={item.email}
      onExpand={onExpand}
    />
  );
}

function ContactCard({
  variant,
  contact,
  onExpand,
}: {
  variant: EmailViewerProps["variant"];
  contact: ParsedContact;
  onExpand?: () => void;
}) {
  const isStage = variant === "stage";
  const name = contact.name || "(no name)";
  return (
    <div
      className={clsx(
        "flex min-h-0 flex-1 flex-col overflow-auto",
        isStage ? "gap-4 p-6" : "gap-3 p-4"
      )}
    >
      <header className="flex flex-wrap items-center gap-3">
        <Avatar text={name} size={isStage ? "md" : "sm"} />
        <Typography
          variant="heading"
          size={isStage ? "lg" : "md"}
          weight="semibold"
          className="min-w-0 flex-1 break-words"
        >
          {name}
        </Typography>
        {!isStage && onExpand && <OpenInViewerButton onExpand={onExpand} />}
      </header>
      {contact.fields.length > 0 && (
        <DescriptionList direction="row" singleColumn size="xs">
          {contact.fields.map((field, i) => (
            <DescriptionList.Item
              key={i}
              title={field.label}
              description={field.value}
            />
          ))}
        </DescriptionList>
      )}
      {contact.notes && (
        <pre className="border-secondary rounded-md border p-4 text-xs whitespace-pre-wrap">
          {contact.notes}
        </pre>
      )}
    </div>
  );
}

function EmailMessage({
  variant,
  email,
  onExpand,
}: {
  variant: EmailViewerProps["variant"];
  email: ParsedEmail;
  onExpand?: () => void;
}) {
  const isStage = variant === "stage";
  const views = [
    email.html && { id: "html", label: isStage ? "Rendered" : "HTML" },
    // A message with no body keeps a tab, so Source stays reachable.
    (email.text || !email.html) && { id: "text", label: "Plain text" },
    isStage && email.bytes && { id: "source", label: "Source" },
  ].filter((view) => !!view);
  const [view, setView] = useState<BodyView>(email.html ? "html" : "text");
  const [remoteContent, setRemoteContent] = useState(false);
  const showRemoteNotice =
    view === "html" && !remoteContent && email.hasRemoteContent;

  return (
    <div
      className={clsx(
        "flex min-h-0 flex-1 flex-col overflow-hidden",
        isStage ? "gap-3 p-6" : "gap-3 p-4"
      )}
    >
      <EmailHeader variant={variant} email={email} onExpand={onExpand} />
      {email.attachments.length > 0 && (
        <Attachments variant={variant} attachments={email.attachments} />
      )}
      {showRemoteNotice && (
        <Alert
          size="sm"
          variant="warning"
          title="Remote images are blocked"
          actions={
            <Button
              size="xs"
              variant="secondary"
              onPress={() => setRemoteContent(true)}
            >
              Load images
            </Button>
          }
        >
          They could tell the sender that this message was opened.
        </Alert>
      )}
      {views.length > 1 && (
        <SegmentedControl
          size="sm"
          ariaLabel="Message view"
          items={views}
          selectedId={view}
          onSelect={(id) => setView(id as BodyView)}
          className="self-start"
        />
      )}
      <EmailBody view={view} email={email} remoteContent={remoteContent} />
    </div>
  );
}

function EmailHeader({
  variant,
  email,
  onExpand,
}: {
  variant: EmailViewerProps["variant"];
  email: ParsedEmail;
  onExpand?: () => void;
}) {
  const isStage = variant === "stage";
  const { flags } = email;
  const sender = email.from?.name || email.from?.address || "Unknown sender";

  return (
    <header className="flex flex-col gap-3">
      <div className="flex flex-wrap items-start gap-2">
        <Typography
          variant="heading"
          size={isStage ? "lg" : "md"}
          weight="semibold"
          className="min-w-0 flex-1 break-words"
        >
          {email.subject || "(no subject)"}
        </Typography>
        {flags && !flags.read && (
          <Tag size="xs" variant="blue">
            Unread
          </Tag>
        )}
        {flags?.flagged && (
          <Tag size="xs" variant="yellow">
            Flagged
          </Tag>
        )}
        {!isStage && onExpand && <OpenInViewerButton onExpand={onExpand} />}
      </div>
      <div className="flex min-w-0 items-center gap-3">
        <Avatar text={sender} size={isStage ? "md" : "sm"} />
        <div className="min-w-0 flex-1">
          <Typography size="sm" weight="semibold" className="truncate">
            {sender}
          </Typography>
          {email.from?.name && (
            <Typography size="xs" className="text-tertiary truncate">
              {email.from.address}
            </Typography>
          )}
        </div>
        {email.date && (
          <Typography size="xs" className="text-tertiary shrink-0">
            {email.date.toLocaleString()}
          </Typography>
        )}
      </div>
      <DescriptionList direction="row" singleColumn size="xs">
        <Recipients label="To" addresses={email.to} isStage={isStage} />
        <Recipients label="Cc" addresses={email.cc} isStage={isStage} />
        {email.details?.map((detail) => (
          <DescriptionList.Item
            key={detail.label}
            title={detail.label}
            description={detail.value}
          />
        ))}
      </DescriptionList>
      {isStage && (
        <Disclosure title="Details">
          <DescriptionList direction="row" singleColumn size="xs">
            {email.date && (
              <DescriptionList.Item
                title="Date"
                description={email.date.toString()}
              />
            )}
            {email.messageId && (
              <DescriptionList.Item
                title="Message-ID"
                description={email.messageId}
              />
            )}
            {flags && (
              <DescriptionList.Item
                title="Flags"
                description={
                  [flags.read && "Read", flags.flagged && "Flagged"]
                    .filter(Boolean)
                    .join(", ") || "None"
                }
              />
            )}
          </DescriptionList>
        </Disclosure>
      )}
    </header>
  );
}

function Recipients({
  label,
  addresses,
  isStage,
}: {
  label: string;
  addresses: EmailAddress[];
  isStage: boolean;
}) {
  const [isExpanded, setExpanded] = useState(false);
  if (addresses.length === 0) {
    return null;
  }
  const shown =
    isStage || isExpanded ? addresses : addresses.slice(0, PANEL_RECIPIENTS);
  const hidden = addresses.length - shown.length;
  return (
    <DescriptionList.Item
      title={label}
      description={
        <>
          {shown
            .map((a) => (a.name ? `${a.name} <${a.address}>` : a.address))
            .join(", ")}
          {hidden > 0 && (
            <button
              type="button"
              className="text-tertiary ml-1 underline"
              onClick={() => setExpanded(true)}
            >
              +{hidden} more
            </button>
          )}
        </>
      }
    />
  );
}

function Attachments({
  variant,
  attachments,
}: {
  variant: EmailViewerProps["variant"];
  attachments: EmailAttachment[];
}) {
  return (
    <ul
      className={clsx(
        "flex gap-2",
        variant === "stage" ? "flex-wrap" : "overflow-x-auto"
      )}
    >
      {attachments.map((attachment, i) => (
        <li key={i} className="shrink-0">
          <button
            type="button"
            title={`Download ${attachment.filename}`}
            onClick={() =>
              triggerBlobDownload({
                blob: new Blob([attachment.content], {
                  type: attachment.mimeType,
                }),
                filename: attachment.filename,
              })
            }
            className={clsx(
              "border-secondary hover:bg-primary-hover flex items-center gap-2 rounded-md border text-left",
              variant === "stage" ? "px-3 py-2" : "px-2 py-1"
            )}
          >
            <Icon type="download" size="sm" />
            <span className="max-w-48 truncate text-xs">
              {attachment.filename}
            </span>
            <span className="text-tertiary text-xs">
              {Size(attachment.content.byteLength).Pretty}
            </span>
          </button>
        </li>
      ))}
    </ul>
  );
}

function EmailBody({
  view,
  email,
  remoteContent,
}: {
  view: BodyView;
  email: ParsedEmail;
  remoteContent: boolean;
}) {
  const srcDoc = useMemo(
    () => email.html && bodyDocument(email.html, { remoteContent }),
    [email.html, remoteContent]
  );
  const source = useMemo(
    () =>
      view === "source" && email.bytes
        ? new TextDecoder().decode(email.bytes)
        : "",
    [view, email.bytes]
  );
  if (view === "html" && srcDoc) {
    return (
      <iframe
        title="Email body"
        srcDoc={srcDoc}
        sandbox="allow-popups allow-popups-to-escape-sandbox"
        className="border-secondary min-h-0 w-full flex-1 rounded-md border bg-white"
        style={{ colorScheme: "light" }}
      />
    );
  }
  const text = view === "source" ? source : email.text;
  if (!text) {
    return (
      <Typography size="sm" className="text-tertiary">
        This message has no body.
      </Typography>
    );
  }
  return (
    <pre
      className={clsx(
        "border-secondary min-h-0 flex-1 overflow-auto rounded-md border p-4 text-xs whitespace-pre-wrap",
        view === "source" && "font-mono"
      )}
    >
      {text}
    </pre>
  );
}
