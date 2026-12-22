/*
 * File detail sheet (naslo-0t4.5.4): one object's stat projection plus
 * the three user actions - download (documents dir via the system seam),
 * offline retention (blob store + index), and the drift choice flow.
 *
 * Discipline pinned here:
 *  - the sheet re-stats on open, quoting the entry's objectToken; a 410
 *    (drift/expired/gone) surfaces VERBATIM and the actions gate on a
 *    live observation - tokens are observations with a TTL, never grants.
 *  - download = Range-windowed streaming to <downloads>/<name>.part,
 *    renamed on completion; progress comes from the runner (streamed
 *    bytes), state from the transfer hub; failures render verbatim and
 *    are never retried blind (the runner's bytesDone is the resume anchor).
 *  - retention: the local copy is created by a REAL download into the
 *    offline blob store; "release" deletes ONLY the local copy (deleting
 *    resources is not deleting server data).
 *  - conflict choice: a drifted retained record keeps its local copy and
 *    asks: replace from the server, keep, or release. Nothing silently
 *    overwrites the user's copy.
 */
import 'dart:io' show Directory, File;

import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../theme.dart';
import '../../src/api/api_error.dart';
import '../../src/files/download_runner.dart';
import '../../src/files/files_wire.dart';
import '../../src/files/offline_store.dart';
import '../../src/files/transfer_hub.dart';
import 'files_deps.dart';
import 'files_screen.dart' show formatTimestampShort;

class FileDetailSheet extends StatefulWidget {
  const FileDetailSheet({
    super.key,
    required this.deps,
    required this.dirDisplay,
    required this.entry,
  });

  final FilesDependencies deps;

  /// Display path of the directory the entry was listed in.
  final String dirDisplay;
  final gen.FileEntry entry;

  @override
  State<FileDetailSheet> createState() => _FileDetailSheetState();
}

class _FileDetailSheetState extends State<FileDetailSheet> {
  gen.FilesStatResponse? _stat;

  /// Verbatim refusal from the opening stat.
  String? _statError;
  String? _notice;
  bool _working = false;

  AppLocalizations get l10n => AppLocalizations.of(context)!;
  FilesDependencies get deps => widget.deps;

  String get _wirePath => FilesWire.joinWirePath(
    FilesWire.displayToWirePath(widget.dirDisplay),
    widget.entry.name,
  );

  OfflineRetained? get _retained =>
      deps.offline.retainedFor(deps.rootId, _wirePath);

  @override
  void initState() {
    super.initState();
    _restat();
  }

  /// Fresh observation; the entry token quotes a possibly-TTL-expired
  /// capture, so an OBJECT_TOKEN_EXPIRED/OBJECT_DRIFTED answer here is
  /// normal churn and is retried ONCE without the stale token (a plain
  /// stat-by-path, exactly the server's documented replan), then any
  /// remaining refusal renders verbatim.
  Future<void> _restat({
    bool withEntryToken = true,
    bool retried = false,
  }) async {
    try {
      final stat = await deps.client.filesStat(
        rootId: deps.rootId,
        path: _wirePath,
        objectToken: withEntryToken ? widget.entry.objectToken : null,
      );
      if (!mounted) return;
      setState(() => _stat = stat);
    } on ApiError catch (e) {
      if (!mounted) return;
      if (!retried && e.status == 410 && withEntryToken) {
        return _restat(withEntryToken: false, retried: true);
      }
      setState(() => _statError = _refusal(e));
    } on Exception {
      if (!mounted) return;
      setState(() => _statError = l10n.connectionFailed);
    }
  }

  String _refusal(ApiError e) =>
      formatRefusal(l10n.errorPrefix, e.code.name, e.message);

  bool _downloadComplete = false;

  String get _downloadPath {
    final downloads =
        '${widget.deps.documentsDir}/downloads/${widget.entry.name}';
    return downloads;
  }

