import {
  Alert,
  Button as UIButton,
  EmptyList,
  Icon,
  IconButton,
  Menu,
  Pagination as UIPagination,
  SegmentedControl,
  Spinner,
  Toggle,
  Tooltip,
  Typography,
} from "@plakar-ui/ui/components";
import { useQuery } from "@tanstack/react-query";
import { RowSelectionState } from "@tanstack/react-table";
import {
  createColumnHelper,
  useTable as useReactTable,
} from "@tanstack/react-table";
import clsx from "clsx";
import std_path from "path";
import { ReactNode, useMemo, useState } from "react";
import {
  Button,
  Key,
  LinkProps,
  MenuTrigger,
  Popover,
} from "react-aria-components";

import {
  EnrichedChildEntryType,
  enrichGetSnapshotPathChildren,
  GetSnapshotPathQueryOptions,
  SnapshotMailsQueryOptions,
  SnapshotType,
  SnapshotVFSQueryOptions,
  useKlosetAPI,
  VFSEntryType,
} from "@plakar-ui/common/api/kloset";
import {
  appTableFeatures,
  AppTableFeatures,
  DetailsPanel,
  DirectoryPreview,
  DownloadMenuItem,
  FileIcon,
  FilterPanel,
  PaginatedTable,
  SelectedList,
  SnapshotErrorsAlert,
} from "@plakar-ui/common/components";
import { useLocalStorage } from "@plakar-ui/common/hooks";
import { Main, SidePanelLayout } from "@plakar-ui/common/layouts";

import {
  browseViewCounts,
  BrowseViewId,
  emptyBrowseViews,
  emptySearchViews,
  searchViewCounts,
  getBrowseView,
  viewerKind,
  suggestBrowseView,
} from "./browse-views";
import {
  DOCUMENT_FILTERS,
  DocumentFilter,
  matchesDocumentFilter,
} from "./document-filters";
import { EntryMenu } from "./entry-menu";
import { Gallery, GalleryDensity } from "./gallery";
import { Lightbox } from "./lightbox";
import { MailList } from "./mail-list";
import { MainTitle } from "./main-title";
import { MusicPlayer, MusicView } from "./music";
import { EntryMenuContext } from "./use-entry-menu";
import { ViewSwitcher } from "./view-switcher";

type FiltersProps = {
  mime?: DocumentFilter;
  filename: string;
};

type BrowseLayout = "list" | "grid";

const DEFAULT_LAYOUTS: Record<BrowseViewId, BrowseLayout> = {
  all: "list",
  photos: "grid",
  videos: "grid",
  music: "grid",
  documents: "grid",
  mails: "list",
};

type FilesBrowserProps = {
  snapshot: SnapshotType;
  source: number;
  vfsEntry: VFSEntryType;
  page: number;
  perPage: number;
  filters: FiltersProps;
  onPageChange: (page: number, per_page: number) => void;
  // A view given here is kept in the folder opened; left out, the folder
  // opens in the default view.
  onPathChange: (path: string, view?: BrowseViewId) => void;
  onSnapshotChange: (snapshotId: string, preview?: string) => void;
  preview: string;
  onPreviewChange: (value?: string) => void;
  breadcrumb: ReactNode;
  fileBreadcrumb: ReactNode;
  onSearch: (search: string) => void;
  onRemoveFilter: (keys: Set<Key>) => void;
  onApplyFilter: (filters: Record<string, string[] | null>) => void;
  errorPageHref: LinkProps["href"];
  // The menu items an app adds to the snapshot's own. Everything an app alone
  // can answer for lives here -- what a task may do, whether a hold may be
  // placed -- rather than as a prop per item and a second one to gate it.
  actions?: ReactNode;
  onMount?: (mountId: string) => void;
  // The kind of content to browse. Left undefined, the browser picks the view
  // matching what the directory mostly holds; without onViewChange, it keeps
  // the choice to itself.
  view?: BrowseViewId;
  // Picking a kind the directory only holds in subfolders includes them along
  // with the view: recursive is then true.
  onViewChange?: (view: BrowseViewId, recursive?: boolean) => void;
  // Whether a view covers the subfolders too. Left undefined, the browser
  // keeps the choice to itself, as for the view.
  recursive?: boolean;
  onRecursiveChange?: (recursive: boolean) => void;
};

