/*
 * Files browse screen (naslo-0t4.5.4, A2): directory listing over the
 * generated files/list face.
 *
 * Wire discipline pinned here:
 *  - the cursor is a server-signed OPAQUE string echoed back VERBATIM;
 *    page assembly is the caller's job (append strictly after).
 *  - ANY 410 answer (RESCAN_REQUIRED / OBJECT_TOKEN_EXPIRED / OBJECT_GONE
 *    / OBJECT_DRIFTED) invalidates local page state: drop the pages and
 *    re-list from the head, once per interaction; if it repeats, the
 *    server's answer is rendered verbatim (never stitched pages).
 *  - typed refusals render verbatim (formatRefusal); a transport failure
 *    ("no envelope at all") is NOT reshaped - it is the offline fallback
 *    trigger: the cached listing snapshot renders under an explicit stale
 *    banner (capturedAt shown), never presented as fresh.
 *  - every successful page is snapshotted to the offline store
 *    (browsed-metadata retention).
 */
import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../../src/api/api_error.dart';
import '../../src/files/file_kind.dart';
import '../../src/files/files_wire.dart';
import '../../src/files/incoming_files.dart';
import '../../src/files/upload_resume_store.dart';
import '../../src/files/offline_store.dart';
import '../../src/files/upload_engine.dart';
import 'file_detail_sheet.dart';
import 'files_deps.dart';
import 'offline_screen.dart';
import 'preview/file_preview_screen.dart';
import 'transfers_sheet.dart';
import 'upload_sheet.dart';

/// Page size for directory walks: the server default (100, capped 500;
/// internal/api/files.go). Over-cap is a typed 422 - never clamped here.
const int kFilesPageSize = 100;

class FilesScreen extends StatefulWidget {
  const FilesScreen({
    super.key,
    required this.deps,
    this.initialDisplayPath = '/',
  });

  final FilesDependencies deps;
  final String initialDisplayPath;

  @override
  State<FilesScreen> createState() => _FilesScreenState();
}

/// One directory listing page set (accumulated cursor walk).
class _DirState {
  List<gen.FileEntry> entries = [];
  String? cursor;
  bool complete = false;
  bool loading = false;
  bool loadingMore = false;

  /// Verbatim refusal text (server answered); wins over the snapshot.
  String? error;

  /// The offline snapshot being rendered (transport failed; nothing
  /// fabricated - every row below is explicitly stale data).
  OfflineListing? offlineSnapshot;
}

class _FilesScreenState extends State<FilesScreen> {
  late final String _displayPath = widget.initialDisplayPath;
  final _DirState _dir = _DirState();
  bool _rescannedThisInteraction = false;

  FilesDependencies get deps => widget.deps;
  AppLocalizations get l10n => AppLocalizations.of(context)!;

  String get _wirePath => FilesWire.displayToWirePath(_displayPath);

  @override
  void initState() {
    super.initState();
    _reload(allowOfflineFallback: true);
    deps.incoming.addListener(_consumeIncoming);
    _consumeIncoming();
  }

  /// Share-to-NAS / camera seam: a delivered file opens the upload sheet
  /// with this directory as the destination.
  bool _uploadOpen = false;

  @override
  void dispose() {
    deps.incoming.removeListener(_consumeIncoming);
    super.dispose();
  }

  void _consumeIncoming() {
    if (deps.incoming.failure != null && mounted) {
      final failure = deps.incoming.failure!;
      deps.incoming.failure = null;
      WidgetsBinding.instance.addPostFrameCallback((_) {
        if (mounted) {
          ScaffoldMessenger.of(
            context,
          ).showSnackBar(SnackBar(content: Text(failure)));
        }
      });
    }
    if (_uploadOpen || deps.incoming.pending.isEmpty) return;
    _uploadOpen = true;
    // listener 可能在任意相位被通知(平台分享绑定/测试投递),而
    // addPostFrameCallback 不主动调度帧——纯事件驱动的投递在无帧待渲染时
    // 回调永不执行(实测:tab 化后投递发生在帧外,Sheet 永不弹出)。显式
    // 调度一帧保证回调落地。
    WidgetsBinding.instance
      ..addPostFrameCallback((_) {
        if (!mounted ||
            ModalRoute.of(context)?.isCurrent != true ||
            deps.incoming.pending.isEmpty) {
          _uploadOpen = false;
          return;
        }
        final file = deps.incoming.take();
        _openUploadSheet(file).whenComplete(() {
          _uploadOpen = false;
          _consumeIncoming();
        });
      })
      ..scheduleFrame();
  }

