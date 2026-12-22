/*
 * Build-info read client (naslo-jaq, 53j.6 identity gap ①) over
 * internal/api/build.go — that Go file is the single source of truth.
 *
 * Honest boundary (build.go header): version IS build information — the
 * string injected at build time (same fact the `nasd version` subcommand
 * prints), never a runtime self-describing semantic version. The face is
 * NAMED build for exactly that reason; the client renders these strings
 * as build facts, verbatim.
 */
import { request } from "./client.ts";

/** GET /api/v1/build (internal/api/build.go route literal). */
export const BUILD_PATH = "/api/v1/build";

/** One build-info projection (field-for-field with api.BuildView). All
 * four fields are always present (the Go constructor refuses a half-filled
 * assembly — fail-closed). */
export interface BuildView {
  version: string;
  goVersion: string;
  goos: string;
  goarch: string;
}

/** GET /api/v1/build — the build facts. Typed refusals surface as
 * ApiError verbatim (no retry here, no fabrication). */
export function getBuild(): Promise<BuildView> {
  return request<BuildView>(BUILD_PATH);
}
