import { Size } from "@plakar-ui/common/api/enrich";
import { Card, EmptyList, StackedChart } from "@plakar-ui/ui/components";

import {
  getIntervalLabels,
  getIntervalName,
  getIntervalTooltipLabels,
} from "./analytics.utils";

import { RepositoryAnalytics } from "~/api/kloset/schema";

export function CardWrittenData({
  analytics,
}: {
  analytics: RepositoryAnalytics;
}) {
  const { activity, intervals } = analytics;
  const written = intervals.map((interval) => interval.written);
  const isRecorded = written.some((bytes) => bytes !== null);

  return (
    <Card>
      <Card.Header
        title="New data written"
        description={
          activity && isRecorded
            ? `${activity.written.Pretty} added to the store by backups from this machine, after deduplication and compression`
            : "Added to the store by backups from this machine"
        }
      />
      <Card.Content>
        {!activity || !isRecorded ? (
          <EmptyList
            size="sm"
            title={
              activity
                ? "Nothing recorded yet"
                : "The reports could not be read"
            }
            description={
              activity
                ? "It appears here after the next backup from this machine."
                : "The other figures do not depend on them."
            }
          />
        ) : (
          <div className="h-48">
            <StackedChart
              variant="bar"
              ariaLabel={`New data written per ${getIntervalName(analytics)}`}
              labels={getIntervalLabels(analytics)}
              tooltipLabels={getIntervalTooltipLabels(analytics)}
              formatValue={(value) => Size(value).Pretty}
              series={[
                {
                  name: "Written",
                  color: "var(--background-color-accent)",
                  values: written,
                },
              ]}
            />
          </div>
        )}
      </Card.Content>
    </Card>
  );
}
