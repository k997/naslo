package gerbera

// config.go — 后端 config.xml 的渲染器与严格读回解码(纯函数;零 IO、
// 零环境读取、零时间)。渲染核同时被观察侧复用(语义重发射做漂移诊断),
// digest 按构造可比(ftpsftp renderer 同款纪律)。
//
// 渲染纪律(ftpsftp/renderer.go 同文):值永不被「转义」——XML 结构由
// 本文件的手工发射 + xmlEscape 承担,一切语义字段在入口形状校验 typed
// 拒绝(plan.Validate);字段只渲染与后端缺省不同或携带 NAS 数据的项。
// NAS 锚:<server> 内嵌 <naslo managed="true" instance="…"/>——实测后端
// 容忍未知元素(--check-config 通过),是观察 L2 与身份面的 NAS 归属证据;
// plan 与 config 双锚的 UID 按构造同值,观察面核对不一致 = 结构损坏。
//
// 读回纪律:DecodeConfig 只认「本渲染器的发射形状」(元素封闭集、恒发射
// 基线逐字核对),不解析任意合法 XML——解析任意 XML 是 fail-open:后端
// 容忍的结构漂移会被读成健康。元素之间的空白不核对(渲染器演进与手工
// 重排落 L3 字节轴);元素形状、属性序、恒发射基线逐一核对。
//
// 实测钉死的发射事实(doc.go 详注):
//   - ui enabled="no":官方缺省开 Web UI,管理面不出 NAS 渲染(安全基线,
//     恒发射)。
//   - transcoding enabled="no":转码不是最低契约的组成部分,能力差异如实
//     呈现为「不支持」,不伪装。
//   - virtual-layout type="builtin":实测缺省 js 布局需要脚本目录;builtin
//     是零外部依赖的确定性布局(实测目录树按 PC Directory + Audio 呈现)。
//   - <home>:容器内 gerbera 数据目录(挂载 NAS 受控 data 目录,媒体库
//     sqlite 落 NAS 管理存储)。
//   - <ip> 只在声明时发射(缺省等值行不渲染——naslo-5cq 同源:不回填、
//     不空转)。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// 容器内路径(镜像事实,实测钉死;渲染器与部署 argv 的挂载点共用这些常量,
// 两侧永不漂移)。
const (
	// ContainerHome 是 gerbera 容器内数据目录(NAS data 目录挂载点)。
	ContainerHome = "/var/lib/gerbera"
	// ContainerWebroot 是镜像内 web 资源目录(实测存在,渲染恒发射)。
	ContainerWebroot = "/usr/local/share/gerbera/web"
	// ContainerConfigPath 是容器内 config 路径(官方 CMD 的固定值)。
	ContainerConfigPath = "/var/run/gerbera/config.xml"
	// ContainerSourceRoot 是内容源挂载根(镜像内不存在的路径;挂载段 =
	// /naslo/<name>)。
	ContainerSourceRoot = "/naslo"
)

