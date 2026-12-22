package storage

// destructive_gate_resolvedpaths_test.go — 销毁预检嵌套绑定腿的纯闸级真实
// 路径钉测(naslo-ukf44 腿③):ResolvedBindingPaths 供给装载面解析结果,
// 闸保持零 IO 纯判定(ResolvedRefKeys 同款形状):
//   - 字面不同而真实嵌套 → 命中;字面不同而真实相同 → 不命中(相等不算
//     后代,grants 求值同纪律);
//   - fail-closed:任一侧真实路径不可证(解析失败/未装载,map 缺席)=
//     按可能嵌套阻塞,note 可回查——不可证 ≠ 不嵌套(纪律 5);
//   - 豁免缺席(FORMAT 形态)本腿不活跃(既有词形不回退)。

import (
	"path/filepath"
	"testing"
)

// TestCollectReferenceHitsJudgesNestingOnRealPaths 纯闸钉:祖先关系按解析
// 后真实路径裁决,字面记录形状不是裁判(§5.1)。
func TestCollectReferenceHitsJudgesNestingOnRealPaths(t *testing.T) {
	dev := blankTank()
	dev.UUID = "host-fs"
	refs := DeviceReferences{
		ExcludeSpaceUID: "spc-host",
		Bindings: []Binding{
			// 被销毁空间自己的绑定(锚):字面经别名,真实 /real/host。
			{UID: "sbnd-host", SpaceUID: "spc-host", FsUUID: "host-fs", Path: "/srv/alias"},
			// 字面完全在锚字面树外,真实解析在锚之下:真实路径寄生。
			{UID: "sbnd-nested", SpaceUID: "spc-nested", FsUUID: "dir:8:16:991", Path: "/srv/elsewhere/sub"},
			// 字面不同、真实相同(两别名同一真实目录):相等不算后代。
			{UID: "sbnd-equal", SpaceUID: "spc-equal", FsUUID: "dir:8:16:992", Path: "/srv/other-alias"},
		},
		ResolvedRefKeys: map[string]string{},
		ResolvedBindingPaths: map[string]string{
			"spc-host":   "/real/host",
			"spc-nested": "/real/host/sub",
			"spc-equal":  "/real/host",
		},
	}
	hits := CollectReferenceHits(dev, nil, nil, refs)
	var sawNested bool
	for _, h := range hits {
		switch {
		case h.UID == "sbnd-nested":
			if h.Kind != RefKindNestedSpaceBinding {
				t.Fatalf("nested hit = %+v, want kind %s", h, RefKindNestedSpaceBinding)
			}
			sawNested = true
		case h.UID == "sbnd-equal":
			t.Fatalf("equal real path must not count as nested: %+v", h)
		}
	}
	if !sawNested {
		t.Fatalf("hits = %+v, want the real-path nested binding hit", hits)
	}
}

// TestCollectReferenceHitsUnresolvablePathBlocksFailClosed 纯闸钉:任一侧
// 真实路径不可证(map 缺席 = 解析失败/未装载)→ 按可能嵌套命中(fail
// closed;销毁范围不可证就阻塞,不把不可证读成不嵌套)。
func TestCollectReferenceHitsUnresolvablePathBlocksFailClosed(t *testing.T) {
	dev := blankTank()
	dev.UUID = "host-fs"
	mkRefs := func(anchorResolved bool) DeviceReferences {
		refs := DeviceReferences{
			ExcludeSpaceUID: "spc-host",
			Bindings: []Binding{
				{UID: "sbnd-host", SpaceUID: "spc-host", FsUUID: "host-fs", Path: "/srv/gone"},
				{UID: "sbnd-other", SpaceUID: "spc-other", FsUUID: "dir:8:16:993", Path: "/srv/elsewhere"},
			},
			ResolvedRefKeys: map[string]string{},
		}
		if anchorResolved {
			refs.ResolvedBindingPaths = map[string]string{"spc-host": "/real/host"}
		}
		return refs
	}
	for _, tc := range []struct {
		name           string
		anchorResolved bool
	}{
		{"candidate unresolvable", true},
		{"anchor unresolvable", false},
	} {
		t.Run(tc.name, func(t *testing.T) {
			hits := CollectReferenceHits(dev, nil, nil, mkRefs(tc.anchorResolved))
			var sawNested bool
			for _, h := range hits {
				if h.Kind == RefKindNestedSpaceBinding && h.UID == "sbnd-other" {
					sawNested = true
					if h.Note == "" || filepath.IsAbs(h.Note) {
						t.Fatalf("fail-closed nested hit note = %q, want a readable unresolvable-path reason", h.Note)
					}
				}
			}
			if !sawNested {
				t.Fatalf("hits = %+v, want a fail-closed NESTED_SPACE_BINDING hit for the unresolvable path", hits)
			}
		})
	}
	// 豁免缺席(FORMAT 形态)时无锚,本腿不活跃——不可证候选不命中。
	noExclude := mkRefs(true)
	noExclude.ExcludeSpaceUID = ""
	for _, h := range CollectReferenceHits(dev, nil, nil, noExclude) {
		if h.Kind == RefKindNestedSpaceBinding {
			t.Fatalf("path leg must stay inert without an excluded anchor space: %+v", h)
		}
	}
}
