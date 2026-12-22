package lvm

import (
	"context"
	"errors"
	"strings"
	"testing"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// JSON 报告替身(词形逐字取自 2026-10-06/07 实机样本,testdata 同文;
// VG 名按被测成员集派生名替换)。
const (
	emptyReport = `{"report": [], "log": []}`
	// unverifiableReport 是「report 空 + log 非空」形态(无效字段向量
	// 实测形态,testdata/pvs-invalidfield.json 同文,裁剪)。
	unverifiableReport = `{"report": [], "log": [{"log_seq": 1, "log_type": 0, "log_message": "  WARNING: ignoring unknown device field pv_status."}]}`
)

func pvReportOf(vg string) string {
	return `{"report": [{"pv": [
		{"pv_name":"/dev/loop4", "pv_uuid":"XtEbSu-AJqW-lRFF-FBUr-8mu5-6C6R-JC6gUD", "vg_name":"` + vg + `", "pv_size":"532676608B", "pv_free":"218103808B", "pv_attr":"a--", "pv_fmt":"lvm2", "dev_size":"536870912B"},
		{"pv_name":"/dev/loop5", "pv_uuid":"7X4aiU-KcvF-pX4D-KjFl-vRWL-o8kj-T0XF9p", "vg_name":"` + vg + `", "pv_size":"532676608B", "pv_free":"532676608B", "pv_attr":"a--", "pv_fmt":"lvm2", "dev_size":"536870912B"}
	]}], "log": []}`
}

func vgReportOf(vg string) string {
	return `{"report": [{"vg": [
		{"vg_name":"` + vg + `", "vg_uuid":"yERbme-96KE-yy8c-fxkr-kVHo-Zj6T-xxNt7H", "vg_size":"1065353216B", "vg_free":"750780416B", "lv_count":"1", "pv_count":"2", "vg_attr":"wz--n--"}
	]}], "log": []}`
}

// pvReportExtended 是扩容半成品世界的 PV 表:新成员(/dev/loop6,内核词
// 形)已以 PV 身份入组——vgextend 已落地的进度,lvextend 尚未跑。
func pvReportExtended(vg string) string {
	return `{"report": [{"pv": [
		{"pv_name":"/dev/loop4", "pv_uuid":"XtEbSu-AJqW-lRFF-FBUr-8mu5-6C6R-JC6gUD", "vg_name":"` + vg + `", "pv_size":"532676608B", "pv_free":"218103808B", "pv_attr":"a--", "pv_fmt":"lvm2", "dev_size":"536870912B"},
		{"pv_name":"/dev/loop5", "pv_uuid":"7X4aiU-KcvF-pX4D-KjFl-vRWL-o8kj-T0XF9p", "vg_name":"` + vg + `", "pv_size":"532676608B", "pv_free":"532676608B", "pv_attr":"a--", "pv_fmt":"lvm2", "dev_size":"536870912B"},
		{"pv_name":"/dev/loop6", "pv_uuid":"8Y5bjV-LdwG-qY4E-lYiM-wSXL-p9lk-U1XG2a", "vg_name":"` + vg + `", "pv_size":"532676608B", "pv_free":"532676608B", "pv_attr":"a--", "pv_fmt":"lvm2", "dev_size":"536870912B"}
	]}], "log": []}`
}

func lvReportOf(vg string) string {
	return `{"report": [{"lv": [
		{"lv_name":"data", "vg_name":"` + vg + `", "lv_uuid":"5hpqzl-VQjh-SiYz-5tPX-sCKq-WTdR-8CM9if", "lv_size":"314572800B", "lv_attr":"-wi-a-----", "lv_layout":"linear", "segtype":"linear", "lv_path":"/dev/` + vg + `/data", "lv_dm_path":"/dev/mapper/` + vg + `-data"}
	]}], "log": []}`
}

const (
	refA = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1"
	refB = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK2"
)

// lvmFixture 是效应面的注入替身集:三报告按 Observe 轮次切换(前
// preReads 次读 = 效应前预检,其后 = 效应后读回;CreateRedundant 是
// 「预检一次 Observe + 读回一次 Observe」= 阈值 3,单读回动词置 0)
// 与命令结局表。
type lvmFixture struct {
	t        *testing.T
	pre      [3]string
	post     [3]string
	preReads int
	outcomes map[string]outcome
	reads    int
}

type outcome struct {
	exit   int
	stdout string
	stderr string
	err    error
}

func (f *lvmFixture) phase() *[3]string {
	if f.reads <= f.preReads {
		return &f.pre
	}
	return &f.post
}

func (f *lvmFixture) reporter() Reporter { return phaseReporter{f: f} }

type phaseReporter struct{ f *lvmFixture }

func (r phaseReporter) report(i int) (string, error) {
	r.f.reads++
	return r.f.phase()[i], nil
}

func (r phaseReporter) PVReport(context.Context) (string, error) { return r.report(0) }
func (r phaseReporter) VGReport(context.Context) (string, error) { return r.report(1) }
func (r phaseReporter) LVReport(context.Context) (string, error) { return r.report(2) }

func (f *lvmFixture) runner(_ context.Context, class string, _ []string) (executil.Result, error) {
	o, ok := f.outcomes[class]
	if !ok {
		f.t.Fatalf("unexpected command class %q", class)
	}
	if o.err != nil {
		return executil.Result{}, o.err
	}
	return executil.Result{ExitCode: o.exit, Stdout: []byte(o.stdout), Stderr: []byte(o.stderr)}, nil
}

func (f *lvmFixture) effects() *Effects {
	return &Effects{
		run:      f.runner,
		reporter: f.reporter(),
		resolveMember: func(ref string) (string, error) {
			switch ref {
			case refA:
				return "7:0", nil
			case refB:
				return "7:1", nil
			case "/dev/disk/by-id/new", "/dev/loop6":
				return "7:2", nil
			case "/dev/loop4":
				return "7:0", nil // PV 表的内核解析词形(实机形态)
			case "/dev/loop5":
				return "7:1", nil
			}
			return "", errors.New("no such device")
		},
	}
}

func newCreateFixture(t *testing.T) *lvmFixture {
	t.Helper()
	vg := vgNameFor([]string{refA, refB})
	return &lvmFixture{
		t:        t,
		pre:      [3]string{emptyReport, emptyReport, emptyReport},
		post:     [3]string{pvReportOf(vg), vgReportOf(vg), lvReportOf(vg)},
		preReads: 3,
		outcomes: map[string]outcome{
			ClassPVCreate: {exit: 0, stdout: "  Physical volume \"" + refA + "\" successfully created.\n"},
			ClassVGCreate: {exit: 0, stdout: "  Volume group \"" + vg + "\" successfully created\n"},
			ClassLVCreate: {exit: 0, stdout: "  Logical volume \"data\" created.\n"},
		},
	}
}

func reqLinear() storage.RedundantEffectRequest {
	return storage.RedundantEffectRequest{
		Layout:  storage.LayoutLVMLinear,
		Members: []string{refA, refB},
	}
}

func TestCreateRedundantVertical(t *testing.T) {
	f := newCreateFixture(t)
	receipt, err := f.effects().CreateRedundant(context.Background(), reqLinear())
	if err != nil {
		t.Fatalf("CreateRedundant: %v", err)
	}
	vg := vgNameFor([]string{refA, refB})
	want := "yERbme-96KE-yy8c-fxkr-kVHo-Zj6T-xxNt7H:5hpqzl-VQjh-SiYz-5tPX-sCKq-WTdR-8CM9if"
	if receipt.BackendIdentity != want {
		t.Fatalf("BackendIdentity = %q, want vg_uuid:lv_uuid %q", receipt.BackendIdentity, want)
	}
	if receipt.DeviceRef != "/dev/"+vg+"/data" {
		t.Fatalf("DeviceRef = %q", receipt.DeviceRef)
	}
	if receipt.Backend != storage.BackendLVM || receipt.Layout != storage.LayoutLVMLinear {
		t.Fatalf("receipt identity = %s/%s", receipt.Backend, receipt.Layout)
	}
	if len(receipt.Members) != 2 || receipt.Members[0] != refA || receipt.Members[1] != refB {
		t.Fatalf("Members = %v", receipt.Members)
	}
}

func TestVGNameDeterministic(t *testing.T) {
	a := vgNameFor([]string{refA, refB})
	b := vgNameFor([]string{refB, refA}) // 序无关
	if a != b || !validLVMName(a) || !strings.HasPrefix(a, "naslo-") {
		t.Fatalf("vgNameFor is not a deterministic legal product name: %q vs %q", a, b)
	}
	if a == vgNameFor([]string{refA, "/dev/disk/by-id/other"}) {
		t.Fatal("different member sets derive the same vg name")
	}
}

func TestCreateRedundantRefusals(t *testing.T) {
	// 布局词表外。
	f := newCreateFixture(t)
	_, err := f.effects().CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout: storage.LayoutMDADMRAID1, Members: []string{refA, refB},
	})
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("foreign layout err = %v, want SCHEMA_INVALID", err)
	}
	// 效应前报告 UNVERIFIABLE = 观察证明不了,fail closed。
	f2 := newCreateFixture(t)
	f2.pre = [3]string{unverifiableReport, emptyReport, emptyReport}
	_, err = f2.effects().CreateRedundant(context.Background(), reqLinear())
	if !errors.As(err, &e) || e.Code != errs.CodeObservationStale {
		t.Fatalf("unverifiable pre-report err = %v, want OBSERVATION_STALE", err)
	}
	// 成员已带 PV = 请求被世界拒绝(typed AlreadyExists,零效应)。
	f3 := newCreateFixture(t)
	f3.pre = [3]string{pvReportOf("vg0"), emptyReport, emptyReport}
	_, err = f3.effects().CreateRedundant(context.Background(), reqLinear())
	if !errors.As(err, &e) || e.Code != errs.CodeAlreadyExists {
		t.Fatalf("pre-existing PV err = %v, want AlreadyExists", err)
	}
}

