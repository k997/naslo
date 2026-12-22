package syncsftp

// zero_data_test.go — 0 字节 DATA 的终止语义钉测(naslo-tr3so①,wire 层
// 脚本服务器)。
//
// 票面调查项:hashFileByPath/readStagedWindow 的读取循环把「0 字节 DATA」
// 当 EOF break。v3 草案的读取面以 EOF STATUS(或错误)终止——『0 字节
// DATA 而非 EOF status』不是 OpenSSH 的钉死行为(OpenSSH 在 EOF 处答
// STATUS EOF,从不发 0 字节 DATA;竖切在案),但 SFTP v3 允许服务器返回
// 少于请求的字节,无真机可钉「哪些服务器类会发 0 字节 DATA」。本文件按
// 实证结果修复:0 字节 DATA 不是终止信号,循环以 EOF STATUS 或错误为唯
// 一终止(同一偏移上小额连续 0 字节 DATA 容忍,超界 = 读取面永不前进,
// typed SOURCE_UNSTABLE——摘要证明不了完整,绝不冒充;病态服务器不进
// 无界续读)。
//
// 修前红:扫描面 digest 静默截断且 size=count 自洽(walkScope 的条目以
// 截断摘要与截断尺寸落基线——污染枚举事实,正是「严格子集永不作数」要
// 防的形态);读窗面在诚实 lstat 下被尺寸复核兜成 ErrSourceUnstable(可
// 接受但非最优——修复后同一场景交出完整窗口)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"io"
	"strings"
	"sync"
	"testing"
	"time"

	domainsync "naslo/internal/domain/sync"
)

// fakeZeroDataServer 说 open/read/close(+stat/lstat/readlink 围栏面)的
// wire 子集;READ 的 DATA 分页完全服务端可控——0 字节 DATA 注入面。
type fakeZeroDataServer struct {
	mu    sync.Mutex
	files map[string]string
	// zeroFirst:该路径第一次 READ 答 0 字节 DATA,之后正常分页(合法
	// 服务器类的「EOF 前零星 0 字节 DATA」形状)。
	zeroFirst map[string]bool
	// zeroForever:该路径每次 READ 都答 0 字节 DATA,永不前进(病态
	// 服务器类;修复后必须 typed 拒绝而不是无界续读)。
	zeroForever map[string]bool
	reads       map[string]int
}

