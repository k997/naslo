package storage

// 身份决策表测试:从旧仓 Nexora internal/domains/storage/identity_test.go
// 逐场景移植(naslo-i7z 验收"决策表原测试移植绿")。每个测试注明对应
// 旧仓场景与契约编号;旧仓的 UNVERIFIABLE 语义在五值词汇下由
// MISSING+Provisional 承载,旧仓 INCARNATION_CONFLICT(世代冲突)属快照/
// 恢复域,已随词汇裁决移除(对应门保留 CLONE/AMBIGUOUS 两支)。
// 纯函数:每个用例构造一份身份/位置证据集,对一份期望描述做判定——
// 零 IO,同输入恒同输出。

import (
	"strings"
	"testing"

	"naslo/internal/errs"
)

func fsEvidence(uuid, device, fstype string) IdentityEvidence {
	return IdentityEvidence{FSUUID: uuid, Device: device, Fstype: fstype}
}

func fsLocation(device, path string) LocationEvidence {
	return LocationEvidence{Device: device, Path: path}
}

func completeEvidence(fss []IdentityEvidence, locs []LocationEvidence) IdentityInput {
	return IdentityInput{
		Expected:  expectedDescriptor(),
		Evidences: fss,
		Locations: locs,
		Coverage:  CoverageComplete,
	}
}

func expectedDescriptor() IdentityEvidence {
	return IdentityEvidence{FSUUID: "uuid-a", Fstype: "ext4"}
}

func baseInput(fss []IdentityEvidence, locs []LocationEvidence) IdentityInput {
	in := completeEvidence(fss, locs)
	in.ExpectedDevice = "8:1"
	in.ExpectedPath = "/"
	return in
}

// 旧仓 TestEvaluateVerifiedSingleMatch(SD-01):强字段唯一匹配 +
// 位置锚定 → VERIFIED;干净判定不携带 reasons;证据摘要 sha256: 形态。
func TestEvaluateVerifiedSingleMatch(t *testing.T) {
	got := EvaluateIdentity(baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/")}))
	if got.Decision != IdentityVerified {
		t.Fatalf("decision = %s (%v), want VERIFIED", got.Decision, got.Reasons)
	}
	if len(got.Reasons) != 0 {
		t.Errorf("clean verdict carries reasons: %v", got.Reasons)
	}
	if !strings.HasPrefix(got.Digest, "sha256:") || len(got.Digest) != len("sha256:")+64 {
		t.Errorf("evidence digest = %q, want the sha256:-prefixed form", got.Digest)
	}
}

// 旧仓 TestEvaluateMergesMultiPathMounts(SD-01):同一文件系统经两条
// 挂载暴露是一个真实对象两个别名视图——VERIFIED,不是克隆信号。
func TestEvaluateMergesMultiPathMounts(t *testing.T) {
	got := EvaluateIdentity(baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/"), fsLocation("8:1", "/")}))
	if got.Decision != IdentityVerified {
		t.Fatalf("decision = %s (%v), want VERIFIED (multi-path is not a clone)", got.Decision, got.Reasons)
	}
}

// 旧仓 TestEvaluateCloneConflict(SD-02 / SC-DATA-003):两条文件系统带
// 同一原生 UUID 落在不同后备设备——两个独立真实对象,CLONE_CONFLICT,
// 永不"取第一个"(Matches 携带全部匹配)。
func TestEvaluateCloneConflict(t *testing.T) {
	got := EvaluateIdentity(baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4"), fsEvidence("uuid-a", "8:17", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/"), fsLocation("8:17", "/")}))
	if got.Decision != IdentityCloneConflict {
		t.Fatalf("decision = %s (%v), want CLONE_CONFLICT", got.Decision, got.Reasons)
	}
	if !containsString(got.Reasons, ReasonMultipleIndependentMatches) {
		t.Errorf("reasons = %v, want %s", got.Reasons, ReasonMultipleIndependentMatches)
	}
	// 歧义/克隆不自动选择:全部匹配都在证据里,没有"选定项"可言。
	if len(got.Matches) != 2 {
		t.Errorf("matches = %v, want both independent matches", got.Matches)
	}
}

