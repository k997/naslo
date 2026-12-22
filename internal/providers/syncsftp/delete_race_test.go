package syncsftp

// delete_race_test.go — 条件删除「围栏→动作」TOCTOU 收窄(naslo-yl43)的
// wire 层钉测。票面 P2:修前删除是 fence(重读摘要)→ remove(公开路径)
// 的 check-then-act,窗口内目的端被并发置换/新增时 remove 删掉的是并发
// 新内容(§8.2「一侧删除,另一侧已修改 → 保留修改内容」被撕破)。
//
// 与 vertical_test.go 的分工:本文件用直接构造的 sftpClient(stdin/stdout
// 是 io.Pipe,无需 SSH/拨号)对一个 wire 层脚本服务器跑 deleteFenced,
// 服务端可控地注入「围栏通过后、动作执行前」的确定性交错(修前红在此
// 复现);真实 OpenSSH 上的同族交错由 TestVerticalSFTPDeleteFenceRace 用
// docker exec 独立通道钉死。脚本服务器的经典 RENAME 语义(目标已存在
// 确定性失败、缺席源 NO_SUCH_FILE、缺席目标正常改名)按真机钉测
// TestVerticalSFTPRenameSemantics 实现,不凭想象。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"

	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
)

// isStagingPath 判定一个完整远端路径是否落在暂存名空间(暂存名只会以
// "<dir>/" + tempPrefix 形态出现)。
func isStagingPath(p string) bool { return strings.Contains(p, "/"+tempPrefix) }

// fakeDeleteServer 说条件删除所需的 wire 子集(open/read/close/stat/
// rename/remove),文件树与交错注入全部服务端可控。
type fakeDeleteServer struct {
	mu    sync.Mutex
	files map[string]string

	// interleaveBeforeAct(path):服务端执行「公开路径 path 上的破坏性
	// 动作」(remove(path),或以 path 为源的改名)之前注入并发写者。
	// 修前该动作是 remove(公开路径);收窄后是捕获改名(公开路径→暂存
	// 名)——同一个服务端时序点,两种实现都必须在它面前守法。
	interleaveBeforeAct func(s *fakeDeleteServer, path string)
	// interleaveAfterCapture(publicPath):捕获改名(公开路径→暂存名)
	// 成功执行之后注入并发写者(在公开路径创建新内容 = 「新增」交错)。
	interleaveAfterCapture func(s *fakeDeleteServer, publicPath string)

	// failStagingOpen:暂存名(tempPrefix 前缀)的 OPEN 一律拒绝(捕获
	// 面重验读失败的注入)。
	failStagingOpen bool
	// failStagingRemove:暂存名的 REMOVE 一律拒绝(动作失败的注入)。
	failStagingRemove bool
	// failPublicRename:以公开路径为源的改名一律拒绝(捕获失败的注入;
	// 不影响以暂存名为源的放回)。
	failPublicRename bool
	// failRestore:以暂存名为源、公开路径为目标的改名一律拒绝(放回
	// 失败的注入)。
	failRestore bool

	// renames 统计成功执行的 RENAME(断言拒绝面零捕获)。
	renames int
}

func startFakeDeleteServer(t *testing.T, srv *fakeDeleteServer) *sftpClient {
	t.Helper()
	reqR, clientW := io.Pipe()
	clientR, respW := io.Pipe()
	t.Cleanup(func() { _ = clientW.Close() })
	go func() {
		defer func() { _ = reqR.Close() }()
		defer func() { _ = respW.Close() }()
		srv.serve(reqR, respW)
	}()
	return &sftpClient{stdin: clientW, stdout: clientR, extensions: map[string]string{}}
}

func (s *fakeDeleteServer) serve(r io.Reader, w io.Writer) {
	for {
		typ, payload, err := readFrame(r)
		if err != nil {
			return
		}
		d := &sfpDec{buf: payload}
		id, err := d.u32()
		if err != nil {
			return
		}
		if !s.answer(typ, id, d, w) {
			return
		}
	}
}

func (s *fakeDeleteServer) writeStatus(w io.Writer, id, code uint32, msg string) bool {
	var e sfpEnc
	e.byteVal(fxpStatus)
	e.u32(id)
	e.u32(code)
	e.str(msg)
	e.str("")
	return writeFrame(w, e.buf.Bytes()) == nil
}

