package remotemount

// 执行面:Mount / Unmount 产品动词。链路对齐 storage.SettleMount 的纪律:
//
//	意图校验(词形)→ 写前观察(挂载点存在、目标未被占用)→ 效果
//	(命令类,恰好一次)→ 写后观察(mountinfo 结算;ACK 不是证据)
//
// 三态语义(纪律 4):
//   - SUCCEEDED:命令 exit 0 且 mountinfo 出现远程族条目(结算事实);
//   - FAILED:typed 拒绝(REMOTE_MOUNT_UNRESOLVED 族;写前观察拒绝 =
//     零效果,远端拒绝按 stderr 分诊)——或卸载后条目确证消失;
//   - UNCERTAIN:效果已发出而观察证明不了结果(exit 0 无条目 →
//     OPERATION_UNCERTAIN;类被杀且重观察无条目 → MOUNT_INTERRUPTED 的
//     typed 拒绝,可证明未挂载,允许重新提交——不是盲重试)。
//
// 秘密卫生:CIFS 密钥字节由调用方递入,经 credentials.go 的 stdin 面投递,
// 在 executil 的每个返回路径上原地清零;本包的错误文本、日志、收据永远
// 不携带密码(stderr 实测不回显,见 doc.go)。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// CodeRemoteMountUnresolved 是执行/观察动词的拒绝 wire 码(409 Blocked,
// reason token 进 details;与 storage.CodeMountTargetUnresolved 同形)。
const CodeRemoteMountUnresolved errs.Code = "REMOTE_MOUNT_UNRESOLVED"

func init() {
	errs.Declare(CodeRemoteMountUnresolved)
	errs.Define(CodeRemoteMountUnresolved, 409, errs.Blocked)
}

// 执行动词的 typed 拒绝 reason 词表(分诊依据 = 2026-10-05 同版二进制
// 实测的 stderr 文本,见 doc.go 与 classifyFailure)。
const (
	// ReasonMountPointAbsent:挂载点目录不存在(mount.nfs exit 32
	// "mount point ... does not exist" / mount.cifs exit 1 "Couldn't chdir";
	// 本包在效果前预检,等不到命令失败才报)。
	ReasonMountPointAbsent = "MOUNT_POINT_ABSENT"
	// ReasonMountPointNotDirectory:挂载点存在但不是目录。
	ReasonMountPointNotDirectory = "MOUNT_POINT_NOT_DIRECTORY"
	// ReasonAlreadyMounted:目标挂载点已被占用(任何文件系统)——写前
	// 观察拒绝,绝不叠挂(mount --bind 叠挂不是本包语义;旧仓盲挂占位
	// 教训的远程侧防线)。
	ReasonAlreadyMounted = "ALREADY_MOUNTED"
	// ReasonRemoteUnreachable:远端不可达/拒绝连接/超时(mount error(111)、
	// "Connection refused"、"reason given by server" 之外的连接族失败)。
	ReasonRemoteUnreachable = "REMOTE_UNREACHABLE"
	// ReasonCredentialRejected:凭据被远端拒绝(CIFS error(13) 家族)。
	ReasonCredentialRejected = "CREDENTIAL_REJECTED"
	// ReasonExportAbsent:远端确认导出/共享不存在(error(2)、NFS
	// "reason given by server: No such file or directory")。
	ReasonExportAbsent = "EXPORT_ABSENT"
	// ReasonMountOptionRejected:选项被拒(error(22)、未知选项)。
	ReasonMountOptionRejected = "MOUNT_OPTION_REJECTED"
	// ReasonServiceAbsent:远端服务栈不在位(NFS "rpc.statd is not
	// running"——挂载前置服务缺失)。
	ReasonServiceAbsent = "SERVICE_ABSENT"
	// ReasonRemoteDenied:远端授权拒绝(NFS "access denied by server" =
	// 服务端导出表的 host restriction;不是凭据错误,也不是服务缺席)。
	ReasonRemoteDenied = "REMOTE_DENIED"
	// ReasonMountInterrupted:命令被杀且重观察证明条目不存在——效果可证
	// 明未建立,允许重新提交(这是重观察后的决定性事实,不是 UNCERTAIN)。
	ReasonMountInterrupted = "MOUNT_INTERRUPTED"
	// ReasonUnmountInterrupted:卸载命令被杀且重观察证明条目仍在——效果
	// 可证明未建立,允许重新提交(Mount 同款三态纪律,naslo-udxt4)。
	ReasonUnmountInterrupted = "UNMOUNT_INTERRUPTED"
	// ReasonTargetBusy:卸载时挂载点仍被占用(umount "target is busy"
	// exit 32——开放文件/cwd/子挂载,产品面提示用户,不强制)。
	ReasonTargetBusy = "TARGET_BUSY"
	// ReasonUnclassifiedRefusal:命令以非零退出且 stderr 落在分诊表外
	// ——诚实携带原文摘录,不猜类别。
	ReasonUnclassifiedRefusal = "UNCLASSIFIED_REFUSAL"
)

