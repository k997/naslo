package syncsftp

// scan_partial_test.go — walkScope 部分扫描语义的 wire 层钉测(naslo-ndr9.b)。
//
// 引擎把 !Complete 翻成 BLOCKED/PARTIAL_SCAN(engine.go「不完整枚举永远
// 不是 keep/删除判断的依据」)已有 fake-transport 域单测;真容器竖切
// (vertical_test.go)只钉了完整扫描。本文件补 provider 侧的缺口:用直接
// 构造的 sftpClient(stdin/stdout 是 io.Pipe,无需 SSH/拨号)对一个
// wire 层脚本服务器跑 walkScope,确定性钉死「部分扫描」的每一条词汇:
//
//	预算超限   → Complete=false,已枚举条目照常返回(fail closed,
//	             不是静默截断,更不是报错);
//	扫窗内消失 → 该条目无法证明 → Complete=false,其余条目继续枚举;
//	读取硬失败 → 错误上抛(部分答案不是答案);
//	服务端给词表外名字 → typed SCHEMA_INVALID,名字按安全形态入错;
//	类型不可判定(attrs 无 perms)→ Complete=false;
//	符号链接 → 有意识的不映射,Complete 保持 true(对照腿)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"io"
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
)

// fakeEntry 是脚本服务器目录页里的一条 readdir 观察。
type fakeEntry struct {
	name    string
	perms   uint32 // 0 且 noPerms=true 时 attrs 完全不带 perms
	size    uint64
	noPerms bool // attrs flags=0:类型不可判定
}

// fakeScanServer 说 SFTP v3 wire 协议的所需子集(realpath/opendir/
// readdir/open/read/close),树与失败注入全部服务端可控。
type fakeScanServer struct {
	mu    sync.Mutex
	dirs  map[string][]fakeEntry // 目录路径 → 条目(单页)
	files map[string]string      // 文件路径 → 字节
	// openStatus:路径 → OPEN 应答的 STATUS 码(扫窗内消失/硬失败注入)。
	openStatus map[string]uint32
	// readdirStatus:目录 → READDIR 应答的 STATUS 码(枚举硬失败注入)。
	readdirStatus map[string]uint32
}

// startFakeScanServer 起一个 wire 层脚本服务器,返回直连的客户端。服务
// 器 goroutine 在客户端 stdin 关闭时退出。
func startFakeScanServer(t *testing.T, srv *fakeScanServer) *sftpClient {
	t.Helper()
	reqR, clientW := io.Pipe()
	clientR, respW := io.Pipe()
	t.Cleanup(func() {
		_ = clientW.Close()
	})
	go func() {
		defer func() { _ = reqR.Close() }()
		defer func() { _ = respW.Close() }()
		srv.serve(reqR, respW)
	}()
	return &sftpClient{stdin: clientW, stdout: clientR, extensions: map[string]string{}}
}

