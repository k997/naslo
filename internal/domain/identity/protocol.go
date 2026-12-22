package identity

// protocol.go — 协议专用账户主体与协议凭据供给(naslo-8pdi;
// architecture.md §6.1 能力矩阵「协议专用账户」列、§5.1 L180)。
//
// 语义来源(架构,不发明):
//   - §6.1:协议专用账户没有 NASlo Web/Shell 登录能力,默认只用于 SMB
//     认证;SMB 文件访问=已授权 Storage。「不登录」由既有结构表达:密码
//     登录解析只查 source=LOCAL AND type=USER(LookupLoginPrincipal),
//     凭据面(requireUsablePrincipal)只对 USER 开口;产品角色只授予
//     USER(SetPrincipalRole 既有裁决)——协议主体没有角色轴,也没有
//     登录面可服务。
//   - §5.1:协议专用账户与普通用户一样走逐 Storage 授权(storage_grants
//     主体校验对非 GROUP 裸 UID 放行,v049;本票红测钉回)。
//   - 供给与授权两条腿:协议凭据供给行(identity_protocol_credentials,
//     v051)是控制面的供给事实记账——行存在 = 该主体在该协议上已有
//     供给事件。SMB 的统一账户管理 API 通过生产 SMB helper 调用宿主供给
//     腿(useradd/smbpasswd,providers/smb sync.go + smb_account_gates 代次
//     门),观察宿主账户与 passdb 后再调用 RecordProtocolCredential 记账;
//     SFTP 由 Manager 的 SFTPGo 账号供给面落 sftpgo_accounts 后经 Core
//     服务通道记账(naslo-rfi4y,同一「宿主效应先落、记账随后」次序)。
//     本表只持供给事实,不持明文密码或哈希材料;密码由 Admin 在供给动作
//     中明确提供。
//
// 消费方:协议面授权行派生(naslo-oivm.4 派生单点 cmd/nasd(已退役,naslo-mht4)/storage_
// access_derive.go)——「有协议凭据供给的 ACTIVE PROTOCOL 主体」经
// EffectiveStorageRW 判定后进入其被授权空间的发射集;无供给不发射。
//
// 产品面由统一 Accounts 页面和 /api/v1/identity/accounts 路由管理 USER
// 与 PROTOCOL 主体;此域提供协议主体创建、绑定、供给事实记录和列表投影。
//
// 纪律:CRUD 走 ControlDB(与 principal.go 同款);写后 RowsAffected
// 两段式;时间戳 jsonx.FormatTime 定宽 UTC;UID ids.NewUID 按前缀铸造;
// 错误全部复用既有码,无新码。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 协议词汇(identity_protocol_credentials.protocol)的词形单点。记录面
// (DDL CHECK v051+v082 + recordableProtocolVocabulary)与已接线的供给面
// 同进退:SMB 是 Core 编排的宿主供给腿(useradd/smbpasswd,v051 起);
// SFTP 随 Manager 的 SFTPGo 账号供给面接线放开(naslo-rfi4y:sftpFace.
// SetUser 落 sftpgo_accounts 后经 Core 服务通道记账,v082 扩 CHECK)——
// 记录面开放前该词形的派生查询恒为空集的历史,如今只剩 WEBDAV:它是
// 自研 webdav Provider 派生面的预留词形(naslo-bv87 装配),同一纪律。
// 扩展词形 = 未来迁移扩 CHECK + 本表同步。
const (
	ProtocolSMB    = "SMB"
	ProtocolSFTP   = "SFTP"
	ProtocolWebDAV = "WEBDAV"
)

// recordableProtocolVocabulary 是记录面开放的协议词表(与 v051+v082 的
// CHECK 逐字同源)。
var recordableProtocolVocabulary = map[string]bool{ProtocolSMB: true, ProtocolSFTP: true}

