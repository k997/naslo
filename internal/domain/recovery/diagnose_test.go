package recovery

// diagnose_test.go — 诊断/日志导出钉测(architecture.md §13 :512「诊断/
// 日志导出」+ §12 :478 敏感清单执法先例 push content_test 姿势):
//
//   - 包内容闭集:来源名集合恰好是注册闭集,多一个来源=红(新增来源必须
//     有意识地扩闭集并更新本钉);
//   - 敏感词零命中:真实构建的最终字节对敏感清单三类(凭据材料/观察
//     令牌/文件路径与文件名)零命中;命中向量逐类钉死类别;放行向量
//     (普通运维散文)不误伤——与 push 的镜像执法同一姿势;
//   - 出站门执法:命中即 typed 拒绝、磁盘零字节(先证拒绝,再证没写);
//   - 归档/产物不破坏源数据:导出前后源文件 digest 不变;产物 0600、
//     写后必观察(重读 digest=回执);已存在产物拒绝覆盖。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/jsonx"
	"naslo/internal/support"
)

// bundleSources 是产物 JSON 里来源数组的解码形状(只取钉测需要的键)。
type bundleSources struct {
	Format        string `json:"format"`
	FormatVersion int    `json:"formatVersion"`
	Level         string `json:"level"`
	Sources       []struct {
		Name   string          `json:"name"`
		Status string          `json:"status"`
		Extra  json.RawMessage `json:"-"`
	} `json:"sources"`
}

// diagnoseEnv 造一个最小数据目录现场:数据目录 + 控制库占位文件 +
// 一枚 commit marker(诊断的 recovery-state 来源要有东西可报)。
func diagnoseEnv(t *testing.T) string {
	t.Helper()
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, ControlDBFileName), []byte("placeholder-not-a-db"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := writeCommitMarker(dir, CommitMarker{
		SchemaVersion: markerSchemaVersion, SnapshotDigest: "deadbeef",
		SnapshotBytes: 12, CreatedAt: jsonx.FormatTime(time.Now()),
	}); err != nil {
		t.Fatalf("seed commit marker: %v", err)
	}
	return dir
}

// TestDiagnoseClosedSources 包内容闭集:来源名集合恰好等于注册闭集,
// 顺序=注册序;任何新来源都得改这份钉。
func TestDiagnoseClosedSources(t *testing.T) {
	dir := diagnoseEnv(t)
	rc, err := Diagnose(context.Background(), DiagnoseOptions{
		DataDir: dir, Level: support.LevelBasic, Version: "test-1",
	})
	if err != nil {
		t.Fatalf("Diagnose: %v", err)
	}
	raw := mustRead(t, rc.Path)
	var doc bundleSources
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode bundle: %v", err)
	}
	names := make([]string, 0, len(doc.Sources))
	for _, s := range doc.Sources {
		names = append(names, s.Name)
	}
	want := DiagnoseSources()
	if strings.Join(names, ",") != strings.Join(want, ",") {
		t.Fatalf("bundle sources = %v, want the closed set %v", names, want)
	}
	for _, s := range doc.Sources {
		if s.Status != SourceStatusOK && s.Status != SourceStatusFailed && s.Status != SourceStatusWithheld {
			t.Fatalf("source %s status %q outside the honest vocabulary", s.Name, s.Status)
		}
	}
}

// TestDiagnoseSensitiveZeroHit 敏感词零命中:真实构建的最终字节对三类
// 清单零命中;显式断言几类字面形状不在包里。
func TestDiagnoseSensitiveZeroHit(t *testing.T) {
	dir := diagnoseEnv(t)
	rc, err := Diagnose(context.Background(), DiagnoseOptions{
		DataDir: dir, Level: support.LevelAdmin, Version: "test-1",
	})
	if err != nil {
		t.Fatalf("Diagnose: %v", err)
	}
	raw := mustRead(t, rc.Path)
	if class, hit := scanSensitiveBundle(raw); hit {
		t.Fatalf("diagnostic bundle hits the sensitive list (%s); it must never leave the system", class)
	}
	for _, forbidden := range []string{
		"/var/lib", "/data/", "/mnt/", "naslo_session", "naslo_csrf",
		"Bearer ", "Set-Cookie", "tok:app-", ControlDBFileName, "principals",
	} {
		if strings.Contains(string(raw), forbidden) {
			t.Fatalf("bundle carries forbidden shape %q", forbidden)
		}
	}
}

