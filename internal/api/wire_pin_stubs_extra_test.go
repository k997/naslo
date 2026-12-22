// wire_pin_stubs_extra_test.go — 钉测替身增补(可选面/信包会话)。生成自接口定义,勿手改签名。

package api

import (
	"context"
)

// pinSharingInstancesSurface 实装 SharingInstancesSurface(触达即 panic)。
type pinSharingInstances struct{}

func (pinSharingInstances) InstanceImpact(ctx context.Context, instanceUID string, action string) (SharingInstanceImpactView, error) {
	panic("wire pin: pinSharingInstances.InstanceImpact must not be reached")
}

func (pinSharingInstances) List(ctx context.Context) ([]SharingInstanceListView, error) {
	panic("wire pin: pinSharingInstances.List must not be reached")
}

// pinSharingFTPSFTPSurface 实装 SharingFTPSFTPSurface(触达即 panic)。
type pinSharingFTPSFTP struct{}

func (pinSharingFTPSFTP) Observation(ctx context.Context, instanceUID string) (SharingFTPSFTPObservationView, error) {
	panic("wire pin: pinSharingFTPSFTP.Observation must not be reached")
}
func (pinSharingFTPSFTP) Users(ctx context.Context, instanceUID string) (SharingFTPSFTPUsersView, error) {
	panic("wire pin: pinSharingFTPSFTP.Users must not be reached")
}
func (pinSharingFTPSFTP) SetUser(ctx context.Context, instanceUID, username string, in SharingFTPSFTPUserSet) (SharingFTPSFTPUserEditView, error) {
	panic("wire pin: pinSharingFTPSFTP.SetUser must not be reached")
}
func (pinSharingFTPSFTP) ClearUser(ctx context.Context, instanceUID, username string) (SharingFTPSFTPUserEditView, error) {
	panic("wire pin: pinSharingFTPSFTP.ClearUser must not be reached")
}

// pinSyncEndpointsSurface 实装 SyncEndpointsSurface(触达即 panic)。
type pinSyncEndpoints struct{}

func (pinSyncEndpoints) ListEndpoints(ctx context.Context) ([]SyncEndpointView, error) {
	panic("wire pin: pinSyncEndpoints.ListEndpoints must not be reached")
}
func (pinSyncEndpoints) RegisterEndpoint(ctx context.Context, principal string, in SyncEndpointCreate) (SyncEndpointView, error) {
	panic("wire pin: pinSyncEndpoints.RegisterEndpoint must not be reached")
}
func (pinSyncEndpoints) DeleteEndpoint(ctx context.Context, principal, uid string) error {
	panic("wire pin: pinSyncEndpoints.DeleteEndpoint must not be reached")
}
func (pinSyncEndpoints) EndpointCapabilities(ctx context.Context, uid string) (SyncEndpointCapabilitiesView, error) {
	panic("wire pin: pinSyncEndpoints.EndpointCapabilities must not be reached")
}

// pinQuotaSurface 实装 QuotaSurface(触达即 panic)。
type pinQuotaSurface struct{}

func (pinQuotaSurface) SetQuota(ctx context.Context, actorUID string, req StorageQuotaRequest) (StorageQuotaView, error) {
	panic("wire pin: pinQuotaSurface.SetQuota must not be reached")
}
func (pinQuotaSurface) ListQuotas(ctx context.Context, layer, scopeUID string) ([]StorageQuotaView, error) {
	panic("wire pin: pinQuotaSurface.ListQuotas must not be reached")
}
func (pinQuotaSurface) DeleteQuota(ctx context.Context, actorUID, layer, subjectUID, scopeUID string, expectedVersion int64) error {
	panic("wire pin: pinQuotaSurface.DeleteQuota must not be reached")
}

// pinStorageGrantsSurface 实装 StorageGrantsSurface(触达即 panic)。
type pinStorageGrantsSurface struct{}

func (pinStorageGrantsSurface) ListGrants(ctx context.Context, spaceUID string) (StorageGrantsView, error) {
	panic("wire pin: pinStorageGrantsSurface.ListGrants must not be reached")
}
func (pinStorageGrantsSurface) SetGrant(ctx context.Context, spaceUID, subject, actor string) (StorageGrantView, error) {
	panic("wire pin: pinStorageGrantsSurface.SetGrant must not be reached")
}
func (pinStorageGrantsSurface) DeleteGrant(ctx context.Context, spaceUID, subject, actor string) error {
	panic("wire pin: pinStorageGrantsSurface.DeleteGrant must not be reached")
}