// answer 处理一个请求并写应答;返回 false 终止服务循环。
func (s *fakeDeleteServer) answer(typ byte, id uint32, d *sfpDec, w io.Writer) bool {
	switch typ {
	case fxpOpen:
		path, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		_, present := s.files[path]
		failOpen := s.failStagingOpen && isStagingPath(path)
		s.mu.Unlock()
		if failOpen {
			return s.writeStatus(w, id, statusFailure, "staging open refused by script")
		}
		if !present {
			return s.writeStatus(w, id, statusNoSuchFile, "no such file")
		}
		var e sfpEnc
		e.byteVal(fxpHandle)
		e.u32(id)
		e.str("file:" + path)
		return writeFrame(w, e.buf.Bytes()) == nil
	case fxpRead:
		handle, err := d.str()
		if err != nil {
			return false
		}
		off, err := d.u64()
		if err != nil {
			return false
		}
		want, err := d.u32()
		if err != nil {
			return false
		}
		s.mu.Lock()
		content := s.files[strings.TrimPrefix(handle, "file:")]
		s.mu.Unlock()
		if off >= uint64(len(content)) {
			return s.writeStatus(w, id, statusEOF, "end of file")
		}
		end := uint64(len(content))
		if off+uint64(want) < end {
			end = off + uint64(want)
		}
		var e sfpEnc
		e.byteVal(fxpData)
		e.u32(id)
		e.str(string(content[off:end]))
		return writeFrame(w, e.buf.Bytes()) == nil
	case fxpClose:
		if _, err := d.str(); err != nil {
			return false
		}
		return s.writeStatus(w, id, statusOK, "")
	case fxpStat, fxpLstat:
		// LSTAT(naslo-twpdy 围栏的观察原语)在本脚本树上与 STAT 同答:
		// 本树的条目都是常规文件,路径自身类型 = 解引用类型。symlink
		// 场景由 symlink_fence_test.go 的专用服务器区分两个面。
		path, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		content, present := s.files[path]
		s.mu.Unlock()
		if !present {
			return s.writeStatus(w, id, statusNoSuchFile, "no such file")
		}
		var e sfpEnc
		e.byteVal(fxpAttrs)
		e.u32(id)
		e.u32(attrSize | attrPerms)
		e.u64(uint64(len(content)))
		e.u32(permRegular)
		return writeFrame(w, e.buf.Bytes()) == nil
	case fxpReadlink:
		// 本脚本树没有链接:非链接路径上真实服务器对 READLINK 应答
		// 失败(OpenSSH 对非 symlink 的 readlink(2) 以非零 errno 失败
		// → STATUS FAILURE)——围栏按「不是链接」结算放行。
		if _, err := d.str(); err != nil {
			return false
		}
		return s.writeStatus(w, id, statusFailure, "not a symlink")
	case fxpRename:
		oldPath, err := d.str()
		if err != nil {
			return false
		}
		newPath, err := d.str()
		if err != nil {
			return false
		}
		oldIsStaging := isStagingPath(oldPath)
		s.mu.Lock()
		if s.interleaveBeforeAct != nil && !oldIsStaging {
			hook := s.interleaveBeforeAct
			path := oldPath
			s.mu.Unlock()
			hook(s, path)
			s.mu.Lock()
		}
		if s.failPublicRename && !oldIsStaging {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusFailure, "rename refused by script")
		}
		if s.failRestore && oldIsStaging && !isStagingPath(newPath) {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusFailure, "restore rename refused by script")
		}
		content, srcOK := s.files[oldPath]
		if !srcOK {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusNoSuchFile, "no such file")
		}
		// 经典 RENAME 对已存在目标是确定性失败(真机钉:OpenSSH link-based
		// race-free rename,EEXIST→FAILURE,TestVerticalSFTPRenameSemantics)。
		if _, occupied := s.files[newPath]; occupied {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusFailure, "target exists")
		}
		delete(s.files, oldPath)
		s.files[newPath] = content
		s.renames++
		capture := !oldIsStaging && isStagingPath(newPath)
		var afterCapture func(*fakeDeleteServer, string)
		if capture {
			afterCapture = s.interleaveAfterCapture
		}
		public := oldPath
		s.mu.Unlock()
		if afterCapture != nil {
			afterCapture(s, public)
		}
		return s.writeStatus(w, id, statusOK, "")
	case fxpRemove:
		path, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		if s.interleaveBeforeAct != nil && !isStagingPath(path) {
			hook := s.interleaveBeforeAct
			target := path
			s.mu.Unlock()
			hook(s, target)
			s.mu.Lock()
		}
		failRemove := s.failStagingRemove && isStagingPath(path)
		_, present := s.files[path]
		if !present {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusNoSuchFile, "no such file")
		}
		if failRemove {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusFailure, "staging remove refused by script")
		}
		delete(s.files, path)
		s.mu.Unlock()
		return s.writeStatus(w, id, statusOK, "")
	default:
		return s.writeStatus(w, id, statusOpUnsupp, "scripted server: unsupported request")
	}
}

