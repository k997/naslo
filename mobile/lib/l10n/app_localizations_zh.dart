// ignore: unused_import
import 'package:intl/intl.dart' as intl;
import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for Chinese (`zh`).
class AppLocalizationsZh extends AppLocalizations {
  AppLocalizationsZh([String locale = 'zh']) : super(locale);

  @override
  String get cameraAction => '拍照';

  @override
  String get openFileAction => '打开';

  @override
  String get shareFileAction => '分享';

  @override
  String get resumeUpload => '继续上传';

  @override
  String get noSavedUploads => '没有可恢复的上传';

  @override
  String get uploadPaused => '已暂停并保留服务端会话；继续上传以服务端进度为准。';

  @override
  String get pauseUpload => '暂停并保留会话';

  @override
  String get appTitle => 'Naslo';

  @override
  String get nasListTitle => '我的 NAS';

  @override
  String get addNas => '添加 NAS';

  @override
  String get addNasName => '名称';

  @override
  String get addNasUrl => '地址(如 http://192.168.1.10:8090)';

  @override
  String get invalidUrl => '地址无效';

  @override
  String get scanLan => '扫描局域网';

  @override
  String get scanning => '扫描中…';

  @override
  String get lanScanHint => '扫描结果只是候选地址，不建立信任；请确认设备身份后再添加。';

  @override
  String get removeNas => '移除此 NAS';

  @override
  String removeNasConfirm(String name) {
    return '移除 $name？将登出并清除本机会话数据。';
  }

  @override
  String get cancel => '取消';

  @override
  String get confirm => '确认';

  @override
  String loginTitle(String name) {
    return '登录 $name';
  }

  @override
  String get loginName => '登录名';

  @override
  String get password => '密码';

  @override
  String get totpCode => '两步验证码(6 位)';

  @override
  String get signIn => '登录';

  @override
  String get signingIn => '登录中…';

  @override
  String get loginFailed => '登录被拒绝';

  @override
  String get homeTitle => '概览';

  @override
  String get mineTitle => '我的';

  @override
  String get manageNas => '管理 NAS';

  @override
  String get manageSection => '管理';

  @override
  String get sessionsAction => '会话管理';

  @override
  String get logout => '登出';

  @override
  String get loggedOut => '已登出';

  @override
  String get userLabel => '用户';

  @override
  String get sessionExpiresLabel => '会话到期';

  @override
  String get sessionsTitle => '登录会话';

  @override
  String get sessionsSubtitle => 'id 是会话令牌哈希的前 12 位十六进制；撤销当前会话即登出。';

  @override
  String get sessionCurrent => '当前';

  @override
  String get revoke => '撤销';

  @override
  String get revoked => '已撤销';

  @override
  String get issuedAtLabel => '签发';

  @override
  String get idleExpiresLabel => '空闲到期';

  @override
  String get absoluteExpiresLabel => '绝对到期';

  @override
  String retryAfter(int seconds) {
    return '尝试过于频繁，请 $seconds 秒后重试。';
  }

  @override
  String get connectionFailed => '无法连接服务器';

  @override
  String get loading => '加载中…';

  @override
  String get empty => '暂无内容';

  @override
  String get biometricUnlockReason => '解锁本机保存的 NAS 会话';

  @override
  String get filesTitle => '文件';

  @override
  String get filesAction => '文件';

  @override
  String get filesNoRoots => '当前账户没有任何可用存储(服务端如实空态)';

  @override
  String get filesChooseRoot => '选择存储位置';

  @override
  String get loadMore => '加载更多';

  @override
  String get listingComplete => '已列完整目录';

  @override
  String get retryAction => '重试';

  @override
  String get errorPrefix => '服务器拒绝';

  @override
  String get storageUnavailable => '无法访问本机存储';

  @override
  String offlineBanner(String time) {
    return '离线缓存(采集于 $time);内容可能已过期,操作需联网。';
  }

  @override
  String get uploadAction => '上传';

  @override
  String get downloadAction => '下载';

  @override
  String get retainAction => '离线保留';

  @override
  String get releaseAction => '取消保留';

  @override
  String get replaceCopyAction => '用服务器版本替换本地副本';

  @override
  String get keepCopyAction => '保留本地副本';

  @override
  String get refreshEntryAction => '检查更新';

  @override
  String get offlineTitle => '离线';

  @override
  String get offlineFilesSection => '离线保留的文件';

