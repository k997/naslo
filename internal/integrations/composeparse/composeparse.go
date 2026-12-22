package composeparse

// composeparse.go — 解析入口与薄投影(naslo-bvc)。Parser 是唯一类型,
// Request 是唯一输入面(Path 或 Content 恰一),Model 是唯一产出面——
// compose-go 的 types.Project/ServiceConfig/errdefs 绝不出包(裁决见
// doc.go;评估报告 §4「对外只暴露 Naslo 自有的薄投影类型」)。
//
// 引擎镜像语义(预检要预演引擎将做的事,providers/container 以
// `compose -f <file> -p <project> up` 拉起、项目目录 = compose 文件
// 所在目录,argv.go 钉死的形状):
//   - 插值词典与引擎子进程同源(naslo-r5mr 裁决):显式 Env(安装
//     参数,引擎侧 ≡ compose 同目录 .env)+ PATH/HOME 钉定基座
//     (executil 最小显式环境,子进程恒携带、压过 .env)。调用进程
//     (nasd)的其余环境键一概不进——引擎子进程继承面为零,预检不
//     镜像它;一致性由引擎子进程形状对拍钉测钉住
//     (TestEngineCrossCheckSubprocessInterpolationParity);
//   - 本层不读项目目录 .env(compose-go cli 未传 WithEnvFiles/
//     WithDotEnv,v2.16.1 无自动装载)。Generic 安装的同源性由
//     Request.Env ≡ 引擎侧落盘的 .env 承担;External 模式下用户 .env
//     引擎读而本层不读,是已声明边界(TestProjectDotenvNotRead 钉住,
//     不是无声失真);
//   - profiles = 词典内 COMPOSE_PROFILES(WithDefaultProfiles 零参
//     形态)——引擎子进程同样只能经 .env 拿到它,与不带 --profile 的
//     up 一致;被 profiles 排除的服务进 compose-go 的 DisabledServices,
//     不进投影(引擎 up 也不会跑它);
//   - WithResolvedPaths:相对 bind 路径解析为绝对路径(引擎同款),
//     投影里 Source 是用户可读的最终宿主路径。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"time"

	"github.com/compose-spec/compose-go/v2/cli"
	"github.com/compose-spec/compose-go/v2/types"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// DefaultMaxBytes 是预算缺省值(与 apps 域 MaxComposeBytes 同款 1 MiB
// 形状:有界数据面,越界的"compose 文件"在信封之外)。消费方(apps 域)
// 显式传自己的预算常量,保证两处预算由同一来源驱动。
const DefaultMaxBytes = 1 << 20

// Parser 是窄适配层的唯一入口类型。零值不可用(预算 0 会被 New 纠正,
// 直接构造零值是调用方错误);方法安全供并发使用(无可变状态)。
type Parser struct {
	maxBytes int
}

// New 构建解析器。maxBytes 是主 compose 文件的字节预算(前置,先于任何
// 解析读入);0 取 DefaultMaxBytes,负值是调用方错误(typed INTERNAL)。
func New(maxBytes int) *Parser {
	if maxBytes == 0 {
		maxBytes = DefaultMaxBytes
	}
	return &Parser{maxBytes: maxBytes}
}

// Request 是一次解析请求。Path 与 Content 恰一(两者都给或都不给是
// typed SCHEMA_INVALID——调用方错误,不是解析失败)。
type Request struct {
	// Path 是 compose 文件绝对路径(ExternalCompose 导入:用户原文件,
	// 只读)。相对路径拒绝(域层准入同款形状纪律)。
	Path string
	// Content 是 compose YAML 原文(Generic 安装:内容在手、文件未落)。
	// 解析期写入临时目录(0700/0600,即用即删)——include/extends 的
	// 相对引用在该目录解析,引用缺席文件会 typed 拒绝(Generic 安装
	// 只托管单个 compose 文件,跨文件引用在预检期如实不可解析)。
	Content string
	// Env 是显式插值值(安装参数;引擎侧 ≡ compose 同目录 .env)。插值
	// 词典 = 本值 + PATH/HOME 钉定基座(executil),调用进程环境一概
	// 不参与——与引擎子进程插值词典同源(naslo-r5mr 裁决,见 mergeEnv)。
	// nil 合法(纯声明默认)。
	Env map[string]string
}

// Model 是一份 compose 声明的薄投影(安装预检展示面所需子集;字段按
// apps 域消费需要定,不搬运全量 Project)。
type Model struct {
	// Services 是启用的服务(被 profiles 排除的不在内),按名字排序
	// (compose-go 的 Services 是 map;投影排序保证同一文件同一投影)。
	Services []Service `json:"services"`
}

