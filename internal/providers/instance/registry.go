package instance

// 登记(registry):同一真实实例经不同协议入口发现时复用一份登记
// (architecture.md §3.2)。登记面不解释后端身份——指纹由具体 Provider
// 出示,这里的全部判据是「同 Provider 同指纹 = 同一登记」。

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

// Creation 是实例的创建归属(§3.2:创建归属与 Managed 管理关系分开)。
type Creation string

const (
	// CreationNASCreated:NAS 创建的实例,可携带 Provider 的持久创建标识。
	CreationNASCreated Creation = "NASCreated"
	// CreationExternal:外部实例。导入不自动写入标识或改配置——创建标识
	// 必须为空(validate 钉死)。
	CreationExternal Creation = "External"
)

// IdentityState 是实例身份连续性的两态(§3.2:身份失效或疑似重建时暂停
// 原授权的使用,重新确认)。Unknown 不是第三态——证据缺失走
// IDENTITY_UNVERIFIED 拒绝,不改状态。
type IdentityState string

const (
	// StateConfirmed:登记身份与最近一次可验证据连续。
	StateConfirmed IdentityState = "Confirmed"
	// StateDisputed:新鲜证据与登记身份不符,等待显式再确认;原授权的
	// 使用暂停(continuity.go 的闸)。
	StateDisputed IdentityState = "Disputed"
)

// Record 是一条 provider_instances 行:一个真实后端实例的登记。
type Record struct {
	UID string
	// Provider 是类别词(小写字母数字,'smb' 等,词汇归 Provider 包);
	// BackendIdentity 是该 Provider 定义并验证连续性的持久身份指纹
	// (不透明;端口/PID/路径单独不是身份,§3.2)。
	Provider        string
	BackendIdentity string
	// Creation 是创建归属;CreationMarker 是 NAS-created 实例的持久创建
	// 标识(External 恒空)。
	Creation       Creation
	CreationMarker string
	// IdentityState 是身份连续性两态;DisputeReason 是 typed 争执原因
	// (UPPER_SNAKE);ObservedIdentity 是争执现场最近一次不符的观察指纹。
	IdentityState    IdentityState
	DisputeReason    string
	ObservedIdentity string
	CreatedAt        time.Time
	UpdatedAt        time.Time
}

// Spec 是一次发现/观察入口提交的登记输入。
type Spec struct {
	// UID 是预先铸造的稳定实例 ID(MintUID;naslo-lim.2)。UID 进身份
	// 指纹的判据下,铸造发生在指纹计算之前,登记面只验形状、按它落库;
	// 空 = 登记面代铸(仅限身份判据不含 UID 的 Provider——本仓三家
	// Provider 都含,留空是登记面遗留臂,不是推荐路径)。
	UID             string
	Provider        string
	BackendIdentity string
	Creation        Creation
	CreationMarker  string
}

// Outcome 是 Register 的结局。
type Outcome string

const (
	// OutcomeRegistered:新铸实例 ID,插入了一行。
	OutcomeRegistered Outcome = "Registered"
	// OutcomeReused:同一真实实例已在册,返回既有登记——多入口发现只
	// 登记一次(§3.2)。
	OutcomeReused Outcome = "Reused"
)

// DB 是持久化缝(*sqlite.DB 满足它;不引业务域包)。
type DB interface {
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
}

// MintUID 铸一个稳定实例 ID(pin- 前缀,26 字符,与登记行 DDL 的 CHECK
// 同形)。UID 进身份指纹的判据(naslo-lim.2:同路径重建不得与旧登记同键,
// §3.2「路径只用于定位」)要求铸造发生在指纹计算之前:Provider 的登记
// 流程先 MintUID、把它并进 Provider 判据的指纹,再交 Register 去重落库;
// 同一指纹(同路径同 UID)的多入口发现仍复用一份登记。
func MintUID() string { return ids.NewUID("pin-") }

// ValidUID 钉稳定实例 ID 形状:pin- 前缀 + 22 字符 = 26。它是登记行、
// 协调键、授权键与渲染标记共用的同一形状(走样 = 互斥/授权静默分裂,
// typed 拒绝不猜)。
func ValidUID(uid string) error {
	if len(uid) == 26 && strings.HasPrefix(uid, "pin-") {
		return nil
	}
	return errs.E(errs.CodeSchemaInvalid,
		"instance identity must be the id minted by registry (pin-* prefix, 26 characters); anything else would silently split identity, coordination or authorization",
		"uid", uid)
}

// validKind 钉 Provider 类别词形状:非空小写字母数字,≤64。
func validKind(s string) error {
	if s == "" || len(s) > 64 {
		return errs.E(errs.CodeSchemaInvalid,
			"instance registration requires a provider kind (1..64 chars)", "field", "provider")
	}
	for _, r := range s {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("provider kind %q must be lowercase letters/digits", s), "field", "provider")
		}
	}
	return nil
}

