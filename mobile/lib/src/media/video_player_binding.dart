/*
 * The production media player binding (naslo-49ci): video_player over the
 * platform kernels - Android Media3/ExoPlayer, iOS AVPlayer - rendering
 * the server's ticketed resource route and driving the playback reports
 * from the REAL kernel lifecycle.
 *
 * Wire contract (internal/api/media.go §5.7-5.9, mirrored by the web
 * client):
 *  - the plan's resourceUrl is /api/media/resources/{ticket}; it is
 *    resolved against the session's baseUrl and NEVER rewritten;
 *  - the resource route re-validates the SESSION per request, so the
 *    kernel carries the jar's Cookie header ([NasdClient
 *    .resourceCookieHeader]) - no Jellyfin token ever reaches the
 *    platform player, and no URL is handed to any other app;
 *  - reports describe RENDERING FACTS: start only after the first frame
 *    is on screen, progress from the kernel's own position, stop when
 *    rendering ends (user exit, completion, or surface disposal). No
 *    timer fabricates progress, and nothing is reported for a playback
 *    that never rendered.
 *
 * The capability report ([mobilePlaybackCapabilities]) is the honest
 * per-platform intersection of what these kernels can consume: claiming
 * less costs an unnecessary transcode, claiming more produces a plan the
 * kernel cannot play - neither is acceptable, so the lists are
 * platform-specific and deliberately conservative.
 */
import 'dart:async';
import 'dart:io' show Platform;

import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show DeviceOrientation, SystemChrome;
import 'package:nasd_api/api.dart' as gen;
import 'package:video_player/video_player.dart';

import '../../l10n/app_localizations.dart';
import '../api/api_error.dart';
import 'player_binding.dart';

/// One Jellyfin TimeSpan tick = 100ns (ticks per second: 10^7). The
/// reports and the resume positions are tick counts on the wire.
int _durationToTicks(Duration d) => d.inMicroseconds * 10;

/// The prepare capability report of THIS build's kernel, per platform
/// (the server builds the DeviceProfile from it - the client never
/// touches upstream profile vocabulary, §5.7).
///
/// Deliberate boundaries:
///  - hls=true: both kernels (ExoPlayer, AVPlayer) render HLS natively;
///  - subtitleFormats stays EMPTY: neither kernel renders sidecar
///    subtitle files, so the server decides (burn-in during transcode);
///    claiming formats we cannot show would be a lie the plan would
///    enforce;
///  - maxAudioChannels=2: phone playback is stereo;
///  - maxBitrate=0: no client-side bitrate cap.
gen.MediaPlaybackRequest mobilePlaybackCapabilities({
  required int startTimeTicks,
  required int maxWidth,
  required int maxHeight,
  int? audioStreamIndex,
  int? subtitleStreamIndex,
  String? mediaSourceId,
}) {
  final ios = Platform.isIOS;
  return gen.MediaPlaybackRequest(
    containers: ios
        ? const ['mp4', 'm4v', 'mov']
        : const ['mp4', 'm4v', 'mov', 'webm', 'mkv', 'matroska', 'ts'],
    videoCodecs: ios
        ? const ['h264', 'hevc']
        : const ['h264', 'hevc', 'vp8', 'vp9', 'av01'],
    audioCodecs: ios
        ? const ['aac', 'mp3', 'alac', 'flac']
        : const ['aac', 'mp3', 'opus', 'vorbis', 'flac', 'ac3', 'eac3'],
    hls: true,
    subtitleFormats: const <String>[],
    maxWidth: maxWidth,
    maxHeight: maxHeight,
    maxBitrate: 0,
    maxAudioChannels: 2,
    startTimeTicks: startTimeTicks,
    audioStreamIndex: audioStreamIndex,
    subtitleStreamIndex: subtitleStreamIndex,
    mediaSourceId: mediaSourceId,
  );
}

/// The production binding. [play] without a display surface can only
/// PROVE the plan is renderable (kernel initialize) and reports nothing;
/// the rendering path is [surface], which the player screen shows.
class VideoPlayerBinding
    implements MediaPlayerBinding, MediaPlayerSurfaceBinding {
  const VideoPlayerBinding();

  @override
  Future<void> play(MediaPlaybackSession session) async {
    // Headless validation only: initialize proves the kernel accepts the
    // ticketed URL and the cookie; no frame is ever presented, so no
    // start/stop is reported (a playback that never rendered reports
    // nothing).
    final controller = _controllerFor(session);
    try {
      await controller.initialize();
    } finally {
      await controller.dispose();
    }
  }

  @override
  Widget surface(MediaPlaybackSession session) =>
      VideoPlayerSurface(session: session);
}

