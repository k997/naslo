/*
 * Backup restore points (naslo-zq7a): one task's points, verbatim.
 *
 * The Core exposes GET /backup/tasks/{uid}/points (capture order
 * old→new; unknown task and zero points are the same honest empty) plus
 * the restore preview/submit pair. This screen is the READ half: the
 * point facts (state, accessibility, integrity, capture time, slot) are
 * rendered as sent, and restore itself stays behind the server's
 * preview-then-submit confirmation flows (a high-risk overwrite must not
 * be a one-tap mobile action).
 */
import 'dart:async';

import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../../src/api/api_error.dart';
import '../../src/api/nasd_client.dart';
import '../files/files_deps.dart' show formatRefusal, formatTimestamp;

class BackupPointsScreen extends StatefulWidget {
  const BackupPointsScreen({
    super.key,
    required this.client,
    required this.taskUid,
  });

  final NasdClient client;
  final String taskUid;

  @override
  State<BackupPointsScreen> createState() => _BackupPointsScreenState();
}

class _BackupPointsScreenState extends State<BackupPointsScreen> {
  gen.BackupPointsResponse? _page;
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
      final page = await widget.client.backupTaskPoints(widget.taskUid);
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
        title: Text(l10n.backupPointsTitle),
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
    final points = _page!.points;
    if (points.isEmpty) return Center(child: Text(l10n.backupNoPoints));
    return ListView(
      padding: const EdgeInsets.all(8),
      children: [
        for (final p in points) _pointCard(p),
        const SizedBox(height: 8),
        Padding(
          padding: const EdgeInsets.symmetric(horizontal: 8),
          child: Text(l10n.backupRestoreReadOnlyNote,
              style: Theme.of(context).textTheme.bodySmall),
        ),
      ],
    );
  }

  Widget _pointCard(gen.BackupPointView p) => Card(
        margin: const EdgeInsets.symmetric(vertical: 4),
        child: Padding(
          padding: const EdgeInsets.all(12),
          child: Column(
            crossAxisAlignment: CrossAxisAlignment.start,
            children: [
              Text(
                p.slot?.isNotEmpty ?? false
                    ? '${l10n.backupPointSlot}: ${p.slot}'
                    : l10n.backupPointManual,
                style: Theme.of(context).textTheme.titleSmall,
              ),
              const SizedBox(height: 4),
              // The server's words verbatim - no folding, no makeup.
              Text([p.state, p.accessibility, p.integrity].join(' · ')),
              const SizedBox(height: 4),
              Text(formatTimestamp(p.capturedAt),
                  style: Theme.of(context).textTheme.bodySmall),
            ],
          ),
        ),
      );
}
