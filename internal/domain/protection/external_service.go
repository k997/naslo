package protection

// external_service.go — 外部仓库登记面的服务动词(naslo-dpt.4):
// 接线纪律、登记(验证先行)、验证刷新、停止管理、只读浏览。
// 恢复出口在 external_restore.go。
//
// 纪律落点:
//
//   - 接线纪律与 EnableSnapshots 同款:必须在 RegisterKinds 之前,重复
//     接线是接线 bug typed 拒绝;三个端口(nil 拒绝)缺一不可——能力
//     不完整就拒绝,不伪造入口(discipline 7)。未接线装配的全部动词
//     typed EXTERNAL_UNSUPPORTED + reason 逐字(诚实降级)。
//   - 登记门序(probe-then-register):引擎词 → 形状(位置/凭据,与
//     restic.Config 同语法)→ 去重 → 真会话打开(系列锁)→ 真验证
//     读回 → 密封 → 落账 → 读回复核(写后必观察)。验证失败不登记:
//     只登记可理解并可用部分;密封失败不登记(不能诚实保管凭据就
//     不接管用户的仓库位置)。
//   - 形状门在任何副作用之前:门序失败的装配零会话、零密封、零行
//     (钉测 TestExternalRegisterShapeGatesBeforeAnyEffect)。
//   - 浏览是纯读投影:每次都从引擎自己的清单读回重新推导,本域不
//     镜像外部仓库的任何台账;symlink 等特殊节点不投影但计数(诚实
//     降级:视图声明自己没展示什么)。
//   - 凭据只过密封端口一次(登记);验证刷新/浏览/恢复一律 Open。
//     材料永不进登记行、错误、日志(canary 钉测)。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
)

const externalCredentialEnvelopePrefix = "\x00naslo.external-repo-credentials.v1\x00"

// EnableExternalRepos wires the external-repository ports. Must precede
// RegisterKinds (dpt.1 EnableSnapshots 同款接线纪律);a nil port is a
// wiring bug — absence is expressed by NOT calling this, and the face
// answers the typed disabled state.
func (s *Service) EnableExternalRepos(engine ExternalRepoEngine, secrets SecretSealer, store ExternalRepoStore) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if engine == nil || secrets == nil || store == nil {
		return errs.E(errs.CodeInternal, "protection: external repos wiring requires engine, sealer and store (nil 是接线 bug,不用 nil 表达缺席)")
	}
	if s.externalWired {
		return errs.E(errs.CodeInternal, "protection: external repos are already wired")
	}
	if s.runner != nil {
		return errs.E(errs.CodeInternal, "protection: EnableExternalRepos must precede RegisterKinds")
	}
	s.externalEngine = engine
	s.externalSecrets = secrets
	s.externalStore = store
	s.externalWired = true
	return nil
}

// externalWiring returns the current ports (nil = unwired).
func (s *Service) externalWiring() (ExternalRepoEngine, SecretSealer, ExternalRepoStore) {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.externalWired {
		return nil, nil, nil
	}
	return s.externalEngine, s.externalSecrets, s.externalStore
}

// externalUnwired is the typed disabled-state refusal with its reason word.
func externalUnwired() error {
	return errs.E(CodeExternalUnsupported,
		"external backup repositories are not available: no engine is wired",
		"reason", ReasonExternalNoEngine)
}

// RegisterExternalSpec is the registration input. Password crosses ONCE
// (the registration flow seals it and never retains it).
type RegisterExternalSpec struct {
	Engine   string
	Location string
	Password string
}

// RegisterExternalRepo registers an EXTERNAL repository the user already
// holds: verify-first (a real engine read-back), seal the password behind
// a reference, land the row, and read it back (写后必观察). 登记不产生
// 任何捕获/清理授权——仓库的保留策略与维护归用户。
func (s *Service) RegisterExternalRepo(ctx context.Context, engine, location, password string, caller ...ExternalRepoAuditContext) (ExternalRepoEntry, error) {
	return s.RegisterExternalRepoWithCredentials(ctx, engine, location, ExternalRepoCredentials{Password: password}, caller...)
}

