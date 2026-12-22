// photos_error.go — Photos 九态词的统一收口(naslo-6xx.10;README §9
// 「错误和状态规范」表 227-237 行)。九个状态词是产品词汇,一律钉在
// typed 错误的 Details["photosError"](API 层 errs 信封
// {"error":{code,message,details}} 原样透传);errs 码只承载传输语义,
// 本包不 Declare 新码(状态词 → 码的完整映射表是 nine_state_test.go 的
// TestImmichNineStateContract 注册表)。
//
// 策展客户端面(naslo/integrations/immich;只调用不改,README §12)是
// 上游观测的唯一来源,其 typed 折算(doc.go 错误纪律)只有五个发射形状:
//
//	上游 401 → UNAUTHORIZED       (control.go upstreamStatusError 唯一发射点)
//	上游 403 → PERMISSION_DENIED  (同上)
//	上游 404 → NOT_FOUND          (同上)
//	上游 413 → PAYLOAD_TOO_LARGE  (同上;配额/大小超限,naslo-6xx.20)
//	契约判定  → UNSUPPORTED       (contract.go JudgeContract 唯一发射点)
//	拨号失败 / 上游 5xx / 形状漂移 → DEPENDENCY_BLOCKED
//
// 消费侧在本文件折算九态词,两条分类规则:
//
//   - 按 typed 码:上游 401/403 → DEPENDENCY_BLOCKED + backend_auth_invalid
//     (失效的是我们密封落库的后端凭据——管理 key 或用户 session——不是
//     请求方的认证状态,不得透传成客户端 401/403,README §8);UNSUPPORTED
//     → DEPENDENCY_BLOCKED + backend_contract_mismatch(README §10.1
//     fail-closed)。这两个码在策展面各只有 upstreamStatusError /
//     JudgeContract 一个发射点,码即充分证据,无歧义。
//   - DEPENDENCY_BLOCKED 同码不同义(拨号失败/上游 5xx/形状漂移),两轨
//     区分(naslo-semx1 ⑤):分诊键优先——发射点把九态词钉在
//     Details[photosErrorKey] 随错误结构化随行时直接采信(依赖域四词,
//     见 dependencyWord),分诊事实不再依赖措辞;观测消息子串族为兼容
//     回退——策展面钉死的措辞族:"is unreachable" = 拨号失败
//     (backend_unavailable);"not the pinned contract shape" / "not the
//     pinned shape" / "not the declared endpoint" = 契约形状漂移
//     (backend_contract_mismatch)。回退措辞契约由 nine_state_test.go 的
//     注入用例经真实生产路径钉死,策展面措辞漂移在此红;键轨契约由同文
//     件 TestDependencyWordPrefersStructuredTriageKey 钉死。上游 5xx/响
//     应中断族保持无词的 DEPENDENCY_BLOCKED(观测状态码已如实进消息,
//     九态表无对应词,不硬贴)。
//
// 三个显式例外:albums/libraries 面的被点名资源缺席(上游 404)由
// photosLibraryFaceError 补钉 library_unavailable;revocation.go 的撤销
// 后端腿按 §4.3:153 把任何后端腿错误折算 OPERATION_UNCERTAIN
// (operation_uncertain),不走本分类——三态结果是该腿的契约;
// configuration_drift 是域判定发射不是上游折算——EstablishSession 的
// §6.3 基线运行时比对门(baseline.go SetupGateDrift;naslo-6xx.13)在
// 实测初始化门偏离登记基线时直接发 typed DEPENDENCY_BLOCKED + 本词,
// 观测与登记值进 details(jellyfin EstablishSession/VerifyInstance 的
// drift 词同语义,各自实现)。
package immich

import (
	"errors"
	"strings"

	"naslo/internal/errs"
)

// photosErrorKey 是九态词在 typed 错误 Details 里的固定键(信封 details
// 原样透传到 wire)。
const photosErrorKey = "photosError"

// 九态词表(README §9 表 227-237 行逐字;词是产品词汇,码映射见
// nine_state_test.go 注册表)。
const (
	photosBackendUnavailable      = "backend_unavailable"       // 后端不可达或健康失败
	photosBackendAuthInvalid      = "backend_auth_invalid"      // 管理或普通用户凭据失效
	photosMappingMissing          = "mapping_missing"           // Naslo 主体没有有效后端用户映射
	photosPermissionDenied        = "permission_denied"         // Naslo 或后端明确拒绝访问
	photosLibraryUnavailable      = "library_unavailable"       // 绑定库/挂载不可用
	photosBackendContractMismatch = "backend_contract_mismatch" // 当前上游版本/API 不在已验收契约内
	photosOperationUncertain      = "operation_uncertain"       // 写操作是否生效无法确认
	photosConfigurationDrift      = "configuration_drift"       // 实际后端设置偏离最后确认基线
)

