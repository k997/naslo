package smb

// naslo-5cq 回归:观察缺省回填不得把"删安全 pin 行"诊为良性漂移。
//
// 渲染器对 frozenGlobal 安全常量恒发射;其中 load printers = no 与
// disable spoolss = yes 的 Samba 内建缺省与 pin 相反(内建 yes / no)。
// 宿主从管理片段删除任一行,生效行为立即翻回 Samba 缺省(打印机自动
// share 重新开启 / spoolss 重新可用)。观察器若把片段缺席回填成 pin
// 值,重发射就复现渲染产物,删行被诊成"注释/空白改动"(良性)。
// 与 valid users 不回填同一论证(observer.go listParam 头注:读回缺席
// = 宿主动了管理面,digest 漂移如实浮出):这类参数缺席必须落
// "managed values changed" 最危险档。

import (
	"strings"
	"testing"

	"naslo/internal/domain/identity/rights"
)

// backfillInput 自包含:一个最小管理 share(无监听 pin、无加密 pin,
// share guest ok 置 yes 以免与 global 的 guest ok = no 行同形)。
// load printers / disable spoolss 是 frozenGlobal 常量,与输入无关,
// 任何合法输入的产物都恒载这两行。
func backfillInput() RenderInput {
	return RenderInput{
		InstanceUID: testInstanceUID,
		Shares: []ShareSpec{{Name: "media", Path: "/srv/nas/media", Visible: true, GuestOK: true,
			ACLMode: ACLNative,
			Access:  []PrincipalAccess{{Username: "kong", Access: rights.AccessReadWrite}}}},
	}
}

// TestL3DeletedOppositeDefaultPinsAreManagedValueDrift:渲染器恒发射而
// Samba 内建缺省相反的两条 pin 行被宿主删除 → Drift,且诊断落
// managed values changed 最危险档,不得是"注释/空白"良性分级。
func TestL3DeletedOppositeDefaultPinsAreManagedValueDrift(t *testing.T) {
	in := backfillInput()
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	for _, c := range []struct{ name, line string }{
		{"load printers pin deleted", "  load printers = no\n"},
		{"disable spoolss pin deleted", "  disable spoolss = yes\n"},
	} {
		t.Run(c.name, func(t *testing.T) {
			if !strings.Contains(art.Body, c.line) {
				t.Fatalf("renderer no longer emits the pin line %q — test premise gone, update the fixture", c.line)
			}
			mutated := strings.Replace(art.Body, c.line, "", 1)
			l3, err := CompareRendered(in, []byte(mutated))
			if err != nil {
				t.Fatal(err)
			}
			if l3.Outcome != RenderedDrift {
				t.Fatalf("outcome %q, want Drift (%s)", l3.Outcome, l3.Diagnosis)
			}
			if !strings.Contains(l3.Diagnosis, "managed values") {
				t.Fatalf("deleted pin diagnosed %q, want the managed-values-changed diagnosis (benign grading repeats the naslo-5cq bug)", l3.Diagnosis)
			}
		})
	}
}

// TestL3DeletedDefaultEqualLineIsStructuralDrift:对照组——Samba 内建
// 缺省与 pin 值相等的行(global guest ok = no)被删,生效行为不变,
// 缺席回填是事实恢复(testparm 对缺省等值的 share 段参数同样省略,
// 回填是往返 digest 复现所必需),诊断仍归"管理切片之外"。这条钉住
// 回填规则的边界:只有内建缺省相反的两项不回填。
func TestL3DeletedDefaultEqualLineIsStructuralDrift(t *testing.T) {
	in := backfillInput()
	art, err := Render(in)
	if err != nil {
		t.Fatal(err)
	}
	const line = "  guest ok = no\n"
	if !strings.Contains(art.Body, line) {
		t.Fatalf("renderer no longer emits %q — test premise gone", line)
	}
	mutated := strings.Replace(art.Body, line, "", 1)
	l3, err := CompareRendered(in, []byte(mutated))
	if err != nil {
		t.Fatal(err)
	}
	if l3.Outcome != RenderedDrift {
		t.Fatalf("outcome %q, want Drift (%s)", l3.Outcome, l3.Diagnosis)
	}
	if !strings.Contains(l3.Diagnosis, "outside the managed slice") {
		t.Fatalf("default-equal line deletion diagnosed %q, want the structural-outside diagnosis", l3.Diagnosis)
	}
}