  Future<void> _reload({required bool allowOfflineFallback}) async {
    setState(() {
      _dir
        ..entries = []
        ..cursor = null
        ..complete = false
        ..error = null
        ..offlineSnapshot = null
        ..loading = true;
      _rescannedThisInteraction = false;
    });
    try {
      final page = await deps.client.filesList(
        rootId: deps.rootId,
        path: _wirePath,
        limit: kFilesPageSize,
      );
      await _applyPage(page, reset: true);
    } on ApiError catch (e) {
      // The 410 family: local page state is invalid by definition - one
      // honest restart from the head, then the answer renders verbatim.
      if (e.status == 410 && !_rescannedThisInteraction) {
        _rescannedThisInteraction = true;
        return _reload(allowOfflineFallback: false);
      }
      if (!mounted) return;
      setState(() {
        _dir
          ..loading = false
          ..error = formatRefusal(l10n.errorPrefix, e.code.name, e.message);
      });
    } on Exception {
      // Transport failure: not a server answer. The offline fallback is
      // the cached snapshot EXPLICITLY labelled stale - or the typed
      // connection error when nothing was ever captured.
      if (!mounted) return;
      final snap = deps.offline.cachedListing(deps.rootId, _wirePath);
      setState(() {
        _dir.loading = false;
        if (snap != null) {
          _dir.offlineSnapshot = snap;
          _dir.entries = [
            for (final e in snap.entries)
              gen.FileEntry(
                name: e.name,
                isDir: e.isDir,
                size: e.size,
                modTime: e.modTime,
                objectToken: e.objectToken,
              ),
          ];
          _dir.complete = snap.complete;
        } else {
          _dir.error = l10n.connectionFailed;
        }
      });
    }
  }

  Future<void> _loadMore() async {
    if (_dir.cursor == null ||
        _dir.loadingMore ||
        _dir.offlineSnapshot != null) {
      return;
    }
    setState(() => _dir.loadingMore = true);
    try {
      final page = await deps.client.filesList(
        rootId: deps.rootId,
        path: _wirePath,
        limit: kFilesPageSize,
        cursor: _dir.cursor, // verbatim echo; no client-side shape changes
      );
      await _applyPage(page, reset: false);
    } on ApiError catch (e) {
      if (e.status == 410 && !_rescannedThisInteraction) {
        // A continuation the server cannot honor: restart from the head -
        // the only legal path (never stitch pages across generations).
        _rescannedThisInteraction = true;
        return _reload(allowOfflineFallback: false);
      }
      if (!mounted) return;
      setState(() {
        _dir
          ..loadingMore = false
          ..error = formatRefusal(l10n.errorPrefix, e.code.name, e.message);
      });
    } on Exception catch (_) {
      if (!mounted) return;
      setState(() {
        _dir
          ..loadingMore = false
          ..error = l10n.connectionFailed;
      });
    }
  }

  /// Applies one server page AND snapshots it (browsed-metadata
  /// retention). Snapshot failure never masks the listing - the cache is
  /// a courtesy, not the source of truth.
  Future<void> _applyPage(
    gen.FilesListResponse page, {
    required bool reset,
  }) async {
    if (!mounted) return;
    setState(() {
      if (reset) _dir.entries = [];
      _dir.entries.addAll(page.entries);
      _dir.cursor = page.nextCursor;
      _dir.complete = page.complete;
      _dir.loading = false;
      _dir.loadingMore = false;
      _dir.error = null;
      _dir.offlineSnapshot = null;
    });
    try {
      await deps.offline.cacheListing(
        rootId: deps.rootId,
        path: _wirePath,
        complete: page.complete,
        capturedAt: DateTime.now().toUtc().toIso8601String(),
        entries: [for (final e in page.entries) offlineEntryOf(e)],
      );
    } on Exception {
      // cache write failure: browsing still works (see doc comment)
    }
  }

