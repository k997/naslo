/*
 * 统一文件预览屏(naslo-sykx):Files 列表点击可预览文件的唯一入口。
 *
 * 分发:文件能力识别(file_kind)→ 图片画廊 / 文本面板 / PDF 面板 /
 * 媒体面板(naslo-6jv1:loopback 代理生命周期绑定本屏,dispose 关端口);
 * 不可预览的文件根本不进本屏(列表直接走详情面)。
 *
 * 编辑编排(屏持有,面板只呈现):
 *  - 装载走 stat→read 观察链,baseToken 是保存时条件覆盖写的前置条件;
 *  - 草稿:编辑期间防抖落盘(实例目录 editor-drafts/,按 root+path
 *    键控),进屏时发现草稿先恢复并横幅提示;保存成功或用户显式放弃
 *    才释放;应用切后台立即落盘;
 *  - 保存三态(text_save):成功→新版本证据回填、onServerChange 通知
 *    列表刷新;409→冲突对话框(重载远端 / 保留草稿),绝不静默覆盖;
 *    其余失败→内容原样保留;
 *  - 返回守卫:编辑中且有未保存修改时,PopScope 拦截并给出
 *    保存/放弃/继续编辑三选;确认离开后由这里显式 pop。
 */
import 'dart:async';

import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;
import 'package:re_editor/re_editor.dart';

import 'dart:io' show Directory, File;

import '../../../l10n/app_localizations.dart';
import '../../../src/api/api_error.dart';
import '../../../src/files/download_runner.dart';
import '../../../src/files/edit_draft_store.dart';
import '../../../src/files/file_kind.dart';
import '../../../src/files/files_wire.dart';
import '../../../src/files/media_proxy.dart';
import '../../../src/files/preview_content.dart';
import '../../../src/files/text_save.dart';
import '../../../src/files/transfer_hub.dart';
import '../../files/files_deps.dart';
import '../../files/file_detail_sheet.dart';
import 'image_preview_view.dart';
import 'media_preview_view.dart';
import 'pdf_preview_view.dart';
import 'text_preview_view.dart';

class FilePreviewScreen extends StatefulWidget {
  const FilePreviewScreen({
    super.key,
    required this.deps,
    required this.dirDisplay,
    required this.entry,
    required this.imageSiblings,
    required this.initialImageIndex,
    required this.drafts,
    this.onServerChange,
  });

  final FilesDependencies deps;

  /// Display path of the directory the entry was listed in.
  final String dirDisplay;
  final gen.FileEntry entry;

  /// The directory's image files (gallery switching), listing order.
  final List<gen.FileEntry> imageSiblings;
  final int initialImageIndex;

  /// The instance's edit-draft store (composition-owned; the screen only
  /// reads/writes its own key).
  final EditDraftStore drafts;

  /// Fired when a save landed on the server: the LISTING behind this
  /// screen refreshes immediately (the caller owns the list state; a pop
  /// result would be lost on a system-back gesture).
  final VoidCallback? onServerChange;

  @override
  State<FilePreviewScreen> createState() => FilePreviewScreenState();
}

/// 全屏状态:装载中 / 图片 / 文本 / PDF / 媒体 / 失败。
enum _PreviewPhase { loading, image, text, pdf, media, failed }

class _TextSession {
  _TextSession({required this.doc, required this.tier});

  TextDocument doc;
  final TextLoadTier tier;

  /// 编辑器内容源(阅读/编辑共用;切换不丢内容)。
  final CodeLineEditingController controller =
      CodeLineEditingController.fromText('');

  /// 远端基准文本(脏标记的参照;草稿恢复后 controller 内容 != 它)。
  late String remoteText;
}

