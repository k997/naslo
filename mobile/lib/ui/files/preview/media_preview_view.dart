/*
 * 音视频预览面板(naslo-6jv1):统一预览屏的媒体分支。
 *
 * 数据面:VideoPlayerController 打开 loopback 代理的 lease URL
 * (media_proxy)——内核只见到 127.0.0.1 的匿名 GET,会话凭据永远不出
 * NasdClient 的上游腿;音频/视频共用同一内核(video_player),不引入
 * 第二个播放器(「不为单文件播放引入媒体中心」)。
 *
 * 呈现纪律:
 *  - 加载中转圈;失败把内核异常逐字呈现(内核的话不是服务器的话,不
 *    改写;代理/读面的 typed 拒绝发生在预览屏 open 阶段,由 formatRefusal
 *    呈现)+ 重试;
 *  - 控制:播放/暂停、进度条拖动(seek 落到内核,不本地假装)、已播/
 *    总时长;视频另有画面与全屏(横屏)切换,退出恢复竖屏;
 *  - 生命周期:面板离场 = 渲染结束——dispose 停播放器并释放内核;代理
 *    的关闭属于预览屏(它的 dispose 关 HttpServer,缝测断言端口已关)。
 */
import 'dart:async';

import 'package:flutter/material.dart';
import 'package:flutter/services.dart'
    show DeviceOrientation, SystemChrome, SystemUiMode;
import 'package:video_player/video_player.dart';

import '../../../l10n/app_localizations.dart';
import '../../../src/files/media_proxy.dart';

class MediaPreviewPane extends StatefulWidget {
  const MediaPreviewPane({
    super.key,
    required this.proxy,
    required this.isVideo,
    required this.fullscreen,
  });

  /// 已 open 的代理(stat 观察完成、端口已绑定;typed 拒绝在更早阶段
  /// 已被预览屏呈现)。
  final MediaStreamProxy proxy;

  /// 视频渲染画面 + 全屏切换;音频只有控制条。
  final bool isVideo;

  /// 全屏状态由预览屏持有(它据此隐藏 AppBar,系统返回先退全屏再退屏)。
  final ValueNotifier<bool> fullscreen;

  @override
  State<MediaPreviewPane> createState() => MediaPreviewPaneState();
}

/// 公开以便设备集成测试取真实内核的位置缝(与 FilePreviewScreenState
/// 同款纪律:@visibleForTesting,不进产品路径)。
class MediaPreviewPaneState extends State<MediaPreviewPane> {
  VideoPlayerController? _controller;
  bool _initializing = true;

  /// 内核异常逐字呈现(初始化/传输失败);null = 正常。
  String? _failure;
  Duration _position = Duration.zero;
  Duration _duration = Duration.zero;
  bool _playing = false;
  bool _completed = false;

  AppLocalizations get l10n => AppLocalizations.of(context)!;

  /// 测试缝:真实内核的播放位置(integration_test 断言推进用)。
  @visibleForTesting
  Duration get debugPosition => _position;

  /// 测试缝:真实内核的时长(seek 断言的分母)。
  @visibleForTesting
  Duration get debugDuration => _duration;

  @override
  void initState() {
    super.initState();
    widget.fullscreen.addListener(_onFullscreenChanged);
    unawaited(_open());
  }

  @override
  void dispose() {
    widget.fullscreen.removeListener(_onFullscreenChanged);
    if (widget.fullscreen.value) {
      _restoreSystemUi();
      widget.fullscreen.value = false;
    }
    final controller = _controller;
    _controller = null;
    controller?.removeListener(_onController);
    // 面板离场 = 渲染结束:内核必须释放(缝测断言 dispose 到达平台缝)。
    unawaited(controller?.dispose());
    super.dispose();
  }

  void _onFullscreenChanged() {
    _applySystemUi(widget.fullscreen.value);
    if (mounted) setState(() {});
  }

  Future<void> _open() async {
    final previous = _controller;
    final controller = VideoPlayerController.networkUrl(
      widget.proxy.contentUrl,
    );
    if (!mounted) {
      await controller.dispose();
      return;
    }
    previous?.removeListener(_onController);
    await previous?.dispose();
    controller.addListener(_onController);
    setState(() {
      _controller = controller;
      _initializing = true;
      _failure = null;
      _completed = false;
      _playing = false;
    });
    try {
      await controller.initialize();
      if (!mounted) return;
      setState(() {
        _initializing = false;
        _duration = controller.value.duration;
        _position = controller.value.position;
      });
      await controller.play();
    } on Exception catch (e) {
      // 内核异常逐字呈现,不翻译不美化;typed 拒绝(410 等)在代理 open
      // 阶段已被预览屏呈现,不会以内核异常形态到达这里。
      if (!mounted) return;
      setState(() {
        _initializing = false;
        _failure = e.toString();
      });
    }
  }

  void _onController() {
    final controller = _controller;
    if (controller == null || !controller.value.isInitialized) return;
    final value = controller.value;
    setState(() {
      _position = value.position;
      _duration = value.duration;
      _playing = value.isPlaying;
      if (value.isCompleted ||
          (value.duration > Duration.zero &&
              value.position >= value.duration &&
              !value.isPlaying)) {
        _completed = true;
      }
    });
  }

  Future<void> _togglePlay() async {
    final controller = _controller;
    if (controller == null || !controller.value.isInitialized) return;
    if (_completed) {
      // 播完后的"播放"是重播:回零再播,不假装续播。
      await controller.seekTo(Duration.zero);
      await controller.play();
      if (mounted) setState(() => _completed = false);
      return;
    }
    if (controller.value.isPlaying) {
      await controller.pause();
    } else {
      await controller.play();
    }
    if (mounted) setState(() => _playing = controller.value.isPlaying);
  }

