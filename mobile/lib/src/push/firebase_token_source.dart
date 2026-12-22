import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:flutter/services.dart';

import 'push_devices.dart';

// The failure vocabulary is owned by the DeviceTokenSource seam
// (push_devices.dart); re-exported here so the existing import surface
// (main.dart wiring, tests) keeps resolving.
export 'push_devices.dart' show PushPlatformFailure, PushPlatformFailureKind;

/// Permission is requested only on the user's register-device action.
/// Firebase initialization is lazy so an unconfigured install can still login.
class FirebaseDeviceTokenSource implements DeviceTokenSource {
  FirebaseDeviceTokenSource({
    required Future<FirebaseMessaging> Function() messaging,
    required this.isApple,
    this.provider = 'fcm',
  }) : _messaging = messaging;

  final Future<FirebaseMessaging> Function() _messaging;
  final bool isApple;
  final String provider;

  @override
  Future<String?> currentToken() async {
    if (provider != 'fcm' && provider != 'apns' ||
        provider == 'apns' && !isApple) {
      throw const PushPlatformFailure(
        PushPlatformFailureKind.unsupportedProvider,
      );
    }
    try {
      final messaging = await _messaging();
      final permission = await messaging.requestPermission();
      if (permission.authorizationStatus != AuthorizationStatus.authorized &&
          permission.authorizationStatus != AuthorizationStatus.provisional) {
        throw const PushPlatformFailure(
          PushPlatformFailureKind.permissionDenied,
        );
      }
      String? apns;
      if (isApple) {
        apns = await messaging.getAPNSToken();
        if (apns == null || apns.isEmpty) {
          throw const PushPlatformFailure(PushPlatformFailureKind.apnsNotReady);
        }
      }
      // APNs and FCM tokens are different identifiers. Never register an FCM
      // token against an APNs NAS, or return a cached token after denial.
      final token = provider == 'apns' ? apns : await messaging.getToken();
      if (token == null || token.isEmpty) {
        throw const PushPlatformFailure(
          PushPlatformFailureKind.tokenUnavailable,
        );
      }
      return token;
    } on FirebaseException {
      throw const PushPlatformFailure(
        PushPlatformFailureKind.platformUnavailable,
      );
    } on PlatformException {
      throw const PushPlatformFailure(
        PushPlatformFailureKind.platformUnavailable,
      );
    } on MissingPluginException {
      throw const PushPlatformFailure(
        PushPlatformFailureKind.platformUnavailable,
      );
    }
  }
}
