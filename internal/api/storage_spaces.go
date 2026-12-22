package api

// storage_spaces.go — Storage Space 创建/销毁核对 HTTP 面(naslo-d3z.1,
// architecture.md §5.1):目标导向创建的方案展示(意图→本机支持方案→
// 容量与风险)、单盘空间创建执行(安全闸→格式化→空间+绑定→挂载)与
// 销毁预检(销毁动词的安全核对闸)的传输投影。语义全部在
// internal/domain/storage(方案面 PlanCreation、执行面 SingleDiskCreator、
// 预检 DestroyPrechecker);本面零复制,typed 拒绝逐字透传。
//
// 端点裁决(依据 §5.1 + 票面验收「创建先选目标,再展示本机支持的实际
// 方案、容量与风险;格式化/销毁前重核」):
//
//	POST /api/v1/storage/spaces/plan
//	    目标方案展示。请求 {goal}:产品目标词表(SINGLE_DISK/
//	    CAPACITY_FIRST/SINGLE_DISK_PROTECTION/DUAL_DISK_PROTECTION/
//	    EXISTING_DIRECTORY)。应答是纯读展示:本机支持的实际方案、容量、
//	    风险 token;目标被本机拒绝时 unsupportedReason 签字原因。
//	    方案不是授权:创建执行面有自己的安全重核,本面不做二次裁决。
//	POST /api/v1/storage/spaces/create-disk
//	    单盘空间创建(同步 200):闸→格式化→空间+绑定→挂载。四条拒绝
//	    腿(OBSERVATION_STALE/DEVICE_IDENTITY_MISMATCH/
//	    SYSTEM_DEVICE_PROTECTED/DEVICE_REFERENCED)与 SCHEMA_INVALID
//	    都是域 typed 码,逐字透传(拒绝即零写:无空间行、无挂载记录、
//	    格式化效应零调用——域面钉测)。同设备并发创建由装配层注入域面的
//	    串行闸(naslo-dvd6,§9)typed 拒绝:重叠设备集的在飞创建使后到者
//	    OPERATION_IN_PROGRESS(409)——破坏性效应恰好一次,本面零参与
//	    (闸在域执行面,拒绝逐字透传)。
//	POST /api/v1/storage/spaces/create-redundant
//	    冗余空间创建(naslo-hsw,同步 200):布局词→后端聚合效应分派
//	    (mdadm/LVM/Btrfs;mergerfs 聚合创建腿未交付,本构建 typed
//	    UNSUPPORTED)→逐成员四拒腿闸(全部放行才有效应)→聚合效应
//	    (恰好一次)→收据核算→写后必观察(效应后重观察,水位线兜底)。
//	    拒绝即零写;OBSERVATION_STALE(结果不明)逐字透传,绝不自动重试
//	    第二效应。成员集重叠的并发创建(含与 create-disk 跨链)同受串行
//	    闸管辖:后到者 typed OPERATION_IN_PROGRESS(409)逐字透传。
//	    fsType 仅块设备布局(mdadm/LVM)必填;Btrfs 必须为空
//	    (mkfs.btrfs 就是格式化,词形级拒绝)。
//	POST /api/v1/storage/spaces/{uid}/destroy-precheck
//	    销毁预检(同步 200):绑定身份重核+系统盘+引用(含外域引用
//	    端口)全过后返回销毁对象事实;拒绝逐字透传。
//	POST /api/v1/storage/spaces/{uid}/destroy-plan
//	    销毁预览(naslo-ljv,同步 200):域 SpaceDestroyer.Preview 的
//	    投影——预检事实 + 决策锚(sha256)。零写入;锚是确认对话的事实
//	    基座,destroy 请求必须原样携带。
//	POST /api/v1/storage/spaces/{uid}/destroy
//	    销毁执行(naslo-ljv,同步 200):{anchor, confirm}。确认语义对齐
//	    域锚契约(so9.5 reset 同形):confirm=false → typed 428 零效应;
//	    预览后世界变过(锚失配)→ typed 409;链序=卸载腿(mount.remove
//	    +撤 fstab 条,busy 如实拒绝零效应——绝不强制卸载运行中的服务)
//	    → 擦除效应 → 写后必观察 → 台账结算。产出是重读台账行 + 效应
//	    收据(cleared + clearedFsUuid 双面认账)。If-Match 不适用于本
//	    端点:决策锚已把"操作员确认过的世界"钉死,实体版本前置由锚
//	    承担(域 DestroySpaceRequest 无版本字段,发明即双头语义)。
//
// 配额面增量(naslo-d3z.5,§5.1 三层语义,域面 internal/domain/storage
// 的 quota.go):
//
//	PUT /api/v1/storage/quotas
//	    限额登记/更新(CAS,{layer, subjectUid, scopeUid, limitBytes,
//	    expectedVersion})。Space 层只有后端原生强制一种真实语义:后端
//	    未签字支持 typed UNSUPPORTED 逐字透传,不以 NAS 台账虚构空间
//	    限额;Shared Folder/User 层读回 enforcement=NAS_WRITE_FACE,
//	    诚实呈现"仅 NAS 写面受限,协议直访不受限"。
//	GET /api/v1/storage/quotas/{layer}/{scopeUid}
//	    读回限额 + 最新用量观察(usage 缺席 = 从未观察;observedAt
//	    携带,无实时性承诺)。
//	DELETE /api/v1/storage/quotas/{layer}/{scopeUid}/{subjectUid}
//	    ?expectedVersion=N — CAS 移除限额(204)。
//
//	配额路由只在装配层注入了 Quota surface 时存在(nil = 面缺席,路由
//	不挂载——没有执行语义的面不以 404 谎称"存在但不可用";既有装配
//	不注入时创建/销毁面照常工作)。
//
// 迁移面增量(naslo-d3z.2,§5.1 显式空间迁移;域面
// internal/domain/storage 的 migration.go,端点在 storage_migrations.go):
//
//	POST /api/v1/storage/spaces/{uid}/migrate
//	    显式迁移(同步 200):目标准备→复制/校验→写入窗口→切换绑定
//	    →验证引用。写入窗口不能证明外部写停止 = 保留源,typed
//	    MIGRATION_WRITE_WINDOW_OPEN 逐字透传;摘要不一致 =
//	    MIGRATION_VERIFY_FAILED(两串摘要都落台账)。
//	GET  /api/v1/storage/spaces/{uid}/migrations
//	    该空间的迁移尝试史(老到新;一行 = 一次尝试,终态行是证据)。
//	GET  /api/v1/storage/migrations/{migrationUid}
//	    读一次尝试的台账行。
//	POST /api/v1/storage/migrations/{migrationUid}/adjudicate
//	    恢复判定:UNCERTAIN/COMMIT_UNCERTAIN 行按观察结算;终态与
//	    RUNNING 行 typed MIGRATION_NOT_ADJUDICABLE 拒绝。
//
//	迁移路由只在装配层注入了 Migration surface 时存在(nil = 面缺席,
//	同 Quota 的缺席语义)。
//
// 拓扑投影面增量(naslo-d3z.6,architecture.md §3.1「允许嵌套空间及一盘
// 多空间,展示父子关系和重叠警告,不能按容量简单累加重复承载的空间」;
// 关系与聚合语义在 internal/domain/storage 的 space_topology.go 纯函数):
//
//	GET /api/v1/storage/topology
//	    空间拓扑投影(纯读):逐空间跨空间关系(NESTED_UNDER/CARRIES 按
//	    绑定路径字面前缀;SHARED_BACKEND_FS 按非空 fs_uuid 相同——容量
//	    重复承载;SHARED_DISK 按 wwn/serial 重合而 fs 不同——盘级破坏性
//	    动作波及面)+ 去重容量聚合(每个不同后端文件系统只计一次;观察
//	    缺席的组 observed=false 不冒充 0,以 unobservedFs 如实声明"看不
//	    全";无绑定空间以 unboundSpaces 声明)。关系词表是冻结 UPPER_
//	    SNAKE token,消费方逐字上屏。本投影是呈现事实,不是授权:格式化/
//	    销毁/移除的执行闸(destructive_gate/destroy-precheck)独立重核。
//	    路径刻意避开 /api/v1/storage/spaces/{uid} 通配段:观察面已挂
//	    GET spaces/{uid}(wiring 路由表把未注册 storage 路径兜进观察面),
//	    spaces 族单段路径在缺省装配会被通配吞掉答 401,缺席不可判明;
//	    /api/v1/storage/topology 在缺省装配由观察面 mux 诚实 404(缺席
//	    可判),接线后由显式 pattern 最长匹配进本面(探针 401)。
//
//	拓扑路由只在装配层注入了 Topology surface 时存在(nil = 路由不挂载,
//	同 Quota/Migration 的缺席语义);缺省装配未注入时 manifest 在册
//	Unwired 缺席钉(探针期望 404),接线与 manifest/spec 同批翻正。
//
// 依赖方向(trash.go/media.go 同款,archtest 规则 (b)/(e)):api 不 import
// internal/domain/storage;域事实经 StorageSpacesSurface 消费者小接口进入,
// 视图是本文件投影类型(装配适配器逐字段搬运)。
//
// 面内纪律:会话门复用 SessionCookieName + SessionResolver;JSON 严格解码
// (unknown field/重复键=422);请求体预算 16 KiB(小定形);错误一律 errs
// 信封;CSRF 由装配层既有中间件包裹(unsafe 方法,notify.go 同姿势)。
//
// 角色门(naslo-t80,2026-10-07 裁决,architecture.md §5.1):创建族
// (create-disk/create-redundant)与销毁族(destroy-precheck/destroy-plan/
// destroy)是产品管理动作——格式化/建 RAID/销毁按 §11.2「格式化、销毁
// 存储……主要在 Web」,admin-only,过注入的 Authorizer(certs.go 同款:
// 构造期 nil 拒绝,会话门→角色门→形状门)。plan/topology/quota 读是纯读
// 投影(盘清单在观察面已会话可读),保持会话门。
//
// 角色门二期(naslo-7pn,2026-10-07 裁决,architecture.md §5.1):配额
// 写面(PUT 登记/更新与 DELETE CAS 移除)是对其他主体设限/解除限制的
// 存储管理动作——三层限额合取约束全部经 NAS 的写入者,§6.1 管理权限
// 归 NAS Admin,admin-only,过注入的 QuotaAuthorize;迁移族(POST
// migrate 与 POST adjudicate)是替盘执行(目标准备含格式化目标盘)与
// UNCERTAIN 台账行的恢复判定,与创建/销毁同族(§5.1 迁移段),admin-only,
// 过注入的 MigrationAuthorize。quota 读(list)与迁移读(migrations/
// migration)保持会话门,不因角色门收窄。

