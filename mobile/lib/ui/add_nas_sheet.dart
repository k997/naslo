/*
 * Add-NAS sheet (naslo-awk ⑥③): manual entry is ALWAYS available (the
 * product decision behind LAN discovery); the LAN scan is a convenience
 * that produces CANDIDATES ONLY - tapping a candidate just prefills the
 * URL field, the user still confirms name + address, and nothing
 * authenticates against a scanned host. No trust is established by
 * discovery (architecture.md §11.2; C17: the client only talks to
 * addresses the user confirmed).
 */
import 'dart:io' show NetworkInterface;

import 'package:flutter/material.dart';

import '../l10n/app_localizations.dart';
import '../src/lan/lan_discovery.dart';
import '../src/nas/nas_registry.dart';

class AddNasSheet extends StatefulWidget {
  const AddNasSheet({super.key, required this.registry});

  final NasRegistry registry;

  @override
  State<AddNasSheet> createState() => _AddNasSheetState();
}

class _AddNasSheetState extends State<AddNasSheet> {
  final _nameCtrl = TextEditingController();
  final _urlCtrl = TextEditingController();
  final _discovery = LanDiscovery();
  bool _scanning = false;
  List<LanCandidate> _candidates = const [];
  String? _error;

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  @override
  void dispose() {
    _nameCtrl.dispose();
    _urlCtrl.dispose();
    super.dispose();
  }

  Future<void> _scan() async {
    if (_scanning) return;
    setState(() {
      _scanning = true;
      _error = null;
    });
    try {
      final interfaces = await NetworkInterface.list(
        includeLoopback: false,
        includeLinkLocal: false,
      );
      final candidates = LanDiscovery.subnetCandidates(interfaces: interfaces);
      final alive = await _discovery.discover(candidates);
      if (mounted) setState(() => _candidates = alive);
    } on Exception {
      if (mounted) setState(() => _error = l10n.connectionFailed);
    } finally {
      if (mounted) setState(() => _scanning = false);
    }
  }

  Future<void> _confirm() async {
    final url = Uri.tryParse(_urlCtrl.text.trim());
    if (url == null ||
        !url.hasScheme ||
        (url.scheme != 'http' && url.scheme != 'https') ||
        url.host.isEmpty) {
      setState(() => _error = l10n.invalidUrl);
      return;
    }
    try {
      final instance = await widget.registry.add(
        name: _nameCtrl.text.trim().isEmpty ? url.host : _nameCtrl.text.trim(),
        baseUrl: url,
      );
      if (mounted) Navigator.pop(context, instance);
    } on ArgumentError catch (e) {
      setState(() => _error = e.message ?? l10n.invalidUrl);
    }
  }

  @override
  Widget build(BuildContext context) {
    return Padding(
      padding: EdgeInsets.only(
        left: 16,
        right: 16,
        top: 16,
        bottom: MediaQuery.of(context).viewInsets.bottom + 16,
      ),
      child: Column(
        // mainAxisSize: min - the sheet hugs its content and can never
        // push the action row below the fold (the keyboard lifts the
        // whole sheet via the viewInsets padding, no per-row scrolling).
        mainAxisSize: MainAxisSize.min,
        crossAxisAlignment: CrossAxisAlignment.stretch,
        children: [
          Text(l10n.addNas, style: Theme.of(context).textTheme.titleMedium),
          TextField(
            controller: _nameCtrl,
            decoration: InputDecoration(labelText: l10n.addNasName),
          ),
          TextField(
            controller: _urlCtrl,
            autocorrect: false,
            enableSuggestions: false,
            keyboardType: TextInputType.url,
            decoration: InputDecoration(labelText: l10n.addNasUrl),
          ),
          if (_error != null)
            Padding(
              padding: const EdgeInsets.only(top: 8),
              child: Text(
                _error!,
                style: TextStyle(color: Theme.of(context).colorScheme.error),
              ),
            ),
          const SizedBox(height: 12),
          Row(
            children: [
              OutlinedButton.icon(
                icon: const Icon(Icons.wifi_find),
                label: Text(_scanning ? l10n.scanning : l10n.scanLan),
                onPressed: _scanning ? null : _scan,
              ),
              const Spacer(),
              TextButton(onPressed: () => Navigator.pop(context), child: Text(l10n.cancel)),
              FilledButton(onPressed: _confirm, child: Text(l10n.confirm)),
            ],
          ),
          const SizedBox(height: 8),
          Text(l10n.lanScanHint, style: Theme.of(context).textTheme.bodySmall),
          if (_candidates.isNotEmpty)
            Flexible(
              child: SingleChildScrollView(
                child: Wrap(
                  spacing: 8,
                  children: [
                    for (final c in _candidates)
                      ActionChip(
                        label: Text('${c.baseUrl.host}:${c.baseUrl.port}'),
                        onPressed: () => setState(
                            () => _urlCtrl.text = c.baseUrl.toString()),
                      ),
                  ],
                ),
              ),
            ),
        ],
      ),
    );
  }
}
