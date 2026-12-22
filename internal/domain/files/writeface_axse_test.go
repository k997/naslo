//go:build linux

package files

// writeface_axse_test.go — naslo-axse publishFrom 回搬腿的红旗钉测。
//
// 攻击面(与 naslo-d3mk delete/move 回搬腿同族):publishFrom 的认领腿
// (part 名 → .pub-<token>,RENAME_NOREPLACE)与回搬腿(.pub-<token> →
// part 名)之间存在窗口——staging 命名空间物理上位于共享树内(SMB 客户端
// 可写,writefs.go 头注),窗口期并发写者可在原 part 名创建新对象;五处
// 回搬(writefs.go:698/702/706/712/718)曾用 flags=0(替换语义),回搬会
// 静默 unlink 该窗口期占名的新对象。确定性红:经 fstatatFn 注入缝在认领
// rename 与身份证明 fstat 之间向 staging part 名塞入并发占名者,并注入
// 一种拒绝(证明失败 / dev 越界 / 非普通文件 / 目的父目录不可达 / 第二腿
// rename 撞目的名 incumbent);断言占名者仍在位、原对象滞留 .pub-<token>、
// 结果为可判定的 pre-effect 形状(修前:占名者被回搬覆盖)。
//
// 配套恢复腿钉测:滞留 .pub-<uid> 的对象按 token 重导出(重试 commit 恢复
// 正常发布链);.pub- 名下的外来对象绝不触碰。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// axseLeg is one deterministic refusal injection for the publish claim's
// proof observation of the token temp name (d3mkLeg shape), plus the two
// post-proof refusal shapes of publishFrom's later legs.
type axseLeg struct {
	name     string
	proofErr error                                // non-nil: the proof fstat itself fails
	mutate   func(st *unix.Stat_t, rootDev int64) // nil: the observation passes through
	// brokenDstParent plants a FILE where the destination parent chain needs
	// a directory (site 4's walkWrite refusal).
	brokenDstParent bool
	// occupiedDst plants an incumbent at the destination name (site 5's
	// second-leg EEXIST refusal).
	occupiedDst bool
}

var axseLegs = []axseLeg{
	{name: "proof-failure", proofErr: errors.New("injected publish identity-proof failure")},
	{name: "cross-device", mutate: func(st *unix.Stat_t, rootDev int64) { st.Dev = uint64(rootDev) + 1 }},
	{name: "non-regular", mutate: func(st *unix.Stat_t, _ int64) { st.Mode = unix.S_IFLNK }},
	{name: "destination-parent-unreachable", brokenDstParent: true},
	{name: "destination-occupied", occupiedDst: true},
}

// axseArmClaimant plants the concurrent same-name claimant at the staging
// part name inside the handshake window (the claim rename landed, the proof
// fstat of the claim temp name has not run yet) and applies one refusal leg
// to that observation.
func axseArmClaimant(t *testing.T, stagingDir, partRel, claimant, tmp string, leg axseLeg, rootDev int64) {
	t.Helper()
	partAbs := filepath.Join(stagingDir, filepath.FromSlash(partRel))
	real := fstatatFn
	armed := true
	fstatatFn = func(dirfd int, name string) (unix.Stat_t, error) {
		if armed && name == tmp {
			armed = false
			if err := os.WriteFile(partAbs, []byte(claimant), 0o600); err != nil {
				t.Fatal(err)
			}
			if leg.proofErr != nil {
				return unix.Stat_t{}, leg.proofErr
			}
			st, err := real(dirfd, name)
			if err != nil {
				return st, err
			}
			if leg.mutate != nil {
				leg.mutate(&st, rootDev)
			}
			return st, nil
		}
		return real(dirfd, name)
	}
	t.Cleanup(func() { fstatatFn = real })
}

