package native

// record_atomic_test.go — 记录落盘原子性钉测（naslo-hn2i）：
//   - 毒性钉：半截记录文件（旧实现 O_EXCL 直写崩溃窗口的残骸形状，手写
//     截断 JSON 复现）让整个登记面拒绝——任何 unit 的 Register 都失败，
//     错误点名该 UID。fail-closed 方向保持；原子写防的是新增损坏，已有
//     残骸仍需人工清理（ListRecords 不静默跳过，见 record_identity_test
//     TestListRecords）。
//   - 写入原子性钉：SaveRecord 发布即完整（落盘后登记面恰好一份完整记
//     录，不存在可观察的半截中间态）；崩溃残骸（temp 文件）不进登记面；
//     首写排他语义保持（同名记录 = 铸造冲突 typed 拒绝，不是 upsert）。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// TestTruncatedRecordPoisonsRegisterFace:一份半截记录毒化整个登记面。
// 截断 JSON 是旧实现（O_EXCL 直写无原子发布）在崩溃窗口留下的残骸形状；
// Register 的记录检查段（control.go ListRecords）对任何 unit 都拒绝，
// 错误点名坏 UID（现场可定位，登记面恢复 = 人工删该文件）。
func TestTruncatedRecordPoisonsRegisterFace(t *testing.T) {
	f := newFixture(t)
	poisonedUID := "pin-aaaaaaaaaaaaaaaaaaaaaa"
	if err := os.WriteFile(filepath.Join(f.recordsDir, poisonedUID+".json"),
		[]byte(`{"v":1,"uid":"pin-aaaaaaaaaaaaaaaaaaaaaa","uni`), 0o600); err != nil {
		t.Fatal(err)
	}
	// 登记目标 unit 自身证据干净（is-enabled enabled）——拒绝只来自那份
	// 残骸，整面毒化的形状。
	f.enable(fixtureUnit, "enabled", 0)
	if _, err := f.ctl.Register(context.Background(), auditTestCaller, fixtureUnit, ""); err == nil {
		t.Fatal("register must refuse while a truncated record file is on disk")
	} else {
		if !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("register err = %v, want typed INTERNAL (fail-closed)", err)
		}
		if !strings.Contains(err.Error(), poisonedUID) {
			t.Fatalf("register err %q must name the poisoned uid", err)
		}
	}
}

// TestSaveRecordAtomicPublish:落盘原子性的三条钉——发布即完整、崩溃残
// 骸不进登记面、首写排他语义保持。
func TestSaveRecordAtomicPublish(t *testing.T) {
	dir := t.TempDir()
	rec := testRecord()
	if err := SaveRecord(dir, rec); err != nil {
		t.Fatal(err)
	}
	// 钉一：SaveRecord 返回即完整记录——同 UID 读回成功，登记面恰好一
	// 份（不存在「返回了但文件还是半截」的可观察中间态）。
	if got, err := LoadRecord(dir, testUID); err != nil || got != rec {
		t.Fatalf("load after save = %+v (%v), want the saved record", got, err)
	}
	recs, err := ListRecords(dir)
	if err != nil || len(recs) != 1 || recs[0].UID != testUID {
		t.Fatalf("list after save = %+v (%v), want exactly one record", recs, err)
	}
	// 钉二：崩溃残骸（temp 文件，写中途被杀的遗留；命名按本实现 temp 形
	// 状 .<uid>.json.tmp-*）不进登记面——ListRecords 只认 *.json，残骸
	// 等人工处理，不毒化面。
	if err := os.WriteFile(filepath.Join(dir, "."+testUID+".json.tmp-crash"),
		[]byte(`{"v":1,"uid":"pin-aaaaaaaaaaaaaaaaaaaaaa`), 0o600); err != nil {
		t.Fatal(err)
	}
	recs, err = ListRecords(dir)
	if err != nil || len(recs) != 1 || recs[0].UID != testUID {
		t.Fatalf("list with temp residue = %+v (%v), want exactly one record", recs, err)
	}
	// 钉三：首写排他语义保持——同名记录已存在是铸造冲突，typed 拒绝，
	// 不是 upsert（直写 O_EXCL 换成存在性前置检查 + 原子发布，语义不变，
	// 见 record.go SaveRecord 注）。
	if err := SaveRecord(dir, rec); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("duplicate save err = %v, want typed refusal", err)
	}
}
