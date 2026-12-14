import {
  Alert,
  Icon,
  IconButton,
  Spinner,
  Tab,
  Typography,
} from "@plakar-ui/ui/components";
import { useInfiniteQuery, useQuery } from "@tanstack/react-query";
import clsx from "clsx";
import std_path from "path";
import { useState } from "react";

import { ContentType, Number } from "@plakar-ui/common/api/enrich";
import {
  GetSnapshotPathQueryOptions,
  RepositoryLocatePathnameQueryOptions,
  SnapshotType,
  useKlosetAPI,
  VFSEntryType,
} from "@plakar-ui/common/api/kloset";
import {
  Details,
  FileIcon,
  FileSummary,
  Timeline,
} from "@plakar-ui/common/components";

import { useEntryURL } from "./use-entry-url";
import { EntryViewer } from "./viewer";

type DetailsPanelProps = {
  snapshot: SnapshotType;
  source: number;
  path: string;
  onSnapshotChange: (snapshotId: string, preview?: string) => void;
  onMount?: (mountId: string) => void;
  onExpand?: () => void;
};

export function DetailsPanel({
  snapshot,
  source,
  path,
  onSnapshotChange,
  onMount,
  onExpand,
}: DetailsPanelProps) {
  const { api, repository } = useKlosetAPI();
  const query = useQuery(
    GetSnapshotPathQueryOptions(api, {
      repository,
      source,
      snapshot: snapshot.identifier.Value,
      path,
    })
  );

  if (query.isPending) {
    return <Spinner />;
  }

  if (query.isError) {
    return (
      <div className="p-4">
        <Alert variant="error" title="Unable to preview file">
          {query.error.message}
        </Alert>
      </div>
    );
  }

  return (
    <PanelContent
      snapshot={snapshot}
      source={source}
      vfsEntry={query.data.item}
      onSnapshotChange={onSnapshotChange}
      onMount={onMount}
      onExpand={onExpand}
    />
  );
}

type PanelContentProps = {
  snapshot: SnapshotType;
  source: number;
  vfsEntry: VFSEntryType;
  onSnapshotChange: (snapshotId: string, preview?: string) => void;
  onMount?: (mountId: string) => void;
  onExpand?: () => void;
};

function PanelContent({
  snapshot,
  source,
  vfsEntry,
  onSnapshotChange,
  onMount,
  onExpand,
}: PanelContentProps) {
  const { api, repository } = useKlosetAPI();
  const { getUrl } = useEntryURL({
    snapshot: snapshot.identifier.Value,
    source,
    path: vfsEntry.path,
    enabled: vfsEntry.file_info.mode.isRegular(),
  });
  const query = useInfiniteQuery(
    RepositoryLocatePathnameQueryOptions(api, snapshot, source, vfsEntry, {
      repository,
      pagination: {
        page: 0,
        perPage: 5,
      },
    })
  );

  const nbVersions = Number(query.data?.pages[0].response.total || 0);
  // A mail reads first as a mail: the file data moves to its own tab, and the
  // actions to the tab row. The tab ids stay those of the other files, so the
  // tab picked stays picked from one file to the next.
  const isMail = ContentType(vfsEntry.contentType).resolved === "email";

  const items = [
    {
      id: "preview",
      title: isMail ? "Mail" : "Preview",
      content: (
        <EntryViewer
          variant="panel"
          snapshot={snapshot}
          source={source}
          entry={vfsEntry}
          onMount={onMount}
          onExpand={isMail ? undefined : onExpand}
        />
      ),
    },
    {
      id: "timeline",
      title: "Timeline",
      tag: nbVersions.Value ? nbVersions.Pretty : undefined,
      content: (
        <div className="p-4">
          <Timeline
            snapshot={snapshot}
            source={source}
            vfsEntry={vfsEntry}
            onSnapshotChange={onSnapshotChange}
          />
        </div>
      ),
    },
    {
      id: "details",
      title: isMail ? "File" : "Details",
      content: (
        <div className="flex flex-col gap-4 p-4">
          {isMail && <FileSummary vfsEntry={vfsEntry} />}
          <Details snapshot={snapshot} preview={vfsEntry} />
        </div>
      ),
    },
  ] as const;

  const [selected, setSelected] = useState<string>(items[0].id);

  const { mode } = vfsEntry.file_info;
  const isFile = mode.isRegular();
  const isLink = mode.isSymlink();

  const downloadButton = (
    <IconButton
      aria-label="Download file"
      tooltip="Download file"
      icon="download"
      variant="tertiary"
      size="sm"
      href={getUrl?.({ download: true })}
      isDisabled={!getUrl}
      download
    />
  );

  return (
    <div className={clsx("flex h-full flex-col", !isMail && "gap-4")}>
      {!isMail && (
        <>
          <div className="flex items-center justify-between px-4">
            <Typography
              as="h2"
              className="text-primary flex items-center gap-2"
            >
              {isFile && <FileIcon contentType={vfsEntry.contentType} />}
              {isLink && <Icon type="md-link" size="xl" />}
              {std_path.basename(vfsEntry.path)}
            </Typography>
            {downloadButton}
          </div>
          <div className="hidden md:block">
            <FileSummary vfsEntry={vfsEntry} />
          </div>
        </>
      )}
      <Tab
        ariaLabel={isMail ? "Mail tabs" : "Preview tabs"}
        variant="underlined"
        items={items}
        className="flex h-full min-h-0 flex-col"
        selected={selected}
        onSelectionChange={(id) => setSelected(String(id))}
        action={
          isMail && (
            <div className="flex items-center gap-1 pr-2">
              {onExpand && (
                <IconButton
                  aria-label="Open in viewer"
                  tooltip="Open in viewer"
                  icon="arrow-up-right"
                  variant="tertiary"
                  size="sm"
                  onPress={onExpand}
                />
              )}
              {downloadButton}
            </div>
          )
        }
      />
    </div>
  );
}
