package protection

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"math"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

type rawTarEntry struct {
	name            string
	typ             byte
	data            []byte
	link            string
	size            int64 // -1 uses len(data)
	mode            uint32
	modeSet         bool
	badCheck        bool
	badOwnerPadding bool
	badNumeric      bool
	badReserved     bool
}

type dumpTestStream struct {
	reader    io.Reader
	waitErr   error
	onRead    func()
	read      bool
	closed    bool
	waitCalls int
}

type dumpTestProvider struct {
	streams map[string][]byte
	calls   []string
}

func (p *dumpTestProvider) Dump(_ context.Context, _ string, name string) (DumpStream, error) {
	p.calls = append(p.calls, name)
	raw, ok := p.streams[name]
	if !ok {
		return nil, fmt.Errorf("unexpected dump path %q", name)
	}
	return newDumpTestStream(raw), nil
}

func (s *dumpTestStream) Read(p []byte) (int, error) {
	if !s.read {
		s.read = true
		if s.onRead != nil {
			s.onRead()
		}
	}
	return s.reader.Read(p)
}
func (s *dumpTestStream) Close() error { s.closed = true; return nil }
func (s *dumpTestStream) Wait() error  { s.waitCalls++; return s.waitErr }

func newDumpTestStream(raw []byte) *dumpTestStream {
	return &dumpTestStream{reader: bytes.NewReader(raw)}
}

func newDumpWorkspace(t *testing.T) *restoreWorkspace {
	t.Helper()
	rootPath := t.TempDir()
	root, err := openRestoreRoot(rootPath)
	if err != nil {
		t.Fatalf("openRestoreRoot: %v", err)
	}
	ws := &restoreWorkspace{root: root, targetRel: "target"}
	if err := ws.ensureTargetDir(); err != nil {
		ws.close()
		t.Fatalf("ensureTargetDir: %v", err)
	}
	if err := ws.ensureStagingDir("stage"); err != nil {
		ws.close()
		t.Fatalf("ensureStagingDir: %v", err)
	}
	t.Cleanup(func() {
		_ = ws.cleanupStaging()
		ws.close()
	})
	return ws
}

func makeRawTar(entries ...rawTarEntry) []byte {
	var out bytes.Buffer
	for _, entry := range entries {
		out.Write(makeRawTarHeader(entry))
		out.Write(entry.data)
		if rem := len(entry.data) % tarBlockSize; rem != 0 {
			out.Write(make([]byte, tarBlockSize-rem))
		}
	}
	out.Write(make([]byte, 2*tarBlockSize))
	return out.Bytes()
}

func makeRawTarHeader(entry rawTarEntry) []byte {
	header := make([]byte, tarBlockSize)
	copy(header[0:100], entry.name)
	mode := entry.mode
	if !entry.modeSet {
		mode = 0o600
	}
	putTarOctal(header[100:108], int64(mode))
	putTarOctal(header[108:116], 0)
	putTarOctal(header[116:124], 0)
	size := entry.size
	if size < 0 {
		size = int64(len(entry.data))
	}
	putTarOctal(header[124:136], size)
	putTarOctal(header[136:148], 0)
	for i := 148; i < 156; i++ {
		header[i] = ' '
	}
	header[156] = entry.typ
	copy(header[157:257], entry.link)
	copy(header[257:263], []byte("ustar\x00"))
	copy(header[263:265], []byte("00"))
	copy(header[265:269], []byte("user"))
	if entry.badOwnerPadding {
		header[270] = 'x'
	}
	copy(header[297:301], []byte("group"))
	if entry.badNumeric {
		header[108] = '8'
	}
	putTarOctal(header[329:337], 0)
	putTarOctal(header[337:345], 0)
	if entry.badReserved {
		header[500] = 1
	}
	var checksum int64
	for _, b := range header {
		checksum += int64(b)
	}
	copy(header[148:156], []byte(fmt.Sprintf("%06o\x00 ", checksum)))
	if entry.badCheck {
		header[0] ^= 1
	}
	return header
}

