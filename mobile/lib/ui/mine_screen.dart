/*
 * 「我的」tab(naslo-wq1x 导航改造):原长 Hub 首页的身份/状态/管理三个
 * 区块在此合并——概览卡片置顶(CPU/内存/温度/SSE 相位),管理入口随后,
 * 账号操作收底。导航改造后内容入口(文件/照片/影音)由底部 tab 承载,
 * 本屏不再有内容网格。
 *
 * 状态卡是 GET /api/v1/status 的逐字渲染(缺席事实保持缺席——不做零值
 * 补妆);SSE chip 如实呈现前台流相位,断连永不假装在线(刷新按钮与各
 * store 的刷新兜底)。FOREGROUND-ONLY 的流生命周期仍归壳(home_shell)
 * 所有,本屏只消费。
 */
import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../l10n/app_localizations.dart';
import '../src/files/transfer_hub.dart';
import '../src/nas/nas_registry.dart';
import '../src/nas/nas_session.dart' show LoginResponse;
import '../src/status/notifications_store.dart';
import '../src/status/status_feed.dart';
import 'files/files_deps.dart' show formatTimestamp;
import 'files/transfers_screen.dart';
import '../src/events/sse_client.dart' show SseDisconnect, SsePhase;
import '../src/status/status_feed.dart' show StatusBundle, StatusFeed;
import 'theme.dart';

/// 「我的」tab:概览 + 管理 + 账号(原首页三区块合并)。
class MineScreen extends StatelessWidget {
  const MineScreen({
    super.key,
    required this.instance,
    required this.identity,
    required this.currentSession,
    required this.sessionError,
    required this.bundle,
    required this.feed,
    required this.notifications,
    required this.hub,
    required this.onManualRefresh,
    required this.onManageNas,
    required this.onOpenSessions,
    required this.onOpenNotifications,
    required this.onOpenTaskCenter,
    required this.onOpenSync,
    required this.onOpenBackup,
    required this.onLogout,
    this.onOpenPhotoBackup,
    this.onOpenPushDevices,
  });

  final NasInstance instance;
  final LoginResponse? identity;

  /// 当前会话行(首页探测的会话到期事实);探测失败时 [sessionError] 逐字。
  final gen.AccountSession? currentSession;
  final String? sessionError;
  final StatusBundle bundle;
  final StatusFeed feed;
  final NotificationsStore notifications;
  final TransferHub hub;

  /// 手动刷新(状态卡的刷新钮):由壳执行——壳 owns 会话到期探测与
  /// StatusBundle.manualRefresh(所有状态面同一次手动刷新)。
  final VoidCallback onManualRefresh;

  final VoidCallback onManageNas;
  final VoidCallback onOpenSessions;
  final VoidCallback onOpenNotifications;
  final VoidCallback onOpenTaskCenter;
  final VoidCallback onOpenSync;
  final VoidCallback onOpenBackup;
  final Future<void> Function() onLogout;

  /// 照片源未装配时为 null(诚实缺席,不渲染不可用的入口)。
  final VoidCallback? onOpenPhotoBackup;

