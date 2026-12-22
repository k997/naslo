/*
 * Error envelope decoding pins (naslo-awk seam ②) - the Dart twin of
 * web/src/api/client.test.ts's envelope cases. Every nasd refusal is
 * {"error":{"code","message","details"}}; an unknown code is wire drift
 * surfaced as INTERNAL with the raw code in details, never a guess.
 */
import 'package:flutter_test/flutter_test.dart';
import 'package:nasd_api/api.dart' as gen;
import 'package:naslo_mobile/src/api/api_error.dart';

void main() {
  group('decodeErrorEnvelope', () {
    test('decodes a typed refusal with details', () {
      final err = decodeErrorEnvelope(
        status: 401,
        body: '{"error":{"code":"UNAUTHORIZED",'
            '"message":"login: second factor required",'
            '"details":{"field":"totp"}}}',
      );
      expect(err.status, 401);
      expect(err.code, gen.ApiErrorCode.UNAUTHORIZED);
      expect(err.message, 'login: second factor required');
      expect(err.wire.details, {'field': 'totp'});
      expect(err.isUnauthenticated, isTrue);
      expect(err.isPermissionDenied, isFalse);
    });

    test('non-JSON refusal collapses to stable INTERNAL shape', () {
      final err = decodeErrorEnvelope(status: 502, body: '<html>bad gw</html>');
      expect(err.code, gen.ApiErrorCode.INTERNAL);
      expect(err.message, 'request failed with HTTP 502');
    });

    test('empty/absent body and non-envelope JSON collapse likewise', () {
      for (final body in [null, '', '{"foo":1}', '"str"', '{"error":null}']) {
        final err = decodeErrorEnvelope(status: 500, body: body);
        expect(err.code, gen.ApiErrorCode.INTERNAL);
        expect(err.status, 500);
      }
    });

    test('code outside the declared vocabulary surfaces as drift-INTERNAL '
        'with the raw code verbatim in details', () {
      final err = decodeErrorEnvelope(
        status: 418,
        body: '{"error":{"code":"NOT_A_REAL_CODE","message":"teapot"}}',
      );
      expect(err.code, gen.ApiErrorCode.INTERNAL);
      expect(err.status, 418);
      expect(err.wire.details?['unexpectedCode'], 'NOT_A_REAL_CODE');
      expect(err.wire.details?['serverMessage'], 'teapot');
    });

    test('envelope with missing message falls back to the stable text', () {
      final err = decodeErrorEnvelope(
        status: 403,
        body: '{"error":{"code":"PERMISSION_DENIED"}}',
      );
      expect(err.code, gen.ApiErrorCode.PERMISSION_DENIED);
      expect(err.isPermissionDenied, isTrue);
      expect(err.message, 'request failed with HTTP 403');
    });

    test('non-string details values are stringified (wire details are '
        'Record<String, string> per client.ts)', () {
      final err = decodeErrorEnvelope(
        status: 503,
        body: '{"error":{"code":"SERVER_BUSY","message":"backoff",'
            '"details":{"retryAfterSeconds":7}}}',
      );
      expect(err.code, gen.ApiErrorCode.SERVER_BUSY);
      expect(err.wire.details?['retryAfterSeconds'], '7');
    });
  });
}
