package s3gateway

// S3 网关观察器(naslo-lim.5;docs/architecture.md §5.2/§5.3;三级证据链
// 形状照 smb/webdav observer.go 裁剪,证据面按外部进程 + S3 协议形态改写)。
// 各级 typed、互不冒充(§5.2:配置可解析、reload 成功和服务可用是三种
// 不同证据;lessons/config-mutation.md §1:写后必观察,观察不重放):
//
//	L1 可达性 — 网关健康面:plan 声明了 health path ⇒ GET <health>(实机
//	   200);未声明 ⇒ 退化为 TCP 端口证明(连接建立 = 有监听者,归属
//	   歧义如实记录:端口应答者未必是本网关)。连接被拒 = 正面负证据;
//	   其余(超时/不可达)= Unknown——不可观察 ≠ 健康。
//	   归属纪律(webdav 同款):控制面没有本进程存活子进程时不做外部
//	   协议探测——计划端口上的第三方监听者永不冒充本网关;进程内没有
//	   存活子进程本身就是确证负证据(L1 直接 negative)。
//	L2 协议面 — 真实 S3 探测(进程内 SigV4 客户端,s3client.go):探测
//	   凭据(装配层接线,root/admin 角色)ListBuckets → 逐 binding
//	   HeadBucket(bucket 在协议面应答 = binding 的实际效果)→ 逐
//	   binding 授权核对:GetBucketPolicy 活体字节与 plan 授权行渲染的
//	   policy 文档全等(授权面写后读;无策略声明 ↔ NoSuchBucketPolicy
//	   也是全等)。bucket 缺席(404)= 确证负;403(S3 语义同时掩盖
//	   「缺席」与「无权」)/探测凭据签名被拒/超时 = Unknown。探测凭据
//	   缺席 ⇒ L2 如实 Unknown(不可观察 ≠ 健康,webdav ProbeCredential
//	   同款)。
//	L3 落盘 plan 重发射 — 装载的 plan 字节(落盘文件)→ 解析 → 与渲染
//	   同一发射核重发射 → digest 比较。漂移 = 落盘基线不再是这一代
//	   (渲染→落盘→digest 链的读回腿;缺席参数不回填——解析只认发射
//	   核的语法,绝不给缺行补默认)。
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
	"net"
	"strconv"
	"strings"
	"syscall"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// ProbeCredentials 是 L2 协议探测的凭据(装配层接线;root 或 admin 角色
// ——角色 user 连 ListBuckets 都看不到 bucket 集,做不了观察面)。零值
// = 未接线 ⇒ L2 如实 Unknown,绝不虚标 Available。
type ProbeCredentials struct {
	AccessKey string
	SecretKey string
	// TLSInsecure 是探测通道的证书核验声明(自签网关装配显式声明)。
	TLSInsecure bool
}

// nonZero reports whether credentials were wired.
func (p ProbeCredentials) nonZero() bool { return p.AccessKey != "" && p.SecretKey != "" }

// LoadedFace 是观察面看到的本进程运行代际(control 的存活子进程实现;
// 测试注入脚本实现)。nil = 本进程没有运行中的网关子进程。
type LoadedFace interface {
	// Alive reports whether the gateway child is still running.
	Alive() bool
	// PlanDigest is the loaded generation's plan digest (the render→persist
	// anchor the control started).
	PlanDigest() string
	// PlanBody is the loaded plan bytes (the persisted file's content).
	PlanBody() string
	// Endpoint is the gateway S3 base URL the child was started with.
	Endpoint() string
	// HealthPath is the plan's health declaration ("" = absent).
	HealthPath() string
}

// digestOf is the managed-body digest: the same SHA-256 hex encoding the
// renderer applies to its artifact body.
func digestOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// --- L1:可达性(证据:健康面 / 端口证明) ---------------------------------

// L1Outcome 是一次可达性核对的结局。
type L1Outcome string

