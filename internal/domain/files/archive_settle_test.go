//go:build linux

package files

// naslo-i3wz 红测:归档 UNCERTAIN 无结算出口的三条腿。
//   (a) save 模式 staging 拷贝后、save-receipt 落盘前中断 → 重跑 handle
//       应补齐 receipt 继续发布(或清除重建),而不是恒 OPERATION_UNCERTAIN;
//   (b) interrupted 归档超保留期后应被领域结算并释放 spool 预算;
//   (c) 无 operation receipt 且 CreatedAt 超 ArchiveRetention 的 spool
//       目录应按私人暂存清除。

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// injectSaveReceiptFailure 让 save-receipt.json 的落盘确定性失败一次,
// 复现 archive_service.go publishSaved「拷贝后、receipt 落盘前」的中断窗口。
// 返回还原函数。
func injectSaveReceiptFailure(t *testing.T) {
	t.Helper()
	orig := writeArchiveJSONExclusive
	failNext := true
	writeArchiveJSONExclusive = func(file string, value any) error {
		if failNext && strings.HasSuffix(filepath.ToSlash(file), "/save-receipt.json") {
			failNext = false
			return fmt.Errorf("naslo-i3wz-test: injected save receipt write failure")
		}
		return orig(file, value)
	}
	t.Cleanup(func() { writeArchiveJSONExclusive = orig })
}

// TestArchiveSaveReceiptWriteFailureRecoversOnRerun — 票面验收腿 1:
// 注入 receipt 写失败 → 重跑 handle → 断言补齐发布(或 staging 清空)。
// 重跑经 runner.Settle(interrupted→queued) 派发,handle 恢复腿应对无
// receipt 的 staging 先算 digest:等于 result.SHA256 则补 receipt 发布。
func TestArchiveSaveReceiptWriteFailureRecoversOnRerun(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootPath, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "source.txt"), []byte("save payload for recovery"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("source.txt")
	if err != nil || !present {
		t.Fatalf("Stat source: present=%v err=%v", present, err)
	}
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{},
		SpoolRoot: filepath.Join(t.TempDir(), "spool"),
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })

	injectSaveReceiptFailure(t)
	op, uid, err := svc.Submit(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items:  []ArchiveItem{{Path: "source.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}},
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeSave, RootID: testRootID, Path: "out/backup.zip"}})
	if err != nil {
		t.Fatalf("Submit save: %v", err)
	}
	interrupted := waitArchiveState(t, runner, op.ID, operation.StateInterrupted)
	if interrupted.ErrorMessage == "" || !strings.Contains(interrupted.ErrorMessage, "publish receipt") {
		t.Fatalf("injected failure error=%q, want receipt window note", interrupted.ErrorMessage)
	}
	// 中断窗口现场:staging 拷贝已落地,save-receipt 缺席,目标未发布。
	stagedPath := filepath.Join(rootPath, stagingNamespace, uid, "archive.bin")
	if _, err := os.Lstat(stagedPath); err != nil {
		t.Fatalf("stranded staging copy missing after injected receipt failure: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(svc.archiveDir(uid), "save-receipt.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("save receipt unexpectedly present: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(rootPath, "out", "backup.zip")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("destination unexpectedly published: %v", err)
	}

	// 重跑 handle(注入已在首次 save-receipt 调用上消耗,后续走真实实现)。
	if _, err := runner.Settle(context.Background(), op.ID, operation.StateQueued, nil, ""); err != nil {
		t.Fatalf("requeue interrupted archive: %v", err)
	}
	done := waitArchiveOperation(t, runner, op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("rerun state=%s error=%s, want succeeded", done.State, done.ErrorMessage)
	}
	var result ArchiveResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatal(err)
	}
	published, err := os.ReadFile(filepath.Join(rootPath, "out", "backup.zip"))
	if err != nil {
		t.Fatalf("published destination missing: %v", err)
	}
	digest := sha256.Sum256(published)
	if hex.EncodeToString(digest[:]) != result.SHA256 || int64(len(published)) != result.Size {
		t.Fatalf("published bytes size=%d sha256=%s, want result size=%d sha256=%s",
			len(published), hex.EncodeToString(digest[:]), result.Size, result.SHA256)
	}
	if _, err := os.Lstat(filepath.Join(svc.archiveDir(uid), "save-receipt.json")); err != nil {
		t.Fatalf("backfilled save receipt missing: %v", err)
	}
	if _, err := os.Lstat(stagedPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("staging copy remains after publish: %v", err)
	}
}

func mustJSON(t *testing.T, v any) []byte {
	t.Helper()
	b, err := json.Marshal(v)
	if err != nil {
		t.Fatal(err)
	}
	return b
}

// waitArchiveState 轮询直到操作行到达期望状态(interrupted 非终态,
// waitArchiveOperation 不适用)。
func waitArchiveState(t *testing.T, runner *operation.Runner, id string, want operation.State) operation.Operation {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	for time.Now().Before(deadline) {
		op, err := runner.Get(context.Background(), id)
		if err != nil {
			t.Fatal(err)
		}
		if op.State == want {
			return op
		}
		time.Sleep(10 * time.Millisecond)
	}
	op, _ := runner.Get(context.Background(), id)
	t.Fatalf("archive operation did not reach %s: state=%s error=%s", want, op.State, op.ErrorMessage)
	return operation.Operation{}
}

