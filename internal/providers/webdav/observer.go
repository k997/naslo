package webdav

// WebDAV 观察器(naslo-0t4.4;docs/architecture.md §5.2;三级证据链形状照
// smb/nfs 观察器裁剪,证据面按进程内服务形态改写)。各级 typed、互不冒充
// (§5.2:配置可解析、reload 成功和服务可用是三种不同证据;lessons/
// config-mutation.md §1:写后必观察,观察不重放):
//
//	L1 代际已装载 — 运行中 Server 的自证身份(LoadedDigest)与期望代际
//	   相等,且 Serve 循环在跑。进程内事实可判定:没有 Unknown 臂——
//	   本进程不知道自己在跑什么,不是「不可观察」,是确证的 Absent。
//	   自证是必要非充分(HOST-006 同族):装了不等于协议面在应答。
//	L2 协议面 — 真实 HTTP 探测(本包内 net/http 客户端,零子进程):
//	   以探测凭据(ProbeCredential,装配层接线)过授权门后,每 mount
//	   一轮 PROPFIND Depth:0(207 = collection 在协议面应答 = binding
//	   的实际效果)+ 一轮 MKCOL 写轴探测(mount 根受保护,只读面在触达
//	   fs 前 403 / 读写面 405——写轴与 plan 一致才计入 Served)。连接被
//	   拒 = 正面负证据(NotServed);超时/探测凭据被授权门拒绝(401/
//	   403)等不可判定结局落 Unknown——不可观察 ≠ 不在服务。
//	   归属纪律:没有本进程的存活代际时不做外部探测——计划端口上若有
//	   第三方监听者,把它应答成「本 binding 在服务」是最坏的谎;进程
//	   内没有存活代际本身就是确证负证据。
//	L3 渲染重发射 — 运行代际装载的 plan 字节 → 解析 → 与渲染同一发射
//	   核重发射 → digest 比较(解析旁路校验器,照 nfs observedManagedBody
//	   的纪律:漂移事实走证据层,不走 422)。漂移 = 面上跑的不是这一代。
//
// 汇总落 storage 既有 availability 词汇(Available/Unavailable/Unknown,
// 不发明第二套):任一轴 Unknown → Unknown;任一轴确证负 → Unavailable;
// 全正 → Available。折叠是一次性呈现映射,三轴在 Observation 里逐轴保留。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"syscall"
	"time"

	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/storage"
)

// digestOf is the managed-body digest: the same SHA-256 hex encoding the
// renderer applies to its artifact body.
func digestOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// LoadedFace 是观察面看到的运行中代际身份(*Server 实现它;测试注入
// 脚本实现它)。nil = 本进程没有运行中代际。
type LoadedFace interface {
	LoadedDigest() string
	LoadedBody() string
	Alive() bool
	Addr() string
}

// --- L1:代际已装载(证据:运行代际自证) ---------------------------------

// L1Outcome 是一次代际装载核对的结局。进程内事实两态可判定(文件头)。
type L1Outcome string

const (
	// GenerationLoaded:存活代际自证装载的就是期望代际(digest 相等)。
	// 必要非充分——协议面证据在 L2。
	GenerationLoaded L1Outcome = "Loaded"
	// GenerationAbsent:没有运行中代际,或运行中的不是这一代。确证负。
	GenerationAbsent L1Outcome = "Absent"
)

// L1Result 是 L1 证据。
type L1Result struct {
	Outcome L1Outcome `json:"outcome"`
	Detail  string    `json:"detail,omitempty"`
}

func observeLoadedFace(live LoadedFace, expected Artifact) L1Result {
	switch {
	case live == nil:
		return L1Result{Outcome: GenerationAbsent,
			Detail: "no generation is live in this process"}
	case !live.Alive():
		return L1Result{Outcome: GenerationAbsent,
			Detail: "the live generation's serve loop has exited"}
	case live.LoadedDigest() == expected.Digest:
		return L1Result{Outcome: GenerationLoaded,
			Detail: "the live generation self-attests this plan's digest (necessary, not sufficient — the protocol face is L2)"}
	default:
		return L1Result{Outcome: GenerationAbsent,
			Detail: fmt.Sprintf("a different generation occupies the face (loaded digest %s)", live.LoadedDigest())}
	}
}

// --- L2:协议面(证据:真实 HTTP 探测) -----------------------------------

// L2Outcome 是一次协议面枚举的三态结局。
type L2Outcome string

