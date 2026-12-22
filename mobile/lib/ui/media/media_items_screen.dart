/*
 * One browse page of media items (Phase 4, naslo-3wkv). Four faces share
 * this screen, the loader closure names which one:
 *   library root  - GET /api/media/items?parentId={libraryUid}&recursive=true
 *   folder        - GET /api/media/items?parentId={itemId}
 *   series        - GET /api/media/items/{id}/seasons
 *   season        - GET /api/media/items/{id}/episodes?seasonId={id}
 * (the web mediaApp's exact conventions).
 *
 * Navigation: folder -> deeper page; Series -> seasons; playable
 * (!isFolder) -> detail (the play entry lives there, where the resume
 * position is).
 */
import 'dart:async';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../../src/api/nasd_client.dart';
import '../../src/media/media_browse_store.dart';
import '../../src/media/player_binding.dart';
import '../files/files_deps.dart' show formatRefusal;
import 'media_item_detail_screen.dart';

class MediaItemsScreen extends StatefulWidget {
  const MediaItemsScreen._({
    required this.client,
    required this.title,
    required this.loader,
    this.playerBinding = const UnboundMediaPlayer(),
  });

  /// A library root page (parentId=libraryUid + recursive=true).
  factory MediaItemsScreen.library({
    required NasdClient client,
    required gen.MediaLibraryView library,
    MediaPlayerBinding playerBinding = const UnboundMediaPlayer(),
  }) => MediaItemsScreen._(
    client: client,
    title: library.name,
    playerBinding: playerBinding,
    loader: () =>
        client.mediaItems(parentId: library.libraryUid, recursive: true),
  );

  /// A folder's children (parentId=item id).
  factory MediaItemsScreen.folder({
    required NasdClient client,
    required gen.MediaItemView folder,
    MediaPlayerBinding playerBinding = const UnboundMediaPlayer(),
  }) => MediaItemsScreen._(
    client: client,
    title: folder.name,
    playerBinding: playerBinding,
    loader: () => client.mediaItems(parentId: folder.id),
  );

  /// A series' seasons.
  factory MediaItemsScreen.seasons({
    required NasdClient client,
    required gen.MediaItemView series,
    MediaPlayerBinding playerBinding = const UnboundMediaPlayer(),
  }) => MediaItemsScreen._(
    client: client,
    title: series.name,
    playerBinding: playerBinding,
    loader: () => client.mediaSeasons(series.id),
  );

  /// One season's episodes (the series is named by id — the item view
  /// carries seriesId).
  factory MediaItemsScreen.episodes({
    required NasdClient client,
    required String seriesId,
    required gen.MediaItemView season,
    MediaPlayerBinding playerBinding = const UnboundMediaPlayer(),
  }) => MediaItemsScreen._(
    client: client,
    title: season.name,
    playerBinding: playerBinding,
    loader: () => client.mediaEpisodes(seriesId, seasonId: season.id),
  );

  final NasdClient client;
  final String title;
  final Future<gen.MediaItemsPage> Function() loader;
  final MediaPlayerBinding playerBinding;

  @override
  State<MediaItemsScreen> createState() => _MediaItemsScreenState();
}

class _MediaItemsScreenState extends State<MediaItemsScreen> {
  late final MediaItemsStore _store;

  @override
  void initState() {
    super.initState();
    _store = MediaItemsStore(client: widget.client, loader: widget.loader);
    unawaited(_store.refresh());
  }

