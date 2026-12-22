package mergerfs

// 效应面:mergerfs 聚合挂载动词的编排与三态结算(挂载/卸载/运行时配置
// 修改)。命令类在 commands.go;观察面(挂载表投影 + 配置 xattr)在
// observe.go,写后必观察复用同一事实源:
//
//   - Mount:exit 0 不是证据——强制重读挂载表,fstype=fuse.mergerfs +
//     挂载点认账才结算;读回证明不了 = typed OPERATION_UNCERTAIN
//     (结果不明,绝不冒充已挂载,绝不盲重试,纪律 1/4/6);
//   - Unmount:gone 读回 = 挂载表观察到该挂载点缺席(观察到的缺席是
//     事实;传输错误证明不了缺席);
//   - SetConfig:运行时配置经 .mergerfs 伪文件的 user.mergerfs.* xattr
//     写入(原生 setxattr,不经子进程),写后逐键读回复核(2026-10-07
//     实机:setfattr minfreespace/branches → getfattr 逐字回读,
//     testdata/mergerfs-effect-config-modify.txt)。键表封闭:只开放
//     实机钉死过写读回环的键;词表外键 typed 拒绝。
//
// 边界陈述:域执行面的 mergerfs 布局经本面聚合效应执行(naslo-bene:
// 创建链挂载腿走 helper 特权通道,特权身份归装配;fstab 持久化走域的
// 既有 fstab 链)。生产装配位缺席时域面按 UNSUPPORTED 如实拒绝,不冒充。

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"golang.org/x/sys/unix"
	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// cmdRunner 是效应执行缝(生产 = executil.Run;测试注入替身)。
type cmdRunner func(ctx context.Context, class string, args []string) (executil.Result, error)

func execRun(ctx context.Context, class string, args []string) (executil.Result, error) {
	return executil.Run(ctx, class, args, nil)
}

// EffectChannel 是聚合通道的窄接口(mdadm/lvm/btrfs 各包同形独立声明,
// 跨包不互 import;helperAggChannel 满足)。FUSE 挂载在产品身份
// (nasd 非 root)下没有可执行路径——挂载效应经 helper 以 root 执行
// (naslo-tr4p 法系;tests/vm AGENTS 特权边界同文)。
type EffectChannel interface {
	RunClass(ctx context.Context, class string, args []string) (executil.Result, error)
}

// channelRunner 适配 EffectChannel 为 cmdRunner。
func channelRunner(ch EffectChannel) cmdRunner {
	return ch.RunClass
}

// MountOp 是 mergerfs 的挂载效应动词面。全部依赖构造期注入,零全局状态。
type MountOp struct {
	run cmdRunner
	// mounts 是挂载表读端(写后必观察的事实源;与观察面同一投影)。
	mounts *MountObserver
}

// NewMountOp 装配(进程内直跑;测试与特权身份合法的部署用)。
func NewMountOp(reader storage.MountTableReader) (*MountOp, error) {
	return newMountOp(execRun, reader)
}

// NewMountOpVia 装配(经受控通道投递;生产 = helperAggChannel——
// naslo-bene 创建链挂载腿以 root 执行,执行端与 argv 白名单单源)。
func NewMountOpVia(ch EffectChannel, reader storage.MountTableReader) (*MountOp, error) {
	if ch == nil {
		return nil, errs.E(errs.CodeInternal, "mergerfs: mount op via channel requires the effect channel")
	}
	return newMountOp(channelRunner(ch), reader)
}

func newMountOp(run cmdRunner, reader storage.MountTableReader) (*MountOp, error) {
	obs, err := NewMountObserver(reader)
	if err != nil {
		return nil, err
	}
	return &MountOp{run: run, mounts: obs}, nil
}

// Mount 执行聚合挂载:词形闸 → 效应 → 挂载表读回认账(fstype + 挂载点
// + source=fsname 三重认账——fsname 是产品身份,挂载表 source 随之换写
// 是身份读回面,VM 实机钉死)。branches 是分支目录(≥1;聚合既有目录,
// 零格式化),mountPoint 是挂载目标,fsname 是产品生成的聚合身份
// (ValidFSName 词形;域面铸造、收据与 fstab 选项共用)。
func (o *MountOp) Mount(ctx context.Context, branches []string, mountPoint, fsname string) error {
	spec, err := renderBranchSpec(branches)
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid, err.Error(), "field", "branches")
	}
	args, err := mountArgs(spec, mountPoint, fsname)
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid, err.Error(), "field", "branches", "mountpoint", mountPoint)
	}
	res, runErr := o.run(ctx, ClassMount, args)
	if runErr != nil {
		return runErr
	}
	if res.ExitCode != 0 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("mergerfs: %s exited %d: %s", ClassMount, res.ExitCode, firstLine(res.Stderr)),
			"class", ClassMount)
	}
	return o.confirmMounted(ctx, mountPoint, fsname, true)
}

