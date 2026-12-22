package helper

// mount/umount/mountpoint 动作族：v1 开放的第一族系统动作。mount.remove
// 的工具是 umount(8) 的绝对路径（启动期解析，绝不走 PATH）；mount.add
// 同理 spawn mount(8)；mountpoint.ensure 是进程内直做动作（锚定父目录
// fd 的受控目录/属主建立）。payload 是封闭字段集，选项与文件系统类型走
// 封闭词表（属性只允许白名单值——closed vocabulary，privilege.md §1）；
// 目标经 mount 目标探针门（遮蔽即拒绝）与管理根围栏（-mount-root）。
// 两动作都有效应后读回腿（写后必观察）：mount.add 门期锚定目标身份
// （no-follow 走链钉 (dev,ino)），效应执行前经同姿势重验（身份漂移
// typed 拒绝零 spawn——「门→效应」竞窗收口到「重验→fork/exec」的内联
// 残余窗，naslo-yp2s 最小收口），效应后按 mountinfo 词形 + 身份重走
// 双重核对，一切可观察分歧（词形缺席、链路符号链接、解析落点与记录
// 不符）折 UNCERTAIN（naslo-yp2s）；mount.remove 效应后按 mountinfo
// 核对目标词形确已缺席（naslo-2h61k）。竞窗的根治（fd 锚定 +
// /proc/self/fd 挂载点实参）需 spawn 面 fd 继承与 VM 实机验证，见票面。

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"
	"time"
)

// 动作名（wire-stable）。
const (
	ActionMount            = "mount.add"
	ActionUmount           = "mount.remove"
	ActionMountpointEnsure = "mountpoint.ensure"
)

// mountOptionVocabulary 是 mount 选项的封闭词表：只允许裸旗标，不允许
// key=value 与任何词表外成员。扩表是代码变更，不是运行时输入。
var mountOptionVocabulary = []string{
	"ro", "rw", "sync", "dirsync", "nosuid", "nodev", "noexec",
	"noatime", "nodiratime", "relatime", "strictatime",
}

// mountFSTypeVocabulary 是文件系统类型封闭词表；空串 = 交给 mount(8)
// 自行探测。
var mountFSTypeVocabulary = []string{
	"", "ext4", "xfs", "btrfs", "vfat", "exfat", "ntfs3",
}

// mountFamilyTimeout 是本族声明的子进程预算；超时由 runner 杀整组并按
// FAILED 上报（观察到的杀，不是 UNCERTAIN）。
const mountFamilyTimeout = 2 * time.Minute

// ReasonPostMountUnproven 是 mount.add 写后读回不认账的 reason token
// （Details["reason"]，封闭词表）：mount(8) 退出 0 而读回的可观察证据
// 与「挂载落在门期那个目标」不符（mountinfo 词形缺席、目标链路出现
// 符号链接、解析落点与表记录矛盾）——效应已发生而证据拿不到（或挂载
// 落在了换靶位置），结果不明，调用方先观察（naslo-yp2s）。
const ReasonPostMountUnproven = "POST_MOUNT_UNPROVEN"

// ReasonPostUmountUnproven 是 mount.remove 写后读回不认账的 reason
// token（Details["reason"]，封闭词表）：umount(8) 退出 0 而 mountinfo
// 仍显示目标为活动挂载点，或表读不到——效应已发生而证据与之冲突/拿不
// 到，结果不明，调用方先观察（naslo-2h61k）。
const ReasonPostUmountUnproven = "POST_UMOUNT_UNPROVEN"

// MountPayload 是 mount.add 的 typed payload。
type MountPayload struct {
	// Source 是绝对路径设备/目录引用；设备引用用 /dev/disk/by-id/
	//（sdX 跨重启位移）由调用方（领域）负责，helper 只做词形门。
	Source string `json:"source"`
	// Target 是绝对路径挂载目标。
	Target string `json:"target"`
	// FSType 在封闭词表内（空 = 自动探测）。
	FSType string `json:"fsType,omitempty"`
	// Options 是封闭词表内的裸旗标。
	Options []string `json:"options,omitempty"`
}

// UmountPayload 是 mount.remove 的 typed payload。
type UmountPayload struct {
	Target string `json:"target"`
}

