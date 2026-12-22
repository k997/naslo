/*
 * Per-NAS session runtime (naslo-awk seams ③②): one [NasSession] owns
 * this instance's cookie jar + transport + typed client, so two NAS
 * sessions cannot see each other's cookies, headers or error events.
 * The factory is the only place sessions are born.
 */
import 'dart:io';

import 'package:nasd_api/api.dart' as gen;

import '../api/cookie_jar.dart';
import '../api/nasd_client.dart';
import '../api/unauthorized_events.dart';
import 'nas_registry.dart';

/// A live connection to ONE NAS instance.
class NasSession {
  NasSession._({
    required this.instance,
    required this.client,
    required this.events,
  });

  final NasInstance instance;
  final NasdClient client;

  /// This session's 401 seam; the app subscribes once per active session
  /// (a server-side revocation elsewhere returns here as 401).
  final UnauthorizedEvents events;

  CookieJar get jar => client.jar;

  void close() => client.close();
}

/// Opens isolated sessions. The per-instance cache directory resolver
/// keeps on-disk caches separate (seam ③ cache isolation; wired to
/// path_provider at app level, faked in tests). Vault rehydration is
/// deliberately NOT a factory hook: the UI composes
/// UnlockGate -> vault.load -> jar.restore explicitly, so the biometric
/// gate cannot be bypassed by opening a session.
typedef CacheDirResolver = Future<String?> Function(NasInstance instance);

/// Builds the inner HttpClient for a new session. Injectable so tests
/// can hand out REAL clients (constructed under HttpOverrides.runZoned -
/// flutter_test installs a global mock that would swallow every request
/// with an empty 400). Production leaves it null: the transport builds
/// its own.
typedef HttpClientFactory = HttpClient? Function();

class NasSessionFactory {
  NasSessionFactory({this.cacheDirResolver, this.httpClientFactory});

  /// Optional: resolves this instance's private cache directory (never
  /// shared across instances).
  final CacheDirResolver? cacheDirResolver;

  /// Optional: transport factory for opened sessions.
  final HttpClientFactory? httpClientFactory;

  final Map<String, NasSession> _live = <String, NasSession>{};

  /// Opens (or returns the already-open) session for [instance]. The
  /// fresh jar starts EMPTY; restoring stored credentials is the
  /// caller's explicit, gated step.
  NasSession open(NasInstance instance) {
    final existing = _live[instance.id];
    if (existing != null) return existing;
    final events = UnauthorizedEvents();
    final client = NasdClient.connect(
      instance.baseUrl,
      events: events,
      httpClient: httpClientFactory?.call(),
    );
    final session = NasSession._(instance: instance, client: client, events: events);
    _live[instance.id] = session;
    return session;
  }

  NasSession? live(String instanceId) => _live[instanceId];

  /// Every currently open session (test/diagnostic view of the live set).
  List<NasSession> get liveSessions => List.unmodifiable(_live.values);

  /// Closes every open session EXCEPT [keepId] (naslo-0cx7x ①: switching
  /// NAS leaked the previous instance's HttpClient - keep-alive sockets,
  /// TLS session state and a still-valid cookie set - until process end,
  /// because [open] only ever adds to `_live`).
  ///
  /// A switch is NOT a logout: the closed session's vault record and on-disk
  /// data stay untouched; only the in-memory transport dies.
  void closeAllExcept(String keepId) {
    for (final id in _live.keys.toList()) {
      if (id != keepId) close(id);
    }
  }

  /// Closes and forgets a session (logout/remove-NAS local cleanup).
  /// Returns the dead session's jar content owner for the caller's
  /// cleanup convenience.
  NasSession? close(String instanceId) {
    final s = _live.remove(instanceId);
    s?.close();
    return s;
  }
}

/// Re-export for callers that want the typed response without importing
/// the generated package everywhere (UI shows LoginResponse identity).
typedef LoginResponse = gen.LoginResponse;
typedef AccountSession = gen.AccountSession;
