package blockshare

// model_test.go — 动词语义与状态机钉测（naslo-kl4r，红测先行）：
//   - 显式状态机：转移表逐格钉死 + 20 格行为矩阵（含非法转移、终态）；
//   - 生命周期动词：创建→映射→ACL→撤销全链的每条链序词、重复创建/
//     重复映射/重复授权、撤销后读回；
//   - 缝纪律：nil 缝 fail-closed、卷缺席 NOT_FOUND、证据通道失败原样
//     上抛（unknown ≠ absent）、读回反驳不落账（写后必观察）；
//   - 冲突 typed 词：端口 3260/4420、设备占用、结局不可证。

import (
	"context"
	"errors"
	"fmt"
	"strconv"
	"sync"
	"testing"

	"naslo/internal/errs"
)

const (
	nameIscsi = "iqn.2020-01.com.example:naslo-test"
	nameNvme  = "nqn.2014-08.com.example:naslo-test"

	refOK  = VolumeRef("vol-test-1")
	refTwo = VolumeRef("vol-test-2")
	initiA = "iqn.1998-10.com.example:host-a"
	initiB = "iqn.1998-10.com.example:host-b"

	nvmeHost    = "nqn.2014-08.com.example:host-n"
	backingPath = "/dev/disk/by-id/test-1"
)

// stubBackend 是 Backend 合同的真实内存实现 + 故障注入面（域内白盒钉
// 测用；无故障注入的消费者合同钉测见 blocksharetest.MemBackend）。
type stubBackend struct {
	mu    sync.Mutex
	state map[string]*TargetFacts
	calls []string

	errOn    map[string]error              // call word → 注入错误
	mangleOn map[string]func(*TargetFacts) // call word → 回执改写（读回反驳）
	probe    ProbeFacts
}

func newStubBackend() *stubBackend {
	return &stubBackend{
		state:    map[string]*TargetFacts{},
		errOn:    map[string]error{},
		mangleOn: map[string]func(*TargetFacts){},
	}
}

// clone 复制回执快照（切片不共享底层数组；动词回执是观察快照，
// 改写钩子只作用于快照副本，不穿透 stub 状态）。
func (f TargetFacts) clone() TargetFacts {
	out := f
	if len(f.LUNs) > 0 {
		out.LUNs = make([]LUNFact, len(f.LUNs))
		copy(out.LUNs, f.LUNs)
	}
	if len(f.ACLs) > 0 {
		out.ACLs = make([]string, len(f.ACLs))
		copy(out.ACLs, f.ACLs)
	}
	return out
}

func (s *stubBackend) readback(name string) TargetFacts {
	st, ok := s.state[name]
	if !ok {
		return TargetFacts{Name: name, Present: false}
	}
	return st.clone()
}

// answer 应用注入钩子并返回回执快照：call 是动词词+键（errOn 的键），
// mangleKey 同形（mangleOn 的键）。
func (s *stubBackend) answer(call, name string) (TargetFacts, error) {
	if err := s.errOn[call]; err != nil {
		return TargetFacts{}, err
	}
	f := s.readback(name)
	if mf := s.mangleOn[call]; mf != nil {
		mf(&f)
	}
	return f, nil
}

func (s *stubBackend) Probe(_ context.Context) (ProbeFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "probe")
	return s.probe, nil
}

func (s *stubBackend) CreateTarget(_ context.Context, name string) (TargetFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "create "+name)
	if _, ok := s.state[name]; ok {
		return TargetFacts{}, fmt.Errorf("stub backend: %w", ErrConflictTargetExists)
	}
	s.state[name] = &TargetFacts{Name: name, Present: true}
	return s.answer("create:"+name, name)
}

func (s *stubBackend) DestroyTarget(_ context.Context, name string) (TargetFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "destroy "+name)
	if _, ok := s.state[name]; !ok {
		return TargetFacts{}, errs.E(errs.CodeNotFound, "stub backend: no such target", "name", name)
	}
	delete(s.state, name)
	return s.answer("destroy:"+name, name)
}

func (s *stubBackend) MapLUN(_ context.Context, name string, lun LUNID, backing ResolvedVolume) (TargetFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, fmt.Sprintf("map %s %d", name, lun))
	st, ok := s.state[name]
	if !ok {
		return TargetFacts{}, errs.E(errs.CodeNotFound, "stub backend: no such target", "name", name)
	}
	for _, l := range st.LUNs {
		if l.LUN == lun {
			return TargetFacts{}, errs.E(errs.CodeAlreadyExists, "stub backend: lun id already mapped", "lun", strconv.Itoa(int(lun)))
		}
		if l.Backing == backing.Path {
			return TargetFacts{}, errs.E(errs.CodeAlreadyExists, "stub backend: backing already mapped", "backing", backing.Path)
		}
	}
	st.LUNs = append(st.LUNs, LUNFact{LUN: lun, Backing: backing.Path})
	return s.answer(fmt.Sprintf("map:%s/%d", name, lun), name)
}

