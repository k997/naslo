package container

// Typed argv (executil 的白名单姿势,对齐 restic/smb 先例):每个命令类在
// executil 编译期注册表里钉死 spawn 之后的 argv 形态——参数值经纯函数
// 校验,一切越形在子进程存在之前被拒(EXEC_ARGV_REJECTED)。argv 由本文件
// 的 builder 构造,由对应类的 policy 验收;builder/policy 互钉
// (CheckClassShape),构造与白名单永不漂移。
//
// 规范前缀钉死(真实 CLI 钉死的形状,竖切验证):
//
//	compose -f <绝对 compose 文件> -p <nas-<16hex> 派生项目名> <动词> …
//
// 项目名只允许命名派生(naming.go)产出的形状:内部 ID 的字母表永远不会
// 出现在引擎命名空间。

import (
	"fmt"
	"os/exec"
	"regexp"
	"strconv"
	"strings"
	"time"

	"naslo/internal/executil"
)

// Command class names (the registry keys; requests name a class, never a
// binary path).
const (
	// ClassVersion is the engine-eligibility probe (daemon reachable,
	// version readable) — a repository-unbound read-only leg.
	ClassVersion = "docker.version"
	// ClassComposeUp converges one registered project to its declared
	// state, detached (up -d --pull missing).
	ClassComposeUp = "docker.compose.up"
	// ClassComposeDown removes one registered project (idempotent:
	// an already-absent project exits 0).
	ClassComposeDown = "docker.compose.down"
	// ClassComposePull refreshes one project's images from their registries
	// (pull --ignore-buildable) — the first leg of the user-triggered
	// upgrade; the converge leg reuses ClassComposeUp. Buildable services
	// are skipped by the engine (实机采证 2026-10-07,compose 5.0.2 字节级:
	// "built Skipped No image to be pulled",exit 0),so a compose file with
	// build sections upgrades only its pullable services — the honest scope
	// of an image upgrade, never a build trigger.
	ClassComposePull = "docker.compose.pull"
	// ClassComposePs lists one project's services with state — the
	// authoritative read-back the receipts re-settle against.
	ClassComposePs = "docker.compose.ps"
	// ClassComposeLogs reads bounded recent logs of one project.
	ClassComposeLogs = "docker.compose.logs"
	// ClassInspectHealth reads ONE container's health declaration
	// ({{json .State.Health}}) — the honest health source: absent
	// HEALTHCHECK answers JSON null, never a fabricated status.
	ClassInspectHealth = "docker.inspect.health"
	// ClassContainerPs lists EVERY RUNNING container on the engine
	// (engine-wide, project-unbound) — the discovery face's one read leg
	// (naslo-6xx.15: 已运行容器的全量观察;不含 -a,票面范围是"已运行",
	// 已停止容器不是 External 候选)。Running-only 是诚实范围,不是过滤
	// 掩盖:列表缺一个容器 = 该容器此刻没在运行,如实事实。
	ClassContainerPs = "docker.container.ps"
	// ClassVolumeList lists the engine named volumes carrying one derived
	// project's label (naslo-mcod) — the DeleteData settlement read-back:
	// which engine volumes hold the app's data outside data_dir. Read-only;
	// the volume-DELETION class deliberately does not exist (破坏性动作需
	// 产品决策,argv 全类无 docker volume rm)。
	ClassVolumeList = "docker.volume.ls"
	// ClassImageInspectDigest reads one local image's recorded registry
	// digest (naslo-vpve: the cross-version upgrade's pull leg proves the
	// target image is present AT THE PINNED DIGEST when the registry
	// refuses — mirror-denied/offline deployments). Read-only, one image
	// ref; the RepoDigests record is the engine's own fact about what it
	// pulled.
	ClassImageInspectDigest = "docker.image.inspect.digest"
)

