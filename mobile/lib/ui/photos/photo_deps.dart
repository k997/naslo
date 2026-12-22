/*
 * Per-instance photo backup composition (naslo-0t4.5.6): what the backup
 * screen needs behind constructors, built when a NAS opens. Mirrors
 * ui/files/files_deps.dart: the store lives in the instance's documents
 * directory (isolation by directory boundary), materialized asset copies
 * live in the instance's CACHE directory (OS-purgeable scratch - a
 * materialized copy is never a retention fact), and the platform seams
 * (album source, background probe, power probe) are app-level: the photo
 * library and the OS execution conditions belong to the DEVICE, not to a
 * NAS session.
 *
 * LIFETIME (naslo-pf09t): the store, the execution conditions and the
 * runner/coordinator are SESSION-scoped - the home shell owns exactly ONE
 * [PhotoBackupSession] per open NAS and disposes it with the session. The
 * backup page is a VIEW over that runtime: opening it loads and drains,
 * closing it neither stops the drain nor mints a second writer over the
 * same photo_backup.json. A quick reopen therefore finds the same
 * in-memory queue (the orphan-drain / double-store race the ticket names),
 * while a real process restart still goes through the disk load exactly
 * like before.
 */
import 'dart:async' show unawaited;

import '../../src/api/nasd_client.dart';
import '../../src/nas/nas_registry.dart';
import '../../src/nas/nas_session.dart';
import '../../src/secure/nas_credential_vault.dart';
import '../../src/photos/device_conditions.dart';
import '../../src/photos/photo_backup_coordinator.dart';
import '../../src/photos/photo_backup_runner.dart';
import '../../src/photos/photo_backup_store.dart';
import '../../src/photos/photo_source.dart';

/// Resolves the per-instance photo backup storage (store directory +
/// scratch directory). Injectable so tests pin isolation with throwaway
/// dirs; null = storage unavailable (the UI refuses queueing with a
/// local message, never fakes it).
typedef PhotoBackupStoreResolver = Future<PhotoBackupStorage?> Function(
    NasInstance instance);

class PhotoBackupStorage {
  PhotoBackupStorage({required this.store, required this.scratchDir});

  final PhotoBackupStore store;

  /// Per-instance scratch for materialized asset copies.
  final String scratchDir;
}

/// The LIVE photo-backup runtime of one open NAS session (naslo-pf09t).
///
/// ONE queue writer, ONE drain owner: the store, the conditions and the
/// runner (or its background coordinator) are created here and live until
/// the session ends. The page never constructs or disposes them.
class PhotoBackupSession {
  PhotoBackupSession({
    required this.instance,
    required this.client,
    required this.storage,
    required this.source,
    required this.backgroundProbe,
    required this.powerProbe,
    this.chunkSize,
    this.sessionFactory,
    this.vault,
    this.registry,
  }) : conditions = ExecutionConditions(
          background: BackgroundExecutionMode.unbound,
          power: const PowerState(powerSaveMode: null, unbound: true),
        ) {
    final factory = sessionFactory;
    final vaultSeam = vault;
    final registrySeam = registry;
    if (factory != null && vaultSeam != null && registrySeam != null) {
      final coordinator = PhotoBackupCoordinator(
        store: store,
        sessionFactory: factory,
        vault: vaultSeam,
        registry: registrySeam,
        instanceId: instance.id,
        source: source,
        conditions: conditions,
        powerProbe: powerProbe,
        scratchDir: storage.scratchDir,
        chunkSize: chunkSize,
      )..bindLiveClient(client);
      _coordinator = coordinator;
      _runner = coordinator.runner;
    } else {
      _runner = PhotoBackupRunner(
        store: store,
        client: client,
        source: source,
        conditions: conditions,
        powerProbe: powerProbe,
        scratchDir: storage.scratchDir,
        chunkSize: chunkSize,
      );
    }
  }

  final NasInstance instance;
  final NasdClient client;
  final PhotoBackupStorage storage;

  /// The native library seam (unbound in the shipped build - typed
  /// refusal, honest screen copy; the platform channel is the real-device
  /// leg).
  final PhotoSource source;

  /// The OS execution-condition seams (both unbound in the shipped build).
  final BackgroundExecutionProbe backgroundProbe;
  final PowerStateProbe powerProbe;

  /// Test override for the engine chunk budget.
  final int? chunkSize;

  /// naslo-qn3e: the headless-session seams the background coordinator
  /// rehydrates with (all nullable: absent = no background session
  /// source, the screen keeps the screen-scoped runner).
  final NasSessionFactory? sessionFactory;
  final NasCredentialVault? vault;
  final NasRegistry? registry;

  /// The live execution-condition facts the page renders.
  final ExecutionConditions conditions;

  PhotoBackupCoordinator? _coordinator;
  late final PhotoBackupRunner _runner;
  bool _loaded = false;
  bool _disposed = false;

  PhotoBackupStore get store => storage.store;

  /// The coordinator when the headless-session seams are wired (the
  /// background arm path); null = the honest foreground-only build.
  PhotoBackupCoordinator? get coordinator => _coordinator;

