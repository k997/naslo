/*
 * Composition root (naslo-awk): the ONLY place platform plugins are
 * instantiated. Everything below this line receives seams through
 * constructors (manual DI), which is what keeps the whole app host-
 * testable: tests build the same graph with fakes.
 *
 *   registry  - multi-NAS metadata (NON-secret) in plain prefs (③)
 *   vault     - session credentials ONLY in system secure storage (④)
 *   sessions  - one isolated transport+jar per instance (③②)
 *   unlockGate- biometric local unlock of stored credentials (⑤)
 *   offline   - per-instance documents-dir store (T4 retention/downloads)
 */
import 'package:flutter/material.dart';
import 'package:flutter/services.dart';
import 'src/platform/native_files.dart';
import 'package:flutter/foundation.dart';
import 'package:firebase_core/firebase_core.dart';
import 'package:firebase_messaging/firebase_messaging.dart';
import 'package:local_auth/local_auth.dart';
import 'package:shared_preferences/shared_preferences.dart';
import 'dart:async';
import 'dart:io' show Directory;
import 'package:flutter_local_notifications/flutter_local_notifications.dart';

import 'naslo_app.dart';
import 'src/bio/local_unlock.dart';
import 'src/bio/local_unlock_local_auth.dart';
import 'src/files/offline_store.dart';
import 'src/files/edit_draft_store.dart';
import 'src/media/video_player_binding.dart';
import 'src/nas/nas_registry.dart';
import 'src/nas/nas_session.dart';
import 'src/photos/native_condition_probes.dart';
import 'src/photos/native_photo_source.dart';
import 'src/photos/photo_backup_store.dart' show photoBackupStoreInDir;
import 'src/platform/app_directories.dart';
import 'src/platform/prefs_push_stores.dart';
import 'src/platform/prefs_registry_store.dart';
import 'src/push/firebase_token_source.dart';
import 'src/push/push_content_policy.dart';
import 'src/push/push_tap_ingress.dart';
import 'src/secure/nas_credential_vault.dart';
import 'src/secure/secure_store.dart';
import 'src/secure/secure_store_flutter.dart';
import 'ui/files/files_deps.dart' show FilesStorage;
import 'ui/photos/photo_deps.dart' show PhotoBackupStorage;

Future<void> main() async {
  WidgetsFlutterBinding.ensureInitialized();
  final dependencies = await buildDependencies();
  final files = NativeFiles(
    dependencies.incoming,
    channel: const MethodChannel('dev.naslo/files'),
  );
  dependencies.incoming.actions = files;
  runApp(NasloApp(dependencies: dependencies));
  unawaited(files.start());
  unawaited(_startPush(dependencies));
}

Future<FirebaseMessaging> _firebaseMessaging() async {
  if (Firebase.apps.isEmpty) {
    const apiKey = String.fromEnvironment('NASLO_FIREBASE_API_KEY');
    const appId = String.fromEnvironment('NASLO_FIREBASE_APP_ID');
    const senderId = String.fromEnvironment('NASLO_FIREBASE_SENDER_ID');
    const projectId = String.fromEnvironment('NASLO_FIREBASE_PROJECT_ID');
    if ([apiKey, appId, senderId, projectId].any((v) => v.isEmpty)) {
      throw const PushPlatformFailure(PushPlatformFailureKind.configuration);
    }
    await Firebase.initializeApp(
      options: const FirebaseOptions(
        apiKey: apiKey,
        appId: appId,
        messagingSenderId: senderId,
        projectId: projectId,
      ),
    );
  }
  return FirebaseMessaging.instance;
}

const _notificationSettings = InitializationSettings(
  android: AndroidInitializationSettings('@mipmap/ic_launcher'),
  iOS: DarwinInitializationSettings(
    requestAlertPermission: false,
    requestBadgePermission: false,
    requestSoundPermission: false,
  ),
);

Future<void> _showPush(
  FlutterLocalNotificationsPlugin local,
  RemoteMessage message,
) async {
  final uid = pushNotificationUid(message.data['uid']);
  // Never reflect remote text on an unauthenticated surface. Even malformed
  // payload fields cannot leak: only the UID and constant generic copy leave.
  final safe = PushContentPolicy.encodePayload(
    uid: uid,
    kind: 'notification',
    severity: 'info',
    title: 'Naslo',
    body: 'You have a new notification.',
  );
  await local.show(
    id: uid.hashCode & 0x7fffffff,
    title: safe['title']! as String,
    body: safe['body']! as String,
    notificationDetails: const NotificationDetails(
      android: AndroidNotificationDetails(
        'naslo_push',
        'Naslo notifications',
        importance: Importance.defaultImportance,
      ),
      iOS: DarwinNotificationDetails(),
    ),
    payload: uid,
  );
}

@pragma('vm:entry-point')
Future<void> _backgroundPush(RemoteMessage message) async {
  WidgetsFlutterBinding.ensureInitialized();
  try {
    await _firebaseMessaging();
    final local = FlutterLocalNotificationsPlugin();
    await local.initialize(settings: _notificationSettings);
    await _showPush(local, message);
  } on Object {
    debugPrint('push delivery: platform failed; delivery unverified');
  }
}

