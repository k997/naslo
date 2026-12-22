package onlyoffice

// store.go — v081 onlyoffice_instances 的读写面(jellyfin/store.go 同
// 形:恰好一个实例行是唯一事实源;写后必观察,原则 1)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ControlDB 是本集成的持久化消费侧小接口(方法集 = sqlite.DB;与
// jellyfin 包同一形状,cmd 装配注入)。
type ControlDB interface {
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
}

// Store 是 DS 实例登记行的读写面。
type Store struct {
	db ControlDB
}

// NewStore 接线持久面。
func NewStore(db ControlDB) *Store { return &Store{db: db} }

// InstanceState 是一个 DS 实例的登记行投影。
//
// BaseURL 是 DS 基址(浏览器加载 api.js 与 Naslo 出站探测都打它);
// CallbackBaseURL 是 DS→Naslo 方向的 Naslo 基址(DS 要能回打得通;
// 空 = api 面按请求 Host 逐会话推导);JWTSecretRef 是共享密钥的密封
// 引用(密文在 v004,本行只持 ref)。
type InstanceState struct {
	AppInstanceUID    string
	BaseURL           string
	CallbackBaseURL   string
	JWTSecretRef      string
	BackendVersion    string
	SupportedContract string
	CreatedAt         string
	UpdatedAt         string
}

// ErrInstanceAbsent 是实例行缺席的判定错误(调用方按需落 typed
// NOT_FOUND;读错误原样上抛,证据不可读 ≠ 未登记,原则 5)。
var ErrInstanceAbsent = errors.New("onlyoffice: instance row absent")

func onlyofficeInstanceState(row opdb.OnlyofficeInstance) InstanceState {
	return InstanceState{
		AppInstanceUID:    row.AppInstanceUid,
		BaseURL:           row.BaseUrl,
		CallbackBaseURL:   row.CallbackBaseUrl,
		JWTSecretRef:      row.JwtSecretRef,
		BackendVersion:    row.BackendVersion,
		SupportedContract: row.SupportedContract,
		CreatedAt:         row.CreatedAt,
		UpdatedAt:         row.UpdatedAt,
	}
}

// PutInstance 登记实例行(主键 upsert;写后读回并核对,原则 1;
// jellyfin PutInstance 同形)。upsert 冲突子句有意不动 created_at。
func (s *Store) PutInstance(ctx context.Context, st InstanceState) (InstanceState, error) {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		existing, existingErr := opdb.New(tx).GetOnlyOfficeInstance(ctx, st.AppInstanceUID)
		if existingErr != nil && !errors.Is(existingErr, sql.ErrNoRows) {
			return fmt.Errorf("onlyoffice: inspect instance before write: %w", existingErr)
		}
		n, err := opdb.New(tx).PutOnlyOfficeInstance(ctx, opdb.PutOnlyOfficeInstanceParams{
			AppInstanceUid:    st.AppInstanceUID,
			BaseUrl:           st.BaseURL,
			CallbackBaseUrl:   st.CallbackBaseURL,
			JwtSecretRef:      st.JWTSecretRef,
			BackendVersion:    st.BackendVersion,
			SupportedContract: st.SupportedContract,
			CreatedAt:         st.CreatedAt,
			UpdatedAt:         st.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, fmt.Sprintf("onlyoffice: put instance affected %d rows", n))
		}
		row, err := opdb.New(tx).GetOnlyOfficeInstance(ctx, st.AppInstanceUID)
		if err != nil {
			return fmt.Errorf("onlyoffice: verify instance after write: %w", err)
		}
		observed := onlyofficeInstanceState(row)
		want := st
		if existingErr == nil {
			want.CreatedAt = existing.CreatedAt
		}
		if observed != want {
			return errs.E(errs.CodeInternal, "onlyoffice: instance write did not persist accepted fields")
		}
		return nil
	})
	if err != nil {
		return InstanceState{}, err
	}
	// 写后读回(原则 1)。
	return s.GetInstance(ctx, st.AppInstanceUID)
}

// GetInstance 读回实例状态;缺席 = ErrInstanceAbsent(typed 判定由
// 调用方投影——store 层不知道调用方的 wire 词汇)。
func (s *Store) GetInstance(ctx context.Context, appInstanceUID string) (InstanceState, error) {
	var st InstanceState
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetOnlyOfficeInstance(ctx, appInstanceUID)
		if err != nil {
			if errors.Is(err, sql.ErrNoRows) {
				return ErrInstanceAbsent
			}
			return err
		}
		st = onlyofficeInstanceState(row)
		return nil
	})
	return st, err
}

// ListInstances 列出全部登记行(恰好一个实例策略的判定事实源)。
func (s *Store) ListInstances(ctx context.Context) ([]InstanceState, error) {
	var out []InstanceState
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListOnlyOfficeInstances(ctx)
		if err != nil {
			return err
		}
		out = make([]InstanceState, 0, len(rows))
		for _, row := range rows {
			out = append(out, onlyofficeInstanceState(row))
		}
		return nil
	})
	return out, err
}

// DeleteInstance 摘除登记行(撤销 = 删行;DS 本体独立部署,停连接
// ≠ 销毁 DS,原则 8)。返回是否确有行被删(0 = 本来就缺席)。
func (s *Store) DeleteInstance(ctx context.Context, appInstanceUID string) (bool, error) {
	var deleted bool
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteOnlyOfficeInstance(ctx, appInstanceUID)
		if err != nil {
			return err
		}
		deleted = n == 1
		return nil
	})
	return deleted, err
}
