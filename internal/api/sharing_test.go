package api

// sharing_test.go — sharing 面钉测(naslo-axg):会话门、文件夹 CRUD
// (创建=导入已有目录、If-Match 墓碑 CAS、typed 拒绝逐字透传)、协议
// binding 挂接(随行权限语义冲突告警)、冲突查询、严格解码与预算。
//
// stub 全部本文件独立命名(catalog.go 同款纪律:不与并行改动中的既有
// 测试文件共享符号)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

const sharingTestSession = "sharing-session-token"

// sharingStubSessions 只认 sharingTestSession。
type sharingStubSessions struct{}

func (sharingStubSessions) ResolveSession(rawToken string, _ time.Time) (SessionPrincipal, error) {
	if rawToken == sharingTestSession {
		return SessionPrincipal{UID: "u-admin", Name: "admin"}, nil
	}
	return SessionPrincipal{}, errs.E(errs.CodeUnauthorized, "sharing-test: invalid session")
}

// sharingStubSurface 是 SharingSurface 的可编程 stub:记录调用、按需
// 回 typed 拒绝。
type sharingStubSurface struct {
	folders          []SharingFolderView
	created          []SharingFolderCreate
	updated          []sharingUpdateCall
	deleted          []sharingDeleteCall
	gotFolders       []string
	bindings         []SharingBindingView
	createdBinding   []sharingBindingCall
	conflictsFor     []string
	bindingWarnings  []SharingConflictWarning
	conflictWarnings []SharingConflictWarning
	failWith         error
	// 启停动词(naslo-lzw):记录调用并按需回 typed 拒绝/应答行。
	toggled    []sharingToggleCall
	toggleView SharingBindingView
	// 删除动词(naslo-allv):记录调用并按需回回执。
	deletedBinding []sharingBindingDeleteCall
	deleteView     SharingBindingDeleteView
}

type sharingBindingDeleteCall struct {
	folderUID  string
	bindingUID string
	expected   int64
}

type sharingToggleCall struct {
	folderUID  string
	bindingUID string
	enable     bool
	expected   int64
}

type sharingDeleteCall struct {
	uid      string
	expected int64
}

type sharingUpdateCall struct {
	uid      string
	expected int64
	in       SharingFolderUpdate
}

type sharingBindingCall struct {
	folderUID string
	in        SharingBindingCreate
}

func (s *sharingStubSurface) ListFolders(context.Context) ([]SharingFolderView, error) {
	if s.failWith != nil {
		return nil, s.failWith
	}
	return s.folders, nil
}

func (s *sharingStubSurface) GetFolder(_ context.Context, uid string) (SharingFolderView, error) {
	if s.failWith != nil {
		return SharingFolderView{}, s.failWith
	}
	s.gotFolders = append(s.gotFolders, uid)
	return SharingFolderView{UID: uid, Name: "media", SpaceUID: "spc-1", Path: "media",
		Status: "Active", EntityVersion: 3, CreatedAt: "c", UpdatedAt: "u"}, nil
}

func (s *sharingStubSurface) CreateFolder(_ context.Context, in SharingFolderCreate) (SharingFolderView, error) {
	if s.failWith != nil {
		return SharingFolderView{}, s.failWith
	}
	s.created = append(s.created, in)
	return SharingFolderView{UID: "shf-new", Name: in.Name, SpaceUID: in.SpaceUID,
		Path: in.Path, ReadOnly: in.ReadOnly, ProtocolHidden: in.ProtocolHidden,
		UIHidden: in.UIHidden, Status: "Active", EntityVersion: 1,
		CreatedAt: "c", UpdatedAt: "u"}, nil
}

func (s *sharingStubSurface) DeleteFolder(_ context.Context, uid string, expectedVersion int64, actor string) error {
	if s.failWith != nil {
		return s.failWith
	}
	s.deleted = append(s.deleted, sharingDeleteCall{uid: uid, expected: expectedVersion})
	return nil
}

func (s *sharingStubSurface) UpdateFolder(_ context.Context, uid string, expectedVersion int64, in SharingFolderUpdate) (SharingFolderView, error) {
	if s.failWith != nil {
		return SharingFolderView{}, s.failWith
	}
	s.updated = append(s.updated, sharingUpdateCall{uid: uid, expected: expectedVersion, in: in})
	return SharingFolderView{UID: uid, Name: in.Name, SpaceUID: "spc-1", Path: in.Path,
		ReadOnly: in.ReadOnly, ProtocolHidden: in.ProtocolHidden, UIHidden: in.UIHidden,
		Status: "Active", EntityVersion: expectedVersion + 1,
		CreatedAt: "c", UpdatedAt: "u"}, nil
}

func (s *sharingStubSurface) ListBindings(_ context.Context, folderUID string) ([]SharingBindingView, error) {
	if s.failWith != nil {
		return nil, s.failWith
	}
	return s.bindings, nil
}

func (s *sharingStubSurface) CreateBinding(_ context.Context, folderUID string, in SharingBindingCreate) (SharingBindingView, []SharingConflictWarning, error) {
	if s.failWith != nil {
		return SharingBindingView{}, nil, s.failWith
	}
	s.createdBinding = append(s.createdBinding, sharingBindingCall{folderUID: folderUID, in: in})
	return SharingBindingView{UID: "shb-new", FolderUID: folderUID, Protocol: in.Protocol,
		ShareName: in.ShareName, AccessSemantics: in.AccessSemantics,
		Config: in.Config, Status: "Enabled", EntityVersion: 1,
		CreatedAt: "c", UpdatedAt: "u"}, s.bindingWarnings, nil
}

func (s *sharingStubSurface) EnableBinding(_ context.Context, folderUID, bindingUID string, expectedVersion int64) (SharingBindingView, error) {
	return s.toggle(folderUID, bindingUID, true, expectedVersion)
}

func (s *sharingStubSurface) DisableBinding(_ context.Context, folderUID, bindingUID string, expectedVersion int64) (SharingBindingView, error) {
	return s.toggle(folderUID, bindingUID, false, expectedVersion)
}