  @override
  String get offlineEmpty => '尚无离线保留的文件。在文件详情里选择「离线保留」后,内容可离线查看。';

  @override
  String get offlineCachedDirs => '已缓存的目录快照';

  @override
  String get driftBadge => '服务器上已变化';

  @override
  String get unchangedBadge => '与服务器一致';

  @override
  String get retainedBadge => '可离线看';

  @override
  String get localCopyLabel => '本地副本';

  @override
  String get fileGoneFromServer => '服务器上已不存在该文件';

  @override
  String get transfersTitle => '传输';

  @override
  String get transferDownload => '下载';

  @override
  String get transferUpload => '上传';

  @override
  String get transferStateActive => '进行中';

  @override
  String get transferStateCommitted => '已完成';

  @override
  String get transferStateFailed => '失败';

  @override
  String get transferStateUncertain => '结果未证实';

  @override
  String uploadTitle(String dir) {
    return '上传到 $dir';
  }

  @override
  String get confirmUpload => '开始上传';

  @override
  String get stopAction => '停止';

  @override
  String get uploadStopped => '已停止';

  @override
  String get uploadInvalidFile => '文件名不合法';

  @override
  String get uploadUncertainTitle => '发布结果未证实';

  @override
  String get uploadUncertainBody => '最终上传偏移无法证明发布是否完成。请在下方明确选择结果。';

  @override
  String get uploadCheckState => '查看服务端偏移';

  @override
  String uploadOffsetUncertain(int offset, int total) {
    return '服务端偏移: $offset/$total。发布结果仍未证实。';
  }

  @override
  String get uploadNoResource => '服务端未返回 tus 资源地址，本设备无法裁决此次上传。';

  @override
  String get adjudicateConfirm => '确认发布';

  @override
  String get adjudicateAbandon => '放弃发布';

  @override
  String get uploadSessionState => '会话状态';

  @override
  String get uploadPublishedPath => '发布路径';

  @override
  String downloadDone(String path) {
    return '已下载到 $path';
  }

  @override
  String get retainDone => '已加入离线保留';

  @override
  String get releaseDone => '已取消保留(仅删除本机副本)';

  @override
  String get unchangedDone => '与服务器一致,无需更新';

  @override
  String get detailTitle => '详情';

  @override
  String get sizeLabel => '大小';

  @override
  String get modTimeLabel => '修改时间';

  @override
  String get pathLabel => '路径';

  @override
  String get statusSection => '状态';

  @override
  String statusCollectedAt(String time) {
    return '采集于 $time';
  }

  @override
  String get statusMemLabel => '内存';

  @override
  String get statusTempLabel => '温度';

  @override
  String get statusRefresh => '刷新';

  @override
  String get sseConnected => '实时连接';

  @override
  String get sseConnecting => '连接中…';

  @override
  String get sseDisconnected => '实时连接已断开(可手动刷新)';

  @override
  String get sseIdle => '实时连接未启用';

  @override
  String get notificationsTitle => '通知';

  @override
  String get notificationsEmpty => '暂无通知。站内通知列表是唯一事实源,事件只触发刷新。';

  @override
  String get markRead => '标为已读';

  @override
  String unreadCount(int count) {
    return '$count 条未读';
  }

  @override
  String occurrencesLabel(int count) {
    return '合并 $count 次';
  }

  @override
  String get lastErrorLabel => '最后错误';

  @override
  String get taskCenterTitle => '任务中心';

  @override
  String get taskCenterEmpty => '暂无长任务。状态与取消结果按服务端回执呈现。';

  @override
  String get cancelOperation => '取消任务';

  @override
  String cancelConfirm(String uid) {
    return '请求取消任务 $uid?';
  }

  @override
  String cancelRequestSent(String state) {
    return '取消请求已送达;服务端回执状态:$state,终态以服务端为准。';
  }

  @override
  String get cancelUncertain => '取消结果未知(连接中断)。请刷新观察服务端状态,不要重复提交。';

  @override
  String progressLabel(int done, int total) {
    return '进度 $done/$total';
  }

  @override
  String get opErrorLabel => '错误';

  @override
  String get opKindLabel => '类型';

  @override
  String get opTargetLabel => '目标';

  @override
  String get opStateLabel => '状态';

  @override
  String get opStartedLabel => '开始';

  @override
  String get opFinishedLabel => '结束';