// 旧仓 TestEvaluateMergesMultiDeviceBtrfsMembers(NX-0393):多设备文件
// 系统(btrfs 白名单)的成员设备携带同一强身份是成员证据——合并为
// 一个候选;批准位置挂在第二成员上,合并候选必须携带它,否则对象被
// 读成未挂载。
func TestEvaluateMergesMultiDeviceBtrfsMembers(t *testing.T) {
	in := completeEvidence(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "btrfs"), fsEvidence("uuid-a", "8:17", "btrfs")},
		[]LocationEvidence{fsLocation("8:17", "/")})
	in.Expected = IdentityEvidence{FSUUID: "uuid-a", Fstype: "btrfs"}
	in.ExpectedDevice = "8:1"
	in.ExpectedPath = "/"
	got := EvaluateIdentity(in)
	if got.Decision != IdentityVerified {
		t.Fatalf("decision = %s (%v), want VERIFIED (btrfs members are one filesystem)", got.Decision, got.Reasons)
	}
}

// 旧仓 TestEvaluateBtrfsSecondIdentityStaysSeparate(NX-0393):第二设备
// 上的不同原生身份是另一个真实文件系统——合并键在身份,从不在类型;
// 期望对象在自身后备设备上仍 VERIFIED。
func TestEvaluateBtrfsSecondIdentityStaysSeparate(t *testing.T) {
	in := completeEvidence(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "btrfs"), fsEvidence("uuid-b", "8:17", "btrfs")},
		[]LocationEvidence{fsLocation("8:1", "/")})
	in.Expected = IdentityEvidence{FSUUID: "uuid-a", Fstype: "btrfs"}
	in.ExpectedDevice = "8:1"
	in.ExpectedPath = "/"
	got := EvaluateIdentity(in)
	if got.Decision != IdentityVerified {
		t.Fatalf("decision = %s (%v), want VERIFIED", got.Decision, got.Reasons)
	}
}

// 旧仓 TestEvaluateCloneConflictFailClosedOnUnprovenKind(NX-0393):
// 多设备成员资格必须被逐条证明(强字段+白名单类型)。未证明的 fstype
// 无法区分一个多设备文件系统的成员与一个真克隆——不合并,fail closed
// 进 CLONE_CONFLICT。
func TestEvaluateCloneConflictFailClosedOnUnprovenKind(t *testing.T) {
	got := EvaluateIdentity(baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", ""), fsEvidence("uuid-a", "8:17", "")},
		[]LocationEvidence{fsLocation("8:1", "/"), fsLocation("8:17", "/")}))
	if got.Decision != IdentityCloneConflict {
		t.Fatalf("decision = %s (%v), want CLONE_CONFLICT (unproven kind never merges)", got.Decision, got.Reasons)
	}
}

// 旧仓 TestEvaluateHalfScanIsUnverifiable(SD-02 / T3-12):半扫描(拓扑
// 源失败)证明不了唯一性也证明不了缺席——即使有一条匹配候选也不得
// VERIFIED。五值词汇下:MISSING 且 Provisional(缺席未确证,上层刷新
// 证据后重判)。
func TestEvaluateHalfScanIsProvisionalMissing(t *testing.T) {
	in := baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/")})
	in.Coverage = CoveragePartial
	got := EvaluateIdentity(in)
	if got.Decision != IdentityMissing || !got.Provisional {
		t.Fatalf("half scan: decision = %s provisional=%v (%v), want MISSING/provisional", got.Decision, got.Provisional, got.Reasons)
	}
	if !containsString(got.Reasons, ReasonEvidenceIncomplete) {
		t.Errorf("reasons = %v, want %s", got.Reasons, ReasonEvidenceIncomplete)
	}
	// 未知覆盖词汇按最弱档处理(fail closed)。
	in.Coverage = IdentityCoverage("GARBAGE")
	if got := EvaluateIdentity(in); got.Decision != IdentityMissing || !got.Provisional {
		t.Fatalf("unknown coverage: decision = %s provisional=%v, want MISSING/provisional", got.Decision, got.Provisional)
	}
}

// 旧仓 TestEvaluateStaleObservation(SD-18):证据失效永不 VERIFIED。
// 时效性在 naslo 模型中是调用方观察预算(纯函数无时钟);移植为
// "FAILED 覆盖 + 空证据集"与"FAILED 覆盖 + 看似匹配的证据"两支:
// 两者都不得 VERIFIED,缺席都未确证。
func TestEvaluateFailedEvidenceNeverVerifies(t *testing.T) {
	in := baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/")})
	in.Coverage = CoverageFailed
	got := EvaluateIdentity(in)
	if got.Decision != IdentityMissing || !got.Provisional {
		t.Fatalf("failed coverage: decision = %s provisional=%v, want MISSING/provisional", got.Decision, got.Provisional)
	}
	if !containsString(got.Reasons, ReasonEvidenceFailed) {
		t.Errorf("reasons = %v, want %s", got.Reasons, ReasonEvidenceFailed)
	}
}

