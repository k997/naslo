package managercore

// storageagg_test.go — agg/call 腿封闭类白名单扩创建类与聚合产物格式化腿
// 的钉测(naslo-0o2m),及方案面冗余后端能力声明的单源钉测:
//   - aggChainClasses(后端创建链受控腿清单)⊆ aggClassWhitelist——表分
//     组漂移即红(能力声明与通道白名单同源的结构保证);
//   - 白名单外类在呼叫 helper 之前 typed 拒绝(AGG_CLASS_UNKNOWN 词形,
//     表外类一个都不到 helper);白名单内创建类过通道门直达 helper 腿
//     (测试宿主无 helper socket = 拨号层 DEPENDENCY_BLOCKED,零副作用);
//   - effects/aggregate/format 腿在册(块设备后端上层格式化的宿主半;
//     helper 缺席 = 同上零副作用);
//   - probedStorageCapabilities 按 aggChainClasses 核对 helper 注册动作
//     声明冗余后端:全部在册 = 五后端齐声明;动作缺席 = 该后端如实缺席;
//     mdadm/LVM 在格式化族缺席时连带缺席(上层格式化腿走同一动作族)。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/providers/btrfs"
	"naslo/internal/providers/lvm"
	"naslo/internal/providers/mdadm"
	"naslo/internal/providers/mergerfs"
	"naslo/internal/providers/zfs"
)

// TestAggChainClassesWithinWhitelist 钉子集关系:每个后端创建链的全部命
// 令类都在 agg/call 腿的封闭表内——能力声明按 aggChainClasses 核对,通道
// 白名单按 aggClassWhitelist 把门,两表漂移即声明了一条走不通的链。
func TestAggChainClassesWithinWhitelist(t *testing.T) {
	for _, backend := range []string{
		storage.BackendMDADM, storage.BackendLVM, storage.BackendBtrfs,
		storage.BackendMergerfs, storage.BackendZFS,
	} {
		classes := aggChainClasses(backend)
		if len(classes) == 0 {
			t.Fatalf("backend %q carries an empty chain class table", backend)
		}
		for _, class := range classes {
			if !aggClassWhitelist[class] {
				t.Fatalf("chain class %q of backend %q is outside the agg leg whitelist", class, backend)
			}
		}
	}
	// boot 对账链与 scrub/export 链的边界保持:scrub/export 类仍然不在表
	// 内(缺席链的受控腿不开——封闭表是本腿的诚实边界)。销毁链两类已随
	// naslo-zq3u 开入表内,成员钉测下沉到 destroyChainClasses。
	for _, absent := range []string{zfs.ClassScrubStart, zfs.ClassPoolExport} {
		if aggClassWhitelist[absent] {
			t.Fatalf("class %q entered the whitelist; the scrub/export chains are still honest absences", absent)
		}
	}
	// 销毁链两类在表内(zpool status 成员表读 + zpool destroy 池销毁;
	// 身份读回 zpool get 与 boot 链同表共享,不另钉)。
	for _, mounted := range []string{zfs.ClassPoolStatus, zfs.ClassPoolDestroy} {
		if !aggClassWhitelist[mounted] {
			t.Fatalf("class %q is missing from the whitelist; the zfs destroy chain legs must be mounted (naslo-zq3u)", mounted)
		}
	}
}

// assembleManagerForHostLegs 构造指向缺席 Core 的装配(宿主腿测试不触协
// 调通道;helper socket 在测试宿主缺席——效应腿的零副作用断言面)。
func assembleManagerForHostLegs(t *testing.T) *Assembly {
	t.Helper()
	core := newLedgerStub(t, func(t *testing.T, r stubRequest) (int, string) {
		t.Fatalf("host legs must not touch the core coordination channel: %s %s", r.Method, r.Path)
		return http.StatusNotFound, `{"error":{"code":"NOT_FOUND","message":"absent"}}`
	})
	t.Cleanup(core.Close)
	return assembleManagerWithCore(t, core.URL)
}

