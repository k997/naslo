// wire_pin_stubs_test.go — naslo-ru62 wire 形状对照钉测的不可达替身。
//
// 每个替身只服务于钉测的认证/解码腿:会话门与解码门在这些腿里先于
// 域面回答,替身方法绝不应被触达;被触达即 panic(钉测立刻红),
// 绝不返回假数据把形状钉歪。方法签名生成自各面接口定义,勿手改。

package api

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"time"
)

// pinAccountPrefsStore 实装 AccountPrefsStore(触达即 panic)。
type pinAccountPrefsStore struct{}

func (pinAccountPrefsStore) Preferences(ctx context.Context, principal string) (AccountPrefs, bool, error) {
	panic("wire pin: pinAccountPrefsStore.Preferences must not be reached")
}
func (pinAccountPrefsStore) PutPreferences(ctx context.Context, principal string, p AccountPrefs, at time.Time) (AccountPrefs, error) {
	panic("wire pin: pinAccountPrefsStore.PutPreferences must not be reached")
}

// pinSessionManager 实装 SessionManager(触达即 panic)。
type pinSessionManager struct{}

func (pinSessionManager) ListSessions(principalUID string) ([]SessionView, error) {
	panic("wire pin: pinSessionManager.ListSessions must not be reached")
}
func (pinSessionManager) RevokeSessionByID(principalUID, idPrefix string) (bool, error) {
	panic("wire pin: pinSessionManager.RevokeSessionByID must not be reached")
}

// pinSessionRevocationAuditor 实装 SessionRevocationAuditor(触达即 panic)。
type pinSessionRevocationAuditor struct{}

func (pinSessionRevocationAuditor) RecordSessionRevocation(ctx context.Context, actorUID, sessionID string, ok bool, at time.Time) {
	panic("wire pin: pinSessionRevocationAuditor.RecordSessionRevocation must not be reached")
}

// pinAppsLifecycleSurface 实装 AppsLifecycleSurface(触达即 panic)。
type pinAppsLifecycle struct{}

func (pinAppsLifecycle) GetApp(ctx context.Context, uid string) (AppView, error) {
	panic("wire pin: pinAppsLifecycle.GetApp must not be reached")
}
func (pinAppsLifecycle) Start(ctx context.Context, actorID, uid string) (AppRuntimeView, error) {
	panic("wire pin: pinAppsLifecycle.Start must not be reached")
}
func (pinAppsLifecycle) Stop(ctx context.Context, actorID, uid string) (AppRuntimeView, error) {
	panic("wire pin: pinAppsLifecycle.Stop must not be reached")
}
func (pinAppsLifecycle) ObserveRuntime(ctx context.Context, uid string) (AppRuntimeView, error) {
	panic("wire pin: pinAppsLifecycle.ObserveRuntime must not be reached")
}
func (pinAppsLifecycle) AppLogs(ctx context.Context, uid, service string, tail int) (AppLogsView, error) {
	panic("wire pin: pinAppsLifecycle.AppLogs must not be reached")
}
func (pinAppsLifecycle) Upgrade(ctx context.Context, actorID, uid string, expectedVersion int64, confirmUpgrade bool) (AppRuntimeView, error) {
	panic("wire pin: pinAppsLifecycle.Upgrade must not be reached")
}
func (pinAppsLifecycle) Uninstall(ctx context.Context, actorID, uid string, expectedVersion int64) (AppView, error) {
	panic("wire pin: pinAppsLifecycle.Uninstall must not be reached")
}
func (pinAppsLifecycle) DeleteData(ctx context.Context, actorID, uid string, expectedVersion int64, confirmDataLoss bool) (AppView, error) {
	panic("wire pin: pinAppsLifecycle.DeleteData must not be reached")
}
func (pinAppsLifecycle) TakeOver(ctx context.Context, actorID, uid string, expectedVersion int64, confirmTakeover, acceptSecurityDeviations bool) (AppView, error) {
	panic("wire pin: pinAppsLifecycle.TakeOver must not be reached")
}
func (pinAppsLifecycle) AppCompose(ctx context.Context, uid string) (AppComposeView, error) {
	panic("wire pin: pinAppsLifecycle.AppCompose must not be reached")
}
func (pinAppsLifecycle) ObserveComposeDrift(ctx context.Context, uid string) (AppDriftView, error) {
	panic("wire pin: pinAppsLifecycle.ObserveComposeDrift must not be reached")
}
func (pinAppsLifecycle) AcknowledgeCompose(ctx context.Context, actorID, uid string, expectedVersion int64, acceptSecurityDeviations bool) (AppView, error) {
	panic("wire pin: pinAppsLifecycle.AcknowledgeCompose must not be reached")
}
func (pinAppsLifecycle) ListVolumes(ctx context.Context, uid string) ([]AppDataMappingView, error) {
	panic("wire pin: pinAppsLifecycle.ListVolumes must not be reached")
}
func (pinAppsLifecycle) AddVolume(ctx context.Context, actorID, uid string, req AppVolumeMappingRequest) (AppDataMappingView, error) {
	panic("wire pin: pinAppsLifecycle.AddVolume must not be reached")
}
func (pinAppsLifecycle) RemoveVolume(ctx context.Context, actorID, uid, volumeUID string) error {
	panic("wire pin: pinAppsLifecycle.RemoveVolume must not be reached")
}
func (pinAppsLifecycle) ObserveVolumeMounts(ctx context.Context, uid string) (AppVolumeMountsView, error) {
	panic("wire pin: pinAppsLifecycle.ObserveVolumeMounts must not be reached")
}

// pinExternalDiscoverySurface 实装 ExternalDiscoverySurface(触达即 panic)。
type pinExternalDiscovery struct{}

func (pinExternalDiscovery) DiscoverExternal(ctx context.Context) (ExternalCandidatesView, error) {
	panic("wire pin: pinExternalDiscovery.DiscoverExternal must not be reached")
}
func (pinExternalDiscovery) ImportRunning(ctx context.Context, actorID string, req ExternalImportRequest) (AppView, error) {
	panic("wire pin: pinExternalDiscovery.ImportRunning must not be reached")
}

// pinAuditStore 实装 AuditStore(触达即 panic)。
type pinAuditStore struct{}

func (pinAuditStore) ListAuditEvents(ctx context.Context, q AuditListQuery) ([]AuditEvent, bool, error) {
	panic("wire pin: pinAuditStore.ListAuditEvents must not be reached")
}

// pinBackupSurface 实装 BackupSurface(触达即 panic)。
type pinBackupSurface struct{}

func (pinBackupSurface) ListTasks(ctx context.Context) ([]BackupTaskView, error) {
	panic("wire pin: pinBackupSurface.ListTasks must not be reached")
}
func (pinBackupSurface) ListPoints(ctx context.Context, taskUID string) ([]BackupPointView, error) {
	panic("wire pin: pinBackupSurface.ListPoints must not be reached")
}
func (pinBackupSurface) PreviewRestore(ctx context.Context, pointUID string, plan BackupRestorePlan) (RestorePreviewView, error) {
	panic("wire pin: pinBackupSurface.PreviewRestore must not be reached")
}
func (pinBackupSurface) SubmitRestore(ctx context.Context, principal, pointUID, idempotencyKey string, plan BackupRestorePlan) (RestoreSubmitView, error) {
	panic("wire pin: pinBackupSurface.SubmitRestore must not be reached")
}
func (pinBackupSurface) SubmitVerify(ctx context.Context, principal, pointUID, idempotencyKey, level string) (BackupOperationView, error) {
	panic("wire pin: pinBackupSurface.SubmitVerify must not be reached")
}

func (pinBackupSurface) SubmitRun(ctx context.Context, principal, taskUID, idempotencyKey string) (BackupOperationView, error) {
	panic("wire pin: pinBackupSurface.SubmitRun must not be reached")
}
func (pinBackupSurface) LatestVerifyEvidence(ctx context.Context, pointUID, level string) (BackupVerifyEvidenceView, bool, error) {
	panic("wire pin: pinBackupSurface.LatestVerifyEvidence must not be reached")
}
func (pinBackupSurface) ListOrphans(ctx context.Context, taskUID string) ([]BackupOrphanView, int, error) {
	panic("wire pin: pinBackupSurface.ListOrphans must not be reached")
}
func (pinBackupSurface) ReclaimOrphans(ctx context.Context, principal, taskUID, idempotencyKey string) (BackupOperationView, error) {
	panic("wire pin: pinBackupSurface.ReclaimOrphans must not be reached")
}
func (pinBackupSurface) ConfirmOrphanReclaim(ctx context.Context, principal, opUID string) (BackupOperationView, error) {
	panic("wire pin: pinBackupSurface.ConfirmOrphanReclaim must not be reached")
}
func (pinBackupSurface) ResubmitGC(ctx context.Context, principal, taskUID, failedOpUID, idempotencyKey string) (BackupOperationView, error) {
	panic("wire pin: pinBackupSurface.ResubmitGC must not be reached")
}
func (pinBackupSurface) ConfirmGCResubmit(ctx context.Context, principal, opUID string) (BackupOperationView, error) {
	panic("wire pin: pinBackupSurface.ConfirmGCResubmit must not be reached")
}

