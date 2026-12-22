package protection

// fixture_test.go — 域级测试基座:克隆的控制库(testutil 基线克隆,
// persistence.md §7)+ 真 operation runner + 假引擎(表驱动场景注入)。
// 真二进制的竖切在 vertical_test.go:同样的端口形状,适配真 restic。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// fakeEngine implements the Engine port over an in-memory "repository":
// tag → snapshot ids (a list models read-back ambiguity) + the full
// present-id set. Scripted failure modes cover the typed tree legs; the
// manifest digest is a deterministic derivation of (tag, id) so anchored
// re-verification is provable.
//
// naslo-lrj.3 adds the manifest registry (registerManifest: the anchored
// items behind one (tag,id), digested over the canonical document — the
// same shape the real provider derives) and the two attack/scripting
// faces the restore/verify pins need:
//
//   - swapManifest injects a SECOND manifest for the same (tag,id) — the
//     NX-0307 derivation→execution swap window as a fixture;
//   - restoreGate parks an extraction call (RestoreItem, or RestoreItems'
//     per-include materialization) by include path until released — the
//     deterministic mid-run interruption point;
//   - restoreLog records extraction calls per include, both verbs (the
//     "已发布 item 跳过" proof reads the log: a resumed run must not
//     re-extract published items); restoreBatches counts batch spawns.
type fakeEngine struct {
	mu      sync.Mutex
	byTag   map[string][]string
	present map[string]bool

	// repoLocation is the engine's disclosed repository location
	// (naslo-mjeb): the zero value "" models an engine that does NOT
	// disclose (空串默认) — the isolation gates must fail closed on it;
	// the fixture wires fixtureEngineRepo as the default wired world.
	repoLocation string

	captures       int
	removedIDs     []string
	captureSources []string // naslo-dpt.8: the capture source of each attempt, in order

	captureBlock   chan struct{} // when set, Capture parks until closed/ctx done
	captureEntered chan struct{} // when set, closed when Capture reaches the gate (blockEntered 同族的确定性进入锚)
	captureErr     error
	captureFacts   CaptureFacts // extra fields for successful captures
	// acceptFailures is the remaining number of AcceptCapture calls answered
	// with a transient typed refusal (naslo-qyrd6: the acceptance leg fails
	// AFTER the snapshot landed — the orphan-snapshot pin's injection point).
	// The snapshot itself stays in byTag/present exactly as a real engine
	// would leave it.
	acceptFailures int
	removeErr      error           // returned verbatim (wrap ErrUncertain to script it)
	removeStill    []string        // ids that stay present after the remove
	presentDrop    map[string]bool // scripted external disappearance (pre-execution re-verify)

	manifests       map[string]AnchoredManifest // key: tag + "|" + id
	swapped         map[string]bool             // keys swapManifest has touched (attack marker)
	restoreGate     map[string]chan struct{}    // include path → park channel
	restoreLog      []string                    // extraction calls in order (per include, both verbs)
	restoreBatches  int                         // batch extraction spawns (the naslo-267 N→1 pin reads it)
	extractErr      error                       // returned by RestoreExtract verbatim (wrap ErrUncertain to script it)
	drillOpts       []string                    // RestoreExtract calls (drill face)
	dropStaged      map[string]bool             // rel paths the extraction silently omits (staged read-back mismatches)
	stagePrivileged map[string]os.FileMode      // rel path → scripted privileged staged mode (setuid/setgid legs)
	verifyErr       error                       // returned by VerifyAnchored verbatim (mechanism failure scripting)
	afterRestore    chan struct{}               // when set, batch extraction parks AFTER materializing (the deterministic swap window, restore_toctou_test.go)
	afterParked     chan struct{}               // signals the afterRestore park was reached
}

func newFakeEngine() *fakeEngine {
	return &fakeEngine{
		byTag:           map[string][]string{},
		present:         map[string]bool{},
		manifests:       map[string]AnchoredManifest{},
		swapped:         map[string]bool{},
		restoreGate:     map[string]chan struct{}{},
		stagePrivileged: map[string]os.FileMode{},
	}
}

func (f *fakeEngine) fakeDigest(tag, id string) string {
	sum := sha256.Sum256([]byte("fake-manifest|" + tag + "|" + id))
	return hex.EncodeToString(sum[:])
}

