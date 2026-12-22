package native

// record_identity_test.go — 受控记录（受控管理片段）与身份判据钉测：
//   - 记录体严格解码（版本/UID 形状/unit 词形/binary 词形），损坏
//     fail-closed，缺席是合法空态；
//   - 指纹 = scheme + sha256(unit ⊕ binary ⊕ UID)：同 unit 重建（新
//     UID）永不与旧登记同键（lim.2 判据），UID/binary 进判据的改变都
//     改变指纹；
//   - 出证：记录在 → 出示指纹；记录缺席/UID 不符 → IDENTITY_UNVERIFIED
//     拒绝出示（闸 fail-closed 的前提）。

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

const testUID = "pin-aaaaaaaaaaaaaaaaaaaaaa"

func testRecord() Record {
	return NewRecord(testUID, "naslo-vertical.service", "/usr/bin/naslo-vertical", time.Now())
}

// TestRecordRoundTrip:落盘 → 读回逐字段相等；记录体带 UID（身份锚）。
func TestRecordRoundTrip(t *testing.T) {
	dir := t.TempDir()
	rec := testRecord()
	if err := SaveRecord(dir, rec); err != nil {
		t.Fatal(err)
	}
	// 文件位：0600（受控片段，组/other 不可读）。
	fi, err := os.Stat(filepath.Join(dir, testUID+".json"))
	if err != nil || fi.Mode().Perm() != 0o600 {
		t.Fatalf("record mode = %v (%v), want 0600", fi.Mode(), err)
	}
	got, err := LoadRecord(dir, testUID)
	if err != nil {
		t.Fatal(err)
	}
	if got != rec {
		t.Fatalf("round trip = %+v, want %+v", got, rec)
	}
	// 再次落盘同名记录 = 铸造冲突（首写排他，typed 拒绝），不是 upsert。
	if err := SaveRecord(dir, rec); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("duplicate save err = %v, want typed refusal", err)
	}
	if err := DeleteRecord(dir, testUID); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecord(dir, testUID); !errors.Is(err, fs.ErrNotExist) {
		t.Fatalf("post-delete load err = %v, want absent", err)
	}
	// 删除缺席 = 幂等缺席。
	if err := DeleteRecord(dir, testUID); err != nil {
		t.Fatalf("idempotent delete err = %v", err)
	}
}

// TestRecordValidation:形状门逐条钉死（版本/UID/unit/binary）。unit 词
// 形自 naslo-7e95 起是三 init 并集（systemd unit 名或裸宿主服务名——记
// 录是身份锚，init 检测漂移不得使记录不可读）；裸名合法，两形皆拒的
// 名字（带 '/'）仍 SCHEMA_INVALID。
func TestRecordValidation(t *testing.T) {
	dir := t.TempDir()
	cases := []Record{
		{V: 99, UID: testUID, Unit: "x.service", CreatedAt: "2026-10-07T00:00:00.000000000Z"},
		{V: 1, UID: "not-a-uid", Unit: "x.service", CreatedAt: "2026-10-07T00:00:00.000000000Z"},
		{V: 1, UID: testUID, Unit: "no/suffix", CreatedAt: "2026-10-07T00:00:00.000000000Z"},
		{V: 1, UID: testUID, Unit: "x.service", Binary: "relative/bin", CreatedAt: "2026-10-07T00:00:00.000000000Z"},
		{V: 1, UID: testUID, Unit: "x.service", CreatedAt: "not-a-time"},
	}
	for i, rec := range cases {
		if err := SaveRecord(dir, rec); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("case %d save err = %v, want SCHEMA_INVALID", i, err)
		}
	}
}

// TestRecordCorruptFailClosed:损坏记录 typed 拒绝，绝不折叠成缺席。
func TestRecordCorruptFailClosed(t *testing.T) {
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, testUID+".json"), []byte("{\"v\":1,\"uid\":\""), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecord(dir, testUID); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("corrupt record err = %v, want typed INTERNAL (fail-closed)", err)
	}
	// UID 与文件名不符的记录同样 fail-closed。
	if err := os.WriteFile(filepath.Join(dir, testUID+".json"),
		[]byte("{\"v\":1,\"uid\":\"pin-bbbbbbbbbbbbbbbbbbbbbb\",\"unit\":\"x.service\",\"createdAt\":\"2026-10-07T00:00:00.000000000Z\"}"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := LoadRecord(dir, testUID); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("mismatched anchor err = %v, want typed INTERNAL", err)
	}
}

