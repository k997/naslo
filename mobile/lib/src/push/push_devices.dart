/*
 * Push device association seam (naslo-0t4.5.8; contract:
 * internal/api/push_devices.go, architecture.md §11.3).
 *
 * Wire contract, verbatim (all session-gated, principal = the session):
 *   POST   /api/v1/push-devices {token, label} -> 201 PushDevice
 *          same token re-registered = OWNERSHIP TRANSFER (reinstall onto
 *          another account) - one device, one association;
 *   GET    /api/v1/push-devices -> {devices: [...]}, registration order;
 *   DELETE /api/v1/push-devices/{id} -> 204; unknown id and another
 *          principal's id are the same 404 (no existence leak).
 *
 * Deregistration IS the revocation (验收 1): the server resolves push
 * routes from the surviving rows (devicesForPrincipal), so a deleted row
 * receives no further pushes. The client never trusts the 204 alone -
 * 写后必观察: the coordinator re-reads the list and only clears the local
 * record once the row is actually gone; a row that survives a 204 is a
 * typed UNCERTAIN with the record kept.
 *
 * Multi-NAS isolation: the coordinator is per-session, the local record
 * is keyed by instance id, and the calls ride that instance's cookie jar
 * - instance A's registration can never touch instance B's rows.
 *
 * Storage discipline: the device token is a device IDENTIFIER, not a
 * credential (§11.3 - the server echoes it in full on the self-service
 * face), so per-instance records live in PLAIN storage. They have no
 * field that could carry cookie material; the tests pin the record shape.
 */
import 'dart:convert' as dart_convert;

import 'package:nasd_api/api.dart' as gen;

import '../api/api_error.dart';
import '../api/nasd_client.dart';

/// The platform push token seam. Production: the official push channel
/// (FCM/APNs via Firebase Messaging). Tests: fakes. Null = the platform channel is not
/// wired on this install: a typed, honest absence - never a fabricated
/// registration.
abstract class DeviceTokenSource {
  Future<String?> currentToken();
}

/// Why a PRESENT platform seam still refused to mint a token
/// (naslo-qxaf). The vocabulary lives on the SEAM (next to
/// [DeviceTokenSource]), not on the Firebase implementation file, so the
/// coordinator can fold it into [PushTokenUnavailable] without any
/// consumer importing the concrete channel.
enum PushPlatformFailureKind {
  configuration,
  permissionDenied,
  apnsNotReady,
  unsupportedProvider,
  tokenUnavailable,
  platformUnavailable,
}

/// Never surfaces plugin error text: provider diagnostics can contain tokens.
class PushPlatformFailure implements Exception {
  const PushPlatformFailure(this.kind);
  final PushPlatformFailureKind kind;

  @override
  String toString() => 'push devices: platform refused (${kind.name})';
}

/// Production stand-in until the official channel lands (README T7):
/// answers "no token", so registration honestly refuses.
class NoPlatformTokenSource implements DeviceTokenSource {
  const NoPlatformTokenSource();

  @override
  Future<String?> currentToken() async => null;
}

/// One local registration record (value object; JSON-stable). Exactly
/// three fields - no cookie material can be expressed in this shape.
class PushDeviceRecord {
  const PushDeviceRecord({
    required this.deviceId,
    required this.token,
    required this.label,
  });

  factory PushDeviceRecord.fromJson(Map<String, Object?> j) =>
      PushDeviceRecord(
        deviceId: j['deviceId']! as String,
        token: j['token']! as String,
        label: j['label']! as String,
      );

  /// The server-minted "pd-*" id this install is known by on that NAS.
  final String deviceId;

  /// The platform device token (identifier, non-credential).
  final String token;
  final String label;

  Map<String, Object?> toJson() => <String, Object?>{
        'deviceId': deviceId,
        'token': token,
        'label': label,
      };
}

/// Plain persistence seam for per-instance records (one JSON blob; the
/// payload is non-secret by construction - see the header).
abstract class PushRegistrationStore {
  Future<String?> load();
  Future<void> save(String json);
}

/// In-memory double (tests, and the default when no platform glue is
/// wired into the composition root).
class MemoryPushRegistrationStore implements PushRegistrationStore {
  String? lastJson;

  @override
  Future<String?> load() async => lastJson;

  @override
  Future<void> save(String json) async {
    lastJson = json;
  }
}

/// Per-instance registration records, persisted as one JSON object keyed
/// by instance id. load() is idempotent.
class PushDeviceRegistry {
  PushDeviceRegistry({required PushRegistrationStore store})
      : _store = store;

  final PushRegistrationStore _store;
  final Map<String, PushDeviceRecord> _byInstance = {};
  bool _loaded = false;

  Future<void> load() async {
    if (_loaded) return;
    final raw = await _store.load();
    if (raw != null && raw.isNotEmpty) {
      final decoded =
          (dart_convert.jsonDecode(raw) as Map<Object?, Object?>)
              .cast<String, Object?>();
      decoded.forEach((instanceId, value) {
        _byInstance[instanceId] =
            PushDeviceRecord.fromJson(value! as Map<String, Object?>);
      });
    }
    _loaded = true;
  }

