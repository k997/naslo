import 'dart:async';

import 'package:flutter/foundation.dart';
import 'package:flutter/widgets.dart';
import 'package:flutter_localizations/flutter_localizations.dart';
import 'package:intl/intl.dart' as intl;

import 'app_localizations_en.dart';
import 'app_localizations_zh.dart';

// ignore_for_file: type=lint

/// Callers can lookup localized strings with an instance of AppLocalizations
/// returned by `AppLocalizations.of(context)`.
///
/// Applications need to include `AppLocalizations.delegate()` in their app's
/// `localizationDelegates` list, and the locales they support in the app's
/// `supportedLocales` list. For example:
///
/// ```dart
/// import 'l10n/app_localizations.dart';
///
/// return MaterialApp(
///   localizationsDelegates: AppLocalizations.localizationsDelegates,
///   supportedLocales: AppLocalizations.supportedLocales,
///   home: MyApplicationHome(),
/// );
/// ```
///
/// ## Update pubspec.yaml
///
/// Please make sure to update your pubspec.yaml to include the following
/// packages:
///
/// ```yaml
/// dependencies:
///   # Internationalization support.
///   flutter_localizations:
///     sdk: flutter
///   intl: any # Use the pinned version from flutter_localizations
///
///   # Rest of dependencies
/// ```
///
/// ## iOS Applications
///
/// iOS applications define key application metadata, including supported
/// locales, in an Info.plist file that is built into the application bundle.
/// To configure the locales supported by your app, you’ll need to edit this
/// file.
///
/// First, open your project’s ios/Runner.xcworkspace Xcode workspace file.
/// Then, in the Project Navigator, open the Info.plist file under the Runner
/// project’s Runner folder.
///
/// Next, select the Information Property List item, select Add Item from the
/// Editor menu, then select Localizations from the pop-up menu.
///
/// Select and expand the newly-created Localizations item then, for each
/// locale your application supports, add a new item and select the locale
/// you wish to add from the pop-up menu in the Value field. This list should
/// be consistent with the languages listed in the AppLocalizations.supportedLocales
/// property.
abstract class AppLocalizations {
  AppLocalizations(String locale)
    : localeName = intl.Intl.canonicalizedLocale(locale.toString());

  final String localeName;

  static AppLocalizations? of(BuildContext context) {
    return Localizations.of<AppLocalizations>(context, AppLocalizations);
  }

  static const LocalizationsDelegate<AppLocalizations> delegate =
      _AppLocalizationsDelegate();

  /// A list of this localizations delegate along with the default localizations
  /// delegates.
  ///
  /// Returns a list of localizations delegates containing this delegate along with
  /// GlobalMaterialLocalizations.delegate, GlobalCupertinoLocalizations.delegate,
  /// and GlobalWidgetsLocalizations.delegate.
  ///
  /// Additional delegates can be added by appending to this list in
  /// MaterialApp. This list does not have to be used at all if a custom list
  /// of delegates is preferred or required.
  static const List<LocalizationsDelegate<dynamic>> localizationsDelegates =
      <LocalizationsDelegate<dynamic>>[
        delegate,
        GlobalMaterialLocalizations.delegate,
        GlobalCupertinoLocalizations.delegate,
        GlobalWidgetsLocalizations.delegate,
      ];

  /// A list of this localizations delegate's supported locales.
  static const List<Locale> supportedLocales = <Locale>[
    Locale('en'),
    Locale('zh'),
  ];

  /// No description provided for @cameraAction.
  ///
  /// In zh, this message translates to:
  /// **'拍照'**
  String get cameraAction;

  /// No description provided for @openFileAction.
  ///
  /// In zh, this message translates to:
  /// **'打开'**
  String get openFileAction;

  /// No description provided for @shareFileAction.
  ///
  /// In zh, this message translates to:
  /// **'分享'**
  String get shareFileAction;

  /// No description provided for @resumeUpload.
  ///
  /// In zh, this message translates to:
  /// **'继续上传'**
  String get resumeUpload;

  /// No description provided for @noSavedUploads.
  ///
  /// In zh, this message translates to:
  /// **'没有可恢复的上传'**
  String get noSavedUploads;

  /// No description provided for @uploadPaused.
  ///
  /// In zh, this message translates to:
  /// **'已暂停并保留服务端会话；继续上传以服务端进度为准。'**
  String get uploadPaused;

  /// No description provided for @pauseUpload.
  ///
  /// In zh, this message translates to:
  /// **'暂停并保留会话'**
  String get pauseUpload;

  /// No description provided for @appTitle.
  ///
  /// In zh, this message translates to:
  /// **'Naslo'**
  String get appTitle;

  /// No description provided for @nasListTitle.
  ///
  /// In zh, this message translates to:
  /// **'我的 NAS'**
  String get nasListTitle;

  /// No description provided for @addNas.
  ///
  /// In zh, this message translates to:
  /// **'添加 NAS'**
  String get addNas;

  /// No description provided for @addNasName.
  ///
  /// In zh, this message translates to:
  /// **'名称'**
  String get addNasName;

  /// No description provided for @addNasUrl.
  ///
  /// In zh, this message translates to:
  /// **'地址(如 http://192.168.1.10:8090)'**
  String get addNasUrl;

  /// No description provided for @invalidUrl.
  ///
  /// In zh, this message translates to:
  /// **'地址无效'**
  String get invalidUrl;

  /// No description provided for @scanLan.
  ///
  /// In zh, this message translates to:
  /// **'扫描局域网'**
  String get scanLan;

  /// No description provided for @scanning.
  ///
  /// In zh, this message translates to:
  /// **'扫描中…'**
  String get scanning;

  /// No description provided for @lanScanHint.
  ///
  /// In zh, this message translates to:
  /// **'扫描结果只是候选地址，不建立信任；请确认设备身份后再添加。'**
  String get lanScanHint;

  /// No description provided for @removeNas.
  ///
  /// In zh, this message translates to:
  /// **'移除此 NAS'**
  String get removeNas;

  /// No description provided for @removeNasConfirm.
  ///
  /// In zh, this message translates to:
  /// **'移除 {name}？将登出并清除本机会话数据。'**
  String removeNasConfirm(String name);

  /// No description provided for @cancel.
  ///
  /// In zh, this message translates to:
  /// **'取消'**
  String get cancel;

  /// No description provided for @confirm.
  ///
  /// In zh, this message translates to:
  /// **'确认'**
  String get confirm;

  /// No description provided for @loginTitle.
  ///
  /// In zh, this message translates to:
  /// **'登录 {name}'**
  String loginTitle(String name);

  /// No description provided for @loginName.
  ///
  /// In zh, this message translates to:
  /// **'登录名'**
  String get loginName;

  /// No description provided for @password.
  ///
  /// In zh, this message translates to:
  /// **'密码'**
  String get password;

  /// No description provided for @totpCode.
  ///
  /// In zh, this message translates to:
  /// **'两步验证码(6 位)'**
  String get totpCode;

  /// No description provided for @signIn.
  ///
  /// In zh, this message translates to:
  /// **'登录'**
  String get signIn;

  /// No description provided for @signingIn.
  ///
  /// In zh, this message translates to:
  /// **'登录中…'**
  String get signingIn;

  /// No description provided for @loginFailed.
  ///
  /// In zh, this message translates to:
  /// **'登录被拒绝'**
  String get loginFailed;

  /// No description provided for @homeTitle.
  ///
  /// In zh, this message translates to:
  /// **'概览'**
  String get homeTitle;

  /// No description provided for @mineTitle.
  ///
  /// In zh, this message translates to:
  /// **'我的'**
  String get mineTitle;

  /// No description provided for @manageNas.
  ///
  /// In zh, this message translates to:
  /// **'管理 NAS'**
  String get manageNas;

  /// No description provided for @manageSection.
  ///
  /// In zh, this message translates to:
  /// **'管理'**
  String get manageSection;

