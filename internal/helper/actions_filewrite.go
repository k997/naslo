package helper

// 受控文件写动作族：v1 开放的第三族。受控 = 受限目录白名单 + fd 锚定的
// 原子写（tmp + fsync + rename）+ 写后必读回复核。白名单外的任何路径、
// 符号链接组件、group/world 可写的目录链都 typed 拒绝；本族不 spawn
// 子进程，直做进程内文件操作。
//
// 缺席父目录（naslo-t55k）：门只放行白名单内的路径；受控动作通过锚定的
// 目录 fd 以 0755 创建缺席父目录（非组写下界 + 消费方守护进程可读，见
// createdDirMode 注记），再相对同一 fd 原子写入——DHCP drop-in 的
// <.network>.d、回退脚本目录等「部署未预建」形状仍由动作闭合。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
)

// 动作名（wire-stable）。
const ActionFileWrite = "file.write"

const (
	// defaultFileMode 是未声明 mode 时的文件位。
	defaultFileMode = 0o600
	// maxWriteContentBytes 是单次写入内容上限：请求帧 1 MiB 扣除信封
	// 与 base64 膨胀的保守预算（内容沿 JSON base64 传输）。
	maxWriteContentBytes = 1 << 19
)

// FileWritePayload 是 file.write 的 typed payload。Content 沿 JSON base64
// 传输；Mode 缺省 0600，group/world 位被拒绝。
type FileWritePayload struct {
	Path    string `json:"path"`
	Content []byte `json:"content"`
	Mode    uint32 `json:"mode,omitempty"`
}

// FileWriteResult 是成功写回执：落盘路径与字节数（读回复核通过后）。
type FileWriteResult struct {
	Path  string `json:"path"`
	Bytes int    `json:"bytes"`
}

// RegisterFileWriteFamily 登记 file.write。roots 是受限目录白名单：全部
// 必须是绝对路径（相对即配置错误，boot 拒绝）。空白名单 = 本动作不注册
// （边界陈述保持诚实：这台 helper 不做文件写）。任一根与 fstab 族根交叠
// （本根是某 fstab 根的祖先或相等）也是配置错误：通用写面会触到 fstab
// 本体与其 .naslo-*.bak 备份、绕过 fstab 族的摘要 CAS+备份先行纪律——
// typed HELPER_CONFIG_INVALID 拒绝（naslo-d1a 项6 的注册期裁决）。任一根
// 覆盖 rollback 族根同理拒绝（naslo-ahx4）：写面能覆写回退脚本
// <rollback-root>/<digest>.sh，重开「任意脚本字节 → 定时单元以 root
// 执行」的组合面，词表门被旁路。
func (r *Registry) RegisterFileWriteFamily(roots []string) ([]string, error) {
	if len(roots) == 0 {
		return nil, nil
	}
	cleaned := make([]string, 0, len(roots))
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			return nil, errsConfig(fmt.Sprintf("write root %q must be an absolute path", root))
		}
		cleaned = append(cleaned, filepath.Clean(root))
	}
	if err := refuseRootOverlap(cleaned, r.fstabRoots, "write", "fstab"); err != nil {
		return nil, err
	}
	if err := refuseRootOverlap(cleaned, r.rollbackRoots, "write", "rollback"); err != nil {
		return nil, err
	}
	if err := refuseRootOverlap(cleaned, r.smbRoots, "write", "smb"); err != nil {
		return nil, err
	}
	r.writeRoots = append(r.writeRoots, cleaned...)
	register(r, TypedSpec[FileWritePayload]{
		Name: ActionFileWrite,
		Validate: func(p *FileWritePayload) error {
			return p.validate()
		},
		Gates: []func(*FileWritePayload) error{
			func(p *FileWritePayload) error { return gateWritePath(cleaned, p.Path) },
		},
		Plan: func(p *FileWritePayload) (effect, error) {
			return effect{
				// 主体入审计行（naslo-33pu）：写了哪个文件，取证面从
				// 目标路径回答（内容不落审计的纪律不变）。
				subject: p.Path,
				direct: func(context.Context) (any, error) {
					return writeFileAtomicSecure(cleaned, p.Path, p.Content, p.Mode)
				},
			}, nil
		},
	})
	return []string{ActionFileWrite}, nil
}

// validate 是 payload 词形/位校验。
func (p *FileWritePayload) validate() error {
	if err := validateMountPath(p.Path, "path"); err != nil {
		return err
	}
	if len(p.Content) > maxWriteContentBytes {
		return gateRefuse(ReasonWriteFailed,
			"content of %d bytes exceeds the %d byte budget", len(p.Content), maxWriteContentBytes)
	}
	if p.Mode == 0 {
		p.Mode = defaultFileMode
	}
	if p.Mode&^0o777 != 0 {
		return gateRefuse(ReasonModeUnsafe, "mode %#o is outside the permission bits", p.Mode)
	}
	if p.Mode&0o022 != 0 {
		return gateRefuse(ReasonModeUnsafe, "mode %#o is group/world writable", p.Mode)
	}
	return nil
}

