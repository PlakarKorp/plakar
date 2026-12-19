import {
  Button,
  Tag,
  TagVariant,
  Tooltip,
  Typography,
} from "@plakar-ui/ui/components";
import { ReactNode } from "react";

type IntegrationStageTagProps = {
  stage: string;
};

export function IntegrationStageTag({ stage }: IntegrationStageTagProps) {
  if (!stage) {
    return null;
  }

  const colors: Record<string, (typeof TagVariant)[number]> = {
    stable: "green",
    testing: "blue",
    beta: "yellow",
    devel: "red",
    alpha: "red",
  };

  const found = Object.keys(colors).find((key) => {
    return stage.toLowerCase().includes(key);
  });

  const variant = found ? colors[found] : "red";
  const display = found ? found : stage;

  return (
    <Tag variant={variant} size="sm">
      {display}
    </Tag>
  );
}

type IntegrationVersionProps = {
  version: string;
  onViewChangelog?: (version: string) => void;
};

export function IntegrationVersion({
  version,
  onViewChangelog,
}: IntegrationVersionProps) {
  if (!onViewChangelog) {
    return (
      <Typography
        as="span"
        size="xs"
        monospace
        className="text-tertiary truncate"
      >
        {version}
      </Typography>
    );
  }

  return (
    <Tooltip label={`View changelog · ${version}`}>
      <Tag
        variant="default_borderless"
        radius="sqrt"
        size="sm"
        rightIcon="clock-rotate-left"
        onPress={() => onViewChangelog(version)}
        className="min-w-0 [&>div]:min-w-0"
      >
        {version}
      </Tag>
    </Tooltip>
  );
}

export function IntegrationChangelogLink({
  children,
  onPress,
}: {
  children: ReactNode;
  onPress: () => void;
}) {
  return (
    <Button
      variant="accent-quaternary"
      size="xs"
      leftIcon="clock-rotate-left"
      onPress={onPress}
      className="shrink-0"
    >
      {children}
    </Button>
  );
}
