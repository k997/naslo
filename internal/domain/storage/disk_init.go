package storage

// disk_init.go — 磁盘初始化编排（naslo-n15i，architecture.md §5.1
// 「格式化和销毁之前重新核对设备身份、系统盘/使用情况和引用」的同族
// 扩展）：受控的分区表初始化（GPT/MBR 建表 → 整盘单分区 → 分区文件系
// 统），并按需把分区登记为存储空间。它与空间创建的关系：初始化只把盘
// 带到「带分区的可用」状态；登记腿与单盘创建链共用同一套台账面
// （CreateSpace/AdoptSpace/RecordMount/SettleMount），不重建任何一段。
//
// 安全闸链序（与 create_disk.go 同构，闸必须先于一切效应）：
//
//	(0) 词形校验（全部在效应之前拒绝）
//	(1) 确认门:Confirm=false → typed 428（零效应;so9.5 destroy 先例）
//	(2) 串行闸:与 create 族同一张 CreateSerialGate（装配共享实例）——
//	    初始化的破坏性半径与创建同盘互斥（naslo-lgec 三链同实例的推广）
//	(3) 新鲜观察:观察面答"不新鲜"即拒绝
//	(4) 引用核验:稳定引用必须解析到目标盘
//	(5) 安全闸:CheckDestructiveTargetVerdict(FORMAT, Blank=true)——
//	    四拒腿原样复用;空白盘假定把"带签名/挂载/引用的盘"全部挡下
//	(6) 效应链（恰好一次,顺序固定）:建表 → 建分区 → （世界已变:退休
//	    观察+水位线）→ 分区文件系统 → 写后必观察（域级确认,有界传播窗）
//	(7) 可选登记:GPT 分区按链内现铸的唯一分区名（naslo-<16hex>,naslo-
//	    0cbx:固定词形跨盘碰撞——by-partlabel 稳定引用入台账
//	    （CreateSpace 带同事务审计 → 绑定 → 挂载意图 → fstab 结算 → 重读）
//
// 观察边界（诚实钉死）：设备扫描台账的判定集合只有顶层盘（分区不是候
// 选），域对「分区已存在」的直接证据来自效应收据——helper 侧写后必观察
// （sfdisk -d 读回的条目事实）与 mkfs 收据（blkid 的新文件系统身份）；
// 域级写后必观察消费判定行的事实面提升（devicecandidate.go:整盘闭包恰
// 有一种签名时提升到盘行 Fstype）——确认谓词是「目标盘行携带新文件系
// 统的签名」。分区表本身在观察向量里不可见（无签名分区不产生排除证据）
// 是观察面的既有边界，不是本链的降级：破坏性授权仍由效应前的空白盘闸
// 全额担保，效应后的每一步都有收据与重观察双面认账。
//
// 登记腿的引用词形裁决：GPT 方案的分区名按链现铸唯一词形（naslo-<16hex>,
// naslo-0cbx:固定词形 naslo-p1 跨盘碰撞——第二块盘效应落地后才发现
// by-partlabel 解析到第一块盘分区,盘已清空登记被拒;双同 label 分区跨
// 重启 udev 符号链接可翻转）,/dev/disk/by-partlabel/<label> 是内核标准
// 跨重启稳定词形；登记前域侧验证该引用解析到分区收据携带的内核身份
// （不解析/指别处 = typed 拒绝——登记一个指向别处的引用是制造漂移;
// 解析核验同时是分区名效应的写后观察）。MBR 没有等价稳定词形
// （by-id 的分区名依赖盘名,域不可预知）,RegisterSpace 对 MBR typed
// UNSUPPORTED——初始化照常可做,只不开登记口（诚实缩面,不发明词形）。
//
// 端口（装配层注入;测试注入替身,构造期 fail-closed）：
//   - PartitionEffect:helper disk.partition.mklabel/mkpart 的消费侧;
//   - PartitionFormatEffect:helper disk.format.<fs> 对分区节点的消费侧
//     （证据由装配从分区节点现取——聚合设备同款,域看不见分区台账）;
//   - FreshScanSource/ScanInvalidator/DeviceRefResolver:与创建链同一组
//     观察缝;SerialGate:与 create 族共享的同一张闸。
//
// 效应请求/收据结构的 json 标签(naslo-ca0d):跨进程编排缝的效应腿
// wire 形状单源——Core 侧编排器经 Manager 的 storage-host 效应腿投递,
// 两侧同构建、词形同源。仅注解,零行为变更。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// InitTable 是初始化的分区表产品词表（冻结字符串;helper 侧工具词 gpt/
// dos 的映射归本域,消费方只见产品词）。
type InitTable string