const (
	// Reachable:健康面应答 200(plan 声明了 health)或端口可建立连接
	// (未声明 health;归属歧义在 Detail 如实记录)。
	Reachable L1Outcome = "Reachable"
	// Unreachable:连接被拒——确证负(无监听者)。
	Unreachable L1Outcome = "Unreachable"
	// L1Unknown:健康面给出非 200/不可判定的应答,或端口探测不可判定。
	L1Unknown L1Outcome = "Unknown"
)

// L1Result 是 L1 证据。
type L1Result struct {
	Outcome L1Outcome `json:"outcome"`
	Detail  string    `json:"detail,omitempty"`
}

func observeReachability(ctx context.Context, client *Client, live LoadedFace, in RenderInput) L1Result {
	if live == nil {
		return L1Result{Outcome: Unreachable,
			Detail: "no NAS-managed gateway child runs in this process; the face is not NAS-served (no external probe: a third-party listener on the planned port must never be attributed to this gateway)"}
	}
	if !live.Alive() {
		return L1Result{Outcome: Unreachable,
			Detail: "the NAS-managed gateway child has exited"}
	}
	if in.HealthPath != "" {
		err := client.Health(ctx, in.HealthPath)
		if err == nil {
			return L1Result{Outcome: Reachable,
				Detail: "the health endpoint answers 200 at the plan's health path"}
		}
		return foldProbeErr(err, "health endpoint")
	}
	// 未声明 health path:退化为 TCP 端口证明(归属歧义如实记录)。
	d := net.Dialer{Timeout: client.Timeout}
	conn, err := d.DialContext(ctx, "tcp", hostPortOf(client.Base))
	if err == nil {
		conn.Close()
		return L1Result{Outcome: Reachable,
			Detail: "TCP connection established (a listener accepts at the planned endpoint; with no health path declared the listener's identity is not proven by this probe alone — the protocol face is L2)"}
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return L1Result{Outcome: Unreachable,
			Detail: "connection refused (no listener at the planned endpoint)"}
	}
	return L1Result{Outcome: L1Unknown,
		Detail: fmt.Sprintf("the port proof did not decide: %v", err)}
}

// hostPortOf extracts host:port from a base URL (best effort; a malformed
// base is an assembly bug surfaced by the probe failing, not by a panic).
func hostPortOf(base string) string {
	s := strings.TrimPrefix(base, "http://")
	s = strings.TrimPrefix(s, "https://")
	if i := strings.IndexByte(s, '/'); i >= 0 {
		s = s[:i]
	}
	return s
}

// foldProbeErr folds a probe transport/S3 error into an L1 verdict:
// refused = negative; everything else stays undecided. Kept in lockstep
// with the L2 wording.
func foldProbeErr(err error, what string) L1Result {
	var s3err *S3Error
	if asS3Error(err, &s3err) {
		return L1Result{Outcome: L1Unknown,
			Detail: fmt.Sprintf("%s did not decide: %v", what, s3err)}
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return L1Result{Outcome: Unreachable,
			Detail: "connection refused (no listener at the face)"}
	}
	return L1Result{Outcome: L1Unknown, Detail: fmt.Sprintf("%s did not decide: %v", what, err)}
}

// --- L2:协议面(证据:真实 S3 探测 + 授权字节比对) -----------------------

// L2Outcome 是一次协议面枚举与授权核对的三态结局。
type L2Outcome string

const (
	// FaceServed:每个 binding 的 bucket 在协议面应答且授权字节与 plan 全等。
	FaceServed L2Outcome = "Served"
	// FaceNotServed:无本进程子进程、某 bucket 确证缺席、或授权与 plan 相悖
	// ——确证的「实际效果与 plan 不符」。
	FaceNotServed L2Outcome = "NotServed"
	// FaceUnknown:探测通道没产结果(超时/403/凭据被拒/探测凭据未接线)。
	// 不可观察 ≠ 不在服务(§5.2 词汇纪律)。
	FaceUnknown L2Outcome = "Unknown"
)