// envDockerHost is the ONE credential-free engine-addressing key the classes
// may receive through executil's minimal explicit environment (a non-default
// socket is an assembly fact, wired at 装配; it never rides argv).
const envDockerHost = "DOCKER_HOST"

// --- argv slot machinery (pure, spawn-前可判定) -------------------------

// argvSlot consumes a pinned prefix of the argument vector starting at
// index i and reports the next index; any deviation is a refusal.
type argvSlot func(args []string, i int) (int, error)

func lit(v string) argvSlot {
	return func(args []string, i int) (int, error) {
		if i >= len(args) {
			return i, fmt.Errorf("missing %q", v)
		}
		if args[i] != v {
			return i, fmt.Errorf("expected %q, got %q", v, args[i])
		}
		return i + 1, nil
	}
}

// optLit consumes a literal that may appear zero times.
func optLit(v string) argvSlot {
	return func(args []string, i int) (int, error) {
		if i < len(args) && args[i] == v {
			return i + 1, nil
		}
		return i, nil
	}
}

// absPathArg consumes one absolute filesystem path (the compose file).
// Leading '-' is refused (a value that reads as a flag widens the shape);
// NUL can never cross argv at all, empty is refused, and the 4096-byte
// budget bounds the value. Spaces are legal path bytes and stay one argv
// element.
func absPathArg(what string) argvSlot {
	return func(args []string, i int) (int, error) {
		if i >= len(args) {
			return i, fmt.Errorf("missing %s", what)
		}
		v := args[i]
		switch {
		case v == "":
			return i, fmt.Errorf("%s must be a non-empty absolute path", what)
		case strings.HasPrefix(v, "-"):
			return i, fmt.Errorf("%s must not start with '-' (flag-shaped): %q", what, v)
		case strings.ContainsRune(v, 0):
			return i, fmt.Errorf("%s must not contain NUL", what)
		case !strings.HasPrefix(v, "/"):
			return i, fmt.Errorf("%s must be an absolute path, got %q", what, v)
		case len(v) > 4096:
			return i, fmt.Errorf("%s exceeds the 4096-byte path budget", what)
		}
		return i + 1, nil
	}
}

// regexArg consumes one value matching the pinned grammar.
func regexArg(what string, re *regexp.Regexp) argvSlot {
	return func(args []string, i int) (int, error) {
		if i >= len(args) {
			return i, fmt.Errorf("missing %s", what)
		}
		if !re.MatchString(args[i]) {
			return i, fmt.Errorf("%s %q is outside the pinned grammar %q", what, args[i], re.String())
		}
		return i + 1, nil
	}
}

// Project, service and container-name grammars. The project value admits
// EXACTLY two word shapes (naming.go): the derived name nas-<16hex>, or a
// recorded original project name (naslo-q8s4p taken-over instances — the
// engine's own project grammar, observe.go 锚 label 同一词法). The shape
// layer is only half the pin: the VALUE SOURCE is the provider seam — a
// recorded name reaches argv solely via the registry record
// (Spec.ProjectOverride, provider.go spec), never from a caller.
// Compose names containers/networks <project>-<service>-<n> /
// <project>_<key> under whichever word addresses the project, so the
// container grammar shares the same two-shape prefix.
var (
	projectRe   = regexp.MustCompile(`^(?:nas-[0-9a-f]{16}|[a-z0-9][a-z0-9_-]{0,254})$`)
	serviceRe   = regexp.MustCompile(`^[a-z0-9][a-z0-9._-]{0,63}$`)
	containerRe = regexp.MustCompile(`^(?:nas-[0-9a-f]{16}|[a-z0-9][a-z0-9_-]{0,254})-[a-z0-9][a-z0-9._-]{0,63}-[0-9]+$`)
	// tailRe bounds the log tail 1..10000: an unbounded "all history"
	// read has no place in the bounded-capture executor.
	tailRe = regexp.MustCompile(`^([1-9][0-9]{0,3}|10000)$`)
)

