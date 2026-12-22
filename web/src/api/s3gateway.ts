/*
 * S3 gateway plane client (naslo-mn89) over internal/api/s3gateway.go —
 * that Go file is the single source of truth; the wire-pin tests
 * (s3gateway.test.ts) go red by construction if either side drifts.
 *
 * Routes (s3gateway.go Handler; openapi.yaml:3273-3306):
 *
 *   GET /api/v1/sharing/s3gateway/instances/{instanceUid}/observation
 *   PUT /api/v1/sharing/s3gateway/instances/{instanceUid}/plan
 *
 * PLAN-ONLY boundary (the ticket's honesty headline, pinned at the
 * module surface in the tests): this face has observation + plan and
 * NOTHING ELSE — there are NO deploy/stop process verbs to call. The
 * plan apply IS the lifecycle (its apply generation swap also restarts
 * the child process — the affected resources disclose that effect;
 * management writes require NAS Admin. The client never invents a start/stop
 * control). The receipt answers the process verdict words
 * serving/provably-dead/unknown; state=unknown means re-observe, NEVER
 * a blind re-issue (SH-19).
 *
 * Other honesty facts carried verbatim:
 *  - planPersisted=false = before the first landing: evidence absent +
 *    a detail line; the face does not invent observations;
 *  - the evidence chains stay independent (L1 reachability / L2 the S3
 *    protocol face with per-bucket policy byte comparison / L3 the
 *    on-disk plan re-emission); availability is a one-shot fold (Unknown
 *    first, then a proven negative, only all-positive Available) that
 *    never rewrites an axis; a bucket probe's 403 answers `undecided`
 *    honestly (S3 semantics hide "absent" and "denied" alike);
 *  - the grants carry REAL S3 semantics (the closed, machine-verified
 *    action vocabulary below) — never folded to RW/RO; accounts are the
 *    gateway IAM's access keys, DISCOVERED not created;
 *  - root credentials ride the request body ONLY (they travel into the
 *    Provider seam and nowhere else — not to disk, not into the plan
 *    bytes, not into any receipt);
 *  - the plan apply is the ExpectedDigest-baseline seam (expected = the
 *    caller's last read-back digest, omitted = first landing); drift
 *    answers typed 409 RESOURCE_VERSION_CONFLICT zero-touch.
 */
import { request } from "./managerPlane.ts";

/** The instance-scoped route stem (s3gateway.go Handler). */
export const S3GATEWAY_INSTANCE_PATH = "/api/v1/sharing/s3gateway/instances/{instanceUid}";

/** The closed S3 action vocabulary (openapi SharingS3GatewayGrant; the
 * wire tokens VERBATIM — machine-verified positive/negative legs on the
 * real gateway; the client never normalizes and never extends it). */
export const S3GATEWAY_ACTIONS = [
  "s3:GetObject",
  "s3:PutObject",
  "s3:DeleteObject",
  "s3:ListBucket",
] as const;
export type S3GatewayAction = (typeof S3GATEWAY_ACTIONS)[number];

/** The object-metadata storage declaration vocabulary (real-machine
 * three-state; an omitted field is never backfilled with a default). */
export const S3GATEWAY_METADATA = ["xattr", "sidecar", "nometa"] as const;
export type S3GatewayMetadata = (typeof S3GATEWAY_METADATA)[number];

/** One endpoint declaration (api.SharingS3GatewayEndpoint): `trusted` is
 * the submitter's EXPLICIT trusted-interface declaration — a non-loopback
 * literal endpoint is typed-refused without it. */
export interface S3GatewayEndpoint {
  address: string;
  port: number;
  trusted?: boolean;
}

/** Gateway-level TLS declaration (api.SharingS3GatewayTLS): paired paths
 * or all-empty (= off); a half pair is a shape error, typed refusal. */
export interface S3GatewayTLS {
  certPath?: string;
  keyPath?: string;
}

/** One grant row (api.SharingS3GatewayGrant): one access key's S3 action
 * set on one bucket. */
export interface S3GatewayGrant {
  account: string;
  actions: string[];
}

