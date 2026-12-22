package container

// mounts.go — 容器真实挂载的引擎读回(naslo-0g55d):apps 域数据映射运行
// 时确认腿的输入缝。compose 声明 bind/named volume 与容器里实际挂了什么
// 是两个事实——映射声明(产品层)与引擎读回对照时,挂载源/挂载点/读写
// 位只能从引擎 inspect 读回,不从 compose 声明转抄(networks.go「子网只能
// 从引擎读回」、volumes.go「卷只能从引擎读回」同一纪律)。
//
// 引擎方言登记(原则 9:实机钉死,不凭文档想象;采证 2026-11-20,本机
// docker 29.2.1,字节级):
//
//	docker inspect --format '{{json .Mounts}}' <container>...
//	  → --format 模板每名渲染一次:N 名输出 N 个以 \n 结尾的 JSON 数组,
//	    argv 序(逐行数组流;单名退化为同形状一行)——与 network IPAM
//	    inspect(naslo-nn63)/容器附着 inspect(naslo-4bf6)同一客户端
//	    机制的同一方言族。在案字节(容器带一个 ro bind + 一个 named
//	    volume):
//	    [{"Type":"bind","Source":"/tmp","Destination":"/hosttmp",
//	      "Mode":"ro","RW":false,"Propagation":"rprivate"},
//	     {"Type":"volume","Name":"nasvoltest1",
//	      "Source":"/var/lib/docker/volumes/nasvoltest1/_data",
//	      "Destination":"/nasvol","Driver":"local","Mode":"z",
//	      "RW":true,"Propagation":""}]
//	    两名 → 两行数组(argv 序;两名 bind 采证同批)。
//
//	行字段(全部读、逐字呈现):Type(bind|volume 词表外不猜)、Source
//	(宿主源:bind 源或卷挂载点)、Destination(容器挂载点)、Mode/
//	Propagation(引擎渲染串)、RW(读写位)、Name+Driver(仅 volume 行
//	携带;bind 行缺席)。未知键忽略;RW 非布尔/行非数组的方言漂移落诚实
//	不可证臂,不猜测字段。
//
// 两条腿都经 settle(三臂合同:每条腿同一条裁决链,provider.go 注):
// 只读、幂等、CancelSafe;无自己的超时/重试逻辑。容器名走 compose ps
// 读回(pinned 命名法进 argv,networks.go 附着腿同款)。

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"strings"

	"naslo/internal/executil"
)

// CmdMounts is the receipt/park vocabulary word for the mount read-back leg
// (receipt.go's per-command names; the apps adapter surfaces it verbatim).
const CmdMounts = "mounts"

// ClassInspectMounts reads containers' ACTUAL mounts ({{json .Mounts}}) —
// the data-mapping runtime confirmation's read leg (naslo-0g55d): the
// mapping declarations face the engine's own mount facts. Read-only.
const ClassInspectMounts = "docker.inspect.mounts"

// ContainerMountsInspectArgs builds the mount-read argv for one or more
// containers.
func ContainerMountsInspectArgs(containers []string) []string {
	return append([]string{"inspect", "--format", "{{json .Mounts}}"}, containers...)
}

// containerMountsInspectPolicy pins the mount-read argv: at least one
// container name, every name inside the compose-derived container naming
// scheme (the ps read-back is the only way a name enters argv —
// containerNetworksInspectPolicy 同款双钉形状).
func containerMountsInspectPolicy() executil.ArgvPolicy {
	return func(args []string) error {
		if len(args) < 4 {
			return fmt.Errorf("argv must be [inspect --format {{json .Mounts}} <container>...], got %q", args)
		}
		if args[0] != "inspect" || args[1] != "--format" || args[2] != "{{json .Mounts}}" {
			return fmt.Errorf("argv must be [inspect --format {{json .Mounts}} <container>...], got %q", args)
		}
		for _, n := range args[3:] {
			if !containerRe.MatchString(n) {
				return fmt.Errorf("container name %q is outside the compose-derived naming scheme", n)
			}
		}
		return nil
	}
}

// MountListing is one inspect .Mounts row in the engine's own words (逐字
// 呈现,不翻译不折算;Name/Driver 仅 volume 行携带,bind 行空串)。
type MountListing struct {
	Type        string `json:"Type"`
	Name        string `json:"Name"`
	Source      string `json:"Source"`
	Destination string `json:"Destination"`
	Mode        string `json:"Mode"`
	RW          bool   `json:"RW"`
	Propagation string `json:"Propagation"`
	Driver      string `json:"Driver"`
}

// MountObservation is one container's mount listing: the engine's own
// container name plus its parsed .Mounts rows in argv order (empty = the
// container mounts nothing — the engine's own proven fact).
type MountObservation struct {
	Container string
	Mounts    []MountListing
}

