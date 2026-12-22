// Package blocksharetest 是块共享域 Provider 缝的消费者合同钉测套件
// （naslo-kl4r）：域（消费者）在 blockshare.Backend 上依赖的每一条合同
// 都在这里钉测，未来 LIO 与 nvmet 两个 Provider（naslo-55i 拆票 2/4、
// 3/4）的竖切测试复用同一套——Provider 侧不需要重述合同，跑一遍即验。
//
// 本包是测试支持包（import testing），不进生产装配。
//
// 合同全文见 internal/domain/blockshare/port.go 文件头；本套件按两套
// 协议名字（iqn 与 nqn）各走一遍全链，钉住：
//
//   - 读回优先：每个动词的回执来自 Provider 自己的观察面，且如实反映
//     动词后的状态（enact 与观察是两个事实，只交付后者）；
//   - 哨兵词汇：后端同名 target 拒绝包 ErrConflictTargetExists；
//   - 对缺席 target 的动词 typed 拒绝（零副作用），Observe 对缺席
//     target 返回 Present=false 的快照（缺席是事实不是拒绝）。
package blocksharetest

import (
	"context"
	"errors"
	"fmt"
	"testing"

	"naslo/internal/domain/blockshare"
	"naslo/internal/errs"
)

// contractName 是一套协议名（一套一个 target 名走完全链）。
type contractName struct {
	label string // 协议标签（子测试名前缀）
	name  string // target 名（词形随协议族）
	host  string // initiator 名（词形随协议族）
}

var contractNames = []contractName{
	{label: "iscsi", name: "iqn.2026-01.org.naslo.contract:disk", host: "iqn.1998-10.org.naslo.contract:host"},
	{label: "nvme-of", name: "nqn.2014-08.org.naslo.contract:disk", host: "nqn.2014-08.org.naslo.contract:host"},
}

var contractBacking = blockshare.ResolvedVolume{
	UID:  "vol-contract",
	Kind: blockshare.BackingBlockDevice,
	Path: "/dev/naslo-contract-test",
}

// contractLUN is valid for both iSCSI and NVMe-oF. NSID 0 is reserved by
// nvmet, while the LUNID product type intentionally leaves protocol ranges to
// each Provider.
const contractLUN blockshare.LUNID = 1

// RunProviderContract 用一个新鲜 Backend 实例走完整合同。newBackend
// 每套协议名调用一次（实例间互不共享状态）。
func RunProviderContract(t *testing.T, newBackend func() blockshare.Backend) {
	runProviderContractCases(t, newBackend, contractNames)
}

// RunNVMeOFProviderContract runs the shared backend contract only with the
// NVMe-oF identity. An nvmet-only Provider must not be asked to accept iSCSI
// IQNs merely because the generic contract also covers the LIO implementation.
func RunNVMeOFProviderContract(t *testing.T, newBackend func() blockshare.Backend) {
	runProviderContractCases(t, newBackend, contractNames[1:])
}

// RunISCSIProviderContract runs the shared backend contract only with the
// iSCSI identity — the symmetric counterpart of RunNVMeOFProviderContract for
// the LIO Provider: an iSCSI-only Provider must not be asked to accept NQNs
// (naslo-ndrn; word-form refusals are the discipline, not contract failures).
func RunISCSIProviderContract(t *testing.T, newBackend func() blockshare.Backend) {
	runProviderContractCases(t, newBackend, contractNames[:1])
}