  /// The ONE runner instance of this session (the page binds to it; the
  /// background mechanism drives the same instance).
  PhotoBackupRunner get runner => _runner;

  bool get loaded => _loaded;

  /// Boot order (idempotent): persistent facts first (load + restart
  /// normalization), then the power observation, THEN a drain whose gate
  /// is fresh. A second page open reuses the already-loaded queue and
  /// never re-normalizes under a live drain.
  Future<void> ensureLoaded() async {
    if (_loaded || _disposed) return;
    await store.load();
    // naslo-pf09t: normalize ONLY when nothing is running. On a first open
    // that is trivially true; the guard keeps the invariant explicit for
    // any caller that races a page open with an in-flight pass.
    if (!runner.draining) await runner.normalizeAfterRestart();
    _loaded = true;
  }

  /// One foreground drain pass. The completion observation (naslo-hqiy0):
  /// an armed background mechanism is stopped as soon as the queue is
  /// provably empty (rows and anchors stay - stopping is not deleting).
  /// The Android dataSync service otherwise keeps its ongoing notification
  /// alive forever after the last row.
  Future<void> drain() async {
    await runner.drain();
    final coordinator = _coordinator;
    if (coordinator != null &&
        coordinator.backgroundArmed &&
        store.pendingCount == 0) {
      await coordinator.stopBackground();
    }
  }

  /// The app left the foreground: the background mechanism takes over when
  /// armed, otherwise the current leg stops at the server frontier (keep
  /// mode). The queue keeps its anchors; nothing is deleted.
  void appBackgrounded() {
    final coordinator = _coordinator;
    if (coordinator != null && coordinator.backgroundArmed) {
      unawaited(coordinator.ownerBackground());
    } else {
      runner.pauseOnBackground();
    }
  }

  /// The app is foreground again: the drain right returns to the screen
  /// owner and a fresh pass re-observes the conditions.
  void appResumed() {
    _coordinator?.ownerScreen();
    runner.resumeFromBackground();
    unawaited(drain());
  }

  /// Keep-pauses the queue and waits for the in-flight leg to yield at its
  /// server frontier. The session owner calls this BEFORE tearing the
  /// transport down (logout / 401): rows stay queued with their anchors
  /// instead of failing as transport errors born of our own close
  /// (naslo-0cx7x).
  Future<void> pauseAndSettle() async {
    if (_disposed) return;
    runner.pauseForTeardown();
    await runner.settled;
  }

  /// Session end (logout / remove-NAS / app teardown). The in-flight leg
  /// stops cooperatively in keep mode and the objects are released only
  /// after it yields, so no callback ever touches a disposed notifier.
  Future<void> dispose() async {
    if (_disposed) return;
    _disposed = true;
    await pauseAndSettle();
    final coordinator = _coordinator;
    if (coordinator != null) {
      // The session owns the platform run: ending it releases the
      // execution window (naslo-hqiy0 ② - the page is no longer the owner,
      // so the armed mechanism cannot outlive it).
      await coordinator.stopBackground();
      coordinator.dispose();
    } else {
      _runner.dispose();
    }
    conditions.dispose();
    store.dispose();
  }
}

/// The session-scoped runtimes, keyed by instance id (naslo-pf09t). One
/// entry while a NAS session is open; the app root uses it to pause the
/// queue before tearing a session's transport down, the home shell to
/// reach the SAME runtime its backup page renders.
class PhotoBackupSessionRegistry {
  final Map<String, PhotoBackupSession> _byInstance = {};
  final Map<String, Future<PhotoBackupSession?>> _opening = {};

  PhotoBackupSession? of(String instanceId) => _byInstance[instanceId];

  /// Publishes a session runtime the shell just created, so the app root
  /// can pause it before tearing the transport down (naslo-0cx7x).
  void attach(PhotoBackupSession session) {
    _byInstance[session.instance.id] = session;
  }

  /// Returns the instance's ONE runtime, creating it through [create] at
  /// most once - a page reopen or a shell rebuild during the creation is
  /// handed the same future instead of minting a second store/runner.
  Future<PhotoBackupSession?> open({
    required String instanceId,
    required Future<PhotoBackupSession?> Function() create,
  }) {
    final existing = _byInstance[instanceId];
    if (existing != null) return Future<PhotoBackupSession?>.value(existing);
    final opening = _opening[instanceId];
    if (opening != null) return opening;
    final future = create().then((session) {
      if (session != null) _byInstance[instanceId] = session;
      return session;
    });
    _opening[instanceId] = future;
    future.whenComplete(() => _opening.remove(instanceId));
    return future;
  }

  /// Removes and disposes the instance's runtime (session end).
  Future<void> close(String instanceId) async {
    final session = _byInstance.remove(instanceId);
    await session?.dispose();
  }

  /// Keep-pauses the instance's queue and waits for the in-flight leg to
  /// yield - the teardown ordering hook (naslo-0cx7x): the transport is
  /// closed only AFTER the leg stopped at its server frontier.
  Future<void> pauseForTeardown(String instanceId) async {
    await _byInstance[instanceId]?.pauseAndSettle();
  }
}
