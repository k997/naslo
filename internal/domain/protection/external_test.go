package protection

// external_test.go — 外部备份仓库登记面钉测(naslo-dpt.4):登记门序
// (未接线 typed 禁用/引擎词/形状/去重/验证先行)、密封引用形状(密码只
// 过密封端口一次,登记行/错误/JSON 零出现)、验证刷新、停止管理、只读
// 浏览投影(祖先链树、symlink 不投影但计数、缺席 NOT_FOUND)、恢复出口
// 全链(preview/submit/执行门序/冲突 FAIL only/digest 漂移/NX-0307)与
// 登记≠接管的机制钉(会话端口方法集零变更动词)。
//
// 真二进制竖切在 external_vertical_test.go:同一端口形状,适配真
// restic 0.19.1(临时真仓库,演练后 t.TempDir 清理)。

import (
	"archive/tar"
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"reflect"
	"sort"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

const (
	externalTestLocation  = "/srv/external-repo"
	externalTestPassword  = "naslo-canary-repo-pw"
	externalTestSnapshot  = "00000000000000000000000000000000000000000000000000000000000000aa"
	externalTestSnapshot2 = "00000000000000000000000000000000000000000000000000000000000000bb"
)

// fakeExternalSession 是 ExternalRepoSession 的表驱动替身:验证事实、
// 快照列表、清单读回与提取面全部可脚本化;提取面按清单物化与真实
// restic 相同布局的暂存树(staging + 绝对路径去前导斜杠),异常形态
// (缺席文件/未映射节点/符号链接)单独注入。
type fakeExternalSession struct {
	mu           sync.Mutex
	facts        ExternalRepoFacts
	verifyErr    error
	snapshots    []ExternalSnapshot
	listErr      error
	inventory    map[string][]ExternalNode
	inventoryErr error
	credentials  ExternalRepoCredentials // wrong credentials are refused typed

	extracts    []string // snapshot paths requested through Dump
	extractErr  error
	dumpReadFn  func()          // deterministic park/swap hook before the first stream read
	dropStaged  map[string]bool // rel paths the extraction silently omits
	extraStaged string          // one unmapped staged node (engine wrote off-inventory)
	linkStaged  string          // rel path staged as a symlink (NAMES_CONTENTS_ONLY 钉)

	invCalls    int           // Inventory call counter (deterministic park point)
	invParkAt   int           // 0 = disabled; park the invCalls-th Inventory call
	invParkChan chan struct{} // armed by armInventoryAt; closed to release
	invEntered  chan struct{} // armed by armInventoryAt; closed on park arrival
}

func (s *fakeExternalSession) Verify(_ context.Context) (ExternalRepoFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.verifyErr != nil {
		return ExternalRepoFacts{}, s.verifyErr
	}
	return s.facts, nil
}

func (s *fakeExternalSession) ListSnapshots(_ context.Context) ([]ExternalSnapshot, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.listErr != nil {
		return nil, s.listErr
	}
	return append([]ExternalSnapshot(nil), s.snapshots...), nil
}

func (s *fakeExternalSession) Inventory(ctx context.Context, snapshotID string) ([]ExternalNode, error) {
	s.mu.Lock()
	s.invCalls++
	park := s.invParkAt > 0 && s.invCalls == s.invParkAt
	ch := s.invParkChan
	entered := s.invEntered
	s.mu.Unlock()
	if park && ch != nil {
		// 确定性漂移注入点: the Nth read-back (counted across preview/
		// submit/execution) announces its arrival (Entered), then parks
		// until released — and reads the inventory only AFTER the release,
		// so an injection ordered between Entered and Release is observed
		// by exactly this read-back regardless of goroutine scheduling
		// (NX-0307: the admission read-back proves nothing about THIS one).
		if entered != nil {
			close(entered)
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return nil, ctx.Err()
		}
	}
	s.mu.Lock()
	err := s.inventoryErr
	nodes, ok := s.inventory[snapshotID]
	s.mu.Unlock()
	if err != nil {
		return nil, err
	}
	if !ok {
		return nil, errs.E(errs.CodeNotFound, "fake: snapshot absent from the repository", "id", snapshotID)
	}
	return append([]ExternalNode(nil), nodes...), nil
}

// inventoryPark bundles the two handles of an armed park: Entered closes
// when the parked call arrives at the park point (before it reads the
// inventory — an injection after this signal is inside that read-back's
// window), Release unfreezes it.
type inventoryPark struct {
	Entered chan struct{}
	Release chan struct{}
}

// armInventoryAt parks the n-th Inventory call (1-based across the whole
// session) until inventoryPark.Release. preview=1, submit-admission=2,
// execution=3 — arming at 3 freezes the execution read-back.
func (s *fakeExternalSession) armInventoryAt(n int) inventoryPark {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.invParkAt = n
	s.invParkChan = make(chan struct{})
	s.invEntered = make(chan struct{})
	return inventoryPark{Entered: s.invEntered, Release: s.invParkChan}
}

func releaseInventory(ch chan struct{}) { close(ch) }

// materializeLocked writes the staged shape of one inventory node — the
// same layout the real engine produces (restic 0.19.1 restores the full
// absolute path, leading slash trimmed, under the target; pinned by the
// vertical).
func (s *fakeExternalSession) materializeLocked(staging string, nodes []ExternalNode) error {
	for _, n := range nodes {
		rel := strings.TrimPrefix(n.Path, "/")
		p := filepath.Join(staging, filepath.FromSlash(rel))
		switch n.Type {
		case "dir":
			if err := os.MkdirAll(p, 0o755); err != nil {
				return err
			}
		case "file":
			if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
				return err
			}
			if err := os.WriteFile(p, []byte(strings.Repeat("x", int(n.Size))), 0o600); err != nil {
				return err
			}
		}
	}
	return nil
}

func (s *fakeExternalSession) Dump(_ context.Context, snapshotID, name string) (DumpStream, error) {
	s.mu.Lock()
	nodes := s.inventory[snapshotID]
	err := s.extractErr
	drop := s.dropStaged
	extra := s.extraStaged
	link := s.linkStaged
	readFn := s.dumpReadFn
	s.extracts = append(s.extracts, name)
	s.mu.Unlock()
	var archive bytes.Buffer
	w := tar.NewWriter(&archive)
	for rel := range drop {
		for i := 0; i < len(nodes); i++ {
			if strings.TrimPrefix(nodes[i].Path, "/") == rel {
				nodes = append(nodes[:i], nodes[i+1:]...)
				break
			}
		}
	}
	if extra != "" {
		nodes = append(nodes, ExternalNode{Path: "/" + extra, Type: "file", Size: int64(len("off-inventory"))})
	}
	if link != "" {
		nodes = append(nodes, ExternalNode{Path: "/" + link, Type: "symlink", Size: 0})
	}
	sort.Slice(nodes, func(i, j int) bool { return nodes[i].Path < nodes[j].Path })
	for _, n := range nodes {
		name := strings.TrimPrefix(n.Path, "/")
		mode := int64(0o600)
		if n.Mode != nil {
			mode = int64(*n.Mode)
		}
		h := &tar.Header{Name: name, Mode: mode, Format: tar.FormatUSTAR, ModTime: time.Unix(0, 0)}
		switch n.Type {
		case "dir":
			h.Name += "/"
			h.Typeflag = tar.TypeDir
		case "file":
			h.Typeflag = tar.TypeReg
			h.Size = n.Size
		case "symlink":
			h.Typeflag = tar.TypeSymlink
			h.Linkname = "../elsewhere"
		default:
			continue
		}
		if err := w.WriteHeader(h); err != nil {
			return nil, err
		}
		if n.Type == "file" {
			if _, err := w.Write([]byte(strings.Repeat("x", int(n.Size)))); err != nil {
				return nil, err
			}
		}
	}
	if err := w.Close(); err != nil {
		return nil, err
	}
	return &externalFakeDumpStream{Reader: bytes.NewReader(archive.Bytes()), waitErr: err, onRead: readFn}, nil
}

type externalFakeDumpStream struct {
	*bytes.Reader
	waitErr error
	onRead  func()
	read    bool
}

