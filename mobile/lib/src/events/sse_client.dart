/*
 * Foreground SSE consumer for GET /api/v1/events (naslo-0t4.5.7; the Dart
 * twin of web/src/api/sse.ts, minus the browser EventSource):
 *
 * Wire contract pinned against the LANDED backend (internal/events/sse.go +
 * internal/api/events.go - the events package owns the final semantics):
 *  - GET /api/v1/events, text/event-stream, session cookie auth (no CSRF:
 *    GET is a safe method).
 *  - `hello` position frame opens every stream (id+data carry the exact
 *    starting seq). We capture it as the resume cursor.
 *  - `files.changed` events: data JSON {"rootId":...,"path":...} - handed
 *    through VERBATIM after one decode; malformed frames are ignored, never
 *    invented into semantics (web sse.ts discipline).
 *  - `resync` (lowercase, terminal): the hub's "your stream was cut,
 *    re-read state" frame; the server closes the stream after it. We fire
 *    onResync (a refresh trigger, NEVER a fact source) and let the normal
 *    end-of-stream reconnect resume after the resync id. If that cursor is
 *    already stale the resume answers typed OBSERVATION_STALE and we drop
 *    the cursor and reconnect fresh (the documented client move).
 *  - Resume: `Last-Event-ID` header on reconnects (EventSource semantics;
 *    the backend also honours last_event_id for first connects, which we
 *    never need - a fresh session has no cursor).
 *  - Heartbeat ": ping" comments dispatch nothing; `retry:` fields are not
 *    sent by this hub and are ignored.
 *  - Pre-stream refusals are JSON error envelopes: 401 raises the SAME
 *    authz-epoch seam as every guard()ed call and STOPS (no retry - the
 *    session is dead and the app tears down); OBSERVATION_STALE drops the
 *    cursor; everything else backs off and retries.
 *
 * Reconnect discipline: exponential backoff (base 1s, cap 30s, reset on a
 * successful hello). SSE is a best-effort refresh HINT channel: the facts
 * live in the server read planes, so a disconnect is a typed, visible
 * state with a manual refresh path - never a data loss.
 *
 * Foreground-only by contract (architecture.md §11.3): the OWNER decides
 * when the stream lives (the status home connects while the app is
 * resumed); background delivery is T7's real-device scope and is not
 * promised here.
 */
import 'dart:async';
import 'dart:convert';

import 'package:http/http.dart' as http;

import '../api/api_error.dart';
import '../api/nasd_client.dart';
/// Payload of `files.changed`, decoded once, verbatim (wire path form).
class FileChangedEvent {
  const FileChangedEvent({required this.rootId, required this.path});

  final String rootId;

  /// Changed directory, view-root-relative ("" = root); read-plane
  /// vocabulary, NOT the UI's display form.
  final String path;
}

/// Connection lifecycle, surfaced verbatim for the status chip.
enum SsePhase { idle, connecting, connected, disconnected }

/// Why the stream is [SsePhase.disconnected] - typed, never folded into a
/// fake "connected".
class SseDisconnect {
  const SseDisconnect({this.error, this.detail});

  /// The typed refusal envelope (server answered with an error).
  final ApiError? error;

  /// Transport-level failure text ("no envelope at all" is a different
  /// fact from "the server refused" - nasd_client.dart discipline).
  final String? detail;

  @override
  String toString() => error?.toString() ?? detail ?? 'disconnected';
}

/// Injectable wait (tests pass an immediate future or pump fake time).
typedef SseDelay = Future<void> Function(Duration duration);

Future<void> _defaultDelay(Duration d) => Future<void>.delayed(d);

/// One SSE subscription to /api/v1/events with EventSource semantics:
/// Last-Event-ID resume, bounded reconnect backoff, resync handling.
///
/// One instance per NAS session (the client's cookie jar IS the
/// per-instance isolation boundary). [start] is idempotent; [stop] tears
/// the connection down and quiesces the backoff loop until the next
/// [start].
class SseClient {
  SseClient({
    required NasdClient client,
    this.onChanged,
    this.onResync,
    this.onPhase,
    this.delay = _defaultDelay,
    this.baseBackoff = const Duration(seconds: 1),
    this.maxBackoff = const Duration(seconds: 30),
  }) : _client = client;

  final NasdClient _client;
  final void Function(FileChangedEvent event)? onChanged;
  final void Function()? onResync;
  final void Function(SsePhase phase)? onPhase;

  /// Injectable wait (tests pass an immediate future or pump fake time).
  final SseDelay delay;
  final Duration baseBackoff;
  final Duration maxBackoff;

