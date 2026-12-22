package helper

// fstab 内容编辑器(naslo-te0,docs/lessons/storage.md §8、
// docs/architecture.md §4.3"只修改理解的部分,保留未知配置"):纯函数,
// 零 IO——输入当前文本,输出新文本。落盘由 fstab 动作族经本包动作面
// 执行(备份先行 + 原子写 + 读回复核)。
//
// 局部性纪律(逐条钉在实现里):
//   - 一行只有"完全理解"才算 managed:六个空白分隔字段(dump/pass 为
//     十进制数字)、字段经八进制转义可无损解码、且按本文件的渲染器
//     写回后与原文逐字节相等。不满足任一条件(注释、空行、字段数
//     异常、未知选项语法、怪异转义)的行是 opaque——原样保留字节,
//     永不重写(旧仓 fixture 教训:保留未知行 = 保留其字节形态)。
//   - 编辑只发生在目标行:fstab.add 按 mountpoint 命中单行,替换
//     device/fsType/options 三个字段,原行保留 dump/pass 与行位置;
//     目标 mountpoint 命中多行 → typed 拒绝(歧义不猜,§4.1)。
//   - fstab.remove 按 (device, mountpoint) 双字段精确命中删除整行,
//     不触碰任何其它行;无命中 = 幂等 no-op。
//   - 空操作(新内容与原文逐字节相等)不产变更:changed=false,
//     调用方不落备份、不动文件。

import (
	"crypto/sha256"
	"encoding/hex"
	"regexp"
	"strings"
)

// 稳定的 fstab 族 reason token(Details["reason"],与 mount 族同一词汇风格)。
const (
	// ReasonFstabFSTypeUnknown:文件系统类型在 fstab 封闭词表之外。
	ReasonFstabFSTypeUnknown = "FSTAB_FS_TYPE_UNKNOWN"
	// ReasonFstabOptionUnknown:挂载选项在封闭词表之外。
	ReasonFstabOptionUnknown = "FSTAB_OPTION_UNKNOWN"
	// ReasonFstabFieldUnsafe:字段形状不安全(空、控制字符、选项注入字符)。
	ReasonFstabFieldUnsafe = "FSTAB_FIELD_UNSAFE"
	// ReasonFstabTargetAmbiguous:目标 mountpoint 命中多条 managed 行,
	// 无法局部编辑——拒绝,留给用户裁决。
	ReasonFstabTargetAmbiguous = "FSTAB_TARGET_AMBIGUOUS"
)

// fstabFSTypeVocabulary 是 fstab 条目的文件系统类型封闭词表。不含 zfs
// (zfs 由后端盲挂管理,见 mountvocab.go——盲挂词表与 fstab 词表相互
// 独立:fstab 词表定义"可持久化的类型",盲挂词表定义"禁止由 NAS 落盘
// 的挂载方式"),也不含空串(fstab 要求显式类型,没有"自动探测"一栏)。
var fstabFSTypeVocabulary = []string{
	"ext4", "xfs", "btrfs", "vfat", "exfat", "ntfs3", "swap",
	"nfs", "nfs4", "cifs", "tmpfs", "fuse.mergerfs",
}

// FstabFSTypeAllowed 报告类型是否在 fstab 封闭词表内(领域侧共用判定)。
func FstabFSTypeAllowed(fsType string) bool {
	for _, allowed := range fstabFSTypeVocabulary {
		if fsType == allowed {
			return true
		}
	}
	return false
}

// fstabOptionBareVocabulary 是允许裸写的挂载选项旗标。
//
// allow_other / default_permissions 是 fuse.mergerfs 聚合挂载的产品旗标
// (naslo-bene,2026-10-16 VM 实机 fstab 装载验证:fstab 选项段携带
// allow_other 的 fuse.mergerfs 行经 mount(8) 成功装载,日志
// tests/vm/build/mergerfs-vertical-20261016-202554.log 腿4)。词表是注入
// 安全面,不是逐类型语义面(uid= 对 ext4 同样是词表内的无意义)——选项与
// 类型的组合语义由创建链的产品词形保证。
var fstabOptionBareVocabulary = []string{
	"defaults", "ro", "rw", "sync", "async", "dirsync", "noatime",
	"nodiratime", "relatime", "strictatime", "nosuid", "nodev",
	"noexec", "nosymfollow", "noauto", "nofail", "users", "user",
	"owner", "group", "exec", "soft", "hard",
	"allow_other", "default_permissions",
}