// BucketProbe 是一个 binding 的协议面探测记录。Verdict 是显式结局分类
// (webdav MountVerdict 同款纪律:结局是数据,不是字符串约定)。
type BucketProbe struct {
	Bucket  string       `json:"bucket"`
	Verdict ProbeVerdict `json:"verdict"`
	// Present 是 bucket 存在性的直接证据(HeadBucket 200/404;403 时不定)。
	Present string `json:"present,omitempty"`
	// PolicyMatch 是授权字节的写后读结局(= 全等 / drifted / absent-but-
	// declared / undecided;无 grant 声明 + 活体无策略也是全等)。
	PolicyMatch string `json:"policyMatch,omitempty"`
	Detail      string `json:"detail,omitempty"`
}

// ProbeVerdict 是单 bucket 探测的三值结局(折叠进 L2 三态)。
type ProbeVerdict string

const (
	// ProbePositive:计入正面(应答且授权与 plan 一致)。
	ProbePositive ProbeVerdict = "positive"
	// ProbeUndecided:探测通道没产结果。不可观察 ≠ 不在服务。
	ProbeUndecided ProbeVerdict = "undecided"
	// ProbeNegative:确证负(bucket 缺席/授权相悖)。
	ProbeNegative ProbeVerdict = "negative"
)

// policyMatchVerbs 是 PolicyMatch 的封闭词汇(证据,不是散文)。
const (
	PolicyEqual             = "equal"
	PolicyDrifted           = "drifted"
	PolicyAbsentDeclared    = "absent-as-declared"
	PolicyPresentUndeclared = "present-but-undeclared"
	PolicyUndecided         = "undecided"
)

// L2Result 是 L2 证据。
type L2Result struct {
	Outcome L2Outcome     `json:"outcome"`
	Detail  string        `json:"detail,omitempty"`
	Probes  []BucketProbe `json:"probes,omitempty"`
}

// observeFace enumerates the protocol face and checks every binding's
// authorization bytes against the plan. probe credentials unset ⇒ Unknown
// (the face may be alive; the probe cannot cross the SigV4 gate, and an
// unobservable face is never folded into healthy).
func observeFace(ctx context.Context, client *Client, live LoadedFace, buckets []managedBucket, probe ProbeCredentials) L2Result {
	if live == nil {
		return L2Result{Outcome: FaceNotServed,
			Detail: "no NAS-managed gateway child runs in this process; the protocol face is not probed (third-party listeners are never attributed)"}
	}
	if !live.Alive() {
		return L2Result{Outcome: FaceNotServed,
			Detail: "the NAS-managed gateway child has exited; the face is not serving"}
	}
	if !probe.nonZero() {
		return L2Result{Outcome: FaceUnknown,
			Detail: "the assembly wired no probe credentials; the S3 face cannot be observed (unobservable is not healthy)"}
	}
	res := L2Result{}
	undecided, negative := false, false
	for _, b := range buckets {
		p := probeBucketFace(ctx, client, b, probe)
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
		res.Detail = "the protocol face does not carry the plan's buckets/grants as rendered"
	default:
		res.Outcome = FaceServed
		res.Detail = "every planned bucket answers on the protocol face with authorization bytes equal to the plan"
	}
	return res
}