  SsePhase _phase = SsePhase.idle;
  SseDisconnect? _lastDisconnect;
  String? _lastEventId;
  int _attempt = 0;
  bool _running = false;
  bool _connectedOnce = false;
  StreamSubscription<List<int>>? _subscription;

  /// Interrupts an in-flight backoff wait when [stop] is called, so a
  /// stopped client leaves NO pending timers behind.
  Completer<void>? _stopSignal;

  SsePhase get phase => _phase;
  SseDisconnect? get lastDisconnect => _lastDisconnect;

  /// Connects (or reconnects) the stream. Safe to call repeatedly.
  void start() {
    if (_running) return;
    _running = true;
    _connectedOnce = false;
    _setPhase(SsePhase.connecting);
    unawaited(_run());
  }

  /// Stops the stream and the reconnect loop. The resume cursor is kept:
  /// a start() after a stop resumes where the stream left off (the server
  /// answers OBSERVATION_STALE if the window rolled past - handled).
  void stop() {
    _running = false;
    unawaited(_subscription?.cancel());
    _subscription = null;
    _stopSignal?.complete();
    _stopSignal = null;
    _setPhase(SsePhase.idle);
  }

  /// Backoff wait that a concurrent [stop] interrupts immediately.
  Future<void> _wait(Duration d) {
    final stop = Completer<void>();
    _stopSignal = stop;
    return Future.any([delay(d), stop.future]).whenComplete(() {
      if (identical(_stopSignal, stop)) _stopSignal = null;
    });
  }

  void _setPhase(SsePhase p) {
    if (_phase == p) return;
    _phase = p;
    onPhase?.call(p);
  }

  Future<void> _run() async {
    while (_running) {
      try {
        final response = await _connect();
        if (!_running) return;
        await _consume(response);
        // Server closed the stream (revocation closes in-band, resync is
        // terminal): fall through to the reconnect leg with the cursor.
      } on ApiError catch (e) {
        if (!_running) return;
        if (e.isUnauthenticated) {
          // Authz epoch: the SAME seam every guard()ed call fires. The
          // app tears the session down; retrying would be a lie.
          _lastDisconnect = SseDisconnect(error: e);
          _setPhase(SsePhase.disconnected);
          return;
        }
        if (_isObservationStale(e)) {
          // The cursor is older than the bus window (or the process
          // restarted): the re-read happened via the refresh trigger;
          // reconnect WITHOUT the dead cursor.
          _lastEventId = null;
        }
        _lastDisconnect = SseDisconnect(error: e);
        _setPhase(SsePhase.disconnected);
      } on StateError catch (e) {
        // "Bad state: Client is closed": the session owner closed the
        // local transport under this stream - a TERMINAL local teardown,
        // not a network outage. Retrying would spin forever on a
        // provably dead leg (工程纪律 6: deterministic failure, no
        // retry). The phase is honest; start() can revive the stream.
        if (!_running) return;
        _lastDisconnect = SseDisconnect(detail: e.toString());
        _setPhase(SsePhase.disconnected);
        return;
      } on Object catch (e) {
        // Transport-level failure of ANY other shape (ClientException &
        // friends): "no envelope at all" is a different fact from a
        // refusal, but both are just a disconnected stream here -
        // backoff and retry.
        if (!_running) return;
        _lastDisconnect = SseDisconnect(detail: e.toString());
        _setPhase(SsePhase.disconnected);
      }
      if (!_running) return;
      // Backoff: 1s, 2s, 4s ... capped; reset by a successful hello.
      final wait = baseBackoff * (1 << _attempt.clamp(0, 20));
      final capped = wait > maxBackoff ? maxBackoff : wait;
      _attempt += 1;
      await _wait(capped);
    }
  }

  bool _isObservationStale(ApiError e) =>
      e.code.name == 'OBSERVATION_STALE' || e.status == 410;

  Future<http.StreamedResponse> _connect() async {
    // The wire leg lives on the facade (nasd_client.dart): cookies ride
    // the per-instance jar, refusals decode once through the shared
    // envelope decoder, and the 401 seam fires there.
    return _client.eventsConnect(lastEventId: _lastEventId);
  }

  Future<void> _consume(http.StreamedResponse response) async {
    final parser = _SseFrameParser();
    final done = Completer<void>();
    _connectedOnce = false;
    _subscription = response.stream.listen(
      (chunk) {
        for (final frame in parser.feed(chunk)) {
          if (frame.event == 'hello') {
            // The connection is real: reset backoff, mark connected.
            _attempt = 0;
            _connectedOnce = true;
            _setPhase(SsePhase.connected);
          }
          _dispatch(frame);
          if (!_running) {
            unawaited(_subscription?.cancel());
            _subscription = null;
          }
        }
      },
      onError: (Object e) {
        if (!done.isCompleted) {
          done.completeError(
              e is Exception ? e : StateError(e.toString()));
        }
      },
      onDone: () {
        if (!done.isCompleted) done.complete();
      },
      cancelOnError: true,
    );
    try {
      await done.future;
    } finally {
      _subscription = null;
      if (_running && _connectedOnce) {
        // Only a stream that actually opened reports "disconnected";
        // refusals report their own typed state.
        _lastDisconnect = const SseDisconnect(detail: 'stream ended');
        _setPhase(SsePhase.disconnected);
      }
    }
  }