// Unmount 执行卸载:效应 → 挂载表观察到缺席。
func (o *MountOp) Unmount(ctx context.Context, mountPoint string) error {
	if !validMountPoint(mountPoint) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mergerfs: mountpoint %q is not an absolute bounded path", mountPoint))
	}
	res, err := o.run(ctx, ClassUnmount, []string{"-u", mountPoint})
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("mergerfs: %s exited %d: %s", ClassUnmount, res.ExitCode, firstLine(res.Stderr)),
			"class", ClassUnmount)
	}
	return o.confirmMounted(ctx, mountPoint, "", false)
}

// confirmMounted 是挂载/卸载的读回腿:want=true 要求条目在场且 source
// 与 fsname 一致(fsname 非空时;"" = 不核 source——卸载方向只看缺席),
// want=false 要求观察到的缺席(读挂载表失败 ≠ 没挂,fail closed)。
func (o *MountOp) confirmMounted(ctx context.Context, mountPoint, fsname string, want bool) error {
	res, err := o.mounts.Observe(ctx, mountPoint)
	if err != nil {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mergerfs: mount table unreadable after the effect on %s; the outcome is not settled", mountPoint),
			"mountpoint", mountPoint, "cause", err.Error())
	}
	if res.Mounted != want {
		if want {
			return errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("mergerfs: mount of %s exited 0 but the mount table does not confirm it; re-observe before any retry", mountPoint),
				"mountpoint", mountPoint)
		}
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mergerfs: unmount of %s exited 0 but the mount table still carries the entry; re-observe before any retry", mountPoint),
			"mountpoint", mountPoint)
	}
	if want && fsname != "" && res.Entry.Source != fsname {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mergerfs: mount of %s exited 0 but the mount table source reads %q, not the product identity %q; re-observe before any retry", mountPoint, res.Entry.Source, fsname),
			"mountpoint", mountPoint, "want", fsname, "observed", res.Entry.Source)
	}
	return nil
}

// renderBranchSpec 把分支目录表渲染为冒号连接词形(逐分支词形校验)。
func renderBranchSpec(branches []string) (string, error) {
	if len(branches) == 0 {
		return "", errs.E(errs.CodeSchemaInvalid,
			"mergerfs: aggregation requires at least 1 branch directory", "field", "branches")
	}
	return strings.Join(branches, ":"), nil
}

// configSetKeys 是运行时配置修改的封闭键表(只开放实机钉死过「写→读回」
// 回环的键;其余 user.mergerfs.* 键词表外 typed 拒绝):
//   - minfreespace:字节正整数(实机写 1073741824 → 读回逐字);
//   - branches:分支表词形(实机写 "/b0=RW:/b1=RW" → 读回逐字)。
var configSetKeys = map[string]bool{"minfreespace": true, "branches": true}

// SetConfig 写一个运行时配置键并读回复核(写后必观察):值词形先闸,
// 效应(setxattr)后强制 getxattr 回读,逐字相等才结算;读回失败或值
// 漂移 = typed OPERATION_UNCERTAIN(键可能已变,先观察)。
func SetConfig(ctx context.Context, mountPoint, key, value string) error {
	if !validMountPoint(mountPoint) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mergerfs: mountpoint %q is not an absolute bounded path", mountPoint))
	}
	if !configSetKeys[key] {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mergerfs: config key %q is outside the runtime-settable vocabulary", key),
			"field", "key", "key", key)
	}
	switch key {
	case "minfreespace":
		if !validMinFreeSpace(value) {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("mergerfs: minfreespace value %q is not a positive byte count", value),
				"field", "value", "value", value)
		}
	case "branches":
		if err := validBranchSpec(value); err != nil {
			return errs.E(errs.CodeSchemaInvalid, err.Error(), "field", "value", "value", value)
		}
	}
	if err := ctx.Err(); err != nil {
		return err
	}
	path := filepath.Join(mountPoint, ConfigXattrName)
	if err := setXattr(path, xattrPrefix+key, value); err != nil {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("mergerfs: setxattr %s on %s failed: %v", key, path, err),
			"key", key)
	}
	// 写后必观察:原生读回逐字复核。
	got, err := getXattr(path, xattrPrefix+key)
	if err != nil {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mergerfs: setxattr %s on %s landed but the read-back failed; re-observe before any retry", key, mountPoint),
			"key", key, "cause", err.Error())
	}
	if got != value {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mergerfs: config %s read back %q, want %q; re-observe before any retry", key, got, value),
			"key", key)
	}
	return nil
}

// 配置写读的系统调用缝(生产 = 原生 setxattr/getxattr;测试注入键值
// 表。getxattr 复用 xattr.go 的 readXattr 同语义——ERANGE 加倍重试)。
var (
	setXattr = func(path, key, value string) error {
		return unix.Setxattr(path, key, []byte(value), 0)
	}
	getXattr = readXattr
)

// validMinFreeSpace 钉 minfreespace 值词形:正整数字节串(≤19 位)。
func validMinFreeSpace(v string) bool {
	if v == "" || len(v) > 19 {
		return false
	}
	for i := 0; i < len(v); i++ {
		if v[i] < '0' || v[i] > '9' {
			return false
		}
	}
	return v != "0" && v[0] != '0'
}