func (s *sharingStubSurface) toggle(folderUID, bindingUID string, enable bool, expectedVersion int64) (SharingBindingView, error) {
	if s.failWith != nil {
		return SharingBindingView{}, s.failWith
	}
	s.toggled = append(s.toggled, sharingToggleCall{
		folderUID: folderUID, bindingUID: bindingUID, enable: enable, expected: expectedVersion,
	})
	return s.toggleView, nil
}

func (s *sharingStubSurface) DeleteBinding(_ context.Context, folderUID, bindingUID string, expectedVersion int64) (SharingBindingDeleteView, error) {
	if s.failWith != nil {
		return SharingBindingDeleteView{}, s.failWith
	}
	s.deletedBinding = append(s.deletedBinding, sharingBindingDeleteCall{
		folderUID: folderUID, bindingUID: bindingUID, expected: expectedVersion,
	})
	return s.deleteView, nil
}

func (s *sharingStubSurface) FolderConflicts(_ context.Context, folderUID string) ([]SharingConflictWarning, error) {
	if s.failWith != nil {
		return nil, s.failWith
	}
	s.conflictsFor = append(s.conflictsFor, folderUID)
	return s.conflictWarnings, nil
}

func newSharingServer(t *testing.T, surface SharingSurface) *httptest.Server {
	t.Helper()
	return newSharingServerWithNestedHints(t, surface, nil)
}

// newSharingServerWithNestedHints 是带 NFS 嵌套导出提示缝的服务器形状
// (naslo-uwy6;nil = 缝缺席的装配形状)。
func newSharingServerWithNestedHints(t *testing.T, surface SharingSurface, hints func(ctx context.Context) ([]SharingNestedExportWarning, error)) *httptest.Server {
	t.Helper()
	svc, err := NewSharingService(SharingDeps{
		Surface: surface, Sessions: sharingStubSessions{},
		Authorize:         func(SessionPrincipal) error { return nil }, // 角色门放行(naslo-t80 钉测另设)
		NestedExportHints: hints,
	})
	if err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(svc.Handler())
	t.Cleanup(srv.Close)
	return srv
}

func sharingDo(t *testing.T, srv *httptest.Server, method, path, session, body string) *http.Response {
	t.Helper()
	return sharingDoMatch(t, srv, method, path, session, body, "")
}

func sharingDoMatch(t *testing.T, srv *httptest.Server, method, path, session, body, ifMatch string) *http.Response {
	t.Helper()
	req, err := http.NewRequest(method, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	if ifMatch != "" {
		req.Header.Set("If-Match", ifMatch)
	}
	if session != "" {
		req.AddCookie(&http.Cookie{Name: SessionCookieName, Value: session})
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = resp.Body.Close() })
	return resp
}

func sharingReadAll(t *testing.T, resp *http.Response) string {
	t.Helper()
	buf := make([]byte, 0, 4096)
	tmp := make([]byte, 1024)
	for {
		n, err := resp.Body.Read(tmp)
		buf = append(buf, tmp[:n]...)
		if err != nil {
			break
		}
	}
	return string(buf)
}

type sharingEnvelope struct {
	Error struct {
		Code    string            `json:"code"`
		Message string            `json:"message"`
		Details map[string]string `json:"details"`
	} `json:"error"`
}

func decodeSharingEnvelope(t *testing.T, resp *http.Response) sharingEnvelope {
	t.Helper()
	var e sharingEnvelope
	if err := jsonx.DecodeStrict([]byte(sharingReadAll(t, resp)), &e); err != nil {
		t.Fatalf("envelope decode: %v", err)
	}
	return e
}

func TestSharingRequiresSession(t *testing.T) {
	srv := newSharingServer(t, &sharingStubSurface{})
	for _, path := range []string{
		"/api/v1/sharing/folders",
		"/api/v1/sharing/folders/shf-1",
		"/api/v1/sharing/folders/shf-1/bindings",
		"/api/v1/sharing/folders/shf-1/conflicts",
	} {
		resp := sharingDo(t, srv, http.MethodGet, path, "", "")
		if resp.StatusCode != http.StatusUnauthorized {
			t.Fatalf("%s without session = %d, want 401", path, resp.StatusCode)
		}
		if e := decodeSharingEnvelope(t, resp); e.Error.Code != "UNAUTHORIZED" {
			t.Fatalf("code = %q, want UNAUTHORIZED", e.Error.Code)
		}
	}
	// 方法特定路由用各自的方法钉会话门(PUT folder 的 If-Match 门在会话
	// 门之后:缺席 If-Match 不改 401 答)。
	resp := sharingDo(t, srv, http.MethodPut, "/api/v1/sharing/folders/shf-1", "", `{"name":"x","path":"x","readOnly":false}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("PUT folder without session = %d, want 401", resp.StatusCode)
	}
	resp = sharingDo(t, srv, http.MethodDelete, "/api/v1/sharing/folders/shf-1", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("DELETE folder without session = %d, want 401", resp.StatusCode)
	}
	resp = sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings", "",
		`{"protocol":"SMB","shareName":"x","accessSemantics":"POSIX_PORTABLE"}`)
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("POST binding without session = %d, want 401", resp.StatusCode)
	}
	resp = sharingDo(t, srv, http.MethodGet, "/api/v1/sharing/folders", "wrong-token", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("bad token = %d, want 401", resp.StatusCode)
	}
}

// TestSharingFoldersCRUD 钉列表(空集 [])、创建(=导入已有目录:逐字
// 转发,201)、按 UID 读取与 typed 拒绝透传。
func TestSharingFoldersCRUD(t *testing.T) {
	surface := &sharingStubSurface{}
	srv := newSharingServer(t, surface)

	// 空列表:[] 不是 null(诚实空答)。
	resp := sharingDo(t, srv, http.MethodGet, "/api/v1/sharing/folders", sharingTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d, want 200", resp.StatusCode)
	}
	if body := sharingReadAll(t, resp); !strings.Contains(body, `"folders":[]`) {
		t.Fatalf("empty list must render [], got: %s", body)
	}

	// 创建:请求体逐字转发;uid 由服务端铸造(请求体没有 uid 字段,
	// 带 uid 的体被严格解码 422)。
	resp = sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders", sharingTestSession,
		`{"name":"media","spaceUid":"spc-1","path":"media","readOnly":true}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d, want 201: %s", resp.StatusCode, sharingReadAll(t, resp))
	}
	if len(surface.created) != 1 || surface.created[0] != (SharingFolderCreate{
		Name: "media", SpaceUID: "spc-1", Path: "media", ReadOnly: true}) {
		t.Fatalf("create call = %+v", surface.created)
	}
	if body := sharingReadAll(t, resp); !strings.Contains(body, `"uid":"shf-new"`) ||
		!strings.Contains(body, `"readOnly":true`) {
		t.Fatalf("created view projection unexpected: %s", body)
	}

	resp = sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders", sharingTestSession,
		`{"name":"x","spaceUid":"spc-1","path":"x","uid":"shf-forged"}`)
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("forged uid = %d, want 422", resp.StatusCode)
	}
	if len(surface.created) != 1 {
		t.Fatalf("refused body must not reach the domain")
	}

	// 读取:typed NOT_FOUND 逐字透传。
	resp = sharingDo(t, srv, http.MethodGet, "/api/v1/sharing/folders/shf-404", sharingTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("get = %d, want 200", resp.StatusCode)
	}
	surface.failWith = errs.E(errs.CodeNotFound, "shared folder not found")
	resp = sharingDo(t, srv, http.MethodGet, "/api/v1/sharing/folders/shf-404", sharingTestSession, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("typed refusal = %d, want 404", resp.StatusCode)
	}
	if e := decodeSharingEnvelope(t, resp); e.Error.Code != "NOT_FOUND" {
		t.Fatalf("code = %q, want NOT_FOUND", e.Error.Code)
	}
}

