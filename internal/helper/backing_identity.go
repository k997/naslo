package helper

// backing_identity.go — backing 的路径身份观察与同一性判定
// (naslo-3k52v 重构:sameBackingIdentity 的核心抽为单一归属)。
//
// 两个消费面:
//  - 同刻两路径(sameBackingIdentity):既有语义原样——LIO 既有 backstore
//    的 udev_path 与请求 backing 是否同一对象;
//  - 同路径两时刻(nvmet/targetcli 的效应腿):「按路径校验→按路径产生
//    效应」的换靶检测——门期 EvalSymlinks==path 拒符号链接、形状门拒非
//    regular/非块设备,但效应把同一词形交给内核按路径重新解析(nvmet 写
//    configfs device_path 后 enable;targetcli 写 fd_dev_name/udev_path
//    后 enable)。效应内在写前与 enable 后各观察一次路径身份,两次不同
//    一对象 = 窗口内换靶,折 UNCERTAIN(效果不可证,先观察)。
//
// 诚实边界(yp2s 票面①同族极限):窗口内换出→内核 open 换靶→换回的攻击
// 不被检出(post-stat 看回原对象);本腿捕获「换了没换回」的漂移与任何
// 意外漂移,把攻击窗从「门→效应全程」收窄到「pre-stat→enable→post-stat
// 微窗」。configfs 根校验(checkNvmetRoot)拒绝普通目录,效应腿端到端钉
// 测归 tests/vm 实机轮;本文件语义由单测钉。

import (
	"fmt"
	"os"
	"syscall"
)

// backingID 是一次路径身份观察:块设备节点按 rdev 判同一,普通文件按
// (dev,ino[,btime]) 判同一(既有 sameBackingIdentity 的判定轴,加
// naslo-6tbiy 的 btime 复用感知半边)。
type backingID struct {
	dev     uint64
	ino     uint64
	rdev    uint64
	block   bool
	regular bool
	// btime 是 statx 诞生时间纳秒;0 = 文件系统不报(见 btime_linux.go 头注)。
	btime int64
}

// statBackingID 观察路径当下的身份(stat 跟随符号链接——换靶链接在此
// 解析到其目标)。
func statBackingID(path string) (backingID, error) {
	fi, err := os.Stat(path)
	if err != nil {
		return backingID{}, fmt.Errorf("stat %q: %w", path, err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return backingID{}, fmt.Errorf("stat %q has no Linux identity", path)
	}
	btime, _ := statxBtimePath(path)
	return backingID{
		dev:     st.Dev,
		ino:     st.Ino,
		rdev:    uint64(st.Rdev),
		block:   fi.Mode()&os.ModeDevice != 0 && fi.Mode()&os.ModeCharDevice == 0,
		regular: fi.Mode().IsRegular(),
		btime:   btime,
	}, nil
}

// same 报告两次身份观察是否同一对象:块性不同 = 不同;块设备比 rdev;
// 普通文件比 (dev,ino),两侧都有 btime 时还必须相等(ext4 同号复用的
// 换入对象在此折为不同,naslo-6tbiy);既非 regular 又非 block 的形状
// 不参与同一性判定(错误上抛,调用方按各自语境折 typed 拒绝或 UNCERTAIN)。
func (a backingID) same(b backingID) (bool, error) {
	if a.block != b.block {
		return false, nil
	}
	if a.block {
		return a.rdev == b.rdev, nil
	}
	if !a.regular || !b.regular {
		return false, fmt.Errorf("backing is not a regular file or block device")
	}
	if a.dev != b.dev || a.ino != b.ino {
		return false, nil
	}
	if a.btime != 0 && b.btime != 0 && a.btime != b.btime {
		return false, nil
	}
	return true, nil
}
