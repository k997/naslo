package contentcore

// sync_readauthz_test.go — sync 读面按主体可见空间过滤的端到端钉测
// (naslo-awqh,2026-10-29 审查轮 R2):jobs/conflicts/preview/runs 读面在
// 会话门之上携带主体,任务行按 Storage 有效授权集(EffectiveStorageRW,
// trash/backup 同一授权原语)过滤——无授权用户读不到未授权空间的任务与
// 路径材料(列表整行剔除、单读同一 NOT_FOUND 反枚举);单侧授权不够
// (任务的 source/destination 都要可见——冲突 PathKey 与预览清单携带双侧
// 路径事实);双侧授权后任务与材料随授权可见;admin 全可见。真实装配
// (完整迁移链 sqlite、真实 auth store、真实 sync store/engine)。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/api"
	"naslo/internal/errs"
)

// createCoreUser 走生产 reauth 票面创建普通用户并登录(EndToEnd 同款链路)。
func createCoreUser(t *testing.T, h http.Handler, admin []*http.Cookie, name string) (string, []*http.Cookie) {
	t.Helper()
	intent := fmt.Sprintf(`{"type":"USER","name":%q,"role":"USER"}`, name)
	ticket := coreReauthTicket(t, h, admin, api.ReauthOpIdentityAccountCreate, name, intent)
	rec := doCoreReauth(t, h, http.MethodPost, "/api/v1/identity/accounts", intent, admin, ticket)
	if rec.Code != http.StatusOK {
		t.Fatalf("create user %s: status %d body %s", name, rec.Code, rec.Body.String())
	}
	var created api.PrincipalView
	if err := json.Unmarshal(rec.Body.Bytes(), &created); err != nil {
		t.Fatal(err)
	}
	password := name + " long enough password"
	credIntent := fmt.Sprintf(`{"password":%q}`, password)
	credTicket := coreReauthTicket(t, h, admin, api.ReauthOpIdentityCredentialReset, created.UID, credIntent)
	recCred := doCoreReauth(t, h, http.MethodPost,
		"/api/v1/identity/accounts/"+created.UID+"/credential", credIntent, admin, credTicket)
	if recCred.Code != http.StatusOK {
		t.Fatalf("establish credential: status %d body %s", recCred.Code, recCred.Body.String())
	}
	recLogin := doCore(t, h, http.MethodPost, "/api/v1/login",
		fmt.Sprintf(`{"loginName":%q,"password":%q}`, name, password), nil)
	if recLogin.Code != http.StatusOK {
		t.Fatalf("%s login: status %d body %s", name, recLogin.Code, recLogin.Body.String())
	}
	return created.UID, coreCookies(t, recLogin)
}

// createSyncJob 走 admin 面创建任务并回 uid。mode 空 = legacy 冲突面
// Profile;MIRROR_UPDATE = 镜像面(preview 的合法呈现面)。
func createSyncJob(t *testing.T, h http.Handler, admin []*http.Cookie, src, dst, mode string) string {
	t.Helper()
	body := fmt.Sprintf(`{"source":{"storageUid":%q},"destination":{"storageUid":%q},`+
		`"direction":"ONE_WAY","mode":%q,"conflictPolicy":"","deletePolicy":"KEEP_REMOTE","filterRevision":1}`,
		src, dst, mode)
	if mode == "" {
		body = fmt.Sprintf(`{"source":{"storageUid":%q},"destination":{"storageUid":%q},`+
			`"direction":"ONE_WAY","conflictPolicy":"FAIL","deletePolicy":"KEEP_REMOTE","filterRevision":1}`,
			src, dst)
	}
	rec := doCore(t, h, http.MethodPost, "/api/v1/sync/jobs", body, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("create sync job (mode %q): status %d body %s", mode, rec.Code, rec.Body.String())
	}
	var view api.SyncJobView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.UID == "" {
		t.Fatalf("create sync job (mode %q): no uid in %s", mode, rec.Body.String())
	}
	return view.UID
}