// TestSharingDeleteFolderIfMatchGate 钉墓碑 CAS 的版本门(upload commit
// 先例):If-Match 缺席/非整数 → 428 且面零接触;合法值逐字到面;stale
// (RESOURCE_VERSION_CONFLICT)与二次删除(DEPENDENCY_BLOCKED)typed
// 透传——§4.3 三栏语义的传输侧:拒绝旧提交并回传当前版本。
func TestSharingDeleteFolderIfMatchGate(t *testing.T) {
	surface := &sharingStubSurface{}
	srv := newSharingServer(t, surface)

	resp := sharingDo(t, srv, http.MethodDelete, "/api/v1/sharing/folders/shf-1", sharingTestSession, "")
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing If-Match = %d, want 428 (body %s)", resp.StatusCode, sharingReadAll(t, resp))
	}
	env := decodeSharingEnvelope(t, resp)
	if env.Error.Code != "PRECONDITION_REQUIRED" || env.Error.Details["field"] != "If-Match" {
		t.Fatalf("missing If-Match envelope = %+v", env.Error)
	}
	resp = sharingDoMatch(t, srv, http.MethodDelete, "/api/v1/sharing/folders/shf-1", sharingTestSession, "", "v3")
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("non-integer If-Match = %d, want 428", resp.StatusCode)
	}
	if len(surface.deleted) != 0 {
		t.Fatalf("refused deletes must not reach the surface, calls = %d", len(surface.deleted))
	}

	resp = sharingDoMatch(t, srv, http.MethodDelete, "/api/v1/sharing/folders/shf-1", sharingTestSession, "", "3")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete = %d, want 200: %s", resp.StatusCode, sharingReadAll(t, resp))
	}
	if len(surface.deleted) != 1 || surface.deleted[0].uid != "shf-1" || surface.deleted[0].expected != 3 {
		t.Fatalf("delete call = %+v", surface.deleted)
	}

	// stale 提交:域回 RESOURCE_VERSION_CONFLICT 携带当前版本,逐字透传
	// (客户端基于新基线重读重提,不盲重试)。
	surface.failWith = errs.E(errs.CodeVersionConflict,
		"shared folder shf-1 changed under the caller: expected entity_version 3, current 7",
		"uid", "shf-1", "expectedVersion", "3", "currentVersion", "7")
	resp = sharingDoMatch(t, srv, http.MethodDelete, "/api/v1/sharing/folders/shf-1", sharingTestSession, "", "3")
	if resp.StatusCode != errs.CodeVersionConflict.HTTPStatus() {
		t.Fatalf("stale delete = %d, want 409", resp.StatusCode)
	}
	env = decodeSharingEnvelope(t, resp)
	if env.Error.Code != "RESOURCE_VERSION_CONFLICT" || env.Error.Details["currentVersion"] != "7" {
		t.Fatalf("stale delete envelope = %+v", env.Error)
	}

	// 对墓碑的二次删除:DEPENDENCY_BLOCKED(删除不是可重复授予)。
	surface.failWith = errs.E(errs.CodeDependencyBlocked,
		"shared folder shf-1 is already deleted: tombstone in place", "uid", "shf-1")
	resp = sharingDoMatch(t, srv, http.MethodDelete, "/api/v1/sharing/folders/shf-1", sharingTestSession, "", "7")
	if resp.StatusCode != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("double delete = %d, want 409", resp.StatusCode)
	}
	if e := decodeSharingEnvelope(t, resp); e.Error.Code != "DEPENDENCY_BLOCKED" {
		t.Fatalf("code = %q, want DEPENDENCY_BLOCKED", e.Error.Code)
	}
}