func startFakeZeroDataServer(t *testing.T, srv *fakeZeroDataServer) *sftpClient {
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

func (s *fakeZeroDataServer) writeStatus(w io.Writer, id, code uint32, msg string) bool {
	var e sfpEnc
	e.byteVal(fxpStatus)
	e.u32(id)
	e.u32(code)
	e.str(msg)
	e.str("")
	return writeFrame(w, e.buf.Bytes()) == nil
}

func (s *fakeZeroDataServer) answer(typ byte, id uint32, d *sfpDec, w io.Writer) bool {
	switch typ {
	case fxpOpen:
		path, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		_, present := s.files[path]
		s.mu.Unlock()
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
		path := strings.TrimPrefix(handle, "file:")
		s.mu.Lock()
		content := s.files[path]
		s.reads[path]++
		zero := s.zeroForever[path] || (s.zeroFirst[path] && s.reads[path] == 1)
		s.mu.Unlock()
		if zero {
			// 0 字节 DATA:DATA 包在手,载荷为空串——不是 EOF STATUS。
			var e sfpEnc
			e.byteVal(fxpData)
			e.u32(id)
			e.str("")
			return writeFrame(w, e.buf.Bytes()) == nil
		}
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
		// 围栏面(naslo-twpdy 的 regularFileFence 用 LSTAT):诚实尺寸。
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
		if _, err := d.str(); err != nil {
			return false
		}
		return s.writeStatus(w, id, statusFailure, "not a symlink")
	default:
		return s.writeStatus(w, id, statusOpUnsupp, "scripted server: unsupported request")
	}
}

func shaDigest(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// TestZeroDataChunkIsNotEOFDigestStaysComplete — 修前红(扫描面):文件以
// 「0 字节 DATA 一页 + 正常内容 + EOF」分页,hashFileByPath 必须 hash 到
// 完整字节。修前 0 字节 DATA 被 break,返回 sha256("")与 count=0——
// walkScope 的条目将以此截断摘要与截断尺寸自洽落基线(污染枚举事实)。
func TestZeroDataChunkIsNotEOFDigestStaysComplete(t *testing.T) {
	const content = "alpha-bytes"
	srv := &fakeZeroDataServer{
		files:     map[string]string{"/scope/a.txt": content},
		zeroFirst: map[string]bool{"/scope/a.txt": true},
		reads:     map[string]int{},
	}
	client := startFakeZeroDataServer(t, srv)

	digest, count, err := hashFileByPath(context.Background(), client, "/scope/a.txt")
	if err != nil {
		t.Fatalf("a leading zero-length DATA page is not an EOF: %v", err)
	}
	if count != int64(len(content)) {
		t.Fatalf("RED (naslo-tr3so): digest truncated by a zero-length DATA chunk: count=%d want %d (scan face poisons the enumeration with a self-consistent subset)", count, len(content))
	}
	if digest != shaDigest(content) {
		t.Fatalf("RED (naslo-tr3so): digest=%s want the full-content digest %s", digest, shaDigest(content))
	}
}

// TestZeroDataForeverRefusesTypedNotLoop — 病态服务器类(每次 READ 都答
// 0 字节 DATA,永不前进、永不 EOF):修复后必须确定性终止并 typed
// SOURCE_UNSTABLE——摘要证明不了完整;绝不无界续读,也绝不冒充成功。
func TestZeroDataForeverRefusesTypedNotLoop(t *testing.T) {
	srv := &fakeZeroDataServer{
		files:       map[string]string{"/scope/a.txt": "never-served-bytes"},
		zeroForever: map[string]bool{"/scope/a.txt": true},
		reads:       map[string]int{},
	}
	client := startFakeZeroDataServer(t, srv)

	done := make(chan struct{})
	var err error
	go func() {
		defer close(done)
		_, _, err = hashFileByPath(context.Background(), client, "/scope/a.txt")
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RED (naslo-tr3so): a never-advancing zero-DATA server must terminate the read loop, not loop forever")
	}
	if err == nil {
		t.Fatal("RED (naslo-tr3so): a zero-DATA-forever server must not read back as a digest")
	}
	if !errors.Is(err, domainsync.ErrSourceUnstable) {
		t.Fatalf("zero-DATA without termination must be typed SOURCE_UNSTABLE, got %v", err)
	}
}

// TestZeroDataReadWindowStaysComplete — 读窗面(naslo-tr3so① 的
// readStagedWindow 循环):同一 0 字节 DATA 分页下窗口必须覆盖完整字节;
// 修前被 break 成 count=0,由诚实 lstat 的尺寸复核兜成 ErrSourceUnstable
// (可接受但非最优——修复后交出完整窗口)。
func TestZeroDataReadWindowStaysComplete(t *testing.T) {
	const content = "window-bytes"
	srv := &fakeZeroDataServer{
		files:     map[string]string{"/scope/a.txt": content},
		zeroFirst: map[string]bool{"/scope/a.txt": true},
		reads:     map[string]int{},
	}
	client := startFakeZeroDataServer(t, srv)
	tr := NewTransport(Registry{}, t.TempDir())

	win, err := tr.readStagedWindow(client, "/scope", "", "a.txt")
	if err != nil {
		t.Fatalf("RED (naslo-tr3so): a leading zero-length DATA page must not break the read window: %v", err)
	}
	b, _ := io.ReadAll(win.Content)
	abandonTestWindow(win)
	if win.Size != int64(len(content)) || string(b) != content || win.Digest != shaDigest(content) {
		t.Fatalf("RED (naslo-tr3so): window = %d bytes digest %s, want the complete %d-byte content (digest %s)",
			win.Size, win.Digest, len(content), shaDigest(content))
	}
}
