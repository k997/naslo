// ignore: unused_import
import 'package:intl/intl.dart' as intl;
import 'app_localizations.dart';

// ignore_for_file: type=lint

/// The translations for English (`en`).
class AppLocalizationsEn extends AppLocalizations {
  AppLocalizationsEn([String locale = 'en']) : super(locale);

  @override
  String get cameraAction => 'Camera';

  @override
  String get openFileAction => 'Open';

  @override
  String get shareFileAction => 'Share';

  @override
  String get resumeUpload => 'Resume upload';

  @override
  String get noSavedUploads => 'No saved uploads';

  @override
  String get uploadPaused =>
      'Paused; server session retained. Resume uses the server frontier.';

  @override
  String get pauseUpload => 'Pause and keep session';

  @override
  String get appTitle => 'Naslo';

  @override
  String get nasListTitle => 'My NAS';

  @override
  String get addNas => 'Add NAS';

  @override
  String get addNasName => 'Name';

  @override
  String get addNasUrl => 'Address (e.g. http://192.168.1.10:8090)';

  @override
  String get invalidUrl => 'Invalid address';

  @override
  String get scanLan => 'Scan LAN';

  @override
  String get scanning => 'Scanning…';

  @override
  String get lanScanHint =>
      'Scan results are candidate addresses only; no trust is established. Verify the device identity before adding.';

  @override
  String get removeNas => 'Remove this NAS';

  @override
  String removeNasConfirm(String name) {
    return 'Remove $name? You will be logged out and local session data cleared.';
  }

  @override
  String get cancel => 'Cancel';

  @override
  String get confirm => 'Confirm';

  @override
  String loginTitle(String name) {
    return 'Sign in to $name';
  }

  @override
  String get loginName => 'Login name';

  @override
  String get password => 'Password';

  @override
  String get totpCode => 'Two-factor code (6 digits)';

  @override
  String get signIn => 'Sign in';

  @override
  String get signingIn => 'Signing in…';

  @override
  String get loginFailed => 'Sign-in refused';

  @override
  String get homeTitle => 'Overview';

  @override
  String get mineTitle => 'Me';

  @override
  String get manageNas => 'Manage NAS';

  @override
  String get manageSection => 'Management';

  @override
  String get sessionsAction => 'Sessions';

  @override
  String get logout => 'Sign out';

  @override
  String get loggedOut => 'Signed out';

  @override
  String get userLabel => 'User';

  @override
  String get sessionExpiresLabel => 'Session expires';

  @override
  String get sessionsTitle => 'Sessions';

  @override
  String get sessionsSubtitle =>
      'The id is the first 12 hex digits of the session token hash; revoking the current session signs out.';

  @override
  String get sessionCurrent => 'current';

  @override
  String get revoke => 'Revoke';

  @override
  String get revoked => 'Revoked';

  @override
  String get issuedAtLabel => 'Issued';

  @override
  String get idleExpiresLabel => 'Idle expiry';

  @override
  String get absoluteExpiresLabel => 'Absolute expiry';

  @override
  String retryAfter(int seconds) {
    return 'Too many attempts; retry in $seconds s.';
  }

  @override
  String get connectionFailed => 'Cannot reach the server';

  @override
  String get loading => 'Loading…';

  @override
  String get empty => 'Nothing here';

  @override
  String get biometricUnlockReason =>
      'Unlock the NAS session stored on this device';

  @override
  String get filesTitle => 'Files';

  @override
  String get filesAction => 'Files';

  @override
  String get filesNoRoots =>
      'No storage is available to this account (the server lists none)';

  @override
  String get filesChooseRoot => 'Choose a storage location';

  @override
  String get loadMore => 'Load more';

  @override
  String get listingComplete => 'Directory fully listed';

  @override
  String get retryAction => 'Retry';

  @override
  String get errorPrefix => 'Server refused';

  @override
  String get storageUnavailable => 'Local storage unavailable';

  @override
  String offlineBanner(String time) {
    return 'Offline cache (collected $time); content may be stale, actions need the network.';
  }

  @override
  String get uploadAction => 'Upload';

  @override
  String get downloadAction => 'Download';

  @override
  String get retainAction => 'Keep offline';

  @override
  String get releaseAction => 'Release';

  @override
  String get replaceCopyAction => 'Replace local copy with server version';

  @override
  String get keepCopyAction => 'Keep local copy';

