package helper

// actions_service_test.go — svc 动作族钉测（naslo-50r：按 init 分派的三
// 套词形）：
//   - 词形门逐条（systemd unit 名 / OpenRC·runit 裸服务名，拒绝 token 封闭）；
//   - argv 唯一拼写来源（systemctl 动词在前 vs rc-service 服务在前的词序
//     反差是分派的存在理由，逐字钉死；enable/disable 的 ln/rm 词形同钉）；
//   - init 探测分派注册（canned detector——测试永不依赖真宿主的 init）；
//   - 注册边界（探测不出=整族不注册；组内工具缺席=该组不注册）；
//   - 状态读回解析（testdata 样本 = 2026-10-08 OpenRC Alpine 3.22.6 /
//     runit Void 实机逐字采）与 AcceptExits 事实退出码表。
// 本包不执行 spawn——结算在消费方重观察（systemd=providers/native 的
// is-active；OpenRC/runit=本族 svc.unit.status 读回）。

import (
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// fakeSvcTool 在临时目录造一个可执行的假工具（注册期 resolveTool 只看绝
// 对路径+常规文件+执行位；spawn 由 cmd/nas-helper 注入）。与 server_test
// 的 fakeTool（带 dir 形参）同名异形，故此处独立命名。
func fakeSvcTool(t *testing.T, name string) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), name)
	if err := os.WriteFile(path, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
		t.Fatalf("write fake %s: %v", name, err)
	}
	return path
}

func fakeSystemctl(t *testing.T) string { return fakeSvcTool(t, "systemctl") }

// cannedDetect 返回恒定探测结果的 InitDetector。
func cannedDetect(kind InitKind) InitDetector {
	return func() InitKind { return kind }
}

// TestValidateUnitName:systemd unit 名词形门逐条钉死（合法形状含模板实
// 例与点分版本；非法形状含越预算/flag 形/非 service 型/路径段/转义形/
// 元字符）。
func TestValidateUnitName(t *testing.T) {
	good := []string{
		"mpd.service", "ssh.service", "condor@kong.service",
		"systemd-journald.service", "a.service", "user@1000.service",
		"php8.2-fpm.service", "my_app-name:x.service",
	}
	for _, u := range good {
		if err := ValidateUnitName(u); err != nil {
			t.Fatalf("ValidateUnitName(%q) = %v, want ok", u, err)
		}
	}
	bad := []string{
		"",                                    // 空
		strings.Repeat("a", 250) + ".service", // 越 256 字节预算
		".hidden.service",                     // 前导 '.'
		"-flag.service",                       // flag 形
		"@template.service",                   // 模板裸名
		"no-suffix",                           // 不是 service 型
		"x.timer",                             // timer/socket/mount 不在词表
		"x.mount",
		"x.socket",
		"with space.service",   // 空白
		"with/slash.service",   // 路径段
		"..service",            // 形如点段
		"esc\\x2daped.service", // 转义形（字母表外）
		"semi;colon.service",   // 元字符
		"dollar$.service",      // 元字符
	}
	for _, u := range bad {
		err := ValidateUnitName(u)
		if err == nil {
			t.Fatalf("ValidateUnitName(%q) = nil, want refusal", u)
		}
		assertGateRefusal(t, err, ReasonSvcUnitNameInvalid)
	}
}

// TestValidateBareServiceName:OpenRC/runit 裸服务名词形门（/etc/init.d
// 文件名与 /etc/sv 目录名的共同敌意输入面；无 .service 后缀要求）。
func TestValidateBareServiceName(t *testing.T) {
	good := []string{
		"sshd", "crond", "nginx", "php-fpm8.2", "my_svc-name:x",
		"qemu-guest-agent", "a",
	}
	for _, n := range good {
		if err := ValidateOpenRCServiceName(n); err != nil {
			t.Fatalf("ValidateOpenRCServiceName(%q) = %v, want ok", n, err)
		}
		if err := ValidateRunitServiceName(n); err != nil {
			t.Fatalf("ValidateRunitServiceName(%q) = %v, want ok", n, err)
		}
	}
	bad := []string{
		"",                       // 空
		strings.Repeat("a", 256), // 越 NAME_MAX
		".hidden",                // 前导 '.'
		"-flag",                  // flag 形
		"..",                     // 点段
		"with space",             // 空白
		"with/slash",             // 路径段（enable/disable 拼路径的逃逸面）
		"with@at",                // '@' 是 systemd 模板语法位，裸名词表外
		"semi;colon",             // 元字符
		"dollar$",
	}
	// 注：「sshd.service」这样的点分名在裸名词表内（'.' 是合法文件名字
	// 符——php-fpm8.2 同类）；词形门管安全不管风格，宿主上不存在该名字
	// 由 init 工具的观察拒绝如实呈现。
	for _, n := range bad {
		if err := ValidateOpenRCServiceName(n); err == nil {
			t.Fatalf("ValidateOpenRCServiceName(%q) = nil, want refusal", n)
		} else {
			assertGateRefusal(t, err, ReasonSvcUnitNameInvalid)
		}
		if err := ValidateRunitServiceName(n); err == nil {
			t.Fatalf("ValidateRunitServiceName(%q) = nil, want refusal", n)
		}
	}
}

