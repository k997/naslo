package files

// upload_io001_write_test.go — 分块体写(WriteAt)的 errno/短写注入腿
// (naslo-krxqe,upload_io001 家族)。
//
// 票面缺口:分块写路径唯一 errno 面是 WriteAt,但 UploadHooks 此前没有
// 任何缝能让写调用本身失败——upload_ymx1_test.go 头注宣称的「ENOSPC
// 三态诚实」是无测试观察的宣称;且实现曾忽略 WriteAt 的 n,短写后仍会
// 走到 ACK,已确认前缀完整性静默断裂。
//
// 红证(mutation 敏感性,/tmp/krxqe-red.log 逐字):去掉调用点的
// n != len 检查(还原旧忽略 n 的形状)后,短写腿转红——「已确认前缀
// 不动、该块不 ACK、会话可续传」的断言被违反;还原后转绿。
import (
	"context"
	"os"
	"syscall"
	"testing"

	"naslo/internal/errs"
)

// writeInjector 是分块体写缝的注入器:failOffset 之后按形状注入
// ENOSPC(错误腿)或短写(n<len 且无 err 腿)。
type writeInjector struct {
	failOffset int64
	shortWrite bool
	err        error
	calls      int
}

func (i *writeInjector) hook(p []byte, off int64, real func([]byte, int64) (int, error)) (int, error) {
	i.calls++
	if off == i.failOffset {
		if i.shortWrite {
			return len(p) / 2, nil
		}
		return 0, i.err
	}
	return real(p, off)
}

// ENOSPC 腿:第 N 块写失败 → 该块不 ACK、frontier 不动、已确认前缀字节
// 不动(注入未落任何字节)、会话可续传(同 offset 重试成功)。
func TestIO001ChunkWriteFailureNeverAcks(t *testing.T) {
	ctx := context.Background()
	chunk0 := []byte("confirmed-prefix-bytes-00000000000000000000")
	chunk1 := []byte("never-acked-chunk-one-bytes-000000000000000")
	inj := &writeInjector{failOffset: int64(len(chunk0)), err: syscall.ENOSPC}
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{WriteChunk: inj.hook}})
	u := f.create(t, "alice", "io001/write-enospc.bin", append(append([]byte{}, chunk0...), chunk1...))

	f.sendChunk(t, "alice", u.UID, 0, chunk0) // 已确认前缀

	_, err := f.svc.Chunk(ctx, ChunkRequest{Principal: "alice", UID: u.UID,
		Offset: int64(len(chunk0)), Digest: sha256hexBytes(chunk1), Body: chunk1})
	wantUploadCode(t, err, errs.CodeServerBusy)

	// 该块不 ACK:frontier 不动、无 chunk 行、会话状态未被误标。
	s := f.get(t, "alice", u.UID)
	if s.Frontier != int64(len(chunk0)) {
		t.Fatalf("frontier advanced past a failed chunk write: %+v", s)
	}
	if _, present, _ := f.svc.ledger.GetChunk(ctx, u.UID, int64(len(chunk0))); present {
		t.Fatal("a chunk row was recorded despite the write failure")
	}
	if s.State == UploadStateCommitUncertain {
		t.Fatalf("a failed chunk write must not surface COMMIT_UNCERTAIN: %+v", s)
	}

	// 已确认前缀字节不动:注入腿未落任何字节,staged 文件恰为前缀。
	b, rerr := os.ReadFile(f.stagingFile(u.UID))
	if rerr != nil {
		t.Fatalf("read staged file: %v", rerr)
	}
	if len(b) != len(chunk0) || string(b) != string(chunk0) {
		t.Fatalf("staged bytes changed by the failed write: len=%d", len(b))
	}

	// 会话可续传:撤掉注入,同 offset 重试成功(frontier 推进,字节齐)。
	f.svc.cfg.Hooks.WriteChunk = nil
	res := f.sendChunk(t, "alice", u.UID, int64(len(chunk0)), chunk1)
	if res.Frontier != int64(len(chunk0)+len(chunk1)) {
		t.Fatalf("resume frontier = %d, want %d", res.Frontier, len(chunk0)+len(chunk1))
	}
	b, rerr = os.ReadFile(f.stagingFile(u.UID))
	if rerr != nil || len(b) != len(chunk0)+len(chunk1) {
		t.Fatalf("staged bytes after resume: len=%d err=%v", len(b), rerr)
	}
}