func (s *fakeScanServer) serve(r io.Reader, w io.Writer) {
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

// answer 处理一个请求并写应答;返回 false 终止服务循环。
func (s *fakeScanServer) answer(typ byte, id uint32, d *sfpDec, w io.Writer) bool {
	switch typ {
	case fxpRealpath:
		path, err := d.str()
		if err != nil {
			return false
		}
		var e sfpEnc
		e.byteVal(fxpName)
		e.u32(id)
		e.u32(1)
		e.str(path)
		e.str(path)
		e.u32(0) // attrs flags:空
		return writeFrame(w, e.buf.Bytes()) == nil
	case fxpOpendir:
		path, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		status, failing := s.readdirStatus[path]
		s.mu.Unlock()
		if failing {
			return s.writeStatus(w, id, status, "readdir refused by script")
		}
		var e sfpEnc
		e.byteVal(fxpHandle)
		e.u32(id)
		e.str("dir:" + path)
		return writeFrame(w, e.buf.Bytes()) == nil
	case fxpReaddir:
		handle, err := d.str()
		if err != nil {
			return false
		}
		dir := strings.TrimPrefix(handle, "dir:")
		s.mu.Lock()
		entries, present := s.dirs[dir]
		s.mu.Unlock()
		if !present {
			return s.writeStatus(w, id, statusNoSuchFile, "no such directory")
		}
		if len(entries) == 0 {
			return s.writeStatus(w, id, statusEOF, "end of directory")
		}
		var e sfpEnc
		e.byteVal(fxpName)
		e.u32(id)
		e.u32(uint32(len(entries)))
		for _, ent := range entries {
			e.str(ent.name)
			e.str(ent.name) // longname
			if ent.noPerms {
				e.u32(0) // attrs flags:空(类型不可判定)
				continue
			}
			e.u32(attrSize | attrPerms)
			e.u64(ent.size)
			e.u32(ent.perms)
		}
		// 本页清空:下一次 READDIR 答 EOF。
		s.mu.Lock()
		s.dirs[dir] = nil
		s.mu.Unlock()
		return writeFrame(w, e.buf.Bytes()) == nil
	case fxpOpen:
		path, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		status, failing := s.openStatus[path]
		s.mu.Unlock()
		if failing {
			return s.writeStatus(w, id, status, "open refused by script")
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
	default:
		return s.writeStatus(w, id, statusOpUnsupp, "scripted server: unsupported request")
	}
}

func (s *fakeScanServer) writeStatus(w io.Writer, id, code uint32, msg string) bool {
	var e sfpEnc
	e.byteVal(fxpStatus)
	e.u32(id)
	e.u32(code)
	e.str(msg)
	e.str("")
	return writeFrame(w, e.buf.Bytes()) == nil
}

const (
	permRegular = 0o100644
	permDir     = 0o040755
	permSymlink = 0o120777
)

// walkFake 跑一次 walkScope,返回(条目, Complete, 错误)。
func walkFake(t *testing.T, srv *fakeScanServer, budget int) (rels []string, versions map[string]string, complete bool, err error) {
	t.Helper()
	client := startFakeScanServer(t, srv)
	tr := &Transport{endpoints: Registry{}, maxScanEntries: budget}
	entries, complete, err := tr.walkScope(context.Background(), client, "/scope")
	rels = make([]string, 0, len(entries))
	versions = make(map[string]string, len(entries))
	for _, ent := range entries {
		rels = append(rels, ent.Rel)
		versions[ent.Rel] = ent.Version
	}
	return rels, versions, complete, err
}

func fakeRegular(name, content string) fakeEntry {
	return fakeEntry{name: name, perms: permRegular, size: uint64(len(content))}
}

// TestScanBudgetExhaustionAnswersIncompleteNotSilent — 预算超限是
// Complete=false 的部分答案:已证实的条目照常交付,不报错、不把截断
// 冒充完整(引擎据此 BLOCKED,绝不据部分清单推删除)。
func TestScanBudgetExhaustionAnswersIncompleteNotSilent(t *testing.T) {
	files := map[string]string{
		"/scope/a.txt": "alpha", "/scope/b.txt": "beta", "/scope/c.txt": "gamma",
	}
	srv := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
		fakeRegular("a.txt", "alpha"), fakeRegular("b.txt", "beta"), fakeRegular("c.txt", "gamma"),
	}}, files: files}

	rels, versions, complete, err := walkFake(t, srv, 2)
	if err != nil {
		t.Fatalf("budget exhaustion must not be an error: %v", err)
	}
	if complete {
		t.Fatal("budget exhaustion must answer Complete=false (fail closed)")
	}
	if len(rels) != 2 || rels[0] != "a.txt" || rels[1] != "b.txt" {
		t.Fatalf("partial entries = %v, want the two hashed before exhaustion in sorted order", rels)
	}
	for rel, want := range map[string]string{"a.txt": "alpha", "b.txt": "beta"} {
		sum := sha256.Sum256([]byte(want))
		if versions[rel] != "sha256:"+hex.EncodeToString(sum[:]) {
			t.Fatalf("%s version=%q, want the real content digest", rel, versions[rel])
		}
	}

	// 对照:同树默认预算(与 fslocal 同形的 65536)完整枚举。
	srv2 := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
		fakeRegular("a.txt", "alpha"), fakeRegular("b.txt", "beta"), fakeRegular("c.txt", "gamma"),
	}}, files: files}
	rels2, _, complete2, err2 := walkFake(t, srv2, DefaultMaxScanEntries)
	if err2 != nil || !complete2 || len(rels2) != 3 {
		t.Fatalf("default budget scan = complete=%v entries=%v err=%v", complete2, rels2, err2)
	}
}

