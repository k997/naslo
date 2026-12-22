package protection

// external_store_sqlite.go — ExternalRepoStore 端口的 SQLite 实现
// (naslo-dpt.4 持久化补齐,迁移 v033 表 external_backup_repos)。
//
// 登记簿的持久化不改变登记 ≠ 接管的任何裁决:本 store 只搬运行
// ExternalRepoEntry 行(位置 + 密封引用 + 观察快照),没有 retention/
// schedule 词;Delete = 停止管理,摘登记行并在同一写事务销毁该行铸出
// 的密封凭据信封(secret_blobs,行与信封同生共死,naslo-iwjf)——
// 用户的仓库本体不在本端口的能力内,也不在本端口的授权内。密封删除
// 机制是 opdb.DeleteSecret + ErrNoRows 读回复核(sync DeleteEndpoint
// 的同款,naslo-ggo4);「停止管理后密封 blob 成为孤儿」的旧边界
// (naslo-dpt.4 在案)由本票收回:每次登记 Seal 铸新 ref,行删除即
// 信封销毁,「登记已停、信封还在」在库内不可表示。本票生效前删除的
// 登记所留孤儿信封只能靠库外清理——不为此发明回收面(无已确认需求,
// 工程纪律 10)。
//
// 与 MemoryExternalRepoStore 的语义契约(逐字,等价钉测
// TestSQLiteExternalRepoStoreMatchesMemory 自证漂移):
//   - Put 按 UID 替换(验证刷新);UID 已存在但 (engine, location)
//     不同 → typed INTERNAL(UID 复用是接线 bug);另一 UID 已持同
//     (engine, location) → typed ALREADY_EXISTS。消息词与 Memory 版
//     逐字一致(上屏文本是行为的一部分);表上的 UNIQUE(engine,
//     location) 索引是并发竞争的机制兜底(MapUnique → 同一 typed 码)。
//   - 未知 UID 的 Get/Delete → typed NOT_FOUND,消息词与 Memory 版
//     逐字一致。
//   - 写后必观察:Put 在同一写事务内读回落库行并与受理行比对,读回
//     不一致 typed 拒绝(登记面 RegisterExternalRepo 的装配级读回复
//     核之外,存储侧的第二道观察);RowsAffected 两段式:err 先上抛,
//     n != 1 是不变量破坏,0 行不是成功。
//   - List 顺序:Memory 版是插入序;SQLite 版按 (registered_at, uid)
//     排序——确定性等价(登记时刻单调时两序一致),且不依赖 rowid 这
//     类 VACUUM 后不稳定的物理序。
//
// 唯一的语义增强(有意,存储边界的 CHECK 之 typed 面):uid 形状门。
// Memory 版接受任意 uid 词形;本实现的表 CHECK 钉死
// GLOB 'xrp-*' AND length = 26,Put 先行 typed SCHEMA_INVALID 而不是
// 让驱动层 CHECK 错误裸穿。服务面只投喂 ids.NewUID("xrp-") 铸的
// uid,两版在一切合法输入上行为一致(钉测覆盖)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 与 MemoryExternalRepoStore 逐字共享的错误词(等价钉测断言两版
// code+message 全等,漂移即红)。
const (
	externalRegistryUIDReuseMsg  = "external repo registry: UID reuse across different (engine, location)"
	externalRegistryDuplicateMsg = "this repository location is already registered under another registration"
	externalRegistryNotFoundMsg  = "no external repo registration under this uid"
)

// SQLiteExternalRepoStore 是登记簿端口的 control-DB 实现(表
// external_backup_repos,迁移 v033)。并发安全由 sqlite.DB 的单写入口
// (BEGIN IMMEDIATE)与 busy_timeout 承担;去重的并发竞争由
// UNIQUE(engine, location) 兜底。
type SQLiteExternalRepoStore struct {
	db            *sqlite.DB
	auditAppender ExternalRepoAuditAppender
}

