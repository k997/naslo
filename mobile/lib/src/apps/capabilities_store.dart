/*
 * Module capability facts (naslo-l52m ②; contract: internal/api/
 * capabilities.go, mounted on the content core like every other /api/v1
 * face).
 *
 * Why this exists: the Photos and Videos faces are read faces over an
 * official integration (Immich / Jellyfin). When that integration is not
 * registered on the NAS the face refuses typed NOT_FOUND ("... install
 * the app first") and the app used to stop there - a dead end. This store
 * reads the deployment's OWN module list so the app can name what is
 * missing and where installation happens, instead of pattern-matching a
 * refusal's wording (a guess, and guesses drift).
 *
 * Three-state discipline: a loaded list, the server's typed refusal, and
 * "no envelope at all" are three different facts. A failed read NEVER
 * becomes "unavailable" - the caller falls through to the face's own
 * typed state (纪律 5: 证据失效要 typed 拒绝,不当作没有继续).
 *
 * The axes are a PRESENTATION surface, not an authorization one
 * (capabilities.go: 呈现面不是安全边界); nothing here gates a write,
 * because this client mounts no management write at all - the install
 * verbs live on the Manager plane, which the content core pins absent
 * (internal/contentcore/routeprobe_test.go) and which the app's
 * source-level pin refuses to reference (test/content_plane_test.dart).
 */
import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';

enum CapabilitiesPhase { loading, ready, refused, unreachable }

/// The deployment's module list, read once per screen visit.
class CapabilitiesStore extends ChangeNotifier {
  CapabilitiesStore({required this.client});

  final NasdClient client;

  CapabilitiesPhase phase = CapabilitiesPhase.loading;
  ApiError? error;

  /// The module rows exactly as answered (the client never re-sorts; the
  /// server answers them in id order so the list is diffable).
  List<gen.CapabilityModule> modules = const [];

  /// One module's row, or null when the deployment does not list it. An
  /// unlisted module is ABSENT, not "installed=false"
  /// (capabilities.go: 装配没提到的模块不是「installed=false」,是不存在).
  gen.CapabilityModule? module(String id) {
    for (final m in modules) {
      if (m.id == id) return m;
    }
    return null;
  }

  /// True when [id]'s row states the module can serve content: all three
  /// capability axes true. `permitted` is deliberately NOT consulted - it
  /// is the presentation axis (capabilities.go), and this client has no
  /// capability-gated surface to unlock.
  bool usable(String id) {
    final m = module(id);
    return m != null && m.installed && m.enabled && m.available;
  }

  /// The module row's own words for what is not in place: the false axes
  /// in wire vocabulary, server order. Empty when the module is usable or
  /// not listed at all (nothing was claimed false).
  List<String> blockingAxes(String id) {
    final m = module(id);
    if (m == null) return const [];
    return <String>[
      if (!m.installed) 'installed',
      if (!m.enabled) 'enabled',
      if (!m.available) 'available',
    ];
  }

  Future<void> refresh() async {
    phase = CapabilitiesPhase.loading;
    notifyListeners();
    final gen.CapabilityView res;
    try {
      res = await client.capabilities();
    } on ApiError catch (e) {
      error = e;
      phase = CapabilitiesPhase.refused;
      notifyListeners();
      return;
    } on Exception {
      // Transport failure: no envelope exists. Never reshaped into a
      // module fact.
      error = null;
      phase = CapabilitiesPhase.unreachable;
      notifyListeners();
      return;
    }
    modules = res.modules;
    error = null;
    phase = CapabilitiesPhase.ready;
    notifyListeners();
  }
}
