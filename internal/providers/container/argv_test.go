package container

import (
	"strings"
	"testing"

	"naslo/internal/executil"
)

// The builder/policy dual-pin: every builder's canonical output passes its
// class's pinned argv whitelist, and every mutation shape the engine-facing
// vocabulary must refuse is refused BEFORE the child exists. (restic 互钉
// 家族同款;builder 输出即 policy 输入,构造与白名单永不漂移。)

const (
	testFile    = "/srv/apps/alpha/docker-compose.yml"
	testProject = "nas-0123456789abcdef"
	testService = "api.v2"
	testTail    = 100
)

type argvCase struct {
	class string
	argv  []string
}

func canonicalArgvs() []argvCase {
	return []argvCase{
		{ClassVersion, VersionArgs()},
		{ClassComposeUp, UpArgs(testFile, testProject)},
		{ClassComposeDown, DownArgs(testFile, testProject)},
		{ClassComposePull, PullArgs(testFile, testProject)},
		{ClassComposePs, PsArgs(testFile, testProject)},
		{ClassComposeLogs, LogsArgs(testFile, testProject, testService, testTail)},
		{ClassComposeLogs, LogsArgs(testFile, testProject, "", testTail)},
		{ClassComposeLogs, LogsArgs(testFile, testProject, testService, 1)},
		{ClassComposeLogs, LogsArgs(testFile, testProject, testService, 10000)},
		{ClassInspectHealth, InspectHealthArgs(testProject + "-api-1")},
		{ClassInspectHealth, InspectHealthArgs(testProject + "-web_2-12")},
		{ClassContainerPs, ContainerPsArgs()},
		{ClassVolumeList, VolumeListArgs(testProject)},
	}
}

// requireClasses resolves every class the tables drive; on a host without
// docker the classes are unregistered (init registered nothing) and the
// shape tables skip with a recorded reason (验收门控:CI 无 docker → skip).
func requireClasses(t *testing.T, names ...string) map[string]executil.Class {
	t.Helper()
	out := make(map[string]executil.Class, len(names))
	for _, n := range names {
		c, ok := executil.Lookup(n)
		if !ok {
			t.Skipf("command class %s not registered (docker binary absent on this host)", n)
		}
		out[n] = c
	}
	return out
}

func TestBuildersPassOwnPolicy(t *testing.T) {
	classes := requireClasses(t, ClassVersion, ClassComposeUp, ClassComposeDown,
		ClassComposePull, ClassComposePs, ClassComposeLogs, ClassInspectHealth, ClassContainerPs,
		ClassVolumeList)
	for _, c := range canonicalArgvs() {
		if err := classes[c.class].Args(c.argv); err != nil {
			t.Errorf("class %s: canonical argv %q rejected: %v", c.class, strings.Join(c.argv, " "), err)
		}
	}
}

