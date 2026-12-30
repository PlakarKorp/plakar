import {
  AppTableFeatures,
  appTableFeatures,
  CreatedCell,
  dayGroup,
  PaginatedTable,
} from "@plakar-ui/common/components";
import { Main } from "@plakar-ui/common/layouts";
import { createPaginationSearchSchema } from "@plakar-ui/common/utils";
import {
  EmptyList,
  Icon,
  SegmentedControl,
  Select,
  Typography,
} from "@plakar-ui/ui/components";
import { useQuery } from "@tanstack/react-query";
import { createFileRoute } from "@tanstack/react-router";
import {
  createColumnHelper,
  useTable as useReactTable,
} from "@tanstack/react-table";
import clsx from "clsx";
import { z } from "zod";

import { repositoryRunsQueryOptions } from "~/api/kloset/queries";
import { Run, RUN_TYPES, RunTypeSchema } from "~/api/kloset/schema";
import {
  getRunProblem,
  getRunSubject,
  getRunTypeName,
  RUN_STATUS,
} from "~/components/activity/activity.utils";
import { RunDetails } from "~/components/activity/run-details";

export const Route = createFileRoute("/_layout/activity")({
  validateSearch: createPaginationSearchSchema().extend({
    type: RunTypeSchema.optional().catch(undefined),
    problems: z.boolean().optional().catch(undefined),
  }),
  component: Component,
});

const columnHelper = createColumnHelper<AppTableFeatures, Run>();

const columns = columnHelper.columns([
  columnHelper.accessor("timestamp", {
    id: "started",
    header: () => "Started",
    meta: { cellClassName: "md:w-42 page-narrow:w-20" },
    cell: (info) => <CreatedCell date={info.getValue()} />,
  }),
  columnHelper.display({
    id: "type",
    header: () => "Run",
    meta: { cellClassName: "md:w-32" },
    cell: ({ row: { original: run } }) => {
      const status = RUN_STATUS[run.status];
      return (
        <Typography
          as="span"
          size="sm"
          weight="medium"
          className="flex items-center gap-1.5 whitespace-nowrap"
        >
          <Icon type={status.icon} size="sm" className={status.className} />
          <span className="sr-only">{status.label}</span>
          {getRunTypeName(run)}
        </Typography>
      );
    },
  }),
  columnHelper.display({
    id: "subject",
    header: () => "Details",
    meta: { cellClassName: "max-w-0 w-full" },
    cell: ({ row: { original: run } }) => {
      const problem = getRunProblem(run);
      return (
        <span className="flex min-w-0 flex-col">
          <Typography as="span" size="sm" className="truncate">
            {getRunSubject(run)}
          </Typography>
          {problem && (
            <Typography
              as="span"
              size="xs"
              className={clsx("truncate", RUN_STATUS[run.status].className)}
            >
              {problem}
            </Typography>
          )}
        </span>
      );
    },
  }),
  columnHelper.display({
    id: "written",
    header: () => <span className="ml-auto">Written</span>,
    meta: { cellClassName: "min-w-24 text-right max-md:hidden" },
    cell: ({ row: { original: run } }) =>
      run.backup && (
        <Typography
          as="span"
          size="sm"
          className="text-secondary whitespace-nowrap tabular-nums"
        >
          {run.backup.written.Pretty}
        </Typography>
      ),
  }),
  columnHelper.accessor("took", {
    id: "duration",
    header: () => <span className="ml-auto">Duration</span>,
    meta: { cellClassName: "min-w-24 text-right max-md:hidden" },
    cell: (info) => (
      <Typography
        as="span"
        size="sm"
        className="text-secondary whitespace-nowrap tabular-nums"
      >
        {info.getValue().toShortString()}
      </Typography>
    ),
  }),
]);

function Component() {
  const navigate = Route.useNavigate();
  const { page, per_page, type, problems = false } = Route.useSearch();
  const query = useQuery(
    repositoryRunsQueryOptions({
      type,
      problems,
      pagination: { page, perPage: per_page },
    })
  );
  const isFiltered = !!type || problems;

  const paginationState = { pageIndex: page, pageSize: per_page };
  const table = useReactTable({
    features: appTableFeatures,
    data: query.data?.items ?? [],
    rowCount: query.data?.total,
    columns,
    state: { pagination: paginationState },
    enableMultiRowSelection: false,
    getRowId: (run) => String(run.id),
    getRowCanExpand: () => true,
    // A refresh in the background must not close what is being read.
    autoResetExpanded: false,
    manualPagination: true,
    onPaginationChange: (pagination) => {
      const state =
        typeof pagination === "function"
          ? pagination(paginationState)
          : pagination;
      navigate({
        search: (prev) => ({
          ...prev,
          page: prev.per_page !== state.pageSize ? 0 : state.pageIndex,
          per_page: state.pageSize,
        }),
      });
    },
  });

  return (
    <Main
      icon="list-check"
      iconBadgeType="accent"
      title="Activity"
      description="What plakar ran on this store from this machine."
    >
      <PaginatedTable<Run>
        query={query}
        table={table}
        ariaLabel="Runs table"
        getGroup={(run) => dayGroup(run.timestamp)}
        getExpandedContent={(run) => <RunDetails run={run} />}
        getEmptyContent={
          isFiltered
            ? undefined
            : () => (
                <EmptyList
                  illustrationType="default"
                  title="No runs yet"
                  description="Backups, checks, restores, syncs and removals run from this machine appear here."
                />
              )
        }
        filters={
          <>
            <Select
              aria-label="Filter by type"
              placeholder="All types"
              value={type ?? null}
              onChange={(key) =>
                navigate({
                  search: (prev) => ({
                    ...prev,
                    page: 0,
                    type: RUN_TYPES.find(({ id }) => id === key)?.id,
                  }),
                })
              }
              isClearable
              className="min-w-40"
            >
              <Select.ListBox items={RUN_TYPES}>
                {(item) => <Select.Item {...item} />}
              </Select.ListBox>
            </Select>
            <SegmentedControl
              ariaLabel="Result"
              size="md"
              items={[
                { id: "all", label: "All results" },
                { id: "problems", label: "Only problems" },
              ]}
              selectedId={problems ? "problems" : "all"}
              onSelect={(id) =>
                navigate({
                  search: (prev) => ({
                    ...prev,
                    page: 0,
                    problems: id === "problems" || undefined,
                  }),
                })
              }
            />
          </>
        }
      />
    </Main>
  );
}
