package zfs

// nativefacts 解析面:`zpool status -j --json-int`、`-H -p -o value` 与
// `zfs list -H -p` 原始渲染 → 逐轴确认事实。
//
// 纪律(naslo 既有确认事实词形,capacity.go FactState 三态的同族):
//   - 每轴独立 Confirmed:缺键≠「无」(无 scan_stats 键 ≠ 没有扫描——
//     一份不暴露该键的构建会被读成 NONE 而伪造完成);解析失败只 unknown
//     自己的轴,永不覆盖其他已确认轴;
//   - 未知不冒充健康:UNKNOWN 是判词,不是原生值(zpool 从不报 UNKNOWN);
//   - 数字缺席留 nil 不补零;raw 证据随行;
//   - 非数字词不冒充数值:parseCount 对一切不可解析渲染(含 "-" 词面)
//     返回 nil——注意 quota 未设在本机 -p 渲染下是 "0" 不是 "-"
//     (testdata/zfs-get-p-quota-word-forms.txt,VM 轮逐字;旧台账的
//     "-" 词面声称不符实机,红测先行更正)。
//
// 线格式的键名/信封已在本仓 golden 实机逐字复核(naslo-0t4.3 VM 轮,
// OpenZFS 2.3.9 Debian 13):信封 = 顶层 "pools" 按池名索引;池对象携带
// "state" 键而非 "health";scan_stats.{function,state,examined,
// to_examine,processed,errors}(另有 start_time/end_time/skipped/
// pass_start/issued 等未消费键,声明子集之外原样忽略);--json-int 使
// 字节计数落 JSON 整数。逐字样本与出处见 doc.go 台账与 testdata/。

import (
	"encoding/json"
	"sort"
	"strconv"
	"strings"
	"time"
)

// PoolHealth 是池健康轴。NativeHealthUnknown 是该轴的 Unknown(判词,
// 非原生值)。
type PoolHealth string

const (
	HealthOnline    PoolHealth = "ONLINE"
	HealthDegraded  PoolHealth = "DEGRADED"
	HealthFaulted   PoolHealth = "FAULTED"
	HealthSuspended PoolHealth = "SUSPENDED"
	HealthUnknown   PoolHealth = "UNKNOWN"
)

// ScanKind / ScanPhase 是 scan 轴的词表:跑的是什么(scrub/resilver)
// 与进行到哪。零值 "" 不是成员——轴的诚实由 Confirmed 承担。
type ScanKind string
type ScanPhase string

const (
	ScanNone     ScanKind = "NONE"
	ScanScrub    ScanKind = "SCRUB"
	ScanResilver ScanKind = "RESILVER"

	ScanNotRunning ScanPhase = "NOT_RUNNING"
	ScanActive     ScanPhase = "ACTIVE"
	ScanPaused     ScanPhase = "PAUSED"
	ScanFinished   ScanPhase = "FINISHED"
	ScanCanceled   ScanPhase = "CANCELED"
	ScanFailed     ScanPhase = "FAILED"
)

// TrimPhase 是 trim 轴的 phase 词表。
type TrimPhase string

const (
	TrimNotRunning TrimPhase = "NOT_RUNNING"
	TrimActive     TrimPhase = "ACTIVE"
	TrimSuspended  TrimPhase = "SUSPENDED"
	TrimCanceled   TrimPhase = "CANCELED"
	TrimCompleted  TrimPhase = "COMPLETED"
)

// ScanFacts 是一次池观察的 scrub/resilver 轴。Confirmed=false = 该轴
// Unknown:原生渲染缺席或在声明契约外;进度元素在原生未报时保持 nil
// (不是 0)。Errors 是扫描自身的确认错误计数(nil = 未报),永不因缺席
// 清零。Raw 保存解析所消费的证据。
type ScanFacts struct {
	Confirmed bool
	Kind      ScanKind
	Phase     ScanPhase
	// ExaminedBytes/TotalBytes 是扫描进度数字(按 --json-int 渲染的整数;
	// nil = 未报,不补零)。
	ExaminedBytes  *int64
	TotalBytes     *int64
	ProcessedBytes *int64
	Errors         *int64
	Raw            string
}

