// go.mod 直接依赖白名单门：把 architecture.md §14「不引入额外数据库服务、
// Broker/Event Store、Workflow/DAG/Saga、通用 Job 平台」中机器可判的子集
// 钉成静态测试。§14 的完整禁项(微服务、CQRS、万能 Resource 图、动态
// Plugin Runtime 等)含大量不可静态判定项;本门只覆盖模块路径可判子集。
//
// 门有两层,缺一不可:
//
//  1. 精确白名单(allowedDirectDeps):go.mod 的每个直接依赖必须逐字在册,
//     每条在册项必须带"为何存在"的注释。任何新增直接依赖默认红,逼出一次
//     显式裁决——这是硬门,与 §14 词表是否更新无关。
//  2. 违禁类词表(forbiddenDepClasses):§14 机器可判子集的模块路径前缀,
//     先于白名单判定。即使有人误把违禁依赖登记进白名单,类命中仍然红。
//
// 词表是代表性的,不穷举全部同类模块:真正把守的是白名单的"默认拒绝"。
// 词表只增不删;扩表 = 把 §14 新裁决翻成模块路径前缀。
package archtest

import (
	"os"
	"path/filepath"
	"strings"
	"testing"
)

// depClass is one machine-judgeable forbidden dependency class from
// architecture.md §14, expressed as module path prefixes.
type depClass struct {
	name     string   // class name as written in §14
	because  string   // which in-repo mechanism already covers the need
	prefixes []string // forbidden module path prefixes
}

// forbiddenDepClasses pins the §14 machine-judgeable subset. Extend this
// table when a new §14 ruling names a module-level technology.
var forbiddenDepClasses = []depClass{
	{
		name:    "Broker/Event Store",
		because: "进程内事件分发由 internal/events 提供,持久化事实由 SQLite 承载;无消息中间件、无事件存储",
		prefixes: []string{
			"github.com/nats-io",
			"github.com/rabbitmq",
			"github.com/segmentio/kafka-go",
			"github.com/IBM/sarama",
			"github.com/confluentinc",
			"github.com/nsqio",
			"github.com/apache/pulsar-client-go",
			"github.com/ThreeDotsLabs/watermill",
			"github.com/EventStore",
			"github.com/looplab/eventhorizon",
		},
	},
	{
		name:    "第二数据库驱动/额外数据库服务",
		because: "§2 公共机制:单 SQLite 持久化(internal/sqlite + modernc.org/sqlite 是唯一驱动);无第二个数据库、无嵌入存储、无缓存服务",
		prefixes: []string{
			"github.com/jackc/pgx",
			"github.com/lib/pq",
			"github.com/go-sql-driver/mysql",
			"github.com/mattn/go-sqlite3", // 第二个 SQLite 驱动同样是多余机制
			"go.mongodb.org/mongo-driver",
			"github.com/redis/go-redis",
			"github.com/gomodule/redigo",
			"go.etcd.io",
			"github.com/dgraph-io/badger",
		},
	},
	{
		name:    "Workflow/DAG/Job 引擎",
		because: "长任务用 Operation,调度按实际重复提取计算(internal/schedule);无工作流/DAG/Saga 引擎、无通用 Job 平台",
		prefixes: []string{
			"go.temporal.io",
			"github.com/uber-go/cadence",
			"github.com/argoproj",
			"github.com/hibiken/asynq",
			"github.com/RichardKnop/machinery",
			"github.com/gocraft/work",
			"github.com/riverqueue/river",
			"github.com/go-co-op/gocron",
			"github.com/heimdalr/dag",
		},
	},
}