import (
	"context"
	"net/http"
	"strconv"
	"time"

	"naslo/internal/errs"
)

// MaxStorageSpacesBodyBytes 是本面全部端点的请求体预算(goal/deviceRef/
// mountPoint 等小定形字段;bundle 源档)。
const MaxStorageSpacesBodyBytes = 16 << 10

// StorageOptionView 是一条创建方案的投影(域 CreationOption 加宿主观察到的
// 稳定设备引用;引用缺失时创建入口应保持只读)。
type StorageOptionView struct {
	Kind                    string   `json:"kind"`
	DeviceMajorMinor        string   `json:"deviceMajorMinor,omitempty"`
	DeviceName              string   `json:"deviceName,omitempty"`
	DeviceRef               string   `json:"deviceRef,omitempty"`
	ExpectedWWN             string   `json:"expectedWwn,omitempty"`
	ExpectedSerial          string   `json:"expectedSerial,omitempty"`
	ExpectedSizeBytes       int64    `json:"expectedSizeBytes,omitempty"`
	CapacityBytes           int64    `json:"capacityBytes,omitempty"`
	FileSystem              string   `json:"fileSystem,omitempty"`
	Risks                   []string `json:"risks,omitempty"`
	Backend                 string   `json:"backend,omitempty"`
	Layout                  string   `json:"layout,omitempty"`
	UsableBytes             int64    `json:"usableBytes,omitempty"`
	MinimumMembers          int      `json:"minimumMembers,omitempty"`
	MemberMajorMinors       []string `json:"memberMajorMinors,omitempty"`
	MemberNames             []string `json:"memberNames,omitempty"`
	MemberDeviceRefs        []string `json:"memberDeviceRefs,omitempty"`
	MemberExpectedWWNs      []string `json:"memberExpectedWwns,omitempty"`
	MemberExpectedSerials   []string `json:"memberExpectedSerials,omitempty"`
	MemberExpectedSizeBytes []int64  `json:"memberExpectedSizeBytes,omitempty"`
}

// StoragePlanView 是一次目标方案展示的投影(域 CreationPlan)。
type StoragePlanView struct {
	Goal              string              `json:"goal"`
	Coverage          string              `json:"coverage"`
	Options           []StorageOptionView `json:"options"`
	UnsupportedReason string              `json:"unsupportedReason,omitempty"`
}

// StorageCreateDiskRequest 是单盘创建请求的 wire 形状(域
// CreateSingleDiskRequest 的传输投影;身份期望来自方案展示时刻)。
// AdvancedStorage/SharedOwnershipConfirmed 是请求级高级准入授权
// (2026-10-21 设备分类裁决:高级类设备(usb 等)需前者,共享访问类
// (iscsi/nvme-fabric)另需后者;缺席 = typed 428 零效应)。
type StorageCreateDiskRequest struct {
	Name                     string `json:"name"`
	DeviceMajorMinor         string `json:"deviceMajorMinor"`
	DeviceRef                string `json:"deviceRef"`
	ExpectedWWN              string `json:"expectedWwn,omitempty"`
	ExpectedSerial           string `json:"expectedSerial,omitempty"`
	ExpectedSizeBytes        int64  `json:"expectedSizeBytes,omitempty"`
	MountPoint               string `json:"mountPoint"`
	FSType                   string `json:"fsType"`
	MountOptions             string `json:"mountOptions,omitempty"`
	AdvancedStorage          bool   `json:"advancedStorage,omitempty"`
	SharedOwnershipConfirmed bool   `json:"sharedOwnershipConfirmed,omitempty"`
}