// probeBucketFace probes one binding: HeadBucket(存在性)+ GetBucketPolicy
// 与 plan 授权行的 policy 文档字节比对(授权面写后读)。
func probeBucketFace(ctx context.Context, client *Client, b managedBucket, probe ProbeCredentials) BucketProbe {
	p := BucketProbe{Bucket: b.Name}
	herr := client.HeadBucket(ctx, b.Name)
	var hs3 *S3Error
	switch {
	case herr == nil:
		p.Present = "yes"
	case asS3Error(herr, &hs3) && hs3.Status == 404:
		p.Present = "no"
		p.Verdict = ProbeNegative
		p.Detail = "the bucket is absent from the protocol face (HEAD answered 404)"
		return p
	case asS3Error(herr, &hs3) && hs3.Status == 403:
		// S3 语义:403 同时掩盖「缺席」与「无权」——不猜,如实 undecided。
		p.Verdict = ProbeUndecided
		p.Present = "undecided"
		p.Detail = "undecided: HEAD answered 403 (S3 hides existence behind authorization; re-check the probe credentials' role)"
		return p
	default:
		p.Verdict = ProbeUndecided
		p.Present = "undecided"
		p.Detail = "undecided: " + probeErrText(herr)
		return p
	}

	want := policyDocument(b.Name, b.Grants)
	got, gerr := client.GetBucketPolicy(ctx, b.Name)
	switch {
	case gerr == nil:
		if want == "" {
			p.PolicyMatch = PolicyPresentUndeclared
			p.Verdict = ProbeNegative
			p.Detail = "the plan declares no grants but the face carries a live policy (the plan does not match the served authorization)"
			return p
		}
		if got == want {
			p.PolicyMatch = PolicyEqual
			p.Verdict = ProbePositive
			p.Detail = "the bucket answers and its live policy bytes equal the plan's grant rendering"
		} else {
			p.PolicyMatch = PolicyDrifted
			p.Verdict = ProbeNegative
			p.Detail = "the live policy bytes differ from the plan's grant rendering (authorization drift is evidence, never silently re-applied)"
		}
	case errors.Is(gerr, ErrNoSuchBucketPolicy):
		if want == "" {
			p.PolicyMatch = PolicyAbsentDeclared
			p.Verdict = ProbePositive
			p.Detail = "the bucket answers with no policy, as the plan declares"
		} else {
			p.PolicyMatch = PolicyDrifted
			p.Verdict = ProbeNegative
			p.Detail = "the plan declares grants but the face carries no policy (NoSuchBucketPolicy)"
		}
	default:
		p.PolicyMatch = PolicyUndecided
		p.Verdict = ProbeUndecided
		p.Detail = "undecided: " + probeErrText(gerr)
	}
	return p
}

// probeErrText folds a probe error into detail text (refused stays a named
// negative shape for L1; here every error is detail, verdicts live in the
// Verdict field).
func probeErrText(err error) string {
	var s3err *S3Error
	if asS3Error(err, &s3err) {
		return s3err.Error()
	}
	if errors.Is(err, syscall.ECONNREFUSED) {
		return "connection refused (no listener at the face)"
	}
	return err.Error()
}

// --- L3:落盘 plan 重发射(证据:确认基线读回) ----------------------------

// L3Outcome 是一次落盘 plan 重发射比对的结局。
type L3Outcome string

const (
	PlanMatch   L3Outcome = "Match"
	PlanDrift   L3Outcome = "Drift"
	PlanUnknown L3Outcome = "Unknown"
)

// L3Result 是 L3 证据:落盘 plan 字节经同一发射核重发射后与期望代际
// digest 全等 → Match。差异 = 落盘基线不再是这一代(Drift);没有可
// 比对的字节 = 证据缺失(Unknown)。
type L3Result struct {
	Outcome        L3Outcome `json:"outcome"`
	Diagnosis      string    `json:"diagnosis,omitempty"`
	ExpectedDigest string    `json:"expectedDigest,omitempty"`
	ObservedDigest string    `json:"observedDigest,omitempty"`
}

// CompareLoaded compares the loaded plan body against the expected
// artifact: re-parse → re-emit through the render core → digest. The parse
// is lenient and the re-emission bypasses the validators(webdav 同款纪律:
// 漂移是证据事实,不是输入形状 422)。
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
		Diagnosis:      "the loaded plan re-emits to a different digest: the persisted baseline does not carry this generation",
		ExpectedDigest: expected.Digest, ObservedDigest: observed}
}

