//go:build linux

package files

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
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

type archiveProbeRoots struct {
	path  string
	calls int
}

func (r *archiveProbeRoots) RootPath(context.Context, string) (string, error) {
	r.calls++
	return r.path, nil
}

func (r *archiveProbeRoots) RootPaths(context.Context) (map[string]string, error) {
	return map[string]string{testRootID: r.path}, nil
}

type archiveDenyAuthorizer struct {
	calls int
}

type archiveAllowAuthorizer struct{}

func (archiveAllowAuthorizer) Authorize(context.Context, string, string, string, string) error {
	return nil
}

func (archiveAllowAuthorizer) AuthorizeRoot(context.Context, string, string, string) error {
	return nil
}

// countingArchiveAuthorizer 是根粒度上界钉测的计数替身(naslo-df5ix):
// 分别计数全链与根段调用,断言单请求面的调用数与成员数无关。
type countingArchiveAuthorizer struct {
	rootCalls atomic.Int64
	fullCalls atomic.Int64
}

func (a *countingArchiveAuthorizer) Authorize(context.Context, string, string, string, string) error {
	a.fullCalls.Add(1)
	return nil
}

func (a *countingArchiveAuthorizer) AuthorizeRoot(context.Context, string, string, string) error {
	a.rootCalls.Add(1)
	return nil
}

type archiveMapRoots map[string]string

func (r archiveMapRoots) RootPath(_ context.Context, id string) (string, error) {
	if p, ok := r[id]; ok {
		return p, nil
	}
	return "", errs.E(errs.CodeNotFound, "archive-test: root not found")
}

func (r archiveMapRoots) RootPaths(context.Context) (map[string]string, error) {
	out := make(map[string]string, len(r))
	for id, p := range r {
		out[id] = p
	}
	return out, nil
}

type archiveCallAuthorizer struct {
	mu      sync.Mutex
	calls   int
	denyAt  int
	blockAt int
	started chan struct{}
}

func (a *archiveCallAuthorizer) Authorize(ctx context.Context, _, _, _, _ string) error {
	a.mu.Lock()
	a.calls++
	call := a.calls
	a.mu.Unlock()
	if a.denyAt > 0 && call >= a.denyAt {
		return errs.E(errs.CodePermissionDenied, "archive-test: access revoked")
	}
	if a.blockAt > 0 && call == a.blockAt {
		close(a.started)
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

// AuthorizeRoot 与 Authorize 同一序号语义(naslo-df5ix 后根段是各面的
// 唯一授权调用,deny/block 序号腿骑在它上)。
func (a *archiveCallAuthorizer) AuthorizeRoot(ctx context.Context, _, _, _ string) error {
	a.mu.Lock()
	a.calls++
	call := a.calls
	a.mu.Unlock()
	if a.denyAt > 0 && call >= a.denyAt {
		return errs.E(errs.CodePermissionDenied, "archive-test: access revoked")
	}
	if a.blockAt > 0 && call == a.blockAt {
		close(a.started)
		<-ctx.Done()
		return ctx.Err()
	}
	return nil
}

func (a *archiveDenyAuthorizer) Authorize(context.Context, string, string, string, string) error {
	a.calls++
	return errs.E(errs.CodePermissionDenied, "archive-test: read refused")
}

func (a *archiveDenyAuthorizer) AuthorizeRoot(context.Context, string, string, string) error {
	a.calls++
	return errs.E(errs.CodePermissionDenied, "archive-test: read refused")
}

func TestArchiveFreezeDeduplicatesAndGeneratesStandardFormats(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootPath, "tree", "empty"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "tree", "hello.txt"), []byte("hello archive"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	defer root.Close()
	tree, present, err := root.Stat("tree")
	if err != nil || !present {
		t.Fatalf("Stat tree: present=%v err=%v", present, err)
	}
	empty, present, err := root.Stat("tree/empty")
	if err != nil || !present {
		t.Fatalf("Stat empty dir: present=%v err=%v", present, err)
	}
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: filepath.Join(t.TempDir(), "spool")})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	req := ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items: []ArchiveItem{{Path: "tree", Dev: tree.Identity.Dev, Ino: tree.Identity.Ino, IsDir: true},
			{Path: "tree/empty", Dev: empty.Identity.Dev, Ino: empty.Identity.Ino, IsDir: true}},
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}}
	manifest, err := svc.freeze(context.Background(), req)
	if err != nil {
		t.Fatalf("freeze: %v", err)
	}
	if len(manifest.Members) != 3 {
		t.Fatalf("frozen members = %d, want directory, file and empty directory", len(manifest.Members))
	}
	if manifest.InputBytes != int64(len("hello archive")) {
		t.Fatalf("input bytes = %d", manifest.InputBytes)
	}
	for _, format := range []string{ArchiveFormatZip, ArchiveFormatTarGz} {
		t.Run(format, func(t *testing.T) {
			manifest.Format = format
			outPath := filepath.Join(t.TempDir(), "result")
			out, err := os.OpenFile(outPath, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
			if err != nil {
				t.Fatal(err)
			}
			var result ArchiveResult
			if err := svc.writeArchive(context.Background(), root, out, manifest, "", 0, &result); err != nil {
				_ = out.Close()
				t.Fatalf("writeArchive: %v", err)
			}
			if err := out.Sync(); err != nil {
				t.Fatal(err)
			}
			if err := out.Close(); err != nil {
				t.Fatal(err)
			}
			if result.Size <= 0 || len(result.SHA256) != 64 {
				t.Fatalf("invalid result: %+v", result)
			}
			if format == ArchiveFormatZip {
				zr, err := zip.OpenReader(outPath)
				if err != nil {
					t.Fatalf("open zip: %v", err)
				}
				defer zr.Close()
				got := map[string]string{}
				for _, f := range zr.File {
					rc, err := f.Open()
					if err != nil {
						t.Fatal(err)
					}
					b, err := io.ReadAll(rc)
					_ = rc.Close()
					if err != nil {
						t.Fatal(err)
					}
					got[f.Name] = string(b)
				}
				if got["tree/hello.txt"] != "hello archive" || got["tree/"] != "" || got["tree/empty/"] != "" {
					t.Fatalf("zip members = %#v", got)
				}
				return
			}
			file, err := os.Open(outPath)
			if err != nil {
				t.Fatal(err)
			}
			gz, err := gzip.NewReader(file)
			if err != nil {
				t.Fatal(err)
			}
			tr := tar.NewReader(gz)
			got := map[string]string{}
			for {
				h, err := tr.Next()
				if err == io.EOF {
					break
				}
				if err != nil {
					t.Fatal(err)
				}
				b, err := io.ReadAll(tr)
				if err != nil {
					t.Fatal(err)
				}
				got[h.Name] = string(b)
			}
			_ = gz.Close()
			_ = file.Close()
			if got["tree/hello.txt"] != "hello archive" || !strings.Contains(strings.Join(keysArchive(got), ","), "tree/empty/") {
				t.Fatalf("tar members = %#v", got)
			}
		})
	}
}

