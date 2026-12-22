package contentcore

// servicepathauthority_test.go — 签名路径授权签发面的 Core 侧钉测
// (naslo-hdexl):密钥面(首装铸造一次/重导出/失格拒绝)、签发语义(当前
// 事实:Active folder × 绑定根 × dir: 身份复验;失格根跳过)、端点 wire
// (scope 词表/信封/方法分派)与跨进程 parity——contentcore 签发的 token
// 必须被 helper 验签面接受(词形契约的两侧逐字同一性在此钉死,漂移即红)。

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
)

// readRepoFile 读仓库文件(部署钉测用;deploy_smb_topology_test.go 同款
// 模式,readDeployFile 在 helper 测试包内,本包自持一份)。
func readRepoFile(t *testing.T, parts ...string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("..", "..", filepath.Join(parts...)))
	if err != nil {
		t.Fatalf("read %v: %v", parts, err)
	}
	return string(raw)
}

// dirIdentityWord 用与登记期 observeRootDir 同词汇观察一个目录的
// dir:<dev>:<ino>(台账绑定行的强身份字段词形)。
func dirIdentityWord(t *testing.T, path string) string {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("stat carries no identity")
	}
	return fmt.Sprintf("dir:%d:%d", st.Dev, st.Ino)
}

// newAuthorityFaceFixture 建真实树 + 台账(fslocal 绑定携带真实 dir: 身份
// ——ledger 复验的正例)+ 真实签发面(密钥铸进独立 dataDir)。
func newAuthorityFaceFixture(t *testing.T) (*pathAuthorityFace, string, string) {
	t.Helper()
	db := mustOpenCoreDB(t)
	root := t.TempDir()
	folder := filepath.Join(root, "media")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	space, err := storage.CreateSpace(context.Background(), db, storage.SpaceSpec{Name: "vault"})
	if err != nil {
		t.Fatalf("create space: %v", err)
	}
	if _, err := storage.AdoptSpace(context.Background(), db, space.UID, space.EntityVersion, storage.BindingSpec{
		Provider: "fslocal",
		FsUUID:   dirIdentityWord(t, root),
		Path:     root,
	}); err != nil {
		t.Fatalf("adopt: %v", err)
	}
	if _, err := sharing.CreateFolder(context.Background(), db, sharing.FolderSpec{
		Name: "media", SpaceUID: space.UID, Path: "media",
	}); err != nil {
		t.Fatalf("create folder: %v", err)
	}
	dataDir := t.TempDir()
	priv, err := ensureSharingAuthorityKey(dataDir)
	if err != nil {
		t.Fatalf("mint keys: %v", err)
	}
	face := &pathAuthorityFace{db: db, priv: priv, now: time.Now, pubDir: dataDir}
	return face, root, folder
}

// TestSharingAuthorityAnchorDeploymentPin 钉信任锚的部署词:helper 侧缺省
// 路径 = contentd 数据目录缺省 + 本面公钥文件名;cmd/contentd 与
// cmd/nas-helper 的真实 flag 词同值。锚定的是字面量本身——改动即显式裁决。
func TestSharingAuthorityAnchorDeploymentPin(t *testing.T) {
	if helper.DefaultSharingAuthorityPubKey != filepath.Join("/var/lib/naslo-content", sharingAuthorityPubKeyName) {
		t.Fatalf("helper.DefaultSharingAuthorityPubKey = %q, want the core data dir default + %s",
			helper.DefaultSharingAuthorityPubKey, sharingAuthorityPubKeyName)
	}
	contentd := readRepoFile(t, "cmd", "contentd", "main.go")
	if !strings.Contains(contentd, `"/var/lib/naslo-content"`) {
		t.Fatal("cmd/contentd: the pinned data-dir default is gone; the sharing authority anchor must be re-pinned")
	}
	helperMain := readRepoFile(t, "cmd", "nas-helper", "main.go")
	if !strings.Contains(helperMain, "sharing-auth-key") {
		t.Fatal("cmd/nas-helper: the -sharing-auth-key flag is gone; the fence has no trust anchor wiring")
	}
}

