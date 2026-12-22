package blockshare

// model.go — 生命周期动词与状态机驱动（naslo-kl4r）。
//
// Model 是进程内产品事实聚合：target 记录集 + 两条缝（Backend、
// VolumeSource，装配注入；nil 缝 typed 拒绝——fail-closed，能力不完整
// 就拒绝，原则 7）。每个动词 = 域校验（词形/链序/重复）→ 缝 enact →
// 回执读回证实 → 落产品状态；「回执没证实意图事实」的动词 typed 拒绝
// 且产品状态不动（写后必观察，原则 1：reload ACK 与安静回执都不是
// 证据）。
//
// 状态机门（gateLocked）以 target.go 的显式转移表为唯一事实源：表内
// 放行，表外按动词与状态折算具体链序词（ReasonTargetDestroyed /
// ReasonMapVolumeFirst / ReasonRevokeACLsFirst）；缺席类组合（created
// 上 unmap、created/mapped 上 revoke）不在门里折算——动词的对象查找
// 自然给出 NOT_FOUND（没有什么可撤，比链序词更诚实）。
//
// 撤销全链（TearDown）沿反向链逐腿推进：撤全部 ACL（名字序）→ 摘
// 全部映射（LUN id 降序 unwind）→ 销毁 target；每腿 enact + 读回证实
// 后才落账，任一腿 typed 拒绝或不可证，撤销停在已证实边界，快照与
// 错误如实陈述确认到哪一步（三态纪律，原则 4）。

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"

	"naslo/internal/errs"
	"naslo/internal/ids"
)

// uidPrefix 是块共享 target 的 NAS 身份前缀（internal/ids 铸造，前缀+
// 22 位 base64 与全仓产品身份同形）。
const uidPrefix = "bs-"

// Model 是块共享产品事实聚合。mu 是模型级互斥：生命周期动词是带外部
// 效应的长动作，同一时刻串行（§9 冲突动作串行；apps verbLocks 同款
// 裁决的粗粒度形——持久化与服务票落地后按 uid 细化）。
type Model struct {
	mu sync.Mutex

	b Backend
	v VolumeSource

	targets map[string]*Target // uid → 记录
	names   map[string]string  // 后端名 → uid（全记录唯一，含 destroyed 墓碑）
}

// NewModel 装配一个 Model。b 与 v 允许为 nil（装配缺口由动词 typed
// 拒绝，而不是 panic 或跳过校验）。
func NewModel(b Backend, v VolumeSource) *Model {
	return &Model{
		b:       b,
		v:       v,
		targets: map[string]*Target{},
		names:   map[string]string{},
	}
}

// GetTarget 读回一个 target 的产品快照。未知 uid 是 NOT_FOUND；
// destroyed 墓碑照常可读（读回可见的终态，不是从模型里消失）。
func (m *Model) GetTarget(_ context.Context, uid string) (Target, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, ok := m.targets[uid]
	if !ok {
		return Target{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("no blockshare target carries uid %s", uid),
			"uid", uid)
	}
	return t.clone(), nil
}

// translate 把缝级哨兵与域判定折算成产品面 typed 错误；哨兵之外原样
// 上抛（不化妆——Provider 的 typed 拒绝本身就是诚实的词）。t 是动词
// 上下文（CreateTarget 时记录尚未落账，UID 为空则不出现在 details）。
func (m *Model) translate(t *Target, err error) error {
	dets := make([]string, 0, 8)
	if t.UID != "" {
		dets = append(dets, "uid", t.UID)
	}
	dets = append(dets, "name", t.Name)
	switch {
	case errors.Is(err, ErrUncertain):
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("blockshare: backend outcome cannot be proven; re-observe before retrying: %v", err),
			append(dets, "cause", err.Error())...)
	case errors.Is(err, ErrConflictPortOccupied):
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("blockshare: protocol listener port for %s is occupied", t.Protocol),
			append(dets, "reason", ReasonPortOccupied, "port", strconv.Itoa(portFor(t.Protocol)))...)
	case errors.Is(err, ErrConflictBackingOccupied):
		return errs.E(errs.CodeDependencyBlocked,
			"blockshare: backing device is already occupied outside this mapping",
			append(dets, "reason", ReasonBackingOccupied)...)
	case errors.Is(err, ErrConflictTargetExists):
		return errs.E(errs.CodeAlreadyExists,
			fmt.Sprintf("backend already carries a target named %s", t.Name),
			dets...)
	default:
		return err
	}
}