// Service 是一个服务声明。
type Service struct {
	Name  string `json:"name"`
	Image string `json:"image,omitempty"`
	// Ports/Volumes 保持声明顺序(compose-go 归一后的 slice 序)。
	Ports       []Port       `json:"ports,omitempty"`
	Volumes     []Volume     `json:"volumes,omitempty"`
	DependsOn   []Dependency `json:"dependsOn,omitempty"`
	Healthcheck *Healthcheck `json:"healthcheck,omitempty"`
	// Profiles 是该服务声明的 profiles 词(空 = 无条件启用)。
	Profiles []string `json:"profiles,omitempty"`
	// NetworkMode 是 service 级 network_mode 声明逐字投影("" = 未声明)。
	// host/container:<x>/service:<x> 等非 bridge/none 值是跨边界直连
	// 声明——安装预检按词拒绝(naslo-xav5);引擎读回仍是运行时唯一
	// 裁决者,两层不冲突。
	NetworkMode string `json:"networkMode,omitempty"`
	// Networks 是 service 级网络引用(名字排序,同一文件同一投影)。
	// External 标记来自顶层 networks 定义;external 引用是跨应用直连
	// 声明,安装预检拒绝(naslo-xav5)。
	Networks []NetworkRef `json:"networks,omitempty"`
	// --- 安全姿态投影(naslo-41uf1)---
	// 特权/能力/共享命名空间声明逐字投影,安装准入门的分类输入。词源
	// 保持引擎原词;非空即姿态声明(默认拒绝,显式豁免开关见 apps 域
	// AcceptSecurityDeviations)。Sysctls 是 "k=v" 串排序(同一文件同一
	// 投影);Devices 是 "source[:target[:perms]]" 声明串逐字。
	Privileged  bool     `json:"privileged,omitempty"`
	CapAdd      []string `json:"capAdd,omitempty"`
	SecurityOpt []string `json:"securityOpt,omitempty"`
	Devices     []string `json:"devices,omitempty"`
	Pid         string   `json:"pid,omitempty"`
	Ipc         string   `json:"ipc,omitempty"`
	Uts         string   `json:"uts,omitempty"`
	UserNSMode  string   `json:"userNsMode,omitempty"`
	GroupAdd    []string `json:"groupAdd,omitempty"`
	Sysctls     []string `json:"sysctls,omitempty"`
}

// NetworkRef 是一个 service 级网络引用:名字 + 该名字在顶层 networks
// 定义里的 external 标记(顶层缺席 = compose 默认创建的网络,非 external)。
type NetworkRef struct {
	Name     string `json:"name"`
	External bool   `json:"external,omitempty"`
}

// Port 是一个端口声明(Published 逐字保留:单端口或区间串,如
// "8080" 或 "8080-8089";Target 是容器侧端口)。
type Port struct {
	Published string `json:"published,omitempty"`
	Target    int    `json:"target"`
	// Protocol 是 tcp/udp(loader 对短语法补默认 tcp)。
	Protocol string `json:"protocol,omitempty"`
	// HostIP 是可选的宿主绑定地址("" = 全部接口)。
	HostIP string `json:"hostIp,omitempty"`
}

// Volume 是一个卷声明。Kind 是 compose 词(bind|volume|tmpfs|npipe|
// cluster);bind 的 Source 是解析后的绝对宿主路径(WithResolvedPaths,
// 引擎同款);named volume 的 Source 是卷名。
type Volume struct {
	Kind     string `json:"kind"`
	Source   string `json:"source,omitempty"`
	Target   string `json:"target"`
	ReadOnly bool   `json:"readOnly,omitempty"`
}

// Dependency 是一个 depends_on 声明。
type Dependency struct {
	Service string `json:"service"`
	// Condition 是引擎词(service_started|service_healthy|
	// service_completed_successfully;空 = 引擎默认 started)。
	Condition string `json:"condition,omitempty"`
	// Required 如实搬运声明(compose 词:默认 true,false = 仅尽力)。
	Required bool `json:"required"`
}

// Healthcheck 是一个 healthcheck 声明(nil = 未声明)。时长零值 =
// 未声明(compose-go 的 *Duration 缺省投影;字面 0 时长的声明与未声明
// 在展示面折叠——引擎对两者的运行语义相同)。Retries 零值同款。
type Healthcheck struct {
	Test        []string      `json:"test,omitempty"`
	Interval    time.Duration `json:"interval,omitempty"`
	Timeout     time.Duration `json:"timeout,omitempty"`
	StartPeriod time.Duration `json:"startPeriod,omitempty"`
	Retries     uint64        `json:"retries,omitempty"`
	Disable     bool          `json:"disable,omitempty"`
}

