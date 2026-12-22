package hw

// 观察类型与一次完整主机扫描。旧仓的文件系统观察（observer.go）与设备图
// 观察（devicegraph.go）在这里合并为一副面孔（architecture.md §4.2：主机
// 硬件和挂载信息共享一次采集结果，避免随资源数量重复执行完整扫描）：
// lsblk 拓扑、mountinfo 挂载表、statfs 容量与 sysfs 退化信号一次采齐。
//
// Coverage 语义（三态如实报告，部分事实不假装完整）：
//
//   - 两个主源（mountinfo 挂载表、lsblk 拓扑）任一成功即至少 PARTIAL——
//     可读子集保留，缺哪项在 SourceErrs 里可查；
//   - 两个主源都失败 → FAILED：不是"什么都没有"，而是"无可判定集合"，
//     消费方按 Unknown 处理；
//   - 辅助源（statfs、ext4 errors_count）失败只降级到 PARTIAL；
//   - 退化信号（ioerr_cnt）是轴自己的证据：读失败记入 DegradationErrs，
//     不影响 Coverage（旧仓 devicegraph 的 installation 先例）。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"fmt"
	"path/filepath"
	"strings"
	"syscall"
	"time"
)

// Coverage 是一次观察的覆盖三态。PARTIAL 保留可读子集并逐源列出失败；
// FAILED 不是空集：消费方把它当"无可判定"（Unknown），不是"不存在"。
// kernelPseudoFSTypes 闭集只收 ramfs(naslo-94jk)——VM 实证(tests/vm
// disk-init-vertical 20261022 run11/12)唯一对非 root 恒 EACCES 的伪 fs
// 形态(systemd getty 凭据挂载);tmpfs 与其余伪 fs 的 statfs 对非 root
// 可用,其容量事实被可用性折叠消费(真实宿主竖切
// TestSpaceAvailabilityChainVerticalOnRealHost 的 tmpfs 夹具即证),扩集
// 须配实机 EACCES 证据,失败可见是安全方向。
var kernelPseudoFSTypes = map[string]bool{
	"ramfs": true,
}

// systemdCredentialMountPrefix 是 systemd 每服务凭据挂载的路径前缀
// (/run/credentials/<unit>.service)。这一类挂载的 fstype 随内核/systemd
// 代际漂移(取证过的形态:0700 root-only ramfs、现行 Debian 13/systemd
// 257 的 mode=700 tmpfs),路径类才是稳定分类器。
const systemdCredentialMountPrefix = "/run/credentials/"

// systemdCredentialMount 报告一条挂载是否是 systemd 服务凭据挂载
// (naslo-wijl)。这一类挂载:(1) 永不承载 NAS 存储空间——≤1MB 内核
// tmpfs/ramfs,容量/inode 事实对存储域无输入意义;(2) 在服务挂载名空里
// 对 statfs 结构性不可达——systemd 把 /run/credentials 本体盖成 mode
// 000 的不可达 tmpfs,盖后入栈的凭据挂载虽在 mountinfo 可见,遍历其
// 路径恒 EACCES。豁免语义与 kernelPseudoFSTypes 同:不尝试、不记源
// 错误、不降 Coverage。
func systemdCredentialMount(m *Mount) bool {
	return strings.HasPrefix(m.MountPoint, systemdCredentialMountPrefix)
}

type Coverage string

const (
	CoverageFull    Coverage = "FULL"
	CoveragePartial Coverage = "PARTIAL"
	CoverageFailed  Coverage = "FAILED"
)

// SourceError 记录一个失败的观察源与其错误文本（缺哪项可查的载体）。
type SourceError struct {
	Source string `json:"source"`
	Err    string `json:"err"`
}

// SourceErrs 里的源名。ioerrors 按 mount point 记为 "ioerrors:<mp>"，statfs 同理。
const (
	SourceMountinfo = "mountinfo"
	SourceStatfs    = "statfs"
	SourceLSBLK     = "lsblk"
	SourceIOErrors  = "ioerrors"
)

