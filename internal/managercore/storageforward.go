package managercore

// storageforward.go — Manager storage 管理面的跨进程转发形状(naslo-ca0d;
// 冗余族 naslo-0o2m、销毁族 naslo-zq3u 同族接入):api.StorageSpacesSurface
// 的本装配实现。编排裁决(face_storage.go 文件头同文):域链(SingleDisk-
// Creator/DiskInitializer/RedundantSpaceCreator/DestroyPrechecker/Space-
// Destroyer/ZFSSpaceDestroyer)整体在 Core——本面把闸放行前的产品请求转发
// 给 Core 侧链动词(/api/v1/service/storage/chains/*,台账协调子树同族:服
// 务令牌 + typed 信封逐字透传),Core 编排域链、经 storagehost.go 的宿主腿
// 回取观察事实与执行效应。本面零域链零台账:管理授权(admin 门)在本面逐
// 请求核验之后才发生转发——授权裁决权的 Manager 半边不因编排外移。
//
// 三态纪律(链动词的传输层落点,与 coreclient_storage.go 同规):
//   - 呼叫发出后失联/应答不可解析 = typed OPERATION_UNCERTAIN——链状态
//     不明(Core 台账可能已落行),消费方观察(GET spaces/disks)后再决
//     定,绝不盲重试(重发 = 二次格式化,必须显式受控);
//   - 对端 typed 信封(四拒腿闸/SCHEMA/UNCERTAIN/CONFLICT)逐字重建透传
//     ——授权裁决权(CAS/存在性/破坏性闸)单点在对端域函数;
//   - 读动词失败 = SERVER_BUSY(本面无独立读动词;链动词是写语义)。
//
// 诚实缺席(ExportSpace/ImportExportedPool):typed NOT_IMPLEMENTED
// (501,Terminal——重试与换会话都不改变答案,缺席词保留给真正缺席的装
// 配)。缺席理由:zfs export/import 族叠加池台账(zfs 记录行)的归属裁决,
// 独立批复。销毁族已随 naslo-zq3u 摘除缺席转转发(同族形状:链动词
// /api/v1/service/storage/chains/destroy-precheck|destroy-plan|destroy;
// 卸载/撤条腿走既有 mount/call 腿的白名单动词,擦除效应经 effects/wipe
// 腿,zfs 池动词经 agg 腿新开的销毁两类——缺席清单相应收缩)。

import (
	"context"
	"fmt"

	"naslo/internal/api"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/helper"
)

// Core 链动词端点(台账协调子树同族路径;serviceface.go 门内,路径同词
// 钉住,任一侧漂移即红)。
const (
	coreChainCreateDiskPath      = "/api/v1/service/storage/chains/create-disk"
	coreChainDiskInitPath        = "/api/v1/service/storage/chains/disk-init"
	coreChainCreateRedundantPath = "/api/v1/service/storage/chains/create-redundant"
	// 销毁族链动词(naslo-zq3u;域链整体在 Core,预检/预览虽零写入但事实
	// 基座——空间/绑定/台账行与宿主观察——都在对端,同族走链形状)。
	coreChainDestroyPrecheckPath = "/api/v1/service/storage/chains/destroy-precheck"
	coreChainDestroyPlanPath     = "/api/v1/service/storage/chains/destroy-plan"
	coreChainDestroyPath         = "/api/v1/service/storage/chains/destroy"
)

// coreChainSpaces 实现 api.StorageSpacesSurface:方案展示在本进程裁决
// (纯呈现,观察与能力事实都是 Manager 本机事实),创建/初始化/冗余/销毁
// 链转发 Core,缺席族(zfs export/import)typed 诚实缺席。
type coreChainSpaces struct {
	ledger spaceLedgerClient
	coord  *storage.DeviceScanCoordinator
	caps   capabilitySource
}

// capabilitySource/capabilityFunc 是方案面的能力探测缝(nasd 同名形状的
// 过渡复制):生产实现按执行端同一事实来源现取(helper registry.types);
// 测试注入替身。能力事实按方案请求现取,不做 boot 期一次性快照。
type capabilitySource interface {
	Capabilities(ctx context.Context) storage.BackendCapabilities
}

type capabilityFunc func(ctx context.Context) storage.BackendCapabilities

func (f capabilityFunc) Capabilities(ctx context.Context) storage.BackendCapabilities {
	return f(ctx)
}