// RepositoryLocation 披露假引擎的仓库位置(naslo-mjeb):空串=不披露
// (零值默认),消费方按「无法证明」处理。
func (f *fakeEngine) RepositoryLocation() string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.repoLocation
}

func (f *fakeEngine) FindByTag(_ context.Context, tag string) (string, bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	ids := f.byTag[tag]
	switch len(ids) {
	case 0:
		return "", false, nil
	case 1:
		return ids[0], true, nil
	default:
		return "", false, errs.E(errs.CodeObservationStale,
			"fake: more than one snapshot carries the tag; the read-back is ambiguous", "tag", tag)
	}
}

func (f *fakeEngine) Capture(ctx context.Context, source, tag string) (CaptureFacts, error) {
	f.mu.Lock()
	if f.captureBlock != nil {
		ch := f.captureBlock
		f.mu.Unlock()
		if f.captureEntered != nil {
			// 进入锚在锁外关闸前发出:blockEntered 同族——测试据此
			// 证明 handler 已到达捕获闸(captureSources 在闸后才追加,
			// 追加日志锚不住停驻中的捕获)。
			close(f.captureEntered)
		}
		select {
		case <-ch:
		case <-ctx.Done():
			return CaptureFacts{}, ctx.Err()
		}
	} else {
		f.mu.Unlock()
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.captures++
	f.captureSources = append(f.captureSources, source)
	if f.captureErr != nil {
		return CaptureFacts{}, f.captureErr
	}
	id := fmt.Sprintf("%064d", f.captures) // monotone per-attempt counter: ids never collide
	f.byTag[tag] = append(f.byTag[tag], id)
	f.present[id] = true
	facts := f.captureFacts
	facts.SnapshotID = id
	if facts.SourceErrors {
		return facts, fmt.Errorf("%w: fake engine exit 3", ErrSourceErrors)
	}
	return facts, nil
}

func (f *fakeEngine) AcceptCapture(_ context.Context, tag, wantID string) (ReadbackFacts, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.acceptFailures > 0 {
		f.acceptFailures--
		// Transient mechanism failure: the snapshot EXISTS behind the tag
		// (the capture already landed it); only this read-back refuses.
		return ReadbackFacts{}, errs.E(errs.CodeServerBusy,
			"fake: acceptance read-back is temporarily unavailable")
	}
	ids := f.byTag[tag]
	if len(ids) != 1 || ids[0] != wantID {
		return ReadbackFacts{}, errs.E(errs.CodeObservationStale,
			"fake: acceptance read-back is absent or ambiguous", "tag", tag)
	}
	return ReadbackFacts{
		SnapshotID:     wantID,
		Root:           "/fake/source",
		ManifestDigest: f.fakeDigest(tag, wantID),
		Items:          3,
	}, nil
}

func (f *fakeEngine) VerifyAnchored(_ context.Context, tag, wantID, anchorDigest string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.verifyErr != nil {
		return f.verifyErr
	}
	ids := f.byTag[tag]
	if len(ids) != 1 || ids[0] != wantID {
		return errors.Join(ErrReadbackRefuted,
			errs.E(errs.CodeObservationStale, "fake: anchored read-back is absent or ambiguous"))
	}
	// Registry-anchored points digest over the manifest document; legacy
	// seeded points (retention fixtures) over the (tag,id) derivation.
	if m, ok := f.manifests[manifestKey(tag, wantID)]; ok {
		if f.manifestDigestLocked(m) != anchorDigest {
			return errors.Join(ErrReadbackRefuted,
				errs.E(errs.CodeObservationStale, "fake: anchored digest drift"))
		}
		return nil
	}
	if f.fakeDigest(tag, wantID) != anchorDigest {
		return errors.Join(ErrReadbackRefuted,
			errs.E(errs.CodeObservationStale, "fake: anchored digest drift"))
	}
	return nil
}

func (f *fakeEngine) PresentSnapshots(_ context.Context) (map[string]bool, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	out := make(map[string]bool, len(f.present))
	for id := range f.present {
		if f.presentDrop[id] {
			continue // scripted external disappearance (执行前重验 observes it)
		}
		out[id] = true
	}
	return out, nil
}

func (f *fakeEngine) Remove(_ context.Context, ids []string) (RemovalReceipt, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.removeErr != nil {
		return RemovalReceipt{}, f.removeErr
	}
	out := RemovalReceipt{}
	still := map[string]bool{}
	for _, id := range f.removeStill {
		still[id] = true
	}
	for _, id := range ids {
		if !f.present[id] {
			continue // already gone: the post-run re-list reports it removed
		}
		if still[id] {
			out.StillPresent = append(out.StillPresent, id)
			continue
		}
		delete(f.present, id)
		for tag, list := range f.byTag {
			kept := list[:0]
			for _, x := range list {
				if x != id {
					kept = append(kept, x)
				}
			}
			f.byTag[tag] = kept
		}
		out.Removed = append(out.Removed, id)
		f.removedIDs = append(f.removedIDs, id)
	}
	return out, nil
}

// seedArtifact pre-places an engine-side artifact (the adopt leg's input).
func (f *fakeEngine) seedArtifact(tag, id string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.byTag[tag] = append(f.byTag[tag], id)
	f.present[id] = true
}

// captureCount reports how many capture attempts the engine saw.
func (f *fakeEngine) captureCount() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.captures
}

