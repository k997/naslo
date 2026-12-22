package hw

// sysfs 观察：只读的内核自有事实。ENOENT = 合法缺席（设备族没有该属性
// 不是错误）；缺席的计数保持 Unknown（nil），不填零、不推断健康。
// OBSERVE_ONLY：本文件没有任何触发 SMART 自检或写动作的能力，也永远
// 不得长出一种。

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strconv"
	"strings"
)

var (
	// sysfsReadFile 读一个 sysfs 属性（内核背书，快）。
	sysfsReadFile = os.ReadFile
	// sysfsReadLink 解析一个 sysfs 符号链接。
	sysfsReadLink = os.Readlink
	// sysfsStat 探测一个 sysfs 路径的存在性。
	sysfsStat = os.Stat
)

// sysfsBlockName 把 major:minor 设备号解析为内核设备名（"8:1" → "sda1"），
// 经世界可读的 /sys/dev/block 符号链接——无需 root、无需设备访问。
func sysfsBlockName(device string) (string, error) {
	target, err := sysfsReadLink("/sys/dev/block/" + device)
	if err != nil {
		return "", err
	}
	if target == "" {
		return "", fmt.Errorf("sysfs: empty /sys/dev/block/%s link", device)
	}
	return filepath.Base(target), nil
}

// ext4ErrorCount 读一个设备的 ext4 驱动错误计数：/sys/fs/ext4/<dev>/
// errors_count——自挂载以来见到的错误数（修复并重挂载会清零，这正是
// 修复后新鲜证据的来源）。世界可读 sysfs，无需 root。
func ext4ErrorCount(device string) (int64, error) {
	name, err := sysfsBlockName(device)
	if err != nil {
		return 0, err
	}
	raw, err := sysfsReadFile("/sys/fs/ext4/" + name + "/errors_count")
	if err != nil {
		return 0, err
	}
	v, err := strconv.ParseInt(strings.TrimSpace(string(raw)), 10, 64)
	if err != nil {
		return 0, fmt.Errorf("sysfs: unparseable errors_count %q for %s",
			truncate(string(raw), 32), device)
	}
	return v, nil
}

// ioErrorsMount 探测一个挂载的文件系统错误计数。v1 源只覆盖 ext4；其他
// 文件系统（xfs、btrfs、vfat、tmpfs…）不适用：该事实保持 Unknown，不记
// 错误、不填零。ext4 挂载的计数读不到是预期源的失败：调用方记录源错误
// 并降级 Coverage。
func (r *Real) ioErrorsMount(m *Mount) error {
	if m.Fstype != "ext4" {
		return nil
	}
	count, err := ext4ErrorCount(m.Device)
	if err != nil {
		return err
	}
	m.IOErrors = &count
	return nil
}

// ioerrCntPath 是磁盘的设备 I/O 错误计数属性（sd 族以十六进制渲染暴露它；
// 其他设备类型可能完全没有——合法缺席）。
func ioerrCntPath(name string) string {
	return "/sys/class/block/" + name + "/device/ioerr_cnt"
}

// probeDegradationSignals 把每个磁盘节点的一个计数读进观察（就地）。
// ENOENT 是缺席（计数保持 nil）；其他读失败或不可解析值记入
// DegradationErrs——计数保持 nil（Unknown），轴绝不猜。分区共享父盘的
// 计数：只读 type=disk 的节点。
func probeDegradationSignals(obs *Observation, nodes []DeviceNode) {
	for i := range nodes {
		if nodes[i].Type != "disk" {
			continue
		}
		raw, err := sysfsReadFile(ioerrCntPath(nodes[i].Name))
		switch {
		case err == nil:
			if v, perr := strconv.ParseInt(strings.TrimSpace(string(raw)), 0, 64); perr == nil {
				count := v
				nodes[i].IOErrCount = &count
			} else {
				obs.DegradationErrs = append(obs.DegradationErrs,
					fmt.Sprintf("%s: unparsable counter %q",
						ioerrCntPath(nodes[i].Name), strings.TrimSpace(string(raw))))
			}
		case errors.Is(err, fs.ErrNotExist):
			// 该设备族上缺席——合法的探测答案。
		default:
			obs.DegradationErrs = append(obs.DegradationErrs,
				fmt.Sprintf("%s: %v", ioerrCntPath(nodes[i].Name), err))
		}
	}
}