// TestAggLegRefusesUnknownClassBeforeHelper 钉通道门序:白名单外类在呼叫
// helper 之前 typed 拒绝(DEPENDENCY_BLOCKED 的 AGG_CLASS_UNKNOWN 词形);
// helper 通道缺席(测试宿主无 socket)时白名单内创建类过门直达 helper
// 腿——同一拨号失败词形证明门是放行而不是改写。
func TestAggLegRefusesUnknownClassBeforeHelper(t *testing.T) {
	asm := assembleManagerForHostLegs(t)
	h := asm.Handler

	// 白名单内创建类(zpool create):过白名单 → helper 拨号失败 →
	// DEPENDENCY_BLOCKED(零副作用,请求未到 helper)。
	recCreate := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/agg/call",
		fmt.Sprintf(`{"class":%q,"argv":["create","-o","cachefile=/var/lib/naslo-content/zfs/cachefile","nsl-0123456789abcdef","/dev/disk/by-id/ata-fake"]}`, zfs.ClassPoolCreate),
		adminHeaders(), "")
	requireStubCode(t, recCreate, http.StatusConflict, errs.CodeDependencyBlocked)

	// 白名单外类(zpool scrub——scrub 链缺席,受控腿不开):通道层
	// AGG_CLASS_UNKNOWN 词形拒绝,一个字节都不到 helper。
	recScrub := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/agg/call",
		fmt.Sprintf(`{"class":%q,"argv":["scrub","nsl-0123456789abcdef"]}`, zfs.ClassScrubStart),
		adminHeaders(), "")
	if recScrub.Code != http.StatusConflict || !strings.Contains(recScrub.Body.String(), "AGG_CLASS_UNKNOWN") {
		t.Fatalf("out-of-table class: status %d body %s, want the typed AGG_CLASS_UNKNOWN refusal", recScrub.Code, recScrub.Body.String())
	}
	// 白名单内销毁类(zpool destroy,naslo-zq3u 开入):过白名单 → helper
	// 拨号失败 → DEPENDENCY_BLOCKED(零副作用;argv 只携池名,无设备引用
	// ——成员证据门对空集空过)。
	recDestroy := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/agg/call",
		fmt.Sprintf(`{"class":%q,"argv":["destroy","nsl-0123456789abcdef"]}`, zfs.ClassPoolDestroy),
		adminHeaders(), "")
	requireStubCode(t, recDestroy, http.StatusConflict, errs.CodeDependencyBlocked)
	// 退化词形(shell 形类名)同样进不了表。
	recShell := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/agg/call",
		`{"class":"shell.exec","argv":["-c","id"]}`, adminHeaders(), "")
	if recShell.Code != http.StatusConflict || !strings.Contains(recShell.Body.String(), "AGG_CLASS_UNKNOWN") {
		t.Fatalf("shell-shaped class: status %d body %s, want the typed AGG_CLASS_UNKNOWN refusal", recShell.Code, recShell.Body.String())
	}
}

// TestAggLegWhitelistedCreationClassesReachHelperGate 钉创建类全集通过通
// 道门:五后端创建链的每个类都被白名单放行(在 helper 缺席的测试宿主上
// 表现为同一拨号层 DEPENDENCY_BLOCKED——门放行后通道尝试执行端呼叫)。
func TestAggLegWhitelistedCreationClassesReachHelperGate(t *testing.T) {
	asm := assembleManagerForHostLegs(t)
	h := asm.Handler
	for _, backend := range []string{
		storage.BackendMDADM, storage.BackendLVM, storage.BackendBtrfs,
		storage.BackendMergerfs, storage.BackendZFS,
	} {
		for _, class := range aggChainClasses(backend) {
			rec := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/agg/call",
				fmt.Sprintf(`{"class":%q,"argv":["-probe"]}`, class), adminHeaders(), "")
			if rec.Code != http.StatusConflict || !strings.Contains(rec.Body.String(), string(errs.CodeDependencyBlocked)) {
				t.Fatalf("creation class %q (backend %s): status %d body %s, want the whitelist pass and the helper dial refusal",
					class, backend, rec.Code, rec.Body.String())
			}
		}
	}
}

// TestAggregateFormatLegMounted 钉聚合产物格式化腿在册(块设备后端上层
// 格式化的宿主半):证据现取在本机半(收据锚定的设备引用),helper 缺席
// = 同一拨号层零副作用拒绝。
func TestAggregateFormatLegMounted(t *testing.T) {
	asm := assembleManagerForHostLegs(t)
	h := asm.Handler
	rec := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/effects/aggregate/format",
		`{"deviceRef":"/dev/md127","fsType":"ext4"}`, adminHeaders(), "")
	requireStubCode(t, rec, http.StatusConflict, errs.CodeDependencyBlocked)
}

