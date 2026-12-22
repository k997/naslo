/*
 * Media home (Phase 4, naslo-3wkv): the /api/media/home aggregation plus
 * the library list - resume, latest, libraries. Poster cells fetch the
 * server-named ticket URLs; failures degrade to a typed placeholder on
 * the CELL, never to a fake poster. Tap paths: item -> detail, library ->
 * browse page (parentId=libraryUid + recursive, the web mediaApp's
 * convention).
 */
import 'dart:async';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import '../theme.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../../src/api/nasd_client.dart';
import '../../src/apps/capabilities_store.dart';
import '../../src/media/media_browse_store.dart';
import '../../src/media/player_binding.dart';
import '../apps/integration_unavailable.dart';
import '../files/files_deps.dart' show formatRefusal;
import 'media_item_detail_screen.dart';
import 'media_items_screen.dart';

class MediaScreen extends StatefulWidget {
  const MediaScreen({
    super.key,
    required this.client,
    this.playerBinding = const UnboundMediaPlayer(),
  });

  final NasdClient client;

  /// The rendering seam (shipped: unbound; tests may bind a fake).
  final MediaPlayerBinding playerBinding;

  @override
  State<MediaScreen> createState() => _MediaScreenState();
}

class _MediaScreenState extends State<MediaScreen> {
  /// The module this face rides (capabilities.go wire vocabulary).
  static const String _moduleId = 'media';

  late final MediaHomeStore _store;
  late final CapabilitiesStore _capabilities;
  List<gen.MediaLibraryView> _libraries = const [];

  /// Built once: a fresh merge per rebuild would re-subscribe the builder
  /// on every frame.
  late final Listenable _faces;

  @override
  void initState() {
    super.initState();
    _store = MediaHomeStore(client: widget.client);
    _capabilities = CapabilitiesStore(client: widget.client);
    _faces = Listenable.merge([_store, _capabilities]);
    unawaited(_refresh());
  }

  @override
  void dispose() {
    _store.dispose();
    _capabilities.dispose();
    super.dispose();
  }

  /// Reads the module facts FIRST: when the Jellyfin integration is not
  /// registered the face would only refuse, so the entry shows the
  /// guidance instead of issuing a doomed request. A capability read that
  /// answers typed, or has no envelope at all, NEVER becomes
  /// "unavailable" - the face's own typed state is then the answer.
  Future<void> _refresh() async {
    await _capabilities.refresh();
    if (!mounted) return;
    if (_capabilities.phase == CapabilitiesPhase.ready &&
        !_capabilities.usable(_moduleId)) {
      return;
    }
    await _store.refresh();
    if (!mounted || _store.phase != MediaBrowsePhase.ready) return;
    try {
      final libs = await widget.client.mediaLibraries();
      if (mounted) setState(() => _libraries = libs);
    } on Exception {
      // The aggregation is up but the library list failed: the home
      // sections stay, the library section shows the typed refusal below.
      if (mounted) setState(() => _libraries = const []);
    }
  }

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: Text(l10n.mediaTitle)),
      body: ListenableBuilder(
        listenable: _faces,
        builder: (context, _) => _body(context),
      ),
    );
  }

  Widget _body(BuildContext context) {
    switch (_capabilities.phase) {
      case CapabilitiesPhase.loading:
        return const Center(child: CircularProgressIndicator());
      case CapabilitiesPhase.refused:
        // The deployment ANSWERED about its own modules: its words, here.
        return Padding(
          padding: const EdgeInsets.all(16),
          child: Text(formatRefusal(l10n.errorPrefix,
              _capabilities.error!.code.name, _capabilities.error!.message)),
        );
      case CapabilitiesPhase.unreachable:
        return Center(child: Text(l10n.connectionFailed));
      case CapabilitiesPhase.ready:
        if (!_capabilities.usable(_moduleId)) {
          return IntegrationUnavailableCard(
            capabilities: _capabilities,
            moduleId: _moduleId,
            backendName: 'Jellyfin',
            onCheckAgain: () => unawaited(_refresh()),
          );
        }
    }
    return switch (_store.phase) {
      MediaBrowsePhase.loading =>
        const Center(child: CircularProgressIndicator()),
      MediaBrowsePhase.empty => Center(child: Text(l10n.mediaEmpty)),
      MediaBrowsePhase.unreachable => Center(
          child: Text(l10n.connectionFailed),
        ),
      MediaBrowsePhase.refused => Padding(
          padding: const EdgeInsets.all(16),
          child: Text(formatRefusal(
              l10n.errorPrefix, _store.error!.code.name, _store.error!.message)),
        ),
      MediaBrowsePhase.ready => _home(context),
    };
  }

  Widget _home(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    final home = _store.home!;
    return ListView(
      padding: const EdgeInsets.symmetric(vertical: 8),
      children: [
        if (home.resume.isNotEmpty)
          _section(l10n.mediaSectionResume, home.resume),
        if (home.latest.isNotEmpty)
          _section(l10n.mediaSectionLatest, home.latest),
        if (_libraries.isNotEmpty) ...[
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
            child: Text(l10n.mediaSectionLibraries,
                style: Theme.of(context).textTheme.titleMedium),
          ),
          for (final lib in _libraries)
            ListTile(
              leading: Icon(_libraryIcon(lib.collectionType)),
              title: Text(lib.name),
              subtitle: lib.drift?.isEmpty ?? true
                  ? Text(lib.collectionType)
                  : Text('${lib.collectionType} · drift: ${lib.drift}'),
              onTap: () => _openLibrary(lib),
            ),
        ],
      ],
    );
  }

  IconData _libraryIcon(String collectionType) => switch (collectionType) {
        'movies' => Icons.movie_outlined,
        'tvshows' => Icons.live_tv_outlined,
        'music' => Icons.music_note_outlined,
        _ => Icons.video_library_outlined,
      };

  Widget _section(String title, List<gen.MediaItemView> items) => Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          Padding(
            padding: const EdgeInsets.fromLTRB(16, 16, 16, 8),
            child: Text(title, style: Theme.of(context).textTheme.titleMedium),
          ),
          SizedBox(
            height: 200,
            child: ListView.separated(
              scrollDirection: Axis.horizontal,
              padding: const EdgeInsets.symmetric(horizontal: 16),
              itemCount: items.length,
              separatorBuilder: (_, _) => const SizedBox(width: 8),
              itemBuilder: (context, index) =>
                  _PosterCard(store: _store, item: items[index],
                      onOpen: () => _openItem(items[index])),
            ),
          ),
        ],
      );

  Future<void> _openItem(gen.MediaItemView item) async {
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => MediaItemDetailScreen(
        client: widget.client,
        itemId: item.id,
        playerBinding: widget.playerBinding,
      ),
    ));
  }

  Future<void> _openLibrary(gen.MediaLibraryView lib) async {
    await Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => MediaItemsScreen.library(
        client: widget.client,
        library: lib,
        playerBinding: widget.playerBinding,
      ),
    ));
  }
}

