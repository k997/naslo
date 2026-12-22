package contentcore

// content_wiring_test.go — 组合根级钉测(启用锚契约的机械强制等装配面
// 语义;域语义钉测在 internal/domain/content)。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/domain/content"
	"naslo/internal/domain/sharing"
	"naslo/internal/errs"
)

// TestSearchSurfaceEnablePolicyAnchorEnforced 钉 naslo-pdwn4:启用锚与
// sharing 行 canonical 路径的一致性此前只是操作者契约(注释),错配锚在
// 「另一可读目录树下恰有同 rel 名文件」时存在 deny→allow 窗口(folder A
// 的正文 snippet 对只授权 B 的主体可见)。组合根现在逐字比对,不一致
// typed 拒绝——修复前该请求会直达域 EnableIndex。
func TestSearchSurfaceEnablePolicyAnchorEnforced(t *testing.T) {
	db := mustOpenCoreDB(t)
	ctx := context.Background()
	space := mustSpace(t, db, "vault", "/srv/vault")
	folder, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "docs", SpaceUID: space.UID, Path: "docs",
	})
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	s := searchSurface{svc: nil, roots: contentFolderRoots{db: db, viewRoot: t.TempDir()}}

	err = s.EnablePolicy(ctx, "admin", folder.UID, space.UID, "media")
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("mismatched anchor = %v, want SCHEMA_INVALID (the operator contract is mechanically enforced)", err)
	}
	// 次要向量:空锚与穿越形锚同样拒绝(不依赖 normalizeAnchor 的域形状门)。
	for _, anchor := range []string{"", "docs/../media", "/docs"} {
		if err := s.EnablePolicy(ctx, "admin", folder.UID, space.UID, anchor); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("anchor %q = %v, want SCHEMA_INVALID", anchor, err)
		}
	}
	// 一致锚放行到域(svc 为 nil 时 panic 即证明到达域入口;用 recover 钉
	// 「不再被组合根拦截」)。
	reached := func() (reached bool) {
		defer func() { reached = recover() != nil }()
		_ = s.EnablePolicy(ctx, "admin", folder.UID, space.UID, "docs")
		return false
	}()
	if !reached {
		t.Fatal("a canonical anchor must pass the composition root into the domain service")
	}
}

// TestSearchSurfaceReindexProjectsWalkCapped 是真域竖切(naslo-hxmyn):走查
// 条目上限(MaxWalkEntriesPerPass=1)先于读窗(缺省 4096)触顶,域
// FolderPass 报 WalkCapped=true、WindowExhausted=false,组合根的逐字段
// 投影必须把该事实原样透出到 api 视图——修前投影缺 walkCapped 字段,本测
// 编译即红;两道预算的独立性也由本竖切钉死。
func TestSearchSurfaceReindexProjectsWalkCapped(t *testing.T) {
	db := mustOpenCoreDB(t)
	ctx := context.Background()
	space := mustSpace(t, db, "vault", "/srv/vault")
	folder, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "docs", SpaceUID: space.UID, Path: "docs",
	})
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	viewRoot := t.TempDir()
	root := filepath.Join(viewRoot, "docs")
	if err := os.MkdirAll(root, 0o755); err != nil {
		t.Fatalf("mkdir docs root: %v", err)
	}
	for _, name := range []string{"a.txt", "b.txt", "c.txt"} {
		if err := os.WriteFile(filepath.Join(root, name), []byte("walkcap body "+name), 0o644); err != nil {
			t.Fatalf("write %s: %v", name, err)
		}
	}
	svc, err := content.NewService(db,
		contentFolderRoots{db: db, viewRoot: viewRoot},
		contentAuthorizer{db: db, viewRoot: viewRoot},
		domainAuditEmitter{},
		content.Config{MaxWalkEntriesPerPass: 1})
	if err != nil {
		t.Fatalf("new content service: %v", err)
	}
	s := searchSurface{svc: svc, roots: contentFolderRoots{db: db, viewRoot: viewRoot}}

	if err := s.EnablePolicy(ctx, "admin", folder.UID, space.UID, "docs"); err != nil {
		t.Fatalf("enable: %v", err)
	}
	view, err := s.Reindex(ctx, "admin", "")
	if err != nil {
		t.Fatalf("reindex: %v", err)
	}
	if len(view.Folders) != 1 {
		t.Fatalf("folders = %d, want 1", len(view.Folders))
	}
	if fp := view.Folders[0]; !fp.WalkCapped || fp.WindowExhausted || fp.Error != "" {
		t.Fatalf("folder pass = %+v, want walkCapped=true windowExhausted=false error=\"\"", fp)
	}
}
