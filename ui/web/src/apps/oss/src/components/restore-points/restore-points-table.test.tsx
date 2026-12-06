import {
  GetRepositorySnapshotsSchema,
  KlosetAPIContext,
  SnapshotSchema,
  useKlosetAPI,
} from "@plakar-ui/common/api/kloset";
import {
  QueryClient,
  QueryClientProvider,
  useQuery,
} from "@tanstack/react-query";
import {
  act,
  fireEvent,
  render,
  screen,
  waitFor,
  within,
} from "@testing-library/react";
import { ComponentProps } from "react";
import { RouterProvider } from "react-aria-components";
import { describe, expect, it, vi } from "vitest";
import type { z } from "zod";

import { restorePointsSearchSchema } from "./restore-points-search";
import { RestorePointsTable } from "./restore-points-table";

vi.mock(import("~/api/kloset/api"), async (importOriginal) => ({
  ...(await importOriginal()),
  getRepositoryFacets: async () => ({ tags: ["prod"], paths: ["/srv/docs"] }),
}));

type Snapshot = z.input<typeof SnapshotSchema>;

const counters = {
  directories: 0,
  files: 0,
  symlinks: 0,
  devices: 0,
  pipes: 0,
  sockets: 0,
  children: 0,
  setuid: 0,
  setgid: 0,
  sticky: 0,
  objects: 0,
  chunks: 0,
  min_size: 0,
  max_size: 0,
  avg_size: 0,
  size: 0,
  min_mod_time: 0,
  max_mod_time: 0,
  min_entropy: 0,
  max_entropy: 0,
  sum_entropy: 0,
  avg_entropy: 0,
  hi_entropy: 0,
  lo_entropy: 0,
  MIME_audio: 0,
  MIME_video: 0,
  MIME_image: 0,
  MIME_text: 0,
  MIME_application: 0,
  MIME_other: 0,
  errors: 0,
};

/** A snapshot as the API returns it, with one source. */
function snapshot(
  id: string,
  source: Snapshot["sources"][number]["importer"],
  tags: string[] = []
): Snapshot {
  return {
    version: 65536,
    identifier: id.repeat(64),
    timestamp: "2026-12-01T10:00:00Z",
    duration: 2_000_000_000,
    identity: { identifier: "", public_key: null },
    name: "default",
    category: "",
    environment: "",
    perimeter: "",
    classifications: [],
    tags,
    context: [],
    sources: [
      {
        importer: source,
        root: { root: "", xattrs: "", errors: "" },
        indexes: [],
        summary: {
          directory: counters,
          below: { ...counters, files: 1234, size: 2048 },
        },
      },
    ],
  };
}

const docs = snapshot(
  "a",
  { type: "fs", origin: "laptop.local", directory: "/srv/docs" },
  ["prod"]
);
const bucket = snapshot("b", {
  type: "s3",
  origin: "s3.example.com",
  directory: "/bucket",
});

type TableProps = ComponentProps<typeof RestorePointsTable>;

function Table({
  items,
  matched,
  ...props
}: Omit<TableProps, "query"> & { items: Snapshot[]; matched: number }) {
  const { api } = useKlosetAPI();
  const query = useQuery({
    queryKey: ["test", "snapshots"],
    queryFn: () =>
      GetRepositorySnapshotsSchema.parse({ total: matched, items }),
  });

  return (
    <KlosetAPIContext.Provider
      value={{
        repository: undefined,
        api: {
          ...api,
          getRepositoryImporterTypes: async () => ({
            total: 2,
            items: [{ name: "fs" }, { name: "s3" }],
          }),
        },
      }}
    >
      <RestorePointsTable query={query} {...props} />
    </KlosetAPIContext.Provider>
  );
}

/**
 * Renders the table over one page of a query: its items, and how many
 * restore points the query matched in all.
 */
