package helper_test

// actions_smb_instance_parity_test.go — 跨包词形同一性钉(naslo-b26o):
// helper 实例面动作的 spawn argv 必须与 providers/smb 的 executil 命令
// 类构建器逐字同形(同一 argv 词形在两个包各持一份——smb→helper 的包
// 方向不允许反向 import,同一性在这里对照钉死);helper 建树词表必须与渲
// 染器 StateDir 发射的六目录 pin 同源(建树缺席 = 内容门 EvalSymlinks
// 拒绝 = 配置写不落地);helper 实例族内容门的白名单键表必须与渲染器
// managedGlobal/managedShare 的发射键集逐字同源(naslo-lx95:渲染器产物
// 必须过门,键集合双向对照)。
//
// 外部测试包:import naslo/internal/providers/smb 不构成 import 环
// (smb 依赖 helper,helper_test 依赖 smb)。

import (
	"os"
	"path/filepath"
	"sort"
	"strings"
	"testing"

	"naslo/internal/helper"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/smb"
)

// parityTestTree 建一棵与部署同词形的临时实例树。
func parityTestTree(t *testing.T) string {
	t.Helper()
	root := filepath.Join(t.TempDir(), "smb")
	if err := os.MkdirAll(root, 0o750); err != nil {
		t.Fatalf("mkdir root: %v", err)
	}
	for _, sub := range []string{"lock", "state", "cache", "pid", "private", "ncalrpc"} {
		if err := os.MkdirAll(filepath.Join(root, "state", sub), 0o700); err != nil {
			t.Fatalf("mkdir %s: %v", sub, err)
		}
	}
	if err := os.MkdirAll(filepath.Join(root, "log"), 0o700); err != nil {
		t.Fatalf("mkdir log: %v", err)
	}
	return root
}

// paritySpawnArgs 经注册表导出的 argv 构建器取 spawn 词形(注册与构建器
// 同源;跨包对照见下)。
func paritySpawnArgs(t *testing.T, action, configPath, share string) []string {
	t.Helper()
	switch action {
	case helper.ActionSMBReload:
		return helper.SMBReloadArgs(configPath)
	case helper.ActionSMBShareClose:
		return helper.SMBCloseShareArgs(configPath, share)
	case helper.ActionSMBStatus:
		return helper.SMBStatusArgs(configPath)
	case helper.ActionSMBTestparm:
		return helper.SMBTestparmArgs(configPath)
	}
	t.Fatalf("unknown action %q", action)
	return nil
}

// TestSMBCtrlArgvParityWithProviders:helper 的 reload/close-share/status
// argv 与 smb 包构建器逐字同形(总线定位路径唯一来源 = 受管配置路径)。
func TestSMBCtrlArgvParityWithProviders(t *testing.T) {
	root := parityTestTree(t)
	configPath := filepath.Join(root, "smb.conf")

	if got, want := paritySpawnArgs(t, helper.ActionSMBReload, configPath, ""),
		smb.SmbcontrolReloadArgs(configPath); !equalArgv(got, want) {
		t.Fatalf("reload argv = %v, want %v (smb.SmbcontrolReloadArgs)", got, want)
	}
	if got, want := paritySpawnArgs(t, helper.ActionSMBShareClose, configPath, "documents"),
		smb.SmbcontrolCloseShareArgs(configPath, "documents"); !equalArgv(got, want) {
		t.Fatalf("close-share argv = %v, want %v (smb.SmbcontrolCloseShareArgs)", got, want)
	}
	if got, want := paritySpawnArgs(t, helper.ActionSMBStatus, configPath, ""),
		smb.SmbstatusJSONArgs(configPath); !equalArgv(got, want) {
		t.Fatalf("status argv = %v, want %v (smb.SmbstatusJSONArgs)", got, want)
	}
	if got, want := paritySpawnArgs(t, helper.ActionSMBTestparm, configPath, ""),
		smb.TestparmArgs(configPath); !equalArgv(got, want) {
		t.Fatalf("testparm argv = %v, want %v (smb.TestparmArgs)", got, want)
	}
}

// TestSMBStateInitTreeMatchesRendererPin:渲染器在 StateDir=<root>/state
// 下发射的六目录 pin 必须逐字落在 helper 建树动作创建的目录上(建树与渲
// 射互不漂移);渲染产物还必须通过配置写的内容门(六目录 EvalSymlinks 在
// 根内)。
func TestSMBStateInitTreeMatchesRendererPin(t *testing.T) {
	root := parityTestTree(t)
	stateDir := filepath.Join(root, "state")
	in := smb.RenderInput{
		InstanceUID: instance.MintUID(),
		Shares: []smb.ShareSpec{{
			Name: "media", Path: "/srv/spaces/vault/media", Visible: true,
			ACLMode: smb.ACLNative,
			Access:  []smb.PrincipalAccess{{Username: "boss", Access: "RW"}},
		}},
		Endpoints:         []smb.Endpoint{{Address: "127.0.0.1", Port: 445}},
		RequireEncryption: true,
		StateDir:          stateDir,
	}
	art, err := smb.Render(in)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	for _, sub := range []string{"lock", "state", "cache", "pid", "private", "ncalrpc"} {
		want := filepath.Join(stateDir, sub)
		if !strings.Contains(art.Body, want+"\n") {
			t.Fatalf("rendered config does not pin %s:\n%s", want, art.Body)
		}
		if fi, err := os.Stat(want); err != nil || !fi.IsDir() {
			t.Fatalf("helper state tree does not create %s (stat err %v): the content gate's EvalSymlinks leg would refuse every config write", want, err)
		}
	}
}