func (s *externalFakeDumpStream) Read(p []byte) (int, error) {
	if !s.read {
		s.read = true
		if s.onRead != nil {
			s.onRead()
		}
	}
	return s.Reader.Read(p)
}
func (s *externalFakeDumpStream) Close() error { return nil }
func (s *externalFakeDumpStream) Wait() error  { return s.waitErr }

// extractCalls snapshots the staging dirs the session extracted into.
func (s *fakeExternalSession) extractCalls() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.extracts...)
}

// fakeExternalEngine 是 ExternalRepoEngine 的替身:按 location 持会话,
// 开会话即校验口令(错误口令 typed DEPENDENCY_BLOCKED,模仿 restic 错
// 钥打不开仓库);记录开会话次数与位置——绝不记录口令。
type fakeExternalEngine struct {
	mu       sync.Mutex
	opens    int
	opensBy  map[string]int
	openErr  error
	sessions map[string]*fakeExternalSession
}

func newFakeExternalEngine() *fakeExternalEngine {
	return &fakeExternalEngine{opensBy: map[string]int{}, sessions: map[string]*fakeExternalSession{}}
}

func (e *fakeExternalEngine) OpenExternalSession(_ context.Context, location string, credentials ExternalRepoCredentials) (ExternalRepoSession, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	e.opens++
	e.opensBy[location]++
	if e.openErr != nil {
		return nil, e.openErr
	}
	s, ok := e.sessions[location]
	if !ok {
		return nil, errs.E(errs.CodeDependencyBlocked, "fake: no repository at this location", "location", location)
	}
	if s.credentials != credentials {
		return nil, errs.E(errs.CodeDependencyBlocked, "fake: the repository refuses these credentials", "location", location)
	}
	return s, nil
}

func (e *fakeExternalEngine) openCount() int {
	e.mu.Lock()
	defer e.mu.Unlock()
	return e.opens
}

// fakeExternalSecrets 是 SecretSealer 的替身:记录密封调用(用途 + 明文
// 逐字节 + 铸出的 ref),开放按 ref 读回。密封失败/开放失败可脚本化。
type fakeExternalSecrets struct {
	mu      sync.Mutex
	seq     int
	sealed  []sealedExternalSecret
	byRef   map[string][]byte
	sealErr error
	openErr error
}

type sealedExternalSecret struct {
	Ref       string
	Purpose   string
	Plaintext []byte
}

func newFakeExternalSecrets() *fakeExternalSecrets {
	return &fakeExternalSecrets{byRef: map[string][]byte{}}
}

func (s *fakeExternalSecrets) Seal(_ context.Context, purpose string, plaintext []byte) (string, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.sealErr != nil {
		return "", s.sealErr
	}
	s.seq++
	ref := fmt.Sprintf("sec-external-%03d", s.seq)
	s.sealed = append(s.sealed, sealedExternalSecret{Ref: ref, Purpose: purpose, Plaintext: append([]byte(nil), plaintext...)})
	s.byRef[ref] = append([]byte(nil), plaintext...)
	return ref, nil
}

func (s *fakeExternalSecrets) Open(_ context.Context, ref, _ string) ([]byte, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.openErr != nil {
		return nil, s.openErr
	}
	pt, ok := s.byRef[ref]
	if !ok {
		return nil, errs.E(errs.CodeNotFound, "fake: no sealed secret under this ref", "ref", ref)
	}
	return append([]byte(nil), pt...), nil
}

func (s *fakeExternalSecrets) sealCalls() []sealedExternalSecret {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]sealedExternalSecret(nil), s.sealed...)
}

// externalFixture 是外部登记面的域级基座:控制库克隆 + 真 runner +
// 备份域假引擎(NewService 必需)+ 外部端口替身。wired=false 构造
// 「未接线」装配(全员 typed 禁用态的输入)。
type externalFixture struct {
	t       *testing.T
	db      *sqlite.DB
	runner  *operation.Runner
	backup  *fakeEngine
	ext     *fakeExternalEngine
	secrets *fakeExternalSecrets
	store   *MemoryExternalRepoStore
	svc     *Service
	rootDir string
	cancel  context.CancelFunc
}

