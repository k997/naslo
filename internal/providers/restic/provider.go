package restic

// The provider face: a validated Config opens one repository session
// whose verbs are the §8.1 execution/observation commands, each running
// through an executil command class (argv whitelist, minimal explicit
// environment, per-class timeout, typed kill contract). Receipts are
// parsed from the engine's own JSON output; where the engine has no
// receipt face (forget), the authority is the repository read-back after
// the run — never the engine's quiet stdout (docs/lessons/concurrency.md §3).

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// Config is one restic repository session's resolved facts. Location is
// the repository: an absolute local directory (local backend), a
// `sftp:user@host:/abs/path` location (SFTP backend, composed via
// SFTPSession — the transport rides Options), or an `s3:` location
// (object-storage backend, composed via S3Session). Password crosses ONLY
// as the RESTIC_PASSWORD env value of the class whitelist (never argv);
// the S3 credential pair crosses ONLY as the AWS_ACCESS_KEY_ID/
// AWS_SECRET_ACCESS_KEY env values (S3Session.Env — never argv, never the
// location string). CacheDir is optional; Options carry full `-o
// KEY=VALUE` transports.
type Config struct {
	Location string
	Password string
	CacheDir string
	Options  []string
	// S3 is the object-storage credential seam: REQUIRED for an s3:
	// location (no anonymous repository — a missing seam is a typed
	// refusal before any spawn), FORBIDDEN otherwise. When present, its
	// canonical Location() must equal Config.Location (the argv face and
	// the credential env always describe the same repository).
	S3 *S3Session
}

// Repo is one opened provider session. Construction validates every
// input shape typed; nothing touches the filesystem (the caller owns
// the directory's lifecycle).
type Repo struct {
	cfg Config
}

// New validates the session inputs (fail-closed before any spawn).
func New(cfg Config) (*Repo, error) {
	isS3 := strings.HasPrefix(cfg.Location, "s3:")
	switch {
	case cfg.Location == "":
		return nil, newSchemaErr("a restic repository requires its location (absolute local path, sftp: URI or s3: URI)")
	case strings.HasPrefix(cfg.Location, "-"):
		return nil, newSchemaErr("the repository location must not be flag-shaped", "location", cfg.Location)
	case strings.ContainsRune(cfg.Location, 0):
		return nil, newSchemaErr("the repository location must not contain NUL")
	case len(cfg.Location) > 4096:
		return nil, newSchemaErr("the repository location exceeds the 4096-byte budget")
	case !strings.HasPrefix(cfg.Location, "/") && !strings.HasPrefix(cfg.Location, "sftp:") && !isS3:
		return nil, newSchemaErr("the repository location must be an absolute local path, an sftp: URI or an s3: URI", "location", cfg.Location)
	case cfg.Password == "":
		return nil, newSchemaErr("a restic repository always carries its password (RESTIC_PASSWORD env; no argv face, no anonymous repository)")
	case isS3 && cfg.S3 == nil:
		return nil, newSchemaErr(
			"an s3: repository requires its S3 credential seam (S3Session; restic opens no anonymous repository — the missing credential is a typed refusal, never a degraded run)")
	case !isS3 && cfg.S3 != nil:
		return nil, newSchemaErr(
			"the S3 credential seam is only valid on an s3: location", "location", cfg.Location)
	}
	if strings.ContainsRune(cfg.Password, 0) || strings.ContainsRune(cfg.Password, '\n') {
		return nil, newSchemaErr("the repository password must not contain NUL or newline bytes")
	}
	if cfg.S3 != nil {
		if err := cfg.S3.Validate(); err != nil {
			return nil, err
		}
		// Coherence pin: the location argv face and the credential env
		// face must compose the SAME repository (canonical form, no
		// drift between the two seams).
		if want := cfg.S3.Location(); cfg.Location != want {
			return nil, newSchemaErr(
				"the s3 location must be the credential seam's canonical composition",
				"location", cfg.Location, "canonical", want)
		}
	}
	if cfg.CacheDir != "" {
		if !filepath.IsAbs(cfg.CacheDir) || strings.ContainsRune(cfg.CacheDir, 0) {
			return nil, newSchemaErr("the restic cache dir must be an absolute path", "cacheDir", cfg.CacheDir)
		}
	}
	for _, o := range cfg.Options {
		k, _, ok := strings.Cut(o, "=")
		if !ok || k == "" || strings.HasPrefix(k, "-") || strings.ContainsRune(o, 0) {
			return nil, newSchemaErr("every -o option must be a KEY=VALUE token", "option", o)
		}
	}
	return &Repo{cfg: cfg}, nil
}