// TestServiceFamilySystemdArgs:systemctl 词形组 argv 唯一拼写来源——
// 动词在前、unit 单值；start/stop 与 naslo-lim.6 既有拼写逐字一致（零
// 回归锚）。
func TestServiceFamilySystemdArgs(t *testing.T) {
	if got := SvcUnitStartArgs("mpd.service"); !reflect.DeepEqual(got, []string{"start", "mpd.service"}) {
		t.Fatalf("start args = %q", got)
	}
	if got := SvcUnitStopArgs("mpd.service"); !reflect.DeepEqual(got, []string{"stop", "mpd.service"}) {
		t.Fatalf("stop args = %q", got)
	}
	if got := SvcUnitRestartArgs("mpd.service"); !reflect.DeepEqual(got, []string{"restart", "mpd.service"}) {
		t.Fatalf("restart args = %q", got)
	}
	if got := SvcUnitReloadArgs("mpd.service"); !reflect.DeepEqual(got, []string{"reload", "mpd.service"}) {
		t.Fatalf("reload args = %q", got)
	}
	if got := SvcUnitEnableArgs("mpd.service"); !reflect.DeepEqual(got, []string{"enable", "mpd.service"}) {
		t.Fatalf("enable args = %q", got)
	}
	if got := SvcUnitDisableArgs("mpd.service"); !reflect.DeepEqual(got, []string{"disable", "mpd.service"}) {
		t.Fatalf("disable args = %q", got)
	}
}

// TestServiceFamilyDialectArgs:OpenRC 与 runit 词形组 argv——rc-service
// 的「服务在前、动词在后」词序与 systemctl 相反（实机钉）；runit 的
// enable/disable 是软链进出固定目录（ln -sfn / rm -f）。
func TestServiceFamilyDialectArgs(t *testing.T) {
	if got := SvcOpenRCStartArgs("sshd"); !reflect.DeepEqual(got, []string{"sshd", "start"}) {
		t.Fatalf("openrc start args = %q", got)
	}
	if got := SvcOpenRCStopArgs("sshd"); !reflect.DeepEqual(got, []string{"sshd", "stop"}) {
		t.Fatalf("openrc stop args = %q", got)
	}
	if got := SvcOpenRCRestartArgs("sshd"); !reflect.DeepEqual(got, []string{"sshd", "restart"}) {
		t.Fatalf("openrc restart args = %q", got)
	}
	if got := SvcOpenRCReloadArgs("sshd"); !reflect.DeepEqual(got, []string{"sshd", "reload"}) {
		t.Fatalf("openrc reload args = %q", got)
	}
	if got := SvcOpenRCStatusArgs("sshd"); !reflect.DeepEqual(got, []string{"sshd", "status"}) {
		t.Fatalf("openrc status args = %q", got)
	}
	if got := SvcOpenRCEnableArgs("sshd"); !reflect.DeepEqual(got, []string{"add", "sshd", "default"}) {
		t.Fatalf("openrc enable args = %q", got)
	}
	if got := SvcOpenRCDisableArgs("sshd"); !reflect.DeepEqual(got, []string{"del", "sshd", "default"}) {
		t.Fatalf("openrc disable args = %q", got)
	}
	if got := SvcOpenRCListArgs(); !reflect.DeepEqual(got, []string{"--all"}) {
		t.Fatalf("openrc list args = %q", got)
	}

	if got := SvcRunitStartArgs("/var/service/sshd"); !reflect.DeepEqual(got, []string{"start", "/var/service/sshd"}) {
		t.Fatalf("runit start args = %q", got)
	}
	if got := SvcRunitStopArgs("/var/service/sshd"); !reflect.DeepEqual(got, []string{"stop", "/var/service/sshd"}) {
		t.Fatalf("runit stop args = %q", got)
	}
	if got := SvcRunitRestartArgs("/var/service/sshd"); !reflect.DeepEqual(got, []string{"restart", "/var/service/sshd"}) {
		t.Fatalf("runit restart args = %q", got)
	}
	if got := SvcRunitStatusArgs("/var/service/sshd"); !reflect.DeepEqual(got, []string{"status", "/var/service/sshd"}) {
		t.Fatalf("runit status args = %q", got)
	}
	if got := SvcRunitEnableArgs("/etc/sv/sshd", "/var/service/sshd"); !reflect.DeepEqual(got, []string{"-sfn", "/etc/sv/sshd", "/var/service/sshd"}) {
		t.Fatalf("runit enable args = %q", got)
	}
	if got := SvcRunitDisableArgs("/var/service/sshd"); !reflect.DeepEqual(got, []string{"-f", "/var/service/sshd"}) {
		t.Fatalf("runit disable args = %q", got)
	}
	if got := SvcRunitServiceDir("/var/service", "sshd"); got != "/var/service/sshd" {
		t.Fatalf("runit service dir join = %q", got)
	}
}

