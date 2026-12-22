//go:build linux

package files

// Operation-backed archive creation. The request is authorized before root
// resolution, its expanded member list is frozen in a private spool directory,
// and execution reads only that manifest through the anchored datapath.

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/operation"
	"naslo/internal/platform/faccess"
	"naslo/internal/sqlite"
)

const (
	KindArchiveCreate = "files.archive.create"

	ArchiveFormatZip   = "zip"
	ArchiveFormatTarGz = "tar.gz"

	ArchiveModeDownload = "download"
	ArchiveModeSave     = "save"

	MaxArchiveInputBytes  int64 = 8 << 30
	MaxArchiveOutputBytes int64 = 8 << 30
	MaxArchiveFileBytes   int64 = 4 << 30
	MaxArchiveMembers           = 65536
	MaxArchiveDepth             = 64
	MaxArchiveDuration          = 30 * time.Minute
	MaxArchiveSpoolBytes  int64 = 16 << 30
	ArchiveRetention            = 24 * time.Hour
	ArchiveIdleRetention        = 30 * time.Minute
)

// ArchiveItem carries the path and the object-token identity already
// verified by the HTTP surface. Tokens are observations; authorization is
// still checked here at submission and again at execution.
type ArchiveItem struct {
	Path  string `json:"path"`
	Dev   int64  `json:"dev"`
	Ino   int64  `json:"ino"`
	IsDir bool   `json:"isDir"`
}

type ArchiveOutput struct {
	Mode   string `json:"mode"`
	RootID string `json:"rootId,omitempty"`
	Path   string `json:"path,omitempty"`
}

type ArchiveRequest struct {
	Principal      string        `json:"principal"`
	RootID         string        `json:"rootId"`
	Items          []ArchiveItem `json:"items"`
	Format         string        `json:"format"`
	Output         ArchiveOutput `json:"output"`
	IdempotencyKey string        `json:"idempotencyKey,omitempty"`
}

type ArchiveConfig struct {
	Roots      RootResolver
	Authorizer Authorizer
	SpoolRoot  string
	Changed    ArchiveChangePublisher
}

type ArchiveChangePublisher interface{ PublishFileChanged(rootID, dirRel string) }

type archiveParams struct {
	UID         string        `json:"uid"`
	Principal   string        `json:"principal"`
	RootID      string        `json:"rootId"`
	Format      string        `json:"format"`
	Output      ArchiveOutput `json:"output"`
	RequestHash string        `json:"requestHash"`
}

type archiveMember struct {
	Path     string       `json:"path"`
	Name     string       `json:"name"`
	IsDir    bool         `json:"isDir,omitempty"`
	Identity FileIdentity `json:"identity"`
}

type archiveManifest struct {
	Version      int             `json:"version"`
	Expired      bool            `json:"expired,omitempty"`
	UID          string          `json:"uid"`
	Principal    string          `json:"principal"`
	RootID       string          `json:"rootId"`
	RootDev      int64           `json:"rootDev"`
	RootIno      int64           `json:"rootIno"`
	Format       string          `json:"format"`
	Output       ArchiveOutput   `json:"output"`
	RequestHash  string          `json:"requestHash"`
	CreatedAt    time.Time       `json:"createdAt"`
	InputBytes   int64           `json:"inputBytes"`
	ReserveBytes int64           `json:"reserveBytes"`
	Members      []archiveMember `json:"members"`
}

type ArchiveResult struct {
	UID         string `json:"uid"`
	Format      string `json:"format"`
	Size        int64  `json:"size"`
	SHA256      string `json:"sha256"`
	ETag        string `json:"etag"`
	MemberCount int    `json:"memberCount"`
	OutputMode  string `json:"outputMode"`
	SavedPath   string `json:"savedPath,omitempty"`
}

// ArchiveSnapshot is progress for an in-flight operation or a verified,
// session-authorized immutable download handle.
type ArchiveSnapshot struct {
	UID         string
	OperationID string
	State       string
	Done        int64
	Total       int64
	Size        int64
	ETag        string
	Format      string
	OutputMode  string
	SavedPath   string
	Reader      io.ReaderAt
	Close       func() error
}

type ArchiveService struct {
	db        *sqlite.DB
	roots     RootResolver
	authorize Authorizer
	spoolRoot string
	changed   ArchiveChangePublisher

	mu         sync.Mutex
	runner     *operation.Runner
	active     int
	principals map[string]int
	readers    map[string]int
	observed   map[string]observedArchive
}

func NewArchiveService(db *sqlite.DB, cfg ArchiveConfig) (*ArchiveService, error) {
	if db == nil || cfg.Roots == nil || cfg.Authorizer == nil {
		return nil, errs.E(errs.CodeInternal, "files: archive requires a database, root resolver and authorizer")
	}
	if cfg.SpoolRoot == "" || !filepath.IsAbs(cfg.SpoolRoot) {
		return nil, errs.E(errs.CodeInternal, "files: archive spool root must be absolute")
	}
	if err := ensureSpoolOutsideStorage(context.Background(), cfg.Roots, cfg.SpoolRoot); err != nil {
		return nil, err
	}
	if err := os.MkdirAll(cfg.SpoolRoot, 0o700); err != nil {
		return nil, fmt.Errorf("files: create archive spool root: %w", err)
	}
	info, err := os.Lstat(cfg.SpoolRoot)
	if err != nil {
		return nil, fmt.Errorf("files: observe archive spool root: %w", err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 || info.Mode().Perm()&0o077 != 0 {
		return nil, errs.E(errs.CodeDependencyBlocked,
			"files: archive spool root must be a real directory with owner-only access")
	}
	return &ArchiveService{db: db, roots: cfg.Roots, authorize: cfg.Authorizer, changed: cfg.Changed,
		spoolRoot: filepath.Clean(cfg.SpoolRoot), principals: make(map[string]int), readers: make(map[string]int),
		observed: make(map[string]observedArchive)}, nil
}

func (s *ArchiveService) RegisterKinds(r *operation.Runner) error {
	if r == nil {
		return errs.E(errs.CodeInternal, "files: archive operation runner is required")
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runner != nil {
		if s.runner == r {
			return nil
		}
		return errs.E(errs.CodeInternal, "files: archive service is already registered on another runner")
	}
	r.Register(KindArchiveCreate, operation.RecoveryResume, s.handle)
	s.runner = r
	return nil
}

// Submit freezes the expanded source manifest before queueing the operation.
// Every explicit path is authorized before the root resolver or filesystem is
// consulted, so denied callers get no path-existence signal.
func (s *ArchiveService) Submit(ctx context.Context, req ArchiveRequest) (operation.Operation, string, error) {
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	if runner == nil {
		return operation.Operation{}, "", errs.E(errs.CodeInternal, "files: archive service is not registered")
	}
	if err := validateArchiveRequest(&req); err != nil {
		return operation.Operation{}, "", err
	}
	for _, item := range req.Items {
		if err := s.authorize.Authorize(ctx, req.Principal, "files.read", req.RootID, item.Path); err != nil {
			return operation.Operation{}, "", err
		}
	}
	if req.Output.Mode == ArchiveModeSave {
		if err := s.authorize.Authorize(ctx, req.Principal, "files.write", req.Output.RootID, req.Output.Path); err != nil {
			return operation.Operation{}, "", err
		}
	}
	if err := ensureSpoolOutsideStorage(ctx, s.roots, s.spoolRoot); err != nil {
		return operation.Operation{}, "", err
	}
	rawReq, err := json.Marshal(req)
	if err != nil {
		return operation.Operation{}, "", fmt.Errorf("files: encode archive request: %w", err)
	}
	requestDigest := sha256.Sum256(rawReq)
	requestHash := hex.EncodeToString(requestDigest[:])
	uid := ids.NewUID("arc-")
	if req.IdempotencyKey != "" {
		keyDigest := sha256.Sum256([]byte(req.Principal + "\x00" + req.IdempotencyKey))
		uid = "arc-" + hex.EncodeToString(keyDigest[:16])
		if existing, found, err := s.existingSubmission(ctx, uid, requestHash); err != nil {
			return operation.Operation{}, uid, err
		} else if found {
			return existing, uid, nil
		}
	}
	if err := s.PruneExpired(ctx); err != nil {
		return operation.Operation{}, "", err
	}

	manifest, err := s.freeze(ctx, req)
	if err != nil {
		return operation.Operation{}, "", err
	}
	manifest.Version = 1
	manifest.UID, manifest.Principal, manifest.RootID = uid, req.Principal, req.RootID
	manifest.Format, manifest.Output = req.Format, req.Output
	manifest.RequestHash = requestHash
	manifest.CreatedAt = time.Now().UTC()
	manifest.ReserveBytes = reserveEstimate(manifest.InputBytes, len(manifest.Members))
	s.mu.Lock()
	if err := s.checkSpoolBudget(ctx, uid, manifest.ReserveBytes); err != nil {
		s.mu.Unlock()
		return operation.Operation{}, "", err
	}
	if err := s.writeManifest(uid, manifest); err != nil {
		s.mu.Unlock()
		return operation.Operation{}, "", err
	}
	s.mu.Unlock()
	params := archiveParams{UID: uid, Principal: req.Principal, RootID: req.RootID,
		Format: req.Format, Output: req.Output, RequestHash: hex.EncodeToString(requestDigest[:])}
	encoded, err := json.Marshal(params)
	if err != nil {
		return operation.Operation{}, "", fmt.Errorf("files: encode archive operation: %w", err)
	}
	op, err := runner.Submit(ctx, operation.New{Kind: KindArchiveCreate,
		Target: "files.archive/" + uid, Domains: []string{"files.archive/" + uid},
		Params: encoded, IdempotencyKey: req.IdempotencyKey, Subject: req.Principal})
	if err != nil {
		return operation.Operation{}, "", err
	}
	if err := s.writeOperationID(uid, op.ID); err != nil {
		store := operation.NewStore(s.db)
		if current, getErr := store.Get(context.WithoutCancel(ctx), op.ID); getErr == nil {
			_, _, _ = store.InterruptFrom(context.WithoutCancel(ctx), op.ID, current.State, "archive operation id receipt could not be persisted")
		}
		return operation.Operation{}, uid, errs.E(errs.CodeOperationUncertain, "files: archive operation was accepted but its private operation receipt is not durable")
	}
	return op, uid, nil
}

func ensureSpoolOutsideStorage(ctx context.Context, roots RootResolver, spoolRoot string) error {
	paths, err := roots.RootPaths(ctx)
	if err != nil {
		return fmt.Errorf("files: verify archive spool boundary: %w", err)
	}
	spool, err := filepath.Abs(spoolRoot)
	if err != nil {
		return fmt.Errorf("files: resolve archive spool path: %w", err)
	}
	for rootID, rootPath := range paths {
		root, err := filepath.Abs(rootPath)
		if err != nil {
			return fmt.Errorf("files: resolve Storage root %s: %w", rootID, err)
		}
		rel, err := filepath.Rel(filepath.Clean(root), filepath.Clean(spool))
		if err != nil {
			return err
		}
		if rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return errs.E(errs.CodeDependencyBlocked, "files: archive spool must be outside every user Storage root")
		}
	}
	return nil
}

func (s *ArchiveService) existingSubmission(ctx context.Context, uid, requestHash string) (operation.Operation, bool, error) {
	manifest, err := readArchiveManifest(filepath.Join(s.archiveDir(uid), "manifest.json"))
	if errors.Is(err, os.ErrNotExist) {
		return operation.Operation{}, false, nil
	}
	if err != nil {
		return operation.Operation{}, false, errs.E(errs.CodeOperationUncertain, "files: prior archive submission has incomplete evidence")
	}
	if manifest.RequestHash != requestHash {
		return operation.Operation{}, false, errs.E(errs.CodeIdempotencyKeyReused, "files: archive idempotency key was already used for a different request")
	}
	opID, err := s.readOperationID(uid)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			// naslo-cnth:manifest 已定局但 operation receipt 尚未落盘——首写者
			// 「manifest 发布后、receipt 写回前」的窗口被并发同值重放观察到。
			// 按缺席前进:writeManifest 收敛腿 + store 事务内幂等查找 +
			// writeOperationID 同值收敛会把同一 op 连同 receipt 汇合(崩溃窗口
			// 残留的 manifest-无-receipt 目录也经同一链修复)。receipt 可疑/
			// 不可读(非 ErrNotExist 的 typed 拒绝)仍按 UNCERTAIN 上抛,不
			// fail-open。
			return operation.Operation{}, false, nil
		}
		return operation.Operation{}, false, errs.E(errs.CodeOperationUncertain, "files: prior archive operation has no durable operation receipt")
	}
	op, err := operation.NewStore(s.db).Get(ctx, opID)
	if err != nil {
		return operation.Operation{}, false, err
	}
	return op, true, nil
}