// file 返回服务端树里一个路径的当前字节。
func (s *fakeDeleteServer) file(path string) (string, bool) {
	s.mu.Lock()
	defer s.mu.Unlock()
	content, ok := s.files[path]
	return content, ok
}

// stagingLeftovers 列出滞留在暂存名空间的对象(枚举面不可见 ≠ 不存在;
// 钉测直接查树)。
func (s *fakeDeleteServer) stagingLeftovers() []string {
	s.mu.Lock()
	defer s.mu.Unlock()
	var out []string
	for p := range s.files {
		if isStagingPath(p) {
			out = append(out, p)
		}
	}
	return out
}

// runFencedDelete 在脚本服务器上跑一次 deleteFenced。
func runFencedDelete(t *testing.T, srv *fakeDeleteServer, expectedVersion string) error {
	t.Helper()
	client := startFakeDeleteServer(t, srv)
	tr := &Transport{endpoints: Registry{}}
	return tr.deleteFenced(context.Background(), client, "/dst", "", "race.txt", expectedVersion)
}

func shaToken(content string) string {
	sum := sha256.Sum256([]byte(content))
	return "sha256:" + hex.EncodeToString(sum[:])
}

// TestDeleteFenceRaceReplacementMustRefuse — 票面验收场景(修前红):
// 围栏通过后、动作执行前,目的端被并发置换为新内容。条件删除必须被拒
// (ErrDestinationChanged)且新内容原样存活——修前 remove(公开路径)
// 删掉并发新内容并冒充成功删除。
func TestDeleteFenceRaceReplacementMustRefuse(t *testing.T) {
	srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
	srv.interleaveBeforeAct = func(s *fakeDeleteServer, _ string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.files["/dst/race.txt"] = "newer-bytes" // 并发置换者赢了围栏→动作窗
	}

	err := runFencedDelete(t, srv, shaToken("authorized-bytes"))
	if !errors.Is(err, domainsync.ErrDestinationChanged) {
		t.Fatalf("raced delete must refuse with ErrDestinationChanged, got %v", err)
	}
	got, ok := srv.file("/dst/race.txt")
	if !ok || got != "newer-bytes" {
		t.Fatalf("the concurrent replacement must survive the refused delete: got %q exists=%v", got, ok)
	}
	if leftovers := srv.stagingLeftovers(); len(leftovers) != 0 {
		t.Fatalf("the refused delete must not strand anything in staging, leftovers=%v", leftovers)
	}
}

// TestDeleteFenceRaceAdditionAfterCaptureSurvives — 「新增」交错:捕获
// 改名之后、删除暂存名之前,并发写者在公开路径创建新内容。已获授权的
// 删除照常执行(删的是捕获并重验过的旧对象),新增内容必须存活。
func TestDeleteFenceRaceAdditionAfterCaptureSurvives(t *testing.T) {
	srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
	srv.interleaveAfterCapture = func(s *fakeDeleteServer, public string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.files[public] = "reborn-bytes" // 写者在缺席的公开路径上新建
	}

	err := runFencedDelete(t, srv, shaToken("authorized-bytes"))
	if err != nil {
		t.Fatalf("the authorized delete of the captured object must succeed, got %v", err)
	}
	if got, ok := srv.file("/dst/race.txt"); !ok || got != "reborn-bytes" {
		t.Fatalf("content added after the capture must survive the authorized delete: got %q exists=%v", got, ok)
	}
	if leftovers := srv.stagingLeftovers(); len(leftovers) != 0 {
		t.Fatalf("completed delete must not strand anything in staging, leftovers=%v", leftovers)
	}
}

