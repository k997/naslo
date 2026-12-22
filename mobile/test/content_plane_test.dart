/*
 * Content-plane relocation pin (Phase 4, naslo-3wkv).
 *
 * The relocated app consumes ONLY the content core's mounted faces
 * (internal/contentcore/wiring.go route table; routeprobe_test.go pins
 * the management prefixes as typed 404). This pin reads the lib sources
 * and refuses any management-plane API path anywhere in the app - the
 * same source-level seam discipline the old apps tests applied to the
 * facade, widened to the whole relocation.
 */
import 'dart:io';

import 'package:flutter_test/flutter_test.dart';

void main() {
  test('lib sources carry no management-plane API path', () {
    final libDir = Directory('lib');
    expect(libDir.existsSync(), isTrue, reason: 'run from mobile/');
    final offenders = <String>[];
    const banned = <String>[
      '/api/v1/apps',
      '/api/v1/storage',
      '/api/v1/network',
      '/api/v1/sharing',
      '/api/v1/services',
      '/api/v1/certs',
      '/api/v1/system-logs',
      '/api/v1/audit-events',
      '/api/v1/identity/host-users',
      '/api/v1/system/selftest',
      '/api/v1/support',
      '/api/v1/discovery',
      '/api/v1/manager',
    ];
    for (final entity in libDir.listSync(recursive: true)) {
      if (entity is! File || !entity.path.endsWith('.dart')) continue;
      final source = entity.readAsStringSync();
      for (final path in banned) {
        if (source.contains(path)) {
          offenders.add('${entity.path}: $path');
        }
      }
    }
    expect(offenders, isEmpty,
        reason: 'management faces are typed-404 on contentd; the app must '
            'not reference them anywhere');
  });

  test('the shell mounts the four content tabs; the mine screen carries '
      'the demoted status card (导航改造 naslo-wq1x)', () {
    // 壳:四个内容 tab(内容入口即 tab,不再有网格)。
    final shell = File('lib/ui/home_screen.dart').readAsStringSync();
    expect(shell, contains('l10n.filesAction'));
    expect(shell, contains('l10n.photosTitle'));
    expect(shell, contains('l10n.mediaTitle'));
    expect(shell, contains('l10n.mineTitle'));
    // 概览卡降级到「我的」tab(状态仍是次要内容,不当首页)。
    final mine = File('lib/ui/mine_screen.dart').readAsStringSync();
    expect(mine, contains('class StatusCard'));
    final mineIdx = mine.indexOf('class MineScreen');
    final statusIdx = mine.indexOf('class StatusCard');
    expect(mineIdx, greaterThanOrEqualTo(0));
    expect(statusIdx, greaterThan(mineIdx),
        reason: 'the status overview lives in the mine tab, after its header');
  });
}