// TestArchiveSettleInterruptedDownloadFromCompleteEvidenceWithoutRerun —
// 票面验收腿 2:制造 interrupted 归档 → 调恢复入口 → 证据齐则结算
// succeeded(直接结算,不经重排重算)。
func TestArchiveSettleInterruptedDownloadFromCompleteEvidenceWithoutRerun(t *testing.T) {
	rootPath := t.TempDir()
	spool := filepath.Join(t.TempDir(), "spool")
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: spool,
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}

	const uid = "arc-settle0000000000000000000000aa"
	archive := []byte("complete interrupted archive")
	digest := sha256.Sum256(archive)
	op := craftInterruptedArchiveOp(t, svc, uid, archiveManifest{Version: 1, UID: uid, Principal: "user-1", RootID: testRootID,
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}, RequestHash: "aa" + strings.Repeat("0", 62),
		CreatedAt: time.Now().UTC(), ReserveBytes: int64(len(archive)), InputBytes: int64(len(archive)),
		Members: []archiveMember{{Path: "report.txt", Name: "report.txt", Identity: FileIdentity{Dev: 1, Ino: 2, Size: int64(len(archive))}}}})
	if err := os.WriteFile(filepath.Join(svc.archiveDir(uid), "archive"), archive, 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.writeOperationID(uid, op.ID); err != nil {
		t.Fatal(err)
	}
	// 证据齐即结算:源文件已删,重排重算必失败——直接结算必须成功。
	if err := os.Remove(filepath.Join(rootPath, "report.txt")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	settled, err := svc.SettleArchive(context.Background(), "user-1", uid)
	if err != nil {
		t.Fatalf("SettleArchive: %v", err)
	}
	if settled.State != operation.StateSucceeded {
		t.Fatalf("settled state=%s error=%s, want succeeded", settled.State, settled.ErrorMessage)
	}
	var result ArchiveResult
	if err := json.Unmarshal(settled.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.SHA256 != hex.EncodeToString(digest[:]) || result.Size != int64(len(archive)) || result.UID != uid {
		t.Fatalf("settled result = %+v", result)
	}
}

// TestArchiveSettleInterruptedSaveFromPublishEvidence — save 模式的完成
// 证据是 save-receipt + 已发布目标的核实:证据齐直接结算 succeeded。
func TestArchiveSettleInterruptedSaveFromPublishEvidence(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootPath, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	spool := filepath.Join(t.TempDir(), "spool")
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: spool,
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}

	const uid = "arc-settlesave00000000000000000000aa"
	destRoot, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer destRoot.Close()
	published := []byte("published save archive")
	digest := sha256.Sum256(published)
	if err := os.WriteFile(filepath.Join(rootPath, "out", "backup.zip"), published, 0o600); err != nil {
		t.Fatal(err)
	}
	info, present, err := destRoot.Stat("out/backup.zip")
	if err != nil || !present {
		t.Fatalf("Stat published: present=%v err=%v", present, err)
	}
	m := archiveManifest{Version: 1, UID: uid, Principal: "user-1", RootID: testRootID,
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeSave, RootID: testRootID, Path: "out/backup.zip"},
		RequestHash: "bb" + strings.Repeat("0", 62), CreatedAt: time.Now().UTC(),
		ReserveBytes: int64(len(published)), InputBytes: int64(len(published)),
		Members: []archiveMember{{Path: "source.txt", Name: "source.txt", Identity: FileIdentity{Dev: 1, Ino: 2, Size: int64(len(published))}}}}
	op := craftInterruptedArchiveOp(t, svc, uid, m)
	receipt := archiveSaveReceipt{UID: uid, RootID: m.Output.RootID, RootDev: destRoot.Identity().Dev, RootIno: destRoot.Identity().Ino,
		Path: m.Output.Path, Identity: info.Identity, Size: int64(len(published)), SHA256: hex.EncodeToString(digest[:])}
	if err := os.WriteFile(filepath.Join(svc.archiveDir(uid), "save-receipt.json"), mustJSON(t, receipt), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := svc.writeOperationID(uid, op.ID); err != nil {
		t.Fatal(err)
	}
	settled, err := svc.SettleArchive(context.Background(), "user-1", uid)
	if err != nil {
		t.Fatalf("SettleArchive: %v", err)
	}
	if settled.State != operation.StateSucceeded {
		t.Fatalf("settled state=%s error=%s, want succeeded", settled.State, settled.ErrorMessage)
	}
	var result ArchiveResult
	if err := json.Unmarshal(settled.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.SavedPath != "out/backup.zip" || result.SHA256 != hex.EncodeToString(digest[:]) {
		t.Fatalf("settled save result = %+v", result)
	}
}

// TestArchiveSettleRefusesForeignPrincipalAndLiveStates — 恢复入口的边界:
// 非属主按不存在拒绝;非 interrupted 行 typed 拒绝。
func TestArchiveSettleRefusesForeignPrincipalAndLiveStates(t *testing.T) {
	rootPath := t.TempDir()
	spool := filepath.Join(t.TempDir(), "spool")
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: spool,
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	const uid = "arc-refuse0000000000000000000000aa"
	m := archiveManifest{Version: 1, UID: uid, Principal: "user-1", RootID: testRootID,
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}, RequestHash: "cc" + strings.Repeat("0", 62),
		CreatedAt: time.Now().UTC(), ReserveBytes: 16, InputBytes: 16,
		Members: []archiveMember{{Path: "report.txt", Name: "report.txt", Identity: FileIdentity{Dev: 1, Ino: 2, Size: 16}}}}
	op := craftInterruptedArchiveOp(t, svc, uid, m)
	if err := svc.writeOperationID(uid, op.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := svc.SettleArchive(context.Background(), "user-2", uid); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("foreign principal error=%v, want NOT_FOUND", err)
	}
	if _, err := svc.SettleArchive(context.Background(), "user-1", "arc-bogus"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("bogus uid error=%v, want NOT_FOUND", err)
	}
	// queued(尚未中断)行:恢复入口 typed 拒绝。
	if _, err := runner.Settle(context.Background(), op.ID, operation.StateQueued, nil, ""); err != nil {
		t.Fatalf("requeue for live-state leg: %v", err)
	}
	live, err := operation.NewStore(db).Get(context.Background(), op.ID)
	if err != nil {
		t.Fatal(err)
	}
	if live.State != operation.StateQueued {
		t.Fatalf("live leg state=%s, want queued", live.State)
	}
	if _, err := svc.SettleArchive(context.Background(), "user-1", uid); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("live-state settle error=%v, want DEPENDENCY_BLOCKED", err)
	}
}

// craftInterruptedArchiveOp 落一条 interrupted 的 files.archive.create
// 操作行(不经 runner 派发),并把完整 manifest 写进 spool 目录。
//
// naslo-c3od 审计落档(竞速窗裁决:不可达):裸 store.Create 不经
// Runner.Submit,不唤醒 claim loop(wakeNow 只在 Submit/ConfirmWith/
// Settle(queued) 上);queued→running 的唯一写者是 store.claimNext,只在
// Start 启动的 claimLoop goroutine 里运行。本 helper 的全部调用测试构造
// runner 仅为注册 handler(SettleArchive/runner.Settle 的 CAS 结算面用),
// 从不 Start——封存 CAS(queued→interrupted)没有任何竞争者,100ms 兜底
// 轮询窗(runner.go pollInterval)根本不存在,不是「窄」。uusz 腿3
// (BootSweepStrandedLease,修录 acc1991)的「派发跑赢封存」红形依赖
// 已启动 runner + Submit 唤醒,与本形状不同。未来调用者必须维持的前置
// 不变式:封存前不得 Start runner,也不得以同库 Submit 喂活已启动的
// loop;确需已启动世界的形状,按 acc1991 配方先 runner.Stop 再封存
// (产品里 boot 清点本就先于调度循环启动)。
func craftInterruptedArchiveOp(t *testing.T, svc *ArchiveService, uid string, m archiveManifest) operation.Operation {
	t.Helper()
	params, err := json.Marshal(archiveParams{UID: uid, Principal: m.Principal, RootID: m.RootID,
		Format: m.Format, Output: m.Output, RequestHash: m.RequestHash})
	if err != nil {
		t.Fatal(err)
	}
	store := operation.NewStore(svc.db)
	op, err := store.Create(context.Background(), operation.New{Kind: KindArchiveCreate,
		Target: "files.archive/" + uid, Domains: []string{"files.archive/" + uid}, Params: params,
		Subject: "usr-op-test"})
	if err != nil {
		t.Fatalf("craft op: %v", err)
	}
	interrupted, won, err := store.InterruptFrom(context.Background(), op.ID, operation.StateQueued, "naslo-i3wz-test: crafted interrupted archive")
	if err != nil || !won {
		t.Fatalf("craft interrupt: won=%v err=%v", won, err)
	}
	if err := svc.writeManifest(uid, m); err != nil {
		t.Fatalf("craft manifest: %v", err)
	}
	return interrupted
}

