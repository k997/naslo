/*
 * App root view (naslo-awk ⑦): the multi-NAS list and the phase machine
 * that owns ONE active NasSession at a time.
 *
 * Phases: list -> (open NAS) -> login -> home. The active session's 401
 * event seam (web client.ts on401 twin) is the ONLY server-driven way
 * back: any authz-epoch refusal tears the session down (vault record
 * cleared, session closed) and lands on the NAS list - the same end
 * state as an explicit logout, so a racing 401 epoch stays idempotent.
 * Local hygiene
 * (a dead RESTORED cookie found by the rehydration probe) is NOT a 401
 * event - the probe suppresses the seam and cleans up directly.
 *
 * Composition is manual DI (NasloAppDependencies); every platform touch
 * (prefs, secure storage, biometrics, cache dirs) sits behind the seam
 * interfaces, so this view is host-testable end to end.
 */
import 'dart:async';

import 'package:flutter/material.dart';

import '../src/nas/nas_registry.dart';
import '../src/nas/nas_session.dart';
import '../src/push/pending_tap.dart';
import '../src/push/push_devices.dart';
import '../src/secure/nas_credential_vault.dart';
import '../src/bio/local_unlock.dart';
import '../src/api/unauthorized_events.dart';
import '../naslo_app.dart';
import 'add_nas_sheet.dart';
import 'home_screen.dart';
import 'login_screen.dart';
import 'sessions_screen.dart';
import '../l10n/app_localizations.dart';

enum AppPhase { list, login, home, sessions }

class NasloAppView extends StatefulWidget {
  const NasloAppView({super.key, required this.dependencies});

  final NasloAppDependencies dependencies;

  @override
  State<NasloAppView> createState() => _NasloAppViewState();
}

class _NasloAppViewState extends State<NasloAppView> {
  /// Who the server said this principal is at the last login (display
  /// only, memory only). Unknown after a restart - the home screen then
  /// shows the CURRENT session row instead, which every rehydration can
  /// obtain from GET /api/v1/account/sessions.
  LoginResponse? _identity;

  NasInstance? _active;
  NasSession? _session;
  UnauthorizedSubscription? _unauthorizedSub;
  AppPhase _phase = AppPhase.list;
  bool _registryLoaded = false;
  bool _opening = false;

  /// UNCERTAIN-probe outcome (connection failed during rehydration): the
  /// stored credentials stay in the vault; the banner explains the state.
  String? _rehydrationError;

  /// T7 (naslo-0t4.5.8): the per-session push device coordinator (null
  /// while no session is open) and the pending notification-tap intent.
  PushDeviceCoordinator? _pushCoordinator;
  PendingNotificationTap? _pendingTap;
  Future<void> _tapWork = Future<void>.value();

  NasRegistry get _registry => widget.dependencies.registry;
  NasCredentialVault get _vault => widget.dependencies.vault;
  NasSessionFactory get _sessions => widget.dependencies.sessions;
  UnlockGate get _unlockGate => widget.dependencies.unlockGate;

  @override
  void initState() {
    super.initState();
    widget.dependencies.pendingTaps.addListener(_onPushTap);
    _tapWork = _bootstrap();
  }

  void _onPushTap() {
    _tapWork = _tapWork.then((_) => _bootstrap());
  }

  /// Registry load + pending notification-tap routing (naslo-0t4.5.8):
  /// a cold-start tap lands on the registry entry it names and rides the
  /// SAME gated rehydration as a manual open - the intent never carries a
  /// URL, the target is the user-configured address. An intent pointing
  /// at a removed NAS is consumed (typed note).
  Future<void> _bootstrap() async {
    await _registry.load();
    await widget.dependencies.pendingTaps.load();
    if (!mounted) return;
    final tap = widget.dependencies.pendingTaps.current;
    if (tap != null) {
      final instance = _registry.byId(tap.instanceId);
      if (instance != null) {
        Navigator.of(context).popUntil((route) => route.isFirst);
        setState(() {
          _registryLoaded = true;
          _pendingTap = tap;
          // Remove the authenticated view before running the biometric and
          // server gates again, including warm taps on the current NAS.
          _phase = AppPhase.login;
        });
        await _openNas(instance);
        return;
      }
      // The intent points at a removed NAS: consume it (typed note).
      final note = l10n.pendingTapInstanceGone;
      await widget.dependencies.pendingTaps.clear();
      if (mounted) {
        ScaffoldMessenger.of(context)
            .showSnackBar(SnackBar(content: Text(note)));
      }
    }
    if (mounted) setState(() => _registryLoaded = true);
  }

