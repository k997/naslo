/*
 * Push/OS-notification content hygiene pins (naslo-0t4.5.8 acceptance 2).
 * The sensitive list is the product cut documented in
 * push_content_policy.dart; every class below is one acceptance concern.
 */
import 'package:flutter_test/flutter_test.dart';
import 'package:nasd_api/api.dart' as gen;
import 'package:naslo_mobile/src/push/push_content_policy.dart';

gen.NotificationRecord row({
  String uid = 'n-0001',
  String title = '备份任务失败',
  String body = '昨夜的计划备份没有完成,请查看任务中心。',
  String subjectRef = '',
  String lastError = '',
}) =>
    gen.NotificationRecord(
      uid: uid,
      kind: 'backup',
      title: title,
      body: body,
      severity: 'warning',
      subjectRef: subjectRef,
      state: 'unread',
      attempts: 0,
      occurrences: 1,
      lastError: lastError,
      createdAt: '2026-01-01T12:00:00Z',
      updatedAt: '2026-01-01T12:00:00Z',
    );

void main() {
  group('detector: the pinned sensitive classes', () {
    test('credential material is refused (session/CSRF/auth shapes)', () {
      expect(
        PushContentPolicy.inspect('naslo_session=MTc1ODY; Path=/api'),
        SensitiveContentClass.credentialMaterial,
      );
      expect(
        PushContentPolicy.inspect('naslo_csrf=abc123'),
        SensitiveContentClass.credentialMaterial,
      );
      expect(
        PushContentPolicy.inspect('Authorization: Bearer eyJhbGciOi'),
        SensitiveContentClass.credentialMaterial,
      );
      expect(
        PushContentPolicy.inspect('Set-Cookie: naslo_session=x; Secure'),
        SensitiveContentClass.credentialMaterial,
      );
    });

    test('server observation tokens are refused', () {
      expect(
        PushContentPolicy.inspect('tok:docs/report.pdf:17'),
        SensitiveContentClass.observationToken,
      );
      expect(
        PushContentPolicy.inspect('object tok:photos/a.jpg:3 expired'),
        SensitiveContentClass.observationToken,
      );
    });

    test('file paths and file names are refused', () {
      expect(
        PushContentPolicy.inspect('/data/private/税表2026.pdf'),
        SensitiveContentClass.filePath,
      );
      expect(
        PushContentPolicy.inspect('照片 holiday.jpg 已同步'),
        SensitiveContentClass.filePath,
      );
      expect(
        PushContentPolicy.inspect('/mnt/volume1/backup/bundle.tar.gz'),
        SensitiveContentClass.filePath,
      );
      expect(
        PushContentPolicy.inspect('weekly-snapshot.zip 生成完毕'),
        SensitiveContentClass.filePath,
      );
    });

    test('generic operational copy passes', () {
      expect(PushContentPolicy.inspect('备份任务失败'), isNull);
      expect(
        PushContentPolicy.inspect('昨夜的计划备份没有完成,请查看任务中心。'),
        isNull,
      );
      expect(PushContentPolicy.inspect('同步完成;无冲突'), isNull);
      expect(PushContentPolicy.inspect('CPU 温度 71°C'), isNull);
      // Prose with a slash but no path prefix/extension is not a file.
      expect(PushContentPolicy.inspect('和/或 规则冲突'), isNull);
    });
  });

  group('payload allowlist (the relay wire contract)', () {
    test('emits exactly the allowlisted fields', () {
      final payload = PushContentPolicy.encodePayload(
        uid: 'n-0001',
        kind: 'backup',
        severity: 'warning',
        title: '备份任务失败',
        body: '请查看任务中心。',
      );
      expect(
        payload.keys.toSet(),
        <String>{'uid', 'kind', 'severity', 'title', 'body'},
      );
    });

    test('a sensitive title/body is a typed refusal, never a silent pass',
        () {
      expect(
        () => PushContentPolicy.encodePayload(
          uid: 'n-0001',
          kind: 'files',
          severity: 'info',
          title: '文件已上传',
          body: '/data/private/photo.jpg 已上传',
        ),
        throwsA(isA<PushContentRefusal>()),
      );
    });
  });

  group('OS-notification draft from a fact-source row', () {
    test('subjectRef NEVER renders even when present', () {
      final draft = PushContentPolicy.draftFromRecord(
        row(subjectRef: '/data/private/税表2026.pdf'),
        fallbackTitle: 'Naslo 通知',
        fallbackBody: '内容已隐藏;请打开应用查看。',
      );
      expect(draft.title, '备份任务失败');
      expect(draft.body, '昨夜的计划备份没有完成,请查看任务中心。');
      expect(draft.uid, 'n-0001');
      // The draft type has no field a path could hide in; assert the
      // rendered strings carry nothing from subjectRef.
      expect(draft.title.contains('/data'), isFalse);
      expect(draft.body.contains('/data'), isFalse);
    });

    test('a sensitive body collapses to the generic fallback', () {
      final draft = PushContentPolicy.draftFromRecord(
        row(body: '对象 tok:docs/report.pdf:9 已过期'),
        fallbackTitle: 'Naslo 通知',
        fallbackBody: '内容已隐藏;请打开应用查看。',
      );
      expect(draft.body, '内容已隐藏;请打开应用查看。');
    });

    test('lastError is a delivery fact for the authenticated screen only',
        () {
      final draft = PushContentPolicy.draftFromRecord(
        row(lastError: 'dial tcp 10.0.0.2:8090: connect refused'),
        fallbackTitle: 'Naslo 通知',
        fallbackBody: '内容已隐藏;请打开应用查看。',
      );
      expect(draft.body.contains('connect refused'), isFalse);
    });

    test('clean rows render verbatim; uid survives for the tap routing',
        () {
      final draft = PushContentPolicy.draftFromRecord(
        row(),
        fallbackTitle: 'Naslo 通知',
        fallbackBody: '内容已隐藏;请打开应用查看。',
      );
      expect(draft.title, '备份任务失败');
      expect(draft.body, '昨夜的计划备份没有完成,请查看任务中心。');
      expect(draft.uid, 'n-0001');
    });
  });
}