// 旧仓 TestEvaluateFailedCoverage:挂载表级失败(FAILED)判
// EVIDENCE_FAILED——从不 MISSING(确证)、从不 VERIFIED。
func TestEvaluateFailedCoverage(t *testing.T) {
	in := completeEvidence(nil, nil)
	in.Coverage = CoverageFailed
	got := EvaluateIdentity(in)
	if got.Decision != IdentityMissing || !containsString(got.Reasons, ReasonEvidenceFailed) {
		t.Fatalf("decision = %s (%v), want MISSING/%s", got.Decision, got.Reasons, ReasonEvidenceFailed)
	}
	if got.Provisional == false {
		t.Errorf("a FAILED scan must not read as a proven absence (provisional=true expected)")
	}
}

// 旧仓 TestEvaluateVanishedMountIsMissing(A1 / SC-DATA-001):文件系统
// 还在、挂载消失——期望设备上看不到任何位置:MISSING(保留绑定,
// 等待复现),绝不回退到裸路径。
func TestEvaluateVanishedMountIsMissing(t *testing.T) {
	got := EvaluateIdentity(baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
		// 位置证据挂在另一台后备设备上:期望对象未被挂载。
		[]LocationEvidence{fsLocation("8:2", "/")}))
	if got.Decision != IdentityMissing {
		t.Fatalf("decision = %s (%v), want MISSING", got.Decision, got.Reasons)
	}
	if !containsString(got.Reasons, ReasonLocationUnobserved) {
		t.Errorf("reasons = %v, want %s", got.Reasons, ReasonLocationUnobserved)
	}
}

// 旧仓 TestEvaluateWrongObjectIsChanged(A2 / SC-DATA-002)第一支:期望
// 位置上是另一个文件系统(uuid 不等)——证据完整时:MISSING(确证,
// 期望对象不在),位置上的对象不是它。
func TestEvaluateWrongObjectIsMissing(t *testing.T) {
	got := EvaluateIdentity(baseInput(
		[]IdentityEvidence{fsEvidence("uuid-b", "8:1", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/")}))
	if got.Decision != IdentityMissing {
		t.Fatalf("decision = %s (%v), want MISSING (uuid differs)", got.Decision, got.Reasons)
	}
	if !containsString(got.Reasons, ReasonNoCandidateMatches) {
		t.Errorf("reasons = %v, want %s", got.Reasons, ReasonNoCandidateMatches)
	}
	if got.Provisional {
		t.Errorf("complete coverage with a confirmed mismatch must not be provisional")
	}
}

// 旧仓 TestEvaluateWrongObjectIsChanged(A2)第二支:同一强身份挂在
// 期望设备上,但文件系统内的根位置换了(子卷被换出)——锚定绑定的
// 字段移动:CHANGED,显式重绑,不在判定内自动完成。
func TestEvaluateViewRootMovedIsChanged(t *testing.T) {
	got := EvaluateIdentity(baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/other-root")}))
	if got.Decision != IdentityChanged {
		t.Fatalf("decision = %s (%v), want CHANGED (view root replaced)", got.Decision, got.Reasons)
	}
	if !containsString(got.Reasons, ReasonLocationMoved) {
		t.Errorf("reasons = %v, want %s", got.Reasons, ReasonLocationMoved)
	}
}

// 旧仓 TestEvaluateDeviceRenamedIsChanged(T3-12:重启后设备重命名/换
// 插槽):强身份出现在期望设备集之外——CHANGED,fail closed 显式重绑,
// 绝不静默重挂。
func TestEvaluateDeviceRenamedIsChanged(t *testing.T) {
	got := EvaluateIdentity(baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "259:3", "ext4")},
		[]LocationEvidence{fsLocation("259:3", "/")}))
	if got.Decision != IdentityChanged || !containsString(got.Reasons, ReasonDeviceRenamed) {
		t.Fatalf("decision = %s (%v), want CHANGED/%s", got.Decision, got.Reasons, ReasonDeviceRenamed)
	}
}

// 旧仓 fstype 交叉核对(§5 DATA-017:记录 native UUID/type,双侧都
// 知道时交叉验证):同一强身份、类型字段变了——CHANGED。
func TestEvaluateFstypeMismatchIsChanged(t *testing.T) {
	in := baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "xfs")},
		[]LocationEvidence{fsLocation("8:1", "/")})
	in.Expected.Fstype = "ext4"
	got := EvaluateIdentity(in)
	if got.Decision != IdentityChanged || !containsString(got.Reasons, ReasonFstypeMismatch) {
		t.Fatalf("decision = %s (%v), want CHANGED/%s", got.Decision, got.Reasons, ReasonFstypeMismatch)
	}
}

