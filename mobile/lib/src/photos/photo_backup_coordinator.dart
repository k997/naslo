import 'dart:async' show unawaited;

import 'package:flutter/foundation.dart' show defaultTargetPlatform, TargetPlatform;
import 'package:flutter/services.dart';

import '../api/api_error.dart';
import '../api/nasd_client.dart';
import '../files/files_wire.dart' show FilesWire;
import '../files/upload_engine.dart';
import '../secure/nas_credential_vault.dart';
import '../nas/nas_registry.dart';
import '../nas/nas_session.dart';
import 'device_conditions.dart';
import 'photo_backup_runner.dart';
import 'photo_backup_store.dart';
import 'photo_source.dart';

/// Real background photo upload (naslo-qn3e).
///
/// Owns the upload queue's execution so it no longer depends on the photo
/// page staying open: the screen keeps owning the drain while it is
/// foreground and resumed; once the app leaves the foreground the
/// BACKGROUND mechanism takes over (Android foreground service of type
/// dataSync, user-initiated; iOS background URLSession), and the queue
/// keeps draining inside the execution window the OS grants.
///
/// Hard rules this coordinator keeps:
///   - ONE queue, ONE engine: the same PhotoBackupStore is the fact
///     source and the same TUS engine does the legs — no second queue,
///     no parallel consumer (the runner's drain guard plus the explicit
///     [owner] handoff serialize foreground/background execution).
///   - NO unauthenticated identity in the background: the background
///     session rehydrates from the SAME vault record the foreground
///     session uses, probes liveness first, and a dead session refuses
///     the background run (never uploads with a stale identity, never
///     bypasses session revocation).
///   - NO fabricated capability: the platform reports whether the
///     mechanism was actually accepted; the UI renders that fact, never
///     a registration as an ability.

class PhotoBackupCoordinator {
  PhotoBackupCoordinator({
    required this.store,
    required this.sessionFactory,
    required this.vault,
    required this.registry,
    required this.instanceId,
    required this.source,
    required this.conditions,
    required this.powerProbe,
    required this.scratchDir,
    this.chunkSize,
    MethodChannel? channel,
  }) : _channel = channel ?? const MethodChannel('dev.naslo/photos-backup');

  final PhotoBackupStore store;
  final NasSessionFactory sessionFactory;
  final NasCredentialVault vault;
  final NasRegistry registry;
  final String instanceId;
  final PhotoSource source;
  final ExecutionConditions conditions;
  final PowerStateProbe powerProbe;
  final String scratchDir;
  final int? chunkSize;

  final MethodChannel _channel;

  /// Who owns the drain right now. The screen sets [ownerScreen] while it
  /// is open and resumed; the background mechanism sets [ownerBackground]
  /// when the platform accepted the run. Exactly one owner at a time —
  /// the handoff is explicit, never a race.
  PhotoBackupOwner _owner = PhotoBackupOwner.screen;
  PhotoBackupOwner get owner => _owner;

  PhotoBackupRunner? _runner;
  NasdClient? _client;

  /// Rows the iOS native background session currently owns: handed over and
  /// not yet reported back. A row's tus legs are being walked natively, so
  /// the foreground drain SKIPS it — a second consumer would open a
  /// parallel session for the same asset (naslo-21cc3). Rows are released
  /// on the native receipt and on disarm (cancel).
  final Set<String> _nativeRows = <String>{};

  /// True only for the duration of an iOS handoff: the foreground pass is
  /// stopped cooperatively (keep mode, anchors intact) and awaited BEFORE
  /// any queued row crosses the bridge. Android never sets it — the
  /// dataSync service only grants the execution window and the Dart runner
  /// stays the single consumer.
  bool _handoffBarrier = false;

  /// Whether the platform accepted the background mechanism (the ONLY
  /// fact the capability card may render as "background accepted").
  bool _backgroundArmed = false;
  bool get backgroundArmed => _backgroundArmed;

