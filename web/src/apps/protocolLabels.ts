/*
 * Localized presentation of the protocol observation vocabulary
 * (naslo-mu545). The observation payload keeps its wire words verbatim on
 * the row's data-word attributes — these helpers only translate the
 * KNOWN vocabulary at the presentation edge, exactly like
 * storageLabels.ts. A word outside the known set renders verbatim so a
 * newer server word is never hidden or guessed.
 */
import { t, type CatalogKey } from "../i18n.ts";

/** Availability fold (storage.Availability* — the same three words the
 * storage faces use; the keys are shared, not duplicated). */
const AVAILABILITY_LABELS: Record<string, CatalogKey> = {
  Available: "storage.status.availability.available",
  Unavailable: "storage.status.availability.unavailable",
  Unknown: "storage.status.availability.unknown",
};

/** Evidence-axis outcomes (L1 reachability, L2 structure/face, L3 byte
 * identity — the provider constants in internal/providers/*). */
const OUTCOME_LABELS: Record<string, CatalogKey> = {
  Reachable: "protocols.word.reachable",
  Unreachable: "protocols.word.unreachable",
  Served: "protocols.word.served",
  NotServed: "protocols.word.notServed",
  Valid: "protocols.word.valid",
  Invalid: "protocols.word.invalid",
  Match: "protocols.word.match",
  Drift: "protocols.word.drift",
  Unknown: "protocols.word.unknown",
};

/** S3 probe verdicts (s3gateway.ProbeVerdict). */
const VERDICT_LABELS: Record<string, CatalogKey> = {
  positive: "protocols.word.positive",
  undecided: "protocols.word.undecided",
  negative: "protocols.word.negative",
};

/** S3 policy-match outcomes (s3gateway.Policy*). */
const POLICY_LABELS: Record<string, CatalogKey> = {
  equal: "protocols.word.equal",
  drifted: "protocols.word.drifted",
  "absent-as-declared": "protocols.word.absentAsDeclared",
  "present-but-undeclared": "protocols.word.presentButUndeclared",
  undecided: "protocols.word.undecided",
};

/** Account status words of the SFTPGo users face. */
const ACCOUNT_STATUS_LABELS: Record<string, CatalogKey> = {
  enabled: "protocols.word.enabled",
  disabled: "protocols.word.disabled",
};

/** Apply/lifecycle receipt states (sharing_ftpsftp.go applied/unknown;
 * sharing_gerbera.go deployed/unknown — naslo-g30og: the receipt reads in
 * user language, the raw word stays on data-state/data-word). */
const RECEIPT_STATE_LABELS: Record<string, CatalogKey> = {
  applied: "protocols.receipt.state.applied",
  deployed: "protocols.receipt.state.deployed",
  unknown: "protocols.receipt.state.unknown",
};

function labelOf(table: Record<string, CatalogKey>, value: string): string {
  const key = table[value];
  return key === undefined ? value : t(key);
}

export function protocolAvailabilityLabel(value: string): string {
  return labelOf(AVAILABILITY_LABELS, value);
}

export function protocolOutcomeLabel(value: string): string {
  return labelOf(OUTCOME_LABELS, value);
}

export function protocolVerdictLabel(value: string): string {
  return labelOf(VERDICT_LABELS, value);
}

export function protocolPolicyLabel(value: string): string {
  return labelOf(POLICY_LABELS, value);
}

export function protocolAccountStatusLabel(value: string): string {
  return labelOf(ACCOUNT_STATUS_LABELS, value);
}

export function protocolReceiptStateLabel(value: string): string {
  return labelOf(RECEIPT_STATE_LABELS, value);
}