// composeGlobal pins the per-invocation global prefix: the `compose`
// subcommand, its -f compose file (absolute path), then its -p derived
// project name. The verb tails follow. (The real CLI pins this shape:
// compose flags live on the `compose` subcommand, never before it — the
// vertical slice's `docker -f …` shape exits 125 at the docker client.)
func composeGlobal(args []string, i int) (int, error) {
	var err error
	if i, err = lit("compose")(args, i); err != nil {
		return i, err
	}
	if i, err = lit("-f")(args, i); err != nil {
		return i, err
	}
	if i, err = absPathArg("compose file")(args, i); err != nil {
		return i, err
	}
	if i, err = lit("-p")(args, i); err != nil {
		return i, err
	}
	return regexArg("project name", projectRe)(args, i)
}

// classPolicy builds the full argv whitelist for one compose class: the
// pinned global prefix, then the verb tail.
func classPolicy(tail ...argvSlot) executil.ArgvPolicy {
	return func(args []string) error {
		i, err := composeGlobal(args, 0)
		if err != nil {
			return err
		}
		for _, slot := range tail {
			if i, err = slot(args, i); err != nil {
				return err
			}
		}
		if i != len(args) {
			return fmt.Errorf("trailing arguments %q are outside the class shape", args[i:])
		}
		return nil
	}
}

// --- the command classes -------------------------------------------------

// classSpecs returns the docker command classes pinned to bin.
//
// Cancel-safety 逐类标注 (docs/lessons/concurrency.md §3): compose is a
// DECLARATIVE, converging interface — `up -d` converges the project toward
// the declared state and `down` toward absence, so a killed leg leaves an
// effect the SAME idempotent re-send absorbs (the旧仓 runtime drive's
// 幂等重发 rule). Every class here is therefore kill-safe: a killed run
// answers the typed cause (EXEC_TIMEOUT/EXEC_CANCELLED/EXEC_KILLED) and
// the receipt helper (receipt.go) re-settles it — side-effect extent needs
// no blind trust, the ps/inspect read-back is the authority. No class of
// this provider is destructive-without-convergence (volume deletion lives in
// the App-aware backup 域, not here), so no class carries CancelSafe:false.
func classSpecs(bin string) []executil.Class {
	return []executil.Class{
		{Name: ClassVersion, Bin: bin,
			Args:    executil.ExactArgs("version", "--format", "{{.Server.Version}}"),
			Timeout: 10 * time.Second, CancelSafe: true},
		{Name: ClassComposeUp, Bin: bin, Args: classPolicy(
			lit("up"), lit("-d"), lit("--pull"), lit("missing")),
			EnvKeys: []string{envDockerHost}, Timeout: 10 * time.Minute, CancelSafe: true},
		{Name: ClassComposeDown, Bin: bin, Args: classPolicy(
			lit("down")),
			EnvKeys: []string{envDockerHost}, Timeout: 5 * time.Minute, CancelSafe: true},
		{Name: ClassComposePull, Bin: bin, Args: classPolicy(
			lit("pull"), lit("--ignore-buildable")),
			EnvKeys: []string{envDockerHost}, Timeout: 10 * time.Minute, CancelSafe: true},
		{Name: ClassComposePs, Bin: bin, Args: classPolicy(
			lit("ps"), lit("-a"), lit("--format"), lit("json")),
			EnvKeys: []string{envDockerHost}, Timeout: 30 * time.Second, CancelSafe: true},
		{Name: ClassComposeLogs, Bin: bin, Args: classPolicy(
			lit("logs"), lit("--no-color"), lit("--tail"),
			regexArg("--tail value", tailRe),
			optArg(serviceRe, "service name")),
			EnvKeys: []string{envDockerHost}, Timeout: 60 * time.Second, CancelSafe: true,
			StdoutLimit: 16 << 20},
		{Name: ClassInspectHealth, Bin: bin, Args: inspectHealthPolicy(),
			EnvKeys: []string{envDockerHost}, Timeout: 30 * time.Second, CancelSafe: true},
		// 网络读回两条(naslo-ufl 隔离 ensure 前半缝,networks.go):只读、
		// 幂等、CancelSafe;方言实机采证见 networks.go 文件头。
		{Name: ClassContainerPs, Bin: bin,
			Args:    executil.ExactArgs("ps", "--format", "json"),
			EnvKeys: []string{envDockerHost}, Timeout: 30 * time.Second, CancelSafe: true},
		{Name: ClassNetworkList, Bin: bin, Args: networkListPolicy(),
			EnvKeys: []string{envDockerHost}, Timeout: 30 * time.Second, CancelSafe: true},
		{Name: ClassNetworkInspect, Bin: bin, Args: networkInspectPolicy(),
			EnvKeys: []string{envDockerHost}, Timeout: 30 * time.Second, CancelSafe: true},
		// 容器网络附着读回一条(naslo-4bf6 隔离 ensure 附着腿,networks.go):
		// 只读、幂等、CancelSafe;方言实机采证见 networks.go 文件头。
		{Name: ClassInspectNetworks, Bin: bin, Args: containerNetworksInspectPolicy(),
			EnvKeys: []string{envDockerHost}, Timeout: 30 * time.Second, CancelSafe: true},
		// 容器真实挂载读回一条(naslo-0g55d 数据映射运行时确认腿,mounts.go):
		// 只读、幂等、CancelSafe;方言实机采证见 mounts.go 文件头。
		{Name: ClassInspectMounts, Bin: bin, Args: containerMountsInspectPolicy(),
			EnvKeys: []string{envDockerHost}, Timeout: 30 * time.Second, CancelSafe: true},
		// 卷读回一条(naslo-mcod DeleteData 结算腿):只读、幂等、
		// CancelSafe;方言实机采证与解析面见 volumes.go 文件头。
		{Name: ClassVolumeList, Bin: bin, Args: volumeListPolicy(),
			EnvKeys: []string{envDockerHost}, Timeout: 30 * time.Second, CancelSafe: true},
		// 镜像 digest 读回一条(naslo-vpve 拉取腿的本地核对):只读、幂等、
		// CancelSafe;解析面见 digest.go 文件头。
		{Name: ClassImageInspectDigest, Bin: bin, Args: imageInspectDigestPolicy(),
			EnvKeys: []string{envDockerHost}, Timeout: 30 * time.Second, CancelSafe: true},
	}
}