// MountpointPayload 是 mountpoint.ensure 的 typed payload：挂载点叶子目录
// 与服务用户属主的建立请求。UID/GID 是数字 id（Core 侧装配从运行身份取，
// 跨进程不传名字——helper 只认数字）；Target 必须严格位于管理挂载根内。
type MountpointPayload struct {
	Target string `json:"target"`
	UID    int    `json:"uid"`
	GID    int    `json:"gid"`
}

// MountpointResult 是 mountpoint.ensure 的收据：写后必观察的读回事实
// （属主/位形从锚定 fd 重新读出），Created 报告本呼叫是否实际创建了目录。
type MountpointResult struct {
	Target  string `json:"target"`
	UID     int    `json:"uid"`
	GID     int    `json:"gid"`
	Mode    uint32 `json:"mode"`
	Created bool   `json:"created"`
}

// validate 是 MountpointPayload 的词形/词形校验（注册期机器校验的声明
// 即契约）：目标绝对路径词形；属主 id 必须非负（负 id 是协议形状错误）。
func (p *MountpointPayload) validate() error {
	if err := validateMountPath(p.Target, "target"); err != nil {
		return err
	}
	if p.UID < 0 || p.GID < 0 {
		return schemaRefuse("mountpoint owner must be non-negative numeric ids (got uid=%d gid=%d)", p.UID, p.GID)
	}
	return nil
}

// gateMountpointTarget 是 mountpoint.ensure 的 pre-effect 门：目标必须
// 严格位于至少一个管理挂载根之内（与 mount.remove 围栏同一部署事实——
// 启动期 -mount-root 白名单）。等于根本身或根外路径一律拒绝：根目录是
// 部署的自足层（install.sh 预建并赋服务用户属主），本动作只建
// <root>/<name> 叶子，绝不越权动根。
func gateMountpointTarget(target string, managedRoots []string) error {
	if pathInManagedRoots(target, managedRoots) {
		return nil
	}
	return gateRefuse(ReasonTargetNotManaged,
		"mountpoint target %q is not strictly inside any managed mount root %v; the helper only prepares mountpoint leaves inside the roots its deployment names (the root itself belongs to the deployment, not this action)",
		target, managedRoots)
}

// MountTools 携带本族的工具绝对路径与 NAS 管理挂载根（参数化常量，部署
// 可覆盖）。
type MountTools struct {
	MountTool  string
	UmountTool string
	// ManagedRoots 是 NAS 管理挂载点的根白名单（mount.add 与 mount.remove
	// 共同围栏）：mount.add 的目标与 mount.remove 的卸载目标都必须严格
	// 位于至少一根之内，否则 typed 拒绝（TARGET_NOT_MANAGED）——可挂/可卸
	// 目标收窄到 Naslo 自身管理的挂载树,被攻破的调用方不能令 root 把
	// 任意设备挂到任意宿主目录(遮蔽 /etc 等),也不能卸走 /、/boot 等系统
	// 挂载(umount 围栏 naslo-fb5q;mount.add 围栏同 posture,2026-11-03
	// 审查轮收口——与 agg 族 gateAggMountpoint 同一威胁模型同一裁决)。
	// 空表 = 两个动作都不注册（诚实缺席，与 write-root/fstab-root 同一
	// 词形：缺省 = 不注册；无围栏不开放）；部署必须显式点名管理根（产品
	// 装配为产品空间挂载根 /srv/spaces）。领域侧合法流(SettleMount)的
	// 挂载点恒在 SpacesMountRoot 内(spacesMountRoot fail-closed),围栏
	// 与合法流兼容。
	ManagedRoots []string
}

