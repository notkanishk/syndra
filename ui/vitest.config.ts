import react from "@vitejs/plugin-react";
import { resolve } from "path";
import { configDefaults, defineConfig } from "vitest/config";

// Tests run in one stated zone (test config; the product writes none and takes
// TZ from the backend), whatever the machine's: a fixture written as `new Date(2026, 9, 2)` is then
// the same day the product reads it as, on a laptop in India and on a CI runner
// in UTC.
process.env.TZ = "Asia/Kolkata";

// Per-file environment: tests opt into "jsdom" via a `// @vitest-environment jsdom`
// docblock at the top. The default is "node" so existing helper tests stay fast.
// React Testing Library tests in src/components/**/__tests__ and src/lib/queries/**
// add the docblock to get jsdom + DOM matchers.
export default defineConfig({
  plugins: [react()],
  resolve: {
    alias: {
      "@": resolve(__dirname, "src"),
      // Next resolves the `server-only` marker itself (no package installed);
      // tests run as server code, so they get Next's own server-side no-op.
      "server-only": "next/dist/compiled/server-only/empty.js",
    },
  },
  test: {
    // The tracker's tests are Bun's (`bun test`, chained in the test script).
    exclude: [...configDefaults.exclude, "scripts/tracker/**"],
    environment: "node",
    // jsdom defaults to `about:blank`, which is an opaque origin, and an
    // opaque origin has no usable storage — `localStorage.setItem` is not a
    // function there. Everything in this product that remembers a choice goes
    // through localStorage: the theme, the Basic/Advanced view, the drift
    // chime. Without an origin none of them can be tested at all, which is
    // why none of them were.
    environmentOptions: { jsdom: { url: "http://localhost" } },
    setupFiles: ["./src/test-setup.ts"],
  },
});
