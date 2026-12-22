package helper

// network.rollback.schedule 的脚本内容词表门(naslo-ktgq)。威胁模型:
// nasd 非 root 被攻破后 helper 是特权边界——脚本经 /bin/sh 由 root 执行,
// 内容若零校验,rollback.schedule 就是任意 root 脚本执行面。本门把
// 「§10 纯 ip 脚本」的边界从领域侧生成纪律升格为 helper 侧逐 token 校验:
// 脚本字节只能由 schedule payload 携带进来,每一行都必须与领域渲染器
// (internal/domain/network 的 RenderTimedRollbackScript)能发射的词形
// 一致,词表外 token 一律 typed 拒绝(fail-closed,零 spawn)。
//
// 词形来源(逐行钉在渲染器的发射形状上;两侧漂移由领域侧
// TestTimedScriptPassesHelperScheduleGate 钉测对齐):
//   - 头部:shebang 逐字 `#!/bin/sh` + `#` 注释行 + 空行;
//   - `out="<路径>"`:结局标记路径必须逐字等于本 digest 的派生路径
//     (脚本↔digest 绑定;printf/rm 的重定向目标因此钉死在回退根内);
//   - drift()/finish()/addr_present()/route_present()/dhcp_lease_
//     present() 五个 shell 函数:逐字节 exact-match(awk 谓词体改一字
//     即拒)——变量展开($out/$1)只存在于这些钉死的字节里;
//   - 链路守卫与前提行:引号参数逐值校验(ifname/CIDR/路由词),drift
//     标签与值强制同形;
//   - 回退行:ip addr/route(渲染器 argv 词形镜像)、printf/rm 的
//     networkd drop-in 写(内容钉死 [Network] DHCP 两词,路径钉死在
//     systemd networkd 受控目录的 <base>.d/ 下)+ networkctl reload;
//   - 逐行失败计数 `|| failed=$((failed+1))` 与 `finish "$failed"`。
//
// 注入面收口:引号内禁 `\` `$` ` 反引号(展开/命令替换/Go 引号转义);
// 未引号 token(ifname 等)再收窄词符集并禁前导 `-`(argv 选项注入)与
// glob 元字符;行尾续行符因此不可能出现(逐行独立判定)。

import (
	"net/netip"
	"path/filepath"
	"strings"
)

// 回退脚本字节上限:与 file.write 的单次内容上限同值(脚本如今只能随
// schedule payload 进来,同一预算词形)。
const maxRollbackScriptBytes = maxWriteContentBytes

// rollbackQuotedSafe 是引号内允许的字节集:可打印 ASCII,禁 `"` `\` `$`
// 与反引号。渲染器 %q 对领域值(ifname/CIDR/标签/受控路径)永不转义,
// 出现这些字符即词表外。
func rollbackQuotedSafe(s string) bool {
	for i := 0; i < len(s); i++ {
		c := s[i]
		if c <= 0x20 || c > 0x7e || c == '"' || c == '\\' || c == '$' || c == '`' {
			return false
		}
	}
	return true
}

// scanRollbackQuoted 消费一个 `"..."` 引号词:返回内值与剩余串。内值必须
// 词符安全(否则不是渲染器能发射的形状)。
func scanRollbackQuoted(s string) (inner, rest string, ok bool) {
	if !strings.HasPrefix(s, `"`) {
		return "", "", false
	}
	for i := 1; i < len(s); i++ {
		if s[i] == '"' {
			inner := s[1:i]
			if !rollbackQuotedSafe(inner) {
				return "", "", false
			}
			return inner, s[i+1:], true
		}
	}
	return "", "", false
}

// rollbackIfNameOK 是脚本词表内的链路名词形:在 validateNetIfName 的
// IFNAMSIZ 规则上再收窄——禁 glob 元字符与前导 `-`(回退行里 ifname 是
// 未引号 argv token,这两个形状是注入面)。真实接口名(eth0/enp1s0/
// bond0.100/vmbr_1)不受影响;病态名 fail-closed 拒绝。
func rollbackIfNameOK(s string) bool {
	if len(s) == 0 || len(s) > 15 || s == "." || s == ".." || s[0] == '-' {
		return false
	}
	for i := 0; i < len(s); i++ {
		c := s[i]
		switch {
		case c >= '0' && c <= '9', c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
		case c == '.' || c == '_' || c == '-' || c == '@':
		default:
			return false
		}
	}
	return true
}

