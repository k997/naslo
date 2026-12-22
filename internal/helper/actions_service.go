package helper

// svc 动作族——按 init 系统分派的原生服务生命周期执行腿（naslo-50r）。
//
// 能力面 = qna 05 B.4 的 Service Adapter 词表 status/start/stop/restart/
// reload/enable/disable（naslo-lim.6 只裁决了 start/stop；restart/reload/
// enable/disable 与非 systemd init 进 v1 由 naslo-50r 用户裁决补齐，
// Windows SCM 除外——模型可接入性之外的完整实现不属要求）。各 init 按
// 自己的词形实现同一个 wire 族：
//
//	systemd  systemctl <verb> <unit.service>（现状，argv 逐字不变）
//	         status/list 不进 helper——providers/native 的
//	         nativesvc.is-active/is-enabled 观察类是唯一结算面（qna 05
//	         B.6：普通权限可完成的读取不进 helper；本族不再造第二个
//	         结算面），systemd 宿主上这两词不注册。
//	OpenRC   rc-service <svc> <verb>（rc-service 的词序是「服务在前、
//	         动词在后」——与 systemctl 相反，实机钉）；enable/disable 走
//	         rc-update add/del <svc> default；列表 rc-status --all；状态
//	         读回 rc-service <svc> status。
//	runit    sv <verb> /var/service/<svc>（up/down 的等待形 start/stop/
//	         restart）；enable/disable 是「服务目录里的软链进出」——ln/rm
//	         精确 argv（runit 没有 enable 命令，ln 到 /var/service 词形即
//	         enable，Void 实机钉）；列表 = 服务目录枚举（进程内直做，
//	         fstab 族读 /etc/fstab 同款受控读）；状态读回 sv status。
//	         reload 不注册——sv 词表（up/down/status/once/pause/cont/hup/
//	         alarm/int/quit/term/kill/exit/reset/restart/shutdown/start/
//	         stop）没有统一 reload 语义，hup 只是信号原语、是否等价
//	         reload 由各 daemon 自定义，替它裁决即猜测；capability 面按
//	         init 如实收窄，调用得到 unknown-action。
//
// wire 形状：动作名族前缀 svc.unit.* 对三个 init 一致（族身份稳定，
// nasd 侧不感知 init 分派——发行版 Profile 只组合默认实现，helper 按
// init 探测自动选词形）。payload 的 unit 字段按 init 词形校验：
// systemd 必须以 .service 结尾（ValidateUnitName），OpenRC/runit 是裸
// 服务名（ValidateBareServiceName）——名字必须与宿主服务名逐字一致，
// 帮调用方补/剥后缀是猜测，不做。
//
// 与 network 族相同的三处刻意裁决（systemd 现状注释逐字保留）：
//
//   - 无 pre-spawn 物理门：unit start/stop 没有文件系统破坏半径；服务
//     名词形门（ValidateUnitName/ValidateBareServiceName）+ provider 侧
//     的存在性观察是全部前门。init 工具对不存在/不可启动服务的拒绝是
//     观察到的非零退出，如实上报，不做猜测性预检。
//   - 无 probe 读回腿：启停 exit 0 不是生效证据（原则 1），结算通道是
//     调用方既有观察面（systemd = providers/native 的 is-active 重观察；
//     OpenRC/runit = 本族 svc.unit.status 读回，实机词形钉死的封闭词
//     表）——单一结算通道，本族不造第二个结算面。
//   - 幂等语义诚实钉死：零重试。init 工具的非零退出是观察到的失败终
//     态（INVOCATION_FAILED）；超时/收割失败是 UNCERTAIN——效应是否发
//     生不可证明，调用方以重观察结算，绝不盲重试。
//
// 注册边界：boot 期 init 探测（initsys.go DetectInit）决定实现族；族内
// 工具缺席则该词组不注册（Types() 即边界陈述）。探测不出 init = 整族
// 不注册——不默认 systemd（诚实缺席）。

import (
	"context"
	"fmt"
	"os"
	"sort"
	"strings"
	"time"
)

// 动作名（wire-stable）：systemd 两动词沿用既有名（naslo-lim.6 起的
// 消费者零漂移）；其余动词 naslo-50r 裁决入族。
const (
	ActionSvcUnitStart   = "svc.unit.start"
	ActionSvcUnitStop    = "svc.unit.stop"
	ActionSvcUnitRestart = "svc.unit.restart"
	ActionSvcUnitReload  = "svc.unit.reload"
	ActionSvcUnitEnable  = "svc.unit.enable"
	ActionSvcUnitDisable = "svc.unit.disable"
	ActionSvcUnitStatus  = "svc.unit.status" // 只读：状态读回（词事实）
	ActionSvcUnitList    = "svc.unit.list"   // 只读：服务列表（发现面）
)