  @override
  String get backupTitle => '备份';

  @override
  String get backupEmpty => '暂无备份任务。';

  @override
  String get backupReadOnly =>
      '备份状态为只读展示;备份的创建与修改在 Web 端完成。长按任务可手动运行(admin;服务端角色门)。';

  @override
  String get backupEnabled => '已启用';

  @override
  String get backupDisabled => '已停用';

  @override
  String get scheduleLabel => '计划';

  @override
  String get retentionLabel => '保留';

  @override
  String get lastSlotLabel => '上次槽位';

  @override
  String get syncTitle => '同步';

  @override
  String get syncEmpty => '暂无同步任务。';

  @override
  String syncActiveRun(String state) {
    return '在途:$state';
  }

  @override
  String get syncNoRun => '无在途';

  @override
  String syncConflicts(int count) {
    return '未决冲突 $count';
  }

  @override
  String get pushDevicesTitle => '推送设备';

  @override
  String get pushDeviceRegisterAction => '登记本设备';

  @override
  String get pushDeviceDeregisterAction => '注销';

  @override
  String pushDeviceDeregisterConfirm(String label) {
    return '注销设备 $label?注销后该 NAS 不再向此设备推送通知。';
  }

  @override
  String get pushDevicesEmpty => '此 NAS 上没有登记的推送设备。';

  @override
  String get pushDeviceThisDevice => '本机';

  @override
  String get pushDeviceDefaultLabel => 'Naslo 移动设备';

  @override
  String get pushTokenUnavailable => '本机没有可用的推送令牌(需官方推送通道集成,见 README 真机腿)。';

  @override
  String get pushRegisteredDone => '已登记;服务端关联已确认。';

  @override
  String get pushRegisterUncertain => '登记结果未证实(列表未见新设备);请刷新后重试。';

  @override
  String get pushDeregisteredDone => '已注销;服务端关联已撤销。';

  @override
  String get pushDeregisterUncertain => '注销结果未证实(设备仍在列表中);本地记录已保留。';

  @override
  String get pushLogoutDeregisterPending => '推送注销未完成,该 NAS 的服务端关联可能仍在;下次登录可重试。';

  @override
  String get pendingTapNotListed => '通知已不在最新几页列表中(可能较旧)。';

  @override
  String get pendingTapInstanceGone => '通知指向的 NAS 已不存在,已忽略。';

  @override
  String get pushSensitiveFallbackTitle => 'Naslo 通知';

  @override
  String get pushSensitiveFallbackBody => '通知内容含受限信息,已隐藏;请打开应用查看。';

  @override
  String get contentSection => '内容';

  @override
  String get photosTitle => '照片';

  @override
  String get photosEmpty => '暂无照片。';

  @override
  String get detailType => '类型';

  @override
  String get detailFile => '文件';

  @override
  String get detailTakenAt => '拍摄时间';

  @override
  String get detailFileCreatedAt => '创建时间';

  @override
  String get detailDuration => '时长';

  @override
  String get detailPlace => '地点';

  @override
  String get detailFavorite => '收藏';

  @override
  String get detailTrashed => '回收站';

  @override
  String get detailArchived => '已归档';

  @override
  String get mediaTitle => '影音';

  @override
  String get mediaEmpty => '暂无媒体。';

  @override
  String get mediaSectionResume => '继续观看';

  @override
  String get mediaSectionLatest => '最新添加';

  @override
  String get mediaSectionLibraries => '媒体库';

  @override
  String get mediaEpisodesAction => '剧集';

  @override
  String get mediaPlayAction => '播放';

  @override
  String get mediaPlayed => '已播放';

  @override
  String get mediaSeries => '剧集';

  @override
  String mediaRuntimeTicks(String ticks) {
    return '时长(ticks): $ticks';
  }

  @override
  String mediaResumeAt(String ticks) {
    return '上次看到 $ticks';
  }

  @override
  String get mediaPlayerTitle => '播放';

  @override
  String get mediaPlayerUnbound =>
      '此构建未接入播放内核(真机腿);播放上报未发生,不伪装已播放。下方是服务端已出具的播放准备事实。';

  @override
  String get mediaPlanPlaySession => 'playSessionId';

  @override
  String get mediaPlanMethod => 'method';

  @override
  String get mediaPlanContainer => 'container';

  @override
  String get mediaPlanRuntime => 'runtimeTicks';

