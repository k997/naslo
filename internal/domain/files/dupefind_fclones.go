//go:build linux

package files

// dupefind_fclones.go — dupefind 的 fclones 优先引擎(naslo-8youc;裁决
// naslo-0eo84,2026-11-17)。
//
// 引擎选择是装配职责:cmd/nasd 在构造期探测 fclones 二进制并经
// Config.FclonesPath 注入;域内该字段为空 = builtin 引擎(两引擎都是
// 完整实现,选择是能力调度不是诚实性降级——分发是软依赖,无二进制部署
// 照常服务)。域不做隐式 PATH 探测:可重现性优先,既有自研钉测不随宿主
// 环境漂移。
//
// 受控 spawn(裁决②):固定二进制路径(装配注入,非用户输入)+ 固定参数
// 白名单 + 无 shell;exclude 恒注入保留段词形(fclones 不识 naslo 保留段
// ——漏注入=扫进保留面,能力完整性,纪律 7);contentd 非特权进程身份
// 运行(数据面属主),无 root 提升。
//
// 参数词形与 JSON 报告词形均为 0.35.0 实测钉死(2026-11-17,-f json/
// --hash-fn sha256/-o/exit 语义逐项实跑;纪律 9 竖切钉测在
// dupefind_fclones_test.go,无二进制宿主诚实 skip):
//
//	{"header":{"version":"0.35.0","stats":{"group_count":..,
//	  "total_file_count":..,"total_file_size":..,"redundant_file_count":..,
//	  "redundant_file_size":..,...}},"groups":[{"file_len":35,
//	  "file_hash":"<sha256 64hex>","files":["/abs",...]}]}
//
// 取消三态(裁决③):ctx 取消 → kill → ctx.Err()(Runner cancelled);
// 预算 deadline → kill → interrupted(扫描纯读零写入效应,kill 后重扫
// 幂等安全,绝不伪 terminal)——与自研引擎的 succeeded+truncated 不同词
// 是裁决定的如实差异:fclones 无增量报告,kill 后无可解析的部分证据。
// fclones remove/link/move 等清理动词一律不用(首版零清理裁决不变)。
//
// 进度(裁决⑤):fclones 无逐文件回调 → 开局一次诚实未知(0/0)。
//
// 预算轴(裁决⑤):deadline → 进程预算;maxFiles/maxHashBytes 无旋钮
// 不适用——fclones 腿完整扫描 truncated:false,分级过程计数不适用置 0
// (engine 词形披露差异),权威 counters 是落库累计的 GroupsFound/
// WastedBytes 与报告 header.stats 的 total_file_count。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/operation"
)

// FclonesBinaryName 是探测的固定名字(装配 DetectFclones 与竖切测试共用)。
const FclonesBinaryName = "fclones"

// DetectFclones 探测 fclones 二进制(装配构造期调用;候选序:显式目录
// 优先,末位 PATH)。返回绝对路径;找不到 = 引擎不可用(装配不注入,
// builtin 服务)——探测缺席不是错误,是诚实的能力事实。
func DetectFclones(extraDirs ...string) string {
	candidates := make([]string, 0, len(extraDirs)+1)
	for _, dir := range extraDirs {
		if dir != "" {
			candidates = append(candidates, filepath.Join(dir, FclonesBinaryName))
		}
	}
	if path, err := exec.LookPath(FclonesBinaryName); err == nil {
		candidates = append(candidates, path)
	}
	for _, candidate := range candidates {
		if info, err := os.Stat(candidate); err == nil && !info.IsDir() && info.Mode()&0o111 != 0 {
			return candidate
		}
	}
	return ""
}

// fclonesReservedExcludes 是 spawn 参数白名单里恒注入的保留段 exclude 词形
// (裁决②:不可省略——保留面数据面不可见,与 dupefindWalkPhase 的
// IsReservedSegment 同词表,翻译成 fclones 的 glob 全路径匹配;段自身与
// 段下内容都排除)。
var fclonesReservedExcludes = func() []string {
	out := make([]string, 0, 8)
	for seg := range reservedSegmentNames {
		out = append(out, "**/"+seg, "**/"+seg+"/**")
	}
	sort.Strings(out)
	return out
}()