func (s *stubBackend) UnmapLUN(_ context.Context, name string, lun LUNID) (TargetFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, fmt.Sprintf("unmap %s %d", name, lun))
	st, ok := s.state[name]
	if !ok {
		return TargetFacts{}, errs.E(errs.CodeNotFound, "stub backend: no such target", "name", name)
	}
	for i, l := range st.LUNs {
		if l.LUN == lun {
			st.LUNs = append(st.LUNs[:i], st.LUNs[i+1:]...)
			return s.answer(fmt.Sprintf("unmap:%s/%d", name, lun), name)
		}
	}
	return TargetFacts{}, errs.E(errs.CodeNotFound, "stub backend: no such lun", "name", name, "lun", strconv.Itoa(int(lun)))
}

func (s *stubBackend) GrantInitiator(_ context.Context, name, initiator string) (TargetFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "grant "+name+" "+initiator)
	st, ok := s.state[name]
	if !ok {
		return TargetFacts{}, errs.E(errs.CodeNotFound, "stub backend: no such target", "name", name)
	}
	for _, a := range st.ACLs {
		if a == initiator {
			return TargetFacts{}, errs.E(errs.CodeAlreadyExists, "stub backend: initiator already granted", "initiator", initiator)
		}
	}
	st.ACLs = append(st.ACLs, initiator)
	return s.answer("grant:"+name+"/"+initiator, name)
}

func (s *stubBackend) RevokeInitiator(_ context.Context, name, initiator string) (TargetFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.calls = append(s.calls, "revoke "+name+" "+initiator)
	st, ok := s.state[name]
	if !ok {
		return TargetFacts{}, errs.E(errs.CodeNotFound, "stub backend: no such target", "name", name)
	}
	for i, a := range st.ACLs {
		if a == initiator {
			st.ACLs = append(st.ACLs[:i], st.ACLs[i+1:]...)
			return s.answer("revoke:"+name+"/"+initiator, name)
		}
	}
	return TargetFacts{}, errs.E(errs.CodeNotFound, "stub backend: no such initiator", "name", name, "initiator", initiator)
}

func (s *stubBackend) Observe(_ context.Context, name string) (TargetFacts, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.readback(name), nil
}

// stubVolumes 是 VolumeSource 缝的内存实现 + 通道失败注入。
type stubVolumes struct {
	vols map[VolumeRef]ResolvedVolume
	err  error
}

func (s *stubVolumes) ResolveVolume(_ context.Context, ref VolumeRef) (ResolvedVolume, bool, error) {
	if s.err != nil {
		return ResolvedVolume{}, false, s.err
	}
	rv, ok := s.vols[ref]
	return rv, ok, nil
}

// harness 是域内钉测装置：stub 双缝 + Model。
type harness struct {
	t    *testing.T
	bee  *stubBackend
	vols *stubVolumes
	m    *Model
}

func newHarness(t *testing.T) *harness {
	t.Helper()
	bee := newStubBackend()
	vols := &stubVolumes{vols: map[VolumeRef]ResolvedVolume{
		refOK:  {UID: string(refOK), Kind: BackingBlockDevice, Path: backingPath},
		refTwo: {UID: string(refTwo), Kind: BackingFile, Path: "/var/lib/naslo/test-2.img"},
	}}
	return &harness{t: t, bee: bee, vols: vols, m: NewModel(bee, vols)}
}

var nameSeq int

// nextName 铸一个唯一的 iSCSI target 名（状态装置用）。
func nextName(t *testing.T) string {
	t.Helper()
	nameSeq++
	return fmt.Sprintf("iqn.2020-01.com.example:naslo-matrix-%d", nameSeq)
}

func (h *harness) mustCreate(name string) Target {
	h.t.Helper()
	target, err := h.m.CreateTarget(context.Background(), name)
	if err != nil {
		h.t.Fatalf("CreateTarget(%s): %v", name, err)
	}
	return target
}

func (h *harness) mustMap(uid string, lun LUNID, ref VolumeRef) Target {
	h.t.Helper()
	target, err := h.m.MapVolume(context.Background(), uid, lun, ref)
	if err != nil {
		h.t.Fatalf("MapVolume(%s, %d, %s): %v", uid, lun, ref, err)
	}
	return target
}

func (h *harness) mustGrant(uid, initiator string) Target {
	h.t.Helper()
	target, err := h.m.GrantInitiator(context.Background(), uid, initiator)
	if err != nil {
		h.t.Fatalf("GrantInitiator(%s, %s): %v", uid, initiator, err)
	}
	return target
}