func validateArchiveRequest(req *ArchiveRequest) error {
	if req.Principal == "" || req.RootID == "" || len(req.Items) == 0 {
		return errs.E(errs.CodeSchemaInvalid, "files: archive requires a principal, source root and at least one item")
	}
	if len(req.Items) > MaxArchiveMembers {
		return errs.E(errs.CodePayloadTooLarge, "files: too many archive selections")
	}
	if req.Format != ArchiveFormatZip && req.Format != ArchiveFormatTarGz {
		return errs.E(errs.CodeSchemaInvalid, "files: archive format must be zip or tar.gz", "field", "format")
	}
	if req.Output.Mode != ArchiveModeDownload && req.Output.Mode != ArchiveModeSave {
		return errs.E(errs.CodeSchemaInvalid, "files: archive output mode must be download or save", "field", "output.mode")
	}
	if req.Output.Mode == ArchiveModeDownload && (req.Output.RootID != "" || req.Output.Path != "") {
		return errs.E(errs.CodeSchemaInvalid, "files: download output has no destination", "field", "output")
	}
	if req.Output.Mode == ArchiveModeSave {
		if req.Output.RootID == "" || req.Output.Path == "" {
			return errs.E(errs.CodeSchemaInvalid, "files: saved archive requires a destination root and path", "field", "output")
		}
		p, err := NormalizeRelPath(req.Output.Path)
		if err != nil {
			return err
		}
		req.Output.Path = p
	}
	seen := make(map[string]bool, len(req.Items))
	for i := range req.Items {
		p, err := NormalizeRelPath(req.Items[i].Path)
		if err != nil {
			return fmt.Errorf("files: archive item: %w", err)
		}
		req.Items[i].Path = p
		if req.Items[i].Dev <= 0 || req.Items[i].Ino <= 0 {
			return errs.E(errs.CodeSchemaInvalid, "files: archive item requires a verified object token", "field", "items")
		}
		if seen[p] {
			return errs.E(errs.CodeSchemaInvalid, "files: archive selections must be unique", "path", p)
		}
		seen[p] = true
	}
	return nil
}

func (s *ArchiveService) freeze(ctx context.Context, req ArchiveRequest) (archiveManifest, error) {
	root, release, err := openStorageRoot(ctx, s.roots, req.RootID)
	if err != nil {
		return archiveManifest{}, err
	}
	defer release()
	selection := make([]archiveSelection, 0, len(req.Items))
	for _, item := range req.Items {
		info, present, err := root.Stat(item.Path)
		if err != nil {
			return archiveManifest{}, err
		}
		if !present {
			return archiveManifest{}, errs.E(errs.CodeNotFound, "files: archive source does not exist", "path", item.Path)
		}
		if info.IsSymlink || info.Identity.Dev != item.Dev || info.Identity.Ino != item.Ino || info.IsDir != item.IsDir {
			return archiveManifest{}, errs.E(errs.CodeVersionConflict, "files: archive selection no longer matches its object token", "path", item.Path)
		}
		if !info.IsDir && info.Mode&unix.S_IFMT != unix.S_IFREG {
			return archiveManifest{}, errs.E(errs.CodeUnsupported, "files: archive accepts only regular files and directories", "path", item.Path)
		}
		if !info.IsDir && info.Nlink != 1 {
			return archiveManifest{}, errs.E(errs.CodeUnsupported, "files: hard-linked source files cannot be archived", "path", item.Path)
		}
		selection = append(selection, archiveSelection{path: item.Path, dir: info.IsDir})
	}
	selection = compactSelections(selection)
	base := archiveBase(selection)
	m := archiveManifest{Version: 1, RootDev: root.Identity().Dev, RootIno: root.Identity().Ino}
	seenNames := make(map[string]bool)
	for _, selected := range selection {
		if err := s.scanSelected(ctx, root, req, selected.path, base, &m, seenNames); err != nil {
			return archiveManifest{}, err
		}
	}
	if req.Output.Mode == ArchiveModeSave {
		if req.Output.RootID == req.RootID {
			for _, selected := range selection {
				if req.Output.Path == selected.path || selected.dir && strings.HasPrefix(req.Output.Path, selected.path+"/") {
					return archiveManifest{}, errs.E(errs.CodeSchemaInvalid, "files: archive destination cannot be inside its input tree")
				}
			}
		}
		dest, closeDest, err := openStorageRoot(ctx, s.roots, req.Output.RootID)
		if err != nil {
			return archiveManifest{}, err
		}
		defer closeDest()
		if archiveDestinationInsideInput(root, dest, selection, req.Output.Path) {
			return archiveManifest{}, errs.E(errs.CodeSchemaInvalid, "files: archive destination cannot be inside its input tree")
		}
		if _, present, err := dest.Stat(req.Output.Path); err != nil && !errs.Is(err, errs.CodeNotFound) {
			return archiveManifest{}, err
		} else if present {
			return archiveManifest{}, errs.E(errs.CodeVersionConflict, "files: archive destination already exists")
		}
		parent := path.Dir(req.Output.Path)
		if parent == "." {
			parent = ""
		}
		parentInfo, present, err := dest.Stat(parent)
		if err != nil {
			return archiveManifest{}, err
		}
		if !present || !parentInfo.IsDir {
			return archiveManifest{}, errs.E(errs.CodeNotFound, "files: archive destination parent is not a directory")
		}
	}
	sort.Slice(m.Members, func(i, j int) bool { return m.Members[i].Name < m.Members[j].Name })
	return m, nil
}

func archiveDestinationInsideInput(source, dest *Root, selection []archiveSelection, outputPath string) bool {
	destAbs, err := filepath.Abs(filepath.Join(dest.Path(), filepath.FromSlash(outputPath)))
	if err != nil {
		return true
	}
	for _, selected := range selection {
		sourceAbs, err := filepath.Abs(filepath.Join(source.Path(), filepath.FromSlash(selected.path)))
		if err != nil {
			return true
		}
		if !selected.dir {
			if filepath.Clean(sourceAbs) == filepath.Clean(destAbs) {
				return true
			}
			continue
		}
		rel, err := filepath.Rel(filepath.Clean(sourceAbs), filepath.Clean(destAbs))
		if err != nil || rel == "." || rel != ".." && !strings.HasPrefix(rel, ".."+string(os.PathSeparator)) {
			return true
		}
	}
	return false
}

type archiveSelection struct {
	path string
	dir  bool
}

func compactSelections(in []archiveSelection) []archiveSelection {
	sort.Slice(in, func(i, j int) bool {
		di, dj := strings.Count(in[i].path, "/"), strings.Count(in[j].path, "/")
		if di != dj {
			return di < dj
		}
		return in[i].path < in[j].path
	})
	out := make([]archiveSelection, 0, len(in))
	for _, item := range in {
		covered := false
		for _, prior := range out {
			if prior.dir && strings.HasPrefix(item.path, prior.path+"/") {
				covered = true
				break
			}
		}
		if !covered {
			out = append(out, item)
		}
	}
	return out
}

func archiveBase(items []archiveSelection) string {
	if len(items) == 1 {
		// 顶层对象(path.Dir = ".")归一为 "":base="." 会让成员名计算把
		// 前导点当 base 剥掉(".bashrc"→"bashrc");与多选分支的 "."→nil
		// 归一同义(naslo-m3c6t)。
		if d := path.Dir(items[0].path); d != "." {
			return d
		}
		return ""
	}
	common := strings.Split(path.Dir(items[0].path), "/")
	if common[0] == "." {
		common = nil
	}
	for _, it := range items[1:] {
		parts := strings.Split(path.Dir(it.path), "/")
		if len(parts) == 1 && parts[0] == "." {
			parts = nil
		}
		n := len(common)
		if len(parts) < n {
			n = len(parts)
		}
		i := 0
		for i < n && common[i] == parts[i] {
			i++
		}
		common = common[:i]
	}
	return strings.Join(common, "/")
}

func (s *ArchiveService) scanSelected(ctx context.Context, root *Root, req ArchiveRequest, rel, base string, m *archiveManifest, names map[string]bool) error {
	if err := s.authorize.Authorize(ctx, req.Principal, "files.read", req.RootID, rel); err != nil {
		return err
	}
	info, present, err := root.Stat(rel)
	if err != nil {
		return err
	}
	if !present {
		return errs.E(errs.CodeNotFound, "files: archive member disappeared during scan", "path", rel)
	}
	if info.IsSymlink {
		return errs.E(errs.CodeUnsupported, "files: symlink members cannot be archived", "path", rel)
	}
	if !info.IsDir && info.Mode&unix.S_IFMT != unix.S_IFREG {
		return errs.E(errs.CodeUnsupported, "files: archive accepts only regular files and directories", "path", rel)
	}
	if !info.IsDir && info.Nlink != 1 {
		return errs.E(errs.CodeUnsupported, "files: hard-linked source files cannot be archived", "path", rel)
	}
	name := rel
	if base != "" {
		name = strings.TrimPrefix(strings.TrimPrefix(rel, base), "/")
	}
	if name == "" || strings.HasPrefix(name, "/") || strings.Contains(name, "../") || strings.Contains(name, "\\") || driveLetterAbsolute(name) {
		return errs.E(errs.CodeSchemaInvalid, "files: unsafe archive member name", "path", rel)
	}
	depth := strings.Count(name, "/") + 1
	if depth > MaxArchiveDepth {
		return errs.E(errs.CodePayloadTooLarge, "files: archive member exceeds depth limit", "path", rel)
	}
	if names[name] {
		return errs.E(errs.CodeSchemaInvalid, "files: archive member names collide", "name", name)
	}
	if len(m.Members) >= MaxArchiveMembers {
		return errs.E(errs.CodePayloadTooLarge, "files: archive exceeds member limit")
	}
	names[name] = true
	member := archiveMember{Path: rel, Name: name, IsDir: info.IsDir, Identity: info.Identity}
	m.Members = append(m.Members, member)
	if !info.IsDir {
		if info.Size < 0 || info.Size > MaxArchiveFileBytes {
			return errs.E(errs.CodePayloadTooLarge, "files: archive member exceeds file-size limit", "path", rel)
		}
		if m.InputBytes > MaxArchiveInputBytes-info.Size {
			return errs.E(errs.CodePayloadTooLarge, "files: archive exceeds input-size limit")
		}
		m.InputBytes += info.Size
		return nil
	}
	for after := ""; ; {
		page, _, err := root.ListDir(rel, after, 500)
		if err != nil {
			return err
		}
		for _, entry := range page.Entries {
			child := rel + "/" + entry.Name
			if err := s.scanSelected(ctx, root, req, child, base, m, names); err != nil {
				return err
			}
		}
		if page.Complete {
			break
		}
		if page.NextAfter == "" {
			return errs.E(errs.CodeDependencyBlocked, "files: archive directory scan made no progress")
		}
		after = page.NextAfter
	}
	return nil
}

func reserveEstimate(input int64, members int) int64 {
	// ZIP/TAR framing and compressor state are bounded per member. Reserve the
	// uncompressed input plus conservative framing headroom, capped by the
	// actual-output ceiling enforced by the counted writer.
	extra := int64(members) * (32 << 10)
	if input > MaxArchiveOutputBytes-extra {
		return MaxArchiveOutputBytes
	}
	return input + extra
}

