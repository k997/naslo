package syncsftp

// budget_test.go — 每文件字节预算的钉测(naslo-08ceh①,wire 层脚本服务器)。
//
// 票面缺陷:readStagedWindow 与 hashFileByPath 的读取循环没有读前字节
// 预算——:857 的 st.Size!=count 是读后核对,不是读前预算;恶意/失控
// 服务器「声明小尺寸、流式输出无限数据」时,读窗把本地 scratch 无界灌满
// (磁盘/数据盘撑满,连带控制库写失败),Scan 面把带宽无界烧尽。对照
// rebaseline.go maxRebaselineReadBytes=1<<30 的 LimitReader 纪律,读面
// 按 DefaultMaxFileReadBytes(测试缝 maxFileReadBytes)封顶:超限 typed
// SOURCE_UNSTABLE——摘要/窗口证明不了完整,绝不冒充;scratch 清理照走
// 既有错误路径,零残留。
//
// 修前红:
//   - TestReadWindowBudgetCapsUnboundedStream:无限流读窗永不返回
//     (守护超时即红,zero_data_test.go 的病态服务器钉测同形);
//   - TestReadWindowBudgetRefusesOversizedDeclaredSizeBeforeStreaming:
//     声明尺寸超预算的诚实文件被全量落盘后才成功(红:OPEN 已发生、
//     scratch 已有全尺寸窗口);修后开流前 typed 拒绝,零数据请求、
//     零 scratch 残留;
//   - TestScanHashBudgetCapsPerFileRead:超预算大文件的摘要照算不误
//     (红:返回完整摘要);修后 typed 拒绝。

import (
	"context"
	"errors"
	"io"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"testing"
	"time"

	domainsync "naslo/internal/domain/sync"
)

// fakeBudgetServer 是读面预算钉测的 wire 子集服务器:open/read/close +
// stat/lstat/readlink 围栏面。三轴可控——声明尺寸(与实际流解耦)、
// 无限流(READ 永不 EOF)、请求计数(OPEN/READ 发生与否是「读前 vs
// 读后」预算的证据面)。
type fakeBudgetServer struct {
	mu sync.Mutex
	// files 是按路径键的实际内容流(open 后按 READ 偏移分页交付)。
	files map[string]string
	// declaredSize 是 STAT/LSTAT 报告的尺寸;缺席键 = 真实长度。
	// 「声明小尺寸、实际流无限」的服务器类由 (declaredSize, forever) 合成。
	declaredSize map[string]uint64
	// forever:该路径的 READ 永不 EOF(内容循环交付)——病态服务器类。
	forever map[string]bool
	// 每回答一次 READ 睡眠该时长(给修前红的守护窗口内限流:无限流测试
	// 在守护超时前最多落盘 守护秒×分页速率 的字节,不撑爆临时盘)。
	pace time.Duration

	openCalls int
	readCalls int
	readBytes int64
}