// build 把 target 推到指定状态（沿正向链；destroyed 走撤销全链）。
func (h *harness) build(state TargetState) Target {
	h.t.Helper()
	target := h.mustCreate(nextName(h.t))
	switch state {
	case StateCreated:
		return target
	case StateMapped:
		return h.mustMap(target.UID, 0, refOK)
	case StatePublished:
		target = h.mustMap(target.UID, 0, refOK)
		return h.mustGrant(target.UID, initiA)
	case StateDestroyed:
		if _, err := h.m.TearDown(context.Background(), target.UID); err != nil {
			h.t.Fatalf("TearDown(%s): %v", target.UID, err)
		}
		return target
	default:
		h.t.Fatalf("unknown state %q", state)
		return Target{}
	}
}

func wantCode(t *testing.T, err error, code errs.Code) {
	t.Helper()
	if err == nil {
		t.Fatalf("want typed %s, got nil error", code)
	}
	if !errs.Is(err, code) {
		t.Fatalf("want typed %s, got %v", code, err)
	}
}

func wantReason(t *testing.T, err error, reason string) {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("error %v is not a typed errs.Error", err)
	}
	if got := e.Details["reason"]; got != reason {
		t.Fatalf("want reason %s, got %q (err: %v)", reason, got, err)
	}
}

func wantDetail(t *testing.T, err error, key, value string) {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("error %v is not a typed errs.Error", err)
	}
	if got := e.Details[key]; got != value {
		t.Fatalf("want details[%s]=%s, got %q (err: %v)", key, value, got, err)
	}
}

func TestCreateTargetRecordsProductFact(t *testing.T) {
	for _, c := range []struct {
		name     string
		protocol Protocol
	}{
		{nameIscsi, ProtocolISCSI},
		{nameNvme, ProtocolNVMeOF},
	} {
		h := newHarness(t)
		target := h.mustCreate(c.name)
		if len(target.UID) < len(uidPrefix)+1 || target.UID[:len(uidPrefix)] != uidPrefix {
			t.Errorf("uid %q does not carry the %q prefix", target.UID, uidPrefix)
		}
		if target.Name != c.name || target.Protocol != c.protocol {
			t.Errorf("record = %s/%s, want %s/%s", target.Name, target.Protocol, c.name, c.protocol)
		}
		if target.State != StateCreated {
			t.Errorf("fresh target state = %q, want created", target.State)
		}
		if len(target.LUNs) != 0 || len(target.ACLs) != 0 {
			t.Errorf("fresh target carries luns=%v acls=%v, want empty", target.LUNs, target.ACLs)
		}
		// 创建后读回可见。
		got := h.readTarget(t, target.UID)
		if got.Name != c.name || got.State != StateCreated {
			t.Errorf("read-back = %s/%s, want %s/created", got.Name, got.State, c.name)
		}
	}
}

func TestCreateTargetWordFormRefused(t *testing.T) {
	h := newHarness(t)
	_, err := h.m.CreateTarget(context.Background(), "eui.02004567A425690D")
	wantCode(t, err, errs.CodeSchemaInvalid)
	for _, c := range h.bee.calls {
		if c == "create eui.02004567A425690D" {
			t.Fatal("word-form refusal must not reach the backend")
		}
	}
}

func TestCreateTargetDuplicateNameRefused(t *testing.T) {
	// 重复创建（活记录）：ALREADY_EXISTS，原记录不动。
	h := newHarness(t)
	first := h.mustCreate(nameIscsi)
	_, err := h.m.CreateTarget(context.Background(), nameIscsi)
	wantCode(t, err, errs.CodeAlreadyExists)
	got := h.readTarget(t, first.UID)
	if got.UID != first.UID || got.State != StateCreated {
		t.Errorf("record changed after duplicate refusal: %+v", got)
	}
}

func TestCreateTargetNameNeverReusedAfterDestroy(t *testing.T) {
	// 名字防复用（含 destroyed 墓碑）：同名的重创建会产出共用旧名的新
	// 产品身份——外部 initiator 若仍配置旧名会静默重绑，typed 拒绝。
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	if _, err := h.m.TearDown(context.Background(), target.UID); err != nil {
		t.Fatalf("TearDown: %v", err)
	}
	_, err := h.m.CreateTarget(context.Background(), nameIscsi)
	wantCode(t, err, errs.CodeAlreadyExists)
}

func TestCreateTargetNilBackendRefused(t *testing.T) {
	// 腿缺席 fail-closed：零记录零效应，不是装成功（原则 7）。
	m := NewModel(nil, &stubVolumes{})
	_, err := m.CreateTarget(context.Background(), nameIscsi)
	wantCode(t, err, errs.CodeDependencyBlocked)
}

func TestCreateTargetPortConflictTypedWord(t *testing.T) {
	// 端口冲突 typed 词：探测归 Provider，词汇钉在本层——iSCSI 3260、
	// NVMe-oF 4420，details 随协议携带规范端口。
	for _, c := range []struct {
		name string
		port string
	}{
		{nameIscsi, "3260"},
		{nameNvme, "4420"},
	} {
		h := newHarness(t)
		h.bee.errOn["create:"+c.name] = fmt.Errorf("probe: %w", ErrConflictPortOccupied)
		_, err := h.m.CreateTarget(context.Background(), c.name)
		wantCode(t, err, errs.CodeDependencyBlocked)
		wantReason(t, err, ReasonPortOccupied)
		wantDetail(t, err, "port", c.port)
	}
}

