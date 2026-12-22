package webdav

// 逐主体授权面真连竖切(naslo-klu 验收;照 smb verticalperm_test.go 形态:
// 四态授权行在真实数据面生效)。WebDAV 的形态是进程内标准实现——真实
// HTTP 客户端(标准库)打真实监听器、真实授权中间件、真实 boundedFS、
// 真实文件系统,全链路无外部二进制:
//
//	docs(rw mount)授权行:alice=RW bob=RO eve=NONE mallory=DENY
//
//	  alice(正确口令)PUT → 201,文件真落盘(写后必观察)
//	  bob  (RO 行)    PUT → 403,盘面零触碰;GET/PROPFIND 照常放行
//	  mallory(DENY 行)PROPFIND → 403(显式 deny)
//	  eve   (NONE 行) PROPFIND → 403(未授权——wire 与 deny 同形,区分
//	                    活在源字节与产品层,照 smb 先例)
//	  无凭据           PROPFIND → 401 + WWW-Authenticate: Basic 挑战
//	  坏口令/未知主体   → 401,与无凭据同一挑战形状(反枚举:认证边界
//	                    的失败彼此不可区分;403 只留给已通过认证的主体)
//
// 凭据核验走 fixture CredentialFace(映射比较);生产实现是装配层接线的
// 身份域 auth.Store 包装(authz.go 接缝注释)。
//
// 验收腿用 t.Error 而非 t.Fatal:各腿相互独立,一次运行产出每条腿的
// 独立证词(修前红纪律:每条腿先红,证据逐字存档)。

import (
	"bytes"
	"context"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"testing"
	"time"

	"naslo/internal/domain/identity/rights"
)

// testCreds 是 CredentialFace 的测试 fixture(主体 → 口令;生产实现 =
// 身份域 auth.Store 的布尔包装,见 authz.go)。
type testCreds map[string]string

func (f testCreds) VerifyBasic(principal, password string) bool {
	want, ok := f[principal]
	return ok && want == password
}

// davAs 以 Basic 凭据发一个 WebDAV 方法,返回状态码与体。
func davAs(t *testing.T, principal, password, method, url string, body []byte) (int, string, http.Header) {
	t.Helper()
	var rd io.Reader
	if body != nil {
		rd = bytes.NewReader(body)
	}
	req, err := http.NewRequest(method, url, rd)
	if err != nil {
		t.Fatal(err)
	}
	req.SetBasicAuth(principal, password)
	if method == "PROPFIND" {
		req.Header.Set("Depth", "1")
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	data, _ := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, string(data), resp.Header
}

// davAnonymous 发一个不带凭据的 WebDAV 方法(401 挑战腿)。
func davAnonymous(t *testing.T, method, url string) (int, http.Header) {
	t.Helper()
	req, err := http.NewRequest(method, url, nil)
	if err != nil {
		t.Fatal(err)
	}
	if method == "PROPFIND" {
		req.Header.Set("Depth", "1")
	}
	resp, err := (&http.Client{Timeout: 5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true}}).Do(req)
	if err != nil {
		t.Fatalf("%s %s: %v", method, url, err)
	}
	defer resp.Body.Close()
	_, _ = io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	return resp.StatusCode, resp.Header
}

