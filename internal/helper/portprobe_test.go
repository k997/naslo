package helper

// naslo-4y00 钉测：端口占用判定跑在内核监听表（/proc/net/tcp、tcp6）的
// LISTEN 事实上；bind 试探面（Listen→close→mkdir 竞窗 + 探测自身短暂占
// 端口的可观察副作用）已拆除。假表经 procNetTable（v4 预检）与
// observeTCPListeners（观察缝）注入；真表只在 live 子测跑通判定路径
// （占用与否是机器事实，不作词形断言）。
//
// naslo-yxcjw：生产 helper 不再 import platform/hw（hw 自持 os/exec，传
// 递 exec 边界出局）——假表替身在测试侧经 hw 的解析实现回放（_test.go
// 在 archtest 规则范围外，白盒 fixture 合法跨包），词形断言零漂移。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/platform/hw"
)

// stubProcNetTable 把监听表缝换成给定假表；未提供的表按缺席处理——v4 表
// 缺席会被 tcpPortListenConflict 的存在性预检按 typed uncertain 拒绝，
// 因此需要"空闲"判定的用例必须至少给出一张空的 v4 表。观察缝换成 hw
// 解析实现吃同一张假表的替身（生产适配同款映射，消费面事实一致）。
func stubProcNetTable(t *testing.T, tables map[string][]byte) {
	t.Helper()
	savedTable := procNetTable
	savedObserve := observeTCPListeners
	procNetTable = func(name string) ([]byte, error) {
		if raw, ok := tables[name]; ok {
			return raw, nil
		}
		return nil, fs.ErrNotExist
	}
	real := &hw.Real{ReadProcNet: procNetTable}
	observeTCPListeners = hwObserverStub(real)
	t.Cleanup(func() { procNetTable = savedTable; observeTCPListeners = savedObserve })
}

// hwObserverStub 把 hw 的监听观察适配成 helper 观察缝的事实词形（生产
// cmd/nas-helper 适配同款映射；族测试直接换表的场景复用）。
func hwObserverStub(real *hw.Real) func(port int) ([]TCPListenerFact, error) {
	return func(port int) ([]TCPListenerFact, error) {
		listeners, err := real.ObserveListeners(context.Background(), port)
		if err != nil {
			return nil, err
		}
		out := make([]TCPListenerFact, 0, len(listeners))
		for _, l := range listeners {
			out = append(out, TCPListenerFact{Family: l.Family, Address: l.Address})
		}
		return out, nil
	}
}

// stubObserveWithHW 把观察缝换成 hw 解析实现吃 readProcNet 的替身；供族
// 测试只换表（预检缝自理）不换判定策略的场景使用。
func stubObserveWithHW(t *testing.T, readProcNet func(string) ([]byte, error)) {
	t.Helper()
	savedObserve := observeTCPListeners
	observeTCPListeners = hwObserverStub(&hw.Real{ReadProcNet: readProcNet})
	t.Cleanup(func() { observeTCPListeners = savedObserve })
}

// stubProcNetTableError 把监听表缝换成恒错（procfs 观察面不可用）。
func stubProcNetTableError(t *testing.T, err error) {
	t.Helper()
	savedTable := procNetTable
	savedObserve := observeTCPListeners
	procNetTable = func(string) ([]byte, error) { return nil, err }
	observeTCPListeners = func(int) ([]TCPListenerFact, error) { return nil, err }
	t.Cleanup(func() { procNetTable = savedTable; observeTCPListeners = savedObserve })
}

// procNetTableBytes 渲染一张监听表：表头 + 行。
func procNetTableBytes(rows ...string) []byte {
	return []byte("  sl  local_address rem_address   st tx_queue rx_queue tr tm->when retrnsmt uid  timeout inode\n" +
		strings.Join(rows, "\n") + "\n")
}

// procNetRow 是一行表行，词形对照 proc(5) 布局；hw 解析只消费
// local_address（列 1）与 st（列 3）。
func procNetRow(addrHex, portHex, state string) string {
	return "   0: " + addrHex + ":" + portHex + " 00000000:0000 " + state +
		" 00000000:00000000 00:00000000 00000000     0        0 12345 1 0000000000000000 100 0 0 10 0"
}

// procNetListenRow 是一行 LISTEN 态（0A）表行。
func procNetListenRow(addrHex, portHex string) string {
	return procNetRow(addrHex, portHex, "0A")
}

// 监听表十六进制词形：地址是按 32 位字小端反转的内核拼写。
//   0.0.0.0=00000000，127.0.0.1=0100007F，192.168.79.20=144FA8C0；
//   4420=1144，3260=0CBC；v6 通配=32 个 0；v6 v4-mapped 192.168.79.20
//   =0000000000000000FFFF0000144FA8C0；2001:db8::1 的内核拼写见用例。