// TestListRecords:空目录 = 空集；多条记录确定性序；损坏记录让整表拒绝
// （理解不了的登记状态不静默跳过）。
func TestListRecords(t *testing.T) {
	absent := filepath.Join(t.TempDir(), "missing")
	if recs, err := ListRecords(absent); err != nil || len(recs) != 0 {
		t.Fatalf("absent dir = %v (%v), want empty", recs, err)
	}
	dir := t.TempDir()
	a := NewRecord("pin-aaaaaaaaaaaaaaaaaaaaaa", "a.service", "", time.Now())
	b := NewRecord("pin-bbbbbbbbbbbbbbbbbbbbbb", "b.service", "", time.Now())
	if err := SaveRecord(dir, b); err != nil {
		t.Fatal(err)
	}
	if err := SaveRecord(dir, a); err != nil {
		t.Fatal(err)
	}
	recs, err := ListRecords(dir)
	if err != nil || len(recs) != 2 || recs[0].UID >= recs[1].UID {
		t.Fatalf("list = %+v (%v), want deterministic order", recs, err)
	}
	if err := os.WriteFile(filepath.Join(dir, "pin-cccccccccccccccccccccc.json"), []byte("garbage"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := ListRecords(dir); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("list with corrupt record err = %v, want typed refusal", err)
	}
}

// TestFingerprintCriteria:UID 进判据（lim.2）——同 unit 同 binary 不同
// UID = 不同指纹（同路径重建静默继承的路是断的）；同三元组 = 同指纹
// （多入口只登记一份）；binary 进判据（记录补记二进制改变指纹）。
func TestFingerprintCriteria(t *testing.T) {
	fp1, err := InstanceFingerprint("x.service", "/usr/bin/x", testUID)
	if err != nil {
		t.Fatal(err)
	}
	if !strings.HasPrefix(fp1, "nativesvc-v1:") {
		t.Fatalf("fingerprint %q lacks the scheme prefix", fp1)
	}
	fpSame, _ := InstanceFingerprint("x.service", "/usr/bin/x", testUID)
	if fpSame != fp1 {
		t.Fatal("the same triple must read the same fingerprint")
	}
	fpNewUID, _ := InstanceFingerprint("x.service", "/usr/bin/x", "pin-bbbbbbbbbbbbbbbbbbbbbb")
	if fpNewUID == fp1 {
		t.Fatal("a rebuilt deployment (new uid) must never collide with the old registration key")
	}
	fpNoBinary, _ := InstanceFingerprint("x.service", "", testUID)
	if fpNoBinary == fp1 {
		t.Fatal("recording the binary changes the identity evidence (the record is the anchor)")
	}
	for _, bad := range []struct{ unit, binary, uid string }{
		// "no/suffix" 两形皆拒（naslo-7e95 起裸名是指纹的合法词形）。
		{"no/suffix", "", testUID},
		{"x.service", "relative", testUID},
		{"x.service", "", "bad-uid"},
	} {
		if _, err := InstanceFingerprint(bad.unit, bad.binary, bad.uid); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("fingerprint(%q,%q,%q) err = %v, want SCHEMA_INVALID", bad.unit, bad.binary, bad.uid, err)
		}
	}
}

// TestAttestRecord:记录在 → 出示指纹；记录缺席 → IDENTITY_UNVERIFIED
// 拒绝出示（不出示就是闸的 fail-closed）。
func TestAttestRecord(t *testing.T) {
	rec := testRecord()
	ev, err := AttestRecord(rec)
	if err != nil {
		t.Fatal(err)
	}
	if ev.Provider != ProviderKind || ev.Fingerprint == "" {
		t.Fatalf("evidence = %+v", ev)
	}
	fp, _ := InstanceFingerprint(rec.Unit, rec.Binary, rec.UID)
	if ev.Fingerprint != fp {
		t.Fatal("attested evidence must carry the record's fingerprint")
	}
	dir := t.TempDir()
	if _, err := AttestInstance(dir, testUID); !errs.Is(err, instance.CodeIdentityUnverified) {
		t.Fatalf("attest absent record err = %v, want IDENTITY_UNVERIFIED", err)
	}
}