// TestArchivePruneExpiredSettlesInterruptedArchiveAndReclaimsSpool —
// 票面验收腿 2 的清算面:超保留期的 interrupted 归档由 PruneExpired 结算
// (证据齐 → succeeded;证据不完整 → failed)并回收 spool,预算不再永久
// 占用。
func TestArchivePruneExpiredSettlesInterruptedArchiveAndReclaimsSpool(t *testing.T) {
	for _, tc := range []struct {
		name        string
		withArchive bool
		wantState   operation.State
	}{
		{name: "complete evidence settles succeeded", withArchive: true, wantState: operation.StateSucceeded},
		{name: "incomplete evidence settles failed", withArchive: false, wantState: operation.StateFailed},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rootPath := t.TempDir()
			spool := filepath.Join(t.TempDir(), "spool")
			db := testutil.OpenControlClone(t)
			svc, err := NewArchiveService(db, ArchiveConfig{
				Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: spool,
			})
			if err != nil {
				t.Fatalf("NewArchiveService: %v", err)
			}
			runner := operation.NewRunner(db, nil)
			if err := svc.RegisterKinds(runner); err != nil {
				t.Fatal(err)
			}
			const uid = "arc-sweep0000000000000000000000aa"
			m := archiveManifest{Version: 1, UID: uid, Principal: "user-1", RootID: testRootID,
				Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload},
				RequestHash:  "dd" + strings.Repeat("0", 62),
				CreatedAt:    time.Now().Add(-ArchiveRetention - time.Minute).UTC(),
				ReserveBytes: 1 << 20, InputBytes: 1 << 20,
				Members: []archiveMember{{Path: "report.txt", Name: "report.txt", Identity: FileIdentity{Dev: 1, Ino: 2, Size: 1 << 20}}}}
			op := craftInterruptedArchiveOp(t, svc, uid, m)
			if tc.withArchive {
				if err := os.WriteFile(filepath.Join(svc.archiveDir(uid), "archive"), []byte("sweep archive"), 0o600); err != nil {
					t.Fatal(err)
				}
			}
			if err := svc.writeOperationID(uid, op.ID); err != nil {
				t.Fatal(err)
			}
			if err := svc.PruneExpired(context.Background()); err != nil {
				t.Fatalf("PruneExpired: %v", err)
			}
			settled, err := operation.NewStore(db).Get(context.Background(), op.ID)
			if err != nil {
				t.Fatal(err)
			}
			if settled.State != tc.wantState {
				t.Fatalf("swept op state=%s error=%q, want %s", settled.State, settled.ErrorMessage, tc.wantState)
			}
			if _, err := os.Lstat(filepath.Join(svc.archiveDir(uid), "archive")); !errors.Is(err, os.ErrNotExist) {
				t.Fatalf("expired archive payload remains: %v", err)
			}
			tomb, err := readArchiveManifest(filepath.Join(svc.archiveDir(uid), "manifest.json"))
			if err != nil {
				t.Fatal(err)
			}
			if !tomb.Expired || tomb.ReserveBytes != 0 {
				t.Fatalf("spool not reclaimed as tombstone: %+v", tomb)
			}
		})
	}
}

