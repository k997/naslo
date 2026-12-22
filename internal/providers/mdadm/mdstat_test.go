package mdadm

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"
)

// golden 读取 helper(样本逐字来自 2026-10-06 privileged 容器 root 腿,
// 见 doc.go 钉死记录)。
func golden(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	return string(raw)
}

func TestParseMDStatRaid1Healthy(t *testing.T) {
	obs := ParseMDStat(golden(t, "mdstat-raid1-healthy.txt"))
	if len(obs.Arrays) != 1 {
		t.Fatalf("arrays = %d, want 1", len(obs.Arrays))
	}
	a := obs.Arrays[0]
	if a.Device != "md1" || !a.Active || a.Level != "raid1" {
		t.Fatalf("header = %+v", a)
	}
	if a.Metadata != "1.2" || a.Blocks != 523264 {
		t.Fatalf("stat line = meta %q blocks %d", a.Metadata, a.Blocks)
	}
	if a.HealthTotal != 2 || a.HealthInSync != 2 || a.HealthBits != "UU" {
		t.Fatalf("health = [%d/%d] %q", a.HealthInSync, a.HealthTotal, a.HealthBits)
	}
	if len(a.Members) != 2 || a.Members[0].Device != "loop1" || a.Members[0].Index != 1 {
		t.Fatalf("members = %+v", a.Members)
	}
	if a.Sync == nil || a.Sync.Action != "resync" || a.Sync.Percent != 38.4 {
		t.Fatalf("sync = %+v", a.Sync)
	}
}

func TestParseMDStatRaid1Degraded(t *testing.T) {
	obs := ParseMDStat(golden(t, "mdstat-raid1-degraded.txt"))
	a := obs.Arrays[0]
	if a.HealthTotal != 2 || a.HealthInSync != 1 || a.HealthBits != "U_" {
		t.Fatalf("degraded health = total %d inSync %d bits %q", a.HealthTotal, a.HealthInSync, a.HealthBits)
	}
	var faulty *MDMember
	for i := range a.Members {
		if a.Members[i].Faulty {
			faulty = &a.Members[i]
		}
	}
	if faulty == nil || faulty.Device != "loop1" {
		t.Fatalf("faulty member not parsed: %+v", a.Members)
	}
	if a.Sync != nil {
		t.Fatalf("degraded array must not carry a sync line: %+v", a.Sync)
	}
}

func TestParseMDStatRaid0(t *testing.T) {
	obs := ParseMDStat(golden(t, "mdstat-raid0.txt"))
	var raid0 *MDArray
	for i := range obs.Arrays {
		if obs.Arrays[i].Level == "raid0" {
			raid0 = &obs.Arrays[i]
		}
	}
	if raid0 == nil {
		t.Fatalf("raid0 not parsed: %+v", obs.Arrays)
	}
	if raid0.Blocks != 1044480 || raid0.Chunk != "512k" {
		t.Fatalf("raid0 stat = blocks %d chunk %q", raid0.Blocks, raid0.Chunk)
	}
	if raid0.HealthTotal != -1 || raid0.HealthBits != "" {
		t.Fatalf("raid0 has no health section: [%d/%d] %q", raid0.HealthInSync, raid0.HealthTotal, raid0.HealthBits)
	}
	if len(raid0.Members) != 2 {
		t.Fatalf("raid0 members = %+v", raid0.Members)
	}
}

func TestParseMDStatPersonalitiesAndEmpty(t *testing.T) {
	obs := ParseMDStat("Personalities : [raid0] [raid1] [raid6] \nunused devices: <none>\n")
	if len(obs.Arrays) != 0 {
		t.Fatalf("arrays = %+v", obs.Arrays)
	}
	if len(obs.Personalities) != 3 || obs.Personalities[2] != "raid6" {
		t.Fatalf("personalities = %+v", obs.Personalities)
	}
}

// TestParseMDStatDriftAnswersUnknown 钉 naslo-mcg9:阵列词形的行解不出
// 承诺形状(成员段缺席/token 不可解/未知状态词)时,观察是 UNKNOWN
// (FormatDrift=true)而不是空集——内核格式漂移绝不呈现为「无阵列」。
func TestParseMDStatDriftAnswersUnknown(t *testing.T) {
	cases := []struct {
		name    string
		raw     string
		arrays  int // drift 之下仍可解出的部分阵列数
		members int
	}{
		{"member segment absent", "md2 : active raid1\n", 0, 0},
		{"member tokens unparseable", "md3 : active raid1 floop bloop\n", 0, 0},
		{"partially parseable member segment", "md4 : active raid1 loop0[0] wobbly\n", 1, 1},
		{"unknown state word in the header", "md5 : active frozen raid1 loop0[0]\n", 1, 1},
		// naslo-5tu2:未知括号旗标((J) 等未来内核词形)不得静默剥离——
		// 整 token 是词形漂移证据,token 不可按无旗标成员解析成功。
		{"unknown member bracket flag", "md7 : active raid1 loop1[1](J) loop0[0]\n", 1, 1},
		{"drift after a healthy array", golden(t, "mdstat-raid1-healthy.txt") + "md6 : active raid9\n", 1, 2},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			obs := ParseMDStat(tc.raw)
			if !obs.FormatDrift {
				t.Fatalf("observation must answer UNKNOWN (FormatDrift) for an unparseable array line, got %+v", obs)
			}
			if len(obs.Arrays) != tc.arrays {
				t.Fatalf("arrays = %d, want %d", len(obs.Arrays), tc.arrays)
			}
			if tc.arrays > 0 && len(obs.Arrays[0].Members) != tc.members {
				t.Fatalf("partial members = %d, want %d", len(obs.Arrays[0].Members), tc.members)
			}
		})
	}
	t.Run("non-md colon lines stay noise, not drift", func(t *testing.T) {
		obs := ParseMDStat("something : unparseable\nunused devices: <none>\n")
		if obs.FormatDrift || len(obs.Arrays) != 0 {
			t.Fatalf("a non-md 'X : Y' line must stay noise: %+v", obs)
		}
	})
	t.Run("pinned healthy samples carry no drift", func(t *testing.T) {
		for _, name := range []string{"mdstat-raid1-healthy.txt", "mdstat-raid1-degraded.txt", "mdstat-raid0.txt"} {
			if obs := ParseMDStat(golden(t, name)); obs.FormatDrift {
				t.Fatalf("%s must not read as drifted: %+v", name, obs)
			}
		}
	})
}

