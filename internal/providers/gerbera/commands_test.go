package gerbera

// 命令类 argv 构造与白名单互钉的钉测(naslo-lim.7;container argv_test.go
// 同款纪律:构造器产出的形状必须过白名单,白名单外的形状必须被拒)。

import (
	"strings"
	"testing"
)

func TestContainerNameDerivation(t *testing.T) {
	name, err := ContainerName(testUID)
	if err != nil {
		t.Fatalf("container name: %v", err)
	}
	if name != "naslo-gerbera-"+testUID {
		t.Fatalf("container name = %q, want the uid derivation", name)
	}
	// 派生形状必须过白名单核(deploy/stop/state 同一核)。
	if !containerNameRe.MatchString(name) {
		t.Fatalf("the derived name must match the pinned shape, got %q", name)
	}
	if _, err := ContainerName("pin-wrong"); err == nil {
		t.Fatal("a non-minted uid must be refused")
	}
}

func TestDeployArgsPolicyMutualPin(t *testing.T) {
	in := testInput()
	name, _ := ContainerName(in.InstanceUID)
	args, err := DeployArgs(name, in, "/srv/state/gerbera/config/config.xml", "/srv/state/gerbera/data")
	if err != nil {
		t.Fatalf("deploy args: %v", err)
	}
	if err := deployArgsPolicy(args); err != nil {
		t.Fatalf("the builder's own argv must pass the policy: %v\nargv: %q", err, args)
	}
	want := []string{
		"run", "-d", "--name", name, "--network", "host",
		"-v", "/srv/state/gerbera/config/config.xml:" + ContainerConfigPath + ":ro",
		"-v", "/srv/state/gerbera/data:" + ContainerHome,
		"-e", "IMAGE_PORT=49494",
		"-v", "/srv/media/music:" + ContainerSourceRoot + "/music:ro",
		"-v", "/srv/media/photos:" + ContainerSourceRoot + "/photos:ro",
		in.Image,
	}
	if len(args) != len(want) {
		t.Fatalf("argv drifted:\n got %q\nwant %q", args, want)
	}
	for i := range want {
		if args[i] != want[i] {
			t.Fatalf("argv[%d] drifted: got %q want %q\nfull: %q", i, args[i], want[i], args)
		}
	}
	// 内容源挂载恒 ro(内容源引用的 ro 按构造成立)。
	for _, a := range args {
		if strings.HasPrefix(a, "/srv/media/") && !strings.HasSuffix(a, ":ro") {
			t.Fatalf("every content source must mount read-only, got %q", a)
		}
	}
}

func TestDeployArgsPolicyRefusals(t *testing.T) {
	in := testInput()
	name, _ := ContainerName(in.InstanceUID)
	good, _ := DeployArgs(name, in, "/srv/c/config.xml", "/srv/d")

	cases := []struct {
		name   string
		mutate func(args []string) []string
	}{
		{"bridge network", func(a []string) []string {
			out := append([]string{}, a...)
			for i := range out {
				if out[i] == "host" {
					out[i] = "bridge"
				}
			}
			return out
		}},
		{"rw source mount", func(a []string) []string {
			out := append([]string{}, a...)
			for i := range out {
				if strings.HasSuffix(out[i], ":/naslo/music:ro") {
					out[i] = strings.TrimSuffix(out[i], ":ro")
				}
			}
			return out
		}},
		{"floating image", func(a []string) []string {
			out := append([]string{}, a...)
			out[len(out)-1] = "gerbera/gerbera:latest"
			return out
		}},
		{"missing source mounts", func(a []string) []string {
			var out []string
			for i := 0; i < len(a); i++ {
				if strings.Contains(a[i], ":/naslo/") {
					i++ // 跳过挂载对
					continue
				}
				out = append(out, a[i])
			}
			return out
		}},
		{"wrong port env", func(a []string) []string {
			out := append([]string{}, a...)
			for i := range out {
				if out[i] == "IMAGE_PORT=49494" {
					out[i] = "IMAGE_PORT=80"
				}
			}
			return out
		}},
		{"foreign container name", func(a []string) []string {
			out := append([]string{}, a...)
			out[3] = "evil-gerbera"
			return out
		}},
		{"trailing junk", func(a []string) []string {
			return append(append([]string{}, a...), "--privileged")
		}},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if err := deployArgsPolicy(tc.mutate(good)); err == nil {
				t.Fatal("the mutated argv must be refused pre-spawn")
			}
		})
	}
	// 构造面对越形输入的自拒(与白名单同判定)。
	if _, err := DeployArgs("evil", in, "/srv/c/config.xml", "/srv/d"); err == nil {
		t.Fatal("a foreign name must be refused by the builder")
	}
	bad := in
	bad.Sources = []Source{{FolderUID: "sf-x", Name: "Bad_Name", HostPath: "/srv/m"}}
	if _, err := DeployArgs(name, bad, "/srv/c/config.xml", "/srv/d"); err == nil {
		t.Fatal("an out-of-alphabet mount name must be refused by the builder")
	}
}

func TestStopStateArgsPolicies(t *testing.T) {
	name, _ := ContainerName(testUID)
	stop, err := StopArgs(name)
	if err != nil || stopArgsPolicy(stop) != nil {
		t.Fatalf("stop args must pass their own policy: %v %v", stop, err)
	}
	state, err := StateArgs(name)
	if err != nil || stateArgsPolicy(state) != nil {
		t.Fatalf("state args must pass their own policy: %v %v", state, err)
	}
	if err := stopArgsPolicy([]string{"rm", "-f", "evil"}); err == nil {
		t.Fatal("a foreign name must be refused pre-spawn")
	}
	if err := stateArgsPolicy([]string{"inspect", "--format", "{{json .State}}", "evil"}); err == nil {
		t.Fatal("a foreign name must be refused pre-spawn")
	}
}