// ReasonSvcUnitNameInvalid 是 nasd 侧适配的拒绝 token：服务名不是本族
// 词形（Details["reason"]；providers/native 侧消费同一 token，单一定义
// 源在本包）。
const ReasonSvcUnitNameInvalid = "SERVICE_UNIT_NAME_INVALID"

// svcFamilyTimeout 是写动作声明的子进程预算：init 工具的启停等待服务
// 进入目标态（service 型可达数秒）；60s 覆盖常规单元——超时杀组按
// UNCERTAIN 上报，结算归调用方重观察。
const svcFamilyTimeout = 60 * time.Second

// svcReadTimeout 是只读动作（状态/列表）的子进程预算：单次查询毫秒
// 级，15s 对慢宿主宽裕（与 providers/native observeTimeout 同预算）。
const svcReadTimeout = 15 * time.Second

// UnitPayload 是 svc.unit.* 写动作与状态读回的 typed payload：一个服务
// 名（systemd=unit.service 词形；OpenRC/runit=裸服务名）。词形门见
// ValidateUnitName / ValidateBareServiceName。
type UnitPayload struct {
	Unit string `json:"unit"`
}

// ListPayload 是 svc.unit.list 的 typed payload：空对象（本动作不携带
// 参数；严格解码仍要求 wire 上是 {}）。
type ListPayload struct{}

// SvcStatusResult 是 svc.unit.status 的结果：状态词逐字 + 是否在封闭词
// 表内。词是事实，不折算成产品状态词（§7 基本状态靠观察呈现）；词表
// 外 = Known=false 如实呈现（不猜）。
type SvcStatusResult struct {
	Unit  string `json:"unit"`
	Word  string `json:"word"`
	Known bool   `json:"known"`
}

// SvcUnitListEntry 是服务列表的一项：Name 是宿主服务名（逐字），
// Word 是即时状态词（OpenRC rc-status --all 附带；runit 目录枚举无状
// 语义——如实省略），Runlevel 是 OpenRC 的 runlevel 节名（runit 如实
// 省略）。
type SvcUnitListEntry struct {
	Name     string `json:"name"`
	Word     string `json:"word,omitempty"`
	Runlevel string `json:"runlevel,omitempty"`
}

// SvcUnitListResult 是 svc.unit.list 的结果（升序确定性序；空集归一为
// []，诚实缺席不是 null）。
type SvcUnitListResult struct {
	Units []SvcUnitListEntry `json:"units"`
}

// ServiceTools 携带全 init 的工具绝对路径（参数化常量，部署可覆盖）。
// 本宿主用不到的 init 其字段留零值即可——init 探测决定消费哪一组。
type ServiceTools struct {
	SystemctlTool string // systemd：systemctl
	RcServiceTool string // OpenRC：rc-service（start/stop/restart/reload/status）
	RcUpdateTool  string // OpenRC：rc-update（enable/disable）
	RcStatusTool  string // OpenRC：rc-status（list）
	SvTool        string // runit：sv（start/stop/restart/status）
	RmTool        string // runit：rm（disable = 软链出服务目录）
	LnTool        string // runit：ln（enable = 软链入服务目录）
	// RunitServiceDir 是 runit 的运行服务目录（enable 的目标/disable 的
	// 对象；Void 实测 /var/service -> ../run/runit/runsvdir/current）。
	RunitServiceDir string
	// RunitSourceDir 是 runit 的服务定义根（enable 的软链源；Void 实测
	// /etc/sv）。空 = 注册期回落默认。
	RunitSourceDir string
}

// runit 服务目录默认（Void 20250202 实机词形；部署可覆盖）。
const (
	DefaultRunitServiceDir = "/var/service"
	DefaultRunitSourceDir  = "/etc/sv"
)

