package notify

// devices.go — 设备通知关联登记(naslo-uty.10,architecture.md §11.3)。
// Push 是薄渠道:站内记录是事实源,设备关联是"往哪推"的路由事实——
// 移动端在已登录 NAS 上登记设备 token,注销撤销关联;渠道不可用不影响
// 站内记录。落 v026 push_devices(SQLite 控制面,§1;与 v022 规则同族
// 的裁决:通知配置事实入 SQLite,不建第二存储)。
//
// 所有权语义:设备行归登记它的 principal;同一 token 重复登记 = 所有权
// 转移(设备重装登录到新账号),不并排登记两行——token UNIQUE 是"一台
// 设备一条关联"的机制点。DeregisterDevice 按 principal 限定:越权注销
// 他人设备与未知 id 同为 NOT_FOUND(不泄露存在性,login 面同款)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 设备字段上界(与 v026 DDL 分工:DDL 钉长度兜底,语义校验单点在此)。
const (
	maxDeviceTokenLen = 512
	maxDeviceLabelLen = 128
)

// Device 是一条推送设备关联。
type Device struct {
	// ID 是对外寻址的铸 uid("pd-" 前缀)。
	ID string
	// Principal 是关联归属的登录主体(usr-*)。
	Principal string
	// Token 是平台推送设备令牌(不透明,非凭据)。
	Token string
	// Label 是用户可读设备名('' = 未命名)。
	Label string
	// CreatedAt/UpdatedAt 是定宽时间事实(由服务端时钟落)。
	CreatedAt time.Time
	UpdatedAt time.Time
}

// validateDeviceFields 是形状校验纯函数(词汇/长度/控制字符),返回
// 逐条问题;空切片 = 通过。principal 非空即可(身份解析是装配期事实,
// 域不收伪造形状的裁决权——与 rules 的 recipient 同裁决)。
func validateDeviceFields(principal, token, label string) []string {
	var problems []string
	if strings.TrimSpace(principal) == "" {
		problems = append(problems, "principal is required")
	}
	if strings.TrimSpace(token) == "" {
		problems = append(problems, "token is required")
	}
	if len(token) > maxDeviceTokenLen {
		problems = append(problems, fmt.Sprintf("token exceeds %d characters", maxDeviceTokenLen))
	}
	if token != strings.TrimSpace(token) {
		problems = append(problems, "token must not carry leading/trailing whitespace")
	}
	if label != strings.TrimSpace(label) {
		problems = append(problems, "label must not carry leading/trailing whitespace")
	}
	if len(label) > maxDeviceLabelLen {
		problems = append(problems, fmt.Sprintf("label exceeds %d characters", maxDeviceLabelLen))
	}
	for _, s := range []struct{ field, v string }{{"token", token}, {"label", label}} {
		for _, r := range s.v {
			if unicode.IsControl(r) {
				problems = append(problems, s.field+" contains control characters")
				break
			}
		}
	}
	return problems
}

