/*
 * Backup status screen (naslo-0t4.5.7): rows render GET /api/v1/backup/tasks
 * answers verbatim; schedule and retention are canonical single-line JSON
 * from the server and are shown AS SENT (the client invents no parser).
 * The one write verb here is the task's manual Run Now (naslo-y6b1) over
 * the same Core API - it rides the server's admin role gate (a typed 403
 * renders verbatim), answers 202 + an accepted Operation row (acceptance
 * is not completion; observe it in the task center), and changes no
 * Schedule/Retention/Snapshot configuration. Authoring/mutations beyond
 * that stay in the Web flows.
 */
import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../../src/api/api_error.dart';
import '../../src/api/nasd_client.dart';
import '../../src/status/readonly_lists.dart';
import '../../src/status/status_feed.dart' show transportFailure;
import '../files/files_deps.dart' show formatRefusal, formatTimestamp;
import 'backup_points_screen.dart';

class BackupScreen extends StatefulWidget {
  const BackupScreen({super.key, required this.client, required this.store});

  /// The session client (the restore-point face reads through it).
  final NasdClient client;
  final BackupTasksStore store;

  @override
  State<BackupScreen> createState() => _BackupScreenState();
}

class _BackupScreenState extends State<BackupScreen> {
  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    if (widget.store.rows.isEmpty && widget.store.loadError == null) {
      widget.store.reload();
    }
    widget.store.addListener(_onChange);
  }

  @override
  void dispose() {
    widget.store.removeListener(_onChange);
    super.dispose();
  }

  void _onChange() {
    if (mounted) setState(() {});
  }

  /* --- manual Run Now (naslo-y6b1) --------------------------------------- */

  /// 202 + the accepted Operation row; the server's typed refusal (admin
  /// 403, disabled task, busy fence) renders verbatim in a snackbar. The
  /// outcome is observed in the task center - acceptance is never reported
  /// as completion here.
  Future<void> _runNow(gen.BackupTaskView t) async {
    try {
      await widget.client.backupRunTask(
        taskUid: t.uid,
        idempotencyKey: 'backup-run-${DateTime.now().microsecondsSinceEpoch}',
      );
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text(l10n.backupControlAccepted)),
      );
    } on Object catch (error) {
      if (!mounted) return;
      final code = error is ApiError ? error.code.name : 'INTERNAL';
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(formatRefusal(l10n.errorPrefix, code, '$error')),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final error = store.loadError;
    return Scaffold(
      appBar: AppBar(
        title: Text(l10n.backupTitle),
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
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
            child: Row(
              children: [
                Icon(Icons.visibility_outlined,
                    size: 16, color: Theme.of(context).colorScheme.primary),
                const SizedBox(width: 6),
                Expanded(
                  child: Text(l10n.backupReadOnly,
                      style: Theme.of(context).textTheme.bodySmall),
                ),
              ],
            ),
          ),
          if (error != null)
            Material(
              color: Theme.of(context).colorScheme.errorContainer,
              child: ListTile(
                leading: const Icon(Icons.error_outline),
                title: Text(error.message == transportFailure
                    ? l10n.connectionFailed
                    : formatRefusal(
                        l10n.errorPrefix, error.code.name, error.message)),
              ),
            ),
          Expanded(
            child: RefreshIndicator(
              onRefresh: store.reload,
              child: store.rows.isEmpty
                  ? ListView(
                      children: [
                        Padding(
                          padding: const EdgeInsets.all(32),
                          child: Center(
                            child: Text(store.loading
                                ? l10n.loading
                                : (error == null ? l10n.backupEmpty : '')),
                          ),
                        ),
                      ],
                    )
                  : ListView(
                      children: [
                        for (final t in store.rows)
                          ListTile(
                            onTap: () => Navigator.of(context).push(
                              MaterialPageRoute(
                                builder: (_) => BackupPointsScreen(
                                  client: widget.client,
                                  taskUid: t.uid,
                                ),
                              ),
                            ),
                            leading: Icon(
                              Icons.backup_outlined,
                              color: t.enabled
                                  ? Theme.of(context).colorScheme.primary
                                  : Theme.of(context).disabledColor,
                            ),
                            title: Text(t.name),
                            subtitle: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  '${t.source_} → ${t.target}',
                                  maxLines: 1,
                                  overflow: TextOverflow.ellipsis,
                                ),
                                const SizedBox(height: 2),
                                // Wire JSON rendered verbatim - never a
                                // client-invented parse.
                                Text(
                                  '${l10n.scheduleLabel}: ${t.schedule}',
                                  style:
                                      Theme.of(context).textTheme.bodySmall,
                                ),
                                Text(
                                  '${l10n.retentionLabel}: ${t.retention}',
                                  style:
                                      Theme.of(context).textTheme.bodySmall,
                                ),
                                if (t.lastScheduledSlot != null &&
                                    t.lastScheduledSlot!.isNotEmpty)
                                  Text(
                                    '${l10n.lastSlotLabel}: ${t.lastScheduledSlot}',
                                    style:
                                        Theme.of(context).textTheme.bodySmall,
                                  ),
                                Text(formatTimestamp(t.updatedAt),
                                    style:
                                        Theme.of(context).textTheme.bodySmall),
                              ],
                            ),
                            isThreeLine: true,
                            trailing: Text(
                              t.enabled
                                  ? l10n.backupEnabled
                                  : l10n.backupDisabled,
                              style: Theme.of(context).textTheme.bodySmall,
                            ),
                            onLongPress: () => _runNow(t),
                          ),
                      ],
                    ),
            ),
          ),
        ],
      ),
    );
  }
}