  /// No description provided for @sessionsAction.
  ///
  /// In zh, this message translates to:
  /// **'会话管理'**
  String get sessionsAction;

  /// No description provided for @logout.
  ///
  /// In zh, this message translates to:
  /// **'登出'**
  String get logout;

  /// No description provided for @loggedOut.
  ///
  /// In zh, this message translates to:
  /// **'已登出'**
  String get loggedOut;

  /// No description provided for @userLabel.
  ///
  /// In zh, this message translates to:
  /// **'用户'**
  String get userLabel;

  /// No description provided for @sessionExpiresLabel.
  ///
  /// In zh, this message translates to:
  /// **'会话到期'**
  String get sessionExpiresLabel;

  /// No description provided for @sessionsTitle.
  ///
  /// In zh, this message translates to:
  /// **'登录会话'**
  String get sessionsTitle;

  /// No description provided for @sessionsSubtitle.
  ///
  /// In zh, this message translates to:
  /// **'id 是会话令牌哈希的前 12 位十六进制；撤销当前会话即登出。'**
  String get sessionsSubtitle;

  /// No description provided for @sessionCurrent.
  ///
  /// In zh, this message translates to:
  /// **'当前'**
  String get sessionCurrent;

  /// No description provided for @revoke.
  ///
  /// In zh, this message translates to:
  /// **'撤销'**
  String get revoke;

  /// No description provided for @revoked.
  ///
  /// In zh, this message translates to:
  /// **'已撤销'**
  String get revoked;

  /// No description provided for @issuedAtLabel.
  ///
  /// In zh, this message translates to:
  /// **'签发'**
  String get issuedAtLabel;

  /// No description provided for @idleExpiresLabel.
  ///
  /// In zh, this message translates to:
  /// **'空闲到期'**
  String get idleExpiresLabel;

  /// No description provided for @absoluteExpiresLabel.
  ///
  /// In zh, this message translates to:
  /// **'绝对到期'**
  String get absoluteExpiresLabel;

  /// No description provided for @retryAfter.
  ///
  /// In zh, this message translates to:
  /// **'尝试过于频繁，请 {seconds} 秒后重试。'**
  String retryAfter(int seconds);

  /// No description provided for @connectionFailed.
  ///
  /// In zh, this message translates to:
  /// **'无法连接服务器'**
  String get connectionFailed;

  /// No description provided for @loading.
  ///
  /// In zh, this message translates to:
  /// **'加载中…'**
  String get loading;

  /// No description provided for @empty.
  ///
  /// In zh, this message translates to:
  /// **'暂无内容'**
  String get empty;

  /// No description provided for @biometricUnlockReason.
  ///
  /// In zh, this message translates to:
  /// **'解锁本机保存的 NAS 会话'**
  String get biometricUnlockReason;

  /// No description provided for @filesTitle.
  ///
  /// In zh, this message translates to:
  /// **'文件'**
  String get filesTitle;

  /// No description provided for @filesAction.
  ///
  /// In zh, this message translates to:
  /// **'文件'**
  String get filesAction;

  /// No description provided for @filesNoRoots.
  ///
  /// In zh, this message translates to:
  /// **'当前账户没有任何可用存储(服务端如实空态)'**
  String get filesNoRoots;

  /// No description provided for @filesChooseRoot.
  ///
  /// In zh, this message translates to:
  /// **'选择存储位置'**
  String get filesChooseRoot;

  /// No description provided for @loadMore.
  ///
  /// In zh, this message translates to:
  /// **'加载更多'**
  String get loadMore;

  /// No description provided for @listingComplete.
  ///
  /// In zh, this message translates to:
  /// **'已列完整目录'**
  String get listingComplete;

  /// No description provided for @retryAction.
  ///
  /// In zh, this message translates to:
  /// **'重试'**
  String get retryAction;

  /// No description provided for @errorPrefix.
  ///
  /// In zh, this message translates to:
  /// **'服务器拒绝'**
  String get errorPrefix;

  /// No description provided for @storageUnavailable.
  ///
  /// In zh, this message translates to:
  /// **'无法访问本机存储'**
  String get storageUnavailable;

  /// No description provided for @offlineBanner.
  ///
  /// In zh, this message translates to:
  /// **'离线缓存(采集于 {time});内容可能已过期,操作需联网。'**
  String offlineBanner(String time);

  /// No description provided for @uploadAction.
  ///
  /// In zh, this message translates to:
  /// **'上传'**
  String get uploadAction;

  /// No description provided for @downloadAction.
  ///
  /// In zh, this message translates to:
  /// **'下载'**
  String get downloadAction;

  /// No description provided for @retainAction.
  ///
  /// In zh, this message translates to:
  /// **'离线保留'**
  String get retainAction;

  /// No description provided for @releaseAction.
  ///
  /// In zh, this message translates to:
  /// **'取消保留'**
  String get releaseAction;

  /// No description provided for @replaceCopyAction.
  ///
  /// In zh, this message translates to:
  /// **'用服务器版本替换本地副本'**
  String get replaceCopyAction;

  /// No description provided for @keepCopyAction.
  ///
  /// In zh, this message translates to:
  /// **'保留本地副本'**
  String get keepCopyAction;

  /// No description provided for @refreshEntryAction.
  ///
  /// In zh, this message translates to:
  /// **'检查更新'**
  String get refreshEntryAction;

  /// No description provided for @offlineTitle.
  ///
  /// In zh, this message translates to:
  /// **'离线'**
  String get offlineTitle;

  /// No description provided for @offlineFilesSection.
  ///
  /// In zh, this message translates to:
  /// **'离线保留的文件'**
  String get offlineFilesSection;

  /// No description provided for @offlineEmpty.
  ///
  /// In zh, this message translates to:
  /// **'尚无离线保留的文件。在文件详情里选择「离线保留」后,内容可离线查看。'**
  String get offlineEmpty;

  /// No description provided for @offlineCachedDirs.
  ///
  /// In zh, this message translates to:
  /// **'已缓存的目录快照'**
  String get offlineCachedDirs;

  /// No description provided for @driftBadge.
  ///
  /// In zh, this message translates to:
  /// **'服务器上已变化'**
  String get driftBadge;

  /// No description provided for @unchangedBadge.
  ///
  /// In zh, this message translates to:
  /// **'与服务器一致'**
  String get unchangedBadge;

  /// No description provided for @retainedBadge.
  ///
  /// In zh, this message translates to:
  /// **'可离线看'**
  String get retainedBadge;

  /// No description provided for @localCopyLabel.
  ///
  /// In zh, this message translates to:
  /// **'本地副本'**
  String get localCopyLabel;

  /// No description provided for @fileGoneFromServer.
  ///
  /// In zh, this message translates to:
  /// **'服务器上已不存在该文件'**
  String get fileGoneFromServer;

  /// No description provided for @transfersTitle.
  ///
  /// In zh, this message translates to:
  /// **'传输'**
  String get transfersTitle;

  /// No description provided for @transferDownload.
  ///
  /// In zh, this message translates to:
  /// **'下载'**
  String get transferDownload;

  /// No description provided for @transferUpload.
  ///
  /// In zh, this message translates to:
  /// **'上传'**
  String get transferUpload;

  /// No description provided for @transferStateActive.
  ///
  /// In zh, this message translates to:
  /// **'进行中'**
  String get transferStateActive;

  /// No description provided for @transferStateCommitted.
  ///
  /// In zh, this message translates to:
  /// **'已完成'**
  String get transferStateCommitted;

  /// No description provided for @transferStateFailed.
  ///
  /// In zh, this message translates to:
  /// **'失败'**
  String get transferStateFailed;

  /// No description provided for @transferStateUncertain.
  ///
  /// In zh, this message translates to:
  /// **'结果未证实'**
  String get transferStateUncertain;

  /// No description provided for @uploadTitle.
  ///
  /// In zh, this message translates to:
  /// **'上传到 {dir}'**
  String uploadTitle(String dir);