// --- plan 语法解析(观察核;golden 钉测见 observer_test.go) ---------------

// parsedPlan 是一份 plan 体的解析形状。
type parsedPlan struct {
	// InstanceUID 是 managed header 携带的实例 UID(naslo-lim.2;缺失 =
	// 空串——重发射如实缺 UID,与渲染产物必然漂移)。
	InstanceUID   string
	Gateway       Endpoint
	Admin         *Endpoint
	Root          string
	Iam           string
	Region        string
	Health        string
	TLSOff        bool
	TLSCert       string
	TLSKey        string
	Metadata      MetadataMode
	SidecarDir    string
	ReadOnly      bool
	BucketLinks   bool
	VersioningDir string
	Buckets       []managedBucket
}

// parsePlan parses the serving-plan grammar (the renderer's byte layout):
//
//	# <managed header>
//	gateway <address>:<port>
//	[admin <address>:<port>]
//	root <path>
//	iam <path>
//	region <token>
//	[health <path>]
//	tls off | tls <cert> <key>
//	metadata xattr | nometa | sidecar <dir>
//	readonly <bool>
//	bucketlinks <bool>
//	[versioning-dir <path>]
//	bucket <name> -> <dir>
//	[grant <bucket> <account> <action>…]
//
// Header/blank lines are skipped; gateway/root/iam/region/tls/metadata/
// readonly/bucketlinks are required exactly once (the renderer always emits
// them); grant rows follow their own bucket line; any other line is a parse
// refusal(缺列不猜——渲染核从不发射;观察侧绝不给缺行补默认,naslo-5cq)。
func parsePlan(body string) (parsedPlan, error) {
	p := parsedPlan{}
	// managed header 携带的实例 UID 随解析保留(naslo-lim.2:重发射按观察
	// 体自己的 UID 复现——宿主改了 UID 就是改了管理面,如实漂移,不回填
	// 期望侧的 UID 掩盖)。
	if uid, ok := ManagedUID(body); ok {
		p.InstanceUID = uid
	}
	current := -1 // index of the bucket the following grant rows belong to
	required := map[string]bool{
		"gateway": false, "root": false, "iam": false, "region": false,
		"tls": false, "metadata": false, "readonly": false, "bucketlinks": false,
	}
	for lineno, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		word := line
		if i := strings.IndexByte(line, ' '); i >= 0 {
			word = line[:i]
		}
		switch word {
		case "gateway":
			if required["gateway"] {
				return parsedPlan{}, fmt.Errorf("line %d: a second gateway line is not part of the plan grammar", lineno+1)
			}
			ep, err := parseHostPortLine(strings.TrimSpace(strings.TrimPrefix(line, "gateway ")))
			if err != nil {
				return parsedPlan{}, fmt.Errorf("line %d: %v", lineno+1, err)
			}
			p.Gateway = ep
			required["gateway"] = true
		case "admin":
			if p.Admin != nil {
				return parsedPlan{}, fmt.Errorf("line %d: a second admin line is not part of the plan grammar", lineno+1)
			}
			ep, err := parseHostPortLine(strings.TrimSpace(strings.TrimPrefix(line, "admin ")))
			if err != nil {
				return parsedPlan{}, fmt.Errorf("line %d: %v", lineno+1, err)
			}
			p.Admin = &ep
		case "root", "iam":
			v := strings.TrimSpace(strings.TrimPrefix(line, word+" "))
			if v == "" {
				return parsedPlan{}, fmt.Errorf("line %d: %s line carries no path", lineno+1, word)
			}
			if word == "root" {
				if required["root"] {
					return parsedPlan{}, fmt.Errorf("line %d: a second root line is not part of the plan grammar", lineno+1)
				}
				p.Root, required["root"] = v, true
			} else {
				if required["iam"] {
					return parsedPlan{}, fmt.Errorf("line %d: a second iam line is not part of the plan grammar", lineno+1)
				}
				p.Iam, required["iam"] = v, true
			}
		case "region":
			if required["region"] {
				return parsedPlan{}, fmt.Errorf("line %d: a second region line is not part of the plan grammar", lineno+1)
			}
			v := strings.TrimSpace(strings.TrimPrefix(line, "region "))
			if v == "" {
				return parsedPlan{}, fmt.Errorf("line %d: region line carries no token", lineno+1)
			}
			p.Region, required["region"] = v, true
		case "health":
			v := strings.TrimSpace(strings.TrimPrefix(line, "health "))
			if v == "" {
				return parsedPlan{}, fmt.Errorf("line %d: health line carries no path", lineno+1)
			}
			p.Health = v
		case "tls":
			if required["tls"] {
				return parsedPlan{}, fmt.Errorf("line %d: a second tls line is not part of the plan grammar", lineno+1)
			}
			rest := strings.TrimSpace(strings.TrimPrefix(line, "tls "))
			switch rest {
			case "off":
				p.TLSOff = true
			default:
				fields := strings.Fields(rest)
				if len(fields) != 2 {
					return parsedPlan{}, fmt.Errorf("line %d: tls is either 'off' or '<cert> <key>' (the renderer never emits another shape)", lineno+1)
				}
				p.TLSCert, p.TLSKey = fields[0], fields[1]
			}
			required["tls"] = true
		case "metadata":
			if required["metadata"] {
				return parsedPlan{}, fmt.Errorf("line %d: a second metadata line is not part of the plan grammar", lineno+1)
			}
			rest := strings.TrimSpace(strings.TrimPrefix(line, "metadata "))
			fields := strings.Fields(rest)
			switch {
			case len(fields) == 1 && (fields[0] == string(MetadataXattr) || fields[0] == string(MetadataNometa)):
				p.Metadata = MetadataMode(fields[0])
			case len(fields) == 2 && fields[0] == string(MetadataSidecar):
				p.Metadata, p.SidecarDir = MetadataSidecar, fields[1]
			default:
				return parsedPlan{}, fmt.Errorf("line %d: metadata %q is not a shape the renderer emits (xattr|nometa|sidecar <dir>)", lineno+1, rest)
			}
			required["metadata"] = true
		case "readonly", "bucketlinks":
			v := strings.TrimSpace(strings.TrimPrefix(line, word+" "))
			var val bool
			switch v {
			case "true":
				val = true
			case "false":
				val = false
			default:
				return parsedPlan{}, fmt.Errorf("line %d: %s %q is not a boolean the renderer emits", lineno+1, word, v)
			}
			if word == "readonly" {
				p.ReadOnly, required["readonly"] = val, true
			} else {
				p.BucketLinks, required["bucketlinks"] = val, true
			}
		case "versioning-dir":
			v := strings.TrimSpace(strings.TrimPrefix(line, "versioning-dir "))
			if v == "" {
				return parsedPlan{}, fmt.Errorf("line %d: versioning-dir line carries no path", lineno+1)
			}
			if p.VersioningDir != "" {
				return parsedPlan{}, fmt.Errorf("line %d: a second versioning-dir line is not part of the plan grammar", lineno+1)
			}
			p.VersioningDir = v
		case "bucket":
			rest := strings.TrimPrefix(line, "bucket ")
			arrow := strings.Index(rest, " -> ")
			if arrow <= 0 {
				return parsedPlan{}, fmt.Errorf("bucket line %q has no name -> dir arrow", line)
			}
			name, dir := rest[:arrow], rest[arrow+len(" -> "):]
			if name == "" || strings.ContainsAny(name, " \t") || dir == "" || strings.ContainsAny(dir, " \t") {
				return parsedPlan{}, fmt.Errorf("bucket line %q is not a two-token mapping", line)
			}
			p.Buckets = append(p.Buckets, managedBucket{Name: name, DirName: dir})
			current = len(p.Buckets) - 1
		case "grant":
			if current < 0 {
				return parsedPlan{}, fmt.Errorf("line %d: a grant row precedes any bucket line (rows follow their bucket)", lineno+1)
			}
			fields := strings.Fields(strings.TrimPrefix(line, "grant "))
			if len(fields) < 3 {
				return parsedPlan{}, fmt.Errorf("grant line %q is not (bucket account action…)", line)
			}
			if fields[0] != p.Buckets[current].Name {
				return parsedPlan{}, fmt.Errorf("grant row names bucket %q but follows bucket %q (rows follow their own bucket)", fields[0], p.Buckets[current].Name)
			}
			g := Grant{Account: fields[1], Actions: append([]string{}, fields[2:]...)}
			b := &p.Buckets[current]
			if len(b.Grants) > 0 && b.Grants[len(b.Grants)-1].Account == g.Account {
				// 渲染核给一个账户只发一行;重发射按行序聚合能复原多行输入,
				// 但渲染产物永不携带——如实当作漂移形状拒绝。
				return parsedPlan{}, fmt.Errorf("grant line %q repeats the previous account (the renderer emits one row per account)", line)
			}
			b.Grants = append(b.Grants, g)
		default:
			return parsedPlan{}, fmt.Errorf("line %d: %q matches no plan grammar production", lineno+1, raw)
		}
	}
	for k, seen := range required {
		if !seen {
			return parsedPlan{}, fmt.Errorf("the plan carries no %s line (the renderer always emits it; absence is drift, not a default)", k)
		}
	}
	return p, nil
}