// ValidateUnitName 钉 systemd service unit 名词形（systemd 族与
// providers/native 的登记门同一条规则的独立声明——helper 不 import
// providers，两侧钉测对齐同一词表）：
//   - 非空、≤256 字节（systemd UNIT_NAME_MAX 预算内）；
//   - 只允许 [A-Za-z0-9:_.@-]：拒绝空白/控制字符/NUL/'/'（argv 与
//     systemd 词法共同的敌意输入面）、拒绝 '\'（systemd-escape 转义形
//     的单元名是本 Provider 字母表外的边界陈述，不支持即拒绝）；
//   - 拒绝前导 '.'/'-'/'@'（隐藏单元/flag 形/模板名裸形）与 "."/".."；
//   - 必须以 ".service" 结尾：本族管理的是 service 型进程启停
//     （NAS Admin 管理动作），timer/socket/mount 等单元的管理语义未裁决，
//     不在词表内。
func ValidateUnitName(unit string) error {
	const suffix = ".service"
	switch {
	case unit == "":
		return gateRefuse(ReasonSvcUnitNameInvalid, "unit name is empty")
	case len(unit) > 256:
		return gateRefuse(ReasonSvcUnitNameInvalid,
			"unit name %q exceeds 256 bytes (systemd UNIT_NAME_MAX)", unit)
	case unit == "." || unit == "..":
		return gateRefuse(ReasonSvcUnitNameInvalid, "unit name %q is not a unit name", unit)
	case strings.HasPrefix(unit, "."), strings.HasPrefix(unit, "-"), strings.HasPrefix(unit, "@"):
		return gateRefuse(ReasonSvcUnitNameInvalid,
			"unit name %q must not start with '.', '-' or '@'", unit)
	case !strings.HasSuffix(unit, suffix):
		return gateRefuse(ReasonSvcUnitNameInvalid,
			"unit name %q must end in %q (only service units are managed)", unit, suffix)
	}
	return validateNameCharset(unit[:len(unit)-len(suffix)], true)
}

// ValidateOpenRCServiceName / ValidateRunitServiceName 钉裸服务名词形
// （OpenRC=/etc/init.d 下的文件名；runit=/etc/sv 下的目录名）：
//   - 非空、≤255 字节（文件名 NAME_MAX 预算）；
//   - 字符表 [A-Za-z0-9:_.-]（不含 systemd 模板/转义的 '@' 与 '\'——
//     裸名词形没有这两个语法位）；拒绝空白/控制字符/'/'（argv 与路径
//     拼接共同的敌意输入面——enable/disable 会用名字拼软链路径）；
//   - 拒绝前导 '.'/'-'（隐藏文件/flag 形）与 "."/".."。
func ValidateOpenRCServiceName(name string) error {
	return validateBareServiceName(name)
}

func ValidateRunitServiceName(name string) error {
	return validateBareServiceName(name)
}

// validateBareServiceName 是两 init 裸名词形的共享核心（词表一致：两者
// 都是宿主文件系统名，同一敌意输入面）。
func validateBareServiceName(name string) error {
	switch {
	case name == "":
		return gateRefuse(ReasonSvcUnitNameInvalid, "service name is empty")
	case len(name) > 255:
		return gateRefuse(ReasonSvcUnitNameInvalid,
			"service name %q exceeds 255 bytes (NAME_MAX)", name)
	case name == "." || name == "..":
		return gateRefuse(ReasonSvcUnitNameInvalid, "service name %q is not a service name", name)
	case strings.HasPrefix(name, "."), strings.HasPrefix(name, "-"):
		return gateRefuse(ReasonSvcUnitNameInvalid,
			"service name %q must not start with '.' or '-'", name)
	}
	return validateNameCharset(name, false)
}

// validateNameCharset 逐字符表校验：裸名 [A-Za-z0-9:_.-]；systemd unit
// 主体（allowAt=true）额外放行 '@'——模板实例词形（user@1000.service）
// 在 systemd unit 名里合法。
func validateNameCharset(name string, allowAt bool) error {
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' {
			continue
		}
		switch c {
		case ':', '_', '.', '-':
			continue
		case '@':
			if allowAt {
				continue
			}
			return gateRefuse(ReasonSvcUnitNameInvalid,
				"name %q contains '@' (systemd template syntax is outside the bare-service name word form)", name)
		default:
			return gateRefuse(ReasonSvcUnitNameInvalid,
				"name %q contains a character outside [A-Za-z0-9:_.-]", name)
		}
	}
	return nil
}

// ---- argv 渲染（唯一拼写来源；provider 侧与测试消费同一组函数） ----
//
// 词序实机钉死：systemctl 是「动词在前」（systemctl start X）；rc-service
// 是「服务在前、动词在后」（rc-service X start）——两族词形相反，这是
// 分派抽象存在的理由之一，不共享渲染函数。

// SvcUnitStartArgs 渲染 `systemctl start` 参数（不含 argv[0]）。
func SvcUnitStartArgs(unit string) []string {
	return []string{"start", unit}
}

// SvcUnitStopArgs 渲染 `systemctl stop` 参数（不含 argv[0]）。
func SvcUnitStopArgs(unit string) []string {
	return []string{"stop", unit}
}

// SvcUnitRestartArgs / SvcUnitReloadArgs / SvcUnitEnableArgs /
// SvcUnitDisableArgs 渲染 systemctl 其余动词（naslo-50r 入族）。
func SvcUnitRestartArgs(unit string) []string {
	return []string{"restart", unit}
}

