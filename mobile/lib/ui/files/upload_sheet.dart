/*
 * Upload sheet (naslo-0t4.5.4): the destination-confirm + progress +
 * typed-outcome surface over UploadEngine's five-step orchestration.
 *
 * Presentation rules (三态, never collapsed):
 *  - committed: the server's publishedPath rendered;
 *  - failed: the typed refusal VERBATIM, no retry button (the server's
 *    answer stands; the user re-decides by re-invoking);
 *  - UNCERTAIN: a first-class state with the HEAD offset evidence and the
 *    server-named adjudication channel (CONFIRM / ABANDON). Never
 *    rendered as success, never a re-commit button.
 * Stopping is a cooperative PAUSE (UploadStopMode.keep, naslo-x9bz): the
 * server session stays at its frontier and a {uid, digest} bookmark is
 * persisted (UploadResumeStore) - the sheet's next start resumes from the
 * server frontier instead of aborting. A session the server no longer
 * holds (idle GC / ABANDON) is a proven-closed fact: the bookmark is
 * removed so the next invocation is a fresh create, never a retry against
 * a dead session (T5 bounded re-create semantics).
 */
import 'dart:io' show File, FileSystemException;

import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../theme.dart';
import '../../src/api/api_error.dart';
import '../../src/api/nasd_client.dart' show TusUploadError;
import '../../src/files/files_wire.dart';
import '../../src/files/transfer_hub.dart';
import '../../src/files/upload_engine.dart';
import '../../src/files/upload_resume_store.dart';
import 'files_deps.dart';

class UploadSheet extends StatefulWidget {
  const UploadSheet({
    super.key,
    required this.deps,
    required this.draft,
    required this.targetDisplay,
  });

  final FilesDependencies deps;
  final UploadDraft draft;
  final String targetDisplay;

  @override
  State<UploadSheet> createState() => _UploadSheetState();
}

class _UploadSheetState extends State<UploadSheet> {
  UploadPhase _phase = UploadPhase.digest;
  int _sent = 0;
  int _total = 0;
  bool _running = false;
  bool _stopped = false;
  String? _error; // verbatim refusal
  UploadCommitted? _committed;
  UploadUncertain? _uncertain;
  String? _sessionReport; // adjudicate / re-read rendering
  UploadResumeAnchor? _anchor;
  late final UploadResumeStore _resumeStore;

  @override
  void dispose() {
    _stopped = true;
    super.dispose();
  }

  AppLocalizations get l10n => AppLocalizations.of(context)!;
  FilesDependencies get deps => widget.deps;

  @override
  void initState() {
    super.initState();
    _total = _localFileSize();
    _resumeStore = UploadResumeStore(deps.documentsDir);
    try {
      _anchor = _resumeStore.read(widget.draft);
    } on Object catch (error) {
      _error = error.toString();
    }
  }

  int _localFileSize() {
    try {
      return File(widget.draft.localPath).lengthSync();
    } on FileSystemException {
      return 0;
    }
  }