// TestArchivePruneExpiredClearsReceiptlessExpiredDirectories — 票面验收
// 腿 3:无 operation receipt、CreatedAt 超 ArchiveRetention 的 spool 目录
// 按私人暂存清除(Submit 失败残留/受理崩溃窗口),预算归零;未超期保留。
func TestArchivePruneExpiredClearsReceiptlessExpiredDirectories(t *testing.T) {
	rootPath := t.TempDir()
	spool := filepath.Join(t.TempDir(), "spool")
	svc, err := NewArchiveService(testutil.OpenControlClone(t), ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{}, SpoolRoot: spool,
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	const staleUID = "arc-stale0000000000000000000000aa"
	const freshUID = "arc-fresh0000000000000000000000aa"
	for uid, age := range map[string]time.Duration{
		staleUID: -ArchiveRetention - time.Minute,
		freshUID: -time.Minute,
	} {
		dir := svc.archiveDir(uid)
		if err := os.Mkdir(dir, 0o700); err != nil {
			t.Fatal(err)
		}
		m := archiveManifest{Version: 1, UID: uid, Principal: "user-1", RootID: testRootID,
			Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload},
			RequestHash: "ee" + strings.Repeat("0", 62), CreatedAt: time.Now().Add(age).UTC(),
			ReserveBytes: 8 << 30, InputBytes: 8 << 30,
			Members: []archiveMember{{Path: "report.txt", Name: "report.txt", Identity: FileIdentity{Dev: 1, Ino: 2, Size: 8 << 30}}}}
		if err := os.WriteFile(filepath.Join(dir, "manifest.json"), mustJSON(t, m), 0o600); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(filepath.Join(dir, "archive"), []byte("dead staging bytes"), 0o600); err != nil {
			t.Fatal(err)
		}
		// naslo-8p6e:崩溃窗口残留的收据暂存名(内容已 fsync、rename 未及)
		// 随过期清点一并清除。
		if uid == staleUID {
			if err := os.WriteFile(filepath.Join(dir, "operation.json.tmp-3290847"), []byte(`{"id":"op-dead00000000000000000"}`), 0o600); err != nil {
				t.Fatal(err)
			}
			// naslo-cnth:manifest.json 改经同一原子发布形状后,其暂存名在
			// 同一崩溃窗口同样残留,过期清点一并清除。
			if err := os.WriteFile(filepath.Join(dir, "manifest.json.tmp-8812304"), []byte(`{"version":1}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}
	}
	if err := svc.PruneExpired(context.Background()); err != nil {
		t.Fatalf("PruneExpired: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(svc.archiveDir(staleUID), "archive")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("receiptless expired archive remains: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(svc.archiveDir(staleUID), "operation.json.tmp-3290847")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("receipt temp name survives expiry sweep: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(svc.archiveDir(staleUID), "manifest.json.tmp-8812304")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("manifest temp name survives expiry sweep: %v", err)
	}
	stale, err := readArchiveManifest(filepath.Join(svc.archiveDir(staleUID), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if !stale.Expired || stale.ReserveBytes != 0 {
		t.Fatalf("stale receiptless dir not tombstoned: %+v", stale)
	}
	if _, err := os.Lstat(filepath.Join(svc.archiveDir(freshUID), "archive")); err != nil {
		t.Fatalf("fresh receiptless dir pruned early: %v", err)
	}
}

// ---- naslo-asgh:spool 无 manifest.json 的 crash 残留目录清算 ----

// TestArchivePruneExpiredReclaimsManifestlessCrashDirectories — 修前形状:
// writeManifest 自 Mkdir 至 manifest 原子发布的窗口内进程死亡,留下无
// manifest.json 的 spool 目录;PruneExpired 对每条目 readArchiveManifest
// 失败即整趟返回错误 → boot 清点、归档 GC 与一切 Submit(每次 Submit 先
// 跑 PruneExpired)永久失败,只能手工清理 spool。naslo-cnth 后该读点持
// s.mu,而 writeManifest 自 Mkdir 至发布全程持 s.mu——持锁仍读不到
// manifest 的目录必非在途写者,可证为 crash 残留的死私人暂存,按
// i3wz(c) 同族语义立即清算(「读回可证时立即清」:锁纪律排除了在途可
// 能,无需等保留期)。删除资源≠删除数据的证据面:目录名是合法归档 UID、
// 位于属主私有 spool、目录权限形状已核,且内容只许是崩溃窗口可滞留的
// manifest 暂存名(manifest.json.tmp-*);出现任何其他对象即证不出是
// 自身私人暂存,typed 拒绝保留,不 fail-open。
func TestArchivePruneExpiredReclaimsManifestlessCrashDirectories(t *testing.T) {
	for _, tc := range []struct {
		name    string
		seed    func(t *testing.T, dir string)
		wantErr bool // true = 证不出私人暂存:typed 拒绝并保留目录
		note    string
	}{
		{name: "empty residue directory is reclaimed", seed: func(t *testing.T, dir string) {}},
		{name: "stranded manifest temp name is reclaimed", seed: func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "manifest.json.tmp-8812304"), []byte(`{"version":1}`), 0o600); err != nil {
				t.Fatal(err)
			}
		}},
		{name: "unexpected object is typed refused and retained", wantErr: true,
			note: "unexpected object in crash-leftover archive spool",
			seed: func(t *testing.T, dir string) {
				// 无 manifest 的目录不可能有 operation receipt(handler 先读
				// manifest)——出现即是外来物,不得删除。
				if err := os.WriteFile(filepath.Join(dir, "operation.json"), []byte(`{"id":"op-foreign00000000000000"}`), 0o600); err != nil {
					t.Fatal(err)
				}
			}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			rootPath := t.TempDir()
			svc, err := NewArchiveService(testutil.OpenControlClone(t), ArchiveConfig{
				Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{},
				SpoolRoot: filepath.Join(t.TempDir(), "spool"),
			})
			if err != nil {
				t.Fatalf("NewArchiveService: %v", err)
			}
			// 正常在途目录:manifest 在、未超保留期,清算不得波及。
			const liveUID = "arc-live0000000000000000000000aa"
			live := archiveManifest{Version: 1, UID: liveUID, Principal: "user-1", RootID: testRootID,
				Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload},
				RequestHash: "ac" + strings.Repeat("0", 62), CreatedAt: time.Now().UTC(),
				ReserveBytes: 1 << 20, InputBytes: 16,
				Members: []archiveMember{{Path: "report.txt", Name: "report.txt", Identity: FileIdentity{Dev: 1, Ino: 2, Size: 16}}}}
			if err := svc.writeManifest(liveUID, live); err != nil {
				t.Fatalf("craft live manifest: %v", err)
			}
			// crash 残留:Mkdir 已成、manifest 从未发布。
			const residueUID = "arc-crashresid00000000000000aa"
			if err := os.Mkdir(svc.archiveDir(residueUID), 0o700); err != nil {
				t.Fatal(err)
			}
			tc.seed(t, svc.archiveDir(residueUID))

			err = svc.PruneExpired(context.Background())
			if tc.wantErr {
				if err == nil {
					t.Fatal("PruneExpired accepted an unprovable crash-leftover directory")
				}
				if !errs.Is(err, errs.CodeDependencyBlocked) || !strings.Contains(err.Error(), tc.note) {
					t.Fatalf("refusal=%v, want DEPENDENCY_BLOCKED containing %q", err, tc.note)
				}
				if _, serr := os.Lstat(svc.archiveDir(residueUID)); serr != nil {
					t.Fatalf("refused residue directory was removed anyway: %v", serr)
				}
			} else {
				if err != nil {
					t.Fatalf("PruneExpired: %v", err)
				}
				if _, serr := os.Lstat(svc.archiveDir(residueUID)); !errors.Is(serr, os.ErrNotExist) {
					t.Fatalf("crash residue directory remains: %v", serr)
				}
			}
			// 正常归档不受影响:在途 manifest 原样保留。
			if _, serr := os.Lstat(filepath.Join(svc.archiveDir(liveUID), "manifest.json")); serr != nil {
				t.Fatalf("live archive manifest disturbed by residue reclaim: %v", serr)
			}
		})
	}
}

// TestArchiveSubmitSurvivesManifestlessCrashResidue — 票面主症状的端到端
// 腿:残留目录在场时 Submit(每次先跑 PruneExpired)必须照常受理并完成,
// 残留被顺路清算;修前 Submit 在 PruneExpired 腿即死于 ENOENT,永久阻塞。
func TestArchiveSubmitSurvivesManifestlessCrashResidue(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, "report.txt"), []byte("residue survivor"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("report.txt")
	if err != nil || !present {
		t.Fatalf("Stat report: present=%v err=%v", present, err)
	}
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{},
		SpoolRoot: filepath.Join(t.TempDir(), "spool"),
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })

	const residueUID = "arc-crashresid00000000000000aa"
	if err := os.Mkdir(svc.archiveDir(residueUID), 0o700); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(svc.archiveDir(residueUID), "manifest.json.tmp-8812304"), []byte(`{"version":1}`), 0o600); err != nil {
		t.Fatal(err)
	}

	op, uid, err := svc.Submit(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items:  []ArchiveItem{{Path: "report.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}},
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}})
	if err != nil {
		t.Fatalf("Submit with manifestless crash residue: %v", err)
	}
	if done := waitArchiveOperation(t, runner, op.ID); done.State != operation.StateSucceeded {
		t.Fatalf("archive operation state=%s error=%s, want succeeded", done.State, done.ErrorMessage)
	}
	if _, serr := os.Lstat(svc.archiveDir(residueUID)); !errors.Is(serr, os.ErrNotExist) {
		t.Fatalf("crash residue directory survives submit: %v", serr)
	}
	if _, serr := os.Lstat(svc.archiveDir(uid)); serr != nil {
		t.Fatalf("fresh submission spool directory missing: %v", serr)
	}
}

// TestArchiveSettleRequeuesIncompleteEvidenceToResumeHandler — 证据不完整
// (spool 归档未生成)→ 恢复入口重排续做,handler 恢复腿重建生成并发布。
func TestArchiveSettleRequeuesIncompleteEvidenceToResumeHandler(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootPath, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "source.txt"), []byte("resume me"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("source.txt")
	if err != nil || !present {
		t.Fatalf("Stat source: present=%v err=%v", present, err)
	}
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{},
		SpoolRoot: filepath.Join(t.TempDir(), "spool"),
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })

	// 正常提交后立即把行打断成 interrupted、抹掉生成物,构造「证据不完整」。
	injectSaveReceiptFailure(t)
	op, uid, err := svc.Submit(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items:  []ArchiveItem{{Path: "source.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}},
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeSave, RootID: testRootID, Path: "out/backup.zip"}})
	if err != nil {
		t.Fatalf("Submit save: %v", err)
	}
	waitArchiveState(t, runner, op.ID, operation.StateInterrupted)
	// 抹掉中断窗口的 staging 工件与 spool 归档,逼重排走完整重建腿。
	if err := os.RemoveAll(filepath.Join(rootPath, stagingNamespace, uid)); err != nil {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(svc.archiveDir(uid), "archive")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}
	if err := os.Remove(filepath.Join(svc.archiveDir(uid), "receipt.json")); err != nil && !errors.Is(err, os.ErrNotExist) {
		t.Fatal(err)
	}

	// 注入已被消耗;恢复入口对不完整证据重排,handler 重建+发布。
	if _, err := svc.SettleArchive(context.Background(), "user-1", uid); err != nil {
		t.Fatalf("SettleArchive requeue leg: %v", err)
	}
	done := waitArchiveOperation(t, runner, op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("resumed state=%s error=%s, want succeeded", done.State, done.ErrorMessage)
	}
	published, err := os.ReadFile(filepath.Join(rootPath, "out", "backup.zip"))
	if err != nil {
		t.Fatalf("resumed destination missing: %v", err)
	}
	var result ArchiveResult
	if err := json.Unmarshal(done.Result, &result); err != nil {
		t.Fatal(err)
	}
	digest := sha256.Sum256(published)
	if hex.EncodeToString(digest[:]) != result.SHA256 || int64(len(published)) != result.Size {
		t.Fatalf("resumed publish size=%d sha256=%s, want %d/%s", len(published), hex.EncodeToString(digest[:]), result.Size, result.SHA256)
	}
}

// TestArchiveOperationReceiptWriteRaceConverges — naslo-i3wz 附带钉测
// (来源:本票门禁在高载下间歇红,四段式见提交信息)。Submit 落
// operation.json 与 claim loop 提交后立即派发的 handle 并发写同一文件
// (两处调用都是 652b0d8 引入的 read→O_EXCL 非原子序列):负载下 handler
// 先完成 O_EXCL 时,慢的一侧撞 EEXIST 即被误判 UNCERTAIN → 行被打断成
// interrupted 且无出口。同值(同一 opID,唯一合法并发写者对)必须收敛为
// 成功。测试缝把两个写者确定性反序:第一个到达的扣住,第二个写完再放
// 行——第一个必然走 EEXIST 腿。
func TestArchiveOperationReceiptWriteRaceConverges(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, "source.txt"), []byte("race payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	defer root.Close()
	info, present, err := root.Stat("source.txt")
	if err != nil || !present {
		t.Fatalf("Stat source: present=%v err=%v", present, err)
	}
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{
		Roots: &archiveProbeRoots{path: rootPath}, Authorizer: archiveAllowAuthorizer{},
		SpoolRoot: filepath.Join(t.TempDir(), "spool"),
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	runCtx, cancel := context.WithCancel(context.Background())
	if err := runner.Start(runCtx); err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { runner.Stop(context.Background()); cancel() })

	orig := writeArchiveJSONExclusive
	defer func() { writeArchiveJSONExclusive = orig }()
	var mu sync.Mutex
	arrived := 0
	secondDone := make(chan struct{})
	var secondOnce sync.Once
	hold := make(chan struct{})
	writeArchiveJSONExclusive = func(file string, value any) error {
		if !strings.HasSuffix(filepath.ToSlash(file), "/operation.json") {
			return orig(file, value)
		}
		mu.Lock()
		arrived++
		mine := arrived
		mu.Unlock()
		if mine == 1 {
			<-hold // 让第二个写者先完成,本侧之后必然撞 O_EXCL EEXIST
			return orig(file, value)
		}
		err := orig(file, value)
		secondOnce.Do(func() { close(secondDone) })
		return err
	}

	type racedSubmission struct {
		op  operation.Operation
		err error
	}
	submitDone := make(chan racedSubmission, 1)
	go func() {
		op, _, err := svc.Submit(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
			Items:  []ArchiveItem{{Path: "source.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}},
			Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}})
		submitDone <- racedSubmission{op: op, err: err}
	}()
	select {
	case <-secondDone:
	case <-time.After(5 * time.Second):
		t.Fatal("the two operation.json writers never overlapped")
	}
	close(hold)
	got := <-submitDone
	if got.err != nil {
		t.Fatalf("Submit lost the receipt race: %v", got.err)
	}
	done := waitArchiveOperation(t, runner, got.op.ID)
	if done.State != operation.StateSucceeded {
		t.Fatalf("raced archive state=%s error=%s, want succeeded", done.State, done.ErrorMessage)
	}
}

// newReceiptOnlyArchiveService 构造仅供 writeOperationID 级别测试的
// 服务(spool 在临时目录,无 runner)。
func newReceiptOnlyArchiveService(t *testing.T) *ArchiveService {
	t.Helper()
	svc, err := NewArchiveService(testutil.OpenControlClone(t), ArchiveConfig{
		Roots: &archiveProbeRoots{path: t.TempDir()}, Authorizer: archiveAllowAuthorizer{},
		SpoolRoot: filepath.Join(t.TempDir(), "spool"),
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	return svc
}

// TestArchiveOperationReceiptPublicationInvisibleUntilComplete — naslo-8p6e
// 结构钉测:writeArchiveJSONExclusive 改为唯一暂存名 + renameat2
// (RENAME_NOREPLACE) 原子发布后,「内容已在暂存名 fsync、最终名尚未发布」
// 的中途状态对生产读者必须不可见(修前 O_EXCL 直接建最终名,Submit 与
// claim loop 派发的 handle 两写者在 create 与写内容之间被抢占时,输家
// readOperationID 读到 0 字节收据,被 typed 为 unsafe → 票面两类
// OPERATION_UNCERTAIN 签名)。发布边界缝(renameArchiveJSONExclusive)
// 把第一个写者确定性停在 rename 前:期间最终名必须 ENOENT;第二个写者
// 全程发布成功;被停写者放行后撞 EEXIST 必须同值收敛,无等待无重试。
func TestArchiveOperationReceiptPublicationInvisibleUntilComplete(t *testing.T) {
	svc := newReceiptOnlyArchiveService(t)
	const uid = "arc-pubatomic00000000000000a"
	const opID = "op-pubatomic0000000000000"
	if err := os.MkdirAll(svc.archiveDir(uid), 0o700); err != nil {
		t.Fatal(err)
	}

	orig := renameArchiveJSONExclusive
	var mu sync.Mutex
	renamed := 0
	entered := make(chan struct{})
	var enteredOnce sync.Once
	hold := make(chan struct{})
	renameArchiveJSONExclusive = func(olddirfd int, oldpath string, newdirfd int, newpath string, flags uint) error {
		if !strings.HasSuffix(filepath.ToSlash(newpath), "/operation.json") {
			return orig(olddirfd, oldpath, newdirfd, newpath, flags)
		}
		mu.Lock()
		renamed++
		mine := renamed
		mu.Unlock()
		if mine == 1 {
			enteredOnce.Do(func() { close(entered) })
			<-hold // 第一个写者停在发布边界:内容已 fsync,最终名未发布。
		}
		return orig(olddirfd, oldpath, newdirfd, newpath, flags)
	}
	defer func() { renameArchiveJSONExclusive = orig }()

	held := make(chan error, 1)
	go func() { held <- svc.writeOperationID(uid, opID) }()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("publication never reached its rename boundary")
	}
	// 中途状态:最终名不可见(不是 0 字节 torn 收据),生产读者只见 ENOENT。
	if _, err := os.Lstat(filepath.Join(svc.archiveDir(uid), "operation.json")); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("final name visible before atomic publish: err=%v", err)
	}
	if _, err := svc.readOperationID(uid); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("readOperationID mid-publication: err=%v, want ErrNotExist", err)
	}

	// 第二个写者全程完成发布:首个读腿 ENOENT → 自行发布 → 验证尾。
	if err := svc.writeOperationID(uid, opID); err != nil {
		t.Fatalf("second writer failed while first held at publish boundary: %v", err)
	}
	if observed, err := svc.readOperationID(uid); err != nil || observed != opID {
		t.Fatalf("published receipt observed=%q err=%v", observed, err)
	}

	close(hold)
	if err := <-held; err != nil {
		t.Fatalf("held writer failed to converge after publish EEXIST: %v", err)
	}
	entries, err := os.ReadDir(svc.archiveDir(uid))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "operation.json" {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Fatalf("archive dir entries after converged publication: %v, want [operation.json]", names)
	}
}

// TestArchiveOperationReceiptConcurrentSameValueWritersConverge — naslo-8p6e:
// 并发同值写者对(Submit 腿与 handle 腿的真实形状)经真实发布路径竞争,
// 全部必须收敛成功且最终名恰好一份、内容完整。修前形状下该竞争间歇
// 产出「unsafe receipt」typed 失败(负载窗口),原子发布后结构上不可
// 再现。
func TestArchiveOperationReceiptConcurrentSameValueWritersConverge(t *testing.T) {
	svc := newReceiptOnlyArchiveService(t)
	const uid = "arc-samewriters00000000000aa"
	const opID = "op-samewriters000000000000"
	if err := os.MkdirAll(svc.archiveDir(uid), 0o700); err != nil {
		t.Fatal(err)
	}
	const writers = 8
	start := make(chan struct{})
	errsCh := make(chan error, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			errsCh <- svc.writeOperationID(uid, opID)
		}()
	}
	close(start)
	wg.Wait()
	close(errsCh)
	for err := range errsCh {
		if err != nil {
			t.Fatalf("concurrent same-value receipt writer failed: %v", err)
		}
	}
	observed, err := svc.readOperationID(uid)
	if err != nil || observed != opID {
		t.Fatalf("final receipt observed=%q err=%v", observed, err)
	}
	fi, err := os.Lstat(filepath.Join(svc.archiveDir(uid), "operation.json"))
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm()&0o077 != 0 {
		t.Fatalf("final receipt mode unsafe: err=%v mode=%v", err, fi.Mode())
	}
	entries, err := os.ReadDir(svc.archiveDir(uid))
	if err != nil {
		t.Fatal(err)
	}
	if len(entries) != 1 || entries[0].Name() != "operation.json" {
		names := make([]string, len(entries))
		for i, e := range entries {
			names[i] = e.Name()
		}
		t.Fatalf("archive dir entries after race: %v, want [operation.json]", names)
	}
}

// TestArchiveOperationReceiptRejectsTornForeignFinal — naslo-8p6e 守卫腿:
// 原子发布修复不得以放宽 torn 拒绝为代价。0 字节或残缺 JSON 的最终名
// 在新形状下只可能是外来物(自身发布者不再可能暴露中间态),必须保持
// typed 拒绝,不得 fail-open 当作可收敛。
func TestArchiveOperationReceiptRejectsTornForeignFinal(t *testing.T) {
	for _, tc := range []struct {
		name    string
		content []byte
		note    string
	}{
		{"zero-size", nil, "unsafe archive operation receipt"},
		{"truncated-json", []byte(`{"id":"op-fore`), "malformed archive operation receipt"},
		{"different-operation", []byte(`{"id":"op-foreign00000000000000"}` + "\n"), "archive operation receipt conflicts"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newReceiptOnlyArchiveService(t)
			const uid = "arc-tornforeign0000000000000a"
			const opID = "op-tornforeign00000000000"
			dir := svc.archiveDir(uid)
			if err := os.MkdirAll(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			final := filepath.Join(dir, "operation.json")
			if err := os.WriteFile(final, tc.content, 0o600); err != nil {
				t.Fatal(err)
			}
			err := svc.writeOperationID(uid, opID)
			if err == nil {
				t.Fatal("writeOperationID accepted a torn foreign final name")
			}
			if !strings.Contains(err.Error(), tc.note) {
				t.Fatalf("rejection note=%q, want contains %q", err.Error(), tc.note)
			}
			b, rerr := os.ReadFile(final)
			if rerr != nil || !bytes.Equal(b, tc.content) {
				t.Fatalf("foreign final name mutated: err=%v content=%q", rerr, b)
			}
		})
	}
}

// ---- naslo-cnth:writeManifest 原子发布与并发同值 Submit 收敛 ----

// archiveReplayParkAuthorizer 把首个 Authorize 调用确定性泊住(naslo-cnth
// 测试缝):并发重放 Submit 先出发泊在其 authorize 段——该点位于
// existingSubmission/PruneExpired/s.mu 之前(且已越过 Submit 开头对 s.mu
// 的瞬时读取),不会被窗口内持 s.mu 的首写者卡死,从而能以受控顺序与
// 首写者的 manifest 发布窗口交错。
type archiveReplayParkAuthorizer struct {
	inner   Authorizer
	parked  atomic.Bool
	started chan struct{}
	hold    chan struct{}
}

func (a *archiveReplayParkAuthorizer) Authorize(ctx context.Context, principal, action, rootID, path string) error {
	if a.parked.CompareAndSwap(false, true) {
		close(a.started)
		<-a.hold
	}
	return a.inner.Authorize(ctx, principal, action, rootID, path)
}

func (a *archiveReplayParkAuthorizer) AuthorizeRoot(ctx context.Context, principal, action, rootID string) error {
	return a.inner.AuthorizeRoot(ctx, principal, action, rootID)
}

// newArchiveSubmitFixture 构造可跑真实 Submit 的归档服务(单文件源树;
// runner 已注册未启动——操作停在 queued,无 handle 派发,测试只关心
// Submit 落盘段;Runner.wakeNow 对未启动 runner 是非阻塞空操作)。
func newArchiveSubmitFixture(t *testing.T, authorizer Authorizer) (*ArchiveService, ArchiveRequest) {
	t.Helper()
	rootPath := t.TempDir()
	if err := os.WriteFile(filepath.Join(rootPath, "source.txt"), []byte("converge payload"), 0o600); err != nil {
		t.Fatal(err)
	}
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = root.Close() })
	info, present, err := root.Stat("source.txt")
	if err != nil || !present {
		t.Fatalf("Stat source: present=%v err=%v", present, err)
	}
	db := testutil.OpenControlClone(t)
	// archiveMapRoots 是无状态 root 解析替身:archiveProbeRoots 的 calls
	// 计数器非并发安全,而本 fixture 的并发 Submit 会同时进入 freeze 的
	// root 解析(生产解析器无共享可变状态,计数器只是旧替身的观察钩)。
	svc, err := NewArchiveService(db, ArchiveConfig{
		Roots: archiveMapRoots{testRootID: rootPath}, Authorizer: authorizer,
		SpoolRoot: filepath.Join(t.TempDir(), "spool"),
	})
	if err != nil {
		t.Fatalf("NewArchiveService: %v", err)
	}
	runner := operation.NewRunner(db, nil)
	if err := svc.RegisterKinds(runner); err != nil {
		t.Fatal(err)
	}
	req := ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items:  []ArchiveItem{{Path: "source.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}},
		Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload}, IdempotencyKey: "cnth-manifest-key"}
	return svc, req
}

// cloneArchiveRequest 深拷贝请求(Items 切片背衬数组不共享):Submit 会经
// validateArchiveRequest 原地规范化 items 路径,并发 Submit 共享同一切片
// 是测试制造的数据竞争(生产中每个请求各自解码,不存在共享背衬数组)。
func cloneArchiveRequest(req ArchiveRequest) ArchiveRequest {
	clone := req
	clone.Items = append([]ArchiveItem(nil), req.Items...)
	return clone
}

// TestArchiveManifestPublicationInvisibleUntilComplete — naslo-cnth 结构钉测:
// writeManifest 的 manifest.json 与收据同款「唯一暂存名 + renameat2
// (RENAME_NOREPLACE) 原子发布」后,「内容已在暂存名 fsync、最终名尚未发布」
// 的中途状态对生产无锁读者必须不可见。修前 O_EXCL 直建最终名再写内容,
// 并发同值 idempotency 重放的 existingSubmission 读腿在窗口内读到 0 字节
// manifest,被 typed 为 OPERATION_UNCERTAIN 而非收敛(修前红实录见提交信息)。
// 发布边界缝(renameArchiveJSONExclusive)把首写者确定性停在 rename 前:
// 期间最终名必须 ENOENT;重放经 authorize 泊缝在窗口内越过读腿(ENOENT
// 视为缺席照常前进),其 PruneExpired 清点腿的持锁 manifest 读在 s.mu 上
// 等待首写者发布完成;双 Submit 收敛同一 op、恰一份完整 manifest。
func TestArchiveManifestPublicationInvisibleUntilComplete(t *testing.T) {
	park := &archiveReplayParkAuthorizer{inner: archiveAllowAuthorizer{},
		started: make(chan struct{}), hold: make(chan struct{})}
	svc, req := newArchiveSubmitFixture(t, park)

	type submission struct {
		op  operation.Operation
		uid string
		err error
	}
	// 重放 B 先出发,泊在 Submit 的 authorize 段(已越过开头对 s.mu 的瞬时
	// 读取,existingSubmission/PruneExpired/s.mu 均在其后)。
	replayDone := make(chan submission, 1)
	go func() {
		op, uid, err := svc.Submit(context.Background(), cloneArchiveRequest(req))
		replayDone <- submission{op: op, uid: uid, err: err}
	}()
	select {
	case <-park.started:
	case <-time.After(5 * time.Second):
		t.Fatal("replay never reached its pre-read park point")
	}

	// 首写者 A 出发,泊在 manifest 发布边界(内容已在暂存名 fsync,最终名
	// 尚未 rename)。
	orig := renameArchiveJSONExclusive
	entered := make(chan struct{})
	holdWriter := make(chan struct{})
	var enteredOnce sync.Once
	renameArchiveJSONExclusive = func(olddirfd int, oldpath string, newdirfd int, newpath string, flags uint) error {
		if strings.HasSuffix(filepath.ToSlash(newpath), "/manifest.json") {
			enteredOnce.Do(func() { close(entered) })
			<-holdWriter
		}
		return orig(olddirfd, oldpath, newdirfd, newpath, flags)
	}
	defer func() { renameArchiveJSONExclusive = orig }()
	firstDone := make(chan submission, 1)
	go func() {
		op, uid, err := svc.Submit(context.Background(), cloneArchiveRequest(req))
		firstDone <- submission{op: op, uid: uid, err: err}
	}()
	select {
	case <-entered:
	case <-time.After(5 * time.Second):
		t.Fatal("manifest publication never reached its rename boundary")
	}

	// 中途状态:最终名不可见(不是 0 字节 torn manifest),生产读者只见 ENOENT。
	entries, err := os.ReadDir(svc.spoolRoot)
	if err != nil || len(entries) != 1 {
		t.Fatalf("spool entries: err=%v n=%d, want the in-flight archive dir", err, len(entries))
	}
	manifestPath := filepath.Join(svc.archiveDir(entries[0].Name()), "manifest.json")
	if _, err := os.Lstat(manifestPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("manifest final name visible before atomic publish: err=%v", err)
	}
	if _, err := readArchiveManifest(manifestPath); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("readArchiveManifest mid-publication: err=%v, want ErrNotExist", err)
	}

	// 放行重放:其 existingSubmission 读腿在窗口内只见 ENOENT(视为缺席
	// 前进),PruneExpired 清点腿的持锁 manifest 读在 s.mu 上等待首写者
	// 发布完成后照常清点;再放行首写者,双 Submit 收敛同一 op。
	close(park.hold)
	close(holdWriter)

	var first, replay submission
	select {
	case first = <-firstDone:
	case <-time.After(5 * time.Second):
		t.Fatal("first Submit never finished after release")
	}
	select {
	case replay = <-replayDone:
	case <-time.After(5 * time.Second):
		t.Fatal("replay Submit never converged")
	}
	if first.err != nil {
		t.Fatalf("first Submit failed: %v", first.err)
	}
	if replay.err != nil {
		t.Fatalf("concurrent duplicate idempotency replay failed instead of converging: %v", replay.err)
	}
	if replay.op.ID != first.op.ID || replay.uid != first.uid {
		t.Fatalf("replay op=%s uid=%s, want op=%s uid=%s", replay.op.ID, replay.uid, first.op.ID, first.uid)
	}
	dirEntries, err := os.ReadDir(svc.archiveDir(first.uid))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(dirEntries))
	for i, e := range dirEntries {
		names[i] = e.Name()
	}
	if len(names) != 2 || names[0] != "manifest.json" || names[1] != "operation.json" {
		t.Fatalf("archive dir entries after convergence: %v, want [manifest.json operation.json]", names)
	}
	observed, err := readArchiveManifest(manifestPath)
	if err != nil || observed.UID != first.uid {
		t.Fatalf("converged manifest: err=%v uid=%q, want %q", err, observed.UID, first.uid)
	}
}

