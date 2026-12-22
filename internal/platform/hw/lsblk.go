package hw

// lsblk 观察：唯一的外部命令。向量冻结（设计 §3 / 旧仓 frozenLSBLK），
// 经 CommandRunner seam 执行——业务代码只拿观察结果，从不拿命令通道。
// spawn 通道是 executil 编译期注册类（commands.go，naslo-mbi7）：二进制
// 由注册表钉死为 init() 解析的绝对路径，参数过 ExactArgs 白名单，子进程
// 只见最小显式环境——argv[0] 裸名的 PATH 解析与父环境全量继承面已关闭。

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"slices"
	"strconv"
	"strings"

	"naslo/internal/executil"
)

// frozenLSBLK 是 M2 唯一执行的外部命令：一次全拓扑列举，不做除内核自身
// sysfs 读取之外的任何文件系统访问。向量是冻结 provider profile 的一部分。
//
// 向量刻意不带任何 --paths 形式。该标志只决定 NAME 列打印内核名（"sda"）
// 还是完整设备路径（"/dev/sda"）；NAME 是观察化妆品（从不是稳定身份，
// 身份锚是 UUID、maj:min 与 mountinfo 事实）。省略它在两代受支持的
// util-linux 上都保持内核名缺省，而旧值形 "--paths=false" 会被现行
// util-linux 直接拒绝（"option '--paths' doesn't allow an argument"，
// Debian 13 / util-linux 2.41.5 实测，D-7）：整条命令失败，拓扑扫描降级。
// 不加能力探测——探测是第二条外部命令，而两代都无条件接受的向量严格更简。
//
// --bytes（D-9）：不带它时 SIZE 列在 JSON 里是人类可读字符串（"8G"，
// Debian 13 / util-linux 2.41.5 逐字验证）；带上它是整数字节数，两代受支持
// 版本（util-linux ≥ 2.23）都接受。解析器（flexSize）仍接受字符串形，向量
// 未来漂移不能再把整棵树带走。
//
// WWN,SERIAL（naslo-ulf）：向量携带硬件强身份字段。util-linux 对这两列的
// JSON 拼写是字符串，设备没有该 ID 时输出 null（本机 2.42.4 逐字验证，
// 目标基线 2.41.5 同源），两代受支持版本都接受。解析纪律：null/缺列解码
// 为零值——空是合法缺席，不是失败，更不是猜测；非空字符串是逐字硬件数据。
// 消费侧（storage 五级判定）只在强字段在场时把 ELIGIBLE 的身份证据从
// boot 期 maj:min 升级为硬件事实（IDENTITY_WWN_SERIAL），逐设备判定。
var frozenLSBLK = []string{
	"lsblk", "--json", "--bytes",
	"--output", "NAME,UUID,FSTYPE,TYPE,LABEL,RO,SIZE,MAJ:MIN,WWN,SERIAL",
}

// CommandRunner 执行一条固定参数向量并返回其 stdout。它是观察边界的
// seam：Real 只以冻结 lsblk 向量调用它；测试注入罐头输出。包内刻意
// 不存在 Run(command string) 形状。
type CommandRunner interface {
	Run(ctx context.Context, argv []string) (stdout []byte, err error)
}

// ExecRunner 是经 executil 注册类(hw.lsblk,commands.go)的生产实现;
// 测试在其下注入。向量必须与 frozenLSBLK 逐字相等(唯一合法词形,白名单
// 外 typed 拒绝、零 spawn);启动失败/超时/被杀按 executil typed 词汇
// 原样上抛(EXEC_CLASS_UNREGISTERED = lsblk 缺席的诚实缺席),观察侧把
// 任何错误记入 SourceErrs 如实降级。成功的非零退出保留旧通道的
// "run lsblk: exit status N" 词形。
type ExecRunner struct{}

