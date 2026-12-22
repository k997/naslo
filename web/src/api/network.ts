/*
 * Host network API client (naslo-5i6j). Wire names mirror
 * internal/api/network.go and docs/api/openapi.yaml. The observation is
 * the only capability evidence available to this client; no client-side
 * capability vocabulary or mutation endpoint is invented here.
 *
 * Changes follow the backend's safety sequence: preview → apply with the
 * explicit confirmation gate → confirm from the new address. Pending
 * rollback state remains a separate read because it is host-owned and can
 * outlive this page or nasd.
 */
import { request } from "./managerPlane.ts";

export const NETWORK_OBSERVE_PATH = "/api/v1/network";
export const NETWORK_PREVIEW_PATH = "/api/v1/network/changes/preview";
export const NETWORK_APPLY_PATH = "/api/v1/network/changes/apply";
export const NETWORK_CONFIRM_PATH = "/api/v1/network/changes/confirm";
export const NETWORK_PENDING_PATH = "/api/v1/network/changes/pending";

export interface NetworkAddress {
  family: string;
  cidr: string;
  scope: string;
  dynamic: boolean;
  attrs?: string[];
}

export interface NetworkLinkDetail {
  bondMode?: string;
  bondMiimon?: number;
  bondPrimary?: string;
  vlanId?: number;
  vlanProto?: string;
  bridgeStp?: boolean;
}

export interface NetworkLink {
  index: number;
  name: string;
  flags: string[];
  state: string;
  mtu: number;
  master?: string;
  linkKind?: string;
  mac?: string;
  altNames?: string[];
  devKind?: string;
  detail?: NetworkLinkDetail;
  addresses: NetworkAddress[];
}

export interface NetworkRoute {
  default: boolean;
  dst?: string;
  via?: string;
  dev: string;
  proto?: string;
  scope?: string;
  src?: string;
  metric: number;
  linkDown?: boolean;
}

export interface NetworkObservation {
  links: NetworkLink[];
  routes: NetworkRoute[];
  coverage: string;
  sourceErrs?: Record<string, string>;
  observedAt: string;
  /** Exact projections of domain Observation.HaveLinkDetail / HaveNetworkd. */
  haveLinkDetail: boolean;
  haveNetworkd: boolean;
}

export interface NetworkFirewallRule {
  id: string;
  direction: string;
  action: string;
  proto: string;
  port?: string;
  source?: string;
  dest?: string;
  comment?: string;
}

/** Closed wire vocabulary from internal/domain/network/intent.go. */
export type NetworkIntentKind =
  | "static-address"
  | "address-remove"
  | "static-route"
  | "route-remove"
  | "bond-create"
  | "vlan-create"
  | "bridge-create"
  | "link-remove"
  | "link-master"
  | "link-unmaster"
  | "bond-primary"
  | "fw-rule-add"
  | "fw-rule-del"
  | "dhcp-enable"
  | "dhcp-disable"
  | "mtu-set";

export interface NetworkIntent {
  kind: NetworkIntentKind;
  link?: string;
  addr?: string;
  dst?: string;
  via?: string;
  dev?: string;
  metric?: number;
  mode?: string;
  miimon?: number;
  parent?: string;
  vlanId?: number;
  stp?: string;
  mtu?: number;
  ruleId?: string;
  rule?: NetworkFirewallRule;
}

export interface NetworkIntentVerdict {
  index: number;
  kind: string;
  status: string;
  reason?: string;
  message?: string;
}

export interface NetworkAdminPath {
  link: string;
  addr: string;
}

export interface NetworkPreview {
  intents: NetworkIntentVerdict[];
  blocked: boolean;
  refusals: number;
  survives: boolean;
  survivingPaths: NetworkAdminPath[];
}

export interface NetworkRollbackSchedule {
  planDigest: string;
  deadline: string;
  delaySeconds: number;
  timerUnit: string;
  scriptPath: string;
  partialNote?: string;
}

export interface NetworkApplyResult {
  planDigest: string;
  appliedAt: string;
  rollback?: NetworkRollbackSchedule;
}

export interface NetworkConfirmResult {
  planDigest: string;
  outcome: string;
  at: string;
}

export interface NetworkPendingRollback {
  state: "scheduled" | "confirmed" | "rolled-back" | "skipped-drift" | "unknown";
  planDigest: string;
  deadline?: string;
  secondsRemaining?: number;
  timerPending?: boolean;
  timerUnit?: string;
  scriptPath?: string;
  outcome?: string;
  partialNote?: string;
  settledAt?: string;
}

/** GET /api/v1/network — the host observation and its coverage gaps. */
export function observeNetwork(): Promise<{ observation: NetworkObservation }> {
  return request<{ observation: NetworkObservation }>(NETWORK_OBSERVE_PATH);
}

/** GET /api/v1/network/changes/pending — host-owned rollback projection. */
export function getPendingNetworkChange(): Promise<{ pending: NetworkPendingRollback | null }> {
  return request<{ pending: NetworkPendingRollback | null }>(NETWORK_PENDING_PATH);
}

/** POST /api/v1/network/changes/preview — no configuration is changed. */
export function previewNetworkChanges(intents: NetworkIntent[]): Promise<{ preview: NetworkPreview }> {
  return request<{ preview: NetworkPreview }>(NETWORK_PREVIEW_PATH, {
    method: "POST",
    jsonBody: { intents },
  });
}

/** POST /api/v1/network/changes/apply — carries the domain confirmation gate. */
export function applyNetworkChanges(intents: NetworkIntent[]): Promise<{ result: NetworkApplyResult }> {
  return request<{ result: NetworkApplyResult }>(NETWORK_APPLY_PATH, {
    method: "POST",
    jsonBody: { intents, confirm: true },
  });
}

/** POST /api/v1/network/changes/confirm — caller must have reached the new address. */
export function confirmNetworkChange(planDigest: string): Promise<{ result: NetworkConfirmResult }> {
  return request<{ result: NetworkConfirmResult }>(NETWORK_CONFIRM_PATH, {
    method: "POST",
    jsonBody: { planDigest },
  });
}
