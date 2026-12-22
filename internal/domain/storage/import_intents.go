// 导入意图台账(naslo-v3u,architecture.md §4.1"导入按 选择候选 →
// 确认 真实身份和范围 → 登记产品引用 进行";docs/lessons/storage.md §3
// "导入意图先行:高危动作先落 PENDING 意图行,效应后置")。
//
// 本文件只管 import_intents 表:意图的登记(Open)、orphan 清理义务
// (Abandon)与读取。终态落账(Judge)在 import_records.go——两阶段
// Prepare/Judge 的边界在文件边界上可见:Open 是纯 SQL(无宿主 I/O),
// 盘点在 Provider 的 Prepare 阶段(事务外)进行,Judge 在单一写事务内
// 把快照判定结果落成 import_records + storage_spaces 行并把意图 CAS
// 到 SETTLED(NX-0439 相分离:写事务只消费快照,绝不遍历文件系统)。
//
// 两条 schema 级纪律(v007)对应两条产品语义:
//   - 同路径至多一条 OPEN 意图(部分唯一索引):OPEN 悬挂行就是 orphan
//     (无主)记录,它占用路径,后续同路径导入被 typed IMPORT_BLOCKED
//     拒绝,直到显式 AbandonImportIntent 履行清理义务——"orphan 有
//     清理义务,新 UID 不清旧风险"(旧仓 §3);
//   - 终态不可逆:SETTLED/ABANDONED 是终态,状态迁移全部走 CAS
//     (UPDATE ... WHERE state='OPEN' + RowsAffected 两段式),不存在
//     "重复结算"或"已结算再反悔"的旁路。
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// CodeImportBlocked 扩展 wire 错误词汇:导入请求被挡——同路径重复
// 导入、同身份(同一目录换路径出现)重复导入,以及被 OPEN 意图占用
// 的路径。409 + Blocked:重复导入不是可自动重试项,reason 说明缺什么
// (在途意图需要先履行清理义务;已导入需要先移除引用)。
const CodeImportBlocked errs.Code = "IMPORT_BLOCKED"

func init() {
	errs.Declare(CodeImportBlocked)
	errs.Define(CodeImportBlocked, 409, errs.Blocked)
}

// 导入挡板的 typed reason 词汇(UPPER_SNAKE,§4.2 全仓统一拼写)。
// Reasons 是证据不是散文:消费方逐字上屏,无需重推物理。
const (
	// ReasonImportInProgress:同路径存在 OPEN 意图(在途导入或崩溃遗留
	// 的 orphan);必须先 Abandon 履行清理义务,不得顶掉在途记录。
	ReasonImportInProgress = "IMPORT_IN_PROGRESS"
	// ReasonAlreadyImported:同路径已有导入记录(同路径二次导入被挡)。
	ReasonAlreadyImported = "ALREADY_IMPORTED"
	// ReasonIdentityAlreadyImported:同一 (device, inode) 身份已有导入
	// 记录(同身份二次导入被挡——同一目录换路径/经别名出现,身份
	// 相同即同一对象,不重复登记)。
	ReasonIdentityAlreadyImported = "IDENTITY_ALREADY_IMPORTED"
	// ReasonSnapshotPathMismatch:快照路径与意图路径不一致(把别的
	// 目录的盘点结果落给这个意图,拒绝)。
	ReasonSnapshotPathMismatch = "SNAPSHOT_PATH_MISMATCH"
	// ReasonInventoryIncomplete:盘点不完整(扫描失败/超预算/被取消),
	// 不完整扫描证明不了范围,fail closed 拒绝落终态(§4.1:导入前
	// 确认真实身份和范围)。
	ReasonInventoryIncomplete = "INVENTORY_INCOMPLETE"
)

// 意图状态词汇(import_intents.state CHECK,三值封闭)。OPEN=意图已登记、
// 终态未落(效应后置);SETTLED=终态已落(record_id 非空,DDL CHECK
// 钉死);ABANDONED=orphan 清理义务已履行(终态,记录保留)。
const (
	ImportStateOpen      = "OPEN"
	ImportStateSettled   = "SETTLED"
	ImportStateAbandoned = "ABANDONED"
)

// ImportIntent 是一条 import_intents 行。
type ImportIntent struct {
	UID       string
	Provider  string
	Path      string
	State     string
	RecordID  string
	CreatedAt time.Time
	UpdatedAt time.Time
}