// pinCatalogSurface 实装 CatalogSurface(触达即 panic)。
type pinCatalogSurface struct{}

func (pinCatalogSurface) ListSources(ctx context.Context) ([]CatalogSourceView, error) {
	panic("wire pin: pinCatalogSurface.ListSources must not be reached")
}
func (pinCatalogSurface) AddSource(ctx context.Context, actorID, name, url string) (CatalogSourceView, error) {
	panic("wire pin: pinCatalogSurface.AddSource must not be reached")
}
func (pinCatalogSurface) RemoveSource(ctx context.Context, actorID, uid string) error {
	panic("wire pin: pinCatalogSurface.RemoveSource must not be reached")
}
func (pinCatalogSurface) ListEntries(ctx context.Context, sourceUID, localePreference string) ([]CatalogEntryView, error) {
	panic("wire pin: pinCatalogSurface.ListEntries must not be reached")
}
func (pinCatalogSurface) Install(ctx context.Context, actorID string, req CatalogInstallRequest) (CatalogInstallResponse, error) {
	panic("wire pin: pinCatalogSurface.Install must not be reached")
}

// pinCatalogAppsLister 实装 CatalogAppsLister(触达即 panic)。
type pinCatalogAppsLister struct{}

func (pinCatalogAppsLister) ListApps(ctx context.Context) ([]CatalogAppView, error) {
	panic("wire pin: pinCatalogAppsLister.ListApps must not be reached")
}

// pinCertStore 实装 CertStore(触达即 panic)。
type pinCertStore struct{}

func (pinCertStore) Inspect(ctx context.Context) (CertState, error) {
	panic("wire pin: pinCertStore.Inspect must not be reached")
}
func (pinCertStore) RotateSelfSigned(ctx context.Context, actor string) (CertState, error) {
	panic("wire pin: pinCertStore.RotateSelfSigned must not be reached")
}
func (pinCertStore) Import(ctx context.Context, actor string, certificatePEM, privateKeyPEM []byte) (CertState, error) {
	panic("wire pin: pinCertStore.Import must not be reached")
}
func (pinCertStore) Rollback(ctx context.Context, actor, target string) (CertState, error) {
	panic("wire pin: pinCertStore.Rollback must not be reached")
}

// pinExternalBackupDiscoverySurface 实装 ExternalBackupDiscoverySurface(触达即 panic)。
type pinExternalBackupDiscoverySurface struct{}

func (pinExternalBackupDiscoverySurface) ScanExternalBackups(ctx context.Context) (ExternalDiscoveriesView, error) {
	panic("wire pin: pinExternalBackupDiscoverySurface.ScanExternalBackups must not be reached")
}
func (pinExternalBackupDiscoverySurface) ImportDiscoveredBackup(ctx context.Context, uid, name string) (BackupTaskView, error) {
	panic("wire pin: pinExternalBackupDiscoverySurface.ImportDiscoveredBackup must not be reached")
}

// pinExternalSurface 实装 ExternalSurface(触达即 panic)。
type pinExternalSurface struct{}

func (pinExternalSurface) ListExternalRepos(ctx context.Context) ([]ExternalRepoView, error) {
	panic("wire pin: pinExternalSurface.ListExternalRepos must not be reached")
}
func (pinExternalSurface) RegisterExternalRepo(ctx context.Context, principal, idempotencyKey, engine, location, password, s3AccessKeyID, s3SecretKey string) (ExternalRepoView, error) {
	panic("wire pin: pinExternalSurface.RegisterExternalRepo must not be reached")
}
func (pinExternalSurface) GetExternalRepo(ctx context.Context, repoUID string) (ExternalRepoView, error) {
	panic("wire pin: pinExternalSurface.GetExternalRepo must not be reached")
}
func (pinExternalSurface) DeleteExternalRepo(ctx context.Context, principal, repoUID string) error {
	panic("wire pin: pinExternalSurface.DeleteExternalRepo must not be reached")
}
func (pinExternalSurface) VerifyExternalRepo(ctx context.Context, principal, repoUID string) (ExternalRepoView, error) {
	panic("wire pin: pinExternalSurface.VerifyExternalRepo must not be reached")
}
func (pinExternalSurface) ListExternalSnapshots(ctx context.Context, repoUID string) ([]ExternalSnapshotView, error) {
	panic("wire pin: pinExternalSurface.ListExternalSnapshots must not be reached")
}
func (pinExternalSurface) ReadExternalEntries(ctx context.Context, repoUID, snapshotID, dir string) (ExternalEntriesView, error) {
	panic("wire pin: pinExternalSurface.ReadExternalEntries must not be reached")
}
func (pinExternalSurface) PreviewExternalRestore(ctx context.Context, repoUID, snapshotID, targetRootID, targetRel string) (ExternalRestorePreviewView, error) {
	panic("wire pin: pinExternalSurface.PreviewExternalRestore must not be reached")
}
func (pinExternalSurface) SubmitExternalRestore(ctx context.Context, principal, idempotencyKey, repoUID, snapshotID, targetRootID, targetRel string) (ExternalRestoreSubmitView, error) {
	panic("wire pin: pinExternalSurface.SubmitExternalRestore must not be reached")
}

// pinFileGateway 实装 FileGateway(触达即 panic)。
type pinFileGateway struct{}

func (pinFileGateway) StatObject(ctx context.Context, rootID, rel string) (ObjectInfo, ObjectIdentity, error) {
	panic("wire pin: pinFileGateway.StatObject must not be reached")
}
func (pinFileGateway) OpenObject(ctx context.Context, rootID, rel string) (ObjectHandle, error) {
	panic("wire pin: pinFileGateway.OpenObject must not be reached")
}
func (pinFileGateway) ListDir(ctx context.Context, rootID, rel, after string, limit int) (entries []DirEntry, nextAfter string, complete bool, dirID ObjectIdentity, err error) {
	panic("wire pin: pinFileGateway.ListDir must not be reached")
}

// pinPreviewSurface 实装 PreviewSurface(触达即 panic)。
type pinPreviewSurface struct{}

func (pinPreviewSurface) Capabilities() PreviewCapabilities {
	panic("wire pin: pinPreviewSurface.Capabilities must not be reached")
}
func (pinPreviewSurface) Classify(ctx context.Context, src PreviewSource) (PreviewKind, string, error) {
	panic("wire pin: pinPreviewSurface.Classify must not be reached")
}
func (pinPreviewSurface) Thumbnail(ctx context.Context, src PreviewSource) ([]byte, error) {
	panic("wire pin: pinPreviewSurface.Thumbnail must not be reached")
}
func (pinPreviewSurface) TextSample(ctx context.Context, src PreviewSource) ([]byte, error) {
	panic("wire pin: pinPreviewSurface.TextSample must not be reached")
}

// pinFilesReadAuthorizer 实装 FilesReadAuthorizer(触达即 panic)。
type pinFilesReadAuthorizer struct{}

func (pinFilesReadAuthorizer) Authorize(ctx context.Context, principal, action, rootID, rel string) error {
	panic("wire pin: pinFilesReadAuthorizer.Authorize must not be reached")
}

func (pinFilesReadAuthorizer) AuthorizeRoot(ctx context.Context, principal, action, rootID string) error {
	panic("wire pin: pinFilesReadAuthorizer.AuthorizeRoot must not be reached")
}

// pinFilesRootsSource 实装 FilesRootsSource(触达即 panic)。
type pinFilesRootsSource struct{}

func (pinFilesRootsSource) ListRoots(ctx context.Context, principal string) ([]FilesRootEntry, error) {
	panic("wire pin: pinFilesRootsSource.ListRoots must not be reached")
}

// pinHostReader 实装 HostReader(触达即 panic)。
type pinHostReader struct{}

func (pinHostReader) ReadHost(ctx context.Context) (HostView, error) {
	panic("wire pin: pinHostReader.ReadHost must not be reached")
}

// pinIdentityAdminSurface 实装 IdentityAdminSurface(触达即 panic)。
type pinIdentityAdminSurface struct{}

