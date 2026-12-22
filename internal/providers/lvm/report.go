package lvm

// 观察面:pvs/vgs/lvs --reportformat json 报告的解析与投影(命令类在
// commands.go;解析钉死记录见 doc.go)。

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// PhysicalVolume 是报告里的一个 PV 条目(尺寸为字节;--units b 的 B 后缀
// 由 sizeOf 消化)。
type PhysicalVolume struct {
	Name         string // /dev/loop4
	UUID         string
	VGName       string // 未入组 = ""
	SizeBytes    int64
	FreeBytes    int64
	DevSizeBytes int64
	Attr         string // "a--"
	Fmt          string // "lvm2"
}

// VolumeGroup 是报告里的一个 VG 条目。
type VolumeGroup struct {
	Name      string
	UUID      string
	SizeBytes int64
	FreeBytes int64
	LVCount   int
	PVCount   int
	Attr      string // "wz--n--"
}

// LogicalVolume 是报告里的一个 LV 条目。
type LogicalVolume struct {
	Name      string
	VGName    string
	UUID      string
	SizeBytes int64
	Attr      string // "-wi-a-----"
	// Layout / Segtype 是后端自陈的布局词("linear"/"mirror"/"raid1"/...,
	// 逐字保存,本包不解释)。
	Layout  string
	Segtype string
	Path    string // /dev/vg0/data
	DMPath  string // /dev/mapper/vg0-data
}

// Observation 是一次三报告扫描的投影。Unverifiable=true = 报告命令以
// exit 0 结束但空 report 伴随 log 诊断(无效字段向量/权限告警形态,
// 2026-10-06 实测)——"看不出来"是事实,不是"什么都没有"(fail closed)。
type Observation struct {
	PVs []PhysicalVolume
	VGs []VolumeGroup
	LVs []LogicalVolume
	// UnverifiableReason 非空时 PVs/VGs/LVs 不得当作完整事实消费。
	UnverifiableReason string
}

// Reporter 是三报告的读端口(生产 execRunner 经 lvm.* 命令类;测试注入
// golden 文本)。实现返回的 raw 是 stdout 全文。
type Reporter interface {
	PVReport(ctx context.Context) (string, error)
	VGReport(ctx context.Context) (string, error)
	LVReport(ctx context.Context) (string, error)
}

// ExecRunner 是经 executil 命令类的生产 Reporter(类未注册 = 工具缺席,
// typed EXEC_CLASS_UNREGISTERED 上抛——观察面承诺在该宿主不可用是装配事实)。
type ExecRunner struct{}

// PVReport 实现 Reporter。
func (ExecRunner) PVReport(ctx context.Context) (string, error) {
	return runReport(ctx, ClassPVReport)
}

// VGReport 实现 Reporter。
func (ExecRunner) VGReport(ctx context.Context) (string, error) {
	return runReport(ctx, ClassVGReport)
}

// LVReport 实现 Reporter。
func (ExecRunner) LVReport(ctx context.Context) (string, error) {
	return runReport(ctx, ClassLVReport)
}

func runReport(ctx context.Context, class string) (string, error) {
	res, err := executil.Run(ctx, class, reportArgs(reportFieldsOf(class)), nil)
	if err != nil {
		return "", err
	}
	if res.ExitCode != 0 {
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("lvm: report command %s exited %d: %s", class, res.ExitCode,
				firstLine(string(res.Stderr))))
	}
	// 截断捕获 typed 拒绝,绝不解析(restic refuseIfTruncated 同款,
	// 2026-10-05 裁决):严格子集的世界核会放行本不该放行的效应。
	if res.Truncated {
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("lvm: report command %s hit the stdout budget: the capture is a strict subset and must never anchor a world state", class))
	}
	return string(res.Stdout), nil
}

func reportFieldsOf(class string) string {
	switch class {
	case ClassPVReport:
		return pvFields
	case ClassVGReport:
		return vgFields
	default:
		return lvFields
	}
}

func firstLine(s string) string {
	if i := strings.IndexByte(s, '\n'); i >= 0 {
		s = s[:i]
	}
	s = strings.TrimSpace(s)
	const max = 256
	if len(s) > max {
		s = s[:max]
	}
	return s
}

// Observe 读三报告并投影。命令失败上抛(typed);解析失败 typed 上抛
// (解析器吃不下真实输出 = 观察面坏了,绝不静默降级成空集)。
func Observe(ctx context.Context, r Reporter) (Observation, error) {
	obs := Observation{}
	pvRaw, err := r.PVReport(ctx)
	if err != nil {
		return Observation{}, err
	}
	pvs, unver, err := decodeReport(pvRaw, "pv", decodePV)
	if err != nil {
		return Observation{}, err
	}
	obs.PVs, obs.UnverifiableReason = pvs, unver
	vgRaw, err := r.VGReport(ctx)
	if err != nil {
		return Observation{}, err
	}
	vgs, unver, err := decodeReport(vgRaw, "vg", decodeVG)
	if err != nil {
		return Observation{}, err
	}
	if unver != "" && obs.UnverifiableReason == "" {
		obs.UnverifiableReason = unver
	}
	obs.VGs = vgs
	lvRaw, err := r.LVReport(ctx)
	if err != nil {
		return Observation{}, err
	}
	lvs, unver, err := decodeReport(lvRaw, "lv", decodeLV)
	if err != nil {
		return Observation{}, err
	}
	if unver != "" && obs.UnverifiableReason == "" {
		obs.UnverifiableReason = unver
	}
	obs.LVs = lvs
	return obs, nil
}

// lvmReport 是 JSON 报告的信封形态(2026-10-06 实测:report 分段数组 +
// log 诊断数组)。
type lvmReport struct {
	Report []map[string]json.RawMessage `json:"report"`
	Log    []map[string]any             `json:"log"`
}

