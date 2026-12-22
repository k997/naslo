package sync

// 端点能力门控(naslo-dpt.7;§8.2:「传输适配按实际端点能力提供」「没有
// 可靠枚举/条件写等必要能力的端点明确限制相应模式」)。裁决的落地面:
//
//   - CapabilityProber 是可选端口:transport 实现它,引擎在每轮 run 的
//     身份探测之前预检双侧能力(engine.go:模式禁用矩阵先于任何其他探测落
//     词,naslo-dpt.7 裁决次序)。能力缺失 → 对应模式 BLOCKED
//     (typed 词),绝不降级硬跑(工程纪律 7:能力不完整就拒绝);
//   - 探针是三态的:可达且能力可证 / 可达但确定性不支持
//     (ErrCapabilityUnsupported——能力裁决)/ 其余一切错误 = 不可达
//     (瞬态,没有能力裁决)。探针失败 ≠ 能力缺失:「现在连不上」永远
//     不被记成「端点没有能力」;
//   - 未实现本端口的 transport(本地文件适配器——SyncTransport 端口
//     契约结构性已含全部能力)跳过预检;远端适配器(如 SFTP)必须实现,
//     其能力事实来自真实协议观察(扩展协商、枚举页),不是静态假设。
//
// 模式禁用矩阵是纯函数(CapabilityModeMatrix / capabilityRefusalFor):
// 能力 → 模式可运行性的唯一权威,运行预检与查询面共用,永不漂移。

import (
	"context"
	"errors"
	"net/http"

	"naslo/internal/errs"
)

// EndpointCapability 是一个端点能力的词汇(§8.2 必要能力的可判子集)。
type EndpointCapability string

const (
	// CapEnumeration:可靠完整枚举——扫描能对 scope 产出完整清单
	// (TreeScan.Complete=true 才有依据)。缺失时一切模式禁用:枚举
	// 不完整的轮次是 BLOCKED,不存在可跑的模式。
	CapEnumeration EndpointCapability = "ENUMERATION"
	// CapFencedWrite:条件写——no-replace 创建与写前重验的条件替换都
	// 能被端点围栏(§8.2:「写前重验对侧」「不自动覆盖」)。缺失时一切
	// 传播模式禁用:每个模式都含 CREATE/UPDATE 面,无围栏的写是盲写。
	CapFencedWrite EndpointCapability = "FENCED_WRITE"
	// CapContentIdentity:判变依据——内容摘要或后端可靠内容版本
	// (§8.2:「内容摘要或后端可靠内容版本用于判变」;mtime/size 只能
	// 作扫描提示)。缺失时一切模式禁用:比较基线推不出任何判定。
	CapContentIdentity EndpointCapability = "CONTENT_IDENTITY"
	// CapConditionalDeletion:条件删除——删除传播能在「目的端仍在冻结
	// 版本上」的围栏内执行(SyncDeleter 端口契约)。仅 MIRROR_MIRROR
	// 需要;缺失时只禁用镜像含删除模式(镜像仅更新模式照常可跑——
	// 这是模式矩阵的不对称项,钉测钉死)。
	CapConditionalDeletion EndpointCapability = "CONDITIONAL_DELETION"
)

// EndpointCapabilities 是一次能力判定的结果:每个轴的能力事实。全部为
// false 且伴随 ErrCapabilityUnsupported = 端点类不支持(见探针三态)。
type EndpointCapabilities struct {
	Enumeration         bool
	FencedWrite         bool
	ContentIdentity     bool
	ConditionalDeletion bool
}

// FullCapabilities 是全部能力成立的端点(本地文件适配器的结构性事实)。
func FullCapabilities() EndpointCapabilities {
	return EndpointCapabilities{
		Enumeration: true, FencedWrite: true,
		ContentIdentity: true, ConditionalDeletion: true,
	}
}

// CodeCapabilityUnsupported:探针的确定性「不支持」裁决——端点可达,
// 但确定性不支持本 transport 类(协议不符/缺必要子系统/缺必要扩展)。
// 与瞬态不可达严格分离:本码是能力裁决,其余探针错误不是。
const CodeCapabilityUnsupported = errs.Code("CAPABILITY_UNSUPPORTED")

// ErrCapabilityUnsupported 是「不支持」裁决的 sentinel(适配器经 %w
// 携带细节;引擎与调用面用 errors.Is 判决)。
var ErrCapabilityUnsupported = &errs.Error{Code: CodeCapabilityUnsupported,
	Message: "endpoint is reachable but deterministically does not support this transport class"}

