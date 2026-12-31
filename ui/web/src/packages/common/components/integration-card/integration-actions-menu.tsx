import { IconButton, Menu } from "@plakar-ui/ui/components";
import clsx from "clsx";
import { ComponentProps, useState } from "react";
import { LinkProps, MenuTrigger, Popover } from "react-aria-components";

import { RemoveIntegrationModal } from "./remove-integration-modal";

export type IntegrationQuickAction = {
  label: string;
  href: LinkProps["href"];
};

type IntegrationActionsMenuProps = {
  displayName: string;
  version: string;
  detailHref?: LinkProps["href"];
  latestVersion?: string;
  onUpgrade?: () => void;
  onViewChangelog?: (version: string) => void;
  onRemove?: () => void;
  quickActions?: IntegrationQuickAction[];
  pending?: boolean;
  isDisabled?: boolean;
  variant?: ComponentProps<typeof IconButton>["variant"];
  size?: ComponentProps<typeof IconButton>["size"];
  className?: string;
  /** Keeps the trigger's slot, hidden, when there is no action, so rows stay aligned. */
  reserveSpace?: boolean;
};

export function IntegrationActionsMenu({
  displayName,
  version,
  detailHref,
  latestVersion,
  onUpgrade,
  onViewChangelog,
  onRemove,
  quickActions = [],
  pending = false,
  isDisabled = false,
  variant = "tertiary",
  size,
  className,
  reserveSpace = false,
}: IntegrationActionsMenuProps) {
  const [isConfirmingRemove, setIsConfirmingRemove] = useState(false);

  if (
    !latestVersion &&
    !detailHref &&
    !onViewChangelog &&
    !onRemove &&
    quickActions.length === 0
  ) {
    return reserveSpace ? (
      <IconButton
        icon="ellipsis-vertical"
        variant={variant}
        size={size}
        className={clsx("invisible shrink-0", className)}
      />
    ) : null;
  }

  return (
    <>
      <MenuTrigger>
        <IconButton
          icon="ellipsis-vertical"
          aria-label={`Actions for ${displayName}`}
          variant={variant}
          size={size}
          className={clsx("shrink-0", className)}
        />
        <Popover placement="bottom end" offset={4}>
          <Menu>
            {latestVersion && (
              <Menu.Item
                label={`Update to ${latestVersion}`}
                leftIcon="arrow-up"
                onAction={onUpgrade}
                isDisabled={!onUpgrade || pending || isDisabled}
              />
            )}
            {quickActions.map(({ label, href }) => (
              <Menu.Item
                key={label}
                label={label}
                leftIcon="plus"
                href={href}
              />
            ))}
            {onViewChangelog && (
              <Menu.Item
                label={`View ${version} changelog`}
                leftIcon="clock-rotate-left"
                onAction={() => onViewChangelog(version)}
              />
            )}
            {detailHref && (
              <Menu.Item
                label="Read documentation"
                leftIcon="file-lines"
                href={detailHref}
              />
            )}
            {onRemove && (
              <Menu.Item
                label="Remove"
                leftIcon="trash"
                error
                onAction={() => setIsConfirmingRemove(true)}
                isDisabled={pending || isDisabled}
              />
            )}
          </Menu>
        </Popover>
      </MenuTrigger>
      {onRemove && (
        <RemoveIntegrationModal
          displayName={displayName}
          version={version}
          isOpen={isConfirmingRemove}
          onOpenChange={setIsConfirmingRemove}
          onConfirm={onRemove}
        />
      )}
    </>
  );
}