// RegisterExternalRepoWithCredentials registers an external repository using
// the minimum credentials required for its location. S3 credentials are
// sealed together with the restic password and never stored in the registry.
func (s *Service) RegisterExternalRepoWithCredentials(ctx context.Context, engine, location string, credentials ExternalRepoCredentials, caller ...ExternalRepoAuditContext) (ExternalRepoEntry, error) {
	ext, secrets, store := s.externalWiring()
	if ext == nil {
		return ExternalRepoEntry{}, externalUnwired()
	}
	switch engine {
	case ExternalEngineRestic:
	default:
		return ExternalRepoEntry{}, errs.E(CodeExternalUnsupported,
			fmt.Sprintf("external engine %q is not available; only registered, verified backends are served", engine),
			"engine", engine, "reason", ReasonExternalEngineWordUnsupported)
	}
	if err := validateExternalLocation(location); err != nil {
		return ExternalRepoEntry{}, err
	}
	if err := validateExternalCredentials(location, credentials); err != nil {
		return ExternalRepoEntry{}, err
	}

	// 去重先行(同一真实仓库只登记一份;错误早于一切副作用)。
	rows, err := store.List(ctx)
	if err != nil {
		return ExternalRepoEntry{}, err
	}
	for _, row := range rows {
		if row.Engine == engine && row.Location == location {
			return ExternalRepoEntry{}, errs.E(errs.CodeAlreadyExists,
				"this repository is already registered", "location", location, "engine", engine)
		}
	}

	// 真会话 + 真验证(probe-then-register):series lock rides the open;
	// the verify read-back is the observation the row records.
	session, err := ext.OpenExternalSession(ctx, location, credentials)
	if err != nil {
		return ExternalRepoEntry{}, fmt.Errorf("protection: external repo open %s: %w", location, err)
	}
	facts, err := session.Verify(ctx)
	if err != nil {
		return ExternalRepoEntry{}, fmt.Errorf("protection: external repo verify %s: %w", location, err)
	}
	if facts.RepoID == "" {
		// 无身份的验证读回不是验证(no-false-completion):登记行不收
		// 匿名仓库。
		return ExternalRepoEntry{}, errs.E(errs.CodeDependencyBlocked,
			"the repository verification produced no repository id; the registration is refused",
			"location", location)
	}

	// 密封:材料只在此刻穿越一次;密封失败 = 不能诚实保管凭据 = 不登记。
	secretMaterial, err := sealableExternalCredentials(location, credentials)
	if err != nil {
		return ExternalRepoEntry{}, err
	}
	ref, err := secrets.Seal(ctx, ExternalSecretPurpose, secretMaterial)
	zeroExternalSecret(secretMaterial)
	if err != nil {
		return ExternalRepoEntry{}, fmt.Errorf("protection: external repo secret seal %s: %w", location, err)
	}

	now := time.Now()
	entry := ExternalRepoEntry{
		UID:            ids.NewUID("xrp-"),
		Engine:         engine,
		Location:       location,
		SecretRef:      ref,
		Observed:       facts,
		RegisteredAt:   now,
		LastVerifiedAt: now,
	}
	if err := store.Put(ctx, entry, externalRepoAuditContext(caller, externalRepoAuditActionRegister)); err != nil {
		return ExternalRepoEntry{}, err
	}
	// 写后必观察:the row is re-read from the store; a registry that
	// cannot serve back what it accepted refuses the registration.
	stored, err := store.Get(ctx, entry.UID)
	if err != nil {
		return ExternalRepoEntry{}, fmt.Errorf("protection: external repo registration read-back: %w", err)
	}
	// 比较走 .Equal 语义(externalRepoEntriesEqual):time.Now() 携带单调钟,
	// 持久化往返剥除之——== 会把真成功误判为行漂移,登记面整面瘫痪
	// (naslo-pah③,SQLite store 的同款陷阱已在其实现侧成文)。
	if !externalRepoEntriesEqual(stored, entry) {
		return ExternalRepoEntry{}, errs.E(errs.CodeInternal,
			"external repo registration read-back disagrees with the accepted row; refusing",
			"uid", entry.UID)
	}
	return stored, nil
}

