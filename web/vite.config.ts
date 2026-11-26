import { defineConfig } from "vite";
import tailwindcss from "@tailwindcss/vite";
import { fileURLToPath } from "node:url";

const here = (p: string) => fileURLToPath(new URL(p, import.meta.url));

export default defineConfig({
  plugins: [tailwindcss()],
  build: {
    // O build vai direto para dentro do servidor Go, que embute os arquivos no .exe
    outDir: here("../server/webdist"),
    emptyOutDir: true,
    rollupOptions: {
      input: { main: here("index.html"), pair: here("pair.html") },
    },
  },
  server: {
    host: true,
    proxy: {
      "/ws": { target: "ws://localhost:8765", ws: true },
      "/api": "http://localhost:8765",
    },
  },
});
