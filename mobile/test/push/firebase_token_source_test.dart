import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/push/firebase_token_source.dart';

class FakeSettings extends Fake implements NotificationSettings {
  FakeSettings(this.authorizationStatus);
  @override
  final AuthorizationStatus authorizationStatus;
}

class FakeMessaging extends Fake implements FirebaseMessaging {
  AuthorizationStatus permission = AuthorizationStatus.authorized;
  String? fcm = 'fcm-device';
  String? apns = 'apns-device';
  final calls = <String>[];

  @override
  Future<NotificationSettings> requestPermission({
    bool alert = true,
    bool announcement = false,
    bool badge = true,
    bool carPlay = false,
    bool criticalAlert = false,
    bool provisional = false,
    bool sound = true,
    bool providesAppNotificationSettings = false,
  }) async {
    calls.add('permission');
    return FakeSettings(permission);
  }

  @override
  Future<String?> getToken({
    String? vapidKey,
    String? serviceWorkerScriptPath,
  }) async {
    calls.add('fcm');
    return fcm;
  }

  @override
  Future<String?> getAPNSToken() async {
    calls.add('apns');
    return apns;
  }
}

void main() {
  late FakeMessaging messaging;
  setUp(() => messaging = FakeMessaging());

  FirebaseDeviceTokenSource source({
    bool apple = false,
    String provider = 'fcm',
  }) => FirebaseDeviceTokenSource(
    messaging: () async => messaging,
    isApple: apple,
    provider: provider,
  );

  Matcher refused(PushPlatformFailureKind kind) =>
      throwsA(isA<PushPlatformFailure>().having((e) => e.kind, 'kind', kind));

  test(
    'lazy source requests permission before reading fresh FCM token',
    () async {
      final tokens = source();
      expect(messaging.calls, isEmpty);
      expect(await tokens.currentToken(), 'fcm-device');
      expect(messaging.calls, ['permission', 'fcm']);
      messaging.fcm = 'rotated-device';
      expect(await tokens.currentToken(), 'rotated-device');
    },
  );

  for (final status in [
    AuthorizationStatus.denied,
    AuthorizationStatus.notDetermined,
  ]) {
    test('$status refuses without reading a token', () async {
      messaging.permission = status;
      await expectLater(
        source().currentToken(),
        refused(PushPlatformFailureKind.permissionDenied),
      );
      expect(messaging.calls, ['permission']);
    });
  }

  test(
    'provisional Apple permission returns APNs token for APNs provider',
    () async {
      messaging.permission = AuthorizationStatus.provisional;
      expect(
        await source(apple: true, provider: 'apns').currentToken(),
        'apns-device',
      );
      expect(messaging.calls, ['permission', 'apns']);
    },
  );

  test('iOS FCM waits for APNs readiness without retrying', () async {
    messaging.apns = null;
    await expectLater(
      source(apple: true).currentToken(),
      refused(PushPlatformFailureKind.apnsNotReady),
    );
    expect(messaging.calls, ['permission', 'apns']);
  });

  test('iOS FCM returns FCM token after APNs readiness', () async {
    expect(await source(apple: true).currentToken(), 'fcm-device');
    expect(messaging.calls, ['permission', 'apns', 'fcm']);
  });

  test(
    'APNs on Android and unknown providers refuse before platform calls',
    () async {
      for (final provider in ['apns', 'other']) {
        await expectLater(
          source(provider: provider).currentToken(),
          refused(PushPlatformFailureKind.unsupportedProvider),
        );
      }
      expect(messaging.calls, isEmpty);
    },
  );

  test('missing token is a typed refusal', () async {
    messaging.fcm = null;
    await expectLater(
      source().currentToken(),
      refused(PushPlatformFailureKind.tokenUnavailable),
    );
  });

  test('Firebase initialization diagnostics are not exposed', () async {
    final tokens = FirebaseDeviceTokenSource(
      messaging: () async => throw FirebaseException(
        plugin: 'core',
        code: 'missing-config',
        message: 'secret token',
      ),
      isApple: false,
    );
    await expectLater(
      tokens.currentToken(),
      refused(PushPlatformFailureKind.platformUnavailable),
    );
  });
}
