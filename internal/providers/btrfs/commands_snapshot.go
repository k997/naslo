package btrfs

// commands_snapshot.go — 快照命令类(naslo-d3z.9):只读快照创建(效应)、
// 快照列表与 subvolume 探测(只读观察)。注册姿势与 commands_effect.go
// 同规(executil 编译期命令类;argv 白名单钉死;按类名幂等;工具缺席
// 跳过)。
//
// 纪律与词形出处(纪律 9;2026-10-08 特权容器 root 腿,Arch btrfs-progs
// v7.1 + 回环盘实建 single btrfs;逐字输出存本包 testdata/btrfs-
// snapshot-create.txt / btrfs-subvol-list-snaps.txt / btrfs-subvol-show.txt):
//   - subvolume snapshot -r <src> <dst>:只读快照是本面唯一创建词形——
//     历史读取的不可变性由内核只读旗标承担(实机 EROFS 形态 testdata
//     在案),可写快照词形(无 -r)在 argv 层不可表达;
//   - subvolume list -s <path>:快照子卷列表(otime 创建时刻列;实机
//     「ID 256 gen 9 cgen 9 top level 5 otime 2026-10-07 17:09:00 path
//     snapshot/snap-001」;空集 rc=0 空输出=合法空历史);
//   - subvolume show <path>:subvolume 探测(rc=0=是 subvolume;rc=1
//     「Not a Btrfs subvolume」/「not a btrfs filesystem」=可观察裁决,
//     不是观察失败);
//   - 创建类 CancelSafe=false:快照虽是元数据操作,创建中被杀的结局
//     (子卷是否已链接)不可自证——EXEC_UNCERTAIN,先重列,纪律 4/6;
//     预算与效应族同(10 分钟);观察类 CancelSafe=true、15 秒(与
//     commands.go 只读类同规)。

import (
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/executil"
)

// 命令类名(注册表键)。
const (
	ClassSubvolSnapshot  = "btrfs.subvolume.snapshot"
	ClassSubvolListSnaps = "btrfs.subvolume.list.snaps"
	ClassSubvolShow      = "btrfs.subvolume.show"
)

// validSnapshotPathArg 钉快照命令的路径参数词形:绝对、有界、无控制
// 字符(快照源/目标是挂载根与命名空间下路径,词形由引擎渲染;策略在
// 本地钉死,白名单外 spawn 之前拒绝)。
func validSnapshotPathArg(p string) error {
	switch {
	case p == "":
		return errors.New("path argument must be non-empty")
	case !strings.HasPrefix(p, "/"):
		return fmt.Errorf("path argument %q must be absolute", p)
	case len(p) > 4096:
		return errors.New("path argument exceeds the 4096-byte budget")
	case strings.ContainsAny(p, "\x00\r\n"):
		return errors.New("path argument must not carry control characters")
	}
	return nil
}

// validateSnapshotArgs 是创建类 argv 白名单策略:恰为
// [subvolume snapshot -r <src> <dst>]——可写快照/无 -r 词形不可表达,
// 额外旗标(-p/-i 等)不可表达。
func validateSnapshotArgs(args []string) error {
	if len(args) != 5 {
		return fmt.Errorf("argv must be [subvolume snapshot -r <src> <dst>], got %q", args)
	}
	if strings.Join(args[0:3], " ") != "subvolume snapshot -r" {
		return fmt.Errorf("argv must be [subvolume snapshot -r <src> <dst>], got %q", args)
	}
	if err := validSnapshotPathArg(args[3]); err != nil {
		return fmt.Errorf("snapshot source: %w", err)
	}
	if err := validSnapshotPathArg(args[4]); err != nil {
		return fmt.Errorf("snapshot destination: %w", err)
	}
	return nil
}

// RegisterSnapshotClasses 登记快照命令类(创建类=效应预算;两个观察类
// 与只读族同规)。按类名幂等;Btrfs 工具缺席跳过。
func RegisterSnapshotClasses(t Tools) []string {
	var registered []string
	reg := func(name string, timeout time.Duration, cancelSafe bool, args executil.ArgvPolicy) {
		if t.Btrfs == "" {
			return
		}
		if _, ok := executil.Lookup(name); ok {
			return
		}
		executil.Register(executil.Class{
			Name:       name,
			Bin:        t.Btrfs,
			Args:       args,
			Timeout:    timeout,
			CancelSafe: cancelSafe,
		})
		registered = append(registered, name)
	}
	reg(ClassSubvolSnapshot, 10*time.Minute, false, validateSnapshotArgs)
	reg(ClassSubvolListSnaps, 15*time.Second, true, func(args []string) error {
		if len(args) != 4 || strings.Join(args[0:3], " ") != "subvolume list -s" {
			return fmt.Errorf("argv must be [subvolume list -s <path>], got %q", args)
		}
		return validSnapshotPathArg(args[3])
	})
	reg(ClassSubvolShow, 15*time.Second, true, pathArgPolicy("subvolume", "show"))
	return registered
}
