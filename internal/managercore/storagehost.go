package managercore

// storagehost.go — Core→Manager 的 storage 宿主腿命名空间(naslo-ca0d):
// /api/v1/service/storage-host/* 子树,消费方是 Core 侧的 storage 编排器
// (contentcore/storageorchestrate.go)。跨进程编排裁决(§1.1 + naslo-8rsl
// 遗留缝的落地):域链(SingleDiskCreator/DiskInitializer)整体留在 Core
// ——串行闸、四拒腿、锚+确认门、登记台账事务、结算 CAS 单点在 Core;本
// 命名空间只携带「宿主事实与宿主效应」:设备观察(扫描/退休/引用解析/
// 嵌套挂载)与 helper 特权动作族(mkfs/分区/挂载/fstab;naslo-rtam 起另
// 携 zfs boot 链的聚合受控命令族——agg/call 封闭类白名单)。每条腿都是
// cmd/nasd 同名装配适配器的过渡复制或直接投影——域端口与 helper 通道的
// 用法零改写,Manager 零台账(台账事实只从 Core 的台账协调子树走)。
//
// 认证与方向:本子树在 Manager 既有服务令牌门之后(wiring.go 的 apiMux
// 同门),凭据与 Manager→Core 的台账协调子树同值共享(X-Naslo-Service-
// Token,serviceface.go 同词钉住;任一侧改词即契约破坏)。调用方是持有
// 部署秘密的 Core 进程,不是终端用户——腿只认证不授权,业务闸全部在
// Core 侧域链内(效应腿的 helper 侧二次核验是物理兜底,不是授权)。
//
// 三态折叠的分工(与 coreclient_storage.go 镜像):
//   - 腿的本地错误按 nasd 适配器的既有词形折成 typed 信封应答(helper
//     拨号失败 DEPENDENCY_BLOCKED、决策拒绝逐字透传、收据不认账
//     OPERATION_UNCERTAIN)——折叠单点在本面,Core 侧适配器不再二次解释;
//   - 应答在传输层丢失/不可解析时由 Core 侧适配器折 OPERATION_UNCERTAIN
//     (本面无法应答"已发出"之后的事实,那是通道的词)。
//
// 效应腿与观察腿的分界:效应腿只投递域链闸放行后的请求(payload 携带闸
// 核验过的目标证据,helper 侧独立复核——证据不完整在本面就被 typed 拒),
// 绝不在本面做任何业务判定;观察腿只回答宿主事实,不缓存、不裁决新鲜度
// (新鲜度裁决是域链的水位线语义,归 Core)。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"log"
	"net"
	"net/http"
	"os"
	"path/filepath"
	"regexp"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"

	"naslo/internal/domain/files"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
	"naslo/internal/providers/btrfs"
	"naslo/internal/providers/lvm"
	"naslo/internal/providers/mdadm"
	"naslo/internal/providers/mergerfs"
	"naslo/internal/providers/zfs"
)

// storageHostBodyLimit 是宿主腿请求体的读上限(loopback 协调通道,上限
// 只挡畸形调用方;与 contentcore 台账协调通道的 1MiB 同量级)。
const storageHostBodyLimit = 1 << 20

// hostFSTabPathManager 是宿主 fstab 落点(与 cmd/nasd(已退役,naslo-mht4)/storage_wiring.go 的
// hostFSTabPath 同一宿主路径;Core 侧 MountApplyOptions.FSTabPath 携带同
// 一常量——两侧漂移时 fstab.add 的 ExpectedHash 与读回摘要失配,FSTAB
// STALE typed 拒绝,fail-closed)。
const hostFSTabPathManager = "/etc/fstab"

// mountCallerActionWhitelist 是 mount/call 腿的封闭动作表(挂载/fstab/
// mountpoint 动作族——SettleMount/RemoveMount/DetachMount 消费的全部动
// 词;通道外动作 typed ACTION_UNKNOWN 词形拒绝)。本腿不是通用执行面:
// 表外动作一个都不到 helper。
var mountCallerActionWhitelist = map[string]bool{
	helper.ActionMount:            true,
	helper.ActionUmount:           true,
	helper.ActionFstabAdd:         true,
	helper.ActionFstabRemove:      true,
	helper.ActionMountpointEnsure: true, // 挂载点目录/属主建立(naslo-bt4m;SettleMount ensure 腿)
}

// aggClassWhitelist 是 agg/call 腿的封闭命令类表(naslo-rtam boot 五类;
// naslo-0o2m 起扩入冗余创建链的创建/读回类)。登记分两块,各自注明消费
// 链与缺席边界:
//
//   - boot 对账链五类(naslo-rtam;naslo-hrw3 的 boot 链两类与 bene 创建
//     链的读/挂三类):池身份读/身份绑定导入/导入 -N fence 读/数据集属性
//     读/数据集挂载;
//   - 冗余创建链十四类(naslo-0o2m;bene 放行词形,nasd redundantEffect-
//     Router 同一消费面——创建效应与收据读回两腿,aggChainClasses 按后端
//     分组引用本表的子集):zfs 建池/建数据集,mdadm 建阵列/--detail 读回,
//     lvm pv/vg/lvcreate + 三报告读回,btrfs mkfs/filesystem show 读回,
//     mergerfs 聚合挂载;
//   - zfs 销毁链两类(naslo-zq3u;naslo-yoj9 销毁链的池动词宿主半):池
//     成员表读(zpool status -j,销毁作用域证据)与池销毁(zpool destroy,
//     效应;argv 只携池名,无设备引用——成员证据门对空集空过)。身份读
//     回(zpool get guid)与 boot 链同表共享。
//
// scrub/export 族不在表内:那些链在两进程装配仍诚实缺席
// (storageforward.go 文件头),缺席链的受控腿不开——封闭表就是本腿的
// 诚实边界(mountCallerActionWhitelist 同判:表外类一个都不到 helper)。
// 类名常量单点在 providers,本表白名单不携词形副本。
var aggClassWhitelist = map[string]bool{
	// --- boot 对账链五类(naslo-rtam) ---
	zfs.ClassPoolGet:      true, // zpool get -H -p -o value <prop> <pool>(只读)
	zfs.ClassPoolImport:   true, // zpool import -N -o cachefile=… -d … <pool>(效应)
	zfs.ClassDatasetGet:   true, // zfs get -H -p -o value <prop> <target>(只读)
	zfs.ClassDatasetList:  true, // zfs list -H -p -r -o …<pool>(只读;导入 fence)
	zfs.ClassDatasetMount: true, // zfs mount <dataset>(效应)
	// --- 冗余创建链:zfs 池腿两类(naslo-bene 放行;数据集挂载与 boot
	// 链同表共享) ---
	zfs.ClassPoolCreate:    true, // zpool create …(效应;argv 携成员 by-id 引用)
	zfs.ClassDatasetCreate: true, // zfs create …(效应;argv 无设备引用,空证据集)
	// --- 冗余创建链:mdadm 两类(创建效应 + detail 收据读回) ---
	mdadm.ClassCreate:     true,
	mdadm.ClassDetailRead: true,
	// --- 冗余创建链:lvm 六类(三步创建效应 + 三报告读回) ---
	lvm.ClassPVCreate: true,
	lvm.ClassVGCreate: true,
	lvm.ClassLVCreate: true,
	lvm.ClassPVReport: true,
	lvm.ClassVGReport: true,
	lvm.ClassLVReport: true,
	// --- 冗余创建链:btrfs 两类(mkfs 即格式化 + filesystem show 读回) ---
	btrfs.ClassFSMkfs: true,
	btrfs.ClassFSShow: true,
	// --- 冗余创建链:mergerfs 聚合挂载单类(分支表 argv,FUSE 特权身份;
	// 分支不是盘,成员证据门对空集空过) ---
	mergerfs.ClassMount: true,
	// --- zfs 销毁链两类(naslo-zq3u;yoj9 销毁链的池动词宿主半) ---
	zfs.ClassPoolStatus:  true, // zpool status -j --json-int <pool>(只读;销毁作用域=池成员表)
	zfs.ClassPoolDestroy: true, // zpool destroy <pool>(效应;argv 无设备引用,空证据集)
}