func TestTCPPortListenConflictPolicy(t *testing.T) {
	const target = "192.168.79.20"
	cases := []struct {
		name    string
		tcp     []string
		tcp6    []string
		wantOcc bool
	}{
		{
			name:    "v4_wildcard_listener_occupies_any_target_address",
			tcp:     []string{procNetListenRow("00000000", "1144")},
			wantOcc: true,
		},
		{
			name:    "exact_address_listener_occupies",
			tcp:     []string{procNetListenRow("144FA8C0", "1144")},
			wantOcc: true,
		},
		{
			name:    "v4_mapped_v6_listener_on_exact_address_occupies",
			tcp6:    []string{procNetListenRow("0000000000000000FFFF0000144FA8C0", "1144")},
			wantOcc: true,
		},
		{
			// tcp6 不携带 v6only 位：通配 :: 按双栈保守判占。
			name:    "v6_wildcard_listener_occupies_conservatively",
			tcp6:    []string{procNetListenRow("00000000000000000000000000000000", "1144")},
			wantOcc: true,
		},
		{
			name:    "listener_on_another_v4_address_does_not_occupy",
			tcp:     []string{procNetListenRow("0100007F", "1144")},
			wantOcc: false,
		},
		{
			name:    "listener_on_another_v6_address_does_not_occupy",
			tcp6:    []string{procNetListenRow("b80d0120000000000000000001000000", "1144")},
			wantOcc: false,
		},
		{
			// 非 LISTEN 态套接字不构成 bind 冲突。
			name:    "non_listen_socket_on_the_port_does_not_occupy",
			tcp:     []string{procNetRow("144FA8C0", "1144", "01")},
			wantOcc: false,
		},
		{
			name:    "foreign_port_rows_do_not_occupy",
			tcp:     []string{procNetListenRow("00000000", "0CBC")},
			wantOcc: false,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			tables := map[string][]byte{
				"/proc/net/tcp": procNetTableBytes(), // v4 表必须存在（预检）
			}
			if tc.tcp != nil {
				tables["/proc/net/tcp"] = procNetTableBytes(tc.tcp...)
			}
			if tc.tcp6 != nil {
				tables["/proc/net/tcp6"] = procNetTableBytes(tc.tcp6...)
			}
			stubProcNetTable(t, tables)
			occupied, detail, err := tcpPortListenConflict(target, 4420)
			if err != nil {
				t.Fatal(err)
			}
			if occupied != tc.wantOcc {
				t.Fatalf("conflict = %v (detail %q), want occupied=%v", occupied, detail, tc.wantOcc)
			}
			if tc.wantOcc && !strings.Contains(detail, "is already occupied") {
				t.Fatalf("occupied detail %q lacks the occupied word form", detail)
			}
			if !tc.wantOcc && detail != "TCP port is free" {
				t.Fatalf("free detail = %q, want the stable free word form", detail)
			}
		})
	}
}

func TestTCPPortListenConflictFailsClosedWithoutEvidence(t *testing.T) {
	t.Run("v4_table_absent_is_uncertain_never_free", func(t *testing.T) {
		// Linux 内核 v4 表不可缺席；缺席说明 procfs 观察面整体不可用。
		stubProcNetTable(t, map[string][]byte{})
		occupied, _, err := tcpPortListenConflict("127.0.0.1", 4420)
		if err == nil || occupied {
			t.Fatalf("absent v4 table = (%v, %v), want typed uncertain refusal", occupied, err)
		}
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("absent v4 table = %v, want INVOCATION_UNCERTAIN", err)
		}
		var typed *errs.Error
		if !errors.As(err, &typed) || typed.Details["reason"] != ReasonStateUnreadable {
			t.Fatalf("absent v4 table reason = %v, want STATE_UNREADABLE", typed)
		}
	})

	t.Run("unreadable_tables_are_uncertain_never_free", func(t *testing.T) {
		stubProcNetTableError(t, errors.New("procfs denied"))
		occupied, _, err := tcpPortListenConflict("127.0.0.1", 4420)
		if err == nil || occupied {
			t.Fatalf("unreadable tables = (%v, %v), want typed uncertain refusal", occupied, err)
		}
		if !errs.Is(err, CodeInvocationUncertain) {
			t.Fatalf("unreadable tables = %v, want INVOCATION_UNCERTAIN", err)
		}
	})
}

// live 表跑通判定路径：生产 seam（真实 procfs 预检 + hw 解析观察替身——
// 生产适配同款映射）+ 本机事实，占用与否不断言；钉的是真表可读、解析无
// 词形漂移、判定不报错。procfs 不可读的环境如实跳过。
func TestTCPPortListenConflictRunsOnLiveKernelTables(t *testing.T) {
	if _, err := os.ReadFile("/proc/net/tcp"); err != nil {
		t.Skipf("procfs listen tables unreadable on this host: %v", err)
	}
	savedTable := procNetTable
	savedObserve := observeTCPListeners
	procNetTable = os.ReadFile
	observeTCPListeners = hwObserverStub(&hw.Real{})
	t.Cleanup(func() { procNetTable = savedTable; observeTCPListeners = savedObserve })
	if _, _, err := tcpPortListenConflict("127.0.0.1", 4420); err != nil {
		t.Fatalf("live listen-table decision = %v", err)
	}
}