// Receipt 是 Mount 的成功收据:收据事实来自重观察的挂载表(不是命令
// ACK),Status 恒为 MountStateMounted。
type Receipt struct {
	// Observation 是结算腿读到的挂载表条目(重读的内核事实)。
	Observation RemoteMountObservation
}

// Mounter 是远程挂载执行器。Observer 供给挂载表观察(必填);StatTarget
// 是挂载点存在性检查的注入缝(nil = os.Stat);run / runStdin 是 executil
// 注入缝(nfs/smb control 同款,nil = 生产通道)。
type Mounter struct {
	observer *Observer
	// StatTarget 是挂载点 stat 缝(nil = os.Stat)。
	StatTarget func(string) (os.FileInfo, error)
	// run 是 executil.Run 缝;runStdin 是 executil.RunWithStdin 缝(测试
	// 脚本化效果,生产装配留 nil)。
	run      func(ctx context.Context, class string, args, env []string) (executil.Result, error)
	runStdin func(ctx context.Context, class string, args, env []string, secret []byte) (executil.Result, error)
}

// NewMounter 装配执行器;观察器缺席 = 部署事故(执行面承诺写后必观察,
// 半配置拒绝构造,纪律 7)。
func NewMounter(observer *Observer) (*Mounter, error) {
	if observer == nil {
		return nil, errs.E(errs.CodeInternal, "remotemount: mounter requires an observer")
	}
	return &Mounter{observer: observer}, nil
}

// wrapBuilderRefusal 折叠 builder 对「已过意图校验的意图」的拒绝:已
// typed 的拒绝(如 errsSchema 的 SCHEMA_INVALID)原样上抛——再包一层
// INTERNAL 会改写 wire 码并双重包裹错误文本;只有裸错误(程序 bug 形
// 态)才折 INTERNAL。
func wrapBuilderRefusal(protocol string, err error) error {
	var typed *errs.Error
	if errors.As(err, &typed) {
		return err
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("remotemount: %s argv builder refused a validated intent: %v", protocol, err))
}

// Mount 执行一次远程挂载:意图校验 → 写前观察 → 效果 → 写后结算。
// 任何拒绝零状态(挂载表是唯一被写的东西,拒绝路径上命令从未 spawn 或
// 已确证失败)。
func (m *Mounter) Mount(ctx context.Context, it Intent, secret []byte) (Receipt, error) {
	if err := it.Validate(); err != nil {
		return Receipt{}, err
	}
	target, err := normalizeMountPoint(it.MountPoint)
	if err != nil {
		return Receipt{}, err
	}
	// 写前观察 1:挂载点存在且是目录(挂载点的创建是产品链的显式动作;
	// 不存在 = typed 拒绝,绝不发明 mkdir 副作用)。
	if err := m.checkMountPoint(target); err != nil {
		return Receipt{}, err
	}
	// 写前观察 2:目标未被占用(任何文件系统的条目都算——本包拒绝叠挂,
	// 不猜 mount(8) 的叠挂语义;占用判据是 Occupied 的全族观察,远程族
	// 投影 Observe 会把本地盘占用者漏成"没挂")。
	if occupied, err := m.observer.Occupied(ctx, target); err != nil {
		return Receipt{}, err
	} else if occupied.Present {
		return Receipt{}, errs.E(errs.CodeAlreadyExists,
			fmt.Sprintf("mount point %s is already mounted (%s %s)", target, occupied.FSType, occupied.Source),
			"reason", ReasonAlreadyMounted, "mountPoint", target)
	}
	// 凭据词形前置(cifs;可读归因先于 executil 的 stdin 形状拒绝)。
	if it.Protocol == ProtocolCIFS {
		if err := cifsSecretBudget(secret); err != nil {
			return Receipt{}, err
		}
	}

	run := m.run
	if run == nil {
		run = executil.Run
	}
	// 效果(恰好一次)。
	var res executil.Result
	var runErr error
	switch it.Protocol {
	case ProtocolNFS:
		argv, argvErr := NFSMountArgs(it)
		if argvErr != nil {
			return Receipt{}, wrapBuilderRefusal("nfs", argvErr)
		}
		res, runErr = run(ctx, ClassNFSMount, argv, nil)
	case ProtocolCIFS:
		argv, env, argvErr := cifsDelivery(it)
		if argvErr != nil {
			return Receipt{}, wrapBuilderRefusal("cifs", argvErr)
		}
		runStdin := m.runStdin
		if runStdin == nil {
			runStdin = executil.RunWithStdin
		}
		res, runErr = runStdin(ctx, ClassCIFSMount, argv, env, secret)
	default:
		return Receipt{}, errs.E(errs.CodeSchemaInvalid, "unknown protocol")
	}
	if runErr != nil {
		// 类被杀(EXEC_UNCERTAIN:效果范围不可证明)→ 纪律:重新观察,
		// 永不盲重试。重观察给出决定性事实:条目不在 = 效果可证明未建立
		// (mount(2) 同步完成才可见),typed MOUNT_INTERRUPTED,允许重新
		// 提交;条目在 = 效果实际发生,结算成功。
		entry, obsErr := m.observer.Observe(ctx, target)
		if obsErr == nil && entry.Mounted {
			return Receipt{Observation: entry}, nil
		}
		if obsErr == nil {
			return Receipt{}, mountRefusal(ReasonMountInterrupted,
				"mount command for %s was killed before completion and the mount table shows no entry; the effect is provably absent and the intent may be resubmitted", it.Source())
		}
		// 重观察自己读不出挂载表(观察基础设施故障):诚实携带原始结局上抛。
		return Receipt{}, fmt.Errorf("remotemount: mount command for %s: %w", it.Source(), runErr)
	}
	// 命令自身以非零退出:按 stderr 分诊 typed 拒绝。
	if res.ExitCode != 0 {
		return Receipt{}, classifyFailure(res.ExitCode, string(res.Stderr))
	}
	// 写后必观察:exit 0 而 mountinfo 无条目 = ACK 不是证据,结果不明
	// (绝不结算成已挂载)。StdinComplete=false 同罪:密码交付事实缺失,
	// 成功退出不可信(f7k.3 消费纪律)。
	if it.Protocol == ProtocolCIFS && !res.StdinComplete {
		return Receipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mount of %s exited 0 but the secret delivery is unconfirmed; refusing to settle", it.Source()))
	}
	entry, err := m.observer.Observe(ctx, target)
	if err != nil {
		return Receipt{}, err
	}
	if !entry.Mounted {
		return Receipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mount of %s exited 0 but no mount table entry appeared for %s; refusing to settle an unobserved effect",
				it.Source(), target))
	}
	return Receipt{Observation: entry}, nil
}

