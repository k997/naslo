package jellyfin

import (
	"context"
	"database/sql"
	"testing"

	"naslo/internal/errs"
)

// naslo-p5m4: 控制面证据不可读(非 NotFound 的读失败)必须 fail-closed——
// 读不到既有映射/实例状态不得被当作"不存在"继续上游建号副作用(工程
// 纪律 5;immich/service.go 的 else if !isNotFound 同形)。确定性机制:
// drop 对应表使 store 读返回原生 DB 错误(两态错误词形的另一态)。

func TestEnsureUserMappingReadFailureFailsClosed(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if err := fx.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DROP TABLE jellyfin_user_mappings`)
		return err
	}); err != nil {
		t.Fatalf("drop mapping table: %v", err)
	}
	_, err := fx.svc.EnsureUser(ctx, "naslo-sess-1", "principal-1", "Alice")
	if err == nil {
		t.Fatal("EnsureUser accepted an unreadable mapping store")
	}
	if isNotFound(err) {
		t.Fatalf("expected non-NotFound read failure, got typed NotFound: %v", err)
	}
	if isCode(err, errs.CodeOperationUncertain) || isCode(err, errs.CodeInternal) {
		// 错误词形不限定——本钉测的判据是零上游副作用,不是具体码。
		_ = err
	}
	for id, u := range fx.up.users {
		if id == "__startup" {
			continue
		}
		t.Fatalf("upstream user created despite unreadable mapping store: id=%s user=%v", id, u)
	}
}

func TestInitializeInstanceStateReadFailureFailsClosed(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if err := fx.db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx, `DROP TABLE jellyfin_instances`)
		return err
	}); err != nil {
		t.Fatalf("drop instance table: %v", err)
	}
	_, err := fx.svc.InitializeInstance(ctx, fx.appUID, "")
	if err == nil {
		t.Fatal("InitializeInstance accepted an unreadable instance store")
	}
	if isNotFound(err) {
		t.Fatalf("expected non-NotFound read failure, got typed NotFound: %v", err)
	}
	if fx.up.startupDone.Load() {
		t.Fatal("upstream bootstrap executed despite unreadable instance store")
	}
}

// naslo-b7nf:绑定行主体与会话门解析主体不符 = 绑定行陈旧/DB 手改/未来
// 写入路径出错——数据面 typed PERMISSION_DENIED,绝不按绑定行主体静默
// 服务(对照 ticket 路径 gateway.ServeResource 的显式主体比对;immich
// 数据面同形钉测见其 service_test.go)。
func TestDataPlaneRejectsBindingPrincipalMismatch(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	// 对照腿:同主体照常服务。
	if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("matching principal refused: %v", err)
	}
	// 绑定行主体(principal-1)≠ 会话门解析主体(principal-2):拒绝词形
	// 与 ticket 路径同款 permission_denied。
	_, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1", "principal-2"))
	if !isCode(err, errs.CodePermissionDenied) || errDetails(err)["mediaError"] != "permission_denied" {
		t.Fatalf("principal mismatch = %v (details %v), want PERMISSION_DENIED mediaError=permission_denied", err, errDetails(err))
	}
	// 会话事实缺主体是装配错误,同样拒绝(两字段必填,fail-closed)。
	if _, err := fx.svc.sessionContextOf(ctx, SessionAuth{SessionID: "naslo-sess-1"}); !isCode(err, errs.CodeInternal) {
		t.Fatalf("principal-less session context = %v, want INTERNAL", err)
	}
}
