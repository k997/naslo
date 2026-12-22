/*
 * Media library browse loop + playback entry (Phase 4, naslo-3wkv)
 * against the loopback contract-pin nasd over the REAL transport:
 *
 *  - the home aggregation renders resume/latest/libraries (the server's
 *    sections, verbatim);
 *  - library -> items (parentId=libraryUid, recursive on the wire);
 *    folder -> children (parentId=itemId); Series -> seasons -> episodes;
 *  - the play entry POSTs prepare and hands the plan to the binding:
 *    the unbound build renders the typed note and reports NOTHING;
 *    a bound fake player reports start/stop through the session (the
 *    reports are rendering facts, recorded on the wire);
 *  - a typed refusal renders verbatim.
 *
 * Async-hosting notes carry over from test/status/status_home_test.dart.
 */
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/l10n/app_localizations.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/media/player_binding.dart';
import 'package:naslo_mobile/ui/media/media_screen.dart';

import '../helpers/fake_nasd.dart';

class RealHttpWidgetsBinding extends AutomatedTestWidgetsFlutterBinding {
  @override
  bool get overrideHttpClient => false;
}

/// A bound stand-in kernel: it "renders" by reporting start + stop
/// through the session - the exact contract a real player would drive.
class FakeMediaPlayer implements MediaPlayerBinding {
  final List<String> steps = <String>[];

  @override
  Future<void> play(MediaPlaybackSession session) async {
    steps.add('play:${session.plan.playSessionId}');
    await session.reportStart();
    steps.add('start');
    await session.reportStop(positionTicks: 4242);
    steps.add('stop');
  }
}