// parseHostPortLine splits "<address>:<port>" on the last colon (IPv6
// literals keep their colons) and pins the port range the renderer emits.
func parseHostPortLine(v string) (Endpoint, error) {
	i := strings.LastIndexByte(v, ':')
	if i < 0 {
		return Endpoint{}, fmt.Errorf("endpoint value %q has no address:port shape", v)
	}
	port, err := strconv.Atoi(v[i+1:])
	if err != nil || port < 1 || port > 65535 {
		return Endpoint{}, fmt.Errorf("endpoint port %q is not a port the renderer emits", v[i+1:])
	}
	addr := v[:i]
	if addr == "" || strings.ContainsAny(addr, " \t\r\n\x00") {
		return Endpoint{}, fmt.Errorf("endpoint address %q is not a plain literal", addr)
	}
	return Endpoint{Address: addr, Port: port}, nil
}

// observedPlanBody re-emits a parsed plan through the renderer's exact byte
// layout. The result digests comparably to a rendered artifact BY
// CONSTRUCTION: both sides pass through the same emission core. The header
// carries the instance id parsed from the observed body (parsePlan), so a
// tampered id re-emits as-is and honestly drifts against the expected
// generation instead of being papered over.
func observedPlanBody(p parsedPlan) string {
	buckets := make([]managedBucket, len(p.Buckets))
	copy(buckets, p.Buckets)
	sortBuckets(buckets)
	var b strings.Builder
	b.WriteString(managedHeaderFor(p.InstanceUID))
	fmt.Fprintf(&b, "gateway %s:%d\n", p.Gateway.Address, p.Gateway.Port)
	if p.Admin != nil {
		fmt.Fprintf(&b, "admin %s:%d\n", p.Admin.Address, p.Admin.Port)
	}
	fmt.Fprintf(&b, "root %s\n", p.Root)
	fmt.Fprintf(&b, "iam %s\n", p.Iam)
	fmt.Fprintf(&b, "region %s\n", p.Region)
	if p.Health != "" {
		fmt.Fprintf(&b, "health %s\n", p.Health)
	}
	if p.TLSOff {
		b.WriteString("tls off\n")
	} else {
		fmt.Fprintf(&b, "tls %s %s\n", p.TLSCert, p.TLSKey)
	}
	if p.Metadata == MetadataSidecar {
		fmt.Fprintf(&b, "metadata sidecar %s\n", p.SidecarDir)
	} else {
		fmt.Fprintf(&b, "metadata %s\n", p.Metadata)
	}
	fmt.Fprintf(&b, "readonly %t\n", p.ReadOnly)
	fmt.Fprintf(&b, "bucketlinks %t\n", p.BucketLinks)
	if p.VersioningDir != "" {
		fmt.Fprintf(&b, "versioning-dir %s\n", p.VersioningDir)
	}
	for _, bk := range buckets {
		fmt.Fprintf(&b, "bucket %s -> %s\n", bk.Name, bk.DirName)
		for _, g := range bk.Grants {
			fmt.Fprintf(&b, "grant %s %s", bk.Name, g.Account)
			for _, a := range g.Actions {
				fmt.Fprintf(&b, " %s", a)
			}
			b.WriteString("\n")
		}
	}
	return b.String()
}