// Parse 装载并校验一份 compose 声明,返回薄投影。全部失败 typed:
// 预算越界 PAYLOAD_TOO_LARGE;主文件缺席 NOT_FOUND;其余一切"声明未被
// 解析器接受"(schema 违规、插值失败、include/extends 不可解析、
// 循环依赖、无 image 无 build……)归 SCHEMA_INVALID 并逐字携带解析器
// 原因(errdefs 判定面粗,统一归一是评估报告已记的适配层职责)。
func (p *Parser) Parse(ctx context.Context, req Request) (Model, error) {
	if p.maxBytes < 0 {
		return Model{}, errs.E(errs.CodeInternal, "composeparse: negative byte budget")
	}
	path := req.Path
	if req.Content != "" {
		if path != "" {
			return Model{}, errs.E(errs.CodeSchemaInvalid,
				"composeparse: Path and Content are mutually exclusive")
		}
		tmp, err := p.materialize(req.Content)
		if err != nil {
			return Model{}, err
		}
		defer func() { _ = os.RemoveAll(tmp) }()
		path = filepath.Join(tmp, "compose.yaml")
	}
	if path == "" {
		return Model{}, errs.E(errs.CodeSchemaInvalid,
			"composeparse: one of Path or Content is required")
	}
	if !filepath.IsAbs(path) {
		return Model{}, errs.E(errs.CodeSchemaInvalid,
			"composeparse: compose path must be absolute", "path", path)
	}
	if err := p.checkBudget(path, req.Content); err != nil {
		return Model{}, err
	}

	opts, err := cli.NewProjectOptions([]string{path},
		cli.WithEnv(mergeEnv(req.Env)), // 插值词典与引擎子进程同源(naslo-r5mr)
		cli.WithResolvedPaths(true),
		cli.WithDefaultProfiles(), // 词典内 COMPOSE_PROFILES,与无 --profile 的 up 一致
	)
	if err != nil {
		return Model{}, normalize(path, err)
	}
	project, err := opts.LoadProject(ctx)
	if err != nil {
		return Model{}, normalize(path, err)
	}
	return projectModel(project), nil
}

// materialize 把 Content 写进即用即删的临时目录(目录 0700、文件 0600
// ——compose 声明常携带敏感值,与 apps 域放置纪律同规)。预算在落盘
// 之前先行拒绝(前置,不给越界字节碰盘面的机会)。
func (p *Parser) materialize(content string) (string, error) {
	if len(content) > p.maxBytes {
		return "", errs.E(errs.CodePayloadTooLarge,
			budgetMessage(p.maxBytes))
	}
	dir, err := os.MkdirTemp("", "naslo-composeparse-*")
	if err != nil {
		return "", fmt.Errorf("composeparse: create parse temp dir: %w", err)
	}
	if err := os.Chmod(dir, 0o700); err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("composeparse: restrict parse temp dir: %w", err)
	}
	file := filepath.Join(dir, "compose.yaml")
	if err := os.WriteFile(file, []byte(content), 0o600); err != nil {
		_ = os.RemoveAll(dir)
		return "", fmt.Errorf("composeparse: write parse temp file: %w", err)
	}
	return dir, nil
}

// checkBudget 前置主文件字节预算(Path 模式:stat 尺寸先于任何读入;
// Content 模式在 materialize 已查,这里对空 Content 兜底零长)。
func (p *Parser) checkBudget(path, content string) error {
	if content != "" {
		return nil
	}
	info, err := os.Stat(path)
	if err != nil {
		if os.IsNotExist(err) {
			return errs.E(errs.CodeNotFound, "compose file does not exist", "path", path)
		}
		return fmt.Errorf("composeparse: stat compose file %s: %w", path, err)
	}
	if !info.Mode().IsRegular() {
		return errs.E(errs.CodeSchemaInvalid, "compose path is not a regular file", "path", path)
	}
	if info.Size() > int64(p.maxBytes) {
		return errs.E(errs.CodePayloadTooLarge, budgetMessage(p.maxBytes), "path", path)
	}
	return nil
}