// Location returns the session's repository location.
func (r *Repo) Location() string { return r.cfg.Location }

// ExitError is a COMPLETED restic run with a non-zero exit: an observed
// outcome (never a kill, never an unobserved result). The command
// family classifies by exit code and the stderr idiom (restic exit 3 =
// the dual fact; exit 1 = an ordinary observed failure).
type ExitError struct {
	Class  string
	Code   int
	Stderr string
}

func (e *ExitError) Error() string {
	if e.Stderr == "" {
		return fmt.Sprintf("restic %s exited %d", e.Class, e.Code)
	}
	return fmt.Sprintf("restic %s exited %d: %s", e.Class, e.Code, e.Stderr)
}

// AsExitError reports the observed exit facts carried by err.
func AsExitError(err error) (*ExitError, bool) {
	var e *ExitError
	if errors.As(err, &e) {
		return e, true
	}
	return nil, false
}

// run executes one class and folds the executil outcome: a nil-error
// Result with exit 0 passes through; any observed non-zero exit becomes
// the typed *ExitError; a kill/start refusal stays the executil typed
// EXEC_* error (docs/lessons/concurrency.md §3 — executil already
// distinguishes the two, the provider never folds a signal death into a
// fabricated exit).
//
// 传输选项（naslo-1hp VM R2 实机轮发现的红缝）：Config.Options 是会话
// 级传输面（SFTP 走 -o sftp.command=…，sftp.go MaterializeConfig 的物
// 化形态），由本唯一咽喉统一渲染进每条仓库绑定动词 argv 的规范首位
// （[-o KEY=VALUE]… [--cache-dir] --repo …——globalFlags 的 -o 槽是它
// 的验收半环）。会话拥有传输，动词不感知：builder 保持纯函数形状不收
// options 参数，避免每动词重复透传。ClassVersion 仓库无关，ExactArgs
// 形状拒绝 -o，刻意排除。此前的实机红：builder 全族把 options 硬编码
// 为 nil，SFTP 传输从未到达 restic（restic 回落默认 ssh 命令 →
// StrictHostKeyChecking 拒连）——只有真机竖切能钉出的接缝。
func (r *Repo) run(ctx context.Context, class string, args, env []string) (executil.Result, error) {
	if class != ClassVersion && len(r.cfg.Options) > 0 {
		argv := make([]string, 0, 2*len(r.cfg.Options)+len(args))
		for _, o := range r.cfg.Options {
			argv = append(argv, "-o", o)
		}
		args = append(argv, args...)
	}
	res, err := executil.Run(ctx, class, args, env)
	if err != nil {
		return res, err
	}
	if res.ExitCode == 0 {
		return res, nil
	}
	return res, &ExitError{Class: class, Code: res.ExitCode, Stderr: strings.TrimSpace(string(res.Stderr))}
}

// --- verbs ---------------------------------------------------------------

// sessionEnv is the ONLY credential channel: the repository password
// rides the class env whitelist as RESTIC_PASSWORD, and an S3 session's
// access/secret pair rides the whitelisted AWS_ACCESS_KEY_ID/
// AWS_SECRET_ACCESS_KEY keys — never argv. The credentials are
// session-lifetime in-memory residents by registered decision
// (architecture.md §8.1, naslo-2zcw — the SFTP transport credentials
// carry the same registration): sealed at rest, never in argv, logs, or
// error strings; no post-use wipe.
func (r *Repo) sessionEnv() []string {
	env := []string{envPasswordKey + "=" + r.cfg.Password}
	if r.cfg.S3 != nil {
		env = append(env, r.cfg.S3.Env()...)
	}
	return env
}

// Version probes the binary (`restic version`, repository-unbound: no
// password env — the version class whitelists no env keys at all).
func (r *Repo) Version(ctx context.Context) (Version, error) {
	res, err := r.run(ctx, ClassVersion, VersionArgs(), nil)
	if err != nil {
		return Version{}, err
	}
	return ParseVersionOutput(res.Stdout)
}

