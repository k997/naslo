package apps

// 测试基建(naslo-6xx.2):真实控制库(Bootstrap 迁移到链尾,含 v015)+
// 真实临时布局根(盘面断言直接打在真实文件系统上)+ 可编程 fakeRuntime
// (调用有日志,回执三值可逐腿编排)。
//
// 跨域种子(storage_spaces / shared_folders)以裸 SQL 直插——domain 间零
// import 的既有模式;存在性校验读的正是这两张表。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

var testEpoch = time.Date(2026, 10, 5, 8, 0, 0, 0, time.UTC)

// 控制库模板(naslo-5n58):Bootstrap 全迁移只跑一次,之后每个 newHarness
// 拷贝模板文件再以 Bootstrap:false 打开——建套成本从 O(测试数) 摊薄到
// O(1)。隔离语义不变:拷贝发生在打开之前,每个测试仍独占一个私有库文件,
// 跨测试状态零共享(共享的是只读模板字节,等价于 fresh bootstrap 的产物:
// 干净关闭已 checkpoint WAL,-wal/-shm 不留存)。
var (
	harnessTemplateOnce sync.Once
	harnessTemplateDir  string
	harnessTemplatePath string
	harnessTemplateErr  error
)

func buildHarnessTemplate() (dir, path string, err error) {
	dir, err = os.MkdirTemp("", "naslo-apps-harness-")
	if err != nil {
		return "", "", fmt.Errorf("mktemp harness template dir: %w", err)
	}
	path = filepath.Join(dir, "template.db")
	db, err := sqlite.Open(sqlite.Config{Path: path, Bootstrap: true})
	if err != nil {
		_ = os.RemoveAll(dir)
		return "", "", fmt.Errorf("bootstrap harness template: %w", err)
	}
	if err := db.Close(); err != nil {
		_ = os.RemoveAll(dir)
		return "", "", fmt.Errorf("close harness template: %w", err)
	}
	return dir, path, nil
}

func copyTemplateFile(src, dst string) error {
	in, err := os.Open(src)
	if err != nil {
		return err
	}
	defer in.Close()
	out, err := os.Create(dst)
	if err != nil {
		return err
	}
	if _, err := io.Copy(out, in); err != nil {
		_ = out.Close()
		return err
	}
	return out.Close()
}

