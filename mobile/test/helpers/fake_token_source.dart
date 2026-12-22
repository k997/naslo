/*
 * Shared push-seam test double (naslo-0t4.5.8): a programmable platform
 * token source. Null token = the "official channel not wired" shape the
 * honest-degradation pins exercise.
 */
import 'package:naslo_mobile/src/push/push_devices.dart';

class FakeTokenSource implements DeviceTokenSource {
  FakeTokenSource([this.token]);

  final String? token;

  @override
  Future<String?> currentToken() async => token;
}