  Future<void> _start() async {
    if (_running) return;
    final strings = l10n;
    setState(() {
      _running = true;
      _error = null;
      _committed = null;
      _uncertain = null;
      _sessionReport = null;
      _stopped = false;
    });
    final hub = deps.hub;
    final recordId = hub.start(
      kind: TransferKind.upload,
      name: widget.draft.fileName,
      total: _total,
    );
    final engine = UploadEngine(client: deps.client);
    engine.onSessionOpened = (uid, digest) {
      _anchor = UploadResumeAnchor(
        draft: widget.draft,
        uid: uid,
        digest: digest,
      );
      _resumeStore.save(_anchor!);
    };
    UploadResult result;
    try {
      void progress(UploadProgress p) {
        if (mounted) {
          setState(() {
            _phase = p.phase;
            _sent = p.sent;
            _total = p.totalSize;
          });
        }
        hub.patch(recordId, sent: p.sent, total: p.totalSize);
      }

      final anchor = _anchor;
      result = anchor == null
          ? await engine.run(
              widget.draft,
              onProgress: progress,
              shouldStop: () => _stopped,
              stopMode: UploadStopMode.keep,
            )
          : await engine.resume(
              widget.draft,
              uid: anchor.uid,
              expectedDigest: anchor.digest,
              onProgress: progress,
              shouldStop: () => _stopped,
              stopMode: UploadStopMode.keep,
            );
    } on UploadPaused catch (paused) {
      hub.patch(
        recordId,
        state: TransferState.paused,
        detail: strings.uploadPaused,
      );
      if (mounted) {
        setState(() {
          _running = false;
          _sent = paused.frontier;
          _sessionReport = l10n.uploadPaused;
        });
      }
      return;
    } on UploadLocalError catch (e) {
      // Local preconditions (vanished file, invalid name): a local fact,
      // rendered as such - never dressed up as a server answer.
      hub.patch(recordId, state: TransferState.failed, detail: e.message);
      if (mounted) {
        setState(() {
          _running = false;
          _error = e.message;
        });
      }
      return;
    } on Object catch (e) {
      // A client bug must surface, never hang the sheet as "running".
      // The typed paths above are the contract; this is the honest
      // catch-all with the raw fact.
      hub.patch(recordId, state: TransferState.failed, detail: e.toString());
      if (mounted) {
        setState(() {
          _running = false;
          _error = e.toString();
        });
      }
      return;
    }
    switch (result) {
      case final UploadCommitted c:
        try {
          _resumeStore.remove(widget.draft);
          _anchor = null;
        } on Object catch (error) {
          if (mounted) setState(() => _sessionReport = error.toString());
        }
        hub.patch(
          recordId,
          state: TransferState.committed,
          sent: _total,
          detail: c.result.publishedPath,
        );
        if (mounted) setState(() => _committed = c);
      case final UploadUncertain u:
        hub.patch(
          recordId,
          state: TransferState.uncertain,
          sent: _total,
          detail: u.code,
        );
        if (mounted) setState(() => _uncertain = u);
      case final UploadFailed f:
        final text = switch (f.error) {
          ApiError e => formatRefusal(
            strings.errorPrefix,
            e.code.name,
            e.message,
          ),
          TusUploadError e => formatRefusal(
            strings.errorPrefix,
            e.code,
            e.message,
          ),
          _ => f.error.toString(),
        };
        hub.patch(recordId, state: TransferState.failed, detail: text);
        if (mounted) setState(() => _error = text);
      case final UploadSessionClosed c:
        // resume() can report this; run() never does. Rendered verbatim.
        // Proven-closed session (idle GC / ABORT): the bookmark can never
        // resume again, so it is removed (observed) - the next invocation
        // is a fresh create, never a retry against a dead uid (T5
        // session-closed semantics).
        try {
          _resumeStore.remove(widget.draft);
          _anchor = null;
        } on Object catch (error) {
          if (mounted) setState(() => _sessionReport = error.toString());
        }
        final text = formatRefusal(strings.errorPrefix, c.code, c.message);
        hub.patch(recordId, state: TransferState.failed, detail: text);
        if (mounted) setState(() => _error = text);
    }
    if (mounted) setState(() => _running = false);
  }

  /// Step 5 user actions over the UNCERTAIN session. Each renders the
  /// server's answer verbatim; none re-commits.
  Future<void> _checkState() async {
    final uid = _uncertain?.uid;
    if (uid == null) {
      if (mounted) setState(() => _sessionReport = l10n.uploadNoResource);
      return;
    }
    try {
      final offset = await deps.client.tusHead(uid);
      if (!mounted) return;
      setState(
        () => _sessionReport = l10n.uploadOffsetUncertain(
          offset.offset,
          offset.totalSize,
        ),
      );
    } on ApiError catch (e) {
      if (mounted) {
        setState(
          () => _sessionReport = formatRefusal(
            l10n.errorPrefix,
            e.code.name,
            e.message,
          ),
        );
      }
    } on TusUploadError catch (e) {
      if (mounted) {
        setState(
          () => _sessionReport = formatRefusal(
            l10n.errorPrefix,
            e.code,
            e.message,
          ),
        );
      }
    } on Exception {
      if (mounted) setState(() => _sessionReport = l10n.connectionFailed);
    }
  }

