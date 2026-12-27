import { resolve } from "node:path";
import react from "@vitejs/plugin-react";
import { defineConfig } from "vite";

const plugin = process.env.VITE_TARGET === "plugin";
// Both targets use the same workflow components. The panel runs inside a shadow root.

export default defineConfig({
  server: {
    host: "127.0.0.1",
    port: 5173,
    strictPort: true,
    proxy: {
      "/api/": { target: "http://127.0.0.1:18093", changeOrigin: false },
    },
  },
  publicDir: false,
  plugins: [react()],
  resolve: { alias: { "@": resolve(__dirname, "src") } },
  define: plugin
    ? { "process.env": JSON.stringify({ NODE_ENV: "production" }) }
    : {},
  build: {
    outDir: resolve(__dirname, plugin ? "dist/catalog-plugin" : "dist/catalog"),
    emptyOutDir: true,
    chunkSizeWarningLimit: 1700,
    ...(plugin
      ? {
          lib: {
            entry: resolve(__dirname, "src/plugin.tsx"),
            name: "WorkflowCatalog",
            fileName: () => "media-workflow.js",
            formats: ["iife" as const],
          },
          rollupOptions: {
            external: [
              "react",
              "react-dom",
              "react-dom/client",
              "react/jsx-runtime",
            ],
            output: {
              globals: {
                react: "window.tos.React",
                "react-dom": "window.tos.ReactDOM",
                "react-dom/client": "window.tos.ReactDOM",
                "react/jsx-runtime": "window.tos.ReactJSXRuntime",
              },
            },
          },
        }
      : {}),
  },
});