// LockVersion is the §8.1 qualification leg: probe AND apply the pinned
// major-series lock (PinnedSeries) before any repository-touching verb.
func (r *Repo) LockVersion(ctx context.Context) (Version, error) {
	v, err := r.Version(ctx)
	if err != nil {
		return Version{}, err
	}
	if err := LockSeries(v, PinnedSeries); err != nil {
		return Version{}, err
	}
	return v, nil
}

// RepoConfig is the `restic cat config` document — the repository's
// native identity and on-disk format version (the identity read-back
// the caller binds; "version" crosses as a JSON number).
type RepoConfig struct {
	ID      string `json:"id"`
	Version int    `json:"version"`
}

// InitReceipt is the init receipt: the repository identity and format
// READ BACK from the repository config (the authoritative facts, never
// the init line).
type InitReceipt struct {
	RepositoryID string
	RepoFormat   int
}

// Init initializes a NEW repository. An already-initialized location
// answers errs.CodeAlreadyExists (the existing repository is never
// touched). The receipt's RepositoryID is what the caller binds as the
// approved identity — nothing is auto-approved.
func (r *Repo) Init(ctx context.Context) (InitReceipt, error) {
	_, err := r.run(ctx, ClassInit, InitArgs(r.cfg.Location, r.cfg.CacheDir), r.sessionEnv())
	if err != nil {
		var exit *ExitError
		// The already-initialized refusal has TWO engine wordings, pinned
		// against the real binary (2026-10-06 S3 竖切,naslo-dpt.5): the
		// local/sftp backends answer "config file already exists", the s3
		// backend takes the create-key route and answers "repository
		// master key and config already initialized". Both are the SAME
		// typed fact: an initialized repository is there and is never
		// touched (后端行为差异真二进制钉死,原则 9 — one wording only
		// was the S3 red seam the protocol vertical exposed).
		if errors.As(err, &exit) && exit.Code == 1 &&
			(strings.Contains(exit.Stderr, "already exists") ||
				strings.Contains(exit.Stderr, "already initialized")) {
			return InitReceipt{}, errs.E(errs.CodeAlreadyExists,
				"restic init refused: the location already holds an initialized repository",
				"location", r.cfg.Location)
		}
		return InitReceipt{}, err
	}
	// Authoritative read-back: the config's id + format version.
	cfg, err := r.Config(ctx)
	if err != nil {
		return InitReceipt{}, fmt.Errorf("restic init ran but the repository config is unreadable: %w", err)
	}
	return InitReceipt{RepositoryID: cfg.ID, RepoFormat: cfg.Version}, nil
}

// Config reads the repository's native config document.
func (r *Repo) Config(ctx context.Context) (RepoConfig, error) {
	res, err := r.run(ctx, ClassCatConfig, CatConfigArgs(r.cfg.Location, r.cfg.CacheDir), r.sessionEnv())
	if err != nil {
		return RepoConfig{}, err
	}
	var cfg RepoConfig
	if err := json.Unmarshal(res.Stdout, &cfg); err != nil {
		return RepoConfig{}, fmt.Errorf("restic: decode repository config: %w", err)
	}
	if cfg.ID == "" {
		return RepoConfig{}, errs.E(CodeHistoryUnknown, "restic repository config carries no id")
	}
	return cfg, nil
}

// BackupReceipt is the `backup --json` summary receipt (the engine's
// own recorded facts; SnapshotID is mandatory — an absent snapshot id is
// a FAILED capture, never an invented one).
type BackupReceipt struct {
	SnapshotID          string `json:"snapshot_id"`
	FilesNew            int64  `json:"files_new"`
	FilesChanged        int64  `json:"files_changed"`
	FilesUnmodified     int64  `json:"files_unmodified"`
	TotalFilesProcessed int64  `json:"total_files_processed"`
	TotalBytesProcessed int64  `json:"total_bytes_processed"`
	DataAdded           int64  `json:"data_added"`
	BackupStart         string `json:"backup_start"`
	BackupEnd           string `json:"backup_end"`
	Snapshots           []struct {
		ID      string `json:"id"`
		ShortID string `json:"short_id"`
	} `json:"snapshots"`
}

