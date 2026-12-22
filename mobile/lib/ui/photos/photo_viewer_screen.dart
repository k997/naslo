/*
 * Fullscreen photo viewer (naslo-zq7a): the album/timeline asset list
 * rendered as a swipeable pager with zoom, video playback, and the
 * authorized write verbs the Core actually offers.
 *
 *  - swipe left/right walks the list the caller opened (the server's own
 *    order); pages load their preview render lazily (a 10k-photo album
 *    never prefetches);
 *  - images pinch-zoom/pan (InteractiveViewer; double-tap toggles zoom);
 *  - videos render through video_player on the /video byte leg (session
 *    cookie header, same discipline as the media player);
 *  - favorite rides PUT /assets/{id} (write-after-observe: the answer is
 *    the updated asset, never the request);
 *  - trash rides DELETE /assets (回收站, never a permanent delete) with
 *    an explicit confirmation;
 *  - "save original" streams the /original leg into the per-instance
 *    DOWNLOADS directory and hands the completed file to the system
 *    share sheet (the native bridge exposes only completed downloads);
 *  - every failure state is typed and visible (verbatim server refusal,
 *    unreachable, missing asset).
 */
import 'dart:async';
import 'dart:io';
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart' show MethodChannel;
import 'package:nasd_api/api.dart' as gen;
import 'package:video_player/video_player.dart';

import '../../l10n/app_localizations.dart';
import '../../src/api/api_error.dart';
import '../../src/api/nasd_client.dart';
import '../../src/files/incoming_files.dart';
import '../../src/platform/app_directories.dart';
import '../../src/platform/native_files.dart';
import '../../src/nas/nas_registry.dart';
import '../files/files_deps.dart' show formatRefusal, formatTimestamp;

class PhotoViewerScreen extends StatefulWidget {
  const PhotoViewerScreen({
    super.key,
    required this.client,
    required this.instance,
    required this.assetIds,
    required this.initialIndex,
    this.onMutated,
    this.documentsDirResolver = resolveInstanceDocumentsDir,
  });

  final NasdClient client;

  /// The NAS this library belongs to (the per-instance downloads dir).
  final NasInstance instance;

  /// The asset ids in the opened list, in the server's order.
  final List<String> assetIds;
  final int initialIndex;

  /// Per-instance documents-dir resolution (injectable so tests pin the
  /// downloads target with a throwaway dir).
  final DocumentsDirResolver documentsDirResolver;

  /// Called after a server-side mutation (trash) so the caller can
  /// re-read its list.
  final VoidCallback? onMutated;

  @override
  State<PhotoViewerScreen> createState() => _PhotoViewerScreenState();
}

class _PhotoViewerScreenState extends State<PhotoViewerScreen> {
  late final PageController _pages;
  int _index = 0;

