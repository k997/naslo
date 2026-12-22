package auth

// 凭据行的 SQL 面（naslo-avp）。控制库是凭据材料的唯一权威：每主体一行
// identity_credentials 句柄（migrations/v034 契约），材料本体逐条落 v004
// secret_blobs（identity.SealSecret/OpenSecret：确定性 ref + purpose 绑进
// 信封 AD），本表只持引用、永不持材料。纪律：CRUD 走 sqlite Mutate/Read；
// 写后 RowsAffected 两段式（err 先上抛，n!=1 按语义 typed）；时间戳
// jsonx 定宽 UTC；密封先于行写（孤儿 blob 无害，反序泄漏半态）。

import (
	"bytes"
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"strconv"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 三类材料的密封 ref 与 purpose(票面契约钉死):ref 是确定性的——同一
// 主体同一材料永远同一 ref,重密封即版本 +1(水位推进就靠它);purpose
// 同时是 secret_blobs 元数据与信封 AD 绑定,跨用途打开一律拒绝。
// ref 构造经 identity 包的单一事实源委派(naslo-hatx:deletePrincipalTx
// 与凭据行同事务销毁这三枚 blob,词表不能只留在本包)。
const (
	purposePassword    = "auth.password"
	purposeTOTP        = "auth.totp"
	purposeTOTPPending = "auth.totpPending"
)

func passwordRef(uid string) string    { return identity.PasswordSecretRef(uid) }
func totpRef(uid string) string        { return identity.TOTPSecretRef(uid) }
func totpPendingRef(uid string) string { return identity.TOTPPendingSecretRef(uid) }

// credentialRow 是 identity_credentials 一行的域视图。空串 TOTPRef/
// TOTPPendingRef 表示无对应因子记录（DB 侧 NULL）。
type credentialRow struct {
	UID            string
	Epoch          int64
	PasswordRef    string
	TOTPRef        string
	TOTPPendingRef string
	UpdatedAt      time.Time
}

// readCredentialRow loads one credential row; ok=false 是决定性的「无凭据」
// （无本地密码的主体没有本表行），读失败上抛由调用方 fail-closed。参数收
// identity.ControlDB(消费者侧小接口): EstablishDerivedCredentialAudited 的
// 事务内组合经 txControlDB 垫片复用同一读取(audit_tx.go,naslo-x1ir)。
func readCredentialRow(ctx context.Context, db identity.ControlDB, uid string) (credentialRow, bool, error) {
	var row credentialRow
	found := false
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		row, found, err = getCredentialRow(ctx, opdb.New(sqlite.ReadOnly{Querier: q}), uid)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("auth: read credential row: %w", err)
		}
		return nil
	})
	if err != nil {
		return credentialRow{}, false, err
	}
	return row, found, nil
}

func getCredentialRow(ctx context.Context, queries *opdb.Queries, uid string) (credentialRow, bool, error) {
	stored, err := queries.AuthGetCredential(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return credentialRow{}, false, nil
	}
	if err != nil {
		return credentialRow{}, false, err
	}
	updatedAt, err := jsonx.ParseTime(stored.UpdatedAt)
	if err != nil {
		return credentialRow{}, false, errs.E(errs.CodeInternal,
			fmt.Sprintf("auth: credential row %s has corrupt updated_at %q", uid, stored.UpdatedAt))
	}
	return credentialRow{
		UID: stored.PrincipalUid, Epoch: stored.CredentialEpoch, PasswordRef: stored.PasswordRef,
		TOTPRef: stored.TotpRef.String, TOTPPendingRef: stored.TotpPendingRef.String,
		UpdatedAt: updatedAt,
	}, true, nil
}

// readCredentialEpoch reports the principal's current credential epoch
// (0 when the principal has no credential row).
func readCredentialEpoch(ctx context.Context, db identity.ControlDB, uid string) (int64, error) {
	row, ok, err := readCredentialRow(ctx, db, uid)
	if err != nil || !ok {
		return 0, err
	}
	return row.Epoch, nil
}