  @override
  String get refreshEntryAction => 'Check for updates';

  @override
  String get offlineTitle => 'Offline';

  @override
  String get offlineFilesSection => 'Retained offline files';

  @override
  String get offlineEmpty =>
      'No offline-retained files yet. Choose \"Keep offline\" in a file\'s detail to view it offline.';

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
  String get confirmUpload => 'Start upload';

  @override
  String get stopAction => 'Stop';

  @override
  String get uploadStopped => 'Stopped';

  @override
  String get uploadInvalidFile => 'Invalid file name';

  @override
  String get uploadUncertainTitle => 'Publish outcome unproven';

  @override
  String get uploadUncertainBody =>
      'The final upload offset cannot prove whether publication completed. Choose an explicit outcome below.';

  @override
  String get uploadCheckState => 'Check server offset';

  @override
  String uploadOffsetUncertain(int offset, int total) {
    return 'Server offset: $offset of $total. The publication outcome remains unproven.';
  }

  @override
  String get uploadNoResource =>
      'The server did not return a tus resource URL, so this device cannot adjudicate the upload.';

  @override
  String get adjudicateConfirm => 'Confirm publish';

  @override
  String get adjudicateAbandon => 'Abandon publish';

  @override
  String get uploadSessionState => 'Session state';

  @override
  String get uploadPublishedPath => 'Published path';

  @override
  String downloadDone(String path) {
    return 'Downloaded to $path';
  }

  @override
  String get retainDone => 'Added to offline retention';

  @override
  String get releaseDone => 'Released (removed the local copy only)';

  @override
  String get unchangedDone => 'Identical to the server; nothing to update';

  @override
  String get detailTitle => 'Details';

  @override
  String get sizeLabel => 'Size';

  @override
  String get modTimeLabel => 'Modified';

  @override
  String get pathLabel => 'Path';

  @override
  String get statusSection => 'Status';

  @override
  String statusCollectedAt(String time) {
    return 'Collected $time';
  }

  @override
  String get statusMemLabel => 'Memory';

  @override
  String get statusTempLabel => 'Temperature';

  @override
  String get statusRefresh => 'Refresh';

  @override
  String get sseConnected => 'Live';

  @override
  String get sseConnecting => 'Connecting…';

  @override
  String get sseDisconnected =>
      'Live stream disconnected (manual refresh available)';

  @override
  String get sseIdle => 'Live stream off';

  @override
  String get notificationsTitle => 'Notifications';

  @override
  String get notificationsEmpty =>
      'No notifications. The in-app list is the single source of truth; events only trigger refreshes.';

  @override
  String get markRead => 'Mark read';

  @override
  String unreadCount(int count) {
    return '$count unread';
  }

  @override
  String occurrencesLabel(int count) {
    return 'merged ×$count';
  }

  @override
  String get lastErrorLabel => 'Last error';

  @override
  String get taskCenterTitle => 'Task Center';

  @override
  String get taskCenterEmpty =>
      'No long-running tasks. States and cancel results follow the server\'s receipts.';

  @override
  String get cancelOperation => 'Cancel task';

  @override
  String cancelConfirm(String uid) {
    return 'Request cancellation of task $uid?';
  }

  @override
  String cancelRequestSent(String state) {
    return 'Cancel request delivered; the server receipt shows $state. The final state follows the server.';
  }

  @override
  String get cancelUncertain =>
      'Cancel outcome unknown (connection lost). Refresh to observe the server state; do not resubmit.';

  @override
  String progressLabel(int done, int total) {
    return 'Progress $done/$total';
  }

  @override
  String get opErrorLabel => 'Error';

  @override
  String get opKindLabel => 'Kind';

  @override
  String get opTargetLabel => 'Target';

  @override
  String get opStateLabel => 'State';

  @override
  String get opStartedLabel => 'Started';

  @override
  String get opFinishedLabel => 'Finished';

  @override
  String get backupTitle => 'Backup';

  @override
  String get backupEmpty => 'No backup tasks.';

  @override
  String get backupReadOnly =>
      'Backup status is read-only; backup authoring and edits live in the Web UI. Long-press a task for manual Run Now (admin; server role gate).';

  @override
  String get backupEnabled => 'Enabled';

  @override
  String get backupDisabled => 'Disabled';

  @override
  String get scheduleLabel => 'Schedule';

  @override
  String get retentionLabel => 'Retention';

