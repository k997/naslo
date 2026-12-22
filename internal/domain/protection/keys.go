package protection

// keys.go — runKey 确定性幂等与恢复点标识派生(naslo-lrj.2)。
//
// runKey 是一次备份运行的确定性身份:scheduled 运行为
// "<taskUID>@<slot>",manual 运行为 "<taskUID>@manual-<hex>"。确定性
// 的意义在崩溃恢复(docs/lessons/operations.md §4 adopt-or-resume):
// 同一 slot 无论被准入多少次(重放/另一进程/重启后),runKey 相同 →
// 恢复点 tag 相同 → 引擎侧产物可以用同一个 tag 读回裁决——adopt 的
// 判定材料只有"外部读回"和"本地台账"两个,不需要进程内记忆。
//
// pointUID 由 runKey 单向派生(sha256,截取 24 hex):账本行与运行
// 一一对应,且恢复点 tag("naslo:point:<pointUID>")落在 restic tag
// 语法内。派生是纯函数:同 runKey 永远同 pointUID 同 tag。

import (
	"crypto/sha256"
	"encoding/hex"

	"naslo/internal/ids"
)

// Task UID shape: ids.NewUID("bkt-") = prefix + 22 base64 chars = 26.
const (
	taskUIDPrefix     = "bkt-"
	taskUIDLength     = 26
	pointUIDPrefix    = "bpt-"
	pointUIDHexChars  = 24
	pointUIDLength    = pointUIDPrefixLen + pointUIDHexChars
	pointUIDPrefixLen = 4
)

// pointUIDDerivationDomain pins the derivation input: changing it would
// detach historical ledger rows from their engine artifacts — it is part
// of the on-disk contract, never renamed casually.
const pointUIDDerivationDomain = "naslo:recovery-point:v1:"

// NewTaskUID mints a fresh Backup Task uid.
func NewTaskUID() string { return ids.NewUID(taskUIDPrefix) }

// NewManualRunKey mints the runKey of one manual run: unique per call
// (manual runs are not slot-bound; replay-convergence is the scheduled
// slots' discipline, not theirs).
func NewManualRunKey(taskUID string) string {
	return taskUID + "@manual-" + ids.NewHex(8)
}

// RunKeyForSlot derives the deterministic runKey of one scheduled slot.
func RunKeyForSlot(taskUID, slot string) string {
	return taskUID + "@" + slot
}

// PointUIDFor derives the recovery point uid from a runKey (pure).
func PointUIDFor(runKey string) string {
	sum := sha256.Sum256([]byte(pointUIDDerivationDomain + runKey))
	return pointUIDPrefix + hex.EncodeToString(sum[:])[:pointUIDHexChars]
}

// TagFor renders the restic tag of one recovery point — the engine-side
// name the adopt/resume tree re-reads.
func TagFor(pointUID string) string {
	return "naslo:point:" + pointUID
}

// taskUIDWellFormed reports whether uid matches the bkt- shape.
func taskUIDWellFormed(uid string) bool {
	if len(uid) != taskUIDLength || uid[:len(taskUIDPrefix)] != taskUIDPrefix {
		return false
	}
	for i := len(taskUIDPrefix); i < len(uid); i++ {
		c := uid[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

// pointUIDWellFormed reports whether uid matches the bpt-+24hex shape.
func pointUIDWellFormed(uid string) bool {
	if len(uid) != pointUIDLength || uid[:pointUIDPrefixLen] != pointUIDPrefix {
		return false
	}
	for i := pointUIDPrefixLen; i < len(uid); i++ {
		c := uid[i]
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f') {
			return false
		}
	}
	return true
}