  @override
  void dispose() {
    widget.dependencies.pendingTaps.removeListener(_onPushTap);
    _unauthorizedSub?.call();
    super.dispose();
  }

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  /// The 401 authz-epoch seam: the SERVER revoked this session (or it
  /// died idling). Tear down everything local and land on the NAS list -
  /// the same end state as an explicit logout or a current-session
  /// revoke, so a racing 401 epoch (several in-flight calls answering
  /// together) stays idempotent. Landing on the login phase here would
  /// dereference the torn-down _session (naslo-6i3m: full-screen crash).
  Future<void> _handleUnauthorized() async {
    final instance = _active;
    if (instance == null) return;
    await _teardownLocal(instance);
    if (mounted) setState(() => _phase = AppPhase.list);
  }

  /// Local cleanup ONLY (no server calls): vault record gone, cookie jar
  /// gone, live session closed. §11.2: removing a NAS or ending a session
  /// never leaves credential material behind. The push REGISTRATION
  /// record is deliberately kept: it documents a server-side row that
  /// may still exist (only a proven deregistration clears it).
  ///
  /// naslo-0cx7x ②: the photo queue is keep-PAUSED and awaited BEFORE the
  /// transport closes. Closing first makes the in-flight leg's request fail
  /// as a transport error and the row is marked `failed` - the honest
  /// outcome of our own teardown is "paused at the server frontier", not a
  /// fabricated upload failure.
  Future<void> _teardownLocal(NasInstance instance) async {
    _unauthorizedSub?.call();
    _unauthorizedSub = null;
    _pushCoordinator = null;
    await widget.dependencies.photoSessions.pauseForTeardown(instance.id);
    await _vault.clear(instance.id);
    _session?.jar.clear();
    _sessions.close(instance.id);
    _session = null;
    _identity = null;
    // naslo-pf09t: the session-scoped photo runtime ends with the session
    // (its queue rows/anchors stay on disk untouched).
    await widget.dependencies.photoSessions.close(instance.id);
    // naslo-sykx: unsaved edit drafts belong to the ending session's
    // account. Best-effort (a failed clear keeps them locally readable,
    // which is honest storage, not a security grant).
    try {
      await widget.dependencies.editDraftsCleaner?.call(instance);
    } on Exception {
      // 清理失败不阻断登出。
    }
  }

  /// Opens a NAS: subscribe the 401 seam, rehydrate the stored session
  /// behind the biometric gate, probe it, then land on home or login.
  Future<void> _openNas(NasInstance instance) async {
    if (_opening) return;
    _opening = true;
    _rehydrationError = null;
    try {
      // naslo-0cx7x ①: switching NAS must not leak the previous session.
      // The factory keeps every opened session by id, so opening a
      // DIFFERENT instance previously closed nothing - the old HttpClient
      // (keep-alive sockets) and its still-valid cookies survived until
      // process end. Close every non-target live session first; its vault
      // record and on-disk data stay (a switch is not a logout).
      _sessions.closeAllExcept(instance.id);
      final session = _sessions.open(instance);
      _unauthorizedSub?.call();
      _unauthorizedSub = session.events.subscribe((_) => _handleUnauthorized());
      _pushCoordinator = PushDeviceCoordinator(
        client: session.client,
        instanceId: instance.id,
        registry: widget.dependencies.pushRegistry,
        tokens: widget.dependencies.deviceTokenSource,
      );
      setState(() {
        _active = instance;
        _session = session;
      });

      // Seam ⑤: the gate only unlocks LOCAL stored credentials. It never
      // talks to the server and never stands in for the A1 login.
      final granted = await _unlockGate.grantLocalAccess(
        reason: l10n.biometricUnlockReason,
      );
      var landed = false;
      if (granted) {
        final record = await _vault.load(instance.id);
        if (record != null) {
          session.jar.restore(record.cookies, boundTo: instance.baseUrl);
          // sessionAlive suppresses the 401 event: a dead restored cookie
          // is local hygiene, not an authz epoch (see file header).
          // Tri-state: only a 401 answer is PROOF the stored session is
          // dead (vault cleared). A transport failure is UNCERTAIN - the
          // stored credentials stay put and the login screen carries the
          // connection error (retry keeps the restore path alive).
          try {
            final alive = await session.client.sessionAlive();
            if (alive) {
              if (mounted) setState(() => _phase = AppPhase.home);
              landed = true;
            } else {
              await _vault.clear(instance.id);
              session.jar.clear();
            }
          } on Exception {
            if (mounted) {
              setState(() => _rehydrationError = l10n.connectionFailed);
            }
          }
        }
      }
      if (!landed && mounted) setState(() => _phase = AppPhase.login);
    } finally {
      _opening = false;
    }
  }

