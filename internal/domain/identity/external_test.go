package identity

// 外部身份发现与导入的竖切钉测(naslo-hm4.4)。覆盖:passwd(5) 解析与
// 分类(含 nobody/overflow 段)、证据通道失效的 typed 拒绝、建议面的
// 交叉语义(已导入标注/同名 LOCAL 不算/系统账户不出现)、导入动词的
// 三态拒绝与成功形状、「导入的身份不能密码登录」的两条结构证据(登录
// 解析面查不到 + 无凭据行)。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// cannedHostSource is the injected observation: fixed users or a fixed
// failure (证据通道失效的注入缝)。
type cannedHostSource struct {
	users []HostUser
	err   error
}

func (s cannedHostSource) ObserveHostUsers(context.Context) ([]HostUser, error) {
	return s.users, s.err
}

func writeFileForTest(path, body string) error {
	return os.WriteFile(path, []byte(body), 0o644)
}

const samplePasswd = `root:x:0:0:root:/root:/bin/bash
# a comment line
daemon:x:1:1:daemon:/usr/sbin:/usr/sbin/nologin

sshd:x:74:74::/run/sshd:/usr/sbin/nologin
alice:x:1000:1000:Alice,/home/alice:/home/alice:/bin/bash
service-bot:x:1500:1500::/var/lib/bot:/usr/sbin/nologin
nobody:x:65534:65534:nobody:/nonexistent:/usr/sbin/nologin
`

func TestParseHostUsersClassifies(t *testing.T) {
	users, err := ParseHostUsers([]byte(samplePasswd))
	if err != nil {
		t.Fatalf("parse: %v", err)
	}
	want := []HostUser{
		{Name: "root", UID: 0, GID: 0, Home: "/root", Shell: "/bin/bash", Class: HostUserClassSystem},
		{Name: "daemon", UID: 1, GID: 1, Home: "/usr/sbin", Shell: "/usr/sbin/nologin", Class: HostUserClassSystem},
		{Name: "sshd", UID: 74, GID: 74, Home: "/run/sshd", Shell: "/usr/sbin/nologin", Class: HostUserClassSystem},
		{Name: "alice", UID: 1000, GID: 1000, Home: "/home/alice", Shell: "/bin/bash", Class: HostUserClassNormal},
		{Name: "service-bot", UID: 1500, GID: 1500, Home: "/var/lib/bot", Shell: "/usr/sbin/nologin", Class: HostUserClassNormal},
		{Name: "nobody", UID: 65534, GID: 65534, Home: "/nonexistent", Shell: "/usr/sbin/nologin", Class: HostUserClassSystem},
	}
	if len(users) != len(want) {
		t.Fatalf("parsed %d users, want %d (%+v)", len(users), len(want), users)
	}
	for i, w := range want {
		if users[i] != w {
			t.Errorf("user[%d] = %+v, want %+v", i, users[i], w)
		}
	}
}

func TestParseHostUsersRefusesMalformed(t *testing.T) {
	cases := []struct {
		name string
		body string
	}{
		{"too few fields", "broken:x:1000:1000\nalice:x:1000:1000::/home/alice:/bin/bash\n"},
		{"empty name", ":x:1000:1000::/home/a:/bin/bash\n"},
		{"non-numeric uid", "alice:x:abc:1000::/home/a:/bin/bash\n"},
		{"negative uid", "alice:x:-5:1000::/home/a:/bin/bash\n"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			users, err := ParseHostUsers([]byte(tc.body))
			if !errs.Is(err, errs.CodeInternal) {
				t.Fatalf("err = %v, want typed INTERNAL (残缺名单绝不冒充完整发现)", err)
			}
			if users != nil {
				t.Fatalf("users = %+v, want nil on refusal", users)
			}
		})
	}
}

func TestPasswdFileSourceObservesFile(t *testing.T) {
	path := filepath.Join(t.TempDir(), "passwd")
	if err := writeFileForTest(path, samplePasswd); err != nil {
		t.Fatal(err)
	}
	users, err := PasswdFileSource{Path: path}.ObserveHostUsers(context.Background())
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if len(users) != 6 {
		t.Fatalf("users = %d, want 6", len(users))
	}
	// 缺省路径即 /etc/passwd;文件缺席是证据通道失效,typed INTERNAL,
	// 绝不折成空名单。
	_, err = PasswdFileSource{Path: filepath.Join(t.TempDir(), "missing")}.ObserveHostUsers(context.Background())
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("missing file err = %v, want typed INTERNAL", err)
	}
}

