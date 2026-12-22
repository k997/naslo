/*
 * Server photo library (Phase 4, naslo-3wkv; viewer + albums naslo-zq7a):
 * two tabs over the contentd /api/photos face - the timeline (month
 * buckets -> asset grid) and the albums (album list -> album grid), both
 * opening the same fullscreen viewer.
 *
 * Every failure state is typed and visible: a library refusal renders the
 * server's answer verbatim (formatRefusal), an unreachable server says
 * connection failed, an empty library is the honest empty. Bucket-level
 * failures render on the grid area WITHOUT wiping the overview - the
 * facts the server answered stay answered.
 *
 * The album face walks the server's REAL contract: there is no
 * album-assets route, so an album's assets come from the timeline face
 * with the albumId filter (PhotosAlbumsStore). Nothing is invented.
 */
import 'dart:async';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import '../../l10n/app_localizations.dart';
import '../../src/api/api_error.dart';
import '../../src/api/nasd_client.dart';
import '../../src/apps/capabilities_store.dart';
import '../../src/nas/nas_registry.dart';
import '../../src/photos/photos_albums_store.dart';
import '../../src/photos/photos_library_store.dart';
import '../apps/integration_unavailable.dart';
import '../files/files_deps.dart' show formatRefusal;
import 'photo_viewer_screen.dart';

class PhotoLibraryScreen extends StatefulWidget {
  const PhotoLibraryScreen({
    super.key,
    required this.client,
    required this.instance,
  });

  final NasdClient client;

  /// The NAS this library belongs to (the viewer's per-instance
  /// downloads directory).
  final NasInstance instance;

  @override
  State<PhotoLibraryScreen> createState() => _PhotoLibraryScreenState();
}

class _PhotoLibraryScreenState extends State<PhotoLibraryScreen> {
  /// The module this face rides (capabilities.go wire vocabulary).
  static const String _moduleId = 'photos';

  late final PhotosLibraryStore _timeline;
  late final PhotosAlbumsStore _albums;
  late final CapabilitiesStore _capabilities;
  bool _albumsLoaded = false;

  /// Built once: a fresh merge per rebuild would re-subscribe the builder
  /// on every frame.
  late final Listenable _sources;

  @override
  void initState() {
    super.initState();
    _timeline = PhotosLibraryStore(client: widget.client);
    _albums = PhotosAlbumsStore(client: widget.client);
    _capabilities = CapabilitiesStore(client: widget.client);
    _sources = Listenable.merge([_timeline, _albums, _capabilities]);
    unawaited(_refresh());
  }

  @override
  void dispose() {
    _timeline.dispose();
    _albums.dispose();
    _capabilities.dispose();
    super.dispose();
  }

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  /// Reads the module facts FIRST: when the Immich integration is not
  /// registered the faces would only refuse, so the entry shows the
  /// guidance instead of issuing a doomed request. A capability read that
  /// answers typed, or has no envelope at all, NEVER becomes
  /// "unavailable" - the faces' own typed states are then the answer.
  Future<void> _refresh() async {
    await _capabilities.refresh();
    if (!mounted) return;
    if (_capabilities.phase == CapabilitiesPhase.ready &&
        !_capabilities.usable(_moduleId)) {
      return;
    }
    // A retry that found the integration re-reads both faces: the album
    // face is re-armed and still loads behind the timeline (a failure
    // there never blocks the timeline).
    _albumsLoaded = false;
    await _timeline.refresh();
    await _ensureAlbums();
  }

  Future<void> _ensureAlbums() async {
    if (_albumsLoaded) return;
    _albumsLoaded = true;
    await _albums.refresh();
  }

  void _openViewer(List<String> assetIds, int index) {
    Navigator.of(context).push(MaterialPageRoute(
      builder: (_) => PhotoViewerScreen(
        client: widget.client,
        instance: widget.instance,
        assetIds: assetIds,
        initialIndex: index,
        onMutated: () {
          // A trash (or any server-side mutation) invalidates both faces;
          // each re-reads its own facts on the next visit.
          _albumsLoaded = false;
          unawaited(_timeline.refresh());
        },
      ),
    ));
  }

  @override
  Widget build(BuildContext context) {
    // The controller stays OUTSIDE the listener (a rebuild must not reset
    // the selected tab); the whole scaffold listens, because the module
    // facts decide both the app bar's tabs and the body.
    return DefaultTabController(
      length: 2,
      child: ListenableBuilder(
        listenable: _sources,
        builder: (context, _) => _body(context),
      ),
    );
  }

