package instance

// 身份连续性闸(architecture.md §3.2;naslo-az6 裁决):身份失效或疑似
// 重建时暂停原授权的使用,重新确认,绝不静默重绑。
//
// 形状:调用方(未来各 binding/实例级操作面)在实例级管理写入前出示
// 新鲜身份证据 Evidence;闸把证据与登记身份核对:
//
//   - 证据缺失/出示不了 → IDENTITY_UNVERIFIED(§3.2:无法重验时拒绝
//     管理写入),状态不动;
//   - 证据指纹与登记身份相等 → 放行;行已在 Disputed 时不因「又观察到了
//     登记身份」自动销案——销案只有显式 Reconfirm 一条路;
//   - 证据指纹与登记身份不符 → 行落 Disputed 并携带争执观察,返回
//     IDENTITY_CHANGED;登记身份 backend_identity 永不在此路径改写
//     (静默重绑禁止)。唯一改写路径是 Reconfirm:人看过争执现场、以
//     争执观察指纹为准显式认领延续,才把身份改写并销案。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 实例身份闸的 typed 词汇(域内 Declare 先例:storage CodeSpaceNotManaged)。
// 全部 409 BLOCKED:身份事实不因等待自愈,也不得在旧授权下自动重试。
const (
	// CodeIdentityChanged:新鲜证据与登记身份不符——实例疑似重建/换体,
	// 等待显式再确认。
	CodeIdentityChanged errs.Code = "IDENTITY_CHANGED"
	// CodeIdentityDisputed:实例已有未销案的争执,原授权暂停使用。
	CodeIdentityDisputed errs.Code = "IDENTITY_DISPUTED"
	// CodeIdentityUnverified:没有可出示的新鲜身份证据——无法重验,拒绝
	// 管理写入(§3.2)。
	CodeIdentityUnverified errs.Code = "IDENTITY_UNVERIFIED"
)

func init() {
	errs.Declare(CodeIdentityChanged)
	errs.Define(CodeIdentityChanged, 409, errs.Blocked)
	errs.Declare(CodeIdentityDisputed)
	errs.Define(CodeIdentityDisputed, 409, errs.Blocked)
	errs.Declare(CodeIdentityUnverified)
	errs.Define(CodeIdentityUnverified, 409, errs.Blocked)
}

// disputeReasonChanged 是「新鲜证据与登记身份不符」的 typed 原因
// (UPPER_SNAKE,§4.2 词汇纪律),持久落在 dispute_reason。
const disputeReasonChanged = "IDENTITY_CHANGED"

// Evidence 是一次观察入口出示的新鲜身份事实。Provider 必须与登记的类别词
// 相等——别的 Provider 的身份事实不认领本实例;Fingerprint 为空表示
// 「这次观察没能出示身份证据」,闸按无法重验拒绝。
type Evidence struct {
	Provider    string
	Fingerprint string
}

// normalize 冻结证据形状:类别词与指纹去首尾空白;指纹上界与登记列的
// DDL 预算一致(256)——超长证据是出示方的形状 bug,typed 拒绝,不靠
// DDL 兜底把事实搅成存储错误。
func (e Evidence) normalize() (Evidence, error) {
	e.Provider = strings.TrimSpace(e.Provider)
	e.Fingerprint = strings.TrimSpace(e.Fingerprint)
	if err := validKind(e.Provider); err != nil {
		return e, err
	}
	if len(e.Fingerprint) > 256 {
		return e, errs.E(errs.CodeSchemaInvalid,
			"identity evidence fingerprint exceeds 256 characters", "field", "fingerprint")
	}
	return e, nil
}

// VerifyIdentity 以新鲜证据核对登记身份。返回 (rec, nil) 表示证据与登记
// 身份连续(行可能仍处 Disputed——销案只走 Reconfirm);不符时把行落
// Disputed(同一写事务,写后回读核实)并返回 typed IDENTITY_CHANGED,
// 登记身份永不在此路径改写。
func VerifyIdentity(ctx context.Context, db DB, uid string, ev Evidence) (Record, error) {
	ev, err := ev.normalize()
	if err != nil {
		return Record{}, err
	}
	if ev.Fingerprint == "" {
		return Record{}, errs.E(CodeIdentityUnverified,
			"no fresh identity evidence was presented: management writes are refused until the instance identity is re-verified",
			"uid", uid)
	}
	var rec Record
	var changed bool
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		cur, err := getByUID(ctx, tx, uid)
		if err != nil {
			return err
		}
		if cur.Provider != ev.Provider {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("identity evidence from provider %q cannot verify an instance registered under %q",
					ev.Provider, cur.Provider),
				"uid", uid, "provider", cur.Provider)
		}
		if cur.BackendIdentity == ev.Fingerprint {
			rec = cur
			return nil
		}
		// 不符:落争执。登记身份永不在此改写(静默重绑禁止)。
		n, err := opdb.New(tx).RecordInstanceIdentityDispute(ctx, opdb.RecordInstanceIdentityDisputeParams{
			IdentityState: string(StateDisputed), ObservedIdentity: ev.Fingerprint,
			DisputeReason: disputeReasonChanged, UpdatedAt: jsonx.FormatTime(time.Now()), ID: uid,
		})
		if err != nil {
			return fmt.Errorf("instance: record identity dispute: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("instance: identity dispute affected %d rows, want 1", n))
		}
		// Read back the persisted identity verdict before acknowledging it.
		fresh, err := getByUID(ctx, tx, uid)
		if err != nil {
			return err
		}
		rec = fresh
		changed = true
		return nil
	})
	if err != nil {
		return Record{}, err
	}
	if changed {
		return rec, errs.E(CodeIdentityChanged,
			fmt.Sprintf("fresh identity evidence does not match the registered identity of instance %s: the dispute is recorded and management writes stay refused until explicit reconfirmation", uid),
			"uid", uid,
			"registered", rec.BackendIdentity,
			"observed", rec.ObservedIdentity)
	}
	return rec, nil
}

