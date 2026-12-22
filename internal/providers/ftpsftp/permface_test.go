package ftpsftp

// 权限面钉测:产品三值 → 记录映射 + 读回四态投影(判定全部来自面,不回
// 读产品行;「未授权 vs deny」区分活在源字节与投影,wire 同形不虚构)。

import (
	"encoding/json"
	"testing"

	"naslo/internal/domain/identity/rights"
)

// recordsOf 渲染一份 dump 并解析回记录集(观察读回同一路径)。
func recordsOf(t *testing.T, rows []UserSpec) []userRecord {
	t.Helper()
	art, err := RenderUsers(UsersInput{Dir: "/srv/x", Users: rows})
	if err != nil {
		t.Fatal(err)
	}
	var out renderedUsers
	if _, perr := parseManaged(art.Body, usersKeys, func(raw map[string]json.RawMessage) error {
		return decodeUsers(raw, &out)
	}); perr != nil {
		t.Fatalf("parse back: %v", perr)
	}
	return out.Users
}

func TestViewAccessProjection(t *testing.T) {
	records := recordsOf(t, []UserSpec{
		{Username: "rw", SecretHash: "$5$a$b", Access: rights.AccessReadWrite},
		{Username: "ro", SecretHash: "$5$a$b", Access: rights.AccessReadOnly},
		{Username: "denied", SecretHash: "$5$a$b", Access: rights.AccessDeny},
	})
	cases := []struct {
		user   string
		want   rights.DisplayPermission
		mapped bool
	}{
		{"rw", rights.DisplayReadWrite, true},
		{"ro", rights.DisplayReadOnly, true},
		{"denied", rights.DisplayDeny, true},
		{"stranger", rights.DisplayNone, true},
	}
	for _, tc := range cases {
		got, mapped := ViewAccess(tc.user, records)
		if got != tc.want || mapped != tc.mapped {
			t.Fatalf("ViewAccess(%q) = %q/%v, want %q/%v", tc.user, got, mapped, tc.want, tc.mapped)
		}
	}
}

// TestViewAccessCustomUnmappable 钉不可映射投影:非产品词表的权限集如实
// 返回"不可映射"(呈现层的「自定义」标注素材),永不静默折叠进三值。
func TestViewAccessCustomUnmappable(t *testing.T) {
	custom := []userRecord{{
		Username:    "host-tuned",
		Status:      1,
		Permissions: map[string][]any{"/": {"list", "download", "upload"}},
	}}
	got, mapped := ViewAccess("host-tuned", custom)
	if mapped {
		t.Fatalf("a non-product permission set must not map cleanly: %q/%v", got, mapped)
	}
	if got != "" {
		t.Fatalf("unmappable access must not carry a product word: %q", got)
	}
}

// TestUserFaceFromEmptyGeneration(naslo-inkb 红测):零行集 = 合法空面
// (末位退出的空代际),不是 typed 拒绝形状。
func TestUserFaceFromEmptyGeneration(t *testing.T) {
	face, err := UserFaceFrom(nil)
	if err != nil {
		t.Fatalf("empty rows: %v", err)
	}
	if len(face) != 0 {
		t.Fatalf("face = %+v, want empty", face)
	}
}

func TestUserFaceFromTypedRefusals(t *testing.T) {
	deny := UserSpec{Username: "a", SecretHash: "$5$x", Access: rights.AccessDeny}
	ro := UserSpec{Username: "a", SecretHash: "$5$x", Access: rights.AccessReadOnly}
	rw := UserSpec{Username: "a", SecretHash: "$5$x", Access: rights.AccessReadWrite}
	badName := UserSpec{Username: " bad", SecretHash: "$5$x", Access: rights.AccessReadWrite}
	cases := []struct {
		name string
		rows []UserSpec
	}{
		{"all deny", []UserSpec{deny}},
		{"duplicate", []UserSpec{ro, ro}},
		{"contradictory", []UserSpec{ro, rw}},
		{"bad name", []UserSpec{badName}},
	}
	for _, tc := range cases {
		if _, err := UserFaceFrom(tc.rows); err == nil {
			t.Fatalf("%s: want typed refusal, got nil", tc.name)
		}
	}
}
