//go:build linux

package files

// quota_gate_test.go — 写面配额闸接线钉测(naslo-6d0 范围 6 的写面半边;
// 闸装载/归因/台账读回的装配半边在 cmd/nasd,域半边在 storage/quota_test.go):
//   - 上传 Create 受理腿(naslo-8sys):staging 与目标同盘,超限主体循环
//     建会话可在 Commit 闸之前填满目标盘——Create 即按声明 TotalSize 过闸,
//     拒绝零效应;放行会话照常建行,Commit 保留终闸再判一次;
//   - 上传 Commit:闸拒绝先于任何命名空间效果(目标缺席、staging 保留、
//     会话保持 ACTIVE),闸输入逐字(目标绝对路径/主体/声明量 =
//     TotalSize);提交成功后写后观察缝以同一目标触发;
//   - 归档解压:预检(零树效果)之后拒绝,视图零效果;请求量 = 声明
//     总解压字节;
//   - 批受理:拒绝先于任何持久化(证据行零落);move 输入携带 SrcAbs
//     与源尺寸(同 scope 零增长的判定在装配适配器);delete 批不装闸
//     (删除侧不增长 scope,入口盘点裁决)。
//
// 闸的 nil 直通腿由全套既有写面测试背书(它们都跑在未装配闸的缺省上)。