func TestExternalUserImportSuggestions(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	src := cannedHostSource{users: []HostUser{
		{Name: "root", UID: 0, GID: 0, Class: HostUserClassSystem},
		{Name: "alice", UID: 1000, GID: 1000, Class: HostUserClassNormal},
		{Name: "bob", UID: 1001, GID: 1001, Class: HostUserClassNormal},
	}}
	// bob 已导入;LOCAL 来源的同名 alice 不算 LINUX_LOCAL 已导入。
	if _, err := CreatePrincipal(ctx, db, PrincipalSpec{Source: SourceLinuxLocal, Type: TypeUser, Name: "bob"}); err != nil {
		t.Fatal(err)
	}
	if _, err := CreatePrincipal(ctx, db, PrincipalSpec{Source: SourceLocal, Type: TypeUser, Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	suggestions, err := ExternalUserImportSuggestions(ctx, db, src)
	if err != nil {
		t.Fatalf("suggestions: %v", err)
	}
	if len(suggestions) != 2 {
		t.Fatalf("suggestions = %+v, want exactly alice+bob (系统账户不出现在建议面)", suggestions)
	}
	byName := map[string]ImportSuggestion{}
	for _, s := range suggestions {
		byName[s.User.Name] = s
	}
	if s := byName["alice"]; s.Imported {
		t.Errorf("alice imported=%v: LOCAL 同名主体不是 LINUX_LOCAL 导入事实", s)
	}
	if s := byName["bob"]; !s.Imported || s.PrincipalUID == "" {
		t.Errorf("bob imported=%v uid=%q, want already-imported annotation", s.Imported, s.PrincipalUID)
	}
	// 观察通道失效 → 原样上抛,不产出半个建议面(fail-closed)。
	if _, err := ExternalUserImportSuggestions(ctx, db, cannedHostSource{err: errors.New("disk gone")}); err == nil {
		t.Fatal("source failure answered suggestions (fail-open)")
	}
}

func TestImportExternalUserCreatesExternalPrincipal(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	src := cannedHostSource{users: []HostUser{
		{Name: "root", UID: 0, GID: 0, Class: HostUserClassSystem},
		{Name: "alice", UID: 1000, GID: 1000, Class: HostUserClassNormal},
	}}
	p, err := ImportExternalUser(ctx, db, src, "alice", "USER")
	if err != nil {
		t.Fatalf("import: %v", err)
	}
	if p.Source != SourceLinuxLocal || p.Type != TypeUser || p.State != StateActive || p.Name != "alice" {
		t.Fatalf("imported principal = %+v, want LINUX_LOCAL/USER/ACTIVE alice", p)
	}
	// NAS 铸新稳定 uid(usr- 前缀),从不借用 OS uid。
	if len(p.UID) < 5 || p.UID[:4] != "usr-" {
		t.Fatalf("imported uid %q lacks the usr- prefix", p.UID)
	}
	role, ok, err := PrincipalRole(ctx, db, p.UID)
	if err != nil || !ok || role != RoleUser {
		t.Fatalf("role = %q ok=%v err=%v, want USER", role, ok, err)
	}
	// 「不能密码登录」结构证据 (1):登录链身份解析只查 LOCAL——
	// LINUX_LOCAL 主体从一开始就不在解析面上。
	if _, found, err := LookupLoginPrincipal(ctx, db, "alice"); err != nil || found {
		t.Fatalf("login resolution found=%v err=%v, want decisive false (导入的身份不在密码登录解析面)", found, err)
	}
	// 「不能密码登录」结构证据 (2):导入从不写凭据行——无凭据行即
	// AuthenticatePassword 的 loginFailNoCredential 拒绝。
	var credRows int
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT count(*) FROM identity_credentials WHERE principal_uid = ?`, p.UID).Scan(&credRows)
	}); err != nil {
		t.Fatal(err)
	}
	if credRows != 0 {
		t.Fatalf("import wrote %d credential rows, want 0 (导入的外部身份没有口令凭据)", credRows)
	}
}

func TestImportExternalUserRefusals(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	src := cannedHostSource{users: []HostUser{
		{Name: "root", UID: 0, GID: 0, Class: HostUserClassSystem},
		{Name: "alice", UID: 1000, GID: 1000, Class: HostUserClassNormal},
		{Name: "dave", UID: 1003, GID: 1003, Class: HostUserClassNormal},
	}}

	principalCount := func(t *testing.T) int {
		t.Helper()
		ps, err := ListPrincipals(ctx, db)
		if err != nil {
			t.Fatal(err)
		}
		return len(ps)
	}

	// 系统账户:建议面不给,导入面不收——typed UNSUPPORTED。
	if _, err := ImportExternalUser(ctx, db, src, "root", ""); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("root import err = %v, want UNSUPPORTED", err)
	}
	// 名字缺席:typed NOT_FOUND(导入锚定当下发现,不是过期建议)。
	if _, err := ImportExternalUser(ctx, db, src, "ghost", ""); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("ghost import err = %v, want NOT_FOUND", err)
	}
	// 角色词汇:先于任何写入拒绝(不做半导入)。
	if _, err := ImportExternalUser(ctx, db, src, "alice", "SUPERUSER"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad role err = %v, want SCHEMA_INVALID", err)
	}
	// 名字形状:空名 SCHEMA_INVALID。
	if _, err := ImportExternalUser(ctx, db, src, "  ", ""); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("blank name err = %v, want SCHEMA_INVALID", err)
	}
	if n := principalCount(t); n != 0 {
		t.Fatalf("principals = %d after refusals, want 0 (拒绝路径零写入)", n)
	}

	// 成功导入一次后,重复导入是 typed ALREADY_EXISTS,不是幂等重导。
	if _, err := ImportExternalUser(ctx, db, src, "alice", ""); err != nil {
		t.Fatalf("import alice: %v", err)
	}
	if _, err := ImportExternalUser(ctx, db, src, "alice", ""); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate import err = %v, want ALREADY_EXISTS", err)
	}

	// 观察通道失效:原样上抛,零写入。
	if _, err := ImportExternalUser(ctx, db, cannedHostSource{err: errors.New("read failed")}, "carol", ""); err == nil {
		t.Fatal("import succeeded without observation evidence (fail-open)")
	}
	if _, err := ImportExternalUser(ctx, db, cannedHostSource{users: []HostUser{{Name: "carol", UID: 1002, GID: 1002, Class: HostUserClassNormal}}}, "carol", ""); err != nil {
		t.Fatalf("import carol: %v", err)
	}
	// ADMIN 角色显式授予有效。
	admin, err := ImportExternalUser(ctx, db, src, "dave", "ADMIN")
	if err != nil {
		t.Fatalf("import dave as admin: %v", err)
	}
	role, ok, err := PrincipalRole(ctx, db, admin.UID)
	if err != nil || !ok || role != RoleAdmin {
		t.Fatalf("dave role = %q ok=%v err=%v, want ADMIN", role, ok, err)
	}
}

// naslo-3o0i 竖切:外部身份源未装配(src=nil,装配破坏)时,建议面与
// 导入面必须 typed 拒绝(InvalidateExternalUser 同型守卫:观察源缺席是
// 装配破坏,typed INTERNAL),绝不 nil 解引用杀连接。
func TestExternalUserImportSuggestionsRefusesUnwiredSource(t *testing.T) {
	db := mustOpenDB(t)
	suggestions, err := ExternalUserImportSuggestions(context.Background(), db, nil)
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil source err = %v, want typed INTERNAL (观察源缺席是装配破坏,不是调用方错误)", err)
	}
	if suggestions != nil {
		t.Fatalf("suggestions = %+v, want nil on refusal", suggestions)
	}
}

func TestImportExternalUserRefusesUnwiredSource(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	p, err := ImportExternalUser(ctx, db, nil, "alice", "")
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil source err = %v, want typed INTERNAL (观察源缺席是装配破坏)", err)
	}
	if p != (Principal{}) {
		t.Fatalf("principal = %+v, want zero value on refusal", p)
	}
	ps, err := ListPrincipals(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(ps) != 0 {
		t.Fatalf("principals = %d after refusal, want 0 (拒绝路径零写入)", len(ps))
	}
}

func TestImportExternalUserSameNameTwoSources(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	src := cannedHostSource{users: []HostUser{{Name: "alice", UID: 1000, GID: 1000, Class: HostUserClassNormal}}}
	// NAS-managed alice(LOCAL)先在;OS alice 导入后两行并存——同名不同
	// 来源不合并((source,name) 唯一键的模型事实)。
	if _, err := CreatePrincipal(ctx, db, PrincipalSpec{Source: SourceLocal, Type: TypeUser, Name: "alice"}); err != nil {
		t.Fatal(err)
	}
	osAlice, err := ImportExternalUser(ctx, db, src, "alice", "")
	if err != nil {
		t.Fatalf("import OS alice: %v", err)
	}
	localAlice, err := FindPrincipal(ctx, db, SourceLocal, "alice")
	if err != nil {
		t.Fatal(err)
	}
	if osAlice.UID == localAlice.UID {
		t.Fatalf("both sources collapsed onto uid %q: 同名不同来源必须两行两 ID", osAlice.UID)
	}
}
