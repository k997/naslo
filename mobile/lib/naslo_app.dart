/*
 * Naslo mobile app root (naslo-awk).
 *
 * Composition (manual DI, no service locator):
 *   NasRegistry(plain prefs)        - multi-NAS metadata (seam ③)
 *   NasCredentialVault(SecureStore) - secrets, secure storage only (seam ④)
 *   UnlockGate(LocalUnlock)         - biometric local unlock (seam ⑤)
 *   NasSessionFactory               - isolated per-instance sessions (seam ③)
 *   LanDiscovery                    - untrusted candidate scan (seam ⑥)
 * The A1 login/TOTP/logout/sessions closed loop (⑦) lives in ui/ over
 * the generated client + thin transport (seam ②).
 */
import 'package:flutter/material.dart';
import 'package:flutter_localizations/flutter_localizations.dart';

import 'l10n/app_localizations.dart';
import 'src/files/incoming_files.dart';
import 'src/media/player_binding.dart';
import 'src/nas/nas_registry.dart';
import 'src/nas/nas_session.dart';
import 'src/photos/device_conditions.dart';
import 'src/photos/photo_source.dart';
import 'src/push/pending_tap.dart';
import 'ui/theme.dart';
import 'src/push/push_devices.dart';
import 'src/secure/nas_credential_vault.dart';
import 'src/bio/local_unlock.dart';
import 'ui/files/files_deps.dart';
import 'ui/naslo_app_view.dart';
import 'ui/photos/photo_deps.dart';

class NasloAppDependencies {
  NasloAppDependencies({
    required this.registry,
    required this.vault,
    required this.sessions,
    required this.unlockGate,
    this.offlineStoreResolver,
    this.editDraftsCleaner,
    this.instanceDataCleaner,
    IncomingFiles? incoming,
    PushRegistrationStore? pushRegistrations,
    PendingTapStore? pendingTaps,
    this.deviceTokenSource,
    PhotoSource? photoSource,
    BackgroundExecutionProbe? photoBackgroundProbe,
    PowerStateProbe? photoPowerProbe,
    this.photoStoreResolver,
    PhotoBackupSessionRegistry? photoSessions,
    MediaPlayerBinding? mediaPlayer,
  })  : incoming = incoming ?? IncomingFiles(),
        pushRegistry = PushDeviceRegistry(
            store: pushRegistrations ?? MemoryPushRegistrationStore()),
        pendingTaps = PendingTapBook(store: pendingTaps ?? MemoryPendingTapStore()),
        photoSource = photoSource ?? UnboundPhotoSource(),
        photoBackgroundProbe =
            photoBackgroundProbe ?? const UnboundBackgroundExecutionProbe(),
        photoPowerProbe = photoPowerProbe ?? const UnboundPowerStateProbe(),
        photoSessions = photoSessions ?? PhotoBackupSessionRegistry(),
        mediaPlayer = mediaPlayer ?? const UnboundMediaPlayer();

  final NasRegistry registry;
  final NasCredentialVault vault;
  final NasSessionFactory sessions;
  final UnlockGate unlockGate;

  /// Per-instance offline store resolution (naslo-0t4.5.4): documents-dir
  /// backed. Null = storage unavailable (the UI refuses retention with a
  /// local message instead of faking it).
  final OfflineStoreResolver? offlineStoreResolver;

  /// Per-instance edit-draft cleanup on logout / remove-NAS (naslo-sykx):
  /// unsaved text-edit drafts are local work products bound to ONE
  /// account's session; ending it must not leave them readable by the
  /// next account on the same instance. Null (tests) = no-op.
  final Future<void> Function(NasInstance instance)? editDraftsCleaner;

  /// Per-instance DATA cleanup on REMOVE-NAS only (naslo-u20c, not on
  /// logout): the instance's documents/cache directories hold offline
  /// retention bytes, downloads and the photo queue index; after the
  /// registry row is gone they are unreachable forever (re-adding the
  /// same baseUrl mints a NEW instance id) — removing the NAS removes
  /// them. Null (tests) = no-op.
  final Future<void> Function(NasInstance instance)? instanceDataCleaner;

  /// The incoming-file seam (Share-to-NAS / camera producers deliver
  /// here; the Files screen consumes). App-level: a share arrives at the
  /// app, not at a NAS session.
  final IncomingFiles incoming;

  /// T7 (naslo-0t4.5.8): per-instance push registration records (plain
  /// storage; the device token is an identifier, not a credential).
  final PushDeviceRegistry pushRegistry;

  /// T7: the pending notification-tap intent (cold-start click flow).
  final PendingTapBook pendingTaps;

  /// T7: platform token seam; the composition root binds Firebase Messaging.
  /// Null in unbound/test graphs honestly refuses registration.
  final DeviceTokenSource? deviceTokenSource;

  /// T5 (naslo-0t4.5.6): the native library seam + the OS execution
  /// condition probes. The shipped composition binds NO platform channel
  /// (unbound seams - typed refusal, honest screen copy); the PhotoKit/
  /// MediaStore binding and the real probes are the README real-device
  /// legs. Defaults are the unbound seams.
  final PhotoSource photoSource;
  final BackgroundExecutionProbe photoBackgroundProbe;
  final PowerStateProbe photoPowerProbe;

  /// T5: per-instance queue storage resolution (documents-dir backed).
  /// Null = the photo backup entry stays hidden (no storage to persist
  /// the queue in - never a fake in-memory queue).
  final PhotoBackupStoreResolver? photoStoreResolver;

  /// naslo-pf09t: the session-scoped photo-backup runtimes (ONE queue
  /// writer / ONE drain owner per open NAS). The app root keep-pauses the
  /// queue BEFORE a session transport is torn down (naslo-0cx7x) and
  /// disposes the runtime with the session.
  final PhotoBackupSessionRegistry photoSessions;

  /// The media rendering kernel (naslo-49ci): video_player over
  /// ExoPlayer/AVPlayer in production, the typed-unbound seam in graphs
  /// without a platform (tests). App-level: the kernel belongs to the
  /// DEVICE, not to a NAS session.
  final MediaPlayerBinding mediaPlayer;
}

class NasloApp extends StatelessWidget {
  const NasloApp({super.key, required this.dependencies, this.locale});

  final NasloAppDependencies dependencies;

  /// Locale pin (null = system resolution; tests pin zh where they assert
  /// zh strings, so an en_US test device does not flip the language).
  final Locale? locale;

  @override
  Widget build(BuildContext context) => MaterialApp(
        onGenerateTitle: (ctx) => AppLocalizations.of(ctx)!.appTitle,
        locale: locale,
        localizationsDelegates: const [
          AppLocalizations.delegate,
          GlobalMaterialLocalizations.delegate,
          GlobalWidgetsLocalizations.delegate,
          GlobalCupertinoLocalizations.delegate,
        ],
        supportedLocales: const [Locale('zh'), Locale('en')],
        theme: ThemeData(
          colorSchemeSeed: Colors.teal,
          useMaterial3: true,
          extensions: const [NasloStatusColors.light],
        ),
        home: NasloAppView(dependencies: dependencies),
      );
}