func (pinIdentityAdminSurface) ListUserAccounts(ctx context.Context, includeApps bool) ([]UserAccountView, error) {
	panic("wire pin: pinIdentityAdminSurface.ListUserAccounts must not be reached")
}
func (pinIdentityAdminSurface) CreateUserAccount(ctx context.Context, actorUID, name, role string) (PrincipalView, error) {
	panic("wire pin: pinIdentityAdminSurface.CreateUserAccount must not be reached")
}
func (pinIdentityAdminSurface) SetUserRole(ctx context.Context, actorUID, uid, role string) (previousRole string, err error) {
	panic("wire pin: pinIdentityAdminSurface.SetUserRole must not be reached")
}
func (pinIdentityAdminSurface) SetUserState(ctx context.Context, actorUID, uid, state string) error {
	panic("wire pin: pinIdentityAdminSurface.SetUserState must not be reached")
}
func (pinIdentityAdminSurface) UserDeletionHoldings(ctx context.Context, uid string) (UserDeletionHoldingsView, error) {
	panic("wire pin: pinIdentityAdminSurface.UserDeletionHoldings must not be reached")
}
func (pinIdentityAdminSurface) DeleteUserAccount(ctx context.Context, actorUID, uid, mode, targetUID string) error {
	panic("wire pin: pinIdentityAdminSurface.DeleteUserAccount must not be reached")
}
func (pinIdentityAdminSurface) InvalidateUserIdentity(ctx context.Context, actorUID, uid string) (PrincipalView, error) {
	panic("wire pin: pinIdentityAdminSurface.InvalidateUserIdentity must not be reached")
}
func (pinIdentityAdminSurface) ListGroups(ctx context.Context) ([]GroupView, error) {
	panic("wire pin: pinIdentityAdminSurface.ListGroups must not be reached")
}
func (pinIdentityAdminSurface) CreateGroup(ctx context.Context, actorUID, name string) (GroupView, error) {
	panic("wire pin: pinIdentityAdminSurface.CreateGroup must not be reached")
}
func (pinIdentityAdminSurface) GroupMembers(ctx context.Context, groupUID string) ([]GroupMemberView, error) {
	panic("wire pin: pinIdentityAdminSurface.GroupMembers must not be reached")
}
func (pinIdentityAdminSurface) AddGroupMember(ctx context.Context, actorUID, groupUID, memberUID string) error {
	panic("wire pin: pinIdentityAdminSurface.AddGroupMember must not be reached")
}
func (pinIdentityAdminSurface) RemoveGroupMember(ctx context.Context, actorUID, groupUID, memberUID string) error {
	panic("wire pin: pinIdentityAdminSurface.RemoveGroupMember must not be reached")
}

// pinProtocolAccountAdminSurface 实装 ProtocolAccountAdminSurface(触达即 panic)。
type pinProtocolAccountAdmin struct{}

func (pinProtocolAccountAdmin) ListIdentityAccounts(ctx context.Context, includeApps bool) ([]UserAccountView, error) {
	panic("wire pin: pinProtocolAccountAdmin.ListIdentityAccounts must not be reached")
}
func (pinProtocolAccountAdmin) CreateProtocolAccount(ctx context.Context, name string) (PrincipalView, error) {
	panic("wire pin: pinProtocolAccountAdmin.CreateProtocolAccount must not be reached")
}
func (pinProtocolAccountAdmin) AccountType(ctx context.Context, uid string) (string, error) {
	panic("wire pin: pinProtocolAccountAdmin.AccountType must not be reached")
}
func (pinProtocolAccountAdmin) SetProtocolAccountState(ctx context.Context, uid, state string) (SMBAccountEffectView, error) {
	panic("wire pin: pinProtocolAccountAdmin.SetProtocolAccountState must not be reached")
}
func (pinProtocolAccountAdmin) ProtocolDeletionHoldings(ctx context.Context, uid string) (UserDeletionHoldingsView, error) {
	panic("wire pin: pinProtocolAccountAdmin.ProtocolDeletionHoldings must not be reached")
}
func (pinProtocolAccountAdmin) DeleteProtocolAccount(ctx context.Context, uid, mode, targetUID string) error {
	panic("wire pin: pinProtocolAccountAdmin.DeleteProtocolAccount must not be reached")
}
func (pinProtocolAccountAdmin) SupplySMBAccount(ctx context.Context, uid, password string) (SMBAccountEffectView, error) {
	panic("wire pin: pinProtocolAccountAdmin.SupplySMBAccount must not be reached")
}
func (pinProtocolAccountAdmin) WithdrawSMBAccount(ctx context.Context, uid string) (SMBAccountEffectView, error) {
	panic("wire pin: pinProtocolAccountAdmin.WithdrawSMBAccount must not be reached")
}

// pinCredentialAdminSurface 实装 CredentialAdminSurface(触达即 panic)。
type pinCredentialAdmin struct{}

func (pinCredentialAdmin) EstablishCredential(ctx context.Context, actorUID, uid, password string) (epoch int64, established bool, err error) {
	panic("wire pin: pinCredentialAdmin.EstablishCredential must not be reached")
}
func (pinCredentialAdmin) CredentialEstablished(ctx context.Context, uid string) (bool, error) {
	panic("wire pin: pinCredentialAdmin.CredentialEstablished must not be reached")
}

// pinIdentityActionAuditor 实装 IdentityActionAuditor(触达即 panic)。
type pinIdentityActionAuditor struct{}

func (pinIdentityActionAuditor) RecordIdentityAction(ctx context.Context, actorUID, action, target string, result IdentityActionResult, details map[string]string) {
	panic("wire pin: pinIdentityActionAuditor.RecordIdentityAction must not be reached")
}

// pinExternalIdentitySurface 实装 ExternalIdentitySurface(触达即 panic)。
type pinExternalIdentity struct{}

func (pinExternalIdentity) ObserveHostUsers(ctx context.Context) ([]HostUserView, error) {
	panic("wire pin: pinExternalIdentity.ObserveHostUsers must not be reached")
}
func (pinExternalIdentity) ExternalUserImportSuggestions(ctx context.Context) ([]ImportSuggestionView, error) {
	panic("wire pin: pinExternalIdentity.ExternalUserImportSuggestions must not be reached")
}
func (pinExternalIdentity) ImportExternalUser(ctx context.Context, name, role string) (ImportedPrincipalView, error) {
	panic("wire pin: pinExternalIdentity.ImportExternalUser must not be reached")
}

// pinSystemLogsStore 实装 SystemLogsStore(触达即 panic)。
type pinSystemLogsStore struct{}

func (pinSystemLogsStore) ListSystemLogs(ctx context.Context, q SystemLogsQuery) (SystemLogPage, error) {
	panic("wire pin: pinSystemLogsStore.ListSystemLogs must not be reached")
}

// pinMediaBackend 实装 MediaBackend(触达即 panic)。
type pinMediaBackend struct{}

func (pinMediaBackend) MediaHome(ctx context.Context, auth MediaAuth) (MediaHomeView, error) {
	panic("wire pin: pinMediaBackend.MediaHome must not be reached")
}
func (pinMediaBackend) MediaLibraries(ctx context.Context, auth MediaAuth) ([]MediaLibraryView, error) {
	panic("wire pin: pinMediaBackend.MediaLibraries must not be reached")
}
func (pinMediaBackend) MediaCreateLibrary(ctx context.Context, auth MediaAuth, name, collectionType string, folders []MediaLibraryFolder) (MediaLibraryView, error) {
	panic("wire pin: pinMediaBackend.MediaCreateLibrary must not be reached")
}
func (pinMediaBackend) MediaUpdateLibraryACL(ctx context.Context, auth MediaAuth, libraryUID string, allowedPrincipals []string) (MediaLibraryView, error) {
	panic("wire pin: pinMediaBackend.MediaUpdateLibraryACL must not be reached")
}
func (pinMediaBackend) MediaDeleteLibrary(ctx context.Context, auth MediaAuth, libraryUID string) error {
	panic("wire pin: pinMediaBackend.MediaDeleteLibrary must not be reached")
}
func (pinMediaBackend) MediaScanLibrary(ctx context.Context, auth MediaAuth, libraryUID string) (MediaScanState, error) {
	panic("wire pin: pinMediaBackend.MediaScanLibrary must not be reached")
}
func (pinMediaBackend) MediaScanStatus(ctx context.Context, auth MediaAuth) (MediaScanState, error) {
	panic("wire pin: pinMediaBackend.MediaScanStatus must not be reached")
}
func (pinMediaBackend) MediaItems(ctx context.Context, auth MediaAuth, f MediaItemsFilter) (MediaItemsPage, error) {
	panic("wire pin: pinMediaBackend.MediaItems must not be reached")
}
func (pinMediaBackend) MediaItem(ctx context.Context, auth MediaAuth, itemID string) (MediaItemView, error) {
	panic("wire pin: pinMediaBackend.MediaItem must not be reached")
}
func (pinMediaBackend) MediaSearch(ctx context.Context, auth MediaAuth, term string) ([]MediaItemView, error) {
	panic("wire pin: pinMediaBackend.MediaSearch must not be reached")
}
func (pinMediaBackend) MediaSetFavorite(ctx context.Context, auth MediaAuth, itemID string, on bool) (bool, error) {
	panic("wire pin: pinMediaBackend.MediaSetFavorite must not be reached")
}
func (pinMediaBackend) MediaSetPlayed(ctx context.Context, auth MediaAuth, itemID string, on bool) (bool, error) {
	panic("wire pin: pinMediaBackend.MediaSetPlayed must not be reached")
}
func (pinMediaBackend) MediaPreparePlayback(ctx context.Context, auth MediaAuth, itemID string, req MediaPlaybackRequest) (MediaPlaybackPlan, error) {
	panic("wire pin: pinMediaBackend.MediaPreparePlayback must not be reached")
}
func (pinMediaBackend) MediaStartPlayback(ctx context.Context, auth MediaAuth, itemID string, r MediaPlaybackReport) error {
	panic("wire pin: pinMediaBackend.MediaStartPlayback must not be reached")
}
func (pinMediaBackend) MediaPlaybackProgress(ctx context.Context, auth MediaAuth, itemID string, r MediaPlaybackReport) error {
	panic("wire pin: pinMediaBackend.MediaPlaybackProgress must not be reached")
}
func (pinMediaBackend) MediaStopPlayback(ctx context.Context, auth MediaAuth, itemID string, r MediaPlaybackReport) error {
	panic("wire pin: pinMediaBackend.MediaStopPlayback must not be reached")
}
func (pinMediaBackend) ServeMediaResource(w http.ResponseWriter, r *http.Request, auth MediaAuth, ticket string) error {
	panic("wire pin: pinMediaBackend.ServeMediaResource must not be reached")
}