  @override
  String get lastSlotLabel => 'Last slot';

  @override
  String get syncTitle => 'Sync';

  @override
  String get syncEmpty => 'No sync jobs.';

  @override
  String syncActiveRun(String state) {
    return 'Active run: $state';
  }

  @override
  String get syncNoRun => 'No active run';

  @override
  String syncConflicts(int count) {
    return '$count open conflicts';
  }

  @override
  String get pushDevicesTitle => 'Push devices';

  @override
  String get pushDeviceRegisterAction => 'Register this device';

  @override
  String get pushDeviceDeregisterAction => 'Deregister';

  @override
  String pushDeviceDeregisterConfirm(String label) {
    return 'Deregister $label? This NAS will stop pushing notifications to this device.';
  }

  @override
  String get pushDevicesEmpty => 'No push devices are registered on this NAS.';

  @override
  String get pushDeviceThisDevice => 'This device';

  @override
  String get pushDeviceDefaultLabel => 'Naslo mobile device';

  @override
  String get pushTokenUnavailable =>
      'No push token is available on this device (needs the official push channel integration; see the README real-device notes).';

  @override
  String get pushRegisteredDone =>
      'Registered; the server association is confirmed.';

  @override
  String get pushRegisterUncertain =>
      'Registration outcome unproven (the device is not in the list); refresh and retry.';

  @override
  String get pushDeregisteredDone =>
      'Deregistered; the notification association is revoked.';

  @override
  String get pushDeregisterUncertain =>
      'Deregistration outcome unproven (the device still lists); the local record is kept.';

  @override
  String get pushLogoutDeregisterPending =>
      'Push deregistration did not complete; the association on that NAS may remain. You can retry after the next login.';

  @override
  String get pendingTapNotListed =>
      'The notification is no longer among the newest pages (it may be older).';

  @override
  String get pendingTapInstanceGone =>
      'The notification points to a NAS that no longer exists; ignored.';

  @override
  String get pushSensitiveFallbackTitle => 'Naslo notification';

  @override
  String get pushSensitiveFallbackBody =>
      'Content withheld (restricted information); open the app to view.';

  @override
  String get contentSection => 'Content';

  @override
  String get photosTitle => 'Photos';

  @override
  String get photosEmpty => 'No photos yet.';

  @override
  String get detailType => 'Type';

  @override
  String get detailFile => 'File';

  @override
  String get detailTakenAt => 'Taken at';

  @override
  String get detailFileCreatedAt => 'Created at';

  @override
  String get detailDuration => 'Duration';

  @override
  String get detailPlace => 'Place';

  @override
  String get detailFavorite => 'Favorite';

  @override
  String get detailTrashed => 'Trashed';

  @override
  String get detailArchived => 'Archived';

  @override
  String get mediaTitle => 'Videos';

  @override
  String get mediaEmpty => 'No media yet.';

  @override
  String get mediaSectionResume => 'Continue watching';

  @override
  String get mediaSectionLatest => 'Recently added';

  @override
  String get mediaSectionLibraries => 'Libraries';

  @override
  String get mediaEpisodesAction => 'Episodes';

  @override
  String get mediaPlayAction => 'Play';

  @override
  String get mediaPlayed => 'Played';

  @override
  String get mediaSeries => 'Series';

  @override
  String mediaRuntimeTicks(String ticks) {
    return 'Runtime (ticks): $ticks';
  }

  @override
  String mediaResumeAt(String ticks) {
    return 'Resume at $ticks';
  }

  @override
  String get mediaPlayerTitle => 'Playback';

  @override
  String get mediaPlayerUnbound =>
      'This build has no rendering kernel bound (the device leg); no playback was reported - nothing pretends to have played. The server-issued preparation facts render below.';

  @override
  String get mediaPlanPlaySession => 'playSessionId';

  @override
  String get mediaPlanMethod => 'method';

  @override
  String get mediaPlanContainer => 'container';

  @override
  String get mediaPlanRuntime => 'runtimeTicks';

  @override
  String get mediaPlanStartAt => 'Start position (ticks)';

  @override
  String get photoBackupTitle => 'Photo backup';

  @override
  String get photoQueueEmpty =>
      'The queue is empty; pick photos from the library to back them up.';

  @override
  String get photoAccessLabel => 'Photo permission';

  @override
  String get photoAccessGranted => 'Granted';

