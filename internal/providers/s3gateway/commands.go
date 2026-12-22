package s3gateway

// S3 网关 Provider 的命令面(naslo-lim.5;docs/architecture.md §5.2/§5.3):
// 全部子进程交互注册为 executil 编译期命令类——argv 白名单钉死参数形态,
// 白名单外在 spawn 之前 typed 拒绝(EXEC_ARGV_REJECTED);注册姿势与
// smb/container 同规。
//
// 工具在装配期解析为绝对路径;缺工具 → 该类不注册 → 调用得到 typed
// EXEC_CLASS_UNREGISTERED(不是运行时 PATH 劫持面;宿主形态无 versitygw
// 二进制时,容器形态是装配层的运行方式——竖切测试以测试期注册的 docker
// 类驱动真容器,见 vertical_docker_test.go)。
//
// 凭据纪律(实机 help 钉死的 env 名):网关 root 凭据只走白名单 env
// ROOT_ACCESS_KEY_ID / ROOT_SECRET_ACCESS_KEY,admin 凭据只走
// ADMIN_ENDPOINT_URL / ADMIN_ACCESS_KEY_ID / ADMIN_SECRET_ACCESS_KEY——
// argv 永不携带 secret(ps 可见面为零;executil 最小显式环境是唯一通道)。
// versitygw 无 daemon 旗标(实机 help 缺席):gateway start 类是长驻前台
// 进程(executil.Start),类预算 24h 是「无监督服务窗口」上限——Stop 是
// 显式动词,预算耗尽按 typed kill 收场并重观察,不假装永不发生。
//
// cancel-safety:version/admin 是纯只读探测(杀进程无副作用可证缺失)
// → CancelSafe=true;gateway start 是效果发出型(服务在跑)→
// CancelSafe=false,被杀一律 EXEC_UNCERTAIN——上层只重观察(端口证明,
// HOST-010 同族)、永不盲重启(lessons/config-mutation.md §4)。

import (
	"fmt"
	"os/exec"
	"strings"
	"time"

	"naslo/internal/executil"
)

// Command class names (the registry keys; requests name a class, never a
// binary path).
const (
	// ClassVersion is the backend-eligibility probe (binary present, version
	// readable) — a repository-unbound read-only leg. 实机 v1.8.0 输出逐字
	// 钉死(见 doc.go)。
	ClassVersion = "s3gw.version"
	// ClassGatewayStart starts one gateway generation in the foreground
	// (executil.Start 长驻子进程;plan → argv 的互钉形状见 GatewayArgs /
	// gatewayArgsPolicy)。
	ClassGatewayStart = "s3gw.control.start"
	// ClassAdminListUsers enumerates the gateway's access-key accounts
	// (admin CLI;read-only)。主体纪律:只发现不创建(§6.1 外部账号只
	// 发现、由用户导入;create-user 的 argv-secret 通道边界见 doc.go)。
	ClassAdminListUsers = "s3gw.admin.list-users"
)

// 每类声明的子进程预算(声明即契约,注册期钉死)。
const (
	// versionTimeout 覆盖 --version 的进程启动+打印。
	versionTimeout = 15 * time.Second
	// gatewayServiceBudget 是长驻网关的无监督服务窗口上限(不是预期寿
	// 命;Stop 是显式动词)。到点 = typed kill(EXEC_UNCERTAIN)→ 上层
	// 重观察。这是 executil「never zero」契约下对外部服务进程的诚实
	// 形状;生产监督(systemd 单元/容器 restart 策略)归装配层。
	gatewayServiceBudget = 24 * time.Hour
	// adminListTimeout 覆盖 admin CLI 的一次 REST 往返。
	adminListTimeout = 30 * time.Second
)

// GatewayEnvKeys 是 gateway start 类的白名单 env(root 凭据对;实机 help
// 钉死的变量名,argv 永不携带)。
var GatewayEnvKeys = []string{"ROOT_ACCESS_KEY_ID", "ROOT_SECRET_ACCESS_KEY"}

// AdminEnvKeys 是 admin 类的白名单 env(端点 + admin 凭据对)。
var AdminEnvKeys = []string{"ADMIN_ENDPOINT_URL", "ADMIN_ACCESS_KEY_ID", "ADMIN_SECRET_ACCESS_KEY"}

// Tools 是命令类绑定的绝对路径集(装配期由 cmd/nasd 解析注入;空字段
// = 该工具缺席,对应命令类不注册)。默认解析入口是 DefaultTools。
type Tools struct {
	Versitygw string
}

