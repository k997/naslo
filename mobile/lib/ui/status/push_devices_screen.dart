/*
 * Push devices screen (naslo-0t4.5.8). The self-service face over
 * /api/v1/push-devices for the CURRENT NAS session:
 *
 *  - the list renders GET /push-devices verbatim (registration order);
 *    label + registration time only - the device TOKEN is never rendered
 *    on screen (an identifier has no business in copy; pinned by test);
 *  - "登记本设备" takes the token from the platform seam. No platform
 *    channel wired = a typed, honest refusal message and ZERO wire calls;
 *  - deregister asks once, DELETEs, then re-reads the list (写后必观察):
 *    the row disappearing IS the revocation proof (acceptance 1);
 *    uncertain outcomes are typed and leave the local record alone;
 *  - the row matching this install's local record is badged "本机".
 *
 * Multi-NAS: this screen is born per session, so everything here touches
 * exactly one instance's associations.
 */
import 'package:flutter/material.dart';
import 'package:nasd_api/api.dart' as gen;

import '../../l10n/app_localizations.dart';
import '../../src/api/api_error.dart';
import '../../src/push/push_devices.dart';
import '../files/files_deps.dart' show formatRefusal, formatTimestamp;

class PushDevicesScreen extends StatefulWidget {
  const PushDevicesScreen({super.key, required this.coordinator});

  final PushDeviceCoordinator coordinator;

  @override
  State<PushDevicesScreen> createState() => _PushDevicesScreenState();
}

class _PushDevicesScreenState extends State<PushDevicesScreen> {
  List<gen.PushDevice> _devices = const [];
  bool _loading = false;
  ApiError? _loadError;
  bool _transportError = false;
  String? _busyDeviceId;

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void initState() {
    super.initState();
    _reload();
  }

  Future<void> _reload() async {
    setState(() {
      _loading = true;
      _transportError = false;
    });
    try {
      final devices = await widget.coordinator.list();
      if (!mounted) return;
      setState(() {
        _devices = devices;
        _loadError = null;
      });
    } on ApiError catch (e) {
      if (mounted) setState(() => _loadError = e);
    } on Object {
      if (mounted) setState(() => _transportError = true);
    } finally {
      if (mounted) setState(() => _loading = false);
    }
  }

  Future<void> _register() async {
    String message;
    try {
      await widget.coordinator.register(label: l10n.pushDeviceDefaultLabel);
      message = l10n.pushRegisteredDone;
    } on PushTokenUnavailable {
      // Honest degradation: no platform channel -> no fabricated row,
      // and the wire was never touched.
      message = l10n.pushTokenUnavailable;
    } on PushRegistrationUncertain {
      message = l10n.pushRegisterUncertain;
    } on ApiError catch (e) {
      if (!mounted) return;
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
            content:
                Text(formatRefusal(l10n.errorPrefix, e.code.name, e.message))),
      );
      return;
    } on Object {
      message = l10n.connectionFailed;
    }
    if (!mounted) return;
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(message)));
    await _reload();
  }

  Future<void> _deregister(gen.PushDevice device) async {
    final confirmed = await showDialog<bool>(
      context: context,
      builder: (dialogCtx) => AlertDialog(
        content: Text(l10n.pushDeviceDeregisterConfirm(
            device.label.isEmpty ? device.id : device.label)),
        actions: [
          TextButton(
            onPressed: () => Navigator.pop(dialogCtx, false),
            child: Text(l10n.cancel),
          ),
          TextButton(
            onPressed: () => Navigator.pop(dialogCtx, true),
            child: Text(l10n.pushDeviceDeregisterAction),
          ),
        ],
      ),
    );
    if (confirmed != true) return;
    setState(() => _busyDeviceId = device.id);
    String message;
    try {
      await widget.coordinator.deregister(deviceId: device.id);
      message = l10n.pushDeregisteredDone;
    } on PushDeregisterUncertain {
      message = l10n.pushDeregisterUncertain;
    } on ApiError catch (e) {
      if (!mounted) return;
      setState(() => _busyDeviceId = null);
      ScaffoldMessenger.of(context).showSnackBar(
        SnackBar(
            content:
                Text(formatRefusal(l10n.errorPrefix, e.code.name, e.message))),
      );
      return;
    } on Object {
      message = l10n.connectionFailed;
    }
    if (!mounted) return;
    setState(() => _busyDeviceId = null);
    ScaffoldMessenger.of(context).showSnackBar(SnackBar(content: Text(message)));
    await _reload();
  }

  @override
  Widget build(BuildContext context) {
    final thisDeviceId =
        widget.coordinator.registryRecord?.deviceId;
    return Scaffold(
      appBar: AppBar(
        title: Text(l10n.pushDevicesTitle),
        actions: [
          IconButton(
            tooltip: l10n.statusRefresh,
            icon: _loading
                ? const SizedBox(
                    width: 18,
                    height: 18,
                    child: CircularProgressIndicator(strokeWidth: 2))
                : const Icon(Icons.refresh),
            onPressed: _loading ? null : _reload,
          ),
        ],
      ),
      floatingActionButton: FloatingActionButton.extended(
        onPressed: _loading ? null : _register,
        icon: const Icon(Icons.add),
        label: Text(l10n.pushDeviceRegisterAction),
      ),
      body: _body(thisDeviceId),
    );
  }

  Widget _body(String? thisDeviceId) {
    final error = _loadError;
    return Column(
      children: [
        if (error != null)
          Material(
            color: Theme.of(context).colorScheme.errorContainer,
            child: ListTile(
              leading: const Icon(Icons.error_outline),
              title: Text(formatRefusal(
                  l10n.errorPrefix, error.code.name, error.message)),
            ),
          ),
        if (_transportError)
          Material(
            color: Theme.of(context).colorScheme.errorContainer,
            child: ListTile(
              leading: const Icon(Icons.wifi_off),
              title: Text(l10n.connectionFailed),
            ),
          ),
        Expanded(
          child: RefreshIndicator(
            onRefresh: _reload,
            child: _devices.isEmpty
                ? ListView(
                    children: [
                      Padding(
                        padding: const EdgeInsets.all(32),
                        child: Center(
                          child: Text(_loading || error != null ||
                                  _transportError
                              ? ''
                              : l10n.pushDevicesEmpty),
                        ),
                      ),
                    ],
                  )
                : ListView(
                    children: [
                      for (final d in _devices)
                        ListTile(
                          leading: const Icon(Icons.phone_android),
                          // The device token is an identifier, not copy: it
                          // never renders (pinned by test). The label falls
                          // back to the server's opaque "pd-*" row id, the
                          // same discipline as the sessions screen's id
                          // prefixes.
                          title: Text(d.label.isEmpty ? d.id : d.label),
                          subtitle: Text(
                            [
                              formatTimestamp(d.createdAt),
                              if (d.id == thisDeviceId) l10n.pushDeviceThisDevice,
                            ].where((s) => s.isNotEmpty).join(' · '),
                          ),
                          trailing: _busyDeviceId == d.id
                              ? const SizedBox(
                                  width: 18,
                                  height: 18,
                                  child:
                                      CircularProgressIndicator(strokeWidth: 2))
                              : TextButton(
                                  onPressed: () => _deregister(d),
                                  child:
                                      Text(l10n.pushDeviceDeregisterAction),
                                ),
                        ),
                    ],
                  ),
          ),
        ),
      ],
    );
  }
}