  /// The last platform refusal, verbatim (why the background run was not
  /// accepted — rendered, never guessed).
  String? backgroundRefusal;

  /// naslo-hqiy0: the notification's progress counter. The Android service
  /// renders `done / total` from the Dart-side queue facts - the platform
  /// owns the notification, the queue owns the numbers. Fired once per
  /// settled row (a drain step) and once per native receipt.
  void _reportProgress() {
    if (!_backgroundArmed) return;
    final tasks = store.tasks;
    final done = tasks
        .where((t) =>
            t.status == PhotoBackupStatus.committed ||
            t.status == PhotoBackupStatus.failed ||
            t.status == PhotoBackupStatus.uncertain)
        .length;
    final total = tasks.length;
    unawaited(() async {
      try {
        await _channel.invokeMethod<void>('progress', {
          'done': done,
          'total': total,
        });
      } on PlatformException {
        // The tick is an observation; a platform refusal never changes the
        // queue facts.
      } on MissingPluginException {
        // Not wired on this platform: iOS has no counter notification.
      }
    }());
  }

  /// The live runner (the screen binds to the SAME instance the
  /// background mechanism drives — one consumer by construction).
  PhotoBackupRunner get runner {
    final existing = _runner;
    if (existing != null) return existing;
    final client = _client;
    if (client == null) {
      throw StateError('photo backup coordinator: no session client');
    }
    final created = PhotoBackupRunner(
      store: store,
      client: client,
      source: source,
      conditions: conditions,
      powerProbe: powerProbe,
      scratchDir: scratchDir,
      chunkSize: chunkSize,
    )
      // naslo-21cc3: the ONE drain right is handed over explicitly. While
      // the handoff barrier or the native ownership holds, a foreground
      // pass is a no-op and the native rows are skipped.
      ..drainPermitted = (() => !_handoffBarrier)
      ..skipAssets = (() => _nativeRows)
      // naslo-hqiy0: every settled row (and the end of a pass) refreshes
      // the notification counter from the queue facts.
      ..onQueueStep = _reportProgress;
    _runner = created;
    return created;
  }

  /// Binds the live (foreground) session client. The screen calls this
  /// when its session opens; the background path rehydrates its own (the
  /// live session stays owned by the session owner).
  void bindLiveClient(NasdClient client) {
    _client = client;
    // Materialize the shared runner now so its owner gate is live even
    // before the first drain call.
    runner;
  }

  void ownerScreen() {
    _owner = PhotoBackupOwner.screen;
    // The handoff barrier is deliberately NOT cleared here: if a foreground
    // resume lands mid-handoff, the rows being forwarded are still crossing
    // the bridge and must not be raced. Native rows stay skipped until
    // their own receipts arrive.
  }

  /// Hands execution to the background mechanism. The owner gate closes
  /// BEFORE anything crosses the bridge; on iOS the in-flight foreground
  /// leg is awaited until it yields at its server frontier (naslo-21cc3),
  /// so the queued rows this method forwards are provably untouched by
  /// the foreground consumer. On Android the dataSync service only adds
  /// the execution window to the SAME Dart runner - no second consumer
  /// exists, so the running pass simply continues.
  ///
  /// Returns the platform's verbatim refusal when the run was not
  /// accepted (the caller renders it; nothing is armed and the foreground
  /// owner is restored).
  Future<String?> ownerBackground() async {
    if (_backgroundArmed) {
      _owner = PhotoBackupOwner.background;
      return null;
    }
    final previous = _owner;
    _owner = PhotoBackupOwner.background;
    if (defaultTargetPlatform == TargetPlatform.iOS) {
      // The native uploader becomes the ONE consumer: stop the foreground
      // pass cooperatively (keep mode - rows keep their anchors) and wait
      // for it to yield before any row crosses the bridge.
      _handoffBarrier = true;
      await _runner?.settled;
    }
    final refusal = await _armBackground();
    _handoffBarrier = false;
    if (refusal != null && _nativeRows.isEmpty && _owner != previous) {
      _owner = previous;
    }
    return refusal;
  }

