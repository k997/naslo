package api

// Setup wizard quick-create Storage Space step tests (naslo-d3z.7,
// 02-requirements §20): the optional quick-create step's transport edge —
// a created space is recorded only after the ledger observation (the SAME
// StorageSpaceSurface.GetSpace read face the storage page serves, no new
// query), a skip records SKIPPED and touches no read, an unobserved
// spaceUid is refused verbatim, an unwired Spaces surface answers 501 on
// the observation leg while skip stays available, and completion treats a
// never-answered quick-create step as SKIPPED (§20 可选 — the existing
// all-skip completion contract stays pinned at exactly three defaults).
//
// The composition test drives the d3z.1 create endpoint and the storage
// read face beside the wizard step with ONE session resolver and ONE
// ledger fake: the space the wizard records is the space the storage page
// serves. The four-leg gate lives in the domain executor behind
// POST /api/v1/storage/spaces/create-disk — this file pins the wizard-side
// consequence of a gate refusal (typed verbatim, no space recorded, wizard
// still completable via skip); the gate legs themselves are pinned in
// storage_spaces_test.go and the domain.

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

// fakeSpaceLedger 是 StorageSpaceSurface 替身:一张 uid → 详情的台账,
// GetSpace/ListSpaces 从它读(消费衔接证明用同一张表),ConfirmBaseline
// 不在本面用(签名占位,零效应)。GetCalls 记观察次数(跳过腿钉零读)。
type fakeSpaceLedger struct {
	spaces   map[string]StorageSpaceDetailView
	getCalls int
}

func (f *fakeSpaceLedger) GetSpace(_ context.Context, uid string) (StorageSpaceDetailView, error) {
	f.getCalls++
	if row, ok := f.spaces[uid]; ok {
		return row, nil
	}
	return StorageSpaceDetailView{}, errs.E(errs.CodeNotFound,
		"storage: space not found in the ledger", "spaceUid", uid)
}

func (f *fakeSpaceLedger) ListSpaces(_ context.Context) ([]StorageSpaceView, error) {
	out := make([]StorageSpaceView, 0, len(f.spaces))
	for _, row := range f.spaces {
		out = append(out, row.StorageSpaceView)
	}
	return out, nil
}

func (f *fakeSpaceLedger) ConfirmBaseline(_ context.Context, _ string, _ int64, _ string) error {
	return nil
}

func (f *fakeSpaceLedger) Release(_ context.Context, _ string, _ int64) error {
	return nil
}

func ledgerRow(uid, name string) StorageSpaceDetailView {
	return StorageSpaceDetailView{
		StorageSpaceView: StorageSpaceView{
			UID: uid, Name: name, Management: "MANAGED",
			Availability: "AVAILABLE", EntityVersion: 1,
			CreatedAt: "2026-10-05T00:00:00Z", UpdatedAt: "2026-10-05T00:00:00Z",
		},
	}
}

