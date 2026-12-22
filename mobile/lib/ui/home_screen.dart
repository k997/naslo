/*
 * 认证后的底部导航壳(naslo-wq1x 导航改造;原为长滚动 Content home,
 * Phase 4 naslo-3wkv):
 *
 *  - 四个顶级目的地:文件 / 照片 / 影音(内容 tab,各自持独立 Navigator,
 *    目录/浏览层 push 不跨 tab)/ 我的(概览+管理+账号合并;子页推根
 *    Navigator 全屏,底部导航隐去——与设置类页面的平台习惯一致);
 *  - 传输不占 tab:进行中数量以 badge 挂在「文件」tab 图标上,全屏页从
 *    「我的」与文件工具栏进入;TransferHub 仍随本壳生死(一个活跃会话);
 *  - SSE/状态 store 的所有权与 FOREGROUND-ONLY 生命周期原样保留:
 *    StatusBundle 仍只是刷新提示信道(帧不当作事实),前台拉起/后台停止
 *    由 WidgetsBindingObserver 驱动(后台投递归 T7 真机范围);
 *  - tab 懒挂载(首次访问才构建),挂载后经 IndexedStack 保活;
 *  - 旧的「内容网格 + 状态磁贴」消解:内容入口即 tab,状态入口迁「我的」;
 *    概览卡(原 _StatusCard)与 SSE chip 迁 mine_screen.dart。
 *
 * The per-session Files composition stays session-scoped (naslo-0t4.5.4).
 */
import 'dart:async';

import 'package:flutter/material.dart';

import '../l10n/app_localizations.dart';
import '../src/api/api_error.dart';
import '../src/files/incoming_files.dart';
import '../src/files/transfer_hub.dart';
import '../src/media/player_binding.dart';
import '../src/nas/nas_registry.dart';
import '../src/nas/nas_session.dart';
import '../src/secure/nas_credential_vault.dart';
import '../src/api/nasd_client.dart';
import '../src/photos/device_conditions.dart';
import '../src/photos/photo_source.dart';
import '../src/push/pending_tap.dart';
import '../src/push/push_devices.dart';
import '../src/status/notifications_store.dart';
import '../src/status/operations_store.dart';
import '../src/status/readonly_lists.dart';
import '../src/status/status_feed.dart';
import 'files/files_deps.dart' show OfflineStoreResolver;
import 'files/files_tab_root.dart';
import 'mine_screen.dart';
import 'media/media_screen.dart';
import 'photos/photo_backup_screen.dart';
import 'photos/photo_deps.dart';
import 'photos/photo_library_screen.dart';
import 'status/backup_screen.dart';
import 'status/notifications_screen.dart';
import 'status/push_devices_screen.dart';
import 'status/sync_screen.dart';
import 'status/task_center_screen.dart';

/// Localized "{count} unread" (shared with the notifications screen).
String unreadBadgeLabel(AppLocalizations l10n, int count) =>
    l10n.unreadCount(count);

class HomeShellScreen extends StatefulWidget {
  const HomeShellScreen({
    super.key,
    required this.instance,
    required this.client,
    required this.identity,
    required this.onOpenSessions,
    required this.onManageNas,
    required this.onLogout,
    this.offlineStoreResolver,
    required this.incoming,
    this.pushCoordinator,
    this.photoSource,
    this.photoBackgroundProbe,
    this.photoPowerProbe,
    this.photoStoreResolver,
    this.photoSessionFactory,
    this.photoVault,
    this.photoRegistry,
    this.photoSessionRegistry,
    this.mediaPlayer = const UnboundMediaPlayer(),
    this.pendingNotificationUid,
    this.onPendingTapConsumed,
  });

  final NasInstance instance;
  final NasdClient client;

  /// Non-null right after a fresh login; null after rehydration (memory
  /// only, never persisted).
  final LoginResponse? identity;
  final VoidCallback onOpenSessions;

  /// 返回 NAS 列表 phase(多 NAS 管理/添加/切换;概览并入「我的」后,
  /// 这里是唯一的列表入口)。
  final VoidCallback onManageNas;
  final Future<void> Function() onLogout;

  /// Documents-dir offline store resolution; null = storage unavailable.
  final OfflineStoreResolver? offlineStoreResolver;
  final IncomingFiles incoming;

