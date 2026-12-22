package restic

// Typed argv(§8.1 执行面的白名单):每个命令类在 executil 注册表里
// 钉死 spawn 之后的 argv 形态(参数值经纯函数校验,一切越形在子进程
// 存在之前被拒,EXEC_ARGV_REJECTED)。argv 由本文件的 builder 构造,
// 由对应类的 policy 验收——builder/policy 互钉是测试家族的一条腿
// (每个 builder 的输出必须过自己类的 policy,每个变异必须被拒)。
//
// 参数顺序钉死为 restic 全局 flag 的规范位置:
//
//	[-o <key=value>]… [--cache-dir <abs>] --repo <location> <subcommand> …
//
// 密码永不出现在任何 argv 形态(RESTIC_PASSWORD 是类的 env 白名单 key,
// 只经 executil 的最小显式环境注入)。旧仓的认证 token/凭据字段整体
// 剥离,不在 naslo 注册表出现。

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// Command class names (the registry keys; requests name a class, never a
// binary path).
const (
	ClassVersion   = "restic.version"
	ClassInit      = "restic.init"
	ClassBackup    = "restic.backup"
	ClassSnapshots = "restic.snapshots"
	ClassLs        = "restic.ls"
	ClassCatConfig = "restic.catconfig"
	ClassRestore   = "restic.restore"
	ClassDump      = "restic.dump"
	ClassForget    = "restic.forget"
	ClassPrune     = "restic.prune"
	ClassCheck     = "restic.check"
)

// envPasswordKey is the ONLY repository-password credential channel the
// provider declares: the repository password rides executil's minimal
// explicit environment as RESTIC_PASSWORD (旧仓 RESTIC_PASSWORD_FILE 的
// 0600 文件面剥离,密码值走 env 白名单——canary 测试逐元素证明 argv 面
// 上零出现)。
//
// envS3AccessKeyID/envS3SecretAccessKey are the object-storage credential
// channels (naslo-dpt.5): an S3 session's resolved key pair rides the
// same minimal explicit environment (S3Session.Env), never argv, never
// the location string. The keys are declared on every repository-bound
// class; the VALUES cross only when the session is S3-backed.
const (
	envPasswordKey       = "RESTIC_PASSWORD"
	envS3AccessKeyID     = "AWS_ACCESS_KEY_ID"
	envS3SecretAccessKey = "AWS_SECRET_ACCESS_KEY"
)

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

// optLit consumes a literal that may appear zero times (a single optional
// flag, e.g. --read-data).
func optLit(v string) argvSlot {
	return func(args []string, i int) (int, error) {
		if i < len(args) && args[i] == v {
			return i + 1, nil
		}
		return i, nil
	}
}

// absPathArg consumes one absolute filesystem path (source/target/
// include/cache-dir). Leading '-' is refused (a value that reads as a
// flag widens the shape); NUL can never cross argv at all, empty is
// refused. Spaces are legal path bytes and stay one argv element.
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

// locationArg consumes the repository location: an absolute local path
// (local backend), a restic `sftp:` URI (SFTP backend, composed by
// SFTPSession.Location), or a restic `s3:` URI (object-storage backend,
// composed by S3Session.Location — grammar-parsed in full here, the one
// pre-spawn enforcement point). Flag-shaped and NUL-bearing values are
// refused; credential-bearing s3 forms (userinfo) are outside the grammar.
func locationArg() argvSlot {
	return func(args []string, i int) (int, error) {
		if i >= len(args) {
			return i, fmt.Errorf("missing --repo location")
		}
		v := args[i]
		switch {
		case v == "" || strings.HasPrefix(v, "-") || strings.ContainsRune(v, 0) || len(v) > 4096:
			return i, fmt.Errorf("--repo location %q is not an absolute path, sftp: URI or s3: URI", v)
		case strings.HasPrefix(v, "/"):
			return i + 1, nil
		case strings.HasPrefix(v, "sftp:"):
			return i + 1, nil
		case strings.HasPrefix(v, "s3:"):
			if _, err := ParseS3Location(v); err != nil {
				return i, fmt.Errorf("--repo location %q is outside the s3: grammar: %v", v, err)
			}
			return i + 1, nil
		default:
			return i, fmt.Errorf("--repo location %q is not an absolute path, sftp: URI or s3: URI", v)
		}
	}
}

