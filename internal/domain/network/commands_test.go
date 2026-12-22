package network

// 命令面钉测试(注册存在性 + argv 白名单 + 退出码翻译),system 域
// commands_test 同规。TestMain 用 DefaultTools 的真实 ip 注册——本机
// 有真实 NIC,观察竖切(observe_test 的 TestObserveNetworkAgainstLiveHost)
// 直接消费真机输出;退出码翻译腿用测试专用类绑 /bin/false。

import (
	"context"
	"errors"
	"os"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// ClassTestFailing 是退出码翻译专用测试类(生产注册表没有这个键)。
const ClassTestFailing = "network.test.failing"

func TestMain(m *testing.M) {
	RegisterCommandClasses(DefaultTools())
	// 退出码翻译腿:/bin/false 的"观察到的非零退出"。
	executil.Register(executil.Class{
		Name:       ClassTestFailing,
		Bin:        "/bin/false",
		Args:       executil.ExactArgs(),
		Timeout:    observeTimeout,
		CancelSafe: true,
	})
	os.Exit(m.Run())
}

// TestRegisteredClassesServeLiveObservation:本机有 ip 工具时,两个观察
// 类必须已注册且能对真机跑通(生产 HostSource 的两条腿);缺工具的宿主
// 上类不注册,调用得到 typed EXEC_CLASS_UNREGISTERED——typed 拒绝,
// 不是 PATH 劫持面。Bin 的绝对路径性与 argv 白名单由 executil 注册期
// 钉死(非绝对路径注册 panic),领域测试只观察行为事实。
func TestRegisteredClassesServeLiveObservation(t *testing.T) {
	if DefaultTools().IP == "" {
		t.Skip("no ip tool on this host; classes are legitimately unregistered")
	}
	ctx := context.Background()
	if _, err := (HostSource{}).IPAddr(ctx); err != nil {
		t.Fatalf("ClassAddrShow did not serve a live observation: %v", err)
	}
	if _, err := (HostSource{}).IPRoute(ctx); err != nil {
		t.Fatalf("ClassRouteShow did not serve a live observation: %v", err)
	}
}

// TestArgvPolicies:argv 白名单是纯函数——钉死的形态放行,其余(样本外
// 参数、写动作伪装、缺子命令、人读词形旧态)全部拒绝。
func TestArgvPolicies(t *testing.T) {
	cases := []struct {
		name   string
		policy executil.ArgvPolicy
		ok     []string // 唯一放行的 argv 形态
		bad    [][]string
	}{
		{
			name:   "addr show",
			policy: addrShowArgs,
			ok:     []string{"-json", "addr", "show"},
			bad: [][]string{
				{"addr", "show"},
				{"-json", "addr", "show", "dev", "ens18"},
				{"addr", "flush"},
				{"route", "show"},
				{"json", "addr", "show"},
				{},
				nil,
			},
		},
		{
			name:   "route show",
			policy: routeShowArgs,
			ok:     []string{"-json", "route", "show"},
			bad: [][]string{
				{"route", "show"},
				{"-json", "route", "show", "table", "all"},
				{"route", "flush"},
				{"addr", "show"},
				nil,
			},
		},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			if err := c.policy(c.ok); err != nil {
				t.Errorf("pinned argv %v rejected: %v", c.ok, err)
			}
			for _, bad := range c.bad {
				if err := c.policy(bad); err == nil {
					t.Errorf("argv %v must be rejected by the whitelist", bad)
				}
			}
		})
	}
}

// TestRunObserveExitCodeTranslation:观察到的非零退出 = typed
// CodeSourceFailed(结果已观察,重观察后可重试);EXEC_* 原样上浮。
func TestRunObserveExitCodeTranslation(t *testing.T) {
	_, err := runObserve(context.Background(), ClassTestFailing, []string{})
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeSourceFailed {
		t.Fatalf("err = %v, want %s", err, CodeSourceFailed)
	}
	if e.Code.HTTPStatus() != 502 {
		t.Errorf("status = %d, want 502 (RetryRead)", e.Code.HTTPStatus())
	}

	// 未注册的类:EXEC_* 原样上浮,领域不化妆。
	_, err = runObserve(context.Background(), "network.test.missing", []string{})
	if err == nil {
		t.Fatal("unregistered class must fail")
	}
	if errors.As(err, &e) && e.Code == CodeSourceFailed {
		t.Errorf("EXEC_CLASS_UNREGISTERED must not be re-dressed as %s", CodeSourceFailed)
	}
}

// TestDefaultToolsResolution:DefaultTools 返回绝对路径或空(不返回
// 裸名字——运行时从不走 PATH)。
func TestDefaultToolsResolution(t *testing.T) {
	tools := DefaultTools()
	if tools.IP != "" && !strings.HasPrefix(tools.IP, "/") {
		t.Errorf("DefaultTools().IP = %q, want absolute path or empty", tools.IP)
	}
}

// TestHostSourceNetworkdFileControlledDirs(naslo-ptcm G):生效 .network
// 的读取面只开在 networkd 受控目录内——台账路径之外的任何请求(相对/
// 非规范化/目录外)typed CodeSourceFailed 拒绝。观察面不是任意文件读取
// 面;drop-in 写面(helper 词表门)落不进受控目录外的路径,两侧同一边界。
func TestHostSourceNetworkdFileControlledDirs(t *testing.T) {
	src := HostSource{}
	for name, path := range map[string]string{
		"relative":       "etc/systemd/network/10-x.network",
		"unclean":        "/etc/systemd/network/../network/10-x.network",
		"outside dirs":   "/etc/netplan/10.yaml",
		"arbitrary file": "/etc/shadow",
		"root-level":     "/10-x.network",
	} {
		if _, err := src.NetworkdFile(t.Context(), path); !errs.Is(err, CodeSourceFailed) {
			t.Errorf("%s (%q): err = %v, want typed %s", name, path, err, CodeSourceFailed)
		}
	}
}
