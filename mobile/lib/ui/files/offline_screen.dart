/*
 * Offline screen (naslo-0t4.5.4): the user-chosen retention surface.
 *
 * Shows what is honestly available offline - retained file copies (bytes
 * on this device) and cached directory snapshots (metadata captured while
 * browsing) - and the ONE server-facing action: the drift check, which
 * re-stats a retained record quoting its captured observation. A typed
 * 410/404 marks the record drifted (copy KEPT, choice surfaced in the
 * detail sheet); a 200 clears the marker. Everything else here is local.
 */
import 'package:flutter/material.dart';

import '../../l10n/app_localizations.dart';
import '../../src/api/api_error.dart';
import '../../src/files/files_wire.dart';
import '../../src/files/offline_store.dart';
import 'files_deps.dart';
import 'files_screen.dart' show formatTimestampShort;

class OfflineScreen extends StatefulWidget {
  const OfflineScreen({super.key, required this.deps});

  final FilesDependencies deps;

  @override
  State<OfflineScreen> createState() => _OfflineScreenState();
}

class _OfflineScreenState extends State<OfflineScreen> {
  AppLocalizations get l10n => AppLocalizations.of(context)!;
  FilesDependencies get deps => widget.deps;

  void _reload() => setState(() {});

  Future<void> _checkUpdates(OfflineRetained record) async {
    try {
      await deps.client.filesStat(
        rootId: deps.rootId,
        path: record.path,
        objectToken: record.objectTokenAtCapture,
      );
      await deps.offline.markDrift(deps.rootId, record.path, null);
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text(l10n.unchangedDone)),
        );
      }
    } on ApiError catch (e) {
      // The captured observation no longer holds. The local copy stays;
      // the record is marked; replacing/releasing is the user's choice
      // (file detail sheet flow). A 404 means the object is gone.
      await deps.offline.markDrift(deps.rootId, record.path, e.code.name);
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(
            content: Text(e.status == 404
                ? l10n.fileGoneFromServer
                : formatRefusal(l10n.errorPrefix, e.code.name, e.message)),
          ),
        );
      }
    } on Exception {
      if (mounted) {
        ScaffoldMessenger.of(context).showSnackBar(
          SnackBar(content: Text(l10n.connectionFailed)),
        );
      }
    }
    _reload();
  }

  Future<void> _release(OfflineRetained record) async {
    await deps.offline.release(deps.rootId, record.path);
    _reload();
  }

  @override
  Widget build(BuildContext context) {
    final retained = deps.offline.retained;
    final listings = deps.offline.listings;
    return Scaffold(
      appBar: AppBar(title: Text(l10n.offlineTitle)),
      body: retained.isEmpty && listings.isEmpty
          ? Center(child: Text(l10n.offlineEmpty))
          : ListView(
              children: [
                if (retained.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.all(16),
                    child: Text(l10n.offlineFilesSection,
                        style: Theme.of(context).textTheme.titleSmall),
                  ),
                for (final r in retained)
                  ListTile(
                    leading: const Icon(Icons.offline_pin),
                    title: Text(r.name),
                    subtitle: Text(
                      '${r.path}\n'
                      '${l10n.localCopyLabel}: ${formatBytes(r.bytesOnDisk)} · '
                      '${formatTimestampShort(r.retainedAt)}'
                      '${r.driftCode != null ? '\n${l10n.driftBadge} (${r.driftCode})' : ''}',
                    ),
                    isThreeLine: true,
                    trailing: Row(mainAxisSize: MainAxisSize.min, children: [
                      IconButton(
                        tooltip: l10n.refreshEntryAction,
                        icon: const Icon(Icons.refresh),
                        onPressed: () => _checkUpdates(r),
                      ),
                      IconButton(
                        tooltip: l10n.releaseAction,
                        icon: const Icon(Icons.delete_outline),
                        onPressed: () => _release(r),
                      ),
                    ]),
                  ),
                if (listings.isNotEmpty)
                  Padding(
                    padding: const EdgeInsets.all(16),
                    child: Text(l10n.offlineCachedDirs,
                        style: Theme.of(context).textTheme.titleSmall),
                  ),
                for (final l in listings)
                  ListTile(
                    leading: const Icon(Icons.folder_copy_outlined),
                    title: Text(FilesWire.wireToDisplayPath(l.path)),
                    subtitle: Text(
                      '${formatTimestampShort(l.capturedAt)} · '
                      '${l.entries.length} 项'
                      '${l.complete ? '' : ' ·…'}',
                    ),
                  ),
              ],
            ),
    );
  }
}
