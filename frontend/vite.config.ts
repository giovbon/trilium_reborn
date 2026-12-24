/// <reference types="vitest/config" />
import { defineConfig } from "vite";
import solid from "@solidjs/vite-plugin";

export default defineConfig({
  plugins: [solid()],
  test: {
    environment: "jsdom",
  },
  server: {
    proxy: {
      "/api": {
        target: "http://127.0.0.1:8080",
        changeOrigin: false, // Preserve the browser origin for the backend CSRF check.
      },
    },
  },
  build: {
    outDir: "../backend/internal/web/dist",
    emptyOutDir: true,
    sourcemap: false,
  },
});