func (s *ArchiveService) checkSpoolBudget(ctx context.Context, uid string, reserve int64) error {
	entries, err := os.ReadDir(s.spoolRoot)
	if err != nil {
		return fmt.Errorf("files: inspect archive spool usage: %w", err)
	}
	var used int64
	for _, ent := range entries {
		if ent.Name() == uid {
			continue
		}
		p := filepath.Join(s.spoolRoot, ent.Name())
		fi, err := os.Lstat(p)
		if err != nil {
			return fmt.Errorf("files: observe archive spool entry: %w", err)
		}
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 {
			return errs.E(errs.CodeDependencyBlocked, "files: unexpected object in archive spool root")
		}
		archivePath := filepath.Join(p, "archive")
		if afi, err := os.Lstat(archivePath); err == nil {
			if !afi.Mode().IsRegular() {
				return errs.E(errs.CodeDependencyBlocked, "files: unsafe archive spool object")
			}
			used += afi.Size()
		} else if !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("files: observe archive spool object: %w", err)
		} else {
			manifest, err := readArchiveManifest(filepath.Join(p, "manifest.json"))
			if err != nil {
				return fmt.Errorf("files: observe reserved archive spool: %w", err)
			}
			used += manifest.ReserveBytes
		}
		if used > MaxArchiveSpoolBytes {
			return errs.E(errs.CodePayloadTooLarge, "files: archive spool capacity is exhausted")
		}
	}
	if reserve < 0 || used > MaxArchiveSpoolBytes-reserve {
		return errs.E(errs.CodePayloadTooLarge, "files: archive spool capacity is exhausted")
	}
	var stat unix.Statfs_t
	if err := unix.Statfs(s.spoolRoot, &stat); err != nil {
		return fmt.Errorf("files: inspect archive spool free space: %w", err)
	}
	available := int64(stat.Bavail) * int64(stat.Bsize)
	if reserve > available {
		return errs.E(errs.CodePayloadTooLarge, "files: insufficient free space for the archive spool")
	}
	return ctx.Err()
}

func (s *ArchiveService) archiveDir(uid string) string { return filepath.Join(s.spoolRoot, uid) }

// convergeExistingManifest 是 writeManifest 两条对撞腿(Mkdir 撞既有目录、
// 原子发布撞既有最终名)共用的同值收敛判定(naslo-cnth):重读最终名——与
// 本次冻结 requestHash 同值则收敛为既有结果;异值是 typed 幂等键冲突;
// 不可读(含 0 字节/残缺)是 typed UNCERTAIN 要求观察,永不 fail-open。
func convergeExistingManifest(dir string, m archiveManifest) error {
	old, rerr := readArchiveManifest(filepath.Join(dir, "manifest.json"))
	if rerr != nil {
		return errs.E(errs.CodeOperationUncertain, "files: archive manifest exists incompletely; observation is required")
	}
	if old.RequestHash != m.RequestHash {
		return errs.E(errs.CodeIdempotencyKeyReused, "files: archive idempotency key is bound to different frozen inputs")
	}
	return nil
}

// naslo-cnth:manifest 与收据同款发布形状——唯一暂存名写全量并 fsync 后经
// writeArchiveJSONExclusive(renameat2 RENAME_NOREPLACE)原子发布。修前
// O_EXCL 直建最终名再写内容:Submit 持 s.mu 只互斥了写者,无锁读者
// (existingSubmission 的幂等重放读、每个 Submit 的 PruneExpired 清点扫描)
// 可在窗口内读到 0 字节/残缺 manifest,合法并发同值重放被误拒
// OPERATION_UNCERTAIN 而非收敛(8p6e 修前同族形状,修前红实录见提交信息)。
// 原子发布后最终名只会缺席或完整:重放读腿在窗口内只见 ENOENT,照常前进,
// 在 s.mu 闸后经既有收敛腿与首写者汇合。发布撞 EEXIST(同 uid 只派生自同一
// principal+idempotency key,合法并发写者必同值)按同值收敛判定处理,
// 异值/不可读 typed 冲突,不裸返、不重试、不等待。
func (s *ArchiveService) writeManifest(uid string, m archiveManifest) error {
	dir := s.archiveDir(uid)
	if err := os.Mkdir(dir, 0o700); err != nil {
		if !errors.Is(err, os.ErrExist) {
			return fmt.Errorf("files: create archive operation directory: %w", err)
		}
		fi, serr := os.Lstat(dir)
		if serr != nil || !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm()&0o077 != 0 {
			return errs.E(errs.CodeDependencyBlocked, "files: existing archive operation directory is unsafe")
		}
		return convergeExistingManifest(dir, m)
	}
	if err := writeArchiveJSONExclusive(filepath.Join(dir, "manifest.json"), m); err != nil {
		if errors.Is(err, os.ErrExist) {
			return convergeExistingManifest(dir, m)
		}
		_ = os.Remove(dir)
		return fmt.Errorf("files: publish archive manifest: %w", err)
	}
	if err := syncArchiveDir(dir); err != nil {
		return err
	}
	if err := syncArchiveDir(s.spoolRoot); err != nil {
		return err
	}
	return nil
}

func readArchiveManifest(file string) (archiveManifest, error) {
	fi, err := os.Lstat(file)
	if err != nil {
		return archiveManifest{}, err
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
		return archiveManifest{}, errs.E(errs.CodeDependencyBlocked, "files: unsafe archive manifest")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return archiveManifest{}, err
	}
	var m archiveManifest
	if err := json.Unmarshal(b, &m); err != nil {
		return archiveManifest{}, fmt.Errorf("files: decode frozen archive manifest: %w", err)
	}
	if m.Version != 1 || m.UID == "" || m.Principal == "" || m.RootID == "" || m.RequestHash == "" ||
		(m.Format != ArchiveFormatZip && m.Format != ArchiveFormatTarGz) || m.ReserveBytes < 0 || m.InputBytes < 0 {
		return archiveManifest{}, errs.E(errs.CodeDependencyBlocked, "files: frozen archive manifest has an invalid shape")
	}
	if m.Expired {
		if len(m.Members) != 0 || m.ReserveBytes != 0 || m.InputBytes != 0 {
			return archiveManifest{}, errs.E(errs.CodeDependencyBlocked, "files: expired archive tombstone retains payload metadata")
		}
	} else if len(m.Members) == 0 {
		return archiveManifest{}, errs.E(errs.CodeDependencyBlocked, "files: frozen archive manifest has no members")
	}
	return m, nil
}

func validArchiveUID(uid string) bool {
	if !strings.HasPrefix(uid, "arc-") || len(uid) < 20 || len(uid) > 40 {
		return false
	}
	for _, c := range uid[4:] {
		if !(c >= 'a' && c <= 'z' || c >= 'A' && c <= 'Z' || c >= '0' && c <= '9' || c == '-' || c == '_') {
			return false
		}
	}
	return true
}

func (s *ArchiveService) writeOperationID(uid, opID string) error {
	// naslo-z0kr(合并裁决):Submit 与 claim loop 提交后立即派发的 handle
	// 并发写同一收据,必须收敛为「第二个调用者看到第一个调用者的持久
	// 收据」,绝不把同值撞名误判成 UNCERTAIN。原实现的整函数 receiptMu
	// 串行化与 integrate 栈(8p6e 原子发布/i3wz EEXIST 收敛)的结构性
	// 钉测冲突:发布边界停住第一个写者时,同实例第二个写者必须不等待
	// 地独立发布并收敛(archive_settle_test.go 两条钉测),阻塞互斥锁
	// 在该形状下死锁(修前红:TestArchiveOperationReceiptWriteRaceConverges
	// 超时,handle 腿停在 receiptMu.Lock)。终态改为由发布原子性承载同
	// 一安全性质:唯一暂存名+fsync+renameat2(RENAME_NOREPLACE) 原子发布
	// 使最终名只会缺席或完整(不 torn),首读同值腿让后到者直接看到先
	// 到者的持久收据,发布撞 EEXIST 由重读核实腿同值收敛——并发同值
	// 收据写者全部收敛成功且最终名恰一份(64 并发钉测
	// TestArchiveOperationIDReceiptConcurrentSameIDIsIdempotent)。
	if !validArchiveUID(uid) || opID == "" {
		return errs.E(errs.CodeSchemaInvalid, "files: invalid archive operation receipt")
	}
	if oldID, err := s.readOperationID(uid); err == nil {
		if oldID != opID {
			return errs.E(errs.CodeOperationUncertain, "files: archive operation receipt conflicts")
		}
		if err := syncArchiveDir(s.archiveDir(uid)); err != nil {
			return err
		}
		observed, err := s.readOperationID(uid)
		if err != nil || observed != opID {
			return errs.E(errs.CodeOperationUncertain, "files: archive operation receipt could not be observed after sync")
		}
		return nil
	} else if !errors.Is(err, os.ErrNotExist) {
		return err
	}
	file := filepath.Join(s.archiveDir(uid), "operation.json")
	if err := writeArchiveJSONExclusive(file, struct {
		ID string `json:"id"`
	}{opID}); err != nil {
		// naslo-i3wz:Submit 的 operation receipt 落盘与 claim loop 提交后
		// 立即派发的 handle 并发写同一文件(两处调用都是 read→发布非
		// 原子,652b0d8 引入;高载下 handler 先赢时本侧撞 EEXIST)。同一
		// opID 的唯一合法并发写者对撞 EEXIST 是同值收敛不是冲突:重读核实
		// 同值后续走同一持久化验证尾;异值/不可读才是 typed 冲突。
		// naslo-8p6e:writeArchiveJSONExclusive 已改为唯一暂存名+原子
		// rename 发布,最终名上只会出现完整内容——本腿重读不再可能撞上
		// 对端「已创建未写完」的 0 字节窗口,收敛判定无等待、无重试。
		// naslo-z0kr 的同值收敛保证由本腿+首读同值腿+发布原子性共同承载
		// (合并裁决,见函数头)。
		if !errors.Is(err, os.ErrExist) {
			return err
		}
		if observed, rerr := s.readOperationID(uid); rerr != nil || observed != opID {
			return errs.E(errs.CodeOperationUncertain, "files: archive operation receipt conflicts with a concurrent write")
		}
	}
	if err := syncArchiveDir(s.archiveDir(uid)); err != nil {
		return err
	}
	observed, err := s.readOperationID(uid)
	if err != nil || observed != opID {
		return errs.E(errs.CodeOperationUncertain, "files: archive operation receipt could not be observed after write")
	}
	return nil
}