// deviceTransport 把块设备的 sysfs 落位翻译成传输层证据词（2026-10-21
// 设备分类裁决的硬件事实源；分类与准入路由在领域层，本包只报它看到的）：
//   - "virtio"：/sys/block/<name> 规范路径携带 virtio 段（virtio-blk 的
//     vd* 与 virtio-scsi 的 sd* 同形呈现——都是真实设备树条目）；
//   - "iscsi"/"usb"：路径携带对应段（iscsi_session / usb 总线段）；
//   - "nvme"：名字 nvme* 且路径非虚拟子系统（PCIe 本地）；
//     "nvme-fabric"：名字 nvme* 且路径经 nvme-subsystem/virtual（fabrics
//     远端盘）；
//   - "sata"：路径携带 ata 段（libata 主机适配器）；"sas"：sas 段；
//   - "mmc"：名字 mmcblk*；
//   - "none"：无 /sys/class/block/<name>/device 条目——虚拟块设备
//     （loop/dm/md/zram/ram/nbd 等坐在 /sys/devices/virtual，没有底层
//     物理设备）；
//   - "unknown"：有真实设备树条目但段匹配无命中——如实报告不可分类。
//
// 段匹配按路径段前缀判（"ata1"→sata、"usb1"→usb），不做裸子串——"sas"
// 不得吃进 "sata" 段。读失败（非 ENOENT）记 DegradationErrs 并答
// "unknown"（判不了不是判了没有）。
func deviceTransport(name string) (string, error) {
	target, err := sysfsReadLink("/sys/class/block/" + name)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			// 扫描中途设备消失——观察噪声，按无设备条目处理。
			return "none", nil
		}
		return "unknown", err
	}
	full := filepath.Clean("/sys/class/block/" + target)
	// device 条目缺席 = 虚拟块设备（无底层物理设备）。
	if _, err := sysfsStat(full + "/device"); err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "none", nil
		}
		return "unknown", err
	}
	segments := strings.Split(full, "/")
	isNVME := strings.HasPrefix(name, "nvme")
	virtualSubsystem := false
	for _, seg := range segments {
		switch {
		case seg == "nvme-subsystem" || seg == "virtual":
			virtualSubsystem = true
		}
	}
	if isNVME {
		if virtualSubsystem {
			return "nvme-fabric", nil
		}
		return "nvme", nil
	}
	for _, seg := range segments {
		switch {
		case strings.HasPrefix(seg, "iscsi"):
			return "iscsi", nil
		case strings.HasPrefix(seg, "usb"):
			return "usb", nil
		case strings.HasPrefix(seg, "virtio"):
			return "virtio", nil
		case strings.HasPrefix(seg, "ata"):
			return "sata", nil
		case seg == "sas" || strings.HasPrefix(seg, "sas"):
			return "sas", nil
		case strings.HasPrefix(seg, "mmc"):
			return "mmc", nil
		}
	}
	if strings.HasPrefix(name, "mmcblk") {
		return "mmc", nil
	}
	return "unknown", nil
}

// probeTransports 把每个磁盘节点的传输层证据词读进观察（就地）。本包不
// 做分类裁决——standard/advanced 的准入语义在领域层。
func probeTransports(obs *Observation, nodes []DeviceNode) {
	for i := range nodes {
		if nodes[i].Type != "disk" {
			continue
		}
		t, err := deviceTransport(nodes[i].Name)
		if err != nil {
			obs.DegradationErrs = append(obs.DegradationErrs,
				fmt.Sprintf("sysfs transport of %s: %v", nodes[i].Name, err))
		}
		nodes[i].Transport = t
	}
}