// fstabOptionNumericKeys 是允许 key=<数字> 形式的选项键(数字形态由
// 值正则钉死);fstabOptionWordKeys 是允许 key=<封闭词形> 的选项键
// (值是产品铸造的标识词);fstabOptionEnumValues 是允许 key=<枚举值>
// 的选项键。
// 扩表是代码变更——凭据类选项(credentials=、username=)刻意不在词表内:
// fstab 明文保存凭据不是产品能力,凭据落 0600 凭据文件。
var (
	fstabOptionNumericKeys = map[string]string{
		"uid": `^[0-9]+$`, "gid": `^[0-9]+$`,
		"umask": `^[0-7]{1,4}$`, "mode": `^[0-7]{1,4}$`,
		"file_mode": `^[0-7]{1,4}$`, "dir_mode": `^[0-7]{1,4}$`,
		"fmask": `^[0-7]{1,4}$`, "dmask": `^[0-7]{1,4}$`,
		"rsize": `^[0-9]+$`, "wsize": `^[0-9]+$`,
	}
	// fstabOptionWordKeys 是允许 key=<封闭词形> 的选项键(值是产品铸造
	// 的标识词,不是数字也不是枚举)。fsname 是 fuse.mergerfs 聚合挂载的
	// 产品身份(naslo-bene,2026-10-16 VM 实机 fstab 装载验证:fstab 行
	// `<branches> <mp> fuse.mergerfs …fsname=<身份>… 0 0` 经 mount(8)
	// 装载成功,挂载表 source 随之换写为该词;日志
	// mergerfs-vertical-20261016-202554.log 腿4)。值词形与 providers/
	// mergerfs ValidFSName 同源独立拼写(跨包不互 import):小写字母/数字
	// 开头,字符集 [a-z0-9-],8..64 字节——fstab/mountinfo 空白生态的敌意
	// 字符全部排除,任意客户端词形(大写/空白/符号)不进词表。
	fstabOptionWordKeys = map[string]string{
		"fsname": `^[a-z0-9][a-z0-9-]{7,63}$`,
	}
	fstabOptionEnumValues = map[string][]string{
		"proto":     {"tcp", "udp"},
		"vers":      {"3", "3.0", "3.1", "4", "4.0", "4.1", "4.2"},
		"nfsvers":   {"3", "3.0", "3.1", "4", "4.0", "4.1", "4.2"},
		"iocharset": {"utf8", "utf-8"},
	}
)

// FstabOptionAllowed 报告一个选项是否在封闭词表内:裸旗标,或
// 白名单 key=value(数字/枚举/封闭词形三类,键与值形态都封闭)。含 '='
// 以外注入字符、空白、控制字符的选项一律拒绝(与 mount 族同一保守姿态)。
func FstabOptionAllowed(opt string) bool {
	if opt == "" || strings.ContainsAny(opt, "\x00 \t") {
		return false
	}
	for i := 0; i < len(opt); i++ {
		if opt[i] < 0x20 || opt[i] == 0x7f {
			return false
		}
	}
	if strings.HasPrefix(opt, "-") {
		return false // argv 选项伪装在词表层就被挡
	}
	for _, allowed := range fstabOptionBareVocabulary {
		if opt == allowed {
			return true
		}
	}
	key, value, ok := strings.Cut(opt, "=")
	if !ok {
		return false
	}
	if pattern, numeric := fstabOptionNumericKeys[key]; numeric {
		matched, err := regexp.MatchString(pattern, value)
		return err == nil && matched
	}
	if pattern, word := fstabOptionWordKeys[key]; word {
		matched, err := regexp.MatchString(pattern, value)
		return err == nil && matched
	}
	for _, allowed := range fstabOptionEnumValues[key] {
		if value == allowed {
			return true
		}
	}
	return false
}

