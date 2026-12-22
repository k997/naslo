package assembly

// identity 管理写面审计缝钉测(naslo-x1ir;architecture.md §12「审计失败
// 只能使同一数据库事务回滚,不能回滚已经发生的宿主效果」)。
//
// 本文件的红测形态(修复前):审计行在独立 Mutate 事后补写、失败仅
// log.Printf——审计 INSERT 失败时管理写幸存,测试按「写必须随审计回滚」
// 断言,按现状红。修复后审计 INSERT 骑进业务写自己的事务(经域
// AuditEmitter 缝),本测同一断言转绿,另补成功腿的落行读回。

import (
	"context"
	"database/sql"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/sqlite"
)

// stubAdminSessions 是装配层测试的会话门桩:任意 cookie 解析为同一管理员
// (授权门另经 Authorize 显式放行,本面只钉审计缝,不钉会话)。
type stubAdminSessions struct{}

func (stubAdminSessions) ResolveSession(string, time.Time) (api.SessionPrincipal, error) {
	return api.SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
}

// stubReauthProtector 是敏感写面 reauth 门的桩(naslo-n82k):7496891 起
// NewIdentityAdminService 构造期要求 ReauthProtector 非 nil(fail-closed),
// 本面只钉审计缝——票据预留/消费全部桩放行,不钉 reauth 语义(reauth 面
// 自有 identity 域钉测)。
type stubReauthProtector struct{}

func (stubReauthProtector) ReserveReauth(r *http.Request, actor api.SessionPrincipal, operation, target string, intent []byte) (api.ReauthReservation, error) {
	return api.ReauthReservation{TicketHash: "stub-reauth-ticket"}, nil
}

func (stubReauthProtector) MarkReauthUncertain(ctx context.Context, reservation api.ReauthReservation) error {
	return nil
}

func (stubReauthProtector) CompleteReauth(ctx context.Context, reservation api.ReauthReservation) error {
	return nil
}

// adminAdminEnv 装配真实适配器组合(api 服务 + UserAdminAdapter +
// IdentityAuditAdapter,同一控制库),走完整 HTTP 面。
func adminAdminEnv(t *testing.T, db *sqlite.DB) *api.IdentityAdminService {
	t.Helper()
	svc, err := api.NewIdentityAdminService(api.IdentityAdminDeps{
		Surface:     UserAdminAdapter{DB: db},
		Credentials: CredentialAdminAdapter{},
		Sessions:    stubAdminSessions{},
		Authorize:   func(context.Context, string) error { return nil },
		Audit:       IdentityAuditAdapter{DB: db},
		Reauth:      stubReauthProtector{},
		// 清账面(naslo-uig20):本环境不触发它;生产适配器族闭合。
		LoginLimitClear: LoginLimiterAdapter{Limiter: auth.NewLoginLimiter()},
	})
	if err != nil {
		t.Fatalf("assemble identity admin service: %v", err)
	}
	return svc
}

// adminPost 以桩管理员会话打一发管理写请求。
func adminPost(t *testing.T, svc *api.IdentityAdminService, path, body string) *httptest.ResponseRecorder {
	t.Helper()
	req := httptest.NewRequest(http.MethodPost, path, strings.NewReader(body))
	req.Header.Set("Cookie", api.SessionCookieName+"=stub-admin-session")
	req.Header.Set("Content-Type", "application/json")
	rec := httptest.NewRecorder()
	svc.Handler().ServeHTTP(rec, req)
	return rec
}

// mustDropAuditEvents 把审计 INSERT 通道确定性毁掉(audit_events 表缺席 =
// 磁盘满/写锁的替身:任何审计落行必败,业务表不受影响)。
func mustDropAuditEvents(t *testing.T, db *sqlite.DB) {
	t.Helper()
	if err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(`DROP TABLE audit_events`)
		return err
	}); err != nil {
		t.Fatalf("drop audit_events: %v", err)
	}
}