// TestRegisterServiceFamilyDispatch:init 探测分派注册（canned detector）
// 与注册边界。
func TestRegisterServiceFamilyDispatch(t *testing.T) {
	// 探测不出：整族不注册——即使工具齐备（不默认 systemd）。
	r := NewRegistry()
	registered, err := r.RegisterServiceFamilyDetect(ServiceTools{
		SystemctlTool: fakeSystemctl(t),
	}, cannedDetect(InitUnknown))
	if err != nil || registered != nil {
		t.Fatalf("unknown init family = %v (%v), want none", registered, err)
	}
	if len(r.Types()) != 0 {
		t.Fatalf("unknown init must register nothing, got %v", r.Types())
	}

	// systemd：六动词注册；start/stop 计划形状与 naslo-lim.6 零漂移。
	bin := fakeSystemctl(t)
	r = NewRegistry()
	registered, err = r.RegisterServiceFamilyDetect(ServiceTools{SystemctlTool: bin}, cannedDetect(InitSystemd))
	if err != nil || len(registered) != 6 {
		t.Fatalf("systemd family = %v (%v), want 6 verbs", registered, err)
	}
	entry, ok := r.lookup(ActionSvcUnitStart)
	if !ok {
		t.Fatal("svc.unit.start must be registered (systemd)")
	}
	eff, err := entry.prepare([]byte(`{"unit":"mpd.service"}`))
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if eff.spawn == nil || eff.spawn.Tool != bin ||
		!reflect.DeepEqual(eff.spawn.Args, []string{"start", "mpd.service"}) {
		t.Fatalf("systemd start spawn = %+v", eff.spawn)
	}
	if eff.spawn.Timeout != svcFamilyTimeout {
		t.Fatalf("spawn timeout = %v, want %v", eff.spawn.Timeout, svcFamilyTimeout)
	}
	if _, err := entry.prepare([]byte(`{"unit":"x.timer"}`)); err == nil {
		t.Fatal("a non-service unit must be refused at the word gate")
	}
	// enable/disable 在 systemd 词形组内。
	if _, ok := r.lookup(ActionSvcUnitEnable); !ok {
		t.Fatal("svc.unit.enable must be registered (systemd)")
	}
	// systemd 宿主上 status/list 不注册（单一结算面纪律）。
	if _, ok := r.lookup(ActionSvcUnitStatus); ok {
		t.Fatal("svc.unit.status must NOT be registered for systemd (settlement face is nasd-side)")
	}
	if _, ok := r.lookup(ActionSvcUnitList); ok {
		t.Fatal("svc.unit.list must NOT be registered for systemd (discovery face is nasd-side)")
	}

	// OpenRC：三工具三词组。rc-service 组含只读 status（AcceptExits）。
	rcSvc, rcUpd, rcStat := fakeSvcTool(t, "rc-service"), fakeSvcTool(t, "rc-update"), fakeSvcTool(t, "rc-status")
	r = NewRegistry()
	registered, err = r.RegisterServiceFamilyDetect(ServiceTools{
		RcServiceTool: rcSvc, RcUpdateTool: rcUpd, RcStatusTool: rcStat,
	}, cannedDetect(InitOpenRC))
	if err != nil || len(registered) != 8 {
		t.Fatalf("openrc family = %v (%v), want 8 actions", registered, err)
	}
	entry, ok = r.lookup(ActionSvcUnitStatus)
	if !ok {
		t.Fatal("svc.unit.status must be registered (openrc)")
	}
	eff, err = entry.prepare([]byte(`{"unit":"sshd"}`))
	if err != nil {
		t.Fatalf("openrc status prepare: %v", err)
	}
	if eff.spawn == nil || eff.spawn.Read == nil || eff.spawn.Read.Parse == nil {
		t.Fatalf("openrc status spawn = %+v, want a Read face", eff.spawn)
	}
	if !eff.spawn.Read.acceptsExit(3) || !eff.spawn.Read.acceptsExit(32) {
		t.Fatal("openrc status read must accept the pinned fact exits 3 (stopped) and 32 (crashed)")
	}
	if eff.spawn.Read.acceptsExit(1) {
		t.Fatal("openrc status read must not accept exit 1 (observed failure)")
	}
	if eff.spawn.Timeout != svcReadTimeout {
		t.Fatalf("status timeout = %v, want %v", eff.spawn.Timeout, svcReadTimeout)
	}
	if !reflect.DeepEqual(eff.spawn.Args, []string{"sshd", "status"}) {
		t.Fatalf("openrc status argv = %q", eff.spawn.Args)
	}
	// 读回结果携带 payload 的服务名。
	res, perr := eff.spawn.Read.Parse(" * status: started\n")
	if perr != nil {
		t.Fatalf("openrc status parse: %v", perr)
	}
	if got, ok := res.(SvcStatusResult); !ok || got.Unit != "sshd" || got.Word != "started" || !got.Known {
		t.Fatalf("openrc status parse result = %+v (%T)", res, res)
	}

	// 部分注册：只有 rc-update → 只 enable/disable（诚实缺席）。
	r = NewRegistry()
	registered, err = r.RegisterServiceFamilyDetect(ServiceTools{
		RcUpdateTool: rcUpd,
	}, cannedDetect(InitOpenRC))
	if err != nil || !reflect.DeepEqual(registered, []string{ActionSvcUnitEnable, ActionSvcUnitDisable}) {
		t.Fatalf("openrc rc-update-only family = %v (%v)", registered, err)
	}

	// runit：sv 组 + ln/rm 组 + 目录直读 list（目录根用真实存在的临时
	// 目录——list 注册面核对目录在场）。
	svBin, lnBin, rmBin := fakeSvcTool(t, "sv"), fakeSvcTool(t, "ln"), fakeSvcTool(t, "rm")
	r = NewRegistry()
	rSvcDir := t.TempDir()
	registered, err = r.RegisterServiceFamilyDetect(ServiceTools{
		SvTool: svBin, LnTool: lnBin, RmTool: rmBin,
		RunitServiceDir: rSvcDir,
	}, cannedDetect(InitRunit))
	if err != nil || len(registered) != 7 {
		t.Fatalf("runit family = %v (%v), want 7 actions", registered, err)
	}
	entry, ok = r.lookup(ActionSvcUnitEnable)
	if !ok {
		t.Fatal("svc.unit.enable must be registered (runit)")
	}
	eff, err = entry.prepare([]byte(`{"unit":"sshd"}`))
	if err != nil {
		t.Fatalf("runit enable prepare: %v", err)
	}
	// 目标根来自配置的 RunitServiceDir（临时目录），源根走默认 /etc/sv。
	if eff.spawn == nil || !reflect.DeepEqual(eff.spawn.Args,
		[]string{"-sfn", "/etc/sv/sshd", rSvcDir + "/sshd"}) {
		t.Fatalf("runit enable spawn = %+v", eff.spawn)
	}
	// reload 在 runit 词形组不注册（sv 无统一 reload 语义——诚实收窄）。
	if _, ok := r.lookup(ActionSvcUnitReload); ok {
		t.Fatal("svc.unit.reload must NOT be registered for runit (no uniform sv reload)")
	}
	// list 是进程内直做（无 spawn）。
	entry, ok = r.lookup(ActionSvcUnitList)
	if !ok {
		t.Fatal("svc.unit.list must be registered (runit)")
	}
	eff, err = entry.prepare([]byte(`{}`))
	if err != nil {
		t.Fatalf("runit list prepare: %v", err)
	}
	if eff.spawn != nil || eff.direct == nil {
		t.Fatalf("runit list effect = %+v, want direct", eff)
	}

	// runit 服务目录缺席：list 不注册。
	r = NewRegistry()
	registered, err = r.RegisterServiceFamilyDetect(ServiceTools{
		SvTool: svBin, LnTool: lnBin, RmTool: rmBin,
		RunitServiceDir: filepath.Join(t.TempDir(), "absent"),
	}, cannedDetect(InitRunit))
	if err != nil || len(registered) != 6 {
		t.Fatalf("runit family without service dir = %v (%v), want 6", registered, err)
	}

	// 相对工具路径：配置形状错误，boot 拒绝。
	r = NewRegistry()
	if _, err := r.RegisterServiceFamilyDetect(ServiceTools{
		SystemctlTool: "systemctl",
	}, cannedDetect(InitSystemd)); err == nil {
		t.Fatal("a relative tool path must be a boot rejection")
	}
}

