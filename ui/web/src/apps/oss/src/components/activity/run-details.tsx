import { DescriptionList, Link, Typography } from "@plakar-ui/ui/components";

import { getRunProblem, RUN_STATUS } from "./activity.utils";

import { Run } from "~/api/kloset/schema";
import { formatCount } from "~/components/analytics/analytics.utils";

const TARGET_TITLES: Record<Run["type"], string> = {
  backup: "Source",
  check: "Asked for",
  restore: "Restored to",
  sync: "Direction",
  rm: "Asked for",
  prune: "Asked for",
};

const SNAPSHOTS_TITLES: Record<Run["type"], string> = {
  backup: "Restore point",
  check: "Checked",
  restore: "Restore point",
  sync: "Copied",
  rm: "Removed",
  prune: "Removed",
};

export function RunDetails({ run }: { run: Run }) {
  const { backup, target } = run;
  const problem = getRunProblem(run);

  return (
    <div className="flex flex-col gap-3 px-4 py-3">
      {problem && (
        <Typography
          size="sm"
          className={`${RUN_STATUS[run.status].className} break-words whitespace-pre-wrap`}
        >
          {problem}
        </Typography>
      )}
      <DescriptionList size="sm" className="!gap-y-1.5">
        <DescriptionList.Item
          title="Started"
          description={run.timestamp.toHumanString()}
        />
        <DescriptionList.Item
          title="Duration"
          description={run.took.toShortString()}
        />
        {target && (
          <DescriptionList.Item
            title={TARGET_TITLES[run.type]}
            description={<span className="break-all">{target}</span>}
            truncate={false}
          />
        )}
        {backup && (
          <>
            <DescriptionList.Item
              title="Contents"
              description={`${backup.size.Pretty}, ${formatCount(backup.files, "file")} in ${formatCount(backup.directories, "folder")}`}
              truncate={false}
            />
            <DescriptionList.Item
              title="Written to store"
              description={backup.written.Pretty}
            />
          </>
        )}
        {run.snapshots_total > 0 && (
          <DescriptionList.Item
            title={SNAPSHOTS_TITLES[run.type]}
            description={<RunSnapshots run={run} />}
            truncate={false}
          />
        )}
      </DescriptionList>
      {backup && run.errors > 0 && run.snapshots[0]?.exists && (
        <Typography size="sm">
          <Link
            href={{
              to: "/snapshots/$snapshotId/$source/errors",
              params: { snapshotId: run.snapshots[0].id, source: 0 },
              search: { path: backup.root },
            }}
          >
            See the errors
          </Link>
        </Typography>
      )}
    </div>
  );
}

function RunSnapshots({ run }: { run: Run }) {
  const hidden = run.snapshots_total - run.snapshots.length;
  // Saying that a removed restore point is gone would be stating the obvious.
  const isRemoval = run.type === "rm" || run.type === "prune";

  return (
    <span className="flex flex-wrap gap-x-3 gap-y-1">
      {run.snapshots.map(({ id, exists }) => (
        <Typography as="span" size="sm" key={id}>
          <Link
            href={
              exists
                ? {
                    to: "/snapshots/$snapshotId/$source/browse",
                    params: { snapshotId: id, source: 0 },
                    search: { path: run.backup?.root ?? "/" },
                  }
                : undefined
            }
          >
            <span className="font-mono">{id.slice(0, 8)}</span>
          </Link>
          {!exists && !isRemoval && (
            <span className="text-tertiary"> (no longer in the store)</span>
          )}
        </Typography>
      ))}
      {hidden > 0 && (
        <Typography as="span" size="sm" className="text-tertiary">
          and {hidden.toLocaleString("en-US")} more
        </Typography>
      )}
    </span>
  );
}