// CreateProtocolAccount creates one NAS-managed (LOCAL/PROTOCOL) principal:
// the protocol-specific account type. Name 即协议账号名——发射面(valid
// users)与宿主供给腿(useradd/smbpasswd)都以主体显示名投影,名字形状
// 的可供给性由发射面既有字母表门裁决(与 USER 同款:创建是登记,不是
// 供给承诺)。创建是登记,不是授权——Storage 授权另行走 storage_grants,
// 凭据供给另行走 RecordProtocolCredential。同源同名 typed ALREADY_EXISTS
// ((source,name) 唯一键下与 LOCAL/USER 同名互不合并)。
func CreateProtocolAccount(ctx context.Context, db ControlDB, name string) (Principal, error) {
	return CreatePrincipal(ctx, db, PrincipalSpec{
		Source: SourceLocal,
		Type:   TypeProtocol,
		Name:   strings.TrimSpace(name),
	})
}

// CreateProtocolAccountWithUnixBinding atomically creates the protocol
// principal and its immutable host identity. Allocation may happen before
// this call (burning an unused number is safe), but a database failure must
// never leave a visible protocol principal without the binding required by
// every later SMB action.
func CreateProtocolAccountWithUnixBinding(ctx context.Context, db ControlDB, name string, unixUID, unixGID int64) (Principal, error) {
	name = strings.TrimSpace(name)
	if name == "" || unixUID <= 0 || unixGID <= 0 || unixUID > 1<<31-1 || unixGID > 1<<31-1 {
		return Principal{}, errs.E(errs.CodeSchemaInvalid, "identity: protocol account Unix binding fields are invalid")
	}
	spec, err := (PrincipalSpec{Source: SourceLocal, Type: TypeProtocol, Name: name}).validate()
	if err != nil {
		return Principal{}, err
	}
	uid := ids.NewUID(uidPrefix[TypeProtocol])
	var created Principal
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		p, err := createPrincipalTx(ctx, tx, uid, spec)
		if err != nil {
			return err
		}
		now := jsonx.FormatTime(time.Now())
		q := opdb.New(tx)
		n, err := q.InsertProtocolUnixBinding(ctx, opdb.InsertProtocolUnixBindingParams{
			PrincipalUid: uid, UnixName: name, UnixUid: unixUID, UnixGid: unixGID,
			CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return errs.E(errs.CodeAlreadyExists, "identity: protocol Unix name or numeric ID is already bound", "uid", uid)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("identity: protocol Unix binding affected %d rows, want 1", n))
		}
		observed, err := q.GetProtocolUnixBinding(ctx, uid)
		if err != nil || observed.UnixName != name || observed.UnixUid != unixUID || observed.UnixGid != unixGID {
			return errs.E(errs.CodeInternal, "identity: protocol Unix binding readback did not match the requested binding", "uid", uid)
		}
		created = p
		return nil
	})
	if err != nil {
		return Principal{}, err
	}
	return created, nil
}

// RecordProtocolCredential records the protocol credential supply fact for
// one PROTOCOL principal: identity_protocol_credentials 一行(每 (主体,
// 协议) 至多一行,重复记账是覆盖)。调用方契约:供给事件已在宿主供给腿
// 上发生(本动词记账,不执行供给——两条腿的分工见文件头)。
//
// 门:主体必须存在(NOT_FOUND)且是 PROTOCOL 型(SCHEMA_INVALID——协议
// 凭据挂在 USER/GROUP/APP 上是类别错误,登录凭据面是 identity_credentials
// 的职责);协议词必须在记录词汇内(与 v051 CHECK 同源)。生命周期 state
// 不设门:供给与启停是两条轴,DISABLED 主体不被发射(ACTIVE 门在派生
// 单点),重新启用后既有供给照常生效。
func RecordProtocolCredential(ctx context.Context, db ControlDB, uid, protocol string) error {
	if !recordableProtocolVocabulary[protocol] {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("protocol %q is not recordable (supported: SMB, SFTP)", protocol),
			"field", "protocol")
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		p, err := getPrincipal(ctx, tx, uid)
		if err != nil {
			return err
		}
		if p.Type != TypeProtocol {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("principal %s is a %s: protocol credentials apply to %s accounts only", uid, p.Type, TypeProtocol))
		}
		now := time.Now()
		n, err := opdb.New(tx).InsertProtocolCredential(ctx, opdb.InsertProtocolCredentialParams{
			PrincipalUid: uid, Protocol: protocol,
			CreatedAt: jsonx.FormatTime(now), UpdatedAt: jsonx.FormatTime(now),
		})
		if err != nil {
			return fmt.Errorf("identity: record protocol credential: %w", err)
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("identity: record protocol credential affected %d rows, want 1", n))
		}
		// 写后必观察:键行在场(行没有可变状态,updated_at 的推进由测试
		// 钉;这里的观察点是「接受的键已落库」)。
		count, err := opdb.New(tx).CountPrincipalProtocolCredentials(ctx, uid)
		if err != nil {
			return fmt.Errorf("identity: observe protocol credential after record: %w", err)
		}
		if count != 1 {
			return errsInternal(fmt.Sprintf("identity: protocol credential %s/%s readback found %d rows, want 1", uid, protocol, count))
		}
		return nil
	})
}

