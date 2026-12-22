/*
 * Notifications screen (naslo-0t4.5.7). The in-app server list IS the
 * only fact source (notify.go): rows render exactly what
 * GET /api/v1/notifications answered - severity/state words verbatim,
 * lastError verbatim (uty.6), occurrences as the merge-window fact.
 * Tapping an unread row POSTs {uid}/read and RE-READS the list; the SSE
 * stream only pokes reloads (the StatusBundle fans hints in).
 */
import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../theme.dart';
import '../../src/api/api_error.dart';
import '../../src/status/notifications_store.dart';
import '../files/files_deps.dart' show formatRefusal, formatTimestamp;
import '../home_screen.dart' show unreadBadgeLabel;

class NotificationsScreen extends StatefulWidget {
  const NotificationsScreen({super.key, required this.store});

  final NotificationsStore store;

  @override
  State<NotificationsScreen> createState() => _NotificationsScreenState();
}

class _NotificationsScreenState extends State<NotificationsScreen> {
  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    if (widget.store.records.isEmpty && widget.store.loadError == null) {
      widget.store.reload();
    }
    widget.store.addListener(_onChange);
  }

  @override
  void dispose() {
    widget.store.removeListener(_onChange);
    super.dispose();
  }

  void _onChange() {
    if (mounted) setState(() {});
  }

  Future<void> _markRead(String uid) async {
    try {
      await widget.store.markRead(uid);
    } on ApiError catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
          content: Text(
            formatRefusal(l10n.errorPrefix, e.code.name, e.message),
          ),
        ),
      );
    }
  }

  @override
  Widget build(BuildContext context) {
    final store = widget.store;
    return Scaffold(
      appBar: AppBar(
        title: Text(l10n.notificationsTitle),
        actions: [
          IconButton(
            tooltip: l10n.statusRefresh,
            icon: const Icon(Icons.refresh),
            onPressed: store.reload,
          ),
        ],
      ),
      body: _body(store),
    );
  }

  Widget _body(NotificationsStore store) {
    final error = store.loadError;
    return Column(
      children: [
        if (error != null)
          Material(
            color: Theme.of(context).colorScheme.errorContainer,
            child: ListTile(
              leading: const Icon(Icons.error_outline),
              title: Text(
                formatRefusal(l10n.errorPrefix, error.code.name, error.message),
              ),
            ),
          ),
        if (store.unread > 0)
          Padding(
            padding: const EdgeInsets.symmetric(horizontal: 16, vertical: 8),
            child: Row(
              children: [
                Icon(
                  Icons.mark_email_unread_outlined,
                  size: 16,
                  color: Theme.of(context).colorScheme.primary,
                ),
                const SizedBox(width: NasloSpacing.sm),
                // Expanded + 省略:大字号/窄屏下计数文案不再顶出 Row 溢出
                // (与 backup_screen 的同款 Row 保持一致)。
                Expanded(
                  child: Text(
                    unreadBadgeLabel(l10n, store.unread),
                    maxLines: 1,
                    overflow: TextOverflow.ellipsis,
                  ),
                ),
              ],
            ),
          ),
        Expanded(
          child: RefreshIndicator(
            onRefresh: store.reload,
            child: store.records.isEmpty
                ? ListView(
                    children: [
                      Padding(
                        padding: const EdgeInsets.all(32),
                        child: Center(
                          child: Text(
                            store.loading
                                ? l10n.loading
                                : (error == null
                                      ? l10n.notificationsEmpty
                                      : ''),
                          ),
                        ),
                      ),
                    ],
                  )
                : _list(store),
          ),
        ),
      ],
    );
  }

  Widget _list(NotificationsStore store) {
    return ListView(
      children: [
        for (final r in store.records)
          ListTile(
            leading: Icon(
              _severityIcon(r.severity),
              color: _isUnread(r)
                  ? Theme.of(context).colorScheme.primary
                  : null,
            ),
            title: Text(
              r.title,
              style: _isUnread(r)
                  ? const TextStyle(fontWeight: FontWeight.bold)
                  : null,
            ),
            subtitle: Column(
              crossAxisAlignment: CrossAxisAlignment.start,
              children: [
                Text(r.body),
                const SizedBox(height: 4),
                Text(
                  [
                    r.severity,
                    r.kind,
                    formatTimestamp(r.createdAt),
                    if (r.occurrences > 1) l10n.occurrencesLabel(r.occurrences),
                    if (r.state.isNotEmpty && r.state != 'read')
                      // 事实缺席纪律:delivery state words render verbatim.
                      r.state,
                  ].where((s) => s.isNotEmpty).join(' · '),
                  style: Theme.of(context).textTheme.bodySmall,
                ),
                if (r.lastError != null && r.lastError!.isNotEmpty)
                  Text(
                    '${l10n.lastErrorLabel}: ${r.lastError}',
                    style: TextStyle(
                      color: Theme.of(context).colorScheme.error,
                      fontSize: 12,
                    ),
                  ),
              ],
            ),
            isThreeLine: true,
            trailing: _isUnread(r)
                ? TextButton(
                    onPressed: () => _markRead(r.uid),
                    child: Text(l10n.markRead),
                  )
                : null,
            onTap: _isUnread(r) ? () => _markRead(r.uid) : null,
          ),
        if (!store.complete)
          ListTile(
            title: Center(
              child: Text(store.loadingMore ? l10n.loading : l10n.loadMore),
            ),
            onTap: store.loadingMore ? null : store.loadMore,
          ),
      ],
    );
  }

  bool _isUnread(gen.NotificationRecord r) =>
      r.readAt == null || (r.readAt?.isEmpty ?? true);

  IconData _severityIcon(String severity) => switch (severity) {
    'error' || 'critical' => Icons.report,
    'warning' => Icons.warning_amber_outlined,
    _ => Icons.notifications_none,
  };
}
