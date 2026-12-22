package apps

// upgrade_preanchor_test.go — naslo-doa37 钉测:升级动词的事前版本锚与
// 数据面自报版本的精确判等。
//
//   - 事前锚:expectedVersion 在 load 后、任何盘面写之前先对齐——版本
//     错配 + 合法 spec = typed VERSION_CONFLICT 且零盘面写入(compose
//     与 .env 字节逐字节不变;immich 的 .env 携带 DBPassword,失败的
//     升级尤其不得把它落盘)。修前 place 先行、CAS 后至,错配的升级
//     已把新声明字节与 .env 落盘(行不动、漂移呈 Changed)。
//   - 精确判等:跨版本升级的验证腿(jellyfinUpgradeHooks.VerifyNew)
//     数据面自报版本必须逐字等于策展目标 tag。修前 strings.HasPrefix
//     无词边界(naslo-jd8j 裁决形状:10.11 会匹配 10.1;对现役目标
//     12.1.0,前缀词形 12.1.0.9 / 12.1.0-rc1 都会被误放行)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"testing"

	"naslo/integrations/immich"
	"naslo/integrations/jellyfin"
	"naslo/internal/errs"
)

// TestUpgradeJellyfinStaleVersionWritesNothing 钉事前锚的零盘面写入:
// 第一次升级成功(行 v→v+1)后,持旧版本的第二次升级(合法 spec)typed
// 拒,compose/.env 字节逐字节不变、行不动。
func TestUpgradeJellyfinStaleVersionWritesNothing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	media := filepath.Join(t.TempDir(), "media")
	if err := os.MkdirAll(media, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	h.installOkDownRuntime()
	app := h.mustInstallJellyfin("Jellyfin", 18252, "1000:1000",
		jellyfin.MediaMount{SharedFolderID: "sf_movies", HostPath: media})
	staleVersion := app.EntityVersion

	updated, _, err := h.svc.UpgradeJellyfin(ctx, app.UID, app.EntityVersion,
		JellyfinUpgradeSpec{HostPort: 18253, User: "1000:1000"})
	if err != nil {
		t.Fatalf("first upgrade: %v", err)
	}
	composeBefore, err := os.ReadFile(app.ComposePath)
	if err != nil {
		t.Fatalf("read compose: %v", err)
	}
	envBefore, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}

	_, _, err = h.svc.UpgradeJellyfin(ctx, app.UID, staleVersion, // 过期版本
		JellyfinUpgradeSpec{HostPort: 18254, User: "1000:1000",
			MediaMounts: []jellyfin.MediaMount{{SharedFolderID: "sf_movies", HostPath: media}}})
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale upgrade = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	composeAfter, err := os.ReadFile(app.ComposePath)
	if err != nil || string(composeAfter) != string(composeBefore) {
		t.Fatalf("version-conflicted upgrade wrote the declaration (err=%v)", err)
	}
	envAfter, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil || string(envAfter) != string(envBefore) {
		t.Fatalf("version-conflicted upgrade wrote the .env (err=%v)", err)
	}
	cur, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || cur.EntityVersion != updated.EntityVersion || cur.ComposeFingerprint != updated.ComposeFingerprint {
		t.Fatalf("record moved on the version-conflicted upgrade: %+v gerr=%v", cur, gerr)
	}
	if drift, derr := h.svc.ObserveCompose(ctx, app.UID); derr != nil || drift.State != DriftClean {
		t.Fatalf("post-refusal drift = %+v err=%v, want Clean (refusal precedes place)", drift, derr)
	}
}

