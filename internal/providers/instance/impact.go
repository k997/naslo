package instance

import (
	"fmt"
	"strings"

	"naslo/internal/errs"
)

type Action string

const (
	// Config replacement may also restart a process; affected resources must
	// disclose that effect. The API's NAS Admin gate supplies role authority.
	ActionConfigApply Action = "config.apply"
	// ActionUsersWrite replaces shared account/directory mappings.
	ActionUsersWrite   Action = "users.write"
	ActionProcessStart Action = "process.start"
	ActionProcessStop  Action = "process.stop"
)

// KnownAction reports whether the action belongs to the closed vocabulary.
func KnownAction(a Action) bool {
	switch a {
	case ActionConfigApply, ActionUsersWrite, ActionProcessStart, ActionProcessStop:
		return true
	}
	return false
}

// Impact 是一次实例级动作的影响面说明(§4.1:必须说明受影响资源)。
// Affected 由申报方(Provider/装配)如实列全——本面不推断受影响资源,
// 验证目标、动作词与资源清单；角色授权在管理 API 面逐请求检查。
// JSON 形状即 API/UI 呈现形状(确认流直接上屏)。
type Impact struct {
	// InstanceUID 是动作作用到的已登记实例(pin-*,登记面铸造)。
	InstanceUID string `json:"instanceUid"`
	// Provider 是动作归属的 Provider 类别词。
	Provider string `json:"provider"`
	// Action 是实例级动作词汇。
	Action Action `json:"action"`
	// Affected 是受影响资源的人类可读清单(binding 名/共享面/进程形态),
	// 由申报方提供;空清单对整份配置类动作不诚实,typed 拒绝。
	Affected []string `json:"affected"`
	// Reason 是为什么这是实例级动作的一句话(呈现素材)。
	Reason string `json:"reason,omitempty"`
}

// Validate requires a registry UID, a known action, and affected resources.
// It validates the declaration; identity continuity and role authority have
// independent checks at their existing boundaries.
func (im Impact) Validate() error {
	if err := ValidUID(im.InstanceUID); err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("instance impact: %v", err), "field", "instanceUid")
	}
	if !KnownAction(im.Action) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("instance impact: action %q is not in the instance-action vocabulary", im.Action),
			"field", "action", "action", string(im.Action))
	}
	if len(im.Affected) == 0 {
		return errs.E(errs.CodeSchemaInvalid,
			"instance impact requires the affected-resource list (architecture.md §4.1)",
			"field", "affected")
	}
	for _, a := range im.Affected {
		if strings.TrimSpace(a) == "" {
			return errs.E(errs.CodeSchemaInvalid,
				"instance impact affected-resource entries must not be empty", "field", "affected")
		}
	}
	return nil
}