// TestArchiveConcurrentDuplicateIdempotencySubmitsConverge — naslo-cnth:
// 同一 idempotency 键的并发同值 Submit 全体必须收敛——同一 operation、
// 同一 uid,恰一份完整 manifest,spool 无暂存名残留。收敛链:existingSubmission
// 读腿(窗口内 ENOENT 视为缺席)→ s.mu 闸后 writeManifest 收敛判定 →
// operation store 事务内幂等查找 → writeOperationID 同值收敛。
func TestArchiveConcurrentDuplicateIdempotencySubmitsConverge(t *testing.T) {
	svc, req := newArchiveSubmitFixture(t, archiveAllowAuthorizer{})
	const writers = 8
	type submission struct {
		op  operation.Operation
		uid string
		err error
	}
	start := make(chan struct{})
	results := make(chan submission, writers)
	var wg sync.WaitGroup
	for i := 0; i < writers; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			op, uid, err := svc.Submit(context.Background(), cloneArchiveRequest(req))
			results <- submission{op: op, uid: uid, err: err}
		}()
	}
	close(start)
	wg.Wait()
	close(results)
	first := submission{op: operation.Operation{ID: ""}}
	n := 0
	for got := range results {
		n++
		if got.err != nil {
			t.Fatalf("concurrent same-value Submit %d failed: %v", n, got.err)
		}
		if first.op.ID == "" {
			first = got
			continue
		}
		if got.op.ID != first.op.ID || got.uid != first.uid {
			t.Fatalf("concurrent same-value Submit %d diverged: op=%s uid=%s, want op=%s uid=%s", n, got.op.ID, got.uid, first.op.ID, first.uid)
		}
	}
	if n != writers {
		t.Fatalf("collected %d submissions, want %d", n, writers)
	}
	spoolEntries, err := os.ReadDir(svc.spoolRoot)
	if err != nil || len(spoolEntries) != 1 {
		t.Fatalf("spool entries: err=%v n=%d, want exactly one archive dir", err, len(spoolEntries))
	}
	dirEntries, err := os.ReadDir(svc.archiveDir(first.uid))
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, len(dirEntries))
	for i, e := range dirEntries {
		names[i] = e.Name()
	}
	if len(names) != 2 || names[0] != "manifest.json" || names[1] != "operation.json" {
		t.Fatalf("archive dir entries after race: %v, want [manifest.json operation.json]", names)
	}
	observed, err := readArchiveManifest(filepath.Join(svc.archiveDir(first.uid), "manifest.json"))
	if err != nil || observed.UID != first.uid {
		t.Fatalf("converged manifest: err=%v uid=%q, want %q", err, observed.UID, first.uid)
	}
}

