package protection

// captureview.go — Backup 复用 Snapshot 一致性读视图(naslo-dpt.8,
// architecture.md §8.1「可用时先取快照获取稳定读取视图;否则说明活文件
// 备份的一致性限制」)。
//
// 语义(验收契约逐字):有快照引擎的空间,backup 运行前取快照作为读取
// 视图,恢复点记录来源与一致性属性;无引擎/引擎失败,恢复点如实标注活
// 文件一致性限制,不伪造一致。
//
// 生命周期(临时快照,不泄漏):
//
//	获取(acquire)= 探测支持 + 创建(经既有 SnapshotEngine 端口,dpt.1)
//	捕获          = restic Capture 以视图宿主路径为源(装配解析)
//	释放(release)= 捕获返回后立即释放临时快照(含失败路径——每个创建
//	                之后的退出路径都过释放腿;结局不可证明如实留痕)
//
// 能力组合门(discipline 7:能力不完整就拒绝,不静默降级):
//
//	临时快照的创建与释放是一组能力——引擎只带创建不带释放时,逐 run
//	制造无法回收的快照是无界泄漏,按组合关闭:不取视图,回退活路径,
//	一致性属性如实记 SNAPSHOT_VIEW_RELEASE_UNAVAILABLE。释放能力由
//	引擎的可选扩展接口(SnapshotViewRelease,BatchRestorer 同族)携带;
//	当前 btrfs 装配(d3z.9 端口逐字:「删除不在本票端口」)不带释放
//	扩展,生产装配因此走活路径腿——释放动词落地(Provider 删除类)
//	后 SNAPSHOT_VIEW 腿自动激活,域面零改动。
//
// 分层(archtest 规则 (a)):本域看不见 storage。source 路径 → 空间 UID、
// 空间 → 视图宿主路径的解析是存储绑定知识,由装配经 CaptureViewResolver
// 注入(与 SnapshotEngine 端口的 spaceUID 寻址同族;类型投影在 cmd/nasd
// 闭合)。本域只拥有:何时取视图、生命周期、回退语义、typed 词汇。
//
// 三态纪律:创建结局不可证明(ErrUncertain)不是失败也不是成功——域先
// 释放对账(名字取自引擎 typed 错误的 details["snapshot"],端口契约),
// 释放成功则运行确定性失败(捕获从未开始,零残留,重跑收敛);释放也不
// 可证明才封存 interrupted(残留名字进消息,重观察入口)。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log"

	"naslo/internal/errs"
)

// 一致性来源词(恢复点 receipt 的 consistency.source;逐字上屏)。
const (
	// ConsistencySourceSnapshotView:捕获源是运行前创建的快照读视图。
	ConsistencySourceSnapshotView = "SNAPSHOT_VIEW"
	// ConsistencySourceLiveFile:捕获源是活路径(无引擎/引擎失败/能力
	// 组合不完整——reason 携带逐字原因,不伪造一致)。
	ConsistencySourceLiveFile = "LIVE_FILE"
	// ConsistencySourceAdopted:本轮采纳既有引擎产物(零重捕),一致性
	// 属性不在本轮重证;manifest root 是既有来源证据。
	ConsistencySourceAdopted = "ADOPTED_ENGINE_ARTIFACT"
)

// 活路径回退的 typed reason 词(consistency.reason;引擎探测词逐字透传,
// 本表只定义域自有词)。
const (
	// ReasonCaptureViewNotWired:本装配未接入视图解析器(EnableCaptureViews
	// 未调用)——视图面整体关闭的诚实原因。
	ReasonCaptureViewNotWired = "CAPTURE_VIEW_RESOLVER_NOT_WIRED"
	// ReasonCaptureSourceOffSpace:源路径不在任何已绑定空间上(任务源
	// 允许任意绝对路径;不在快照引擎可服务的空间上=无视图可取)。
	ReasonCaptureSourceOffSpace = "SOURCE_OFF_SNAPSHOT_SPACE"
	// ReasonSnapshotViewReleaseUnavailable:引擎不支持快照但缺少释放能力
	// (能力组合不完整)——为不制造无界泄漏按组合关闭(discipline 7)。
	ReasonSnapshotViewReleaseUnavailable = "SNAPSHOT_VIEW_RELEASE_UNAVAILABLE"
)