// Unmount 卸载一个远程挂载点:写前观察(已挂载且属远程族——词表外的
// 挂载点拒绝触碰)→ umount 效果 → 写后观察(条目消失 = 结算;exit 0
// 而条目仍在 = 结果不明;busy = typed 拒绝)。
func (m *Mounter) Unmount(ctx context.Context, mountPoint string) error {
	entry, err := m.observer.RequireRemoteMount(ctx, mountPoint)
	if err != nil {
		return err
	}
	class := ClassNFSUmount
	if entry.FSType == FSTypeCIFS {
		class = ClassCIFSUmount
	}
	argv, err := UmountArgs(entry.MountPoint)
	if err != nil {
		return err
	}
	run := m.run
	if run == nil {
		run = executil.Run
	}
	res, runErr := run(ctx, class, argv, nil)
	if runErr != nil {
		// 类被杀(EXEC_UNCERTAIN)与 Mount 同纪律(naslo-udxt4):重新
		// 观察,永不盲重试。条目消失 = 效果实际发生,结算成功;条目仍在
		// = typed UNMOUNT_INTERRUPTED(效果可证未建立,允许重新提交);
		// 观察面失灵 = 诚实携带原始结局上抛。
		after, obsErr := m.observer.Observe(ctx, entry.MountPoint)
		if obsErr == nil && !after.Mounted {
			return nil
		}
		if obsErr == nil {
			return mountRefusal(ReasonUnmountInterrupted,
				"unmount command for %s was killed before completion and the mount table still shows the entry; the effect is provably absent and the intent may be resubmitted",
				entry.MountPoint)
		}
		return fmt.Errorf("remotemount: unmount %s: %w", entry.MountPoint, runErr)
	}
	if res.ExitCode != 0 {
		// 忙文本按工具族分诊(2026-10-06 实测逐字):umount.nfs(nfs-utils,
		// exit 16)= "device is busy";util-linux umount(cifs 腿,exit 32)=
		// "target is busy."。退出码只用于成败,分诊只看文本。
		if strings.Contains(string(res.Stderr), "device is busy") ||
			strings.Contains(string(res.Stderr), "target is busy") {
			return mountRefusal(ReasonTargetBusy,
				"unmount %s: target is busy (open files, working directories, or nested mounts)",
				entry.MountPoint)
		}
		return mountRefusal(ReasonUnclassifiedRefusal,
			"unmount %s failed (exit %d): %s", entry.MountPoint, res.ExitCode, firstLine(string(res.Stderr)))
	}
	// 写后必观察:条目消失才算卸载成立。
	after, err := m.observer.Observe(ctx, entry.MountPoint)
	if err != nil {
		return err
	}
	if after.Mounted {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("unmount of %s exited 0 but the mount table entry is still present; refusing to settle an unobserved effect",
				entry.MountPoint))
	}
	return nil
}