// TestReadParseAcceptExits:AcceptExits 机制（nil=既有语义零漂移）。
func TestReadParseAcceptExits(t *testing.T) {
	var nilRead *readParse
	if nilRead.acceptsExit(3) {
		t.Fatal("nil readParse must accept no exit")
	}
	rp := &readParse{AcceptExits: []int{3, 32}}
	if !rp.acceptsExit(3) || !rp.acceptsExit(32) || rp.acceptsExit(0) || rp.acceptsExit(1) {
		t.Fatal("AcceptExits membership is wrong")
	}
}

// mustReadTestdata 读 testdata 实机样本（2026-10-08 逐字采）。
func mustReadTestdata(t *testing.T, rel string) string {
	t.Helper()
	b, err := os.ReadFile(filepath.Join("testdata", "svc", rel))
	if err != nil {
		t.Fatalf("read testdata %s: %v", rel, err)
	}
	return string(b)
}

// TestParseSvcOpenRCStatus:实机样本逐字钉（started/stopped/crashed 已
// 知词；词表外如实 Known=false；非 status 形状 = typed 读失败）。
func TestParseSvcOpenRCStatus(t *testing.T) {
	for _, tc := range []struct {
		file  string
		word  string
		known bool
	}{
		{"openrc/status-started.txt", "started", true},
		{"openrc/status-stopped.txt", "stopped", true},
		{"openrc/status-crashed.txt", "crashed", true},
	} {
		res, err := ParseSvcOpenRCStatus("sshd", mustReadTestdata(t, tc.file))
		if err != nil {
			t.Fatalf("parse %s: %v", tc.file, err)
		}
		if res.Unit != "sshd" || res.Word != tc.word || res.Known != tc.known {
			t.Fatalf("parse %s = %+v, want word=%q known=%v", tc.file, res, tc.word, tc.known)
		}
	}
	// 不存在服务的输出没有 "status: <word>" 形（此通道在真流程里是
	// INVOCATION_FAILED——exit 1 不在事实表；解析面单独钉形状拒绝）。
	if _, err := ParseSvcOpenRCStatus("no-such-svc", mustReadTestdata(t, "openrc/status-nonexistent.txt")); err == nil {
		t.Fatal("nonexistent-service output must fail the promised shape")
	}
	// 词表外：Known=false 如实呈现，不猜。
	res, err := ParseSvcOpenRCStatus("x", " * status: somenewword\n")
	if err != nil || res.Word != "somenewword" || res.Known {
		t.Fatalf("out-of-vocabulary word = %+v (%v), want verbatim Known=false", res, err)
	}
	// 多词状态词拒收。
	if _, err := ParseSvcOpenRCStatus("x", " * status: two words\n"); err == nil {
		t.Fatal("multi-word status must be refused")
	}
}