// RenderConfig 编译 config.xml 产物(输入先过 plan.Validate:两个产物从
// 同一判定门进出)。确定性:同输入 ⇒ 同字节(源按 name 序,缩进固定)。
func RenderConfig(in ConfigInput) (Artifact, error) {
	if err := instance.ValidUID(in.InstanceUID); err != nil {
		return Artifact{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("config render: %v", err), "field", "instanceUid")
	}
	if err := in.Validate(); err != nil {
		return Artifact{}, err
	}
	udn, err := UDN(in.InstanceUID)
	if err != nil {
		return Artifact{}, err
	}
	srcs := make([]Source, len(in.Sources))
	copy(srcs, in.Sources)
	for i := 1; i < len(srcs); i++ {
		for j := i; j > 0 && srcs[j].Name < srcs[j-1].Name; j++ {
			srcs[j], srcs[j-1] = srcs[j-1], srcs[j]
		}
	}

	var b strings.Builder
	b.WriteString(`<?xml version="1.0" encoding="UTF-8"?>` + "\n")
	b.WriteString(`<config version="2" xmlns="http://mediatomb.cc/config/2" xmlns:xsi="http://www.w3.org/2001/XMLSchema-instance" xsi:schemaLocation="http://mediatomb.cc/config/2 http://mediatomb.cc/config/2.xsd">` + "\n")
	b.WriteString("  <server>\n")
	b.WriteString("    <ui enabled=\"no\"/>\n")
	b.WriteString("    <name>" + xmlEscape(in.FriendlyName) + "</name>\n")
	b.WriteString("    <udn>" + xmlEscape(udn) + "</udn>\n")
	b.WriteString("    <home>" + ContainerHome + "/</home>\n")
	b.WriteString("    <webroot>" + ContainerWebroot + "</webroot>\n")
	b.WriteString("    <port>" + fmt.Sprint(in.Port) + "</port>\n")
	if in.IP != "" {
		b.WriteString("    <ip>" + xmlEscape(in.IP) + "</ip>\n")
	}
	b.WriteString("    <alive>180</alive>\n")
	b.WriteString("    <storage>\n")
	b.WriteString("      <sqlite3 enabled=\"yes\">\n")
	b.WriteString("        <database-file>gerbera.db</database-file>\n")
	b.WriteString("      </sqlite3>\n")
	b.WriteString("    </storage>\n")
	b.WriteString("    <naslo managed=\"true\" instance=\"" + xmlEscape(in.InstanceUID) + "\"/>\n")
	b.WriteString("  </server>\n")
	b.WriteString("  <import hidden-files=\"no\">\n")
	b.WriteString("    <autoscan use-inotify=\"auto\">\n")
	for _, s := range srcs {
		// location 属性值与 FriendlyName/IP 同走 xmlEscape(naslo-m3cep):
		// 当前安全按构造成立(sourceNameRe 封闭的字母表不含逃逸字符),
		// 逃逸让「放宽正则即成注入面」不成立——渲染纪律是结构逃逸不依赖
		// 输入门。
		b.WriteString("      <directory location=\"" + xmlEscape(ContainerSourceRoot+"/"+s.Name) +
			"\" mode=\"inotify\" recursive=\"yes\" hidden-files=\"no\"/>\n")
	}
	b.WriteString("    </autoscan>\n")
	b.WriteString("    <virtual-layout type=\"builtin\"/>\n")
	b.WriteString("  </import>\n")
	b.WriteString("  <transcoding enabled=\"no\"/>\n")
	b.WriteString("</config>\n")
	body := b.String()
	return Artifact{Digest: sha256Sum(body), Body: body}, nil
}

// xmlEscape 是 XML 文本/属性值的逃逸(五个预定义实体;其余字节按构造
// 只来自已过形状门的输入)。
func xmlEscape(v string) string {
	return strings.NewReplacer(
		"&", "&amp;",
		"<", "&lt;",
		">", "&gt;",
		`"`, "&quot;",
		"'", "&apos;",
	).Replace(v)
}

// xmlUnescape 是 xmlEscape 的逆(五个预定义实体;解码形状核对用的文本)。
func xmlUnescape(v string) string {
	return strings.NewReplacer(
		"&lt;", "<",
		"&gt;", ">",
		"&quot;", `"`,
		"&apos;", "'",
		"&amp;", "&",
	).Replace(v)
}

// DecodeConfigResult 是观察 L2 对 config.xml 的解析投影(结构事实)。
type DecodeConfigResult struct {
	FriendlyName string
	UDN          string
	Port         int
	IP           string
	InstanceUID  string
	// Sources 是 autoscan 目录集(location 原文,按出现序)。
	Sources []string
}

// decodeConfigEqual 判两个解码投影是否同值(语义面等价:字节漂移但管理
// 值未变的诊断材料)。
func decodeConfigEqual(a, b DecodeConfigResult) bool {
	return a.FriendlyName == b.FriendlyName && a.UDN == b.UDN &&
		a.Port == b.Port && a.IP == b.IP && a.InstanceUID == b.InstanceUID &&
		strings.Join(a.Sources, "\x00") == strings.Join(b.Sources, "\x00")
}