func SvcUnitReloadArgs(unit string) []string {
	return []string{"reload", unit}
}

func SvcUnitEnableArgs(unit string) []string {
	return []string{"enable", unit}
}

func SvcUnitDisableArgs(unit string) []string {
	return []string{"disable", unit}
}

// OpenRC（rc-service/rc-update/rc-status；runlevel 显式 default——不依
// 赖 rc-update 的缺省 runlevel 隐含行为）。

func SvcOpenRCStartArgs(svc string) []string {
	return []string{svc, "start"}
}

func SvcOpenRCStopArgs(svc string) []string {
	return []string{svc, "stop"}
}

func SvcOpenRCRestartArgs(svc string) []string {
	return []string{svc, "restart"}
}

func SvcOpenRCReloadArgs(svc string) []string {
	return []string{svc, "reload"}
}

func SvcOpenRCStatusArgs(svc string) []string {
	return []string{svc, "status"}
}

func SvcOpenRCEnableArgs(svc string) []string {
	return []string{"add", svc, "default"}
}

func SvcOpenRCDisableArgs(svc string) []string {
	return []string{"del", svc, "default"}
}

// SvcOpenRCListArgs 渲染 rc-status 的全量列表参数。
func SvcOpenRCListArgs() []string {
	return []string{"--all"}
}

// runit（sv 的动词在服务目录路径之前；enable/disable 是软链进出服务
// 目录，词形 = ln -sfn / rm -f——幂等形，重复 enable/disable 收敛同目
// 标态，与 stop 的幂等语义一致）。

func SvcRunitStartArgs(dir string) []string {
	return []string{"start", dir}
}

func SvcRunitStopArgs(dir string) []string {
	return []string{"stop", dir}
}

func SvcRunitRestartArgs(dir string) []string {
	return []string{"restart", dir}
}

func SvcRunitStatusArgs(dir string) []string {
	return []string{"status", dir}
}

// SvcRunitEnableArgs 渲染 ln 参数：-s 软链、-f 幂等替换、-n 把既有软链
// 当文件处理（防 symlink-to-dir 逃逸出服务目录）。
func SvcRunitEnableArgs(source, dir string) []string {
	return []string{"-sfn", source, dir}
}

// SvcRunitDisableArgs 渲染 rm 参数：-f 幂等（缺席=已 disabled，收敛）。
func SvcRunitDisableArgs(dir string) []string {
	return []string{"-f", dir}
}

// SvcRunitServiceDir 把裸服务名拼成服务目录路径（唯一拼接点；名字已过
// 裸名词形门——无 '/'，不逃逸目录根）。
func SvcRunitServiceDir(serviceDir, svc string) string {
	return serviceDir + "/" + svc
}

// ---- 状态词表（实机钉死的封闭词表；词表外如实 Known=false） ----------

// openrcStatusWords 是 rc-service <svc> status 的状态词表（Alpine 3.22.6
// 2026-10-08 实机逐字：输出「 * status: <word>」；实测退出码 started=0、
// stopped=3、crashed=32、服务不存在=1）。词表 = openrc-run 的服务状态
// 全集；词表外如实 Known=false 不折算。
var openrcStatusWords = map[string]bool{
	"started": true, "stopped": true, "starting": true,
	"stopping": true, "inactive": true, "crashed": true, "unknown": true,
}

// openrcStatusFactExits 是 rc-service status「退出码即状态事实」的实钉
// 表：stopped=3、crashed=32（started=0 走常规成功路径）。其余退出码
// （不存在=1 等）是观察到的失败终态，stderr 尾巴照常携带。
var openrcStatusFactExits = []int{3, 32}

// runitStatusWords 是 sv status 的状态词表（Void 2026-10-08 实机逐字：
// up=「run: <dir>: (pid N) Ns; run: log: …」exit 0、down=「down: <dir>:
// 0s, normally up; run: log: …」**exit 0**——sv 的 status 退出码不携带
// 状态，事实全在 stdout；不存在=「fail: …」exit 1）。词表 = runsv 的服
// 务态全集；词表外如实 Known=false 不折算。
var runitStatusWords = map[string]bool{
	"run": true, "down": true, "finish": true,
}

