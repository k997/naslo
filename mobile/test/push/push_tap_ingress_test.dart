import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/push/pending_tap.dart';
import 'package:naslo_mobile/src/push/push_devices.dart';
import 'package:naslo_mobile/src/push/push_tap_ingress.dart';

import '../helpers/memory_registry_store.dart';

void main() {
  test('cold/warm provider UID accepts only opaque strings, no casts', () {
    expect(pushNotificationUid('n-0042'), 'n-0042');
    for (final raw in [
      null,
      42,
      true,
      <String, Object>{'uid': 'n-1'},
      ['n-1'],
    ]) {
      expect(
        () => pushNotificationUid(raw),
        throwsA(
          isA<PushTapRefusal>().having(
            (e) => e.kind,
            'kind',
            PushTapRefusalKind.invalidUid,
          ),
        ),
      );
    }
  });
  late NasRegistry registry;
  late PushDeviceRegistry registrations;
  late PendingTapBook pending;
  late NasInstance first;
  setUp(() async {
    registry = NasRegistry(store: MemoryRegistryStore());
    first = await registry.add(
      name: 'first',
      baseUrl: Uri.parse('https://first.invalid'),
    );
    registrations = PushDeviceRegistry(store: MemoryPushRegistrationStore());
    pending = PendingTapBook(store: MemoryPendingTapStore());
    await pending.set(
      PendingNotificationTap(
        instanceId: 'existing',
        notificationUid: 'existing-uid',
        receivedAt: DateTime.utc(2026),
      ),
    );
  });

  Future<void> register(String instance) => registrations.put(
    instance,
    const PushDeviceRecord(
      deviceId: 'pd-1',
      token: 'current-token',
      label: 'device',
    ),
  );

  Future<void> tap({String uid = 'notif-1', String? token = 'current-token'}) =>
      acceptPushTap(
        uid: uid,
        token: token,
        registry: registry,
        registrations: registrations,
        pending: pending,
      );

  test(
    'unique current token registration persists and notifies warm/cold consumers',
    () async {
      await register(first.id);
      var notified = 0;
      pending.addListener(() => notified++);
      await tap();
      expect(pending.current!.instanceId, first.id);
      expect(pending.current!.notificationUid, 'notif-1');
      expect(notified, 1);
    },
  );

  test('unresolved current token leaves prior intent intact', () async {
    await expectLater(tap(), throwsA(isA<PushTapRefusal>()));
    expect(pending.current!.notificationUid, 'existing-uid');
  });

  test(
    'same token on two configured NAS refuses without replacing intent',
    () async {
      final second = await registry.add(
        name: 'second',
        baseUrl: Uri.parse('https://second.invalid'),
      );
      await register(first.id);
      await register(second.id);
      await expectLater(
        tap(),
        throwsA(
          isA<PushTapRefusal>().having(
            (e) => e.kind,
            'kind',
            PushTapRefusalKind.ambiguousDestination,
          ),
        ),
      );
      expect(pending.current!.notificationUid, 'existing-uid');
    },
  );

  test('removed NAS records cannot identify a destination', () async {
    await register('removed');
    await expectLater(
      tap(),
      throwsA(
        isA<PushTapRefusal>().having(
          (e) => e.kind,
          'kind',
          PushTapRefusalKind.unresolvedDestination,
        ),
      ),
    );
  });

  test('invalid UID or absent token never replaces existing intent', () async {
    await register(first.id);
    for (final uid in ['https://attacker.invalid', '/data/private.jpg', '']) {
      await expectLater(tap(uid: uid), throwsA(isA<PushTapRefusal>()));
    }
    await expectLater(tap(token: null), throwsA(isA<PushTapRefusal>()));
    expect(pending.current!.notificationUid, 'existing-uid');
  });
}