func newExternalFixture(t *testing.T) *externalFixture {
	t.Helper()
	f := &externalFixture{
		t:       t,
		db:      testutil.OpenControlClone(t),
		backup:  newFakeEngine(),
		ext:     newFakeExternalEngine(),
		secrets: newFakeExternalSecrets(),
		store:   NewMemoryExternalRepoStore(),
		rootDir: t.TempDir(),
	}
	svc, err := NewService(f.db, f.backup, Config{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	f.svc = svc
	if err := svc.EnableRestoreRoots(fakeRestoreRoots{fixtureRootID: f.rootDir}); err != nil {
		t.Fatalf("EnableRestoreRoots: %v", err)
	}
	f.wire()
	f.registerAndStart()
	t.Cleanup(func() {
		f.runner.Stop(context.Background())
		f.cancel()
		f.db.Close()
	})
	return f
}

func (f *externalFixture) target(rel string) RestorePlacement {
	return RestorePlacement{
		RootID: fixtureRootID,
		Rel:    rel,
		Abs:    filepath.Join(f.rootDir, filepath.FromSlash(rel)),
	}
}

func (f *externalFixture) wire() {
	f.t.Helper()
	if err := f.svc.EnableExternalRepos(f.ext, f.secrets, f.store); err != nil {
		f.t.Fatalf("EnableExternalRepos: %v", err)
	}
}

func (f *externalFixture) registerAndStart() {
	f.t.Helper()
	f.runner = operation.NewRunner(f.db, nil)
	if err := f.svc.RegisterKinds(f.runner); err != nil {
		f.t.Fatalf("RegisterKinds: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	f.cancel = cancel
	if err := f.runner.Start(ctx); err != nil {
		cancel()
		f.t.Fatalf("runner.Start: %v", err)
	}
}

// newUnwiredFixture constructs the assembly with NO external wiring (the
// honest-disabled posture's input).
func newUnwiredFixture(t *testing.T) *externalFixture {
	t.Helper()
	f := &externalFixture{
		t:       t,
		db:      testutil.OpenControlClone(t),
		backup:  newFakeEngine(),
		ext:     newFakeExternalEngine(),
		secrets: newFakeExternalSecrets(),
		store:   NewMemoryExternalRepoStore(),
	}
	svc, err := NewService(f.db, f.backup, Config{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	f.svc = svc
	f.registerAndStart()
	t.Cleanup(func() {
		f.runner.Stop(context.Background())
		f.cancel()
		f.db.Close()
	})
	return f
}

// seedSession places a scripted session behind a location (password bound
// at open) and returns it for further scripting. The session carries a
// default verification read-back (a repository that verifies must HAVE an
// identity — 无身份的验证读回不是验证); tests overwrite it explicitly.
func (f *externalFixture) seedSession(location, password string) *fakeExternalSession {
	return f.seedSessionWithCredentials(location, ExternalRepoCredentials{Password: password})
}

func (f *externalFixture) seedSessionWithCredentials(location string, credentials ExternalRepoCredentials) *fakeExternalSession {
	f.t.Helper()
	s := &fakeExternalSession{
		credentials: credentials,
		inventory:   map[string][]ExternalNode{},
		facts: ExternalRepoFacts{
			RepoID:        "1100aa11bb22cc33dd44ee55ff6600112233445566778899aabbccddeeff0011",
			FormatVersion: 2,
			EngineSeries:  "0.19",
			EngineVersion: "0.19.1",
			SnapshotCount: 1,
		},
	}
	f.ext.mu.Lock()
	f.ext.sessions[location] = s
	f.ext.mu.Unlock()
	return s
}

// registerOK registers the fixture's default repository and returns the
// entry (the happy-path precondition of most legs). A session scripted by
// the caller is reused, never re-seeded.
func (f *externalFixture) registerOK() ExternalRepoEntry {
	f.t.Helper()
	f.ext.mu.Lock()
	_, present := f.ext.sessions[externalTestLocation]
	f.ext.mu.Unlock()
	if !present {
		f.seedSession(externalTestLocation, externalTestPassword)
	}
	entry, err := f.svc.RegisterExternalRepo(f.t.Context(), ExternalEngineRestic, externalTestLocation, externalTestPassword)
	if err != nil {
		f.t.Fatalf("RegisterExternalRepo: %v", err)
	}
	return entry
}

// externalInventory is the browse fixture: an absolute ancestor chain
// (pinned against real restic 0.19.1 ls), files, and one symlink the
// browse face must count but never project.
func externalInventory() []ExternalNode {
	return []ExternalNode{
		{Path: "/srv", Type: "dir", Size: 0},
		{Path: "/srv/data", Type: "dir", Size: 0},
		{Path: "/srv/data/a.txt", Type: "file", Size: 3},
		{Path: "/srv/data/sub", Type: "dir", Size: 0},
		{Path: "/srv/data/sub/b.txt", Type: "file", Size: 5},
		{Path: "/srv/data/link", Type: "symlink", Size: 7},
	}
}

// restoreInventory is the restore fixture: file/dir nodes only (the
// NAMES_CONTENTS_ONLY whitelist), forest-shaped under two roots.
func restoreInventory() []ExternalNode {
	return []ExternalNode{
		{Path: "/srv", Type: "dir", Size: 0, Mode: externalModePtr(0o750)},
		{Path: "/srv/data", Type: "dir", Size: 0, Mode: externalModePtr(0o751)},
		{Path: "/srv/data/a.txt", Type: "file", Size: 3, Mode: externalModePtr(0o640)},
		{Path: "/srv/data/sub", Type: "dir", Size: 0, Mode: externalModePtr(0o700)},
		{Path: "/srv/data/sub/b.txt", Type: "file", Size: 5, Mode: externalModePtr(0o751)},
		{Path: "/home", Type: "dir", Size: 0, Mode: externalModePtr(0o755)},
		{Path: "/home/me", Type: "dir", Size: 0, Mode: externalModePtr(0o700)},
		{Path: "/home/me/c.txt", Type: "file", Size: 2, Mode: externalModePtr(0o600)},
	}
}

func externalModePtr(mode uint32) *uint32 { return &mode }

func TestExternalRestoreCoverageRequiresAndSanitizesAnchoredModes(t *testing.T) {
	mode := uint32(0o4751)
	coverage, err := projectExternalCoverage([]ExternalNode{{
		Path: "/file", Type: "file", Size: 1, Mode: &mode,
	}})
	if err != nil {
		t.Fatalf("project coverage: %v", err)
	}
	if len(coverage) != 1 || coverage[0].Mode == nil || *coverage[0].Mode != 0o751 {
		t.Fatalf("coverage mode = %+v, want ordinary rwx 0751", coverage)
	}
	if _, err := projectExternalCoverage([]ExternalNode{{Path: "/file", Type: "file", Size: 1}}); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("missing mode error = %v, want DEPENDENCY_BLOCKED", err)
	}
}

func requireExternalCode(t *testing.T, err error, code errs.Code, reason string) {
	t.Helper()
	if err == nil {
		t.Fatalf("want typed %s, got nil error", code)
	}
	if !errs.Is(err, code) {
		t.Fatalf("want typed %s, got %v", code, err)
	}
	if reason == "" {
		return
	}
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != reason {
		t.Fatalf("reason = %v, want %s", e.Details["reason"], reason)
	}
}

// --- 登记门序 -------------------------------------------------------------

func TestExternalRegisterUnwiredIsTypedDisabled(t *testing.T) {
	f := newUnwiredFixture(t)
	_, err := f.svc.RegisterExternalRepo(t.Context(), ExternalEngineRestic, externalTestLocation, externalTestPassword)
	requireExternalCode(t, err, CodeExternalUnsupported, ReasonExternalNoEngine)
	if f.ext.openCount() != 0 {
		t.Fatalf("unwired register opened %d sessions", f.ext.openCount())
	}
	if rows, _ := f.store.List(t.Context()); len(rows) != 0 {
		t.Fatalf("unwired register stored %d rows", len(rows))
	}
	if calls := f.secrets.sealCalls(); len(calls) != 0 {
		t.Fatalf("unwired register sealed %d secrets", len(calls))
	}
}

func TestExternalRegisterEngineWordGate(t *testing.T) {
	f := newExternalFixture(t)
	for _, word := range []string{"borg", "rsync", "", "restic ", "RESTIC"} {
		_, err := f.svc.RegisterExternalRepo(t.Context(), word, externalTestLocation, externalTestPassword)
		requireExternalCode(t, err, CodeExternalUnsupported, ReasonExternalEngineWordUnsupported)
	}
	if f.ext.openCount() != 0 {
		t.Fatalf("unknown engine words opened %d sessions", f.ext.openCount())
	}
}

func TestExternalRegisterShapeGatesBeforeAnyEffect(t *testing.T) {
	f := newExternalFixture(t)
	f.seedSession(externalTestLocation, externalTestPassword)
	cases := []struct {
		name     string
		engine   string
		location string
		password string
	}{
		{"relative location", ExternalEngineRestic, "srv/repo", externalTestPassword},
		{"flag-shaped location", ExternalEngineRestic, "-repo", externalTestPassword},
		{"empty location", ExternalEngineRestic, "", externalTestPassword},
		{"NUL in location", ExternalEngineRestic, "/srv/repo\x00", externalTestPassword},
		{"sftp and local both legal", ExternalEngineRestic, "sftp:user@host:/srv/repo", externalTestPassword},
		{"empty password", ExternalEngineRestic, externalTestLocation, ""},
		{"newline in password", ExternalEngineRestic, externalTestLocation, "pw\nx"},
		{"NUL in password", ExternalEngineRestic, externalTestLocation, "pw\x00"},
	}
	for _, tc := range cases {
		_, err := f.svc.RegisterExternalRepo(t.Context(), tc.engine, tc.location, tc.password)
		if tc.location == "sftp:user@host:/srv/repo" {
			// The legal sftp shape passes the grammar gate and goes through
			// the whole flow; the fixture has no session there, so the typed
			// answer is the dependency refusal — NOT a schema refusal.
			if !errs.Is(err, errs.CodeDependencyBlocked) {
				t.Fatalf("%s: legal shape must reach the engine open, got %v", tc.name, err)
			}
			continue
		}
		if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: want SCHEMA_INVALID, got %v", tc.name, err)
		}
	}
	// The legal sftp shape went through the whole flow (session open → the
	// fixture has no session there → typed dependency refusal), but NOTHING
	// was sealed or stored by any case.
	if calls := f.secrets.sealCalls(); len(calls) != 0 {
		t.Fatalf("shape-gated registers sealed %d secrets", len(calls))
	}
	if rows, _ := f.store.List(t.Context()); len(rows) != 0 {
		t.Fatalf("shape-gated registers stored %d rows", len(rows))
	}
}

func TestExternalRegisterS3CredentialsRequiredBeforeAnyEffect(t *testing.T) {
	f := newExternalFixture(t)
	location := "s3:http://minio.example:9000/naslo-test-bucket/prefix"
	_, err := f.svc.RegisterExternalRepoWithCredentials(t.Context(), ExternalEngineRestic, location,
		ExternalRepoCredentials{Password: externalTestPassword})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("S3 register without object credentials: want SCHEMA_INVALID, got %v", err)
	}
	if got := f.ext.openCount(); got != 0 {
		t.Fatalf("missing S3 credentials opened %d sessions, want zero", got)
	}
	if got := len(f.secrets.sealCalls()); got != 0 {
		t.Fatalf("missing S3 credentials sealed %d secrets, want zero", got)
	}
	if rows, _ := f.store.List(t.Context()); len(rows) != 0 {
		t.Fatalf("missing S3 credentials stored %d rows, want zero", len(rows))
	}
}

func TestExternalRegisterS3CredentialsAreSealedAndReopened(t *testing.T) {
	f := newExternalFixture(t)
	location := "s3:http://minio.example:9000/naslo-test-bucket/prefix"
	credentials := ExternalRepoCredentials{
		Password:      "naslo-s3-repo-password-canary",
		S3AccessKeyID: "naslo-s3-access-canary",
		S3SecretKey:   "naslo-s3-secret-canary",
	}
	f.seedSessionWithCredentials(location, credentials)
	entry, err := f.svc.RegisterExternalRepoWithCredentials(t.Context(), ExternalEngineRestic, location, credentials)
	if err != nil {
		t.Fatalf("RegisterExternalRepoWithCredentials: %v", err)
	}
	entryJSON, _ := json.Marshal(entry)
	rows, _ := f.store.List(t.Context())
	rowsJSON, _ := json.Marshal(rows)
	for label, value := range map[string]string{
		"password": credentials.Password, "S3 access key": credentials.S3AccessKeyID, "S3 secret key": credentials.S3SecretKey,
	} {
		if strings.Contains(string(entryJSON), value) || strings.Contains(string(rowsJSON), value) {
			t.Fatalf("registry projection leaks %s", label)
		}
	}
	sealed := f.secrets.sealCalls()
	if len(sealed) != 1 || !strings.HasPrefix(string(sealed[0].Plaintext), externalCredentialEnvelopePrefix) {
		t.Fatalf("registration did not seal one credential envelope")
	}
	opened, err := unsealExternalCredentials(location, sealed[0].Plaintext)
	if err != nil || opened != credentials {
		t.Fatalf("sealed S3 credential envelope did not round-trip")
	}
	if _, err := f.svc.VerifyExternalRepo(t.Context(), entry.UID); err != nil {
		t.Fatalf("re-open sealed S3 credentials for verification: %v", err)
	}
}

func TestExternalRegisterVerifyFailureRefusesRegistration(t *testing.T) {
	f := newExternalFixture(t)

	// Open refusal (location holds no repository).
	_, err := f.svc.RegisterExternalRepo(t.Context(), ExternalEngineRestic, "/srv/absent", externalTestPassword)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("open failure: want DEPENDENCY_BLOCKED, got %v", err)
	}
	// Wrong password refusal.
	f.seedSession(externalTestLocation, externalTestPassword)
	_, err = f.svc.RegisterExternalRepo(t.Context(), ExternalEngineRestic, externalTestLocation, "wrong-pw")
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("wrong password: want DEPENDENCY_BLOCKED, got %v", err)
	}
	// Verify refusal (the repository opens but the read-back fails).
	s := f.ext.sessions[externalTestLocation]
	s.mu.Lock()
	s.verifyErr = errs.E(errs.CodeDependencyBlocked, "fake: snapshots read-back failed")
	s.mu.Unlock()
	_, err = f.svc.RegisterExternalRepo(t.Context(), ExternalEngineRestic, externalTestLocation, externalTestPassword)
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("verify failure: want DEPENDENCY_BLOCKED, got %v", err)
	}

	// 只登记可理解并可用部分: every refused leg left zero rows and zero seals.
	if rows, _ := f.store.List(t.Context()); len(rows) != 0 {
		t.Fatalf("refused registrations stored %d rows", len(rows))
	}
	if calls := f.secrets.sealCalls(); len(calls) != 0 {
		t.Fatalf("refused registrations sealed %d secrets", len(calls))
	}
}