  /// 推送协调器未装配时为 null(同上)。
  final VoidCallback? onOpenPushDevices;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    final identity = this.identity;
    return ListView(
      padding: const EdgeInsets.all(16),
      children: [
        // ── 账号与 NAS ──
        ListTile(
          leading: const Icon(Icons.person_outline),
          title: Text(identity?.name ?? l10n.loading),
          subtitle: identity == null
              ? null
              : Text('${l10n.userLabel}: ${identity.uid}'),
        ),
        ListTile(
          leading: const Icon(Icons.dns_outlined),
          title: Text(instance.name),
          subtitle: Text(instance.baseUrl.toString()),
          trailing: OutlinedButton(
            onPressed: onManageNas,
            child: Text(l10n.manageNas),
          ),
        ),
        ListTile(
          leading: const Icon(Icons.key),
          title: Text(l10n.sessionExpiresLabel),
          subtitle: Text(
            currentSession != null
                ? formatTimestamp(currentSession!.absoluteExpiresAt)
                : (sessionError ?? l10n.loading),
          ),
        ),
        const Divider(height: 24),
        // ── 概览卡(GET /api/v1/status 逐字) ──
        StatusCard(
          bundle: bundle,
          feed: feed,
          onManualRefresh: onManualRefresh,
        ),
        const Divider(height: 24),
        // ── 管理 ──
        Text(
          l10n.manageSection,
          style: Theme.of(context).textTheme.titleMedium,
        ),
        const SizedBox(height: 8),
        ListenableBuilder(
          listenable: hub,
          builder: (context, _) {
            final active = hub.activeCount;
            return ListTile(
              leading: const Icon(Icons.swap_vert),
              title: Text(l10n.transfersTitle),
              trailing: active > 0 ? Badge(label: Text('$active')) : null,
              onTap: () => Navigator.of(context).push(
                MaterialPageRoute(builder: (_) => TransfersScreen(hub: hub)),
              ),
            );
          },
        ),
        ListenableBuilder(
          listenable: notifications,
          builder: (context, _) => ListTile(
            leading: const Icon(Icons.notifications_outlined),
            title: Text(l10n.notificationsTitle),
            trailing: notifications.unread > 0
                ? Badge(label: Text('${notifications.unread}'))
                : null,
            onTap: onOpenNotifications,
          ),
        ),
        ListTile(
          leading: const Icon(Icons.task_outlined),
          title: Text(l10n.taskCenterTitle),
          onTap: onOpenTaskCenter,
        ),
        ListTile(
          leading: const Icon(Icons.cloud_sync_outlined),
          title: Text(l10n.syncTitle),
          onTap: onOpenSync,
        ),
        ListTile(
          leading: const Icon(Icons.settings_backup_restore_outlined),
          title: Text(l10n.backupTitle),
          onTap: onOpenBackup,
        ),
        if (onOpenPushDevices != null)
          ListTile(
            leading: const Icon(Icons.phonelink_ring_outlined),
            title: Text(l10n.pushDevicesTitle),
            onTap: onOpenPushDevices,
          ),
        if (onOpenPhotoBackup != null)
          ListTile(
            leading: const Icon(Icons.backup_outlined),
            title: Text(l10n.photoBackupTitle),
            onTap: onOpenPhotoBackup,
          ),
        ListTile(
          leading: const Icon(Icons.devices),
          title: Text(l10n.sessionsAction),
          onTap: onOpenSessions,
        ),
        const Divider(height: 24),
        // ── 账号 ──
        ListTile(
          leading: const Icon(Icons.logout),
          title: Text(l10n.logout),
          onTap: onLogout,
        ),
      ],
    );
  }
}

/// 状态概览卡(原首页 _StatusCard,导航改造后归「我的」):GET /api/v1/status
/// 逐字渲染,SSE chip 如实呈现前台流相位。
class StatusCard extends StatelessWidget {
  const StatusCard({
    super.key,
    required this.bundle,
    required this.feed,
    required this.onManualRefresh,
  });

