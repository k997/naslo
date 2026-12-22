package gerbera

// plan.go — NAS 独占 plan 产物(naslo-lim.7):一次提交的完整结构化事实
// (服务面安全字段 + 内容源授权集 + 镜像钉版),渲染为确定性 JSON 落盘。
// plan 是确认基线锚(§3.2「最后确认基线」)与身份锚(plan.go),也是渲染
// config.xml 的唯一输入源——观察侧重发射从 plan 重建,不发明第二个真相。
//
// 词汇钉死:
//   - friendlyName:SSDP friendlyName(实测 = config <name> 穿到线上);
//     1..64 字节,可打印、无控制字符(XML 文本逃逸由渲染器承担,结构字
//     符不必形状排除,但换行/控制永不合法)。
//   - port:49152..65535(后端 --help 逐字钉的下限;上限是端口空间)。
//   - ip:空 = 后端缺省(实测通配绑定到接口地址),非空 = 字面 IP
//     (实测 <ip>127.0.0.1</ip> → "Initialising UPnP with interface: lo",
//     LAN 侧不可达——接口绑定是安全字段)。
//   - image:只接受 digest 钉版形态 gerbera/gerbera@sha256:<64hex>——
//     浮动 tag 是供应链谎言,typed 拒绝(验收标准:钉版 digest)。
//   - sources:内容源授权集。folderUid 是 Shared Folder 的稳定产品身份
//     (§3.2:路径只是访问位置——引用必须钉在身份上,不钉在路径上);
//     hostPath 是装配在提交时解析的宿主绝对路径(确认基线携带实际导出
//     的路径,漂移可查);name 是容器内挂载段(/naslo/<name>,镜像内
//     不存在的路径——/mnt/content 是镜像符号链接,实测回避)。
//     挂载恒 ro:「内容源引用挂载(ro)」按构造成立,不是 plan 字段,
//     无谎报面。

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"net"
	"path/filepath"
	"regexp"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// 端口下限(后端 --help 逐字:「Port to bind with, must be >=49152」)。
const MinPort = 49152

// imageRefRe 是镜像引用的 digest 钉版形态。
var imageRefRe = regexp.MustCompile(`^gerbera/gerbera@sha256:([0-9a-f]{64})$`)

// sourceNameRe 是容器内挂载段的保守字母表(路径段安全:纯小写字母数字
// 与 '-',不以 '-' 开头/结尾;/naslo/<name> 拼接无逃逸面)。
var sourceNameRe = regexp.MustCompile(`^[a-z0-9]([a-z0-9-]{0,30}[a-z0-9])?$`)

// ConfigInput 是一次提交的完整结构化输入(plan 与 config.xml 的共同源)。
type ConfigInput struct {
	// InstanceUID 是登记面铸造的稳定实例 ID(pin-*,26 字符)。必填——
	// 无 UID 的产物出示不了身份证据,渲染 typed 拒绝(§3.2)。
	InstanceUID string
	// FriendlyName 是 SSDP friendlyName(config <name>)。
	FriendlyName string
	// Port 是媒体/描述面端口(49152..65535)。
	Port int
	// IP 是接口绑定(空 = 后端缺省通配;非空 = 字面 IP,<ip> 元素)。
	IP string
	// Image 是容器镜像引用(gerbera/gerbera@sha256:<64hex> 钉版)。
	Image string
	// Sources 是内容源授权集(渲染前按 name 字节序排序;重名/重目录/
	// 重 folderUid typed 拒绝)。空 = 本代际不授权任何内容源(合法形态:
	// 媒体服务空转,诚实呈现——「不导出」由 plan 提交面表达)。
	Sources []Source
}

// Source 是一个内容源授权行:Shared Folder 引用 + 解析后的宿主路径 +
// 容器内挂载名。
type Source struct {
	// FolderUID 是 Shared Folder 的稳定产品身份(引用不钉路径,§3.2)。
	FolderUID string
	// Name 是容器内挂载段名(/naslo/<name>;autoscan location 同值)。
	Name string
	// HostPath 是装配解析的宿主绝对路径(确认基线携带;渲染与观察按
	// 字面复现,不重解析)。
	HostPath string
}

