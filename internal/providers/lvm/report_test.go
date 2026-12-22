package lvm

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"testing"

	storage "naslo/internal/domain/storage"
)

func golden(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile(filepath.Join("testdata", name))
	if err != nil {
		t.Fatalf("read golden %s: %v", name, err)
	}
	return string(raw)
}

func members(sizes ...int64) []storage.PlanMember {
	out := make([]storage.PlanMember, 0, len(sizes))
	for i, s := range sizes {
		out = append(out, storage.PlanMember{MajorMinor: fmt.Sprintf("8:%d", i), SizeBytes: s})
	}
	return out
}

type staticReporter struct{ pv, vg, lv string }

func (r staticReporter) PVReport(ctx context.Context) (string, error) { return r.pv, nil }
func (r staticReporter) VGReport(ctx context.Context) (string, error) { return r.vg, nil }
func (r staticReporter) LVReport(ctx context.Context) (string, error) { return r.lv, nil }

func TestObserveRealReports(t *testing.T) {
	obs, err := Observe(context.Background(), staticReporter{
		pv: golden(t, "pvs.json"), vg: golden(t, "vgs.json"), lv: golden(t, "lvs.json"),
	})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.UnverifiableReason != "" {
		t.Fatalf("real reports must be verifiable: %q", obs.UnverifiableReason)
	}
	if len(obs.PVs) != 2 {
		t.Fatalf("pvs = %+v", obs.PVs)
	}
	pv := obs.PVs[0]
	// loop4 先被划走 300M(线性 LV data),loop5 全空——实测的 free 差异。
	if pv.Name != "/dev/loop4" || pv.VGName != "vg0" ||
		pv.SizeBytes != 532676608 || pv.FreeBytes != 218103808 ||
		pv.DevSizeBytes != 536870912 || pv.Attr != "a--" || pv.Fmt != "lvm2" {
		t.Fatalf("pv0 = %+v", pv)
	}
	if pv.UUID != "XtEbSu-AJqW-lRFF-FBUr-8mu5-6C6R-JC6gUD" {
		t.Fatalf("pv uuid = %q", pv.UUID)
	}
	if len(obs.PVs) > 1 && (obs.PVs[1].Name != "/dev/loop5" || obs.PVs[1].FreeBytes != 532676608) {
		t.Fatalf("pv1 = %+v", obs.PVs[1])
	}
	if len(obs.VGs) != 1 {
		t.Fatalf("vgs = %+v", obs.VGs)
	}
	vg := obs.VGs[0]
	if vg.Name != "vg0" || vg.SizeBytes != 1065353216 || vg.FreeBytes != 750780416 ||
		vg.LVCount != 1 || vg.PVCount != 2 || vg.Attr != "wz--n--" {
		t.Fatalf("vg0 = %+v", vg)
	}
	if len(obs.LVs) != 1 {
		t.Fatalf("lvs = %+v", obs.LVs)
	}
	lv := obs.LVs[0]
	if lv.Name != "data" || lv.VGName != "vg0" || lv.SizeBytes != 314572800 ||
		lv.Attr != "-wi-a-----" || lv.Layout != "linear" || lv.Segtype != "linear" ||
		lv.Path != "/dev/vg0/data" || lv.DMPath != "/dev/mapper/vg0-data" {
		t.Fatalf("lv0 = %+v", lv)
	}
}

func TestObserveInvalidFieldVectorIsUnverifiable(t *testing.T) {
	// 2026-10-06 实测:无效 -o 字段(pv_status 不存在)⇒ exit 0 + 空 report
	// + log 字段转储。空 report 绝不能读成"没有 PV"。
	bad := golden(t, "pvs-invalidfield.json")
	obs, err := Observe(context.Background(), staticReporter{pv: bad, vg: bad, lv: bad})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.UnverifiableReason == "" {
		t.Fatal("empty report with log diagnostics must be UNVERIFIABLE")
	}
	if len(obs.PVs) != 0 || len(obs.VGs) != 0 || len(obs.LVs) != 0 {
		t.Fatalf("unverifiable observation must not carry entries: %+v", obs)
	}
}

