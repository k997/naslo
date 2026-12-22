package container

// observe.go — 引擎全量容器观察腿(naslo-6xx.15 发现面):`docker ps
// --format json` 的机器可读全量清单,经既有 engineGate(真 docker 绿;
// podman 判别照 tp9 逐字 typed 拒绝;探测失败 RETRY_READ)与既有 settle
// 三值合同(重驱/裁决/park,读腿裁决 = 同幂等读重跑)。这是 provider
// 的第二条"项目不绑定"读腿(version 之外的第一条),它不解析任何
// compose 文件——解析面只有引擎自己吐的 JSON。
//
// # 方言采证(原则 9:实机钉死,不凭文档想象)
//
// 2026-10-08 本机 docker 29.2.1 逐字字节:
//
//	`docker ps --format json`           → NDJSON,每行一个 JSON 对象;
//	                                      空集 0 字节(compose ps 同方言族)
//	每行字段(ID/Names/Image/State/Labels/…)全部渲染为字符串;
//	`Labels` 是**逗号连接的单个字符串**,且 label VALUE 本身可含逗号
//	(在案样本:com.docker.compose.depends_on=database:service_started:
//	false,redis:service_started:false;CI_DOCKER_VERSION={...,...} 同证)
//	——通用 label 字符串切分不可判定,docker 自己渲染的就是歧义字节。
//
// 因此本解析面只读两类词法有界的 compose 锚 label,其余 label 一概不读:
//
//	com.docker.compose.project=<小写字母数字开头,[-_] 组成,≤255>
//	    (compose 项目名词法,引擎在项目创建时强制;值不含逗号/等号,
//	    边界判定无歧义);
//	com.docker.compose.project.config_files=<逗号连接的绝对路径>
//	    (值无词法界——路径可含逗号。取首个逗号前的字节为单文件证据;
//	    余量若以 ",/" 续写 = 多文件证据,如实标 MultiFileCompose,
//	    不猜测拼接)。导出的证据只用于"这份声明是不是这些容器跑起来
//	    的那份"的核对,从不进入 argv。
//
// # 诚实边界(残差,不掩饰)
//
//   - label 是容器属主可控的自行声明:一个恶意容器可以伪造 project/
//     config_files 标签。本腿的字节只做候选分组与呈现;导入的真实身份
//     核对锚是容器 ID 全集(域层 ImportRunning 现场重验),且导入是纯
//     登记——零引擎写路径,伪造标签最多影响一张用户显式确认的记录,
//     不构成接管通道(§3.2:外部证据缺可靠持久身份时要求用户确认)。
//   - Labels 若非 JSON 字符串(未来引擎方言漂移为对象),该行整体解析
//     失败 → 诚实不可证臂(重驱/裁决/park)——完整性不受损,不把方言
//     漂移误读成零容器。引擎升级时按 parseServiceLines 同款纪律重采证。
//   - 项目名含点号等词法外字节的 compose 项目:锚 label 读不出 → 该
//     容器以"无可靠 compose 证据"呈现(候选标不可导入)——保守方向,
//     不影响完整性。

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"regexp"
	"strings"

	"naslo/internal/executil"
)

// CmdEnginePs is the receipt vocabulary word for the engine-wide
// container-ps leg (receipt.go's per-command names; declared here to keep
// this face's vocabulary with its parse face).
const CmdEnginePs = "engine-ps"

// ContainerListing is one running container's honestly-parsed identity
// facts. Project/ComposePath are the readable compose anchor labels (empty
// = none readable — a standalone container, or labels outside the pinned
// grammars); MultiFileCompose marks config_files evidence that records
// multiple files (the single path cannot be proven, so the listing says so
// instead of guessing one).
type ContainerListing struct {
	ID    string
	Name  string
	Image string
	State string
	// Project is the com.docker.compose.project label value (grammar-bounded).
	Project string
	// ComposePath is the com.docker.compose.project.config_files evidence
	// (single-file form; empty = none readable).
	ComposePath string
	// MultiFileCompose: the config_files evidence carried multiple files.
	MultiFileCompose bool
}

// containerPsLine is one `docker ps --format json` line as the engine
// renders it (every field a string — 29.2.1 在案字节;Labels 非字符串的
// 方言漂移在 json.Unmarshal 处整行失败,落诚实不可证臂)。
type containerPsLine struct {
	ID     string `json:"ID"`
	Names  string `json:"Names"`
	Image  string `json:"Image"`
	State  string `json:"State"`
	Labels string `json:"Labels"`
}