// optArg consumes a single optional trailing value matching re.
func optArg(re *regexp.Regexp, what string) argvSlot {
	return func(args []string, i int) (int, error) {
		if i >= len(args) {
			return i, nil
		}
		return regexArg(what, re)(args, i)
	}
}

// inspectHealthPolicy pins the health-read invocation:
//
//	inspect --format "{{json .State.Health}}" <container>
//
// The container name must ride the compose default naming scheme under a
// derived project: nas-<16hex>-<service>-<index> — a name only enters the
// spawn by way of the ps read-back the provider parses.
// imageRefRe pins the one image reference the digest read accepts: a
// registry/repo:tag shape without flag-shaped or whitespace smuggling (the
// ref comes from the curated version matrix, never from user input).
var imageRefRe = regexp.MustCompile(`^[A-Za-z0-9][A-Za-z0-9._/:@-]*$`)

func imageInspectDigestPolicy() executil.ArgvPolicy {
	return func(args []string) error {
		if len(args) != 5 {
			return fmt.Errorf("argv must be exactly [image inspect <ref> --format {{join .RepoDigests \",\"}}], got %q", args)
		}
		if args[0] != "image" || args[1] != "inspect" || args[3] != "--format" ||
			args[4] != `{{join .RepoDigests ","}}` {
			return fmt.Errorf("argv must be exactly [image inspect <ref> --format {{join .RepoDigests \",\"}}], got %q", args)
		}
		if !imageRefRe.MatchString(args[2]) {
			return fmt.Errorf("image ref %q is outside the pinned grammar", args[2])
		}
		return nil
	}
}

