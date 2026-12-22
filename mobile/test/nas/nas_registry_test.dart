/*
 * Multi-NAS registry pins (naslo-awk seam ③): NON-secret metadata only,
 * stable ids are the isolation namespace, dedupe by base URL, and every
 * mutation persists through the store.
 */
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';

class MemoryRegistryStore implements NasRegistryStore {
  final List<String> writes = [];
  String? _value;

  @override
  Future<String?> load() async => _value;

  @override
  Future<void> save(String json) async {
    writes.add(json);
    _value = json;
  }

  String? lastJson() => _value;
}

void main() {
  test('add persists and assigns stable unique ids', () async {
    final store = MemoryRegistryStore();
    final registry = NasRegistry(store: store);
    final a = await registry.add(
        name: 'home', baseUrl: Uri.parse('http://192.168.1.10:8090'));
    final b = await registry.add(
        name: 'work', baseUrl: Uri.parse('http://192.168.1.11:8090'));
    expect(a.id, isNot(b.id));
    expect(store.writes, hasLength(2));
  });

  test('duplicate base URL is refused (ALREADY_EXISTS semantics)', () async {
    final registry = NasRegistry(store: MemoryRegistryStore());
    await registry.add(name: 'a', baseUrl: Uri.parse('http://10.0.0.1:8090'));
    expect(
      () => registry.add(name: 'b', baseUrl: Uri.parse('http://10.0.0.1:8090')),
      throwsArgumentError,
    );
  });

  test('load round-trips instances across processes', () async {
    final store = MemoryRegistryStore();
    final first = NasRegistry(store: store);
    await first.add(name: 'home', baseUrl: Uri.parse('http://10.0.0.5:8090'));

    final second = NasRegistry(store: store);
    await second.load();
    expect(second.instances, hasLength(1));
    expect(second.instances.single.name, 'home');
    expect(second.instances.single.baseUrl.host, '10.0.0.5');
  });

  test('remove and rename persist', () async {
    final store = MemoryRegistryStore();
    final registry = NasRegistry(store: store);
    final a = await registry.add(name: 'a', baseUrl: Uri.parse('http://10.0.0.1:1'));
    await registry.rename(a.id, 'renamed');
    expect(registry.byId(a.id)!.name, 'renamed');
    await registry.remove(a.id);
    expect(registry.byId(a.id), isNull);
    expect(store.writes, hasLength(3));
    expect(registry.instances, isEmpty);
  });

  test('registry payload never carries cookie material (plain storage '
      'is non-secret BY CONSTRUCTION)', () async {
    final store = MemoryRegistryStore();
    final registry = NasRegistry(store: store);
    await registry.add(name: 'a', baseUrl: Uri.parse('http://10.0.0.1:1'));
    expect(store.lastJson(), isNot(contains('naslo_session')));
    expect(store.lastJson(), isNot(contains('Set-Cookie')));
  });
}
