// 设备级观察向量与其消费侧端口(可复用清单 #8 的投影结构;旧仓
// internal/domains/storage/devicegraph.go 的判定向形状)。
//
// 边界纪律(architecture.md §2):本包只声明设备候选判定(devicecandidate.go)
// 与扫描协调器(devicesweep.go)消费的事实——一台主机扫描的投影,仅此而已;
// 更富的平台细节留在 internal/platform/hw,由装配层把具体观察类型转换到
// 这副面孔之后注入。domain 不 import internal/platform/hw(archtest (a)/(d)
// 的反向锁:平台也不得 import 领域)。
//
// Coverage 语义是领域自己的词汇,不是 hw.Coverage 的复制品:ELIGIBLE 要求
// 的 COMPLETE 是"声明范围及安全排除所必需的父链、用途、签名关系均已覆盖"
// (architecture.md §4.1 发现是只读建议;导入按"选择候选 → 确认真实身份和
// 范围"进行),与身份扫描的源完整性是两个陈述。装配层负责换算(如
// hw.Observation.IdentitySourcesComplete 作为先决条件),判定只认 COMPLETE。
package storage

import (
	"context"
	"time"
)

// DeviceCoverage 是设备扫描的覆盖三态。PARTIAL 与 FAILED 从不是空集证明:
// 判定为 ELIGIBLE 需要 COMPLETE,没有例外(devicecandidate.go 的 SD-02 纪律)。
type DeviceCoverage string

const (
	// DeviceCoverageComplete:声明范围与安全排除所需的全部事实(父链、
	// 当前用途、签名)均已覆盖。只有 COMPLETE 可能产出 ELIGIBLE 候选。
	DeviceCoverageComplete DeviceCoverage = "COMPLETE"
	// DeviceCoveragePartial:设备集合存在但仍有覆盖缺口(某个源失败)——
	// 已观察到的正向排除仍是有效事实,缺席无法再证明。
	DeviceCoveragePartial DeviceCoverage = "PARTIAL"
	// DeviceCoverageFailed:无可判定集合(拓扑源本身失败,或扫描超时被
	// 逻辑放弃)。台账照记失败——较新的失败让较旧的 COMPLETE 不再作为
	// 最新事实浮现。
	DeviceCoverageFailed DeviceCoverage = "FAILED"
)

// ObservedDevice 是观察图中的一个块设备节点:boot 期内核身份(major:minor,
// 在一次内核启动内稳定——恰是 scanID/boot 绑定的作用域)、物理父设备
// (major:minor)、lsblk 类型与节点自身携带的签名。Name 是内核设备名——
// 别名,从不是身份。WWN/Serial 是稳定的硬件身份字段位(可复用清单 #8 的
// 注记):观察源尚未提供时保持零值,判定按 boot 期 maj:min 如实声明身份
// 证据(ReasonIdentityBootScopedMajMin)。
type ObservedDevice struct {
	MajorMinor       string `json:"majorMinor"`
	Name             string `json:"name"`
	ParentMajorMinor string `json:"parentMajorMinor,omitempty"`
	DeviceType       string `json:"deviceType"`
	SizeBytes        int64  `json:"sizeBytes"`
	ReadOnly         bool   `json:"readOnly,omitempty"`
	// Transport 是观察器翻译出的 sysfs 传输层证据词(硬件事实:sata/sas/
	// nvme/nvme-fabric/virtio/usb/iscsi/mmc;none=无底层设备条目的虚拟块
	// 设备;unknown=有设备条目但不可分类;空=观察向量未携带)。
	Transport string `json:"transport,omitempty"`
	// DeviceClass 是设备分类呈现词(standard/advanced/unknown;
	// deviceclass.go 同表冻结):standard=常规本机盘(SATA/SAS/NVMe/virtio/
	// mmc,裁决第3条);advanced=高级准入类(usb 等非标准 transport,裁决
	// 第4条);unknown=证据不可分类(按高级准入路由,裁决第5条)。它不
	// 构成破坏性拒绝条件,与判定分开报告——分类 UNKNOWN 不是安全 UNKNOWN
	// (裁决第11条)。
	DeviceClass string `json:"deviceClass,omitempty"`
	// SharedAccess 报告传输层证据表明设备可能被多个主机访问(iscsi/
	// nvme-fabric):准入要求管理员归属确认,且系统不声称已排除其他主机
	// 的并发写(裁决第8条)。
	SharedAccess bool   `json:"sharedAccess,omitempty"`
	Fstype       string `json:"fstype,omitempty"`
	UUID         string `json:"uuid,omitempty"`
	Label        string `json:"label,omitempty"`
	// WWN / Serial 是字段位而非承诺:lsblk 冻结向量自 naslo-ulf 起携带
	// WWN,SERIAL 列,设备无该 ID 时(lsblk 输出 null)保持零值。非零时
	// 判定把该设备(eligible)的身份证据升级为硬件事实
	// (IDENTITY_WWN_SERIAL),逐设备、不全局;零值永不升级。
	WWN    string `json:"wwn,omitempty"`
	Serial string `json:"serial,omitempty"`
	// IOErrCount 是磁盘自身的 I/O 错误计数(只读退化信号):nil 表示计数
	// 缺席或不可读——Unknown,不是零,更不是健康。仅观察:本域没有任何
	// 动作消费它作为写触发。
	IOErrCount *int64 `json:"ioErrCount,omitempty"`
}