  Future<String?> _armBackground() async {
    final session = await _rehydrate();
    if (session == null) {
      backgroundRefusal = 'photo backup: the NAS session is not available in the background';
      return backgroundRefusal;
    }
    try {
      if (defaultTargetPlatform == TargetPlatform.iOS) {
        return await enqueueBackground();
      }
      final accepted = await _channel.invokeMethod<bool>('start');
      if (accepted != true) {
        backgroundRefusal = 'photo backup: the platform did not accept the background run';
        return backgroundRefusal;
      }
    } on PlatformException catch (e) {
      backgroundRefusal = e.message ?? 'photo backup: background run refused';
      return backgroundRefusal;
    } on MissingPluginException {
      backgroundRefusal = 'photo backup: background run is not wired on this platform';
      return backgroundRefusal;
    }
    _backgroundArmed = true;
    backgroundRefusal = null;
    _owner = PhotoBackupOwner.background;
    _channel.setMethodCallHandler(_onPlatformCall);
    return null;
  }

  /// Stops the background mechanism (the user's explicit stop; the queue
  /// and its server-side anchors stay — stopping is not deleting).
  ///
  /// On iOS the stop must also CANCEL the native background tasks and
  /// release their row ownership (naslo-21cc3): otherwise the native
  /// session keeps walking tus legs while the foreground owner resumes the
  /// same rows — the double consumption this ticket removes.
  Future<void> stopBackground() async {
    if (!_backgroundArmed) {
      // The user can stop while a handoff is still in flight; release the
      // ownership facts either way.
      _releaseNativeOwnership();
      return;
    }
    final ios = defaultTargetPlatform == TargetPlatform.iOS;
    try {
      await _channel.invokeMethod<void>(ios ? 'cancel' : 'stop');
    } on PlatformException {
      // The stop request itself failed: the local fact (not armed) still
      // holds; the service stops itself when the queue drains.
    } on MissingPluginException {
      // Not wired: nothing to stop.
    }
    _backgroundArmed = false;
    _releaseNativeOwnership();
    if (_owner == PhotoBackupOwner.background) _owner = PhotoBackupOwner.screen;
    _channel.setMethodCallHandler(null);
  }

  /// Drops the iOS native ownership facts (tasks cancelled or the handoff
  /// refused): every row becomes available work for the foreground owner
  /// again.
  void _releaseNativeOwnership() {
    _nativeRows.clear();
    _handoffBarrier = false;
  }

