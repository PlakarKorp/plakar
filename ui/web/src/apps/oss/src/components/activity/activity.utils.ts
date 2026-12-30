import { IconType } from "@plakar-ui/ui/components";

import { Run, RUN_TYPES } from "~/api/kloset/schema";
import { formatCount } from "~/components/analytics/analytics.utils";

export const RUN_STATUS: Record<
  Run["status"],
  { icon: IconType; label: string; className: string }
> = {
  ok: {
    icon: "success-circle",
    label: "Succeeded",
    className: "text-success",
  },
  warning: {
    icon: "warning-triangle",
    label: "Finished with errors",
    className: "text-warning",
  },
  failed: { icon: "error-circle", label: "Failed", className: "text-error" },
};

export function getRunTypeName({ type }: Run) {
  return RUN_TYPES.find(({ id }) => id === type)?.name ?? type;
}

/** Says in a few words what a run worked on. */
export function getRunSubject({
  type,
  backup,
  target,
  snapshots,
  snapshots_total,
}: Run) {
  const count = formatCount(snapshots_total, "restore point");
  switch (type) {
    case "backup":
      return backup?.root ?? target;
    case "restore":
      return snapshots.length > 0
        ? `${snapshots[0].id.slice(0, 8)} to ${target}`
        : `To ${target}`;
    case "sync":
      return target.charAt(0).toUpperCase() + target.slice(1);
    case "check":
      return snapshots_total > 0 ? count : target;
    case "rm":
    case "prune":
      return snapshots_total > 0 ? `${count} removed` : target;
  }
}

/** Says what went wrong, or nothing when all went well. */
export function getRunProblem({ status, error, errors }: Run) {
  if (status === "ok") {
    return "";
  }
  return error || formatCount(errors, "error");
}