func mustOpenDB(t *testing.T) *sqlite.DB {
	t.Helper()
	harnessTemplateOnce.Do(func() {
		harnessTemplateDir, harnessTemplatePath, harnessTemplateErr = buildHarnessTemplate()
	})
	if harnessTemplateErr != nil {
		t.Fatalf("build harness template: %v", harnessTemplateErr)
	}
	dst := filepath.Join(t.TempDir(), "control.db")
	if err := copyTemplateFile(harnessTemplatePath, dst); err != nil {
		t.Fatalf("copy harness template: %v", err)
	}
	db, err := sqlite.Open(sqlite.Config{Path: dst, Bootstrap: false})
	if err != nil {
		t.Fatalf("open control db (template copy): %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// TestMain 回收模板目录(模板惰性建;测试进程收尾时删除)。
func TestMain(m *testing.M) {
	code := m.Run()
	if harnessTemplateDir != "" {
		_ = os.RemoveAll(harnessTemplateDir)
	}
	os.Exit(code)
}

// harness 是一个测试域:真实控制库 + 真实临时布局根。svc.runtime 默认
// nil(fail-closed 面的默认形状),需要 runtime 的测试显式安装 fake。
type harness struct {
	t           *testing.T
	db          *sqlite.DB
	svc         *Service
	dataRoot    string
	composeRoot string
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	db := mustOpenDB(t)
	root := t.TempDir()
	// 竖切会话标记(naslo-d64h):本 harness 的所有 compose working_dir 都
	// 落在 root 之下;标记(pid+starttime+boot_id)让被杀会话遗留的栈在
	// 下一轮真实 docker 竖切的孤儿清点里可证明地回收。随 t.TempDir 收尾
	// 自然消失;纯 fake 腿写这一个文件的成本可忽略。
	testutil.MarkVerticalSession(t, root)
	h := &harness{
		t:           t,
		db:          db,
		dataRoot:    filepath.Join(root, "data"),
		composeRoot: filepath.Join(root, "compose"),
	}
	svc, err := NewService(db, Config{DataRoot: h.dataRoot, ComposeRoot: h.composeRoot})
	if err != nil {
		t.Fatalf("new apps service: %v", err)
	}
	h.svc = svc
	return h
}

// installRuntime 替换服务上的 Runtime 接缝(白盒;生产由装配注入)。
func (h *harness) installRuntime(rt Runtime) {
	h.svc.runtime = rt
}

// installOkDownRuntime wires a scripted runtime whose every verb settles
// Known=true (卸载的"先证拆除"门槛在测试里以此放行)。
func (h *harness) installOkDownRuntime() *fakeRuntime {
	rt := &fakeRuntime{
		up:   func(appID string) RuntimeReceipt { return okReceipt("up", appID) },
		down: func(appID string) RuntimeReceipt { return okReceipt("down", appID) },
		ps:   func(appID string) RuntimeReceipt { return okReceipt("ps", appID) },
	}
	h.installRuntime(rt)
	return rt
}

// mustInstall installs one Generic app and fails the test on any error.
func (h *harness) mustInstall(name, composeContent string) App {
	h.t.Helper()
	app, err := h.svc.Install(context.Background(), InstallSpec{
		Name: name, Kind: KindGeneric, ComposeContent: composeContent,
	})
	if err != nil {
		h.t.Fatalf("install %s: %v", name, err)
	}
	return app
}

// writeFile writes a real file (盘面) with parent mkdir.
func writeFile(t *testing.T, path, content string) {
	t.Helper()
	if err := os.MkdirAll(filepath.Dir(path), 0o755); err != nil {
		t.Fatalf("mkdir for %s: %v", path, err)
	}
	if err := os.WriteFile(path, []byte(content), 0o644); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

func sha256Hex(s string) string {
	sum := sha256.Sum256([]byte(s))
	return hex.EncodeToString(sum[:])
}

// seedSpace 直插一条 storage_spaces 行(存在性校验读取的落库形状)。
func seedSpace(t *testing.T, db *sqlite.DB, uid, name string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO storage_spaces (id, name, management, availability,
			    confirmed_revision, observed_revision, entity_version, created_at, updated_at)
			 VALUES (?, ?, 'External', 'Unknown', 0, 0, 1, ?, ?)`,
			uid, name, jsonx.FormatTime(testEpoch), jsonx.FormatTime(testEpoch))
		return err
	})
	if err != nil {
		t.Fatalf("seed space %s: %v", uid, err)
	}
}

// seedFolder 直插一条 shared_folders 行(status 决定 Active/墓碑)。
func seedFolder(t *testing.T, db *sqlite.DB, uid, name, spaceUID, status string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO shared_folders (id, name, space_id, path, read_only, status,
			    entity_version, created_at, updated_at)
			 VALUES (?, ?, ?, 'media/'+?, 0, ?, 1, ?, ?)`,
			uid, name, spaceUID, name, status, jsonx.FormatTime(testEpoch), jsonx.FormatTime(testEpoch))
		return err
	})
	if err != nil {
		t.Fatalf("seed folder %s: %v", uid, err)
	}
}

// seedAppRow 直插一条 apps 行(Official 记录的种子形状:Install 拒绝
// Official,集成代码(6xx.4)落库前的审计/状态面由裸行承载)。
func seedAppRow(t *testing.T, db *sqlite.DB, uid, name, kind, status string) {
	t.Helper()
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`INSERT INTO apps (id, name, kind, status, compose_path, compose_fingerprint,
			    data_dir, custom_data_dir, data_destroyed_at, entity_version, created_at, updated_at)
			 VALUES (?, ?, ?, ?, '', '', '', 0, '', 1, ?, ?)`,
			uid, name, kind, status, jsonx.FormatTime(testEpoch), jsonx.FormatTime(testEpoch))
		return err
	})
	if err != nil {
		t.Fatalf("seed app row %s: %v", uid, err)
	}
}