const (
	TableGPT InitTable = "GPT"
	TableMBR InitTable = "MBR"
)

// initTableTools 把产品词映射到 helper 族的工具词（gpt|dos 封闭词表）。
func initTableTools(t InitTable) (string, bool) {
	switch t {
	case TableGPT:
		return "gpt", true
	case TableMBR:
		return "dos", true
	}
	return "", false
}

// gptStableRefPrefix 是 GPT 登记腿的稳定引用词形前缀（udev 标准词形）。
const gptStableRefPrefix = "/dev/disk/by-partlabel/"

// newGPTPartitionName 现铸本链 GPT 分区名：naslo- 前缀 + 16 个小写 hex
// （crypto/rand 8 字节;词形谓词与 helper mkpart 校验同一份）。唯一性是
// 这里的语义本体（naslo-0cbx）：分区名是 by-partlabel 稳定引用的键，跨盘
// 复用同一词形会让第二块盘的破坏性效应落地后才发现 by-partlabel 解析到
// 第一块盘分区（盘已清空、登记被拒），而两个同 label 分区让 udev 符号
// 链接指派依赖枚举序、跨重启可翻转。随机源缺席是部署事故：没有唯一词形
// 就没有可登记的稳定引用,typed 拒绝（零效应,效应还没开始）。
func newGPTPartitionName() (string, error) {
	var b [8]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("storage: crypto/rand unavailable; a GPT partition name cannot be minted without it (%v)", err))
	}
	return helper.GPTPartitionNamePrefix + hex.EncodeToString(b[:]), nil
}

// GPTStableDeviceRef 渲染一个产品 GPT 分区名的跨重启稳定引用（词形唯一
// 来源;mkpart payload 的 Name 是同一事实的另一侧）。
func GPTStableDeviceRef(partitionName string) string { return gptStableRefPrefix + partitionName }

// MakeLabelRequest 是建表效应的输入。证据段是闸核验过的目标盘事实
// （helper 侧二次核验的锚）。
type MakeLabelRequest struct {
	DeviceRef  string `json:"deviceRef"`
	Label      string `json:"label"` // helper 族工具词（gpt|dos）
	MajorMinor string `json:"majorMinor"`
	Serial     string `json:"serial"`
	SizeBytes  int64  `json:"sizeBytes"`
}

// PartitionLabelReceipt 是建表效应的收据（helper 侧 sfdisk 读回认账）。
type PartitionLabelReceipt struct {
	DeviceRef string `json:"deviceRef"`
	Label     string `json:"label"`
}

// MakePartRequest 是建分区效应的输入（整盘单分区方案;方案词形归 helper
// 族,不在请求上）。PartitionName 是本链现铸的 GPT 分区名（MBR 为空——
// helper 按表词分流;效应实现原样入 payload,登记腿的稳定引用从同一名字
// 渲染,两侧永不漂移）。
type MakePartRequest struct {
	DeviceRef     string `json:"deviceRef"`
	Label         string `json:"label"`
	PartitionName string `json:"partitionName"`
	MajorMinor    string `json:"majorMinor"`
	Serial        string `json:"serial"`
	SizeBytes     int64  `json:"sizeBytes"`
}

// PartitionReceipt 是建分区效应的收据：helper 侧 sfdisk 读回的唯一条目
// 事实 + 装配侧对该节点的内核身份现取（PartitionMajorMinor/SizeBytes;
// 域看不见分区台账,这两个事实由效应实现从收据引用现取并自带回来）。
type PartitionReceipt struct {
	DeviceRef  string `json:"deviceRef"`
	NodePath   string `json:"nodePath"`
	Number     int    `json:"number"`
	Label      string `json:"label"`
	MajorMinor string `json:"majorMinor"`
	SizeBytes  int64  `json:"sizeBytes"`
}