class FilePreviewScreenState extends State<FilePreviewScreen>
    with WidgetsBindingObserver {
  _PreviewPhase _phase = _PreviewPhase.loading;
  String? _failure;

  /// 图片画廊游标(AppBar 标题随页更新)。
  late int _imageIndex = widget.initialImageIndex;

  _TextSession? _text;
  bool _editing = false;
  bool _saving = false;
  bool _markdownRendered = false;
  String? _pdfPath;

  /// 媒体分支(naslo-6jv1):代理生命周期绑定本屏——dispose 关闭
  /// HttpServer(端口从此不可连,缝测断言);全屏状态由屏持有,据此
  /// 隐藏 AppBar(系统返回先退全屏再退屏)。
  MediaStreamProxy? _mediaProxy;
  final ValueNotifier<bool> _mediaFullscreen = ValueNotifier(false);

  /// 草稿恢复横幅(仅进屏时呈现一次)。
  bool _draftRestored = false;
  Timer? _draftDebounce;

  /// 测试缝:文本会话的编辑器内容与编辑态(渲染层是 re_editor 的自绘
  /// 管线,widget 测试断言内容走控制器,不走像素)。
  @visibleForTesting
  CodeLineEditingController? get debugTextController => _text?.controller;

  /// 测试缝:当前是否处于编辑态。
  @visibleForTesting
  bool get debugEditing => _editing;

  /// 测试缝:当前是否脏(有未保存修改)。
  @visibleForTesting
  bool get debugDirty => _dirty;

  /// 测试缝:媒体分支的 loopback 代理(端口关闭/租约生命周期断言用)。
  @visibleForTesting
  MediaStreamProxy? get debugMediaProxy => _mediaProxy;

  String get _wirePath => FilesWire.joinWirePath(
        FilesWire.displayToWirePath(widget.dirDisplay),
        widget.entry.name,
      );

  FilesDependencies get deps => widget.deps;
  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _load();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _draftDebounce?.cancel();
    _text?.controller.dispose();
    // 代理生命周期绑定本屏:close 后端口不可连(缝测断言的事实)。
    final proxy = _mediaProxy;
    _mediaProxy = null;
    if (proxy != null) unawaited(proxy.close());
    _mediaFullscreen.dispose();
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    if (state == AppLifecycleState.paused ||
        state == AppLifecycleState.hidden) {
      _persistDraftNow();
    }
  }

  Future<void> _load() async {
    final capability = classifyFile(widget.entry.name);
    try {
      switch (capability.kind) {
        case FileKind.image:
          // 不预取:画廊逐页懒加载并逐页呈现失败态(预先验证是双取)。
          if (!mounted) return;
          setState(() => _phase = _PreviewPhase.image);
        case FileKind.markdown || FileKind.text:
          await _loadText();
        case FileKind.pdf:
          final local = await loadPdfCopy(
            client: deps.client,
            rootId: deps.rootId,
            wirePath: _wirePath,
            cacheDir: deps.cacheDir ?? '',
            objectToken: widget.entry.objectToken,
          );
          if (!mounted) return;
          setState(() {
            _pdfPath = local;
            _phase = _PreviewPhase.pdf;
          });
        case FileKind.audio || FileKind.video:
          // 媒体分支:open = stat 先行(新鲜 token + 尺寸)+ 绑定
          // loopback 随机端口;typed 拒绝(404/410/403…)走下方 ApiError
          // 逐字呈现,与文本装载同姿势。
          final proxy = MediaStreamProxy(
            client: deps.client,
            rootId: deps.rootId,
            wirePath: _wirePath,
            contentType: mediaMimeOf(widget.entry.name) ?? 'video/mp4',
            objectToken: widget.entry.objectToken,
          );
          await proxy.open();
          if (!mounted) {
            await proxy.close();
            return;
          }
          setState(() {
            _mediaProxy = proxy;
            _phase = _PreviewPhase.media;
          });
        case FileKind.other:
          if (!mounted) return;
          setState(() => _phase = _PreviewPhase.failed);
      }
    } on FormatException {
      if (!mounted) return;
      setState(() {
        _phase = _PreviewPhase.failed;
        _failure = l10n.previewBinaryBody;
      });
    } on ApiError catch (e) {
      if (!mounted) return;
      setState(() {
        _phase = _PreviewPhase.failed;
        _failure = formatRefusal(l10n.errorPrefix, e.code.name, e.message);
      });
    } on Exception {
      if (!mounted) return;
      setState(() {
        _phase = _PreviewPhase.failed;
        _failure = l10n.connectionFailed;
      });
    }
  }

  Future<void> _loadText() async {
    final tier = textLoadTierFor(widget.entry.size);
    final doc = await loadTextDocument(
      client: deps.client,
      rootId: deps.rootId,
      wirePath: _wirePath,
      objectToken: widget.entry.objectToken,
      tier: tier,
    );
    final session = _TextSession(doc: doc, tier: tier)
      ..remoteText = doc.content;
    session.controller.text = doc.content;
    // 草稿恢复:本地存在未保存编辑(与远端内容不同)才呈现。
    try {
      await widget.drafts.load();
      final draft = widget.drafts.draftFor(deps.rootId, _wirePath);
      if (draft != null) {
        final content = await widget.drafts.readDraft(draft);
        if (content != null && content != doc.content) {
          session.controller.text = content;
          session.doc.baseToken = draft.baseToken;
          _draftRestored = true;
        }
      }
    } on Exception {
      // 草稿层任何失败都不阻断正常预览。
    }
    session.controller.addListener(_onTextChanged);
    if (!mounted) return;
    setState(() {
      _phase = _PreviewPhase.text;
      _text = session;
    });
  }

  bool get _dirty {
    final session = _text;
    if (session == null) return false;
    return session.controller.text != session.remoteText;
  }

  bool get _editable {
    final session = _text;
    if (session == null) return false;
    return session.tier == TextLoadTier.fullEditable;
  }

  bool get _isMarkdown =>
      classifyFile(widget.entry.name).kind == FileKind.markdown;

  void _onTextChanged() {
    if (!_editing) return;
    _draftDebounce?.cancel();
    _draftDebounce = Timer(const Duration(milliseconds: 1500), () {
      _persistDraftNow();
    });
    if (mounted) setState(() {});
  }

  Future<void> _persistDraftNow() async {
    final session = _text;
    if (session == null || !_editing) return;
    if (session.controller.text == session.remoteText) return;
    try {
      await widget.drafts.writeDraft(
        rootId: deps.rootId,
        path: _wirePath,
        fileName: widget.entry.name,
        baseToken: session.doc.baseToken,
        content: session.controller.text,
      );
    } on Exception {
      // 草稿落盘失败不打断编辑(内存里仍在)。
    }
  }

  Future<void> _startEditing() async {
    setState(() => _editing = true);
  }

  /// 取消编辑:确认后复位到远端基准并释放草稿。
  Future<void> _cancelEditing() async {
    final session = _text;
    if (session == null) return;
    if (_dirty) {
      final leave = await _presentUnsavedDialog();
      if (leave != true) return;
    }
    _draftDebounce?.cancel();
    await widget.drafts.release(deps.rootId, _wirePath);
    if (!mounted) return;
    setState(() {
      _editing = false;
      session.controller.text = session.remoteText;
    });
  }

  Future<void> _save() async {
    final session = _text;
    if (session == null || _saving) return;
    setState(() => _saving = true);
    final outcome = await saveTextDocument(
      client: deps.client,
      rootId: deps.rootId,
      wirePath: _wirePath,
      baseToken: session.doc.baseToken,
      content: session.controller.text,
      hadBom: session.doc.hadBom,
      ending: session.doc.lineEnding,
    );
    if (!mounted) return;
    switch (outcome) {
      case TextSaveCommitted(:final result):
        setState(() {
          _saving = false;
          session.doc.baseToken = result.objectToken;
          session.remoteText = session.controller.text;
        });
        _draftDebounce?.cancel();
        await widget.drafts.release(deps.rootId, _wirePath);
        widget.onServerChange?.call();
        if (mounted) {
          ScaffoldMessenger.of(
            context,
          ).showSnackBar(SnackBar(content: Text(l10n.previewSaveDone)));
        }
      case TextSaveConflict():
        setState(() => _saving = false);
        await _presentConflict();
      case TextSaveFailed(:final error):
        setState(() => _saving = false);
        final text = switch (error) {
          ApiError e =>
            formatRefusal(l10n.errorPrefix, e.code.name, e.message),
          _ => l10n.previewSaveFailed,
        };
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text(text)));
    }
  }

  /// 冲突处置:重载远端(丢弃本次编辑)或保留草稿。绝不提供静默覆盖。
  Future<void> _presentConflict() async {
    final choice = await showDialog<String>(
      context: context,
      builder: (dialogCtx) => AlertDialog(
        title: Text(l10n.previewConflictTitle),
        content: Text(l10n.previewConflictMessage),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogCtx).pop('keep'),
            child: Text(l10n.previewConflictKeepDraft),
          ),
          TextButton(
            onPressed: () => Navigator.of(dialogCtx).pop('reload'),
            child: Text(l10n.previewConflictReload),
          ),
        ],
      ),
    );
    if (choice != 'reload' || !mounted) return;
    final session = _text;
    if (session == null) return;
    try {
      final doc = await loadTextDocument(
        client: deps.client,
        rootId: deps.rootId,
        wirePath: _wirePath,
        tier: session.tier,
      );
      await widget.drafts.release(deps.rootId, _wirePath);
      if (!mounted) return;
      setState(() {
        session.doc = doc;
        session.remoteText = doc.content;
        session.controller.text = doc.content;
      });
    } on Exception {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text(l10n.connectionFailed)),
        );
      }
    }
  }

  /// 返回守卫:编辑中且有未保存修改 → 保存/放弃/继续编辑。确认离开后
  /// 由这里显式 pop(PopScope 拦下的返回不会自动出栈)。
  Future<void> _handleBlockedPop() async {
    final session = _text;
    if (session == null) {
      Navigator.of(context).pop();
      return;
    }
    final choice = await showDialog<String>(
      context: context,
      builder: (dialogCtx) => AlertDialog(
        title: Text(l10n.previewUnsavedTitle),
        content: Text(l10n.previewUnsavedMessage),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogCtx).pop('keep'),
            child: Text(l10n.previewUnsavedKeepEditing),
          ),
          TextButton(
            onPressed: () => Navigator.of(dialogCtx).pop('discard'),
            child: Text(l10n.previewUnsavedDiscard),
          ),
          TextButton(
            onPressed: () => Navigator.of(dialogCtx).pop('save'),
            child: Text(l10n.previewUnsavedSave),
          ),
        ],
      ),
    );
    if (!mounted) return;
    switch (choice) {
      case 'save':
        await _save();
        // 保存失败/冲突时内容仍在:不放行,留在编辑态让用户再选。
        if (mounted && !_dirty) Navigator.of(context).pop();
      case 'discard':
        session.controller.text = session.remoteText;
        _draftDebounce?.cancel();
        await widget.drafts.release(deps.rootId, _wirePath);
        if (mounted) {
          setState(() => _editing = false);
          Navigator.of(context).pop();
        }
      default:
        // 继续编辑:留在本屏。
        break;
    }
  }

  /// 未保存确认(取消编辑路径):true = 放弃修改。
  Future<bool> _presentUnsavedDialog() async {
    final choice = await showDialog<String>(
      context: context,
      builder: (dialogCtx) => AlertDialog(
        title: Text(l10n.previewUnsavedTitle),
        content: Text(l10n.previewUnsavedMessage),
        actions: [
          TextButton(
            onPressed: () => Navigator.of(dialogCtx).pop('keep'),
            child: Text(l10n.previewUnsavedKeepEditing),
          ),
          TextButton(
            onPressed: () => Navigator.of(dialogCtx).pop('discard'),
            child: Text(l10n.previewUnsavedDiscard),
          ),
        ],
      ),
    );
    return choice == 'discard';
  }

  @override
  Widget build(BuildContext context) {
    return ValueListenableBuilder<bool>(
      valueListenable: _mediaFullscreen,
      builder: (context, fullscreen, _) => PopScope(
        canPop: (!_editing || !_dirty) && !fullscreen,
        onPopInvokedWithResult: (didPop, _) async {
          if (didPop) {
            _draftDebounce?.cancel();
            return;
          }
          if (fullscreen) {
            // 全屏态的系统返回:先退全屏,再退预览屏(面板监听同一
            // notifier,恢复竖屏与系统 UI)。
            _mediaFullscreen.value = false;
            return;
          }
          await _handleBlockedPop();
        },
        child: Scaffold(
          appBar: fullscreen ? null : _buildAppBar(context),
          body: _buildBody(context),
        ),
      ),
    );
  }

  PreferredSizeWidget _buildAppBar(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    final title = _phase == _PreviewPhase.image &&
            widget.imageSiblings.isNotEmpty
        ? widget.imageSiblings[_imageIndex.clamp(
            0,
            widget.imageSiblings.length - 1,
          )].name
        : widget.entry.name;
    return AppBar(
      title: Text(title, maxLines: 1, overflow: TextOverflow.ellipsis),
      actions: [
        if (_phase == _PreviewPhase.text) ...[
          if (_editing) ...[
            IconButton(
              tooltip: l10n.previewCancelEditAction,
              icon: const Icon(Icons.close),
              onPressed: _saving ? null : _cancelEditing,
            ),
            IconButton(
              tooltip: l10n.previewSaveAction,
              icon: _saving
                  ? const SizedBox(
                      width: 18,
                      height: 18,
                      child: CircularProgressIndicator(strokeWidth: 2),
                    )
                  : const Icon(Icons.save_outlined),
              onPressed: _dirty && !_saving ? _save : null,
            ),
          ] else ...[
            IconButton(
              tooltip: _markdownRendered
                  ? l10n.previewMarkdownSource
                  : l10n.previewMarkdownRendered,
              icon: Icon(_markdownRendered
                  ? Icons.code
                  : Icons.visibility_outlined),
              onPressed: _isMarkdown
                  ? () =>
                      setState(() => _markdownRendered = !_markdownRendered)
                  : null,
            ),
            IconButton(
              tooltip: l10n.previewEditAction,
              icon: const Icon(Icons.edit_outlined),
              onPressed: _editable ? _startEditing : null,
            ),
          ],
        ],
        PopupMenuButton<String>(
          onSelected: (value) {
            switch (value) {
              case 'download':
                unawaited(_downloadToDocuments());
              case 'open':
                unawaited(_openExternal());
              case 'detail':
                unawaited(_openDetailSheet());
            }
          },
          itemBuilder: (_) => [
            PopupMenuItem(
              value: 'download',
              child: Text(l10n.downloadAction),
            ),
            PopupMenuItem(
              value: 'open',
              child: Text(l10n.previewOpenExternal),
            ),
            PopupMenuItem(
              value: 'detail',
              child: Text(l10n.detailTitle),
            ),
          ],
        ),
      ],
    );
  }

  /// 下载到 documents/downloads(传输中枢在册,.part → 原子改名),
  /// 与详情面同一条下载腿。
  Future<void> _downloadToDocuments() async {
    final hub = deps.hub;
    final recordId = hub.start(
      kind: TransferKind.download,
      name: widget.entry.name,
      total: widget.entry.size,
    );
    final dir = Directory('${deps.documentsDir}/downloads');
    await dir.create(recursive: true);
    final dest = '${dir.path}/${widget.entry.name}';
    final partPath = '$dest.part';
    final slash = _wirePath.lastIndexOf('/');
    final runner = DownloadRunner(client: deps.client);
    final result = await runner.run(
      DownloadDraft(
        rootId: deps.rootId,
        dirWire: slash <= 0 ? '' : _wirePath.substring(0, slash),
        fileName:
            slash <= 0 ? _wirePath : _wirePath.substring(slash + 1),
        destPath: partPath,
        objectToken: widget.entry.objectToken,
      ),
      onProgress: (p) => hub.patch(recordId, sent: p.received, total: p.total),
    );
    switch (result) {
      case DownloadCommitted():
        await File(partPath).rename(dest);
        hub.patch(recordId, state: TransferState.committed, sent: widget.entry.size);
        if (mounted) {
          ScaffoldMessenger.of(context).showSnackBar(
            SnackBar(content: Text(l10n.downloadDone(dest))),
          );
        }
      case DownloadFailed(:final error):
        final text = switch (error) {
          ApiError e =>
            formatRefusal(l10n.errorPrefix, e.code.name, e.message),
          _ => error.toString(),
        };
        hub.patch(recordId, state: TransferState.failed, detail: text);
        if (mounted) {
          ScaffoldMessenger.of(
            context,
          ).showSnackBar(SnackBar(content: Text(text)));
        }
    }
  }

  /// 外部打开:downloads 里已有成品就直接 present;没有先下载
  /// (present 只吃本机真实路径,绝不把远端身份交给系统)。
  Future<void> _openExternal() async {
    final actions = deps.incoming.actions;
    if (actions == null) return;
    final dest =
        '${deps.documentsDir}/downloads/${widget.entry.name}';
    if (!await File(dest).exists()) {
      await _downloadToDocuments();
    }
    try {
      await actions.present(dest, share: false);
    } on Object catch (error) {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text('$error')),
        );
      }
    }
  }

  /// 文件详情面(离线保留/释放/漂移选择的既有入口,对可预览文件同样
  /// 可达)。
  Future<void> _openDetailSheet() async {
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (_) => FileDetailSheet(
        deps: deps,
        dirDisplay: widget.dirDisplay,
        entry: widget.entry,
      ),
    );
  }

  Widget _buildBody(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    switch (_phase) {
      case _PreviewPhase.loading:
        return const Center(child: CircularProgressIndicator());
      case _PreviewPhase.image:
        return ImagePreviewGallery(
          client: deps.client,
          rootId: deps.rootId,
          dirWire: FilesWire.displayToWirePath(widget.dirDisplay),
          images: widget.imageSiblings,
          initialIndex: widget.initialImageIndex,
          onIndexChanged: (index) => setState(() => _imageIndex = index),
        );
      case _PreviewPhase.pdf:
        return PdfPreviewPane(localPath: _pdfPath!);
      case _PreviewPhase.media:
        final proxy = _mediaProxy!;
        return MediaPreviewPane(
          proxy: proxy,
          isVideo: classifyFile(widget.entry.name).kind == FileKind.video,
          fullscreen: _mediaFullscreen,
        );
      case _PreviewPhase.text:
        final session = _text!;
        return Column(
          children: [
            if (_draftRestored)
              Material(
                color: Theme.of(context).colorScheme.surfaceContainerHighest,
                child: Padding(
                  padding:
                      const EdgeInsets.symmetric(horizontal: 12, vertical: 8),
                  child: Row(
                    children: [
                      const Icon(Icons.history_edu, size: 16),
                      const SizedBox(width: 8),
                      Expanded(
                        child: Text(
                          l10n.previewDraftRestored,
                          style: Theme.of(context).textTheme.bodySmall,
                        ),
                      ),
                    ],
                  ),
                ),
              ),
            Expanded(
              child: TextPreviewPane(
                fileName: widget.entry.name,
                controller: session.controller,
                readOnly: !_editing,
                markdownRendered: _isMarkdown && _markdownRendered,
                truncated: session.doc.truncated
                    ? l10n.previewTruncatedBanner(
                        formatBytes(session.doc.size),
                      )
                    : (session.tier == TextLoadTier.fullReadonly
                        ? l10n.previewTooLargeToEdit(
                            formatBytes(kMaxEditableBytes),
                          )
                        : null),
              ),
            ),
          ],
        );
      case _PreviewPhase.failed:
        return Center(
          child: Padding(
            padding: const EdgeInsets.all(24),
            child: Column(
              mainAxisSize: MainAxisSize.min,
              children: [
                Text(
                  _failure ?? l10n.previewUnsupportedBody,
                  textAlign: TextAlign.center,
                ),
                const SizedBox(height: 12),
                OutlinedButton(
                  onPressed: _load,
                  child: Text(l10n.retryAction),
                ),
              ],
            ),
          ),
        );
    }
  }
}