// TestScanVanishedEntryMarksIncompleteAndKeepsWalking — 扫窗内被删除的
// 条目(opendir/readdir 之后、open 读摘要时 NO_SUCH_FILE)状态无法证明:
// Complete=false,但其余条目的枚举继续,答案仍是部分事实不是失败。
func TestScanVanishedEntryMarksIncompleteAndKeepsWalking(t *testing.T) {
	srv := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
		fakeRegular("a.txt", "alpha"), fakeRegular("b.txt", "beta"), fakeRegular("c.txt", "gamma"),
	}}, files: map[string]string{
		"/scope/a.txt": "alpha", "/scope/c.txt": "gamma",
	}, openStatus: map[string]uint32{"/scope/b.txt": statusNoSuchFile}}

	rels, versions, complete, err := walkFake(t, srv, DefaultMaxScanEntries)
	if err != nil {
		t.Fatalf("vanished entry must not fail the whole scan: %v", err)
	}
	if complete {
		t.Fatal("a vanished entry cannot be proven, Complete must be false")
	}
	if len(rels) != 2 || rels[0] != "a.txt" || rels[1] != "c.txt" {
		t.Fatalf("surviving entries = %v, want a.txt and c.txt", rels)
	}
	sum := sha256.Sum256([]byte("gamma"))
	if versions["c.txt"] != "sha256:"+hex.EncodeToString(sum[:]) {
		t.Fatalf("c.txt version=%q, want the real content digest", versions["c.txt"])
	}
}

// TestScanHardFailuresAreErrorsNotPartialAnswers — 读面硬失败(open 拒绝
// 于 NO_SUCH_FILE 之外、或 readdir 本身失败)必须上抛:缺失证明不了范围,
// 但基础设施故障也不是可裁剪的部分事实。
func TestScanHardFailuresAreErrorsNotPartialAnswers(t *testing.T) {
	t.Run("open failure beyond no-such-file", func(t *testing.T) {
		srv := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
			fakeRegular("a.txt", "alpha"), fakeRegular("b.txt", "beta"),
		}}, files: map[string]string{"/scope/a.txt": "alpha"},
			openStatus: map[string]uint32{"/scope/b.txt": statusFailure}}
		_, _, complete, err := walkFake(t, srv, DefaultMaxScanEntries)
		if err == nil {
			t.Fatalf("hard open failure must propagate, got complete=%v", complete)
		}
		if !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("server STATUS failure maps to a typed internal dependency error, got %v", err)
		}
	})
	t.Run("readdir failure", func(t *testing.T) {
		srv := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
			fakeRegular("a.txt", "alpha"),
		}}, files: map[string]string{"/scope/a.txt": "alpha"},
			readdirStatus: map[string]uint32{"/scope": statusFailure}}
		_, _, _, err := walkFake(t, srv, DefaultMaxScanEntries)
		if err == nil || !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("readdir failure must propagate typed, got %v", err)
		}
	})
}

// TestScanRejectsServerNamesOutsideVocabulary — 服务端给的路径名不可
// 信:词表外名字(此处注入 NUL)是 typed SCHEMA_INVALID,绝不信其为
// 范围的一部分;名字按安全形态入错(不含原始不可见字节)。
func TestScanRejectsServerNamesOutsideVocabulary(t *testing.T) {
	srv := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
		fakeRegular("bad\x00name", "x"),
	}}, files: map[string]string{"/scope/bad\x00name": "x"}}

	_, _, _, err := walkFake(t, srv, DefaultMaxScanEntries)
	if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("vocabulary-violating name must be a typed schema refusal, got %v", err)
	}
	if strings.ContainsRune(err.Error(), 0) {
		t.Fatalf("refusal must not echo the raw NUL byte: %q", err.Error())
	}
	if !strings.Contains(err.Error(), "outside the endpoint vocabulary") {
		t.Fatalf("refusal = %v", err)
	}
}

// TestScanUnjudgeableTypeIsIncomplete — readdir 观察不到 perms(attrs
// flags=0)时类型不可判定:不是内容、也不是可跳过的有意识不映射——
// Complete=false。
func TestScanUnjudgeableTypeIsIncomplete(t *testing.T) {
	srv := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
		fakeRegular("a.txt", "alpha"),
		{name: "mystery", noPerms: true},
	}}, files: map[string]string{"/scope/a.txt": "alpha"}}

	rels, _, complete, err := walkFake(t, srv, DefaultMaxScanEntries)
	if err != nil {
		t.Fatalf("unjudgeable type must not be an error: %v", err)
	}
	if complete {
		t.Fatal("attrs without perms cannot prove the entry's kind, Complete must be false")
	}
	if len(rels) != 1 || rels[0] != "a.txt" {
		t.Fatalf("entries = %v, want only the proven regular file", rels)
	}
}