// SnapshotIDResolved folds the two encodings the engine has used for
// the new snapshot id (the 0.19 summary's top-level snapshot_id, and
// the snapshots[] array newer builds grew): exactly one non-empty id,
// consistently. Two disagreeing sources are a typed refusal, never a
// pick.
func (b BackupReceipt) SnapshotIDResolved() (string, error) {
	id := b.SnapshotID
	for _, s := range b.Snapshots {
		if s.ID == "" {
			continue
		}
		if id != "" && id != s.ID {
			return "", errs.E(CodeHistoryUnknown,
				"the backup summary records two conflicting snapshot ids; the receipt is not self-consistent",
				"snapshot_id", id, "snapshots.id", s.ID)
		}
		id = s.ID
	}
	if id == "" {
		return "", errs.E(CodeHistoryUnknown,
			"restic backup produced no snapshot id; no snapshot fact is invented")
	}
	if !hexID.MatchString(id) {
		return "", errs.E(CodeHistoryUnknown,
			"the backup summary snapshot id is not a full 64-hex id", "id", id)
	}
	return id, nil
}

// ParseBackupSummary extracts the LAST summary line of the backup NDJSON
// stream (parseNDJSONMessage posture: the summary is terminal).
func ParseBackupSummary(stdout []byte) (BackupReceipt, error) {
	var last BackupReceipt
	found := false
	for _, line := range strings.Split(string(stdout), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var probe struct {
			MessageType string `json:"message_type"`
		}
		if err := json.Unmarshal([]byte(line), &probe); err != nil {
			continue
		}
		if probe.MessageType != "summary" {
			continue
		}
		var r BackupReceipt
		if err := json.Unmarshal([]byte(line), &r); err != nil {
			return BackupReceipt{}, errs.E(CodeHistoryUnknown,
				"restic backup summary line is unparsable", "cause", err.Error())
		}
		last = r
		found = true
	}
	if !found {
		return BackupReceipt{}, errs.E(CodeHistoryUnknown,
			"restic backup produced no summary receipt; the capture is unproven")
	}
	return last, nil
}

// Backup runs one tagged backup of an absolute source and returns the
// receipt. The dual fact is surfaced, never folded (architecture.md
// §8.1 失败项不能默默漏过): restic exit 3 means "snapshot created,
// some source data unreadable" — the receipt is VALID and the returned
// error wraps ErrSourceErrors; the caller records both facts.
func (r *Repo) Backup(ctx context.Context, source string, tags []string) (BackupReceipt, error) {
	if !strings.HasPrefix(source, "/") || strings.HasPrefix(source, "-") {
		return BackupReceipt{}, newSchemaErr("the backup source must be an absolute path", "source", source)
	}
	for _, t := range tags {
		if !tagGrammar.MatchString(t) {
			return BackupReceipt{}, newSchemaErr("backup tags must match the tag grammar", "tag", t)
		}
	}
	res, err := r.run(ctx, ClassBackup, BackupArgs(r.cfg.Location, r.cfg.CacheDir, tags, source), r.sessionEnv())
	if err != nil {
		var exit *ExitError
		if errors.As(err, &exit) && exit.Code == 3 {
			// The documented "completed with source read errors" exit.
			receipt, perr := ParseBackupSummary(res.Stdout)
			if perr == nil {
				if _, idErr := receipt.SnapshotIDResolved(); idErr == nil {
					return receipt, fmt.Errorf("%w: restic exited 3: %s", ErrSourceErrors, exit.Stderr)
				}
			}
		}
		return BackupReceipt{}, err
	}
	receipt, err := ParseBackupSummary(res.Stdout)
	if err != nil {
		return BackupReceipt{}, err
	}
	if _, err := receipt.SnapshotIDResolved(); err != nil {
		return BackupReceipt{}, err
	}
	return receipt, nil
}

// ErrSourceErrors is the dual-fact sentinel of the exit-3 backup (the
// typed code is RESTIC_SOURCE_ERRORS; errors.Is on this sentinel is the
// call-site face).
var ErrSourceErrors = fmt.Errorf("restic: backup completed with source read errors (exit 3)")

// Snapshots lists the repository's snapshots, optionally tag-filtered.
func (r *Repo) Snapshots(ctx context.Context, tags []string) ([]Snapshot, error) {
	for _, t := range tags {
		if !tagGrammar.MatchString(t) {
			return nil, newSchemaErr("snapshot tags must match the tag grammar", "tag", t)
		}
	}
	res, err := r.run(ctx, ClassSnapshots, SnapshotsArgs(r.cfg.Location, r.cfg.CacheDir, tags), r.sessionEnv())
	if err != nil {
		return nil, err
	}
	if err := refuseIfTruncated(res, "snapshots"); err != nil {
		return nil, err
	}
	return ParseSnapshotsJSON(res.Stdout)
}

