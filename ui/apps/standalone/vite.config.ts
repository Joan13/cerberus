/* eslint-disable @typescript-eslint/no-explicit-any */
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { resolve } from "path";

// The UI talks to cerberus-server over a relative /api path so the same build
// works behind nginx in the container; in dev that path is proxied to :8080.
export default defineConfig({
  plugins: [react() as any],
  resolve: {
    alias: [
      // Most specific first: subpath export for testing utilities
      {
        find: "@cerberus/core/testing",
        replacement: resolve(
          import.meta.dirname,
          "../../packages/core/src/testing/fakeBackend.ts",
        ),
      },
      // Main package: resolve to TypeScript sources for CSS injection + HMR
      {
        find: "@cerberus/core",
        replacement: resolve(
          import.meta.dirname,
          "../../packages/core/src/index.ts",
        ),
      },
    ],
  },
  server: {
    proxy: {
      "/api": {
        target: process.env.CERBERUS_API ?? "http://localhost:8080",
        changeOrigin: true,
      },
    },
  },
  test: {
    environment: "jsdom",
    globals: true,
  },
} as any);