// tagValue matches a restic tag: visible token, ≤128 bytes, never
// flag-shaped. The product tag vocabulary is "naslo:point:<uid>" style.
var tagValue = regexp.MustCompile(`^[A-Za-z0-9._:@+][A-Za-z0-9._:@+-]{0,127}$`)

func tagArg() argvSlot {
	return func(args []string, i int) (int, error) {
		if i >= len(args) {
			return i, fmt.Errorf("--tag requires a value")
		}
		if !tagValue.MatchString(args[i]) {
			return i, fmt.Errorf("--tag value %q is outside the tag grammar", args[i])
		}
		return i + 1, nil
	}
}

// hexIDArg consumes one FULL 64-hex restic snapshot ID. Prefixes are
// ambiguous by construction and are refused (resolve through the snapshot
// list first — 旧仓 validateSnapshotID 纪律)。
var hexID = regexp.MustCompile(`^[0-9a-f]{64}$`)

func hexIDArg(what string) argvSlot {
	return func(args []string, i int) (int, error) {
		if i >= len(args) {
			return i, fmt.Errorf("missing %s", what)
		}
		if !hexID.MatchString(args[i]) {
			return i, fmt.Errorf("%s must be a full 64-hex id, got %q", what, args[i])
		}
		return i + 1, nil
	}
}

// litPairs consumes zero or more "<flag> <value>" pairs.
func litPairs(flag string, value argvSlot) argvSlot {
	return func(args []string, i int) (int, error) {
		for i < len(args) && args[i] == flag {
			n, err := value(args, i+1)
			if err != nil {
				return i, err
			}
			i = n
		}
		return i, nil
	}
}

// oneOrMore consumes one or more values accepted by value.
func oneOrMore(value argvSlot) argvSlot {
	return func(args []string, i int) (int, error) {
		count := 0
		for i < len(args) {
			n, err := value(args, i)
			if err != nil {
				break
			}
			i = n
			count++
		}
		if count == 0 {
			return i, fmt.Errorf("at least one id required")
		}
		return i, nil
	}
}

// globalFlags pins the per-invocation global prefix: repeated -o
// options (each value KEY=VALUE, the SFTP transport override rides
// here), an optional --cache-dir, then the REQUIRED --repo location.
// The `version` class never runs through this face (it is
// ExactArgs("version") — a repository-unbound probe).
func globalFlags(args []string, i int) (int, error) {
	for i < len(args) && args[i] == "-o" {
		if i+1 >= len(args) {
			return i, fmt.Errorf("-o requires a KEY=VALUE option")
		}
		v := args[i+1]
		if !strings.Contains(v, "=") || strings.ContainsRune(v, 0) || strings.HasPrefix(v, "-") {
			return i, fmt.Errorf("-o option %q is not a KEY=VALUE token", v)
		}
		i += 2
	}
	if i < len(args) && args[i] == "--cache-dir" {
		n, err := absPathArg("--cache-dir")(args, i+1)
		if err != nil {
			return i, err
		}
		i = n
	}
	i, err := lit("--repo")(args, i)
	if err != nil {
		return i, err
	}
	return locationArg()(args, i)
}