// TestScanSymlinksAreConsciousOmissions — 符号链接不跟随、不枚举,也不
// 构成不完整:它们是完整枚举里有意识的不映射(§5 IO-015 的同步面形状)。
func TestScanSymlinksAreConsciousOmissions(t *testing.T) {
	srv := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
		fakeRegular("a.txt", "alpha"),
		{name: "link", perms: permSymlink},
	}}, files: map[string]string{"/scope/a.txt": "alpha"}}

	rels, _, complete, err := walkFake(t, srv, DefaultMaxScanEntries)
	if err != nil {
		t.Fatalf("symlink presence must not fail the scan: %v", err)
	}
	if !complete {
		t.Fatal("a skipped symlink is a conscious non-mapping, Complete must stay true")
	}
	if len(rels) != 1 || rels[0] != "a.txt" {
		t.Fatalf("entries = %v, want the regular file only", rels)
	}
}

// TestScanSymlinkAndNameStormsConsumeBudget(naslo-685gm)——失控服务器的
// 两条资源轴:①symlink 风暴与目录/文件风暴同族,同样递减条目预算
// (修前:symlink 的 continue 不减预算,预算对它零约束);②单目录条目名
// 驻留超过整个扫描预算 = 本预算内不可能完整消费,诚实记不完整并停止
// 驻留(修前:names 切片无界积累,单目录巨量条目可 OOM 整个进程守护)。
func TestScanSymlinkAndNameStormsConsumeBudget(t *testing.T) {
	// ①symlink 风暴耗尽预算:预算 2,单目录 5 个 symlink——修前 Complete
	// 恒 true(symlink 免费),修后 Complete=false(fail closed)。
	storm := make([]fakeEntry, 0, 5)
	for i := 0; i < 5; i++ {
		storm = append(storm, fakeEntry{name: fmt.Sprintf("link%d", i), perms: permSymlink})
	}
	srv := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": storm}, files: map[string]string{}}
	_, _, complete, err := walkFake(t, srv, 2)
	if err != nil {
		t.Fatalf("a symlink storm must not fail the scan outright: %v", err)
	}
	if complete {
		t.Fatal("a symlink storm beyond the entry budget must answer Complete=false (symlinks consume the entry axis like every other real name)")
	}

	// ②单目录条目数远超整个扫描预算(names 驻留上限 = 2×预算):预算
	// 2,单页 5 个常规名(>4)——驻留在第一页后即触界,Complete=false
	// (条目预算腿在排序消费期才耗尽,本腿在页读期即截停驻留;上限的
	// 2× 余量保证预算内扫描的部分答案语义不受影响)。
	srv2 := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
		fakeRegular("a.txt", "a"), fakeRegular("b.txt", "b"), fakeRegular("c.txt", "c"),
		fakeRegular("d.txt", "d"), fakeRegular("e.txt", "e"),
	}}, files: map[string]string{
		"/scope/a.txt": "a", "/scope/b.txt": "b", "/scope/c.txt": "c",
		"/scope/d.txt": "d", "/scope/e.txt": "e",
	}}
	_, _, complete2, err2 := walkFake(t, srv2, 2)
	if err2 != nil {
		t.Fatalf("a name storm must not fail the scan outright: %v", err2)
	}
	if complete2 {
		t.Fatal("a single directory beyond the whole scan budget must answer Complete=false, not accumulate unbounded names")
	}

	// 对照:少量 symlink 在预算内仍是有意识的不映射,Complete 保持
	// true(TestScanSymlinksAreConsciousOmissions 的预算内形状不回归)。
	srv3 := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
		fakeRegular("a.txt", "alpha"), {name: "link", perms: permSymlink},
	}}, files: map[string]string{"/scope/a.txt": "alpha"}}
	rels3, _, complete3, err3 := walkFake(t, srv3, DefaultMaxScanEntries)
	if err3 != nil || !complete3 || len(rels3) != 1 {
		t.Fatalf("in-budget symlink scan = complete=%v entries=%v err=%v, want the conscious-omission shape preserved", complete3, rels3, err3)
	}
}

