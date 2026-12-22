package sync

// 已知限制诚实钉(登记 ≠ 批准;各自点名归属决策与翻转条件;形态沿旧仓
// nx0569_known_limits_pin_test.go 的诚实契约)。
//
//   - NX-0425(同 inode 盲区,blocked):判变的检测域是对象身份/version
//     token 面;version token 不变的双端原地内容改写对 KEEP 判定不可见。
//     这是登记的检测域边界,不是已关闭缺陷,也绝不宣称 fail-closed——
//     本钉 pin 账本在此形状下的诚实行为:不为无人读过的内容伪造内容
//     证明(LastTransferredHash 保持上次可信传输摘要),头不虚动。检测
//     域闭路(校验和模式 vs 适配器枚举摘要)落地时,本钉翻转修前红铰链。
//
//   - 休眠面收口钉:全局赢者冲突词、未放行删除传播词与镜像模式×双向
//     方向在域内准入(CreateJob)与 run 守卫(直插存量行的形状)双面
//     全数 typed 拒绝——词汇在类型层可见,入口紧闭;不存在存量任务漂移
//     进未验证 Profile 的通道。(TWO_WAY 本体自 naslo-rd6.2 起转正:
//     rd6.1 的双面关闭钉测已改写为放行钉测,见 twoway_test.go 的
//     TestTwoWayAdmittedAtAdmissionAndRunGuard——不留死词汇。)

import (
	"context"
	"database/sql"
	"testing"
)

// TestKnownLimitNX0425SameTokenContentChangeStaysBlind:version token 不变
// 时,双端原地内容改写对比较不可见——run COMPLETED、判 KEEP、零冲突、
// 零写。诚实契约:
//
//   - 本钉不批准该行为(NX-0425 闭路路径未裁决;登记 ≠ fail-closed);
//   - pin 账本在盲判定旁边的诚实:LastTransferredHash 保持上次可信传输
//     的摘要——绝不为无人读过的内容伪造新内容证明;
//   - 头复现:没有可信事实变化,头不得假装有;
//   - NX-0425 闭路面落地(检测域加入内容级证据)时,本钉翻转为检出
//     CONFLICT 的修前红铰链。
func TestKnownLimitNX0425SameTokenContentChangeStaysBlind(t *testing.T) {
	f := newEngineFixture(t)
	f.ft.src.put("a.txt", "alpha")
	job := f.createJob("blind-spot", "data", "mirror")

	p1 := f.run(job)
	if p1.State != RunCompleted {
		t.Fatalf("baseline run = %s", p1.State)
	}
	items, _, _ := f.itemCounts(job)
	trusted := items["data/a.txt"].LastTransferredHash
	if trusted != fakeDigest([]byte("alpha")) {
		t.Fatalf("fixture invariant: trusted hash = %q", trusted)
	}
	writes := f.writesTotal()

	// 盲形状:双端原地改写内容,version token 原封不动(version 边界上的
	// Dev:Ino 稳定覆写 / inode 复用面)。
	f.ft.dst.Files["a.txt"].Content = []byte("tampered-in-place")
	f.ft.src.Files["a.txt"].Content = []byte("rewritten-in-place")

	p2 := f.run(job)
	if p2.State != RunCompleted || p2.Coverage.Kept != 1 || p2.Coverage.Conflicts != 0 {
		t.Fatalf("blind-spot run = %s %+v, want the registered boundary shape COMPLETED/kept=1/conflicts=0", p2.State, p2.Coverage)
	}
	if f.writesTotal() != writes {
		t.Fatal("the blind judgment writes nothing")
	}
	// 账本不伪造内容证明:记录的摘要仍是上次可信传输的 digest。
	items, _, _ = f.itemCounts(job)
	if got := items["data/a.txt"].LastTransferredHash; got != trusted {
		t.Fatalf("LastTransferredHash = %q, want the unchanged trusted %q (no content proof may be fabricated)", got, trusted)
	}
	// 头复现:没有可信事实变化。
	if p2.BaselineHead != p1.BaselineHead {
		t.Fatalf("head = %q, want the reproduced %q", p2.BaselineHead, p1.BaselineHead)
	}
}