// pinNativeServicesSurface 实装 NativeServicesSurface(触达即 panic)。
type pinNativeSurface struct{}

func (pinNativeSurface) ListServices(ctx context.Context) ([]NativeServiceView, error) {
	panic("wire pin: pinNativeSurface.ListServices must not be reached")
}
func (pinNativeSurface) RegisterService(ctx context.Context, actorID, unit, binary string) (NativeServiceView, error) {
	panic("wire pin: pinNativeSurface.RegisterService must not be reached")
}
func (pinNativeSurface) ServiceState(ctx context.Context, uid string) (NativeServiceStateView, error) {
	panic("wire pin: pinNativeSurface.ServiceState must not be reached")
}
func (pinNativeSurface) StartService(ctx context.Context, actorID, uid string) (NativeServiceControlView, error) {
	panic("wire pin: pinNativeSurface.StartService must not be reached")
}
func (pinNativeSurface) StopService(ctx context.Context, actorID, uid string) (NativeServiceControlView, error) {
	panic("wire pin: pinNativeSurface.StopService must not be reached")
}
func (pinNativeSurface) ServiceImpact(ctx context.Context, uid, action string) (NativeServiceImpactView, error) {
	panic("wire pin: pinNativeSurface.ServiceImpact must not be reached")
}
func (pinNativeSurface) RetireService(ctx context.Context, actorID, uid string) (NativeServiceRetireView, error) {
	panic("wire pin: pinNativeSurface.RetireService must not be reached")
}

// pinNetworkFacade 实装 NetworkFacade(触达即 panic)。
type pinNetworkFacade struct{}

func (pinNetworkFacade) Observe(ctx context.Context) (NetworkObservation, error) {
	panic("wire pin: pinNetworkFacade.Observe must not be reached")
}
func (pinNetworkFacade) PreviewChanges(ctx context.Context, intents []NetworkIntentSpec) (NetworkPreview, error) {
	panic("wire pin: pinNetworkFacade.PreviewChanges must not be reached")
}
func (pinNetworkFacade) ApplyChanges(ctx context.Context, intents []NetworkIntentSpec, confirm bool, actor string) (NetworkApplyResult, error) {
	panic("wire pin: pinNetworkFacade.ApplyChanges must not be reached")
}
func (pinNetworkFacade) ConfirmChange(ctx context.Context, planDigest string) (NetworkConfirmResult, error) {
	panic("wire pin: pinNetworkFacade.ConfirmChange must not be reached")
}
func (pinNetworkFacade) PendingChange(ctx context.Context) (*NetworkPendingRollback, error) {
	panic("wire pin: pinNetworkFacade.PendingChange must not be reached")
}

// pinNotificationStore 实装 NotificationStore(触达即 panic)。
type pinNotificationStore struct{}

func (pinNotificationStore) ListNotifications(ctx context.Context, recipient string, q NotificationListQuery) (records []NotificationRecord, hasMore bool, err error) {
	panic("wire pin: pinNotificationStore.ListNotifications must not be reached")
}
func (pinNotificationStore) CountUnreadNotifications(ctx context.Context, recipient string) (int, error) {
	panic("wire pin: pinNotificationStore.CountUnreadNotifications must not be reached")
}
func (pinNotificationStore) MarkNotificationRead(ctx context.Context, uid, recipient string, at time.Time) error {
	panic("wire pin: pinNotificationStore.MarkNotificationRead must not be reached")
}

// pinNotificationRequeue 实装 NotificationRequeueSurface(naslo-n6fcc,
// 触达即 panic;矩阵 403 腿在门处拒绝,到不了域面)。
type pinNotificationRequeue struct{}

func (pinNotificationRequeue) RequeueNotification(ctx context.Context, uid, actorUID, reason string) error {
	panic("wire pin: pinNotificationRequeue.RequeueNotification must not be reached")
}

// pinNotificationChannelRegistry 实装 NotificationChannelRegistry(触达即 panic)。
type pinNotificationChannelRegistry struct{}

func (pinNotificationChannelRegistry) ListChannels(ctx context.Context) ([]string, error) {
	panic("wire pin: pinNotificationChannelRegistry.ListChannels must not be reached")
}

// pinOperationsSurface 实装 OperationsSurface(触达即 panic)。
type pinOperationsSurface struct{}

func (pinOperationsSurface) ListOperations(ctx context.Context, scope OperationsScope, q OperationListQuery) (ops []OperationView, hasMore bool, err error) {
	panic("wire pin: pinOperationsSurface.ListOperations must not be reached")
}
func (pinOperationsSurface) GetOperation(ctx context.Context, scope OperationsScope, uid string) (OperationView, error) {
	panic("wire pin: pinOperationsSurface.GetOperation must not be reached")
}
func (pinOperationsSurface) CancelOperation(ctx context.Context, scope OperationsScope, uid, idempotencyKey string) (OperationView, error) {
	panic("wire pin: pinOperationsSurface.CancelOperation must not be reached")
}

func (pinOperationsSurface) ConfirmOperation(ctx context.Context, scope OperationsScope, uid string) (OperationView, error) {
	panic("wire pin: pinOperationsSurface.ConfirmOperation must not be reached")
}

// pinPasskeyCredentialManager 实装 PasskeyCredentialManager(触达即 panic)。
type pinPasskeyManager struct{}

func (pinPasskeyManager) BeginPasskeyRegistration(uid string, now time.Time) (publicKeyOptions json.RawMessage, err error) {
	panic("wire pin: pinPasskeyManager.BeginPasskeyRegistration must not be reached")
}
func (pinPasskeyManager) FinishPasskeyRegistration(uid, label string, response []byte, now time.Time) (credentialID string, credentialEpoch int64, err error) {
	panic("wire pin: pinPasskeyManager.FinishPasskeyRegistration must not be reached")
}
func (pinPasskeyManager) RemovePasskey(uid, credentialID string, now time.Time) (credentialEpoch int64, err error) {
	panic("wire pin: pinPasskeyManager.RemovePasskey must not be reached")
}
func (pinPasskeyManager) ListPasskeys(uid string) ([]PasskeyDevice, error) {
	panic("wire pin: pinPasskeyManager.ListPasskeys must not be reached")
}

// pinPasskeyLoginVerifier 实装 PasskeyLoginVerifier(触达即 panic)。
type pinPasskeyLoginVerifier struct{}

func (pinPasskeyLoginVerifier) BeginPasskeyLogin(now time.Time) (publicKeyOptions json.RawMessage, err error) {
	panic("wire pin: pinPasskeyLoginVerifier.BeginPasskeyLogin must not be reached")
}
func (pinPasskeyLoginVerifier) FinishPasskeyLogin(response []byte, now time.Time) (creds PasskeyCredentials, ok bool, err error) {
	panic("wire pin: pinPasskeyLoginVerifier.FinishPasskeyLogin must not be reached")
}

// pinPhotosBackend 实装 PhotosBackend(触达即 panic)。
type pinPhotosBackend struct{}