// seedSyncReadMaterial 直插一行 run 与一行 OPEN 冲突(读面材料;路径事实
// 是泄露面的核心)。真 DDL CHECK 之内,列值显式。
func seedSyncReadMaterial(t *testing.T, db mutator, jobUID, runUID, pathKey string) {
	t.Helper()
	const stamp = "2026-10-29T08:00:00.000000000Z"
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		if _, err := tx.Exec(`INSERT INTO sync_runs
			(uid, job_uid, state, coverage_json, created_at, updated_at)
			VALUES (?, ?, 'COMPLETED', '{}', ?, ?)`, runUID, jobUID, stamp, stamp); err != nil {
			return err
		}
		_, err := tx.Exec(`INSERT INTO sync_conflicts
			(uid, job_uid, run_uid, path_key, source_digest, destination_digest,
			 detail_json, state, resolution, created_at, updated_at)
			VALUES (?, ?, ?, ?, 'src-d', 'dst-d', '{}', 'OPEN', '', ?, ?)`,
			"cfl-leak-1", jobUID, runUID, pathKey, stamp, stamp)
		return err
	})
	if err != nil {
		t.Fatalf("seed sync read material: %v", err)
	}
}

// mutator 是种子腿需要的最小写面(*sqlite.DB 满足)。
type mutator interface {
	Mutate(context.Context, func(*sql.Tx) error) error
}

// grantRoot / revokeRoot 走生产授权面(naslo-oivm.3 的授权行)。
func grantRoot(t *testing.T, h http.Handler, admin []*http.Cookie, rootUID, subject string) {
	t.Helper()
	rec := doCore(t, h, http.MethodPost, "/api/v1/roots/"+rootUID+"/grants",
		fmt.Sprintf(`{"subject":%q}`, subject), admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("grant %s to %s: status %d body %s", rootUID, subject, rec.Code, rec.Body.String())
	}
}

func revokeRoot(t *testing.T, h http.Handler, admin []*http.Cookie, rootUID, subject string) {
	t.Helper()
	rec := doCore(t, h, http.MethodDelete, "/api/v1/roots/"+rootUID+"/grants/"+subject, "", admin)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("revoke %s from %s: status %d body %s", rootUID, subject, rec.Code, rec.Body.String())
	}
}

// requireCoreNotFound 钉单读的 NOT_FOUND(反枚举:不可见与不存在同形)。
func requireCoreNotFound(t *testing.T, rec *httptest.ResponseRecorder) {
	t.Helper()
	requireCoreCode(t, rec, http.StatusNotFound, errs.CodeNotFound)
}