  Future<void> _seek(Duration target) async {
    final controller = _controller;
    if (controller == null || !controller.value.isInitialized) return;
    final clamped = target < Duration.zero
        ? Duration.zero
        : (target > _duration ? _duration : target);
    await controller.seekTo(clamped);
    if (mounted) setState(() => _position = clamped);
  }

  Future<void> _toggleFullscreen() async {
    widget.fullscreen.value = !widget.fullscreen.value;
  }

  void _applySystemUi(bool enter) {
    if (enter) {
      unawaited(SystemChrome.setPreferredOrientations(
          [DeviceOrientation.landscapeLeft, DeviceOrientation.landscapeRight]));
      unawaited(
          SystemChrome.setEnabledSystemUIMode(SystemUiMode.immersiveSticky));
    } else {
      _restoreSystemUi();
    }
  }

  void _restoreSystemUi() {
    unawaited(
        SystemChrome.setPreferredOrientations([DeviceOrientation.portraitUp]));
    unawaited(SystemChrome.setEnabledSystemUIMode(SystemUiMode.edgeToEdge));
  }

  String _format(Duration d) {
    final h = d.inHours;
    final m = d.inMinutes.remainder(60).toString().padLeft(2, '0');
    final s = d.inSeconds.remainder(60).toString().padLeft(2, '0');
    return h > 0 ? '$h:$m:$s' : '$m:$s';
  }

  @override
  Widget build(BuildContext context) {
    final controller = _controller;
    final initialized = controller?.value.isInitialized ?? false;
    return Column(
      children: [
        Expanded(
          child: _buildStage(context, controller, initialized),
        ),
        _buildControls(context, controller, initialized),
      ],
    );
  }

  Widget _buildStage(
    BuildContext context,
    VideoPlayerController? controller,
    bool initialized,
  ) {
    if (_failure != null) {
      return Center(
        child: Padding(
          padding: const EdgeInsets.all(24),
          child: Column(
            mainAxisSize: MainAxisSize.min,
            children: [
              Text(_failure!, textAlign: TextAlign.center),
              const SizedBox(height: 12),
              OutlinedButton(
                onPressed: () => unawaited(_open()),
                child: Text(l10n.retryAction),
              ),
            ],
          ),
        ),
      );
    }
    if (!initialized) {
      return const Center(child: CircularProgressIndicator());
    }
    if (!widget.isVideo) {
      // 纯音频:没有画面可渲染,给一个诚实的占位(不放假波形/假封面)。
      return Center(
        child: Icon(
          _playing ? Icons.graphic_eq : Icons.audiotrack,
          size: 64,
          color: Theme.of(context).colorScheme.primary,
        ),
      );
    }
    return GestureDetector(
      behavior: HitTestBehavior.opaque,
      onTap: () => unawaited(_togglePlay()),
      child: Center(
        child: AspectRatio(
          aspectRatio: controller!.value.aspectRatio,
          child: VideoPlayer(controller),
        ),
      ),
    );
  }

  Widget _buildControls(
    BuildContext context,
    VideoPlayerController? controller,
    bool initialized,
  ) {
    final total = _duration <= Duration.zero ? 0.0 : 1.0;
    return SafeArea(
      top: false,
      child: Padding(
        padding: const EdgeInsets.symmetric(horizontal: 8, vertical: 4),
        child: Column(
          mainAxisSize: MainAxisSize.min,
          children: [
            Slider(
              // 时长未知(未初始化/零字节):滑杆禁用,绝不显示假进度。
              value: total == 0
                  ? 0
                  : (_position.inMilliseconds / _duration.inMilliseconds)
                      .clamp(0.0, 1.0),
              onChanged: total == 0 || !initialized
                  ? null
                  : (value) {
                      setState(() {
                        _position = Duration(
                          milliseconds:
                              (_duration.inMilliseconds * value).round(),
                        );
                      });
                    },
              onChangeEnd: total == 0 || !initialized
                  ? null
                  : (value) => unawaited(_seek(
                      Duration(
                          milliseconds:
                              (_duration.inMilliseconds * value).round()),
                    )),
            ),
            Row(
              children: [
                IconButton(
                  tooltip: _playing ? l10n.pause : l10n.play,
                  icon: _initializing
                      ? const SizedBox(
                          width: 18,
                          height: 18,
                          child: CircularProgressIndicator(strokeWidth: 2),
                        )
                      : Icon(_completed
                          ? Icons.replay
                          : (_playing ? Icons.pause : Icons.play_arrow)),
                  onPressed: initialized ? () => unawaited(_togglePlay()) : null,
                ),
                Text(
                  '${_format(_position)} / ${_format(_duration)}',
                  style: Theme.of(context).textTheme.bodySmall,
                ),
                const Spacer(),
                if (widget.isVideo)
                  IconButton(
                    tooltip: widget.fullscreen.value
                        ? l10n.mediaPlayerExitFullscreen
                        : l10n.mediaPlayerFullscreen,
                    icon: Icon(widget.fullscreen.value
                        ? Icons.fullscreen_exit
                        : Icons.fullscreen),
                    onPressed:
                        initialized ? () => unawaited(_toggleFullscreen()) : null,
                  ),
              ],
            ),
          ],
        ),
      ),
    );
  }
}
