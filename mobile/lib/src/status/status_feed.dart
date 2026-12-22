/*
 * Status home feed (naslo-0t4.5.7): the foreground read planes behind the
 * status home screen, plus the SSE lifecycle that pokes them.
 *
 * Fact-source discipline (notify.go / architecture.md §9/§11.3, mirrored
 * from web/src/api/sse.ts):
 *  - the server read planes (GET /status, GET /notifications, ...) are
 *    the ONLY facts this bundle renders;
 *  - SSE frames (files.changed today; the topic set is a server-side
 *    extension point) are refresh HINTS: an event schedules a re-read of
 *    the loaded planes, it never mutates any local truth;
 *  - a `resync` frame or a stream cut is the same move: re-read; the
 *    disconnect itself is surfaced typed (SsePhase/SseDisconnect) so the
 *    UI can show "disconnected - refresh" honestly instead of pretending
 *    liveness.
 *
 * Refresh coalescing: events arrive in bursts (a directory walk fans out
 * one files.changed per directory). A refresh that is already running
 * marks the pass dirty; ONE re-run follows it. No timers, no dropped
 * signals - every burst settles into at most two refreshes.
 *
 * Session-scoped memory (TransferHub discipline): the bundle is born when
 * a NAS session opens and dies with it; nothing here persists.
 */
import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';
import '../events/sse_client.dart';

/// Marker for "transport-level failure" (UNCERTAIN) carried in a store's
/// loadError: no server answer of any shape - never rendered as data,
/// never folded into "empty".
const String transportFailure = '__transport__';

ApiError transportFailureError() =>
    ApiError.internal(status: 0, message: transportFailure);

/// The store surface the bundle fans refresh hints into.
abstract class Refreshable {
  /// Re-reads the authoritative server state. Never throws: a failure is
  /// typed state on the store (UiP rendering), not a crashed refresh.
  Future<void> reload();

  void dispose();
}

/// Stores whose reloads may outlive the session bundle: an in-flight HTTP
/// read landing after dispose must be DROPPED, not crash the app on
/// notifyListeners (teardown race, widget_test A1 loop pin).
mixin DisposeGuardedNotify on ChangeNotifier {
  bool _notifierDisposed = false;

  @override
  void dispose() {
    _notifierDisposed = true;
    super.dispose();
  }

  /// Notify only while alive; after dispose the result is dropped - the
  /// next owner re-reads anyway.
  void notifyIfAlive() {
    if (!_notifierDisposed) {
      // ignore: invalid_use_of_protected_member
      notifyListeners();
    }
  }
}

/// Everything the status home needs for one NAS session: the SSE client
/// and the read planes the screens own. SSE hints fan out to every
/// [refreshables] entry.
class StatusBundle {
  StatusBundle({
    required this.client,
    this.refreshables = const [],
    this.sseBackoffBase = const Duration(seconds: 1),
    this.sseDelay,
  }) {
    sse = SseClient(
      client: client,
      onChanged: (_) => _hint(),
      onResync: _hint,
      onPhase: (p) => phase.value = p,
      baseBackoff: sseBackoffBase,
      delay: sseDelay ?? _noDelay,
    );
  }

  static Future<void> _noDelay(Duration d) async {}

  late final SseClient sse;

  /// The stream's lifecycle, observable by the status chip (the chip
  /// listens here, not by polling fields).
  final ValueNotifier<SsePhase> phase = ValueNotifier(SsePhase.idle);

  final NasdClient client;

  /// Read planes that re-read themselves on an SSE hint (each store is
  /// its own ChangeNotifier; the screens listen to them directly).
  final List<Refreshable> refreshables;

  final Duration sseBackoffBase;
  final SseDelay? sseDelay;

  bool _refreshRunning = false;
  bool _refreshDirty = false;
  bool _disposed = false;

  /// One SSE frame / resync / manual poke. Coalesces with an in-flight
  /// refresh (see file header).
  void _hint() {
    if (_refreshRunning) {
      _refreshDirty = true;
      return;
    }
    _refreshRunning = true;
    unawaited(_drainHints());
  }

  Future<void> _drainHints() async {
    // First pass is unconditional; hints landing DURING a pass coalesce
    // into exactly one more pass (no timers, no dropped signals). A
    // dispose mid-pass stops the loop: no reload touches a dead store.
    while (true) {
      for (final r in refreshables) {
        if (_disposed) {
          _refreshRunning = false;
          return;
        }
        await r.reload();
      }
      if (_disposed || !_refreshDirty) break;
      _refreshDirty = false;
    }
    _refreshRunning = false;
  }

  /// Foreground lifecycle: the owner (status home screen, via an
  /// app-lifecycle observer) starts the stream when the app is resumed
  /// and stops it otherwise. Background delivery is NOT promised (T7).
  void startForeground() => sse.start();

  void stopForeground() => sse.stop();

  /// Manual refresh (the "refresh even while disconnected" path - the
  /// acceptance criterion). Same coalescing as the SSE hint.
  void manualRefresh() => _hint();

  void dispose() {
    _disposed = true;
    stopForeground();
    phase.dispose();
    for (final r in refreshables) {
      r.dispose();
    }
  }
}

/// The status overview read plane: GET /api/v1/status + the unread
/// notification badge, re-read on every hint.
class StatusFeed extends ChangeNotifier
    with DisposeGuardedNotify
    implements Refreshable {
  StatusFeed({required this.client});

  final NasdClient client;

  gen.StatusView? status;
  int unread = 0;

  /// Typed state of the LAST refresh attempt: null = the current data is
  /// a clean read; a server refusal is carried verbatim (its message);
  /// a transport failure is [transportFailure] - UNCERTAIN, never folded
  /// into "empty", rendered as the localized connection-failed text.
  String? loadError;
  bool loading = false;

  /// Marker for "transport-level failure" (UNCERTAIN).
  static const String transportMarker = transportFailure;

  @override
  Future<void> reload() async {
    loading = true;
    notifyIfAlive();
    try {
      // The two cheap reads of the home page; each answer is rendered
      // verbatim from the server (absent fields stay absent).
      final results = await Future.wait([
        client.statusGet(),
        client.notificationsUnreadCount(),
      ]);
      status = results[0] as gen.StatusView;
      unread = results[1] as int;
      loadError = null;
    } on ApiError catch (e) {
      loadError = e.message;
    } on Object {
      // No server answer of any shape (ClientException, a teardown-race
      // "Client is closed" StateError, ...): UNCERTAIN, never "empty").
      // Load-bearing style note: this leg is deliberately `on Object` -
      // reload() is invoked from timers and the dispose-racing bundle
      // drain, so ANY escape would crash the session UI.
      // No server answer of any shape (ClientException, a teardown-race
      // "Client is closed" StateError, ...): UNCERTAIN, never "empty".
      loadError = transportMarker;
    } finally {
      loading = false;
      notifyIfAlive();
    }
  }
}
