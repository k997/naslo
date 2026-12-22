package contentcore

// zfsboot_wiring_test.go — zfs 台账 boot 对账的两进程接线钉测(naslo-rtam):
// naslo-hrw3 的对账器曾在合一形态 nasd 装配由 Start boot 清点段驱动,
// naslo-mht4 迁移后失线;本钉测钉住 Core 侧接线的四个事实:
//   - Manager 接线在场 → Build 装配对账器、Start 驱动(域台账在 Core 库,
//     清点归 Core——§9;池/数据集动词走 storage-host agg 腿的 nas-helper
//     storage.agg.zfs.* 受控动作族,观察走既有宿主腿);
//   - PENDING zfs 行(池跨重启缺席的世界)经 boot 对账收口到 MOUNTED,
//     链路携带受控 cachefile 导入(-N + -d 成员白名单)与数据集显式挂载,
//     逐行结局留痕(SETTLED 行上日志);
//   - 台账零 zfs 行的安静 boot 零宿主腿呼叫(无事发生不冒充事实);
//   - Manager 缺席的装配不接腿:Build 照常上线,台账行如实保持(诚实
//     缺席,不假对账)。

import (
	"context"
	"encoding/json"
	"log"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/providers/zfs"
)

// zfs boot 替身世界的身份常量(台账行与替身池同一身份;名同≠身份同的
// 重验由导入收据 GUID==台账 GUID 钉死)。
const (
	zfsBootPoolName = "nsl-0123456789abcdef"
	zfsBootPoolGUID = "12345678901234567890"
	zfsBootDataset  = zfsBootPoolName + "/data"
	zfsBootMount    = "/srv/spaces/tank"
	zfsBootMember   = "/dev/disk/by-id/ata-fake-8_17-part1"
)

// zfsBootStubManager 是 boot 对账世界的事实/效应面对端替身:扫描报告一块
// zfs_member 成员分区(8:17),池跨重启缺席,导入后池在场、数据集
// mounted=yes 世界由替身的 zfs.mount.dataset 效应翻转——替身不预支世界,
// 效应前后的观察词形就是链路的证据。记录呼叫序与导入/挂载 argv。
type zfsBootStubManager struct {
	t  *testing.T
	mu sync.Mutex

	calls      []string
	imported   bool
	mounted    bool
	imports    int
	mounts     int
	importArgv []string
	memberReq  []string
}

func (s *zfsBootStubManager) record(call string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call)
}

