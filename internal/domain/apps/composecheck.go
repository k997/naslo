package apps

// composecheck.go — Compose 文件层预检与薄投影(naslo-bvc;
// architecture.md §7「Compose 模型解析统一经 compose-spec/compose-go/v2
// 窄适配层完成……适配层只承担文件层预检与到内部模型的薄投影,解析失败
// typed 拒绝不进入生命周期通道,引擎读回仍是唯一裁决者」)。
//
// # 接缝形状
//
// ComposePrecheck 是消费者侧小接口(与 Runtime 同款接缝纪律:接口声明
// 在域,实现由装配注入);投影类型(Model/Service 族)是本域自有的产品
// 形状——compose-go 类型不出适配层(internal/integrations/composeparse),
// 也不入本域。生产装配注入 composeparse.Parser;**Config.Compose 为 nil
// 时域内默认构造同款适配器**(默认按 apps.MaxComposeBytes 预算)——裁决
// 是「统一经适配层」,不给任何装配留「忘记接线 = 绕过预检」的口子
// (能力不完整就关闭,lessons 原则 7;域直接 import integrations 的
// 先例:immich.go/jellyfin.go 的策展包)。Config.Compose 仍可注入替身,
// 服务测试的失败路径编排。
//
// # 挂点(票面:ExternalCompose 导入与 Generic 安装预检调用
// composeparse;安装预检 = 端口/卷投影进展示面;drift/生命周期零改动)
//
//   - Install 准入段:Generic(内容 + 参数插值)与 ExternalCompose
//     (用户原文件)在**任何盘面步骤之前**预检——解析失败 typed 拒绝,
//     compose 目录、数据目录、apps 行一概不产生(拒绝即无副作用);
//   - AppCompose 只读投影:装后展示面(端口/数据映射,§7「NAS 只管理
//     ……端口、数据映射」)按需现解析,**不落库**(解析产物不改变 App
//     行模型,6xx.12 §3;展示面读到的是盘面文件此刻的事实,外部改动
//     由既有漂移检测另行呈现)。
//
// # 边界
//
//   - 解析 ≠ 运行授权:预检通过不授权运行;安装后的启动/观察仍走
//     Runtime 端口的引擎读回(写后必观察),预检结论不落库、不进
//     生命周期通道;
//   - Official 应用不经此面:其 compose 由专用集成代码策展生成
//     (jellyfin.go/immich.go),是 NAS 自己的字节,没有用户声明需要
//     预检(通用路径对 Official 的拒绝见 app.go);
//   - 漂移检测(drift.go)零改动:指纹基线仍是源头原文,预检只读。

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/integrations/composeparse"
)

// ComposeInput 是一次预检输入。Path 与 Content 恰一(ExternalCompose
// 导入给 Path;Generic 安装给 Content)。
type ComposeInput struct {
	// Path 是 compose 文件绝对路径(只读;用户原文件不复制不改写)。
	Path string
	// Content 是 compose YAML 原文(放置前的预检;逐字节放置纪律不变)。
	Content string
	// Env 是显式插值值(Generic 安装参数;引擎侧 ≡ compose 同目录 .env)。
	// 插值词典 = 本值 + PATH/HOME 钉定基座,nasd 进程环境一概不参与——
	// 与引擎子进程插值词典同源(naslo-r5mr 裁决,钉测在适配层)。nil 合法。
	Env map[string]string
}

// ComposeService / ComposePort / ComposeVolume / ComposeDependency /
// ComposeHealthcheck 是本域自有的薄投影(适配层 Model 的镜像;域不
// import 适配层类型,消费侧自有形状——与 ServiceState 镜像 provider
// Receipt 同款纪律)。字段语义见 composeparse 包(词源保持引擎原词,
// 不翻译不折算)。
type ComposeService struct {
	Name        string
	Image       string
	Ports       []ComposePort
	Volumes     []ComposeVolume
	DependsOn   []ComposeDependency
	Healthcheck *ComposeHealthcheck
	Profiles    []string
	// NetworkMode/Networks 是网络面投影(naslo-xav5):安装准入门的
	// 跨边界直连判定输入,展示面同批可见。
	NetworkMode string
	Networks    []ComposeNetworkRef
	// 安全姿态投影(naslo-41uf1):特权/能力/共享命名空间声明逐字镜像
	// (composeparse 同名词段),安装准入门的分类输入。非空/true 即
	// 姿态声明。
	Privileged  bool
	CapAdd      []string
	SecurityOpt []string
	Devices     []string
	Pid         string
	Ipc         string
	Uts         string
	UserNSMode  string
	GroupAdd    []string
	Sysctls     []string
}

// ComposeNetworkRef 是一个 service 级网络引用(名字 + 顶层定义的
// external 标记)。
type ComposeNetworkRef struct {
	Name     string
	External bool
}

