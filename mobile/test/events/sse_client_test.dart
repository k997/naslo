/*
 * SSE client contract pins (naslo-0t4.5.7) against a REAL loopback SSE
 * server (FakeNasd's events leg, shaped after internal/events/sse.go):
 *
 *  - frame grammar: id/event/data lines, multi-line data reassembly,
 *    ": ping" comments dispatch nothing, unknown event names ignored;
 *  - hello opens the stream and pins the resume cursor;
 *  - files.changed payloads are handed through verbatim after one decode;
 *    malformed frames are ignored, never invented into semantics;
 *  - resync fires the refresh trigger (never a fact mutation) and the
 *    reconnect resumes after the resync id via the Last-Event-ID header;
 *  - a cut stream reconnects with bounded backoff, cursor attached;
 *  - a stale cursor (typed 410 OBSERVATION_STALE) drops the cursor and
    reconnects fresh;
 *  - a 401 refusal raises the SAME authz-epoch seam as every guard()ed
 *    call and STOPS the loop (no retry on a dead session);
 *  - stop() is idempotent and leaves no reconnect loop behind.
 *
 * These are plain (non-fake-async) tests over real loopback sockets: the
 * settle helper yields real milliseconds so frames can actually travel;
 * the injected reconnect delay is real-but-tiny so a down-server loop
 * spins bounded.
 */

import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/api/nasd_client.dart';
import 'package:naslo_mobile/src/events/sse_client.dart';

import '../helpers/fake_nasd.dart';

/// Real-time yield for loopback socket delivery (bounded, no fake async).
Future<void> settle([int rounds = 4]) async {
  for (var i = 0; i < rounds; i++) {
    await Future<void>.delayed(const Duration(milliseconds: 25));
  }
}

/// Reconnect backoff in tests: real but tiny (bounded spin).
Future<void> tinyDelay(Duration d) =>
    Future<void>.delayed(const Duration(milliseconds: 2));

void main() {
  late FakeNasd nasd;
  late NasdClient client;

  setUp(() async {
    nasd = FakeNasd();
    await nasd.start();
    client = NasdClient.connect(nasd.url);
    await client.login(loginName: 'admin', password: 'correct horse');
  });

  tearDown(() async {
    await nasd.sseCloseAll();
    await Future<void>.delayed(const Duration(milliseconds: 20));
    client.close();
    await nasd.stop();
  });

  test('hello + files.changed are consumed verbatim; comment frames and '
      'unknown events dispatch nothing', () async {
    final changed = <FileChangedEvent>[];
    final resyncs = <int>[];
    final sse = SseClient(
      client: client,
      onChanged: changed.add,
      onResync: () => resyncs.add(resyncs.length),
    )..start();
    await settle();

    nasd.ssePush('101', 'files.changed', '{"rootId":"data","path":"docs"}');
    nasd.sseComment();
    nasd.ssePush('102', 'something.else', '{"ignored":true}');
    nasd.ssePush('103', 'files.changed', 'broken multi-line');
    await settle();

    expect(changed, hasLength(1));
    expect(changed.single.rootId, 'data');
    expect(changed.single.path, 'docs');
    expect(resyncs, isEmpty);
    sse.stop();
  });

  test('malformed files.changed payloads are ignored, not invented', () async {
    final changed = <FileChangedEvent>[];
    final sse = SseClient(client: client, onChanged: changed.add)..start();
    await settle();

    nasd.ssePush('101', 'files.changed', 'not-json');
    nasd.ssePush('102', 'files.changed', '{"rootId":42}');
    nasd.ssePush('103', 'files.changed', '[]');
    await settle();

    expect(changed, isEmpty);
    sse.stop();
  });

  test('resync fires the refresh trigger and the reconnect resumes with '
      'Last-Event-ID', () async {
    var resyncs = 0;
    final sse = SseClient(
      client: client,
      onResync: () => resyncs++,
      delay: tinyDelay,
    )..start();
    await settle();

    nasd.ssePush('101', 'files.changed', '{"rootId":"data","path":""}');
    // Terminal frame: the hub closes the stream right after it.
    nasd.ssePush('102', 'resync', '{"reason":"buffer_overflow","last":102}');
    await nasd.sseCloseAll();
    await settle(6);

    expect(resyncs, 1);
    // The reconnect attach carried the resync id forward.
    final resume = nasd.lastWhere((r) =>
        r.method == 'GET' &&
        r.path == '/api/v1/events' &&
        (r.header('Last-Event-ID')?.isNotEmpty ?? false));
    expect(resume, isNotNull);
    expect(resume!.header('Last-Event-ID'), '102');
    sse.stop();
  });

  test('a stale cursor (410 OBSERVATION_STALE) is dropped; the reconnect '
      'is fresh', () async {
    final sse = SseClient(client: client, delay: tinyDelay)..start();
    await settle();

    // Capture a cursor, then let the next (re)connect answer stale.
    nasd.ssePush('101', 'files.changed', '{"rootId":"data","path":""}');
    await nasd.sseCloseAll();
    nasd.eventsStale = true;
    await settle(8);

    final reconnects = nasd.log
        .where((r) => r.method == 'GET' && r.path == '/api/v1/events')
        .toList();
    expect(reconnects.length, greaterThanOrEqualTo(2));
    // The stale refusal carries no cursor; the retry after it is FRESH.
    final last = reconnects.last;
    expect(last.header('Last-Event-ID'), isNull);
    sse.stop();
  });

  test('401 refusal stops the loop, raises the authz-epoch seam, never '
      'retries', () async {
    final unauthorized = <int>[];
    client.events.subscribe(unauthorized.add);
    final sse = SseClient(client: client, delay: tinyDelay)..start();
    await settle();

    nasd.nextEventsRefusal = {
      'status': 401,
      'body': {
        'error': {'code': 'UNAUTHORIZED', 'message': 'events: session required'}
      }
    };
    await nasd.sseCloseAll();
    await settle(8);

    expect(unauthorized, [401]);
    expect(sse.phase, SsePhase.disconnected);
    final connects = nasd.log
        .where((r) => r.method == 'GET' && r.path == '/api/v1/events')
        .length;
    // One initial connect + the reconnect that hit the refusal; NO third.
    expect(connects, 2);
    sse.stop();
  });

  test('a closed local transport stops the loop: terminal local teardown, '
      'not a network outage', () async {
    final sse = SseClient(client: client, delay: tinyDelay)..start();
    await settle();
    expect(sse.phase, SsePhase.connected);

    // The session owner closes the transport under the live stream.
    client.close();
    await settle(6);

    expect(sse.phase, SsePhase.disconnected);
    final connects = nasd.log
        .where((r) => r.method == 'GET' && r.path == '/api/v1/events')
        .length;
    await settle(6);
    // No retry spins on the provably dead leg.
    expect(
      nasd.log
          .where((r) => r.method == 'GET' && r.path == '/api/v1/events')
          .length,
      connects,
    );
    sse.stop();
  });

  test('stop() is idempotent and leaves no reconnect loop behind', () async {
    final sse = SseClient(client: client, delay: tinyDelay)..start();
    await settle();
    sse.stop();
    sse.stop();
    await settle();
    final connects = nasd.log
        .where((r) => r.method == 'GET' && r.path == '/api/v1/events')
        .length;
    await settle();
    expect(
      nasd.log
          .where((r) => r.method == 'GET' && r.path == '/api/v1/events')
          .length,
      connects,
    );
  });
}
