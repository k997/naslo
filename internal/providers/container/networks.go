package container

// networks.go — compose 项目应用网的引擎读回(naslo-temb):隔离 ensure
// 的输入缝。Up 之后,应用网归属、driver 与子网只能从引擎读回,
// 不从声明转抄(internal/domain/apps/isolation.go 推导第 1 步;
// integrations/*/network_isolation_test.go 的纪律)。
//
// 引擎方言登记(原则 9:后端行为差异实机钉死;采证 2026-10-06,本机
// docker 29.2.1 + Docker Compose 5.0.2,字节级):
//
//	docker network ls --format json --filter label=com.docker.compose.project=<proj>
//	  → NDJSON 行流(空集 0 字节,与 compose ps 同方言);每行一个 JSON
//	    对象,关注键:Name(网络名)、Labels(逗号拼接的 "k=v" 串,无标签
//	    为空串——不是对象)。compose 建的网络携带
//	    com.docker.compose.project=<proj> 标签。
//	docker network inspect --format '{{json .IPAM.Config}}' <name>...
//	  → --format 模板每名渲染一次:N 名输出 N 个以 \n 结尾的 JSON 数组,
//	    argv 序(逐行数组流;单名退化为同形状一行)。无 IPAM 配置的网络
//	    渲染字面 `null` 行。naslo-nn63 实机补钉多名形状(2026-10-18,
//	    本机 docker 29.2.1,字节级):两名输出
//	    `[{"Subnet":"192.168.160.0/20","Gateway":"192.168.160.1"}]\n
//	    [{"Subnet":"192.168.176.0/20","Gateway":"192.168.176.1"}]\n`。
//	docker inspect --format '{{json .NetworkSettings.Networks}}' <name>...
//	  → --format 模板每名渲染一次:N 名输出 N 个以 \n 结尾的 JSON 对象,
//	    argv 序(容器 inspect 与网络 inspect 同一客户端机制)。对象的键是
//	    网络名(值是端点配置,本面只读键)。naslo-4bf6 实机补钉
//	    (2026-10-19,本机 docker 29.2.1,字节级):任何网络 namespace 都
//	    渲染非空对象——none 模式渲染 `{"none":{…}}`、host 模式渲染
//	    `"host"` 键、用户定义网渲染其引擎名(键位与 NetworkMode 无关,
//	    attachment 键集是 netns 的完整事实)。空对象/`null` 不在本引擎
//	    在案方言之内,如实落不可证臂(不把方言漂移误读成「无附着」)。
//
// --format 模板由 docker 客户端求值,字段形状取决于服务端应答;本面只
// 解析真 Docker 方言。engineGate 在读回前拒绝 Podman shim,其 dialect
// 拒绝由 engine provider tests 实测钉住。解析失败一律落入 settle 的
// 诚实不可证臂,不猜测字段。
//
// 两条腿都经 settle(三臂合同:每条腿同一条裁决链,provider.go 注):
// 只读、幂等、CancelSafe;无自己的超时/重试逻辑。

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"net/netip"
	"regexp"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// Command class names (the registry keys; argv.go 同词汇).
const (
	// ClassNetworkList lists the compose project's networks (NDJSON).
	ClassNetworkList = "docker.network.ls"
	// ClassNetworkInspect reads one network's IPAM config (the subnet
	// authority; the ONLY parse face for subnets).
	ClassNetworkInspect = "docker.network.inspect"
	// ClassInspectNetworks reads containers' ACTUAL network attachments
	// ({{json .NetworkSettings.Networks}}) — the isolation ensure's
	// attachment leg (naslo-4bf6): a Generic compose may reference another
	// app's network with external:true, and such a network carries no
	// project label, so it is invisible to the label-filtered listing.
	ClassInspectNetworks = "docker.inspect.networks"
)

// composeProjectLabel 是 compose 打在项目网络上的归属标签(实机采证见
// 文件头;键名逐字)。
const composeProjectLabel = "com.docker.compose.project"

