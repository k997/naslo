/*
 * Notification channel registry client (naslo-jaq, 53j.6 gap ⑤) over
 * internal/api/notify_channels.go — that Go file is the single source of
 * truth; the wire-pin tests (notificationChannels.test.ts) go red by
 * construction if either side drifts.
 *
 * What crosses the wire: the registry's registration NAMES — read back
 * from the domain's Notifier registry (notify.Service.Channels), nothing
 * else. Credentials (SMTP password / webhook URL / push keys) NEVER cross
 * this face. The registration name doubles as the transport type word in
 * the current assembly (smtp/webhook/push, a closed set) — the client
 * renders names verbatim and invents no separate "type" field.
 *
 * An empty registry arrives as [] (a legal absence: no channels are
 * configured; the in-site fact source does not depend on any channel).
 */
import { request } from "./client.ts";

/** GET /api/v1/notification-channels (internal/api/notify_channels.go
 * route literal). */
export const NOTIFICATION_CHANNELS_PATH = "/api/v1/notification-channels";

/** The registry read (field-for-field with api.NotificationChannelsView):
 * names ascending, [] when nothing is registered. */
export interface NotificationChannelsView {
  channels: string[];
}

/** GET /api/v1/notification-channels — the registry's names. */
export function listNotificationChannels(): Promise<NotificationChannelsView> {
  return request<NotificationChannelsView>(NOTIFICATION_CHANNELS_PATH);
}
