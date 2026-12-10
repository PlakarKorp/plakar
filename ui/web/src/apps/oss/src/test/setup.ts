import { cleanup } from "@testing-library/react";
import { afterEach, expect, vi } from "vitest";

// A test gives its components their data: one that reaches the network fails.
const fetch = vi.fn<typeof globalThis.fetch>(() => {
  throw new Error("unexpected network call");
});
vi.stubGlobal("fetch", fetch);

afterEach(() => {
  cleanup();

  const fetched = fetch.mock.calls.map(([input]) => String(input));
  fetch.mockClear();
  expect(fetched).toEqual([]);
});