func TestCreateTargetUncertainLeavesNoRecord(t *testing.T) {
	// 结局不可证：UNCERTAIN 绝不折叠成伪终态，零记录（原则 4）。
	h := newHarness(t)
	h.bee.errOn["create:"+nameIscsi] = fmt.Errorf("helper killed: %w", ErrUncertain)
	_, err := h.m.CreateTarget(context.Background(), nameIscsi)
	wantCode(t, err, errs.CodeOperationUncertain)
}

func TestCreateTargetReadbackRefuted(t *testing.T) {
	// 读回反驳：enact 后的强制重读没看到 target——未生效如实回答，
	// 不落账（写后必观察，原则 1）。
	h := newHarness(t)
	h.bee.mangleOn["create:"+nameIscsi] = func(f *TargetFacts) { f.Present = false }
	_, err := h.m.CreateTarget(context.Background(), nameIscsi)
	wantCode(t, err, errs.CodeDependencyBlocked)
	wantReason(t, err, ReasonIntentNotEffective)
}

func TestMapVolumeHappyAndInvariants(t *testing.T) {
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	// 乱序映射：记录按 LUN id 升序维护（排序不变量，不靠读时排序）。
	target = h.mustMap(target.UID, 3, refTwo)
	target = h.mustMap(target.UID, 1, refOK)
	if target.State != StateMapped {
		t.Errorf("state after mapping = %q, want mapped", target.State)
	}
	if len(target.LUNs) != 2 || target.LUNs[0].LUN != 1 || target.LUNs[1].LUN != 3 {
		t.Errorf("lun order = %v, want [1 3]", target.LUNs)
	}
	if target.LUNs[0].Backing != refOK || target.LUNs[1].Backing != refTwo {
		t.Errorf("backings = %v, want [%s %s]", target.LUNs, refOK, refTwo)
	}
	// 解析产物传递：backend 收到的是缝解析出的具体 backing，不是引用词
	// （stub 按 enactment 序存观察，按单元号找）。
	got := h.bee.readback(nameIscsi)
	if len(got.LUNs) != 2 {
		t.Fatalf("backend luns = %v, want 2 entries", got.LUNs)
	}
	for _, l := range got.LUNs {
		want := backingPath
		if l.LUN == 3 {
			want = "/var/lib/naslo/test-2.img"
		}
		if l.Backing != want {
			t.Errorf("backend backing for lun %d = %q, want %q", l.LUN, l.Backing, want)
		}
	}
}

func TestMapVolumeRefWordFormRefused(t *testing.T) {
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	for _, ref := range []VolumeRef{"", "  ", "vol test"} {
		_, err := h.m.MapVolume(context.Background(), target.UID, 0, ref)
		wantCode(t, err, errs.CodeSchemaInvalid)
	}
	if got := h.readTarget(t, target.UID); len(got.LUNs) != 0 {
		t.Errorf("state changed after word-form refusal: %v", got.LUNs)
	}
}

func TestMapVolumeNegativeLUNIDRefused(t *testing.T) {
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	_, err := h.m.MapVolume(context.Background(), target.UID, -1, refOK)
	wantCode(t, err, errs.CodeSchemaInvalid)
}

func TestMapVolumeUnknownTargetRefused(t *testing.T) {
	h := newHarness(t)
	_, err := h.m.MapVolume(context.Background(), "bs-missing", 0, refOK)
	wantCode(t, err, errs.CodeNotFound)
}

func TestMapVolumeNilVolumeSourceRefused(t *testing.T) {
	// 存在性缝缺席 fail-closed：跳过校验是 fail-open，拒绝。
	m := NewModel(newStubBackend(), nil)
	target, err := m.CreateTarget(context.Background(), nameIscsi)
	if err != nil {
		t.Fatalf("CreateTarget: %v", err)
	}
	_, err = m.MapVolume(context.Background(), target.UID, 0, refOK)
	wantCode(t, err, errs.CodeDependencyBlocked)
}

func TestMapVolumeVolumeAbsent(t *testing.T) {
	// 缺席是枚举级证明：typed NOT_FOUND，状态不动。
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	_, err := h.m.MapVolume(context.Background(), target.UID, 0, VolumeRef("vol-ghost"))
	wantCode(t, err, errs.CodeNotFound)
	if got := h.readTarget(t, target.UID); len(got.LUNs) != 0 || got.State != StateCreated {
		t.Errorf("state changed after absent-volume refusal: %+v", got)
	}
}