func inspectHealthPolicy() executil.ArgvPolicy {
	return func(args []string) error {
		if len(args) != 4 {
			return fmt.Errorf("argv must be exactly [inspect --format {{json .State.Health}} <container>], got %q", args)
		}
		if args[0] != "inspect" || args[1] != "--format" || args[2] != "{{json .State.Health}}" {
			return fmt.Errorf("argv must be exactly [inspect --format {{json .State.Health}} <container>], got %q", args)
		}
		if !containerRe.MatchString(args[3]) {
			return fmt.Errorf("container name %q is outside the pinned naming scheme", args[3])
		}
		return nil
	}
}

// RegisterClasses registers the container command classes for one absolute
// docker binary path into the executil compile-time registry. It is
// idempotent by class name (a re-register for the same bin is a no-op), so
// the init() posture and an assembly-side explicit registration coexist.
// The same class names under a DIFFERENT bin panic (restic's naslo-d1a 项9
// guard, same posture): a silent carry-over of the old registration would
// leave it unknowable which binary the registry actually pins when both
// postures run. The refusal is a panic, not a typed error — the callers
// are init()/TestMain where an error return cannot surface; this matches
// the executil.Register and CheckClassShape assembly-time panic posture.
// Callers must run before executil.Seal.
func RegisterClasses(bin string) {
	for _, c := range classSpecs(bin) {
		if existing, ok := executil.Lookup(c.Name); ok {
			if existing.Bin != c.Bin {
				panic(fmt.Sprintf("container: class %q is already registered for binary %q; refusing to keep it silently under %q",
					c.Name, existing.Bin, c.Bin))
			}
			continue
		}
		executil.Register(c)
	}
}

// init registers the classes at import time when the docker binary resolves
// on PATH (the compile-time-registry posture); an unresolvable binary
// registers nothing — the provider is then simply unavailable, and every
// use answers the typed EXEC_CLASS_UNREGISTERED that the registry hands
// out for absent classes.
func init() {
	bin, err := exec.LookPath("docker")
	if err != nil {
		return
	}
	RegisterClasses(bin)
}

// --- argv builders (构造与 policy 互钉) ---------------------------------

// VersionArgs is the daemon-eligibility probe argv.
func VersionArgs() []string { return []string{"version", "--format", "{{.Server.Version}}"} }

// composeGlobalArgs builds the pinned global prefix.
func composeGlobalArgs(composeFile, project string) []string {
	return []string{"compose", "-f", composeFile, "-p", project}
}

// UpArgs starts one registered project detached.
func UpArgs(composeFile, project string) []string {
	return append(composeGlobalArgs(composeFile, project), "up", "-d", "--pull", "missing")
}

// DownArgs removes one registered project (idempotent).
func DownArgs(composeFile, project string) []string {
	return append(composeGlobalArgs(composeFile, project), "down")
}

// PullArgs refreshes one registered project's images (upgrade's first
// leg): pull --ignore-buildable — buildable services are the engine's own
// skip (采证见 ClassComposePull 注),never a build invocation.
func PullArgs(composeFile, project string) []string {
	return append(composeGlobalArgs(composeFile, project), "pull", "--ignore-buildable")
}

// PsArgs lists one project's services (all states, machine-readable).
func PsArgs(composeFile, project string) []string {
	return append(composeGlobalArgs(composeFile, project), "ps", "-a", "--format", "json")
}

// LogsArgs reads a bounded log tail of one project (optionally one service).
func LogsArgs(composeFile, project, service string, tail int) []string {
	argv := append(composeGlobalArgs(composeFile, project), "logs", "--no-color", "--tail", strconv.Itoa(tail))
	if service != "" {
		argv = append(argv, service)
	}
	return argv
}