  /// No description provided for @confirmUpload.
  ///
  /// In zh, this message translates to:
  /// **'开始上传'**
  String get confirmUpload;

  /// No description provided for @stopAction.
  ///
  /// In zh, this message translates to:
  /// **'停止'**
  String get stopAction;

  /// No description provided for @uploadStopped.
  ///
  /// In zh, this message translates to:
  /// **'已停止'**
  String get uploadStopped;

  /// No description provided for @uploadInvalidFile.
  ///
  /// In zh, this message translates to:
  /// **'文件名不合法'**
  String get uploadInvalidFile;

  /// No description provided for @uploadUncertainTitle.
  ///
  /// In zh, this message translates to:
  /// **'发布结果未证实'**
  String get uploadUncertainTitle;

  /// No description provided for @uploadUncertainBody.
  ///
  /// In zh, this message translates to:
  /// **'最终上传偏移无法证明发布是否完成。请在下方明确选择结果。'**
  String get uploadUncertainBody;

  /// No description provided for @uploadCheckState.
  ///
  /// In zh, this message translates to:
  /// **'查看服务端偏移'**
  String get uploadCheckState;

  /// No description provided for @uploadOffsetUncertain.
  ///
  /// In zh, this message translates to:
  /// **'服务端偏移: {offset}/{total}。发布结果仍未证实。'**
  String uploadOffsetUncertain(int offset, int total);

  /// No description provided for @uploadNoResource.
  ///
  /// In zh, this message translates to:
  /// **'服务端未返回 tus 资源地址，本设备无法裁决此次上传。'**
  String get uploadNoResource;

  /// No description provided for @adjudicateConfirm.
  ///
  /// In zh, this message translates to:
  /// **'确认发布'**
  String get adjudicateConfirm;

  /// No description provided for @adjudicateAbandon.
  ///
  /// In zh, this message translates to:
  /// **'放弃发布'**
  String get adjudicateAbandon;

  /// No description provided for @uploadSessionState.
  ///
  /// In zh, this message translates to:
  /// **'会话状态'**
  String get uploadSessionState;

  /// No description provided for @uploadPublishedPath.
  ///
  /// In zh, this message translates to:
  /// **'发布路径'**
  String get uploadPublishedPath;

  /// No description provided for @downloadDone.
  ///
  /// In zh, this message translates to:
  /// **'已下载到 {path}'**
  String downloadDone(String path);

  /// No description provided for @retainDone.
  ///
  /// In zh, this message translates to:
  /// **'已加入离线保留'**
  String get retainDone;

  /// No description provided for @releaseDone.
  ///
  /// In zh, this message translates to:
  /// **'已取消保留(仅删除本机副本)'**
  String get releaseDone;

  /// No description provided for @unchangedDone.
  ///
  /// In zh, this message translates to:
  /// **'与服务器一致,无需更新'**
  String get unchangedDone;

  /// No description provided for @detailTitle.
  ///
  /// In zh, this message translates to:
  /// **'详情'**
  String get detailTitle;

  /// No description provided for @sizeLabel.
  ///
  /// In zh, this message translates to:
  /// **'大小'**
  String get sizeLabel;

  /// No description provided for @modTimeLabel.
  ///
  /// In zh, this message translates to:
  /// **'修改时间'**
  String get modTimeLabel;

  /// No description provided for @pathLabel.
  ///
  /// In zh, this message translates to:
  /// **'路径'**
  String get pathLabel;

  /// No description provided for @statusSection.
  ///
  /// In zh, this message translates to:
  /// **'状态'**
  String get statusSection;

  /// No description provided for @statusCollectedAt.
  ///
  /// In zh, this message translates to:
  /// **'采集于 {time}'**
  String statusCollectedAt(String time);

  /// No description provided for @statusMemLabel.
  ///
  /// In zh, this message translates to:
  /// **'内存'**
  String get statusMemLabel;

  /// No description provided for @statusTempLabel.
  ///
  /// In zh, this message translates to:
  /// **'温度'**
  String get statusTempLabel;

  /// No description provided for @statusRefresh.
  ///
  /// In zh, this message translates to:
  /// **'刷新'**
  String get statusRefresh;

  /// No description provided for @sseConnected.
  ///
  /// In zh, this message translates to:
  /// **'实时连接'**
  String get sseConnected;

  /// No description provided for @sseConnecting.
  ///
  /// In zh, this message translates to:
  /// **'连接中…'**
  String get sseConnecting;

  /// No description provided for @sseDisconnected.
  ///
  /// In zh, this message translates to:
  /// **'实时连接已断开(可手动刷新)'**
  String get sseDisconnected;

  /// No description provided for @sseIdle.
  ///
  /// In zh, this message translates to:
  /// **'实时连接未启用'**
  String get sseIdle;

  /// No description provided for @notificationsTitle.
  ///
  /// In zh, this message translates to:
  /// **'通知'**
  String get notificationsTitle;

  /// No description provided for @notificationsEmpty.
  ///
  /// In zh, this message translates to:
  /// **'暂无通知。站内通知列表是唯一事实源,事件只触发刷新。'**
  String get notificationsEmpty;

  /// No description provided for @markRead.
  ///
  /// In zh, this message translates to:
  /// **'标为已读'**
  String get markRead;

  /// No description provided for @unreadCount.
  ///
  /// In zh, this message translates to:
  /// **'{count} 条未读'**
  String unreadCount(int count);

  /// No description provided for @occurrencesLabel.
  ///
  /// In zh, this message translates to:
  /// **'合并 {count} 次'**
  String occurrencesLabel(int count);

  /// No description provided for @lastErrorLabel.
  ///
  /// In zh, this message translates to:
  /// **'最后错误'**
  String get lastErrorLabel;

  /// No description provided for @taskCenterTitle.
  ///
  /// In zh, this message translates to:
  /// **'任务中心'**
  String get taskCenterTitle;

  /// No description provided for @taskCenterEmpty.
  ///
  /// In zh, this message translates to:
  /// **'暂无长任务。状态与取消结果按服务端回执呈现。'**
  String get taskCenterEmpty;

  /// No description provided for @cancelOperation.
  ///
  /// In zh, this message translates to:
  /// **'取消任务'**
  String get cancelOperation;

  /// No description provided for @cancelConfirm.
  ///
  /// In zh, this message translates to:
  /// **'请求取消任务 {uid}?'**
  String cancelConfirm(String uid);

  /// No description provided for @cancelRequestSent.
  ///
  /// In zh, this message translates to:
  /// **'取消请求已送达;服务端回执状态:{state},终态以服务端为准。'**
  String cancelRequestSent(String state);

  /// No description provided for @cancelUncertain.
  ///
  /// In zh, this message translates to:
  /// **'取消结果未知(连接中断)。请刷新观察服务端状态,不要重复提交。'**
  String get cancelUncertain;

  /// No description provided for @progressLabel.
  ///
  /// In zh, this message translates to:
  /// **'进度 {done}/{total}'**
  String progressLabel(int done, int total);

  /// No description provided for @opErrorLabel.
  ///
  /// In zh, this message translates to:
  /// **'错误'**
  String get opErrorLabel;

  /// No description provided for @opKindLabel.
  ///
  /// In zh, this message translates to:
  /// **'类型'**
  String get opKindLabel;

  /// No description provided for @opTargetLabel.
  ///
  /// In zh, this message translates to:
  /// **'目标'**
  String get opTargetLabel;

  /// No description provided for @opStateLabel.
  ///
  /// In zh, this message translates to:
  /// **'状态'**
  String get opStateLabel;

  /// No description provided for @opStartedLabel.
  ///
  /// In zh, this message translates to:
  /// **'开始'**
  String get opStartedLabel;

  /// No description provided for @opFinishedLabel.
  ///
  /// In zh, this message translates to:
  /// **'结束'**
  String get opFinishedLabel;