func runProviderContractCases(t *testing.T, newBackend func() blockshare.Backend, cases []contractName) {
	t.Helper()
	if newBackend == nil {
		t.Fatal("RunProviderContract requires a backend constructor")
	}
	for _, c := range cases {
		t.Run(c.label, func(t *testing.T) {
			b := newBackend()
			if b == nil {
				t.Fatal("backend constructor returned nil")
			}
			ctx := context.Background()

			t.Run("probe_answers", func(t *testing.T) {
				if _, err := b.Probe(ctx); err != nil {
					t.Fatalf("Probe: %v", err)
				}
			})

			t.Run("observe_absent_is_a_fact_not_a_refusal", func(t *testing.T) {
				facts, err := b.Observe(ctx, c.name)
				if err != nil {
					t.Fatalf("Observe(absent): %v", err)
				}
				if facts.Present {
					t.Fatalf("Observe(absent) = %+v, want Present=false", facts)
				}
			})

			t.Run("create_target_readback_present", func(t *testing.T) {
				facts, err := b.CreateTarget(ctx, c.name)
				if err != nil {
					t.Fatalf("CreateTarget: %v", err)
				}
				// 读回优先：回执必须是创建后的观察——Present、无映射、无授权。
				if !facts.Present || facts.Name != c.name || len(facts.LUNs) != 0 || len(facts.ACLs) != 0 {
					t.Fatalf("CreateTarget read-back = %+v, want present empty target", facts)
				}
			})

			t.Run("create_target_duplicate_refused_with_sentinel", func(t *testing.T) {
				_, err := b.CreateTarget(ctx, c.name)
				if err == nil {
					t.Fatal("duplicate CreateTarget accepted (creating an existing fact is not an idempotent write)")
				}
				if !errors.Is(err, blockshare.ErrConflictTargetExists) {
					t.Fatalf("duplicate CreateTarget = %v, want ErrConflictTargetExists", err)
				}
			})

			t.Run("map_lun_readback_present", func(t *testing.T) {
				facts, err := b.MapLUN(ctx, c.name, contractLUN, contractBacking)
				if err != nil {
					t.Fatalf("MapLUN: %v", err)
				}
				if !facts.HasLUN(contractLUN) {
					t.Fatalf("MapLUN read-back = %+v, want lun %d present", facts, contractLUN)
				}
			})

			t.Run("map_lun_duplicate_refused", func(t *testing.T) {
				if _, err := b.MapLUN(ctx, c.name, contractLUN, contractBacking); err == nil {
					t.Fatal("duplicate MapLUN accepted")
				}
			})

			t.Run("grant_initiator_readback_present", func(t *testing.T) {
				facts, err := b.GrantInitiator(ctx, c.name, c.host)
				if err != nil {
					t.Fatalf("GrantInitiator: %v", err)
				}
				if !facts.HasInitiator(c.host) {
					t.Fatalf("GrantInitiator read-back = %+v, want %s present", facts, c.host)
				}
			})

			t.Run("grant_initiator_duplicate_refused", func(t *testing.T) {
				if _, err := b.GrantInitiator(ctx, c.name, c.host); err == nil {
					t.Fatal("duplicate GrantInitiator accepted")
				}
			})

			t.Run("revoke_initiator_readback_absent", func(t *testing.T) {
				facts, err := b.RevokeInitiator(ctx, c.name, c.host)
				if err != nil {
					t.Fatalf("RevokeInitiator: %v", err)
				}
				if facts.HasInitiator(c.host) {
					t.Fatalf("RevokeInitiator read-back = %+v, want %s absent", facts, c.host)
				}
			})

			t.Run("unmap_lun_readback_absent", func(t *testing.T) {
				facts, err := b.UnmapLUN(ctx, c.name, contractLUN)
				if err != nil {
					t.Fatalf("UnmapLUN: %v", err)
				}
				if facts.HasLUN(contractLUN) {
					t.Fatalf("UnmapLUN read-back = %+v, want lun %d absent", facts, contractLUN)
				}
			})

			t.Run("destroy_target_readback_absent", func(t *testing.T) {
				facts, err := b.DestroyTarget(ctx, c.name)
				if err != nil {
					t.Fatalf("DestroyTarget: %v", err)
				}
				if facts.Present {
					t.Fatalf("DestroyTarget read-back = %+v, want Present=false", facts)
				}
				after, err := b.Observe(ctx, c.name)
				if err != nil {
					t.Fatalf("Observe after destroy: %v", err)
				}
				if after.Present {
					t.Fatalf("Observe after destroy = %+v, want Present=false", after)
				}
			})

			t.Run("verbs_on_absent_target_refused", func(t *testing.T) {
				// 缺席 target 上的动词是 typed 拒绝（零副作用），绝不是
				// 伪造的成功回执。
				ghost := c.name + "-ghost"
				if _, err := b.MapLUN(ctx, ghost, contractLUN, contractBacking); err == nil {
					t.Error("MapLUN on absent target accepted")
				}
				if _, err := b.UnmapLUN(ctx, ghost, contractLUN); err == nil {
					t.Error("UnmapLUN on absent target accepted")
				}
				if _, err := b.GrantInitiator(ctx, ghost, c.host); err == nil {
					t.Error("GrantInitiator on absent target accepted")
				}
				if _, err := b.RevokeInitiator(ctx, ghost, c.host); err == nil {
					t.Error("RevokeInitiator on absent target accepted")
				}
				if _, err := b.DestroyTarget(ctx, ghost); err == nil {
					t.Error("DestroyTarget on absent target accepted")
				}
			})
		})
	}
}