// StorageSpaceOutcomeView 是创建链产出事实的投影(域 SingleDiskOutcome;
// 台账重读行,不是内存投影)。
type StorageSpaceOutcomeView struct {
	SpaceUID        string `json:"spaceUid"`
	Name            string `json:"name"`
	Management      string `json:"management"`
	BindingUID      string `json:"bindingUid"`
	FsUUID          string `json:"fsUuid"`
	MountUID        string `json:"mountUid"`
	MountState      string `json:"mountState"`
	MountPoint      string `json:"mountPoint"`
	FstabBackupPath string `json:"fstabBackupPath"`
}

// StorageRedundantMemberSpec 是冗余成员盘的 wire 形状(域 RedundantMemberSpec
// 的传输投影;身份期望来自方案展示时刻,执行面逐成员过闸重核,不在 wire
// 上二次裁决)。
type StorageRedundantMemberSpec struct {
	DeviceMajorMinor  string `json:"deviceMajorMinor"`
	DeviceRef         string `json:"deviceRef"`
	ExpectedWWN       string `json:"expectedWwn,omitempty"`
	ExpectedSerial    string `json:"expectedSerial,omitempty"`
	ExpectedSizeBytes int64  `json:"expectedSizeBytes,omitempty"`
}

// StorageCreateRedundantSpaceRequest 是冗余空间创建请求的 wire 形状(域
// CreateRedundantSpaceRequest 的传输投影)。Layout 是冻结布局词表
// (MDADM_RAID0/1/5/6/10、LVM_LINEAR、BTRFS_RAID1、BTRFS_SINGLE、
// MERGERFS_AGGREGATE、ZFS_SINGLE/ZFS_MIRROR/ZFS_RAIDZ2;词表外
// SCHEMA_INVALID)。fsType 仅块设备布局(mdadm/LVM)必填;Btrfs 必须为
// 空(mkfs.btrfs 就是格式化,词形级拒绝);mergerfs 聚合携带 branches
// (既有目录分支,词形与存在性在域面钉),members/fsType/mountOptions
// 词形级拒绝;ZFS 布局携带 members(成员盘,与块设备链同词形),
// fsType/mountOptions/branches 词形级拒绝(池就是原生结构;数据集模板
// 选项是产品词形;zfs 消费盘不消费目录;naslo-bene 放行)。
type StorageCreateRedundantSpaceRequest struct {
	Name    string                       `json:"name"`
	Layout  string                       `json:"layout"`
	Members []StorageRedundantMemberSpec `json:"members"`
	// Branches 是 mergerfs 聚合的既有目录分支(仅 MERGERFS_AGGREGATE;
	// 域面钉词形/去重/写前观察——分支不是盘,不进四拒腿闸,naslo-bene)。
	Branches     []string `json:"branches,omitempty"`
	MountPoint   string   `json:"mountPoint"`
	FSType       string   `json:"fsType,omitempty"`
	MountOptions string   `json:"mountOptions,omitempty"`
	// AdvancedStorage/SharedOwnershipConfirmed 是请求级高级准入授权
	// (2026-10-21 设备分类裁决;成员集含高级/共享类设备时必携,缺席 =
	// typed 428 零效应;mergerfs 分支不消费)。
	AdvancedStorage          bool `json:"advancedStorage,omitempty"`
	SharedOwnershipConfirmed bool `json:"sharedOwnershipConfirmed,omitempty"`
}

// StorageRedundantSpaceOutcomeView 是冗余创建链产出事实的投影(域
// RedundantSpaceOutcome;台账重读行 + 效应收据,不是内存投影)。收据三
// 事实(BackendIdentity/DeviceRef/Members)是创建的审计证据:成员读回
// 必须覆盖请求全集,少一个成员域面拒绝落账(钉测在域)。zfs 池腿的
// MountUID/MountState/MountPoint 来自 zfs 意图记录(MOUNTED 结算词;
// zfs 不走 fstab,FstabBackupPath 如实空串,naslo-bene 放行);其余布局
// 照旧从 mount_records(PENDING/APPLIED)投影。
type StorageRedundantSpaceOutcomeView struct {
	SpaceUID        string   `json:"spaceUid"`
	Name            string   `json:"name"`
	Management      string   `json:"management"`
	BindingUID      string   `json:"bindingUid"`
	FsUUID          string   `json:"fsUuid"`
	MountUID        string   `json:"mountUid"`
	MountState      string   `json:"mountState"`
	MountPoint      string   `json:"mountPoint"`
	FstabBackupPath string   `json:"fstabBackupPath"`
	Backend         string   `json:"backend"`
	Layout          string   `json:"layout"`
	BackendIdentity string   `json:"backendIdentity"`
	DeviceRef       string   `json:"deviceRef"`
	Members         []string `json:"members"`
}

// StorageDestroyPrecheckView 是销毁预检产出事实的投影(域 DestroyPrecheck;
// 销毁对象与身份判定,供确认对话渲染)。
type StorageDestroyPrecheckView struct {
	SpaceUID   string `json:"spaceUid"`
	BindingUID string `json:"bindingUid"`
	DeviceName string `json:"deviceName"`
	// DeviceMajorMinor / FsUUID 是销毁对象身份(确认对话的事实基座)。
	DeviceMajorMinor string `json:"deviceMajorMinor"`
	FsUUID           string `json:"fsUuid,omitempty"`
	Identity         string `json:"identity"`
	// DeviceClass/SharedAccess 是销毁对象的设备分类呈现事实(2026-10-21
	// 设备分类裁决第2/8条:分类用于风险提示;SharedAccess=true 时确认
	// 对话必须提示共享访问风险)。
	DeviceClass  string `json:"deviceClass,omitempty"`
	SharedAccess bool   `json:"sharedAccess,omitempty"`
}

// StorageDestroyScopeMemberView 是销毁作用域的一个聚合成员(域
// DestroyPrecheck.Members 的投影;naslo-2bot):多设备文件系统的销毁
// 覆盖全体成员,确认对话按它呈现擦除作用域。
type StorageDestroyScopeMemberView struct {
	DeviceName       string `json:"deviceName"`
	DeviceMajorMinor string `json:"deviceMajorMinor"`
}

// StorageDestroyPlanView 是销毁预览的投影(域 DestroyPlan = 预检事实 +
// 决策锚;零写入)。Anchor 是确认对话的决策锚:destroy 请求必须原样
// 携带,预览后空间/目标盘/绑定身份任一漂移即 typed 409。Members 是擦除
// 作用域(聚合全体成员,扫描序):预览确认的作用域就是它,执行按同一
// 成员集结算。
type StorageDestroyPlanView struct {
	SpaceUID         string `json:"spaceUid"`
	BindingUID       string `json:"bindingUid"`
	DeviceName       string `json:"deviceName"`
	DeviceMajorMinor string `json:"deviceMajorMinor"`
	FsUUID           string `json:"fsUuid,omitempty"`
	Identity         string `json:"identity"`
	Anchor           string `json:"anchor"`
	// DeviceClass/SharedAccess 同预检视图(第8条:共享访问风险提示随
	// 决策锚一并上屏)。
	DeviceClass  string                          `json:"deviceClass,omitempty"`
	SharedAccess bool                            `json:"sharedAccess,omitempty"`
	Members      []StorageDestroyScopeMemberView `json:"members"`
}

