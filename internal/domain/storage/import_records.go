// 导入记录与 Judge 落账(naslo-v3u):两段 Prepare/Judge 的判定腿
// (architecture.md §4.1;docs/lessons/storage.md §3 导入/纳管语义;
// 旧仓 cmd/nasd(已退役,naslo-mht4)/import_inventory_scan.go + importmap.go 的 NX-0439 两段
// 拆分,按 naslo 词汇重命名搬运)。
//
// 相分离纪律(NX-0439,docs/lessons/persistence.md §2):宿主文件系统的
// 遍历盘点(Host I/O)属于 Provider 的 Prepare 阶段,在写事务外进行,
// 产出 ImportSnapshot——一个纯数据 DTO;本文件的 JudgeImport 是写事务
// 内唯一消费快照的入口:事务体只有 SQL,逐语句验证快照与意图的对应
// 关系,然后落 storage_spaces(产品身份)+ import_records(后端绑定
// 事实)并把意图 CAS 到 SETTLED——一个事务,没有"已建空间未落记录"
// 的中间态留给并发。
//
// 诚实限制(与旧仓 import_inventory_scan.go 的结论一致):快照是采集
// 时刻的视图,SQLite 事务不能冻结宿主文件系统;导入期间的外部写入
// 由后续观察轮次的重新盘点吸收(External 空间直接刷新,§4.2),本
// 路径不宣称与任意外部并发写原子。
package storage

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ImportSnapshot 是 Prepare 阶段(写事务外)的盘点产出:一次目录遍历
// 携带的全部事实,写事务只消费它、绝不重新遍历。字段与 v007
// import_records 列一一对应;Complete=false 的快照永远不会被 Judge
// 落账(INVENTORY_INCOMPLETE 拒绝——不完整扫描证明不了范围)。
type ImportSnapshot struct {
	// Path 是盘点对应的目录绝对路径(与意图行 path 逐字相等才落账)。
	Path string
	// Device/Inode 是目录 inode 的 (st_dev, st_ino) 身份对:本地目录
	// 的稳定后端身份。它是"同身份二次导入被挡"的判定键,也是
	// "导入不移动数据"的可验证锚点(导入前后 inode 不变)。
	Device string
	Inode  uint64
	// EntryCount/TotalBytes 是盘点规模事实(条目数;常规文件字节和)。
	EntryCount int64
	TotalBytes int64
	// UIDs/GIDs 是盘点到的 POSIX 属主数字 ID 清单(升序去重;旧仓
	// sortedKeys 形态),供身份映射核查(谁的文件落进已导入空间)消费。
	UIDs []int
	GIDs []int
	// Complete 报告本次盘点是否完整结束:任何遍历错误、预算超限或
	// 取消都得到 false——fail closed,partial 从不等于成功。
	Complete bool
}

// ImportRecord 是一条 import_records 行:已导入目录的产品引用。
type ImportRecord struct {
	UID        string
	SpaceUID   string
	Provider   string
	Path       string
	Device     string
	Inode      uint64
	EntryCount int64
	TotalBytes int64
	UIDs       []int
	GIDs       []int
	CreatedAt  time.Time
}

// validateForJudge 冻结 Judge 的输入前提:路径形态合法、盘点完整、
// 身份对形状合法、规模非负。返回规范化的快照(路径 Clean、ID 清单
// 升序去重),非法输入 typed 拒绝——SCHEMA_INVALID 是调用方 bug,
// OBSERVATION_STALE 是不完整盘点(刷新后重扫,可重试)。
func validateForJudge(snap ImportSnapshot) (ImportSnapshot, error) {
	path, err := normalizeImportPath(snap.Path)
	if err != nil {
		return snap, err
	}
	snap.Path = path
	if !snap.Complete {
		return snap, errs.E(errs.CodeObservationStale,
			"import inventory scan did not complete; an incomplete scan proves nothing about the scope",
			"reason", ReasonInventoryIncomplete, "path", path)
	}
	if !validDeviceString(snap.Device) {
		return snap, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("import snapshot device %q is not a major:minor kernel identity", snap.Device),
			"field", "device")
	}
	if int64(snap.Inode) < 0 {
		return snap, errs.E(errs.CodeSchemaInvalid, "import snapshot inode must not be negative", "field", "inode")
	}
	if snap.EntryCount < 0 || snap.TotalBytes < 0 {
		return snap, errs.E(errs.CodeSchemaInvalid, "import snapshot counts must not be negative", "field", "entryCount")
	}
	snap.UIDs = canonicalIDs(snap.UIDs)
	snap.GIDs = canonicalIDs(snap.GIDs)
	return snap, nil
}