// ObservedDeviceMount 是一次挂载的当前用途事实:后备设备(major:minor)与
// 挂载点。这是"已挂载"排除证据的本体——每次扫描逐挂载记录,从不从上一次
// 扫描重构。
type ObservedDeviceMount struct {
	Device     string `json:"device"`
	MountPoint string `json:"mountPoint"`
	Fstype     string `json:"fstype,omitempty"`
	ReadOnly   bool   `json:"readOnly,omitempty"`
	// Space 是该挂载的 statfs 双轴投影(capacity.go ObservedMountSpace;
	// 装配层从 hw.Mount.Space/IOErrors 映射,一次采集两用):空间可用性
	// 折叠(naslo-6jw)的判定输入。nil 表示 statfs 通道对该挂载缺席(源
	// 失败或未采集)——Unknown,不填零;挂载在册而双轴缺席时折叠按缺席
	// 降 Unknown,两个事实互不冒充。
	Space *ObservedMountSpace `json:"space,omitempty"`
}

// DeviceObservation 是一次有界设备图扫描的领域投影:候选判定所消费的
// 全部事实,再无其他。扫描按契约只读(发现不自动改配置、不挂载、不写盘,
// architecture.md §4.1)——本投影中没有任何字段由挂载/导入/写动作产生。
type DeviceObservation struct {
	// ScanID 是本次有界逻辑扫描的标识(台账的证据句柄;由可信的进程内
	// 观察者生成,随 boot 世代一起进入台账)。
	ScanID string `json:"scanId"`
	// Coverage 是扫描自己的覆盖三态(DeviceCoverage)。
	Coverage DeviceCoverage `json:"coverage"`
	// StartedAt / CollectedAt 锚定本次采集窗口。新鲜度从 CollectedAt
	// (实际采集时间)起算——从不在落账、读取或投影时续期。
	StartedAt   time.Time `json:"startedAt"`
	CollectedAt time.Time `json:"collectedAt"`
	// SourceErrs 记录 PARTIAL/FAILED 背后的失败源("源名: 细节"文本)——
	// 是缺口清单,不是空集。
	SourceErrs []string `json:"sourceErrs,omitempty"`
	// Devices 是观察到的设备集合:拓扑的每个节点——磁盘与非盘 holder 一并
	// 在内(判定需要 holder 节点来排除其成员盘)。
	Devices []ObservedDevice `json:"devices,omitempty"`
	// Mounts 是本次扫描的当前用途证据(ObservedDeviceMount)。
	Mounts []ObservedDeviceMount `json:"mounts,omitempty"`
	// ControlPlaneDevices 列出承载控制面自身存储(控制 DB、收据、凭据库)
	// 的 major:minor,由装配层从实例数据目录解析后供给。空意味着装配层
	// 未供给受保护路径——该排除因此有覆盖缺口,扫描不得判 COMPLETE
	// (fail closed:未解析的控制面设备永远不能读成"无系统盘")。
	ControlPlaneDevices []string `json:"controlPlaneDevices,omitempty"`
}

// DeviceGraphObserver 是设备级观察的消费侧端口(平台注入)。实现必须可
// 顺序使用;扫描是慢速特权读路径,在协调器施加的 Timeout 预算内运行——
// 从不无界。
type DeviceGraphObserver interface {
	ObserveDeviceGraph(ctx context.Context) (*DeviceObservation, error)
}