// CreateTarget 创建 target：词形校验 → 全记录名唯一（含 destroyed
// 墓碑——后端名永不复用：同名的重创建会产出一个共用旧名的新产品
// 身份，审计与回连面都会说谎；外部 initiator 若仍配置着旧名，会静默
// 重绑到伪装成旧实体的新 target）→ 缝 enact → 读回证实 → 落记录。
func (m *Model) CreateTarget(ctx context.Context, name string) (Target, error) {
	proto, err := ValidateTargetName(name)
	if err != nil {
		return Target{}, err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if uid, exists := m.names[name]; exists {
		return Target{}, errs.E(errs.CodeAlreadyExists,
			fmt.Sprintf("a blockshare record already carries the backend name %s (uid %s); backend names are never reused", name, uid),
			"name", name, "uid", uid)
	}
	blank := &Target{Name: name, Protocol: proto}
	if m.b == nil {
		return Target{}, needBackend(blank)
	}
	facts, err := m.b.CreateTarget(ctx, name)
	if err != nil {
		return Target{}, m.translate(blank, err)
	}
	if err := confirmPresence(blank, facts, "create"); err != nil {
		return Target{}, err
	}
	record := &Target{
		UID:      ids.NewUID(uidPrefix),
		Name:     name,
		Protocol: proto,
		State:    StateCreated,
	}
	m.targets[record.UID] = record
	m.names[name] = record.UID
	return record.clone(), nil
}

// MapVolume 把卷映射进 target 的单元号：引用词形与单元号域检 → 链序
// 门 → 重复映射拒绝 → 卷存在性（VolumeSource 缝，三态如实）→ enact →
// 读回证实 → 落记录。
func (m *Model) MapVolume(ctx context.Context, targetUID string, lun LUNID, ref VolumeRef) (Target, error) {
	if lun < 0 {
		return Target{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("lun id %d is negative; lun ids are non-negative (protocol ceilings belong to the backend leg)", lun),
			"lun", strconv.Itoa(int(lun)))
	}
	if !ref.Valid() {
		return Target{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("volume reference %q is outside the reference word form (non-empty, no whitespace)", string(ref)),
			"ref", string(ref))
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.loadLocked(targetUID)
	if err != nil {
		return Target{}, err
	}
	if err := m.gateLocked(t, verbMapVolume); err != nil {
		return Target{}, err
	}
	for _, e := range t.LUNs {
		if e.LUN == lun {
			return Target{}, errs.E(errs.CodeAlreadyExists,
				fmt.Sprintf("target %s already maps lun %d", t.Name, lun),
				"uid", t.UID, "name", t.Name, "lun", strconv.Itoa(int(lun)))
		}
		if e.Backing == ref {
			return Target{}, errs.E(errs.CodeAlreadyExists,
				fmt.Sprintf("target %s already maps volume %s", t.Name, ref),
				"uid", t.UID, "name", t.Name, "ref", string(ref))
		}
	}
	if m.v == nil {
		return Target{}, needVolumes(t)
	}
	if m.b == nil {
		return Target{}, needBackend(t)
	}
	rv, ok, err := m.v.ResolveVolume(ctx, ref)
	if err != nil {
		return Target{}, err // 证据通道失败：unknown ≠ absent，原样上抛
	}
	if !ok {
		return Target{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("volume %s does not exist; the lun mapping has nothing to back onto", string(ref)),
			"uid", t.UID, "name", t.Name, "ref", string(ref))
	}
	if err := validateResolved(rv); err != nil {
		return Target{}, err
	}
	facts, err := m.b.MapLUN(ctx, t.Name, lun, rv)
	if err != nil {
		return Target{}, m.translate(t, err)
	}
	if err := confirmLUNPresent(t, facts, lun); err != nil {
		return Target{}, err
	}
	t.upsertLUN(LUNMap{LUN: lun, Backing: ref})
	if t.State == StateCreated {
		t.State = StateMapped
	}
	return t.clone(), nil
}

// UnmapVolume 摘除一条映射：链序门（published 先撤 ACL——先断后撤）
// → enact → 读回证实 → 落记录；最后一条映射摘除后 target 回 created。
func (m *Model) UnmapVolume(ctx context.Context, targetUID string, lun LUNID) (Target, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.loadLocked(targetUID)
	if err != nil {
		return Target{}, err
	}
	if err := m.gateLocked(t, verbUnmapVolume); err != nil {
		return Target{}, err
	}
	mapped := false
	for _, e := range t.LUNs {
		if e.LUN == lun {
			mapped = true
			break
		}
	}
	if !mapped {
		return Target{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("target %s does not map lun %d", t.Name, lun),
			"uid", t.UID, "name", t.Name, "lun", strconv.Itoa(int(lun)))
	}
	if m.b == nil {
		return Target{}, needBackend(t)
	}
	facts, err := m.b.UnmapLUN(ctx, t.Name, lun)
	if err != nil {
		return Target{}, m.translate(t, err)
	}
	if err := confirmLUNAbsent(t, facts, lun); err != nil {
		return Target{}, err
	}
	t.dropLUN(lun)
	if len(t.LUNs) == 0 && t.State == StateMapped {
		t.State = StateCreated
	}
	return t.clone(), nil
}

// GrantInitiator 给 target 授予 initiator（ACL）：链序门（created 先
// 映射卷——正向链）→ 词形与协议族 → 重复拒绝 → enact → 读回证实 →
// 落记录。
func (m *Model) GrantInitiator(ctx context.Context, targetUID, initiator string) (Target, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.loadLocked(targetUID)
	if err != nil {
		return Target{}, err
	}
	if err := m.gateLocked(t, verbGrantInitiator); err != nil {
		return Target{}, err
	}
	if err := ValidateInitiator(initiator, t.Protocol); err != nil {
		return Target{}, err
	}
	for _, a := range t.ACLs {
		if a.Initiator == initiator {
			return Target{}, errs.E(errs.CodeAlreadyExists,
				fmt.Sprintf("target %s already grants %s", t.Name, initiator),
				"uid", t.UID, "name", t.Name, "initiator", initiator)
		}
	}
	if m.b == nil {
		return Target{}, needBackend(t)
	}
	facts, err := m.b.GrantInitiator(ctx, t.Name, initiator)
	if err != nil {
		return Target{}, m.translate(t, err)
	}
	if err := confirmACL(t, facts, initiator, true); err != nil {
		return Target{}, err
	}
	t.upsertACL(ACL{Initiator: initiator})
	t.State = StatePublished
	return t.clone(), nil
}

// RevokeInitiator 撤销一条 ACL：enact → 读回证实 → 落记录；最后一条
// ACL 撤销后 target 回 mapped。
func (m *Model) RevokeInitiator(ctx context.Context, targetUID, initiator string) (Target, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.loadLocked(targetUID)
	if err != nil {
		return Target{}, err
	}
	if err := m.gateLocked(t, verbRevokeInitiator); err != nil {
		return Target{}, err
	}
	granted := false
	for _, a := range t.ACLs {
		if a.Initiator == initiator {
			granted = true
			break
		}
	}
	if !granted {
		return Target{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("target %s does not carry an ACL for %s", t.Name, initiator),
			"uid", t.UID, "name", t.Name, "initiator", initiator)
	}
	if m.b == nil {
		return Target{}, needBackend(t)
	}
	facts, err := m.b.RevokeInitiator(ctx, t.Name, initiator)
	if err != nil {
		return Target{}, m.translate(t, err)
	}
	if err := confirmACL(t, facts, initiator, false); err != nil {
		return Target{}, err
	}
	t.dropACL(initiator)
	if len(t.ACLs) == 0 && t.State == StatePublished {
		t.State = StateMapped
	}
	return t.clone(), nil
}

// TearDown 撤销全链（生命周期第四动词）：沿反向链 撤全部 ACL → 摘全部
// 映射（LUN id 降序，从高位往低位 unwind）→ 销毁 target。每条腿 enact
// + 读回证实后落账；任一腿 typed 拒绝或不可证，撤销停在已证实的边界，
// 返回的错误与快照如实陈述确认到哪一步（三态纪律，不谎报全撤）。
func (m *Model) TearDown(ctx context.Context, targetUID string) (Target, error) {
	m.mu.Lock()
	defer m.mu.Unlock()
	t, err := m.loadLocked(targetUID)
	if err != nil {
		return Target{}, err
	}
	if err := m.gateLocked(t, verbTearDown); err != nil {
		return Target{}, err
	}
	if m.b == nil {
		return Target{}, needBackend(t)
	}
	// 反向链第一条腿：撤全部 ACL（记录序 = initiator 名字典序）。
	for _, a := range append([]ACL(nil), t.ACLs...) {
		facts, err := m.b.RevokeInitiator(ctx, t.Name, a.Initiator)
		if err != nil {
			return t.clone(), m.translate(t, err)
		}
		if err := confirmACL(t, facts, a.Initiator, false); err != nil {
			return t.clone(), err
		}
		t.dropACL(a.Initiator)
	}
	// 反向链第二条腿：摘全部映射（LUN id 降序 unwind）。
	for i := len(t.LUNs) - 1; i >= 0; i-- {
		id := t.LUNs[i].LUN
		facts, err := m.b.UnmapLUN(ctx, t.Name, id)
		if err != nil {
			return t.clone(), m.translate(t, err)
		}
		if err := confirmLUNAbsent(t, facts, id); err != nil {
			return t.clone(), err
		}
		t.dropLUN(id)
	}
	// 反向链收口：销毁 target。
	facts, err := m.b.DestroyTarget(ctx, t.Name)
	if err != nil {
		return t.clone(), m.translate(t, err)
	}
	if err := confirmAbsence(t, facts); err != nil {
		return t.clone(), err
	}
	t.State = StateDestroyed
	return t.clone(), nil
}

// loadLocked 在持锁状态下装载记录：未知 uid NOT_FOUND。
func (m *Model) loadLocked(targetUID string) (*Target, error) {
	t, ok := m.targets[targetUID]
	if !ok {
		return nil, errs.E(errs.CodeNotFound,
			fmt.Sprintf("no blockshare target carries uid %s", targetUID),
			"uid", targetUID)
	}
	return t, nil
}

// gateLocked 是状态机门：转移表外的 (动词, 状态) 组合 typed 拒绝，链
// 序词按动词与状态给出（见文件头）。缺席类组合放行到对象查找。
func (m *Model) gateLocked(t *Target, v verb) error {
	if transitionAllowed(v, t.State) {
		return nil
	}
	switch {
	case t.State == StateDestroyed:
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("target %s is destroyed; no lifecycle verb is accepted on the terminal state", t.Name),
			"uid", t.UID, "name", t.Name, "reason", ReasonTargetDestroyed, "verb", string(v))
	case v == verbGrantInitiator && t.State == StateCreated:
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("target %s carries no volume mapping; map a volume before granting initiator access (forward lifecycle chain)", t.Name),
			"uid", t.UID, "name", t.Name, "reason", ReasonMapVolumeFirst, "verb", string(v))
	case v == verbUnmapVolume && t.State == StatePublished:
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("target %s still carries initiator ACLs; revoke access before unmapping volumes (reverse lifecycle chain)", t.Name),
			"uid", t.UID, "name", t.Name, "reason", ReasonRevokeACLsFirst, "verb", string(v))
	}
	return nil
}