void main() {
  RealHttpWidgetsBinding();

  late FakeNasd nasd;
  late NasdClient client;

  setUp(() {
    nasd = FakeNasd();
    nasd.mediaHomeView = {
      'libraries': [
        {
          'id': 'lib-movies',
          'name': '电影',
          'type': 'Folder',
          'isFolder': true,
          'played': false,
          'isFavorite': false,
        },
      ],
      'resume': [
        {
          'id': 'm-1',
          'name': '大电影',
          'type': 'Movie',
          'mediaType': 'Video',
          'isFolder': false,
          'played': false,
          'isFavorite': false,
          'playbackPositionTicks': 600000000,
          'posterUrl': '/api/media/resources/poster-m-1?tag=abc',
        },
      ],
      'latest': [
        {
          'id': 's-1',
          'name': '剧集A',
          'type': 'Series',
          'isFolder': true,
          'played': false,
          'isFavorite': false,
          'childCount': 2,
        },
      ],
    };
    nasd.mediaLibraryRows.add({
      'libraryUid': 'lib-movies',
      'name': '电影',
      'collectionType': 'movies',
      'mountPath': '/data/movies',
      'sharedFolders': [],
      'allowedPrincipals': [],
      'refreshStatus': 'idle',
    });
    nasd.mediaItemRows.addAll([
      {'id': 'lib-movies', 'name': '电影', 'type': 'movies'},
      {
        'id': 'f-1',
        'name': '目录甲',
        'type': 'Folder',
        'isFolder': true,
        'parentId': 'lib-movies',
        'played': false,
        'isFavorite': false,
      },
      {
        'id': 'm-2',
        'name': '库内电影',
        'type': 'Movie',
        'mediaType': 'Video',
        'isFolder': false,
        'parentId': 'lib-movies',
        'played': false,
        'isFavorite': false,
      },
      {
        'id': 'f-2',
        'name': '库内电影二',
        'type': 'Movie',
        'mediaType': 'Video',
        'isFolder': false,
        'parentId': 'f-1',
        'played': false,
        'isFavorite': false,
      },
      {
        'id': 's-1',
        'name': '剧集A',
        'type': 'Series',
        'isFolder': true,
        'played': false,
        'isFavorite': false,
      },
      {
        'id': 'm-1',
        'name': '大电影',
        'type': 'Movie',
        'mediaType': 'Video',
        'isFolder': false,
        'played': false,
        'isFavorite': false,
        'playbackPositionTicks': 600000000,
        'runtimeTicks': 7200000000,
        'posterUrl': '/api/media/resources/poster-m-1?tag=abc',
      },
      {
        'id': 'se-1',
        'name': '第一季',
        'type': 'Season',
        'isFolder': true,
        'parentId': 's-1',
        'seriesId': 's-1',
        'seriesName': '剧集A',
        'played': false,
        'isFavorite': false,
      },
      {
        'id': 'ep-1',
        'name': '第一集',
        'type': 'Episode',
        'mediaType': 'Video',
        'isFolder': false,
        'parentId': 'se-1',
        'seriesId': 's-1',
        'seriesName': '剧集A',
        'played': false,
        'isFavorite': false,
      },
    ]);
    nasd.mediaImageBytesByUrl['/api/media/resources/poster-m-1?tag=abc'] =
        FakeNasd.tinyPng;
  });

  /// Real-socket setup MUST ride runAsync (fake-async test body).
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

  /// Bounded wait until [finder] matches exactly [count] (a fixed settle
  /// is racy under full-file runs - the status_home_test precedent).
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

  Future<void> pumpMedia(WidgetTester tester,
      {MediaPlayerBinding binding = const UnboundMediaPlayer()}) async {
    await tester.pumpWidget(MaterialApp(
      home: MediaScreen(client: client, playerBinding: binding),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await settle(tester);
  }

  testWidgets('home renders the server sections; resume item opens detail; '
      'unbound play prepares, renders the typed note, reports NOTHING', (
    tester,
  ) async {
    useViewport(tester);
    await startClient(tester);
    await pumpMedia(tester);

    await expectEventually(tester, find.text('继续观看'), 1);
    expect(find.text('最新添加'), findsOneWidget);
    expect(find.text('媒体库'), findsOneWidget);
    expect(find.text('电影'), findsWidgets);

    // Resume item -> detail (the item's facts are the loader's answer).
    await tester.tap(find.text('大电影'));
    await expectEventually(tester, find.text('Movie'), 1);
    expect(find.text('大电影'), findsWidgets);

    // The play entry: prepare rides the wire; the unbound build renders
    // the typed note with the plan facts - and reports nothing.
    await tester.tap(find.text('播放'));
    await expectEventually(tester, find.textContaining('未接入播放内核'), 1);
    expect(find.text('ps-fake-1'), findsOneWidget);
    expect(find.text('DirectPlay'), findsOneWidget);
    final prepare = nasd.lastWhere(
      (r) => r.path == '/api/media/playback/m-1/prepare',
    );
    expect(prepare, isNotNull);
    expect(nasd.mediaPlaybackReports, isEmpty);

    await stopClient(tester);
  });

  testWidgets('a bound player reports start/stop as rendering facts',
      (tester) async {
    useViewport(tester);
    await startClient(tester);
    final player = FakeMediaPlayer();
    await pumpMedia(tester, binding: player);

    await tester.tap(find.text('大电影'));
    await settle(tester);
    await tester.tap(find.text('播放'));
    await settle(tester);

    expect(player.steps, ['play:ps-fake-1', 'start', 'stop']);
    // The wire holds the reports with the server-issued playSessionId.
    expect(
      nasd.mediaPlaybackReports.where((r) => r.startsWith('start:m-1:')),
      hasLength(1),
    );
    expect(
      nasd.mediaPlaybackReports.where((r) => r.startsWith('stop:m-1:')),
      hasLength(1),
    );
    await stopClient(tester);
  });

  testWidgets('library browse: recursive root, folder drill, series -> '
      'seasons -> episodes', (tester) async {
    useViewport(tester);
    await startClient(tester);
    await pumpMedia(tester);

    // Canonical navigation pattern below: drain any pending animation
    // (pumpAndSettle), tap, then wait for a fact UNIQUE to the landing
    // screen (a mid-animation tap is absorbed and silently misses).
    await tester.pumpAndSettle();
    await tester.tap(find.widgetWithText(ListTile, '电影'));
    await expectEventually(tester, find.text('目录甲'), 1);

    await tester.pumpAndSettle();
    await tester.tap(find.text('目录甲'));
    await expectEventually(tester, find.text('库内电影二'), 1);

    await tester.pumpAndSettle();
    await tester.tap(find.byType(BackButton).first);
    await expectEventually(tester, find.text('库内电影'), 1);

    await tester.pumpAndSettle();
    await tester.tap(find.byType(BackButton).first);
    await expectEventually(tester, find.text('继续观看'), 1);

    await tester.pumpAndSettle();
    await tester.ensureVisible(find.text('剧集A'));
    await tester.pumpAndSettle();
    await tester.tap(find.text('剧集A'));
    await expectEventually(tester, find.text('剧集'), 1);

    await tester.pumpAndSettle();
    await tester.tap(find.text('剧集'));
    await expectEventually(tester, find.text('第一季'), 1);

    await tester.pumpAndSettle();
    await tester.tap(find.text('第一季'));
    await expectEventually(tester, find.text('第一集'), 1);

    final seasonsCall =
        nasd.lastWhere((r) => r.path == '/api/media/items/s-1/seasons');
    expect(seasonsCall, isNotNull,
        reason: 'wire log: '
            '[${[for (final r in nasd.log) '${r.method} ${r.path}'].join(', ')}]');
    expect(seasonsCall!.method, 'GET');
    final episodesCall = nasd.lastWhere(
      (r) => r.path == '/api/media/items/s-1/episodes',
    )!;
    expect(episodesCall.method, 'GET');
    await stopClient(tester);
  });

  testWidgets('a typed media refusal renders verbatim', (tester) async {
    useViewport(tester);
    nasd.nextMediaRefusal = {
      'status': 503,
      'code': 'NOT_IMPLEMENTED',
      'message': 'media: backend integration absent',
    };
    await startClient(tester);
    await pumpMedia(tester);
    await expectEventually(
        tester, find.textContaining('NOT_IMPLEMENTED'), 1);
    expect(find.textContaining('media: backend integration absent'),
        findsOneWidget);
    await stopClient(tester);
  });
}
