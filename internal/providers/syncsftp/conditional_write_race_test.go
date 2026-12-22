package syncsftp

// conditional_write_race_test.go — 条件替换「围栏→发布」窗的登记钉测
// (naslo-y02y)。票面要求评估移植 naslo-yl43 的捕获改名收窄技术,评估
// 结论(全文见 transport.go WriteConditionalReplace 的契约注释):不移植
// ——发布原语 posix-rename 必须寻址公开路径,捕获协议的残余窗仍全开在
// 公开路径上且总窗更宽,还净新增公开路径缺席窗(可观察性倒退)与写侧
// 首个暂存遗留结算面。本文件把「评估后的残余窗形状」钉成证据:
//
//	① 围栏(重读摘要)与发布之间目的端被并发置换时,发布覆盖更晚对象
//	  并按本次写入字节结算成功——这是登记的不可关闭残余,不是通过条件;
//	② 对照腿:围栏(此时)读到的内容与期望不符照常 ErrDestinationChanged,
//	  拒绝面零扰动(与删除侧路径面围栏同词汇);
//	③ 残余窗内发布后,暂存名空间零遗留(修前形状:tmp 被发布消费,
//	  无捕获物、无放回物——与删除侧收窄后的形状对照)。
//
// 服务端交错注入点在 posix-rename 请求(发布动作)上,与 delete_race_test
// 的「动作前注入」同构;不需要也不添加生产侧钩子(本票零生产行为变更)。

import (
	"context"
	"errors"
	"io"
	"strings"
	"testing"

	domainsync "naslo/internal/domain/sync"
)

// fakeWriteServer 复用 fakeDeleteServer 的文件树与断言助手,在其 wire
// 子集上补写面增量:fxpOpen 的 Creat|Excl 形态(暂存物创建)、fxpWrite
// (暂存写入)、fsync 与 posix-rename 两个扩展动词。
type fakeWriteServer struct {
	fakeDeleteServer
	// interleaveBeforePublish(path):posix-rename 以公开路径为目标(发布
	// 动作)执行之前注入并发写者——「围栏已过、发布未行」窗口的服务端
	// 时序点(naslo-y02y 残余窗的注入面)。
	interleaveBeforePublish func(s *fakeWriteServer, path string)
	// denyReadOpen(path):非 Creat 的读开(围栏重读的面)注入权限拒绝
	// ——「围栏读瞬态失败」注入面(naslo-2es20)。
	denyReadOpen map[string]bool
}