// rollbackCanonicalPrefixOK / rollbackCanonicalAddrOK /
// rollbackRouteDstOK 镜像 network 族的 canonical 词形门(独立实现,
// helper 不复用动作 Validate 的 reason 词汇——本门的拒绝 token 统一为
// ReasonRollbackScriptContentInvalid)。
func rollbackCanonicalPrefixOK(s string) bool {
	p, err := netip.ParsePrefix(s)
	return err == nil && p.String() == s
}

func rollbackCanonicalAddrOK(s string) bool {
	a, err := netip.ParseAddr(s)
	return err == nil && a.String() == s
}

func rollbackRouteDstOK(s string) bool {
	return s == "default" || rollbackCanonicalPrefixOK(s)
}

// rollbackMetricOK:内核 u32 metric 的十进制词形(镜像 maxNetMetric)。
func rollbackMetricOK(s string) bool {
	if len(s) == 0 || len(s) > 10 {
		return false
	}
	n := 0
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
		n = n*10 + int(s[i]-'0')
	}
	return n <= maxNetMetric
}

// rollbackDigitsOK:drift 标签的批序号词形(strconv.Itoa 的发射面)。
func rollbackDigitsOK(s string) bool {
	if len(s) == 0 || len(s) > 9 {
		return false
	}
	for i := 0; i < len(s); i++ {
		if s[i] < '0' || s[i] > '9' {
			return false
		}
	}
	return true
}

// rollbackNetDirs 是 networkd .network 生效文件的受控目录
// (systemd-networkd 的搜索路径;naslo-t55k 实钉:drop-in 必须贴着生效
// 文件同目录,netplan 布局的生效文件在 /run)。
var rollbackNetDirs = map[string]bool{
	"/etc/systemd/network":     true,
	"/run/systemd/network":     true,
	"/usr/lib/systemd/network": true,
}

// rollbackDropInPathOK 钉 drop-in 产物路径形状:<受控目录>/<base>.
// network.d/<name>,name 由调用方按行形钉(test -f/rm 只认 naslo-addr-*
// 拼写,printf 只认 naslo-dhcp.conf)。printf/rm/test 的 root 写(或读)
// 目标因此出不了 networkd 受控目录。
func rollbackDropInPathOK(p string, nameOK func(string) bool) bool {
	if !filepath.IsAbs(p) || filepath.Clean(p) != p {
		return false
	}
	dir := filepath.Dir(p)
	if !nameOK(filepath.Base(p)) {
		return false
	}
	sub := filepath.Base(dir)
	parent := filepath.Dir(dir)
	if !rollbackNetDirs[parent] {
		return false
	}
	base := strings.TrimSuffix(sub, ".d")
	if sub == base || !strings.HasSuffix(base, ".network") {
		return false
	}
	if len(base) == 0 || base[0] == '-' || base[0] == '.' {
		return false
	}
	for i := 0; i < len(base); i++ {
		c := base[i]
		switch {
		case c >= '0' && c <= '9', c >= 'A' && c <= 'Z', c >= 'a' && c <= 'z':
		case c == '.' || c == '_' || c == '-':
		default:
			return false
		}
	}
	return true
}

// rollbackDhcpDropInName / rollbackAddrDropInPattern 是 drop-in 文件名
// 的两种领域拼写。
const rollbackDhcpDropInName = "naslo-dhcp.conf"

func rollbackAddrDropInName(name string) bool {
	const pfx, sfx = "naslo-addr-", ".conf"
	if !strings.HasPrefix(name, pfx) || !strings.HasSuffix(name, sfx) {
		return false
	}
	hex := strings.TrimSuffix(strings.TrimPrefix(name, pfx), sfx)
	if len(hex) != 64 {
		return false
	}
	for i := 0; i < len(hex); i++ {
		c := hex[i]
		if (c < '0' || c > '9') && (c < 'a' || c > 'f') {
			return false
		}
	}
	return true
}

// 渲染器发射的固定行(逐字节;改渲染器必须同步改这里——领域侧钉测
// TestTimedScriptPassesHelperScheduleGate 把漂移挡在单测层)。
const (
	rollbackDriftLine  = `drift() { printf 'skipped-drift premise=%s\n' "$1" > "$out"; exit 0; }`
	rollbackFinishLine = `finish() { printf 'rolled-back failed-lines=%s\n' "$1" > "$out"; exit 0; }`
)