// FstabEntry 是一条被完全理解的 fstab 行的六字段(fstab(5) 顺序)。
// Options 是逗号拆分的选项 token;Dump/Pass 是十进制数字串。
type FstabEntry struct {
	Device     string
	MountPoint string
	FSType     string
	Options    []string
	Dump       string
	Pass       string
}

// fstabLine 是内容里的一行原文。managed 行额外带解析出的字段;opaque
// 行(注释、空行、形状异常行)只有 raw——它们逐字节保留,永不参与编辑。
type fstabLine struct {
	raw     string
	managed bool
	entry   FstabEntry
}

// parseFstab 把内容切成行序列,并标注每行是否 managed。行边界按 '\n'
// 切;trailingNewline 记录内容是否以换行收尾(影响追加与渲染)。
func parseFstab(content string) (lines []fstabLine, trailingNewline bool) {
	trailingNewline = strings.HasSuffix(content, "\n")
	body := strings.TrimSuffix(content, "\n")
	if body == "" {
		if trailingNewline {
			return []fstabLine{{raw: ""}}, true
		}
		return []fstabLine{{raw: ""}}, false
	}
	for _, raw := range strings.Split(body, "\n") {
		lines = append(lines, fstabLine{raw: raw, entry: FstabEntry{}})
	}
	for i := range lines {
		if entry, ok := parseFstabManagedLine(lines[i].raw); ok {
			lines[i].managed = true
			lines[i].entry = entry
		}
	}
	return lines, trailingNewline
}

// parseFstabManagedLine 判定一行是否被完全理解,并解析六字段。判定
// 采用逐字节往返验证:unescape → 词表校验 → 重新渲染,渲染结果必须
// 与原文逐字节相等。任何不满足的形态(注释 '#'、字段数 ≠ 6、非十进制
// dump/pass、无法往返的转义)都是 opaque。
func parseFstabManagedLine(raw string) (FstabEntry, bool) {
	trimmed := strings.TrimSpace(raw)
	if trimmed == "" || strings.HasPrefix(trimmed, "#") {
		return FstabEntry{}, false
	}
	fields := strings.Fields(raw)
	if len(fields) != 6 {
		return FstabEntry{}, false
	}
	entry := FstabEntry{
		Device:     unescapeMountinfo(fields[0]),
		MountPoint: unescapeMountinfo(fields[1]),
		FSType:     unescapeMountinfo(fields[2]),
		Dump:       fields[4],
		Pass:       fields[5],
	}
	for _, opt := range strings.Split(fields[3], ",") {
		if !FstabOptionAllowed(opt) {
			return FstabEntry{}, false
		}
		entry.Options = append(entry.Options, opt)
	}
	if !isDecimalDigits(entry.Dump) || !isDecimalDigits(entry.Pass) {
		return FstabEntry{}, false
	}
	if !FstabFSTypeAllowed(entry.FSType) {
		return FstabEntry{}, false
	}
	// 逐字节往返:只有本文件的渲染器能原样写回的行才是 managed。
	if renderFstabLine(entry) != raw {
		return FstabEntry{}, false
	}
	return entry, true
}

// renderFstabLine 按 fstab(5) 字段顺序渲染一条 managed 行(不含换行)。
func renderFstabLine(e FstabEntry) string {
	return strings.Join([]string{
		escapeFstabField(e.Device),
		escapeFstabField(e.MountPoint),
		escapeFstabField(e.FSType),
		strings.Join(e.Options, ","),
		e.Dump,
		e.Pass,
	}, " ")
}