const (
	// FaceServed:全部 mount 在协议面应答且写轴与 plan 一致。
	FaceServed L2Outcome = "Served"
	// FaceNotServed:没有本进程监听(确证负)、某 mount 缺席、或写轴
	// 与 plan 相悖——都是确证的「实际效果与 plan 不符」。
	FaceNotServed L2Outcome = "NotServed"
	// FaceUnknown:探测通道没产结果(超时/不可判定应答)。不可观察
	// ≠ 不在服务(§5.2 词汇纪律)。
	FaceUnknown L2Outcome = "Unknown"
)

// MountProbe 是一个 mount 的协议面探测记录。Verdict 是显式结局分类
// (naslo-klu:控制流折叠读 verdict,不再对 Detail 字符串做前缀匹配——
// 结局是数据,不是字符串约定)。
type MountProbe struct {
	Name    string       `json:"name"`
	Verdict MountVerdict `json:"verdict"`
	Detail  string       `json:"detail,omitempty"`
}

// MountVerdict 是单 mount 探测的三值结局(折叠进 L2 三态:任一 undecided
// → Unknown,任一 negative → NotServed,全 positive → Served)。
type MountVerdict string

const (
	// ProbePositive:该 mount 计入正面(应答且轴与 plan 一致)。
	ProbePositive MountVerdict = "positive"
	// ProbeUndecided:探测通道没产结果(超时/不可判定应答/探测凭据被
	// 拒)。不可观察 ≠ 不在服务。
	ProbeUndecided MountVerdict = "undecided"
	// ProbeNegative:确证负(mount 缺席/轴相悖)。
	ProbeNegative MountVerdict = "negative"
)

// L2Result 是 L2 证据。
type L2Result struct {
	Outcome L2Outcome    `json:"outcome"`
	Detail  string       `json:"detail,omitempty"`
	Probes  []MountProbe `json:"probes,omitempty"`
}

// DefaultProbeClient 是观察面的 HTTP 客户端预算(单请求超时,不是总预算;
// 每轮探测独立计——宁可 Unknown 也不挂观察面)。DisableKeepAlives 是证据
// 纪律不是性能取舍:换代(旧监听关闭→新监听同端口绑定)会留下连接池里
// 的陈旧空闲连接,复用它的探测读到的 EOF 不是任何一方的证据;一次探测
// 一条连接,证据通道零历史。
func DefaultProbeClient() *http.Client {
	return &http.Client{
		Timeout:   5 * time.Second,
		Transport: &http.Transport{DisableKeepAlives: true},
	}
}

// probeTimeoutBudget 是单 mount 探测轮的上下文预算(PROPFIND+MKCOL 共享)。
const probeTimeoutBudget = 8 * time.Second

// observeFace 对运行中代际的监听地址做逐 mount 协议面探测。授权面落地
// 后(naslo-klu)每个 mount 都有 Basic 准入门:探测以 probe 凭据认证
// (合同见 ProbeCredential:每 mount 读行,读写 mount 加写行)。probe
// 零值或凭据被拒时,面在协议面活着但探测无法穿越授权门——如实 undecided
// (Unknown),绝不把 401/403 折叠成「不在服务」或「在服务」。
func observeFace(ctx context.Context, client *http.Client, live LoadedFace, mounts []managedMount, probe ProbeCredential) L2Result {
	if live == nil {
		return L2Result{Outcome: FaceNotServed,
			Detail: "no NAS-managed WebDAV generation is live; the endpoint face is not NAS-served (no external probe: a third-party listener on the planned port must never be attributed to this binding)"}
	}
	if !live.Alive() {
		return L2Result{Outcome: FaceNotServed,
			Detail: "the NAS-managed serve loop has exited; the face is not serving"}
	}
	base := "http://" + live.Addr()
	if client == nil {
		client = DefaultProbeClient()
	}
	res := L2Result{}
	undecided := false
	negative := false
	for _, m := range mounts {
		p := probeMountFace(ctx, client, base, m, probe)
		res.Probes = append(res.Probes, p)
		switch p.Verdict {
		case ProbeUndecided:
			undecided = true
		case ProbeNegative:
			negative = true
		}
	}
	switch {
	case undecided:
		res.Outcome = FaceUnknown
		res.Detail = "the protocol face could not be fully decided; re-observe (unobservable is not healthy)"
	case negative:
		res.Outcome = FaceNotServed
		res.Detail = "the protocol face does not carry the plan's mounts/axes as rendered"
	default:
		res.Outcome = FaceServed
		res.Detail = "every planned mount answers on the protocol face with its rendered write axis"
	}
	return res
}

