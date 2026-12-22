/*
 * Sessions screen (naslo-awk ⑦): THIS principal's active sessions
 * (GET /api/v1/account/sessions) with per-session revoke (DELETE
 * /api/v1/account/sessions/{id}). The 12-hex id prefix IS the displayable
 * handle; the row marked "current" is THIS session - revoking it is that
 * session's logout (the app tears down locally and exits to the NAS list;
 * the subsequent 401 epoch, if any call races it, lands on the same
 * teardown via the event seam - idempotent).
 */
import 'package:flutter/material.dart';

import '../l10n/app_localizations.dart';
import '../src/nas/nas_registry.dart';
import '../src/nas/nas_session.dart';
import '../src/api/api_error.dart';
import '../src/api/nasd_client.dart';
import 'files/files_deps.dart' show formatTimestamp;

class SessionsScreen extends StatefulWidget {
  const SessionsScreen({
    super.key,
    required this.instance,
    required this.client,
    required this.onCurrentRevoked,
    required this.onBack,
  });

  final NasInstance instance;
  final NasdClient client;
  final Future<void> Function() onCurrentRevoked;

  /// 返回首页(phase 归位)。会话管理是 App 的 phase 而不是路由:系统返回
  /// 键若没有 PopScope 拦截会直接退出 App(Android 平台习惯是回到上一屏),
  /// AppBar 的默认返回钮同样 pop 不到东西。
  final VoidCallback onBack;

  @override
  State<SessionsScreen> createState() => _SessionsScreenState();
}

class _SessionsScreenState extends State<SessionsScreen> {
  List<AccountSession>? _sessions;
  String? _error;
  String? _revokingId;

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    _refresh();
  }

  Future<void> _refresh() async {
    try {
      final sessions = await widget.client.listAccountSessions();
      if (!mounted) return;
      setState(() {
        _sessions = sessions;
        _error = null;
      });
    } on ApiError catch (e) {
      if (mounted) setState(() => _error = e.message);
    } on Exception {
      if (mounted) setState(() => _error = l10n.connectionFailed);
    }
  }

  Future<void> _revoke(AccountSession s) async {
    if (_revokingId != null) return;
    setState(() => _revokingId = s.id);
    try {
      await widget.client.revokeAccountSession(s.id);
      if (!mounted) return;
      if (s.current) {
        await widget.onCurrentRevoked();
        return;
      }
      setState(() => _revokingId = null);
      await _refresh();
    } on ApiError catch (e) {
      if (mounted) {
        setState(() {
          _revokingId = null;
          _error = e.message; // verbatim (UiP)
        });
      }
    } on Exception {
      if (mounted) {
        setState(() {
          _revokingId = null;
          _error = l10n.connectionFailed;
        });
      }
    }
  }

  @override
  Widget build(BuildContext context) {
    final sessions = _sessions;
    return PopScope(
      // 系统返回键回到首页,不退出 App(phase 界面没有路由可 pop)。
      canPop: false,
      onPopInvokedWithResult: (didPop, _) {
        if (!didPop) widget.onBack();
      },
      child: Scaffold(
        appBar: AppBar(
          title: Text(l10n.sessionsTitle),
          leading: BackButton(onPressed: widget.onBack),
        ),
        body: ListView(
          padding: const EdgeInsets.all(16),
          children: [
            Text(
              l10n.sessionsSubtitle,
              style: Theme.of(context).textTheme.bodySmall,
            ),
            const SizedBox(height: 8),
            if (_error != null)
              Text(
                _error!,
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              )
            else if (sessions == null)
              const Center(child: CircularProgressIndicator())
            else if (sessions.isEmpty)
              Center(child: Text(l10n.empty))
            else
              for (final s in sessions)
                Card(
                  child: ListTile(
                    // 会话 id 是等宽串,窄屏/大字号下不省略会顶出溢出条纹并
                    // 挤掉 trailing 的 chip/注销钮。
                    title: Text(
                      s.id,
                      maxLines: 1,
                      overflow: TextOverflow.ellipsis,
                      style: const TextStyle(fontFamily: 'monospace'),
                    ),
                    subtitle: Text(
                      '${l10n.issuedAtLabel}: ${formatTimestamp(s.issuedAt)}\n'
                      '${l10n.idleExpiresLabel}: ${formatTimestamp(s.idleExpiresAt)}\n'
                      '${l10n.absoluteExpiresLabel}: ${formatTimestamp(s.absoluteExpiresAt)}',
                    ),
                    isThreeLine: true,
                    // 当前会话显示「当前」chip + 注销(即本机登出);其他会话
                    // 只有注销钮。trailing 收窄时标题省略保证这组控件不被
                    // 挤出(旧代码标题不省略,320dp 宽下 trailing 被挤压
                    // 溢出)。
                    trailing: Row(
                      mainAxisSize: MainAxisSize.min,
                      children: [
                        if (s.current)
                          Chip(
                            label: Text(l10n.sessionCurrent),
                            avatar: const Icon(Icons.circle, size: 10),
                          )
                        else
                          TextButton(
                            onPressed: _revokingId == null
                                ? () => _revoke(s)
                                : null,
                            child: Text(
                              _revokingId == s.id ? l10n.revoked : l10n.revoke,
                            ),
                          ),
                        if (s.current)
                          TextButton(
                            onPressed: _revokingId == null
                                ? () => _revoke(s)
                                : null,
                            child: Text(
                              _revokingId == s.id ? l10n.revoked : l10n.revoke,
                            ),
                          ),
                      ],
                    ),
                  ),
                ),
          ],
        ),
      ),
    );
  }
}