  /// No description provided for @backupTitle.
  ///
  /// In zh, this message translates to:
  /// **'备份'**
  String get backupTitle;

  /// No description provided for @backupEmpty.
  ///
  /// In zh, this message translates to:
  /// **'暂无备份任务。'**
  String get backupEmpty;

  /// No description provided for @backupReadOnly.
  ///
  /// In zh, this message translates to:
  /// **'备份状态为只读展示;备份的创建与修改在 Web 端完成。长按任务可手动运行(admin;服务端角色门)。'**
  String get backupReadOnly;

  /// No description provided for @backupEnabled.
  ///
  /// In zh, this message translates to:
  /// **'已启用'**
  String get backupEnabled;

  /// No description provided for @backupDisabled.
  ///
  /// In zh, this message translates to:
  /// **'已停用'**
  String get backupDisabled;

  /// No description provided for @scheduleLabel.
  ///
  /// In zh, this message translates to:
  /// **'计划'**
  String get scheduleLabel;

  /// No description provided for @retentionLabel.
  ///
  /// In zh, this message translates to:
  /// **'保留'**
  String get retentionLabel;

  /// No description provided for @lastSlotLabel.
  ///
  /// In zh, this message translates to:
  /// **'上次槽位'**
  String get lastSlotLabel;

  /// No description provided for @syncTitle.
  ///
  /// In zh, this message translates to:
  /// **'同步'**
  String get syncTitle;

  /// No description provided for @syncEmpty.
  ///
  /// In zh, this message translates to:
  /// **'暂无同步任务。'**
  String get syncEmpty;

  /// No description provided for @syncActiveRun.
  ///
  /// In zh, this message translates to:
  /// **'在途:{state}'**
  String syncActiveRun(String state);

  /// No description provided for @syncNoRun.
  ///
  /// In zh, this message translates to:
  /// **'无在途'**
  String get syncNoRun;

  /// No description provided for @syncConflicts.
  ///
  /// In zh, this message translates to:
  /// **'未决冲突 {count}'**
  String syncConflicts(int count);

  /// No description provided for @pushDevicesTitle.
  ///
  /// In zh, this message translates to:
  /// **'推送设备'**
  String get pushDevicesTitle;

  /// No description provided for @pushDeviceRegisterAction.
  ///
  /// In zh, this message translates to:
  /// **'登记本设备'**
  String get pushDeviceRegisterAction;

  /// No description provided for @pushDeviceDeregisterAction.
  ///
  /// In zh, this message translates to:
  /// **'注销'**
  String get pushDeviceDeregisterAction;

  /// No description provided for @pushDeviceDeregisterConfirm.
  ///
  /// In zh, this message translates to:
  /// **'注销设备 {label}?注销后该 NAS 不再向此设备推送通知。'**
  String pushDeviceDeregisterConfirm(String label);

  /// No description provided for @pushDevicesEmpty.
  ///
  /// In zh, this message translates to:
  /// **'此 NAS 上没有登记的推送设备。'**
  String get pushDevicesEmpty;

  /// No description provided for @pushDeviceThisDevice.
  ///
  /// In zh, this message translates to:
  /// **'本机'**
  String get pushDeviceThisDevice;

  /// No description provided for @pushDeviceDefaultLabel.
  ///
  /// In zh, this message translates to:
  /// **'Naslo 移动设备'**
  String get pushDeviceDefaultLabel;

  /// No description provided for @pushTokenUnavailable.
  ///
  /// In zh, this message translates to:
  /// **'本机没有可用的推送令牌(需官方推送通道集成,见 README 真机腿)。'**
  String get pushTokenUnavailable;

  /// No description provided for @pushRegisteredDone.
  ///
  /// In zh, this message translates to:
  /// **'已登记;服务端关联已确认。'**
  String get pushRegisteredDone;

  /// No description provided for @pushRegisterUncertain.
  ///
  /// In zh, this message translates to:
  /// **'登记结果未证实(列表未见新设备);请刷新后重试。'**
  String get pushRegisterUncertain;

  /// No description provided for @pushDeregisteredDone.
  ///
  /// In zh, this message translates to:
  /// **'已注销;服务端关联已撤销。'**
  String get pushDeregisteredDone;

  /// No description provided for @pushDeregisterUncertain.
  ///
  /// In zh, this message translates to:
  /// **'注销结果未证实(设备仍在列表中);本地记录已保留。'**
  String get pushDeregisterUncertain;

  /// No description provided for @pushLogoutDeregisterPending.
  ///
  /// In zh, this message translates to:
  /// **'推送注销未完成,该 NAS 的服务端关联可能仍在;下次登录可重试。'**
  String get pushLogoutDeregisterPending;

  /// No description provided for @pendingTapNotListed.
  ///
  /// In zh, this message translates to:
  /// **'通知已不在最新几页列表中(可能较旧)。'**
  String get pendingTapNotListed;

  /// No description provided for @pendingTapInstanceGone.
  ///
  /// In zh, this message translates to:
  /// **'通知指向的 NAS 已不存在,已忽略。'**
  String get pendingTapInstanceGone;

  /// No description provided for @pushSensitiveFallbackTitle.
  ///
  /// In zh, this message translates to:
  /// **'Naslo 通知'**
  String get pushSensitiveFallbackTitle;

  /// No description provided for @pushSensitiveFallbackBody.
  ///
  /// In zh, this message translates to:
  /// **'通知内容含受限信息,已隐藏;请打开应用查看。'**
  String get pushSensitiveFallbackBody;

  /// No description provided for @contentSection.
  ///
  /// In zh, this message translates to:
  /// **'内容'**
  String get contentSection;

  /// No description provided for @photosTitle.
  ///
  /// In zh, this message translates to:
  /// **'照片'**
  String get photosTitle;

  /// No description provided for @photosEmpty.
  ///
  /// In zh, this message translates to:
  /// **'暂无照片。'**
  String get photosEmpty;

  /// No description provided for @detailType.
  ///
  /// In zh, this message translates to:
  /// **'类型'**
  String get detailType;

  /// No description provided for @detailFile.
  ///
  /// In zh, this message translates to:
  /// **'文件'**
  String get detailFile;

  /// No description provided for @detailTakenAt.
  ///
  /// In zh, this message translates to:
  /// **'拍摄时间'**
  String get detailTakenAt;

  /// No description provided for @detailFileCreatedAt.
  ///
  /// In zh, this message translates to:
  /// **'创建时间'**
  String get detailFileCreatedAt;

  /// No description provided for @detailDuration.
  ///
  /// In zh, this message translates to:
  /// **'时长'**
  String get detailDuration;

  /// No description provided for @detailPlace.
  ///
  /// In zh, this message translates to:
  /// **'地点'**
  String get detailPlace;

  /// No description provided for @detailFavorite.
  ///
  /// In zh, this message translates to:
  /// **'收藏'**
  String get detailFavorite;

  /// No description provided for @detailTrashed.
  ///
  /// In zh, this message translates to:
  /// **'回收站'**
  String get detailTrashed;

  /// No description provided for @detailArchived.
  ///
  /// In zh, this message translates to:
  /// **'已归档'**
  String get detailArchived;

  /// No description provided for @mediaTitle.
  ///
  /// In zh, this message translates to:
  /// **'影音'**
  String get mediaTitle;

  /// No description provided for @mediaEmpty.
  ///
  /// In zh, this message translates to:
  /// **'暂无媒体。'**
  String get mediaEmpty;

  /// No description provided for @mediaSectionResume.
  ///
  /// In zh, this message translates to:
  /// **'继续观看'**
  String get mediaSectionResume;

  /// No description provided for @mediaSectionLatest.
  ///
  /// In zh, this message translates to:
  /// **'最新添加'**
  String get mediaSectionLatest;

  /// No description provided for @mediaSectionLibraries.
  ///
  /// In zh, this message translates to:
  /// **'媒体库'**
  String get mediaSectionLibraries;

