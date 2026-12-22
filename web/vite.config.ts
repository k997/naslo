// Vite build for the naslo Web skeleton.
//
// outDir points at internal/web/dist on purpose: that directory is the
// go:embed target of package internal/web (see internal/web/embed.go and
// web/README.md), so `npm run build` refreshes exactly what the Go binary
// embeds. dist is committed to the repo (placeholder skeleton) so
// `go build ./...` works without a Node toolchain.
import { defineConfig } from "vite";

const apiTarget = process.env["NASLO_API_PROXY_TARGET"] ?? "http://127.0.0.1:8080";

export default defineConfig({
  build: {
    outDir: "../internal/web/dist",
    emptyOutDir: true,
    target: "es2022",
  },
  server: {
    // Dev-server proxy: the product API is served by nasd on loopback
    // (same-origin in production — architecture.md §12, one API surface).
    proxy: {
      "/api": {
        target: apiTarget,
        changeOrigin: false,
        // The test harness uses an in-memory self-signed HTTPS certificate.
        ...(apiTarget.startsWith("https://") ? { secure: false } : {}),
      },
    },
  },
});