function renderTable({
  items = [docs, bucket],
  matched = items.length,
  search = {},
  browsable = true,
  total = 12,
}: {
  items?: Snapshot[];
  matched?: number;
  search?: Partial<TableProps["search"]>;
  browsable?: boolean;
  total?: number;
} = {}) {
  const onSearchChange = vi.fn<TableProps["onSearchChange"]>();
  const navigate = vi.fn();
  const queryClient = new QueryClient({
    defaultOptions: { queries: { retry: false } },
  });

  render(
    <QueryClientProvider client={queryClient}>
      <RouterProvider navigate={navigate} useHref={(href) => String(href.to)}>
        <Table
          items={items}
          matched={matched}
          search={{ ...restorePointsSearchSchema.parse({}), ...search }}
          onSearchChange={onSearchChange}
          browsable={browsable}
          total={total}
        />
      </RouterProvider>
    </QueryClientProvider>
  );

  return { onSearchChange, navigate };
}

/** The table row showing the given text. */
async function findRow(text: string) {
  const row = (await screen.findByText(text)).closest("tr");
  if (!row) throw new Error(`no row shows ${text}`);
  return within(row);
}

/** Picks an option of the select whose button has the given name. */
async function pick(select: RegExp, option: string) {
  const button = await screen.findByRole<HTMLButtonElement>("button", {
    name: select,
  });
  await waitFor(() => expect(button.disabled).toBe(false));
  fireEvent.click(button);
  fireEvent.click(await screen.findByRole("option", { name: option }));
}

