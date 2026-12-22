/*
 * Media playback screen (Phase 4, naslo-3wkv; production binding
 * naslo-49ci).
 *
 * Receives a PREPARED plan (the server's playback decision + ticketed
 * resourceUrl) and hands it to the player binding. The binding owns the
 * rendering AND the reports (start/progress/stop describe rendering
 * facts). Screen states:
 *
 *  - surface   - a surface binding (the production video_player kernel)
 *                renders the real player here: the screen is the chrome
 *                around it (title), the surface owns the controls and
 *                the report lifecycle;
 *  - playing   - a play()-only binding took over and finished rendering
 *                (the fake in tests);
 *  - unbound   - a build with no kernel: the plan facts render, the
 *                typed unbound note says what is missing, NOTHING is
 *                reported (an honest absence is not a fake playback);
 *  - failed    - the binding itself refused with a server error: the
 *                envelope renders verbatim.
 */
import 'dart:async';

import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../../src/api/api_error.dart';
import '../../src/api/nasd_client.dart';
import '../../src/media/player_binding.dart';
import '../files/files_deps.dart' show formatRefusal;

class MediaPlayerScreen extends StatefulWidget {
  const MediaPlayerScreen({
    super.key,
    required this.client,
    required this.itemId,
    required this.plan,
    required this.binding,
    required this.startPositionTicks,
    this.itemName,
    this.streams,
    this.mediaSources,
    this.mediaSourceId,
  });

  final NasdClient client;
  final String itemId;
  final gen.MediaPlaybackPlan plan;
  final MediaPlayerBinding binding;
  final int startPositionTicks;

  /// The item's display name (the detail face knows it; the plan does
  /// not carry it).
  final String? itemName;

  /// The item's stream/version inventory (detail face only) - the track
  /// selector's value domain inside the surface.
  final List<gen.MediaStreamView>? streams;
  final List<gen.MediaSourceView>? mediaSources;
  final String? mediaSourceId;

  @override
  State<MediaPlayerScreen> createState() => _MediaPlayerScreenState();
}

enum _PlayerPhase { starting, playing, unbound, failed }

class _MediaPlayerScreenState extends State<MediaPlayerScreen> {
  _PlayerPhase _phase = _PlayerPhase.starting;
  String? _failure;
  late final MediaPlaybackSession _session;

  /// The surface binding's embedded renderer, when this build has one.
  MediaPlayerSurfaceBinding? get _surfaceBinding =>
      widget.binding is MediaPlayerSurfaceBinding
          ? widget.binding as MediaPlayerSurfaceBinding
          : null;

  @override
  void initState() {
    super.initState();
    _session = MediaPlaybackSession(
      client: widget.client,
      itemId: widget.itemId,
      plan: widget.plan,
      startPositionTicks: widget.startPositionTicks,
      streams: widget.streams,
      mediaSources: widget.mediaSources,
      mediaSourceId: widget.mediaSourceId,
    );
    if (_surfaceBinding == null) unawaited(_start());
  }

  Future<void> _start() async {
    try {
      await widget.binding.play(_session);
      if (!mounted) return;
      // A play()-only binding that returns without throwing has finished
      // rendering (the surface path never lands here).
      setState(() => _phase = _PlayerPhase.playing);
    } on PlaybackUnboundException {
      if (!mounted) return;
      setState(() {
        _phase = _PlayerPhase.unbound;
        _failure = null;
      });
    } on ApiError catch (e) {
      if (!mounted) return;
      setState(() {
        _phase = _PlayerPhase.failed;
        _failure = formatRefusal(l10n.errorPrefix, e.code.name, e.message);
      });
    } on Exception {
      if (!mounted) return;
      setState(() {
        _phase = _PlayerPhase.failed;
        _failure = null;
      });
    }
  }

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  Widget build(BuildContext context) {
    final surface = _surfaceBinding;
    if (surface != null) {
      // The production path: the kernel renders inside this screen; the
      // surface owns the controls and every report.
      return Scaffold(
        appBar: AppBar(
          title: Text(widget.itemName ?? l10n.mediaPlayerTitle),
        ),
        body: surface.surface(_session),
      );
    }
    final plan = widget.plan;
    return Scaffold(
      appBar: AppBar(
          title: Text(widget.itemName ?? l10n.mediaPlayerTitle)),
      body: ListView(
        padding: const EdgeInsets.all(16),
        children: [
          Center(
            child: switch (_phase) {
              _PlayerPhase.starting => const CircularProgressIndicator(),
              _PlayerPhase.playing => Icon(Icons.play_circle_outline,
                  size: 64, color: Theme.of(context).colorScheme.primary),
              _PlayerPhase.unbound => Icon(Icons.videocam_off_outlined,
                  size: 64, color: Theme.of(context).colorScheme.error),
              _PlayerPhase.failed => Icon(Icons.error_outline,
                  size: 64, color: Theme.of(context).colorScheme.error),
            },
          ),
          const SizedBox(height: 16),
          if (_phase == _PlayerPhase.unbound)
            Padding(
              padding: const EdgeInsets.only(bottom: 16),
              child: Text(l10n.mediaPlayerUnbound,
                  style: TextStyle(color: Theme.of(context).colorScheme.error)),
            ),
          if (_phase == _PlayerPhase.failed)
            Padding(
              padding: const EdgeInsets.only(bottom: 16),
              child: Text(_failure ?? l10n.connectionFailed,
                  style: TextStyle(color: Theme.of(context).colorScheme.error)),
            ),
          const Divider(),
          _kv(l10n.mediaPlanPlaySession, plan.playSessionId),
          _kv(l10n.mediaPlanMethod, plan.method),
          if (plan.container?.isNotEmpty ?? false)
            _kv(l10n.mediaPlanContainer, plan.container!),
          if (plan.runtimeTicks != null)
            _kv(l10n.mediaPlanRuntime, '${plan.runtimeTicks}'),
          _kv(l10n.mediaPlanStartAt, '${widget.startPositionTicks}'),
        ],
      ),
    );
  }

  Widget _kv(String label, String value) => Padding(
        padding: const EdgeInsets.symmetric(vertical: 2),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            SizedBox(
              width: 148,
              child: Text(label,
                  style: const TextStyle(fontWeight: FontWeight.w600)),
            ),
            Expanded(child: Text(value)),
          ],
        ),
      );
}