// escapeFstabField 对字段的空白与控制字符做八进制转义(与
// unescapeMountinfo 互逆,覆盖 fstab 生态实际出现的四个字符)。
func escapeFstabField(s string) string {
	if !strings.ContainsAny(s, " \t\n\\") {
		return s
	}
	var b strings.Builder
	for i := 0; i < len(s); i++ {
		switch s[i] {
		case ' ':
			b.WriteString(`\040`)
		case '\t':
			b.WriteString(`\011`)
		case '\n':
			b.WriteString(`\012`)
		case '\\':
			b.WriteString(`\134`)
		default:
			b.WriteByte(s[i])
		}
	}
	return b.String()
}

// isDecimalDigits 判定非空且全为 0-9。
func isDecimalDigits(s string) bool {
	if s == "" {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// renderFstab 把行序列拼回内容字符串。
func renderFstab(lines []fstabLine, trailingNewline bool) string {
	raws := make([]string, len(lines))
	for i, l := range lines {
		raws[i] = l.raw
	}
	out := strings.Join(raws, "\n")
	if trailingNewline {
		out += "\n"
	}
	return out
}

// FstabAdd 把 entry 落入 content:目标 mountpoint 已有 managed 行 →
// 局部替换该行的 device/fsType/options(dump/pass 保留,行位置保留);
// 没有 → 追加规范新行。逐字节往返性保证所有未命中行(含注释与未知
// 行)原样保留。返回 (新内容, 是否发生改动)。语义与 FstabAdd 完全
// 一致的重复调用幂等:第二次 changed=false。
func FstabAdd(content string, entry FstabEntry) (string, bool, error) {
	if err := ValidateFstabEntry(entry); err != nil {
		return "", false, err
	}
	// 默认落盘值与 ValidateFstabEntry 的"空 = 0"语义对齐(渲染前归一)。
	if entry.Dump == "" {
		entry.Dump = "0"
	}
	if entry.Pass == "" {
		entry.Pass = "0"
	}
	lines, trailing := parseFstab(content)
	targets := []int{}
	for i, l := range lines {
		if l.managed && l.entry.MountPoint == entry.MountPoint {
			targets = append(targets, i)
		}
	}
	switch len(targets) {
	case 0:
		// 追加:空内容直接成行;有内容则接在既有行之后,保留其字节形态。
		if len(lines) == 1 && lines[0].raw == "" && !trailing {
			return renderFstab([]fstabLine{{raw: renderFstabLine(entry)}}, true), true, nil
		}
		lines = append(lines, fstabLine{raw: renderFstabLine(entry)})
		return renderFstab(lines, true), true, nil
	case 1:
		target := lines[targets[0]]
		edited := entry
		// 局部编辑:本调用只声明 device/fsType/options;dump/pass
		// 是目标行既有字段,原样保留(只修改理解的部分)。
		edited.Dump = target.entry.Dump
		edited.Pass = target.entry.Pass
		rendered := renderFstabLine(edited)
		if rendered == target.raw {
			return content, false, nil // 已是目标形态:零改动
		}
		lines[targets[0]].raw = rendered
		return renderFstab(lines, trailing), true, nil
	default:
		return "", false, fstabRefuse(ReasonFstabTargetAmbiguous,
			"mount point %q appears in %d fstab lines; local editing refuses to guess", entry.MountPoint, len(targets))
	}
}

// FstabRemove 删除 device 与 mountPoint 双字段同时精确命中的 managed
// 行(整行删除,其余行逐字节保留)。无命中 = 幂等 no-op(changed=false)。
// device/mountPoint 的词形与 entry 同源校验(空/相对路径拒绝)。
func FstabRemove(content, device, mountPoint string) (string, bool, error) {
	if err := validateFstabRefs(device, mountPoint); err != nil {
		return "", false, err
	}
	lines, trailing := parseFstab(content)
	kept := make([]fstabLine, 0, len(lines))
	removed := 0
	for _, l := range lines {
		if l.managed && l.entry.Device == device && l.entry.MountPoint == mountPoint {
			removed++
			continue
		}
		kept = append(kept, l)
	}
	if removed == 0 {
		return content, false, nil
	}
	return renderFstab(kept, trailing), true, nil
}

// FstabEntries 是内容里全部 managed 行的只读投影(文件顺序;opaque
// 行——注释、空行、未知形态——不出现)。消费方:recovery 卸载资源
// 盘点(naslo-so9.4)需要"这个 fstab 里现在有哪些可判定的条目",判定
// 词表必须与编辑面同源,不在第二处重写解析。FstabEntry 是解码后的
// 值形态(八进制转义已还原);本函数零 IO、零写入。
func FstabEntries(content string) []FstabEntry {
	lines, _ := parseFstab(content)
	var out []FstabEntry
	for _, l := range lines {
		if l.managed {
			out = append(out, l.entry)
		}
	}
	return out
}

// FstabHash 是内容的 sha256 十六进制摘要——fstab 动作族的乐观并发
// 前置条件(expectedHash):落盘前 helper 重读文件并比对摘要,内容已
// 变 = 拒绝(§4.3:拒绝旧提交,不盲写)。
func FstabHash(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// ValidateFstabEntry 校验一条拟落盘 fstab 条目的字段形状:device 与
// mountpoint 是绝对路径且无空白/控制字符;fsType 在封闭词表内且不在
// 盲挂词表内(zfs 等禁止落盘——落盘即驱动后端盲挂,两侧同源词表);
// options 逐项过封闭词表;dump/pass 是十进制数字(空 = 默认 "0")。
func ValidateFstabEntry(entry FstabEntry) error {
	if err := validateFstabRefs(entry.Device, entry.MountPoint); err != nil {
		return err
	}
	// 先于词表成员判定:盲挂类型给出专用 reason(语义比"词表外"更准),
	// 两侧(领域/helper)共享同一词表 helper.BlindMountFSTypes。
	if BlindMountForbidden(entry.FSType) {
		return fstabRefuse(ReasonBlindMountForbidden,
			"fstab fsType %q is blind-mount forbidden (mounted by its backend, it would shadow the target)", entry.FSType)
	}
	if !FstabFSTypeAllowed(entry.FSType) {
		return fstabRefuse(ReasonFstabFSTypeUnknown,
			"fstab fsType %q is outside the closed vocabulary", entry.FSType)
	}
	if len(entry.Options) == 0 {
		// 规范形态要求显式选项:空选项字段无法与 fstab(5) 语法无损
		// 往返("-" 与空字段都不在受控词表内),拒绝而不是发明写法。
		return fstabRefuse(ReasonFstabOptionUnknown,
			"fstab entry needs at least one option (e.g. \"defaults\")")
	}
	for _, opt := range entry.Options {
		if !FstabOptionAllowed(opt) {
			return fstabRefuse(ReasonFstabOptionUnknown,
				"fstab option %q is outside the closed vocabulary", opt)
		}
	}
	if entry.Dump == "" {
		entry.Dump = "0"
	}
	if entry.Pass == "" {
		entry.Pass = "0"
	}
	if !isDecimalDigits(entry.Dump) || !isDecimalDigits(entry.Pass) {
		return fstabRefuse(ReasonFstabFieldUnsafe,
			"fstab dump/pass must be decimal digits, got %q/%q", entry.Dump, entry.Pass)
	}
	return nil
}

// validateFstabRefs 是 device/mountPoint 的词形门:两者都必须是绝对
// 路径,拒绝空串、空白与控制字符(与 mount 路径同一保守词形)。
func validateFstabRefs(device, mountPoint string) error {
	if err := validateMountPath(device, "device"); err != nil {
		return err
	}
	return validateMountPath(mountPoint, "mount point")
}

// fstabRefuse 构造 fstab 族门拒绝(稳定 reason token;format 由调用点
// 字面常量提供,与 gateRefuse 同一 printf 风格)。
func fstabRefuse(reason, format string, args ...any) error {
	return gateRefuse(reason, format, args...)
}