func TestMapVolumeVolumeSourceErrorPropagates(t *testing.T) {
	// 证据通道失败 unknown ≠ absent：原样上抛（不化妆成 NOT_FOUND），
	// 状态不动（原则 5）。
	h := newHarness(t)
	channelErr := errors.New("storage read face unavailable")
	h.vols.err = channelErr
	target := h.mustCreate(nameIscsi)
	_, err := h.m.MapVolume(context.Background(), target.UID, 0, refOK)
	if !errors.Is(err, channelErr) {
		t.Fatalf("want channel error propagated, got %v", err)
	}
	if got := h.readTarget(t, target.UID); len(got.LUNs) != 0 {
		t.Errorf("state changed after channel failure: %v", got.LUNs)
	}
}

func TestMapVolumeResolvedBackingInvalid(t *testing.T) {
	// 缝产物合同复核：词表外 Kind / 非绝对路径 = 装配合同破坏，
	// typed INTERNAL（不是产品拒绝）。
	for _, rv := range []ResolvedVolume{
		{UID: "x", Kind: BackingKind("scsi"), Path: "/dev/sda"},
		{UID: "x", Kind: BackingBlockDevice, Path: "dev/sda"},
	} {
		h := newHarness(t)
		h.vols.vols[refOK] = rv
		target := h.mustCreate(nameIscsi)
		_, err := h.m.MapVolume(context.Background(), target.UID, 0, refOK)
		wantCode(t, err, errs.CodeInternal)
		wantReason(t, err, ReasonBackingInvalid)
	}
}

func TestMapVolumeDuplicateMappingRefused(t *testing.T) {
	// 重复映射两个向：同一单元号换卷、同一卷换单元号，都 typed 拒绝。
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	target = h.mustMap(target.UID, 0, refOK)
	if _, err := h.m.MapVolume(context.Background(), target.UID, 0, refTwo); err == nil {
		t.Error("duplicate lun id accepted")
	} else {
		wantCode(t, err, errs.CodeAlreadyExists)
	}
	if _, err := h.m.MapVolume(context.Background(), target.UID, 1, refOK); err == nil {
		t.Error("duplicate backing accepted")
	} else {
		wantCode(t, err, errs.CodeAlreadyExists)
	}
	if got := h.readTarget(t, target.UID); len(got.LUNs) != 1 {
		t.Errorf("state changed after duplicate refusals: %v", got.LUNs)
	}
}

func TestMapVolumeDeviceConflictTypedWord(t *testing.T) {
	// 设备占用 typed 词：探测归 Provider，词汇钉在本层。
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	h.bee.errOn["map:"+nameIscsi+"/0"] = fmt.Errorf("probe: %w", ErrConflictBackingOccupied)
	_, err := h.m.MapVolume(context.Background(), target.UID, 0, refOK)
	wantCode(t, err, errs.CodeDependencyBlocked)
	wantReason(t, err, ReasonBackingOccupied)
	if got := h.readTarget(t, target.UID); got.State != StateCreated {
		t.Errorf("state changed after conflict refusal: %q", got.State)
	}
}

func TestMapVolumeReadbackRefuted(t *testing.T) {
	// 读回反驳：enact 无错而重读没看到映射——不落账，状态不动。
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	h.bee.mangleOn["map:"+nameIscsi+"/0"] = func(f *TargetFacts) { f.LUNs = nil }
	_, err := h.m.MapVolume(context.Background(), target.UID, 0, refOK)
	wantCode(t, err, errs.CodeDependencyBlocked)
	wantReason(t, err, ReasonIntentNotEffective)
	if got := h.readTarget(t, target.UID); got.State != StateCreated || len(got.LUNs) != 0 {
		t.Errorf("state advanced on refuted read-back: %+v", got)
	}
}

func TestMapVolumeSettlesOnlyItsOwnIntent(t *testing.T) {
	// 外来漂移不在动词回执上吸收：回执里的外来 LUN 不进记录
	// （§4 外部修改的观察与漂移呈现另有归属，动词只结算自己的意图）。
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	h.bee.state[nameIscsi].LUNs = append(h.bee.state[nameIscsi].LUNs, LUNFact{LUN: 7, Backing: "/dev/foreign"})
	target = h.mustMap(target.UID, 0, refOK)
	if len(target.LUNs) != 1 || target.LUNs[0].LUN != 0 {
		t.Errorf("record absorbed foreign drift: %v", target.LUNs)
	}
}

func TestGrantInitiatorForwardChainAndState(t *testing.T) {
	h := newHarness(t)
	// 正向链序：created（无映射）上不授权——先映射卷。
	created := h.mustCreate(nameIscsi)
	_, err := h.m.GrantInitiator(context.Background(), created.UID, initiA)
	wantCode(t, err, errs.CodeDependencyBlocked)
	wantReason(t, err, ReasonMapVolumeFirst)

	target := h.mustMap(created.UID, 0, refOK)
	target = h.mustGrant(target.UID, initiA)
	if target.State != StatePublished {
		t.Errorf("state after grant = %q, want published", target.State)
	}
	if len(target.ACLs) != 1 || target.ACLs[0].Initiator != initiA {
		t.Errorf("acls = %v, want [%s]", target.ACLs, initiA)
	}
	// published 上追加授权仍是 published。
	target = h.mustGrant(target.UID, initiB)
	if target.State != StatePublished || len(target.ACLs) != 2 {
		t.Errorf("second grant = %q/%v, want published with 2 acls", target.State, target.ACLs)
	}
	// ACL 按名序维护。
	if target.ACLs[0].Initiator != initiA || target.ACLs[1].Initiator != initiB {
		t.Errorf("acl order = %v, want [%s %s]", target.ACLs, initiA, initiB)
	}
}