// PartitionFormatRequest 是分区文件系统效应的输入。证据来自分区收据
// （效应实现自己的观察,不是调用方断言）。
type PartitionFormatRequest struct {
	DeviceRef  string `json:"deviceRef"`
	FSType     string `json:"fsType"`
	MajorMinor string `json:"majorMinor"`
	SizeBytes  int64  `json:"sizeBytes"`
}

// PartitionEffect 是分区表初始化效应端口（helper disk.partition.* 的消
// 费侧窄接口）。三态纪律与 FormatEffect 相同：失败且结果不明 typed
// OPERATION_UNCERTAIN 原样上抛,绝不重试第二个效应。
type PartitionEffect interface {
	MakeLabel(ctx context.Context, req MakeLabelRequest) (PartitionLabelReceipt, error)
	MakePart(ctx context.Context, req MakePartRequest) (PartitionReceipt, error)
}

// PartitionFormatEffect 是分区文件系统效应端口（对分区节点的 mkfs;聚合
// 设备同款的证据现取归实现）。
type PartitionFormatEffect interface {
	FormatPartition(ctx context.Context, req PartitionFormatRequest) (FormatReceipt, error)
}

// InitDiskRequest 是磁盘初始化请求。身份期望来自界面展示时刻的观察——
// 执行面以最新观察重核（与单盘创建同一闸）。Confirm=false 是 typed 428
// 零效应（销毁先例:破坏性动词的确认门不可绕过）。
type InitDiskRequest struct {
	// DeviceMajorMinor 是目标盘（boot 期内核身份）;DeviceRef 是稳定引用
	// （/dev/disk/by-id/...）。
	DeviceMajorMinor  string
	DeviceRef         string
	ExpectedWWN       string
	ExpectedSerial    string
	ExpectedSizeBytes int64
	// Table 是分区表产品词（GPT|MBR）。FSType 是分区文件系统（fstab 封
	// 闭词表内且不在盲挂词表）。
	Table  InitTable
	FSType string
	// RegisterSpace 声明初始化后按分区登记存储空间（仅 GPT;Name/
	// MountPoint 是登记腿的台账形状）。Actor 是会话主体（审计行）。
	RegisterSpace bool
	Name          string
	MountPoint    string
	Actor         string
	// AdvancedStorage 授权目标为高级准入类设备(usb 等非标准 transport;
	// 证据不可分类的设备同路径——2026-10-21 设备分类裁决第5条)。
	// SharedOwnershipConfirmed 确认共享访问类设备(iscsi/nvme-fabric)的
	// 本机使用归属(裁决第8条)。授权绑定本请求的目标身份(裁决第10条:
	// 身份漂移由执行闸 409,重新授权)。
	AdvancedStorage          bool
	SharedOwnershipConfirmed bool
	// Confirm 是破坏性确认门（false → typed 428,零效应）。
	Confirm bool
}

// DiskInitOutcome 是初始化链的产出事实：效应收据（helper 读回认账）+
// 可选登记腿的台账行（重读,不是内存投影）。StableDeviceRef 仅 GPT 携带
// （登记腿验证过的跨重启引用;未登记也携带——分区的稳定词形是事实）。
type DiskInitOutcome struct {
	DeviceMajorMinor string
	Table            InitTable
	Partition        PartitionReceipt
	FSType           string
	FSUUID           string
	StableDeviceRef  string
	Space            *Space
	Mount            *MountRecord
}

// DiskInitializer 编排磁盘初始化链。全部端口构造期 fail-closed;gate 是
// 与 create 族共享的进程内串行闸（naslo-lgec 法系:装配注入同一实例,
// 初始化与创建/迁移的重叠设备集互斥同归一张闸）。
type DiskInitializer struct {
	db     ControlDB
	scans  FreshScanSource
	part   PartitionEffect
	format PartitionFormatEffect
	refs   DeviceRefResolver
	stale  ScanInvalidator
	mount  MountApplyOptions
	// nested 是纳管前嵌套挂载观察缝(§5.2,naslo-7nt0):登记腿请求根
	// 之下已有挂载点 → typed 拒绝,零效应零台账。装配注入 files 域的
	// 注册面观察。
	nested NestedMountScanner
	gate   *CreateSerialGate
}