// TestSyncReadFacesSubjectVisibility — naslo-awqh 的验收链(修前红:
// 无授权主体对全部读面拿到 200 + 任务行/路径材料;修后:列表过滤为空、
// 单读 404)。
func TestSyncReadFacesSubjectVisibility(t *testing.T) {
	asm, dir := assembleCore(t)
	h := asm.Handler
	admin := coreWizard(t, asm)

	// 三个空间:任务的 source/destination 与一个 bob 独享的旁观空间。
	mkDir := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	srcUID := registerRoot(t, h, admin, "sync-src", mkDir("sync-src"))
	dstUID := registerRoot(t, h, admin, "sync-dst", mkDir("sync-dst"))
	otherUID := registerRoot(t, h, admin, "sync-other", mkDir("sync-other"))

	// admin 建两个任务:legacy(冲突面)与镜像(preview 面)。
	jobUID := createSyncJob(t, h, admin, srcUID, dstUID, "")
	mirrorUID := createSyncJob(t, h, admin, srcUID, dstUID, "MIRROR_UPDATE")
	const runUID = "syncrun-leak-1"
	const leakPath = "lease/secret-ledger.txt"
	seedSyncReadMaterial(t, asm.db, jobUID, runUID, leakPath)

	// 普通用户 bob(此刻无任何授权)。
	bobUID, bob := createCoreUser(t, h, admin, "bob")

	// (1) 列表:任务行(StorageUID/策略)按主体过滤 → 诚实空集。
	rec := doCore(t, h, http.MethodGet, "/api/v1/sync/jobs", "", bob)
	if rec.Code != http.StatusOK {
		t.Fatalf("bob list jobs: status %d body %s", rec.Code, rec.Body.String())
	}
	if body := rec.Body.String(); strings.Contains(body, jobUID) || strings.Contains(body, mirrorUID) ||
		strings.Contains(body, srcUID) {
		t.Fatalf("unauthorized principal must not see job rows: %s", body)
	}
	if body := rec.Body.String(); !strings.Contains(body, `"jobs":[]`) {
		t.Fatalf("filtered list must be an honest empty page: %s", body)
	}

	// (2) 单读:不可见任务同一 NOT_FOUND(反枚举),路径/覆盖材料零泄露。
	requireCoreNotFound(t, doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/conflicts", "", bob))
	requireCoreNotFound(t, doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+mirrorUID+"/preview", "", bob))
	requireCoreNotFound(t, doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/runs", "", bob))
	requireCoreNotFound(t, doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/runs/"+runUID, "", bob))

	// (3) 单侧授权不够:任务的路径材料覆盖双侧空间,只授 source 侧仍不可见。
	grantRoot(t, h, admin, srcUID, bobUID)
	grantRoot(t, h, admin, otherUID, bobUID) // 旁观空间授权不构成任务可见性
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs", "", bob)
	if body := rec.Body.String(); strings.Contains(body, jobUID) || !strings.Contains(body, `"jobs":[]`) {
		t.Fatalf("one-sided grant must not reveal the job: %s", body)
	}
	requireCoreNotFound(t, doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/conflicts", "", bob))
	requireCoreNotFound(t, doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/runs/"+runUID, "", bob))
	revokeRoot(t, h, admin, srcUID, bobUID)
	revokeRoot(t, h, admin, otherUID, bobUID)

	// (4) 双侧授权:任务与材料随授权可见(冲突 PathKey、run 历史同权)。
	grantRoot(t, h, admin, srcUID, bobUID)
	grantRoot(t, h, admin, dstUID, bobUID)
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs", "", bob)
	if body := rec.Body.String(); !strings.Contains(body, jobUID) || !strings.Contains(body, mirrorUID) {
		t.Fatalf("both-sided grant must reveal both jobs: %s", body)
	}
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/conflicts", "", bob)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), leakPath) {
		t.Fatalf("authorized conflicts: status %d body %s", rec.Code, rec.Body.String())
	}
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/runs", "", bob)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), runUID) {
		t.Fatalf("authorized runs: status %d body %s", rec.Code, rec.Body.String())
	}
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/runs/"+runUID, "", bob)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), "COMPLETED") {
		t.Fatalf("authorized get run: status %d body %s", rec.Code, rec.Body.String())
	}
	// 授权主体读镜像预览:门放行,域 typed 拒绝(未注册端点的传输腿)
	// 逐字透传——不是 404(门与域拒绝的分界)。
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+mirrorUID+"/preview", "", bob)
	if rec.Code == http.StatusNotFound {
		t.Fatalf("authorized preview must reach the domain refusal, got 404: %s", rec.Body.String())
	}

	// (5) admin 全可见(EffectiveStorageRW 的 admin 腿 = 全部有绑定空间)。
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs", "", admin)
	if body := rec.Body.String(); !strings.Contains(body, jobUID) || !strings.Contains(body, mirrorUID) {
		t.Fatalf("admin must see all jobs: %s", body)
	}
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/conflicts", "", admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), leakPath) {
		t.Fatalf("admin conflicts: status %d body %s", rec.Code, rec.Body.String())
	}
}

