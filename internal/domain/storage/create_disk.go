package storage

// 目标导向创建的执行面(naslo-d3z.1):单盘空间走宿主文件系统与挂载能力
// (architecture.md §5.1),链路 = 安全闸 → 格式化效应 → 写后必观察 →
// 空间+绑定 → 挂载意图→fstab 结算。本文件只编排既有领域面(CreateSpace/
// AdoptSpace/RecordMount/SettleMount/身份决策表/候选判定),不重建任何
// 一段;破坏性动词之前一律过 destructive_gate.go 的闸。
//
// 端口(装配层注入;测试注入替身):
//   - FreshScanSource:有配额的新鲜观察面(DeviceScanCoordinator.EnsureFresh
//     的消费侧投影)。fresh=false 是观察面的如实回答——执行面拒绝,绝不
//     拿陈旧观察放行破坏性动词。
//   - ScanInvalidator:效应后重观察缝(naslo-w10;生产实现是同一协调器的
//     ForceRefresh)。格式化落盘即宣告既有观察退休,「写后必观察」拿到
//     的必是效应后采集的观察,空盘闸不再有陈旧世界可借。
//   - DeviceRefResolver:台账里的设备引用路径 → boot 期 major:minor
//     (生产实现走 lstat st_rdev;不依赖挂载状态)。悬空引用(设备不在)
//     与不可读引用由引用腿分类(NotExist 证明不指目标;其余 fail closed)。
//   - FormatEffect:格式化效应(特权 mkfs 动作的消费侧端口)。真实动作归
//     helper 动作族(disk.format.<fs>,装配见 cmd/nasd(已退役,naslo-mht4)/storage_wiring.go 的
//     helperFormatEffect);端口契约:请求必须携带闸核验过的目标证据
//     (helper 侧二次核验的事实锚),收据必须自带对新文件系统身份的观察
//     (FSUUID)——效应不自证不收。
//   - ForeignReferenceSource:外域引用检查(shared folder 等跨域事实)。
//     存储域看不见别的域——销毁预检必须显式问;端口缺席是构造错误,
//     不是"没有引用"。
//
// 三态与零写纪律:闸拒绝/效应失败/重观察不认账 → 台账零行;效应已发生
// 而观察证明不了结果 → OBSERVATION_STALE(结果不明,绝不结算成已创建)。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// FreshScanSource 是执行面消费新鲜扫描的端口(装配层以设备扫描协调器的
// EnsureFresh 实现;fresh=false 是观察面的如实回答)。
type FreshScanSource interface {
	FreshScan(ctx context.Context) (*CommittedScan, bool, error)
}

// ScanInvalidator 是破坏性效应后的重观察缝(naslo-w10):效应落盘改变了
// 世界,创建链在「写后必观察」腿之前宣告既有观察全部退休,之后的
// FreshScan 必须产出效应后采集的新观察——「复用效应前观察」确认效应
// 结果的路径被结构性堵死。生产实现是 DeviceScanCoordinator.ForceRefresh
// (装配注入与 FreshScanSource 同源的同一协调器实例);缺此端口或端口
// 不诚实,效应后的世界就拿不到重观察,空盘闸的保证随之失守。其他携带
// 破坏性效应的链同批接缝:冗余创建已接(naslo-0vl,构造期必填+效应后
// ForceRefresh+水位线兜底);迁移链域侧已接(naslo-m59d,构造器必填+
// phasePrepare 效应后 ForceRefresh+水位线)——生产装配的格式化腿仍是
// NOT_IMPLEMENTED 替身,转正时缝已编译期强制在位(1pq 裁决:copy/swap
// 动作族缺席时不单独转正格式化腿)。
type ScanInvalidator interface {
	// ForceRefresh 宣告世界已被改变,返回退休水位线(后续观察的采集
	// 时刻必须严格晚于它;零值水位线 = 未宣告,兜底钉不启用)。
	ForceRefresh() time.Time
}

// DeviceRefResolver 把台账里的设备引用路径解析为 boot 期内核身份
// major:minor。解析失败必须 typed:fs.ErrNotExist 表示引用悬空(设备
// 不在,可证明不指目标);其余错误表示不可观察(fail closed)。
type DeviceRefResolver interface {
	ResolveDeviceRef(ctx context.Context, ref string) (string, error)
}

// FormatRequest 是格式化效应的输入。MajorMinor/Serial/SizeBytes 是安全
// 闸核验过的目标证据(取自闸运行所依据的最新观察)——helper 作为独立
// root 进程在执行前按本机只读事实对同一组证据二次复核;证据不完整 =
// 盲格式化,效应实现必须 typed 拒绝。json 标签(naslo-ca0d):跨进程编排
// 缝的效应腿 wire 形状单源(仅注解,零行为变更)。
type FormatRequest struct {
	DeviceRef  string `json:"deviceRef"`
	FSType     string `json:"fsType"`
	MajorMinor string `json:"majorMinor"`
	Serial     string `json:"serial"`
	SizeBytes  int64  `json:"sizeBytes"`
}