// TestDormantPolicyFacesStayClosedAtAdmissionAndRunGuard:非 MVP 组合在
// 域内准入 typed 拒绝;绕过准入直插的存量行(模拟漂移存量)在 run 守卫
// 面同样 BLOCKED——最后一条路由封闭。
func TestDormantPolicyFacesStayClosedAtAdmissionAndRunGuard(t *testing.T) {
	f := newEngineFixture(t)
	store := NewStore(f.db)
	ctx := context.Background()

	// 准入面:每个未验证组合 typed UNSUPPORTED,任务行不存在。
	// (TWO_WAY+FAIL+KEEP_REMOTE 自 naslo-rd6.2 起转正,移出休眠面;
	// 放行钉测在 twoway_test.go。这里保留的关闭臂是转正边界:双向的
	// 自动赢者与未放行删除词、镜像模式的双向方向,仍在入口紧闭。)
	dormant := []Spec{
		{Source: EndpointRef{StorageUID: "fs-src"}, Destination: EndpointRef{StorageUID: "fs-dst"},
			Direction: DirectionTWO_WAY, ConflictPolicy: "SOURCE_WINS", DeletePolicy: DeleteKEEP_REMOTE, FilterRevision: 1},
		{Source: EndpointRef{StorageUID: "fs-src"}, Destination: EndpointRef{StorageUID: "fs-dst"},
			Direction: DirectionTWO_WAY, ConflictPolicy: ConflictFAIL, DeletePolicy: "PROPAGATE", FilterRevision: 1},
		{Source: EndpointRef{StorageUID: "fs-src"}, Destination: EndpointRef{StorageUID: "fs-dst"},
			Direction: DirectionONE_WAY, ConflictPolicy: "SOURCE_WINS", DeletePolicy: DeleteKEEP_REMOTE, FilterRevision: 1},
		{Source: EndpointRef{StorageUID: "fs-src"}, Destination: EndpointRef{StorageUID: "fs-dst"},
			Direction: DirectionONE_WAY, ConflictPolicy: ConflictFAIL, DeletePolicy: "PROPAGATE", FilterRevision: 1},
		{Source: EndpointRef{StorageUID: "fs-src"}, Destination: EndpointRef{StorageUID: "fs-dst"},
			Direction: DirectionONE_WAY, ConflictPolicy: ConflictFAIL, DeletePolicy: "TRASH", FilterRevision: 1},
		// 镜像模式是单向词汇:双向方向 + 镜像模式仍拒绝(镜像计划器没有
		// 冲突面,双向没有镜像覆盖语义——组合无解释者,S2 通道在入口关闭)。
		{Source: EndpointRef{StorageUID: "fs-src"}, Destination: EndpointRef{StorageUID: "fs-dst"},
			Direction: DirectionTWO_WAY, Mode: ModeMirrorMirror, ConflictPolicy: "",
			DeletePolicy: DeleteMIRROR, FilterRevision: 1},
		// 2026-10-05 审查裁决:Destination.Filters 无解释者(引擎与
		// Rebaseline 只读 Source.Filters)——存了不解释的词在准入关闭。
		{Source: EndpointRef{StorageUID: "fs-src"}, Destination: EndpointRef{StorageUID: "fs-dst",
			Filters: &FilterSpec{Include: []string{"docs"}}},
			Direction: DirectionONE_WAY, ConflictPolicy: ConflictFAIL, DeletePolicy: DeleteKEEP_REMOTE, FilterRevision: 1},
	}
	for i, spec := range dormant {
		if _, err := store.CreateJob(ctx, "", spec); err == nil {
			t.Fatalf("dormant spec %d admitted: %+v", i, spec)
		}
	}
	// 同一门槛的不对称面:Source.Filters 是被解释的比较范围,准入放行。
	if _, err := store.CreateJob(ctx, "job-srcfilters", Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Filters: &FilterSpec{Include: []string{"docs"}}},
		Destination:    EndpointRef{StorageUID: "fs-dst"},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
	}); err != nil {
		t.Fatalf("source filters must stay admitted: %v", err)
	}

	// 存量漂移面:直插一行未验证 Profile 的任务行(绕过准入),run 守卫
	// 在触碰任何端点之前 BLOCKED——零 transport 调用。(rd6.1 期本臂直插
	// TWO_WAY 行;naslo-rd6.2 转正后双向行在 run 守卫放行——放行钉测见
	// twoway_test.go TestTwoWayAdmittedAtAdmissionAndRunGuard 的直插臂。
	// 这里换用仍在休眠面的组合钉同一道守卫:守卫钉的是机制,不是某个词。)
	err := f.db.Mutate(ctx, func(tx *sql.Tx) error {
		return insertJobTx(tx, JobRow{UID: "job-drifted"}, Spec{
			Source:         EndpointRef{StorageUID: "fs-src", Scope: "data"},
			Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "mirror"},
			Direction:      DirectionONE_WAY,
			ConflictPolicy: "SOURCE_WINS",
			DeletePolicy:   DeleteKEEP_REMOTE,
			FilterRevision: 1,
		}, nowUTC())
	})
	if err != nil {
		t.Fatal(err)
	}
	res, err := passTransient(t, "RunSync (drifted job)", func() (RunResult, error) {
		return f.eng.RunSync(ctx, "job-drifted")
	})
	if err != nil {
		t.Fatalf("drifted job run: %v", err)
	}
	if res.State != RunBlocked || res.BlockedReason == "" {
		t.Fatalf("drifted job run = %s/%s, want BLOCKED with the typed refusal", res.State, res.BlockedReason)
	}
	if f.writesTotal() != 0 {
		t.Fatal("the drifted job must touch no endpoint")
	}
}

// TestAdmissionRefusesScopeOverlap:同 storage 上相等或祖先关系的 scope
// 在准入处 typed 拒绝——源即目标的任务没有意义。
func TestAdmissionRefusesScopeOverlap(t *testing.T) {
	f := newEngineFixture(t)
	store := NewStore(f.db)
	ctx := context.Background()

	overlaps := []struct{ src, dst string }{
		{"data", "data"},
		{"data", "data/sub"},
		{"data/sub", "data"},
	}
	for _, o := range overlaps {
		_, err := store.CreateJob(ctx, "", Spec{
			Source:         EndpointRef{StorageUID: "fs-src", Scope: o.src},
			Destination:    EndpointRef{StorageUID: "fs-src", Scope: o.dst},
			Direction:      DirectionONE_WAY,
			ConflictPolicy: ConflictFAIL,
			DeletePolicy:   DeleteKEEP_REMOTE,
			FilterRevision: 1,
		})
		if err == nil {
			t.Fatalf("overlapping scopes admitted: %q → %q", o.src, o.dst)
		}
	}
	// 不同 storage 的同名 scope 合法(空间边界不同)。
	if _, err := store.CreateJob(ctx, "", Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: "data"},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: "data"},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
	}); err != nil {
		t.Fatalf("cross-storage same scope refused: %v", err)
	}
}