// The two grammar-bounded compose anchor labels (observe.go 文件头:
// project 值词法由引擎在项目创建时强制;config_files 取首逗号前字节,
// 多文件如实标注)。边界锚定在行首或逗号后,anchor 之外的字节一概不读。
var (
	composeProjectAnchor = regexp.MustCompile(
		`(?:^|,)com\.docker\.compose\.project=([a-z0-9][a-z0-9_-]{0,254})(?:,|$)`)
	composeConfigFilesAnchor = regexp.MustCompile(
		`(?:^|,)com\.docker\.compose\.project\.config_files=([^,]*)`)
)

// EngineContainers observes EVERY running container on the engine (the
// discovery face's one read leg, naslo-6xx.15). The leg is project-unbound
// and read-only; settlement is the same three-value contract as every other
// verb (读腿裁决 = 同幂等读重跑),behind the same engine gate — the podman
// identification answers its verbatim typed refusal here too, and a probe
// failure degrades honestly instead of an empty (silent-healthy) listing.
func (p *Provider) EngineContainers(ctx context.Context) (Receipt[[]ContainerListing], error) {
	if err := p.engineGate(ctx); err != nil {
		return Receipt[[]ContainerListing]{Command: CmdEnginePs}, err
	}
	r := p.settle(ctx, Leg{Command: CmdEnginePs, Class: ClassContainerPs},
		ContainerPsArgs(), p.env,
		func(_ context.Context, res executil.Result) ([]ContainerListing, error) {
			return parseContainerPs(res.Stdout)
		},
		p.rerunAdjudicator([]ContainerListing{}, func(res executil.Result) ([]ContainerListing, error) {
			return parseContainerPs(res.Stdout)
		}, ClassContainerPs, ContainerPsArgs()))
	return r, r.Err
}

// parseContainerPs decodes the engine's NDJSON running-container listing.
// An empty stdout is an empty listing (no running containers — the honest
// fact, not a parse failure). A line lacking ID/Names/State is not engine
// JSON this face can read: the whole listing is unprovable (settle 流向
// 重驱/裁决/park),never a silently dropped row.
func parseContainerPs(stdout []byte) ([]ContainerListing, error) {
	var out []ContainerListing
	sc := bufio.NewScanner(strings.NewReader(string(stdout)))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var raw containerPsLine
		if err := json.Unmarshal([]byte(line), &raw); err != nil {
			return nil, fmt.Errorf("container-ps line %q is not engine JSON: %w", truncate(line), err)
		}
		if raw.ID == "" || raw.Names == "" || raw.State == "" {
			return nil, fmt.Errorf("container-ps entry %q lacks the identity facts (ID/Names/State)", truncate(line))
		}
		project, composePath, multiFile := labelFacts(raw.Labels)
		out = append(out, ContainerListing{
			ID:               raw.ID,
			Name:             raw.Names,
			Image:            raw.Image,
			State:            raw.State,
			Project:          project,
			ComposePath:      composePath,
			MultiFileCompose: multiFile,
		})
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("container-ps output unreadable: %w", err)
	}
	return out, nil
}

// labelFacts extracts the two grammar-bounded compose anchor labels from
// one rendered Labels string (observe.go 文件头的词法边界;找不到 = 零值,
// "无可靠 compose 证据"如实呈现)。
func labelFacts(labels string) (project, composePath string, multiFile bool) {
	if m := composeProjectAnchor.FindStringSubmatch(labels); m != nil {
		project = m[1]
	}
	if loc := composeConfigFilesAnchor.FindStringSubmatchIndex(labels); loc != nil {
		composePath = labels[loc[2]:loc[3]]
		// 匹配末尾之后的余量以 ",/" 续写 = 逗号后面还是路径字节 = 多文件
		// 证据(在案方言:多文件逗号连接;下一个 label 键以字母续写,不以
		// / 开头)。路径自身含逗号也会落此臂——保守方向:该候选如实标
		// 多文件不可证,不猜拼接。
		if strings.HasPrefix(labels[loc[1]:], ",/") {
			multiFile = true
		}
	}
	return project, composePath, multiFile
}