// upsertCredentialPassword writes the password half of the credential row:
// first establishment inserts (epoch 1, no TOTP refs), a change updates the
// epoch/password_ref and PRESERVES the TOTP refs (改密不动第二因子).
// RowsAffected 两段式。
func upsertCredentialPassword(ctx context.Context, db identity.ControlDB, uid string, epoch int64, pwRef string, now time.Time) error {
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, existed, err := getCredentialRow(ctx, queries, uid)
		if err != nil {
			return err
		}
		updatedAt := jsonx.FormatTime(now)
		n, err := queries.AuthUpsertPasswordCredential(ctx, opdb.AuthUpsertPasswordCredentialParams{
			PrincipalUid: uid, CredentialEpoch: epoch, PasswordRef: pwRef, UpdatedAt: updatedAt,
		})
		if err != nil {
			return fmt.Errorf("auth: upsert credential row: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: upsert credential row affected %d rows, want 1", n))
		}
		stored, found, err := getCredentialRow(ctx, queries, uid)
		if err != nil {
			return err
		}
		wantTOTP, wantPending := "", ""
		if existed {
			wantTOTP, wantPending = before.TOTPRef, before.TOTPPendingRef
		}
		if !found || stored.UID != uid || stored.Epoch != epoch || stored.PasswordRef != pwRef ||
			stored.TOTPRef != wantTOTP || stored.TOTPPendingRef != wantPending ||
			stored.UpdatedAt != now.UTC() {
			return errs.E(errs.CodeInternal, "auth: credential password upsert read-back disagrees with accepted values; refusing",
				"uid", uid)
		}
		return nil
	})
}

// setPendingTOTPRef writes the pending-slot ref (enrollment begin). The row
// must already exist (the gate requires a local password credential) — a
// 0-row update is an invariant break, not a success.
func setPendingTOTPRef(ctx context.Context, db *sqlite.DB, uid, ref string, now time.Time) error {
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, found, err := getCredentialRow(ctx, queries, uid)
		if err != nil {
			return err
		}
		if !found {
			return errs.E(errs.CodeInternal, "auth: credential row missing before pending TOTP write; refusing", "uid", uid)
		}
		updatedAt := jsonx.FormatTime(now)
		n, err := queries.AuthSetPendingTOTP(ctx, opdb.AuthSetPendingTOTPParams{
			TotpPendingRef: sql.NullString{String: ref, Valid: true}, UpdatedAt: updatedAt, PrincipalUid: uid,
		})
		if err != nil {
			return fmt.Errorf("auth: update credential row: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "auth: update credential row affected rows != 1", "uid", uid)
		}
		stored, found, err := getCredentialRow(ctx, queries, uid)
		if err != nil {
			return err
		}
		if !found || stored.Epoch != before.Epoch || stored.PasswordRef != before.PasswordRef ||
			stored.TOTPRef != before.TOTPRef || stored.TOTPPendingRef != ref || stored.UpdatedAt != now.UTC() {
			return errs.E(errs.CodeInternal, "auth: pending TOTP credential read-back disagrees with accepted values; refusing", "uid", uid)
		}
		return nil
	})
}

// promoteTOTP commits the slot promotion in ONE write transaction with the
// epoch bump（文件店「槽位翻转与代次提升同一次重写落盘」的对应物）: active
// ref lands, pending slot clears. ACTIVE 记录的重密封骑在同一事务
// （naslo-pwtn）：activeRef 与既有 ACTIVE 记录共享确定性 ref，密封是按 ref
// 的版本替换——拆成两个事务时，行写失败会让 blob 已是新密钥而行保持旧
// epoch（旧 authenticator 全失效、未确认的新因子在『确认失败』下已生效）。
// 孤儿 blob 的无害性只对「行从未指向该材料」成立；共享 ref 下没有孤儿，
// 只有半态。范式同 EstablishDerivedCredentialAudited（txControlDB 垫片，
// credential.go）。epoch 是 CAS 写（naslo-mh2j）：prev 是调用方决策时读到
// 的代次（门槛/验证所依据的世界），UPDATE 带 AND credential_epoch=prev
// 期望值；并发凭据变更先赢时 0 行，typed 版本冲突上抛整支回滚——绝不把
// 两次变更坍缩成一次代次提升。返回落库的新代次 prev+1。同一事务内落一条
// credential.set 审计行（naslo-2ea0：确认绑定=建立第二因子凭据，近义映射见
// audit_tx.go；审计 INSERT 失败即本事务回滚，槽位不晋升。actor=uid：TOTP
// 管理面是纯自助面，api 会话门证明会话主体 == 目标 uid）。
func promoteTOTP(ctx context.Context, db *sqlite.DB, mk *identity.MasterKey, uid string, prev int64, activeRef string, now time.Time, active *totpRecord) (int64, error) {
	var epoch int64
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, found, err := getCredentialRow(ctx, queries, uid)
		if err != nil {
			return err
		}
		if !found {
			return errs.E(errs.CodeInternal, "auth: credential row missing before TOTP promotion; refusing", "uid", uid)
		}
		// 密封先于行写（dbstore.go 文件头纪律）；垫片让密封落在同一事务。
		if err := sealTOTPRecord(ctx, txControlDB{tx: tx}, mk, activeRef, purposeTOTP, active); err != nil {
			return err
		}
		epoch = prev + 1
		updatedAt := jsonx.FormatTime(now)
		n, err := queries.AuthPromoteTOTP(ctx, opdb.AuthPromoteTOTPParams{
			CredentialEpoch: epoch, TotpRef: sql.NullString{String: activeRef, Valid: true},
			UpdatedAt: updatedAt, PrincipalUid: uid, ExpectedEpoch: prev,
		})
		if err != nil {
			return fmt.Errorf("auth: update credential row: %w", err)
		}
		if n == 0 {
			return epochCASConflict(ctx, queries, uid, prev)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: update credential row of %s affected %d rows, want 1", uid, n))
		}
		stored, found, err := getCredentialRow(ctx, queries, uid)
		if err != nil {
			return err
		}
		if !found || stored.Epoch != epoch || stored.PasswordRef != before.PasswordRef ||
			stored.TOTPRef != activeRef || stored.TOTPPendingRef != "" || stored.UpdatedAt != now.UTC() {
			return errs.E(errs.CodeInternal, "auth: TOTP promotion read-back disagrees with accepted values; refusing", "uid", uid)
		}
		return appendCredentialAuditTx(ctx, tx, uid, auditActionCredentialSet, map[string]string{
			"factor": "totp",
			"change": "confirm",
		})
	})
	if err != nil {
		return 0, err
	}
	return epoch, nil
}

