import {
  Button,
  Icon,
  IconButton,
  IconType,
  Skeleton,
  Tab,
  TabItem,
  Typography,
} from "@plakar-ui/ui/components";
import { ReactNode } from "react";
import { LinkProps } from "react-aria-components";

type DetailPaneProps = {
  icon?: IconType;
  title: ReactNode;
  /** Shown after the title, e.g. a status tag. */
  suffix?: ReactNode;
  /** One tab per view of the entity, each with its content. */
  tabs: TabItem[];
  /** The full page of the entity, opened by the "Open" button. */
  openHref?: LinkProps["href"];
  isLoading?: boolean;
  onClose: () => void;
};

/**
 * The selected row of a list, shown beside it. It previews the entity in tabs
 * and links to its full page.
 */
export function DetailPane({
  icon,
  title,
  suffix,
  tabs,
  openHref,
  isLoading = false,
  onClose,
}: DetailPaneProps) {
  return (
    <section
      aria-label="Selection"
      className="flex h-full min-h-0 flex-col px-4 pb-4"
    >
      <div className="flex min-w-0 items-center gap-2 pb-2">
        {icon && <Icon type={icon} size="md" className="text-tertiary" />}
        {isLoading ? (
          <Skeleton variant="text" size="md" width={200} />
        ) : (
          <Typography
            as="h2"
            size="md"
            weight="semibold"
            className="text-primary truncate"
          >
            {title}
          </Typography>
        )}
        {suffix}
        <span className="flex-1" />
        {openHref && (
          <Button variant="tertiary" size="sm" href={openHref}>
            Open
          </Button>
        )}
        <IconButton
          icon="close"
          size="sm"
          variant="tertiary"
          aria-label="Close the selection"
          tooltip="Close (Esc)"
          onPress={onClose}
        />
      </div>
      {!isLoading && (
        <Tab
          variant="underlined"
          ariaLabel="Views of the selection"
          items={tabs}
          className="flex min-h-0 flex-1 flex-col [&_[role=tabpanel]]:overflow-auto [&_[role=tabpanel]]:pt-3"
        />
      )}
    </section>
  );
}
