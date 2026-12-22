package container

// engine.go — 引擎身份探测(naslo-tp9 裁决腿):docker 钉为唯一受支持的
// 容器引擎,podman 兼容 socket/CLI 如实 typed 拒绝,不走兼容层伪装支持
// (docs/architecture.md §7 引擎裁决段,2026-10-07)。
//
// 判别设计与在案证据(原则 9:后端行为差异只能实机钉死;kok VM 轮 probe
// 逐字字节 tests/vm/build/podman-dialect-probe-20261007-090909.log 与
// -probe2-20261007-090938.log,不入 git 的 runtime 产物,判别样本已逐字
// 固化为本包 testdata/podman-network-ls-array.json):
//
//	podman shim(docker 包装器)在 probe 腿流上输出 banner
//	  「Emulate Docker CLI using podman」(kok 两腿逐字在案);
//	`network ls --format json --filter label=…` 答 pretty JSON 数组
//	  (24 行 563 字节,首字节 '['),非 docker 的 NDJSON 行流;空集
//	  3 字节非 0 字节;`inspect --format {{json .IPAM.Config}}` Go 模板
//	  字段路径报错。provider 的逐行 NDJSON 解析面对该形状首行即失败。
//
// 判别 = 一次性两腿确认(全部既有只读类,经注入 Run 缝,零新增词表):
//
//	腿1 ClassVersion(version --format {{.Server.Version}}):流上出现
//	    podman banner → podman 判别(与退出码无关;banner 优先于一切
//	    退出码事实);exit 0 且 Server.Version 行可读 → 进腿2。
//	腿2 ClassNetworkList(network ls --format json --filter
//	    label=com.docker.compose.project=nas-0000000000000000,全零派生
//	    项目:与任何真实应用的项目名碰撞概率 2^-64):
//	    0 字节或可过 docker NDJSON 解析面 → 真 docker(绿);
//	    首字节 '[' → podman 数组方言(podman 判别);
//	    其余 → 不可读。
//
// 三个事实、三个 typed 词,互不合并(纪律 5/6:诚实降级 + 确定性/瞬态
// 分开):
//
//   - podman 判别 → CodeEngineUnsupported(422 TERMINAL,latch:判别是
//     二进制的确定事实,重探不会改变;重试永不自愈);
//   - 探测失败(docker 在场但 version/ls 拨不通——daemon 未起、腿被杀)
//     → CodeRuntimeUnavailable(503 RETRY_READ,不 latch:可能自愈,
//     下一个动词重探);
//   - 真 docker → 绿,latch,后续动词照常。
//
// 残差(诚实登记,不掩饰):banner 可被 /etc/containers/nodocker 静默
// (banner 文本自证);被静默的 shim 若连 version 输出也仿得可读,则本
// 探测放行,其数组方言在 ps/network 的 NDJSON 解析面失败,落入 settle
// 既有诚实不可证臂(park + RuntimeUnavailable)——完整性不受损,可用性
// 受损且原因可查(park 记录带解析错)。对 podman 输出形状的进一步正向
// 判别需实机字节,kok 在案字节之外不臆测(原则 9)。

