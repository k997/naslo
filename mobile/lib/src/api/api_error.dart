/*
 * Typed error surface - the Dart twin of web/src/api/client.ts's
 * ApiError/WireError (naslo-awk seam ②; one contract, two clients):
 *
 * Every nasd refusal is {"error":{"code","message","details"}} and the
 * HTTP status is fixed by the code (internal/errs Body + Envelope). The
 * UI never invents reasons: it renders the server's answer verbatim
 * (UIP discipline).
 *
 * Code membership is NOT a second handwritten list: the generated
 * nasd_api.ApiErrorCode enum (mirrored 1:1 from docs/api/openapi.yaml by
 * openapi-generator) is the vocabulary. A wire code outside the enum is
 * drift - surfaced as INTERNAL with the raw code inside details,
 * verbatim, exactly like client.ts (the server's problem to report, not
 * ours to guess). The enum↔spec identity itself is pinned by
 * test/generated_client_drift_test.dart.
 */
import 'dart:convert' show JsonDecoder;

import 'package:nasd_api/api.dart' as gen;

/// One decoded nasd error envelope.
class WireError {
  const WireError({required this.code, required this.message, this.details});

  final gen.ApiErrorCode code;
  final String message;
  final Map<String, String>? details;
}

/// The typed error every API call rejects with.
class ApiError implements Exception {
  ApiError({required this.status, required this.wire})
      : message = wire.message,
        code = wire.code;

  factory ApiError.internal({
    required int status,
    required String message,
    Map<String, String>? details,
  }) =>
      ApiError(
        status: status,
        wire: WireError(
          code: gen.ApiErrorCode.INTERNAL,
          message: message,
          details: details,
        ),
      );

  final int status;
  final WireError wire;

  /// Convenience passthroughs (UiP: the message IS the server's answer).
  final String message;
  final gen.ApiErrorCode code;

  /// UNAUTHORIZED / session-scoped refusals: the session is unusable.
  bool get isUnauthenticated => status == 401;

  /// A permission refusal the caller shows verbatim, never retries.
  bool get isPermissionDenied => status == 403;

  @override
  String toString() => 'ApiError($status, ${code.name}): $message';
}

/// Decodes the {"error":{...}} envelope from a non-2xx body. A non-JSON
/// refusal collapses to the stable INTERNAL shape; an envelope whose code
/// is outside the declared vocabulary is surfaced as INTERNAL with the
/// raw code inside details (unexpectedCode/serverMessage), verbatim.
ApiError decodeErrorEnvelope({required int status, required String? body}) {
  final fallback = ApiError.internal(
    status: status,
    message: 'request failed with HTTP $status',
  );
  if (body == null || body.isEmpty) return fallback;
  Object? parsed;
  try {
    parsed = const JsonDecoder().convert(body);
  } on FormatException {
    return fallback;
  }
  if (parsed is! Map<String, Object?>) return fallback;
  final error = parsed['error'];
  if (error is! Map<String, Object?>) return fallback;
  final code = gen.ApiErrorCode.fromJson(error['code']);
  if (code == null) {
    // Envelope present but the code is not in the declared set: wire drift.
    return ApiError.internal(
      status: status,
      message: fallback.message,
      details: <String, String>{
        'unexpectedCode': '${error['code'] ?? 'missing'}',
        'serverMessage': error['message'] is String
            ? error['message']! as String
            : '',
      },
    );
  }
  final detailsRaw = error['details'];
  return ApiError(
    status: status,
    wire: WireError(
      code: code,
      message: error['message'] is String
          ? error['message']! as String
          : fallback.message,
      details: detailsRaw is Map<String, Object?>
          ? detailsRaw.map((k, v) => MapEntry(k, '$v'))
          : null,
    ),
  );
}
