package immich

// folderid_test.go — NEEDS_VERIFY 钉测(naslo-6xx.33):ExternalImportPath
// 的 path.Join 清洗行为实测留档。建库产品面修复前只查 folderID 非空,以下
// 清洗事实意味着 "../x" 一类的 ID 会把 importPaths 落到策展挂载根
// (ExternalRoot)之外——正确性缺口,非安全洞(Immich 引用未挂载路径而
// 失败)。修复(产品建库入口复用 compose 同一文法门 ValidateFolderID)后
// 本表继续钉死派生函数的纯词行为:文法门在派生之前收口,path.Join 清洗
// 不是第二道防线,派生词漂移在这里红。

import (
	"strings"
	"testing"
)

// ValidateFolderID 是 compose 声明面与产品建库面共用的唯一文法词表
// (naslo-6xx.33);词表边界在这里逐格钉死。
func TestValidateFolderID(t *testing.T) {
	cases := []struct {
		name     string
		folderID string
		wantErr  bool
	}{
		{name: "empty", folderID: "", wantErr: true},
		{name: "parent escape", folderID: "../x", wantErr: true},
		{name: "bare parent", folderID: "..", wantErr: true},
		{name: "dot", folderID: ".", wantErr: true},
		{name: "absolute", folderID: "/etc/immich", wantErr: true},
		{name: "separator", folderID: "a/b", wantErr: true},
		{name: "space", folderID: "a b", wantErr: true},
		{name: "leading dash", folderID: "-ab", wantErr: true},
		{name: "over budget", folderID: strings.Repeat("a", MaxFolderIDBytes+1), wantErr: true},
		{name: "legal simple", folderID: "f1"},
		{name: "legal charset", folderID: "A-b_9"},
		{name: "legal at byte budget", folderID: strings.Repeat("a", MaxFolderIDBytes)},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			err := ValidateFolderID(tc.folderID)
			if tc.wantErr && err == nil {
				t.Fatalf("ValidateFolderID(%q) = nil, want rejection", tc.folderID)
			}
			if !tc.wantErr && err != nil {
				t.Fatalf("ValidateFolderID(%q) = %v, want accepted", tc.folderID, err)
			}
		})
	}
}

func TestExternalImportPathSanitizeObservation(t *testing.T) {
	cases := []struct {
		name     string
		folderID string
		want     string
	}{
		{name: "parent escape leaves the curated root", folderID: "../x", want: "/naslo/photos/x"},
		{name: "bare parent leaves the curated root", folderID: "..", want: "/naslo/photos"},
		{name: "absolute id is nested under the root", folderID: "/etc/immich", want: ExternalRoot + "/etc/immich"},
		{name: "legal name derives the curated path", folderID: "f1", want: ExternalRoot + "/f1"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			if got := ExternalImportPath(tc.folderID); got != tc.want {
				t.Fatalf("ExternalImportPath(%q) = %q, want %q", tc.folderID, got, tc.want)
			}
		})
	}
}
