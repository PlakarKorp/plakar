export function getDurationFromSeconds(seconds: number) {
  const days = Math.floor(seconds / (24 * 60 * 60));
  const hours = Math.floor((seconds % (24 * 60 * 60)) / (60 * 60));
  const minutes = Math.floor((seconds % (60 * 60)) / 60);

  return { days, hours, minutes };
}

export function formatDurationBetween(from: Date, to: Date) {
  const diffMs = Math.abs(to.getTime() - from.getTime());

  const day = 24 * 60 * 60 * 1000;
  const hour = 60 * 60 * 1000;
  const minute = 60 * 1000;
  let remaining = diffMs;
  const days = Math.floor(remaining / day);
  remaining -= days * day;
  const hours = Math.floor(remaining / hour);
  remaining -= hours * hour;
  const minutes = Math.floor(remaining / minute);
  const parts: string[] = [];
  if (days > 0) parts.push(`${days}d`);
  if (hours > 0) parts.push(`${hours}h`);
  if (minutes > 0 && parts.length === 0) parts.push(`${minutes}m`);
  if (parts.length === 0) parts.push("0m");
  return parts.join(" ");
}

const DURATION_UNITS = [
  { unit: "h", label: "hours", nanoseconds: 3600e9 },
  { unit: "min", label: "minutes", nanoseconds: 60e9 },
  { unit: "s", label: "seconds", nanoseconds: 1e9 },
  { unit: "ms", label: "milliseconds", nanoseconds: 1e6 },
] as const;

/**
 * Picks the unit to draw durations in on one axis: the largest that keeps the
 * longest of them, in nanoseconds, at two or more.
 */
export function getDurationUnit(longest: number) {
  return (
    DURATION_UNITS.find(({ nanoseconds }) => longest >= 2 * nanoseconds) ??
    DURATION_UNITS[DURATION_UNITS.length - 1]
  );
}