  @override
  void dispose() {
    _store.dispose();
    super.dispose();
  }

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        // 库名/文件夹名可能很长:单行省略,避免溢出条纹挤掉动作钮。
        title: Text(widget.title, maxLines: 1, overflow: TextOverflow.ellipsis),
      ),
      body: ListenableBuilder(
        listenable: _store,
        builder: (context, _) => switch (_store.phase) {
          MediaBrowsePhase.loading => const Center(
            child: CircularProgressIndicator(),
          ),
          MediaBrowsePhase.empty => Center(child: Text(l10n.mediaEmpty)),
          MediaBrowsePhase.unreachable => Center(
            child: Text(l10n.connectionFailed),
          ),
          MediaBrowsePhase.refused => Padding(
            padding: const EdgeInsets.all(16),
            child: Text(
              formatRefusal(
                l10n.errorPrefix,
                _store.error!.code.name,
                _store.error!.message,
              ),
            ),
          ),
          MediaBrowsePhase.ready => ListView.builder(
            padding: const EdgeInsets.symmetric(vertical: 8),
            itemCount: _store.items.length,
            itemBuilder: (context, index) => _ItemRow(
              store: _store,
              item: _store.items[index],
              onOpen: () => _open(_store.items[index]),
            ),
          ),
        },
      ),
    );
  }

  Future<void> _open(gen.MediaItemView item) async {
    // Series go to seasons; a SEASON goes to the episodes face (named by
    // the item's seriesId — with it absent the generic folder browse is
    // the typed fallback, not a guessed series id); other folders keep
    // drilling; playable items carry the detail + play entry.
    if (item.type == 'Series') {
      await Navigator.of(context).push(
        MaterialPageRoute(
          builder: (_) => MediaItemsScreen.seasons(
            client: widget.client,
            series: item,
            playerBinding: widget.playerBinding,
          ),
        ),
      );
      return;
    }
    if (item.type == 'Season' && (item.seriesId?.isNotEmpty ?? false)) {
      await Navigator.of(context).push(
        MaterialPageRoute(
          builder: (_) => MediaItemsScreen.episodes(
            client: widget.client,
            seriesId: item.seriesId!,
            season: item,
            playerBinding: widget.playerBinding,
          ),
        ),
      );
      return;
    }
    if (item.isFolder) {
      await Navigator.of(context).push(
        MaterialPageRoute(
          builder: (_) => MediaItemsScreen.folder(
            client: widget.client,
            folder: item,
            playerBinding: widget.playerBinding,
          ),
        ),
      );
      return;
    }
    await Navigator.of(context).push(
      MaterialPageRoute(
        builder: (_) => MediaItemDetailScreen(
          client: widget.client,
          itemId: item.id,
          playerBinding: widget.playerBinding,
        ),
      ),
    );
  }
}

class _ItemRow extends StatefulWidget {
  const _ItemRow({
    required this.store,
    required this.item,
    required this.onOpen,
  });

  final MediaItemsStore store;
  final gen.MediaItemView item;
  final VoidCallback onOpen;

  @override
  State<_ItemRow> createState() => _ItemRowState();
}

class _ItemRowState extends State<_ItemRow> {
  late final Future<Uint8List?> _bytes;

  @override
  void initState() {
    super.initState();
    _bytes = widget.store.imageBytes(widget.item.posterUrl);
  }

  @override
  Widget build(BuildContext context) {
    final item = widget.item;
    return ListTile(
      leading: SizedBox(
        width: 56,
        height: 56,
        child: FutureBuilder<Uint8List?>(
          future: _bytes,
          builder: (context, snapshot) => snapshot.hasData
              ? ClipRRect(
                  borderRadius: BorderRadius.circular(4),
                  child: Image.memory(snapshot.data!, fit: BoxFit.cover),
                )
              : ColoredBox(
                  color: Theme.of(context).colorScheme.surfaceContainerHighest,
                  child: const Icon(Icons.movie_outlined),
                ),
        ),
      ),
      title: Text(item.name),
      subtitle: Row(
        children: [
          Flexible(
            child: Text(
              [
                item.type,
                if (item.year != null) '${item.year}',
                if (item.playbackPositionTicks != null &&
                    item.playbackPositionTicks! > 0)
                  '▸ ${item.playbackPositionTicks}',
              ].join(' · '),
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
            ),
          ),
        ],
      ),
      trailing: item.isFavorite ? const Icon(Icons.favorite, size: 16) : null,
      onTap: widget.onOpen,
    );
  }
}