// chainCallDoc 是链动词的请求体:actor 是 Manager 门核验后的会话主体
// (登记腿审计行的落账主体,与基线确认的 actorUid 同词),request 是产品
// 请求逐字段透传(wire 形状与 api 面同源,本面零改写零裁决)。
type chainCallDoc struct {
	Actor   string `json:"actor"`
	Request any    `json:"request"`
}

// callChain 发链动词并按三态折叠错误(ledger 客户端同一 post 折叠词:
// 失联 OPERATION_UNCERTAIN、typed 信封逐字重建、不可解析 INTERNAL)。
func (s coreChainSpaces) callChain(ctx context.Context, path string, actor string, req any, out any) error {
	return s.ledger.post(ctx, path, chainCallDoc{Actor: actor, Request: req}, out)
}

// Plan 方案展示(纯读,不授权):本机扫描(按需新鲜化)+ 本机能力现取
// → 域 PlanCreation 纯函数 → wire 投影。零 Core 参与——方案依据的全部
// 事实都是 Manager 本机事实。
func (s coreChainSpaces) Plan(ctx context.Context, goal string) (api.StoragePlanView, error) {
	scan, _, err := s.coord.EnsureFresh(ctx)
	if err != nil {
		return api.StoragePlanView{}, err
	}
	plan, err := storage.PlanCreation(storage.CreationGoal(goal), s.caps.Capabilities(ctx), scan)
	if err != nil {
		return api.StoragePlanView{}, err
	}
	out := api.StoragePlanView{
		Goal:              string(plan.Goal),
		Coverage:          plan.Coverage,
		UnsupportedReason: plan.UnsupportedReason,
		Options:           make([]api.StorageOptionView, len(plan.Options)),
	}
	for i, o := range plan.Options {
		device, deviceOK := plannedDevice(scan, o.DeviceMajorMinor)
		memberWWNs, memberSerials, memberSizes := plannedMemberExpectations(scan, o.MemberMajorMinors)
		out.Options[i] = api.StorageOptionView{
			Kind:                    o.Kind,
			DeviceMajorMinor:        o.DeviceMajorMinor,
			DeviceName:              o.DeviceName,
			DeviceRef:               stableDeviceRef(o.DeviceMajorMinor),
			ExpectedWWN:             device.WWN,
			ExpectedSerial:          device.Serial,
			ExpectedSizeBytes:       observedSize(device, deviceOK),
			CapacityBytes:           o.CapacityBytes,
			FileSystem:              o.FileSystem,
			Risks:                   o.Risks,
			Backend:                 o.Backend,
			Layout:                  o.Layout,
			UsableBytes:             o.UsableBytes,
			MinimumMembers:          o.MinimumMembers,
			MemberMajorMinors:       append([]string(nil), o.MemberMajorMinors...),
			MemberNames:             append([]string(nil), o.MemberNames...),
			MemberDeviceRefs:        stableMemberDeviceRefs(o.MemberMajorMinors),
			MemberExpectedWWNs:      memberWWNs,
			MemberExpectedSerials:   memberSerials,
			MemberExpectedSizeBytes: memberSizes,
		}
	}
	return out, nil
}

// plannedDevice 从产出方案的同一笔扫描取设备事实(cmd/nasd 同名函数的
// 过渡复制):major:minor 是 join 键,缺席事实不用更新观察替代。
func plannedDevice(scan *storage.CommittedScan, majorMinor string) (storage.ObservedDevice, bool) {
	if scan == nil || majorMinor == "" {
		return storage.ObservedDevice{}, false
	}
	for _, judged := range scan.Judged {
		if judged.Device.MajorMinor == majorMinor {
			return judged.Device, true
		}
	}
	return storage.ObservedDevice{}, false
}

// observedSize 返回观察容量(过渡复制;缺席 = 0,由方案的容量词如实呈现)。
func observedSize(device storage.ObservedDevice, ok bool) int64 {
	if !ok {
		return 0
	}
	return device.SizeBytes
}

// plannedMemberExpectations 携带所选扫描里已存在的最强身份事实(过渡复
// 制):数组按 majorMinors 对齐;不完整的容量向量使 create 在客户端不可
// 发起,而不是发送部分或猜测的身份证据。
func plannedMemberExpectations(scan *storage.CommittedScan, majorMinors []string) ([]string, []string, []int64) {
	if scan == nil || len(majorMinors) == 0 {
		return nil, nil, nil
	}
	wwns := make([]string, 0, len(majorMinors))
	serials := make([]string, 0, len(majorMinors))
	sizes := make([]int64, 0, len(majorMinors))
	for _, majorMinor := range majorMinors {
		device, ok := plannedDevice(scan, majorMinor)
		if !ok || device.SizeBytes <= 0 {
			return nil, nil, nil
		}
		wwns = append(wwns, device.WWN)
		serials = append(serials, device.Serial)
		sizes = append(sizes, device.SizeBytes)
	}
	return wwns, serials, sizes
}