// TestSharingBindingsListAndCreate 钉 binding 面:列表(空集 [])、挂接
// (201 + 随行告警集)、config 对象原文转发、typed 拒绝透传。
func TestSharingBindingsListAndCreate(t *testing.T) {
	surface := &sharingStubSurface{}
	srv := newSharingServer(t, surface)

	resp := sharingDo(t, srv, http.MethodGet, "/api/v1/sharing/folders/shf-1/bindings", sharingTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("bindings list = %d, want 200", resp.StatusCode)
	}
	if body := sharingReadAll(t, resp); !strings.Contains(body, `"bindings":[]`) {
		t.Fatalf("empty bindings must render [], got: %s", body)
	}

	// 挂接 SMB(导入→开 SMB 的域动词):config 嵌套对象原文携带。
	resp = sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings", sharingTestSession,
		`{"protocol":"smb","shareName":"media","accessSemantics":"POSIX_PORTABLE","config":{"aclMode":"POSIX_PORTABLE"}}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create binding = %d, want 201: %s", resp.StatusCode, sharingReadAll(t, resp))
	}
	if len(surface.createdBinding) != 1 || surface.createdBinding[0].folderUID != "shf-1" ||
		surface.createdBinding[0].in.Protocol != "smb" || surface.createdBinding[0].in.ShareName != "media" ||
		surface.createdBinding[0].in.AccessSemantics != "POSIX_PORTABLE" ||
		string(surface.createdBinding[0].in.Config) != `{"aclMode":"POSIX_PORTABLE"}` {
		t.Fatalf("create binding call = %+v", surface.createdBinding)
	}
	body := sharingReadAll(t, resp)
	if !strings.Contains(body, `"binding":{"uid":"shb-new"`) ||
		!strings.Contains(body, `"config":{"aclMode":"POSIX_PORTABLE"}`) ||
		!strings.Contains(body, `"warnings":[]`) {
		t.Fatalf("created binding projection unexpected: %s", body)
	}

	// 无 config(域"未记录"=空串):应答如实省略 config 字段。
	resp = sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings", sharingTestSession,
		`{"protocol":"nfs","shareName":"media-nfs","accessSemantics":"NATIVE"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create binding 2 = %d, want 201", resp.StatusCode)
	}
	if body := sharingReadAll(t, resp); strings.Contains(body, `"config"`) {
		t.Fatalf("absent config must be omitted honestly: %s", body)
	}

	// 词汇外语义/重复挂接是域 typed 拒绝,本面逐字透传(不复制词汇)。
	surface.failWith = errs.E(errs.CodeSchemaInvalid,
		`binding access semantics "ADMIN" is not in the vocabulary (NATIVE/POSIX_PORTABLE/WINDOWS_ACL)`,
		"field", "accessSemantics")
	resp = sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings", sharingTestSession,
		`{"protocol":"smb","shareName":"x","accessSemantics":"ADMIN"}`)
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("out-of-vocabulary semantics = %d, want 422", resp.StatusCode)
	}
	surface.failWith = errs.E(errs.CodeAlreadyExists,
		"protocol SMB is already bound to shared folder shf-1")
	resp = sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings", sharingTestSession,
		`{"protocol":"smb","shareName":"media","accessSemantics":"NATIVE"}`)
	if resp.StatusCode != errs.CodeAlreadyExists.HTTPStatus() {
		t.Fatalf("duplicate binding = %d, want 409", resp.StatusCode)
	}
}

