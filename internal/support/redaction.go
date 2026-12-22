package support

// redaction.go — 结构性无 raw 通道的脱敏字段模型(identity-security.md
// §5 第 2 条;旧仓 platform/supportbundle/redaction.go 的两级化蓝本,
// Level 按审计建议砍到 BASIC/ADMIN 两级)。
//
// RedactedField 只持有"各 Level 的展示形态"两个字段,二者都是构造器
// 产出的已脱敏形态;原文从不进结构体。Form(level) 是唯一取值方法
// ——类型上不存在返回原文的路径,这是结构性保证,不是约定。
//
// 构造器钉死每类事实的形态:
//   - 路径:BASIC "<path>",ADMIN basename(文件名)
//   - 名字(文件名/用户名):BASIC "<name>",ADMIN "<name:N>"(长度形状,
//     与旧仓一致:名字本身比路径更贴身,ADMIN 也只见长度)
//   - IP:BASIC "<ip>",ADMIN 掩码子网(v4 /24、v6 /64;拓扑可诊断,
//     主机地址不可辨);解析失败 fail-closed 两级都是 "<ip>"

import (
	"fmt"
	"net/netip"
	"path"
	"strings"
)

// Level 是支持包的脱敏档位。ADMIN 不细于……反过来讲:BASIC 永不比
// ADMIN 更细(两级形态可以相同,如不可解析的 IP)。
type Level string

const (
	// LevelBasic 是默认导出档:形态最粗,适合默认下载/外发。
	LevelBasic Level = "basic"
	// LevelAdmin 是操作者显式选择的加细档:比 BASIC 多暴露 basename
	// 与子网拓扑,仍无任何原文通道。
	LevelAdmin Level = "admin"
)

// Valid 报告档位是否在冻结词表内(运行时不猜,closed vocabulary)。
func (l Level) Valid() bool {
	switch l {
	case LevelBasic, LevelAdmin:
		return true
	}
	return false
}

// finer 报告本档是否允许比 other 更多形态(ADMIN 细于 BASIC)。
func (l Level) finer() bool { return l == LevelAdmin }

// RedactedField 只持有各档位的展示形态。零值不可用——敏感事实必须经
// 构造器进入;Form 是唯一取值方法,不存在返回原文的路径。
type RedactedField struct {
	basic string
	admin string
}

// Form 返回该事实在给定档位的展示形态。未知档位按 BASIC(最粗)回答
// ——fail-closed 的方向是少给,不是多给。
func (f RedactedField) Form(level Level) string {
	if level.finer() {
		return f.admin
	}
	return f.basic
}

// newForm 构造一个两级形态都已脱敏的字段;仅限本包构造器使用。
func newForm(basic, admin string) RedactedField { return RedactedField{basic: basic, admin: admin} }

// RedactPath 把一个文件系统路径脱敏:BASIC 全隐,ADMIN 见 basename。
// basename 缺失(根/空)时 ADMIN 也退到 "<path>"。
func RedactPath(p string) RedactedField {
	base := path.Base(p)
	if base == "/" || base == "." || base == "" {
		base = "<path>"
	}
	return newForm("<path>", base)
}

// RedactName 把一个裸名字(文件名/用户名)脱敏为长度形状:两级都只见
// 长度,不见名字(旧仓 redaction.go:名字类事实 ADMIN 也只给长度形状)。
func RedactName(name string) RedactedField {
	n := len([]rune(name))
	admin := fmt.Sprintf("<name:%d>", n)
	return newForm("<name>", admin)
}

// RedactIP 把一个 IP 地址脱敏:BASIC 全隐,ADMIN 见掩码子网
// (v4 → a.b.c.0/24,v6 → 前 64 位前缀)。解析失败两级都 "<ip>"
// ——fail-closed:解析不出的地址绝不当作可判定的原文放行。
func RedactIP(ip string) RedactedField {
	const unknown = "<ip>"
	addr, err := netip.ParseAddr(strings.TrimSpace(ip))
	if err != nil {
		return newForm(unknown, unknown)
	}
	addr = addr.WithZone("") // 接口名(如 %eth0)也是宿主事实,不进形态
	bits := 24
	if !addr.Is4() {
		bits = 64
	}
	prefix := netip.PrefixFrom(addr, bits).Masked()
	return newForm(unknown, prefix.String())
}