// validate 冻结登记输入形状:身份指纹必填(1..256;没有 Provider 出示的
// 身份证据就没有可登记的实例,§3.2「不能只生成 NAS ID 就声称认出了
// 真实实例」);创建归属封闭集;External 不得携带创建标识;预铸造 UID
// 必须是登记面形状。
func (s Spec) validate() (Spec, error) {
	s.Provider = strings.TrimSpace(s.Provider)
	s.BackendIdentity = strings.TrimSpace(s.BackendIdentity)
	s.CreationMarker = strings.TrimSpace(s.CreationMarker)
	if s.UID != "" {
		if err := ValidUID(s.UID); err != nil {
			return s, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("instance registration: %v", err), "field", "uid")
		}
	}
	if err := validKind(s.Provider); err != nil {
		return s, err
	}
	if s.BackendIdentity == "" {
		return s, errs.E(errs.CodeSchemaInvalid,
			"instance registration requires the provider-defined backend identity; a NAS ID alone never attests a real instance",
			"field", "backend_identity")
	}
	if len(s.BackendIdentity) > 256 {
		return s, errs.E(errs.CodeSchemaInvalid,
			"backend identity fingerprint exceeds 256 characters", "field", "backend_identity")
	}
	if s.Creation == "" {
		s.Creation = CreationExternal
	}
	switch s.Creation {
	case CreationNASCreated:
		if len(s.CreationMarker) > 256 {
			return s, errs.E(errs.CodeSchemaInvalid,
				"creation marker exceeds 256 characters", "field", "creation_marker")
		}
	case CreationExternal:
		if s.CreationMarker != "" {
			return s, errs.E(errs.CodeSchemaInvalid,
				"an external instance never carries a NAS creation marker: import does not write marks or change backend config",
				"field", "creation_marker")
		}
	default:
		return s, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("creation must be %s or %s", CreationNASCreated, CreationExternal),
			"field", "creation")
	}
	return s, nil
}

// Register 登记一个真实实例:同 Provider 同指纹的登记已存在 → 返回既有
// 行(OutcomeReused,同一实例 ID)——同一真实实例经不同协议入口发现时
// 复用一份登记(§3.2);否则按 Spec.UID 落库(UID 进指纹的判据下由
// Provider 预铸造;空则登记面代铸)插入(OutcomeRegistered)。查重与
// 插入在同一写事务(BEGIN IMMEDIATE 串行化,无并发重复插入窗口)。
// 创建归属随首登钉住——后续入口的归属声明不改写既有行(改归属不是
// 发现的副产物)。
// 审计(naslo-i7ou.6):可选审计发射骑同一事务——操作方的显式登记传
// 一份 RegisterAudit(如 nativesvc.register);装配期的补登/复认(重启
// 重建)不是管理决定,不传即零发射。只在实际插入(OutcomeRegistered)
// 时发射:Reused 的事务没有登记事实可记。
func Register(ctx context.Context, db DB, spec Spec, audits ...RegisterAudit) (Record, Outcome, error) {
	spec, err := spec.validate()
	if err != nil {
		return Record{}, "", err
	}
	var rec Record
	outcome := OutcomeRegistered
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		existing, err := findByIdentity(ctx, tx, spec.Provider, spec.BackendIdentity)
		if err != nil {
			return err
		}
		if existing.UID != "" {
			rec, outcome = existing, OutcomeReused
			return nil
		}
		now := jsonx.FormatTime(time.Now())
		uid := spec.UID
		if uid == "" {
			uid = ids.NewUID("pin-")
		}
		rec = Record{
			UID:             uid,
			Provider:        spec.Provider,
			BackendIdentity: spec.BackendIdentity,
			Creation:        spec.Creation,
			CreationMarker:  spec.CreationMarker,
			IdentityState:   StateConfirmed,
			CreatedAt:       time.Now(),
			UpdatedAt:       time.Now(),
		}
		n, err := opdb.New(tx).InsertInstanceRegistration(ctx, opdb.InsertInstanceRegistrationParams{
			ID: rec.UID, Provider: rec.Provider, BackendIdentity: rec.BackendIdentity,
			Creation: string(rec.Creation), CreationMarker: rec.CreationMarker,
			IdentityState: string(StateConfirmed), CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			// BEGIN IMMEDIATE 已串行化写者,唯一冲突理论上不可达;
			// 真发生了就是 typed 拒绝(重注册即 Reused),不静默吞并。
			return sqlite.MapUnique(err,
				fmt.Sprintf("instance: a registration for %s/%s already exists", spec.Provider, spec.BackendIdentity))
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("instance: insert registration affected %d rows, want 1", n))
		}
		// 同事务审计:登记行与审计行同生共亡——发射失败随事务回滚,
		// 不留没有账的登记。
		for _, a := range audits {
			if err := appendInstanceAuditTx(ctx, tx, a.Caller, a.Action, rec.UID, a.Details); err != nil {
				return fmt.Errorf("instance: register %s audit: %w", rec.UID, err)
			}
		}
		return nil
	})
	if err != nil {
		return Record{}, "", err
	}
	return rec, outcome, nil
}