// FormatReceipt 是格式化效应的收据:效应端口对自己结果的观察(写后必
// 观察的效应侧半)。FSUUID 为空 = 效应没有自证,执行面拒绝落账。
type FormatReceipt struct {
	DeviceRef string `json:"deviceRef"`
	FSType    string `json:"fsType"`
	FSUUID    string `json:"fsUuid"`
}

// FormatEffect 是格式化效应端口(特权 mkfs 动作的消费侧窄接口)。实现
// 必须三态诚实:失败且结果不明时返回 typed OPERATION_UNCERTAIN,执行面
// 原样上抛、绝不重试第二个效应(纪律 4/6)。mkfs 非幂等:重试 = 二次
// 覆盖,只允许经完整创建流的安全闸显式受控发生。
type FormatEffect interface {
	FormatDevice(ctx context.Context, req FormatRequest) (FormatReceipt, error)
}

// ForeignReferenceSource 是外域引用检查端口(装配层组合跨域事实;销毁
// 预检必填——看不见的域不等于不存在)。
type ForeignReferenceSource interface {
	ReferencesOnSpace(ctx context.Context, spaceUID string) ([]ReferenceHit, error)
}

// CodeNestedMounts 扩展 wire 错误词汇:注册链请求的根之下已存在嵌套挂载
// 点,该根不得纳管(§5.2「纳管前识别危险链接/嵌套挂载」)。409 +
// Blocked:世界状态不满足,等待不会自愈——先卸载/换点,再重新请求。
const CodeNestedMounts errs.Code = "NESTED_MOUNTS"

func init() {
	errs.Declare(CodeNestedMounts)
	errs.Define(CodeNestedMounts, 409, errs.Blocked)
}

// NestedMountScanner 是纳管前嵌套挂载观察端口(§5.2;naslo-7nt0):报告
// mountRoot 之下(严格)的挂载点清单。生产实现是 files 域的注册面观察
// files.ScanNestedMountsFromProc(解析 /proc/self/mountinfo),经 cmd/nasd
// 装配注入——域不互 import(archtest 规则 (a)),files 侧的扫描器单测
// 与本域注册链竖切各钉一半,合起来才是防线证据。函数类型对齐生产实现
// 的签名(零适配层)。读挂载表失败必须返回错误:证据通道失效不是
// 「没有嵌套挂载」(纪律 5,诚实降级不 fail-open)。缺席是构造错误
// (纪律 7:能力不完整就拒绝——没有观察就没有 §5.2 的纳管前识别)。
type NestedMountScanner func(mountRoot string) ([]string, error)

// refuseNestedMountsUnder 是注册链共用的纳管前嵌套挂载识别腿(在串行闸
// 之后、一切效应与台账写入之前调用,拒绝零效应零台账):挂载表之下有
// 挂载点 → typed NESTED_MOUNTS;挂载表读不出 → OBSERVATION_STALE(观察
// 不完整,刷新重试,不是「没有嵌套挂载」)。数据面逐段 dev 复验仍是
// 权威边界(DATA-006);本腿把已知嵌套挡在注册入口,补上注册与打开之间
// 的时间盲区(旧仓 NX-0533 教训的接线面)。
func refuseNestedMountsUnder(scanner NestedMountScanner, mountRoot string) error {
	nested, err := scanner(mountRoot)
	if err != nil {
		return gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"the mount table under %s cannot be observed (%v); refusing to register a root whose nested mounts are unknown",
			mountRoot, err)
	}
	if len(nested) == 0 {
		return nil
	}
	return errs.E(CodeNestedMounts,
		fmt.Sprintf("space root %s carries %d nested mount point(s) below it; a root with nested mounts cannot be registered (unmount or move them first)", mountRoot, len(nested)),
		"mountRoot", mountRoot, "nested", strings.Join(nested, ","))
}

// RefuseNestedMountsUnder 是 refuseNestedMountsUnder 的导出引用面:创建链
// 之外的第二个登记面(assembly RootRegistrySurface 的目录登记,naslo-67zwb)
// 消费同一 NestedMountScanner 端口与同一拒绝词——嵌套挂载的注册期拒绝
// 只有这一个事实源,两道登记面不各写一份。
func RefuseNestedMountsUnder(scanner NestedMountScanner, mountRoot string) error {
	return refuseNestedMountsUnder(scanner, mountRoot)
}