func TestObserveGenuinelyEmptyIsNotUnverifiable(t *testing.T) {
	empty := "{\n    \"report\": [\n    ]\n    ,\n    \"log\": [\n    ]\n}"
	obs, err := Observe(context.Background(), staticReporter{pv: empty, vg: empty, lv: empty})
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.UnverifiableReason != "" {
		t.Fatalf("empty report with empty log is an honest empty set: %q", obs.UnverifiableReason)
	}
}

func TestObserveCommandFailureFailsClosed(t *testing.T) {
	r := failingReporter{}
	if _, err := Observe(context.Background(), r); err == nil {
		t.Fatal("report command failure must propagate, never read as an empty set")
	}
}

type failingReporter struct{}

func (failingReporter) PVReport(ctx context.Context) (string, error) {
	return "", errors.New("lvm.pvs.report is not registered")
}
func (failingReporter) VGReport(ctx context.Context) (string, error) {
	return "", errors.New("unreachable")
}
func (failingReporter) LVReport(ctx context.Context) (string, error) {
	return "", errors.New("unreachable")
}

func TestPlannerLinearOnlyOnCapacityGoal(t *testing.T) {
	var p Planner
	for _, goal := range []storage.CreationGoal{storage.GoalSingleProtection, storage.GoalDualProtection} {
		if got := p.Plans(goal, members(500, 500)); got != nil {
			t.Fatalf("%s: lvm must not promise protection before mirror legs are pinned: %+v", goal, got)
		}
	}
	got := p.Plans(storage.GoalCapacityFirst, members(500, 300, 200))
	if len(got) != 1 || got[0].Layout != storage.LayoutLVMLinear || got[0].UsableBytes != 600 {
		t.Fatalf("linear = %+v", got)
	}
	if got[0].FaultTolerance != 0 {
		t.Fatalf("linear has no fault tolerance: %+v", got[0])
	}
	var noRedundancy bool
	for _, r := range got[0].Risks {
		if r == storage.RiskNoRedundancy {
			noRedundancy = true
		}
	}
	if !noRedundancy {
		t.Fatalf("linear must carry NO_REDUNDANCY: %+v", got[0].Risks)
	}
}

// TestObserveReportKeyAbsentIsUnverifiable 钉形态漂移分诊(naslo-rb7hk):
// 真空词形是 "report": [](键在、数组空,honest-empty 钉测);report 键
// 整体缺席({} 或 {"log":[]})是方言漂移或 stdout 被截成恰好合法 JSON
// 的形状——修前该形态静默降级为「已验证的空集」,CreateRedundant 的
// 效应前世界核把空 PV 表当成员无签名放行。
func TestObserveReportKeyAbsentIsUnverifiable(t *testing.T) {
	for name, drifted := range map[string]string{
		"empty object":       `{}`,
		"log only no report": `{"log": []}`,
	} {
		obs, err := Observe(context.Background(), staticReporter{pv: drifted, vg: drifted, lv: drifted})
		if err != nil {
			t.Fatalf("%s: observe: %v", name, err)
		}
		if obs.UnverifiableReason == "" {
			t.Errorf("%s: report key absent must be UNVERIFIABLE, got a verified empty set", name)
		}
		if len(obs.PVs) != 0 || len(obs.VGs) != 0 || len(obs.LVs) != 0 {
			t.Errorf("%s: unverifiable observation must not carry entries: %+v", name, obs)
		}
	}
	// 对照:键在的真空仍是诚实的空集(与既有 honest-empty 钉同词形)。
	genuine := "{\n    \"report\": [\n    ]\n    ,\n    \"log\": [\n    ]\n}"
	obs, err := Observe(context.Background(), staticReporter{pv: genuine, vg: genuine, lv: genuine})
	if err != nil {
		t.Fatalf("genuine empty: %v", err)
	}
	if obs.UnverifiableReason != "" {
		t.Fatalf("genuine empty report must stay a verified empty set: %q", obs.UnverifiableReason)
	}
}