  @override
  String get photoAccessLimited =>
      'Limited access: only the photos the system allows can be backed up.';

  @override
  String get photoAccessDenied =>
      'Photo access denied: enable it in system settings and retry. Nothing is faked here.';

  @override
  String get photoAccessUnbound =>
      'This build has no system photo-library binding (real-device leg); the persistent queue and resume logic are ready, picking photos needs the platform binding.';

  @override
  String get photoBackgroundLabel => 'Background execution';

  @override
  String get photoBackgroundUnbound =>
      'This build binds no platform background execution (Android foreground service/WorkManager, iOS BGTask are real-device legs): uploads run in the foreground only; if the app leaves the foreground or the process dies, the queue and progress anchors persist and resume from the server\'s progress. Unlimited background execution is never promised.';

  @override
  String get photoBackgroundForegroundOnly =>
      'The system restricts this app to foreground execution: uploads pause in the background and continue in the foreground; queue and anchors persist. Unlimited background execution is never promised.';

  @override
  String get photoBackgroundBudgeted =>
      'The system allows limited background execution (system quota/budget): it pauses when the budget runs out and resumes from the server\'s progress; unlimited background execution is never promised.';

  @override
  String get photoPowerLabel => 'Power save';

  @override
  String get photoPowerOn =>
      'On: the backup queue is paused; it continues when power save is off or the device charges.';

  @override
  String get photoPowerOff => 'Off';

  @override
  String get photoPowerUnknown =>
      'Unknown (platform seam unbound; reported honestly, never faked as normal)';

  @override
  String get photoSelectAction => 'Pick from library';

  @override
  String get photoSelectAlbumsTitle => 'Pick photos';

  @override
  String get photoAllPhotos => 'All photos';

  @override
  String get photoLoadMore => 'Load more';

  @override
  String get photoSizeUnknown => 'Size unknown';

  @override
  String get photoTargetDirLabel => 'Target folder (path on the NAS)';

  @override
  String get photoEnqueueAction => 'Add to backup queue';

  @override
  String photoEnqueued(int count) {
    return 'Added $count item(s) to the backup queue.';
  }

  @override
  String get photoQueueLabel =>
      'Backup queue (persistent; survives process death)';

  @override
  String get photoPauseAction => 'Pause queue';

  @override
  String get photoStopAction => 'Stop backup';

  @override
  String get photoResumeAction => 'Resume queue';

  @override
  String get photoStatusQueued => 'Waiting';

  @override
  String get photoStatusActive => 'Uploading';

  @override
  String get photoStatusCommitted => 'Backed up';

  @override
  String get photoStatusUncertain => 'Outcome unproven';

  @override
  String get photoStatusFailed => 'Failed';

  @override
  String get photoAlreadyQueuedNote =>
      'Selected photos already queued; nothing was double-enqueued.';

  @override
  String get photoCommittedReselectNote =>
      'Some selected photos are already backed up: backed-up files are never re-enqueued.';

  @override
  String get photoRetryAction => 'Retry';

  @override
  String get photoRemoveAction => 'Remove record';

  @override
  String get photoRemoveConfirm =>
      'Remove this queue record? Only the local record is removed - files already backed up on the NAS are untouched.';

  @override
  String get photoLocalAssetGone =>
      'The photo no longer exists on this device (a local fact; no bytes were sent).';

  @override
  String get photoLocalAssetChanged =>
      'The photo\'s content changed and no longer matches the session anchor (no bytes were sent; retry to back up again).';

  @override
  String get photoLocalUnreadable => 'The photo cannot be read on this device.';

  @override
  String get photoLocalRootUnresolved =>
      'This record has no resolved storage destination (queued by an older version); remove it and queue the photo again.';

  @override
  String get photoLocalTargetDirUnavailable =>
      'The destination folder could not be ensured (creation or access was refused); check the storage location and retry.';

  @override
  String get photoQueuePausedUser =>
      'Queue paused (by you): the current session is kept at the server\'s frontier.';

  @override
  String get photoQueuePausedPower =>
      'Queue paused (power save, as the system reports).';

  @override
  String get photoQueuePausedBackground =>
      'Queue paused (app in the background): the current session is kept at the server\'s frontier and resumes when the app returns to the foreground. This build never promises unlimited background execution.';

  @override
  String get photoLocalFailureLabel => 'Local reason';

  @override
  String get retry => 'Retry';