// StoragePartitionReceiptView 是分区表效应收据的投影（域 PartitionReceipt
// 逐字段镜像;helper 侧 sfdisk 读回认账的表事实 + 装配侧现取的分区内核
// 身份）。NodePath 是真实内核节点名（parted/sfdisk 与内核同词形）。
type StoragePartitionReceiptView struct {
	NodePath   string `json:"nodePath"`
	Number     int    `json:"number"`
	Label      string `json:"label"`
	MajorMinor string `json:"majorMinor"`
	SizeBytes  int64  `json:"sizeBytes"`
}

// StorageInitSpaceView 是初始化登记腿的台账行投影（重读行,不是内存
// 投影;未登记时整段缺席）。
type StorageInitSpaceView struct {
	SpaceUID   string `json:"spaceUid"`
	Name       string `json:"name"`
	MountPoint string `json:"mountPoint"`
	MountState string `json:"mountState"`
}

// StorageDiskInitRequest 是磁盘初始化请求的 wire 形状（域 InitDiskRequest
// 的传输投影;身份期望来自界面展示时刻）。Table 是分区表产品词（GPT|MBR）;
// Confirm=false 是 typed 428 零效应（销毁先例:确认门不可绕过）;
// registerSpace 仅 GPT 可受理（MBR 无跨重启稳定引用,域 typed UNSUPPORTED）。
type StorageDiskInitRequest struct {
	Name              string `json:"name,omitempty"`
	DeviceMajorMinor  string `json:"deviceMajorMinor"`
	DeviceRef         string `json:"deviceRef"`
	ExpectedWWN       string `json:"expectedWwn,omitempty"`
	ExpectedSerial    string `json:"expectedSerial,omitempty"`
	ExpectedSizeBytes int64  `json:"expectedSizeBytes,omitempty"`
	Table             string `json:"table"`
	FSType            string `json:"fsType"`
	RegisterSpace     bool   `json:"registerSpace,omitempty"`
	MountPoint        string `json:"mountPoint,omitempty"`
	// AdvancedStorage/SharedOwnershipConfirmed 是请求级高级准入授权
	// (2026-10-21 设备分类裁决;缺席且目标为高级/共享类 = typed 428)。
	AdvancedStorage          bool `json:"advancedStorage,omitempty"`
	SharedOwnershipConfirmed bool `json:"sharedOwnershipConfirmed,omitempty"`
	Confirm                  bool `json:"confirm"`
}

// StorageDiskInitOutcomeView 是初始化链产出事实的投影：效应收据（helper
// 读回认账）+ 可选登记腿的重读台账行。
type StorageDiskInitOutcomeView struct {
	DeviceMajorMinor string                      `json:"deviceMajorMinor"`
	Table            string                      `json:"table"`
	Partition        StoragePartitionReceiptView `json:"partition"`
	FSType           string                      `json:"fsType"`
	FSUUID           string                      `json:"fsUuid"`
	StableDeviceRef  string                      `json:"stableDeviceRef"`
	Space            *StorageInitSpaceView       `json:"space,omitempty"`
}

// StorageDestroyRequest 是销毁执行请求的 wire 形状(域 DestroySpaceRequest
// 的传输投影)。Confirm=false 是 typed 428 零效应(销毁是最高危动词,
// 确认门不可绕过);Anchor 必须来自同一空间的 destroy-plan 回执。
type StorageDestroyRequest struct {
	Anchor  string `json:"anchor"`
	Confirm bool   `json:"confirm"`
}

// StorageDestroyMemberReceiptView 是一个聚合成员的效应收据投影
// (域 DestroyReceipt 逐字段镜像;naslo-2bot):多设备文件系统的每个
// 成员都有自己的签名缺席证明,销毁回执按成员枚举。
type StorageDestroyMemberReceiptView struct {
	DeviceRef        string `json:"deviceRef"`
	Cleared          bool   `json:"cleared"`
	DeviceMajorMinor string `json:"deviceMajorMinor"`
}

// StorageDestroyOutcomeView 是销毁链产出事实的投影(域 DestroyOutcome;
// 空间是重读后的台账行,收据是双面认账的签名缺席证明)。
type StorageDestroyOutcomeView struct {
	SpaceUID   string `json:"spaceUid"`
	Name       string `json:"name"`
	Management string `json:"management"`
	// DeviceRef 是效应收据的设备引用词形(/dev/block/<major:minor>,
	// 装配从闸核验证据渲染);Cleared 是效应收据的签名缺席确认;
	// ClearedFsUUID 是预检观察到的文件系统身份——效应后重观察证明
	// 它已不在盘上。
	DeviceRef        string `json:"deviceRef"`
	Cleared          bool   `json:"cleared"`
	ClearedFsUUID    string `json:"clearedFsUuid"`
	DeviceMajorMinor string `json:"deviceMajorMinor"`
	// MemberReceipts 是聚合全体成员的效应收据(扫描序;单盘空间单元素,
	// 与 DeviceRef/Cleared 重合):擦除作用域的逐成员台账证据。
	MemberReceipts []StorageDestroyMemberReceiptView `json:"memberReceipts"`
}

// StorageQuotaRequest 是限额登记/更新请求的 wire 形状(域 QuotaSpec 的
// 传输投影 + CAS 版本)。Shared Folder 层 scopeUid 留空(域从目录行
// 派生);User 层必填;Space 层留空(恒为主体自身)。
type StorageQuotaRequest struct {
	Layer           string `json:"layer"`
	SubjectUid      string `json:"subjectUid"`
	ScopeUid        string `json:"scopeUid,omitempty"`
	LimitBytes      int64  `json:"limitBytes"`
	ExpectedVersion int64  `json:"expectedVersion"`
}

// StorageQuotaUsageView 是最新用量观察的投影。无实时性承诺:observedAt
// 随行携带,新鲜度裁决归消费方。
type StorageQuotaUsageView struct {
	Bytes      int64  `json:"bytes"`
	ObservedAt string `json:"observedAt"`
}

// StorageQuotaView 是一条限额读回的投影(域 QuotaWithUsage 逐字段镜像)。
// Enforcement 是真实执行范围(BACKEND=后端原生强制,覆盖全部访问路径;
// NAS_WRITE_FACE=仅 NAS 写面入口受限,协议直访不受限——诚实边界,不虚
// 构)。Usage 为 nil 表示该限额从未落过用量观察。WriteFaceUsable 是该
// 限额能否被 NAS 写面闸实际施加的观察通道声明(naslo-so1g 声明面,
// naslo-ii0m 锚在位):两层 NAS 写面通道都在位——SHARED_FOLDER du 走
// 树,USER 写面台账(登记锚定 + 写面结算记账,登记 USER 限额即锚定,
// 用量随写面增长;仅覆盖经 NAS 的写入,协议直访不记账)——两层如实携
// true;词表之外的层如实 false。
type StorageQuotaView struct {
	Uid             string                 `json:"uid"`
	Layer           string                 `json:"layer"`
	SubjectUid      string                 `json:"subjectUid"`
	ScopeUid        string                 `json:"scopeUid"`
	LimitBytes      int64                  `json:"limitBytes"`
	Enforcement     string                 `json:"enforcement"`
	WriteFaceUsable bool                   `json:"writeFaceUsable"`
	EntityVersion   int64                  `json:"entityVersion"`
	Usage           *StorageQuotaUsageView `json:"usage,omitempty"`
}