// aggChainClasses 是后端冗余创建链经 agg 腿执行的全部命令类(naslo-0o2m;
// cmd/nasd storage_wiring.go 同名表的过渡复制):方案面能力声明按它核对
// helper 注册动作(创建效应 + 收据读回两腿齐全才声明——读回腿缺席时创建
// 链在收据认账之前必拒,通道能力按两腿齐全声明);与 aggClassWhitelist
// 的子集关系由钉测钉死(表分组漂移即红)。mergerfs 的创建效应就是聚合挂
// 载(收据读回是挂载表+xattr,不走子进程类),清单单腿;zfs 的创建链是
// 建池→建数据集→(结算腿)数据集挂载,收据读回腿 = 池 GUID 读 + 数据集
// 属性读,清单五类。
func aggChainClasses(backend string) []string {
	switch backend {
	case storage.BackendMDADM:
		return []string{mdadm.ClassCreate, mdadm.ClassDetailRead}
	case storage.BackendLVM:
		return []string{lvm.ClassPVCreate, lvm.ClassVGCreate, lvm.ClassLVCreate,
			lvm.ClassPVReport, lvm.ClassVGReport, lvm.ClassLVReport}
	case storage.BackendBtrfs:
		return []string{btrfs.ClassFSMkfs, btrfs.ClassFSShow}
	case storage.BackendMergerfs:
		return []string{mergerfs.ClassMount}
	case storage.BackendZFS:
		return []string{zfs.ClassPoolCreate, zfs.ClassPoolGet,
			zfs.ClassDatasetCreate, zfs.ClassDatasetGet, zfs.ClassDatasetMount}
	default:
		return nil
	}
}

// storageHostFace 是宿主腿面的状态持有者。helper 客户端与扫描协调器都
// 是 Manager 装配的既有单例(观察面与腿共享同一协调器——同一个台账,
// 退休水位线跨面一致)。
type storageHostFace struct {
	coord  *storage.DeviceScanCoordinator
	helper formatCommandCaller
}

// newStorageHostFace 构造宿主腿面。coord/helper 缺席是装配错误(fail-
// closed:没有观察源的观察腿只能谎报,没有命令面的效应腿只能谎成)。
func newStorageHostFace(coord *storage.DeviceScanCoordinator, caller formatCommandCaller) (*storageHostFace, error) {
	if coord == nil {
		return nil, errs.E(errs.CodeInternal, "nas-manager: storage host face requires the device scan coordinator")
	}
	if caller == nil {
		return nil, errs.E(errs.CodeInternal, "nas-manager: storage host face requires the helper command caller")
	}
	return &storageHostFace{coord: coord, helper: caller}, nil
}

// Handler 构建宿主腿路由(method+path 精确分派,未注册方法一律 405;
// 未知路径 404——缺席动词不以 200 伪装)。
func (f *storageHostFace) Handler() http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/service/storage-host/scan", http.HandlerFunc(f.getScan))
	mux.Handle("POST /api/v1/service/storage-host/scan/invalidate", http.HandlerFunc(f.invalidateScan))
	mux.Handle("POST /api/v1/service/storage-host/resolve-ref", http.HandlerFunc(f.resolveRef))
	mux.Handle("POST /api/v1/service/storage-host/nested-mounts", http.HandlerFunc(f.nestedMounts))
	mux.Handle("POST /api/v1/service/storage-host/effects/format", http.HandlerFunc(f.formatEffect))
	mux.Handle("POST /api/v1/service/storage-host/effects/aggregate/format", http.HandlerFunc(f.aggregateFormatEffect))
	mux.Handle("POST /api/v1/service/storage-host/effects/wipe", http.HandlerFunc(f.wipeEffect))
	mux.Handle("POST /api/v1/service/storage-host/effects/partition/mklabel", http.HandlerFunc(f.mkLabel))
	mux.Handle("POST /api/v1/service/storage-host/effects/partition/mkpart", http.HandlerFunc(f.mkPart))
	mux.Handle("POST /api/v1/service/storage-host/effects/partition/format", http.HandlerFunc(f.formatPartition))
	mux.Handle("POST /api/v1/service/storage-host/mount/call", http.HandlerFunc(f.mountCall))
	mux.Handle("POST /api/v1/service/storage-host/agg/call", http.HandlerFunc(f.aggCall))
	mux.Handle("POST /api/v1/service/storage-host/member-refs", http.HandlerFunc(f.memberRefs))
	mux.Handle("POST /api/v1/service/storage-host/dir-entries", http.HandlerFunc(f.dirEntries))
	mux.Handle("GET /api/v1/service/storage-host/mount/table", http.HandlerFunc(f.mountTable))
	mux.Handle("GET /api/v1/service/storage-host/fstab", http.HandlerFunc(f.readFstab))
	mux.Handle("POST /api/v1/service/storage-host/stat", http.HandlerFunc(f.statPath))
	return mux
}

// readHostBody 是宿主腿请求体的严格解码(unknown field/重复键 = typed
// SCHEMA_INVALID;上限与台账协调通道同量级)。失败已写应答,返回 false。
func readHostBody(w http.ResponseWriter, r *http.Request, out any) bool {
	raw, err := io.ReadAll(io.LimitReader(r.Body, storageHostBodyLimit))
	if err != nil {
		writeTypedError(w, "storage host leg", errs.E(errs.CodeMalformedBody,
			"storage host leg: the request body could not be read", "detail", err.Error()))
		return false
	}
	if err := jsonx.DecodeStrict(raw, out); err != nil {
		writeTypedError(w, "storage host leg", errs.E(errs.CodeSchemaInvalid,
			"storage host leg: the request body is malformed", "detail", err.Error()))
		return false
	}
	return true
}

