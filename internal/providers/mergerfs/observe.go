package mergerfs

// 观察面:挂载表的 fuse.mergerfs 条目扫描 + .mergerfs 伪文件的配置 xattr
// (证据分离纪律见 doc.go:挂载点在场 ≠ 分支可知,两者分开观察)。

import (
	"context"
	"fmt"
	"sort"
	"strconv"
	"strings"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// FSType 是挂载表里 mergerfs 的内核类型词(2026-10-06 实测)。
const FSType = "fuse.mergerfs"

// MountEntry 是挂载表里一条 mergerfs 挂载的投影(源字段保留内核原样——
// 默认形态是 "0:1" 内部序号,fsname= 设了才换;绝不从中解析分支)。
type MountEntry struct {
	MountPoint string
	Source     string
	Options    string
}

// MountObserver 读挂载表并投影 mergerfs 条目(Reader 是域侧自声明端口,
// 与本地盘/远程挂载同一事实源 /proc/self/mountinfo)。
type MountObserver struct {
	Reader storage.MountTableReader
}

// NewMountObserver 装配;Reader 缺席是部署错误。
func NewMountObserver(reader storage.MountTableReader) (*MountObserver, error) {
	if reader == nil {
		return nil, errs.E(errs.CodeInternal, "mergerfs: observer requires a mount table reader")
	}
	return &MountObserver{Reader: reader}, nil
}

// ObserveAll 投影挂载表里全部 mergerfs 条目(顺序 = mountinfo 行序)。
// 挂载表读不出 = typed OBSERVATION_STALE(读不出 ≠ 没挂,fail closed)。
func (o *MountObserver) ObserveAll(ctx context.Context) ([]MountEntry, error) {
	raw, err := o.Reader.ReadMountTable(ctx)
	if err != nil {
		return nil, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mergerfs: mount table unreadable: %v", err))
	}
	return ScanMountinfo(raw), nil
}

// Observe 单挂载点的投影(条目不存在时 Mounted=false——"没挂"是观察
// 事实,不是错误)。
type ObserveResult struct {
	Mounted bool
	Entry   MountEntry
}

// Observe 挂载点 → mergerfs 条目。
func (o *MountObserver) Observe(ctx context.Context, mountPoint string) (ObserveResult, error) {
	entries, err := o.ObserveAll(ctx)
	if err != nil {
		return ObserveResult{}, err
	}
	for _, e := range entries {
		if e.MountPoint == mountPoint {
			return ObserveResult{Mounted: true, Entry: e}, nil
		}
	}
	return ObserveResult{}, nil
}

// ScanMountinfo 扫描 mountinfo 全文,返回 fuse.mergerfs 条目(纯函数)。
// 行形态与解析容忍度同 remotemount 的实测(内核 proc_pid_mountinfo;
// 分隔符 "-" 之后是 fstype/源/super 选项),独立实现,跨 Provider 不互
// import。畸形行是观察噪声,跳过。
func ScanMountinfo(raw string) []MountEntry {
	var out []MountEntry
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(line)
		sep := -1
		for i := 4; i < len(fields); i++ {
			if fields[i] == "-" {
				sep = i
				break
			}
		}
		if sep < 0 || sep+2 >= len(fields) {
			continue
		}
		if fields[sep+1] != FSType {
			continue
		}
		mp := unescapeMountField(fields[4])
		// super-options 槽的守卫(naslo-xmror,remotemount 同形):边界判定
		// 只保证到 sep+2;以 source 收尾的畸形行(无 super-options)此前
		// 越界 panic——缺失字段按观察噪声容忍(条目保留,Options 留空)。
		entry := MountEntry{MountPoint: mp, Source: unescapeMountField(fields[sep+2])}
		if sep+3 < len(fields) {
			entry.Options = fields[sep+3]
		}
		out = append(out, entry)
	}
	return out
}

// unescapeMountField 解码 mountinfo 路径字段的八进制转义(内核编码;
// remotemount 同款实现,独立拷贝避免跨 Provider 耦合)。
func unescapeMountField(s string) string {
	if !strings.Contains(s, "\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		if s[i] == '\\' && i+3 < len(s) && isOctalDigits(s[i+1:i+4]) {
			v := 0
			for j := i + 1; j < i+4; j++ {
				v = v*8 + int(s[j]-'0')
			}
			b.WriteByte(byte(v))
			i += 3
			continue
		}
		b.WriteByte(s[i])
	}
	return b.String()
}

func isOctalDigits(s string) bool {
	if len(s) != 3 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '7' {
			return false
		}
	}
	return true
}

// Branch 是配置 xattr 里一个分支的投影(mode 逐字:RW/RO)。
type Branch struct {
	Path string
	Mode string
}