  Future<void> _adjudicate({required bool confirm}) async {
    final uid = _uncertain?.uid;
    if (uid == null) return;
    try {
      final view = await deps.client.uploadAdjudicate(
        uid,
        confirm ? 'CONFIRM' : 'ABANDON',
      );
      if (!mounted) return;
      // The adjudicated session is terminal: its bookmark can never be
      // resumed again. Removed (observed) regardless of the verdict -
      // CONFIRM proved the commit, ABANDON killed the intent.
      try {
        _resumeStore.remove(widget.draft);
        _anchor = null;
      } on Object catch (error) {
        setState(() => _sessionReport = error.toString());
      }
      setState(() {
        _sessionReport = '${l10n.uploadSessionState}: ${view.state.name}';
        if (view.state == gen.UploadSessionViewStateEnum.COMMITTED) {
          _uncertain = null;
        }
      });
    } on ApiError catch (e) {
      if (mounted) {
        setState(
          () => _sessionReport = formatRefusal(
            l10n.errorPrefix,
            e.code.name,
            e.message,
          ),
        );
      }
    } on Exception {
      if (mounted) setState(() => _sessionReport = l10n.connectionFailed);
    }
  }

  @override
  Widget build(BuildContext context) {
    final draft = widget.draft;
    return Padding(
      padding: EdgeInsets.only(
        left: NasloSpacing.lg,
        right: NasloSpacing.lg,
        top: NasloSpacing.lg,
        bottom: MediaQuery.of(context).viewInsets.bottom + NasloSpacing.xl,
      ),
      // 长文件名 / 多状态块 / 键盘弹起时,Sheet 内容会超出可用高度:无滚动
      // 容器的 Column 直接 RenderFlex 溢出(内容裁切 + 溢出条纹)。包一层
      // SingleChildScrollView 让 Sheet 在任意内容高度下都可完整操作。
      child: SingleChildScrollView(
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.stretch,
          children: [
            Text(
              l10n.uploadTitle(widget.targetDisplay),
              style: Theme.of(context).textTheme.titleMedium,
            ),
            const SizedBox(height: 8),
            ListTile(
              leading: const Icon(Icons.insert_drive_file_outlined),
              title: Text(draft.fileName),
              subtitle: Text(formatBytes(_total)),
            ),
            if (!FilesWire.isValidFileName(draft.fileName))
              Padding(
                padding: const EdgeInsets.only(bottom: 8),
                child: Text(
                  l10n.uploadInvalidFile,
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
              ),
            if (_running || _phase != UploadPhase.digest || _sent > 0) ...[
              LinearProgressIndicator(
                value: _total > 0 ? (_sent / _total).clamp(0.0, 1.0) : null,
              ),
              const SizedBox(height: 4),
              Text('${formatBytes(_sent)} / ${formatBytes(_total)}'),
            ],
            if (_error != null)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Text(
                  _error!,
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
              ),
            if (_sessionReport != null && _uncertain == null)
              Text(_sessionReport!),
            if (_committed != null)
              Padding(
                padding: const EdgeInsets.symmetric(vertical: 8),
                child: Text(
                  '${_committed!.result.state}'
                  '\n${l10n.uploadPublishedPath}: ${_committed!.result.publishedPath}',
                ),
              ),
            if (_uncertain != null) ...[
              Text(
                l10n.uploadUncertainTitle,
                style: TextStyle(
                  color: Theme.of(context).colorScheme.secondary,
                  fontWeight: FontWeight.w600,
                ),
              ),
              Text(l10n.uploadUncertainBody),
              if (_uncertain!.uid == null) Text(l10n.uploadNoResource),
              Text('${_uncertain!.code} — ${_uncertain!.message}'),
              if (_sessionReport != null) Text(_sessionReport!),
              if (_uncertain!.uid != null)
                Wrap(
                  spacing: 8,
                  children: [
                    TextButton(
                      onPressed: _checkState,
                      child: Text(l10n.uploadCheckState),
                    ),
                    TextButton(
                      onPressed: () => _adjudicate(confirm: true),
                      child: Text(l10n.adjudicateConfirm),
                    ),
                    TextButton(
                      onPressed: () => _adjudicate(confirm: false),
                      child: Text(l10n.adjudicateAbandon),
                    ),
                  ],
                ),
            ],
            const SizedBox(height: 8),
            Row(
              children: [
                if (!_running &&
                    _committed == null &&
                    _error == null &&
                    _uncertain == null)
                  Expanded(
                    child: FilledButton(
                      onPressed: FilesWire.isValidFileName(draft.fileName)
                          ? _start
                          : null,
                      child: Text(
                        _anchor == null
                            ? l10n.confirmUpload
                            : l10n.resumeUpload,
                      ),
                    ),
                  ),
                if (_running)
                  Expanded(
                    child: OutlinedButton(
                      onPressed: () => setState(() => _stopped = true),
                      child: Text(l10n.pauseUpload),
                    ),
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
