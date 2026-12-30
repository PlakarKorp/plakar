import { RepositoryAnalytics } from "~/api/kloset/schema";

const dayFormat = new Intl.DateTimeFormat("en-US", {
  month: "short",
  day: "numeric",
});

/** Names each interval by the day it ends on, so the last one is today. */
export function getIntervalLabels({ intervals }: RepositoryAnalytics) {
  return intervals.map(({ end }) => dayFormat.format(end.Date));
}

export function getIntervalTooltipLabels({
  interval_days,
  intervals,
}: RepositoryAnalytics) {
  return intervals.map(({ start, end }) =>
    interval_days === 1
      ? `24 hours to ${dayFormat.format(end.Date)}`
      : `${dayFormat.format(start.Date)} to ${dayFormat.format(end.Date)}`
  );
}

export function getIntervalName({ interval_days }: RepositoryAnalytics) {
  return interval_days === 1 ? "day" : "week";
}

/** Counts things in English: 1 file, 2 files. */
export function formatCount(count: number, singular: string) {
  return `${count.toLocaleString("en-US")} ${singular}${count === 1 ? "" : "s"}`;
}

type Importer = RepositoryAnalytics["sources"][number]["importer"];

export function getSourceName({ type, origin, directory }: Importer) {
  return `${type}://${origin}${directory}`;
}