// clearTOTP drops both slots and bumps the epoch (unbind), one transaction.
// epoch 是 CAS 写(naslo-mh2j):prev 是调用方决策时代次,UPDATE 带期望值,
// 0 行 typed 版本冲突整支回滚(与 promoteTOTP 同款)。返回落库的新代次
// prev+1。同一事务内落一条 credential.remove 审计行(naslo-duik 缺口①:
// 解除绑定=凭据移除事实;审计 INSERT 失败即本事务回滚,槽位保持。actor=uid:
// TOTP 管理面是纯自助面,promoteTOTP 同款)。
func clearTOTP(ctx context.Context, db *sqlite.DB, uid string, prev int64, now time.Time) (int64, error) {
	var epoch int64
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		before, found, err := getCredentialRow(ctx, queries, uid)
		if err != nil {
			return err
		}
		if !found {
			return errs.E(errs.CodeInternal, "auth: credential row missing before TOTP removal; refusing", "uid", uid)
		}
		epoch = prev + 1
		updatedAt := jsonx.FormatTime(now)
		n, err := queries.AuthClearTOTP(ctx, opdb.AuthClearTOTPParams{
			CredentialEpoch: epoch, UpdatedAt: updatedAt, PrincipalUid: uid, ExpectedEpoch: prev,
		})
		if err != nil {
			return fmt.Errorf("auth: update credential row: %w", err)
		}
		if n == 0 {
			return epochCASConflict(ctx, queries, uid, prev)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("auth: update credential row of %s affected %d rows, want 1", uid, n))
		}
		stored, found, err := getCredentialRow(ctx, queries, uid)
		if err != nil {
			return err
		}
		if !found || stored.Epoch != epoch || stored.PasswordRef != before.PasswordRef ||
			stored.TOTPRef != "" || stored.TOTPPendingRef != "" || stored.UpdatedAt != now.UTC() {
			return errs.E(errs.CodeInternal, "auth: TOTP removal read-back disagrees with accepted values; refusing", "uid", uid)
		}
		return appendCredentialAuditTx(ctx, tx, uid, auditActionCredentialRemove, map[string]string{
			"factor": "totp",
			"change": "remove",
		})
	})
	if err != nil {
		return 0, err
	}
	return epoch, nil
}

// epochCASConflict is the typed refusal for a 0-row epoch compare-and-set
// (naslo-mh2j): the row's epoch no longer equals the decision-time prev the
// caller pinned, so a concurrent credential change won and this change must
// refuse (RESOURCE_VERSION_CONFLICT, Replan: re-read and re-submit) instead
// of collapsing two changes into one epoch bump. The in-transaction re-read
// carries the observed epoch as evidence; a vanished row (the gate
// guaranteed one) is an INTERNAL invariant break, not a version conflict.
func epochCASConflict(ctx context.Context, queries *opdb.Queries, uid string, prev int64) error {
	current, found, err := getCredentialRow(ctx, queries, uid)
	if err != nil {
		return err
	}
	if !found {
		return errs.E(errs.CodeInternal,
			"auth: credential row vanished before the epoch update; refusing", "uid", uid)
	}
	return errs.E(errs.CodeVersionConflict,
		fmt.Sprintf("auth: credential epoch of %s is %d, not the expected %d; a concurrent credential change won — re-read and retry", uid, current.Epoch, prev),
		"uid", uid, "expectedEpoch", strconv.FormatInt(prev, 10), "observedEpoch", strconv.FormatInt(current.Epoch, 10))
}