// 旧仓 TestEvaluateOpenConflictsGate:开放冲突行在观察比对之前拦截
// (一次观察洗不白在册冲突)。旧第三支 INCARNATION_CONFLICT 属世代/
// 恢复域,按词汇裁决移除;克隆与歧义两支移植。
func TestEvaluateOpenConflictsGate(t *testing.T) {
	base := func() IdentityInput {
		return baseInput(
			[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
			[]LocationEvidence{fsLocation("8:1", "/")})
	}
	in := base()
	in.OpenConflicts = []OpenConflict{{NativeIdentity: "uuid-a", Kind: OpenConflictClone}}
	if got := EvaluateIdentity(in); got.Decision != IdentityCloneConflict ||
		!containsString(got.Reasons, ReasonOpenCloneConflict) {
		t.Fatalf("open clone: decision = %s (%v), want CLONE_CONFLICT/%s", got.Decision, got.Reasons, ReasonOpenCloneConflict)
	}
	in = base()
	in.OpenConflicts = []OpenConflict{{NativeIdentity: "uuid-a", Kind: OpenConflictAmbiguous}}
	if got := EvaluateIdentity(in); got.Decision != IdentityAmbiguous ||
		!containsString(got.Reasons, ReasonOpenAmbiguousConflict) {
		t.Fatalf("open ambiguous: decision = %s (%v), want AMBIGUOUS/%s", got.Decision, got.Reasons, ReasonOpenAmbiguousConflict)
	}
	// 冲突行针对别的身份:不拦截。
	in = base()
	in.OpenConflicts = []OpenConflict{{NativeIdentity: "uuid-z", Kind: OpenConflictClone}}
	if got := EvaluateIdentity(in); got.Decision != IdentityVerified {
		t.Fatalf("foreign conflict: decision = %s, want VERIFIED", got.Decision)
	}
}

// 新增(旧仓无强匹配时的 AMBIGUOUS 生成路径):多条候选只有辅助字段
// (wwn/serial/位置)吻合——"多条候选匹配"绝不自动选择:AMBIGUOUS,
// 全部匹配进证据。
func TestEvaluateAuxiliaryMatchesAreAmbiguousNeverPicked(t *testing.T) {
	in := baseInput(
		[]IdentityEvidence{
			{Device: "8:1", WWN: "wwn-1"},
			{Device: "8:17", WWN: "wwn-1"},
		},
		nil)
	in.Expected = IdentityEvidence{FSUUID: "uuid-a", WWN: "wwn-1"}
	got := EvaluateIdentity(in)
	if got.Decision != IdentityAmbiguous {
		t.Fatalf("decision = %s (%v), want AMBIGUOUS", got.Decision, got.Reasons)
	}
	if !containsString(got.Reasons, ReasonAuxiliaryOnlyMatch) {
		t.Errorf("reasons = %v, want %s", got.Reasons, ReasonAuxiliaryOnlyMatch)
	}
	// 不自动选择:两条匹配都在,决策表不产出"选中的候选"。
	if len(got.Matches) != 2 {
		t.Errorf("matches = %v, want both auxiliary matches (never a pick)", got.Matches)
	}
}

// 单条辅助匹配:证明不了同一对象(路径/名称相同不证明身份),也
// 证明不了缺席——MISSING + Provisional,要求刷新强字段证据。
func TestEvaluateSingleAuxiliaryMatchIsProvisional(t *testing.T) {
	in := baseInput(
		[]IdentityEvidence{{Device: "8:1", WWN: "wwn-1"}},
		[]LocationEvidence{fsLocation("8:1", "/")})
	in.Expected = IdentityEvidence{FSUUID: "uuid-a", WWN: "wwn-1"}
	got := EvaluateIdentity(in)
	if got.Decision != IdentityMissing || !got.Provisional {
		t.Fatalf("decision = %s provisional=%v (%v), want MISSING/provisional", got.Decision, got.Provisional, got.Reasons)
	}
	if !containsString(got.Reasons, ReasonAuxiliaryOnlyMatch) {
		t.Errorf("reasons = %v, want %s", got.Reasons, ReasonAuxiliaryOnlyMatch)
	}
}

// 契约钉(naslo-lgec):同一后备设备的多条证据合并为一个候选后,Matches
// 仍索引调用方的输入证据切片(Evidences)——消费方(create/migrate 链)
// 按自己的证据序(与 scan.Judged 一一对应)解析 Matches[0];索引去重后
// 的候选序会让两条证据同设备时错位解析。
func TestEvaluateMatchesIndexInputEvidencesAfterSameDeviceMerge(t *testing.T) {
	in := baseInput(
		[]IdentityEvidence{
			{Device: "8:1", WWN: "wwn-1"},                     // 同设备空强字段在前(下标 0)
			{Device: "8:1", FSUUID: "uuid-a", Fstype: "ext4"}, // 后到的强字段补全该候选(下标 1)
			{Device: "8:17", FSUUID: "uuid-b", Fstype: "ext4"},
		},
		[]LocationEvidence{fsLocation("8:1", "/")})
	got := EvaluateIdentity(in)
	if got.Decision != IdentityVerified {
		t.Fatalf("decision = %s (%v), want VERIFIED", got.Decision, got.Reasons)
	}
	if len(got.Matches) != 1 || got.Matches[0] != 1 {
		t.Fatalf("matches = %v, want [1]: Matches must index the caller's evidence slice, not the deduped candidate list", got.Matches)
	}
}

// 同设备合并下的克隆判定携带同样的输入证据索引:两条独立候选共享强身份
// 时全部匹配交用户,每个索引都能回查到调用方输入证据切片的具体一行。
func TestEvaluateCloneConflictMatchesIndexInputEvidences(t *testing.T) {
	in := baseInput(
		[]IdentityEvidence{
			{Device: "8:1", WWN: "wwn-1"},
			{Device: "8:1", FSUUID: "uuid-a", Fstype: "ext4"},
			{Device: "8:17", FSUUID: "uuid-a", Fstype: "ext4"},
		},
		[]LocationEvidence{fsLocation("8:1", "/"), fsLocation("8:17", "/")})
	got := EvaluateIdentity(in)
	if got.Decision != IdentityCloneConflict {
		t.Fatalf("decision = %s (%v), want CLONE_CONFLICT", got.Decision, got.Reasons)
	}
	if len(got.Matches) != 2 || got.Matches[0] != 1 || got.Matches[1] != 2 {
		t.Fatalf("matches = %v, want [1 2] (input-evidence indexes after the same-device merge)", got.Matches)
	}
}

// 旧仓 TestEvaluateEmptyGraphIsMissing:空证据集(完整覆盖)——
// MISSING,从不 VERIFIED。
func TestEvaluateEmptyEvidenceIsMissing(t *testing.T) {
	got := EvaluateIdentity(baseInput(nil, nil))
	if got.Decision != IdentityMissing {
		t.Fatalf("decision = %s, want MISSING (empty evidence, nothing matches)", got.Decision)
	}
	if got.Provisional {
		t.Errorf("complete coverage with no matching candidate is a proven absence")
	}
}

// 期望侧没有任何强字段:没有可核验的身份——MISSING + Provisional
// (旧仓 STRONG_FIELD_UNAVAILABLE 的期望侧对偶)。
func TestEvaluateExpectedWithoutStrongField(t *testing.T) {
	in := baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/")})
	// 期望侧只剩位置:位置不是身份,强字段全空。
	in.Expected = IdentityEvidence{Device: "8:1"}
	in.ExpectedPath = "/data"
	got := EvaluateIdentity(in)
	if got.Decision != IdentityMissing || !got.Provisional {
		t.Fatalf("decision = %s provisional=%v, want MISSING/provisional", got.Decision, got.Provisional)
	}
	if !containsString(got.Reasons, ReasonExpectedIdentityMissing) {
		t.Errorf("reasons = %v, want %s", got.Reasons, ReasonExpectedIdentityMissing)
	}
}

// 旧仓 TestEvidenceDigestBindsInputs:全等输入同摘要;材料性差异
// (证据集不同)必产生不同摘要。
func TestEvidenceDigestBindsInputs(t *testing.T) {
	in := baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/")})
	a := EvaluateIdentity(in)
	b := EvaluateIdentity(in)
	if a.Digest != b.Digest {
		t.Fatalf("same inputs produced different digests: %s vs %s", a.Digest, b.Digest)
	}
	in.ExpectedDevice = "8:9"
	c := EvaluateIdentity(in)
	if c.Digest == a.Digest {
		t.Fatal("materially different input produced identical digest")
	}
}

// AdmissionVerdict:判定 → 纳管准入的 typed 映射(歧义交用户,不自动
// 选择;provisional 缺席要刷新;确证缺席 NOT_FOUND;CHANGED 走版本
// 冲突语义)。
func TestAdmissionVerdict(t *testing.T) {
	verified := EvaluateIdentity(baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/")}))
	if err := AdmissionVerdict(verified); err != nil {
		t.Fatalf("VERIFIED admission = %v, want nil", err)
	}
	ambiguous := EvaluateIdentity(func() IdentityInput {
		in := baseInput(
			[]IdentityEvidence{{Device: "8:1", WWN: "wwn-1"}, {Device: "8:17", WWN: "wwn-1"}},
			nil)
		in.Expected = IdentityEvidence{FSUUID: "uuid-a", WWN: "wwn-1"}
		return in
	}())
	err := AdmissionVerdict(ambiguous)
	if !errs.Is(err, CodeIdentityAmbiguous) {
		t.Fatalf("AMBIGUOUS admission = %v, want IDENTITY_AMBIGUOUS", err)
	}
	provisional := baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "8:1", "ext4")},
		[]LocationEvidence{fsLocation("8:1", "/")})
	provisional.Coverage = CoverageFailed
	if err := AdmissionVerdict(EvaluateIdentity(provisional)); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("provisional MISSING admission = %v, want OBSERVATION_STALE", err)
	}
	changed := EvaluateIdentity(baseInput(
		[]IdentityEvidence{fsEvidence("uuid-a", "259:3", "ext4")},
		[]LocationEvidence{fsLocation("259:3", "/")}))
	if err := AdmissionVerdict(changed); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("CHANGED admission = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
}