// 短写腿:WriteAt 返回 n<len(p) 且无 err → 同样不 ACK(旧实现忽略 n 会
// 把半截块当成功,前缀完整性静默断裂)。
func TestIO001ShortWriteNeverAcks(t *testing.T) {
	ctx := context.Background()
	chunk0 := []byte("confirmed-prefix-bytes-11111111111111111111")
	chunk1 := []byte("short-written-chunk-one-never-acked-00000000")
	inj := &writeInjector{failOffset: int64(len(chunk0)), shortWrite: true}
	f := newUploadFixtureCfg(t, UploadConfig{Hooks: UploadHooks{WriteChunk: inj.hook}})
	u := f.create(t, "alice", "io001/write-short.bin", append(append([]byte{}, chunk0...), chunk1...))

	f.sendChunk(t, "alice", u.UID, 0, chunk0)

	_, err := f.svc.Chunk(ctx, ChunkRequest{Principal: "alice", UID: u.UID,
		Offset: int64(len(chunk0)), Digest: sha256hexBytes(chunk1), Body: chunk1})
	wantUploadCode(t, err, errs.CodeServerBusy)

	// 半截字节落在未确认区间(重写合法),但确认面必须纹丝不动:
	// 无 chunk 行、frontier 不动、已确认前缀逐字节原样。
	s := f.get(t, "alice", u.UID)
	if s.Frontier != int64(len(chunk0)) {
		t.Fatalf("frontier advanced past a short write: %+v", s)
	}
	if _, present, _ := f.svc.ledger.GetChunk(ctx, u.UID, int64(len(chunk0))); present {
		t.Fatal("a chunk row was recorded despite a short write")
	}
	b, rerr := os.ReadFile(f.stagingFile(u.UID))
	if rerr != nil {
		t.Fatalf("read staged file: %v", rerr)
	}
	if len(b) < len(chunk0) || string(b[:len(chunk0)]) != string(chunk0) {
		t.Fatalf("confirmed prefix mutated: len=%d", len(b))
	}

	// 会话可续传:撤掉注入,同 offset 重试整块重写(未确认区间重写合法)。
	f.svc.cfg.Hooks.WriteChunk = nil
	res := f.sendChunk(t, "alice", u.UID, int64(len(chunk0)), chunk1)
	if res.Frontier != int64(len(chunk0)+len(chunk1)) {
		t.Fatalf("resume frontier = %d, want %d", res.Frontier, len(chunk0)+len(chunk1))
	}
	b, rerr = os.ReadFile(f.stagingFile(u.UID))
	if rerr != nil || len(b) != len(chunk0)+len(chunk1) {
		t.Fatalf("staged bytes after resume: len=%d err=%v", len(b), rerr)
	}
}

// 正常路径腿:缝为 nil 时真实 pwrite 照常(既有正常路径测试不绿转红的
// 守卫——注入缝只包写,不改语义)。
func TestIO001WriteSeamNilPassthrough(t *testing.T) {
	f := newUploadFixture(t)
	content := []byte("nil-seam-passthrough-content")
	u := f.create(t, "alice", "io001/write-nil.bin", content)
	res := f.sendChunk(t, "alice", u.UID, 0, content)
	if res.Frontier != int64(len(content)) {
		t.Fatalf("frontier = %d, want %d", res.Frontier, len(content))
	}
	b, rerr := os.ReadFile(f.stagingFile(u.UID))
	if rerr != nil || string(b) != string(content) {
		t.Fatalf("staged bytes: %q err=%v", b, rerr)
	}
}