// checkMountPoint 是写前观察的存在性腿:目录不存在 → MOUNT_POINT_ABSENT;
// 存在但不是目录 → MOUNT_POINT_NOT_DIRECTORY;stat 不可读(权限/EIO)
// fail closed(Permission 类单独成 reason,与 storage 探针同一分诊)。
func (m *Mounter) checkMountPoint(target string) error {
	stat := m.StatTarget
	if stat == nil {
		stat = os.Stat
	}
	fi, err := stat(target)
	if err != nil {
		if os.IsPermission(err) {
			return mountRefusal("MOUNT_POINT_UNOBSERVABLE",
				"mount point %s cannot be observed: %v", target, err)
		}
		if os.IsNotExist(err) {
			return mountRefusal(ReasonMountPointAbsent,
				"mount point %s does not exist; creating it is an explicit product action, not a provider side effect", target)
		}
		return mountRefusal("MOUNT_POINT_UNOBSERVABLE",
			"mount point %s state unreadable: %v", target, err)
	}
	if !fi.IsDir() {
		return mountRefusal(ReasonMountPointNotDirectory,
			"mount point %s is not a directory (%s)", target, fi.Mode().Type())
	}
	return nil
}

// classifyFailure 把命令的非零退出按 stderr 文本分诊成 typed 拒绝
// (实机依据:2026-10-05/06 同版二进制钉测——CIFS 的 "mount error(<errno>)"
// 前缀、NFS 的 "reason given by server:" 与 rpc/mountd 文本;退出码恒 32
// 只证明失败(CIFS 缺挂载点时 exit 1),分诊只看 stderr)。未命中分诊表 =
// typed UNCLASSIFIED_REFUSAL,携带有界原文——诚实呈现,不猜类别。
func classifyFailure(exitCode int, stderr string) error {
	detail := firstLine(stderr)
	reason := ReasonUnclassifiedRefusal
	switch {
	case containsAny(stderr,
		"rpc.statd", "statd is not running",
		"Program not registered",
		"requested NFS version or transport protocol is not supported"):
		// 挂载前置服务缺失(客户端 statd;服务端 rpcbind 重启后内核 nfsd
		// 的注册即丢——实测 "Program not registered"/"not supported" 文本,
		// 先于一切身份分诊)。
		reason = ReasonServiceAbsent
	case containsAny(stderr, "access denied by server"):
		// NFS 服务端导出表拒绝(host restriction;实测:导出表里完全没有
		// 的路径也是这一文本——本版本的 mountd 对未导出路径返回 ACCES)。
		reason = ReasonRemoteDenied
	case containsAny(stderr,
		"error(13)", "Permission denied", "LOGON_FAILURE"):
		// CIFS 凭据被拒(error(13) 实测族:错密码/密码带换行同文本)。
		reason = ReasonCredentialRejected
	case containsAny(stderr,
		"error(111)", "error(115)", "Connection refused", "Connection timed out",
		"Unable to find suitable address", "host down", "No route to host",
		"Network is unreachable", "Connection reset"):
		reason = ReasonRemoteUnreachable
	case containsAny(stderr,
		"error(2)", "reason given by server: No such file or directory"):
		// CIFS 共享不存在(error(2) 实测);NFS 导出登记在案而服务端目录
		// 缺失(reason given by server 实测)。注意 NFS 完全未导出的路径
		// 走上面 "access denied by server"(本版本实测),不落到这里。
		reason = ReasonExportAbsent
	case containsAny(stderr,
		"error(22)", "Invalid argument", "Unknown parameter", "Unknown nfs mount option",
		"incorrect mount option"):
		// 选项被拒(error(22) 实测;nfs-utils 3.1.1 的未知选项文本 =
		// "an incorrect mount option was specified",实测)。
		reason = ReasonMountOptionRejected
	case containsAny(stderr, "does not exist", "Couldn't chdir"):
		// 命令层的挂载点缺失(CIFS 实测 exit 1 "Couldn't chdir";预检与
		// 命令层竞态窗口的兜底)。
		reason = ReasonMountPointAbsent
	}
	return errs.E(CodeRemoteMountUnresolved,
		fmt.Sprintf("remote mount command failed (exit %d): %s", exitCode, detail),
		"reason", reason, "detail", detail)
}

// containsAny 报告 text 是否包含 needles 之一。
func containsAny(text string, needles ...string) bool {
	for _, n := range needles {
		if strings.Contains(text, n) {
			return true
		}
	}
	return false
}