// TestProbedCapabilitiesDeclareRedundantBackends 钉能力声明的单源形状:
// helper 注册动作集决定声明面——
//   - 五后端创建链动作全在册 = 全部声明(mdadm/LVM 需格式化族在册);
//   - 任一创建链动作缺席 = 该后端如实缺席(声明的是可执行事实);
//   - helper 探测失灵 = 全部沉默 + FormatProbeUnavailable(判不了,不判
//     没有——naslo-6rak 分词)。
func TestProbedCapabilitiesDeclareRedundantBackends(t *testing.T) {
	allActions := []string{"disk.format.ext4", "disk.format.xfs"}
	for _, backend := range []string{
		storage.BackendMDADM, storage.BackendLVM, storage.BackendBtrfs,
		storage.BackendMergerfs, storage.BackendZFS,
	} {
		for _, class := range aggChainClasses(backend) {
			allActions = append(allActions, helper.AggActionName(class))
		}
	}
	caps := probedStorageCapabilities(context.Background(), func(context.Context) ([]string, error) {
		return allActions, nil
	})
	declared := map[string]bool{}
	for _, b := range caps.RedundantBackends {
		declared[b] = true
	}
	for _, backend := range []string{
		storage.BackendMDADM, storage.BackendLVM, storage.BackendBtrfs,
		storage.BackendMergerfs, storage.BackendZFS,
	} {
		if !declared[backend] {
			t.Fatalf("backend %q not declared with all chain legs registered (declared %v)", backend, caps.RedundantBackends)
		}
	}
	if len(caps.RedundancyPlanners) != 5 {
		t.Fatalf("planners = %d, want 5 (one per declared backend)", len(caps.RedundancyPlanners))
	}

	// btrfs 的 mkfs 受控类缺席 = 该后端缺席,其余照旧(声明与执行同源)。
	noBtrfs := []string{"disk.format.ext4"}
	for _, backend := range []string{storage.BackendMDADM, storage.BackendLVM, storage.BackendMergerfs, storage.BackendZFS} {
		for _, class := range aggChainClasses(backend) {
			noBtrfs = append(noBtrfs, helper.AggActionName(class))
		}
	}
	caps2 := probedStorageCapabilities(context.Background(), func(context.Context) ([]string, error) {
		return noBtrfs, nil
	})
	declared2 := map[string]bool{}
	for _, b := range caps2.RedundantBackends {
		declared2[b] = true
	}
	if declared2[storage.BackendBtrfs] {
		t.Fatal("btrfs declared while its mkfs leg is absent; the plan face must not offer an unexecutable chain")
	}
	if !declared2[storage.BackendZFS] || !declared2[storage.BackendMergerfs] {
		t.Fatalf("zfs/mergerfs must stay declared when only the btrfs leg is absent (declared %v)", caps2.RedundantBackends)
	}

	// 探测失灵 = 判不了:全部沉默 + 探测位在场,不定性为机器不支持。
	caps3 := probedStorageCapabilities(context.Background(), func(context.Context) ([]string, error) {
		return nil, errors.New("helper socket unreachable")
	})
	if len(caps3.RedundantBackends) != 0 || !caps3.FormatProbeUnavailable {
		t.Fatalf("probe failure must silence the declaration with the probe-unavailable bit (caps %+v)", caps3)
	}
}

// TestProbedCapabilitiesSuppressBlockBackendsWithoutFormats 钉 mdadm/LVM
// 的格式化连带:创建链动作在册而 helper 格式化族缺席时,块设备后端的
// 上层格式化腿不可执行,声明随之缺席;btrfs/mergerfs/zfs 不依赖格式化
// 族,照常声明。
func TestProbedCapabilitiesSuppressBlockBackendsWithoutFormats(t *testing.T) {
	actions := []string{}
	for _, backend := range []string{
		storage.BackendMDADM, storage.BackendLVM, storage.BackendBtrfs,
		storage.BackendMergerfs, storage.BackendZFS,
	} {
		for _, class := range aggChainClasses(backend) {
			actions = append(actions, helper.AggActionName(class))
		}
	}
	caps := probedStorageCapabilities(context.Background(), func(context.Context) ([]string, error) {
		return actions, nil
	})
	declared := map[string]bool{}
	for _, b := range caps.RedundantBackends {
		declared[b] = true
	}
	if declared[storage.BackendMDADM] || declared[storage.BackendLVM] {
		t.Fatalf("block backends declared without any format action (declared %v)", caps.RedundantBackends)
	}
	if !declared[storage.BackendBtrfs] || !declared[storage.BackendMergerfs] || !declared[storage.BackendZFS] {
		t.Fatalf("native-structure backends must not depend on the helper format family (declared %v)", caps.RedundantBackends)
	}
}

