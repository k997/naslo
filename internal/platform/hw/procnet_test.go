package hw

// /proc/net 监听观察测试（复用旧仓 prober_drift_test.go 与
// legacyobserve_test.go 的钉子）：procfs 解码、seam、覆盖折叠（FULL/
// PARTIAL/FAILED）、缺席表姿态与诚实的行界截断。除标注的只读真实
// /proc/net/tcp 直读外，全部 IO 注入。

import (
	"context"
	"fmt"
	"net"
	"os"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func freePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no bindable port: %v", err)
	}
	defer l.Close()
	return l.Addr().(*net.TCPAddr).Port
}

func TestParseProcNetListeners(t *testing.T) {
	table := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt
   0: 0100007F:386B 00000000:0000 0A 00000000:00000000 00:00000000 00000000
   1: 00000000:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000
   2: 00000000000000000000000000000000:386B 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000
   3: 0100007F:3854 0100007F:D2B2 01 00000000:00000000 00:00000000 00000000
`
	entries := parseProcNetListeners(table, FamilyIPv4, 14443)
	if len(entries) != 1 || entries[0].Address != "127.0.0.1" || entries[0].Port != 14443 || entries[0].Family != FamilyIPv4 {
		t.Fatalf("v4 listeners = %+v", entries)
	}
	v6 := parseProcNetListeners(table, FamilyIPv6, 14443)
	if len(v6) != 1 || v6[0].Address != "::" || v6[0].Family != FamilyIPv6 {
		t.Fatalf("v6 listeners = %+v", v6)
	}
	if got := parseProcNetListeners(table, FamilyIPv4, 5432); len(got) != 0 {
		t.Fatalf("other ports must not appear: %+v", got)
	}
}

// TestParseProcNetListenersCarriesSocketOwnerUID 钉死归属证据的套接字半部：
// 表的 uid 列随每个监听条目携带，没有该列的行不携带属主事实（OwnerUID
// ""——上层归属保持未证明，fail closed），绝不猜属主。
func TestParseProcNetListenersCarriesSocketOwnerUID(t *testing.T) {
	table := `  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt uid timeout inode
   0: 0100007F:386B 00000000:0000 0A 00000000:00000000 00:00000000 00000000 0 0 12345
   1: 00000000:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000 999 0 12346
`
	entries := parseProcNetListeners(table, FamilyIPv4, 14443)
	if len(entries) != 1 || entries[0].OwnerUID != "0" {
		t.Fatalf("loopback listener = %+v, want owner uid 0", entries)
	}
	foreign := parseProcNetListeners(table, FamilyIPv4, 8080)
	if len(foreign) != 1 || foreign[0].OwnerUID != "999" {
		t.Fatalf("foreign listener = %+v, want owner uid 999", foreign)
	}
	legacy := parseProcNetListeners("  sl  local_address rem_address   st\n"+
		"   0: 0100007F:386B 00000000:0000 0A 00000000:00000000\n", FamilyIPv4, 14443)
	if len(legacy) != 1 || legacy[0].OwnerUID != "" {
		t.Fatalf("a table without the uid column must carry no owner fact: %+v", legacy)
	}
}

// TestObserveListenersReadsBothFamilies：真实 procfs 布局（两表经 seam）
// 产出并集；tcp6 表缺席意味着没有 v6 监听者；读失败是 typed 错误，绝不
// 是空枚举。
func TestObserveListenersReadsBothFamilies(t *testing.T) {
	files := map[string]string{
		"/proc/net/tcp":  "  sl  local_address rem_address   st\n   0: 0A0A0A0A:05A5 00000000:0000 0A 00000000:00000000\n",
		"/proc/net/tcp6": "  sl  local_address rem_address   st\n   0: 00000000000000000000000000000000:05A5 00000000000000000000000000000000:0000 0A 00000000:00000000\n",
	}
	r := &Real{ReadProcNet: func(name string) ([]byte, error) {
		if raw, ok := files[name]; ok {
			return []byte(raw), nil
		}
		return []byte(""), nil
	}}
	entries, err := r.ObserveListeners(context.Background(), 1445)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if len(entries) != 2 {
		t.Fatalf("listener union = %+v", entries)
	}
	if entries[0].Family != FamilyIPv4 || entries[0].Address != "10.10.10.10" ||
		entries[1].Family != FamilyIPv6 || entries[1].Address != "::" {
		t.Fatalf("decoded entries = %+v", entries)
	}

	r = &Real{ReadProcNet: func(string) ([]byte, error) { return nil, context.DeadlineExceeded }}
	if _, err := r.ObserveListeners(context.Background(), 1445); !errs.Is(err, CodeProbeUnavailable) {
		t.Fatalf("an unavailable observation must be a typed PROBE_UNAVAILABLE error, got %v", err)
	}
	if _, err := r.ObserveListeners(context.Background(), 0); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("port 0 must be SCHEMA_INVALID, got %v", err)
	}
}

// legacyTable 构造一张合成 procfs tcp 表：行为
// "sl local_address rem_address st ... uid timeout inode" 形。
func legacyTable(rows ...string) string {
	head := "  sl  local_address rem_address   st tx:rx tr:tm->when retrnsmt uid timeout inode\n" +
		"   0: 00000000:0016 00000000:0000 0A 00000000:00000000 00:00000000 00000000     0 0 12345\n"
	body := head
	for i, r := range rows {
		body += fmt.Sprintf("   %d: %s 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000 0 %d\n", i+1, r, 20000+i)
	}
	return body
}

func TestObserveTCPListenersFullTable(t *testing.T) {
	v4 := legacyTable("0100007F:1F90", "00000000:0D05")
	v6 := "  sl  local_address rem_address   st tx:rx tr:tm->when retrnsmt uid timeout inode\n" +
		"   0: 00000000000000000000000000000000:1F90 00000000000000000000000000000000:0000 0A 00000000:00000000 00:00000000 00000000    1000 0 9999\n"
	r := &Real{ReadProcNet: func(name string) ([]byte, error) {
		switch name {
		case "/proc/net/tcp":
			return []byte(v4), nil
		case "/proc/net/tcp6":
			return []byte(v6), nil
		}
		return nil, fmt.Errorf("unexpected table %s", name)
	}}
	scan := r.ObserveTCPListeners(context.Background())
	if scan.Coverage != CoverageFull {
		t.Fatalf("coverage = %s, want FULL", scan.Coverage)
	}
	// 4 个监听者：表头的 v4 通配 :22 行、两行脚本化 v4 行、一行 v6 行。
	if len(scan.Facts) != 4 {
		t.Fatalf("facts = %+v, want 4 listeners across both tables", scan.Facts)
	}
	byAddr := map[string]Listener{}
	for _, f := range scan.Facts {
		byAddr[f.Family+"|"+f.Address] = f
	}
	v4loop, ok := byAddr[FamilyIPv4+"|127.0.0.1"]
	if !ok || v4loop.Port != 8080 || v4loop.OwnerUID != "1000" || v4loop.Source != "/proc/net/tcp" {
		t.Fatalf("v4 loopback fact wrong: %+v", v4loop)
	}
	v6wild, ok := byAddr[FamilyIPv6+"|::"]
	if !ok || v6wild.Port != 8080 || v6wild.OwnerUID != "1000" {
		t.Fatalf("v6 wildcard fact wrong: %+v", v6wild)
	}
	// 只有 LISTEN 态行：漂移测试表的 established 行绝不出现（状态过滤是
	// 解析器的职责）。
	for _, f := range scan.Facts {
		if f.Address != "127.0.0.1" && f.Address != "0.0.0.0" && f.Address != "::" {
			t.Fatalf("unexpected decoded address %q", f.Address)
		}
	}
}

func TestObserveTCPListenersPartialOnReadError(t *testing.T) {
	v4 := legacyTable("0100007F:1F90")
	r := &Real{ReadProcNet: func(name string) ([]byte, error) {
		if name == "/proc/net/tcp" {
			return []byte(v4), nil
		}
		return nil, fmt.Errorf("permission denied")
	}}
	scan := r.ObserveTCPListeners(context.Background())
	if scan.Coverage != CoveragePartial {
		t.Fatalf("coverage = %s, want PARTIAL (one source failed)", scan.Coverage)
	}
	// 观察到的子集必须存活：表头通配 :22 行 + 脚本化 loopback 行。
	if len(scan.Facts) != 2 {
		t.Fatalf("the observed subset must survive: %+v", scan.Facts)
	}
	if len(scan.SourceErr) == 0 || !strings.Contains(scan.SourceErr[0], "unreadable") {
		t.Fatalf("no typed source error: %v", scan.SourceErr)
	}
}

func TestObserveTCPListenersAbsentTableIsCovered(t *testing.T) {
	v4 := legacyTable("0100007F:1F90")
	r := &Real{ReadProcNet: func(name string) ([]byte, error) {
		if name == "/proc/net/tcp" {
			return []byte(v4), nil
		}
		// fs.ErrNotExist：该内核没有 v6 表（家族无可观察——covered 答案）。
		return nil, os.ErrNotExist
	}}
	scan := r.ObserveTCPListeners(context.Background())
	if scan.Coverage != CoverageFull {
		t.Fatalf("coverage = %s, want FULL (the absent family is a kernel fact)", scan.Coverage)
	}
}

func TestObserveTCPListenersFailedWhenAllSourcesFail(t *testing.T) {
	r := &Real{ReadProcNet: func(string) ([]byte, error) {
		return nil, fmt.Errorf("permission denied")
	}}
	scan := r.ObserveTCPListeners(context.Background())
	if scan.Coverage != CoverageFailed {
		t.Fatalf("coverage = %s, want FAILED", scan.Coverage)
	}
	if len(scan.Facts) != 0 {
		t.Fatalf("a FAILED scan fabricates no facts: %+v", scan.Facts)
	}
}

func TestObserveTCPListenersRowBoundTruncatesHonestly(t *testing.T) {
	// 比界多一行 LISTEN 行：扫描必须停在界上并明说——PARTIAL，绝不是
	// 静默缩小的 FULL。
	var b strings.Builder
	b.WriteString("  sl  local_address rem_address   st tx:rx tr:tm->when retrnsmt uid timeout inode\n")
	for i := 0; i <= maxListenerScanRows; i++ {
		// 不同端口，v4 loopback（8 个十六进制字符宽）。
		b.WriteString(fmt.Sprintf("   %d: 0100007F:%04X 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000 0 %d\n",
			i, 0x4000+i%0x4000, 30000+i))
	}
	r := &Real{ReadProcNet: func(name string) ([]byte, error) {
		if name == "/proc/net/tcp" {
			return []byte(b.String()), nil
		}
		return nil, os.ErrNotExist
	}}
	scan := r.ObserveTCPListeners(context.Background())
	if scan.Coverage != CoveragePartial {
		t.Fatalf("coverage = %s, want PARTIAL (row bound hit)", scan.Coverage)
	}
	if len(scan.Facts) != maxListenerScanRows {
		t.Fatalf("facts = %d, want the bound %d", len(scan.Facts), maxListenerScanRows)
	}
	found := false
	for _, se := range scan.SourceErr {
		if strings.Contains(se, "scan bound") {
			found = true
		}
	}
	if !found {
		t.Fatalf("no typed truncation note: %v", scan.SourceErr)
	}
}

// TestParseAllProcNetListenersCarriesNoGuessedOwner 在全表路径上钉死行纪律：
// 没有 uid 列的畸形行不携带属主事实（OwnerUID ""）——绝不猜属主。
func TestParseAllProcNetListenersCarriesNoGuessedOwner(t *testing.T) {
	table := "  sl  local_address rem_address   st tx:rx tr:tm->when retrnsmt uid timeout inode\n" +
		"   0: 0100007F:1F90 00000000:0000 0A 00000000:00000000 00:00000000 00000000  1000 0 777\n" +
		"   1: 0100007F:1F91 00000000:0000 0A 00000000:00000000 00:00000000 00000000\n"
	facts, truncated := parseAllProcNetListeners(table, FamilyIPv4, "/proc/net/tcp")
	if truncated {
		t.Fatal("a short table must not report truncation")
	}
	if len(facts) != 2 {
		t.Fatalf("facts = %+v", facts)
	}
	if facts[0].OwnerUID != "1000" {
		t.Fatalf("uid column lost: %+v", facts[0])
	}
	if facts[1].OwnerUID != "" {
		t.Fatalf("a row without the column must carry no owner fact: %+v", facts[1])
	}
}

// TestObserveTCPListenersRealProcfs 在本机真实 /proc/net/tcp 上操练解析器
// （只读直读）：解码出的每个事实端口合法、地址非空。
func TestObserveTCPListenersRealProcfs(t *testing.T) {
	if _, err := os.Stat("/proc/net/tcp"); err != nil {
		t.Skip("no /proc/net/tcp on this host")
	}
	r := &Real{}
	scan := r.ObserveTCPListeners(context.Background())
	if scan.Coverage == CoverageFailed {
		t.Fatalf("real procfs scan must not fail: %v", scan.SourceErr)
	}
	for _, f := range scan.Facts {
		if f.Port <= 0 || f.Port > 65535 {
			t.Errorf("implausible port %+v", f)
		}
		if f.Address == "" {
			t.Errorf("undecoded address row %+v", f)
		}
	}
}
