/*
 * Shared in-memory doubles for host-side tests. These REPLACE platform
 * plugins at the seam interfaces - widget tests build the same
 * composition graph as main.dart but with these.
 */
import 'package:naslo_mobile/src/nas/nas_registry.dart';

/// Plain-storage registry double. Exposes the raw stored JSON so tests
/// can pin that NO secret material ever reaches plain storage.
class MemoryRegistryStore implements NasRegistryStore {
  String? lastJson;

  @override
  Future<String?> load() async => lastJson;

  @override
  Future<void> save(String json) async {
    lastJson = json;
  }
}
