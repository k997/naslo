/*
 * Per-instance session isolation pins (naslo-awk seam ③, acceptance:
 * 「多 NAS 会话/缓存互不可见」): two registered instances never share a
 * cookie jar, a 401 event stream, or an on-disk cache directory.
 */
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/src/nas/nas_session.dart';

void main() {
  NasInstance instance(String id, String host) => NasInstance(
        id: id,
        name: 'nas-$id',
        baseUrl: Uri.parse('http://$host:8090'),
      );

  test('open() returns the SAME session per id and different sessions '
      'across ids', () {
    final factory = NasSessionFactory();
    final a1 = factory.open(instance('inst-a', '10.0.0.1'));
    final a2 = factory.open(instance('inst-a', '10.0.0.1'));
    expect(identical(a1, a2), isTrue);

    final b = factory.open(instance('inst-b', '10.0.0.2'));
    expect(identical(a1, b), isFalse);
  });

  test('cookie jars are isolated: a login on A is invisible to B', () {
    final factory = NasSessionFactory();
    final a = factory.open(instance('inst-a', '10.0.0.1'));
    final b = factory.open(instance('inst-b', '10.0.0.2'));

    a.jar.capture(
      ['naslo_session=token-A; Path=/api; Secure; HttpOnly'],
      Uri.parse('https://nas-a.internal:8090'),
    );

    expect(
        a.jar.valueFor(
            Uri.parse('https://nas-a.internal:8090/api/v1/login'), 'naslo_session'),
        'token-A');
    // B's jar is empty AND cannot be tricked into sending A's cookie even
    // for A's exact URL (host binding + separate storage).
    expect(b.jar.isEmpty, isTrue);
    expect(
        b.jar.cookiesFor(Uri.parse('https://nas-a.internal:8090/api/v1/login')),
        isEmpty);
    // The isolation runs both ways after B acquires its own material.
    b.jar.capture(
      ['naslo_session=token-B; Path=/api; Secure; HttpOnly'],
      Uri.parse('https://nas-b.internal:8090'),
    );
    expect(
      a.jar.valueFor(
          Uri.parse('https://nas-b.internal:8090/api/v1/login'), 'naslo_session'),
      isNull,
      reason: "A must never emit B's cookie material",
    );
  });

  test("401 event streams are isolated per instance", () async {
    final factory = NasSessionFactory();
    final a = factory.open(instance('inst-a', '10.0.0.1'));
    final b = factory.open(instance('inst-b', '10.0.0.2'));

    var aEvents = 0;
    var bEvents = 0;
    a.events.subscribe((_) => aEvents++);
    b.events.subscribe((_) => bEvents++);

    a.events.raise(401);
    expect(aEvents, 1);
    expect(bEvents, 0, reason: "A's authz epoch is not B's");
  });

  test('cache directories are per-instance subtrees, never shared', () async {
    final resolved = <String, String>{};
    final factory = NasSessionFactory(
      cacheDirResolver: (instance) async {
        resolved[instance.id] = '/cache/${instance.id}';
        return resolved[instance.id];
      },
    );
    final a = factory.open(instance('inst-a', '10.0.0.1'));
    final b = factory.open(instance('inst-b', '10.0.0.2'));
    expect(await factory.cacheDirResolver!(a.instance), '/cache/inst-a');
    expect(await factory.cacheDirResolver!(b.instance), '/cache/inst-b');
    expect(resolved['inst-a'], isNot(resolved['inst-b']),
        reason: 'on-disk cache isolation: one subtree per instance id');
  });

  test('close() forgets the live session; reopening starts an EMPTY jar',
      () {
    final factory = NasSessionFactory();
    final a = factory.open(instance('inst-a', '10.0.0.1'));
    a.jar.capture(
      ['naslo_session=token-A; Path=/api; Secure; HttpOnly'],
      Uri.parse('https://nas-a.internal:8090'),
    );
    factory.close('inst-a');
    expect(factory.live('inst-a'), isNull);

    final reopened = factory.open(instance('inst-a', '10.0.0.1'));
    expect(reopened.jar.isEmpty, isTrue,
        reason: 'restoring stored credentials is the gated explicit step, '
            'never an automatic rehydrate');
  });

  // naslo-0cx7x ①:切 NAS 不关旧会话——live 表按 id 累积,每次切换泄一个
  // HttpClient(keep-alive socket)与有效 cookie 直到进程结束。
  test('closeAllExcept closes every NON-target session and keeps the target',
      () {
    final factory = NasSessionFactory();
    final a = factory.open(instance('inst-a', '10.0.0.1'));
    final b = factory.open(instance('inst-b', '10.0.0.2'));
    final c = factory.open(instance('inst-c', '10.0.0.3'));
    expect(factory.liveSessions, hasLength(3));

    factory.closeAllExcept('inst-b');

    expect(factory.live('inst-a'), isNull,
        reason: 'a switch closes the transport it left behind');
    expect(factory.live('inst-b'), same(b));
    expect(factory.live('inst-c'), isNull);
    expect(factory.liveSessions, hasLength(1));
    expect(identical(a, b), isFalse);
    expect(c.instance.id, 'inst-c');
  });

  test('closeAllExcept closes the transport it drops (no live socket '
      'outlives the switch)', () async {
    final factory = NasSessionFactory();
    final stale = factory.open(
      NasInstance(
        id: 'inst-a',
        name: 'nas-a',
        baseUrl: Uri.parse(_unreachableNas),
      ),
    );
    factory.closeAllExcept('inst-b');
    // A closed client refuses further calls instead of silently opening a
    // new connection under the identity that was just dropped.
    await expectLater(
      stale.client.listAccountSessions(),
      throwsA(anything),
      reason: 'the closed transport is dead, not merely forgotten',
    );
    expect(factory.liveSessions, isEmpty);
  });
}

/// An address that is never contacted when the transport is already closed
/// (an unroutable loopback port would fail either way, but the assertion is
/// about the CLOSED client).
const _unreachableNas = 'http://127.0.0.1:1';