  final StatusBundle bundle;
  final StatusFeed feed;
  final VoidCallback onManualRefresh;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    return Card(
      margin: EdgeInsets.zero,
      child: ListenableBuilder(
        listenable: feed,
        builder: (context, _) {
          final status = feed.status;
          return Padding(
            padding: const EdgeInsets.all(16),
            child: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Row(
                  children: [
                    Expanded(
                      child: Text(
                        l10n.statusSection,
                        style: Theme.of(context).textTheme.titleMedium,
                      ),
                    ),
                    ValueListenableBuilder<SsePhase>(
                      valueListenable: bundle.phase,
                      builder: (context, value, _) => SsePhaseChip(
                        phase: value,
                        detail: bundle.sse.lastDisconnect,
                      ),
                    ),
                    IconButton(
                      tooltip: l10n.statusRefresh,
                      icon: feed.loading
                          ? const SizedBox(
                              width: 18,
                              height: 18,
                              child: CircularProgressIndicator(strokeWidth: 2),
                            )
                          : const Icon(Icons.refresh),
                      onPressed: feed.loading ? null : () => onManualRefresh(),
                    ),
                  ],
                ),
                if (feed.loadError != null)
                  Padding(
                    padding: const EdgeInsets.only(bottom: 8),
                    child: Text(
                      feed.loadError == StatusFeed.transportMarker
                          ? l10n.connectionFailed
                          : feed.loadError!,
                      style: TextStyle(
                        color: Theme.of(context).colorScheme.error,
                      ),
                    ),
                  ),
                if (status == null)
                  Text(feed.loading ? l10n.loading : l10n.empty)
                else ...[
                  if (status.cpuPercent != null)
                    _kv(
                      context,
                      'CPU',
                      '${status.cpuPercent!.toStringAsFixed(1)}%',
                    ),
                  if (status.mem != null)
                    _kv(
                      context,
                      l10n.statusMemLabel,
                      '${_gb(status.mem!.usedBytes)} / ${_gb(status.mem!.totalBytes)} GB',
                    ),
                  for (final t in status.temps)
                    _kv(
                      context,
                      t.type?.isEmpty ?? true
                          ? t.name
                          : '${t.name} (${t.type})',
                      '${t.celsius.toStringAsFixed(1)}°C',
                    ),
                  if (status.ups != null)
                    _kv(
                      context,
                      'UPS',
                      '${status.ups!.condition}${status.ups!.onBattery ? ' (on battery)' : ''}',
                    ),
                  for (final note in status.notes) Text(note),
                  Text(
                    l10n.statusCollectedAt(formatTimestamp(status.collectedAt)),
                    style: Theme.of(context).textTheme.bodySmall,
                  ),
                ],
              ],
            ),
          );
        },
      ),
    );
  }

  static String _gb(int bytes) => (bytes / (1 << 30)).toStringAsFixed(1);

  static Widget _kv(BuildContext context, String label, String value) =>
      Padding(
        padding: const EdgeInsets.symmetric(vertical: 2),
        child: Row(
          children: [
            SizedBox(
              width: 128,
              child: Text(
                label,
                style: const TextStyle(fontWeight: FontWeight.w600),
              ),
            ),
            Expanded(child: Text(value)),
          ],
        ),
      );
}

/// 前台 SSE 流相位 chip(原首页 _SsePhaseChip)。
class SsePhaseChip extends StatelessWidget {
  const SsePhaseChip({super.key, required this.phase, this.detail});

  final SsePhase phase;
  final SseDisconnect? detail;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    final (icon, color, label) = switch (phase) {
      // 语义状态色走主题扩展(与 Web tokens.css 对齐),不用裸
      // Colors.green/orange——深色底上发灰、与品牌状态色不一致。
      SsePhase.connected => (
        Icons.sensors,
        nasloStatus(context).success,
        l10n.sseConnected,
      ),
      SsePhase.connecting => (
        Icons.sensors,
        nasloStatus(context).warning,
        l10n.sseConnecting,
      ),
      SsePhase.disconnected => (
        Icons.sensors_off,
        Theme.of(context).colorScheme.error,
        l10n.sseDisconnected,
      ),
      SsePhase.idle => (
        Icons.sensors_off,
        Theme.of(context).disabledColor,
        l10n.sseIdle,
      ),
    };
    return Tooltip(
      message: detail?.toString() ?? label,
      child: Row(
        mainAxisSize: MainAxisSize.min,
        children: [
          Icon(icon, size: 16, color: color),
          const SizedBox(width: 4),
          Text(label, style: TextStyle(color: color, fontSize: 12)),
        ],
      ),
    );
  }
}
