package container

// The internal-ID → external-name derivation (naslo-6xx.1). The name of a
// compose project in the engine's namespace is PURE ADDRESSING, never
// identity: it rides one argv word of every compose class (argv.go pins the
// shape), so it must be total (every internal ID yields a legal name),
// deterministic (the same ID always re-derives — re-drives, observations
// and the parked ledger see ONE project), and injective in practice.
//
// Copying the internal ID verbatim was rejected (the old repo's N-0543-1
// argument, 搬运 here): internal identifiers carry uppercase, ':' and '_'
// runs that the engine's project grammar (lowercase alphanumeric with
// single-separator runs) refuses at the client before any state is touched
// — a non-legal name makes every leg structurally unreachable. Hash
// derivation needs no vocabulary tightening on the ID mint and is stable
// under any ID alphabet.

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

const (
	// NamePrefix is the fixed external-name prefix: every naslo-managed
	// compose project is visibly namespaced ("nas-" + 16 lowercase hex).
	NamePrefix = "nas-"

	// hashDomainTag pins the hash INPUT (验收:哈希输入钉死). The derivation
	// is versioned ("v1") and the internal ID rides the tag behind an
	// explicit newline separator, so no other domain string can forge a
	// collision by concatenation, and a future policy change is a new tag,
	// never a silent re-derivation of existing deployments.
	hashDomainTag = "naslo:container:v1\n"

	// nameHashHexLen is 8 bytes of the SHA-256 digest in lowercase hex:
	// 64 bits of namespace headroom for app-scale cardinality. Full-digest
	// collisions are unreachable at NAS scale long before 2^32 projects.
	nameHashHexLen = 16
)

// ProjectName derives the deterministic external compose project name of
// one internal application ID. It is total (every string yields a legal
// name: the result always matches ProjectNamePattern) and pure: the same
// appID re-derives the same name across processes, restarts and re-drives.
//
// Algorithm (pinned): sha256("naslo:container:v1\n" + appID), lowercase
// hex, first 16 hex characters, prefixed with "nas-".
func ProjectName(appID string) string {
	sum := sha256.Sum256([]byte(hashDomainTag + appID))
	return NamePrefix + hex.EncodeToString(sum[:])[:nameHashHexLen]
}

// ProjectNamePattern is the externally observable shape of every derived
// name — the argv whitelist (argv.go projectArg) accepts project values
// against exactly this pattern, so the ONLY way a project name reaches the
// spawn is by riding this derivation.
var ProjectNamePattern = regexp.MustCompile(`^nas-[0-9a-f]{16}$`)

// RecordedProjectNamePattern is the engine-pinned compose project-name
// grammar (observe.go 的锚 label 同一词法:引擎在项目创建时强制,小写
// 字母数字开头,[a-z0-9_-] 组成,≤255 字节). A taken-over imported
// instance's ORIGINAL project name (naslo-q8s4p) is a second legal
// addressing word: the argv whitelist admits both shapes, but the value
// source stays pinned — a recorded name only ever rides the registry
// record (Spec.ProjectOverride), never the call surface.
var RecordedProjectNamePattern = regexp.MustCompile(`^[a-z0-9][a-z0-9_-]{0,254}$`)

// IsProjectName reports whether s is exactly one derived project name.
func IsProjectName(s string) bool { return ProjectNamePattern.MatchString(s) }

// IsRecordedProjectName reports whether s rides the engine's project-name
// grammar (the shape a discovery/import-verified original project name has).
func IsRecordedProjectName(s string) bool { return RecordedProjectNamePattern.MatchString(s) }

// IsAddressingProjectName reports whether s is a legal engine addressing
// word at all: one derived name, or one recorded original project name.
// The argv whitelist compiles against exactly this two-shape alternation.
func IsAddressingProjectName(s string) bool {
	return IsProjectName(s) || IsRecordedProjectName(s)
}

// validAppID is the input-side guard of the derivation: non-empty, NUL-free
// (NUL can never cross argv at all), and bounded so an unbounded ID cannot
// grow the hash input without limit. The alphabet is deliberately unrestricted
// — the hash makes every legal ID name addressable.
func validAppID(appID string) bool {
	return appID != "" && !strings.ContainsRune(appID, 0) && len(appID) <= 256
}
