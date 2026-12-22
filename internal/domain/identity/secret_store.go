package identity

// 密封 blob 的持久化面（naslo-ak4）。存储形态取舍：密封数据经注入的
// ControlDB（方法集 = naslo/internal/sqlite.DB，与 principal.go 同一消费侧
// 小接口模式）落控制库；master key 在 0600 受限文件——密钥与密封数据分离
// 保存（architecture.md §12），两个存储面互不依赖。表由 v004 迁移按下面
// 的契约建立（契约已兑现：migrations/v004_operations.go）。
//
//	v004 表契约（secret_blobs）：
//	  secret_uid     TEXT PRIMARY KEY  -- 密封 ref（调用方铸造，如 "sec-…"）
//	  purpose        TEXT NOT NULL     -- 用途（同时绑进信封 AD，不可变）
//	  version        INTEGER NOT NULL  -- 每次重封 +1（绑进 AD 防跨版重放）
//	  key_generation INTEGER NOT NULL  -- 包装密文的 master key 轮换代次
//	  envelope       BLOB NOT NULL     -- secret_material.go 的双层信封
//	  updated_at     TEXT NOT NULL     -- jsonx 定宽 UTC
//
// 纪律：CRUD 走 Mutate/Read；写后 RowsAffected 两段式；GCM 密封在写事务内
// 完成是有意的——版本号必须与 AD 绑定在同一事务内一致，且 64KiB 上限内的
// GCM 是微秒级操作，不属于「昂贵计算不进写事务」的 Argon2/大哈希类。
// 明文与密钥材料永不进错误消息或日志；错误只带 ref 等元数据。

import (
	"bytes"
	"context"
	"database/sql"
	"errors"
	"fmt"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// SecretBlob is one sealed secret as persisted: metadata plus the sealed
// envelope. The envelope bytes are the ONLY material-bearing field — every
// other column is metadata, so a projection over this shape can never leak
// plaintext (材料不可经元数据投影).
type SecretBlob struct {
	UID string
	// Purpose is the declared use of the secret. It is metadata here and
	// load-bearing inside the envelope AD: opening under any other purpose
	// refuses (purpose 绑进 AD 故不可变).
	Purpose string
	// Version is the secret's own material version (bumped on every re-seal),
	// bound into the envelope AD.
	Version int64
	// KeyGeneration is the master-key generation that wrapped this envelope.
	// Rotation is not implemented (登记待办): a record whose generation does
	// not match the loaded master key refuses closed.
	KeyGeneration int64
	// Envelope is the sealed two-layer envelope from secret_material.go.
	Envelope []byte
	// UpdatedAt is the last write, jsonx canonical UTC.
	UpdatedAt time.Time
}

// Login-credential sealed-blob refs (naslo-avp 契约,naslo-hatx 提升到本包
// 作唯一事实源):同一主体同一材料永远同一确定性 ref,重密封即版本 +1
// (水位推进靠它)。构造原先散在 auth 包(dbstore.go),而主体删除面
// (deletePrincipalTx)与凭据行同事务销毁这三枚 blob——auth 包 import 本
// 包,ref 词表留在 auth 会造成反向依赖,故提升;auth 包私有构造经别名
// 委派到这里,两处永远讲同一套 ref。
func PasswordSecretRef(uid string) string    { return "auth/password/" + uid }
func TOTPSecretRef(uid string) string        { return "auth/totp/" + uid }
func TOTPPendingSecretRef(uid string) string { return "auth/totpPending/" + uid }

// SealSecret seals plaintext under mk and upserts it as the newest version
// of ref inside one write transaction. The version sealed into the AD is
// read inside the transaction (existing + 1, first write = 1), so the AD
// binding and the stored row can never disagree. Re-sealing replaces the
// stored envelope; the old version is not retained by this surface. Rows
// affected 两段式：err 先上抛，n != 1 是不变量破坏。
func SealSecret(ctx context.Context, db ControlDB, mk *MasterKey, ref, purpose string, plaintext []byte) (SecretBlob, error) {
	if ref == "" {
		return SecretBlob{}, errs.E(errs.CodeSchemaInvalid, "identity: sealed secret requires a ref", "field", "ref")
	}
	if purpose == "" {
		return SecretBlob{}, errs.E(errs.CodeSchemaInvalid, "identity: sealed secret requires a purpose", "field", "purpose")
	}
	if mk == nil {
		return SecretBlob{}, errsInternal("identity: seal secret without a master key")
	}
	var out SecretBlob
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		current, err := opdb.New(tx).GetSecretVersion(ctx, ref)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			current = 0 // first version
		case err != nil:
			return fmt.Errorf("identity: read sealed secret version: %w", err)
		}
		version := current + 1
		envelope, err := mk.Seal(plaintext, ref, version, purpose)
		if err != nil {
			return err
		}
		now := time.Now()
		updatedAt := jsonx.FormatTime(now)
		n, err := opdb.New(tx).UpsertSecret(ctx, opdb.UpsertSecretParams{
			SecretUid: ref, Purpose: purpose, Version: version,
			KeyGeneration: mk.Generation(), Envelope: envelope, UpdatedAt: updatedAt,
		})
		if err != nil {
			return fmt.Errorf("identity: upsert sealed secret: %w", err)
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("identity: upsert sealed secret affected %d rows, want 1", n))
		}
		persisted, err := opdb.New(tx).GetSecret(ctx, ref)
		if err != nil {
			return fmt.Errorf("identity: read sealed secret after upsert: %w", err)
		}
		if persisted.SecretUid != ref || persisted.Purpose != purpose || persisted.Version != version ||
			persisted.KeyGeneration != mk.Generation() || !bytes.Equal(persisted.Envelope, envelope) ||
			persisted.UpdatedAt != updatedAt {
			return errsInternal("identity: sealed secret differs from its transactional readback")
		}
		persistedUpdatedAt, err := jsonx.ParseTime(persisted.UpdatedAt)
		if err != nil {
			return errsInternal(fmt.Sprintf("identity: sealed secret %s has corrupt updated_at %q", ref, persisted.UpdatedAt))
		}
		out = SecretBlob{
			UID: persisted.SecretUid, Purpose: persisted.Purpose, Version: persisted.Version,
			KeyGeneration: persisted.KeyGeneration, Envelope: persisted.Envelope, UpdatedAt: persistedUpdatedAt,
		}
		return nil
	})
	if err != nil {
		return SecretBlob{}, err
	}
	return out, nil
}