// TestDeleteFenceRaceStrandedWhenNewerOccupantBlocksRestore — 拒绝面放回
// 被更新的占用者挡住(no-replace 放回确定性失败):删除仍按
// ErrDestinationChanged 拒绝,被捕获对象滞留暂存名空间(未删除、字节
// 保留),公开路径属于最新内容。
func TestDeleteFenceRaceStrandedWhenNewerOccupantBlocksRestore(t *testing.T) {
	srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
	srv.interleaveBeforeAct = func(s *fakeDeleteServer, _ string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.files["/dst/race.txt"] = "replacement-bytes" // 置换赢了围栏→捕获窗
	}
	srv.interleaveAfterCapture = func(s *fakeDeleteServer, public string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.files[public] = "reborn-newest" // 更新的写者再占公开路径,挡住放回
	}

	err := runFencedDelete(t, srv, shaToken("authorized-bytes"))
	if !errors.Is(err, domainsync.ErrDestinationChanged) {
		t.Fatalf("raced delete must still settle as ErrDestinationChanged, got %v", err)
	}
	if !strings.Contains(err.Error(), "stranded") {
		t.Fatalf("the stranding of the displaced object must ride the refusal, got %v", err)
	}
	if got, ok := srv.file("/dst/race.txt"); !ok || got != "reborn-newest" {
		t.Fatalf("the public path belongs to the newest writer: got %q exists=%v", got, ok)
	}
	leftovers := srv.stagingLeftovers()
	if len(leftovers) != 1 {
		t.Fatalf("the displaced object must be stranded exactly once in staging, leftovers=%v", leftovers)
	}
	if got, ok := srv.file(leftovers[0]); !ok || got != "replacement-bytes" {
		t.Fatalf("the stranded object must preserve the displaced bytes (not deleted): got %q exists=%v", got, ok)
	}
}

// TestDeleteFenceRejectsWithoutDisturbingThePath — 路径面围栏的既有词汇
// 不因收窄漂移:漂移/坏 token 拒绝为 ErrDestinationChanged,缺席拒绝为
// ErrDestinationMissing,且拒绝面零捕获(不触碰公开路径的存在性)。
func TestDeleteFenceRejectsWithoutDisturbingThePath(t *testing.T) {
	t.Run("drifted version refuses at the path face", func(t *testing.T) {
		srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
		if err := runFencedDelete(t, srv, shaToken("other-content")); !errors.Is(err, domainsync.ErrDestinationChanged) {
			t.Fatalf("drifted delete must refuse, got %v", err)
		}
		if got, ok := srv.file("/dst/race.txt"); !ok || got != "authorized-bytes" {
			t.Fatalf("the refused delete must leave the path untouched: got %q exists=%v", got, ok)
		}
		if srv.renames != 0 {
			t.Fatalf("the path-face refusal must not capture anything, renames=%d", srv.renames)
		}
	})
	t.Run("malformed token refuses", func(t *testing.T) {
		srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
		if err := runFencedDelete(t, srv, "not-a-token"); !errors.Is(err, domainsync.ErrDestinationChanged) {
			t.Fatalf("malformed token must refuse, got %v", err)
		}
		if _, ok := srv.file("/dst/race.txt"); !ok {
			t.Fatal("the refused delete must leave the object in place")
		}
	})
	t.Run("missing object refuses typed", func(t *testing.T) {
		srv := &fakeDeleteServer{files: map[string]string{}}
		if err := runFencedDelete(t, srv, shaToken("authorized-bytes")); !errors.Is(err, domainsync.ErrDestinationMissing) {
			t.Fatalf("missing object must refuse with ErrDestinationMissing, got %v", err)
		}
	})
}

// TestDeleteFenceVanishedBetweenFenceAndActIsTypedMissing — 围栏后、动作
// 前对象被并发删除:typed ErrDestinationMissing(冻结事实已漂移,交引擎
// 按跳过处置),不是裸 NO_SUCH_FILE,更不是成功。
func TestDeleteFenceVanishedBetweenFenceAndActIsTypedMissing(t *testing.T) {
	srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
	srv.interleaveBeforeAct = func(s *fakeDeleteServer, path string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		delete(s.files, path) // 并发删除者先到
	}

	if err := runFencedDelete(t, srv, shaToken("authorized-bytes")); !errors.Is(err, domainsync.ErrDestinationMissing) {
		t.Fatalf("vanished-in-window object must settle as ErrDestinationMissing, got %v", err)
	}
}

