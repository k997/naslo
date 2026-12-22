//go:build linux

package files

// upload_staging_excl_test.go — staging 独占创建纪律钉测(naslo-0tik):
// staging 段在共享树内(SMB 可达),同 part 名可被预置——三条写链
// (批执行/解压/上传)的 part 创建必须同一 O_EXCL 纪律:
//   - 首建:预置同名 staging 文件的首 chunk typed 拒绝(STAGING_DRIFTED)
//     而非覆写,预置字节原样保留(删除资源 ≠ 删除数据);
//   - 续传:chunk ACK 的 inode 回执换出(同名异对象)时,下一 chunk 在
//     任何字节落盘前 typed 拒绝——已确认字节绝不写进被换名的对象;
//   - 正常续传(同对象)不受影响:多 chunk 会话照常推进。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
)

// TestChunkRefusesPlantedStagingNameInsteadOfOverwrite 钉首建腿:预置
// 同名 staging 文件后,首个 chunk typed 拒绝且不触碰预置对象。
func TestChunkRefusesPlantedStagingNameInsteadOfOverwrite(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()

	content := []byte("legitimate-content")
	u := f.create(t, "alice", "docs/planted.bin", content)

	// 在会话的 staging 名上预置外部对象(共享树内 SMB 可写的形状)。
	planted := []byte("FOREIGN-PLANTED-BYTES")
	if err := os.MkdirAll(filepath.Join(f.staging, u.UID), 0o700); err != nil {
		t.Fatal(err)
	}
	stagedPath := f.stagingFile(u.UID)
	if err := os.WriteFile(stagedPath, planted, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := f.svc.Chunk(ctx, ChunkRequest{
		Principal: "alice", UID: u.UID, Offset: 0,
		Digest: sha256hexBytes(content), Body: content,
	})
	if !errs.Is(err, CodeStagingDrifted) {
		t.Fatalf("first chunk over a planted staging name: want STAGING_DRIFTED, got %v", err)
	}
	// 预置对象逐字保留:拒绝不覆写、不删除。
	got, rerr := os.ReadFile(stagedPath)
	if rerr != nil {
		t.Fatalf("read planted object: %v", rerr)
	}
	if string(got) != string(planted) {
		t.Fatalf("planted object was modified: got %q, want %q", got, planted)
	}
	// 会话未推进:零 chunk 行,frontier 原地(拒绝零效果)。
	s := f.get(t, "alice", u.UID)
	if s.Frontier != 0 || s.State != UploadStatePending {
		t.Fatalf("session after refused chunk = frontier %d state %s, want 0/PENDING",
			s.Frontier, s.State)
	}
}

// TestChunkResumeRefusesSwappedStagingObject 钉续传腿:inode 回执指向的
// 对象被同名换出后,下一 chunk 在写任何字节前 typed 拒绝。
func TestChunkResumeRefusesSwappedStagingObject(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()

	first := []byte("confirmed-first-half-")
	second := []byte("second-half")
	u := f.create(t, "alice", "docs/resumed.bin", append(append([]byte{}, first...), second...))
	f.sendChunk(t, "alice", u.UID, 0, first)

	// 同名换出:删除已确认对象,放一个异对象顶名。
	stagedPath := f.stagingFile(u.UID)
	if err := os.Remove(stagedPath); err != nil {
		t.Fatal(err)
	}
	foreign := []byte("SWAPPED-IN-OBJECT")
	if err := os.WriteFile(stagedPath, foreign, 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := f.svc.Chunk(ctx, ChunkRequest{
		Principal: "alice", UID: u.UID, Offset: int64(len(first)),
		Digest: sha256hexBytes(second), Body: second,
	})
	if !errs.Is(err, CodeStagingDrifted) {
		t.Fatalf("resume chunk over a swapped staging object: want STAGING_DRIFTED, got %v", err)
	}
	// 换入对象未被写入(已确认字节绝不写进被换名的对象)。
	got, rerr := os.ReadFile(stagedPath)
	if rerr != nil {
		t.Fatalf("read swapped-in object: %v", rerr)
	}
	if string(got) != string(foreign) {
		t.Fatalf("swapped-in object was written to: got %q, want %q", got, foreign)
	}
}

// TestChunkResumeSameObjectContinues 钉正常续传:同对象(mtime/内容推进,
// inode 不变)的续传 chunk 照常 ACK——独占纪律不误伤合法续传。
func TestChunkResumeSameObjectContinues(t *testing.T) {
	f := newUploadFixture(t)

	first := []byte("resume-ok-first-")
	second := []byte("second")
	u := f.create(t, "alice", "docs/resume-ok.bin", append(append([]byte{}, first...), second...))
	f.sendChunk(t, "alice", u.UID, 0, first)
	res := f.sendChunk(t, "alice", u.UID, int64(len(first)), second)
	if res.Frontier != int64(len(first)+len(second)) {
		t.Fatalf("resume frontier = %d, want %d", res.Frontier, len(first)+len(second))
	}
}