// validDeviceString 校验 "major:minor" 设备身份形态(与 devicesweep/hw
// 观察的 major:minor 拼写一致):两段非负十进制,仅此形态通过。
func validDeviceString(s string) bool {
	a, b, has := strings.Cut(s, ":")
	if !has {
		return false
	}
	major, err := strconv.ParseInt(a, 10, 64)
	if err != nil || major < 0 {
		return false
	}
	minor, err := strconv.ParseInt(b, 10, 64)
	return err == nil && minor >= 0
}

// canonicalIDs 升序去重一个数字 ID 清单(纯函数:落库形态与读取形态
// 都经它,inventory 的字典序即事实序)。
func canonicalIDs(ids []int) []int {
	if len(ids) == 0 {
		return nil
	}
	out := make([]int, len(ids))
	copy(out, ids)
	sort.Ints(out)
	w := 0
	for i, v := range out {
		if i == 0 || v != out[i-1] {
			out[w] = v
			w++
		}
	}
	return out[:w]
}

// joinIDs 把升序 ID 清单编码为逗号分隔定宽文本("" = 空清单;与旧仓
// import_inventory_scan.go 的 sortedKeys 陈述形态同形)。
func joinIDs(ids []int) string {
	parts := make([]string, len(ids))
	for i, v := range ids {
		parts[i] = strconv.Itoa(v)
	}
	return strings.Join(parts, ",")
}

// splitIDs 是 joinIDs 的逆;畸形 token(非整数)是损坏行,fail closed。
func splitIDs(s string) ([]int, error) {
	if s == "" {
		return nil, nil
	}
	parts := strings.Split(s, ",")
	out := make([]int, 0, len(parts))
	for _, p := range parts {
		v, err := strconv.Atoi(p)
		if err != nil {
			return nil, errsInternal(fmt.Sprintf("storage: import inventory has malformed id token %q", p))
		}
		out = append(out, v)
	}
	return out, nil
}