// needBackend 报告 Backend 缝缺席（装配缺口，typed 拒绝）。
func needBackend(t *Target) error {
	return errs.E(errs.CodeDependencyBlocked,
		"no blockshare backend is wired; the blockshare lifecycle cannot be served",
		"uid", t.UID, "name", t.Name)
}

// needVolumes 报告 VolumeSource 缝缺席（同上；跳过存在性校验是
// fail-open，拒绝）。
func needVolumes(t *Target) error {
	return errs.E(errs.CodeDependencyBlocked,
		"no volume source is wired; volume existence cannot be proven",
		"uid", t.UID, "name", t.Name)
}

// confirmPresence 复核读回证实 target 存在；未证实即未生效（回执
// 沉默不是证据，原则 1）。
func confirmPresence(t *Target, facts TargetFacts, what string) error {
	if facts.Present {
		return nil
	}
	return errs.E(errs.CodeDependencyBlocked,
		fmt.Sprintf("blockshare: the backend read-back does not show %s as present; the intent did not take effect", t.Name),
		"uid", t.UID, "name", t.Name, "reason", ReasonIntentNotEffective, "what", what)
}

// confirmAbsence 复核读回证实 target 已移除。
func confirmAbsence(t *Target, facts TargetFacts) error {
	if !facts.Present {
		return nil
	}
	return errs.E(errs.CodeDependencyBlocked,
		fmt.Sprintf("blockshare: the backend read-back still shows %s as present; the destroy did not take effect", t.Name),
		"uid", t.UID, "name", t.Name, "reason", ReasonIntentNotEffective, "what", "destroy")
}

