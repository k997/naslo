package recovery

// inventory.go — 检查/盘点面(票面第 1 件「检查安装:库存在性分类」,
// 也是「恢复前 dry-run 盘点报告」):对数据目录做零写入的只读盘点。
//
// 控制库分类与 sqlite.Open/migrate 的拒绝分支一一对应(同一把尺子的
// 只读投影,开库会建库所以这里只用 OpenReadOnlyFile):absent /
// no-schema(异库或半截 bootstrap) / bootstrap-interrupted / unreadable
// / schema-newer / schema-older / current(附完整性+外键结论)。

import (
	"context"
	"fmt"
	"os"
	"path/filepath"

	"naslo/internal/configarchive"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/migrations"
	"naslo/internal/sqlite/opdb"
)

// DBClass 是控制库存在性分类词汇。
type DBClass string

const (
	// DBClassAbsent:文件不存在(数据目录空或未首装)。
	DBClassAbsent DBClass = "absent"
	// DBClassNoSchema:文件在、能打开、但没有 nas_meta 而有其他对象
	// ——异库或外部文件,拒绝触碰(与 migrate 的异库拒绝同分支)。
	DBClassNoSchema DBClass = "no-schema"
	// DBClassBootstrapInterrupted:nas_meta 在但没有版本行——中断的
	// bootstrap,恢复是人的决定(recovery 面之外:用归档替库)。
	DBClassBootstrapInterrupted DBClass = "bootstrap-interrupted"
	// DBClassUnreadable:驱动拒绝打开(损坏)。
	DBClassUnreadable DBClass = "unreadable"
	// DBClassNewer:schema 版本超过本二进制(降级不支持)。
	DBClassNewer DBClass = "schema-newer"
	// DBClassOlder:schema 版本落后本二进制(用匹配版本恢复)。
	DBClassOlder DBClass = "schema-older"
	// DBClassCurrent:版本与本二进制一致(可恢复基线;附完整性结论)。
	DBClassCurrent DBClass = "current"
)

// DBStatus 是控制库的一份只读体检结论。
type DBStatus struct {
	Class         DBClass `json:"class"`
	Detail        string  `json:"detail,omitempty"`
	SchemaVersion int64   `json:"schemaVersion,omitempty"`
	BinaryVersion int64   `json:"binaryVersion"`
	Incarnation   string  `json:"incarnation,omitempty"`
	Integrity     string  `json:"integrity,omitempty"` // current 时:ok | 有界违规
	ForeignKeys   string  `json:"foreignKeys,omitempty"`
}

// FileFact 是一个权威态成员的盘点事实。
type FileFact struct {
	Name    string `json:"name"` // 相对 dataDir(正斜杠词汇)
	Kind    string `json:"kind"` // file | dir
	Role    string `json:"role"`
	Note    string `json:"note"`
	Present bool   `json:"present"`
	Size    int64  `json:"size,omitempty"`
	Mode    string `json:"mode,omitempty"`
}

// Report 是一次数据目录盘点(dry-run,零写入)。
type Report struct {
	DataDir     string     `json:"dataDir"`
	DataDirMode string     `json:"dataDirMode"`
	DB          DBStatus   `json:"controlDb"`
	Files       []FileFact `json:"files"`
}

// Inventory 盘点数据目录:控制库分类 + 权威态成员逐一如实。绝不写入
// (盘点对象可能是待恢复的现场;盘点本身必须无副作用)。
func Inventory(dataDir string) (Report, error) {
	info, err := os.Stat(dataDir)
	if err != nil {
		return Report{}, err
	}
	inv := Report{DataDir: dataDir, DataDirMode: info.Mode().String()}
	inv.DB = classifyControlDB(context.Background(), dbPath(dataDir))
	for _, m := range authoritativeMembers() {
		inv.Files = append(inv.Files, statMember(dataDir, m))
	}
	return inv, nil
}

// statMember 观察一个成员(只读)。
func statMember(dataDir string, m memberFact) FileFact {
	fact := FileFact{Name: m.Name, Kind: m.Kind, Role: m.Role, Note: m.Note}
	p := filepath.Join(dataDir, filepath.FromSlash(m.Name))
	info, err := os.Lstat(p)
	if err != nil {
		return fact
	}
	fact.Present = true
	fact.Size = info.Size()
	fact.Mode = info.Mode().String()
	return fact
}