// InspectHealthArgs reads one container's health declaration.
func InspectHealthArgs(container string) []string {
	return []string{"inspect", "--format", "{{json .State.Health}}", container}
}

// ContainerNetworksInspectArgs reads the ACTUAL network attachments of one
// or more containers (naslo-4bf6 隔离 ensure 的附着腿;names are the ps
// read-back's container names — the only way a name reaches argv).
func ContainerNetworksInspectArgs(containers []string) []string {
	return append([]string{"inspect", "--format", "{{json .NetworkSettings.Networks}}"}, containers...)
}

// ContainerPsArgs is the engine-wide running-container listing argv
// (naslo-6xx.15 发现腿). Dialect pinned on real bytes (2026-10-08, docker
// 29.2.1 本机): NDJSON, one object per line, empty set 0 bytes — the same
// dialect family the compose-ps parse face pins; `Labels` renders as ONE
// comma-joined string (label VALUES themselves may carry commas — the
// parse face reads only the grammar-bounded compose keys, see observe.go).
func ContainerPsArgs() []string { return []string{"ps", "--format", "json"} }

// CheckClassShape is the assembly-time self-check: every builder's
// canonical output passes its class's pinned argv whitelist (the
// builder/policy dual-pin that keeps 构造 and 白名单 from drifting
// apart). A spec violation is a programmer bug and panics.
func CheckClassShape(bin string) {
	probeFile := "/naslo-shape-check/docker-compose.yml"
	probeProject := "nas-0000000000000000"
	probeContainer := probeProject + "-api-1"
	cases := map[string][]string{
		ClassVersion:       VersionArgs(),
		ClassComposeUp:     UpArgs(probeFile, probeProject),
		ClassComposeDown:   DownArgs(probeFile, probeProject),
		ClassComposePull:   PullArgs(probeFile, probeProject),
		ClassComposePs:     PsArgs(probeFile, probeProject),
		ClassComposeLogs:   LogsArgs(probeFile, probeProject, "api", 100),
		ClassInspectHealth: InspectHealthArgs(probeContainer),
		ClassContainerPs:   ContainerPsArgs(),
		ClassNetworkList:   NetworkListArgs(probeProject),
		ClassNetworkInspect: NetworkInspectArgs([]string{
			probeProject + "_app",
		}),
		ClassInspectNetworks: ContainerNetworksInspectArgs([]string{
			probeContainer,
		}),
		ClassVolumeList:         VolumeListArgs(probeProject),
		ClassImageInspectDigest: ImageInspectDigestArgs("jellyfin/jellyfin:12.1.0"),
	}
	for name, argv := range cases {
		c, ok := executil.Lookup(name)
		if !ok {
			panic(fmt.Sprintf("container: command class %q is not registered (binary %q present? call RegisterClasses first)", name, bin))
		}
		if err := c.Args(argv); err != nil {
			panic(fmt.Sprintf("container: builder output for class %q fails its own argv policy: %v", name, err))
		}
	}
	// The derived-name end of the dual-pin: a builder fed the naming
	// derivation's output must clear the up class's full policy — the
	// ONLY way a derived name reaches the spawn is as a legal argv.
	if upClass, ok := executil.Lookup(ClassComposeUp); ok {
		if err := upClass.Args(UpArgs(probeFile, ProjectName("app:Alpha/42"))); err != nil {
			panic(fmt.Sprintf("container: ProjectName output fails the up class policy: %v", err))
		}
		// The recorded-name end of the dual-pin (naslo-q8s4p): a taken-over
		// imported instance's recorded original project name must clear the
		// SAME policy — the ONLY way a recorded name reaches the spawn is as
		// a legal argv via the registry record (Spec.ProjectOverride).
		if err := upClass.Args(UpArgs(probeFile, "userproj")); err != nil {
			panic(fmt.Sprintf("container: a recorded project name fails the up class policy: %v", err))
		}
	}
}