// OpenSecret loads ref's sealed envelope and opens it under the caller's
// declared purpose. Every refusal is fail-closed and typed: an unknown ref
// is NOT_FOUND; a generation mismatch (rotation unimplemented), a wrong
// purpose, a wrong master key and corrupt bytes are the same opaque
// SECRET_KEY_INVALID — the AEAD layer cannot distinguish them and neither
// does this surface. The returned plaintext is the caller's to handle; this
// package never retains it.
func OpenSecret(ctx context.Context, db ControlDB, mk *MasterKey, ref, purpose string) ([]byte, error) {
	if ref == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "identity: sealed secret requires a ref", "field", "ref")
	}
	if purpose == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "identity: sealed secret requires a purpose", "field", "purpose")
	}
	if mk == nil {
		return nil, errsInternal("identity: open secret without a master key")
	}
	var blob SecretBlob
	err := db.Read(ctx, func(q sqlite.Querier) error {
		stored, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetSecret(ctx, ref)
		switch {
		case errors.Is(err, sql.ErrNoRows):
			return errs.E(errs.CodeNotFound, "identity: no sealed secret under this ref", "ref", ref)
		case err != nil:
			return fmt.Errorf("identity: read sealed secret: %w", err)
		}
		blob = SecretBlob{
			UID: stored.SecretUid, Purpose: stored.Purpose, Version: stored.Version,
			KeyGeneration: stored.KeyGeneration, Envelope: stored.Envelope,
		}
		t, err := jsonx.ParseTime(stored.UpdatedAt)
		if err != nil {
			return errsInternal(fmt.Sprintf("identity: sealed secret %s has corrupt updated_at %q", ref, stored.UpdatedAt))
		}
		blob.UpdatedAt = t
		return nil
	})
	if err != nil {
		return nil, err
	}
	if blob.KeyGeneration != mk.Generation() {
		return nil, errs.E(CodeSecretKeyInvalid,
			fmt.Sprintf("identity: sealed secret %q is wrapped under master-key generation %d, this process holds generation %d; master-key rotation is not implemented", ref, blob.KeyGeneration, mk.Generation()),
			"ref", ref)
	}
	return mk.Open(blob.Envelope, ref, blob.Version, purpose)
}