// classPolicy builds the full argv whitelist for one repository-bound
// class: the pinned global prefix, then the subcommand tail.
func classPolicy(tail ...argvSlot) executil.ArgvPolicy {
	return func(args []string) error {
		i, err := globalFlags(args, 0)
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

// --- the ten command classes --------------------------------------------

// classSpecs returns the ten restic command classes pinned to bin.
// Cancel-safety is the docs/lessons/concurrency.md §3 declaration:
// read-only/idempotent verbs are kill-safe (a killed backup creates no
// snapshot — restic's lock/journal design, 旧仓裁决); forget removes
// snapshot references and prune rewrites packs/indexes — a killed run
// has an UNPROVABLE outcome and answers EXEC_UNCERTAIN.
func classSpecs(bin string) []executil.Class {
	// Every repository-bound class sees exactly the provider's credential
	// channels: the repository password and (for S3-backed sessions) the
	// resolved access/secret pair. The VALUES cross only when present in
	// the run request — a whitelisted key with no value sent is simply
	// absent from the child environment.
	repoEnvKeys := []string{envPasswordKey, envS3AccessKeyID, envS3SecretAccessKey}
	return []executil.Class{
		{Name: ClassVersion, Bin: bin, Args: executil.ExactArgs("version"),
			Timeout: 10 * time.Second, CancelSafe: true},
		{Name: ClassInit, Bin: bin, Args: classPolicy(lit("init"), lit("--json")),
			EnvKeys: repoEnvKeys, Timeout: 2 * time.Minute, CancelSafe: true},
		{Name: ClassBackup, Bin: bin, Args: classPolicy(lit("backup"), lit("--json"),
			litPairs("--tag", tagArg()), absPathArg("backup source")),
			EnvKeys: repoEnvKeys, Timeout: time.Hour, CancelSafe: true},
		{Name: ClassSnapshots, Bin: bin, Args: classPolicy(lit("snapshots"), lit("--json"),
			litPairs("--tag", tagArg())),
			EnvKeys: repoEnvKeys, Timeout: time.Minute, CancelSafe: true},
		{Name: ClassLs, Bin: bin, Args: classPolicy(lit("ls"), lit("--json"),
			hexIDArg("snapshot id")),
			EnvKeys: repoEnvKeys, Timeout: time.Minute, CancelSafe: true,
			// The inventory read-back is the provider's widest stdout face;
			// the 8 MiB default truncation would silently fold into a
			// shorter manifest, so the capture is widened — beyond it the
			// Stream face is the declared data plane (§8.1 large outputs
			// are never materialized whole).
			StdoutLimit: 64 << 20},
		{Name: ClassCatConfig, Bin: bin, Args: classPolicy(lit("cat"), lit("config")),
			EnvKeys: repoEnvKeys, Timeout: 10 * time.Second, CancelSafe: true},
		{Name: ClassRestore, Bin: bin, Args: classPolicy(lit("restore"),
			hexIDArg("snapshot id"), lit("--target"), absPathArg("restore target"),
			litPairs("--include", absPathArg("restore include")), lit("--json")),
			EnvKeys: repoEnvKeys, Timeout: time.Hour, CancelSafe: true},
		{Name: ClassDump, Bin: bin, Args: classPolicy(lit("dump"), lit("--archive"), lit("tar"),
			hexIDArg("snapshot id"), absPathArg("dump path")),
			EnvKeys: repoEnvKeys, Timeout: time.Hour, CancelSafe: true},
		{Name: ClassForget, Bin: bin, Args: classPolicy(lit("forget"),
			oneOrMore(hexIDArg("snapshot id"))),
			EnvKeys: repoEnvKeys, Timeout: 10 * time.Minute, CancelSafe: false},
		{Name: ClassPrune, Bin: bin, Args: classPolicy(lit("prune")),
			EnvKeys: repoEnvKeys, Timeout: 4 * time.Hour, CancelSafe: false},
		{Name: ClassCheck, Bin: bin, Args: classPolicy(lit("check"), lit("--json"),
			optLit("--read-data")),
			EnvKeys: repoEnvKeys, Timeout: 30 * time.Minute, CancelSafe: true},
	}
}

// RegisterClasses registers the restic command classes for one absolute
// binary path into the executil compile-time registry. It is idempotent
// by class name (a re-register for the same bin is a no-op), so the
// init() posture and an assembly-side explicit registration coexist.
// The same class names under a DIFFERENT bin panic (naslo-d1a 项9): a
// silent carry-over of the old registration would leave it unknowable
// which binary the registry actually pins when both postures run. The
// refusal is a panic, not a typed error — the callers are init()/TestMain
// where an error return cannot surface; this matches the executil.Register
// and CheckClassShape assembly-time panic posture.
// Callers must run before executil.Seal (the assembly Seal call point is
// the cmd/nasd wiring, a follow-up ticket).
func RegisterClasses(bin string) {
	for _, c := range classSpecs(bin) {
		if existing, ok := executil.Lookup(c.Name); ok {
			if existing.Bin != c.Bin {
				panic(fmt.Sprintf("restic: class %q is already registered for binary %q; refusing to keep it silently under %q",
					c.Name, existing.Bin, c.Bin))
			}
			continue
		}
		executil.Register(c)
	}
}

// init registers the classes at import time when the restic binary
// resolves on PATH (the compile-time-registry posture of executil); an
// unresolvable binary registers nothing — the provider is then simply
// unavailable, and every use answers the typed EXEC_CLASS_UNREGISTERED
// (500) that the registry hands out for absent classes.
func init() {
	bin, err := exec.LookPath("restic")
	if err != nil {
		return
	}
	RegisterClasses(bin)
}

// --- argv builders (构造与 policy 互钉) ---------------------------------

func prefixArgs(location, cacheDir string, options []string) []string {
	argv := make([]string, 0, 4+2*len(options))
	for _, o := range options {
		argv = append(argv, "-o", o)
	}
	if cacheDir != "" {
		argv = append(argv, "--cache-dir", cacheDir)
	}
	return append(argv, "--repo", location)
}

// VersionArgs is the repository-unbound probe argv.
func VersionArgs() []string { return []string{"version"} }

// InitArgs initializes (or detects-and-refuses) the repository.
func InitArgs(location, cacheDir string) []string {
	return append(prefixArgs(location, cacheDir, nil), "init", "--json")
}

// BackupArgs runs one tagged backup of an absolute source.
func BackupArgs(location, cacheDir string, tags []string, source string) []string {
	argv := append(prefixArgs(location, cacheDir, nil), "backup", "--json")
	for _, t := range tags {
		argv = append(argv, "--tag", t)
	}
	return append(argv, source)
}

// SnapshotsArgs lists snapshots, optionally filtered by tags.
func SnapshotsArgs(location, cacheDir string, tags []string) []string {
	argv := append(prefixArgs(location, cacheDir, nil), "snapshots", "--json")
	for _, t := range tags {
		argv = append(argv, "--tag", t)
	}
	return argv
}

// LsArgs inventories one snapshot (full 64-hex id).
func LsArgs(location, cacheDir, snapshotID string) []string {
	return append(prefixArgs(location, cacheDir, nil), "ls", "--json", snapshotID)
}

// CatConfigArgs reads the repository config document (the identity/format
// read-back face).
func CatConfigArgs(location, cacheDir string) []string {
	return append(prefixArgs(location, cacheDir, nil), "cat", "config")
}

// RestoreArgs restores one full-id snapshot into an absolute isolated
// target, with the exact decided include paths.
func RestoreArgs(location, cacheDir, snapshotID, target string, include []string) []string {
	argv := append(prefixArgs(location, cacheDir, nil), "restore", snapshotID, "--target", target)
	for _, in := range include {
		argv = append(argv, "--include", in)
	}
	return append(argv, "--json")
}

// DumpArgs streams one file's bytes or one directory's tar archive to
// stdout. The caller pins the selected path to the anchored manifest and
// treats the stream as untrusted until Wait observes exit 0.
func DumpArgs(location, cacheDir, snapshotID, name string) []string {
	return append(append(prefixArgs(location, cacheDir, nil), "dump", "--archive", "tar", snapshotID), name)
}

// ForgetArgs removes exactly the approved full snapshot ids.
func ForgetArgs(location, cacheDir string, ids []string) []string {
	argv := append(prefixArgs(location, cacheDir, nil), "forget")
	return append(argv, ids...)
}

// PruneArgs rewrites repository packs (retention's cleanup arm).
func PruneArgs(location, cacheDir string) []string {
	return append(prefixArgs(location, cacheDir, nil), "prune")
}

// CheckArgs runs the repository structural/data check.
func CheckArgs(location, cacheDir string, readData bool) []string {
	argv := append(prefixArgs(location, cacheDir, nil), "check", "--json")
	if readData {
		argv = append(argv, "--read-data")
	}
	return argv
}

// CheckClassShape is the assembly-time self-check: every builder's
// canonical output passes its class's pinned argv whitelist (the
// builder/policy dual-pin that keeps 构造 and 白名单 from drifting
// apart). A spec violation is a programmer bug and panics.
func CheckClassShape(bin string) {
	probe := "/naslo-shape-check"
	id := "0000000000000000000000000000000000000000000000000000000000000000"
	cases := map[string][]string{
		ClassVersion:   VersionArgs(),
		ClassInit:      InitArgs(probe, ""),
		ClassBackup:    BackupArgs(probe, probe, []string{"naslo:point:u1"}, probe+"/src"),
		ClassSnapshots: SnapshotsArgs(probe, probe, []string{"naslo:point:u1"}),
		ClassLs:        LsArgs(probe, "", id),
		ClassCatConfig: CatConfigArgs(probe, probe),
		ClassRestore:   RestoreArgs(probe, "", id, probe+"/target", []string{probe + "/src/a.txt"}),
		ClassDump:      DumpArgs(probe, "", id, probe+"/src"),
		ClassForget:    ForgetArgs(probe, "", []string{id}),
		ClassPrune:     PruneArgs(probe, ""),
		ClassCheck:     CheckArgs(probe, "", true),
	}
	for name, argv := range cases {
		c, ok := executil.Lookup(name)
		if !ok {
			panic(fmt.Sprintf("restic: command class %q is not registered (binary %q present? call RegisterClasses first)", name, bin))
		}
		if err := c.Args(argv); err != nil {
			panic(fmt.Sprintf("restic: builder output for class %q fails its own argv policy: %v", name, err))
		}
		// 传输槽半环（naslo-1hp VM R2）：每条仓库绑定类必须接受会话级
		// -o 对（SFTP 的 sftp.command 物化形态）在规范首位——builder 不
		// 产出 -o（传输归 run 咽喉渲染），但形状必须收纳它，否则传输面
		// 被 argv 白名单拒死（实机红：restic 回落默认 ssh 命令）。
		if name == ClassVersion {
			continue
		}
		transport := []string{
			"-o", "sftp.command=ssh -F '/tmp/restic-sftp-x.config' 'naslo-drill' -s sftp",
			"-o", "sftp.args=-batch",
		}
		if err := c.Args(append(transport, argv...)); err != nil {
			panic(fmt.Sprintf("restic: class %q refuses the session transport options: %v", name, err))
		}
		// S3 位置半环(naslo-dpt.5):每条仓库绑定类必须收纳 s3: 位置
		// (对象存储目标的规范形态,s3.go ParseS3Location 语法)——builder
		// 不区分后端,位置词来自会话组合,形状必须收纳它,否则对象存储
		// 目标被 argv 白名单拒死。
		if name != ClassVersion {
			s3argv := replaceLocation(argv, "s3:http://naslo-s3-shape.test:9000/naslo-bkt/repo-prefix")
			if err := c.Args(s3argv); err != nil {
				panic(fmt.Sprintf("restic: class %q refuses the s3: repository location: %v", name, err))
			}
		}
	}
}

// replaceLocation swaps the --repo location value in a canonical argv
// (the builders pin --repo as the last element of the prefix, directly
// before the subcommand tail) — a CheckClassShape-only helper.
func replaceLocation(argv []string, location string) []string {
	out := append([]string(nil), argv...)
	for i, el := range out {
		if el == "--repo" && i+1 < len(out) {
			out[i+1] = location
			return out
		}
	}
	return out
}

// newSchemaErr is the shared typed refusal for provider input shapes.
func newSchemaErr(msg string, kv ...string) error {
	return errs.E(errs.CodeSchemaInvalid, msg, kv...)
}
