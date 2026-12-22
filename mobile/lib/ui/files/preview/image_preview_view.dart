/*
 * 图片预览画廊(naslo-sykx):同目录图片左右切换 + 缩放。
 *
 * 纪律(与 photos 查看器同款交互基元,不引第二套图片管线):
 *  - 每页懒加载自己的字节(翻到才取;禁止进入预览时批量下载整个目录);
 *  - 解码按显示尺寸降采样(cacheWidth),内存与屏绑定;
 *  - InteractiveViewer 承担缩放/拖动,双击缩放切换;
 *  - 加载/失败/重试逐态呈现;typed 拒绝(嗅探不符 422 / 超预算 413)
 *    逐字渲染,绝不占位图冒充。
 */
import 'dart:typed_data';

import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../../l10n/app_localizations.dart';
import '../../../src/api/api_error.dart';
import '../../../src/api/nasd_client.dart';
import '../../files/files_deps.dart' show formatRefusal;

class ImagePreviewGallery extends StatefulWidget {
  const ImagePreviewGallery({
    super.key,
    required this.client,
    required this.rootId,
    required this.dirWire,
    required this.images,
    required this.initialIndex,
    this.onIndexChanged,
  });

  final NasdClient client;
  final String rootId;

  /// The directory's wire path (root-relative): entry name is NOT the
  /// wire path outside the root directory.
  final String dirWire;

  /// The directory's image entries, in listing order.
  final List<gen.FileEntry> images;
  final int initialIndex;
  final ValueChanged<int>? onIndexChanged;

  @override
  State<ImagePreviewGallery> createState() => _ImagePreviewGalleryState();
}

class _ImagePreviewGalleryState extends State<ImagePreviewGallery> {
  late final PageController _pages =
      PageController(initialPage: widget.initialIndex);
  late int _index = widget.initialIndex;

  @override
  void dispose() {
    _pages.dispose();
    super.dispose();
  }

  @override
  Widget build(BuildContext context) {
    return Column(
      children: [
        Expanded(
          child: PageView.builder(
            controller: _pages,
            itemCount: widget.images.length,
            onPageChanged: (index) {
              setState(() => _index = index);
              widget.onIndexChanged?.call(index);
            },
            itemBuilder: (context, index) => _ImagePage(
              client: widget.client,
              rootId: widget.rootId,
              wirePath: widget.dirWire.isEmpty
                  ? widget.images[index].name
                  : '${widget.dirWire}/${widget.images[index].name}',
              entry: widget.images[index],
            ),
          ),
        ),
        SafeArea(
          top: false,
          child: Padding(
            padding: const EdgeInsets.only(bottom: 8),
            child: Text(
              '${_index + 1} / ${widget.images.length}',
              style: Theme.of(context).textTheme.bodySmall,
            ),
          ),
        ),
      ],
    );
  }
}

class _ImagePage extends StatefulWidget {
  const _ImagePage({
    required this.client,
    required this.rootId,
    required this.wirePath,
    required this.entry,
  });

  final NasdClient client;
  final String rootId;

  /// 完整 wire 路径(目录 + 文件名)。
  final String wirePath;
  final gen.FileEntry entry;

  @override
  State<_ImagePage> createState() => _ImagePageState();
}

class _ImagePageState extends State<_ImagePage> {
  late final AppLocalizations _l10n = AppLocalizations.of(context)!;

  Uint8List? _bytes;
  String? _refusal;
  bool _loading = true;
  final TransformationController _zoom = TransformationController();
  TapDownDetails? _lastDoubleTapDown;

  @override
  void initState() {
    super.initState();
    _load();
  }

  @override
  void dispose() {
    _zoom.dispose();
    super.dispose();
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _refusal = null;
    });
    try {
      // token 是观察不是授权:列表条目可能来自陈旧快照(离线回退/持久
      // 目录),先 stat 刷新;漂移 typed 410 按详情面同款无 token 重plan
      // 一次(重试按钮也由此拿到新鲜 token,不再重试死 token)。
      var token = widget.entry.objectToken;
      try {
        final stat = await widget.client.filesStat(
          rootId: widget.rootId,
          path: widget.wirePath,
          objectToken: token,
        );
        token = stat.objectToken;
      } on ApiError catch (e) {
        if (e.status != 410) rethrow;
        final stat = await widget.client.filesStat(
          rootId: widget.rootId,
          path: widget.entry.name,
        );
        token = stat.objectToken;
      }
      final bytes = await widget.client.filesPreviewBytes(
        gen.FilesPreviewRequest(
          rootId: widget.rootId,
          path: widget.wirePath,
          objectToken: token,
        ),
      );
      if (mounted) setState(() => _bytes = bytes);
    } on ApiError catch (e) {
      if (mounted) {
        setState(() {
          _refusal = formatRefusal(
            _l10n.errorPrefix,
            e.code.name,
            e.message,
          );
        });
      }
    } on Exception {
      if (mounted) setState(() => _refusal = _l10n.connectionFailed);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  void _toggleZoom() {
    final zoomed = _zoom.value != Matrix4.identity();
    if (zoomed) {
      _zoom.value = Matrix4.identity();
      return;
    }
    const scale = 2.5;
    final position = _lastDoubleTapDown?.localPosition;
    if (position == null) {
      _zoom.value = Matrix4.identity()..scaleByDouble(scale, scale, 1, 1);
      return;
    }
    _zoom.value = Matrix4.identity()
      ..translateByDouble(
        -position.dx * (scale - 1),
        -position.dy * (scale - 1),
        0,
        1,
      )
      ..scaleByDouble(scale, scale, 1, 1);
  }

  @override
  Widget build(BuildContext context) {
    if (_loading) {
      return const Center(child: CircularProgressIndicator(color: Colors.white));
    }
    final bytes = _bytes;
    if (bytes == null) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(
                _refusal ?? _l10n.previewImageFailed,
                textAlign: TextAlign.center,
                style: const TextStyle(color: Colors.white70),
              ),
              const SizedBox(height: 8),
              TextButton(
                onPressed: _load,
                child: Text(_l10n.retryAction),
              ),
            ],
          ),
        ),
      );
    }
    final dpr = MediaQuery.devicePixelRatioOf(context);
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onDoubleTapDown: (details) => _lastDoubleTapDown = details,
      onDoubleTap: _toggleZoom,
      child: InteractiveViewer(
        transformationController: _zoom,
        maxScale: 5,
        child: Center(
          child: Image.memory(
            bytes,
            fit: BoxFit.contain,
            // 按显示尺寸降采样解码:内存与屏绑定,不按原图像素分配。
            cacheWidth: (dpr * MediaQuery.sizeOf(context).width).round(),
            errorBuilder: (_, _, _) => const Icon(
              Icons.broken_image_outlined,
              color: Colors.white54,
              size: 48,
            ),
          ),
        ),
      ),
    );
  }
}