// WithdrawProtocolCredential clears only the selected protocol's supply fact
// after the caller has observed the matching host credential absent.
func WithdrawProtocolCredential(ctx context.Context, db ControlDB, uid, protocol string) error {
	if !recordableProtocolVocabulary[protocol] {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("protocol %q is not recordable (supported: SMB, SFTP)", protocol), "field", "protocol")
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		p, err := getPrincipal(ctx, tx, uid)
		if err != nil {
			return err
		}
		if p.Type != TypeProtocol {
			return errs.E(errs.CodeSchemaInvalid, "identity: protocol credential withdrawal applies to PROTOCOL accounts only", "uid", uid)
		}
		q := opdb.New(tx)
		count, err := q.CountProtocolCredential(ctx, opdb.CountProtocolCredentialParams{PrincipalUid: uid, Protocol: protocol})
		if err != nil {
			return fmt.Errorf("identity: inspect protocol credential before withdrawal: %w", err)
		}
		if count == 0 {
			return nil
		}
		n, err := q.DeleteProtocolCredential(ctx, opdb.DeleteProtocolCredentialParams{PrincipalUid: uid, Protocol: protocol})
		if err != nil {
			return fmt.Errorf("identity: withdraw protocol credential: %w", err)
		}
		if n != 1 {
			return errs.E(errs.CodeVersionConflict, fmt.Sprintf("identity: protocol credential withdrawal affected %d rows, want 1", n), "uid", uid)
		}
		remaining, err := q.CountProtocolCredential(ctx, opdb.CountProtocolCredentialParams{PrincipalUid: uid, Protocol: protocol})
		if err != nil {
			return fmt.Errorf("identity: observe protocol credential withdrawal: %w", err)
		}
		if remaining != 0 {
			return errs.E(errs.CodeInternal, "identity: protocol credential remained after withdrawal", "uid", uid)
		}
		return nil
	})
}

// ListProtocolAccounts returns the PROTOCOL principals holding a recorded
// credential supply on the given protocol, deterministic order (source,
// name, id). 生命周期 state 原样携带(活性判定归调用方——派生单点按
// ACTIVE 过滤,与 USER 臂同款);协议词无供给行时返回空集(决定性事实,
// 不是错误)。协议词形外的实参同样空集——记录面 CHECK 是唯一写入口,
// 库里不可能有词形外的行。
func ListProtocolAccounts(ctx context.Context, db ControlDB, protocol string) ([]Principal, error) {
	var out []Principal
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListProtocolAccounts(ctx, protocol)
		if err != nil {
			return fmt.Errorf("identity: list protocol accounts: %w", err)
		}
		for _, row := range rows {
			p, err := principalFromStoredFields(row.Uid, row.Source, row.Type, row.Name, row.State, row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, p)
		}
		return nil
	})
	return out, err
}

// IdentityAccount is the unified management projection. It deliberately
// carries USER and PROTOCOL facts side by side while leaving their auth
// capabilities separate.
type IdentityAccount struct {
	Principal
	Role         string
	SMBSupplied  bool
	UnixName     string
	UnixUID      int64
	UnixGID      int64
	SMBGateState string
	SMBOperation string
	SMBOutcome   string
	SMBDetail    string
}