// fclonesThreads 是 --threads 的钉死值(裁决②:可重现性优先于设备自动
// 调优;default 池 4 线程——哈希是 IO+CPU 混合,4 是单机械盘不吃满、
// SSD 不浪费的折中;调整属部署裁决,改这里)。
const fclonesThreads = "default:4"

// fclonesReport 是 -f json 的报告词形(0.35.0 实测;tolerant 解析:字段
// 缺失零值,解析后的词形校验拒绝伪报告)。
type fclonesReport struct {
	Header struct {
		Version string `json:"version"`
		Stats   struct {
			GroupCount         int64 `json:"group_count"`
			TotalFileCount     int64 `json:"total_file_count"`
			TotalFileSize      int64 `json:"total_file_size"`
			RedundantFileCount int64 `json:"redundant_file_count"`
			RedundantFileSize  int64 `json:"redundant_file_size"`
		} `json:"stats"`
	} `json:"header"`
	Groups []struct {
		FileLen  int64    `json:"file_len"`
		FileHash string   `json:"file_hash"`
		Files    []string `json:"files"`
	} `json:"groups"`
}

// fclonesEngine 是探测并预检过的 fclones 引擎实例(构造期装配注入,
// Service 持有;nil = builtin)。
type fclonesEngine struct {
	binary  string
	version string
}

// newFclonesEngine 探测+--version 预检(一次进程:证可执行且取得版本词;
// 预检失败 = 引擎不可用,装配回退 builtin——fail-closed,不把跑不起来的
// 二进制当可用引擎)。
func newFclonesEngine(binary string) (*fclonesEngine, error) {
	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, binary, "--version").Output()
	if err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"files: fclones version probe failed; the binary cannot serve as the dupefind engine", "detail", err.Error())
	}
	version := strings.TrimSpace(string(out))
	if version == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "files: fclones version probe returned no version word")
	}
	return &fclonesEngine{binary: binary, version: version}, nil
}

// args 组装固定参数白名单(裁决②:rootPaths 是授权解析的宿主路径,唯一
// 的数据面输入;其余全部钉死)。
func fclonesArgs(reportPath string, rootPaths []string) []string {
	args := []string{
		"group",
		"-f", "json",
		"--hash-fn", "sha256", // digest 词形与自研引擎对齐(64hex;两表统一)
		"--threads", fclonesThreads,
	}
	for _, pattern := range fclonesReservedExcludes {
		args = append(args, "--exclude", pattern)
	}
	args = append(args, "-o", reportPath)
	args = append(args, rootPaths...)
	return args
}

// dupefindFclonesScan 执行 fclones 引擎腿(授权腿/清旧行是 handler 公共
// 段,此处只做引擎)。返回 error:
//   - ctx.Err()(Runner cancelled 词形)
//   - errDupefindInterrupted(deadline kill → handler 萰 interrupted)
//   - typed 拒绝(进程非零退出/报告词形破损/报告无 version)
func (s *Service) dupefindFclonesScan(ctx, dctx context.Context, op operation.Operation, rootIDs []string, res *DupefindResult) error {
	res.Engine = "fclones"
	// 诚实未知(裁决⑤):无逐文件回调,开局一次粗阶段词。
	if err := s.dupefindReportProgress(ctx, op.ID, 0, 0); err != nil {
		return err
	}
	// 授权后的宿主路径(裁决⑥前置:钉扎即授权词形——openStorageRoot 对
	// 无绑定/缺席根 typed 拒,与自研腿同门)。
	rootByHost := make(map[string]string, len(rootIDs))
	rootPaths := make([]string, 0, len(rootIDs))
	for _, rootID := range rootIDs {
		root, release, err := openStorageRoot(ctx, s.cfg.Roots, rootID)
		if err != nil {
			return err
		}
		rootByHost[root.Path()] = rootID
		rootPaths = append(rootPaths, root.Path())
		release()
	}

	report, err := os.CreateTemp("", "naslo-dupefind-fclones-*.json")
	if err != nil {
		return fmt.Errorf("files: create fclones report file: %w", err)
	}
	reportPath := report.Name()
	if err := report.Close(); err != nil {
		return fmt.Errorf("files: create fclones report file: %w", err)
	}
	defer os.Remove(reportPath)

	cmd := exec.CommandContext(dctx, s.fclones.binary, fclonesArgs(reportPath, rootPaths)...)
	// WaitDelay 上限 kill 后的 io 收尾:被杀进程遗留的子进程(继承
	// stderr 写端)不得把 Wait 拖过 2s——deadline/取消的返回延迟有界。
	cmd.WaitDelay = 2 * time.Second
	var stderr bytes.Buffer
	cmd.Stderr = &stderr
	if err := cmd.Start(); err != nil {
		return fmt.Errorf("files: start fclones: %w", err)
	}
	waitErr := make(chan error, 1)
	go func() { waitErr <- cmd.Wait() }()

	select {
	case err := <-waitErr:
		// 进程自己结束了:exit 0 解析报告;非零 typed 拒绝(stderr 摘要,
		// 不携带请求体字段——spawn 安全设计)。
		if err != nil {
			if _, exit := err.(*exec.ExitError); exit {
				return errs.E(errs.CodeDependencyBlocked,
					"files: fclones scan exited nonzero", "detail", fclonesStderrSummary(&stderr))
			}
			return fmt.Errorf("files: fclones scan: %w", err)
		}
	case <-ctx.Done():
		// 用户取消:kill(dctx 是 ctx 的 child,dctx.Done 同触;先显式
		// Kill 保证立即终止)→ cancelled 词形。
		_ = cmd.Process.Kill()
		<-waitErr
		return ctx.Err()
	case <-dctx.Done():
		// 预算 deadline:kill → interrupted(裁决③:无增量报告,部分
		// 证据不可解析;纯读重扫幂等安全)。
		_ = cmd.Process.Kill()
		<-waitErr
		return errDupefindInterrupted
	}

	raw, err := os.ReadFile(reportPath)
	if err != nil {
		return fmt.Errorf("files: read fclones report: %w", err)
	}
	return s.dupefindFclonesSettle(ctx, op, raw, rootByHost, res)
}