func TestExternalRegisterHappyPathAndDedup(t *testing.T) {
	f := newExternalFixture(t)
	s := f.seedSession(externalTestLocation, externalTestPassword)
	s.mu.Lock()
	s.facts = ExternalRepoFacts{
		RepoID:        "aa11bb22cc33dd44ee55ff6600112233445566778899aabbccddeeff00112233",
		FormatVersion: 2,
		EngineSeries:  "0.19",
		EngineVersion: "0.19.1",
		SnapshotCount: 3,
	}
	s.mu.Unlock()

	before := time.Now()
	entry, err := f.svc.RegisterExternalRepo(t.Context(), ExternalEngineRestic, externalTestLocation, externalTestPassword)
	if err != nil {
		t.Fatalf("RegisterExternalRepo: %v", err)
	}
	if !strings.HasPrefix(entry.UID, "xrp-") || len(entry.UID) != 26 {
		t.Fatalf("entry uid = %q, want xrp- prefixed 26 chars", entry.UID)
	}
	if entry.Engine != ExternalEngineRestic || entry.Location != externalTestLocation {
		t.Fatalf("entry identity wrong: %+v", entry)
	}
	if entry.Observed.SnapshotCount != 3 || entry.Observed.EngineSeries != "0.19" || entry.Observed.FormatVersion != 2 {
		t.Fatalf("observed facts not carried verbatim: %+v", entry.Observed)
	}
	if entry.Observed.RepoID != "aa11bb22cc33dd44ee55ff6600112233445566778899aabbccddeeff00112233" {
		t.Fatalf("repo id not carried verbatim: %q", entry.Observed.RepoID)
	}
	if entry.RegisteredAt.Before(before) {
		t.Fatalf("registeredAt %v predates the call", entry.RegisteredAt)
	}
	if entry.LastVerifiedAt.IsZero() {
		t.Fatalf("registration IS a verification; lastVerifiedAt must be set")
	}

	// 密封引用形状: exactly one seal, exact purpose, exact plaintext, and
	// the entry carries the MINTED ref (never the material).
	calls := f.secrets.sealCalls()
	if len(calls) != 1 {
		t.Fatalf("seal calls = %d, want 1", len(calls))
	}
	if calls[0].Purpose != ExternalSecretPurpose {
		t.Fatalf("seal purpose = %q, want %q", calls[0].Purpose, ExternalSecretPurpose)
	}
	if string(calls[0].Plaintext) != externalTestPassword {
		t.Fatalf("seal plaintext mismatch")
	}
	if entry.SecretRef != calls[0].Ref {
		t.Fatalf("entry secretRef = %q, want the minted %q", entry.SecretRef, calls[0].Ref)
	}

	// 写后必观察: the store's read-back equals the returned entry.
	stored, err := f.store.Get(t.Context(), entry.UID)
	if err != nil {
		t.Fatalf("store.Get after register: %v", err)
	}
	if stored != entry {
		t.Fatalf("store read-back %+v != returned %+v", stored, entry)
	}

	// 去重: same (engine, location) refuses; another location registers.
	_, err = f.svc.RegisterExternalRepo(t.Context(), ExternalEngineRestic, externalTestLocation, externalTestPassword)
	if !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate register: want ALREADY_EXISTS, got %v", err)
	}
	f.seedSession("/srv/other-repo", externalTestPassword)
	if _, err := f.svc.RegisterExternalRepo(t.Context(), ExternalEngineRestic, "/srv/other-repo", externalTestPassword); err != nil {
		t.Fatalf("second location register: %v", err)
	}
	rows, err := f.store.List(t.Context())
	if err != nil || len(rows) != 2 {
		t.Fatalf("store.List = %d rows (err %v), want 2", len(rows), err)
	}
}

func TestExternalRegisterCredentialHygiene(t *testing.T) {
	f := newExternalFixture(t)
	entry := f.registerOK()

	// The registration face NEVER carries the material: entry JSON, the
	// whole store projection, and every typed error surface are canary-free.
	canary := externalTestPassword
	b, _ := json.Marshal(entry)
	if strings.Contains(string(b), canary) {
		t.Fatalf("entry JSON leaks the password: %s", b)
	}
	rows, _ := f.store.List(t.Context())
	rb, _ := json.Marshal(rows)
	if strings.Contains(string(rb), canary) {
		t.Fatalf("store projection leaks the password: %s", rb)
	}
	// A failed register (duplicate) surfaces a typed error without the
	// material — and the refusal text never embeds it.
	_, err := f.svc.RegisterExternalRepo(t.Context(), ExternalEngineRestic, externalTestLocation, canary)
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("duplicate register: want typed error, got %v", err)
	}
	if strings.Contains(e.Message, canary) {
		t.Fatalf("typed error leaks the password: %s", e.Message)
	}
	// The secret crossed the sealer EXACTLY once (registration time).
	if calls := f.secrets.sealCalls(); len(calls) != 1 {
		t.Fatalf("seal calls = %d, want 1 (browse/verify/restore must OPEN, never re-seal)", len(calls))
	}
}

