import { Date, Duration, Size } from "@plakar-ui/common/api/enrich";
import { ImporterSchema } from "@plakar-ui/common/api/kloset";
import { z } from "zod";

export const RepositoryFacetsSchema = z.object({
  tags: z.array(z.string()),
  paths: z.array(z.string()),
});

const AnalyticsIntervalSchema = z.object({
  start: z.string().transform(Date),
  end: z.string().transform(Date),
  snapshots: z.number(),
  with_errors: z.number(),
  median_duration: z.number().transform(Duration).nullable(),
  // One size per source, in the order of the sources, up to a limit.
  sizes: z.array(z.number()),
  other_size: z.number(),
  written: z.number().nullable(),
});

const AnalyticsSourceSchema = z.object({
  importer: ImporterSchema,
  size: z.number().transform(Size),
  size_change: z.number().nullable(),
  sudden_from: z.number().transform(Size).nullable(),
  files: z.number(),
  files_change: z.number().nullable(),
  snapshots: z.number(),
  last_snapshot: z.string().transform(Date),
  usual_days: z.number().nullable(),
  overdue: z.boolean(),
  written: z.number().transform(Size).nullable(),
});

// What was run from this machine.
const AnalyticsActivitySchema = z.object({
  written: z.number().transform(Size),
  last_check: z
    .object({
      timestamp: z.string().transform(Date),
      snapshots: z.number(),
      errors: z.number(),
    })
    .nullable(),
  last_restore: z.string().transform(Date).nullable(),
});

export const RepositoryAnalyticsSchema = z.object({
  item: z.object({
    interval_days: z.number(),
    unreadable: z.number(),
    size: z.number().transform(Size),
    size_change: z.number().nullable(),
    snapshots: z.number(),
    with_errors: z.number(),
    median_duration: z.number().transform(Duration).nullable(),
    file_types: z.object({
      audio: z.number(),
      video: z.number(),
      image: z.number(),
      text: z.number(),
      application: z.number(),
      other: z.number(),
    }),
    activity: AnalyticsActivitySchema.nullable(),
    intervals: z.array(AnalyticsIntervalSchema),
    sources: z.array(AnalyticsSourceSchema),
  }),
});

export type RepositoryAnalytics = z.infer<
  typeof RepositoryAnalyticsSchema
>["item"];

export const RUN_TYPES = [
  { id: "backup", name: "Backup" },
  { id: "check", name: "Check" },
  { id: "restore", name: "Restore" },
  { id: "sync", name: "Sync" },
  { id: "rm", name: "Remove" },
  { id: "prune", name: "Prune" },
] as const;

export const RunTypeSchema = z.enum(RUN_TYPES.map(({ id }) => id));

export type RunTypeId = z.infer<typeof RunTypeSchema>;

const RunSchema = z.object({
  id: z.number(),
  type: RunTypeSchema,
  status: z.enum(["ok", "warning", "failed"]),
  timestamp: z.string().transform(Date),
  took: z.number().transform(Duration),
  target: z.string(),
  error: z.string(),
  errors: z.number(),
  // The first ones only, out of snapshots_total.
  snapshots: z.array(z.object({ id: z.string(), exists: z.boolean() })),
  snapshots_total: z.number(),
  backup: z
    .object({
      origin: z.string(),
      root: z.string(),
      files: z.number(),
      directories: z.number(),
      size: z.number().transform(Size),
      written: z.number().transform(Size),
    })
    .nullable(),
});

export type Run = z.infer<typeof RunSchema>;

export const RepositoryRunsSchema = z.object({
  total: z.number(),
  items: z.array(RunSchema),
});
