package mdadm

// 解析面:mdadm 命令输出的纯函数解析器(2026-10-06 容器 root 腿实机钉死,
// golden 见 testdata/)。本轮不执行 mdadm 命令——特权命令类与实机竖切归
// tests/vm 腿;这里钉住形态,效应腿只做胶水,不凭想象写解析(纪律 9)。

import (
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// DetailReport 是「mdadm --detail <device>」的投影(键值形态逐字,单位
// 块;2026-10-06 实测)。
type DetailReport struct {
	Device  string // "/dev/md1"
	Version string // "1.2"
	Level   string // "raid1"
	// ArraySizeBlocks 是「Array Size」的首个整数(KiB 块)。
	ArraySizeBlocks int64
	RaidDevices     int
	TotalDevices    int
	ActiveDevices   int
	WorkingDevices  int
	FailedDevices   int
	SpareDevices    int
	// deviceCountsComplete 表示 mdadm 输出完整且可解析地携带了 Raid/Total/
	// Active/Working/Failed/Spare Devices 六个计数。AddSpare 的写前安全闸
	// 必须区分「读到 0」与「字段缺席」，不能把缺失计数降级成零。
	deviceCountsComplete bool
	// State 是逗号清单拆分("clean, degraded" → ["clean","degraded"])。
	State []string
	// ConsistencyPolicy("resync"/"none"/...)。
	ConsistencyPolicy string
	// Name 是「<host>:<n>」形态(剥离 "(local to host ...)" 尾注)。
	Name string
	// UUID 是冒号十六进制 ARRAY UUID。
	UUID   string
	Chunk  string // "512K"("" = 无 chunk 段)
	Layout string
	Events int64
	// Members 是成员表(Number 可为 -1 = removed 行;RaidDevice -1 = "-")。
	Members []DetailMember
}

// DetailMember 是 --detail 成员表一行。
type DetailMember struct {
	Number     int // -1 = "-"
	MajorMinor string
	RaidDevice int // -1 = "-"
	State      string
	Device     string // 可能缺席(removed 行)
}

// ParseMDStatDetail 解析 --detail 全文。首行不是设备行 = 不可解析
// (typed SCHEMA_INVALID;调用方按源失败处理,不静默降级)。
func ParseMDStatDetail(raw string) (DetailReport, error) {
	var rep DetailReport
	const (
		countRaid = 1 << iota
		countTotal
		countActive
		countWorking
		countFailed
		countSpare
	)
	var countFields uint8
	lines := strings.Split(raw, "\n")
	if len(lines) == 0 || !strings.HasPrefix(strings.TrimSpace(lines[0]), "/dev/") {
		return DetailReport{}, errs.E(errs.CodeSchemaInvalid,
			"mdadm: --detail output does not start with a device line")
	}
	rep.Device = strings.TrimSuffix(strings.TrimSpace(lines[0]), ":")
	for _, line := range lines[1:] {
		key, val, ok := strings.Cut(line, ":")
		if !ok {
			parseDetailMemberRow(&rep, line)
			continue
		}
		key, val = strings.TrimSpace(key), strings.TrimSpace(val)
		intOf := func(s string) int64 {
			f := strings.Fields(s)
			if len(f) == 0 {
				return 0
			}
			v, _ := strconv.ParseInt(f[0], 10, 64)
			return v
		}
		countOf := func(s string) (int, bool) {
			f := strings.Fields(s)
			if len(f) == 0 {
				return 0, false
			}
			v, err := strconv.Atoi(f[0])
			return v, err == nil && v >= 0
		}
		switch key {
		case "Version":
			rep.Version = val
		case "Raid Level":
			rep.Level = val
		case "Array Size":
			rep.ArraySizeBlocks = intOf(val)
		case "Raid Devices":
			if v, ok := countOf(val); ok {
				rep.RaidDevices = v
				countFields |= countRaid
			}
		case "Total Devices":
			if v, ok := countOf(val); ok {
				rep.TotalDevices = v
				countFields |= countTotal
			}
		case "Active Devices":
			if v, ok := countOf(val); ok {
				rep.ActiveDevices = v
				countFields |= countActive
			}
		case "Working Devices":
			if v, ok := countOf(val); ok {
				rep.WorkingDevices = v
				countFields |= countWorking
			}
		case "Failed Devices":
			if v, ok := countOf(val); ok {
				rep.FailedDevices = v
				countFields |= countFailed
			}
		case "Spare Devices":
			if v, ok := countOf(val); ok {
				rep.SpareDevices = v
				countFields |= countSpare
			}
		case "State":
			for _, s := range strings.Split(val, ",") {
				if s = strings.TrimSpace(s); s != "" {
					rep.State = append(rep.State, s)
				}
			}
		case "Consistency Policy":
			rep.ConsistencyPolicy = val
		case "Name":
			rep.Name = strings.TrimSpace(strings.Split(val, "  (local to host")[0])
		case "UUID":
			rep.UUID = val
		case "Chunk Size":
			rep.Chunk = val
		case "Layout":
			rep.Layout = val
		case "Events":
			rep.Events = intOf(val)
		}
	}
	rep.deviceCountsComplete = countFields == countRaid|countTotal|countActive|countWorking|countFailed|countSpare
	return rep, nil
}

// parseDetailMemberRow 解析成员表行(2026-10-06 实测三种长度):
//
//	5 列:Number Major Minor RaidDevice State            (- 0 0 1 removed)
//	6 列:Number Major Minor RaidDevice State Device     (1 7 1 - faulty /dev/loop1)
//	7 列:Number Major Minor RaidDevice State… Device    (0 7 0 0 active sync /dev/loop0)
func parseDetailMemberRow(rep *DetailReport, line string) {
	fields := strings.Fields(strings.TrimSpace(line))
	if len(fields) < 5 {
		return
	}
	if _, err := strconv.Atoi(fields[0]); err != nil && fields[0] != "-" {
		return // 表头/噪声行
	}
	var m DetailMember
	if fields[0] == "-" {
		m.Number = -1
	} else {
		m.Number, _ = strconv.Atoi(fields[0])
	}
	m.MajorMinor = fields[1] + ":" + fields[2]
	if fields[3] == "-" {
		m.RaidDevice = -1
	} else {
		m.RaidDevice, _ = strconv.Atoi(fields[3])
	}
	if len(fields) >= 6 {
		m.State = strings.Join(fields[4:len(fields)-1], " ")
		m.Device = fields[len(fields)-1]
	} else {
		m.State = fields[4]
	}
	rep.Members = append(rep.Members, m)
}

// mdadm -E(成员超块)与 --detail --scan 的键值形态钉死记录(2026-10-06
// 实测,证据归档 doc.go):本包效应链消费的超块缺席证据走 -E 的退出码 +
// "No md superblock" 文本判据(effects.go SuperblockGone),不消费其键值
// 投影;两个解析器与 -E/--scan 读类已随死面收口删除(零调用)。