// registerSyncEndpoint 走生产登记面建一个 SFTP 端点(PASSWORD 认证;
// hostKeyFingerprint 是登记准入的必携形状门,任意 32 字节摘要即合法——
// 读面可见性钉不拨号)。
func registerSyncEndpoint(t *testing.T, h http.Handler, admin []*http.Cookie, name string) string {
	t.Helper()
	digest := sha256.Sum256([]byte(name))
	fp := "SHA256:" + base64.StdEncoding.EncodeToString(digest[:])
	body := fmt.Sprintf(`{"name":%q,"host":%q,"port":22,"username":"ops",`+
		`"authMethod":"PASSWORD","password":"irrelevant","hostKeyFingerprint":%q}`,
		name, name+".internal", fp)
	rec := doCore(t, h, http.MethodPost, "/api/v1/sync/endpoints", body, admin)
	if rec.Code != http.StatusCreated {
		t.Fatalf("register sync endpoint %s: status %d body %s", name, rec.Code, rec.Body.String())
	}
	var view api.SyncEndpointView
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatal(err)
	}
	if view.UID == "" {
		t.Fatalf("register sync endpoint %s: no uid in %s", name, rec.Body.String())
	}
	return view.UID
}

// requireSameShapeNotFound 钉「不可见 = 不存在」同形(反枚举):两条
// 404 NOT_FOUND 响应替换各自的 uid 词后 body 逐字相等——可见性拒绝不得
// 偏离未知寻址的响应形状(status/code/信封结构零偏差,不泄露在册事实)。
func requireSameShapeNotFound(t *testing.T, sepRec, unknownRec *httptest.ResponseRecorder, sepUID, unknownUID string) {
	t.Helper()
	requireCoreNotFound(t, sepRec)
	requireCoreNotFound(t, unknownRec)
	sepBody := strings.ReplaceAll(sepRec.Body.String(), sepUID, "<uid>")
	unknownBody := strings.ReplaceAll(unknownRec.Body.String(), unknownUID, "<uid>")
	if sepBody != unknownBody {
		t.Fatalf("invisible job must be shape-identical to unknown job:\n  sep: %s\n  unkn: %s", sepBody, unknownBody)
	}
}