// classifyControlDB 是库存在性分类(只读;分支与 migrate 拒绝面一一
// 对应,同一分类下 nasd 开库的拒绝语义见 internal/sqlite)。
func classifyControlDB(ctx context.Context, path string) DBStatus {
	status := DBStatus{BinaryVersion: migrations.CurrentVersion()}
	if _, err := os.Stat(path); err != nil {
		if os.IsNotExist(err) {
			status.Class = DBClassAbsent
			status.Detail = "control database file does not exist"
			return status
		}
		status.Class = DBClassUnreadable
		status.Detail = "stat failed: " + err.Error()
		return status
	}
	q, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		status.Class = DBClassUnreadable
		status.Detail = "driver refused to open: " + err.Error()
		return status
	}
	defer func() { _ = q.Close() }()

	meta, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetNasMetaFacts(ctx)
	if err != nil {
		// 没有 nas_meta:异库(有对象)、半截 bootstrap(无对象或 meta
		// 表在但无行)——按 migrate 的探针形状细分。探针边界单列
		// (classifyNoMetaDB):钉测经 sqlite.Querier 缝注入探针失败
		// (naslo-h3cee①)。
		return classifyNoMetaDB(ctx, q, status)
	}
	version, incarnation := meta.SchemaVersion, meta.DbIncarnation
	status.SchemaVersion = version
	status.Incarnation = incarnation
	current := migrations.CurrentVersion()
	switch {
	case version > current:
		status.Class = DBClassNewer
		status.Detail = "schema newer than this binary; downgrade unsupported"
		return status
	case version < current:
		status.Class = DBClassOlder
		status.Detail = "schema older than this binary; restore it with the matching binary version"
		return status
	}
	status.Class = DBClassCurrent
	// current 附加完整性结论(只读 PRAGMA;违规有界——有界列出与归档
	// 闸同一把尺子,configarchive.BoundedLines)。
	status.Integrity = "ok"
	if v, err := integrityViolations(ctx, q); err != nil {
		status.Integrity = "error: " + err.Error()
	} else if len(v) > 0 {
		status.Integrity = configarchive.BoundedLines(v)
	}
	status.ForeignKeys = "ok"
	if v, err := foreignKeyViolations(ctx, q); err != nil {
		status.ForeignKeys = "error: " + err.Error()
	} else if len(v) > 0 {
		status.ForeignKeys = configarchive.BoundedLines(v)
	}
	return status
}

// classifyNoMetaDB 是 GetNasMetaFacts 缺席时的细分(与 migrate 的探针
// 形状一一对应):sqlite_master 运行时探测——这里要识别缺 schema、异库
// 及中断 bootstrap,包括没有 Naslo 表的数据库,不能用当前 schema 编译期
// 查询代替。两个探针任一失败都是证据通道失效,归 Unreadable——探针失败
// 不得当作「异库」继续分类(纪律 5:读失败不得当作没有;naslo-h3cee①)。
func classifyNoMetaDB(ctx context.Context, q sqlite.Querier, status DBStatus) DBStatus {
	var objects int
	if perr := q.QueryRowContext(ctx,
		"SELECT count(*) FROM sqlite_master WHERE type IN ('table','view') AND name NOT LIKE 'sqlite_%'",
	).Scan(&objects); perr != nil {
		status.Class = DBClassUnreadable
		status.Detail = "probe failed: " + perr.Error()
		return status
	}
	var metaTables int
	if merr := q.QueryRowContext(ctx,
		"SELECT count(*) FROM sqlite_master WHERE type = 'table' AND name = 'nas_meta'",
	).Scan(&metaTables); merr != nil {
		status.Class = DBClassUnreadable
		status.Detail = "nas_meta probe failed: " + merr.Error()
		return status
	}
	switch {
	case metaTables > 0:
		status.Class = DBClassBootstrapInterrupted
		status.Detail = "nas_meta exists but records no version row (interrupted bootstrap)"
	case objects > 0:
		status.Class = DBClassNoSchema
		status.Detail = "database exists but carries no nas_meta schema"
	default:
		status.Class = DBClassNoSchema
		status.Detail = "database exists but has no schema"
	}
	return status
}

// integrityViolations 收敛 PRAGMA integrity_check 的非 ok 行。
func integrityViolations(ctx context.Context, q sqlite.Querier) ([]string, error) {
	rows, err := q.QueryContext(ctx, "PRAGMA integrity_check")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var line string
		if err := rows.Scan(&line); err != nil {
			return nil, err
		}
		if line != "ok" {
			out = append(out, line)
		}
	}
	return out, rows.Err()
}

// foreignKeyViolations 收敛 PRAGMA foreign_key_check 的违规四元组。
func foreignKeyViolations(ctx context.Context, q sqlite.Querier) ([]string, error) {
	rows, err := q.QueryContext(ctx, "PRAGMA foreign_key_check")
	if err != nil {
		return nil, err
	}
	defer func() { _ = rows.Close() }()
	var out []string
	for rows.Next() {
		var table, parent string
		var rowid, fkid int64
		if err := rows.Scan(&table, &rowid, &parent, &fkid); err != nil {
			return nil, err
		}
		out = append(out, fmt.Sprintf("%s row %d references missing %s (fk %d)", table, rowid, parent, fkid))
	}
	return out, rows.Err()
}