// CreateSingleDisk 单盘创建链转发:请求逐字段透传,应答是 Core 侧投影的
// 台账重读行(api.StorageSpaceOutcomeView 同源词形,本面零再投影)。
func (s coreChainSpaces) CreateSingleDisk(ctx context.Context, req api.StorageCreateDiskRequest, actor string) (api.StorageSpaceOutcomeView, error) {
	var view api.StorageSpaceOutcomeView
	if err := s.callChain(ctx, coreChainCreateDiskPath, actor, req, &view); err != nil {
		return api.StorageSpaceOutcomeView{}, err
	}
	return view, nil
}

// InitDisk 磁盘初始化链转发。设备引用裁决与 nasd 同位(词形腿,效应之
// 前的 Manager 本机事实):观察面不投影 by-id 引用,请求只携带 major:minor
// + 身份期望——引用词形由本面以方案面同一解析器(stableDeviceRef)从
// boot 期身份现取;解析不到稳定引用的盘 typed 拒绝(内核名永不进破坏性
// 请求,ReasonInitStableRefAbsent 同词)。其余逐字段透传。
func (s coreChainSpaces) InitDisk(ctx context.Context, req api.StorageDiskInitRequest, actor string) (api.StorageDiskInitOutcomeView, error) {
	deviceRef := req.DeviceRef
	if deviceRef == "" {
		deviceRef = stableDeviceRef(req.DeviceMajorMinor)
		if deviceRef == "" {
			return api.StorageDiskInitOutcomeView{}, errs.E(errs.CodeDependencyBlocked,
				"the initialization target has no stable by-id/by-path reference on this host; refusing a destructive request carried by a kernel alias",
				"deviceMajorMinor", req.DeviceMajorMinor,
				"reason", ReasonInitStableRefAbsent)
		}
	}
	req.DeviceRef = deviceRef
	var view api.StorageDiskInitOutcomeView
	if err := s.callChain(ctx, coreChainDiskInitPath, actor, req, &view); err != nil {
		return api.StorageDiskInitOutcomeView{}, err
	}
	return view, nil
}

// coreTopologySurface 实现 api.SpaceTopologySurface(naslo-ca0d):拓扑
// 投影的协调读转发——行事实在 Core 直读、设备判定集经宿主腿回取,域纯
// 函数在 Core 侧闭合(读动词;通道失败 SERVER_BUSY,typed 透传)。
type coreTopologySurface struct {
	ledger spaceLedgerClient
}

func (s coreTopologySurface) Topology(ctx context.Context) (api.StorageSpaceTopologyView, error) {
	var view api.StorageSpaceTopologyView
	if err := s.ledger.get(ctx, "/api/v1/service/storage/topology", &view); err != nil {
		return api.StorageSpaceTopologyView{}, err
	}
	return view, nil
}

// absentChainVerb 是缺席族动词的统一词形:typed NOT_IMPLEMENTED(501,
// Terminal)——拒绝词如实指认缺席面,不冒充执行(纪律 5/7)。family 词
// 逐动词区分,缺席钉测按词断言。
func absentChainVerb(family string) error {
	return errs.E(errs.CodeNotImplemented,
		fmt.Sprintf("storage: the %s family is not mounted on this assembly: its cross-process chain verbs (intent retention, recovery adjudication and the unmount/undo effect legs) are a later vertical of the orchestration seam; the absence is pinned, not a degradation", family),
		"family", family)
}

// CreateRedundantSpace 冗余/聚合创建链转发(naslo-0o2m 摘除 501 缺席改转
// 发,create/init 同族形状):admin 门逐请求核验在前(authorize 由 api 面
// 的路由门完成,本面拿到的 actor 是核验后的会话主体);请求逐字段透传,
// 对端 typed 信封(逐成员四拒腿/串行闸/SCHEMA/UNCERTAIN)逐字重建透传,
// 应答是 Core 侧投影的台账重读行 + 效应收据(本面零再投影)。
func (s coreChainSpaces) CreateRedundantSpace(ctx context.Context, req api.StorageCreateRedundantSpaceRequest, actor string) (api.StorageRedundantSpaceOutcomeView, error) {
	var view api.StorageRedundantSpaceOutcomeView
	if err := s.callChain(ctx, coreChainCreateRedundantPath, actor, req, &view); err != nil {
		return api.StorageRedundantSpaceOutcomeView{}, err
	}
	return view, nil
}

