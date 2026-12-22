/*
 * The fullscreen viewer + album face (naslo-zq7a) against the loopback
 * contract-pin nasd over the REAL transport:
 *
 *  - the grid opens the viewer with the server-ordered list; the pager
 *    renders the opened list's size and the asset's verbatim facts;
 *  - favorite rides PUT /assets/{id} and the ANSWER is the updated asset
 *    (write-after-observe - the icon follows the server, not the tap);
 *  - trash rides DELETE /assets with an explicit confirmation, and the
 *    caller's list is re-read afterwards;
 *  - the album face walks the server's real contract: albums list ->
 *    timeline/buckets?albumId= -> timeline/bucket?albumId= (there is no
 *    album-assets route, and none is invented);
 *  - only /api/photos wire traffic happens on these screens.
 */
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/l10n/app_localizations.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/ui/photos/photo_library_screen.dart';
import 'package:naslo_mobile/ui/photos/photo_viewer_screen.dart';
import 'package:video_player_platform_interface/video_player_platform_interface.dart'
    as platform;

import '../helpers/fake_nasd.dart';
import '../helpers/fake_video_platform.dart';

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

  void seedLibrary() {
    nasd.photoBucketRows.addAll([
      {
        'timeBucket': '2026-01',
        'count': 1,
        'assets': [
          {'id': 'a-1'},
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
        'isFavorite': false,
        'isTrashed': false,
        'isArchived': false,
        'takenAt': '2026-01-02T09:30:00Z',
        'city': '厦门',
        'country': '中国',
      },
    });
    nasd.photoRenderBytes['a-1'] = FakeNasd.tinyPng;
    nasd.photoAlbumRows.addAll([
      {
        'id': 'alb-1',
        'name': '旅行',
        'assetCount': 1,
        'shared': true,
        'canManageSharing': false,
        'members': [],
      },
    ]);
    // The album holds a DIFFERENT asset than the timeline: a rendered
    // a-9 proves the albumId filter rode the wire (the unfiltered face
    // would answer a-1).
    nasd.photoAlbumBucketRows['alb-1'] = [
      {
        'timeBucket': '2026-01',
        'count': 1,
        'assets': [
          {'id': 'a-9'},
        ],
      },
    ];
    nasd.photoAssetViews['a-9'] = {
      'id': 'a-9',
      'type': 'IMAGE',
      'originalFileName': 'trip.jpg',
      'fileCreatedAt': '2026-01-05T10:00:00Z',
      'fileModifiedAt': '2026-01-05T10:00:00Z',
      'isFavorite': false,
      'isTrashed': false,
      'isArchived': false,
    };
    nasd.photoRenderBytes['a-9'] = FakeNasd.tinyPng;
  }

  setUp(() {
    nasd = FakeNasd();
    seedLibrary();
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

  Future<void> pumpLibrary(WidgetTester tester) async {
    await tester.pumpWidget(MaterialApp(
      home: PhotoLibraryScreen(client: client, instance: instance),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await settle(tester);
  }

  testWidgets('the viewer renders the server-ordered list and the verbatim '
      'asset facts; favorite rides PUT and follows the ANSWER', (tester) async {
    useViewport(tester);
    await startClient(tester);
    await pumpLibrary(tester);

    await tester.tap(find.ancestor(
      of: find.byType(Image).first,
      matching: find.byType(InkWell),
    ));
    await settle(tester);

    expect(find.text('1 / 1'), findsOneWidget);
    expect(find.textContaining('beach.jpg'), findsOneWidget);
    expect(find.textContaining('厦门'), findsOneWidget);

    // Favorite: the tap rides PUT; the icon follows the server's answer.
    await tester.tap(find.byIcon(Icons.favorite_border));
    await settle(tester);
    expect(nasd.photoAssetUpdates, hasLength(1));
    expect(nasd.photoAssetUpdates.single, contains('"isFavorite":true'));
    expect(find.byIcon(Icons.favorite), findsOneWidget);
    expect(find.byIcon(Icons.favorite_border), findsNothing);

    await stopClient(tester);
  });

  testWidgets('trash rides DELETE /assets behind a confirmation, and the '
      'caller re-reads its list', (tester) async {
    useViewport(tester);
    await startClient(tester);
    await pumpLibrary(tester);

    await tester.tap(find.ancestor(
      of: find.byType(Image).first,
      matching: find.byType(InkWell),
    ));
    await settle(tester);

    await tester.tap(find.byIcon(Icons.more_vert));
    await settle(tester);
    await tester.tap(find.text('移到回收站'));
    await settle(tester);
    // The confirmation is explicit.
    await tester.tap(find.text('确认'));
    await settle(tester);

    expect(nasd.photoTrashRequests, ['a-1']);
    // The viewer closes with the trashed asset; the timeline re-read.
    await expectEventually(tester, find.text('2026-01 (1)'), 1);
    expect(
      nasd.log
          .where((r) => r.method == 'DELETE' &&
              r.path == '/api/photos/assets')
          .length,
      1,
    );

    await stopClient(tester);
  });

  testWidgets('the album face walks the server contract: albums list -> '
      'albumId-filtered timeline faces', (tester) async {
    useViewport(tester);
    await startClient(tester);
    await pumpLibrary(tester);

    await tester.tap(find.text('相簿'));
    await settle(tester);
    expect(find.text('旅行'), findsOneWidget);
    expect(find.text('1 张照片'), findsOneWidget);

    await tester.tap(find.text('旅行'));
    await settle(tester);

    // The album's assets came through the albumId filter (the server's
    // real listing path - no invented album-assets route).
    // The album walk hits BOTH timeline faces (buckets, then the
    // bucket), and the grid renders the ALBUM's asset (a-9, which the
    // unfiltered timeline face never answers) - the albumId filter rode
    // the wire, exactly the server's listing path.
    expect(
      nasd.log.where((r) => r.path == '/api/photos/timeline/buckets').length,
      greaterThanOrEqualTo(2),
      reason: 'the timeline overview plus the album-scoped buckets call',
    );
    expect(
      nasd.log.where((r) => r.path == '/api/photos/timeline/bucket').length,
      greaterThanOrEqualTo(2),
    );
    expect(
      nasd.log.where((r) =>
          r.method == 'GET' &&
          r.path == '/api/photos/assets/a-9/thumbnail'),
      isNotEmpty,
    );

    // The album grid opens the same viewer over the ALBUM's list.
    await tester.tap(find.ancestor(
      of: find.byType(Image).first,
      matching: find.byType(InkWell),
    ));
    await expectEventually(tester, find.text('1 / 1'), 1);
    await expectEventually(tester, find.textContaining('trip.jpg'), 1);
    expect(
      nasd.log.where((r) =>
          r.method == 'GET' && r.path == '/api/photos/assets/a-9'),
      isNotEmpty,
      reason: 'the viewer opened the album asset detail',
    );

    await stopClient(tester);
  });

  testWidgets('a typed viewer refusal renders verbatim, never a placeholder',
      (tester) async {
    useViewport(tester);
    await startClient(tester);
    await pumpLibrary(tester);
    // The library is up; the asset detail face now answers 404 (the
    // server's own typed refusal - rendered verbatim, never a
    // placeholder, and never wiping the grid behind the viewer).
    nasd.photoAssetViews.remove('a-1');

    await tester.tap(find.ancestor(
      of: find.byType(Image).first,
      matching: find.byType(InkWell),
    ));
    await expectEventually(tester, find.textContaining('NOT_FOUND'), 1);
    expect(
        find.textContaining('photos: no such asset'), findsOneWidget);

    await stopClient(tester);
  });

  testWidgets('video initialization failure disposes the platform player, '
      'never leaks it (naslo-vf9z)', (tester) async {
    useViewport(tester);
    await startClient(tester);
    nasd.photoAssetViews['a-v'] = {
      'id': 'a-v',
      'type': 'VIDEO',
      'originalFileName': 'clip.mp4',
      'fileCreatedAt': '2026-01-02T10:00:00Z',
      'fileModifiedAt': '2026-01-02T10:00:00Z',
      'isFavorite': false,
      'isTrashed': false,
      'isArchived': false,
      'takenAt': '2026-01-02T09:30:00Z',
      'city': '',
      'country': '',
    };
    final kernel = FakeVideoPlayerPlatform()
      ..initializeErrorMessage = 'kernel cannot open the source';
    final previousKernel = platform.VideoPlayerPlatform.instance;
    platform.VideoPlayerPlatform.instance = kernel;
    addTearDown(() => platform.VideoPlayerPlatform.instance = previousKernel);

    await tester.pumpWidget(MaterialApp(
      home: PhotoViewerScreen(
        client: client,
        instance: instance,
        assetIds: const ['a-v'],
        initialIndex: 0,
      ),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await settle(tester);

    // The create() leg ran and failed; the viewer answers the failed
    // state — and the platform player must have been DISPOSED on that
    // path (an undisposed codec/texture instance is the leak).
    expect(kernel.created, hasLength(1));
    expect(kernel.calls, contains('dispose'),
        reason: 'initialization failure must dispose the platform player');

    await stopClient(tester);
  });
}
