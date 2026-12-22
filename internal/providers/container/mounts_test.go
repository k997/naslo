package container

// mounts_test.go — 真实挂载读回腿的方言与策略钉测(naslo-0g55d):解析面
// 只认实机采证字节(mounts.go 文件头登记,2026-11-20 docker 29.2.1),
// 词形外一切落 typed 拒绝(fail-closed);argv builder 与 policy 互钉
// (argv.go 纪律);真机竖切把采证字节复钉在真实引擎上(原则 9)。

import (
	"context"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
)

// TestParseContainerMountsPinnedDialect pins the mount parse face against
// the real-binary shapes (byte-sampled 2026-11-20, docker 29.2.1,
// mounts.go 文件头): one JSON array per container per line in argv order;
// bind rows carry no Name/Driver, volume rows do; typed refusals for
// anything else.
func TestParseContainerMountsPinnedDialect(t *testing.T) {
	// 在案字节:一名容器,一个 ro bind + 一个 named volume(采证原样)。
	one := `[{"Type":"bind","Source":"/tmp","Destination":"/hosttmp","Mode":"ro","RW":false,"Propagation":"rprivate"},` +
		`{"Type":"volume","Name":"nasvoltest1","Source":"/var/lib/docker/volumes/nasvoltest1/_data","Destination":"/nasvol","Driver":"local","Mode":"z","RW":true,"Propagation":""}]` + "\n"
	got, err := parseContainerMounts([]byte(one), []string{"nas-0000000000000000_web-1"})
	if err != nil {
		t.Fatalf("pinned one-name bytes: %v", err)
	}
	if len(got) != 1 || got[0].Container != "nas-0000000000000000_web-1" {
		t.Fatalf("rows = %+v", got)
	}
	if len(got[0].Mounts) != 2 {
		t.Fatalf("mount rows = %d, want 2", len(got[0].Mounts))
	}
	bind, vol := got[0].Mounts[0], got[0].Mounts[1]
	if bind.Type != "bind" || bind.Source != "/tmp" || bind.Destination != "/hosttmp" ||
		bind.Mode != "ro" || bind.RW || bind.Propagation != "rprivate" || bind.Name != "" {
		t.Fatalf("bind row = %+v", bind)
	}
	if vol.Type != "volume" || vol.Name != "nasvoltest1" ||
		vol.Source != "/var/lib/docker/volumes/nasvoltest1/_data" ||
		vol.Destination != "/nasvol" || vol.Driver != "local" || !vol.RW {
		t.Fatalf("volume row = %+v", vol)
	}

	// 两名逐行数组(argv 序;采证原样:同 bind 源两个挂载点)。
	two := `[{"Type":"bind","Source":"/tmp","Destination":"/a","Mode":"ro","RW":false,"Propagation":"rprivate"}]` + "\n" +
		`[{"Type":"bind","Source":"/tmp","Destination":"/b","Mode":"","RW":true,"Propagation":"rprivate"}]` + "\n"
	got, err = parseContainerMounts([]byte(two), []string{"nas-0000000000000000_web-1", "nas-0000000000000000_db-1"})
	if err != nil || len(got) != 2 {
		t.Fatalf("two-name rows = %+v err=%v", got, err)
	}
	if got[0].Container != "nas-0000000000000000_web-1" || got[1].Container != "nas-0000000000000000_db-1" {
		t.Fatalf("argv-order container names drifted: %+v", got)
	}
	if got[1].Mounts[0].Destination != "/b" || !got[1].Mounts[0].RW {
		t.Fatalf("second container row = %+v", got[1].Mounts[0])
	}

	// 空数组是可证事实:该容器不挂载任何东西,行保留(不是丢行)。
	got, err = parseContainerMounts([]byte("[]\n"), []string{"nas-0000000000000000_web-1"})
	if err != nil || len(got) != 1 || len(got[0].Mounts) != 0 {
		t.Fatalf("empty-array row: got %+v err=%v", got, err)
	}

	refusals := []struct {
		name   string
		stdout string
		names  int
	}{
		{"line count below name count (truncated answer)", "[]\n", 2},
		{"line count above name count", "[]\n[]\n", 1},
		{"empty answer for a name", "", 1},
		{"null line (not this engine's dialect)", "null\n", 1},
		{"object dialect instead of arrays", `{"Type":"bind"}` + "\n", 1},
		{"garbage line", "garbage\n", 1},
		{"row without Type", `[{"Source":"/tmp","Destination":"/a"}]` + "\n", 1},
		{"row without Destination", `[{"Type":"bind","Source":"/tmp"}]` + "\n", 1},
	}
	for _, r := range refusals {
		if _, err := parseContainerMounts([]byte(r.stdout), make([]string, r.names)); err == nil {
			t.Fatalf("%s: the parse face accepted it — must refuse (fail-closed)", r.name)
		}
	}
}