func TestResticDumpMode000RemainsReadableWhileStaged(t *testing.T) {
	ws := newDumpWorkspace(t)
	archive := makeRawTar(
		rawTarEntry{name: "snapshot/private", typ: '0', data: []byte("content"), size: -1, modeSet: true},
		rawTarEntry{name: "snapshot/privileged", typ: '0', data: []byte("safe"), size: -1, mode: 0o4755, modeSet: true},
	)
	stream := newDumpTestStream(archive)
	expected := map[string]ManifestItem{
		"private":    {RelativePath: "private", Type: "file", Size: int64(len("content")), Mode: restoreModePtr(0)},
		"privileged": {RelativePath: "privileged", Type: "file", Size: int64(len("safe")), Mode: restoreModePtr(0o755)},
	}
	if err := finishDump(context.Background(), stream, parseResticTar(context.Background(), stream, "/snapshot", expected, ws, true)); err != nil {
		t.Fatalf("parse restrictive-mode archive: %v", err)
	}
	for _, tc := range []struct {
		rel      string
		content  string
		wantPerm uint32
	}{
		{rel: "private", content: "content", wantPerm: 0},
		{rel: "privileged", content: "safe", wantPerm: 0o755},
	} {
		stagedRel := "snapshot/" + tc.rel
		fd, st, err := ws.openStaged(stagedRel)
		if err != nil {
			t.Fatalf("mode %#o staged file must remain readable for proof and publish: %v", tc.wantPerm, err)
		}
		if st.Perm != 0o600 {
			ws.closeStaged(fd)
			t.Fatalf("%s staging mode = %#o, want private readable 0600", tc.rel, st.Perm)
		}
		file := os.NewFile(uintptr(fd), tc.rel)
		got := make([]byte, len(tc.content))
		if n, err := file.ReadAt(got, 0); err != nil || n != len(got) || string(got) != tc.content {
			_ = file.Close()
			t.Fatalf("read staged %s = %q n=%d err=%v", tc.rel, got, n, err)
		}
		publishPerm := ws.stagedPublishPerm(stagedRel, st.Perm)
		if publishPerm != tc.wantPerm {
			_ = file.Close()
			t.Fatalf("%s publish mode = %#o, want %#o", tc.rel, publishPerm, tc.wantPerm)
		}
		if err := ws.chmodStaged(fd, publishPerm); err != nil {
			_ = file.Close()
			t.Fatalf("apply %s publish mode %#o: %v", tc.rel, publishPerm, err)
		}
		if err := file.Close(); err != nil {
			t.Fatalf("close %s: %v", tc.rel, err)
		}
		if err := ws.publishLinkedFile(stagedRel, tc.rel, st); err != nil {
			t.Fatalf("publish %s mode %#o: %v", tc.rel, publishPerm, err)
		}
		published, err := ws.probeTargetRel(tc.rel)
		if err != nil || !published.Present || !published.IsRegular || published.Perm != tc.wantPerm {
			t.Fatalf("published %s = %+v err=%v, want regular mode %#o", tc.rel, published, err, tc.wantPerm)
		}
	}
}

func TestResticDumpRejectsArchiveModeDriftFromAnchoredManifest(t *testing.T) {
	ws := newDumpWorkspace(t)
	archive := makeRawTar(rawTarEntry{
		name: "snapshot/file", typ: '0', data: []byte("content"), size: -1, mode: 0o644, modeSet: true,
	})
	stream := newDumpTestStream(archive)
	wantMode := uint32(0o600)
	expected := map[string]ManifestItem{
		"file": {RelativePath: "file", Type: "file", Size: int64(len("content")), Mode: &wantMode},
	}
	err := finishDump(context.Background(), stream, parseResticTar(context.Background(), stream, "/snapshot", expected, ws, true))
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("archive mode drift must refuse typed, got %v", err)
	}
	if st, err := ws.probeStaged("snapshot/file"); st.Present || (err != nil && !errs.Is(err, errs.CodeNotFound)) {
		t.Fatalf("mode-drifted bytes reached staging: %+v err=%v", st, err)
	}
}