func (ExecRunner) Run(ctx context.Context, argv []string) ([]byte, error) {
	if len(argv) == 0 {
		return nil, fmt.Errorf("hw: empty argv")
	}
	if !slices.Equal(argv, frozenLSBLK) {
		return nil, fmt.Errorf("hw: argv %q is outside the frozen lsblk vector", argv)
	}
	res, err := executil.Run(ctx, ClassLSBLK, frozenLSBLK[1:], nil)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, fmt.Errorf("run lsblk: exit status %d", res.ExitCode)
	}
	return res.Stdout, nil
}

// flexSize 是 lsblk SIZE 列的宽容解码器。同一冻结向量的输出里观察到过两种
// JSON 拼写：
//
//   - JSON number：--bytes 形（8589934592），frozenLSBLK 现在请求的形；
//   - JSON string：不带 --bytes 的人类可读形（"8G"、"512"、"1.5M"），
//     Debian 13 / util-linux 2.41.5 逐字输出，本机 2.42.4 同样
//     （fixture lsblk-human.json 为真实捕获）。
//
// 钉死任何单一形都已在生产炸过一次（D-9：字符串形令一次 json.Unmarshal
// 失败，整棵拓扑树被带走，所有身份判定降级）。字符串形按 util-linux
// humanizer 自己的 1024 基算术解码，"8G" 等于 --bytes 报告的 8589934592。
// 不可解析的仍然报错：调用方把 lsblk 源降级为 PARTIAL 并记录，绝不静默
// 报零字节。
type flexSize int64

// UnmarshalJSON 实现上述双形容忍。JSON null 解码为 0（lsblk 对填不上的列
// 输出 null；尺寸未知是 Unknown，不是垃圾）。
func (s *flexSize) UnmarshalJSON(b []byte) error {
	raw := strings.TrimSpace(string(b))
	if raw == "" || raw == "null" {
		*s = 0
		return nil
	}
	if len(raw) > 1 && raw[0] == '"' {
		str, err := strconv.Unquote(raw)
		if err != nil {
			return fmt.Errorf("lsblk size: malformed JSON string %s", raw)
		}
		v, err := parseHumanSize(str)
		if err != nil {
			return fmt.Errorf("lsblk size: %w", err)
		}
		*s = flexSize(v)
		return nil
	}
	if v, err := strconv.ParseInt(raw, 10, 64); err == nil {
		*s = flexSize(v)
		return nil
	}
	// 数值但非整数的拼写（如 8.5e9）：取整，不拒绝。
	f, err := strconv.ParseFloat(raw, 64)
	if err != nil {
		return fmt.Errorf("lsblk size: neither byte count nor known size spelling: %s", raw)
	}
	*s = flexSize(int64(math.Round(f)))
	return nil
}

// sizeSuffixExp 把 util-linux 人类可读 SIZE 列的 SI/IEC 单位字母映射到其
// 乘数的 log2。humanizer 是 1024 基："G"、"Gi"、"GiB" 都表示 2^30。
var sizeSuffixExp = map[byte]uint{
	'k': 10, 'm': 20, 'g': 30, 't': 40, 'p': 50, 'e': 60, 'z': 70, 'y': 80,
}

// parseHumanSize 解码人类可读尺寸字符串（"8G"、"512"、"1.5MiB"、"32kB"）
// 为字节。1024 基，与 util-linux 的 size_to_human_string 一致。
func parseHumanSize(s string) (int64, error) {
	s = strings.ToLower(strings.TrimSpace(s))
	if s == "" {
		return 0, fmt.Errorf("empty size string")
	}
	i := 0
	for i < len(s) && (s[i] >= '0' && s[i] <= '9' || s[i] == '.') {
		i++
	}
	num, suf := s[:i], s[i:]
	if num == "" {
		return 0, fmt.Errorf("no numeric part in size %q", s)
	}
	f, err := strconv.ParseFloat(num, 64)
	if err != nil {
		return 0, fmt.Errorf("bad numeric part in size %q", s)
	}
	mult := 1.0
	if suf != "" && suf != "b" {
		suf = strings.TrimSuffix(strings.TrimSuffix(suf, "b"), "i")
		if len(suf) != 1 {
			return 0, fmt.Errorf("unknown size suffix in %q", s)
		}
		exp, ok := sizeSuffixExp[suf[0]]
		if !ok {
			return 0, fmt.Errorf("unknown size suffix in %q", s)
		}
		mult = math.Ldexp(1, int(exp))
	}
	v := math.Round(f * mult)
	if v < 0 || v > math.MaxInt64 {
		return 0, fmt.Errorf("size out of range: %q", s)
	}
	return int64(v), nil
}