// refuseIfTruncated turns a bounded-capture overflow into the typed
// read-back refusal: a strict-subset capture is not a manifest (2026-10-05
// 审查裁决)。清单/枚举喂验收锚与保留决策——截断的清单被解析后会被
// digest 并锚定为验证真理,此后每次同截断重读都"自洽地"通过;严格子集
// 永不作数。
func refuseIfTruncated(res executil.Result, face string) error {
	if !res.Truncated {
		return nil
	}
	return errs.E(CodeHistoryUnknown,
		"the "+face+" capture hit the stdout budget: the output is a strict subset and must never anchor verification or retention decisions")
}

// Ls inventories one snapshot (full 64-hex id — prefixes are refused).
// A truncated capture is typed-refused, never parsed: a strict-subset
// manifest would be digested and anchored as verification truth, and every
// later read-back of the same truncation would "verify" against it
// (2026-10-05 审查裁决;清单是验收锚,截断即读回验收不成立)。
func (r *Repo) Ls(ctx context.Context, snapshotID string) ([]LsEntry, error) {
	if !hexID.MatchString(snapshotID) {
		return nil, newSchemaErr("the snapshot id must be a full 64-hex id", "id", snapshotID)
	}
	res, err := r.run(ctx, ClassLs, LsArgs(r.cfg.Location, r.cfg.CacheDir, snapshotID), r.sessionEnv())
	if err != nil {
		return nil, err
	}
	if err := refuseIfTruncated(res, "ls"); err != nil {
		return nil, err
	}
	return ParseLsNDJSON(res.Stdout)
}

// RestoreReceipt is the restore summary (the engine's recorded restore
// totals; the file-level proof is the caller's re-read of the target).
type RestoreReceipt struct {
	FilesRestored int64 `json:"files_restored"`
	TotalFiles    int64 `json:"total_files"`
	BytesRestored int64 `json:"bytes_restored"`
	TotalBytes    int64 `json:"total_bytes"`
}

// Restore runs one `restore <full-id> --target <abs> [--include <path>]… --json`.
// The target is the caller's pre-verified ISOLATED directory (the
// provider has no in-place restore face — 恢复默认隔离).
func (r *Repo) Restore(ctx context.Context, snapshotID, target string, include []string) (RestoreReceipt, error) {
	if !hexID.MatchString(snapshotID) {
		return RestoreReceipt{}, newSchemaErr("the snapshot id must be a full 64-hex id", "id", snapshotID)
	}
	if !strings.HasPrefix(target, "/") || strings.HasPrefix(target, "-") {
		return RestoreReceipt{}, newSchemaErr("the restore target must be an absolute path", "target", target)
	}
	for _, in := range include {
		if in == "" || strings.HasPrefix(in, "-") || strings.ContainsRune(in, 0) || !strings.HasPrefix(in, "/") {
			return RestoreReceipt{}, newSchemaErr("restore include paths must be absolute snapshot paths", "include", in)
		}
	}
	res, err := r.run(ctx, ClassRestore, RestoreArgs(r.cfg.Location, r.cfg.CacheDir, snapshotID, target, include), r.sessionEnv())
	if err != nil {
		return RestoreReceipt{}, err
	}
	var receipt RestoreReceipt
	if err := parseSummaryLine(res.Stdout, "restore", &receipt); err != nil {
		return RestoreReceipt{}, err
	}
	return receipt, nil
}

// Dump starts one restic dump whose stdout is the selected file's raw bytes
// or a selected directory's tar archive. The stream remains untrusted until
// the caller drains it and Wait observes exit 0.
func (r *Repo) Dump(ctx context.Context, snapshotID, name string) (*executil.Stream, error) {
	if !hexID.MatchString(snapshotID) {
		return nil, newSchemaErr("the snapshot id must be a full 64-hex id", "id", snapshotID)
	}
	if !filepath.IsAbs(name) || strings.HasPrefix(name, "-") || strings.ContainsRune(name, 0) || len(name) > 4096 {
		return nil, newSchemaErr("the dump path must be a non-empty absolute path within the 4096-byte budget", "path", name)
	}
	args := DumpArgs(r.cfg.Location, r.cfg.CacheDir, snapshotID, filepath.Clean(name))
	if len(r.cfg.Options) > 0 {
		argv := make([]string, 0, 2*len(r.cfg.Options)+len(args))
		for _, o := range r.cfg.Options {
			argv = append(argv, "-o", o)
		}
		args = append(argv, args...)
	}
	return executil.Start(ctx, ClassDump, args, r.sessionEnv())
}

