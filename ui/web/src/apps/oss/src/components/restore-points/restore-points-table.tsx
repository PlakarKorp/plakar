import {
  GetRepositorySnapshotsSchema,
  RepositoryImporterTypesQueryOptions,
  SnapshotType,
  useKlosetAPI,
} from "@plakar-ui/common/api/kloset";
import {
  AppTableFeatures,
  appTableFeatures,
  CreatedCell,
  CreatedRangeFilter,
  dayGroup,
  DownloadMenuItem,
  FilterPanel,
  PaginatedTable,
} from "@plakar-ui/common/components";
import { useDebouncedSearch } from "@plakar-ui/common/hooks";
import {
  ComboBox,
  Errors,
  IconButton,
  Id,
  Menu,
  Select,
  Tag,
  TagOverflowList,
  Typography,
} from "@plakar-ui/ui/components";
import { useQuery, UseQueryResult } from "@tanstack/react-query";
import { RowSelectionState } from "@tanstack/react-table";
import {
  createColumnHelper,
  useTable as useReactTable,
} from "@tanstack/react-table";
import { useState } from "react";
import { MenuTrigger, Popover } from "react-aria-components";
import { z } from "zod";

import { RestorePointsSearch } from "./restore-points-search";

import { repositoryFacetsQueryOptions } from "~/api/kloset/queries";

type SearchProps = {
  search: RestorePointsSearch;
  /** Called with the parameters to change, the others keep their value. */
  onSearchChange: (patch: Partial<RestorePointsSearch>) => void;
};

type RestorePointsTableProps = SearchProps & {
  query: UseQueryResult<z.infer<typeof GetRepositorySnapshotsSchema>>;
  /** Whether a row opens its restore point. */
  browsable: boolean;
  /** Number of restore points before the filters apply. */
  total: number;
};

export function RestorePointsTable({
  query,
  search,
  onSearchChange,
  browsable,
  total,
}: RestorePointsTableProps) {
  const [rowSelection, setRowSelection] = useState<RowSelectionState>({});

  const columnHelper = createColumnHelper<AppTableFeatures, SnapshotType>();

  const columns = columnHelper.columns([
    columnHelper.accessor("timestamp", {
      id: "created",
      header: () => "Created",
      meta: { cellClassName: "md:w-42" },
      cell: (info) => <CreatedCell date={info.getValue()} />,
    }),
    columnHelper.display({
      id: "identifier",
      header: () => "Restore point",
      cell: ({ row: { original: snapshot } }) => (
        <span className="flex items-center gap-2 whitespace-nowrap">
          <Id value={snapshot.identifier.Value} className="text-secondary" />
          <Errors length={snapshot.total.errors} />
        </span>
      ),
    }),
    columnHelper.display({
      id: "source",
      header: () => "Source",
      meta: { cellClassName: "max-w-0 md:min-w-64" },
      cell: ({ row: { original: snapshot } }) => {
        const [source, ...others] = snapshot.sources;
        if (!source) return null;
        const tags = snapshot.tags.filter((tag) => tag.trim());
        return (
          <span className="flex min-w-0 items-center gap-2">
            <Tag variant="source" radius="sqrt" size="sm" className="shrink-0">
              {source.importer.type.toUpperCase()}
            </Tag>
            <Typography
              as="span"
              size="sm"
              weight="medium"
              className="shrink-0"
            >
              {source.importer.origin}
            </Typography>
            <Typography
              as="span"
              size="xs"
              monospace
              className="text-quaternary truncate max-md:hidden"
            >
              {source.importer.directory.toHumanString()}
            </Typography>
            {others.length > 0 && (
              <Typography
                as="span"
                size="xs"
                className="text-tertiary shrink-0"
              >
                +{others.length}
              </Typography>
            )}
            {tags.length > 0 && (
              <TagOverflowList
                items={tags}
                size="xs"
                radius="sqrt"
                variant="blue_borderless"
                className="pointer-events-none basis-1/2 gap-1"
              />
            )}
          </span>
        );
      },
    }),
    columnHelper.accessor("duration", {
      header: () => <span className="ml-auto">Duration</span>,
      meta: { cellClassName: "w-20 text-right max-md:hidden" },
      cell: (info) => (
        <Typography as="span" size="sm" className="text-secondary tabular-nums">
          {info.getValue().toShortString()}
        </Typography>
      ),
    }),
    columnHelper.accessor("total.size.Pretty", {
      id: "size",
      header: () => <span className="ml-auto">Size</span>,
      meta: { cellClassName: "w-20 text-right max-md:hidden" },
      cell: (info) => (
        <Typography as="span" size="sm" className="text-secondary tabular-nums">
          {info.getValue()}
        </Typography>
      ),
    }),
    columnHelper.accessor("total.files", {
      id: "items",
      header: () => <span className="ml-auto">Items</span>,
      meta: { cellClassName: "w-18 text-right max-md:hidden" },
      cell: (info) => (
        <Typography as="span" size="sm" className="text-secondary tabular-nums">
          {info.getValue().toLocaleString("en-US")}
        </Typography>
      ),
    }),
    columnHelper.display({
      id: "actions",
      header: () => <span className="sr-only">Actions</span>,
      meta: { cellClassName: "w-14" },
      cell: ({ row: { original: snapshot } }) => {
        return (
          <MenuTrigger>
            <IconButton
              icon="ellipsis"
              aria-label="More"
              variant="tertiary"
              className="cursor-pointer"
            />
            <Popover placement="bottom end" offset={4}>
              <Menu>
                <DownloadMenuItem
                  snapshotId={snapshot.identifier.Value}
                  paths={[snapshot.sources[0].importer.directory.Value]}
                />
                <Menu.Item
                  leftIcon="not-equal"
                  label="Compare with previous"
                  href={{
                    to: "/compare",
                    search: { b: snapshot.identifier.Value },
                  }}
                />
              </Menu>
            </Popover>
          </MenuTrigger>
        );
      },
    }),
  ]);

  const paginationState = {
    pageIndex: search.page,
    pageSize: search.per_page,
  };

  const table = useReactTable({
    features: appTableFeatures,
    data: query.data?.items ?? [],
    rowCount: query.data?.total,
    columns,
    state: {
      pagination: paginationState,
      rowSelection,
    },
    onRowSelectionChange: setRowSelection,
    enableMultiRowSelection: false, // Only allow single row selection
    onPaginationChange: (pagination) => {
      const state =
        typeof pagination === "function"
          ? pagination(paginationState)
          : pagination;
      onSearchChange({
        page: search.per_page !== state.pageSize ? 0 : state.pageIndex,
        per_page: state.pageSize,
      });
    },
    manualPagination: true,
  });

  return (
    <PaginatedTable<SnapshotType>
      query={query}
      table={table}
      filters={
        <SnapshotFilters
          search={search}
          onSearchChange={onSearchChange}
          shown={query.data?.total}
          total={total}
        />
      }
      getGroup={(snapshot) => dayGroup(snapshot.timestamp)}
      getLink={
        !browsable
          ? undefined
          : (snapshot) => ({
              to: "/snapshots/$snapshotId/$source/browse",
              params: {
                snapshotId: snapshot.identifier.Value,
                source: 0,
              },
              search: {
                path: snapshot.sources[0].importer.directory.Value,
              },
            })
      }
      ariaLabel="Restore points table"
    />
  );
}

