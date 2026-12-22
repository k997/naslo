package sqlite

// ReadOnly 把读池的 Querier(两方法只读面)适配成 sqlc 生成的 DBTX
// (四方法面):查询原样转发,写与预编译一律 typed INTERNAL 拒绝——把
// 生成的 Queries 交给读池句柄,也不会把 query_only 池变成写者
// (naslo-3ny;形态与试点 naslo-xkn 的 ReadOnlyDBTX 一致,产品化后服务
// 所有按此纪律生成的查询包)。零值只作类型参数用,构造请用
// ReadOnly{Querier: q}。

import (
	"context"
	"database/sql"

	"naslo/internal/errs"
)

// ReadOnly wraps a Querier and satisfies any sqlc-generated DBTX.
type ReadOnly struct{ Querier }

// ExecContext refuses every write on the read pool.
func (ReadOnly) ExecContext(ctx context.Context, query string, args ...any) (sql.Result, error) {
	return nil, errs.E(errs.CodeInternal, "sqlite: ExecContext is not allowed on the read pool")
}

// PrepareContext refuses statement preparation on the read pool.
func (ReadOnly) PrepareContext(ctx context.Context, query string) (*sql.Stmt, error) {
	return nil, errs.E(errs.CodeInternal, "sqlite: PrepareContext is not allowed on the read pool")
}
