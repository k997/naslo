package btrfs

// 观察面与解析面:btrfs filesystem show/usage/df、subvolume list 的只读
// 投影(命令类在 commands.go;解析钉死记录见 doc.go)。

import (
	"bufio"
	"context"
	"fmt"
	"strconv"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// FSDevice 是 btrfs 文件系统的一个成员设备行。
type FSDevice struct {
	Devid     int
	SizeBytes int64
	UsedBytes int64
	Path      string
	// Missing=true = 设备行带 MISSING 尾注(设备缺席,或非 root 降级形态
	// 的 size 0 used 0)。观察面绝不把 Missing 冒充为在场。
	Missing bool
}

// Filesystem 是 show 输出里的一个 btrfs 文件系统。
type Filesystem struct {
	Label        string // none → ""
	UUID         string
	TotalDevices int
	FSBytesUsed  int64
	Devices      []FSDevice
	// MalformedN 是该 FS 块内解析失败的数值字段个数(Total devices/FS
	// bytes used/devid 行的数值词形漂移):非零 = 数值事实不可核,消费方
	// 必须按 UNVERIFIABLE 处理,不得把折零当事实消费(lvm
	// UnverifiableReason 同款纪律;行内非数值事实如 path 仍如实保留)。
	MalformedN int
}

// Incomplete 报告该 FS 的观察是否不完整(任一成员 MISSING)。
func (f Filesystem) Incomplete() bool {
	for _, d := range f.Devices {
		if d.Missing {
			return true
		}
	}
	return false
}

// ParseFilesystemShow 解析「btrfs filesystem show --raw」全文(可含多个
// 文件系统;首行 Label 行开启一个 FS,devid 行归它)。
func ParseFilesystemShow(raw string) []Filesystem {
	var out []Filesystem
	var cur *Filesystem
	flush := func() {
		if cur != nil {
			out = append(out, *cur)
			cur = nil
		}
	}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		switch {
		case strings.HasPrefix(trimmed, "Label:"):
			flush()
			cur = &Filesystem{}
			// 「Label: 'b1'  uuid: 28e86d4c-…」/「Label: none  uuid: …」
			rest := strings.TrimSpace(strings.TrimPrefix(trimmed, "Label:"))
			label, uuidPart, _ := strings.Cut(rest, "uuid:")
			cur.Label = strings.Trim(strings.TrimSpace(label), "'")
			if cur.Label == "none" {
				cur.Label = ""
			}
			cur.UUID = strings.TrimSpace(uuidPart)
		case strings.HasPrefix(trimmed, "Total devices") && cur != nil:
			fields := strings.Fields(trimmed)
			// Total devices 2 FS bytes used 163840
			if len(fields) >= 3 {
				if n, err := strconv.Atoi(fields[2]); err != nil {
					cur.MalformedN++
				} else {
					cur.TotalDevices = n
				}
			}
			for i, f := range fields {
				if f == "used" && i+1 < len(fields) {
					if v, err := strconv.ParseInt(fields[i+1], 10, 64); err != nil {
						cur.MalformedN++
					} else {
						cur.FSBytesUsed = v
					}
				}
			}
		case strings.HasPrefix(trimmed, "devid") && cur != nil:
			if d, bad, ok := parseDeviceRow(trimmed); ok {
				cur.MalformedN += bad
				cur.Devices = append(cur.Devices, d)
			}
		}
	}
	flush()
	return out
}