// TrimFacts 是 trim 轴(同诚实形态)。
type TrimFacts struct {
	Confirmed      bool
	Phase          TrimPhase
	ProcessedBytes *int64
	TotalBytes     *int64
	Raw            string
}

// PoolFacts 是一次池原生态观察的逐轴事实:证据,不是生命周期——这里
// 的任何轴都不得写进产品意图词表(确认事实与意图严格分离,域侧纪律)。
type PoolFacts struct {
	Pool       string
	ObservedAt time.Time
	Health     PoolHealth // HealthUnknown = 该轴 Unknown
	Scan       ScanFacts
	Trim       TrimFacts
}

// Live 报告池上是否有进行中的原生后台任务(scrub/resilver/trim 的
// active 或 paused 形态)——同池串行的原生态腿判据。
func (f PoolFacts) Live() bool {
	if f.Scan.Confirmed && (f.Scan.Phase == ScanActive || f.Scan.Phase == ScanPaused) {
		return true
	}
	return f.Trim.Confirmed && (f.Trim.Phase == TrimActive || f.Trim.Phase == TrimSuspended)
}

// statusJSON 是声明的 `zpool status -j --json-int` 子集(消费,不靠猜
// 补全)。实机信封(testdata/zpool-status-j-create-time.txt,2.3.9 逐字)
// 是顶层 "pools" 对象按池名索引;池对象携带 "state" 键,"health" 是容忍
// 回落——两键同现时真实键优先。
type statusJSON struct {
	State     string          `json:"state"`
	Health    string          `json:"health"`
	ScanStats json.RawMessage `json:"scan_stats"`
	TrimStats json.RawMessage `json:"trim_stats"`
}

func (d statusJSON) healthWord() string {
	if d.State != "" {
		return d.State
	}
	return d.Health
}

type scanStatsJSON struct {
	Function  string `json:"function"`
	State     string `json:"state"`
	Examined  *int64 `json:"examined"`
	ToExamine *int64 `json:"to_examine"`
	Processed *int64 `json:"processed"`
	Errors    *int64 `json:"errors"`
}

type trimStatsJSON struct {
	State     string `json:"state"`
	Processed *int64 `json:"processed"`
	ToTrim    *int64 `json:"to_trim"`
}

// ParsePoolStatus 把一份 raw zpool status -j 渲染解析成逐轴确认事实。
// 实机信封 = 顶层 "pools" 按池名索引(testdata 逐字);请求名不在报告里
// = 证明不了这个池的任何轴,全轴 Unknown。整体不可解析 = 全轴 Unknown
// (raw 留证据);scan_stats/trim_stats 各自 fail-closed,缺席只 unknown
// 自己的轴。
func ParsePoolStatus(poolName, statusJSONRaw string, observedAt time.Time) PoolFacts {
	facts := PoolFacts{
		Pool:       poolName,
		ObservedAt: observedAt,
		Health:     HealthUnknown,
		Scan:       scanUnknown(statusJSONRaw),
		Trim:       trimUnknown(statusJSONRaw),
	}
	var doc struct {
		Pools map[string]statusJSON `json:"pools"`
	}
	if err := json.Unmarshal([]byte(statusJSONRaw), &doc); err != nil {
		return facts
	}
	pool, ok := doc.Pools[poolName]
	if !ok {
		return facts
	}
	if pool.healthWord() == "" && len(pool.ScanStats) == 0 {
		return facts
	}
	facts.Health = parseHealth(pool.healthWord())

	if len(pool.ScanStats) > 0 && string(pool.ScanStats) != "null" {
		var ss scanStatsJSON
		if err := json.Unmarshal(pool.ScanStats, &ss); err == nil {
			kind, kindOK := scanKindOf(ss.Function)
			phase, phaseOK := scanPhaseOf(ss.State)
			if kindOK && phaseOK {
				facts.Scan = ScanFacts{
					Confirmed:      true,
					Kind:           kind,
					Phase:          phase,
					ExaminedBytes:  ss.Examined,
					TotalBytes:     ss.ToExamine,
					ProcessedBytes: ss.Processed,
					Errors:         ss.Errors,
					Raw:            string(pool.ScanStats),
				}
			}
		}
	}
	if len(pool.TrimStats) > 0 && string(pool.TrimStats) != "null" {
		var ts trimStatsJSON
		if err := json.Unmarshal(pool.TrimStats, &ts); err == nil {
			phase, phaseOK := trimPhaseOf(ts.State)
			if phaseOK {
				facts.Trim = TrimFacts{
					Confirmed:      true,
					Phase:          phase,
					ProcessedBytes: ts.Processed,
					TotalBytes:     ts.ToTrim,
					Raw:            string(pool.TrimStats),
				}
			}
		}
	}
	return facts
}