// RegisterMountFamily 登记 mount/umount。工具启动期解析：配置形状错误
// （相对路径/相对管理根）boot 拒绝；缺工具或缺管理根则对应动作不注册
// ——调用得到 typed unknown-action 拒绝（mount.add 与 mount.remove 同
// posture：无围栏不开放）。返回实际注册的动作名（boot 日志素材）。
func (r *Registry) RegisterMountFamily(tools MountTools) ([]string, error) {
	var registered []string
	roots := make([]string, 0, len(tools.ManagedRoots))
	for _, root := range tools.ManagedRoots {
		if !filepath.IsAbs(root) {
			return nil, errsConfig(fmt.Sprintf("managed mount root %q must be an absolute path", root))
		}
		roots = append(roots, filepath.Clean(root))
	}
	mountBin, err := resolveTool(tools.MountTool)
	if err != nil {
		return nil, err
	}
	if mountBin != "" && len(roots) > 0 {
		register(r, TypedSpec[MountPayload]{
			Name:    ActionMount,
			Tool:    mountBin,
			Timeout: mountFamilyTimeout,
			Validate: func(p *MountPayload) error {
				return p.validate()
			},
			Gates: []func(*MountPayload) error{
				func(p *MountPayload) error { return gateMountAddTarget(p.Target, roots) },
				func(p *MountPayload) error { return gateMountTarget(p.Target) },
			},
			Plan: func(p *MountPayload) (effect, error) {
				// 门期锚定目标身份（naslo-yp2s）：目标在场且为目录时以
				// no-follow 走链钉 (dev,ino) 随 prespawn 重验腿与 observe 腿
				// 比对；缺席保持门语义（放行，效应后仅 mountinfo 词形核对
				// ——缺席目标的身份钉死需产品裁决，票面未裁，不动）。锚定
				// 发现符号链接组件 = 门观察后世界变过，零效应 typed 拒绝。
				anchor, err := anchorMountTarget(p.Target)
				if err != nil {
					return effect{}, err
				}
				return effect{spawn: &spawnEffect{
					Tool:    mountBin,
					Args:    p.argv(),
					Timeout: mountFamilyTimeout,
				},
					// 效应前身份重验（naslo-yp2s 最小收口）：门放行的世界必须
					// 仍是它放行时的世界——spawn 启动前 no-follow 重走目标，
					// 身份与门期锚定漂移（同型替换/缺席/符号链接组件）typed
					// 拒绝零 spawn。竞窗从「门→效应」收口到「重验→fork/exec」
					// （如实残余窗，根治 fd 传给 mount(8) 归票面①）。
					prespawn: &prespawnCheck{
						Verify: func() error { return verifyMountTargetIdentity(p.Target, anchor) },
					},
					// 写后必观察（naslo-yp2s ②）：mount(8) 按路径字符串重解析
					// 目标——本设计不阻止任何落点（路径串 spawn 的固有极限），
					// 但一切可观察分歧（mountinfo 词形缺席、目标链路出现符号
					// 链接、解析落点与表记录矛盾）都不认账，结果不明。竞窗的
					// 根治（fd 锚定 + /proc/self/fd 挂载点实参，票面①）需
					// spawn 面 fd 继承与 VM 实机验证，另行收口。
					observe: &observeEffect{
						UncertainReason: ReasonPostMountUnproven,
						Observe:         func() error { return verifyMountedTarget(p.Target, anchor) },
					}}, nil
			},
		})
		registered = append(registered, ActionMount)
	}
	// 管理根围栏（naslo-fb5q）：根缺席 = umount 不注册（诚实缺席——无
	// 围栏的 umount 可卸任意活动挂载点，这个面根本不开放）。根在册才
	// 登记，围栏根随 TypedSpec 闭包钉死。
	if len(roots) > 0 {
		umountBin, err := resolveTool(tools.UmountTool)
		if err != nil {
			return nil, err
		}
		if umountBin != "" {
			register(r, TypedSpec[UmountPayload]{
				Name:    ActionUmount,
				Tool:    umountBin,
				Timeout: mountFamilyTimeout,
				Validate: func(p *UmountPayload) error {
					return validateMountPath(p.Target, "target")
				},
				Gates: []func(*UmountPayload) error{
					func(p *UmountPayload) error { return gateUmountTarget(p.Target, roots) },
				},
				Plan: func(p *UmountPayload) (effect, error) {
					return effect{
						// 主体入审计行（naslo-33pu）：卸了哪个挂载点，
						// 取证面从目标路径回答。mount.add 非破坏动词，
						// 不携带 subject。
						subject: p.Target,
						spawn: &spawnEffect{
							Tool:    umountBin,
							Args:    []string{p.Target},
							Timeout: mountFamilyTimeout,
						},
						// 写后必观察（naslo-2h61k，与 mount.add 的 observe 腿
						// 对称）：umount(8) 退出 0 不是卸载证据——效应后按
						// mountinfo 核对目标词形确已缺席；仍挂载或表读不到
						// 都折 UNCERTAIN（先观察，绝不盲重试）。
						observe: &observeEffect{
							UncertainReason: ReasonPostUmountUnproven,
							Observe:         func() error { return verifyUnmountedTarget(p.Target) },
						},
					}, nil
				},
			})
			registered = append(registered, ActionUmount)
		}
		// 挂载点叶子建立（naslo-bt4m）：挂载点目录与服务用户属主的建立
		// 走特权腿进链——创建链的结算腿在挂载效应之前建叶子（缺席是
		// mount(8) 的确定性失败）、在挂载证据确认之后立挂载文件系统根
		// 的属主（新建 fs 根目录 root 属主，不立属主则应用写恒 EACCES）。
		// 与 umount 同一围栏同注（根缺席 = 动作不注册，诚实缺席；部署
		// 不点名管理根的 helper 没有在任何根内建目录的业务）。效应是
		// 进程内直做动作（mkdirat/fchownat 锚定父目录 fd + 写后读回，
		// Linux 生产形状见 mountpoint_linux.go），不 spawn 子进程。
		register(r, TypedSpec[MountpointPayload]{
			Name: ActionMountpointEnsure,
			Validate: func(p *MountpointPayload) error {
				return p.validate()
			},
			Gates: []func(*MountpointPayload) error{
				func(p *MountpointPayload) error { return gateMountpointTarget(p.Target, roots) },
			},
			Plan: func(p *MountpointPayload) (effect, error) {
				return effect{
					// 主体入审计行（naslo-33pu）：立了哪个挂载点，取证
					// 面从目标路径回答。非破坏动词。
					subject: p.Target,
					direct: func(context.Context) (any, error) {
						return ensureMountpointDir(p.Target, p.UID, p.GID)
					},
				}, nil
			},
		})
		registered = append(registered, ActionMountpointEnsure)
	}
	return registered, nil
}

