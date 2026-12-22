/*
 * Host-hostname read client (naslo-jaq, 53j.6 identity gap ②) over
 * internal/api/host.go — that Go file is the single source of truth.
 *
 * Identity boundary: setup.nasName is the PRODUCT name (the recorded
 * wizard identity); hostname is the kernel's own (uname nodename). Two
 * facts, two faces — this client carries only the latter. The face is
 * two-state by construction (host.go header): a read answers 200 +
 * {hostname}, or a typed refusal verbatim — there is no Unknown form to
 * project, and no collectedAt (that would fake a sampling that does not
 * exist).
 */
import { request } from "./client.ts";

/** GET /api/v1/host (internal/api/host.go route literal). */
export const HOST_PATH = "/api/v1/host";

/** One hostname read (field-for-field with api.HostView). */
export interface HostView {
  hostname: string;
}

/** GET /api/v1/host — the kernel hostname verbatim. Typed refusals
 * surface as ApiError verbatim (the observation channel failed — that is
 * a fact to render, not to retry blindly). */
export function getHost(): Promise<HostView> {
  return request<HostView>(HOST_PATH);
}