// allowedDirectDeps is the complete whitelist of direct module dependencies
// (go.mod require entries without "// indirect"). Adding an entry requires a
// documented justification here and a §14 cross-check; stale entries fail
// the gate so the list cannot drift from go.mod.
var allowedDirectDeps = map[string]string{
	"github.com/tus/tusd/v2":                "上传开放协议 handler(naslo-y9rm:tus v1 core+creation+termination 官方参考实现;域传输纪律经自定义 DataStore 桥保留)",
	"github.com/compose-spec/compose-go/v2": "Compose 应用栈解析(App 解决方案:Generic/Custom Compose)",
	"github.com/go-webauthn/webauthn":       "WebAuthn passkey 登录(身份与认证)",
	"github.com/google/uuid":                "UUID 生成(internal/ids)",
	"golang.org/x/crypto":                   "口令哈希等密码学原语",
	"golang.org/x/image":                    "缩略图重采样(naslo-id78;x/image/draw 纯像素变换,零传递依赖,不带解码器)",
	"golang.org/x/net":                      "网络协议辅助",
	"golang.org/x/sys":                      "系统调用(helper 特权执行面、SO_PEERCRED/flock)",
	"golang.org/x/text":                     "zip 条目名编码检测/解码(naslo-k57p;internal/platform/zipname,import 面钉死 encoding 族 6 子包;indirect→direct 提升,版本钉 v0.43.0,评审 docs/audit/golang-x-text-evaluation.md naslo-89ju)",
	"modernc.org/sqlite":                    "唯一数据库驱动(§2 公共机制:单 SQLite 持久化)",
	"github.com/zeebo/xxh3":                 "重复文件查找部分哈希腿(naslo-20gmi,设计裁决 naslo-zplfk 外部库核验:BSD-2,go.mod 钉 v1.1.0;进程内聚类键,全量摘要维持 SHA-256)",
}

// parseDirectRequires extracts direct (non-indirect) module paths from go.mod
// content: both entries inside `require ( ... )` blocks and single-line
// `require m v` directives. Parsed with stdlib string handling only — pulling
// golang.org/x/mod would itself be a new dependency for a gate whose job is
// to keep dependencies out.
func parseDirectRequires(content string) []string {
	var deps []string
	inBlock := false
	for _, raw := range strings.Split(content, "\n") {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "//") {
			continue
		}
		switch {
		case inBlock && line == ")":
			inBlock = false
		case strings.HasPrefix(line, "require") && strings.HasSuffix(line, "("):
			inBlock = true
		default:
			if inBlock || strings.HasPrefix(line, "require ") {
				rest := line
				if inBlock {
					// Inside the block the entry starts at field one;
					// outside it, field two follows the "require" keyword.
					rest = strings.TrimPrefix(line, "require ")
				}
				if path, comment := splitGoModComment(rest); path != "" && comment != "indirect" {
					deps = append(deps, path)
				}
			}
		}
	}
	return deps
}

// splitGoModComment splits "path version [// comment]" into its first field
// and the trimmed comment text ("" when absent; "indirect" marks an
// indirect entry).
func splitGoModComment(line string) (path, comment string) {
	rest := line
	if i := strings.Index(line, "//"); i >= 0 {
		rest = strings.TrimSpace(line[:i])
		comment = strings.TrimSpace(line[i+2:])
	}
	fields := strings.Fields(rest)
	if len(fields) == 0 {
		return "", comment
	}
	return fields[0], comment
}

// forbiddenDepClass returns the §14 class name when a module path belongs to
// a banned class. class=="" means no class hit.
func forbiddenDepClass(modulePath string) (class string, bad bool) {
	for _, c := range forbiddenDepClasses {
		for _, p := range c.prefixes {
			if strings.HasPrefix(modulePath, p) {
				return c.name, true
			}
		}
	}
	return "", false
}

// judgeDirectDep is the whole gate as a pure function over one module path:
// "" when the dependency is allowed, otherwise the reason it is forbidden
// (a §14 class hit outranks the whitelist, then whitelist membership).
func judgeDirectDep(modulePath string) string {
	if class, bad := forbiddenDepClass(modulePath); bad {
		return "module " + modulePath + " hits §14 forbidden class " + class + "; the in-repo mechanism is the alternative"
	}
	if _, ok := allowedDirectDeps[modulePath]; !ok {
		return "module " + modulePath + " is not in the direct-dependency whitelist (internal/archtest/gomod_test.go); a new direct dependency needs a deliberate §14 cross-check and a whitelist entry"
	}
	return ""
}