/// One poster card: the server's facts (name + year) and its ticket
/// render when one exists. A render failure is a typed placeholder.
class _PosterCard extends StatefulWidget {
  const _PosterCard({
    required this.store,
    required this.item,
    required this.onOpen,
  });

  final MediaHomeStore store;
  final gen.MediaItemView item;
  final VoidCallback onOpen;

  @override
  State<_PosterCard> createState() => _PosterCardState();
}

class _PosterCardState extends State<_PosterCard> {
  late final Future<Uint8List?> _bytes;

  @override
  void initState() {
    super.initState();
    _bytes = widget.store.imageBytes(widget.item.posterUrl);
  }

  @override
  Widget build(BuildContext context) {
    final item = widget.item;
    return InkWell(
      onTap: widget.onOpen,
      child: SizedBox(
        width: 120,
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Expanded(
              child: FutureBuilder<Uint8List?>(
                future: _bytes,
                builder: (context, snapshot) {
                  if (snapshot.hasData) {
                    return ClipRRect(
                      borderRadius: BorderRadius.circular(6),
                      child: Image.memory(snapshot.data!,
                          fit: BoxFit.cover, width: double.infinity),
                    );
                  }
                  return ClipRRect(
                    borderRadius: BorderRadius.circular(NasloRadius.sm),
                    // 占位底色跟随主题(旧写法 0xFF333333 在浅色主题下
                    // 是一块与界面无关的深灰)。
                    child: ColoredBox(
                      color: Theme.of(context).colorScheme.surfaceContainerHighest,
                      child: const Center(
                          child: Icon(Icons.movie_outlined, size: 32)),
                    ),
                  );
                },
              ),
            ),
            const SizedBox(height: 4),
            Text(
              item.name,
              maxLines: 1,
              overflow: TextOverflow.ellipsis,
              style: Theme.of(context).textTheme.bodySmall,
            ),
            if (item.year != null)
              Text('${item.year}',
                  style: Theme.of(context).textTheme.bodySmall),
          ],
        ),
      ),
    );
  }
}
