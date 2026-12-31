import { Button, Icon, Link, Typography } from "@plakar-ui/ui/components";
import clsx from "clsx";
import { ReactNode } from "react";
import { LinkProps } from "react-aria-components";

import {
  IntegrationActionsMenu,
  IntegrationQuickAction,
} from "./integration-actions-menu";
import {
  IntegrationInstallationStatus,
  IntegrationTypeFlags,
} from "./integration-card.constants";
import { IntegrationIcon } from "./integration-icon";
import { IntegrationTypeTags } from "./integration-type-tags";
import {
  IntegrationChangelogLink,
  IntegrationStageTag,
  IntegrationVersion,
} from "./integration-version-tag";

type IntegrationCardProps = {
  name: string;
  icon?: string;
  displayName: string;
  version: string;
  stage: string;
  description: string;
  types: IntegrationTypeFlags;
  status: IntegrationInstallationStatus;
  detailHref?: LinkProps["href"];
  latestVersion?: string;
  onInstall?: () => void;
  onUpgrade?: () => void;
  onViewChangelog?: (version: string) => void;
  onRemove?: () => void;
  quickActions?: IntegrationQuickAction[];
  pending?: boolean;
  isDisabled?: boolean;
};

export function IntegrationCard({
  name,
  icon,
  displayName,
  version,
  stage,
  description,
  types,
  status,
  detailHref,
  latestVersion,
  onInstall,
  onUpgrade,
  onViewChangelog,
  onRemove,
  quickActions,
  pending = false,
  isDisabled = false,
}: IntegrationCardProps) {
  const primaryAction =
    status === "not-installed" ? (
      <Button
        size="sm"
        leftIcon="download"
        onPress={onInstall}
        isPending={pending}
        isDisabled={!onInstall || pending || isDisabled}
        className="shrink-0"
      >
        Install
      </Button>
    ) : latestVersion ? (
      <Button
        variant="accent-tertiary"
        size="sm"
        leftIcon="arrow-up"
        onPress={onUpgrade}
        isPending={pending}
        isDisabled={!onUpgrade || pending || isDisabled}
        aria-label={`Update ${displayName} to ${latestVersion}`}
        className="min-w-0 [&>span:last-child]:min-w-0 [&>span:last-child]:truncate"
      >
        {latestVersion}
      </Button>
    ) : undefined;

  return (
    <article className="border-secondary bg-primary flex flex-col gap-3 rounded-xl border p-4">
      <div className="flex items-center gap-3">
        <span className="bg-tertiary flex size-12 shrink-0 items-center justify-center overflow-hidden rounded-xl p-2">
          <IntegrationIcon name={name} icon={icon} />
        </span>
        <span className="flex min-w-0 flex-1 flex-col gap-0.5">
          {detailHref ? (
            <Link
              href={detailHref}
              inheritColor
              className="text-primary truncate text-base font-semibold"
            >
              {displayName}
            </Link>
          ) : (
            <Typography
              as="span"
              size="md"
              weight="semibold"
              className="text-primary truncate"
            >
              {displayName}
            </Typography>
          )}
          <span className="flex items-center gap-1.5">
            {status === "installed" && (
              <Typography
                as="span"
                size="xs"
                weight="medium"
                className="text-success flex items-center gap-1"
              >
                <Icon type="check" size="xs" />
                Installed
              </Typography>
            )}
            <IntegrationVersion
              version={version}
              onViewChangelog={onViewChangelog}
            />
            {stage !== "stable" && <IntegrationStageTag stage={stage} />}
          </span>
        </span>
        {!detailHref && primaryAction && (
          <div className="flex min-w-0 flex-col items-end gap-1 self-start">
            {primaryAction}
            {/* The link has no background: its text lines up with the button. */}
            {latestVersion && onViewChangelog && (
              <span className="-mr-1.5">
                <IntegrationChangelogLink
                  onPress={() => onViewChangelog(latestVersion)}
                >
                  What's new
                </IntegrationChangelogLink>
              </span>
            )}
          </div>
        )}
        <IntegrationActionsMenu
          displayName={displayName}
          version={version}
          onViewChangelog={status === "installed" ? onViewChangelog : undefined}
          onRemove={onRemove}
          quickActions={quickActions}
          pending={pending}
          isDisabled={isDisabled}
          size="sm"
          className="self-start"
        />
      </div>
      <Typography size="sm" className="text-secondary line-clamp-2 min-h-10">
        {description}
      </Typography>
      {/* Cards of a row share its height: the tags stay at the bottom. */}
      <div className={clsx(!detailHref && "mt-auto")}>
        <IntegrationTypeTags types={types} />
      </div>
      {detailHref && (
        <div className="mt-auto grid grid-cols-2 gap-2">
          <Button
            variant="secondary"
            size="sm"
            href={detailHref}
            className="whitespace-nowrap"
          >
            Read documentation
          </Button>
          {primaryAction ?? (
            <CardStatus>
              {status === "built-in" ? "Built-in" : "Up to date"}
            </CardStatus>
          )}
        </div>
      )}
    </article>
  );
}

function CardStatus({ children }: { children: ReactNode }) {
  return (
    <Typography
      as="span"
      size="sm"
      weight="medium"
      className="text-success flex h-6.5 items-center justify-center gap-1.5"
    >
      <Icon type="check" size="sm" />
      {children}
    </Typography>
  );
}