// parseDeviceRow 解析成员行「devid 1 size 536870912 used 129171456 path
// /dev/loop6」与降级形态「devid 1 size 0 used 0 path /dev/sda2 MISSING」。
// 路径按行尾原文恢复(naslo-frvt):"path" 关键字之后到行尾的原文就是
// 路径——by-id 引用携带厂商/产品词,含空格的设备路径不截断;MISSING
// 尾注(缺席/非 root 降级,2026-10-06/19 实机逐字)从行尾剥离。逐字段
// 取首 token 会把含空格路径截断,创建读回的成员覆盖审计认不了账。
// 数值字段(devid/size/used)词形漂移不折零冒充事实:计入返回的 malformed
// 个数,由调用方落 MalformedN(非数值事实如 path 仍如实保留)。
func parseDeviceRow(line string) (FSDevice, int, bool) {
	trimmed := strings.TrimSpace(line)
	fields := strings.Fields(trimmed)
	if len(fields) < 8 || fields[0] != "devid" {
		return FSDevice{}, 0, false
	}
	var malformed int
	var d FSDevice
	if n, err := strconv.Atoi(fields[1]); err != nil {
		malformed++
	} else {
		d.Devid = n
	}
	for i := 2; i+1 < len(fields); i++ {
		switch fields[i] {
		case "size":
			if v, err := strconv.ParseInt(fields[i+1], 10, 64); err != nil {
				malformed++
			} else {
				d.SizeBytes = v
			}
		case "used":
			if v, err := strconv.ParseInt(fields[i+1], 10, 64); err != nil {
				malformed++
			} else {
				d.UsedBytes = v
			}
		}
	}
	// MISSING 尾注:MISSING token 与路径之间是空白(实机词形「… path
	// /dev/sda2 MISSING」);路径自身以 MISSING 结尾(/dev/MISSING 词形,
	// 无空白先行)不是尾注,不误剥。剥离后路径为空的行(「path MISSING」
	// 裸尾注形态)按缺席设备如实接受:Path="" + Missing=true,观察面绝不
	// 把缺席冒充在场,也不把尾注词渲染成路径。
	rest, missing := cutMissingTail(trimmed)
	d.Missing = missing
	// "path" 关键字定位:行首固定前缀「devid N size S used U」不含该词,
	// 首个「 path」即关键字;路径值内的 "path" 都粘连在更大 token 里,首
	// 次出现恒为关键字。关键字之后到行尾(去 MISSING 尾注后)的原文经
	// TrimSpace 即路径——含空格词形逐字保留。
	marker := strings.Index(rest, " path")
	if marker < 0 {
		return FSDevice{}, malformed, false
	}
	d.Path = strings.TrimSpace(rest[marker+len(" path"):])
	return d, malformed, true
}

// cutMissingTail 从行尾剥离 MISSING 尾注:返回去掉尾注与前导空白的余文。
func cutMissingTail(line string) (string, bool) {
	if !strings.HasSuffix(line, "MISSING") {
		return line, false
	}
	head := line[:len(line)-len("MISSING")]
	if head == "" || (head[len(head)-1] != ' ' && head[len(head)-1] != '\t') {
		return line, false // MISSING 是路径自身的尾段,不是尾注
	}
	return strings.TrimRight(head, " \t"), true
}

// ChunkDevice 是一个段(profile)在单设备上的分布。
type ChunkDevice struct {
	Path  string
	Bytes int64
}

// ChunkUsage 是一个分配段:种类(Data/Metadata/System/GlobalReserve)、
// profile(RAID1/single/DUP/RAID10/…)、总量与用量。
type ChunkUsage struct {
	Kind      string
	Profile   string
	SizeBytes int64
	UsedBytes int64
	Devices   []ChunkDevice
}

// Usage 是「filesystem usage --raw」的投影(容量语义的观察事实;消费方
// 必须带上 CAPACITY_APPROXIMATE 的口径——这是分配视图,不是上界承诺)。
type Usage struct {
	DeviceSize        int64
	DeviceAllocated   int64
	DeviceUnallocated int64
	DeviceMissing     int64
	DeviceSlack       int64
	Used              int64
	FreeEstimate      int64
	FreeEstimateMin   int64
	FreeStatfs        int64
	DataRatio         float64
	MetadataRatio     float64
	GlobalReserve     int64
	MultipleProfiles  bool
	Chunks            []ChunkUsage
	Unallocated       []ChunkDevice
	// MalformedN 是报告内解析失败的数值字段个数(Overall/段头/设备行的
	// 数值词形漂移):非零 = 数值事实不可核,消费方必须按 UNVERIFIABLE
	// 处理,不得把折零当事实消费(lvm UnverifiableReason 同款纪律)。
	MalformedN int
}

// ParseFilesystemUsage 解析 usage --raw 全文(纯函数)。
func ParseFilesystemUsage(raw string) Usage {
	u := Usage{}
	var cur *ChunkUsage
	inUnallocated := false
	sc := bufio.NewScanner(strings.NewReader(raw))
	for sc.Scan() {
		line := strings.TrimRight(sc.Text(), "\r")
		trimmed := strings.TrimSpace(line)
		switch {
		case trimmed == "" || trimmed == "Overall:":
			continue
		case strings.HasPrefix(trimmed, "Unallocated"):
			inUnallocated, cur = true, nil
			// 「Unallocated:」行本身无设备;有的版本在此行带总数字。
		case strings.HasPrefix(trimmed, "Data,") || strings.HasPrefix(trimmed, "Metadata,") ||
			strings.HasPrefix(trimmed, "System,") || strings.HasPrefix(trimmed, "GlobalReserve"):
			inUnallocated = false
			ch, bad, ok := parseChunkHeader(trimmed)
			if ok {
				u.MalformedN += bad
				u.Chunks = append(u.Chunks, ch)
				cur = &u.Chunks[len(u.Chunks)-1]
			}
		case strings.HasPrefix(trimmed, "/dev/"):
			path, bytes, bad := parseDeviceBytes(trimmed)
			if bad {
				u.MalformedN++
			}
			dev := ChunkDevice{Path: path, Bytes: bytes}
			switch {
			case inUnallocated:
				u.Unallocated = append(u.Unallocated, dev)
			case cur != nil:
				cur.Devices = append(cur.Devices, dev)
			}
		case strings.Contains(trimmed, ":"):
			parseOverallField(&u, trimmed)
		}
	}
	return u
}

