package sqlite

// ReadOnly 适配器的拒绝语义钉测(naslo-3ny):读池面经适配器喂给生成的
// Queries 后,写与预编译仍必须 typed INTERNAL 拒绝——查询转发由消费方
// (internal/operation)的全部 Read 回调测试实证。

import (
	"context"
	"errors"
	"testing"

	"naslo/internal/errs"
)

func TestReadOnlyRefusesWritesAndPrepare(t *testing.T) {
	ro := ReadOnly{}

	_, err := ro.ExecContext(context.Background(), "DELETE FROM operations")
	var execErr *errs.Error
	if !errors.As(err, &execErr) || execErr.Code != errs.CodeInternal {
		t.Fatalf("ExecContext refusal err = %v, want typed INTERNAL", err)
	}

	_, err = ro.PrepareContext(context.Background(), "SELECT 1")
	var prepErr *errs.Error
	if !errors.As(err, &prepErr) || prepErr.Code != errs.CodeInternal {
		t.Fatalf("PrepareContext refusal err = %v, want typed INTERNAL", err)
	}
}
