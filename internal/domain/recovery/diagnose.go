package recovery

// diagnose.go — 诊断/日志导出(naslo-i3gp):architecture.md §13 :512
// 「nas-recovery 在本机完成……诊断/日志导出和安全模式」的离线腿。
//
// # 复用裁决(能复用则复用,不重造)
//
// 收集/脱敏/出站门的机制面整体复用 internal/support(naslo-uty.4 的
// support bundle 机器):注册来源制收集器(Builder)、结构性无 raw 通道
// 的脱敏字段(RedactedField 两级形态)、错误文本单一 choke 点掩蔽
// (MaskErrorText)、序列化字节 lint 整包门(Lint)。本文件只做三件事:
// 注册**离线诊断的来源闭集**、把来源事实落成 support.Content、把最终
// 字节写成本地导出产物。在线的授权/一次性下载 grant 面(Exporter)仍
// 归 nasd 的 HTTP 面——恢复 CLI 的产物是操作员在本机拿走的文件,不发明
// 第二条下载通道。
//
// # 包内容闭集
//
// 「包里能有什么」的答案是「注册了才有」(support 同款);离线诊断的
// 注册闭集冻结为三个来源(新增来源必须改 DiagnoseSources 与钉测):
//
//   - binary          本程序构建事实(版本/GOOS/GOARCH);
//   - install         数据目录盘点投影(inventory.go 的只读盘点;逐成员
//                     只报 role/kind/present/size/mode——**不带文件名**,
//                     路径经 RedactPath 定格,错误/detail 文本过
//                     MaskErrorText);
//   - recovery-state  恢复面状态(commit marker 在场与 digest、回滚/
//                     弃置产物计数与字节数、安全模式状态)。
//
// 在线 support bundle 已覆盖的运行时来源(审计事件、日志回看)不在本
// 闭集:审计面读库且其细节含对象引用,离线导出它需要另一次专门的脱敏
// 裁决,不顺手夹带(闭集纪律的最小充分)。
//
// # 敏感清单纪律(出站执法)
//
// 产物是要离开机器的。除 support 的结构性脱敏外,最终序列化字节再过
// 一道**敏感内容清单**(architecture.md §12 :478 的三类:凭据材料、
// 观察令牌、文件路径与文件名;NAS 出站半边的执法先例是 push 的
// inspectContent,正则词形逐字镜像,命中即 typed 拒绝、磁盘零字节)。
// 这道门是 belt-and-suspenders:闭集来源不携带用户文件名/路径,正常
// 构建永不命中;命中即说明脱敏线被绕过——整包拒绝。
//
// # 产物纪律
//
// 本地导出产物落在数据目录的恢复工作目录(<dataDir>/recovery/ 下,时间
// 戳命名,0600,临时文件+fsync+原子改名);-out 指向已存在文件=typed
// 拒绝(覆盖不是可重复授予);写后必观察(重读字节,sha256 对账回执);
// 导出全程零触碰源数据(闭集来源只读)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"runtime"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/support"
)

// 来源闭集(顺序=注册序=钉测锚)。
const (
	DiagnoseSourceBinary        = "binary"
	DiagnoseSourceInstall       = "install"
	DiagnoseSourceRecoveryState = "recovery-state"
)

// 来源诚实三态词汇(support 的封闭词表别名;本包测试与回执用)。
const (
	SourceStatusOK       = support.SourceOK
	SourceStatusFailed   = support.SourceFailed
	SourceStatusWithheld = support.SourceWithheld
)

// DiagnoseSources 返回离线诊断包的来源闭集(只读面;闭集钉测与 CLI
// 帮助共用)。
func DiagnoseSources() []string {
	return []string{DiagnoseSourceBinary, DiagnoseSourceInstall, DiagnoseSourceRecoveryState}
}

// DiagnoseOptions 是一次诊断导出的输入。
type DiagnoseOptions struct {
	// DataDir 是数据目录(盘点对象)。
	DataDir string
	// OutPath 是产物落点;空 = 缺省时间戳名(<dataDir>/recovery/
	// diagnostic-<UTC 时间戳>.json)。指向已存在文件 = typed 拒绝。
	OutPath string
	// Level 是脱敏档位(support.Level;空 = basic 最粗档)。admin 档
	// 是操作员显式选择的加细(basename/掩码子网),仍无原文通道。
	Level support.Level
	// Version 是调用方(nas-recovery CLI)自报的版本;空 = "unknown"
	// (如实,不编造)。
	Version string
}

// DiagnoseReceipt 是导出回执。
type DiagnoseReceipt struct {
	Path    string
	Bytes   int
	SHA256  string
	Level   support.Level
	Sources []string
}