// TestArchiveSingleSelectionTopLevelDotNames:naslo-m3c6t——单选 Storage
// 根下「.」开头对象时,成员名必须逐字保留前导点。修复前 archiveBase 单选
// 分支返回 ".",成员名计算把前导点当 base 剥掉(".bashrc"→"bashrc");
// 多选分支显式归一 ".",单选漏掉。
func TestArchiveSingleSelectionTopLevelDotNames(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, ".bashrc"), []byte("export FOO=1"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(filepath.Join(rootPath, ".config"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, ".config", "nested.conf"), []byte("k=v"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	defer root.Close()
	svc, err := NewArchiveService(testutil.OpenControlClone(t), ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{},
		SpoolRoot: filepath.Join(t.TempDir(), "spool")})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}

	dotFile, present, err := root.Stat(".bashrc")
	if err != nil || !present {
		t.Fatalf("Stat .bashrc: present=%v err=%v", present, err)
	}
	manifest, err := svc.freeze(context.Background(), ArchiveRequest{
		Principal: "user-1", RootID: testRootID,
		Items:  []ArchiveItem{{Path: ".bashrc", Dev: dotFile.Identity.Dev, Ino: dotFile.Identity.Ino}},
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}})
	if err != nil {
		t.Fatalf("freeze single dotfile: %v", err)
	}
	if len(manifest.Members) != 1 || manifest.Members[0].Name != ".bashrc" {
		t.Fatalf("single dotfile members = %#v, want the verbatim .bashrc name", manifest.Members)
	}

	dotTree, present, err := root.Stat(".config")
	if err != nil || !present {
		t.Fatalf("Stat .config: present=%v err=%v", present, err)
	}
	manifest, err = svc.freeze(context.Background(), ArchiveRequest{
		Principal: "user-1", RootID: testRootID,
		Items:  []ArchiveItem{{Path: ".config", Dev: dotTree.Identity.Dev, Ino: dotTree.Identity.Ino, IsDir: true}},
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}})
	if err != nil {
		t.Fatalf("freeze single dot tree: %v", err)
	}
	names := make([]string, 0, len(manifest.Members))
	for _, m := range manifest.Members {
		names = append(names, m.Name)
	}
	joined := strings.Join(names, ",")
	if !strings.Contains(joined, ".config") || !strings.Contains(joined, ".config/nested.conf") {
		t.Fatalf("single dot-tree members = %#v, want verbatim .config/* names", names)
	}
}