// TestContainerMountsInspectArgsPolicy pins the builder/policy mutual shape:
// exactly [inspect --format {{json .Mounts}} <name>...], every name inside
// the compose-derived container grammar, at least one name.
func TestContainerMountsInspectArgsPolicy(t *testing.T) {
	policy := containerMountsInspectPolicy()
	args := ContainerMountsInspectArgs([]string{"nas-0000000000000000_web-1", "nas-0000000000000000_db-1"})
	if err := policy(args); err != nil {
		t.Fatalf("pinned builder output refused: %v", err)
	}
	if !strings.HasPrefix(strings.Join(args, " "), "inspect --format {{json .Mounts}} ") {
		t.Fatalf("argv prefix drifted: %q", args)
	}
	for _, bad := range [][]string{
		{"inspect", "--format", "{{json .Mounts}}"},                                                 // no container
		{"inspect", "--format", "{{json .NetworkSettings.Networks}}", "nas-0000000000000000_web-1"}, // wrong template
		{"inspect", "--format", "{{json .Mounts}}", "/etc/passwd"},                                  // name outside grammar
		{"inspect", "--format", "{{json .Mounts}}", "evil;rm -rf"},                                  // argv smuggling
	} {
		if err := policy(bad); err == nil {
			t.Fatalf("policy accepted %q", bad)
		}
	}
}

// TestContainerMountsRealDocker re-pins the sampled dialect on the real
// engine (原则 9,TestVolumeResidualRealDocker 同姿势): a compose project
// with one read-only host bind and one named volume answers a per-container
// listing that carries both rows verbatim — source, destination, mode and
// the RW bit — straight from inspect, never from the compose declaration.
func TestContainerMountsRealDocker(t *testing.T) {
	needVerticalImage(t)
	ctx := context.Background()
	appID := "naslo-mount-observe"
	dir := t.TempDir()
	bindRoot := filepath.Join(dir, "bindsrc")
	if err := os.MkdirAll(bindRoot, 0o755); err != nil {
		t.Fatal(err)
	}
	file := filepath.Join(dir, "docker-compose.yml")
	compose := fmt.Sprintf(`services:
  web:
    image: %s
    command: ["sleep", "600"]
    volumes:
      - %s:/hostbind:ro
      - voldata:/nasvol
volumes:
  voldata:
`, verticalImage, bindRoot)
	if err := os.WriteFile(file, []byte(compose), 0o600); err != nil {
		t.Fatal(err)
	}
	reg := NewMapRegistry()
	if err := reg.Register(Spec{AppID: appID, ComposeFile: file}); err != nil {
		t.Fatal(err)
	}
	p := verticalProvider(t, reg, realRun)
	t.Cleanup(func() {
		out, err := exec.Command(dockerBin, "volume", "rm", "-f",
			ProjectName(appID)+"_voldata").CombinedOutput()
		if err != nil {
			t.Logf("cleanup volume rm: %v (%s)", err, out)
		}
	})

	if _, err := p.Up(ctx, appID); err != nil {
		t.Fatalf("up: %v", err)
	}
	if _, err := p.Down(ctx, appID); err != nil {
		t.Fatalf("down: %v", err)
	}
	// down 后容器缺席:挂载观察是可证空集(诚实事实),不是错误。
	empty, err := p.ContainerMounts(ctx, appID)
	if err != nil || !empty.Known || len(empty.Observed) != 0 {
		t.Fatalf("ContainerMounts with no containers = known:%t rows:%d err=%v, want the proven-empty listing", empty.Known, len(empty.Observed), err)
	}

	if _, err := p.Up(ctx, appID); err != nil {
		t.Fatalf("second up: %v", err)
	}
	t.Cleanup(func() {
		if _, derr := p.Down(ctx, appID); derr != nil {
			t.Logf("cleanup down: %v", derr)
		}
	})
	got, err := p.ContainerMounts(ctx, appID)
	if err != nil || !got.Known {
		t.Fatalf("ContainerMounts on the live project: known:%t err=%v", got.Known, err)
	}
	if len(got.Observed) != 1 || got.Observed[0].Container == "" {
		t.Fatalf("observations = %+v, want one container row", got.Observed)
	}
	rows := got.Observed[0].Mounts
	if len(rows) != 2 {
		t.Fatalf("mount rows = %d, want the bind + the named volume", len(rows))
	}
	var bind, vol *MountListing
	for i := range rows {
		switch rows[i].Type {
		case "bind":
			bind = &rows[i]
		case "volume":
			vol = &rows[i]
		}
	}
	if bind == nil || vol == nil {
		t.Fatalf("rows = %+v, want one bind and one volume", rows)
	}
	if bind.Source != bindRoot || bind.Destination != "/hostbind" || bind.RW {
		t.Fatalf("bind row = %+v (declared ro)", bind)
	}
	if vol.Destination != "/nasvol" || !vol.RW || vol.Name == "" {
		t.Fatalf("volume row = %+v", vol)
	}
}