// TestAXSEPublishRollbackNeverOverwritesConcurrentClaimant — publishFrom 的
// 五条回搬腿(证明失败 / dev 越界 / 非普通文件 / 目的父目录不可达 / 第二腿
// rename 拒绝)遇到窗口内并发占名:占名者必须在位、原对象必须滞留
// .pub-<token> 名下、结果必须是可判定的 pre-effect 形状(绝不是
// publishApplied 的「已发布」冒充,也不是 TARGET_OCCUPIED 的「staging 保留
// part 名」契约)。
func TestAXSEPublishRollbackNeverOverwritesConcurrentClaimant(t *testing.T) {
	const (
		pinned    = "pinned-staged-object-never-silently-restored"
		claimant  = "concurrent-claimant-never-unlinked"
		incumbent = "destination-incumbent-never-touched"
	)
	for _, leg := range axseLegs {
		t.Run(leg.name, func(t *testing.T) {
			stagingDir := t.TempDir()
			viewDir := t.TempDir()
			writeTestFile(t, stagingDir, "sess/upload.bin", pinned)
			if leg.brokenDstParent {
				writeTestFile(t, viewDir, "out", "not-a-directory")
			} else {
				if err := os.Mkdir(filepath.Join(viewDir, "out"), 0o755); err != nil {
					t.Fatal(err)
				}
				if leg.occupiedDst {
					writeTestFile(t, viewDir, "out/pub.bin", incumbent)
				}
			}
			staging := openTestRoot(t, stagingDir)
			view := openTestRoot(t, viewDir)
			token := "axse-1"
			tmp := publishTempPrefix + token
			axseArmClaimant(t, stagingDir, "sess/upload.bin", claimant, tmp, leg, staging.pin.id.Dev)

			_, perr := view.publishFrom(staging, "sess/upload.bin", "out/pub.bin", token)
			if perr == nil {
				t.Fatalf("the refused publish leg returned no error")
			}
			// 可判定形状: pre-effect —— 目的名从未被命名。回搬被拒后既不是
			// publishApplied(效果未发生),也不是 errTargetOccupied(输者契约
			// 承诺 part 名完好,此处并不成立)。
			if publishApplied(perr) {
				t.Fatalf("a refused rollback is a PRE-effect refusal (nothing was named at the destination), got the post-effect marker: %v", perr)
			}
			if errors.Is(perr, errTargetOccupied) {
				t.Fatalf("a refused rollback strands the staged object under the claim name — the TARGET_OCCUPIED loser contract (part name intact) does not hold: %v", perr)
			}
			// naslo-axse 修后补强:滞留形状携带可判定 marker(红先行段只用
			// 既有断言面——修前不存在该符号)。
			if !errors.Is(perr, errClaimStranded) {
				t.Fatalf("the stranded refusal must carry the decidable errClaimStranded marker: %v", perr)
			}
			if got, rerr := os.ReadFile(filepath.Join(stagingDir, "sess", "upload.bin")); rerr != nil || string(got) != claimant {
				t.Fatalf("the concurrent claimant at the part name was silently replaced: %q err=%v", got, rerr)
			}
			if got, rerr := os.ReadFile(filepath.Join(stagingDir, "sess", tmp)); rerr != nil || string(got) != pinned {
				t.Fatalf("the staged object must stay preserved under the claim name %s: %q err=%v", tmp, got, rerr)
			}
			switch {
			case leg.occupiedDst:
				if got, rerr := os.ReadFile(filepath.Join(viewDir, "out", "pub.bin")); rerr != nil || string(got) != incumbent {
					t.Fatalf("the destination incumbent was disturbed: %q err=%v", got, rerr)
				}
			case !leg.brokenDstParent:
				if _, serr := os.Lstat(filepath.Join(viewDir, "out", "pub.bin")); !os.IsNotExist(serr) {
					t.Fatalf("the destination was named despite the pre-effect refusal")
				}
			}
		})
	}
}

// TestAXSEStrandedClaimCommitRetryResumes — naslo-axse 恢复腿钉测:回搬被拒
// 后滞留 .pub-<uid> 名下的 staged 对象必须可按 token 重导出——重试 commit
// 先把对象搬回 part 名(锚 = chunk ACK 的 inode 回执,与 deleteResume/
// moveResume 同形),再走正常校验→发布链(修前红:digest 校验在 part 名
// NOT_FOUND,ACTIVE 会话永久不可发布,只能 Abort 弃传)。
func TestAXSEStrandedClaimCommitRetryResumes(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	content := []byte("stranded-claim-must-resume")
	u := f.create(t, "alice", "axse/resume.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, content)
	s := f.get(t, "alice", u.UID)
	if s.StagingIno == 0 {
		t.Fatalf("fixture session lacks the staging inode receipt (the resume anchor)")
	}
	// Hand-build the stranded world a refused rollback leaves behind: the
	// staged object under the claim name, the part name gone (the exact
	// post-state of the five rollback legs meeting a claimant).
	if err := os.Rename(f.stagingFile(u.UID), filepath.Join(f.staging, u.UID, publishTempPrefix+u.UID)); err != nil {
		t.Fatal(err)
	}

	res, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID, Revision: s.Revision})
	if err != nil {
		t.Fatalf("commit over a stranded claim must resume the staged object and publish: %v", err)
	}
	if res.State != UploadStateCommitted {
		t.Fatalf("commit state = %s, want COMMITTED", res.State)
	}
	if got := f.readFile("axse/resume.bin"); got != string(content) {
		t.Fatalf("published bytes = %q, want the chunked content", got)
	}
	if _, serr := os.Lstat(f.stagingFile(u.UID)); !os.IsNotExist(serr) {
		t.Fatalf("staging survived the resumed commit: %v", serr)
	}
}

// TestAXSEForeignClaimObjectNeverTouched — 恢复腿的对象认领纪律:.pub-<uid>
// 名下不是本会话回执对象(外来对象)时绝不触碰——commit 如实以 pre-effect
// 拒绝(part 名缺失 → NOT_FOUND),绝不收编、绝不删除外来材料。
func TestAXSEForeignClaimObjectNeverTouched(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	content := []byte("own-material-only")
	u := f.create(t, "alice", "axse/foreign.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, content)
	s := f.get(t, "alice", u.UID)

	claimPath := filepath.Join(f.staging, u.UID, publishTempPrefix+u.UID)
	if err := os.Remove(f.stagingFile(u.UID)); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(claimPath, []byte("foreign-object-under-claim-name"), 0o600); err != nil {
		t.Fatal(err)
	}

	_, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID, Revision: s.Revision})
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("commit over a foreign claim object = %v, want typed NOT_FOUND (pre-effect, nothing adopted)", err)
	}
	if b, rerr := os.ReadFile(claimPath); rerr != nil || string(b) != "foreign-object-under-claim-name" {
		t.Fatalf("the foreign object under the claim name was touched: %q err=%v", b, rerr)
	}
	// The session stays open and honest: nothing published, nothing adopted,
	// no publish receipt.
	after := f.get(t, "alice", u.UID)
	if after.State != UploadStateActive || after.PublishIntent {
		t.Fatalf("session after the refused resume = %+v, want ACTIVE without intent", after)
	}
}
