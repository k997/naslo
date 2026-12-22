package ftpsftp

// 观察器(naslo-lim.4;三级证据链,各自 typed、互不冒充——§5.2「配置可
// 解析、reload 成功和服务可用是三种不同证据」;形状照 smb observer 裁剪):
//
//	L1 门面探测 — 逐 binding 的真实 TCP 连接 + 协议问候读取(SFTP:
//	    "SSH-" 标识串;FTP: "220" 问候行)。连接被拒 = 该端口无监听者,
//	    确证负;问候不符 = 端口在讲别的协议,对本 binding 同为确证负;
//	    超时/空读/implicit-TLS 的沉默(服务端等 ClientHello,不发明
//	    TLS 握手)= 证据没赚到,Unknown——不可观察≠健康。
//	L2 结构解析 — 配置与 dump 的 typed JSON 解析:NAS 锚(naslo 锚)
//	    在场 + 顶层键封闭集(未知键 = 结构漂移,不静默丢弃)+ 形状可解码。
//	    这是文件面证据,不证明任何运行中实例装载了它(进程无热加载,
//	    实测钉死)。
//	L3 读回比对 — 读回字节 digest 与渲染产物逐字节全等;漂移时用与渲染
//	    同一渲染核做语义重发射,分级诊断(结构损坏 / 字节改动在语义面外
//	    / 管理值变更)。整文件都是管理切片(NAS 独占文件,无 smb 的共享
//	    配置切片问题):任何字节差异都是漂移,含注释与空白——JSON 没有
//	    注释,重排/缩进/字段增删全算。
//
// 汇总落 availability 词汇(storage 既有 Available/Unavailable/Unknown,
// 不发明第二套):任一轴 Unknown → Unknown;任一轴确证负 → Unavailable;
// 全正 → Available。折叠是呈现层的一次性映射,逐轴证据在 Observation 中
// 保留,永不互相折叠掉。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"net"
	"strconv"
	"strings"
	"syscall"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// --- L1:门面探测 -----------------------------------------------------------

// 探测预算:单次连接建立 + 问候读取的界(有界证据,不是服务能力承诺)。
const (
	probeDialTimeout   = 3 * time.Second
	probeReadTimeout   = 2 * time.Second
	probeGreetingBytes = 256
)

// 协议词表(L1 问候判据;封闭集)。
const (
	ProtocolSFTP = "SFTP"
	ProtocolFTP  = "FTP"
)

// ProbeOutcome 是一次门面探测的三态结局。
type ProbeOutcome string

const (
	// ProbeServed:端口有监听者,且问候行符合本 binding 的协议。
	ProbeServed ProbeOutcome = "Served"
	// ProbeNotServed:确证负——连接被拒(无监听者),或问候明显是别的
	// 协议(端口身份与本 binding 不符)。
	ProbeNotServed ProbeOutcome = "NotServed"
	// ProbeUnknown:证据没赚到(超时、空读、implicit-TLS 沉默)。不是
	// 负证据,永不折算成负。
	ProbeUnknown ProbeOutcome = "Unknown"
)

// BindingProbe 是一个 binding 的 L1 证据。
type BindingProbe struct {
	Protocol string       `json:"protocol"`
	Address  string       `json:"address"`
	Port     int          `json:"port"`
	Outcome  ProbeOutcome `json:"outcome"`
	Detail   string       `json:"detail,omitempty"`
}