// captureSourceLog snapshots the capture sources in call order (the
// naslo-dpt.8 view pin reads it: the capture source must be the snapshot
// read view when one was acquired, the live task source otherwise).
func (f *fakeEngine) captureSourceLog() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.captureSources...)
}

// removals reports the ids the engine actually forgot.
func (f *fakeEngine) removals() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.removedIDs...)
}

// --- naslo-lrj.3 restore/verify faces ------------------------------------

// manifestKey is the (tag,id) registry key.
func manifestKey(tag, id string) string { return tag + "|" + id }

// seedIDFor mints the deterministic-per-runKey fake snapshot id (restore
// fixtures derive the same id for the same runKey, so seeded artifacts and
// manifests stay addressable).
func (f *fakeEngine) seedIDFor(runKey string) string {
	sum := sha256.Sum256([]byte("fake-snapshot|" + runKey))
	return hex.EncodeToString(sum[:])
}

// registerManifest places the anchored items behind one (tag,id) and
// returns the digest of the canonical document — the caller anchors the
// ledger row to exactly this digest (the acceptance event, fake-shaped).
func (f *fakeEngine) registerManifest(tag, id, root string, items []ManifestItem) string {
	f.mu.Lock()
	defer f.mu.Unlock()
	m := AnchoredManifest{Root: root, Items: append([]ManifestItem(nil), items...)}
	f.manifests[manifestKey(tag, id)] = m
	return f.manifestDigestLocked(m)
}

