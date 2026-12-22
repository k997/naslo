package protection

// external_discovery.go — 外部备份任务/配置的发现、External 呈现与导入
// 判定(naslo-dpt.9;问答 G18「尽量发现/导入 restic/rclone/rsync,纯脚本
// 可作为 External/Custom Task」、architecture.md §8.1「复用已有仓库和
// 可识别配置,不因为检测到纯 shell 脚本就取得脚本执行授权;无法理解的
// 任务只登记外部信息」)。
//
// 产品裁决(全部落在类型上,与 external.go 的登记≠接管同源):
//
//   - 发现是纯读投影。每次扫描从通道现场重新推导(后端真相在宿主
//     文件里,本域零镜像——ListExternalSnapshots 同款纪律),不落任何
//     新表:发现行不是登记行,不进 externalrepo 账本(那是真验证过的
//     仓库;未验证的发现混进去就是伪造验证)。
//   - 导入判定表(可理解 ∧ 满足备份最低契约 才可导入;§8.1「只会镜像
//     的工具不能满足历史备份最低契约」):
//
//     | 发现类别                          | State  | 判定(reason 词)                     |
//     |----------------------------------|--------|--------------------------------------|
//     | restic backup 行,--repo+单源,   | PARSED | DISCOVERY_IMPORTABLE(可导入)        |
//     | 源/目标都过任务准入形状          |        |                                      |
//     | restic backup 行,repo 词缺席     | PARSED | DISCOVERY_REPO_FORM_ABSENT           |
//     | restic 非 backup 子命令          | PARSED | DISCOVERY_NOT_A_BACKUP_TASK          |
//     | restic backup 多源/--files-from  | PARSED | DISCOVERY_SOURCE_SHAPE_UNSUPPORTED   |
//     | restic 源/目标越出任务词汇       | PARSED | DISCOVERY_SOURCE/TARGET_OUTSIDE_TASK_VOCABULARY |
//     | rsync 任何形式(镜像语义)        | PARSED | DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT |
//     | rclone 任何词(本机缺席未钉)     | OPAQUE | DISCOVERY_RCLONE_CHANNEL_UNPINNED    |
//     | 无法解析的行(engine 词内)       | OPAQUE | DISCOVERY_NOT_UNDERSTOOD             |
//     | 非 backup 工具的行               | (不投影,仅计数) | —                          |
//
//   - 导入 ≠ 执行授权。ImportDiscoveredBackup 只做一件事:把可理解的
//     repo 形态写成一行 Backup Task(CreateTask 受理门),绝不运行用户
//     的脚本,绝不创建任何 operation。日程与保留的导入裁决:crontab 的
//     调度词是宿主本地时间,内部日程词汇是 UTC 墙钟(§14),静默换算
//     是时区谎——导入恒为手动日程({})+保留关闭({}),发现的调度词原样
//     留在发现行里;自动运行须由用户显式配置日程后才发生。钉测锁定
//     (导入后 Schedule.Manual()==true,零 operation 产生)。
//   - 诚实降级。通道未接线 → typed EXTERNAL_UNSUPPORTED +
//     EXTERNAL_DISCOVERY_NOT_WIRED;通道失败只降该通道(SCAN_FAILED
//     状态行),不拖垮其余通道的盘点;rclone 二进制缺席 → 通道状态行
//     如实 BINARY_ABSENT,零行零伪造(纪律 9,borg 先例)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
)

// 发现通道词(装配接线时的注册表键)。
const (
	DiscoveryChannelSystemdTimer = "systemd-timer"
	DiscoveryChannelCrontab      = "crontab"
	DiscoveryChannelScriptPaths  = "script-paths"
	DiscoveryChannelRcloneConfig = "rclone-config"
)

// 发现行状态词。
const (
	DiscoveryStateParsed = "PARSED" // 可理解:engine 词与源/目标形状解析成立
	DiscoveryStateOpaque = "OPAQUE" // 不可理解:只登记外部信息,绝不执行
)

