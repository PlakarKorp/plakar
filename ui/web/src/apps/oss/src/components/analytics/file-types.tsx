import {
  Card,
  ChartLegend,
  SegmentBar,
  Typography,
} from "@plakar-ui/ui/components";

import { RepositoryAnalytics } from "~/api/kloset/schema";

function formatShare(value: number, total: number) {
  const percent = (value / total) * 100;
  return percent < 1 ? "<1%" : `${Math.round(percent)}%`;
}

export function CardFileTypes({
  analytics: { file_types },
}: {
  analytics: RepositoryAnalytics;
}) {
  const segments = [
    { label: "Images", value: file_types.image, className: "bg-chart-1" },
    { label: "Videos", value: file_types.video, className: "bg-chart-2" },
    { label: "Audio", value: file_types.audio, className: "bg-chart-3" },
    { label: "Text", value: file_types.text, className: "bg-chart-4" },
    {
      label: "Documents and archives",
      value: file_types.application,
      className: "bg-chart-5",
    },
    { label: "Other", value: file_types.other, className: "bg-chart-muted" },
  ].filter(({ value }) => value > 0);
  const total = segments.reduce((sum, { value }) => sum + value, 0);

  return (
    <Card>
      <Card.Header
        title="File types"
        description="By number of files, in the latest restore point of each source"
      />
      <Card.Content className="flex flex-col gap-3">
        {total === 0 ? (
          <Typography size="sm" className="text-tertiary">
            No files of a known type
          </Typography>
        ) : (
          <>
            <SegmentBar segments={segments} className="h-3" />
            <ChartLegend
              className="flex-wrap gap-y-1"
              items={segments.map(({ label, value, className }) => ({
                label: `${label} ${formatShare(value, total)}`,
                markClassName: `size-2 rounded-full ${className}`,
              }))}
            />
          </>
        )}
      </Card.Content>
    </Card>
  );
}