func TestCreateRedundantLVMRefusalIsBlocked(t *testing.T) {
	// 容器无 udev 的实机拒绝形态(testdata/lvm-effect-lvcreate-quirk.txt
	// 逐字):exit 5 = LVM 的确定性回答,DEPENDENCY_BLOCKED,不重试。
	f := newCreateFixture(t)
	f.outcomes[ClassLVCreate] = outcome{exit: 5,
		stdout: "  /dev/" + vgNameFor([]string{refA, refB}) + "/data: not found: device not cleared\n  Aborting. Failed to wipe start of new LV.\n"}
	_, err := f.effects().CreateRedundant(context.Background(), reqLinear())
	var e2 *errs.Error
	if !errors.As(err, &e2) || e2.Code != errs.CodeDependencyBlocked {
		t.Fatalf("err = %v, want typed DEPENDENCY_BLOCKED (exit 5 观察到的确定性拒绝)", err)
	}
	if !strings.Contains(err.Error(), "device not cleared") {
		t.Fatalf("typed refusal lost the verbatim first diagnostic line: %v", err)
	}
}

func TestCreateRedundantReadbackUnproven(t *testing.T) {
	f := newCreateFixture(t)
	f.post = [3]string{emptyReport, emptyReport, emptyReport} // 读回找不到 VG
	_, err := f.effects().CreateRedundant(context.Background(), reqLinear())
	var e2 *errs.Error
	if !errors.As(err, &e2) || e2.Code != errs.CodeOperationUncertain {
		t.Fatalf("err = %v, want OPERATION_UNCERTAIN (exit 0 而读回不认账)", err)
	}
}

