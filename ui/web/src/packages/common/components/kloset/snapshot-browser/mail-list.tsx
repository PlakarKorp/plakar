import { Icon, Tooltip } from "@plakar-ui/ui/components";
import clsx from "clsx";
import { format, isThisYear, isToday } from "date-fns";
import { Button } from "react-aria-components";

import { MailboxItemType } from "@plakar-ui/common/api/kloset";

type MailListProps = {
  items: MailboxItemType[];
  selectedPath?: string;
  onOpenFolder: (path: string) => void;
  onOpenMail: (path: string) => void;
};

function mailDate(date: Date) {
  if (isToday(date)) return format(date, "h:mm a");
  if (isThisYear(date)) return format(date, "MMM d");
  return format(date, "MMM d, yyyy");
}

/**
 * Lists a mailbox folder: its subfolders, then its mails newest first, as the
 * backup holds them. Read and flagged are the state at backup time.
 */
export function MailList({
  items,
  selectedPath,
  onOpenFolder,
  onOpenMail,
}: MailListProps) {
  return (
    <ul
      aria-label="Mails"
      className="border-secondary bg-primary @container flex flex-col overflow-hidden rounded-lg border"
    >
      {items.map((item) => (
        <li
          key={item.path}
          className="border-secondary border-b last:border-b-0"
        >
          {item.kind === "folder" ? (
            <Button
              className="hover:bg-primary-hover text-primary flex w-full cursor-pointer items-center gap-2 px-3 py-2.5 text-left text-sm font-medium"
              onPress={() => onOpenFolder(item.path)}
            >
              <Icon type="md-folder" size="md" />
              {item.name}
            </Button>
          ) : (
            <MailRow
              mail={item}
              isSelected={item.path === selectedPath}
              onOpen={() => onOpenMail(item.path)}
            />
          )}
        </li>
      ))}
    </ul>
  );
}

function MailRow({
  mail,
  isSelected,
  onOpen,
}: {
  mail: Extract<MailboxItemType, { kind: "mail" }>;
  isSelected: boolean;
  onOpen: () => void;
}) {
  const unread = mail.read === false;
  const sender = mail.fromName || mail.fromAddress;
  return (
    <div
      className={clsx(
        // Two lines in a narrow list; one line, sender then subject, once
        // there is room for both.
        "relative grid grid-cols-[14px_1fr_auto] gap-x-2 gap-y-0.5 py-2 pr-3 pl-2.5 @3xl:grid-cols-[14px_14rem_1fr_auto] @3xl:gap-x-4",
        isSelected
          ? "outline-accent bg-accent-tertiary outline-2 -outline-offset-2"
          : "hover:bg-primary-hover"
      )}
    >
      <div className="relative z-10 row-span-2 flex justify-center pt-1.5 @3xl:row-span-1">
        {unread && (
          <Tooltip label="Unread at backup time" excludeFromTabOrder>
            <span
              role="img"
              aria-label="Unread at backup time"
              className="bg-accent block size-2 rounded-full"
            />
          </Tooltip>
        )}
      </div>
      <Button
        className="col-span-2 grid cursor-pointer grid-cols-subgrid gap-y-0.5 text-left after:absolute after:inset-0 @3xl:col-span-3"
        onPress={onOpen}
      >
        <span
          className={clsx(
            "truncate text-sm",
            unread ? "text-primary font-semibold" : "text-secondary font-medium"
          )}
        >
          {mail.unreadable ? mail.name : sender}
        </span>
        <span
          className={clsx(
            "flex items-center gap-1.5 justify-self-end text-xs tabular-nums @3xl:col-start-3 @3xl:row-start-1",
            unread ? "text-accent font-semibold" : "text-tertiary"
          )}
        >
          {mail.flagged && (
            <Tooltip label="Flagged at backup time" excludeFromTabOrder>
              <span
                role="img"
                aria-label="Flagged at backup time"
                className="text-warning relative z-10 flex"
              >
                <Icon type="md-flag" size="sm" />
              </span>
            </Tooltip>
          )}
          {mail.date && mailDate(mail.date.Date)}
        </span>
        <span
          className={clsx(
            "col-span-2 truncate text-[13px] @3xl:col-span-1 @3xl:col-start-2 @3xl:row-start-1 @3xl:text-sm",
            mail.unreadable
              ? "text-disable"
              : unread
                ? "text-primary"
                : "text-tertiary"
          )}
        >
          {mail.unreadable
            ? "Unable to read this mail"
            : mail.subject || "(no subject)"}
        </span>
      </Button>
    </div>
  );
}