// composeNetworkRe pins the compose-derived network name shape: compose
// names project networks <project>_<key>, and the project is ONLY ever the
// naming.go derivation or a recorded original project name (naslo-q8s4p
// taken-over instances; argv.go projectRe 同款两词形,值来源钉在 provider
// 缝的 registry 记录).
var composeNetworkRe = regexp.MustCompile(`^(?:nas-[0-9a-f]{16}|[a-z0-9][a-z0-9_-]{0,254})_[a-z0-9][a-z0-9._-]{0,63}$`)

// CmdNetworks is the receipt/park vocabulary word for both network legs
// (the receipt's Leg.Command; the domain adapter never surfaces it beyond
// park diagnostics).
const CmdNetworks = "networks"

// NetworkListArgs builds the project-scoped network listing argv.
func NetworkListArgs(project string) []string {
	return []string{"network", "ls", "--format", "json",
		"--filter", "label=" + composeProjectLabel + "=" + project}
}

// NetworkInspectArgs builds the IPAM read argv for one or more networks.
func NetworkInspectArgs(names []string) []string {
	return append([]string{"network", "inspect", "--format", "{{json .IPAM.Config}}"}, names...)
}

// networkListPolicy pins the listing argv: the label filter value is pinned
// to the addressing word shapes (argv.go projectRe) — an arbitrary project
// never reaches spawn.
func networkListPolicy() executil.ArgvPolicy {
	return func(args []string) error {
		want := []string{"network", "ls", "--format", "json", "--filter"}
		if len(args) != 6 {
			return fmt.Errorf("argv must be [network ls --format json --filter label=<k=v>], got %q", args)
		}
		for i, lit := range want {
			if args[i] != lit {
				return fmt.Errorf("argv[%d] = %q, want %q", i, args[i], lit)
			}
		}
		v, ok := strings.CutPrefix(args[5], "label="+composeProjectLabel+"=")
		if !ok {
			return fmt.Errorf("filter %q must be label=%s=<project>", args[5], composeProjectLabel)
		}
		if !projectRe.MatchString(v) {
			return fmt.Errorf("project name %q is outside the pinned addressing shapes (derived, or a recorded taken-over project)", v)
		}
		return nil
	}
}

// networkInspectPolicy pins the IPAM read argv: at least one network name,
// every name inside the compose-derived grammar.
func networkInspectPolicy() executil.ArgvPolicy {
	return func(args []string) error {
		if len(args) < 4 {
			return fmt.Errorf("argv must be [network inspect --format {{json .IPAM.Config}} <name>...], got %q", args)
		}
		if args[0] != "network" || args[1] != "inspect" || args[2] != "--format" || args[3] != "{{json .IPAM.Config}}" {
			return fmt.Errorf("argv must be [network inspect --format {{json .IPAM.Config}} <name>...], got %q", args)
		}
		for _, n := range args[4:] {
			if !composeNetworkRe.MatchString(n) {
				return fmt.Errorf("network name %q is outside the compose-derived naming scheme", n)
			}
		}
		return nil
	}
}

// containerNetworksInspectPolicy pins the attachment-read argv: at least
// one container name, every name inside the compose-derived container
// naming scheme (the ps read-back is the only way a name enters argv —
// the same grammar the health inspect pins).
func containerNetworksInspectPolicy() executil.ArgvPolicy {
	return func(args []string) error {
		if len(args) < 4 {
			return fmt.Errorf("argv must be [inspect --format {{json .NetworkSettings.Networks}} <container>...], got %q", args)
		}
		if args[0] != "inspect" || args[1] != "--format" || args[2] != "{{json .NetworkSettings.Networks}}" {
			return fmt.Errorf("argv must be [inspect --format {{json .NetworkSettings.Networks}} <container>...], got %q", args)
		}
		for _, n := range args[3:] {
			if !containerRe.MatchString(n) {
				return fmt.Errorf("container name %q is outside the compose-derived naming scheme", n)
			}
		}
		return nil
	}
}

// composeNetwork is one listing row (only the fields this face reads; the
// engine emits more — unknown keys are ignored, the label fact is verified
// client-side against the server-side filter).
type composeNetwork struct {
	Name   string `json:"Name"`
	Driver string `json:"Driver"`
	Labels string `json:"Labels"`
}

