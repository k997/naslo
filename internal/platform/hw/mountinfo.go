package hw

// mountinfo 与 statfs 观察：/proc/self/mountinfo 解析（含 \040 八进制反转义
// 与十进制展开的 major:minor 字段）、huge dev_t（st_dev 大位宽编码）解码、
// 每挂载点 statfs 容量事实。全部只读。

import (
	"fmt"
	"os"
	"strconv"
	"strings"
	"syscall"
)

// 观察 seam（与 lsblk 的 CommandRunner 同形同寿命规则）：进程启动时装上
// 生产值，仅包内测试替换。测试按序运行。
var (
	statfsFn        = syscall.Statfs
	readMountinfoFn = readMountinfo
	// statSourceFn 是匿名挂载行成员归属的源路径 stat 缝(naslo-2bot;
	// 跟随符号链接——/dev/disk/by-* 引用是指向真实节点的 symlink,归属按
	// 目标节点的 st_rdev,不是 symlink 自身)。仅包内测试替换。
	statSourceFn = os.Stat
)

// readMountinfo 解析 /proc/self/mountinfo（mount_id parent_id major:minor
// root mount_point mount_options [optional...] - fstype source super_options）。
// 单行畸形是结构化错误：整个源失败、Coverage 降级，绝不静默丢行装作没看见。
func readMountinfo() ([]Mount, error) {
	raw, err := os.ReadFile("/proc/self/mountinfo")
	if err != nil {
		return nil, fmt.Errorf("read mountinfo: %w", err)
	}
	return parseMountinfo(string(raw))
}

// parseMountinfo 解析 mountinfo 全文(测试经罐头文本直呼,不触真实 /proc)。
func parseMountinfo(raw string) ([]Mount, error) {
	var out []Mount
	for _, line := range strings.Split(raw, "\n") {
		if line == "" {
			continue
		}
		sep := strings.Index(line, " - ")
		if sep < 0 {
			return nil, fmt.Errorf("mountinfo line without separator: %q", truncate(line, 80))
		}
		head := strings.Fields(line[:sep])
		tail := strings.Fields(line[sep+3:])
		if len(head) < 6 || len(tail) < 2 {
			return nil, fmt.Errorf("mountinfo line malformed: %q", truncate(line, 80))
		}
		mountID, err1 := strconv.Atoi(head[0])
		parentID, err2 := strconv.Atoi(head[1])
		if err1 != nil || err2 != nil {
			return nil, fmt.Errorf("mountinfo ids malformed: %q", truncate(line, 80))
		}
		m := Mount{
			MountID: mountID, ParentID: parentID,
			Device: head[2], RootInFS: head[3], MountPoint: unescapeMountPath(head[4]),
			Fstype: tail[0],
			// Source 是超块段源路径(mountinfo "- <fstype> <source>" 的
			// source 原文):多设备文件系统(btrfs)的挂载行设备号字段是
			// 匿名 0:x,成员盘只出现在本字段上——匿名行成员归属的原始
			// 事实(naslo-2bot;VM 实测行形见 tests/vm/build/
			// destroy-redundant-vertical-*.log)。
			Source: tail[1],
		}
		for _, opt := range strings.Split(head[5], ",") {
			if opt == "ro" {
				m.ReadOnly = true
			}
		}
		for _, opt := range head[6:] {
			if strings.HasPrefix(opt, "shared:") || strings.HasPrefix(opt, "master:") {
				m.BindLike = true
			}
		}
		out = append(out, m)
	}
	return out, nil
}

// unescapeMountPath 反转内核在 mountinfo 路径字段里的 \040 风格八进制转义
// （空格 \040、制表 \011、换行 \012 等）。
func unescapeMountPath(p string) string {
	if !strings.Contains(p, "\\") {
		return p
	}
	var b strings.Builder
	for i := 0; i < len(p); i++ {
		if p[i] == '\\' && i+4 <= len(p) {
			if oct, err := strconv.ParseUint(p[i+1:i+4], 8, 8); err == nil {
				b.WriteByte(byte(oct))
				i += 3
				continue
			}
		}
		b.WriteByte(p[i])
	}
	return b.String()
}

// deviceNumber 把 st_dev 解码为内核 major:minor 拼写（lsblk MAJ:MIN 列与
// mountinfo 设备字段使用的形式）。Linux 的 huge dev_t 编码：8 位以下的
// minor 在 bits 0-7、9-20 位的 major 在 bits 8-19、扩展 minor 在 bits 20-31、
// 扩展 major 在 bits 32-51——大于 255 的 minor 与大于 4095 的 major 都能
// 完整往返，不得按旧的 16 位拼装截断。
func deviceNumber(dev uint64) string {
	major := (dev >> 8) & 0xfff
	major |= (dev >> 32) & ^uint64(0xfff)
	minor := dev & 0xff
	minor |= (dev >> 12) & ^uint64(0xff)
	return fmt.Sprintf("%d:%d", major, minor)
}

// DeviceOfPath 解析一个路径的属主设备（其所在文件系统的 major:minor）。
// 纯事实：上层用它做控制面/排除集判断（如 naslo-8h3），本包不做策略。
// 路径不存在是合法缺席（返回 fs.ErrNotExist 包裹错误）。
func DeviceOfPath(path string) (string, error) {
	st, err := os.Stat(path)
	if err != nil {
		return "", fmt.Errorf("stat %s: %w", path, err)
	}
	sys, ok := st.Sys().(*syscall.Stat_t)
	if !ok {
		return "", fmt.Errorf("stat %s: no stat_t", path)
	}
	return deviceNumber(sys.Dev), nil
}

// statfsMount 填充一个挂载的辅助 statfs 事实与完整容量/inode 事实
// （BytesTotal/Free/Avail 与 InodesTotal/Free）。报告非正块大小的文件系统
// 无法给出可靠字节投影——拒绝该事实而不是产出垃圾。
func (r *Real) statfsMount(m *Mount) error {
	var st syscall.Statfs_t
	if err := statfsFn(m.MountPoint, &st); err != nil {
		return err
	}
	m.FsidHint = fmt.Sprintf("%x-%x", st.Fsid.X__val[0], st.Fsid.X__val[1])
	if st.Flags&stReadOnly != 0 {
		m.ReadOnly = true
	}
	bsize := int64(st.Bsize)
	if bsize <= 0 {
		return fmt.Errorf("statfs: implausible block size %d on %s", bsize, m.MountPoint)
	}
	m.Space = &Space{
		BytesTotal:  int64(st.Blocks) * bsize,
		BytesFree:   int64(st.Bfree) * bsize,
		BytesAvail:  int64(st.Bavail) * bsize,
		InodesTotal: int64(st.Files),
		InodesFree:  int64(st.Ffree),
	}
	return nil
}

// stReadOnly 是 statfs(2) 的 ST_RDONLY 标志（linux syscall 包未导出）。
const stReadOnly = 0x1

func truncate(s string, n int) string {
	if len(s) <= n {
		return s
	}
	return s[:n] + "…"
}
