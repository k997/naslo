package mdadm

// 观察面:/proc/mdstat(零特权)。生产观察面刻意不依赖 mdadm 命令——
// mdadm --detail/--scan 在非 root 下一律拒绝(2026-10-06 实测,doc.go),
// 而 /proc/mdstat 是内核自陈的阵列事实,任何运行 nasd 的宿主都可读。
// mdadm 命令输出的解析在 detail.go(纯函数,VM/效应腿消费)。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// Reader 是 /proc/mdstat 的读端口(生产 os.ReadFile;测试注入 golden)。
// raw 不存在时实现必须返回 fs.ErrNotExist 包裹错误(缺席是事实,不是故障)。
type Reader interface {
	ReadMDStat(ctx context.Context) (string, error)
}

// ReaderFunc 是 Reader 的函数适配器。
type ReaderFunc func(ctx context.Context) (string, error)

// ReadMDStat 实现 Reader。
func (f ReaderFunc) ReadMDStat(ctx context.Context) (string, error) { return f(ctx) }

// MDMember 是 /proc/mdstat 阵列行上的一个成员槽:设备名、槽位与旗标。
// 设备名是别名(名字从不是身份);身份钉扎在执行面按稳定引用+闸重核。
type MDMember struct {
	Device      string
	Index       int
	Faulty      bool // (F)
	Spare       bool // (S)
	WriteMostly bool // (W)
}

// MDSync 是一次重建/同步的有界进度观察(只读退化信号;本包没有任何动作
// 消费它作为写触发)。
type MDSync struct {
	Action  string // resync / recovery / reshape / check / resync ...
	Percent float64
	Finish  string // "finish=0.0min" 原样
	Speed   string // "speed=201216K/sec" 原样
}

// MDArray 是 /proc/mdstat 里的一个阵列投影。
type MDArray struct {
	Device   string // "md1"(内核名,别名)
	Active   bool   // active / inactive
	Level    string // raid1
	Metadata string // super 1.2("" = 行上没有)
	Blocks   int64
	Chunk    string // "512k"(原样;"" = 阵列行无 chunk 段)
	// HealthTotal / HealthInSync 是 [2/1] 的两个数;HealthBits 是 "[U_]"
	// 的逐位健康串。raid0 等无健康段的阵列两者为 -1/""(缺席,不是零)。
	HealthTotal  int
	HealthInSync int
	HealthBits   string
	Members      []MDMember
	Sync         *MDSync // nil = 无进行中的同步
}

// MDObservation 是一次 /proc/mdstat 扫描的结论。Available=false = 内核
// 没有 mdstat(未装载 md_mod / 无 MD 支持)——如实事实,不是错误;
// Arrays 为空 = 有 MD 子系统但当前没有阵列。
//
// FormatDrift=true 时本观察是 UNKNOWN 而不是「无阵列」:mdstat 里出现
// 了阵列词形的行,但其成员段(或行上某个 token)解不出承诺的形状——
// 内核词形漂移/畸形样本下阵列清单不完整,空集只是「没解出来的部分」
// 的事实,绝不得当作「没有阵列」消费(naslo-mcg9:严格解析——不认识
// 的形状答 UNKNOWN,不答空集;对照 zfs facts 全轴 Unknown 同纪律)。
type MDObservation struct {
	Available     bool
	Personalities []string
	Arrays        []MDArray
	FormatDrift   bool
}

// Observe 读 /proc/mdstat 并投影全部阵列。读失败(除缺席)是观察基础
// 设施故障,typed OBSERVATION_STALE——读不出 ≠ 没有阵列,绝不把读失败
// 当否定证据(fail closed,纪律 5)。
func Observe(ctx context.Context, r Reader) (MDObservation, error) {
	raw, err := r.ReadMDStat(ctx)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return MDObservation{}, nil
		}
		return MDObservation{}, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mdadm: /proc/mdstat unreadable: %v", err))
	}
	return ParseMDStat(raw), nil
}