// CreateSingleDiskRequest 是单盘空间创建请求。身份期望(wwn/serial/size)
// 来自方案展示时刻的观察——执行面以最新观察重核(设备身份重核腿)。
type CreateSingleDiskRequest struct {
	Name string
	// DeviceMajorMinor 是方案选定的目标盘(boot 期内核身份)。
	DeviceMajorMinor string
	// DeviceRef 是目标盘的稳定设备引用(/dev/disk/by-id/...;sdX 跨重启
	// 位移是旧仓教训,产品面只收稳定引用,效应端口也按它执行)。
	DeviceRef string
	// 方案时刻的身份期望(方案面未携带强字段的盘按空串——闸以 maj:min
	// +空盘假定闭合身份)。
	ExpectedWWN       string
	ExpectedSerial    string
	ExpectedSizeBytes int64
	// MountPoint 是空间挂载点(绝对路径);FSType 必须在 fstab 封闭词表
	// 内且不在盲挂词表;MountOptions 可空 = defaults。
	MountPoint   string
	FSType       string
	MountOptions string
	// Actor 是发起创建的会话主体(naslo-2ea0:格式化效应的审计行以它记
	// actor_id;api 面从会话门透传,空 = 调用方无主体——审计行照落、
	// actor_id NULL,种子/导入等无会话调用方不发射请省略 Actor 与传空
	// 皆可)。
	Actor string
	// AdvancedStorage 授权目标为高级准入类设备(usb 等非标准 transport;
	// 证据不可分类的设备同路径——2026-10-21 设备分类裁决第5条)。
	// SharedOwnershipConfirmed 确认共享访问类设备(iscsi/nvme-fabric)的
	// 本机使用归属(裁决第8条)。授权绑定本请求的目标身份(裁决第10条:
	// 身份漂移由执行闸 409,重新授权)。
	AdvancedStorage          bool
	SharedOwnershipConfirmed bool
}

// SingleDiskOutcome 是创建链的产出事实(空间/绑定/挂载记录都是重读后的
// 台账行,不是内存投影)。
type SingleDiskOutcome struct {
	Space           Space
	Binding         Binding
	Mount           MountRecord
	FstabBackupPath string
}

// SingleDiskCreator 编排单盘空间创建链。全部端口在构造期 fail-closed
// (纪律 7:能力不完整就拒绝,不静默降级)。gate 是按设备键的进程内
// 串行闸(naslo-dvd6):缺省自带私有实例;装配层经变参注入共享实例时,
// 单盘链与冗余链的重叠设备集互斥同归一张闸。
type SingleDiskCreator struct {
	db     ControlDB
	scans  FreshScanSource
	format FormatEffect
	refs   DeviceRefResolver
	stale  ScanInvalidator
	mount  MountApplyOptions
	// nested 是纳管前嵌套挂载观察缝(§5.2,naslo-7nt0):注册根之下已有
	// 挂载点 → typed 拒绝,零效应零台账。装配注入 files 域的注册面观察。
	nested NestedMountScanner
	gate   *CreateSerialGate
	// spaceRoot 是创建面的产品挂载根(构造期从 mount 选项解析;词形
	// 拒绝腿据此把请求挂载点钉在根内,naslo-fe1p)。
	spaceRoot string
}

// NewSingleDiskCreator 装配创建器;端口缺席或挂载参数不完整是部署错误,
// typed 拒绝。stale(ScanInvalidator)是效应后重观察缝:没有它,格式化
// 之后的重观察可能原样复用效应前的 COMPLETE(naslo-w10 的击穿路径),
// 构造期即拒绝。gate 变参(naslo-dvd6):不传 = 自带私有串行闸(单链内
// 同盘互斥);显式传入 = 与其他创建族共享同一闸实例(装配层把单盘链与
// 冗余链接到一张闸上,跨链重叠设备集互斥);显式 nil 是部署错误。
func NewSingleDiskCreator(db ControlDB, scans FreshScanSource, format FormatEffect,
	refs DeviceRefResolver, stale ScanInvalidator, mount MountApplyOptions,
	nested NestedMountScanner, gate ...*CreateSerialGate) (*SingleDiskCreator, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "storage: single-disk creator requires the control db")
	}
	if scans == nil {
		return nil, errs.E(errs.CodeInternal, "storage: single-disk creator requires a fresh scan source")
	}
	if format == nil {
		return nil, errs.E(errs.CodeInternal, "storage: single-disk creator requires a format effect")
	}
	if refs == nil {
		return nil, errs.E(errs.CodeInternal, "storage: single-disk creator requires a device ref resolver")
	}
	if stale == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: single-disk creator requires a scan invalidator; a post-effect re-observation cannot be guaranteed without it")
	}
	if nested == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: single-disk creator requires a nested mount scanner; pre-adoption nested-mount identification (§5.2) must be real, not absent")
	}
	if err := mount.validate(); err != nil {
		return nil, err
	}
	spaceRoot, err := spacesMountRoot(mount)
	if err != nil {
		return nil, err
	}
	serial, err := createGateOrOwn("single-disk creator", gate)
	if err != nil {
		return nil, err
	}
	return &SingleDiskCreator{db: db, scans: scans, format: format, refs: refs, stale: stale, mount: mount,
		nested: nested, gate: serial, spaceRoot: spaceRoot}, nil
}

// createGateOrOwn 解析变参闸注入:未传 = 自带私有实例(单链互斥不缺席
// ——闸是结构性保证,不是可选优化);显式 nil = 部署错误(fail-closed,
// 不静默回落);显式实例 = 装配共享。consumer 是消费链名,进 typed 拒绝
// 的错误文本(迁移面 naslo-lgec 同规接入)。
func createGateOrOwn(consumer string, gate []*CreateSerialGate) (*CreateSerialGate, error) {
	if len(gate) == 0 {
		return NewCreateSerialGate(), nil
	}
	if gate[0] == nil {
		return nil, errs.E(errs.CodeInternal,
			"storage: "+consumer+" requires a non-nil create serial gate; passing nil must not silently fall back to a private gate")
	}
	return gate[0], nil
}

