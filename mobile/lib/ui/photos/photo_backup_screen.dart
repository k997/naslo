/*
 * Photo backup screen (naslo-0t4.5.6, T5): the persistent queue's surface.
 *
 * The screen renders THREE HONEST FACT CARDS before any queue affordance
 * (acceptance: 权限、后台限制和节电状态如实呈现;不承诺无限后台执行):
 *
 *   access      - the OBSERVED PhotoAccessState (granted / limited /
 *                 denied / unbound). Unbound - the shipped build - is a
 *                 first-class rendering: picking refuses typed with the
 *                 real-device-leg copy, no fake picker is offered.
 *   background  - the OBSERVED BackgroundExecutionMode. Every wording
 *                 says what the OS actually allows and that unlimited
 *                 background execution is never promised; unbound says
 *                 foreground-only explicitly.
 *   power       - the OBSERVED power-save state, tri-state; ON pauses the
 *                 queue (the runner's own gate) and the banner says so;
 *                 unknown renders "unknown", never a fabricated normal.
 *
 * LIFETIME (naslo-pf09t): this widget is a VIEW over a session-scoped
 * [PhotoBackupSession] (one store, one runner, one drain owner). Opening
 * the page hydrates and drains; closing it (dispose) resumes nothing and
 * destroys nothing - the queue keeps running under the session, so a
 * reopen can never race a second store or a second drain over the same
 * photo_backup.json. Stopping is an explicit user action (pause, or the
 * background switch).
 *
 * UNCERTAIN rows render the server evidence verbatim with the server-
 * named adjudication channel (CONFIRM/ABANDON); failed rows render the
 * verbatim refusal or the typed local reason; committed rows render the
 * publishedPath. Nothing is folded.
 */
import 'dart:async' show unawaited;

import 'package:flutter/material.dart';

import '../../l10n/app_localizations.dart';
import '../../src/files/files_roots.dart';
import '../../src/photos/device_conditions.dart';
import '../../src/photos/photo_backup_runner.dart';
import '../../src/photos/photo_backup_store.dart';
import '../../src/photos/photo_source.dart';
import '../files/files_deps.dart' show formatBytes, formatRefusal;
import '../files/root_picker.dart';
import 'photo_deps.dart';

class PhotoBackupScreen extends StatefulWidget {
  const PhotoBackupScreen({super.key, required this.session});

  /// The session-scoped runtime this page renders (naslo-pf09t). The page
  /// never creates or disposes it.
  final PhotoBackupSession session;

  @override
  State<PhotoBackupScreen> createState() => _PhotoBackupScreenState();
}

class _PhotoBackupScreenState extends State<PhotoBackupScreen> {
  late final Listenable _events;

  /// The last OBSERVED library access (null = the bootstrap read has not
  /// landed yet - rendered as loading, never guessed).
  PhotoAccessState? _access;
  bool _booting = true;

  AppLocalizations get l10n => AppLocalizations.of(context)!;
  PhotoBackupSession get session => widget.session;
  PhotoBackupStore get store => session.store;
  PhotoBackupRunner get _runner => session.runner;
  ExecutionConditions get _conditions => session.conditions;

  @override
  void initState() {
    super.initState();
    _events = Listenable.merge([store, _runner, _conditions]);
    unawaited(_bootstrap());
  }

  @override
  void dispose() {
    // The page owns NOTHING but its own listeners: the runtime keeps its
    // queue and its drain (naslo-pf09t). An armed background mechanism
    // keeps running; a foreground-only build keeps the pass under the
    // session until the session ends or the user pauses.
    super.dispose();
  }

  /// Boot order: persistent facts first (the session loads once), then the
  /// three observations (access, background, power), THEN the foreground
  /// drain - the power gate is fresh before the first leg.
  Future<void> _bootstrap() async {
    await session.ensureLoaded();
    try {
      final access = await session.source.ensureAccess();
      if (mounted) setState(() => _access = access);
    } on PhotoSourceException {
      // An ensureAccess refusal is the observed state, not a crash.
      if (mounted) setState(() => _access = PhotoAccessState.denied);
    }
    try {
      _conditions.update(background: await session.backgroundProbe.inspect());
    } on Exception {
      // A probe failure is not a capability fact: the unbound rendering
      // (the honest default) stands.
    }
    await _runner.observePower();
    if (mounted) setState(() => _booting = false);
    unawaited(session.drain());
  }

