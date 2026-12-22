package syncsftp

// symlink_fence_test.go — 寻址面「链接不映射」围栏(naslo-twpdy)的 wire 层
// 钉测。
//
// 票面缺陷:枚举面(Scan)以 readdir 自带 attrs(lstat 语义)判型,符号
// 链接是有意识的不映射(§5 IO-015);寻址面(Read/Verify/DeleteConditional)
// 的围栏却走 v3 STAT——解引用语义(wire.go:522 自注)。远端(持端点账号者/
// 被攻破端点)在 Scan 之后、寻址之前把已同步文件换成指向 scope 外的符号
// 链接:STAT 交出「链接目标」的 regular 类型,类型围栏通过,OPEN(解引用)
// 把 scope 外内容当新版本读穿界面传播到对端。
//
// 根因是原语面:v3 草案有 SSH_FXP_LSTAT(7)/SSH_FXP_READLINK(20) 而客户端
// 只实现 STAT(17)。本文件用 wire 层脚本服务器按草案语义区分三个原语——
// STAT 交出「链接目标」的类型,LSTAT 交出「路径自身」的类型,READLINK 交出
// 链接目标(成功即该路径是链接)。修前红:换靶后 Read 返回 scope 外字节;
// 修后:三个寻址动词全部在 lstat+regular+readlink 围栏处 typed 拒绝,内容
// 零字节离开远端;Scan 的「链接不映射」不回归(对照腿)。

