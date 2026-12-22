/*
 * LAN candidate discovery seam (naslo-awk seam ⑥; architecture.md §11.2
 * 「LAN discovery 只提供候选地址,不建立信任;手动添加始终可用」).
 *
 * Hard edges, pinned by tests:
 *   - discovery produces CANDIDATES ONLY. A healthz responder is not a
 *     trusted NAS: no session is opened, no credential is spent, and
 *     the candidate must pass the manual add flow (user confirms name +
 *     URL) before anything authenticates against it;
 *   - the probe is an unauthenticated GET /healthz with a plain
 *     HttpClient - deliberately NOT the session transport (no cookie
 *     jar, nothing to leak to a stranger's host);
 *   - no NAT traversal / public-network hole punching (C17: the client
 *     connects only to addresses the user configured).
 */
import 'dart:async';
import 'dart:io';

class LanCandidate {
  const LanCandidate({required this.baseUrl, required this.source});

  /// The candidate base URL (e.g. http://192.168.1.23:8090).
  final Uri baseUrl;

  /// Where this candidate came from (e.g. 'lan-scan') - display only,
  /// never a trust statement.
  final String source;

  @override
  bool operator ==(Object other) =>
      other is LanCandidate && other.baseUrl == baseUrl;

  @override
  int get hashCode => baseUrl.hashCode;
}

/// Probes ONE candidate base URL by GET /healthz. Returns true only on
/// HTTP 200 (nasd healthz contract: 200 = alive, 405 = wrong method).
typedef HealthzProbe = Future<bool> Function(Uri baseUrl, Duration timeout);

Future<bool> healthzProbe(Uri baseUrl, Duration timeout) async {
  final client = HttpClient();
  try {
    client.connectionTimeout = timeout;
    final req =
        await client.getUrl(baseUrl.replace(path: '/healthz')).timeout(timeout);
    final res = await req.close().timeout(timeout);
    await res.drain<void>();
    return res.statusCode == 200;
  } on Object {
    return false;
  } finally {
    client.close(force: true);
  }
}

class LanDiscovery {
  LanDiscovery({HealthzProbe? probe, this.concurrency = 16})
      : _probe = probe ?? healthzProbe;

  final HealthzProbe _probe;
  final int concurrency;

  /// Probes [candidates] (bounded concurrency) and returns the
  /// responders as candidates, input order preserved (deterministic for
  /// tests and for UI lists).
  Future<List<LanCandidate>> discover(
    Iterable<Uri> candidates, {
    Duration timeout = const Duration(milliseconds: 800),
    String source = 'lan-scan',
  }) async {
    final list = candidates
        .map((u) => u.replace(path: '/'))
        .toSet()
        .toList(); // dedupe, keep order
    final alive = List<bool>.filled(list.length, false);
    var next = 0;
    Future<void> worker() async {
      while (true) {
        final i = next++;
        if (i >= list.length) return;
        alive[i] = await _probe(list[i], timeout);
      }
    }

    await Future.wait(
      List.generate(
        concurrency.clamp(1, list.isEmpty ? 1 : list.length),
        (_) => worker(),
      ),
    );
    return [
      for (var i = 0; i < list.length; i++)
        if (alive[i]) LanCandidate(baseUrl: list[i], source: source),
    ];
  }

  /// Enumerates scan candidates from the device's private IPv4 /24s ×
  /// [ports]. Loopback and non-private ranges are excluded: discovery
  /// is a LOCAL network feature, never a scanner of arbitrary ranges.
  static List<Uri> subnetCandidates({
    Iterable<NetworkInterface>? interfaces,
    List<int> ports = const [8090],
  }) =>
      subnetCandidatesFromAddresses(
        [
          for (final iface in interfaces ?? const Iterable<NetworkInterface>.empty())
            ...iface.addresses,
        ],
        ports: ports,
      );

  /// The pure core of [subnetCandidates] (testable without fabricating
  /// NetworkInterface objects).
  static List<Uri> subnetCandidatesFromAddresses(
    Iterable<InternetAddress> addresses, {
    List<int> ports = const [8090],
  }) {
    final result = <Uri>{};
    for (final addr in addresses) {
      if (addr.type != InternetAddressType.IPv4) continue;
      final parts = addr.address.split('.');
      if (parts.length != 4) continue;
      final a = int.parse(parts[0]);
      final b = int.parse(parts[1]);
      final c = int.parse(parts[2]);
      final d = int.parse(parts[3]);
      final isPrivate =
          (a == 10) || (a == 192 && b == 168) || (a == 172 && b >= 16 && b <= 31);
      if (!isPrivate) continue;
      for (var h = 1; h <= 254; h++) {
        if (h == d) continue; // never scan ourselves
        for (final port in ports) {
          result.add(Uri.parse('http://$a.$b.$c.$h:$port'));
        }
      }
    }
    return result.toList(growable: false);
  }
}