// gateWritePath 是白名单门：目标必须严格落在一个受限根内，且根→父目录
// 的整条链上每个「已存在」的成员都必须是受保护的真实目录——符号链接逃
// 逸、group/world 可写成员全部 typed 拒绝；缺席的成员（含白名单根自身）
// 放行。生产 effect 再从文件系统根逐段以 no-follow 目录 fd 打开并创建
// 缺席目录，所有落盘与复核都相对已锚定的父目录执行。末段允许缺席
// （rename 落盘创建）或普通文件（覆盖）。
func gateWritePath(roots []string, rawPath string) error {
	target := filepath.Clean(rawPath)
	matched := ""
	for _, root := range roots {
		if target == root || strings.HasPrefix(target, root+string(filepath.Separator)) {
			if target == root {
				return gateRefuse(ReasonPathNotInAllowedRoot,
					"path %q is the allowed root itself; writes land strictly inside", rawPath)
			}
			matched = root
			break
		}
	}
	if matched == "" {
		return gateRefuse(ReasonPathNotInAllowedRoot,
			"path %q is outside every allowed write root", rawPath)
	}
	rel, err := filepath.Rel(matched, target)
	if err != nil {
		return gateRefuse(ReasonPathNotInAllowedRoot, "path %q cannot be resolved under root %q", rawPath, matched)
	}
	// 检查根自身与根→目标的每个成员：根是白名单的声明主体，同样是
	// "受限目录"纪律的适用对象（符号链接/group/world 可写即失格）。
	check := func(path string, last bool) error {
		fi, lstatErr := os.Lstat(path)
		if lstatErr != nil {
			if errors.Is(lstatErr, os.ErrNotExist) {
				if last {
					return nil // 末段缺席：rename 落盘即创建
				}
				return nil // 中段/根缺席：受控动作内 0750 创建，创建后全链复验
			}
			return gateRefuse(ReasonStateUnreadable, "path %q state unreadable: %v", path, lstatErr)
		}
		if fi.Mode()&os.ModeSymlink != 0 {
			return gateRefuse(ReasonPathSymlink,
				"path component %q is a symlink; refusing to follow it out of the allowed root", path)
		}
		if last {
			if !fi.Mode().IsRegular() {
				return gateRefuse(ReasonPathNotRegularFile,
					"target %q exists and is not a regular file", path)
			}
			return nil
		}
		if !fi.IsDir() {
			return gateRefuse(ReasonPathNotRegularFile,
				"path component %q is not a directory", path)
		}
		if fi.Mode().Perm()&0o022 != 0 {
			return gateRefuse(ReasonRootUnprotected,
				"directory %q is group/world writable", path)
		}
		return nil
	}
	if err := check(matched, false); err != nil {
		return err
	}
	parts := strings.Split(rel, string(filepath.Separator))
	cur := matched
	for i, part := range parts {
		cur = filepath.Join(cur, part)
		if err := check(cur, i == len(parts)-1); err != nil {
			return err
		}
	}
	return nil
}

// createdDirMode 是受控写为缺席父目录创建的目录位：gateWritePath 链保护
// 纪律的下界（非组写/非他者写；umask 只会收窄、不会放宽它）+ 消费方可读
// 位——受控写的目录是内容的寻址面，读它的往往不是 root（systemd-networkd
// 以 systemd-network 用户读 drop-in；naslo-t55k 实机钉死：0750 目录使
// drop-in 被 networkd 静默无视，root 手写 0755/0644 立即生效）。故取
// 0755 而非 0750；机密面（回退产物根）的 0750 root:naslo 由部署
// （install.sh）预建兜住，受控创建只是部署缺席时的兜底形状。
const createdDirMode = 0o755

// beforeCreateWriteDir is the parent-creation failure seam. The Linux effect
// still creates directories with mkdirat relative to an anchored fd; this
// hook only lets tests pin the typed failure path without substituting a
// path-based filesystem operation.
var beforeCreateWriteDir = func(string) error { return nil }

// 注（naslo-75w6）：包内曾并存一条路径版原子写实现（writeFileAtomic +
// readBack/syncDir seam，同目录 rename、无 O_NOFOLLOW/属主纪律），生产
// 写路径全部走 fd 锚定的 writeFileAtomicSecure，前者仅测试消费——已连同
// 其 seam 删除，测试改钉 secure 实现（beforeCreateWriteDir/
// writeDirOwnerEUID 既有注入面）。新的文件写一律走 secure 实现，不再
// 引入按路径解析目录组件的写形状（TOCTOU 依据见 actions_fstab_test.go
// 的 naslo-2q1x 钉测）。