import (
	"context"
	"io"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// fakeFxpLstat / fakeFxpReadlink 是 v3 草案的包类型值(draft-ietf-secsh-
// filexfer-02 §3:LSTAT=7、READLINK=19、SYMLINK=20——20 不是 READLINK,把
// 20 当 READLINK 发给 OpenSSH 会落进 process_symlink 的双 string 解码,
// 畸形报文使服务端终止会话;真机竖切钉出,钉测曾在此同错)。客户端实现
// (wire.go 的 fxpLstat/fxpReadlink)必须与这两个值逐字节相同——
// TestSymlinkFenceWireVocabularyMatchesClient 钉住等值,脚本服务器与客户端
// 永不漂移。
const (
	fakeFxpLstat    byte = 7
	fakeFxpReadlink byte = 19
)

// fakeSymlinkServer 说寻址面围栏所需的 wire 子集,并把同一远端路径在三个
// 观察原语上的回答分开:STAT 按解引用语义交出 statDeref 的类型(链接目标),
// LSTAT 交出 lstatOwn 的类型(路径自身),READLINK 交出 readlinkLink 的
// 目标(存在 = 该路径是链接)。open/read/close/rename/remove 沿用
// fakeDeleteServer——OPEN 是解引用面:换靶后 victim 路径上 open 读到的是
// scope 外目标的字节。
type fakeSymlinkServer struct {
	fakeDeleteServer
	statDeref    map[string]fakeEntry // STAT(解引用)应答的类型面
	lstatOwn     map[string]fakeEntry // LSTAT(路径自身)应答的类型面
	readlinkLink map[string]string    // READLINK 成功应答的链接目标
}

func startFakeSymlinkServer(t *testing.T, srv *fakeSymlinkServer) *sftpClient {
	t.Helper()
	reqR, clientW := io.Pipe()
	clientR, respW := io.Pipe()
	t.Cleanup(func() { _ = clientW.Close() })
	go func() {
		defer func() { _ = reqR.Close() }()
		defer func() { _ = respW.Close() }()
		for {
			typ, payload, err := readFrame(reqR)
			if err != nil {
				return
			}
			d := &sfpDec{buf: payload}
			id, err := d.u32()
			if err != nil {
				return
			}
			if !srv.answer(typ, id, d, respW) {
				return
			}
		}
	}()
	return &sftpClient{stdin: clientW, stdout: clientR, extensions: map[string]string{}}
}

func (s *fakeSymlinkServer) answer(typ byte, id uint32, d *sfpDec, w io.Writer) bool {
	switch typ {
	case fxpStat:
		path, err := d.str()
		if err != nil {
			return false
		}
		return s.writeAttrsFace(w, id, s.statDeref, path)
	case fakeFxpLstat:
		path, err := d.str()
		if err != nil {
			return false
		}
		return s.writeAttrsFace(w, id, s.lstatOwn, path)
	case fakeFxpReadlink:
		path, err := d.str()
		if err != nil {
			return false
		}
		if target, linked := s.readlinkLink[path]; linked {
			var e sfpEnc
			e.byteVal(fxpName)
			e.u32(id)
			e.u32(1)
			e.str(target) // filename = 目标路径
			e.str(target) // longname
			e.u32(0)      // attrs:空
			return writeFrame(w, e.buf.Bytes()) == nil
		}
		return s.writeStatus(w, id, statusFailure, "not a symlink")
	default:
		return s.fakeDeleteServer.answer(typ, id, d, w)
	}
}

func (s *fakeSymlinkServer) writeAttrsFace(w io.Writer, id uint32, table map[string]fakeEntry, path string) bool {
	ent, ok := table[path]
	if !ok {
		return s.writeStatus(w, id, statusNoSuchFile, "no such file")
	}
	var e sfpEnc
	e.byteVal(fxpAttrs)
	e.u32(id)
	e.u32(attrSize | attrPerms)
	e.u64(ent.size)
	e.u32(ent.perms)
	return writeFrame(w, e.buf.Bytes()) == nil
}

// newSymlinkSwapServer 构造票面验收场景:Scan 观察过 victim.txt 为常规文件
// 之后,远端把它换成指向 scope 外目标的符号链接。三个观察面因此分离——
// STAT 交出目标的 regular 类型(解引用),LSTAT 交出链接本体的类型,
// READLINK 交出 scope 外目标;OPEN(解引用)在 victim 路径上读出 scope 外
// 字节。
func newSymlinkSwapServer() *fakeSymlinkServer {
	const external = "scope-external-bytes"
	return &fakeSymlinkServer{
		fakeDeleteServer: fakeDeleteServer{files: map[string]string{
			"/src/victim.txt": external, // OPEN 解引用面:目标字节
		}},
		statDeref: map[string]fakeEntry{
			"/src/victim.txt": {name: "victim.txt", perms: permRegular, size: uint64(len(external))},
		},
		lstatOwn: map[string]fakeEntry{
			"/src/victim.txt": {name: "victim.txt", perms: permSymlink, size: uint64(len("/outside/scope"))},
		},
		readlinkLink: map[string]string{
			"/src/victim.txt": "/outside/scope",
		},
	}
}

// TestSymlinkSwapReadIsTypedRefusal — 票面钉测(修前红):Scan 后、寻址前
// 换靶,Read 必须 typed 拒绝而非交出解引用的 scope 外内容窗口。修前形状:
// STAT(解引用)答 regular → 类型围栏通过 → OPEN 读穿,scope 外字节以
// 「源窗口」的形状离开端点界面(正是跨过 Scan 语义的 TOCTOU)。
func TestSymlinkSwapReadIsTypedRefusal(t *testing.T) {
	srv := newSymlinkSwapServer()
	client := startFakeSymlinkServer(t, srv)
	tr := NewTransport(Registry{}, t.TempDir())

	win, err := tr.readStagedWindow(client, "/src", "", "victim.txt")
	if err == nil {
		b, _ := io.ReadAll(win.Content)
		abandonTestWindow(win)
		t.Fatalf("RED (naslo-twpdy): Read after a symlink swap returned a version window over dereferenced scope-external content (%d bytes, digest %s); links are non-mapped content on the enumeration face", len(b), win.Digest)
	}
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("symlink swap must refuse typed NOT_FOUND, got %v", err)
	}
	if !strings.Contains(err.Error(), "symbolic link") {
		t.Fatalf("the refusal must name the link fact, got %v", err)
	}
}

