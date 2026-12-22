package helper

// NFS 共享面的受控通道（naslo-6om78）：生产两进程形态下 Manager 非特权，
// /etc/exports.d 是 root:root 0755、exportfs -ra 需要 root——直做必然
// EACCES，产品 NFS 共享面必然不可用；而「放宽 /etc/exports.d 给 manager
// 写」正是 SMB 侧 naslo-lx95 专门关掉的攻击形状（root 消费的配置面交给
// 可攻破的非特权进程）。本族按 SMB 实例面先例把两件事做成受控动作：
//
//	nfs.exports.write   —— NAS 独占 exports 片段的内容门 + fd 锚定原子写；
//	nfs.exportfs.reload —— exportfs -ra 的钉死 argv 装载（ACK 不是证据）。
//
// 边界纪律（与 smb.config.write 逐条同源）：
//   - 落点注册期钉死：片段路径由部署在启用本族时给定，wire payload 没有
//     任何路径面（调用方零路径自由度）。
//   - 内容白名单：exports 片段是 root exportfs 消费的字节，门按 exports(5)
//     语法逐行钉形——注释行只允许 managed 标记词形、导出行必须是
//     `<绝对路径> <client(pattern(选项))…>`、客户端选项集是 nfs 渲染器
//     发射的封闭键集（rw|ro,sync,root_squash,no_subtree_check,secure 及
//     其固定顺序）。词表外一律 typed 拒绝；不猜、不清洗、不做转义。
//   - fd 锚定原子写 + 写后读回复核（writeFileAtomicSecure：逐组件
//     O_NOFOLLOW、同目录 temp→fsync→rename→fsync(dir)、读回逐字节比对）。
//   - 装载是钉死 argv（exportfs -ra）的效果交付型动作：观察到的退出码
//     原样交付，ACK 只是必要非充分条件（HOST-006 同族），结算归调用方
//     的三链观察。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"time"
)

// nfsExportfsReloadTimeout 是 exportfs -ra 的类预算（providers/nfs 的
// reloadTimeout 同值：逐条目解析并装进内核，30s 足够；慢 NFS 挂载不参与
// 装载）。
const nfsExportfsReloadTimeout = 30 * time.Second

// sha256Hex 是写回执里的内容摘要（读回复核之外的独立证据字段）。
func sha256Hex(data []byte) string {
	sum := sha256.Sum256(data)
	return hex.EncodeToString(sum[:])
}

// NFS 动作名（wire-stable）。
const (
	ActionNFSExportsWrite   = "nfs.exports.write"
	ActionNFSExportfsReload = "nfs.exportfs.reload"
)

// NFSExportfsReloadArgs 钉 exportfs 装载的 argv：恰 [-ra]（nfs-utils 的
// documented 调用形态；与 providers/nfs 的 ExportfsReloadArgs 逐字同形，
// 同一性由外部 parity 钉测对照）。
func NFSExportfsReloadArgs() []string { return []string{"-ra"} }

// maxNFSExportsBytes 是片段内容的字节预算：exports 是行式小文件，管理面
// 一次重写的合理上界（远小于请求帧 1 MiB 的 base64 膨胀后余量）。
const maxNFSExportsBytes = 1 << 18

// ReasonNFSExportsContentInvalid 是内容门的拒绝 token。
const ReasonNFSExportsContentInvalid = "NFS_EXPORTS_CONTENT_INVALID"

// ReasonNFSExportsDirty 标记片段已脏（写已落、读回不证或收尾不证）。
const ReasonNFSExportsDirty = "NFS_EXPORTS_DIRTY"

// nfsExportsClientOptions 是客户端选项的封闭词表（渲染器 baselineOptions
// 的发射集）。顺序固定：渲染器永远按此顺序发射，门按同一顺序核。
var nfsExportsClientOptions = []string{"sync", "root_squash", "no_subtree_check", "secure"}

// nfsManagedHeaderPrefix 是管理片段第一行的固定前缀（与 providers/nfs
// renderer 的 managedHeaderPrefix 逐字同源；parity 钉测对照）。
const nfsManagedHeaderPrefix = "# Managed by naslo (nfs provider). Do not edit: NAS-owned fragment. instance "

