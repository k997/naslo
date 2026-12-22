/*
 * Task Center screen (naslo-0t4.5.7): Operation rows + cancel, contract
 * internal/api/operations.go verbatim:
 *  - rows show the six-state word, progress and errorMessage AS ANSWERED;
 *  - cancel renders the server receipt: the row returned by POST cancel
 *    replaces the list row verbatim; a still-running receipt is shown as
 *    "delivered, final state follows the server" - never as cancelled;
 *  - a typed refusal renders verbatim; an UNCERTAIN outcome (connection
 *    lost twice under the same pinned key) tells the user to observe,
 *    never to resubmit;
 *  - while this screen is open with non-terminal rows, the store polls;
 *    this deployment's SSE stream carries only the files topic, so the
 *    poll loop is the honest observation channel.
 */
import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../theme.dart';
import '../../src/api/api_error.dart';
import '../../src/status/operations_store.dart';
import '../files/files_deps.dart' show formatRefusal, formatTimestamp;

class TaskCenterScreen extends StatefulWidget {
  const TaskCenterScreen({super.key, required this.store});

  final OperationsStore store;

  @override
  State<TaskCenterScreen> createState() => _TaskCenterScreenState();
}

class _TaskCenterScreenState extends State<TaskCenterScreen> {
  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    if (widget.store.records.isEmpty && widget.store.loadError == null) {
      widget.store.reload();
    }
    widget.store.addListener(_onChange);
    widget.store.setPolling(true);
  }

  @override
  void dispose() {
    widget.store.setPolling(false);
    widget.store.removeListener(_onChange);
    super.dispose();
  }

  void _onChange() {
    if (mounted) setState(() {});
  }

  Future<void> _cancel(gen.OperationView row) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogCtx) => AlertDialog(
        content: Text(l10n.cancelConfirm(row.uid)),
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
    final outcome = await widget.store.cancel(row.uid);
    if (!mounted) return;
    switch (outcome) {
      case CancelDelivered(:final view):
        // The receipt is the row as of response time - the store already
        // replaced the row verbatim. Say exactly that.
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text(l10n.cancelRequestSent(view.state.name)),
            duration: const Duration(seconds: 4),
          ),
        );
      case CancelRefused(:final error):
        showDialog<void>(
          context: context,
          builder: (dialogCtx) => AlertDialog(
            title: Text(l10n.errorPrefix),
            content: Text(
                formatRefusal(l10n.errorPrefix, error.code.name, error.message)),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(dialogCtx),
                child: Text(l10n.confirm),
              ),
            ],
          ),
        );
      case CancelUncertain():
        showDialog<void>(
          context: context,
          builder: (dialogCtx) => AlertDialog(
            title: Text(l10n.cancelOperation),
            content: Text(l10n.cancelUncertain),
            actions: [
              TextButton(
                onPressed: () => Navigator.pop(dialogCtx),
                child: Text(l10n.confirm),
              ),
            ],
          ),
        );
    }
  }

  Future<void> _openDetail(gen.OperationView row) async {
    await showModalBottomSheet<void>(
      context: context,
      isScrollControlled: true,
      builder: (_) => _OperationDetailSheet(store: widget.store, row: row),
    );
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final error = store.loadError;
    return Scaffold(
      appBar: AppBar(
        title: Text(l10n.taskCenterTitle),
        actions: [
          IconButton(
            tooltip: l10n.statusRefresh,
            icon: const Icon(Icons.refresh),
            onPressed: store.reload,
          ),
        ],
      ),
      body: Column(
        children: [
          if (error != null)
            Material(
              color: Theme.of(context).colorScheme.errorContainer,
              child: ListTile(
                leading: const Icon(Icons.error_outline),
                title: Text(formatRefusal(
                    l10n.errorPrefix, error.code.name, error.message)),
              ),
            ),
          Expanded(
            child: RefreshIndicator(
              onRefresh: store.reload,
              child: store.records.isEmpty
                  ? ListView(
                      children: [
                        Padding(
                          padding: const EdgeInsets.all(32),
                          child: Center(
                            child: Text(store.loading
                                ? l10n.loading
                                : (error == null
                                    ? l10n.taskCenterEmpty
                                    : '')),
                          ),
                        ),
                      ],
                    )
                  : ListView(
                      children: [
                        for (final row in store.records)
                          ListTile(
                            leading: Icon(_stateIcon(row.state.name)),
                            title: Text(
                              '${row.kind} · ${row.target}',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                            subtitle: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Row(
                                  children: [
                                    _StateChip(state: row.state.name),
                                    if (row.progressTotal > 0) ...[
                                      const SizedBox(width: 8),
                                      Text(l10n.progressLabel(
                                          row.progressDone,
                                          row.progressTotal)),
                                    ],
                                  ],
                                ),
                                const SizedBox(height: 2),
                                Text(formatTimestamp(row.createdAt),
                                    style:
                                        Theme.of(context).textTheme.bodySmall),
                                if (row.errorMessage != null &&
                                    row.errorMessage!.isNotEmpty)
                                  Text(
                                    '${l10n.opErrorLabel}: ${row.errorMessage}',
                                    style: TextStyle(
                                      color:
                                          Theme.of(context).colorScheme.error,
                                      fontSize: 12,
                                    ),
                                  ),
                              ],
                            ),
                            isThreeLine: true,
                            trailing: _trailing(store, row),
                            onTap: () => _openDetail(row),
                          ),
                        if (!store.complete)
                          ListTile(
                            title: Center(
                              child: Text(store.loadingMore
                                  ? l10n.loading
                                  : l10n.loadMore),
                            ),
                            onTap:
                                store.loadingMore ? null : store.loadMore,
                          ),
                      ],
                    ),
            ),
          ),
        ],
      ),
    );
  }

  Widget? _trailing(OperationsStore store, gen.OperationView row) {
    if (!OperationsStore.isNonTerminal(row)) return null;
    if (store.isCancelling(row.uid)) {
      return const SizedBox(
        width: 20,
        height: 20,
        child: CircularProgressIndicator(strokeWidth: 2),
      );
    }
    return TextButton(
      onPressed: () => _cancel(row),
      child: Text(l10n.cancelOperation),
    );
  }

  IconData _stateIcon(String state) => switch (state) {
        'succeeded' => Icons.check_circle_outline,
        'failed' => Icons.error_outline,
        'cancelled' => Icons.cancel_outlined,
        'interrupted' => Icons.pause_circle_outline,
        'running' => Icons.autorenew,
        _ => Icons.schedule,
      };
}