// Validate 校验输入形状(渲染入口与 PlanInputOf 重建共用同一判定)。
func (in ConfigInput) Validate() error {
	if err := instance.ValidUID(in.InstanceUID); err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("plan: %v", err), "field", "instanceUid")
	}
	if err := validateFriendlyName(in.FriendlyName); err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("plan: %v", err), "field", "friendlyName")
	}
	if in.Port < MinPort || in.Port > 65535 {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("plan: port %d outside 49152..65535 (the backend pins the floor: \"Port to bind with, must be >=49152\")", in.Port),
			"field", "port")
	}
	if in.IP != "" {
		if net.ParseIP(in.IP) == nil {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("plan: ip %q does not parse as an IP literal", in.IP),
				"field", "ip")
		}
	}
	if !imageRefRe.MatchString(in.Image) {
		return errs.E(errs.CodeSchemaInvalid,
			"plan: image must be the digest-pinned form gerbera/gerbera@sha256:<64hex>; a floating tag is refused (the deployment runs exactly the confirmed bytes or nothing)",
			"field", "image")
	}
	if len(in.Sources) > 64 {
		return errs.E(errs.CodeSchemaInvalid,
			"plan: more than 64 content sources exceeds the plan budget", "field", "sources")
	}
	seenName, seenDir, seenFolder := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, s := range in.Sources {
		if !sourceNameRe.MatchString(s.Name) {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("plan: source name %q is outside the pinned alphabet ([a-z0-9] then [a-z0-9-], no leading/trailing '-')", s.Name),
				"field", "sources")
		}
		if seenName[s.Name] {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("plan: duplicate source mount name %q", s.Name), "field", "sources")
		}
		seenName[s.Name] = true
		if err := validateHostPath(s.HostPath); err != nil {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("plan: source %s host path: %v", s.Name, err), "field", "sources")
		}
		if seenDir[s.HostPath] {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("plan: two sources resolve to the same host path %q; one directory cannot carry two grants", s.HostPath),
				"field", "sources")
		}
		seenDir[s.HostPath] = true
		if s.FolderUID == "" {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("plan: source %s carries no shared-folder identity; a content source references a folder, not a bare path (paths only locate, they do not identify)", s.Name),
				"field", "sources")
		}
		if seenFolder[s.FolderUID] {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("plan: shared folder %s is granted twice", s.FolderUID), "field", "sources")
		}
		seenFolder[s.FolderUID] = true
	}
	return nil
}

// renderedPlan 是 plan 产物的发射形状(json 字段序 = 字节序;封闭键集)。
type renderedPlan struct {
	Naslo   map[string]any   `json:"naslo"`
	Server  renderedServer   `json:"server"`
	Sources []renderedSource `json:"sources"`
}

type renderedServer struct {
	FriendlyName string `json:"friendlyName"`
	Port         int    `json:"port"`
	IP           string `json:"ip,omitempty"`
	Image        string `json:"image"`
}

type renderedSource struct {
	FolderUID string `json:"folderUid"`
	Name      string `json:"name"`
	HostPath  string `json:"hostPath"`
}

// RenderPlan 编译 plan 产物。确定性:同输入 ⇒ 同字节(sources 按 name
// 序,json.MarshalIndent 固定缩进,结尾换行)。
func RenderPlan(in ConfigInput) (Artifact, error) {
	if err := in.Validate(); err != nil {
		return Artifact{}, err
	}
	out := renderedPlan{
		Naslo: map[string]any{"managed": true, "instance": in.InstanceUID},
		Server: renderedServer{
			FriendlyName: in.FriendlyName,
			Port:         in.Port,
			IP:           in.IP,
			Image:        in.Image,
		},
		Sources: []renderedSource{},
	}
	srcs := make([]renderedSource, 0, len(in.Sources))
	for _, s := range in.Sources {
		srcs = append(srcs, renderedSource{FolderUID: s.FolderUID, Name: s.Name, HostPath: s.HostPath})
	}
	sortSources(srcs)
	out.Sources = srcs
	return artifactOf(out)
}