  /// No description provided for @mediaEpisodesAction.
  ///
  /// In zh, this message translates to:
  /// **'剧集'**
  String get mediaEpisodesAction;

  /// No description provided for @mediaPlayAction.
  ///
  /// In zh, this message translates to:
  /// **'播放'**
  String get mediaPlayAction;

  /// No description provided for @mediaPlayed.
  ///
  /// In zh, this message translates to:
  /// **'已播放'**
  String get mediaPlayed;

  /// No description provided for @mediaSeries.
  ///
  /// In zh, this message translates to:
  /// **'剧集'**
  String get mediaSeries;

  /// No description provided for @mediaRuntimeTicks.
  ///
  /// In zh, this message translates to:
  /// **'时长(ticks): {ticks}'**
  String mediaRuntimeTicks(String ticks);

  /// No description provided for @mediaResumeAt.
  ///
  /// In zh, this message translates to:
  /// **'上次看到 {ticks}'**
  String mediaResumeAt(String ticks);

  /// No description provided for @mediaPlayerTitle.
  ///
  /// In zh, this message translates to:
  /// **'播放'**
  String get mediaPlayerTitle;

  /// No description provided for @mediaPlayerUnbound.
  ///
  /// In zh, this message translates to:
  /// **'此构建未接入播放内核(真机腿);播放上报未发生,不伪装已播放。下方是服务端已出具的播放准备事实。'**
  String get mediaPlayerUnbound;

  /// No description provided for @mediaPlanPlaySession.
  ///
  /// In zh, this message translates to:
  /// **'playSessionId'**
  String get mediaPlanPlaySession;

  /// No description provided for @mediaPlanMethod.
  ///
  /// In zh, this message translates to:
  /// **'method'**
  String get mediaPlanMethod;

  /// No description provided for @mediaPlanContainer.
  ///
  /// In zh, this message translates to:
  /// **'container'**
  String get mediaPlanContainer;

  /// No description provided for @mediaPlanRuntime.
  ///
  /// In zh, this message translates to:
  /// **'runtimeTicks'**
  String get mediaPlanRuntime;

  /// No description provided for @mediaPlanStartAt.
  ///
  /// In zh, this message translates to:
  /// **'起始位置(ticks)'**
  String get mediaPlanStartAt;

  /// No description provided for @photoBackupTitle.
  ///
  /// In zh, this message translates to:
  /// **'照片备份'**
  String get photoBackupTitle;

  /// No description provided for @photoQueueEmpty.
  ///
  /// In zh, this message translates to:
  /// **'队列为空;从相册选择照片加入备份队列。'**
  String get photoQueueEmpty;

  /// No description provided for @photoAccessLabel.
  ///
  /// In zh, this message translates to:
  /// **'照片权限'**
  String get photoAccessLabel;

  /// No description provided for @photoAccessGranted.
  ///
  /// In zh, this message translates to:
  /// **'已授权'**
  String get photoAccessGranted;

  /// No description provided for @photoAccessLimited.
  ///
  /// In zh, this message translates to:
  /// **'受限访问:只有系统允许的照片可备份。'**
  String get photoAccessLimited;

  /// No description provided for @photoAccessDenied.
  ///
  /// In zh, this message translates to:
  /// **'照片权限被拒绝:请在系统设置中开启后再试。这里不会伪造访问。'**
  String get photoAccessDenied;

  /// No description provided for @photoAccessUnbound.
  ///
  /// In zh, this message translates to:
  /// **'本构建未绑定系统相册访问(真机腿);队列持久化与断点续传逻辑已就绪,选择照片需要平台绑定。'**
  String get photoAccessUnbound;

  /// No description provided for @photoBackgroundLabel.
  ///
  /// In zh, this message translates to:
  /// **'后台执行'**
  String get photoBackgroundLabel;

  /// No description provided for @photoBackgroundUnbound.
  ///
  /// In zh, this message translates to:
  /// **'本构建未绑定平台后台执行(Android 前台服务/WorkManager、iOS BGTask 为真机腿):仅前台运行时上传;应用退后台或进程被杀时,队列与进度锚持久保留,重开应用按服务端进度续传。不承诺无限后台执行。'**
  String get photoBackgroundUnbound;

  /// No description provided for @photoBackgroundForegroundOnly.
  ///
  /// In zh, this message translates to:
  /// **'系统将本应用限制为前台执行:退后台后上传暂停,回到前台继续;队列与进度锚持久保留。不承诺无限后台执行。'**
  String get photoBackgroundForegroundOnly;

  /// No description provided for @photoBackgroundBudgeted.
  ///
  /// In zh, this message translates to:
  /// **'系统允许受限的后台执行(按系统配额/预算):预算用尽即暂停,续传按服务端进度;不承诺无限后台执行。'**
  String get photoBackgroundBudgeted;

  /// No description provided for @photoPowerLabel.
  ///
  /// In zh, this message translates to:
  /// **'节电模式'**
  String get photoPowerLabel;

  /// No description provided for @photoPowerOn.
  ///
  /// In zh, this message translates to:
  /// **'已开启:备份队列已暂停;关闭省电模式或接通电源后继续。'**
  String get photoPowerOn;

  /// No description provided for @photoPowerOff.
  ///
  /// In zh, this message translates to:
  /// **'未开启'**
  String get photoPowerOff;

  /// No description provided for @photoPowerUnknown.
  ///
  /// In zh, this message translates to:
  /// **'未知(平台缝未绑定;如实呈现,不伪造正常状态)'**
  String get photoPowerUnknown;

  /// No description provided for @photoSelectAction.
  ///
  /// In zh, this message translates to:
  /// **'从相册选择'**
  String get photoSelectAction;

  /// No description provided for @photoSelectAlbumsTitle.
  ///
  /// In zh, this message translates to:
  /// **'选择照片'**
  String get photoSelectAlbumsTitle;

  /// No description provided for @photoAllPhotos.
  ///
  /// In zh, this message translates to:
  /// **'全部照片'**
  String get photoAllPhotos;

  /// No description provided for @photoLoadMore.
  ///
  /// In zh, this message translates to:
  /// **'加载更多'**
  String get photoLoadMore;

  /// No description provided for @photoSizeUnknown.
  ///
  /// In zh, this message translates to:
  /// **'大小未知'**
  String get photoSizeUnknown;

  /// No description provided for @photoTargetDirLabel.
  ///
  /// In zh, this message translates to:
  /// **'目标文件夹(NAS 上的路径)'**
  String get photoTargetDirLabel;

  /// No description provided for @photoEnqueueAction.
  ///
  /// In zh, this message translates to:
  /// **'加入备份队列'**
  String get photoEnqueueAction;

  /// No description provided for @photoEnqueued.
  ///
  /// In zh, this message translates to:
  /// **'已加入备份队列 {count} 项。'**
  String photoEnqueued(int count);

  /// No description provided for @photoQueueLabel.
  ///
  /// In zh, this message translates to:
  /// **'备份队列(持久;进程被杀后恢复)'**
  String get photoQueueLabel;

  /// No description provided for @photoPauseAction.
  ///
  /// In zh, this message translates to:
  /// **'暂停队列'**
  String get photoPauseAction;

  /// No description provided for @photoStopAction.
  ///
  /// In zh, this message translates to:
  /// **'停止备份'**
  String get photoStopAction;

  /// No description provided for @photoResumeAction.
  ///
  /// In zh, this message translates to:
  /// **'继续队列'**
  String get photoResumeAction;

  /// No description provided for @photoStatusQueued.
  ///
  /// In zh, this message translates to:
  /// **'等待上传'**
  String get photoStatusQueued;

  /// No description provided for @photoStatusActive.
  ///
  /// In zh, this message translates to:
  /// **'上传中'**
  String get photoStatusActive;

