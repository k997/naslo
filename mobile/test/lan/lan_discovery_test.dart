/*
 * LAN discovery pins (naslo-awk seam ⑥): candidates only, never trust;
 * probe is an unauthenticated /healthz GET on a transport that is NOT
 * the session transport; private /24s only, self excluded.
 */
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/lan/lan_discovery.dart';

class FakeProbe {
  final Set<Uri> alive = {};
  final List<Uri> probed = [];

  HealthzProbe get fn => (baseUrl, timeout) async {
        probed.add(baseUrl);
        return alive.contains(baseUrl);
      };
}

void main() {
  group('discover', () {
    test('returns responders as candidates in input order, deduped',
        () async {
      final probe = FakeProbe()
        ..alive.addAll([
          Uri.parse('http://192.168.1.10:8090/'),
          Uri.parse('http://192.168.1.23:8090/'),
        ]);
      final discovery = LanDiscovery(probe: probe.fn, concurrency: 4);
      final result = await discovery.discover([
        Uri.parse('http://192.168.1.10:8090'),
        Uri.parse('http://192.168.1.23:8090'),
        Uri.parse('http://192.168.1.10:8090'), // dedupe
        Uri.parse('http://192.168.1.99:8090'), // dead
      ]);
      expect(result.map((c) => c.baseUrl.toString()).toList(), [
        'http://192.168.1.10:8090/',
        'http://192.168.1.23:8090/',
      ]);
      expect(result.every((c) => c.source == 'lan-scan'), isTrue);
    });

    test('probe targets are the /healthz paths, one per candidate', () async {
      final probe = FakeProbe()..alive.add(Uri.parse('http://10.1.2.3:8090/'));
      final discovery = LanDiscovery(probe: probe.fn);
      final result =
          await discovery.discover([Uri.parse('http://10.1.2.3:8090')]);
      expect(probe.probed.single.path, '/',
          reason: 'discover hands base URLs to the probe; the probe '
              'builds /healthz itself');
      expect(result, hasLength(1));
    });

    test('unroutable probes resolve false within the timeout (no hang)',
        () async {
      final discovery = LanDiscovery(); // real probe
      final result = await discovery.discover(
        [Uri.parse('http://10.255.255.1:8090')],
        timeout: const Duration(milliseconds: 300),
      );
      expect(result, isEmpty);
    }, timeout: const Timeout(Duration(seconds: 10)));
  });

  group('subnetCandidates (pure core)', () {
    test('enumerates private /24s minus self; public and v6 excluded',
        () {
      final result = LanDiscovery.subnetCandidatesFromAddresses(
        [
          InternetAddress('192.168.1.7'),
          InternetAddress('10.0.0.7'),
          InternetAddress('172.16.5.7'),
          InternetAddress('8.8.8.8'), // public - excluded
          InternetAddress('fe80::1'), // v6 - excluded
        ],
        ports: const [8090],
      );
      expect(result.any((u) => u.host == '8.8.8.8'), isFalse);
      expect(result.any((u) => u.host.contains(':')), isFalse);
      expect(result.where((u) => u.host == '192.168.1.7'), isEmpty,
          reason: 'never scan ourselves');
      expect(result.where((u) => u.host == '192.168.1.1'), hasLength(1));
      expect(result.where((u) => u.host.startsWith('10.0.0.')), hasLength(253));
      expect(result.where((u) => u.host.startsWith('172.16.')), hasLength(253));
    });
  });

  group('healthzProbe (real loopback)', () {
    test('200 -> true, wrong method/absent -> false', () async {
      final server = await HttpServer.bind(InternetAddress.loopbackIPv4, 0);
      addTearDown(server.close);
      server.listen((req) async {
        if (req.uri.path == '/healthz' && req.method == 'GET') {
          req.response.statusCode = 200;
          await req.response.close();
        } else {
          req.response.statusCode = 404;
          await req.response.close();
        }
      });
      final base = Uri.parse('http://127.0.0.1:${server.port}');
      expect(await healthzProbe(base, const Duration(seconds: 2)), isTrue);
      final wrongPort = Uri.parse('http://127.0.0.1:1');
      expect(
          await healthzProbe(wrongPort, const Duration(milliseconds: 300)),
          isFalse);
    });
  });
}