// PlanInputOf 从落盘 plan 字节重建结构化输入(封闭键集 + 严格形状;
// 观察侧 L2/L3 与装配的基线读回共用)。未知键/标记损坏/形状走样
// typed 拒绝——静默丢弃外来键等于把宿主改动读成健康。
func PlanInputOf(body string) (ConfigInput, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &top); err != nil {
		return ConfigInput{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("plan: not parseable JSON: %v", err))
	}
	for k := range top {
		switch k {
		case "naslo", "server", "sources":
		default:
			return ConfigInput{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("plan: unknown top-level key %q (structural drift; the plan key set is closed)", k))
		}
	}
	var rp renderedPlan
	dec := json.NewDecoder(strings.NewReader(body))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&rp); err != nil {
		return ConfigInput{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("plan: body does not decode into the plan shape: %v", err))
	}
	uid, ok := ManagedUID(body)
	if !ok {
		return ConfigInput{}, errs.E(errs.CodeSchemaInvalid,
			"plan: the NAS-managed marker is absent or damaged: this plan is no longer NAS-owned")
	}
	in := ConfigInput{
		InstanceUID:  uid,
		FriendlyName: rp.Server.FriendlyName,
		Port:         rp.Server.Port,
		IP:           rp.Server.IP,
		Image:        rp.Server.Image,
	}
	for _, s := range rp.Sources {
		in.Sources = append(in.Sources, Source{FolderUID: s.FolderUID, Name: s.Name, HostPath: s.HostPath})
	}
	if err := in.Validate(); err != nil {
		return ConfigInput{}, err
	}
	return in, nil
}

// UDN 从实例 UID 派生稳定 UPnP UDN(uuid 形态):同 UID 恒同 UDN;
// 重建(新 UID)换 UDN,不继承 SSDP 身份。UDN 是定位词不是身份证据
// (§3.2),身份核对走 plan 锚;L1 门面核对用它确认「这个端口讲的
// 就是本实例」。
func UDN(instanceUID string) (string, error) {
	if err := instance.ValidUID(instanceUID); err != nil {
		return "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("gerbera udn: %v", err), "uid", instanceUID)
	}
	sum := sha256.Sum256([]byte("naslo-gerbera-udn\x00" + instanceUID))
	h := hex.EncodeToString(sum[:16])
	return fmt.Sprintf("uuid:%s-%s-%s-%s-%s", h[0:8], h[8:12], h[12:16], h[16:20], h[20:32]), nil
}

// validateHostPath 钉宿主绝对路径形状(instance.go 的路径槽同款 + 干净
// 形状:绝对、无行结构字符、clean、无 ..、永不做根)。
func validateHostPath(p string) error {
	if err := validateStateDirArg(p); err != nil {
		return err
	}
	switch {
	case strings.ContainsAny(p, "\r\n\t"):
		return fmt.Errorf("path carries a line-structure character")
	case strings.ContainsAny(p, "[]{}"):
		return fmt.Errorf("path carries a JSON/bracket structural character")
	case strings.Contains(p, ":"):
		// 冒号是 docker -v 挂载说明的分隔符:源路径含冒号会在 spawn 前
		// 被 deployArgsPolicy(恰 2 冒号)拒绝,部署永不可成——准入即拒,
		// 报错词与根因对齐(naslo-e7nya;Linux 文件名合法字节但本面
		// 结构性排除,与 s3gateway validateAbsPath 同款先例)。
		return fmt.Errorf("path carries a colon, which the volume-mount grammar cannot carry")
	case strings.HasPrefix(p, " ") || strings.HasSuffix(p, " "):
		return fmt.Errorf("path must not have leading/trailing whitespace")
	}
	if filepath.Clean(p) != p {
		return fmt.Errorf("path must be the clean absolute path (no dot-dot escape, no double slashes)")
	}
	if strings.Contains(p, "..") {
		return fmt.Errorf("path must not contain '..'")
	}
	if p == "/" {
		return fmt.Errorf("the host filesystem root is never exposed")
	}
	return nil
}

// sortSources 按 name 字节序(确定性渲染)。
func sortSources(s []renderedSource) {
	for i := 1; i < len(s); i++ {
		for j := i; j > 0 && s[j].Name < s[j-1].Name; j-- {
			s[j], s[j-1] = s[j-1], s[j]
		}
	}
}

// validateFriendlyName 钉友好名形状:1..64 字节、可打印、无控制字符。
// XML 结构字符(<>&"')由渲染器的逃逸承担,这里不重复词表。
func validateFriendlyName(v string) error {
	switch {
	case v == "":
		return fmt.Errorf("friendly name must not be empty")
	case len(v) > 64:
		return fmt.Errorf("friendly name exceeds 64 bytes")
	}
	for _, r := range v {
		if r < 0x20 || r == 0x7f {
			return fmt.Errorf("friendly name carries a control character")
		}
	}
	return nil
}