  /// No description provided for @photoStatusCommitted.
  ///
  /// In zh, this message translates to:
  /// **'已备份'**
  String get photoStatusCommitted;

  /// No description provided for @photoStatusUncertain.
  ///
  /// In zh, this message translates to:
  /// **'结果未证实'**
  String get photoStatusUncertain;

  /// No description provided for @photoStatusFailed.
  ///
  /// In zh, this message translates to:
  /// **'失败'**
  String get photoStatusFailed;

  /// No description provided for @photoAlreadyQueuedNote.
  ///
  /// In zh, this message translates to:
  /// **'所选照片已在队列中,不会重复入队。'**
  String get photoAlreadyQueuedNote;

  /// No description provided for @photoCommittedReselectNote.
  ///
  /// In zh, this message translates to:
  /// **'所选照片已备份过:已备份的文件不会重复入队。'**
  String get photoCommittedReselectNote;

  /// No description provided for @photoRetryAction.
  ///
  /// In zh, this message translates to:
  /// **'重试'**
  String get photoRetryAction;

  /// No description provided for @photoRemoveAction.
  ///
  /// In zh, this message translates to:
  /// **'移除记录'**
  String get photoRemoveAction;

  /// No description provided for @photoRemoveConfirm.
  ///
  /// In zh, this message translates to:
  /// **'移除该队列记录?只删除本机队列记录,不影响 NAS 上已备份的文件。'**
  String get photoRemoveConfirm;

  /// No description provided for @photoLocalAssetGone.
  ///
  /// In zh, this message translates to:
  /// **'本机照片已不存在(本地事实;未上传任何字节)。'**
  String get photoLocalAssetGone;

  /// No description provided for @photoLocalAssetChanged.
  ///
  /// In zh, this message translates to:
  /// **'本机照片内容已变化,与上传会话锚不符(未上传任何字节;请重试重新备份)。'**
  String get photoLocalAssetChanged;

  /// No description provided for @photoLocalUnreadable.
  ///
  /// In zh, this message translates to:
  /// **'本机照片无法读取。'**
  String get photoLocalUnreadable;

  /// No description provided for @photoLocalRootUnresolved.
  ///
  /// In zh, this message translates to:
  /// **'该记录没有已解析的目标存储(旧版本排队);请移除后重新排队。'**
  String get photoLocalRootUnresolved;

  /// No description provided for @photoLocalTargetDirUnavailable.
  ///
  /// In zh, this message translates to:
  /// **'目标文件夹无法确保存在(创建或访问被拒);请检查存储位置后重试。'**
  String get photoLocalTargetDirUnavailable;

  /// No description provided for @photoQueuePausedUser.
  ///
  /// In zh, this message translates to:
  /// **'队列已暂停(用户暂停):当前会话保留在服务端 frontier。'**
  String get photoQueuePausedUser;

  /// No description provided for @photoQueuePausedPower.
  ///
  /// In zh, this message translates to:
  /// **'队列已暂停(节电模式,系统如实状态)。'**
  String get photoQueuePausedPower;

  /// No description provided for @photoQueuePausedBackground.
  ///
  /// In zh, this message translates to:
  /// **'队列已暂停(应用退到后台):当前会话保留在服务端 frontier,回前台后续传。本构建不承诺后台无限执行。'**
  String get photoQueuePausedBackground;

  /// No description provided for @photoLocalFailureLabel.
  ///
  /// In zh, this message translates to:
  /// **'本地原因'**
  String get photoLocalFailureLabel;

  /// No description provided for @retry.
  ///
  /// In zh, this message translates to:
  /// **'重试'**
  String get retry;

  /// No description provided for @play.
  ///
  /// In zh, this message translates to:
  /// **'播放'**
  String get play;

  /// No description provided for @pause.
  ///
  /// In zh, this message translates to:
  /// **'暂停'**
  String get pause;

  /// No description provided for @close.
  ///
  /// In zh, this message translates to:
  /// **'关闭'**
  String get close;

  /// No description provided for @mediaPlayerFinished.
  ///
  /// In zh, this message translates to:
  /// **'播放结束'**
  String get mediaPlayerFinished;

  /// No description provided for @mediaPlayerReplay10.
  ///
  /// In zh, this message translates to:
  /// **'后退 10 秒'**
  String get mediaPlayerReplay10;

  /// No description provided for @mediaPlayerForward10.
  ///
  /// In zh, this message translates to:
  /// **'前进 10 秒'**
  String get mediaPlayerForward10;

  /// No description provided for @mediaPlayerFullscreen.
  ///
  /// In zh, this message translates to:
  /// **'全屏(横屏)'**
  String get mediaPlayerFullscreen;

  /// No description provided for @mediaPlayerExitFullscreen.
  ///
  /// In zh, this message translates to:
  /// **'退出全屏'**
  String get mediaPlayerExitFullscreen;

  /// No description provided for @mediaTrackAction.
  ///
  /// In zh, this message translates to:
  /// **'音轨/字幕'**
  String get mediaTrackAction;

  /// No description provided for @mediaTrackAudio.
  ///
  /// In zh, this message translates to:
  /// **'音轨'**
  String get mediaTrackAudio;

  /// No description provided for @mediaTrackSubtitle.
  ///
  /// In zh, this message translates to:
  /// **'字幕'**
  String get mediaTrackSubtitle;

  /// No description provided for @mediaTrackVersion.
  ///
  /// In zh, this message translates to:
  /// **'版本'**
  String get mediaTrackVersion;

  /// No description provided for @mediaTrackOff.
  ///
  /// In zh, this message translates to:
  /// **'关'**
  String get mediaTrackOff;

  /// No description provided for @photosTabTimeline.
  ///
  /// In zh, this message translates to:
  /// **'时间线'**
  String get photosTabTimeline;

  /// No description provided for @photosTabAlbums.
  ///
  /// In zh, this message translates to:
  /// **'相簿'**
  String get photosTabAlbums;

  /// No description provided for @photosNoAlbums.
  ///
  /// In zh, this message translates to:
  /// **'没有相簿。'**
  String get photosNoAlbums;

  /// No description provided for @photosAlbumCount.
  ///
  /// In zh, this message translates to:
  /// **'{count} 张照片'**
  String photosAlbumCount(int count);

  /// No description provided for @photosAlbumShared.
  ///
  /// In zh, this message translates to:
  /// **'已共享'**
  String get photosAlbumShared;

  /// No description provided for @photoSaveOriginal.
  ///
  /// In zh, this message translates to:
  /// **'保存原图'**
  String get photoSaveOriginal;

  /// No description provided for @photoSavedOriginal.
  ///
  /// In zh, this message translates to:
  /// **'原图已保存到下载目录:{name}'**
  String photoSavedOriginal(String name);

  /// No description provided for @photoTrashAction.
  ///
  /// In zh, this message translates to:
  /// **'移到回收站'**
  String get photoTrashAction;

  /// No description provided for @photoTrashConfirm.
  ///
  /// In zh, this message translates to:
  /// **'把这张照片移到回收站?回收站中的照片可以恢复。'**
  String get photoTrashConfirm;

  /// No description provided for @syncConflictsTitle.
  ///
  /// In zh, this message translates to:
  /// **'同步冲突'**
  String get syncConflictsTitle;

  /// No description provided for @syncNoConflicts.
  ///
  /// In zh, this message translates to:
  /// **'没有未决冲突。'**
  String get syncNoConflicts;

  /// No description provided for @syncConflictSource.
  ///
  /// In zh, this message translates to:
  /// **'源侧'**
  String get syncConflictSource;

  /// No description provided for @syncConflictDest.
  ///
  /// In zh, this message translates to:
  /// **'目标侧'**
  String get syncConflictDest;

  /// No description provided for @syncConflictSideAbsent.
  ///
  /// In zh, this message translates to:
  /// **'(该侧缺席)'**
  String get syncConflictSideAbsent;