const columnHelper = createColumnHelper<
  AppTableFeatures,
  EnrichedChildEntryType
>();

export function FilesBrowser({
  snapshot,
  source,
  vfsEntry,
  page,
  perPage,
  filters,
  onPageChange,
  onPathChange,
  onSnapshotChange,
  preview,
  onPreviewChange,
  breadcrumb,
  fileBreadcrumb,
  onSearch,
  onRemoveFilter,
  onApplyFilter,
  errorPageHref,
  actions,
  onMount,
  view,
  onViewChange,
  recursive,
  onRecursiveChange,
}: FilesBrowserProps) {
  const [localView, setLocalView] = useState<BrowseViewId>();
  const [localRecursive, setLocalRecursive] = useState(false);
  const [menuPath, setMenuPath] = useState<string | null>(null);
  const [playingPath, setPlayingPath] = useState<string | null>(null);
  const listing = `${vfsEntry.path}:${page}`;
  const [playingListing, setPlayingListing] = useState(listing);
  if (playingListing !== listing) {
    setPlayingListing(listing);
    setPlayingPath(null);
    setMenuPath(null);
  }
  const [lightbox, setLightbox] = useState<{
    path: string;
    followsPreview: boolean;
  } | null>(null);
  const explicitView = view ?? localView;
  const isRecursive = recursive ?? localRecursive;
  const changeView = (next: BrowseViewId) => {
    setLightbox(null);
    setPlayingPath(null);
    const includeSubfolders =
      next !== "all" &&
      !isRecursive &&
      browseViewCounts(vfsEntry)[next] === 0 &&
      browseViewCounts(vfsEntry, true)[next] > 0;
    if (onViewChange) onViewChange(next, includeSubfolders || undefined);
    else {
      setLocalView(next);
      if (includeSubfolders) setLocalRecursive(true);
    }
  };
  const changeRecursive = (next: boolean) => {
    setLightbox(null);
    setPlayingPath(null);
    if (onRecursiveChange) onRecursiveChange(next);
    else setLocalRecursive(next);
  };

  const [layouts, setLayouts] = useLocalStorage<
    Partial<Record<BrowseViewId, BrowseLayout>>
  >("browserLayouts", {});
  const [density, setDensity] = useLocalStorage<GalleryDensity>(
    "browserDensity",
    "medium"
  );

  const { api, repository } = useKlosetAPI();
  // An app without the mailbox endpoint has no Mails view, whatever the URL.
  const activeView =
    explicitView === "mails" && !api.getSnapshotPathMails
      ? "all"
      : (explicitView ?? "all");
  const viewDef = getBrowseView(activeView);
  // The Mails view lists the folder by date: a name search does not apply.
  const isSearching = Boolean(filters.filename) && activeView !== "mails";
  const suggestedView =
    activeView === "all" && !isSearching ? suggestBrowseView(vfsEntry) : "all";

  const search = viewDef.mimes
    ? {
        contentTypes:
          activeView === "documents" && filters.mime
            ? filters.mime.contentTypes
            : viewDef.mimes,
        filename: filters.filename,
        // A view browses the directory itself unless told to include its
        // subfolders; a search from All files covers the whole tree.
        recursive: isRecursive,
      }
    : isSearching
      ? { filename: filters.filename }
      : undefined;

  const query = useQuery({
    ...SnapshotVFSQueryOptions(api, {
      repository,
      snapshot: snapshot.identifier.Value,
      source,
      vfsEntry,
      page,
      perPage,
      search,
    }),
    enabled: activeView !== "mails",
    // Keep showing the previous results while the next ones load, but not
    // those of another kind of content: filtered by this view, they would
    // read as an empty directory until the new results are in.
    placeholderData: (previous, previousQuery) =>
      previousQuery &&
      String(previousQuery.queryKey[2].search?.contentTypes) ===
        String(search?.contentTypes)
        ? previous
        : undefined,
  });

  // Outside the Mails view, only the counts are asked for, and only of a
  // folder whose summary may hold mails (.eml and .fts files).
  const isMailsView = activeView === "mails";
  const folderSummary = vfsEntry.summary?.directory;
  const mayHoldMails =
    (folderSummary?.MIME_other ?? 0) +
      (folderSummary?.MIME_application ?? 0) +
      (folderSummary?.MIME_text ?? 0) >
    0;
  // The endpoint returns 100 mails at most.
  const mailsPerPage = Math.min(perPage, 100);
  const mailsQuery = useQuery({
    ...SnapshotMailsQueryOptions(api, {
      repository,
      snapshot: snapshot.identifier.Value,
      source,
      path: vfsEntry.path,
      pagination: isMailsView
        ? { page, perPage: mailsPerPage }
        : { page: 0, perPage: 0 },
    }),
    enabled: isMailsView || mayHoldMails,
    // Keep the previous page of the same folder while the next one loads; a
    // counts-only answer has no mails to show.
    placeholderData: (previous, previousQuery) => {
      const params = previousQuery?.queryKey[2];
      return isMailsView &&
        params?.path === vfsEntry.path &&
        params.pagination.perPage > 0
        ? previous
        : undefined;
    },
  });
  const mailsCount = mailsQuery.data?.mails ?? 0;
  const mailItems = isMailsView ? (mailsQuery.data?.items ?? []) : [];
  const mailPaths = mailItems.flatMap((item) =>
    item.kind === "mail" ? [item.path] : []
  );
  // The lightbox and the panel need the whole entry, which the mailbox listing
  // does not give: only the previewed mail is fetched.
  const previewedMail = useQuery({
    ...GetSnapshotPathQueryOptions(api, {
      repository,
      source,
      snapshot: snapshot.identifier.Value,
      path: preview,
    }),
    enabled: isMailsView && mailPaths.includes(preview),
  });

  const layout = layouts[activeView] ?? DEFAULT_LAYOUTS[activeView];
  const isListView = layout === "list";
  const showsTable = isListView && !isMailsView;
  const showsSuggestion = suggestedView !== "all" && isListView;
  const changeLayout = (next: BrowseLayout) => {
    setPlayingPath(null);
    setLayouts((previous) => ({ ...previous, [activeView]: next }));
  };
  const openSuggestedView = () => {
    setLayouts((previous) => ({
      ...previous,
      [suggestedView]: "grid",
    }));
    changeView(suggestedView);
  };
  const shownNoun =
    activeView === "documents" && filters.mime
      ? filters.mime.noun
      : viewDef.name.toLowerCase();

  const columns = useMemo(
    () =>
      columnHelper.columns([
        columnHelper.accessor("file_info.name", {
          header: () => "Name",
          cell: ({ row: { original: child } }) => {
            const { mode, name } = child.file_info;
            const isDir = mode.isDir();
            const isFile = mode.isRegular();
            const isLink = mode.isSymlink();
            const errors = child.summary?.Total.errors ?? 0;
            const showError = isDir && name !== ".." && errors > 0;

            // When searching for files, the files returned are flat and might have a
            // different parent path than the current vfsEntry.
            const relativePath = std_path.relative(
              vfsEntry.path,
              child.parent_path
            );

            return (
              <div className="grid grid-cols-[auto_1fr] items-center gap-1">
                <div className="flex h-6 items-center">
                  {isDir && (
                    <>
                      {showError && (
                        <Tooltip
                          label={`${errors} errors in this directory`}
                          offset={4}
                        >
                          <Icon
                            type="md-error"
                            size="xl"
                            className="text-error"
                            role="button"
                          />
                        </Tooltip>
                      )}
                      <Icon type="md-folder" size="xl" />
                    </>
                  )}
                  {isFile && <FileIcon contentType={child.contentType} />}
                  {isLink && <Icon type="md-link" size="xl" />}
                </div>

                {isDir ? (
                  <Typography
                    variant="body"
                    size="sm"
                    className={clsx(
                      "cursor-pointer text-left break-all hover:underline"
                    )}
                    as={Button}
                    onPress={() => {
                      if (isDir) {
                        onPathChange(child.path);
                      }
                    }}
                  >
                    {name}
                  </Typography>
                ) : (
                  <Typography
                    variant="body"
                    size="sm"
                    className="break-all"
                    as="span"
                  >
                    {name}
                  </Typography>
                )}

                {relativePath && query.data?.isSearching && (
                  <Typography
                    variant="body"
                    size="xs"
                    className="text-tertiary col-start-2 w-fit cursor-pointer text-left break-all hover:underline"
                    as={Button}
                    onPress={() => {
                      onPathChange(child.parent_path);
                    }}
                  >
                    {relativePath}
                  </Typography>
                )}
              </div>
            );
          },
        }),

        columnHelper.display({
          id: "size",
          meta: {
            cellClassName: "md:w-[15%]",
          },
          header: () => "Size",
          cell: ({ row: { original: child } }) => {
            // Parent‐dir special case
            if (child.file_info.name === "..") {
              return;
            }

            // Pick the right size object
            const isDir = child.file_info.mode.isDir();
            const sizeObj = isDir
              ? child.summary?.Total.size
              : child.file_info.size;

            // Fallbacks in case size is missing
            const bytes = sizeObj?.Value?.toString() ?? "0";
            const pretty = sizeObj?.Pretty;
            const weightPct = child.weight.directory;
            const suffix = weightPct > 1 ? ` (${weightPct.toFixed(0)}%)` : "";

            return (
              <Tooltip label={`${bytes} bytes`} offset={4}>
                <span className="inline-block" role="button">
                  <Typography
                    variant="body"
                    size="sm"
                    className="text-secondary w-fit whitespace-nowrap"
                  >
                    {pretty}
                    {suffix}
                  </Typography>
                </span>
              </Tooltip>
            );
          },
        }),

        columnHelper.accessor("file_info.mod_time", {
          meta: {
            cellClassName: "md:w-[20%]",
          },
          header: () => "Modified",
          cell: (info) => {
            const modTime = info.getValue();

            // Hide last modified the .. folder
            if (
              info.row.original.file_info.name === ".." ||
              !modTime.toHumanString()
            ) {
              return;
            }

            return (
              <Tooltip label={modTime.Value} offset={4}>
                <span className="inline-block" role="button">
                  <Typography
                    variant="body"
                    size="sm"
                    className="text-secondary"
                  >
                    {modTime.toHumanString()}
                  </Typography>
                </span>
              </Tooltip>
            );
          },
        }),

        columnHelper.display({
          id: "actions",
          meta: {
            cellClassName: "w-px",
          },
          header: () => <span className="sr-only">Actions</span>,
          cell: ({ row }) => {
            const child = row.original;
            if (child.file_info.name === "..") {
              return;
            }

            return (
              <EntryMenu
                snapshot={snapshot.identifier.Value}
                source={source}
                entry={child}
                isSelected={row.getIsSelected()}
                onToggleSelected={() => row.toggleSelected()}
                onOpen={() =>
                  child.file_info.mode.isDir()
                    ? onPathChange(child.path)
                    : onPreviewChange(child.path)
                }
              />
            );
          },
        }),
      ]),
    [
      onPathChange,
      onPreviewChange,
      query.data?.isSearching,
      snapshot.identifier.Value,
      source,
      vfsEntry.path,
    ]
  );

  const paginationState = {
    pageIndex: page,
    pageSize: perPage,
  };

  const [selected, setSelected] = useState<EnrichedChildEntryType[]>([]);

  // Build a RowSelectionState object from the selected entries. This object
  // contains the names of the selected entries as keys, and "true" as
  // value.
  const rowSelection = selected.reduce((acc, item) => {
    acc[item.path] = true;
    return acc;
  }, {} as RowSelectionState);

  // The search endpoint matches content types loosely when it does not recurse
  // (documents ask for all of application/), so views filter what comes back.
  const items = (query.data?.items ?? []).filter(
    (item) =>
      activeView === "all" ||
      (!item.file_info.mode.isDir() &&
        viewDef.matches(item.contentType) &&
        (!filters.mime ||
          matchesDocumentFilter(filters.mime, item.contentType)))
  );
  const table = useReactTable({
    features: appTableFeatures,
    data: activeView === "all" ? (query.data?.items ?? []) : items,
    rowCount: query.data?.total,
    columns,
    state: {
      pagination: paginationState,
      rowSelection,
    },

    enableMultiRowSelection: true,
    // Disable row selection for the ".." entry.
    enableRowSelection: (row) => {
      return row.original.file_info.name !== "..";
    },

    onRowSelectionChange: (updaterFn) => {
      // newSelection is an object with the checksums of the selected entries as keys, and "true" as value.
      const newSelection =
        typeof updaterFn === "function" ? updaterFn(rowSelection) : updaterFn;

      // Build the new selected items array. For each entry in newSelection:
      // * Try to find it in the current selected array. If it's found, return
      // the item. The item might be from the current page or from the previous
      // pages.
      // * If the item is not found, it means it's a new item that was selected
      // on the current page. In this case, try to find it in the current page
      // data.

      setSelected((prev) =>
        Object.keys(newSelection)
          .map((fullpath) => {
            return (
              prev.find((item) => fullpath === item.path) ||
              query.data?.items.find((item) => fullpath === item.path)
            );
          })
          .filter((v) => v !== undefined)
      );
    },
    getRowId: (row) => row.path,
    manualPagination: true,
    onPaginationChange: (pagination) => {
      const state =
        typeof pagination === "function"
          ? pagination(paginationState)
          : pagination;

      onPageChange(state.pageIndex, state.pageSize);
    },
  });

  const currentIndex = items.findIndex((item) => item.path === preview);
  const previewEntry = isMailsView
    ? previewedMail.data &&
      enrichGetSnapshotPathChildren(vfsEntry, [previewedMail.data.item])[0]
    : currentIndex === -1
      ? undefined
      : items[currentIndex];

  // The files the panel steps through, folders left out.
  const filePaths = isMailsView
    ? mailPaths
    : items.flatMap((item) => (item.file_info.mode.isDir() ? [] : [item.path]));
  const fileIndex = filePaths.indexOf(preview);
  // A preview off the list steps to its first file, as the table does.
  const nextPath = filePaths[fileIndex + 1];
  const previousPath = fileIndex > 0 ? filePaths[fileIndex - 1] : undefined;
  const isNextDisabled = nextPath === undefined;
  const isPreviousDisabled = previousPath === undefined;

  const handleNextFile = () => {
    if (nextPath) onPreviewChange(nextPath);
  };

  const handlePreviousFile = () => {
    if (previousPath) onPreviewChange(previousPath);
  };

  const selectedPaths = new Set(selected.map((item) => item.path));
  const toggleSelected = (entry: EnrichedChildEntryType) =>
    setSelected((prev) =>
      prev.some((item) => item.path === entry.path)
        ? prev.filter((item) => item.path !== entry.path)
        : [...prev, entry]
    );

  const lightboxSource = isMailsView && previewEntry ? [previewEntry] : items;
  const lightboxEntry = lightbox
    ? lightboxSource.find((item) => item.path === lightbox.path)
    : undefined;
  const lightboxKind = lightboxEntry && viewerKind(lightboxEntry.contentType);
  const lightboxItems = lightboxKind
    ? lightboxSource.filter(
        (item) =>
          !item.file_info.mode.isDir() &&
          viewerKind(item.contentType) === lightboxKind
      )
    : [];
  const lightboxIndex = lightboxItems.findIndex(
    (item) => item.path === lightbox?.path
  );
  if (lightbox && lightboxIndex === -1) {
    setLightbox(null);
  }
  const openEntry = (
    entry: EnrichedChildEntryType,
    { followPreview = false } = {}
  ) => {
    if (viewerKind(entry.contentType) === null) {
      onPreviewChange(entry.path);
      return;
    }
    setPlayingPath(null);
    setLightbox({ path: entry.path, followsPreview: followPreview });
  };
  const changeLightboxIndex = (index: number) => {
    const { path } = lightboxItems[index];
    setLightbox((current) => current && { ...current, path });
    if (lightbox?.followsPreview) {
      onPreviewChange(path);
    }
  };

  const suggestedViewDef = getBrowseView(suggestedView);
  // In a view, the view is the type filter: only the name search remains.
  const filterBar = (
    <div className="flex w-full flex-col gap-2">
      <FilterPanel>
        <FilterPanel.Search
          value={filters.filename}
          onSearch={onSearch}
          isLoading={query.isFetching}
          aria-label="Search files"
          placeholder={
            activeView === "all"
              ? "Search by name or *.txt"
              : `Search ${viewDef.name.toLowerCase()} by name`
          }
        />
        {activeView === "documents" && (
          <FilterPanel.Groups>
            <FilterPanel.Group label="Format">
              <SegmentedControl
                size="md"
                ariaLabel="Document format"
                items={[
                  { id: "all", label: "All" },
                  ...DOCUMENT_FILTERS.map(({ id, name, icon }) => ({
                    id,
                    label: name,
                    icon,
                  })),
                ]}
                selectedId={filters.mime?.id ?? "all"}
                onSelect={(id) =>
                  id === "all"
                    ? onRemoveFilter(new Set(["mime"]))
                    : onApplyFilter({ mime: [id] })
                }
              />
            </FilterPanel.Group>
          </FilterPanel.Groups>
        )}
      </FilterPanel>
      {showsSuggestion && (
        <div className="flex flex-wrap items-center gap-x-2">
          <Typography size="xs" className="text-tertiary">
            This folder mostly holds {suggestedViewDef.name.toLowerCase()}.
          </Typography>
          <UIButton
            size="sm"
            variant="accent-quaternary"
            leftIcon={suggestedViewDef.icon}
            onPress={openSuggestedView}
          >
            View as {suggestedViewDef.name}
          </UIButton>
        </div>
      )}
    </div>
  );

  const summaryCounts = isSearching
    ? query.data?.contentTypes && searchViewCounts(query.data.contentTypes)
    : browseViewCounts(vfsEntry, isRecursive);
  const viewCounts = summaryCounts && { ...summaryCounts, mails: mailsCount };
  const emptyViews = isSearching
    ? viewCounts && emptySearchViews(viewCounts)
    : emptyBrowseViews(vfsEntry);
  emptyViews?.delete(activeView);
  const hiddenViews = new Set<BrowseViewId>(
    mailsCount > 0 || isMailsView ? [] : ["mails"]
  );
  const subfolders = vfsEntry.summary?.directory.directories ?? 0;

  const listTotal = isMailsView ? mailsQuery.data?.total : query.data?.total;
  const listPerPage = isMailsView ? mailsPerPage : perPage;
  const hasNextPage =
    listTotal !== undefined && (page + 1) * listPerPage < listTotal;

  return (
    <EntryMenuContext value={{ openPath: menuPath, setOpenPath: setMenuPath }}>
      <SidePanelLayout
        main={
          <Main
            title={<MainTitle snapshot={snapshot} source={source} />}
            isLoading={isMailsView ? mailsQuery.isFetching : query.isFetching}
            breadcrumb={breadcrumb}
            controls={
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
                      paths={[vfsEntry.path]}
                      label="Download this folder"
                    />
                    {actions}
                  </Menu>
                </Popover>
              </MenuTrigger>
            }
          >
            <div className="flex flex-col gap-4">
              {fileBreadcrumb}

              <div className={clsx(selected.length > 0 && "mb-18")}>
                <div className="flex flex-col gap-4">
                  <DirectoryPreview
                    snapshot={snapshot}
                    source={source}
                    childEntry={vfsEntry}
                    onSnapshotChange={onSnapshotChange}
                  />

                  {vfsEntry.summary && vfsEntry.summary.Total.errors > 0 && (
                    <SnapshotErrorsAlert
                      href={errorPageHref}
                      vfsEntry={vfsEntry}
                    />
                  )}

                  <div className="flex flex-col gap-3">
                    <div className="border-secondary flex flex-col gap-2 md:flex-row md:flex-wrap md:items-center md:justify-between md:gap-3 md:border-b">
                      <ViewSwitcher
                        className="border-secondary border-b md:border-b-0"
                        view={activeView}
                        counts={viewCounts}
                        emptyViews={emptyViews}
                        hiddenViews={hiddenViews}
                        onChange={changeView}
                      />
                      <div className="flex items-center justify-between gap-3 md:ml-auto md:justify-end">
                        {activeView !== "all" &&
                          !isMailsView &&
                          subfolders > 0 && (
                            <Toggle
                              className="whitespace-nowrap"
                              isSelected={isRecursive}
                              onChange={changeRecursive}
                              title={
                                subfolders === 1
                                  ? "Include the subfolder"
                                  : `Include the ${subfolders} subfolders`
                              }
                            />
                          )}
                        {!isMailsView && (
                          <SegmentedControl
                            ariaLabel="Layout"
                            hideLabels
                            items={[
                              { id: "list", label: "List", icon: "list" },
                              {
                                id: "grid",
                                label: "Grid",
                                icon: "grid",
                              },
                            ]}
                            selectedId={layout}
                            onSelect={(id) =>
                              changeLayout(id === "grid" ? "grid" : "list")
                            }
                          />
                        )}
                      </div>
                    </div>
                  </div>

                  {!showsTable && (
                    <div className="flex flex-col gap-4">
                      {!isMailsView && filterBar}
                      {isMailsView ? (
                        mailsQuery.isPending ? (
                          <Spinner size="2xl" className="p-10" />
                        ) : mailsQuery.isError ? (
                          <Alert
                            variant="error"
                            title="Unable to list the mails of this folder"
                          >
                            {mailsQuery.error.message}
                          </Alert>
                        ) : mailItems.length === 0 ? (
                          <EmptyList
                            size="sm"
                            title="No mails here"
                            description="This folder holds no mails."
                          />
                        ) : (
                          <MailList
                            items={mailItems}
                            selectedPath={preview}
                            onOpenFolder={(path) => onPathChange(path, "mails")}
                            onOpenMail={onPreviewChange}
                          />
                        )
                      ) : query.isPending ? (
                        <Spinner size="2xl" className="p-10" />
                      ) : query.isError ? (
                        <Alert
                          variant="error"
                          title="Unable to list this folder"
                        >
                          {query.error.message}
                        </Alert>
                      ) : items.length === 0 ? (
                        <EmptyList
                          size="sm"
                          title={
                            activeView === "all"
                              ? isSearching
                                ? "Nothing matches this search"
                                : "This folder is empty"
                              : isSearching
                                ? `No ${shownNoun} match this search`
                                : `No ${shownNoun} here`
                          }
                          description={
                            isSearching
                              ? "Try another name."
                              : activeView === "all"
                                ? "It holds no files or folders."
                                : isRecursive
                                  ? `This folder and its subfolders hold no ${shownNoun}.`
                                  : `This folder holds no ${shownNoun}.`
                          }
                        />
                      ) : activeView === "music" && !isListView ? (
                        <MusicView
                          snapshot={snapshot.identifier.Value}
                          source={source}
                          tracks={items}
                          basePath={vfsEntry.path}
                          selected={selectedPaths}
                          onToggleSelected={toggleSelected}
                          playingPath={playingPath}
                          onPlay={setPlayingPath}
                        />
                      ) : (
                        <Gallery
                          snapshot={snapshot.identifier.Value}
                          source={source}
                          view={activeView}
                          entries={items}
                          basePath={vfsEntry.path}
                          density={density}
                          onDensityChange={setDensity}
                          selected={selectedPaths}
                          onToggleSelected={toggleSelected}
                          onOpen={openEntry}
                          onOpenDirectory={onPathChange}
                        />
                      )}
                      <UIPagination
                        currentPage={page}
                        onPrev={
                          page > 0
                            ? () => onPageChange(page - 1, perPage)
                            : undefined
                        }
                        onNext={
                          hasNextPage
                            ? () => onPageChange(page + 1, perPage)
                            : undefined
                        }
                        onPageSizeChange={(size) => onPageChange(0, size)}
                        total={{
                          count: listTotal,
                          perPage: listPerPage,
                        }}
                      />
                    </div>
                  )}

                  {showsTable && (
                    <PaginatedTable<EnrichedChildEntryType>
                      query={query}
                      table={table}
                      softSelectionState={[
                        previewEntry ?? null,
                        (entry) => {
                          if (entry) {
                            onPreviewChange(entry.path);
                          }
                        },
                      ]}
                      isSoftSelectionEnabledForRow={(row) =>
                        !row.file_info.mode.isDir()
                      }
                      filters={filterBar}
                      ariaLabel="Restore point files table"
                      onRowContextMenu={(entry, event) => {
                        if (entry.file_info.name === "..") return;
                        event.preventDefault();
                        setMenuPath(entry.path);
                      }}
                    />
                  )}
                </div>

                <div className="pointer-events-none absolute inset-x-0 bottom-[calc(var(--pagination-height)+0.75rem)] flex flex-col items-center gap-2 px-3 *:pointer-events-auto">
                  {activeView === "music" && !isListView && (
                    <MusicPlayer
                      snapshot={snapshot.identifier.Value}
                      source={source}
                      tracks={items}
                      playingPath={playingPath}
                      onPlay={setPlayingPath}
                    />
                  )}
                  {selected.length > 0 && (
                    <SelectedList
                      snapshot={snapshot}
                      childEntries={selected}
                      removeSelection={() => setSelected([])}
                    />
                  )}
                </div>
              </div>
            </div>
            {lightboxIndex >= 0 && (
              <Lightbox
                snapshot={snapshot}
                source={source}
                items={lightboxItems}
                index={lightboxIndex}
                onIndexChange={changeLightboxIndex}
                onClose={() => setLightbox(null)}
              />
            )}
          </Main>
        }
        sidebar={
          preview &&
          lightboxIndex < 0 && (
            <DetailsPanel
              snapshot={snapshot}
              source={source}
              path={preview}
              onSnapshotChange={onSnapshotChange}
              onMount={onMount}
              onExpand={
                previewEntry && viewerKind(previewEntry.contentType)
                  ? () => openEntry(previewEntry, { followPreview: true })
                  : undefined
              }
            />
          )
        }
        controls={[
          {
            icon: "chevron-down",
            tooltip: "Next file",
            isDisabled: isNextDisabled,
            onPress: handleNextFile,
          },
          {
            icon: "chevron-up",
            tooltip: "Previous file",
            isDisabled: isPreviousDisabled,
            onPress: handlePreviousFile,
          },
        ]}
        onCollapse={() => onPreviewChange(undefined)}
      />
    </EntryMenuContext>
  );
}