// Config 是 .mergerfs 伪文件配置 xattr 的投影(2026-10-06 实测键族;
// 未列出的键逐字进 Extra,本包不解释)。
type Config struct {
	// BranchesRaw 是 user.mergerfs.branches 原文("/b0=RW:/b1=RW")。
	BranchesRaw string
	// Srcmounts 是 user.mergerfs.srcmounts 原文("/b0:/b1";分支的旧拼写)。
	Srcmounts string
	// MinFreeSpaceBytes / FSName / Version / MountPath / PID 是常用键。
	MinFreeSpaceBytes int64
	FSName            string
	Version           string
	MountPath         string
	PID               int
	// Extra 是其余 user.mergerfs.* 键(逐字;确定序)。
	Extra []ConfigKV
}

// ConfigKV 是一个透传键值。
type ConfigKV struct {
	Key   string
	Value string
}

// xattrPrefix 是配置键前缀(实测全部配置都在 user.mergerfs.* 下)。
const xattrPrefix = "user.mergerfs."

// XattrLister 是 .mergerfs 伪文件的 xattr 读端口(生产实现走
// listxattr/getxattr 原生系统调用,见 xattr.go;测试注入金样本键值)。
type XattrLister interface {
	// ListXattrs 返回 <mountPoint>/.mergerfs 上的全部 (键, 值) 对。文件
	// 不存在(挂载点没有 mergerfs)时返回 (nil, nil)——没有配置是事实。
	ListXattrs(ctx context.Context, mountPoint string) ([]ConfigKV, error)
}

// ObserveConfig 读并折叠一个挂载点的配置(只读)。
func ObserveConfig(ctx context.Context, r XattrLister, mountPoint string) (Config, error) {
	kvs, err := r.ListXattrs(ctx, mountPoint)
	if err != nil {
		return Config{}, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mergerfs: config xattrs unreadable on %s: %v", mountPoint, err))
	}
	return BuildConfig(kvs)
}

// BuildConfig 把键值对折叠成 Config(纯函数;键带不带 user.mergerfs. 前缀
// 都吃——getfattr 渲染与原生 listxattr 两种来源同一入口)。
func BuildConfig(kvs []ConfigKV) (Config, error) {
	c := Config{}
	for _, kv := range kvs {
		key := strings.TrimPrefix(kv.Key, xattrPrefix)
		val := kv.Value
		switch key {
		case "branches":
			c.BranchesRaw = val
		case "srcmounts":
			c.Srcmounts = val
		case "minfreespace":
			n, err := parseIntStrict(val)
			if err != nil {
				return Config{}, err
			}
			c.MinFreeSpaceBytes = n
		case "fsname":
			c.FSName = val
		case "version":
			c.Version = val
		case "mount":
			c.MountPath = val
		case "pid":
			n, err := parseIntStrict(val)
			if err != nil {
				return Config{}, err
			}
			c.PID = int(n)
		default:
			c.Extra = append(c.Extra, ConfigKV{Key: key, Value: val})
		}
	}
	sort.SliceStable(c.Extra, func(i, j int) bool { return c.Extra[i].Key < c.Extra[j].Key })
	return c, nil
}

// Branches 把 branches 原文拆成分支(2026-10-06 实测形态 "/b0=RW:/b1=RW";
// 不带 =mode 的分支按 mode 空——是 RO 侧拼写还是旧版本差异,逐字保留,
// 不猜)。冒号分隔、无转义形态(mergerfs 分支路径含冒号须用 glob 转义,
// 该形态未实测,出现时按单分支透传,VM 腿钉)。
func (c Config) Branches() []Branch {
	raw := c.BranchesRaw
	if raw == "" {
		raw = c.Srcmounts
	}
	if raw == "" {
		return nil
	}
	var out []Branch
	for _, part := range strings.Split(raw, ":") {
		if part == "" {
			continue
		}
		path, mode, hasMode := strings.Cut(part, "=")
		b := Branch{Path: path}
		if hasMode {
			b.Mode = mode
		}
		out = append(out, b)
	}
	return out
}

// parseIntStrict 解整数字段;解不开是 typed 拒绝。前缀截断("123abc"→
// 123)或清零("abc"→0)都会把漂移值折成看似可当真的数字——PID=0 与
// minfreespace=0 都是真实语义,静默折算违反"Facts 逐字不造"(2026-10-06
// 清理:parseIntSafe 的截断面删除)。
func parseIntStrict(s string) (int64, error) {
	v, err := strconv.ParseInt(strings.TrimSpace(s), 10, 64)
	if err != nil {
		return 0, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("mergerfs: numeric config field %q is not an integer (upstream dialect drifted?)", s))
	}
	return v, nil
}