// ParseMDStat 解析 /proc/mdstat 全文(纯函数,同输入恒同输出)。与阵列
// 词形无关的噪声行跳过;阵列词形的行(mdN : …)必须整体可解——成员段
// 缺席或行上任何 token 解不出承诺形状都置 FormatDrift(naslo-mcg9:
// lenient 解析会把内核格式漂移呈现成「无阵列」,严格解析把同一个世界
// 呈现为 UNKNOWN)。
func ParseMDStat(raw string) MDObservation {
	obs := MDObservation{}
	var cur *MDArray
	flush := func() {
		if cur != nil {
			obs.Arrays = append(obs.Arrays, *cur)
			cur = nil
		}
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "Personalities"):
			for _, p := range strings.Split(strings.TrimPrefix(trimmed, "Personalities :"), " ") {
				p = strings.TrimSpace(p)
				if p == "" {
					continue
				}
				obs.Personalities = append(obs.Personalities, strings.Trim(p, "[]"))
			}
		case trimmed == "":
			flush()
		case strings.Contains(trimmed, " : ") && !strings.HasPrefix(trimmed, "unused"):
			flush()
			arr, drifted := parseArrayHeader(trimmed)
			if drifted {
				obs.FormatDrift = true
			}
			if arr == nil {
				continue
			}
			cur = arr
		case strings.HasPrefix(trimmed, "["):
			// 进度行("[=====>...] resync = 38.4% ..."),在成员段之后。
			if cur != nil && cur.Sync == nil {
				cur.Sync = parseSyncLine(trimmed)
			}
		case cur != nil && cur.Blocks == 0:
			parseArrayStatLine(cur, trimmed)
		}
	}
	flush()
	return obs
}

// parseArrayHeader 解析阵列头行「md1 : active raid1 loop1[1](F) loop0[0]」。
// 第二返回值是 drift 标记(naslo-mcg9):行首是 md 阵列词形而内容解不出
// 承诺形状(成员段缺席/任何 token 不是可解成员词形)时置位——此时返回
// 的 arr 可为 nil(整体不可解)或部分成员的部分投影(部分可解),消费方
// 以 FormatDrift 为准把本观察当 UNKNOWN。行首不是 md 词形的「X : Y」行
// 与阵列无关,原样跳过不置 drift。
func parseArrayHeader(line string) (*MDArray, bool) {
	head, members, ok := strings.Cut(line, " : ")
	if !ok {
		return nil, false
	}
	fields := strings.Fields(head + " " + members)
	if len(fields) < 3 {
		// md 词形而成员段缺席(如「md2 : active raid1」残留行):不是
		// 「无阵列」的事实,是解不出的形状。
		return nil, mdArrayHead(head)
	}
	arr := &MDArray{Device: fields[0], HealthTotal: -1}
	rest := fields[1:]
	// 状态词与级别词:active|inactive 后跟 raidN(顺序实测恒定,宽容处理)。
	var memberTokens []string
	for _, f := range rest {
		switch {
		case f == "active":
			arr.Active = true
		case f == "inactive":
		case strings.HasPrefix(f, "raid"):
			arr.Level = f
		default:
			// 成员词形兜底:凡带槽位段([n] / (F))的 token 与其余未知词
			// 都按成员段解;解不出承诺形状的 token 是词形漂移证据。
			memberTokens = append(memberTokens, f)
		}
	}
	drift := false
	for _, tok := range memberTokens {
		if m, ok := parseMDMember(tok); ok {
			arr.Members = append(arr.Members, m)
		} else {
			drift = true
		}
	}
	if len(arr.Members) == 0 {
		// 一个成员都没解出来:整行不构成阵列投影(nil),但 md 词形 +
		// 成员段不可解(缺席或 token 全不可解)都是词形漂移证据——
		// 不是「无阵列」的事实。
		return nil, drift || mdArrayHead(head)
	}
	return arr, drift
}

// mdArrayHead 报告行首词是否 md 阵列词形(「md1」/「/dev/md127」,md 后
// 全数字)。这是「含 md 词汇」的判定:naslo-mcg9 的 drift 只对阵列词形
// 的行置位,其他「X : Y」行仍是噪声,不把任意畸形文本升级成 UNKNOWN。
func mdArrayHead(head string) bool {
	s := strings.TrimPrefix(strings.TrimSpace(head), "/dev/")
	if !strings.HasPrefix(s, "md") {
		return false
	}
	digits := s[len("md"):]
	if digits == "" {
		return false
	}
	for i := 0; i < len(digits); i++ {
		if digits[i] < '0' || digits[i] > '9' {
			return false
		}
	}
	return true
}