// Create 执行单盘空间创建链。任何拒绝零写:无空间行、无绑定行、无挂载
// 记录、格式化效应零调用(效应只在闸放行后发生一次)。
func (c *SingleDiskCreator) Create(ctx context.Context, req CreateSingleDiskRequest) (SingleDiskOutcome, error) {
	// (0) 请求词形:全部在效应之前拒绝(SCHEMA_INVALID 是调用方错误)。
	deviceRef, err := normalizeDeviceRef(req.DeviceRef)
	if err != nil {
		return SingleDiskOutcome{}, err
	}
	// 挂载点钉在产品空间挂载根内(naslo-fe1p):前端由名字派生
	// /srv/spaces/<name>,域面同构 fail-closed——API 直调提交的穿越
	// 挂载点在任何观察消费/效应之前 typed 拒。
	mountPoint, err := normalizeSpaceMountPath(req.MountPoint, c.spaceRoot)
	if err != nil {
		return SingleDiskOutcome{}, err
	}
	if !validSpaceName(strings.TrimSpace(req.Name)) {
		return SingleDiskOutcome{}, spaceNameSchemaError(req.Name)
	}
	if !validDeviceString(req.DeviceMajorMinor) {
		return SingleDiskOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"creation target must be a major:minor kernel identity",
			"field", "deviceMajorMinor", "deviceMajorMinor", req.DeviceMajorMinor)
	}
	if !helper.FstabFSTypeAllowed(req.FSType) || helper.BlindMountForbidden(req.FSType) {
		return SingleDiskOutcome{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("single-disk creation does not offer fsType %q (outside the fstab closed vocabulary, or blind-mount forbidden)", req.FSType),
			"field", "fsType", "fsType", req.FSType)
	}
	if _, err := normalizeMountOptions(req.MountOptions); err != nil {
		return SingleDiskOutcome{}, err
	}
	// (0.5) 串行闸(naslo-dvd6):目标设备键的进程内 try 占用——词形
	//     合法之后、任何观察消费之前。重叠设备集的在飞创建使后到者
	//     typed OPERATION_IN_PROGRESS 拒绝(零观察消费、零效应、零台账),
	//     杜绝「两请求消费同一笔 COMPLETE → 四拒腿同时放行 → 破坏性
	//     效应双重执行」的缺陷链;链出口释放(含 panic 路径),前一请求
	//     结束后的串行重放不受影响(幂等重放不误伤,见 create_gate.go)。
	release, err := c.gate.Acquire([]string{req.DeviceMajorMinor})
	if err != nil {
		return SingleDiskOutcome{}, err
	}
	defer release()
	// (0.7) 纳管前嵌套挂载识别(§5.2,naslo-7nt0):请求根之下已有挂载点
	//     → typed NESTED_MOUNTS,零效应零台账;挂载表读不出 = 观察不完整,
	//     同样拒绝(fail-closed,不是「没有嵌套挂载」)。
	if err := refuseNestedMountsUnder(c.nested, mountPoint); err != nil {
		return SingleDiskOutcome{}, err
	}
	// (1) 新鲜观察:观察面答"不新鲜"即拒绝(执行面不做第二次时钟裁决)。
	scan, err := requireFreshScan(ctx, c.scans)
	if err != nil {
		return SingleDiskOutcome{}, err
	}
	// (2) 设备引用指向核验的事实腿:引用解析到具体盘。
	refKey, err := c.refs.ResolveDeviceRef(ctx, deviceRef)
	if err != nil {
		return SingleDiskOutcome{}, fmt.Errorf("storage: resolve device ref %s: %w", deviceRef, err)
	}
	// (3) 引用事实装载(台账读,事务外)。
	refs, err := c.loadReferences(ctx, "")
	if err != nil {
		return SingleDiskOutcome{}, err
	}
	// (4) 安全闸(FORMAT):四拒任一命中 → 零效应。闸拒绝即返回。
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
		return SingleDiskOutcome{}, err
	}
	// (5) 格式化效应(闸放行后恰好一次;失败逐字上抛,零台账行)。证据
	//     取闸运行所依据的最新观察——闸已确证目标在场且身份一致,这些
	//     事实就是 helper 侧二次核验的锚。
	target, _, targetFound := findJudgedDevice(scan, req.DeviceMajorMinor)
	if !targetFound {
		return SingleDiskOutcome{}, gateRefuse(errs.CodeNotFound, ReasonGateDeviceAbsent,
			"device %s vanished between the gate and the format effect", req.DeviceMajorMinor)
	}
	receipt, err := c.format.FormatDevice(ctx, FormatRequest{
		DeviceRef:  deviceRef,
		FSType:     req.FSType,
		MajorMinor: req.DeviceMajorMinor,
		Serial:     target.Serial,
		SizeBytes:  target.SizeBytes,
	})
	if err != nil {
		return SingleDiskOutcome{}, fmt.Errorf("storage: format %s: %w", deviceRef, err)
	}
	if receipt.FSUUID == "" {
		return SingleDiskOutcome{}, errs.E(errs.CodeInternal,
			"format effect did not report the new filesystem identity; refusing to settle on an unobserved receipt",
			"deviceRef", deviceRef)
	}
	// (6) 写后必观察:效应已改变世界——先经 ScanInvalidator 宣告既有观察
	//     全部退休(naslo-w10 缝),再取新鲜观察。水位线同时是域级兜底钉:
	//     拿到的观察若采集不晚于水位线(观察面实现不诚实,或配额内合并了
	//     效应进行中的扫描),一律 typed 拒——「复用效应前观察」确认新 fs
	//     的路径全部堵死;效应后同盘二次 create 因此只能拿到效应后的观察,
	//     空盘闸对签名的裁决不再有陈旧世界可借。
	watermark := c.stale.ForceRefresh()
	scan2, err := requireFreshScan(ctx, c.scans)
	if err != nil {
		return SingleDiskOutcome{}, err
	}
	if !watermark.IsZero() && !scan2.CollectedAt.After(watermark) {
		return SingleDiskOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-format observation was not collected after the format effect (waterline %s); the pre-effect world cannot confirm fs %q on device %s",
			watermark.Format(time.RFC3339), receipt.FSUUID, req.DeviceMajorMinor)
	}
	// 刚诞生的文件系统身份要经 udev 传播窗才对 lsblk 可解析(settle 只保证
	// 已排队事件处理完):第一笔不认账时在有界窗口内重观察(每笔都是真实
	// 的 settle+重读),窗口耗尽仍不认账才按结果不明拒绝——绝不重试效应。
	scan2, confirmed, err := confirmPostEffectScan(ctx, c.scans, c.stale, scan2,
		func(s *CommittedScan) bool {
			d, _, ok := findJudgedDevice(s, req.DeviceMajorMinor)
			return ok && d.UUID == receipt.FSUUID && d.Fstype == receipt.FSType
		})
	if err != nil {
		return SingleDiskOutcome{}, err
	}
	if !confirmed {
		return SingleDiskOutcome{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"post-format observation does not confirm fs %q on device %s; refusing to settle an uncertain effect",
			receipt.FSUUID, req.DeviceMajorMinor)
	}
	// (7) 产品身份、创建审计、后端绑定与 PENDING 挂载意图同一事务落账。
	//     宿主挂载/fstab 效应留在 SettleMount:失败或结果不明时，完整
	//     Managed 台账与 PENDING 意图仍可通过 SettleMount 明确恢复。
	// 绑定 WWN/Serial 取闸所依据的新鲜观察行(target)，不取未经观察证实
	// 的请求期望值(naslo-7glo)。
	space, binding, record, err := CreateManagedSpaceWithMountIntent(ctx, c.db,
		SpaceSpec{Name: req.Name}, SpaceAuditFact{
			Actor: req.Actor,
			Details: map[string]string{
				"chain":      "single_disk",
				"device":     req.DeviceMajorMinor,
				"device_ref": deviceRef,
				"fs_type":    receipt.FSType,
				"fs_uuid":    receipt.FSUUID,
			},
		}, BindingSpec{
			Provider: ProviderSingleDisk,
			FsUUID:   receipt.FSUUID,
			WWN:      target.WWN,
			Serial:   target.Serial,
			Path:     mountPoint,
		}, RecordMountSpec{
			Device:     deviceRef,
			MountPoint: mountPoint,
			FSType:     req.FSType,
			Options:    req.MountOptions,
		})
	if err != nil {
		return SingleDiskOutcome{}, err
	}
	settled, backupPath, err := SettleMount(ctx, c.db, record.UID, c.mount)
	if err != nil {
		return SingleDiskOutcome{}, err
	}
	// (8) 重读落账后的空间行(写后必观察:outcome 携带台账事实)。
	final, err := GetSpace(ctx, c.db, space.UID)
	if err != nil {
		return SingleDiskOutcome{}, err
	}
	return SingleDiskOutcome{Space: final, Binding: binding, Mount: settled, FstabBackupPath: backupPath}, nil
}