describe("RestorePointsTable", () => {
  it("shows one row per restore point of the page", async () => {
    renderTable();

    const row = await findRow("laptop.local");
    row.getByText("aaaaaaaa");
    row.getByText("FS");
    row.getByText("/srv/docs");
    row.getByText("prod");
    row.getByText("1,234");

    const other = await findRow("s3.example.com");
    other.getByText("bbbbbbbb");
    expect(other.queryByText("laptop.local")).toBeNull();
  });

  it("starts a group of rows on each day", async () => {
    renderTable({
      items: [docs, { ...bucket, timestamp: "2026-11-30T10:00:00Z" }],
    });

    await findRow("laptop.local");
    // The header, then a day and its restore point, twice.
    expect(screen.getAllByRole("row")).toHaveLength(5);
  });

  it("counts what the query matched, not the rows of the page", async () => {
    renderTable({ items: [docs], matched: 5 });

    await screen.findByText("5 / 12 restore points");
  });

  it("says so when the query has no restore point", async () => {
    renderTable({ items: [] });

    await screen.findByText("No entries to display");
    screen.getByText("0 / 12 restore points");
  });

  it("opens the first source of a restore point from its row", async () => {
    const { navigate } = renderTable();

    fireEvent.click(await screen.findByText("laptop.local"));

    expect(navigate).toHaveBeenCalledTimes(1);
    expect(navigate.mock.calls[0][0]).toEqual({
      to: "/snapshots/$snapshotId/$source/browse",
      params: { snapshotId: docs.identifier, source: 0 },
      search: { path: "/srv/docs" },
    });
  });

  it("opens nothing from a row when the store is not browsable", async () => {
    const { navigate } = renderTable({ browsable: false });

    fireEvent.click(await screen.findByText("laptop.local"));

    expect(navigate).not.toHaveBeenCalled();
  });

  describe("filters", () => {
    it("shows the search in its controls", async () => {
      renderTable({
        search: { importer: "s3", tag: "prod", path: "/srv", created: "7d" },
      });

      await findRow("laptop.local");
      // A select shows this button only when it holds a value.
      expect(
        screen.getAllByRole("button", { name: "Clear selection" })
      ).toHaveLength(2);
      expect(screen.getByLabelText("Filter by path")).toHaveProperty(
        "value",
        "/srv"
      );
      expect(
        screen
          .getByRole("radio", { name: "7 days" })
          .getAttribute("aria-checked")
      ).toBe("true");
    });

    it.each<{
      set: string;
      search: Partial<TableProps["search"]>;
      offered: boolean;
    }>([
      { set: "no filter", search: {}, offered: false },
      { set: "a source type", search: { importer: "s3" }, offered: true },
      { set: "a tag", search: { tag: "prod" }, offered: true },
      { set: "a path", search: { path: "/srv" }, offered: true },
      { set: "a created range", search: { created: "7d" }, offered: true },
    ])(
      "offers to clear the filters with $set: $offered",
      async ({ search, offered }) => {
        renderTable({ search });

        await findRow("laptop.local");
        expect(screen.queryAllByText("Clear filters")).toHaveLength(
          offered ? 1 : 0
        );
      }
    );

    it("clears every filter at once, back on the first page", async () => {
      const { onSearchChange } = renderTable({
        search: { page: 2, importer: "s3", tag: "prod", path: "/srv" },
      });

      await findRow("laptop.local");
      fireEvent.click(screen.getByText("Clear filters"));

      expect(onSearchChange).toHaveBeenCalledTimes(1);
      expect(onSearchChange).toHaveBeenCalledWith({
        page: 0,
        importer: "",
        tag: "",
        path: "",
        created: undefined,
        since: undefined,
        before: undefined,
      });
    });

    it.each([
      {
        filter: "source type",
        change: () => pick(/source type/i, "s3"),
        patch: { importer: "s3" },
      },
      {
        filter: "tag",
        change: () => pick(/tag/i, "prod"),
        patch: { tag: "prod" },
      },
      {
        filter: "created range",
        change: async () => fireEvent.click(screen.getByText("7 days")),
        patch: { created: "7d", since: undefined, before: undefined },
      },
    ])("asks for a $filter on the first page", async ({ change, patch }) => {
      const { onSearchChange } = renderTable({ search: { page: 2 } });

      await findRow("laptop.local");
      await change();

      expect(onSearchChange).toHaveBeenCalledTimes(1);
      expect(onSearchChange).toHaveBeenCalledWith({ page: 0, ...patch });
    });

    it("asks for a path on the first page once the typing stops", async () => {
      const { onSearchChange } = renderTable({ search: { page: 2 } });

      await findRow("laptop.local");
      vi.useFakeTimers();
      try {
        const input = screen.getByLabelText("Filter by path");
        fireEvent.change(input, { target: { value: "/sr" } });
        fireEvent.change(input, { target: { value: "/srv" } });
        expect(onSearchChange).not.toHaveBeenCalled();

        act(() => vi.runAllTimers());
        expect(onSearchChange).toHaveBeenCalledTimes(1);
        expect(onSearchChange).toHaveBeenCalledWith({ page: 0, path: "/srv" });
      } finally {
        vi.useRealTimers();
      }
    });
  });

  describe("pagination", () => {
    it("shows the page of the search", async () => {
      renderTable({
        items: [docs],
        matched: 5,
        search: { page: 1, per_page: 1 },
      });

      await findRow("laptop.local");
      expect(
        screen.getByRole("navigation", { name: "Pagination" }).textContent
      ).toContain("Page 2 of 5");
    });

    it("asks for the next page", async () => {
      const { onSearchChange } = renderTable({
        items: [docs],
        matched: 5,
        search: { page: 1, per_page: 1 },
      });

      await findRow("laptop.local");
      fireEvent.click(screen.getByLabelText("Go to next page"));

      expect(onSearchChange).toHaveBeenCalledTimes(1);
      expect(onSearchChange).toHaveBeenCalledWith({ page: 2, per_page: 1 });
    });

    it("asks for the first page when the page size changes", async () => {
      const { onSearchChange } = renderTable({
        matched: 100,
        search: { page: 3, per_page: 10 },
      });

      await findRow("laptop.local");
      await pick(/^10\b/, "25");

      expect(onSearchChange).toHaveBeenCalledTimes(1);
      expect(onSearchChange).toHaveBeenCalledWith({ page: 0, per_page: 25 });
    });
  });
});
