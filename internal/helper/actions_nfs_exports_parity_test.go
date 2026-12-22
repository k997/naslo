package helper_test

// naslo-6om78② 跨包 parity 钉：NFS 渲染器产物必须过 helper 的内容白名单
// 门，两侧词表（managed header 前缀、baseline 选项集与其固定顺序）逐字
// 同源；渲染器加键而 helper 侧没跟、或 helper 侧多出渲染器永不发射的
// 形状，都在这里红。外部测试包：import providers/nfs 不构成 import 环
// （nfs 依赖 helper 之外的面，helper_test 依赖 nfs；smb 同款先例）。

import (
	"strings"
	"testing"

	"naslo/internal/helper"
	"naslo/internal/providers/nfs"
)

// nfsParityInput 是一份覆盖 rw/ro、多客户端、多路径的渲染输入。
func nfsParityInput(t *testing.T) nfs.RenderInput {
	t.Helper()
	return nfs.RenderInput{
		InstanceUID: "pin-0000000000000000000001",
		Exports: []nfs.ExportSpec{
			{
				Path: "/srv/spaces/media",
				Clients: []nfs.ClientSpec{
					{Pattern: "192.168.77.0/24", ReadOnly: false},
					{Pattern: "nas-client.lan", ReadOnly: true},
				},
			},
			{Path: "/srv/spaces/archiv", Clients: []nfs.ClientSpec{{Pattern: "10.0.0.0/8", ReadOnly: true}}},
		},
	}
}

// TestNFSRendererOutputPassesTheHelperContentGate 是内容门的双向钉：渲染器
// 的合法产物必须逐字过门（门不得比渲染器更窄），且门确实拒绝了渲染器
// 之外的形状（门不得比渲染器更宽——由 helper 包内白名单测试覆盖，此处
// 只钉「渲染器产物 ⊆ 门」）。
func TestNFSRendererOutputPassesTheHelperContentGate(t *testing.T) {
	art, err := nfs.Render(nfsParityInput(t))
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if err := helper.ValidateNFSExportsContent([]byte(art.Body)); err != nil {
		t.Fatalf("the renderer emission must pass the helper content whitelist (drift between the two vocabularies): %v\nbody:\n%s", err, art.Body)
	}
}

// TestNFSExportsGateVocabularyMirrorsTheRenderer 钉两侧词表的逐字同源：
// managed header 前缀与 baseline 选项集/顺序必须与渲染器发射完全一致，
// 任一方向漂移都在此红。
func TestNFSExportsGateVocabularyMirrorsTheRenderer(t *testing.T) {
	art, err := nfs.Render(nfs.RenderInput{
		InstanceUID: "pin-0000000000000000000001",
		Exports: []nfs.ExportSpec{{
			Path:    "/srv/spaces/media",
			Clients: []nfs.ClientSpec{{Pattern: "192.168.77.0/24"}},
		}},
	})
	if err != nil {
		t.Fatal(err)
	}
	lines := strings.Split(strings.TrimSuffix(art.Body, "\n"), "\n")
	if len(lines) == 0 || !strings.HasPrefix(lines[0], "# Managed by naslo (nfs provider). Do not edit: NAS-owned fragment. instance ") {
		t.Fatalf("renderer header drifted from the documented managed-header text: %q", lines)
	}
	// 每条 client spec 的选项词形由渲染器唯一决定；helper 门的选项表必须
	// 与之一致（顺序敏感——渲染器按 baselineOptions 常量逐字发射）。
	entryLine := lines[len(lines)-1]
	if !strings.Contains(entryLine, "(rw,sync,root_squash,no_subtree_check,secure)") {
		t.Fatalf("renderer client-spec options drifted from the pinned baseline order: %q", entryLine)
	}
	if err := helper.ValidateNFSExportsContent([]byte(art.Body)); err != nil {
		t.Fatalf("gate refused the renderer emission: %v", err)
	}
}

// TestNFSReloadArgvParity 钉装载 argv 两侧同形（helper 与 providers/nfs
// 各持一份，跨包不互 import）。
func TestNFSReloadArgvParity(t *testing.T) {
	helperArgs := helper.NFSExportfsReloadArgs()
	providerArgs := nfs.ExportfsReloadArgs()
	if len(helperArgs) != len(providerArgs) {
		t.Fatalf("reload argv length drift: helper %q vs provider %q", helperArgs, providerArgs)
	}
	for i := range helperArgs {
		if helperArgs[i] != providerArgs[i] {
			t.Fatalf("reload argv drift at %d: helper %q vs provider %q", i, helperArgs, providerArgs)
		}
	}
	if helperArgs[0] != "-ra" {
		t.Fatalf("helper reload argv = %q, want [-ra]", helperArgs)
	}
}