func (s *ArchiveService) readOperationID(uid string) (string, error) {
	if !validArchiveUID(uid) {
		return "", errs.E(errs.CodeNotFound, "files: archive not found")
	}
	file := filepath.Join(s.archiveDir(uid), "operation.json")
	fi, err := os.Lstat(file)
	if err != nil {
		return "", err
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 || fi.Size() <= 0 {
		return "", errs.E(errs.CodeDependencyBlocked, "files: unsafe archive operation receipt")
	}
	b, err := os.ReadFile(file)
	if err != nil {
		return "", err
	}
	var row struct {
		ID string `json:"id"`
	}
	if err := json.Unmarshal(b, &row); err != nil || row.ID == "" {
		return "", errs.E(errs.CodeDependencyBlocked, "files: malformed archive operation receipt")
	}
	return row.ID, nil
}

// OpenArchive rechecks ownership and current per-member authorization on
// every status, HEAD, and GET request. A live reader holds the spool against
// expiration until Close is called.
func (s *ArchiveService) OpenArchive(ctx context.Context, principal, uid string) (ArchiveSnapshot, error) {
	if !validArchiveUID(uid) {
		return ArchiveSnapshot{}, errs.E(errs.CodeNotFound, "files: archive not found")
	}
	if err := ensureSpoolOutsideStorage(ctx, s.roots, s.spoolRoot); err != nil {
		return ArchiveSnapshot{}, err
	}
	manifest, err := readArchiveManifest(filepath.Join(s.archiveDir(uid), "manifest.json"))
	if err != nil {
		return ArchiveSnapshot{}, errs.E(errs.CodeNotFound, "files: archive not found")
	}
	if manifest.UID != uid || manifest.Principal != principal {
		return ArchiveSnapshot{}, errs.E(errs.CodeNotFound, "files: archive not found")
	}
	if manifest.Expired {
		return ArchiveSnapshot{}, errs.E(errs.CodeNotFound, "files: archive spool has expired")
	}
	// 根粒度每请求求值(naslo-df5ix):授权模型根粒度,成员逐个重评恒等
	// 的根段是 O(members)×(4-6 SQL) 的每请求放大(状态轮询与
	// GET/HEAD/Range 都经此面);成员级路径粒度只属于内核腿,归档构建在
	// 自己钉扎的根上逐成员执行(kernelAsk)。
	if err := s.authorize.AuthorizeRoot(ctx, principal, "files.read", manifest.RootID); err != nil {
		return ArchiveSnapshot{}, err
	}
	if manifest.Output.Mode == ArchiveModeSave {
		if err := s.authorize.AuthorizeRoot(ctx, principal, "files.write", manifest.Output.RootID); err != nil {
			return ArchiveSnapshot{}, err
		}
	}
	opID, err := s.readOperationID(uid)
	if err != nil {
		return ArchiveSnapshot{}, errs.E(errs.CodeOperationUncertain, "files: archive operation status is not observable")
	}
	op, err := operation.NewStore(s.db).Get(ctx, opID)
	if err != nil {
		return ArchiveSnapshot{}, err
	}
	snapshot := ArchiveSnapshot{UID: uid, OperationID: opID, State: string(op.State), Done: op.ProgressDone, Total: op.ProgressTotal, Format: manifest.Format, OutputMode: manifest.Output.Mode}
	if op.State != operation.StateSucceeded {
		return snapshot, nil
	}
	// naslo-5j9a:结果解码、过期观察与全文件哈希都在锁外——整文件
	// SHA-256 是昂贵计算,持全局互斥会把 Submit 落盘段(含持锁
	// checkSpoolBudget 目录扫描)、PruneExpired、任务 acquire 与读者
	// Close 全部串行停摆;重复 GET/Range 分段由 observeArchive 的 spool
	// 代际 memo 免每请求全量重哈希。
	var result ArchiveResult
	if err := json.Unmarshal(op.Result, &result); err != nil || result.UID != uid || result.Format != manifest.Format || result.Size <= 0 || result.SHA256 == "" {
		return ArchiveSnapshot{}, errs.E(errs.CodeOperationUncertain, "files: completed archive result is invalid")
	}
	if manifest.Output.Mode == ArchiveModeSave {
		snapshot.Size, snapshot.ETag, snapshot.SavedPath = result.Size, result.ETag, result.SavedPath
		return snapshot, nil
	}
	if expired, err := archiveExpired(s.archiveDir(uid), manifest); err != nil {
		return ArchiveSnapshot{}, err
	} else if expired {
		return ArchiveSnapshot{}, errs.E(errs.CodeNotFound, "files: archive spool has expired")
	}
	if observed, exists, err := s.observeArchive(ctx, filepath.Join(s.archiveDir(uid), "archive"), manifest); err != nil {
		return ArchiveSnapshot{}, err
	} else if !exists || observed.Size != result.Size || observed.SHA256 != result.SHA256 {
		return ArchiveSnapshot{}, errs.E(errs.CodeOperationUncertain, "files: immutable archive spool does not match its operation result")
	}
	// fd 打开段与读者登记持锁(毫秒级,无昂贵计算):与 PruneExpired 的
	// 过期段互斥,保持「存活读者钉住 spool 不被过期」的既有顺序保证。
	// closeFn 在本函数返回(defer 解锁)之后才会被调用方执行,无重入。
	s.mu.Lock()
	defer s.mu.Unlock()
	if err := touchArchive(s.archiveDir(uid)); err != nil {
		return ArchiveSnapshot{}, errs.E(errs.CodeOperationUncertain, "files: archive last-access evidence could not be updated")
	}
	dirfd, err := unix.Open(s.archiveDir(uid), unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return ArchiveSnapshot{}, fmt.Errorf("files: open private archive directory: %w", err)
	}
	fd, err := unix.Openat(dirfd, "archive", unix.O_RDONLY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	_ = unix.Close(dirfd)
	if err != nil {
		return ArchiveSnapshot{}, fmt.Errorf("files: open immutable archive: %w", err)
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return ArchiveSnapshot{}, err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Size != result.Size || st.Mode&0o077 != 0 {
		_ = unix.Close(fd)
		return ArchiveSnapshot{}, errs.E(errs.CodeOperationUncertain, "files: opened archive spool identity is unsafe")
	}
	f := os.NewFile(uintptr(fd), "archive")
	s.readers[uid]++
	var once sync.Once
	closeFn := func() error {
		var closeErr error
		once.Do(func() {
			closeErr = f.Close()
			s.mu.Lock()
			s.readers[uid]--
			if s.readers[uid] == 0 {
				delete(s.readers, uid)
			}
			s.mu.Unlock()
		})
		return closeErr
	}
	snapshot.Size, snapshot.ETag, snapshot.Reader, snapshot.Close = result.Size, result.ETag, f, closeFn
	return snapshot, nil
}

// SettleArchive re-observes an interrupted archive operation from its private
// evidence and settles it — the domain's interrupted exit (architecture.md
// §9「interrupted 的退出由所属领域完成…提供重新观察/恢复动作」,
// naslo-i3wz(b);OpenArchive 已能读回全部证据,这里复用同一证据面):
//   - 证据齐(下载:spool 归档与 receipt;save:save-receipt 与已发布目标
//     的核实)→ 结算 succeeded,携带核实结果;
//   - 证据不完整 → 重排续做(RecoveryResume 已声明,handler 恢复腿重建
//     生成/补齐发布,含 naslo-i3wz(a) 的 staging 恢复腿);
//   - 观察不可证(typed UNCERTAIN/授权失效/spool 边界失效)→ 原样上抛,
//     行保持 interrupted,等待重试、显式取消或保留期清算(PruneExpired)。
//
// 属主与成员授权逐次复核(OpenArchive 同姿势);终态/在途行 typed 拒绝
// (liveness:每个状态都能指出谁终结它)。
func (s *ArchiveService) SettleArchive(ctx context.Context, principal, uid string) (operation.Operation, error) {
	if !validArchiveUID(uid) {
		return operation.Operation{}, errs.E(errs.CodeNotFound, "files: archive not found")
	}
	s.mu.Lock()
	runner := s.runner
	s.mu.Unlock()
	if runner == nil {
		return operation.Operation{}, errs.E(errs.CodeInternal, "files: archive service is not registered")
	}
	if err := ensureSpoolOutsideStorage(ctx, s.roots, s.spoolRoot); err != nil {
		return operation.Operation{}, err
	}
	manifest, err := readArchiveManifest(filepath.Join(s.archiveDir(uid), "manifest.json"))
	if err != nil {
		return operation.Operation{}, errs.E(errs.CodeNotFound, "files: archive not found")
	}
	if manifest.UID != uid || manifest.Principal != principal {
		return operation.Operation{}, errs.E(errs.CodeNotFound, "files: archive not found")
	}
	opID, err := s.readOperationID(uid)
	if err != nil {
		return operation.Operation{}, errs.E(errs.CodeOperationUncertain, "files: archive operation status is not observable")
	}
	op, err := operation.NewStore(s.db).Get(ctx, opID)
	if err != nil {
		return operation.Operation{}, err
	}
	if op.State != operation.StateInterrupted {
		return operation.Operation{}, errs.E(errs.CodeDependencyBlocked,
			"files: archive operation "+opID+" is "+string(op.State)+"; only interrupted archives settle")
	}
	if manifest.Expired {
		// 墓碑:保留期已销毁证据,恢复不可证——按观察事实结算 failed。
		return runner.Settle(ctx, opID, operation.StateFailed, nil,
			"files: archive private spool expired before its interrupted operation was recovered")
	}
	// 根粒度每请求求值(naslo-df5ix,OpenArchive 同裁)。
	if err := s.authorize.AuthorizeRoot(ctx, principal, "files.read", manifest.RootID); err != nil {
		return operation.Operation{}, err
	}
	if manifest.Output.Mode == ArchiveModeSave {
		if err := s.authorize.AuthorizeRoot(ctx, principal, "files.write", manifest.Output.RootID); err != nil {
			return operation.Operation{}, err
		}
	}
	result, complete, err := s.verifyCompletedArchive(ctx, manifest)
	if err != nil {
		return operation.Operation{}, err
	}
	if complete {
		b, err := json.Marshal(result)
		if err != nil {
			return operation.Operation{}, fmt.Errorf("files: encode settled archive result: %w", err)
		}
		return runner.Settle(ctx, opID, operation.StateSucceeded, b,
			"files: archive recovery verified its private evidence")
	}
	// 证据不完整:按声明恢复能力重排,handler 恢复腿续做。
	return runner.Settle(ctx, opID, operation.StateQueued, nil, "")
}

// verifyCompletedArchive re-observes whether durable private evidence already
// proves an interrupted archive's outcome WITHOUT re-executing generation:
// download → the immutable spool archive plus its receipt (observeArchive's
// receipt backfill is the same evidence repair the handler resume performs);
// save → the publish receipt plus the digest-verified destination object.
// Absent evidence is the honest incomplete answer, never a masked failure.
func (s *ArchiveService) verifyCompletedArchive(ctx context.Context, m archiveManifest) (ArchiveResult, bool, error) {
	if m.Output.Mode == ArchiveModeSave {
		b, err := os.ReadFile(filepath.Join(s.archiveDir(m.UID), "save-receipt.json"))
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				return ArchiveResult{}, false, nil
			}
			return ArchiveResult{}, false, err
		}
		var receipt archiveSaveReceipt
		if err := json.Unmarshal(b, &receipt); err != nil {
			return ArchiveResult{}, false, errs.E(errs.CodeOperationUncertain, "files: archive save receipt cannot be decoded")
		}
		if receipt.UID != m.UID || receipt.RootID != m.Output.RootID || receipt.Path != m.Output.Path ||
			receipt.Size <= 0 || len(receipt.SHA256) != 64 || receipt.RootDev == 0 || receipt.RootIno == 0 || receipt.Identity.Ino == 0 {
			return ArchiveResult{}, false, errs.E(errs.CodeOperationUncertain, "files: archive save receipt does not match the frozen operation")
		}
		dest, release, err := openStorageRoot(ctx, s.roots, m.Output.RootID)
		if err != nil {
			return ArchiveResult{}, false, err
		}
		defer release()
		if dest.Identity().Dev != receipt.RootDev || dest.Identity().Ino != receipt.RootIno {
			return ArchiveResult{}, false, errs.E(errs.CodeOperationUncertain, "files: saved archive destination root identity changed")
		}
		if _, present, serr := dest.Stat(m.Output.Path); serr != nil && !errs.Is(serr, errs.CodeNotFound) {
			return ArchiveResult{}, false, serr
		} else if serr != nil || !present {
			// receipt 在、发布未落地(含目标树已不存在的确定性缺席):
			// 证据不完整,重排续做会走发布恢复腿或确定性失败。
			return ArchiveResult{}, false, nil
		}
		digest, size, id, derr := digestAnchored(ctx, dest, m.Output.Path)
		if derr != nil {
			return ArchiveResult{}, false, errs.E(errs.CodeOperationUncertain, "files: saved archive destination is not verifiable")
		}
		if digest != receipt.SHA256 || size != receipt.Size || !id.SameObject(receipt.Identity) {
			return ArchiveResult{}, false, errs.E(errs.CodeOperationUncertain, "files: saved archive identity or digest differs from its publish receipt")
		}
		return ArchiveResult{UID: m.UID, Format: m.Format, Size: receipt.Size, SHA256: receipt.SHA256,
			ETag: `"` + receipt.SHA256 + `"`, MemberCount: len(m.Members), OutputMode: m.Output.Mode,
			SavedPath: m.Output.Path}, true, nil
	}
	return s.observeArchive(ctx, filepath.Join(s.archiveDir(m.UID), "archive"), m)
}

func archiveExpired(dir string, m archiveManifest) (bool, error) {
	created := m.CreatedAt
	if created.IsZero() {
		return false, errs.E(errs.CodeDependencyBlocked, "files: archive creation time is missing")
	}
	last := created
	if fi, err := os.Lstat(filepath.Join(dir, "last-access")); err == nil {
		if !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
			return false, errs.E(errs.CodeDependencyBlocked, "files: archive last-access marker is unsafe")
		}
		last = fi.ModTime()
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	} else if fi, err := os.Stat(filepath.Join(dir, "archive")); err == nil {
		last = fi.ModTime()
	} else if !errors.Is(err, os.ErrNotExist) {
		return false, err
	}
	now := time.Now().UTC()
	return now.Sub(created) >= ArchiveRetention || now.Sub(last) >= ArchiveIdleRetention, nil
}

