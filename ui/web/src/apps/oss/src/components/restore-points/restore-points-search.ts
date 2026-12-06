import { createdRangeSearchSchema } from "@plakar-ui/common/components";
import { createPaginationSearchSchema } from "@plakar-ui/common/utils";
import { z } from "zod";

/**
 * Search parameters of the restore points table, its page and its filters,
 * to use as or extend a route's search schema with.
 */
export const restorePointsSearchSchema = createPaginationSearchSchema()
  .extend({
    importer: z.string().catch("").default(""),
    tag: z.string().catch("").default(""),
    path: z.string().catch("").default(""),
  })
  .extend(createdRangeSearchSchema.shape);

export type RestorePointsSearch = z.infer<typeof restorePointsSearchSchema>;