func (pinPhotosBackend) PhotosTimelineBuckets(ctx context.Context, auth PhotosAuth, f PhotosTimelineFilter) ([]PhotosTimelineBucketView, error) {
	panic("wire pin: pinPhotosBackend.PhotosTimelineBuckets must not be reached")
}
func (pinPhotosBackend) PhotosTimelineBucket(ctx context.Context, auth PhotosAuth, timeBucket string, f PhotosTimelineFilter) (PhotosTimelineBucketView, error) {
	panic("wire pin: pinPhotosBackend.PhotosTimelineBucket must not be reached")
}
func (pinPhotosBackend) PhotosAsset(ctx context.Context, auth PhotosAuth, assetID string) (PhotosAssetView, error) {
	panic("wire pin: pinPhotosBackend.PhotosAsset must not be reached")
}
func (pinPhotosBackend) ServePhotosThumbnail(w http.ResponseWriter, r *http.Request, auth PhotosAuth, assetID, size string) error {
	panic("wire pin: pinPhotosBackend.ServePhotosThumbnail must not be reached")
}
func (pinPhotosBackend) ServePhotosOriginal(w http.ResponseWriter, r *http.Request, auth PhotosAuth, assetID string) error {
	panic("wire pin: pinPhotosBackend.ServePhotosOriginal must not be reached")
}
func (pinPhotosBackend) ServePhotosVideo(w http.ResponseWriter, r *http.Request, auth PhotosAuth, assetID string) error {
	panic("wire pin: pinPhotosBackend.ServePhotosVideo must not be reached")
}
func (pinPhotosBackend) PhotosUpdateAssets(ctx context.Context, auth PhotosAuth, assetIDs []string, u PhotosAssetUpdate) error {
	panic("wire pin: pinPhotosBackend.PhotosUpdateAssets must not be reached")
}
func (pinPhotosBackend) PhotosUpdateAsset(ctx context.Context, auth PhotosAuth, assetID string, u PhotosAssetUpdate) (PhotosAssetView, error) {
	panic("wire pin: pinPhotosBackend.PhotosUpdateAsset must not be reached")
}
func (pinPhotosBackend) PhotosTrashAssets(ctx context.Context, auth PhotosAuth, assetIDs []string) error {
	panic("wire pin: pinPhotosBackend.PhotosTrashAssets must not be reached")
}
func (pinPhotosBackend) PhotosUploadCheck(ctx context.Context, auth PhotosAuth, req PhotosUploadCheckRequest) (PhotosUploadCheckResult, error) {
	panic("wire pin: pinPhotosBackend.PhotosUploadCheck must not be reached")
}
func (pinPhotosBackend) PhotosUpload(ctx context.Context, auth PhotosAuth, meta PhotosUploadMeta, contentType string, body io.Reader) (PhotosUploadResult, error) {
	panic("wire pin: pinPhotosBackend.PhotosUpload must not be reached")
}
func (pinPhotosBackend) PhotosAlbums(ctx context.Context, auth PhotosAuth) ([]PhotosAlbumView, error) {
	panic("wire pin: pinPhotosBackend.PhotosAlbums must not be reached")
}
func (pinPhotosBackend) PhotosCreateAlbum(ctx context.Context, auth PhotosAuth, name, description string) (PhotosAlbumView, error) {
	panic("wire pin: pinPhotosBackend.PhotosCreateAlbum must not be reached")
}
func (pinPhotosBackend) PhotosAlbum(ctx context.Context, auth PhotosAuth, albumID string) (PhotosAlbumView, error) {
	panic("wire pin: pinPhotosBackend.PhotosAlbum must not be reached")
}
func (pinPhotosBackend) PhotosUpdateAlbum(ctx context.Context, auth PhotosAuth, albumID string, name, description *string) (PhotosAlbumView, error) {
	panic("wire pin: pinPhotosBackend.PhotosUpdateAlbum must not be reached")
}
func (pinPhotosBackend) PhotosDeleteAlbum(ctx context.Context, auth PhotosAuth, albumID string) error {
	panic("wire pin: pinPhotosBackend.PhotosDeleteAlbum must not be reached")
}
func (pinPhotosBackend) PhotosAddAlbumAssets(ctx context.Context, auth PhotosAuth, albumID string, assetIDs []string) (PhotosAlbumView, []PhotosAlbumAssetResultView, error) {
	panic("wire pin: pinPhotosBackend.PhotosAddAlbumAssets must not be reached")
}
func (pinPhotosBackend) PhotosRemoveAlbumAssets(ctx context.Context, auth PhotosAuth, albumID string, assetIDs []string) (PhotosAlbumView, []PhotosAlbumAssetResultView, error) {
	panic("wire pin: pinPhotosBackend.PhotosRemoveAlbumAssets must not be reached")
}
func (pinPhotosBackend) PhotosAlbumShareUsers(ctx context.Context, auth PhotosAuth, albumID string) ([]PhotosAlbumShareUserView, error) {
	panic("wire pin: pinPhotosBackend.PhotosAlbumShareUsers must not be reached")
}
func (pinPhotosBackend) PhotosShareAlbum(ctx context.Context, auth PhotosAuth, albumID, userID, role string) (PhotosAlbumView, string, error) {
	panic("wire pin: pinPhotosBackend.PhotosShareAlbum must not be reached")
}
func (pinPhotosBackend) PhotosUnshareAlbum(ctx context.Context, auth PhotosAuth, albumID, userID string) (PhotosAlbumView, string, error) {
	panic("wire pin: pinPhotosBackend.PhotosUnshareAlbum must not be reached")
}
func (pinPhotosBackend) PhotosSearch(ctx context.Context, auth PhotosAuth, f PhotosSearchFilter) (PhotosSearchResult, error) {
	panic("wire pin: pinPhotosBackend.PhotosSearch must not be reached")
}
func (pinPhotosBackend) PhotosPeople(ctx context.Context, auth PhotosAuth) ([]PhotosPersonView, error) {
	panic("wire pin: pinPhotosBackend.PhotosPeople must not be reached")
}
func (pinPhotosBackend) PhotosPerson(ctx context.Context, auth PhotosAuth, personID string) (PhotosPersonView, error) {
	panic("wire pin: pinPhotosBackend.PhotosPerson must not be reached")
}
func (pinPhotosBackend) PhotosMemories(ctx context.Context, auth PhotosAuth) ([]PhotosMemoryView, error) {
	panic("wire pin: pinPhotosBackend.PhotosMemories must not be reached")
}
func (pinPhotosBackend) PhotosMap(ctx context.Context, auth PhotosAuth) ([]PhotosMapMarkerView, error) {
	panic("wire pin: pinPhotosBackend.PhotosMap must not be reached")
}
func (pinPhotosBackend) PhotosLibraries(ctx context.Context, auth PhotosAuth) ([]PhotosLibraryView, error) {
	panic("wire pin: pinPhotosBackend.PhotosLibraries must not be reached")
}
func (pinPhotosBackend) PhotosCreateLibrary(ctx context.Context, auth PhotosAuth, req PhotosLibraryCreate) (PhotosLibraryView, error) {
	panic("wire pin: pinPhotosBackend.PhotosCreateLibrary must not be reached")
}
func (pinPhotosBackend) PhotosUpdateLibrary(ctx context.Context, auth PhotosAuth, libraryID string, req PhotosLibraryUpdate) (PhotosLibraryView, error) {
	panic("wire pin: pinPhotosBackend.PhotosUpdateLibrary must not be reached")
}
func (pinPhotosBackend) PhotosDeleteLibrary(ctx context.Context, auth PhotosAuth, libraryID string) error {
	panic("wire pin: pinPhotosBackend.PhotosDeleteLibrary must not be reached")
}
func (pinPhotosBackend) PhotosScanLibrary(ctx context.Context, auth PhotosAuth, libraryID string) (PhotosScanState, error) {
	panic("wire pin: pinPhotosBackend.PhotosScanLibrary must not be reached")
}
func (pinPhotosBackend) PhotosTrashRestore(ctx context.Context, auth PhotosAuth, assetIDs []string) error {
	panic("wire pin: pinPhotosBackend.PhotosTrashRestore must not be reached")
}
func (pinPhotosBackend) PhotosTrashEmpty(ctx context.Context, auth PhotosAuth) error {
	panic("wire pin: pinPhotosBackend.PhotosTrashEmpty must not be reached")
}

// pinProtectionOverviewSurface 实装 ProtectionOverviewSurface(触达即 panic)。
type pinProtectionOverviewSurface struct{}

func (pinProtectionOverviewSurface) ProtectionOverview(ctx context.Context, principal, spaceUid, path string) (ProtectionOverviewView, error) {
	panic("wire pin: pinProtectionOverviewSurface.ProtectionOverview must not be reached")
}

// pinPushDeviceStore 实装 PushDeviceStore(触达即 panic)。
type pinPushDeviceStore struct{}

func (pinPushDeviceStore) ListPushDevices(ctx context.Context, principal string) ([]PushDevice, error) {
	panic("wire pin: pinPushDeviceStore.ListPushDevices must not be reached")
}
func (pinPushDeviceStore) RegisterPushDevice(ctx context.Context, principal string, spec PushDeviceSpec) (PushDevice, error) {
	panic("wire pin: pinPushDeviceStore.RegisterPushDevice must not be reached")
}
func (pinPushDeviceStore) DeregisterPushDevice(ctx context.Context, principal, id string) error {
	panic("wire pin: pinPushDeviceStore.DeregisterPushDevice must not be reached")
}

