package instance

// 真实资源冲突判定(naslo-lim.3;architecture.md §5.2「真实资源冲突与
// 关系验证」):
//
// 「冲突按实际 listen address/port(包括地址族、通配监听与网络命名
// 空间)、Unix socket、设备、path 的使用方式和后端自身约束判定,检查
// 现有占用及本次拟增加的占用。……同一实例拥有的资源只作为一份实际占用
// 观察,各 binding 引用各自使用范围,不重复申请或误报与自身冲突。」
//
// 判定材料与实测钉死(原则 9,2026-10-06,样本逐字见 conflicts_test.go
// 头注;平台条件:Linux,bindv6only=0,无 SO_REUSEPORT):
//   - listen:同端口同命名空间内——v4 通配(0.0.0.0)与一切 v4 冲突;
//     v6 通配([::],双栈)与一切 v4/v6 冲突;具体地址同族同址冲突、
//     同族异址共存、跨族共存;不同端口共存;不同网络命名空间永不冲突
//     (docker 容器隔离实测)。v4-mapped([::ffff:a.b.c.d])按实验折叠
//     为其 v4 形态。
//   - Unix socket:同一路径(归一后)冲突(二次真绑 EADDRINUSE 实测)。
//   - 设备:同一 Provider 归一身份冲突;身份判据(权威数据)归 Provider。
//   - path:同一路径(归一后)且任一方为排他声明(Claim:挂载点/格式化
//     目标等)才冲突;多个协议 Serve 同一目录合法共存(§5.2)。
//
// 诚实边界(如实声明,不冒充全知):
//   - 命名空间只比较调用方出示的标识(如 netns inode/容器 ID 归属),
//     本面不做 netns 发现;
//   - UDP 监听、抽象 socket 名、stale socket 文件甄别(连接探测)不在
//     本面,归 Provider 观察面;
//   - path 只做同址判定;嵌套包含(挂载点遮蔽子目录)由 §5.1 格式化/
//     销毁闸的引用检查承担,本面不重复;
//   - v6 具体×v6 具体异址「共存」格在本机(仅 ::1)无法实测,按与 v4
//     相同的内核规则外推(测试内声明)。

import (
	"fmt"
	"net"
	"path/filepath"
	"strings"

	"naslo/internal/errs"
)

// CodeResourceConflict:拟增加占用与现有占用按真实语义冲突。409 BLOCKED
// ——资源占用是确定性约束,不自愈,重试无意义(原则 6;域内 Declare
// 先例:continuity.go 的 IDENTITY_* 族)。
const CodeResourceConflict errs.Code = "RESOURCE_CONFLICT"

func init() {
	errs.Declare(CodeResourceConflict)
	errs.Define(CodeResourceConflict, 409, errs.Blocked)
}

// ConflictReason 是冲突判定的 typed 原因(UPPER_SNAKE,§4.2 词汇纪律)。
type ConflictReason string

const (
	// ConflictListenOverlap:listen 通配/同址按真实 bind 语义重叠。
	ConflictListenOverlap ConflictReason = "LISTEN_OVERLAP"
	// ConflictSocketPath:同一路径的 Unix socket 占用。
	ConflictSocketPath ConflictReason = "SOCKET_PATH_OCCUPIED"
	// ConflictDevice:同一设备身份的占用。
	ConflictDevice ConflictReason = "DEVICE_OCCUPIED"
	// ConflictPath:同一路径与排他声明冲突。
	ConflictPath ConflictReason = "PATH_OCCUPIED"
)

// Resource 是一份真实资源占用。封闭集:listen / Unix socket / 设备 /
// path(§5.2 列举的四种);未知实现 typed 拒绝。
type Resource interface {
	isResource()
}

// Listen 是一次 TCP 监听占用。Network 记录观察到的协议形态("tcp"/
// "tcp4"/"tcp6";判定按地址族与通配性,实验证明 tcp/tcp6 的通配 [::]
// 都是双栈,不按网络字面区分)。Address 支持 "0.0.0.0"、"::"、具体
// IPv4/IPv6、v4-mapped(折叠为其 v4 形态)、"" 与 "*"(归一为 0.0.0.0,
// ss 的 "*:port" 形态)。Namespace 是网络命名空间标识,空串 = 宿主;
// 容器 netns 内的监听不算宿主占用(docker 实测,§5.2)。
type Listen struct {
	Network   string
	Address   string
	Port      int
	Namespace string
}