func TestExternalVerifyRefresh(t *testing.T) {
	f := newExternalFixture(t)
	entry := f.registerOK()
	s := f.ext.sessions[externalTestLocation]

	s.mu.Lock()
	s.facts.SnapshotCount = 7
	s.mu.Unlock()

	refreshed, err := f.svc.VerifyExternalRepo(t.Context(), entry.UID)
	if err != nil {
		t.Fatalf("VerifyExternalRepo: %v", err)
	}
	if refreshed.Observed.SnapshotCount != 7 {
		t.Fatalf("refreshed count = %d, want 7 (写后必观察: 刷新必须读回新事实)", refreshed.Observed.SnapshotCount)
	}
	if refreshed.LastVerifiedAt.Before(entry.LastVerifiedAt) {
		t.Fatalf("lastVerifiedAt went backwards: %v < %v", refreshed.LastVerifiedAt, entry.LastVerifiedAt)
	}
	stored, err := f.store.Get(t.Context(), entry.UID)
	if err != nil || stored.Observed.SnapshotCount != 7 {
		t.Fatalf("store did not carry the refreshed observation: %+v (err %v)", stored, err)
	}

	if _, err := f.svc.VerifyExternalRepo(t.Context(), "xrp-AAAAAAAAAAAAAAAAAAAAA"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown uid verify: want NOT_FOUND, got %v", err)
	}
}

func TestExternalDeleteStopsManagingOnly(t *testing.T) {
	f := newExternalFixture(t)
	entry := f.registerOK()

	if err := f.svc.DeleteExternalRepo(t.Context(), entry.UID); err != nil {
		t.Fatalf("DeleteExternalRepo: %v", err)
	}
	if _, err := f.svc.GetExternalRepo(t.Context(), entry.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("get after delete: want NOT_FOUND, got %v", err)
	}
	if err := f.svc.DeleteExternalRepo(t.Context(), entry.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("double delete: want NOT_FOUND, got %v", err)
	}
	// 删除资源 ≠ 删除数据: the EXTERNAL repository is never touched — the
	// session still opens and lists (the user's repo survives 停止管理).
	if _, err := f.ext.sessions[externalTestLocation].ListSnapshots(t.Context()); err != nil {
		t.Fatalf("external repo must be untouched by unregistration: %v", err)
	}
}

func TestExternalUnwiredReadFacesTyped(t *testing.T) {
	f := newUnwiredFixture(t)
	if _, err := f.svc.ListExternalRepos(t.Context()); !errs.Is(err, CodeExternalUnsupported) {
		t.Fatalf("list unwired: %v", err)
	}
	if _, err := f.svc.GetExternalRepo(t.Context(), "xrp-AAAAAAAAAAAAAAAAAAAAA"); !errs.Is(err, CodeExternalUnsupported) {
		t.Fatalf("get unwired: %v", err)
	}
	if _, err := f.svc.ListExternalSnapshots(t.Context(), "xrp-AAAAAAAAAAAAAAAAAAAAA"); !errs.Is(err, CodeExternalUnsupported) {
		t.Fatalf("snapshots unwired: %v", err)
	}
	if _, _, err := f.svc.ReadExternalEntries(t.Context(), "xrp-AAAAAAAAAAAAAAAAAAAAA", externalTestSnapshot, ""); !errs.Is(err, CodeExternalUnsupported) {
		t.Fatalf("entries unwired: %v", err)
	}
}

// --- 只读浏览面 -----------------------------------------------------------

func TestExternalBrowseProjection(t *testing.T) {
	f := newExternalFixture(t)
	s := f.seedSession(externalTestLocation, externalTestPassword)
	s.mu.Lock()
	s.snapshots = []ExternalSnapshot{
		{ID: externalTestSnapshot, ShortID: externalTestSnapshot[:8], Time: "2026-10-06T00:00:00Z", Paths: []string{"/srv/data"}, Tags: []string{"user:tag"}, Hostname: "old-host", Username: "user"},
	}
	s.inventory[externalTestSnapshot] = externalInventory()
	s.mu.Unlock()
	entry := f.registerOK()

	snaps, err := f.svc.ListExternalSnapshots(t.Context(), entry.UID)
	if err != nil || len(snaps) != 1 {
		t.Fatalf("ListExternalSnapshots = %v (err %v)", snaps, err)
	}
	if snaps[0].ID != externalTestSnapshot || snaps[0].Hostname != "old-host" {
		t.Fatalf("snapshot read-back not verbatim: %+v", snaps[0])
	}

	cases := []struct {
		dir      string
		want     []ExternalEntry
		skipped  int
		wantCode errs.Code
	}{
		{dir: "", want: []ExternalEntry{{Name: "srv", Path: "/srv", Type: "dir"}}},
		{dir: "/srv", want: []ExternalEntry{{Name: "data", Path: "/srv/data", Type: "dir"}}},
		{dir: "/srv/data", want: []ExternalEntry{
			{Name: "a.txt", Path: "/srv/data/a.txt", Type: "file", Size: 3},
			{Name: "sub", Path: "/srv/data/sub", Type: "dir"},
		}, skipped: 1}, // the symlink is counted, never projected
		{dir: "/srv/data/sub", want: []ExternalEntry{{Name: "b.txt", Path: "/srv/data/sub/b.txt", Type: "file", Size: 5}}},
		{dir: "/srv/data/a.txt", want: []ExternalEntry{{Name: "a.txt", Path: "/srv/data/a.txt", Type: "file", Size: 3}}}, // file → single node
		{dir: "/srv/data/absent", wantCode: errs.CodeNotFound},
		{dir: "srv/data", wantCode: errs.CodeSchemaInvalid}, // browse addresses are snapshot-absolute
		{dir: "/srv/../etc", wantCode: errs.CodeSchemaInvalid},
	}
	for _, tc := range cases {
		entries, skipped, err := f.svc.ReadExternalEntries(t.Context(), entry.UID, externalTestSnapshot, tc.dir)
		if tc.wantCode != "" {
			if !errs.Is(err, tc.wantCode) {
				t.Fatalf("dir %q: want %v, got %v", tc.dir, tc.wantCode, err)
			}
			continue
		}
		if err != nil {
			t.Fatalf("dir %q: %v", tc.dir, err)
		}
		if skipped != tc.skipped {
			t.Fatalf("dir %q: skipped = %d, want %d (不投影节点必须计数,不静默消失)", tc.dir, skipped, tc.skipped)
		}
		if !reflect.DeepEqual(entries, tc.want) {
			t.Fatalf("dir %q: entries = %+v, want %+v", tc.dir, entries, tc.want)
		}
	}

	// Unknown snapshot: the engine's typed refusal passes through.
	if _, _, err := f.svc.ReadExternalEntries(t.Context(), entry.UID, externalTestSnapshot2, ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown snapshot: want NOT_FOUND, got %v", err)
	}
}

// TestExternalSessionPortHasNoMutationVerbs pins 登记≠接管 at the type
// level: the session port carries EXACTLY the four read/extract verbs — no
// capture, no forget, no prune, no init. A future verb must be added here
// consciously, not smuggled in.
func TestExternalSessionPortHasNoMutationVerbs(t *testing.T) {
	typ := reflect.TypeOf((*ExternalRepoSession)(nil)).Elem()
	var got []string
	for i := 0; i < typ.NumMethod(); i++ {
		got = append(got, typ.Method(i).Name)
	}
	want := []string{"Dump", "Inventory", "ListSnapshots", "Verify"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("ExternalRepoSession method set = %v, want exactly %v (登记≠接管: 会话端口没有捕获/清理动词)", got, want)
	}
}

// TestExternalEntryVocabularyHasNoPolicyFields pins the registration row
// shape: engine/location/secretRef/observed — NO retention, NO schedule,
// NO capture authorization (外部仓库的保留策略与维护归用户).
func TestExternalEntryVocabularyHasNoPolicyFields(t *testing.T) {
	b, err := json.Marshal(ExternalRepoEntry{})
	if err != nil {
		t.Fatal(err)
	}
	var keys map[string]json.RawMessage
	if err := json.Unmarshal(b, &keys); err != nil {
		t.Fatal(err)
	}
	for _, forbidden := range []string{"retention", "schedule", "enabled", "source"} {
		if _, ok := keys[forbidden]; ok {
			t.Fatalf("external entry carries policy field %q (登记≠接管)", forbidden)
		}
	}
}

// --- 恢复出口 -------------------------------------------------------------