// ProbeBinding 对一个 binding 做一次门面探测。返回的 error 只在输入形状
// 非法(422)时非 nil;探测跑成但无定论是观察事实,进 Outcome。
func ProbeBinding(ctx context.Context, protocol, address string, port int) (BindingProbe, error) {
	switch protocol {
	case ProtocolSFTP, ProtocolFTP:
	default:
		return BindingProbe{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("probe protocol %q is not in the vocabulary (SFTP/FTP)", protocol), "protocol", protocol)
	}
	if err := validateEndpoint(address, port); err != nil {
		return BindingProbe{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("probe endpoint: %v", err), "address", address, "port", strconv.Itoa(port))
	}
	// 通配绑定(空地址)以 loopback 为具体探测目标:监听面的本地最短
	// 证据;跨族/跨网命名空间的通配竞争者证据不进本票(smb HOST-010 同
	// 款边界,诚实记录在 Detail)。
	target := address
	note := ""
	if target == "" {
		target = "127.0.0.1"
		note = "wildcard binding probed via loopback; "
	}
	b := BindingProbe{Protocol: protocol, Address: address, Port: port}

	d := net.Dialer{Timeout: probeDialTimeout}
	conn, err := d.DialContext(ctx, "tcp", net.JoinHostPort(target, strconv.Itoa(port)))
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) {
			b.Outcome = ProbeNotServed
			b.Detail = note + "connection refused (no listener)"
			return b, nil
		}
		b.Outcome = ProbeUnknown
		b.Detail = note + fmt.Sprintf("dial did not decide: %v", err)
		return b, nil
	}
	defer conn.Close()
	// 问候按首行裁决:循环读至行结束符(\n,CRLF 同形)或预算(字节/
	// deadline)耗尽——问候可能分段到达,单次 Read 只看到首段会把未证明
	// 的身份误判成确证负;首行未终结 = 证据没赚到,Unknown。
	_ = conn.SetReadDeadline(time.Now().Add(probeReadTimeout))
	var raw []byte
	var rerr error
	for len(raw) < probeGreetingBytes {
		chunk := make([]byte, probeGreetingBytes-len(raw))
		var n int
		n, rerr = conn.Read(chunk)
		raw = append(raw, chunk[:n]...)
		if rerr != nil {
			break // deadline 耗尽/对端收线:以已到达的字节裁决
		}
		if strings.IndexByte(string(raw), '\n') >= 0 {
			break // 首行完整:问候裁决可下
		}
	}
	greeting := strings.TrimSpace(string(raw))
	switch {
	case len(raw) == 0 && rerr != nil:
		// implicit-TLS 的沉默(服务端等 ClientHello)与超时同形:证据没
		// 赚到,不是负证据。
		b.Outcome = ProbeUnknown
		b.Detail = note + fmt.Sprintf("no greeting within budget (%v); protocol identity unproven", rerr)
		return b, nil
	case strings.IndexByte(string(raw), '\n') < 0:
		// 首行未终结:分段到达的残缺问候/超长无换行流。协议身份证明
		// 不了,不是「端口在讲别的协议」的确证负。
		b.Outcome = ProbeUnknown
		detail := fmt.Sprintf("greeting %q carries no line end within the budget; protocol identity unproven", firstWords(string(raw)))
		if rerr != nil {
			detail += fmt.Sprintf(" (%v)", rerr)
		}
		b.Detail = note + detail
		return b, nil
	case protocol == ProtocolSFTP && strings.HasPrefix(greeting, "SSH-"):
		b.Outcome = ProbeServed
		b.Detail = note + "SSH identification string observed"
		return b, nil
	case protocol == ProtocolFTP && strings.HasPrefix(greeting, "220"):
		b.Outcome = ProbeServed
		b.Detail = note + "FTP greeting observed"
		return b, nil
	default:
		b.Outcome = ProbeNotServed
		b.Detail = note + fmt.Sprintf("greeting %q is not %s: the port serves something else", firstWords(greeting), protocol)
		return b, nil
	}
}

// firstWords 截问候行首词做证据摘录(完整字节是探测现场,不进结构)。
func firstWords(s string) string {
	if i := strings.IndexAny(s, "\r\n"); i >= 0 {
		s = s[:i]
	}
	if len(s) > 64 {
		s = s[:64]
	}
	return s
}

// --- L2:结构解析 ----------------------------------------------------------