// UnixSocket 是一次 Unix socket 监听占用。
type UnixSocket struct {
	Path string
}

// Device 是一次设备占用;ID 是 Provider 按权威数据归一的身份(不透明;
// 端口/PID 式定位词不是设备身份,§3.2 同理)。
type Device struct {
	ID string
}

// PathMode 是 path 占用的使用方式(§5.2:按使用方式判定)。
type PathMode string

const (
	// PathServe:协议导出/只读共享——多个协议合法共存。
	PathServe PathMode = "Serve"
	// PathClaim:排他声明——挂载点、格式化目标、独占数据目录等。
	PathClaim PathMode = "Claim"
)

// PathUse 是一次文件路径占用。
type PathUse struct {
	Path string
	Mode PathMode
}

func (Listen) isResource()     {}
func (UnixSocket) isResource() {}
func (Device) isResource()     {}
func (PathUse) isResource()    {}

// NormalizeResource 校验并归一一份占用(判定面入口统一走它;判定函数
// 只消费归一后的值)。
func NormalizeResource(r Resource) (Resource, error) {
	switch x := r.(type) {
	case Listen:
		return x.normalize()
	case UnixSocket:
		return x.normalize()
	case Device:
		return x.normalize()
	case PathUse:
		return x.normalize()
	default:
		return nil, errs.E(errs.CodeSchemaInvalid,
			"resource occupancy types are the closed set listen/unix-socket/device/path",
			"got", fmt.Sprintf("%T", r))
	}
}

func (l Listen) normalize() (Listen, error) {
	if l.Network == "" {
		l.Network = "tcp"
	}
	switch l.Network {
	case "tcp", "tcp4", "tcp6":
	default:
		return l, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("listen network %q must be tcp, tcp4 or tcp6", l.Network),
			"field", "network")
	}
	if l.Port < 1 || l.Port > 65535 {
		return l, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("listen port %d out of range 1..65535", l.Port),
			"field", "port")
	}
	addr := strings.TrimSpace(l.Address)
	if addr == "" || addr == "*" {
		// ss 的 "*:port" 形态 = v4 通配。v4 通配与 v6 通配在矩阵里冲突
		// 结论完全一致(逐字实验),归一到 0.0.0.0 不改变任何判定。
		addr = "0.0.0.0"
	}
	ip := net.ParseIP(addr)
	if ip == nil {
		return l, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("listen address %q does not parse as an IP", l.Address),
			"field", "address")
	}
	if v4 := ip.To4(); v4 != nil {
		// v4-mapped 折叠为其 v4 形态(2026-10-06 实测:[::ffff:127.0.0.1]
		// 与 127.0.0.1 冲突、与 0.0.0.0 冲突、与异址 v4 共存——行为等同
		// 其 v4 形态)。
		addr = v4.String()
	} else {
		addr = ip.String()
	}
	l.Address = addr
	l.Namespace = strings.TrimSpace(l.Namespace)
	return l, nil
}

func (u UnixSocket) normalize() (UnixSocket, error) {
	p, err := normalizeFSPath(u.Path)
	if err != nil {
		return u, err
	}
	u.Path = p
	return u, nil
}

func (d Device) normalize() (Device, error) {
	id := strings.TrimSpace(d.ID)
	if id == "" {
		return d, errs.E(errs.CodeSchemaInvalid,
			"device occupancy requires the provider-normalized device identity",
			"field", "id")
	}
	if len(id) > 256 {
		return d, errs.E(errs.CodeSchemaInvalid,
			"device identity exceeds 256 characters", "field", "id")
	}
	d.ID = id
	return d, nil
}

func (p PathUse) normalize() (PathUse, error) {
	path, err := normalizeFSPath(p.Path)
	if err != nil {
		return p, err
	}
	switch p.Mode {
	case PathServe, PathClaim:
	default:
		return p, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("path mode %q must be %s or %s", p.Mode, PathServe, PathClaim),
			"field", "mode")
	}
	p.Path = path
	return p, nil
}