// TestSharingBindingCreateCarriesWarnings 钉 CreateBinding 的告警随行:
// 语义冲突告警随 201 应答呈现,不阻塞写入(§5.2"不强行统一")。
func TestSharingBindingCreateCarriesWarnings(t *testing.T) {
	surface := &sharingStubSurface{bindingWarnings: []SharingConflictWarning{{
		FolderUID: "shf-1", ProtocolA: "SMB", ProtocolB: "NFS",
		Kind:   "PERMISSION_SEMANTICS_MISMATCH",
		Detail: "SMB binding declares WINDOWS_ACL permission semantics, NFS binding declares POSIX_PORTABLE; the folder's protocols are not unified (architecture.md §5.2)",
	}}}
	srv := newSharingServer(t, surface)
	resp := sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings", sharingTestSession,
		`{"protocol":"nfs","shareName":"media-nfs","accessSemantics":"NATIVE"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create binding = %d, want 201", resp.StatusCode)
	}
	body := sharingReadAll(t, resp)
	for _, want := range []string{
		`"folderUid":"shf-1"`, `"protocolA":"SMB"`, `"protocolB":"NFS"`,
		`"kind":"PERMISSION_SEMANTICS_MISMATCH"`,
	} {
		if !strings.Contains(body, want) {
			t.Fatalf("warnings body missing %s: %s", want, body)
		}
	}
}

// TestSharingFolderConflictsQuery 钉冲突查询(axg 票面点名的 drift 冲突
// 查询面):空集 []、告警逐字透传、未知 folder 的 typed NOT_FOUND 不吞
// (域 FolderConflicts 复用 binding 读取的 NOT_FOUND)。
func TestSharingFolderConflictsQuery(t *testing.T) {
	surface := &sharingStubSurface{}
	srv := newSharingServer(t, surface)

	resp := sharingDo(t, srv, http.MethodGet, "/api/v1/sharing/folders/shf-1/conflicts", sharingTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("conflicts = %d, want 200", resp.StatusCode)
	}
	if body := sharingReadAll(t, resp); !strings.Contains(body, `"warnings":[]`) {
		t.Fatalf("empty warnings must render [], got: %s", body)
	}

	surface.conflictWarnings = []SharingConflictWarning{{
		FolderUID: "shf-1", ProtocolA: "SMB", ProtocolB: "WEBDAV",
		Kind: "PERMISSION_SEMANTICS_MISMATCH", Detail: "d",
	}}
	resp = sharingDo(t, srv, http.MethodGet, "/api/v1/sharing/folders/shf-1/conflicts", sharingTestSession, "")
	body := sharingReadAll(t, resp)
	if !strings.Contains(body, `"folderUid":"shf-1"`) || !strings.Contains(body, `"protocolB":"WEBDAV"`) {
		t.Fatalf("conflicts projection unexpected: %s", body)
	}

	surface.failWith = errs.E(errs.CodeNotFound, "share binding not found")
	resp = sharingDo(t, srv, http.MethodGet, "/api/v1/sharing/folders/shf-404/conflicts", sharingTestSession, "")
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("unknown folder conflicts = %d, want 404", resp.StatusCode)
	}
}

func TestSharingMethodNotAllowed(t *testing.T) {
	srv := newSharingServer(t, &sharingStubSurface{})
	resp := sharingDo(t, srv, http.MethodGet, "/api/v1/sharing/folders", sharingTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("precondition = %d", resp.StatusCode)
	}
	// UpdateFolder 已落地(naslo-o8h):PUT 挂了 If-Match 门,缺席 428 而
	// 不是 405——「无动词」的旧钉测随动词落地翻正。
	resp = sharingDo(t, srv, http.MethodPut, "/api/v1/sharing/folders/shf-1", sharingTestSession,
		`{"name":"x","path":"x","readOnly":false}`)
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("PUT folder without If-Match = %d, want 428", resp.StatusCode)
	}
	resp = sharingDo(t, srv, http.MethodDelete, "/api/v1/sharing/folders/shf-1/bindings", sharingTestSession, "")
	if resp.StatusCode != http.StatusMethodNotAllowed {
		t.Fatalf("DELETE bindings = %d, want 405", resp.StatusCode)
	}
	// folder 授权行端点族已随 share_folder_grants 模型退役(naslo-oivm.4):
	// 未注册 pattern = 404(不是 405——动词不存在,面不存在)。
	resp = sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders/shf-1/grants/usr-1", sharingTestSession,
		`{"access":"RW"}`)
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("POST grant = %d, want 404 (the endpoint family is retired)", resp.StatusCode)
	}
}

// TestSharingBodyBudget 钉创建预算(16 KiB 小定形):超预算 413 且面
// 零接触。
func TestSharingBodyBudget(t *testing.T) {
	surface := &sharingStubSurface{}
	srv := newSharingServer(t, surface)
	big := `{"name":"` + strings.Repeat("x", MaxSharingFolderBodyBytes) + `"}`
	resp := sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders", sharingTestSession, big)
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize body = %d, want 413", resp.StatusCode)
	}
	if e := decodeSharingEnvelope(t, resp); e.Error.Code != "PAYLOAD_TOO_LARGE" {
		t.Fatalf("code = %q, want PAYLOAD_TOO_LARGE", e.Error.Code)
	}
	if len(surface.created) != 0 {
		t.Fatalf("refused body must not reach the domain")
	}
}

// 构造期 fail-closed:没有会话门或角色门的共享面不允许存在(naslo-t80)。
func TestSharingServiceConstructionFailClosed(t *testing.T) {
	surface := &sharingStubSurface{}
	if _, err := NewSharingService(SharingDeps{Sessions: sharingStubSessions{}}); err == nil {
		t.Fatal("missing surface accepted")
	}
	if _, err := NewSharingService(SharingDeps{Surface: surface}); err == nil {
		t.Fatal("missing session resolver accepted")
	}
	if _, err := NewSharingService(SharingDeps{Surface: surface, Sessions: sharingStubSessions{}}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil authorizer err = %v, want INTERNAL (fail-open 禁止)", err)
	}

}

// TestSharingUpdateFolderIfMatchGate 钉更新面(naslo-o8h):与 DELETE 同
// 一 If-Match 门(缺席/非整数 428 且面零接触);全量体逐字转发,应答是
// 前进后的投影;stale(RESOURCE_VERSION_CONFLICT)与墓碑更新
// (DEPENDENCY_BLOCKED)typed 透传。
func TestSharingUpdateFolderIfMatchGate(t *testing.T) {
	surface := &sharingStubSurface{}
	srv := newSharingServer(t, surface)

	resp := sharingDo(t, srv, http.MethodPut, "/api/v1/sharing/folders/shf-1", sharingTestSession,
		`{"name":"media2","path":"media/two","readOnly":true}`)
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing If-Match = %d, want 428", resp.StatusCode)
	}
	if e := decodeSharingEnvelope(t, resp); e.Error.Details["field"] != "If-Match" {
		t.Fatalf("missing If-Match envelope = %+v", e.Error)
	}
	resp = sharingDoMatch(t, srv, http.MethodPut, "/api/v1/sharing/folders/shf-1", sharingTestSession,
		`{"name":"media2","path":"media/two","readOnly":true}`, "v2")
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("non-integer If-Match = %d, want 428", resp.StatusCode)
	}
	if len(surface.updated) != 0 {
		t.Fatalf("refused updates must not reach the surface, calls = %d", len(surface.updated))
	}

	resp = sharingDoMatch(t, srv, http.MethodPut, "/api/v1/sharing/folders/shf-1", sharingTestSession,
		`{"name":"media2","path":"media/two","readOnly":true}`, "2")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update = %d, want 200: %s", resp.StatusCode, sharingReadAll(t, resp))
	}
	if len(surface.updated) != 1 || surface.updated[0].uid != "shf-1" ||
		surface.updated[0].expected != 2 ||
		surface.updated[0].in != (SharingFolderUpdate{Name: "media2", Path: "media/two", ReadOnly: true}) {
		t.Fatalf("update call = %+v", surface.updated)
	}
	body := sharingReadAll(t, resp)
	if !strings.Contains(body, `"name":"media2"`) || !strings.Contains(body, `"readOnly":true`) ||
		!strings.Contains(body, `"entityVersion":3`) {
		t.Fatalf("updated projection unexpected: %s", body)
	}

	// stale:域回 RESOURCE_VERSION_CONFLICT 携带当前版本(§4.3)。
	surface.failWith = errs.E(errs.CodeVersionConflict,
		"shared folder shf-1 changed under the caller: expected entity version 2, current 5",
		"uid", "shf-1", "expectedVersion", "2", "currentVersion", "5")
	resp = sharingDoMatch(t, srv, http.MethodPut, "/api/v1/sharing/folders/shf-1", sharingTestSession,
		`{"name":"x","path":"x","readOnly":false}`, "2")
	if resp.StatusCode != errs.CodeVersionConflict.HTTPStatus() {
		t.Fatalf("stale update = %d, want 409", resp.StatusCode)
	}
	if e := decodeSharingEnvelope(t, resp); e.Error.Code != "RESOURCE_VERSION_CONFLICT" {
		t.Fatalf("code = %q, want RESOURCE_VERSION_CONFLICT", e.Error.Code)
	}

	// 墓碑更新:DEPENDENCY_BLOCKED(墓碑冻结)。
	surface.failWith = errs.E(errs.CodeDependencyBlocked,
		"shared folder shf-1 is already deleted: tombstone in place", "uid", "shf-1")
	resp = sharingDoMatch(t, srv, http.MethodPut, "/api/v1/sharing/folders/shf-1", sharingTestSession,
		`{"name":"x","path":"x","readOnly":false}`, "5")
	if resp.StatusCode != errs.CodeDependencyBlocked.HTTPStatus() {
		t.Fatalf("tombstone update = %d, want 409", resp.StatusCode)
	}

	// 严格解码:未知字段 422,面零接触。
	surface.failWith = nil
	resp = sharingDoMatch(t, srv, http.MethodPut, "/api/v1/sharing/folders/shf-1", sharingTestSession,
		`{"name":"x","path":"x","readOnly":false,"spaceUid":"spc-9"}`, "5")
	if resp.StatusCode != errs.CodeSchemaInvalid.HTTPStatus() {
		t.Fatalf("unknown field = %d, want 422 (SpaceUID is not updatable)", resp.StatusCode)
	}
	if len(surface.updated) != 1 {
		t.Fatalf("refused bodies must not reach the surface, calls = %d", len(surface.updated))
	}
}

// TestSharingFolderHiddenDimensionsFace 钉隐藏两维的传输形状(naslo-e55;
// qna/02 §B10):创建与更新体携带 protocolHidden/uiHidden 逐字转发到域,
// 投影逐字段回传;两维独立——只置其一的体不得派生另一维(投影以面收到
// 的体为准)。缺省(体缺席两字段)= false。
func TestSharingFolderHiddenDimensionsFace(t *testing.T) {
	surface := &sharingStubSurface{}
	srv := newSharingServer(t, surface)

	// 创建:protocolHidden=true / uiHidden 省略(false)——恰一维置位。
	resp := sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders", sharingTestSession,
		`{"name":"h","spaceUid":"spc-1","path":"h","readOnly":false,"protocolHidden":true}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create = %d, want 201: %s", resp.StatusCode, sharingReadAll(t, resp))
	}
	if len(surface.created) != 1 || surface.created[0] != (SharingFolderCreate{
		Name: "h", SpaceUID: "spc-1", Path: "h",
		ReadOnly: false, ProtocolHidden: true, UIHidden: false}) {
		t.Fatalf("create call = %+v", surface.created)
	}
	if body := sharingReadAll(t, resp); !strings.Contains(body, `"protocolHidden":true`) ||
		!strings.Contains(body, `"uiHidden":false`) {
		t.Fatalf("created projection must carry both dims verbatim: %s", body)
	}

	// 更新:只置 uiHidden(protocolHidden 省略=false)——全量替换下两维
	// 各按各的字段落库,缺席不派生。
	resp = sharingDoMatch(t, srv, http.MethodPut, "/api/v1/sharing/folders/shf-1", sharingTestSession,
		`{"name":"h2","path":"h2","readOnly":true,"uiHidden":true}`, "2")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("update = %d, want 200: %s", resp.StatusCode, sharingReadAll(t, resp))
	}
	if len(surface.updated) != 1 || surface.updated[0].in != (SharingFolderUpdate{
		Name: "h2", Path: "h2", ReadOnly: true,
		ProtocolHidden: false, UIHidden: true}) {
		t.Fatalf("update call = %+v", surface.updated)
	}
	if body := sharingReadAll(t, resp); !strings.Contains(body, `"protocolHidden":false`) ||
		!strings.Contains(body, `"uiHidden":true`) {
		t.Fatalf("updated projection must carry both dims verbatim: %s", body)
	}

	// 列表投影逐字段透传两维(uiHidden 是产品列表过滤的数据源)。
	surface.folders = []SharingFolderView{{
		UID: "shf-h", Name: "hidden", SpaceUID: "spc-1", Path: "h",
		ReadOnly: false, ProtocolHidden: true, UIHidden: true,
		Status: "Active", EntityVersion: 1, CreatedAt: "c", UpdatedAt: "u",
	}}
	resp = sharingDo(t, srv, http.MethodGet, "/api/v1/sharing/folders", sharingTestSession, "")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("list = %d, want 200", resp.StatusCode)
	}
	if body := sharingReadAll(t, resp); !strings.Contains(body, `"protocolHidden":true`) ||
		!strings.Contains(body, `"uiHidden":true`) {
		t.Fatalf("list projection must carry both dims verbatim: %s", body)
	}
}