func keysArchive(m map[string]string) []string {
	out := make([]string, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	return out
}

func TestArchiveFreezeRejectsHardLinkedFiles(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, "one"), []byte("shared inode"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := os.Link(filepath.Join(rootPath, "one"), filepath.Join(rootPath, "two")); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("one")
	if err != nil || !present {
		t.Fatalf("Stat: %v", err)
	}
	svc, err := NewArchiveService(testutil.OpenControlClone(t), ArchiveConfig{Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: filepath.Join(t.TempDir(), "spool")})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.freeze(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items: []ArchiveItem{{Path: "one", Dev: info.Identity.Dev, Ino: info.Identity.Ino}}, Format: ArchiveFormatZip,
		Output: ArchiveOutput{Mode: ArchiveModeDownload}})
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("freeze hard-linked file error = %v, want UNSUPPORTED", err)
	}
}

func TestArchiveFreezeRejectsSaveDestinationInsideSelectedTreeAcrossStorageRoots(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootPath, "tree", "output"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "tree", "source.txt"), []byte("source"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	tree, present, err := root.Stat("tree")
	if err != nil || !present {
		t.Fatalf("Stat tree: present=%v err=%v", present, err)
	}
	spool := filepath.Join(t.TempDir(), "spool")
	svc, err := NewArchiveService(testutil.OpenControlClone(t), ArchiveConfig{
		Roots:      archiveMapRoots{testRootID: rootPath, "sp2": filepath.Join(rootPath, "tree", "output")},
		Authorizer: archiveAllowAuthorizer{}, SpoolRoot: spool,
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.freeze(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items: []ArchiveItem{{Path: "tree", Dev: tree.Identity.Dev, Ino: tree.Identity.Ino, IsDir: true}}, Format: ArchiveFormatZip,
		Output: ArchiveOutput{Mode: ArchiveModeSave, RootID: "sp2", Path: "archive.zip"}})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("freeze nested destination error=%v, want SCHEMA_INVALID", err)
	}
}

func TestArchiveWriterEnforcesOutputLimitBeforeWritingPastBudget(t *testing.T) {
	var output strings.Builder
	writer := &archiveCountingWriter{out: &output, hash: sha256.New(), n: MaxArchiveOutputBytes - 1}
	n, err := writer.Write([]byte("xy"))
	if n != 1 || !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("limited write n=%d err=%v, want one byte and PAYLOAD_TOO_LARGE", n, err)
	}
	if writer.n != MaxArchiveOutputBytes || output.String() != "x" {
		t.Fatalf("output count=%d body=%q, want exact limit and one byte", writer.n, output.String())
	}
	digest := sha256.Sum256([]byte("x"))
	if hex.EncodeToString(writer.hash.Sum(nil)) != hex.EncodeToString(digest[:]) {
		t.Fatal("counted writer hash includes bytes it refused")
	}
}

func TestArchiveWriteRejectsSourceIdentityDriftAfterFreeze(t *testing.T) {
	rootPath := t.TempDir()
	source := filepath.Join(rootPath, "source.txt")
	if err := os.WriteFile(source, []byte("before"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("source.txt")
	if err != nil || !present {
		t.Fatalf("Stat source: present=%v err=%v", present, err)
	}
	svc, err := NewArchiveService(testutil.OpenControlClone(t), ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: filepath.Join(t.TempDir(), "spool"),
	})
	if err != nil {
		t.Fatal(err)
	}
	manifest, err := svc.freeze(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items: []ArchiveItem{{Path: "source.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}}, Format: ArchiveFormatZip,
		Output: ArchiveOutput{Mode: ArchiveModeDownload}})
	if err != nil {
		t.Fatal(err)
	}
	manifest.Format = ArchiveFormatZip
	if err := os.WriteFile(source, []byte("after source changed"), 0o600); err != nil {
		t.Fatal(err)
	}
	var output strings.Builder
	var result ArchiveResult
	err = svc.writeArchive(context.Background(), root, &output, manifest, "", 0, &result)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("writeArchive after source drift error=%v, want RESOURCE_VERSION_CONFLICT", err)
	}
}

func TestArchiveFreezeRejectsCrossPlatformUnsafeNames(t *testing.T) {
	rootPath := t.TempDir()
	name := `..\\escape.txt`
	if err := os.WriteFile(filepath.Join(rootPath, name), []byte("unsafe name"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat(name)
	if err != nil || !present {
		t.Fatalf("Stat unsafe-name source: present=%v err=%v", present, err)
	}
	svc, err := NewArchiveService(testutil.OpenControlClone(t), ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: filepath.Join(t.TempDir(), "spool"),
	})
	if err != nil {
		t.Fatal(err)
	}
	_, err = svc.freeze(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items: []ArchiveItem{{Path: name, Dev: info.Identity.Dev, Ino: info.Identity.Ino}}, Format: ArchiveFormatZip,
		Output: ArchiveOutput{Mode: ArchiveModeDownload}})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("freeze cross-platform unsafe name error=%v, want SCHEMA_INVALID", err)
	}
}