// NFSExportsTools 是本族注册期钉死的部署事实。
type NFSExportsTools struct {
	// FragmentPath 是 NAS 独占 exports 片段的绝对路径（部署给定；空 =
	// 本族不注册，诚实缺席）。
	FragmentPath string
	// ExportfsTool 是 exportfs 的绝对路径（空 = reload 动作不注册）。
	ExportfsTool string
	// Authority 是签名路径授权围栏的验签面（naslo-hdexl）：nfs.exports.write
	// 的每条导出路径必须被 Core 当前签发的 nfs.export token 覆盖。nil =
	// 部署未配置信任锚，写动作 fail-closed 拒绝（围栏缺席不是放行理由）。
	Authority *SharingAuthority
}

// NFSExportsPayload 是 nfs.exports.write 的 typed payload：内容沿 JSON
// base64 传输，落点注册期钉死（调用方零路径面）。AuthorityTokens 是 Core
// 签发的路径授权 token 集（Manager 经协调通道取得后原样透传；helper 验签）。
type NFSExportsPayload struct {
	Content []byte `json:"content"`
	// AuthorityTokens 只对 nfs.exports.write 有意义；reload 携带它是协议
	// 形状错误（装载动作消费片段文件，不消费授权材料）。
	AuthorityTokens []string `json:"authorityTokens,omitempty"`
}

// NFSExportsWriteResult 是写回执（读回复核通过后）。
type NFSExportsWriteResult struct {
	Path   string `json:"path"`
	Bytes  int    `json:"bytes"`
	SHA256 string `json:"sha256"`
}

// ValidateNFSExportsContent 是 nfs.exports.write 的内容白名单门。导出即
// 钉面：providers/nfs 的 parity 钉测消费同一函数（渲染器产物必须过门）。
//
// 接受的行形（逐行，按 exports(5)）：
//
//	空行 / 注释行：注释必须以 nfsManagedHeaderPrefix 开头（NAS 片段只有
//	渲染器的 managed header 注释；任何其他注释是词表外字节）；
//	导出行：`<绝对路径> <client> [<client>…]`，每条 client =
//	`<pattern>(<rw|ro>[,<option>]…)`，pattern 过 exports(5) 字符集，
//	选项必须是 baseline 四元组按固定顺序（渲染器发射形态）。
//
// 拒绝即 typed HELPER_GATE_REFUSED（reason 词表外 token）。
func ValidateNFSExportsContent(content []byte) error {
	refuse := func(format string, args ...any) error {
		return gateRefuse(ReasonNFSExportsContentInvalid, format, args...)
	}
	if len(content) == 0 || len(content) > maxNFSExportsBytes {
		return refuse("exports content of %d bytes is empty or over the %d byte budget", len(content), maxNFSExportsBytes)
	}
	if !strings.HasSuffix(string(content), "\n") {
		return refuse("exports content must end with a newline (the renderer always emits one line per entry)")
	}
	seenEntry := false
	for index, line := range strings.Split(strings.TrimSuffix(string(content), "\n"), "\n") {
		if line == "" {
			continue
		}
		if strings.HasPrefix(line, "#") {
			if !strings.HasPrefix(line, nfsManagedHeaderPrefix) && !nfsManagedBaselineLine(line) {
				return refuse("exports line %d is a comment outside the renderer's managed header vocabulary: %q",
					index+1, truncateSMBConfigLine(line))
			}
			continue
		}
		if err := validateNFSExportLine(line); err != nil {
			return refuse("exports line %d: %v", index+1, err)
		}
		seenEntry = true
	}
	if !seenEntry {
		return refuse("exports content carries no export line; an empty managed fragment is not a renderer emission")
	}
	return nil
}

// nfsManagedBaselineLine 认渲染器 managed header 的基线说明行（两行固定
// 文本，见 providers/nfs renderer 的 managedBaselineNote）。
func nfsManagedBaselineLine(line string) bool {
	switch line {
	case "# Every client spec carries the pinned baseline: sync, root_squash,",
		"# no_subtree_check, secure (reserved client ports).":
		return true
	}
	return false
}

// validateNFSExportLine 核一条导出行：路径形状 + 每条 client spec。
func validateNFSExportLine(line string) error {
	fields := strings.Fields(line)
	if len(fields) < 2 {
		return fmt.Errorf("an export line is `<absolute path> <client>(...)…`, got %q", truncateSMBConfigLine(line))
	}
	path := fields[0]
	if !strings.HasPrefix(path, "/") {
		return fmt.Errorf("export path %q is not absolute", truncateSMBConfigLine(path))
	}
	if filepath.Clean(path) != path || path == "/" {
		return fmt.Errorf("export path %q must be the clean absolute path and never the filesystem root", truncateSMBConfigLine(path))
	}
	if strings.ContainsAny(path, " \t\r\n\x00#(),") || strings.Contains(path, "..") {
		return fmt.Errorf("export path %q carries grammar structure or an escape", truncateSMBConfigLine(path))
	}
	for _, spec := range fields[1:] {
		if err := validateNFSClientSpec(spec); err != nil {
			return err
		}
	}
	return nil
}