class _StateChip extends StatelessWidget {
  const _StateChip({required this.state});

  final String state;

  @override
  Widget build(BuildContext context) {
    // 语义状态色走主题扩展(与 Web 的 chip 语义着色对齐):succeeded=绿、
    // failed=红、interrupted=琥珀谨慎色;不裸用 Colors.green/orange 等
    // 固定色(深浅主题下对比度不一致)。
    final status = nasloStatus(context);
    final color = switch (state) {
      'succeeded' => status.success,
      'failed' => Theme.of(context).colorScheme.error,
      'cancelled' => Theme.of(context).colorScheme.outlineVariant,
      'interrupted' => status.warning,
      'running' || 'queued' => Theme.of(context).colorScheme.primary,
      _ => Theme.of(context).colorScheme.outline,
    };
    // The wire vocabulary is the display vocabulary (UiP).
    return Container(
      padding: const EdgeInsets.symmetric(horizontal: 6, vertical: 1),
      decoration: BoxDecoration(
        border: Border.all(color: color),
        borderRadius: BorderRadius.circular(4),
      ),
      child: Text(state, style: TextStyle(color: color, fontSize: 11)),
    );
  }
}

class _OperationDetailSheet extends StatefulWidget {
  const _OperationDetailSheet({required this.store, required this.row});

  final OperationsStore store;
  final gen.OperationView row;

  @override
  State<_OperationDetailSheet> createState() => _OperationDetailSheetState();
}

class _OperationDetailSheetState extends State<_OperationDetailSheet> {
  late gen.OperationView _row;
  bool _refreshing = false;

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    _row = widget.row;
  }

  Future<void> _refresh() async {
    setState(() => _refreshing = true);
    try {
      final view = await widget.store.refreshRow(_row.uid);
      if (mounted) setState(() => _row = view);
    } on ApiError {
      // The row as previously answered stays on display; the refusal is
      // the list's to show. Re-throw-free: observation, not assertion.
    } finally {
      if (mounted) setState(() => _refreshing = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    final r = _row;
    return SafeArea(
      child: Padding(
        padding: const EdgeInsets.all(16),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Expanded(
                  child: Text('${r.kind} · ${r.uid}',
                      style: Theme.of(context).textTheme.titleMedium),
                ),
                IconButton(
                  tooltip: l10n.statusRefresh,
                  icon: _refreshing
                      ? const SizedBox(
                          width: 18,
                          height: 18,
                          child:
                              CircularProgressIndicator(strokeWidth: 2))
                      : const Icon(Icons.refresh),
                  onPressed: _refreshing ? null : _refresh,
                ),
              ],
            ),
            const SizedBox(height: 8),
            _kv(l10n.opStateLabel, r.state.name),
            _kv(l10n.opKindLabel, r.kind),
            _kv(l10n.opTargetLabel, r.target),
            if (r.progressTotal > 0)
              _kv(l10n.progressLabel(r.progressDone, r.progressTotal), ''),
            if (r.errorMessage != null && r.errorMessage!.isNotEmpty)
              _kv(l10n.opErrorLabel, r.errorMessage!),
            _kv(l10n.issuedAtLabel, formatTimestamp(r.createdAt)),
            if (r.startedAt != null && r.startedAt!.isNotEmpty)
              _kv(l10n.opStartedLabel, formatTimestamp(r.startedAt!)),
            if (r.finishedAt != null && r.finishedAt!.isNotEmpty)
              _kv(l10n.opFinishedLabel, formatTimestamp(r.finishedAt!)),
            const SizedBox(height: 12),
            // Cancel lives on the list rows only: one path, one receipt
            // flow. The sheet is pure observation.
          ],
        ),
      ),
    );
  }

  Widget _kv(String label, String value) => Padding(
        padding: const EdgeInsets.symmetric(vertical: 2),
        child: Row(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            SizedBox(
              width: 96,
              child: Text(label,
                  style: const TextStyle(fontWeight: FontWeight.w600)),
            ),
            Expanded(child: Text(value.isEmpty ? '-' : value)),
          ],
        ),
      );
}