type lsblkNode struct {
	Name     string   `json:"name"`
	MAJMIN   string   `json:"maj:min"`
	Type     string   `json:"type"`
	UUID     string   `json:"uuid"`
	Fstype   string   `json:"fstype"`
	Label    string   `json:"label"`
	ReadOnly bool     `json:"ro"`
	Size     flexSize `json:"size"`
	// WWN/Serial 是硬件强身份列（naslo-ulf）。JSON 缺列/null 解码为 Go 零值
	// ""——合法缺席；非空字符串逐字进入 DeviceNode，解析器不加工、不推断。
	WWN      string      `json:"wwn"`
	Serial   string      `json:"serial"`
	Children []lsblkNode `json:"children"`
}

// blockTopology 是一次 lsblk 输出的两个投影：扁平节点（父链已解析为
// major:minor）与文件系统身份条目。
type blockTopology struct {
	Nodes       []DeviceNode
	Filesystems []Filesystem
}

// parseLSBLK 把嵌套的 lsblk 树摊平。带 fstype/uuid 的节点在自己的设备号上
// 携带一个文件系统；无 maj:min 的节点没有内核身份，无从关联（跳过）。
// lsblk 报告父节点 NAME；名字在单次输出内唯一，一遍摊平即可解析父链。
func parseLSBLK(stdout []byte) (*blockTopology, error) {
	var doc struct {
		Devices []lsblkNode `json:"blockdevices"`
	}
	if err := json.Unmarshal(stdout, &doc); err != nil {
		return nil, fmt.Errorf("parse lsblk output: %w", err)
	}
	type flatNode struct {
		node   lsblkNode
		parent string
	}
	var flat []flatNode
	var walk func(nodes []lsblkNode, parent string)
	walk = func(nodes []lsblkNode, parent string) {
		for _, n := range nodes {
			flat = append(flat, flatNode{node: n, parent: parent})
			walk(n.Children, n.Name)
		}
	}
	walk(doc.Devices, "")

	byName := make(map[string]string, len(flat))
	for _, f := range flat {
		if f.node.MAJMIN != "" {
			byName[f.node.Name] = f.node.MAJMIN
		}
	}
	topo := &blockTopology{Nodes: make([]DeviceNode, 0, len(flat))}
	for _, f := range flat {
		if f.node.MAJMIN == "" {
			continue // 无内核身份——无从关联
		}
		n := DeviceNode{
			Name:       f.node.Name,
			MajorMinor: f.node.MAJMIN,
			Type:       f.node.Type,
			SizeBytes:  int64(f.node.Size),
			ReadOnly:   f.node.ReadOnly,
			Fstype:     f.node.Fstype,
			UUID:       f.node.UUID,
			Label:      f.node.Label,
			WWN:        f.node.WWN,
			Serial:     f.node.Serial,
		}
		if f.parent != "" {
			n.ParentMajorMinor = byName[f.parent]
		}
		topo.Nodes = append(topo.Nodes, n)
		if f.node.UUID != "" || f.node.Fstype != "" {
			topo.Filesystems = append(topo.Filesystems, Filesystem{
				UUID: f.node.UUID, Fstype: f.node.Fstype, Label: f.node.Label,
				Device: f.node.MAJMIN,
			})
		}
	}
	return topo, nil
}