// writeHostJSON 渲染宿主腿应答(canonical JSON,与台账协调面同形)。
func writeHostJSON(w http.ResponseWriter, status int, v any) {
	data, err := jsonx.CanonicalJSON(v)
	if err != nil {
		writeTypedError(w, "storage host leg", errs.E(errs.CodeInternal, "storage host leg: response encoding failed"))
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// writeHostErr 把腿内错误折成 typed 信封应答(typed 原样透传,未分类按
// INTERNAL 收口——不向通道泄露原始错误链;信封形状与 identity.go 的
// writeTypedError 同源)。
func writeHostErr(w http.ResponseWriter, err error) {
	writeTypedError(w, "storage host leg", asManagerTypedErr(err))
}

// asManagerTypedErr 与 contentcore 的 asTypedErr 同形(装配包各自收口,
// 不跨包引私有)。
func asManagerTypedErr(err error) *errs.Error {
	var e *errs.Error
	if errors.As(err, &e) {
		return e
	}
	return errs.E(errs.CodeInternal, err.Error())
}

// getScan 是新鲜观察腿(域 FreshScanSource 的宿主半):EnsureFresh 的按
// 需新鲜化预算在 Manager 本地执行(域 Wait 预算),应答携带完整已结算扫
// 描(域 CommittedScan 直投影,两侧同构建)。nil 行 = 该世代还没有扫描,
// 如实 null——缺席不是空扫描。
func (f *storageHostFace) getScan(w http.ResponseWriter, r *http.Request) {
	// fresh 是域 FreshScanSource 契约的判定半( naslo-mht4 VM 轮实证:缺席时
	// Core 的 remoteScanPort 把 Fresh 解码成零值 false,域门把「有扫描但不
	// 新鲜」和「没扫描」一样拒——所有破坏性链在真两进程部署上恒
	// OBSERVATION_STALE,单测侧假宿主补齐了该字段而生产宿主腿没带)。
	scan, fresh, err := f.coord.EnsureFresh(r.Context())
	if err != nil {
		writeHostErr(w, err)
		return
	}
	writeHostJSON(w, http.StatusOK, map[string]any{"scan": scan, "fresh": fresh})
}

// invalidateScan 是效应退休腿(域 ScanInvalidator 的宿主半):宣告既有
// 观察退休,应答携带退休水位线。幂等(内存标记,零物理效应),应答丢失
// 后的显式重发永远安全。
func (f *storageHostFace) invalidateScan(w http.ResponseWriter, r *http.Request) {
	watermark := f.coord.ForceRefresh()
	writeHostJSON(w, http.StatusOK, map[string]time.Time{"watermark": watermark})
}

// hostResolveRefResult 是引用解析腿的应答:解析成功携带 major:minor;
// 失败携带错误类(notExist/permission)——这两个类是域引用腿的分类输入
// (NotExist = 可证明不指目标;Permission = 观察不完整 fail closed),必须
// 跨通道保真,不能折进不可分类的 typed 信封。
type hostResolveRefResult struct {
	Resolved   bool   `json:"resolved"`
	MajorMinor string `json:"majorMinor,omitempty"`
	NotExist   bool   `json:"notExist,omitempty"`
	Permission bool   `json:"permission,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// resolveRef 是设备引用解析腿(域 DeviceRefResolver 的宿主半):稳定引用
// (by-id/by-path)→ boot 期 major:minor。分类应答见 hostResolveRefResult。
func (f *storageHostFace) resolveRef(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Ref string `json:"ref"`
	}
	if !readHostBody(w, r, &body) {
		return
	}
	key, err := resolveDeviceRefByRdev(body.Ref)
	if err == nil {
		writeHostJSON(w, http.StatusOK, hostResolveRefResult{Resolved: true, MajorMinor: key})
		return
	}
	res := hostResolveRefResult{Detail: err.Error()}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		res.NotExist = true
	case errors.Is(err, fs.ErrPermission):
		res.Permission = true
	}
	writeHostJSON(w, http.StatusOK, res)
}

// nestedMounts 是纳管前嵌套挂载观察腿(域 NestedMountScanner 的宿主半):
// files.ScanNestedMountsFromProc 投影(nasd 装配同一生产腿;域不互 import
// 的装配闭合在本包)。读挂载表失败 typed 上抛——证据通道失效不是"没有
// 嵌套挂载"。
func (f *storageHostFace) nestedMounts(w http.ResponseWriter, r *http.Request) {
	var body struct {
		Under string `json:"under"`
	}
	if !readHostBody(w, r, &body) {
		return
	}
	nested, err := files.ScanNestedMountsFromProc(body.Under)
	if err != nil {
		writeHostErr(w, err)
		return
	}
	if nested == nil {
		nested = []string{}
	}
	writeHostJSON(w, http.StatusOK, map[string]any{"nested": nested})
}

// formatEffect 是整盘格式化效应腿(nasd helperFormatEffect 同一适配):
// 三态折叠在适配器内完成,本腿只投影应答。
func (f *storageHostFace) formatEffect(w http.ResponseWriter, r *http.Request) {
	var req storage.FormatRequest
	if !readHostBody(w, r, &req) {
		return
	}
	receipt, err := helperFormatEffect{caller: f.helper}.FormatDevice(r.Context(), req)
	if err != nil {
		writeHostErr(w, err)
		return
	}
	writeHostJSON(w, http.StatusOK, receipt)
}

// aggregateFormatEffect 是聚合产物格式化效应腿(naslo-0o2m;块设备后端
// mdadm/LVM 冗余创建链的上层文件系统,cmd/nasd redundantFormatEffect 的
// 宿主半落位):聚合设备不在扫描台账,Core 域链按收据引用调用且不带
// major:minor/容量——证据从收据锚定的设备引用在本机现取(boot 期内核
// 身份与 sysfs 容量,assembledDeviceEvidence),再走 helperFormatEffect
// 的同一通道。三态折叠在适配器内完成,本腿只投影应答。
func (f *storageHostFace) aggregateFormatEffect(w http.ResponseWriter, r *http.Request) {
	var req storage.FormatRequest
	if !readHostBody(w, r, &req) {
		return
	}
	receipt, err := redundantFormatEffect{caller: f.helper}.FormatDevice(r.Context(), req)
	if err != nil {
		writeHostErr(w, err)
		return
	}
	writeHostJSON(w, http.StatusOK, receipt)
}

// wipeEffect 是擦除效应腿(naslo-zq3u;销毁链的 disk.wipe 宿主半,cmd/nasd
// helperDestroyEffect 的过渡复制转正):证据前置由适配器完成(无闸核验证据
// 的呼叫在本面就被 typed 拒),三态折叠在适配器内完成,本腿只投影应答。
func (f *storageHostFace) wipeEffect(w http.ResponseWriter, r *http.Request) {
	var req storage.DestroyRequest
	if !readHostBody(w, r, &req) {
		return
	}
	receipt, err := helperDestroyEffect{caller: f.helper}.WipeDevice(r.Context(), req)
	if err != nil {
		writeHostErr(w, err)
		return
	}
	writeHostJSON(w, http.StatusOK, receipt)
}

// mkLabel 是分区表效应腿(nasd helperPartitionEffect 同一适配)。
func (f *storageHostFace) mkLabel(w http.ResponseWriter, r *http.Request) {
	var req storage.MakeLabelRequest
	if !readHostBody(w, r, &req) {
		return
	}
	receipt, err := helperPartitionEffect{caller: f.helper}.MakeLabel(r.Context(), req)
	if err != nil {
		writeHostErr(w, err)
		return
	}
	writeHostJSON(w, http.StatusOK, receipt)
}

// mkPart 是建分区效应腿(收据携带装配侧现取的分区节点内核身份与容量)。
func (f *storageHostFace) mkPart(w http.ResponseWriter, r *http.Request) {
	var req storage.MakePartRequest
	if !readHostBody(w, r, &req) {
		return
	}
	receipt, err := helperPartitionEffect{caller: f.helper}.MakePart(r.Context(), req)
	if err != nil {
		writeHostErr(w, err)
		return
	}
	writeHostJSON(w, http.StatusOK, receipt)
}

// formatPartition 是分区文件系统效应腿(nasd initPartitionFormatEffect
// 同一适配:证据从收据锚定的分区节点现取,聚合设备同款)。
func (f *storageHostFace) formatPartition(w http.ResponseWriter, r *http.Request) {
	var req storage.PartitionFormatRequest
	if !readHostBody(w, r, &req) {
		return
	}
	receipt, err := initPartitionFormatEffect{caller: f.helper}.FormatPartition(r.Context(), req)
	if err != nil {
		writeHostErr(w, err)
		return
	}
	writeHostJSON(w, http.StatusOK, receipt)
}

// mountCallDoc 是 mount/call 腿的请求体:action 是封闭白名单内的动作名,
// payload 是域侧 marshaled 的 typed payload(RawMessage 原样投递 helper,
// helper 侧按 registry 二次类型钉——通道不解释 payload)。
type mountCallDoc struct {
	Action  string          `json:"action"`
	Payload json.RawMessage `json:"payload"`
}

// mountCall 是挂载/fstab 命令腿(域 MountCommandCaller 的宿主半):白名单
// 外动作按 helper 的 ACTION_UNKNOWN 词形拒绝——本腿不是通用执行面,表外
// 动作一个都不到 helper。三态折叠与效应腿同规。
func (f *storageHostFace) mountCall(w http.ResponseWriter, r *http.Request) {
	var body mountCallDoc
	if !readHostBody(w, r, &body) {
		return
	}
	if !mountCallerActionWhitelist[body.Action] {
		writeTypedError(w, "storage host leg", errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("storage host leg: action %q is not in the mount command family; the mount caller leg refuses non-whitelisted actions before any helper call", body.Action),
			"reason", "ACTION_UNKNOWN", "action", body.Action))
		return
	}
	result, err := f.helper.Call(r.Context(), body.Action, body.Payload)
	if err != nil {
		writeHostErr(w, formatEffectCallError(err))
		return
	}
	writeHostJSON(w, http.StatusOK, map[string]json.RawMessage{"result": result})
}

// hostAggCallDoc 是 agg/call 腿的请求体:class 是封闭白名单内的命令类,
// argv 是完整参数向量(不含 argv[0];工具由动作绑定的绝对路径给出,
// helper 侧按类规格 argv 白名单 pre-spawn 校验——本腿不解释 argv)。
// ConfirmGuid 是内容确认半边(naslo-hqxve):销毁类呼叫携带域面已确认的
// 池 GUID,本腿原样透传进 helper payload(AggPayload.PoolGUID)——helper
// spawn 前经只读探针核对,不符/缺席 typed 拒绝零 spawn;本腿不解释该字段
// (与 argv 同姿态),非销毁类留空。
type hostAggCallDoc struct {
	Class       string   `json:"class"`
	Argv        []string `json:"argv"`
	ConfirmGuid string   `json:"confirmGuid,omitempty"`
}

// aggCall 是聚合受控通道腿(naslo-rtam;zfs boot 对账链的池/数据集动词
// 宿主半,cmd/nasd storage_agg_channel.go 通道适配在跨进程缝下的落位):
// 动作名渲染单点在 helper(AggActionName),成员盘证据按 argv 稳定引用
// 在本机现取(效应类的成员门按同一组事实独立复核——Core 进程看不见宿主
// sysfs,证据现取归宿主半),helper 的结局交付原样透传(三态折叠归调用
// 方的 Provider 面,与 nasd 通道同判)。白名单外类在呼叫 helper 之前
// typed 拒绝。
func (f *storageHostFace) aggCall(w http.ResponseWriter, r *http.Request) {
	var body hostAggCallDoc
	if !readHostBody(w, r, &body) {
		return
	}
	if !aggClassWhitelist[body.Class] {
		writeTypedError(w, "storage host leg", errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("storage host leg: command class %q is not in the aggregation boot chain; the agg leg refuses classes outside the closed table before any helper call", body.Class),
			"reason", "AGG_CLASS_UNKNOWN", "class", body.Class))
		return
	}
	if len(body.Argv) == 0 || len(body.Argv) > 64 {
		writeTypedError(w, "storage host leg", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("storage host leg: agg argv carries %d arguments, want 1..64", len(body.Argv))))
		return
	}
	for i, arg := range body.Argv {
		if arg == "" || len(arg) > 4096 {
			writeTypedError(w, "storage host leg", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("storage host leg: agg argv[%d] is empty or exceeds the 4096 byte bound", i)))
			return
		}
	}
	members, err := aggMemberEvidence(body.Argv)
	if err != nil {
		writeHostErr(w, err)
		return
	}
	result, err := f.helper.Call(r.Context(), helper.AggActionName(body.Class), helper.AggPayload{
		Class:    body.Class,
		Argv:     append([]string(nil), body.Argv...),
		Members:  members,
		PoolGUID: body.ConfirmGuid, // naslo-hqxve:确认半边原样透传,helper 前门核对
	})
	if err != nil {
		writeHostErr(w, formatEffectCallError(err))
		return
	}
	writeHostJSON(w, http.StatusOK, map[string]json.RawMessage{"result": result})
}

// aggMemberEvidence 从 argv 的稳定设备引用现取受控盘证据(cmd/nasd 通道
// 适配同名函数的过渡复制,落位在本机半):引用读不到 = fail closed typed
// 拒绝,无证据的聚合目标不投递 helper。serial 与 helper 门同一 sysfs 路径
// 现取;读不到 = 空串,该腿不参与比对(naslo-34lz)。只读类 argv 无稳定
// 引用(类白名单钉死词形),自然得空证据集。
func aggMemberEvidence(argv []string) ([]helper.AggMember, error) {
	var members []helper.AggMember
	seen := map[string]bool{}
	for _, arg := range argv {
		if !aggStableRef(arg) || seen[arg] {
			continue
		}
		seen[arg] = true
		majorMinor, sizeBytes, serial, err := assembledDeviceEvidence(arg)
		if err != nil {
			return nil, err
		}
		members = append(members, helper.AggMember{
			Device: arg, MajorMinor: majorMinor, SizeBytes: sizeBytes, Serial: serial,
		})
	}
	return members, nil
}

// aggStableRef 钉本通道投递的稳定设备引用词形(cmd/nasd 通道适配同名函数
// 的过渡复制;providers 各包 validMemberRef 的同形独立实现,跨包不互
// import 是仓内既有纪律)。
func aggStableRef(p string) bool {
	if p == "" || len(p) > 4096 {
		return false
	}
	if !strings.HasPrefix(p, "/dev/disk/by-id/") && !strings.HasPrefix(p, "/dev/disk/by-path/") {
		return false
	}
	return !strings.ContainsAny(p, " \t\r\n\x00")
}

// hostMemberRefsDoc 是成员引用解析腿的请求形状:major:minor → 稳定
// by-id/by-path 引用的方向(zfs 导入成员白名单的宿主半,naslo-rtam;
// resolve-ref 腿的逆向)。解析是本机事实(Glob by-id/by-path + stat
// rdev,stableMemberDeviceRefs),Core 进程看不见宿主 /dev/disk 世界。
type hostMemberRefsDoc struct {
	MajorMinors []string `json:"majorMinors"`
}

// memberRefs 是成员引用解析腿:stableMemberDeviceRefs 全有或全无——任一
// 成员解析不出稳定引用 = complete=false(调用方按「成员证据不完整」
// typed 拒绝,绝不部分白名单);世界零解析 = 空 refs + complete=false,
// 如实作答(缺席不是错误)。
func (f *storageHostFace) memberRefs(w http.ResponseWriter, r *http.Request) {
	var body hostMemberRefsDoc
	if !readHostBody(w, r, &body) {
		return
	}
	if len(body.MajorMinors) == 0 || len(body.MajorMinors) > 64 {
		writeTypedError(w, "storage host leg", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("storage host leg: member-ref resolution carries %d major:minor rows, want 1..64", len(body.MajorMinors))))
		return
	}
	refs := stableMemberDeviceRefs(body.MajorMinors)
	complete := len(refs) == len(body.MajorMinors)
	writeHostJSON(w, http.StatusOK, map[string]any{"refs": refs, "complete": complete})
}

// hostDirEntriesCap 是目录内容观察腿的应答上界:S8 探针只判「有内容/无
// 内容」,64 项早已越过判定线——超界截断不改变任何判定词(非空即非空)。
const hostDirEntriesCap = 64

// hostDirEntriesResult 是目录内容观察腿的应答:ok=true 携有界条目名与
// 截断词;失败按错误类作答(域探针的分类词形依赖错误类,与 stat 腿同规)。
type hostDirEntriesResult struct {
	OK         bool     `json:"ok"`
	Entries    []string `json:"entries,omitempty"`
	Truncated  bool     `json:"truncated,omitempty"`
	NotExist   bool     `json:"notExist,omitempty"`
	Permission bool     `json:"permission,omitempty"`
	Detail     string   `json:"detail,omitempty"`
}

// dirEntries 是目录内容观察腿(naslo-rtam;zfs mount S8 目标探针的
// 「占位内容」半——挂载表与 stat 两腿回答不了目标目录是否为空,盲挂
// 会遮蔽占位内容,zfs ops 的实机钉死行为)。有界读取(上界 +1 探截断),
// 读失败按类作答。
func (f *storageHostFace) dirEntries(w http.ResponseWriter, r *http.Request) {
	var body hostStatDoc
	if !readHostBody(w, r, &body) {
		return
	}
	if !filepath.IsAbs(body.Path) || len(body.Path) > 4096 {
		writeTypedError(w, "storage host leg", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("storage host leg: dir-entries path %q is not an absolute bounded path", body.Path)))
		return
	}
	dir, err := os.Open(body.Path)
	if err != nil {
		writeHostJSON(w, http.StatusOK, dirEntriesFailure(err))
		return
	}
	defer func() { _ = dir.Close() }()
	names, err := dir.ReadDir(hostDirEntriesCap + 1)
	if err != nil && !errors.Is(err, io.EOF) {
		// io.EOF 是 os.File.ReadDir 对「已到目录末尾」的正常作答(空目录
		// 恒为空切片+io.EOF;naslo-0o2m VM 轮实机:遗留的空挂载点叶被
		// 误判 contents unreadable,zfs mount 探针恒拒)。EOF=读到的
		// 条目即全部,照常作答。
		writeHostJSON(w, http.StatusOK, dirEntriesFailure(err))
		return
	}
	truncated := len(names) > hostDirEntriesCap
	if truncated {
		names = names[:hostDirEntriesCap]
	}
	entries := make([]string, 0, len(names))
	for _, entry := range names {
		entries = append(entries, entry.Name())
	}
	writeHostJSON(w, http.StatusOK, hostDirEntriesResult{OK: true, Entries: entries, Truncated: truncated})
}

// dirEntriesFailure 把目录读取失败按错误类折成结构化作答(域对读失败
// 统一 fail closed,需要的是类不是栈)。
func dirEntriesFailure(err error) hostDirEntriesResult {
	res := hostDirEntriesResult{Detail: err.Error()}
	switch {
	case errors.Is(err, fs.ErrNotExist):
		res.NotExist = true
	case errors.Is(err, fs.ErrPermission):
		res.Permission = true
	}
	return res
}

// mountTable 是挂载表读取腿(域 MountTableReader 的宿主半):/proc/self/
// mountinfo 全文。读失败 typed 上抛——域探针按 MOUNT_TARGET_UNOBSERVABLE
// fail closed,不把读不出当成"没挂载"。
func (f *storageHostFace) mountTable(w http.ResponseWriter, r *http.Request) {
	raw, err := (storage.DeviceMountTargetReader{}).ReadMountTable(r.Context())
	if err != nil {
		writeHostErr(w, err)
		return
	}
	writeHostJSON(w, http.StatusOK, map[string]string{"table": raw})
}

// readFstab 是 fstab 读取腿:只读装配常量落点(无路径参数——这不是任意
// 文件读面;Core 侧 MountApplyOptions.FSTabPath 与本落点同词,漂移在
// ExpectedHash 门 fail-closed)。读失败按结构化作答(域对任何读失败统一
// 按「fstab 不可观察」fail closed,不需要错误类)。
func (f *storageHostFace) readFstab(w http.ResponseWriter, r *http.Request) {
	raw, err := os.ReadFile(hostFSTabPathManager)
	if err != nil {
		writeHostJSON(w, http.StatusOK, hostStatFailure{Detail: err.Error()})
		return
	}
	writeHostJSON(w, http.StatusOK, map[string]any{"ok": true, "fstab": string(raw)})
}

// hostStatDoc 是 stat 腿的请求/应答形状。mode 是 os.FileMode 的位形
// (uint32,JSON 按数值往返);rdev 是 st_rdev 原值(Core 侧重建
// syscall.Stat_t 供域探针的 devNumberFromStat 消费——同 OS 同构建)。
type hostStatDoc struct {
	Path   string `json:"path"`
	Follow bool   `json:"follow"`
}

type hostStatResult struct {
	OK    bool   `json:"ok"`
	Mode  uint32 `json:"mode"`
	Size  int64  `json:"size"`
	Rdev  uint64 `json:"rdev"`
	IsDir bool   `json:"isDir"`
}

// hostStatFailure 是 stat 腿的失败应答:错误类(notExist/permission)是
// 域探针分类词形(statRefusal)的输入,必须跨通道保真。
type hostStatFailure struct {
	OK         bool   `json:"ok"`
	NotExist   bool   `json:"notExist,omitempty"`
	Permission bool   `json:"permission,omitempty"`
	Detail     string `json:"detail,omitempty"`
}

// statPath 是宿主文件事实腿(域 MountApplyOptions.LstatDevice/StatTarget
// 缝的宿主半):探测记录设备引用与挂载点存在性/类型。错误按类作答。
func (f *storageHostFace) statPath(w http.ResponseWriter, r *http.Request) {
	var body hostStatDoc
	if !readHostBody(w, r, &body) {
		return
	}
	var (
		fi  os.FileInfo
		err error
	)
	if body.Follow {
		fi, err = os.Stat(body.Path)
	} else {
		fi, err = os.Lstat(body.Path)
	}
	if err != nil {
		res := hostStatFailure{Detail: err.Error()}
		switch {
		case errors.Is(err, fs.ErrNotExist):
			res.NotExist = true
		case errors.Is(err, fs.ErrPermission):
			res.Permission = true
		}
		writeHostJSON(w, http.StatusOK, res)
		return
	}
	res := hostStatResult{OK: true, Mode: uint32(fi.Mode()), Size: fi.Size(), IsDir: fi.IsDir()}
	if sys, ok := fi.Sys().(*syscall.Stat_t); ok && sys != nil {
		res.Rdev = uint64(sys.Rdev)
	}
	writeHostJSON(w, http.StatusOK, res)
}

// ---------------------------------------------------------------------------
// 以下为 cmd/nasd 效应/观察适配器的过渡复制(本包既定装配纪律:改包名、
// 按需裁剪,原文件纪律说明保留)。裁剪说明:聚合通道预检
// (redundantEffectRouter.preflightAggregationChannel)不复制(naslo-0o2m
// 起):那个预检防的是「特权腿缺席时生产身份直跑必拒的必败路径」
// (naslo-tr4p/n1fi——合一形态里存在直跑路径);两进程下效应只有 agg 腿一
// 条路,通道层与执行端的 typed 拒绝逐字透传,预检没有消费者(纪律 10)。
// agg/call 腿(naslo-rtam)与冗余创建面(naslo-0o2m):前者开放 boot 五类 +
// 冗余创建十四类 + zfs 销毁两类(naslo-zq3u)的封闭表(aggClassWhitelist),
// scrub/export 类不在表内——缺席链的受控腿仍然不开;redundantFormatEffect
// (聚合/分区节点格式化腿)随冗余创建链、helperDestroyEffect(擦除效应)
// 随销毁链(naslo-zq3u,effects/wipe 腿的宿主半)转正为生产路径。
// ---------------------------------------------------------------------------

// nasd 侧格式化效应拒绝的 reason token(Details["reason"],封闭词表)。
const (
	// ReasonHelperUnreachable:helper socket 拨号失败(缺席/未监听/权限)
	// ——效应未发出,依赖恢复后经完整创建流显式重发。
	ReasonHelperUnreachable = "HELPER_UNREACHABLE"
	// ReasonFormatCallInterrupted:呼叫已发出而传输层失联/应答不可解析
	// ——mkfs 可能已在目标盘落地,结果不明,绝不自动重试。
	ReasonFormatCallInterrupted = "FORMAT_CALL_INTERRUPTED"
	// ReasonFormatReceiptUnproven:helper 应答解不出新文件系统身份
	// ——效应没有自证,按结果不明处理。
	ReasonFormatReceiptUnproven = "FORMAT_RECEIPT_UNPROVEN"
)

// nasd 侧分区效应拒绝的 reason token(存储初始化链;拨号腿与格式化效应
// 共用 ReasonHelperUnreachable)。
const (
	// ReasonPartitionCallInterrupted:呼叫已发出而传输层失联/应答不可
	// 解析——parted 可能已在目标盘落地,结果不明,绝不自动重试。
	ReasonPartitionCallInterrupted = "PARTITION_CALL_INTERRUPTED"
	// ReasonPartitionReceiptUnproven:helper 应答解不出读回认账的表事实
	// ——效应没有自证,按结果不明处理。
	ReasonPartitionReceiptUnproven = "PARTITION_RECEIPT_UNPROVEN"
	// ReasonInitStableRefAbsent:初始化目标在本机解析不到 by-id/by-path
	// 稳定引用——内核别名永不进破坏性请求(词形腿,效应之前拒绝)。
	ReasonInitStableRefAbsent = "INIT_STABLE_REF_ABSENT"
)

// formatCommandCaller 是 helper 命令面的消费方窄接口(*helper.Client 满足;
// 测试注入替身;cmd/nasd 同名接口的过渡复制)。
type formatCommandCaller interface {
	Call(ctx context.Context, action string, payload any) (json.RawMessage, error)
}

// helperFormatEffect 是单盘创建链的真实格式化效应(cmd/nasd(已退役,naslo-mht4)/storage_
// wiring.go 同名适配的过渡复制,三态语义逐字同形):
//   - helper 不可达(拨号失败)= typed DEPENDENCY_BLOCKED——零副作用;
//   - helper 决策拒绝 = wire 码逐字透传;
//   - 呼叫发出后失联、应答不可解析、收据无 FSUUID = typed
//     OPERATION_UNCERTAIN——效应可能已落地,绝不自动重试。
type helperFormatEffect struct {
	caller formatCommandCaller
}

func (e helperFormatEffect) FormatDevice(ctx context.Context, req storage.FormatRequest) (storage.FormatReceipt, error) {
	// 证据前置:无闸核验证据的格式化是盲格式化,在呼叫 helper 之前拒绝。
	if req.MajorMinor == "" || req.SizeBytes <= 0 {
		return storage.FormatReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"format effect requires the gate-verified target evidence (major:minor and size); refusing a blind format",
			"deviceRef", req.DeviceRef, "fsType", req.FSType)
	}
	action, ok := helper.FormatActionFor(req.FSType)
	if !ok {
		return storage.FormatReceipt{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("no helper format action family covers fsType %q; single-disk creation refuses before any destructive step", req.FSType),
			"reason", helper.ReasonFormatFamilyAbsent, "fsType", req.FSType)
	}
	resultRaw, err := e.caller.Call(ctx, action, helper.FormatPayload{
		Device:     req.DeviceRef,
		FSType:     req.FSType,
		MajorMinor: req.MajorMinor,
		Serial:     req.Serial,
		SizeBytes:  req.SizeBytes,
	})
	if err != nil {
		return storage.FormatReceipt{}, formatEffectCallError(err)
	}
	var result helper.FormatResult
	if err := jsonx.DecodeStrict(resultRaw, &result); err != nil {
		return storage.FormatReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("format of %s returned an unparseable receipt; the effect may have landed", req.DeviceRef),
			"reason", ReasonFormatReceiptUnproven)
	}
	if result.FSUUID == "" {
		return storage.FormatReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("format of %s carried no filesystem identity; refusing to settle on an unobserved receipt", req.DeviceRef),
			"reason", ReasonFormatReceiptUnproven)
	}
	return storage.FormatReceipt{DeviceRef: req.DeviceRef, FSType: result.FSType, FSUUID: result.FSUUID}, nil
}

// formatEffectCallError 把 helper 呼叫错误折成诚实三态(过渡复制):拨号
// 失败 = 依赖缺席(零副作用,DEPENDENCY_BLOCKED);wire 决策逐字透传;
// 发出后失联 = 结果不明(OPERATION_UNCERTAIN——效应可能已落地)。
func formatEffectCallError(err error) error {
	if isDialFailure(err) {
		return errs.E(errs.CodeDependencyBlocked,
			"nas-helper is unreachable: "+err.Error(),
			"reason", ReasonHelperUnreachable)
	}
	var e *errs.Error
	if errors.As(err, &e) {
		return err // helper 的 typed 决策原样上抛,不二次包装
	}
	return errs.E(errs.CodeOperationUncertain,
		"format call failed after dispatch (the effect may have landed): "+err.Error(),
		"reason", ReasonFormatCallInterrupted)
}

// isDialFailure 区分"呼叫未发出"(拨号层失败:socket 缺席/未监听/权限)
// 与"呼叫已发出"(此后的一切)。前者零副作用可按依赖缺席处理;后者必须
// 按结果不明处理——mkfs 不可能从线上召回。
func isDialFailure(err error) bool {
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return true
	}
	return errors.Is(err, fs.ErrNotExist) ||
		errors.Is(err, syscall.ECONNREFUSED) ||
		errors.Is(err, syscall.EACCES) ||
		errors.Is(err, syscall.ENOENT)
}

// helperPartitionEffect 是初始化链的分区表效应(cmd/nasd(已退役,naslo-mht4)/storage_init_
// wiring.go 同名适配的过渡复制,三态折叠与格式化效应逐字同形)。
type helperPartitionEffect struct {
	caller formatCommandCaller
}

func (e helperPartitionEffect) MakeLabel(ctx context.Context, req storage.MakeLabelRequest) (storage.PartitionLabelReceipt, error) {
	if req.MajorMinor == "" || req.SizeBytes <= 0 {
		return storage.PartitionLabelReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"partition effect requires the gate-verified target evidence (major:minor and size); refusing a blind mklabel",
			"deviceRef", req.DeviceRef)
	}
	resultRaw, err := e.caller.Call(ctx, helper.ActionPartitionMkLabel, helper.PartitionMkLabelPayload{
		PartitionEvidence: helper.PartitionEvidence{
			Device: req.DeviceRef, MajorMinor: req.MajorMinor,
			Serial: req.Serial, SizeBytes: req.SizeBytes,
		},
		Label: req.Label,
	})
	if err != nil {
		return storage.PartitionLabelReceipt{}, formatEffectCallError(err)
	}
	var result helper.PartitionMkLabelResult
	if err := jsonx.DecodeStrict(resultRaw, &result); err != nil {
		return storage.PartitionLabelReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mklabel of %s returned an unparseable receipt; the effect may have landed", req.DeviceRef),
			"reason", ReasonPartitionReceiptUnproven)
	}
	return storage.PartitionLabelReceipt{DeviceRef: req.DeviceRef, Label: result.Label}, nil
}

func (e helperPartitionEffect) MakePart(ctx context.Context, req storage.MakePartRequest) (storage.PartitionReceipt, error) {
	if req.MajorMinor == "" || req.SizeBytes <= 0 {
		return storage.PartitionReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"partition effect requires the gate-verified target evidence (major:minor and size); refusing a blind mkpart",
			"deviceRef", req.DeviceRef)
	}
	resultRaw, err := e.caller.Call(ctx, helper.ActionPartitionMkPart, helper.PartitionMkPartPayload{
		PartitionEvidence: helper.PartitionEvidence{
			Device: req.DeviceRef, MajorMinor: req.MajorMinor,
			Serial: req.Serial, SizeBytes: req.SizeBytes,
		},
		Label: req.Label,
		// 分区名(naslo-0cbx):链内现铸的唯一词形原样入 payload。
		Name: req.PartitionName,
	})
	if err != nil {
		return storage.PartitionReceipt{}, formatEffectCallError(err)
	}
	var result helper.PartitionMkPartResult
	if err := jsonx.DecodeStrict(resultRaw, &result); err != nil {
		return storage.PartitionReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mkpart of %s returned an unparseable receipt; the effect may have landed", req.DeviceRef),
			"reason", ReasonPartitionReceiptUnproven)
	}
	if result.NodePath == "" {
		return storage.PartitionReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mkpart of %s carried no partition node; the effect may have landed", req.DeviceRef),
			"reason", ReasonPartitionReceiptUnproven)
	}
	// 分区节点的内核身份与容量由本面从收据引用现取(域看不见分区台账;
	// helper 的读回认账了条目事实,这里补齐格式化效应需要的证据)。节点
	// 此刻不可解析(内核/udev 竞态)= typed 拒绝——证据读不到的分区永不
	// 格式化,fail closed。分区节点 sysfs 无 device/serial——serial 腿读
	// 得为空,证据形状不变。
	majorMinor, sizeBytes, _, err := assembledDeviceEvidence(result.NodePath)
	if err != nil {
		return storage.PartitionReceipt{}, err
	}
	return storage.PartitionReceipt{
		DeviceRef: req.DeviceRef, NodePath: result.NodePath, Number: result.Number,
		Label: result.Label, MajorMinor: majorMinor, SizeBytes: sizeBytes,
	}, nil
}

// initPartitionFormatEffect 是分区文件系统效应的适配(过渡复制):分区
// 节点不在扫描台账,域按收据引用调用且不带可复核证据——本适配从收据锚
// 定的节点现取内核身份与容量再走 helperFormatEffect 的同一通道。
type initPartitionFormatEffect struct {
	caller formatCommandCaller
}

func (e initPartitionFormatEffect) FormatPartition(ctx context.Context, req storage.PartitionFormatRequest) (storage.FormatReceipt, error) {
	return redundantFormatEffect{caller: e.caller}.FormatDevice(ctx, storage.FormatRequest{
		DeviceRef: req.DeviceRef,
		FSType:    req.FSType,
	})
}

// redundantFormatEffect 是聚合/分区节点格式化腿的效应适配(过渡复制):
// 证据从收据锚定的设备引用现取 boot 期内核身份与 sysfs 容量,再走
// helperFormatEffect 的同一通道(三态折叠逐字同形)。
type redundantFormatEffect struct {
	caller formatCommandCaller
}

func (e redundantFormatEffect) FormatDevice(ctx context.Context, req storage.FormatRequest) (storage.FormatReceipt, error) {
	// serial 腿保持既有裁决:聚合/分区节点 sysfs 无 device/serial,读得
	// 为空——证据形状仍是 rdev+容量,不因证据函数扩展而改变该腿行为。
	majorMinor, sizeBytes, _, err := assembledDeviceEvidence(req.DeviceRef)
	if err != nil {
		return storage.FormatReceipt{}, err
	}
	return helperFormatEffect{caller: e.caller}.FormatDevice(ctx, storage.FormatRequest{
		DeviceRef:  req.DeviceRef,
		FSType:     req.FSType,
		MajorMinor: majorMinor,
		SizeBytes:  sizeBytes,
	})
}

// assembledDeviceEvidence 从聚合/分区设备引用现取内核身份、容量与盘
// serial(cmd/nasd 同名函数的过渡复制:stat st_rdev + sysfs size +
// device/serial;helper 门按同一组事实独立复核)。serial 是尽力腿。
func assembledDeviceEvidence(ref string) (string, int64, string, error) {
	fi, err := os.Stat(ref)
	if err != nil {
		return "", 0, "", errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("the assembled device %s is not resolvable on this host; refusing a blind format of the aggregation", ref),
			"deviceRef", ref, "cause", err.Error())
	}
	if fi.Mode()&os.ModeDevice == 0 || fi.Mode()&os.ModeCharDevice != 0 {
		return "", 0, "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("the assembled device %s is not a block device node", ref),
			"deviceRef", ref)
	}
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return "", 0, "", errs.E(errs.CodeInternal,
			"assembled device stat carries no stat_t", "deviceRef", ref)
	}
	rdev := uint64(sys.Rdev)
	major := (rdev >> 8) & 0xfff
	major |= (rdev >> 32) & ^uint64(0xfff)
	minor := rdev & 0xff
	minor |= (rdev >> 12) & ^uint64(0xff)
	majorMinor := strconv.FormatUint(major, 10) + ":" + strconv.FormatUint(minor, 10)
	raw, err := os.ReadFile("/sys/dev/block/" + majorMinor + "/size")
	if err != nil {
		return "", 0, "", errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("sysfs size of the assembled device %s is unreadable; a device the evidence cannot size is a device it must not format", ref),
			"deviceRef", ref, "majorMinor", majorMinor, "cause", err.Error())
	}
	sectors, parseErr := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if parseErr != nil || sectors <= 0 {
		return "", 0, "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("sysfs size of the assembled device %s is not a positive sector count", ref),
			"deviceRef", ref, "majorMinor", majorMinor)
	}
	return majorMinor, sectors * 512, memberSerialOf(majorMinor), nil
}

// memberSerialOf 读成员/节点盘的 sysfs serial(过渡复制):任何读失败一
// 律空串——该字段「未记录」就不参与比对,绝不因取不到 serial 拒绝整条链。
func memberSerialOf(majorMinor string) string {
	raw, err := os.ReadFile("/sys/dev/block/" + majorMinor + "/device/serial")
	if err != nil {
		return ""
	}
	return strings.TrimSpace(string(raw))
}

// resolveDeviceRefByRdev 是设备引用解析的生产腿(cmd/nasd(已退役,naslo-mht4)/storage_scan.go
// 同名函数的过渡复制;naslo-8rsl 曾按「该族缺席」裁剪,本竖切挂载创建/
// 初始化族即恢复):stat(跟随符号链接)→ st_rdev 的 huge dev_t 解码。
func resolveDeviceRefByRdev(ref string) (string, error) {
	st, err := os.Stat(ref)
	if err != nil {
		return "", fmt.Errorf("stat %s: %w", ref, err)
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return "", errs.E(errs.CodeInternal, "device ref stat carries no stat_t", "ref", ref)
	}
	major := (sys.Rdev >> 8) & 0xfff
	major |= (sys.Rdev >> 32) & ^uint64(0xfff)
	minor := sys.Rdev & 0xff
	minor |= (sys.Rdev >> 12) & ^uint64(0xff)
	return fmt.Sprintf("%d:%d", major, minor), nil
}

// stableMemberDeviceRefs 把每个 major:minor 解析到真实 by-id/by-path 引用
// (cmd/nasd 同名函数的过渡复制):任一成员缺稳定引用即整体返回 nil——
// 方案面不出携带部分引用的破坏性候选。
func stableMemberDeviceRefs(majorMinors []string) []string {
	if len(majorMinors) == 0 {
		return nil
	}
	byMajorMinor := make(map[string]string, len(majorMinors))
	for _, pattern := range []string{"/dev/disk/by-id/*", "/dev/disk/by-path/*"} {
		candidates, err := filepath.Glob(pattern)
		if err != nil {
			continue
		}
		for _, ref := range candidates {
			if len(ref) > 4096 || strings.ContainsAny(ref, " \t\r\n\x00") {
				continue
			}
			majorMinor, err := resolveDeviceRefByRdev(ref)
			if err != nil || byMajorMinor[majorMinor] != "" {
				continue
			}
			byMajorMinor[majorMinor] = ref
		}
	}
	refs := make([]string, 0, len(majorMinors))
	for _, majorMinor := range majorMinors {
		ref := byMajorMinor[majorMinor]
		if ref == "" {
			return nil
		}
		refs = append(refs, ref)
	}
	return refs
}

// stableDeviceRef 把单个 major:minor 解析到观察到的稳定引用(过渡复制)。
func stableDeviceRef(majorMinor string) string {
	refs := stableMemberDeviceRefs([]string{majorMinor})
	if len(refs) != 1 {
		return ""
	}
	return refs[0]
}

// probedStorageCapabilities 是方案面能力探测的 Manager 装配形状(nasd
// 同名函数的按需裁剪,naslo-0o2m 起扩入冗余后端声明):单盘创建链经编排
// 缝真实在位(HostFSSingleDisk),格式化能力按 helper 内省面现取;冗余
// 后端按「该后端创建链(效应 + 收据读回两腿)经 agg 腿执行的
// storage.agg.<class> 动作全部在 helper 在册」声明(aggChainClasses 同表
// ——执行 = 通道,通道动作在册是唯一可执行事实;Core 侧域链与 agg 腿
// 已随 naslo-0o2m 挂载,方案面声明与执行端同源);缺席任一腿,链在收据
// 读回之前必拒,方案面不出。块设备后端(mdadm/LVM)的上层格式化腿走
// helper 格式化动作族,格式化能力缺席时它们的创建链必拒,声明随之缺席;
// btrfs 的 mkfs 是自己的受控类,不依赖 helper 格式化族。已有目录导入/
// 远程挂载在装配位缺席,如实不声明——方案面不冒充本装配执行不了的链
// (纪律 5/7:声明的就是真实装配且此刻可执行的)。
func probedStorageCapabilities(ctx context.Context,
	helperTypes func(context.Context) ([]string, error)) storage.BackendCapabilities {
	caps := storage.BackendCapabilities{HostFSSingleDisk: true}
	actions, err := helperTypes(ctx)
	if err != nil {
		log.Printf("nas-manager storage plan: helper %s probe failed; channel capabilities stay undeclared: %v",
			helper.ActionRegistryTypes, err)
		actions = nil
		// 探测失灵是「判不了」不是「判了没有」:域面据此签字
		// GOAL_FORMAT_PROBE_UNAVAILABLE,不定性为机器不支持。
		caps.FormatProbeUnavailable = true
	}
	caps.HostFSFormats = registeredFormatFSTypes(actions)
	registered := func(action string) bool { return slices.Contains(actions, action) }
	declare := func(backend string, planner storage.RedundancyPlanner, needsFormat bool, classes ...string) {
		if needsFormat && len(caps.HostFSFormats) == 0 {
			return
		}
		for _, class := range classes {
			if !registered(helper.AggActionName(class)) {
				return
			}
		}
		caps.RedundantBackends = append(caps.RedundantBackends, backend)
		caps.RedundancyPlanners = append(caps.RedundancyPlanners, planner)
	}
	// 受控腿清单 = aggChainClasses(创建效应 + 收据读回):与 agg/call 腿
	// 的封闭表同源(子集关系由钉测钉死),方案面声明与执行端从此同表。
	// mergerfs 的创建链单腿(聚合挂载;零格式化,不依赖 helper 格式化族);
	// zfs 的创建链五类(建池+GUID 读回+建数据集+属性读回+数据集挂载);
	// 池就是原生结构,零上层格式化。
	declare(storage.BackendMDADM, mdadm.Planner{}, true, aggChainClasses(storage.BackendMDADM)...)
	declare(storage.BackendLVM, lvm.Planner{}, true, aggChainClasses(storage.BackendLVM)...)
	declare(storage.BackendBtrfs, btrfs.Planner{}, false, aggChainClasses(storage.BackendBtrfs)...)
	declare(storage.BackendMergerfs, mergerfs.Planner{}, false, aggChainClasses(storage.BackendMergerfs)...)
	declare(storage.BackendZFS, zfs.Planner{}, false, aggChainClasses(storage.BackendZFS)...)
	return caps
}

// registeredFormatFSTypes 从 helper 实际注册动作名集导出本机可执行的
// 文件系统集(disk.format.<fs> 的 <fs> 后缀;排序保证确定序;过渡复制)。
func registeredFormatFSTypes(actions []string) []string {
	var out []string
	for _, action := range actions {
		if fsType, ok := strings.CutPrefix(action, helper.ActionFormatPrefix); ok && fsType != "" {
			out = append(out, fsType)
		}
	}
	slices.Sort(out)
	return out
}

// nasd 侧擦除效应拒绝的 reason token(销毁链;拨号腿与格式化效应共用
// ReasonHelperUnreachable)。
const (
	// ReasonWipeCallInterrupted:呼叫已发出而传输层失联/应答不可解析
	// ——wipefs 可能已在目标盘落地,结果不明,绝不自动重试。
	ReasonWipeCallInterrupted = "WIPE_CALL_INTERRUPTED"
	// ReasonWipeReceiptUnproven:helper 应答解不出签名缺席确认——效应
	// 没有自证,按结果不明处理。
	ReasonWipeReceiptUnproven = "WIPE_RECEIPT_UNPROVEN"
)

// wipeTargetPattern 是 boot 期内核身份的封闭形状(major:minor 十进制;
// 销毁链的目标锚——引用词形由本装配从它渲染)。
var wipeTargetPattern = regexp.MustCompile(`^[0-9]+:[0-9]+$`)

// wipeDeviceRef 从闸核验的 boot 期证据渲染销毁效应的设备引用词形:
// /dev/block/<major:minor>(udev 标准词形,指向真实设备节点的 symlink;
// helper 门按符号链接跟随解析到真实节点后以 st_rdev+sysfs 容量独立
// 复核——词形只是载体,身份锚仍是内核证据)。缺 udev 的环境中该词形
// 缺席 = helper 门 TARGET_DEVICE_ABSENT(fail-closed,如实拒绝)。
func wipeDeviceRef(majorMinor string) (string, error) {
	if !wipeTargetPattern.MatchString(majorMinor) {
		return "", errs.E(errs.CodeSchemaInvalid,
			"wipe target must be a major:minor kernel identity",
			"field", "majorMinor", "majorMinor", majorMinor)
	}
	return "/dev/block/" + majorMinor, nil
}

// helperDestroyEffect 是销毁链的真实擦除效应(naslo-zq3u 转正;cmd/nasd(已退役,naslo-mht4)/
// storage_wiring.go 同名适配的过渡复制,三态语义与 helperFormatEffect
// 同形):
//   - helper 不可达(拨号失败)= typed DEPENDENCY_BLOCKED——零副作用;
//   - helper 决策拒绝(目标二次核验/未知动作/观察到失败)= wire 码
//     逐字透传(挂载中的盘 = TARGET_IN_USE,零效应);
//   - 呼叫发出后失联、应答不可解析、收据无签名缺席确认 = typed
//     OPERATION_UNCERTAIN——效应可能已在目标盘落地,执行面原样上抛、
//     零台账行,不存在隐式自动重试。
type helperDestroyEffect struct {
	caller formatCommandCaller
}

func (e helperDestroyEffect) WipeDevice(ctx context.Context, req storage.DestroyRequest) (storage.DestroyReceipt, error) {
	// 证据前置:无闸核验证据的擦除是盲擦除,在呼叫 helper 之前拒绝。
	// FSUUID 同为必需证据(naslo-n1wb 裁决 A、naslo-lqcj 架构 §5.1 同门):
	// helper 写前匹配腿对着它核对,缺期望 UUID 的呼叫到不了 helper。
	if req.MajorMinor == "" || req.SizeBytes <= 0 || req.FSUUID == "" {
		return storage.DestroyReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"destroy effect requires the gate-verified target evidence (major:minor, size and the precheck-observed fs uuid); refusing a blind wipe",
			"majorMinor", req.MajorMinor)
	}
	ref, err := wipeDeviceRef(req.MajorMinor)
	if err != nil {
		return storage.DestroyReceipt{}, err
	}
	resultRaw, err := e.caller.Call(ctx, helper.WipeActionName(), helper.WipePayload{
		Device:     ref,
		MajorMinor: req.MajorMinor,
		Serial:     req.Serial,
		SizeBytes:  req.SizeBytes,
		FSUUID:     req.FSUUID,
	})
	if err != nil {
		return storage.DestroyReceipt{}, wipeEffectCallError(err)
	}
	var result helper.WipeResult
	if err := jsonx.DecodeStrict(resultRaw, &result); err != nil {
		return storage.DestroyReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("wipe of %s returned an unparseable receipt; the effect may have landed", ref),
			"reason", ReasonWipeReceiptUnproven)
	}
	if !result.Cleared {
		return storage.DestroyReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("wipe of %s carried no signature-absence confirmation; refusing to settle on an unobserved receipt", ref),
			"reason", ReasonWipeReceiptUnproven)
	}
	return storage.DestroyReceipt{DeviceRef: ref, Cleared: result.Cleared}, nil
}

// wipeEffectCallError 把 helper 呼叫错误折成诚实三态(与格式化效应同一
// 折叠规则,token 换擦除词表)。
func wipeEffectCallError(err error) error {
	if isDialFailure(err) {
		return errs.E(errs.CodeDependencyBlocked,
			"nas-helper is unreachable: "+err.Error(),
			"reason", ReasonHelperUnreachable)
	}
	var e *errs.Error
	if errors.As(err, &e) {
		return err // helper 的 typed 决策原样上抛,不二次包装
	}
	return errs.E(errs.CodeOperationUncertain,
		"wipe call failed after dispatch (the effect may have landed): "+err.Error(),
		"reason", ReasonWipeCallInterrupted)
}