// dupefindFclonesSettle 解析报告并映射落库。词形门:version 缺席/组哈希
// 非 sha256 词形 = 破损报告 typed 拒绝(纪律 9:引擎版本漂移在此红)。
func (s *Service) dupefindFclonesSettle(ctx context.Context, op operation.Operation, raw []byte, rootByHost map[string]string, res *DupefindResult) error {
	var report fclonesReport
	if err := json.Unmarshal(raw, &report); err != nil {
		return errs.E(errs.CodeSchemaInvalid, "files: fclones report is not valid JSON", "detail", err.Error())
	}
	if report.Header.Version == "" {
		return errs.E(errs.CodeSchemaInvalid, "files: fclones report carries no version word (unrecognized engine shape)")
	}
	res.FclonesVersion = report.Header.Version
	res.FilesWalked = report.Header.Stats.TotalFileCount
	// 分级过程计数不适用(引擎不披露);0 语义随 Engine 词形披露。
	res.FilesSizeClustered = 0
	res.FilesPartiallyHashed = 0
	res.FilesFullyHashed = 0

	// 组序 = 尺寸降序完成序(裁决⑥,与自研腿同词形)。
	groups := report.Groups
	sort.SliceStable(groups, func(i, j int) bool { return groups[i].FileLen > groups[j].FileLen })
	for _, g := range groups {
		if err := ctx.Err(); err != nil {
			return err
		}
		if g.FileLen < 0 || !isDupefindDigestShape(g.FileHash) || len(g.Files) < 2 {
			return errs.E(errs.CodeSchemaInvalid,
				"files: fclones report group is not the pinned shape (hash/len/replicas)")
		}
		members, skipped := s.dupefindFclonesMembers(ctx, rootByHost, g.Files, res)
		res.FclonesSkipped += skipped
		if len(members) < 2 {
			continue // 剔除后不足重复:如实不成组(与自研身份重验跳过同裁决)
		}
		if err := s.dupefindPersistGroup(ctx, op.ID, strings.ToLower(g.FileHash), g.FileLen, members, res); err != nil {
			return err
		}
	}
	return nil
}