// ListExternalRepos reads every registration. The sealed credential
// reference remains inside the domain and is absent from public projections.
func (s *Service) ListExternalRepos(ctx context.Context) ([]ExternalRepoEntry, error) {
	_, _, store := s.externalWiring()
	if store == nil {
		return nil, externalUnwired()
	}
	return store.List(ctx)
}

// GetExternalRepo reads one registration.
func (s *Service) GetExternalRepo(ctx context.Context, uid string) (ExternalRepoEntry, error) {
	_, _, store := s.externalWiring()
	if store == nil {
		return ExternalRepoEntry{}, externalUnwired()
	}
	return store.Get(ctx, uid)
}

// VerifyExternalRepo re-runs the real engine verification against a
// registration and lands the refreshed observation (验证刷新是观察动作:
// 读回失败原样上抛,登记行不变——观察失败不是观察结果)。
func (s *Service) VerifyExternalRepo(ctx context.Context, uid string, caller ...ExternalRepoAuditContext) (ExternalRepoEntry, error) {
	_, secrets, store := s.externalWiring()
	if store == nil {
		return ExternalRepoEntry{}, externalUnwired()
	}
	entry, err := store.Get(ctx, uid)
	if err != nil {
		return ExternalRepoEntry{}, err
	}
	session, err := s.openEntrySession(ctx, secrets, entry)
	if err != nil {
		return ExternalRepoEntry{}, err
	}
	facts, err := session.Verify(ctx)
	if err != nil {
		return ExternalRepoEntry{}, fmt.Errorf("protection: external repo re-verify %s: %w", entry.Location, err)
	}
	entry.Observed = facts
	entry.LastVerifiedAt = time.Now()
	if err := store.Put(ctx, entry, externalRepoAuditContext(caller, externalRepoAuditActionVerify)); err != nil {
		return ExternalRepoEntry{}, err
	}
	return entry, nil
}

// DeleteExternalRepo stops managing an external repository: the row and the
// sealed credential envelope it minted go together in one transaction (行与
// 信封同生共死,naslo-iwjf;「停止管理后信封滞留」的旧边界由本票收回),
// while the user's repository itself is never touched (失去合格性不产生
// 对仓库本体的删除授权;密封信封是本域登记时铸出的自有数据,随行销毁).
func (s *Service) DeleteExternalRepo(ctx context.Context, uid string, caller ...ExternalRepoAuditContext) error {
	_, _, store := s.externalWiring()
	if store == nil {
		return externalUnwired()
	}
	return store.Delete(ctx, uid, externalRepoAuditContext(caller, externalRepoAuditActionRemove))
}

// ListExternalSnapshots reads the repository's snapshot list through a
// fresh engine session (后端真相在仓库,本域零镜像).
func (s *Service) ListExternalSnapshots(ctx context.Context, uid string) ([]ExternalSnapshot, error) {
	_, secrets, store := s.externalWiring()
	if store == nil {
		return nil, externalUnwired()
	}
	entry, err := store.Get(ctx, uid)
	if err != nil {
		return nil, err
	}
	session, err := s.openEntrySession(ctx, secrets, entry)
	if err != nil {
		return nil, err
	}
	snaps, err := session.ListSnapshots(ctx)
	if err != nil {
		return nil, fmt.Errorf("protection: external repo snapshots %s: %w", entry.Location, err)
	}
	return snaps, nil
}

