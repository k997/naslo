package gerbera

// commands.go — 本 Provider 的命令类(naslo-lim.7;编译期注册表纪律,
// argv 白名单钉死参数形态,白名单外在 spawn 之前 typed 拒绝)。两类:
//
//   - 容器生命周期(docker):deploy/stop/state。docker 二进制缺席 →
//     类不注册 → 动词 typed EXEC_CLASS_UNREGISTERED(诚实缺席,不冒充
//     支持);引擎方言闸(EngineGate)在动词之前另行核对(naslo-tp9,
//     复用 providers/container 的探测,本包不修改不重注册它的类)。
//   - 端口占用观察(ss):只读;缺席同上,观察面按「看不全」处理。
//
// 容器内路径常量(config.go)与本文件的挂载 argv 共用同一来源,两侧永不
// 漂移。镜像引用只接受 digest 钉版(plan.Validate 钉死),argv 构造前再
// 过一次渲染门(与 GatewayArgs 的「构造与白名单互钉」同款)。
//
// cancel-safety:deploy/stop 是效果发出型(容器在跑/被删)→ CancelSafe=
// false,被杀一律 EXEC_UNCERTAIN——上层只重观察(docker inspect),
// 永不盲重试(lessons/config-mutation.md §4);state/ss 是纯只读探测
// (杀进程无副作用可证缺失)→ CancelSafe=true。