func TestActivateAndRemove(t *testing.T) {
	vg := vgNameFor([]string{refA, refB})
	// Activate 只有效应后一次 Observe(preReads=0:全部读都落在 post)。
	f := newCreateFixture(t)
	f.preReads = 0
	f.outcomes[ClassVGChange] = outcome{exit: 0, stdout: "  1 logical volume(s) in volume group \"" + vg + "\" now active\n"}
	if err := f.effects().Activate(context.Background(), vg); err != nil {
		t.Fatalf("Activate: %v", err)
	}
	// 拆卸:效应后读回观察到的缺席(post = 空 report 无 log)。
	f2 := newCreateFixture(t)
	f2.preReads = 0
	f2.post = [3]string{emptyReport, emptyReport, emptyReport}
	f2.outcomes[ClassLVRemove] = outcome{exit: 0, stdout: "  Logical volume \"data\" successfully removed.\n"}
	f2.outcomes[ClassVGRemove] = outcome{exit: 0, stdout: "  Volume group \"" + vg + "\" successfully removed\n"}
	if err := f2.effects().Remove(context.Background(), vg); err != nil {
		t.Fatalf("Remove: %v", err)
	}
	// 拆卸后仍在 = 未证明,UNCERTAIN。
	f3 := newCreateFixture(t)
	f3.preReads = 0
	f3.outcomes[ClassLVRemove] = outcome{exit: 0, stdout: "removed\n"}
	f3.outcomes[ClassVGRemove] = outcome{exit: 0, stdout: "removed\n"}
	if err := f3.effects().Remove(context.Background(), vg); err == nil {
		t.Fatal("Remove settled although the VG still answers")
	}
}