// probeMountFace 探测一个 mount:PROPFIND(存在+应答)与 MKCOL 写轴。
// Verdict 正面 = 计入 Served;undecided = 不可判定;negative = 确证负。
func probeMountFace(ctx context.Context, client *http.Client, base string, m managedMount, probe ProbeCredential) MountProbe {
	u, err := urlOf(base, m.Name)
	if err != nil {
		return MountProbe{Name: m.Name, Verdict: ProbeUndecided, Detail: "undecided: " + err.Error()}
	}
	pctx, cancel := context.WithTimeout(ctx, probeTimeoutBudget)
	defer cancel()

	// PROPFIND Depth:0 —— mount 根的 collection 应答(207)。
	req, err := http.NewRequestWithContext(pctx, "PROPFIND", u, nil)
	if err != nil {
		return MountProbe{Name: m.Name, Verdict: ProbeUndecided, Detail: "undecided: " + err.Error()}
	}
	req.Header.Set("Depth", "0")
	if probe.nonZero() {
		req.SetBasicAuth(probe.Principal, probe.Password)
	}
	resp, err := client.Do(req)
	if err != nil {
		d := probeErrDetail(err)
		return MountProbe{Name: m.Name, Verdict: probeErrVerdict(d), Detail: d}
	}
	_, _ = ioReadClose(resp)
	switch resp.StatusCode {
	case http.StatusMultiStatus:
		// collection 在协议面应答;继续写轴探测。
	case http.StatusNotFound:
		return MountProbe{Name: m.Name, Verdict: ProbeNegative,
			Detail: "the mount is absent from the protocol face (PROPFIND answered 404)"}
	case http.StatusUnauthorized:
		return MountProbe{Name: m.Name, Verdict: ProbeUndecided,
			Detail: "undecided: the face answered 401 (the probe carries no credentials or the credential face refused the pair; unobservable is not unhealthy)"}
	case http.StatusForbidden:
		return MountProbe{Name: m.Name, Verdict: ProbeUndecided,
			Detail: "undecided: the probe principal holds no read grant on this mount (PROPFIND answered 403 at the authorization gate)"}
	default:
		return MountProbe{Name: m.Name, Verdict: ProbeUndecided,
			Detail: fmt.Sprintf("undecided: PROPFIND answered %d (not a 207 collection response)", resp.StatusCode)}
	}

	// MKCOL 写轴探测:mount 根受保护,请求永不创建任何东西——
	//   只读面:授权门放行(rw 行主体)后 readOnlyFace 在触达 fs 前 403;
	//   读写面:boundedFS 的根保护 typed 拒绝 → 405。
	// 与 plan 的轴一致才计入正面(写轴相悖 = 实际效果与 plan 不符)。
	// 探测主体合同:读写 mount 上必须持写行,否则 403 来自授权门本身,
	// 会被如实读成「读写 plan 上落着只读拒绝」(装配层给 probe 主体
	// RW 行即可满足;ProbeCredential 合同)。
	req2, err := http.NewRequestWithContext(pctx, "MKCOL", u, nil)
	if err != nil {
		return MountProbe{Name: m.Name, Verdict: ProbeUndecided, Detail: "undecided: " + err.Error()}
	}
	if probe.nonZero() {
		req2.SetBasicAuth(probe.Principal, probe.Password)
	}
	resp2, err := client.Do(req2)
	if err != nil {
		d := probeErrDetail(err)
		return MountProbe{Name: m.Name, Verdict: probeErrVerdict(d), Detail: d}
	}
	_, _ = ioReadClose(resp2)
	enforced := resp2.StatusCode == http.StatusForbidden
	switch {
	case m.ReadOnly && enforced:
		return MountProbe{Name: m.Name, Verdict: ProbePositive, Detail: ""} // read-only axis enforced at the protocol face
	case !m.ReadOnly && !enforced:
		return MountProbe{Name: m.Name, Verdict: ProbePositive, Detail: ""} // no read-only wrapper sits on the rw plan
	case m.ReadOnly:
		return MountProbe{Name: m.Name, Verdict: ProbeNegative,
			Detail: fmt.Sprintf("the mount is planned read-only but MKCOL answered %d (the write refusal is not enforced)", resp2.StatusCode)}
	default:
		return MountProbe{Name: m.Name, Verdict: ProbeNegative,
			Detail: fmt.Sprintf("the mount is planned read-write but MKCOL answered %d (a read-only refusal sits on the plan)", resp2.StatusCode)}
	}
}