// CaptureConsistency 是一次捕获的一致性属性(恢复点 receipt 与运行
// result 共用同形文档;source 必填,其余按 source 携带):
//
//	SNAPSHOT_VIEW: space+snapshot 必带;released=true = 释放已证实
//	(事后重列缺席);released 缺省 = 释放未完成,note 携带残留事实
//	(released 与 note 互斥不双写——释放完成无残注,未完成必有注)。
//	LIVE_FILE: reason 必带(禁用词/引擎探测词逐字)。
//	ADOPTED_ENGINE_ARTIFACT: 无附加字段(manifest root 即来源证据)。
type CaptureConsistency struct {
	Source   string `json:"source"`
	SpaceUID string `json:"space,omitempty"`
	Snapshot string `json:"snapshot,omitempty"`
	Released bool   `json:"released,omitempty"`
	Reason   string `json:"reason,omitempty"`
	Note     string `json:"note,omitempty"`
}

// CaptureView 是一次运行取到的快照读视图:Path 是视图根的宿主绝对路径
// (restic Capture 的源),由装配的 ViewPath 解析;本域不解释其形状。
type CaptureView struct {
	SpaceUID     string
	SnapshotName string
	Path         string
}

// SnapshotViewRelease 是 SnapshotEngine 端口的可选释放扩展(BatchRestorer
// 同族:携带即启用,缺席按能力组合关闭)。语义契约:
//
//   - ReleaseSnapshot 销毁恰好一个具名快照并以引擎自身观察面证实其缺席
//     (事后重列;安静回执不自证销毁——与 storage 域 gone-verify 同纪律);
//   - 被杀的销毁(结局不可证明)包 ErrUncertain;确定性拒绝 typed 原样。
//
// 配套契约:SnapshotEngine.CreateSnapshot 的 ErrUncertain 必须携带
// details["snapshot"]=名字未证实的创建(域的释放对账输入——结局不明
// 时域以该名字尝试回收,收窄不可证明窗口)。
type SnapshotViewRelease interface {
	ReleaseSnapshot(ctx context.Context, spaceUID, snapshotName string) error
}

// CaptureViewResolver 是装配注入的存储绑定知识(archtest (a):source→
// 空间、空间→视图宿主路径由 cmd/nasd 适配;域永不解释绑定形状):
//
//   - ViewSpace 解析源路径所在的空间:found=false 是普通事实(源不在
//     已绑定的可服务空间上,活路径回退);读失败返回错误——解析不了就
//     停,绝不折成"当作不在空间上继续"(fail-open 拒绝)。
//   - ViewPath 解析一个快照的读视图宿主路径;名字非法/空间不可服务 =
//     typed 拒绝。
type CaptureViewResolver interface {
	ViewSpace(ctx context.Context, source string) (spaceUID string, found bool, err error)
	ViewPath(ctx context.Context, spaceUID, snapshotName string) (string, error)
}

// NoCaptureViewResolver 是「本装配不接入备份一致性视图」的显式表达
// (与 NoSnapshotEngine 同姿态:可读性,语义同 nil)。
func NoCaptureViewResolver() CaptureViewResolver { return nil }

// EnableCaptureViews 为服务接入捕获视图解析器。必须在 RegisterKinds 之前
// 调用(与 EnableSnapshots 同款接线纪律);重复接入是接线 bug,typed
// 拒绝。nil 解析器 = 显式不接入:全部运行走活路径腿,一致性属性如实记
// CAPTURE_VIEW_RESOLVER_NOT_WIRED(诚实降级,不是静默)。
func (s *Service) EnableCaptureViews(resolver CaptureViewResolver) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.viewResolver != nil {
		return errs.E(errs.CodeInternal, "protection: capture view resolver is already wired")
	}
	if s.runner != nil {
		return errs.E(errs.CodeInternal, "protection: EnableCaptureViews must precede RegisterKinds")
	}
	s.viewResolver = resolver
	return nil
}

// viewResolverOf 返回当前视图解析器(nil = 未接入)。
func (s *Service) viewResolverOf() CaptureViewResolver {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.viewResolver
}