  /// naslo-sykx:进入统一文件预览屏。图片文件带同目录画廊(列表序);
  /// 保存落地时就地刷新列表(预览屏回调,不依赖 pop 回执)。
  Future<void> _openPreview(gen.FileEntry entry) async {
    final capability = classifyFile(entry.name);
    final images = capability.kind == FileKind.image
        ? [
            for (final e in _dir.entries)
              if (!e.isDir && classifyFile(e.name).kind == FileKind.image) e,
          ]
        : const <gen.FileEntry>[];
    await Navigator.of(context).push(
      MaterialPageRoute<void>(
        builder: (_) => FilePreviewScreen(
          deps: deps,
          dirDisplay: _displayPath,
          entry: entry,
          imageSiblings: images,
          initialImageIndex: images.isEmpty
              ? 0
              : images.indexWhere((e) => e.name == entry.name),
          drafts: deps.drafts,
          onServerChange: () => _reload(allowOfflineFallback: false),
        ),
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    final dir = _dir;
    return Scaffold(
      appBar: AppBar(
        // 深路径(如 /storage/emulated/0/DCIM/Camera/…)在 AppBar 里会顶出
        // 溢出条纹并挤掉动作钮;单行省略 + 左侧收缩保持标题栏始终可操作。
        title: Text(
          _displayPath == '/' ? l10n.filesTitle : _displayPath,
          maxLines: 1,
          overflow: TextOverflow.ellipsis,
        ),
        actions: [
          // naslo-tijz write verbs: new folder / new file (synchronous
          // single-object verbs; the entry menu below carries rename and
          // delete).
          IconButton(
            tooltip: l10n.newFolder,
            icon: const Icon(Icons.create_new_folder_outlined),
            onPressed: () => _createDialog(isDir: true),
          ),
          IconButton(
            tooltip: l10n.newFileAction,
            icon: const Icon(Icons.note_add_outlined),
            onPressed: () => _createDialog(isDir: false),
          ),
          IconButton(
            tooltip: l10n.resumeUpload,
            icon: const Icon(Icons.play_arrow),
            onPressed: _resumeUploads,
          ),
          IconButton(
            tooltip: l10n.confirmUpload,
            icon: const Icon(Icons.upload_file),
            onPressed: deps.incoming.actions == null
                ? null
                : () => _selectFile(false),
          ),
          IconButton(
            tooltip: l10n.cameraAction,
            icon: const Icon(Icons.camera_alt_outlined),
            onPressed: deps.incoming.actions == null
                ? null
                : () => _selectFile(true),
          ),
          ListenableBuilder(
            listenable: deps.hub,
            builder: (context, _) => IconButton(
              tooltip: l10n.transfersTitle,
              icon: Badge(
                isLabelVisible: deps.hub.activeCount > 0,
                label: Text('${deps.hub.activeCount}'),
                child: const Icon(Icons.swap_vert),
              ),
              onPressed: () => showTransfersSheet(context, deps),
            ),
          ),
          IconButton(
            tooltip: l10n.offlineTitle,
            icon: const Icon(Icons.offline_pin_outlined),
            onPressed: () {
              Navigator.of(context).push(
                MaterialPageRoute(builder: (_) => OfflineScreen(deps: deps)),
              );
            },
          ),
        ],
      ),
      body: RefreshIndicator(
        onRefresh: () => _reload(allowOfflineFallback: true),
        child: dir.loading
            ? ListView(
                children: [
                  const SizedBox(height: 64),
                  Center(child: Text(l10n.loading)),
                ],
              )
            : _buildList(context, dir),
      ),
    );
  }

  Widget _buildList(BuildContext context, _DirState dir) {
    final children = <Widget>[];
    if (dir.offlineSnapshot != null) {
      children.add(_OfflineBanner(listing: dir.offlineSnapshot!));
    }
    if (dir.error != null) {
      children.add(
        _ErrorBanner(
          text: dir.error!,
          onRetry: () => _reload(allowOfflineFallback: true),
        ),
      );
    }
    if (dir.entries.isEmpty && dir.error == null) {
      children.add(
        Padding(
          padding: const EdgeInsets.all(24),
          child: Center(child: Text(l10n.empty)),
        ),
      );
    }
    for (final e in dir.entries) {
      children.add(
        ListTile(
          leading: Icon(
            e.isDir ? Icons.folder_outlined : Icons.insert_drive_file_outlined,
          ),
          title: Text(e.name),
          subtitle: Text(e.isDir ? l10n.filesTitle : formatBytes(e.size)),
          trailing: dir.offlineSnapshot != null
              ? const Icon(Icons.history, size: 16)
              : null,
          onTap: () async {
            if (e.isDir) {
              final child = _displayPath == '/'
                  ? '/${e.name}'
                  : '$_displayPath/${e.name}';
              Navigator.of(context).push(
                MaterialPageRoute(
                  builder: (_) =>
                      FilesScreen(deps: deps, initialDisplayPath: child),
                ),
              );
            } else {
              // naslo-sykx:可预览文件进统一预览屏;无内置预览的保持
              // 详情面(信息/下载/外部打开)。
              final capability = classifyFile(e.name);
              if (capability.kind == FileKind.other) {
                await showModalBottomSheet<void>(
                  context: context,
                  isScrollControlled: true,
                  builder: (_) => FileDetailSheet(
                    deps: deps,
                    dirDisplay: _displayPath,
                    entry: e,
                  ),
                );
              } else {
                await _openPreview(e);
              }
            }
          },
          // naslo-tijz: rename / delete are real verbs on the same entry -
          // the menu never promises an action the backend refuses.
          onLongPress: () => _entryMenu(e),
        ),
      );
    }
    if (dir.offlineSnapshot == null) {
      if (!dir.complete) {
        children.add(
          Padding(
            padding: const EdgeInsets.symmetric(vertical: 8),
            child: Center(
              child: dir.loadingMore
                  ? const SizedBox(
                      width: 20,
                      height: 20,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : TextButton(
                      onPressed: _loadMore,
                      child: Text(l10n.loadMore),
                    ),
            ),
          ),
        );
      } else if (dir.entries.isNotEmpty) {
        children.add(
          Padding(
            padding: const EdgeInsets.all(16),
            child: Center(
              child: Text(
                l10n.listingComplete,
                style: Theme.of(context).textTheme.bodySmall,
              ),
            ),
          ),
        );
      }
    }
    return ListView(children: children);
  }

  /* --- write plane (naslo-tijz; contract: internal/api/files_write.go) ------
   * Synchronous single-object verbs against the real face. Refusals are
   * the server's verbatim text (never an invented reason), and the
   * listing reloads only after an effect actually landed. */

  String get _dirWire => _wirePath;

  Future<String?> _nameDialog({
    required String title,
    required String label,
    String initial = '',
  }) {
    final controller = TextEditingController(text: initial);
    return showDialog<String>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(title),
        content: TextField(
          controller: controller,
          autofocus: true,
          decoration: InputDecoration(labelText: label),
          onSubmitted: (value) => Navigator.of(context).pop(value.trim()),
        ),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(),
            child: Text(l10n.writeCancel),
          ),
          TextButton(
            onPressed: () => Navigator.of(context).pop(controller.text.trim()),
            child: Text(l10n.writeSubmit),
          ),
        ],
      ),
    );
  }

  void _notify(String text) {
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  }

  /// The wire path of one entry under the current directory.
  String _entryWire(String name) {
    final dir = _dirWire;
    return dir.isEmpty ? name : '$dir/$name';
  }

  Future<void> _createDialog({required bool isDir}) async {
    final name = await _nameDialog(
      title: isDir ? l10n.newFolderAction : l10n.newFileAction,
      label: isDir ? l10n.folderNameLabel : l10n.fileNameLabel,
    );
    if (name == null || name.isEmpty) {
      if (name != null) _notify(l10n.writeEmptyName);
      return;
    }
    final verb = isDir ? l10n.newFolderAction : l10n.newFileAction;
    try {
      if (isDir) {
        await deps.client.filesMkdir(
          rootId: deps.rootId,
          path: _entryWire(name),
        );
      } else {
        await deps.client.filesCreate(
          rootId: deps.rootId,
          path: _entryWire(name),
        );
      }
      _notify(l10n.writeDone(verb));
      await _reload(allowOfflineFallback: false);
    } on Object catch (error) {
      // The server's verbatim refusal text - never an invented reason.
      _notify('$error');
    }
  }

  void _entryMenu(gen.FileEntry entry) {
    showModalBottomSheet<void>(
      context: context,
      builder: (context) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              leading: const Icon(Icons.drive_file_rename_outline),
              title: Text(l10n.renameAction),
              onTap: () {
                Navigator.of(context).pop();
                _renameDialog(entry);
              },
            ),
            ListTile(
              leading: const Icon(Icons.delete_outline),
              title: Text(l10n.deleteAction),
              onTap: () {
                Navigator.of(context).pop();
                _deleteConfirm(entry);
              },
            ),
          ],
        ),
      ),
    );
  }

  Future<void> _renameDialog(gen.FileEntry entry) async {
    final name = await _nameDialog(
      title: l10n.renameAction,
      label: l10n.newNameLabel,
      initial: entry.name,
    );
    if (name == null || name.isEmpty || name == entry.name) return;
    try {
      await deps.client.filesRename(
        rootId: deps.rootId,
        src: _entryWire(entry.name),
        dst: _entryWire(name),
        objectToken: entry.objectToken,
      );
      _notify(l10n.writeDone(l10n.renameAction));
      await _reload(allowOfflineFallback: false);
    } on Object catch (error) {
      _notify('$error');
    }
  }

  Future<void> _deleteConfirm(gen.FileEntry entry) async {
    final ok = await showDialog<bool>(
      context: context,
      builder: (context) => AlertDialog(
        title: Text(l10n.deleteAction),
        content: Text(l10n.deleteConfirmOne(entry.name)),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(context).pop(false),
            child: Text(l10n.writeCancel),
          ),
          TextButton(
            onPressed: () => Navigator.of(context).pop(true),
            child: Text(l10n.deleteAction),
          ),
        ],
      ),
    );
    if (ok != true) return;
    try {
      await deps.client.filesDelete(
        rootId: deps.rootId,
        path: _entryWire(entry.name),
        objectToken: entry.objectToken,
      );
      _notify(l10n.writeDone(l10n.deleteAction));
      await _reload(allowOfflineFallback: false);
    } on Object catch (error) {
      _notify('$error');
    }
  }

  Future<void> _selectFile(bool camera) async {
    try {
      final file = camera
          ? await deps.incoming.actions!.capture()
          : await deps.incoming.actions!.pick();
      if (file != null && mounted) deps.incoming.deliver(file);
    } on Object catch (error) {
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text(error.toString())));
      }
    }
  }

  Future<void> _resumeUploads() async {
    try {
      final anchors = UploadResumeStore(deps.documentsDir).list(deps.rootId);
      if (!mounted) return;
      final anchor = await showModalBottomSheet<UploadResumeAnchor>(
        context: context,
        builder: (context) => SafeArea(
          child: ListView(
            shrinkWrap: true,
            children: anchors.isEmpty
                ? [ListTile(title: Text(l10n.noSavedUploads))]
                : anchors
                      .map(
                        (a) => ListTile(
                          title: Text(a.draft.fileName),
                          subtitle: Text(a.draft.targetDirWire),
                          onTap: () => Navigator.pop(context, a),
                        ),
                      )
                      .toList(),
          ),
        ),
      );
      if (anchor == null || !mounted) return;
      await showModalBottomSheet<void>(
        context: context,
        isScrollControlled: true,
        builder: (_) => UploadSheet(
          deps: deps,
          draft: anchor.draft,
          targetDisplay: FilesWire.wireToDisplayPath(
            anchor.draft.targetDirWire,
          ),
        ),
      );
    } on Object catch (error) {
      if (mounted) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text(error.toString())));
      }
    }
  }

  Future<void> _openUploadSheet(IncomingFile file) async {
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (_) => UploadSheet(
        deps: deps,
        draft: UploadDraft(
          rootId: deps.rootId,
          localPath: file.path,
          fileName: file.displayName,
          targetDirWire: _wirePath,
        ),
        targetDisplay: _displayPath,
      ),
    );
  }
}