  @override
  String get mediaPlanStartAt => '起始位置(ticks)';

  @override
  String get photoBackupTitle => '照片备份';

  @override
  String get photoQueueEmpty => '队列为空;从相册选择照片加入备份队列。';

  @override
  String get photoAccessLabel => '照片权限';

  @override
  String get photoAccessGranted => '已授权';

  @override
  String get photoAccessLimited => '受限访问:只有系统允许的照片可备份。';

  @override
  String get photoAccessDenied => '照片权限被拒绝:请在系统设置中开启后再试。这里不会伪造访问。';

  @override
  String get photoAccessUnbound =>
      '本构建未绑定系统相册访问(真机腿);队列持久化与断点续传逻辑已就绪,选择照片需要平台绑定。';

  @override
  String get photoBackgroundLabel => '后台执行';

  @override
  String get photoBackgroundUnbound =>
      '本构建未绑定平台后台执行(Android 前台服务/WorkManager、iOS BGTask 为真机腿):仅前台运行时上传;应用退后台或进程被杀时,队列与进度锚持久保留,重开应用按服务端进度续传。不承诺无限后台执行。';

  @override
  String get photoBackgroundForegroundOnly =>
      '系统将本应用限制为前台执行:退后台后上传暂停,回到前台继续;队列与进度锚持久保留。不承诺无限后台执行。';

  @override
  String get photoBackgroundBudgeted =>
      '系统允许受限的后台执行(按系统配额/预算):预算用尽即暂停,续传按服务端进度;不承诺无限后台执行。';

  @override
  String get photoPowerLabel => '节电模式';

  @override
  String get photoPowerOn => '已开启:备份队列已暂停;关闭省电模式或接通电源后继续。';

  @override
  String get photoPowerOff => '未开启';

  @override
  String get photoPowerUnknown => '未知(平台缝未绑定;如实呈现,不伪造正常状态)';

  @override
  String get photoSelectAction => '从相册选择';

  @override
  String get photoSelectAlbumsTitle => '选择照片';

  @override
  String get photoAllPhotos => '全部照片';

  @override
  String get photoLoadMore => '加载更多';

  @override
  String get photoSizeUnknown => '大小未知';

  @override
  String get photoTargetDirLabel => '目标文件夹(NAS 上的路径)';

  @override
  String get photoEnqueueAction => '加入备份队列';

  @override
  String photoEnqueued(int count) {
    return '已加入备份队列 $count 项。';
  }

  @override
  String get photoQueueLabel => '备份队列(持久;进程被杀后恢复)';

  @override
  String get photoPauseAction => '暂停队列';

  @override
  String get photoStopAction => '停止备份';

  @override
  String get photoResumeAction => '继续队列';

  @override
  String get photoStatusQueued => '等待上传';

  @override
  String get photoStatusActive => '上传中';

  @override
  String get photoStatusCommitted => '已备份';

  @override
  String get photoStatusUncertain => '结果未证实';

  @override
  String get photoStatusFailed => '失败';

  @override
  String get photoAlreadyQueuedNote => '所选照片已在队列中,不会重复入队。';

  @override
  String get photoCommittedReselectNote => '所选照片已备份过:已备份的文件不会重复入队。';

  @override
  String get photoRetryAction => '重试';

  @override
  String get photoRemoveAction => '移除记录';

  @override
  String get photoRemoveConfirm => '移除该队列记录?只删除本机队列记录,不影响 NAS 上已备份的文件。';

  @override
  String get photoLocalAssetGone => '本机照片已不存在(本地事实;未上传任何字节)。';

  @override
  String get photoLocalAssetChanged => '本机照片内容已变化,与上传会话锚不符(未上传任何字节;请重试重新备份)。';

  @override
  String get photoLocalUnreadable => '本机照片无法读取。';

  @override
  String get photoLocalRootUnresolved => '该记录没有已解析的目标存储(旧版本排队);请移除后重新排队。';

  @override
  String get photoLocalTargetDirUnavailable =>
      '目标文件夹无法确保存在(创建或访问被拒);请检查存储位置后重试。';

  @override
  String get photoQueuePausedUser => '队列已暂停(用户暂停):当前会话保留在服务端 frontier。';

  @override
  String get photoQueuePausedPower => '队列已暂停(节电模式,系统如实状态)。';

