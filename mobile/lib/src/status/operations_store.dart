/*
 * Task Center store (naslo-0t4.5.7): Operation rows and the cancel verb,
 * contract: internal/api/operations.go.
 *
 * Presentation discipline (the T4 transfer_hub settlement rules, applied
 * to the Operation face):
 *  - rows render EXACTLY what GET /operations answers (six-state
 *    vocabulary, progress kept as the server keeps it, errorMessage
 *    verbatim); the client never folds, translates or re-derives states;
 *  - CANCEL: the 200 answer is the row AT RESPONSE TIME. A running leg
 *    may legitimately still answer running ("请求已送达,终态经重读观察")
 *    - rendered honestly, never upgraded to cancelled;
 *  - the cancel Idempotency-Key is PINNED per logical cancel: a lost
 *    response retries ONCE with the SAME key - provable recovery under
 *    the server ledger (first submission executes; a replay answers the
 *    recorded row with the same 200). A second consecutive transport
 *    failure is UNCERTAIN: the outcome is unknown, the only resolution
 *    is observation (reload / row GET). UNCERTAIN is never rendered as
 *    success or failure (三态纪律);
 *  - typed refusals (DEPENDENCY_BLOCKED terminal-state refusal,
 *    IDEMPOTENCY_KEY_REUSED, ...) surface verbatim; deterministic
 *    failures are never retried (工程纪律 6);
 *  - live observation: the SSE stream on this deployment delivers only
 *    the files topic (internal/api/events.go forces topics=files), so
 *    terminal states arrive via the poll loop below - it runs ONLY while
 *    the screen is open AND at least one visible row is non-terminal
 *    (queued/running/interrupted); all-terminal rows stop the timer.
 */
import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';
import '../api/nasd_http_client.dart';
import 'status_feed.dart';

/// The outcome of one cancel attempt - the three states, never collapsed.
sealed class CancelOutcome {
  const CancelOutcome();
}

/// The server answered 200 with the row as of response time (verbatim;
/// state may still be running).
class CancelDelivered extends CancelOutcome {
  const CancelDelivered(this.view);
  final gen.OperationView view;
}

/// The server refused, typed. Verbatim rendering is the caller's job.
class CancelRefused extends CancelOutcome {
  const CancelRefused(this.error);
  final ApiError error;
}

/// Two consecutive transport failures: the request MAY have landed (the
/// ledger would replay it under the same key) but nothing is provable
/// from here. Observe; do not re-send, do not conclude.
class CancelUncertain extends CancelOutcome {
  const CancelUncertain(this.detail);
  final String detail;
}