func TestGrowReadback(t *testing.T) {
	vg := vgNameFor([]string{refA, refB})
	f := newCreateFixture(t)
	// Grow 的效应前 Observe 读到的是已创建态(lv 在场,尺寸原值)。
	f.pre = [3]string{pvReportOf(vg), vgReportOf(vg), lvReportOf(vg)}
	f.outcomes[ClassVGExtend] = outcome{exit: 0, stdout: "  Volume group \"" + vg + "\" successfully extended\n"}
	f.outcomes[ClassLVExtend] = outcome{exit: 0, stdout: "  Size of logical volume " + vg + "/data changed from 1016.00 MiB (254 extents) to <1.49 GiB (381 extents).\n  Logical volume " + vg + "/data successfully resized.\n"}
	grew := strings.Replace(lvReportOf(vg), "\"lv_size\":\"314572800B\"", "\"lv_size\":\"1598029824B\"", 1)
	f.post = [3]string{
		pvReportOf(vg),
		strings.Replace(vgReportOf(vg), "\"pv_count\":\"2\"", "\"pv_count\":\"3\"", 1),
		grew,
	}
	size, err := f.effects().Grow(context.Background(), vg, "/dev/disk/by-id/new")
	if err != nil {
		t.Fatalf("Grow: %v", err)
	}
	if size != 1598029824 {
		t.Fatalf("grow read-back size = %d", size)
	}
}

// TestGrowPartialFailureResume 钉 naslo-a7de:vgextend 成功而 lvextend 失
// 败的部分失败不钉死——重试的 pre 观察发现成员已以 PV 身份入组时跳过
// vgextend(对已入组成员确定性报错,重做即卡死),只跑 lvextend 收尾,
// 同一请求序列重试成功(幂等续作;vgextend 的既有效应不回滚,它就是续
// 作要保住的进度)。
func TestGrowPartialFailureResume(t *testing.T) {
	vg := vgNameFor([]string{refA, refB})
	// 第一腿:vgextend 成功、lvextend 确定性拒绝(exit 5)——Grow 以观察
	// 到的失败终态 typed 报错(不折成功,不自动重试,纪律 6)。
	f := newCreateFixture(t)
	f.pre = [3]string{pvReportOf(vg), vgReportOf(vg), lvReportOf(vg)}
	f.outcomes[ClassVGExtend] = outcome{exit: 0, stdout: "  Volume group \"" + vg + "\" successfully extended\n"}
	f.outcomes[ClassLVExtend] = outcome{exit: 5, stdout: "  Insufficient free space: 127 extents needed, but only 0 available.\n"}
	if _, err := f.effects().Grow(context.Background(), vg, "/dev/disk/by-id/new"); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("partial-failure Grow err = %v, want typed DEPENDENCY_BLOCKED", err)
	}
	// 重试腿:世界已是「成员入组、尺寸未变」的半成品。outcomes 只注册
	// ClassLVExtend——Grow 若再渲染 vgextend(或任何其他类),fixture 直接
	// FAIL;续作只允许做没做完的那一步。
	r := newCreateFixture(t)
	r.pre = [3]string{pvReportExtended(vg), vgReportOf(vg), lvReportOf(vg)}
	r.outcomes = map[string]outcome{
		ClassLVExtend: {exit: 0, stdout: "  Size of logical volume " + vg + "/data changed from 1016.00 MiB (254 extents) to <1.49 GiB (381 extents).\n  Logical volume " + vg + "/data successfully resized.\n"},
	}
	grew := strings.Replace(lvReportOf(vg), "\"lv_size\":\"314572800B\"", "\"lv_size\":\"1598029824B\"", 1)
	r.post = [3]string{pvReportExtended(vg), vgReportOf(vg), grew}
	size, err := r.effects().Grow(context.Background(), vg, "/dev/disk/by-id/new")
	if err != nil {
		t.Fatalf("retry Grow: %v", err)
	}
	if size != 1598029824 {
		t.Fatalf("retry read-back size = %d", size)
	}
}