func TestVerticalPrincipalAuthorizationFace(t *testing.T) {
	mountDir := filepath.Join(t.TempDir(), "data")
	if err := os.MkdirAll(mountDir, 0o755); err != nil {
		t.Fatal(err)
	}
	creds := testCreds{
		"alice":   "alice-口令-1!",
		"bob":     "bob-口令-2!",
		"eve":     "eve-口令-3!",
		"mallory": "mallory-口令-4!",
	}
	c := NewControl()
	c.Credentials = creds
	c.Probe = ProbeCredential{Principal: "alice", Password: creds["alice"]}

	in := RenderInput{
		Endpoint: Endpoint{Address: "127.0.0.1", Port: 0},
		Mounts: []MountSpec{{Name: "docs", Path: mountDir, ReadOnly: false,
			Access: []PrincipalAccess{
				{Principal: "alice", Access: rights.DisplayReadWrite},
				{Principal: "bob", Access: rights.DisplayReadOnly},
				{Principal: "eve", Access: rights.DisplayNone},
				{Principal: "mallory", Access: rights.DisplayDeny},
			}}},
	}
	var r ApplyReceipt
	var err error
	for attempt := 0; attempt < 5; attempt++ {
		in.Endpoint.Port = freePort(t)
		r, err = c.Apply(context.Background(), in)
		if err != nil {
			t.Fatalf("apply: %v", err)
		}
		if r.State == StateProvablyDead && isBindFailure(r.Err) {
			continue
		}
		break
	}
	if r.State != StateServing {
		t.Fatalf("receipt = %+v, want serving", r)
	}
	base := "http://" + r.Addr + "/docs"

	// --- 腿 1:rw 行主体 PUT 真落盘(写后必观察) --------------------------
	code, body, _ := davAs(t, "alice", creds["alice"], "PUT", base+"/alice.txt", []byte("rw-facet-probe"))
	if code != http.StatusCreated {
		t.Errorf("rw principal PUT = %d (%s), want 201", code, body)
	}
	got, err := os.ReadFile(filepath.Join(mountDir, "alice.txt"))
	if err != nil || string(got) != "rw-facet-probe" {
		t.Errorf("rw PUT ACKed but the data plane says otherwise: %q, %v (写后必观察)", got, err)
	}

	// --- 腿 2:ro 行主体 PUT 403,盘面零触碰;读族照常 ---------------------
	code, body, _ = davAs(t, "bob", creds["bob"], "PUT", base+"/bob.txt", []byte("nope"))
	if code != http.StatusForbidden {
		t.Errorf("ro principal PUT = %d (%s), want 403", code, body)
	}
	if _, statErr := os.Stat(filepath.Join(mountDir, "bob.txt")); statErr == nil {
		t.Error("ro principal's PUT reached the data plane (fail-open)")
	}
	code, body, _ = davAs(t, "bob", creds["bob"], "GET", base+"/alice.txt", nil)
	if code != http.StatusOK || string(body) != "rw-facet-probe" {
		t.Errorf("ro principal GET = %d (%q), want 200 with the file body", code, body)
	}
	code, _, _ = davAs(t, "bob", creds["bob"], "PROPFIND", base+"/", nil)
	if code != http.StatusMultiStatus {
		t.Errorf("ro principal PROPFIND = %d, want 207", code)
	}

	// --- 腿 3:deny 行主体 PROPFIND 拒(显式 deny) ------------------------
	code, body, _ = davAs(t, "mallory", creds["mallory"], "PROPFIND", base+"/", nil)
	if code != http.StatusForbidden {
		t.Errorf("deny principal PROPFIND = %d (%s), want 403", code, body)
	}

	// --- 腿 4:none 行主体拒(未授权——wire 与 deny 同形 403) --------------
	code, body, _ = davAs(t, "eve", creds["eve"], "PROPFIND", base+"/", nil)
	if code != http.StatusForbidden {
		t.Errorf("none principal PROPFIND = %d (%s), want 403 (the distinction from deny lives in the source bytes, not the wire)", code, body)
	}

	// --- 腿 5:无凭据 401 挑战(WWW-Authenticate: Basic) -------------------
	code, hdr := davAnonymous(t, "PROPFIND", base+"/")
	if code != http.StatusUnauthorized {
		t.Errorf("unauthenticated PROPFIND = %d, want 401 challenge", code)
	}
	if challenges := hdr.Values("WWW-Authenticate"); len(challenges) == 0 {
		t.Error("the 401 carries no WWW-Authenticate challenge (clients could not learn the scheme)")
	}

	// --- 腿 6:认证边界失败统一 401(反枚举:坏口令/未知主体与无凭据
	// 同一挑战形状;403 只属于已通过认证的主体) ---------------------------
	code, _, hdrBad := davAs(t, "alice", "wrong-口令", "PROPFIND", base+"/", nil)
	if code != http.StatusUnauthorized {
		t.Errorf("wrong-password PROPFIND = %d, want 401 (indistinguishable from no credentials)", code)
	}
	code, _, hdrUnknown := davAs(t, "no-such-principal", creds["alice"], "PROPFIND", base+"/", nil)
	if code != http.StatusUnauthorized {
		t.Errorf("unknown-principal PROPFIND = %d, want 401 (no username enumeration)", code)
	}
	if len(hdrBad.Values("WWW-Authenticate")) == 0 || len(hdrUnknown.Values("WWW-Authenticate")) == 0 {
		t.Error("authentication failures must carry the same WWW-Authenticate challenge shape")
	}

	// --- 腿 7:盘面总账——只有 alice 的探测文件存在 ------------------------
	entries, err := os.ReadDir(mountDir)
	if err != nil {
		t.Fatal(err)
	}
	for _, e := range entries {
		if e.Name() != "alice.txt" {
			t.Errorf("the data plane carries %q: only the rw principal's file may exist", e.Name())
		}
	}

	// 收尾:面停摆(SH-19 不涉及;退场清理由测试负责)。
	if _, serr := c.Stop(context.Background()); serr != nil {
		t.Fatal(serr)
	}
}
