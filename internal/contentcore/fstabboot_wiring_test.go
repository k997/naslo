package contentcore

// fstabboot_wiring_test.go — fstab 族挂载意图 boot 对账的两进程接线钉测
// (naslo-bt4m):naslo-vxb3 的对账器曾在合一形态 nasd 装配由 Start boot
// 清点段驱动,naslo-mht4 迁移后失线;本钉测钉住 Core 侧接线的三个事实:
//   - Manager 接线在场 → Build 装配对账器、Start 驱动(域台账在 Core 库,
//     清点归 Core——§9;观察与效应走 storage-host 宿主腿);
//   - PENDING 挂载意图(挂载证据在场的 UNCERTAIN fstab 窗)经 boot 对账
//     收口到 APPLIED,链路携带 mountpoint.ensure(挂载根内记录的挂载点
//     目录/属主随结算自愈);
//   - 台账零 PENDING 行的安静 boot 零宿主腿呼叫(无事发生不冒充事实)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/storage"
)

// bootStubManager 是 boot 对账世界的事实面对端替身:挂载表报告 8:16 已
// 挂在 /srv/spaces/tank(UNCERTAIN fstab.add 窗的世界),记录 mount/call
// 动词序——安静断言(零 PENDING)用它证明 boot 零呼叫。
type bootStubManager struct {
	t  *testing.T
	mu sync.Mutex

	calls    []string
	ensures  int
	fstabAdd int
}

func (s *bootStubManager) record(call string) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, call)
}

func (s *bootStubManager) snapshot() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return append([]string(nil), s.calls...)
}

func (s *bootStubManager) handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/service/storage-host/mount/table", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.record("mount/table")
		writeTestJSON(w, http.StatusOK, map[string]string{"table": "22 1 254:2 / / rw - ext4 /dev/root rw\n23 1 8:16 / /srv/spaces/tank rw - ext4 /dev/sdb1 rw\n"})
	}))
	mux.Handle("POST /api/v1/service/storage-host/stat", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		s.record("stat")
		var body struct {
			Path   string `json:"path"`
			Follow bool   `json:"follow"`
		}
		_ = json.NewDecoder(r.Body).Decode(&body)
		if body.Follow {
			writeTestJSON(w, http.StatusOK, map[string]any{"ok": true,
				"mode": fakeStatDir, "size": int64(0), "rdev": 0, "isDir": true})
			return
		}
		writeTestJSON(w, http.StatusOK, map[string]any{"ok": true,
			"mode": fakeStatBlockDevice, "size": int64(0), "rdev": rdevMajorMinor(8, 16), "isDir": false})
	}))
	mux.Handle("GET /api/v1/service/storage-host/fstab", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.record("fstab")
		writeTestJSON(w, http.StatusOK, map[string]any{"ok": true, "fstab": "# boot stub fstab\n"})
	}))
	mux.Handle("POST /api/v1/service/storage-host/mount/call", http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		var body struct {
			Action  string          `json:"action"`
			Payload json.RawMessage `json:"payload"`
		}
		if err := json.NewDecoder(r.Body).Decode(&body); err != nil {
			s.t.Fatalf("decode mount call: %v", err)
		}
		s.record("mount:" + body.Action)
		switch body.Action {
		case "mountpoint.ensure":
			var p helperMountpointPayload
			if err := json.Unmarshal(body.Payload, &p); err != nil {
				s.t.Fatalf("decode ensure payload: %v", err)
			}
			if p.Target != "/srv/spaces/tank" {
				s.t.Fatalf("ensure payload target = %q, want the recorded mountpoint", p.Target)
			}
			if p.UID != os.Getuid() || p.GID != os.Getgid() {
				s.t.Fatalf("ensure payload owner = %d:%d, want the core process identity %d:%d", p.UID, p.GID, os.Getuid(), os.Getgid())
			}
			s.mu.Lock()
			s.ensures++
			s.mu.Unlock()
			writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]any{
				"target": p.Target, "uid": p.UID, "gid": p.GID, "mode": 0o755, "created": true}})
		case "fstab.add":
			s.mu.Lock()
			s.fstabAdd++
			s.mu.Unlock()
			writeTestJSON(w, http.StatusOK, map[string]any{"result": map[string]string{"backupPath": "/var/backups/fstab.bak"}})
		default:
			s.t.Fatalf("unexpected mount action %q", body.Action)
		}
	}))
	mux.Handle("POST /api/v1/service/storage-host/scan/invalidate", http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		s.record("scan/invalidate")
		writeTestJSON(w, http.StatusOK, map[string]time.Time{"watermark": time.Now().UTC()})
	}))
	return mux
}

// helperMountpointPayload 是 mountpoint.ensure payload 的替身侧词形
// (数字 id 对经 JSON 往返)。
type helperMountpointPayload struct {
	Target string `json:"target"`
	UID    int    `json:"uid"`
	GID    int    `json:"gid"`
}

// seedPendingMountRecord 向 Core 库播种一条 PENDING 挂载意图(UNCERTAIN
// fstab 窗的世界:设备已挂载、fstab 无条目、台账 PENDING)。
func seedPendingMountRecord(t *testing.T, asm *Assembly) storage.MountRecord {
	t.Helper()
	rec, err := storage.RecordMount(context.Background(), asm.db, storage.RecordMountSpec{
		SpaceID: "spc-boot", Device: "/dev/sdb1", MountPoint: "/srv/spaces/tank", FSType: "ext4",
	})
	if err != nil {
		t.Fatalf("seed pending mount record: %v", err)
	}
	return rec
}

// TestStartDrivesFstabBootReconcile 钉接线:Manager 在场的装配 Start 驱动
// boot 对账——PENDING 意图收口到 APPLIED,链路携带挂载点 ensure(目录/
// 属主自愈)与 fstab.add(持久化补落)。
func TestStartDrivesFstabBootReconcile(t *testing.T) {
	stub := &bootStubManager{t: t}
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
	rec := seedPendingMountRecord(t, asm)

	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	if err := asm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}

	got, err := storage.GetMountRecord(context.Background(), asm.db, rec.UID)
	if err != nil {
		t.Fatal(err)
	}
	if got.State != storage.MountStateApplied {
		t.Fatalf("record = %s, want APPLIED (the boot reconcile must close the pending intent)", got.State)
	}
	stub.mu.Lock()
	ensures, fstabAdd := stub.ensures, stub.fstabAdd
	stub.mu.Unlock()
	if ensures != 1 || fstabAdd != 1 {
		t.Fatalf("ensure=%d fstab.add=%d, want 1/1 (the settle retry carries the mountpoint and persistence halves)", ensures, fstabAdd)
	}
}

// TestStartQuietBootWithoutPendingIntents 钉安静 boot:台账零 PENDING 行
// 时 boot 对账零宿主腿呼叫——无事发生不以呼叫冒充事实。
func TestStartQuietBootWithoutPendingIntents(t *testing.T) {
	stub := &bootStubManager{t: t}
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
		if call == "mount/table" || call == "mount:mountpoint.ensure" || call == "mount:fstab.add" {
			t.Fatalf("a quiet boot dispatched %q; the reconcile must enumerate first and stay silent on zero pending rows", call)
		}
	}
}