// ipamConfig is one inspect row of the IPAM array.
type ipamConfig struct {
	Subnet string `json:"Subnet"`
}

// AppNetworkSubnets reads back one app's compose-project networks and their
// IPv4/IPv6 subnets — the isolation ensure's INPUT (the network facts are
// the engine's, never the compose declaration's). Rootful Docker isolation
// is accepted only for project-scoped bridge networks; Docker's cross-bridge
// contract is independently exercised by the real Docker isolation tests.
// The label-filtered listing cannot see networks the project only REFERENCES
// (another app's network attached with external:true carries no project
// label), so the read also covers the project containers' ACTUAL
// attachments (naslo-4bf6): every attachment key must be one of the
// project's own networks. Honest arms:
//
//   - empty listing (no network for the project) is a typed
//     DEPENDENCY_BLOCKED: a project without an app network has no
//     isolation scope, the caller must refuse the start;
//   - any unprovable leg (kill/unparseable after 重驱+裁决) settles
//     Known=false and degrades to typed RuntimeUnavailable + park —
//     the caller refuses the start on that too;
//   - subnets are returned verbatim (v6 included: appnet.Plan owns the
//     v4-only shape and typed-rejects what it cannot rule);
//   - a container attachment outside the project's own networks
//     (including the ambient "bridge"/"host" nets: the engine renders
//     every netns as a non-empty attachment map — 文件头方言登记) is a
//     typed DEPENDENCY_BLOCKED naming the container and the network;
//   - a container that renders NO attachment map (not the engine's
//     dialect, 文件头) leaves the netns unprovable — typed
//     DEPENDENCY_BLOCKED, never a silent pass (fail-closed).
func (p *Provider) AppNetworkSubnets(ctx context.Context, appID string) ([]netip.Prefix, error) {
	// p.spec 走 Registry 解析 + Spec.Validate(appID 形状/绝对路径预算在
	// 任何 spawn 之前 typed 拒绝);本面只消费寻址项目名(派生词或已接管
	// 实例的记录原项目名——label 过滤值跟寻址词走,naslo-q8s4p)与
	// compose 文件(附着枚举腿的 compose ps argv)。
	spec, project, err := p.spec(ctx, appID)
	if err != nil {
		return nil, err
	}
	// 引擎身份门(engine.go,naslo-tp9):podman shim 在任何子网读回之前
	// typed 拒绝——podman 的数组方言喂不进本面的 NDJSON 解析。
	if err := p.engineGate(ctx); err != nil {
		return nil, err
	}
	lr := p.settle(ctx,
		Leg{Command: CmdNetworks, AppID: appID, Project: project, Class: ClassNetworkList},
		NetworkListArgs(project), p.env,
		func(_ context.Context, res executil.Result) ([]composeNetwork, error) {
			return parseNetworkList(res.Stdout, project)
		},
		p.rerunAdjudicator([]composeNetwork{}, func(res executil.Result) ([]composeNetwork, error) {
			return parseNetworkList(res.Stdout, project)
		}, ClassNetworkList, NetworkListArgs(project)))
	if !lr.Known || lr.Err != nil {
		return nil, lr.Err
	}
	if len(lr.Observed) == 0 {
		return nil, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("compose project %q (app %s) has no network in the engine; cross-app isolation has no scope and the start is refused", project, appID),
			"appID", appID, "project", project)
	}
	names := make([]string, 0, len(lr.Observed))
	for _, n := range lr.Observed {
		// Compose's ordinary project network is <project>_<network-key>.
		// An explicitly named or shared network is outside this app's
		// independent isolation scope and cannot prove cross-app isolation.
		if !strings.HasPrefix(n.Name, project+"_") {
			return nil, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("compose project %q network %q is not project-scoped; cross-app isolation cannot be confirmed", project, n.Name),
				"appID", appID, "project", project, "network", n.Name)
		}
		// On the supported rootful Docker engine, cross-bridge isolation is
		// owned by Docker's bridge isolation rules. Other drivers (including
		// host/macvlan/ipvlan) do not provide that contract.
		if n.Driver != "bridge" {
			return nil, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("compose project %q network %q has driver %q; a Docker-managed bridge is required to confirm cross-app isolation", project, n.Name, n.Driver),
				"appID", appID, "project", project, "network", n.Name, "driver", n.Driver)
		}
		names = append(names, n.Name)
	}
	// 多名 inspect 的行数与 argv 名数是同一事实的两面(文件头方言登记);
	// 解析面拿名数作完整性检查,不足/超出都是不可证应答。
	ipamParse := func(res executil.Result) ([]netip.Prefix, error) {
		return parseIPAMSubnets(res.Stdout, len(names))
	}
	ir := p.settle(ctx,
		Leg{Command: CmdNetworks, AppID: appID, Project: project, Class: ClassNetworkInspect},
		NetworkInspectArgs(names), p.env,
		func(_ context.Context, res executil.Result) ([]netip.Prefix, error) {
			return ipamParse(res)
		},
		p.rerunAdjudicator([]netip.Prefix{}, ipamParse, ClassNetworkInspect, NetworkInspectArgs(names)))
	if !ir.Known || ir.Err != nil {
		return nil, ir.Err
	}
	if len(ir.Observed) == 0 {
		return nil, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("compose project %q (app %s) networks carry no IPAM subnet; isolation is unconfirmable", project, appID),
			"appID", appID, "project", project)
	}
	// 附着腿(naslo-4bf6):自有网络的读回只覆盖携带项目 label 的网络;
	// 容器以 external:true 引用附着的他应用网络不在此列,只能从容器自己的
	// NetworkSettings 读回。枚举腿是 compose ps 读回(与 Health 动词同一
	// 形状;容器名走 pinned 命名法进 argv),附着腿一次 inspect 读全部容器
	// (逐名一行对象方言,文件头登记)。两条腿同落 settle 三臂合同:读面
	// 不可证 = typed 降级上抛,绝不是「无附着」放行(fail-closed)。
	psArgs := PsArgs(spec.ComposeFile, project)
	cr := p.settle(ctx,
		Leg{Command: CmdNetworks, AppID: appID, Project: project, Class: ClassComposePs},
		psArgs, p.env,
		func(_ context.Context, res executil.Result) ([]ServiceState, error) {
			return parseServiceLines(res.Stdout)
		},
		p.rerunAdjudicator([]ServiceState{}, parsePSResult, ClassComposePs, psArgs))
	if !cr.Known || cr.Err != nil {
		return nil, cr.Err
	}
	if len(cr.Observed) == 0 {
		return nil, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("compose project %q (app %s) lists no containers in the engine; the network attachments cannot be confirmed and the start is refused", project, appID),
			"appID", appID, "project", project)
	}
	// legs 1 的 names 已核验为项目自有 project-scoped bridge:附着键的
	// 封闭参照集。附着他应用网、ambient bridge/host 都是越界键。
	own := make(map[string]struct{}, len(names))
	for _, n := range names {
		own[n] = struct{}{}
	}
	containers := make([]string, 0, len(cr.Observed))
	for _, s := range cr.Observed {
		containers = append(containers, s.Container)
	}
	attParse := func(res executil.Result) ([]map[string]json.RawMessage, error) {
		return parseContainerNetworks(res.Stdout, len(containers))
	}
	ar := p.settle(ctx,
		Leg{Command: CmdNetworks, AppID: appID, Project: project, Class: ClassInspectNetworks},
		ContainerNetworksInspectArgs(containers), p.env,
		func(_ context.Context, res executil.Result) ([]map[string]json.RawMessage, error) {
			return attParse(res)
		},
		p.rerunAdjudicator([]map[string]json.RawMessage{}, attParse, ClassInspectNetworks, ContainerNetworksInspectArgs(containers)))
	if !ar.Known || ar.Err != nil {
		return nil, ar.Err
	}
	for i, row := range ar.Observed {
		if len(row) == 0 {
			return nil, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("container %q of compose project %q renders no network attachment; the engine answer cannot prove the container's network namespace and the start is refused", containers[i], project),
				"appID", appID, "project", project, "container", containers[i])
		}
		for name := range row {
			if _, ok := own[name]; !ok {
				return nil, errs.E(errs.CodeDependencyBlocked,
					fmt.Sprintf("container %q of compose project %q is attached to network %q outside the project's own networks; cross-app direct reach is refused", containers[i], project, name),
					"appID", appID, "project", project, "container", containers[i], "network", name)
			}
		}
	}
	return ir.Observed, nil
}

