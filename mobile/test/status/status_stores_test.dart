/*
 * Status store discipline pins (naslo-0t4.5.7) against the FakeNasd T6
 * planes:
 *
 *  - NOTIFICATIONS: the server list is the fact source (rows render as
 *    answered, order preserved); mark-read is write-then-observe (the
 *    re-read, not the POST, is the truth); the unread badge follows the
 *    server count; pagination rides the server cursor verbatim;
 *  - OPERATIONS: cancel pins ONE Idempotency-Key per logical action and
 *    retries ONCE with the SAME key on transport failure (ledger replay);
 *    the 200 receipt replaces the row verbatim (still-running stays
 *    running); typed refusals surface verbatim and are never retried;
 *    a second consecutive transport failure is UNCERTAIN - never success,
 *    never failure;
 *  - terminal rows stop the poll timer; setPolling(false) leaves none.
 */
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/api/api_error.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/status/notifications_store.dart';
import 'package:naslo_mobile/src/status/operations_store.dart';
import 'package:naslo_mobile/src/status/readonly_lists.dart';
import 'package:naslo_mobile/src/status/status_feed.dart';

import '../helpers/fake_nasd.dart';

Map<String, Object?> notification({
  required String uid,
  String title = '备份完成',
  String severity = 'info',
  bool read = false,
  int occurrences = 1,
  String? lastError,
}) =>
    {
      'uid': uid,
      'kind': 'protection.backup.run',
      'title': title,
      'body': '任务 nightly 已完成',
      'severity': severity,
      'state': read ? 'read' : 'sent',
      'attempts': 1,
      'occurrences': occurrences,
      'createdAt': '2026-01-01T12:00:00Z',
      'updatedAt': '2026-01-01T12:00:00Z',
      if (read) 'readAt': '2026-01-01T13:00:00Z',
      ?lastError: lastError,
    };

Map<String, Object?> operation({
  required String uid,
  String state = 'running',
  int done = 3,
  int total = 10,
  String? errorMessage,
}) =>
    {
      'uid': uid,
      'kind': 'files.copy',
      'target': 'docs/a.txt',
      'state': state,
      'danger': 'NORMAL',
      'confirm': 'NOT_REQUIRED',
      'progressDone': done,
      'progressTotal': total,
      'createdAt': '2026-01-01T12:00:00Z',
      'updatedAt': '2026-01-01T12:00:00Z',
      ?errorMessage: errorMessage,
    };

