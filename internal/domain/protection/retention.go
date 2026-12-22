package protection

// retention.go — Backup Task 的保留词汇与 GC 决策数学(naslo-lrj.2,
// architecture.md §8.1"保留期清理先确定具体恢复点集合,执行前重验;
// 失败或取消不能把仍存在的历史记录为已删除")。
//
// 形状与日程同族:只存能解释的词汇。{} = 保留策略关闭(永不形成候选);
// {"keepLast":N}(N>=1)= keep floor——最近 N 个健康恢复点是地板,更早的
// 健康点是清理候选。两条验收钉死在这里(票面:受损点不充数不成为删除
// 候选):
//
//   - 受损(DAMAGED)或已缺失(MISSING/REMOVED)的点不参与地板计数
//     (不充数):地板只由"可证明可恢复"的点构成,坏点顶替好点会让
//     "保 3 份"变成"保 3 份里的 1 份";
//   - 受损点绝不成为删除候选(不成为删除候选):删数据需要"这些历史
//     可删"的证据;受损点的唯一去向是留给用户/lrj.3 的验证流程处置,
//     保留策略永不顺手清掉它。
//
// 决策是纯函数;decided-set 的冻结与 digest 锚定在 service 层
// (DecidedSetDigest),执行前重验冻结集——漂移即拒,绝不扩大重计划。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"sort"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// MaxRetentionJSON bounds the stored retention document.
const MaxRetentionJSON = 256

// Retention is the executable retention vocabulary of a Backup Task.
// KeepLast 0 = retention disabled (no candidate is ever formed).
type Retention struct {
	// KeepLast is the keep floor: the newest N provably-healthy recovery
	// points always stay; older healthy points are GC candidates.
	KeepLast int `json:"keepLast,omitempty"`
}

// ParseRetention decodes and validates a stored retention document. The
// vocabulary is closed (DecodeStrict + the object gate), KeepLast < 0 is a
// refusal; `null` and non-object documents are not explainable words.
func ParseRetention(raw []byte) (Retention, error) {
	if !isObjectDoc(raw) {
		return Retention{}, errs.E(errs.CodeSchemaInvalid,
			"backup retention must be a JSON object ({} or {\"keepLast\":N})")
	}
	var r Retention
	if err := jsonx.DecodeStrict(raw, &r); err != nil {
		return Retention{}, errs.E(errs.CodeSchemaInvalid,
			"backup retention is outside the executable vocabulary ({} or {\"keepLast\":N})",
			"cause", err.Error())
	}
	if r.KeepLast < 0 {
		return Retention{}, errs.E(errs.CodeSchemaInvalid,
			"keepLast must be >= 0 (0 disables retention)", "keepLast", itoa(r.KeepLast))
	}
	return r, nil
}

// Enabled reports whether the retention policy ever forms candidates.
func (r Retention) Enabled() bool { return r.KeepLast >= 1 }

// itoa avoids importing strconv for one error detail.
func itoa(n int) string {
	b, _ := json.Marshal(n)
	return string(b)
}

// DecidedSetDigest anchors a frozen deletion set: SHA-256 over the
// canonical JSON of the ascending-sorted snapshot ids (决策时 digest 锚定
// 删除集,docs/lessons/operations.md §3;语义相等比较,永不比字节序).
// Empty input digests too — an empty decided set is a valid (no-op) set.
func DecidedSetDigest(snapshotIDs []string) (string, error) {
	sorted := sortedCopy(snapshotIDs)
	b, err := jsonx.CanonicalJSON(sorted)
	if err != nil {
		return "", errs.E(errs.CodeInternal, "protection: decided set is not canonicalizable")
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// DecideGCCandidates is the pure retention decision over one task's ledger
// rows: floor = the newest KeepLast eligible points; candidates = eligible
// points older than the floor. Eligible means state ACTIVE AND
// accessibility PRESENT AND integrity HEALTHY — a damaged or missing point
// neither fills the floor nor becomes a candidate (受损点不充数不成为删除
// 候选); removed points are history, not decision material. The decision is
// deterministic: ordering ties break on UID.
func DecideGCCandidates(points []RecoveryPoint, keepLast int) []RecoveryPoint {
	if keepLast < 1 {
		return nil
	}
	eligible := make([]RecoveryPoint, 0, len(points))
	for _, p := range points {
		if p.State == PointStateActive &&
			p.Accessibility == PointAccessibilityPresent &&
			p.Integrity == PointIntegrityHealthy {
			eligible = append(eligible, p)
		}
	}
	// Oldest first; the floor is the TAIL (newest keepLast), candidates the
	// head. CapturedAt is the fixed-width ledger timestamp (字典序=时间序).
	sort.SliceStable(eligible, func(i, j int) bool {
		if eligible[i].CapturedAt != eligible[j].CapturedAt {
			return eligible[i].CapturedAt < eligible[j].CapturedAt
		}
		return eligible[i].UID < eligible[j].UID
	})
	if len(eligible) <= keepLast {
		return nil
	}
	candidates := make([]RecoveryPoint, len(eligible)-keepLast)
	copy(candidates, eligible[:len(eligible)-keepLast])
	return candidates
}

// sortedCopy returns an ascending copy (the frozen set's canonical order).
func sortedCopy(ids []string) []string {
	out := append([]string(nil), ids...)
	sort.Strings(out)
	return out
}

// DecideOrphanCandidates is the pure retention decision over one task's
// unanchored-snapshot registrations (naslo-qyrd6): OPEN rows whose snapshot
// id is NOT in the ledger are cleanup candidates. The ledger is the
// authority: an OPEN row for a snapshot the ledger already anchors is a
// stale settlement (the settle write failed) and must never become a
// deletion candidate — deleting an anchored point would turn a successful
// backup into a lost one.
//
// The decision is independent of KeepLast: an unanchored snapshot is not a
// recovery point (it has no accepted ledger row), so it neither fills the
// floor nor is protected by it. The GC face itself only runs with retention
// enabled (SubmitGC's gate); this function is pure.
func DecideOrphanCandidates(points []RecoveryPoint, orphans []OrphanSnapshot) []OrphanSnapshot {
	anchored := make(map[string]bool, len(points))
	for _, p := range points {
		if p.SnapshotID != "" {
			anchored[p.SnapshotID] = true
		}
	}
	out := make([]OrphanSnapshot, 0, len(orphans))
	for _, o := range orphans {
		if o.State != OrphanSnapshotOpen || anchored[o.SnapshotID] {
			continue
		}
		out = append(out, o)
	}
	// 确定性序(最老优先)先于去重:登记行按 (runKey, snapshotId) 派生,
	// 正常路径不会有重复 id;但引擎若对同一快照 id 给出两个 tag(防御面),
	// 决策集按快照 id 只保留最老那行——重复 id 会同时扭曲 digest 并给
	// 引擎一个重复的 forget 目标。
	sort.SliceStable(out, func(i, j int) bool {
		if out[i].DiscoveredAt != out[j].DiscoveredAt {
			return out[i].DiscoveredAt < out[j].DiscoveredAt
		}
		return out[i].UID < out[j].UID
	})
	deduped := out[:0]
	emitted := make(map[string]bool, len(out))
	for _, o := range out {
		if emitted[o.SnapshotID] {
			continue
		}
		emitted[o.SnapshotID] = true
		deduped = append(deduped, o)
	}
	return deduped
}
