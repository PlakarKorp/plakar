import { getDurationUnit } from "@plakar-ui/common/utils";
import {
  Card,
  ChartLegend,
  EmptyList,
  StackedChart,
} from "@plakar-ui/ui/components";

import {
  getIntervalLabels,
  getIntervalName,
  getIntervalTooltipLabels,
} from "./analytics.utils";

import { RepositoryAnalytics } from "~/api/kloset/schema";

type BackupsProps = { analytics: RepositoryAnalytics };

function NoBackup() {
  return (
    <EmptyList
      size="sm"
      title="No restore point in this period"
      description="Choose a longer period to see older ones."
    />
  );
}

export function CardRestorePoints({ analytics }: BackupsProps) {
  const { intervals } = analytics;

  return (
    <Card>
      <Card.Header
        title="Restore points"
        description={`Still kept, per ${getIntervalName(analytics)}`}
        suffix={
          <ChartLegend
            items={[
              {
                label: "Clean",
                markClassName: "size-2 rounded-full bg-accent",
              },
              {
                label: "With errors",
                markClassName: "size-2 rounded-full bg-warning",
              },
            ]}
          />
        }
      />
      <Card.Content>
        {analytics.snapshots === 0 ? (
          <NoBackup />
        ) : (
          <div className="h-48">
            <StackedChart
              variant="bar"
              ariaLabel={`Restore points per ${getIntervalName(analytics)}`}
              labels={getIntervalLabels(analytics)}
              tooltipLabels={getIntervalTooltipLabels(analytics)}
              formatValue={(value) => value.toLocaleString("en-US")}
              allowDecimals={false}
              series={[
                {
                  name: "Clean",
                  color: "var(--background-color-accent)",
                  values: intervals.map((i) => i.snapshots - i.with_errors),
                },
                {
                  name: "With errors",
                  color: "var(--background-color-warning)",
                  values: intervals.map((i) => i.with_errors),
                },
              ]}
            />
          </div>
        )}
      </Card.Content>
    </Card>
  );
}

export function CardBackupDuration({ analytics }: BackupsProps) {
  const durations = analytics.intervals.map(
    ({ median_duration }) => median_duration?.Value ?? null
  );
  const { unit, label, nanoseconds } = getDurationUnit(
    Math.max(...durations.map((duration) => duration ?? 0))
  );

  return (
    <Card>
      <Card.Header
        title="Backup duration"
        description={`Median per ${getIntervalName(analytics)}, in ${label}`}
      />
      <Card.Content>
        {analytics.snapshots === 0 ? (
          <NoBackup />
        ) : (
          <div className="h-48">
            <StackedChart
              variant="bar"
              ariaLabel={`Median backup duration per ${getIntervalName(analytics)}`}
              labels={getIntervalLabels(analytics)}
              tooltipLabels={getIntervalTooltipLabels(analytics)}
              formatValue={(value) =>
                `${value.toLocaleString("en-US", { maximumFractionDigits: 1 })} ${unit}`
              }
              series={[
                {
                  name: "Median",
                  color: "var(--background-color-accent)",
                  values: durations.map((duration) =>
                    duration === null ? null : duration / nanoseconds
                  ),
                },
              ]}
            />
          </div>
        )}
      </Card.Content>
    </Card>
  );
}