// 敏感内容类别(与 push 出站门同清单:凭据材料/观察令牌/文件路径与
// 文件名,architecture.md §12 :478;词形逐字镜像 internal/platform/
// push 的 RE2 规则——同一契约两半,单方改清单会让任一侧钉测红出来)。
const (
	sensitiveClassCredential  = "credential-material"
	sensitiveClassObservation = "observation-token"
	sensitiveClassFilePath    = "file-path"
)

// 敏感内容规则(push 敏感清单的镜像执法;RE2 方言,扩展名尾边界用
// 消费式等价——push 注释同款)。
var sensitiveBundleRules = []struct {
	class string
	re    *regexp.Regexp
}{
	// (1) 凭据材料:会话/CSRF cookie 名、认证头形状、bearer 形状。
	{sensitiveClassCredential, regexp.MustCompile(`(?i)naslo_session`)},
	{sensitiveClassCredential, regexp.MustCompile(`(?i)naslo_csrf`)},
	{sensitiveClassCredential, regexp.MustCompile(`(?i)authorization\s*:`)},
	{sensitiveClassCredential, regexp.MustCompile(`(?i)set-cookie\s*:`)},
	{sensitiveClassCredential, regexp.MustCompile(`(?i)\bcookie\s*:`)},
	{sensitiveClassCredential, regexp.MustCompile(`(?i)\bbearer\s+[A-Za-z0-9._~+/=-]+`)},
	// (2) 服务端观察令牌(files wire `tok:<path>:<gen>`)。
	{sensitiveClassObservation, regexp.MustCompile(`\btok:[^:\s]+:\d+\b`)},
	// (3a) 已知扩展名 = 文件名。
	{sensitiveClassFilePath, regexp.MustCompile(`(?i)\.(jpg|jpeg|png|gif|webp|bmp|heic|heif|tif|tiff|pdf|docx?|xlsx?|pptx?` +
		`|odt|ods|odp|zip|7z|rar|tar|gz|tgz|bz2|xz|zst|mp3|flac|ogg|wav|m4a` +
		`|mp4|mkv|avi|mov|webm|iso|img|dmg|apk|deb|rpm|sqlite3?|db|log|ya?ml` +
		`|json|xml|csv|md|txt|bak|conf)(?:[^A-Za-z0-9]|$)`)},
	// (3b) NAS 现实持有的绝对 POSIX 路径前缀。
	{sensitiveClassFilePath, regexp.MustCompile(`(?i)(?:^|[\s(\[「【])/(?:data|mnt|home|srv|var|etc|opt|tmp|dev|proc|users` +
		`|volume[0-9]*)/`)},
}

// scanSensitiveBundle 把最终出站字节对敏感清单扫描;命中返回类别
// (denylist 机器:命中即整包不出)。空字节干净。
func scanSensitiveBundle(raw []byte) (string, bool) {
	text := string(raw)
	for _, rule := range sensitiveBundleRules {
		if rule.re.MatchString(text) {
			return rule.class, true
		}
	}
	return "", false
}