// TestSharingAuthorityKeysMintOnce 密钥面:首装铸造(0600 私钥,公钥重导
// 出)、再启动读回同钥、公钥逐字节同值;失格密钥文件 typed 拒绝。
func TestSharingAuthorityKeysMintOnce(t *testing.T) {
	dataDir := t.TempDir()
	priv1, err := ensureSharingAuthorityKey(dataDir)
	if err != nil {
		t.Fatalf("first mint: %v", err)
	}
	fi, err := os.Stat(filepath.Join(dataDir, sharingAuthorityPrivKeyName))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("priv key mode = %v, want 0600", fi)
	}
	pubBytes, err := os.ReadFile(filepath.Join(dataDir, sharingAuthorityPubKeyName))
	if err != nil {
		t.Fatalf("pub key: %v", err)
	}
	priv2, err := ensureSharingAuthorityKey(dataDir)
	if err != nil {
		t.Fatalf("reload: %v", err)
	}
	if !priv1.Equal(priv2) {
		t.Fatal("reload minted a different key; the key file must be minted once")
	}
	pubBytes2, _ := os.ReadFile(filepath.Join(dataDir, sharingAuthorityPubKeyName))
	if string(pubBytes) != string(pubBytes2) {
		t.Fatal("the re-exported public key drifted from the first boot")
	}
	bad := t.TempDir()
	if err := os.WriteFile(filepath.Join(bad, sharingAuthorityPrivKeyName), []byte("not-hex\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ensureSharingAuthorityKey(bad); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("corrupt key file = %v, want a typed internal refusal", err)
	}
}

// TestPathAuthorityFaceIssuesCurrentFacts 签发语义:Active folder 的当前
// 事实进 token(两个 scope 各一枚;nonce 逐枚随机);墓碑 folder 不签。
func TestPathAuthorityFaceIssuesCurrentFacts(t *testing.T) {
	face, root, _ := newAuthorityFaceFixture(t)
	fixed := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	face.now = func() time.Time { return fixed }

	nfsTokens, err := face.issue(context.Background(), sharingAuthorityScopeNFS)
	if err != nil {
		t.Fatalf("issue(nfs): %v", err)
	}
	smbTokens, err := face.issue(context.Background(), sharingAuthorityScopeSMB)
	if err != nil {
		t.Fatalf("issue(smb): %v", err)
	}
	if len(nfsTokens) != 1 || len(smbTokens) != 1 {
		t.Fatalf("token sets = %d/%d, want one per scope for the single active folder", len(nfsTokens), len(smbTokens))
	}
	if nfsTokens[0] == smbTokens[0] {
		t.Fatal("the two scopes minted byte-identical tokens; the scope word must distinguish them")
	}
	// 词形:解码核字段(与 helper 验签侧同形由 parity 钉测收口)。
	inner := strings.TrimPrefix(nfsTokens[0], sharingAuthorityWirePrefix)
	segments := strings.Split(inner, ".")
	if len(segments) != 2 {
		t.Fatalf("wire word = %q, want payload.signature", inner)
	}
	raw, err := base64.RawURLEncoding.DecodeString(segments[0])
	if err != nil {
		t.Fatalf("payload decode: %v", err)
	}
	var tok sharingAuthorityToken
	if err := json.Unmarshal(raw, &tok); err != nil {
		t.Fatalf("payload is not the pinned JSON wordform: %v", err)
	}
	if tok.Scope != sharingAuthorityScopeNFS || tok.Issuer != sharingAuthorityIssuer ||
		tok.V != sharingAuthorityVersion || tok.RootPath != root || tok.RelPath != "media" ||
		!strings.HasPrefix(tok.RootIdentity, "dir:") || tok.Nonce == "" {
		t.Fatalf("token fields = %+v, want the current-fact wordform", tok)
	}
	if !strings.HasPrefix(tok.NotBefore, "2026-11-20T11:59") || !strings.HasPrefix(tok.ExpiresAt, "2026-11-20T12:05") {
		t.Fatalf("window = [%s, %s], want the -60s/+5min wordform", tok.NotBefore, tok.ExpiresAt)
	}
}

