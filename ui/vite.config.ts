import tailwindcss from "@tailwindcss/vite";
import react from "@vitejs/plugin-react";
import { readFileSync } from "node:fs";
import { fileURLToPath } from "node:url";
import { defineConfig } from "vitest/config";

// The dev server sends the policy kamar serve does, so that what it would block fails here too; only the scripts vite
// itself writes into the page pass, by a nonce.
const nonce = "kamar-dev";
const policy = readFileSync(new URL("../internal/web/csp.txt", import.meta.url), "utf8")
  .trim()
  .replace("script-src 'self'", `script-src 'self' 'nonce-${nonce}'`);

export default defineConfig(({ command }) => ({
  base: "/next/",
  plugins: [react(), tailwindcss()],
  resolve: { alias: { "~": fileURLToPath(new URL("./src", import.meta.url)) } },
  html: command === "serve" ? { cspNonce: nonce } : undefined,
  build: {
    outDir: "../internal/web/next",
    emptyOutDir: true,
    assetsInlineLimit: 0,
    chunkSizeWarningLimit: 900,
  },
  server: {
    headers: { "Content-Security-Policy": policy },
    proxy: { "/api": { target: "http://127.0.0.1:7473", changeOrigin: false } },
  },
  test: { environment: "jsdom", include: ["src/**/*.test.{ts,tsx}"] },
}));
