package nfs

// NFS 观察器(naslo-0t4.4;docs/architecture.md §5.2;三级证据链形状照
// smb observer.go 裁剪,腿对应物按 NFS 的证据面改写)。各级 typed、互不
// 冒充(§5.2:配置可解析、reload 成功和服务可用是三种不同证据;
// lessons/config-mutation.md §1:写后必观察,观察不重放):
//
//	L1 配置已装载 — 只读 `exportfs -v`(命令类 nfs.exportfs.list)询问
//	   当前内核导出表,断言本片段的导出路径都在表里。表已装载是必要非
//	   充分证据——不证明 mountd 在应答(那是 L2 的职责)。观察链永不
//	   改写(§4.2 观察是只读刷新;装载动词 exportfs -ra 只属于
//	   Control.Apply 管线——2026-10-05 审查裁决,原 L1 用 -ra 是观察即
//	   写+Apply 双重 reload+非 root 误折叠三重违纪)。工具缺席时本腿
//	   typed EXEC_CLASS_UNREGISTERED(调用前预检,零副作用)。
//	L2 协议面枚举 — 真实 `showmount -e <addr>`(命令类
//	   nfs.showmount.query)。mountd 的导出枚举 = 导出表正在被协议面
//	   服务的证据;枚举里能看到本片段的导出路径 = 本 binding 的实际
//	   效果证据。连接被拒/程序未注册是正面负证据(NotServed);超时
//	   等不可判定结局落 Unknown——不可观察 ≠ 不在服务。
//	L3 渲染重发射 — 读回片段文件 → 解析 exports 语法 → 渲染核重发射
//	   → digest 比较。漂移 = 宿主对 NAS 片段文件的手改(含注释与空白);
//	   渲染器自身的输入错误是 typed 拒绝,不进证据层。
//
// 汇总落 storage 既有 availability 词汇(Available/Unavailable/Unknown,
// 不发明第二套):任一轴 Unknown → Unknown;任一轴确证负 → Unavailable;
// 全正 → Available。折叠是一次性呈现映射,三轴在 Observation 里逐轴保留。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"sort"
	"strings"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// --- L1:配置已装载(证据:exportfs -v 内核导出表询问) -------------------

// L1Outcome 是一次内核导出表询问的三态结局。
type L1Outcome string

const (
	// ExportLoaded:exportfs -v 跑成、表解析成功,且本片段的导出路径都
	// 在当前内核导出表里(必要非充分——不证明 mountd 在应答)。
	ExportLoaded L1Outcome = "Loaded"
	// ExportNotLoaded:表解析成功但本片段的导出路径缺席——导出没有被
	// 装进内核表(确证负;detail 携带缺席路径)。
	ExportNotLoaded L1Outcome = "NotLoaded"
	// ExportListUnknown:证据通道没产结果(工具缺席/被杀/exit≠0/stderr
	// 携带 exportfs 诊断/输出不可解析)。本机实测非 root 的 -v exit 0
	// 却打 etab 锁错误——exit code 永不单独作数,通道损坏 = Unknown,
	// 不可观察 ≠ 未装载。
	ExportListUnknown L1Outcome = "Unknown"
)

// L1Result 是 L1 证据。Paths 携带解析出的内核导出表(path → 客户端串),
// 供上层呈现与逐 binding 定位。
type L1Result struct {
	Outcome L1Outcome           `json:"outcome"`
	Detail  string              `json:"detail,omitempty"`
	Paths   map[string][]string `json:"-"`
}

// ListLoadedTable 经 nfs.exportfs.list(exportfs -v)只读询问当前内核
// 导出表,并断言 expected 的全部导出路径都在表里。观察面永不改写
// (§4.2)。返回的 error 只在证据通道失败时非 nil(EXEC_* 结局);表
// 内容的判定进 Outcome,不是 error。
func ListLoadedTable(ctx context.Context, expected []string) (L1Result, error) {
	res, err := executil.Run(ctx, ClassExportfsList, ExportfsListArgs(), nil)
	if err != nil {
		return L1Result{Outcome: ExportListUnknown,
			Detail: fmt.Sprintf("export-table channel failed: %v", err)}, err
	}
	if res.ExitCode != 0 {
		return L1Result{Outcome: ExportListUnknown,
			Detail: fmt.Sprintf("exportfs exited %d: %s", res.ExitCode, firstLine(res.Stderr))}, nil
	}
	// 本机实测(nfs-utils 3.1.1):非 root 的 -v exit 0 且 stderr 打 etab
	// 锁错误——exit 0 不作数;stderr 携带 exportfs 诊断 = 通道损坏。
	if strings.Contains(string(res.Stderr), "exportfs:") {
		return L1Result{Outcome: ExportListUnknown,
			Detail: fmt.Sprintf("exportfs printed a diagnostic despite exit 0: %s", firstLine(res.Stderr))}, nil
	}
	paths, perr := parseExportfsTable(string(res.Stdout))
	if perr != nil {
		return L1Result{Outcome: ExportListUnknown,
			Detail: fmt.Sprintf("exportfs output did not parse as an export table: %v", perr)}, nil
	}
	if missing, ok := coversExpected(paths, expected); !ok {
		return L1Result{Outcome: ExportNotLoaded, Paths: paths,
			Detail: fmt.Sprintf("the kernel export table does not carry the NAS exports: %v", missing)}, nil
	}
	return L1Result{Outcome: ExportLoaded, Paths: paths,
		Detail: "the kernel export table carries every NAS export (loaded is necessary, not sufficient)"}, nil
}