func TestResticDumpRawFileUsesAnchoredManifestMode(t *testing.T) {
	ws := newDumpWorkspace(t)
	const stagedRel = "snapshot/raw"
	mode := uint32(0o751)
	stream := newDumpTestStream([]byte("raw bytes"))
	if err := finishDump(context.Background(), stream, copyDumpFile(context.Background(), stream, ws, stagedRel, int64(len("raw bytes")), &mode)); err != nil {
		t.Fatalf("copy raw single-file dump: %v", err)
	}
	fd, st, err := ws.openStaged(stagedRel)
	if err != nil {
		t.Fatalf("open raw single-file staging: %v", err)
	}
	file := os.NewFile(uintptr(fd), "raw")
	got, err := io.ReadAll(file)
	if err != nil || string(got) != "raw bytes" {
		_ = file.Close()
		t.Fatalf("raw staged content = %q err=%v", got, err)
	}
	if st.Perm != 0o600 || ws.stagedPublishPerm(stagedRel, st.Perm) != mode {
		t.Fatalf("raw staged/publish mode = %#o/%#o, want private 0600 / anchored %#o", st.Perm, ws.stagedPublishPerm(stagedRel, st.Perm), mode)
	}
	if err := ws.chmodStaged(fd, mode); err != nil {
		t.Fatalf("apply anchored raw mode: %v", err)
	}
	if err := file.Close(); err != nil {
		t.Fatal(err)
	}
	if err := ws.publishLinkedFile(stagedRel, "raw", st); err != nil {
		t.Fatalf("publish raw file: %v", err)
	}
	if published, err := ws.probeTargetRel("raw"); err != nil || !published.Present || published.Perm != mode {
		t.Fatalf("published raw mode = %+v err=%v, want %#o", published, err, mode)
	}
}

func restoreModePtr(mode uint32) *uint32 { return &mode }

func putTarOctal(field []byte, value int64) {
	for i := range field {
		field[i] = '0'
	}
	field[len(field)-1] = 0
	digits := fmt.Sprintf("%o", value)
	copy(field[len(field)-1-len(digits):len(field)-1], digits)
}

func TestResticDumpRejectsUntrustedArchiveShapesAndReaps(t *testing.T) {
	expected := map[string]ManifestItem{"a.txt": {RelativePath: "a.txt", Type: "file", Size: 3}}
	valid := makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1})
	truncatedTerminator := append([]byte(nil), valid[:len(valid)-tarBlockSize]...)
	truncatedPayload := append([]byte(nil), makeRawTarHeader(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: 3})...)
	truncatedPayload = append(truncatedPayload, []byte("ab")...)
	truncatedPayload = append(truncatedPayload, make([]byte, 2*tarBlockSize)...)
	cases := []struct {
		name    string
		archive []byte
	}{
		{"parent traversal", makeRawTar(rawTarEntry{name: "snapshot/../escape", typ: '0', data: []byte("abc"), size: -1})},
		{"absolute path", makeRawTar(rawTarEntry{name: "/snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1})},
		{"noncanonical path", makeRawTar(rawTarEntry{name: "snapshot//a.txt", typ: '0', data: []byte("abc"), size: -1})},
		{"outside manifest", makeRawTar(rawTarEntry{name: "snapshot/other", typ: '0', data: []byte("abc"), size: -1})},
		{"duplicate", makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1}, rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1})},
		{"symbolic link", makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '2', link: "target"})},
		{"hard link", makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '1', link: "target"})},
		{"device", makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '3'})},
		{"pax metadata", makeRawTar(rawTarEntry{name: "PaxHeader", typ: 'x'})},
		{"size mismatch", makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abcd"), size: -1})},
		{"bad checksum", makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1, badCheck: true})},
		{"bad numeric metadata", makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1, badNumeric: true})},
		{"bad owner metadata padding", makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1, badOwnerPadding: true})},
		{"nonzero reserved metadata", makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1, badReserved: true})},
		{"truncated payload", truncatedPayload},
		{"truncated terminator", truncatedTerminator},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := newDumpWorkspace(t)
			stream := newDumpTestStream(tc.archive)
			parseErr := parseResticTar(context.Background(), stream, "/snapshot", expected, ws, true)
			err := finishDump(context.Background(), stream, parseErr)
			if err == nil {
				t.Fatal("malformed archive was accepted")
			}
			if stream.waitCalls != 1 {
				t.Fatalf("stream Wait calls = %d, want 1", stream.waitCalls)
			}
			if parseErr != nil && !stream.closed {
				t.Fatal("parser failure did not close stdout before reaping")
			}
		})
	}
}