// TestScanNestedDirectoriesWalkDeterministically — 子目录按确定性升序
// 枚举,嵌套路径正确进 rel;这是「部分扫描」判定所依赖的完整基线形状。
func TestScanNestedDirectoriesWalkDeterministically(t *testing.T) {
	srv := &fakeScanServer{
		dirs: map[string][]fakeEntry{
			"/scope":        {{name: "nested", perms: permDir}, fakeRegular("z-root.txt", "z")},
			"/scope/nested": {fakeRegular("b.txt", "beta"), fakeRegular("a.txt", "alpha")},
		},
		files: map[string]string{
			"/scope/z-root.txt":   "z",
			"/scope/nested/a.txt": "alpha",
			"/scope/nested/b.txt": "beta",
		},
	}

	rels, versions, complete, err := walkFake(t, srv, DefaultMaxScanEntries)
	if err != nil || !complete {
		t.Fatalf("nested scan = complete=%v err=%v", complete, err)
	}
	want := []string{"nested/a.txt", "nested/b.txt", "z-root.txt"}
	if len(rels) != len(want) {
		t.Fatalf("entries = %v, want %v", rels, want)
	}
	for i := range want {
		if rels[i] != want[i] {
			t.Fatalf("entries = %v, want %v in sorted order", rels, want)
		}
	}
	sum := sha256.Sum256([]byte("alpha"))
	if versions["nested/a.txt"] != "sha256:"+hex.EncodeToString(sum[:]) {
		t.Fatalf("nested digest = %q", versions["nested/a.txt"])
	}
}

// TestScanStagingPrefixIsInvisibleBeforeVocabulary — 暂存前缀名空间在
// 枚举面整体不可见(naslo-b2fd):transport.go:59-62 承诺「Scan 跳过
// tempPrefix……崩溃遗留的暂存物因此在枚举面不可见」,跳过必须先于词表
// 校验——修前词表校验(scopePath 对暂存段 SCHEMA_INVALID)先于 isRegular
// 内的跳过分支执行,任何崩溃遗留的 .naslo-sync-tmp-* 条目都使整扫以
// SCHEMA_INVALID 失败,跳过分支沦为死代码。钉住三件事:
//
//	暂存名常规文件(崩溃遗留)   → 不进条目、不进预算、Complete 不受影响;
//	暂存名条目出现在子目录     → 每层枚举同样不可见;
//	暂存名目录(外来占名)      → 保留名空间整体不递归、不校验(与
//	                              scopePath 对一切动词拒绝寻址暂存名对称,
//	                              wire_test.go「staging files must not be
//	                              addressable」)。
func TestScanStagingPrefixIsInvisibleBeforeVocabulary(t *testing.T) {
	leftover := tempPrefix + "stg-crashleftover"

	t.Run("crash leftover regular file is invisible, Complete stays true", func(t *testing.T) {
		srv := &fakeScanServer{dirs: map[string][]fakeEntry{"/scope": {
			fakeRegular("a.txt", "alpha"),
			fakeRegular(leftover, "orphaned staging bytes"),
		}}, files: map[string]string{
			"/scope/a.txt":       "alpha",
			"/scope/" + leftover: "orphaned staging bytes",
		}}

		rels, _, complete, err := walkFake(t, srv, DefaultMaxScanEntries)
		if err != nil {
			t.Fatalf("crash-leftover staging must be invisible to enumeration, not a scan error: %v", err)
		}
		if !complete {
			t.Fatal("a skipped staging leftover is a conscious non-mapping, Complete must stay true")
		}
		if len(rels) != 1 || rels[0] != "a.txt" {
			t.Fatalf("entries = %v, want only the real content file (staging invisible)", rels)
		}
	})

	t.Run("leftover inside a subdirectory is invisible at every depth", func(t *testing.T) {
		srv := &fakeScanServer{
			dirs: map[string][]fakeEntry{
				"/scope":     {{name: "sub", perms: permDir}, fakeRegular("z.txt", "z")},
				"/scope/sub": {fakeRegular("b.txt", "beta"), fakeRegular(leftover, "x")},
			},
			files: map[string]string{
				"/scope/z.txt":     "z",
				"/scope/sub/b.txt": "beta",
			},
		}

		rels, _, complete, err := walkFake(t, srv, DefaultMaxScanEntries)
		if err != nil {
			t.Fatalf("nested staging leftover must be invisible, not a scan error: %v", err)
		}
		if !complete {
			t.Fatal("nested skipped staging must not degrade completeness")
		}
		want := []string{"sub/b.txt", "z.txt"}
		if len(rels) != len(want) || rels[0] != want[0] || rels[1] != want[1] {
			t.Fatalf("entries = %v, want %v", rels, want)
		}
	})

	t.Run("foreign directory squatting on the staging prefix is not recursed", func(t *testing.T) {
		srv := &fakeScanServer{
			dirs: map[string][]fakeEntry{
				"/scope": {
					fakeRegular("a.txt", "alpha"),
					{name: tempPrefix + "stray-dir", perms: permDir},
				},
				"/scope/" + tempPrefix + "stray-dir": {fakeRegular("inside.txt", "x")},
			},
			files: map[string]string{"/scope/a.txt": "alpha"},
		}

		rels, _, complete, err := walkFake(t, srv, DefaultMaxScanEntries)
		if err != nil {
			t.Fatalf("prefix-named directory belongs to the reserved namespace, not a scan error: %v", err)
		}
		if !complete {
			t.Fatal("the reserved staging namespace is outside endpoint content, Complete must stay true")
		}
		if len(rels) != 1 || rels[0] != "a.txt" {
			t.Fatalf("entries = %v, want only the real content file (reserved namespace not recursed)", rels)
		}
	})
}