// DefaultTools 用 exec.LookPath 解析工具到绝对路径。找不到的工具留空
// (对应类不注册,typed EXEC_CLASS_UNREGISTERED)。
func DefaultTools() Tools {
	return Tools{
		Versitygw: resolveBinary("versitygw"),
	}
}

func resolveBinary(name string) string {
	p, err := exec.LookPath(name)
	if err != nil {
		return ""
	}
	return p
}

// RegisterClasses registers every class whose tool resolved. 装配期调用
// (executil.Register 在 Seal 后 panic——编译期注册表纪律)。
func RegisterClasses(tools Tools) {
	if tools.Versitygw != "" {
		executil.Register(executil.Class{
			Name:       ClassVersion,
			Bin:        tools.Versitygw,
			Args:       executil.ExactArgs("--version"),
			Timeout:    versionTimeout,
			CancelSafe: true,
		})
		executil.Register(executil.Class{
			Name:       ClassGatewayStart,
			Bin:        tools.Versitygw,
			Args:       gatewayArgsPolicy,
			EnvKeys:    GatewayEnvKeys,
			Timeout:    gatewayServiceBudget,
			CancelSafe: false,
		})
		executil.Register(executil.Class{
			Name:       ClassAdminListUsers,
			Bin:        tools.Versitygw,
			Args:       executil.ExactArgs("admin", "list-users"),
			EnvKeys:    AdminEnvKeys,
			Timeout:    adminListTimeout,
			CancelSafe: true,
		})
	}
}

// GatewayArgs 把 plan 声明渲染成 gateway start 类的 argv(与
// gatewayArgsPolicy 互钉:构造器产出的形状必须过白名单,白名单外的形状
// 必须被拒——构造与白名单永不漂移,container argv.go 同款)。凭证不进
// argv(env 通道);root 放最后(posix backend 的位置参数)。
func GatewayArgs(in RenderInput) ([]string, error) {
	// 渲染器先跑一遍:输入形状 bug 在构造 argv 之前 typed 422(同形状
	// 校验,不重复第二套规则)。
	if _, err := Render(in); err != nil {
		return nil, err
	}
	args := []string{
		"--port", fmt.Sprintf("%s:%d", in.Endpoint.Address, in.Endpoint.Port),
	}
	if in.AdminEndpoint != nil {
		args = append(args, "--admin-port", fmt.Sprintf("%s:%d", in.AdminEndpoint.Address, in.AdminEndpoint.Port))
	}
	args = append(args, "--iam-dir", in.IamDir, "--region", in.Region)
	if in.HealthPath != "" {
		args = append(args, "--health", in.HealthPath)
	}
	if in.TLS.CertPath != "" {
		args = append(args, "--cert", in.TLS.CertPath, "--key", in.TLS.KeyPath)
	}
	if in.ReadOnly {
		args = append(args, "--readonly")
	}
	args = append(args, "posix")
	if in.BucketLinks {
		args = append(args, "--bucketlinks")
	}
	switch in.Metadata {
	case MetadataSidecar:
		args = append(args, "--sidecar", in.SidecarDir)
	case MetadataNometa:
		args = append(args, "--nometa")
	case MetadataXattr:
		// 网关默认即 xattr:渲染器不为默认值造参数(plan 行 metadata
		// xattr 是声明,不是 argv 旗标——缺席参数不回填)。
	}
	if in.VersioningDir != "" {
		args = append(args, "--versioning-dir", in.VersioningDir)
	}
	args = append(args, in.RootPath)
	return args, nil
}

