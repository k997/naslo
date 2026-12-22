/*
 * 传输全屏页(naslo-wq1x 导航改造 Phase 0):传输从底部 Sheet 提升为常驻
 * 可达的目的地(我的 tab 行 + 文件 tab 的 NavigationBar badge),记录列表
 * 与 Sheet 共用同一组件,不复制。
 */
import 'package:flutter/material.dart';

import '../../l10n/app_localizations.dart';
import '../../src/files/transfer_hub.dart';
import 'files_deps.dart' show formatBytes;

/// 传输记录列表(全屏页与底部 Sheet 共用的主体)。
class TransfersListView extends StatelessWidget {
  const TransfersListView({super.key, required this.records});

  final List<TransferRecord> records;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    if (records.isEmpty) {
      return Padding(
        padding: const EdgeInsets.all(16),
        child: Center(child: Text(l10n.empty)),
      );
    }
    return ListView(
      children: [
        for (final r in records)
          ListTile(
            leading: Icon(
              r.kind == TransferKind.download ? Icons.download : Icons.upload,
            ),
            title: Text(r.name),
            subtitle: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                LinearProgressIndicator(
                  value: r.total > 0
                      ? (r.sent / r.total).clamp(0.0, 1.0)
                      : null,
                ),
                const SizedBox(height: 4),
                Text(
                  '${formatBytes(r.sent)} / ${formatBytes(r.total)} · '
                  '${_stateLabel(l10n, r.state)}',
                ),
                if (r.detail != null)
                  Text(
                    r.detail!,
                    style: TextStyle(
                      color: r.state == TransferState.failed
                          ? Theme.of(context).colorScheme.error
                          : null,
                    ),
                  ),
              ],
            ),
          ),
      ],
    );
  }

  String _stateLabel(AppLocalizations l10n, TransferState state) =>
      switch (state) {
        TransferState.active => l10n.transferStateActive,
        TransferState.committed => l10n.transferStateCommitted,
        TransferState.failed => l10n.transferStateFailed,
        TransferState.uncertain => l10n.transferStateUncertain,
        TransferState.paused => l10n.uploadPaused,
      };
}

/// 全屏传输页(从「我的」或文件 tab 指示器进入)。
class TransfersScreen extends StatelessWidget {
  const TransfersScreen({super.key, required this.hub});

  final TransferHub hub;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    return Scaffold(
      appBar: AppBar(title: Text(l10n.transfersTitle)),
      body: ListenableBuilder(
        listenable: hub,
        builder: (context, _) =>
            TransfersListView(records: List.unmodifiable(hub.records)),
      ),
    );
  }
}
