// baseline.go — §6.3 IMMICH_ALLOW_SETUP 配置基线的域面。Immich 的
// setup 入口(管理员注册页)由上游环境变量 IMMICH_ALLOW_SETUP 控制;
// 官方托管实例的基线纪律(immich.md §6.3 逐字):初始化完成后即
// closed,关闭日常 setup 入口;只有受控恢复流程可临时重新启用(open),
// 完成后必须再次 closed 并读回验证。
//
// 本文件钉词表、准入、转移与运行时比对规则。env 变量进 compose 声明面
// 与 .env 的管道属策展包(integrations/immich/compose.go)与安装/升级
// 动词,随对应票落地(协调点:基线列已在 v031 immich_instances,登记
// 编排腿 naslo-6xx.14 已落地——InitializeInstance 是
// AllowSetupBaseline/ConfigFingerprint 的生产写点,新登记行恒以
// InitialSetupBaseline() 登记)。运行时比对(naslo-6xx.13)落在
// EstablishSession 门:登录的前提是「这是登记的那个已初始化实例」,实
// 测初始化门(无凭据契约探针,ObserveServerConfig)与登记基线相容性由
// SetupGateDrift 在域面裁决,偏离即 typed configuration_drift 拒绝
// (README §4.4:drift 破坏认证前提,对应能力直接拒绝,不 fail-open)。
// 实例重验编排腿(VerifyInstance 对应物)仍未落地,不在本域预造——触
// 发点随备份消费腿(naslo-6xx.14 票面裁决),避免无调用者预造(纪律 10)。
package immich

import (
	"naslo/internal/errs"
)

// AllowSetupEnv 是上游控制 setup 入口的环境变量名(§6.3;策展事实,
// 不是参数)。
const AllowSetupEnv = "IMMICH_ALLOW_SETUP"

// setup 基线词表(CHECK 约束同词表,迁移 v030):closed 是唯一常态。
const (
	// SetupClosed 是初始化完成后的配置基线(日常形状)。
	SetupClosed = "closed"
	// SetupOpen 仅存在于受控恢复窗口(临时启用 setup 入口)。
	SetupOpen = "open"
)

// ValidateSetupBaseline 准入一个 setup 基线词(词表外一律拒绝:数据库
// CHECK 是第二道门,这里拒绝在先,不让坏词走到写事务)。
func ValidateSetupBaseline(v string) error {
	switch v {
	case SetupClosed, SetupOpen:
		return nil
	case "":
		return errs.E(errs.CodeSchemaInvalid, "allow-setup baseline is required", "field", "allowSetupBaseline")
	default:
		return errs.E(errs.CodeSchemaInvalid,
			"allow-setup baseline must be "+SetupClosed+" or "+SetupOpen,
			"field", "allowSetupBaseline")
	}
}

// InitialSetupBaseline 返回一个新登记实例的基线:初始化(§6.3 全流程)
// 完成即 closed——open 只能是显式受控恢复动作的结果,绝不作初始值。
func InitialSetupBaseline() string { return SetupClosed }

// ValidSetupTransition 裁决一次基线转移是否被域规则允许:closed → open
// 仅受控恢复;open → closed 是恢复收尾(必须读回验证,调用方职责)。
// 同词自转移幂等成立;任何其他组合是词表外状态,不存在。
func ValidSetupTransition(from, to string) bool {
	switch {
	case from == to:
		return true // 幂等
	case from == SetupClosed && to == SetupOpen:
		return true // 受控恢复窗口开启
	case from == SetupOpen && to == SetupClosed:
		return true // 恢复收尾
	default:
		return false
	}
}

// SetupGateDrift 裁决一次实测初始化门与登记 setup 基线是否相容(naslo-
// 6xx.13 运行时比对的纯判定;观测在调用面,裁决在域面)。closed 登记
// 基线的语义是「初始化已完成、setup 入口已关」,其可观测否定是契约钉
// 死的 isInitialized == false(setup 门重开:实例被重置/换库,或指向
// 了另一个未初始化实例——README §3「实例身份不连续时暂停旧映射」的
// typed 面)。open 是受控恢复窗口,窗口本就预期初始化门未就绪,不作此
// 判;恢复收尾的读回验证是恢复动词的职责,不是本判定。其余登记词不存在
// (准入在先)。
func SetupGateDrift(baseline string, observedInitialized bool) bool {
	return baseline == SetupClosed && !observedInitialized
}