// 编译期钉:SQLite 实现满足登记簿端口。
var _ ExternalRepoStore = (*SQLiteExternalRepoStore)(nil)

// NewSQLiteExternalRepoStore builds the persistent registry over one
// opened control database.
func NewSQLiteExternalRepoStore(db *sqlite.DB, auditAppender ExternalRepoAuditAppender) *SQLiteExternalRepoStore {
	return &SQLiteExternalRepoStore{db: db, auditAppender: auditAppender}
}

// externalRepoUIDWellFormed mirrors the table's CHECK: ids.NewUID("xrp-")
// = 4-char prefix + 22 base64 chars = 26.
func externalRepoUIDWellFormed(uid string) bool {
	return len(uid) == 26 && strings.HasPrefix(uid, "xrp-")
}

// Put inserts or replaces by UID; the (Engine, Location) key is unique
// across UIDs (登记去重:同一真实仓库只登记一份,与 Memory 版同精神,
// 判定次序也一致——UID 复用先行,跨 UID 同键其次)。
func (s *SQLiteExternalRepoStore) Put(ctx context.Context, entry ExternalRepoEntry, auditContexts ...ExternalRepoAuditContext) error {
	if len(auditContexts) > 1 {
		return errs.E(errs.CodeSchemaInvalid, "external repo registry accepts at most one audit context")
	}
	if !externalRepoUIDWellFormed(entry.UID) {
		return errs.E(errs.CodeSchemaInvalid,
			"external repo registration requires a well-formed uid", "uid", entry.UID)
	}
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		// (1) UID 复用检查:同 UID 携不同 (engine, location) 是接线 bug。
		previous, err := queries.GetExternalRepoIdentity(ctx, entry.UID)
		switch {
		case err == nil:
			if previous.Engine != entry.Engine || previous.Location != entry.Location {
				return errs.E(errs.CodeInternal, externalRegistryUIDReuseMsg, "uid", entry.UID)
			}
		case errors.Is(err, sql.ErrNoRows):
			// 新登记,继续。
		default:
			return err
		}

		// (2) 跨 UID 同键检查:另一登记已持同 (engine, location)。
		_, err = queries.GetExternalRepoByLocationExceptUID(ctx,
			opdb.GetExternalRepoByLocationExceptUIDParams{
				Engine: entry.Engine, Location: entry.Location, Uid: entry.UID,
			})
		switch {
		case err == nil:
			return errs.E(errs.CodeAlreadyExists, externalRegistryDuplicateMsg,
				"location", entry.Location, "engine", entry.Engine)
		case errors.Is(err, sql.ErrNoRows):
			// 无冲突,继续。
		default:
			return err
		}

		// (3) 落行:按 UID 替换(验证刷新)。到这里冲突只可能是 uid;
		// (engine, location) 的并发竞争残余由唯一索引兜底(MapUnique →
		// 同一 typed ALREADY_EXISTS,消息词同上)。
		n, err := queries.UpsertExternalRepo(ctx, opdb.UpsertExternalRepoParams{
			Uid: entry.UID, Engine: entry.Engine, Location: entry.Location,
			SecretRef: entry.SecretRef, RepoID: entry.Observed.RepoID,
			FormatVersion: int64(entry.Observed.FormatVersion),
			EngineSeries:  entry.Observed.EngineSeries, EngineVersion: entry.Observed.EngineVersion,
			SnapshotCount:  int64(entry.Observed.SnapshotCount),
			RegisteredAt:   jsonx.FormatTime(entry.RegisteredAt),
			LastVerifiedAt: jsonx.FormatTime(entry.LastVerifiedAt),
		})
		if err != nil {
			return sqlite.MapUnique(err, externalRegistryDuplicateMsg)
		}
		// RowsAffected 两段式:err 先上抛;0 行不是成功(UNCERTAIN 语义
		// 在单行 upsert 上不存在第三态,n != 1 即不变量破坏)。
		if n != 1 {
			return errs.E(errs.CodeInternal,
				"external repo registration put affected rows != 1", "uid", entry.UID)
		}

		// 写后必观察:同一事务内读回落库行并比对(reload ACK 不是证据)。
		row, err := queries.GetExternalRepo(ctx, entry.UID)
		if err != nil {
			return err
		}
		stored, err := externalRepoFromValues(row.Uid, row.Engine, row.Location,
			row.SecretRef, row.RepoID, row.FormatVersion, row.EngineSeries,
			row.EngineVersion, row.SnapshotCount, row.RegisteredAt, row.LastVerifiedAt)
		if err != nil {
			return err
		}
		if !externalRepoEntriesEqual(stored, entry) {
			return errs.E(errs.CodeInternal,
				"external repo registration read-back disagrees with the accepted row; refusing",
				"uid", entry.UID)
		}
		if len(auditContexts) == 1 {
			if err := appendExternalRepoAuditTx(ctx, tx, s.auditAppender, auditContexts[0], stored); err != nil {
				return err
			}
		}
		return nil
	})
}

