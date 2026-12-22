/*
 * Server photo library browse loop (Phase 4, naslo-3wkv) against the
 * loopback contract-pin nasd over the REAL transport:
 *
 *  - the facade calls the contentd /api/photos read faces and only those
 *    (buckets -> bucket -> asset -> thumbnail; the wire log is the
 *    evidence);
 *  - the screen renders the bucket chips, the grid of thumbnail renders,
 *    and the detail screen's verbatim asset facts;
 *  - a typed refusal renders verbatim (never folded into "empty");
 *  - an unreachable server is its own state;
 *  - a bucket-load failure keeps the bucket overview (the facts the
 *    server answered stay answered).
 *
 * Async-hosting notes carry over from test/status/status_home_test.dart
 * (RealHttpWidgetsBinding, runAsync rounds for real sockets).
 */
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/l10n/app_localizations.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/photos/photos_library_store.dart';
import 'package:naslo_mobile/ui/photos/photo_library_screen.dart';

import '../helpers/fake_nasd.dart';

class RealHttpWidgetsBinding extends AutomatedTestWidgetsFlutterBinding {
  @override
  bool get overrideHttpClient => false;
}

void main() {
  RealHttpWidgetsBinding();

  late FakeNasd nasd;
  late NasdClient client;
  final instance = NasInstance(
    id: 'nas-test',
    name: '测试NAS',
    baseUrl: Uri.parse('http://127.0.0.1:1'),
  );

  setUp(() {
    nasd = FakeNasd();
    nasd.photoBucketRows.addAll([
      {
        'timeBucket': '2026-01',
        'count': 2,
        'assets': [
          {'id': 'a-1'},
          {'id': 'a-2'},
        ],
      },
      {
        'timeBucket': '2025-12',
        'count': 1,
        'assets': [
          {'id': 'a-3'},
        ],
      },
    ]);
    nasd.photoAssetViews.addAll({
      'a-1': {
        'id': 'a-1',
        'type': 'IMAGE',
        'originalFileName': 'beach.jpg',
        'fileCreatedAt': '2026-01-02T10:00:00Z',
        'fileModifiedAt': '2026-01-02T10:00:00Z',
        'isFavorite': true,
        'isTrashed': false,
        'isArchived': false,
        'takenAt': '2026-01-02T09:30:00Z',
        'city': '厦门',
        'country': '中国',
      },
    });
    nasd.photoRenderBytes['a-1'] = FakeNasd.tinyPng;
  });

  /// Real-socket setup MUST ride runAsync: the widget-test body runs in
  /// a fake-async zone where bare network futures never complete.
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

  Future<void> flush(WidgetTester tester, {int rounds = 16}) async {
    for (var i = 0; i < rounds; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
  }

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 8; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 100)),
      );
      await flush(tester, rounds: 4);
    }
  }

  /// Bounded wait until [finder] matches exactly [count] (data-dependent
  /// UI lands through runAsync rounds; a fixed settle is racy - the
  /// status_home_test precedent).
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

  testWidgets('browse loop: buckets, thumbnails from the render face, '
      'detail facts verbatim - and only /api/photos wire traffic', (
    tester,
  ) async {
    useViewport(tester);
    await startClient(tester);
    await tester.pumpWidget(MaterialApp(
      home: PhotoLibraryScreen(client: client, instance: instance),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await settle(tester);

    // The bucket chips are the server's rows (key + count).
    expect(find.text('2026-01 (2)'), findsOneWidget);
    expect(find.text('2025-12 (1)'), findsOneWidget);
    // The first bucket auto-selected: both assets' cells fetched their
    // thumbnails from the render face (the wire is the evidence).
    final thumbs = nasd.log
        .where((r) =>
            r.method == 'GET' &&
            r.path.startsWith('/api/photos/assets/') &&
            r.path.endsWith('/thumbnail'))
        .length;
    expect(thumbs, greaterThanOrEqualTo(2));

    // Open the fullscreen viewer through the RENDERED cell (the image
    // proves the decode path); the asset's facts render verbatim in the
    // info bar (name · date · place) and the detail face answered.
    await tester.tap(find.ancestor(
      of: find.byType(Image).first,
      matching: find.byType(InkWell),
    ));
    await expectEventually(tester, find.textContaining('beach.jpg'), 1);
    expect(find.textContaining('厦门'), findsOneWidget);
    // The pager knows the opened list's size (server order).
    expect(find.text('1 / 2'), findsOneWidget);
    expect(
      nasd.lastWhere((r) => r.path == '/api/photos/assets/a-1')!.method,
      'GET',
    );

    // Back out; switch buckets: the chip's bucket rides the wire. Back
    // waits for the LANDING fact (the library grid), then for every cell
    // render to settle - pumpAndSettle alone would spin forever on the
    // cells' in-flight placeholders (a mid-animation tap is absorbed by
    // the Navigator and silently misses).
    await tester.tap(find.byType(BackButton).first);
    await expectEventually(tester, find.text('2026-01 (2)'), 1);
    await expectEventually(
        tester, find.byType(CircularProgressIndicator), 0);
    await tester.tap(find.text('2025-12 (1)'));
    await settle(tester);
    expect(
      nasd.lastWhere(
        (r) => r.path == '/api/photos/timeline/bucket',
      )!.header('cookie'),
      isNotNull,
    );

    // No management-plane or foreign traffic happened on this screen. The
    // module capability list is a content-plane read (naslo-l52m ②): it
    // decides whether the entry shows the not-installed guidance instead
    // of issuing a doomed face request - and nothing else rides along.
    expect(
      nasd.log.where((r) => !r.path.startsWith('/api/photos') &&
          !r.path.startsWith('/api/v1/login') &&
          r.path != '/api/v1/capabilities'),
      isEmpty,
    );

    await stopClient(tester);
  });

  testWidgets('a typed library refusal renders verbatim, never as empty',
      (tester) async {
    useViewport(tester);
    nasd.nextPhotosRefusal = {
      'status': 503,
      'code': 'NOT_IMPLEMENTED',
      'message': 'photos: upstream library absent',
    };
    await startClient(tester);
    await tester.pumpWidget(MaterialApp(
      home: PhotoLibraryScreen(client: client, instance: instance),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await expectEventually(
        tester, find.textContaining('NOT_IMPLEMENTED'), 1);
    expect(find.textContaining('photos: upstream library absent'),
        findsOneWidget);
    expect(find.text('暂无内容'), findsNothing);
    await stopClient(tester);
  });

  testWidgets('an unreachable server is its own typed state',
      (tester) async {
    useViewport(tester);
    await startClient(tester);
    final url = nasd.url;
    await tester.runAsync(nasd.stop);
    await tester.pumpWidget(MaterialApp(
      home: PhotoLibraryScreen(
        client: NasdClient.connect(url, httpClient: HttpClient()),
        instance: instance,
      ),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await expectEventually(tester, find.text('无法连接服务器'), 1);
  });

  testWidgets('a bucket-load failure keeps the answered bucket overview',
      (tester) async {
    useViewport(tester);
    await startClient(tester);
    await tester.pumpWidget(MaterialApp(
      home: PhotoLibraryScreen(client: client, instance: instance),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await expectEventually(tester, find.text('2026-01 (2)'), 1);
    await expectEventually(
        tester, find.byType(CircularProgressIndicator), 0);

    // The next bucket read fails typed: the grid area shows the refusal,
    // the chip row survives (no wipe of the answered facts).
    nasd.nextPhotosRefusal = {
      'status': 410,
      'code': 'RESCAN_REQUIRED',
      'message': 'photos: bucket view is stale',
    };
    await tester.tap(find.text('2025-12 (1)'));
    await expectEventually(
        tester, find.textContaining('RESCAN_REQUIRED'), 1);
    expect(find.text('2026-01 (2)'), findsOneWidget);
    await stopClient(tester);
  });

  test('store: empty library is the honest empty phase', () async {
    // A NON-widget test: real event loop, bare network awaits are fine.
    nasd.photoBucketRows.clear();
    await nasd.start();
    final bare = NasdClient.connect(nasd.url, httpClient: HttpClient());
    await bare.login(loginName: 'admin', password: 'correct horse');
    final store = PhotosLibraryStore(client: bare);
    await store.refresh();
    expect(store.phase, PhotosLibraryPhase.empty);
    store.dispose();
    bare.close();
    await nasd.stop();
  });
}