func TestResticDumpRejectsOversizedTrailerAndNonzeroExit(t *testing.T) {
	expected := map[string]ManifestItem{"a.txt": {RelativePath: "a.txt", Type: "file", Size: 3}}
	valid := makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1})
	oversized := append(append([]byte(nil), valid...), make([]byte, 2*tarBlockSize)...)
	for _, tc := range []struct {
		name    string
		archive []byte
		waitErr error
	}{
		{"archive budget", oversized, nil},
		{"nonzero exit", valid, errors.New("restic exited 1")},
	} {
		t.Run(tc.name, func(t *testing.T) {
			ws := newDumpWorkspace(t)
			stream := newDumpTestStream(tc.archive)
			stream.waitErr = tc.waitErr
			parseErr := parseResticTar(context.Background(), stream, "/snapshot", expected, ws, true)
			err := finishDump(context.Background(), stream, parseErr)
			if err == nil {
				t.Fatal("oversized or unsuccessful dump was accepted")
			}
			if stream.waitCalls != 1 {
				t.Fatalf("stream Wait calls = %d, want 1", stream.waitCalls)
			}
		})
	}
}

func TestResticDumpCancellationClosesAndReaps(t *testing.T) {
	ws := newDumpWorkspace(t)
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	stream := newDumpTestStream(makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1}))
	parseErr := parseResticTar(ctx, stream, "/snapshot", map[string]ManifestItem{
		"a.txt": {RelativePath: "a.txt", Type: "file", Size: 3},
	}, ws, true)
	err := finishDump(ctx, stream, parseErr)
	if !errors.Is(err, context.Canceled) {
		t.Fatalf("cancelled parser error = %v, want context.Canceled", err)
	}
	if !stream.closed || stream.waitCalls != 1 {
		t.Fatalf("cancel cleanup closed=%v WaitCalls=%d", stream.closed, stream.waitCalls)
	}
}

// TestFinishDumpCancelKillArtifactStaysUncertain — 取消竞态形状(护栏,
// naslo-mb1m):取消击杀可以落在 Read 停驻中——子进程死于 SIGKILL,Read
// 以 EOF 浮出,解析给出「truncated」伪结论(流被调用者杀死,截断不是证
// 据),Wait 携带 ErrUncertain(caller cancelled)。ctx 事实先行:该伪结
// 论不得把被杀流的结算降级为确定性 FAILED(取消 → interrupted 语义不回
// 归)。
func TestFinishDumpCancelKillArtifactStaysUncertain(t *testing.T) {
	ws := newDumpWorkspace(t)
	expected := map[string]ManifestItem{"a.txt": {RelativePath: "a.txt", Type: "file", Size: 3}}
	// A genuinely truncated archive stands in for the EOF artifact the cancel
	// kill produces; the parse runs on a LIVE ctx so the conclusion is the
	// typed truncation word, not a ctx error (the parked-in-Read race shape).
	truncated := makeRawTarHeader(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: 3})
	truncated = append(truncated, []byte("ab")...)
	stream := newDumpTestStream(truncated)
	parseErr := parseResticTar(context.Background(), stream, "/snapshot", expected, ws, true)
	if parseErr == nil || !errs.Is(parseErr, errs.CodeDependencyBlocked) {
		t.Fatalf("the artifact shape must surface as the typed truncation word, got %v", parseErr)
	}
	cancelledCtx, cancel := context.WithCancel(context.Background())
	cancel()
	stream.waitErr = killFamilyWaitErr("caller cancelled")
	err := finishDump(cancelledCtx, stream, parseErr)
	if !errors.Is(err, ErrUncertain) {
		t.Fatalf("a parse conclusion reached on a caller-killed stream must stay uncertain, got %v", err)
	}
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("the cancel outcome must keep the observation words, got %v", err)
	}
}

// killFamilyWaitErr is the wait error the real adapter produces for any kill
// cause (executil kill family → extractionUncertain flattens the code into an
// ErrUncertain-wrapped message): the EPIPE death OUR OWN stdout close induces
// when the parser aborts mid-stream, and the cancel/timeout kills alike. The
// protection-domain face cannot distinguish them by code — only by ctx facts.
func killFamilyWaitErr(cause string) error {
	return fmt.Errorf("%w: fake: dump child killed (%s)", ErrUncertain, cause)
}