var (
	rollbackAddrPresentBody = []string{
		"addr_present() {",
		"  ip -o addr show dev \"$1\" 2>/dev/null | awk -v a=\"$2\" '($3 == \"inet\" || $3 == \"inet6\") && $4 == a {f=1} END {exit !f}'",
		"}",
	}
	rollbackRoutePresentBody = []string{
		"route_present() {",
		"  { ip route show 2>/dev/null; ip -6 route show 2>/dev/null; } | awk -v d=\"$1\" -v v=\"$2\" -v e=\"$3\" '",
		"    $1 == d {",
		"      via = \"\"; dev = \"\"",
		"      for (i = 2; i <= NF; i++) { if ($i == \"via\") via = $(i+1); if ($i == \"dev\") dev = $(i+1) }",
		"      if ((v == \"\" || via == v) && (e == \"\" || dev == e)) f=1",
		"    }",
		"    END { exit !f }'",
		"}",
	}
	rollbackDhcpPresentBody = []string{
		"dhcp_lease_present() {",
		"  ip -o addr show dev \"$1\" 2>/dev/null | awk '",
		"    $3 == \"inet\" || $3 == \"inet6\" {",
		"      g = 0; d = 0",
		"      for (i = 4; i <= NF; i++) { if ($i == \"global\") g = 1; if ($i == \"dynamic\") d = 1 }",
		"      if (g && d) f = 1",
		"    }",
		"    END { exit !f }'",
		"}",
	}
	// dhcp drop-in 内容的领域词(printf 行逐字钉):enable 反演的回退词
	// = 计划冻结时观察台账的原 DHCP= 词(systemd.network(5) DHCP= 标量
	// 的封闭词表 yes|no|ipv4|ipv6;naslo-ptcm G——恒 ipv4 会把原 DHCP=yes
	// 的双栈链路回退成单栈),disable 反演恒 no。逐 token exact-match
	// 纪律不变:词表外任何内容词(含 DHCP=maybe 等形状)照拒。
	rollbackDhcpContents = []string{
		`"[Network]\nDHCP=ipv4\n"`, `"[Network]\nDHCP=no\n"`,
		`"[Network]\nDHCP=yes\n"`, `"[Network]\nDHCP=ipv6\n"`,
	}
)

// ValidateRollbackScript 校验回退脚本内容与领域渲染器词形一致。导出:
// 领域侧钉测消费同一词表(渲染器产物必须过门——双向漂移都有单测红)。
// 词表外任何 token 都以 ReasonRollbackScriptContentInvalid typed 拒绝。
func ValidateRollbackScript(root, digest string, content []byte) error {
	refuse := func(format string, args ...any) error {
		return gateRefuse(ReasonRollbackScriptContentInvalid, format, args...)
	}
	if len(content) == 0 || len(content) > maxRollbackScriptBytes {
		return refuse("rollback script content of %d bytes is empty or over the %d byte budget",
			len(content), maxRollbackScriptBytes)
	}
	if content[len(content)-1] != '\n' {
		return refuse("rollback script does not end in a newline (renderer lines always do)")
	}
	lines := strings.Split(string(content[:len(content)-1]), "\n")
	if lines[0] != "#!/bin/sh" {
		return refuse("rollback script must open with the pinned #!/bin/sh shebang")
	}
	pending := []string(nil) // exact-match 剩余行(函数体打开时非空)
	for i, line := range lines[1:] {
		if pending != nil {
			if line != pending[0] {
				return refuse("rollback script line %d diverges from the pinned function body", i+2)
			}
			pending = pending[1:]
			if len(pending) == 0 {
				pending = nil
			}
			continue
		}
		switch {
		case line == "":
		case strings.HasPrefix(line, "#"):
		case line == rollbackDriftLine, line == rollbackFinishLine:
		case line == "addr_present() {":
			pending = append([]string(nil), rollbackAddrPresentBody[1:]...)
		case line == "route_present() {":
			pending = append([]string(nil), rollbackRoutePresentBody[1:]...)
		case line == "dhcp_lease_present() {":
			pending = append([]string(nil), rollbackDhcpPresentBody[1:]...)
		case line == `out="`+RollbackOutcomePath(root, digest)+`"`:
		default:
			ok, err := classifyRollbackLine(line)
			if err != nil {
				return err
			}
			if !ok {
				return refuse("rollback script line %d is outside the renderer vocabulary: %q", i+2, rollbackTruncate(line))
			}
		}
	}
	if pending != nil {
		return refuse("rollback script ends inside an unterminated pinned function body")
	}
	return nil
}