  /// No description provided for @syncConflictsReadOnlyNote.
  ///
  /// In zh, this message translates to:
  /// **'只读面:冲突事实逐字呈现;决议(移动基线)在服务端确认流中进行,本客户端不提供一键决议。'**
  String get syncConflictsReadOnlyNote;

  /// No description provided for @backupPointsTitle.
  ///
  /// In zh, this message translates to:
  /// **'恢复点'**
  String get backupPointsTitle;

  /// No description provided for @backupNoPoints.
  ///
  /// In zh, this message translates to:
  /// **'没有恢复点。'**
  String get backupNoPoints;

  /// No description provided for @backupPointSlot.
  ///
  /// In zh, this message translates to:
  /// **'槽位'**
  String get backupPointSlot;

  /// No description provided for @backupPointManual.
  ///
  /// In zh, this message translates to:
  /// **'手动运行'**
  String get backupPointManual;

  /// No description provided for @backupRestoreReadOnlyNote.
  ///
  /// In zh, this message translates to:
  /// **'只读面:恢复点事实逐字呈现;恢复(覆盖写)须经服务端预览与提交确认流,本客户端不提供一键恢复。'**
  String get backupRestoreReadOnlyNote;

  /// No description provided for @newFolder.
  ///
  /// In zh, this message translates to:
  /// **'新建文件夹'**
  String get newFolder;

  /// No description provided for @newFolderAction.
  ///
  /// In zh, this message translates to:
  /// **'创建文件夹'**
  String get newFolderAction;

  /// No description provided for @newFileAction.
  ///
  /// In zh, this message translates to:
  /// **'创建文件'**
  String get newFileAction;

  /// No description provided for @folderNameLabel.
  ///
  /// In zh, this message translates to:
  /// **'文件夹名称'**
  String get folderNameLabel;

  /// No description provided for @fileNameLabel.
  ///
  /// In zh, this message translates to:
  /// **'文件名称'**
  String get fileNameLabel;

  /// No description provided for @renameAction.
  ///
  /// In zh, this message translates to:
  /// **'重命名'**
  String get renameAction;

  /// No description provided for @newNameLabel.
  ///
  /// In zh, this message translates to:
  /// **'新名称'**
  String get newNameLabel;

  /// No description provided for @deleteAction.
  ///
  /// In zh, this message translates to:
  /// **'删除'**
  String get deleteAction;

  /// No description provided for @deleteConfirmOne.
  ///
  /// In zh, this message translates to:
  /// **'永久删除\"{name}\"?此操作不可撤销。'**
  String deleteConfirmOne(Object name);

  /// No description provided for @deleteConfirmMany.
  ///
  /// In zh, this message translates to:
  /// **'永久删除 {count} 项?此操作不可撤销。'**
  String deleteConfirmMany(Object count);

  /// No description provided for @writeCancel.
  ///
  /// In zh, this message translates to:
  /// **'取消'**
  String get writeCancel;

  /// No description provided for @writeSubmit.
  ///
  /// In zh, this message translates to:
  /// **'确定'**
  String get writeSubmit;

  /// No description provided for @writeDone.
  ///
  /// In zh, this message translates to:
  /// **'{verb}完成。'**
  String writeDone(Object verb);

  /// No description provided for @writeRunning.
  ///
  /// In zh, this message translates to:
  /// **'{verb}进行中…'**
  String writeRunning(Object verb);

  /// No description provided for @writeAccepted.
  ///
  /// In zh, this message translates to:
  /// **'{verb}已接纳;将在服务端继续。'**
  String writeAccepted(Object verb);

  /// No description provided for @writeNeedsName.
  ///
  /// In zh, this message translates to:
  /// **'请输入名称。'**
  String get writeNeedsName;

  /// No description provided for @writeEmptyName.
  ///
  /// In zh, this message translates to:
  /// **'名称不能为空。'**
  String get writeEmptyName;

  /// No description provided for @syncPaused.
  ///
  /// In zh, this message translates to:
  /// **'调度已暂停'**
  String get syncPaused;

  /// No description provided for @syncControlRun.
  ///
  /// In zh, this message translates to:
  /// **'立即运行'**
  String get syncControlRun;

  /// No description provided for @syncControlPause.
  ///
  /// In zh, this message translates to:
  /// **'暂停调度'**
  String get syncControlPause;

  /// No description provided for @syncControlResume.
  ///
  /// In zh, this message translates to:
  /// **'恢复调度'**
  String get syncControlResume;

  /// No description provided for @syncControlAccepted.
  ///
  /// In zh, this message translates to:
  /// **'运行已接纳;请在任务中心观察结局'**
  String get syncControlAccepted;

  /// No description provided for @syncControlPaused.
  ///
  /// In zh, this message translates to:
  /// **'调度已暂停(在途运行继续;手动运行仍可用)'**
  String get syncControlPaused;

  /// No description provided for @syncControlResumed.
  ///
  /// In zh, this message translates to:
  /// **'调度已恢复'**
  String get syncControlResumed;

  /// No description provided for @backupControlRun.
  ///
  /// In zh, this message translates to:
  /// **'立即运行'**
  String get backupControlRun;

  /// No description provided for @backupControlAccepted.
  ///
  /// In zh, this message translates to:
  /// **'运行已接纳;请在任务中心观察结局'**
  String get backupControlAccepted;

  /// No description provided for @photoBackgroundArm.
  ///
  /// In zh, this message translates to:
  /// **'后台继续上传'**
  String get photoBackgroundArm;

  /// No description provided for @photoBackgroundArmed.
  ///
  /// In zh, this message translates to:
  /// **'后台运行已启用:离开应用后由系统执行窗口继续传输。'**
  String get photoBackgroundArmed;

  /// No description provided for @photoBackgroundArmHint.
  ///
  /// In zh, this message translates to:
  /// **'启用后,队列在系统允许的后台窗口内继续(不会无限期运行)。'**
  String get photoBackgroundArmHint;

  /// No description provided for @integrationUnavailableTitle.
  ///
  /// In zh, this message translates to:
  /// **'集成不可用'**
  String get integrationUnavailableTitle;

  /// No description provided for @integrationMissingBody.
  ///
  /// In zh, this message translates to:
  /// **'本 NAS 未登记 {backend} 集成,此库无可读内容。'**
  String integrationMissingBody(String backend);

  /// No description provided for @integrationBlockedAxes.
  ///
  /// In zh, this message translates to:
  /// **'部署报告未就绪的轴:{axes}。'**
  String integrationBlockedAxes(String axes);

  /// No description provided for @integrationInstallInAdmin.
  ///
  /// In zh, this message translates to:
  /// **'请在 NAS 网页管理端(管理面)安装该集成。本应用只读内容,不安装应用。'**
  String get integrationInstallInAdmin;

  /// No description provided for @integrationNoManagerPlane.
  ///
  /// In zh, this message translates to:
  /// **'本部署未接线管理面,网页管理端同样无法安装该集成——需在 NAS 主机上安装。'**
  String get integrationNoManagerPlane;

  /// No description provided for @integrationCheckAgain.
  ///
  /// In zh, this message translates to:
  /// **'重新检查'**
  String get integrationCheckAgain;

  /// No description provided for @previewEditAction.
  ///
  /// In zh, this message translates to:
  /// **'编辑'**
  String get previewEditAction;

  /// No description provided for @previewSaveAction.
  ///
  /// In zh, this message translates to:
  /// **'保存'**
  String get previewSaveAction;

  /// No description provided for @previewCancelEditAction.
  ///
  /// In zh, this message translates to:
  /// **'取消编辑'**
  String get previewCancelEditAction;

  /// No description provided for @previewUnsavedTitle.
  ///
  /// In zh, this message translates to:
  /// **'未保存的修改'**
  String get previewUnsavedTitle;

  /// No description provided for @previewUnsavedMessage.
  ///
  /// In zh, this message translates to:
  /// **'有未保存的修改,退出前请选择处理方式。'**
  String get previewUnsavedMessage;