// JudgeImport 是导入的第二段(判定落账):在单一写事务内消费 Prepare
// 产出的快照,落 storage_spaces(产品身份,External/Unknown 起步——
// 导入≠纳管,§4.1 四件事四种授权)与 import_records(后端绑定事实),
// 并把意图 CAS 到 SETTLED。事务体零宿主 I/O:全部输入来自快照与
// 事务内 SQL 读取(NX-0439 相分离)。
//
// 拒绝形状(全部 typed,零落行):
//   - 快照不完整 → OBSERVATION_STALE(INVENTORY_INCOMPLETE,重扫后可重试);
//   - 快照路径≠意图路径 → SCHEMA_INVALID(SNAPSHOT_PATH_MISMATCH);
//   - 意图不存在 → NOT_FOUND;意图非 OPEN → OPERATION_IN_PROGRESS;
//   - 路径/身份已被导入 → IMPORT_BLOCKED(ALREADY_IMPORTED /
//     IDENTITY_ALREADY_IMPORTED——重复导入被挡,含同身份换路径);
//   - 空间名冲突 → ALREADY_EXISTS(产品重名,调用方改名重提)。
//
// 任何拒绝都回滚整个事务:意图留在 OPEN(在途可 Abandon),不落半行。
func JudgeImport(ctx context.Context, db ControlDB, intentUID, name string, snap ImportSnapshot) (ImportRecord, Space, error) {
	name = strings.TrimSpace(name)
	if name == "" {
		return ImportRecord{}, Space{}, errs.E(errs.CodeSchemaInvalid,
			"import requires a product space name", "field", "name")
	}
	snap, err := validateForJudge(snap)
	if err != nil {
		return ImportRecord{}, Space{}, err
	}
	var record ImportRecord
	var space Space
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		// (1) 意图必须存在且处于 OPEN:落账是一次性 CAS,不存在对
		//     SETTLED/ABANDONED 意图的二次结算。
		intent, err := getImportIntentTx(ctx, tx, intentUID)
		if errs.Is(err, errs.CodeNotFound) {
			return err
		}
		if err != nil {
			return fmt.Errorf("storage: judge import: load intent: %w", err)
		}
		if intent.State != ImportStateOpen {
			return errs.E(errs.CodeOperationInProgress,
				fmt.Sprintf("import intent %s is %s: only an open intent can be judged", intent.UID, intent.State),
				"uid", intent.UID, "state", intent.State)
		}
		// (2) 快照与意图逐字对应:盘点 Prepare 的目录必须就是登记
		//     意图的目录(把别的目录的扫描结果落给本意图是调用方
		//     bug,拒绝)。
		if snap.Path != intent.Path {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("import snapshot path %q does not match intent path %q", snap.Path, intent.Path),
				"reason", ReasonSnapshotPathMismatch, "intent", intent.UID)
		}
		// (3) 占用检查(与 OpenImportIntent 的 path 探针同构,在
		//     同一事务快照内进行):同路径/同身份重复导入被挡。
		takenID, qErr := opdb.New(sqlite.ReadOnly{Querier: tx}).GetImportRecordIDByPath(ctx, snap.Path)
		if qErr == nil {
			return importBlocked(ReasonAlreadyImported,
				fmt.Sprintf("path %s is already imported", snap.Path), "record", takenID)
		}
		if !errors.Is(qErr, sql.ErrNoRows) {
			return fmt.Errorf("storage: judge import: probe record by path: %w", qErr)
		}
		takenID, qErr = opdb.New(sqlite.ReadOnly{Querier: tx}).GetImportRecordIDByIdentity(ctx, opdb.GetImportRecordIDByIdentityParams{
			Device: snap.Device, Inode: int64(snap.Inode),
		})
		if qErr == nil {
			return importBlocked(ReasonIdentityAlreadyImported,
				fmt.Sprintf("directory %s:%d is already imported", snap.Device, snap.Inode),
				"record", takenID, "hint", "the same directory at a new path is the same object")
		}
		if !errors.Is(qErr, sql.ErrNoRows) {
			return fmt.Errorf("storage: judge import: probe record by identity: %w", qErr)
		}
		// (4) 产品身份:导入创建 External/Unknown 空间(§3.2:External
		//     =只观察不动后端;纳管是后续显式授权,只经采纳腿
		//     adoptSpaceTx)。spec.validate() 是词汇冻结的必经门(与
		//     CreateSpace 同一构造路径)。
		spec, err := SpaceSpec{Name: name}.validate()
		if err != nil {
			return err
		}
		space, err = createSpaceTx(ctx, tx, spec)
		if err != nil {
			return err
		}
		// (5) 后端绑定事实:路径(访问位置)+ inode 身份对 + 盘点
		//     规模与属主清单。
		created := time.Now().UTC()
		record = ImportRecord{
			UID:        ids.NewUID("impr-"),
			SpaceUID:   space.UID,
			Provider:   intent.Provider,
			Path:       snap.Path,
			Device:     snap.Device,
			Inode:      snap.Inode,
			EntryCount: snap.EntryCount,
			TotalBytes: snap.TotalBytes,
			UIDs:       snap.UIDs,
			GIDs:       snap.GIDs,
			CreatedAt:  created,
		}
		n, err := opdb.New(tx).InsertImportRecord(ctx, opdb.InsertImportRecordParams{
			ID: record.UID, SpaceID: record.SpaceUID, Provider: record.Provider, Path: record.Path,
			Device: record.Device, Inode: int64(record.Inode), EntryCount: record.EntryCount,
			TotalBytes: record.TotalBytes, UidInventory: joinIDs(record.UIDs),
			GidInventory: joinIDs(record.GIDs), CreatedAt: jsonx.FormatTime(created),
		})
		if err != nil {
			// 竞态兜底:并发赢家已落同 path/同身份记录。
			return sqlite.MapUnique(err,
				fmt.Sprintf("path %s (identity %s:%d) is already imported", record.Path, record.Device, record.Inode))
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("storage: insert import record affected %d rows, want 1", n))
		}
		persisted, err := getImportByPath(ctx, tx, record.Path)
		if err != nil {
			return fmt.Errorf("storage: observe inserted import record: %w", err)
		}
		if !sameImportRecord(record, persisted) {
			return errsInternal(fmt.Sprintf("storage: inserted import record %s did not persist the accepted values", record.UID))
		}
		// (6) 意图结算:OPEN → SETTLED + 回填 record_id,同一事务。
		settledAt := jsonx.FormatTime(created)
		n, err = opdb.New(tx).UpdateImportIntentSettledCAS(ctx, opdb.UpdateImportIntentSettledCASParams{
			State: ImportStateSettled, RecordID: record.UID, UpdatedAt: settledAt,
			ID: intent.UID, ExpectedState: ImportStateOpen,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("storage: settle import intent affected %d rows, want 1", n))
		}
		settled, err := getImportIntentTx(ctx, tx, intent.UID)
		if err != nil {
			return fmt.Errorf("storage: observe settled import intent: %w", err)
		}
		if settled.State != ImportStateSettled || settled.RecordID != record.UID || !settled.UpdatedAt.Equal(created) {
			return errsInternal(fmt.Sprintf("storage: settled import intent %s did not persist the accepted values", intent.UID))
		}
		return nil
	})
	if err != nil {
		return ImportRecord{}, Space{}, err
	}
	return record, space, nil
}