// Retire removes only the NAS registration, preserving backend resources.
// The observed registration supplies the audit facts in the same transaction.
func Retire(ctx context.Context, db DB, uid string, audits ...RetireAudit) (Record, error) {
	var retired Record
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		rec, err := getByUID(ctx, tx, uid)
		if err != nil {
			return err
		}
		n, err := opdb.New(tx).DeleteInstanceRegistration(ctx, uid)
		if err != nil {
			return fmt.Errorf("instance: retire registration %s: %w", uid, err)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("instance: retire registration affected %d rows, want 1", n))
		}
		for _, a := range audits {
			if err := appendInstanceAuditTx(ctx, tx, a.Caller, a.Action, uid, a.Details(rec)); err != nil {
				return fmt.Errorf("instance: retire %s audit: %w", uid, err)
			}
		}
		retired = rec
		return nil
	})
	if err != nil {
		return Record{}, err
	}
	return retired, nil
}

// Resolve 按稳定实例 ID 取登记;缺行是 typed NOT_FOUND。
func Resolve(ctx context.Context, db DB, uid string) (Record, error) {
	var rec Record
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		rec, err = getByUID(ctx, q, uid)
		return err
	})
	return rec, err
}

// List 返回全部登记,确定性序(类别词、实例 ID)。
func List(ctx context.Context, db DB) ([]Record, error) {
	var out []Record
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListInstanceRegistrations(ctx)
		if err != nil {
			return fmt.Errorf("instance: list registrations: %w", err)
		}
		for _, row := range rows {
			rec, err := mapInstanceRegistration(row.ID, row.Provider, row.BackendIdentity,
				row.Creation, row.CreationMarker, row.IdentityState, row.ObservedIdentity,
				row.DisputeReason, row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, rec)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

func getByUID(ctx context.Context, q sqlite.Querier, uid string) (Record, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetInstanceRegistrationByID(ctx, uid)
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, errs.E(errs.CodeNotFound, "provider instance registration not found")
	}
	if err != nil {
		return Record{}, fmt.Errorf("instance: load registration %s: %w", uid, err)
	}
	return mapInstanceRegistration(row.ID, row.Provider, row.BackendIdentity,
		row.Creation, row.CreationMarker, row.IdentityState, row.ObservedIdentity,
		row.DisputeReason, row.CreatedAt, row.UpdatedAt)
}

// findByIdentity 是登记去重的点查(UNIQUE(provider, backend_identity));
// 无行是「还没登记过」的事实,不是错误。
func findByIdentity(ctx context.Context, q sqlite.Querier, provider, fingerprint string) (Record, error) {
	row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetInstanceRegistrationByIdentity(ctx,
		opdb.GetInstanceRegistrationByIdentityParams{Provider: provider, BackendIdentity: fingerprint})
	if errors.Is(err, sql.ErrNoRows) {
		return Record{}, nil
	}
	if err != nil {
		return Record{}, fmt.Errorf("instance: find registration by identity: %w", err)
	}
	return mapInstanceRegistration(row.ID, row.Provider, row.BackendIdentity,
		row.Creation, row.CreationMarker, row.IdentityState, row.ObservedIdentity,
		row.DisputeReason, row.CreatedAt, row.UpdatedAt)
}

// mapInstanceRegistration transfers every selected column into the domain
// record; malformed persisted timestamps remain typed INTERNAL errors.
func mapInstanceRegistration(uid, provider, backendIdentity, creation, creationMarker,
	identityState, observedIdentity, disputeReason, created, updated string) (Record, error) {
	rec := Record{
		UID: uid, Provider: provider, BackendIdentity: backendIdentity,
		Creation: Creation(creation), CreationMarker: creationMarker,
		IdentityState: IdentityState(identityState), ObservedIdentity: observedIdentity,
		DisputeReason: disputeReason,
	}
	var err error
	if rec.CreatedAt, err = jsonx.ParseTime(created); err != nil {
		return Record{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("instance: registration %s has corrupt created_at %q", rec.UID, created))
	}
	if rec.UpdatedAt, err = jsonx.ParseTime(updated); err != nil {
		return Record{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("instance: registration %s has corrupt updated_at %q", rec.UID, updated))
	}
	return rec, nil
}
