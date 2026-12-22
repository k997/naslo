/*
 * Notification-tap intent + the re-auth-gated detail read (naslo-0t4.5.8
 * acceptance 3). Pins:
 *
 *  - the intent carries {instanceId, notificationUid, receivedAt} and
 *    NOTHING else - never a URL (the target is the user-configured
 *    registry entry), never content;
 *  - the resolver is the single enforcement point of "no detail prefetch
 *    while unauthenticated": an unauthenticated session yields a typed
 *    refusal and ZERO /notifications calls (asserted on the wire log);
 *  - an authenticated session reads the fact source on the SAME
 *    user-configured base URL and locates the row, paging bounded;
 *  - a row older than the page bound answers notListed, not an endless
 *    walk.
 */
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/push/pending_tap.dart';

import '../helpers/fake_nasd.dart';

void main() {
  late FakeNasd nasd;
  late NasdClient client;

  setUp(() async {
    nasd = FakeNasd();
    await nasd.start();
    client = NasdClient.connect(nasd.url);
  });

  tearDown(() async {
    client.close();
    await nasd.stop();
  });

  group('intent shape', () {
    test('round-trips exactly three routing fields', () {
      final tap = PendingNotificationTap(
        instanceId: 'inst-a',
        notificationUid: 'n-0042',
        receivedAt: DateTime.utc(2026, 1, 1, 12),
      );
      final restored = PendingNotificationTap.fromJson(tap.toJson());
      expect(restored.instanceId, 'inst-a');
      expect(restored.notificationUid, 'n-0042');
      expect(restored.receivedAt.isUtc, isTrue);
      expect(
        tap.toJson().keys.toSet(),
        <String>{'instanceId', 'notificationUid', 'receivedAt'},
        reason: 'no URL, no content - routing only',
      );
    });
  });

  group('PendingTapBook', () {
    test('set/current/clear round-trips through the store', () async {
      final store = MemoryPendingTapStore();
      final book = PendingTapBook(store: store);
      await book.load();
      expect(book.current, isNull);

      final tap = PendingNotificationTap(
        instanceId: 'inst-a',
        notificationUid: 'n-0042',
        receivedAt: DateTime.utc(2026, 1, 1, 12),
      );
      await book.set(tap);
      expect(book.current!.notificationUid, 'n-0042');

      // A fresh book over the same storage sees the same intent.
      final book2 = PendingTapBook(store: store);
      await book2.load();
      expect(book2.current!.instanceId, 'inst-a');

      await book2.clear();
      final book3 = PendingTapBook(store: store);
      await book3.load();
      expect(book3.current, isNull);
    });
  });

  group('PendingTapResolver (acceptance 3)', () {
    test('unauthenticated: typed refusal and ZERO /notifications calls',
        () async {
      nasd.notificationRows.add({
        'uid': 'n-0001',
        'kind': 'backup',
        'title': '备份任务失败',
        'body': '请查看任务中心。',
        'severity': 'warning',
        'state': 'unread',
        'attempts': 0,
        'occurrences': 1,
        'createdAt': '2026-01-01T12:00:00Z',
        'updatedAt': '2026-01-01T12:00:00Z',
      });

      final resolution = await PendingTapResolver().resolve(
        client: client,
        notificationUid: 'n-0001',
      );

      expect(resolution.kind, TapDetailKind.unauthenticated);
      expect(resolution.record, isNull);
      // The probe ran (re-auth verification against the configured
      // address)...
      expect(
        nasd.log.where((r) => r.path == '/api/v1/account/sessions'),
        isNotEmpty,
      );
      // ...but the detail was NEVER prefetched.
      expect(
        nasd.log.where((r) => r.path.startsWith('/api/v1/notifications')),
        isEmpty,
        reason: '未鉴权状态不预取详情 - pinned on the wire log',
      );
    });

    test('authenticated: reads the fact source and locates the row',
        () async {
      await client.login(loginName: 'admin', password: 'correct horse');
      nasd.notificationRows.add({
        'uid': 'n-0007',
        'kind': 'sync',
        'title': '同步冲突需要处理',
        'body': '有未决冲突。',
        'severity': 'warning',
        'state': 'unread',
        'attempts': 0,
        'occurrences': 1,
        'createdAt': '2026-01-01T12:05:00Z',
        'updatedAt': '2026-01-01T12:05:00Z',
      });

      final resolution = await PendingTapResolver().resolve(
        client: client,
        notificationUid: 'n-0007',
      );

      expect(resolution.kind, TapDetailKind.found);
      expect(resolution.record!.title, '同步冲突需要处理');
      // The read rode the same base URL the registry configured.
      final list = nasd.lastWhere(
          (r) => r.path.startsWith('/api/v1/notifications'));
      expect(list, isNotNull);
    });

    test('a row beyond the page bound answers notListed, not an endless '
        'walk', () async {
      await client.login(loginName: 'admin', password: 'correct horse');
      for (var i = 0; i < 700; i++) {
        nasd.notificationRows.add({
          'uid': 'n-${i.toString().padLeft(4, '0')}',
          'kind': 'backup',
          'title': '批量 $i',
          'body': '行 $i',
          'severity': 'info',
          'state': 'read',
          'attempts': 0,
          'occurrences': 1,
          'createdAt': '2026-01-01T12:00:00Z',
          'updatedAt': '2026-01-01T12:00:00Z',
        });
      }

      final resolution = await PendingTapResolver().resolve(
        client: client,
        notificationUid: 'n-0666',
      );

      expect(resolution.kind, TapDetailKind.notListed);
      final pages = nasd.log
          .where((r) =>
              r.method == 'GET' && r.path == '/api/v1/notifications')
          .length;
      expect(pages, 5, reason: 'bounded at maxPages');
    });

    test('a row ON page two is found (bounded paging works)', () async {
      await client.login(loginName: 'admin', password: 'correct horse');
      for (var i = 0; i < 150; i++) {
        nasd.notificationRows.add({
          'uid': 'n-bulk-${i.toString().padLeft(4, '0')}',
          'kind': 'backup',
          'title': '批量 $i',
          'body': '行 $i',
          'severity': 'info',
          'state': 'read',
          'attempts': 0,
          'occurrences': 1,
          'createdAt': '2026-01-01T12:00:00Z',
          'updatedAt': '2026-01-01T12:00:00Z',
        });
      }

      final resolution = await PendingTapResolver().resolve(
        client: client,
        notificationUid: 'n-bulk-0120',
      );

      expect(resolution.kind, TapDetailKind.found);
      expect(resolution.record!.uid, 'n-bulk-0120');
    });
  });
}