  PushDeviceRecord? byInstance(String instanceId) => _byInstance[instanceId];

  Future<void> put(String instanceId, PushDeviceRecord record) async {
    _byInstance[instanceId] = record;
    await _persist();
  }

  /// Removes the record. Only for a PROVEN revocation (the re-read no
  /// longer lists the row; a 404 proves absence server-side) or an
  /// explicit user decision - never on an unproven attempt.
  Future<void> remove(String instanceId) async {
    _byInstance.remove(instanceId);
    await _persist();
  }

  Future<void> _persist() {
    final json = dart_convert.jsonEncode(<String, Object?>{
      for (final e in _byInstance.entries) e.key: e.value.toJson(),
    });
    return _store.save(json);
  }
}

/// Typed outcomes (honest degradation; never a faked success).
class PushTokenUnavailable implements Exception {
  @override
  String toString() =>
      'push devices: no platform push token on this install '
      '(platform token unavailable)';
}

class PushRegistrationAbsent implements Exception {
  @override
  String toString() => 'push devices: no local registration record';
}

/// The server answered success but the list still shows the row - the
/// write is not observable as done (写后必观察 failure shape).
class PushRegistrationUncertain implements Exception {
  PushRegistrationUncertain(this.deviceId);
  final String deviceId;

  @override
  String toString() =>
      'push devices: registration $deviceId not observable in the list';
}

/// The DELETE answered 204 but the row still lists - UNCERTAIN, the local
/// record stays so a later session can retry.
class PushDeregisterUncertain implements Exception {
  PushDeregisterUncertain(this.deviceId);
  final String deviceId;

  @override
  String toString() =>
      'push devices: deregister of $deviceId answered 204 but the row '
      'still lists - outcome unproven, local record kept';
}

/// Registers/deregisters THIS install's push association against ONE NAS
/// session. Born per open session (the client's jar IS the multi-NAS
/// isolation boundary); the registry keeps the per-instance local record.
class PushDeviceCoordinator {
  PushDeviceCoordinator({
    required NasdClient client,
    required this.instanceId,
    required PushDeviceRegistry registry,
    DeviceTokenSource? tokens,
  })  : _client = client,
        _registry = registry,
        _tokens = tokens ?? const NoPlatformTokenSource();

  final NasdClient _client;
  final String instanceId;
  final PushDeviceRegistry _registry;
  final DeviceTokenSource _tokens;

  /// This install's local record for the owning instance (null = never
  /// registered here, or already proven revoked).
  PushDeviceRecord? get registryRecord => _registry.byInstance(instanceId);

  /// The rows the server answers for this principal (registration order,
  /// verbatim; absent collection reads as []).
  Future<List<gen.PushDevice>> list() => _client.pushDevicesList();

  /// Registers this install (or re-registers: same token = ownership
  /// transfer server-side). The local record is written only after the
  /// list re-read shows the row (写后必观察).
  Future<gen.PushDevice> register({
    required String label,
    String? token,
  }) async {
    final String? platformToken;
    try {
      platformToken = token ?? await _tokens.currentToken();
    } on PushPlatformFailure {
      // A PRESENT platform that refused (unconfigured Firebase, denied
      // permission, no Play services) is the same honest fact as a null
      // answer: no usable token on this device, and the wire was never
      // touched. Folding it here keeps every consumer on the
      // PushTokenUnavailable honest-degradation path (naslo-qxaf: the
      // UI generic catch-all mislabeled it "cannot reach the server").
      throw PushTokenUnavailable();
    }
    if (platformToken == null || platformToken.isEmpty) {
      throw PushTokenUnavailable();
    }
    final device = await _client.pushDeviceRegister(
      token: platformToken,
      label: label,
    );
    final listed = await list();
    if (!listed.any((d) => d.id == device.id)) {
      throw PushRegistrationUncertain(device.id);
    }
    await _registry.put(
      instanceId,
      PushDeviceRecord(deviceId: device.id, token: platformToken, label: label),
    );
    return device;
  }

  /// Deregisters this install's row (or an explicit [deviceId], e.g. a
  /// stale record). Revocation is proven by the re-read: the row must be
  /// gone from the list before the local record is cleared. A 404 also
  /// proves absence server-side (unknown id and another principal's id
  /// answer the same 404) and clears a stale local record.
  Future<void> deregister({String? deviceId}) async {
    final record = _registry.byInstance(instanceId);
    final id = deviceId ?? record?.deviceId;
    if (id == null || id.isEmpty) throw PushRegistrationAbsent();
    try {
      await _client.pushDeviceDeregister(id);
    } on ApiError catch (e) {
      if (e.status == 404) {
        // Absence proven server-side: the row cannot route pushes.
        if (record != null && record.deviceId == id) {
          await _registry.remove(instanceId);
        }
        return;
      }
      rethrow;
    }
    final listed = await list();
    if (listed.any((d) => d.id == id)) {
      throw PushDeregisterUncertain(id);
    }
    if (record != null && record.deviceId == id) {
      await _registry.remove(instanceId);
    }
  }
}