type ComposePort struct {
	Published string
	Target    int
	Protocol  string
	HostIP    string
}

type ComposeVolume struct {
	Kind     string
	Source   string
	Target   string
	ReadOnly bool
}

type ComposeDependency struct {
	Service   string
	Condition string
	Required  bool
}

type ComposeHealthcheck struct {
	Test        []string
	Interval    time.Duration
	Timeout     time.Duration
	StartPeriod time.Duration
	Retries     uint64
	Disable     bool
}

// ComposeModel 是一份 compose 声明的投影(Services 按名字排序)。
type ComposeModel struct {
	Services []ComposeService
}

// ComposePrecheck 是 Compose 文件层解析的消费者侧接缝:预检 + 薄投影,
// 全部失败 typed(适配层词表:预算 PAYLOAD_TOO_LARGE / 缺席 NOT_FOUND /
// 声明被拒 SCHEMA_INVALID)。
type ComposePrecheck interface {
	Precheck(ctx context.Context, in ComposeInput) (ComposeModel, error)
}

// composePrecheckAdapter 把 composeparse.Parser 适配进 ComposePrecheck
// 并投影为域自有类型(单向映射;解析器类型不出适配层,域类型不进适配层)。
type composePrecheckAdapter struct {
	parser *composeparse.Parser
}

// Precheck 实现 ComposePrecheck。
func (a composePrecheckAdapter) Precheck(ctx context.Context, in ComposeInput) (ComposeModel, error) {
	m, err := a.parser.Parse(ctx, composeparse.Request{
		Path:    in.Path,
		Content: in.Content,
		Env:     in.Env,
	})
	if err != nil {
		return ComposeModel{}, err
	}
	out := ComposeModel{Services: make([]ComposeService, 0, len(m.Services))}
	for _, s := range m.Services {
		svc := ComposeService{
			Name:        s.Name,
			Image:       s.Image,
			Profiles:    s.Profiles,
			NetworkMode: s.NetworkMode,
			Privileged:  s.Privileged,
			CapAdd:      s.CapAdd,
			SecurityOpt: s.SecurityOpt,
			Devices:     s.Devices,
			Pid:         s.Pid,
			Ipc:         s.Ipc,
			Uts:         s.Uts,
			UserNSMode:  s.UserNSMode,
			GroupAdd:    s.GroupAdd,
			Sysctls:     s.Sysctls,
		}
		for _, n := range s.Networks {
			svc.Networks = append(svc.Networks, ComposeNetworkRef{Name: n.Name, External: n.External})
		}
		for _, p := range s.Ports {
			svc.Ports = append(svc.Ports, ComposePort{
				Published: p.Published, Target: p.Target, Protocol: p.Protocol, HostIP: p.HostIP,
			})
		}
		for _, v := range s.Volumes {
			svc.Volumes = append(svc.Volumes, ComposeVolume{
				Kind: v.Kind, Source: v.Source, Target: v.Target, ReadOnly: v.ReadOnly,
			})
		}
		for _, d := range s.DependsOn {
			svc.DependsOn = append(svc.DependsOn, ComposeDependency{
				Service: d.Service, Condition: d.Condition, Required: d.Required,
			})
		}
		if hc := s.Healthcheck; hc != nil {
			svc.Healthcheck = &ComposeHealthcheck{
				Test: hc.Test, Interval: hc.Interval, Timeout: hc.Timeout,
				StartPeriod: hc.StartPeriod, Retries: hc.Retries, Disable: hc.Disable,
			}
		}
		out.Services = append(out.Services, svc)
	}
	return out, nil
}

// precheck 是服务内的接缝取用:nil 默认同款适配器(见文件头接缝形状)。
func (s *Service) precheck() ComposePrecheck {
	if s.compose != nil {
		return s.compose
	}
	return composePrecheckAdapter{parser: composeparse.New(MaxComposeBytes)}
}

