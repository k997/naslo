/*
 * Read-only status list stores (naslo-0t4.5.7):
 *
 *  - BackupTasksStore: GET /api/v1/backup/tasks - the read-only backup
 *    status face. Rows render verbatim (schedule/retention are canonical
 *    single-line JSON from the server and are shown AS SENT - the client
 *    invents no parser and no write verbs; backup mutations live in the
 *    Web flows).
 *
 *  - SyncJobsStore: GET /api/v1/sync/jobs - the T2 read plane (paged
 *    keyset cursor verbatim). This client lists jobs and their in-flight
 *    state words; job authoring/conflict resolution stay out of T6 scope.
 *
 * Both are plain facts readers: SSE hints re-read them like every other
 * plane; refusals are carried typed; a transport failure is UNCERTAIN
 * (message marker), never folded into "empty".
 */
import 'package:flutter/foundation.dart';
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';
import 'status_feed.dart';

// transportFailure / transportFailureError() live in status_feed.dart
// (the shared marker home for the T6 stores).

/// GET /api/v1/backup/tasks - read-only backup status (see file header).
class BackupTasksStore extends ChangeNotifier
    with DisposeGuardedNotify
    implements Refreshable {
  BackupTasksStore({required this.client});

  final NasdClient client;

  List<gen.BackupTaskView> rows = const [];
  ApiError? loadError;
  bool loading = false;

  @override
  Future<void> reload() async {
    loading = true;
    notifyIfAlive();
    try {
      final res = await client.backupTasksList();
      rows = res.tasks;
      loadError = null;
    } on ApiError catch (e) {
      loadError = e;
    } on Object {
      // No server answer of any shape (ClientException, a teardown-race
      // "Client is closed" StateError, ...): UNCERTAIN, never "empty".
      loadError = transportFailureError();
    } finally {
      loading = false;
      notifyIfAlive();
    }
  }
}

/// GET /api/v1/sync/jobs - the T2 read plane (see file header).
class SyncJobsStore extends ChangeNotifier
    with DisposeGuardedNotify
    implements Refreshable {
  SyncJobsStore({required this.client, this.pageSize = 100});

  final NasdClient client;
  final int pageSize;

  List<gen.SyncJobSummary> rows = const [];
  String? nextCursor;
  ApiError? loadError;
  bool loading = false;
  bool loadingMore = false;

  bool get complete => nextCursor == null;

  @override
  Future<void> reload() async {
    loading = true;
    notifyIfAlive();
    try {
      final page = await client.syncJobsList(limit: pageSize);
      rows = page.jobs;
      nextCursor = page.complete ? null : page.nextCursor;
      loadError = null;
    } on ApiError catch (e) {
      loadError = e;
    } on Object {
      // No server answer of any shape (ClientException, a teardown-race
      // "Client is closed" StateError, ...): UNCERTAIN, never "empty".
      loadError = transportFailureError();
    } finally {
      loading = false;
      notifyIfAlive();
    }
  }

  Future<void> loadMore() async {
    final cursor = nextCursor;
    if (cursor == null || loadingMore) return;
    loadingMore = true;
    notifyIfAlive();
    try {
      final page = await client.syncJobsList(
        limit: pageSize,
        cursor: cursor,
      );
      rows = [...rows, ...page.jobs];
      nextCursor = page.complete ? null : page.nextCursor;
      loadError = null;
    } on ApiError catch (e) {
      loadError = e;
    } on Object {
      // No server answer of any shape (ClientException, a teardown-race
      // "Client is closed" StateError, ...): UNCERTAIN, never "empty".
      loadError = transportFailureError();
    } finally {
      loadingMore = false;
      notifyIfAlive();
    }
  }
}