// QuotaSurface 是配额传输面的消费者侧小接口(装配在
// internal/domain/storage 的限额/用量/闸域面之上实现;typed 拒绝逐字
// 透传)。写面闸(EvaluateWrite)不经 HTTP——设计位置是写路径进程内的
// 最后纯判定。接线状态(naslo-6d0,2026-10-08 接线):files 写面入口
// (上传 Commit、批写 copy/move 受理、归档解压)已装载本闸——目标按已
// 登记目录事实最长前缀归因(目录根命中即 rootId 直锚目录行;'data'
// 视根子树归因未命中),SHARED_FOLDER + USER 已登记层合取判定,证据
// 缺席/过期 fail-closed(OBSERVATION_STALE),写后单 scope du 观察落
// 台账(与 walker 5m 节律并存)。执行范围边界如实:当前生产装配的写面
// 目标都在 'data' 视根(与空间挂载根不相交),归因未命中的写入无适用
// 登记层直通——SHARED_FOLDER/USER 层的 NAS_WRITE_FACE 覆盖随目录根
// 寻址的写面扩展生效。USER 层用量观察在位(naslo-ii0m):登记 USER 限
// 额即锚定写面台账,用量随写面结算记账增长(记账只覆盖经 NAS 的写入,
// 协议直访与 UNCERTAIN/崩溃窗口不补记,如实边界);未经登记锚定的限额
// 行(直插/历史遗留)按 OBSERVATION_STALE 如实拒绝,不当作已覆盖。
// SPACE 层(BACKEND)不受此限,由后端原生强制如实生效。登记回执与读
// 回投影按层携带 WriteFaceUsable(naslo-so1g 单源事实):两层写面通道
// 都在位如实 true;闸拒绝文案同步可区分(域 EvaluateWrite 的 USER 腿
// 携 USER_LAYER_NO_POSIX_ANCHOR 归因)。
type QuotaSurface interface {
	// SetQuota 限额登记/更新(CAS;expectedVersion=0 创建)。
	SetQuota(ctx context.Context, actorUID string, req StorageQuotaRequest) (StorageQuotaView, error)
	// ListQuotas 列出某层在某作用域空间内的全部限额(含用量投影)。
	ListQuotas(ctx context.Context, layer, scopeUID string) ([]StorageQuotaView, error)
	// DeleteQuota 按 CAS 移除限额。
	DeleteQuota(ctx context.Context, actorUID, layer, subjectUID, scopeUID string, expectedVersion int64) error
}

// StorageSpaceRelationView 是一条跨空间关系的投影(域 SpaceRelation 逐字
// 段镜像)。Kind 是冻结关系词表 token(NESTED_UNDER/CARRIES/
// SHARED_BACKEND_FS/SHARED_DISK,域 space_topology.go 词汇),OtherSpaceUID
// 指向关系另一方;展示名由客户端按空间列表解析,面不复制名称。
type StorageSpaceRelationView struct {
	OtherSpaceUID string `json:"otherSpaceUid"`
	Kind          string `json:"kind"`
}

// StorageBackendFSCapacityView 是一个后端文件系统组的容量事实投影(域
// BackendFSCapacity 镜像)。Observed=false 表示扫描台账没有携带该
// fs_uuid 的设备——BytesTotal 无观察事实,消费方不得读成 0。
type StorageBackendFSCapacityView struct {
	FsUUID     string   `json:"fsUuid"`
	SpaceUIDs  []string `json:"spaceUids"`
	BytesTotal int64    `json:"bytesTotal"`
	Observed   bool     `json:"observed"`
}

// StorageCapacityAggregateView 是去重容量聚合的投影(域 CapacityAggregate
// 镜像):每个不同后端文件系统只计一次——嵌套/共享同一后端文件系统的
// 空间不重复累加(architecture.md §3.1)。TotalBytes 只累加 Observed 组。
type StorageCapacityAggregateView struct {
	BackendFSCount int                            `json:"backendFsCount"`
	Groups         []StorageBackendFSCapacityView `json:"groups"`
	TotalBytes     int64                          `json:"totalBytes"`
	UnobservedFS   int                            `json:"unobservedFs"`
	UnboundSpaces  int                            `json:"unboundSpaces"`
}

// StorageSpaceTopologyEntryView 是一个空间的拓扑行(域 SpaceTopologyEntry
// 镜像):该空间的全部可证跨空间关系((Kind,OtherSpaceUID) 字典序)。
type StorageSpaceTopologyEntryView struct {
	SpaceUID  string                     `json:"spaceUid"`
	Relations []StorageSpaceRelationView `json:"relations"`
}

// StorageSpaceTopologyView 是空间拓扑投影应答(域 SpaceTopology 镜像):
// 逐空间关系 + 去重容量聚合。呈现事实,不是授权——破坏性动作的执行闸
// 独立重核(storage_spaces.go 文件头拓扑面注记)。
type StorageSpaceTopologyView struct {
	Spaces    []StorageSpaceTopologyEntryView `json:"spaces"`
	Aggregate StorageCapacityAggregateView    `json:"aggregate"`
}

// SpaceTopologySurface 是拓扑投影传输面的消费者侧小接口(装配在
// internal/domain/storage 的 space_topology.go 之上实现;typed 拒绝逐字
// 透传)。
type SpaceTopologySurface interface {
	// Topology 全量空间拓扑投影(纯读)。
	Topology(ctx context.Context) (StorageSpaceTopologyView, error)
}

// StorageZFSExportView 是 zfs export 动词产出事实的投影(域 ExportSpace;
// 台账重读行——记录态 EXPORTED + 空间可用性 Unavailable 的确证下线收据,
// naslo-rir3)。
type StorageZFSExportView struct {
	SpaceUID  string `json:"spaceUid"`
	RecordUID string `json:"recordUid"`
	PoolName  string `json:"poolName"`
	PoolGUID  string `json:"poolGuid"`
	State     string `json:"state"`
	// Availability 是 export 收据直写的空间可用性(裁决 2:确证下线 =
	// Unavailable,不是观察缺失的 Unknown)。
	Availability string `json:"availability"`
}

// StorageZFSImportView 是 zfs 再导入动词产出事实的投影(域
// ImportExportedPool;台账重读行——全链 EXPORTED→PENDING→MOUNTED 后的
// 结算行,挂载观察结算失败时域面typed上抛,行保持 PENDING 可显式重试)。
type StorageZFSImportView struct {
	SpaceUID   string `json:"spaceUid"`
	RecordUID  string `json:"recordUid"`
	PoolName   string `json:"poolName"`
	PoolGUID   string `json:"poolGuid"`
	State      string `json:"state"`
	MountPoint string `json:"mountPoint"`
}