func (s *fakeWriteServer) answer(typ byte, id uint32, d *sfpDec, w io.Writer) bool {
	switch typ {
	case fxpOpen:
		path, err := d.str()
		if err != nil {
			return false
		}
		pflags, err := d.u32()
		if err != nil {
			return false
		}
		s.mu.Lock()
		_, present := s.files[path]
		if pflags&pflagsCreat != 0 {
			// EXCL 语义的创建开(暂存物):已存在确定性失败,缺席建空
			// 对象(真机竖切钉过 EXCL 形状,见 vertical_test)。
			if present {
				s.mu.Unlock()
				return s.writeStatus(w, id, statusFailure, "file exists (excl create)")
			}
			s.files[path] = ""
			s.mu.Unlock()
			var e sfpEnc
			e.byteVal(fxpHandle)
			e.u32(id)
			e.str("file:" + path)
			return writeFrame(w, e.buf.Bytes()) == nil
		}
		if !present {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusNoSuchFile, "no such file")
		}
		if s.denyReadOpen[path] {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusPermDenied, "scripted server: transient read denial")
		}
		s.mu.Unlock()
		var e sfpEnc
		e.byteVal(fxpHandle)
		e.u32(id)
		e.str("file:" + path)
		return writeFrame(w, e.buf.Bytes()) == nil
	case fxpWrite:
		handle, err := d.str()
		if err != nil {
			return false
		}
		off, err := d.u64()
		if err != nil {
			return false
		}
		data, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		path := strings.TrimPrefix(handle, "file:")
		content, ok := s.files[path]
		if !ok {
			s.mu.Unlock()
			return s.writeStatus(w, id, statusNoSuchFile, "no such file")
		}
		for uint64(len(content)) < off {
			content += "\x00"
		}
		if end := off + uint64(len(data)); end < uint64(len(content)) {
			content = content[:off] + data + content[end:]
		} else {
			content = content[:off] + data
		}
		s.files[path] = content
		s.mu.Unlock()
		return s.writeStatus(w, id, statusOK, "")
	case fxpExtended:
		ext, err := d.str()
		if err != nil {
			return false
		}
		switch ext {
		case extFsync:
			return s.writeStatus(w, id, statusOK, "")
		case extPosixRename:
			oldPath, err := d.str()
			if err != nil {
				return false
			}
			newPath, err := d.str()
			if err != nil {
				return false
			}
			if s.interleaveBeforePublish != nil && !isStagingPath(newPath) {
				s.interleaveBeforePublish(s, newPath)
			}
			s.mu.Lock()
			content, srcOK := s.files[oldPath]
			if !srcOK {
				s.mu.Unlock()
				return s.writeStatus(w, id, statusNoSuchFile, "no such file")
			}
			// posix-rename 语义:对已存在目标的无条件原子覆盖(有意覆盖;
			// 真机钉测 TestVerticalSFTPRenameSemantics 钉的是经典 RENAME 的
			// no-replace 互补面,这里按扩展语义直实现)。
			delete(s.files, oldPath)
			s.files[newPath] = content
			s.mu.Unlock()
			return s.writeStatus(w, id, statusOK, "")
		default:
			return s.writeStatus(w, id, statusOpUnsupp, "scripted server: unsupported extension")
		}
	}
	return s.fakeDeleteServer.answer(typ, id, d, w)
}

