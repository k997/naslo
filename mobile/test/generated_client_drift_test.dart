/*
 * Spec↔generated-client drift pin (naslo-awk ② 再生成纪律): the generated
 * nasd_api package is a committed artifact, so THIS test is the tripwire
 * that catches a regenerated client drifting from docs/api/openapi.yaml
 * (or a hand-edited generated file, which the pipeline forbids).
 *
 * It parses the ORIGINAL spec (never the gap-filled temp copy) and pins:
 *   1. ApiErrorCode enum ↔ components.schemas.ApiErrorCode, 1:1;
 *   2. the A1 consumer surface (login/logout/account sessions/totp)
 *      exists in the spec paths;
 *   3. the wire-name constants the handwritten transport uses match the
 *      backend contract (same names web/src/api/client.ts pins).
 *
 * A red here means: re-run `make mobile-api-generate` or fix upstream -
 * never hand-edit mobile/nasd_api/.
 */
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';
import 'package:nasd_api/api.dart' as gen;
import 'package:naslo_mobile/src/api/nasd_http_client.dart';
import 'package:yaml/yaml.dart';

late YamlMap _specComponents;

void main() {
  final spec = _loadSpec();
  final schemas = (spec['components'] as YamlMap)['schemas'] as YamlMap;
  _specComponents = schemas;

  group('ApiErrorCode vocabulary', () {
    test('generated enum matches the spec enum 1:1, in order', () {
      final apiErrorCode = _specComponents['ApiErrorCode'] as YamlMap;
      final specCodes = [
        for (final v in apiErrorCode['enum'] as YamlList) v.toString(),
      ];
      expect(specCodes, isNotEmpty);
      final generated = gen.ApiErrorCode.values.map((e) => e.name).toList();
      expect(
        generated,
        specCodes,
        reason:
            'the error vocabulary is the shared contract surface; '
            'regenerate the client or fix the spec, never hand-edit',
      );
    });
  });

  group('path-set parity (naslo-e4l8q)', () {
    test('every spec path has a generated client path and vice versa', () {
      final specPaths = (spec['paths'] as YamlMap).keys.map((k) => k.toString()).toSet();
      expect(specPaths, isNotEmpty);
      final repoRoot = _findSpecPath().parent.parent.parent;
      final apiDir = Directory(
        '${repoRoot.path}/mobile/nasd_api/lib/api/',
      );
      final generated = <String>{};
      for (final f in apiDir.listSync()) {
        if (f is! File || !f.path.endsWith('.dart')) continue;
        final re = RegExp(r"final path = r'([^']+)'");
        for (final m in re.allMatches(f.readAsStringSync())) {
          generated.add(m.group(1)!);
        }
      }
      expect(generated, isNotEmpty);
      final missing = specPaths.difference(generated).toList()..sort();
      final extra = generated.difference(specPaths).toList()..sort();
      expect(
        missing,
        isEmpty,
        reason:
            "spec paths without a generated client path (regenerate with "
            "`make mobile-api-generate`): ${missing.join(', ')}",
      );
      expect(
        extra,
        isEmpty,
        reason: "generated client paths absent from the spec: ${extra.join(', ')}",
      );
    });
  });

  group('writeOnly credential diagnostics', () {
    test('generated model toString methods redact every writeOnly field', () {
      final repoRoot = _findSpecPath().parent.parent.parent;
      for (final schemaEntry in _specComponents.entries) {
        final schema = schemaEntry.value;
        if (schema is! YamlMap || schema['properties'] is! YamlMap) continue;
        final properties = schema['properties'] as YamlMap;
        final writeOnly = [
          for (final property in properties.entries)
            if (property.value is YamlMap &&
                (property.value as YamlMap)['writeOnly'] == true)
              property.key.toString(),
        ];
        if (writeOnly.isEmpty) continue;

        final modelFile = File(
          '${repoRoot.path}/mobile/nasd_api/lib/model/${_snakeCase(schemaEntry.key.toString())}.dart',
        );
        expect(
          modelFile.existsSync(),
          isTrue,
          reason: 'missing generated writeOnly model ${modelFile.path}',
        );
        final source = modelFile.readAsStringSync();
        final modelStart = source.indexOf('class ${schemaEntry.key} {');
        expect(
          modelStart,
          greaterThanOrEqualTo(0),
          reason: 'missing generated class ${schemaEntry.key}',
        );
        final nextClass = source.indexOf('\nclass ', modelStart + 1);
        final modelSource = source.substring(
          modelStart,
          nextClass < 0 ? source.length : nextClass,
        );
        final toStringLine = modelSource
            .split('\n')
            .singleWhere(
              (line) =>
                  line.contains('String toString() =>') &&
                  line.contains("'${schemaEntry.key}["),
            );
        for (final field in writeOnly) {
          expect(
            toStringLine,
            contains('$field=<redacted>'),
            reason: '${schemaEntry.key}.$field may appear in application logs',
          );
          expect(
            toStringLine,
            isNot(contains('$field=\$$field')),
            reason: '${schemaEntry.key}.$field must not be interpolated',
          );
        }
      }
    });
  });

  group('NativeService field-level drift', () {
    test('every OpenAPI property is present in the generated model codec', () {
      final schema = _specComponents['NativeService'] as YamlMap;
      final properties = schema['properties'] as YamlMap;
      final repoRoot = _findSpecPath().parent.parent.parent;
      final modelFile = File(
        '${repoRoot.path}/mobile/nasd_api/lib/model/native_service.dart',
      );
      expect(modelFile.existsSync(), isTrue, reason: 'missing generated NativeService model');
      final source = modelFile.readAsStringSync();
      final modelStart = source.indexOf('class NativeService {');
      expect(modelStart, greaterThanOrEqualTo(0));
      final nextClass = source.indexOf('\nclass ', modelStart + 1);
      final modelSource = source.substring(
        modelStart,
        nextClass < 0 ? source.length : nextClass,
      );

      for (final field in properties.keys.map((key) => key.toString())) {
        expect(
          modelSource,
          contains('this.$field'),
          reason: 'NativeService.$field is in OpenAPI but absent from the generated constructor',
        );
        expect(
          modelSource,
          contains("json[r'$field']"),
          reason: 'NativeService.$field is in OpenAPI but absent from the generated JSON codec',
        );
      }
    });
  });

  group('A1 consumer surface present in the spec', () {
    test('paths exist', () {
      final paths = spec['paths'] as YamlMap;
      for (final p in [
        '/api/v1/login',
        '/api/v1/logout',
        '/api/v1/account/sessions',
        '/api/v1/account/sessions/{id}',
        '/api/v1/account/totp/setup',
        '/api/v1/account/totp/enable',
        '/api/v1/account/totp/disable',
        // The ticket-issuing leg the TOTP verbs ride (naslo-zzmh).
        '/api/v1/account/reauth',
      ]) {
        expect(paths.keys, contains(p), reason: 'spec lost $p');
      }
    });

    test(
      'generated error envelope schema is Error{error{code,message,details}}',
      () {
        final error = _specComponents['Error'] as YamlMap;
        expect((error['required'] as YamlList).toList(), ['error']);
        final body = _specComponents['ErrorBody'] as YamlMap;
        expect(
          (body['required'] as YamlList).toList(),
          containsAll(['code', 'message']),
        );
        expect(
          ((body['properties'] as YamlMap)['details']
                  as YamlMap)['additionalProperties']
              as YamlMap,
          isNotNull,
          reason:
              'details must stay a string->string map (decodeErrorEnvelope)',
        );
      },
    );
  });

  group('wire-name pin (handwritten transport constants)', () {
    test('cookie/header names match the backend contract', () {
      expect(NasdWire.sessionCookieName, 'naslo_session');
      expect(NasdWire.csrfCookieName, 'naslo_csrf');
      expect(NasdWire.csrfHeaderName, 'X-CSRF-Token');
      expect(NasdWire.idempotencyHeaderName, 'Idempotency-Key');
      expect(
        NasdWire.secondFactorRequiredMessage,
        'login: second factor required',
      );
    });
  });

  group('T6 consumer surface present in the spec (naslo-0t4.5.7)', () {
    test('paths exist', () {
      final paths = spec['paths'] as YamlMap;
      for (final p in [
        '/api/v1/status',
        '/api/v1/events',
        '/api/v1/notifications',
        '/api/v1/notifications/unread-count',
        '/api/v1/notifications/{uid}/read',
        '/api/v1/operations',
        '/api/v1/operations/{uid}',
        '/api/v1/operations/{uid}/cancel',
        '/api/v1/backup/tasks',
        '/api/v1/sync/jobs',
      ]) {
        expect(paths.keys, contains(p), reason: 'spec lost $p');
      }
    });
  });

  group('T8 consumer surface present in the spec (naslo-0t4.5.9)', () {
    test('paths exist - the safe subset AND the destructive family', () {
      final paths = spec['paths'] as YamlMap;
      for (final p in [
        '/api/v1/apps',
        '/api/v1/apps/{uid}',
        '/api/v1/apps/{uid}/start',
        '/api/v1/apps/{uid}/stop',
        '/api/v1/apps/{uid}/runtime',
        '/api/v1/apps/{uid}/logs',
        // The destructive family stays watched even though the mobile
        // safe subset does not surface it: its absence from OUR UI is a
        // ruling, and this pin keeps the contract face visible.
        '/api/v1/apps/{uid}/upgrade',
        '/api/v1/apps/{uid}/data/delete',
      ]) {
        expect(paths.keys, contains(p), reason: 'spec lost $p');
      }
    });

    test('runtime/logs schemas keep the six facts + settle facts', () {
      final runtime = _specComponents['AppRuntimeView'] as YamlMap;
      expect(
        (runtime['required'] as YamlList).toList(),
        containsAll([
          'command',
          'uid',
          'services',
          'redriven',
          'adjudicated',
          'parked',
        ]),
      );
      final service = _specComponents['AppRuntimeServiceState'] as YamlMap;
      expect(
        (service['required'] as YamlList).toList(),
        containsAll(['service', 'container', 'state', 'health', 'exitCode']),
      );
      final logs = _specComponents['AppLogsView'] as YamlMap;
      expect(
        (logs['required'] as YamlList).toList(),
        containsAll(['command', 'uid', 'service', 'tail', 'text', 'parked']),
      );
    });
  });
}

/// Walks up from CWD to find docs/api/openapi.yaml (works both from
/// `flutter test` in mobile/ and from repo root CI invocations).
File _findSpecPath() {
  var dir = Directory.current.absolute;
  while (true) {
    final candidate = File('${dir.path}/docs/api/openapi.yaml');
    if (candidate.existsSync()) {
      return candidate;
    }
    final parent = dir.parent;
    if (parent.path == dir.path) {
      fail('docs/api/openapi.yaml not found above ${Directory.current.path}');
    }
    dir = parent;
  }
}

YamlMap _loadSpec() => loadYaml(_findSpecPath().readAsStringSync()) as YamlMap;

String _snakeCase(String value) => value
    .replaceAllMapped(
      RegExp(r'([a-z0-9])([A-Z])'),
      (match) => '${match[1]}_${match[2]}',
    )
    .replaceAllMapped(
      RegExp(r'([A-Z]+)([A-Z][a-z])'),
      (match) => '${match[1]}_${match[2]}',
    )
    .toLowerCase();