// fakeRuntime is the programmable Runtime seam: every verb records its call
// ("verb:appID" / "verb:appID:service:tail") and answers with the scripted
// receipt.
type fakeRuntime struct {
	calls   []string
	up      func(appID string) RuntimeReceipt
	down    func(appID string) RuntimeReceipt
	ps      func(appID string) RuntimeReceipt
	logs    func(appID, service string, tail int) RuntimeReceipt
	upgrade func(appID string) RuntimeReceipt
	pull    func(appID string) RuntimeReceipt
	digest  func(imageRef string) RuntimeReceipt
	// volumes scripts the ProjectVolumes settlement read (naslo-mcod). nil
	// answers the honest no-residue arm: Known=true, empty listing (the
	// default every pre-mcod DeleteData test relies on).
	volumes func(appID string) RuntimeReceipt
	// mounts scripts the mount-observation read (naslo-0g55d runtime
	// confirmation leg). nil answers Known=true with no observed mounts.
	mounts func(appID string) RuntimeReceipt
}

func (f *fakeRuntime) Up(_ context.Context, appID string) RuntimeReceipt {
	f.calls = append(f.calls, "up:"+appID)
	return f.up(appID)
}

func (f *fakeRuntime) Down(_ context.Context, appID string) RuntimeReceipt {
	f.calls = append(f.calls, "down:"+appID)
	return f.down(appID)
}

func (f *fakeRuntime) Ps(_ context.Context, appID string) RuntimeReceipt {
	f.calls = append(f.calls, "ps:"+appID)
	return f.ps(appID)
}

func (f *fakeRuntime) Logs(_ context.Context, appID, service string, tail int) RuntimeReceipt {
	f.calls = append(f.calls, fmt.Sprintf("logs:%s:%s:%d", appID, service, tail))
	if f.logs == nil {
		return RuntimeReceipt{Command: "logs", AppID: appID, Known: true}
	}
	return f.logs(appID, service, tail)
}

func (f *fakeRuntime) ImageDigest(_ context.Context, imageRef string) RuntimeReceipt {
	f.calls = append(f.calls, "digest:"+imageRef)
	if f.digest == nil {
		return RuntimeReceipt{Command: "image-digest", AppID: imageRef, Known: true}
	}
	return f.digest(imageRef)
}

func (f *fakeRuntime) Upgrade(_ context.Context, appID string) RuntimeReceipt {
	f.calls = append(f.calls, "upgrade:"+appID)
	if f.upgrade == nil {
		return RuntimeReceipt{Command: "upgrade", AppID: appID, Known: true}
	}
	return f.upgrade(appID)
}

func (f *fakeRuntime) Pull(_ context.Context, appID string) RuntimeReceipt {
	f.calls = append(f.calls, "pull:"+appID)
	if f.pull == nil {
		return RuntimeReceipt{Command: "pull", AppID: appID, Known: true}
	}
	return f.pull(appID)
}

func (f *fakeRuntime) ProjectVolumes(_ context.Context, appID string) RuntimeReceipt {
	f.calls = append(f.calls, "volumes:"+appID)
	if f.volumes == nil {
		return RuntimeReceipt{Command: "volumes", AppID: appID, Known: true}
	}
	return f.volumes(appID)
}

func (f *fakeRuntime) Mounts(_ context.Context, appID string) RuntimeReceipt {
	f.calls = append(f.calls, "mounts:"+appID)
	if f.mounts == nil {
		return RuntimeReceipt{Command: "mounts", AppID: appID, Known: true}
	}
	return f.mounts(appID)
}

// okReceipt is the Known=true, Err=nil arm (read-back proven).
func okReceipt(command, appID string, states ...ServiceState) RuntimeReceipt {
	return RuntimeReceipt{Command: command, AppID: appID, Known: true, Services: states}
}

// unknownReceipt is the unprovable arm (Known=false; the provider would
// have parked the leg and degraded to its typed unavailability).
func unknownReceipt(command, appID string) RuntimeReceipt {
	return RuntimeReceipt{Command: command, AppID: appID, Known: false, Parked: true,
		Err: errs.E(errs.CodeOperationUncertain, "container leg unprovable (scripted)")}
}

// definiteFailure is the Known=true, Err!=nil arm (observed definite failure).
func definiteFailure(command, appID string) RuntimeReceipt {
	return RuntimeReceipt{Command: command, AppID: appID, Known: true,
		Err: errs.E(errs.CodeInternal, "container up exited 7 (scripted)")}
}

// wantCode asserts the typed error code (测试只认 wire 码)。
func wantCode(t *testing.T, err error, code errs.Code) {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("error is not a typed errs.Error: %v", err)
	}
	if e.Code != code {
		t.Fatalf("error code = %s (err=%v), want %s", e.Code, err, code)
	}
}