// TestGrowMemberInForeignVGStillExtends 钉判定的边界:成员是 PV 但属于另
// 一个 VG 时不构成「已入组」——vgextend 照常渲染,由 LVM 对跨组成员的确
// 定性拒绝兜底;pvMemberInGroup 按 VG 名过滤,不把外来 PV 读成本组进度。
func TestGrowMemberInForeignVGStillExtends(t *testing.T) {
	vg := vgNameFor([]string{refA, refB})
	f := newCreateFixture(t)
	// pre:新成员已是 PV 但 vg_name 是别的组。
	f.pre = [3]string{pvReportExtended("some-other-vg"), vgReportOf(vg), lvReportOf(vg)}
	f.outcomes[ClassVGExtend] = outcome{exit: 0, stdout: "  Volume group \"" + vg + "\" successfully extended\n"}
	f.outcomes[ClassLVExtend] = outcome{exit: 0}
	f.post = [3]string{pvReportOf(vg), vgReportOf(vg),
		strings.Replace(lvReportOf(vg), "\"lv_size\":\"314572800B\"", "\"lv_size\":\"1598029824B\"", 1)}
	if _, err := f.effects().Grow(context.Background(), vg, "/dev/disk/by-id/new"); err != nil {
		t.Fatalf("Grow: %v", err)
	}
}

// TestGrowUnverifiableRefusals:Grow 是唯一必须与 CreateRedundant 同款检查
// report.UnverifiableReason 的动词——「report 空 + log 非空」的观察证明
// 不了任何事实,前置腿必须 OBSERVATION_STALE 拒绝(绝不误归因「vg 没有
// data LV」),后置腿必须 UNCERTAIN 且携带原因。
func TestGrowUnverifiableRefusals(t *testing.T) {
	vg := vgNameFor([]string{refA, refB})
	// 前置腿:UNVERIFIABLE 观察 = 证据缺失,typed OBSERVATION_STALE,
	// 不是 DEPENDENCY_BLOCKED 的「carries no LV」。
	f := newCreateFixture(t)
	f.pre = [3]string{unverifiableReport, unverifiableReport, unverifiableReport}
	_, err := f.effects().Grow(context.Background(), vg, "/dev/disk/by-id/new")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeObservationStale {
		t.Fatalf("unverifiable pre-report err = %v, want OBSERVATION_STALE", err)
	}
	if strings.Contains(err.Error(), "carries no") {
		t.Fatalf("unverifiable pre-report misattributed as a missing-LV refusal: %v", err)
	}
	// 零效应:vgextend/lvextend 从未 spawn。
	f2 := newCreateFixture(t)
	f2.pre = [3]string{pvReportOf(vg), vgReportOf(vg), unverifiableReport}
	f2.outcomes = map[string]outcome{
		ClassVGExtend: {exit: 0},
		ClassLVExtend: {exit: 0},
	}
	if _, err := f2.effects().Grow(context.Background(), vg, "/dev/disk/by-id/new"); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("lv-leg unverifiable pre-report err = %v, want OBSERVATION_STALE", err)
	}
	// 后置腿:效应已发出而读回 UNVERIFIABLE = UNCERTAIN,cause 逐字携带
	// 报告自己的诊断(reason 证据)。
	f3 := newCreateFixture(t)
	f3.pre = [3]string{pvReportOf(vg), vgReportOf(vg), lvReportOf(vg)}
	f3.outcomes[ClassVGExtend] = outcome{exit: 0}
	f3.outcomes[ClassLVExtend] = outcome{exit: 0}
	f3.post = [3]string{unverifiableReport, unverifiableReport, unverifiableReport}
	_, err = f3.effects().Grow(context.Background(), vg, "/dev/disk/by-id/new")
	if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
		t.Fatalf("unverifiable post-report err = %v, want OPERATION_UNCERTAIN", err)
	}
	if !strings.Contains(e.Details["cause"], "ignoring unknown device field") {
		t.Fatalf("uncertain cause must carry the report's own diagnostic, got %+v", e.Details)
	}
}