// parseChunkHeader 解析「Data,RAID1: Size:67108864, Used:0 (0.00%)」与
// df 形态「Data, RAID1: total=67108864, used=0」(两种逗号形态都吃)。
// size/total/used 数值词形漂移计入返回的 malformed 个数(不折零冒充
// 事实)。
func parseChunkHeader(line string) (ChunkUsage, int, bool) {
	head, body, ok := strings.Cut(line, ":")
	if !ok {
		return ChunkUsage{}, 0, false
	}
	kind, profile := head, ""
	if k, p, ok2 := strings.Cut(head, ","); ok2 {
		kind, profile = strings.TrimSpace(k), strings.TrimSpace(p)
	}
	var malformed int
	var ch ChunkUsage
	ch.Kind, ch.Profile = kind, profile
	for _, kv := range strings.Split(body, ",") {
		kv = strings.TrimSpace(kv)
		var k, v string
		if kk, vv, ok2 := strings.Cut(kv, ":"); ok2 {
			k, v = kk, vv
		} else if kk, vv, ok3 := strings.Cut(kv, "="); ok3 {
			k, v = kk, vv
		} else {
			continue
		}
		num, numOK := parseLeadingInt(v)
		switch strings.TrimSpace(strings.ToLower(k)) {
		case "size", "total":
			if numOK {
				ch.SizeBytes = num
			} else {
				malformed++
			}
		case "used":
			if numOK {
				ch.UsedBytes = num
			} else {
				malformed++
			}
		}
	}
	return ch, malformed, true
}

// parseDeviceBytes 解析设备行「/dev/loop6	  67108864」;数值词形漂移
// 不折零冒充事实(第三返回值=true 时计入 malformed)。
func parseDeviceBytes(line string) (string, int64, bool) {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return strings.TrimSpace(line), 0, true
	}
	v, err := strconv.ParseInt(fields[len(fields)-1], 10, 64)
	if err != nil {
		return fields[0], 0, true
	}
	return fields[0], v, false
}

// parseOverallField 解析 Overall 块的键值行(缩进制表 + 键: 值)。本面
// 消费的数值字段词形漂移计入 u.MalformedN(不折零冒充事实);本面不消费
// 的键不计数。
func parseOverallField(u *Usage, line string) {
	key, val, ok := strings.Cut(line, ":")
	if !ok {
		return
	}
	key = strings.TrimSpace(strings.TrimPrefix(key, "Overall:"))
	key = strings.TrimSpace(key)
	num, numOK := parseLeadingInt(val)
	accept := func(dst *int64) {
		if numOK {
			*dst = num
		} else {
			u.MalformedN++
		}
	}
	switch key {
	case "Device size":
		accept(&u.DeviceSize)
	case "Device allocated":
		accept(&u.DeviceAllocated)
	case "Device unallocated":
		accept(&u.DeviceUnallocated)
	case "Device missing":
		accept(&u.DeviceMissing)
	case "Device slack":
		accept(&u.DeviceSlack)
	case "Used":
		accept(&u.Used)
	case "Free (estimated)":
		accept(&u.FreeEstimate)
		if i := strings.Index(val, "(min:"); i >= 0 {
			if m, ok2 := parseLeadingInt(val[i:]); ok2 {
				u.FreeEstimateMin = m
			} else {
				u.MalformedN++
			}
		}
	case "Free (statfs, df)":
		accept(&u.FreeStatfs)
	case "Global reserve":
		accept(&u.GlobalReserve)
	case "Multiple profiles":
		u.MultipleProfiles = strings.TrimSpace(val) == "yes"
	case "Data ratio":
		u.DataRatio = parseLeadingFloat(val)
	case "Metadata ratio":
		u.MetadataRatio = parseLeadingFloat(val)
	}
}