  /// iOS background path (naslo-qn3e): hand each queued row to the native
  /// background URLSession uploader. The materialized LOCAL file plus the
  /// request facts the live session already holds (base URL, root id,
  /// target path, size, cookie header, CSRF token) cross the bridge —
  /// never the queue itself. The native side walks the TUS legs and
  /// reports per-task state back; the store stays the fact source.
  Future<String?> enqueueBackground() async {
    final client = _client;
    if (client == null) {
      backgroundRefusal = 'photo backup: no live session for the background handoff';
      return backgroundRefusal;
    }
    // The session cookies are Path=/api (the API's own scope): the header
    // must be read under that path, not the bare base URL.
    final uri = client.baseUrl;
    final apiUri = uri.replace(path: '${uri.path}/api/');
    final cookies = client.jar.cookiesFor(apiUri)
        .map((c) => '${c.name}=${c.value}')
        .join('; ');
    final csrf = client.jar.valueFor(apiUri, 'naslo_csrf') ?? '';
    if (cookies.isEmpty || csrf.isEmpty) {
      backgroundRefusal = 'photo backup: the session has no usable credentials';
      return backgroundRefusal;
    }
    final queued = store.tasks
        .where((t) => t.status == PhotoBackupStatus.queued)
        .where((t) => !_nativeRows.contains(t.assetId))
        .toList(growable: false);
    if (queued.isEmpty) {
      backgroundRefusal = 'photo backup: the queue is empty';
      return backgroundRefusal;
    }
    for (final task in queued) {
      try {
        final asset = PhotoAsset(
          id: task.assetId,
          fileName: task.fileName,
          byteSize: task.byteSize,
          modifiedAtMs: task.modifiedAtMs,
        );
        final localPath = await source.materialize(asset, scratchDir);
        // naslo-jjmh: the native uploader walks the tus legs on its own,
        // so the destination folder must already exist (the server never
        // auto-creates; the publish fail-closes on an absent parent). It
        // is ensured HERE, over the live session's client, before the
        // handoff; a row that cannot be ensured fails typed locally and
        // the handoff continues with the rest.
        final ensureRootId = task.targetRootId;
        if (ensureRootId != null && task.targetDirWire.isNotEmpty) {
          try {
            await ensureUploadTargetDir(
              client,
              rootId: ensureRootId,
              wireDir: task.targetDirWire,
            );
          } on ApiError catch (e) {
            await store.patch(
              task.assetId,
              status: PhotoBackupStatus.failed,
              localCode: PhotoQueueLocalCodes.targetDirUnavailable,
              errorCode: e.code.name,
              errorMessage: e.message,
            );
            continue;
          } on Exception {
            await store.patch(
              task.assetId,
              status: PhotoBackupStatus.failed,
              localCode: PhotoQueueLocalCodes.targetDirUnavailable,
            );
            continue;
          }
        }
        final target = '${task.targetDirWire}/${task.fileName}';
        final accepted = await _channel.invokeMethod<bool>('enqueue', {
          'taskId': task.assetId,
          'filePath': localPath,
          'baseUrl': uri.toString(),
          'rootId': task.targetRootId ?? '',
          'targetRel': target,
          'totalSize': task.byteSize,
          'cookie': cookies,
          'csrf': csrf,
        });
        if (accepted != true) {
          // The platform answered without accepting the task: nothing was
          // handed over, the row stays queued and the refusal is typed.
          backgroundRefusal = 'photo backup: the platform did not accept the background handoff';
          return backgroundRefusal;
        }
        // The native session owns this row from now on: the foreground
        // pass must skip it until the native receipt settles it
        // (naslo-21cc3 - a queued row being walked natively is NOT
        // available work).
        _nativeRows.add(task.assetId);
      } on PlatformException catch (e) {
        backgroundRefusal = e.message ?? 'photo backup: background handoff refused';
        return backgroundRefusal;
      } on MissingPluginException {
        backgroundRefusal = 'photo backup: background transfer is not wired on this platform';
        return backgroundRefusal;
      } on PhotoSourceException catch (e) {
        // The local copy could not be materialized: the row fails locally
        // (nothing was sent) and the run continues with the next row.
        await store.patch(
          task.assetId,
          status: PhotoBackupStatus.failed,
          localCode: e.code,
          errorMessage: e.message,
        );
      }
    }
    _backgroundArmed = true;
    backgroundRefusal = null;
    _owner = PhotoBackupOwner.background;
    // The iOS branch of ownerBackground() returns through here before the
    // registration at the bottom of ownerBackground(): without this line the
    // native uploader's receipts (taskState / sessionEventsFinished) find no
    // Dart handler and the queue state machine never learns what the native
    // session already transferred (rows stay queued; the next foreground
    // drain re-uploads whole assets).
    _channel.setMethodCallHandler(_onPlatformCall);
    return null;
  }

  /// Rehydrates the session for background use: the SAME vault record the
  /// foreground uses, restored into a fresh jar and probed for liveness.
  /// A dead/revoked session returns null — the background run refuses
  /// (never uploads with an unproven identity).
  Future<NasSession?> _rehydrate() async {
    final live = sessionFactory.live(instanceId);
    if (live != null) return live;
    final instance = await _instance();
    if (instance == null) return null;
    NasSession? session;
    try {
      session = sessionFactory.open(instance);
      final record = await vault.load(instanceId);
      if (record == null) return null;
      session.jar.restore(record.cookies, boundTo: instance.baseUrl);
      final alive = await session.client.sessionAlive();
      if (!alive) return null;
    } on Object {
      return null;
    }
    return session;
  }

