/*
 * The install/connect entry for the content faces that ride an official
 * integration (naslo-l52m ②), against the loopback contract-pin nasd over
 * the REAL transport:
 *
 *  - not installed  : the capability list says the module is unavailable
 *                     (its own probe: zero registered upstream instances)
 *                     -> the entry renders what is missing + where
 *                     installation happens, and NO doomed face request is
 *                     issued (the wire log is the evidence);
 *  - no write form  : the entry carries no name/port fields and no submit
 *                     verb - the install verbs are on the Manager plane,
 *                     which the content core pins typed-404 absent, so a
 *                     form here would be a fabricated capability. The same
 *                     entry renders for every session: guidance is not a
 *                     capability, so there is nothing to gate on a role;
 *  - verbatim refusal: a capability read the deployment REFUSES renders
 *                     its own words, and the face is still read (a failed
 *                     hint never becomes "unavailable");
 *  - no envelope    : a transport failure is its own state;
 *  - recovery       : once the integration is registered, "check again"
 *                     re-reads the list and the face renders.
 *
 * Async-hosting notes carry over from test/media/media_ui_test.dart
 * (RealHttpWidgetsBinding, runAsync rounds for real sockets).
 */
import 'dart:io';

import 'package:flutter/material.dart';
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/l10n/app_localizations.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/apps/capabilities_store.dart';
import 'package:naslo_mobile/src/nas/nas_registry.dart';
import 'package:naslo_mobile/ui/media/media_screen.dart';
import 'package:naslo_mobile/ui/photos/photo_library_screen.dart';
import 'package:nasd_api/api.dart' as gen;

import '../helpers/fake_nasd.dart';

class RealHttpWidgetsBinding extends AutomatedTestWidgetsFlutterBinding {
  @override
  bool get overrideHttpClient => false;
}

