import { Size } from "@plakar-ui/common/api/enrich";
import { Card, ChartLegend, StackedChart } from "@plakar-ui/ui/components";

import {
  getIntervalLabels,
  getIntervalTooltipLabels,
  getSourceName,
} from "./analytics.utils";

import { RepositoryAnalytics } from "~/api/kloset/schema";

// The API gives a series to as many sources, and adds up the others.
const SERIES_STYLES = [
  { color: "var(--background-color-chart-1)", className: "bg-chart-1" },
  { color: "var(--background-color-chart-2)", className: "bg-chart-2" },
  { color: "var(--background-color-chart-3)", className: "bg-chart-3" },
  { color: "var(--background-color-chart-4)", className: "bg-chart-4" },
  { color: "var(--background-color-chart-5)", className: "bg-chart-5" },
];
const OTHERS_STYLE = {
  color: "var(--background-color-chart-muted)",
  className: "bg-chart-muted",
};

export function CardProtectedData({
  analytics,
}: {
  analytics: RepositoryAnalytics;
}) {
  const { intervals, sources } = analytics;
  const series = sources
    .slice(0, SERIES_STYLES.length)
    .map(({ importer }, index) => ({
      ...SERIES_STYLES[index],
      name: getSourceName(importer),
      values: intervals.map(({ sizes }) => sizes[index]),
    }));

  const others = sources.length - series.length;
  if (others > 0) {
    series.push({
      ...OTHERS_STYLE,
      name: others === 1 ? "1 other source" : `${others} other sources`,
      values: intervals.map(({ other_size }) => other_size),
    });
  }

  return (
    <Card>
      <Card.Header
        title="Protected data"
        description="Latest restore point of each source, added up"
      />
      <Card.Content className="flex flex-col gap-3">
        <ChartLegend
          className="flex-wrap gap-y-1"
          items={series.map(({ name, className }) => ({
            label: name,
            markClassName: `size-2 rounded-full ${className}`,
          }))}
        />
        <div className="h-64">
          <StackedChart
            variant="area"
            ariaLabel="Protected data over time, by source"
            labels={getIntervalLabels(analytics)}
            tooltipLabels={getIntervalTooltipLabels(analytics)}
            series={series}
            formatValue={(value) => Size(value).Pretty}
          />
        </div>
      </Card.Content>
    </Card>
  );
}