func parseHealth(raw string) PoolHealth {
	switch strings.TrimSpace(raw) {
	case "ONLINE":
		return HealthOnline
	case "DEGRADED":
		return HealthDegraded
	case "FAULTED":
		return HealthFaulted
	case "SUSPENDED":
		return HealthSuspended
	default:
		return HealthUnknown
	}
}

func scanKindOf(raw string) (ScanKind, bool) {
	switch strings.TrimSpace(raw) {
	case "NONE":
		return ScanNone, true
	case "SCRUB":
		return ScanScrub, true
	case "RESILVER":
		return ScanResilver, true
	default:
		return "", false
	}
}

func scanPhaseOf(raw string) (ScanPhase, bool) {
	switch strings.TrimSpace(raw) {
	case "SCANNING":
		return ScanActive, true
	case "PAUSED":
		return ScanPaused, true
	case "FINISHED":
		return ScanFinished, true
	case "CANCELED":
		return ScanCanceled, true
	case "ERROR":
		return ScanFailed, true
	default:
		return "", false
	}
}

func trimPhaseOf(raw string) (TrimPhase, bool) {
	switch strings.TrimSpace(raw) {
	case "NONE":
		return TrimNotRunning, true
	case "ACTIVE":
		return TrimActive, true
	case "SUSPENDED":
		return TrimSuspended, true
	case "CANCELED":
		return TrimCanceled, true
	case "COMPLETED":
		return TrimCompleted, true
	default:
		return "", false
	}
}

func scanUnknown(raw string) ScanFacts { return ScanFacts{Confirmed: false, Raw: raw} }
func trimUnknown(raw string) TrimFacts { return TrimFacts{Confirmed: false, Raw: raw} }

// ScrubDoneToCompletion 是 scrub 完成的后置判据:同 kind 的已确认轴读到
// FINISHED/CANCELED。未确认的轴不完成任何东西(「开始过不冒充完成过」
// 的完成半边)。
func ScrubDoneToCompletion(f ScanFacts) bool {
	return f.Confirmed && f.Kind == ScanScrub &&
		(f.Phase == ScanFinished || f.Phase == ScanCanceled)
}

// parseCount 读一个 -p 渲染的属性值为精确整数:空串与一切不可解析形态
// (含 "-" 词面)都不是数字——返回 nil(Unknown),绝不补零。注意本机
// 实采 quota 未设词面是 "0"(是数字、会被读成 0),见
// testdata/zfs-get-p-quota-word-forms.txt;本辅助不做属性语义,只钉
// 「不可解析 ≠ 零」。
func parseCount(raw string) *int64 {
	v, err := strconv.ParseInt(strings.TrimSpace(raw), 10, 64)
	if err != nil {
		return nil
	}
	return &v
}

// DatasetRow 是 zfs list -H -p -r -o name,mounted,canmount,mountpoint 的
// 一行(mounted/canmount 轴的词面只接受已声明拼写;词表外拼写如实 unknown
// 自己的轴,不猜)。
type DatasetRow struct {
	Name       string
	Mounted    string // "yes"/"no";词表外 = ""(unknown)
	CanMount   string // "on"/"off"/"noauto";词表外 = ""
	MountPoint string // 原样(路径/none/legacy/-)
}