// restoreFixture registers a repository whose snapshot carries the restore
// inventory and returns (fixture, entry).
func restoreFixture(t *testing.T) (*externalFixture, ExternalRepoEntry, *fakeExternalSession) {
	t.Helper()
	f := newExternalFixture(t)
	s := f.seedSession(externalTestLocation, externalTestPassword)
	s.mu.Lock()
	s.snapshots = []ExternalSnapshot{{ID: externalTestSnapshot, ShortID: externalTestSnapshot[:8], Time: "2026-10-06T00:00:00Z", Paths: []string{"/srv/data", "/home/me"}}}
	s.inventory[externalTestSnapshot] = restoreInventory()
	s.mu.Unlock()
	entry, err := f.svc.RegisterExternalRepo(t.Context(), ExternalEngineRestic, externalTestLocation, externalTestPassword)
	if err != nil {
		t.Fatalf("RegisterExternalRepo: %v", err)
	}
	return f, entry, s
}

func TestExternalRestorePreviewAndSubmit(t *testing.T) {
	f, entry, _ := restoreFixture(t)
	ctx := t.Context()
	target := f.target("restore")

	preview, err := f.svc.PreviewExternalRestore(ctx, entry.UID, externalTestSnapshot, target)
	if err != nil {
		t.Fatalf("PreviewExternalRestore: %v", err)
	}
	if len(preview.Coverage) != 8 {
		t.Fatalf("coverage = %d items, want 8", len(preview.Coverage))
	}
	if len(preview.Occupied) != 0 {
		t.Fatalf("fresh target must be unoccupied: %+v", preview.Occupied)
	}
	if preview.PlanKey == "" || preview.CoverageDigest == "" || preview.ScopeDigest == "" {
		t.Fatalf("preview digests missing: %+v", preview)
	}
	// Determinism: the same read-back previews identically (same plan key).
	again, err := f.svc.PreviewExternalRestore(ctx, entry.UID, externalTestSnapshot, target)
	if err != nil || again.PlanKey != preview.PlanKey || again.CoverageDigest != preview.CoverageDigest {
		t.Fatalf("preview is not a pure function of the read-back: %+v vs %+v (err %v)", again, preview, err)
	}

	_, op, err := f.svc.SubmitExternalRestore(ctx, "usr-gzhd-ext-restore", entry.UID, externalTestSnapshot, target)
	if err != nil {
		t.Fatalf("SubmitExternalRestore: %v", err)
	}
	done := f.waitExternalTerminal(op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("restore landed %s (%s)", done.State, done.ErrorMessage)
	}
	var result externalRestoreResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Total != 8 || result.Published != 8 {
		t.Fatalf("result totals = %d/%d, want 8/8", result.Published, result.Total)
	}

	// Published files retain only their manifest-anchored ordinary rwx bits.
	assertFile(t, filepath.Join(target.Abs, "srv/data/a.txt"), strings.Repeat("x", 3), 0o640)
	assertFile(t, filepath.Join(target.Abs, "srv/data/sub/b.txt"), strings.Repeat("x", 5), 0o751)
	assertFile(t, filepath.Join(target.Abs, "home/me/c.txt"), strings.Repeat("x", 2), 0o600)
	assertDirMode(t, filepath.Join(target.Abs, "srv"), 0o750)
	assertDirMode(t, filepath.Join(target.Abs, "srv/data"), 0o751)
	// The run-private staging is gone.
	leftovers, _ := filepath.Glob(filepath.Join(target.Abs, stagingDirPrefix+"*"))
	if len(leftovers) != 0 {
		t.Fatalf("staging leftovers: %v", leftovers)
	}
	// The extraction happened exactly once, into the run-private staging.
	if calls := f.ext.sessions[externalTestLocation].extractCalls(); len(calls) != 1 {
		t.Fatalf("extract calls = %v, want 1", calls)
	}
}

func assertFile(t *testing.T, path, content string, mode os.FileMode) {
	t.Helper()
	b, err := os.ReadFile(path)
	if err != nil {
		t.Fatalf("read %s: %v", path, err)
	}
	if string(b) != content {
		t.Fatalf("%s = %q, want %q", path, b, content)
	}
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != mode {
		t.Fatalf("%s mode = %v, want %v (普通 rwx 位应与锚定清单一致)", path, fi.Mode().Perm(), mode)
	}
}

func assertDirMode(t *testing.T, path string, mode os.FileMode) {
	t.Helper()
	fi, err := os.Lstat(path)
	if err != nil {
		t.Fatal(err)
	}
	if !fi.IsDir() || fi.Mode().Perm() != mode {
		t.Fatalf("%s = %v, want dir %v", path, fi.Mode(), mode)
	}
}