func touchArchive(dir string) error {
	file := filepath.Join(dir, "last-access")
	now := time.Now().UTC()
	if _, err := os.Lstat(file); errors.Is(err, os.ErrNotExist) {
		f, err := os.OpenFile(file, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
		if err != nil {
			return err
		}
		_, werr := f.Write([]byte(now.Format(time.RFC3339Nano)))
		serr := f.Sync()
		cerr := f.Close()
		if err := errors.Join(werr, serr, cerr); err != nil {
			return err
		}
	} else if err != nil {
		return err
	}
	if err := os.Chtimes(file, now, now); err != nil {
		return err
	}
	return syncArchiveDir(dir)
}

// PruneExpired removes only completed, inactive spool resources. Operation
// rows keep their history, so an expired download still has its successful
// operation result. Expired interrupted archives get their domain settle here
// first (naslo-i3wz(b):PruneExpired 是生产清算调用方——boot 清点与归档
// GC 循环都经过它),receiptless expired directories are reclaimed as dead
// private staging (naslo-i3wz(c)),and manifest-less crash-leftover
// directories are reclaimed on sight as provably dead private staging
// (naslo-asgh).
func (s *ArchiveService) PruneExpired(ctx context.Context) error {
	entries, err := os.ReadDir(s.spoolRoot)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if !validArchiveUID(entry.Name()) {
			return errs.E(errs.CodeDependencyBlocked, "files: unexpected entry in private archive spool")
		}
		dir := s.archiveDir(entry.Name())
		fi, err := os.Lstat(dir)
		if err != nil {
			return err
		}
		if !fi.IsDir() || fi.Mode()&os.ModeSymlink != 0 || fi.Mode().Perm()&0o077 != 0 {
			return errs.E(errs.CodeDependencyBlocked, "files: unsafe archive spool directory")
		}
		// naslo-cnth:manifest 读点持 s.mu 短临界区(仅小文件读;checkSpoolBudget
		// 在同一互斥下读 manifest 是既有形状,5j9a 的「昂贵计算不进锁」不涉及)。
		// writeManifest 自 Mkdir 至原子发布完成全程持 s.mu,故「持锁仍读不到
		// manifest」的目录必非在途写者(crash 窗口残留);在途目录则等待发布
		// 完成后照常清点。修前无锁读会在发布窗口内读到 ENOENT/残缺 manifest,
		// 使并发重放的 PruneExpired 清点腿误失败。
		// naslo-asgh:残留(ENOENT)按可证的死私人暂存立即清算,不再 typed
		// 失败——否则 boot 清点、归档 GC 与一切 Submit(每次 Submit 先跑本
		// 清点)被一个残留目录永久阻塞;其余读错误(残缺/形状非法/权限异常)
		// 仍 typed 上抛,交观察处置,不 fail-open。
		s.mu.Lock()
		manifest, err := readArchiveManifest(filepath.Join(dir, "manifest.json"))
		if errors.Is(err, os.ErrNotExist) {
			err = s.reclaimManifestlessDir(dir)
			s.mu.Unlock()
			if err != nil {
				return err
			}
			continue
		}
		s.mu.Unlock()
		if err != nil {
			return err
		}
		if manifest.Expired {
			continue
		}
		archiveInfo, archiveErr := os.Lstat(filepath.Join(dir, "archive"))
		archiveExists := archiveErr == nil
		if archiveErr != nil && !errors.Is(archiveErr, os.ErrNotExist) {
			return archiveErr
		}
		if archiveExists && (!archiveInfo.Mode().IsRegular() || archiveInfo.Mode().Perm()&0o077 != 0) {
			return errs.E(errs.CodeDependencyBlocked, "files: unsafe archive spool object")
		}
		expired := false
		if archiveExists {
			expired, err = archiveExpired(dir, manifest)
			if err != nil {
				return err
			}
		} else if !manifest.CreatedAt.IsZero() {
			expired = time.Since(manifest.CreatedAt) >= ArchiveRetention
		}
		if expired {
			if err := s.reclaimExpiredEntry(ctx, entry.Name(), manifest); err != nil {
				return err
			}
		}
	}
	return nil
}

// reclaimManifestlessDir 清算无 manifest.json 的 crash 残留 spool 目录
// (naslo-asgh),调用点持 s.mu:naslo-cnth 起 writeManifest 自 Mkdir 至
// 原子发布全程持 s.mu,故持锁仍读不到 manifest 的目录必非在途写者——
// 是 writeManifest 崩溃窗口(Mkdir 已成、发布未至)留下的死私人暂存
// 孤儿。与 i3wz(c)「无 receipt 超保留期按私人暂存清除」同族:那边保留
// 期等待的是 receipt 落盘的在途窗口,这边在途可能性已被锁纪律排除,
// 读回可证即立即清。删除资源≠删除数据的证据面:目录名是合法归档 UID、
// 目录形状/权限已经调用方核过,且内容只许是崩溃窗口可滞留的 manifest
// 暂存名(manifest.json.tmp-*——handler 先读 manifest 才动笔,该窗口
// 结构上不可能产生其他文件);出现任何其他对象即证不出是自身私有暂存,
// typed 拒绝保留,交观察/人工处置,不 fail-open。无墓碑可写:墓碑本身
// 是 manifest,manifest 缺席的目录没有任何可定局证据,物理移除即终态;
// 该目录也不可能关联操作行(operation receipt 只在 manifest 发布之后
// 落盘),无需结算。
func (s *ArchiveService) reclaimManifestlessDir(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return nil // 目录已不在:无残留可清,不宣称任何效果。
		}
		return fmt.Errorf("files: inspect crash-leftover archive spool directory: %w", err)
	}
	for _, entry := range entries {
		if !strings.HasPrefix(entry.Name(), "manifest.json.tmp-") {
			return errs.E(errs.CodeDependencyBlocked, "files: unexpected object in crash-leftover archive spool directory", "entry", entry.Name())
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil && !errors.Is(err, os.ErrNotExist) {
			return fmt.Errorf("files: reclaim crash-leftover archive spool temporary: %w", err)
		}
	}
	if err := os.Remove(dir); err != nil && !errors.Is(err, os.ErrNotExist) {
		return fmt.Errorf("files: reclaim crash-leftover archive spool directory: %w", err)
	}
	return syncArchiveDir(s.spoolRoot)
}

// reclaimExpiredEntry settles and reclaims one expired spool entry:
//   - operation receipt readable + row terminal → expire (the historical path);
//   - row interrupted → 领域结算先于清除:证据齐 → succeeded(带核实
//     结果),否则按保留期事实结算 failed(「保留期内未能证明」,不宣称
//     「无效果」——save 模式目标树里的事实以实际观察为准),然后清除;
//   - row queued/running → 保留(在途工作,围栏仍持有证据);
//   - 无 operation receipt(Submit 失败残留/受理崩溃窗口)且已超保留期
//     → 按私人暂存清除(naslo-i3wz(c));receipt 可疑/不可读 → 保留。
func (s *ArchiveService) reclaimExpiredEntry(ctx context.Context, uid string, manifest archiveManifest) error {
	if opID, err := s.readOperationID(uid); err == nil {
		op, gerr := operation.NewStore(s.db).Get(ctx, opID)
		if gerr != nil {
			return gerr
		}
		if !op.State.Terminal() {
			if op.State != operation.StateInterrupted {
				return nil
			}
			settled, serr := s.settleExpiredInterrupted(ctx, manifest, opID)
			if serr != nil {
				return serr
			}
			if !settled.State.Terminal() {
				return nil // raced to queued/running: next pass decides
			}
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return nil // ambiguous or unsafe receipt: retain the evidence
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.readers[uid] != 0 {
		return nil
	}
	if err := expireArchiveSpool(s.archiveDir(uid), manifest); err != nil {
		return fmt.Errorf("files: expire archive spool: %w", err)
	}
	if err := syncArchiveDir(s.spoolRoot); err != nil {
		return err
	}
	// spool 代际终结,观察 memo 一并回收(naslo-5j9a)。
	delete(s.observed, uid)
	return nil
}

// settleExpiredInterrupted closes an interrupted archive at retention expiry
// from re-observed evidence: verified-complete → succeeded with the result;
// anything unprovable → failed with the retention fact. Terminal settles go
// through the store CAS directly (the s.interrupt precedent: no event
// dependency),RowsAffected 两段式——0 行按并发移动重读上报实际行。
func (s *ArchiveService) settleExpiredInterrupted(ctx context.Context, m archiveManifest, opID string) (operation.Operation, error) {
	store := operation.NewStore(s.db)
	if result, complete, verr := s.verifyCompletedArchive(ctx, m); verr == nil && complete {
		b, err := json.Marshal(result)
		if err != nil {
			return operation.Operation{}, fmt.Errorf("files: encode settled archive result: %w", err)
		}
		op, won, err := store.SettleFromInterrupted(ctx, opID, operation.StateSucceeded, b,
			"files: archive recovery verified its complete evidence at retention expiry")
		if err != nil {
			return operation.Operation{}, err
		}
		if won {
			return op, nil
		}
		return store.Get(ctx, opID)
	}
	op, won, err := store.SettleFromInterrupted(ctx, opID, operation.StateFailed, nil,
		"files: interrupted archive could not be proven before its private spool retention expired")
	if err != nil {
		return operation.Operation{}, err
	}
	if won {
		return op, nil
	}
	return store.Get(ctx, opID)
}

func expireArchiveSpool(dir string, manifest archiveManifest) error {
	for _, name := range []string{"archive", "archive.part", "receipt.json", "receipt.tmp", "last-access", "save-receipt.json"} {
		if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
			return err
		}
	}
	// naslo-8p6e:writeArchiveJSONExclusive 的暂存名(唯一随机名)在
	// 「内容已 fsync、rename 未及」的崩溃窗口会残留;收据已定局的过期
	// 清点按私有暂存一并清除。已定局条目不存在并发写者(terminal/interrupted
	// 已结算/receiptless 超保留期),清除无竞争。naslo-cnth:manifest.json
	// 改经同一发布形状后,其暂存名同窗口残留,一并清除。
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		name := entry.Name()
		if strings.HasPrefix(name, "operation.json.tmp-") || strings.HasPrefix(name, "save-receipt.json.tmp-") || strings.HasPrefix(name, "manifest.json.tmp-") {
			if err := os.Remove(filepath.Join(dir, name)); err != nil && !errors.Is(err, os.ErrNotExist) {
				return err
			}
		}
	}
	if err := syncArchiveDir(dir); err != nil {
		return err
	}
	manifest.Expired = true
	manifest.RootDev, manifest.RootIno = 0, 0
	manifest.InputBytes, manifest.ReserveBytes = 0, 0
	manifest.Members = nil
	b, err := json.Marshal(manifest)
	if err != nil {
		return err
	}
	dirfd, err := unix.Open(dir, unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return err
	}
	defer unix.Close(dirfd)
	fd, err := unix.Openat(dirfd, "manifest.expired.tmp", unix.O_WRONLY|unix.O_CREAT|unix.O_TRUNC|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0o600)
	if err != nil {
		return err
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		_ = unix.Close(fd)
		return err
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Nlink != 1 || st.Mode&0o077 != 0 {
		_ = unix.Close(fd)
		return errs.E(errs.CodeDependencyBlocked, "files: unsafe archive tombstone temporary file")
	}
	f := os.NewFile(uintptr(fd), "manifest.expired.tmp")
	_, werr := f.Write(b)
	serr := f.Sync()
	cerr := f.Close()
	if err := errors.Join(werr, serr, cerr); err != nil {
		return err
	}
	if err := unix.Renameat2(dirfd, "manifest.expired.tmp", dirfd, "manifest.json", 0); err != nil {
		return err
	}
	if err := unix.Fsync(dirfd); err != nil {
		return err
	}
	observed, err := readArchiveManifest(filepath.Join(dir, "manifest.json"))
	if err != nil || !observed.Expired || observed.UID != manifest.UID || observed.RequestHash != manifest.RequestHash {
		return errs.E(errs.CodeOperationUncertain, "files: expired archive tombstone could not be observed")
	}
	for _, name := range []string{"archive", "archive.part", "receipt.json", "receipt.tmp", "last-access", "save-receipt.json"} {
		if _, err := os.Lstat(filepath.Join(dir, name)); !errors.Is(err, os.ErrNotExist) {
			return errs.E(errs.CodeOperationUncertain, "files: expired archive payload remains after cleanup", "entry", name)
		}
	}
	return nil
}

func syncArchiveDir(path string) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	serr := f.Sync()
	cerr := f.Close()
	if serr != nil {
		return fmt.Errorf("files: fsync archive directory: %w", serr)
	}
	if cerr != nil {
		return fmt.Errorf("files: close archive directory: %w", cerr)
	}
	return nil
}