// firstLine 取 stderr 首行,有界。
func firstLine(b []byte) string {
	msg := strings.TrimSpace(string(b))
	if i := strings.IndexByte(msg, '\n'); i >= 0 {
		msg = msg[:i]
	}
	if len(msg) > 256 {
		msg = msg[:256]
	}
	return msg
}

// AggregateEffects 是 mergerfs 聚合创建的效应面(naslo-bene;实现域
// storage.RedundantCreateEffect,装配经 redundantEffectRouter 按布局词
// 分派到此)。链序 = 挂载效应(经通道,root)→ 挂载表读回三重认账
// (fstype=fuse.mergerfs + 挂载点 + source=fsname)→ 分支表 xattr 读回
// (聚合的文件树语义:收据必须覆盖请求的每个分支,少一个 = 结果不明,
// 拒绝落账)→ 收据。效应没有"第二阶段":mergerfs 零格式化,收据身份
// 是产品铸造的 fsname(挂载表 source 与 fstab 选项共用同一词)。
type AggregateEffects struct {
	mount  *MountOp
	xattrs XattrLister
}

// NewAggregateEffects 装配;依赖缺席是部署错误,typed 拒绝。
func NewAggregateEffects(ch EffectChannel, reader storage.MountTableReader, xattrs XattrLister) (*AggregateEffects, error) {
	mount, err := NewMountOpVia(ch, reader)
	if err != nil {
		return nil, err
	}
	if xattrs == nil {
		return nil, errs.E(errs.CodeInternal, "mergerfs: aggregate effects require the config xattr reader (the branch receipt cannot be read back without it)")
	}
	return &AggregateEffects{mount: mount, xattrs: xattrs}, nil
}

// CreateRedundant 实现域聚合效应端口:词形闸(布局词/分支表/挂载点/
// fsname)→ 挂载 → 读回认账 → 收据。收据 Members = xattr 读回的分支
// 路径(读回序);身份自证 = 挂载表 source 逐字等于请求 fsname。
func (f *AggregateEffects) CreateRedundant(ctx context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	if _, ok := storage.LayoutBackend(req.Layout); !ok || req.Layout != storage.LayoutMergerfsAgg {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mergerfs: layout %q is not %s", req.Layout, storage.LayoutMergerfsAgg),
			"field", "layout", "layout", req.Layout)
	}
	if len(req.Members) == 0 {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"mergerfs: aggregation requires branch directories", "field", "branches")
	}
	if !validMountPoint(req.MountPoint) {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mergerfs: mountpoint %q is not an absolute bounded path", req.MountPoint),
			"field", "mountPoint", "mountPoint", req.MountPoint)
	}
	if !ValidFSName(req.FSName) {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("mergerfs: fsname %q is outside the product identity word form", req.FSName),
			"field", "fsName", "fsName", req.FSName)
	}
	branches := append([]string(nil), req.Members...)
	if err := f.mount.Mount(ctx, branches, req.MountPoint, req.FSName); err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	// 读回半边一:挂载表 source 逐字等于 fsname(身份自证;Mount 已核,
	// 此处复读一次失败 = 挂载表读不出,UNCERTAIN——不盲结算,纪律 1/4)。
	res, err := f.mount.mounts.Observe(ctx, req.MountPoint)
	if err != nil || !res.Mounted || res.Entry.Source != req.FSName {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mergerfs: mount of %s landed but the identity read-back is unprovable (source %q); re-observe before any retry", req.MountPoint, res.Entry.Source),
			"mountpoint", req.MountPoint, "want", req.FSName)
	}
	// 读回半边二:分支表 xattr 读回(2026-10-07 实机形态 "<b0>=RW:<b1>=RW";
	// 生产身份的 xattr 可读性同轮 VM 实机钉死)。逐字覆盖请求全集:少一个
	// 分支 = 聚合与请求不符,UNCERTAIN(效应已发生,先观察)。
	cfg, err := ObserveConfig(ctx, f.xattrs, req.MountPoint)
	if err != nil {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("mergerfs: mount of %s landed but the branch table read-back failed; re-observe before any retry", req.MountPoint),
			"mountpoint", req.MountPoint, "cause", err.Error())
	}
	readBack := cfg.Branches()
	seen := make(map[string]bool, len(readBack))
	paths := make([]string, 0, len(readBack))
	for _, b := range readBack {
		seen[b.Path] = true
		paths = append(paths, b.Path)
	}
	for _, b := range branches {
		if !seen[b] {
			return storage.RedundantCreateReceipt{}, errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("mergerfs: branch %s is missing from the mounted aggregate's branch table %q; refusing to settle a partial aggregate", b, cfg.BranchesRaw),
				"mountpoint", req.MountPoint, "missing", b)
		}
	}
	return storage.RedundantCreateReceipt{
		Backend:         storage.BackendMergerfs,
		Layout:          req.Layout,
		BackendIdentity: req.FSName,
		DeviceRef:       strings.Join(branches, ":"),
		Members:         paths,
	}, nil
}

// 编译期钉:效应面满足域聚合端口,端口改形编译即红。
var _ storage.RedundantCreateEffect = (*AggregateEffects)(nil)