// Space 是一个已挂载文件系统的 statfs(2) 容量/inode 事实。BytesFree 计入
// 保留块（f_bfree）；BytesAvail 是写入者实际可用的数字（f_bavail，服务
// 实际可用）。Inode 无保留池：InodesFree（f_ffree）即可用值。Space 缺席
// （源失败）是 Unknown——不填零、不推断健康。
type Space struct {
	BytesTotal  int64 `json:"bytesTotal"`
	BytesFree   int64 `json:"bytesFree"`
	BytesAvail  int64 `json:"bytesAvail"`
	InodesTotal int64 `json:"inodesTotal"`
	InodesFree  int64 `json:"inodesFree"`
}

// Mount 是 /proc/self/mountinfo 里的一次挂载。
type Mount struct {
	// MountID / ParentID 是 mountinfo 的 id，辅助信息（per-boot 值，
	// 从不是身份）。
	MountID  int `json:"mountId"`
	ParentID int `json:"parentId"`
	// Device 是后备设备的 major:minor（mountinfo 原文，十进制展开形）。
	Device string `json:"device"`
	// RootInFS 是该挂载在文件系统内的根——viewRootIdentity 的观察对应物。
	RootInFS string `json:"rootInFs"`
	// MountPoint 是当前路径；是解析结果，从不是身份。
	MountPoint string `json:"mountPoint"`
	Fstype     string `json:"fstype"`
	// Source 是超块段源路径(mountinfo "-" 段的 source 原文):挂载时传给
	// 内核的设备引用。多设备文件系统的挂载行设备号字段是匿名 0:x,成员盘
	// 只经由本字段可观察——匿名行的成员归属消费它(observe 的归属趟),
	// 消费方不得把它当身份(它只是观察到的引用词形)。
	Source   string `json:"source,omitempty"`
	ReadOnly bool   `json:"readOnly,omitempty"`
	// BindLike 标记可选字段含 shared:N / master:N 的挂载（bind/peer 关系）。
	BindLike bool `json:"bindLike,omitempty"`
	// FsidHint 是 statfs f_fsid——仅辅助观察，从不是强匹配字段。
	FsidHint string `json:"fsidHint,omitempty"`
	// Space 是该挂载点的 statfs 容量/inode 事实；nil 表示 statfs 源对该
	// 挂载失败（事实 Unknown——不填零，不推断健康）。
	Space *Space `json:"space,omitempty"`
	// IOErrors 是文件系统自挂载以来观察到的错误计数（当前是 ext4 驱动的
	// errors_count sysfs 属性）；nil 表示源不可用或对该文件系统不适用
	// （Unknown——不填零）。正数是确证的 I/O 错误事实。
	IOErrors *int64 `json:"ioErrors,omitempty"`
}

// Filesystem 是在一个设备上发现的文件系统实例。
type Filesystem struct {
	// UUID 是后端原生身份（ext4/XFS…）。空意味着强字段不可用。
	UUID string `json:"uuid"`
	// Fstype 是内核报告的文件系统类型（辅助记录）。
	Fstype string `json:"fstype"`
	Label  string `json:"label,omitempty"`
	// Device 是后备设备的 major:minor。同一设备上的两个文件系统条目是
	// 同一真实对象；不同设备上则相互独立，无论标识符多么一致。
	Device string `json:"device"`
}