// parseLeadingInt 取首个整数(跳过前导空白;"474808320	(min: …)" → 头数)。
// 无数字可取 = 数值词形漂移,ok=false——0 是可被下游当真的数字,折零
// 冒充事实违反 fail-closed(lvm sizeOf 同款纪律)。
func parseLeadingInt(s string) (int64, bool) {
	i := 0
	for i < len(s) && (s[i] < '0' || s[i] > '9') && s[i] != '-' {
		i++
	}
	j := i
	if j < len(s) && s[j] == '-' {
		j++
	}
	for j < len(s) && s[j] >= '0' && s[j] <= '9' {
		j++
	}
	v, err := strconv.ParseInt(s[i:j], 10, 64)
	if err != nil {
		return 0, false
	}
	return v, true
}

func parseLeadingFloat(s string) float64 {
	f, _ := strconv.ParseFloat(strings.Fields(strings.TrimSpace(s))[0], 64)
	return f
}

// Subvolume 是 subvolume list 的一行。
type Subvolume struct {
	ID       int
	Gen      int
	TopLevel int
	Path     string
}

// ParseSubvolumeList 解析「btrfs subvolume list <path>」全文:
// 「ID 256 gen 9 top level 5 path sv0」。
func ParseSubvolumeList(raw string) []Subvolume {
	var out []Subvolume
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) < 4 || fields[0] != "ID" {
			continue
		}
		var sv Subvolume
		sv.ID, _ = strconv.Atoi(fields[1])
		i := 2
		for i < len(fields) {
			switch fields[i] {
			case "gen":
				if i+1 < len(fields) {
					sv.Gen, _ = strconv.Atoi(fields[i+1])
				}
				i += 2
			case "top":
				if i+2 < len(fields) && fields[i+1] == "level" {
					sv.TopLevel, _ = strconv.Atoi(fields[i+2])
					i += 3
				} else {
					i++
				}
			case "path":
				sv.Path = strings.Join(fields[i+1:], " ")
				i = len(fields)
			default:
				i++
			}
		}
		out = append(out, sv)
	}
	return out
}

// 命令类名(注册表键)。
const (
	ClassFSShow     = "btrfs.filesystem.show"
	ClassFSUsage    = "btrfs.filesystem.usage"
	ClassFSDf       = "btrfs.filesystem.df"
	ClassSubvolList = "btrfs.subvolume.list"
)

// Observer 是 show 的读端口(生产命令类;测试注入 golden)。raw 是 stdout。
type Observer interface {
	FSShow(ctx context.Context) (string, error)
	FSUsage(ctx context.Context, path string) (string, error)
	FSDf(ctx context.Context, path string) (string, error)
	SubvolumeList(ctx context.Context, path string) (string, error)
}

// ExecObserver 是经 executil 命令类的生产 Observer。
type ExecObserver struct{}

// FSShow 实现 Observer:btrfs filesystem show --raw(全 FS 列举)。
func (ExecObserver) FSShow(ctx context.Context) (string, error) {
	res, err := executil.Run(ctx, ClassFSShow, []string{"filesystem", "show", "--raw"}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassFSShow, res)
}

// FSUsage 实现 Observer:btrfs filesystem usage --raw <path>。
func (ExecObserver) FSUsage(ctx context.Context, path string) (string, error) {
	res, err := executil.Run(ctx, ClassFSUsage, []string{"filesystem", "usage", "--raw", path}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassFSUsage, res)
}

// FSDf 实现 Observer:btrfs filesystem df --raw <path>。
func (ExecObserver) FSDf(ctx context.Context, path string) (string, error) {
	res, err := executil.Run(ctx, ClassFSDf, []string{"filesystem", "df", "--raw", path}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassFSDf, res)
}

// SubvolumeList 实现 Observer:btrfs subvolume list <path>。
func (ExecObserver) SubvolumeList(ctx context.Context, path string) (string, error) {
	res, err := executil.Run(ctx, ClassSubvolList, []string{"subvolume", "list", path}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassSubvolList, res)
}

// checkedStdout 把非零退出归类为 typed OBSERVATION_STALE(含 stderr 首行;
// btrfs 对权限不足/非成员路径各有一族诊断,退出码只做成败分诊)。
func checkedStdout(class string, res executil.Result) (string, error) {
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(string(res.Stderr))
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			msg = msg[:i]
		}
		const max = 256
		if len(msg) > max {
			msg = msg[:max]
		}
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("btrfs: %s exited %d: %s", class, res.ExitCode, msg))
	}
	return string(res.Stdout), nil
}
