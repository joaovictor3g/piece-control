import { defineConfig } from "vite";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath } from "node:url";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

export default defineConfig({
  plugins: [tailwindcss()],
  build: {
    // The build goes straight into the Go server, which embeds the files in the .exe
    outDir: here("../server/webdist"),
    emptyOutDir: true,
    rollupOptions: {
      input: { main: here("index.html"), pair: here("pair.html") },
    },
  },
  server: {
    // Local only by default; `pnpm dev --host` exposes it to test from a phone. (The dev proxy makes
    // requests look like they come from 127.0.0.1, so don't leave it exposed.)
    host: "127.0.0.1",
    proxy: {
      "/ws": { target: "ws://localhost:8765", ws: true },
      "/api": "http://localhost:8765",
    },
  },
});
