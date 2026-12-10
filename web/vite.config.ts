import { defineConfig } from "vite";
import react from "@vitejs/plugin-react";

const backend = process.env.VITRINE_BACKEND ?? "http://localhost:8080";
const proxied = ["/api", "/auth", "/oauth", "/mcp", "/c", "/_kit", "/embed", "/.well-known"];

export default defineConfig({
  plugins: [react()],
  base: "/",
  server: {
    port: 5173,
    proxy: Object.fromEntries(
      proxied.map((p) => [p, { target: backend, changeOrigin: false, ws: true }]),
    ),
  },
  build: {
    outDir: "dist",
    emptyOutDir: true,
    chunkSizeWarningLimit: 900,
    rollupOptions: {
      output: {
        manualChunks: (id) => {
          if (id.includes("@codemirror") || id.includes("@lezer")) return "codemirror";
          if (id.includes("node_modules/react")) return "react";
          return undefined;
        },
      },
    },
  },
});