// TestEvaluateOwnFSUUIDCandidateNeverFallsToAuxiliary(naslo-23w8m 调查钉):
// 期望无 FSUUID(仅 WWN 锚定,BindingSpec.validate 允许)+ 候选带自有
// FSUUID(盘此刻载有某文件系统)且 WWN 相符——按移植的决策表(旧仓
// storage-1.md:76「多路合并→克隆判→强字段比对」,naslo-i7z 逐场景移植),
// 带自有强字段的候选不参与辅助匹配:强匹配不可成立 → MISSING 且
// Provisional=false → AdmissionVerdict 答 NOT_FOUND。本钉测固定当前词
// 形:该网格(物理盘在场、绑定仅 WWN、盘带文件系统)是否应折为
// 「缺席未确证」(Provisional MISSING/OBSERVATION_STALE)是产品语义
// 裁决,未裁决前行为不得漂移。
func TestEvaluateOwnFSUUIDCandidateNeverFallsToAuxiliary(t *testing.T) {
	in := completeEvidence(
		[]IdentityEvidence{{Device: "8:1", WWN: "wwn-1", FSUUID: "uuid-foreign", Fstype: "xfs"}},
		[]LocationEvidence{fsLocation("8:1", "/mnt/data")})
	in.Expected = IdentityEvidence{WWN: "wwn-1"} // WWN-only 绑定
	got := EvaluateIdentity(in)
	if got.Decision != IdentityMissing || got.Provisional {
		t.Fatalf("decision = %s provisional=%v, want MISSING non-provisional (the ported decision table)", got.Decision, got.Provisional)
	}
	if err := AdmissionVerdict(got); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("admission verdict = %v, want NOT_FOUND under the current semantics", err)
	}
	// 对照腿:同一世界、候选无自有 FSUUID(裸盘)——辅助匹配命中,
	// 缺席未确证(Provisional MISSING),两个网格的词形差异即本调查
	// 记录的语义问题。
	in2 := completeEvidence(
		[]IdentityEvidence{{Device: "8:1", WWN: "wwn-1"}},
		[]LocationEvidence{fsLocation("8:1", "/mnt/data")})
	in2.Expected = IdentityEvidence{WWN: "wwn-1"}
	got2 := EvaluateIdentity(in2)
	if got2.Decision != IdentityMissing || !got2.Provisional {
		t.Fatalf("bare-disk leg = %s provisional=%v, want provisional MISSING", got2.Decision, got2.Provisional)
	}
	if err := AdmissionVerdict(got2); !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("bare-disk admission = %v, want OBSERVATION_STALE", err)
	}
}