func (s *ArchiveService) handle(ctx context.Context, op operation.Operation) (json.RawMessage, error) {
	var params archiveParams
	if err := json.Unmarshal(op.Params, &params); err != nil {
		return nil, errs.E(errs.CodeDependencyBlocked, "files: archive operation parameters are invalid")
	}
	if params.UID == "" || params.Principal == "" || params.RootID == "" {
		return nil, errs.E(errs.CodeDependencyBlocked, "files: archive operation parameters are incomplete")
	}
	if err := s.writeOperationID(params.UID, op.ID); err != nil {
		return nil, s.interrupt(op.ID, ctx, "archive operation id receipt could not be made durable")
	}
	if err := ensureSpoolOutsideStorage(ctx, s.roots, s.spoolRoot); err != nil {
		return nil, err
	}
	release, err := s.acquire(ctx, params.Principal)
	if err != nil {
		return nil, err
	}
	defer release()
	deadlineCtx, cancel := context.WithTimeout(ctx, MaxArchiveDuration)
	defer cancel()
	manifest, err := readArchiveManifest(filepath.Join(s.archiveDir(params.UID), "manifest.json"))
	if err != nil {
		return nil, err
	}
	if manifest.UID != params.UID || manifest.Principal != params.Principal || manifest.RootID != params.RootID || manifest.Format != params.Format || manifest.Output != params.Output || manifest.RequestHash != params.RequestHash {
		return nil, errs.E(errs.CodeDependencyBlocked, "files: archive operation does not match its frozen manifest")
	}
	// 根粒度每请求求值(naslo-df5ix,OpenArchive 同裁):构建内核腿在
	// writeArchive 逐成员执行——e2e archive_stall 停靠词形不变(全链唯一
	// 带 deadline 的授权调用仍在此处,一次)。
	if err := s.authorize.AuthorizeRoot(deadlineCtx, params.Principal, "files.read", params.RootID); err != nil {
		return nil, err
	}
	if params.Output.Mode == ArchiveModeSave {
		if err := s.authorize.AuthorizeRoot(deadlineCtx, params.Principal, "files.write", params.Output.RootID); err != nil {
			return nil, err
		}
	}
	result, err := s.ensureArchive(deadlineCtx, manifest, op.ID, op.ClaimEpoch)
	if err != nil {
		if errs.Is(err, errs.CodeOperationUncertain) {
			return nil, s.interrupt(op.ID, ctx, err.Error())
		}
		return nil, err
	}
	if params.Output.Mode == ArchiveModeSave {
		if err := s.publishSaved(deadlineCtx, manifest, result); err != nil {
			if errs.Is(err, errs.CodeOperationUncertain) {
				return nil, s.interrupt(op.ID, ctx, err.Error())
			}
			return nil, err
		}
		result.SavedPath = params.Output.Path
	}
	b, err := json.Marshal(result)
	if err != nil {
		return nil, fmt.Errorf("files: encode archive result: %w", err)
	}
	return b, nil
}

func (s *ArchiveService) interrupt(opID string, ctx context.Context, reason string) error {
	updated, won, err := operation.NewStore(s.db).InterruptFrom(context.WithoutCancel(ctx), opID, operation.StateRunning, reason)
	_ = updated
	if err != nil {
		return fmt.Errorf("files: settle archive as interrupted: %w", err)
	}
	if !won {
		latest, err := operation.NewStore(s.db).Get(context.WithoutCancel(ctx), opID)
		if err != nil {
			return fmt.Errorf("files: observe archive operation after interrupt race: %w", err)
		}
		if latest.State != operation.StateInterrupted && !latest.State.Terminal() {
			return errs.E(errs.CodeOperationUncertain, "files: archive operation moved without a terminal observation")
		}
	}
	return nil
}

func (s *ArchiveService) acquire(ctx context.Context, principal string) (func(), error) {
	ticker := time.NewTicker(20 * time.Millisecond)
	defer ticker.Stop()
	for {
		s.mu.Lock()
		if s.active < 2 && s.principals[principal] == 0 {
			s.active++
			s.principals[principal]++
			s.mu.Unlock()
			return func() {
				s.mu.Lock()
				s.active--
				s.principals[principal]--
				if s.principals[principal] == 0 {
					delete(s.principals, principal)
				}
				s.mu.Unlock()
			}, nil
		}
		s.mu.Unlock()
		select {
		case <-ctx.Done():
			return nil, ctx.Err()
		case <-ticker.C:
		}
	}
}

func (s *ArchiveService) ensureArchive(ctx context.Context, m archiveManifest, opID string, claimEpoch int64) (ArchiveResult, error) {
	dir := s.archiveDir(m.UID)
	archivePath := filepath.Join(dir, "archive")
	if result, exists, err := s.observeArchive(ctx, archivePath, m); err != nil {
		return ArchiveResult{}, err
	} else if exists {
		return result, nil
	}
	root, release, err := openStorageRoot(ctx, s.roots, m.RootID)
	if err != nil {
		return ArchiveResult{}, err
	}
	defer release()
	if root.Identity().Dev != m.RootDev || root.Identity().Ino != m.RootIno {
		return ArchiveResult{}, errs.E(errs.CodeVersionConflict, "files: source root identity changed after archive acceptance")
	}
	part := filepath.Join(dir, "archive.part")
	if fi, err := os.Lstat(part); err == nil {
		if !fi.Mode().IsRegular() {
			return ArchiveResult{}, errs.E(errs.CodeDependencyBlocked, "files: unsafe partial archive object")
		}
		if err := os.Remove(part); err != nil {
			return ArchiveResult{}, fmt.Errorf("files: remove interrupted private archive part: %w", err)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return ArchiveResult{}, err
	}
	f, err := os.OpenFile(part, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return ArchiveResult{}, fmt.Errorf("files: create private archive spool: %w", err)
	}
	var result ArchiveResult
	writeErr := s.writeArchive(ctx, root, f, m, opID, claimEpoch, &result)
	syncErr := f.Sync()
	closeErr := f.Close()
	if writeErr != nil || syncErr != nil || closeErr != nil {
		_ = os.Remove(part)
		return ArchiveResult{}, errors.Join(writeErr, syncErr, closeErr)
	}
	if err := ctx.Err(); err != nil {
		_ = os.Remove(part)
		return ArchiveResult{}, err
	}
	if err := unix.Renameat2(unix.AT_FDCWD, part, unix.AT_FDCWD, archivePath, unix.RENAME_NOREPLACE); err != nil {
		return ArchiveResult{}, fmt.Errorf("files: publish immutable private archive spool: %w", err)
	}
	if err := syncArchiveDir(dir); err != nil {
		return ArchiveResult{}, errs.E(errs.CodeOperationUncertain, "files: archive spool name is visible but directory durability is unproven")
	}
	if err := s.writeArchiveReceipt(dir, result); err != nil {
		return ArchiveResult{}, errs.E(errs.CodeOperationUncertain, "files: archive spool is complete but its receipt is not durable")
	}
	return result, nil
}

// observedArchive 是一个 spool 代际的已核实观察 memo 值(naslo-5j9a):
// gen 命中即证明自核实观察以来对象未变,复用 result——重复 GET/Range
// 分段不再每请求全量重哈希。
type observedArchive struct {
	gen    archiveSpoolGeneration
	result ArchiveResult
}

// archiveSpoolGeneration 是 spool 归档对象的代际稳定键:manifest 冻结
// 指纹(requestHash/format)+ 归档文件身份(dev/ino/size/mtimeNs/ctimeNs)。
// ctime 由内核维护、utimensat 不可回拨:任何改写或元数据变更必然换键
// ——spool 被替换/追加后必须重新观察。键不匹配 = 证明不了「未变」=
// 重算;证不出来(Stat_t 断言失败)同样重算,不许 fail-open 缓存。
type archiveSpoolGeneration struct {
	requestHash string
	format      string
	dev         int64
	ino         int64
	size        int64
	mtimeNs     int64
	ctimeNs     int64
}

func archiveSpoolGenerationOf(m archiveManifest, fi os.FileInfo) (archiveSpoolGeneration, bool) {
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return archiveSpoolGeneration{}, false
	}
	return archiveSpoolGeneration{
		requestHash: m.RequestHash,
		format:      m.Format,
		dev:         int64(st.Dev),
		ino:         int64(st.Ino),
		size:        st.Size,
		mtimeNs:     st.Mtim.Sec*1e9 + st.Mtim.Nsec,
		ctimeNs:     st.Ctim.Sec*1e9 + st.Ctim.Nsec,
	}, true
}

func (s *ArchiveService) observeArchive(ctx context.Context, file string, m archiveManifest) (ArchiveResult, bool, error) {
	fi, err := os.Lstat(file)
	if errors.Is(err, os.ErrNotExist) {
		return ArchiveResult{}, false, nil
	}
	if err != nil {
		return ArchiveResult{}, false, err
	}
	if !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
		return ArchiveResult{}, false, errs.E(errs.CodeDependencyBlocked, "files: unsafe completed archive spool")
	}
	if fi.Size() < 0 || fi.Size() > MaxArchiveOutputBytes {
		return ArchiveResult{}, false, errs.E(errs.CodePayloadTooLarge, "files: completed archive exceeds output limit")
	}
	var result ArchiveResult
	gen, genOk := archiveSpoolGenerationOf(m, fi)
	if genOk {
		// 代际 memo(naslo-5j9a):键命中 → 复用已核实观察,免全量重哈希。
		// map 访问持锁仅是纳秒级读,无 IO、无昂贵计算。
		s.mu.Lock()
		cached, hit := s.observed[m.UID]
		s.mu.Unlock()
		if hit && cached.gen == gen {
			result = cached.result
		}
	}
	if result.SHA256 == "" {
		f, err := os.Open(file)
		if err != nil {
			return ArchiveResult{}, false, err
		}
		h := sha256.New()
		n, rerr := hashArchiveFile(ctx, f, h)
		cerr := f.Close()
		if rerr != nil || cerr != nil {
			return ArchiveResult{}, false, errors.Join(rerr, cerr)
		}
		if n != fi.Size() || n > MaxArchiveOutputBytes {
			return ArchiveResult{}, false, errs.E(errs.CodeOperationUncertain, "files: completed archive spool size changed during observation")
		}
		digest := hex.EncodeToString(h.Sum(nil))
		result = ArchiveResult{UID: m.UID, Format: m.Format, Size: n, SHA256: digest,
			ETag: `"` + digest + `"`, MemberCount: len(m.Members), OutputMode: m.Output.Mode}
		if genOk {
			s.mu.Lock()
			s.observed[m.UID] = observedArchive{gen: gen, result: result}
			s.mu.Unlock()
		}
	}
	if receipt, err := os.ReadFile(filepath.Join(filepath.Dir(file), "receipt.json")); err == nil {
		var old ArchiveResult
		if json.Unmarshal(receipt, &old) != nil || old.UID != result.UID || old.Size != result.Size || old.SHA256 != result.SHA256 || old.Format != result.Format {
			return ArchiveResult{}, false, errs.E(errs.CodeOperationUncertain, "files: archive receipt does not prove the completed spool")
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return ArchiveResult{}, false, err
	} else if err := s.writeArchiveReceipt(filepath.Dir(file), result); err != nil {
		return ArchiveResult{}, false, errs.E(errs.CodeOperationUncertain, "files: completed archive lacks a durable receipt")
	}
	return result, true, nil
}