// newQuickCreateService builds a wizard whose quick-create step observes
// through ledger. The other four steps behave as in setup_test.go's
// newTestService (same token, same fixed clock).
func newQuickCreateService(t *testing.T, ledger *fakeSpaceLedger) *SetupService {
	t.Helper()
	svc, err := NewSetupService(SetupDeps{
		Bootstrap: &fakeIssuer{},
		Sessions:  fakeResolver{valid: sessionTok},
		AdminRole: adminRoleFor("usr-admin-1"),
		Storage:   fakeProber{},
		Spaces:    ledger,
		Dir:       t.TempDir(),
		Now:       func() time.Time { return time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewSetupService: %v", err)
	}
	return svc
}

// quickCreateFixture returns a bootstrapped wizard handler with the given
// ledger wired and its session cookie ready.
func quickCreateFixture(t *testing.T, ledger *fakeSpaceLedger) (http.Handler, []*http.Cookie) {
	t.Helper()
	h := newQuickCreateService(t, ledger).Handler()
	establish(t, h)
	return h, []*http.Cookie{sessionCookie()}
}

// --- 创建成功腿:记录前先观察,记录的是台账事实 ------------------------------

func TestQuickCreateRecordsObservedSpace(t *testing.T) {
	ledger := &fakeSpaceLedger{spaces: map[string]StorageSpaceDetailView{
		"sp-media": ledgerRow("sp-media", "media"),
	}}
	h, cookie := quickCreateFixture(t, ledger)

	rec := do(t, h, http.MethodPost, "/api/v1/setup/storage-space",
		`{"spaceUid":"sp-media"}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var st SetupState
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	// 写后必观察:GetSpace 观察先于记录;台账观察恰好一次。
	if ledger.getCalls != 1 {
		t.Fatalf("GetSpace calls = %d, want 1 (记录前先观察)", ledger.getCalls)
	}
	// 记录的 Name 来自台账行,不是客户端自称(strict decode 根本不收
	// name 字段——伪造入口不存在)。
	want := StorageSpaceStep{Source: StepSourceSet, SpaceUID: "sp-media", Name: "media"}
	if st.StorageSpace != want {
		t.Fatalf("storageSpace = %+v, want %+v", st.StorageSpace, want)
	}
}

// --- 跳过腿:零读、零创建效应,向导照常完成 ----------------------------------

func TestQuickCreateSkipRecordsAndTouchesNothing(t *testing.T) {
	ledger := &fakeSpaceLedger{spaces: map[string]StorageSpaceDetailView{}}
	h, cookie := quickCreateFixture(t, ledger)

	rec := do(t, h, http.MethodPost, "/api/v1/setup/storage-space",
		`{"skip":true}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var st SetupState
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	// 跳过 = 不观察、不创建(本记录面根本没有 create 方法——结构上
	// 无创建效应;台账读次数为零钉死"跳过零读")。
	if ledger.getCalls != 0 {
		t.Fatalf("GetSpace calls = %d, want 0 (跳过不触碰台账)", ledger.getCalls)
	}
	if st.StorageSpace != (StorageSpaceStep{Source: StepSourceSkipped}) {
		t.Fatalf("storageSpace = %+v, want SKIPPED", st.StorageSpace)
	}

	// 跳过后向导照常完成。
	for _, spec := range []struct{ path, body string }{
		{"/api/v1/setup/nas", `{"skip":true}`},
		{"/api/v1/setup/timezone", `{"skip":true}`},
		{"/api/v1/setup/network", `{"skip":true}`},
		{"/api/v1/setup/storage", `{"skip":true}`},
	} {
		if r := do(t, h, http.MethodPost, spec.path, spec.body, cookie); r.Code != http.StatusOK {
			t.Fatalf("%s: %d", spec.path, r.Code)
		}
	}
	rec = do(t, h, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("complete after skip: status = %d, body = %s", rec.Code, rec.Body.String())
	}
}

// --- 未作答的快速创建步骤:完成时按 SKIPPED 记账,不破坏既有契约 -----------

func TestWizardCompletesWithoutQuickCreateStep(t *testing.T) {
	ledger := &fakeSpaceLedger{spaces: map[string]StorageSpaceDetailView{}}
	h, cookie := quickCreateFixture(t, ledger)

	for _, spec := range []struct{ path, body string }{
		{"/api/v1/setup/nas", `{"name":"nas"}`},
		{"/api/v1/setup/timezone", `{"timezone":"UTC"}`},
		{"/api/v1/setup/network", `{"mode":"dhcp"}`},
		{"/api/v1/setup/storage", `{"skip":true}`},
	} {
		if r := do(t, h, http.MethodPost, spec.path, spec.body, cookie); r.Code != http.StatusOK {
			t.Fatalf("%s: %d", spec.path, r.Code)
		}
	}
	rec := do(t, h, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("complete: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var done struct {
		State          SetupState `json:"state"`
		DefaultApplied []string   `json:"defaultApplied"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &done); err != nil {
		t.Fatalf("decode complete: %v", err)
	}
	// §20 可选步骤:未作答 = 未创建(SKIPPED),不进 missing 也不进
	// defaultApplied(本测试四步都是 SET,defaultApplied 本就为空——
	// 钉的是快速创建步骤绝不给它添项;全跳过恰 3 项的契约由
	// setup_test.go 的 TestWizardAllSkipped 保持)。
	if done.State.StorageSpace != (StorageSpaceStep{Source: StepSourceSkipped}) {
		t.Fatalf("storageSpace = %+v, want SKIPPED", done.State.StorageSpace)
	}
	if len(done.DefaultApplied) != 0 {
		t.Fatalf("defaultApplied = %v, want no entry from the quick-create step", done.DefaultApplied)
	}
}

// --- 幽灵空间腿(写后必观察的拒绝腿):观察驳斥记录,typed 逐字透传 --------

func TestQuickCreateGhostSpaceRefused(t *testing.T) {
	ledger := &fakeSpaceLedger{spaces: map[string]StorageSpaceDetailView{}}
	h, cookie := quickCreateFixture(t, ledger)

	rec := do(t, h, http.MethodPost, "/api/v1/setup/storage-space",
		`{"spaceUid":"sp-ghost"}`, cookie)
	if rec.Code != http.StatusNotFound {
		t.Fatalf("status = %d, want 404 (typed NOT_FOUND 逐字透传), body = %s",
			rec.Code, rec.Body.String())
	}
	env := decodeEnvelope(t, rec)
	if env.Code != errs.CodeNotFound {
		t.Fatalf("code = %q, want NOT_FOUND", env.Code)
	}
	// 观察驳斥 = 零记录:步骤保持未作答,向导不被卡死(改跳过仍可走)。
	get := do(t, h, http.MethodGet, "/api/v1/setup", "", cookie)
	var st SetupState
	if err := json.Unmarshal(get.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if st.StorageSpace.Source != "" {
		t.Fatalf("storageSpace = %+v, want unset after refused record", st.StorageSpace)
	}
	if r := do(t, h, http.MethodPost, "/api/v1/setup/storage-space", `{"skip":true}`, cookie); r.Code != http.StatusOK {
		t.Fatalf("skip after refusal: %d", r.Code)
	}
}

// --- 传输纪律:会话门/bootstrap 门/严格解码/405/面缺席诚实 501 --------------

func TestQuickCreateTransportDiscipline(t *testing.T) {
	ledger := &fakeSpaceLedger{spaces: map[string]StorageSpaceDetailView{
		"sp-media": ledgerRow("sp-media", "media"),
	}}
	svc := newQuickCreateService(t, ledger)
	h := svc.Handler()

	// 无会话 401。
	if rec := do(t, h, http.MethodPost, "/api/v1/setup/storage-space",
		`{"spaceUid":"sp-media"}`, nil); rec.Code != http.StatusUnauthorized {
		t.Fatalf("no session: status = %d, want 401", rec.Code)
	}
	// bootstrap 未完成 428(guard 既有语义)。
	if rec := do(t, h, http.MethodPost, "/api/v1/setup/storage-space",
		`{"spaceUid":"sp-media"}`, []*http.Cookie{sessionCookie()}); rec.Code != http.StatusPreconditionRequired {
		t.Fatalf("before bootstrap: status = %d, want 428", rec.Code)
	}
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}

	// 未知字段 422(strict decode)。
	if rec := do(t, h, http.MethodPost, "/api/v1/setup/storage-space",
		`{"spaceUid":"sp-media","name":"forge"}`, cookie); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("unknown field: status = %d, want 422", rec.Code)
	}
	// skip 携带 spaceUid 422(其余步骤同款纪律)。
	if rec := do(t, h, http.MethodPost, "/api/v1/setup/storage-space",
		`{"skip":true,"spaceUid":"sp-media"}`, cookie); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("skip with spaceUid: status = %d, want 422", rec.Code)
	}
	// 空 spaceUid 422。
	if rec := do(t, h, http.MethodPost, "/api/v1/setup/storage-space",
		`{"spaceUid":""}`, cookie); rec.Code != http.StatusUnprocessableEntity {
		t.Fatalf("empty spaceUid: status = %d, want 422", rec.Code)
	}
	// GET 405(方法+路径模式)。
	if rec := do(t, h, http.MethodGet, "/api/v1/setup/storage-space", "", cookie); rec.Code != http.StatusMethodNotAllowed {
		t.Fatalf("GET: status = %d, want 405", rec.Code)
	}
}

func TestQuickCreateUnwiredAnswers501OnObserveLeg(t *testing.T) {
	// Spaces 未装配(nil):观察腿 501 诚实缺席;跳过腿照常(既有
	// storage 步骤的 prober-nil 同款裁决)。
	svc, err := NewSetupService(SetupDeps{
		Bootstrap: &fakeIssuer{},
		Sessions:  fakeResolver{valid: sessionTok},
		AdminRole: adminRoleFor("usr-admin-1"),
		Dir:       t.TempDir(),
		Now:       func() time.Time { return time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC) },
	})
	if err != nil {
		t.Fatalf("NewSetupService: %v", err)
	}
	h := svc.Handler()
	establish(t, h)
	cookie := []*http.Cookie{sessionCookie()}

	if rec := do(t, h, http.MethodPost, "/api/v1/setup/storage-space",
		`{"spaceUid":"sp-x"}`, cookie); rec.Code != http.StatusNotImplemented {
		t.Fatalf("unwired observe leg: status = %d, want 501", rec.Code)
	}
	if rec := do(t, h, http.MethodPost, "/api/v1/setup/storage-space",
		`{"skip":true}`, cookie); rec.Code != http.StatusOK {
		t.Fatalf("unwired skip leg: status = %d, want 200", rec.Code)
	}
}

// --- 消费衔接与闸拒绝的编排证明(既有面组合,不新造查询) ---------------------

// TestQuickCreateCompositionPinsTheConsumptionChain drives, against one
// ledger fake and one session resolver: d3z.1 create → wizard record
// (observes the same row) → storage page read. The space the wizard
// recorded is the space GET /api/v1/storage/spaces serves.
func TestQuickCreateCompositionPinsTheConsumptionChain(t *testing.T) {
	ledger := &fakeSpaceLedger{spaces: map[string]StorageSpaceDetailView{
		// 台账里已有创建链会产出的那行(同一张表的模拟)。
		"sp-media": ledgerRow("sp-media", "media"),
	}}
	sessions := fakeResolver{valid: sessionTok}

	wizard := newQuickCreateService(t, ledger)
	spacesSvc, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface:   &fakeStorageSurface{outcome: StorageSpaceOutcomeView{SpaceUID: "sp-media", Name: "media"}},
		Sessions:  sessions,
		Authorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewStorageSpacesService: %v", err)
	}
	storageSvc, err := NewStorageService(StorageDeps{
		Spaces:    ledger,
		Disks:     nopDiskSurface{},
		Sessions:  sessions,
		Authorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewStorageService: %v", err)
	}

	cookie := []*http.Cookie{sessionCookie()}
	wh := wizard.Handler()
	establish(t, wh)

	// 1) 创建走 d3z.1 端点(四拒腿闸在域执行面背后)。
	create := do(t, spacesSvc.Handler(), http.MethodPost, "/api/v1/storage/spaces/create-disk",
		`{"name":"media","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/disk-1",
		  "mountPoint":"/srv/spaces/media","fsType":"ext4"}`, cookie)
	if create.Code != http.StatusOK {
		t.Fatalf("create-disk: status = %d, body = %s", create.Code, create.Body.String())
	}
	// 2) 向导步骤观察并记录同一行(同一会话;记录面零创建方法)。
	rec := do(t, wh, http.MethodPost, "/api/v1/setup/storage-space",
		`{"spaceUid":"sp-media"}`, cookie)
	if rec.Code != http.StatusOK {
		t.Fatalf("record: status = %d, body = %s", rec.Code, rec.Body.String())
	}
	var st SetupState
	if err := json.Unmarshal(rec.Body.Bytes(), &st); err != nil {
		t.Fatalf("decode state: %v", err)
	}
	if st.StorageSpace != (StorageSpaceStep{Source: StepSourceSet, SpaceUID: "sp-media", Name: "media"}) {
		t.Fatalf("storageSpace = %+v", st.StorageSpace)
	}
	// 3) 存储页用既有读面看到同一空间(消费衔接,不新造查询)。
	list := do(t, storageSvc.Handler(), http.MethodGet, "/api/v1/storage/spaces", "", cookie)
	if list.Code != http.StatusOK {
		t.Fatalf("storage page: status = %d", list.Code)
	}
	if body := list.Body.String(); !strings.Contains(body, `"uid":"sp-media"`) {
		t.Fatalf("storage page does not serve the created space: %s", body)
	}
}

// nopDiskSurface 是 StorageDiskSurface 的空转替身(组合测试只走 spaces 腿)。
type nopDiskSurface struct{}

func (nopDiskSurface) LatestScan(context.Context) (*StorageScanView, []StorageDiskView, error) {
	return nil, nil, nil
}

func (nopDiskSurface) GetDisk(context.Context, string) (StorageDiskView, error) {
	return StorageDiskView{}, errs.E(errs.CodeNotFound, "no disk")
}

// TestGateRefusalLeavesWizardSkippable pins the wizard-side consequence of
// the four-leg gate: the typed refusal flows verbatim from the d3z.1
// endpoint, nothing is recorded, and the wizard still completes with the
// quick-create step SKIPPED (闸拒绝 ≠ 卡死;无空间创建).
func TestGateRefusalLeavesWizardSkippable(t *testing.T) {
	ledger := &fakeSpaceLedger{spaces: map[string]StorageSpaceDetailView{}}
	sessions := fakeResolver{valid: sessionTok}

	wizard := newQuickCreateService(t, ledger)
	spacesSvc, err := NewStorageSpacesService(StorageSpacesDeps{
		Surface: &fakeStorageSurface{
			err: errs.E(errs.CodeObservationStale, "no fresh complete device scan"),
		},
		Sessions:  sessions,
		Authorize: func(SessionPrincipal) error { return nil },
	})
	if err != nil {
		t.Fatalf("NewStorageSpacesService: %v", err)
	}

	cookie := []*http.Cookie{sessionCookie()}
	wh := wizard.Handler()
	establish(t, wh)

	// 闸拒绝:typed 逐字透传(OBSERVATION_STALE)。
	create := do(t, spacesSvc.Handler(), http.MethodPost, "/api/v1/storage/spaces/create-disk",
		`{"name":"media","deviceMajorMinor":"8:16","deviceRef":"/dev/disk/by-id/disk-1",
		  "mountPoint":"/srv/spaces/media","fsType":"ext4"}`, cookie)
	if create.Code != errs.CodeObservationStale.HTTPStatus() {
		t.Fatalf("gate refusal: status = %d, want %d", create.Code, errs.CodeObservationStale.HTTPStatus())
	}
	if env := decodeEnvelope(t, create); env.Code != errs.CodeObservationStale {
		t.Fatalf("gate refusal code = %q, want OBSERVATION_STALE", env.Code)
	}
	// 幽灵记录被观察驳斥(拒绝腿的向导侧影子)。
	if rec := do(t, wh, http.MethodPost, "/api/v1/setup/storage-space",
		`{"spaceUid":"sp-never-created"}`, cookie); rec.Code != http.StatusNotFound {
		t.Fatalf("ghost record: status = %d, want 404", rec.Code)
	}
	// 向导经跳过照常完成,无空间创建。
	for _, spec := range []struct{ path, body string }{
		{"/api/v1/setup/nas", `{"skip":true}`},
		{"/api/v1/setup/timezone", `{"skip":true}`},
		{"/api/v1/setup/network", `{"skip":true}`},
		{"/api/v1/setup/storage", `{"skip":true}`},
		{"/api/v1/setup/storage-space", `{"skip":true}`},
	} {
		if r := do(t, wh, http.MethodPost, spec.path, spec.body, cookie); r.Code != http.StatusOK {
			t.Fatalf("%s: %d", spec.path, r.Code)
		}
	}
	done := do(t, wh, http.MethodPost, "/api/v1/setup/complete", `{}`, cookie)
	if done.Code != http.StatusOK {
		t.Fatalf("complete: status = %d, body = %s", done.Code, done.Body.String())
	}
	var state struct {
		State SetupState `json:"state"`
	}
	if err := json.Unmarshal(done.Body.Bytes(), &state); err != nil {
		t.Fatalf("decode complete: %v", err)
	}
	if state.State.StorageSpace.Source != StepSourceSkipped {
		t.Fatalf("storageSpace = %+v, want SKIPPED", state.State.StorageSpace)
	}
}