// withPhotosError 在 typed 错误上钉九态词(不改码与消息;词只钉一次——
// 先到先钉,最内层语义优先)。非 typed 错误原样返回,不造词。
func withPhotosError(err error, word string) error {
	if err == nil || word == "" {
		return err
	}
	var e *errs.Error
	if !errors.As(err, &e) {
		return err
	}
	if e.Details == nil {
		e.Details = map[string]string{photosErrorKey: word}
		return err
	}
	if _, dup := e.Details[photosErrorKey]; !dup {
		e.Details[photosErrorKey] = word
	}
	return err
}

// rephotos 以新码重发一个 typed 错误并钉词(观测消息与原 details 保留;
// 只用于上游 401/403 → DEPENDENCY_BLOCKED 与 UNSUPPORTED →
// DEPENDENCY_BLOCKED 两个有唯一发射点的折算)。
func rephotos(err error, code errs.Code, word string) error {
	var e *errs.Error
	if !errors.As(err, &e) {
		return err
	}
	dup := *e
	dup.Code = code
	return withPhotosError(&dup, word)
}

// photosUpstreamError 是策展客户端面上抛错误的通用分类咽喉(数据面与
// 控制面共用;在每处上游调用返回路径收口,见 service_photos.go /
// service.go)。分类规则见文件头。
func photosUpstreamError(err error) error {
	if err == nil {
		return nil
	}
	switch {
	case isCode(err, errs.CodeUnauthorized), isCode(err, errs.CodePermissionDenied):
		// 上游 401/403(策展面唯一发射点 upstreamStatusError):后端凭据
		// 失效 → 依赖问题,不透传成客户端 401/403(README §8)。
		return rephotos(err, errs.CodeDependencyBlocked, photosBackendAuthInvalid)
	case isCode(err, errs.CodeUnsupported):
		// 契约判定拒绝(JudgeContract 唯一发射点):README §10.1。
		return rephotos(err, errs.CodeDependencyBlocked, photosBackendContractMismatch)
	case isCode(err, errs.CodeDependencyBlocked):
		return withPhotosError(err, dependencyWord(err))
	default:
		return err
	}
}

// photosLibraryFaceError 是 albums/libraries 面的分类(在通用咽喉之上补
// 「该面被点名资源缺席 = library_unavailable」):上游 404 是唯一缺席观
// 测(策展面 upstreamStatusError 唯一发射 NOT_FOUND),码保持 NOT_FOUND。
func photosLibraryFaceError(err error) error {
	if isCode(err, errs.CodeNotFound) {
		return withPhotosError(err, photosLibraryUnavailable)
	}
	return photosUpstreamError(err)
}

// dependencyWord 给 DEPENDENCY_BLOCKED 折算九态词(空 = 无词,保持裸码
// 如实上抛)。两轨(naslo-semx1 ⑤):
//   - 结构化分诊键优先:发射点把九态词钉在 Details[photosErrorKey] 随错
//     误结构化随行时直接采信——分诊事实不再依赖措辞,策展面措辞漂移改
//     不了分类。只采信依赖域四词(backend_unavailable / backend_auth_
//     invalid / backend_contract_mismatch / configuration_drift,九态表
//     上合法 riding DEPENDENCY_BLOCKED 的词);码域不匹配的键词是发射点
//     bug,不在本面洗白,落回消息轨。域面发射先例:service.go 非管理员
//     登记拒绝、connect.go 非管理员连接拒绝都在发射点钉键。
//   - 观测消息子串族为兼容回退(尚无键的存量发射):"is unreachable"
//     = 拨号失败(backend_unavailable);"not the pinned contract
//     shape" / "not the pinned shape" / "not the declared endpoint" =
//     契约形状漂移(backend_contract_mismatch)。回退措辞契约由
//     nine_state_test.go 的注入用例经真实生产路径钉死(策展面措辞漂移
//     在那里红);键轨上线后回退保留,两轨并存。
func dependencyWord(err error) string {
	var e *errs.Error
	if !errors.As(err, &e) {
		return ""
	}
	if keyed, ok := e.Details[photosErrorKey]; ok && photosDependencyWord(keyed) {
		return keyed
	}
	msg := e.Message
	switch {
	case strings.Contains(msg, "is unreachable"):
		return photosBackendUnavailable
	case strings.Contains(msg, "not the pinned contract shape"),
		strings.Contains(msg, "not the pinned shape"),
		strings.Contains(msg, "not the declared endpoint"):
		return photosBackendContractMismatch
	default:
		return ""
	}
}

// photosDependencyWord 判一个分诊键词是否依赖域的合法折算产出(本折算
// 面只产这四词;九态其余词各归其码域,见 photosUpstreamError 的码分支
// 与文件头例外段)。
func photosDependencyWord(word string) bool {
	switch word {
	case photosBackendUnavailable, photosBackendAuthInvalid,
		photosBackendContractMismatch, photosConfigurationDrift:
		return true
	default:
		return false
	}
}
