/*
 * 文件 tab 根(naslo-wq1x 导航改造):把原首页「点文件磁贴」的打开流程
 * (home_screen._openFiles)提升为 tab 常驻内容。
 *
 * 解析链与原实现逐字同源(per-instance storage bundle → roots 枚举):
 *   loading → 单根直进 FilesScreen / 多根内联选择 / 拒绝逐字 / 不可达
 *   typed / 无根与空各自诚实呈现。区别只有呈现位置:原流程用 SnackBar,
 *   tab 常驻内容改就地渲染(持久可见,可重试)——与 spec「错误就地呈现」
 *   一致,数据链路不变。
 */
import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../../src/files/files_roots.dart';
import '../../src/files/incoming_files.dart';
import '../../src/files/transfer_hub.dart';
import '../../src/nas/nas_registry.dart';
import '../../src/api/nasd_client.dart';
import 'files_deps.dart';
import 'files_screen.dart';

class FilesTabRoot extends StatefulWidget {
  const FilesTabRoot({
    super.key,
    required this.instance,
    required this.client,
    required this.offlineStoreResolver,
    required this.hub,
    required this.incoming,
  });

  final NasInstance instance;
  final NasdClient client;
  final OfflineStoreResolver? offlineStoreResolver;
  final TransferHub hub;
  final IncomingFiles incoming;

  @override
  State<FilesTabRoot> createState() => _FilesTabRootState();
}

enum _FilesEntryPhase { loading, refused, unreachable, empty, pick, ready }

class _FilesTabRootState extends State<FilesTabRoot> {
  _FilesEntryPhase _phase = _FilesEntryPhase.loading;
  String? _refusal;
  FilesStorage? _storage;
  List<gen.FilesRoot> _roots = const [];

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    _resolve();
  }

  Future<void> _resolve() async {
    setState(() => _phase = _FilesEntryPhase.loading);
    FilesStorage? storage;
    try {
      storage = await widget.offlineStoreResolver?.call(widget.instance);
      // Hydration is the opener's explicit step (the store may already be
      // loaded; load() is idempotent).
      await storage?.offline.load();
    } on Exception {
      storage = null;
    }
    if (!mounted) return;
    if (storage == null || storage.documentsDir.isEmpty) {
      setState(() {
        _phase = _FilesEntryPhase.refused;
        _refusal = l10n.storageUnavailable;
      });
      return;
    }
    final outcome = await resolveFilesRoots(widget.client);
    if (!mounted) return;
    switch (outcome) {
      case FilesRootsReady(:final roots):
        setState(() {
          _storage = storage;
          _roots = roots;
          _phase = roots.isEmpty
              ? _FilesEntryPhase.empty
              : roots.length == 1
              ? _FilesEntryPhase.ready
              : _FilesEntryPhase.pick;
        });
      case FilesRootsRefused(:final error):
        setState(() {
          _phase = _FilesEntryPhase.refused;
          _refusal = formatRefusal(
            l10n.errorPrefix,
            error.code.name,
            error.message,
          );
        });
      case FilesRootsUnreachable():
        // No envelope at all: transport failure, typed as such. Entry
        // refuses - the offline snapshot stays reachable mid-session
        // (FilesScreen), but nothing is resolved from stale evidence.
        setState(() {
          _phase = _FilesEntryPhase.unreachable;
          _refusal = l10n.connectionFailed;
        });
      case FilesRootsEmpty():
        setState(() => _phase = _FilesEntryPhase.empty);
    }
  }

  @override
  Widget build(BuildContext context) {
    return switch (_phase) {
      _FilesEntryPhase.loading => const Center(
        child: CircularProgressIndicator(),
      ),
      _FilesEntryPhase.refused || _FilesEntryPhase.unreachable => _ErrorPane(
        message: _refusal ?? '',
        onRetry: _resolve,
      ),
      _FilesEntryPhase.empty => Center(child: Text(l10n.filesNoRoots)),
      _FilesEntryPhase.pick => _RootPickPane(
        roots: _roots,
        onPicked: (root) => setState(() {
          _phase = _FilesEntryPhase.ready;
          _roots = [root, ..._roots.where((r) => r.id != root.id)];
        }),
      ),
      _FilesEntryPhase.ready => FilesScreen(
        deps: FilesDependencies(
          instance: widget.instance,
          client: widget.client,
          rootId: _roots.first.id,
          offline: _storage!.offline,
          hub: widget.hub,
          incoming: widget.incoming,
          documentsDir: _storage!.documentsDir,
          drafts: _storage!.drafts,
          cacheDir: _storage!.cacheDir,
        ),
      ),
    };
  }
}

/// 多根时的内联选择(原 modal sheet 的 tab 常驻版):服务器答案顺序保留,
/// 每行根名。
class _RootPickPane extends StatelessWidget {
  const _RootPickPane({required this.roots, required this.onPicked});

  final List<gen.FilesRoot> roots;
  final ValueChanged<gen.FilesRoot> onPicked;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    return ListView(
      children: [
        Padding(
          padding: const EdgeInsets.all(16),
          child: Text(
            l10n.filesChooseRoot,
            style: Theme.of(context).textTheme.titleMedium,
          ),
        ),
        for (final root in roots)
          ListTile(
            leading: const Icon(Icons.storage_outlined),
            title: Text(root.name),
            onTap: () => onPicked(root),
          ),
      ],
    );
  }
}

class _ErrorPane extends StatelessWidget {
  const _ErrorPane({required this.message, required this.onRetry});

  final String message;
  final VoidCallback onRetry;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    return Center(
      child: Padding(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Text(message, textAlign: TextAlign.center),
            const SizedBox(height: 12),
            OutlinedButton(
              // 重试动词与列表屏既有文案一致。
              onPressed: onRetry,
              child: Text(l10n.retry),
            ),
          ],
        ),
      ),
    );
  }
}