// SerialGate 暴露本创建器持有的串行闸(装配观测缝:装配钉测断言单盘链
// 与冗余链共享同一实例,跨链重叠设备集互斥才真实成立)。
func (c *SingleDiskCreator) SerialGate() *CreateSerialGate { return c.gate }

// loadReferences 装配 NAS 侧引用事实:全部绑定、活跃挂载记录、导入记录;
// 挂载引用经解析端口分类(悬空 = 不计;不可读 = fail closed 计入)。
func (c *SingleDiskCreator) loadReferences(ctx context.Context, excludeSpaceUID string) (DeviceReferences, error) {
	return loadDeviceReferences(ctx, c.db, c.refs, excludeSpaceUID)
}

// loadDeviceReferences 是引用事实装载的共享实现(创建器与销毁预检共用)。
func loadDeviceReferences(ctx context.Context, db ControlDB, resolver DeviceRefResolver, excludeSpaceUID string) (DeviceReferences, error) {
	bindings, err := ListBindings(ctx, db)
	if err != nil {
		return DeviceReferences{}, fmt.Errorf("storage: load bindings: %w", err)
	}
	mounts, err := ListMountRecords(ctx, db)
	if err != nil {
		return DeviceReferences{}, fmt.Errorf("storage: load mount records: %w", err)
	}
	imports, err := ListImportRecords(ctx, db)
	if err != nil {
		return DeviceReferences{}, fmt.Errorf("storage: load import records: %w", err)
	}
	refs := DeviceReferences{
		ExcludeSpaceUID: excludeSpaceUID,
		Bindings:        bindings,
		Imports:         imports,
		ResolvedRefKeys: map[string]string{},
	}
	// 绑定真实路径解析(装载面;闸保持零 IO 纯判定,naslo-ukf44 腿③,
	// §5.1 祖先关系按规范化真实路径确定):EvalSymlinks 失败的条目缺席
	// ——嵌套绑定腿按 fail-closed 处置(不可证 ≠ 不嵌套)。
	refs.ResolvedBindingPaths = make(map[string]string, len(bindings))
	for _, b := range bindings {
		if b.Path == "" {
			continue
		}
		if real, ok := resolveBindingPath(b.Path); ok {
			refs.ResolvedBindingPaths[b.SpaceUID] = real
		}
	}
	// 在途迁移行(naslo-pn43):全部空间的开放行一次装载,命中判定在纯
	// 闸(被销毁空间自己的行不豁免)。读取失败 = 引用事实不完整,
	// fail closed 上抛(不当作"无迁移")。
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListOpenSpaceMigrations(ctx)
		if err != nil {
			return fmt.Errorf("storage: load open migrations: %w", err)
		}
		for _, row := range rows {
			refs.OpenMigrations = append(refs.OpenMigrations, SpaceMigration{
				UID: row.ID, SpaceUID: row.SpaceUid, Phase: row.Phase,
				Outcome: row.Outcome, TargetMajorMinor: row.TargetMajorMinor,
			})
		}
		return nil
	}); err != nil {
		return DeviceReferences{}, err
	}
	for _, m := range mounts {
		if m.State != MountStatePending && m.State != MountStateApplied {
			continue // REMOVED 是死信,不是引用
		}
		refs.Mounts = append(refs.Mounts, m)
	}
	for _, m := range refs.Mounts {
		key, class, err := resolveMountRef(ctx, resolver, m)
		switch class {
		case mountRefResolved:
			refs.ResolvedRefKeys[m.Device] = key
		case mountRefAbsent:
			// 引用悬空(设备已不在):可证明不指目标,不计入。
		default:
			if err != nil {
				return DeviceReferences{}, fmt.Errorf("storage: resolve mount ref %s: %w", m.UID, err)
			}
			refs.UnreadableMountRefs = append(refs.UnreadableMountRefs, m.UID)
		}
	}
	return refs, nil
}

