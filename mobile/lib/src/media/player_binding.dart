/*
 * The media player seam (Phase 4, naslo-3wkv; production binding
 * naslo-49ci: video_player over the platform kernels).
 *
 * The playback CONTRACT (prepare -> start/progress/stop reports, §5.7-5.9
 * of internal/api/media.go) is real and loopback-proven. The RENDERER is
 * a platform leg, now bound in production (naslo-49ci):
 *
 *  - [MediaPlayerBinding.play] owns the RENDERING and, through the
 *    session, the playback REPORTS. A bound player reports start only
 *    when rendering actually begins, and stop when it ends - the
 *    reports describe facts, never intents.
 *  - [MediaPlayerSurfaceBinding] is the embedded-render half: the screen
 *    shows [MediaPlayerSurfaceBinding.surface] instead of the plan
 *    facts, and the surface widget drives the reports from the real
 *    kernel's lifecycle (first frame -> start, position ticks ->
 *    progress, end/dispose -> stop). video_player (Android Media3/
 *    ExoPlayer, iOS AVPlayer) implements this.
 *  - [UnboundMediaPlayer] (a build with no kernel) refuses typed and
 *    reports NOTHING: an honest absence is not a fake playback. The UI
 *    renders the prepared plan facts and the unbound note.
 */
import 'package:flutter/widgets.dart' show Widget;
import 'package:nasd_api/api.dart' as gen;

import '../api/nasd_client.dart';

/// Typed refusal of an unbound player build (the UnboundPhotoSource
/// precedent: every render attempt refuses, zero platform calls).
class PlaybackUnboundException implements Exception {
  const PlaybackUnboundException();

  @override
  String toString() => 'player: no rendering kernel bound in this build';
}

/// One playback: the prepared plan plus the report channel. The binding
/// drives the reports; nothing here fabricates progress.
class MediaPlaybackSession {
  MediaPlaybackSession({
    required this.client,
    required this.itemId,
    required this.plan,
    required this.startPositionTicks,
    this.streams,
    this.mediaSources,
    this.mediaSourceId,
  });

  final NasdClient client;
  final String itemId;
  final gen.MediaPlaybackPlan plan;

  /// The resume position the detail face offered (ticks; 0 = start).
  final int startPositionTicks;

  /// The item's stream inventory (detail face only). The value domain of
  /// the track selector: [gen.MediaStreamView.index] is what the prepare
  /// request and the reports carry. Null = not loaded (the selector stays
  /// hidden rather than guessing a track list).
  final List<gen.MediaStreamView>? streams;

  /// The multi-version inventory (detail face only; naslo-w2uw). Null =
  /// not loaded; the version selector stays hidden.
  final List<gen.MediaSourceView>? mediaSources;

  /// The selected version (a [gen.MediaSourceView.id]); null = the
  /// server default (first source).
  final String? mediaSourceId;

  /// A copy carrying a RE-PREPARED plan (track/version switch: a new
  /// playSessionId from the server; the reports from then on ride the
  /// new session, the old one gets its stop first).
  MediaPlaybackSession withPlan(
    gen.MediaPlaybackPlan next, {
    String? mediaSourceId,
  }) =>
      MediaPlaybackSession(
        client: client,
        itemId: itemId,
        plan: next,
        startPositionTicks: startPositionTicks,
        streams: streams,
        mediaSources: mediaSources,
        mediaSourceId: mediaSourceId ?? this.mediaSourceId,
      );

  /// POST playback/{id}/start - rendering HAS begun.
  Future<void> reportStart() => client.mediaPlaybackStart(
        itemId,
        gen.MediaPlaybackReport(
          playSessionId: plan.playSessionId,
          positionTicks: startPositionTicks,
          playMethod: plan.method,
        ),
      );

  /// POST playback/{id}/progress - periodic position while rendering.
  Future<void> reportProgress({required int positionTicks, bool? isPaused}) =>
      client.mediaPlaybackProgress(
        itemId,
        gen.MediaPlaybackReport(
          playSessionId: plan.playSessionId,
          positionTicks: positionTicks,
          isPaused: isPaused,
          playMethod: plan.method,
        ),
      );

  /// POST playback/{id}/stop - rendering ended at [positionTicks].
  Future<void> reportStop({required int positionTicks}) =>
      client.mediaPlaybackStop(
        itemId,
        gen.MediaPlaybackReport(
          playSessionId: plan.playSessionId,
          positionTicks: positionTicks,
          playMethod: plan.method,
        ),
      );
}

abstract interface class MediaPlayerBinding {
  /// Renders [session]. Reports ride the session; a refusal (unbound
  /// build, kernel failure) throws typed - the screen renders it and no
  /// start/stop is ever reported for a rendering that never happened.
  Future<void> play(MediaPlaybackSession session);
}

/// A binding that renders an EMBEDDED surface: the screen shows
/// [surface] instead of the plan facts, and the surface widget drives
/// the session reports from the real kernel's lifecycle. A kernel that
/// cannot display (a headless play()) implements [MediaPlayerBinding]
/// only; the unbound build refuses there.
abstract interface class MediaPlayerSurfaceBinding
    implements MediaPlayerBinding {
  Widget surface(MediaPlaybackSession session);
}

/// The shipped composition: no rendering kernel is integrated, every
/// play refuses typed with zero platform calls and zero reports.
class UnboundMediaPlayer implements MediaPlayerBinding {
  const UnboundMediaPlayer();

  @override
  Future<void> play(MediaPlaybackSession session) async =>
      throw const PlaybackUnboundException();
}