  @override
  String get play => 'Play';

  @override
  String get pause => 'Pause';

  @override
  String get close => 'Close';

  @override
  String get mediaPlayerFinished => 'Playback finished';

  @override
  String get mediaPlayerReplay10 => 'Back 10 seconds';

  @override
  String get mediaPlayerForward10 => 'Forward 10 seconds';

  @override
  String get mediaPlayerFullscreen => 'Fullscreen (landscape)';

  @override
  String get mediaPlayerExitFullscreen => 'Exit fullscreen';

  @override
  String get mediaTrackAction => 'Audio/subtitles';

  @override
  String get mediaTrackAudio => 'Audio track';

  @override
  String get mediaTrackSubtitle => 'Subtitles';

  @override
  String get mediaTrackVersion => 'Version';

  @override
  String get mediaTrackOff => 'Off';

  @override
  String get photosTabTimeline => 'Timeline';

  @override
  String get photosTabAlbums => 'Albums';

  @override
  String get photosNoAlbums => 'No albums.';

  @override
  String photosAlbumCount(int count) {
    return '$count photo(s)';
  }

  @override
  String get photosAlbumShared => 'Shared';

  @override
  String get photoSaveOriginal => 'Save original';

  @override
  String photoSavedOriginal(String name) {
    return 'Original saved to downloads: $name';
  }

  @override
  String get photoTrashAction => 'Move to trash';

  @override
  String get photoTrashConfirm =>
      'Move this photo to the trash? Trashed photos can be restored.';

  @override
  String get syncConflictsTitle => 'Sync conflicts';

  @override
  String get syncNoConflicts => 'No open conflicts.';

  @override
  String get syncConflictSource => 'Source';

  @override
  String get syncConflictDest => 'Destination';

  @override
  String get syncConflictSideAbsent => '(side absent)';

  @override
  String get syncConflictsReadOnlyNote =>
      'Read-only face: conflict facts render verbatim. Resolution (which moves the baseline) runs through the server\'s confirmation flows - this client offers no one-tap resolve.';

  @override
  String get backupPointsTitle => 'Restore points';

  @override
  String get backupNoPoints => 'No restore points.';

  @override
  String get backupPointSlot => 'Slot';

  @override
  String get backupPointManual => 'Manual run';

  @override
  String get backupRestoreReadOnlyNote =>
      'Read-only face: restore-point facts render verbatim. Restore (an overwriting write) must go through the server\'s preview-then-submit confirmation flows - this client offers no one-tap restore.';

  @override
  String get newFolder => 'New folder';

  @override
  String get newFolderAction => 'Create folder';

  @override
  String get newFileAction => 'Create file';

  @override
  String get folderNameLabel => 'Folder name';

  @override
  String get fileNameLabel => 'File name';

  @override
  String get renameAction => 'Rename';

  @override
  String get newNameLabel => 'New name';

  @override
  String get deleteAction => 'Delete';

  @override
  String deleteConfirmOne(Object name) {
    return 'Permanently delete \"$name\"? This cannot be undone.';
  }

  @override
  String deleteConfirmMany(Object count) {
    return 'Permanently delete $count items? This cannot be undone.';
  }

  @override
  String get writeCancel => 'Cancel';

  @override
  String get writeSubmit => 'OK';

  @override
  String writeDone(Object verb) {
    return '$verb completed.';
  }

  @override
  String writeRunning(Object verb) {
    return '$verb in progress…';
  }

  @override
  String writeAccepted(Object verb) {
    return '$verb accepted; it continues on the server.';
  }

  @override
  String get writeNeedsName => 'Enter a name.';

  @override
  String get writeEmptyName => 'The name must not be empty.';

  @override
  String get syncPaused => 'schedule paused';

  @override
  String get syncControlRun => 'Run now';

  @override
  String get syncControlPause => 'Pause schedule';

  @override
  String get syncControlResume => 'Resume schedule';

  @override
  String get syncControlAccepted =>
      'Run accepted; observe the outcome in the task center';

  @override
  String get syncControlPaused =>
      'Schedule paused (in-flight runs continue; manual runs stay available)';

  @override
  String get syncControlResumed => 'Schedule resumed';

  @override
  String get backupControlRun => 'Run now';

  @override
  String get backupControlAccepted =>
      'Run accepted; observe the outcome in the task center';

  @override
  String get photoBackgroundArm => 'Keep uploading in the background';

