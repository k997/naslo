package storage

// 导入意图台账验收测试(naslo-v3u):
//   - 登记校验:相对路径/空 provider/空路径 typed SCHEMA_INVALID,零落行;
//   - 意图先行:登记落 OPEN 行、record_id 空、时间戳定宽;
//   - 同路径占用:OPEN 意图存在时二次登记被 typed IMPORT_BLOCKED
//     (reason IMPORT_IN_PROGRESS,携带在途意图 uid)——orphan 有清理
//     义务,新登记不得顶掉在途记录(docs/lessons/storage.md §3);
//   - 清理义务:Abandon OPEN→ABANDONED(CAS,终态不可逆),路径随之
//     释放可再登记;对 SETTLED/ABANDONED 的 Abandon 是 lifecycle 冲突;
//   - FindOpenImportIntent 只读投影与路径规范化收敛(尾斜杠/双斜杠
//     是同一登记键)。

import (
	"context"
	"errors"
	"testing"

	"naslo/internal/errs"
)

func mustOpenIntent(t *testing.T, db ControlDB, path string) ImportIntent {
	t.Helper()
	i, err := OpenImportIntent(context.Background(), db, "fslocal", path)
	if err != nil {
		t.Fatalf("open import intent %q: %v", path, err)
	}
	return i
}

func TestOpenImportIntentValidation(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	// 相对路径没有登记意义(访问位置必须是绝对位置)。
	if _, err := OpenImportIntent(ctx, db, "fslocal", "relative/dir"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("relative path err = %v, want SCHEMA_INVALID", err)
	}
	// 空/纯空白路径。
	if _, err := OpenImportIntent(ctx, db, "fslocal", "   "); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("blank path err = %v, want SCHEMA_INVALID", err)
	}
	// Provider 实例身份必填(§3.2 后端绑定词汇)。
	if _, err := OpenImportIntent(ctx, db, "  ", "/mnt/data/tank"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("provider-less open err = %v, want SCHEMA_INVALID", err)
	}
	// 所有拒绝零落行:意图台账保持空。
	intents, err := ListImportIntents(ctx, db)
	if err != nil {
		t.Fatalf("list intents: %v", err)
	}
	if len(intents) != 0 {
		t.Fatalf("rejected opens left intents: %+v", intents)
	}
}

func TestOpenOccupiesPathUntilAbandoned(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	opened, err := OpenImportIntent(ctx, db, "fslocal", "/mnt/data/tank")
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if opened.State != ImportStateOpen || opened.RecordID != "" {
		t.Fatalf("new intent: %+v, want OPEN with empty record_id", opened)
	}
	if opened.Provider != "fslocal" || opened.Path != "/mnt/data/tank" {
		t.Fatalf("intent round-trip: %+v", opened)
	}
	// 时间戳定宽 30 字符 jsonx UTC(docs/lessons/persistence.md §4)。
	if got := opened.CreatedAt.UTC().Format("2006-01-02T15:04:05.000000000Z07:00"); len(got) != 30 {
		t.Fatalf("created_at %q not 30 chars", got)
	}
	if opened.CreatedAt.After(opened.UpdatedAt) {
		t.Fatalf("created_at after updated_at: %+v", opened)
	}

	// 二次登记被挡:OPEN 意图占用路径(orphan 义务先于新意图)。同一
	// 目录的不同书写形态(Clean 后)收敛到同一登记键。
	for _, variant := range []string{"/mnt/data/tank", "/mnt/data//tank/", "/mnt/data/tank/"} {
		_, err := OpenImportIntent(ctx, db, "fslocal", variant)
		if !errs.Is(err, CodeImportBlocked) {
			t.Fatalf("re-open %q err = %v, want IMPORT_BLOCKED", variant, err)
		}
		var e *errs.Error
		if !asTyped(err, &e) || e.Details["reason"] != ReasonImportInProgress {
			t.Fatalf("re-open reason = %v, want IMPORT_IN_PROGRESS", err)
		}
		if e.Details["intent"] != opened.UID {
			t.Fatalf("blocked detail points at %q, want in-flight intent %s", e.Details["intent"], opened.UID)
		}
	}
	// 挡下的登记不落任何行。
	intents, _ := ListImportIntents(ctx, db)
	if len(intents) != 1 {
		t.Fatalf("blocked opens left intents: %+v", intents)
	}

	// Abandon 履行清理义务:OPEN→ABANDONED,路径随之释放。
	abandoned, err := AbandonImportIntent(ctx, db, opened.UID)
	if err != nil {
		t.Fatalf("abandon: %v", err)
	}
	if abandoned.State != ImportStateAbandoned || abandoned.UID != opened.UID {
		t.Fatalf("abandon result: %+v", abandoned)
	}
	reopened := mustOpenIntent(t, db, "/mnt/data/tank")
	if reopened.UID == opened.UID || reopened.State != ImportStateOpen {
		t.Fatalf("re-open after cleanup: %+v, want fresh OPEN intent", reopened)
	}

	// 终态不可逆:对 ABANDONED 的意图二次 Abandon 是 lifecycle 冲突,
	// 绝不静默改写终态行。
	if _, err := AbandonImportIntent(ctx, db, opened.UID); !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("re-abandon err = %v, want OPERATION_IN_PROGRESS", err)
	}
	// 不存在的意图:NOT_FOUND。
	if _, err := AbandonImportIntent(ctx, db, "imp-missing"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("abandon missing err = %v, want NOT_FOUND", err)
	}
}

func TestFindOpenImportIntent(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	if _, found, err := FindOpenImportIntent(ctx, db, "/mnt/empty"); err != nil || found {
		t.Fatalf("find on clean path: found=%v err=%v, want not found", found, err)
	}
	opened := mustOpenIntent(t, db, "/mnt/data/two")
	got, found, err := FindOpenImportIntent(ctx, db, "/mnt/data/two/")
	if err != nil || !found {
		t.Fatalf("find open = (found %v, err %v), want found", found, err)
	}
	if got.UID != opened.UID || got.State != ImportStateOpen {
		t.Fatalf("found intent: %+v", got)
	}
	// 意图离开 OPEN 后不再是在途占用(结算事实由 import_records 承载)。
	if _, err := AbandonImportIntent(ctx, db, opened.UID); err != nil {
		t.Fatalf("abandon: %v", err)
	}
	if _, found, err := FindOpenImportIntent(ctx, db, "/mnt/data/two"); err != nil || found {
		t.Fatalf("find after abandon: found=%v err=%v, want not found", found, err)
	}
}

// asTyped 解出 errs 类型错误以核对 reason/uid details(与 errs.Is
// 平行,用于断言 details 内容;errors.As 解包 Mutate 的
// "sqlite: write rolled back: %w" 包裹层)。
func asTyped(err error, target **errs.Error) bool {
	var e *errs.Error
	if !errors.As(err, &e) {
		return false
	}
	*target = e
	return true
}