func startFakeBudgetServer(t *testing.T, srv *fakeBudgetServer) *sftpClient {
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

func (s *fakeBudgetServer) writeStatus(w io.Writer, id, code uint32, msg string) bool {
	var e sfpEnc
	e.byteVal(fxpStatus)
	e.u32(id)
	e.u32(code)
	e.str(msg)
	e.str("")
	return writeFrame(w, e.buf.Bytes()) == nil
}

func (s *fakeBudgetServer) writeAttrs(w io.Writer, id uint32, size uint64) bool {
	var e sfpEnc
	e.byteVal(fxpAttrs)
	e.u32(id)
	e.u32(attrSize | attrPerms)
	e.u64(size)
	e.u32(permRegular)
	return writeFrame(w, e.buf.Bytes()) == nil
}

func (s *fakeBudgetServer) answer(typ byte, id uint32, d *sfpDec, w io.Writer) bool {
	switch typ {
	case fxpOpen:
		path, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		_, present := s.files[path]
		s.openCalls++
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
		s.readCalls++
		s.mu.Unlock()
		if s.pace > 0 {
			time.Sleep(s.pace)
		}
		var e sfpEnc
		e.byteVal(fxpData)
		e.u32(id)
		if s.forever[path] {
			// 无限流:每次回答满页数据(内容循环铺满),永不 EOF——病态
			// 服务器类(声明尺寸撒谎 + 流式输出无限数据)。
			chunk := make([]byte, want)
			for i := range chunk {
				chunk[i] = content[i%len(content)]
			}
			s.mu.Lock()
			s.readBytes += int64(len(chunk))
			s.mu.Unlock()
			e.str(string(chunk))
			return writeFrame(w, e.buf.Bytes()) == nil
		}
		if off >= uint64(len(content)) {
			return s.writeStatus(w, id, statusEOF, "end of file")
		}
		end := uint64(len(content))
		if off+uint64(want) < end {
			end = off + uint64(want)
		}
		s.mu.Lock()
		s.readBytes += int64(end - off)
		s.mu.Unlock()
		e.str(content[off:end])
		return writeFrame(w, e.buf.Bytes()) == nil
	case fxpClose:
		if _, err := d.str(); err != nil {
			return false
		}
		return s.writeStatus(w, id, statusOK, "")
	case fxpStat, fxpLstat:
		path, err := d.str()
		if err != nil {
			return false
		}
		s.mu.Lock()
		content, present := s.files[path]
		declared, hasDeclared := s.declaredSize[path]
		s.mu.Unlock()
		if !present {
			return s.writeStatus(w, id, statusNoSuchFile, "no such file")
		}
		if !hasDeclared {
			declared = uint64(len(content))
		}
		return s.writeAttrs(w, id, declared)
	case fxpReadlink:
		if _, err := d.str(); err != nil {
			return false
		}
		return s.writeStatus(w, id, statusFailure, "not a symlink")
	default:
		return s.writeStatus(w, id, statusOpUnsupp, "scripted server: unsupported request")
	}
}

// withFileReadBudget 把单文件读面预算收到测试量级并注册恢复。
func withFileReadBudget(t *testing.T, n int64) {
	t.Helper()
	old := maxFileReadBytes
	maxFileReadBytes = n
	t.Cleanup(func() { maxFileReadBytes = old })
}

// windowLeftovers 数 scratch 根下的读窗残留(零残留断言面)。
func windowLeftovers(t *testing.T, scratch string) []string {
	t.Helper()
	entries, err := os.ReadDir(scratch)
	if err != nil {
		t.Fatalf("read scratch root: %v", err)
	}
	var out []string
	for _, e := range entries {
		if strings.HasPrefix(e.Name(), windowPrefix) {
			out = append(out, filepath.Join(scratch, e.Name()))
		}
	}
	return out
}

// TestReadWindowBudgetCapsUnboundedStream —「声明 size 小、实际流无限」的
// 恶意/失控服务器类:读窗必须在每文件字节预算处 typed 拒绝(SOURCE_
// UNSTABLE),scratch 零残留。修前读取循环没有读前预算,无限流永不返回
// (守护超时即红;zero_data_test.go 病态服务器钉测同形)。
func TestReadWindowBudgetCapsUnboundedStream(t *testing.T) {
	const budget = 3 * 32768 // 三个分页即到点
	withFileReadBudget(t, budget)
	scratch := t.TempDir()
	srv := &fakeBudgetServer{
		files:        map[string]string{"/src/a.txt": "declared-as-four-bytes"},
		declaredSize: map[string]uint64{"/src/a.txt": 4}, // 声明尺寸撒谎
		forever:      map[string]bool{"/src/a.txt": true},
		pace:         2 * time.Millisecond, // 守护窗口内字节量有界(~80MiB)
	}
	client := startFakeBudgetServer(t, srv)
	tr := NewTransport(Registry{}, scratch)

	done := make(chan struct{})
	var win domainsync.SourceContent
	var err error
	go func() {
		defer close(done)
		win, err = tr.readStagedWindow(client, "/src", "", "a.txt")
	}()
	select {
	case <-done:
	case <-time.After(5 * time.Second):
		t.Fatal("RED (naslo-08ceh): a server that declares a small size and streams forever must be stopped by the per-file byte budget, not read without bound")
	}
	if !errors.Is(err, domainsync.ErrSourceUnstable) {
		t.Fatalf("unbounded stream over the per-file budget must be typed SOURCE_UNSTABLE, got %v", err)
	}
	if win.Content != nil {
		t.Fatal("a refused window must not hand out content")
	}
	if leftovers := windowLeftovers(t, scratch); len(leftovers) != 0 {
		t.Fatalf("the refused read window left scratch residue %v; the cleanup path must leave zero files", leftovers)
	}
}

// TestReadWindowBudgetRefusesOversizedDeclaredSizeBeforeStreaming — 声明
// 尺寸超预算:读前预算必须在开流之前 typed 拒绝(零 OPEN、零 READ、
// scratch 零残留)。修前没有读前预算,诚实的大文件被全量落盘后才交出
// 窗口(红:数据请求已发生、scratch 已有全尺寸落盘)。
func TestReadWindowBudgetRefusesOversizedDeclaredSizeBeforeStreaming(t *testing.T) {
	const budget = 64 << 10
	withFileReadBudget(t, budget)
	scratch := t.TempDir()
	srv := &fakeBudgetServer{
		files:        map[string]string{"/src/big.bin": strings.Repeat("B", budget*4)},
		declaredSize: map[string]uint64{"/src/big.bin": budget * 4}, // 诚实声明
	}
	client := startFakeBudgetServer(t, srv)
	tr := NewTransport(Registry{}, scratch)

	_, err := tr.readStagedWindow(client, "/src", "", "big.bin")
	if !errors.Is(err, domainsync.ErrSourceUnstable) {
		t.Fatalf("RED (naslo-08ceh): a file whose declared size exceeds the per-file budget must be refused before any data-plane request, got %v", err)
	}
	srv.mu.Lock()
	opens, reads := srv.openCalls, srv.readCalls
	srv.mu.Unlock()
	if opens != 0 || reads != 0 {
		t.Fatalf("RED (naslo-08ceh): the refusal must precede the data stream, but the server saw %d OPEN / %d READ requests", opens, reads)
	}
	if leftovers := windowLeftovers(t, scratch); len(leftovers) != 0 {
		t.Fatalf("the pre-stream refusal left scratch residue %v", leftovers)
	}
}

// TestScanHashBudgetCapsPerFileRead — 枚举/围栏共用的 hashFileByPath 同受
// 每文件字节预算(修前:全量读,超预算大文件的摘要照算不误)。修后超限
// typed SOURCE_UNSTABLE——摘要证明不了完整,绝不冒充枚举事实。
func TestScanHashBudgetCapsPerFileRead(t *testing.T) {
	const budget = 64 << 10
	withFileReadBudget(t, budget)
	srv := &fakeBudgetServer{
		files: map[string]string{"/scope/huge.bin": strings.Repeat("S", budget*4)},
	}
	client := startFakeBudgetServer(t, srv)

	digest, count, err := hashFileByPath(context.Background(), client, "/scope/huge.bin")
	if !errors.Is(err, domainsync.ErrSourceUnstable) {
		t.Fatalf("RED (naslo-08ceh): a per-file digest past the byte budget must be typed SOURCE_UNSTABLE, got digest=%s count=%d err=%v", digest, count, err)
	}
}

// TestSmallFilesStayInsideBudget — 正常小文件读写行为不回归:预算内的
// 诚实文件,读窗与摘要都照常完整交付(既有全量测试绿的钉面)。
func TestSmallFilesStayInsideBudget(t *testing.T) {
	const budget = 64 << 10
	withFileReadBudget(t, budget)
	scratch := t.TempDir()
	const content = "small-honest-bytes"
	srv := &fakeBudgetServer{
		files: map[string]string{"/src/small.txt": content},
	}
	client := startFakeBudgetServer(t, srv)
	tr := NewTransport(Registry{}, scratch)

	win, err := tr.readStagedWindow(client, "/src", "", "small.txt")
	if err != nil {
		t.Fatalf("a small honest file must read normally: %v", err)
	}
	b, _ := io.ReadAll(win.Content)
	abandonTestWindow(win)
	if string(b) != content || win.Size != int64(len(content)) {
		t.Fatalf("window = %q (%d bytes), want the intact %d-byte content", b, win.Size, len(content))
	}
	digest, count, err := hashFileByPath(context.Background(), client, "/src/small.txt")
	if err != nil || count != int64(len(content)) || digest != shaDigest(content) {
		t.Fatalf("small-file digest = %s/%d/%v, want the full-content digest", digest, count, err)
	}
	if leftovers := windowLeftovers(t, scratch); len(leftovers) != 0 {
		t.Fatalf("a consumed window must leave zero scratch residue, got %v", leftovers)
	}
}

// TestProbeNeverOpensTheDataStream — 存在性探针的请求形状钉测(naslo-
// 08ceh②):Probe 以 LSTAT(+READLINK 围栏)回答在场与否,零 OPEN、
// 零 READ——存在性提问发生在元数据面,绝不进入数据流。
func TestProbeNeverOpensTheDataStream(t *testing.T) {
	srv := &fakeBudgetServer{
		files: map[string]string{"/src/there.txt": "present-bytes"},
	}
	client := startFakeBudgetServer(t, srv)
	tr := NewTransport(Registry{}, "")

	// 在场:nil,零数据面请求。
	if err := tr.probeFenced(client, "/src", "", "there.txt"); err != nil {
		t.Fatalf("probe of a present regular file must answer nil, got %v", err)
	}
	// 可证缺席:ErrSourceAbsent,同样零数据面请求。
	if err := tr.probeFenced(client, "/src", "", "gone.txt"); !errors.Is(err, domainsync.ErrSourceAbsent) {
		t.Fatalf("probe of an absent path must be typed ErrSourceAbsent, got %v", err)
	}
	srv.mu.Lock()
	opens, reads := srv.openCalls, srv.readCalls
	srv.mu.Unlock()
	if opens != 0 || reads != 0 {
		t.Fatalf("the existence question must stay off the data stream, but the server saw %d OPEN / %d READ requests", opens, reads)
	}
}