// DeviceNode 是块拓扑的一个节点：boot 期内核身份（major:minor）、解析出的
// 物理父设备（major:minor）、lsblk 类型与节点自身携带的签名（fstype/UUID/
// label，常为空——空是事实，不是失败）。IOErrCount 是只读退化信号——
// 设备自身的 I/O 错误计数（sysfs ioerr_cnt）；nil 表示计数缺席或不可读
// （Unknown——不填零，不推断健康）。
type DeviceNode struct {
	Name             string `json:"name"`
	MajorMinor       string `json:"majorMinor"`
	ParentMajorMinor string `json:"parentMajorMinor,omitempty"`
	Type             string `json:"type"`
	SizeBytes        int64  `json:"sizeBytes,omitempty"`
	ReadOnly         bool   `json:"readOnly,omitempty"`
	Fstype           string `json:"fstype,omitempty"`
	UUID             string `json:"uuid,omitempty"`
	Label            string `json:"label,omitempty"`
	// WWN / Serial 是 lsblk 冻结向量携带的硬件强身份字段（naslo-ulf）：
	// 非空是逐字硬件数据，空是合法缺席（lsblk 对无该 ID 的设备输出 null，
	// 解码即零值）——不猜测、不从名字反推。消费侧（storage 判定）据此
	// 逐设备把身份证据从 boot 期 maj:min 升级为硬件事实。
	WWN    string `json:"wwn,omitempty"`
	Serial string `json:"serial,omitempty"`
	// Transport 是 sysfs 落位翻译出的传输层证据词（sata/sas/nvme/
	// nvme-fabric/virtio/usb/iscsi/mmc；none=虚拟块设备无底层设备条目；
	// unknown=有设备条目但不可分类）。它只是硬件事实——设备分类与准入
	// 路由语义在领域层（2026-10-21 设备分类裁决）。
	Transport  string `json:"transport,omitempty"`
	IOErrCount *int64 `json:"ioErrCount,omitempty"`
}

// Observation 是一次完整的主机硬件观察。它是上层（领域判定、容量水位、
// observe 缓存）的事实依据；本包不做任何裁决。
type Observation struct {
	ID          string        `json:"id"`
	StartedAt   time.Time     `json:"startedAt"`
	CompletedAt time.Time     `json:"completedAt"`
	Coverage    Coverage      `json:"coverage"`
	SourceErrs  []SourceError `json:"sourceErrs,omitempty"`
	// DegradationErrs 记录失败的退化信号探测（ioerr_cnt 存在但读不了/
	// 解不了）。这是轴自己的证据，不降低 Coverage。
	DegradationErrs []string     `json:"degradationErrs,omitempty"`
	Nodes           []DeviceNode `json:"nodes,omitempty"`
	Filesystems     []Filesystem `json:"filesystems,omitempty"`
	Mounts          []Mount      `json:"mounts,omitempty"`
}

// ValidityWindow 是观察有效窗口（5s 单次扫描 / 10s 新鲜度缺省的实现侧
// 预算）：超过该窗口的观察不得再作为决策依据，应重新观察。
const ValidityWindow = 10 * time.Second

// Fresh 报告观察在 now 时刻是否可用：Coverage 非 FAILED 且 CompletedAt
// 落在有效窗口内。now 由调用方注入（time.Now() 自带单调读数，墙钟回拨
// 不能延长有效期）；跨进程来的、未序列化单调读数的时间戳一律 fail closed。
func (o *Observation) Fresh(now time.Time) bool {
	if o == nil || o.Coverage == CoverageFailed {
		return false
	}
	if o.CompletedAt.IsZero() {
		return false
	}
	elapsed := now.Sub(o.CompletedAt)
	// 单调减法非负；为负说明时间戳丢了单调读数或时钟回拨——fail closed。
	if elapsed < 0 || elapsed > ValidityWindow {
		return false
	}
	return true
}

// IdentitySourcesComplete 报告身份相关源（mountinfo + lsblk 拓扑）是否全部
// 成功。statfs/ioerrors 属辅助：它们的退化不单独动摇对象身份，而拓扑扫描
// 不完整时永远无法证明候选唯一。五级判定（上层）以此为先决条件。
func (o *Observation) IdentitySourcesComplete() bool {
	if o == nil || o.Coverage == CoverageFailed {
		return false
	}
	for _, se := range o.SourceErrs {
		if se.Source == SourceMountinfo || se.Source == SourceLSBLK {
			return false
		}
	}
	return true
}