// confirmLUNAbsent 复核读回证实映射已摘除。
func confirmLUNAbsent(t *Target, facts TargetFacts, id LUNID) error {
	if !facts.HasLUN(id) {
		return nil
	}
	return errs.E(errs.CodeDependencyBlocked,
		fmt.Sprintf("blockshare: the backend read-back still shows lun %d on %s; the intent did not take effect", id, t.Name),
		"uid", t.UID, "name", t.Name, "reason", ReasonIntentNotEffective, "lun", strconv.Itoa(int(id)))
}

// confirmLUNPresent 复核读回证实映射已生效。
func confirmLUNPresent(t *Target, facts TargetFacts, id LUNID) error {
	if facts.HasLUN(id) {
		return nil
	}
	return errs.E(errs.CodeDependencyBlocked,
		fmt.Sprintf("blockshare: the backend read-back does not show lun %d on %s; the intent did not take effect", id, t.Name),
		"uid", t.UID, "name", t.Name, "reason", ReasonIntentNotEffective, "lun", strconv.Itoa(int(id)))
}

// confirmACL 复核读回证实（或否定）授权词存在。
func confirmACL(t *Target, facts TargetFacts, initiator string, want bool) error {
	if facts.HasInitiator(initiator) == want {
		return nil
	}
	state := "still shows"
	if want {
		state = "does not show"
	}
	return errs.E(errs.CodeDependencyBlocked,
		fmt.Sprintf("blockshare: the backend read-back %s initiator %s on %s; the intent did not take effect", state, initiator, t.Name),
		"uid", t.UID, "name", t.Name, "reason", ReasonIntentNotEffective, "initiator", initiator)
}