  @override
  String get photoBackgroundArmed =>
      'Background run armed: the queue continues in the OS-granted execution window after you leave the app.';

  @override
  String get photoBackgroundArmHint =>
      'When armed, the queue continues in system-granted background windows (never indefinitely).';

  @override
  String get integrationUnavailableTitle => 'Integration not available';

  @override
  String integrationMissingBody(String backend) {
    return 'This NAS has no $backend integration registered, so this library has nothing to read.';
  }

  @override
  String integrationBlockedAxes(String axes) {
    return 'Axes the deployment reports as not in place: $axes.';
  }

  @override
  String get integrationInstallInAdmin =>
      'Install the integration in the NAS web admin (Management plane). This app reads content; it does not install apps.';

  @override
  String get integrationNoManagerPlane =>
      'This deployment wires no management plane, so the web admin cannot install it either - it must be installed on the NAS host.';

  @override
  String get integrationCheckAgain => 'Check again';

  @override
  String get previewEditAction => 'Edit';

  @override
  String get previewSaveAction => 'Save';

  @override
  String get previewCancelEditAction => 'Cancel editing';

  @override
  String get previewUnsavedTitle => 'Unsaved changes';

  @override
  String get previewUnsavedMessage =>
      'You have unsaved changes. Choose what to do before leaving.';

  @override
  String get previewUnsavedSave => 'Save';

  @override
  String get previewUnsavedDiscard => 'Discard';

  @override
  String get previewUnsavedKeepEditing => 'Keep editing';

  @override
  String get previewSaveDone => 'Saved';

  @override
  String get previewSaveFailed => 'Save failed; your edits are kept';

  @override
  String get previewConflictTitle => 'File changed elsewhere';

  @override
  String get previewConflictMessage =>
      'The remote file changed while you were editing. Saving now would overwrite it.';

  @override
  String get previewConflictReload => 'Load remote version (discard edits)';

  @override
  String get previewConflictKeepDraft => 'Keep local draft';

  @override
  String get previewDraftRestored => 'Restored your unsaved draft';

  @override
  String get previewReadOnlyBadge => 'Read-only';

  @override
  String previewTruncatedBanner(Object sample) {
    return 'Large file: showing only the beginning (about $sample). Download for the full content.';
  }

  @override
  String previewTooLargeToEdit(Object limit) {
    return 'The file exceeds the on-device editing limit ($limit); switched to read-only.';
  }

  @override
  String get previewMarkdownRendered => 'Rendered';

  @override
  String get previewMarkdownSource => 'Source';

  @override
  String get previewFindAction => 'Search';

  @override
  String get previewFindHint => 'Find';

  @override
  String get previewReplaceHint => 'Replace';

  @override
  String get previewFindPrev => 'Previous';

  @override
  String get previewFindNext => 'Next';

  @override
  String get previewFindClose => 'Close';

  @override
  String get previewFindReplaceAll => 'Replace all';

  @override
  String previewFindMatchCount(Object count, Object index) {
    return '$index/$count';
  }

  @override
  String get previewImageFailed => 'Failed to load image';

  @override
  String get previewImageUnsupported =>
      'Content sniffing does not allow an image preview';

  @override
  String previewPdfPageLabel(Object page, Object total) {
    return 'Page $page / $total';
  }

  @override
  String get previewPdfJumpTo => 'Jump to page';

  @override
  String get previewPdfFailed => 'Failed to load PDF';

  @override
  String get previewPdfTooLarge =>
      'The file exceeds the preview size budget; download it instead.';

  @override
  String get previewUnsupportedTitle => 'No preview available';

  @override
  String get previewUnsupportedBody =>
      'This file type has no built-in preview. Download it to open with another app.';

  @override
  String get previewBinaryBody =>
      'The content is not valid UTF-8 text; it cannot be previewed or edited as text.';

  @override
  String get previewOpenExternal => 'Open with another app';

  @override
  String get previewExternalFailed => 'Could not open with another app';

  @override
  String get previewDownloadForOpen =>
      'Download to this device first, then open with another app.';

  @override
  String get previewTextGoneBanner =>
      'The file no longer exists or is inaccessible; your edits live only in the local draft.';

  @override
  String get previewInfoSize => 'Size';

  @override
  String get previewInfoModified => 'Modified';

  @override
  String get previewDraftBannerAction => 'View draft';
}