// gatewayArgsPolicy is the argv whitelist for ClassGatewayStart: the exact
// pinned flag sequence, with every optional slot accepted only where the
// builder emits it. Any deviation is refused pre-spawn.
func gatewayArgsPolicy(args []string) error {
	i := 0
	take := func(what string) (string, error) {
		if i >= len(args) {
			return "", fmt.Errorf("missing %s", what)
		}
		v := args[i]
		i++
		return v, nil
	}
	need := func(lit string) error {
		v, err := take(lit)
		if err != nil {
			return err
		}
		if v != lit {
			return fmt.Errorf("expected %q, got %q", lit, v)
		}
		return nil
	}
	flagValue := func(flag, what string, ok func(string) error) error {
		v, err := take(flag)
		if err != nil {
			return err
		}
		if v != flag {
			return fmt.Errorf("expected %q, got %q", flag, v)
		}
		val, err := take(what)
		if err != nil {
			return err
		}
		if ok == nil {
			return nil
		}
		return ok(val)
	}

	if err := flagValue("--port", "port value", plainToken("port value")); err != nil {
		return err
	}
	// --admin-port 可选,但只在 --iam-dir 之前出现(builder 的固定槽位)。
	if i < len(args) && args[i] == "--admin-port" {
		if err := flagValue("--admin-port", "admin port value", plainToken("admin port value")); err != nil {
			return err
		}
	}
	if err := flagValue("--iam-dir", "iam dir", absPathValue("iam dir")); err != nil {
		return err
	}
	if err := flagValue("--region", "region", plainToken("region")); err != nil {
		return err
	}
	if i < len(args) && args[i] == "--health" {
		if err := flagValue("--health", "health path", plainToken("health path")); err != nil {
			return err
		}
	}
	if i < len(args) && args[i] == "--cert" {
		if err := flagValue("--cert", "tls cert", absPathValue("tls cert")); err != nil {
			return err
		}
		if err := flagValue("--key", "tls key", absPathValue("tls key")); err != nil {
			return err
		}
	}
	if i < len(args) && args[i] == "--readonly" {
		if err := need("--readonly"); err != nil {
			return err
		}
	}
	if err := need("posix"); err != nil {
		return err
	}
	if i < len(args) && args[i] == "--bucketlinks" {
		if err := need("--bucketlinks"); err != nil {
			return err
		}
	}
	switch {
	case i < len(args) && args[i] == "--sidecar":
		if err := flagValue("--sidecar", "sidecar dir", absPathValue("sidecar dir")); err != nil {
			return err
		}
	case i < len(args) && args[i] == "--nometa":
		if err := need("--nometa"); err != nil {
			return err
		}
	}
	if i < len(args) && args[i] == "--versioning-dir" {
		if err := flagValue("--versioning-dir", "versioning dir", absPathValue("versioning dir")); err != nil {
			return err
		}
	}
	root, err := take("gateway root")
	if err != nil {
		return err
	}
	if err := absPathValue("gateway root")(root); err != nil {
		return err
	}
	if i != len(args) {
		return fmt.Errorf("argv carries %d trailing token(s) outside the pinned shape (next: %q)", len(args)-i, args[i])
	}
	return nil
}

// plainToken validates a flag value that must be a single non-flag token.
func plainToken(what string) func(string) error {
	return func(v string) error {
		switch {
		case v == "":
			return fmt.Errorf("%s must not be empty", what)
		case strings.HasPrefix(v, "-"):
			return fmt.Errorf("%s must not start with '-' (flag-shaped): %q", what, v)
		case strings.ContainsAny(v, " \t\r\n\x00"):
			return fmt.Errorf("%s must not carry whitespace or control characters: %q", what, v)
		}
		return nil
	}
}

// absPathValue validates a flag value that must be an absolute path
// (builder 只发渲染器验过的路径;白名单独立复核同一形状)。
func absPathValue(what string) func(string) error {
	return func(v string) error {
		if !strings.HasPrefix(v, "/") {
			return fmt.Errorf("%s must be an absolute path: %q", what, v)
		}
		return plainToken(what)(v)
	}
}

// parseVersion parses `versitygw --version` output(实机样本,逐字):
//
//	Version  : v1.8.0
//	Build    : fd04bc1df2656298577b82667a4195c77f8c7563
//	BuildTime: 2026-09-04T23:11:49Z
//
// 返回 (version, build, buildTime);形状外输出 typed 拒绝(解析钉死,
// 不猜)。
func parseVersion(out string) (version, build, buildTime string, err error) {
	var versionSeen, buildSeen, timeSeen bool
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, "\r")
		switch {
		case strings.HasPrefix(line, "Version"):
			parts := strings.SplitN(line, ":", 2)
			if len(parts) != 2 {
				return "", "", "", fmt.Errorf("version line %q has no ':' separator", line)
			}
			version = strings.TrimSpace(parts[1])
			versionSeen = true
		case strings.HasPrefix(line, "Build"):
			// 「Build    :」与「BuildTime:」都前缀 Build——先比 BuildTime。
			if strings.HasPrefix(line, "BuildTime") {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) != 2 {
					return "", "", "", fmt.Errorf("build time line %q has no ':' separator", line)
				}
				buildTime = strings.TrimSpace(parts[1])
				timeSeen = true
			} else {
				parts := strings.SplitN(line, ":", 2)
				if len(parts) != 2 {
					return "", "", "", fmt.Errorf("build line %q has no ':' separator", line)
				}
				build = strings.TrimSpace(parts[1])
				buildSeen = true
			}
		}
	}
	if !versionSeen || !buildSeen || !timeSeen {
		return "", "", "", fmt.Errorf("version output misses one of the Version/Build/BuildTime lines: %q", strings.TrimSpace(out))
	}
	return version, build, buildTime, nil
}
