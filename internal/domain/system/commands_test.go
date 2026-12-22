package system

// 命令类钉测试(naslo-uty.1):注册面 + 参数形状纯校验 + argv 白名单
// + 确认门 + 退出码翻译。TestMain 用 fake 工具注册全套类:hostnamectl/
// timedatectl 是状态化假脚本(读回测试的假体,见 writeFakeTools),
// 其余腿用 /bin/true、/bin/false、/bin/cat——测试进程绝不执行真实的
// hostnamectl/timedatectl/shutdown;生产装配用 DefaultTools 的真实路径
// 注册同一组类名。

import (
	"context"
	"os"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

const (
	testTrue  = "/bin/true"
	testFalse = "/bin/false"
	testCat   = "/bin/cat" // 空 stdin:成功但零输出
	// ClassTestFailing 是"观察到的非零退出"专用测试类(生产注册表
	// 里没有这个键)。
	ClassTestFailing = "system.test.failing"
	// ClassTestEmpty 是"成功但空输出"专用测试类。
	ClassTestEmpty = "system.test.empty"
)

// 状态化假工具(写后必观察测试的假体):set 动词把值写进 <key>.state,
// show 动词原样读回;<key>.sabotage 标记使 set 报成功(exit 0)但不落
// 状态——「命令说成功,世界没变」的读回失败腿。
var (
	fakeToolsDir      string
	fakeHostnamectl   string
	fakeTimedatectl   string
	fakeHostnamectlSh = `#!/bin/sh
d=$(dirname "$0")
case "$1" in
set-hostname)
  if [ -e "$d/hostname.sabotage" ]; then exit 0; fi
  printf '%s\n' "$2" > "$d/hostname.state"
  ;;
hostname)
  if [ -f "$d/hostname.state" ]; then cat "$d/hostname.state"; fi
  ;;
esac
exit 0
`
	fakeTimedatectlSh = `#!/bin/sh
d=$(dirname "$0")
case "$1" in
set-timezone)
  if [ -e "$d/tz.sabotage" ]; then exit 0; fi
  printf 'Timezone=%s\n' "$2" > "$d/tz.state"
  ;;
set-ntp)
  if [ -e "$d/ntp.sabotage" ]; then exit 0; fi
  case "$2" in
  true)  printf 'NTP=yes\n' > "$d/ntp.state" ;;
  false) printf 'NTP=no\n'  > "$d/ntp.state" ;;
  esac
  ;;
show)
  case "$3" in
  Timezone)
    if [ -f "$d/tz.state" ]; then cat "$d/tz.state"; fi
    ;;
  NTP)
    if [ -f "$d/ntp.state" ]; then cat "$d/ntp.state"; fi
    ;;
  NTPSynchronized)
    if [ -f "$d/ntpsync.state" ]; then cat "$d/ntpsync.state"; fi
    ;;
  esac
  ;;
esac
exit 0
`
)

func TestMain(m *testing.M) {
	dir, err := os.MkdirTemp("", "naslo-system-fake-tools-")
	if err != nil {
		panic("TestMain: fake tools temp dir: " + err.Error())
	}
	fakeToolsDir = dir
	fakeHostnamectl = writeFakeTool("hostnamectl", fakeHostnamectlSh)
	fakeTimedatectl = writeFakeTool("timedatectl", fakeTimedatectlSh)
	// 注册面钉死在测试工具上:hostname/timedatectl 类绑状态化假脚本
	// (set 成功腿 + 读回腿都可观察),关机类绑 /bin/true,Reboot 刻意
	// 不注册——缺工具的宿主上该动作是 typed EXEC_CLASS_UNREGISTERED。
	names := RegisterCommandClasses(Tools{
		Hostnamectl: fakeHostnamectl,
		Timedatectl: fakeTimedatectl,
		Shutdown:    testTrue,
		// Reboot: "" —— 缺席 leg
	})
	if len(names) != 8 {
		panic("TestMain: expected 8 registered classes, got " + strings.Join(names, ","))
	}
	executil.Register(executil.Class{Name: ClassTestFailing, Bin: testFalse, Args: executil.ExactArgs(), Timeout: settingTimeout, CancelSafe: true})
	executil.Register(executil.Class{Name: ClassTestEmpty, Bin: testCat, Args: executil.ExactArgs(), Timeout: settingTimeout, CancelSafe: true})
	code := m.Run()
	_ = os.RemoveAll(dir)
	os.Exit(code)
}

// writeFakeTool 把 sh 假脚本落进 fakeToolsDir 并 chmod 0700,返回绝对路径。
func writeFakeTool(name, body string) string {
	p := dirJoin(fakeToolsDir, name)
	if err := os.WriteFile(p, []byte(body), 0o700); err != nil {
		panic("TestMain: write fake tool " + name + ": " + err.Error())
	}
	return p
}

// dirJoin 是测试文件侧的小路径拼接(避免 import path/filepath 仅为此)。
func dirJoin(dir, name string) string {
	if strings.HasSuffix(dir, "/") {
		return dir + name
	}
	return dir + "/" + name
}

// TestRegisteredClassShapes:注册表内容就是特权面契约——Bin/argv 形态/
// cancel-safety 逐类钉死。
func TestRegisteredClassShapes(t *testing.T) {
	cases := []struct {
		class      string
		wantBin    string
		wantCancel bool
	}{
		{ClassHostnameSet, fakeHostnamectl, true},
		{ClassHostnameShow, fakeHostnamectl, true},
		{ClassTimezoneSet, fakeTimedatectl, true},
		{ClassTimezoneShow, fakeTimedatectl, true},
		{ClassNTPSet, fakeTimedatectl, true},
		{ClassNTPShow, fakeTimedatectl, true},
		{ClassNTPEnabledShow, fakeTimedatectl, true},
		// 电源动作刻意非 cancel-safe:杀在半途的停机范围不可证明,
		// 被杀回答 EXEC_UNCERTAIN(docs/lessons/concurrency.md §3)。
		{ClassPowerOff, testTrue, false},
	}
	for _, tc := range cases {
		c, ok := executil.Lookup(tc.class)
		if !ok {
			t.Fatalf("class %s not registered", tc.class)
		}
		if c.Bin != tc.wantBin {
			t.Fatalf("class %s bin = %q, want %q", tc.class, c.Bin, tc.wantBin)
		}
		if c.CancelSafe != tc.wantCancel {
			t.Fatalf("class %s cancelSafe = %v, want %v", tc.class, c.CancelSafe, tc.wantCancel)
		}
	}
	// 未注册的工具 → 动作不进注册表(reboot leg):调用得到 typed
	// EXEC_CLASS_UNREGISTERED,不是 PATH 兜底。
	if _, ok := executil.Lookup(ClassReboot); ok {
		t.Fatal("reboot must stay unregistered in this test process (missing-tool leg)")
	}
	if _, err := executil.Run(context.Background(), ClassReboot, nil, nil); !errs.Is(err, executil.CodeClassUnregistered) {
		t.Fatalf("unregistered class err = %v, want EXEC_CLASS_UNREGISTERED", err)
	}
}

// TestArgvPolicies:argv 白名单逐形态钉死——一切形状偏差在 spawn 之前
// 拒绝(零副作用可证)。
func TestArgvPolicies(t *testing.T) {
	setClass, _ := executil.Lookup(ClassHostnameSet)
	for _, args := range [][]string{
		{},                                                     // 空 argv
		{"set-hostname"},                                       // 缺名字
		{"set-hostname", "ok", "extra"},                        // 多参数
		{"hostname", "ok"},                                     // 动词拼错
		{"set-hostname", "-rf"},                                // 选项伪装(前导 '-')
		{"set-hostname", ""},                                   // 空名
		{"set-hostname", "bad name"},                           // 空白
		{"set-hostname", "-leading-hyphen"},                    // 前导连字符
		{"set-hostname", "trailing-hyphen-"},                   // 尾随连字符
		{"set-hostname", strings.Repeat("a", 64)},              // 标签超 63
		{"set-hostname", "host;rm -rf /"},                      // 元字符
		{"set-hostname", "host\x00name"},                       // NUL
		{"set-hostname", strings.Repeat("label.", 90) + "end"}, // 总长超 253
	} {
		if err := setClass.Args(args); err == nil {
			t.Fatalf("hostname policy accepted %q", args)
		}
	}
	for _, args := range [][]string{
		{"set-hostname", "nas-01"},
		{"set-hostname", "nas.example.org"},
		{"set-hostname", "a"},
	} {
		if err := setClass.Args(args); err != nil {
			t.Fatalf("hostname policy rejected valid %q: %v", args, err)
		}
	}

	tzClass, _ := executil.Lookup(ClassTimezoneSet)
	for _, args := range [][]string{
		{},
		{"set-timezone"},
		{"set-timezone", ""},
		{"set-timezone", "-faked-flag"},
		{"set-timezone", "../etc/passwd"},    // 路径遍历
		{"set-timezone", "/etc/localtime"},   // 前导 '/'
		{"set-timezone", "Asia/Shanghai/"},   // 尾随 '/'(空段)
		{"set-timezone", "Asia//Shanghai"},   // 空段
		{"set-timezone", "Asia/Shanghai "},   // 尾随空白
		{"set-timezone", "Asia/Shanghai\nX"}, // 换行走私
		{"set-timezone", "Asia;rm -rf /"},    // 元字符
		{"timezone", "Asia/Shanghai"},        // 动词拼错
	} {
		if err := tzClass.Args(args); err == nil {
			t.Fatalf("timezone policy accepted %q", args)
		}
	}
	for _, args := range [][]string{
		{"set-timezone", "UTC"},
		{"set-timezone", "Asia/Shanghai"},
		{"set-timezone", "Etc/GMT+8"},
		{"set-timezone", "America/Argentina/ComodRivadavia"},
	} {
		if err := tzClass.Args(args); err != nil {
			t.Fatalf("timezone policy rejected valid %q: %v", args, err)
		}
	}

	ntpClass, _ := executil.Lookup(ClassNTPSet)
	for _, args := range [][]string{
		{}, {"set-ntp"}, {"set-ntp", "yes"}, {"set-ntp", "1"},
		{"set-ntp", "true", "extra"}, {"ntp", "true"},
	} {
		if err := ntpClass.Args(args); err == nil {
			t.Fatalf("ntp policy accepted %q (closed vocabulary is true/false only)", args)
		}
	}
	for _, args := range [][]string{{"set-ntp", "true"}, {"set-ntp", "false"}} {
		if err := ntpClass.Args(args); err != nil {
			t.Fatalf("ntp policy rejected %q: %v", args, err)
		}
	}
}

func TestSetHostnameTranslatesExitCode(t *testing.T) {
	resetFakeState(t)
	// 诚实假工具:set 落状态,exit 0 + 读回一致是成功形态。
	if err := SetHostname(context.Background(), "nas-01"); err != nil {
		t.Fatalf("SetHostname: %v", err)
	}
	// 参数形状在 spawn 前拒绝(argv 白名单),不落到退出码翻译。
	if err := SetHostname(context.Background(), "-nope"); !errs.Is(err, CodeSettingInvalid) {
		t.Fatalf("SetHostname(-nope) = %v, want SETTING_INVALID", err)
	}
}

func TestHostCommandExitCodeMapsToTypedFailure(t *testing.T) {
	// 观察到的非零退出(/bin/false)是 HOST_COMMAND_FAILED——与
	// EXEC_*"没观察到结局"分家(concurrency.md §3)。
	_, err := runChecked(context.Background(), ClassTestFailing, nil, "test failure leg")
	if !errs.Is(err, CodeHostCommandFailed) {
		t.Fatalf("failing class err = %v, want HOST_COMMAND_FAILED", err)
	}
}

func TestHostCommandEmptyOutputIsFailure(t *testing.T) {
	// 成功但零输出(/bin/cat):没有可用读数,typed 拒绝,不交空串
	// 给调用方猜。
	out, err := runChecked(context.Background(), ClassTestEmpty, nil, "empty leg")
	if err != nil {
		t.Fatalf("runChecked empty: %v", err)
	}
	if _, err := oneLine(ClassTestEmpty, out, "test"); !errs.Is(err, CodeHostCommandFailed) {
		t.Fatalf("empty output err = %v, want HOST_COMMAND_FAILED", err)
	}
}

func TestTimezoneDomainLegs(t *testing.T) {
	resetFakeState(t)
	// 形状过、tzdata 不在册:422 SETTING_INVALID,不发给 timedatectl。
	if err := SetTimezone(context.Background(), "Mars/Olympus_Mons"); !errs.Is(err, CodeSettingInvalid) {
		t.Fatalf("SetTimezone(bogus zone) = %v, want SETTING_INVALID", err)
	}
	// 形状与 tzdata 都过 → 成功(诚实假工具,读回一致)。
	if err := SetTimezone(context.Background(), "Asia/Shanghai"); err != nil {
		t.Fatalf("SetTimezone: %v", err)
	}
}

func TestPowerConfirmGate(t *testing.T) {
	// 关机/重启需要显式确认参数:未确认在领域层 typed 拒绝(428),
	// 命令不进注册表。
	if err := PowerOff(context.Background(), false); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("PowerOff(unconfirmed) = %v, want PRECONDITION_REQUIRED", err)
	}
	if err := Reboot(context.Background(), false); !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("Reboot(unconfirmed) = %v, want PRECONDITION_REQUIRED", err)
	}
	// 确认后:shutdown 类(/bin/true)成功;reboot 类未注册 →
	// EXEC_CLASS_UNREGISTERED(缺工具宿主上的如实拒绝)。
	if err := PowerOff(context.Background(), true); err != nil {
		t.Fatalf("PowerOff(confirmed): %v", err)
	}
	if err := Reboot(context.Background(), true); !errs.Is(err, executil.CodeClassUnregistered) {
		t.Fatalf("Reboot(confirmed) = %v, want EXEC_CLASS_UNREGISTERED", err)
	}
}