// parseExportfsTable parses `exportfs -v` output:
//
//	/path/to/export  client(options)
//
// one line per served client spec (nfs-utils prints path + client specs);
// the first token is the absolute export path, the rest are client specs.
// Blank lines are skipped; a non-path-shaped line is a parse refusal (the
// output did not form a table — Unknown, never a verdict). A clean empty
// output is a valid empty table (zero exports). The line shape is golden-
// pinned in observer_test.go; the real-binary root pin (full table from a
// live nfsd) belongs to the VM root vertical (f7k.5).
func parseExportfsTable(out string) (map[string][]string, error) {
	paths := map[string][]string{}
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimRight(raw, " \t\r")
		if strings.TrimSpace(line) == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) < 2 || !strings.HasPrefix(fields[0], "/") {
			return nil, fmt.Errorf("export table line is not path-shaped: %q", raw)
		}
		paths[fields[0]] = append(paths[fields[0]], fields[1:]...)
	}
	return paths, nil
}

// --- L2:协议面枚举(证据:showmount 导出列表) ---------------------------

// L2Outcome 是一次 showmount 枚举的三态结局。
type L2Outcome string

const (
	// Served:mountd 应答且本片段的全部导出路径都在枚举里(binding 的
	// 实际效果证据)。
	Served L2Outcome = "Served"
	// NotServed:mountd 应答但枚举缺本片段路径(确证负:导出没有被
	// 协议面服务),或 stderr 携带 errno 111(Connection refused)/
	// Program not registered(确证负:没有 NFS 服务在应答)。两种都
	// 是正面负证据;"Unable to receive" 无 errno 111 不在此列——网络
	// 不可达 ≠ 无服务,落 Unknown(naslo-ptcm E)。
	NotServed L2Outcome = "NotServed"
	// ServedUnknown:超时/不可判定结局——证据通道没产结果。不可观察
	// ≠ 不在服务(§5.2 词汇纪律)。
	ServedUnknown L2Outcome = "Unknown"
)

// L2Result 是 L2 证据。Paths 携带解析出的导出枚举(path → 客户端串),
// 供上层呈现与逐 binding 定位。
type L2Result struct {
	Outcome L2Outcome           `json:"outcome"`
	Detail  string              `json:"detail,omitempty"`
	Paths   map[string][]string `json:"-"`
}

// runProbe 是 showmount 探测腿的 executil 注入缝(生产 = executil.Run;
// stderr 样本矩阵的 seam 钉测面——分诊词表是后端行为,按实机词形钉死,
// 不凭记忆)。
var runProbe = executil.Run