// TestParseSvcRunitStatus:实机样本逐字钉（run/down 都 exit 0——事实全
// 在 stdout；fail 形 = 词表外如实 Known=false）。
func TestParseSvcRunitStatus(t *testing.T) {
	res, err := ParseSvcRunitStatus("naslo-pin", mustReadTestdata(t, "runit/status-run.txt"))
	if err != nil || res.Word != "run" || !res.Known || res.Unit != "naslo-pin" {
		t.Fatalf("runit run parse = %+v (%v)", res, err)
	}
	res, err = ParseSvcRunitStatus("naslo-pin", mustReadTestdata(t, "runit/status-down.txt"))
	if err != nil || res.Word != "down" || !res.Known {
		t.Fatalf("runit down parse = %+v (%v)", res, err)
	}
	// fail 形（不存在服务的输出；真流程里 exit 1 折 INVOCATION_FAILED，
	// 解析面钉词表外如实）。
	res, err = ParseSvcRunitStatus("no-such", mustReadTestdata(t, "runit/status-nonexistent.txt"))
	if err != nil || res.Word != "fail" || res.Known {
		t.Fatalf("runit fail parse = %+v (%v), want verbatim Known=false", res, err)
	}
	if _, err := ParseSvcRunitStatus("x", "garbage without colon\n"); err == nil {
		t.Fatal("a line without a state word must be refused")
	}
}