// TestSharingGrantEndpointsRetired 钉退役(naslo-oivm.4,零迁移零兼容):
// share_folder_grants 行模型的四条端点不再注册——GET/PUT/DELETE 全族 404
// (路由面不存在,不是动词面的拒绝)。数据授权的传输面迁往
// /api/v1/storage/spaces/{uid}/grants(api/storage_grants.go)。
func TestSharingGrantEndpointsRetired(t *testing.T) {
	srv := newSharingServer(t, &sharingStubSurface{})
	for _, tc := range []struct{ method, path string }{
		{http.MethodGet, "/api/v1/sharing/folders/shf-1/grants"},
		{http.MethodPut, "/api/v1/sharing/folders/shf-1/grants/usr-alice"},
		{http.MethodDelete, "/api/v1/sharing/folders/shf-1/grants/usr-alice"},
		{http.MethodGet, "/api/v1/sharing/folders/shf-1/grants/usr-alice/effective"},
	} {
		resp := sharingDo(t, srv, tc.method, tc.path, sharingTestSession, "")
		if resp.StatusCode != http.StatusNotFound {
			t.Fatalf("%s %s = %d, want 404 (the folder grant endpoints are retired)", tc.method, tc.path, resp.StatusCode)
		}
	}
}

// --- binding 启停端点(naslo-lzw;§5.2「绑定启停」的三向钉之 API 腿) -----

