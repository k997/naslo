package sync

// endpoints_credential_destroy_test.go — 删除端点同事务销毁密封凭据的
// 竖切钉测(naslo-ggo4):v1 的「行删除不回删密封 blob,材料以孤儿信封
// 永存」裁决由本票收回。验收形状:真实密封设施(identity secret store,
// 真 master key 真 secret_blobs 行)登记端点 → 删除端点 → 库内信封行与
// 端点行同事务消失,产品开封路径按 NOT_FOUND 拒绝;二次删除 NOT_FOUND;
// 「端点已删、材料还在」在库内不可表示。
//
// 密封机制本身是 identity 域的事(endpoints_test.go 头注同裁决)——本
// 文件用真 identity.SealSecret/OpenSecret 只为钉「行删=信封删」的同生
// 共死,不复刻密封语义断言。

import (
	"context"
	"database/sql"
	"errors"
	"path/filepath"
	"testing"

	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
	"naslo/internal/testutil"
)

// sealOpenAdapter 是真密封设施上的 CredentialSealer 适配(生产
// syncSealer 的测试同形;purpose 与生产同词)。
type sealOpenAdapter struct {
	db *sqlite.DB
	mk *identity.MasterKey
}

func (s sealOpenAdapter) Seal(ctx context.Context, ref, purpose string, plaintext []byte) error {
	_, err := identity.SealSecret(ctx, s.db, s.mk, ref, purpose, plaintext)
	return err
}

func (s sealOpenAdapter) Open(ctx context.Context, ref, purpose string) ([]byte, error) {
	return identity.OpenSecret(ctx, s.db, s.mk, ref, purpose)
}

func mustTestMasterKey(t *testing.T) *identity.MasterKey {
	t.Helper()
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(t.TempDir(), identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	return mk
}

// TestDeleteEndpointDestroysSealedCredentialAtomically — 票面验收竖切。
func TestDeleteEndpointDestroysSealedCredentialAtomically(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenControlClone(t)
	mk := mustTestMasterKey(t)
	sealer := sealOpenAdapter{db: db, mk: mk}

	store := NewEndpointStore(db)
	rec, err := store.CreateEndpoint(ctx, sealer, endpointTestSpec())
	if err != nil {
		t.Fatalf("create with the real sealing facility: %v", err)
	}
	// 前置事实:登记后信封在库,产品开封路径可达(证明材料真的进过库,
	// 后面的消失不是空对空)。
	if _, err := identity.OpenSecret(ctx, db, mk, rec.CredentialRef, PurposeSFTPCredential); err != nil {
		t.Fatalf("the sealed credential must be openable while the endpoint exists: %v", err)
	}

	if err := store.DeleteEndpoint(ctx, rec.UID); err != nil {
		t.Fatalf("delete: %v", err)
	}

	// 行已删:CAS 语义的 NOT_FOUND。
	if _, err := store.GetEndpoint(ctx, rec.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("the deleted endpoint must answer typed NOT_FOUND, got %v", err)
	}
	// 信封同事务消失:存储级行读回 ErrNoRows。
	err = db.Read(ctx, func(q sqlite.Querier) error {
		_, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetSecret(ctx, rec.CredentialRef)
		return err
	})
	if !errors.Is(err, sql.ErrNoRows) {
		t.Fatalf("the sealed envelope row must be gone in the same transaction, got %v", err)
	}
	// 产品开封路径:NOT_FOUND(缺 ref),不是坏信封/错钥匙的词。
	if _, err := identity.OpenSecret(ctx, db, mk, rec.CredentialRef, PurposeSFTPCredential); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("opening the destroyed credential must refuse typed NOT_FOUND, got %v", err)
	}

	// 二次删除:未知 UID typed NOT_FOUND(幂等拒绝,不静默成功)。
	if err := store.DeleteEndpoint(ctx, rec.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("the second delete must refuse typed NOT_FOUND, got %v", err)
	}
}

// TestDeleteEndpointToleratesLegacyAbsentEnvelope — 域面对「信封本就缺
// 席」的既有行照常删除(终态一致:行与信封都不在),不因销毁撞空而拒
// 绝——端点删除的资源事实不依赖信封的在场性;销毁的证成来自读回的
// 缺席,不来自删除动作的影响行数。
func TestDeleteEndpointToleratesLegacyAbsentEnvelope(t *testing.T) {
	ctx := context.Background()
	db := testutil.OpenControlClone(t)
	store := NewEndpointStore(db)
	rec, err := store.CreateEndpoint(ctx, sealOpenAdapter{db: db, mk: mustTestMasterKey(t)}, endpointTestSpec())
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		return opdb.New(tx).DeleteSecret(ctx, rec.CredentialRef)
	})
	if err != nil {
		t.Fatalf("simulate the absent envelope: %v", err)
	}
	if err := store.DeleteEndpoint(ctx, rec.UID); err != nil {
		t.Fatalf("endpoint deletion must not depend on envelope presence, got %v", err)
	}
	if _, err := store.GetEndpoint(ctx, rec.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("the endpoint must be gone, got %v", err)
	}
}