// ParseSvcOpenRCStatus 从 rc-service <svc> status 的 stdout 提取状态词
// （实机词形「 * status: started」——星号前缀 + status: + 衬空格的词；
// 解不出承诺形状 = typed 读失败）。
func ParseSvcOpenRCStatus(svc, stdout string) (SvcStatusResult, error) {
	res := SvcStatusResult{Unit: svc}
	for _, line := range strings.Split(stdout, "\n") {
		trimmed := strings.TrimSpace(line)
		// rc-service 的行以「* 」项目符号开头（实钉）；错误行形如
		//「* ERROR: …」「* rc-service: …」不携带 status: 前缀。
		if rest, ok := strings.CutPrefix(trimmed, "*"); ok {
			trimmed = strings.TrimSpace(rest)
		}
		if rest, ok := strings.CutPrefix(trimmed, "status:"); ok {
			word := strings.TrimSpace(rest)
			if word == "" || strings.ContainsAny(word, " \t") {
				return res, fmt.Errorf("rc-service status word %q is not a single word", word)
			}
			res.Word = word
			res.Known = openrcStatusWords[word]
			return res, nil
		}
	}
	return res, fmt.Errorf("no \"status: <word>\" line in rc-service output")
}

// ParseSvcRunitStatus 从 sv status <dir> 的 stdout 提取状态词（实机词形
// 「run: /var/service/sshd: (pid 123) 45s」/「down: …」；多行取首行——
// sv 对单服务只产一行）。
func ParseSvcRunitStatus(svc, stdout string) (SvcStatusResult, error) {
	res := SvcStatusResult{Unit: svc}
	for _, line := range strings.Split(stdout, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		word, _, ok := strings.Cut(trimmed, ":")
		if !ok || word == "" || strings.ContainsAny(word, " \t") {
			return res, fmt.Errorf("sv status line %q does not start with a state word", trimmed)
		}
		res.Word = word
		res.Known = runitStatusWords[word]
		return res, nil
	}
	return res, fmt.Errorf("empty sv status output")
}

// ParseSvcOpenRCList 从 rc-status --all 的 stdout 提取服务列表。实机词
// 形（Alpine 3.22.6，2026-10-08 nas-openrc 逐字采）：
//
//	Runlevel: shutdown
//	 savecache                                             [  stopped  ]
//	Runlevel: default
//	 sshd                                                  [  started  ]
//	Dynamic Runlevel: hotplugged
//	Dynamic Runlevel: needed/wanted
//	 sysfs                                                 [  started  ]
//	Dynamic Runlevel: manual
//
// 节行 = "Runlevel: X" / "Dynamic Runlevel: X"（大小写实钉——注意
// Dynamic 节是「Runlevel」大写 R）；条目行 = 缩进名 + 空白 + [词，词内
// 衬空格]。'*' 前缀行是 openrc 的进行时装饰（实机钉：依赖缓存失新时
// rc-status --all 先吐「* Caching service dependencies ... [ ok ]」再出
// 表——nas-openrc 2026-10-08 竖切实采），按装饰跳过；条目名含 '*' 会被
// 词形门拒绝，不构成漏筛面。其余不合形状的行 = typed 读失败（不猜）。
func ParseSvcOpenRCList(stdout string) (SvcUnitListResult, error) {
	res := SvcUnitListResult{Units: []SvcUnitListEntry{}}
	runlevel := ""
	for _, line := range strings.Split(stdout, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "*") {
			continue
		}
		if rest, ok := strings.CutPrefix(trimmed, "Runlevel:"); ok {
			runlevel = strings.TrimSpace(rest)
			continue
		}
		if rest, ok := strings.CutPrefix(trimmed, "Dynamic Runlevel:"); ok {
			runlevel = strings.TrimSpace(rest)
			continue
		}
		name, state, ok := splitStatusLine(trimmed)
		if !ok {
			return SvcUnitListResult{}, fmt.Errorf("rc-status line %q is not a service entry", trimmed)
		}
		if err := ValidateOpenRCServiceName(name); err != nil {
			return SvcUnitListResult{}, fmt.Errorf("rc-status entry %q fails the service name word form", name)
		}
		res.Units = append(res.Units, SvcUnitListEntry{Name: name, Word: state, Runlevel: runlevel})
	}
	sortSvcList(res.Units)
	return res, nil
}

// splitStatusLine 把「name   [word]」拆成 name 与 word（方括号缺席视为
// 形状违规——rc-status 的条目行总是带状态括号）。
func splitStatusLine(line string) (name, word string, ok bool) {
	if !strings.HasSuffix(line, "]") {
		return "", "", false
	}
	rest, w, found := strings.Cut(strings.TrimSuffix(line, "]"), "[")
	if !found {
		return "", "", false
	}
	name = strings.TrimSpace(rest)
	word = strings.TrimSpace(w)
	if name == "" || word == "" || strings.ContainsAny(name, " \t[") || strings.ContainsAny(word, " \t]") {
		return "", "", false
	}
	return name, word, true
}

