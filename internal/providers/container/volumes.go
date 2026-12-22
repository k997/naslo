package container

// volumes.go — 项目派生命名卷的引擎读回(naslo-mcod):apps 域 DeleteData
// 结算腿的输入缝。compose 声明 named volumes 时引擎在 /var/lib/docker/
// volumes 下建卷,Uninstall 的 down 无 -v(既有钉死:argv.go 拒绝 down -v)
// 与 DeleteData 的 rm -rf data_dir 都不触碰它们——卷内数据库/媒体等应用
// 数据是否残留,只能从引擎读回,不从 compose 声明转抄(与 networks.go
// 「子网只能从引擎读回」同一纪律)。
//
// 引擎方言登记(原则 9:实机钉死;采证 2026-10-19,本机 docker 29.2.1 +
// Docker Compose 5.0.2,字节级,scratch 项目 nas-0123456789abcdef 双卷):
//
//	docker volume ls --format json --filter label=com.docker.compose.project=<proj>
//	  → NDJSON 行流(空集 0 字节,与 compose ps / network ls 同方言族);
//	    每行一个 JSON 对象,全部字段渲染为字符串,关注键:Name、Labels
//	    (逗号拼接的 "k=v" 串,无标签为空串——不是对象,与 network ls 同
//	    形状)。compose 建的卷带 com.docker.compose.project=<proj> 标签,
//	    派生名 <project>_<volume-key>;行序不保证按名排序(在案字节:
//	    cache 行先于 dbdata 行)——解析面自行排序,读回呈现确定。
//	  → down(无 -v)后两卷原样在列(kok 本机同批采证):票面前提——
//	    卷残留引擎、敏感数据完整——由本文件真机竖切(TestVolumeResidual
//	    RealDocker)钉住,不凭文档想象。
//
// --format 模板由 docker 客户端求值;engineGate 在读回前拒绝 Podman shim
// (其数组方言喂不进本面的 NDJSON 解析,tp9 判别),本面只解析真 Docker
// 方言。解析失败一律落入 settle 的诚实不可证臂(重驱/裁决/park),不猜
// 测字段、不静默丢行。
//
// 本腿只读、幂等、CancelSafe;无超时/重试私有逻辑(settle 三臂合同)。
// 删卷动词不在本包:破坏性动作需产品决策(票面裁决),argv 全类无
// docker volume rm。

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"sort"
	"strings"

	"naslo/internal/executil"
)

// CmdVolumes is the receipt/park vocabulary word for the volume read-back leg
// (receipt.go's per-command names; the apps adapter surfaces it only in park
// diagnostics).
const CmdVolumes = "volumes"

// composeVolumeNameRe pins the engine's volume-name grammar for rows this
// face registers: the derived shape is <project>_<volume-key> (project is
// ONLY ever the naming.go derivation), but a compose `name:` override keeps
// the project label while renaming the volume — the label is the ownership
// evidence, so the grammar bounds the engine's own volume-name alphabet
// (grammar-pinned names can never carry audit-hostile bytes).
var composeVolumeNameRe = regexp.MustCompile(`^[a-zA-Z0-9][a-zA-Z0-9._-]{0,254}$`)

// VolumeListArgs builds the project-scoped volume listing argv.
func VolumeListArgs(project string) []string {
	return []string{"volume", "ls", "--format", "json",
		"--filter", "label=" + composeProjectLabel + "=" + project}
}

// volumeListPolicy pins the listing argv: the label filter value is pinned
// to the addressing word shapes (argv.go projectRe;已接管实例按记录原项目
// 名过滤,naslo-q8s4p)— an arbitrary project never reaches spawn
// (networkListPolicy 同款双钉形状).
func volumeListPolicy() executil.ArgvPolicy {
	return func(args []string) error {
		want := []string{"volume", "ls", "--format", "json", "--filter"}
		if len(args) != 6 {
			return fmt.Errorf("argv must be [volume ls --format json --filter label=<k=v>], got %q", args)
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

// VolumeListing is one listing row (only the fields this face reads; the
// engine emits more — unknown keys are ignored, the label fact is verified
// client-side against the server-side filter, parseNetworkList 同款).
type VolumeListing struct {
	Name   string
	Labels string
}

// ProjectVolumes reads back the engine named volumes carrying one app's
// compose-project label — the DeleteData settlement input (naslo-mcod).
// The answer is the engine's own fact: an empty listing is a PROVEN absence
// (Known=true, no volumes), never a guess from the compose declaration; an
// unprovable leg (kill/unparseable after 重驱+裁决) settles Known=false and
// degrades to the typed RuntimeUnavailable + park — the caller must treat
// that as "residual state unknown", never as "no volumes".
func (p *Provider) ProjectVolumes(ctx context.Context, appID string) (Receipt[[]VolumeListing], error) {
	_, project, err := p.spec(ctx, appID)
	if err != nil {
		return Receipt[[]VolumeListing]{Command: CmdVolumes, AppID: appID}, err
	}
	// 引擎身份门(engine.go,naslo-tp9):podman shim 在任何卷读回之前
	// typed 拒绝——数组方言喂不进本面的 NDJSON 解析。
	if err := p.engineGate(ctx); err != nil {
		return Receipt[[]VolumeListing]{Command: CmdVolumes, AppID: appID}, err
	}
	r := p.settle(ctx,
		Leg{Command: CmdVolumes, AppID: appID, Project: project, Class: ClassVolumeList},
		VolumeListArgs(project), p.env,
		func(_ context.Context, res executil.Result) ([]VolumeListing, error) {
			return parseVolumeList(res.Stdout, project)
		},
		p.rerunAdjudicator([]VolumeListing{}, func(res executil.Result) ([]VolumeListing, error) {
			return parseVolumeList(res.Stdout, project)
		}, ClassVolumeList, VolumeListArgs(project)))
	return r, r.Err
}

// parseVolumeList decodes the NDJSON listing and keeps only rows that carry
// the project label (the server-side filter already narrows; a row without
// the label is an engine answer this face cannot honestly read — the whole
// listing is unprovable, never a silently dropped row). Rows come back
// sorted by name: the engine's row order is unspecified (采证:cache 先于
// dbdata), and the read-back feeds deterministic audit registration.
func parseVolumeList(stdout []byte, project string) ([]VolumeListing, error) {
	var out []VolumeListing
	sc := bufio.NewScanner(strings.NewReader(string(stdout)))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var v VolumeListing
		if err := json.Unmarshal([]byte(line), &v); err != nil {
			return nil, fmt.Errorf("volume ls line %q is not engine JSON: %w", truncate(line), err)
		}
		if v.Name == "" {
			return nil, fmt.Errorf("volume ls entry %q lacks the volume name", truncate(line))
		}
		if !composeVolumeNameRe.MatchString(v.Name) {
			return nil, fmt.Errorf("volume name %q is outside the engine volume-name grammar", v.Name)
		}
		if !strings.Contains(v.Labels, composeProjectLabel+"="+project) {
			return nil, fmt.Errorf("volume %q does not carry the project label %s=%s", v.Name, composeProjectLabel, project)
		}
		out = append(out, v)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("volume ls output unreadable: %w", err)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Name < out[j].Name })
	return out, nil
}
