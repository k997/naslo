import '../nas/nas_registry.dart';
import 'pending_tap.dart';
import 'push_devices.dart';

enum PushTapRefusalKind {
  invalidUid,
  unresolvedDestination,
  ambiguousDestination,
}

class PushTapRefusal implements Exception {
  const PushTapRefusal(this.kind);
  final PushTapRefusalKind kind;
  @override
  String toString() => 'push tap: refused (${kind.name})';
}

String pushNotificationUid(Object? value) {
  if (value is! String || !RegExp(r'^[A-Za-z0-9_-]{1,128}$').hasMatch(value)) {
    throw const PushTapRefusal(PushTapRefusalKind.invalidUid);
  }
  return value;
}

/// No network probes and no payload addresses. Only a unique local registration
/// for the current platform token may identify a user-configured NAS.
Future<void> acceptPushTap({
  required String uid,
  required String? token,
  required NasRegistry registry,
  required PushDeviceRegistry registrations,
  required PendingTapBook pending,
}) async {
  pushNotificationUid(uid);
  await registry.load();
  await registrations.load();
  final matches = registry.instances
      .where(
        (instance) =>
            token != null &&
            token.isNotEmpty &&
            registrations.byInstance(instance.id)?.token == token,
      )
      .toList();
  if (matches.length != 1) {
    throw PushTapRefusal(
      matches.isEmpty
          ? PushTapRefusalKind.unresolvedDestination
          : PushTapRefusalKind.ambiguousDestination,
    );
  }
  await pending.set(
    PendingNotificationTap(
      instanceId: matches.single.id,
      notificationUid: uid,
      receivedAt: DateTime.now().toUtc(),
    ),
  );
}