func (s *zfsBootStubManager) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func (s *zfsBootStubManager) handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/service/storage-host/scan", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.record("scan")
		scan := &storage.CommittedScan{Devices: []storage.ObservedDevice{
			{MajorMinor: "8:17", Name: "sdb1", DeviceType: "part", Fstype: storage.ZFSMemberFSType},
		}}
		writeTestJSON(w, http.StatusOK, map[string]any{"scan": scan, "fresh": true})
	}))
	mux.Handle("POST /api/v1/service/storage-host/member-refs", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.record("member-refs")
		var body struct {
			MajorMinors []string `json:"majorMinors"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			s.t.Fatalf("decode member-refs: %v", err)
		}
		s.mu.Lock()
		s.memberReq = body.MajorMinors
		s.mu.Unlock()
		writeTestJSON(w, http.StatusOK, map[string]any{"refs": []string{zfsBootMember}, "complete": true})
	}))
	mux.Handle("POST /api/v1/service/storage-host/agg/call", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Class string   `json:"class"`
			Argv  []string `json:"argv"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			s.t.Fatalf("decode agg call: %v", err)
		}
		s.record("agg:" + body.Class)
		s.mu.Lock()
		defer s.mu.Unlock()
		switch body.Class {
		case zfs.ClassPoolGet:
			// 池身份读:导入前缺席(观测到的非零退出=缺席的 typed 观察),
			// 导入后在场——身份绑定导入的读回认账词形。
			if s.imported {
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
					"exitCode": 0, "stdout": zfsBootPoolGUID + "\n"}})
				return
			}
			writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
				"exitCode": 1, "stdout": "", "stderr": "cannot open 'nsl-0123456789abcdef': no such pool\n"}})
		case zfs.ClassPoolImport:
			s.imports++
			s.importArgv = append([]string(nil), body.Argv...)
			s.imported = true
			writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{"exitCode": 0}})
		case zfs.ClassDatasetList:
			// 导入 -N fence:全部数据集 mounted=no(零自动挂载)。
			writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
				"exitCode": 0, "stdout": zfsBootDataset + "\tno\ton\t" + zfsBootMount + "\n"}})
		case zfs.ClassDatasetGet:
			if len(body.Argv) != 7 {
				s.t.Fatalf("dataset get argv = %v, want 7 fields", body.Argv)
			}
			switch body.Argv[5] {
			case "mountpoint":
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
					"exitCode": 0, "stdout": zfsBootMount + "\n"}})
			case "mounted":
				mounted := "no"
				if s.mounted {
					mounted = "yes"
				}
				writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
					"exitCode": 0, "stdout": mounted + "\n"}})
			default:
				s.t.Fatalf("unexpected dataset property %q", body.Argv[5])
			}
		case zfs.ClassDatasetMount:
			if len(body.Argv) != 2 || body.Argv[0] != "mount" || body.Argv[1] != zfsBootDataset {
				s.t.Fatalf("dataset mount argv = %v, want [mount %s]", body.Argv, zfsBootDataset)
			}
			s.mounts++
			s.mounted = true // 效应落地,世界变更
			writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{"exitCode": 0}})
		default:
			s.t.Fatalf("unexpected agg class %q", body.Class)
		}
	}))
	mux.Handle("GET /api/v1/service/storage-host/mount/table", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.record("mount/table")
		s.mu.Lock()
		mounted := s.mounted
		s.mu.Unlock()
		table := "22 1 254:2 / / rw - ext4 /dev/root rw\n"
		if mounted {
			table += "24 1 0:80 / " + zfsBootMount + " rw - zfs " + zfsBootDataset + " rw\n"
		}
		writeTestJSON(w, http.StatusOK, map[string]string{"table": table})
	}))
	mux.Handle("POST /api/v1/service/storage-host/stat", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.record("stat")
		var body struct {
			Path   string `json:"path"`
			Follow bool   `json:"follow"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		s.mu.Lock()
		mounted := s.mounted
		s.mu.Unlock()
		if !body.Follow && !mounted {
			// S8 目标探针(lstat):挂载前目标缺席——zfs 创建之,零遮蔽。
			writeTestJSON(w, http.StatusOK, map[string]any{"ok": false, "notExist": true, "detail": "stat: no such file"})
			return
		}
		writeTestJSON(w, http.StatusOK, map[string]any{"ok": true,
			"mode": fakeStatDir, "size": int64(0), "rdev": 0, "isDir": true})
	}))
	mux.Handle("POST /api/v1/service/storage-host/dir-entries", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.record("dir-entries")
		writeTestJSON(w, http.StatusOK, map[string]any{"ok": true, "entries": []string{}})
	}))
	mux.Handle("POST /api/v1/service/storage-host/scan/invalidate", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.record("scan/invalidate")
		writeTestJSON(w, http.StatusOK, map[string]time.Time{"watermark": time.Now().UTC()})
	}))
	return mux
}

// seedPendingZFSRecord 向 Core 库播种一条 PENDING zfs 行(池跨重启缺席
// 的世界:受控 cachefile 不进全局 import cache,重启后内核无池)。
func seedPendingZFSRecord(t *testing.T, asm *Assembly) storage.ZFSRecord {
	t.Helper()
	_, _, rec, err := storage.CreateManagedSpaceWithZFSIntent(context.Background(), asm.db,
		storage.SpaceSpec{Name: "zfs-boot-space"}, storage.SpaceAuditFact{Actor: "usr-setup"},
		storage.BindingSpec{Provider: storage.BackendZFS, FsUUID: zfsBootPoolGUID, Path: zfsBootMount},
		storage.ZFSRecordSpec{PoolName: zfsBootPoolName, PoolGUID: zfsBootPoolGUID,
			Dataset: zfsBootDataset, MountPoint: zfsBootMount})
	if err != nil {
		t.Fatalf("seed pending zfs record: %v", err)
	}
	return rec
}

// TestStartDrivesZFSBootReconcile 钉接线:Manager 在场的装配 Start 驱动
// boot 对账——池缺席 → cachefile 身份绑定导入(-N + -d 成员白名单)→
// 挂载证据缺席 → 数据集显式挂载(S8 探针前置)→ 写后必观察 → PENDING
// 收口到 MOUNTED;逐行结局留痕(SETTLED 行上日志)。
func TestStartDrivesZFSBootReconcile(t *testing.T) {
	stub := &zfsBootStubManager{t: t}
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	wiring, err := ManagerProxyFromFlags(host.URL, "shared-manager-token")
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	dataDir := t.TempDir()
	asm, err := buildForTest(t, AssemblyConfig{DataDir: dataDir, Version: "test-core", Manager: wiring})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	rec := seedPendingZFSRecord(t, asm)

	var logBuf strings.Builder
	previous := log.Writer()
	log.SetOutput(&logBuf)
	defer log.SetOutput(previous)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := asm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	got, err := storage.GetZFSRecord(context.Background(), asm.db, rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != storage.ZFSMountStateMounted {
		t.Fatalf("record = %s, want MOUNTED (the boot reconcile must settle the pending intent)", got.State)
	}
	stub.mu.Lock()
	imports, mounts, importArgv, memberReq := stub.imports, stub.mounts, stub.importArgv, stub.memberReq
	stub.mu.Unlock()
	if imports != 1 || mounts != 1 {
		t.Fatalf("imports=%d mounts=%d, want 1/1 (the absent pool is imported once and the dataset mounted once)", imports, mounts)
	}
	// 身份绑定导入的 argv 词形:-N 开头、受控 cachefile 钉扎(Core 数据
	// 目录派生)、-d 成员白名单逐字、池名收尾——永不 -a。
	if len(importArgv) < 2 || importArgv[0] != "import" || importArgv[1] != "-N" {
		t.Fatalf("import argv = %v, want [import -N ...]", importArgv)
	}
	cachefile := dataDir + "/zfs/cachefile"
	pinned := false
	for i, arg := range importArgv {
		if arg == "-o" && i+1 < len(importArgv) && importArgv[i+1] == "cachefile="+cachefile {
			pinned = true
		}
	}
	if !pinned {
		t.Fatalf("import argv %v does not pin the controlled cachefile %s (the pool must never enter the host global import cache)", importArgv, cachefile)
	}
	if !strings.Contains(strings.Join(importArgv, "\x1f"), "-d\x1f"+zfsBootMember) {
		t.Fatalf("import argv %v does not carry the -d member allowlist entry %s (never -a)", importArgv, zfsBootMember)
	}
	if importArgv[len(importArgv)-1] != zfsBootPoolName {
		t.Fatalf("import argv %v does not end with the pool name", importArgv)
	}
	if len(memberReq) != 1 || memberReq[0] != "8:17" {
		t.Fatalf("member-ref request = %v, want the scan's zfs_member partition 8:17", memberReq)
	}
	// 逐行结局留痕:SETTLED 行的日志事实。
	if !strings.Contains(logBuf.String(), "zfs boot reconcile settled "+rec.UID) {
		t.Fatalf("boot log carries no settled line for %s:\n%s", rec.UID, logBuf.String())
	}
}

// TestStartQuietBootWithoutZFSLedgerRows 钉安静 boot:台账零 zfs 行时
// boot 对账零宿主腿呼叫——无事发生不以呼叫冒充事实。
func TestStartQuietBootWithoutZFSLedgerRows(t *testing.T) {
	stub := &zfsBootStubManager{t: t}
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	wiring, err := ManagerProxyFromFlags(host.URL, "shared-manager-token")
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	asm, err := buildForTest(t, AssemblyConfig{DataDir: t.TempDir(), Version: "test-core", Manager: wiring})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := asm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	for _, call := range stub.snapshot() {
		switch call {
		case "scan", "member-refs", "agg:zpool.get.read", "agg:zpool.import.pool",
			"agg:zfs.get.read", "agg:zfs.list.read", "agg:zfs.mount.dataset", "dir-entries":
			t.Fatalf("a quiet boot dispatched %q; the reconcile must enumerate first and stay silent on zero zfs rows", call)
		}
	}
}

// TestBuildWithoutManagerKeepsZFSLedgerRowsUntouched 钉装配条件:Manager
// 接线缺席的装配不接腿(诚实缺席)——Build 照常上线,Start 不驱动对账,
// 台账行如实保持 PENDING(不假对账,行不因缺通道被改写)。
func TestBuildWithoutManagerKeepsZFSLedgerRowsUntouched(t *testing.T) {
	dataDir := t.TempDir()
	asm, err := buildForTest(t, AssemblyConfig{DataDir: dataDir, Version: "test-core"})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	rec := seedPendingZFSRecord(t, asm)
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := asm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	got, err := storage.GetZFSRecord(context.Background(), asm.db, rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != storage.ZFSMountStatePending {
		t.Fatalf("record = %s, want PENDING (no manager wiring, no honest observation channel — the row keeps its state)", got.State)
	}
	if _, err := os.Stat(dataDir + "/zfs"); !os.IsNotExist(err) {
		t.Fatalf("zfs state dir = %v, want absent (the assembly must not build zfs state without the reconciler)", err)
	}
}