/** One bucket mapping (api.SharingS3GatewayBucket): the bucket name IS
 * the entry's name under the gateway root (backend law, no alias
 * mechanism) — undeclaring a bucket never deletes the directory
 * (removing a resource is not removing data). */
export interface S3GatewayBucket {
  name: string;
  grants?: S3GatewayGrant[];
}

/** PUT plan body (api.SharingS3GatewayPlanRequest). expectedPlanDigest
 * omitted = first landing; root credentials ride THIS body only. */
export interface S3GatewayPlanRequest {
  expectedPlanDigest?: string;
  rootAccessKey?: string;
  rootSecretKey?: string;
  probeTLSInsecure?: boolean;
  endpoint: S3GatewayEndpoint;
  adminEndpoint?: S3GatewayEndpoint;
  region: string;
  healthPath?: string;
  metadata: S3GatewayMetadata;
  sidecarDir?: string;
  readOnly?: boolean;
  bucketLinks?: boolean;
  versioningDir?: string;
  tls: S3GatewayTLS;
  buckets: S3GatewayBucket[];
}

/** One L1 reachability axis (api.SharingS3GatewayL1). */
export interface S3GatewayL1View {
  outcome: string;
  detail?: string;
}

/** One per-bucket protocol-face probe (api.SharingS3GatewayBucketProbe):
 * verdict positive/undecided/negative and policyMatch equal/drifted/
 * absent-as-declared/present-but-undeclared/undecided — closed evidence
 * vocabularies rendered verbatim. */
export interface S3GatewayBucketProbeView {
  bucket: string;
  verdict: string;
  present?: string;
  policyMatch: string;
  detail?: string;
}

/** One L2 protocol-face axis (api.SharingS3GatewayL2): Unknown = the
 * probe channel produced no result (not observable ≠ not serving). */
export interface S3GatewayL2View {
  outcome: string;
  detail?: string;
  probes?: S3GatewayBucketProbeView[];
}

/** One L3 byte-identity axis (api.SharingS3GatewayL3). */
export interface S3GatewayL3View {
  outcome: string;
  diagnosis?: string;
  expectedDigest?: string;
  observedDigest?: string;
}

/** The folded evidence chain set (api.SharingS3GatewayEvidence). */
export interface S3GatewayEvidenceView {
  availability: string;
  reachability?: S3GatewayL1View;
  face?: S3GatewayL2View;
  plan?: S3GatewayL3View;
}

/** GET observation (api.SharingS3GatewayObservation). */
export interface S3GatewayObservationView {
  instanceUid: string;
  planPersisted: boolean;
  planDigest?: string;
  evidence?: S3GatewayEvidenceView;
  detail?: string;
}

/** PUT plan receipt (api.SharingS3GatewayPlanReceipt): state
 * serving/provably-dead/unknown; addr is the gateway S3 base URL
 * (absent when not started); planDigest is the post-write read-back (the
 * caller's NEXT baseline; a failed read stays honestly absent). */
export interface S3GatewayPlanReceiptView {
  state: string;
  loadKnown: boolean;
  addr?: string;
  planDigest?: string;
  detail?: string;
  evidence?: S3GatewayEvidenceView;
}

function s3gatewayPath(instanceUid: string, suffix: string): string {
  return `${S3GATEWAY_INSTANCE_PATH.replace("{instanceUid}", encodeURIComponent(instanceUid))}${suffix}`;
}

/** GET .../observation — the three-chain evidence observation (unknown
 * instance → typed 404 pass-through). */
export function getS3GatewayObservation(instanceUid: string): Promise<S3GatewayObservationView> {
  return request<S3GatewayObservationView>(s3gatewayPath(instanceUid, "/observation"));
}

/** PUT .../plan — submit the next serving generation (the ONLY write on
 * declaration). The receipt's planDigest is the next expected digest. */
export function applyS3GatewayPlan(
  instanceUid: string,
  body: S3GatewayPlanRequest,
): Promise<S3GatewayPlanReceiptView> {
  return request<S3GatewayPlanReceiptView>(s3gatewayPath(instanceUid, "/plan"), {
    method: "PUT",
    jsonBody: body,
  });
}