// TestSymlinkSwapDeleteIsTypedRefusal — DeleteConditional 的同一围栏:换靶
// 后的条件删除必须在围栏处拒绝——零捕获、零删除,victim 路径(与它后面
// 的 scope 外目标)原样存活。
func TestSymlinkSwapDeleteIsTypedRefusal(t *testing.T) {
	srv := newSymlinkSwapServer()
	client := startFakeSymlinkServer(t, srv)
	tr := &Transport{endpoints: Registry{}}

	err := tr.deleteFenced(context.Background(), client, "/src", "", "victim.txt", shaToken("whatever"))
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("symlink swap must refuse the delete typed NOT_FOUND, got %v", err)
	}
	if got, ok := srv.file("/src/victim.txt"); !ok || got != "scope-external-bytes" {
		t.Fatalf("the refused delete must leave the path untouched: got %q exists=%v", got, ok)
	}
	if srv.renames != 0 {
		t.Fatalf("the fence refusal must not capture anything, renames=%d", srv.renames)
	}
}

// TestSymlinkScanStillSkipsLinks — 对照腿(枚举面不回归):readdir 报
// symlink 条目时 Scan 照常有意识不映射,Complete 保持 true(fakeScanServer
// 的 readdir 面上复钉,与 scan_partial_test.go 同词汇——换靶修的是寻址
// 面,绝不把枚举面改坏)。
func TestSymlinkScanStillSkipsLinks(t *testing.T) {
	srv := &fakeScanServer{
		dirs: map[string][]fakeEntry{"/scope": {
			fakeRegular("a.txt", "alpha"),
			{name: "victim.txt", perms: permSymlink},
		}},
		files: map[string]string{"/scope/a.txt": "alpha"},
	}
	client := startFakeScanServer(t, srv)
	tr := &Transport{endpoints: Registry{}, maxScanEntries: DefaultMaxScanEntries}
	entries, complete, err := tr.walkScope(context.Background(), client, "/scope")
	if err != nil {
		t.Fatalf("symlink presence must not fail the scan: %v", err)
	}
	if !complete {
		t.Fatal("a skipped symlink is a conscious non-mapping, Complete must stay true")
	}
	if len(entries) != 1 || entries[0].Rel != "a.txt" {
		t.Fatalf("entries = %+v, want only the regular file (symlink not mapped)", entries)
	}
}

// TestSymlinkSwapVerifyIsTypedRefusal — Verify 的同一围栏:换靶后的重验
// 必须 typed 拒绝,绝不把 scope 外内容摘要冒充目的端观察。(随修复提交:
// verifyFenced 是本票给 Verify 的会话面/状态机面拆分缝,与 deleteFenced/
// readStagedWindow 同款;修前 Verify 无缝,本腿无法在 wire 层编译驱动。)
func TestSymlinkSwapVerifyIsTypedRefusal(t *testing.T) {

	srv := newSymlinkSwapServer()
	client := startFakeSymlinkServer(t, srv)
	tr := &Transport{endpoints: Registry{}}

	_, err := tr.verifyFenced(context.Background(), client, "/src", "", "victim.txt")
	if err == nil {
		t.Fatal("RED (naslo-twpdy): Verify after a symlink swap returned an observation over dereferenced scope-external content")
	}
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("symlink swap must refuse typed NOT_FOUND, got %v", err)
	}
}

// TestSymlinkFenceWireVocabularyMatchesClient — 脚本服务器的 LSTAT/READLINK
// 字节值与客户端实现的常量逐字节相同:原语词汇表单一出处,永不漂移。
func TestSymlinkFenceWireVocabularyMatchesClient(t *testing.T) {

	if fxpLstat != fakeFxpLstat || fxpReadlink != fakeFxpReadlink {
		t.Fatalf("wire vocabulary drift: client lstat=%d readlink=%d, scripted server %d/%d",
			fxpLstat, fxpReadlink, fakeFxpLstat, fakeFxpReadlink)
	}
}