// TestFinishDumpParseVerdictOutranksInducedKill — naslo-mb1m 红测(seam 级):
// 解析在中途给出确定性违规结论(额外路径/size 不符)后,为收割子进程而
// Close stdout 造成的 EPIPE 死亡(kill 类 waitErr)是放弃抽取的产物,
// 不是结局事实——waitErr 只作 message 取证,不得进错误链把确定性
// FAILED 升级成 interrupted。修前 errors.Join 命中 errors.Is(ErrUncertain)
// 即红。
func TestFinishDumpParseVerdictOutranksInducedKill(t *testing.T) {
	expected := map[string]ManifestItem{
		"a.txt": {RelativePath: "a.txt", Type: "file", Size: 3},
		"b.txt": {RelativePath: "b.txt", Type: "file", Size: 4},
	}
	cases := []struct {
		name     string
		archive  []byte
		wantWord string
	}{
		{"extra path mid-stream", makeRawTar(
			rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1},
			rawTarEntry{name: "snapshot/extra", typ: '0', data: []byte("zz"), size: -1}),
			"names a path outside the anchored manifest"},
		{"size mismatch mid-stream", makeRawTar(
			rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1},
			rawTarEntry{name: "snapshot/b.txt", typ: '0', data: []byte("abcd"), size: 9}),
			"file size disagrees with the anchored manifest"},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			ws := newDumpWorkspace(t)
			stream := newDumpTestStream(tc.archive)
			stream.waitErr = killFamilyWaitErr("signaled externally (killed): our own EPIPE")
			parseErr := parseResticTar(context.Background(), stream, "/snapshot", expected, ws, true)
			if parseErr == nil {
				t.Fatal("the injected violation must produce a parse error")
			}
			err := finishDump(context.Background(), stream, parseErr)
			if errors.Is(err, ErrUncertain) {
				t.Fatalf("kill-family waitErr joined the chain and promoted the deterministic parse verdict to uncertain: %v", err)
			}
			if !errs.Is(err, errs.CodeDependencyBlocked) {
				t.Fatalf("the parse verdict must decide the outcome typed, got %v", err)
			}
			if !strings.Contains(err.Error(), tc.wantWord) {
				t.Fatalf("outcome message lost the typed parse word %q: %v", tc.wantWord, err)
			}
			if !strings.Contains(err.Error(), "our own EPIPE") {
				t.Fatalf("kill-family waitErr must survive as message-only evidence: %v", err)
			}
		})
	}
}

func TestResticDumpPinnedStagingSurvivesRenameAndCleanupLeavesSubstitute(t *testing.T) {
	root := t.TempDir()
	outside := t.TempDir()
	sentinel := filepath.Join(outside, "sentinel")
	if err := os.WriteFile(sentinel, []byte("outside"), 0o600); err != nil {
		t.Fatal(err)
	}
	pinnedRoot, err := openRestoreRoot(root)
	if err != nil {
		t.Fatal(err)
	}
	ws := &restoreWorkspace{root: pinnedRoot, targetRel: "target"}
	if err := ws.ensureTargetDir(); err != nil {
		t.Fatal(err)
	}
	if err := ws.ensureStagingDir("stage"); err != nil {
		t.Fatal(err)
	}
	defer ws.close()
	target := filepath.Join(root, "target")
	moved := filepath.Join(target, "moved")
	stream := newDumpTestStream(makeRawTar(rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("abc"), size: -1}))
	stream.onRead = func() {
		if err := os.Rename(filepath.Join(target, "stage"), moved); err != nil {
			t.Fatalf("rename pinned stage: %v", err)
		}
		if err := os.Symlink(outside, filepath.Join(target, "stage")); err != nil {
			t.Fatalf("plant same-name substitute: %v", err)
		}
	}
	expected := map[string]ManifestItem{"a.txt": {RelativePath: "a.txt", Type: "file", Size: 3}}
	parseErr := parseResticTar(context.Background(), stream, "/snapshot", expected, ws, true)
	if err := finishDump(context.Background(), stream, parseErr); err != nil {
		t.Fatalf("parse renamed staging stream: %v", err)
	}
	staged := filepath.Join(moved, "snapshot", "a.txt")
	got, err := os.ReadFile(staged)
	if err != nil || string(got) != "abc" {
		t.Fatalf("pinned staged bytes = %q err=%v", got, err)
	}
	if err := ws.cleanupStaging(); err != nil {
		t.Fatalf("cleanup pinned moved staging: %v", err)
	}
	entries, err := os.ReadDir(outside)
	if err != nil || len(entries) != 1 || entries[0].Name() != "sentinel" {
		t.Fatalf("replacement target changed: entries=%v err=%v", entries, err)
	}
	if got, err := os.ReadFile(sentinel); err != nil || string(got) != "outside" {
		t.Fatalf("replacement sentinel = %q err=%v", got, err)
	}
	movedEntries, err := os.ReadDir(moved)
	if err != nil || len(movedEntries) != 0 {
		t.Fatalf("pinned moved staging not cleared: entries=%v err=%v", movedEntries, err)
	}
	if _, err := os.Lstat(filepath.Join(target, "stage")); err != nil {
		t.Fatalf("same-name replacement was removed: %v", err)
	}
}