// precheckInstall 是 Install 准入段的预检:在任何盘面步骤之前解析声明,
// 失败 typed 透传(适配层已归一本仓词表;拒绝即无副作用——调用方保证
// 本调用先于 compose/.env 落盘与数据目录创建)。返回非空的 deviations
// 清单 = 声明携带了被显式豁免的高危安全姿态(调用方据此落审计;裁决
// naslo-41uf1 C:默认拒绝+显式豁免)。
//
// 网络面准入门(naslo-xav5):「不同应用的容器网络默认互不可达」(§7)
// 的静态可判拒绝点——external:true 网络引用与非默认词形的 network_mode
// 声明是跨应用/跨边界直连,安装(零副作用点)typed 拒绝,不等 Up 后
// 引擎读回腿拒启(拒启不拆除是 naslo-b6o 裁决形态,直连窗口会真实存在
// 到手动 Stop,故准入即拒)。词表收窄见 refuseCrossBoundaryNetworks
// (naslo-lps5:bridge/none 同样拒绝,唯默认词形放行)。
//
// 安全姿态准入门(naslo-41uf1):privileged/cap_add/security_opt/
// devices/pid|ipc|uts 共享/group_add/userns/sysctls 与宿主敏感树 bind
// 默认 typed 拒绝;acceptSecurityDeviations=true 是显式豁免开关(接受
// 事实由调用方落审计)。ownRoots 是本次安装的自有根(compose 目录与
// 数据目录):自有根下的 bind 是应用自身数据面,不算敏感树。
func (s *Service) precheckInstall(ctx context.Context, kind string, in ComposeInput, ownRoots []string, acceptSecurityDeviations bool) ([]string, error) {
	if kind != KindGeneric && kind != KindExternalCompose {
		return nil, nil // Official 的 compose 由集成代码策展,无用户声明可预检
	}
	m, err := s.precheck().Precheck(ctx, in)
	if err != nil {
		return nil, err
	}
	if err := refuseCrossBoundaryNetworks(m); err != nil {
		return nil, err
	}
	deviations := classifySecurityDeviations(m, ownRoots)
	if len(deviations) > 0 && !acceptSecurityDeviations {
		return nil, unadmittedSecurityPostureErr(deviations)
	}
	return deviations, nil
}

// securitySensitiveBindRoots 是宿主 bind 源的敏感树(naslo-41uf1):
// OS/运行时控制面树 + NASlo 自有状态面前缀(Manager/Content 控制库、
// SMB passdb、helper 状态——bind 它们就是把凭据面交给容器)。Media/数据
// 类宿主目录(/srv、/mnt、/home、自定义树)不是敏感树:NAS 应用绑定
// 媒体库是常态用途,操作员在安装预览里逐条可见。恰好等于根或位于其下
// 即命中;自有根(ownRoots)优先豁免。
var securitySensitiveBindRoots = []string{
	"/", "/bin", "/boot", "/dev", "/etc", "/lib", "/lib32", "/lib64",
	"/proc", "/root", "/run", "/sbin", "/sys", "/usr", "/var/run",
	"/var/lib/naslo",
}

// bindSourceSensitive 判定一个解析后的绝对 bind 源是否落在敏感树内
// (path 应已 clean;WithResolvedPaths 保证绝对)。ownRoots 是本次安装
// 的自有根:恰好等于或位于其下的源是应用自身数据面,豁免。
func bindSourceSensitive(path string, ownRoots []string) bool {
	for _, own := range ownRoots {
		if own != "" && (path == own || strings.HasPrefix(path, own+string(filepath.Separator))) {
			return false
		}
	}
	if path == "/" {
		return true
	}
	for _, root := range securitySensitiveBindRoots {
		if root == "/" {
			continue // 已单列精确判定,前缀匹配 "/x" 会误伤一切
		}
		if path == root || strings.HasPrefix(path, root+string(filepath.Separator)) {
			return true
		}
	}
	// NASlo 自有状态面的兄弟目录形态(/var/lib/naslo-smb、
	// -content、-manager 等部署根,SMB_ROOT_DIR=deploy_write_root 钉):
	// 前缀 "/var/lib/naslo" 与 "-"/"/" 两个延伸都算命中。
	if path == "/var/lib/naslo" ||
		strings.HasPrefix(path, "/var/lib/naslo"+string(filepath.Separator)) ||
		strings.HasPrefix(path, "/var/lib/naslo-") {
		return true
	}
	return false
}

// classifySecurityDeviations 分类一份投影中的高危安全姿态声明
// (naslo-41uf1,裁决 C)。返回稳定词形清单(审计与测试的契约;每条
// 以 "service:词形" 起头,服务内多声明合并为一类一条)。特权/能力/
// 设备/sysctls 是引擎级提权面;pid/ipc/uts 共享跨容器边界;group_add
// 可加入宿主特权组(docker/root 组 = 引擎接管);security_opt 可关闭
// seccomp/apparmor;userns_mode:host 关闭用户命名空间隔离;敏感树
// bind 把宿主控制面/NASlo 状态面交给容器。
func classifySecurityDeviations(m ComposeModel, ownRoots []string) []string {
	var out []string
	add := func(word string) {
		for _, w := range out {
			if w == word {
				return
			}
		}
		out = append(out, word)
	}
	for _, svc := range m.Services {
		if svc.Privileged {
			add(svc.Name + ":privileged")
		}
		if len(svc.CapAdd) > 0 {
			add(svc.Name + ":cap_add")
		}
		if len(svc.SecurityOpt) > 0 {
			add(svc.Name + ":security_opt")
		}
		if len(svc.Devices) > 0 {
			add(svc.Name + ":devices")
		}
		if len(svc.GroupAdd) > 0 {
			add(svc.Name + ":group_add")
		}
		if svc.Pid != "" {
			add(svc.Name + ":pid")
		}
		if svc.Ipc != "" {
			add(svc.Name + ":ipc")
		}
		if svc.Uts != "" {
			add(svc.Name + ":uts")
		}
		if svc.UserNSMode != "" {
			add(svc.Name + ":userns_mode")
		}
		if len(svc.Sysctls) > 0 {
			add(svc.Name + ":sysctls")
		}
		for _, v := range svc.Volumes {
			if v.Kind == "bind" && v.Source != "" && bindSourceSensitive(v.Source, ownRoots) {
				add(svc.Name + ":sensitive_bind(" + v.Source + ")")
			}
		}
	}
	return out
}