// runitListDir 是 svc.unit.list（runit）的进程内直做缝（测试注入）。
var runitListDir = os.ReadDir

// listRunitServices 枚举 runit 服务目录（enable = 目录里有软链）。条目
// 名过裸名词形门（目录里出现词形外的名字是宿主事实——typed 读失败，
// 不猜不滤）。排序输出；空目录 = 空集（诚实缺席，不是 null）。
func listRunitServices(dir string) (SvcUnitListResult, error) {
	res := SvcUnitListResult{Units: []SvcUnitListEntry{}}
	entries, err := runitListDir(dir)
	if err != nil {
		return SvcUnitListResult{}, errsFailed(ReasonStateUnreadable,
			fmt.Sprintf("read service dir %s: %v", dir, err))
	}
	for _, e := range entries {
		if err := ValidateRunitServiceName(e.Name()); err != nil {
			return SvcUnitListResult{}, errsFailed(ReasonReadDecodeInvalid,
				fmt.Sprintf("service dir %s contains entry %q outside the service name word form", dir, e.Name()))
		}
		res.Units = append(res.Units, SvcUnitListEntry{Name: e.Name()})
	}
	sortSvcList(res.Units)
	return res, nil
}

// sortSvcList 按 Name、Runlevel、Word 逐级升序；同一 OpenRC 服务跨
// runlevel 出现时也固定行序，enabled 观察不会随不稳定相等项排序翻转。
func sortSvcList(units []SvcUnitListEntry) {
	sort.Slice(units, func(i, j int) bool {
		if units[i].Name != units[j].Name {
			return units[i].Name < units[j].Name
		}
		if units[i].Runlevel != units[j].Runlevel {
			return units[i].Runlevel < units[j].Runlevel
		}
		return units[i].Word < units[j].Word
	})
}

// ---- 注册 ------------------------------------------------------------

// RegisterServiceFamily 按 boot 期 init 探测分派注册（生产入口）。
func (r *Registry) RegisterServiceFamily(tools ServiceTools) ([]string, error) {
	return r.RegisterServiceFamilyDetect(tools, DetectInitDefault)
}

// RegisterServiceFamilyDetect 是探测注入的注册缝（测试消费）。探测出
// 的 init 决定词形组；工具缺席的词组不注册（Types() 即边界陈述）。
func (r *Registry) RegisterServiceFamilyDetect(tools ServiceTools, detect InitDetector) ([]string, error) {
	switch detect() {
	case InitSystemd:
		return r.registerSystemdSvcFamily(tools)
	case InitOpenRC:
		return r.registerOpenRCSvcFamily(tools)
	case InitRunit:
		return r.registerRunitSvcFamily(tools)
	default:
		// 探测不出：整族不注册（调用得到 typed unknown-action 拒绝——
		// 边界陈述保持诚实，不默认 systemd）。
		return nil, nil
	}
}

// registerSystemdSvcFamily 登记 systemctl 词形组。systemctl 缺文件或未
// 点名 → 整组不注册（无 systemd 工具的宿主上启停能力如实缺席）；相对
// 路径是配置形状错误，boot 拒绝（绝不走 PATH）。
func (r *Registry) registerSystemdSvcFamily(tools ServiceTools) ([]string, error) {
	if tools.SystemctlTool == "" {
		return nil, nil
	}
	bin, err := resolveTool(tools.SystemctlTool)
	if err != nil {
		return nil, err
	}
	if bin == "" {
		return nil, nil
	}
	for _, spec := range []struct {
		name string
		args func(unit string) []string
	}{
		{ActionSvcUnitStart, SvcUnitStartArgs},
		{ActionSvcUnitStop, SvcUnitStopArgs},
		{ActionSvcUnitRestart, SvcUnitRestartArgs},
		{ActionSvcUnitReload, SvcUnitReloadArgs},
		{ActionSvcUnitEnable, SvcUnitEnableArgs},
		{ActionSvcUnitDisable, SvcUnitDisableArgs},
	} {
		verb := spec
		register(r, TypedSpec[UnitPayload]{
			Name:    verb.name,
			Tool:    bin,
			Timeout: svcFamilyTimeout,
			Validate: func(p *UnitPayload) error {
				return ValidateUnitName(p.Unit)
			},
			Plan: func(p *UnitPayload) (effect, error) {
				return effect{spawn: &spawnEffect{
					Tool:    bin,
					Args:    verb.args(p.Unit),
					Timeout: svcFamilyTimeout,
				}}, nil
			},
		})
	}
	return []string{
		ActionSvcUnitStart, ActionSvcUnitStop,
		ActionSvcUnitRestart, ActionSvcUnitReload,
		ActionSvcUnitEnable, ActionSvcUnitDisable,
	}, nil
}