// Real 是真实主机观察器。零值不可用（Runner 会回落到 ExecRunner，其余
// seam 缺省读真实 /proc、/sys）。
type Real struct {
	// Runner 执行固定参数向量（当前只有冻结的 lsblk 向量）；测试注入。
	// nil 时使用 ExecRunner。
	Runner CommandRunner
	// Now 注入观察时间（StartedAt/CompletedAt）；nil 时回落 time.Now。
	// 时间概念由调用方注入，观察结果不自带硬编码时钟。
	Now func() time.Time
	// NewID 生成观察 ID；nil 时回落 crypto/rand。
	NewID func() (string, error)
	// ReadProcNet 是 /proc/net 观察 seam（测试注入）；nil 时读真实 procfs。
	ReadProcNet func(name string) ([]byte, error)
}

// Observe 执行一次完整扫描：mountinfo → 每挂载 statfs 与 ext4 错误计数 →
// 一次冻结向量 lsblk → 每磁盘 ioerr_cnt。观察源失败记录为事实并如实降级
// Coverage（部分现实按部分现实报告，从不假装成空图或完整图）；只有 ID
// 生成失败才以 error 返回。
func (r *Real) Observe(ctx context.Context) (*Observation, error) {
	now := r.Now
	if now == nil {
		now = time.Now
	}
	newID := r.NewID
	if newID == nil {
		newID = randomID
	}
	id, err := newID()
	if err != nil {
		return nil, fmt.Errorf("hw: observation id: %w", err)
	}
	obs := &Observation{ID: id, StartedAt: now()}

	// (1) 挂载表：主源之一。挂载失败后继续 lsblk—— salvage 拓扑子集，
	// 两主源都失败才 FAILED。
	mounts, mountErr := readMountinfoFn()
	if mountErr != nil {
		obs.SourceErrs = append(obs.SourceErrs, SourceError{
			Source: SourceMountinfo, Err: mountErr.Error()})
	} else {
		obs.Mounts = mounts
		obs.Coverage = CoverageFull
	}

	// (2) 每挂载点的 statfs 容量与 ext4 错误计数：辅助源，单个挂载点失败
	// 逐源记录，不致命。两类挂载整条跳过——不尝试、不记源错误、不降
	// Coverage:
	//
	//   - kernelPseudoFSTypes 闭集(naslo-94jk):永不承载 NAS 存储空间的
	//     内核伪 fs,其容量事实对存储域无输入意义。原取证是 systemd getty
	//     的 /run/credentials/* 凭据挂载(0700 root-only ramfs,非 root 的
	//     nasd 恒 EACCES)——单点失败即 Coverage=PARTIAL,破坏性动词(要求
	//     COMPLETE 观察)全灭。
	//   - /run/credentials/ 前缀的 systemd 服务凭据挂载(naslo-wijl):
	//     同一挂载类在现行 Debian 13(systemd 257)内核上以 tmpfs 形态
	//     呈现,fstype 不再是稳定分类器;且 systemd 在服务挂载名空里把
	//     /run/credentials 本体盖成 mode 000 的不可达 tmpfs
	//     (/systemd/inaccessible/dir,unit 的 InaccessiblePaths 为空也
	//     照样盖——systemd 自动行为),凭据挂载若在盖后入栈则对服务可见
	//     而对 statfs 恒 EACCES。VM 实机取证(naslo-wijl 复跑轮):扫描
	//     sourceErrs=[statfs:/run/credentials/getty@tty1.service:
	//     permission denied, ...],coverage=PARTIAL,fresh=false,销毁腿
	//     409 OBSERVATION_STALE 全灭;同源旧节点(凭据为 ramfs)被 94jk
	//     闭集豁免故时绿时红——凭据挂载是否对服务可见取决于服务起停
	//     与传播时序,这正是缺陷的间歇面(约 3/7)。按路径类豁免(不按
	//     fstype):tmpfs 的容量事实仍被可用性折叠消费(收窄实证见
	//     TestSpaceAvailabilityChainVerticalOnRealHost),凭据挂载的
	//     ≤1MB 内核 tmpfs 容量对存储域同样无输入意义。
	//
	// 闭集/路径类外 fstype 照常 statfs,失败行为不变:仍降 PARTIAL(失败
	// 可见的安全方向,静默扩集才是危险方向)。ioErrorsMount 只覆盖 ext4,
	// 凭据挂载从不是 ext4,随本跳过零漂移。
	if mountErr == nil {
		for i := range obs.Mounts {
			m := &obs.Mounts[i]
			if kernelPseudoFSTypes[m.Fstype] || systemdCredentialMount(m) {
				continue
			}
			if err := r.statfsMount(m); err != nil {
				obs.Coverage = CoveragePartial
				obs.SourceErrs = append(obs.SourceErrs, SourceError{
					Source: SourceStatfs + ":" + m.MountPoint, Err: err.Error()})
			}
			if err := r.ioErrorsMount(m); err != nil {
				obs.Coverage = CoveragePartial
				obs.SourceErrs = append(obs.SourceErrs, SourceError{
					Source: SourceIOErrors + ":" + m.MountPoint, Err: err.Error()})
			}
		}
	}

	// (3) 块拓扑与文件系统身份：一次冻结 lsblk。
	lsblkErr := r.observeLSBLK(ctx, obs)

	// (3.5) 匿名挂载行的成员归属(naslo-2bot):多设备文件系统(btrfs)的
	// 挂载行设备号字段是匿名 0:x,成员盘只出现在超块段源路径上——设备号
	// 字段原样投影时,该挂载不归属任何真实设备,身份判定的位置锚、候选
	// 判定的占用证据、向导的 Mounted 标记全部读成「没挂」。归属趟把匿名
	// 行按源路径的 st_rdev 解析到真实设备;源设备是多设备文件系统成员
	// (fstype+uuid 与拓扑中其他设备共载)时,行按成员集展开——一个逻辑
	// 文件系统跨多少块盘,挂载占用就归属多少块盘(与身份判定的多设备
	// 成员合并同一事实形状,上层消费零特判)。前置条件:mountinfo 与
	// lsblk 两主源都成功(attributeAnonMounts 的文档纪律)——lsblk 失败
	// 时拓扑表为空,「成员集展开」退化为无交叉核对的单一 st_rdev 归属,
	// 把「归属证明不了」悄悄降级为「单设备归属」;守卫缺席时匿名行保持
	// 0:x 原样,证据缺席交消费方按 Coverage=PARTIAL fail-closed。
	if lsblkErr == nil {
		attributeAnonMounts(obs)
	}

	// (4) Coverage 折叠：两主源都失败 → FAILED（无可判定集合）；任一主源
	// 失败 → PARTIAL（另一主源的子集保留）；辅助源失败 → PARTIAL。
	if mountErr != nil && lsblkErr != nil {
		obs.Coverage = CoverageFailed
	} else if mountErr != nil || lsblkErr != nil {
		obs.Coverage = CoveragePartial
	}

	// (5) 每磁盘退化信号（OBSERVE_ONLY：只读 sysfs 计数，绝不触发 SMART
	// 自检或任何写）。轴自己的证据，不影响 Coverage。
	probeDegradationSignals(obs, obs.Nodes)

	// (5.5) 每磁盘传输层证据词（OBSERVE_ONLY 只读 sysfs 落位；分类语义
	// 在领域层）。轴自己的证据，不影响 Coverage。
	probeTransports(obs, obs.Nodes)

	obs.CompletedAt = now()
	return obs, nil
}