// TestSyncEndpointJobsAdminVisibility — naslo-bfvli B 半的 sep-* 任务读面
// 可见性钉(修前红:sync_endpoints 已登记端点的任务不在任何主体的空间
// 集内,对所有人含 admin 在 ListJobs/conflicts/preview/runs 全部空集/
// NOT_FOUND;写面无可见性检查仍可用):
//
//   - admin 建端点 + 任务 → admin 全读面可见(判据 = admin 角色,票面
//     2026-11-18 代裁决);
//   - 非 admin → 列表剔除 + 与未知任务 uid 同形 NOT_FOUND(反枚举钉死);
//   - 写面行为不回归:run 受理仍走 admin 角色门(403 而非 404——读可见
//     ≠ 写可使用是既有权限模型);
//   - 本机 storage 任务可见性不回归:EffectiveStorageRW 判定照旧,未
//     授权不可见、双侧授权可见,并集不改变空间判据。
func TestSyncEndpointJobsAdminVisibility(t *testing.T) {
	asm, dir := assembleCore(t)
	h := asm.Handler
	admin := coreWizard(t, asm)

	// admin 登记两个 SFTP 端点,sep 任务双侧都指端点(端点无空间绑定,
	// 修前不在任何主体的可见集内——全盲形态)。
	epA := registerSyncEndpoint(t, h, admin, "sep-vis-a")
	epB := registerSyncEndpoint(t, h, admin, "sep-vis-b")
	jobUID := createSyncJob(t, h, admin, epA, epB, "")
	const runUID = "syncrun-sep-1"
	const leakPath = "sftp/ledger/secret.txt"
	seedSyncReadMaterial(t, asm.db, jobUID, runUID, leakPath)

	// 普通用户 carol(无任何 Storage 授权)。
	carolUID, carol := createCoreUser(t, h, admin, "carol")

	const unknownUID = "syncjob-not-registered"

	// (1) 修前红腿:admin 读面可见(修前 ListJobs 剔除、单读 NOT_FOUND)。
	rec := doCore(t, h, http.MethodGet, "/api/v1/sync/jobs", "", admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), jobUID) {
		t.Fatalf("admin list jobs must include endpoint-registered job: status %d body %s",
			rec.Code, rec.Body.String())
	}
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/conflicts", "", admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), leakPath) {
		t.Fatalf("admin conflicts: status %d body %s", rec.Code, rec.Body.String())
	}
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/preview", "", admin)
	if rec.Code == http.StatusNotFound {
		t.Fatalf("admin preview must pass the visibility gate, got 404: %s", rec.Body.String())
	}
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/runs", "", admin)
	if rec.Code != http.StatusOK || !strings.Contains(rec.Body.String(), runUID) {
		t.Fatalf("admin runs: status %d body %s", rec.Code, rec.Body.String())
	}

	// (2) 非 admin:列表剔除 + 与未知任务 uid 同形 NOT_FOUND(反枚举钉)。
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs", "", carol)
	if body := rec.Body.String(); strings.Contains(body, jobUID) || !strings.Contains(body, `"jobs":[]`) {
		t.Fatalf("non-admin must not see endpoint jobs: %s", body)
	}
	requireSameShapeNotFound(t,
		doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/conflicts", "", carol),
		doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+unknownUID+"/conflicts", "", carol),
		jobUID, unknownUID)
	requireSameShapeNotFound(t,
		doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/preview", "", carol),
		doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+unknownUID+"/preview", "", carol),
		jobUID, unknownUID)
	requireSameShapeNotFound(t,
		doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/runs", "", carol),
		doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+unknownUID+"/runs", "", carol),
		jobUID, unknownUID)
	// run 寻址经 job 归因同一门:不可见任务的 run 与未知 run 同为
	// 404 NOT_FOUND(不泄露在册事实)。
	requireCoreNotFound(t, doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/runs/"+runUID, "", carol))
	requireCoreNotFound(t, doCore(t, h, http.MethodGet, "/api/v1/sync/jobs/"+jobUID+"/runs/syncrun-absent-1", "", carol))

	// (3) 写面行为不回归:run 受理仍走 admin 角色门(403,不是 404——
	// 写面无可见性检查,B 半不动写面路由与门)。
	rec = doCore(t, h, http.MethodPost, "/api/v1/sync/jobs/"+jobUID+"/run", "", carol)
	if rec.Code != http.StatusForbidden {
		t.Fatalf("non-admin run must stay behind the admin role gate: status %d body %s",
			rec.Code, rec.Body.String())
	}

	// (4) 本机 storage 任务可见性不回归:未授权不可见、双侧授权可见;
	// 并集只并入端点 uid,空间判据零变化。
	mkLocal := func(name string) string {
		p := filepath.Join(dir, name)
		if err := os.MkdirAll(p, 0o755); err != nil {
			t.Fatal(err)
		}
		return p
	}
	srcUID := registerRoot(t, h, admin, "sep-vis-src", mkLocal("sep-vis-src"))
	dstUID := registerRoot(t, h, admin, "sep-vis-dst", mkLocal("sep-vis-dst"))
	localUID := createSyncJob(t, h, admin, srcUID, dstUID, "")
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs", "", carol)
	if body := rec.Body.String(); strings.Contains(body, localUID) || strings.Contains(body, jobUID) {
		t.Fatalf("unauthorized principal must not see local or endpoint jobs: %s", body)
	}
	grantRoot(t, h, admin, srcUID, carolUID)
	grantRoot(t, h, admin, dstUID, carolUID)
	rec = doCore(t, h, http.MethodGet, "/api/v1/sync/jobs", "", carol)
	if body := rec.Body.String(); !strings.Contains(body, localUID) || strings.Contains(body, jobUID) {
		t.Fatalf("authorized local job must stay visible and endpoint job hidden: %s", body)
	}
}