// configKeys / usersKeys 是两个产物的顶层封闭键集(NAS 渲染器可能发出的
// 全部键)。未知顶层键 = 结构漂移:渲染器演进留下的外来键不是 NAS 状态,
// 静默丢弃它等于把宿主改动读成健康(渲染恒发射纪律的读回侧)。
var configKeys = map[string]bool{
	"naslo": true, "sftpd": true, "ftpd": true, "httpd": true,
	"smtp": true, "data_provider": true,
}

var usersKeys = map[string]bool{
	"naslo": true, "users": true, "folders": true, "groups": true,
}

// L2Outcome 是一次结构解析的三态结局。
type L2Outcome string

const (
	// StructValid:NAS 锚在场、键集封闭、形状可解码。
	StructValid L2Outcome = "Valid"
	// StructInvalid:确证负——锚缺失(文件不再是 NAS 状态)、未知键、
	// 或形状损坏。
	StructInvalid L2Outcome = "Invalid"
	// StructUnknown:证据没赚到——文件不在场(首落盘前的合法空态)或
	// 通道错误;空字节由本轴与 L3 同时如实 Unknown(naslo-ki5gm:「文件
	// 从未渲染」不是确证负,是还没赚到证据)。
	StructUnknown L2Outcome = "Unknown"
)

// L2Result 是 L2 证据。Parsed 携带解码出的结构(喂给 L3 诊断)。
type L2Result struct {
	Outcome L2Outcome `json:"outcome"`
	Detail  string    `json:"detail,omitempty"`
}

// parseManaged 是两个产物的共同 L2 门:锚在场 + 顶层键封闭 + 目标形状
// 可解码。返回解码后的顶层(诊断重发射用)。
func parseManaged(body string, keys map[string]bool, into func(raw map[string]json.RawMessage) error) (map[string]json.RawMessage, error) {
	var top map[string]json.RawMessage
	if err := json.Unmarshal([]byte(body), &top); err != nil {
		return nil, fmt.Errorf("not parseable JSON: %w", err)
	}
	marker, ok := top["naslo"]
	if !ok {
		return nil, fmt.Errorf("the NAS-managed marker is absent: this file is no longer NAS-owned")
	}
	var m map[string]any
	if err := json.Unmarshal(marker, &m); err != nil || m["managed"] != true {
		return nil, fmt.Errorf("the NAS-managed marker is damaged")
	}
	for k := range top {
		if !keys[k] {
			return nil, fmt.Errorf("unknown top-level key %q (structural drift; the renderer's key set is closed)", k)
		}
	}
	if err := into(top); err != nil {
		return nil, err
	}
	return top, nil
}

// neverRendered 判定「文件从未渲染」的合法空态:空/纯空白的读回字节说明
// 管理文件尚未首落盘(sftpgo.json / users.json 不在盘上,读回侧如实透传
// 零字节)。这不是确证负——锚缺失、未知键、形状损坏都以文件在场为前提;
// 此处是「还没赚到证据」,按词表如实 Unknown 并说明首落盘(naslo-ki5gm),
// 绝不把「尚未渲染」误读成「渲染产物已损坏」。非空字节不受影响,确证负
// 判定照旧。检查放在 Parse 入口而非 parseManaged:L3 语义重发射的比对门
// 只在非空字节上被调,不依赖本臂。
func neverRendered(body string) (L2Result, bool) {
	if len(strings.TrimSpace(body)) != 0 {
		return L2Result{}, false
	}
	return L2Result{Outcome: StructUnknown,
		Detail: "the managed file has never been rendered (first landing); no structural evidence exists yet"}, true
}

// ParseConfigFile 解析读回的配置字节(文件面证据;不证明任何实例装载)。
func ParseConfigFile(body string) (L2Result, error) {
	if r, blank := neverRendered(body); blank {
		return r, nil
	}
	_, perr := parseManaged(body, configKeys, func(raw map[string]json.RawMessage) error {
		_, err := decodeConfig(raw)
		return err
	})
	if perr != nil {
		return L2Result{Outcome: StructInvalid, Detail: perr.Error()}, nil
	}
	return L2Result{Outcome: StructValid}, nil
}