type archiveChangedRecorder struct{ roots, paths []string }

func (r *archiveChangedRecorder) PublishFileChanged(rootID, dirRel string) {
	r.roots = append(r.roots, rootID)
	r.paths = append(r.paths, dirRel)
}

func TestArchiveOperationCreatesOneImmutableDownloadAndIdempotentReplay(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, "report.txt"), []byte("archive payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("report.txt")
	if err != nil || !present {
		t.Fatalf("Stat report: %v", err)
	}
	db := testutil.OpenControlClone(t)
	roots := &archiveProbeRoots{path: rootPath}
	svc, err := NewArchiveService(db, ArchiveConfig{Roots: roots, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: filepath.Join(t.TempDir(), "spool")})
	if err != nil {
		t.Fatal(err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })
	req := ArchiveRequest{Principal: "user-1", RootID: testRootID, Items: []ArchiveItem{{Path: "report.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}},
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}, IdempotencyKey: "archive-replay-key"}
	op, uid, err := svc.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	completed := waitArchiveOperation(t, runner, op.ID)
	if completed.State != operation.StateSucceeded {
		t.Fatalf("archive operation state=%s error=%s", completed.State, completed.ErrorMessage)
	}
	var result ArchiveResult
	if err := json.Unmarshal(completed.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.UID != uid || result.Format != ArchiveFormatZip || result.Size <= 0 || result.OutputMode != ArchiveModeDownload {
		t.Fatalf("archive result = %+v", result)
	}
	snapshot, err := svc.OpenArchive(context.Background(), "user-1", uid)
	if err != nil {
		t.Fatalf("OpenArchive: %v", err)
	}
	body := make([]byte, snapshot.Size)
	n, err := snapshot.Reader.ReadAt(body, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		t.Fatalf("read immutable archive: %v", err)
	}
	if n != len(body) || int64(len(body)) != result.Size {
		t.Fatalf("archive read bytes=%d result size=%d", n, result.Size)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	calls := roots.calls
	replay, replayUID, err := svc.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("idempotent replay: %v", err)
	}
	if replay.ID != op.ID || replayUID != uid || roots.calls != calls {
		t.Fatalf("replay op=%s uid=%s root resolutions=%d (was %d)", replay.ID, replayUID, roots.calls, calls)
	}
}

func TestArchiveExpiryReleasesPayloadAndKeepsIdempotencyTombstone(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, "report.txt"), []byte("archive payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("report.txt")
	if err != nil || !present {
		t.Fatalf("Stat report: %v", err)
	}
	db := testutil.OpenControlClone(t)
	roots := &archiveProbeRoots{path: rootPath}
	spool := filepath.Join(t.TempDir(), "spool")
	svc, err := NewArchiveService(db, ArchiveConfig{Roots: roots, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: spool})
	if err != nil {
		t.Fatal(err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })
	req := ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items:  []ArchiveItem{{Path: "report.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}},
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}, IdempotencyKey: "archive-expired-replay"}
	op, uid, err := svc.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if done := waitArchiveOperation(t, runner, op.ID); done.State != operation.StateSucceeded {
		t.Fatalf("archive operation state=%s error=%s", done.State, done.ErrorMessage)
	}
	snapshot, err := svc.OpenArchive(context.Background(), "user-1", uid)
	if err != nil {
		t.Fatalf("OpenArchive before expiry: %v", err)
	}
	manifestPath := filepath.Join(spool, uid, "manifest.json")
	manifest, err := readArchiveManifest(manifestPath)
	if err != nil {
		t.Fatal(err)
	}
	manifest.CreatedAt = time.Now().Add(-ArchiveRetention - time.Minute).UTC()
	b, err := json.Marshal(manifest)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(manifestPath, b, 0o600); err != nil {
		t.Fatal(err)
	}
	beforeReplayResolutions := roots.calls
	if err := svc.PruneExpired(context.Background()); err != nil {
		t.Fatalf("PruneExpired: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(spool, uid, "archive")); err != nil {
		t.Fatalf("active reader did not pin expired archive payload: %v", err)
	}
	if err := snapshot.Close(); err != nil {
		t.Fatal(err)
	}
	if err := svc.PruneExpired(context.Background()); err != nil {
		t.Fatalf("PruneExpired after last reader closed: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(spool, uid, "archive")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("expired archive payload remains: %v", err)
	}
	if _, err := os.Lstat(manifestPath); err != nil {
		t.Fatalf("idempotency tombstone missing: %v", err)
	}
	replayed, replayUID, err := svc.Submit(context.Background(), req)
	if err != nil {
		t.Fatalf("replay after expiry: %v", err)
	}
	if replayed.ID != op.ID || replayUID != uid || roots.calls != beforeReplayResolutions {
		t.Fatalf("expired replay op=%s uid=%s root resolutions=%d (was %d)", replayed.ID, replayUID, roots.calls, beforeReplayResolutions)
	}
	if _, err := svc.OpenArchive(context.Background(), "user-1", uid); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("expired archive OpenArchive error=%v, want NOT_FOUND", err)
	}
}

func TestArchiveRecoveryObservesPublishedSpoolAndCompletesInterruptedReceiptRename(t *testing.T) {
	rootPath := t.TempDir()
	spool := filepath.Join(t.TempDir(), "spool")
	svc, err := NewArchiveService(testutil.OpenControlClone(t), ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: spool,
	})
	if err != nil {
		t.Fatal(err)
	}
	const uid = "arc-abcdef0123456789abcdef0123456789"
	dir := svc.archiveDir(uid)
	if err := os.Mkdir(dir, 0o700); err != nil {
		t.Fatal(err)
	}
	archive := []byte("fully published archive bytes")
	if err := os.WriteFile(filepath.Join(dir, "archive"), archive, 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(archive)
	result := ArchiveResult{UID: uid, Format: ArchiveFormatZip, Size: int64(len(archive)),
		SHA256: hex.EncodeToString(digest[:]), ETag: `"` + hex.EncodeToString(digest[:]) + `"`, MemberCount: 1, OutputMode: ArchiveModeDownload}
	b, err := json.Marshal(result)
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(dir, "receipt.tmp"), b, 0o600); err != nil {
		t.Fatal(err)
	}
	manifest := archiveManifest{Version: 1, UID: uid, Principal: "user-1", RootID: testRootID,
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}, Members: []archiveMember{{Name: "report.txt"}}}
	observed, err := svc.ensureArchive(context.Background(), manifest, "", 0)
	if err != nil {
		t.Fatalf("resume published spool: %v", err)
	}
	if observed.SHA256 != result.SHA256 || observed.Size != result.Size {
		t.Fatalf("recovered archive = %+v, want %+v", observed, result)
	}
	if _, err := os.Lstat(filepath.Join(dir, "receipt.json")); err != nil {
		t.Fatalf("recovered durable receipt missing: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(dir, "receipt.tmp")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("temporary receipt remains after recovery: %v", err)
	}
}

func TestArchiveRechecksMemberAuthorizationWhenOperationStarts(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, "secret.txt"), []byte("secret"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("secret.txt")
	if err != nil || !present {
		t.Fatalf("Stat secret: %v", err)
	}
	authorizer := &archiveCallAuthorizer{denyAt: 3}
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{Roots: &archiveProbeRoots{path: rootPath}, Authorizer: authorizer, SpoolRoot: filepath.Join(t.TempDir(), "spool")})
	if err != nil {
		t.Fatal(err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })
	op, _, err := svc.Submit(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items: []ArchiveItem{{Path: "secret.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}}, Format: ArchiveFormatZip,
		Output: ArchiveOutput{Mode: ArchiveModeDownload}})
	if err != nil {
		t.Fatalf("Submit before revoke: %v", err)
	}
	completed := waitArchiveOperation(t, runner, op.ID)
	if completed.State != operation.StateFailed || !strings.Contains(completed.ErrorMessage, "access revoked") {
		t.Fatalf("post-acceptance revoke state=%s error=%q", completed.State, completed.ErrorMessage)
	}
}

func TestArchiveOperationCancellationStopsBeforeGeneration(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, "source.txt"), []byte("cancel me"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("source.txt")
	if err != nil || !present {
		t.Fatalf("Stat source: %v", err)
	}
	authorizer := &archiveCallAuthorizer{blockAt: 3, started: make(chan struct{})}
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{Roots: &archiveProbeRoots{path: rootPath}, Authorizer: authorizer, SpoolRoot: filepath.Join(t.TempDir(), "spool")})
	if err != nil {
		t.Fatal(err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })
	op, uid, err := svc.Submit(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items: []ArchiveItem{{Path: "source.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}}, Format: ArchiveFormatZip,
		Output: ArchiveOutput{Mode: ArchiveModeDownload}})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	select {
	case <-authorizer.started:
	case <-time.After(3 * time.Second):
		t.Fatal("archive handler did not reach the cancellation barrier")
	}
	if observed, err := svc.readOperationID(uid); err != nil || observed != op.ID {
		t.Fatalf("handler operation receipt=%q err=%v, want %q before generation", observed, err, op.ID)
	}
	if _, err := runner.Cancel(context.Background(), op.ID); err != nil {
		t.Fatalf("Cancel: %v", err)
	}
	completed := waitArchiveOperation(t, runner, op.ID)
	if completed.State != operation.StateCancelled {
		t.Fatalf("cancelled archive state=%s error=%s", completed.State, completed.ErrorMessage)
	}
	if _, err := os.Lstat(filepath.Join(svc.archiveDir(uid), "archive")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("cancelled archive left a final payload: %v", err)
	}
}

func TestArchiveSavePublishesNoOverwriteAndEmitsFilesChanged(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootPath, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "source.txt"), []byte("save this archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("source.txt")
	if err != nil || !present {
		t.Fatalf("Stat source: %v", err)
	}
	db := testutil.OpenControlClone(t)
	changed := &archiveChangedRecorder{}
	svc, err := NewArchiveService(db, ArchiveConfig{Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: filepath.Join(t.TempDir(), "spool"), Changed: changed})
	if err != nil {
		t.Fatal(err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })
	op, _, err := svc.Submit(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items: []ArchiveItem{{Path: "source.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}}, Format: ArchiveFormatTarGz,
		Output: ArchiveOutput{Mode: ArchiveModeSave, RootID: testRootID, Path: "out/backup.tar.gz"}})
	if err != nil {
		t.Fatalf("Submit save: %v", err)
	}
	completed := waitArchiveOperation(t, runner, op.ID)
	if completed.State != operation.StateSucceeded {
		t.Fatalf("save operation state=%s error=%s", completed.State, completed.ErrorMessage)
	}
	if len(changed.roots) != 1 || changed.roots[0] != testRootID || changed.paths[0] != "out" {
		t.Fatalf("files.changed events roots=%v paths=%v", changed.roots, changed.paths)
	}
	if _, present, err := root.Stat("out/backup.tar.gz"); err != nil || !present {
		t.Fatalf("saved archive present=%v err=%v", present, err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "out", "occupied.zip"), []byte("occupied"), 0o600); err != nil {
		t.Fatal(err)
	}
	occupied, present, err := root.Stat("out/occupied.zip")
	if err != nil || !present {
		t.Fatalf("Stat occupied: %v", err)
	}
	_, _, err = svc.Submit(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items: []ArchiveItem{{Path: "source.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}}, Format: ArchiveFormatZip,
		Output: ArchiveOutput{Mode: ArchiveModeSave, RootID: testRootID, Path: "out/occupied.zip"}})
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("existing save target error=%v (target dev=%d), want conflict", err, occupied.Identity.Dev)
	}
}

// TestArchiveOperationIDReceiptConcurrentSameIDIsIdempotent 钉 naslo-z0kr 的
// 收据写收敛保证(合并裁决后的承载形态):Submit 与 claim loop 派发的
// handle 并发对同一 uid/opID 调 writeOperationID,64 并发全收敛、最终名
// 恰一份且可读回同值——绝不把同值撞名误判成 UNCERTAIN。z0kr 原实现的
// receiptMu 整函数串行化与 integrate 栈原子发布的无等待收敛钉测结构性
// 冲突(见 writeOperationID 函数头注释),终态由「唯一暂存名+fsync+
// renameat2(RENAME_NOREPLACE) 原子发布 + 首读同值腿 + EEXIST 重读收敛」
// 共同承载同一安全性质;本测试对终态实现钉死该性质。
func TestArchiveOperationIDReceiptConcurrentSameIDIsIdempotent(t *testing.T) {
	const (
		uid     = "arc-0123456789abcdef0123456789abcdef"
		opID    = "op-archive-receipt"
		callers = 64
	)
	spool := t.TempDir()
	if err := os.Mkdir(filepath.Join(spool, uid), 0o700); err != nil {
		t.Fatal(err)
	}
	svc := &ArchiveService{spoolRoot: spool}
	start := make(chan struct{})
	results := make(chan error, callers)
	var wg sync.WaitGroup
	for i := 0; i < callers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			results <- svc.writeOperationID(uid, opID)
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	for err := range results {
		if err != nil {
			t.Errorf("concurrent writeOperationID: %v", err)
		}
	}
	observed, err := svc.readOperationID(uid)
	if err != nil || observed != opID {
		t.Fatalf("receipt = %q, err=%v; want %q", observed, err, opID)
	}
}

// TestArchiveSaveClearsUnreceiptedForeignStagingAndRepublishes — naslo-i3wz(a)
// 裁决:保留段内无 receipt 的 staging,先算 digest;等于 result.SHA256 是
// 自身中断工件(补 receipt 续发布),不等则删除重建——保留段是进程私有
// 证据区,清除不触及用户数据面。旧契约(一律 OPERATION_UNCERTAIN)造成
// staging 永久滞留,已废弃。
func TestArchiveSaveClearsUnreceiptedForeignStagingAndRepublishes(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootPath, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	const uid = "arc-0123456789abcdef0123456789abcdef"
	stagedPath := filepath.Join(rootPath, stagingNamespace, uid, "archive.bin")
	if err := os.MkdirAll(filepath.Dir(stagedPath), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(stagedPath, []byte("foreign stage"), 0o600); err != nil {
		t.Fatal(err)
	}
	spool := filepath.Join(t.TempDir(), "spool")
	spoolDir := filepath.Join(spool, uid)
	if err := os.MkdirAll(spoolDir, 0o700); err != nil {
		t.Fatal(err)
	}
	archive := []byte("known archive bytes")
	if err := os.WriteFile(filepath.Join(spoolDir, "archive"), archive, 0o600); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(archive)
	svc, err := NewArchiveService(testutil.OpenControlClone(t), ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: spool,
	})
	if err != nil {
		t.Fatal(err)
	}
	m := archiveManifest{UID: uid, Principal: "user-1", RootID: testRootID, Format: ArchiveFormatZip,
		Output: ArchiveOutput{Mode: ArchiveModeSave, RootID: testRootID, Path: "out/archive.zip"}}
	result := ArchiveResult{UID: uid, Format: m.Format, Size: int64(len(archive)), SHA256: hex.EncodeToString(digest[:]),
		OutputMode: ArchiveModeSave}
	if err := svc.publishSaved(context.Background(), m, result); err != nil {
		t.Fatalf("publishSaved with foreign unreceipted staging: %v", err)
	}
	published, err := os.ReadFile(filepath.Join(rootPath, "out", "archive.zip"))
	if err != nil {
		t.Fatalf("destination not published after staging rebuild: %v", err)
	}
	if string(published) != string(archive) {
		t.Fatalf("published bytes=%q, want the regenerated archive", published)
	}
	if _, err := os.Lstat(stagedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("foreign staging remains after publish: %v", err)
	}
}

func waitArchiveOperation(t *testing.T, runner *operation.Runner, id string) operation.Operation {
	t.Helper()
	// 终局窗口是装配缝,不是产品断言(取回时机=终态即返回):旧 5s 窗口
	// 在 CI/容器的慢盘上装不完 1e4 成员归档(实测 6-7s 才落定),把硬件
	// 速度误钉成了产品速度(naslo-6tbiy)。放大到 60s;终态提前返回,
	// 快机不多付任何等待。
	deadline := time.Now().Add(60 * time.Second)
	for time.Now().Before(deadline) {
		op, err := runner.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if op.State.Terminal() {
			return op
		}
		time.Sleep(10 * time.Millisecond)
	}
	op, _ := runner.Get(context.Background(), id)
	t.Fatalf("archive operation did not settle: state=%s error=%s", op.State, op.ErrorMessage)
	return operation.Operation{}
}

func TestArchiveSubmissionChecksReadPermissionBeforeResolvingRoot(t *testing.T) {
	db := testutil.OpenControlClone(t)
	roots := &archiveProbeRoots{path: filepath.Join(t.TempDir(), "must-not-be-probed")}
	auth := &archiveDenyAuthorizer{}
	svc, err := NewArchiveService(db, ArchiveConfig{
		Roots: roots, Authorizer: auth, SpoolRoot: filepath.Join(t.TempDir(), "archive-spool"),
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}

	_, _, err = svc.Submit(context.Background(), ArchiveRequest{
		Principal: "user-1", RootID: testRootID,
		Items: []ArchiveItem{{Path: "private/report.txt", Dev: 1, Ino: 2}}, Format: ArchiveFormatZip,
		Output: ArchiveOutput{Mode: ArchiveModeDownload}, IdempotencyKey: "archive-denied",
	})
	if !errs.Is(err, errs.CodePermissionDenied) {
		t.Fatalf("Submit error = %v, want PERMISSION_DENIED", err)
	}
	if auth.calls != 1 {
		t.Fatalf("read authorization calls = %d, want 1", auth.calls)
	}
	if roots.calls != 0 {
		t.Fatalf("root resolver calls = %d, want 0 before authorization", roots.calls)
	}
	if ops, err := operation.NewStore(db).ListNonTerminal(context.Background()); err != nil {
		t.Fatalf("ListNonTerminal: %v", err)
	} else if len(ops) != 0 {
		t.Fatalf("denied submission persisted %d non-terminal operations", len(ops))
	}
}

// TestArchiveOpenHashDoesNotBlockSubmitOrRepeatGets 钉 naslo-5j9a 并发纪律:
// 大归档 GET 的全文件哈希进行中,并发 Submit 不得被全局互斥串行停摆;
// 哈希完成后的重复 GET/Range 分段按 spool 代际 memo 复用,不再每请求
// 全量重哈希;spool 对象被改写后代际键证明不了「未变」,必须重算并如实
// 拒绝(不许 fail-open 缓存)。
func TestArchiveOpenHashDoesNotBlockSubmitOrRepeatGets(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, "report.txt"), []byte("archive payload"), 0o644); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	defer func() { _ = root.Close() }()
	info, present, err := root.Stat("report.txt")
	if err != nil || !present {
		t.Fatalf("Stat report: present=%v err=%v", present, err)
	}
	db := testutil.OpenControlClone(t)
	spool := filepath.Join(t.TempDir(), "spool")
	svc, err := NewArchiveService(db, ArchiveConfig{Roots: &archiveProbeRoots{path: rootPath},
		Authorizer: archiveAllowAuthorizer{}, SpoolRoot: spool})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })
	ctx := context.Background()
	op, uid, err := svc.Submit(ctx, ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items:  []ArchiveItem{{Path: "report.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}},
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}})
	if err != nil {
		t.Fatalf("Submit: %v", err)
	}
	if done := waitArchiveOperation(t, runner, op.ID); done.State != operation.StateSucceeded {
		t.Fatalf("archive operation state=%s error=%s", done.State, done.ErrorMessage)
	}

	// ---- phase 1: 慢哈希注入 —— GET 哈希进行中,并发 Submit 有界完成。
	origHash := hashArchiveFile
	defer func() { hashArchiveFile = origHash }()
	hashStarted := make(chan struct{})
	releaseHash := make(chan struct{})
	var startOnce sync.Once
	hashArchiveFile = func(ctx context.Context, src io.Reader, digest hash.Hash) (int64, error) {
		startOnce.Do(func() { close(hashStarted) })
		<-releaseHash
		return origHash(ctx, src, digest)
	}
	type openResult struct {
		snapshot ArchiveSnapshot
		err      error
	}
	firstOpen := make(chan openResult, 1)
	go func() {
		snapshot, err := svc.OpenArchive(ctx, "user-1", uid)
		firstOpen <- openResult{snapshot, err}
	}()
	select {
	case <-hashStarted:
	case <-time.After(5 * time.Second):
		close(releaseHash)
		t.Fatal("first GET never reached the archive hash")
	}
	submitDone := make(chan error, 1)
	go func() {
		if err := os.WriteFile(filepath.Join(rootPath, "second.txt"), []byte("second payload"), 0o644); err != nil {
			submitDone <- err
			return
		}
		second, present, err := root.Stat("second.txt")
		if err != nil || !present {
			submitDone <- fmt.Errorf("stat second source: present=%v err=%v", present, err)
			return
		}
		_, _, err = svc.Submit(ctx, ArchiveRequest{Principal: "user-1", RootID: testRootID,
			Items:  []ArchiveItem{{Path: "second.txt", Dev: second.Identity.Dev, Ino: second.Identity.Ino}},
			Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}})
		submitDone <- err
	}()
	select {
	case err := <-submitDone:
		if err != nil {
			close(releaseHash)
			t.Fatalf("concurrent Submit: %v", err)
		}
	case <-time.After(5 * time.Second):
		close(releaseHash)
		t.Fatal("Submit was blocked while an archive GET hash was in progress")
	}
	close(releaseHash)
	first := <-firstOpen
	if first.err != nil {
		t.Fatalf("first OpenArchive: %v", first.err)
	}
	firstETag := first.snapshot.ETag
	if err := first.snapshot.Close(); err != nil {
		t.Fatal(err)
	}

	// ---- phase 2: 重复 GET/Range 分段 —— memo 命中,零哈希调用。
	var hashCalls int32
	hashArchiveFile = func(context.Context, io.Reader, hash.Hash) (int64, error) {
		atomic.AddInt32(&hashCalls, 1)
		return 0, errs.E(errs.CodeInternal, "naslo-5j9a-test: memoized GET must not hash")
	}
	for i := 0; i < 2; i++ {
		repeat, err := svc.OpenArchive(ctx, "user-1", uid)
		if err != nil {
			t.Fatalf("repeat GET %d: %v", i+1, err)
		}
		if repeat.ETag != firstETag || repeat.Size != first.snapshot.Size {
			t.Fatalf("repeat GET %d etag=%s size=%d, want %s/%d", i+1, repeat.ETag, repeat.Size, firstETag, first.snapshot.Size)
		}
		if err := repeat.Close(); err != nil {
			t.Fatal(err)
		}
	}
	if n := atomic.LoadInt32(&hashCalls); n != 0 {
		t.Fatalf("repeat GETs re-hashed the spool %d times", n)
	}

	// ---- phase 3: spool 被改写 —— 代际键证明不了未变,重算并 typed 拒绝。
	hashArchiveFile = origHash
	archivePath := filepath.Join(spool, uid, "archive")
	f, err := os.OpenFile(archivePath, os.O_WRONLY|os.O_APPEND, 0o600)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := f.Write([]byte("tampered")); err != nil {
		t.Fatal(err)
	}
	if err := f.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.OpenArchive(ctx, "user-1", uid); !errs.Is(err, errs.CodeOperationUncertain) {
		t.Fatalf("OpenArchive after spool rewrite error=%v, want OPERATION_UNCERTAIN (no fail-open cache)", err)
	}
}
