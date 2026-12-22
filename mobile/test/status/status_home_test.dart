/*
 * Status home widget tests (naslo-0t4.5.7) against the loopback FakeNasd
 * T6 planes (same hosting ceremony as widget_test.dart: real transports
 * under runAsync, seams doubled):
 *
 *  - the status card renders GET /status verbatim (CPU/mem/temp/notes,
 *    collectedAt);
 *  - the SSE chip reflects the foreground stream's phase; after the fake
 *    cuts the stream it shows the DISCONNECTED state and the manual
 *    refresh button still re-reads the planes (acceptance: SSE 断开后可
 *    刷新);
 *  - the notification badge shows the SERVER unread count; SSE frames are
 *    only refresh hints - the stores' data changes only when the server
 *    list changes;
 *  - the Task Center renders rows verbatim and the cancel receipt
 *    (running receipt stays running on screen);
 *  - read-only Backup/Sync screens render rows and carry the read-only
 *    note (no write verbs on the wire).
 */
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/naslo_app.dart';
import 'package:naslo_mobile/src/bio/local_unlock.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/nas/nas_session.dart';
import 'package:naslo_mobile/src/secure/nas_credential_vault.dart';
import 'package:naslo_mobile/src/secure/secure_store.dart';

import '../helpers/fake_nasd.dart';
import '../helpers/fake_unlock.dart';
import '../helpers/memory_registry_store.dart';

class RealHttpWidgetsBinding extends AutomatedTestWidgetsFlutterBinding {
  @override
  bool get overrideHttpClient => false;
}

