/*
 * Notification-tap intent + the re-auth-gated detail read (naslo-0t4.5.8
 * acceptance 3: 点击通知后重新向用户配置的 NAS 地址鉴权,未鉴权状态不预
 * 取详情).
 *
 * The intent a push tap carries is deliberately minimal:
 *   {instanceId, notificationUid} - and NOTHING else.
 * No URL: the target address is resolved from the USER-CONFIGURED
 * registry (NasRegistry), never from payload data - a payload-supplied
 * URL would be an injection vector onto a fresh cold start. No content:
 * the detail is read from the server fact source after authentication,
 * never carried on the notification surface (push_content_policy.dart).
 *
 * The re-auth chain is the app's own, deliberately REUSED (no new auth
 * machinery): registry entry -> _openNas (biometric gate -> vault
 * rehydration -> sessionAlive probe) -> home phase. PendingTapResolver is
 * the single enforcement point of "no prefetch while unauthenticated":
 * it re-probes the session (defense in depth - even a caller in the home
 * phase cannot skip it) and only then reads /notifications. The probe and
 * the read both go to the user-configured address because the client is
 * bound to instance.baseUrl at construction (NasdClient.connect).
 *
 * Writer side: platform tap ingress calls PendingTapBook.set() only after
 * a unique current-token registration identifies a configured NAS. Warm
 * listeners and cold bootstrap both run the same app authentication chain.
 */
import 'dart:convert' as dart_convert;

import 'package:nasd_api/api.dart' as gen;
import 'package:flutter/foundation.dart';

import '../api/nasd_client.dart';

/// One tap intent (value object; JSON-stable). fromJson reads ONLY the
/// two known keys - unknown payload keys are ignored, never surfaced.
class PendingNotificationTap {
  const PendingNotificationTap({
    required this.instanceId,
    required this.notificationUid,
    required this.receivedAt,
  });

  factory PendingNotificationTap.fromJson(Map<String, Object?> j) =>
      PendingNotificationTap(
        instanceId: j['instanceId']! as String,
        notificationUid: j['notificationUid']! as String,
        receivedAt: DateTime.parse(j['receivedAt']! as String),
      );

  final String instanceId;
  final String notificationUid;
  final DateTime receivedAt;

  Map<String, Object?> toJson() => <String, Object?>{
        'instanceId': instanceId,
        'notificationUid': notificationUid,
        'receivedAt': receivedAt.toIso8601String(),
      };
}

abstract class PendingTapStore {
  Future<String?> load();
  Future<void> save(String json);
}

/// In-memory double (tests, and the default when no platform glue is
/// wired into the composition root).
class MemoryPendingTapStore implements PendingTapStore {
  String? lastJson;

  @override
  Future<String?> load() async => lastJson;

  @override
  Future<void> save(String json) async {
    lastJson = json;
  }
}

/// Holds at most ONE pending intent: the OS starts one cold run per tap
/// and a newer tap replaces an older unread one. load() is idempotent.
class PendingTapBook extends ChangeNotifier {
  PendingTapBook({required PendingTapStore store}) : _store = store;

  final PendingTapStore _store;
  PendingNotificationTap? _current;
  bool _loaded = false;

  PendingNotificationTap? get current => _current;

  Future<void> load() async {
    if (_loaded) return;
    final raw = await _store.load();
    if (raw != null && raw.isNotEmpty) {
      try {
        _current = PendingNotificationTap.fromJson(
          (dart_convert.jsonDecode(raw) as Map<Object?, Object?>)
              .cast<String, Object?>(),
        );
      } on FormatException {
        // A corrupt intent is dead evidence, not a route - honest absence.
        _current = null;
      }
    }
    _loaded = true;
  }

  Future<void> set(PendingNotificationTap tap) async {
    final raw = dart_convert.jsonEncode(tap.toJson());
    await _store.save(raw);
    if (await _store.load() != raw) {
      throw StateError('push tap: persisted intent could not be observed');
    }
    _current = tap;
    _loaded = true;
    notifyListeners();
  }

  /// Consumes the intent (called only after the terminal read attempt:
  /// found, or provably not listable; a refused/uncertain read KEEPS it).
  Future<void> clear() async {
    _current = null;
    await _store.save('');
  }
}

/// How the gated detail read ended.
enum TapDetailKind { found, unauthenticated, notListed }

class TapDetailResolution {
  const TapDetailResolution._(this.kind, this.record);

  final TapDetailKind kind;

  /// Non-null only for [TapDetailKind.found] - the fact-source row.
  final gen.NotificationRecord? record;

  static final TapDetailResolution unauthenticated =
      const TapDetailResolution._(TapDetailKind.unauthenticated, null);
}

/// THE enforcement point of acceptance 3: reads a tapped notification's
/// detail ONLY against a proven-authenticated session on the
/// user-configured address. Unauthenticated = zero /notifications calls
/// (pinned against the recorded wire log).
class PendingTapResolver {
  PendingTapResolver({this.maxPages = 5});

  /// Bound on the fact-source walk (5 x 100 rows); beyond that the intent
  /// answers notListed instead of paging forever.
  final int maxPages;

  Future<TapDetailResolution> resolve({
    required NasdClient client,
    required String notificationUid,
  }) async {
    // The probe IS the re-auth verification (sessionAlive rides
    // GET /account/sessions on the instance's own base URL; a dead
    // session answers false; a transport failure rethrows - UNCERTAIN
    // never collapses into "not authenticated").
    final alive = await client.sessionAlive();
    if (!alive) return TapDetailResolution.unauthenticated;

    String? cursor;
    for (var page = 0; page < maxPages; page++) {
      final res = await client.notificationsList(
        limit: 100,
        cursor: cursor,
      );
      for (final r in res.notifications) {
        if (r.uid == notificationUid) {
          return TapDetailResolution._(TapDetailKind.found, r);
        }
      }
      if (res.complete) break;
      cursor = res.nextCursor;
    }
    return const TapDetailResolution._(TapDetailKind.notListed, null);
  }
}