// TestParseSvcOpenRCList:rc-status --all 实机全量样本（testdata = Alpine
// 3.22.6 逐字采，含 Dynamic Runlevel 节）解析钉。
func TestParseSvcOpenRCList(t *testing.T) {
	res, err := ParseSvcOpenRCList(mustReadTestdata(t, "openrc/rc-status-all.txt"))
	if err != nil {
		t.Fatalf("parse rc-status --all: %v", err)
	}
	if len(res.Units) == 0 {
		t.Fatal("list must not be empty")
	}
	// 确定性升序。
	for i := 1; i < len(res.Units); i++ {
		if res.Units[i-1].Name > res.Units[i].Name {
			t.Fatalf("list not sorted: %q > %q", res.Units[i-1].Name, res.Units[i].Name)
		}
	}
	// 逐字抽查：名字、状态词（含括号内衬空格的实形）、runlevel 节。
	want := map[string]struct {
		word     string
		runlevel string
	}{
		"sshd":      {"started", "default"},
		"savecache": {"stopped", "shutdown"},
		"sysfs":     {"started", "needed/wanted"},
		"mount-ro":  {"stopped", "shutdown"},
		"devfs":     {"started", "sysinit"},
	}
	for name, w := range want {
		found := false
		for _, u := range res.Units {
			if u.Name == name {
				found = true
				if u.Word != w.word || u.Runlevel != w.runlevel {
					t.Fatalf("entry %s = {%s %s}, want {%s %s}", name, u.Word, u.Runlevel, w.word, w.runlevel)
				}
			}
		}
		if !found {
			t.Fatalf("entry %s missing from parsed list", name)
		}
	}
	// '*' 前缀的进行时装饰行（实机词形：依赖缓存失新）按装饰跳过。
	res2, err := ParseSvcOpenRCList("* Caching service dependencies ... [ ok ]\nRunlevel: default\n sshd  [  started  ]\n")
	if err != nil || len(res2.Units) != 1 || res2.Units[0].Name != "sshd" {
		t.Fatalf("decoration skip = %+v (%v)", res2, err)
	}
	// 其余不合形状的行 = typed 读失败（不猜）。
	if _, err := ParseSvcOpenRCList("Runlevel: default\nsomething without brackets\n"); err == nil {
		t.Fatal("a non-entry line must fail the promised shape")
	}
}

// TestListRunitServices:进程内直做的服务目录枚举（词形门收口 + 升序 +
// 空集归一）。
func TestListRunitServices(t *testing.T) {
	dir := t.TempDir()
	for _, name := range []string{"sshd", "agetty-ttyS0", "dhcpcd"} {
		if err := os.MkdirAll(filepath.Join(dir, name), 0o755); err != nil {
			t.Fatal(err)
		}
	}
	orig := runitListDir
	t.Cleanup(func() { runitListDir = orig })
	runitListDir = func(string) ([]os.DirEntry, error) {
		return os.ReadDir(dir)
	}
	res, err := listRunitServices(dir)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	var names []string
	for _, u := range res.Units {
		names = append(names, u.Name)
	}
	if !reflect.DeepEqual(names, []string{"agetty-ttyS0", "dhcpcd", "sshd"}) {
		t.Fatalf("runit list = %v, want sorted entries", names)
	}
	// 读失败：typed INVOCATION_FAILED + STATE_UNREADABLE reason token。
	runitListDir = func(string) ([]os.DirEntry, error) {
		return nil, os.ErrPermission
	}
	_, err = listRunitServices(dir)
	var e *errs.Error
	if err == nil || !errors.As(err, &e) || e.Code != CodeInvocationFailed || e.Details["reason"] != ReasonStateUnreadable {
		t.Fatalf("unreadable dir = %v, want INVOCATION_FAILED with %s reason", err, ReasonStateUnreadable)
	}
	// 空目录：空集归一（诚实缺席，不是 null）。
	runitListDir = func(string) ([]os.DirEntry, error) { return nil, nil }
	res, err = listRunitServices(dir)
	if err != nil || res.Units == nil || len(res.Units) != 0 {
		t.Fatalf("empty dir = %+v (%v), want empty non-nil slice", res, err)
	}
}