// classifyRollbackLine 判定一条词表行(守卫/前提/回退行/计数行)。返回
// (false, nil) = 词表外;非 nil error = typed 拒绝。
func classifyRollbackLine(line string) (bool, error) {
	// ── 链路守卫:ip link show dev "L" >/dev/null 2>&1 || drift "link:L" ──
	if rest, ok := cutPrefixStr(line, "ip link show dev "); ok {
		link, rest2, ok := scanRollbackQuoted(rest)
		if ok && rollbackIfNameOK(link) {
			if r2, m := cutPrefixStr(rest2, " >/dev/null 2>&1 || drift "); m {
				if label, tail, ok2 := scanRollbackQuoted(r2); ok2 && tail == "" {
					return label == "link:"+link, nil
				}
			}
		}
		return false, nil
	}
	// ── 前提行(谓词调用,drift 标签与值同形) ──
	if rest, ok := cutPrefixStr(line, "addr_present "); ok {
		link, rest2, ok1 := scanRollbackQuoted(rest)
		sepFor, sepAgainst := "", ""
		if ok1 {
			if r, ok := cutPrefixStr(rest2, " "); ok {
				addr, r2, ok2 := scanRollbackQuoted(r)
				if ok2 && rollbackCanonicalPrefixOK(addr) {
					if s, ok := cutPrefixStr(r2, " || drift "); ok {
						sepFor, rest2 = " || drift ", s
					} else if s, ok := cutPrefixStr(r2, " && drift "); ok {
						sepAgainst, rest2 = " && drift ", s
					}
					if sepFor != "" || sepAgainst != "" {
						if label, tail, ok3 := scanRollbackQuoted(rest2); ok3 && tail == "" {
							word := "addr-absent"
							if sepFor != "" {
								word = "addr-present"
							}
							idx, _, _ := strings.Cut(label, ":")
							want := idx + ":" + word + ":" + link + ":" + addr
							return rollbackDigitsOK(idx) && label == want && rollbackIfNameOK(link), nil
						}
					}
				}
			}
		}
		return false, nil
	}
	if rest, ok := cutPrefixStr(line, "route_present "); ok {
		dst, rest2, ok1 := scanRollbackQuoted(rest)
		if ok1 && rollbackRouteDstOK(dst) {
			if r, ok := cutPrefixStr(rest2, " "); ok {
				via, r2, ok2 := scanRollbackQuoted(r)
				if ok2 && (via == "" || rollbackCanonicalAddrOK(via)) {
					if r3, ok := cutPrefixStr(r2, " "); ok {
						dev, r4, ok3 := scanRollbackQuoted(r3)
						if ok3 && (dev == "" || rollbackIfNameOK(dev)) {
							sepFor, sepAgainst, tailStr := "", "", ""
							if s, ok := cutPrefixStr(r4, " || drift "); ok {
								sepFor, tailStr = " || drift ", s
							} else if s, ok := cutPrefixStr(r4, " && drift "); ok {
								sepAgainst, tailStr = " && drift ", s
							}
							if sepFor != "" || sepAgainst != "" {
								if label, tail, ok4 := scanRollbackQuoted(tailStr); ok4 && tail == "" {
									word := "route-absent"
									if sepFor != "" {
										word = "route-present"
									}
									idx, _, _ := strings.Cut(label, ":")
									want := idx + ":" + word + ":" + dst
									return rollbackDigitsOK(idx) && label == want, nil
								}
							}
						}
					}
				}
			}
		}
		return false, nil
	}
	if rest, ok := cutPrefixStr(line, "dhcp_lease_present "); ok {
		link, rest2, ok1 := scanRollbackQuoted(rest)
		if ok1 && rollbackIfNameOK(link) {
			if r, ok := cutPrefixStr(rest2, " && drift "); ok {
				if label, tail, ok2 := scanRollbackQuoted(r); ok2 && tail == "" {
					idx, _, _ := strings.Cut(label, ":")
					return rollbackDigitsOK(idx) && label == idx+":dhcp-active:"+link, nil
				}
			}
		}
		return false, nil
	}
	if rest, ok := cutPrefixStr(line, "test -f "); ok {
		p, rest2, ok1 := scanRollbackQuoted(rest)
		if ok1 && rollbackDropInPathOK(p, rollbackAddrDropInName) {
			if r, ok := cutPrefixStr(rest2, " || drift "); ok {
				if label, tail, ok2 := scanRollbackQuoted(r); ok2 && tail == "" {
					idx, after, ok3 := strings.Cut(label, ":")
					if ok3 && rollbackDigitsOK(idx) && after != "" {
						if kind, tail2, ok4 := strings.Cut(after, ":"); ok4 && kind == "addr-config" {
							link, addr, ok5 := strings.Cut(tail2, ":")
							return ok5 && rollbackIfNameOK(link) && rollbackCanonicalPrefixOK(addr), nil
						}
					}
				}
			}
		}
		return false, nil
	}
	// ── 计数器与收尾 ──
	if line == "failed=0" || line == `finish "$failed"` {
		return true, nil
	}
	// ── 回退行:… || failed=$((failed+1)) ──
	body, ok := cutSuffixStr(line, " || failed=$((failed+1))")
	if !ok {
		return false, nil
	}
	for _, content := range rollbackDhcpContents {
		if rest, ok := cutPrefixStr(body, "printf "+content+" > "); ok {
			p, rest2, ok2 := scanRollbackQuoted(rest)
			return ok2 && rest2 == " && networkctl reload" &&
				rollbackDropInPathOK(p, func(n string) bool { return n == rollbackDhcpDropInName }), nil
		}
	}
	if rest, ok := cutPrefixStr(body, "rm -f "); ok {
		p, rest2, ok2 := scanRollbackQuoted(rest)
		return ok2 && rest2 == " && networkctl reload" &&
			rollbackDropInPathOK(p, rollbackAddrDropInName), nil
	}
	return rollbackIPLineOK(body), nil
}