// TestUpgradeImmichStaleVersionWritesNothing 钉 immich 同款事前锚:.env
// 含 DBPassword——版本错配的失败升级绝不把它落盘。
func TestUpgradeImmichStaleVersionWritesNothing(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	ext := filepath.Join(t.TempDir(), "ext")
	if err := os.MkdirAll(ext, 0o755); err != nil {
		t.Fatalf("mkdir: %v", err)
	}
	h.installOkDownRuntime()
	app := h.mustInstallImmich("Immich", 18291, nil)
	staleVersion := app.EntityVersion

	updated, _, err := h.svc.UpgradeImmich(ctx, app.UID, app.EntityVersion,
		ImmichUpgradeSpec{HostPort: 18294, DBPassword: testDBPassword})
	if err != nil {
		t.Fatalf("first upgrade: %v", err)
	}
	composeBefore, err := os.ReadFile(app.ComposePath)
	if err != nil {
		t.Fatalf("read compose: %v", err)
	}
	envBefore, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}

	_, _, err = h.svc.UpgradeImmich(ctx, app.UID, staleVersion, // 过期版本
		ImmichUpgradeSpec{HostPort: 18295, DBPassword: testDBPassword,
			External: []immich.ExternalLibrary{{FolderID: "sf-2", HostDir: ext}}})
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale upgrade = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	composeAfter, err := os.ReadFile(app.ComposePath)
	if err != nil || string(composeAfter) != string(composeBefore) {
		t.Fatalf("version-conflicted upgrade wrote the declaration (err=%v)", err)
	}
	envAfter, err := os.ReadFile(filepath.Join(h.composeRoot, app.UID, envFileName))
	if err != nil || string(envAfter) != string(envBefore) {
		t.Fatalf("version-conflicted upgrade wrote the .env (err=%v)", err)
	}
	cur, gerr := h.svc.GetApp(ctx, app.UID)
	if gerr != nil || cur.EntityVersion != updated.EntityVersion || cur.ComposeFingerprint != updated.ComposeFingerprint {
		t.Fatalf("record moved on the version-conflicted upgrade: %+v gerr=%v", cur, gerr)
	}
	if drift, derr := h.svc.ObserveCompose(ctx, app.UID); derr != nil || drift.State != DriftClean {
		t.Fatalf("post-refusal drift = %+v err=%v, want Clean (refusal precedes place)", drift, derr)
	}
}

// TestJellyfinVerifyNewRequiresExactTargetVersion 钉验证腿的精确判等:
// 数据面自报版本逐字等于策展目标 tag 才放行;任何以目标串为前缀的其他
// 词形(12.1.0.9 / 12.1.0-rc1)typed 拒——修前前缀判等会把它们误放行。
func TestJellyfinVerifyNewRequiresExactTargetVersion(t *testing.T) {
	h := newHarness(t)
	cases := []struct {
		note     string
		reported string
		wantErr  bool
	}{
		{note: "exact target", reported: jellyfin.TargetVersion(), wantErr: false},
		{note: "prefix extension 12.1.0.9", reported: jellyfin.TargetVersion() + ".9", wantErr: true},
		{note: "two-digit minor word shape", reported: "12.10.0", wantErr: true},
		{note: "prerelease build", reported: jellyfin.TargetVersion() + "-rc1", wantErr: true},
	}
	for _, tc := range cases {
		srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case jellyfin.HealthPath:
				_, _ = w.Write([]byte(jellyfin.HealthOK))
			case "/System/Info/Public":
				w.Header().Set("Content-Type", "application/json")
				_ = json.NewEncoder(w).Encode(map[string]string{"Version": tc.reported})
			default:
				http.NotFound(w, r)
			}
		}))
		port, perr := strconv.Atoi(strings.TrimPrefix(srv.URL, "http://127.0.0.1:"))
		if perr != nil {
			srv.Close()
			t.Fatalf("test server port: %v", perr)
		}
		hooks := jellyfinUpgradeHooks(h.svc, "u-verify", JellyfinUpgradeSpec{HostPort: port})
		_, err := hooks.VerifyNew(context.Background())
		srv.Close()
		if tc.wantErr && !errs.Is(err, errs.CodeDependencyBlocked) {
			t.Fatalf("%s: reported %q verified = %v, want DEPENDENCY_BLOCKED", tc.note, tc.reported, err)
		}
		if !tc.wantErr && err != nil {
			t.Fatalf("%s: reported %q refused = %v", tc.note, tc.reported, err)
		}
	}
}
