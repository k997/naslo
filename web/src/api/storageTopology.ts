/*
 * Storage space topology client (naslo-d3z.6) — the nested-spaces /
 * one-disk-many-spaces presentation face over internal/api/
 * storage_spaces.go (that Go file is the single source of truth; wire-pin
 * tests in storageTopology.test.ts).
 *
 * Route (storage_spaces.go Handler; OPTIONAL surface):
 *
 *   GET /api/v1/storage/topology → StorageSpaceTopology
 *
 * The path deliberately avoids the /api/v1/storage/spaces/{uid} wildcard
 * family: the observation face owns GET spaces/{uid} and the wiring routes
 * table funnels every unregistered /api/v1/storage path there — a spaces-
 * family single-segment path would answer 401 (wildcard's session gate)
 * even while unwired, making the absence indistinguishable. Outside that
 * family the unwired face answers the observation mux's honest 404.
 *
 * The face is mounted only when the assembly injects the Topology surface
 * (naslo-bnw Unwired precedent): the default assembly does NOT, so this
 * call can answer 404 — an honest absence the view renders as "unavailable"
 * (never fabricated relations, never a silently skipped section).
 *
 * Vocabulary (domain space_topology.go, verbatim on the wire — the client
 * never normalizes):
 *   kind: "NESTED_UNDER"   this space's bound path lies strictly under the
 *                          other space's bound path (parent → child fact);
 *         "CARRIES"        the other space's path lies under this one;
 *         "SHARED_BACKEND_FS"  same non-empty fsUuid — same backend
 *                          filesystem, capacity re-carried: the aggregate
 *                          counts the group ONCE (§3.1 容量不重复累加);
 *         "SHARED_DISK"    same wwn/serial, distinct fsUuid — same physical
 *                          disk, different filesystems (disk-level
 *                          destructive ops hit both).
 *
 * Honesty defaults: aggregate.observed=false means the scan ledger has no
 * device carrying that fsUuid — bytesTotal is NOT a fact (never read as 0,
 * never summed); aggregate.unobservedFs / unboundSpaces declare the gaps.
 * The projection is presentation fact, NOT authorization: format/destroy/
 * remove gates re-verify independently server-side.
 */
import { request } from "./managerPlane.ts";

/** GET /api/v1/storage/topology (internal/api/storage_spaces.go route
 * literal; outside the spaces/{uid} wildcard family — see header). */
export const STORAGE_TOPOLOGY_PATH = "/api/v1/storage/topology";

/** The frozen relation-kind vocabulary (domain space_topology.go tokens;
 * rendered verbatim, pinned one-by-one in storageTopology.test.ts). */
export type SpaceRelationKind =
  | "NESTED_UNDER"
  | "CARRIES"
  | "SHARED_BACKEND_FS"
  | "SHARED_DISK";

/** One cross-space relation (api.StorageSpaceRelationView). Names are
 * resolved by the view from the spaces list; the face carries UIDs only. */
export interface StorageSpaceRelation {
  otherSpaceUid: string;
  kind: SpaceRelationKind;
}

/** One backend-filesystem capacity group (api.StorageBackendFSCapacityView).
 * observed=false: the scan ledger carries no device with this fsUuid —
 * bytesTotal has NO observed fact. */
export interface StorageBackendFsCapacity {
  fsUuid: string;
  spaceUids: string[];
  bytesTotal: number;
  observed: boolean;
}

/** Deduplicated capacity aggregate (api.StorageCapacityAggregateView):
 * every distinct backend filesystem counts ONCE — spaces sharing or nested
 * under the same fs never add their capacity twice (§3.1). */
export interface StorageCapacityAggregate {
  backendFsCount: number;
  groups: StorageBackendFsCapacity[];
  totalBytes: number;
  unobservedFs: number;
  unboundSpaces: number;
}

/** One space's topology row (api.StorageSpaceTopologyEntryView). */
export interface StorageSpaceTopologyEntry {
  spaceUid: string;
  relations: StorageSpaceRelation[];
}

/** GET response (api.StorageSpaceTopologyView). */
export interface StorageSpaceTopology {
  spaces: StorageSpaceTopologyEntry[];
  aggregate: StorageCapacityAggregate;
}

/** GET /api/v1/storage/topology — relations + deduplicated
 * capacity aggregate. Typed refusals surface as ApiError with the server
 * envelope verbatim (404 unwired absence included); the caller renders
 * them and never blind-retries. */
export function getSpaceTopology(): Promise<StorageSpaceTopology> {
  return request<StorageSpaceTopology>(STORAGE_TOPOLOGY_PATH);
}