// dupefindFclonesMembers 把报告的宿主绝对路径映射回 (rootID, rel) 并在
// 钉扎根上补 stat(mtimeNs/ino — fclones 不报,keepSeq 需要;锚定词形与
// 自研腿同门)。不属于任何授权根的路径、stat 失败/缺席的成员被剔除并
// 计数(fail-closed:外路径绝不入库;已不是稳定重复候选的成员如实剔除,
// 与自研哈希腿身份重验跳过同裁决)。
func (s *Service) dupefindFclonesMembers(ctx context.Context, rootByHost map[string]string, paths []string, res *DupefindResult) ([]dupefindFile, int64) {
	members := make([]dupefindFile, 0, len(paths))
	byRoot := make(map[string][]dupefindFile)
	var skipped int64
	for _, p := range paths {
		rootID, rel, ok := dupefindRelativize(rootByHost, p)
		if !ok {
			skipped++
			continue
		}
		byRoot[rootID] = append(byRoot[rootID], dupefindFile{rootID: rootID, rel: rel})
	}
	for rootID, group := range byRoot {
		root, release, err := openStorageRoot(ctx, s.cfg.Roots, rootID)
		if err != nil {
			// 根在报告时刻到结算时刻之间变得不可寻址:该根成员全部剔除
			// (证据通道失效不是「不是重复」——但这批成员的归属根不可钉,
			// 剔除并计数,不 typed 拒整份报告:其余根的证据仍然成立)。
			skipped += int64(len(group))
			continue
		}
		for _, m := range group {
			if id, present, err := rootLstat(root, m.rel); err != nil {
				skipped++
			} else if !present {
				skipped++
			} else {
				m.size = id.Size
				m.mtimeNs = id.MtimeNs
				m.ino = id.Ino
				members = append(members, m)
			}
		}
		release()
	}
	_ = res
	return members, skipped
}

// dupefindRelativize 把 fclones 报告的宿主绝对路径归属到授权根:精确的
// host prefix,余部是根内相对路径。不属于任何授权根的路径不收(ok=false)
// ——fail-closed,外路径绝不入库。
func dupefindRelativize(rootByHost map[string]string, memberPath string) (rootID, rel string, ok bool) {
	for host, id := range rootByHost {
		if memberPath == host {
			return id, "", false // 根自身不是成员(排除段恒注入,正常不出现)
		}
		if strings.HasPrefix(memberPath, host+string(filepath.Separator)) {
			relPath, err := filepath.Rel(host, memberPath)
			if err != nil || strings.HasPrefix(relPath, "..") {
				continue
			}
			return id, filepath.ToSlash(relPath), true
		}
	}
	return "", "", false
}

// isDupefindDigestShape 是 sha256 hex 词形门(64 hex;与自研引擎 digest
// 同形——--hash-fn sha256 钉死)。
func isDupefindDigestShape(hash string) bool {
	if len(hash) != 64 {
		return false
	}
	for _, c := range hash {
		if !(c >= '0' && c <= '9' || c >= 'a' && c <= 'f' || c >= 'A' && c <= 'F') {
			return false
		}
	}
	return true
}

// fclonesStderrSummary 是进程失败词的 stderr 摘要(首行截断;诊断词不
// 携带请求体字段)。
func fclonesStderrSummary(stderr *bytes.Buffer) string {
	line := stderr.String()
	if i := strings.IndexByte(line, '\n'); i >= 0 {
		line = line[:i]
	}
	if len(line) > 200 {
		line = line[:200]
	}
	return line
}

// errDupefindInterrupted 是 fclones 腿的 deadline kill 词:handler 以
// interrupted 结算(重扫幂等安全),与取消(cancelled)严格分词。
var errDupefindInterrupted = errors.New("files: dupefind fclones scan interrupted by its budget deadline")

// interruptDupefindScan 把 deadline-killed 的扫描行结算 interrupted
// (interruptTrashBatch 同款 InterruptFrom:首个写者赢,并发移动的行不动)。
func (s *Service) interruptDupefindScan(ctx context.Context, operationID, reason string) error {
	gdb := s.sqliteDB()
	if gdb == nil {
		return errs.E(errs.CodeOperationUncertain,
			"files: the dupefind scan was interrupted and cannot persist an interrupted operation without the control database")
	}
	dctx := context.WithoutCancel(ctx)
	_, _, err := operation.NewStore(gdb).InterruptFrom(dctx, operationID, operation.StateRunning,
		reason)
	if err != nil {
		return fmt.Errorf("files: interrupt dupefind scan: %w", err)
	}
	return nil
}

// dupefindEngineFor 是 handler 的引擎选择:装配注入的 fclones 优先,缺席
// builtin(裁决①;域内零隐式探测——选择是装配事实)。
func (s *Service) dupefindEngineFor() *fclonesEngine { return s.fclones }
