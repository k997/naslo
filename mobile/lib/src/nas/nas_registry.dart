/*
 * Multi-NAS registry (naslo-awk seam ③) - the client-side NAS list of
 * architecture.md §11.2: every NAS is an independent instance of the
 * same API + session model; switching is a client capability; there is
 * no server-side multi-NAS surface. The registry stores only
 * NON-SECRET metadata (id/name/base URL); session credentials live in
 * the secure-store vault (seam ④), never here.
 */
import 'dart:convert';
import 'dart:math';

/// One registered NAS (value object; JSON-stable).
class NasInstance {
  const NasInstance({
    required this.id,
    required this.name,
    required this.baseUrl,
  });

  factory NasInstance.fromJson(Map<String, Object?> j) => NasInstance(
        id: j['id']! as String,
        name: j['name']! as String,
        baseUrl: Uri.parse(j['baseUrl']! as String),
      );

  /// Stable random identity (UUIDv4); the namespace key for the vault,
  /// the cookie jar and the on-disk cache of this instance.
  final String id;
  final String name;
  final Uri baseUrl;

  Map<String, Object?> toJson() => <String, Object?>{
        'id': id,
        'name': name,
        'baseUrl': baseUrl.toString(),
      };

  @override
  bool operator ==(Object other) =>
      other is NasInstance && other.id == id && other.baseUrl == baseUrl;

  @override
  int get hashCode => Object.hash(id, baseUrl);

  @override
  String toString() => 'NasInstance($name, $baseUrl)';
}

/// Persistence seam for the registry (plain storage is FINE here - the
/// payload is non-secret metadata by construction; the vault pins that).
abstract class NasRegistryStore {
  /// The stored registry JSON, or null when nothing was stored yet.
  Future<String?> load();

  Future<void> save(String json);
}

class NasRegistry {
  NasRegistry({required NasRegistryStore store, String Function()? newId})
      : _store = store,
        _newId = newId;

  final NasRegistryStore _store;
  final String Function()? _newId;

  final List<NasInstance> _instances = <NasInstance>[];
  bool _loaded = false;

  List<NasInstance> get instances => List.unmodifiable(_instances);

  Future<void> load() async {
    if (_loaded) return;
    final raw = await _store.load();
    if (raw != null && raw.isNotEmpty) {
      final list = (const JsonDecoder().convert(raw) as List<Object?>)
          .cast<Map<String, Object?>>()
          .map(NasInstance.fromJson)
          .toList();
      _instances
        ..clear()
        ..addAll(list);
    }
    _loaded = true;
  }

  Future<NasInstance> add({
    required String name,
    required Uri baseUrl,
    String? id,
  }) async {
    final instance = NasInstance(
      id: id ?? (_newId?.call() ?? _defaultId()),
      name: name,
      baseUrl: baseUrl,
    );
    if (_instances.any((i) => i.baseUrl == baseUrl)) {
      throw ArgumentError('NAS already registered: $baseUrl');
    }
    _instances.add(instance);
    await _persist();
    return instance;
  }

  Future<void> rename(String id, String name) async {
    _replace(id, (i) => NasInstance(id: i.id, name: name, baseUrl: i.baseUrl));
    await _persist();
  }

  Future<void> remove(String id) async {
    _instances.removeWhere((i) => i.id == id);
    await _persist();
  }

  NasInstance? byId(String id) {
    for (final i in _instances) {
      if (i.id == id) return i;
    }
    return null;
  }

  void _replace(String id, NasInstance Function(NasInstance) f) {
    for (var k = 0; k < _instances.length; k++) {
      if (_instances[k].id == id) {
        _instances[k] = f(_instances[k]);
        return;
      }
    }
    throw ArgumentError('no such NAS: $id');
  }

  Future<void> _persist() =>
      _store.save(const JsonEncoder().convert(_instances.map((i) => i.toJson()).toList()));

  static String _defaultId() {
    // RFC 4122 v4 over Random.secure - kept inline so the registry stays
    // pure dart:io/convert (no flutter deps).
    final rng = Random.secure();
    final b = List<int>.generate(16, (_) => rng.nextInt(256));
    b[6] = (b[6] & 0x0f) | 0x40;
    b[8] = (b[8] & 0x3f) | 0x80;
    return b.map((x) => x.toRadixString(16).padLeft(2, '0')).join();
  }
}