// validateNFSClientSpec 核一条 `<pattern>(<opts>)`。
func validateNFSClientSpec(spec string) error {
	open := strings.IndexByte(spec, '(')
	if open <= 0 || !strings.HasSuffix(spec, ")") {
		return fmt.Errorf("client spec %q is not `pattern(options)`", truncateSMBConfigLine(spec))
	}
	pattern := spec[:open]
	opts := strings.Split(spec[open+1:len(spec)-1], ",")
	if err := validateNFSClientPattern(pattern); err != nil {
		return err
	}
	if len(opts) != len(nfsExportsClientOptions)+1 {
		return fmt.Errorf("client spec %q must carry exactly `<rw|ro>` plus the %d pinned baseline options", truncateSMBConfigLine(spec), len(nfsExportsClientOptions))
	}
	if opts[0] != "rw" && opts[0] != "ro" {
		return fmt.Errorf("client spec %q opens its option list with %q, want rw or ro", truncateSMBConfigLine(spec), opts[0])
	}
	for i, want := range nfsExportsClientOptions {
		if opts[i+1] != want {
			return fmt.Errorf("client spec %q option %d = %q, want the pinned baseline order %v", truncateSMBConfigLine(spec), i+1, opts[i+1], nfsExportsClientOptions)
		}
	}
	return nil
}

// validateNFSClientPattern 核客户端匹配 pattern 的字符集（exports(5) 的
// host-restriction 词汇：主机名/IP/CIDR/通配/@netgroup）。与 providers/nfs
// 的 validateClientPattern 同字符集（跨包不互 import，parity 钉测对照）。
func validateNFSClientPattern(p string) error {
	if p == "" || len(p) > 253 {
		return fmt.Errorf("client pattern must be 1..253 bytes")
	}
	if strings.HasPrefix(p, "-") {
		return fmt.Errorf("client pattern %q is flag-shaped", p)
	}
	for _, r := range p {
		switch {
		case r >= 'a' && r <= 'z', r >= 'A' && r <= 'Z', r >= '0' && r <= '9':
		case r == '.' || r == '_' || r == '@' || r == '*' || r == '?' ||
			r == '/' || r == ':' || r == '-':
		default:
			return fmt.Errorf("client pattern %q carries %q, outside the host-restriction alphabet", truncateSMBConfigLine(p), r)
		}
	}
	return nil
}

