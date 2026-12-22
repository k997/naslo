/*
 * Notification subscription-rules client (naslo-53j.6 Notifications
 * tab) over internal/api/rules.go (naslo-04v) — that Go file is the
 * single source of truth; the wire-pin tests (notificationRules.test.ts)
 * go red by construction if either side drifts.
 *
 * Routes (rules.go Handler):
 *
 *   GET    /api/v1/notification-rules       → {rules: [...]} (registration
 *                                               order; empty registry = [])
 *   POST   /api/v1/notification-rules       → 201 + the rule projection
 *                                               (uid/created/updated are
 *                                               minted server-side; the
 *                                               request body never carries
 *                                               them)
 *   DELETE /api/v1/notification-rules/{uid} → 204 (no body)
 *
 * Vocabulary/validation is the domain's single point (ValidateRule):
 * severity ∈ INFO/WARNING/ERROR/CRITICAL, kind ∈ ALERT/RECOVERY, and the
 * channel must be an opaque local connection reference (1..256 bytes of
 * [A-Za-z0-9._:/-], no scheme, no "//" authority). Violations answer
 * typed SCHEMA_INVALID verbatim — the client sends what the form holds
 * and renders the refusal in place, never pre-validates with a copied
 * vocabulary (one vocabulary, one owner).
 *
 * Honesty: no channel-enumeration endpoint exists on this face — the
 * registry keys of the server's Notifier table never cross the wire. The
 * channel names a client can see are exactly the channel strings recorded
 * on rules; the view presents them as that fact, never as a registry
 * readout.
 */
import { request } from "./client.ts";

/** GET+POST /api/v1/notification-rules (internal/api/rules.go route
 * literal). */
export const NOTIFICATION_RULES_PATH = "/api/v1/notification-rules";
/** DELETE /api/v1/notification-rules/{uid} (route literal; {uid} is the
 * server-minted rule uid). */
export const NOTIFICATION_RULE_PATH = "/api/v1/notification-rules/{uid}";

/** Subscription filter selector (api.NotificationRuleSelector, the domain
 * Selector's mirror): every non-empty axis must hit, an empty axis is a
 * wildcard. The domain requires at least one condition. */
export interface NotificationRuleSelector {
  severities?: string[];
  kinds?: string[];
  subjectPrefix?: string;
}

/** POST /api/v1/notification-rules request body (rules.go
 * NotificationRuleSpec, field-for-field): no uid, no timestamps — those
 * are minted server-side. */
export interface NotificationRuleSpec {
  name: string;
  recipient: string;
  channel: string;
  selector: NotificationRuleSelector;
}

/** One registered rule (api.NotificationRule, field-for-field).
 * createdAt/updatedAt are the server's jsonx timestamps. */
export interface NotificationRule {
  uid: string;
  name: string;
  recipient: string;
  channel: string;
  selector: NotificationRuleSelector;
  createdAt: string;
  updatedAt: string;
}

/** GET /api/v1/notification-rules — the full registry in registration
 * order; the empty registry arrives as []. */
export function listNotificationRules(): Promise<{ rules: NotificationRule[] }> {
  return request<{ rules: NotificationRule[] }>(NOTIFICATION_RULES_PATH);
}

/** POST /api/v1/notification-rules — register one rule. Resolves with the
 * 201 projection. Typed refusals (SCHEMA_INVALID from ValidateRule
 * included) surface as ApiError with the server envelope verbatim; the
 * caller renders them in place — exactly one submit, never a blind
 * retry. */
export function addNotificationRule(spec: NotificationRuleSpec): Promise<NotificationRule> {
  return request<NotificationRule>(NOTIFICATION_RULES_PATH, {
    method: "POST",
    jsonBody: spec,
  });
}

/** DELETE /api/v1/notification-rules/{uid} — revoke one subscription.
 * Resolves undefined on the 204. Deleting a rule never touches the
 * already-delivered notification records (rules.go header). Unknown uid →
 * typed NOT_FOUND verbatim. */
export function removeNotificationRule(uid: string): Promise<void> {
  return request<void>(
    NOTIFICATION_RULE_PATH.replace("{uid}", encodeURIComponent(uid)),
    { method: "DELETE" },
  );
}