// 编译期钉:五 Provider 的规划器满足域 RedundancyPlanner 端口(方案面
// 声明消费的形状),端口改形编译即红。
var (
	_ storage.RedundancyPlanner = mdadm.Planner{}
	_ storage.RedundancyPlanner = lvm.Planner{}
	_ storage.RedundancyPlanner = btrfs.Planner{}
	_ storage.RedundancyPlanner = mergerfs.Planner{}
	_ storage.RedundancyPlanner = zfs.Planner{}
)

// TestDirEntriesLegReadsEmptyAndPopulatedRealDirs 用真实文件系统目录钉
// dir-entries 腿的 os.File.ReadDir 语义(naslo-0o2m VM 轮实机缺口):空
// 目录的 ReadDir 按合同返回(空切片, io.EOF)——EOF 是干净的目录结束,
// 不是读取失败。实机上遗留的空挂载点叶曾被误答 {ok:false,detail:"EOF"},
// zfs mount 探针恒拒("contents unreadable"),创建链与 boot 对账腿双残。
func TestDirEntriesLegReadsEmptyAndPopulatedRealDirs(t *testing.T) {
	asm := assembleManagerForHostLegs(t)
	h := asm.Handler

	empty := t.TempDir()
	populated := t.TempDir()
	for _, name := range []string{"a-dir", "b-file"} {
		if err := os.MkdirAll(filepath.Join(populated, name), 0o755); err != nil {
			t.Fatalf("seed entry: %v", err)
		}
	}

	t.Run("empty dir reads ok with zero entries", func(t *testing.T) {
		rec := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/dir-entries",
			fmt.Sprintf(`{"path":%q}`, empty), adminHeaders(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d body %s, want 200", rec.Code, rec.Body.String())
		}
		var res struct {
			OK      bool     `json:"ok"`
			Entries []string `json:"entries"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("decode: %v body %s", err, rec.Body.String())
		}
		if !res.OK || len(res.Entries) != 0 {
			t.Fatalf("empty dir: ok=%v entries=%v, want ok=true entries=[] (EOF must not fold to a read failure)", res.OK, res.Entries)
		}
	})

	t.Run("populated dir lists entries", func(t *testing.T) {
		rec := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/dir-entries",
			fmt.Sprintf(`{"path":%q}`, populated), adminHeaders(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d body %s, want 200", rec.Code, rec.Body.String())
		}
		var res struct {
			OK      bool     `json:"ok"`
			Entries []string `json:"entries"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("decode: %v body %s", err, rec.Body.String())
		}
		if !res.OK || len(res.Entries) != 2 {
			t.Fatalf("populated dir: ok=%v entries=%v, want ok=true with 2 entries", res.OK, res.Entries)
		}
	})

	t.Run("absent dir answers notExist class", func(t *testing.T) {
		rec := doManager(t, h, http.MethodPost, "/api/v1/service/storage-host/dir-entries",
			fmt.Sprintf(`{"path":%q}`, filepath.Join(empty, "missing")), adminHeaders(), "")
		if rec.Code != http.StatusOK {
			t.Fatalf("status %d body %s, want 200", rec.Code, rec.Body.String())
		}
		var res struct {
			OK         bool `json:"ok"`
			NotExist   bool `json:"notExist"`
			Permission bool `json:"permission"`
		}
		if err := json.Unmarshal(rec.Body.Bytes(), &res); err != nil {
			t.Fatalf("decode: %v body %s", err, rec.Body.String())
		}
		if res.OK || !res.NotExist || res.Permission {
			t.Fatalf("absent dir: ok=%v notExist=%v permission=%v, want the typed not-exist class", res.OK, res.NotExist, res.Permission)
		}
	})
}
