// Package push implements the NAS-side FCM HTTP v1 and APNs notification
// adapters (naslo-tyca, architecture.md §11.3).
//
// The notify worker resolves each recipient to current device registrations.
// This package sends one data-only request per device. FCM's message.data and
// APNs custom fields contain exactly uid, kind, severity, title and body;
// device tokens are provider routing targets and are never part of that data.
// APNs adds only its required aps.content-available background-delivery flag.
//
// Provider credentials are process configuration secrets supplied outside
// argv and the database. Adapter errors are sanitized: HTTP bodies, tokens,
// OAuth assertions and private key material are not included. Network, 429
// and 5xx failures are transient and returned to the notify worker's bounded
// backoff. Invalid provider configuration and malformed requests are typed
// terminal failures; explicit unregistered-token responses are distinct so
// the composition root can revoke the principal-scoped device row.
//
// The package does not import the notify domain. The composition root projects
// a stored notification into Payload, and the worker remains responsible for
// retry timing and terminal state transitions.
//
// The nasd CLI uses fixed HTTPS origins for Google OAuth, FCM and APNs
// production/sandbox. All requests reject redirects. This production path
// uses net/http's default transport, including environment proxies and the
// system trust store, and verifies provider TLS identity. It intentionally
// does not filter destination IP ranges: a DNS change can still cause a TCP
// and TLS handshake to a private address, but cannot by itself authorize an
// application request under normal certificate verification. An operator's
// trusted TLS inspection proxy can read credentials and notification data.
// Config.Client is a trusted composition/test seam; the CLI does not set it.
// A production caller that supplies a custom transport, adds configurable
// origins or changes TLS trust must reassess this destination exemption.
package push