// destroyRefDoc 是销毁预检/预览链动词的请求体:预检与预览零写入,体只
// 携空间身份(Core 半 local 解码同词形,任一侧漂移即契约破坏)。
type destroyRefDoc struct {
	SpaceUID string `json:"spaceUid"`
}

// destroyExecDoc 是销毁执行链动词的请求体:spaceUid 从产品路径转入体,
// anchor/confirm 是产品请求逐字段透传(actor 走 chainCallDoc 外层——
// storage.destroy 审计行的落账主体)。
type destroyExecDoc struct {
	SpaceUID string `json:"spaceUid"`
	Anchor   string `json:"anchor"`
	Confirm  bool   `json:"confirm"`
}

// DestroyPrecheck 销毁预检链转发(naslo-zq3u 摘除 501 缺席改转发,create/
// init 同族形状):admin 门已在前;零写入链,typed 拒绝(四拒腿)逐字
// 透传,应答是 Core 侧投影的预检事实(api.StorageDestroyPrecheckView
// 同源词形,本面零再投影)。
func (s coreChainSpaces) DestroyPrecheck(ctx context.Context, spaceUID string) (api.StorageDestroyPrecheckView, error) {
	var view api.StorageDestroyPrecheckView
	if err := s.callChain(ctx, coreChainDestroyPrecheckPath, "", destroyRefDoc{SpaceUID: spaceUID}, &view); err != nil {
		return api.StorageDestroyPrecheckView{}, err
	}
	return view, nil
}

// DestroyPlan 销毁预览链转发(同族形状):零写入,应答携决策锚——确认
// 对话的决策基座,typed 拒绝逐字透传。
func (s coreChainSpaces) DestroyPlan(ctx context.Context, spaceUID string) (api.StorageDestroyPlanView, error) {
	var view api.StorageDestroyPlanView
	if err := s.callChain(ctx, coreChainDestroyPlanPath, "", destroyRefDoc{SpaceUID: spaceUID}, &view); err != nil {
		return api.StorageDestroyPlanView{}, err
	}
	return view, nil
}

// Destroy 销毁执行链转发(naslo-zq3u):锚+确认门语义单点在 Core 域函数
// (confirm 缺席 428、锚失配 409、串行闸 OPERATION_IN_PROGRESS);链序
// 「卸载腿→擦除→写后必观察→台账结算」整体在 Core,卸载/撤条腿走既有
// mount/call 腿白名单动词,擦除经 effects/wipe 腿;应答是 Core 侧投影的
// 重读台账行 + 效应收据(本面零再投影)。actor 是 Manager 门核验后的会话
// 主体(storage.destroy 审计行的落账主体)。
func (s coreChainSpaces) Destroy(ctx context.Context, spaceUID string, req api.StorageDestroyRequest, actor string) (api.StorageDestroyOutcomeView, error) {
	var view api.StorageDestroyOutcomeView
	body := destroyExecDoc{SpaceUID: spaceUID, Anchor: req.Anchor, Confirm: req.Confirm}
	if err := s.callChain(ctx, coreChainDestroyPath, actor, body, &view); err != nil {
		return api.StorageDestroyOutcomeView{}, err
	}
	return view, nil
}

// ExportSpace zfs export 族:诚实缺席(文件头缺席裁决)。
func (s coreChainSpaces) ExportSpace(_ context.Context, _, _ string) (api.StorageZFSExportView, error) {
	return api.StorageZFSExportView{}, absentChainVerb("zfs pool export")
}

// ImportExportedPool zfs 再导入族:诚实缺席(文件头缺席裁决)。
func (s coreChainSpaces) ImportExportedPool(_ context.Context, _, _ string) (api.StorageZFSImportView, error) {
	return api.StorageZFSImportView{}, absentChainVerb("zfs pool import")
}

// managerStorageCapabilitySource 是生产装配的能力探测源(helper 内省面
// 现取;通道失灵按「判不了」签字,不定性为机器不支持)。
func managerStorageCapabilitySource() capabilitySource {
	return capabilityFunc(func(ctx context.Context) storage.BackendCapabilities {
		return probedStorageCapabilities(ctx, helper.NewClient(helperSocketPath).Types)
	})
}