// resolveMountRef 解析一条挂载记录的设备引用并三态分类。
func resolveMountRef(ctx context.Context, resolver DeviceRefResolver, rec MountRecord) (string, mountRefClass, error) {
	key, err := resolver.ResolveDeviceRef(ctx, rec.Device)
	if err == nil {
		return key, mountRefResolved, nil
	}
	if errors.Is(err, fs.ErrNotExist) {
		return "", mountRefAbsent, nil
	}
	return "", mountRefUnreadable, fmt.Errorf("storage: resolve device ref %s (record %s): %w", rec.Device, rec.UID, err)
}

// requireFreshScan 统一"新鲜观察"腿:端口错误上抛;不新鲜、没有扫描
// 或覆盖不是 COMPLETE = typed OBSERVATION_STALE(观察不完整不得当成空
// 盘)。Coverage 复核与破坏性闸(destructive_gate.go 观察前提腿)同一
// 法系:新鲜布尔只是端口的自述,覆盖完整性必须域级复核——注入实现
// (测试替身/未来装配)对 PARTIAL 答 fresh=true 时,成员解析、系统盘
// 闭包、身份判定等下游腿会照常消费残缺投影(naslo-x541)。
func requireFreshScan(ctx context.Context, src FreshScanSource) (*CommittedScan, error) {
	scan, fresh, err := src.FreshScan(ctx)
	if err != nil {
		return nil, fmt.Errorf("storage: fresh device scan: %w", err)
	}
	if !fresh || scan == nil || scan.Coverage != DeviceCoverageComplete {
		return nil, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"no fresh complete device scan is available; destructive actions refuse without complete observation")
	}
	return scan, nil
}