// Get reads one registration back. Unknown uid → typed NOT_FOUND(Memory
// 版同词)。
func (s *SQLiteExternalRepoStore) Get(ctx context.Context, uid string) (ExternalRepoEntry, error) {
	var entry ExternalRepoEntry
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetExternalRepo(ctx, uid)
		if err != nil {
			return err
		}
		entry, err = externalRepoFromValues(row.Uid, row.Engine, row.Location,
			row.SecretRef, row.RepoID, row.FormatVersion, row.EngineSeries,
			row.EngineVersion, row.SnapshotCount, row.RegisteredAt, row.LastVerifiedAt)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return ExternalRepoEntry{}, errs.E(errs.CodeNotFound, externalRegistryNotFoundMsg, "uid", uid)
	}
	if err != nil {
		return ExternalRepoEntry{}, err
	}
	return entry, nil
}

// List reads every registration ((registered_at, uid) 序,防御性新片;
// Memory 版插入序的确定性等价,见文件头)。
func (s *SQLiteExternalRepoStore) List(ctx context.Context) ([]ExternalRepoEntry, error) {
	var out []ExternalRepoEntry
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListExternalRepos(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			entry, err := externalRepoFromValues(row.Uid, row.Engine, row.Location,
				row.SecretRef, row.RepoID, row.FormatVersion, row.EngineSeries,
				row.EngineVersion, row.SnapshotCount, row.RegisteredAt, row.LastVerifiedAt)
			if err != nil {
				return err
			}
			out = append(out, entry)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if out == nil {
		out = []ExternalRepoEntry{} // Memory 版同形:空登记返回非 nil 空片
	}
	return out, nil
}

// Delete removes the registration row and destroys its sealed credential
// envelope in the SAME write transaction (停止管理:行与信封同生共死,
// naslo-iwjf;用户仓库本体不在本端口的能力内)。未知 uid → typed
// NOT_FOUND,RowsAffected 两段式:n == 0 不是成功;信封销毁后读回
// 复核(仍读得到 = typed INTERNAL,绝不冒充成功),信封本就缺席的
// 历史行照常删除(终态一致)。
func (s *SQLiteExternalRepoStore) Delete(ctx context.Context, uid string, auditContexts ...ExternalRepoAuditContext) error {
	if len(auditContexts) > 1 {
		return errs.E(errs.CodeSchemaInvalid, "external repo registry accepts at most one audit context")
	}
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		row, err := queries.GetExternalRepo(ctx, uid)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, externalRegistryNotFoundMsg, "uid", uid)
		}
		if err != nil {
			return err
		}
		removed, err := externalRepoFromValues(row.Uid, row.Engine, row.Location,
			row.SecretRef, row.RepoID, row.FormatVersion, row.EngineSeries,
			row.EngineVersion, row.SnapshotCount, row.RegisteredAt, row.LastVerifiedAt)
		if err != nil {
			return err
		}
		n, err := queries.DeleteExternalRepo(ctx, uid)
		if err != nil {
			return err
		}
		if n == 0 {
			return errs.E(errs.CodeNotFound, externalRegistryNotFoundMsg, "uid", uid)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				"external repo registration delete affected rows != 1", "uid", uid)
		}
		_, err = queries.GetExternalRepo(ctx, uid)
		if !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return err
			}
			return errs.E(errs.CodeInternal,
				"external repo registration delete read-back still found the row; refusing", "uid", uid)
		}
		// 行与信封同生共死(naslo-iwjf,sync DeleteEndpoint 的同款机制,
		// naslo-ggo4):停止管理在同一写事务销毁该登记铸出的密封凭据信封
		// (secret_blobs),销毁后按写后必观察重读:仍读得到 = typed
		// INTERNAL(销毁未发生,绝不冒充成功)。信封本就缺席(历史遗留
		// 行)照常删除——终态一致,销毁的证成来自读回的缺席。重登记换新
		// ref(Seal 每次铸新),无共享 ref,不存在误伤相邻登记的面。
		if err := queries.DeleteSecret(ctx, removed.SecretRef); err != nil {
			return fmt.Errorf("protection: destroy sealed credential %s of external repo %s: %w", removed.SecretRef, uid, err)
		}
		if _, err := queries.GetSecret(ctx, removed.SecretRef); !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return err
			}
			return errs.E(errs.CodeInternal,
				"external repo registration delete: the sealed credential envelope survived its destruction readback",
				"uid", uid)
		}
		if len(auditContexts) == 1 {
			if err := appendExternalRepoAuditTx(ctx, tx, s.auditAppender, auditContexts[0], removed); err != nil {
				return err
			}
		}
		return nil
	})
}

