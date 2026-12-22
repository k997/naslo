/*
 * Shared biometric double for host-side tests (seam ⑤).
 */
import 'package:naslo_mobile/src/bio/local_unlock.dart';

class FakeUnlock implements LocalUnlock {
  FakeUnlock({this.available = true, this.grants = true});

  final bool available;
  bool grants;
  int prompts = 0;
  String? lastReason;

  @override
  Future<bool> isAvailable() async => available;

  @override
  Future<bool> authenticate(String reason) async {
    prompts++;
    lastReason = reason;
    return grants;
  }
}
