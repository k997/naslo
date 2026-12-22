/*
 * Push device coordinator pins (naslo-0t4.5.8) against the loopback
 * FakeNasd push-devices face (shapes replay internal/api/push_devices.go):
 *
 *  - register POSTs {token,label} verbatim, rides the CSRF gate, and the
 *    local record is written only after the list re-read shows the row
 *    (写后必观察);
 *  - no platform token = typed refusal with ZERO wire calls (honest
 *    degradation - never a fabricated registration);
 *  - same-token re-register is the server's ownership transfer (one row);
 *  - deregister proves revocation by the re-read: row gone -> record
 *    cleared; 204-but-row-still-there -> typed UNCERTAIN, record KEPT;
 *    404 proves absence server-side and clears a stale record;
 *  - multi-NAS isolation: a second instance's coordinator cannot see or
 *    clear the first instance's local record (keys are per instance);
 *  - unauthenticated calls answer the typed 401 envelope.
 *
 * Plain (non-fake-async) tests over real loopback sockets (sse_client
 * test hosting pattern).
 */
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/api/api_error.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/push/push_devices.dart';

import '../helpers/fake_nasd.dart';
import '../helpers/fake_token_source.dart';

void main() {
  late FakeNasd nasd;
  late NasdClient client;

  setUp(() async {
    nasd = FakeNasd();
    await nasd.start();
    client = NasdClient.connect(nasd.url);
    await client.login(loginName: 'admin', password: 'correct horse');
  });

  tearDown(() async {
    client.close();
    await nasd.stop();
  });

  PushDeviceCoordinator coordinator({
    DeviceTokenSource? tokens,
    PushDeviceRegistry? registry,
    String instanceId = 'inst-a',
  }) =>
      PushDeviceCoordinator(
        client: client,
        instanceId: instanceId,
        registry: registry ?? PushDeviceRegistry(
            store: MemoryPushRegistrationStore()),
        tokens: tokens ?? FakeTokenSource('fcm-token-abc'),
      );

  test('register posts the contract body, rides CSRF, and the local '
      'record lands only after the re-read confirms the row', () async {
    final registry = PushDeviceRegistry(store: MemoryPushRegistrationStore());
    final c = coordinator(tokens: FakeTokenSource('fcm-token-abc'), registry: registry);
    await registry.load();

    final device = await c.register(label: 'Naslo 移动设备');

    // Wire: exact path and body shape.
    final post = nasd.lastWhere((r) =>
        r.method == 'POST' && r.path == '/api/v1/push-devices');
    expect(post, isNotNull);
    expect(post!.body, contains('"token":"fcm-token-abc"'));
    expect(post.body, contains('"label":"Naslo 移动设备"'));
    // The transport passed the CSRF double-submit gate (the fake would
    // have answered 403 otherwise) - nothing to assert beyond 201 here.

    // Server projection: minted pd-* id, session principal, echoed token.
    expect(device.id, startsWith('pd-'));
    expect(device.principal, 'u-00000001');
    expect(device.token, 'fcm-token-abc');

    // 写后必观察: the list was re-read after the 201.
    expect(
      nasd.log.where((r) =>
          r.method == 'GET' && r.path == '/api/v1/push-devices'),
      isNotEmpty,
    );
    expect(nasd.pushDeviceRows, hasLength(1));

    // The local record has EXACTLY the three non-secret keys.
    final record = registry.byInstance('inst-a');
    expect(record, isNotNull);
    expect(
      record!.toJson().keys.toSet(),
      <String>{'deviceId', 'token', 'label'},
    );
    expect(record.deviceId, device.id);
  });

  test('no platform token = typed refusal and ZERO wire calls', () async {
    final c = coordinator(tokens: const NoPlatformTokenSource());
    await expectLater(c.register(label: 'x'), throwsA(isA<PushTokenUnavailable>()));
    expect(
      nasd.log.where((r) => r.path.startsWith('/api/v1/push-devices')),
      isEmpty,
      reason: 'an unavailable channel must not fabricate a registration',
    );
  });

  test('same token re-register is the ownership transfer: one row, '
      'updated label, record updated', () async {
    final registry = PushDeviceRegistry(store: MemoryPushRegistrationStore());
    final c = coordinator(registry: registry);
    await c.register(label: 'first');
    final second = await c.register(label: 'second');

    expect(nasd.pushDeviceRows, hasLength(1),
        reason: 'token UNIQUE: one device, one association');
    expect(nasd.pushDeviceRows.single['label'], 'second');
    expect(second.id, nasd.pushDeviceRows.single['id']);
    expect(registry.byInstance('inst-a')!.label, 'second');
  });

  test('deregister deletes, re-reads, and clears the local record only '
      'when the revocation is observed', () async {
    final registry = PushDeviceRegistry(store: MemoryPushRegistrationStore());
    final c = coordinator(registry: registry);
    final device = await c.register(label: 'phone');

    await c.deregister();

    expect(
      nasd.lastWhere((r) =>
          r.method == 'DELETE' &&
          r.path == '/api/v1/push-devices/${device.id}'),
      isNotNull,
    );
    expect(nasd.pushDeviceRows, isEmpty,
        reason: 'acceptance 1: the association is revoked server-side');
    expect(registry.byInstance('inst-a'), isNull,
        reason: 'the record is cleared only after the re-read proved it');
  });

  test('204 but the row still lists = typed UNCERTAIN, record kept',
      () async {
    final registry = PushDeviceRegistry(store: MemoryPushRegistrationStore());
    final c = coordinator(registry: registry);
    await c.register(label: 'phone');

    nasd.pushDeregisterLeavesRow = true;
    await expectLater(
      c.deregister(),
      throwsA(isA<PushDeregisterUncertain>()),
    );
    expect(registry.byInstance('inst-a'), isNotNull,
        reason: 'an unproven revocation never clears the record');
  });

  test('404 proves absence server-side and clears a stale record',
      () async {
    final registry = PushDeviceRegistry(store: MemoryPushRegistrationStore());
    final c = coordinator(registry: registry);
    await c.register(label: 'phone');
    final staleId = registry.byInstance('inst-a')!.deviceId;

    // The row disappears server-side out-of-band (e.g. deregistered from
    // another install); the local record is now stale.
    nasd.pushDeviceRows.clear();

    await c.deregister(); // must NOT throw: 404 IS the proof of absence

    expect(registry.byInstance('inst-a'), isNull);
    expect(staleId, startsWith('pd-'));
  });

  test('multi-NAS isolation: instance B never sees or clears instance A '
      'local record', () async {
    final registry = PushDeviceRegistry(store: MemoryPushRegistrationStore());
    final a = coordinator(registry: registry, instanceId: 'inst-a');
    final b = coordinator(registry: registry, instanceId: 'inst-b');

    await a.register(label: 'phone');
    expect(registry.byInstance('inst-a'), isNotNull);
    expect(b.registryRecord, isNull,
        reason: 'per-instance keys: B has no record of A');

    // B's own (absent) registration cannot delete A's record.
    await expectLater(b.deregister(), throwsA(isA<PushRegistrationAbsent>()));
    expect(registry.byInstance('inst-a'), isNotNull);
  });

  test('unauthenticated calls answer the typed envelope', () async {
    final anonymous = NasdClient.connect(nasd.url);
    try {
      final c = PushDeviceCoordinator(
        client: anonymous,
        instanceId: 'inst-a',
        registry: PushDeviceRegistry(store: MemoryPushRegistrationStore()),
        tokens: FakeTokenSource('fcm-token-abc'),
      );
      await expectLater(
        c.register(label: 'x'),
        throwsA(isA<ApiError>().having((e) => e.status, 'status', 401)),
      );
    } finally {
      anonymous.close();
    }
  });

  test('the plain registration record never carries cookie material',
      () async {
    final store = MemoryPushRegistrationStore();
    final c = coordinator(registry: PushDeviceRegistry(store: store));
    await c.register(label: 'phone');
    expect(store.lastJson, isNotNull);
    expect(store.lastJson, isNot(contains('naslo_session')));
    expect(store.lastJson, isNot(contains('fake-session')));
    expect(store.lastJson, isNot(contains('csrf')));
  });
}
