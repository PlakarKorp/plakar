import { klosetKeys } from "@plakar-ui/common/api/kloset";
import { keepPreviousData, queryOptions } from "@tanstack/react-query";

import {
  getRepositoryAnalytics,
  getRepositoryFacets,
  getRepositoryRuns,
  GetRepositoryRunsParams,
} from "./api";

export const repositoryFacetsQueryOptions = () =>
  queryOptions({
    queryKey: [...klosetKeys.all(), "repository.facets"],
    // A full pass over the snapshots: no need to redo it on every mount.
    staleTime: 60 * 1000,
    queryFn: getRepositoryFacets,
  });

export const repositoryAnalyticsQueryOptions = ({ days }: { days: number }) =>
  queryOptions({
    queryKey: [...klosetKeys.all(), "repository.analytics", { days }],
    // A full pass over the snapshots: no need to redo it on every mount.
    staleTime: 60 * 1000,
    placeholderData: keepPreviousData,
    queryFn: () => getRepositoryAnalytics({ days }),
  });

export const repositoryRunsQueryOptions = (params: GetRepositoryRunsParams) =>
  queryOptions({
    queryKey: [...klosetKeys.all(), "repository.runs", params],
    placeholderData: keepPreviousData,
    queryFn: () => getRepositoryRuns(params),
  });