// TestGoModDirectDepsWithinWhitelist is the live gate over the real go.mod:
// every direct dependency is whitelisted, and the whitelist is exactly the
// direct dependency set — an unlisted dep is an undeclared decision, a stale
// entry is dead weight to prune.
func TestGoModDirectDepsWithinWhitelist(t *testing.T) {
	b, err := os.ReadFile(filepath.Join(repoRoot, "go.mod"))
	if err != nil {
		t.Fatalf("read go.mod: %v", err)
	}
	direct := parseDirectRequires(string(b))
	if len(direct) == 0 {
		t.Fatal("parseDirectRequires found no direct dependencies; the parser is broken or go.mod changed shape")
	}
	seen := make(map[string]bool, len(direct))
	for _, dep := range direct {
		seen[dep] = true
		if problem := judgeDirectDep(dep); problem != "" {
			t.Error(problem)
		}
	}
	for path := range allowedDirectDeps {
		if !seen[path] {
			t.Errorf("stale whitelist entry: %s is not a direct dependency of go.mod; prune it", path)
		}
	}
	if len(seen) != len(allowedDirectDeps) {
		t.Errorf("go.mod direct deps (%d) and whitelist entries (%d) diverge; reconcile the whitelist", len(seen), len(allowedDirectDeps))
	}
}

// TestForbiddenDepClassesRedExamples pins the §14 vocabulary with synthetic
// module paths: each class fires on a representative forbidden module, and
// nothing in the current whitelist trips a class (a whitelisted entry that
// hit a class would be a self-contradiction).
func TestForbiddenDepClassesRedExamples(t *testing.T) {
	red := []struct {
		modulePath string
		wantClass  string
	}{
		{"github.com/nats-io/nats.go", "Broker/Event Store"},
		{"github.com/rabbitmq/amqp091-go", "Broker/Event Store"},
		{"github.com/segmentio/kafka-go", "Broker/Event Store"},
		{"github.com/EventStore/EventStore-Client-Go", "Broker/Event Store"},
		{"github.com/jackc/pgx/v5", "第二数据库驱动/额外数据库服务"},
		{"github.com/mattn/go-sqlite3", "第二数据库驱动/额外数据库服务"},
		{"github.com/redis/go-redis/v9", "第二数据库驱动/额外数据库服务"},
		{"github.com/go-sql-driver/mysql", "第二数据库驱动/额外数据库服务"},
		{"go.temporal.io/api", "Workflow/DAG/Job 引擎"},
		{"github.com/hibiken/asynq", "Workflow/DAG/Job 引擎"},
		{"github.com/go-co-op/gocron", "Workflow/DAG/Job 引擎"},
		{"github.com/heimdalr/dag", "Workflow/DAG/Job 引擎"},
	}
	for _, c := range red {
		got, bad := forbiddenDepClass(c.modulePath)
		if !bad || got != c.wantClass {
			t.Errorf("forbiddenDepClass(%q) = (%q, %v), want class %q", c.modulePath, got, bad, c.wantClass)
		}
		if problem := judgeDirectDep(c.modulePath); problem == "" {
			t.Errorf("judgeDirectDep(%q) must reject a §14 forbidden module", c.modulePath)
		}
	}
	for path := range allowedDirectDeps {
		if class, bad := forbiddenDepClass(path); bad {
			t.Errorf("whitelist entry %s hits forbidden class %s; the whitelist contradicts §14", path, class)
		}
		if problem := judgeDirectDep(path); problem != "" {
			t.Errorf("whitelisted module %s must pass the gate: %s", path, problem)
		}
	}
}

// TestGoModGateRedOnSyntheticGoMod is the red-first proof that the full
// pipeline — parse go.mod text, judge each direct dep — goes red on a
// hypothetical future violation. It feeds a synthetic go.mod body through
// the same code path the live gate uses; the real go.mod is never touched.
func TestGoModGateRedOnSyntheticGoMod(t *testing.T) {
	const synthetic = `module naslo

go 1.27

require (
	github.com/google/uuid v1.6.0
	github.com/nats-io/nats.go v1.31.0
)

require go-sql-driver/mysql v1.7.1 // indirect
`
	direct := parseDirectRequires(synthetic)
	if len(direct) != 2 {
		t.Fatalf("parseDirectRequires(synthetic) = %v, want 2 direct deps (uuid + nats; mysql is indirect)", direct)
	}
	var violations []string
	for _, dep := range direct {
		if problem := judgeDirectDep(dep); problem != "" {
			violations = append(violations, problem)
		}
	}
	if len(violations) != 1 {
		t.Fatalf("synthetic go.mod must yield exactly 1 violation (nats), got %d: %v", len(violations), violations)
	}
	if !strings.Contains(violations[0], "Broker/Event Store") {
		t.Errorf("violation must name the §14 class, got: %s", violations[0])
	}
}