func TestObserveAbsentIsFactNotError(t *testing.T) {
	reader := ReaderFunc(func(ctx context.Context) (string, error) {
		return "", fs.ErrNotExist
	})
	obs, err := Observe(context.Background(), reader)
	if err != nil {
		t.Fatalf("absent /proc/mdstat must be an honest fact: %v", err)
	}
	if obs.Available || len(obs.Arrays) != 0 {
		t.Fatalf("absent observation = %+v", obs)
	}
}

func TestObserveReadFailureFailsClosed(t *testing.T) {
	reader := ReaderFunc(func(ctx context.Context) (string, error) {
		return "", errors.New("permission denied")
	})
	_, err := Observe(context.Background(), reader)
	if err == nil {
		t.Fatal("unreadable /proc/mdstat must fail closed, not read as empty")
	}
}

func TestParseDetailRaid1Degraded(t *testing.T) {
	rep, err := ParseMDStatDetail(golden(t, "mdadm-detail-raid1-degraded.txt"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if rep.Device != "/dev/md1" || rep.Version != "1.2" || rep.Level != "raid1" {
		t.Fatalf("head = %+v", rep)
	}
	if rep.ArraySizeBlocks != 523264 || rep.RaidDevices != 2 || rep.TotalDevices != 2 {
		t.Fatalf("sizes = %+v", rep)
	}
	if rep.ActiveDevices != 1 || rep.WorkingDevices != 1 || rep.FailedDevices != 1 || rep.SpareDevices != 0 {
		t.Fatalf("device counts = %+v", rep)
	}
	if len(rep.State) != 2 || rep.State[0] != "clean" || rep.State[1] != "degraded" {
		t.Fatalf("state = %+v", rep.State)
	}
	if rep.ConsistencyPolicy != "resync" {
		t.Fatalf("consistency = %q", rep.ConsistencyPolicy)
	}
	if rep.Name != "5fb6525d01da:1" || rep.UUID != "4da886f9:7b153b10:161612e9:d8c0f6eb" || rep.Events != 11 {
		t.Fatalf("identity = name %q uuid %q events %d", rep.Name, rep.UUID, rep.Events)
	}
	if len(rep.Members) != 3 {
		t.Fatalf("members = %+v", rep.Members)
	}
	active, removed, faulty := rep.Members[0], rep.Members[1], rep.Members[2]
	if active.Number != 0 || active.MajorMinor != "7:0" || active.RaidDevice != 0 ||
		active.State != "active sync" || active.Device != "/dev/loop0" {
		t.Fatalf("active member = %+v", active)
	}
	if removed.Number != -1 || removed.RaidDevice != 1 || removed.State != "removed" || removed.Device != "" {
		t.Fatalf("removed member = %+v", removed)
	}
	if faulty.Number != 1 || faulty.MajorMinor != "7:1" || faulty.RaidDevice != -1 ||
		faulty.State != "faulty" || faulty.Device != "/dev/loop1" {
		t.Fatalf("faulty member = %+v", faulty)
	}
}

func TestParseDetailRaid0(t *testing.T) {
	rep, err := ParseMDStatDetail(golden(t, "mdadm-detail-raid0.txt"))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	if rep.Level != "raid0" || rep.ArraySizeBlocks != 1044480 {
		t.Fatalf("head = %+v", rep)
	}
	if rep.Chunk != "512K" || rep.Layout != "original" || rep.ConsistencyPolicy != "none" {
		t.Fatalf("layout = chunk %q layout %q policy %q", rep.Chunk, rep.Layout, rep.ConsistencyPolicy)
	}
	if rep.UUID != "988a3fbc:cbd78d2a:01d9062d:7afd8167" {
		t.Fatalf("uuid = %q", rep.UUID)
	}
	if len(rep.Members) != 2 || rep.Members[0].State != "active sync" {
		t.Fatalf("members = %+v", rep.Members)
	}
}

func TestParseDetailRejectsGarbage(t *testing.T) {
	if _, err := ParseMDStatDetail("mdadm: must be super-user to perform this action\n"); err == nil {
		t.Fatal("non-root refusal text must not parse as a detail report")
	}
}