class OperationsStore extends ChangeNotifier
    with DisposeGuardedNotify
    implements Refreshable {
  OperationsStore({
    required this.client,
    this.pageSize = 100,
    this.pollInterval = const Duration(seconds: 5),
    this.onError,
  });

  final NasdClient client;

  final int pageSize;

  /// Observation cadence while the screen is open with non-terminal rows.
  final Duration pollInterval;

  void Function(ApiError error)? onError;

  List<gen.OperationView> records = const [];
  String? nextCursor;
  bool loading = false;
  bool loadingMore = false;
  ApiError? loadError;

  /// The in-flight cancel, if any (one at a time per uid).
  final Set<String> _cancelling = {};

  bool get complete => nextCursor == null;

  bool isCancelling(String uid) => _cancelling.contains(uid);

  /// §9 non-terminal vocabulary (six-state words; terminal = succeeded/
  /// failed/cancelled/interrupted).
  static bool isNonTerminal(gen.OperationView row) =>
      switch (row.state) {
        gen.OperationViewStateEnum.queued ||
        gen.OperationViewStateEnum.running ||
        gen.OperationViewStateEnum.interrupted => true,
        _ => false,
      };

  bool get hasNonTerminal => records.any(isNonTerminal);

  /* ---- polling loop ------------------------------------------------- */

  Timer? _timer;
  bool _pollingRequested = false;

  /// The screen turns this on in initState and off in dispose. The timer
  /// actually ticks only while non-terminal rows are visible.
  void setPolling(bool active) {
    _pollingRequested = active;
    _syncTimer();
  }

  void _syncTimer() {
    final shouldTick = _pollingRequested && hasNonTerminal;
    if (shouldTick && _timer == null) {
      _timer = Timer.periodic(pollInterval, (_) {
        unawaited(reload());
      });
    } else if (!shouldTick && _timer != null) {
      _timer!.cancel();
      _timer = null;
    }
  }

  /* ---- reads --------------------------------------------------------- */

  @override
  Future<void> reload() async {
    loading = true;
    notifyIfAlive();
    try {
      final page = await client.operationsList(limit: pageSize);
      records = page.operations;
      nextCursor = page.complete ? null : page.nextCursor;
      loadError = null;
    } on ApiError catch (e) {
      loadError = e;
      onError?.call(e);
    } on Object {
      // Transport-level, any shape: UNCERTAIN marker, never "empty".
      loadError = transportFailureError();
    } finally {
      loading = false;
      _syncTimer();
      notifyIfAlive();
    }
  }

  Future<void> loadMore() async {
    final cursor = nextCursor;
    if (cursor == null || loadingMore) return;
    loadingMore = true;
    notifyIfAlive();
    try {
      final page =
          await client.operationsList(limit: pageSize, cursor: cursor);
      records = [...records, ...page.operations];
      nextCursor = page.complete ? null : page.nextCursor;
      loadError = null;
    } on ApiError catch (e) {
      loadError = e;
      onError?.call(e);
    } on Object {
      loadError = transportFailureError();
    } finally {
      loadingMore = false;
      _syncTimer();
      notifyIfAlive();
    }
  }

  /// Re-reads ONE row (the detail sheet's refresh; also the observation
  /// leg for an UNCERTAIN cancel). Replaces the row verbatim.
  Future<gen.OperationView> refreshRow(String uid) async {
    final view = await client.operationGet(uid);
    _replaceRow(view);
    return view;
  }

  void _replaceRow(gen.OperationView view) {
    final idx = records.indexWhere((r) => r.uid == view.uid);
    if (idx >= 0) {
      records = [...records.sublist(0, idx), view, ...records.sublist(idx + 1)];
    } else {
      records = [...records, view];
    }
    _syncTimer();
    notifyIfAlive();
  }

  /* ---- cancel -------------------------------------------------------- */

  /// Requests cancellation of [uid]. See the file header for the three
  /// outcomes and the pinned-key replay leg.
  Future<CancelOutcome> cancel(String uid) async {
    if (_cancelling.contains(uid)) {
      return const CancelUncertain('cancel already in flight');
    }
    _cancelling.add(uid);
    notifyIfAlive();
    try {
      // One key per logical cancel: the retry leg reuses it so the
      // server's ledger can replay the recorded outcome instead of
      // colliding (IDEMPOTENCY_KEY_REUSED) or double-refusing.
      final key = uuidV4();
      try {
        final view = await client.operationCancel(uid, key);
        _replaceRow(view);
        return CancelDelivered(view);
      } on ApiError catch (e) {
        // Typed server refusal: deterministic, never retried.
        return CancelRefused(e);
      } on Object catch (e) {
        // Transport-level failure of ANY shape (ClientException, the
        // "Client is closed" StateError of a racing teardown, ...): the
        // call produced no server answer, so the request MAY have landed.
        // ONE same-key retry is provable recovery under the ledger.
        try {
          final view = await client.operationCancel(uid, key);
          _replaceRow(view);
          return CancelDelivered(view);
        } on ApiError catch (e2) {
          return CancelRefused(e2);
        } on Object {
          return CancelUncertain(e.toString());
        }
      }
    } finally {
      _cancelling.remove(uid);
      notifyIfAlive();
    }
  }

  @override
  void dispose() {
    _timer?.cancel();
    _timer = null;
    super.dispose();
  }
}
