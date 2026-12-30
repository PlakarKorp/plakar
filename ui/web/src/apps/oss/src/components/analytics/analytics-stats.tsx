import { formatSizeChange } from "@plakar-ui/common/utils";
import { StatCard, Typography } from "@plakar-ui/ui/components";

import { formatCount } from "./analytics.utils";

import { RepositoryAnalytics } from "~/api/kloset/schema";

function Footer({ children }: { children: string }) {
  return (
    <Typography size="xs" weight="semibold" className="text-quaternary">
      {children}
    </Typography>
  );
}

type Activity = RepositoryAnalytics["activity"];

// Reports only know this machine: never say that something was never done.
const UNREADABLE = "The reports could not be read";
const NONE_RECORDED = "None recorded on this machine";

function getCheckSummary(activity: Activity) {
  if (!activity) return UNREADABLE;
  if (!activity.last_check) return NONE_RECORDED;

  const { snapshots, errors } = activity.last_check;
  return errors > 0
    ? `Failed for ${errors.toLocaleString("en-US")} of ${formatCount(snapshots, "restore point")}`
    : `${formatCount(snapshots, "restore point")}, no errors`;
}

function getRestoreSummary(activity: Activity) {
  if (!activity) return UNREADABLE;
  return activity.last_restore ? "From this machine" : NONE_RECORDED;
}

export function AnalyticsStats({
  analytics,
}: {
  analytics?: RepositoryAnalytics;
}) {
  return (
    <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 xl:grid-cols-3">
      <StatCard
        title="Protected data"
        value={analytics?.size.Pretty ?? "—"}
        footer={
          <Footer>
            {!analytics || analytics.size_change === null
              ? "Latest restore point of each source"
              : `${formatSizeChange(analytics.size_change)} over this period`}
          </Footer>
        }
      />
      <StatCard
        title="Restore points"
        value={analytics?.snapshots.toLocaleString("en-US") ?? "—"}
        footer={<Footer>Taken in this period and still kept</Footer>}
      />
      <StatCard
        title="With errors"
        value={analytics?.with_errors.toLocaleString("en-US") ?? "—"}
        footer={<Footer>Some entries could not be read</Footer>}
      />
      <StatCard
        title="Typical backup"
        value={analytics?.median_duration?.toShortString() ?? "—"}
        footer={<Footer>Median duration</Footer>}
      />
      <StatCard
        title="Last check"
        value={
          analytics?.activity?.last_check?.timestamp.relativeToNow() ?? "—"
        }
        footer={
          <Footer>
            {analytics ? getCheckSummary(analytics.activity) : "Integrity"}
          </Footer>
        }
      />
      <StatCard
        title="Last restore"
        value={analytics?.activity?.last_restore?.relativeToNow() ?? "—"}
        footer={
          <Footer>
            {analytics
              ? getRestoreSummary(analytics.activity)
              : "From this machine"}
          </Footer>
        }
      />
    </div>
  );
}