func equalArgv(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// TestRendererOutputPassesSMBInstanceConfigGate(naslo-lx95,镜像领域侧
// TestTimedScriptPassesHelperScheduleGate 的双向钉测):渲染器产物必须过
// helper 实例族的内容白名单门,且两侧键集合逐字对照——渲染器加键而
// helper 键表没跟(渲染产物被拒 = Manager 配置写全断),或 helper 键表多
// 出渲染器永不发射的键(白名单静默放宽),都在这里红。样本撑齐全部条件
// 发射键:StateDir(server role+六目录)、RequireEncryption(smb encrypt)、
// Endpoints(interfaces/bind interfaces only/smb ports)、Disabled share
// (available)、RW/RO/DENY 行(write list/valid users/invalid users)、
// guest share(guest ok)与三档 ACL 模式。
func TestRendererOutputPassesSMBInstanceConfigGate(t *testing.T) {
	root := parityTestTree(t)
	in := smb.RenderInput{
		InstanceUID: instance.MintUID(),
		Shares: []smb.ShareSpec{
			{
				Name: "media", Path: "/srv/spaces/vault/media", Visible: true,
				ACLMode: smb.ACLNative,
				Access: []smb.PrincipalAccess{
					{Username: "boss", Access: "RW"},
					{Username: "reader", Access: "RO"},
					{Username: "ghost", Access: "DENY"},
				},
			},
			{
				Name: "archive", Path: "/srv/spaces/vault/archive", GuestOK: true,
				ACLMode: smb.ACLPOSIXPortable, Disabled: true,
				Access: []smb.PrincipalAccess{{Username: "boss", Access: "RW"}},
			},
			{
				Name: "windows", Path: "/srv/spaces/vault/windows",
				ACLMode: smb.ACLWindowsACL,
				Access:  []smb.PrincipalAccess{{Username: "boss", Access: "RO"}},
			},
		},
		Endpoints:         []smb.Endpoint{{Address: "127.0.0.1", Port: 445}},
		RequireEncryption: true,
		StateDir:          filepath.Join(root, "state"),
	}
	art, err := smb.Render(in)
	if err != nil {
		t.Fatalf("render: %v", err)
	}
	if err := helper.ValidateSMBInstanceConfigContent(root, []byte(art.Body)); err != nil {
		t.Fatalf("renderer output must pass the helper instance config gate: %v\nbody:\n%s", err, art.Body)
	}
	// 两侧键集合逐字对照(双向集合相等,不只包含)。
	gotGlobal, gotShare := renderedKeySets(t, art.Body)
	if !sameStringSet(gotGlobal, helper.SMBInstanceGlobalKeys) {
		t.Fatalf("global-section key drift: renderer emits %v, helper whitelist holds %v",
			gotGlobal, helper.SMBInstanceGlobalKeys)
	}
	if !sameStringSet(gotShare, helper.SMBInstanceShareKeys) {
		t.Fatalf("share-section key drift: renderer emits %v, helper whitelist holds %v",
			gotShare, helper.SMBInstanceShareKeys)
	}
	// 词表外改一行即拒:门不是摆设(root preexec 是本票的攻击形状)。
	tampered := strings.Replace(art.Body, "  read only = yes\n", "  root preexec = /tmp/x.sh\n", 1)
	if !strings.Contains(tampered, "root preexec") {
		t.Fatal("tamper target line (read only) was not present in the rendered body")
	}
	if err := helper.ValidateSMBInstanceConfigContent(root, []byte(tampered)); err == nil {
		t.Fatal("tampered config must be refused by the instance config gate")
	}
}

// renderedKeySets 从渲染产物解出 [global] 段与 share 段实际出现的键集合
// (键名小写规范,与门的词形对齐;注释/空行跳过)。
func renderedKeySets(t *testing.T, body string) (global, share []string) {
	t.Helper()
	seenGlobal, seenShare := map[string]bool{}, map[string]bool{}
	section := ""
	for _, line := range strings.Split(body, "\n") {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") {
			section = strings.ToLower(strings.TrimSpace(strings.TrimSuffix(strings.TrimPrefix(trimmed, "["), "]")))
			continue
		}
		key, _, ok := strings.Cut(trimmed, "=")
		if !ok {
			t.Fatalf("rendered line %q is not a parameter line", line)
		}
		key = strings.ToLower(strings.TrimSpace(key))
		if section == "global" {
			seenGlobal[key] = true
		} else {
			seenShare[key] = true
		}
	}
	return setToSortedSlice(seenGlobal), setToSortedSlice(seenShare)
}

func sameStringSet(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	seen := make(map[string]bool, len(a))
	for _, s := range a {
		seen[s] = true
	}
	for _, s := range b {
		if !seen[s] {
			return false
		}
	}
	return true
}

func setToSortedSlice(set map[string]bool) []string {
	out := make([]string, 0, len(set))
	for s := range set {
		out = append(out, s)
	}
	sort.Strings(out)
	return out
}