// 通道状态 reason 词(closed vocabulary;装配与实现把这些词钉在通道上)。
const (
	DiscoveryStatusAvailable      = "AVAILABLE"       // 通道盘点完成,行数见计数
	DiscoveryStatusBinaryAbsent   = "BINARY_ABSENT"   // 依赖的二进制本机缺席(如实)
	DiscoveryStatusNoFiles        = "NO_FILES"        // 通道的文件面在本机不存在
	DiscoveryStatusParserUnpinned = "PARSER_UNPINNED" // 词形未对真二进制钉死,拒绝解析(纪律 9)
	DiscoveryStatusScanFailed     = "SCAN_FAILED"     // 通道读取失败(该通道证据缺席)
	DiscoveryStatusTruncated      = "TRUNCATED"       // 超出通道预算,盘点如实截断
)

// 导入判定 reason 词(details["reason"] 逐字上屏;判定表见文件头)。
const (
	ReasonDiscoveryImportable              = "DISCOVERY_IMPORTABLE"
	ReasonDiscoveryNotUnderstood           = "DISCOVERY_NOT_UNDERSTOOD"
	ReasonDiscoveryMirrorOnly              = "DISCOVERY_MIRROR_ONLY_NO_HISTORY_CONTRACT"
	ReasonDiscoveryNotABackupTask          = "DISCOVERY_NOT_A_BACKUP_TASK"
	ReasonDiscoveryRepoFormAbsent          = "DISCOVERY_REPO_FORM_ABSENT"
	ReasonDiscoverySourceShapeUnsupported  = "DISCOVERY_SOURCE_SHAPE_UNSUPPORTED"
	ReasonDiscoverySourceOutsideVocabulary = "DISCOVERY_SOURCE_OUTSIDE_TASK_VOCABULARY"
	ReasonDiscoveryTargetOutsideVocabulary = "DISCOVERY_TARGET_OUTSIDE_TASK_VOCABULARY"
	ReasonDiscoveryRcloneUnpinned          = "DISCOVERY_RCLONE_CHANNEL_UNPINNED"
	// ReasonDiscoveryNotWired:发现面未接线(诚实降级 reason)。
	ReasonDiscoveryNotWired = "EXTERNAL_DISCOVERY_NOT_WIRED"
)

// 导入的保守日程/保留词:手动、保留关闭(导入裁决见文件头)。
const (
	importedScheduleJSON  = "{}"
	importedRetentionJSON = "{}"
)

// DiscoverySource 是一条发现通道:产出宿主上 backup 形工具留下的原始
// 命令行与其出处,以及通道自身的盘点状态。通道只搬运词与出处,一切
// 词形判定在域(解析面 external_discovery_parse.go)。生产实现是
// internal/providers/backupscan(文件/单位盘读面,零 spawn);装配把
// 通道集接进来,本域永不 import Provider 包。
type DiscoverySource interface {
	// Channel 是通道词(DiscoveryChannel* 词汇;重复词是接线 bug)。
	Channel() string
	// Scan 盘点一遍通道。err 非 nil = 通道失败(域降级为 SCAN_FAILED
	// 状态行,其余通道照常);status 携带通道自身的可用性事实。
	Scan(ctx context.Context) ([]DiscoveredLine, DiscoveryStatus, error)
}

// DiscoveredLine 是通道产出的一条原始命令行。
type DiscoveredLine struct {
	// Origin 是行出处的文件路径或 unit 名(呈现用,判定不解释)。
	Origin string
	// Line 是逐字(去首尾空白)的命令行。
	Line string
	// UserColumn 标记系统 crontab 词形:/etc/crontab 与 /etc/cron.d/* 的
	// 行在 5 个调度字段后带一个用户名列,用户 crontab(/var/spool/cron)
	// 不带。这是通道按文件位置自知的词形簿记,不是词义判定。
	UserColumn bool
}

// DiscoveryStatus 是一条通道的盘点状态(通道自身的可用性事实;计数由
// 域在分类后补齐)。
type DiscoveryStatus struct {
	Channel string // 通道词
	OK      bool   // 通道是否如实完成盘点
	Reason  string // DiscoveryStatus* 词汇
	Detail  string // 人读细节(缺席原因等;凭据与内容永不入此字段)
}

// DiscoveryChannelStatus 是一次扫描里一条通道的完整盘点行:通道状态 +
// 域侧计数(视图声明自己没展示什么——未识别行只计数不投影)。
type DiscoveryChannelStatus struct {
	Channel      string `json:"channel"`
	Available    bool   `json:"available"`
	Reason       string `json:"reason"`
	Detail       string `json:"detail,omitempty"`
	LinesSeen    int    `json:"linesSeen"`
	RowsEmitted  int    `json:"rowsEmitted"`
	Unrecognized int    `json:"unrecognized"`
}

