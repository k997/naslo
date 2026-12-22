package gerbera

// 观察器(naslo-lim.7;三级证据链 + 容器轴 + 占用轴,各自 typed、互不
// 冒充——§5.2「配置可解析、reload 成功和服务可用是三种不同证据」;
// 形状照 ftpsftp observer 裁剪):
//
//	L1 门面探测 — 声明端口上的 description.xml 取回 + friendlyName/UDN
//	    与声明核对(face.go)。连接拒绝 = 确证负;身份不符 = 端口在讲
//	    别的实例,确证负;超时/不可解码 = 证据没赚到,Unknown。
//	L2 结构解析 — plan.json(封闭键集 + NAS 锚)与 config.xml(NAS 锚
//	    + 元素封闭集 + 恒发射基线逐字核对)的 typed 解析。这是文件面
//	    证据,不证明任何运行中容器装载了它(进程无热加载,实测钉死)。
//	L3 读回比对 — plan 字节全等;config.xml 与「plan 重渲染产物」逐字
//	    全等;漂移时分级诊断(结构损坏 / 空白级改动 / 管理值变更)。
//	    plan 缺席(首落盘前)= 结构证据按缺席呈现,不发明观察。
//	容器轴 — docker inspect 的状态投影(deploy.go State;缺席 = 未
//	    部署/已移除的事实)。观察是读面:不跑引擎闸——引擎/容器的事
//	    实问题正是观察要暴露的。
//	占用轴 — UDP 1900 与声明端口的真实占用表(occupancy.go)。
//
// 汇总落 availability 词汇(storage 既有 Available/Unavailable/Unknown,
// 不发明第二套):任一轴 Unknown → Unknown;任一轴确证负(容器缺席、
// 门面否定、文件漂移/损坏)→ Unavailable;全正(容器 running + 门面
// Served + 双文件 Match)→ Available。折叠是呈现层的一次性映射,逐轴
// 证据在 Observation 中保留,永不互相折叠掉。

