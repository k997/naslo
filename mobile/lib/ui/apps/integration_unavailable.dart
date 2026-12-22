/*
 * The install/connect entry for the content faces that ride an official
 * integration (naslo-l52m ②).
 *
 * Photos rides Immich, Videos rides Jellyfin. Neither integration ships
 * with the NAS: it is installed from the NAS web admin (the Management
 * plane). Before this entry, a NAS without the integration answered the
 * face with a typed NOT_FOUND and the app stopped there - the user knew
 * something was missing but had nowhere to go.
 *
 * What this card states, and nothing more:
 *   - what is missing: the official integration is not registered (the
 *     capability list's own axes, in the server's wire words);
 *   - where installation happens: the NAS web admin, when this deployment
 *     wires a management plane; when it does not, the card says so instead
 *     of sending the user to a page that cannot exist;
 *   - that this app does not install apps, so no session is left looking
 *     for a button that is deliberately absent.
 *
 * There is deliberately NO install form here. The install verbs live on
 * the Manager plane (internal/managercore/face_officialapps.go registers
 * them under the apps official paths). The mobile client talks to the
 * content core, which pins those paths typed-404 absent
 * (internal/contentcore/routeprobe_test.go) and whose only management
 * reachability is the manager-prefixed proxy route - a path the spec does
 * not document and the app's own source-level pin refuses to reference
 * (test/content_plane_test.dart bans it verbatim). A form
 * calling a route this deployment does not serve would be a fabricated
 * capability, which is worse than a dead end.
 *
 * The card is NOT gated on the admin role: guidance is not a capability,
 * and a non-admin session sees exactly the same honest state.
 */
import 'package:flutter/material.dart';

import '../../l10n/app_localizations.dart';
import '../../src/apps/capabilities_store.dart';

class IntegrationUnavailableCard extends StatelessWidget {
  const IntegrationUnavailableCard({
    super.key,
    required this.capabilities,
    required this.moduleId,
    required this.backendName,
    required this.onCheckAgain,
  });

  /// The loaded capability list (phase == ready).
  final CapabilitiesStore capabilities;

  /// The module row this face rides ('photos' / 'media').
  final String moduleId;

  /// The integration's product name (Immich / Jellyfin) - a proper noun,
  /// not a translated word.
  final String backendName;

  /// Re-reads the capability list and, when the module came back, the face.
  final VoidCallback onCheckAgain;

  @override
  Widget build(BuildContext context) {
    final l10n = AppLocalizations.of(context)!;
    final axes = capabilities.blockingAxes(moduleId);
    final manager = capabilities.module('manager');
    // A deployment that does not list the manager module at all has no
    // management plane for a client to reach (capabilities.go: an
    // unlisted module is absent, not "installed=false").
    final managerWired =
        manager != null && manager.installed && manager.available;
    return Center(
      child: SingleChildScrollView(
        padding: const EdgeInsets.all(24),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          crossAxisAlignment: CrossAxisAlignment.start,
          children: [
            Icon(Icons.extension_off_outlined,
                size: 40, color: Theme.of(context).colorScheme.primary),
            const SizedBox(height: 12),
            Text(l10n.integrationUnavailableTitle,
                style: Theme.of(context).textTheme.titleMedium),
            const SizedBox(height: 8),
            Text(l10n.integrationMissingBody(backendName)),
            // The server's own axis words, verbatim. An unusable module
            // whose axes are all true (not listed) claims nothing here.
            if (axes.isNotEmpty) ...[
              const SizedBox(height: 8),
              Text(l10n.integrationBlockedAxes(axes.join('/')),
                  style: Theme.of(context).textTheme.bodySmall),
            ],
            const SizedBox(height: 12),
            Text(
              managerWired
                  ? l10n.integrationInstallInAdmin
                  : l10n.integrationNoManagerPlane,
              style: Theme.of(context).textTheme.bodySmall,
            ),
            const SizedBox(height: 16),
            OutlinedButton.icon(
              icon: const Icon(Icons.refresh),
              label: Text(l10n.integrationCheckAgain),
              onPressed: onCheckAgain,
            ),
          ],
        ),
      ),
    );
  }
}
