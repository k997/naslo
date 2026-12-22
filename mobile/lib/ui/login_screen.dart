/*
 * A1 login screen (naslo-awk ⑦): password + TOTP two-stage against
 * POST /api/v1/login, mirroring the wire behaviour pinned in
 * internal/api/auth.go:
 *   - a wrong password and an unknown user are the SAME 401 envelope;
 *     the server's message is rendered VERBATIM (UiP - the client never
 *     invents reasons);
 *   - a TOTP-enrolled account without a code answers the fixed 401
 *     "login: second factor required" (NasdWire.secondFactorRequiredMessage).
 *     The UI matches THAT string verbatim to reveal the code field, then
 *     retries the SAME endpoint with the code attached;
 *   - a backoff refusal is 503 SERVER_BUSY with details.retryAfterSeconds
 *     - rendered as the retry-in message, never retried blind.
 *
 * The 401 here is a per-request credential refusal (skip401Event on the
 * client call): it must not tear the app down - the NX-0455 lesson.
 */
import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../l10n/app_localizations.dart';
import '../src/nas/nas_registry.dart';
import '../src/nas/nas_session.dart';
import '../src/api/api_error.dart';
import '../src/api/nasd_client.dart';
import '../src/api/nasd_http_client.dart';

class LoginScreen extends StatefulWidget {
  const LoginScreen({
    super.key,
    required this.instance,
    required this.client,
    required this.onSuccess,
    required this.onCancel,
    this.initialError,
  });

  final NasInstance instance;
  final NasdClient client;
  final Future<void> Function(LoginResponse response) onSuccess;
  final VoidCallback onCancel;

  /// Banner for the rehydration UNCERTAIN state (connection failed while
  /// probing the stored session): honest absence of a decision - the
  /// stored credentials are still in the vault, the user can retry.
  final String? initialError;

  @override
  State<LoginScreen> createState() => _LoginScreenState();
}

class _LoginScreenState extends State<LoginScreen> {
  final _nameCtrl = TextEditingController();
  final _passwordCtrl = TextEditingController();
  final _totpCtrl = TextEditingController();
  bool _totpVisible = false;
  bool _submitting = false;
  String? _error;

  @override
  void initState() {
    super.initState();
    _error = widget.initialError;
  }

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void dispose() {
    _nameCtrl.dispose();
    _passwordCtrl.dispose();
    _totpCtrl.dispose();
    super.dispose();
  }

  Future<void> _submit() async {
    if (_submitting) return;
    setState(() {
      _submitting = true;
      _error = null;
    });
    try {
      final totp = _totpVisible && _totpCtrl.text.isNotEmpty
          ? _totpCtrl.text
          : null;
      final res = await widget.client.login(
        loginName: _nameCtrl.text,
        password: _passwordCtrl.text,
        totp: totp,
      );
      if (res == null) {
        setState(() => _error = l10n.loginFailed);
        return;
      }
      await widget.onSuccess(res);
    } on ApiError catch (e) {
      if (e.status == 401 &&
          e.message == NasdWire.secondFactorRequiredMessage) {
        setState(() {
          _totpVisible = true;
          _error = e.message; // verbatim (UiP)
        });
        return;
      }
      final wait = e.wire.details?['retryAfterSeconds'];
      if (e.code == gen.ApiErrorCode.SERVER_BUSY && wait != null) {
        setState(() => _error = l10n.retryAfter(int.tryParse(wait) ?? 0));
        return;
      }
      setState(() => _error = e.message); // verbatim (UiP)
    } on Exception {
      // Transport failure (DNS/refused/TLS): no envelope exists.
      setState(() => _error = l10n.connectionFailed);
    } finally {
      if (mounted) setState(() => _submitting = false);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Scaffold(
      appBar: AppBar(
        title: Text(l10n.loginTitle(widget.instance.name)),
        leading: BackButton(onPressed: widget.onCancel),
      ),
      body: Padding(
        padding: const EdgeInsets.all(16),
        child: ListView(
          children: [
            TextField(
              controller: _nameCtrl,
              autocorrect: false,
              enableSuggestions: false,
              decoration: InputDecoration(labelText: l10n.loginName),
            ),
            TextField(
              controller: _passwordCtrl,
              obscureText: true,
              autocorrect: false,
              enableSuggestions: false,
              decoration: InputDecoration(labelText: l10n.password),
            ),
            if (_totpVisible)
              Padding(
                padding: const EdgeInsets.only(top: 8),
                child: TextField(
                  controller: _totpCtrl,
                  keyboardType: TextInputType.number,
                  maxLength: 6,
                  autocorrect: false,
                  enableSuggestions: false,
                  decoration: InputDecoration(
                    labelText: l10n.totpCode,
                    counterText: '',
                  ),
                ),
              ),
            if (_error != null)
              Padding(
                padding: const EdgeInsets.only(top: 12),
                child: Text(
                  _error!,
                  style: TextStyle(color: Theme.of(context).colorScheme.error),
                ),
              ),
            const SizedBox(height: 16),
            FilledButton(
              onPressed: _submitting ? null : _submit,
              child: Text(_submitting ? l10n.signingIn : l10n.signIn),
            ),
          ],
        ),
      ),
    );
  }
}
