package hw

// 端口探测测试：bind 成功即关闭（探测者不拥有任何东西）；EADDRINUSE 是
// 唯一能证明冲突的错误；跑不了的探测是 UNKNOWN 事实而不是通道错误；
// 端口/族非法是 SCHEMA_INVALID。探测打到真实本机套接字（bind + 立即
// close，只读语义：不留任何系统状态）。

import (
	"context"
	"net"
	"strconv"
	"testing"

	"naslo/internal/errs"
)

func TestProbeTCPPortFree(t *testing.T) {
	port := freePort(t)
	probe, err := ProbeTCPPort(context.Background(), "tcp4", "127.0.0.1", port)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !probe.Probed || probe.Conflict {
		t.Fatalf("probe = %+v, want a clean local bind (Probed, no conflict)", probe)
	}
}

func TestProbeTCPPortInUse(t *testing.T) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Skipf("no bindable port: %v", err)
	}
	defer l.Close()
	port := l.Addr().(*net.TCPAddr).Port

	probe, err := ProbeTCPPort(context.Background(), "tcp4", "127.0.0.1", port)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if !probe.Probed || !probe.Conflict {
		t.Fatalf("probe = %+v, want Probed+Conflict (EADDRINUSE proves a local owner)", probe)
	}
	if probe.Reason == "" {
		t.Fatal("a conflict must carry its reason")
	}
}

// holdDualStackWildcard 持有一个 dual-stack 通配监听者（network "tcp" on
// "::"，真实 v6 通配服务绑定的形状）——它同时持有 v4-mapped 段，这正是
// 跨族竞争检查存在的事实。先以 127.0.0.1 探测证明 v4-mapped 段确被持有；
// 生产不了该持有的宿主没有 v4 竞争事实，诚实跳过而不是猜。
func holdDualStackWildcard(t *testing.T) (net.Listener, int) {
	t.Helper()
	l, err := net.Listen("tcp", "[::]:0")
	if err != nil {
		t.Skipf("host cannot bind a dual-stack wildcard listener: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	probe4, perr := net.Listen("tcp4", "127.0.0.1:"+strconv.Itoa(port))
	if perr == nil {
		probe4.Close()
		l.Close()
		t.Skip("host tcp6 wildcard is not dual-stack (the v4-mapped range is not held): no v4 competitor fact exists here")
	}
	return l, port
}

// TestProbeTCPPortCrossFamilyWildcard 钉死 v6 dual-stack 通配持有 v4-mapped
// 段的本地事实：一个 v6 通配监听者让 v4 通配探测冲突（调用方的跨族策略
// 以两次探测表达）。
func TestProbeTCPPortCrossFamilyWildcard(t *testing.T) {
	l, port := holdDualStackWildcard(t)
	defer l.Close()

	probe, err := ProbeTCPPort(context.Background(), "tcp4", "0.0.0.0", port)
	if err != nil {
		t.Fatalf("v4 wildcard probe: %v", err)
	}
	if !probe.Conflict {
		t.Fatalf("v4 wildcard probe = %+v, want conflict against the v6 dual-stack listener (v4-mapped range)", probe)
	}
}

func TestProbeTCPPortUnprobed(t *testing.T) {
	// 无法解析的地址让 bind 在跑起来之前失败：UNKNOWN，不是冲突。
	probe, err := ProbeTCPPort(context.Background(), "tcp4", "not-an-address", 8080)
	if err != nil {
		t.Fatalf("probe: %v", err)
	}
	if probe.Probed || probe.Conflict || probe.Reason == "" {
		t.Fatalf("probe = %+v, want an unprobed UNKNOWN with a reason", probe)
	}
}

func TestProbeTCPPortInvalidInput(t *testing.T) {
	if _, err := ProbeTCPPort(context.Background(), "tcp4", "127.0.0.1", 0); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("port 0 = %v, want SCHEMA_INVALID", err)
	}
	if _, err := ProbeTCPPort(context.Background(), "tcp4", "127.0.0.1", 65536); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("port 65536 = %v, want SCHEMA_INVALID", err)
	}
	if _, err := ProbeTCPPort(context.Background(), "udp", "127.0.0.1", 8080); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("family udp = %v, want SCHEMA_INVALID", err)
	}
}