  Future<void> _download({required bool retain}) async {
    if (_working) return;
    setState(() {
      _working = true;
      _statError = null;
    });
    final hub = deps.hub;
    final recordId = hub.start(
      kind: TransferKind.download,
      name: widget.entry.name,
      total: _stat?.size ?? 0,
    );
    final String partPath;
    if (retain) {
      partPath = await deps.offline.partPathFor(
        'retain-${DateTime.now().microsecondsSinceEpoch}',
      );
    } else {
      await Directory(
        '${widget.deps.documentsDir}/downloads',
      ).create(recursive: true);
      partPath = '$_downloadPath.part';
    }
    final runner = DownloadRunner(client: deps.client);
    final result = await runner.run(
      DownloadDraft(
        rootId: deps.rootId,
        dirWire: FilesWire.displayToWirePath(widget.dirDisplay),
        fileName: widget.entry.name,
        destPath: partPath,
        objectToken: _stat?.objectToken ?? widget.entry.objectToken,
      ),
      onProgress: (p) => hub.patch(recordId, sent: p.received, total: p.total),
    );
    switch (result) {
      case DownloadCommitted(:final bytesWritten):
        if (retain) {
          final record = await deps.offline.retainDownloaded(
            rootId: deps.rootId,
            path: _wirePath,
            name: widget.entry.name,
            modTime: _stat?.modTime ?? widget.entry.modTime,
            objectToken: _stat?.objectToken ?? '',
            retainedAt: DateTime.now().toUtc().toIso8601String(),
            partPath: partPath,
          );
          hub.patch(
            recordId,
            state: TransferState.committed,
            sent: bytesWritten,
            detail: record.blobFile,
          );
          if (mounted) _toast(l10n.retainDone);
        } else {
          await File(partPath).rename(_downloadPath);
          if (mounted) setState(() => _downloadComplete = true);
          hub.patch(
            recordId,
            state: TransferState.committed,
            sent: bytesWritten,
          );
          if (mounted) _toast(l10n.downloadDone(_downloadPath));
        }
      case DownloadFailed(:final error):
        final text = switch (error) {
          ApiError e => _refusal(e),
          _ => error.toString(),
        };
        hub.patch(recordId, state: TransferState.failed, detail: text);
        if (mounted) setState(() => _statError = text);
    }
    if (mounted) setState(() => _working = false);
  }