// StorageSpacesSurface 是创建/销毁核对传输面的消费者侧小接口(装配在
// internal/domain/storage 之上实现;typed 拒绝逐字透传)。
type StorageSpacesSurface interface {
	// Plan 目标方案展示(域 PlanCreation 的投影;纯读,不授权)。
	Plan(ctx context.Context, goal string) (StoragePlanView, error)
	// CreateSingleDisk 单盘空间创建(域 SingleDiskCreator.Create 的投影;
	// 同步,拒绝即零写)。actor 是会话主体(naslo-2ea0 接线、naslo-duik 定词:
	// storage.create 审计行随域台账写同事务落账,actor 由本面透传)。
	CreateSingleDisk(ctx context.Context, req StorageCreateDiskRequest, actor string) (StorageSpaceOutcomeView, error)
	// CreateRedundantSpace 冗余空间创建(域 RedundantSpaceCreator.Create 的
	// 投影;同步,拒绝即零写:逐成员四拒腿闸全部放行才有效应)。actor 同上。
	CreateRedundantSpace(ctx context.Context, req StorageCreateRedundantSpaceRequest, actor string) (StorageRedundantSpaceOutcomeView, error)
	// DestroyPrecheck 销毁预检(域 DestroyPrechecker.Precheck 的投影;
	// 只核对不销毁)。
	DestroyPrecheck(ctx context.Context, spaceUID string) (StorageDestroyPrecheckView, error)
	// DestroyPlan 销毁预览(域 SpaceDestroyer.Preview 的投影;零写入,
	// 产出预检事实与决策锚)。
	DestroyPlan(ctx context.Context, spaceUID string) (StorageDestroyPlanView, error)
	// Destroy 销毁执行(域 SpaceDestroyer.Destroy 的投影;锚+确认门,
	// 链序=卸载腿→擦除→写后必观察→台账)。actor 是会话主体(naslo-2ea0:
	// 擦除+结算的 storage.destroy 审计行随域台账写同事务落账)。
	Destroy(ctx context.Context, spaceUID string, req StorageDestroyRequest, actor string) (StorageDestroyOutcomeView, error)
	// InitDisk 磁盘初始化（naslo-n15i,域 DiskInitializer.Init 的投影;
	// 同步,拒绝即零效应:确认门/串行闸/四拒腿全部在分区表效应之前）。
	// 与创建族同一张串行闸、同一组管理门。actor 是会话主体（登记腿的
	// storage.create 审计行随域台账写同事务落账）。
	InitDisk(ctx context.Context, req StorageDiskInitRequest, actor string) (StorageDiskInitOutcomeView, error)
	// ExportSpace zfs 池空间暂时下线(域 ExportSpace 的投影,naslo-rir3
	// 2026-10-22 裁决:Managed 保持、池从内核导出、成员盘数据保留可再
	// 导入;空间可用性收据直写 Unavailable)。同步,拒绝即零效应。actor
	// 是会话主体(naslo-f0sv:storage.export 审计行随域结算事务落账)。
	ExportSpace(ctx context.Context, spaceUID, actor string) (StorageZFSExportView, error)
	// ImportExportedPool 显式再导入(域 ImportExportedPool 的投影:按台账
	// GUID 身份钉导入→EXPORTED→PENDING→挂载观察→MOUNTED)。同步,拒绝即
	// 零效应(挂载结算失败时行保持 PENDING,typed 上抛)。actor 是会话主体
	// (naslo-f0sv:storage.import-exported 审计行随域结算事务落账)。
	ImportExportedPool(ctx context.Context, spaceUID, actor string) (StorageZFSImportView, error)
}

// StorageSpacesAuthorizer 是创建/销毁族的管理授权门(naslo-t80 裁决:
// 格式化/建 RAID/销毁是 §5.1/§11.2 的产品管理动作,admin-only)。装配接
// RBAC 事实,返回 typed 拒绝逐字透传。nil 构造参数是装配错误——没有
// 角色门的存储创建/销毁面不允许存在(fail-open 禁止,certs.go 同裁决)。
type StorageSpacesAuthorizer func(principal SessionPrincipal) error

// StorageQuotaAuthorizer 是配额写面(登记/更新与 CAS 移除)的管理授权门
// (naslo-7pn 裁决:为其他主体设限/解除限制是 §5.1/§6.1 的存储管理动作
// ——三层限额合取约束全部经 NAS 的写入者,admin-only;quota 读保持会话
// 门)。装配接 RBAC 事实,返回 typed 拒绝逐字透传。Quota surface 注入时
// 必填(sync_endpoints 的 EndpointAuthorize 同判)——没有角色门的配额
// 写面不允许存在(fail-open 禁止,certs.go 同裁决)。
type StorageQuotaAuthorizer func(principal SessionPrincipal) error

// StorageMigrationAuthorizer 是迁移族执行/判定面(migrate 与 adjudicate)
// 的管理授权门(naslo-7pn 裁决:替盘执行含格式化目标盘,UNCERTAIN 行的
// 恢复判定是不可逆的基础设施决策,与创建/销毁同族(§5.1),admin-only;
// 迁移史/台账行读面保持会话门)。装配接 RBAC 事实,返回 typed 拒绝逐字
// 透传。Migration surface 注入时必填——没有角色门的迁移执行面不允许
// 存在(fail-open 禁止,certs.go 同裁决)。
type StorageMigrationAuthorizer func(principal SessionPrincipal) error

// StorageSpacesDeps 是装配注入面。Surface、Sessions 与 Authorize 必填
// (构造期 fail-closed:没有会话门或角色门的存储创建/销毁核对面不允许
// 存在)。Quota、Migration 与 Topology 可选:nil = 对应路由不挂载(面
// 缺席诚实呈现,既有装配不受影响;Topology 缺席时 manifest 在册 Unwired
// 缺席钉)。Quota/Migration 注入时对应的 QuotaAuthorize/MigrationAuthorize
// 必填(naslo-7pn:配额写面与迁移执行/判定面 admin-only,构造期 fail-closed)。
type StorageSpacesDeps struct {
	Surface            StorageSpacesSurface
	Sessions           SessionResolver
	Authorize          StorageSpacesAuthorizer
	Quota              QuotaSurface               // 可选;nil = 无配额路由
	QuotaAuthorize     StorageQuotaAuthorizer     // Quota 注入时必填
	Migration          StorageMigrationSurface    // 可选;nil = 无迁移路由
	MigrationAuthorize StorageMigrationAuthorizer // Migration 注入时必填
	Topology           SpaceTopologySurface       // 可选;nil = 无拓扑路由
	Grants             StorageGrantsSurface       // 可选;nil = 无授权路由(naslo-oivm.1)
	GrantsAuthorize    StorageGrantsAuthorizer    // Grants 注入时必填
	Now                func() time.Time           // nil → time.Now
}