// deleteCredentialRow removes the credential row wholesale. It exists for
// the bootstrap-claim compensation: the claim wrote the row, so the
// compensation must kill it — deleting a row whose blob was already
// re-sealed cannot restore the previous material, and BOTH halves dead is
// the conservative direction (the operator re-establishes). Idempotent by
// design: a retried compensation finds 0 rows and that is success.
func deleteCredentialRow(ctx context.Context, db *sqlite.DB, uid string) error {
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		n, err := queries.AuthDeleteCredential(ctx, uid)
		if err != nil {
			return fmt.Errorf("auth: delete credential row: %w", err)
		}
		if n > 1 {
			return errs.E(errs.CodeInternal, "auth: credential compensation delete affected more than one row; refusing", "uid", uid)
		}
		_, found, err := getCredentialRow(ctx, queries, uid)
		if err != nil {
			return err
		}
		if found {
			return errs.E(errs.CodeInternal, "auth: credential compensation delete read-back found a row; refusing", "uid", uid)
		}
		return nil
	})
}

// requireUsablePrincipal is the credential surface's principal gate: the
// lifecycle authority is the principals row (the file window holds no state
// since naslo-avp). NOT_FOUND and PERMISSION_DENIED keep the exact refusal
// vocabulary the file-store surface taught its callers.
//
// 类型门(naslo-8pdi):登录凭据面(密码/TOTP/passkey,本闸的四个调用点)
// 只对 USER 主体开口——协议专用账户(PROTOCOL)没有 NASlo Web/Shell 登录
// 能力(§6.1 能力矩阵「登录 NASlo=否」),它的认证凭据是协议维度的供给
// 事实(identity_protocol_credentials,identity.RecordProtocolCredential),
// 不是本面的登录凭据;给协议主体写登录凭据会留下一个登录链永远无法消费
// 的「可认证主体」假事实,typed UNSUPPORTED 拒绝。登录链的解析面
// (LookupLoginPrincipal 只认 LOCAL/USER)是另一道结构门,两道门讲同一
// 个语义。
func requireUsablePrincipal(ctx context.Context, db identity.ControlDB, uid string) (identity.Principal, error) {
	p, err := identity.GetPrincipal(ctx, db, uid)
	if err != nil {
		return identity.Principal{}, err
	}
	if p.State != identity.StateActive {
		return identity.Principal{}, errs.E(errs.CodePermissionDenied,
			fmt.Sprintf("auth: principal %q is outside the usable lifecycle; a disabled or deleted principal receives no credential", uid),
			"uid", uid)
	}
	if p.Type != identity.TypeUser {
		return identity.Principal{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("auth: principal %q is a %s: the login credential face holds %s principals only", uid, p.Type, identity.TypeUser),
			"uid", uid)
	}
	return p, nil
}

// sealTOTPRecord seals one whole TOTP record (the replay watermark rides
// inside the JSON) under the record's deterministic ref, then the CALLER
// updates the credential row — 密封先于行写。db 收 ControlDB：既可是整库
// （Begin 的 pending 槽），也可是 txControlDB 垫片（promoteTOTP 的 ACTIVE
// 重密封骑在晋升行写的同一事务，naslo-pwtn）。
func sealTOTPRecord(ctx context.Context, db identity.ControlDB, mk *identity.MasterKey, ref, purpose string, rec *totpRecord) error {
	buf := &bytes.Buffer{}
	enc := json.NewEncoder(buf)
	if err := enc.Encode(rec); err != nil {
		return fmt.Errorf("auth: encode TOTP record: %w", err)
	}
	_, err := identity.SealSecret(ctx, db, mk, ref, purpose, buf.Bytes())
	return err
}

// openTOTPRecord loads and validates a sealed TOTP record: the strict
// decode is the same shape discipline the file store applied at load
// (DisallowUnknownFields — a record this binary does not fully understand
// refuses), and validateTOTPRecord re-checks the frozen vocabulary against
// the record's slot. origin names the storage location for the refusal.
func openTOTPRecord(ctx context.Context, db *sqlite.DB, mk *identity.MasterKey, ref, purpose, origin, principal string, activeSlot bool) (*totpRecord, error) {
	plain, err := identity.OpenSecret(ctx, db, mk, ref, purpose)
	if err != nil {
		return nil, err
	}
	dec := json.NewDecoder(bytes.NewReader(plain))
	dec.DisallowUnknownFields()
	var rec totpRecord
	if err := dec.Decode(&rec); err != nil {
		return nil, errs.E(CodeCredentialInvalid,
			fmt.Sprintf("auth: %s carries an unusable TOTP record: %v", origin, err),
			"principal", principal)
	}
	if err := validateTOTPRecord(origin, principal, &rec, activeSlot); err != nil {
		return nil, err
	}
	return &rec, nil
}