void main() {
  RealHttpWidgetsBinding();

  late FakeNasd nasd;
  late NasdClient client;
  final instance = NasInstance(
    id: 'nas-test',
    name: '测试NAS',
    baseUrl: Uri.parse('http://127.0.0.1:1'),
  );

  /// Sets one capability row's axes the way a deployment would answer
  /// them (the real photos/media probe answers `available` from the
  /// registered-upstream-instance count).
  void setModule(String id,
      {bool? installed, bool? enabled, bool? available}) {
    nasd.capabilityModules = <Map<String, Object?>>[
      for (final row in nasd.capabilityModules)
        if (row['id'] == id)
          <String, Object?>{
            'id': id,
            'installed': installed ?? row['installed'],
            'enabled': enabled ?? row['enabled'],
            'available': available ?? row['available'],
            'permitted': row['permitted'],
          }
        else
          row,
    ];
  }

  setUp(() {
    nasd = FakeNasd();
    nasd.photoBucketRows.addAll([
      {
        'timeBucket': '2026-01',
        'count': 1,
        'assets': [
          {'id': 'a-1'},
        ],
      },
    ]);
    nasd.mediaHomeView = {
      'libraries': [
        {
          'id': 'lib-movies',
          'name': '电影',
          'type': 'Folder',
          'isFolder': true,
          'played': false,
          'isFavorite': false,
        },
      ],
      'resume': [],
      'latest': [],
    };
    // The library SECTION is its own read (mediaLibraries()), on the
    // MediaLibraryView shape - the home aggregation's `libraries` entries
    // are items, a different face.
    nasd.mediaLibraryRows.add({
      'libraryUid': 'lib-movies',
      'name': '电影',
      'collectionType': 'movies',
      'mountPath': '/data/movies',
      'sharedFolders': [],
      'allowedPrincipals': [],
      'refreshStatus': 'idle',
    });
  });

  Future<void> startClient(WidgetTester tester) async {
    await tester.runAsync(() async {
      await nasd.start();
      client = NasdClient.connect(nasd.url, httpClient: HttpClient());
      await client.login(loginName: 'admin', password: 'correct horse');
    });
  }

  Future<void> stopClient(WidgetTester tester) async {
    await tester.runAsync(() async {
      client.close();
      await nasd.stop();
    });
  }

  void useViewport(WidgetTester tester) {
    tester.view.devicePixelRatio = 1.0;
    tester.view.physicalSize = const Size(800, 1200);
    addTearDown(tester.view.reset);
  }

  Future<void> flush(WidgetTester tester, {int rounds = 16}) async {
    for (var i = 0; i < rounds; i++) {
      await tester.pump(const Duration(milliseconds: 16));
    }
  }

  Future<void> settle(WidgetTester tester) async {
    for (var i = 0; i < 8; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 100)),
      );
      await flush(tester, rounds: 4);
    }
  }

  Future<void> expectEventually(
    WidgetTester tester,
    Finder finder,
    int count,
  ) async {
    for (var i = 0; i < 12; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 100)),
      );
      await flush(tester, rounds: 4);
      if (finder.evaluate().length == count) return;
    }
    fail('expected $count of $finder, saw ${finder.evaluate().length}');
  }

  Future<void> pumpPhotos(WidgetTester tester) async {
    await tester.pumpWidget(MaterialApp(
      home: PhotoLibraryScreen(client: client, instance: instance),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await settle(tester);
  }

  Future<void> pumpMedia(WidgetTester tester) async {
    await tester.pumpWidget(MaterialApp(
      home: MediaScreen(client: client),
      locale: const Locale('zh'),
      localizationsDelegates: AppLocalizations.localizationsDelegates,
      supportedLocales: AppLocalizations.supportedLocales,
    ));
    await settle(tester);
  }

  List<String> wirePaths() =>
      [for (final r in nasd.log) '${r.method} ${r.path}'];

  /// Bounded wait until [path] appears on the wire (a retry's whole async
  /// chain must land before the test closes the client).
  Future<void> expectWire(WidgetTester tester, String path) async {
    for (var i = 0; i < 12; i++) {
      await tester.runAsync(
        () => Future<void>.delayed(const Duration(milliseconds: 100)),
      );
      await flush(tester, rounds: 4);
      if (wirePaths().contains(path)) return;
    }
    fail('expected $path on the wire, saw ${wirePaths()}');
  }

  group('capability facts decision (no I/O: the list is the input)', () {
    // A client that never talks: the decisions below are pure reads of an
    // already-loaded list.
    final idle = NasdClient.connect(Uri.parse('http://127.0.0.1:1'));

    gen.CapabilityModule row(String id,
        {bool installed = true,
        bool enabled = true,
        bool available = true}) {
      return gen.CapabilityModule(
        id: id,
        installed: installed,
        enabled: enabled,
        available: available,
        permitted: true,
      );
    }

    CapabilitiesStore storeWith(List<gen.CapabilityModule> modules) {
      final store = CapabilitiesStore(client: idle);
      store.modules = modules;
      store.phase = CapabilitiesPhase.ready;
      return store;
    }

    test('a fully wired module is usable', () {
      final store = storeWith([row('photos')]);
      expect(store.usable('photos'), isTrue);
      expect(store.blockingAxes('photos'), isEmpty);
    });

    test('the not-installed probe is the available axis', () {
      // Exactly what the real assembly answers when zero upstream
      // instances are registered: the module is assembled and enabled,
      // the integration simply is not there.
      final store = storeWith([row('media', available: false)]);
      expect(store.usable('media'), isFalse);
      expect(store.blockingAxes('media'), ['available']);
    });

    test('every false axis is reported in wire vocabulary', () {
      final store = storeWith(
          [row('photos', installed: false, enabled: false, available: false)]);
      expect(store.blockingAxes('photos'), ['installed', 'enabled', 'available']);
    });

    test('an unlisted module is absent, not "installed=false"', () {
      // capabilities.go: a module the assembly never mentioned does not
      // appear at all. The client must not invent a false axis for it.
      final store = storeWith([row('photos')]);
      expect(store.module('media'), isNull);
      expect(store.usable('media'), isFalse);
      expect(store.blockingAxes('media'), isEmpty);
    });

    test('the manager module is read the same way', () {
      final store = storeWith([
        row('photos', available: false),
        row('manager', installed: false, available: false),
      ]);
      expect(store.module('manager')!.installed, isFalse);
      expect(store.usable('manager'), isFalse);
    });

    test('the decision reads the generated model decoded off the wire', () {
      // Pins the store against the GENERATED shape (no second handwritten
      // model): the wire row decodes and the decision follows it.
      final decoded = gen.CapabilityModule.fromJson(<String, dynamic>{
        'id': 'photos',
        'installed': true,
        'enabled': true,
        'available': false,
        'permitted': true,
      })!;
      final store = storeWith([decoded]);
      expect(store.usable('photos'), isFalse);
      expect(store.blockingAxes('photos'), ['available']);
    });
  });

  group('Photos entry when Immich is not installed', () {
    testWidgets('renders what is missing + where, and issues NO face request',
        (tester) async {
      useViewport(tester);
      setModule('photos', available: false);
      await startClient(tester);
      await pumpPhotos(tester);

      // The entry itself.
      await expectEventually(tester, find.text('集成不可用'), 1);
      expect(find.textContaining('本 NAS 未登记 Immich 集成'), findsOneWidget);
      // The deployment's own axis words, verbatim.
      expect(find.textContaining('available'), findsOneWidget);
      // Where installation happens - the NAS web admin.
      expect(find.textContaining('NAS 网页管理端'), findsOneWidget);
      // No tabs to switch between: the entry replaced two dead faces.
      expect(find.text('时间线'), findsNothing);
      expect(find.text('相册'), findsNothing);

      // NO install form: no name/port fields, no submit verb. Guidance is
      // not a capability, so there is nothing to gate on a role either -
      // every session sees this same entry.
      expect(find.byType(TextField), findsNothing);
      expect(find.byType(TextFormField), findsNothing);
      expect(find.byType(ElevatedButton), findsNothing);
      expect(find.byType(OutlinedButton), findsOneWidget);
      expect(find.text('重新检查'), findsOneWidget);

      // The wire log is the evidence: the capability list was read and the
      // photo faces were NOT (a request the deployment cannot answer is
      // not issued).
      expect(wirePaths(), contains('GET /api/v1/capabilities'));
      expect(wirePaths().where((p) => p.startsWith('GET /api/photos')),
          isEmpty);

      await stopClient(tester);
    });

    testWidgets('a deployment with no management plane says so instead of '
        'pointing at a page that cannot exist', (tester) async {
      useViewport(tester);
      setModule('photos', available: false);
      setModule('manager', installed: false, available: false);
      await startClient(tester);
      await pumpPhotos(tester);

      await expectEventually(tester, find.text('集成不可用'), 1);
      expect(find.textContaining('未接线管理面'), findsOneWidget);
      expect(find.textContaining('NAS 网页管理端'), findsNothing);

      await stopClient(tester);
    });

    testWidgets('"check again" re-reads the list and the face renders once '
        'the integration is registered', (tester) async {
      useViewport(tester);
      setModule('photos', available: false);
      await startClient(tester);
      await pumpPhotos(tester);
      await expectEventually(tester, find.text('集成不可用'), 1);

      // The install happened elsewhere (the NAS web admin); the entry's
      // own action re-reads the facts.
      setModule('photos', available: true);
      await tester.tap(find.text('重新检查'));
      await expectEventually(tester, find.text('时间线'), 1);
      await expectEventually(tester, find.text('2026-01 (1)'), 1);
      expect(find.text('集成不可用'), findsNothing);
      // The retry re-reads BOTH faces; wait for the whole chain to land on
      // the wire before closing the client, or the teardown races an
      // in-flight request.
      await expectWire(tester, 'GET /api/photos/albums');
      await expectWire(tester, 'GET /api/photos/assets/a-1/thumbnail');

      await stopClient(tester);
    });

    testWidgets('a REFUSED capability read renders the deployment\'s words '
        'and the face is still read', (tester) async {
      useViewport(tester);
      nasd.nextCapabilitiesRefusal = {
        'status': 403,
        'code': 'PERMISSION_DENIED',
        'message': 'capabilities: the module list is not readable',
      };
      await startClient(tester);
      await pumpPhotos(tester);

      // The refusal renders verbatim - a failed hint never becomes
      // "unavailable" (no fabricated install state).
      await expectEventually(tester, find.textContaining('PERMISSION_DENIED'), 1);
      expect(find.textContaining('capabilities: the module list is not readable'),
          findsOneWidget);
      expect(find.text('集成不可用'), findsNothing);
      // The face was read anyway: its own typed state is the answer.
      expect(wirePaths(), contains('GET /api/photos/timeline/buckets'));

      await stopClient(tester);
    });

    testWidgets('no envelope at all is its own state', (tester) async {
      useViewport(tester);
      await startClient(tester);
      await tester.runAsync(() async {
        await nasd.stop();
      });
      await pumpPhotos(tester);

      await expectEventually(tester, find.text('无法连接服务器'), 1);
      expect(find.text('集成不可用'), findsNothing);

      await stopClient(tester);
    });
  });

  group('Videos entry when Jellyfin is not installed', () {
    testWidgets('renders the guidance and issues NO face request',
        (tester) async {
      useViewport(tester);
      setModule('media', available: false);
      await startClient(tester);
      await pumpMedia(tester);

      await expectEventually(tester, find.text('集成不可用'), 1);
      expect(find.textContaining('本 NAS 未登记 Jellyfin 集成'), findsOneWidget);
      expect(find.byType(TextField), findsNothing);
      expect(find.text('重新检查'), findsOneWidget);

      expect(wirePaths(), contains('GET /api/v1/capabilities'));
      expect(wirePaths().where((p) => p.startsWith('GET /api/media')), isEmpty);

      await stopClient(tester);
    });

    testWidgets('"check again" re-reads and the media home renders',
        (tester) async {
      useViewport(tester);
      setModule('media', available: false);
      await startClient(tester);
      await pumpMedia(tester);
      await expectEventually(tester, find.text('集成不可用'), 1);

      setModule('media', available: true);
      await tester.tap(find.text('重新检查'));
      await expectEventually(tester, find.text('媒体库'), 1);
      expect(find.text('集成不可用'), findsNothing);
      await expectWire(tester, 'GET /api/media/libraries');

      await stopClient(tester);
    });
  });
}