  /// T7 (naslo-0t4.5.8): the per-session push device coordinator. Null =
  /// the feature is not wired (the home entry hides).
  final PushDeviceCoordinator? pushCoordinator;

  /// T5 (naslo-0t4.5.6): the device-level library seam + execution
  /// condition probes (defaulted unbound by the composition root) and the
  /// per-instance queue storage resolver. Null resolver = storage
  /// unavailable = the photo backup entry stays hidden (never a fake
  /// queue).
  final PhotoSource? photoSource;
  final BackgroundExecutionProbe? photoBackgroundProbe;
  final PowerStateProbe? photoPowerProbe;
  final PhotoBackupStoreResolver? photoStoreResolver;

  /// naslo-qn3e: the headless-session seams the background photo-upload
  /// coordinator rehydrates with (null = the feature is not wired; the
  /// screen keeps the screen-scoped runner).
  final NasSessionFactory? photoSessionFactory;
  final NasCredentialVault? photoVault;
  final NasRegistry? photoRegistry;

  /// naslo-pf09t: the app-level registry of session-scoped photo-backup
  /// runtimes (the app root pauses the queue before teardown; a page
  /// reopen finds the SAME runtime here).
  final PhotoBackupSessionRegistry? photoSessionRegistry;

  /// The media rendering kernel (naslo-49ci; unbound default). Rides
  /// every media surface behind this home.
  final MediaPlayerBinding mediaPlayer;

  /// T7: the uid of a tapped notification pending its detail read. This
  /// screen only mounts for a LIVE session, and the read itself goes
  /// through [PendingTapResolver] (the single enforcement point of "no
  /// detail prefetch while unauthenticated").
  final String? pendingNotificationUid;

  /// Called after the pending intent reached a terminal read (found or
  /// provably not listable); a refused/uncertain read does not consume it.
  final VoidCallback? onPendingTapConsumed;

  @override
  State<HomeShellScreen> createState() => _HomeShellScreenState();
}