// pinRuleStore 实装 RuleStore(触达即 panic)。
type pinRuleStore struct{}

func (pinRuleStore) ListNotificationRules(ctx context.Context) ([]NotificationRule, error) {
	panic("wire pin: pinRuleStore.ListNotificationRules must not be reached")
}
func (pinRuleStore) AddNotificationRule(ctx context.Context, principal string, spec NotificationRuleSpec) (NotificationRule, error) {
	panic("wire pin: pinRuleStore.AddNotificationRule must not be reached")
}
func (pinRuleStore) RemoveNotificationRule(ctx context.Context, principal, uid string) error {
	panic("wire pin: pinRuleStore.RemoveNotificationRule must not be reached")
}

// pinS3GatewaySurface 实装 S3GatewaySurface(触达即 panic)。
type pinS3GatewaySurface struct{}

func (pinS3GatewaySurface) Observation(ctx context.Context, instanceUID string) (S3GatewayObservationView, error) {
	panic("wire pin: pinS3GatewaySurface.Observation must not be reached")
}
func (pinS3GatewaySurface) ApplyPlan(ctx context.Context, instanceUID string, req S3GatewayPlanRequest, actor string) (S3GatewayPlanReceiptView, error) {
	panic("wire pin: pinS3GatewaySurface.ApplyPlan must not be reached")
}

// pinSearchSurface 实装 SearchSurface(触达即 panic)。
type pinSearchSurface struct{}

func (pinSearchSurface) EnablePolicy(ctx context.Context, actor, folderUID, spaceUID, anchorRel string) error {
	panic("wire pin: pinSearchSurface.EnablePolicy must not be reached")
}
func (pinSearchSurface) DisablePolicy(ctx context.Context, actor, folderUID string) error {
	panic("wire pin: pinSearchSurface.DisablePolicy must not be reached")
}
func (pinSearchSurface) Query(ctx context.Context, principal, raw string, folderUIDs []string, limit int) (SearchResultView, error) {
	panic("wire pin: pinSearchSurface.Query must not be reached")
}
func (pinSearchSurface) Reindex(ctx context.Context, actor, folderUID string) (SearchReindexView, error) {
	panic("wire pin: pinSearchSurface.Reindex must not be reached")
}

// pinSelftestSurface 实装 SelftestSurface(触达即 panic)。
type pinSelftestSurface struct{}

func (pinSelftestSurface) Devices(ctx context.Context) ([]SelftestDeviceView, error) {
	panic("wire pin: pinSelftestSurface.Devices must not be reached")
}
func (pinSelftestSurface) Trigger(ctx context.Context, device, kind string) (SelftestRunView, error) {
	panic("wire pin: pinSelftestSurface.Trigger must not be reached")
}
func (pinSelftestSurface) Results(ctx context.Context, device string) (SelftestLogView, error) {
	panic("wire pin: pinSelftestSurface.Results must not be reached")
}
func (pinSelftestSurface) ListSchedules(ctx context.Context) ([]SelftestScheduleView, error) {
	panic("wire pin: pinSelftestSurface.ListSchedules must not be reached")
}
func (pinSelftestSurface) AddSchedule(ctx context.Context, name, dailyAtUTC string) (SelftestScheduleView, error) {
	panic("wire pin: pinSelftestSurface.AddSchedule must not be reached")
}
func (pinSelftestSurface) DeleteSchedule(ctx context.Context, id string) error {
	panic("wire pin: pinSelftestSurface.DeleteSchedule must not be reached")
}

// pinSharingSurface 实装 SharingSurface(触达即 panic)。
type pinSharingSurface struct{}

func (pinSharingSurface) ListFolders(ctx context.Context) ([]SharingFolderView, error) {
	panic("wire pin: pinSharingSurface.ListFolders must not be reached")
}
func (pinSharingSurface) GetFolder(ctx context.Context, uid string) (SharingFolderView, error) {
	panic("wire pin: pinSharingSurface.GetFolder must not be reached")
}
func (pinSharingSurface) CreateFolder(ctx context.Context, in SharingFolderCreate) (SharingFolderView, error) {
	panic("wire pin: pinSharingSurface.CreateFolder must not be reached")
}
func (pinSharingSurface) UpdateFolder(ctx context.Context, uid string, expectedVersion int64, in SharingFolderUpdate) (SharingFolderView, error) {
	panic("wire pin: pinSharingSurface.UpdateFolder must not be reached")
}
func (pinSharingSurface) DeleteFolder(ctx context.Context, uid string, expectedVersion int64, actor string) error {
	panic("wire pin: pinSharingSurface.DeleteFolder must not be reached")
}
func (pinSharingSurface) ListBindings(ctx context.Context, folderUID string) ([]SharingBindingView, error) {
	panic("wire pin: pinSharingSurface.ListBindings must not be reached")
}
func (pinSharingSurface) CreateBinding(ctx context.Context, folderUID string, in SharingBindingCreate) (SharingBindingView, []SharingConflictWarning, error) {
	panic("wire pin: pinSharingSurface.CreateBinding must not be reached")
}
func (pinSharingSurface) EnableBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (SharingBindingView, error) {
	panic("wire pin: pinSharingSurface.EnableBinding must not be reached")
}
func (pinSharingSurface) DisableBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (SharingBindingView, error) {
	panic("wire pin: pinSharingSurface.DisableBinding must not be reached")
}
func (pinSharingSurface) FolderConflicts(ctx context.Context, folderUID string) ([]SharingConflictWarning, error) {
	panic("wire pin: pinSharingSurface.FolderConflicts must not be reached")
}
func (pinSharingSurface) DeleteBinding(ctx context.Context, folderUID, bindingUID string, expectedVersion int64) (SharingBindingDeleteView, error) {
	panic("wire pin: pinSharingSurface.DeleteBinding must not be reached")
}

// pinGerberaSurface 实装 GerberaSurface(触达即 panic)。
type pinGerberaSurface struct{}

func (pinGerberaSurface) Observation(ctx context.Context, instanceUID string) (GerberaObservationView, error) {
	panic("wire pin: pinGerberaSurface.Observation must not be reached")
}
func (pinGerberaSurface) ApplyPlan(ctx context.Context, instanceUID string, req GerberaPlanRequest, actor string) (GerberaPlanReceiptView, error) {
	panic("wire pin: pinGerberaSurface.ApplyPlan must not be reached")
}
func (pinGerberaSurface) Deploy(ctx context.Context, instanceUID string, actor string) (GerberaDeployReceiptView, error) {
	panic("wire pin: pinGerberaSurface.Deploy must not be reached")
}
func (pinGerberaSurface) Stop(ctx context.Context, instanceUID string, actor string) (GerberaDeployReceiptView, error) {
	panic("wire pin: pinGerberaSurface.Stop must not be reached")
}

// pinSnapshotSurface 实装 SnapshotSurface(触达即 panic)。
type pinSnapshotSurface struct{}

func (pinSnapshotSurface) SnapshotCapabilities(ctx context.Context) ([]SnapshotCapabilityView, error) {
	panic("wire pin: pinSnapshotSurface.SnapshotCapabilities must not be reached")
}
func (pinSnapshotSurface) ListSnapshots(ctx context.Context, spaceUID string) ([]SnapshotEntryView, error) {
	panic("wire pin: pinSnapshotSurface.ListSnapshots must not be reached")
}
func (pinSnapshotSurface) CreateSnapshot(ctx context.Context, principal, spaceUID, idempotencyKey string) (SnapshotCreateView, error) {
	panic("wire pin: pinSnapshotSurface.CreateSnapshot must not be reached")
}
func (pinSnapshotSurface) ReadSnapshotEntries(ctx context.Context, spaceUID, snapshotName, rel string) ([]SnapshotNodeView, error) {
	panic("wire pin: pinSnapshotSurface.ReadSnapshotEntries must not be reached")
}
func (pinSnapshotSurface) OpenSnapshotFile(ctx context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error) {
	panic("wire pin: pinSnapshotSurface.OpenSnapshotFile must not be reached")
}
func (pinSnapshotSurface) PreviewSnapshotRestore(ctx context.Context, spaceUID, snapshotName string, plan SnapshotRestorePlan) (SnapshotRestorePreviewView, error) {
	panic("wire pin: pinSnapshotSurface.PreviewSnapshotRestore must not be reached")
}
func (pinSnapshotSurface) SubmitSnapshotRestore(ctx context.Context, principal, spaceUID, snapshotName, idempotencyKey string, plan SnapshotRestorePlan) (SnapshotRestoreSubmitView, error) {
	panic("wire pin: pinSnapshotSurface.SubmitSnapshotRestore must not be reached")
}
func (pinSnapshotSurface) ConfirmSnapshotRestore(ctx context.Context, principal, opUID string) (SnapshotOperationView, error) {
	panic("wire pin: pinSnapshotSurface.ConfirmSnapshotRestore must not be reached")
}