  /// Per-asset loaded facts (metadata + favorite) keyed by asset id; a
  /// page loads its own entry lazily.
  final Map<String, _AssetFacts> _facts = {};

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    _index = widget.initialIndex;
    _pages = PageController(initialPage: widget.initialIndex);
  }

  @override
  void dispose() {
    _pages.dispose();
    super.dispose();
  }

  String get _currentId => widget.assetIds[_index];

  void _note(String text) {
    ScaffoldMessenger.of(context)
        .showSnackBar(SnackBar(content: Text(text)));
  }

  Future<void> _toggleFavorite() async {
    final facts = _facts[_currentId];
    if (facts == null || facts.detail == null) return;
    final next = !facts.detail!.isFavorite;
    try {
      // Write-after-observe: the answer is the updated asset.
      final updated = await widget.client.photosAssetUpdate(
        _currentId,
        gen.PhotosAssetUpdate(isFavorite: next),
      );
      if (!mounted) return;
      setState(() => _facts[_currentId] = facts.withDetail(updated));
    } on ApiError catch (e) {
      if (mounted) {
        _note(formatRefusal(l10n.errorPrefix, e.code.name, e.message));
      }
    } on Exception {
      if (mounted) _note(l10n.connectionFailed);
    }
  }

  Future<void> _trash() async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogCtx) => AlertDialog(
        content: Text(l10n.photoTrashConfirm),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogCtx, false),
            child: Text(l10n.cancel),
          ),
          TextButton(
            onPressed: () => Navigator.pop(dialogCtx, true),
            child: Text(l10n.confirm),
          ),
        ],
      ),
    );
    if (confirmed != true) return;
    try {
      // 回收站: a recoverable delete, never a permanent one.
      await widget.client.photosAssetsTrash([_currentId]);
    } on ApiError catch (e) {
      if (mounted) {
        _note(formatRefusal(l10n.errorPrefix, e.code.name, e.message));
      }
      return;
    } on Exception {
      if (mounted) _note(l10n.connectionFailed);
      return;
    }
    if (!mounted) return;
    widget.onMutated?.call();
    // The asset left the list; the viewer closes with it (the list the
    // caller holds is stale by the server's own answer).
    Navigator.of(context).pop();
  }

  Future<void> _saveOriginal() async {
    final facts = _facts[_currentId];
    final name = facts?.detail?.originalFileName ?? _currentId;
    try {
      final documents =
          await widget.documentsDirResolver(widget.instance);
      if (documents == null) {
        if (mounted) _note(l10n.storageUnavailable);
        return;
      }
      final dir = Directory('$documents/downloads');
      await dir.create(recursive: true);
      final dest = File('${dir.path}/$name');
      final res = await widget.client.photosAssetContent(
        _currentId,
        video: facts?.detail?.type == 'VIDEO',
      );
      final sink = dest.openWrite();
      try {
        await for (final chunk in res.stream) {
          sink.add(chunk);
        }
        await sink.flush();
      } finally {
        await sink.close();
      }
      if (!mounted) return;
      _note(l10n.photoSavedOriginal(name));
      // The system share sheet sees ONLY completed downloads (the native
      // bridge enforces the path whitelist).
      await NativeFiles(
        IncomingFiles(),
        channel: const MethodChannel('dev.naslo/files'),
      ).present(dest.path, share: true);
    } on ApiError catch (e) {
      if (mounted) {
        _note(formatRefusal(l10n.errorPrefix, e.code.name, e.message));
      }
    } on Exception {
      if (mounted) _note(l10n.connectionFailed);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      backgroundColor: Colors.black,
      appBar: AppBar(
        backgroundColor: Colors.black,
        foregroundColor: Colors.white,
        title: Text(
          '${_index + 1} / ${widget.assetIds.length}',
          style: const TextStyle(color: Colors.white),
        ),
        actions: [
          IconButton(
            tooltip: l10n.detailFavorite,
            icon: Icon(
              _facts[_currentId]?.detail?.isFavorite ?? false
                  ? Icons.favorite
                  : Icons.favorite_border,
            ),
            onPressed: _toggleFavorite,
          ),
          PopupMenuButton<String>(
            icon: const Icon(Icons.more_vert),
            onSelected: (value) {
              switch (value) {
                case 'save':
                  unawaited(_saveOriginal());
                case 'trash':
                  unawaited(_trash());
              }
            },
            itemBuilder: (_) => [
              PopupMenuItem(value: 'save', child: Text(l10n.photoSaveOriginal)),
              PopupMenuItem(value: 'trash', child: Text(l10n.photoTrashAction)),
            ],
          ),
        ],
      ),
      body: Column(
        children: [
          Expanded(
            child: PageView.builder(
              controller: _pages,
              itemCount: widget.assetIds.length,
              onPageChanged: (value) => setState(() => _index = value),
              itemBuilder: (context, index) => _AssetPage(
                client: widget.client,
                assetId: widget.assetIds[index],
                onFacts: (facts) {
                  _facts[facts.id] = facts;
                  if (mounted) setState(() {});
                },
              ),
            ),
          ),
          _infoBar(),
        ],
      ),
    );
  }

  Widget _infoBar() {
    final facts = _facts[_currentId];
    final detail = facts?.detail;
    final lines = <String>[
      if (detail?.originalFileName?.isNotEmpty ?? false)
        detail!.originalFileName!,
      if (detail?.takenAt?.isNotEmpty ?? false)
        formatTimestamp(detail!.takenAt!),
      if ((detail?.city?.isNotEmpty ?? false) ||
          (detail?.country?.isNotEmpty ?? false))
        [detail!.city ?? '', detail.country ?? ''].join(' ').trim(),
    ];
    return Container(
      width: double.infinity,
      color: Colors.black,
      padding: const EdgeInsets.fromLTRB(16, 8, 16, 12),
      child: lines.isEmpty
          ? const SizedBox(height: 20)
          : Text(
              lines.join(' · '),
              maxLines: 2,
              overflow: TextOverflow.ellipsis,
              style: const TextStyle(color: Colors.white70, fontSize: 13),
            ),
    );
  }
}

/// One viewer page: the asset's facts, its preview render (or its video
/// kernel), and its typed failure states.
class _AssetPage extends StatefulWidget {
  const _AssetPage({
    required this.client,
    required this.assetId,
    required this.onFacts,
  });

  final NasdClient client;
  final String assetId;
  final void Function(_AssetFacts facts) onFacts;

  @override
  State<_AssetPage> createState() => _AssetPageState();
}

class _AssetFacts {
  _AssetFacts({required this.id, this.detail, this.refusal, this.unreachable = false});

  final String id;
  final gen.PhotosAssetView? detail;

  /// The verbatim server refusal / transport failure (never folded into
  /// a placeholder).
  final String? refusal;
  final bool unreachable;