func TestGrantInitiatorCrossProtocolRefused(t *testing.T) {
	h := newHarness(t)
	target := h.mustCreate(nameNvme)
	target = h.mustMap(target.UID, 0, refOK)
	// iqn initiator 不进 nvme-of subsystem：词形拒绝。
	if _, err := h.m.GrantInitiator(context.Background(), target.UID, initiA); err == nil {
		t.Error("iqn initiator accepted on nvme-of target")
	} else {
		wantCode(t, err, errs.CodeSchemaInvalid)
	}
	target = h.mustGrant(target.UID, nvmeHost)
	if len(target.ACLs) != 1 || target.ACLs[0].Initiator != nvmeHost {
		t.Errorf("acls = %v, want [%s]", target.ACLs, nvmeHost)
	}
}

func TestGrantInitiatorDuplicateRefused(t *testing.T) {
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	target = h.mustMap(target.UID, 0, refOK)
	h.mustGrant(target.UID, initiA)
	_, err := h.m.GrantInitiator(context.Background(), target.UID, initiA)
	wantCode(t, err, errs.CodeAlreadyExists)
}

func TestGrantInitiatorReadbackRefuted(t *testing.T) {
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	target = h.mustMap(target.UID, 0, refOK)
	h.bee.mangleOn["grant:"+nameIscsi+"/"+initiA] = func(f *TargetFacts) { f.ACLs = nil }
	_, err := h.m.GrantInitiator(context.Background(), target.UID, initiA)
	wantCode(t, err, errs.CodeDependencyBlocked)
	wantReason(t, err, ReasonIntentNotEffective)
	if got := h.readTarget(t, target.UID); got.State != StateMapped {
		t.Errorf("state advanced on refuted read-back: %q", got.State)
	}
}

func TestRevokeInitiatorStateTransitions(t *testing.T) {
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	target = h.mustMap(target.UID, 0, refOK)
	// mapped 上没有可撤的 ACL：NOT_FOUND（缺席不是链序词）。
	if _, err := h.m.RevokeInitiator(context.Background(), target.UID, initiA); err == nil {
		t.Fatal("revoke on mapped accepted")
	} else {
		wantCode(t, err, errs.CodeNotFound)
	}
	target = h.mustGrant(target.UID, initiA)
	target = h.mustGrant(target.UID, initiB)
	// 撤一条仍是 published。
	target, err := h.m.RevokeInitiator(context.Background(), target.UID, initiB)
	if err != nil {
		t.Fatalf("RevokeInitiator: %v", err)
	}
	if target.State != StatePublished || len(target.ACLs) != 1 {
		t.Errorf("after one revoke = %q/%v, want published with 1 acl", target.State, target.ACLs)
	}
	// 撤最后一条回 mapped。
	target, err = h.m.RevokeInitiator(context.Background(), target.UID, initiA)
	if err != nil {
		t.Fatalf("RevokeInitiator: %v", err)
	}
	if target.State != StateMapped || len(target.ACLs) != 0 {
		t.Errorf("after last revoke = %q/%v, want mapped with 0 acls", target.State, target.ACLs)
	}
}

func TestUnmapVolumeReverseChainGate(t *testing.T) {
	// 反向链序（先断后撤）：published 上不撤映射，先撤 ACL。
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	target = h.mustMap(target.UID, 0, refOK)
	target = h.mustGrant(target.UID, initiA)
	_, err := h.m.UnmapVolume(context.Background(), target.UID, 0)
	wantCode(t, err, errs.CodeDependencyBlocked)
	wantReason(t, err, ReasonRevokeACLsFirst)
	if got := h.readTarget(t, target.UID); got.State != StatePublished || len(got.LUNs) != 1 {
		t.Errorf("state changed after reverse-chain refusal: %+v", got)
	}
}

