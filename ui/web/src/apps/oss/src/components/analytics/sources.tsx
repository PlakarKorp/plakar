import { formatSizeChange } from "@plakar-ui/common/utils";
import {
  Button,
  Card,
  CompactTable,
  Typography,
} from "@plakar-ui/ui/components";
import { useState } from "react";

import { getSourceName } from "./analytics.utils";

import { RepositoryAnalytics } from "~/api/kloset/schema";

const SOURCES_STEP = 10;

/** A value, over how much it changed in the period if it did. */
function Figure({
  value,
  change,
}: {
  value: string;
  change: string | 0 | null;
}) {
  return (
    <span className="flex flex-col whitespace-nowrap tabular-nums">
      {value}
      {change ? (
        <Typography as="span" size="xs" className="text-tertiary">
          {change}
        </Typography>
      ) : null}
    </span>
  );
}

export function CardSources({
  analytics: { sources },
}: {
  analytics: RepositoryAnalytics;
}) {
  const [shown, setShown] = useState(SOURCES_STEP);

  return (
    <Card>
      <Card.Header
        title="Sources"
        description={
          sources.length > shown
            ? `The ${shown} largest of ${sources.length.toLocaleString("en-US")}`
            : undefined
        }
      />
      <Card.Content className="flex flex-col items-start gap-3">
        <CompactTable
          ariaLabel="Sources"
          className="w-full"
          headers={[
            "Source",
            "Size",
            "Files",
            "New data",
            "Restore points",
            "Last backup",
          ]}
          rows={sources.slice(0, shown).map((source) => {
            const name = getSourceName(source.importer);
            return {
              key: name,
              cells: [
                <span key="name" className="block min-w-48 break-all">
                  {name}
                </span>,
                <Figure
                  key="size"
                  value={source.size.Pretty}
                  change={
                    source.size_change && formatSizeChange(source.size_change)
                  }
                />,
                <Figure
                  key="files"
                  value={source.files.toLocaleString("en-US")}
                  change={
                    source.files_change &&
                    source.files_change.toLocaleString("en-US", {
                      signDisplay: "always",
                    })
                  }
                />,
                <span key="written" className="whitespace-nowrap tabular-nums">
                  {source.written?.Pretty ?? "—"}
                </span>,
                <span key="snapshots" className="tabular-nums">
                  {source.snapshots.toLocaleString("en-US")}
                </span>,
                <span
                  key="last"
                  className="whitespace-nowrap"
                  title={source.last_snapshot.toHumanString()}
                >
                  {source.last_snapshot.relativeToNow()}
                </span>,
              ],
            };
          })}
        />
        {sources.length > shown && (
          <Button
            variant="secondary"
            size="sm"
            onPress={() => setShown((count) => count + SOURCES_STEP)}
          >
            Show more
          </Button>
        )}
      </Card.Content>
    </Card>
  );
}