import (
	"context"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/operation"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// stubQuotaGate 记录闸输入并按 evalErr 拒绝(测试替身;放行是看得见的
// 选择,不是缺省行为——allowAllAuthorizer 同款纪律)。allowFirst>0 时
// 前 allowFirst 次评估放行、其后才拒绝:受 staging/Commit 两段闸的写面
// (上传 Create 受理 + Commit 终闸)需要"受理过、发布拒"的形态。
type stubQuotaGate struct {
	evalErr    error
	allowFirst int
	seen       []QuotaWrite
	recorded   []QuotaWrite
}

func (g *stubQuotaGate) EvaluateWrite(_ context.Context, w QuotaWrite) error {
	g.seen = append(g.seen, w)
	if len(g.seen) <= g.allowFirst {
		return nil
	}
	return g.evalErr
}

func (g *stubQuotaGate) RecordWriteUsage(_ context.Context, w QuotaWrite) {
	g.recorded = append(g.recorded, w)
}

// withQuotaGate 装配替身闸并在测试收尾拆线(包级缝,save/restore)。
func withQuotaGate(t *testing.T, g QuotaGate) {
	t.Helper()
	prev := quotaGate
	quotaGate = g
	t.Cleanup(func() { quotaGate = prev })
}

func quotaRefusal() error {
	return errs.E(errs.CodeObservationStale,
		"quota-gate-test: usage evidence is stale; refusing the write")
}

// TestUploadCreateGateRefusalBooksNothing 钉受理腿闸(naslo-8sys):staging
// 与目标同盘(会话根钉扎),chunk 先落 staging 的字节在 Commit 之前就已
// 占用目标 Storage 的磁盘——超限主体循环建会话可把整盘 staging 写满,
// 唯闸在 Commit 的旧形状拦不住任何已落盘字节。Create 即按声明 TotalSize
// 过闸:typed 拒绝(装配层透传 STORAGE_QUOTA_EXCEEDED 507)零效应——
// 无会话行(后续操作一律 NOT_FOUND)、无预留、无 staging 目录,磁盘上
// 一个字节都不落。
func TestUploadCreateGateRefusalBooksNothing(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	gate := &stubQuotaGate{evalErr: quotaExceededRefusal()}
	withQuotaGate(t, gate)

	// 声明量远超小限额 scope 的会话:Create 即拒,先于任何 staging 字节。
	declared := int64(1 << 30)
	_, err := f.svc.Create(ctx, CreateUploadRequest{
		Principal: "alice", RootID: testRootID, Path: "docs/huge.bin",
		TotalSize: declared, Digest: sha256hexBytes([]byte("declared-content")),
	})
	if !errs.Is(err, errs.Code("STORAGE_QUOTA_EXCEEDED")) {
		t.Fatalf("create under exceeded quota: want STORAGE_QUOTA_EXCEEDED, got %v", err)
	}
	// 零效应:会话行不落,staging 根下无任何会话目录。
	var sessions int
	if err := f.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM upload_sessions`).Scan(&sessions)
	}); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessions != 0 {
		t.Fatalf("refused create booked %d session rows, want 0", sessions)
	}
	// 零效应的强形:staging 根是首个 chunk 才惰性创建的——受理被拒时它
	// 根本不存在;存在也必须为空。
	if entries, err := os.ReadDir(f.staging); err == nil && len(entries) != 0 {
		t.Fatalf("refused create left staging material: entries=%d", len(entries))
	} else if err != nil && !os.IsNotExist(err) {
		t.Fatalf("stat staging root: %v", err)
	}
	// 闸输入逐字:目标宿主绝对路径、主体、声明量 = TotalSize、无源轴。
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1", len(gate.seen))
	}
	w := gate.seen[0]
	if w.DestAbs != f.targetPath("docs/huge.bin") || w.Principal != "alice" ||
		w.RequestedBytes != declared || w.SrcAbs != "" {
		t.Fatalf("gate input = %+v, want dest %s principal alice bytes %d",
			w, f.targetPath("docs/huge.bin"), declared)
	}
	if len(gate.recorded) != 0 {
		t.Fatalf("post-write observation recorded on a refused create: %+v", gate.recorded)
	}
}

// TestUploadCreateGatePassesAndCommitsRecheck 钉两段闸共存(naslo-8sys):
// 受理腿放行的会话照常建行,Commit 保留终闸(发布前最后的纯判定,同输入
// 再判一次——受理与发布之间用量/证据可能已移动,终闸不因受理过而豁免)。
func TestUploadCreateGatePassesAndCommitsRecheck(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	gate := &stubQuotaGate{}
	withQuotaGate(t, gate)

	content := []byte("accepted-then-published")
	u := f.create(t, "alice", "docs/ok.bin", content)
	if u.State != UploadStatePending {
		t.Fatalf("created session state = %s, want PENDING", u.State)
	}
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations after create, want 1", len(gate.seen))
	}
	f.sendChunk(t, "alice", u.UID, 0, content)
	r := f.get(t, "alice", u.UID)
	res, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r.Revision})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if res.State != UploadStateCommitted {
		t.Fatalf("commit result = %+v", res)
	}
	// 两段评估,同一目标/主体/声明量:受理腿 + 终闸腿。
	if len(gate.seen) != 2 {
		t.Fatalf("gate saw %d evaluations after commit, want 2", len(gate.seen))
	}
	for i, w := range gate.seen {
		if w.DestAbs != f.targetPath("docs/ok.bin") || w.Principal != "alice" ||
			w.RequestedBytes != int64(len(content)) || w.SrcAbs != "" {
			t.Fatalf("gate input #%d = %+v", i, w)
		}
	}
}

func TestUploadCommitGateRefusalPrecedesEffects(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	// 受理腿(第一次评估)放行,终闸腿(第二次评估)拒绝:naslo-8sys 起
	// Create 也过闸,全程拒绝的替身会在受理处就拦下。
	gate := &stubQuotaGate{evalErr: quotaRefusal(), allowFirst: 1}
	withQuotaGate(t, gate)

	content := []byte("0123456789abcdef")
	u := f.create(t, "alice", "docs/blob.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, content)
	r := f.get(t, "alice", u.UID)

	_, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r.Revision})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("commit under refused gate: want OBSERVATION_STALE, got %v", err)
	}
	// 零命名空间效果:目标缺席;staging 保留(会话 ACTIVE,可续)。
	if _, err := os.Lstat(f.targetPath("docs/blob.bin")); !os.IsNotExist(err) {
		t.Fatalf("target exists after refused commit: %v", err)
	}
	if _, err := os.Lstat(f.stagingFile(u.UID)); err != nil {
		t.Fatalf("staging material must survive a refused commit: %v", err)
	}
	if s := f.get(t, "alice", u.UID); s.State != UploadStateActive {
		t.Fatalf("session state after refused commit = %s, want ACTIVE", s.State)
	}
	// 两段评估(受理放行 + 终闸拒绝),输入逐字同形:目标绝对路径、主体、
	// 声明量 = TotalSize、无源轴。
	if len(gate.seen) != 2 {
		t.Fatalf("gate saw %d evaluations, want 2 (create + commit)", len(gate.seen))
	}
	for i, w := range gate.seen {
		if w.DestAbs != f.targetPath("docs/blob.bin") || w.Principal != "alice" ||
			w.RequestedBytes != int64(len(content)) || w.SrcAbs != "" {
			t.Fatalf("gate input #%d = %+v, want dest %s principal alice bytes %d",
				i, w, f.targetPath("docs/blob.bin"), len(content))
		}
	}
	if len(gate.recorded) != 0 {
		t.Fatalf("post-write observation recorded on a refused commit: %+v", gate.recorded)
	}
}

func TestUploadCommitRecordsUsageAfterPublish(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	gate := &stubQuotaGate{}
	withQuotaGate(t, gate)

	content := []byte("published-bytes")
	u := f.create(t, "alice", "out/published.bin", content)
	f.sendChunk(t, "alice", u.UID, 0, content)
	r := f.get(t, "alice", u.UID)
	res, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r.Revision})
	if err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if res.State != UploadStateCommitted {
		t.Fatalf("commit result = %+v", res)
	}
	if len(gate.recorded) != 1 || gate.recorded[0].DestAbs != f.targetPath("out/published.bin") {
		t.Fatalf("post-write observation = %+v, want one record at the published target", gate.recorded)
	}
}

func TestExtractGateRefusalHasZeroTreeEffect(t *testing.T) {
	svc, root, _ := newExtractFixture(t)
	gate := &stubQuotaGate{evalErr: quotaRefusal()}
	withQuotaGate(t, gate)

	extractWriteZip(t, root, "arch.zip", []extractMember{
		{name: "one.txt", content: "11111", mode: 0o600},
		{name: "two.txt", content: "222", mode: 0o600},
	})
	if err := os.Mkdir(filepath.Join(root, "dest"), 0o700); err != nil {
		t.Fatal(err)
	}
	before := extractSnapshot(t, root)

	res, err := svc.Extract(context.Background(), ExtractRequest{
		Principal: "alice", RootID: testRootID, DestRootID: testRootID, ArchiveRel: "arch.zip", DestDirRel: "dest",
	})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("extract under refused gate: want OBSERVATION_STALE, got %v", err)
	}
	if res.State != "" {
		t.Fatalf("refused extraction returned a result state %q", res.State)
	}
	extractAssertZeroEffect(t, root, before)
	// 请求量 = 声明总解压字节(5+3),目标 = 授权目录的宿主绝对路径。
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1", len(gate.seen))
	}
	w := gate.seen[0]
	if w.RequestedBytes != 8 || w.DestAbs != filepath.Join(root, "dest") || w.Principal != "alice" {
		t.Fatalf("gate input = %+v, want bytes 8 at %s", w, filepath.Join(root, "dest"))
	}
	if len(gate.recorded) != 0 {
		t.Fatalf("post-write observation recorded on a refused extraction: %+v", gate.recorded)
	}
}

func TestExtractRecordsUsageAfterLanding(t *testing.T) {
	svc, root, _ := newExtractFixture(t)
	gate := &stubQuotaGate{}
	withQuotaGate(t, gate)

	extractWriteZip(t, root, "arch.zip", []extractMember{
		{name: "one.txt", content: "11111", mode: 0o600},
	})
	if err := os.Mkdir(filepath.Join(root, "dest"), 0o700); err != nil {
		t.Fatal(err)
	}
	res, err := svc.Extract(context.Background(), ExtractRequest{
		Principal: "alice", RootID: testRootID, DestRootID: testRootID, ArchiveRel: "arch.zip", DestDirRel: "dest",
	})
	if err != nil {
		t.Fatalf("Extract: %v", err)
	}
	if res.State != ExtractSucceeded || res.Done != 1 {
		t.Fatalf("extract result = %+v", res)
	}
	if len(gate.recorded) != 1 || gate.recorded[0].DestAbs != filepath.Join(root, "dest") {
		t.Fatalf("post-write observation = %+v, want one record at the destination", gate.recorded)
	}
}

func TestSubmitGateRefusalBooksNothing(t *testing.T) {
	svc, _, f := acceptFixture(t)
	ctx := context.Background()
	gate := &stubQuotaGate{evalErr: quotaRefusal()}
	withQuotaGate(t, gate)

	f.writeRel(t, "in/a.bin", "alpha")

	_, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "in/a.bin", Dst: "out/a.bin"}},
	})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("submit under refused gate: want OBSERVATION_STALE, got %v", err)
	}
	// 零持久化:证据行与 operation 都不落(受理闸先于 InsertItems 与
	// runner 提交)。
	var rows, ops int
	if err := svc.sqliteDB().Read(ctx, func(q sqlite.Querier) error {
		if err := q.QueryRowContext(ctx, `SELECT count(*) FROM file_op_items`).Scan(&rows); err != nil {
			return err
		}
		return q.QueryRowContext(ctx, `SELECT count(*) FROM operations`).Scan(&ops)
	}); err != nil {
		t.Fatalf("count rows: %v", err)
	}
	if rows != 0 || ops != 0 {
		t.Fatalf("refused submission booked %d evidence rows / %d operations, want 0/0", rows, ops)
	}
	// 闸输入逐字:目标与来源的宿主绝对路径、主体、源尺寸。
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1", len(gate.seen))
	}
	w := gate.seen[0]
	if w.DestAbs != filepath.Join(f.root, "out", "a.bin") ||
		w.SrcAbs != filepath.Join(f.root, "in", "a.bin") ||
		w.Principal != "alice" || w.RequestedBytes != int64(len("alpha")) {
		t.Fatalf("gate input = %+v", w)
	}
}

func TestSubmitMoveCarriesSrcForScopeDelta(t *testing.T) {
	svc, _, f := acceptFixture(t)
	gate := &stubQuotaGate{}
	withQuotaGate(t, gate)

	f.writeRel(t, "work/m.bin", "gamma")
	f.mkdirRel(t, "moved")
	if _, err := svc.Submit(context.Background(), BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindMove, Principal: "alice",
		Items: []Item{{Src: "work/m.bin", Dst: "moved/m.bin"}},
	}); err != nil {
		t.Fatalf("submit move: %v", err)
	}
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1", len(gate.seen))
	}
	w := gate.seen[0]
	// move 的请求量 = 源尺寸,SrcAbs 供适配器判同 scope 零增长。
	if w.SrcAbs != filepath.Join(f.root, "work", "m.bin") ||
		w.RequestedBytes != int64(len("gamma")) {
		t.Fatalf("move gate input = %+v", w)
	}
}

// TestSubmitDeleteBatchSkipsGate 钉入口盘点裁决:delete 是删除侧——
// 不增长任何 scope,不装载闸。
func TestSubmitDeleteBatchSkipsGate(t *testing.T) {
	svc, _, f := acceptFixture(t)
	gate := &stubQuotaGate{}
	withQuotaGate(t, gate)

	f.writeRel(t, "gone/a.bin", "alpha")
	if _, err := svc.Submit(context.Background(), BatchRequest{
		RootID: testRootID, Kind: KindDelete, Principal: "alice",
		Items: []Item{{Src: "gone/a.bin"}},
	}); err != nil {
		t.Fatalf("submit delete: %v", err)
	}
	if len(gate.seen) != 0 {
		t.Fatalf("delete batch loaded the gate: %+v", gate.seen)
	}
}

// quotaExceededRefusal 复刻 storage 域闸的 typed 超限拒绝形状(files 不
// import storage,archtest 规则 (a);码值逐字对齐 storage.CodeStorageQuotaExceeded)。
func quotaExceededRefusal() error {
	return errs.E(errs.Code("STORAGE_QUOTA_EXCEEDED"),
		"quota-gate-test: storage quota exceeded; refusing the write")
}

// submitSaveArchive 提交一个 output.mode=save 归档并等待结算(naslo-e0p4
// 写面闸钉测腿;形状沿 TestArchiveSavePublishesNoOverwriteAndEmitsFilesChanged)。
func submitSaveArchive(t *testing.T, rootPath string) (*ArchiveService, *operation.Runner, operation.Operation, string) {
	t.Helper()
	root, err := OpenRoot(rootPath)
	if err != nil {
		t.Fatalf("OpenRoot: %v", err)
	}
	defer func() { _ = root.Close() }()
	info, present, err := root.Stat("source.txt")
	if err != nil || !present {
		t.Fatalf("Stat source: present=%v err=%v", present, err)
	}
	db := testutil.OpenControlClone(t)
	svc, err := NewArchiveService(db, ArchiveConfig{Roots: &archiveProbeRoots{path: rootPath},
		Authorizer: archiveAllowAuthorizer{}, SpoolRoot: filepath.Join(t.TempDir(), "spool")})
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
	op, uid, err := svc.Submit(context.Background(), ArchiveRequest{Principal: "user-1", RootID: testRootID,
		Items:  []ArchiveItem{{Path: "source.txt", Dev: info.Identity.Dev, Ino: info.Identity.Ino}},
		Format: ArchiveFormatTarGz,
		Output: ArchiveOutput{Mode: ArchiveModeSave, RootID: testRootID, Path: "out/backup.tar.gz"}})
	if err != nil {
		t.Fatalf("Submit save: %v", err)
	}
	return svc, runner, op, uid
}

// TestArchiveSavePublishPassesQuotaGateAndRecordsUsage 钉归档 save 写面
// (naslo-e0p4):publishSaved 首次发布腿必须过闸——进入 staging 拷贝前,
// 输入逐字(目标绑定路径/主体/声明量 = 生成结果尺寸,无源轴);发布
// 核实后落台账一次;已发布目标的核实 ACK 重放(恢复腿)不重判、不重记。
func TestArchiveSavePublishPassesQuotaGateAndRecordsUsage(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootPath, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "source.txt"), []byte("save this archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	gate := &stubQuotaGate{}
	withQuotaGate(t, gate)

	svc, runner, op, uid := submitSaveArchive(t, rootPath)
	completed := waitArchiveOperation(t, runner, op.ID)
	if completed.State != operation.StateSucceeded {
		t.Fatalf("save operation state=%s error=%s", completed.State, completed.ErrorMessage)
	}
	var result ArchiveResult
	if err := json.Unmarshal(completed.Result, &result); err != nil {
		t.Fatal(err)
	}
	if result.Size <= 0 {
		t.Fatalf("archive result = %+v", result)
	}
	// 闸输入逐字:目标绑定绝对路径、主体、声明量 = 生成结果尺寸。
	if len(gate.seen) != 1 {
		t.Fatalf("gate saw %d evaluations, want 1", len(gate.seen))
	}
	w := gate.seen[0]
	if w.DestAbs != filepath.Join(rootPath, "out", "backup.tar.gz") || w.Principal != "user-1" ||
		w.RequestedBytes != result.Size || w.SrcAbs != "" {
		t.Fatalf("gate input = %+v, want dest %s principal user-1 bytes %d",
			w, filepath.Join(rootPath, "out", "backup.tar.gz"), result.Size)
	}
	// 发布核实后写后观察一次,同一目标。
	if len(gate.recorded) != 1 || gate.recorded[0].DestAbs != filepath.Join(rootPath, "out", "backup.tar.gz") {
		t.Fatalf("post-write observation = %+v, want one record at the saved target", gate.recorded)
	}
	// 恢复腿(已发布目标的核实 ACK 重放)不重判:与 batch/upload 裁决腿
	// 同契约——已过闸效果的 ACK 重发不是新写入。
	manifest, err := readArchiveManifest(filepath.Join(svc.archiveDir(uid), "manifest.json"))
	if err != nil {
		t.Fatal(err)
	}
	if err := svc.publishSaved(context.Background(), manifest, result); err != nil {
		t.Fatalf("publishSaved replay: %v", err)
	}
	if len(gate.seen) != 1 || len(gate.recorded) != 1 {
		t.Fatalf("replay re-evaluated the gate: seen=%+v recorded=%+v", gate.seen, gate.recorded)
	}
}

// TestArchiveSaveGateRefusalHasZeroTreeEffect 钉超限腿(naslo-e0p4):typed
// 限额码(STORAGE_QUOTA_EXCEEDED,装配层透传 507)拒绝,目标树零效果——
// 目标缺席、staging 无 staged archive.bin,且不落台账。
func TestArchiveSaveGateRefusalHasZeroTreeEffect(t *testing.T) {
	rootPath := t.TempDir()
	if err := os.MkdirAll(filepath.Join(rootPath, "out"), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(rootPath, "source.txt"), []byte("save this archive"), 0o600); err != nil {
		t.Fatal(err)
	}
	gate := &stubQuotaGate{evalErr: quotaExceededRefusal()}
	withQuotaGate(t, gate)

	_, runner, op, uid := submitSaveArchive(t, rootPath)
	completed := waitArchiveOperation(t, runner, op.ID)
	if completed.State != operation.StateFailed {
		t.Fatalf("save under refused gate state=%s error=%s, want FAILED", completed.State, completed.ErrorMessage)
	}
	if !strings.Contains(completed.ErrorMessage, "STORAGE_QUOTA_EXCEEDED") {
		t.Fatalf("refused save error=%q, want typed STORAGE_QUOTA_EXCEEDED", completed.ErrorMessage)
	}
	if _, err := os.Lstat(filepath.Join(rootPath, "out", "backup.tar.gz")); !os.IsNotExist(err) {
		t.Fatalf("target exists after refused save: %v", err)
	}
	if _, err := os.Lstat(filepath.Join(rootPath, stagingNamespace, uid, "archive.bin")); !os.IsNotExist(err) {
		t.Fatalf("staged archive exists after refused save: %v", err)
	}
	if len(gate.recorded) != 0 {
		t.Fatalf("post-write observation recorded on a refused save: %+v", gate.recorded)
	}
}

// fakeReservationGate 是预留端口替身(naslo-vgqt):记录 ReserveWrite 输入
// 与 ReleaseWrite 归还;refuseOn>0 时第 refuseOn 次判定拒绝(批循环中途
// 拒绝形态)——判定/观察行为沿 stubQuotaGate。
type fakeReservationGate struct {
	stubQuotaGate
	reserved   []QuotaWrite
	released   []string
	reserveErr error
	refuseOn   int
}

func (g *fakeReservationGate) ReserveWrite(_ context.Context, w QuotaWrite) error {
	g.reserved = append(g.reserved, w)
	if g.refuseOn > 0 && len(g.reserved) >= g.refuseOn {
		return g.reserveErr
	}
	if g.refuseOn == 0 && g.reserveErr != nil {
		return g.reserveErr
	}
	return nil
}

func (g *fakeReservationGate) ReleaseWrite(w QuotaWrite) {
	g.released = append(g.released, w.Holder)
}

// TestUploadCreateReservesAndRejudgeHoldsBooking 钉预留缝的输入形状
// (naslo-vgqt):受理腿携持有者键按声明量入账;终闸腿是再判定——请求量
// 归零(不二次计数自己的预留);拒绝零入账且不归还(零效应,预留未
// 入账);Abort 归还持有者整笔。
func TestUploadCreateReservesAndRejudgeHoldsBooking(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	gate := &fakeReservationGate{}
	withQuotaGate(t, gate)

	content := []byte("reserved-then-published")
	u := f.create(t, "alice", "docs/reserved.bin", content)
	if len(gate.reserved) != 1 {
		t.Fatalf("create legs = %+v, want one reserve", gate.reserved)
	}
	w := gate.reserved[0]
	if w.Holder == "" || w.RequestedBytes != int64(len(content)) ||
		w.DestAbs != f.targetPath("docs/reserved.bin") {
		t.Fatalf("create reserve input = %+v", w)
	}
	f.sendChunk(t, "alice", u.UID, 0, content)
	r := f.get(t, "alice", u.UID)
	if _, err := f.svc.Commit(ctx, CommitRequest{Principal: "alice", UID: u.UID,
		Revision: r.Revision}); err != nil {
		t.Fatalf("Commit: %v", err)
	}
	if len(gate.reserved) != 2 {
		t.Fatalf("commit legs = %+v, want one rejudge", gate.reserved)
	}
	re := gate.reserved[1]
	if re.RequestedBytes != 0 || re.Holder != w.Holder {
		t.Fatalf("commit rejudge input = %+v, want requested 0 under the same holder", re)
	}
	// 成功腿的预留交观察结算:RecordWriteUsage 携同一持有者键。
	if len(gate.recorded) != 1 || gate.recorded[0].Holder != w.Holder {
		t.Fatalf("post-write observation = %+v, want one record under the holder", gate.recorded)
	}

	// 中止腿归还:新会话受理入账后 Abort 整笔归还。
	gate.reserved, gate.released = nil, nil
	blob := []byte("aborted-reservation")
	v := f.create(t, "alice", "docs/aborted.bin", blob)
	if _, err := f.svc.Abort(ctx, "alice", v.UID); err != nil {
		t.Fatalf("Abort: %v", err)
	}
	if len(gate.released) != 1 || gate.released[0] != gate.reserved[0].Holder {
		t.Fatalf("abort releases = %+v, want the session holder %+v", gate.released, gate.reserved)
	}
}

// TestUploadCreateReserveRefusalBooksNothing 钉拒绝腿:预留端口的 typed
// 拒绝逐字透传,零会话行、零归还(未入账就没有可归还的占用)。
func TestUploadCreateReserveRefusalBooksNothing(t *testing.T) {
	f := newUploadFixture(t)
	ctx := context.Background()
	gate := &fakeReservationGate{reserveErr: quotaRefusal()}
	withQuotaGate(t, gate)

	_, err := f.svc.Create(ctx, CreateUploadRequest{
		Principal: "alice", RootID: testRootID, Path: "docs/x.bin",
		TotalSize: 128, Digest: sha256hexBytes([]byte("x")),
	})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("create under refused reserve: want OBSERVATION_STALE, got %v", err)
	}
	if len(gate.reserved) != 1 || len(gate.released) != 0 {
		t.Fatalf("reserve=%d released=%d, want one refused reserve and no release",
			len(gate.reserved), len(gate.released))
	}
	var sessions int
	if err := f.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, `SELECT count(*) FROM upload_sessions`).Scan(&sessions)
	}); err != nil {
		t.Fatalf("count sessions: %v", err)
	}
	if sessions != 0 {
		t.Fatalf("refused reserve booked %d session rows, want 0", sessions)
	}
}

// TestSubmitReserveUsesBatchHolderAndReleasesOnRefusal 钉批受理腿:逐
// item 入账共用确定性持有者键;循环中途拒绝即整批归还(未移交执行)。
func TestSubmitReserveUsesBatchHolderAndReleasesOnRefusal(t *testing.T) {
	svc, _, f := acceptFixture(t)
	ctx := context.Background()

	f.writeRel(t, "in/a.bin", "alpha")
	f.writeRel(t, "in/b.bin", "beta")
	gate := &fakeReservationGate{reserveErr: quotaRefusal(), refuseOn: 2}
	withQuotaGate(t, gate)

	_, err := svc.Submit(ctx, BatchRequest{
		RootID: testRootID, DstRootID: testRootID, Kind: KindCopy, Principal: "alice",
		Items: []Item{{Src: "in/a.bin", Dst: "out/a.bin"}, {Src: "in/b.bin", Dst: "out/b.bin"}},
	})
	if !errs.Is(err, errs.CodeObservationStale) {
		t.Fatalf("submit with mid-loop refusal: want OBSERVATION_STALE, got %v", err)
	}
	if len(gate.reserved) != 2 {
		t.Fatalf("gate saw %d reserves, want 2 (one per item)", len(gate.reserved))
	}
	if gate.reserved[0].Holder == "" || gate.reserved[0].Holder != gate.reserved[1].Holder {
		t.Fatalf("batch reserves carry different holders: %+v", gate.reserved)
	}
	if len(gate.released) != 1 || gate.released[0] != gate.reserved[0].Holder {
		t.Fatalf("batch refusal releases = %+v, want one whole-holder release", gate.released)
	}
}
