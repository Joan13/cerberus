/* eslint-disable @typescript-eslint/no-explicit-any */
import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";
import { resolve } from "path";

// https://vite.dev/config/
export default defineConfig({
  plugins: [react() as any],
  test: {
    environment: "jsdom",
    globals: true,
  },
  build: {
    // Library mode: produce an importable package, not an app bundle
    lib: {
      entry: resolve(import.meta.dirname, "src/index.ts"),
      name: "CerberusCore",
      fileName: (format: string) => `cerberus-core.${format}.js`,
      formats: ["es", "cjs"],
    },
    rollupOptions: {
      // React must not be bundled into the library — the host app provides it
      external: ["react", "react-dom", "react/jsx-runtime"],
      output: {
        globals: {
          react: "React",
          "react-dom": "ReactDOM",
          "react/jsx-runtime": "ReactJSXRuntime",
        },
      },
    },
    sourcemap: true,
    // Keep individual files readable for easier debugging by embedders
    minify: false,
  },
} as any);
