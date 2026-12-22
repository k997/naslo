package nfs

// nested_test.go — 导出集嵌套祖先检测的钉测(naslo-uwy6;§5.2「嵌套导出
// 须提示权限范围和文件系统边界风险」):父子路径命中、段边界不误判、
// 规范化输入、无关路径空集、确定性序。

import (
	"reflect"
	"testing"
)

func TestNestedExportsDetectsAncestorPairs(t *testing.T) {
	exports := []ExportSpec{
		{Path: "/data/media", Clients: []ClientSpec{{Pattern: "10.0.0.9"}}},
		{Path: "/data", Clients: []ClientSpec{{Pattern: "192.168.77.0/24"}}},
	}
	got := NestedExports(exports)
	want := []NestedExportPair{{ParentPath: "/data", ChildPath: "/data/media"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("NestedExports = %+v, want %+v", got, want)
	}
}

func TestNestedExportsRefusesStringPrefixMisjudgment(t *testing.T) {
	// 前缀命中但非段边界(/data vs /database)不是嵌套;兄弟路径、
	// 三层链(/a、/a/b、/a/b/c 出两对:父-中、中-子;祖-孙经 Clean 前缀
	// 同样命中)按段边界判定。
	cases := []struct {
		name    string
		paths   []string
		wantLen int
		want    []NestedExportPair
	}{
		{name: "same-prefix different segment", paths: []string{"/data", "/database"}, wantLen: 0},
		{name: "siblings", paths: []string{"/data/a", "/data/b"}, wantLen: 0},
		{name: "unrelated", paths: []string{"/data", "/tank/media"}, wantLen: 0},
		{name: "three-level chain", paths: []string{"/a", "/a/b", "/a/b/c"}, wantLen: 3,
			want: []NestedExportPair{
				{ParentPath: "/a", ChildPath: "/a/b"},
				{ParentPath: "/a", ChildPath: "/a/b/c"},
				{ParentPath: "/a/b", ChildPath: "/a/b/c"},
			}},
		{name: "single export", paths: []string{"/data"}, wantLen: 0},
		{name: "empty set", paths: nil, wantLen: 0},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			exports := make([]ExportSpec, 0, len(tc.paths))
			for _, p := range tc.paths {
				exports = append(exports, ExportSpec{Path: p, Clients: []ClientSpec{{Pattern: "10.0.0.9"}}})
			}
			got := NestedExports(exports)
			if len(got) != tc.wantLen {
				t.Fatalf("pairs = %+v, want %d pair(s)", got, tc.wantLen)
			}
			if tc.want != nil && !reflect.DeepEqual(got, tc.want) {
				t.Fatalf("pairs = %+v, want %+v", got, tc.want)
			}
		})
	}
}

// TestNestedExportsNormalizesInputs:检测对输入做规范化(Clean),不依赖
// 上游纪律——拖尾斜杠/双斜杠的路径形态不产生漏判。
func TestNestedExportsNormalizesInputs(t *testing.T) {
	got := NestedExports([]ExportSpec{
		{Path: "/data/", Clients: []ClientSpec{{Pattern: "10.0.0.9"}}},
		{Path: "/data//media", Clients: []ClientSpec{{Pattern: "10.0.0.9"}}},
	})
	want := []NestedExportPair{{ParentPath: "/data", ChildPath: "/data/media"}}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("normalized pairs = %+v, want %+v", got, want)
	}
}