func TestUnmapVolumeStateTransitions(t *testing.T) {
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	// created 上没有可摘的映射：NOT_FOUND。
	if _, err := h.m.UnmapVolume(context.Background(), target.UID, 0); err == nil {
		t.Fatal("unmap on created accepted")
	} else {
		wantCode(t, err, errs.CodeNotFound)
	}
	target = h.mustMap(target.UID, 0, refOK)
	target = h.mustMap(target.UID, 1, refTwo)
	// 摘一条仍是 mapped。
	target, err := h.m.UnmapVolume(context.Background(), target.UID, 1)
	if err != nil {
		t.Fatalf("UnmapVolume: %v", err)
	}
	if target.State != StateMapped || len(target.LUNs) != 1 {
		t.Errorf("after one unmap = %q/%v, want mapped with 1 lun", target.State, target.LUNs)
	}
	// 摘最后一条回 created。
	target, err = h.m.UnmapVolume(context.Background(), target.UID, 0)
	if err != nil {
		t.Fatalf("UnmapVolume: %v", err)
	}
	if target.State != StateCreated || len(target.LUNs) != 0 {
		t.Errorf("after last unmap = %q/%v, want created with 0 luns", target.State, target.LUNs)
	}
	// 不存在的单元号：NOT_FOUND。
	target = h.mustMap(target.UID, 0, refOK)
	if _, err := h.m.UnmapVolume(context.Background(), target.UID, 9); err == nil {
		t.Fatal("unmap of unknown lun accepted")
	} else {
		wantCode(t, err, errs.CodeNotFound)
	}
}

func TestTearDownFullChainOrder(t *testing.T) {
	// 撤销全链：反向链序——撤全部 ACL（名字序）→ 摘全部映射（LUN id
	// 降序 unwind）→ 销毁；撤销后读回 = destroyed 终态、无映射无 ACL。
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	target = h.mustMap(target.UID, 0, refOK)
	target = h.mustMap(target.UID, 3, refTwo)
	target = h.mustGrant(target.UID, initiB)
	target = h.mustGrant(target.UID, initiA)

	got, err := h.m.TearDown(context.Background(), target.UID)
	if err != nil {
		t.Fatalf("TearDown: %v", err)
	}
	if got.State != StateDestroyed || len(got.LUNs) != 0 || len(got.ACLs) != 0 {
		t.Errorf("teardown record = %q/%v/%v, want destroyed/empty/empty", got.State, got.LUNs, got.ACLs)
	}
	// 后端腿序：撤 ACL（a→b）→ 摘映射（3→0）→ 销毁。调用日志含正向
	// 链的 setup 调用，比较撤销全链的尾巴。
	want := []string{
		"revoke " + nameIscsi + " " + initiA,
		"revoke " + nameIscsi + " " + initiB,
		"unmap " + nameIscsi + " 3",
		"unmap " + nameIscsi + " 0",
		"destroy " + nameIscsi,
	}
	tail := h.bee.calls[len(h.bee.calls)-len(want):]
	for i, c := range want {
		if tail[i] != c {
			t.Fatalf("backend teardown call %d = %q, want %q (all: %v)", i, tail[i], c, h.bee.calls)
		}
	}
	// 撤销后读回：终态墓碑可见。
	read := h.readTarget(t, target.UID)
	if read.State != StateDestroyed || len(read.LUNs) != 0 || len(read.ACLs) != 0 {
		t.Errorf("read-back after teardown = %q/%v/%v", read.State, read.LUNs, read.ACLs)
	}
}

func TestTearDownPartialFailureHonestPrefix(t *testing.T) {
	// 链中途不可证：撤销停在已证实边界，快照如实（已撤的 ACL 落账、
	// 未到的映射原样），错误如实上抛——不谎报全撤，也不把部分折叠成
	// 成功或全败（三态纪律）。
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	target = h.mustMap(target.UID, 0, refOK)
	target = h.mustGrant(target.UID, initiA)
	target = h.mustGrant(target.UID, initiB)
	h.bee.errOn["revoke:"+nameIscsi+"/"+initiB] = fmt.Errorf("helper killed: %w", ErrUncertain)

	got, err := h.m.TearDown(context.Background(), target.UID)
	wantCode(t, err, errs.CodeOperationUncertain)
	if got.State != StatePublished {
		t.Errorf("state after partial teardown = %q, want published", got.State)
	}
	if len(got.ACLs) != 1 || got.ACLs[0].Initiator != initiB {
		t.Errorf("acls after partial teardown = %v, want [%s] only", got.ACLs, initiB)
	}
	if len(got.LUNs) != 1 {
		t.Errorf("luns after partial teardown = %v, want untouched", got.LUNs)
	}
}

func TestTearDownTwiceRefused(t *testing.T) {
	// 终态不接受任何动词（含第二次撤销）。
	h := newHarness(t)
	target := h.mustCreate(nameIscsi)
	if _, err := h.m.TearDown(context.Background(), target.UID); err != nil {
		t.Fatalf("first TearDown: %v", err)
	}
	_, err := h.m.TearDown(context.Background(), target.UID)
	wantCode(t, err, errs.CodeDependencyBlocked)
	wantReason(t, err, ReasonTargetDestroyed)
}

func TestGetTargetUnknownRefused(t *testing.T) {
	h := newHarness(t)
	if _, err := h.m.GetTarget(context.Background(), "bs-missing"); err == nil {
		t.Fatal("GetTarget of unknown uid accepted")
	} else {
		wantCode(t, err, errs.CodeNotFound)
	}
}