func TestResticDumpPathValidationIsAnchored(t *testing.T) {
	if err := validateDumpManifestItem(ManifestItem{RelativePath: "../outside", Type: "file", Size: 1}); err == nil {
		t.Fatal("manifest traversal was accepted")
	}
	if err := validateDumpManifestItem(ManifestItem{RelativePath: "a", Type: "symlink", Size: 0}); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("special anchored node error = %v, want UNSUPPORTED", err)
	}
}

func TestDumpArchiveBudgetRejectsNearMaxSizesWithoutWrap(t *testing.T) {
	for _, size := range []int64{math.MaxInt64, math.MaxInt64 - 1, math.MaxInt64 - 1024} {
		t.Run(fmt.Sprintf("size_%d", size), func(t *testing.T) {
			budget, ok := dumpArchiveBudget(map[string]ManifestItem{
				"huge": {RelativePath: "huge", Type: "file", Size: size},
			})
			if ok {
				t.Fatalf("budget for size %d wrapped or was accepted: %d", size, budget)
			}
		})
	}
}

func TestDumpArchiveBudgetRoundsFileSizeToTarBlock(t *testing.T) {
	budget, ok := dumpArchiveBudget(map[string]ManifestItem{
		"file": {RelativePath: "file", Type: "file", Size: tarBlockSize + 1},
	})
	if !ok {
		t.Fatal("valid file budget was rejected")
	}
	const want = int64(2*tarBlockSize + 2*tarBlockSize + 2*tarBlockSize)
	if budget != want {
		t.Fatalf("archive budget = %d, want %d", budget, want)
	}
}

func TestResticDumpBatchesSelectedSiblingFilesInOneParentTar(t *testing.T) {
	ws := newDumpWorkspace(t)
	coverage := []ManifestItem{
		{RelativePath: "a.txt", Type: "file", Size: 3},
		{RelativePath: "b.txt", Type: "file", Size: 4},
		{RelativePath: "unselected.txt", Type: "file", Size: 5},
	}
	archive := makeRawTar(
		rawTarEntry{name: "snapshot/a.txt", typ: '0', data: []byte("aaa"), size: -1},
		rawTarEntry{name: "snapshot/b.txt", typ: '0', data: []byte("bbbb"), size: -1},
		rawTarEntry{name: "snapshot/unselected.txt", typ: '0', data: []byte("xxxxx"), size: -1},
	)
	dumper := &dumpTestProvider{streams: map[string][]byte{"/snapshot": archive}}
	wanted := coverage[:2]
	if err := extractManifestDump(context.Background(), dumper, "snapshot-id", "/snapshot", coverage, wanted, ws); err != nil {
		t.Fatalf("extract grouped sibling files: %v", err)
	}
	if len(dumper.calls) != 1 || dumper.calls[0] != "/snapshot" {
		t.Fatalf("dump spawn paths = %v, want one parent directory dump", dumper.calls)
	}
	for rel, want := range map[string]string{"snapshot/a.txt": "aaa", "snapshot/b.txt": "bbbb"} {
		fd, _, err := ws.openStaged(rel)
		if err != nil {
			t.Fatalf("open selected %s: %v", rel, err)
		}
		file := os.NewFile(uintptr(fd), rel)
		got, err := io.ReadAll(file)
		_ = file.Close()
		if err != nil || string(got) != want {
			t.Fatalf("selected %s = %q err=%v, want %q", rel, got, err, want)
		}
	}
	if st, err := ws.probeStaged("snapshot/unselected.txt"); err != nil || st.Present {
		t.Fatalf("unselected sibling was materialized: %+v err=%v", st, err)
	}
}
