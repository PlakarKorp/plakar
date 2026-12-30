import { Main } from "@plakar-ui/common/layouts";
import {
  Alert,
  EmptyList,
  SegmentedControl,
  Skeleton,
} from "@plakar-ui/ui/components";
import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { z } from "zod";

import { repositoryAnalyticsQueryOptions } from "~/api/kloset/queries";
import { AnalyticsStats } from "~/components/analytics/analytics-stats";
import { CardAttention } from "~/components/analytics/attention";
import {
  CardBackupDuration,
  CardRestorePoints,
} from "~/components/analytics/backups";
import { CardFileTypes } from "~/components/analytics/file-types";
import { CardProtectedData } from "~/components/analytics/protected-data";
import { CardSources } from "~/components/analytics/sources";
import { CardWrittenData } from "~/components/analytics/written-data";

// Beyond a month the API counts by week: these are whole numbers of weeks.
const PERIODS = [
  { id: "30", label: "30 days" },
  { id: "91", label: "3 months" },
  { id: "182", label: "6 months" },
  { id: "364", label: "1 year" },
];
const DEFAULT_DAYS = 91;

export const Route = createFileRoute("/_layout/analytics")({
  validateSearch: z.object({
    days: z
      .number()
      .refine((days) => PERIODS.some(({ id }) => id === String(days)))
      .optional()
      .catch(undefined),
  }),
  component: Component,
});

function Component() {
  const navigate = Route.useNavigate();
  const { days = DEFAULT_DAYS } = Route.useSearch();
  const query = useQuery(repositoryAnalyticsQueryOptions({ days }));
  const analytics = query.data?.item;

  return (
    <Main
      icon="chart-pie"
      iconBadgeType="accent"
      title="Analytics"
      description="How your protected data changes, from the restore points still in the store."
      isLoading={query.isFetching}
      controls={
        <SegmentedControl
          ariaLabel="Period"
          items={PERIODS}
          selectedId={String(days)}
          onSelect={(id) =>
            navigate({
              search: { days: Number(id) },
              replace: true,
            })
          }
        />
      }
    >
      {query.isError ? (
        <EmptyList
          illustrationType="sad"
          title="Unable to load analytics"
          description={query.error.message}
          actions={[
            {
              children: "Retry",
              onPress: () => query.refetch(),
              variant: "secondary",
            },
          ]}
        />
      ) : (
        <div className="flex flex-col gap-3 lg:gap-4">
          {analytics && analytics.unreadable > 0 && (
            <Alert variant="warning" title="Some restore points are missing">
              {analytics.unreadable.toLocaleString("en-US")} could not be read
              and are left out of these figures.
            </Alert>
          )}

          {analytics?.sources.length === 0 ? (
            <EmptyList
              illustrationType="default"
              title="No restore points yet"
              description="Analytics appear here after your first backup."
            />
          ) : (
            <>
              {analytics && <CardAttention analytics={analytics} />}
              <AnalyticsStats analytics={analytics} />
              {analytics ? (
                <>
                  <CardProtectedData analytics={analytics} />
                  <div className="grid grid-cols-1 gap-3 lg:grid-cols-2 lg:gap-4">
                    <CardRestorePoints analytics={analytics} />
                    <CardBackupDuration analytics={analytics} />
                  </div>
                  <CardWrittenData analytics={analytics} />
                  <CardFileTypes analytics={analytics} />
                  <CardSources analytics={analytics} />
                </>
              ) : (
                <>
                  <Skeleton variant="rectangle" width="100%" height={380} />
                  <div className="grid grid-cols-1 gap-3 lg:grid-cols-2 lg:gap-4">
                    <Skeleton variant="rectangle" width="100%" height={280} />
                    <Skeleton variant="rectangle" width="100%" height={280} />
                  </div>
                </>
              )}
            </>
          )}
        </div>
      )}
    </Main>
  );
}