// TestArchiveManifestPublishCollisionConverges — naslo-cnth:writeManifest
// 发布撞 EEXIST 的同值收敛判定(与收据同族契约):重读最终 manifest——同值
// 收敛为既有结果(nil);异值 typed CodeIdempotencyKeyReused;不可读
// typed CodeOperationUncertain。永不裸返、永不覆盖既有最终名。
func TestArchiveManifestPublishCollisionConverges(t *testing.T) {
	const uid = "arc-manifestcollide0000000000a"
	baseManifest := func(hash string) archiveManifest {
		return archiveManifest{Version: 1, UID: uid, Principal: "user-1", RootID: testRootID,
			Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload},
			RequestHash: hash, CreatedAt: time.Now().UTC(), ReserveBytes: 1 << 20, InputBytes: 16,
			Members: []archiveMember{{Path: "source.txt", Name: "source.txt"}}}
	}
	for _, tc := range []struct {
		name string
		seed func(t *testing.T, file string, m archiveManifest)
		want errs.Code // 空 = 同值收敛(nil)
		note string
	}{
		{"same-value-converges", func(t *testing.T, file string, m archiveManifest) {}, "", ""},
		{"different-hash-typed-reused", func(t *testing.T, file string, m archiveManifest) {
			foreign := baseManifest("ab" + strings.Repeat("0", 62))
			foreign.UID = uid
			if err := os.WriteFile(file, mustJSON(t, foreign), 0o600); err != nil {
				t.Fatal(err)
			}
		}, errs.CodeIdempotencyKeyReused, "bound to different frozen inputs"},
		{"torn-final-typed-uncertain", func(t *testing.T, file string, m archiveManifest) {
			if err := os.WriteFile(file, []byte(`{"version":1,"uid":"arc-`), 0o600); err != nil {
				t.Fatal(err)
			}
		}, errs.CodeOperationUncertain, "exists incompletely; observation is required"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc := newReceiptOnlyArchiveService(t)
			orig := writeArchiveJSONExclusive
			var planted []byte
			writeArchiveJSONExclusive = func(file string, value any) error {
				if !strings.HasSuffix(filepath.ToSlash(file), "/manifest.json") {
					return orig(file, value)
				}
				if tc.name == "same-value-converges" {
					if err := orig(file, value); err != nil {
						return err
					}
				} else {
					tc.seed(t, file, value.(archiveManifest))
				}
				var rerr error
				planted, rerr = os.ReadFile(file)
				if rerr != nil {
					t.Fatal(rerr)
				}
				return os.ErrExist // 对端已撞占最终名,本腿 rename 撞 EEXIST
			}
			defer func() { writeArchiveJSONExclusive = orig }()
			m := baseManifest("cd" + strings.Repeat("0", 62))
			err := svc.writeManifest(uid, m)
			if tc.want == "" {
				if err != nil {
					t.Fatalf("same-value publish collision must converge, got: %v", err)
				}
			} else if !errs.Is(err, tc.want) {
				t.Fatalf("collision result=%v, want code %v", err, tc.want)
			} else if !strings.Contains(err.Error(), tc.note) {
				t.Fatalf("collision note=%q, want contains %q", err.Error(), tc.note)
			}
			after, rerr := os.ReadFile(filepath.Join(svc.archiveDir(uid), "manifest.json"))
			if rerr != nil || !bytes.Equal(after, planted) {
				t.Fatalf("collided final name mutated: err=%v planted=%q after=%q", rerr, planted, after)
			}
			if tc.want == "" {
				observed, derr := readArchiveManifest(filepath.Join(svc.archiveDir(uid), "manifest.json"))
				if derr != nil || observed.UID != uid {
					t.Fatalf("converged final manifest: err=%v uid=%q, want %q", derr, observed.UID, uid)
				}
			}
		})
	}
}