import (
	"errors"
	"fmt"
	"io/fs"
	"os"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// L2Outcome 是一次结构解析的三态结局。
type L2Outcome string

const (
	// StructValid:NAS 锚在场、键集封闭、形状可解码。
	StructValid L2Outcome = "Valid"
	// StructInvalid:确证负——锚缺失、未知键/元素、形状损坏。
	StructInvalid L2Outcome = "Invalid"
	// StructUnknown:证据没赚到(文件缺席由 L3 的 Unknown 臂承担;本轴
	// 的 Unknown 预留给不可解码的通道错误)。
	StructUnknown L2Outcome = "Unknown"
)

// L2Result 是 L2 证据(带解码投影;身份核对与诊断用)。
type L2Result struct {
	Outcome L2Outcome `json:"outcome"`
	Detail  string    `json:"detail,omitempty"`
	// Plan 在场时携带解码投影(plan 轴;config 轴用 DecodeConfigResult)。
	Plan ConfigInput `json:"-"`
}

// L3Outcome 是一次读回比对的三态结局。
type L3Outcome string

const (
	BytesMatch   L3Outcome = "Match"
	BytesDrift   L3Outcome = "Drift"
	BytesUnknown L3Outcome = "Unknown"
)

// L3Result 是 L3 证据:断言管理文件的字节身份。Drift 的 Diagnosis 分级:
//   - "bytes are empty: nothing was read back" → Unknown(证据缺失);
//   - "…no longer parses…" — 结构损坏(最危险一类);
//   - "…bytes changed outside the semantic surface…" — 空白/缩进级改动
//     (管理值未变,仍是漂移);
//   - "…managed values changed" — 语义面变了(最危险的管理类)。
//
// 诊断是呈现素材,不改变 Drift 本身;观察器不替消费者降级(ftpsftp 同款)。
type L3Result struct {
	Outcome        L3Outcome `json:"outcome"`
	Diagnosis      string    `json:"diagnosis,omitempty"`
	ExpectedDigest string    `json:"expectedDigest,omitempty"`
	ObservedDigest string    `json:"observedDigest,omitempty"`
}

// Observation 是一次完整观察:协议门面 + 双管理文件的结构与字节身份 +
// 容器轴 + 占用轴。各轴独立保留,折叠永不改写轴。
type Observation struct {
	Face           *FaceProbe     `json:"face,omitempty"`
	Plan           L2Result       `json:"plan"`
	Config         L2Result       `json:"config"`
	RenderedPlan   L3Result       `json:"renderedPlan"`
	RenderedConfig L3Result       `json:"renderedConfig"`
	Container      ContainerState `json:"container"`
	Occupancy      Occupancy      `json:"occupancy"`
	Availability   string         `json:"availability"`
}

// observeFiles 填充文件轴(L2 结构 + L3 字节)。Apply 的结算用它:Apply
// 的裁决上限是文件面,运行中容器的门面(L1)不属于 Apply 的结算事实。
// planBytes/configBytes 由调用方读回传入;任一文件缺席 = 该文件的结构
// 证据按缺席呈现(首落盘前的合法空态,不发明观察)。
func observeFiles(obs *Observation, in ConfigInput, planBytes, configBytes []byte) error {
	artPlan, err := RenderPlan(in)
	if err != nil {
		return err
	}
	artConfig, err := RenderConfig(in)
	if err != nil {
		return err
	}
	// plan 轴。
	if len(planBytes) == 0 {
		obs.Plan = L2Result{Outcome: StructUnknown, Detail: "the plan is absent (first landing): no structural evidence yet"}
		obs.RenderedPlan = L3Result{Outcome: BytesUnknown, ExpectedDigest: artPlan.Digest,
			Diagnosis: "no plan bytes were read back (first landing)"}
	} else {
		body := string(planBytes)
		if pin, perr := PlanInputOf(body); perr != nil {
			obs.Plan = L2Result{Outcome: StructInvalid, Detail: perr.Error()}
		} else {
			obs.Plan = L2Result{Outcome: StructValid, Plan: pin}
		}
		obs.RenderedPlan = comparePlan(artPlan, body)
	}
	// config 轴。
	if len(configBytes) == 0 {
		obs.Config = L2Result{Outcome: StructUnknown, Detail: "the config is absent: no structural evidence yet"}
		obs.RenderedConfig = L3Result{Outcome: BytesUnknown, ExpectedDigest: artConfig.Digest,
			Diagnosis: "no config bytes were read back"}
	} else {
		body := string(configBytes)
		decoded, derr := DecodeConfig(body)
		if derr != nil {
			obs.Config = L2Result{Outcome: StructInvalid, Detail: derr.Error()}
		} else {
			obs.Config = L2Result{Outcome: StructValid}
			if decoded.InstanceUID != in.InstanceUID {
				obs.Config = L2Result{Outcome: StructInvalid,
					Detail: fmt.Sprintf("the config anchor carries instance %q, the plan carries %q: the two managed artifacts do not belong to one generation", decoded.InstanceUID, in.InstanceUID)}
			}
		}
		obs.RenderedConfig = compareConfig(artConfig, in, body, decoded, derr)
	}
	return nil
}

// comparePlan 比对 plan 读回字节与渲染产物(字节全等;plan 是 NAS 独占
// 产物,没有语义等价面——任何字节差异都是漂移)。
func comparePlan(art Artifact, body string) L3Result {
	observed := sha256Sum(body)
	r := L3Result{ExpectedDigest: art.Digest, ObservedDigest: observed}
	if observed == art.Digest {
		r.Outcome = BytesMatch
		r.Diagnosis = "plan bytes are byte-identical to the rendered artifact"
		return r
	}
	if len(body) == 0 {
		r.Outcome = BytesUnknown
		r.Diagnosis = "plan bytes are empty: nothing was read back"
		return r
	}
	r.Outcome = BytesDrift
	r.Diagnosis = "plan bytes changed outside the rendered artifact: the NAS-owned plan has drifted (hand edits are never part of the managed state)"
	return r
}

// compareConfig 比对 config.xml 读回字节与「plan 重渲染产物」;漂移时经
// L2 解码分级诊断(结构损坏 / 空白级 / 管理值变更)。
func compareConfig(art Artifact, in ConfigInput, body string, decoded DecodeConfigResult, derr error) L3Result {
	observed := sha256Sum(body)
	r := L3Result{ExpectedDigest: art.Digest, ObservedDigest: observed}
	if observed == art.Digest {
		r.Outcome = BytesMatch
		r.Diagnosis = "config bytes are byte-identical to the plan's rendered artifact"
		return r
	}
	if len(body) == 0 {
		r.Outcome = BytesUnknown
		r.Diagnosis = "config bytes are empty: nothing was read back"
		return r
	}
	r.Outcome = BytesDrift
	switch {
	case derr != nil:
		r.Diagnosis = fmt.Sprintf("config no longer parses as the NAS-managed shape: %v", derr)
	default:
		want, werr := RenderConfig(in)
		if werr != nil {
			r.Diagnosis = "the rendered expectation itself failed: " + werr.Error()
			break
		}
		expectDecoded, eerr := DecodeConfig(want.Body)
		if eerr == nil && decodeConfigEqual(decoded, expectDecoded) {
			r.Diagnosis = "config bytes changed outside the semantic surface (whitespace/indentation): the managed values still equal the plan's generation"
		} else {
			r.Diagnosis = "config re-decodes to different managed values than the plan's generation (hand edits or a foreign deployment)"
		}
	}
	return r
}

// FoldObservation 折叠为 availability 词汇:Unknown 优先(不可观察≠健康),
// 其次任一确证负,全正才 Available。
func FoldObservation(obs Observation) string {
	if obs.Face != nil && obs.Face.Outcome == FaceUnknown {
		return storage.AvailabilityUnknown
	}
	negatives := 0
	if obs.Face != nil && obs.Face.Outcome == FaceNotServed {
		negatives++
	}
	for _, axis := range []struct {
		l2 L2Result
		l3 L3Result
	}{
		{obs.Plan, obs.RenderedPlan},
		{obs.Config, obs.RenderedConfig},
	} {
		if axis.l2.Outcome == StructUnknown || axis.l3.Outcome == BytesUnknown {
			return storage.AvailabilityUnknown
		}
		if axis.l2.Outcome == StructInvalid || axis.l3.Outcome == BytesDrift {
			negatives++
		}
	}
	if obs.Container.Present && obs.Container.Running {
		// 在跑:门面与文件轴的事实已经参与判定。
	} else if obs.Container.Present || obs.Container.Detail != "" {
		negatives++ // 缺席或已退出:确证负(未部署/已移除/已退出)。
	} else {
		return storage.AvailabilityUnknown // 容器轴证据没赚到。
	}
	if negatives > 0 {
		return storage.AvailabilityUnavailable
	}
	return storage.AvailabilityAvailable
}

// foldFilesOnly 是 Apply 结算的文件面折叠(§5.2:Apply 的裁决上限是文件
// 面,容器轴/门面是独立 Observe 的事实,互不冒充):文件轴 Unknown →
// Unknown;任一确证负 → Unavailable;全正 → Available。
func foldFilesOnly(obs Observation) string {
	negatives := 0
	for _, axis := range []struct {
		l2 L2Result
		l3 L3Result
	}{
		{obs.Plan, obs.RenderedPlan},
		{obs.Config, obs.RenderedConfig},
	} {
		if axis.l2.Outcome == StructUnknown || axis.l3.Outcome == BytesUnknown {
			return storage.AvailabilityUnknown
		}
		if axis.l2.Outcome == StructInvalid || axis.l3.Outcome == BytesDrift {
			negatives++
		}
	}
	if negatives > 0 {
		return storage.AvailabilityUnavailable
	}
	return storage.AvailabilityAvailable
}

// ObserveFiles 是文件面观察的导出面(control.go 的 Apply 结算消费;
// 输入形状 bug typed 422 上抛)。Availability 是文件面折叠(foldFilesOnly
// ——容器轴/门面是独立 Observe 的事实,互不冒充)。
func ObserveFiles(in ConfigInput, planBytes, configBytes []byte) (Observation, error) {
	obs := Observation{}
	if err := observeFiles(&obs, in, planBytes, configBytes); err != nil {
		return Observation{}, err
	}
	obs.Availability = foldFilesOnly(obs)
	return obs, nil
}

// ReadManagedFiles 读回两个管理文件(装配的观察缝;缺席 = 空字节 +
// 缺席事实;其它读失败 typed 上抛——理解不了现状就不观察)。
func ReadManagedFiles(paths Paths) (planBytes, configBytes []byte, err error) {
	if err := paths.Validate(); err != nil {
		return nil, nil, err
	}
	planBytes, err = os.ReadFile(paths.PlanPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("gerbera observe: the managed plan %s is unreadable: %v", paths.PlanPath, err))
	}
	configBytes, err = os.ReadFile(paths.ConfigPath)
	if err != nil && !errors.Is(err, fs.ErrNotExist) {
		return nil, nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("gerbera observe: the managed config %s is unreadable: %v", paths.ConfigPath, err))
	}
	return planBytes, configBytes, nil
}