// postEffectConfirmAttempts 是效应后确认重观察的有界重试窗上限。刚诞生
// (或刚被擦除)的签名要经 change uevent → udevd 异步重探 → udev 数据库
// 才对 lsblk 的身份列可解析;udevadm settle 只保证「已排队事件处理完」,
// 存在事件尚未入队的传播窗(实机取证 ~100ms 量级,
// mkfs-vertical-20261007-043930.log)。窗口内每次尝试都是一次真实的重观察
// (观察通道自带 settle+重读,不是 sleep 等待):确认收据 → 结算;窗口
// 耗尽仍不认账 → 以最后一笔观察原样交还调用方按结果不明 typed 拒(fail-
// closed 不回退)。这是瞬态传播窗的有界重试,不是对确定性失败的盲重试
// (纪律 6);重试的只是观察,效应从不重试(纪律 4)。
const postEffectConfirmAttempts = 3

// confirmPostEffectScan 在有界重试窗内取一笔确认效应结果的 COMPLETE 观察。
// first 是调用方已取得的第一笔新鲜观察;confirm 是效应确认谓词(纯判定)。
// 每次推进都先退休上一笔不认账的观察(ForceRefresh),迫使下一次观察真
// 重新采集而不是从台账原样复读;窗口耗尽时同样退休最后一笔——描述不了
// 效应后世界的 COMPLETE 不得再以新鲜身份端给空盘闸等消费方(纪律 5)。
func confirmPostEffectScan(ctx context.Context, src FreshScanSource, stale ScanInvalidator,
	first *CommittedScan, confirm func(*CommittedScan) bool) (*CommittedScan, bool, error) {
	scan := first
	for attempt := 1; ; attempt++ {
		if confirm(scan) {
			return scan, true, nil
		}
		stale.ForceRefresh()
		if attempt >= postEffectConfirmAttempts {
			return scan, false, nil
		}
		next, err := requireFreshScan(ctx, src)
		if err != nil {
			return nil, false, err
		}
		scan = next
	}
}

// DestroyPrecheck 是销毁预检的产出事实:空间/绑定/定位到的设备/判定/
// 身份判定(VERIFIED)/聚合成员集。销毁的破坏性效应(卸载后的物理擦除)
// 需要 helper 动作族支撑,不在本端口——预检是执行前的最后核对闸,效应
// 装配见任务报告。
type DestroyPrecheck struct {
	Space     Space
	Binding   Binding
	Device    ObservedDevice
	Judgement DeviceJudgement
	Identity  IdentityVerdict
	// Members 是实际承载绑定 FsUUID 的设备行(观察面证据,扫描序)。
	// 整盘身份闸由 Device 承担;分区锚定时 Device 是整盘而 Members 是
	// 分区,以便 helper 对同一个文件系统设备复验 UUID 并擦除。多设备
	// 文件系统(naslo-2bot)逐个成员结算;mdadm/LVM 的上层文件系统 UUID
	// 落在聚合设备本身,因此仍是单元素。
	Members []ObservedDevice
}

// DestroyPrechecker 编排销毁动词的安全核对:绑定强字段定位设备并 VERIFIED
// (身份决策表,与纳管同一张表)→ 外域引用显式问询 → 闸(DESTROY)。
type DestroyPrechecker struct {
	db      ControlDB
	scans   FreshScanSource
	refs    DeviceRefResolver
	foreign ForeignReferenceSource
}

// NewDestroyPrechecker 装配预检器。外域引用端口缺席 = 无法证明销毁范围,
// 构造期拒绝(纪律 7)。
func NewDestroyPrechecker(db ControlDB, scans FreshScanSource, refs DeviceRefResolver,
	foreign ForeignReferenceSource) (*DestroyPrechecker, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "storage: destroy prechecker requires the control db")
	}
	if scans == nil {
		return nil, errs.E(errs.CodeInternal, "storage: destroy prechecker requires a fresh scan source")
	}
	if refs == nil {
		return nil, errs.E(errs.CodeInternal, "storage: destroy prechecker requires a device ref resolver")
	}
	if foreign == nil {
		return nil, errs.E(errs.CodeInternal, "storage: destroy prechecker requires a foreign reference source; unseen domains are not empty domains")
	}
	return &DestroyPrechecker{db: db, scans: scans, refs: refs, foreign: foreign}, nil
}