// Diagnose 收集离线诊断包并落成本地导出产物。流程:确认数据目录在场 →
// 注册来源闭集 → support.Build(三态收集+canonical JSON+lint 整包门)
// → 敏感清单出站门(命中即 typed 拒绝、磁盘零字节)→ 产物写盘(0600
// 原子写,已存在拒绝覆盖)→ 写后必观察(重读对账)。
func Diagnose(ctx context.Context, opts DiagnoseOptions) (DiagnoseReceipt, error) {
	if opts.DataDir == "" {
		return DiagnoseReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"diagnose requires the data directory", "field", "dataDir")
	}
	if info, err := os.Stat(opts.DataDir); err != nil {
		if os.IsNotExist(err) {
			return DiagnoseReceipt{}, errs.E(errs.CodeNotFound,
				"data directory does not exist; nothing to diagnose", "dataDir", opts.DataDir)
		}
		return DiagnoseReceipt{}, fmt.Errorf("recovery: stat data dir: %w", err)
	} else if !info.IsDir() {
		return DiagnoseReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"data directory is not a directory", "dataDir", opts.DataDir)
	}
	level := opts.Level
	if level == "" {
		level = support.LevelBasic
	}
	if !level.Valid() {
		return DiagnoseReceipt{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("diagnose level must be %q or %q", support.LevelBasic, support.LevelAdmin),
			"field", "level")
	}

	builder := support.NewBuilder()
	builder.Register(DiagnoseSourceBinary, diagnoseSourceBinary(opts.Version))
	builder.Register(DiagnoseSourceInstall, diagnoseSourceInstall(opts.DataDir))
	builder.Register(DiagnoseSourceRecoveryState, diagnoseSourceRecoveryState(opts.DataDir))
	raw, err := builder.Build(ctx, level)
	if err != nil {
		return DiagnoseReceipt{}, err
	}
	// 出站门:敏感清单命中 = 整包拒绝,磁盘零字节(先证拒绝,再谈写)。
	if class, hit := scanSensitiveBundle(raw); hit {
		return DiagnoseReceipt{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("diagnostic bundle refused (%s): sensitive content never leaves the system; the redaction line was bypassed", class))
	}

	out := opts.OutPath
	if out == "" {
		stamp := time.Now().UTC().Format("20060102T150405Z")
		out = filepath.Join(opts.DataDir, filepath.FromSlash(RecoveryDirName), "diagnostic-"+stamp+".json")
	}
	if _, err := os.Stat(out); err == nil {
		return DiagnoseReceipt{}, errs.E(errs.CodeAlreadyExists,
			"diagnostic artifact already exists; diagnose never overwrites",
			"path", filepath.Base(out))
	} else if !os.IsNotExist(err) {
		return DiagnoseReceipt{}, fmt.Errorf("recovery: stat diagnostic artifact: %w", err)
	}
	if err := os.MkdirAll(filepath.Dir(out), 0o700); err != nil {
		return DiagnoseReceipt{}, fmt.Errorf("recovery: create diagnostic dir: %w", err)
	}
	if err := writeFileSync(out, raw, 0o600); err != nil {
		return DiagnoseReceipt{}, err
	}
	if err := alignOwnership(out, opts.DataDir); err != nil {
		return DiagnoseReceipt{}, err
	}

	// 写后必观察:重读字节对账,并以同一敏感门复扫磁盘字节(出站门对
	// 「真正落盘的那串字节」负责)。
	disk, err := os.ReadFile(out)
	if err != nil {
		return DiagnoseReceipt{}, fmt.Errorf("recovery: read back diagnostic artifact: %w", err)
	}
	sum := sha256.Sum256(disk)
	rc := DiagnoseReceipt{
		Path:    out,
		Bytes:   len(disk),
		SHA256:  hex.EncodeToString(sum[:]),
		Level:   level,
		Sources: DiagnoseSources(),
	}
	if rc.Bytes != len(raw) || hex.EncodeToString(sum[:]) != artifactDigest(raw) {
		return DiagnoseReceipt{}, errs.E(errs.CodeOperationUncertain,
			"diagnostic artifact did not read back as written; verify the file by hand before sending it anywhere",
			"path", filepath.Base(out))
	}
	if _, hit := scanSensitiveBundle(disk); hit {
		return DiagnoseReceipt{}, errs.E(errs.CodeOperationUncertain,
			"diagnostic artifact on disk hits the sensitive list after write; delete it and investigate the redaction line",
			"path", filepath.Base(out))
	}
	return rc, nil
}

func artifactDigest(raw []byte) string {
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:])
}

// ---- 来源闭集的实现 ---------------------------------------------------------

// diagnoseSourceBinary 报告本程序构建事实。档位参数忽略:本来源无按
// 档形态(naslo-uhpp 的 SourceFunc 契约)。
func diagnoseSourceBinary(version string) support.SourceFunc {
	return func(_ context.Context, _ support.Level) (support.Content, error) {
		v := version
		if v == "" {
			v = "unknown"
		}
		return support.Content{
			"program": "nas-recovery",
			"version": v,
			"goos":    runtime.GOOS,
			"goarch":  runtime.GOARCH,
		}, nil
	}
}

// diagnoseMask 是诊断投影的自由文本掩蔽:MaskErrorText(路径/IP→占位
// 符)之后,再把布局词汇的**裸文件名**(无目录前缀、路径正则罩不住的
// 形态)替换为 "<name>"——敏感清单的文件名类对裸名也执法。成员名来自
// authoritativeMembers() 的固定布局词汇,闭集精确,不猜。
func diagnoseMask(s string) string {
	s = support.MaskErrorText(s)
	for _, m := range authoritativeMembers() {
		if m.Kind != "file" || strings.HasSuffix(m.Name, "-wal") || strings.HasSuffix(m.Name, "-shm") {
			continue // 基名替换已覆盖 -wal/-shm 变体
		}
		s = strings.ReplaceAll(s, m.Name, "<name>")
	}
	return s
}

