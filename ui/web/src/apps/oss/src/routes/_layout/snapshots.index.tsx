import {
  RepositoryInfoQueryOptions,
  RepositorySnapshotsQueryOptions,
} from "@plakar-ui/common/api/kloset";
import {
  createdBounds,
  createdRangeSearchSchema,
} from "@plakar-ui/common/components";
import { Main } from "@plakar-ui/common/layouts";
import { createPaginationSearchSchema } from "@plakar-ui/common/utils";
import { Alert } from "@plakar-ui/ui/components";
import {
  keepPreviousData,
  useQuery,
  useSuspenseQuery,
} from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import { z } from "zod";

import { RestorePointsTable } from "~/components/restore-points/restore-points-table";

export const Route = createFileRoute("/_layout/snapshots/")({
  validateSearch: createPaginationSearchSchema()
    .extend({
      importer: z.string().catch("").default(""),
      tag: z.string().catch("").default(""),
      path: z.string().catch("").default(""),
    })
    .extend(createdRangeSearchSchema.shape),
  component: Component,
});

const NON_BROWSABLE_ERROR_MESSAGE =
  "This repository uses a non-browsable storage, restore points cannot be inspected.";

function Component() {
  const search = Route.useSearch();
  const ctx = Route.useRouteContext();
  const repositoryInfoQuery = useSuspenseQuery(
    RepositoryInfoQueryOptions(ctx.klosetAPI, { repository: undefined })
  );
  const browsable = repositoryInfoQuery.data.item.browsable;

  const bounds = createdBounds(search);
  const query = useQuery({
    ...RepositorySnapshotsQueryOptions(ctx.klosetAPI, {
      repository: undefined,
      importer: search.importer,
      since: bounds.since ? new Date(bounds.since) : undefined,
      before: bounds.before ? new Date(bounds.before) : undefined,
      tags: search.tag ? [search.tag] : undefined,
      path: search.path,
      pagination: {
        page: search.page,
        perPage: search.per_page,
      },
    }),
    placeholderData: keepPreviousData,
  });

  return (
    <Main
      icon="folder-tree"
      iconBadgeType="store"
      title="Restore points"
      description="Browse backups and restore files."
    >
      <div className="flex flex-col gap-4">
        {!browsable && (
          <Alert
            title="This restore point repository is not browsable."
            variant="warning"
          >
            {NON_BROWSABLE_ERROR_MESSAGE}
          </Alert>
        )}

        <RestorePointsTable
          query={query}
          browsable={browsable}
          total={repositoryInfoQuery.data.item.snapshots.total}
        />
      </div>
    </Main>
  );
}
