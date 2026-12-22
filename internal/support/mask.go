package support

// mask.go — 错误文本这一"第二数据通道"的单 choke 点脱敏
// (identity-security.md §5 第 3 条;NX-0508③)。
//
// 语义:失败来源的 err.Error() 原样进包就是旁路面——
// "open /home/alice/secret/notes.txt: permission denied"、
// "dial tcp 192.168.10.57:9100" 会绕过 RedactedField 的结构性脱敏。
// 全包只有 Build 这一个合成点调用 MaskErrorText(panic 文本同线:
// 每个离开系统的字符串通道都过同一条线)。
//
// 顺序纪律:路径先跑。路径正则先替换,内嵌点分段(如
// /mnt/pool/10.0.0.9/snap.conf)才会作为整段路径消失;若 IP 先跑,
// 路径中的点分四段会被 IP 规则肢解成 <ip> 碎片。
//
// 诚实局限(NX-0508③ 注记):裸用户名与压缩形短 IPv6(fe80::1)在
// 词法上不可辨,不在正则职责内——这类事实必须走 RedactedField 进
// 内容面,不得塞进错误文本。IPv6 刻意匹配 4+ 段以放过 12:34:56
// 这样的时间戳(旧仓 platform/supportbundle/source_error.go 同款)。

import "regexp"

var (
	// maskPathPattern 匹配可选前导斜杠 + 一个或多个「段/」组 + 可选尾段:
	// POSIX 路径的词法形态(前导斜杠一并吞掉,否则 "/home/..." 会剩下
	// "/" 前缀残段)。代价是 "3/5" 这类分数文本也会被掩掉——脱敏允许
	// 过度包含(诊断少一个分数),绝不允许包含不足。
	maskPathPattern = regexp.MustCompile(`(?:/?[A-Za-z0-9._-]+/)+[A-Za-z0-9._-]*`)
	// maskIPv4Pattern 点分四段。
	maskIPv4Pattern = regexp.MustCompile(`\b(?:[0-9]{1,3}\.){3}[0-9]{1,3}\b`)
	// maskIPv6Pattern 冒号分段 4 段起(放过 3 段时间戳),贪婪吞完整
	// 形长串,一次命中整个地址而非碎片。
	maskIPv6Pattern = regexp.MustCompile(`\b(?:[0-9A-Fa-f]{1,4}:){3,}[0-9A-Fa-f]{1,4}\b`)
)

// MaskErrorText 把错误文本中的 raw 路径/IP 形态替换为分类占位符,
// 失败原因(词句本身)保留。路径规则先跑(见上)。
func MaskErrorText(s string) string {
	s = maskPathPattern.ReplaceAllString(s, "<path>")
	s = maskIPv4Pattern.ReplaceAllString(s, "<ip>")
	s = maskIPv6Pattern.ReplaceAllString(s, "<ip>")
	return s
}

// rawErrorFact 报告字符串是否仍带 raw 路径/IP 形态,命中时返回规则名
// (path/ipv4/ipv6),否则空串。它是 lint 结构性兜底的判定核,与
// MaskErrorText 共用同一组编译正则——mask 与 lint 永不说两套话。
func rawErrorFact(s string) string {
	switch {
	case maskPathPattern.MatchString(s):
		return "path"
	case maskIPv4Pattern.MatchString(s):
		return "ipv4"
	case maskIPv6Pattern.MatchString(s):
		return "ipv6"
	}
	return ""
}