// normalizeFSPath 是文件系统类占用的路径归一(Abs+Clean;符号链接解析
// 是观察面的出示责任,见诚实边界)。
func normalizeFSPath(path string) (string, error) {
	trimmed := strings.TrimSpace(path)
	if trimmed == "" {
		return "", errs.E(errs.CodeSchemaInvalid,
			"filesystem occupancy requires a path", "field", "path")
	}
	abs, err := filepath.Abs(trimmed)
	if err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("path %q cannot be normalized: %v", path, err), "field", "path")
	}
	return filepath.Clean(abs), nil
}

// listensConflict 是 listen 冲突矩阵(已归一值;每格真机钉死,样本见
// conflicts_test.go 头注):同端口同命名空间才谈冲突;通配吃掉同族一切,
// v6 通配(双栈)吃掉 v4 全部;具体地址同族同址冲突、异址/跨族共存。
func listensConflict(a, b Listen) bool {
	if a.Port != b.Port || a.Namespace != b.Namespace {
		return false
	}
	aIP, bIP := net.ParseIP(a.Address), net.ParseIP(b.Address)
	if aIP == nil || bIP == nil {
		// 归一后不可达;防御性 fail-closed:按冲突处理,不冒进。
		return true
	}
	aWild, bWild := aIP.IsUnspecified(), bIP.IsUnspecified()
	a4, b4 := aIP.To4() != nil, bIP.To4() != nil
	switch {
	case a4 && b4:
		return aWild || bWild || aIP.Equal(bIP)
	case !a4 && !b4:
		return aWild || bWild || aIP.Equal(bIP)
	case a4:
		return bWild // v4 具体遇 v6:v6 通配双栈吃掉 v4(实测);v6 具体共存(实测)
	default:
		return aWild
	}
}

// Conflict 是一对占用的冲突事实。
type Conflict struct {
	Reason   ConflictReason
	Instance string // 现有占用的持有实例(纯判定腿为空)
	Existing Resource
	Proposed Resource
}

func (c Conflict) String() string {
	return fmt.Sprintf("%s: existing %T(%+v) held%s conflicts with proposed %T(%+v)",
		c.Reason, c.Existing, c.Existing, instanceSuffix(c.Instance), c.Proposed, c.Proposed)
}

func instanceSuffix(uid string) string {
	if uid == "" {
		return ""
	}
	return " by instance " + uid
}

type verdict struct {
	reason ConflictReason
	hit    bool
}

// conflictBetween 是归一后资源的两两判定(类型外互不相冲——socket path
// 与 TCP 端口不在同一空间)。
func conflictBetween(a, b Resource) verdict {
	switch x := a.(type) {
	case Listen:
		y, ok := b.(Listen)
		if !ok {
			return verdict{}
		}
		if listensConflict(x, y) {
			return verdict{reason: ConflictListenOverlap, hit: true}
		}
	case UnixSocket:
		y, ok := b.(UnixSocket)
		if ok && x.Path == y.Path {
			return verdict{reason: ConflictSocketPath, hit: true}
		}
	case Device:
		y, ok := b.(Device)
		if ok && x.ID == y.ID {
			return verdict{reason: ConflictDevice, hit: true}
		}
	case PathUse:
		y, ok := b.(PathUse)
		if ok && x.Path == y.Path && (x.Mode == PathClaim || y.Mode == PathClaim) {
			return verdict{reason: ConflictPath, hit: true}
		}
	}
	return verdict{}
}

// NormalizeResources 归一一批占用。
func NormalizeResources(rs []Resource) ([]Resource, error) {
	out := make([]Resource, 0, len(rs))
	for _, r := range rs {
		n, err := NormalizeResource(r)
		if err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, nil
}

// CheckConflicts 是纯判定腿:现有占用 × 本次拟增加占用,返回全部冲突
// (无冲突 = 空表)。输入两侧先归一。
func CheckConflicts(existing, proposed []Resource) ([]Conflict, error) {
	ex, err := NormalizeResources(existing)
	if err != nil {
		return nil, err
	}
	pr, err := NormalizeResources(proposed)
	if err != nil {
		return nil, err
	}
	var out []Conflict
	for _, e := range ex {
		for _, p := range pr {
			if v := conflictBetween(e, p); v.hit {
				out = append(out, Conflict{Reason: v.reason, Existing: e, Proposed: p})
			}
		}
	}
	return out, nil
}