// DecodeConfig 解析读回的 config.xml 字节。锚缺失/未知元素/形状走样/
// 恒发射基线不符 typed 拒绝。
func DecodeConfig(body string) (DecodeConfigResult, error) {
	var out DecodeConfigResult
	rest, err := expectPrefix(body, "<?xml", "?>")
	if err != nil {
		return out, err
	}
	rest, err = expectOpenTag(strings.TrimLeft(rest, " \t\r\n"), "<config ")
	if err != nil {
		return out, err
	}
	// server 段。
	seg, rest, err := section(rest, "<server>", "</server>")
	if err != nil {
		return out, err
	}
	sc := scanner{body: seg}
	for {
		name, inner, ok, err := sc.next()
		if err != nil {
			return out, err
		}
		if !ok {
			break
		}
		switch name {
		case "ui":
			if inner != `enabled="no"` {
				return out, errs.E(errs.CodeSchemaInvalid,
					"config: the ui element is not the rendered <ui enabled=\"no\"/> (the web admin face is a constant baseline)")
			}
		case "name":
			out.FriendlyName = xmlUnescape(inner)
		case "udn":
			out.UDN = xmlUnescape(inner)
		case "home":
			if inner != ContainerHome+"/" {
				return out, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("config: home %q is not the rendered %s/", inner, ContainerHome))
			}
		case "webroot":
			if inner != ContainerWebroot {
				return out, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("config: webroot %q is not the rendered %s", inner, ContainerWebroot))
			}
		case "port":
			if _, err := fmt.Sscanf(inner, "%d", &out.Port); err != nil || out.Port <= 0 {
				return out, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("config: port %q does not decode as an integer", inner))
			}
		case "ip":
			out.IP = xmlUnescape(inner)
		case "alive":
			if inner != "180" {
				return out, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("config: alive %q is not the rendered value", inner))
			}
		case "storage":
			want := `<sqlite3 enabled="yes"> <database-file>gerbera.db</database-file> </sqlite3>`
			if strings.Join(strings.Fields(inner), " ") != want {
				return out, errs.E(errs.CodeSchemaInvalid,
					"config: the storage block is not the rendered sqlite3 declaration")
			}
		case "naslo":
			uid, ok := managedInstanceAttr(inner)
			if !ok {
				return out, errs.E(errs.CodeSchemaInvalid,
					"config: the NAS-managed marker is absent or damaged: this config is no longer NAS-owned")
			}
			out.InstanceUID = uid
		default:
			return out, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("config: unknown element <%s> in <server> (structural drift; the renderer's element set is closed)", name))
		}
	}
	// import 段:autoscan 目录集 + 恒发射 virtual-layout。
	seg, rest, err = section(rest, "<import hidden-files=\"no\">", "</import>")
	if err != nil {
		return out, err
	}
	autoscan, tail, err := section(seg, "<autoscan use-inotify=\"auto\">", "</autoscan>")
	if err != nil {
		return out, err
	}
	sc = scanner{body: autoscan}
	for {
		name, inner, ok, err := sc.next()
		if err != nil {
			return out, err
		}
		if !ok {
			break
		}
		if name != "directory" {
			return out, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("config: unknown element <%s> in <autoscan> (structural drift)", name))
		}
		loc, ok := attrValue(inner, "location")
		if !ok {
			return out, errs.E(errs.CodeSchemaInvalid,
				"config: an autoscan directory carries no location")
		}
		attrs := strings.TrimSpace(strings.TrimPrefix(inner, `location="`+loc+`"`))
		if attrs != `mode="inotify" recursive="yes" hidden-files="no"` {
			return out, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("config: the autoscan directory at %q is not the rendered shape (mode/recursive/hidden-files)", loc))
		}
		out.Sources = append(out.Sources, loc)
	}
	if err := expectExact(tail, "<virtual-layout type=\"builtin\"/>"); err != nil {
		return out, err
	}
	if err := expectExact(rest, "<transcoding enabled=\"no\"/>\n</config>"); err != nil {
		return out, err
	}
	if out.InstanceUID == "" {
		return out, errs.E(errs.CodeSchemaInvalid,
			"config: the NAS-managed marker is absent: this config is no longer NAS-owned")
	}
	return out, nil
}

// managedInstanceAttr 从 <naslo .../> 元素的属性串解析 instance 属性
// (标记形状:managed="true" 在前、instance 在后——渲染器恒发射该序)。
func managedInstanceAttr(inner string) (string, bool) {
	rest := strings.TrimPrefix(inner, `managed="true" instance="`)
	if rest == inner {
		return "", false
	}
	if !strings.HasSuffix(rest, `"`) {
		return "", false
	}
	uid := strings.TrimSuffix(rest, `"`)
	if uid == "" {
		return "", false
	}
	return uid, true
}

