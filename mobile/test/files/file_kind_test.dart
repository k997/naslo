// 文件能力识别(naslo-sykx):纯函数钉测。
import 'package:flutter_test/flutter_test.dart';
import 'package:naslo_mobile/src/files/file_kind.dart';

void main() {
  group('classifyFile', () {
    test('图片扩展名进入图片预览,不可编辑', () {
      for (final name in ['a.jpg', 'b.JPEG', 'c.png', 'd.gif', 'e.webp']) {
        final c = classifyFile(name);
        expect(c.kind, FileKind.image, reason: name);
        expect(c.editable, isFalse, reason: name);
      }
    });

    test('Markdown 是可编辑的独立类别', () {
      expect(classifyFile('a.md').kind, FileKind.markdown);
      expect(classifyFile('a.markdown').kind, FileKind.markdown);
      expect(classifyFile('a.md').editable, isTrue);
    });

    test('文本族扩展名可编辑(P0 清单)', () {
      for (final name in [
        'a.txt', 'b.log', 'c.ini', 'd.conf', 'e.json', 'f.yaml', 'g.yml',
        'h.xml', 'i.csv',
      ]) {
        final c = classifyFile(name);
        expect(c.kind, FileKind.text, reason: name);
        expect(c.editable, isTrue, reason: name);
      }
    });

    test('PDF 独立类别,不可编辑', () {
      expect(classifyFile('a.pdf').kind, FileKind.pdf);
      expect(classifyFile('a.pdf').editable, isFalse);
    });

    test('音频扩展名进媒体面板,不可编辑(naslo-6jv1)', () {
      for (final name in [
        'a.mp3', 'b.m4a', 'c.wav', 'd.flac', 'e.aac', 'f.ogg', 'g.opus',
        'H.MP3',
      ]) {
        final c = classifyFile(name);
        expect(c.kind, FileKind.audio, reason: name);
        expect(c.editable, isFalse, reason: name);
      }
    });

    test('视频扩展名进媒体面板,不可编辑(naslo-6jv1)', () {
      for (final name in ['a.mp4', 'b.mov', 'c.webm', 'd.mkv', 'e.m4v']) {
        final c = classifyFile(name);
        expect(c.kind, FileKind.video, reason: name);
        expect(c.editable, isFalse, reason: name);
      }
    });

    test('mediaMimeOf 覆盖媒体词表,Office/未知返回 null', () {
      expect(mediaMimeOf('a.mp3'), 'audio/mpeg');
      expect(mediaMimeOf('a.opus'), 'audio/ogg');
      expect(mediaMimeOf('a.m4v'), 'video/x-m4v');
      expect(mediaMimeOf('a.mkv'), 'video/x-matroska');
      expect(mediaMimeOf('a.docx'), isNull);
      expect(mediaMimeOf('a.zip'), isNull);
      expect(mediaMimeOf('noext'), isNull);
    });

    test('未知扩展名(Office/压缩包等)仍走详情面', () {
      for (final name in [
        'a.docx', 'b.xlsx', 'c.pptx', 'd.zip', 'e.iso', 'noext', 'f.',
      ]) {
        final c = classifyFile(name);
        expect(c.kind, FileKind.other, reason: name);
        expect(c.editable, isFalse, reason: name);
      }
    });

    test('大小写不敏感;无扩展名/点尾不崩溃', () {
      expect(classifyFile('README.MD').kind, FileKind.markdown);
      expect(classifyFile('noext').kind, FileKind.other);
      expect(classifyFile('dot.').kind, FileKind.other);
    });
  });

  group('textLoadTierFor', () {
    test('分层门:可编辑 / 只读全文 / 抽样', () {
      expect(textLoadTierFor(0), TextLoadTier.fullEditable);
      expect(textLoadTierFor(kMaxEditableBytes), TextLoadTier.fullEditable);
      expect(
        textLoadTierFor(kMaxEditableBytes + 1),
        TextLoadTier.fullReadonly,
      );
      expect(textLoadTierFor(kMaxFullTextBytes), TextLoadTier.fullReadonly);
      expect(textLoadTierFor(kMaxFullTextBytes + 1), TextLoadTier.sampleOnly);
    });
  });
}