// CapabilityProber 是端点能力探针端口。实现者的三态纪律:
//
//  1. 返回 (caps, nil):端点可达,能力事实经真实协议观察证实;
//  2. 返回包着 ErrCapabilityUnsupported 的错误:端点可达,但确定性
//     不支持本 transport 类——这是能力裁决(端点类缺席,一切模式禁用);
//  3. 返回其他错误:不可达/凭据失败/超时——瞬态事实,没有能力裁决
//     (探针失败 ≠ 能力缺失;端点可能完全有能力,只是此刻无法证明)。
//
// 探针必须非破坏性:只读观察(握手、realpath、枚举首页),不写端点。
type CapabilityProber interface {
	ProbeCapabilities(ctx context.Context, ep EndpointSelector) (EndpointCapabilities, error)
}

// BLOCKED 原因词(能力面;与 vocab.go 的既有词同族)。
const (
	// BlockedCapabilityEndpointUnsupported:探针的端点类裁决——端点
	// 可达但确定性不支持本 transport 类。一切模式禁用。
	BlockedCapabilityEndpointUnsupported = "ENDPOINT_CAPABILITY_UNSUPPORTED"
	// BlockedCapabilityEnumeration:枚举能力缺失。
	BlockedCapabilityEnumeration = "ENUMERATION_UNSUPPORTED"
	// BlockedCapabilityConditionalWrite:条件写能力缺失。
	BlockedCapabilityConditionalWrite = "CONDITIONAL_WRITE_UNSUPPORTED"
	// BlockedCapabilityContentIdentity:判变依据缺失(既无内容摘要也
	// 无后端可靠版本)。
	BlockedCapabilityContentIdentity = "CONTENT_IDENTITY_UNSUPPORTED"
	// 删除能力缺失沿用既有词 BlockedDeletionUnsupported
	// (DELETION_UNSUPPORTED,vocab.go):同一个事实——删除传播不可执行
	// ——无论是 transport 未实现 SyncDeleter 还是端点缺条件删除能力。
)

func init() {
	errs.Declare(CodeCapabilityUnsupported)
	errs.Define(CodeCapabilityUnsupported, http.StatusNotImplemented, errs.Terminal)
}

// modeCapabilityRequirements 是传播运行类的必要能力(源/目的两侧;§8.2
// 「没有可靠枚举/条件写等必要能力的端点明确限制相应模式」的矩阵权威)。
// legacy("")与 MIRROR_UPDATE、MIRROR_MIRROR 的传播面同需求:比较需要
// 「判变+双侧枚举」,传播需要「目的端围栏写」;源侧不需要写能力(单向
// 比较源只读)。TWO_WAY(naslo-rd6.2)双侧都是合法写面(行2 反向传播把
// 源端作为写目标),双侧都要求围栏写。删除传播面的额外需求不在此表达
// (它是策略/授权条件,不是模式恒量),见 capabilityPreflight 的删除轴。
func modeCapabilityRequirements(class string) (src, dst EndpointCapabilities) {
	if class == DirectionTWO_WAY {
		want := EndpointCapabilities{Enumeration: true, FencedWrite: true, ContentIdentity: true}
		return want, want
	}
	return EndpointCapabilities{Enumeration: true, ContentIdentity: true},
		EndpointCapabilities{Enumeration: true, FencedWrite: true, ContentIdentity: true}
}

// modeNeedsConditionalDeletion 报告模式是否含删除传播面。
func modeNeedsConditionalDeletion(mode string) bool {
	return mode == ModeMirrorMirror
}

// capabilityAxisRefusal 按固定轴序(枚举→判变→条件写→条件删除)对一
// 侧Requirements与事实,返回第一个缺失轴的 BLOCKED 词;"" = 该侧满足。
// 固定轴序保证同一能力事实永远产出同一原因词(判定确定性,不是 UI 偏好)。
func capabilityAxisRefusal(want, have EndpointCapabilities, deletion bool) string {
	switch {
	case want.Enumeration && !have.Enumeration:
		return BlockedCapabilityEnumeration
	case want.ContentIdentity && !have.ContentIdentity:
		return BlockedCapabilityContentIdentity
	case want.FencedWrite && !have.FencedWrite:
		return BlockedCapabilityConditionalWrite
	case deletion && !have.ConditionalDeletion:
		return BlockedDeletionUnsupported
	}
	return ""
}