// --- 轻量 XML 扫描底座(渲染器发射形状的读回侧)---

// scanner 逐元素扫描一个已剥壳的内段;元素之间的空白跳过(不核对)。
type scanner struct{ body string }

// next 返回下一个 (元素名, 属性/内文原文);扫描耗尽返回 ok=false。
// 自闭合元素的内文 = 属性串;<name>…</name> 的内文 = 文本(调用方核对)。
func (s *scanner) next() (name, inner string, ok bool, err error) {
	s.body = strings.TrimLeft(s.body, " \t\r\n")
	if s.body == "" {
		return "", "", false, nil
	}
	if !strings.HasPrefix(s.body, "<") {
		return "", "", false, errs.E(errs.CodeSchemaInvalid,
			"config: expected an element")
	}
	end := strings.Index(s.body, ">")
	if end < 0 {
		return "", "", false, errs.E(errs.CodeSchemaInvalid, "config: unterminated element")
	}
	head := s.body[1:end]
	s.body = s.body[end+1:]
	if strings.HasSuffix(head, "/") {
		parts := strings.SplitN(strings.TrimSuffix(head, "/"), " ", 2)
		name = parts[0]
		if len(parts) == 2 {
			inner = parts[1]
		}
		return name, inner, true, nil
	}
	parts := strings.SplitN(head, " ", 2)
	name = parts[0]
	close := "</" + name + ">"
	i := strings.Index(s.body, close)
	if i < 0 {
		return "", "", false, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("config: element <%s> is not closed", name))
	}
	inner, s.body = s.body[:i], s.body[i+len(close):]
	return name, inner, true, nil
}

func expectPrefix(body, prefix, terminator string) (string, error) {
	if !strings.HasPrefix(body, prefix) {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("config: body does not start with %q", prefix))
	}
	i := strings.Index(body, terminator)
	if i < 0 {
		return "", errs.E(errs.CodeSchemaInvalid, "config: unterminated declaration")
	}
	return body[i+len(terminator):], nil
}

// expectOpenTag 核对 open 标签头并在其「>」之后返回剩余。
func expectOpenTag(body, open string) (string, error) {
	if !strings.HasPrefix(body, open) {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("config: expected %q", open))
	}
	i := strings.Index(body, ">")
	if i < 0 {
		return "", errs.E(errs.CodeSchemaInvalid, "config: unterminated config element")
	}
	return body[i+1:], nil
}

// section 取 body 中 [open, close) 的内段与 close 之后的剩余;定位点前
// 的空白跳过(不核对——渲染器发射形状的元素序是契约,缩进不是)。
func section(body, open, close string) (inner, rest string, err error) {
	body = strings.TrimLeft(body, " \t\r\n")
	if !strings.HasPrefix(body, open) {
		return "", "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("config: expected %q", open))
	}
	body = body[len(open):]
	i := strings.Index(body, close)
	if i < 0 {
		return "", "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("config: expected %q", close))
	}
	return body[:i], body[i+len(close):], nil
}

func attrValue(attrs, key string) (string, bool) {
	needle := key + `="`
	i := strings.Index(attrs, needle)
	if i < 0 {
		return "", false
	}
	rest := attrs[i+len(needle):]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return "", false
	}
	return rest[:j], true
}

func expectExact(body, want string) error {
	if strings.TrimSpace(body) != want {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("config: the document is not the rendered shape at %q", want))
	}
	return nil
}

// Artifact 是一次渲染的产物:完整字节 + SHA-256 digest(hex)。
type Artifact struct {
	Digest string `json:"digest"`
	Body   string `json:"body"`
}

// artifactOf 把发射结构序列化为确定性字节并摘要(plan.go 复用)。
func artifactOf(v any) (Artifact, error) {
	raw, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return Artifact{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("gerbera render: marshaling a typed shape cannot fail: %v", err))
	}
	body := string(raw) + "\n"
	return Artifact{Digest: sha256Sum(body), Body: body}, nil
}

// sha256Sum 与渲染器/观察器同一 SHA-256 hex 摘要。
func sha256Sum(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}