  Future<NasInstance?> _instance() async {
    try {
      await registry.load();
      for (final instance in registry.instances) {
        if (instance.id == instanceId) return instance;
      }
      return null;
    } on Object {
      return null;
    }
  }

  /// The native background uploader's per-task report (iOS). `committed`
  /// means the FRONTIER reached the total — the Dart side re-reads the
  /// server state before settling the row (an OS-reported end is never a
  /// publish proof); `interrupted` keeps the row queued with its anchors;
  /// `failed` is the typed verdict with the reason verbatim.
  Future<void> _onTaskState(Map args) async {
    final taskId = args['taskId'] as String?;
    final state = args['state'] as String?;
    if (taskId == null || state == null) return;
    final reason = args['reason'] as String?;
    switch (state) {
      case 'committed':
        // Re-read the server session state through the engine: only the
        // proven publish settles committed.
        final task = store.taskFor(taskId);
        final uid = task?.sessionUid;
        if (task == null || uid == null) return;
        final engine = UploadEngine(
          client: _client!,
          chunkSize: chunkSize ?? FilesWire.maxChunkBytes,
        );
        try {
          final view = await engine.adjudicate(uid, confirm: true);
          await store.patch(
            taskId,
            status: PhotoBackupStatus.committed,
            revision: view.revision,
            clearError: true,
            publishedPath: view.targetPath ?? '',
          );
        } on Exception {
          // The read-back itself failed: the row STAYS uncertain with the
          // evidence; nothing is folded.
          await store.patch(
            taskId,
            status: PhotoBackupStatus.uncertain,
            errorMessage: reason ?? 'the publish read-back failed',
          );
        }
      case 'interrupted':
        // The native session let the row go (window ended / transport):
        // the row stays queued with its anchors and becomes available work
        // for the foreground owner again (naslo-21cc3).
        await store.patch(taskId, status: PhotoBackupStatus.queued);
      case 'failed':
        await store.patch(
          taskId,
          status: PhotoBackupStatus.failed,
          errorMessage: reason ?? 'the background transfer failed',
        );
    }
    // The native receipt ENDS this row's native ownership: whatever the
    // verdict, the native tus session is no longer walking it, so the
    // foreground drain must be able to select it again.
    _nativeRows.remove(taskId);
    _reportProgress();
  }

  /// Test seam: the platform-call handler (the tests drive the native
  /// side's reports through it).
  Future<void> onPlatformCallForTest(MethodCall call) => _onPlatformCall(call);

  /// Platform → Dart: the native uploader's reports. The platform never
  /// carries queue facts; it carries per-task state and the session-end
  /// signal.
  Future<void> _onPlatformCall(MethodCall call) async {
    final args = (call.arguments ?? const <Object, Object?>{}) as Map;
    switch (call.method) {
      case 'taskState':
        await _onTaskState(args);
      case 'sessionEventsFinished':
        // The system finished the background-session events: Dart
        // reconciled; replay the captured completion so the system can
        // snapshot again.
        try {
          await _channel.invokeMethod<void>('replaySessionCompletion');
        } on MissingPluginException {
          // Not wired: nothing to replay.
        } on PlatformException {
          // The replay failed: the system keeps its own timeout.
        }
      default:
        break;
    }
  }

  void dispose() {
    _channel.setMethodCallHandler(null);
    _runner?.dispose();
    _runner = null;
    // The background session is the coordinator's own (the live one is
    // closed by the session owner); closing a rehydrated session here is
    // the only owner it has.
    _client = null;
  }
}

/// Who owns the queue drain (the explicit foreground/background handoff).
enum PhotoBackupOwner { screen, background }
