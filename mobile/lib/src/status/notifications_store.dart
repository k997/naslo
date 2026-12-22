/*
 * In-app notification list store (naslo-0t4.5.7). FACT-SOURCE discipline
 * (internal/api/notify.go; architecture.md §11.3 "站内持久记录是事实源"):
 *
 *  - the rendered rows ARE the server's GET /api/v1/notifications answer,
 *    in arrival order, never re-sorted, never merged with local guesses;
 *  - SSE events only trigger [reload] (the StatusBundle hint fan-out);
 *    no SSE frame ever creates, mutates or removes a local row;
 *  - mark-read POSTs {uid}/read (idempotent server-side) and then
 *    RE-READS the list + unread count: the write is never trusted as the
 *    read state (写后必观察);
 *  - pagination rides the server's keyset cursor verbatim; a complete
 *    page never carries a cursor (contract pin), and loadMore only fires
 *    when one exists.
 */
import 'package:flutter/foundation.dart';
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';
import 'status_feed.dart';

class NotificationsStore extends ChangeNotifier
    with DisposeGuardedNotify
    implements Refreshable {
  NotificationsStore({
    required this.client,
    this.pageSize = 100,
    this.onError,
  });

  final NasdClient client;

  /// Server page size (domain default 100; 1..500 validated server-side).
  final int pageSize;

  /// Observability hook for tests: the last failed reload/mark-read.
  void Function(ApiError error)? onError;

  /// The authoritative rows, arrival order (newest first) as answered.
  List<gen.NotificationRecord> records = const [];

  /// The server's continuation anchor; null = exhausted (complete page).
  String? nextCursor;

  int unread = 0;
  bool loading = false;
  bool loadingMore = false;

  /// The last refusal, verbatim, for UiP rendering (null = clean).
  ApiError? loadError;

  bool get complete => nextCursor == null;

  /// Fresh head read: page one + unread count. The two reads are
  /// independent; a refusal in either is carried typed.
  @override
  Future<void> reload() async {
    loading = true;
    notifyIfAlive();
    try {
      final results = await Future.wait([
        client.notificationsList(limit: pageSize),
        client.notificationsUnreadCount(),
      ]);
      final page = results[0] as gen.NotificationsListResponse;
      records = page.notifications;
      nextCursor = page.complete ? null : page.nextCursor;
      unread = results[1] as int;
      loadError = null;
    } on ApiError catch (e) {
      loadError = e;
      onError?.call(e);
    } on Object {
      // Transport-level, any shape: UNCERTAIN marker, never "empty".
      loadError = transportFailureError();
    } finally {
      loading = false;
      notifyIfAlive();
    }
  }

  /// Continuation read: appends the next page (rows stay server-ordered).
  Future<void> loadMore() async {
    final cursor = nextCursor;
    if (cursor == null || loadingMore) return;
    loadingMore = true;
    notifyIfAlive();
    try {
      final page = await client.notificationsList(
        limit: pageSize,
        cursor: cursor,
      );
      // Server keyset: strictly older rows. A repeated uid would be a
      // contract bug - surfaced, not silently deduplicated.
      records = [...records, ...page.notifications];
      nextCursor = page.complete ? null : page.nextCursor;
      loadError = null;
    } on ApiError catch (e) {
      loadError = e;
      onError?.call(e);
    } on Object {
      loadError = transportFailureError();
    } finally {
      loadingMore = false;
      notifyIfAlive();
    }
  }

  /// POST {uid}/read, then RE-READ the list head and the unread count.
  /// The server answers 204 (idempotent replays included); the truth is
  /// the re-read, never the POST. Refusals (unknown uid 404 NOT_FOUND)
  /// rethrow typed for the caller to render verbatim.
  Future<void> markRead(String uid) async {
    await client.notificationMarkRead(uid);
    await reload();
  }
}