  Widget _body(BuildContext context) {
    // With the integration absent there is nothing for the tabs to switch
    // between: the entry is the guidance, not two dead faces.
    final blocked = _capabilities.phase == CapabilitiesPhase.ready &&
        !_capabilities.usable(_moduleId);
    return Scaffold(
      appBar: AppBar(
        title: Text(l10n.photosTitle),
        bottom: blocked
            ? null
            : TabBar(
                tabs: [
                  Tab(text: l10n.photosTabTimeline),
                  Tab(text: l10n.photosTabAlbums),
                ],
              ),
      ),
      body: _faces(context, blocked),
    );
  }

  Widget _faces(BuildContext context, bool blocked) {
    if (blocked) {
      return IntegrationUnavailableCard(
        capabilities: _capabilities,
        moduleId: _moduleId,
        backendName: 'Immich',
        onCheckAgain: () => unawaited(_refresh()),
      );
    }
    switch (_capabilities.phase) {
      case CapabilitiesPhase.loading:
        return const Center(child: CircularProgressIndicator());
      case CapabilitiesPhase.refused:
        // The deployment ANSWERED about its own modules: its words, here.
        return Padding(
          padding: const EdgeInsets.all(16),
          child: Text(formatRefusal(
              l10n.errorPrefix,
              _capabilities.error!.code.name,
              _capabilities.error!.message)),
        );
      case CapabilitiesPhase.unreachable:
        return Center(child: Text(l10n.connectionFailed));
      case CapabilitiesPhase.ready:
        break;
    }
    return TabBarView(
      children: [
        _timelineTab(),
        _albumsTab(),
      ],
    );
  }

  Widget _timelineTab() => ListenableBuilder(
        listenable: _timeline,
        builder: (context, _) => switch (_timeline.phase) {
          PhotosLibraryPhase.loading =>
            const Center(child: CircularProgressIndicator()),
          PhotosLibraryPhase.empty => Center(child: Text(l10n.empty)),
          PhotosLibraryPhase.unreachable =>
            Center(child: Text(l10n.connectionFailed)),
          PhotosLibraryPhase.refused => Padding(
              padding: const EdgeInsets.all(16),
              child: Text(
                formatRefusal(l10n.errorPrefix, _timeline.error!.code.name,
                    _timeline.error!.message),
              ),
            ),
          PhotosLibraryPhase.ready => Column(
              children: [
                SizedBox(
                  height: 48,
                  child: ListView(
                    scrollDirection: Axis.horizontal,
                    padding: const EdgeInsets.symmetric(horizontal: 8),
                    children: [
                      for (final bucket in _timeline.buckets)
                        Padding(
                          padding: const EdgeInsets.symmetric(horizontal: 4),
                          child: ChoiceChip(
                            label: Text(
                                '${bucket.timeBucket} (${bucket.count})'),
                            selected:
                                _timeline.selectedBucket == bucket.timeBucket,
                            onSelected: (_) =>
                                unawaited(_timeline.select(bucket.timeBucket)),
                          ),
                        ),
                    ],
                  ),
                ),
                Expanded(
                  child: _grid(
                    error: _timeline.bucketError,
                    unreachable: _timeline.bucketUnreachable,
                    loading: _timeline.loadingBucket,
                    assetIds: [for (final a in _timeline.assets) a.id],
                    emptyLabel: l10n.photosEmpty,
                  ),
                ),
              ],
            ),
        },
      );

