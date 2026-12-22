/*
 * The production player binding's kernel contract (naslo-49ci) against
 * the loopback contract-pin nasd over the REAL transport, with a fake
 * VideoPlayerPlatform standing in for ExoPlayer/AVPlayer:
 *
 *  - the kernel receives the ticketed resource URL resolved against the
 *    session's baseUrl and the session Cookie header (the route
 *    re-validates the session per request; no Jellyfin token ever
 *    reaches the platform player);
 *  - the start report rides the wire ONLY after the kernel initialized
 *    and playback began (rendering facts, never intents);
 *  - the stop report rides the last REAL kernel position (the surface
 *    being dismissed IS the end of rendering);
 *  - a track switch re-prepares with the chosen indices: stop on the OLD
 *    session, start on the NEW one - both server-named, nothing guessed;
 *  - the headless play() leg validates the plan and reports NOTHING.
 */
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:video_player_platform_interface/video_player_platform_interface.dart'
    as platform_interface;
import 'package:naslo_mobile/l10n/app_localizations.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/media/player_binding.dart';
import 'package:naslo_mobile/src/media/video_player_binding.dart';
import 'package:naslo_mobile/ui/media/media_item_detail_screen.dart';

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
  late FakeVideoPlayerPlatform kernel;

  setUp(() {
    nasd = FakeNasd();
    nasd.mediaItemRows.add({
      'id': 'm-1',
      'name': '大电影',
      'type': 'Movie',
      'mediaType': 'Video',
      'isFolder': false,
      'played': false,
      'isFavorite': false,
      'playbackPositionTicks': 600000000,
      'runtimeTicks': 7200000000,
      'streams': [
        {
          'index': 1,
          'type': 'Audio',
          'codec': 'aac',
          'language': 'chi',
          'isDefault': true,
          'isExternal': false,
        },
        {
          'index': 2,
          'type': 'Audio',
          'codec': 'ac3',
          'language': 'eng',
          'isDefault': false,
          'isExternal': false,
        },
        {
          'index': 3,
          'type': 'Subtitle',
          'codec': 'srt',
          'language': 'eng',
          'isDefault': false,
          'isExternal': true,
        },
      ],
    });
    kernel = FakeVideoPlayerPlatform();
    platform_interface.VideoPlayerPlatform.instance = kernel;
  });

  tearDown(() {
    platform_interface.VideoPlayerPlatform.instance =
        FakeVideoPlayerPlatform();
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

  /// Test teardown: unmount the widget tree FIRST (the surface's dispose
  /// is the end of rendering and reports its stop while the transport is
  /// still alive), then close the client. The reverse order would ask a
  /// closed transport for a fact.
  Future<void> finish(WidgetTester tester) async {
    await tester.pumpWidget(const SizedBox());
    await tester.pumpAndSettle();
    await settle(tester);
    await stopClient(tester);
  }

  Future<void> pumpDetail(WidgetTester tester,
      {MediaPlayerBinding binding = const VideoPlayerBinding()}) async {
    await tester.pumpWidget(MaterialApp(
      home: MediaItemDetailScreen(
        client: client,
        itemId: 'm-1',
        playerBinding: binding,
      ),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await settle(tester);
  }

  testWidgets('the kernel renders the ticketed URL with the session cookie; '
      'start reports only after rendering began', (tester) async {
    useViewport(tester);
    await startClient(tester);
    await pumpDetail(tester);
    await tester.tap(find.text('播放'));
    await settle(tester);

    // The plan's ticket route resolved against THIS session's baseUrl -
    // never an upstream URL, never a rewritten one.
    expect(kernel.created, hasLength(1));
    expect(
      kernel.created.single.uri,
      '${nasd.url.toString()}/api/media/resources/ticket-fake-1?tag=x',
    );
    // The session cookie rides the kernel's own HTTP stack (the resource
    // route re-validates the session per request).
    final cookie = kernel.created.single.httpHeaders['Cookie'];
    expect(cookie, isNotNull);
    expect(cookie, contains('naslo_session='));

    // Rendering began (initialize + play): the start report is a fact.
    expect(kernel.calls, contains('play'));
    final start = nasd.mediaPlaybackReports
        .where((r) => r.startsWith('start:m-1:ps-fake-1:'));
    expect(start, hasLength(1));
    // The resume position the detail face offered rides the report.
    expect(start.single, endsWith(':600000000'));

    await finish(tester);
  });

  testWidgets('dismissing the surface reports stop at the last REAL kernel '
      'position', (tester) async {
    useViewport(tester);
    await startClient(tester);
    await pumpDetail(tester);
    await tester.tap(find.text('播放'));
    await settle(tester);

    // The kernel's own position (the controller polls it; nothing here
    // fabricates progress).
    kernel.position = const Duration(seconds: 42);
    await settle(tester);

    // Dismissing the player IS the end of rendering (the route pop must
    // settle before the surface disposes and reports).
    await tester.tap(find.byIcon(Icons.close));
    await tester.pumpAndSettle();
    await settle(tester);

    final stop = nasd.mediaPlaybackReports
        .where((r) => r.startsWith('stop:m-1:ps-fake-1:'));
    expect(stop, hasLength(1));
    // 42 seconds = 420000000 ticks (100ns each).
    expect(stop.single, endsWith(':420000000'));
    expect(nasd.mediaPlaybackReports
        .where((r) => r.startsWith('start:m-1:')),
        hasLength(1));

    await stopClient(tester);
  });

  testWidgets('natural completion reports one stop at the final position',
      (tester) async {
    useViewport(tester);
    await startClient(tester);
    await pumpDetail(tester);
    await tester.tap(find.text('播放'));
    await settle(tester);

    kernel.position = const Duration(minutes: 2);
    await settle(tester);
    kernel.emitCompleted();
    await settle(tester);

    final stops = nasd.mediaPlaybackReports
        .where((r) => r.startsWith('stop:m-1:ps-fake-1:'));
    expect(stops, hasLength(1));
    expect(stops.single, endsWith(':1200000000'));

    await finish(tester);
  });

  testWidgets('a track switch re-prepares with the chosen indices: stop on '
      'the old session, start on the new', (tester) async {
    useViewport(tester);
    await startClient(tester);
    await pumpDetail(tester);
    await tester.tap(find.text('播放'));
    await settle(tester);

    // Open the track sheet and pick the second audio track.
    await tester.tap(find.text('音轨/字幕'));
    await settle(tester);
    await tester.tap(find.text('eng · ac3'));
    await settle(tester);

    final prepares = nasd.log
        .where((r) => r.path == '/api/media/playback/m-1/prepare')
        .toList();
    expect(prepares, hasLength(2));
    final second = prepares.last;
    expect(second.body, contains('"audioStreamIndex":2'));

    // The old session got its stop; the new session its start. Both
    // server-named playSessionIds, nothing invented.
    expect(
      nasd.mediaPlaybackReports.where((r) => r.startsWith('stop:m-1:ps-fake-1:')),
      hasLength(1),
    );
    expect(
      nasd.mediaPlaybackReports
          .where((r) => r.startsWith('start:m-1:ps-fake-1:')),
      hasLength(2),
    );
    // The kernel re-opened the (new) ticketed URL from the re-prepare.
    expect(kernel.created, hasLength(2));

    await finish(tester);
  });

  test('the headless play() leg validates the plan and reports NOTHING',
      () async {
    await testerRunAsync(() async {
      await nasd.start();
      final c = NasdClient.connect(nasd.url, httpClient: HttpClient());
      await c.login(loginName: 'admin', password: 'correct horse');
      final plan = await c.mediaPlaybackPrepare(
        'm-1',
        mobilePlaybackCapabilities(
          startTimeTicks: 0,
          maxWidth: 1080,
          maxHeight: 2400,
        ),
      );
      final session = MediaPlaybackSession(
        client: c,
        itemId: 'm-1',
        plan: plan,
        startPositionTicks: 0,
        streams: const [],
      );
      // No surface: initialize proves the kernel accepts the plan, and
      // NO rendering happened - so no report may exist.
      await const VideoPlayerBinding().play(session);
      expect(kernel.created, hasLength(1));
      expect(kernel.calls, contains('dispose'));
      expect(nasd.mediaPlaybackReports, isEmpty);
      c.close();
      await nasd.stop();
    });
  });

  test('the capability report is the honest per-platform intersection',
      () async {
    final caps = mobilePlaybackCapabilities(
      startTimeTicks: 42,
      maxWidth: 1080,
      maxHeight: 2400,
      audioStreamIndex: 2,
      subtitleStreamIndex: -1,
      mediaSourceId: 'src-1',
    );
    // hls is claimed on both platforms; sidecar subtitles are NOT (the
    // kernel cannot render them; the server burns them in).
    expect(caps.hls, isTrue);
    expect(caps.subtitleFormats, isEmpty);
    expect(caps.maxAudioChannels, 2);
    expect(caps.startTimeTicks, 42);
    expect(caps.audioStreamIndex, 2);
    expect(caps.subtitleStreamIndex, -1);
    expect(caps.mediaSourceId, 'src-1');
    // The selection fields ride only when set (omitempty semantics).
    final bare = mobilePlaybackCapabilities(
      startTimeTicks: 0,
      maxWidth: 0,
      maxHeight: 0,
    );
    expect(bare.audioStreamIndex, isNull);
    expect(bare.subtitleStreamIndex, isNull);
    expect(bare.mediaSourceId, isNull);
  });
}

/// Runs [body] on a real HTTP stack outside the fake-async zone (the
/// socket legs need it - the media_ui_test precedent).
Future<void> testerRunAsync(Future<void> Function() body) async {
  await Future<void>.sync(body);
}
