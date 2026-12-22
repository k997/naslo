/*
 * Vault pins (naslo-awk seams ④③): session credentials live ONLY under
 * the SecureStore, namespaced per instance id, honest-absent on corrupt
 * records, and dead cookies never resurrect.
 */
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/api/cookie_jar.dart';
import 'package:naslo_mobile/src/secure/nas_credential_vault.dart';
import 'package:naslo_mobile/src/secure/secure_store.dart';

void main() {
  // The wire shape nasd mints (internal/api/setup.go), verbatim.
  String liveSession({int maxAge = 3600, String value = 'tok-1'}) =>
      'naslo_session=$value; Path=/api; Max-Age=$maxAge; '
      'Secure; HttpOnly; SameSite=Strict';

  test('saveJar/load round-trips the cookie material under the instance key',
      () async {
    final secure = InMemorySecureStore();
    final vault = NasCredentialVault(secure);
    final jar = CookieJar();
    jar.capture([liveSession()], Uri.parse('https://nas-a.internal:8090'));

    await vault.saveJar('inst-a', jar);
    expect(secure.contains(NasCredentialVault.keyFor('inst-a')), isTrue);

    final record = await vault.load('inst-a');
    expect(record, isNotNull);
    final revived = CookieJar();
    revived.restore(record!.cookies);
    expect(
        revived.valueFor(
            Uri.parse('https://nas-a.internal:8090/api/v1/login'), 'naslo_session'),
        'tok-1');
  });

  test('per-instance keys are injective: one instance cannot read another',
      () async {
    final secure = InMemorySecureStore();
    final vault = NasCredentialVault(secure);
    final jarA = CookieJar();
    jarA.capture([liveSession(value: 'token-A')],
        Uri.parse('https://nas-a.internal:8090'));
    final jarB = CookieJar();
    jarB.capture([liveSession(value: 'token-B')],
        Uri.parse('https://nas-b.internal:8090'));

    await vault.saveJar('inst-a', jarA);
    await vault.saveJar('inst-b', jarB);

    final loadedB = await vault.load('inst-b');
    final revived = CookieJar();
    revived.restore(loadedB!.cookies);
    expect(
      revived.valueFor(
          Uri.parse('https://nas-b.internal:8090/api/v1/login'), 'naslo_session'),
      'token-B',
      reason: 'inst-b record is its own');
    expect(loadedB.cookies.single.value, isNot(contains('token-A')));
    expect(
        NasCredentialVault.keyFor('inst-a'),
        isNot(NasCredentialVault.keyFor('inst-b')));
  });

  test('capture drops expired cookies: a dead snapshot never resurrects '
      'as a login', () async {
    final vault = NasCredentialVault(InMemorySecureStore());
    final jar = CookieJar();
    jar.capture(
        [liveSession(maxAge: 0)], Uri.parse('https://nas-a.internal:8090'));
    await vault.saveJar('inst-a', jar);
    final record = await vault.load('inst-a');
    expect(record!.cookies, isEmpty);
  });

  test('corrupt record is honest absence, not a crash or a resurrect',
      () async {
    final secure = InMemorySecureStore();
    final vault = NasCredentialVault(secure);
    await secure.write(NasCredentialVault.keyFor('inst-a'), '{not json');
    expect(await vault.load('inst-a'), isNull);
  });

  test('clear removes the record', () async {
    final secure = InMemorySecureStore();
    final vault = NasCredentialVault(secure);
    final jar = CookieJar();
    jar.capture([liveSession()], Uri.parse('https://nas-a.internal:8090'));
    await vault.saveJar('inst-a', jar);
    await vault.clear('inst-a');
    expect(await vault.load('inst-a'), isNull);
    expect(secure.contains(NasCredentialVault.keyFor('inst-a')), isFalse);
  });
}
