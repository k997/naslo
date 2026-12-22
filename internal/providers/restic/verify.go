package restic

// 读回验收(architecture.md §8.1:成功以数据读回复核为准,backup
// 完成后的验收是"tag 重读 + 清单重推导 + digest 锚定"三段,全为纯
// 函数,不依赖子进程,N-0568 纯逻辑腿真跑):
//
//  1. tag 重读(SelectSnapshotByTag):按点的确定性 tag 重列快照,
//     恰好一条且 ID 等于回执——0 条 = 恢复点不存在(no-false-
//     completion:引擎安静回执永不自证),>1 条 = 读回歧义,都 typed
//     RESTIC_HISTORY_UNKNOWN 拒绝;
//  2. 清单重推导(DeriveManifest):真实 restic `ls --json` 从快照
//     重根点走树,绝对源会先产出快照根的祖先链("/srv"、根本身)
//     再到作用内容(旧仓 NX-0568 R2 VM 轮暴露的 R1 红缝:纯 root-
//     相对 fixture 把每个真实捕获都拒成 HISTORY_UNKNOWN)。链节点是
//     树结构不是内容:跳过,永不投影;真逃逸(既不在根下也不在
//     祖先线上)fail-closed 整拒,绝不局部跳过;
//  3. digest 锚定(Manifest.Digest):清单按相对路径排序后取规范
//     JSON 的 SHA-256。restic 快照不可变,同一读回永远同 digest——
//     验收当场锚定,一切后续重推导(digest 比对)证明"还是那个点"。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io/fs"
	"regexp"
	"sort"
	"strings"

	"naslo/internal/errs"
)

// Snapshot is one entry of the `restic snapshots --json` read-back (the
// provider fact; recovery-point truth stays the product layer's).
type Snapshot struct {
	ID             string   `json:"id"`
	ShortID        string   `json:"short_id"`
	Time           string   `json:"time"`
	Paths          []string `json:"paths"`
	Tags           []string `json:"tags"`
	Hostname       string   `json:"hostname"`
	Username       string   `json:"username"`
	ProgramVersion string   `json:"program_version"`
}

// LsEntry is one `message_type":"node"` line of `restic ls --json`.
type LsEntry struct {
	Path string `json:"path"`
	Name string `json:"name"`
	Type string `json:"type"`
	Size int64  `json:"size"`
	// Mode carries the complete Go os.FileMode when present. restic omits
	// its numeric JSON value for regular mode=000 files; ParseLsNDJSON then
	// reconstructs it from Permissions.
	Mode        *uint32 `json:"mode"`
	Permissions string  `json:"permissions"`
}

// ParseSnapshotsJSON decodes the snapshot list (a JSON array; restic
// emits "[]" for an empty repository).
func ParseSnapshotsJSON(raw []byte) ([]Snapshot, error) {
	var snaps []Snapshot
	if err := json.Unmarshal(raw, &snaps); err != nil {
		return nil, errs.E(CodeHistoryUnknown,
			"restic snapshots --json output is not a snapshot array", "cause", err.Error())
	}
	return snaps, nil
}

// ParseLsNDJSON collects EVERY node line of the ls NDJSON stream. A
// stream with no node face at all (ls of a nonexistent snapshot dies on
// the engine side, so an all-unparsable stdout must never read back as
// "empty inventory" = "nothing was captured") is a typed refusal.
//
// A line that does not parse is an immediate typed refusal with the same
// word as a truncated capture (naslo-tr3so②): a silently skipped line would
// anchor a strict-subset manifest as verification truth, and every later
// re-read would skip the same bad line and "verify" self-consistently
// against it — exactly the strict-subset-never-counts verdict. Non-node
// lines (status/summary faces) still skip by design.
func ParseLsNDJSON(raw []byte) ([]LsEntry, error) {
	var nodes []LsEntry
	for i, line := range strings.Split(string(raw), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var probe struct {
			MessageType string `json:"message_type"`
		}
		if err := json.Unmarshal([]byte(line), &probe); err != nil {
			return nil, errs.E(CodeHistoryUnknown,
				"restic ls --json line is not parsable JSON; a silently skipped line would anchor a strict-subset inventory",
				"line", fmt.Sprint(i), "cause", err.Error())
		}
		if probe.MessageType != "node" {
			continue
		}
		var e LsEntry
		if err := json.Unmarshal([]byte(line), &e); err != nil {
			return nil, errs.E(CodeHistoryUnknown,
				"restic ls --json node line is not parsable; a silently skipped node would anchor a strict-subset inventory",
				"line", fmt.Sprint(i), "cause", err.Error())
		}
		if e.Mode == nil {
			parsed, err := parseLsPermissions(e.Permissions)
			if err != nil {
				return nil, errs.E(CodeHistoryUnknown,
					"restic ls --json node omitted mode and permissions cannot prove its mode",
					"path", e.Path, "cause", err.Error())
			}
			e.Mode = &parsed
		} else if e.Permissions != "" {
			parsed, err := parseLsPermissions(e.Permissions)
			if err != nil || parsed != *e.Mode {
				cause := "permissions disagree with mode bits"
				if err != nil {
					cause = err.Error()
				}
				return nil, errs.E(CodeHistoryUnknown,
					"restic ls --json node mode and permissions disagree",
					"path", e.Path, "cause", cause)
			}
		}
		if err := validateLsModeType(e); err != nil {
			return nil, errs.E(CodeHistoryUnknown,
				"restic ls --json node type and mode disagree",
				"path", e.Path, "cause", err.Error())
		}
		nodes = append(nodes, e)
	}
	if len(nodes) == 0 {
		return nil, errs.E(CodeHistoryUnknown,
			"restic ls --json produced no node inventory; refusing to read an absent inventory as an empty capture",
			"cause", "no node messages")
	}
	return nodes, nil
}