// probeErrVerdict folds a probe transport error's detail into its verdict:
// connection refused is a positive negative; everything else stays
// undecided (kept in lockstep with probeErrDetail's wording).
func probeErrVerdict(detail string) MountVerdict {
	if strings.HasPrefix(detail, "connection refused") {
		return ProbeNegative
	}
	return ProbeUndecided
}

// probeErrDetail folds a transport error: connection refused is a positive
// negative (nothing answers there); everything else stays undecided.
func probeErrDetail(err error) string {
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "connection refused (no listener at the face)"
	}
	return "undecided: " + err.Error()
}

// ioReadClose drains and closes a probe response body (keep-alive hygiene;
// the caller has already lifted the status code).
func ioReadClose(resp *http.Response) ([]byte, error) {
	if resp == nil || resp.Body == nil {
		return nil, nil
	}
	defer resp.Body.Close()
	return io.ReadAll(io.LimitReader(resp.Body, 1<<16))
}

func urlOf(base, name string) (string, error) {
	// u.Path 走结构体字段(net/http 负责线上转义):非 ASCII mount 名是
	// 合法数据,不在字符串层手工拼百分号。
	u, err := url.Parse(base)
	if err != nil {
		return "", err
	}
	u.Path = "/" + name
	return u.String(), nil
}

// --- L3:渲染重发射(证据:装载 plan 的代际身份) -------------------------

// L3Outcome 是一次装载 plan 重发射比对的结局。
type L3Outcome string

const (
	PlanMatch   L3Outcome = "Match"
	PlanDrift   L3Outcome = "Drift"
	PlanUnknown L3Outcome = "Unknown"
)

// L3Result 是 L3 证据:运行代际装载的 plan 字节,经同一发射核重发射后
// 与期望代际 digest 全等 → Match。差异 = 面上跑的不是这一代(Drift);
// 没有可重发射的字节 = 证据缺失(Unknown)。
type L3Result struct {
	Outcome        L3Outcome `json:"outcome"`
	Diagnosis      string    `json:"diagnosis,omitempty"`
	ExpectedDigest string    `json:"expectedDigest,omitempty"`
	ObservedDigest string    `json:"observedDigest,omitempty"`
}

// CompareLoaded compares the loaded plan body against the expected
// artifact: re-parse → re-emit through the render core → digest. The parse
// is lenient and the re-emission bypasses the validators (nfs
// observedManagedBody 同款纪律:漂移是证据事实,不是输入形状 422).
func CompareLoaded(expected Artifact, loadedBody string) L3Result {
	observed := digestOf(loadedBody)
	if observed == expected.Digest {
		return L3Result{Outcome: PlanMatch,
			Diagnosis:      "the loaded plan body is byte-identical to the rendered generation",
			ExpectedDigest: expected.Digest, ObservedDigest: observed}
	}
	if loadedBody == "" {
		return L3Result{Outcome: PlanUnknown,
			Diagnosis:      "no plan body is loaded: nothing was read back",
			ExpectedDigest: expected.Digest, ObservedDigest: observed}
	}
	parsed, perr := parsePlan(loadedBody)
	if perr != nil {
		return L3Result{Outcome: PlanDrift,
			Diagnosis:      fmt.Sprintf("the loaded plan body no longer parses as a plan: %v", perr),
			ExpectedDigest: expected.Digest, ObservedDigest: observed}
	}
	remitted := digestOf(observedPlanBody(parsed))
	if remitted == expected.Digest {
		return L3Result{Outcome: PlanDrift,
			Diagnosis:      "the loaded plan bytes changed outside the emitted facts (comments/whitespace): re-emission through the render core reproduces the generation",
			ExpectedDigest: expected.Digest, ObservedDigest: observed}
	}
	return L3Result{Outcome: PlanDrift,
		Diagnosis:      "the loaded plan re-emits to a different digest: the face does not carry this generation",
		ExpectedDigest: expected.Digest, ObservedDigest: observed}
}

// --- plan 语法解析(观察核;golden 钉测见 observer_test.go) ---------------

// parsedPlan 是一份 plan 体的解析形状。
type parsedPlan struct {
	Listen Endpoint
	Mounts []managedMount
}