// QueryExports 经 nfs.showmount.query 命令类对 address 做一次导出枚举。
func QueryExports(ctx context.Context, address string) (L2Result, error) {
	if err := ValidateProbeAddress(address); err != nil {
		return L2Result{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nfs L2 probe: %v", err), "address", address)
	}
	res, err := runProbe(ctx, ClassShowmountQuery, ShowmountArgs(address), nil)
	if err != nil {
		return L2Result{Outcome: ServedUnknown,
			Detail: fmt.Sprintf("probe channel failed: %v", err)}, err
	}
	if res.ExitCode != 0 {
		stderr := string(res.Stderr)
		// 负证据分诊(naslo-ptcm E 收窄;实机词形钉测在 vertical_test.go,
		// seam 样本矩阵在 observer_test.go):确证负只结算 errno 111
		// (Connection refused)与 Program not registered——rpcbind/
		// mountd 明确不在应答。其余一律不可判定:"Unable to receive"
		// 不携带 errno 111 时涵盖 errno 113(No route to host)等网络
		// 不可达形态(同词形;本机 nfs-utils 3.1.1 构建甚至不打 errno
		// 注)——网络不可达 ≠ 无服务,误折 NotServed 会让 Apply 把网络
		// 故障结算成 provably-dead。
		switch {
		case strings.Contains(stderr, "errno 111"),
			strings.Contains(stderr, "Program not registered"):
			return L2Result{Outcome: NotServed,
				Detail: fmt.Sprintf("no NFS service answering at %s: %s", address, firstLine(res.Stderr))}, nil
		default:
			return L2Result{Outcome: ServedUnknown,
				Detail: fmt.Sprintf("showmount exited %d: %s", res.ExitCode, firstLine(res.Stderr))}, nil
		}
	}
	paths, perr := parseShowmount(string(res.Stdout))
	if perr != nil {
		return L2Result{Outcome: ServedUnknown,
			Detail: fmt.Sprintf("showmount succeeded but its output did not parse: %v", perr)}, nil
	}
	return L2Result{Outcome: Served, Detail: "mountd answered the export query", Paths: paths}, nil
}

// parseShowmount parses `showmount -e` output:
//
//	Export list for <host>:
//	/path           client1 client2 ...
//
// A line's first whitespace token is the export path, the rest are client
// tokens. Blank lines and the header are skipped; an unparsable non-blank
// line fails the parse (the output did not form an export list — Unknown,
// never a negative verdict).
func parseShowmount(out string) (map[string][]string, error) {
	paths := map[string][]string{}
	sawAny := false
	for _, raw := range strings.Split(out, "\n") {
		line := strings.TrimRight(raw, " \t\r")
		if strings.TrimSpace(line) == "" || strings.HasPrefix(line, "Export list for") {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) == 0 || !strings.HasPrefix(fields[0], "/") {
			return nil, fmt.Errorf("export list line is not path-shaped: %q", raw)
		}
		sawAny = true
		paths[fields[0]] = fields[1:]
	}
	if !sawAny {
		return nil, fmt.Errorf("export list carries no export lines")
	}
	return paths, nil
}

// coversExpected 断言 expected 的全部路径都出现在 mountd 的枚举里。
// ok=false 是"有路径没被服务"的确证负事实。
func coversExpected(list map[string][]string, expected []string) (missing []string, ok bool) {
	for _, p := range expected {
		if _, found := list[p]; !found {
			missing = append(missing, p)
		}
	}
	return missing, len(missing) == 0
}

// --- L3:渲染重发射(证据:digest 漂移) ---------------------------------

// L3Outcome 是一次渲染重发射比对的三态结局。
type L3Outcome string

const (
	RenderedMatch   L3Outcome = "Match"
	RenderedDrift   L3Outcome = "Drift"
	RenderedUnknown L3Outcome = "Unknown"
)

// L3Result 是 L3 证据。L3 断言 NAS 片段文件的字节身份:读回字节与渲染
// 产物逐字节相等 → Match;任何字节差异 → Drift(诊断分级同 smb:
// 空字节=证据缺失;注释/空白外改动=重发射可复现;管理值改动=最危险)。
type L3Result struct {
	Outcome        L3Outcome `json:"outcome"`
	Diagnosis      string    `json:"diagnosis,omitempty"`
	ExpectedDigest string    `json:"expectedDigest,omitempty"`
	ObservedDigest string    `json:"observedDigest,omitempty"`
}

// CompareRendered 读回 fragment(调用方从磁盘读取的当前片段字节),与
// 渲染产物做 digest 比较;漂移时用与渲染同一渲染核的重发射做诊断分级。
// RenderInput 自身渲染失败是输入形状 bug(typed 422 上抛)。
func CompareRendered(in RenderInput, fragment []byte) (L3Result, error) {
	artifact, err := Render(in)
	if err != nil {
		return L3Result{}, err
	}
	observed := digestOf(string(fragment))
	if observed == artifact.Digest {
		return L3Result{Outcome: RenderedMatch,
			Diagnosis:      "fragment bytes are byte-identical to the rendered artifact",
			ExpectedDigest: artifact.Digest, ObservedDigest: observed}, nil
	}
	if len(fragment) == 0 {
		return L3Result{Outcome: RenderedUnknown,
			Diagnosis:      "fragment bytes are empty: nothing was read back",
			ExpectedDigest: artifact.Digest, ObservedDigest: observed}, nil
	}
	parsed, perr := parseExports(string(fragment))
	if perr != nil {
		return L3Result{Outcome: RenderedDrift,
			Diagnosis:      fmt.Sprintf("fragment no longer parses as an exports file: %v", perr),
			ExpectedDigest: artifact.Digest, ObservedDigest: observed}, nil
	}
	// 重发射携带观察片段自己的 header 实例 UID(naslo-lim.2 词形:UID 是
	// 管理面的一部分——宿主改了 UID 就是改了管理值,如实漂移,不回填输
	// 入侧的 UID 掩盖)。
	markerUID, _ := ManagedUID(string(fragment))
	remitted := digestOf(observedManagedBody(parsed, markerUID))
	if remitted == artifact.Digest {
		return L3Result{Outcome: RenderedDrift,
			Diagnosis:      "fragment bytes changed outside the emitted facts (comments/whitespace): re-emission through the renderer reproduces the artifact",
			ExpectedDigest: artifact.Digest, ObservedDigest: observed}, nil
	}
	return L3Result{Outcome: RenderedDrift,
		Diagnosis:      "fragment re-emits to a different digest: the host changed managed entries",
		ExpectedDigest: artifact.Digest, ObservedDigest: observed}, nil
}

// digestOf is the managed-body digest: the same SHA-256 hex encoding the
// renderer applies to its artifact body.
func digestOf(body string) string {
	sum := sha256.Sum256([]byte(body))
	return hex.EncodeToString(sum[:])
}

// --- exports 语法解析(观察核;golden 钉测见 observer_test.go) ----------

// ParsedExports 是一份 exports 片段的解析形状:逐条目路径 + 客户端规格。
type ParsedExports struct {
	Entries []parsedEntry
}

// parseExports parses the /etc/exports fragment grammar: one export per
// line, "<absolute-path> <client-spec>...", client specs are
// "<pattern>(<options>)" or a bare "<pattern>" (nfs-utils defaults — the
// observer keeps the bare shape so re-emission honestly drifts). Full-line
// '#' comments are skipped; a '#' anywhere else is a parse REFUSAL — the
// renderer never emits one and nfs-utils' own mid-line semantics are not
// guessed here (缺列不猜).
func parseExports(body string) (ParsedExports, error) {
	p := ParsedExports{}
	for lineno, raw := range strings.Split(body, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		hash := strings.IndexRune(line, '#')
		if hash >= 0 {
			return ParsedExports{}, fmt.Errorf("line %d: '#' inside an entry is not accepted by this parser", lineno+1)
		}
		fields := strings.Fields(line)
		if len(fields) < 2 {
			return ParsedExports{}, fmt.Errorf("line %d: entry must carry a path and at least one client spec: %q", lineno+1, raw)
		}
		if !strings.HasPrefix(fields[0], "/") {
			return ParsedExports{}, fmt.Errorf("line %d: export path must be absolute: %q", lineno+1, fields[0])
		}
		entry := parsedEntry{Path: fields[0]}
		for _, spec := range fields[1:] {
			pattern, opts, err := splitClientSpec(spec)
			if err != nil {
				return ParsedExports{}, fmt.Errorf("line %d: %v", lineno+1, err)
			}
			entry.Clients = append(entry.Clients, parsedClient{Pattern: pattern, ReadOnly: derivesReadOnly(opts)})
		}
		p.Entries = append(p.Entries, entry)
	}
	return p, nil
}

// splitClientSpec splits one client spec into pattern and options: either
// "pattern" (bare, no options) or "pattern(opt,opt)" (one paren pair, at
// the tail).
func splitClientSpec(spec string) (pattern string, opts string, err error) {
	open := strings.IndexRune(spec, '(')
	switch {
	case open < 0:
		return spec, "", nil
	case open == 0:
		return "", "", fmt.Errorf("client spec %q has an empty pattern", spec)
	case !strings.HasSuffix(spec, ")"):
		return "", "", fmt.Errorf("client spec %q does not close its option list", spec)
	}
	if strings.ContainsRune(spec[open+1:len(spec)-1], ')') {
		return "", "", fmt.Errorf("client spec %q carries nested parentheses", spec)
	}
	return spec[:open], spec[open+1 : len(spec)-1], nil
}

// derivesReadOnly maps a client spec's option list onto the render axis:
// an explicit "ro" wins, an explicit "rw" reads rw; a spec carrying NEITHER
// reads rw (the exports default) so re-emission honestly reproduces a
// drift against the host's bare/defaulted spec.
func derivesReadOnly(opts string) bool {
	for _, o := range strings.Split(opts, ",") {
		switch strings.TrimSpace(o) {
		case "ro":
			return true
		case "rw":
			return false
		}
	}
	return false
}

// observedManagedBody re-emits the parsed fragment through the renderer's
// exact byte layout (header carrying the observed fragment's own instance
// UID + entries in the renderer's sorted order, client specs in the
// renderer's sorted order). The result digests comparably to a rendered
// artifact BY CONSTRUCTION: both sides pass through the same normalization
// (entry path order, client pattern order) and the same render() core.
func observedManagedBody(p ParsedExports, uid string) string {
	entries := make([]parsedEntry, len(p.Entries))
	copy(entries, p.Entries)
	for i := range entries {
		clients := make([]parsedClient, len(entries[i].Clients))
		copy(clients, entries[i].Clients)
		sort.Slice(clients, func(a, b int) bool { return clients[a].Pattern < clients[b].Pattern })
		entries[i].Clients = clients
	}
	sort.Slice(entries, func(i, j int) bool { return entries[i].Path < entries[j].Path })
	var b strings.Builder
	b.WriteString(managedHeaderFor(uid))
	for _, e := range entries {
		b.WriteString(e.render())
	}
	return b.String()
}

// --- 汇总:availability 词汇(不发明第二套) -----------------------------

// Observation is one three-evidence observation of the NFS surface. Each
// axis keeps its own verdict — folding into availability never rewrites an
// axis (a reloaded table is not "served", a serving mountd is not "the
// fragment is intact").
type Observation struct {
	Loaded       L1Result `json:"loaded"`
	Served       L2Result `json:"served"`
	Rendered     L3Result `json:"rendered"`
	Availability string   `json:"availability"`
}

// Observe runs the full three-level chain: L1 read-only queries the kernel
// export table (exportfs -v), L2 enumerates the served exports (showmount),
// L3 compares the current fragment bytes to the rendered artifact.
// expectedPaths are the render input's paths — the L1/L2 axes judge the
// binding's actual effect (the loaded table and the served list must both
// carry them).
//
// Probe-channel failures fold into their own axis as Unknown, never
// poisoning the siblings (三证据互不冒充).
func Observe(ctx context.Context, address string, fragment []byte, in RenderInput) (Observation, error) {
	if err := ValidateProbeAddress(address); err != nil {
		return Observation{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("nfs observe: %v", err), "address", address)
	}
	if _, err := Render(in); err != nil {
		return Observation{}, err
	}
	paths := make([]string, 0, len(in.Exports))
	for _, e := range in.Exports {
		paths = append(paths, e.Path)
	}
	l1, _ := ListLoadedTable(ctx, paths)
	l2, _ := QueryExports(ctx, address)
	if l2.Outcome == Served && len(paths) > 0 {
		if missing, ok := coversExpected(l2.Paths, paths); !ok {
			l2.Outcome = NotServed
			l2.Detail = fmt.Sprintf("mountd answered but the NAS exports are missing from the served list: %v", missing)
		}
	}
	l3, err := CompareRendered(in, fragment)
	if err != nil {
		return Observation{}, err
	}
	return Observation{
		Loaded:       l1,
		Served:       l2,
		Rendered:     l3,
		Availability: FoldAvailability(l1.Outcome, l2.Outcome, l3.Outcome),
	}, nil
}

// FoldAvailability folds the three axes into the repo's existing
// availability vocabulary (storage: Available/Unavailable/Unknown).
// Unknown dominates (不可观察 ≠ 健康), then any confirmed negative
// (Unavailable), then all positive (Available). 唯一的涵盖例外:L1 通道
// 损坏(如生产非 root 读锁)而 L2 已确证服务本片段路径且 L3 全等时
// 不降级——mountd 的枚举正来自装载表,L1 的"已装载"事实被更强的协议
// 面证据涵盖;没有这个涵盖,非 root nasd 的 NFS binding 会永久 Unknown。
func FoldAvailability(l1 L1Outcome, l2 L2Outcome, l3 L3Outcome) string {
	switch {
	case l2 == Served && l3 == RenderedMatch && (l1 == ExportLoaded || l1 == ExportListUnknown):
		return storage.AvailabilityAvailable
	case l1 == ExportListUnknown || l2 == ServedUnknown || l3 == RenderedUnknown:
		return storage.AvailabilityUnknown
	case l1 == ExportNotLoaded || l2 == NotServed || l3 == RenderedDrift:
		return storage.AvailabilityUnavailable
	default:
		return storage.AvailabilityAvailable
	}
}

// firstLine extracts the first non-empty line of a bounded stderr capture
// for evidence details.
func firstLine(b []byte) string {
	for _, line := range strings.Split(string(b), "\n") {
		if t := strings.TrimSpace(line); t != "" {
			return t
		}
	}
	return ""
}
