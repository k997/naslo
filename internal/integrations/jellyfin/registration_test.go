package jellyfin

// registration_test.go — §10.1 版本登记流程的判定与登记面(naslo-6xx.8)。
//
// 登记 = 集成状态行的 supported_contract/backend_version 写入(README §3
// supported_contract 字段):InitializeInstance 首登记;VerifyInstance 在
// 观测版本变化(同线补丁演进)或策展契约前进时重登记。未知版本、跨线
// 版本、prerelease 构建一律 typed 拒绝(backend_contract_mismatch 词,
// DEPENDENCY_BLOCKED 码,naslo-6xx.10 映射)且记录保持原样——兼容标记
// 只能来自契约判定,不能来自健康端点成功(README §10.1 逐字)。

import (
	"context"
	"fmt"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// setProbeVersion 让 fake 上游的 /System/Info/Public 报告任意版本
// (登记判定的可编排面;其余腿沿用真实初始化流程)。
func (f *fakeUpstream) setProbeVersion(v string) { f.probeVersion = v }

func newVerifyFixture(t *testing.T) *serviceFixture {
	t.Helper()
	fx := newServiceFixture(t)
	if _, err := fx.svc.InitializeInstance(context.Background(), fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	return fx
}

// 同线补丁演进:观测版本变化 → backend_version 重登记,且
// supported_contract 恒等于本二进制的 SupportedContract(策展前进后
// 旧记录的重登记路径)。
func TestVerifyInstanceRegistersObservedVersion(t *testing.T) {
	fx := newVerifyFixture(t)
	fx.up.setProbeVersion("12.1.3")
	st, err := fx.svc.VerifyInstance(context.Background(), fx.appUID)
	if err != nil {
		t.Fatalf("verify with in-line newer patch refused: %v", err)
	}
	if st.BackendVersion != "12.1.3" {
		t.Fatalf("observed version not registered: %q", st.BackendVersion)
	}
	if st.SupportedContract != SupportedContract {
		t.Fatalf("supported contract not re-registered: %q, want %q", st.SupportedContract, SupportedContract)
	}
	// 写后读回(原则 1):登记以持久面读回为准。
	after, err := fx.store.GetInstance(context.Background(), fx.appUID)
	if err != nil || after.BackendVersion != "12.1.3" || after.SupportedContract != SupportedContract {
		t.Fatalf("registration not persisted: %+v err=%v", after, err)
	}
}

// 策展契约前进(版本观测值未变、记录里的 supported_contract 落后于本
// 二进制的钉):VerifyInstance 把记录重登记到当前契约。这是"升级时登记
// 新契约版本"的落点(README §10.1 登记 supported 步骤)。
func TestVerifyInstanceReRegistersStaleContract(t *testing.T) {
	fx := newVerifyFixture(t)
	// 种一个落后于本二进制钉的旧契约记录(上一策展版本的形状)。
	st, err := fx.store.GetInstance(context.Background(), fx.appUID)
	if err != nil {
		t.Fatal(err)
	}
	st.SupportedContract = "jellyfin-11.0"
	if _, err := fx.store.PutInstance(context.Background(), st); err != nil {
		t.Fatal(err)
	}
	got, err := fx.svc.VerifyInstance(context.Background(), fx.appUID)
	if err != nil {
		t.Fatalf("verify refused on stale contract record: %v", err)
	}
	if got.SupportedContract != SupportedContract {
		t.Fatalf("stale contract not re-registered: %q, want %q", got.SupportedContract, SupportedContract)
	}
}

// 跨线版本:typed 拒绝(backend_contract_mismatch),记录保持原样——
// 不被推进到契约外状态。
func TestVerifyInstanceRefusesOutOfLineVersion(t *testing.T) {
	fx := newVerifyFixture(t)
	before, err := fx.store.GetInstance(context.Background(), fx.appUID)
	if err != nil {
		t.Fatal(err)
	}
	fx.up.setProbeVersion("12.2.0")
	if _, err := fx.svc.VerifyInstance(context.Background(), fx.appUID); err == nil ||
		!strings.Contains(fmt.Sprint(err), "12.2.0") {
		t.Fatalf("out-of-line version not refused with observed version: %v", err)
	}
	after, err := fx.store.GetInstance(context.Background(), fx.appUID)
	if err != nil {
		t.Fatal(err)
	}
	if after.BackendVersion != before.BackendVersion || after.SupportedContract != before.SupportedContract {
		t.Fatalf("refused verify mutated the record: %+v -> %+v", before, after)
	}
}

// prerelease 构建:同一 12.1 线内也未登记,typed DEPENDENCY_BLOCKED +
// backend_contract_mismatch(fail-closed:契约测试跑在稳定构建上,
// prerelease 不是已验收契约;码映射 naslo-6xx.10 裁决)。
func TestVerifyInstanceRefusesPrereleaseVersion(t *testing.T) {
	fx := newVerifyFixture(t)
	fx.up.setProbeVersion("12.1.1-beta.1")
	_, err := fx.svc.VerifyInstance(context.Background(), fx.appUID)
	if !isCode(err, errs.CodeDependencyBlocked) || mediaState(err) != stateBackendContractMismatch {
		t.Fatalf("prerelease version accepted: %v", err)
	}
}