  /// Refresh a retained record against the server: re-stat quoting the
  /// CAPTURED observation. Identity confirmed -> clear drift; any 410/404
  /// -> mark drifted (copy KEPT) and let the user choose.
  Future<void> _refreshRetained() async {
    final record = _retained;
    if (record == null || _working) return;
    setState(() => _working = true);
    try {
      await deps.client.filesStat(
        rootId: deps.rootId,
        path: _wirePath,
        objectToken: record.objectTokenAtCapture,
      );
      await deps.offline.markDrift(deps.rootId, _wirePath, null);
      if (mounted) _toast(l10n.unchangedDone);
    } on ApiError catch (e) {
      // The observation no longer holds (drift/gone/expired) - or the
      // object does. The LOCAL copy stays either way; the user decides.
      await deps.offline.markDrift(deps.rootId, _wirePath, e.code.name);
      if (mounted) {
        await showDialog<void>(
          context: context,
          builder: (dialogCtx) => AlertDialog(
            content: Text(
              e.status == 404 ? l10n.fileGoneFromServer : _refusal(e),
            ),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(dialogCtx),
                child: Text(l10n.keepCopyAction),
              ),
              if (e.status != 404)
                TextButton(
                  onPressed: () {
                    Navigator.pop(dialogCtx);
                    _replaceRetainedCopy();
                  },
                  child: Text(l10n.replaceCopyAction),
                ),
              TextButton(
                onPressed: () {
                  Navigator.pop(dialogCtx);
                  _release();
                },
                child: Text(l10n.releaseAction),
              ),
            ],
          ),
        );
      }
    } on Exception {
      if (mounted) _toast(l10n.connectionFailed);
    } finally {
      if (mounted) setState(() => _working = false);
    }
  }

  /// The user's explicit "replace": fresh download -> store-side swap.
  /// A failed download leaves the old copy untouched.
  Future<void> _replaceRetainedCopy() async {
    final record = _retained;
    if (record == null || _working) return;
    setState(() => _working = true);
    try {
      final stat = await deps.client.filesStat(
        rootId: deps.rootId,
        path: _wirePath,
      );
      final partPath = await deps.offline.partPathFor(
        'replace-${DateTime.now().microsecondsSinceEpoch}',
      );
      final runner = DownloadRunner(client: deps.client);
      final result = await runner.run(
        DownloadDraft(
          rootId: deps.rootId,
          dirWire: FilesWire.displayToWirePath(widget.dirDisplay),
          fileName: widget.entry.name,
          destPath: partPath,
          objectToken: stat.objectToken,
        ),
      );
      switch (result) {
        case DownloadCommitted():
          await deps.offline.replaceCopy(
            rootId: deps.rootId,
            path: _wirePath,
            objectToken: stat.objectToken,
            partPath: partPath,
            replacedAt: DateTime.now().toUtc().toIso8601String(),
          );
          if (mounted) _toast(l10n.retainDone);
        case DownloadFailed(:final error):
          if (mounted) {
            _toast(error is ApiError ? _refusal(error) : error.toString());
          }
      }
    } on ApiError catch (e) {
      if (mounted) _toast(_refusal(e));
    } on Exception {
      if (mounted) _toast(l10n.connectionFailed);
    } finally {
      if (mounted) setState(() => _working = false);
    }
  }

  Future<void> _release() async {
    await deps.offline.release(deps.rootId, _wirePath);
    if (mounted) _toast(l10n.releaseDone);
    if (mounted) setState(() {});
  }

  void _toast(String text) {
    // 反馈就地呈现(与 web-ui-spec §12 的「读路径反馈不跨层浮窗」纪律
    // 一致):浮动 snackbar 会正好压在 Sheet 底部的动作按钮上,把用户
    // 接下来要点的「离线保留」遮住(实测 10px 重叠,tap 目标被抢)。
    setState(() => _notice = text);
  }

  Future<void> _present(bool share) async {
    try {
      await widget.deps.incoming.actions!.present(_downloadPath, share: share);
    } on Object catch (error) {
      if (mounted) _toast(error.toString());
    }
  }

  @override
  Widget build(BuildContext context) {
    final stat = _stat;
    final retained = _retained;
    return Padding(
      padding: EdgeInsets.only(
        left: NasloSpacing.lg,
        right: NasloSpacing.lg,
        top: NasloSpacing.lg,
        bottom: MediaQuery.of(context).viewInsets.bottom + NasloSpacing.xl,
      ),
      // 长路径 / 多 chip / 错误块叠起来会超出可用高度:无滚动容器的 Column
      // 直接 RenderFlex 溢出。包一层 SingleChildScrollView 保证任意高度
      // 下详情与操作钮都可完整操作。
      child: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              l10n.detailTitle,
              style: Theme.of(context).textTheme.titleMedium,
            ),
            ListTile(
              leading: const Icon(Icons.insert_drive_file_outlined),
              title: Text(widget.entry.name),
              subtitle: Column(
                crossAxisAlignment: CrossAxisAlignment.start,
                children: [
                  Text('${l10n.sizeLabel}: ${formatBytes(widget.entry.size)}'),
                  Text(
                    '${l10n.modTimeLabel}: ${formatTimestampShort(widget.entry.modTime)}',
                  ),
                  Text('${l10n.pathLabel}: $_wirePath'),
                ],
              ),
            ),
            if (retained != null)
              Wrap(
                spacing: 8,
                children: [
                  Chip(
                    avatar: const Icon(Icons.offline_pin, size: 16),
                    label: Text(l10n.retainedBadge),
                  ),
                  if (retained.driftCode != null)
                    Chip(
                      avatar: const Icon(
                        Icons.warning_amber_outlined,
                        size: 16,
                      ),
                      label: Text(l10n.driftBadge),
                    ),
                ],
              ),
            if (_statError != null)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Text(
                  _statError!,
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
              ),
            if (_notice != null)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                // 动作反馈就地呈现:浮动 snackbar 会正好压住本 Sheet 底部
                // 的动作按钮(实测 10px 重叠),「离线保留」的 tap 目标被抢。
                child: Text(
                  _notice!,
                  style: TextStyle(
                    color: Theme.of(context).colorScheme.primary,
                  ),
                ),
              ),
            const SizedBox(height: 8),
            Row(
              children: [
                Expanded(
                  child: OutlinedButton.icon(
                    icon: const Icon(Icons.download),
                    label: Text(l10n.downloadAction),
                    onPressed: _working || stat == null
                        ? null
                        : () => _download(retain: false),
                  ),
                ),
                const SizedBox(width: 8),
                Expanded(
                  child: retained == null
                      ? OutlinedButton.icon(
                          icon: const Icon(Icons.offline_pin_outlined),
                          label: Text(l10n.retainAction),
                          onPressed: _working || stat == null
                              ? null
                              : () => _download(retain: true),
                        )
                      : OutlinedButton.icon(
                          icon: const Icon(Icons.refresh),
                          label: Text(l10n.refreshEntryAction),
                          onPressed: _working ? null : _refreshRetained,
                        ),
                ),
              ],
            ),
            if (_downloadComplete && widget.deps.incoming.actions != null)
              Wrap(
                children: [
                  TextButton.icon(
                    icon: const Icon(Icons.open_in_new),
                    label: Text(l10n.openFileAction),
                    onPressed: () => _present(false),
                  ),
                  TextButton.icon(
                    icon: const Icon(Icons.share),
                    label: Text(l10n.shareFileAction),
                    onPressed: () => _present(true),
                  ),
                ],
              ),
            if (retained != null)
              TextButton(
                onPressed: _working ? null : _release,
                child: Text(l10n.releaseAction),
              ),
          ],
        ),
      ),
    );
  }
}