func (f *externalFixture) waitExternalTerminal(opID string) operation.Operation {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		op, err := f.runner.Get(f.t.Context(), opID)
		if err != nil {
			f.t.Fatalf("runner.Get: %v", err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(2 * time.Millisecond)
	}
	f.t.Fatalf("operation %s never reached a terminal state", opID)
	return operation.Operation{}
}

// TestExternalRestoreUncertainDumpSealsInterrupted(naslo-i3lb 三态纪律
// 钉):dump 子进程的结局不可证明(被杀/超时,ErrUncertain)时,外部恢复
// 面与另外两个恢复面同纪律——封存 interrupted(本 kind 声明
// RecoveryUnknown:中断保留占用等重观察),绝不折成普通 FAILED。
func TestExternalRestoreUncertainDumpSealsInterrupted(t *testing.T) {
	f, entry, session := restoreFixture(t)
	session.mu.Lock()
	session.extractErr = fmt.Errorf("%w: fake dump child was killed mid-stream", ErrUncertain)
	session.mu.Unlock()
	target := f.target("uncertain")

	_, op, err := f.svc.SubmitExternalRestore(t.Context(), "usr-gzhd-ext-uncertain", entry.UID, externalTestSnapshot, target)
	if err != nil {
		t.Fatalf("SubmitExternalRestore: %v", err)
	}
	// interrupted 是非终态(§9 第四行):轮询直到封存落行;先到终态即红。
	deadline := time.Now().Add(5 * time.Second)
	for {
		got, gerr := f.runner.Get(f.t.Context(), op.ID)
		if gerr != nil {
			t.Fatalf("runner.Get: %v", gerr)
		}
		if got.State == operation.StateInterrupted {
			break
		}
		if got.State.Terminal() {
			t.Fatalf("uncertain dump landed %s (%s), want interrupted", got.State, got.ErrorMessage)
		}
		if time.Now().After(deadline) {
			t.Fatalf("operation %s never reached interrupted (state=%s)", op.ID, got.State)
		}
		time.Sleep(2 * time.Millisecond)
	}
	// dump 只写 run 私有暂存:结局不明时零发布(暂存清理走 defer,目标树
	// 不携带半成品)。三处 dump 面(restore_service/verify/external)共享
	// 同一时序:seal 先落 interrupted 行,deferred 清理在 handler 返回后
	// 收尾——interrupted 状态可见与暂存清空之间有一个有界窗口,按既有
	// 轮询姿势等清场收敛,而不是立即断言(全量套件负载下窗口会拉宽)。
	sweepDeadline := time.Now().Add(5 * time.Second)
	for {
		leftover, lerr := filepath.Glob(filepath.Join(target.Abs, "*"))
		if lerr != nil {
			t.Fatalf("glob interrupted target: %v", lerr)
		}
		if len(leftover) == 0 {
			break
		}
		if time.Now().After(sweepDeadline) {
			t.Fatalf("interrupted external restore left target content: %v", leftover)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

func TestExternalRestoreConflictFailsAtTheDoor(t *testing.T) {
	f, entry, _ := restoreFixture(t)
	ctx := t.Context()
	target := f.target("conflict")
	occupied := filepath.Join(target.Abs, "srv/data/a.txt")
	if err := os.MkdirAll(filepath.Dir(occupied), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(occupied, []byte("newer-content"), 0o600); err != nil {
		t.Fatal(err)
	}

	preview, err := f.svc.PreviewExternalRestore(ctx, entry.UID, externalTestSnapshot, target)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	if len(preview.Occupied) != 1 || preview.Occupied[0].RelPath != "srv/data/a.txt" {
		t.Fatalf("occupied = %+v, want exactly srv/data/a.txt", preview.Occupied)
	}
	if _, _, err := f.svc.SubmitExternalRestore(ctx, "usr-gzhd-ext-restore", entry.UID, externalTestSnapshot, target); !errs.Is(err, CodeRestoreConflict) {
		t.Fatalf("submit over conflict: want RESTORE_CONFLICT, got %v", err)
	}
	// The occupied file is untouched (FAIL only, zero target writes).
	assertFile(t, occupied, "newer-content", 0o600)
}

func TestExternalRestoreTargetIsolationGates(t *testing.T) {
	f, entry, _ := restoreFixture(t)
	ctx := t.Context()
	cases := []struct {
		name   string
		target RestorePlacement
		code   errs.Code
	}{
		{"missing root", RestorePlacement{Rel: "restore"}, errs.CodeSchemaInvalid},
		{"absolute rel", f.target("/restore"), errs.CodeSchemaInvalid},
		{"parent traversal", f.target("../escape"), errs.CodeSchemaInvalid},
		{"dot segment", f.target("restore/./child"), errs.CodeSchemaInvalid},
		{"reserved staging namespace", f.target(".naslo-staging/child"), errs.CodeSchemaInvalid},
		{"display path mismatch", RestorePlacement{RootID: fixtureRootID, Rel: "restore", Abs: "/outside/restore"}, errs.CodeObservationStale},
	}
	for _, tc := range cases {
		_, err := f.svc.PreviewExternalRestore(ctx, entry.UID, externalTestSnapshot, tc.target)
		if !errs.Is(err, tc.code) {
			t.Fatalf("%s: want %v, got %v", tc.name, tc.code, err)
		}
	}
	for _, tc := range []struct{ target, name string }{
		{externalTestLocation + "/restore", "inside the repository"},
		{externalTestLocation, "the repository itself"},
		{"/srv", "containing the repository"},
		{"/", "filesystem root"},
	} {
		if err := validateExternalRestoreTarget(tc.target, externalTestLocation); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("%s: want SCHEMA_INVALID, got %v", tc.name, err)
		}
	}
}

func TestExternalRestoreRejectsTargetReplacementDuringExecution(t *testing.T) {
	f, entry, session := restoreFixture(t)
	target := f.target("replace-me")
	plan, _, err := f.svc.buildExternalRestorePlan(t.Context(), entry.UID, externalTestSnapshot, target)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}

	parked := make(chan struct{})
	release := make(chan struct{})
	var releaseOnce sync.Once
	releaseExtract := func() { releaseOnce.Do(func() { close(release) }) }
	defer releaseExtract()
	session.mu.Lock()
	session.dumpReadFn = func() {
		close(parked)
		<-release
	}
	session.mu.Unlock()

	type result struct {
		body json.RawMessage
		err  error
	}
	done := make(chan result, 1)
	go func() {
		params, marshalErr := json.Marshal(plan)
		if marshalErr != nil {
			done <- result{err: marshalErr}
			return
		}
		body, runErr := f.svc.handleExternalRestore(t.Context(), operation.Operation{ID: "op-external-race", Params: params})
		done <- result{body: body, err: runErr}
	}()

	select {
	case <-parked:
	case <-time.After(5 * time.Second):
		t.Fatal("restore did not reach the deterministic extraction park")
	}
	moved := filepath.Join(f.rootDir, "moved-target")
	outside := t.TempDir()
	if err := os.Rename(target.Abs, moved); err != nil {
		t.Fatalf("rename target while extraction is parked: %v", err)
	}
	if err := os.Symlink(outside, target.Abs); err != nil {
		t.Fatalf("replace target with symlink: %v", err)
	}
	releaseExtract()

	select {
	case got := <-done:
		if got.err == nil {
			t.Fatalf("restore accepted replaced target, result=%s", got.body)
		}
		if !errs.Is(got.err, errs.CodeNotFound) && !errs.Is(got.err, errs.CodePermissionDenied) && !errs.Is(got.err, errs.CodeObservationStale) {
			t.Fatalf("replacement refusal was not typed: %v", got.err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("restore did not leave the extraction park")
	}
	entries, err := os.ReadDir(outside)
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 0 {
		t.Fatalf("replaced target received files outside the Storage root: %v", entries)
	}
	if fi, err := os.Lstat(target.Abs); err != nil || fi.Mode()&os.ModeSymlink == 0 {
		t.Fatalf("replacement path is not the injected symlink: info=%v err=%v", fi, err)
	}
}

func TestExternalRestoreCoverageDriftRefusesAtExecution(t *testing.T) {
	f, entry, s := restoreFixture(t)
	ctx := t.Context()
	target := f.target("drift")

	if _, err := f.svc.PreviewExternalRestore(ctx, entry.UID, externalTestSnapshot, target); err != nil {
		t.Fatalf("preview: %v", err)
	}
	// Arm the deterministic park point: Inventory call #3 is the
	// EXECUTION read-back (preview=1, submit-admission=2). The test waits
	// for the run to ARRIVE at the park, then swaps the world, then
	// releases: the parked read-back re-derives ITS OWN read from the
	// swapped world, sees the digest drift, and refuses; zero target
	// writes (NX-0307: the admission read-back proves nothing about THIS
	// one). Ordering on Entered removes the old injection race — without
	// it, a read-back that entered before the append saw no drift and the
	// refusal landed later as DEPENDENCY_BLOCKED from the manifest-bound
	// dump instead of OBSERVATION_STALE.
	park := s.armInventoryAt(3)
	_, op, err := f.svc.SubmitExternalRestore(ctx, "usr-gzhd-ext-restore", entry.UID, externalTestSnapshot, target)
	if err != nil {
		t.Fatalf("submit: %v", err)
	}
	select {
	case <-park.Entered:
	case <-time.After(5 * time.Second):
		t.Fatal("execution read-back never reached the armed inventory park")
	}
	s.mu.Lock()
	s.inventory[externalTestSnapshot] = append(s.inventory[externalTestSnapshot],
		ExternalNode{Path: "/srv/data/late.txt", Type: "file", Size: 4, Mode: externalModePtr(0o600)})
	s.mu.Unlock()
	releaseInventory(park.Release)

	done := f.waitExternalTerminal(op.ID)
	if done.State != operation.StateFailed {
		t.Fatalf("drifted run landed %s, want failed", done.State)
	}
	// The refusal is the typed observation-stale class (读回漂移 → 重新
	// 观察,never proceed), rendered "CODE: message" by the runner.
	if !strings.Contains(done.ErrorMessage, string(errs.CodeObservationStale)) {
		t.Fatalf("drift refusal missing OBSERVATION_STALE from %q", done.ErrorMessage)
	}
	if _, err := os.Stat(filepath.Join(target.Abs, "srv")); !os.IsNotExist(err) {
		t.Fatalf("drifted run wrote to the target: %v", err)
	}
}

func TestExternalRestoreForgedPlanRefused(t *testing.T) {
	f, entry, _ := restoreFixture(t)
	target := f.target("forged")
	plan, _, err := f.svc.buildExternalRestorePlan(t.Context(), entry.UID, externalTestSnapshot, target)
	if err != nil {
		t.Fatalf("plan: %v", err)
	}
	plan.PlanKey = "xrs-forged"
	if _, err := f.svc.handleExternalRestore(t.Context(), forgedExternalOp(t, plan)); err == nil ||
		!errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("forged planKey: want SCHEMA_INVALID, got %v", err)
	}
}

// forgedExternalOp wraps a plan into a handler-callable operation row.
func forgedExternalOp(t *testing.T, plan ExternalRestorePlan) operation.Operation {
	t.Helper()
	params, err := json.Marshal(plan)
	if err != nil {
		t.Fatal(err)
	}
	return operation.Operation{Params: params}
}

func TestExternalRestoreStagedProofGates(t *testing.T) {
	t.Run("silently omitted file refuses", func(t *testing.T) {
		f, entry, s := restoreFixture(t)
		s.mu.Lock()
		s.dropStaged = map[string]bool{"srv/data/a.txt": true}
		s.mu.Unlock()
		target := f.target("staged-omitted")
		_, op, err := f.svc.SubmitExternalRestore(t.Context(), "usr-gzhd-ext-restore", entry.UID, externalTestSnapshot, target)
		if err != nil {
			t.Fatalf("submit: %v", err)
		}
		done := f.waitExternalTerminal(op.ID)
		if done.State != operation.StateFailed {
			t.Fatalf("run landed %s, want failed (引擎少交的字节永不发布)", done.State)
		}
		if _, err := os.Stat(filepath.Join(target.Abs, "srv/data/a.txt")); !os.IsNotExist(err) {
			t.Fatalf("unproven bytes were published: %v", err)
		}
	})

	t.Run("off-inventory staged node refuses", func(t *testing.T) {
		f, entry, s := restoreFixture(t)
		s.mu.Lock()
		s.extraStaged = "srv/data/off-inventory.txt"
		s.mu.Unlock()
		target := f.target("staged-extra")
		_, op, err := f.svc.SubmitExternalRestore(t.Context(), "usr-gzhd-ext-restore", entry.UID, externalTestSnapshot, target)
		if err != nil {
			t.Fatalf("submit: %v", err)
		}
		done := f.waitExternalTerminal(op.ID)
		if done.State != operation.StateFailed {
			t.Fatalf("run landed %s, want failed (暂存里多出来的节点不是清单事实)", done.State)
		}
	})

	t.Run("symlinked staged node refuses", func(t *testing.T) {
		f, entry, s := restoreFixture(t)
		s.mu.Lock()
		s.linkStaged = "srv/data/link"
		s.mu.Unlock()
		target := f.target("staged-link")
		_, op, err := f.svc.SubmitExternalRestore(t.Context(), "usr-gzhd-ext-restore", entry.UID, externalTestSnapshot, target)
		if err != nil {
			t.Fatalf("submit: %v", err)
		}
		done := f.waitExternalTerminal(op.ID)
		if done.State != operation.StateFailed {
			t.Fatalf("run landed %s, want failed (NAMES_CONTENTS_ONLY: 暂存里的特殊节点不发布)", done.State)
		}
	})

	t.Run("extract failure refuses with target untouched", func(t *testing.T) {
		f, entry, s := restoreFixture(t)
		s.mu.Lock()
		s.extractErr = errs.E(errs.CodeDependencyBlocked, "fake: restore died")
		s.mu.Unlock()
		target := f.target("extract-fails")
		_, op, err := f.svc.SubmitExternalRestore(t.Context(), "usr-gzhd-ext-restore", entry.UID, externalTestSnapshot, target)
		if err != nil {
			t.Fatalf("submit: %v", err)
		}
		done := f.waitExternalTerminal(op.ID)
		if done.State != operation.StateFailed {
			t.Fatalf("run landed %s, want failed", done.State)
		}
		entries, _ := os.ReadDir(target.Abs)
		if len(entries) != 0 {
			t.Fatalf("failed extraction left target writes: %v", entries)
		}
	})
}

func TestExternalRestoreUnregisteredRefuses(t *testing.T) {
	f, entry, _ := restoreFixture(t)
	target := f.target("unregistered")
	if _, err := f.svc.PreviewExternalRestore(t.Context(), entry.UID, externalTestSnapshot, target); err != nil {
		t.Fatalf("preview: %v", err)
	}
	// The registration is withdrawn AFTER preview: the execution face
	// re-resolves the registration and refuses (停止管理立即生效).
	if err := f.svc.DeleteExternalRepo(t.Context(), entry.UID); err != nil {
		t.Fatal(err)
	}
	_, op, err := f.svc.SubmitExternalRestore(t.Context(), "usr-gzhd-ext-restore", entry.UID, externalTestSnapshot, target)
	if err == nil {
		done := f.waitExternalTerminal(op.ID)
		t.Fatalf("unregistered submit admitted (op %s landed %s)", op.ID, done.State)
	}
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unregistered submit: want NOT_FOUND, got %v", err)
	}
}

func TestMemoryExternalRepoStoreSemantics(t *testing.T) {
	ctx := context.Background()
	store := NewMemoryExternalRepoStore()
	entry := ExternalRepoEntry{UID: "xrp-AAAAAAAAAAAAAAAAAAAAA", Engine: "restic", Location: "/a", SecretRef: "sec-1"}
	if err := store.Put(ctx, entry); err != nil {
		t.Fatal(err)
	}
	// Same UID replaces (verify refresh).
	entry.Observed.SnapshotCount = 4
	if err := store.Put(ctx, entry); err != nil {
		t.Fatal(err)
	}
	// (engine, location) held by another UID refuses.
	dup := entry
	dup.UID = "xrp-BBBBBBBBBBBBBBBBBBBBB"
	if err := store.Put(ctx, dup); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("dup (engine,location): want ALREADY_EXISTS, got %v", err)
	}
	// Different engine, same location is a DIFFERENT registration key.
	dup.Engine = "borg"
	if err := store.Put(ctx, dup); err != nil {
		t.Fatalf("different engine same location: %v", err)
	}
	if got, err := store.Get(ctx, entry.UID); err != nil || got.Observed.SnapshotCount != 4 {
		t.Fatalf("Get = %+v (err %v)", got, err)
	}
	if _, err := store.Get(ctx, "xrp-CCCCCCCCCCCCCCCCCCCCC"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown Get: want NOT_FOUND, got %v", err)
	}
	if rows, err := store.List(ctx); err != nil || len(rows) != 2 {
		t.Fatalf("List = %d rows (err %v)", len(rows), err)
	}
	if err := store.Delete(ctx, entry.UID); err != nil {
		t.Fatal(err)
	}
	if err := store.Delete(ctx, entry.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("double Delete: want NOT_FOUND, got %v", err)
	}
}

// EnableExternalRepos wiring discipline pins.
func TestEnableExternalReposDiscipline(t *testing.T) {
	f := newUnwiredFixture(t)
	if err := f.svc.EnableExternalRepos(nil, f.secrets, f.store); err == nil {
		t.Fatal("nil engine must be a wiring refusal")
	}
	if err := f.svc.EnableExternalRepos(f.ext, nil, f.store); err == nil {
		t.Fatal("nil sealer must be a wiring refusal")
	}
	if err := f.svc.EnableExternalRepos(f.ext, f.secrets, nil); err == nil {
		t.Fatal("nil store must be a wiring refusal")
	}
	// Late wiring (post RegisterKinds) is refused: the restore kind reads
	// the wiring at execution, but the assembly discipline keeps every
	// enable call before registration.
	if err := f.svc.EnableExternalRepos(f.ext, f.secrets, NewMemoryExternalRepoStore()); err == nil {
		t.Fatal("post-RegisterKinds wiring must be refused")
	}
	if _, err := f.svc.RegisterExternalRepo(t.Context(), ExternalEngineRestic, externalTestLocation, externalTestPassword); !errs.Is(err, CodeExternalUnsupported) {
		t.Fatalf("refused wiring must keep the face disabled, got %v", err)
	}
}

// TestRegisterExternalRepoSQLiteReadBack(修前红,naslo-pah③):服务面的
// 写后读回门曾用 != 比较含 time.Time 的登记行——time.Now() 携带单调钟,
// SQLite 往返(jsonx 规范化)剥除之,生产装配(cmd/nasd 注入
// SQLiteExternalRepoStore)下每次登记都被误判「读回不一致」而 INTERNAL,
// 外部仓库登记整面瘫痪。Memory 替身原样返回(单调钟保留),既有服务级
// 测试全绿掩盖了该缺陷——本钉测走「服务面 + SQLite store」的生产组合。
func TestRegisterExternalRepoSQLiteReadBack(t *testing.T) {
	f := newExternalFixture(t)
	svc, err := NewService(f.db, f.backup, Config{})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	if err := svc.EnableExternalRepos(f.ext, f.secrets, NewSQLiteExternalRepoStore(f.db, externalRepoAuditTestAppender{})); err != nil {
		t.Fatalf("EnableExternalRepos(sqlite): %v", err)
	}
	const loc = "/srv/external-repo-sqlite"
	f.seedSession(loc, externalTestPassword)
	entry, err := svc.RegisterExternalRepo(f.t.Context(), ExternalEngineRestic, loc, externalTestPassword)
	if err != nil {
		t.Fatalf("RegisterExternalRepo over the SQLite store: %v (读回比较必须用 .Equal 语义,单调钟往返剥离不是行漂移)", err)
	}
	if entry.UID == "" || entry.Engine != ExternalEngineRestic || entry.Location != loc {
		t.Fatalf("entry = %+v, want the accepted registration", entry)
	}
}
