package helper

// initsys_test.go — init 探测钉测：目录判词优先级、PID1 comm 兜底词表、
// 无歧义词形之外一律 unknown（不默认 systemd）。判词实机依据见 initsys.go
// 注（2026-10-08 Alpine 3.22.6 / Void 逐字采：/run/openrc、
// /run/runit/runsvdir 在场；comm=init（Alpine，歧义不映射）、runit（Void））。

import (
	"os"
	"testing"
)

// probeWith 返回按 paths 在场与否的 canned 世界。
func probeWith(dirs map[string]bool, comm string, commErr error) FSProbe {
	return FSProbe{
		DirExists: func(path string) bool { return dirs[path] },
		ReadFile: func(string) ([]byte, error) {
			if commErr != nil {
				return nil, commErr
			}
			return []byte(comm), nil
		},
	}
}

func TestDetectInitDirs(t *testing.T) {
	cases := []struct {
		name string
		dirs map[string]bool
		want InitKind
	}{
		{"systemd", map[string]bool{"/run/systemd/system": true}, InitSystemd},
		{"openrc", map[string]bool{"/run/openrc": true}, InitOpenRC},
		{"runit", map[string]bool{"/run/runit/runsvdir": true}, InitRunit},
		// 优先级：systemd 判词在场压倒其余（防御并存的运行时痕迹）。
		{"systemd-wins", map[string]bool{
			"/run/systemd/system": true, "/run/openrc": true, "/run/runit/runsvdir": true,
		}, InitSystemd},
		{"none", map[string]bool{}, InitUnknown},
	}
	for _, tc := range cases {
		p := probeWith(tc.dirs, "", nil)
		if got := DetectInit(p); got != tc.want {
			t.Fatalf("%s: DetectInit = %q, want %q", tc.name, got, tc.want)
		}
	}
}

func TestDetectInitCommFallback(t *testing.T) {
	// 目录判词全部缺席时 comm 兜底；只认无歧义词形。
	cases := []struct {
		comm string
		want InitKind
	}{
		{"runit\n", InitRunit},
		{"runit-init\n", InitRunit},
		{"openrc-init\n", InitOpenRC},
		{"systemd\n", InitSystemd},
		// Alpine 实测 comm="init"（inittab 形态）——歧义，不映射。
		{"init\n", InitUnknown},
		{"bash\n", InitUnknown},
	}
	for _, tc := range cases {
		p := probeWith(map[string]bool{}, tc.comm, nil)
		if got := DetectInit(p); got != tc.want {
			t.Fatalf("comm %q: DetectInit = %q, want %q", tc.comm, got, tc.want)
		}
	}
	// comm 不可读（非 Linux 形态等）：unknown，不 panic。
	p := probeWith(map[string]bool{}, "", os.ErrNotExist)
	if got := DetectInit(p); got != InitUnknown {
		t.Fatalf("unreadable comm: DetectInit = %q, want unknown", got)
	}
}