import (
	"context"
	"fmt"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// EngineIdentity is the one-time engine identification outcome (the
// provider's latched state and the assembly startup-log face).
type EngineIdentity string

const (
	// engineUnprobed is the zero value: no probe has answered yet. A
	// separate sentinel (not EngineUnknown) keeps "no answer ever" apart
	// from "the last probe failed and the next verb re-probes" — both
	// drive a re-probe, but only the latter is a reportable state.
	engineUnprobed EngineIdentity = ""
	// EngineDocker: the engine answered the probe legs within the pinned
	// docker wire dialect — the only supported identity.
	EngineDocker EngineIdentity = "docker"
	// EnginePodman: the podman docker-emulation shim answered — typed
	// refusal for every lifecycle verb, latched (a deterministic fact).
	EnginePodman EngineIdentity = "podman"
	// EngineUnknown: the probe legs could not be read (daemon down, leg
	// killed, unreadable answer) — NOT latched; the next verb re-probes.
	EngineUnknown EngineIdentity = "unknown"
)

// podmanBanner is the podman docker-emulation wrapper's identity banner,
// verbatim from the kok probe bytes (naslo-tp9; the trailing
// "Create /etc/containers/nodocker to quiet msg." hint is not matched —
// only the identity sentence is load-bearing).
const podmanBanner = "Emulate Docker CLI using podman"

// engineProbeProject is the all-zero derivation-shape project for the
// dialect leg's label filter: it matches projectRe (the argv policy holds)
// while colliding with no real app's derived project (2^-64).
const engineProbeProject = "nas-0000000000000000"

// EngineProbeProject mirrors engineProbeProject for harnesses that script
// the provider's legs across packages (appsruntime tests): the probe
// dialect leg's argv is NetworkListArgs(EngineProbeProject), and a script
// that pins the full call sequence must recognize it.
const EngineProbeProject = engineProbeProject

// Evidence arms named in the typed refusal details (可回查的事实归属).
const (
	podmanBannerEvidence = `the podman emulation banner "Emulate Docker CLI using podman" answered the engine probe (kok probe naslo-tp9)`
	podmanArrayEvidence  = "network ls --format json answered a pretty-printed JSON array, not the docker NDJSON stream; the empty set is 3 bytes, not 0 (kok probe naslo-tp9)"
)

// CodeEngineUnsupported rejection builder (the wire word is declared and
// defined in codes.go). The message is the honest capability statement the
// ticket adjudication pins: the podman compatibility layer is unsupported
// because its wire dialect cannot feed the pinned docker parse faces.
func engineUnsupported(bin, evidence string) error {
	return errs.E(CodeEngineUnsupported,
		"the podman docker-emulation layer is unsupported: the engine dialect is wire-incompatible with the pinned docker faces; install Docker Engine",
		"bin", bin, "evidence", evidence)
}

// hasPodmanBanner scans BOTH streams of one probe answer for the shim
// banner: the kok probe logs record the banner verbatim but not its stream,
// and guessing the stream would be exactly the invention 原则 9 forbids.
func hasPodmanBanner(res executil.Result) bool {
	return strings.Contains(string(res.Stdout), podmanBanner) ||
		strings.Contains(string(res.Stderr), podmanBanner)
}

// versionLine trims one readable Server.Version answer: non-empty, at most
// 64 bytes, visible ASCII without whitespace. The bound is deliberately
// loose — dev builds and distro suffixes ("27.0.0-dev", "20.10.7+azure")
// are legitimate docker answers; this leg proves the daemon answered the
// docker version wire, it does not semver-validate.
func versionLine(stdout []byte) string {
	v := strings.TrimSpace(string(stdout))
	if v == "" || len(v) > 64 {
		return ""
	}
	for i := 0; i < len(v); i++ {
		if v[i] <= 0x20 || v[i] >= 0x7f {
			return ""
		}
	}
	return v
}

// wireDialect is the network-ls answer's shape family (the leg-2 facts).
type wireDialect int

const (
	wireUnreadable wireDialect = iota // neither pinned dialect: probe failure, not an identity
	wireNDJSON                        // docker: empty set 0 bytes, else one JSON object per line
	wireArray                         // podman: a (pretty-printed) JSON array — first byte '['
)

// networkWireDialect classifies one network-ls stdout against the two
// pinned dialects. The docker arm keeps the honest full parse (empty set IS
// the pinned docker empty answer; a listed row must parse as an NDJSON
// object carrying the project label) so a real docker can never be
// misidentified by byte trivia alone.
func networkWireDialect(stdout []byte) wireDialect {
	if strings.TrimSpace(string(stdout)) == "" {
		return wireNDJSON
	}
	if strings.HasPrefix(strings.TrimSpace(string(stdout)), "[") {
		return wireArray
	}
	if _, err := parseNetworkList(stdout, engineProbeProject); err != nil {
		return wireUnreadable
	}
	return wireNDJSON
}

// probeEngine runs the ONE-TIME identity confirmation for the engine behind
// the registered classes: leg 1 (version) decides on the banner or hands to
// leg 2 (network-ls wire dialect). Every answer is one of the three typed
// facts — never a silent pass. Runs through the injected seam so tests
// script every arm.
func probeEngine(ctx context.Context, run RunFunc, env []string, bin string) (EngineIdentity, error) {
	// Leg 1 — the version class (existing read-only, cancel-safe).
	res, err := run(ctx, ClassVersion, VersionArgs(), env)
	if hasPodmanBanner(res) {
		return EnginePodman, engineUnsupported(bin, podmanBannerEvidence)
	}
	if err != nil {
		return EngineUnknown, RuntimeUnavailable(fmt.Sprintf(
			"container engine identity probe failed: the version leg did not answer: %v", err))
	}
	if res.ExitCode != 0 {
		return EngineUnknown, RuntimeUnavailable(fmt.Sprintf(
			"container engine identity probe failed: the version leg exited %d: %s",
			res.ExitCode, truncate(strings.TrimSpace(string(res.Stderr)))))
	}
	if versionLine(res.Stdout) == "" {
		return EngineUnknown, RuntimeUnavailable(
			"container engine identity probe failed: the version leg answered no readable server version")
	}
	// Leg 2 — the dialect leg (existing read-only network-ls class under
	// the all-zero project filter).
	lres, lerr := run(ctx, ClassNetworkList, NetworkListArgs(engineProbeProject), env)
	if hasPodmanBanner(lres) {
		return EnginePodman, engineUnsupported(bin, podmanBannerEvidence)
	}
	if lerr != nil {
		return EngineUnknown, RuntimeUnavailable(fmt.Sprintf(
			"container engine identity probe failed: the network-list leg did not answer: %v", lerr))
	}
	if lres.ExitCode != 0 {
		return EngineUnknown, RuntimeUnavailable(fmt.Sprintf(
			"container engine identity probe failed: the network-list leg exited %d: %s",
			lres.ExitCode, truncate(strings.TrimSpace(string(lres.Stderr)))))
	}
	switch networkWireDialect(lres.Stdout) {
	case wireNDJSON:
		return EngineDocker, nil
	case wireArray:
		return EnginePodman, engineUnsupported(bin, podmanArrayEvidence)
	default:
		return EngineUnknown, RuntimeUnavailable(fmt.Sprintf(
			"container engine identity probe failed: the network-list answer %q is neither pinned dialect",
			truncate(strings.TrimSpace(string(lres.Stdout)))))
	}
}

// engineGate is the every-verb entry: it answers nil (proceed — true
// docker), the latched podman refusal, or the uncached probe failure. The
// probe runs at most once per provider until it answers a LATCHING fact
// (docker green / podman); a probe failure stays uncached because it may
// self-heal (daemon starts later) — the next verb re-probes (纪律 6:
// 确定性事实 latch,瞬态事实重试). The lock is held across the probe legs:
// concurrent first verbs serialize behind one bounded probe instead of
// stampeding the engine.
func (p *Provider) engineGate(ctx context.Context) error {
	p.engineMu.Lock()
	defer p.engineMu.Unlock()
	if p.engine == engineUnprobed {
		id, err := probeEngine(ctx, p.run, p.env, p.bin)
		if id == EngineDocker || id == EnginePodman {
			p.engine = id
		}
		p.engineErr = err
	}
	return p.engineErr
}

// ProbeEngineIdentity is the assembly startup-log face: the same probe
// through the production seam (executil.Run against the registered
// classes). Callers must have run RegisterClasses(bin) first; the outcome
// is the startup log's engine fact — docker (serve), podman (typed refusal
// at every verb; log the shim distinctly from docker absence), or unknown
// (probe failed; verbs re-probe). It never mutates engine state.
func ProbeEngineIdentity(ctx context.Context, bin string, env []string) (EngineIdentity, error) {
	return probeEngine(ctx, executil.Run, env, bin)
}