// ParseUsersFile 解析读回的用户 dump 字节。
func ParseUsersFile(body string) (L2Result, error) {
	if r, blank := neverRendered(body); blank {
		return r, nil
	}
	_, perr := parseManaged(body, usersKeys, func(raw map[string]json.RawMessage) error {
		return decodeUsers(raw, &renderedUsers{})
	})
	if perr != nil {
		return L2Result{Outcome: StructInvalid, Detail: perr.Error()}, nil
	}
	return L2Result{Outcome: StructValid}, nil
}

// decodeConfig 把顶层键集解码进完整发射结构(诊断重发射与用户面读回共用)。
// naslo 锚也进结构:语义重发射必须复现锚,否则空白改动会被误诊为
// 「管理值变更」;锚的删除/损坏由 parseManaged 的 marker 门拒绝。
func decodeConfig(raw map[string]json.RawMessage) (*renderedConfig, error) {
	out := &renderedConfig{}
	if v, ok := raw["naslo"]; ok {
		if err := json.Unmarshal(v, &out.Naslo); err != nil {
			return nil, fmt.Errorf("naslo marker does not decode: %w", err)
		}
	}
	if v, ok := raw["sftpd"]; ok {
		out.SFTPD = &renderedSFTPD{}
		if err := json.Unmarshal(v, out.SFTPD); err != nil {
			return nil, fmt.Errorf("sftpd section does not decode: %w", err)
		}
	}
	if v, ok := raw["ftpd"]; ok {
		out.FTPD = &renderedFTPD{}
		if err := json.Unmarshal(v, out.FTPD); err != nil {
			return nil, fmt.Errorf("ftpd section does not decode: %w", err)
		}
	}
	if v, ok := raw["httpd"]; ok {
		out.HTTPD = &renderedHTTPD{}
		if err := json.Unmarshal(v, out.HTTPD); err != nil {
			return nil, fmt.Errorf("httpd section does not decode: %w", err)
		}
	}
	if v, ok := raw["smtp"]; ok {
		out.SMTP = &renderedSMTP{}
		if err := json.Unmarshal(v, out.SMTP); err != nil {
			return nil, fmt.Errorf("smtp section does not decode: %w", err)
		}
	}
	if v, ok := raw["data_provider"]; ok {
		out.Data = &renderedData{}
		if err := json.Unmarshal(v, out.Data); err != nil {
			return nil, fmt.Errorf("data_provider section does not decode: %w", err)
		}
	}
	return out, nil
}

// decodeSections 把顶层键集解码进给定的发射结构(诊断重发射与用户面读
// 回共用)。

// --- L3:读回比对 -----------------------------------------------------------

// L3Outcome 是一次读回比对的三态结局。
type L3Outcome string

const (
	BytesMatch   L3Outcome = "Match"
	BytesDrift   L3Outcome = "Drift"
	BytesUnknown L3Outcome = "Unknown"
)

// L3Result 是 L3 证据:断言管理文件的字节身份。Drift 的 Diagnosis 分级:
//   - "bytes are empty: nothing was read back" → Unknown(证据缺失);
//   - "file no longer parses …" — 结构损坏(最危险一类);
//   - "…bytes changed outside the semantic surface…" — 空白/顺序改动
//     (语义等价,仍是漂移);
//   - "…managed values changed" — 语义面变了(最危险的管理类)。
//
// 诊断是呈现素材,不改变 Drift 本身;观察器不替消费者降级(smb 同款)。
type L3Result struct {
	Outcome        L3Outcome `json:"outcome"`
	Diagnosis      string    `json:"diagnosis,omitempty"`
	ExpectedDigest string    `json:"expectedDigest,omitempty"`
	ObservedDigest string    `json:"observedDigest,omitempty"`
}