// AuthorizeWrite 是实例级管理写入的身份闸:证据必须连续且无未销案争执
// (§3.2:身份失效或疑似重建时暂停原授权的使用)。通过则返回当前登记。
//
// 拒绝码的精确分诊:出示的指纹与在案争执的观察一致时,正确的拒绝是
// IDENTITY_DISPUTED(「你观察到的正是待确认的争执,去再确认」);与登记
// 和在案观察都不符的新分歧才是 IDENTITY_CHANGED(争执现场随之更新到
// 最新观察)。
func AuthorizeWrite(ctx context.Context, db DB, uid string, ev Evidence) (Record, error) {
	normalized, err := ev.normalize()
	if err != nil {
		return Record{}, err
	}
	rec, err := VerifyIdentity(ctx, db, uid, normalized)
	if err != nil {
		if errs.Is(err, CodeIdentityChanged) && rec.ObservedIdentity == normalized.Fingerprint {
			return Record{}, errs.E(CodeIdentityDisputed,
				fmt.Sprintf("instance %s carries an unresolved identity dispute over the presented fingerprint: the original authorization is paused until explicit reconfirmation", uid),
				"uid", uid,
				"registered", rec.BackendIdentity,
				"observed", rec.ObservedIdentity)
		}
		return Record{}, err
	}
	if rec.IdentityState == StateDisputed {
		return Record{}, errs.E(CodeIdentityDisputed,
			fmt.Sprintf("instance %s carries an unresolved identity dispute: the original authorization is paused until explicit reconfirmation", uid),
			"uid", uid,
			"registered", rec.BackendIdentity,
			"observed", rec.ObservedIdentity)
	}
	return rec, nil
}

// Reconfirm 是身份争执的唯一销案路径:人看过争执现场后,以争执观察指纹
// 显式认领「观察到的后端就是同一实例的延续」。只有这条路径改写登记身份。
// CAS 钉在争执现场上(identity_state='Disputed' AND observed_identity=证据
// 指纹):争执现场在认领前又漂了(面又变了)就拒绝——认领的必须是当下
// 的争执,不是一份过期观察。目标身份已被另一登记占有时 typed
// ALREADY_EXISTS:两份登记不合并,争执保持。
func Reconfirm(ctx context.Context, db DB, uid string, ev Evidence) (Record, error) {
	ev, err := ev.normalize()
	if err != nil {
		return Record{}, err
	}
	if ev.Fingerprint == "" {
		return Record{}, errs.E(CodeIdentityUnverified,
			"reconfirmation requires the disputed observation's fingerprint; none was presented",
			"uid", uid)
	}
	var rec Record
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		cur, err := getByUID(ctx, tx, uid)
		if err != nil {
			return err
		}
		if cur.Provider != ev.Provider {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("identity evidence from provider %q cannot reconfirm an instance registered under %q",
					ev.Provider, cur.Provider),
				"uid", uid, "provider", cur.Provider)
		}
		if cur.IdentityState != StateDisputed {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("instance %s identity is not disputed: reconfirmation applies only to a pending dispute", uid),
				"uid", uid)
		}
		if cur.ObservedIdentity != ev.Fingerprint {
			return errs.E(CodeIdentityDisputed,
				fmt.Sprintf("the presented fingerprint does not match the pending dispute on instance %s: re-observe and confirm the disputed observation", uid),
				"uid", uid,
				"pending_observed", cur.ObservedIdentity,
				"presented", ev.Fingerprint)
		}
		n, err := opdb.New(tx).ReconfirmInstanceIdentityCAS(ctx, opdb.ReconfirmInstanceIdentityCASParams{
			BackendIdentity: ev.Fingerprint, IdentityState: string(StateConfirmed),
			UpdatedAt: jsonx.FormatTime(time.Now()), ID: uid,
			ExpectedIdentityState: string(StateDisputed), ExpectedObservedIdentity: ev.Fingerprint,
		})
		if err != nil {
			return sqlite.MapUnique(err,
				fmt.Sprintf("instance %s cannot adopt the observed identity: another registration already carries it; registrations never merge", uid))
		}
		if n != 1 {
			// 争执现场在认领语句前又漂了:回读如实分类,不猜。
			fresh, rerr := getByUID(ctx, tx, uid)
			if rerr != nil {
				return rerr
			}
			if fresh.IdentityState == StateDisputed {
				return errs.E(CodeIdentityDisputed,
					fmt.Sprintf("the dispute on instance %s moved before the reconfirmation landed: re-observe and confirm the current dispute", uid),
					"uid", uid, "pending_observed", fresh.ObservedIdentity)
			}
			rec = fresh
			return nil
		}
		// 写后必观察:回读改写后的实际状态。
		fresh, err := getByUID(ctx, tx, uid)
		if err != nil {
			return err
		}
		rec = fresh
		return nil
	})
	if err != nil {
		return Record{}, err
	}
	return rec, nil
}
