/*
 * The kernel stand-in shared by media-player tests (naslo-49ci seam style):
 * records what the binding handed it and lets the test drive the
 * lifecycle (initialized event, position polling, completion).
 */
import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show PlatformException;
import 'package:video_player_platform_interface/video_player_platform_interface.dart'
    as platform_interface;

class FakeVideoPlayerPlatform extends platform_interface.VideoPlayerPlatform {
  final List<platform_interface.DataSource> created =
      <platform_interface.DataSource>[];
  final List<String> calls = <String>[];
  Duration position = Duration.zero;
  bool playing = false;
  final Duration duration = const Duration(minutes: 2);

  /// When set, the stream answers its FIRST subscriber with an error
  /// event carrying this message instead of the initialized event — the
  /// event-plane initialization failure (create() succeeded, a kernel
  /// instance exists, but the source cannot be opened). Lets tests pin
  /// that the controller DISPOSES that live instance instead of
  /// leaking it.
  String? initializeErrorMessage;

  /// The initialized event is emitted when the CONTROLLER subscribes (a
  /// broadcast stream drops events with no listener - the real kernels
  /// answer after the platform call returns).
  bool _initializedEmitted = false;
  late final StreamController<platform_interface.VideoEvent> _events =
      StreamController<platform_interface.VideoEvent>.broadcast(
    onListen: () {
      if (_initializedEmitted) return;
      _initializedEmitted = true;
      Future<void>.microtask(() {
        if (initializeErrorMessage != null) {
          _events.addError(PlatformException(
              code: 'video_error', message: initializeErrorMessage));
          return;
        }
        emitInitialized();
      });
    },
  );

  void emitInitialized() => _events.add(platform_interface.VideoEvent(
        eventType: platform_interface.VideoEventType.initialized,
        duration: duration,
        size: const Size(1920, 1080),
      ));

  void emitCompleted() => _events.add(platform_interface.VideoEvent(
      eventType: platform_interface.VideoEventType.completed));

  @override
  Future<int?> create(platform_interface.DataSource dataSource) async {
    created.add(dataSource);
    return _create();
  }

  @override
  Future<int?> createWithOptions(
      platform_interface.VideoCreationOptions options) async {
    created.add(options.dataSource);
    return _create();
  }

  int _create() {
    // A new player instance answers with its own initialized event.
    _initializedEmitted = false;
    return 1;
  }

  @override
  Stream<platform_interface.VideoEvent> videoEventsFor(int playerId) =>
      _events.stream;

  @override
  Future<void> play(int playerId) async {
    playing = true;
    calls.add('play');
  }

  @override
  Future<void> pause(int playerId) async {
    playing = false;
    calls.add('pause');
  }

  @override
  Future<void> seekTo(int playerId, Duration to) async {
    position = to;
    calls.add('seek:${to.inSeconds}');
  }

  @override
  Future<Duration> getPosition(int playerId) async => position;

  @override
  Widget buildView(int playerId) => const SizedBox();

  @override
  Future<void> init() async {}

  @override
  Future<void> dispose(int playerId) async {
    calls.add('dispose');
  }

  @override
  Future<void> setLooping(int playerId, bool looping) async {}

  @override
  Future<void> setVolume(int playerId, double volume) async {}

  @override
  Future<void> setPlaybackSpeed(int playerId, double speed) async {}

  @override
  Future<void> setMixWithOthers(bool mixWithOthers) async {}

  @override
  Future<void> setAllowBackgroundPlayback(bool allow) async {}

  @override
  Future<void> setPreventsDisplaySleepDuringVideoPlayback(
    int playerId,
    bool prevents,
  ) async {}

  @override
  Future<void> setWebOptions(
      int playerId, platform_interface.VideoPlayerWebOptions options) =>
      throw UnimplementedError();

  @override
  Future<List<platform_interface.VideoAudioTrack>> getAudioTracks(
      int playerId) =>
      throw UnimplementedError();

  @override
  Future<void> selectAudioTrack(int playerId, String trackId) =>
      throw UnimplementedError();

  @override
  Future<List<platform_interface.VideoTrack>> getVideoTracks(int playerId) =>
      throw UnimplementedError();

  @override
  Future<void> selectVideoTrack(
      int playerId, platform_interface.VideoTrack? track) =>
      throw UnimplementedError();
}