/// Builds the kernel controller for [session]'s plan: the ticketed URL
/// resolved against the NAS baseUrl, the session cookie header, and no
/// looping (completion is a report, not a replay).
VideoPlayerController _controllerFor(MediaPlaybackSession session) {
  final uri = session.client.baseUrl.resolve(session.plan.resourceUrl);
  final headers = <String, String>{};
  final cookie = session.client.resourceCookieHeader(uri);
  if (cookie != null) headers['Cookie'] = cookie;
  return VideoPlayerController.networkUrl(uri, httpHeaders: headers);
}

/// The embedded player surface. Owns the kernel, the controls, and the
/// report lifecycle:
///
///   init          - initialize the controller (first frame), autoplay,
///                   reportStart;
///   playing       - reportProgress from the kernel position (throttled;
///                   immediate on pause/resume);
///   track switch  - stop report on the OLD session, re-prepare with the
///                   chosen indices, start report on the NEW session at
///                   the current position (the server names the new
///                   playSessionId; nothing is guessed);
///   completion    - one stop report at the final position;
///   dispose       - a stop report for anything still rendering (the
///                   screen popping IS the end of rendering).
class VideoPlayerSurface extends StatefulWidget {
  const VideoPlayerSurface({super.key, required this.session});

  final MediaPlaybackSession session;

  @override
  State<VideoPlayerSurface> createState() => _VideoPlayerSurfaceState();
}

class _VideoPlayerSurfaceState extends State<VideoPlayerSurface> {
  late MediaPlaybackSession _session;
  VideoPlayerController? _controller;
  bool _initializing = true;
  bool _controlsVisible = true;
  bool _fullscreen = false;
  bool _completed = false;
  String? _failure;
  int? _audioStreamIndex;
  int? _subtitleStreamIndex;

  /// The last position the kernel reported (rendering facts, never a
  /// local clock).
  Duration _position = Duration.zero;
  Duration _duration = Duration.zero;
  bool _playing = false;