// parseSummaryLine extracts the last summary line of an NDJSON stream.
func parseSummaryLine(stdout []byte, verb string, v any) error {
	found := false
	for _, line := range strings.Split(string(stdout), "\n") {
		line = strings.TrimSpace(line)
		if line == "" {
			continue
		}
		var probe struct {
			MessageType string `json:"message_type"`
		}
		if err := json.Unmarshal([]byte(line), &probe); err != nil {
			continue
		}
		if probe.MessageType != "summary" {
			continue
		}
		if err := json.Unmarshal([]byte(line), v); err != nil {
			return errs.E(CodeHistoryUnknown,
				fmt.Sprintf("restic %s summary line is unparsable", verb), "cause", err.Error())
		}
		found = true
	}
	if !found {
		return errs.E(CodeHistoryUnknown,
			fmt.Sprintf("restic %s produced no summary receipt", verb))
	}
	return nil
}

// ForgetReceipt is the OBSERVED removal fact: requested − remaining
// after the run. restic's forget emits no receipt document; the
// post-run snapshot list is the authority (docs/lessons/concurrency.md
// §3: "删了什么"以事后重列为准). StillPresent surfaces a partial
// application — never folded into success.
type ForgetReceipt struct {
	Requested    []string `json:"requested"`
	Removed      []string `json:"removed"`
	StillPresent []string `json:"stillPresent,omitempty"`
}

// Forget removes EXACTLY the approved full snapshot ids — the typed
// face deliberately has NO policy flag (no --keep-*, no --prune
// coupling: a retention policy can never be smuggled into one command).
// NOT cancel-safe: a killed forget answers EXEC_UNCERTAIN (re-observe,
// never blind-retry).
func (r *Repo) Forget(ctx context.Context, ids []string) (ForgetReceipt, error) {
	if len(ids) == 0 {
		return ForgetReceipt{}, newSchemaErr(
			"restic forget refuses an empty selection: removals are driven by an approved candidate set, never a policy flag")
	}
	for _, id := range ids {
		if !hexID.MatchString(id) {
			return ForgetReceipt{}, newSchemaErr("forget ids must be full 64-hex snapshot ids", "id", id)
		}
	}
	if _, err := r.run(ctx, ClassForget, ForgetArgs(r.cfg.Location, r.cfg.CacheDir, ids), r.sessionEnv()); err != nil {
		return ForgetReceipt{}, err
	}
	remaining, err := r.Snapshots(ctx, nil)
	if err != nil {
		return ForgetReceipt{}, fmt.Errorf("restic forget ran but the post-run snapshot list is unreadable; the removed set is unproven: %w", err)
	}
	have := make(map[string]bool, len(remaining))
	for _, s := range remaining {
		have[s.ID] = true
	}
	receipt := ForgetReceipt{Requested: append([]string(nil), ids...)}
	for _, id := range ids {
		if have[id] {
			receipt.StillPresent = append(receipt.StillPresent, id)
		} else {
			receipt.Removed = append(receipt.Removed, id)
		}
	}
	return receipt, nil
}

// PruneReceipt reports only whether the prune command completed
// successfully. It does not assert repository health: restic prune has
// no JSON receipt, and exit 0 does not prove repository completeness or
// consistency. Health evidence comes independently from Check (§8.1).
type PruneReceipt struct {
	CommandSucceeded bool          `json:"command_succeeded"`
	Duration         time.Duration `json:"duration"`
}

// Prune rewrites repository packs. NOT cancel-safe: an interrupted
// prune needs index-rebuild recovery — the EXEC_UNCERTAIN typed kill
// stops the caller from touching the repository further.
func (r *Repo) Prune(ctx context.Context) (PruneReceipt, error) {
	start := time.Now()
	if _, err := r.run(ctx, ClassPrune, PruneArgs(r.cfg.Location, r.cfg.CacheDir), r.sessionEnv()); err != nil {
		return PruneReceipt{}, err
	}
	return PruneReceipt{CommandSucceeded: true, Duration: time.Since(start)}, nil
}

