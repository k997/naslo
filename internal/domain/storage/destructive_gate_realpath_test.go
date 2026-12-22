package storage

// destructive_gate_realpath_test.go — 销毁预检嵌套绑定腿的真实路径判定
// 链级竖切钉测(naslo-ukf44 腿③;architecture.md §5.1「父子关系按规范
// 化真实路径的祖先关系确定」):经未解析路径(符号链接)纳管的绑定,
// 字面与真实嵌套分叉,引用装载(loadDeviceReferences)解析真实路径后,
// 销毁预检必须看见承载——修前字面比对看不见(「授权继承成立/销毁预检看
// 不到承载」的双裁判)。
//
// 纯闸级钉测(ResolvedBindingPaths 供给解析结果,闸保持零 IO 纯判定)在
// destructive_gate_resolvedpaths_test.go。

import (
	"context"
	"os"
	"path/filepath"
	"testing"
)

// TestDestroyReferenceLegJudgesRealPathNesting(修前红):宿主空间绑定
// /base/host;嵌套目录空间经符号链接纳管(alias/sub 字面,真实解析为
// host/sub)——销毁宿主空间的预检必须按真实路径命中嵌套绑定。
func TestDestroyReferenceLegJudgesRealPathNesting(t *testing.T) {
	ctx := context.Background()
	db := mustOpenGrantDB(t)
	base := t.TempDir()
	host := filepath.Join(base, "host")
	if err := os.MkdirAll(host, 0o755); err != nil {
		t.Fatalf("mkdir host dir: %v", err)
	}
	if err := os.MkdirAll(filepath.Join(host, "sub"), 0o755); err != nil {
		t.Fatalf("mkdir host/sub: %v", err)
	}
	alias := filepath.Join(base, "alias")
	if err := os.Symlink(host, alias); err != nil {
		t.Fatalf("symlink %s -> %s: %v", alias, host, err)
	}

	parent := mustBoundSpaceAt(t, db, "host", host)
	nested := mustBoundSpaceAt(t, db, "nested", filepath.Join(alias, "sub"))

	// 引用装载(销毁链的真实装载面;豁免被销毁空间自己的行)。
	refs, err := loadDeviceReferences(ctx, db, nil, parent.UID)
	if err != nil {
		t.Fatalf("load device references: %v", err)
	}
	nestedBinding, err := GetBinding(ctx, db, nested.UID)
	if err != nil {
		t.Fatalf("load nested binding: %v", err)
	}

	// 目标盘强字段与两个绑定都无交集(dir:/强字段词形):路径寄生腿是
	// 唯一能看见嵌套目录空间的地方(naslo-qj995 形态)。
	target := ObservedDevice{MajorMinor: "8:16", Name: "sdb", UUID: "destroyed-fs"}
	hits := CollectReferenceHits(target, nil, nil, refs)
	if len(hits) != 1 || hits[0].Kind != RefKindNestedSpaceBinding || hits[0].UID != nestedBinding.UID {
		t.Fatalf("hits = %+v, want exactly NESTED_SPACE_BINDING %s (the nested binding's real path %q resolves under the destroyed anchor %q)",
			hits, nestedBinding.UID, filepath.Join(alias, "sub"), host)
	}
}
