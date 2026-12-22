/*
 * Media item detail (Phase 4, naslo-3wkv): the item's facts verbatim,
 * and the PLAY ENTRY for playable items.
 *
 * The play entry is honest by construction: POST prepare (the server's
 * playback decision + ticket), then hand the plan to the player binding.
 * The shipped binding is unbound - the screen then shows the prepared
 * plan and the typed unbound note, and reports NOTHING to the server
 * (start/stop describe rendering facts, and none happened). A bound
 * player (future device leg) reports through the session it receives.
 */
import 'dart:async';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../../src/api/api_error.dart';
import '../../src/api/nasd_client.dart';
import '../../src/media/media_browse_store.dart';
import '../../src/media/player_binding.dart';
import '../../src/media/video_player_binding.dart';
import '../files/files_deps.dart' show formatRefusal;
import 'media_items_screen.dart';
import 'media_player_screen.dart';

class MediaItemDetailScreen extends StatefulWidget {
  const MediaItemDetailScreen({
    super.key,
    required this.client,
    required this.itemId,
    this.playerBinding = const UnboundMediaPlayer(),
  });

  final NasdClient client;
  final String itemId;
  final MediaPlayerBinding playerBinding;

  @override
  State<MediaItemDetailScreen> createState() => _MediaItemDetailScreenState();
}

class _MediaItemDetailScreenState extends State<MediaItemDetailScreen> {
  gen.MediaItemView? _item;
  ApiError? _error;
  bool _unreachable = false;
  bool _preparing = false;
  Uint8List? _poster;

  late final MediaImageCache _images = MediaImageCache();

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  Future<void> _load() async {
    final gen.MediaItemView item;
    try {
      item = await widget.client.mediaItem(widget.itemId);
    } on ApiError catch (e) {
      if (mounted) setState(() => _error = e);
      return;
    } on Exception {
      if (mounted) setState(() => _unreachable = true);
      return;
    }
    if (!mounted) return;
    setState(() => _item = item);
    final posterUrl = item.posterUrl;
    if (posterUrl == null || posterUrl.isEmpty) return;
    try {
      final cached = _images.get(posterUrl);
      final bytes = cached ?? await widget.client.mediaImageBytes(posterUrl);
      if (cached == null) _images.put(posterUrl, bytes);
      if (mounted) setState(() => _poster = bytes);
    } on Exception {
      // The poster render failed: the placeholder stays; the facts do
      // not depend on it.
    }
  }

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  bool get _playable {
    final item = _item;
    return item != null && !item.isFolder;
  }

