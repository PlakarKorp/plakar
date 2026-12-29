import { Button, Card, Icon, Typography } from "@plakar-ui/ui/components";
import { useState } from "react";

import { formatCount, getSourceName } from "./analytics.utils";

import { RepositoryAnalytics } from "~/api/kloset/schema";

const ITEMS_STEP = 5;

type AttentionItem = {
  key: string;
  isError?: boolean;
  title: string;
  description: string;
};

function getAttentionItems({ activity, sources }: RepositoryAnalytics) {
  const items: AttentionItem[] = [];

  const check = activity?.last_check;
  if (check && check.errors > 0) {
    items.push({
      key: "check",
      isError: true,
      title: "The last check found damaged data",
      description: `It failed for ${check.errors.toLocaleString("en-US")} of ${formatCount(check.snapshots, "restore point")}, ${check.timestamp.relativeToNow()}.`,
    });
  }

  for (const source of sources) {
    const name = getSourceName(source.importer);
    if (source.sudden_from !== null) {
      const verb =
        source.size.Value < source.sudden_from.Value ? "shrank" : "grew";
      items.push({
        key: `size ${name}`,
        title: name,
        description: `The last backup ${verb} from ${source.sudden_from.Pretty} to ${source.size.Pretty}.`,
      });
    }
    if (source.overdue && source.usual_days !== null) {
      const rhythm =
        source.usual_days === 1
          ? "every day"
          : `every ${source.usual_days} days`;
      items.push({
        key: `overdue ${name}`,
        title: name,
        description: `Usually backed up ${rhythm}, last backed up ${source.last_snapshot.relativeToNow()}.`,
      });
    }
  }
  return items;
}

/** Draws nothing when all is well. */
export function CardAttention({
  analytics,
}: {
  analytics: RepositoryAnalytics;
}) {
  const [shown, setShown] = useState(ITEMS_STEP);
  const items = getAttentionItems(analytics);

  if (items.length === 0) {
    return null;
  }

  return (
    <Card>
      <Card.Header title="Needs attention" />
      <Card.Content className="flex flex-col items-start gap-3">
        <ul className="flex flex-col gap-3">
          {items.slice(0, shown).map((item) => (
            <li key={item.key} className="flex gap-2">
              <Icon
                type={item.isError ? "error-circle" : "warning-triangle"}
                size="sm"
                className={item.isError ? "text-error" : "text-warning"}
              />
              <div className="flex min-w-0 flex-col gap-0.5">
                <Typography size="sm" weight="medium" className="break-words">
                  {item.title}
                </Typography>
                <Typography size="sm" className="text-tertiary">
                  {item.description}
                </Typography>
              </div>
            </li>
          ))}
        </ul>
        {items.length > shown && (
          <Button
            variant="secondary"
            size="sm"
            onPress={() => setShown((count) => count + ITEMS_STEP)}
          >
            Show more
          </Button>
        )}
      </Card.Content>
    </Card>
  );
}