// acquireCaptureView 是运行前的一致性视图获取(probe-then-act + 能力
// 组合门)。门序(先廉价后昂贵,先域后引擎;每道门的词见返回):
//
//  1. 解析器未接线 → LIVE_FILE/CAPTURE_VIEW_RESOLVER_NOT_WIRED;
//  2. 快照引擎未接线 → LIVE_FILE/SNAPSHOT_ENGINE_NOT_WIRED;
//  3. 源不在已绑定空间 → LIVE_FILE/SOURCE_OFF_SNAPSHOT_SPACE(解析读
//     失败 ≠ 不在空间上——typed 上抛,运行失败);
//  4. 引擎探测不支持 → LIVE_FILE/引擎 reason 逐字(探测调用失败 typed
//     上抛——不可观察≠不支持);
//  5. 引擎无释放扩展 → LIVE_FILE/SNAPSHOT_VIEW_RELEASE_UNAVAILABLE
//     (能力组合不完整按组合关闭:没有释放能力不制造临时快照);
//  6. 创建(经既有端口,读回优先):成功 → 先落视图租约(naslo-vk0m:
//     创建成功后 (运行身份,视图名) 先进恢复证据,此后任何时刻进程死亡,
//     boot 清点/运行续跑都能按行回收——「任何退出路径都过释放腿」在
//     崩溃路径也成立)→ 视图;结局不可证明 → 释放对账(见文件头):
//     对账成功 = 确定性失败(捕获从未开始,零残留,重跑收敛);对账也
//     不可证明 = ErrUncertain 上抛(封存 interrupted,残留名字在消息,
//     且已落 OPEN 租约作重观察入口)。
//
// 返回 (view, consistency, err):view 非 nil = SNAPSHOT_VIEW 腿(此时
// consistency 已携带 space+snapshot,released 由释放腿回填);view 为 nil
// 且 err 为 nil = LIVE_FILE 腿。
func (s *Service) acquireCaptureView(ctx context.Context, opID, runKey, source string) (*CaptureView, CaptureConsistency, error) {
	resolver := s.viewResolverOf()
	if resolver == nil {
		return nil, CaptureConsistency{Source: ConsistencySourceLiveFile, Reason: ReasonCaptureViewNotWired}, nil
	}
	engine := s.snapshotEngineOf()
	if engine == nil {
		return nil, CaptureConsistency{Source: ConsistencySourceLiveFile, Reason: ReasonSnapshotNoEngine}, nil
	}
	spaceUID, found, err := resolver.ViewSpace(ctx, source)
	if err != nil {
		return nil, CaptureConsistency{}, fmt.Errorf("protection: capture view space resolution: %w", err)
	}
	if !found {
		return nil, CaptureConsistency{Source: ConsistencySourceLiveFile, Reason: ReasonCaptureSourceOffSpace}, nil
	}
	support, err := engine.ProbeSnapshotSupport(ctx, spaceUID)
	if err != nil {
		return nil, CaptureConsistency{}, fmt.Errorf("protection: capture view capability probe: %w", err)
	}
	if !support.Supported {
		reason := support.Reason
		if reason == "" {
			reason = ReasonSnapshotBackendUnsupported
		}
		return nil, CaptureConsistency{Source: ConsistencySourceLiveFile, Reason: reason}, nil
	}
	releaser, hasRelease := engine.(SnapshotViewRelease)
	if !hasRelease {
		return nil, CaptureConsistency{Source: ConsistencySourceLiveFile, Reason: ReasonSnapshotViewReleaseUnavailable}, nil
	}
	entry, err := engine.CreateSnapshot(ctx, spaceUID)
	if err != nil {
		if errors.Is(err, ErrUncertain) {
			return nil, CaptureConsistency{}, s.reconcileUnprovenView(ctx, opID, runKey, releaser, spaceUID, err)
		}
		return nil, CaptureConsistency{}, fmt.Errorf("protection: capture view snapshot create: %w", err)
	}
	if entry.Name == "" {
		// 无名字的创建回执是未证实的创建(端口契约 no-false-completion);
		// 没有可对账的名字,按结局不明上抛(重观察)。
		return nil, CaptureConsistency{}, fmt.Errorf("%w: capture view snapshot create produced no observed name", ErrUncertain)
	}
	// naslo-vk0m:创建成功,证据先行——(op,视图名) 落 OPEN 租约后才继续
	// 下一步。证据写不进去就不触碰捕获(fail-closed:不可回收的临时快照
	// 不允许进入捕获窗口),先释放刚创建的视图再确定性失败。
	lease, lerr := OpenViewLease(ctx, s.db, opID, runKey, spaceUID, entry.Name)
	if lerr != nil {
		s.releaseUnleasedView(ctx, releaser, spaceUID, entry.Name)
		return nil, CaptureConsistency{}, fmt.Errorf("protection: record the capture view lease: %w", lerr)
	}
	path, err := resolver.ViewPath(ctx, spaceUID, entry.Name)
	if err != nil {
		// 视图路径解析不了:临时快照已存在,先释放再失败(创建之后的
		// 每个退出路径都过释放腿——不泄漏;租约按结局结算,viewlease.go)。
		s.releaseLeasedView(ctx, releaser, spaceUID, entry.Name, lease.UID)
		return nil, CaptureConsistency{}, fmt.Errorf("protection: capture view path resolution: %w", err)
	}
	return &CaptureView{SpaceUID: spaceUID, SnapshotName: entry.Name, Path: path},
		CaptureConsistency{Source: ConsistencySourceSnapshotView, SpaceUID: spaceUID, Snapshot: entry.Name},
		nil
}

