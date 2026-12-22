/*
 * Module capabilities read client (naslo-rpjx Phase 3, split/content-core)
 * over internal/api/capabilities.go (naslo-ujzr) — GET /api/v1/capabilities
 * answers the deployment's module list, one row per module with the four
 * adjudicated axes {id, installed, enabled, available, permitted}.
 *
 * The module axes are ASSEMBLY facts projected by the server (constructor-
 * injected, never guessed client-side); the client stores them verbatim.
 * permitted is a per-principal projection (admin-only modules report
 * permitted=true only for the admin role) — the store
 * (store/capabilities.ts) keeps the snapshot from THIS session's read.
 *
 * Consumers discipline (§5): the axes decide PRESENTATION only (which
 * entries the launcher shows, whether the manager UI bundle loads). The
 * admin gates stay on the server — the UI is never the security boundary.
 */
import { request } from "./client.ts";

/** GET /api/v1/capabilities (internal/api/capabilities.go route literal). */
export const CAPABILITIES_PATH = "/api/v1/capabilities";

/** One module row (field-for-field with api.CapabilityModule,
 * capabilities.go). `id` is the stable wire vocabulary (e.g. "manager"). */
export interface CapabilityModule {
  id: string;
  installed: boolean;
  enabled: boolean;
  available: boolean;
  permitted: boolean;
}

/** GET /api/v1/capabilities response body (api.CapabilityView). */
export interface CapabilitiesResponse {
  modules: CapabilityModule[];
}

/** Reads the deployment module list. Refusals propagate as ApiError —
 * the caller (store/capabilities.ts) owns the fail-closed folding (an
 * unreadable face is "all modules absent", never a guessed list). */
export function getCapabilities(): Promise<CapabilitiesResponse> {
  return request<CapabilitiesResponse>(CAPABILITIES_PATH);
}