// mergeEnv 构造预检插值词典,与引擎子进程的实际环境同源(naslo-r5mr
// 裁决):引擎(nasd 经 executil 拉起的 docker compose)的插值词典 =
// 子进程 env(executil 最小显式环境:PATH/HOME 钉定值,继承面为零)
// ⊕ 引擎侧 .env(fill-in;compose CLI WithOsEnv 先于 WithDotEnv,子进程
// env 压过 .env)。镜像之:词典 = 显式 Env(安装参数,引擎侧 ≡ 同目录
// .env)+ PATH/HOME 钉定基座(压过显式 Env,同一优先级)。调用进程的
// 其余环境键一概不进——旧实现整表 os.Environ() 覆盖,让预检展示与导入
// 审计摘要随宿主环境漂移,进程键还会反向制造假阳/假阴:同名键喂进
// ${VAR:?required} 让预检放行引擎必拒的声明,同名键顶进发布端口又让
// 预检报引擎不会给的错(对拍钉测红实录;引擎读回是唯一裁决,失真不
// 越权,但展示与审计的读面必须与裁决者同源)。已知残余边界:类白名单
// 键 DOCKER_HOST
// 是装配事实,本层不可见(nasd 装配当前不传),引用它的声明在非默认
// 引擎端点装配下两侧可失真——落档于票 naslo-r5mr。
// 返回 KEY=VALUE 形态(cli.WithEnv 的输入)。
func mergeEnv(env map[string]string) []string {
	merged := make(map[string]string, len(env)+2)
	for k, v := range env {
		merged[k] = v
	}
	// 钉定基座:引擎子进程恒携带,压过显式 Env(引擎侧子进程 env > .env)。
	merged["PATH"] = executil.DefaultChildPATH
	merged["HOME"] = executil.ChildHOME()
	keys := make([]string, 0, len(merged))
	for k := range merged {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	out := make([]string, 0, len(keys))
	for _, k := range keys {
		out = append(out, k+"="+merged[k])
	}
	return out
}

// projectModel 是 types.Project → Model 的单向映射(compose-go 类型
// 不出包的唯一出口;map 全部排序,同一文件同一投影)。
func projectModel(project *types.Project) Model {
	names := make([]string, 0, len(project.Services))
	for name := range project.Services {
		names = append(names, name)
	}
	sort.Strings(names)
	model := Model{Services: make([]Service, 0, len(names))}
	for _, name := range names {
		svc := projectService(name, project.Services[name])
		svc.NetworkMode = project.Services[name].NetworkMode
		netNames := make([]string, 0, len(project.Services[name].Networks))
		for netName := range project.Services[name].Networks {
			netNames = append(netNames, netName)
		}
		sort.Strings(netNames)
		for _, netName := range netNames {
			ref := NetworkRef{Name: netName}
			if def, ok := project.Networks[netName]; ok {
				ref.External = bool(def.External)
			}
			svc.Networks = append(svc.Networks, ref)
		}
		model.Services = append(model.Services, svc)
	}
	return model
}

func projectService(name string, svc types.ServiceConfig) Service {
	out := Service{
		Name:        name,
		Image:       svc.Image,
		Profiles:    svc.Profiles,
		Privileged:  svc.Privileged,
		CapAdd:      svc.CapAdd,
		SecurityOpt: svc.SecurityOpt,
		Pid:         svc.Pid,
		Ipc:         svc.Ipc,
		Uts:         svc.Uts,
		UserNSMode:  svc.UserNSMode,
		GroupAdd:    svc.GroupAdd,
	}
	for _, dev := range svc.Devices {
		out.Devices = append(out.Devices, dev.Source+":"+dev.Target+":"+dev.Permissions)
	}
	if len(svc.Sysctls) > 0 {
		keys := make([]string, 0, len(svc.Sysctls))
		for k := range svc.Sysctls {
			keys = append(keys, k)
		}
		sort.Strings(keys)
		for _, k := range keys {
			out.Sysctls = append(out.Sysctls, k+"="+svc.Sysctls[k])
		}
	}
	for _, port := range svc.Ports {
		out.Ports = append(out.Ports, Port{
			Published: port.Published,
			Target:    int(port.Target),
			Protocol:  port.Protocol,
			HostIP:    port.HostIP,
		})
	}
	for _, vol := range svc.Volumes {
		out.Volumes = append(out.Volumes, Volume{
			Kind:     vol.Type,
			Source:   vol.Source,
			Target:   vol.Target,
			ReadOnly: vol.ReadOnly,
		})
	}
	for depName, dep := range svc.DependsOn {
		out.DependsOn = append(out.DependsOn, Dependency{
			Service:   depName,
			Condition: dep.Condition,
			Required:  dep.Required,
		})
	}
	sort.Slice(out.DependsOn, func(i, j int) bool {
		return out.DependsOn[i].Service < out.DependsOn[j].Service
	})
	if hc := svc.HealthCheck; hc != nil {
		out.Healthcheck = &Healthcheck{
			Test:    hc.Test,
			Disable: hc.Disable,
		}
		if hc.Timeout != nil {
			out.Healthcheck.Timeout = time.Duration(*hc.Timeout)
		}
		if hc.Interval != nil {
			out.Healthcheck.Interval = time.Duration(*hc.Interval)
		}
		if hc.StartPeriod != nil {
			out.Healthcheck.StartPeriod = time.Duration(*hc.StartPeriod)
		}
		if hc.Retries != nil {
			out.Healthcheck.Retries = *hc.Retries
		}
	}
	return out
}

func budgetMessage(max int) string {
	return fmt.Sprintf("compose file exceeds the %d-byte budget", max)
}