// RegisterNFSExportsFamily 登记 NFS 受控动作族。片段路径必须绝对且父目
// 录已存在（部署预建 /etc/exports.d）；工具缺席 = 对应动作不注册（诚实
// 缺席）。片段路径为空 = 整族不注册。
func (r *Registry) RegisterNFSExportsFamily(tools NFSExportsTools) ([]string, error) {
	if tools.FragmentPath == "" {
		return nil, nil
	}
	if !filepath.IsAbs(tools.FragmentPath) || filepath.Clean(tools.FragmentPath) != tools.FragmentPath {
		return nil, errsConfig(fmt.Sprintf("NFS exports fragment path %q must be a clean absolute path", tools.FragmentPath))
	}
	// 写根交叠守卫（naslo-pd0yf 同族；naslo-nyu2k 扩到完整消费面）：
	// 通用写面覆盖片段、/etc/exports 主文件或 /etc/exports.d 目录任一
	// = 内容白名单门被旁路（root exportfs 消费任意字节——自定义片段
	// 场景写根落在 /etc/exports.d 的兄弟位置时，file.write 可在 glob
	// 目录里落 evil.exports 被装载）。写根严格位于消费面之内不拒
	// （exportfs 只装载 *.exports 一层，子目录不递归）。片段父目录项
	// 不单列：父目录恒为片段祖先，旧片段检查已覆盖。fstab 族无此面：
	// validateFstabPayloadShape 钉死基名必须为 "fstab"，exportfs 的
	// 消费词形(/etc/exports、*.exports)到不了 fstab 族手里。
	fragment := tools.FragmentPath
	parent := filepath.Dir(fragment)
	for _, face := range []string{fragment, "/etc/exports", "/etc/exports.d"} {
		if err := refuseRootOverlapAncestor(r.writeRoots, face, "write", "nfs exports"); err != nil {
			return nil, err
		}
	}
	if info, err := os.Stat(parent); err != nil {
		// 父目录不可读/不是目录 = 部署词形残缺，boot 拒绝（不猜落点）。
		return nil, errsConfig(fmt.Sprintf("NFS exports directory %q is unusable: %v", parent, err))
	} else if !info.IsDir() {
		return nil, errsConfig(fmt.Sprintf("NFS exports directory %q is not a directory", parent))
	}

	register(r, TypedSpec[NFSExportsPayload]{
		Name: ActionNFSExportsWrite,
		Validate: func(p *NFSExportsPayload) error {
			if len(p.Content) == 0 {
				return gateRefuse(ReasonNFSExportsContentInvalid, "exports content is empty")
			}
			return nil
		},
		Gates: []func(*NFSExportsPayload) error{
			func(p *NFSExportsPayload) error { return ValidateNFSExportsContent(p.Content) },
			// 签名路径授权围栏（naslo-hdexl 约束①-④）：每条导出路径必须被
			// Core 当前签发的 nfs.export token 覆盖（验签+验窗+验范围+验
			// nonce+真实路径包含）。内容门只钉词形，本门钉权威——被攻破的
			// Manager 不能令 root exportfs 导出台账外的宿主目录。
			func(p *NFSExportsPayload) error {
				return tools.Authority.Verify(SharingScopeNFSExport,
					p.AuthorityTokens, nfsExportEntryPaths(p.Content))
			},
		},
		Plan: func(p *NFSExportsPayload) (effect, error) {
			content := append([]byte(nil), p.Content...)
			return effect{subject: fragment, direct: func(context.Context) (any, error) {
				res, werr := writeFileAtomicSecure([]string{parent}, fragment, content, 0o644)
				if werr != nil {
					return NFSExportsWriteResult{}, werr
				}
				sum := sha256Hex(content)
				return NFSExportsWriteResult{Path: res.Path, Bytes: res.Bytes, SHA256: sum}, nil
			}}, nil
		},
	})
	registered := []string{ActionNFSExportsWrite}

	if tool, err := resolveExportfsTool(tools.ExportfsTool); err != nil {
		return nil, err
	} else if tool != "" {
		register(r, TypedSpec[NFSExportsPayload]{
			Name: ActionNFSExportfsReload,
			Validate: func(p *NFSExportsPayload) error {
				if len(p.Content) != 0 || len(p.AuthorityTokens) != 0 {
					return gateRefuse(ReasonArgvRejected, "nfs.exportfs.reload takes no payload fields (argv is pinned at registration)")
				}
				return nil
			},
			Plan: func(*NFSExportsPayload) (effect, error) {
				return effect{subject: fragment, spawn: &spawnEffect{
					Tool:    tool,
					Args:    NFSExportfsReloadArgs(),
					Timeout: nfsExportfsReloadTimeout,
					Deliver: &deliverOutcome{UncertainOnSignal: true},
				}}, nil
			},
		})
		registered = append(registered, ActionNFSExportfsReload)
	}
	return registered, nil
}

// resolveExportfsTool 与 resolveTool 同形，但空路径 = 工具未点名（该动作
// 不注册，不是配置错误；其余字段的缺失判定归调用方）。
func resolveExportfsTool(path string) (string, error) {
	if path == "" {
		return "", nil
	}
	return resolveTool(path)
}

// refuseRootOverlapAncestor 拒绝「写根覆盖目标文件」的交叠（写根是目标
// 的祖先目录或等于目标）。与 refuseRootOverlap 同姿态，目标为单文件。
func refuseRootOverlapAncestor(roots []string, target, rootKind, targetKind string) error {
	cleanTarget := filepath.Clean(target)
	for _, root := range roots {
		cleanRoot := filepath.Clean(root)
		if cleanTarget == cleanRoot || strings.HasPrefix(cleanTarget, cleanRoot+string(filepath.Separator)) {
			return errsConfig(fmt.Sprintf(
				"the %s root %q covers the %s path %q: the generic write face would bypass the content whitelist gate (root exportfs consumes those bytes)", rootKind, cleanRoot, targetKind, cleanTarget))
		}
	}
	return nil
}