func TestStateTransitionTableIsExplicit(t *testing.T) {
	// 转移表显式枚举逐格钉死：规则改动必须是有意的（改表必须改本测）。
	want := map[verb][]TargetState{
		verbMapVolume:       {StateCreated, StateMapped, StatePublished},
		verbUnmapVolume:     {StateMapped},
		verbGrantInitiator:  {StateMapped, StatePublished},
		verbRevokeInitiator: {StatePublished},
		verbTearDown:        {StateCreated, StateMapped, StatePublished},
	}
	if len(legalFrom) != len(want) {
		t.Fatalf("transition table carries %d verbs, want %d", len(legalFrom), len(want))
	}
	for v, states := range want {
		got, ok := legalFrom[v]
		if !ok {
			t.Fatalf("verb %q missing from the transition table", v)
		}
		if len(got) != len(states) {
			t.Fatalf("verb %q accepts %v, want %v", v, got, states)
		}
		for _, s := range states {
			if !transitionAllowed(v, s) {
				t.Errorf("verb %q must accept %q", v, s)
			}
		}
	}
	// destroyed 不在任何动词的源状态里（终态）。
	for v := range legalFrom {
		if transitionAllowed(v, StateDestroyed) {
			t.Errorf("verb %q must not accept the destroyed terminal state", v)
		}
	}
}

func TestStateMatrixViaVerbs(t *testing.T) {
	// 20 格行为矩阵：每格从该状态的新鲜 target 出发，钉住每个动词的
	// 判定（ok / typed code + 链序词）。表与行为的漂移在此暴露。
	cells := []struct {
		state  TargetState
		verb   verb
		wantOK bool
		code   errs.Code
		reason string
	}{
		{StateCreated, verbMapVolume, true, "", ""},
		{StateCreated, verbUnmapVolume, false, errs.CodeNotFound, ""},
		{StateCreated, verbGrantInitiator, false, errs.CodeDependencyBlocked, ReasonMapVolumeFirst},
		{StateCreated, verbRevokeInitiator, false, errs.CodeNotFound, ""},
		{StateCreated, verbTearDown, true, "", ""},

		{StateMapped, verbMapVolume, true, "", ""},
		{StateMapped, verbUnmapVolume, true, "", ""},
		{StateMapped, verbGrantInitiator, true, "", ""},
		{StateMapped, verbRevokeInitiator, false, errs.CodeNotFound, ""},
		{StateMapped, verbTearDown, true, "", ""},

		{StatePublished, verbMapVolume, true, "", ""},
		{StatePublished, verbUnmapVolume, false, errs.CodeDependencyBlocked, ReasonRevokeACLsFirst},
		{StatePublished, verbGrantInitiator, true, "", ""},
		{StatePublished, verbRevokeInitiator, true, "", ""},
		{StatePublished, verbTearDown, true, "", ""},

		{StateDestroyed, verbMapVolume, false, errs.CodeDependencyBlocked, ReasonTargetDestroyed},
		{StateDestroyed, verbUnmapVolume, false, errs.CodeDependencyBlocked, ReasonTargetDestroyed},
		{StateDestroyed, verbGrantInitiator, false, errs.CodeDependencyBlocked, ReasonTargetDestroyed},
		{StateDestroyed, verbRevokeInitiator, false, errs.CodeDependencyBlocked, ReasonTargetDestroyed},
		{StateDestroyed, verbTearDown, false, errs.CodeDependencyBlocked, ReasonTargetDestroyed},
	}
	for _, c := range cells {
		t.Run(string(c.state)+"/"+string(c.verb), func(t *testing.T) {
			h := newHarness(t)
			target := h.build(c.state)
			var err error
			switch c.verb {
			case verbMapVolume:
				_, err = h.m.MapVolume(context.Background(), target.UID, 9, refTwo)
			case verbUnmapVolume:
				_, err = h.m.UnmapVolume(context.Background(), target.UID, 0)
			case verbGrantInitiator:
				_, err = h.m.GrantInitiator(context.Background(), target.UID, initiB)
			case verbRevokeInitiator:
				_, err = h.m.RevokeInitiator(context.Background(), target.UID, initiA)
			case verbTearDown:
				_, err = h.m.TearDown(context.Background(), target.UID)
			}
			if c.wantOK {
				if err != nil {
					t.Fatalf("verb on %s refused: %v", c.state, err)
				}
				return
			}
			wantCode(t, err, c.code)
			if c.reason != "" {
				wantReason(t, err, c.reason)
			}
		})
	}
}

// readTarget 是 GetTarget 的测试助手（断言前重读产品快照）。
func (h *harness) readTarget(t *testing.T, uid string) Target {
	t.Helper()
	got, err := h.m.GetTarget(context.Background(), uid)
	if err != nil {
		t.Fatalf("GetTarget(%s): %v", uid, err)
	}
	return got
}