// hashArchiveFile 对 src 做全量 SHA-256——昂贵计算(整文件,≤8GiB),
// naslo-5j9a 裁决不得在 s.mu 临界区内调用。包级 var 是测试缝(慢哈希
// 注入,钉「哈希进行中不串行停摆归档子系统」的并发纪律;datapath.go
// fstatFn 同款形状),生产形状唯一。
var hashArchiveFile = func(ctx context.Context, src io.Reader, digest hash.Hash) (int64, error) {
	buf := make([]byte, 128<<10)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			if int64(n) > MaxArchiveOutputBytes-total {
				return total, errs.E(errs.CodePayloadTooLarge, "files: completed archive exceeds output-size limit")
			}
			_, _ = digest.Write(buf[:n])
			total += int64(n)
		}
		if errors.Is(rerr, io.EOF) {
			return total, nil
		}
		if rerr != nil {
			return total, rerr
		}
		if n == 0 {
			return total, io.ErrNoProgress
		}
	}
}

func (s *ArchiveService) writeArchiveReceipt(dir string, result ArchiveResult) error {
	b, err := json.Marshal(result)
	if err != nil {
		return err
	}
	tmp := filepath.Join(dir, "receipt.tmp")
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if errors.Is(err, os.ErrExist) {
		fi, serr := os.Lstat(tmp)
		if serr != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
			return errs.E(errs.CodeOperationUncertain, "files: archive receipt temporary name is unsafe")
		}
		b, rerr := os.ReadFile(tmp)
		var old ArchiveResult
		if rerr != nil || json.Unmarshal(b, &old) != nil || old.UID != result.UID || old.Size != result.Size || old.SHA256 != result.SHA256 || old.Format != result.Format {
			return errs.E(errs.CodeOperationUncertain, "files: archive receipt temporary name does not prove this spool")
		}
		if err := unix.Renameat2(unix.AT_FDCWD, tmp, unix.AT_FDCWD, filepath.Join(dir, "receipt.json"), unix.RENAME_NOREPLACE); err != nil {
			return err
		}
		return syncArchiveDir(dir)
	}
	if err != nil {
		return err
	}
	_, werr := f.Write(b)
	serr := f.Sync()
	cerr := f.Close()
	if werr != nil || serr != nil || cerr != nil {
		_ = os.Remove(tmp)
		return errors.Join(werr, serr, cerr)
	}
	if err := unix.Renameat2(unix.AT_FDCWD, tmp, unix.AT_FDCWD, filepath.Join(dir, "receipt.json"), unix.RENAME_NOREPLACE); err != nil {
		return err
	}
	return syncArchiveDir(dir)
}

type archiveCountingWriter struct {
	out  io.Writer
	hash hash.Hash
	n    int64
}

func (w *archiveCountingWriter) Write(p []byte) (int, error) {
	if int64(len(p)) > MaxArchiveOutputBytes-w.n {
		allowed := int(MaxArchiveOutputBytes - w.n)
		if allowed > 0 {
			n, err := w.out.Write(p[:allowed])
			w.n += int64(n)
			_, _ = w.hash.Write(p[:n])
			if err != nil {
				return n, err
			}
		}
		return allowed, errs.E(errs.CodePayloadTooLarge, "files: generated archive exceeds output-size limit")
	}
	n, err := w.out.Write(p)
	w.n += int64(n)
	_, _ = w.hash.Write(p[:n])
	return n, err
}

func (s *ArchiveService) writeArchive(ctx context.Context, root *Root, out io.Writer, m archiveManifest, opID string, claimEpoch int64, result *ArchiveResult) error {
	cw := &archiveCountingWriter{out: out, hash: sha256.New()}
	var zw *zip.Writer
	var tw *tar.Writer
	var gz *gzip.Writer
	switch m.Format {
	case ArchiveFormatZip:
		zw = zip.NewWriter(cw)
	case ArchiveFormatTarGz:
		gz = gzip.NewWriter(cw)
		gz.Header.ModTime = time.Unix(0, 0).UTC()
		gz.Header.OS = 255
		tw = tar.NewWriter(gz)
	default:
		return errs.E(errs.CodeSchemaInvalid, "files: unsupported frozen archive format")
	}
	closeWriters := func() error {
		var errsList []error
		if zw != nil {
			errsList = append(errsList, zw.Close())
		}
		if tw != nil {
			errsList = append(errsList, tw.Close())
			errsList = append(errsList, gz.Close())
		}
		return errors.Join(errsList...)
	}
	for i, member := range m.Members {
		if err := ctx.Err(); err != nil {
			_ = closeWriters()
			return err
		}
		// 成员级路径粒度判定 = 内核腿(naslo-df5ix):根段已按请求求值
		// 过一次(handleArchiveOperation 的 AuthorizeRoot);这里只对
		// 钉扎根上的成员做 faccess 问询——内核拒绝/证据不明 fail-closed,
		// 安全不削。
		if err := kernelAsk(root, member.Path, faccess.ModeRead); err != nil {
			_ = closeWriters()
			return err
		}
		stamp := time.Unix(0, member.Identity.MtimeNs).UTC()
		var dst io.Writer
		if zw != nil {
			h := &zip.FileHeader{Name: member.Name, Modified: stamp}
			if member.IsDir {
				h.Name += "/"
				h.Method = zip.Store
				h.SetMode(os.ModeDir | 0o755)
			} else {
				h.Method = zip.Deflate
				h.SetMode(0o644)
			}
			var err error
			dst, err = zw.CreateHeader(h)
			if err != nil {
				_ = closeWriters()
				return fmt.Errorf("files: create zip member %s: %w", member.Name, err)
			}
		} else if tw != nil {
			name := member.Name
			if member.IsDir {
				name += "/"
			}
			h := &tar.Header{Name: name, ModTime: stamp, Uid: 0, Gid: 0, Format: tar.FormatPAX}
			if member.IsDir {
				h.Typeflag = tar.TypeDir
				h.Mode = 0o755
			} else {
				h.Typeflag = tar.TypeReg
				h.Mode = 0o644
				h.Size = member.Identity.Size
			}
			if err := tw.WriteHeader(h); err != nil {
				_ = closeWriters()
				return fmt.Errorf("files: create tar member %s: %w", member.Name, err)
			}
			dst = tw
		}
		if member.IsDir {
			info, present, err := root.Stat(member.Path)
			if err != nil || !present || !info.IsDir || info.IsSymlink || !info.Identity.equal(member.Identity) {
				_ = closeWriters()
				if err != nil {
					return err
				}
				return errs.E(errs.CodeVersionConflict, "files: archive directory changed after its manifest was frozen", "path", member.Path)
			}
			continue
		}
		file, err := root.Open(member.Path)
		if err != nil {
			_ = closeWriters()
			return err
		}
		before, links, err := file.Observe()
		if err != nil {
			_ = file.Close()
			_ = closeWriters()
			return err
		}
		if !before.equal(member.Identity) || links != 1 {
			_ = file.Close()
			_ = closeWriters()
			return errs.E(errs.CodeVersionConflict, "files: archive source changed after its manifest was frozen", "path", member.Path)
		}
		if member.Identity.Size < 0 || member.Identity.Size > MaxArchiveFileBytes {
			_ = file.Close()
			_ = closeWriters()
			return errs.E(errs.CodePayloadTooLarge, "files: archive member exceeds file-size limit", "path", member.Path)
		}
		n, readErr := copyArchiveMember(ctx, dst, file, member.Identity.Size)
		after, afterLinks, observeErr := file.Observe()
		closeErr := file.Close()
		if readErr != nil || observeErr != nil || closeErr != nil {
			_ = closeWriters()
			return errors.Join(readErr, observeErr, closeErr)
		}
		if n != member.Identity.Size || !after.equal(member.Identity) || afterLinks != 1 {
			_ = closeWriters()
			return errs.E(errs.CodeVersionConflict, "files: archive source changed while it was read", "path", member.Path)
		}
		if s.runner != nil {
			if err := s.runner.SetProgress(ctx, opID, claimEpoch, int64(i+1), int64(len(m.Members))); err != nil {
				_ = closeWriters()
				return err
			}
		}
	}
	if err := closeWriters(); err != nil {
		return err
	}
	digest := hex.EncodeToString(cw.hash.Sum(nil))
	*result = ArchiveResult{UID: m.UID, Format: m.Format, Size: cw.n, SHA256: digest,
		ETag: `"` + digest + `"`, MemberCount: len(m.Members), OutputMode: m.Output.Mode}
	return nil
}

func copyArchiveMember(ctx context.Context, dst io.Writer, src *FileHandle, size int64) (int64, error) {
	buf := make([]byte, 128<<10)
	var offset int64
	for offset < size {
		if err := ctx.Err(); err != nil {
			return offset, err
		}
		want := int64(len(buf))
		if size-offset < want {
			want = size - offset
		}
		n, rerr := src.ReadAt(buf[:int(want)], offset)
		if n > 0 {
			written, werr := dst.Write(buf[:n])
			offset += int64(written)
			if werr != nil {
				return offset, werr
			}
			if written != n {
				return offset, io.ErrShortWrite
			}
		}
		if rerr != nil && !errors.Is(rerr, io.EOF) {
			return offset, rerr
		}
		if n == 0 {
			return offset, io.ErrUnexpectedEOF
		}
	}
	return offset, nil
}

type archiveSaveReceipt struct {
	UID      string       `json:"uid"`
	RootID   string       `json:"rootId"`
	RootDev  int64        `json:"rootDev"`
	RootIno  int64        `json:"rootIno"`
	Path     string       `json:"path"`
	Identity FileIdentity `json:"identity"`
	Size     int64        `json:"size"`
	SHA256   string       `json:"sha256"`
}