func TestReadbackParsers(t *testing.T) {
	// Hostname/Timezone/NTPSynchronized 的 stdout 解析:单行收敛、
	// 属性行前缀匹配、yes/no 封闭词表。
	if got, err := oneLine(ClassHostnameShow, "  nas-01\n", "hostname"); err != nil || got != "nas-01" {
		t.Fatalf("oneLine = %q, %v", got, err)
	}
	if _, err := oneLine(ClassHostnameShow, "  \n", "hostname"); !errs.Is(err, CodeHostCommandFailed) {
		t.Fatalf("blank output = %v, want HOST_COMMAND_FAILED", err)
	}
	if got, err := parseProperty(ClassTimezoneShow, "Timezone=Asia/Shanghai", "Timezone"); err != nil || got != "Asia/Shanghai" {
		t.Fatalf("parseProperty = %q, %v", got, err)
	}
	if _, err := parseProperty(ClassTimezoneShow, "NTPSynchronized=yes", "Timezone"); !errs.Is(err, CodeHostCommandFailed) {
		t.Fatalf("prefix mismatch = %v, want HOST_COMMAND_FAILED", err)
	}
}

func TestNTPSynchronizedYesNoVocabulary(t *testing.T) {
	resetFakeState(t)
	// 假工具答 "NTPSynchronized=true":既不是 yes 也不是 no——协议
	// 偏差,typed 拒绝,绝不猜布尔(解析先剥 "NTPSynchronized=" 前缀,
	// 剥完是 "true",词表外)。
	writeFakeState(t, "ntpsync.state", "NTPSynchronized=true\n")
	if _, err := NTPSynchronized(context.Background()); !errs.Is(err, CodeHostCommandFailed) {
		t.Fatalf("garbage NTPSynchronized reply = %v, want HOST_COMMAND_FAILED", err)
	}
}

func TestSetNTPValues(t *testing.T) {
	resetFakeState(t)
	if err := SetNTP(context.Background(), true); err != nil {
		t.Fatalf("SetNTP(true): %v", err)
	}
	if err := SetNTP(context.Background(), false); err != nil {
		t.Fatalf("SetNTP(false): %v", err)
	}
}

// TestDefaultToolsResolutionIsSafeOnDevHosts:DefaultTools 在缺工具
// 的开发机/CI 上返回空路径,注册面对应跳过;调用 typed
// EXEC_CLASS_UNREGISTERED——绝不 PATH 劫持,绝不 panic。
func TestDefaultToolsResolutionIsSafeOnDevHosts(t *testing.T) {
	tools := DefaultTools()
	for _, p := range []string{tools.Hostnamectl, tools.Timedatectl, tools.Shutdown, tools.Reboot} {
		if p != "" && !strings.HasPrefix(p, "/") {
			t.Fatalf("DefaultTools returned relative path %q", p)
		}
	}
	// 任何未解析的工具,其动作类调用都是 typed 拒绝——由
	// TestPowerConfirmGate/Reboot 腿代表钉住。
	if tools.Reboot != "" {
		t.Log("reboot tool present; Reboot's success leg is exercised by production assembly")
	}
}