  void _note(String text) {
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(text)));
  }

  /// The pick flow: typed refusals for unbound/denied (no fake picker),
  /// then the session's root resolution (naslo-i6yt - single root direct,
  /// several by name, none/failed typed), then the seam album/asset
  /// browser, dedup-counted enqueue, and a foreground drain.
  Future<void> _pickAndEnqueue() async {
    final access = _access;
    if (access == null || access == PhotoAccessState.unbound) {
      _note(l10n.photoAccessUnbound);
      return;
    }
    if (access == PhotoAccessState.denied) {
      _note(l10n.photoAccessDenied);
      return;
    }
    final outcome = await resolveFilesRoots(session.client);
    if (!mounted) return;
    String? rootId;
    switch (outcome) {
      case FilesRootsReady(:final roots):
        if (roots.length == 1) {
          rootId = roots.single.id;
          break;
        }
        final chosen = await showFilesRootPicker(context, roots);
        if (!mounted) return;
        rootId = chosen?.id;
      case FilesRootsRefused(:final error):
        _note(formatRefusal(l10n.errorPrefix, error.code.name, error.message));
        return;
      case FilesRootsUnreachable():
        _note(l10n.connectionFailed);
        return;
      case FilesRootsEmpty():
        _note(l10n.filesNoRoots);
        return;
    }
    if (rootId == null) return; // picker dismissed
    final List<PhotoAlbum> albums;
    try {
      final listed = await session.source.albums();
      // The "every album" selector is the binding's synthetic entry (the
      // native side answers it with the unfiltered listing); the count is
      // the listed albums' sum, never an invented number.
      albums = [
        PhotoAlbum(
          id: allPhotosAlbumId,
          name: l10n.photoAllPhotos,
          assetCount:
              listed.fold<int>(0, (sum, a) => sum + a.assetCount),
        ),
        ...listed,
      ];
    } on PhotoSourceException catch (e) {
      _note(e.message);
      return;
    }
    if (!mounted) return;
    final selection = await showModalBottomSheet<_PhotoSelection>(
      context: context,
      isScrollControlled: true,
      builder: (_) => _PhotoPickerSheet(source: session.source, albums: albums),
    );
    if (selection == null || selection.assets.isEmpty) return;
    var fresh = 0;
    var queuedDupes = 0;
    var committedDupes = 0;
    for (final asset in selection.assets) {
      final existing = store.taskFor(asset.id);
      if (existing != null) {
        // 已知资产不重复入队;已备份的说明已备份(dedup key = assetId)。
        if (existing.status == PhotoBackupStatus.committed) {
          committedDupes += 1;
        } else {
          queuedDupes += 1;
        }
        continue;
      }
      await store.enqueue(
        assetId: asset.id,
        fileName: asset.fileName,
        byteSize: asset.byteSize,
        modifiedAtMs: asset.modifiedAtMs,
        targetRootId: rootId,
        targetDirWire: selection.targetDirWire,
      );
      fresh += 1;
    }
    _note(
      [
        if (fresh > 0) l10n.photoEnqueued(fresh),
        if (queuedDupes > 0) l10n.photoAlreadyQueuedNote,
        if (committedDupes > 0) l10n.photoCommittedReselectNote,
      ].join(' '),
    );
    unawaited(session.drain());
  }

  Future<void> _removeRow(PhotoBackupTask task) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogCtx) => AlertDialog(
        content: Text(l10n.photoRemoveConfirm),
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
    if (confirmed == true) await store.remove(task.assetId);
  }

  /// The explicit stop (naslo-hqiy0 ②): disarm the platform mechanism and
  /// pause the queue. Closing the page never stops anything by itself
  /// (naslo-pf09t), so this button is the user's stop.
  Future<void> _stopAll() async {
    final coordinator = session.coordinator;
    if (coordinator != null) await coordinator.stopBackground();
    _runner.pause(PhotoQueuePause.user);
    await session.drain(); // a paused pass yields immediately
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(title: Text(l10n.photoBackupTitle)),
      body: ListenableBuilder(
        listenable: _events,
        builder: (context, _) => ListView(
          padding: const EdgeInsets.all(16),
          children: [
            _accessCard(context),
            _conditionsCard(context),
            if (_runner.pauseReason != PhotoQueuePause.none)
              _pauseBanner(context),
            const SizedBox(height: 8),
            FilledButton.icon(
              icon: const Icon(Icons.photo_library_outlined),
              label: Text(l10n.photoSelectAction),
              onPressed: _booting ? null : _pickAndEnqueue,
            ),
            const Divider(height: 24),
            Row(
              children: [
                Expanded(
                  child: Text(
                    l10n.photoQueueLabel,
                    style: Theme.of(context).textTheme.titleMedium,
                  ),
                ),
                if (_runner.draining)
                  TextButton.icon(
                    icon: const Icon(Icons.pause_circle_outline, size: 18),
                    label: Text(l10n.photoPauseAction),
                    onPressed: () => _runner.pause(PhotoQueuePause.user),
                  ),
                TextButton.icon(
                  icon: const Icon(Icons.stop_circle_outlined, size: 18),
                  label: Text(l10n.photoStopAction),
                  onPressed: _stopAll,
                ),
              ],
            ),
            if (store.tasks.isEmpty && !_runner.draining)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 24),
                child: Center(child: Text(l10n.photoQueueEmpty)),
              )
            else
              for (final task in store.tasks) _queueRow(context, task),
          ],
        ),
      ),
    );
  }

  Widget _accessCard(BuildContext context) {
    final (icon, text) = switch (_access) {
      PhotoAccessState.granted => (
        Icons.verified_user_outlined,
        l10n.photoAccessGranted,
      ),
      PhotoAccessState.limited => (
        Icons.photo_filter_outlined,
        l10n.photoAccessLimited,
      ),
      PhotoAccessState.denied => (Icons.block_outlined, l10n.photoAccessDenied),
      PhotoAccessState.unbound => (
        Icons.extension_off_outlined,
        l10n.photoAccessUnbound,
      ),
      null => (Icons.hourglass_empty, l10n.loading),
    };
    return _factCard(
      context,
      icon: icon,
      label: l10n.photoAccessLabel,
      value: text,
    );
  }

  Widget _conditionsCard(BuildContext context) {
    final backgroundText = switch (_conditions.background) {
      BackgroundExecutionMode.unbound => l10n.photoBackgroundUnbound,
      BackgroundExecutionMode.foregroundOnly =>
        l10n.photoBackgroundForegroundOnly,
      BackgroundExecutionMode.budgetedBackground =>
        l10n.photoBackgroundBudgeted,
    };
    final powerText = switch (_conditions.power.powerSaveMode) {
      true => l10n.photoPowerOn,
      false => l10n.photoPowerOff,
      null => l10n.photoPowerUnknown,
    };
    final card = _factCard(
      context,
      icon: Icons.battery_saver_outlined,
      label: l10n.photoBackgroundLabel,
      value: backgroundText,
      extraLabel: l10n.photoPowerLabel,
      extraValue: powerText,
    );
    final coordinator = session.coordinator;
    if (coordinator == null) return card;
    // naslo-qn3e: the REAL arm switch. Flipping it asks the platform for
    // the execution window; the platform's typed refusal renders verbatim
    // (the switch stays off), and the capability text only ever reports
    // what the OS actually granted.
    return Column(
      children: [
        card,
        SwitchListTile(
          secondary: const Icon(Icons.cloud_upload_outlined),
          title: Text(l10n.photoBackgroundArm),
          subtitle: Text(
            coordinator.backgroundArmed
                ? l10n.photoBackgroundArmed
                : l10n.photoBackgroundArmHint,
          ),
          value: coordinator.backgroundArmed,
          onChanged: (value) => value ? _armBackground() : _disarmBackground(),
        ),
      ],
    );
  }

  Future<void> _armBackground() async {
    final coordinator = session.coordinator;
    if (coordinator == null) return;
    final refusal = await coordinator.ownerBackground();
    if (!mounted) return;
    if (refusal != null) _note(refusal);
    setState(() {});
    // The observed mode re-reads from the platform (the service-running
    // fact is the only background claim).
    try {
      _conditions.update(
        background: await session.backgroundProbe.inspect(),
      );
    } on Exception {
      // A probe failure is not a capability fact.
    }
    if (mounted) setState(() {});
  }

  Future<void> _disarmBackground() async {
    final coordinator = session.coordinator;
    if (coordinator == null) return;
    await coordinator.stopBackground();
    if (!mounted) return;
    setState(() {});
    try {
      _conditions.update(
        background: await session.backgroundProbe.inspect(),
      );
    } on Exception {
      // A probe failure is not a capability fact.
    }
    if (mounted) setState(() {});
  }

  Widget _pauseBanner(BuildContext context) {
    final text = switch (_runner.pauseReason) {
      PhotoQueuePause.user => l10n.photoQueuePausedUser,
      PhotoQueuePause.powerSaver => l10n.photoQueuePausedPower,
      PhotoQueuePause.backgrounded => l10n.photoQueuePausedBackground,
      PhotoQueuePause.none => '',
    };
    return Card(
      margin: const EdgeInsets.only(top: 8),
      color: Theme.of(context).colorScheme.surfaceContainerHighest,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 12, vertical: 4),
        child: Row(
          children: [
            Expanded(child: Text(text)),
            // user: resumeByUser + drain. power/background: the drain
            // entry IS the re-observation - if power save is still on,
            // the gate keeps the pause (honest); if it cleared (or the
            // app is foreground again), the queue continues.
            TextButton(
              onPressed: () {
                if (_runner.pauseReason == PhotoQueuePause.user) {
                  _runner.resumeByUser();
                }
                if (_runner.pauseReason == PhotoQueuePause.backgrounded) {
                  _runner.resumeFromBackground();
                }
                unawaited(session.drain());
              },
              child: Text(l10n.photoResumeAction),
            ),
          ],
        ),
      ),
    );
  }

  Widget _queueRow(BuildContext context, PhotoBackupTask task) {
    final statusText = switch (task.status) {
      PhotoBackupStatus.queued => l10n.photoStatusQueued,
      PhotoBackupStatus.active => l10n.photoStatusActive,
      PhotoBackupStatus.committed => l10n.photoStatusCommitted,
      PhotoBackupStatus.uncertain => l10n.photoStatusUncertain,
      PhotoBackupStatus.failed => l10n.photoStatusFailed,
    };
    final icon = switch (task.status) {
      PhotoBackupStatus.queued => Icons.schedule_outlined,
      PhotoBackupStatus.active => Icons.cloud_upload_outlined,
      PhotoBackupStatus.committed => Icons.check_circle_outline,
      PhotoBackupStatus.uncertain => Icons.help_outline,
      PhotoBackupStatus.failed => Icons.error_outline,
    };
    final detailLines = <String>[
      '$statusText · ${formatBytes(task.byteSize)}',
      if (task.status == PhotoBackupStatus.committed)
        if (task.publishedPath != null && task.publishedPath!.isNotEmpty)
          task.publishedPath!,
      if (task.status == PhotoBackupStatus.failed) _failureLine(task),
      if (task.status == PhotoBackupStatus.uncertain)
        if (task.errorCode != null)
          formatRefusal(
            l10n.errorPrefix,
            task.errorCode!,
            task.errorMessage ?? '',
          ),
    ];
    return ListTile(
      leading: Icon(icon),
      title: Text(task.fileName),
      subtitle: Column(
        crossAxisAlignment: CrossAxisAlignment.start,
        children: [
          for (final line in detailLines) Text(line),
          if (task.status == PhotoBackupStatus.uncertain)
            if (task.sessionUid == null)
              Text(l10n.uploadNoResource)
            else
              Wrap(
                spacing: 8,
                children: [
                  TextButton(
                    onPressed: () => unawaited(
                      _runner.adjudicate(task.assetId, confirm: true),
                    ),
                    child: Text(l10n.adjudicateConfirm),
                  ),
                  TextButton(
                    onPressed: () => unawaited(
                      _runner.adjudicate(task.assetId, confirm: false),
                    ),
                    child: Text(l10n.adjudicateAbandon),
                  ),
                ],
              ),
        ],
      ),
      isThreeLine: detailLines.length > 1,
      trailing: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          if (task.status == PhotoBackupStatus.failed)
            IconButton(
              tooltip: l10n.photoRetryAction,
              icon: const Icon(Icons.refresh),
              onPressed: () => unawaited(_runner.retry(task.assetId)),
            ),
          IconButton(
            tooltip: l10n.photoRemoveAction,
            icon: const Icon(Icons.delete_outline),
            onPressed: () => unawaited(_removeRow(task)),
          ),
        ],
      ),
    );
  }

  /// Failed rows: a typed LOCAL reason reads as the local-fact copy; a
  /// server refusal renders VERBATIM (never rewritten). A row can carry
  /// both (naslo-jjmh: the destination-folder ensure failed with a typed
  /// server refusal) - the actionable copy first, the evidence below it.
  String _failureLine(PhotoBackupTask task) {
    final local = task.localCode;
    if (local != null) {
      final copy = switch (local) {
        PhotoQueueLocalCodes.assetGone => l10n.photoLocalAssetGone,
        PhotoQueueLocalCodes.assetChanged => l10n.photoLocalAssetChanged,
        PhotoQueueLocalCodes.rootUnresolved => l10n.photoLocalRootUnresolved,
        PhotoQueueLocalCodes.targetDirUnavailable =>
          l10n.photoLocalTargetDirUnavailable,
        _ => l10n.photoLocalUnreadable,
      };
      final line = '${l10n.photoLocalFailureLabel}: $copy';
      if (task.errorCode != null) {
        return '$line\n${formatRefusal(
          l10n.errorPrefix,
          task.errorCode!,
          task.errorMessage ?? '',
        )}';
      }
      return line;
    }
    if (task.errorCode != null) {
      return formatRefusal(
        l10n.errorPrefix,
        task.errorCode!,
        task.errorMessage ?? '',
      );
    }
    return l10n.photoLocalUnreadable;
  }

  Widget _factCard(
    BuildContext context, {
    required IconData icon,
    required String label,
    required String value,
    String? extraLabel,
    String? extraValue,
  }) {
    return Card(
      margin: const EdgeInsets.only(bottom: 8),
      child: Padding(
        padding: const EdgeInsets.all(12),
        child: Column(
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Row(
              children: [
                Icon(icon, size: 18),
                const SizedBox(width: 8),
                Text(label, style: Theme.of(context).textTheme.titleSmall),
              ],
            ),
            const SizedBox(height: 4),
            Text(value),
            if (extraLabel != null && extraValue != null) ...[
              const SizedBox(height: 8),
              Text(extraLabel, style: Theme.of(context).textTheme.titleSmall),
              const SizedBox(height: 4),
              Text(extraValue),
            ],
          ],
        ),
      ),
    );
  }
}