// TestScanDirectoryStormTerminatesOnBudget — naslo-prt7:目录同样吃预算。
// 修复前预算只对常规文件递减,超预算的空目录风暴(远端失控或恶意)使
// walkScope 无界展开——纯目录树就能耗尽 CPU/内存/时间。修复后风暴在
// 预算内终止并如实 Complete=false;预算充足时同树完整枚举(对照腿)。
func TestScanDirectoryStormTerminatesOnBudget(t *testing.T) {
	storm := func(n int) (map[string][]fakeEntry, int) {
		root := make([]fakeEntry, 0, n)
		dirs := map[string][]fakeEntry{}
		for i := 0; i < n; i++ {
			name := fmt.Sprintf("storm-%02d", i)
			root = append(root, fakeEntry{name: name, perms: permDir})
			dirs["/scope/"+name] = nil // 空目录
		}
		dirs["/scope"] = root
		return dirs, n
	}
	dirs, n := storm(20)
	srv := &fakeScanServer{dirs: dirs, files: map[string]string{}}
	_, _, complete, err := walkFake(t, srv, 16)
	if err != nil {
		t.Fatalf("directory storm must not be an error: %v", err)
	}
	if complete {
		t.Fatal("20 empty dirs against a 16-entry budget must answer Complete=false, not walk unbounded")
	}
	// 对照:预算 ≥ 目录数时同树完整(空目录是有意识的不映射)。
	srv2 := &fakeScanServer{dirs: dirs, files: map[string]string{}}
	rels2, _, complete2, err2 := walkFake(t, srv2, n+1)
	if err2 != nil || !complete2 || len(rels2) != 0 {
		t.Fatalf("ample budget scan = complete=%v entries=%v err=%v (empty dirs are not content)", complete2, rels2, err2)
	}
}

// TestScanDepthAxisTerminates — naslo-prt7 深度轴:病态深嵌套在 64 层
// 停止递归,Complete=false(轴到点不冒充完整)。
func TestScanDepthAxisTerminates(t *testing.T) {
	dirs := map[string][]fakeEntry{"/scope": {}}
	p := "/scope"
	for i := 0; i < 80; i++ {
		name := fmt.Sprintf("deep-%02d", i)
		dirs[p] = []fakeEntry{{name: name, perms: permDir}}
		p = p + "/" + name
		dirs[p] = nil
	}
	srv := &fakeScanServer{dirs: dirs, files: map[string]string{}}
	_, _, complete, err := walkFake(t, srv, DefaultMaxScanEntries)
	if err != nil {
		t.Fatalf("depth overflow must not be an error: %v", err)
	}
	if complete {
		t.Fatal("80-deep nesting must answer Complete=false at the 64-depth axis")
	}
}