// TestPathAuthorityFaceSkipsStaleRoots 约束①:ledger 已持 dir: 身份而当下
// 漂移的根不是当前有效资源事实——跳过(不给 token),不是签旧世界。
func TestPathAuthorityFaceSkipsStaleRoots(t *testing.T) {
	db := mustOpenCoreDB(t)
	root := t.TempDir()
	if err := os.MkdirAll(filepath.Join(root, "media"), 0o755); err != nil {
		t.Fatal(err)
	}
	space, err := storage.CreateSpace(context.Background(), db, storage.SpaceSpec{Name: "drifted"})
	if err != nil {
		t.Fatal(err)
	}
	// 绑定行携带一个 dir: 身份,但与真实观察不一致(登记后目录被换靶)。
	if _, err := storage.AdoptSpace(context.Background(), db, space.UID, space.EntityVersion, storage.BindingSpec{
		Provider: "fslocal",
		FsUUID:   "dir:999999:999999",
		Path:     root,
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := sharing.CreateFolder(context.Background(), db, sharing.FolderSpec{
		Name: "media", SpaceUID: space.UID, Path: "media",
	}); err != nil {
		t.Fatal(err)
	}
	dataDir := t.TempDir()
	priv, err := ensureSharingAuthorityKey(dataDir)
	if err != nil {
		t.Fatal(err)
	}
	face := &pathAuthorityFace{db: db, priv: priv, now: time.Now, pubDir: dataDir}
	tokens, err := face.issue(context.Background(), sharingAuthorityScopeNFS)
	if err != nil {
		t.Fatalf("issue over a stale root: %v (stale facts are skipped, not fatal)", err)
	}
	if len(tokens) != 0 {
		t.Fatalf("issue = %d tokens, want none (the root identity drifted since registration)", len(tokens))
	}
}

// TestSharingAuthorityWireParityHelperVerifiesCoreTokens 跨进程 parity 钉:
// contentcore 签发的 wire token 被 helper 验签面接受(真实树 + 钉定公钥文
// 件);串用 scope 与篡改都被 helper 拒绝。词形契约漂移任一侧即红。
func TestSharingAuthorityWireParityHelperVerifiesCoreTokens(t *testing.T) {
	face, _, folder := newAuthorityFaceFixture(t)
	fixed := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	face.now = func() time.Time { return fixed }
	tokens, err := face.issue(context.Background(), sharingAuthorityScopeNFS)
	if err != nil {
		t.Fatalf("issue: %v", err)
	}
	if len(tokens) != 1 {
		t.Fatalf("tokens = %d, want 1", len(tokens))
	}
	pubPath := filepath.Join(face.pubDir, sharingAuthorityPubKeyName)
	authority := helper.NewSharingAuthority(pubPath)
	authority.Now = func() time.Time { return fixed.Add(time.Minute) }
	if err := authority.Verify(helper.SharingScopeNFSExport, tokens, []string{folder}); err != nil {
		t.Fatalf("helper refused a core-signed token: %v", err)
	}
	if err := authority.Verify(helper.SharingScopeSMBShare, tokens, []string{folder}); err == nil {
		t.Fatal("cross-scope token must be refused")
	}
	inner := strings.TrimPrefix(tokens[0], sharingAuthorityWirePrefix)
	parts := strings.Split(inner, ".")
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		t.Fatal(err)
	}
	raw[0] ^= 0x01
	tampered := sharingAuthorityWirePrefix + base64.RawURLEncoding.EncodeToString(raw) + "." + parts[1]
	if err := authority.Verify(helper.SharingScopeNFSExport, []string{tampered}, []string{folder}); err == nil {
		t.Fatal("a tampered token must be refused")
	}
}

// TestPathAuthorityFaceEndpointWire 端点 wire:scope 词表外的 typed 拒绝、
// 信封形状({"tokens":[…],"issuedAt":…})、方法分派(POST 405)。
func TestPathAuthorityFaceEndpointWire(t *testing.T) {
	face, _, _ := newAuthorityFaceFixture(t)
	fixed := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	face.now = func() time.Time { return fixed }
	mux := face.handler()

	do := func(t *testing.T, method, target string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, target, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	rec := do(t, "GET", "/api/v1/service/sharing/path-authority?scope="+sharingAuthorityScopeNFS)
	if rec.Code != http.StatusOK {
		t.Fatalf("GET = %d, want 200", rec.Code)
	}
	var doc struct {
		Tokens   []string `json:"tokens"`
		IssuedAt string   `json:"issuedAt"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &doc); err != nil {
		t.Fatalf("body = %q: %v", rec.Body.String(), err)
	}
	if len(doc.Tokens) != 1 || doc.IssuedAt == "" {
		t.Fatalf("envelope = %+v, want one token and an issuedAt", doc)
	}
	if _, err := jsonx.ParseTime(doc.IssuedAt); err != nil {
		t.Fatalf("issuedAt %q is not the canonical layout: %v", doc.IssuedAt, err)
	}

	rec = do(t, "GET", "/api/v1/service/sharing/path-authority?scope=ftp.export")
	if rec.Code == http.StatusOK {
		t.Fatalf("scope outside the closed vocabulary = %d, want a typed refusal", rec.Code)
	}
	var env struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &env); err != nil || env.Error.Code != string(errs.CodeSchemaInvalid) {
		t.Fatalf("refusal body = %q, want a typed SCHEMA_INVALID envelope", rec.Body.String())
	}
	if rec := do(t, "POST", "/api/v1/service/sharing/path-authority?scope="+sharingAuthorityScopeNFS); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("POST = %d, want 405", rec.Code)
	}
}

// TestPathAuthorityOverlayDispatchesIssuerMethod — naslo-h3cee②:覆盖层
// 与同族形状一致(storageledger/servicefolders/serviceintegrations:路由
// 按 method+path 精确分派,未注册方法一律 405),按签发者实际使用的方法
// 分派(Manager 侧消费者 coreclient_sharing.go:177 走 GET):GET 命中
// 签发面,未注册方法不进面、不进 inner,其余 /api/v1/service/* 子树原样
// 委托 inner(行为零变化)。方法限定钉在覆盖层是纵深防御:签发面的拒绝
// 不应成为非 GET 请求进入服务命名空间的唯一闸。
func TestPathAuthorityOverlayDispatchesIssuerMethod(t *testing.T) {
	face, _, _ := newAuthorityFaceFixture(t)
	fixed := time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC)
	face.now = func() time.Time { return fixed }
	innerHit := false
	inner := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		innerHit = true
		w.WriteHeader(http.StatusTeapot)
	})
	mux := newServicePathAuthorityOverlay(face.handler(), inner)

	do := func(t *testing.T, method, target string) *httptest.ResponseRecorder {
		t.Helper()
		req := httptest.NewRequest(method, target, nil)
		rec := httptest.NewRecorder()
		mux.ServeHTTP(rec, req)
		return rec
	}

	// 签发者的方法(GET)命中面,inner 不接管。
	rec := do(t, "GET", "/api/v1/service/sharing/path-authority?scope="+sharingAuthorityScopeNFS)
	if rec.Code != http.StatusOK || innerHit {
		t.Fatalf("GET = %d innerHit=%v, want the issuance envelope via the face", rec.Code, innerHit)
	}
	// 未注册方法:405,面与 inner 都不触达。
	for _, method := range []string{"POST", "PUT", "DELETE"} {
		innerHit = false
		if rec := do(t, method, "/api/v1/service/sharing/path-authority?scope="+sharingAuthorityScopeNFS); rec.Code != http.StatusMethodNotAllowed {
			t.Fatalf("%s = %d, want 405 at the overlay", method, rec.Code)
		}
		if innerHit {
			t.Fatalf("%s reached the inner handler; the overlay must refuse unregistered methods itself", method)
		}
	}
	// 其余子树原样委托 inner(行为零变化)。
	innerHit = false
	if rec := do(t, "GET", "/api/v1/service/elsewhere"); rec.Code != http.StatusTeapot || !innerHit {
		t.Fatalf("delegation = %d innerHit=%v, want inner's teapot", rec.Code, innerHit)
	}
}