  /// No description provided for @previewUnsavedSave.
  ///
  /// In zh, this message translates to:
  /// **'保存'**
  String get previewUnsavedSave;

  /// No description provided for @previewUnsavedDiscard.
  ///
  /// In zh, this message translates to:
  /// **'放弃修改'**
  String get previewUnsavedDiscard;

  /// No description provided for @previewUnsavedKeepEditing.
  ///
  /// In zh, this message translates to:
  /// **'继续编辑'**
  String get previewUnsavedKeepEditing;

  /// No description provided for @previewSaveDone.
  ///
  /// In zh, this message translates to:
  /// **'已保存'**
  String get previewSaveDone;

  /// No description provided for @previewSaveFailed.
  ///
  /// In zh, this message translates to:
  /// **'保存失败,编辑内容已保留'**
  String get previewSaveFailed;

  /// No description provided for @previewConflictTitle.
  ///
  /// In zh, this message translates to:
  /// **'文件已被其他端修改'**
  String get previewConflictTitle;

  /// No description provided for @previewConflictMessage.
  ///
  /// In zh, this message translates to:
  /// **'远端文件在编辑期间发生了变化,直接保存会覆盖他人修改。'**
  String get previewConflictMessage;

  /// No description provided for @previewConflictReload.
  ///
  /// In zh, this message translates to:
  /// **'加载远端最新版(丢弃本次编辑)'**
  String get previewConflictReload;

  /// No description provided for @previewConflictKeepDraft.
  ///
  /// In zh, this message translates to:
  /// **'保留本地草稿'**
  String get previewConflictKeepDraft;

  /// No description provided for @previewDraftRestored.
  ///
  /// In zh, this message translates to:
  /// **'已恢复上次未保存的草稿'**
  String get previewDraftRestored;

  /// No description provided for @previewReadOnlyBadge.
  ///
  /// In zh, this message translates to:
  /// **'只读'**
  String get previewReadOnlyBadge;

  /// No description provided for @previewTruncatedBanner.
  ///
  /// In zh, this message translates to:
  /// **'文件较大,仅显示开头部分(约 {sample}),可下载查看全文。'**
  String previewTruncatedBanner(Object sample);

  /// No description provided for @previewTooLargeToEdit.
  ///
  /// In zh, this message translates to:
  /// **'文件超过可在手机上编辑的大小上限({limit}),已切换为只读。'**
  String previewTooLargeToEdit(Object limit);

  /// No description provided for @previewMarkdownRendered.
  ///
  /// In zh, this message translates to:
  /// **'渲染'**
  String get previewMarkdownRendered;

  /// No description provided for @previewMarkdownSource.
  ///
  /// In zh, this message translates to:
  /// **'源码'**
  String get previewMarkdownSource;

  /// No description provided for @previewFindAction.
  ///
  /// In zh, this message translates to:
  /// **'搜索'**
  String get previewFindAction;

  /// No description provided for @previewFindHint.
  ///
  /// In zh, this message translates to:
  /// **'查找'**
  String get previewFindHint;

  /// No description provided for @previewReplaceHint.
  ///
  /// In zh, this message translates to:
  /// **'替换'**
  String get previewReplaceHint;

  /// No description provided for @previewFindPrev.
  ///
  /// In zh, this message translates to:
  /// **'上一个'**
  String get previewFindPrev;

  /// No description provided for @previewFindNext.
  ///
  /// In zh, this message translates to:
  /// **'下一个'**
  String get previewFindNext;

  /// No description provided for @previewFindClose.
  ///
  /// In zh, this message translates to:
  /// **'关闭'**
  String get previewFindClose;

  /// No description provided for @previewFindReplaceAll.
  ///
  /// In zh, this message translates to:
  /// **'全部替换'**
  String get previewFindReplaceAll;

  /// No description provided for @previewFindMatchCount.
  ///
  /// In zh, this message translates to:
  /// **'{index}/{count}'**
  String previewFindMatchCount(Object count, Object index);

  /// No description provided for @previewImageFailed.
  ///
  /// In zh, this message translates to:
  /// **'图片加载失败'**
  String get previewImageFailed;

  /// No description provided for @previewImageUnsupported.
  ///
  /// In zh, this message translates to:
  /// **'内容嗅探不支持按图片预览'**
  String get previewImageUnsupported;

  /// No description provided for @previewPdfPageLabel.
  ///
  /// In zh, this message translates to:
  /// **'第 {page} / {total} 页'**
  String previewPdfPageLabel(Object page, Object total);

  /// No description provided for @previewPdfJumpTo.
  ///
  /// In zh, this message translates to:
  /// **'跳转到页'**
  String get previewPdfJumpTo;

  /// No description provided for @previewPdfFailed.
  ///
  /// In zh, this message translates to:
  /// **'PDF 加载失败'**
  String get previewPdfFailed;

  /// No description provided for @previewPdfTooLarge.
  ///
  /// In zh, this message translates to:
  /// **'文件超出预览大小预算,请下载后查看。'**
  String get previewPdfTooLarge;

  /// No description provided for @previewUnsupportedTitle.
  ///
  /// In zh, this message translates to:
  /// **'无法预览'**
  String get previewUnsupportedTitle;

  /// No description provided for @previewUnsupportedBody.
  ///
  /// In zh, this message translates to:
  /// **'此文件类型没有内置预览。可以下载后用系统应用打开。'**
  String get previewUnsupportedBody;

  /// No description provided for @previewBinaryBody.
  ///
  /// In zh, this message translates to:
  /// **'文件内容不是有效的 UTF-8 文本,无法作为文本预览或编辑。'**
  String get previewBinaryBody;

  /// No description provided for @previewOpenExternal.
  ///
  /// In zh, this message translates to:
  /// **'用系统应用打开'**
  String get previewOpenExternal;

  /// No description provided for @previewExternalFailed.
  ///
  /// In zh, this message translates to:
  /// **'无法调用系统应用打开'**
  String get previewExternalFailed;

  /// No description provided for @previewDownloadForOpen.
  ///
  /// In zh, this message translates to:
  /// **'先下载到本机后才能用系统应用打开。'**
  String get previewDownloadForOpen;

  /// No description provided for @previewTextGoneBanner.
  ///
  /// In zh, this message translates to:
  /// **'文件已不存在或无法访问,编辑内容仅存于本地草稿。'**
  String get previewTextGoneBanner;

  /// No description provided for @previewInfoSize.
  ///
  /// In zh, this message translates to:
  /// **'大小'**
  String get previewInfoSize;

  /// No description provided for @previewInfoModified.
  ///
  /// In zh, this message translates to:
  /// **'修改时间'**
  String get previewInfoModified;

  /// No description provided for @previewDraftBannerAction.
  ///
  /// In zh, this message translates to:
  /// **'查看草稿'**
  String get previewDraftBannerAction;
}

class _AppLocalizationsDelegate
    extends LocalizationsDelegate<AppLocalizations> {
  const _AppLocalizationsDelegate();

  @override
  Future<AppLocalizations> load(Locale locale) {
    return SynchronousFuture<AppLocalizations>(lookupAppLocalizations(locale));
  }

  @override
  bool isSupported(Locale locale) =>
      <String>['en', 'zh'].contains(locale.languageCode);

  @override
  bool shouldReload(_AppLocalizationsDelegate old) => false;
}

AppLocalizations lookupAppLocalizations(Locale locale) {
  // Lookup logic when only language code is specified.
  switch (locale.languageCode) {
    case 'en':
      return AppLocalizationsEn();
    case 'zh':
      return AppLocalizationsZh();
  }

  throw FlutterError(
    'AppLocalizations.delegate failed to load unsupported locale "$locale". This is likely '
    'an issue with the localizations generation tool. Please file an issue '
    'on GitHub with a reproducible sample app and the gen-l10n configuration '
    'that was used.',
  );
}