// manifestDigestLocked digests the canonical document (callers hold mu).
func (f *fakeEngine) manifestDigestLocked(m AnchoredManifest) string {
	b, err := jsonx.CanonicalJSON(m)
	if err != nil {
		panic("fake: manifest is not canonicalizable: " + err.Error())
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

// swapManifest injects a DIFFERENT manifest behind the same (tag,id):
// the NX-0307 derivation→execution swap window as a fixture. The digest
// the ledger anchored now disagrees with everything this engine serves.
func (f *fakeEngine) swapManifest(tag, id string, items []ManifestItem) {
	f.mu.Lock()
	defer f.mu.Unlock()
	key := manifestKey(tag, id)
	m := f.manifests[key]
	m.Items = append([]ManifestItem(nil), items...)
	f.manifests[key] = m
	f.swapped[key] = true
}

// anchoredManifestLocked is the shared read-back leg (callers hold mu):
// exactly one snapshot for the tag, id equal to wantID, manifest known —
// or typed refusals carrying ErrReadbackRefuted (a read-back that
// COMPLETED and refuted the anchor — the concrete-evidence class; the
// mechanism class is plain errors).
func (f *fakeEngine) anchoredManifestLocked(tag, wantID, anchorDigest string) (AnchoredManifest, error) {
	ids := f.byTag[tag]
	if len(ids) != 1 || ids[0] != wantID {
		return AnchoredManifest{}, errors.Join(ErrReadbackRefuted,
			errs.E(errs.CodeObservationStale, "fake: anchored read-back is absent or ambiguous"))
	}
	m, ok := f.manifests[manifestKey(tag, wantID)]
	if !ok {
		return AnchoredManifest{}, errors.Join(ErrReadbackRefuted,
			errs.E(errs.CodeObservationStale, "fake: no manifest registered behind the tagged snapshot"))
	}
	if f.manifestDigestLocked(m) != anchorDigest {
		return AnchoredManifest{}, errors.Join(ErrReadbackRefuted,
			errs.E(errs.CodeObservationStale,
				"fake: anchored digest drift (the served manifest is not the anchored document)"))
	}
	return m, nil
}

// AnchoredItems is the item-returning read-back leg (naslo-lrj.3): the
// manifest is re-derived from THIS read and gated against the anchor —
// the swap window dies here.
func (f *fakeEngine) AnchoredItems(_ context.Context, tag, wantID, anchorDigest string) (AnchoredManifest, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.anchoredManifestLocked(tag, wantID, anchorDigest)
}

// setRestoreGate parks extraction calls (RestoreItem, and RestoreItems'
// per-include materialization) for include until the channel is closed or
// the ctx dies (the deterministic mid-run seal point — it lives inside the
// engine verb; the publish side has no hook).
func (f *fakeEngine) setRestoreGate(include string) chan struct{} {
	f.mu.Lock()
	defer f.mu.Unlock()
	ch := make(chan struct{})
	f.restoreGate[include] = ch
	return ch
}

// setAfterRestore arms the post-materialization park of the batch verb:
// RestoreItems materializes EVERY include, signals parked, and waits for
// the release (or ctx death). The deterministic swap window of
// restore_toctou_test.go: gate 已过、抽取已成、执行未返 — no sleeps, no
// racing.
func (f *fakeEngine) setAfterRestore() (parked chan struct{}, release chan struct{}) {
	f.mu.Lock()
	defer f.mu.Unlock()
	release = make(chan struct{})
	f.afterRestore = release
	f.afterParked = make(chan struct{})
	return f.afterParked, release
}

// restoreCalls snapshots the extraction log.
func (f *fakeEngine) restoreCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.restoreLog...)
}

// batchSpawns reports how many batch extraction spawns the engine saw
// (the naslo-267 spawn-count pin reads it: a full restore must land at 1).
func (f *fakeEngine) batchSpawns() int {
	f.mu.Lock()
	defer f.mu.Unlock()
	return f.restoreBatches
}

// drillCalls snapshots the RestoreExtract log.
func (f *fakeEngine) drillCalls() []string {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]string(nil), f.drillOpts...)
}

// materializeLocked writes the staged shape of one manifest item — the
// same layout the real engine produces (staging + root + rel; pinned by
// the real-binary probe: restic 0.19.1 restores the full absolute source
// path under the target).
func (f *fakeEngine) materializeLocked(staging string, m AnchoredManifest, rel string) error {
	if f.dropStaged[rel] {
		return nil // scripted silent omission: the engine writes NOTHING
	}
	for _, it := range m.Items {
		if it.RelativePath != rel {
			continue
		}
		p := filepath.Join(staging, m.Root, it.RelativePath)
		if it.Type == "dir" {
			return os.MkdirAll(p, 0o755)
		}
		if err := os.MkdirAll(filepath.Dir(p), 0o755); err != nil {
			return err
		}
		if err := os.WriteFile(p, bytes.Repeat([]byte("d"), int(it.Size)), 0o600); err != nil {
			return err
		}
		// stagePrivileged scripts "the snapshot carried privilege bits": the
		// staged inode gets the scripted (e.g. setuid) mode after the write —
		// the publish face must normalize before linking (NAMES_CONTENTS_ONLY).
		if mode, ok := f.stagePrivileged[it.RelativePath]; ok {
			return os.Chmod(p, mode)
		}
		return nil
	}
	return nil // a matchless include: the real engine exits 0 writing NOTHING
}