// StorageSpacesService 服务 /api/v1/storage/spaces 与(装配了 Quota 时)
// /api/v1/storage/quotas、(装配了 Migration 时)迁移端点、(装配了
// Topology 时)空间拓扑投影端点。
type StorageSpacesService struct {
	surface            StorageSpacesSurface
	sessions           SessionResolver
	authorize          StorageSpacesAuthorizer
	quota              QuotaSurface
	quotaAuthorize     StorageQuotaAuthorizer
	migration          StorageMigrationSurface
	migrationAuthorize StorageMigrationAuthorizer
	topology           SpaceTopologySurface
	grants             StorageGrantsSurface
	authorizeGrants    StorageGrantsAuthorizer
	now                func() time.Time
}

// NewStorageSpacesService 接线创建/销毁核对面与可选配额面、迁移面、
// 拓扑投影面。
func NewStorageSpacesService(deps StorageSpacesDeps) (*StorageSpacesService, error) {
	if deps.Surface == nil {
		return nil, errs.E(errs.CodeInternal, "api: storage spaces requires a surface")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: storage spaces requires a session resolver")
	}
	if deps.Authorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: storage spaces requires an authorizer")
	}
	if deps.Quota != nil && deps.QuotaAuthorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: storage quotas require an authorizer")
	}
	if deps.Migration != nil && deps.MigrationAuthorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: storage migrations require an authorizer")
	}
	if deps.Grants != nil && deps.GrantsAuthorize == nil {
		return nil, errs.E(errs.CodeInternal, "api: storage grants require an authorizer")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &StorageSpacesService{
		surface:            deps.Surface,
		sessions:           deps.Sessions,
		authorize:          deps.Authorize,
		quota:              deps.Quota,
		quotaAuthorize:     deps.QuotaAuthorize,
		migration:          deps.Migration,
		migrationAuthorize: deps.MigrationAuthorize,
		topology:           deps.Topology,
		grants:             deps.Grants,
		authorizeGrants:    deps.GrantsAuthorize,
		now:                now,
	}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405;配额与迁移
// 路由只在装配层注入了对应 surface 时存在。
func (s *StorageSpacesService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "storage spaces")
	mux.Handle("POST /api/v1/storage/spaces/plan", g.session(s.handlePlan))
	mux.Handle("POST /api/v1/storage/spaces/create-disk", g.admin(principalAdmin(s.authorize), s.handleCreateDisk))
	mux.Handle("POST /api/v1/storage/spaces/create-redundant", g.admin(principalAdmin(s.authorize), s.handleCreateRedundantSpace))
	mux.Handle("POST /api/v1/storage/spaces/{uid}/destroy-precheck", g.admin(principalAdmin(s.authorize), s.handleDestroyPrecheck))
	mux.Handle("POST /api/v1/storage/spaces/{uid}/destroy-plan", g.admin(principalAdmin(s.authorize), s.handleDestroyPlan))
	mux.Handle("POST /api/v1/storage/spaces/{uid}/destroy", g.admin(principalAdmin(s.authorize), s.handleDestroy))
	// 磁盘初始化（naslo-n15i）:创建/销毁同族的产品管理动作（§5.1 格式化
	// 归 Web 管理台）,admin 门;分区表动作族缺席的部署 typed 拒绝逐字透传。
	mux.Handle("POST /api/v1/storage/disks/init", g.admin(principalAdmin(s.authorize), s.handleDiskInit))
	// ZFS export 族(naslo-rir3):export=暂时下线/再导入是池空间的服务
	// 编排管理动作(断服务+物理移盘准备),与销毁族同权威(admin 门先于
	// 形状门);export 是可逆动词,不设 destroy 式锚+确认门(裁决 1:
	// 三动词互补,export 的确认语义由可逆性承担)。
	mux.Handle("POST /api/v1/storage/spaces/{uid}/export", g.admin(principalAdmin(s.authorize), s.handleExportSpace))
	mux.Handle("POST /api/v1/storage/spaces/{uid}/import-exported", g.admin(principalAdmin(s.authorize), s.handleImportExportedPool))
	if s.quota != nil {
		mux.Handle("PUT /api/v1/storage/quotas", g.admin(principalAdmin(s.quotaAuthorize), s.handleQuotaSet))
		mux.Handle("GET /api/v1/storage/quotas/{layer}/{scopeUid}", g.session(s.handleQuotaList))
		mux.Handle("DELETE /api/v1/storage/quotas/{layer}/{scopeUid}/{subjectUid}", g.admin(principalAdmin(s.quotaAuthorize), s.handleQuotaDelete))
	}
	if s.migration != nil {
		mux.Handle("POST /api/v1/storage/spaces/{uid}/migrate", g.admin(principalAdmin(s.migrationAuthorize), s.handleMigrate))
		mux.Handle("GET /api/v1/storage/spaces/{uid}/migrations", g.session(s.handleListMigrations))
		mux.Handle("GET /api/v1/storage/migrations/{migrationUid}", g.session(s.handleGetMigration))
		mux.Handle("POST /api/v1/storage/migrations/{migrationUid}/adjudicate", g.admin(principalAdmin(s.migrationAuthorize), s.handleAdjudicate))
	}
	if s.topology != nil {
		mux.Handle("GET /api/v1/storage/topology", g.session(s.handleTopology))
	}
	// Storage 授权行(naslo-oivm.1,storage_grants.go):§6.1 权限界面,
	// 全族 admin-only。路径归队 spaces 族(挂载/票面偏差裁决见
	// storage_grants.go 文件头)。
	if s.grants != nil {
		mux.Handle("GET /api/v1/storage/spaces/{uid}/grants", g.admin(principalAdmin(s.authorizeGrants), s.handleStorageGrantsList))
		mux.Handle("PUT /api/v1/storage/spaces/{uid}/grants/{subject}", g.admin(principalAdmin(s.authorizeGrants), s.handleStorageGrantSet))
		mux.Handle("DELETE /api/v1/storage/spaces/{uid}/grants/{subject}", g.admin(principalAdmin(s.authorizeGrants), s.handleStorageGrantDelete))
	}
	return mux
}

type storagePlanRequest struct {
	Goal string `json:"goal"`
}

// handlePlan 目标方案展示(纯读)。空集是 [] 不是 null;方案不含任何
// 执行承诺(闸在执行面)。
func (s *StorageSpacesService) handlePlan(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	var req storagePlanRequest
	if !decodeJSON(w, r, "storage spaces", &req, MaxStorageSpacesBodyBytes) {
		return
	}
	view, err := s.surface.Plan(r.Context(), req.Goal)
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	if view.Options == nil {
		view.Options = []StorageOptionView{}
	}
	writeJSON(w, http.StatusOK, view)
}