// normalizeImportPath 冻结登记键形态:去首尾空白后必须是非空绝对路径,
// 以 filepath.Clean 规范化落库(同一目录的不同书写形态收敛到同一键;
// 纯字符串操作,不做宿主 stat——存在性由 Provider 在事务外确认)。
func normalizeImportPath(path string) (string, error) {
	p := strings.TrimSpace(path)
	if p == "" {
		return "", errs.E(errs.CodeSchemaInvalid, "import path must not be empty", "field", "path")
	}
	if !filepath.IsAbs(p) {
		return "", errs.E(errs.CodeSchemaInvalid, "import path must be absolute", "field", "path", "path", p)
	}
	return filepath.Clean(p), nil
}

// OpenImportIntent 登记导入意图(意图先行):登记落行是纯 SQL——
// 路径占用检查与 INSERT 在同一写事务内原子成立。拒绝形状:
//   - 路径已有导入记录 → IMPORT_BLOCKED/ALREADY_IMPORTED(同路径二次
//     导入被挡);
//   - 路径已有 OPEN 意图 → IMPORT_BLOCKED/IMPORT_IN_PROGRESS(orphan
//     占用:在途/崩溃遗留的意图有清理义务,新请求不得顶掉它);
//   - 竞态输家撞 partial UNIQUE → 同一 typed 拒绝,绝不静默建立第二条。
func OpenImportIntent(ctx context.Context, db ControlDB, provider, path string) (ImportIntent, error) {
	provider = strings.TrimSpace(provider)
	if provider == "" {
		return ImportIntent{}, errs.E(errs.CodeSchemaInvalid,
			"import intent requires the provider instance identity", "field", "provider")
	}
	path, err := normalizeImportPath(path)
	if err != nil {
		return ImportIntent{}, err
	}
	var opened ImportIntent
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		// 已导入的路径永远占用:登记产品引用之后,导入由显式移除引用
		// 的路径处理(§4.1 停止管理保留资源、销毁单独确认),重导入
		// 不是可重复授予的开关。
		var existingID string
		existingID, qErr := queries.GetImportRecordIDByPath(ctx, path)
		if qErr == nil {
			return importBlocked(ReasonAlreadyImported,
				fmt.Sprintf("path %s is already imported", path), "record", existingID)
		}
		if !errors.Is(qErr, sql.ErrNoRows) {
			return fmt.Errorf("storage: open import intent: probe record: %w", qErr)
		}
		// OPEN 意图占用(在途或崩溃遗留的 orphan):同路径至多一条
		// OPEN 意图由 partial UNIQUE 钉死,应用层先行给出可读归因。
		var openID string
		openID, qErr = queries.GetOpenImportIntentIDByPath(ctx, opdb.GetOpenImportIntentIDByPathParams{
			Path: path, State: ImportStateOpen,
		})
		if qErr == nil {
			return importBlocked(ReasonImportInProgress,
				fmt.Sprintf("path %s is occupied by an open import intent", path),
				"intent", openID, "hint", "abandon the open intent first (清理义务)")
		}
		if !errors.Is(qErr, sql.ErrNoRows) {
			return fmt.Errorf("storage: open import intent: probe open intent: %w", qErr)
		}
		created := time.Now()
		opened = ImportIntent{
			UID:       ids.NewUID("imp-"),
			Provider:  provider,
			Path:      path,
			State:     ImportStateOpen,
			CreatedAt: created,
			UpdatedAt: created,
		}
		now := jsonx.FormatTime(created)
		n, err := queries.InsertImportIntent(ctx, opdb.InsertImportIntentParams{
			ID: opened.UID, Provider: opened.Provider, Path: opened.Path, State: opened.State,
			CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			// 竞态:并发赢家已登记同路径 OPEN 意图。
			return sqlite.MapUnique(err,
				fmt.Sprintf("path %s already carries an open import intent", path))
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("storage: open import intent affected %d rows, want 1", n))
		}
		opened.UpdatedAt = opened.CreatedAt
		persisted, err := getImportIntentTx(ctx, tx, opened.UID)
		if err != nil {
			return fmt.Errorf("storage: observe opened import intent: %w", err)
		}
		if !sameImportIntent(opened, persisted) {
			return errsInternal(fmt.Sprintf("storage: opened import intent %s did not persist the accepted values", opened.UID))
		}
		return nil
	})
	if err != nil {
		return ImportIntent{}, err
	}
	return opened, nil
}