// registerOpenRCSvcFamily 登记 OpenRC 词形组（三工具三词组，各自缺席各自
// 不注册）。svc.unit.status 是只读取数（rc-service X status 的 stdout 状
// 态词，封闭词表钉死）；svc.unit.list 同理（rc-status --all 的列表形状）。
func (r *Registry) registerOpenRCSvcFamily(tools ServiceTools) ([]string, error) {
	registered := []string{}
	if tools.RcServiceTool != "" {
		bin, err := resolveTool(tools.RcServiceTool)
		if err != nil {
			return nil, err
		}
		if bin != "" {
			for _, spec := range []struct {
				name string
				args func(svc string) []string
				read bool
			}{
				{ActionSvcUnitStart, SvcOpenRCStartArgs, false},
				{ActionSvcUnitStop, SvcOpenRCStopArgs, false},
				{ActionSvcUnitRestart, SvcOpenRCRestartArgs, false},
				{ActionSvcUnitReload, SvcOpenRCReloadArgs, false},
				{ActionSvcUnitStatus, SvcOpenRCStatusArgs, true},
			} {
				verb := spec
				register(r, TypedSpec[UnitPayload]{
					Name:    verb.name,
					Tool:    bin,
					Timeout: svcFamilyTimeout,
					Validate: func(p *UnitPayload) error {
						return ValidateOpenRCServiceName(p.Unit)
					},
					Plan: func(p *UnitPayload) (effect, error) {
						timeout := svcFamilyTimeout
						var read *readParse
						if verb.read {
							// 状态读回是只读取数：stdout 状态词是结果；
							// 结果必须携带本 payload 的服务名（词形已过
							// 门，闭包捕获的是校验后的值）。退出码事实表
							// 见 openrcStatusFactExits（stopped=3、
							// crashed=32 不是读失败）。
							timeout = svcReadTimeout
							svc := p.Unit
							read = &readParse{
								Parse: func(stdout string) (any, error) {
									return ParseSvcOpenRCStatus(svc, stdout)
								},
								AcceptExits: openrcStatusFactExits,
							}
						}
						return effect{spawn: &spawnEffect{
							Tool:    bin,
							Args:    verb.args(p.Unit),
							Timeout: timeout,
							Read:    read,
						}}, nil
					},
				})
				registered = append(registered, verb.name)
			}
		}
	}
	if tools.RcUpdateTool != "" {
		bin, err := resolveTool(tools.RcUpdateTool)
		if err != nil {
			return nil, err
		}
		if bin != "" {
			for _, spec := range []struct {
				name string
				args func(svc string) []string
			}{
				{ActionSvcUnitEnable, SvcOpenRCEnableArgs},
				{ActionSvcUnitDisable, SvcOpenRCDisableArgs},
			} {
				verb := spec
				register(r, TypedSpec[UnitPayload]{
					Name:    verb.name,
					Tool:    bin,
					Timeout: svcFamilyTimeout,
					Validate: func(p *UnitPayload) error {
						return ValidateOpenRCServiceName(p.Unit)
					},
					Plan: func(p *UnitPayload) (effect, error) {
						return effect{spawn: &spawnEffect{
							Tool:    bin,
							Args:    verb.args(p.Unit),
							Timeout: svcFamilyTimeout,
						}}, nil
					},
				})
				registered = append(registered, verb.name)
			}
		}
	}
	if tools.RcStatusTool != "" {
		bin, err := resolveTool(tools.RcStatusTool)
		if err != nil {
			return nil, err
		}
		if bin != "" {
			register(r, TypedSpec[ListPayload]{
				Name:    ActionSvcUnitList,
				Tool:    bin,
				Timeout: svcReadTimeout,
				Plan: func(*ListPayload) (effect, error) {
					return effect{spawn: &spawnEffect{
						Tool:    bin,
						Args:    SvcOpenRCListArgs(),
						Timeout: svcReadTimeout,
						Read: &readParse{Parse: func(stdout string) (any, error) {
							return ParseSvcOpenRCList(stdout)
						}},
					}}, nil
				},
			})
			registered = append(registered, ActionSvcUnitList)
		}
	}
	return registered, nil
}