// TestArchiveManifestRejectsTornForeignFinal — naslo-cnth 守卫腿:原子发布
// 修复不得以放宽 torn 拒绝为代价。0 字节/残缺 JSON/异值 requestHash 的既有
// manifest.json 在新形状下只可能是外来物(自身发布者不再可能暴露中间态),
// 必须保持 typed 拒绝(UNCERTAIN / IDEMPOTENCY_KEY_REUSED),不得 fail-open
// 当作可收敛,也不得覆盖既有内容。
func TestArchiveManifestRejectsTornForeignFinal(t *testing.T) {
	for _, tc := range []struct {
		name string
		key  string
		seed func(t *testing.T, dir string)
		want errs.Code
		note string
	}{
		{"zero-size", "torn-zero", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "manifest.json"), nil, 0o600); err != nil {
				t.Fatal(err)
			}
		}, errs.CodeOperationUncertain, "prior archive submission has incomplete evidence"},
		{"truncated-json", "torn-trunc", func(t *testing.T, dir string) {
			if err := os.WriteFile(filepath.Join(dir, "manifest.json"), []byte(`{"version":1,"uid":"arc-`), 0o600); err != nil {
				t.Fatal(err)
			}
		}, errs.CodeOperationUncertain, "prior archive submission has incomplete evidence"},
		{"different-request-hash", "foreign-hash", func(t *testing.T, dir string) {
			m := archiveManifest{Version: 1, UID: "arc-tornforeign0000000000000a", Principal: "user-1",
				RootID: testRootID, Format: ArchiveFormatZip, Output: ArchiveOutput{Mode: ArchiveModeDownload},
				RequestHash: "ef" + strings.Repeat("0", 62), CreatedAt: time.Now().UTC(),
				ReserveBytes: 1 << 20, InputBytes: 16,
				Members: []archiveMember{{Path: "other.txt", Name: "other.txt"}}}
			if err := os.WriteFile(filepath.Join(dir, "manifest.json"), mustJSON(t, m), 0o600); err != nil {
				t.Fatal(err)
			}
		}, errs.CodeIdempotencyKeyReused, "already used for a different request"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			svc, req := newArchiveSubmitFixture(t, archiveAllowAuthorizer{})
			req.IdempotencyKey = tc.key
			keyDigest := sha256.Sum256([]byte(req.Principal + "\x00" + req.IdempotencyKey))
			uid := "arc-" + hex.EncodeToString(keyDigest[:16])
			dir := svc.archiveDir(uid)
			if err := os.Mkdir(dir, 0o700); err != nil {
				t.Fatal(err)
			}
			tc.seed(t, dir)
			before, rerr := os.ReadFile(filepath.Join(dir, "manifest.json"))
			if rerr != nil {
				t.Fatal(rerr)
			}
			_, _, err := svc.Submit(context.Background(), req)
			if err == nil {
				t.Fatal("Submit accepted a torn foreign manifest final name")
			}
			if !errs.Is(err, tc.want) {
				t.Fatalf("rejection=%v, want code %v", err, tc.want)
			}
			if !strings.Contains(err.Error(), tc.note) {
				t.Fatalf("rejection note=%q, want contains %q", err.Error(), tc.note)
			}
			after, rerr := os.ReadFile(filepath.Join(dir, "manifest.json"))
			if rerr != nil || !bytes.Equal(before, after) {
				t.Fatalf("foreign manifest mutated: err=%v before=%q after=%q", rerr, before, after)
			}
		})
	}
}