// unadmittedSecurityPostureErr 是姿态门的 typed 拒绝(428 词形,与
// RollbackGuaranteeAccepted 的「需显式接受」先例同码):逐条列出偏差,
// 点名豁免开关字段。
func unadmittedSecurityPostureErr(deviations []string) error {
	return errs.E(errs.CodePreconditionRequired,
		"the compose declaration uses security-sensitive container settings (privileged capabilities, shared namespaces, host devices, or host control-plane binds); installation is refused until the risk is explicitly accepted",
		"deviations", strings.Join(deviations, ";"), "field", "acceptSecurityDeviations")
}

// refuseUnadmittedSecurityPosture 是直接持模型路径(ExternalCompose 导
// 入分支)的准入腿:已解析模型在手,分类+判定一次完成。
func refuseUnadmittedSecurityPosture(m ComposeModel, ownRoots []string, acceptSecurityDeviations bool) ([]string, error) {
	deviations := classifySecurityDeviations(m, ownRoots)
	if len(deviations) > 0 && !acceptSecurityDeviations {
		return nil, unadmittedSecurityPostureErr(deviations)
	}
	return deviations, nil
}

// refuseCrossBoundaryNetworks 检查投影里的跨边界直连声明:
//   - service 级 networks 引用了顶层标记 external:true 的网络;
//   - network_mode 声明非默认词形(空串)。
//
// 唯默认词形放行:compose 派生项目自有网,应用自身边界内。其余一律
// 拒绝,词表外不猜语义(fail-closed):
//   - host/container:<x>/service:<x> 与旧式网络名词形是跨边界直连;
//   - bridge(naslo-lps5)附着守护进程共享默认网桥(ICC 开),两应用同
//     声明该词形即可互通,且可与任意 docker run 默认容器互通——与
//     external:true 同类越界附着;
//   - none(naslo-lps5)无安全风险,但运行时隔离附着封闭集
//     (providers/container/networks.go)对附着键 "none" 恒拒启——装得起
//     永远起不来。按保守方向与运行时一致安装即拒;none 的豁免
//     (隔离性平凡成立)留待产品裁决,不在本函数静默放行。
func refuseCrossBoundaryNetworks(m ComposeModel) error {
	for _, svc := range m.Services {
		for _, net := range svc.Networks {
			if net.External {
				return errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("app compose service %q references the external network %q; cross-app networks are not admitted (apps are isolated by default)", svc.Name, net.Name),
					"service", svc.Name, "network", net.Name)
			}
		}
		switch svc.NetworkMode {
		case "":
			// 默认词形:compose 派生项目自有网,应用自身边界内。
		case "bridge", "none":
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("app compose service %q declares network_mode %q; only the default word form is admitted (bridge attaches the daemon's shared default bridge across apps; none never passes the runtime isolation closed set and could never start)", svc.Name, svc.NetworkMode),
				"service", svc.Name, "networkMode", svc.NetworkMode)
		default:
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("app compose service %q declares network_mode %q; only the default word form is admitted (host/container/service sharing crosses app isolation)", svc.Name, svc.NetworkMode),
				"service", svc.Name, "networkMode", svc.NetworkMode)
		}
	}
	return nil
}

// AppCompose 是装后展示面的只读投影(§7「端口、数据映射」):现读盘面
// compose 文件、现解析,不落库不缓存。无 compose 面的记录(Official、
// 空 ComposePath)typed 拒绝——能力缺席如实呈现,不投影空壳。解析失败
// typed 透传(外部文件被删/改坏是真实状态,如实上报;本方法不是生命
// 周期通道,失败不影响任何记录)。
func (s *Service) AppCompose(ctx context.Context, uid string) (ComposeModel, error) {
	a, err := s.GetApp(ctx, uid)
	if err != nil {
		return ComposeModel{}, err
	}
	if a.ComposePath == "" {
		return ComposeModel{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("app %s (%s) has no compose declaration to project", uid, a.Kind),
			"uid", uid, "kind", a.Kind)
	}
	return s.precheck().Precheck(ctx, ComposeInput{Path: a.ComposePath})
}