// registerRunitSvcFamily 登记 runit 词形组。sv 缺席 → 启停/状态不注册；
// ln/rm 缺席 → enable/disable 不注册；服务目录不可用 → 列表不注册——
// 各自诚实缺席。enable/disable 是软链写面：源/目标根都在注册期固定
// （配置可覆盖，绝不走 payload），名字过裸名词形门后才拼接——路径逃逸
// 面在词形门收口。
func (r *Registry) registerRunitSvcFamily(tools ServiceTools) ([]string, error) {
	registered := []string{}
	serviceDir := tools.RunitServiceDir
	if serviceDir == "" {
		serviceDir = DefaultRunitServiceDir
	}
	sourceDir := tools.RunitSourceDir
	if sourceDir == "" {
		sourceDir = DefaultRunitSourceDir
	}
	if !strings.HasPrefix(serviceDir, "/") || !strings.HasPrefix(sourceDir, "/") {
		return nil, errsConfig(fmt.Sprintf(
			"runit service dir %q and source dir %q must be absolute paths", serviceDir, sourceDir))
	}
	if tools.SvTool != "" {
		bin, err := resolveTool(tools.SvTool)
		if err != nil {
			return nil, err
		}
		if bin != "" {
			for _, spec := range []struct {
				name string
				args func(dir string) []string
				read bool
			}{
				{ActionSvcUnitStart, SvcRunitStartArgs, false},
				{ActionSvcUnitStop, SvcRunitStopArgs, false},
				{ActionSvcUnitRestart, SvcRunitRestartArgs, false},
				{ActionSvcUnitStatus, SvcRunitStatusArgs, true},
			} {
				verb := spec
				register(r, TypedSpec[UnitPayload]{
					Name:    verb.name,
					Tool:    bin,
					Timeout: svcFamilyTimeout,
					Validate: func(p *UnitPayload) error {
						return ValidateRunitServiceName(p.Unit)
					},
					Plan: func(p *UnitPayload) (effect, error) {
						timeout := svcFamilyTimeout
						var read *readParse
						if verb.read {
							// 状态读回是只读取数：stdout 状态词是结果，
							// 结果携带本 payload 的服务名。
							timeout = svcReadTimeout
							svc := p.Unit
							read = &readParse{Parse: func(stdout string) (any, error) {
								return ParseSvcRunitStatus(svc, stdout)
							}}
						}
						return effect{spawn: &spawnEffect{
							Tool:    bin,
							Args:    verb.args(SvcRunitServiceDir(serviceDir, p.Unit)),
							Timeout: timeout,
							Read:    read,
						}}, nil
					},
				})
				registered = append(registered, verb.name)
			}
		}
	}
	if tools.LnTool != "" && tools.RmTool != "" {
		lnBin, err := resolveTool(tools.LnTool)
		if err != nil {
			return nil, err
		}
		rmBin, err := resolveTool(tools.RmTool)
		if err != nil {
			return nil, err
		}
		if lnBin != "" && rmBin != "" {
			register(r, TypedSpec[UnitPayload]{
				Name:    ActionSvcUnitEnable,
				Tool:    lnBin,
				Timeout: svcFamilyTimeout,
				Validate: func(p *UnitPayload) error {
					return ValidateRunitServiceName(p.Unit)
				},
				Plan: func(p *UnitPayload) (effect, error) {
					return effect{spawn: &spawnEffect{
						Tool:    lnBin,
						Args:    SvcRunitEnableArgs(SvcRunitServiceDir(sourceDir, p.Unit), SvcRunitServiceDir(serviceDir, p.Unit)),
						Timeout: svcFamilyTimeout,
					}}, nil
				},
			})
			registered = append(registered, ActionSvcUnitEnable)
			register(r, TypedSpec[UnitPayload]{
				Name:    ActionSvcUnitDisable,
				Tool:    rmBin,
				Timeout: svcFamilyTimeout,
				Validate: func(p *UnitPayload) error {
					return ValidateRunitServiceName(p.Unit)
				},
				Plan: func(p *UnitPayload) (effect, error) {
					return effect{spawn: &spawnEffect{
						Tool:    rmBin,
						Args:    SvcRunitDisableArgs(SvcRunitServiceDir(serviceDir, p.Unit)),
						Timeout: svcFamilyTimeout,
					}}, nil
				},
			})
			registered = append(registered, ActionSvcUnitDisable)
		}
	}
	// 列表 = 服务目录枚举（进程内直做，fstab 族受控读同款；目录根注册
	// 期固定，payload 零携带）。目录缺席 = 能力缺席（不注册）。
	if fi, err := os.Stat(serviceDir); err == nil && fi.IsDir() {
		register(r, TypedSpec[ListPayload]{
			Name:    ActionSvcUnitList,
			Timeout: svcReadTimeout,
			Plan: func(*ListPayload) (effect, error) {
				return effect{direct: func(context.Context) (any, error) {
					return listRunitServices(serviceDir)
				}}, nil
			},
		})
		registered = append(registered, ActionSvcUnitList)
	}
	return registered, nil
}