import (
	"fmt"
	"os/exec"
	"regexp"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// 命令类名(注册表键)。
const (
	// ClassDeploy 部署一个容器代际(docker run -d;host network + ro 挂载)。
	ClassDeploy = "gerbera.ctl.deploy"
	// ClassStop 停止并移除容器(docker rm -f;幂等缺席由调用方结算)。
	ClassStop = "gerbera.ctl.stop"
	// ClassState 读容器状态(docker inspect --format {{json .State}})。
	ClassState = "gerbera.obs.state"
	// ClassSSUDP/ClassSSTCP 是端口占用观察的只读 ss 类。
	ClassSSUDP = "gerbera.obs.ss-udp"
	ClassSSTCP = "gerbera.obs.ss-tcp"
)

// 每类声明的子进程预算(声明即契约,注册期钉死)。
const (
	deployTimeout = 120 * time.Second // run -d + 本地镜像创建;大镜像拉取不在预算内(镜像由装配预拉取)
	stopTimeout   = 30 * time.Second
	stateTimeout  = 15 * time.Second
	ssTimeout     = 10 * time.Second
)

// init 在 docker/ss 可解析时自注册命令类(container.RegisterClasses 同款
// 编译期姿势):生产装配与竖切测试共享同一注册面,无需逐装配点名;缺
// 工具的宿主上类不注册,动词 typed EXEC_CLASS_UNREGISTERED(诚实缺席)。
func init() {
	RegisterClasses(DefaultTools())
}

// Tools 是命令类绑定的绝对路径集(装配期解析注入;空字段 = 工具缺席,
// 对应命令类不注册)。
type Tools struct {
	Docker string
	SS     string
}

// DefaultTools 用 exec.LookPath 解析工具到绝对路径。找不到的工具留空
// (对应类不注册,typed EXEC_CLASS_UNREGISTERED)。
func DefaultTools() Tools {
	return Tools{
		Docker: resolveBinary("docker"),
		SS:     resolveBinary("ss"),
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
// (executil.Register 在 Seal 后 panic——编译期注册表纪律)。已注册同名
// 类:同二进制幂等跳过,异二进制 panic(container.RegisterClasses 同款,
// 装配事实畸形在启动即炸)。
func RegisterClasses(tools Tools) {
	if tools.Docker != "" {
		registerIDEMPOTENT(executil.Class{
			Name:       ClassDeploy,
			Bin:        tools.Docker,
			Args:       deployArgsPolicy,
			Timeout:    deployTimeout,
			CancelSafe: false,
		})
		registerIDEMPOTENT(executil.Class{
			Name:       ClassStop,
			Bin:        tools.Docker,
			Args:       stopArgsPolicy,
			Timeout:    stopTimeout,
			CancelSafe: false,
		})
		registerIDEMPOTENT(executil.Class{
			Name:       ClassState,
			Bin:        tools.Docker,
			Args:       stateArgsPolicy,
			Timeout:    stateTimeout,
			CancelSafe: true,
		})
	}
	if tools.SS != "" {
		registerIDEMPOTENT(executil.Class{
			Name:       ClassSSUDP,
			Bin:        tools.SS,
			Args:       executil.ExactArgs("-lunp"),
			Timeout:    ssTimeout,
			CancelSafe: true,
		})
		registerIDEMPOTENT(executil.Class{
			Name:       ClassSSTCP,
			Bin:        tools.SS,
			Args:       executil.ExactArgs("-lnp"),
			Timeout:    ssTimeout,
			CancelSafe: true,
		})
	}
}

// registerIDEMPOTENT 是 RegisterClasses 的幂等注册腿(同形状重注册跳过,
// 异形状 panic——装配漂移在启动即炸)。
func registerIDEMPOTENT(c executil.Class) {
	if existing, ok := executil.Lookup(c.Name); ok {
		if existing.Bin != c.Bin {
			panic(fmt.Sprintf("gerbera: class %q is already registered for binary %q; refusing to keep it silently under %q",
				c.Name, existing.Bin, c.Bin))
		}
		return
	}
	executil.Register(c)
}

// containerNameRe 是容器名的保守形状(docker 自己允许更宽;NAS 侧取保守
// 子集——名字由 UID 派生,构造面保证,这里只做白名单的形状核。UID 的
// 22 字符段是登记面铸造的 base64url 字母表 [A-Za-z0-9_-])。
var containerNameRe = regexp.MustCompile(`^naslo-gerbera-pin-[A-Za-z0-9_-]{22}$`)

// nameShape 是 stop/state 类的容器名槽说明(名字形状核在 policy 内,
// 名字派生规则的单点在 ContainerName)。

// StopArgs 构造 stop 类的 argv(与 stopArgsPolicy 互钉)。
func StopArgs(name string) ([]string, error) {
	if !containerNameRe.MatchString(name) {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("gerbera stop: container name %q is outside the pinned shape", name), "name", name)
	}
	return []string{"rm", "-f", name}, nil
}

// StateArgs 构造 state 类的 argv(与 stateArgsPolicy 互钉)。
func StateArgs(name string) ([]string, error) {
	if !containerNameRe.MatchString(name) {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("gerbera state: container name %q is outside the pinned shape", name), "name", name)
	}
	return []string{"inspect", "--format", "{{json .State}}", name}, nil
}

// stopArgsPolicy 是 stop 类的 argv 白名单:[rm -f <naslo-gerbera-pin-*>]。
func stopArgsPolicy(args []string) error {
	if len(args) != 3 || args[0] != "rm" || args[1] != "-f" || !containerNameRe.MatchString(args[2]) {
		return fmt.Errorf("stop argv must be [rm -f <naslo-gerbera-pin-*>], got %q", args)
	}
	return nil
}

// stateArgsPolicy 是 state 类的 argv 白名单:
// [inspect --format {{json .State}} <naslo-gerbera-pin-*>]。
func stateArgsPolicy(args []string) error {
	if len(args) != 4 || args[0] != "inspect" || args[1] != "--format" ||
		args[2] != "{{json .State}}" || !containerNameRe.MatchString(args[3]) {
		return fmt.Errorf("state argv must be [inspect --format {{json .State}} <naslo-gerbera-pin-*>], got %q", args)
	}
	return nil
}

// ContainerName 从实例 UID 派生容器名(确定性;同 UID 恒同名——重建/restart
// 后按名字找到同一容器;名字是定位词,不是身份证据,§3.2)。
func ContainerName(instanceUID string) (string, error) {
	const prefix = "pin-"
	if len(instanceUID) != 26 || !strings.HasPrefix(instanceUID, prefix) {
		return "", errs.E(errs.CodeSchemaInvalid,
			"gerbera container name requires the registry-minted instance id (pin-* prefix, 26 characters)",
			"uid", instanceUID)
	}
	return "naslo-gerbera-" + instanceUID, nil
}

// DeployArgs 构造 deploy 类的 argv(与 deployArgsPolicy 互钉:构造器产出
// 的形状必须过白名单,白名单外的形状必须被拒)。挂载恒 ro(内容源引用
// 的「ro」按构造成立,无谎报面);config 以只读文件挂载到官方 CMD 的
// 固定路径;data 目录挂载到容器 home;host network 是 SSDP 组播的实测
// 形态;IMAGE_PORT 是部署端口的单一注入点(实测 CLI --port 压过 config
// <port>,构造面保证 env 与 config 同值)。
func DeployArgs(name string, in ConfigInput, configHostPath, dataHostDir string) ([]string, error) {
	if !containerNameRe.MatchString(name) {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("gerbera deploy: container name %q is outside the pinned shape", name), "name", name)
	}
	if err := in.Validate(); err != nil {
		return nil, err
	}
	if err := validateHostPath(configHostPath); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("gerbera deploy: config host path: %v", err), "path", configHostPath)
	}
	if err := validateHostPath(dataHostDir); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("gerbera deploy: data host dir: %v", err), "path", dataHostDir)
	}
	args := []string{
		"run", "-d",
		"--name", name,
		"--network", "host",
		"-v", configHostPath + ":" + ContainerConfigPath + ":ro",
		"-v", dataHostDir + ":" + ContainerHome,
		"-e", fmt.Sprintf("IMAGE_PORT=%d", in.Port),
	}
	for _, s := range in.Sources {
		args = append(args, "-v", s.HostPath+":"+ContainerSourceRoot+"/"+s.Name+":ro")
	}
	args = append(args, in.Image)
	return args, nil
}