// RegisterDevice 登记(或重登记)一块设备的推送关联。token 已存在时
// 所有权转移到 principal、label 更新、created_at 保留(写后必观察:
// upsert 回读落库行)。形状违规 typed SCHEMA_INVALID,不写半行。
func (s *Service) RegisterDevice(ctx context.Context, principal, token, label string) (Device, error) {
	if problems := validateDeviceFields(principal, token, label); len(problems) > 0 {
		return Device{}, errs.E(errs.CodeSchemaInvalid,
			"notify: device registration rejected: "+joinReasons(problems))
	}
	now := s.clock().UTC()
	id := ids.NewUID("pd-")
	var d Device
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		returned, err := opdb.New(tx).UpsertNotifyPushDevice(ctx, opdb.UpsertNotifyPushDeviceParams{
			ID: id, Principal: principal, Token: token, Label: label,
			CreatedAt: jsonx.FormatTime(now), UpdatedAt: jsonx.FormatTime(now),
		})
		if err != nil {
			return fmt.Errorf("notify: upsert push device: %w", err)
		}
		stored, err := opdb.New(tx).GetNotifyPushDeviceByToken(ctx, token)
		if err != nil {
			return err
		}
		if returned.ID != stored.ID || returned.CreatedAt != stored.CreatedAt || returned.UpdatedAt != stored.UpdatedAt ||
			stored.Principal != principal || stored.Token != token || stored.Label != label || stored.UpdatedAt != jsonx.FormatTime(now) {
			return errs.E(errs.CodeInternal, "notify: registered device differs from its transactional readback", "token", token)
		}
		created, err := jsonx.ParseTime(stored.CreatedAt)
		if err != nil {
			return fmt.Errorf("notify: parse created_at %q: %w", stored.CreatedAt, err)
		}
		updated, err := jsonx.ParseTime(stored.UpdatedAt)
		if err != nil {
			return fmt.Errorf("notify: parse updated_at %q: %w", stored.UpdatedAt, err)
		}
		d.ID = stored.ID
		d.Principal = stored.Principal
		d.Token = stored.Token
		d.Label = stored.Label
		d.CreatedAt = created
		d.UpdatedAt = updated
		return nil
	})
	if err != nil {
		return Device{}, err
	}
	return d, nil
}

// ListDevices 返回归属 principal 的设备,登记顺序(created_at, id);
// 无设备 = 空切片,不是错误。
func (s *Service) ListDevices(ctx context.Context, principal string) ([]Device, error) {
	var out []Device
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListNotifyPushDevices(ctx, principal)
		if err != nil {
			return fmt.Errorf("notify: query push devices: %w", err)
		}
		for _, row := range rows {
			d := Device{ID: row.ID, Principal: row.Principal, Token: row.Token, Label: row.Label}
			if d.CreatedAt, err = jsonx.ParseTime(row.CreatedAt); err != nil {
				return fmt.Errorf("notify: push device %s created_at %q is not canonical: %w", d.ID, row.CreatedAt, err)
			}
			if d.UpdatedAt, err = jsonx.ParseTime(row.UpdatedAt); err != nil {
				return fmt.Errorf("notify: push device %s updated_at %q is not canonical: %w", d.ID, row.UpdatedAt, err)
			}
			out = append(out, d)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// DeregisterDevice 注销一块设备(§11.3:设备注销撤销对应通知关联)。
// principal-scoped:未知 id 与越权注销他人设备同为 typed NOT_FOUND
// (不泄露存在性)。成功 1 行;RowsAffected 两段式,0 行不静默。
func (s *Service) DeregisterDevice(ctx context.Context, principal, id string) error {
	return s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).DeleteNotifyPushDevice(ctx, opdb.DeleteNotifyPushDeviceParams{
			ID: id, Principal: principal,
		})
		if err != nil {
			return fmt.Errorf("notify: deregister push device: %w", err)
		}
		if n == 0 {
			return errs.E(errs.CodeNotFound,
				"notify: push device not found for this principal", "id", id)
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "notify: device delete affected an unexpected row count", "id", id, "affected", fmt.Sprint(n))
		}
		_, err = opdb.New(tx).GetNotifyPushDeviceByID(ctx, id)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return err
		}
		return errs.E(errs.CodeInternal, "notify: deregistered device remains on transactional readback", "id", id)
	})
}

// devicesForPrincipal 是推送渠道的解析缝:Send 时把通知收件人映射到
// 设备 token 集合(§11.3 链路「NAS 通知出口交给所选渠道」)。无设备 =
// 空切片:推送是尽力提示,收件人无登记设备 = 无路由目标,渠道成功
// (站内记录不受影响)。
func (s *Service) devicesForPrincipal(ctx context.Context, principal string) ([]Device, error) {
	return s.ListDevices(ctx, principal)
}