// startFakeWriteServer 以外层类型驱动服务循环:嵌入的 serve 方法的接收
// 者是内嵌 fakeDeleteServer,方法分派不会落到本类型的 answer 覆盖——
// 服务循环必须挂在最外层(2026-10-19 钉测现场钉出的接线上脏手)。
func startFakeWriteServer(t *testing.T, srv *fakeWriteServer) *sftpClient {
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

// runConditionalReplace 在脚本服务器上跑一次条件替换围栏状态机(会话面
// 与状态机面的拆分同 deleteFenced,拨号不入脚本服务器)。
func runConditionalReplace(t *testing.T, srv *fakeWriteServer, rel, expectedVersion, content string) (domainsync.DestWriteResult, error) {
	t.Helper()
	client := startFakeWriteServer(t, srv)
	// 写面的两个扩展门:fsync(持久纪律)与 posix-rename(发布原语)。
	client.extensions[extFsync] = "1"
	client.extensions[extPosixRename] = "1"
	tr := &Transport{endpoints: Registry{}}
	var out domainsync.DestWriteResult
	err := tr.writeConditionalFenced(context.Background(), client, "/dst", "", rel, expectedVersion,
		domainsync.SourceContent{Content: strings.NewReader(content)}, &out)
	return out, err
}

// TestWriteConditionalReplacePublishWindowIsTheRegisteredResidual — 残余窗
// 本体:围栏(重读 authorized-bytes)之后、posix-rename 发布之前,并发
// 写者把目的端置换为更晚内容。发布照常执行并按本次写入字节结算成功
// ——更晚对象被覆盖,这正是 naslo-y02y 评估后维持「本端点类不可关闭」
// 登记的窗(§8.2 UPDATE 覆盖更晚对象;引擎的 ErrDestinationChanged 冲突
// 处置接不到围栏通过之后的交错)。本钉测把残余窗形状钉成证据:未来改
// 动这些语义必须是显式裁决,不是实现漂移。
func TestWriteConditionalReplacePublishWindowIsTheRegisteredResidual(t *testing.T) {
	srv := &fakeWriteServer{fakeDeleteServer: fakeDeleteServer{
		files: map[string]string{"/dst/race.txt": "authorized-bytes"},
	}}
	srv.interleaveBeforePublish = func(s *fakeWriteServer, _ string) {
		s.mu.Lock()
		defer s.mu.Unlock()
		s.files["/dst/race.txt"] = "newer-bytes" // 并发写者赢了围栏→发布窗
	}

	out, err := runConditionalReplace(t, srv, "race.txt", shaToken("authorized-bytes"), "published-bytes")
	if err != nil {
		t.Fatalf("the publish-window interleave is the registered residual: the write settles by its own contract, got %v", err)
	}
	if out.Version != shaToken("published-bytes") || out.Digest != shaTokenRaw("published-bytes") {
		t.Fatalf("the receipt must carry the written bytes' identity, got %+v", out)
	}
	if got, ok := srv.file("/dst/race.txt"); !ok || got != "published-bytes" {
		t.Fatalf("the registered residual means the newer concurrent content is overwritten: got %q exists=%v", got, ok)
	}
	if leftovers := srv.stagingLeftovers(); len(leftovers) != 0 {
		t.Fatalf("the un-narrowed write must leave no staging residue (no capture exists), leftovers=%v", leftovers)
	}
}

// TestWriteConditionalReplaceFenceStillRefusesDrift — 对照腿:漂移拒绝
// 的既有词汇不因登记漂移(围栏读到的内容 ≠ 期望 token →
// ErrDestinationChanged,零发布)。
func TestWriteConditionalReplaceFenceStillRefusesDrift(t *testing.T) {
	srv := &fakeWriteServer{fakeDeleteServer: fakeDeleteServer{
		files: map[string]string{"/dst/race.txt": "authorized-bytes"},
	}}
	out, err := runConditionalReplace(t, srv, "race.txt", shaToken("other-content"), "published-bytes")
	if !errors.Is(err, domainsync.ErrDestinationChanged) {
		t.Fatalf("drifted destination must refuse with ErrDestinationChanged, got (%+v, %v)", out, err)
	}
	if got, ok := srv.file("/dst/race.txt"); !ok || got != "authorized-bytes" {
		t.Fatalf("the refused write must leave the object untouched: got %q exists=%v", got, ok)
	}
	if leftovers := srv.stagingLeftovers(); len(leftovers) != 0 {
		t.Fatalf("the fence refusal must clean its staging, leftovers=%v", leftovers)
	}
}

// shaTokenRaw 返回内容摘要的裸 hex(shaToken 的无前缀形态,断言回执用)。
func shaTokenRaw(content string) string {
	return strings.TrimPrefix(shaToken(content), "sha256:")
}

// TestWriteConditionalReplaceFenceReadFailureReclaimsStaging 钉 naslo-2es20:
// 围栏读的瞬态失败(非 NO_SUCH_FILE:看门狗击杀/网络中断/权限)此前直接
// return err,已上传的全尺寸暂存副本不 remove——远端盘被不可见的
// .naslo-sync-tmp-* 无界侵蚀;瞬态失败与版本不符腿同姿回收。
func TestWriteConditionalReplaceFenceReadFailureReclaimsStaging(t *testing.T) {
	srv := &fakeWriteServer{fakeDeleteServer: fakeDeleteServer{
		files: map[string]string{"/dst/race.txt": "authorized-bytes"},
	}, denyReadOpen: map[string]bool{"/dst/race.txt": true}}

	out, err := runConditionalReplace(t, srv, "race.txt", shaToken("authorized-bytes"), "published-bytes")
	if err == nil {
		t.Fatalf("a denied fence read must surface the transport error, got (%+v, nil)", out)
	}
	if got, ok := srv.file("/dst/race.txt"); !ok || got != "authorized-bytes" {
		t.Fatalf("the failed write must leave the object untouched: got %q exists=%v", got, ok)
	}
	if leftovers := srv.stagingLeftovers(); len(leftovers) != 0 {
		t.Fatalf("a transient fence-read failure must reclaim its staging (only crash windows are registered residue), leftovers=%v", leftovers)
	}
}
