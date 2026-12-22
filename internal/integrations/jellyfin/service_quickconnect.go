// service_quickconnect.go — Quick Connect 能力开关的 Service 级动词
// (naslo-6xx.6.2:供给/e2e 装配需要导出面;包内 endpoint 类型不出包)。
//
// 形状按 12.1.0 实测钉死(证据 = matrix_test.go 矩阵腿 A 同一批断言):
// /System/Configuration 顶层 QuickConnectAvailable 是开关;写入必须读全
// 量-改位-写全量(204),翻转后公开端点 /QuickConnect/Enabled → true。
package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"naslo/internal/errs"
)

// QuickConnectEnabled 报告唯一已登记实例的 Quick Connect 能力(公开端点
// 观察;EstablishSession 的前置事实)。
func (s *Service) QuickConnectEnabled(ctx context.Context) (bool, error) {
	st, err := s.resolveInstance(ctx)
	if err != nil {
		return false, err
	}
	ctl, err := s.controlEndpoint(ctx, st)
	if err != nil {
		return false, err
	}
	return ctl.QuickConnectEnabled(ctx)
}

// EnableQuickConnect 打开唯一已登记实例的 Quick Connect 能力(控制面;
// 读全量-改位-写全量,写后读回验证)。能力缺席是 EstablishSession 的
// configuration_drift 拒绝原因——本动词是显式的恢复动作,绝不隐式调用。
func (s *Service) EnableQuickConnect(ctx context.Context) error {
	st, err := s.resolveInstance(ctx)
	if err != nil {
		return err
	}
	ctl, err := s.controlEndpoint(ctx, st)
	if err != nil {
		return err
	}
	// 读全量:配置对象是上游完整状态,部分体不是写入契约(users.go
	// UserPolicy 同一实测纪律)。
	raw, err := ctl.callBody(ctx, http.MethodGet, "/System/Configuration")
	if err != nil {
		return err
	}
	var cfg map[string]json.RawMessage
	if err := json.Unmarshal(raw, &cfg); err != nil {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin system configuration is not the pinned contract JSON: %v", err))
	}
	cfg["QuickConnectAvailable"] = json.RawMessage("true")
	body, err := json.Marshal(cfg)
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode configuration: %v", err))
	}
	if err := ctl.call(ctx, http.MethodPost, "/System/Configuration", nil, body, nil); err != nil {
		return err
	}
	// 写后读回:公开端点是权威观察(204 不是证据)。
	enabled, err := ctl.QuickConnectEnabled(ctx)
	if err != nil {
		return err
	}
	if !enabled {
		return mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			"jellyfin answered configuration write but Quick Connect is still disabled; treat as configuration drift")
	}
	return nil
}