  @override
  String get photoQueuePausedBackground =>
      '队列已暂停(应用退到后台):当前会话保留在服务端 frontier,回前台后续传。本构建不承诺后台无限执行。';

  @override
  String get photoLocalFailureLabel => '本地原因';

  @override
  String get retry => '重试';

  @override
  String get play => '播放';

  @override
  String get pause => '暂停';

  @override
  String get close => '关闭';

  @override
  String get mediaPlayerFinished => '播放结束';

  @override
  String get mediaPlayerReplay10 => '后退 10 秒';

  @override
  String get mediaPlayerForward10 => '前进 10 秒';

  @override
  String get mediaPlayerFullscreen => '全屏(横屏)';

  @override
  String get mediaPlayerExitFullscreen => '退出全屏';

  @override
  String get mediaTrackAction => '音轨/字幕';

  @override
  String get mediaTrackAudio => '音轨';

  @override
  String get mediaTrackSubtitle => '字幕';

  @override
  String get mediaTrackVersion => '版本';

  @override
  String get mediaTrackOff => '关';

  @override
  String get photosTabTimeline => '时间线';

  @override
  String get photosTabAlbums => '相簿';

  @override
  String get photosNoAlbums => '没有相簿。';

  @override
  String photosAlbumCount(int count) {
    return '$count 张照片';
  }

  @override
  String get photosAlbumShared => '已共享';

  @override
  String get photoSaveOriginal => '保存原图';

  @override
  String photoSavedOriginal(String name) {
    return '原图已保存到下载目录:$name';
  }

  @override
  String get photoTrashAction => '移到回收站';

  @override
  String get photoTrashConfirm => '把这张照片移到回收站?回收站中的照片可以恢复。';

  @override
  String get syncConflictsTitle => '同步冲突';

  @override
  String get syncNoConflicts => '没有未决冲突。';

  @override
  String get syncConflictSource => '源侧';

  @override
  String get syncConflictDest => '目标侧';

  @override
  String get syncConflictSideAbsent => '(该侧缺席)';

  @override
  String get syncConflictsReadOnlyNote =>
      '只读面:冲突事实逐字呈现;决议(移动基线)在服务端确认流中进行,本客户端不提供一键决议。';

  @override
  String get backupPointsTitle => '恢复点';

  @override
  String get backupNoPoints => '没有恢复点。';

  @override
  String get backupPointSlot => '槽位';

  @override
  String get backupPointManual => '手动运行';

  @override
  String get backupRestoreReadOnlyNote =>
      '只读面:恢复点事实逐字呈现;恢复(覆盖写)须经服务端预览与提交确认流,本客户端不提供一键恢复。';

  @override
  String get newFolder => '新建文件夹';

  @override
  String get newFolderAction => '创建文件夹';

  @override
  String get newFileAction => '创建文件';

  @override
  String get folderNameLabel => '文件夹名称';

  @override
  String get fileNameLabel => '文件名称';

  @override
  String get renameAction => '重命名';

  @override
  String get newNameLabel => '新名称';

  @override
  String get deleteAction => '删除';

  @override
  String deleteConfirmOne(Object name) {
    return '永久删除\"$name\"?此操作不可撤销。';
  }

  @override
  String deleteConfirmMany(Object count) {
    return '永久删除 $count 项?此操作不可撤销。';
  }

  @override
  String get writeCancel => '取消';

  @override
  String get writeSubmit => '确定';

  @override
  String writeDone(Object verb) {
    return '$verb完成。';
  }

  @override
  String writeRunning(Object verb) {
    return '$verb进行中…';
  }

  @override
  String writeAccepted(Object verb) {
    return '$verb已接纳;将在服务端继续。';
  }

  @override
  String get writeNeedsName => '请输入名称。';

  @override
  String get writeEmptyName => '名称不能为空。';

  @override
  String get syncPaused => '调度已暂停';

  @override
  String get syncControlRun => '立即运行';

  @override
  String get syncControlPause => '暂停调度';

  @override
  String get syncControlResume => '恢复调度';

  @override
  String get syncControlAccepted => '运行已接纳;请在任务中心观察结局';

  @override
  String get syncControlPaused => '调度已暂停(在途运行继续;手动运行仍可用)';

  @override
  String get syncControlResumed => '调度已恢复';

  @override
  String get backupControlRun => '立即运行';

  @override
  String get backupControlAccepted => '运行已接纳;请在任务中心观察结局';

