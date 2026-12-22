package sync

// endpoints_root_test.go — Root 存储词的准入形状门钉测(naslo-v6y 审查项):
// Root 是远端同步的根路径注册事实,生产消费点(providers/syncsftp
// transport.scopePath)只 TrimSpace 后拼接——域词表必须在登记面收口:
// 非空时必须绝对、无 ".." 段、无 NUL、≤4096 字节;空串是合法缺席
// ("" = 服务端默认目录,transport.go 头注钉死的既有语义)。

import (
	"context"
	"errors"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/testutil"
)

// TestCreateEndpointRootShapeGates:Root 形状门逐腿(相对/含 ../超长/NUL
// 各一,typed SCHEMA_INVALID + field=root)。
func TestCreateEndpointRootShapeGates(t *testing.T) {
	db := testutil.OpenControlClone(t)
	store := NewEndpointStore(db)
	sealer := newCountingSealer([]byte("x"))

	legs := []struct {
		name string
		root string
	}{
		{"relative root", "srv/data"},
		{"traversal root", "/srv/../etc"},
		{"overlong root", "/" + strings.Repeat("a", 4096)},
		{"NUL in root", "/srv/data\x00name"},
	}
	for _, leg := range legs {
		spec := endpointTestSpec()
		spec.Root = leg.root
		_, err := store.CreateEndpoint(context.Background(), sealer, spec)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
			t.Fatalf("%s: want typed SCHEMA_INVALID, got %v", leg.name, err)
		}
		if field := e.Details["field"]; field != "root" {
			t.Fatalf("%s: refusal field = %q, want \"root\" (envelope %v)", leg.name, field, e.Details)
		}
	}
}

// TestCreateEndpointRootAdmissibleShapes:合法形态过门——空串(服务端默认
// 目录语义)与常规绝对路径。
func TestCreateEndpointRootAdmissibleShapes(t *testing.T) {
	db := testutil.OpenControlClone(t)
	store := NewEndpointStore(db)
	sealer := newCountingSealer([]byte("x"))

	for _, root := range []string{"", "/srv/data"} {
		spec := endpointTestSpec()
		spec.Root = root
		rec, err := store.CreateEndpoint(context.Background(), sealer, spec)
		if err != nil {
			t.Fatalf("create with root %q: %v", root, err)
		}
		if rec.Root != root {
			t.Fatalf("root round-trip = %q, want %q", rec.Root, root)
		}
	}
}