// reconcileUnprovenView 处理结局不可证明的视图创建:名字取自引擎 typed
// 错误的 details["snapshot"](端口契约),先落租约(naslo-vk0m:对账释放
// 也不可证明时,残留名字不再只活在 interrupted 消息里——OPEN 租约是
// boot 清点的重观察入口)再释放对账——
//
//	释放成功(证实缺席)= 世界可证零残留,捕获从未开始:确定性失败,
//	重跑收敛(不是 UNCERTAIN——结局已经观察清楚了);
//	释放不可证明/确定性失败/名字缺席 = ErrUncertain 上抛,调用方封存
//	interrupted(残留名字进消息;租约留 OPEN 或落 RESIDUAL,永不盲重试)。
func (s *Service) reconcileUnprovenView(ctx context.Context, opID, runKey string, releaser SnapshotViewRelease, spaceUID string, createErr error) error {
	name := typedDetail(createErr, "snapshot")
	if name == "" {
		return fmt.Errorf("%w: capture view snapshot create outcome cannot be proven and carries no reconcilable name: %s",
			ErrUncertain, createErr.Error())
	}
	lease, lerr := OpenViewLease(ctx, s.db, opID, runKey, spaceUID, name)
	if lerr != nil {
		return fmt.Errorf("%w: capture view snapshot create outcome cannot be proven and the residual evidence could not be recorded: %s (evidence write: %v)",
			ErrUncertain, createErr.Error(), lerr)
	}
	outcome, _ := s.releaseLeasedView(ctx, releaser, spaceUID, name, lease.UID)
	if outcome == ViewLeaseReleased {
		return errs.E(errs.CodeDependencyBlocked,
			"capture view snapshot create outcome was unproven; the residual view snapshot was released and its absence verified, and no capture was started — the run may be re-run cleanly",
			"space", spaceUID, "snapshot", name)
	}
	return fmt.Errorf("%w: capture view snapshot create outcome cannot be proven and the residual view snapshot %s could not be proven released: %s",
		ErrUncertain, name, createErr.Error())
}

// releaseCaptureView 是捕获后的释放腿:成功 = 证实缺席;失败/结局不明
// 都是留痕事实(返回 note,结算与日志在 releaseLeasedView——租约按三态
// 落词),绝不折叠成静默成功——但也不翻转捕获事实(恢复点已有效,残留
// 如实随行)。
func (s *Service) releaseCaptureView(ctx context.Context, opID string, view *CaptureView) (released bool, note string) {
	if view == nil {
		return false, ""
	}
	outcome, note := s.releaseLeasedView(ctx, s.viewReleaserOf(), view.SpaceUID, view.SnapshotName,
		viewLeaseUIDFor(opID, view.SnapshotName))
	return outcome == ViewLeaseReleased, note
}

// releaseUnleasedView 是证据写失败路径上的尽力释放(租约不存在,无行可
// 结算):结局打日志,不打断原错误(原错误才是运行的终态事实)。
func (s *Service) releaseUnleasedView(ctx context.Context, releaser SnapshotViewRelease, spaceUID, name string) {
	if releaser == nil {
		return
	}
	// 与 releaseLeasedView 同款:尽力释放不得死于运行 ctx 取消
	// (naslo-650p)。
	if err := releaser.ReleaseSnapshot(context.WithoutCancel(ctx), spaceUID, name); err != nil {
		log.Printf("protection: capture view release left a residual fact: space=%s snapshot=%s: %v",
			spaceUID, name, err)
	}
}

// boundedNote 截断残留注记(结果/账本字段的字节预算纪律)。
func boundedNote(s string) string {
	const budget = 512
	if len(s) > budget {
		return s[:budget]
	}
	return s
}

// typedDetail 从错误链里取 typed 错误的 details 值(errors.As 沿链找
// 首个 *errs.Error)。
func typedDetail(err error, key string) string {
	var e *errs.Error
	if !errors.As(err, &e) {
		return ""
	}
	return e.Details[key]
}

// composeReceipt 组装恢复点的 receipt 文档:捕获回执事实(capture,引擎
// 逐字)+ 一致性属性(consistency,本域事实)+ 应用组成(app,naslo-bshq
// ——仅官方应用源任务携带,路径任务缺席)。单一文档多块事实,账本行
// 不加列、词表不加轴——来源、一致性属性与应用组成是恢复点的既有事实
// 维度。
func composeReceipt(facts CaptureFacts, consistency CaptureConsistency, app *AppComposition) (string, error) {
	b, err := json.Marshal(struct {
		Capture     CaptureFacts       `json:"capture"`
		Consistency CaptureConsistency `json:"consistency"`
		App         *AppComposition    `json:"app,omitempty"`
	}{Capture: facts, Consistency: consistency, App: app})
	if err != nil {
		return "", fmt.Errorf("protection: encode capture receipt: %w", err)
	}
	return string(b), nil
}