// parseLsPermissions reverses Go FileMode.String, which restic emits in
// the permissions field. The prefix carries type/special bits and the last
// nine characters carry rwx. For a regular file at 000 the string is exactly
// "----------", proving the numeric mode that JSON omits as zero.
func parseLsPermissions(permissions string) (uint32, error) {
	if len(permissions) < 10 {
		return 0, fmt.Errorf("permissions must contain a mode prefix and nine rwx characters")
	}
	prefix := permissions[:len(permissions)-9]
	rwx := permissions[len(permissions)-9:]
	var mode fs.FileMode
	if prefix == "-" {
		// Regular node, no Go FileMode flags.
	} else {
		const flags = "dalTLDpSugct?"
		seen := make(map[byte]bool, len(prefix))
		for i := 0; i < len(prefix); i++ {
			flag := prefix[i]
			index := strings.IndexByte(flags, flag)
			if index < 0 || seen[flag] {
				return 0, fmt.Errorf("invalid or repeated mode flag %q", flag)
			}
			seen[flag] = true
			mode |= 1 << uint(31-index)
		}
	}
	const rwxFlags = "rwxrwxrwx"
	for i := 0; i < len(rwx); i++ {
		if rwx[i] == rwxFlags[i] {
			mode |= 1 << uint(8-i)
		} else if rwx[i] != '-' {
			return 0, fmt.Errorf("invalid rwx character at offset %d", i)
		}
	}
	if mode&fs.ModeCharDevice != 0 && mode&fs.ModeDevice == 0 {
		return 0, fmt.Errorf("character-device flag requires the device flag")
	}
	return uint32(mode), nil
}

func validateLsModeType(entry LsEntry) error {
	modeType := fs.FileMode(*entry.Mode) & fs.ModeType
	switch entry.Type {
	case "file":
		if modeType != 0 {
			return fmt.Errorf("regular file carries mode type bits %#o", modeType)
		}
	case "dir":
		if modeType != fs.ModeDir {
			return fmt.Errorf("directory carries mode type bits %#o", modeType)
		}
	}
	return nil
}

// tagGrammar is the provider tag vocabulary: the product layer mints
// deterministic point tags ("naslo:point:<uid>"); the provider refuses
// anything looser at this face too (the argv policy is the enforcement
// point, this is the read-back mirror).
var tagGrammar = regexp.MustCompile(`^[A-Za-z0-9._:@+][A-Za-z0-9._:@+-]{0,127}$`)

// SelectSnapshotByTag is the tag re-read leg: exactly one snapshot in
// the read-back carries the point's tag, and it is the receipt's
// snapshot. Absent/ambiguous/id-mismatched read-backs are typed
// RESTIC_HISTORY_UNKNOWN — never a silent pick, never a bare error.
func SelectSnapshotByTag(snaps []Snapshot, tag, wantID string) (Snapshot, error) {
	if !tagGrammar.MatchString(tag) {
		return Snapshot{}, newSchemaErr("the read-back tag is outside the tag grammar", "tag", tag)
	}
	if !hexID.MatchString(wantID) {
		return Snapshot{}, newSchemaErr("the expected snapshot id must be a full 64-hex id", "id", wantID)
	}
	var found []Snapshot
	for _, s := range snaps {
		for _, t := range s.Tags {
			if t == tag {
				found = append(found, s)
				break
			}
		}
	}
	switch len(found) {
	case 0:
		return Snapshot{}, errs.E(CodeHistoryUnknown,
			"no snapshot in the repository read-back carries the point tag; the backup is not proven (no false completion)",
			"tag", tag, "snapshots", fmt.Sprint(len(snaps)))
	case 1:
		if found[0].ID != wantID {
			return Snapshot{}, errs.E(CodeHistoryUnknown,
				"the tagged snapshot read back under a different id than the backup receipt recorded",
				"tag", tag, "receiptId", wantID, "readBackId", found[0].ID)
		}
		return found[0], nil
	default:
		return Snapshot{}, errs.E(CodeHistoryUnknown,
			"more than one snapshot carries the point tag; the read-back is ambiguous",
			"tag", tag, "snapshots", fmt.Sprint(len(found)))
	}
}

// Item is one manifest component projected from the engine inventory.
type Item struct {
	RelativePath string  `json:"relativePath"`
	Type         string  `json:"type"`
	Size         int64   `json:"size"`
	Mode         *uint32 `json:"mode,omitempty"`
}