// decodeReport 解析一份报告:section 键下的条目数组按 decode 逐条投影。
// 空结果时一律 UNVERIFIABLE(诊断原文首条进 reason;无 log 时给形态词)
// ——真实 lvm 的真空词形是 `"report": []`(键在、数组空,本机钉死;
// report_test 的 honest-empty 钉测),而「合法 JSON + report 键缺席 +
// 空 log」是方言漂移或 stdout 被截成恰好合法 JSON 的形状:按已验证的
// 空集返回会把效应前世界核(CreateRedundant 的 PV 无签名放行)骗成
// 放行,违反包头『解析器吃不下真实输出 = 绝不静默降级成空集』
// (naslo-rb7hk)。
func decodeReport[T any](raw, section string, decode func(map[string]string) (T, error)) ([]T, string, error) {
	var doc lvmReport
	if err := json.Unmarshal([]byte(raw), &doc); err != nil {
		return nil, "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("lvm: %s report is not valid JSON: %v", section, err))
	}
	var out []T
	for _, seg := range doc.Report {
		entries, ok := seg[section]
		if !ok {
			continue
		}
		var rows []map[string]any
		if err := json.Unmarshal(entries, &rows); err != nil {
			return nil, "", errs.E(errs.CodeObservationStale,
				fmt.Sprintf("lvm: %s report entries are not a JSON array: %v", section, err))
		}
		for _, row := range rows {
			flat := map[string]string{}
			for k, v := range row {
				flat[k] = jsonString(v)
			}
			item, err := decode(flat)
			if err != nil {
				return nil, "", err
			}
			out = append(out, item)
		}
	}
	if len(out) == 0 {
		if len(doc.Log) > 0 {
			return nil, firstLogMessage(doc.Log), nil
		}
		// report 键缺席 ≠ 空数组:数组空是真实真空,键缺席是形态漂移。
		// json.Unmarshal 把缺席与空数组装进同一 slice,零值不可辨——
		// 用 raw-message 探针区分键的在场。
		var probe struct {
			Report json.RawMessage `json:"report"`
		}
		if perr := json.Unmarshal([]byte(raw), &probe); perr == nil && len(probe.Report) == 0 {
			return nil, fmt.Sprintf("report carried no report key (section %s; dialect drift or truncated stdout, refusing the empty-set verdict)", section), nil
		}
	}
	return out, "", nil
}

// firstLogMessage 取 log 数组的首条人读诊断(空 report 的原因证据)。
func firstLogMessage(log []map[string]any) string {
	for _, e := range log {
		if msg := jsonString(e["log_message"]); msg != "" {
			return msg
		}
	}
	return "lvm report carried diagnostics without entries"
}

func jsonString(v any) string {
	switch t := v.(type) {
	case string:
		return t
	case float64:
		return strconv.FormatFloat(t, 'f', -1, 64)
	case bool:
		return strconv.FormatBool(t)
	case nil:
		return ""
	default:
		b, _ := json.Marshal(t)
		return string(b)
	}
}

// sizeOf 解码 --units b 的尺寸字符串("532676608B" → 字节;"0" → 0)。
// 解不开是 typed 拒绝不是 0:0 是一个可被下游当真的数字(容量/空闲),
// 把漂移的尺寸静默折成 0 违反"Facts 逐字不造"(fail-closed)。
func sizeOf(s string) (int64, error) {
	t := strings.TrimSuffix(strings.TrimSpace(s), "B")
	v, err := strconv.ParseInt(t, 10, 64)
	if err != nil {
		return 0, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("lvm: size field %q is not an integer byte count (--units b dialect drifted?)", s))
	}
	return v, nil
}

func decodePV(f map[string]string) (PhysicalVolume, error) {
	size, err := sizeOf(f["pv_size"])
	if err != nil {
		return PhysicalVolume{}, err
	}
	free, err := sizeOf(f["pv_free"])
	if err != nil {
		return PhysicalVolume{}, err
	}
	devSize, err := sizeOf(f["dev_size"])
	if err != nil {
		return PhysicalVolume{}, err
	}
	return PhysicalVolume{
		Name: f["pv_name"], UUID: f["pv_uuid"], VGName: f["vg_name"],
		SizeBytes: size, FreeBytes: free,
		DevSizeBytes: devSize,
		Attr:         f["pv_attr"], Fmt: f["pv_fmt"],
	}, nil
}

func decodeVG(f map[string]string) (VolumeGroup, error) {
	size, err := sizeOf(f["vg_size"])
	if err != nil {
		return VolumeGroup{}, err
	}
	free, err := sizeOf(f["vg_free"])
	if err != nil {
		return VolumeGroup{}, err
	}
	lvCount, err := sizeOf(f["lv_count"])
	if err != nil {
		return VolumeGroup{}, err
	}
	pvCount, err := sizeOf(f["pv_count"])
	if err != nil {
		return VolumeGroup{}, err
	}
	return VolumeGroup{
		Name: f["vg_name"], UUID: f["vg_uuid"],
		SizeBytes: size, FreeBytes: free,
		LVCount: int(lvCount), PVCount: int(pvCount),
		Attr: f["vg_attr"],
	}, nil
}

func decodeLV(f map[string]string) (LogicalVolume, error) {
	size, err := sizeOf(f["lv_size"])
	if err != nil {
		return LogicalVolume{}, err
	}
	return LogicalVolume{
		Name: f["lv_name"], VGName: f["vg_name"], UUID: f["lv_uuid"],
		SizeBytes: size, Attr: f["lv_attr"],
		Layout: f["lv_layout"], Segtype: f["segtype"],
		Path: f["lv_path"], DMPath: f["lv_dm_path"],
	}, nil
}