// CheckReceipt is the `check --json` summary: structural/data integrity
// only. It proves nothing about restore drills or key availability
// (§8.1 验证独立) — the caller keeps the facts separate.
//
// BrokenPacks is the ids of the packs `restic repair packs` can remove —
// REAL bytes pin it as a JSON ARRAY OF HEX IDS, not a count (2026-10-30
// /tmp drill, naslo-q7vq: a byte-flipped pack answers
// "broken_packs":["fec056ae…"]; the pre-fix *int64 guess failed to
// unmarshal the damaged shape entirely). restic emits null on healthy
// runs → nil here; a deleted pack is NOT listed (broken_packs stays null
// there — num_errors carries that damage).
type CheckReceipt struct {
	NumErrors          int64    `json:"num_errors"`
	BrokenPacks        []string `json:"broken_packs"`
	SuggestRepairIndex bool     `json:"suggest_repair_index"`
	SuggestPrune       bool     `json:"suggest_prune"`
}

// Check runs the repository structural/data check.
//
// The receipt is the FINDINGS, not the exit code: on a corrupted
// repository restic answers a NON-ZERO exit AND still emits the `summary`
// line on stdout with num_errors/broken_packs populated — pinned against
// the real binary (2026-10-30 /tmp drill, naslo-q7vq, restic 0.19.1:
// byte-flipped pack payload with --read-data → exit 1, num_errors=1,
// broken_packs=[id]; deleted pack → exit 1, num_errors=2,
// broken_packs=null; even a missing config file → exit 10 with a
// num_errors=1 summary; verbatim captures in testdata/). Folding that
// observed outcome into a bare *ExitError would strand the caller on
// "check failed" and make the structured unhealthy word (NumErrors>0 →
// the caller's typed refusal) unreachable. So an observed non-zero exit
// is re-parsed: a receipt carrying errors or an index-repair suggestion
// is returned as the finding (err nil) — the caller's NumErrors gate,
// never an error string, is the "repository is not healthy" word. A
// summary-less run or one whose summary claims clean keeps the
// *ExitError: a failed run never fabricates health.
func (r *Repo) Check(ctx context.Context, readData bool) (CheckReceipt, error) {
	res, err := r.run(ctx, ClassCheck, CheckArgs(r.cfg.Location, r.cfg.CacheDir, readData), r.sessionEnv())
	if err != nil {
		var exit *ExitError
		if !errors.As(err, &exit) {
			return CheckReceipt{}, err // kill/start refusal: no observed run output to parse
		}
		// Observed non-zero exit: restic still writes the JSON summary for
		// every check failure shape (实机钉死 above) — the unhealthy receipt
		// must reach the caller's structured gate.
		var receipt CheckReceipt
		if perr := parseSummaryLine(res.Stdout, "check", &receipt); perr != nil {
			return CheckReceipt{}, err // no parsable summary: the observed exit is the only evidence
		}
		if receipt.NumErrors == 0 && !receipt.SuggestRepairIndex {
			return CheckReceipt{}, err // a failed run that claims clean proves nothing: the exit stays the word
		}
		return receipt, nil
	}
	var receipt CheckReceipt
	if err := parseSummaryLine(res.Stdout, "check", &receipt); err != nil {
		return CheckReceipt{}, err
	}
	return receipt, nil
}

// Readback re-observes the repository through the §8.1 acceptance legs:
// tag re-list (the engine's own filtered read-back), the snapshot's
// inventory, and the manifest derivation, then gates the derived digest
// against the acceptance anchor. anchorDigest is the digest the caller
// anchored at capture acceptance (the ledger's, from the first
// derivation of the same facts).
func (r *Repo) Readback(ctx context.Context, tag, wantID, anchorDigest string) (Manifest, error) {
	snaps, err := r.Snapshots(ctx, []string{tag})
	if err != nil {
		return Manifest{}, err
	}
	snap, err := SelectSnapshotByTag(snaps, tag, wantID)
	if err != nil {
		return Manifest{}, err
	}
	entries, err := r.Ls(ctx, snap.ID)
	if err != nil {
		return Manifest{}, err
	}
	return VerifyReadback(snaps, tag, wantID, entries, anchorDigest)
}