// AbandonImportIntent 履行 orphan 清理义务:OPEN → ABANDONED(CAS)。
// 这是 OPEN 意图离开在途状态的唯一非结算路径——被放弃的意图保留
// 为 ABANDONED 终态(记录不删:它是"谁曾声明过导入意图"的台账),
// 其占用的路径随即释放,可再次登记。终态不可逆:对 SETTLED/ABANDONED
// 的意图执行放弃是 lifecycle 冲突(typed OPERATION_IN_PROGRESS,
// 携带当前状态),绝不静默改写终态。
func AbandonImportIntent(ctx context.Context, db ControlDB, uid string) (ImportIntent, error) {
	var abandoned ImportIntent
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		updatedAt := time.Now().UTC()
		n, err := opdb.New(tx).AbandonImportIntentCAS(ctx, opdb.AbandonImportIntentCASParams{
			State: ImportStateAbandoned, UpdatedAt: jsonx.FormatTime(updatedAt), ID: uid,
			ExpectedState: ImportStateOpen,
		})
		if err != nil {
			return err
		}
		switch n {
		case 1:
			var err error
			abandoned, err = getImportIntentTx(ctx, tx, uid)
			if err != nil {
				return err
			}
			if abandoned.State != ImportStateAbandoned || !abandoned.UpdatedAt.Equal(updatedAt) {
				return errsInternal(fmt.Sprintf("storage: abandoned import intent %s did not persist the accepted values", uid))
			}
			return nil
		case 0:
			cur, err := getImportIntentTx(ctx, tx, uid)
			if errs.Is(err, errs.CodeNotFound) {
				return err
			}
			if err != nil {
				return fmt.Errorf("storage: reload import intent %s: %w", uid, err)
			}
			return errs.E(errs.CodeOperationInProgress,
				fmt.Sprintf("import intent %s is %s: only an open intent can be abandoned", uid, cur.State),
				"uid", uid, "state", cur.State)
		default:
			return errsInternal(fmt.Sprintf("storage: abandon import intent affected %d rows, want 1", n))
		}
	})
	if err != nil {
		return ImportIntent{}, err
	}
	return abandoned, nil
}

// GetImportIntent loads one intent by stable UID; a missing row is typed NOT_FOUND.
func GetImportIntent(ctx context.Context, db ControlDB, uid string) (ImportIntent, error) {
	var out ImportIntent
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = getImportIntentTx(ctx, q, uid)
		return err
	})
	return out, err
}

// FindOpenImportIntent returns the OPEN intent occupying a path, if any
// (discovery/展示侧只读查询:路径上是否有在途导入)。
func FindOpenImportIntent(ctx context.Context, db ControlDB, path string) (ImportIntent, bool, error) {
	path, err := normalizeImportPath(path)
	if err != nil {
		return ImportIntent{}, false, err
	}
	var out ImportIntent
	var found bool
	err = db.Read(ctx, func(q sqlite.Querier) error {
		id, qErr := opdb.New(sqlite.ReadOnly{Querier: q}).GetOpenImportIntentIDByPath(ctx, opdb.GetOpenImportIntentIDByPathParams{
			Path: path, State: ImportStateOpen,
		})
		if errors.Is(qErr, sql.ErrNoRows) {
			return nil
		}
		if qErr != nil {
			return fmt.Errorf("storage: find open import intent: %w", qErr)
		}
		out, err = getImportIntentTx(ctx, q, id)
		if err != nil {
			return err
		}
		found = true
		return nil
	})
	if err != nil {
		return ImportIntent{}, false, err
	}
	return out, found, nil
}

// getImportIntentTx reads one intent row over any querier; a missing row
// is typed NOT_FOUND.
func getImportIntentTx(ctx context.Context, q sqlite.Querier, uid string) (ImportIntent, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetImportIntent(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportIntent{}, errs.E(errs.CodeNotFound, "import intent not found")
	}
	if err != nil {
		return ImportIntent{}, fmt.Errorf("storage: get import intent: %w", err)
	}
	return importIntentFromValues(row.Uid, row.Provider, row.Path, row.State, row.RecordID, row.CreatedAt, row.UpdatedAt)
}

// importIntentFromValues 显式映射生成查询的列并验证时间戳完整性。
func importIntentFromValues(uid, provider, path, state, recordID, created, updated string) (ImportIntent, error) {
	i := ImportIntent{UID: uid, Provider: provider, Path: path, State: state, RecordID: recordID}
	var err error
	if i.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return ImportIntent{}, errsInternal(fmt.Sprintf("storage: import intent %s has corrupt created_at %q", i.UID, created))
	}
	if i.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return ImportIntent{}, errsInternal(fmt.Sprintf("storage: import intent %s has corrupt updated_at %q", i.UID, updated))
	}
	return i, nil
}

func sameImportIntent(want, got ImportIntent) bool {
	return want.UID == got.UID && want.Provider == got.Provider && want.Path == got.Path &&
		want.State == got.State && want.RecordID == got.RecordID &&
		want.CreatedAt.Equal(got.CreatedAt) && want.UpdatedAt.Equal(got.UpdatedAt)
}

// importBlocked 构造带 typed reason 的导入挡板错误。
func importBlocked(reason, msg string, details ...string) error {
	return errs.E(CodeImportBlocked, msg,
		append([]string{"reason", reason}, details...)...)
}