// parseNetworkList decodes the NDJSON listing and keeps only rows that
// carry the project label (the server-side filter already narrows; a row
// without the label is an engine answer this face cannot honestly read).
func parseNetworkList(stdout []byte, project string) ([]composeNetwork, error) {
	var out []composeNetwork
	sc := bufio.NewScanner(strings.NewReader(string(stdout)))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var n composeNetwork
		if err := json.Unmarshal([]byte(line), &n); err != nil {
			return nil, fmt.Errorf("network ls line %q is not engine JSON: %w", truncate(line), err)
		}
		if n.Name == "" {
			return nil, fmt.Errorf("network ls entry %q lacks the network name", truncate(line))
		}
		if !strings.Contains(n.Labels, composeProjectLabel+"="+project) {
			return nil, fmt.Errorf("network %q does not carry the project label %s=%s", n.Name, composeProjectLabel, project)
		}
		out = append(out, n)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("network ls output unreadable: %w", err)
	}
	return out, nil
}

// parseContainerNetworks decodes the container attachment inspect answer
// into per-container network-name key sets. The real binary renders the
// --format template once PER NAME: N containers answer N newline-terminated
// JSON objects in argv order (file-head dialect registry; single name is
// the degenerate one-line shape). Only the KEYS are read (network names);
// the endpoint payloads carry nothing this face needs. A `null` line, a
// line that is not an object, or a line count that does not match the
// inspected name count is an unprovable answer — never a silently skipped
// container (the enforcement layer owns the empty-map refusal).
func parseContainerNetworks(stdout []byte, names int) ([]map[string]json.RawMessage, error) {
	out := make([]map[string]json.RawMessage, 0, names)
	lines := 0
	sc := bufio.NewScanner(strings.NewReader(string(stdout)))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		lines++
		var row map[string]json.RawMessage
		if err := json.Unmarshal([]byte(line), &row); err != nil {
			return nil, fmt.Errorf("container networks line %q is not engine JSON: %w", truncate(line), err)
		}
		if row == nil {
			return nil, fmt.Errorf("container networks line %q renders no Networks object — not the pinned per-name dialect", truncate(line))
		}
		out = append(out, row)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("container networks output unreadable: %w", err)
	}
	if lines != names {
		return nil, fmt.Errorf("container networks answer carries %d object lines for %d inspected names — not the pinned per-name dialect", lines, names)
	}
	return out, nil
}