// CompareRenderedConfig 比对配置文件读回字节与渲染产物;漂移时经语义重
// 发射分级诊断。渲染输入自身失败是输入形状 bug(typed 422 上抛)。
func CompareRenderedConfig(in ConfigInput, current []byte) (L3Result, error) {
	art, err := RenderConfig(in)
	if err != nil {
		return L3Result{}, err
	}
	return compareRendered(art, current, func(body string) (string, error) {
		var sink *renderedConfig
		_, perr := parseManaged(body, configKeys, func(raw map[string]json.RawMessage) error {
			var err error
			sink, err = decodeConfig(raw)
			return err
		})
		if perr != nil {
			return "", perr
		}
		re, rerr := artifactOf(sink)
		if rerr != nil {
			return "", rerr
		}
		return re.Digest, nil
	})
}

// CompareRenderedUsers 比对用户 dump 读回字节与渲染产物。
func CompareRenderedUsers(in UsersInput, current []byte) (L3Result, error) {
	art, err := RenderUsers(in)
	if err != nil {
		return L3Result{}, err
	}
	return compareRendered(art, current, func(body string) (string, error) {
		var sink renderedUsers
		_, perr := parseManaged(body, usersKeys, func(raw map[string]json.RawMessage) error {
			return decodeUsers(raw, &sink)
		})
		if perr != nil {
			return "", perr
		}
		re, rerr := artifactOf(sink)
		if rerr != nil {
			return "", rerr
		}
		return re.Digest, nil
	})
}

// decodeUsers 把顶层键集解码进用户 dump 发射结构(naslo 锚同款:进结构,
// 语义重发射复现它)。
func decodeUsers(raw map[string]json.RawMessage, out *renderedUsers) error {
	if v, ok := raw["naslo"]; ok {
		if err := json.Unmarshal(v, &out.Naslo); err != nil {
			return fmt.Errorf("naslo marker does not decode: %w", err)
		}
	}
	if v, ok := raw["users"]; ok {
		if err := json.Unmarshal(v, &out.Users); err != nil {
			return fmt.Errorf("users section does not decode: %w", err)
		}
	}
	if v, ok := raw["folders"]; ok && string(v) != "null" {
		if err := json.Unmarshal(v, &out.Folders); err != nil {
			return fmt.Errorf("folders section does not decode: %w", err)
		}
	}
	if v, ok := raw["groups"]; ok && string(v) != "null" {
		if err := json.Unmarshal(v, &out.Groups); err != nil {
			return fmt.Errorf("groups section does not decode: %w", err)
		}
	}
	return nil
}

func compareRendered(art Artifact, current []byte, semanticDigest func(string) (string, error)) (L3Result, error) {
	observed := digestOf(string(current))
	r := L3Result{ExpectedDigest: art.Digest, ObservedDigest: observed}
	if observed == art.Digest {
		r.Outcome = BytesMatch
		r.Diagnosis = "file bytes are byte-identical to the rendered artifact"
		return r, nil
	}
	if len(current) == 0 {
		r.Outcome = BytesUnknown
		r.Diagnosis = "file bytes are empty: nothing was read back"
		return r, nil
	}
	remitted, perr := semanticDigest(string(current))
	switch {
	case perr != nil:
		r.Outcome = BytesDrift
		r.Diagnosis = fmt.Sprintf("file no longer parses as the NAS-managed shape: %v", perr)
	case remitted == art.Digest:
		r.Outcome = BytesDrift
		r.Diagnosis = "file bytes changed outside the semantic surface (whitespace/key order): re-emission through the renderer reproduces the artifact"
	default:
		r.Outcome = BytesDrift
		r.Diagnosis = "file re-emits to a different managed digest: managed values changed"
	}
	return r, nil
}

// digestOf 与渲染器同一 SHA-256 hex 摘要(读回与产物按构造可比)。
func digestOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// --- 汇总 ------------------------------------------------------------------