// capabilityRefusalFor 是运行预检的判定:运行类在双侧能力事实下的第一个
// 禁用词("" = 可运行)。先源后目的、轴序固定——同一事实同一词。删除轴
// 由调用方按 mandate 追加(capabilityPreflight:双向只对 DeletePolicy=
// MIRROR 的作业要求双侧条件删除;矩阵的 MIRROR_MIRROR 行按模式恒量要求
// 目的端条件删除)。
func capabilityRefusalFor(class string, src, dst EndpointCapabilities) string {
	srcWant, dstWant := modeCapabilityRequirements(class)
	if word := capabilityAxisRefusal(srcWant, src, false); word != "" {
		return word
	}
	return capabilityAxisRefusal(dstWant, dst, modeNeedsConditionalDeletion(class))
}

// ModeGate 是模式禁用矩阵的一行:一个模式在给定能力事实下的可运行性
// 与禁用词(typed 如实:哪个模式、因缺什么能力禁用)。查询面与预检
// 共用同一判定(capabilityRefusalFor),永不漂移。
type ModeGate struct {
	Mode string
	// Enabled=false 时 Reason 携带禁用词;Enabled=true 时恒空。
	Enabled bool
	Reason  string
}

// CapabilityModeMatrix 返回全部已知模式在双侧能力事实下的逐项判定
// (按词表顺序:legacy、MIRROR_UPDATE、MIRROR_MIRROR)。这是「哪个模式
// 因缺什么能力禁用」的如实呈现面:端点能力观察出炉后,产品面把本矩阵
// 逐行投影给用户,不发明第二套判定。
func CapabilityModeMatrix(src, dst EndpointCapabilities) []ModeGate {
	modes := []string{"", ModeMirrorUpdate, ModeMirrorMirror}
	out := make([]ModeGate, 0, len(modes))
	for _, mode := range modes {
		reason := capabilityRefusalFor(mode, src, dst)
		out = append(out, ModeGate{Mode: mode, Enabled: reason == "", Reason: reason})
	}
	return out
}

// capabilityPreflight 是引擎运行预检(每轮扫描之前):探测双侧能力并对
// 当轮运行类跑禁用矩阵。返回 (blockedWord, nil) = 被禁用,run 应以该词
// BLOCKED;("", nil) = 可运行。探针三态:ErrCapabilityUnsupported →
// ENDPOINT_CAPABILITY_UNSUPPORTED(确定性裁决);其余错误 →
// ENDPOINT_UNAVAILABLE(瞬态,没有能力裁决)。
//
// 运行类与删除轴(能力门控与运行形状一致,不过 gated 也不缺 gated):
//   - 运行类 = 作业模式;Direction=TWO_WAY 的作业类为 TWO_WAY(双侧都
//     是合法写面,双侧都要求枚举/判变/围栏写);
//   - 删除轴:MIRROR_MIRROR 恒要求目的端条件删除(模式恒量);双向只对
//     删除策略 MIRROR(声明删除传播面)的作业要求双侧条件删除——双向
//     删除可落在任一侧,而 KEEP_REMOTE 的双向作业没有删除面,不得因
//     缺删除能力禁用可运行的配置。
func capabilityPreflight(ctx context.Context, prober CapabilityProber,
	job JobRow, src, dst EndpointSelector,
) (string, error) {
	class := job.Mode
	if job.Direction == DirectionTWO_WAY {
		class = DirectionTWO_WAY
	}
	srcCaps, err := prober.ProbeCapabilities(ctx, src)
	if err != nil {
		return probeVerdictWord(err), nil
	}
	dstCaps, err := prober.ProbeCapabilities(ctx, dst)
	if err != nil {
		return probeVerdictWord(err), nil
	}
	if word := capabilityRefusalFor(class, srcCaps, dstCaps); word != "" {
		return word, nil
	}
	if job.Direction == DirectionTWO_WAY && job.DeletePolicy == DeleteMIRROR {
		// 删除传播显式启用的双向作业:删除可落在任一侧,双侧都要求条件
		// 删除能力(轴序同矩阵:先源后目的)。
		if !srcCaps.ConditionalDeletion || !dstCaps.ConditionalDeletion {
			return BlockedDeletionUnsupported, nil
		}
	}
	return "", nil
}

// probeVerdictWord 把探针错误翻译成 BLOCKED 词:只有 ErrCapabilityUnsupported
// 是能力裁决;其余(不可达/凭据/超时)按瞬态处理——「现在连不上」
// 永远不被记成「端点没有能力」。
func probeVerdictWord(err error) string {
	if errors.Is(err, ErrCapabilityUnsupported) {
		return BlockedCapabilityEndpointUnsupported
	}
	return BlockedEndpointUnavailable
}