// externalRepoFromValues maps a generated row into the domain entry. Timestamps
// are stored in jsonx canonical form; an unparseable stored value is
// storage corruption and refuses typed (诚实降级,不当作没有继续).
func externalRepoFromValues(uid, engine, location, secretRef, repoID string,
	formatVersion int64, series, version string, snapshotCount int64,
	registeredAt, lastVerified string) (ExternalRepoEntry, error) {
	entry := ExternalRepoEntry{UID: uid, Engine: engine, Location: location}
	registered, err := jsonx.ParseTime(registeredAt)
	if err != nil {
		return ExternalRepoEntry{}, errs.E(errs.CodeInternal,
			"external repo registration carries an unparseable registered_at", "uid", entry.UID)
	}
	verified, err := jsonx.ParseTime(lastVerified)
	if err != nil {
		return ExternalRepoEntry{}, errs.E(errs.CodeInternal,
			"external repo registration carries an unparseable last_verified_at", "uid", entry.UID)
	}
	entry.SecretRef = secretRef
	entry.Observed = ExternalRepoIdentity{
		RepoID:        repoID,
		FormatVersion: int(formatVersion),
		EngineSeries:  series,
		EngineVersion: version,
		SnapshotCount: int(snapshotCount),
	}
	entry.RegisteredAt = registered
	entry.LastVerifiedAt = verified
	return entry, nil
}

// externalRepoEntriesEqual compares two entries: timestamps via Equal
// (the round-trip strips monotonic clock readings; == would report false
// differences), every other field via == (ExternalRepoIdentity is a flat
// comparable struct).
func externalRepoEntriesEqual(a, b ExternalRepoEntry) bool {
	return a.UID == b.UID && a.Engine == b.Engine && a.Location == b.Location &&
		a.SecretRef == b.SecretRef && a.Observed == b.Observed &&
		a.RegisteredAt.Equal(b.RegisteredAt) && a.LastVerifiedAt.Equal(b.LastVerifiedAt)
}