class _HomeShellScreenState extends State<HomeShellScreen>
    with WidgetsBindingObserver {
  AccountSession? _current;
  String? _error;

  /// Session-scoped transfer board: born with this screen (one active NAS
  /// session), gone when it ends - no fabricated cross-restart queue.
  final TransferHub _hub = TransferHub();

  /// naslo-pf09t: the SESSION-scoped photo-backup runtime (one store, one
  /// runner/coordinator). The backup page is a view over it - closing the
  /// page never stops the drain and never mints a second writer.
  PhotoBackupSession? _photoSession;
  bool _photoClosed = false;

  // T6 stores: session-scoped memory, disposed with the screen.
  late final StatusFeed _feed;
  late final NotificationsStore _notifications;
  late final OperationsStore _operations;
  late final BackupTasksStore _backup;
  late final SyncJobsStore _sync;
  late final StatusBundle _bundle;

  // 底部导航(文件/照片/影音/我的):懒挂载,首次访问才构建 tab 内容,
  // 之后 IndexedStack 保活(各 tab 的浏览状态不因切 tab 丢失)。
  static const _tabFiles = 0;
  static const _tabPhotos = 1;
  static const _tabMedia = 2;
  static const _tabMine = 3;
  int _tabIndex = _tabFiles;
  final Set<int> _visitedTabs = {_tabFiles};
  final _filesNavigatorKey = GlobalKey<NavigatorState>();
  final _photosNavigatorKey = GlobalKey<NavigatorState>();
  final _mediaNavigatorKey = GlobalKey<NavigatorState>();

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    WidgetsBinding.instance.addObserver(this);
    _feed = StatusFeed(client: widget.client);
    _notifications = NotificationsStore(client: widget.client);
    _operations = OperationsStore(client: widget.client);
    _backup = BackupTasksStore(client: widget.client);
    _sync = SyncJobsStore(client: widget.client);
    _bundle = StatusBundle(
      client: widget.client,
      refreshables: [_feed, _notifications, _operations, _backup, _sync],
    );
    unawaited(_refresh());
    // Foreground SSE: connect now (the screen exists = app is up);
    // background transitions are handled by the lifecycle observer.
    _bundle.startForeground();
    unawaited(_consumePendingTap());
  }

  /// The tapped-notification detail read (acceptance 3): the resolver
  /// re-proves the session (the user-configured address, this client)
  /// and ONLY THEN reads the fact source. unauthenticated = nothing is
  /// read and the intent stays pending; notListed = consumed with a typed
  /// note; found = the row is displayed on the fact-source screen.
  Future<void> _consumePendingTap() async {
    final uid = widget.pendingNotificationUid;
    if (uid == null || !mounted) return;
    final resolver = PendingTapResolver();
    final TapDetailResolution resolution;
    try {
      resolution = await resolver.resolve(
        client: widget.client,
        notificationUid: uid,
      );
    } on Object {
      // Transport-level UNCERTAIN: the intent stays pending; the user can
      // re-open the NAS (the re-auth chain runs again then).
      return;
    }
    if (!mounted) return;
    switch (resolution.kind) {
      case TapDetailKind.unauthenticated:
        // Never prefetch while unauthenticated: nothing to show, the
        // intent is NOT consumed (a later authenticated open re-runs it).
        return;
      case TapDetailKind.notListed:
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text(l10n.pendingTapNotListed)));
      case TapDetailKind.found:
        break;
    }
    await _push(NotificationsScreen(store: _notifications));
    if (mounted) widget.onPendingTapConsumed?.call();
  }

  @override
  void dispose() {
    WidgetsBinding.instance.removeObserver(this);
    _bundle.dispose();
    // The photo runtime dies with its session: the in-flight leg stops in
    // keep mode first, then the store/runner are released (naslo-pf09t).
    if (!_photoClosed) {
      _photoClosed = true;
      final photo = _photoSession;
      _photoSession = null;
      unawaited(photo?.dispose() ?? Future<void>.value());
    }
    super.dispose();
  }

  @override
  void didChangeAppLifecycleState(AppLifecycleState state) {
    // Foreground-only SSE: background/hidden streams are T7's scope.
    if (state == AppLifecycleState.resumed) {
      _bundle.startForeground();
      // The photo queue owns its own lifecycle: the armed background
      // mechanism takes over when leaving, and a resume returns the drain
      // right to the session (naslo-pf09t - the page no longer matters).
      _photoSession?.appResumed();
    } else {
      _bundle.stopForeground();
      _photoSession?.appBackgrounded();
    }
  }

  Future<void> _refresh() async {
    try {
      final sessions = await widget.client.listAccountSessions();
      if (!mounted) return;
      setState(() {
        _error = null;
        _current = sessions.where((s) => s.current).firstOrNull;
      });
    } on ApiError catch (e) {
      if (mounted) setState(() => _error = e.message);
    } on Exception {
      if (mounted) setState(() => _error = l10n.connectionFailed);
    }
    // The status planes ride the same manual pass.
    _bundle.manualRefresh();
  }

  /// Opens the photo backup queue: resolves the per-instance runtime FIRST
  /// (the session owns ONE store over the documents directory) and shows
  /// the page as a view over it. Storage unavailable = a typed local
  /// refusal, never an in-memory fake. Reopening reuses the SAME runtime -
  /// no second store over photo_backup.json, no second drain
  /// (naslo-pf09t).
  Future<void> _openPhotoBackup() async {
    if (_photoClosed) return;
    var session = _photoSession;
    if (session == null) {
      PhotoBackupStorage? storage;
      try {
        storage = await widget.photoStoreResolver?.call(widget.instance);
      } on Exception {
        storage = null;
      }
      if (!mounted || _photoClosed) return;
      if (storage == null) {
        ScaffoldMessenger.of(
          context,
        ).showSnackBar(SnackBar(content: Text(l10n.storageUnavailable)));
        return;
      }
      final bundle = storage;
      session = PhotoBackupSession(
        instance: widget.instance,
        client: widget.client,
        storage: bundle,
        source: widget.photoSource ?? UnboundPhotoSource(),
        backgroundProbe:
            widget.photoBackgroundProbe ??
            const UnboundBackgroundExecutionProbe(),
        powerProbe: widget.photoPowerProbe ?? const UnboundPowerStateProbe(),
        sessionFactory: widget.photoSessionFactory,
        vault: widget.photoVault,
        registry: widget.photoRegistry,
      );
      _photoSession = session;
      widget.photoSessionRegistry?.attach(session);
      unawaited(session.ensureLoaded());
    }
    await Navigator.of(context).push(
      MaterialPageRoute(builder: (_) => PhotoBackupScreen(session: session!)),
    );
  }

  Future<void> _push(Widget screen) async {
    await Navigator.of(context).push(MaterialPageRoute(builder: (_) => screen));
  }

  void _selectTab(int index) {
    setState(() {
      _visitedTabs.add(index);
      _tabIndex = index;
    });
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      body: IndexedStack(
        index: _tabIndex,
        children: [
          for (var i = 0; i < 4; i++)
            _visitedTabs.contains(i) ? _tab(i) : const SizedBox.shrink(),
        ],
      ),
      bottomNavigationBar: NavigationBar(
        selectedIndex: _tabIndex,
        onDestinationSelected: _selectTab,
        destinations: [
          NavigationDestination(
            icon: ListenableBuilder(
              listenable: _hub,
              builder: (context, _) {
                final active = _hub.activeCount;
                final icon = const Icon(Icons.folder_outlined);
                // 传输进行中以 badge 挂在「文件」tab 上(传输不占 tab,
                // 见文件头注)。
                return active > 0
                    ? Badge(label: Text('$active'), child: icon)
                    : icon;
              },
            ),
            label: l10n.filesAction,
          ),
          NavigationDestination(
            icon: const Icon(Icons.photo_outlined),
            label: l10n.photosTitle,
          ),
          NavigationDestination(
            icon: const Icon(Icons.movie_outlined),
            label: l10n.mediaTitle,
          ),
          NavigationDestination(
            icon: const Icon(Icons.person_outline),
            label: l10n.mineTitle,
          ),
        ],
      ),
    );
  }

  /// tab 内容:文件/照片/影音各自持嵌套 Navigator(浏览层 push 不跨
  /// tab,底部导航保持可见);「我的」直接渲染,子页推根 Navigator
  /// 全屏(设置类页面的平台习惯)。
  Widget _tab(int index) {
    final root = switch (index) {
      _tabFiles => FilesTabRoot(
        instance: widget.instance,
        client: widget.client,
        offlineStoreResolver: widget.offlineStoreResolver,
        hub: _hub,
        incoming: widget.incoming,
      ),
      _tabPhotos => PhotoLibraryScreen(
        client: widget.client,
        instance: widget.instance,
      ),
      _tabMedia => MediaScreen(
        client: widget.client,
        playerBinding: widget.mediaPlayer,
      ),
      _tabMine => MineScreen(
        instance: widget.instance,
        identity: widget.identity,
        currentSession: _current,
        sessionError: _error,
        bundle: _bundle,
        feed: _feed,
        notifications: _notifications,
        hub: _hub,
        onManualRefresh: _refresh,
        onManageNas: widget.onManageNas,
        onOpenSessions: widget.onOpenSessions,
        onOpenNotifications: () =>
            _push(NotificationsScreen(store: _notifications)),
        onOpenTaskCenter: () => _push(TaskCenterScreen(store: _operations)),
        onOpenSync: () =>
            _push(SyncScreen(client: widget.client, store: _sync)),
        onOpenBackup: () =>
            _push(BackupScreen(client: widget.client, store: _backup)),
        onOpenPhotoBackup: widget.photoStoreResolver == null
            ? null
            : _openPhotoBackup,
        onOpenPushDevices: widget.pushCoordinator == null
            ? null
            : () => _push(
                PushDevicesScreen(coordinator: widget.pushCoordinator!),
              ),
        onLogout: widget.onLogout,
      ),
      _ => throw StateError('unknown tab $index'),
    };
    if (index == _tabMine) return root;
    return _TabNavigator(
      navigatorKey: switch (index) {
        _tabFiles => _filesNavigatorKey,
        _tabPhotos => _photosNavigatorKey,
        _ => _mediaNavigatorKey,
      },
      root: root,
    );
  }
}

/// 单个 tab 的嵌套 Navigator:根路由即 tab 内容,浏览层 push(目录、
/// 查看器)留在 tab 内,底部导航保持可见。
class _TabNavigator extends StatelessWidget {
  const _TabNavigator({required this.navigatorKey, required this.root});

  final GlobalKey<NavigatorState> navigatorKey;
  final Widget root;

  @override
  Widget build(BuildContext context) => Navigator(
    key: navigatorKey,
    onGenerateRoute: (settings) =>
        MaterialPageRoute<void>(builder: (_) => root, settings: settings),
  );
}