// TestDeleteFenceHardFailuresRestoreOrStayUncertain — 捕获/重验/动作/放回
// 各面硬失败的三态结算:可放回 → 按原始原因结算且世界回到调用前;
// 放回失败且公开路径状态不可证 → OBSERVATION_STALE(结果不明,绝不冒充
// 成功或拒绝)。
func TestDeleteFenceHardFailuresRestoreOrStayUncertain(t *testing.T) {
	t.Run("capture failure with the path still present settles raw", func(t *testing.T) {
		srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
		srv.failPublicRename = true
		err := runFencedDelete(t, srv, shaToken("authorized-bytes"))
		if err == nil || !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("a hard capture failure must settle as the raw typed error, got %v", err)
		}
		if got, ok := srv.file("/dst/race.txt"); !ok || got != "authorized-bytes" {
			t.Fatalf("the object must stay untouched at the public path: got %q exists=%v", got, ok)
		}
		if leftovers := srv.stagingLeftovers(); len(leftovers) != 0 {
			t.Fatalf("a failed capture must not strand anything, leftovers=%v", leftovers)
		}
	})
	t.Run("re-verify read failure restores the object and settles raw", func(t *testing.T) {
		srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
		srv.failStagingOpen = true
		err := runFencedDelete(t, srv, shaToken("authorized-bytes"))
		if err == nil || !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("a hard re-verify failure must settle as the raw typed error, got %v", err)
		}
		if got, ok := srv.file("/dst/race.txt"); !ok || got != "authorized-bytes" {
			t.Fatalf("the captured object must be restored to the public path: got %q exists=%v", got, ok)
		}
		if leftovers := srv.stagingLeftovers(); len(leftovers) != 0 {
			t.Fatalf("the restored object must not stay in staging, leftovers=%v", leftovers)
		}
	})
	t.Run("remove failure restores the object and settles raw", func(t *testing.T) {
		srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
		srv.failStagingRemove = true
		err := runFencedDelete(t, srv, shaToken("authorized-bytes"))
		if err == nil || !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("a hard remove failure must settle as the raw typed error, got %v", err)
		}
		if got, ok := srv.file("/dst/race.txt"); !ok || got != "authorized-bytes" {
			t.Fatalf("the captured object must be restored to the public path: got %q exists=%v", got, ok)
		}
		if leftovers := srv.stagingLeftovers(); len(leftovers) != 0 {
			t.Fatalf("the restored object must not stay in staging, leftovers=%v", leftovers)
		}
	})
	t.Run("unprovable state after a blocked restore settles OBSERVATION_STALE", func(t *testing.T) {
		srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
		srv.interleaveBeforeAct = func(s *fakeDeleteServer, _ string) {
			s.mu.Lock()
			defer s.mu.Unlock()
			s.files["/dst/race.txt"] = "replacement-bytes"
		}
		srv.failRestore = true
		err := runFencedDelete(t, srv, shaToken("authorized-bytes"))
		if !errs.Is(err, errs.CodeObservationStale) {
			t.Fatalf("a blocked restore with an unprovable path state must settle OBSERVATION_STALE, got %v", err)
		}
		leftovers := srv.stagingLeftovers()
		if len(leftovers) != 1 {
			t.Fatalf("the displaced object must remain in staging (not deleted), leftovers=%v", leftovers)
		}
		if got, ok := srv.file(leftovers[0]); !ok || got != "replacement-bytes" {
			t.Fatalf("the stranded bytes must be the displaced object's: got %q exists=%v", got, ok)
		}
	})
}

// TestDeleteFencedHappyPathDeletesExactlyTheVerifiedObject — 对照腿:无
// 交错时授权删除照常执行,删除经捕获+重验+删暂存名完成,公开路径缺席,
// 无暂存遗留。
func TestDeleteFencedHappyPathDeletesExactlyTheVerifiedObject(t *testing.T) {
	srv := &fakeDeleteServer{files: map[string]string{"/dst/race.txt": "authorized-bytes"}}
	if err := runFencedDelete(t, srv, shaToken("authorized-bytes")); err != nil {
		t.Fatalf("the authorized delete must succeed, got %v", err)
	}
	if _, ok := srv.file("/dst/race.txt"); ok {
		t.Fatal("the deleted object must be absent at the public path")
	}
	if leftovers := srv.stagingLeftovers(); len(leftovers) != 0 {
		t.Fatalf("the completed delete must not strand anything in staging, leftovers=%v", leftovers)
	}
	if srv.renames != 1 {
		t.Fatalf("the narrowed delete must capture exactly once via rename, renames=%d", srv.renames)
	}
}