// parsePlan parses the serving-plan grammar (the renderer's byte layout):
//
//	# <managed header>
//	listen <address>:<port>
//	mount <name> -> <path> (read-only=yes|no)
//	authz <mount> <principal> <access>
//
// Header/blank lines are skipped; the listen line is required exactly once;
// an authz row must follow its own mount line (rows are grouped under their
// mount, and a mount with zero rows is not a shape the renderer emits);
// any other line is a parse refusal (缺列不猜 — the renderer never emits one).
func parsePlan(body string) (parsedPlan, error) {
	p := parsedPlan{}
	sawListen := false
	current := -1 // index of the mount the following authz rows belong to
	for lineno, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		switch {
		case strings.HasPrefix(line, "listen "):
			if sawListen {
				return parsedPlan{}, fmt.Errorf("line %d: a second listen line is not part of the plan grammar", lineno+1)
			}
			ep, err := parseListenLine(strings.TrimSpace(strings.TrimPrefix(line, "listen ")))
			if err != nil {
				return parsedPlan{}, fmt.Errorf("line %d: %v", lineno+1, err)
			}
			p.Listen = ep
			sawListen = true
		case strings.HasPrefix(line, "mount "):
			m, err := parseMountLine(line)
			if err != nil {
				return parsedPlan{}, fmt.Errorf("line %d: %v", lineno+1, err)
			}
			p.Mounts = append(p.Mounts, m)
			current = len(p.Mounts) - 1
		case strings.HasPrefix(line, "authz "):
			if current < 0 {
				return parsedPlan{}, fmt.Errorf("line %d: an authz row precedes any mount line (rows follow their mount)", lineno+1)
			}
			row, err := parseAuthzLine(line, p.Mounts[current].Name)
			if err != nil {
				return parsedPlan{}, fmt.Errorf("line %d: %v", lineno+1, err)
			}
			p.Mounts[current].Access = append(p.Mounts[current].Access, row)
		default:
			return parsedPlan{}, fmt.Errorf("line %d: neither listen, mount, authz, nor comment: %q", lineno+1, raw)
		}
	}
	if !sawListen {
		return parsedPlan{}, fmt.Errorf("the plan carries no listen line")
	}
	for _, m := range p.Mounts {
		if len(m.Access) == 0 {
			return parsedPlan{}, fmt.Errorf("mount %q carries no authz rows (the renderer never emits a mount without an authorization face)", m.Name)
		}
	}
	return p, nil
}

// parseListenLine splits "<address>:<port>" on the last colon (IPv6
// literals keep their colons) and pins the port range the renderer emits.
func parseListenLine(v string) (Endpoint, error) {
	i := strings.LastIndexByte(v, ':')
	if i < 0 {
		return Endpoint{}, fmt.Errorf("listen value %q has no address:port shape", v)
	}
	port, err := strconv.Atoi(v[i+1:])
	if err != nil || port < 1 || port > 65535 {
		return Endpoint{}, fmt.Errorf("listen port %q is not a port the renderer emits", v[i+1:])
	}
	addr := v[:i]
	if addr == "" || strings.ContainsAny(addr, " \t\r\n\x00") {
		return Endpoint{}, fmt.Errorf("listen address %q is not a plain literal", addr)
	}
	return Endpoint{Address: addr, Port: port}, nil
}

// parseMountLine parses "mount <name> -> <path> (read-only=yes|no)". The
// read-only tail is structural (the renderer always emits it); its value is
// taken verbatim — a drifted value re-emits as drift, it is not an error.
func parseMountLine(line string) (managedMount, error) {
	rest := strings.TrimPrefix(line, "mount ")
	arrow := strings.Index(rest, " -> ")
	if arrow <= 0 {
		return managedMount{}, fmt.Errorf("mount line %q has no name -> path arrow", line)
	}
	name := rest[:arrow]
	if name == "" || strings.ContainsAny(name, " \t") {
		return managedMount{}, fmt.Errorf("mount name %q is not a single token", name)
	}
	tail := rest[arrow+len(" -> "):]
	ro := false
	switch {
	case strings.HasSuffix(tail, " (read-only=yes)"):
		ro = true
		tail = strings.TrimSuffix(tail, " (read-only=yes)")
	case strings.HasSuffix(tail, " (read-only=no)"):
		tail = strings.TrimSuffix(tail, " (read-only=no)")
	default:
		return managedMount{}, fmt.Errorf("mount line %q does not close with the (read-only=…) axis", line)
	}
	if tail == "" {
		return managedMount{}, fmt.Errorf("mount line %q carries no path", line)
	}
	return managedMount{Name: name, Path: tail, ReadOnly: ro}, nil
}