class _OfflineBanner extends StatelessWidget {
  const _OfflineBanner({required this.listing});

  final OfflineListing listing;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    return ColoredBox(
      color: Theme.of(context).colorScheme.surfaceContainerHighest,
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Row(
          children: [
            const Icon(Icons.cloud_off, size: 18),
            const SizedBox(width: 8),
            Expanded(
              child: Text(
                l10n.offlineBanner(formatTimestampShort(listing.capturedAt)),
                style: Theme.of(context).textTheme.bodySmall,
              ),
            ),
          ],
        ),
      ),
    );
  }
}

class _ErrorBanner extends StatelessWidget {
  const _ErrorBanner({required this.text, required this.onRetry});

  final String text;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    return Padding(
      padding: const EdgeInsets.all(12),
      child: Column(
        children: [
          Text(
            text,
            style: TextStyle(color: Theme.of(context).colorScheme.error),
          ),
          const SizedBox(height: 8),
          TextButton(onPressed: onRetry, child: Text(l10n.retryAction)),
        ],
      ),
    );
  }
}

/// Local-time short rendering of an ISO timestamp (no intl).
String formatTimestampShort(String iso) {
  final t = DateTime.tryParse(iso);
  if (t == null) return iso;
  final l = t.toLocal();
  String two(int n) => n.toString().padLeft(2, '0');
  return '${l.year}-${two(l.month)}-${two(l.day)} '
      '${two(l.hour)}:${two(l.minute)}';
}