// ExternalBackupDiscovery 是一条外部备份配置的 External 呈现行。Line 是
// 逐字原文;Sources/Target 只在 PARSED 行有值且从不改写词形(尾斜杠、
// 大小写原样保留)。行里没有任何凭据形状——发现的命令行若引用凭据
// 文件/变量,那只是原文的一部分,NAS 不读取、不解释、不取得。
type ExternalBackupDiscovery struct {
	UID          string   `json:"uid"`
	Channel      string   `json:"channel"`
	Origin       string   `json:"origin"`
	Line         string   `json:"line"`
	Engine       string   `json:"engine,omitempty"`
	SubCommand   string   `json:"subCommand,omitempty"`
	State        string   `json:"state"`
	Sources      []string `json:"sources,omitempty"`
	Target       string   `json:"target,omitempty"`
	ScheduleWord string   `json:"scheduleWord,omitempty"`
	Importable   bool     `json:"importable"`
	// ImportVerdict 是判定 reason 词(判定表见文件头;Importable=true
	// 时恒为 DISCOVERY_IMPORTABLE)。
	ImportVerdict string    `json:"importVerdict"`
	ObservedAt    time.Time `json:"observedAt"`
}

// discoveryUID 从 (channel, origin, flavor, line) 派生稳定寻址:现场不变,
// 重扫同 UID;现场变 = 新行(旧 UID 寻址 typed NOT_FOUND,不猜)。
func discoveryUID(l DiscoveredLine, channel string) string {
	h := sha256.Sum256([]byte(channel + "\x00" + l.Origin + "\x00" + boolWord(l.UserColumn) + "\x00" + l.Line))
	return "xbk-" + hex.EncodeToString(h[:8])
}

func boolWord(b bool) string {
	if b {
		return "usercolumn"
	}
	return "plain"
}

// EnableExternalDiscovery wires the discovery channel set. Must precede
// RegisterKinds(与 EnableExternalRepos 同款接线纪律);nil/空集与重复
// 通道词都是接线 bug —— absence is expressed by NOT calling this, and
// the face answers the typed disabled state.
func (s *Service) EnableExternalDiscovery(sources []DiscoverySource) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.runner != nil {
		return errs.E(errs.CodeInternal, "protection: EnableExternalDiscovery must precede RegisterKinds")
	}
	if len(sources) == 0 {
		return errs.E(errs.CodeInternal, "protection: external discovery wiring requires at least one channel (nil 是接线 bug,不用 nil 表达缺席)")
	}
	seen := map[string]bool{}
	for _, src := range sources {
		if src == nil {
			return errs.E(errs.CodeInternal, "protection: external discovery wiring requires non-nil channels")
		}
		if seen[src.Channel()] {
			return errs.E(errs.CodeInternal, "protection: external discovery wiring carries a duplicate channel", "channel", src.Channel())
		}
		seen[src.Channel()] = true
	}
	s.discoverySources = append([]DiscoverySource(nil), sources...)
	s.discoveryWired = true
	return nil
}

// discoveryWiring returns the wired channel set (nil = unwired).
func (s *Service) discoveryWiring() []DiscoverySource {
	s.mu.Lock()
	defer s.mu.Unlock()
	if !s.discoveryWired {
		return nil
	}
	return s.discoverySources
}

func discoveryUnwired() error {
	return errs.E(CodeExternalUnsupported,
		"external backup discovery is not available: no channels are wired",
		"reason", ReasonDiscoveryNotWired)
}