// Observation 是一次三级证据观察:协议门面(逐 binding)+ 两个管理文件
// 的结构与字节身份。各轴独立保留,折叠永不改写轴。
type Observation struct {
	Bindings       []BindingProbe `json:"bindings"`
	Config         L2Result       `json:"config"`
	Users          L2Result       `json:"users"`
	RenderedConfig L3Result       `json:"renderedConfig"`
	RenderedUsers  L3Result       `json:"renderedUsers"`
	Availability   string         `json:"availability"`
}

// Observe 跑完整三级链:渲染输入先过 typed 门(坏输入 = 422,不构造证据),
// 然后 L1 逐 binding 门面、L2 双文件结构、L3 双文件字节。文件字节由调用
// 方读回传入(装配/控制面职责,与 smb observeLoaded 同姿)。
func Observe(ctx context.Context, cfgIn ConfigInput, usersIn UsersInput, configBytes, usersBytes []byte) (Observation, error) {
	obs := Observation{}
	// L1:逐 binding 门面探测(运行中实例的协议面;与文件轴互不冒充)。
	for _, b := range cfgIn.SFTP {
		p, perr := ProbeBinding(ctx, ProtocolSFTP, b.Address, b.Port)
		if perr != nil {
			return Observation{}, perr
		}
		obs.Bindings = append(obs.Bindings, p)
	}
	for _, b := range cfgIn.FTP {
		p, perr := ProbeBinding(ctx, ProtocolFTP, b.Address, b.Port)
		if perr != nil {
			return Observation{}, perr
		}
		obs.Bindings = append(obs.Bindings, p)
	}
	if err := observeFiles(&obs, cfgIn, usersIn, configBytes, usersBytes); err != nil {
		return Observation{}, err
	}
	obs.Availability = FoldObservation(obs)
	return obs, nil
}

// observeFiles 填充文件轴(L2 结构 + L3 字节)。Apply 的结算用它:Apply
// 的裁决上限是文件面,运行中实例的协议门面(L1)不属于 Apply 的结算
// 事实——独立 Observe 才带 L1。
func observeFiles(obs *Observation, cfgIn ConfigInput, usersIn UsersInput, configBytes, usersBytes []byte) error {
	// typed 门:坏输入不进证据层。
	artCfg, err := RenderConfig(cfgIn)
	if err != nil {
		return err
	}
	artUsers, err := RenderUsers(usersIn)
	if err != nil {
		return err
	}
	obs.Config, _ = ParseConfigFile(string(configBytes))
	obs.Users, _ = ParseUsersFile(string(usersBytes))
	if obs.RenderedConfig, err = CompareRenderedConfig(cfgIn, configBytes); err != nil {
		return err
	}
	if obs.RenderedUsers, err = CompareRenderedUsers(usersIn, usersBytes); err != nil {
		return err
	}
	obs.RenderedConfig.ExpectedDigest = artCfg.Digest
	obs.RenderedUsers.ExpectedDigest = artUsers.Digest
	obs.Availability = FoldObservation(*obs)
	return nil
}

// FoldObservation 折叠为 availability 词汇:Unknown 优先(不可观察≠健康),
// 其次任一确证负,全正才 Available。
func FoldObservation(obs Observation) string {
	negatives := 0
	for _, p := range obs.Bindings {
		switch p.Outcome {
		case ProbeUnknown:
			return storage.AvailabilityUnknown
		case ProbeNotServed:
			negatives++
		}
	}
	for _, axis := range []struct {
		l2 L2Result
		l3 L3Result
	}{
		{obs.Config, obs.RenderedConfig},
		{obs.Users, obs.RenderedUsers},
	} {
		if axis.l2.Outcome == StructUnknown || axis.l3.Outcome == BytesUnknown {
			return storage.AvailabilityUnknown
		}
		if axis.l2.Outcome == StructInvalid || axis.l3.Outcome == BytesDrift {
			negatives++
		}
	}
	if negatives > 0 {
		return storage.AvailabilityUnavailable
	}
	return storage.AvailabilityAvailable
}