// Manifest is the read-back evidence manifest for one snapshot of one
// capture root. Items are sorted by RelativePath — the derivation is
// deterministic by construction.
type Manifest struct {
	Root  string `json:"root"`
	Items []Item `json:"items"`
}

// DeriveManifest projects the capture manifest from the engine's own
// inventory (the provider's facts, re-observed — never a re-
// implementation of the snapshot walk).
//
// The ancestor-chain rule (port of the NX-0568 R2 pin):
//   - entry == root            → the root node itself: skip;
//   - root under entry (entry is a proper ancestor of root) → chain
//     node: skip, never projected;
//   - root+"/" prefix → project with the relative path; "."-shaped
//     residuals and any "/../" escape are typed refusals;
//   - anything else → TRUE ESCAPE: the whole derivation is refused
//     fail-closed (the refusal is chain-only, never a general skip).
func DeriveManifest(root string, entries []LsEntry) (Manifest, error) {
	if root == "" {
		return Manifest{}, newSchemaErr("the snapshot records no source path; the manifest cannot be derived")
	}
	root = strings.TrimSuffix(root, "/")
	if root == "" {
		return Manifest{}, newSchemaErr("the snapshot source path is the filesystem root; refusing to derive over the whole tree")
	}
	items := make([]Item, 0, len(entries))
	for _, e := range entries {
		if e.Mode != nil {
			if err := validateLsModeType(e); err != nil {
				return Manifest{}, errs.E(CodeHistoryUnknown,
					"provider inventory node type disagrees with its mode",
					"path", e.Path, "cause", err.Error())
			}
		}
		if e.Path == root {
			continue // the root tree node is not a manifest component
		}
		if !strings.HasPrefix(e.Path, root+"/") {
			if strings.HasPrefix(root, e.Path+"/") {
				continue // an ancestor-of-root chain node
			}
			return Manifest{}, errs.E(CodeHistoryUnknown,
				"provider inventory entry escapes the snapshot root; refusing to project it",
				"root", root, "entry", e.Path)
		}
		rel := e.Path[len(root)+1:]
		if rel == "" || rel == "." {
			continue
		}
		if rel == ".." || strings.HasPrefix(rel, "../") || strings.Contains(rel, "/../") {
			return Manifest{}, errs.E(CodeHistoryUnknown,
				"provider inventory entry escapes the snapshot root; refusing to project it",
				"root", root, "entry", e.Path)
		}
		var mode *uint32
		if e.Mode != nil {
			ordinary := *e.Mode & 0o777
			mode = &ordinary
		}
		items = append(items, Item{RelativePath: rel, Type: e.Type, Size: e.Size, Mode: mode})
	}
	sort.Slice(items, func(i, j int) bool { return items[i].RelativePath < items[j].RelativePath })
	return Manifest{Root: root, Items: items}, nil
}

// Digest anchors the manifest: SHA-256 over the canonical JSON of the
// derivation (struct field order is fixed by the type, items are sorted
// — the same read-back digests identically at acceptance and at every
// later re-derivation; the digest-vs-anchor gate is the caller's).
func (m Manifest) Digest() string {
	canonical, err := json.Marshal(m)
	if err != nil {
		// Unreachable: the manifest is plain data. A marshal failure is a
		// programmer bug, not a world fact — panic, never a forged digest.
		panic(fmt.Sprintf("restic: manifest is not marshalable: %v", err))
	}
	sum := sha256.Sum256(canonical)
	return hex.EncodeToString(sum[:])
}

// VerifyReadback composes the §8.1 acceptance legs over provider facts
// already re-observed (the Repo.Readback method re-observes; this pure
// core is what the N-0568 fixtures drive):
//
//	tag 重读唯一 → 根取自快照记录路径 → 清单重推导(祖先链跳过)→
//	digest 与验收锚点比对。
//
// A digest mismatch is RESTIC_HISTORY_UNKNOWN: the read-back is not
// provably the point the ledger anchored — re-observe, never proceed.
func VerifyReadback(snaps []Snapshot, tag, wantID string, entries []LsEntry, anchorDigest string) (Manifest, error) {
	snap, err := SelectSnapshotByTag(snaps, tag, wantID)
	if err != nil {
		return Manifest{}, err
	}
	if len(snap.Paths) != 1 {
		// One scope, one root — a read-back recording zero or multiple
		// source paths has no single capture root to project against.
		return Manifest{}, newSchemaErr(
			fmt.Sprintf("the snapshot records %d source paths; the manifest derives over exactly one capture root", len(snap.Paths)),
			"snapshotId", snap.ID)
	}
	m, err := DeriveManifest(snap.Paths[0], entries)
	if err != nil {
		return Manifest{}, err
	}
	if m.Digest() != anchorDigest {
		return Manifest{}, errs.E(CodeHistoryUnknown,
			"the re-derived manifest digest disagrees with the acceptance anchor; the read-back is not provably the anchored point",
			"snapshotId", snap.ID,
			"derivedDigest", m.Digest(), "anchorDigest", anchorDigest)
	}
	return m, nil
}