// validate 是 MountPayload 的封闭词表/词形校验（注册期机器校验的声明
// 即契约）。
func (p *MountPayload) validate() error {
	if err := validateMountPath(p.Source, "source"); err != nil {
		return err
	}
	if err := validateMountPath(p.Target, "target"); err != nil {
		return err
	}
	fsAllowed := false
	for _, fs := range mountFSTypeVocabulary {
		if p.FSType == fs {
			fsAllowed = true
			break
		}
	}
	if !fsAllowed {
		return gateRefuse(ReasonFSTypeUnknown,
			"fsType %q is outside the closed vocabulary", p.FSType)
	}
	// 盲挂防线与 fstab 族、领域侧共用同一词表(mountvocab.go 单一
	// 定义源):类型在封闭词表内仍禁止盲挂的,在词表门前给出专用
	// reason(当前词表内没有盲挂类型,此检查是扩表时的结构性防线)。
	if BlindMountForbidden(p.FSType) {
		return gateRefuse(ReasonBlindMountForbidden,
			"fsType %q mounts blind (its backend mounts it at the dataset mountpoint, shadowing the target)", p.FSType)
	}
	for _, opt := range p.Options {
		if !optionAllowed(opt) {
			return gateRefuse(ReasonOptionUnknown,
				"mount option %q is outside the closed vocabulary", opt)
		}
	}
	return nil
}

// optionAllowed 判定一个选项：词表成员且不含注入字符（=、逗号、控制
// 字符都不进 argv）。
func optionAllowed(opt string) bool {
	if opt == "" {
		return false
	}
	if strings.ContainsAny(opt, "=,\x00") {
		return false
	}
	for i := 0; i < len(opt); i++ {
		if opt[i] < 0x20 || opt[i] == ' ' {
			return false
		}
	}
	for _, allowed := range mountOptionVocabulary {
		if opt == allowed {
			return true
		}
	}
	return false
}

// argv 渲染 mount(8) 参数（不含 argv[0]）：mount [-t fstype] [-o opts]
// source target。
func (p *MountPayload) argv() []string {
	args := make([]string, 0, 6)
	if p.FSType != "" {
		args = append(args, "-t", p.FSType)
	}
	if len(p.Options) > 0 {
		args = append(args, "-o", strings.Join(p.Options, ","))
	}
	return append(args, p.Source, p.Target)
}
