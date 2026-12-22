package lvm

// NewEffectsVia 的通道钉测(naslo-tr4p):三步创建效应与三报告世界核/读
// 回都必须经注入的受控通道——创建链的观察不依赖运行身份的宽容度(pvs/
// vgs/lvs 非 root 可运行但 WARNING/形态降级,doc.go 实测)。VG 名派生、
// 重复创建拒绝与 UNVERIFIABLE 语义归既有 TestCreateRedundant 全链钉测,
// 此处只钉通道路由(效应+报告同通道)与读回结算的联通。

import (
	"context"
	"testing"

	storage "naslo/internal/domain/storage"
	"naslo/internal/executil"
)

// seqChannel 是 EffectChannel 的序列替身:报告类按呼叫序消费 report 轮次
// (每轮 = 三报告各一次;创建链 = 前核一轮 + 读回一轮),效应类返回
// exit 0;记录全部类呼叫。
type seqChannel struct {
	rounds  []string // 每轮的报告 stdout(三个报告类各消费同轮样本全文;
	round   int      // 解析面按各自字段段取用,多余 section 不参与)
	classes []string
}

func (c *seqChannel) RunClass(_ context.Context, class string, _ []string) (executil.Result, error) {
	c.classes = append(c.classes, class)
	if class == ClassPVReport || class == ClassVGReport || class == ClassLVReport {
		idx := c.round
		if idx >= len(c.rounds) {
			idx = len(c.rounds) - 1
		}
		if class == ClassLVReport {
			c.round++ // 一轮 = pvs→vgs→lvs;读回轮由此翻页
		}
		return executil.Result{ExitCode: 0, Stdout: []byte(c.rounds[idx])}, nil
	}
	return executil.Result{ExitCode: 0}, nil
}

func TestNewEffectsViaRoutesCreateAndReportsThroughChannel(t *testing.T) {
	const (
		member  = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK1"
		member2 = "/dev/disk/by-id/scsi-0QEMU_QEMU_HARDDISK_NASDISK2"
	)
	ch := &seqChannel{rounds: []string{emptyLVMReport(), lvmViaReport(vgNameFor([]string{member, member2}), member, member2)}}
	e := NewEffectsVia(ch)
	e.resolveMember = func(ref string) (string, error) {
		switch ref {
		case member:
			return "7:0", nil
		case member2:
			return "7:1", nil
		}
		return "", context.Canceled
	}
	receipt, err := e.CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout:  storage.LayoutLVMLinear,
		Members: []string{member, member2},
	})
	if err != nil {
		t.Fatalf("CreateRedundant: %v", err)
	}
	if receipt.BackendIdentity != "vgu-1:lvu-1" {
		t.Fatalf("identity = %q, want vg_uuid:lv_uuid settled via the channel read-back", receipt.BackendIdentity)
	}
	// 类呼叫序列:前核三报告 → pvcreate → vgcreate → lvcreate → 读回三报告。
	want := []string{ClassPVReport, ClassVGReport, ClassLVReport,
		ClassPVCreate, ClassVGCreate, ClassLVCreate,
		ClassPVReport, ClassVGReport, ClassLVReport}
	if len(ch.classes) != len(want) {
		t.Fatalf("channel calls = %v, want %v", ch.classes, want)
	}
	for i, w := range want {
		if ch.classes[i] != w {
			t.Fatalf("channel calls = %v, want %v (序 %d 不符)", ch.classes, want, i)
		}
	}
}

// emptyLVMReport 是三报告的诚实空集形态(无 PV/VG/LV;log 空,不判
// UNVERIFIABLE——「report 空 + log 非空」才是)。
func emptyLVMReport() string {
	return `{"report":[],"log":[]}`
}

// lvmViaReport 裁剪创建链读回认账需要的三段(pv/vg/lv 各一段,字段名与
// reportArgs 的冻结向量一致;--units b 的 B 后缀形态照实)。
func lvmViaReport(vg, m1, m2 string) string {
	return `{"report":[{"pv":[{"pv_name":"` + m1 + `","pv_uuid":"pvu-1","vg_name":"` + vg + `","pv_size":"8589934592B","pv_free":"0B","pv_attr":"a--","pv_fmt":"lvm2","dev_size":"8589934592B"},` +
		`{"pv_name":"` + m2 + `","pv_uuid":"pvu-2","vg_name":"` + vg + `","pv_size":"8589934592B","pv_free":"0B","pv_attr":"a--","pv_fmt":"lvm2","dev_size":"8589934592B"}],` +
		`"vg":[{"vg_name":"` + vg + `","vg_uuid":"vgu-1","vg_size":"17179869184B","vg_free":"0B","lv_count":1,"pv_count":2,"vg_attr":"wz--n-"}],` +
		`"lv":[{"lv_name":"data","vg_name":"` + vg + `","lv_uuid":"lvu-1","lv_size":"17179869184B","lv_attr":"-wi-a-----","lv_layout":"linear","segtype":"linear","lv_path":"/dev/` + vg + `/data","lv_dm_path":"/dev/mapper/` + vg + `-data"}]}],"log":[]}`
}