// ScanExternalBackups runs every wired channel and returns the External
// presentation rows plus one status row per channel. 发现是纯读:现场
// 重推导,零持久化,零 spawn(通道实现只读文件/探测 PATH)。一条通道
// 失败只降该通道(SCAN_FAILED 状态行,其余通道照常盘点);全部通道都
// 未产出任何盘点行且全部失败时,仍是 200 + 如实状态行(盘点缺席是
// 寻常答案,不是错误)。
func (s *Service) ScanExternalBackups(ctx context.Context) ([]ExternalBackupDiscovery, []DiscoveryChannelStatus, error) {
	sources := s.discoveryWiring()
	if sources == nil {
		return nil, nil, discoveryUnwired()
	}
	now := time.Now()
	var rows []ExternalBackupDiscovery
	statuses := make([]DiscoveryChannelStatus, 0, len(sources))
	for _, src := range sources {
		st := DiscoveryChannelStatus{Channel: src.Channel()}
		lines, status, err := src.Scan(ctx)
		switch {
		case err != nil:
			st.Available = false
			st.Reason = DiscoveryStatusScanFailed
			st.Detail = err.Error()
		default:
			st.Available = status.OK
			st.Reason = status.Reason
			st.Detail = status.Detail
			st.LinesSeen = len(lines)
			for _, l := range lines {
				row, relevant := classifyDiscoveryLine(l, src.Channel(), now)
				if !relevant {
					st.Unrecognized++
					continue
				}
				rows = append(rows, row)
				st.RowsEmitted++
			}
		}
		statuses = append(statuses, st)
	}
	sort.Slice(statuses, func(i, j int) bool { return statuses[i].Channel < statuses[j].Channel })
	sort.Slice(rows, func(i, j int) bool {
		if rows[i].Channel != rows[j].Channel {
			return rows[i].Channel < rows[j].Channel
		}
		if rows[i].Origin != rows[j].Origin {
			return rows[i].Origin < rows[j].Origin
		}
		return rows[i].Line < rows[j].Line
	})
	return rows, statuses, nil
}

// classifyDiscoveryLine turns one discovered line into a presentation row.
// relevant=false = the line names no backup tool (counted, never projected).
func classifyDiscoveryLine(l DiscoveredLine, channel string, now time.Time) (ExternalBackupDiscovery, bool) {
	row := ExternalBackupDiscovery{
		UID:        discoveryUID(l, channel),
		Channel:    channel,
		Origin:     l.Origin,
		Line:       l.Line,
		State:      DiscoveryStateOpaque,
		ObservedAt: now,
	}
	rest, scheduleWord := l.Line, ""
	if channel == DiscoveryChannelCrontab {
		schedule, command, split := splitCrontabLine(l.Line, l.UserColumn)
		if !split {
			// 调度前缀不可解析:整行按原文登记外部信息(纯登记,零判定)。
			row.ImportVerdict = ReasonDiscoveryNotUnderstood
			return row, true
		}
		rest, scheduleWord = command, schedule
	}
	row.ScheduleWord = scheduleWord
	f := parseScriptLine(rest)
	if f.engine == "" {
		return row, false
	}
	row.Engine = f.engine
	row.SubCommand = f.sub
	if f.parsed {
		row.State = DiscoveryStateParsed
		row.Sources = f.sources
		row.Target = f.target
	}
	row.Importable, row.ImportVerdict = judgeDiscoveryImport(row)
	return row, true
}

// splitCrontabLine splits a crontab line into the raw schedule word and
// the command portion. 保守规则:前 5 个空白分隔字段每个只允许
// [0-9A-Za-z*,/-](cron 数字/名字/步进词形;不认识的字符 = 拆不开,整行
// 交回由调用方纯登记),或整体以一个 @shortcut 词开头;系统 crontab 词形
// 在第 5 字段后再消费一个用户名字段。宁可拆不开交原行,不可误拆。
func splitCrontabLine(line string, userColumn bool) (schedule, command string, ok bool) {
	i := 0
	for i < len(line) && (line[i] == ' ' || line[i] == '\t') {
		i++
	}
	rest := line[i:]
	if rest == "" {
		return "", "", false
	}
	if rest[0] == '@' {
		j := strings.IndexAny(rest, " \t")
		if j < 0 {
			return "", "", false
		}
		return rest[:j], strings.TrimLeft(rest[j:], " \t"), true
	}
	consume := func(n int) (string, bool) {
		fields := make([]string, 0, n)
		for k := 0; k < n; k++ {
			j := strings.IndexAny(rest, " \t")
			if j < 0 {
				if k == n-1 {
					j = len(rest)
				} else {
					return "", false
				}
			}
			f := rest[:j]
			if !cronFieldWord(f) {
				return "", false
			}
			fields = append(fields, f)
			rest = strings.TrimLeft(rest[j:], " \t")
			if rest == "" && k < n-1 {
				return "", false
			}
		}
		return strings.Join(fields, " "), true
	}
	sched, ok := consume(5)
	if !ok {
		return "", "", false
	}
	if userColumn {
		j := strings.IndexAny(rest, " \t")
		if j < 0 {
			return "", "", false // 只有用户列没有命令
		}
		rest = strings.TrimLeft(rest[j:], " \t")
	}
	if rest == "" {
		return "", "", false
	}
	return sched, rest, true
}