Future<void> _startPush(NasloAppDependencies deps) async {
  Future<void> tap(Object? rawUid) async {
    try {
      final uid = pushNotificationUid(rawUid);
      final messaging = await _firebaseMessaging();
      const provider = String.fromEnvironment(
        'NASLO_PUSH_PROVIDER',
        defaultValue: 'fcm',
      );
      final token = provider == 'apns'
          ? await messaging.getAPNSToken()
          : await messaging.getToken();
      await acceptPushTap(
        uid: uid,
        token: token,
        registry: deps.registry,
        registrations: deps.pushRegistry,
        pending: deps.pendingTaps,
      );
    } on PushTapRefusal catch (error) {
      debugPrint(error.toString());
    } on Object {
      debugPrint('push tap: platform failed; pending intent retained');
    }
  }

  try {
    final local = FlutterLocalNotificationsPlugin();
    await local.initialize(
      settings: _notificationSettings,
      onDidReceiveNotificationResponse: (response) =>
          unawaited(tap(response.payload)),
    );
    final launch = await local.getNotificationAppLaunchDetails();
    if (launch?.didNotificationLaunchApp == true) {
      await tap(launch?.notificationResponse?.payload);
    }
    final messaging = await _firebaseMessaging();
    FirebaseMessaging.onBackgroundMessage(_backgroundPush);
    FirebaseMessaging.onMessage.listen((message) {
      unawaited(
        _showPush(local, message).catchError((Object _) {
          debugPrint('push delivery: platform failed; delivery unverified');
        }),
      );
    });
    FirebaseMessaging.onMessageOpenedApp.listen(
      (message) => unawaited(tap(message.data['uid'])),
    );
    final initial = await messaging.getInitialMessage();
    if (initial != null) await tap(initial.data['uid']);
  } on Object {
    debugPrint('push binding: unavailable; app remains usable');
  }
}

@visibleForTesting
Future<NasloAppDependencies> buildDependencies({
  SecureStore? secureStore,
  LocalUnlock? unlock,
  SharedPreferences? prefs,
}) async {
  final secure = secureStore ?? FlutterSecureStore();
  final preferences = prefs ?? await SharedPreferences.getInstance();
  return NasloAppDependencies(
    registry: NasRegistry(store: PrefsNasRegistryStore(preferences)),
    vault: NasCredentialVault(secure),
    sessions: NasSessionFactory(cacheDirResolver: resolveInstanceCacheDir),
    unlockGate: UnlockGate(
      unlock:
          unlock ?? LocalAuthUnlock(localAuthentication: LocalAuthentication()),
      secure: secure,
    ),
    offlineStoreResolver: (instance) async {
      final dir = await resolveInstanceDocumentsDir(instance);
      if (dir == null) return null;
      final cache = await resolveInstanceCacheDir(instance);
      return FilesStorage(
        offline: offlineStoreInDir(dir),
        documentsDir: dir,
        drafts: editDraftStoreInDir(dir),
        cacheDir: cache,
      );
    },
    // naslo-sykx: unsaved edit drafts die with the session (logout /
    // remove-NAS) - the next account on this instance never sees them.
    editDraftsCleaner: (instance) async {
      final dir = await resolveInstanceDocumentsDir(instance);
      if (dir == null) return;
      await editDraftStoreInDir(dir).clearAll();
    },
    // naslo-u20c: remove-NAS deletes the instance's whole documents and
    // cache trees — after the registry row is gone they are unreachable
    // forever (a re-added NAS mints a new id and new directories).
    // REMOVE-NAS only, never logout (offline retention is user-chosen
    // data that must survive account switches on the same instance).
    instanceDataCleaner: (instance) async {
      final docs = await resolveInstanceDocumentsDirNoCreate(instance);
      if (docs != null) {
        final dir = Directory(docs);
        if (dir.existsSync()) await dir.delete(recursive: true);
      }
      final cache = await resolveInstanceCacheDirNoCreate(instance);
      if (cache != null) {
        final dir = Directory(cache);
        if (dir.existsSync()) await dir.delete(recursive: true);
      }
    },
    // T5 (naslo-0t4.5.6): the per-instance photo queue persists in the
    // instance's documents directory (the offline-store isolation
    // precedent); materialized asset copies land in the instance's CACHE
    // directory (OS-purgeable scratch - never a retention fact).
    // naslo-vkff: the library seam is bound to the platform channel
    // `dev.naslo/photos` (PhotoKit / MediaStore); naslo-sbzz: the
    // execution-condition probes are bound to `dev.naslo/conditions`
    // (real power-save observation; background mode honestly reports
    // foregroundOnly - no background machinery ships in this build).
    photoSource: NativePhotoSource(),
    photoBackgroundProbe: NativeBackgroundExecutionProbe(),
    photoPowerProbe: NativePowerStateProbe(),
    photoStoreResolver: (instance) async {
      final dir = await resolveInstanceDocumentsDir(instance);
      if (dir == null) return null;
      final cache = await resolveInstanceCacheDir(instance);
      return PhotoBackupStorage(
        store: photoBackupStoreInDir(dir),
        scratchDir: '${cache ?? dir}/photo-scratch',
      );
    },
    // Native Firebase configuration is supplied by the distributor. Initialize
    // only when registering; missing configuration must not break app startup.
    deviceTokenSource: FirebaseDeviceTokenSource(
      messaging: _firebaseMessaging,
      isApple: defaultTargetPlatform == TargetPlatform.iOS,
      provider: const String.fromEnvironment(
        'NASLO_PUSH_PROVIDER',
        defaultValue: 'fcm',
      ),
    ),
    pushRegistrations: PrefsPushRegistrationStore(preferences),
    pendingTaps: PrefsPendingTapStore(preferences),
    // naslo-49ci: the production rendering kernel (video_player over
    // ExoPlayer/AVPlayer) - app-level, one instance for every NAS.
    mediaPlayer: const VideoPlayerBinding(),
  );
}