// observeLSBLK 运行冻结向量并填充拓扑投影；返回非 nil 表示该主源失败
// （已记入 SourceErrs）。
func (r *Real) observeLSBLK(ctx context.Context, obs *Observation) error {
	runner := r.Runner
	if runner == nil {
		runner = ExecRunner{}
	}
	stdout, err := runner.Run(ctx, frozenLSBLK)
	if err != nil {
		e := fmt.Errorf("run lsblk: %w", err)
		obs.SourceErrs = append(obs.SourceErrs, SourceError{Source: SourceLSBLK, Err: e.Error()})
		return e
	}
	topo, perr := parseLSBLK(stdout)
	if perr != nil {
		obs.SourceErrs = append(obs.SourceErrs, SourceError{Source: SourceLSBLK, Err: perr.Error()})
		return perr
	}
	obs.Nodes = topo.Nodes
	obs.Filesystems = topo.Filesystems
	return nil
}

// attributeAnonMounts 是匿名挂载行的成员归属趟(naslo-2bot,Observe 步骤
// 3.5;mountinfo 与 lsblk 两主源都成功后运行)。逐行裁决:
//
//   - 设备号字段非匿名(真实 major:minor,常规单设备挂载)→ 原样保留;
//   - 匿名 0:x 且源路径缺席/非绝对(伪文件系统 proc/tmpfs/overlay 的
//     source 词形)→ 原样保留(无设备事实可归属,不猜);
//   - 匿名 0:x 且源路径可 stat → 按目标节点 st_rdev 解析设备号;源设备
//     在拓扑中携带 fstype+uuid 且与拓扑中其他设备共载同一 (fstype,uuid)
//     时,行按该聚合的成员集展开(每成员一行,行内容逐字复制——同一
//     挂载、同一 statfs 事实,只是后备设备集的如实展开);解析不出聚合
//     (源设备不在拓扑/无身份)→ 单行归属到解析出的设备号(归属失败的
//     行保持原样,证据缺席由消费方 fail closed,不在逐行放宽)。
//
// st_rdev 解码与 deviceNumber 同一 huge dev_t 规则;归属只改写行的
// Device 字段,从不发明新挂载。
func attributeAnonMounts(obs *Observation) {
	if obs == nil || len(obs.Mounts) == 0 {
		return
	}
	// (fstype,uuid) → 成员 major:minor 集(拓扑序,确定性)。uuid/fstype
	// 缺席的节点不参与聚合:身份证明不了的配对不合并(与身份判定同一
	// fail-closed 尺度)。
	type fsKey struct{ fstype, uuid string }
	membersOf := make(map[fsKey][]string)
	nodeByMM := make(map[string]DeviceNode, len(obs.Nodes))
	for _, n := range obs.Nodes {
		if n.MajorMinor == "" {
			continue
		}
		nodeByMM[n.MajorMinor] = n
		if n.UUID != "" && n.Fstype != "" {
			key := fsKey{n.Fstype, n.UUID}
			membersOf[key] = append(membersOf[key], n.MajorMinor)
		}
	}
	out := make([]Mount, 0, len(obs.Mounts))
	for _, m := range obs.Mounts {
		devs := []string{m.Device}
		if strings.HasPrefix(m.Device, "0:") && filepath.IsAbs(m.Source) {
			if st, err := statSourceFn(m.Source); err == nil {
				if sys, ok := st.Sys().(*syscall.Stat_t); ok {
					mm := deviceNumber(uint64(sys.Rdev))
					devs = []string{mm}
					if src, ok := nodeByMM[mm]; ok && src.UUID != "" && src.Fstype != "" {
						if members := membersOf[fsKey{src.Fstype, src.UUID}]; len(members) > 0 {
							devs = members
						}
					}
				}
			}
		}
		for _, d := range devs {
			row := m
			row.Device = d
			out = append(out, row)
		}
	}
	obs.Mounts = out
}

func randomID() (string, error) {
	b := make([]byte, 16)
	if _, err := rand.Read(b); err != nil {
		return "", fmt.Errorf("crypto/rand: %w", err)
	}
	return "hw-" + hex.EncodeToString(b), nil
}
