/*
 * NASlo 设计 token(间距/圆角/语义状态色)。
 *
 * 背景(UI 审查 naslo-qarp/wq1x):移动端此前没有任何共享 token——间距是
 * 散落在 ~70 处的 EdgeInsets 字面量(16×21、12×6、32×5、8×3、24×2),
 * 圆角是 4/6/8/10 的字面量,语义状态色直接用 Colors.green/orange(不随
 * 主题走)。本文件只收拢「跨屏一致」的那一层:间距阶、圆角阶、以及需要
 * 明暗两套取值的语义色(ThemeExtension)。组件内部的一次性微调仍允许
 * 字面量,不追求消灭所有魔法数。
 *
 * 语义色与 Web tokens.css 对齐(success #2E7D4F / warning #9A6700 /
 * info #51749C),保证 Web 与 Android 的品牌视觉一致。
 */
import 'package:flutter/material.dart';

/// 间距阶(4 的倍数,与 Web --naslo-space-* 对齐)。
class NasloSpacing {
  NasloSpacing._();

  static const double xs = 4;
  static const double sm = 8;
  static const double md = 12;
  static const double lg = 16;
  static const double xl = 24;
  static const double xxl = 32;
}

/// 圆角阶(与 Web --naslo-radius-* 对齐:控件 6 / 卡片 10 / 窗口与 Sheet 12)。
class NasloRadius {
  NasloRadius._();

  static const double sm = 6;
  static const double md = 10;
  static const double lg = 12;
}

/// 语义状态色:成功/警告/信息各一套明暗取值,由主题提供。
///
/// 直接用 `Colors.green`/`Colors.orange` 的旧写法在深色底上发灰、在浅色
/// 底上过艳,且与 Web 的状态色不一致;这里按主题分支取值。
@immutable
class NasloStatusColors extends ThemeExtension<NasloStatusColors> {
  const NasloStatusColors({
    required this.success,
    required this.warning,
    required this.info,
    required this.onSuccessContainer,
    required this.onWarningContainer,
  });

  final Color success;
  final Color warning;
  final Color info;

  /// 状态 chip 的容器底/文字色(语义着色用)。
  final Color onSuccessContainer;
  final Color onWarningContainer;

  static const NasloStatusColors light = NasloStatusColors(
    success: Color(0xFF2E7D4F),
    warning: Color(0xFF9A6700),
    info: Color(0xFF51749C),
    onSuccessContainer: Color(0xFFE6F4EC),
    onWarningContainer: Color(0xFFF7EFDD),
  );

  static const NasloStatusColors dark = NasloStatusColors(
    success: Color(0xFF6FCF97),
    warning: Color(0xFFE3B341),
    info: Color(0xFF9DB9D4),
    onSuccessContainer: Color(0xFF1E3A2A),
    onWarningContainer: Color(0xFF3A2F16),
  );

  @override
  NasloStatusColors copyWith({
    Color? success,
    Color? warning,
    Color? info,
    Color? onSuccessContainer,
    Color? onWarningContainer,
  }) =>
      NasloStatusColors(
        success: success ?? this.success,
        warning: warning ?? this.warning,
        info: info ?? this.info,
        onSuccessContainer: onSuccessContainer ?? this.onSuccessContainer,
        onWarningContainer: onWarningContainer ?? this.onWarningContainer,
      );

  @override
  NasloStatusColors lerp(ThemeExtension<NasloStatusColors>? other, double t) {
    if (other is! NasloStatusColors) return this;
    return NasloStatusColors(
      success: Color.lerp(success, other.success, t)!,
      warning: Color.lerp(warning, other.warning, t)!,
      info: Color.lerp(info, other.info, t)!,
      onSuccessContainer:
          Color.lerp(onSuccessContainer, other.onSuccessContainer, t)!,
      onWarningContainer:
          Color.lerp(onWarningContainer, other.onWarningContainer, t)!,
    );
  }
}

/// 取当前主题的语义状态色(调用方无需判空链)。
NasloStatusColors nasloStatus(BuildContext context) {
  final ext = Theme.of(context).extension<NasloStatusColors>();
  // 未注册扩展时(极少见:外部直接套 MaterialApp)退回浅色取值,不崩。
  return ext ?? NasloStatusColors.light;
}
