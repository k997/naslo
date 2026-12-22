package mergerfs

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"testing"

	storage "naslo/internal/domain/storage"
)

func golden(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	return string(raw)
}

type staticReader struct{ raw string }

func (s staticReader) ReadMountTable(ctx context.Context) (string, error) { return s.raw, nil }

type staticXattr struct{ kvs []ConfigKV }

func (s staticXattr) ListXattrs(ctx context.Context, mountPoint string) ([]ConfigKV, error) {
	return s.kvs, nil
}

// parseGetfattrGolden 把 getfattr -d -m - 的文本渲染解析回键值对
// (金样本来自 2026-10-06 真实挂载;BuildConfig 的输入由此与生产同形)。
func parseGetfattrGolden(t *testing.T, raw string) []ConfigKV {
	t.Helper()
	var out []ConfigKV
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if !strings.HasPrefix(line, "user.mergerfs.") {
			continue
		}
		k, v, ok := strings.Cut(line, "=")
		if !ok {
			t.Fatalf("golden line is not key=value: %q", line)
		}
		out = append(out, ConfigKV{Key: k, Value: strings.Trim(v, "\"")})
	}
	if len(out) == 0 {
		t.Fatal("golden carried no config keys")
	}
	return out
}

func TestScanMountinfoDefaultSourceIsInternalID(t *testing.T) {
	entries := ScanMountinfo(golden(t, "mergerfs-mountinfo-default.golden"))
	if len(entries) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
	e := entries[0]
	if e.MountPoint != "/mnt/m" || e.Source != "0:1" {
		t.Fatalf("entry = %+v (default source must be the internal id, never branch paths)", e)
	}
}

func TestScanMountinfoFnameSource(t *testing.T) {
	entries := ScanMountinfo(golden(t, "mergerfs-mountinfo-fsname.golden"))
	if len(entries) != 1 || entries[0].Source != "mergerfsdemo" {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestScanMountinfoIgnoresOtherFSTypes(t *testing.T) {
	raw := "36 35 98:0 /mnt1 /mnt2 rw,noatime master:1 - ext3 /dev/root rw,errors=continue\n" +
		golden(t, "mergerfs-mountinfo-default.golden")
	entries := ScanMountinfo(raw)
	if len(entries) != 1 {
		t.Fatalf("entries = %+v", entries)
	}
}

func TestObserveConfigFromRealGolden(t *testing.T) {
	kvs := parseGetfattrGolden(t, golden(t, "mergerfs-xattr.golden"))
	cfg, err := BuildConfig(kvs)
	if err != nil {
		t.Fatalf("BuildConfig: %v", err)
	}
	if cfg.BranchesRaw != "/b0=RW:/b1=RW" || cfg.Srcmounts != "/b0:/b1" {
		t.Fatalf("branches = %q srcmounts = %q", cfg.BranchesRaw, cfg.Srcmounts)
	}
	if cfg.MinFreeSpaceBytes != 17179869184 {
		t.Fatalf("minfreespace = %d", cfg.MinFreeSpaceBytes)
	}
	if cfg.FSName != "0:1" || cfg.Version != "unknown" || cfg.MountPath != "/mnt/m" {
		t.Fatalf("identity = %+v (fsname explains the mountinfo source; version self-report is unreliable)", cfg)
	}
	if cfg.PID <= 0 {
		t.Fatalf("pid = %d", cfg.PID)
	}
	// 分支折叠(带 RW 模式逐字)。
	bs := cfg.Branches()
	if len(bs) != 2 || bs[0].Path != "/b0" || bs[0].Mode != "RW" || bs[1].Path != "/b1" || bs[1].Mode != "RW" {
		t.Fatalf("branches = %+v", bs)
	}
	// Extra 键确定序透传。
	if len(cfg.Extra) == 0 {
		t.Fatal("unlisted keys must pass through")
	}
	for i := 1; i < len(cfg.Extra); i++ {
		if cfg.Extra[i-1].Key > cfg.Extra[i].Key {
			t.Fatalf("extra keys not sorted: %+v", cfg.Extra)
		}
	}
}

func TestObserveConfigTypedOnReadFailure(t *testing.T) {
	r := failingXattr{}
	if _, err := ObserveConfig(context.Background(), r, "/mnt/m"); err == nil {
		t.Fatal("xattr read failure must fail closed, never fold into 'no config'")
	}
}

type failingXattr struct{}

func (failingXattr) ListXattrs(ctx context.Context, mountPoint string) ([]ConfigKV, error) {
	return nil, errors.New("EIO")
}

func TestPlannerCapacityOnlyNoCapacityPromise(t *testing.T) {
	var p Planner
	got := p.Plans(storage.GoalCapacityFirst, members(500, 300))
	if len(got) != 1 || got[0].Layout != storage.LayoutMergerfsAgg {
		t.Fatalf("aggregate = %+v", got)
	}
	if got[0].UsableBytes != 0 {
		t.Fatalf("plan face must not promise capacity bytes before branches are chosen: %+v", got[0])
	}
	var noRedundancy bool
	for _, r := range got[0].Risks {
		if r == storage.RiskNoRedundancy {
			noRedundancy = true
		}
	}
	if !noRedundancy {
		t.Fatalf("mergerfs must carry NO_REDUNDANCY: %+v", got[0].Risks)
	}
	for _, goal := range []storage.CreationGoal{storage.GoalSingleProtection, storage.GoalDualProtection} {
		if got := p.Plans(goal, members(500, 500)); got != nil {
			t.Fatalf("%s: mergerfs has no redundancy semantics: %+v", goal, got)
		}
	}
}

func members(sizes ...int64) []storage.PlanMember {
	out := make([]storage.PlanMember, 0, len(sizes))
	for i, s := range sizes {
		out = append(out, storage.PlanMember{MajorMinor: fmt.Sprintf("8:%d", i), SizeBytes: s})
	}
	return out
}

func TestMountObserverReaderMissing(t *testing.T) {
	if _, err := NewMountObserver(nil); err == nil {
		t.Fatal("nil reader must be a construction error")
	}
}

// TestScanMountinfoSkipsTruncatedMergerfsLine 钉 naslo-xmror:以 source
// 字段收尾(无 super-options)的 fuse.mergerfs 行是观察噪声——跳过,不再
// 越界 panic(修复前:index out of range,独立程序复现)。
func TestScanMountinfoSkipsTruncatedMergerfsLine(t *testing.T) {
	raw := "36 35 0:42 / /srv/pool fuse.mergerfs rw,relatime 0 0 - fuse.mergerfs /mnt/a:/mnt/b\n"
	entries := ScanMountinfo(raw)
	if len(entries) != 1 {
		t.Fatalf("entries = %+v, want the well-formed line kept", entries)
	}
	if entries[0].Options != "" {
		t.Fatalf("truncated line leaked options: %+v", entries[0])
	}
	if entries[0].MountPoint != "/srv/pool" || entries[0].Source != "/mnt/a:/mnt/b" {
		t.Fatalf("entry = %+v", entries[0])
	}
}