// NewDiskInitializer 装配初始化器。端口缺席或挂载参数不完整是部署错误,
// typed 拒绝;gate 变参与 NewSingleDiskCreator 同规（不传 = 私有闸;显式
// nil = 部署错误;显式实例 = 装配共享——产品装配必须传入与 create 族同
// 一实例）。
func NewDiskInitializer(db ControlDB, scans FreshScanSource, part PartitionEffect,
	format PartitionFormatEffect, refs DeviceRefResolver, stale ScanInvalidator,
	mount MountApplyOptions, nested NestedMountScanner, gate ...*CreateSerialGate) (*DiskInitializer, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "storage: disk initializer requires the control db")
	}
	if scans == nil {
		return nil, errs.E(errs.CodeInternal, "storage: disk initializer requires a fresh scan source")
	}
	if part == nil {
		return nil, errs.E(errs.CodeInternal, "storage: disk initializer requires a partition effect")
	}
	if format == nil {
		return nil, errs.E(errs.CodeInternal, "storage: disk initializer requires a partition format effect")
	}
	if refs == nil {
		return nil, errs.E(errs.CodeInternal, "storage: disk initializer requires a device ref resolver")
	}
	if stale == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: disk initializer requires a scan invalidator; a post-effect re-observation cannot be guaranteed without it")
	}
	if nested == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: disk initializer requires a nested mount scanner; pre-adoption nested-mount identification (§5.2) must be real, not absent")
	}
	if err := mount.validate(); err != nil {
		return nil, err
	}
	if _, err := spacesMountRoot(mount); err != nil {
		return nil, err
	}
	serial, err := createGateOrOwn("disk initializer", gate)
	if err != nil {
		return nil, err
	}
	return &DiskInitializer{db: db, scans: scans, part: part, format: format, refs: refs, stale: stale,
		mount: mount, nested: nested, gate: serial}, nil
}

// SerialGate 暴露本初始化器持有的串行闸（装配观测缝:钉测断言初始化链
// 与 create 族共享同一实例）。
func (c *DiskInitializer) SerialGate() *CreateSerialGate { return c.gate }