  /// Login succeeded (fresh credentials in the jar): persist the session
  /// snapshot into the SECURE store and enter home.
  Future<void> _onLoginSuccess(LoginResponse identity) async {
    _identity = identity;
    final instance = _active!;
    await _vault.saveJar(instance.id, _session!.jar);
    if (mounted) setState(() => _phase = AppPhase.home);
  }

  Future<void> _logout() async {
    final instance = _active;
    if (instance == null) return;
    final session = _session;
    String? pushNote;
    if (session != null) {
      // T7: revoke the push association FIRST, while the session is still
      // alive (§11.3 注销撤销通知关联). Failure keeps the server row AND
      // the local record; the note says so honestly.
      pushNote = await _deregisterPushBestEffort();
      try {
        // Server expires BOTH cookies (Max-Age=0); the jar reflects it
        // via Set-Cookie capture. Errors still tear down locally below.
        await session.client.logout();
      } on Exception {
        // fall through to local teardown
      }
    }
    await _teardownLocal(instance);
    if (mounted && pushNote != null) {
      ScaffoldMessenger.of(context)
          .showSnackBar(SnackBar(content: Text(pushNote)));
    }
    if (mounted) setState(() => _phase = AppPhase.list);
  }

  /// Best-effort push deregistration on logout/remove-NAS. Returns a
  /// user-facing note when the revocation is NOT proven (the local record
  /// and the server row may both survive); null on proven success or when
  /// nothing was ever registered.
  Future<String?> _deregisterPushBestEffort() async {
    final coordinator = _pushCoordinator;
    if (coordinator == null) return null;
    try {
      await coordinator.deregister();
    } on PushRegistrationAbsent {
      return null;
    } on Object {
      return l10n.pushLogoutDeregisterPending;
    }
    return null;
  }

  Future<void> _revokeCurrentAndExit() async {
    final instance = _active;
    if (instance == null) return;
    await _teardownLocal(instance);
    if (mounted) setState(() => _phase = AppPhase.list);
  }

  Future<void> _removeNas(NasInstance instance) async {
    final live = _sessions.live(instance.id);
    if (live != null) {
      await _deregisterPushBestEffort();
      await _teardownLocal(instance);
    } else {
      await _vault.clear(instance.id);
    }
    await _registry.remove(instance.id);
    // naslo-u20c: with the registry row gone, the instance's documents
    // and cache directories (offline bytes, downloads, photo queue
    // index) are unreachable forever — re-adding the same baseUrl mints
    // a NEW id. Best-effort after the removal landed; a failed sweep
    // leaves inert bytes, never blocks the removal.
    try {
      await widget.dependencies.instanceDataCleaner?.call(instance);
    } on Exception {
      // 清理失败不阻断移除(残留为惰性字节,无凭据)。
    }
    if (mounted) setState(() {});
  }

  Future<void> _addNas() async {
    final instance = await showModalBottomSheet<NasInstance>(
      context: context,
      isScrollControlled: true,
      builder: (_) => AddNasSheet(registry: _registry),
    );
    if (instance != null && mounted) setState(() {});
  }