  @override
  String get photoBackgroundArm => '后台继续上传';

  @override
  String get photoBackgroundArmed => '后台运行已启用:离开应用后由系统执行窗口继续传输。';

  @override
  String get photoBackgroundArmHint => '启用后,队列在系统允许的后台窗口内继续(不会无限期运行)。';

  @override
  String get integrationUnavailableTitle => '集成不可用';

  @override
  String integrationMissingBody(String backend) {
    return '本 NAS 未登记 $backend 集成,此库无可读内容。';
  }

  @override
  String integrationBlockedAxes(String axes) {
    return '部署报告未就绪的轴:$axes。';
  }

  @override
  String get integrationInstallInAdmin =>
      '请在 NAS 网页管理端(管理面)安装该集成。本应用只读内容,不安装应用。';

  @override
  String get integrationNoManagerPlane =>
      '本部署未接线管理面,网页管理端同样无法安装该集成——需在 NAS 主机上安装。';

  @override
  String get integrationCheckAgain => '重新检查';

  @override
  String get previewEditAction => '编辑';

  @override
  String get previewSaveAction => '保存';

  @override
  String get previewCancelEditAction => '取消编辑';

  @override
  String get previewUnsavedTitle => '未保存的修改';

  @override
  String get previewUnsavedMessage => '有未保存的修改,退出前请选择处理方式。';

  @override
  String get previewUnsavedSave => '保存';

  @override
  String get previewUnsavedDiscard => '放弃修改';

  @override
  String get previewUnsavedKeepEditing => '继续编辑';

  @override
  String get previewSaveDone => '已保存';

  @override
  String get previewSaveFailed => '保存失败,编辑内容已保留';

  @override
  String get previewConflictTitle => '文件已被其他端修改';

  @override
  String get previewConflictMessage => '远端文件在编辑期间发生了变化,直接保存会覆盖他人修改。';

  @override
  String get previewConflictReload => '加载远端最新版(丢弃本次编辑)';

  @override
  String get previewConflictKeepDraft => '保留本地草稿';

  @override
  String get previewDraftRestored => '已恢复上次未保存的草稿';

  @override
  String get previewReadOnlyBadge => '只读';

  @override
  String previewTruncatedBanner(Object sample) {
    return '文件较大,仅显示开头部分(约 $sample),可下载查看全文。';
  }

  @override
  String previewTooLargeToEdit(Object limit) {
    return '文件超过可在手机上编辑的大小上限($limit),已切换为只读。';
  }

  @override
  String get previewMarkdownRendered => '渲染';

  @override
  String get previewMarkdownSource => '源码';

  @override
  String get previewFindAction => '搜索';

  @override
  String get previewFindHint => '查找';

  @override
  String get previewReplaceHint => '替换';

  @override
  String get previewFindPrev => '上一个';

  @override
  String get previewFindNext => '下一个';

  @override
  String get previewFindClose => '关闭';

  @override
  String get previewFindReplaceAll => '全部替换';

  @override
  String previewFindMatchCount(Object count, Object index) {
    return '$index/$count';
  }

  @override
  String get previewImageFailed => '图片加载失败';

  @override
  String get previewImageUnsupported => '内容嗅探不支持按图片预览';

  @override
  String previewPdfPageLabel(Object page, Object total) {
    return '第 $page / $total 页';
  }

  @override
  String get previewPdfJumpTo => '跳转到页';

  @override
  String get previewPdfFailed => 'PDF 加载失败';

  @override
  String get previewPdfTooLarge => '文件超出预览大小预算,请下载后查看。';

  @override
  String get previewUnsupportedTitle => '无法预览';

  @override
  String get previewUnsupportedBody => '此文件类型没有内置预览。可以下载后用系统应用打开。';

  @override
  String get previewBinaryBody => '文件内容不是有效的 UTF-8 文本,无法作为文本预览或编辑。';

  @override
  String get previewOpenExternal => '用系统应用打开';

  @override
  String get previewExternalFailed => '无法调用系统应用打开';

  @override
  String get previewDownloadForOpen => '先下载到本机后才能用系统应用打开。';

  @override
  String get previewTextGoneBanner => '文件已不存在或无法访问,编辑内容仅存于本地草稿。';

  @override
  String get previewInfoSize => '大小';

  @override
  String get previewInfoModified => '修改时间';

  @override
  String get previewDraftBannerAction => '查看草稿';
}