type ProtocolUnixBinding struct {
	PrincipalUID string
	UnixName     string
	UnixUID      int64
	UnixGID      int64
}

func GetProtocolUnixBinding(ctx context.Context, db ControlDB, principalUID string) (ProtocolUnixBinding, error) {
	var out ProtocolUnixBinding
	err := db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetProtocolUnixBinding(ctx, principalUID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return errs.E(errs.CodeNotFound, "identity: protocol Unix binding was not found", "uid", principalUID)
			}
			return fmt.Errorf("identity: read protocol Unix binding: %w", err)
		}
		out = ProtocolUnixBinding{PrincipalUID: row.PrincipalUid, UnixName: row.UnixName, UnixUID: row.UnixUid, UnixGID: row.UnixGid}
		return nil
	})
	return out, err
}

// ListIdentityAccounts includes every USER and PROTOCOL principal, including
// protocol accounts that have never been supplied to SMB.
func ListIdentityAccounts(ctx context.Context, db ControlDB) ([]IdentityAccount, error) {
	var out []IdentityAccount
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListIdentityAccounts(ctx)
		if err != nil {
			return fmt.Errorf("identity: list accounts: %w", err)
		}
		for _, row := range rows {
			p, err := principalFromStoredFields(row.Uid, row.Source, row.Type, row.Name, row.State, row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, IdentityAccount{
				Principal: p, Role: row.Role, SMBSupplied: row.SmbSupplied != 0,
				UnixName: row.UnixName, UnixUID: row.UnixUid, UnixGID: row.UnixGid,
				SMBGateState: row.SmbGateState, SMBOperation: row.SmbOperation,
				SMBOutcome: row.SmbOutcome, SMBDetail: row.SmbDetail,
			})
		}
		return nil
	})
	return out, err
}

// RecordProtocolUnixBinding persists the stable host identity for a protocol
// principal. A binding is immutable: retries must present the exact same
// name, UID and GID. Both SQL uniqueness and an explicit readback protect the
// principal↔host identity relation.
func RecordProtocolUnixBinding(ctx context.Context, db ControlDB, principalUID, unixName string, unixUID, unixGID int64) error {
	if principalUID == "" || unixName == "" || unixUID <= 0 || unixGID <= 0 || unixUID > 1<<31-1 || unixGID > 1<<31-1 {
		return errs.E(errs.CodeSchemaInvalid, "identity: protocol Unix binding fields are invalid")
	}
	now := jsonx.FormatTime(time.Now())
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		p, err := getPrincipal(ctx, tx, principalUID)
		if err != nil {
			return err
		}
		if p.Type != TypeProtocol || p.Name != unixName {
			return errs.E(errs.CodeSchemaInvalid, "identity: Unix binding must match a PROTOCOL principal name", "uid", principalUID)
		}
		queries := opdb.New(tx)
		prior, err := queries.GetProtocolUnixBinding(ctx, principalUID)
		if err == nil {
			if prior.UnixName != unixName || prior.UnixUid != unixUID || prior.UnixGid != unixGID {
				return errs.E(errs.CodeVersionConflict, "identity: protocol Unix binding is immutable", "uid", principalUID)
			}
			return nil
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return fmt.Errorf("identity: read protocol Unix binding: %w", err)
		}
		n, err := queries.InsertProtocolUnixBinding(ctx, opdb.InsertProtocolUnixBindingParams{
			PrincipalUid: principalUID, UnixName: unixName, UnixUid: unixUID, UnixGid: unixGID,
			CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return errs.E(errs.CodeAlreadyExists, "identity: protocol Unix name or numeric ID is already bound", "uid", principalUID)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("identity: protocol Unix binding affected %d rows, want 1", n))
		}
		observed, err := queries.GetProtocolUnixBinding(ctx, principalUID)
		if err != nil || observed.UnixName != unixName || observed.UnixUid != unixUID || observed.UnixGid != unixGID {
			return errs.E(errs.CodeInternal, "identity: protocol Unix binding readback did not match the requested binding", "uid", principalUID)
		}
		return nil
	})
}