// Init 执行磁盘初始化链。任何拒绝零效应:分区表效应零调用（效应只在闸
// 放行后按序发生）;效应已发生而观察证明不了结果 → OBSERVATION_STALE
// （结果不明,绝不结算成已初始化）。
func (c *DiskInitializer) Init(ctx context.Context, req InitDiskRequest) (DiskInitOutcome, error) {
	// (0) 词形（全部在效应之前拒绝;SCHEMA_INVALID 是调用方错误）。
	deviceRef, err := normalizeDeviceRef(req.DeviceRef)
	if err != nil {
		return DiskInitOutcome{}, err
	}
	if !validDeviceString(req.DeviceMajorMinor) {
		return DiskInitOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"initialization target must be a major:minor kernel identity",
			"field", "deviceMajorMinor", "deviceMajorMinor", req.DeviceMajorMinor)
	}
	label, ok := initTableTools(req.Table)
	if !ok {
		return DiskInitOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"partition table must be GPT or MBR", "field", "table", "table", string(req.Table))
	}
	// (0.1) 分区名现铸（naslo-0cbx）:GPT 链在此刻铸唯一分区名（PARTLABEL
	//     / by-partlabel 稳定引用的键）——跨盘复用固定词形的碰撞链在效应
	//     之前就结构性排除。铸名在任何观察消费/效应之前;失败 typed 拒绝
	//     零效应。
	partitionName := ""
	if req.Table == TableGPT {
		if partitionName, err = newGPTPartitionName(); err != nil {
			return DiskInitOutcome{}, err
		}
	}
	if !helper.FstabFSTypeAllowed(req.FSType) || helper.BlindMountForbidden(req.FSType) {
		return DiskInitOutcome{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("disk initialization does not offer fsType %q (outside the fstab closed vocabulary, or blind-mount forbidden)", req.FSType),
			"field", "fsType", "fsType", req.FSType)
	}
	mountPoint := ""
	if req.RegisterSpace {
		// 登记腿词形：稳定引用只有 GPT 方案有（MBR 的分区名依赖盘名,
		// 域不可预知——诚实缩面,不发明词形）。挂载点钉在产品空间挂载根
		// 内（与创建链同规,域面同构 fail-closed）。
		if req.Table != TableGPT {
			return DiskInitOutcome{}, errs.E(errs.CodeUnsupported,
				"registering a space from the initialized partition requires GPT (MBR carries no stable cross-boot reference for the mount record)",
				"field", "table", "table", string(req.Table))
		}
		if !validSpaceName(strings.TrimSpace(req.Name)) {
			return DiskInitOutcome{}, spaceNameSchemaError(req.Name)
		}
		spaceRoot, err := spacesMountRoot(c.mount)
		if err != nil {
			return DiskInitOutcome{}, err
		}
		if mountPoint, err = normalizeSpaceMountPath(req.MountPoint, spaceRoot); err != nil {
			return DiskInitOutcome{}, err
		}
	}
	// (1) 确认门:初始化清空目标盘上的全部数据,无确认 typed 428、零效应
	//     （so9.5 destroy 先例）。
	if !req.Confirm {
		return DiskInitOutcome{}, errs.E(errs.CodePreconditionRequired,
			"disk initialization repartitions the target and requires explicit confirmation",
			"action", "disk-init", "confirm", "required")
	}
	// (2) 串行闸:目标设备键的进程内 try 占用（与 create 族同一张闸）。
	//     词形合法之后、任何观察消费之前;链出口释放（含 panic 路径）。
	release, err := c.gate.Acquire([]string{req.DeviceMajorMinor})
	if err != nil {
		return DiskInitOutcome{}, err
	}
	defer release()
	// (2.5) 纳管前嵌套挂载识别(§5.2,naslo-7nt0;仅登记腿):请求根之下
	//       已有挂载点 → typed NESTED_MOUNTS,零效应零台账(建表/建分区/
	//       格式化都还没发生);挂载表读不出 = 观察不完整,同样拒绝
	//       (fail-closed,不是「没有嵌套挂载」)。
	if req.RegisterSpace {
		if err := refuseNestedMountsUnder(c.nested, mountPoint); err != nil {
			return DiskInitOutcome{}, err
		}
	}
	// (3) 新鲜观察。
	scan, err := requireFreshScan(ctx, c.scans)
	if err != nil {
		return DiskInitOutcome{}, err
	}
	// (4) 引用核验:稳定引用必须解析到目标盘。
	refKey, err := c.refs.ResolveDeviceRef(ctx, deviceRef)
	if err != nil {
		return DiskInitOutcome{}, fmt.Errorf("storage: resolve device ref %s: %w", deviceRef, err)
	}
	// (5) 安全闸（FORMAT,空白盘假定）:四拒腿原样复用——系统盘/身份漂移/
	//     存在引用/观察不完整,任一命中 typed 拒绝零效应。初始化是 FORMAT
	//     族的破坏性动词:目标必须是 COMPLETE 观察下的空白 ELIGIBLE 盘。
	refs, err := loadDeviceReferences(ctx, c.db, c.refs, "")
	if err != nil {
		return DiskInitOutcome{}, err
	}
	if _, err := CheckDestructiveTargetVerdict(GateInput{
		Verb: GateFormat,
		Expected: DeviceExpectation{
			MajorMinor: req.DeviceMajorMinor, DeviceRef: deviceRef,
			WWN: req.ExpectedWWN, Serial: req.ExpectedSerial,
			SizeBytes: req.ExpectedSizeBytes, Blank: true,
		},
		Scan:           scan,
		ResolvedRefKey: refKey,
		References:     refs,
		Authorization: DeviceAuthorization{
			Advanced:                 req.AdvancedStorage,
			SharedOwnershipConfirmed: req.SharedOwnershipConfirmed,
		},
	}); err != nil {
		return DiskInitOutcome{}, err
	}
	// (6) 效应链（闸放行后按序恰好一次）。证据取闸运行所依据的最新观察
	//     ——helper 侧二次核验的锚与创建链同源。
	target, _, targetFound := findJudgedDevice(scan, req.DeviceMajorMinor)
	if !targetFound {
		return DiskInitOutcome{}, gateRefuse(errs.CodeNotFound, ReasonGateDeviceAbsent,
			"device %s vanished between the gate and the partition effect", req.DeviceMajorMinor)
	}
	labelReceipt, err := c.part.MakeLabel(ctx, MakeLabelRequest{
		DeviceRef: deviceRef, Label: label,
		MajorMinor: req.DeviceMajorMinor, Serial: target.Serial, SizeBytes: target.SizeBytes,
	})
	if err != nil {
		return DiskInitOutcome{}, fmt.Errorf("storage: mklabel %s: %w", deviceRef, err)
	}
	if labelReceipt.Label != label {
		return DiskInitOutcome{}, errs.E(errs.CodeInternal,
			"mklabel receipt carries a different table than the action registered; refusing to continue an unconfirmed chain",
			"deviceRef", deviceRef, "label", labelReceipt.Label)
	}
	partReceipt, err := c.part.MakePart(ctx, MakePartRequest{
		DeviceRef: deviceRef, Label: label, PartitionName: partitionName,
		MajorMinor: req.DeviceMajorMinor, Serial: target.Serial, SizeBytes: target.SizeBytes,
	})
	if err != nil {
		return DiskInitOutcome{}, fmt.Errorf("storage: mkpart %s: %w", deviceRef, err)
	}
	if partReceipt.NodePath == "" || partReceipt.MajorMinor == "" || partReceipt.SizeBytes <= 0 {
		return DiskInitOutcome{}, errs.E(errs.CodeInternal,
			"partition receipt carries no usable node identity; refusing a blind format of the partition",
			"deviceRef", deviceRef, "node", partReceipt.NodePath)
	}
	// 建表+建分区已改变世界:退休既有观察再格式化（水位线兜底与创建链
	// 同规）——分区文件系统效应的世界是建分区之后的世界。
	watermark := c.stale.ForceRefresh()
	scan2, err := requireFreshScan(ctx, c.scans)
	if err != nil {
		return DiskInitOutcome{}, err
	}
	if !watermark.IsZero() && !scan2.CollectedAt.After(watermark) {
		return DiskInitOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-partition observation was not collected after the partition effects (waterline %s); refusing to continue the chain on a stale world",
			watermark.Format(time.RFC3339))
	}
	if _, _, still := findJudgedDevice(scan2, req.DeviceMajorMinor); !still {
		return DiskInitOutcome{}, gateRefuse(errs.CodeNotFound, ReasonGateDeviceAbsent,
			"device %s vanished after the partition effects; refusing to continue the chain", req.DeviceMajorMinor)
	}
	formatReceipt, err := c.format.FormatPartition(ctx, PartitionFormatRequest{
		DeviceRef: partReceipt.NodePath, FSType: req.FSType,
		MajorMinor: partReceipt.MajorMinor, SizeBytes: partReceipt.SizeBytes,
	})
	if err != nil {
		return DiskInitOutcome{}, fmt.Errorf("storage: format partition %s: %w", partReceipt.NodePath, err)
	}
	if formatReceipt.FSUUID == "" {
		return DiskInitOutcome{}, errs.E(errs.CodeInternal,
			"partition format effect did not report the new filesystem identity; refusing to settle on an unobserved receipt",
			"node", partReceipt.NodePath)
	}
	// (6.5) 写后必观察（域级）:效应已改变世界——退休+水位线+确认谓词
	//     「目标盘行携带新文件系统签名」(判定行的事实面提升是域对分区
	//     文件系统的唯一直接视图;udev 传播窗走有界重观察,效应从不重试)。
	watermark = c.stale.ForceRefresh()
	scan3, err := requireFreshScan(ctx, c.scans)
	if err != nil {
		return DiskInitOutcome{}, err
	}
	if !watermark.IsZero() && !scan3.CollectedAt.After(watermark) {
		return DiskInitOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-format observation was not collected after the partition format (waterline %s); the pre-effect world cannot confirm fs %q",
			watermark.Format(time.RFC3339), formatReceipt.FSUUID)
	}
	scan3, confirmed, err := confirmPostEffectScan(ctx, c.scans, c.stale, scan3,
		func(s *CommittedScan) bool {
			d, _, ok := findJudgedDevice(s, req.DeviceMajorMinor)
			return ok && d.Fstype == formatReceipt.FSType
		})
	if err != nil {
		return DiskInitOutcome{}, err
	}
	if !confirmed {
		return DiskInitOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-format observation does not confirm fs %q on the initialized partition of device %s; refusing to settle an uncertain effect",
			formatReceipt.FSType, req.DeviceMajorMinor)
	}
	out := DiskInitOutcome{
		DeviceMajorMinor: req.DeviceMajorMinor,
		Table:            req.Table,
		Partition:        partReceipt,
		FSType:           formatReceipt.FSType,
		FSUUID:           formatReceipt.FSUUID,
	}
	// (7) 可选登记腿（仅 GPT）:稳定引用必须解析到分区收据的内核身份——
	//     登记一个解析不到或指别处的引用是制造漂移,typed 拒绝（此时分
	//     区已初始化,重观察是消费方的诚实出口;台账零行）。
	if req.RegisterSpace {
		// 稳定引用从本链现铸的分区名词形渲染——登记腿的解析核验（词形
		// 必须解析到分区收据的内核身份）同时是分区名效应的写后观察。
		stableRef := GPTStableDeviceRef(partitionName)
		stableKey, err := c.refs.ResolveDeviceRef(ctx, stableRef)
		if err != nil {
			return DiskInitOutcome{}, gateRefuse(errs.CodeDependencyBlocked, ReasonGateObservationIncomplete,
				"the initialized partition's stable reference %s does not resolve on this host: %v; refusing to register a space on an unresolvable reference",
				stableRef, err)
		}
		if stableKey != partReceipt.MajorMinor {
			return DiskInitOutcome{}, gateRefuse(CodeDeviceIdentityMismatch, ReasonGateRefPointsElsewhere,
				"the stable reference %s resolves to %s, not the initialized partition %s; refusing to register a space on a foreign identity",
				stableRef, stableKey, partReceipt.MajorMinor)
		}
		// 空间行 + storage.create 审计行 + 绑定行同一写事务(naslo-ukf44
		// 腿①补,CreateSpaceWithBinding 同款原子登记形状:CreateSpace→
		// AdoptSpace 分步两事务的中间窗——采纳腿失败或进程崩溃——会留下
		// v1+External+无绑定孤儿,空间名 UNIQUE(v005)使 disk-init 重试永
		// 远撞名;根登记面同款窗口已先堵齐)。审计 details 词形逐字保留。
		space, _, err := CreateSpaceWithBinding(ctx, c.db, SpaceSpec{Name: strings.TrimSpace(req.Name)}, BindingSpec{
			Provider: ProviderSingleDisk,
			FsUUID:   formatReceipt.FSUUID,
			Path:     mountPoint,
		}, WithSpaceAudit(SpaceAuditFact{
			Actor: req.Actor,
			Details: map[string]string{
				"chain":      "disk_init",
				"device":     req.DeviceMajorMinor,
				"device_ref": deviceRef,
				"partition":  partReceipt.NodePath,
				"table":      string(req.Table),
				"stable_ref": stableRef,
				"fs_type":    formatReceipt.FSType,
				"fs_uuid":    formatReceipt.FSUUID,
			},
		}))
		if err != nil {
			return DiskInitOutcome{}, err
		}
		record, err := RecordMount(ctx, c.db, RecordMountSpec{
			SpaceID:    space.UID,
			Device:     stableRef,
			MountPoint: mountPoint,
			FSType:     req.FSType,
		})
		if err != nil {
			return DiskInitOutcome{}, err
		}
		settled, _, err := SettleMount(ctx, c.db, record.UID, c.mount)
		if err != nil {
			return DiskInitOutcome{}, err
		}
		final, err := GetSpace(ctx, c.db, space.UID)
		if err != nil {
			return DiskInitOutcome{}, err
		}
		out.StableDeviceRef = stableRef
		out.Space = &final
		out.Mount = &settled
	} else {
		// 未登记:本链分区名的稳定词形仍是事实（GPT）,如实携带;MBR 无
		// 稳定词形,空串。
		out.StableDeviceRef = StableRefForTable(req.Table, partitionName)
	}
	return out, nil
}

// StableRefForTable 报告一个表词的分区稳定引用词形（GPT = 本链分区名的
// by-partlabel 词形;MBR = 空串——没有域可预知的跨重启稳定词形,如实缺席）。
func StableRefForTable(t InitTable, partitionName string) string {
	if t == TableGPT {
		return GPTStableDeviceRef(partitionName)
	}
	return ""
}