// parseIPAMSubnets decodes the inspect answer into prefixes. The real
// binary renders the --format template once PER NAME: N names answer N
// newline-terminated JSON arrays in argv order (file-head dialect
// registry; single name is the degenerate one-line shape). A `null` line
// is a network without IPAM config (zero rows). A row without a parseable
// subnet, a line that is not an array, or a line count that does not
// match the inspected name count is an unprovable answer — never a
// silently skipped network.
func parseIPAMSubnets(stdout []byte, names int) ([]netip.Prefix, error) {
	var out []netip.Prefix
	lines := 0
	sc := bufio.NewScanner(strings.NewReader(string(stdout)))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		lines++
		var rows []ipamConfig
		if err := json.Unmarshal([]byte(line), &rows); err != nil {
			return nil, fmt.Errorf("network IPAM line %q is not engine JSON: %w", truncate(line), err)
		}
		for _, r := range rows {
			if r.Subnet == "" {
				return nil, fmt.Errorf("network IPAM row lacks a subnet (gateway-only config?)")
			}
			p, err := netip.ParsePrefix(r.Subnet)
			if err != nil {
				return nil, fmt.Errorf("subnet %q is not a prefix: %w", r.Subnet, err)
			}
			out = append(out, p)
		}
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("network IPAM output unreadable: %w", err)
	}
	if lines != names {
		return nil, fmt.Errorf("network IPAM answer carries %d array lines for %d inspected names — not the pinned per-name dialect", lines, names)
	}
	return out, nil
}
