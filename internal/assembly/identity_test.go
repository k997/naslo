package assembly

// ExternalIdentityAdapter 的 nil 装配竖切钉测(naslo-3o0i)。生产装配形态
// 是 ExternalIdentityAdapter{DB: db}——Source 缺席,按适配器宪章收敛到
// 生产观察源 PasswdFileSource(读 /etc/passwd);本面钉住「Source 缺席下
// 三动词绝不 nil 解引用杀连接」(naslo-3o0i journal 实证:建议面直传裸
// Source,panic 由 net/http recover 但连接被杀,浏览器呈 Failed to
// fetch)。观察内容随宿主事实走,不罐头化:只钉不 panic + 结果形状良定
// (成功 = 良定名单;证据通道失效 = typed INTERNAL)。

import (
	"context"
	"path/filepath"
	"testing"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

func mustOpenControlDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control-"+t.Name()+".db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// wellFormedSuggestions 检查建议面形状:系统账户不出现在建议面(它们
// 不可导入,出现在建议里就是说谎)。
func wellFormedSuggestions(t *testing.T, suggestions []api.ImportSuggestionView) {
	t.Helper()
	for _, s := range suggestions {
		if s.Class != identity.HostUserClassNormal {
			t.Fatalf("suggestion %+v carries class %q, want only %q (系统账户不进建议面)", s, s.Class, identity.HostUserClassNormal)
		}
	}
}

func TestExternalIdentityAdapterNilSourceVerbsDoNotPanic(t *testing.T) {
	adapter := ExternalIdentityAdapter{DB: mustOpenControlDB(t)}
	ctx := context.Background()

	// 观察(列举):source() 收敛缺席 → 生产 PasswdFileSource。
	users, err := adapter.ObserveHostUsers(ctx)
	if err != nil && !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("observe err = %v, want nil or typed INTERNAL (证据通道失效)", err)
	}
	if err == nil {
		for _, u := range users {
			if u.Class != identity.HostUserClassNormal && u.Class != identity.HostUserClassSystem {
				t.Fatalf("host user %+v carries unknown class %q", u, u.Class)
			}
		}
	}

	// 建议:naslo-3o0i 的 panic 现场(Source 缺席,直传裸 Source 的 nil
	// 解引用)。修复后经 source() 收敛;本机 /etc/passwd 可读 → 良定名单。
	suggestions, err := adapter.ExternalUserImportSuggestions(ctx)
	if err != nil && !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("suggestions err = %v, want nil or typed INTERNAL (证据通道失效)", err)
	}
	if err == nil {
		wellFormedSuggestions(t, suggestions)
	}

	// 导入:同款 nil 解引用面。探针名字不是合法宿主账户 → 锚定当下发现
	// 的 typed NOT_FOUND(证据通道失效时 typed INTERNAL),绝不 panic、
	// 绝不写入。
	p, err := adapter.ImportExternalUser(ctx, "naslo-nil-source-probe", "")
	if !errs.Is(err, errs.CodeNotFound) && !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("import probe err = %v, want NOT_FOUND (缺席) or INTERNAL (通道失效), got otherwise", err)
	}
	if err == nil {
		t.Fatalf("import probe = %+v, want refusal (探针名字不可能在宿主观察中)", p)
	}
}