void main() {
  RealHttpWidgetsBinding();

  late FakeNasd nasd;
  late NasloAppDependencies deps;
  final List<NasSessionFactory> factories = [];

  setUp(() {
    nasd = FakeNasd();
    deps = NasloAppDependencies(
      registry: NasRegistry(store: MemoryRegistryStore()),
      vault: NasCredentialVault(InMemorySecureStore()),
      sessions: () {
        final factory = NasSessionFactory(httpClientFactory: HttpClient.new);
        factories.add(factory);
        return factory;
      }(),
      unlockGate: UnlockGate(
        unlock: FakeUnlock(),
        secure: InMemorySecureStore(),
      ),
    );
  });

  /// Tall phone-like viewport: the status home lists the overview card,
  /// four entries and the action buttons - more than the default 600
  /// logical px (widget_test.dart precedent).
  void useTallViewport(WidgetTester tester) {
    tester.view.devicePixelRatio = 1.0;
    tester.view.physicalSize = const Size(800, 1200);
    addTearDown(tester.view.reset);
  }

  Future<void> flush(WidgetTester tester, {int rounds = 16}) async {
    for (var i = 0; i < rounds; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
  }

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 4; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 120)),
      );
      await flush(tester, rounds: 4);
    }
  }

  /// Bounded wait until [finder] matches exactly [count] widgets under
  /// real wall-clock + frame pumps; fails with the last state otherwise.
  /// (Data-dependent UI lands through runAsync + reload passes; a fixed
  /// settle is racy under full-file runs.)
  Future<void> expectEventually(
    WidgetTester tester,
    Finder finder,
    int count,
  ) async {
    for (var i = 0; i < 12; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 100)),
      );
      await flush(tester, rounds: 4);
      if (finder.evaluate().length == count) return;
    }
    fail('expected $count of $finder, saw ${finder.evaluate().length}');
  }

  void closeTransports() {
    for (final factory in factories) {
      for (final instance in deps.registry.instances) {
        factory.close(instance.id);
      }
    }
  }

  Future<void> shutdown(WidgetTester tester) async {
    // The production foreground discipline ends the stream: pausing the
    // app stops the SSE loop (and its backoff timer) via the same
    // lifecycle observer the screen registers - no pending timers survive
    // the body.
    tester.binding.handleAppLifecycleStateChanged(AppLifecycleState.paused);
    await flush(tester, rounds: 4);
    closeTransports();
    await tester.runAsync(() => nasd.sseCloseAll());
    await tester.runAsync(() => nasd.stop());
  }

  /// Seeds + registers the NAS, opens it, lands on the status home.
  Future<void> bootToHome(WidgetTester tester) async {
    useTallViewport(tester);
    await tester.runAsync(() => nasd.start());
    await tester.pumpWidget(
        NasloApp(dependencies: deps, locale: const Locale('zh')));
    await flush(tester);

    // Manual add (the sheet is the A1 path).
    await tester.tap(find.byIcon(Icons.add));
    await tester.pump(const Duration(milliseconds: 350));
    await flush(tester);
    final urlField =
        find.widgetWithText(TextField, '地址(如 http://192.168.1.10:8090)');
    await tester.enterText(urlField, nasd.url.toString());
    await flush(tester);
    await tester.enterText(find.widgetWithText(TextField, '名称'), '测试NAS');
    await flush(tester);
    await tester.tap(find.text('确认'));
    await tester.pump(const Duration(milliseconds: 350));
    await flush(tester);

    // Open -> login.
    await tester.tap(find.widgetWithText(ListTile, '测试NAS'));
    await settle(tester);
    await tester.enterText(
        find.widgetWithText(TextField, '登录名'), 'admin');
    await tester.enterText(
        find.widgetWithText(TextField, '密码'), 'correct horse');
    await flush(tester);
    await tester.tap(find.text('登录'));
    await settle(tester);
    await settle(tester);
  }

  testWidgets('status card renders the server snapshot verbatim; the SSE '
      'chip goes disconnected after a stream cut and manual refresh still '
      'works', (tester) async {
    nasd.statusView = {
      'collectedAt': '2026-01-01T12:00:00Z',
      'cpuPercent': 7.5,
      'mem': {
        'totalBytes': 8589934592,
        'availableBytes': 4294967296,
        'usedBytes': 4294967296,
      },
      'temps': [
        {'name': 'cpu', 'type': 'k10temp', 'celsius': 41.5}
      ],
      'notes': ['提示:SMART 预警'],
      'disks': [],
    };
    await bootToHome(tester);
    // 导航改造(naslo-wq1x):状态面入口全部收进「我的」tab。
    await tester.tap(find.text('我的'));
    await settle(tester);

    // The status card shows the server facts.
    expect(find.text('状态'), findsOneWidget);
    expect(find.text('7.5%'), findsOneWidget);
    expect(find.text('4.0 / 8.0 GB'), findsOneWidget);
    expect(find.text('cpu (k10temp)'), findsOneWidget);
    expect(find.text('提示:SMART 预警'), findsOneWidget);
    // The SSE chip: connected (hello arrived through the real transport).
    expect(find.text('实时连接'), findsOneWidget);

    // The stream is cut (hub restart): the chip must say disconnected.
    // eventsStale makes every reconnect answer typed 410 (the documented
    // cursor-too-old path), so the server being up does NOT restore the
    // stream - the honest disconnected state persists.
    await tester.runAsync(() => nasd.sseCloseAll());
    nasd.eventsStale = true;
    await settle(tester);
    expect(find.text('实时连接已断开(可手动刷新)'), findsOneWidget);

    // Manual refresh STILL re-reads the planes (the acceptance move):
    // the read plane is up even though the stream is not.
    final statusReadsBefore = nasd.log
        .where((r) => r.method == 'GET' && r.path == '/api/v1/status')
        .length;
    await tester.tap(find.byIcon(Icons.refresh));
    await settle(tester);
    final statusReadsAfter = nasd.log
        .where((r) => r.method == 'GET' && r.path == '/api/v1/status')
        .length;
    expect(statusReadsAfter, greaterThan(statusReadsBefore));

    await shutdown(tester);
  });

  testWidgets('notification badge is the server unread count; SSE frames '
      'only trigger refreshes, they never fabricate rows', (tester) async {
    nasd.notificationRows.addAll([
      {
        'uid': 'n-1',
        'kind': 'protection.backup.run',
        'title': '备份完成',
        'body': '任务 nightly 已完成',
        'severity': 'info',
        'state': 'sent',
        'attempts': 1,
        'occurrences': 3,
        'createdAt': '2026-01-01T12:00:00Z',
        'updatedAt': '2026-01-01T12:00:00Z',
      },
    ]);
    await bootToHome(tester);
    // 导航改造(naslo-wq1x):状态面入口全部收进「我的」tab。
    await tester.tap(find.text('我的'));
    await settle(tester);
    expect(find.byType(Badge), findsOneWidget);

    // Open the notifications screen: the row is the server's row.
    await tester.tap(find.text('通知'));
    await expectEventually(tester, find.text('备份完成'), 1);
    // occurrences is part of the joined meta line - textContaining.
    expect(find.textContaining('合并 3 次'), findsOneWidget);
    expect(find.text('1 条未读'), findsOneWidget);

    // An SSE frame with NO server change refreshes but fabricates nothing:
    // still exactly one row, still the server's row.
    nasd.ssePush('101', 'files.changed', '{"rootId":"data","path":"docs"}');
    await settle(tester);
    expect(find.text('备份完成'), findsOneWidget);
    expect(find.text('1 条未读'), findsOneWidget);

    // Mark read: the re-read reflects the server state.
    await tester.tap(find.text('标为已读'));
    await expectEventually(tester, find.text('1 条未读'), 0);

    // Back on home, the badge has converged too - WITHOUT any SSE hint
    // or manual refresh in between: the list's own mark-read re-read is
    // the badge's source of truth (2026-10-25 device-debug observation:
    // a stale badge survived the mark-read until a manual refresh).
    await tester.tap(find.byType(BackButton));
    await settle(tester);
    expect(find.byType(Badge), findsNothing);

    await shutdown(tester);
  });

  testWidgets('task center renders rows verbatim; a running cancel receipt '
      'stays running on screen', (tester) async {
    nasd.operationRows.add({
      'uid': 'op-1',
      'kind': 'files.copy',
      'target': 'docs/a.txt',
      'state': 'running',
      'danger': 'NORMAL',
      'confirm': 'NOT_REQUIRED',
      'progressDone': 3,
      'progressTotal': 10,
      'createdAt': '2026-01-01T12:00:00Z',
      'updatedAt': '2026-01-01T12:00:00Z',
    });
    nasd.cancelReceiptStaysRunning = true;
    await bootToHome(tester);
    // 导航改造(naslo-wq1x):状态面入口全部收进「我的」tab。
    await tester.tap(find.text('我的'));
    await settle(tester);

    await tester.tap(find.text('任务中心'));
    await settle(tester);
    expect(find.text('files.copy · docs/a.txt'), findsOneWidget);
    expect(find.text('running'), findsWidgets); // the wire word, verbatim
    expect(find.text('进度 3/10'), findsOneWidget);

    // Cancel: the receipt answers still-running -> shown as delivered,
    // the row stays running (never upgraded to cancelled).
    await tester.tap(find.text('取消任务'));
    await settle(tester);
    await tester.tap(find.text('确认'));
    await settle(tester);
    expect(find.text('取消请求已送达;服务端回执状态:running,终态以服务端为准。'),
        findsOneWidget);
    expect(find.text('进度 3/10'), findsOneWidget);

    await shutdown(tester);
  });

  testWidgets('backup screen is a read-only listing', (tester) async {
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
    await bootToHome(tester);
    // 导航改造(naslo-wq1x):状态面入口全部收进「我的」tab。
    await tester.tap(find.text('我的'));
    await settle(tester);

    await tester.tap(find.text('备份'));
    await expectEventually(tester, find.text('nightly'), 1);
    expect(find.text('计划: {"dailyAtUtc":"02:30"}'), findsOneWidget);
    expect(find.text('保留: {"keepLast":7}'), findsOneWidget);
    expect(
        find.text('备份状态为只读展示;备份的创建与修改在 Web 端完成。长按任务可手动运行(admin;服务端角色门)。'),
        findsOneWidget);
    // No write verbs on the wire (only the setUp login ever POSTs).
    expect(
      nasd.log.where((r) =>
          (r.method == 'POST' || r.method == 'DELETE') &&
          r.path != '/api/v1/login'),
      isEmpty,
    );

    await shutdown(tester);
  });

  testWidgets('sync screen lists the T2 read plane', (tester) async {
    nasd.syncJobRows.add({
      'uid': 'job-1',
      'source': {'storageUid': 'se-a'},
      'destination': {'storageUid': 'se-b'},
      'direction': 'MIRROR',
      'conflictPolicy': 'MANUAL',
      'deletePolicy': 'PROPAGATE',
      'filterRevision': 1,
      'openConflicts': 2,
      'paused': false,
      'createdAt': '2026-01-01T12:00:00Z',
      'updatedAt': '2026-01-01T12:00:00Z',
    });
    await bootToHome(tester);
    // 导航改造(naslo-wq1x):状态面入口全部收进「我的」tab。
    await tester.tap(find.text('我的'));
    await settle(tester);

    await tester.tap(find.text('同步'));
    await expectEventually(tester, find.text('se-a → se-b'), 1);
    expect(find.text('未决冲突 2'), findsOneWidget);
    expect(
      nasd.log.where((r) =>
          (r.method == 'POST' || r.method == 'DELETE') &&
          r.path != '/api/v1/login'),
      isEmpty,
    );

    await shutdown(tester);
  });