// Precheck 对一个 Managed 空间运行销毁安全核对。返回非 nil 错误 = typed
// 拒绝(四拒腿;外域命中以 FOREIGN_REFERENCES 携带);nil = 闸放行,产出
// 携带后续破坏性效应所需的全部事实。
func (c *DestroyPrechecker) Precheck(ctx context.Context, spaceUID string) (DestroyPrecheck, error) {
	space, err := GetSpace(ctx, c.db, spaceUID)
	if err != nil {
		return DestroyPrecheck{}, err
	}
	binding, err := GetBinding(ctx, c.db, spaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return DestroyPrecheck{}, errs.E(CodeSpaceNotManaged,
				fmt.Sprintf("space %s carries no backend binding: nothing to destroy", spaceUID),
				"uid", spaceUID)
		}
		return DestroyPrecheck{}, err
	}
	if space.Management != ManagementManaged {
		return DestroyPrecheck{}, errs.E(CodeSpaceNotManaged,
			fmt.Sprintf("space %s is %s: destroying requires a managed space", spaceUID, space.Management),
			"uid", spaceUID, "management", space.Management)
	}
	scan, err := requireFreshScan(ctx, c.scans)
	if err != nil {
		return DestroyPrecheck{}, err
	}
	// 绑定强字段定位设备(身份决策表跑在观察全向量上;Matches[0] 即目标
	// 行)。证据集与全设备行一一对应(下标同序):身份判定的 Matches 索引
	// 输入证据切片(naslo-lgec),下方定位据此按下标取回匹配的那一行。
	// 行源是观察全向量(scanDeviceRows,分区行在内)——绑定文件系统可能
	// 坐在分区上,只喂顶层候选行对分区锚定的身份结构性失明(naslo-gf3e)。
	rows := scanDeviceRows(scan)
	evidences := make([]IdentityEvidence, 0, len(rows))
	for _, row := range rows {
		evidences = append(evidences, EvidenceFromObservedDevice(row))
	}
	var locations []LocationEvidence
	for _, m := range scan.Mounts {
		locations = append(locations, LocationEvidence{Device: m.Device, Path: m.MountPoint})
	}
	coverage := CoveragePartial
	if scan.Coverage == DeviceCoverageComplete {
		coverage = CoverageComplete
	}
	verdict := EvaluateIdentity(IdentityInput{
		Expected:     IdentityEvidence{FSUUID: binding.FsUUID, WWN: binding.WWN, Serial: binding.Serial},
		ExpectedPath: binding.Path,
		Evidences:    evidences,
		Locations:    locations,
		Coverage:     coverage,
	})
	out := DestroyPrecheck{Space: space, Binding: binding, Identity: verdict}
	switch verdict.Decision {
	case IdentityVerified:
		// 继续。
	case IdentityMissing:
		if verdict.Provisional {
			return DestroyPrecheck{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
				"the bound filesystem of space %s cannot be confirmed: %s", spaceUID, joinReasons(verdict.Reasons))
		}
		return DestroyPrecheck{}, gateRefuse(errs.CodeNotFound, ReasonGateDeviceAbsent,
			"the bound filesystem of space %s is absent from complete observation: %s",
			spaceUID, joinReasons(verdict.Reasons))
	default:
		return DestroyPrecheck{}, errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("space %s does not verify against a single device (%s): %s",
				spaceUID, verdict.Decision, joinReasons(verdict.Reasons)),
			"reason", ReasonGateIdentityFieldsChanged, "decision", string(verdict.Decision),
			"reasons", joinReasons(verdict.Reasons))
	}
	// 销毁目标带回顶层真实设备:匹配行可能是分区(分区锚定的绑定),沿
	// 父链上行到顶层候选——擦除/卸载的作用域是整盘,不只是分区。
	matched := rows[verdict.Matches[0]]
	device := topLevelAncestor(scan, matched)
	judged := JudgedDevice{Device: device}
	for _, j := range scan.Judged {
		if j.Device.MajorMinor == device.MajorMinor {
			judged = j
			break
		}
	}
	out.Device = device
	out.Judgement = judged.Judgement
	// 擦除成员集(观察面证据,扫描序):只收集实际承载绑定 fs uuid 的设备行。
	// 整盘仍是身份闸与系统盘/引用闭包的目标,但擦除必须落在 blkid 能以
	// binding.FsUUID 复证的同一节点上(naslo-lqcj,架构 §5.1)。因此分区锚定
	// 空间的 Device 是整盘、Members 是分区;mdadm/LVM 的上层文件系统身份
	// 仍落在聚合设备本身,既有单目标链保持不变。
	seen := map[string]bool{}
	for _, row := range rows {
		if row.UUID == "" || row.UUID != binding.FsUUID {
			continue
		}
		if seen[row.MajorMinor] {
			continue
		}
		seen[row.MajorMinor] = true
		out.Members = append(out.Members, row)
	}
	// 外域引用显式问询:存储域看不见的域由装配端口回答。
	foreign, err := c.foreign.ReferencesOnSpace(ctx, spaceUID)
	if err != nil {
		return DestroyPrecheck{}, fmt.Errorf("storage: foreign references for %s: %w", spaceUID, err)
	}
	refs, err := loadDeviceReferences(ctx, c.db, c.refs, spaceUID)
	if err != nil {
		return DestroyPrecheck{}, err
	}
	refs.Foreign = foreign
	// 闸(DESTROY):身份重核、系统盘、引用(豁免本空间自己的行)。
	if _, err := CheckDestructiveTargetVerdict(GateInput{
		Verb: GateDestroy,
		Expected: DeviceExpectation{
			MajorMinor: device.MajorMinor,
			FSUUID:     binding.FsUUID, WWN: binding.WWN, Serial: binding.Serial,
			SizeBytes: device.SizeBytes, Path: binding.Path,
		},
		Scan:       scan,
		References: refs,
	}); err != nil {
		return DestroyPrecheck{}, err
	}
	return out, nil
}
