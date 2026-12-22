package content

// content_authz_test.go — 权限过滤的红(naslo-d9x.7 修前红钉子):
// 无权限主体查不到有权限主体能查到的结果;授权器故障 fail-closed;
// 授权路径是 anchor-joined 视根相对路径(装配契约钉子);
// 未启用 folder 的显式范围是 typed 拒绝,不是空结果。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

// TestQueryFiltersByCurrentPermission: the SAME index, two principals —
// the unauthorized one must not see what the authorized one sees.
func TestQueryFiltersByCurrentPermission(t *testing.T) {
	svc, authz, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()
	writeFile(t, root, "open.txt", "visible content for everyone")
	writeFile(t, root, "secret.txt", "restricted treasure content")

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := svc.RunPass(ctx); err != nil {
		t.Fatalf("pass: %v", err)
	}

	// The unauthorized principal is denied exactly one path.
	authz.deny["u2\x00secret.txt"] = true

	res := searchMust(t, svc, "u1", "content")
	if rels := hitRels(res); !rels["open.txt"] || !rels["secret.txt"] {
		t.Fatalf("authorized hits = %v, want both files", rels)
	}

	res = searchMust(t, svc, "u2", "content")
	rels := hitRels(res)
	if rels["secret.txt"] || len(res.Hits) != 1 || !rels["open.txt"] {
		t.Fatalf("unauthorized hits = %v (denied=%d), want only open.txt", res.Hits, res.DeniedCount)
	}
	if res.DeniedCount != 1 {
		t.Fatalf("denied count = %d, want 1", res.DeniedCount)
	}

	// The word living ONLY in the denied file is invisible to u2.
	if res := searchMust(t, svc, "u2", "treasure"); len(res.Hits) != 0 || res.DeniedCount != 1 {
		t.Fatalf("u2 treasure hits = %+v, want 0 hits with 1 denial", res)
	}
	// ...and visible to u1.
	if res := searchMust(t, svc, "u1", "treasure"); len(res.Hits) != 1 {
		t.Fatalf("u1 treasure hits = %d, want 1", len(res.Hits))
	}
}

// TestAuthorizerFailureFailsClosed: an authorization layer that cannot
// answer must produce zero hits, never a fallback to unfiltered results
// (诚实降级,拒绝 fail-open).
func TestAuthorizerFailureFailsClosed(t *testing.T) {
	svc, authz, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()
	writeFile(t, root, "a.txt", "fail closed content")

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := svc.RunPass(ctx); err != nil {
		t.Fatalf("pass: %v", err)
	}
	authz.failAll = true

	res := searchMust(t, svc, "u1", "content")
	if len(res.Hits) != 0 || res.DeniedCount != 1 {
		t.Fatalf("hits = %+v, want 0 hits with the denial counted", res)
	}
}

// TestAuthorizationPathIsAnchorJoined pins the path contract with the
// assembly: the authorizer judges the policy anchor joined with the indexed
// relative path (the view-root-relative axis the files-shaped authorizer
// uses), and the action is the domain's read action.
func TestAuthorizationPathIsAnchorJoined(t *testing.T) {
	svc, authz, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()
	// The folder sits at docs/ inside the space view root (the anchor); the
	// file guide.txt is at the FOLDER root, so the joined path is
	// docs/guide.txt — the axis the files-shaped authorizer judges.
	writeFile(t, root, "guide.txt", "anchored content")

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", "docs"); err != nil {
		t.Fatalf("enable with anchor: %v", err)
	}
	if _, err := svc.RunPass(ctx); err != nil {
		t.Fatalf("pass: %v", err)
	}
	if res := searchMust(t, svc, "u1", "anchored"); len(res.Hits) != 1 {
		t.Fatalf("hits = %d, want 1", len(res.Hits))
	}
	if authz.lastAction != ActionRead {
		t.Fatalf("authorizer action = %q, want %q", authz.lastAction, ActionRead)
	}
	if authz.lastPath != "docs/guide.txt" {
		t.Fatalf("authorizer path = %q, want anchor-joined docs/guide.txt", authz.lastPath)
	}
	if authz.lastSubject != "u1" {
		t.Fatalf("authorizer principal = %q, want u1", authz.lastSubject)
	}
}

// TestScopedQueryRefusesDisabledFolders: an explicitly requested folder
// without an enabled policy is a typed refusal — silently shrinking the
// scope would disguise "searched" as "not found".
func TestScopedQueryRefusesDisabledFolders(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()
	writeFile(t, root, "a.txt", "scoped content")

	if _, err := svc.Search(ctx, Query{Principal: "u1", Raw: "content", FolderUIDs: []string{"shf-nope"}}); errs.Is(err, errs.CodeNotFound) == false {
		t.Fatalf("scoped search on unknown folder: err = %v, want NOT_FOUND", err)
	}

	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := svc.RunPass(ctx); err != nil {
		t.Fatalf("pass: %v", err)
	}
	if res := searchMust(t, svc, "u1", "content"); len(res.Hits) != 1 {
		t.Fatalf("scoped hits = %d, want 1", len(res.Hits))
	}
	if err := svc.DisableIndex(ctx, folderUID); err != nil {
		t.Fatalf("disable: %v", err)
	}
	if _, err := svc.Search(ctx, Query{Principal: "u1", Raw: "content", FolderUIDs: []string{folderUID}}); errs.Is(err, errs.CodeNotFound) == false {
		t.Fatalf("scoped search on disabled folder: err = %v, want NOT_FOUND", err)
	}
}

// TestSearchRequiresPrincipal: 身份判定不在 wire 上,域侧空主体直接拒绝.
func TestSearchRequiresPrincipal(t *testing.T) {
	svc, _, folderUID, root := newFixture(t, Config{})
	ctx := context.Background()
	writeFile(t, root, "a.txt", "principal required")
	if err := svc.EnableIndex(ctx, folderUID, "sp-1", ""); err != nil {
		t.Fatalf("enable: %v", err)
	}
	if _, err := svc.RunPass(ctx); err != nil {
		t.Fatalf("pass: %v", err)
	}
	if _, err := svc.Search(ctx, Query{Raw: "content"}); errs.Is(err, errs.CodeUnauthorized) == false {
		t.Fatalf("principal-less search: err = %v, want UNAUTHORIZED", err)
	}
}