// 验收:POST enable/disable 的传输形状——If-Match 必带(428),调用记录
// 逐字到达 surface,成功应答 surface 读回行(200),typed 拒绝逐字透传。
func TestSharingBindingToggleEndpoints(t *testing.T) {
	surface := &sharingStubSurface{toggleView: SharingBindingView{
		UID: "shb-1", FolderUID: "shf-1", Protocol: "SMB", ShareName: "media",
		Status: "Disabled", EntityVersion: 2, CreatedAt: "c", UpdatedAt: "u",
	}}
	srv := newSharingServer(t, surface)

	// 缺 If-Match:428(传输形状缺口,面内拒绝,surface 零调用)。
	resp := sharingDo(t, srv, "POST", "/api/v1/sharing/folders/shf-1/bindings/shb-1/enable", sharingTestSession, "")
	if resp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match status = %d, want 428", resp.StatusCode)
	}
	if len(surface.toggled) != 0 {
		t.Fatalf("surface must not be reached without If-Match: %+v", surface.toggled)
	}
	// 非整数 If-Match:同样 428。
	resp = sharingDoMatch(t, srv, "POST", "/api/v1/sharing/folders/shf-1/bindings/shb-1/enable", sharingTestSession, "", "abc")
	if resp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("non-integer If-Match status = %d, want 428", resp.StatusCode)
	}

	// 成功 disable:调用逐字到达,应答 = surface 读回行。
	resp = sharingDoMatch(t, srv, "POST", "/api/v1/sharing/folders/shf-1/bindings/shb-1/disable", sharingTestSession, "", "2")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("disable status = %d, want 200: %s", resp.StatusCode, sharingReadAll(t, resp))
	}
	if got := surface.toggled[len(surface.toggled)-1]; got != (sharingToggleCall{
		folderUID: "shf-1", bindingUID: "shb-1", enable: false, expected: 2,
	}) {
		t.Fatalf("disable call = %+v", got)
	}
	if body := sharingReadAll(t, resp); !strings.Contains(body, `"status":"Disabled"`) {
		t.Fatalf("disable response must carry the post-toggle read-back row: %s", body)
	}

	// 成功 enable:动词分派正确。
	resp = sharingDoMatch(t, srv, "POST", "/api/v1/sharing/folders/shf-1/bindings/shb-1/enable", sharingTestSession, "", "2")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("enable status = %d, want 200", resp.StatusCode)
	}
	if got := surface.toggled[len(surface.toggled)-1]; !got.enable {
		t.Fatalf("enable call = %+v, want enable=true", got)
	}

	// 未认证:401 先于一切。
	resp = sharingDoMatch(t, srv, "POST", "/api/v1/sharing/folders/shf-1/bindings/shb-1/enable", "", "", "2")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated toggle status = %d, want 401", resp.StatusCode)
	}

	// typed 拒绝逐字透传(域 CAS 冲突 409;装配 Apply 失败同通道)。
	surface.failWith = errs.E(errs.CodeVersionConflict,
		"share binding shb-1 changed under the caller: expected entity_version 2, current 3")
	resp = sharingDoMatch(t, srv, "POST", "/api/v1/sharing/folders/shf-1/bindings/shb-1/enable", sharingTestSession, "", "2")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale toggle status = %d, want 409", resp.StatusCode)
	}
	env := decodeSharingEnvelope(t, resp)
	if env.Error.Code != "RESOURCE_VERSION_CONFLICT" {
		t.Fatalf("error code = %s, want RESOURCE_VERSION_CONFLICT", env.Error.Code)
	}
}

// TestSharingBindingDeleteEndpoint — 删除 binding 的传输形状钉测
// (naslo-allv):If-Match 门(缺席/非整数 428,面零接触)、调用逐字
// (folder/binding/version)、回执投影逐字(drain 三态 + 最后 binding
// 处置)、未认证 401、typed 拒绝逐字透传。
func TestSharingBindingDeleteEndpoint(t *testing.T) {
	surface := &sharingStubSurface{deleteView: SharingBindingDeleteView{
		BindingUID: "shb-1", FolderUID: "shf-1",
		Drain: SharingDrainView{State: "drained", Share: "media-share"},
		LastBindingDisposition: &SharingLastBindingDispositionView{
			Protocol: "SMB", ProviderKind: "smb",
			Instances: []SharingInstanceDispositionItem{{
				InstanceUID: "pin-abc", Provider: "smb", Creation: "NASCreated",
				Disposition: "instance-retained",
			}},
		},
	}}
	srv := newSharingServer(t, surface)

	// 缺 If-Match:428,surface 零调用。
	resp := sharingDo(t, srv, "DELETE", "/api/v1/sharing/folders/shf-1/bindings/shb-1", sharingTestSession, "")
	if resp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("missing If-Match status = %d, want 428", resp.StatusCode)
	}
	if len(surface.deletedBinding) != 0 {
		t.Fatalf("surface must not be reached without If-Match: %+v", surface.deletedBinding)
	}
	// 非整数 If-Match:同样 428。
	resp = sharingDoMatch(t, srv, "DELETE", "/api/v1/sharing/folders/shf-1/bindings/shb-1", sharingTestSession, "", "abc")
	if resp.StatusCode != http.StatusPreconditionRequired {
		t.Fatalf("non-integer If-Match status = %d, want 428", resp.StatusCode)
	}

	// 成功删除:调用逐字,回执携带 drain 与处置。
	resp = sharingDoMatch(t, srv, "DELETE", "/api/v1/sharing/folders/shf-1/bindings/shb-1", sharingTestSession, "", "4")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("delete status = %d, want 200: %s", resp.StatusCode, sharingReadAll(t, resp))
	}
	if got := surface.deletedBinding[len(surface.deletedBinding)-1]; got != (sharingBindingDeleteCall{
		folderUID: "shf-1", bindingUID: "shb-1", expected: 4,
	}) {
		t.Fatalf("delete call = %+v", got)
	}
	body := sharingReadAll(t, resp)
	for _, want := range []string{`"bindingUid":"shb-1"`, `"drain":{"state":"drained","share":"media-share"`,
		`"lastBindingDisposition"`, `"disposition":"instance-retained"`} {
		if !strings.Contains(body, want) {
			t.Fatalf("delete response must carry %s: %s", want, body)
		}
	}

	// 未认证:401 先于一切。
	resp = sharingDoMatch(t, srv, "DELETE", "/api/v1/sharing/folders/shf-1/bindings/shb-1", "", "", "4")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated delete status = %d, want 401", resp.StatusCode)
	}

	// typed 拒绝逐字透传(域 CAS 冲突)。
	surface.failWith = errs.E(errs.CodeVersionConflict,
		"share binding shb-1 changed under the caller: expected entity_version 4, current 5")
	resp = sharingDoMatch(t, srv, "DELETE", "/api/v1/sharing/folders/shf-1/bindings/shb-1", sharingTestSession, "", "4")
	if resp.StatusCode != http.StatusConflict {
		t.Fatalf("stale delete status = %d, want 409", resp.StatusCode)
	}
	env := decodeSharingEnvelope(t, resp)
	if env.Error.Code != "RESOURCE_VERSION_CONFLICT" {
		t.Fatalf("error code = %s, want RESOURCE_VERSION_CONFLICT", env.Error.Code)
	}
}