// RestoreItem extracts one manifest path into staging (gated per include
// for the resume pin; the call is logged — the resume assertions read it).
func (f *fakeEngine) RestoreItem(ctx context.Context, snapshotID, stagingDir, include string) (RestoreFacts, error) {
	f.mu.Lock()
	ch := f.restoreGate[include]
	f.mu.Unlock()
	if ch != nil {
		select {
		case <-ch:
		case <-ctx.Done():
			return RestoreFacts{}, ctx.Err()
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	if !f.present[snapshotID] {
		return RestoreFacts{}, errs.E(errs.CodeDependencyBlocked, "fake: snapshot absent from the repository")
	}
	f.restoreLog = append(f.restoreLog, include)
	var m AnchoredManifest
	for key, mm := range f.manifests {
		if strings.HasSuffix(key, "|"+snapshotID) {
			m = mm
			break
		}
	}
	// include is root+"/"+rel — strip the root prefix back off.
	rel := include
	if m.Root != "" && strings.HasPrefix(include, m.Root+"/") {
		rel = include[len(m.Root)+1:]
	}
	if err := f.materializeLocked(stagingDir, m, rel); err != nil {
		return RestoreFacts{}, err
	}
	return RestoreFacts{FilesRestored: 1, TotalFiles: 1}, nil
}

// RestoreItems extracts MANY manifest paths into staging in ONE batch
// spawn (naslo-267; the fake stand-in for the real-binary union semantics
// pinned by TestRestoreMultiIncludeProbeRealRestic). The gate shape rides
// INSIDE the verb: includes materialize progressively in call order and a
// gated include parks the spawn until released or the ctx dies — the
// deterministic mid-run seal point stays in the engine verb (the publish
// side has no hook). Each include is logged as it materializes, so the
// resume assertions read the same log shape the per-item verb produces.
func (f *fakeEngine) RestoreItems(ctx context.Context, snapshotID, stagingDir string, includes []string) (RestoreFacts, error) {
	f.mu.Lock()
	f.restoreBatches++
	if !f.present[snapshotID] {
		f.mu.Unlock()
		return RestoreFacts{}, errs.E(errs.CodeDependencyBlocked, "fake: snapshot absent from the repository")
	}
	var m AnchoredManifest
	for key, mm := range f.manifests {
		if strings.HasSuffix(key, "|"+snapshotID) {
			m = mm
			break
		}
	}
	gates := make([]chan struct{}, len(includes))
	for i, in := range includes {
		gates[i] = f.restoreGate[in]
	}
	f.mu.Unlock()
	for i, include := range includes {
		if ch := gates[i]; ch != nil {
			select {
			case <-ch:
			case <-ctx.Done():
				return RestoreFacts{}, ctx.Err()
			}
		}
		// include is root+"/"+rel — strip the root prefix back off.
		rel := include
		if m.Root != "" && strings.HasPrefix(include, m.Root+"/") {
			rel = include[len(m.Root)+1:]
		}
		f.mu.Lock()
		f.restoreLog = append(f.restoreLog, include)
		err := f.materializeLocked(stagingDir, m, rel)
		f.mu.Unlock()
		if err != nil {
			return RestoreFacts{}, err
		}
	}
	// The post-materialization park (the deterministic swap window of
	// restore_toctou_test.go): everything staged, nothing returned.
	f.mu.Lock()
	hook, parked := f.afterRestore, f.afterParked
	f.mu.Unlock()
	if hook != nil {
		parked <- struct{}{}
		select {
		case <-hook:
		case <-ctx.Done():
			return RestoreFacts{}, ctx.Err()
		}
	}
	return RestoreFacts{FilesRestored: int64(len(includes)), TotalFiles: int64(len(includes))}, nil
}

// RestoreExtract extracts the whole snapshot into staging (the drill leg).
func (f *fakeEngine) RestoreExtract(ctx context.Context, snapshotID, stagingDir string) (RestoreFacts, error) {
	f.mu.Lock()
	if f.extractErr != nil {
		err := f.extractErr
		f.mu.Unlock()
		return RestoreFacts{}, err
	}
	if !f.present[snapshotID] {
		f.mu.Unlock()
		return RestoreFacts{}, errs.E(errs.CodeDependencyBlocked, "fake: snapshot absent from the repository")
	}
	var m AnchoredManifest
	for key, mm := range f.manifests {
		if strings.HasSuffix(key, "|"+snapshotID) {
			m = mm
			break
		}
	}
	f.drillOpts = append(f.drillOpts, snapshotID)
	items := append([]ManifestItem(nil), m.Items...)
	f.mu.Unlock()
	for _, it := range items {
		if err := ctx.Err(); err != nil {
			return RestoreFacts{}, err
		}
		f.mu.Lock()
		err := f.materializeLocked(stagingDir, m, it.RelativePath)
		f.mu.Unlock()
		if err != nil {
			return RestoreFacts{}, err
		}
	}
	return RestoreFacts{FilesRestored: int64(len(items)), TotalFiles: int64(len(items))}, nil
}

// --- the fixture ---------------------------------------------------------

type fixture struct {
	t       *testing.T
	db      *sqlite.DB
	runner  *operation.Runner
	engine  *fakeEngine
	svc     *Service
	cancel  context.CancelFunc
	rootDir string // the fixture Storage root (naslo-o6gl anchored face)
}

// fixtureRootID is the Storage root uid the fixture resolver serves (the
// restore faces' (rootId, rel) addressing in tests).
const fixtureRootID = "spc-fixture"

// fixtureEngineRepo is the fixture's wired world (naslo-mjeb): the engine
// discloses the SAME repository location createTask declares, so the
// admission/isolation gates reconcile a matching world by default. The
// fake's own zero value stays "" (engine does not disclose); tests pin
// that world by clearing the field.
const fixtureEngineRepo = "/backup/repo"

// fakeRestoreRoots 实现 RestoreRootResolver:rootId → fixture Storage root
// 宿主路径(生产装配以 storage.GetBinding 闭合;测试以临时目录闭合)。
type fakeRestoreRoots map[string]string

func (m fakeRestoreRoots) RestoreRootPath(_ context.Context, rootID string) (string, error) {
	host, ok := m[rootID]
	if !ok || strings.TrimSpace(host) == "" {
		return "", errs.E(errs.CodeNotFound, "fixture: root is not addressable", "rootId", rootID)
	}
	return host, nil
}

// placement builds the fixture Storage placement for a root-relative rel
// (the restore faces' frozen target shape).
func (f *fixture) placement(rel string) RestorePlacement {
	return RestorePlacement{RootID: fixtureRootID, Rel: rel, Abs: filepath.Join(f.rootDir, filepath.FromSlash(rel))}
}

// targetPlacement creates the target directory under the fixture Storage
// root and returns its placement (the restore tests' standard target).
func (f *fixture) targetPlacement(rel string) RestorePlacement {
	f.t.Helper()
	abs := filepath.Join(f.rootDir, filepath.FromSlash(rel))
	if err := os.MkdirAll(abs, 0o755); err != nil {
		f.t.Fatal(err)
	}
	return RestorePlacement{RootID: fixtureRootID, Rel: rel, Abs: abs}
}

// placementForAbs derives the fixture placement for an absolute path under
// the fixture root (the legacy abs-target call sites).
func (f *fixture) placementForAbs(abs string) RestorePlacement {
	rel, err := filepath.Rel(f.rootDir, abs)
	if err != nil || rel == "." || strings.HasPrefix(rel, "..") {
		f.t.Fatalf("fixture: abs %s is not under the fixture root %s", abs, f.rootDir)
	}
	return RestorePlacement{RootID: fixtureRootID, Rel: filepath.ToSlash(rel), Abs: abs}
}

func newFixture(t *testing.T) *fixture {
	return newFixtureWithEngine(t, newFakeEngine())
}

func newFixtureWithEngine(t *testing.T, engine Engine) *fixture {
	t.Helper()
	// 引擎可以是裸 fake,也可以是包裹 fake 的能力包装器(prune_test.go
	// 的 Pruner+RepoHealthChecker 场景):svc 持有包装器,脚本面(f.engine)
	// 恒指向内层 fake。
	inner, ok := engine.(*fakeEngine)
	if !ok {
		if w, wok := engine.(interface{ Fake() *fakeEngine }); wok {
			inner = w.Fake()
		} else {
			t.Fatalf("fixture engine must be *fakeEngine or a wrapper exposing Fake()")
		}
	}
	// naslo-mjeb: 夹具默认接线「引擎披露 == createTask 声明」的部署级
	// 单仓库世界;测试钉不披露/错配世界时显式改写 repoLocation。
	if inner.repoLocation == "" {
		inner.repoLocation = fixtureEngineRepo
	}
	db := testutil.OpenControlClone(t)
	svc, err := NewService(db, engine, Config{PollInterval: 15 * time.Millisecond})
	if err != nil {
		t.Fatalf("NewService: %v", err)
	}
	rootDir := t.TempDir()
	// 恢复执行面的根解析端口(naslo-o6gl):必须先于 RegisterKinds。
	if err := svc.EnableRestoreRoots(fakeRestoreRoots{fixtureRootID: rootDir}); err != nil {
		t.Fatalf("EnableRestoreRoots: %v", err)
	}
	// RESTORE_DRILL 的 scratch 根(naslo-ty9o):必须先于 RegisterKinds;
	// 测试夹具以临时目录闭合(生产装配落 <data-dir>/scratch)。
	if err := svc.EnableDrillScratch(t.TempDir()); err != nil {
		t.Fatalf("EnableDrillScratch: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	ctx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(ctx); err != nil {
		cancel()
		t.Fatalf("runner.Start: %v", err)
	}
	f := &fixture{t: t, db: db, runner: runner, engine: inner, svc: svc, cancel: cancel, rootDir: rootDir}
	t.Cleanup(func() {
		runner.Stop(context.Background())
		cancel()
		db.Close()
	})
	return f
}

// perItemEngine hides the batch verb behind the plain Engine port: the
// service keeps the legacy per-item extraction path (批路径与逐 item 路径
// 并存期两条都要绿), while the test face still drives the SAME fake
// engine underneath — gate and log assertions read one engine either way.
type perItemEngine struct{ Engine }

// newPerItemFixture is newFixture with the service seeing ONLY the
// per-item port of the same fake engine (the batch verb is hidden, the
// service falls back to N per-item spawns).
func newPerItemFixture(t *testing.T) *fixture {
	f := newFixture(t)
	f.svc.engine = perItemEngine{f.engine}
	return f
}

// createTask admits a task with the given raw vocabulary documents.
func (f *fixture) createTask(name, scheduleJSON, retentionJSON string) BackupTask {
	f.t.Helper()
	task, err := CreateTask(f.t.Context(), f.db, TaskSpec{
		Name:          name,
		Source:        "/srv/data",
		Target:        "/backup/repo",
		ScheduleJSON:  []byte(scheduleJSON),
		RetentionJSON: []byte(retentionJSON),
	})
	if err != nil {
		f.t.Fatalf("CreateTask: %v", err)
	}
	return task
}

// admitRunFor admits one run with an explicit runKey/slot (the deterministic
// path; the idempotency key derives from the runKey as in production). The
// subject mirrors the scheduler leg (SYSTEM, naslo-gzhd).
func (f *fixture) admitRunFor(task BackupTask, runKey, slot string) operation.Operation {
	f.t.Helper()
	op, err := f.svc.admitRun(f.t.Context(), f.svc.registeredRunner(), task, runKey, slot, operation.SubjectSystem)
	if err != nil {
		f.t.Fatalf("admitRun: %v", err)
	}
	return op
}

// waitTerminal polls the operation until it reaches a terminal state.
func (f *fixture) waitTerminal(opID string) operation.Operation {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		op, err := f.runner.Get(f.t.Context(), opID)
		if err != nil {
			f.t.Fatalf("runner.Get: %v", err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(2 * time.Millisecond)
	}
	op, _ := f.runner.Get(f.t.Context(), opID)
	f.t.Fatalf("operation %s never reached a terminal state (state=%s)", opID, op.State)
	return op
}

// waitInterrupted polls the operation until it reaches interrupted.
func (f *fixture) waitInterrupted(opID string) operation.Operation {
	f.t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		op, err := f.runner.Get(f.t.Context(), opID)
		if err != nil {
			f.t.Fatalf("runner.Get: %v", err)
		}
		if op.State == operation.StateInterrupted {
			return op
		}
		if op.State.Terminal() {
			f.t.Fatalf("operation %s landed %s, want interrupted", opID, op.State)
		}
		time.Sleep(2 * time.Millisecond)
	}
	f.t.Fatalf("operation %s never reached interrupted", opID)
	return operation.Operation{}
}

// requirePoint asserts the ledger row of one runKey.
func (f *fixture) requirePoint(runKey string) RecoveryPoint {
	f.t.Helper()
	point, found, err := PointByRunKey(f.t.Context(), f.db, runKey)
	if err != nil {
		f.t.Fatalf("PointByRunKey: %v", err)
	}
	if !found {
		f.t.Fatalf("no ledger row for run key %s", runKey)
	}
	return point
}

func (f *fixture) requireNoPoint(runKey string) {
	f.t.Helper()
	if _, found, err := PointByRunKey(f.t.Context(), f.db, runKey); err != nil {
		f.t.Fatalf("PointByRunKey: %v", err)
	} else if found {
		f.t.Fatalf("unexpected ledger row for run key %s", runKey)
	}
}

// waitPointSucceeded polls until the ledger row of runKey exists AND its
// operation row reached succeeded (the scheduler path has no op handle;
// the operations table is queried white-box).
func (f *fixture) waitPointSucceeded(runKey string) {
	f.t.Helper()
	deadline := time.Now().Add(10 * time.Second)
	for time.Now().Before(deadline) {
		if _, found, err := PointByRunKey(f.t.Context(), f.db, runKey); err == nil && found {
			var state string
			err := f.db.Read(f.t.Context(), func(q sqlite.Querier) error {
				return q.QueryRowContext(f.t.Context(),
					`SELECT state FROM operations WHERE kind = ? AND idempotency_key = ?`,
					KindBackupRun, "protection:backup:"+runKey).Scan(&state)
			})
			if err == nil && state == "succeeded" {
				return
			}
		}
		time.Sleep(5 * time.Millisecond)
	}
	f.t.Fatalf("run %s never landed a succeeded point", runKey)
}

// seedPoint inserts an accepted ledger row (the ledger's production API —
// the same path the handler takes) and pre-places the engine artifact
// behind it, so retention flows exercise a consistent world.
func (f *fixture) seedPoint(task BackupTask, runKey, slot string, capturedAt time.Time) RecoveryPoint {
	f.t.Helper()
	tag := TagFor(PointUIDFor(runKey))
	id := fmt.Sprintf("%064d", capturedAt.UnixNano())
	f.engine.seedArtifact(tag, id)
	point, err := RecordAccepted(f.t.Context(), f.db, AcceptedPoint{
		TaskUID:        task.UID,
		RunKey:         runKey,
		Slot:           slot,
		SnapshotID:     id,
		ManifestRoot:   "/srv/data",
		ManifestDigest: f.engine.fakeDigest(tag, id),
		ReceiptJSON:    `{"snapshotId":"` + id + `"}`,
		CapturedAt:     capturedAt,
	})
	if err != nil {
		f.t.Fatalf("seedPoint: %v", err)
	}
	return point
}

// defaultRestoreItems is the coverage the restore fixtures anchor: a file
// at the root, a directory subtree, and an empty directory.
func defaultRestoreItems() []ManifestItem {
	return []ManifestItem{
		{RelativePath: "a.txt", Type: "file", Size: 6},
		{RelativePath: "sub", Type: "dir", Size: 0},
		{RelativePath: "sub/b.txt", Type: "file", Size: 5},
		{RelativePath: "sub/empty", Type: "dir", Size: 0},
	}
}

// seedRestorablePoint seeds a ledger row AND its registered manifest (the
// anchored items the restore/verify faces read back), returning the row.
func (f *fixture) seedRestorablePoint(task BackupTask, runKey string) RecoveryPoint {
	f.t.Helper()
	tag := TagFor(PointUIDFor(runKey))
	id := f.engine.seedIDFor(runKey)
	f.engine.seedArtifact(tag, id)
	digest := f.engine.registerManifest(tag, id, "/fake/source", defaultRestoreItems())
	point, err := RecordAccepted(f.t.Context(), f.db, AcceptedPoint{
		TaskUID:        task.UID,
		RunKey:         runKey,
		SnapshotID:     id,
		ManifestRoot:   "/fake/source",
		ManifestDigest: digest,
		ReceiptJSON:    `{"snapshotId":"` + id + `"}`,
		CapturedAt:     time.Now(),
	})
	if err != nil {
		f.t.Fatalf("seedRestorablePoint: %v", err)
	}
	return point
}
