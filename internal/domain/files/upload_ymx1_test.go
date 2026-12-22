//go:build linux

package files

// upload_ymx1_test.go — naslo-ymx1 上传受理面声明尺寸上限钉测。
//
// 攻击面:Create 只拒负数 TotalSize;写面配额闸是装配缝(quota_gate.go
// nil = 直通),未装配闸的二进制里已认证主体可声明 8 TiB 会话逐块写满
// staging 所在盘——ENOSPC 路径有三态诚实,但资源耗尽本身无帽。修复钉:
// 受理面有二进制内建的声明尺寸上限(构造期缺省注入,ExtractConfig 同款
// 缺省形状),声明超帽受理即 typed 413;闸未接线时同拒——上限不依赖装配
// 缝的存在。零效应:无会话行。
//
// 注:本头注原先宣称的「ENOSPC 路径有三态诚实」是无测试观察的宣称
// ——该路径现已有注入观察(naslo-krxqe:UploadHooks.WriteChunk 缝 +
// upload_io001_write_test.go 的 ENOSPC/短写红绿腿),宣称与观察闭合。

import (
	"context"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// TestUploadCreateDeclaredSizeOverDefaultCapRefused — 缺省帽 + 闸未接线:
// 声明 8 TiB 的会话受理即 PAYLOAD_TOO_LARGE(413),零会话行。上限是内建
// 资源界,配额闸(nil 直通)缺席不改变拒绝。
func TestUploadCreateDeclaredSizeOverDefaultCapRefused(t *testing.T) {
	f := newUploadFixture(t)
	if quotaGate != nil {
		t.Fatalf("precondition: the package quota gate must be unwired for this leg, got %T", quotaGate)
	}
	_, err := f.svc.Create(context.Background(), CreateUploadRequest{
		Principal: "alice", RootID: testRootID, Path: "docs/huge.bin",
		TotalSize: 8 << 40, Digest: strings.Repeat("0", 64),
	})
	if !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("declared 8 TiB over the acceptance cap = %v, want PAYLOAD_TOO_LARGE (413): the declared size must be capped in-binary even when the quota gate is not wired", err)
	}
	var sessions int
	if err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(), `SELECT count(*) FROM upload_sessions`).Scan(&sessions)
	}); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessions != 0 {
		t.Fatalf("over-cap create booked %d session rows, want 0", sessions)
	}
}

// TestUploadCreateDeclaredSizeOverConfiguredCapRefused — 显式帽:声明超帽
// 413 零效应;声明恰等于帽(边界,> 语义)放行——帽是「超过即拒」,不是
// 「达到即拒」。
func TestUploadCreateDeclaredSizeOverConfiguredCapRefused(t *testing.T) {
	f := newUploadFixtureCfg(t, UploadConfig{MaxUploadTotalBytes: 1 << 10})
	_, err := f.svc.Create(context.Background(), CreateUploadRequest{
		Principal: "alice", RootID: testRootID, Path: "docs/over.bin",
		TotalSize: 1<<10 + 1, Digest: strings.Repeat("0", 64),
	})
	if !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("declared size over the configured cap = %v, want PAYLOAD_TOO_LARGE (413)", err)
	}
	var sessions int
	if err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(), `SELECT count(*) FROM upload_sessions`).Scan(&sessions)
	}); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessions != 0 {
		t.Fatalf("over-cap create booked %d session rows, want 0", sessions)
	}

	u, err := f.svc.Create(context.Background(), CreateUploadRequest{
		Principal: "alice", RootID: testRootID, Path: "docs/fits.bin",
		TotalSize: 1 << 10, Digest: strings.Repeat("0", 64),
	})
	if err != nil {
		t.Fatalf("declared size exactly at the cap must be accepted: %v", err)
	}
	if u.TotalSize != 1<<10 || u.State != UploadStatePending {
		t.Fatalf("at-cap session = %+v, want PENDING with the declared size", u)
	}
}

// TestUploadConfigNegativeTotalCapRefusedAtConstruction — 负上限是构造期
// typed 拒绝,不静默纠正(ExtractConfig.normalized 同款)。
func TestUploadConfigNegativeTotalCapRefusedAtConstruction(t *testing.T) {
	f := newUploadFixture(t)
	if _, err := NewUploadServiceOn(f.db, UploadConfig{
		Roots: mapRootResolver{testRootID: f.root}, Authorizer: allowAllAuthorizer{},
		MaxUploadTotalBytes: -1,
	}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("negative MaxUploadTotalBytes at construction = %v, want SCHEMA_INVALID", err)
	}
}