// handleCreateDisk 单盘空间创建(同步 200 + 台账事实投影;不发 202:
// 域执行面是同步链,拒绝/成功都以事实应答)。管理角色门先于形状门
// (naslo-t80)。principal 只取会话,绝不取请求体(身份判定不在 wire 上)。
func (s *StorageSpacesService) handleCreateDisk(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req StorageCreateDiskRequest
	if !decodeJSON(w, r, "storage spaces", &req, MaxStorageSpacesBodyBytes) {
		return
	}
	view, err := s.surface.CreateSingleDisk(r.Context(), req, p.UID)
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleCreateRedundantSpace 冗余空间创建(同步 200 + 台账事实投影;不发
// 202:域执行面是同步链,拒绝/成功都以事实应答)。布局词形/逐成员四拒腿
// 闸全部在域面且先于效应,typed 拒绝逐字透传(拒绝即零写);mergerfs/
// 词表外布局是域/装配面的 typed UNSUPPORTED/SCHEMA_INVALID。
func (s *StorageSpacesService) handleCreateRedundantSpace(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req StorageCreateRedundantSpaceRequest
	if !decodeJSON(w, r, "storage spaces", &req, MaxStorageSpacesBodyBytes) {
		return
	}
	view, err := s.surface.CreateRedundantSpace(r.Context(), req, p.UID)
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	if view.Members == nil {
		view.Members = []string{}
	}
	writeJSON(w, http.StatusOK, view)
}

// handleDestroyPrecheck 销毁预检(同步 200 + 事实投影)。销毁族的成员
// (naslo-t80:admin 门)。预检是只核对不销毁;typed 拒绝(四拒腿)逐字
// 透传。
func (s *StorageSpacesService) handleDestroyPrecheck(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.surface.DestroyPrecheck(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleDestroyPlan 销毁预览(同步 200 + 决策锚)。销毁族的成员
// (naslo-t80:admin 门——锚是销毁确认流的决策基座)。零写入;拒绝逐字
// 透传(四拒腿)。
func (s *StorageSpacesService) handleDestroyPlan(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.surface.DestroyPlan(r.Context(), r.PathValue("uid"))
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleDestroy 销毁执行(同步 200 + 台账事实投影)。确认语义归域:
// confirm=false → 428 零效应;锚失配 → 409;拒绝/成功都以事实应答,
// typed 码逐字透传(本端点不取 If-Match:决策锚已承担实体版本前置,
// 见文件头端点裁决)。销毁族的最高危动词,管理角色门先于形状门
// (naslo-t80)。
func (s *StorageSpacesService) handleDestroy(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req StorageDestroyRequest
	if !decodeJSON(w, r, "storage spaces", &req, MaxStorageSpacesBodyBytes) {
		return
	}
	// 会话主体随面透传(naslo-2ea0:storage.destroy 审计的 actor)。
	view, err := s.surface.Destroy(r.Context(), r.PathValue("uid"), req, p.UID)
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleDiskInit 磁盘初始化（naslo-n15i）。管理角色门先于形状门（与创
// 建/销毁同族,naslo-t80）。领域的 FORMAT 闸统一核对 COMPLETE、空白、
// 身份和物理资格;当前观察源不能证明物理资格时,域以 typed 拒绝零效应。
func (s *StorageSpacesService) handleDiskInit(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req StorageDiskInitRequest
	if !decodeJSON(w, r, "storage spaces", &req, MaxStorageSpacesBodyBytes) {
		return
	}
	view, err := s.surface.InitDisk(r.Context(), req, p.UID)
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleExportSpace zfs 池空间暂时下线(同步 200 + 台账事实投影)。管理
// 角色门先于形状门(与创建/销毁同族,naslo-rir3);无请求体(可逆动词,
// 无锚无确认门);typed 拒绝(生命周期冲突/身份不符/内核拒绝)逐字透传,
// 拒绝即零效应。
func (s *StorageSpacesService) handleExportSpace(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.ExportSpace(r.Context(), r.PathValue("uid"), principal.UID)
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleImportExportedPool 显式再导入(同步 200 + 台账事实投影)。管理
// 角色门先于形状门;无请求体;typed 拒绝逐字透传(非 EXPORTED 行的
// 生命周期冲突/零成员证据/挂载点占用/结算失败),拒绝即零效应(挂载
// 结算失败时行保持 PENDING,显式重试面由 settle 动词承担)。
func (s *StorageSpacesService) handleImportExportedPool(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	view, err := s.surface.ImportExportedPool(r.Context(), r.PathValue("uid"), principal.UID)
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleQuotaSet 限额登记/更新(CAS)。配额写面管理角色门先于形状门
// (naslo-7pn:对其他主体设限是存储管理动作,admin-only)。域 typed 拒绝
// 逐字透传:后端不支持空间层配额是 UNSUPPORTED(不以 NAS 台账虚构),
// stale 版本是 RESOURCE_VERSION_CONFLICT,重复创建是 ALREADY_EXISTS。
func (s *StorageSpacesService) handleQuotaSet(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var req StorageQuotaRequest
	if !decodeJSON(w, r, "storage spaces", &req, MaxStorageSpacesBodyBytes) {
		return
	}
	view, err := s.quota.SetQuota(r.Context(), principal.UID, req)
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	writeJSON(w, http.StatusOK, view)
}

// handleQuotaList 读回某层在某作用域空间内的全部限额(含用量投影;
// 空集是 [] 不是 null)。
func (s *StorageSpacesService) handleQuotaList(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	views, err := s.quota.ListQuotas(r.Context(), r.PathValue("layer"), r.PathValue("scopeUid"))
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	if views == nil {
		views = []StorageQuotaView{}
	}
	writeJSON(w, http.StatusOK, views)
}

// handleQuotaDelete 按 CAS 移除限额(204)。配额写面管理角色门同登记
// (naslo-7pn:移除=登记的反向管理动作,admin-only)。expectedVersion 是
// 必填查询参数——没有版本声明的删除不接受(§4.3 乐观并发)。
func (s *StorageSpacesService) handleQuotaDelete(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	raw := r.URL.Query().Get("expectedVersion")
	version, err := strconv.ParseInt(raw, 10, 64)
	if err != nil || version <= 0 {
		writeError(w, "storage spaces", errs.E(errs.CodeSchemaInvalid,
			"quota delete requires a positive expectedVersion query parameter",
			"field", "expectedVersion"))
		return
	}
	if err := s.quota.DeleteQuota(r.Context(), principal.UID, r.PathValue("layer"),
		r.PathValue("subjectUid"), r.PathValue("scopeUid"), version); err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// handleTopology 空间拓扑投影(纯读)。空集是 [] 不是 null(关系/组/
// 成员逐层保形);typed 拒绝逐字透传。呈现事实不是授权:破坏性动作的
// 执行闸独立重核(文件头拓扑面注记)。
func (s *StorageSpacesService) handleTopology(w http.ResponseWriter, r *http.Request, _ SessionPrincipal) {
	view, err := s.topology.Topology(r.Context())
	if err != nil {
		writeError(w, "storage spaces", err)
		return
	}
	if view.Spaces == nil {
		view.Spaces = []StorageSpaceTopologyEntryView{}
	}
	if view.Aggregate.Groups == nil {
		view.Aggregate.Groups = []StorageBackendFSCapacityView{}
	}
	for i := range view.Spaces {
		if view.Spaces[i].Relations == nil {
			view.Spaces[i].Relations = []StorageSpaceRelationView{}
		}
	}
	for i := range view.Aggregate.Groups {
		if view.Aggregate.Groups[i].SpaceUIDs == nil {
			view.Aggregate.Groups[i].SpaceUIDs = []string{}
		}
	}
	writeJSON(w, http.StatusOK, view)
}