// DatasetListReport 是一份数据集行报告:行集 + 形态异常行计数(消费方
// fail-closed 依据——形态异常的报告证明不了 fence 状态)。
type DatasetListReport struct {
	Rows         []DatasetRow
	MalformedN   int
	RawTruncated string // 证据首行形态(诊断;全文随观察面留档)
}

// ParseDatasetList 解析整份 zfs list -H 渲染。字段数不符的行计入
// MalformedN(不静默丢弃——省略行会让 fence 复核假绿)。
func ParseDatasetList(raw string) DatasetListReport {
	rep := DatasetListReport{}
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Split(line, "\t")
		if len(fields) != 4 {
			rep.MalformedN++
			continue
		}
		row := DatasetRow{Name: fields[0], Mounted: fields[1], CanMount: fields[2], MountPoint: fields[3]}
		switch row.Mounted {
		case "yes", "no":
		default:
			row.Mounted = "" // 词表外拼写 = 该轴 unknown,不猜
		}
		switch row.CanMount {
		case "on", "off", "noauto":
		default:
			row.CanMount = ""
		}
		rep.Rows = append(rep.Rows, row)
	}
	sort.SliceStable(rep.Rows, func(i, j int) bool { return rep.Rows[i].Name < rep.Rows[j].Name })
	if n := len(rep.Rows); n > 0 {
		rep.RawTruncated = rep.Rows[0].Name
	}
	return rep
}

// PoolRow 是 zpool list -H -p -o name,guid,size,free 的一行(诚实空集与
// 发现面)。
type PoolRow struct {
	Name string
	GUID string
	Size *int64
	Free *int64
}

// vdevJSON 是 zpool status -j 的 vdevs 树节点(递归形状:root/mirror/
// raidz 组节点之下还有 vdevs;disk 是叶子)。
type vdevJSON struct {
	Name     string              `json:"name"`
	VdevType string              `json:"vdev_type"`
	Path     string              `json:"path"`
	Vdevs    map[string]vdevJSON `json:"vdevs"`
}

// statusMembersJSON 是成员解析消费的最小信封(与 ParsePoolStatus 的
// statusJSON 各自独立:两消费面不共享未声明键)。
type statusMembersJSON struct {
	Pools map[string]struct {
		Vdevs map[string]vdevJSON `json:"vdevs"`
	} `json:"pools"`
}

// ParsePoolMemberPaths 收集池成员盘的稳定引用:vdevs 树的递归遍历,凡
// vdev_type=="disk" 且携带 path 的节点即一个成员。事实面钉实机逐字
// testdata/zpool-status-j-create-time.txt(mirror 形态,path 是
// /dev/disk/by-id/...-part1 分区引用);遍历不假设嵌套层数——单盘/
// 条带/更深的组形态同树递归,不凭文档猜形状。解析失败/池缺席/无 disk
// 叶子 = 空集:成员证据不完整由消费方 fail-closed typed 拒绝,绝不猜。
// 返回序确定(去重后字典序),同输入恒同输出。
func ParsePoolMemberPaths(poolName, statusJSONRaw string) []string {
	var doc statusMembersJSON
	if err := json.Unmarshal([]byte(statusJSONRaw), &doc); err != nil {
		return nil
	}
	pool, ok := doc.Pools[poolName]
	if !ok {
		return nil
	}
	seen := map[string]bool{}
	var walk func(nodes map[string]vdevJSON)
	walk = func(nodes map[string]vdevJSON) {
		for _, node := range nodes {
			if node.VdevType == "disk" && node.Path != "" && !seen[node.Path] {
				seen[node.Path] = true
			}
			if len(node.Vdevs) > 0 {
				walk(node.Vdevs)
			}
		}
	}
	walk(pool.Vdevs)
	if len(seen) == 0 {
		return nil
	}
	paths := make([]string, 0, len(seen))
	for path := range seen {
		paths = append(paths, path)
	}
	sort.Strings(paths)
	return paths
}