// sortBuckets is the render core's deterministic bucket order.
func sortBuckets(buckets []managedBucket) {
	for i := 1; i < len(buckets); i++ {
		for j := i; j > 0 && buckets[j].Name < buckets[j-1].Name; j-- {
			buckets[j], buckets[j-1] = buckets[j-1], buckets[j]
		}
	}
}

// --- 汇总 ----------------------------------------------------------------

// Observation is one three-evidence observation of the S3 gateway face.
// Each axis keeps its own verdict — folding into availability never
// rewrites an axis.
type Observation struct {
	Reachability L1Result `json:"reachability"`
	Face         L2Result `json:"face"`
	Plan         L3Result `json:"plan"`
	Availability string   `json:"availability"`
}

// Observe runs the full three-level chain: L1 reachability, L2 the S3
// protocol face with the probe credentials (ProbeCredentials contract; each
// bucket's live policy bytes are compared against the plan's grant
// rendering), L3 the persisted plan re-emission. Input-shape errors are
// typed 422 (the render refuses before any evidence is built).
func Observe(ctx context.Context, client *Client, live LoadedFace, in RenderInput, probe ProbeCredentials) (Observation, error) {
	art, err := Render(in)
	if err != nil {
		return Observation{}, err
	}
	buckets := make([]managedBucket, 0, len(in.Buckets))
	for _, b := range in.Buckets {
		grants, gerr := grantsFace(b.Grants)
		if gerr != nil {
			return Observation{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("bucket %q: %v", b.Name, gerr), "nameKey", b.Name)
		}
		buckets = append(buckets, managedBucket{Name: b.Name, DirName: b.DirName, Grants: grants})
	}
	sortBuckets(buckets)
	l1 := observeReachability(ctx, client, live, in)
	l2 := observeFace(ctx, client, live, buckets, probe)
	loaded := ""
	if live != nil {
		loaded = live.PlanBody()
	}
	l3 := CompareLoaded(art, loaded)
	return Observation{
		Reachability: l1,
		Face:         l2,
		Plan:         l3,
		Availability: FoldAvailability(l1.Outcome, l2.Outcome, l3.Outcome),
	}, nil
}

// FoldAvailability folds the three axes into the repo's existing
// availability vocabulary (storage: Available/Unavailable/Unknown).
// Unknown dominates (不可观察 ≠ 健康), then any confirmed negative
// (Unavailable), then all positive (Available).
func FoldAvailability(l1 L1Outcome, l2 L2Outcome, l3 L3Outcome) string {
	switch {
	case l1 == L1Unknown || l2 == FaceUnknown || l3 == PlanUnknown:
		return storage.AvailabilityUnknown
	case l1 == Unreachable || l2 == FaceNotServed || l3 == PlanDrift:
		return storage.AvailabilityUnavailable
	default:
		return storage.AvailabilityAvailable
	}
}