// parseAuthzLine parses "authz <mount> <principal> <access>". The mount
// must be the mount the row follows (rows are grouped); the access word is
// taken verbatim from the renderer's four-state vocabulary — a drifted word
// is a parse refusal (the renderer never emits one), folding to Drift at
// the evidence layer.
func parseAuthzLine(line, mount string) (PrincipalAccess, error) {
	fields := strings.Fields(strings.TrimPrefix(line, "authz "))
	if len(fields) != 3 {
		return PrincipalAccess{}, fmt.Errorf("authz line %q is not a three-token row (mount principal access)", line)
	}
	rowMount, principal, word := fields[0], fields[1], fields[2]
	if rowMount != mount {
		return PrincipalAccess{}, fmt.Errorf("authz row names mount %q but follows mount %q (rows follow their own mount)", rowMount, mount)
	}
	access := rights.DisplayPermission(word)
	if !accessVocabulary[access] {
		return PrincipalAccess{}, fmt.Errorf("authz access word %q is not a value the renderer emits (RW/RO/NONE/DENY)", word)
	}
	return PrincipalAccess{Principal: principal, Access: access}, nil
}

// observedPlanBody re-emits a parsed plan through the renderer's exact byte
// layout (header + listen + sorted mount lines). The result digests
// comparably to a rendered artifact BY CONSTRUCTION: both sides pass through
// the same render core.
func observedPlanBody(p parsedPlan) string {
	mounts := make([]managedMount, len(p.Mounts))
	copy(mounts, p.Mounts)
	sortMounts(mounts)
	var b strings.Builder
	b.WriteString(managedHeader)
	fmt.Fprintf(&b, "listen %s:%d\n", p.Listen.Address, p.Listen.Port)
	for _, m := range mounts {
		b.WriteString(m.render())
	}
	return b.String()
}

// --- 汇总 ----------------------------------------------------------------

// Observation is one three-evidence observation of the WebDAV face. Each
// axis keeps its own verdict — folding into availability never rewrites an
// axis (a self-attested generation is not "served"; a serving face is not
// "this generation").
type Observation struct {
	Loaded       L1Result `json:"loaded"`
	Face         L2Result `json:"face"`
	Plan         L3Result `json:"plan"`
	Availability string   `json:"availability"`
}

// Observe runs the full three-level chain against the live generation (nil
// = nothing runs in this process): L1 checks the generation identity, L2
// probes the protocol face with the probe credentials (ProbeCredential
// contract), L3 re-emits the loaded plan — the re-emission digest covers
// the authorization rows (naslo-klu ④: the plan grammar parses authz rows,
// so a drifted authorization face is drift, never a silent pass). Input-
// shape errors are typed 422 (the render refuses before any evidence is
// built).
func Observe(ctx context.Context, client *http.Client, live LoadedFace, in RenderInput, probe ProbeCredential) (Observation, error) {
	art, err := Render(in)
	if err != nil {
		return Observation{}, err
	}
	mounts := make([]managedMount, 0, len(in.Mounts))
	for _, m := range in.Mounts {
		mounts = append(mounts, managedMount{Name: m.Name, Path: m.Path, ReadOnly: m.ReadOnly, Access: m.Access})
	}
	sortMounts(mounts)
	l1 := observeLoadedFace(live, art)
	l2 := observeFace(ctx, client, live, mounts, probe)
	l3 := CompareLoaded(art, loadedBodyOf(live))
	return Observation{
		Loaded:       l1,
		Face:         l2,
		Plan:         l3,
		Availability: FoldAvailability(l1.Outcome, l2.Outcome, l3.Outcome),
	}, nil
}

func loadedBodyOf(live LoadedFace) string {
	if live == nil {
		return ""
	}
	return live.LoadedBody()
}

// FoldAvailability folds the three axes into the repo's existing
// availability vocabulary (storage: Available/Unavailable/Unknown).
// Unknown dominates (不可观察 ≠ 健康), then any confirmed negative
// (Unavailable), then all positive (Available).
func FoldAvailability(l1 L1Outcome, l2 L2Outcome, l3 L3Outcome) string {
	switch {
	case l2 == FaceUnknown || l3 == PlanUnknown:
		return storage.AvailabilityUnknown
	case l1 == GenerationAbsent || l2 == FaceNotServed || l3 == PlanDrift:
		return storage.AvailabilityUnavailable
	default:
		return storage.AvailabilityAvailable
	}
}