class _PhotoSelection {
  _PhotoSelection({required this.assets, required this.targetDirWire});

  final List<PhotoAsset> assets;
  final String targetDirWire;
}

/// The album/asset browser over the PhotoSource seam. The REAL device leg
/// (PhotoKit/MediaStore listing) plugs in behind the seam; this browser is
/// the loopback-testable half and keeps asset identity (opaque platform
/// ids) as the enqueue contract. A library of tens of thousands pages
/// through the seam (never loads whole); selections survive paging.
class _PhotoPickerSheet extends StatefulWidget {
  const _PhotoPickerSheet({required this.source, required this.albums});

  final PhotoSource source;
  final List<PhotoAlbum> albums;

  @override
  State<_PhotoPickerSheet> createState() => _PhotoPickerSheetState();
}

/// One page of the album listing (the seam's paging budget).
const int _photoPickerPage = 100;

class _PhotoPickerSheetState extends State<_PhotoPickerSheet> {
  late String _albumId = widget.albums.first.id;
  final Set<String> _selected = {};
  final TextEditingController _dir = TextEditingController(text: 'photos');
  final List<PhotoAsset> _assets = [];
  bool _loading = true;
  bool _loadingMore = false;
  bool _hasMore = true;
  String? _error;
  final ScrollController _scroll = ScrollController();

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    _scroll.addListener(_maybeLoadMore);
    unawaited(_loadAlbum());
  }

  @override
  void dispose() {
    _scroll.removeListener(_maybeLoadMore);
    _scroll.dispose();
    _dir.dispose();
    super.dispose();
  }

  void _maybeLoadMore() {
    if (!_scroll.hasClients || _loadingMore || !_hasMore) return;
    final position = _scroll.position;
    if (position.pixels >= position.maxScrollExtent - 200) {
      unawaited(_loadMore());
    }
  }

  Future<void> _loadAlbum() async {
    setState(() {
      _assets.clear();
      _hasMore = true;
      _loading = true;
      _error = null;
    });
    await _loadMore();
  }

  Future<void> _loadMore() async {
    if (_loadingMore || !_hasMore) return;
    setState(() => _loadingMore = true);
    try {
      final page = await widget.source.assets(
        _albumId,
        offset: _assets.length,
        limit: _photoPickerPage,
      );
      if (!mounted) return;
      setState(() {
        _assets.addAll(page);
        _hasMore = page.length >= _photoPickerPage;
        _loading = false;
        _loadingMore = false;
        _error = null;
      });
    } on PhotoSourceException catch (e) {
      if (!mounted) return;
      setState(() {
        _loading = false;
        _loadingMore = false;
        _error = e.message;
      });
    }
  }

  void _submit() {
    // Display-style leading slashes fold to the wire root-relative form
    // (no other normalization: the server's typed path refusal stands).
    var wire = _dir.text.trim();
    while (wire.startsWith('/')) {
      wire = wire.substring(1);
    }
    // The selection rides the assets the pages actually loaded; a
    // selection id with no loaded row (an album switch) is dropped.
    final byId = {for (final a in _assets) a.id: a};
    Navigator.pop(
      context,
      _PhotoSelection(
        assets: [
          for (final id in _selected)
            if (byId[id] != null) byId[id]!,
        ],
        targetDirWire: wire,
      ),
    );
  }

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: EdgeInsets.only(
        left: 16,
        right: 16,
        top: 16,
        bottom: MediaQuery.of(context).viewInsets.bottom + 24,
      ),
      child: Column(
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(
            l10n.photoSelectAlbumsTitle,
            style: Theme.of(context).textTheme.titleMedium,
          ),
          const SizedBox(height: 8),
          DropdownButtonFormField<String>(
            initialValue: _albumId,
            items: [
              for (final album in widget.albums)
                DropdownMenuItem(
                  value: album.id,
                  child: Text('${album.name} (${album.assetCount})'),
                ),
            ],
            onChanged: (value) {
              if (value == null || value == _albumId) return;
              setState(() {
                _albumId = value;
                _selected.clear();
              });
              unawaited(_loadAlbum());
            },
          ),
          const SizedBox(height: 8),
          if (_error != null)
            Text(
              _error!,
              style: TextStyle(color: Theme.of(context).colorScheme.error),
            )
          else if (_loading)
            const Padding(
              padding: EdgeInsets.all(16),
              child: Center(child: CircularProgressIndicator()),
            )
          else
            Flexible(
              child: ListView.separated(
                controller: _scroll,
                shrinkWrap: true,
                itemCount: _assets.length + (_hasMore ? 1 : 0),
                separatorBuilder: (_, _) => const Divider(height: 1),
                itemBuilder: (context, index) {
                  if (index >= _assets.length) {
                    return Padding(
                      padding: const EdgeInsets.all(12),
                      child: Center(
                        child: _loadingMore
                            ? const SizedBox(
                                width: 18,
                                height: 18,
                                child: CircularProgressIndicator(
                                    strokeWidth: 2),
                              )
                            : TextButton(
                                onPressed: () => unawaited(_loadMore()),
                                child: Text(l10n.photoLoadMore),
                              ),
                      ),
                    );
                  }
                  final asset = _assets[index];
                  return CheckboxListTile(
                    value: _selected.contains(asset.id),
                    title: Text(asset.fileName),
                    // byteSize is display metadata; a platform that does
                    // not expose it (iOS) reports 0 - never invented.
                    subtitle: Text(asset.byteSize > 0
                        ? formatBytes(asset.byteSize)
                        : l10n.photoSizeUnknown),
                    onChanged: (checked) {
                      final on = checked ?? false;
                      setState(() {
                        on
                            ? _selected.add(asset.id)
                            : _selected.remove(asset.id);
                      });
                    },
                  );
                },
              ),
            ),
          const SizedBox(height: 8),
          TextField(
            controller: _dir,
            decoration: InputDecoration(
              labelText: l10n.photoTargetDirLabel,
              border: const OutlineInputBorder(),
            ),
          ),
          const SizedBox(height: 8),
          FilledButton(
            onPressed: _selected.isEmpty ? null : _submit,
            child: Text(l10n.photoEnqueueAction),
          ),
        ],
      ),
    );
  }
}