// cronFieldWord pins the conservative schedule-field charset
// ([0-9A-Za-z*,/-] — digits, month/weekday names, steps, ranges, lists).
func cronFieldWord(f string) bool {
	if f == "" {
		return false
	}
	for i := 0; i < len(f); i++ {
		c := f[i]
		switch {
		case '0' <= c && c <= '9', 'a' <= c && c <= 'z', 'A' <= c && c <= 'Z':
		case c == '*' || c == ',' || c == '/' || c == '-':
		default:
			return false
		}
	}
	return true
}

// judgeDiscoveryImport is the import judgment table (文件头). It is pure:
// the verdict rides the row's own facts, and the reason word returned here
// is exactly the word the import verb refuses with.
func judgeDiscoveryImport(row ExternalBackupDiscovery) (bool, string) {
	if row.State != DiscoveryStateParsed {
		if row.Engine == DiscoveryEngineRclone {
			// rclone 词在案但本机无二进制、词形未钉(discipline 9):
			// 不分类语义,只如实登记缺席边界。
			return false, ReasonDiscoveryRcloneUnpinned
		}
		return false, ReasonDiscoveryNotUnderstood
	}
	switch row.Engine {
	case DiscoveryEngineRsync:
		// §8.1「只会镜像的工具不能满足历史备份最低契约」:rsync 任何
		// 形式(含 --link-dest 目录戏法)都不冒充有历史的 Backup。
		return false, ReasonDiscoveryMirrorOnly
	case DiscoveryEngineRestic:
		if row.SubCommand != "backup" {
			return false, ReasonDiscoveryNotABackupTask
		}
		if row.Target == "" {
			return false, ReasonDiscoveryRepoFormAbsent
		}
		if len(row.Sources) != 1 {
			return false, ReasonDiscoverySourceShapeUnsupported
		}
		if err := validateSource(row.Sources[0]); err != nil {
			return false, ReasonDiscoverySourceOutsideVocabulary
		}
		if err := validateTarget(row.Target); err != nil {
			return false, ReasonDiscoveryTargetOutsideVocabulary
		}
		return true, ReasonDiscoveryImportable
	default:
		return false, ReasonDiscoveryNotUnderstood
	}
}

// ImportDiscoveredBackup imports one discovered configuration as a Backup
// Task. The discovery is re-derived from the channel现场 (source truth on
// disk; a stale uid is typed NOT_FOUND), re-judged, and only an
// IMPORTABLE row becomes CreateTask. 脚本本体永不被执行,不创建任何
// operation;导入的日程恒为手动、保留恒为关闭(裁决见文件头)。
func (s *Service) ImportDiscoveredBackup(ctx context.Context, uid, name string) (BackupTask, error) {
	sources := s.discoveryWiring()
	if sources == nil {
		return BackupTask{}, discoveryUnwired()
	}
	now := time.Now()
	var found *ExternalBackupDiscovery
	for _, src := range sources {
		lines, _, err := src.Scan(ctx)
		if err != nil {
			continue // 该通道证据缺席:导入寻址在其余通道照常进行(状态如实)
		}
		for _, l := range lines {
			row, relevant := classifyDiscoveryLine(l, src.Channel(), now)
			if relevant && row.UID == uid {
				found = &row
			}
		}
	}
	if found == nil {
		return BackupTask{}, errs.E(errs.CodeNotFound,
			"no such discovered external backup on this host (现场已漂移或寻址过期)", "uid", uid)
	}
	if !found.Importable {
		return BackupTask{}, errs.E(CodeExternalUnsupported,
			"this discovery cannot be imported as a backup task",
			"uid", uid, "reason", found.ImportVerdict)
	}
	// CreateTask 是唯一受理点:源/目标形状、日程与保留词汇全部过既有
	// 受理门,导入不发明第二条准入路径。
	return CreateTask(ctx, s.db, TaskSpec{
		Name:          name,
		Source:        found.Sources[0],
		Target:        found.Target,
		ScheduleJSON:  []byte(importedScheduleJSON),
		RetentionJSON: []byte(importedRetentionJSON),
	})
}