// ReadExternalEntries is the read-only browse projection: the nodes of one
// snapshot's inventory served as a directory listing of the snapshot-
// absolute path `dir` ("" = the snapshot's top level). Non-file/dir nodes
// under `dir` are COUNTED (returned) and never projected — the view
// declares what it does not show (诚实降级,不静默消失). A file addressed
// exactly returns its single node (dpt.1 同款). Absent paths are typed
// NOT_FOUND; relative or escaping addresses are typed refusals.
func (s *Service) ReadExternalEntries(ctx context.Context, uid, snapshotID, dir string) ([]ExternalEntry, int, error) {
	_, secrets, store := s.externalWiring()
	if store == nil {
		return nil, 0, externalUnwired()
	}
	entry, err := store.Get(ctx, uid)
	if err != nil {
		return nil, 0, err
	}
	if err := validateExternalBrowseDir(dir); err != nil {
		return nil, 0, err
	}
	session, err := s.openEntrySession(ctx, secrets, entry)
	if err != nil {
		return nil, 0, err
	}
	nodes, err := session.Inventory(ctx, snapshotID)
	if err != nil {
		return nil, 0, fmt.Errorf("protection: external repo inventory %s: %w", snapshotID, err)
	}
	return projectExternalBrowse(nodes, dir)
}

// openEntrySession resolves a registration's sealed credentials and opens one
// engine session. The material lives only inside this call frame; errors
// carry the location, never the material.
func (s *Service) openEntrySession(ctx context.Context, secrets SecretSealer, entry ExternalRepoEntry) (ExternalRepoSession, error) {
	ext, _, _ := s.externalWiring()
	if ext == nil || secrets == nil {
		return nil, externalUnwired()
	}
	if entry.SecretRef == "" {
		return nil, errs.E(errs.CodeDependencyBlocked,
			"the registration carries no sealed credential reference; re-register the repository",
			"uid", entry.UID)
	}
	secretMaterial, err := secrets.Open(ctx, entry.SecretRef, ExternalSecretPurpose)
	if err != nil {
		return nil, fmt.Errorf("protection: external repo credential open %s: %w", entry.Location, err)
	}
	credentials, err := unsealExternalCredentials(entry.Location, secretMaterial)
	zeroExternalSecret(secretMaterial)
	if err != nil {
		return nil, errs.E(errs.CodeDependencyBlocked,
			"the sealed external repository credentials are invalid; re-register the repository",
			"uid", entry.UID)
	}
	session, err := ext.OpenExternalSession(ctx, entry.Location, credentials)
	credentials.Password = ""
	credentials.S3AccessKeyID = ""
	credentials.S3SecretKey = ""
	if err != nil {
		return nil, fmt.Errorf("protection: external repo open %s: %w", entry.Location, err)
	}
	return session, nil
}

// validateExternalLocation pins the location grammar (restic.Config 同一套
// 词汇:绝对本地路径、sftp: URI 或 s3: URI;flag-shaped/NUL/超预算 typed 拒绝).
func validateExternalLocation(location string) error {
	switch {
	case location == "":
		return errs.E(errs.CodeSchemaInvalid, "external repository requires its location")
	case strings.HasPrefix(location, "-"):
		return errs.E(errs.CodeSchemaInvalid, "external repository location must not be flag-shaped", "location", location)
	case strings.ContainsRune(location, 0):
		return errs.E(errs.CodeSchemaInvalid, "external repository location must not contain NUL")
	case len(location) > maxPathBudget:
		return errs.E(errs.CodeSchemaInvalid, "external repository location exceeds the 4096-byte budget")
	case !strings.HasPrefix(location, "/") && !strings.HasPrefix(location, "sftp:") && !strings.HasPrefix(location, "s3:"):
		return errs.E(errs.CodeSchemaInvalid,
			"external repository location must be an absolute local path, an sftp: URI or an s3: URI", "location", location)
	}
	return nil
}