// GetImportByPath loads the import record for a path; a missing row is
// typed NOT_FOUND.
func GetImportByPath(ctx context.Context, db ControlDB, path string) (ImportRecord, error) {
	path, err := normalizeImportPath(path)
	if err != nil {
		return ImportRecord{}, err
	}
	var out ImportRecord
	err = db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = getImportByPath(ctx, q, path)
		return err
	})
	return out, err
}

// GetImportBySpace loads the import record that created a space; a
// missing row is typed NOT_FOUND.
func GetImportBySpace(ctx context.Context, db ControlDB, spaceUID string) (ImportRecord, error) {
	var out ImportRecord
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = getImportBySpace(ctx, q, spaceUID)
		return err
	})
	return out, err
}

// ListImportRecords returns every import in deterministic order.
func ListImportRecords(ctx context.Context, db ControlDB) ([]ImportRecord, error) {
	var out []ImportRecord
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		out, err = listImportRecords(ctx, q)
		return err
	})
	return out, err
}

// ListImportIntents returns every import intent in deterministic order
// (在途与历史意图都在:OPEN 行就是待清理的 orphan 义务)。
func ListImportIntents(ctx context.Context, db ControlDB) ([]ImportIntent, error) {
	var out []ImportIntent
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListImportIntents(ctx)
		if err != nil {
			return fmt.Errorf("storage: list import intents: %w", err)
		}
		for _, row := range rows {
			i, err := importIntentFromValues(row.Uid, row.Provider, row.Path, row.State, row.RecordID, row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, i)
		}
		return nil
	})
	return out, err
}

func getImportByPath(ctx context.Context, q sqlite.Querier, path string) (ImportRecord, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetImportRecordByPath(ctx, path)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportRecord{}, errs.E(errs.CodeNotFound, "import record not found")
	}
	if err != nil {
		return ImportRecord{}, fmt.Errorf("storage: get import record by path: %w", err)
	}
	return importRecordFromValues(row.Uid, row.SpaceUid, row.Provider, row.Path, row.Device, row.Inode,
		row.EntryCount, row.TotalBytes, row.UidInventory, row.GidInventory, row.CreatedAt)
}

func getImportBySpace(ctx context.Context, q sqlite.Querier, spaceUID string) (ImportRecord, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetImportRecordBySpace(ctx, spaceUID)
	if errors.Is(err, sql.ErrNoRows) {
		return ImportRecord{}, errs.E(errs.CodeNotFound, "import record not found")
	}
	if err != nil {
		return ImportRecord{}, fmt.Errorf("storage: get import record by space: %w", err)
	}
	return importRecordFromValues(row.Uid, row.SpaceUid, row.Provider, row.Path, row.Device, row.Inode,
		row.EntryCount, row.TotalBytes, row.UidInventory, row.GidInventory, row.CreatedAt)
}

func listImportRecords(ctx context.Context, q sqlite.Querier) ([]ImportRecord, error) {
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListImportRecords(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage: list import records: %w", err)
	}
	var out []ImportRecord
	for _, row := range rows {
		r, err := importRecordFromValues(row.Uid, row.SpaceUid, row.Provider, row.Path, row.Device, row.Inode,
			row.EntryCount, row.TotalBytes, row.UidInventory, row.GidInventory, row.CreatedAt)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, nil
}

// importRecordFromValues 显式映射生成查询的列;畸形盘点值或时间戳表示损坏行。
func importRecordFromValues(uid, spaceUID, provider, path, device string, inode, entries, bytes int64, uidInv, gidInv, created string) (ImportRecord, error) {
	r := ImportRecord{UID: uid, SpaceUID: spaceUID, Provider: provider, Path: path,
		Device: device, EntryCount: entries, TotalBytes: bytes}
	r.Inode = uint64(inode)
	var err error
	if r.UIDs, err = splitIDs(uidInv); err != nil {
		return ImportRecord{}, fmt.Errorf("storage: import record %s uid inventory: %w", r.UID, err)
	}
	if r.GIDs, err = splitIDs(gidInv); err != nil {
		return ImportRecord{}, fmt.Errorf("storage: import record %s gid inventory: %w", r.UID, err)
	}
	if r.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return ImportRecord{}, errsInternal(fmt.Sprintf("storage: import record %s has corrupt created_at %q", r.UID, created))
	}
	return r, nil
}

func sameImportRecord(want, got ImportRecord) bool {
	return want.UID == got.UID && want.SpaceUID == got.SpaceUID && want.Provider == got.Provider &&
		want.Path == got.Path && want.Device == got.Device && want.Inode == got.Inode &&
		want.EntryCount == got.EntryCount && want.TotalBytes == got.TotalBytes &&
		intSlicesEqual(want.UIDs, got.UIDs) && intSlicesEqual(want.GIDs, got.GIDs) && want.CreatedAt.Equal(got.CreatedAt)
}

func intSlicesEqual(a, b []int) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