func (s *ArchiveService) publishSaved(ctx context.Context, m archiveManifest, result ArchiveResult) error {
	if err := s.authorize.Authorize(ctx, m.Principal, "files.write", m.Output.RootID, m.Output.Path); err != nil {
		return err
	}
	dest, release, err := openStorageRoot(ctx, s.roots, m.Output.RootID)
	if err != nil {
		return err
	}
	defer release()
	spoolDir := s.archiveDir(m.UID)
	receiptPath := filepath.Join(spoolDir, "save-receipt.json")
	destAbs := filepath.Join(dest.Path(), filepath.FromSlash(m.Output.Path))
	var receipt archiveSaveReceipt
	if b, rerr := os.ReadFile(receiptPath); rerr == nil {
		if err := json.Unmarshal(b, &receipt); err != nil {
			return errs.E(errs.CodeOperationUncertain, "files: archive save receipt cannot be decoded")
		}
		if receipt.UID != m.UID || receipt.RootID != m.Output.RootID || receipt.Path != m.Output.Path || receipt.Size != result.Size || receipt.SHA256 != result.SHA256 {
			return errs.E(errs.CodeOperationUncertain, "files: archive save receipt does not match the frozen operation")
		}
	} else if !errors.Is(rerr, os.ErrNotExist) {
		return rerr
	}
	if receipt.UID != "" && (dest.Identity().Dev != receipt.RootDev || dest.Identity().Ino != receipt.RootIno) {
		return errs.E(errs.CodeOperationUncertain, "files: saved archive destination root identity changed")
	}
	if current, present, err := dest.Stat(m.Output.Path); err != nil && !errs.Is(err, errs.CodeNotFound) {
		return err
	} else if present {
		if receipt.UID == "" || !current.Identity.SameObject(receipt.Identity) {
			return errs.E(errs.CodeOperationUncertain, "files: archive destination is occupied without matching publish evidence")
		}
		digest, size, id, err := digestAnchored(ctx, dest, m.Output.Path)
		if err != nil {
			return errs.E(errs.CodeOperationUncertain, "files: archive destination is visible but cannot be verified")
		}
		if size != result.Size || digest != result.SHA256 || !id.SameObject(receipt.Identity) {
			return errs.E(errs.CodeOperationUncertain, "files: saved archive identity or content differs from its publish receipt")
		}
		s.notifySaved(m.Output)
		return nil
	}
	// 写面配额闸(naslo-e0p4 判定,naslo-vgqt 判定+预留):首次发布腿
	// 进入 staging 拷贝前判定——目标绑定路径/主体/声明量 = 生成结果尺寸,
	// 无源轴(与 upload commit/extract 同契约)。拒绝 typed 透传
	//(STORAGE_QUOTA_EXCEEDED 507 / OBSERVATION_STALE 409),目标树与
	// staging 零效果。通过即按请求内一次性键预留声明量(naslo-vgqt):
	// staging 拷贝到发布核实的全程占用在途;结算两腿——发布核实成功交
	// 写后观察结算(RecordWriteUsage 携同一 Holder),其余路径 defer 归还
	//(发布可见而证明腿失败的 UNCERTAIN 返回也归还:效果已落地未观察的
	// 覆盖空窗由 walker 节律收敛,与既有证据新鲜度预算同一边界)。
	// 带 save-receipt 的续做腿与已发布目标的核实 ACK 腿不重判、不预留
	// ——那是已过闸效果的恢复,不是新写入(与 batch/upload 裁决腿同契约)。
	quotaHolder := ids.NewUID("qtr-")
	var quotaRelease func()
	observedSettles := false
	defer func() {
		if quotaRelease != nil && !observedSettles {
			quotaRelease()
		}
	}()
	if receipt.UID == "" {
		var err error
		quotaRelease, err = quotaReserve(ctx, QuotaWrite{
			DestAbs:        destAbs,
			Principal:      m.Principal,
			RequestedBytes: result.Size,
			Holder:         quotaHolder,
		})
		if err != nil {
			return err
		}
		parent := path.Dir(m.Output.Path)
		if parent == "." {
			parent = ""
		}
		parentInfo, present, err := dest.Stat(parent)
		if err != nil || !present || !parentInfo.IsDir {
			if err != nil {
				return err
			}
			return errs.E(errs.CodeNotFound, "files: archive destination parent is not a directory")
		}
		staging, closeStage, err := ensureReservedRoot(dest.Path(), stagingNamespace)
		if err != nil {
			return err
		}
		defer closeStage()
		if err := staging.mkdirAllWrite([]string{m.UID}, 0o700); err != nil {
			return err
		}
		stageRel := m.UID + "/archive.bin"
		staged, err := staging.probe(stageRel)
		if err != nil {
			return errs.E(errs.CodeOperationUncertain, "files: archive staging name cannot be observed before creation")
		}
		// naslo-i3wz(a): 拷贝后、save-receipt 落盘前中断会在保留段留下无
		// receipt 的自身工件——先算 digest:等于 result.SHA256 则补 receipt
		// 继续发布;不等则删除重建。保留段(.naslo-staging)是进程私有
		// 证据区、数据面不可见(model.go stagingNamespace),清除不触及
		// 用户数据;digest 证不出的内容一律按非自身工件处理,不 fail-open
		// 信任。
		adopted := false
		if staged.Present {
			if staged.Mode&unix.S_IFMT == unix.S_IFREG {
				digest, size, _, derr := digestAnchored(ctx, staging, stageRel)
				adopted = derr == nil && digest == result.SHA256 && size == result.Size
			}
			if !adopted {
				budget := maxRecursiveDeleteEntries
				if rerr := removeTreeAnchored(staging, stageRel, &budget); rerr != nil {
					return errs.E(errs.CodeOperationUncertain, "files: unreceipted archive staging could not be cleared for regeneration")
				}
				if ferr := staging.fsyncDirRel(m.UID); ferr != nil {
					return errs.E(errs.CodeOperationUncertain, "files: cleared archive staging durability is unproven")
				}
			}
		}
		if adopted {
			receipt = archiveSaveReceipt{UID: m.UID, RootID: m.Output.RootID, RootDev: dest.Identity().Dev, RootIno: dest.Identity().Ino,
				Path: m.Output.Path, Identity: staged.ID, Size: result.Size, SHA256: result.SHA256}
			if err := writeArchiveJSONExclusive(receiptPath, receipt); err != nil {
				return errs.E(errs.CodeOperationUncertain, "files: staged archive lacks a durable publish receipt")
			}
			if err := syncArchiveDir(spoolDir); err != nil {
				return errs.E(errs.CodeOperationUncertain, "files: staged archive receipt durability is unproven")
			}
		} else {
			dir, werr := staging.walkWrite([]string{m.UID})
			if werr != nil {
				return werr
			}
			fd, _, oerr := staging.openLeaf(dir, "archive.bin", unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600)
			_ = dir.Close()
			if oerr != nil {
				return oerr
			}
			out := os.NewFile(uintptr(fd), stageRel)
			in, ierr := os.Open(filepath.Join(spoolDir, "archive"))
			if ierr != nil {
				_ = out.Close()
				return ierr
			}
			_, copyErr := io.Copy(out, in)
			inErr := in.Close()
			syncErr := out.Sync()
			closeErr := out.Close()
			if copyErr != nil || inErr != nil || syncErr != nil || closeErr != nil {
				return errors.Join(copyErr, inErr, syncErr, closeErr)
			}
			if ferr := staging.fsyncDirRel(m.UID); ferr != nil {
				return ferr
			}
			probe, perr := staging.probe(stageRel)
			if perr != nil || !probe.Present || probe.Mode&unix.S_IFMT != unix.S_IFREG {
				return errs.E(errs.CodeOperationUncertain, "files: staged save archive cannot be observed")
			}
			receipt = archiveSaveReceipt{UID: m.UID, RootID: m.Output.RootID, RootDev: dest.Identity().Dev, RootIno: dest.Identity().Ino,
				Path: m.Output.Path, Identity: probe.ID, Size: result.Size, SHA256: result.SHA256}
			if werr := writeArchiveJSONExclusive(receiptPath, receipt); werr != nil {
				return errs.E(errs.CodeOperationUncertain, "files: staged archive lacks a durable publish receipt")
			}
			if serr := syncArchiveDir(spoolDir); serr != nil {
				return errs.E(errs.CodeOperationUncertain, "files: staged archive receipt durability is unproven")
			}
		}
	}
	staging, closeStage, err := ensureReservedRoot(dest.Path(), stagingNamespace)
	if err != nil {
		return errs.E(errs.CodeOperationUncertain, "files: cannot reopen archive staging root")
	}
	defer closeStage()
	stageRel := m.UID + "/archive.bin"
	if staged, err := staging.probe(stageRel); err != nil {
		return errs.E(errs.CodeOperationUncertain, "files: archive staging evidence cannot be observed")
	} else if staged.Present {
		if !staged.ID.equal(receipt.Identity) {
			return errs.E(errs.CodeOperationUncertain, "files: archive staging identity differs from its publish receipt")
		}
		digest, size, stagedID, err := digestAnchored(ctx, staging, stageRel)
		if err != nil || digest != result.SHA256 || size != result.Size || !stagedID.equal(receipt.Identity) {
			return errs.E(errs.CodeOperationUncertain, "files: archive staging content differs from its publish receipt")
		}
		id, err := dest.publishFrom(staging, stageRel, m.Output.Path, m.UID)
		if err != nil {
			if publishApplied(err) {
				return errs.E(errs.CodeOperationUncertain, "files: archive destination is visible but durability is unproven")
			}
			if errors.Is(err, errTargetOccupied) {
				return errs.E(errs.CodeOperationUncertain, "files: archive destination became occupied during publish")
			}
			return err
		}
		if !id.SameObject(receipt.Identity) {
			return errs.E(errs.CodeOperationUncertain, "files: archive publish identity differs from its receipt")
		}
	} else {
		return errs.E(errs.CodeOperationUncertain, "files: saved archive is absent from both staging and destination")
	}
	digest, size, id, err := digestAnchored(ctx, dest, m.Output.Path)
	if err != nil || digest != result.SHA256 || size != result.Size || !id.SameObject(receipt.Identity) {
		return errs.E(errs.CodeOperationUncertain, "files: saved archive identity or digest could not be verified")
	}
	// 写后台账校准(naslo-e0p4;j00j 裁决:du 观察移出请求路径):发布核
	// 实后触发一次;装配只做归因/记账/预留结算并唤醒 walker,不等待走树,
	// 失败由装配留痕,不翻转已落地写入的结局。已发布目标的核实 ACK 腿在
	// 上方早退,不重复触发。预留结算(naslo-vgqt):携请求内键,归因完成
	// 即归还。USER 层写面台账同腿结算记账(naslo-ii0m):发布身份/尺寸已
	// 逐字节核实(result.Size),按主体记账。
	observedSettles = true
	quotaRecordWriteUsage(ctx, QuotaWrite{DestAbs: destAbs,
		Principal: m.Principal, RequestedBytes: result.Size, Holder: quotaHolder})
	s.notifySaved(m.Output)
	return nil
}

func (s *ArchiveService) notifySaved(output ArchiveOutput) {
	if s.changed == nil {
		return
	}
	parent := path.Dir(output.Path)
	if parent == "." {
		parent = ""
	}
	s.changed.PublishFileChanged(output.RootID, parent)
}

// writeArchiveJSONExclusive 落一份私有 JSON 收据:唯一暂存名写全量并
// fsync 后,以 renameat2(RENAME_NOREPLACE) 原子发布到最终名(writeArchiveReceipt
// 同款姿势)。最终名因此只会出现完整内容——并发读者(readOperationID、
// existingSubmission)永不可能观察到 create 与写内容之间的 0 字节窗口
// (naslo-8p6e:修前 O_EXCL 直接建最终名,Submit 与 claim loop 派发的
// handle 两写者在高载下撞进该窗口,同值收敛被误判 unsafe/UNCERTAIN)。
// 并发同值写者对各自持有私有暂存名,发布时恰好一个 rename 成功,另一个
// 撞 EEXIST 由调用方的核实腿收敛。包级 var 是测试缝(naslo-i3wz:按目标
// 文件名注入 save-receipt 写失败,确定性复现「staging 拷贝后、receipt
// 落盘前」的中断窗口;hashArchiveFile 同款形状),生产形状唯一。
var writeArchiveJSONExclusive = func(file string, value any) error {
	b, err := json.Marshal(value)
	if err != nil {
		return err
	}
	dir := filepath.Dir(file)
	tmp, err := os.CreateTemp(dir, filepath.Base(file)+".tmp-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	_, werr := tmp.Write(b)
	serr := tmp.Sync()
	cerr := tmp.Close()
	if werr != nil || serr != nil || cerr != nil {
		_ = os.Remove(tmpName)
		return errors.Join(werr, serr, cerr)
	}
	if err := renameArchiveJSONExclusive(unix.AT_FDCWD, tmpName, unix.AT_FDCWD, file, unix.RENAME_NOREPLACE); err != nil {
		_ = os.Remove(tmpName)
		return err
	}
	return nil
}

// renameArchiveJSONExclusive 是 writeArchiveJSONExclusive 的发布边界
// (内容已在暂存名落盘、最终名尚未可见)。包级 var 是测试缝
// (writefs.go fsync 缝同款形状),生产形状唯一:测试在此钉「发布前
// 最终名不可观察」的原子性边界。naslo-8p6e。
var renameArchiveJSONExclusive = unix.Renameat2

// kernelAsk 是成员级路径粒度的内核问询(naslo-df5ix,归档构建面):对
// 钉扎根的绑定路径按装配内核腿同款 join 形状做一次 faccessat——根身份
// 逐请求重钉(roots.go),Path() 即本次请求的绑定事实,join 与装配
// contentcore 内核腿逐字同形状。ProvenNo = typed 拒绝;Unknown(ENOENT/
// ELOOP/EIO)= 证据通道没产结果,fail-closed 拒绝不判定(三态不冒充)。
// 读归档是「对象必须存在」的读意图,mode 恒 read。
func kernelAsk(root *Root, rel string, mode faccess.Mode) error {
	if rel == "" {
		return nil
	}
	abs := filepath.Join(root.Path(), filepath.FromSlash(rel))
	verdict, detail := faccess.Access(abs, mode)
	switch verdict {
	case faccess.ProvenYes:
		return nil
	case faccess.ProvenNo:
		return errs.E(errs.CodePermissionDenied,
			"files: archive authorization refused (the kernel denies the access)",
			"path", rel)
	default:
		return errs.E(errs.CodePermissionDenied,
			"files: archive authorization could not obtain a kernel verdict (fail-closed)",
			"path", rel, "detail", detail)
	}
}