  _AssetFacts withDetail(gen.PhotosAssetView next) =>
      _AssetFacts(id: id, detail: next);
}

class _AssetPageState extends State<_AssetPage> {
  /// Captured once: an async refusal must never reach for a context that
  /// may already be unmounted.
  late final AppLocalizations _l10n = AppLocalizations.of(context)!;

  _AssetFacts? _facts;
  Uint8List? _preview;
  bool _previewFailed = false;
  VideoPlayerController? _video;
  bool _videoFailed = false;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  Future<void> _load() async {
    final gen.PhotosAssetView detail;
    try {
      detail = await widget.client.photosAsset(widget.assetId);
    } on ApiError catch (e) {
      _emit(_AssetFacts(
        id: widget.assetId,
        refusal: formatRefusal(_l10n.errorPrefix, e.code.name, e.message),
      ));
      return;
    } on Exception {
      _emit(_AssetFacts(id: widget.assetId, unreachable: true));
      return;
    }
    _emit(_AssetFacts(id: widget.assetId, detail: detail));
    if (detail.type == 'VIDEO') {
      await _openVideo();
      return;
    }
    try {
      final bytes =
          await widget.client.photosRenderBytes(widget.assetId, size: 'preview');
      if (mounted) setState(() => _preview = bytes);
    } on Exception {
      if (mounted) setState(() => _previewFailed = true);
    }
  }

  Future<void> _openVideo() async {
    // The /video byte leg is session-authenticated: the cookie rides the
    // kernel's own HTTP stack (the media player's exact discipline).
    final uri = widget.client.baseUrl
        .resolve('/api/photos/assets/${Uri.encodeComponent(widget.assetId)}/video');
    final headers = <String, String>{};
    final cookie = widget.client.resourceCookieHeader(uri);
    if (cookie != null) headers['Cookie'] = cookie;
    final controller = VideoPlayerController.networkUrl(uri, httpHeaders: headers);
    try {
      await controller.initialize();
      await controller.play();
    } on Exception {
      // The live kernel instance must not outlive the failed leg
      // (naslo-vf9z). Not awaited: a create()-plane failure leaves the
      // controller's creating future forever pending (video_player
      // 2.11.1 shape) and awaiting dispose() would hang this leg — the
      // event-plane failure (the leak case) still releases properly.
      unawaited(controller.dispose());
      if (mounted) setState(() => _videoFailed = true);
      return;
    }
    if (!mounted) {
      // The page died mid-initialization: nobody else holds the
      // controller (dispose only walks _video) — release it here.
      unawaited(controller.dispose());
      return;
    }
    setState(() => _video = controller);
  }

  void _emit(_AssetFacts facts) {
    if (!mounted) return;
    setState(() => _facts = facts);
    widget.onFacts(facts);
  }

  @override
  void dispose() {
    _video?.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    final facts = _facts;
    if (facts == null) {
      return const Center(
        child: CircularProgressIndicator(color: Colors.white),
      );
    }
    if (facts.refusal != null || facts.unreachable) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Text(
            facts.unreachable ? _l10n.connectionFailed : facts.refusal!,
            textAlign: TextAlign.center,
            style: const TextStyle(color: Colors.white70),
          ),
        ),
      );
    }
    if (facts.detail!.type == 'VIDEO') {
      final video = _video;
      if (video == null) {
        return Center(
          child: _videoFailed
              ? const Icon(Icons.videocam_off_outlined,
                  color: Colors.white54, size: 48)
              : const CircularProgressIndicator(color: Colors.white),
        );
      }
      return GestureDetector(
        behavior: HitTestBehavior.opaque,
        onTap: () {
          if (video.value.isPlaying) {
            video.pause();
          } else {
            video.play();
          }
          setState(() {});
        },
        child: Center(
          child: AspectRatio(
            aspectRatio: video.value.aspectRatio,
            child: Stack(
              alignment: Alignment.bottomCenter,
              children: [
                VideoPlayer(video),
                if (!video.value.isPlaying)
                  const Padding(
                    padding: EdgeInsets.only(bottom: 12),
                    child: Icon(Icons.play_circle_outline,
                        color: Colors.white70, size: 48),
                  ),
              ],
            ),
          ),
        ),
      );
    }
    if (_preview == null) {
      return Center(
        child: _previewFailed
            ? const Icon(Icons.image_not_supported_outlined,
                color: Colors.white54, size: 48)
            : const CircularProgressIndicator(color: Colors.white),
      );
    }
    return InteractiveViewer(
      minScale: 1,
      maxScale: 4,
      child: Center(
        child: Image.memory(
          _preview!,
          fit: BoxFit.contain,
          errorBuilder: (_, _, _) => const Icon(Icons.broken_image_outlined,
              color: Colors.white54, size: 48),
        ),
      ),
    );
  }
}
