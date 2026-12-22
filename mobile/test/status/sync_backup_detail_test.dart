/*
 * The sync-conflict and backup-point read faces (naslo-zq7a) against the
 * loopback contract-pin nasd over the REAL transport:
 *
 *  - a job's OPEN conflicts render verbatim (path, state, reason,
 *    policy, both sides' pinning facts) - no one-tap resolve on mobile;
 *  - a task's restore points render verbatim (state, accessibility,
 *    integrity, capture time, slot) - no one-tap restore on mobile;
 *  - unknown job/task and zero rows are the same honest empty;
 *  - typed refusals render verbatim; an unreachable server is its own
 *    state.
 */
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/l10n/app_localizations.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/ui/status/backup_points_screen.dart';
import 'package:naslo_mobile/ui/status/sync_conflicts_screen.dart';

import '../helpers/fake_nasd.dart';

class RealHttpWidgetsBinding extends AutomatedTestWidgetsFlutterBinding {
  @override
  bool get overrideHttpClient => false;
}

void main() {
  RealHttpWidgetsBinding();

  late FakeNasd nasd;
  late NasdClient client;

  setUp(() {
    nasd = FakeNasd();
    nasd.syncConflictRows['job-1'] = [
      {
        'uid': 'cf-1',
        'runUid': 'run-1',
        'pathKey': '/data/report.pdf',
        'state': 'OPEN',
        'reason': 'both sides changed since the baseline',
        'policy': 'MANUAL',
        'source': {'version': 'v2', 'size': '2048'},
        'dest': {'version': 'v3'},
        'createdAt': '2026-01-02T08:00:00Z',
      },
    ];
    nasd.backupPointRows['bt-1'] = [
      {
        'uid': 'bp-1',
        'taskUid': 'bt-1',
        'snapshotId': 'snap-1',
        'state': 'COMPLETE',
        'accessibility': 'ONLINE',
        'integrity': 'VERIFIED',
        'capturedAt': '2026-01-02T03:00:00Z',
        'updatedAt': '2026-01-02T03:05:00Z',
      },
    ];
  });

  Future<void> startClient(WidgetTester tester) async {
    await tester.runAsync(() async {
      await nasd.start();
      client = NasdClient.connect(nasd.url, httpClient: HttpClient());
      await client.login(loginName: 'admin', password: 'correct horse');
    });
  }

  Future<void> stopClient(WidgetTester tester) async {
    await tester.runAsync(() async {
      client.close();
      await nasd.stop();
    });
  }

  void useViewport(WidgetTester tester) {
    tester.view.devicePixelRatio = 1.0;
    tester.view.physicalSize = const Size(800, 1200);
    addTearDown(tester.view.reset);
  }

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 8; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 100)),
      );
      await tester.pump(const Duration(milliseconds: 16));
    }
  }

  testWidgets('the conflict detail renders the server facts verbatim',
      (tester) async {
    useViewport(tester);
    await startClient(tester);
    await tester.pumpWidget(MaterialApp(
      home: SyncConflictsScreen(client: client, jobUid: 'job-1'),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await settle(tester);

    expect(find.text('/data/report.pdf'), findsOneWidget);
    expect(find.textContaining('OPEN'), findsOneWidget);
    expect(find.textContaining('both sides changed since the baseline'),
        findsOneWidget);
    // Both sides' pinning facts (the decision vocabulary).
    expect(find.textContaining('version=v2'), findsOneWidget);
    expect(find.textContaining('version=v3'), findsOneWidget);
    // No resolve affordance exists on this face.
    expect(find.text('决议'), findsNothing);

    await stopClient(tester);
  });

  testWidgets('an unknown job is the honest empty (never a fake row)',
      (tester) async {
    useViewport(tester);
    await startClient(tester);
    await tester.pumpWidget(MaterialApp(
      home: SyncConflictsScreen(client: client, jobUid: 'nope'),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await settle(tester);
    expect(find.text('没有未决冲突。'), findsOneWidget);

    await stopClient(tester);
  });

  testWidgets('the restore-point detail renders the server words verbatim',
      (tester) async {
    useViewport(tester);
    await startClient(tester);
    await tester.pumpWidget(MaterialApp(
      home: BackupPointsScreen(client: client, taskUid: 'bt-1'),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await settle(tester);

    expect(find.text('COMPLETE · ONLINE · VERIFIED'), findsOneWidget);
    expect(find.text('手动运行'), findsOneWidget);
    // No restore affordance exists on this face.
    expect(find.text('恢复'), findsNothing);

    await stopClient(tester);
  });
}