// ---------------------------------------------------------------------------
// naslo-y6b1 task control verbs (same Core API; server role gate — the
// verbs ride the real wire and the fake records the calls).
// ---------------------------------------------------------------------------
group('task control verbs (naslo-y6b1)', () {
  testWidgets('sync: Run Now and Pause/Resume hit the real routes and the row re-reads paused',
      (tester) async {
    nasd.syncJobRows.add({
      'uid': 'job-ctl',
      'source': {'storageUid': 'se-a'},
      'destination': {'storageUid': 'se-b'},
      'direction': 'MIRROR',
      'conflictPolicy': 'MANUAL',
      'deletePolicy': 'PROPAGATE',
      'filterRevision': 1,
      'openConflicts': 0,
      'paused': false,
      'createdAt': '2026-01-01T12:00:00Z',
      'updatedAt': '2026-01-01T12:00:00Z',
    });
    await bootToHome(tester);
    // 导航改造(naslo-wq1x):状态面入口全部收进「我的」tab。
    await tester.tap(find.text('我的'));
    await settle(tester);
    await tester.tap(find.text('同步'));
    await expectEventually(tester, find.text('se-a → se-b'), 1);

    // Run Now: 202 accepted (never reported as completion).
    await tester.longPress(find.text('se-a → se-b'));
    await settle(tester);
    await tester.tap(find.text('立即运行'));
    await settle(tester);
    expect(nasd.syncRunCalls, ['job-ctl']);
    expect(find.textContaining('运行已接纳'), findsOneWidget);

    // Pause: the row re-reads with the paused fact.
    await tester.longPress(find.text('se-a → se-b'));
    await settle(tester);
    await tester.tap(find.text('暂停调度'));
    await settle(tester);
    expect(nasd.syncPauseCalls, ['job-ctl:pause']);
    expect(find.text('调度已暂停'), findsOneWidget);

    // Resume: the gate reopens.
    await tester.longPress(find.text('se-a → se-b'));
    await settle(tester);
    await tester.tap(find.text('恢复调度'));
    await settle(tester);
    expect(nasd.syncPauseCalls, ['job-ctl:pause', 'job-ctl:resume']);
    expect(find.text('调度已暂停'), findsNothing);

    await shutdown(tester);
  });

  testWidgets('sync: a typed refusal renders verbatim, never retried', (tester) async {
    nasd.nextWriteRefusal = {
      'status': 403,
      'code': 'PERMISSION_DENIED',
      'message': 'sync: sync task management requires the admin role',
    };
    nasd.syncJobRows.add({
      'uid': 'job-deny',
      'source': {'storageUid': 'se-a'},
      'destination': {'storageUid': 'se-b'},
      'direction': 'MIRROR',
      'conflictPolicy': 'MANUAL',
      'deletePolicy': 'PROPAGATE',
      'filterRevision': 1,
      'openConflicts': 0,
      'paused': false,
      'createdAt': '2026-01-01T12:00:00Z',
      'updatedAt': '2026-01-01T12:00:00Z',
    });
    await bootToHome(tester);
    // 导航改造(naslo-wq1x):状态面入口全部收进「我的」tab。
    await tester.tap(find.text('我的'));
    await settle(tester);
    await tester.tap(find.text('同步'));
    await expectEventually(tester, find.text('se-a → se-b'), 1);
    await tester.longPress(find.text('se-a → se-b'));
    await settle(tester);
    await tester.tap(find.text('立即运行'));
    await settle(tester);
    expect(nasd.syncRunCalls, isEmpty);
    expect(find.textContaining('sync: sync task management requires the admin role'),
        findsOneWidget);
    await shutdown(tester);
  });

  testWidgets('backup: Run Now answers 202 with the accepted operation row',
      (tester) async {
    nasd.backupTaskRows.add({
      'uid': 'bt-ctl',
      'name': 'nightly',
      'source': '/data',
      'target': '/backup',
      'schedule': '{"dailyAtUtc":"02:30"}',
      'retention': '{"keepLast":7}',
      'enabled': true,
      'createdAt': '2026-01-01T12:00:00Z',
      'updatedAt': '2026-01-01T12:00:00Z',
    });
    await bootToHome(tester);
    // 导航改造(naslo-wq1x):状态面入口全部收进「我的」tab。
    await tester.tap(find.text('我的'));
    await settle(tester);
    await tester.tap(find.text('备份'));
    await expectEventually(tester, find.text('nightly'), 1);
    await tester.longPress(find.text('nightly'));
    await settle(tester);
    expect(nasd.backupRunCalls, ['bt-ctl']);
    expect(find.textContaining('运行已接纳'), findsOneWidget);
    await shutdown(tester);
  });
});
}
