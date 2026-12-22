/*
 * Sync conflict detail (naslo-zq7a): one job's OPEN conflicts, verbatim.
 *
 * The Core exposes the decision view (GET /jobs/{uid}/conflicts) and the
 * resolution verb (POST .../conflicts/resolve with a pinned selection).
 * This screen is the READ half only - resolution is a high-risk write
 * (it moves the baseline) and stays behind the server's own confirmation
 * semantics on the flows that own it; the mobile surface shows the
 * conflict's facts (path, state, reason, policy, both sides) so the user
 * can see WHAT is blocked without a fake resolve button.
 */
import 'dart:async';

import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../../src/api/api_error.dart';
import '../../src/api/nasd_client.dart';
import '../files/files_deps.dart' show formatRefusal, formatTimestamp;

class SyncConflictsScreen extends StatefulWidget {
  const SyncConflictsScreen({
    super.key,
    required this.client,
    required this.jobUid,
  });

  final NasdClient client;
  final String jobUid;

  @override
  State<SyncConflictsScreen> createState() => _SyncConflictsScreenState();
}

class _SyncConflictsScreenState extends State<SyncConflictsScreen> {
  gen.SyncConflictsResponse? _page;
  ApiError? _error;
  bool _unreachable = false;
  bool _loading = true;

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    unawaited(_load());
  }

  Future<void> _load() async {
    setState(() {
      _loading = true;
      _error = null;
      _unreachable = false;
    });
    try {
      final page = await widget.client.syncJobConflicts(widget.jobUid);
      if (!mounted) return;
      setState(() {
        _page = page;
        _loading = false;
      });
    } on ApiError catch (e) {
      if (!mounted) return;
      setState(() {
        _error = e;
        _loading = false;
      });
    } on Exception {
      if (!mounted) return;
      setState(() {
        _unreachable = true;
        _loading = false;
      });
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(l10n.syncConflictsTitle),
        actions: [
          IconButton(
            tooltip: l10n.statusRefresh,
            icon: const Icon(Icons.refresh),
            onPressed: _load,
          ),
        ],
      ),
      body: _body(),
    );
  }

  Widget _body() {
    if (_loading) {
      return const Center(child: CircularProgressIndicator());
    }
    if (_unreachable) return Center(child: Text(l10n.connectionFailed));
    if (_error != null) {
      return Padding(
        padding: const EdgeInsets.all(16),
        child: Text(formatRefusal(
            l10n.errorPrefix, _error!.code.name, _error!.message)),
      );
    }
    final conflicts = _page!.conflicts;
    if (conflicts.isEmpty) return Center(child: Text(l10n.syncNoConflicts));
    return ListView(
      padding: const EdgeInsets.all(8),
      children: [
        for (final c in conflicts) _conflictCard(c),
        const SizedBox(height: 8),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 8),
          child: Text(l10n.syncConflictsReadOnlyNote,
              style: Theme.of(context).textTheme.bodySmall),
        ),
      ],
    );
  }

  Widget _conflictCard(gen.SyncConflictView c) => Card(
        margin: const EdgeInsets.symmetric(vertical: 4),
        child: Padding(
          padding: const EdgeInsets.all(12),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(c.pathKey, style: Theme.of(context).textTheme.titleSmall),
              const SizedBox(height: 4),
              Text([
                c.state,
                if (c.reason?.isNotEmpty ?? false) c.reason!,
                if (c.policy?.isNotEmpty ?? false) c.policy!,
              ].join(' · ')),
              const SizedBox(height: 4),
              Text(formatTimestamp(c.createdAt),
                  style: Theme.of(context).textTheme.bodySmall),
              // Both sides' facts verbatim (the decision pinning); an
              // empty version means the side is absent - the server's
              // word, rendered as sent.
              if (c.source_.isNotEmpty || c.dest.isNotEmpty) ...[
                const Divider(height: 16),
                Text('${l10n.syncConflictSource}: '
                    '${_facts(c.source_)}'),
                Text('${l10n.syncConflictDest}: ${_facts(c.dest)}'),
              ],
            ],
          ),
        ),
      );

  String _facts(Map<String, String> side) {
    if (side.isEmpty) return l10n.syncConflictSideAbsent;
    return side.entries.map((e) => '${e.key}=${e.value}').join(', ');
  }
}