// pinStatusReader 实装 StatusReader(触达即 panic)。
type pinStatusReader struct{}

func (pinStatusReader) ReadStatus(ctx context.Context) (view StatusView, ok bool, err error) {
	panic("wire pin: pinStatusReader.ReadStatus must not be reached")
}

// pinStatusHistoryReader 实装 StatusHistoryReader(触达即 panic)。
type pinStatusHistoryReader struct{}

func (pinStatusHistoryReader) ReadHistory(ctx context.Context) (StatusHistoryView, error) {
	panic("wire pin: pinStatusHistoryReader.ReadHistory must not be reached")
}

// pinStorageSpaceSurface 实装 StorageSpaceSurface(触达即 panic)。
type pinStorageSpaceSurface struct{}

func (pinStorageSpaceSurface) ListSpaces(ctx context.Context) ([]StorageSpaceView, error) {
	panic("wire pin: pinStorageSpaceSurface.ListSpaces must not be reached")
}
func (pinStorageSpaceSurface) GetSpace(ctx context.Context, uid string) (StorageSpaceDetailView, error) {
	panic("wire pin: pinStorageSpaceSurface.GetSpace must not be reached")
}
func (pinStorageSpaceSurface) ConfirmBaseline(ctx context.Context, uid string, expectedVersion int64, actorUID string) error {
	panic("wire pin: pinStorageSpaceSurface.ConfirmBaseline must not be reached")
}
func (pinStorageSpaceSurface) Release(ctx context.Context, uid string, expectedVersion int64) error {
	panic("wire pin: pinStorageSpaceSurface.Release must not be reached")
}

// pinStorageDiskSurface 实装 StorageDiskSurface(触达即 panic)。
type pinStorageDiskSurface struct{}

func (pinStorageDiskSurface) LatestScan(ctx context.Context) (*StorageScanView, []StorageDiskView, error) {
	panic("wire pin: pinStorageDiskSurface.LatestScan must not be reached")
}
func (pinStorageDiskSurface) GetDisk(ctx context.Context, majorMinor string) (StorageDiskView, error) {
	panic("wire pin: pinStorageDiskSurface.GetDisk must not be reached")
}

// pinStorageSpacesSurface 实装 StorageSpacesSurface(触达即 panic)。
type pinStorageSpacesSurface struct{}

func (pinStorageSpacesSurface) Plan(ctx context.Context, goal string) (StoragePlanView, error) {
	panic("wire pin: pinStorageSpacesSurface.Plan must not be reached")
}
func (pinStorageSpacesSurface) CreateSingleDisk(ctx context.Context, req StorageCreateDiskRequest, actor string) (StorageSpaceOutcomeView, error) {
	panic("wire pin: pinStorageSpacesSurface.CreateSingleDisk must not be reached")
}
func (pinStorageSpacesSurface) CreateRedundantSpace(ctx context.Context, req StorageCreateRedundantSpaceRequest, actor string) (StorageRedundantSpaceOutcomeView, error) {
	panic("wire pin: pinStorageSpacesSurface.CreateRedundantSpace must not be reached")
}
func (pinStorageSpacesSurface) DestroyPrecheck(ctx context.Context, spaceUID string) (StorageDestroyPrecheckView, error) {
	panic("wire pin: pinStorageSpacesSurface.DestroyPrecheck must not be reached")
}
func (pinStorageSpacesSurface) DestroyPlan(ctx context.Context, spaceUID string) (StorageDestroyPlanView, error) {
	panic("wire pin: pinStorageSpacesSurface.DestroyPlan must not be reached")
}
func (pinStorageSpacesSurface) Destroy(ctx context.Context, spaceUID string, req StorageDestroyRequest, actor string) (StorageDestroyOutcomeView, error) {
	panic("wire pin: pinStorageSpacesSurface.Destroy must not be reached")
}
func (pinStorageSpacesSurface) InitDisk(ctx context.Context, req StorageDiskInitRequest, actor string) (StorageDiskInitOutcomeView, error) {
	panic("wire pin: pinStorageSpacesSurface.InitDisk must not be reached")
}
func (pinStorageSpacesSurface) ExportSpace(ctx context.Context, spaceUID, actor string) (StorageZFSExportView, error) {
	panic("wire pin: pinStorageSpacesSurface.ExportSpace must not be reached")
}
func (pinStorageSpacesSurface) ImportExportedPool(ctx context.Context, spaceUID, actor string) (StorageZFSImportView, error) {
	panic("wire pin: pinStorageSpacesSurface.ImportExportedPool must not be reached")
}

// pinSyncSurface 实装 SyncSurface(触达即 panic)。
type pinSyncSurface struct{}

func (pinSyncSurface) ListConflicts(ctx context.Context, principal, jobUID string) ([]SyncConflictView, error) {
	panic("wire pin: pinSyncSurface.ListConflicts must not be reached")
}
func (pinSyncSurface) ResolveConflicts(ctx context.Context, principal, jobUID, idempotencyKey string, in SyncResolveInput) (SyncResolveResult, error) {
	panic("wire pin: pinSyncSurface.ResolveConflicts must not be reached")
}
func (pinSyncSurface) CreateJob(ctx context.Context, principal string, in SyncJobSpec) (SyncJobView, error) {
	panic("wire pin: pinSyncSurface.CreateJob must not be reached")
}
func (pinSyncSurface) ListJobs(ctx context.Context, principal string, q SyncJobListQuery) (jobs []SyncJobSummary, hasMore bool, err error) {
	panic("wire pin: pinSyncSurface.ListJobs must not be reached")
}
func (pinSyncSurface) PreviewSync(ctx context.Context, principal, jobUID string) (SyncPreview, error) {
	panic("wire pin: pinSyncSurface.PreviewSync must not be reached")
}
func (pinSyncSurface) RunJob(ctx context.Context, principal, jobUID, idempotencyKey string) (SyncRunAccepted, error) {
	panic("wire pin: pinSyncSurface.RunJob must not be reached")
}

func (pinSyncSurface) PauseJob(ctx context.Context, principal, jobUID string) (SyncJobSummary, error) {
	panic("wire pin: pinSyncSurface.PauseJob must not be reached")
}

func (pinSyncSurface) ResumeJob(ctx context.Context, principal, jobUID string) (SyncJobSummary, error) {
	panic("wire pin: pinSyncSurface.ResumeJob must not be reached")
}

func (pinSyncSurface) ListRuns(ctx context.Context, principal, jobUID string, limit int) ([]SyncRunView, error) {
	panic("wire pin: pinSyncSurface.ListRuns must not be reached")
}

func (pinSyncSurface) GetRun(ctx context.Context, principal, runUID string) (SyncRunView, error) {
	panic("wire pin: pinSyncSurface.GetRun must not be reached")
}

func (pinSyncSurface) AuthorizeDeletion(ctx context.Context, principal, jobUID string) (SyncAuthorizeDeletionResult, error) {
	panic("wire pin: pinSyncSurface.AuthorizeDeletion must not be reached")
}

// pinTOTPCredentialManager 实装 TOTPCredentialManager(触达即 panic)。
type pinTOTPManager struct{}

func (pinTOTPManager) BeginTOTPEnrollment(uid string, now time.Time) (secret, otpauthURI string, err error) {
	panic("wire pin: pinTOTPManager.BeginTOTPEnrollment must not be reached")
}
func (pinTOTPManager) ConfirmTOTPEnrollment(uid, code string, now time.Time) (credentialEpoch int64, err error) {
	panic("wire pin: pinTOTPManager.ConfirmTOTPEnrollment must not be reached")
}
func (pinTOTPManager) DisableTOTP(uid, code string, now time.Time) (credentialEpoch int64, err error) {
	panic("wire pin: pinTOTPManager.DisableTOTP must not be reached")
}

// pinTrashSurface 实装 TrashSurface(触达即 panic)。
type pinTrashSurface struct{}