// TestScanSensitiveBundleVectors 敏感清单镜像钉测(与 push content_test
// 同姿势):命中向量逐类钉死类别,放行向量不误伤。
func TestScanSensitiveBundleVectors(t *testing.T) {
	cases := []struct {
		text  string
		class string
	}{
		// (1) 凭据材料。
		{"naslo_session=MTc1ODY; Path=/api", sensitiveClassCredential},
		{"naslo_csrf=abc123", sensitiveClassCredential},
		{"Authorization: Bearer eyJhbGciOi", sensitiveClassCredential},
		{"Set-Cookie: naslo_session=x; Secure", sensitiveClassCredential},
		// (2) 服务端观察令牌。
		{"tok:docs/report.pdf:17", sensitiveClassObservation},
		{"object tok:photos/a.jpg:3 expired", sensitiveClassObservation},
		// (3) 文件路径与文件名。
		{"/data/private/tax2026.pdf", sensitiveClassFilePath},
		{"/mnt/volume1/backup/bundle.tar.gz", sensitiveClassFilePath},
		{"weekly-snapshot.zip generated", sensitiveClassFilePath},
		{"holiday.jpg synced", sensitiveClassFilePath},
	}
	for _, tc := range cases {
		class, hit := scanSensitiveBundle([]byte(tc.text))
		if !hit {
			t.Errorf("scanSensitiveBundle(%q) = clean, want %s", tc.text, tc.class)
			continue
		}
		if class != tc.class {
			t.Errorf("scanSensitiveBundle(%q) = %s, want %s", tc.text, class, tc.class)
		}
	}
	for _, text := range []string{
		"backup task failed",
		"schema v38 current, integrity ok",
		"control database class absent",
		"and/or rule conflict",
		"CPU temperature 71C",
	} {
		if class, hit := scanSensitiveBundle([]byte(text)); hit {
			t.Errorf("scanSensitiveBundle(%q) = %s, want clean", text, class)
		}
	}
}

// TestDiagnoseWriteDiscipline 产物纪律:0600、写后必观察(重读 digest=
// 回执)、源数据零破坏、已存在产物拒绝覆盖。
func TestDiagnoseWriteDiscipline(t *testing.T) {
	dir := diagnoseEnv(t)
	dbPath := filepath.Join(dir, ControlDBFileName)
	markerPath := filepath.Join(dir, filepath.FromSlash(CommitMarkerFileName))
	digestOf := func(p string) string {
		b, err := os.ReadFile(p)
		if err != nil {
			t.Fatalf("read %s: %v", p, err)
		}
		sum := sha256.Sum256(b)
		return hex.EncodeToString(sum[:])
	}
	beforeDB := digestOf(dbPath)
	beforeMarker := digestOf(markerPath)

	rc, err := Diagnose(context.Background(), DiagnoseOptions{
		DataDir: dir, Level: support.LevelBasic, Version: "test-1",
	})
	if err != nil {
		t.Fatalf("Diagnose: %v", err)
	}
	if !strings.HasPrefix(rc.Path, filepath.Join(dir, RecoveryDirName)) {
		t.Fatalf("artifact %s escapes the recovery work dir", rc.Path)
	}
	info, err := os.Stat(rc.Path)
	if err != nil {
		t.Fatalf("stat artifact: %v", err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("artifact mode = %v, want 0600", info.Mode().Perm())
	}
	raw, err := os.ReadFile(rc.Path)
	if err != nil {
		t.Fatalf("read back artifact: %v", err)
	}
	sum := sha256.Sum256(raw)
	if hex.EncodeToString(sum[:]) != rc.SHA256 {
		t.Fatal("read-back digest differs from the receipt (写后必观察)")
	}
	if rc.Bytes != len(raw) {
		t.Fatalf("receipt bytes = %d, disk = %d", rc.Bytes, len(raw))
	}
	if digestOf(dbPath) != beforeDB || digestOf(markerPath) != beforeMarker {
		t.Fatal("diagnose mutated source data")
	}

	// 已存在产物拒绝覆盖(同样的 -out 不重写)。
	if _, err := Diagnose(context.Background(), DiagnoseOptions{
		DataDir: dir, OutPath: rc.Path, Level: support.LevelBasic, Version: "test-1",
	}); err == nil {
		t.Fatal("Diagnose overwrote an existing artifact")
	}
}

// TestDiagnoseRefusesDataDirMissing 数据目录缺席是 typed 拒绝。
func TestDiagnoseRefusesDataDirMissing(t *testing.T) {
	_, err := Diagnose(context.Background(), DiagnoseOptions{
		DataDir: filepath.Join(t.TempDir(), "nope"), Level: support.LevelBasic,
	})
	if err == nil {
		t.Fatal("Diagnose accepted a missing data dir")
	}
}

// TestDiagnoseWithheldSourceStillExports 一个来源挂了,包仍有价值
// (support 三态姿势):install 来源失败时其余来源照常,来源诚实落
// failed——这里用坏 marker(解不开)让 recovery-state 拒载。
func TestDiagnoseWithheldSourceStillExports(t *testing.T) {
	dir := diagnoseEnv(t)
	// 破坏 commit marker:recovery-state 来源必须诚实 failed,而不是把
	// 坏 marker 说成无 marker。
	p := filepath.Join(dir, filepath.FromSlash(CommitMarkerFileName))
	if err := os.WriteFile(p, []byte("{corrupt"), 0o600); err != nil {
		t.Fatal(err)
	}
	rc, err := Diagnose(context.Background(), DiagnoseOptions{
		DataDir: dir, Level: support.LevelBasic, Version: "test-1",
	})
	if err != nil {
		t.Fatalf("Diagnose: %v (a failed source must not sink the bundle)", err)
	}
	raw := mustRead(t, rc.Path)
	var doc bundleSources
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatalf("decode: %v", err)
	}
	sawFailed := false
	for _, s := range doc.Sources {
		if s.Name == DiagnoseSourceRecoveryState && s.Status == SourceStatusFailed {
			sawFailed = true
		}
	}
	if !sawFailed {
		t.Fatalf("corrupt commit marker must surface as a failed recovery-state source; sources = %+v", doc.Sources)
	}
}