// deployArgsPolicy 是 deploy 类的 argv 白名单:钉死旗标序(run -d --name
// <name> --network host -v <config ro> -v <data> -e IMAGE_PORT=<port>
// [-v <source ro>…] <digest-pinned image>),每个槽逐一核对。
func deployArgsPolicy(args []string) error {
	fail := func(why string) error {
		return fmt.Errorf("deploy argv must be [run -d --name <naslo-gerbera-pin-*> --network host -v <config:%s:ro> -v <data:%s> -e IMAGE_PORT=<port> [-v <host:%s/<name>:ro>...] <image>]: %s",
			ContainerConfigPath, ContainerHome, ContainerSourceRoot, why)
	}
	i := 0
	take := func(what string) (string, error) {
		if i >= len(args) {
			return "", fail("missing " + what)
		}
		v := args[i]
		i++
		return v, nil
	}
	for _, lit := range []string{"run", "-d", "--name"} {
		v, err := take(lit)
		if err != nil || v != lit {
			return fail(fmt.Sprintf("expected %q, got %q", lit, v))
		}
	}
	name, err := take("container name")
	if err != nil {
		return err
	}
	if !containerNameRe.MatchString(name) {
		return fail("container name outside the pinned shape")
	}
	for _, lit := range []string{"--network", "host", "-v"} {
		v, err := take(lit)
		if err != nil || v != lit {
			return fail(fmt.Sprintf("expected %q, got %q", lit, v))
		}
	}
	configMount, err := take("config mount")
	if err != nil {
		return err
	}
	if !strings.HasSuffix(configMount, ":"+ContainerConfigPath+":ro") || strings.Count(configMount, ":") != 2 {
		return fail("config mount is not <host>:" + ContainerConfigPath + ":ro")
	}
	if v, err := take("-v"); err != nil || v != "-v" {
		return fail("expected -v before the data mount")
	}
	dataMount, err := take("data mount")
	if err != nil {
		return err
	}
	if !strings.HasSuffix(dataMount, ":"+ContainerHome) || strings.Count(dataMount, ":") != 1 {
		return fail("data mount is not <host>:" + ContainerHome)
	}
	if v, err := take("-e"); err != nil || v != "-e" {
		return fail("expected -e before IMAGE_PORT")
	}
	envv, err := take("IMAGE_PORT env")
	if err != nil {
		return err
	}
	var port int
	if _, err := fmt.Sscanf(envv, "IMAGE_PORT=%d", &port); err != nil || port < MinPort || port > 65535 {
		return fail("IMAGE_PORT env is not IMAGE_PORT=<port 49152..65535>")
	}
	for {
		if i >= len(args) {
			return fail("missing image reference")
		}
		if args[i] == "-v" {
			i++
			mount, err := take("source mount")
			if err != nil {
				return err
			}
			if strings.Count(mount, ":") != 2 || !strings.HasSuffix(mount, ":ro") ||
				!strings.Contains(mount, ":"+ContainerSourceRoot+"/") {
				return fail("source mount is not <host>:" + ContainerSourceRoot + "/<name>:ro")
			}
			continue
		}
		break
	}
	image, err := take("image reference")
	if err != nil {
		return err
	}
	if !imageRefRe.MatchString(image) {
		return fail("image reference is not the digest-pinned form gerbera/gerbera@sha256:<64hex>")
	}
	if i != len(args) {
		return fail("trailing arguments after the image reference")
	}
	return nil
}