  bool _startReported = false;
  bool _stopReported = false;
  Duration _lastProgressReport = Duration.zero;
  static const Duration _progressInterval = Duration(seconds: 10);

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    _session = widget.session;
    _audioStreamIndex = widget.session.streams
        ?.where((s) =>
            s.type == gen.MediaStreamViewTypeEnum.audio && s.isDefault)
        .map((s) => s.index)
        .firstOrNull;
    unawaited(_open(_session));
  }

  Future<void> _open(MediaPlaybackSession session) async {
    final controller = _controllerFor(session);
    if (!mounted) {
      await controller.dispose();
      return;
    }
    _controller?.removeListener(_onController);
    await _controller?.dispose();
    controller.addListener(_onController);
    setState(() {
      _controller = controller;
      _initializing = true;
      _failure = null;
      _completed = false;
    });
    try {
      await controller.initialize();
      if (!mounted) return;
      _duration = controller.value.duration;
      _position = controller.value.position;
      setState(() => _initializing = false);
      await controller.play();
      if (!mounted) return;
      setState(() => _playing = true);
      // The first frame is on screen and playback has begun: the start
      // report is now a FACT.
      await _report(session.reportStart());
      _startReported = true;
      _lastProgressReport = _position;
    } on ApiError catch (e) {
      if (!mounted) return;
      setState(() {
        _initializing = false;
        _failure = '${l10n.errorPrefix} ${e.code.name} — ${e.message}';
      });
    } on Exception catch (e) {
      if (!mounted) return;
      setState(() {
        _initializing = false;
        _failure = e.toString();
      });
    }
  }

  void _onController() {
    final controller = _controller;
    if (controller == null || !controller.value.isInitialized) return;
    final value = controller.value;
    setState(() {
      _position = value.position;
      _duration = value.duration;
      _playing = value.isPlaying;
      if (value.isCompleted ||
          (value.position >= value.duration &&
              value.duration > Duration.zero &&
              !value.isPlaying)) {
        _completed = true;
      }
    });
    if (_completed) {
      // Natural end: ONE stop report at the final position - the
      // kernel's own position, never a local clock.
      if (_startReported && !_stopReported) {
        _stopReported = true;
        unawaited(_report(_session.reportStop(
            positionTicks: _durationToTicks(_position))));
      }
      return;
    }
    if (value.isPlaying &&
        _startReported &&
        _position - _lastProgressReport >= _progressInterval) {
      _lastProgressReport = _position;
      unawaited(_report(_session.reportProgress(
          positionTicks: _durationToTicks(_position))));
    }
  }

  /// Reports never throw into the kernel listener; a failed report is
  /// logged and the playback continues (the server fact is what it is).
  Future<void> _report(Future<void> call) async {
    try {
      await call;
    } on Exception {
      debugPrint('media playback report failed');
    }
  }

  Future<void> _togglePlay() async {
    final controller = _controller;
    if (controller == null || !controller.value.isInitialized) return;
    if (controller.value.isPlaying) {
      await controller.pause();
      // Pause is a fact: report it immediately (not throttled).
      await _report(_session.reportProgress(
        positionTicks: _durationToTicks(_position),
        isPaused: true,
      ));
      _lastProgressReport = _position;
    } else {
      await controller.play();
      await _report(_session.reportProgress(
        positionTicks: _durationToTicks(_position),
        isPaused: false,
      ));
      _lastProgressReport = _position;
    }
    if (mounted) setState(() => _playing = controller.value.isPlaying);
  }

  Future<void> _seek(Duration target) async {
    final controller = _controller;
    if (controller == null || !controller.value.isInitialized) return;
    final clamped = target < Duration.zero
        ? Duration.zero
        : (target > _duration ? _duration : target);
    await controller.seekTo(clamped);
    if (mounted) setState(() => _position = clamped);
  }

  Future<void> _toggleFullscreen() async {
    setState(() => _fullscreen = !_fullscreen);
    if (_fullscreen) {
      await SystemChrome.setPreferredOrientations(
          [DeviceOrientation.landscapeLeft, DeviceOrientation.landscapeRight]);
    } else {
      await SystemChrome.setPreferredOrientations(
          [DeviceOrientation.portraitUp]);
    }
  }

  /// Track/version switch: the current rendering ENDS (stop report on
  /// the old session at the current position), the server re-decides
  /// (prepare with the chosen indices), and the NEW session's start is
  /// reported when the new plan renders. A refusal keeps the current
  /// playback and renders the server's answer verbatim.
  Future<void> _switchTracks({
    int? audioStreamIndex,
    int? subtitleStreamIndex,
    String? mediaSourceId,
  }) async {
    final controller = _controller;
    if (controller == null || !controller.value.isInitialized) return;
    final resumeAt = _position;
    final wasPlaying = controller.value.isPlaying;
    if (_startReported && !_stopReported) {
      _stopReported = true;
      await _report(_session.reportStop(
          positionTicks: _durationToTicks(resumeAt)));
    }
    final gen.MediaPlaybackPlan plan;
    try {
      plan = await _session.client.mediaPlaybackPrepare(
        _session.itemId,
        mobilePlaybackCapabilities(
          startTimeTicks: _durationToTicks(resumeAt),
          maxWidth: 0,
          maxHeight: 0,
          audioStreamIndex: audioStreamIndex,
          subtitleStreamIndex: subtitleStreamIndex,
          mediaSourceId: mediaSourceId,
        ),
      );
    } on ApiError catch (e) {
      // The switch was refused: the OLD rendering already ended, so the
      // refusal is first-class - the surface shows it and the user
      // re-decides (retry or exit).
      if (!mounted) return;
      setState(() {
        _failure = '${l10n.errorPrefix} ${e.code.name} — ${e.message}';
        _completed = true;
      });
      return;
    } on Exception {
      if (!mounted) return;
      setState(() {
        _failure = l10n.connectionFailed;
        _completed = true;
      });
      return;
    }
    final next = _session.withPlan(
      plan,
      mediaSourceId: mediaSourceId ?? _session.mediaSourceId,
    );
    _startReported = false;
    _stopReported = false;
    _session = next;
    setState(() {
      _audioStreamIndex = audioStreamIndex ?? _audioStreamIndex;
      _subtitleStreamIndex = subtitleStreamIndex ?? _subtitleStreamIndex;
    });
    await _open(next);
    if (!wasPlaying) {
      await _controller?.pause();
    }
  }

  void _openTrackSheet() {
    final streams = _session.streams ?? const <gen.MediaStreamView>[];
    final audio = streams
        .where((s) => s.type == gen.MediaStreamViewTypeEnum.audio)
        .toList(growable: false);
    final subtitles = streams
        .where((s) => s.type == gen.MediaStreamViewTypeEnum.subtitle)
        .toList(growable: false);
    final sources = _session.mediaSources ?? const <gen.MediaSourceView>[];
    if (audio.isEmpty && subtitles.isEmpty && sources.isEmpty) return;
    showModalBottomSheet<void>(
      context: context,
      builder: (sheetCtx) => SafeArea(
        child: ListView(
          shrinkWrap: true,
          children: [
            if (sources.isNotEmpty) ...[
              ListTile(
                title: Text(l10n.mediaTrackVersion,
                    style: Theme.of(sheetCtx).textTheme.titleSmall),
              ),
              RadioGroup<String>(
                groupValue: _session.mediaSourceId ?? sources.first.id,
                onChanged: (value) {
                  Navigator.pop(sheetCtx);
                  if (value == null) return;
                  unawaited(_switchTracks(mediaSourceId: value));
                },
                child: Column(
                  children: [
                    for (final source in sources)
                      RadioListTile<String>(
                        value: source.id,
                        title: Text(source.name?.isNotEmpty ?? false
                            ? source.name!
                            : source.id),
                      ),
                  ],
                ),
              ),
            ],
            if (audio.isNotEmpty) ...[
              ListTile(
                title: Text(l10n.mediaTrackAudio,
                    style: Theme.of(sheetCtx).textTheme.titleSmall),
              ),
              RadioGroup<int>(
                groupValue: _audioStreamIndex,
                onChanged: (value) {
                  Navigator.pop(sheetCtx);
                  if (value == null) return;
                  unawaited(_switchTracks(audioStreamIndex: value));
                },
                child: Column(
                  children: [
                    for (final stream in audio)
                      RadioListTile<int>(
                        value: stream.index,
                        title: Text(_streamLabel(stream)),
                      ),
                  ],
                ),
              ),
            ],
            if (subtitles.isNotEmpty) ...[
              ListTile(
                title: Text(l10n.mediaTrackSubtitle,
                    style: Theme.of(sheetCtx).textTheme.titleSmall),
              ),
              RadioGroup<int>(
                groupValue: _subtitleStreamIndex,
                onChanged: (value) {
                  Navigator.pop(sheetCtx);
                  if (value == null) return;
                  unawaited(_switchTracks(subtitleStreamIndex: value));
                },
                child: Column(
                  children: [
                    RadioListTile<int>(
                      value: -1,
                      title: Text(l10n.mediaTrackOff),
                    ),
                    for (final stream in subtitles)
                      RadioListTile<int>(
                        value: stream.index,
                        title: Text(_streamLabel(stream)),
                      ),
                  ],
                ),
              ),
            ],
          ],
        ),
      ),
    );
  }

  String _streamLabel(gen.MediaStreamView stream) {
    final parts = <String>[
      if (stream.language?.isNotEmpty ?? false) stream.language!,
      if (stream.displayTitle?.isNotEmpty ?? false)
        stream.displayTitle!
      else if (stream.title?.isNotEmpty ?? false)
        stream.title!,
      stream.codec,
    ];
    return parts.join(' · ');
  }

  /// Dismissing the player IS the end of rendering: pop first (the
  /// dispose then reports the stop and restores the portrait orientation -
  /// an awaited platform call must never hold the dismissal hostage).
  Future<void> _exit() async {
    if (mounted) Navigator.of(context).maybePop();
  }

  @override
  void dispose() {
    // The surface going away IS the end of rendering: the stop report
    // rides the last real position (never a fabricated one).
    final controller = _controller;
    if (_startReported && !_stopReported) {
      _stopReported = true;
      unawaited(_report(_session.reportStop(
          positionTicks: _durationToTicks(_position))));
    }
    controller?.removeListener(_onController);
    unawaited(controller?.dispose());
    SystemChrome.setPreferredOrientations(
        [DeviceOrientation.portraitUp]);
    super.dispose();
  }

  String _format(Duration d) {
    final h = d.inHours;
    final m = d.inMinutes.remainder(60).toString().padLeft(2, '0');
    final s = d.inSeconds.remainder(60).toString().padLeft(2, '0');
    return h > 0 ? '$h:$m:$s' : '$m:$s';
  }

  @override
  Widget build(BuildContext context) {
    final controller = _controller;
    final hasStreams =
        (_session.streams?.isNotEmpty ?? false) || (_session.mediaSources?.isNotEmpty ?? false);
    return Scaffold(
      backgroundColor: Colors.black,
      body: SafeArea(
        child: Column(
          children: [
            if (_failure != null)
              Padding(
                padding: const EdgeInsets.all(16),
                child: Column(
                  children: [
                    Text(_failure!,
                        style: const TextStyle(color: Colors.white)),
                    const SizedBox(height: 8),
                    TextButton(
                      onPressed: () {
                        setState(() => _failure = null);
                        unawaited(_open(_session));
                      },
                      child: Text(l10n.retry),
                    ),
                  ],
                ),
              )
            else if (controller == null || _initializing)
              const Expanded(
                child: Center(
                  child: CircularProgressIndicator(color: Colors.white),
                ),
              )
            else if (controller.value.isInitialized)
              Expanded(
                child: GestureDetector(
                  behavior: HitTestBehavior.opaque,
                  onTap: () =>
                      setState(() => _controlsVisible = !_controlsVisible),
                  child: Stack(
                    alignment: Alignment.bottomCenter,
                    children: [
                      Center(
                        child: AspectRatio(
                          aspectRatio: controller.value.aspectRatio,
                          child: VideoPlayer(controller),
                        ),
                      ),
                      if (controller.value.isBuffering)
                        const Center(
                          child: CircularProgressIndicator(color: Colors.white),
                        ),
                      if (_completed)
                        Center(
                          child: Column(
                            mainAxisSize: MainAxisSize.min,
                            children: [
                              Text(l10n.mediaPlayerFinished,
                                  style: const TextStyle(color: Colors.white)),
                              const SizedBox(height: 8),
                              TextButton(
                                onPressed: () {
                                  setState(() => _completed = false);
                                  unawaited(_seek(Duration.zero));
                                  unawaited(_togglePlay());
                                },
                                child: Text(l10n.mediaPlayAction),
                              ),
                            ],
                          ),
                        ),
                      if (_controlsVisible && !_completed)
                        _controls(hasStreams: hasStreams),
                    ],
                  ),
                ),
              ),
          ],
        ),
      ),
    );
  }

  Widget _controls({required bool hasStreams}) => Container(
        color: Colors.black54,
        padding: const EdgeInsets.symmetric(horizontal: 8),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Row(
              children: [
                IconButton(
                  tooltip: l10n.mediaPlayerReplay10,
                  icon: const Icon(Icons.replay_10,
                      color: Colors.white),
                  onPressed: () =>
                      unawaited(_seek(_position - const Duration(seconds: 10))),
                ),
                IconButton(
                  tooltip: _playing ? l10n.pause : l10n.play,
                  icon: Icon(
                      _playing ? Icons.pause : Icons.play_arrow,
                      color: Colors.white),
                  onPressed: () => unawaited(_togglePlay()),
                ),
                IconButton(
                  tooltip: l10n.mediaPlayerForward10,
                  icon: const Icon(Icons.forward_10, color: Colors.white),
                  onPressed: () =>
                      unawaited(_seek(_position + const Duration(seconds: 10))),
                ),
                const Spacer(),
                Text('${_format(_position)} / ${_format(_duration)}',
                    style: const TextStyle(color: Colors.white)),
              ],
            ),
            SliderTheme(
              data: SliderTheme.of(context).copyWith(
                trackHeight: 3,
                thumbShape:
                    const RoundSliderThumbShape(enabledThumbRadius: 6),
              ),
              child: Slider(
                value: _duration <= Duration.zero
                    ? 0
                    : (_position.inMilliseconds / _duration.inMilliseconds)
                        .clamp(0.0, 1.0),
                onChanged: (value) {
                  if (_duration <= Duration.zero) return;
                  final target = Duration(
                      milliseconds: (_duration.inMilliseconds * value).round());
                  setState(() => _position = target);
                },
                onChangeEnd: (value) {
                  if (_duration <= Duration.zero) return;
                  unawaited(_seek(Duration(
                      milliseconds: (_duration.inMilliseconds * value).round())));
                },
              ),
            ),
            Row(
              children: [
                if (hasStreams)
                  TextButton.icon(
                    icon: const Icon(Icons.subtitles_outlined,
                        color: Colors.white),
                    label: Text(l10n.mediaTrackAction,
                        style: const TextStyle(color: Colors.white)),
                    onPressed: _openTrackSheet,
                  ),
                const Spacer(),
                IconButton(
                  tooltip: l10n.close,
                  icon: const Icon(Icons.close, color: Colors.white),
                  onPressed: () => unawaited(_exit()),
                ),
                IconButton(
                  tooltip: _fullscreen
                      ? l10n.mediaPlayerExitFullscreen
                      : l10n.mediaPlayerFullscreen,
                  icon: Icon(
                      _fullscreen
                          ? Icons.fullscreen_exit
                          : Icons.fullscreen,
                      color: Colors.white),
                  onPressed: () => unawaited(_toggleFullscreen()),
                ),
              ],
            ),
          ],
        ),
      );
}