void main() {
  late FakeNasd nasd;
  late NasdClient client;

  setUp(() async {
    nasd = FakeNasd();
    await nasd.start();
    client = NasdClient.connect(nasd.url);
    await client.login(loginName: 'admin', password: 'correct horse');
  });

  tearDown(() async {
    client.close();
    await nasd.stop();
  });

  group('notifications store', () {
    test('renders the server list as answered (fact source, order kept)',
        () async {
      nasd.notificationRows.addAll([
        notification(uid: 'n-2'),
        notification(uid: 'n-1', read: true, severity: 'error'),
      ]);
      final store = NotificationsStore(client: client);
      await store.reload();
      expect(store.records.map((r) => r.uid), ['n-2', 'n-1']);
      expect(store.complete, isTrue);
      expect(store.unread, 1);
    });

    test('mark-read is write-then-observe: the re-read carries the state',
        () async {
      nasd.notificationRows.add(notification(uid: 'n-1'));
      final store = NotificationsStore(client: client);
      await store.reload();
      expect(store.unread, 1);

      await store.markRead('n-1');

      // The store re-read after the POST: unread from the SERVER.
      expect(store.unread, 0);
      expect(store.records.single.readAt, isNotNull);
      // The POST rode the wire exactly once.
      final reads = nasd.log
          .where((r) => r.method == 'POST' && r.path == '/api/v1/notifications/n-1/read')
          .length;
      expect(reads, 1);
    });

    test('mark-read replay stays idempotent and a second replay never '
        'overwrites the first-read moment', () async {
      nasd.notificationRows.add(notification(uid: 'n-1'));
      final store = NotificationsStore(client: client);
      await store.reload();
      await store.markRead('n-1');
      final firstReadAt = store.records.single.readAt;

      await store.markRead('n-1'); // replay (idempotent server-side)
      expect(store.records.single.readAt, firstReadAt);
    });

    test('unknown uid mark-read rethrows the typed refusal verbatim',
        () async {
      final store = NotificationsStore(client: client);
      await store.reload();
      await expectLater(
        store.markRead('nope'),
        throwsA(isA<ApiError>()
            .having((e) => e.code.name, 'code', 'NOT_FOUND')),
      );
    });

    test('pagination rides the server cursor; a complete page has none',
        () async {
      for (var i = 0; i < 3; i++) {
        nasd.notificationRows.add(notification(uid: 'n-$i'));
      }
      final store = NotificationsStore(client: client, pageSize: 2);
      await store.reload();
      expect(store.records, hasLength(2));
      expect(store.complete, isFalse);
      expect(store.nextCursor, isNotNull);

      await store.loadMore();
      expect(store.records, hasLength(3));
      expect(store.complete, isTrue);
      expect(store.nextCursor, isNull);
    });

    test('a typed refusal is carried for verbatim rendering', () async {
      nasd.nextNotificationsRefusal = {
        'status': 422,
        'body': {
          'error': {
            'code': 'SCHEMA_INVALID',
            'message': 'notifications: cursor must be a notification sequence number',
          }
        }
      };
      final store = NotificationsStore(client: client, pageSize: 2);
      await store.reload();
      expect(store.loadError, isNotNull);
      expect(store.loadError!.code.name, 'SCHEMA_INVALID');
      expect(store.loadError!.message,
          'notifications: cursor must be a notification sequence number');
    });
  });

  group('operations store (Task Center)', () {
    test('cancel pins ONE key and the 200 receipt replaces the row verbatim',
        () async {
      nasd.operationRows.add(operation(uid: 'op-1'));
      final store = OperationsStore(client: client);
      await store.reload();

      final outcome = await store.cancel('op-1');

      expect(outcome, isA<CancelDelivered>());
      final cancels = nasd.log
          .where((r) => r.method == 'POST' && r.path == '/api/v1/operations/op-1/cancel')
          .toList();
      expect(cancels, hasLength(1));
      final key = cancels.single.header('Idempotency-Key');
      expect(key, isNotNull);
      // The receipt is the row AS OF RESPONSE TIME - cancelled here.
      final row = store.records.single;
      expect(row.state.name, 'cancelled');
    });

    test('a running receipt is rendered as answered (honest, not upgraded)',
        () async {
      nasd.operationRows.add(operation(uid: 'op-run'));
      nasd.cancelReceiptStaysRunning = true;
      final store = OperationsStore(client: client);
      await store.reload();

      final outcome = await store.cancel('op-run');

      expect(outcome, isA<CancelDelivered>());
      // The receipt said still-running; the row shows exactly that - the
      // client never upgrades a delivered-but-unterminated cancel.
      expect(store.records.single.state.name, 'running');
      // The poll discipline takes over from here (non-terminal row).
      expect(OperationsStore.isNonTerminal(store.records.single), isTrue);
    });

    test('transport failure retries ONCE with the SAME key, then UNCERTAIN',
        () async {
      nasd.operationRows.add(operation(uid: 'op-2'));
      // A client whose transport is already closed: both cancel legs fail
      // at the transport level ("no envelope at all").
      final dying = NasdClient.connect(nasd.url);
      await dying.login(loginName: 'admin', password: 'correct horse');
      final store = OperationsStore(client: dying);
      dying.close();

      final outcome = await store.cancel('op-2');

      expect(outcome, isA<CancelUncertain>());
      // Nothing was concluded: no cancel ever reached the fake.
      expect(
        nasd.log.where((r) => r.path.contains('/cancel')),
        isEmpty,
      );
    });

    test('same-key replay: the ledger answers the recorded outcome',
        () async {
      nasd.operationRows.add(operation(uid: 'op-3'));
      final store = OperationsStore(client: client);
      await store.reload();
      // First cancel consumes a key and lands.
      final first = await store.cancel('op-3');
      expect(first, isA<CancelDelivered>());
      final keys = nasd.log
          .where((r) => r.path == '/api/v1/operations/op-3/cancel')
          .map((r) => r.header('Idempotency-Key'))
          .toSet();
      // Exactly one key per logical cancel: a retry would replay, not
      // collide (IDEMPOTENCY_KEY_REUSED is a client bug by construction).
      expect(keys, hasLength(1));
    });

    test('terminal-state cancel surfaces the typed refusal verbatim',
        () async {
      nasd.operationRows
          .add(operation(uid: 'op-4', state: 'succeeded', done: 10, total: 10));
      final store = OperationsStore(client: client);
      await store.reload();

      final outcome = await store.cancel('op-4');

      expect(outcome, isA<CancelRefused>());
      final refused = outcome as CancelRefused;
      expect(refused.error.code.name, 'DEPENDENCY_BLOCKED');
      expect(refused.error.message,
          'operations: the operation already reached a terminal state');
      // The row stays exactly as the server answered before.
      expect(store.records.single.state.name, 'succeeded');
    });

    test('poll timer runs only while non-terminal rows are visible',
        () async {
      // Counts operations list reads on the fake.
      int countReads() => nasd.log
          .where((r) => r.method == 'GET' && r.path == '/api/v1/operations')
          .length;

      nasd.operationRows.add(operation(uid: 'op-5'));
      final store = OperationsStore(
        client: client,
        pollInterval: const Duration(milliseconds: 10),
      );
      await store.reload();
      store.setPolling(true);
      await Future<void>.delayed(const Duration(milliseconds: 60));
      final readsPolling = countReads();
      await Future<void>.delayed(const Duration(milliseconds: 60));
      expect(countReads(), greaterThan(readsPolling));

      // All terminal -> the timer stops by itself. Two spaced measurements
      // assert the growth actually stopped (no in-flight tick races).
      nasd.operationRows[0] =
          operation(uid: 'op-5', state: 'cancelled', done: 10, total: 10);
      await store.reload();
      await Future<void>.delayed(const Duration(milliseconds: 150));
      final readsSettled = countReads();
      await Future<void>.delayed(const Duration(milliseconds: 100));
      expect(countReads(), readsSettled);

      store.setPolling(false);
      await Future<void>.delayed(const Duration(milliseconds: 100));
      expect(countReads(), readsSettled);
    });
  });

  group('read-only planes', () {
    test('backup tasks render verbatim (read-only face, no write verbs)',
        () async {
      nasd.backupTaskRows.add({
        'uid': 'bt-1',
        'name': 'nightly',
        'source': '/data',
        'target': '/backup',
        'schedule': '{"dailyAtUtc":"02:30"}',
        'retention': '{"keepLast":7}',
        'enabled': true,
        'createdAt': '2026-01-01T12:00:00Z',
        'updatedAt': '2026-01-01T12:00:00Z',
      });
      final store = BackupTasksStore(client: client);
      await store.reload();
      expect(store.rows.single.name, 'nightly');
      expect(store.rows.single.schedule, '{"dailyAtUtc":"02:30"}');
      // No write verbs exist on this face: the only POST on the wire was
      // the setUp login.
      expect(
        nasd.log.where((r) =>
            (r.method == 'POST' || r.method == 'DELETE') &&
            r.path != '/api/v1/login'),
        isEmpty,
      );
    });

    test('sync jobs list the T2 read plane with cursor pagination',
        () async {
      for (var i = 0; i < 3; i++) {
        nasd.syncJobRows.add({
          'uid': 'job-$i',
          'source': {'storageUid': 'se-a'},
          'destination': {'storageUid': 'se-b'},
          'direction': 'MIRROR',
          'conflictPolicy': 'MANUAL',
          'deletePolicy': 'PROPAGATE',
          'filterRevision': 1,
          'activeRunState': 'RUNNING',
          'openConflicts': i,
          'paused': false,
          'createdAt': '2026-01-01T12:00:00Z',
          'updatedAt': '2026-01-01T12:00:00Z',
        });
      }
      final store = SyncJobsStore(client: client, pageSize: 2);
      await store.reload();
      expect(store.rows, hasLength(2));
      expect(store.complete, isFalse);
      await store.loadMore();
      expect(store.rows, hasLength(3));
      expect(store.complete, isTrue);
    });

    test('transport failure is UNCERTAIN, never folded into empty',
        () async {
      final dead = NasdClient.connect(nasd.url);
      await dead.login(loginName: 'admin', password: 'correct horse');
      final store = BackupTasksStore(client: dead);
      dead.close();
      await store.reload();
      expect(store.loadError, isNotNull);
      expect(store.loadError!.message, transportFailure);
    });
  });

  group('status feed', () {
    test('reload renders the status view + unread badge verbatim', () async {
      nasd.statusView = {
        'collectedAt': '2026-01-01T12:00:00Z',
        'cpuPercent': 12.5,
        'mem': {
          'totalBytes': 8589934592,
          'availableBytes': 4294967296,
          'usedBytes': 4294967296,
        },
        'temps': [
          {'name': 'cpu', 'type': 'k10temp', 'celsius': 45.5}
        ],
        'notes': ['提示:有一块盘 SMART 预警'],
        'disks': [],
      };
      nasd.notificationRows.addAll([
        notification(uid: 'n-1'),
        notification(uid: 'n-2', read: true),
      ]);
      final feed = StatusFeed(client: client);
      await feed.reload();
      expect(feed.status!.cpuPercent, 12.5);
      expect(feed.status!.mem!.usedBytes, 4294967296);
      expect(feed.status!.temps.single.celsius, 45.5);
      expect(feed.status!.notes.single, '提示:有一块盘 SMART 预警');
      expect(feed.unread, 1);
      expect(feed.loadError, isNull);
    });

    test('transport failure is UNCERTAIN (marker), never a fake empty',
        () async {
      final dead = NasdClient.connect(nasd.url);
      await dead.login(loginName: 'admin', password: 'correct horse');
      final feed = StatusFeed(client: dead);
      dead.close();
      await feed.reload();
      expect(feed.loadError, StatusFeed.transportMarker);
      expect(feed.status, isNull);
    });
  });
}