func validateExternalCredentials(location string, credentials ExternalRepoCredentials) error {
	if err := validateExternalPassword(credentials.Password); err != nil {
		return err
	}
	if strings.HasPrefix(location, "s3:") {
		switch {
		case credentials.S3AccessKeyID == "" || credentials.S3SecretKey == "":
			return errs.E(errs.CodeSchemaInvalid, "an s3: external repository requires its access key id and secret access key")
		case len(credentials.S3AccessKeyID) > 255 || strings.ContainsAny(credentials.S3AccessKeyID, "\x00\n\r \t"):
			return errs.E(errs.CodeSchemaInvalid, "the external repository S3 access key id has an invalid shape")
		case len(credentials.S3SecretKey) > 255 || strings.ContainsAny(credentials.S3SecretKey, "\x00\n\r"):
			return errs.E(errs.CodeSchemaInvalid, "the external repository S3 secret access key has an invalid shape")
		}
		return nil
	}
	if credentials.S3AccessKeyID != "" || credentials.S3SecretKey != "" {
		return errs.E(errs.CodeSchemaInvalid, "S3 credentials are only valid for an s3: external repository")
	}
	return nil
}

func sealableExternalCredentials(location string, credentials ExternalRepoCredentials) ([]byte, error) {
	if !strings.HasPrefix(location, "s3:") {
		return []byte(credentials.Password), nil
	}
	encoded, err := json.Marshal(credentials)
	if err != nil {
		return nil, errs.E(errs.CodeInternal, "external repository credentials could not be sealed")
	}
	return append([]byte(externalCredentialEnvelopePrefix), encoded...), nil
}

func unsealExternalCredentials(location string, sealed []byte) (ExternalRepoCredentials, error) {
	if !strings.HasPrefix(location, "s3:") {
		credentials := ExternalRepoCredentials{Password: string(sealed)}
		return credentials, validateExternalCredentials(location, credentials)
	}
	prefix := []byte(externalCredentialEnvelopePrefix)
	if !bytes.HasPrefix(sealed, prefix) {
		return ExternalRepoCredentials{}, fmt.Errorf("missing S3 credential envelope")
	}
	var credentials ExternalRepoCredentials
	if err := json.Unmarshal(sealed[len(prefix):], &credentials); err != nil {
		return ExternalRepoCredentials{}, fmt.Errorf("malformed S3 credential envelope")
	}
	if err := validateExternalCredentials(location, credentials); err != nil {
		return ExternalRepoCredentials{}, err
	}
	return credentials, nil
}

func zeroExternalSecret(secret []byte) {
	for i := range secret {
		secret[i] = 0
	}
}

// validateExternalPassword pins the credential shape (restic env 通道同款:
// 非空、无 NUL、无换行). The value itself is never echoed.
func validateExternalPassword(password string) error {
	switch {
	case password == "":
		return errs.E(errs.CodeSchemaInvalid, "external repository requires its password")
	case strings.ContainsRune(password, 0):
		return errs.E(errs.CodeSchemaInvalid, "external repository password must not contain NUL bytes")
	case strings.ContainsRune(password, '\n'):
		return errs.E(errs.CodeSchemaInvalid, "external repository password must not contain newline bytes")
	}
	return nil
}

// validateExternalBrowseDir pins the browse address grammar: "" (top) or a
// snapshot-ABSOLUTE path. The snapshot's own path words are absolute
// (real restic ls, pinned by the vertical); a relative address is outside
// the vocabulary, not a silent miss.
func validateExternalBrowseDir(dir string) error {
	if dir == "" {
		return nil
	}
	switch {
	case !strings.HasPrefix(dir, "/"):
		return errs.E(errs.CodeSchemaInvalid, "browse addresses are snapshot-absolute paths", "path", dir)
	case strings.HasPrefix(dir, "-"):
		return errs.E(errs.CodeSchemaInvalid, "browse address must not be flag-shaped", "path", dir)
	case strings.ContainsRune(dir, 0):
		return errs.E(errs.CodeSchemaInvalid, "browse address must not contain NUL")
	case len(dir) > maxPathBudget:
		return errs.E(errs.CodeSchemaInvalid, "browse address exceeds the 4096-byte budget")
	case dir == "." || dir == ".." || strings.HasPrefix(dir, "../") ||
		strings.Contains(dir, "/../") || strings.HasSuffix(dir, "/..") ||
		strings.Contains(dir, "/./"):
		return errs.E(errs.CodeSchemaInvalid, "browse address must not traverse", "path", dir)
	}
	return nil
}

