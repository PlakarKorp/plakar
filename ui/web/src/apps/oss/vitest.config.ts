import { defineConfig } from "vitest/config";

// Kept apart from vite.config.ts: its router plugin rewrites routeTree.gen.ts.
export default defineConfig({
  resolve: {
    alias: {
      "~": "/src",
    },
  },
  test: {
    environment: "happy-dom",
    setupFiles: ["./src/test/setup.ts"],
  },
});