  void _dispatch(_SseFrame frame) {
    switch (frame.event) {
      case 'hello':
        // data {"seq":<pos>}; the id line is authoritative either way.
        final id = frame.id.isNotEmpty ? frame.id : _seqOf(frame.data);
        if (id != null) _lastEventId = id;
      case 'files.changed':
        if (frame.id.isNotEmpty) _lastEventId = frame.id;
        final event = _parseFileChanged(frame.data);
        if (event != null) onChanged?.call(event);
      case 'resync':
        if (frame.id.isNotEmpty) {
          _lastEventId = frame.id;
        } else {
          // A resync without an id cannot be resumed from; go fresh.
          _lastEventId = null;
        }
        // Terminal frame: refresh trigger, never a fact source. The
        // server closes the stream right after; the reconnect leg picks
        // up from here.
        onResync?.call();
      default:
        // Unknown event name: not ours to interpret, ignore verbatim
        // (the topic set is a server-side extension point).
        break;
    }
  }

  static String? _seqOf(String data) {
    try {
      final parsed = jsonDecode(data);
      if (parsed is Map<String, dynamic> && parsed['seq'] is int) {
        return '${parsed['seq']}';
      }
    } on FormatException {
      // Not ours to interpret.
    }
    return null;
  }

  static FileChangedEvent? _parseFileChanged(String data) {
    Object? parsed;
    try {
      parsed = jsonDecode(data);
    } on FormatException {
      return null;
    }
    if (parsed is! Map<String, dynamic>) return null;
    final rootId = parsed['rootId'];
    final path = parsed['path'];
    if (rootId is! String || path is! String) return null;
    return FileChangedEvent(rootId: rootId, path: path);
  }
}

/// One parsed SSE frame (id/event/data; comments never reach here).
class _SseFrame {
  const _SseFrame({
    required this.id,
    required this.event,
    required this.data,
  });

  final String id;
  final String event;
  final String data;
}

/// Incremental SSE frame parser over raw bytes: accumulates chunks, splits
/// complete LF-delimited lines (a UTF-8 continuation byte is never 0x0A,
/// so decoding per line cannot split a character), emits complete frames
/// on blank lines. `id:`/`event:`/`data:` fields per the SSE grammar
/// (multi-line data reassembled with \n); comment lines (": ping") and
/// unknown fields are ignored; a malformed frame is not our semantics to
/// invent.
class _SseFrameParser {
  final List<int> _pending = <int>[];
  String? _id;
  final _data = <String>[];
  String _event = '';

  List<_SseFrame> feed(List<int> bytes) {
    _pending.addAll(bytes);
    final frames = <_SseFrame>[];
    var newline = _pending.indexOf(0x0A);
    while (newline >= 0) {
      final lineBytes = _pending.sublist(0, newline);
      _pending.removeRange(0, newline + 1);
      var line = const Utf8Decoder(allowMalformed: true).convert(lineBytes);
      if (line.endsWith('\r')) line = line.substring(0, line.length - 1);
      if (line.isEmpty) {
        final frame = _flush();
        if (frame != null) frames.add(frame);
      } else if (line.startsWith(':')) {
        // Comment (heartbeat ": ping"): dispatches nothing.
      } else if (line.startsWith('id:')) {
        _id = _value(line);
      } else if (line.startsWith('event:')) {
        _event = _value(line);
      } else if (line.startsWith('data:')) {
        _data.add(_value(line));
      }
      // `retry:` and unknown fields: ignored (this hub sends none).
      newline = _pending.indexOf(0x0A);
    }
    return frames;
  }

  static String _value(String line) {
    var v = line.substring(line.indexOf(':') + 1);
    if (v.startsWith(' ')) v = v.substring(1);
    return v;
  }

  _SseFrame? _flush() {
    if (_data.isEmpty && _event.isEmpty) {
      _id = null;
      _event = '';
      return null;
    }
    final frame = _SseFrame(
      id: _id ?? '',
      event: _event.isEmpty ? 'message' : _event,
      data: _data.join('\n'),
    );
    _id = null;
    _event = '';
    _data.clear();
    return frame;
  }
}