// TestSharingBindingCreateCarriesNestedExportWarnings 钉 NFS 嵌套导出提示
// 的随行字段(naslo-uwy6;§5.2「嵌套导出须提示权限范围和文件系统边界风
// 险」):父子路径命中时 create 应答携带 typed 提示字段 nestedExportWarnings
// (parentPath/childPath/detail),无关路径为空([]),缝缺席的装配如实
// 省略字段。修前该字段恒缺席(全仓无嵌套导出提示实现)——本测的红即
// 「修前恒空」。
func TestSharingBindingCreateCarriesNestedExportWarnings(t *testing.T) {
	// ① 父子路径命中 → 提示字段非空(成对路径与 detail 原文)。
	surface := &sharingStubSurface{}
	srv := newSharingServerWithNestedHints(t, surface, func(context.Context) ([]SharingNestedExportWarning, error) {
		return []SharingNestedExportWarning{{
			ParentPath: "/data", ChildPath: "/data/media",
			Detail: "export /data is an ancestor of export /data/media: by exports(5) semantics the parent's clients can reach the child directory through the parent path",
		}}, nil
	})
	resp := sharingDo(t, srv, http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings", sharingTestSession,
		`{"protocol":"nfs","shareName":"media-nfs","accessSemantics":"NATIVE"}`)
	if resp.StatusCode != http.StatusCreated {
		t.Fatalf("create binding = %d, want 201: %s", resp.StatusCode, sharingReadAll(t, resp))
	}
	// 局部形状解码(wire 钉死:字段名 nestedExportWarnings,成对路径与
	// detail 原文)。
	var envelope struct {
		NestedExportWarnings []struct {
			ParentPath string `json:"parentPath"`
			ChildPath  string `json:"childPath"`
			Detail     string `json:"detail"`
		} `json:"nestedExportWarnings"`
	}
	if err := json.NewDecoder(resp.Body).Decode(&envelope); err != nil {
		t.Fatal(err)
	}
	if len(envelope.NestedExportWarnings) == 0 {
		t.Fatal("a create whose export set nests /data under /data/media must carry a non-empty nestedExportWarnings field (§5.2: nested exports must prompt for permission scope and filesystem boundary risk)")
	}
	w := envelope.NestedExportWarnings[0]
	if w.ParentPath != "/data" || w.ChildPath != "/data/media" || w.Detail == "" {
		t.Fatalf("nested export warning = %+v, want the parent/child pair with its typed detail", w)
	}

	// ② 无关路径 → 空([] 呈现,不是 null、不是省略)。
	srv2 := newSharingServerWithNestedHints(t, &sharingStubSurface{}, func(context.Context) ([]SharingNestedExportWarning, error) {
		return []SharingNestedExportWarning{}, nil
	})
	resp2 := sharingDo(t, srv2, http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings", sharingTestSession,
		`{"protocol":"nfs","shareName":"media-nfs","accessSemantics":"NATIVE"}`)
	if resp2.StatusCode != http.StatusCreated {
		t.Fatalf("create binding 2 = %d, want 201: %s", resp2.StatusCode, sharingReadAll(t, resp2))
	}
	if body := sharingReadAll(t, resp2); !strings.Contains(body, `"nestedExportWarnings":[]`) {
		t.Fatalf("an unrelated export set must render nestedExportWarnings as [], got: %s", body)
	}

	// ③ 缝缺席(没有 NFS 渲染面的装配)→ 字段如实省略(omitted ≠ 空)。
	srv3 := newSharingServer(t, &sharingStubSurface{})
	resp3 := sharingDo(t, srv3, http.MethodPost, "/api/v1/sharing/folders/shf-1/bindings", sharingTestSession,
		`{"protocol":"nfs","shareName":"media-nfs","accessSemantics":"NATIVE"}`)
	if resp3.StatusCode != http.StatusCreated {
		t.Fatalf("create binding 3 = %d, want 201: %s", resp3.StatusCode, sharingReadAll(t, resp3))
	}
	if body := sharingReadAll(t, resp3); strings.Contains(body, "nestedExportWarnings") {
		t.Fatalf("an assembly without the hint seam must omit the field honestly, got: %s", body)
	}
}