// Mutation table: values outside the pinned grammar are refused pre-spawn.
func TestArgvMutationsRefused(t *testing.T) {
	long := make([]byte, 4097)
	for i := range long {
		long[i] = 'a'
	}
	cases := []argvCase{
		// compose classes: global prefix shape
		{ClassComposeUp, []string{"up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", testFile, "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", "relative/docker-compose.yml", "-p", testProject, "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", "-o", "-p", testProject, "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", testFile + "\x00", "-p", testProject, "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", string(long), "-p", testProject, "up", "-d", "--pull", "missing"}},
		// project values outside the naming derivation are refused (内部
		// ID 字母表进不了引擎命名空间)
		{ClassComposeUp, []string{"-f", testFile, "-p", "MyProject", "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", "nas-0123456789abcde", "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", "nas-0123456789abcdef0", "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", "nas-0123456789abcdeg", "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", testProject + " ", "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", "-leadingdash", "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", "has.dot", "up", "-d", "--pull", "missing"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", "has,comma", "up", "-d", "--pull", "missing"}},
		// verb tail mutations: flag smuggling and trailing extras
		{ClassComposeUp, []string{"-f", testFile, "-p", testProject, "up", "-d"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", testProject, "up", "-d", "--pull", "always"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", testProject, "up", "-d", "--pull", "missing", "--privileged"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", testProject, "up", "-d", "--pull", "missing", ";rm -rf /"}},
		{ClassComposeUp, []string{"-f", testFile, "-p", testProject, "up", "-d", "--pull", "missing", strings.Repeat("x", 4097)}},
		{ClassComposeDown, []string{"-f", testFile, "-p", testProject, "down", "-v"}},
		{ClassComposeDown, []string{"-f", testFile, "-p", testProject, "down", "--rmi", "all"}},
		{ClassComposePs, []string{"-f", testFile, "-p", testProject, "ps", "--format", "table"}},
		{ClassComposePs, []string{"-f", testFile, "-p", testProject, "ps", "-a"}},
		{ClassComposePs, []string{"-f", testFile, "-p", testProject, "ps", "-a", "--format", "json", "--extra"}},
		// logs: tail grammar (0, oversized, non-numeric) + service grammar
		{ClassComposeLogs, []string{"-f", testFile, "-p", testProject, "logs", "--no-color", "--tail", "0", testService}},
		{ClassComposeLogs, []string{"-f", testFile, "-p", testProject, "logs", "--no-color", "--tail", "10001", testService}},
		{ClassComposeLogs, []string{"-f", testFile, "-p", testProject, "logs", "--no-color", "--tail", "1e3", testService}},
		{ClassComposeLogs, []string{"-f", testFile, "-p", testProject, "logs", "--no-color", "--tail", "-f", testService}},
		{ClassComposeLogs, []string{"-f", testFile, "-p", testProject, "logs", "--no-color", "--tail", "100", "UPPER"}},
		{ClassComposeLogs, []string{"-f", testFile, "-p", testProject, "logs", "--no-color", "--tail", "100", "api;rm"}},
		{ClassComposeLogs, []string{"-f", testFile, "-p", testProject, "logs", "--no-color", "--tail", "100", testService, "extra"}},
		{ClassComposeLogs, []string{"-f", testFile, "-p", testProject, "logs", "--no-color", "--tail", "0100", testService}},
		// inspect: name must ride the derived naming scheme
		{ClassInspectHealth, []string{"inspect", "--format", "{{json .State.Health}}", "arbitrary-name"}},
		{ClassInspectHealth, []string{"inspect", "--format", "{{json .State.Health}}", "nas-ZZZZ456789abcdef-api-1"}},
		{ClassInspectHealth, []string{"inspect", "--format", "{{json .State.Health}}", testProject + "-api"}},
		{ClassInspectHealth, []string{"inspect", "--format", "{{json .State.Health}}", testProject + "-API-2"}},
		{ClassInspectHealth, []string{"inspect", "--format", "{{json .State.Health}}", testProject + "-api-1", "--format", "json"}},
		{ClassInspectHealth, []string{"inspect", "--format", "{{json .State}}", testProject + "-api-1"}},
		{ClassInspectHealth, []string{"inspect", "--format", "{{json .State.Health}}", testProject + "-API-1"}},
		{ClassVersion, []string{"version"}},
		{ClassVersion, []string{"version", "--format", "{{.Server.Version}}", "--api"}},
		// volume ls: the listing is pinned to the derived-project label
		// filter — arbitrary projects, other filters and volume SUBCOMMANDS
		// (rm/prune,破坏性) never reach spawn.
		{ClassVolumeList, []string{"volume", "ls", "--format", "json"}},
		{ClassVolumeList, []string{"volume", "ls", "--format", "json", "--filter", "label=com.docker.compose.project=" + testProject, "extra"}},
		{ClassVolumeList, []string{"volume", "ls", "--format", "json", "--filter", "name=" + testProject + "_db"}},
		{ClassVolumeList, []string{"volume", "ls", "--format", "json", "--filter", "label=com.docker.compose.project=MyProject"}},
		{ClassVolumeList, []string{"volume", "rm", testProject + "_db"}},
		{ClassVolumeList, []string{"volume", "prune", "-f"}},
		{ClassVolumeList, []string{"volume", "inspect", testProject + "_db"}},
	}
	classes := requireClasses(t, ClassVersion, ClassComposeUp, ClassComposeDown,
		ClassComposePs, ClassComposeLogs, ClassInspectHealth, ClassVolumeList)
	for _, c := range cases {
		if err := classes[c.class].Args(c.argv); err == nil {
			t.Errorf("class %s: mutation %q accepted, want refusal",
				c.class, strings.Join(c.argv, " "))
		}
	}
}

// The env whitelist: DOCKER_HOST is the only key the compose classes
// carry (PATH/HOME are executil's baked-in base — registering them per
// class is a panic, so they must be ABSENT from EnvKeys).
func TestEnvWhitelist(t *testing.T) {
	classes := requireClasses(t, ClassComposeUp, ClassComposePs, ClassInspectHealth)
	for _, name := range []string{ClassComposeUp, ClassComposePs, ClassInspectHealth} {
		c := classes[name]
		if !envKeyAllowed(c, envDockerHost) {
			t.Errorf("env key %s should be whitelisted for %s", envDockerHost, c.Name)
		}
		for _, key := range []string{"PATH", "HOME", "DOCKER_API_KEY", "AWS_SECRET", "NX_TOKEN", "TZ"} {
			if envKeyAllowed(c, key) {
				t.Errorf("env key %s must NOT be a class extension of %s", key, c.Name)
			}
		}
	}
}

func envKeyAllowed(c executil.Class, key string) bool {
	for _, k := range c.EnvKeys {
		if k == key {
			return true
		}
	}
	return false
}

// TestRegisterClassesRefusesBinMismatch: the same class names under a
// DIFFERENT bin must panic, not silently keep the old registration
// (restic's naslo-d1a 项9 guard, same posture here): init()'s PATH
// resolution and an assembly-side explicit registration coexist, and a
// silent carry-over would leave it unknowable which binary the registry
// actually pins. The refusal is a panic because the callers are
// init()/TestMain where an error return cannot surface.
func TestRegisterClassesRefusesBinMismatch(t *testing.T) {
	if dockerBin == "" {
		t.Skip("docker binary not available")
	}
	// Idempotent half: re-registering the SAME bin is a no-op.
	RegisterClasses(dockerBin)
	defer func() {
		if recover() == nil {
			t.Fatal("RegisterClasses with the same class names and a different bin must panic, not silently keep the old registration")
		}
	}()
	RegisterClasses("/naslo-docker-mismatch-probe")
}