  Future<void> _play() async {
    final item = _item;
    if (item == null || _preparing) return;
    setState(() => _preparing = true);
    // The capability report of THIS build's kernel (ExoPlayer/AVPlayer
    // over video_player): honest per-platform lists, hls, no sidecar
    // subtitle claim; the screen size caps the transcode resolution.
    // Resume from the server-recorded position when one exists.
    final mq = MediaQuery.of(context);
    final gen.MediaPlaybackPlan plan;
    try {
      plan = await widget.client.mediaPlaybackPrepare(
        item.id,
        mobilePlaybackCapabilities(
          startTimeTicks: item.playbackPositionTicks ?? 0,
          maxWidth: (mq.size.width * mq.devicePixelRatio).round(),
          maxHeight: (mq.size.height * mq.devicePixelRatio).round(),
          mediaSourceId: item.mediaSources.isNotEmpty
              ? item.mediaSources.first.id
              : null,
        ),
      );
    } on ApiError catch (e) {
      if (!mounted) return;
      setState(() => _preparing = false);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            formatRefusal(l10n.errorPrefix, e.code.name, e.message),
          ),
        ),
      );
      return;
    } on Exception {
      if (!mounted) return;
      setState(() => _preparing = false);
      ScaffoldMessenger.of(
        context,
      ).showSnackBar(SnackBar(content: Text(l10n.connectionFailed)));
      return;
    }
    if (!mounted) return;
    setState(() => _preparing = false);
    await Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => MediaPlayerScreen(
          client: widget.client,
          itemId: item.id,
          plan: plan,
          binding: widget.playerBinding,
          startPositionTicks: item.playbackPositionTicks ?? 0,
          itemName: item.name,
          streams: item.streams,
          mediaSources: item.mediaSources,
          mediaSourceId: item.mediaSources.isNotEmpty
              ? item.mediaSources.first.id
              : null,
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final item = _item;
    return Scaffold(
      appBar: AppBar(
        // 媒体项名可能很长:单行省略,避免溢出条纹挤掉动作钮。
        title: Text(
          item?.name ?? l10n.mediaTitle,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
        ),
      ),
      body: item == null
          ? Center(
              child: Text(
                _unreachable
                    ? l10n.connectionFailed
                    : (_error != null
                          ? formatRefusal(
                              l10n.errorPrefix,
                              _error!.code.name,
                              _error!.message,
                            )
                          : l10n.loading),
              ),
            )
          : ListView(
              padding: const EdgeInsets.all(16),
              children: [
                if (item.posterUrl?.isNotEmpty ?? false)
                  Center(
                    child: SizedBox(
                      width: 180,
                      child: AspectRatio(
                        aspectRatio: 2 / 3,
                        child: ClipRRect(
                          borderRadius: BorderRadius.circular(8),
                          child: _poster != null
                              ? Image.memory(_poster!, fit: BoxFit.cover)
                              : ColoredBox(
                                  color: Theme.of(context)
                                      .colorScheme.surfaceContainerHighest,
                                  child: const Center(
                                    child: Icon(Icons.movie_outlined, size: 40),
                                  ),
                                ),
                        ),
                      ),
                    ),
                  ),
                const SizedBox(height: 16),
                Text(item.name, style: Theme.of(context).textTheme.titleLarge),
                const SizedBox(height: 8),
                Wrap(
                  spacing: 8,
                  runSpacing: 4,
                  children: [
                    if (item.type.isNotEmpty) Chip(label: Text(item.type)),
                    if (item.year != null) Chip(label: Text('${item.year}')),
                    if (item.mediaType?.isNotEmpty ?? false)
                      Chip(label: Text(item.mediaType!)),
                    if (item.played) Chip(label: Text(l10n.mediaPlayed)),
                    if (item.isFavorite) Chip(label: Text(l10n.detailFavorite)),
                  ],
                ),
                const SizedBox(height: 8),
                if (item.runtimeTicks != null)
                  Text(l10n.mediaRuntimeTicks('${item.runtimeTicks}')),
                if (item.seriesName?.isNotEmpty ?? false)
                  Text('${l10n.mediaSeries}: ${item.seriesName}'),
                if (item.playbackPositionTicks != null &&
                    item.playbackPositionTicks! > 0)
                  Text(l10n.mediaResumeAt('${item.playbackPositionTicks}')),
                const SizedBox(height: 16),
                if (item.type == 'Series')
                  FilledButton.icon(
                    icon: const Icon(Icons.tv_outlined),
                    label: Text(l10n.mediaEpisodesAction),
                    onPressed: () => Navigator.of(context).push(
                      MaterialPageRoute(
                        builder: (_) => MediaItemsScreen.seasons(
                          client: widget.client,
                          series: item,
                          playerBinding: widget.playerBinding,
                        ),
                      ),
                    ),
                  )
                else if (_playable)
                  FilledButton.icon(
                    icon: _preparing
                        ? const SizedBox(
                            width: 16,
                            height: 16,
                            child: CircularProgressIndicator(strokeWidth: 2),
                          )
                        : const Icon(Icons.play_arrow),
                    label: Text(l10n.mediaPlayAction),
                    onPressed: _preparing ? null : _play,
                  ),
              ],
            ),
    );
  }
}
