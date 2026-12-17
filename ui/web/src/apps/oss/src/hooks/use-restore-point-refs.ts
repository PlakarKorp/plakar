import {
  RepositorySnapshotsQueryOptions,
  useKlosetAPI,
} from "@plakar-ui/common/api/kloset";
import { useQuery } from "@tanstack/react-query";
import { ToOptions } from "@tanstack/react-router";
import { useEffect, useMemo, useRef } from "react";

import { ChatMessage } from "./use-assistant-chat";

export type RestorePointRef = {
  id: string;
  link: ToOptions;
  // Its place in the list of restore points, latest first.
  index: number;
};

const SHORT_ID = /\b[0-9a-f]{8}\b/g;
// The API finds no restore point by its short ID: look among the latest ones.
const LATEST = 200;

// The short IDs the answers name and the commands returned. A model can make
// up the others.
function findShortIds(messages: ChatMessage[]): string[] {
  const read = new Set<string>();
  const named = new Set<string>();
  for (const message of messages) {
    if (message.role === "user") {
      continue;
    }
    for (const part of message.parts) {
      if (part.type === "text") {
        part.text.match(SHORT_ID)?.forEach((id) => named.add(id));
      } else if (!part.call.isError) {
        // The output is JSON: its line breaks are escaped.
        part.call.output
          ?.replace(/\\[nt]/g, " ")
          .match(SHORT_ID)
          ?.forEach((id) => read.add(id));
      }
    }
  }
  return [...named].filter((id) => read.has(id));
}

/** Finds the restore points the answers name by their short ID. */
export function useRestorePointRefs(
  messages: ChatMessage[],
  isStreaming: boolean
): Map<string, RestorePointRef> {
  const { api, repository } = useKlosetAPI();
  const shortIds = useMemo(() => findShortIds(messages).join(), [messages]);
  const { data, refetch } = useQuery({
    ...RepositorySnapshotsQueryOptions(api, {
      repository,
      pagination: { page: 0, perPage: LATEST },
    }),
    enabled: shortIds !== "",
    // The server reads every restore point to answer: see below.
    staleTime: Infinity,
  });

  const refs = useMemo(() => {
    const wanted = new Set(shortIds.split(","));
    return new Map(
      data?.items.flatMap((snapshot, index) => {
        const shortId = snapshot.identifier.toHumanString();
        const link: ToOptions = {
          to: "/snapshots/$snapshotId/$source/browse",
          params: { snapshotId: snapshot.identifier.Value, source: 0 },
          search: { path: snapshot.sources[0].importer.directory.Value },
        };
        return wanted.has(shortId)
          ? [[shortId, { id: snapshot.identifier.Value, link, index }] as const]
          : [];
      })
    );
  }, [data, shortIds]);

  // An answer can name a restore point made since the list was read. Those still
  // missing after that are older than the list, or no restore points.
  const lookedUpRef = useRef(new Set<string>());
  useEffect(() => {
    if (!data || isStreaming || shortIds === "") {
      return;
    }
    const missing = shortIds
      .split(",")
      .filter((id) => !refs.has(id) && !lookedUpRef.current.has(id));
    if (missing.length > 0) {
      missing.forEach((id) => lookedUpRef.current.add(id));
      void refetch();
    }
  }, [data, isStreaming, shortIds, refs, refetch]);

  return refs;
}