// ContainerMounts reads back the REAL mounts of one app's containers
// (compose ps read-back enumerates the containers; one inspect reads all
// mounts). The answer is the engine's own fact: an empty listing is a
// PROVEN absence (no containers / nothing mounted), never a guess from the
// compose declaration; an unprovable leg (kill/unparseable after 重驱+裁决)
// settles Known=false and degrades to the typed RuntimeUnavailable + park —
// the caller must treat that as "mounted state unknown", never as
// "unmounted".
func (p *Provider) ContainerMounts(ctx context.Context, appID string) (Receipt[[]MountObservation], error) {
	spec, project, err := p.spec(ctx, appID)
	if err != nil {
		return Receipt[[]MountObservation]{Command: CmdMounts, AppID: appID}, err
	}
	// 引擎身份门(engine.go,naslo-tp9):podman shim 在任何挂载读回之前
	// typed 拒绝——数组方言喂不进本面的逐行解析。
	if err := p.engineGate(ctx); err != nil {
		return Receipt[[]MountObservation]{Command: CmdMounts, AppID: appID}, err
	}
	// 枚举腿:compose ps 读回(与 Health/附着腿同一形状;容器名走 pinned
	// 命名法进 argv)。
	psArgs := PsArgs(spec.ComposeFile, project)
	cr := p.settle(ctx,
		Leg{Command: CmdMounts, AppID: appID, Project: project, Class: ClassComposePs},
		psArgs, p.env,
		func(_ context.Context, res executil.Result) ([]ServiceState, error) {
			return parseServiceLines(res.Stdout)
		},
		p.rerunAdjudicator([]ServiceState{}, parsePSResult, ClassComposePs, psArgs))
	if !cr.Known || cr.Err != nil {
		return Receipt[[]MountObservation]{Command: CmdMounts, AppID: appID, Known: cr.Known,
			Err: cr.Err, Redriven: cr.Redriven, Adjudicated: cr.Adjudicated, Parked: cr.Parked}, cr.Err
	}
	containers := make([]string, 0, len(cr.Observed))
	for _, s := range cr.Observed {
		containers = append(containers, s.Container)
	}
	// 挂载腿:一次 inspect 读全部容器(逐名一行数组方言,文件头登记)。
	// 无容器(ps 读回空)是可证事实:挂载观察为空,不进 inspect argv。
	if len(containers) == 0 {
		return Receipt[[]MountObservation]{Command: CmdMounts, AppID: appID, Known: true}, nil
	}
	mr := p.settle(ctx,
		Leg{Command: CmdMounts, AppID: appID, Project: project, Class: ClassInspectMounts},
		ContainerMountsInspectArgs(containers), p.env,
		func(_ context.Context, res executil.Result) ([]MountObservation, error) {
			return parseContainerMounts(res.Stdout, containers)
		},
		p.rerunAdjudicator([]MountObservation{}, func(res executil.Result) ([]MountObservation, error) {
			return parseContainerMounts(res.Stdout, containers)
		}, ClassInspectMounts, ContainerMountsInspectArgs(containers)))
	return mr, mr.Err
}

// parseContainerMounts decodes the mount inspect answer into per-container
// listings. The real binary renders the --format template once PER NAME:
// N containers answer N newline-terminated JSON arrays in argv order
// (file-head dialect registry; single name is the degenerate one-line
// shape). A `null` line, a line that is not an array, or a line count that
// does not match the inspected name count is an unprovable answer — never
// a silently skipped container. A container whose array is empty mounts
// nothing: that row stays in the listing (MountObservation with zero
// Mounts) — the proven fact, not a dropped row.
func parseContainerMounts(stdout []byte, names []string) ([]MountObservation, error) {
	out := make([]MountObservation, 0, len(names))
	lines := 0
	sc := bufio.NewScanner(strings.NewReader(string(stdout)))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		lines++
		var rows []MountListing
		if err := json.Unmarshal([]byte(line), &rows); err != nil {
			return nil, fmt.Errorf("container mounts line %q is not engine JSON: %w", truncate(line), err)
		}
		if rows == nil {
			return nil, fmt.Errorf("container mounts line %q renders a null Mounts array — not the pinned per-name dialect", truncate(line))
		}
		for _, row := range rows {
			if row.Type == "" || row.Destination == "" {
				return nil, fmt.Errorf("container mounts row lacks the identity facts (Type/Destination): %s", truncate(line))
			}
		}
		container := ""
		if lines <= len(names) {
			container = names[lines-1]
		}
		out = append(out, MountObservation{Container: container, Mounts: rows})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("container mounts output unreadable: %w", err)
	}
	if lines != len(names) {
		return nil, fmt.Errorf("container mounts answer carries %d array lines for %d inspected names — not the pinned per-name dialect", lines, len(names))
	}
	return out, nil
}