  Widget _albumsTab() => ListenableBuilder(
        listenable: _albums,
        builder: (context, _) {
          final open = _albums.openAlbum;
          if (open != null) {
            return Column(
              children: [
                ListTile(
                  leading: const Icon(Icons.arrow_back),
                  title: Text(open.name),
                  subtitle: Text(l10n.photosAlbumCount(open.assetCount)),
                  onTap: _albums.closeAlbum,
                ),
                Expanded(
                  child: _grid(
                    error: _albums.albumError,
                    unreachable: _albums.albumUnreachable,
                    loading: _albums.loadingAlbum,
                    assetIds: [for (final a in _albums.assets) a.id],
                    emptyLabel: l10n.photosEmpty,
                  ),
                ),
              ],
            );
          }
          return switch (_albums.phase) {
            PhotosAlbumsPhase.loading =>
              const Center(child: CircularProgressIndicator()),
            PhotosAlbumsPhase.empty => Center(child: Text(l10n.photosNoAlbums)),
            PhotosAlbumsPhase.unreachable =>
              Center(child: Text(l10n.connectionFailed)),
            PhotosAlbumsPhase.refused => Padding(
                padding: const EdgeInsets.all(16),
                child: Text(
                  formatRefusal(l10n.errorPrefix, _albums.error!.code.name,
                      _albums.error!.message),
                ),
              ),
            PhotosAlbumsPhase.ready => ListView(
                children: [
                  for (final album in _albums.albums)
                    ListTile(
                      leading: const Icon(Icons.photo_album_outlined),
                      title: Text(album.name),
                      subtitle: Text(l10n.photosAlbumCount(album.assetCount)),
                      trailing: album.shared
                          ? Chip(label: Text(l10n.photosAlbumShared))
                          : null,
                      onTap: () => unawaited(_albums.open(album)),
                    ),
                ],
              ),
          };
        },
      );

  Widget _grid({
    required ApiError? error,
    required bool unreachable,
    required bool loading,
    required List<String> assetIds,
    required String emptyLabel,
  }) {
    if (error != null) {
      return Padding(
        padding: const EdgeInsets.all(16),
        child:
            Text(formatRefusal(l10n.errorPrefix, error.code.name, error.message)),
      );
    }
    if (unreachable) return Center(child: Text(l10n.connectionFailed));
    if (loading) return const Center(child: CircularProgressIndicator());
    if (assetIds.isEmpty) return Center(child: Text(emptyLabel));
    return GridView.builder(
      padding: const EdgeInsets.all(8),
      gridDelegate: const SliverGridDelegateWithFixedCrossAxisCount(
        crossAxisCount: 3,
        crossAxisSpacing: 4,
        mainAxisSpacing: 4,
      ),
      itemCount: assetIds.length,
      itemBuilder: (context, index) => _AssetCell(
        client: widget.client,
        store: _timeline,
        assetId: assetIds[index],
        onOpen: () => _openViewer(assetIds, index),
      ),
    );
  }
}

class _AssetCell extends StatefulWidget {
  const _AssetCell({
    required this.client,
    required this.store,
    required this.assetId,
    required this.onOpen,
  });

  final NasdClient client;
  final PhotosLibraryStore store;
  final String assetId;
  final VoidCallback onOpen;

  @override
  State<_AssetCell> createState() => _AssetCellState();
}

class _AssetCellState extends State<_AssetCell> {
  /// One fetch per cell state; rebuilds reuse the store cache instead of
  /// re-hitting the wire for identical bytes.
  late Future<Uint8List?> _bytes;

  @override
  void initState() {
    super.initState();
    _bytes = _load();
  }

  Future<Uint8List?> _load() async {
    final url =
        '/api/photos/assets/${Uri.encodeComponent(widget.assetId)}/thumbnail';
    final cached = widget.store.cachedRender(url);
    if (cached != null) return cached;
    final bytes = await widget.client.photosRenderBytes(widget.assetId);
    widget.store.cacheRender(url, bytes);
    return bytes;
  }

  @override
  Widget build(BuildContext context) {
    return InkWell(
      onTap: widget.onOpen,
      child: FutureBuilder<Uint8List?>(
        future: _bytes,
        builder: (context, snapshot) {
          if (snapshot.hasError) {
            return ColoredBox(
              // 破图占位跟随主题(旧写法 0xFF444444 在浅色主题下过暗)。
              color: Theme.of(context).colorScheme.surfaceContainerHighest,
              child: const Icon(Icons.broken_image_outlined),
            );
          }
          if (!snapshot.hasData) {
            return ColoredBox(
              // 加载占位跟随主题(旧写法 0xFF333333 在浅色主题下过暗)。
              color: Theme.of(context).colorScheme.surfaceContainerHighest,
              child: const Center(
                child: SizedBox(
                  width: 16,
                  height: 16,
                  child: CircularProgressIndicator(strokeWidth: 2),
                ),
              ),
            );
          }
          return Image.memory(
            snapshot.data!,
            fit: BoxFit.cover,
            errorBuilder: (_, _, _) =>
                const Icon(Icons.broken_image_outlined),
          );
        },
      ),
    );
  }
}