// TestAuditFailureRollsBackIdentityManagementWrite:x1ir 验收①。审计
// INSERT 失败时,identity 纯 DB 管理动词的业务写必须随同一事务回滚——
// 不留没有账的管理写。按现状(事后补写、失败仅 log)角色写幸存,本测红。
func TestAuditFailureRollsBackIdentityManagementWrite(t *testing.T) {
	db := mustOpenControlDB(t)
	ctx := context.Background()
	mustDropAuditEvents(t, db)

	alice, err := identity.CreateUser(ctx, db, identity.UserCreateSpec{Name: "alice"})
	if err != nil {
		t.Fatalf("seed alice: %v", err)
	}

	svc := adminAdminEnv(t, db)
	rec := adminPost(t, svc, "/api/v1/identity/accounts/"+alice.UID+"/role", `{"role":"ADMIN"}`)
	if rec.Code == http.StatusNoContent {
		t.Fatalf("unaudited management write answered 204: role write survived the audit INSERT failure (审计失败未回滚业务写)")
	}
	if _, ok, err := identity.PrincipalRole(ctx, db, alice.UID); err == nil && ok {
		t.Fatalf("role row survived the audit failure: audit INSERT failure must roll the write back (§12)")
	}
}

// TestIdentityManagementWriteLandsAuditRow:x1ir 验收①的成功腿 e2e——生产
// 装配形状(UserAdminAdapter 默认 identityAuditEmitter 投影 audit.AppendTx)
// 下,管理写的审计行与业务写同事务落库,actor/source/方向事实逐字段读回。
func TestIdentityManagementWriteLandsAuditRow(t *testing.T) {
	db := mustOpenControlDB(t)
	ctx := context.Background()

	alice, err := identity.CreateUser(ctx, db, identity.UserCreateSpec{Name: "alice"})
	if err != nil {
		t.Fatalf("seed alice: %v", err)
	}
	// 第二个 ACTIVE ADMIN:降级不触发 naslo-rlt1 守卫。
	if _, err := identity.CreateUser(ctx, db, identity.UserCreateSpec{Name: "bob", Role: identity.RoleAdmin}); err != nil {
		t.Fatalf("seed bob: %v", err)
	}
	if _, err := identity.SetPrincipalRole(ctx, db, alice.UID, identity.RoleAdmin); err != nil {
		t.Fatalf("seed alice ADMIN: %v", err)
	}

	svc := adminAdminEnv(t, db)
	rec := adminPost(t, svc, "/api/v1/identity/accounts/"+alice.UID+"/role", `{"role":"USER"}`)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("demote status = %d body=%s, want 204", rec.Code, rec.Body.String())
	}

	// 审计行与业务写同事务落库:role.revoke 一行,actor=会话主体,
	// source=API,details 携带方向事实(role/previous_role)。
	var rows []struct {
		source, actor, action, target, result, details string
	}
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		r, err := q.QueryContext(ctx,
			`SELECT source, COALESCE(actor_id,''), action, target, result, details_json
			 FROM audit_events WHERE action = 'role.revoke'`)
		if err != nil {
			return err
		}
		defer r.Close()
		for r.Next() {
			var row struct {
				source, actor, action, target, result, details string
			}
			if err := r.Scan(&row.source, &row.actor, &row.action, &row.target, &row.result, &row.details); err != nil {
				return err
			}
			rows = append(rows, row)
		}
		return r.Err()
	}); err != nil {
		t.Fatalf("read audit row: %v", err)
	}
	if len(rows) != 1 {
		t.Fatalf("role.revoke rows = %d, want exactly 1 (审计行与业务写同事务)", len(rows))
	}
	row := rows[0]
	if row.source != "API" || row.actor != "u-admin" || row.target != alice.UID || row.result != "OK" {
		t.Fatalf("landed row = %+v, want API/u-admin/target/OK", row)
	}
	wantDetails := `{"previous_role":"ADMIN","role":"USER"}`
	if row.details != wantDetails {
		t.Fatalf("landed details = %s, want %s(方向事实逐字;snake_case 键)", row.details, wantDetails)
	}
}