// projectExternalBrowse derives the listing of `dir` from the engine's own
// inventory. The tree is derived from the inventory's absolute paths
// (ancestors included — restic 0.19.1 emits the ancestor chain, 竖切钉死):
//   - dir == "" serves the first path segment of every root;
//   - a file addressed exactly serves its single node;
//   - a directory (observed or structural ancestor) serves its children;
//   - an address matching nothing is typed NOT_FOUND.
//
// Non-file/dir nodes under the listing are counted (skipped) and never
// projected; a "/" inventory node is pure structure and never served.
func projectExternalBrowse(nodes []ExternalNode, dir string) ([]ExternalEntry, int, error) {
	// dirSet holds every directory path the inventory implies (observed dir
	// nodes plus structural ancestors); files keyed by their parent.
	dirSet := map[string]bool{}
	type fileNode struct {
		size int64
		typ  string
	}
	files := map[string]fileNode{}
	dirs := map[string]bool{} // observed dir nodes (projected type "dir")
	for _, n := range nodes {
		if n.Path == "/" {
			continue // the filesystem root node is pure structure
		}
		if !strings.HasPrefix(n.Path, "/") {
			return nil, 0, errs.E(errs.CodeSchemaInvalid,
				"the engine inventory carries a non-absolute path; the read-back is unusable",
				"path", n.Path)
		}
		switch n.Type {
		case "file":
			files[n.Path] = fileNode{size: n.Size, typ: n.Type}
		case "dir":
			dirs[n.Path] = true
		default:
			// Special nodes (symlink, dev, ...) are real inventory facts the
			// browse face does not project; they still imply their ancestors.
		}
		// Every node implies its ancestor chain (structural directories).
		for p := filepath.Dir(n.Path); strings.HasPrefix(p, "/") && p != "/"; p = filepath.Dir(p) {
			dirSet[p] = true
		}
	}
	for p := range dirs {
		dirSet[p] = true
	}

	if dir == "" || dir == "/" {
		// Top level (both the empty address and the filesystem root — the
		// forest's common ancestor): the distinct first segments of every
		// root in the tree.
		roots := map[string]bool{}
		for p := range dirSet {
			seg := strings.SplitN(strings.TrimPrefix(p, "/"), "/", 2)[0]
			roots["/"+seg] = true
		}
		out := make([]ExternalEntry, 0, len(roots))
		for r := range roots {
			out = append(out, ExternalEntry{Name: strings.TrimPrefix(r, "/"), Path: r, Type: "dir"})
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
		return out, 0, nil
	}

	// A file addressed exactly: single node.
	if f, ok := files[dir]; ok {
		return []ExternalEntry{{Name: filepath.Base(dir), Path: dir, Type: f.typ, Size: f.size}}, 0, nil
	}
	// A directory: its children (observed or structural), plus the skipped
	// count of non-projectable nodes living directly under it.
	if dirSet[dir] {
		childDirs := map[string]bool{}
		for p := range dirSet {
			parent := filepath.Dir(p)
			if parent == dir && p != dir {
				childDirs[p] = true
			}
		}
		out := make([]ExternalEntry, 0, len(childDirs))
		for p := range childDirs {
			out = append(out, ExternalEntry{Name: filepath.Base(p), Path: p, Type: "dir"})
		}
		skipped := 0
		for p, f := range files {
			if filepath.Dir(p) == dir {
				out = append(out, ExternalEntry{Name: filepath.Base(p), Path: p, Type: f.typ, Size: f.size})
			}
		}
		for _, n := range nodes {
			if n.Path != "/" && filepath.Dir(n.Path) == dir && n.Type != "file" && n.Type != "dir" {
				skipped++
			}
		}
		sort.Slice(out, func(i, j int) bool { return out[i].Path < out[j].Path })
		return out, skipped, nil
	}
	return nil, 0, errs.E(errs.CodeNotFound,
		"the snapshot inventory carries no such path", "path", dir)
}
