/*
 * Sync jobs screen (naslo-0t4.5.7): the T2 read plane (GET
 * /api/v1/sync/jobs, paged keyset cursor verbatim) plus the task-control
 * verbs (naslo-y6b1: manual Run Now + scheduling pause/resume over the
 * same Core API). The verbs ride the server's admin role gate — a typed
 * 403 renders verbatim (never hidden, never retried), and a paused task
 * is shown as "schedule paused" (its own fact — not "disabled"), with
 * manual runs still available. Conflict resolution/rebaseline stay out
 * of scope here.
 */
import 'package:flutter/material.dart';

import '../../l10n/app_localizations.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../src/api/api_error.dart';
import '../../src/api/nasd_client.dart';
import '../../src/status/readonly_lists.dart';
import '../../src/status/status_feed.dart' show transportFailure;
import '../files/files_deps.dart' show formatRefusal, formatTimestamp;
import 'sync_conflicts_screen.dart';

class SyncScreen extends StatefulWidget {
  const SyncScreen({super.key, required this.client, required this.store});

  /// The session client (the conflict detail reads through it).
  final NasdClient client;
  final SyncJobsStore store;

  @override
  State<SyncScreen> createState() => _SyncScreenState();
}

class _SyncScreenState extends State<SyncScreen> {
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

  /* --- task control verbs (naslo-y6b1) ---------------------------------- */

  /// The per-job verb menu: Run Now (same engine as the scheduler) and the
  /// scheduling pause/resume gate. Every verb answers the server's typed
  /// refusal verbatim in a snackbar; success re-reads the list (写后必观察).
  Future<void> _taskMenu(gen.SyncJobSummary job) async {
    final choice = await showModalBottomSheet<String>(
      context: context,
      builder: (context) => SafeArea(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            ListTile(
              leading: const Icon(Icons.play_arrow_outlined),
              title: Text(l10n.syncControlRun),
              onTap: () => Navigator.of(context).pop('run'),
            ),
            ListTile(
              leading: Icon(job.paused
                  ? Icons.play_circle_outline
                  : Icons.pause_circle_outline),
              title: Text(job.paused ? l10n.syncControlResume : l10n.syncControlPause),
              onTap: () => Navigator.of(context).pop(job.paused ? 'resume' : 'pause'),
            ),
          ],
        ),
      ),
    );
    if (choice == null || !mounted) return;
    switch (choice) {
      case 'run':
        await _runNow(job);
      case 'pause':
      case 'resume':
        await _pauseResume(job, pause: choice == 'pause');
    }
  }

  String _idempotencyKey(String what) =>
      '$what-${DateTime.now().microsecondsSinceEpoch}';

  Future<void> _runNow(gen.SyncJobSummary job) async {
    try {
      await widget.client.syncRunJob(
        jobUid: job.uid,
        idempotencyKey: _idempotencyKey('sync-run'),
      );
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text(l10n.syncControlAccepted)),
      );
    } on Object catch (error) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text(formatRefusal(l10n.errorPrefix, _codeOf(error), '$error'))),
      );
    }
  }

  Future<void> _pauseResume(gen.SyncJobSummary job, {required bool pause}) async {
    try {
      if (pause) {
        await widget.client.syncPauseJob(job.uid);
      } else {
        await widget.client.syncResumeJob(job.uid);
      }
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(pause ? l10n.syncControlPaused : l10n.syncControlResumed),
        ),
      );
      await widget.store.reload();
    } on Object catch (error) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(content: Text(formatRefusal(l10n.errorPrefix, _codeOf(error), '$error'))),
      );
    }
  }

  String _codeOf(Object error) {
    return error is ApiError ? error.code.name : 'INTERNAL';
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    final error = store.loadError;
    return Scaffold(
      appBar: AppBar(
        title: Text(l10n.syncTitle),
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
                                : (error == null ? l10n.syncEmpty : '')),
                          ),
                        ),
                      ],
                    )
                  : ListView(
                      children: [
                        for (final job in store.rows)
                          ListTile(
                            onTap: job.openConflicts > 0
                                ? () => Navigator.of(context).push(
                                      MaterialPageRoute(
                                        builder: (_) => SyncConflictsScreen(
                                          client: widget.client,
                                          jobUid: job.uid,
                                        ),
                                      ),
                                    )
                                : null,
                            leading: const Icon(Icons.sync_outlined),
                            title: Text(
                              '${job.source_.storageUid} → '
                              '${job.destination.storageUid}',
                              maxLines: 1,
                              overflow: TextOverflow.ellipsis,
                            ),
                            subtitle: Column(
                              crossAxisAlignment: CrossAxisAlignment.start,
                              children: [
                                Text(
                                  [
                                    job.direction,
                                    job.conflictPolicy,
                                    job.deletePolicy,
                                  ].join(' · '),
                                  style:
                                      Theme.of(context).textTheme.bodySmall,
                                ),
                                const SizedBox(height: 2),
                                Text(
                                  job.activeRunState == null ||
                                          job.activeRunState!.isEmpty
                                      ? l10n.syncNoRun
                                      : l10n.syncActiveRun(
                                          job.activeRunState!),
                                  style:
                                      Theme.of(context).textTheme.bodySmall,
                                ),
                                if (job.paused)
                                  Text(
                                    l10n.syncPaused,
                                    style:
                                        Theme.of(context).textTheme.bodySmall,
                                  ),
                                Text(formatTimestamp(job.updatedAt),
                                    style:
                                        Theme.of(context).textTheme.bodySmall),
                              ],
                            ),
                            isThreeLine: true,
                            trailing: job.openConflicts > 0
                                ? Text(
                                    l10n.syncConflicts(job.openConflicts),
                                    style: TextStyle(
                                      color:
                                          Theme.of(context).colorScheme.error,
                                      fontSize: 12,
                                    ),
                                  )
                                : null,
                            onLongPress: () => _taskMenu(job),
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
}