  /// The pending intent reached a terminal read on screen (found or
  /// provably not listable): consume it. A refused/uncertain read never
  /// gets here - the intent stays pending and re-runs on the next
  /// authenticated open of that NAS.
  Future<void> _onPendingTapConsumed(PendingNotificationTap? expected) async {
    if (!identical(widget.dependencies.pendingTaps.current, expected)) return;
    await widget.dependencies.pendingTaps.clear();
    if (mounted) setState(() => _pendingTap = null);
  }

  @override
  Widget build(BuildContext context) {
    final renderedTap = _pendingTap;
    if (!_registryLoaded) {
      return const Scaffold(body: Center(child: CircularProgressIndicator()));
    }
    return switch (_phase) {
      AppPhase.list => _ListScreen(
          instances: _registry.instances,
          onOpen: _openNas,
          onRemove: _removeNas,
          onAdd: _addNas,
        ),
      AppPhase.login => LoginScreen(
          instance: _active!,
          client: _session!.client,
          initialError: _rehydrationError,
          onSuccess: _onLoginSuccess,
          onCancel: () {
            _unauthorizedSub?.call();
            _unauthorizedSub = null;
            _sessions.close(_active!.id);
            _session = null;
            setState(() => _phase = AppPhase.list);
          },
        ),
      AppPhase.home => HomeShellScreen(
          instance: _active!,
          client: _session!.client,
          identity: _identity,
          offlineStoreResolver: widget.dependencies.offlineStoreResolver,
          incoming: widget.dependencies.incoming,
          pushCoordinator: _pushCoordinator,
          photoSource: widget.dependencies.photoSource,
          photoBackgroundProbe: widget.dependencies.photoBackgroundProbe,
          photoPowerProbe: widget.dependencies.photoPowerProbe,
          photoStoreResolver: widget.dependencies.photoStoreResolver,
          photoSessionFactory: widget.dependencies.sessions,
          photoVault: widget.dependencies.vault,
          photoRegistry: widget.dependencies.registry,
          photoSessionRegistry: widget.dependencies.photoSessions,
          mediaPlayer: widget.dependencies.mediaPlayer,
          pendingNotificationUid:
              _pendingTap?.instanceId == _active!.id
                  ? _pendingTap!.notificationUid
                  : null,
          onPendingTapConsumed: () => _onPendingTapConsumed(renderedTap),
          onOpenSessions: () => setState(() => _phase = AppPhase.sessions),
          onManageNas: () => setState(() => _phase = AppPhase.list),
          onLogout: _logout,
        ),
      AppPhase.sessions => SessionsScreen(
          instance: _active!,
          client: _session!.client,
          onCurrentRevoked: _revokeCurrentAndExit,
          onBack: () => setState(() => _phase = AppPhase.home),
        ),
    };
  }
}

class _ListScreen extends StatelessWidget {
  const _ListScreen({
    required this.instances,
    required this.onOpen,
    required this.onRemove,
    required this.onAdd,
  });

  final List<NasInstance> instances;
  final ValueChanged<NasInstance> onOpen;
  final ValueChanged<NasInstance> onRemove;
  final VoidCallback onAdd;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    return Scaffold(
      appBar: AppBar(title: Text(l10n.nasListTitle)),
      body: instances.isEmpty
          ? Center(child: Text(l10n.empty))
          : ListView(
              children: [
                for (final instance in instances)
                  ListTile(
                    leading: const Icon(Icons.dns_outlined),
                    title: Text(instance.name),
                    subtitle: Text(instance.baseUrl.toString()),
                    onTap: () => onOpen(instance),
                    trailing: IconButton(
                      icon: const Icon(Icons.delete_outline),
                      tooltip: l10n.removeNas,
                      onPressed: () async {
                        final confirmed = await showDialog<bool>(
                          context: context,
                          builder: (dialogCtx) => AlertDialog(
                            content: Text(l10n.removeNasConfirm(instance.name)),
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
                        if (confirmed == true) onRemove(instance);
                      },
                    ),
                  ),
              ],
            ),
      floatingActionButton: FloatingActionButton.extended(
        onPressed: onAdd,
        icon: const Icon(Icons.add),
        label: Text(l10n.addNas),
      ),
    );
  }
}