// parseMDMember 解析成员 token「loop1[1](F)」。括号内旗标词形封闭:
// F/S/W(实机钉死)之外的一切旗标 default 拒解——未来内核新旗标不可
// 静默剥掉按无旗标成员解析成功,整 token 是词形漂移证据(naslo-5tu2)。
func parseMDMember(tok string) (MDMember, bool) {
	var m MDMember
	base := tok
	// 旗标段 (F)/(S)/(W),可叠加。
	for strings.HasSuffix(base, ")") {
		open := strings.LastIndexByte(base, '(')
		if open < 0 {
			return m, false
		}
		switch base[open+1 : len(base)-1] {
		case "F":
			m.Faulty = true
		case "S":
			m.Spare = true
		case "W":
			m.WriteMostly = true
		default:
			return m, false
		}
		base = base[:open]
	}
	open := strings.LastIndexByte(base, '[')
	if open < 0 {
		return m, false
	}
	idx, err := strconv.Atoi(strings.TrimSuffix(base[open+1:], "]"))
	if err != nil {
		return m, false
	}
	m.Device = base[:open]
	m.Index = idx
	return m, true
}

// parseArrayStatLine 解析统计行「523264 blocks super 1.2 [2/1] [U_]」或
// 「1044480 blocks super 1.2 512k chunks」。
func parseArrayStatLine(arr *MDArray, line string) {
	fields := strings.Fields(line)
	if len(fields) == 0 {
		return
	}
	blocks, err := strconv.ParseInt(fields[0], 10, 64)
	if err != nil {
		return
	}
	arr.Blocks = blocks
	for i := 1; i < len(fields); i++ {
		switch {
		case fields[i] == "super" && i+1 < len(fields):
			arr.Metadata = fields[i+1]
			i++
		case strings.HasSuffix(fields[i], "chunks") || strings.HasSuffix(fields[i], "chunk"):
			arr.Chunk = fields[i-1]
		case strings.HasPrefix(fields[i], "[") && strings.Contains(fields[i], "/"):
			arr.HealthTotal, arr.HealthInSync = parseSlashBracket(fields[i])
		case fields[i] == "[UU]" || (strings.HasPrefix(fields[i], "[") && strings.Trim(fields[i], "[]") != "" && !strings.Contains(fields[i], "/")):
			arr.HealthBits = strings.Trim(fields[i], "[]")
		}
	}
}

// parseSyncLine 解析进度行「[=======>.............]  resync = 38.4%
// (201216/523264) finish=0.0min speed=201216K/sec」。注意实测形态里
// "resync = 38.4%" 的等号两侧带空格(动作词与百分比是分开的 token)。
func parseSyncLine(line string) *MDSync {
	s := &MDSync{}
	for _, tok := range strings.Fields(line) {
		switch {
		case tok == "resync" || tok == "recovery" || tok == "reshape" || tok == "check":
			s.Action = tok
		case strings.HasSuffix(tok, "%"):
			s.Percent, _ = strconv.ParseFloat(strings.TrimSuffix(tok, "%"), 64)
		case strings.HasPrefix(tok, "finish="):
			s.Finish = tok
		case strings.HasPrefix(tok, "speed="):
			s.Speed = tok
		}
	}
	if s.Action == "" {
		s.Action = "unknown"
	}
	return s
}

// parseSlashBracket 解析 "[2/1]" 形态:第一个数是配置槽位总数,第二个是
// 在线/同步数(2026-10-06 实测:healthy [2/2]、degraded [2/1])。
func parseSlashBracket(tok string) (total, inSync int) {
	inner := strings.Trim(tok, "[]")
	a, b, ok := strings.Cut(inner, "/")
	if !ok {
		return -1, -1
	}
	total, _ = strconv.Atoi(a)
	inSync, _ = strconv.Atoi(b)
	if total == 0 && inSync == 0 {
		return -1, -1
	}
	return total, inSync
}