// diagnoseSourceInstall 是数据目录盘点(inventory.go)的诊断投影:
// 控制库分类 + 逐成员 role/kind/present/size/mode。文件名与路径不出场
// ——成员名是固定布局词汇,但出站面按敏感清单执法一律不带;目录本身
// 经 RedactPath 按收集档位定格(naslo-uhpp 起档位走 SourceFunc 契约,
// 不再构造期烘焙),自由文本(detail)过 MaskErrorText。
func diagnoseSourceInstall(dataDir string) support.SourceFunc {
	return func(_ context.Context, level support.Level) (support.Content, error) {
		report, err := Inventory(dataDir)
		if err != nil {
			return nil, err
		}
		members := make([]any, 0, len(report.Files))
		for _, f := range report.Files {
			size := int64(0)
			if f.Present {
				size = f.Size
			}
			members = append(members, support.Content{
				"role":      f.Role,
				"kind":      f.Kind,
				"present":   f.Present,
				"sizeBytes": size,
				"mode":      f.Mode,
			})
		}
		db := support.Content{
			"class":               string(report.DB.Class),
			"binarySchemaVersion": report.DB.BinaryVersion,
		}
		if report.DB.Detail != "" {
			db["detail"] = diagnoseMask(report.DB.Detail)
		}
		if report.DB.SchemaVersion > 0 {
			db["schemaVersion"] = report.DB.SchemaVersion
			db["incarnation"] = report.DB.Incarnation
			db["integrity"] = support.MaskErrorText(report.DB.Integrity)
			db["foreignKeys"] = support.MaskErrorText(report.DB.ForeignKeys)
		}
		return support.Content{
			"dataDir":     support.RedactPath(dataDir).Form(level),
			"dataDirMode": report.DataDirMode,
			"controlDb":   db,
			"members":     members,
		}, nil
	}
}

// diagnoseSourceRecoveryState 报告恢复面状态:commit marker、回滚/弃置
// 产物(计数+字节,不带名)、安全模式状态。单件读失败诚实 failed
// (support 三态),绝不把解不开的 marker 说成无 marker;错误文本在
// 出源前过同一掩蔽线(Builder 的 choke 点之后再加这层同线预掩,幂等)。
func diagnoseSourceRecoveryState(dataDir string) support.SourceFunc {
	return func(_ context.Context, _ support.Level) (support.Content, error) {
		out := support.Content{}

		marker, err := LoadCommitMarker(dataDir)
		switch {
		case err != nil:
			return nil, fmt.Errorf("%s", diagnoseMask(err.Error()))
		case marker == nil:
			out["commitMarker"] = support.Content{"present": false}
		default:
			out["commitMarker"] = support.Content{
				"present":       true,
				"snapshotBytes": marker.SnapshotBytes,
				"createdAt":     marker.CreatedAt,
			}
		}

		rollback, discard, err := artifactCensus(dataDir)
		if err != nil {
			return nil, fmt.Errorf("%s", diagnoseMask(err.Error()))
		}
		out["rollbackArtifacts"] = rollback
		out["discardArtifacts"] = discard

		safe, err := LoadSafeMode(dataDir)
		if err != nil {
			return nil, fmt.Errorf("%s", diagnoseMask(err.Error()))
		}
		if safe == nil {
			out["safeMode"] = support.Content{"active": false}
		} else {
			reason := safe.Reason
			if reason != "" {
				reason = support.MaskErrorText(reason)
			}
			out["safeMode"] = support.Content{
				"active":    true,
				"enteredAt": safe.EnteredAt,
				"updatedAt": safe.UpdatedAt,
				"reason":    reason,
			}
		}
		return out, nil
	}
}

// artifactCensus 数恢复面的回滚(.pre-restore)与弃置(.pre-rollback)
// 产物(三件套各自计一件;只报计数与字节,不带名)。
func artifactCensus(dataDir string) (support.Content, support.Content, error) {
	dir := filepath.Join(dataDir, filepath.FromSlash(RecoveryDirName))
	entries, err := os.ReadDir(dir)
	if os.IsNotExist(err) {
		empty := support.Content{"count": 0, "totalBytes": int64(0)}
		return empty, support.Content{"count": 0, "totalBytes": int64(0)}, nil
	}
	if err != nil {
		return support.Content{}, support.Content{}, fmt.Errorf("recovery: list recovery dir: %w", err)
	}
	rollbackN, discardN := 0, 0
	var rollbackBytes, discardBytes int64
	for _, e := range entries {
		if e.IsDir() {
			continue
		}
		name := e.Name()
		switch {
		case strings.HasSuffix(name, rollbackArtifactSuffix),
			strings.HasSuffix(name, rollbackArtifactSuffix+"-wal"),
			strings.HasSuffix(name, rollbackArtifactSuffix+"-shm"):
			rollbackN++
			rollbackBytes += fileSizeOr(dir, name)
		case strings.HasSuffix(name, discardArtifactSuffix),
			strings.HasSuffix(name, discardArtifactSuffix+"-wal"),
			strings.HasSuffix(name, discardArtifactSuffix+"-shm"):
			discardN++
			discardBytes += fileSizeOr(dir, name)
		}
	}
	return support.Content{"count": rollbackN, "totalBytes": rollbackBytes},
		support.Content{"count": discardN, "totalBytes": discardBytes}, nil
}

func fileSizeOr(dir, name string) int64 {
	info, err := os.Stat(filepath.Join(dir, name))
	if err != nil {
		return 0
	}
	return info.Size()
}