// rollbackIPLineOK 镜像 helper 渲染函数(AddrAddArgs/AddrDelArgs/
// RouteAddArgs/RouteDelArgs)能发射的 ip 命令词形:token 间单空格,
// 值域 canonical,无空 token(双空格/行尾空格即拒)。
func rollbackIPLineOK(body string) bool {
	parts := strings.Split(body, " ")
	for _, p := range parts {
		if p == "" {
			return false
		}
	}
	if len(parts) == 6 && parts[0] == "ip" && parts[1] == "addr" &&
		(parts[2] == "add" || parts[2] == "del") &&
		rollbackCanonicalPrefixOK(parts[3]) && parts[4] == "dev" && rollbackIfNameOK(parts[5]) {
		return true
	}
	if len(parts) >= 4 && parts[0] == "ip" && parts[1] == "route" &&
		(parts[2] == "add" || parts[2] == "del") && rollbackRouteDstOK(parts[3]) {
		rest := parts[4:]
		// 可选段按渲染器定序:via → dev → metric(仅 add)。
		if len(rest) >= 2 && rest[0] == "via" {
			if !rollbackCanonicalAddrOK(rest[1]) {
				return false
			}
			rest = rest[2:]
		}
		if len(rest) >= 2 && rest[0] == "dev" {
			if !rollbackIfNameOK(rest[1]) {
				return false
			}
			rest = rest[2:]
		}
		if parts[2] == "add" && len(rest) >= 2 && rest[0] == "metric" {
			if !rollbackMetricOK(rest[1]) {
				return false
			}
			rest = rest[2:]
		}
		return len(rest) == 0
	}
	return false
}

// cutPrefixStr / cutSuffixStr 是 strings.CutPrefix/CutSuffix 的本地收口
// (Go 版本钉定,避免依赖 go.mod 工具链版本)。
func cutPrefixStr(s, pfx string) (string, bool) {
	if strings.HasPrefix(s, pfx) {
		return s[len(pfx):], true
	}
	return s, false
}

func cutSuffixStr(s, sfx string) (string, bool) {
	if strings.HasSuffix(s, sfx) {
		return s[:len(s)-len(sfx)], true
	}
	return s, false
}

// rollbackTruncate 把词表外行样收进有界单行(details 单行 ≤512 字节纪律)。
func rollbackTruncate(s string) string {
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}