func (pinTrashSurface) ExpiryCandidates(ctx context.Context, principal string) ([]TrashCandidateView, error) {
	panic("wire pin: pinTrashSurface.ExpiryCandidates must not be reached")
}
func (pinTrashSurface) ActiveEntries(ctx context.Context, principal string) ([]TrashEntryView, error) {
	panic("wire pin: pinTrashSurface.ActiveEntries must not be reached")
}
func (pinTrashSurface) TrashFolders(ctx context.Context, principal, rootID string) ([]FolderView, error) {
	panic("wire pin: pinTrashSurface.TrashFolders must not be reached")
}
func (pinTrashSurface) Submit(ctx context.Context, principal, folderUID, rootID, path string) (TrashEntryView, error) {
	panic("wire pin: pinTrashSurface.Submit must not be reached")
}
func (pinTrashSurface) SubmitBatch(ctx context.Context, principal, folderUID, rootID string, paths []string, idempotencyKey string) (TrashPurgeView, error) {
	panic("wire pin: pinTrashSurface.SubmitBatch must not be reached")
}
func (pinTrashSurface) Restore(ctx context.Context, principal, uid string) (TrashEntryView, error) {
	panic("wire pin: pinTrashSurface.Restore must not be reached")
}
func (pinTrashSurface) EnablePolicy(ctx context.Context, actor, folderUID, spaceUID, anchorRel string) error {
	panic("wire pin: pinTrashSurface.EnablePolicy must not be reached")
}
func (pinTrashSurface) DisablePolicy(ctx context.Context, actor, folderUID string) error {
	panic("wire pin: pinTrashSurface.DisablePolicy must not be reached")
}
func (pinTrashSurface) SubmitPurge(ctx context.Context, principal, idempotencyKey string) (TrashPurgeView, error) {
	panic("wire pin: pinTrashSurface.SubmitPurge must not be reached")
}
func (pinTrashSurface) ConfirmPurge(ctx context.Context, actor, uid string) (TrashPurgeView, error) {
	panic("wire pin: pinTrashSurface.ConfirmPurge must not be reached")
}

// pinUploadGateway 实装 UploadGateway(触达即 panic)。
type pinUploadGateway struct{}

func (pinUploadGateway) CreateUpload(ctx context.Context, principal, rootID, path string, totalSize int64, digest string) (UploadSessionView, error) {
	panic("wire pin: pinUploadGateway.CreateUpload must not be reached")
}
func (pinUploadGateway) WriteChunk(ctx context.Context, principal, uid string, offset int64, digest string, body []byte) (UploadChunkReceipt, error) {
	panic("wire pin: pinUploadGateway.WriteChunk must not be reached")
}
func (pinUploadGateway) CommitUpload(ctx context.Context, principal, uid string, revision int64) (UploadCommitResult, error) {
	panic("wire pin: pinUploadGateway.CommitUpload must not be reached")
}
func (pinUploadGateway) GetUpload(ctx context.Context, principal, uid string) (UploadSessionView, error) {
	panic("wire pin: pinUploadGateway.GetUpload must not be reached")
}
func (pinUploadGateway) AbortUpload(ctx context.Context, principal, uid string) (UploadSessionView, error) {
	panic("wire pin: pinUploadGateway.AbortUpload must not be reached")
}
func (pinUploadGateway) AdjudicateUpload(ctx context.Context, principal, uid, decision string) (UploadSessionView, error) {
	panic("wire pin: pinUploadGateway.AdjudicateUpload must not be reached")
}

// pinVersionsSurface 实装 VersionsSurface(触达即 panic)。
type pinVersionsSurface struct{}

func (pinVersionsSurface) VersionSources(ctx context.Context) ([]VersionSourceView, error) {
	panic("wire pin: pinVersionsSurface.VersionSources must not be reached")
}
func (pinVersionsSurface) ObjectVersions(ctx context.Context, rootID, rel string) (ObjectVersionsView, error) {
	panic("wire pin: pinVersionsSurface.ObjectVersions must not be reached")
}
func (pinVersionsSurface) PreviewObjectRestore(ctx context.Context, principal string, plan ObjectRestorePlan) (ObjectRestorePreviewView, error) {
	panic("wire pin: pinVersionsSurface.PreviewObjectRestore must not be reached")
}
func (pinVersionsSurface) SubmitObjectRestore(ctx context.Context, principal string, plan ObjectRestorePlan, idempotencyKey string) (ObjectRestoreSubmitView, error) {
	panic("wire pin: pinVersionsSurface.SubmitObjectRestore must not be reached")
}

// pinBootstrapIssuer 实装 BootstrapIssuer(触达即 panic)。
type pinBootstrapIssuer struct{}

func (pinBootstrapIssuer) Complete(ctx context.Context, token, password string) (BootstrapOutcome, error) {
	panic("wire pin: pinBootstrapIssuer.Complete must not be reached")
}

// pinPasswordAuthenticator 实装 PasswordAuthenticator(触达即 panic)。
type pinPasswordAuthenticator struct{}

func (pinPasswordAuthenticator) AuthenticatePassword(loginName, password string) (LoginCredentials, bool) {
	panic("wire pin: pinPasswordAuthenticator.AuthenticatePassword must not be reached")
}

// pinAccountPasswordRotator 实装 AccountCredentialRotator(触达即 panic)。
type pinAccountPasswordRotator struct{}

func (pinAccountPasswordRotator) RotateOwnPassword(ctx context.Context, uid, newPassword string, now time.Time) (int64, error) {
	panic("wire pin: pinAccountPasswordRotator.RotateOwnPassword must not be reached")
}

// pinVersionsAuthorizer 实装 VersionsAuthorizer(触达即 panic)。
type pinVersionsAuthorizer struct{}

func (pinVersionsAuthorizer) AuthorizeRestoreTarget(ctx context.Context, principal string, plan ObjectRestorePlan) error {
	panic("wire pin: pinVersionsAuthorizer.AuthorizeRestoreTarget must not be reached")
}
func (pinVersionsAuthorizer) AuthorizeObjectRead(ctx context.Context, principal, rootID, rel string) error {
	panic("wire pin: pinVersionsAuthorizer.AuthorizeObjectRead must not be reached")
}

// pinSnapshotAuthorizer 实装 SnapshotAuthorizer(触达即 panic)。
type pinSnapshotAuthorizer struct{}

func (pinSnapshotAuthorizer) AuthorizeSnapshotCreate(ctx context.Context, principal, spaceUID string) error {
	panic("wire pin: pinSnapshotAuthorizer.AuthorizeSnapshotCreate must not be reached")
}
func (pinSnapshotAuthorizer) AuthorizeSnapshotRead(ctx context.Context, principal, spaceUID string) error {
	panic("wire pin: pinSnapshotAuthorizer.AuthorizeSnapshotRead must not be reached")
}
func (pinSnapshotAuthorizer) AuthorizeSnapshotPathRead(ctx context.Context, principal, spaceUID, snapshotName, rel string) error {
	panic("wire pin: pinSnapshotAuthorizer.AuthorizeSnapshotPathRead must not be reached")
}
func (pinSnapshotAuthorizer) AuthorizeRestoreTarget(ctx context.Context, principal string, plan SnapshotRestorePlan) error {
	panic("wire pin: pinSnapshotAuthorizer.AuthorizeRestoreTarget must not be reached")
}

// pinLoginFactorJudge 实装 LoginFactorJudge(触达即 panic)。
type pinFactorJudge struct{}

func (pinFactorJudge) JudgeLoginFactor(uid, code string, now time.Time) LoginFactor {
	panic("wire pin: pinFactorJudge.JudgeLoginFactor must not be reached")
}

// pinLoginSessionIssuer 实装 LoginSessionIssuer(触达即 panic)。
type pinLoginIssuer struct{}

func (pinLoginIssuer) IssueSession(principalUID string, credentialEpoch int64, now time.Time) (rawToken string, err error) {
	panic("wire pin: pinLoginIssuer.IssueSession must not be reached")
}

// pinLoginRateLimiter 实装 LoginRateLimiter(触达即 panic)。
type pinLoginLimiter struct{}

func (pinLoginLimiter) LoginRetryAfter(loginName, peerIP string, now time.Time) time.Duration {
	panic("wire pin: pinLoginLimiter.LoginRetryAfter must not be reached")
}
func (pinLoginLimiter) LoginRecordFailure(loginName, peerIP string, now time.Time) {
	panic("wire pin: pinLoginLimiter.LoginRecordFailure must not be reached")
}
func (pinLoginLimiter) LoginRecordSuccess(loginName, peerIP string) {
	panic("wire pin: pinLoginLimiter.LoginRecordSuccess must not be reached")
}

// pinBackupAuthorizer 实装 BackupAuthorizer(触达即 panic)。
type pinBackupAuthorizer struct{}

func (pinBackupAuthorizer) AuthorizeRestoreTarget(ctx context.Context, principal string, plan BackupRestorePlan) error {
	panic("wire pin: pinBackupAuthorizer.AuthorizeRestoreTarget must not be reached")
}
func (pinBackupAuthorizer) AuthorizeTaskRead(ctx context.Context, principal, taskUID string) error {
	panic("wire pin: pinBackupAuthorizer.AuthorizeTaskRead must not be reached")
}
func (pinBackupAuthorizer) AuthorizeTaskPointsRead(ctx context.Context, principal, taskUID string) error {
	panic("wire pin: pinBackupAuthorizer.AuthorizeTaskPointsRead must not be reached")
}
func (pinBackupAuthorizer) AuthorizePointRead(ctx context.Context, principal, pointUID string) error {
	panic("wire pin: pinBackupAuthorizer.AuthorizePointRead must not be reached")
}