// MemBackend 是 Backend 合同的参照内存实现（诚实最小实现：enact +
// 从自身状态重读回执），供消费者侧测试搭装置用——它不是生产实现，
// 也不是 Provider 竖切的替身（竖切用真二进制）。
type MemBackend struct {
	state map[string]*blockshare.TargetFacts
}

// NewMemBackend 铸一个空的后端状态。
func NewMemBackend() *MemBackend {
	return &MemBackend{state: map[string]*blockshare.TargetFacts{}}
}

func (m *MemBackend) readback(name string) blockshare.TargetFacts {
	st, ok := m.state[name]
	if !ok {
		return blockshare.TargetFacts{Name: name, Present: false}
	}
	out := *st
	out.LUNs = append([]blockshare.LUNFact(nil), st.LUNs...)
	out.ACLs = append([]string(nil), st.ACLs...)
	return out
}

func (m *MemBackend) Probe(_ context.Context) (blockshare.ProbeFacts, error) {
	return blockshare.ProbeFacts{Present: true, Detail: "blocksharetest memory backend"}, nil
}

func (m *MemBackend) CreateTarget(_ context.Context, name string) (blockshare.TargetFacts, error) {
	if _, ok := m.state[name]; ok {
		return blockshare.TargetFacts{}, fmt.Errorf("membackend: %w", blockshare.ErrConflictTargetExists)
	}
	m.state[name] = &blockshare.TargetFacts{Name: name, Present: true}
	return m.readback(name), nil
}

func (m *MemBackend) DestroyTarget(_ context.Context, name string) (blockshare.TargetFacts, error) {
	if _, ok := m.state[name]; !ok {
		return blockshare.TargetFacts{}, errs.E(errs.CodeNotFound, "membackend: no such target", "name", name)
	}
	delete(m.state, name)
	return m.readback(name), nil
}

func (m *MemBackend) MapLUN(_ context.Context, name string, lun blockshare.LUNID, backing blockshare.ResolvedVolume) (blockshare.TargetFacts, error) {
	st, ok := m.state[name]
	if !ok {
		return blockshare.TargetFacts{}, errs.E(errs.CodeNotFound, "membackend: no such target", "name", name)
	}
	for _, l := range st.LUNs {
		if l.LUN == lun {
			return blockshare.TargetFacts{}, errs.E(errs.CodeAlreadyExists, "membackend: lun id already mapped", "lun", fmt.Sprint(lun))
		}
	}
	st.LUNs = append(st.LUNs, blockshare.LUNFact{LUN: lun, Backing: backing.Path})
	return m.readback(name), nil
}

func (m *MemBackend) UnmapLUN(_ context.Context, name string, lun blockshare.LUNID) (blockshare.TargetFacts, error) {
	st, ok := m.state[name]
	if !ok {
		return blockshare.TargetFacts{}, errs.E(errs.CodeNotFound, "membackend: no such target", "name", name)
	}
	for i, l := range st.LUNs {
		if l.LUN == lun {
			st.LUNs = append(st.LUNs[:i], st.LUNs[i+1:]...)
			return m.readback(name), nil
		}
	}
	return blockshare.TargetFacts{}, errs.E(errs.CodeNotFound, "membackend: no such lun", "name", name, "lun", fmt.Sprint(lun))
}

func (m *MemBackend) GrantInitiator(_ context.Context, name, initiator string) (blockshare.TargetFacts, error) {
	st, ok := m.state[name]
	if !ok {
		return blockshare.TargetFacts{}, errs.E(errs.CodeNotFound, "membackend: no such target", "name", name)
	}
	for _, a := range st.ACLs {
		if a == initiator {
			return blockshare.TargetFacts{}, errs.E(errs.CodeAlreadyExists, "membackend: initiator already granted", "initiator", initiator)
		}
	}
	st.ACLs = append(st.ACLs, initiator)
	return m.readback(name), nil
}

func (m *MemBackend) RevokeInitiator(_ context.Context, name, initiator string) (blockshare.TargetFacts, error) {
	st, ok := m.state[name]
	if !ok {
		return blockshare.TargetFacts{}, errs.E(errs.CodeNotFound, "membackend: no such target", "name", name)
	}
	for i, a := range st.ACLs {
		if a == initiator {
			st.ACLs = append(st.ACLs[:i], st.ACLs[i+1:]...)
			return m.readback(name), nil
		}
	}
	return blockshare.TargetFacts{}, errs.E(errs.CodeNotFound, "membackend: no such initiator", "name", name, "initiator", initiator)
}

func (m *MemBackend) Observe(_ context.Context, name string) (blockshare.TargetFacts, error) {
	return m.readback(name), nil
}