const CLEARED_FILTERS = {
  importer: "",
  tag: "",
  path: "",
  created: undefined,
  since: undefined,
  before: undefined,
};

function SnapshotFilters({
  search,
  onSearchChange,
  shown,
  total,
}: SearchProps & {
  shown: number | undefined;
  total: number;
}) {
  const { data: facets } = useQuery(repositoryFacetsQueryOptions());

  const onChange = (patch: Partial<typeof search>) =>
    onSearchChange({ page: 0, ...patch });
  const isFiltered = Object.keys(CLEARED_FILTERS).some(
    (key) => !!search[key as keyof typeof CLEARED_FILTERS]
  );

  return (
    <FilterPanel>
      <FilterPanel.Groups>
        <FilterPanel.Group label="Created">
          <CreatedRangeFilter search={search} onChange={onChange} />
        </FilterPanel.Group>
        <FilterPanel.Group label="Source type">
          <ImporterTypeFilter search={search} onChange={onChange} />
        </FilterPanel.Group>
        <FilterPanel.Group label="Tag">
          <Select
            aria-label="Filter by tag"
            placeholder="All tags"
            value={search.tag || null}
            onChange={(key) => onChange({ tag: key ? String(key) : "" })}
            isClearable
            isDisabled={!search.tag && !facets?.tags.length}
            selectedFallbackOption={
              search.tag ? { id: search.tag, name: search.tag } : undefined
            }
            className="min-w-48 max-md:w-full"
          >
            <Select.ListBox
              items={facets?.tags.map((tag) => ({ id: tag, name: tag })) ?? []}
            >
              {(item) => <Select.Item {...item} />}
            </Select.ListBox>
          </Select>
        </FilterPanel.Group>
        <FilterPanel.Group label="Path">
          <PathFilter
            value={search.path}
            paths={facets?.paths ?? []}
            onChange={(path) => onChange({ path })}
          />
        </FilterPanel.Group>
      </FilterPanel.Groups>
      <FilterPanel.Footer
        shown={shown}
        total={total}
        noun="restore points"
        onClear={isFiltered ? () => onChange(CLEARED_FILTERS) : undefined}
      />
    </FilterPanel>
  );
}

function PathFilter({
  value,
  paths,
  onChange,
}: {
  value: string;
  paths: string[];
  onChange: (path: string) => void;
}) {
  const input = useDebouncedSearch(value, onChange);

  return (
    <ComboBox
      aria-label="Filter by path"
      placeholder="Any path"
      allowsCustomValue
      inputValue={input.value}
      onInputChange={input.change}
      className="min-w-64 max-md:w-full"
    >
      {paths.map((path) => (
        <ComboBox.Item key={path} id={path} name={path} />
      ))}
    </ComboBox>
  );
}

function ImporterTypeFilter({
  search,
  onChange,
}: {
  search: RestorePointsSearch;
  onChange: (patch: Partial<RestorePointsSearch>) => void;
}) {
  const { api } = useKlosetAPI();

  const { data, isPending } = useQuery(
    RepositoryImporterTypesQueryOptions(api, { repository: undefined })
  );

  const options =
    data?.items.map((entry) => ({ id: entry.name, name: entry.name })) || [];

  return (
    <Select
      aria-label="Filter by source type"
      placeholder="All source types"
      value={search.importer || null}
      onChange={(key) => onChange({ importer: key ? String(key) : "" })}
      isClearable
      isPending={isPending}
      // A type from the URL stays clearable even when none can be listed.
      isDisabled={!search.importer && options.length === 0}
      isInvalid={
        !!search.importer &&
        !isPending &&
        !options.some((o) => o.id === search.importer)
      }
      selectedFallbackOption={
        search.importer
          ? { id: search.importer, name: search.importer }
          : undefined
      }
      className="min-w-48 max-md:w-full"
    >
      <Select.ListBox items={options}>
        {(item) => <Select.Item {...item} />}
      </Select.ListBox>
    </Select>
  );
}
