//go:build linux

package files

// extract.go — 归档解压写面(naslo-d9x.9;naslo-vkvt 扩展 tar 面,architecture.md §6.2「归档解压
// 同样拒绝路径逃逸和超出授权范围的内容」)。
//
// 支持格式(naslo-vkvt 裁决):zip、tar.gz、未压缩 tar——格式经打开句柄
// pread 前 512 字节魔数嗅探(gzip → zip → ustar → 全零空 tar)。tar.zst/
// tar.xz 依赖面缺位(go.mod/go.sum 无 zstd/xz 库,引入即新增依赖),明说
// 留票外;bzip2 stdlib 只读无 writer,测试夹具不可构造,同样留票外。
//
// 授权语义:解压是 files 域的授权写面动作,不是全局服务。授权对象是
// 「目标目录范围」(§6.2:依据主体、操作类型、空间或目录检查授权)——
// 调用方以 view-root 相对路径指定归档源与目标目录,域经注入的
// Authorizer(files.write on 目标目录、files.read on 归档源)逐请求判定,
// nil Authorizer 构造期拒绝(fail-closed,service.go 同纪律)。每个条目的
// 落地路径都是 join(目标目录, 清洗后条目名)——结构性保证不落在授权
// 范围之外,不存在需要逐条目字符串前缀判断的旁路。
//
// 两段式执行:预检在前、零树效果;落地在后、逐条目证据。
//
//	预检(第一遍,零树效果):zip 只读 central directory;tar 无 central
//	directory,改流式头扫描——完整解一遍流逐头检视(条目数/名字清洗/
//	成员类型/声明尺寸/深度/总字节,四项预算闸沿用 zip 语义),任一拒绝
//	都是对整个归档的 typed 拒绝,文件树一个字节都没有动(拒绝先于效果,
//	这是"拒绝路径逃逸"的最强形态:zip-slip/tar-slip 样例永远到不了
//	openat)。流式扫描自身有解流消费预算(scanByteBudget):gzip 膨胀
//	炸弹在扫描腿上就被钉死上限,而不是解到 8 TiB 才数完头。
//	落地(第二遍,冻结顺序):目录条目经 mkdirAllWrite(锚定 mkdirat,
//	EEXIST 仅在接受"锚上真目录"时通过;symlink 在路径上 = ELOOP,
//	嵌套挂载 = MOUNT_BOUNDARY);文件条目先写 staging 命名空间(预留名,
//	读写两面都不可见),fsync 后经 publishFrom 的 claim 握手
//	(RENAME_NOREPLACE,绝不覆盖在位对象)落地——与上传发布同一条
//	已审计的锚定链,解压没有自己的第二套写原语。zip 落地直接复用第一遍
//	解析出的 central directory;tar 无 central directory 可复用,第二遍
//	重新开流,逐成员事实(name/isDir/声明尺寸)必须与预检计划逐字相等
//	——漂移(归档在两遍之间被改写)按逐条目 IO_ERROR 拒绝该成员起
//	的全部剩余成员,已落地字节永远不超出预检过闸的请求量(配额闸钉的
//	就是那份计划)。
//
// zip 条目名编码建议层(naslo-k57p,提取 filebrowser archiveencoding,
// internal/platform/zipname):zip 面在名字清洗**之前**对 central
// directory 整包检测一次文件名编码(UTF-8 flag/Info-ZIP Unicode Path
// 元数据优先,遗留编码按文字证据计分,低置信不给建议)。建议只影响
// **解码方式**——有建议时条目名按建议解码后再进清洗,无建议时原文
// 字节原样进清洗(与引入检测层之前的字节行为逐字一致);清洗纪律、
// 预算闸与拒绝码不在检测层的手里。tar 面不接此层(PAX 自带 UTF-8
// 语义,无遗留代码页问题)。
//
// 名字清洗纪律(datapath.go 同款:字节精确,内核是命名权威,不做
// 大小写折叠或 Unicode 归一;zip/tar 共用同一个 cleanMemberName,一个
// 事实源):
//   - 拒绝 ".." 与 "." 段(zip-slip/tar-slip)、绝对路径(前导 /)、盘符与
//     UNC 形状(跨平台绝对形式,Linux 上虽是合法文件名,按票面逐字拒
//     绝)、NUL、保留命名空间段(.zfs/snapshot/.naslo-staging/.naslo-trash);
//   - 前导 "./" 段是词法无操作(`tar czf x .` 的主流产物,join 语义上
//     永不逃逸),剥除后按普通相对名清洗;内部 "." 段照旧逐字拒绝;
//   - tar 的归档根目录成员("./")不落地(目标目录已存在,落地是无操
//     作),不计入条目;zip 面无此产物,整包拒绝不变;
//   - "\" 不是分隔符(Linux 普通字节),不做反斜杠翻译——含 "\" 的
//     成员名是一个(安全的)怪名文件,不逃逸;
//   - symlink/硬链接/特殊文件成员一律 UNSUPPORTED:本面不物化符号链接
//     (读面本就不服务 symlink,物化出来的是读面不可见的对象),所以
//     "压缩包内 symlink 条目指向目标"的场景在预检就整体拒绝。tar 的
//     硬链接经 FileInfo 报告为 IsRegular(实测钉死 2026-10-13,
//     go 1.27 stdlib),类型闸以 typeflag 为唯一诚实轴。
//
// 资源上限(§6.2 超大/超深压缩包;每条都是配置裁决,域测试钉死,装配
// 走缺省不另立数值;0 取缺省、负数构造期 typed 拒绝,preview.go
// PreviewConfig 同款纪律):
//   - 归档源 ≤ MaxExtractArchiveBytes(打开句柄 fstat,读一个字节之前拒绝);
//   - 条目数 ≤ MaxExtractEntries(zip 自身 16 位条目计数字段的天花板
//     65535,预检必须逐条目走完的名字清洗预算);
//   - 单成员声明尺寸 ≤ MaxExtractEntryBytes(4 GiB:整部长片文件的
//     NAS 尺度,总预算的一半——单成员不能静默吃满总预算);
//   - 总解压字节 ≤ MaxExtractTotalBytes(8 GiB:膨胀炸弹门,zip 按
//     central directory 声明值求和、tar 按头声明值求和,任何解压开始
//     之前拒绝);
//   - 条目深度 ≤ MaxExtractDepth(64 段:深嵌套炸弹门,是写面
//     maxRelSegments=256 形状预算的 1/4——资源拒绝先于偶然的形状拒绝);
//   - tar 扫描解流消费 ≤ scanByteBudget(条目内容按声明值已入总字节
//     预算;预算盖住的是"头块+对齐填充+PAX 记录"这类非内容字节——
//     PAX 膨胀炸弹在扫描腿钉死上限,见 scanOverheadPerEntry 注)。
//
// 三态结算(lessons/concurrency.md §3):逐条目证据行(DONE/FAILED/
// UNRESOLVED + typed code),整体 State = UNRESOLVED 存在 → UNCERTAIN;
// FAILED 存在 → FAILED;否则 SUCCEEDED。落地后的目录名 durability 腿
// (逐目录 fsync)失败 → UNCERTAIN:名字可见、持久性未证,与上传发布
// 的 IO-001 同一族,绝不记 FAILED 谎报未发生。
//
// 文件 I/O 全部在写事务外(本面不持有任何账本事务);staging 残料由
// removeTreeAnchored 有界清扫(成功、失败、拒绝同规),绝不留在共享树。
// tar.gz 的诚实成本:两遍各完整解压一次流(无 central directory 可复
// 用),换取预检零树效果与落地冻结顺序——不是缺陷,是两段式在流式
// 格式上的代价。

import (
	"archive/tar"
	"archive/zip"
	"compress/gzip"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/platform/zipname"
)

// CodeArchiveEscape marks a member whose name (or type) would place content
// outside the authorized destination scope: dot-segment traversal, absolute
// or drive-letter/UNC forms, reserved namespaces, and symlink/special
// members. 403 Blocked — the refusal is deterministic, retry never helps.
const CodeArchiveEscape errs.Code = "ARCHIVE_ESCAPE"

func init() {
	errs.Declare(CodeArchiveEscape)
	errs.Define(CodeArchiveEscape, 403, errs.Blocked)
}

// Authorization action words this face judges on (the assembly's authorizer
// owns the vocabulary; these are the same words the batch executor uses).
const (
	ExtractReadAction  = "files.read"
	ExtractWriteAction = "files.write"
)

// Default extraction resource caps (see the file comment for the rationale
// each number is judged on).
const (
	DefaultMaxExtractArchiveBytes int64 = 8 << 30 // 8 GiB compressed source
	DefaultMaxExtractTotalBytes   int64 = 8 << 30 // 8 GiB total expansion
	DefaultMaxExtractEntryBytes   int64 = 4 << 30 // 4 GiB single member
	DefaultMaxExtractEntries            = 65536   // zip's own 16-bit count ceiling
	DefaultMaxExtractDepth              = 64      // segments, 1/4 of the 256 shape budget
	// maxExtractFailuresReported bounds the per-entry failure projection
	// (batch Result 的 failedItems 截断 100 条同款;计数不截断).
	maxExtractFailuresReported = 100
	// MaxExtractDuration bounds one extraction pass wall clock (归档面
	// MaxArchiveDuration 同款两倍预算:两趟解压 + 落地 fsync)。到点后
	// pass-2 在成员界停止,已落地成员如实结算,目标锁在有限时间内释放
	// ——绝不无限持有(naslo-upaog)。
	MaxExtractDuration = 60 * time.Minute
)

// extractUIDPrefix 是解压暂存目录的 uid 前缀(.naslo-staging/<uid>/):
// 本进程独占铸造、与 fbatch-/upl- 互斥的确定性词形——崩溃中断的解压
// 暂存无任何账本行,前缀 + 时龄是它的回收证据(naslo-0xzny)。
const extractUIDPrefix = "ext-"

// staleExtractSweepAge 是 ext- 残料的回收时龄:解压是同步两遍执行,
// MaxExtractDuration 是单趟墙钟上限,两倍即「不可能仍存活的解压」证明
// 界;时龄门槛同时为未来的周期性 sweep 预留安全余量(本 sweep 是 boot
// 腿,boot 时无在途解压)。
const staleExtractSweepAge = 2 * MaxExtractDuration

// extractCanceledErr 把 pass 间的取消/预算到点折成 typed 拒绝:扫描腿
// (pass 1)零树效果,直接拒绝;落地腿(pass 2)由调用方按成员入账。
func extractCanceledErr(err error) error {
	return errs.E(errs.CodeTimeout,
		"extract: the pass was canceled before completion (client disconnect or budget deadline); no result is invented for members not reached",
		"cause", err.Error())
}

// Streaming-scan budget constants (tar faces; see scanByteBudget).
const (
	// scanOverheadPerEntry is the non-content wire headroom one tar member
	// may consume: one header block + alignment padding (≤1 KiB) plus a
	// PAX long-name record sized by this face's own gates (64 segments ×
	// 255 B ≈ 16 KiB), doubled for headroom. Anything beyond is framing
	// no legitimate producer emits at our gates.
	scanOverheadPerEntry = 32 << 10
	// scanTailSlack covers the two EOF blocks and end-of-archive padding.
	scanTailSlack = 64 << 10
)

// Extract states (the SUCCEEDED/FAILED/UNCERTAIN three-state vocabulary).
const (
	ExtractSucceeded = "SUCCEEDED"
	ExtractFailed    = "FAILED"
	ExtractUncertain = "UNCERTAIN"
)

// ExtractConfig is the extraction face's resource configuration. Zero takes
// the default; a negative value is a construction-time typed refusal
// (没有静默纠正, PreviewConfig.normalized 同款).
type ExtractConfig struct {
	MaxArchiveBytes int64
	MaxTotalBytes   int64
	MaxEntryBytes   int64
	MaxEntries      int
	MaxEntryDepth   int
}

func (c ExtractConfig) normalized() (ExtractConfig, error) {
	out := c
	switch {
	case out.MaxArchiveBytes == 0:
		out.MaxArchiveBytes = DefaultMaxExtractArchiveBytes
	case out.MaxArchiveBytes < 0:
		return out, errs.E(errs.CodeInternal, "files: MaxArchiveBytes must be >= 0")
	}
	switch {
	case out.MaxTotalBytes == 0:
		out.MaxTotalBytes = DefaultMaxExtractTotalBytes
	case out.MaxTotalBytes < 0:
		return out, errs.E(errs.CodeInternal, "files: MaxTotalBytes must be >= 0")
	}
	switch {
	case out.MaxEntryBytes == 0:
		out.MaxEntryBytes = DefaultMaxExtractEntryBytes
	case out.MaxEntryBytes < 0:
		return out, errs.E(errs.CodeInternal, "files: MaxEntryBytes must be >= 0")
	}
	switch {
	case out.MaxEntries == 0:
		out.MaxEntries = DefaultMaxExtractEntries
	case out.MaxEntries < 0:
		return out, errs.E(errs.CodeInternal, "files: MaxEntries must be >= 0")
	}
	switch {
	case out.MaxEntryDepth == 0:
		out.MaxEntryDepth = DefaultMaxExtractDepth
	case out.MaxEntryDepth < 0:
		return out, errs.E(errs.CodeInternal, "files: MaxEntryDepth must be >= 0")
	}
	return out, nil
}

// ExtractEntryFailure is one member's evidence row: the archive member name,
// the typed refusal code, and the reason text.
type ExtractEntryFailure struct {
	Entry  string `json:"entry"`
	Code   string `json:"code"`
	Reason string `json:"reason"`
}

// ExtractResult is the business fact of one extraction pass. State is the
// honest three-state settlement; Failures is bounded (counts are not).
type ExtractResult struct {
	UID               string                `json:"uid"`
	State             string                `json:"state"`
	Total             int                   `json:"total"`
	Done              int                   `json:"done"`
	Failed            int                   `json:"failed"`
	Unresolved        int                   `json:"unresolved"`
	Failures          []ExtractEntryFailure `json:"failures,omitempty"`
	FailuresTruncated bool                  `json:"failuresTruncated,omitempty"`
	Errors            []string              `json:"errors,omitempty"`
}

// ExtractRequest is one extraction submission. 寻址(naslo-oivm.3):归档源
// 与目标目录分别归因 Storage(RootID/DestRootID,spc-*)、各自判权——源读
// 与目标写是两条授权腿,互不借用。目标目录必须是该根下真实存在的目录:
// 授权 scope 是那个目录子树,从来不是「整个根」。
type ExtractRequest struct {
	Principal  string
	RootID     string
	ArchiveRel string
	DestRootID string
	DestDirRel string
}

// ExtractService is the archive-extraction write face. All methods are safe
// for concurrent use: same-destination extractions serialize on the
// destination (the keyedLocks shape of the transfer face), and every
// filesystem mutation happens outside any transaction. 归档根与目标根逐
// 请求解析钉扎(oivm.3;staging 落目标 Storage 的保留段——成员发布 rename
// 与落地同设备)。
type ExtractService struct {
	auth  Authorizer // required (nil refused at construction)
	roots RootResolver
	cfg   ExtractConfig
	locks keyedLocks
}

// NewExtractService builds the extraction face over the injected root
// addressing source. A nil Authorizer or nil Roots is a construction-time
// refusal — 解压没有授权门或寻址事实源不允许存在.
func NewExtractService(roots RootResolver, auth Authorizer, cfg ExtractConfig) (*ExtractService, error) {
	if auth == nil {
		return nil, errs.E(errs.CodeInternal,
			"files: extract requires an Authorizer (授权门缺席的解压面不允许存在)")
	}
	if roots == nil {
		return nil, errs.E(errs.CodeInternal,
			"files: extract requires a RootResolver (寻址事实源缺席的解压面不允许存在)")
	}
	c, err := cfg.normalized()
	if err != nil {
		return nil, err
	}
	return &ExtractService{auth: auth, roots: roots, cfg: c}, nil
}

// Extract runs one extraction pass: preflight (whole-archive typed refusals,
// zero tree effect) then the frozen-order landing pass. See the file comment
// for the two-pass discipline and the settlement vocabulary.
func (s *ExtractService) Extract(ctx context.Context, req ExtractRequest) (ExtractResult, error) {
	if req.Principal == "" {
		return ExtractResult{}, errs.E(errs.CodeSchemaInvalid, "extract: principal is required", "field", "principal")
	}
	if req.RootID == "" || req.DestRootID == "" {
		return ExtractResult{}, errs.E(errs.CodeSchemaInvalid,
			"extract: archive and destination roots are required",
			"field", map[bool]string{true: "rootId", false: "destRootId"}[req.RootID == ""])
	}
	destDir, err := NormalizeRelPath(req.DestDirRel)
	if err != nil {
		return ExtractResult{}, fmt.Errorf("extract: destination: %w", err)
	}
	archiveRel, err := NormalizeRelPath(req.ArchiveRel)
	if err != nil {
		return ExtractResult{}, fmt.Errorf("extract: archive source: %w", err)
	}
	// 授权先行(顺序即语义):授权拒绝必须先于任何存在性回答,与预览面
	// 同一钉(拒绝 403,不泄露路径存在性)。归档源与目标目录分别归因
	// Storage、各自判权(oivm.3)。
	if err := s.auth.Authorize(ctx, req.Principal, ExtractReadAction, req.RootID, archiveRel); err != nil {
		return ExtractResult{}, err
	}
	if err := s.auth.Authorize(ctx, req.Principal, ExtractWriteAction, req.DestRootID, destDir); err != nil {
		return ExtractResult{}, err
	}
	// 双根钉扎(oivm.3):归档源在其根下打开,成员落地在其目标根下——
	// staging 落目标 Storage 的保留段,发布 rename 与落地同设备。
	destRoot, releaseDest, err := openStorageRoot(ctx, s.roots, req.DestRootID)
	if err != nil {
		return ExtractResult{}, err
	}
	defer releaseDest()
	archiveRoot, releaseArchive, err := openStorageRoot(ctx, s.roots, req.RootID)
	if err != nil {
		return ExtractResult{}, err
	}
	defer releaseArchive()
	// The destination must be a real directory on the anchor (the scope every
	// member lands inside). probe is anchored + dev-revalidated; a symlink
	// destination is a non-dir object here and refused, never followed.
	ps, err := destRoot.probe(destDir)
	if err != nil {
		return ExtractResult{}, fmt.Errorf("extract: destination: %w", err)
	}
	if !ps.Present {
		return ExtractResult{}, errs.E(errs.CodeNotFound,
			"extract: the destination directory does not exist", "path", destDir)
	}
	if ps.Mode&unix.S_IFMT != unix.S_IFDIR {
		return ExtractResult{}, errs.E(errs.CodeSchemaInvalid,
			"extract: the destination is not a directory", "path", destDir)
	}

	// Same-destination extractions serialize (two passes racing one tree
	// would turn NOREPLACE conflicts into a flaky failure mix).
	unlock := s.locks.lock("extract:" + req.DestRootID + ":" + destDir)
	defer unlock()

	// 执行预算(naslo-upaog):两趟解压+落地全程有界——断连的孤儿请求
	// 与超慢归档都不能无限持有目标锁(取锁不可取消,预算是锁持有期的
	// 上界)。到点后 pass 在成员界停止,已落地成员照常三态结算。
	budgetCtx, cancelBudget := context.WithTimeout(ctx, MaxExtractDuration)
	defer cancelBudget()
	ctx = budgetCtx

	// The archive opens through its pinned root: regular-file enforced,
	// O_NOFOLLOW (a symlinked archive is refused, never followed outside the
	// storage), dev-revalidated at every segment.
	h, err := archiveRoot.Open(archiveRel)
	if err != nil {
		return ExtractResult{}, fmt.Errorf("extract: open archive: %w", err)
	}
	defer h.Close()
	size, err := h.Size()
	if err != nil {
		return ExtractResult{}, fmt.Errorf("extract: stat archive: %w", err)
	}
	if size > s.cfg.MaxArchiveBytes {
		return ExtractResult{}, errs.E(errs.CodePayloadTooLarge,
			"extract: the archive exceeds the source size budget",
			"limitBytes", fmt.Sprint(s.cfg.MaxArchiveBytes), "sizeBytes", fmt.Sprint(size))
	}
	kind, err := sniffArchiveFormat(h)
	if err != nil {
		return ExtractResult{}, err
	}

	// ---- pass 1: preflight. Every refusal below lands BEFORE any tree
	// effect: the whole archive is typed-refused with the tree untouched.
	var plan []memberPlan
	var total int64
	var zr *zip.Reader
	var charset string
	switch kind {
	case fmtZip:
		var zerr error
		zr, zerr = zip.NewReader(handleReaderAt{h: h}, size)
		if zerr != nil {
			return ExtractResult{}, errs.E(errs.CodeSchemaInvalid,
				"extract: the source does not parse as a zip archive")
		}
		// Encoding suggestion layer (naslo-k57p): one archive-wide detection
		// over the parsed central directory, BEFORE any name cleaning. The
		// suggestion only changes HOW names decode; the byte-exact cleaning,
		// budget and refusal disciplines below are untouched by it. An empty
		// suggestion (low confidence) keeps the raw bytes verbatim.
		charset = zipname.Inspect(zr.File).Suggested
		plan, total, err = s.scanZip(ctx, zr, destDir, charset)
	default: // fmtTarGz / fmtTar: no central directory — stream the headers.
		plan, total, err = s.scanTar(ctx, h, size, kind == fmtTarGz, destDir)
	}
	if err != nil {
		return ExtractResult{}, err
	}

	// 写面配额闸(naslo-6d0 判定,naslo-vgqt 判定+预留):预检(第一遍,
	// 零树效果)之后、落地(第二遍)之前——请求量 = 声明总解压字节,目标
	// = 授权目录 scope。拒绝 typed 透传(STORAGE_QUOTA_EXCEEDED /
	// OBSERVATION_STALE),树零效果(与 pass-1 各拒绝腿同一契约:拒绝先于
	// 效果)。通过即按请求内一次性键预留声明量(naslo-vgqt):解压落地
	// 期间声明量占用在途,N 路并发解压合计不越限;结算两腿——成功且有
	// 落地交写后观察结算(RecordWriteUsage 携同一 Holder),其余路径
	// defer 归还。
	destAbs := filepath.Join(destRoot.Path(), filepath.FromSlash(destDir))
	quotaHolder := ids.NewUID("qtr-")
	release, err := quotaReserve(ctx, QuotaWrite{
		DestAbs:        destAbs,
		Principal:      req.Principal,
		RequestedBytes: total,
		Holder:         quotaHolder,
	})
	if err != nil {
		return ExtractResult{}, err
	}
	observedSettles := false
	defer func() {
		if !observedSettles {
			release()
		}
	}()

	// Pass-2 sources open only after every whole-archive gate has passed
	// (a refused extraction never pays the second decompression).
	var feeder memberFeeder
	switch kind {
	case fmtZip:
		// The feeder re-derives member facts from the same parsed central
		// directory — the same deterministic decode the preflight ran.
		feeder = &zipFeeder{files: zr.File, charset: charset}
	default:
		tf, tferr := newTarFeeder(h, size, kind == fmtTarGz, s.scanByteBudget())
		if tferr != nil {
			return ExtractResult{}, tferr
		}
		feeder = tf
	}

	// ---- pass 2: land the members in frozen (central directory / stream)
	// order. Every feeder fact is pinned against the preflight plan: the zip
	// feeder re-derives it from the same parsed central directory (always
	// equal), the tar feeder re-streams the archive (drift refuses).
	res := ExtractResult{UID: ids.NewUID(extractUIDPrefix), Total: len(plan)}
	record := func(entry, code, reason string) {
		if len(res.Failures) >= maxExtractFailuresReported {
			res.FailuresTruncated = true
			return
		}
		res.Failures = append(res.Failures, ExtractEntryFailure{Entry: entry, Code: code, Reason: reason})
	}
	dirNames := map[string]bool{} // every directory whose name must be proven durable
	// rememberDirs records destDir and every directory at or below it on the
	// member's landing chain (joinedRel is destDir-prefixed; the sweep keys
	// are full view-relative paths).
	rememberDirs := func(joinedRel string) {
		cur := destDir
		dirNames[cur] = true
		rest := strings.TrimPrefix(joinedRel, destDir+"/")
		if rest == "" || rest == joinedRel {
			return
		}
		for _, seg := range strings.Split(rest, "/") {
			cur = cur + "/" + seg
			dirNames[cur] = true
		}
	}
	var staging *Root
	var releaseStaging func()
	stagingReady := false
	defer func() {
		if releaseStaging != nil {
			releaseStaging()
		}
	}()
	// landedBytes 是 pass-2 的落地字节累计(仅核实落地成员的声明尺寸;
	// 失败/未决成员永不计入——未决成员的效果可能已落地但证明腿缺失,
	// 台账宁可欠记不虚记,naslo-ii0m):结算腿按它给 USER 层写面台账记账。
	var landedBytes int64
	for seq := 0; seq < len(plan); seq++ {
		want := plan[seq]
		// 协作取消检查点(naslo-upaog):成员界是安全停止点——已落地成员
		// 保留事实,未触达成员如实按「未执行」入账,绝不伪造结果;随后
		// 照常走持久化证明/清扫/结算腿(锁随 defer 释放)。
		if cerr := ctx.Err(); cerr != nil {
			for ; seq < len(plan); seq++ {
				record(plan[seq].name, string(errs.CodeTimeout), "extraction stopped before this member: "+cerr.Error())
				res.Failed++
			}
			break
		}
		fd, ferr := feeder.next()
		if ferr != nil || fd.name != want.name || fd.isDir != want.isDir || fd.declared != want.declared {
			// tar 漂移腿:第二遍流不再复述预检计划(归档在两遍之间被
			// 改写)。该成员起全部逐条目 IO_ERROR 拒绝——已落地字节不
			// 超出预检请求量,漂移成员的任何字节永远不落地。
			reason := "the archive drifted from the preflight plan"
			if ferr != nil {
				reason += ": " + ferr.Error()
			} else {
				reason = fmt.Sprintf("%s (member %d wanted %q dir=%v declared=%d bytes)",
					reason, seq, want.name, want.isDir, want.declared)
			}
			for ; seq < len(plan); seq++ {
				record(plan[seq].name, CodeIOError, reason)
				res.Failed++
			}
			break
		}
		joined := destDir + "/" + want.name
		if want.isDir {
			segs, err := splitRelWrite(joined)
			if err != nil {
				record(want.name, codeOf(err), err.Error())
				res.Failed++
				continue
			}
			if err := destRoot.mkdirAllWrite(segs, 0o700); err != nil {
				record(want.name, codeOf(err), err.Error())
				res.Failed++
				continue
			}
			rememberDirs(joined)
			res.Done++
			continue
		}
		// The landing parent chain is created anchored (mkdirat per segment,
		// EEXIST accepted only for a real on-anchor directory): a planted
		// symlink in the chain refuses here (ELOOP), a nested mount refuses
		// MOUNT_BOUNDARY — the member never lands through either.
		parentSegs, perr := splitRelWrite(parentRel(joined))
		if perr != nil {
			record(want.name, codeOf(perr), perr.Error())
			res.Failed++
			continue
		}
		if merr := destRoot.mkdirAllWrite(parentSegs, 0o700); merr != nil {
			record(want.name, codeOf(merr), merr.Error())
			res.Failed++
			continue
		}
		if !stagingReady {
			// Defer creating the hidden namespace until this member's
			// destination ancestry has passed the no-symlink walk. If every
			// member is blocked by a planted link, refusal leaves no staging
			// directory behind.
			staging, releaseStaging, err = ensureReservedRoot(destRoot.Path(), stagingNamespace)
			if err != nil {
				return res, err
			}
			if err := staging.mkdirAllWrite([]string{res.UID}, 0o700); err != nil {
				return res, fmt.Errorf("extract: create staging directory: %w", err)
			}
			stagingReady = true
		}
		fcode, freason := s.landMember(ctx, destRoot, staging, res.UID, seq, joined, want.declared, fd.open)
		if fcode != "" {
			record(want.name, fcode, freason)
			switch fcode {
			case CodeCommitUncertain:
				res.Unresolved++
			default:
				res.Failed++
			}
			continue
		}
		rememberDirs(parentRel(joined))
		landedBytes += want.declared
		res.Done++
	}

	// ---- durability sweep: every created directory NAME must be proven
	// durable before the pass claims DONE for its entries. A failed fsync is
	// the IO-001 window — names visible, durability unproven → UNCERTAIN,
	// never a fabricated clean failure.
	for rel := range dirNames {
		if err := destRoot.fsyncDirRel(rel); err != nil {
			res.Errors = append(res.Errors, "directory durability proof failed for "+rel+": "+err.Error())
		}
	}

	// Staging sweep (success, failure, refusal — same rule): the extraction's
	// staging material is never left in the shared tree.
	if stagingReady {
		budget := maxRecursiveDeleteEntries
		if err := removeTreeAnchored(staging, res.UID, &budget); err != nil {
			res.Errors = append(res.Errors, "staging sweep left material behind: "+err.Error())
		}
	}

	// 写后台账校准(naslo-6d0;j00j 裁决:du 观察移出请求路径):有落地
	// 才触发;装配只做归因/记账/预留结算并唤醒 walker,不等待走树,失败
	// 由装配留痕,不翻转三态结算(观察是台账校准,不是写的一部分)。
	// 预留结算(naslo-vgqt):携请求内键,归因完成即归还;零落地路径不经
	// 此腿,defer 归还。USER 层写面台账同腿结算记账(naslo-ii0m):按落地
	// 成员的核实声明尺寸记账(landedBytes),主体随请求。
	if res.Done > 0 {
		observedSettles = true
		quotaRecordWriteUsage(ctx, QuotaWrite{DestAbs: destAbs,
			Principal: req.Principal, RequestedBytes: landedBytes, Holder: quotaHolder})
	}

	switch {
	case len(res.Errors) > 0 || res.Unresolved > 0:
		res.State = ExtractUncertain
	case res.Failed > 0:
		res.State = ExtractFailed
	default:
		res.State = ExtractSucceeded
	}
	return res, nil
}

// memberPlan is one member's preflight fact row: the cleaned name, the
// directory bit, and the declared content size. Pass 2 must reproduce this
// row verbatim before any of its bytes may land.
type memberPlan struct {
	name     string
	isDir    bool
	declared int64
}

// feed is one pass-2 member fact set plus its content opener. The facts are
// pinned against the plan by the landing loop; open yields the member's
// content stream exactly once (zip: the central-directory entry; tar: the
// current stream position, single-pass sequential).
type feed struct {
	name     string
	isDir    bool
	declared int64
	open     func() (io.ReadCloser, error)
}

// memberFeeder yields the archive's members in frozen pass-1 order for the
// landing pass. The zip feeder answers from the parsed central directory
// (deterministic — always equal to the plan); the tar feeder re-streams the
// archive (tar has no central directory), and the landing loop pins every
// fact against the preflight plan — drift refuses the remaining members, so
// landed bytes never exceed the preflighted budget.
type memberFeeder interface {
	next() (feed, error)
}

// zipFeeder is the zip pass-2 source. charset is the pass-1 encoding
// suggestion; the feeder re-derives every member fact (decode + clean) from
// the same parsed central directory, so pass 2 always reproduces the plan.
type zipFeeder struct {
	files   []*zip.File
	charset string
	i       int
}

func (z *zipFeeder) next() (feed, error) {
	if z.i >= len(z.files) {
		return feed{}, io.EOF
	}
	f := z.files[z.i]
	z.i++
	raw, derr := decodeZipEntryName(f, z.charset)
	if derr != nil {
		return feed{}, derr
	}
	name, isDir, err := cleanMemberName(raw)
	if err != nil {
		// Unreachable after pass 1 (same parsed central directory, same
		// deterministic decode + cleaner) — answered honestly, never swallowed.
		return feed{}, err
	}
	return feed{name: name, isDir: isDir, declared: int64(f.UncompressedSize64), open: f.Open}, nil
}

// tarFeeder is the tar pass-2 source: a fresh re-stream of the archive.
type tarFeeder struct {
	tr *tar.Reader
}

func newTarFeeder(h *FileHandle, size int64, gz bool, budget int64) (*tarFeeder, error) {
	tr, err := openTarStream(h, size, gz, budget)
	if err != nil {
		return nil, err
	}
	return &tarFeeder{tr: tr}, nil
}

func (f *tarFeeder) next() (feed, error) {
	for {
		hdr, err := f.tr.Next()
		if err != nil {
			return feed{}, err // io.EOF or a stream error: the drift leg
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue // PAX global defaults: metadata, not a member
		}
		name, isDir, skip, ferr := tarMemberFacts(hdr)
		if ferr != nil {
			return feed{}, ferr
		}
		if skip {
			continue
		}
		tr := f.tr
		return feed{
			name:     name,
			isDir:    isDir,
			declared: hdr.Size,
			open:     func() (io.ReadCloser, error) { return io.NopCloser(tr), nil },
		}, nil
	}
}

// scanZip is pass 1 for the zip face: the central-directory walk. charset is
// the encoding suggestion (zipname.Inspect) — it only selects HOW each name
// decodes; every gate below is byte-exact and suggestion-independent.
func (s *ExtractService) scanZip(ctx context.Context, zr *zip.Reader, destDir, charset string) ([]memberPlan, int64, error) {
	if len(zr.File) > s.cfg.MaxEntries {
		return nil, 0, errs.E(errs.CodePayloadTooLarge,
			"extract: the archive exceeds the entry count budget",
			"limitEntries", strconv.Itoa(s.cfg.MaxEntries), "entries", strconv.Itoa(len(zr.File)))
	}
	plan := make([]memberPlan, 0, len(zr.File))
	var total int64
	for _, f := range zr.File {
		if err := ctx.Err(); err != nil {
			return nil, 0, extractCanceledErr(err)
		}
		raw, derr := decodeZipEntryName(f, charset)
		if derr != nil {
			return nil, 0, derr
		}
		name, isDir, err := cleanMemberName(raw)
		if err != nil {
			return nil, 0, err
		}
		if mode := f.Mode(); !isDir && !mode.IsRegular() {
			return nil, 0, errs.E(errs.CodeUnsupported,
				"extract: the archive carries a non-regular member (symlink/special); symlinks are not materialized on this face",
				"entry", name, "reason", "NON_REGULAR")
		}
		if err := s.gateMemberShape(name, f.UncompressedSize64, &total, destDir); err != nil {
			return nil, 0, err
		}
		plan = append(plan, memberPlan{name: name, isDir: isDir, declared: int64(f.UncompressedSize64)})
	}
	return plan, total, nil
}

// scanTar is pass 1 for the tar faces: one bounded streaming scan of the
// whole (decompressed) archive, building the frozen member plan. tar has no
// central directory — the scan IS the directory read; its cost is pinned by
// scanByteBudget. Every refusal lands before any tree effect, exactly the
// zip scan's contract.
func (s *ExtractService) scanTar(ctx context.Context, h *FileHandle, size int64, gz bool, destDir string) ([]memberPlan, int64, error) {
	tr, err := openTarStream(h, size, gz, s.scanByteBudget())
	if err != nil {
		return nil, 0, err
	}
	var plan []memberPlan
	var total int64
	for {
		if cerr := ctx.Err(); cerr != nil {
			return nil, 0, extractCanceledErr(cerr)
		}
		hdr, err := tr.Next()
		switch {
		case errors.Is(err, io.EOF):
			return plan, total, nil
		case errors.Is(err, tar.ErrInsecurePath):
			// GODEBUG tarinsecurepath=0 leg: the stdlib refuses the name
			// before this face's cleaner sees it — project it onto the same
			// escape verdict, never onto a parse failure.
			return nil, 0, escape("stdlib refused a non-local member name: " + hdr.Name)
		case errors.Is(err, errScanOverrun):
			return nil, 0, errs.E(errs.CodePayloadTooLarge,
				"extract: the decompressed stream exceeds the scan budget",
				"limitBytes", fmt.Sprint(s.scanByteBudget()))
		case err != nil:
			return nil, 0, errs.E(errs.CodeSchemaInvalid,
				"extract: the source does not parse as a tar archive")
		}
		if hdr.Typeflag == tar.TypeXGlobalHeader {
			continue // PAX global defaults: metadata, not a member
		}
		// Count gate first (the zip face judges it before walking names:
		// the ceiling bounds the name-clean budget of the scan itself).
		if len(plan)+1 > s.cfg.MaxEntries {
			return nil, 0, errs.E(errs.CodePayloadTooLarge,
				"extract: the archive exceeds the entry count budget",
				"limitEntries", strconv.Itoa(s.cfg.MaxEntries), "entries", strconv.Itoa(len(plan)+1))
		}
		name, isDir, skip, ferr := tarMemberFacts(hdr)
		if ferr != nil {
			return nil, 0, ferr
		}
		if skip {
			continue
		}
		if err := s.gateMemberShape(name, uint64(hdr.Size), &total, destDir); err != nil {
			return nil, 0, err
		}
		plan = append(plan, memberPlan{name: name, isDir: isDir, declared: hdr.Size})
	}
}

// gateMemberShape applies the per-member budget and shape gates shared by
// both formats (declared size, running total, depth, joined landing shape).
// The count, name-cleaning and member-type gates are format-side: they
// answer from different evidence (central directory vs typeflag).
func (s *ExtractService) gateMemberShape(name string, declared uint64, total *int64, destDir string) error {
	if declared > uint64(s.cfg.MaxEntryBytes) {
		return errs.E(errs.CodePayloadTooLarge,
			"extract: a member exceeds the single-member size budget",
			"entry", name, "limitBytes", fmt.Sprint(s.cfg.MaxEntryBytes),
			"sizeBytes", fmt.Sprint(declared))
	}
	*total += int64(declared)
	if *total > s.cfg.MaxTotalBytes {
		return errs.E(errs.CodePayloadTooLarge,
			"extract: the declared expansion exceeds the total extraction budget",
			"limitBytes", fmt.Sprint(s.cfg.MaxTotalBytes), "sizeBytes", fmt.Sprint(*total))
	}
	if strings.Count(name, "/")+1 > s.cfg.MaxEntryDepth {
		return errs.E(errs.CodePayloadTooLarge,
			"extract: a member exceeds the path depth budget",
			"entry", name, "limitSegments", strconv.Itoa(s.cfg.MaxEntryDepth))
	}
	// The joined landing path must satisfy the write-face shape budget
	// (byte length / segment count) — a member that cannot legally land
	// in ANY directory refuses the whole archive here.
	if _, err := splitRelWrite(destDir + "/" + name); err != nil {
		return err
	}
	return nil
}

// tarMemberFacts derives one tar header's plan facts: the cleaned name, the
// directory bit (the typeflag is the tar authority — a trailing slash
// without TypeDir lands as a regular file), and whether the member is the
// archive-root directory ("./", the mainstream `tar czf x .` shape) that
// lands nothing (the destination exists) and is not counted. The member
// type gate lives here too: symlink/hardlink/special members are typed
// UNSUPPORTED whole-archive, the zip face's posture. The typeflag is the
// only honest axis for tar — a hardlink's FileInfo answers IsRegular
// (pinned 2026-10-13 against the go.mod toolchain).
func tarMemberFacts(hdr *tar.Header) (name string, isDir, skip bool, err error) {
	switch hdr.Typeflag {
	case tar.TypeReg, tar.TypeGNUSparse, tar.TypeDir:
		// Regular content (GNU sparse materializes as expanded regular
		// bytes on read; hdr.Size is the logical size) and directories.
	case tar.TypeSymlink:
		return "", false, false, errs.E(errs.CodeUnsupported,
			"extract: the archive carries a symlink member; symlinks are not materialized on this face",
			"entry", hdr.Name, "reason", "SYMLINK_MEMBER")
	case tar.TypeLink:
		return "", false, false, errs.E(errs.CodeUnsupported,
			"extract: the archive carries a hardlink member; hardlinks are not materialized on this face",
			"entry", hdr.Name, "reason", "HARDLINK_MEMBER")
	default:
		return "", false, false, errs.E(errs.CodeUnsupported,
			"extract: the archive carries a special member (device/fifo); special members are not materialized on this face",
			"entry", hdr.Name, "reason", "SPECIAL_MEMBER")
	}
	isDir = hdr.Typeflag == tar.TypeDir
	trimmed := hdr.Name
	for strings.HasPrefix(trimmed, "./") {
		trimmed = trimmed[2:]
	}
	trimmed = strings.TrimSuffix(trimmed, "/")
	if trimmed == "" {
		if isDir {
			// The archive root member ("./"): landing it is a no-op, it is
			// not a landable member and is not counted.
			return "", true, true, nil
		}
		return "", false, false, escape("member name is the path root")
	}
	name, _, err = cleanMemberName(hdr.Name)
	return name, isDir, false, err
}

// landMember stages one file member's bytes (bounded by its plan-declared
// size, fsynced before any claim) and publishes it at the destination
// through the anchored claim handshake. The returned code is the per-entry
// evidence vocabulary: "" on success, otherwise the typed code (and reason)
// for the failure row — a code is authoritative even when the error is nil
// (the lying-header refusals are budget verdicts, not I/O failures).
func (s *ExtractService) landMember(ctx context.Context, destRoot, staging *Root, uid string, seq int, dstRel string, declared int64, open func() (io.ReadCloser, error)) (string, string) {
	partBase := "e" + strconv.Itoa(seq) + ".bin"
	partRel := uid + "/" + partBase

	dir, err := staging.walkWrite([]string{uid})
	if err != nil {
		return CodeIOError, err.Error()
	}
	fd, _, err := staging.openLeaf(dir, partBase, unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, 0o600)
	dir.Close()
	if err != nil {
		// An occupied part name is an external object (the staging namespace
		// is SMB-writable): typed refusal, never write into it.
		return CodeTargetOccupied, err.Error()
	}
	part := os.NewFile(uintptr(fd), partRel)
	rc, err := open()
	if err != nil {
		_ = part.Close()
		return CodeIOError, "open member stream: " + err.Error()
	}
	// Bounded copy: one byte more than declared is a lying header — the
	// member is refused and the view tree stays untouched (the staging part
	// is swept with the extraction's staging directory). Per-block ctx
	// observation (naslo-upaog): a canceled/budget-expired pass stops inside
	// the copy, never past the deadline.
	limit := declared + 1
	n, cerr := copyMemberBounded(ctx, part, io.LimitReader(rc, limit))
	rcErr := rc.Close()
	serr := part.Sync()
	clErr := part.Close()
	switch {
	case n > declared:
		// Belt-and-braces: the stdlib zip reader refuses a declared<actual
		// member at first read (pinned 2026-10-07 against the go.mod
		// toolchain), and tar framing defines the member extent by the
		// header size — this branch only fires if a future stdlib streams
		// past the declared size.
		return string(errs.CodePayloadTooLarge), "member produced more bytes than its declared size"
	case cerr != nil:
		return CodeIOError, "read member stream: " + cerr.Error()
	case n < declared:
		return CodeIOError, "member is shorter than its declared size"
	case serr != nil:
		return CodeIOError, "fsync staged member: " + serr.Error()
	case clErr != nil:
		return CodeIOError, "close staged member: " + clErr.Error()
	case rcErr != nil:
		return CodeIOError, "close member stream: " + rcErr.Error()
	}
	// The staged member's NAME must be durable before the claim (upload
	// publish 同序): a lost staging name loses the member honestly (pre-effect,
	// resumable by re-running the extraction), a lost destination name would not.
	if err := staging.fsyncDirRel(uid); err != nil {
		return CodeIOError, "fsync staging directory: " + err.Error()
	}
	_, perr := destRoot.publishFrom(staging, partRel, dstRel, uid+"-"+strconv.Itoa(seq))
	switch {
	case perr == nil:
		return "", ""
	case errors.Is(perr, errTargetOccupied):
		return CodeTargetOccupied, "the destination name is occupied; extraction never overwrites"
	case publishApplied(perr):
		return CodeCommitUncertain, "the member landed but its durability/proof leg failed: " + perr.Error()
	default:
		return codeOf(perr), perr.Error()
	}
}

// copyMemberBounded 是 landMember 的逐块拷贝腿:每块观察 ctx(取消/预算
// 到点在块界停止,naslo-upaog),拷贝语义与 io.Copy 一致(返回累计字节;
// 取消折 context.Canceled 形态错误,由调用方按 IO_ERROR 入账——staged
// 部分字节随 staging 清扫,永不落地)。
func copyMemberBounded(ctx context.Context, dst io.Writer, src io.Reader) (int64, error) {
	buf := make([]byte, 256<<10)
	var total int64
	for {
		if err := ctx.Err(); err != nil {
			return total, err
		}
		n, rerr := src.Read(buf)
		if n > 0 {
			w, werr := dst.Write(buf[:n])
			total += int64(w)
			if werr != nil {
				return total, werr
			}
			if w != n {
				return total, io.ErrShortWrite
			}
		}
		if rerr == io.EOF {
			return total, nil
		}
		if rerr != nil {
			return total, rerr
		}
	}
}

// decodeZipEntryName applies the archive-wide encoding suggestion to one zip
// entry name, BEFORE the byte-exact cleaning — the suggestion layer only
// selects the decoding (utf-8 metadata/validation, or one legacy codec);
// it never cleans, normalizes or judges the name. An empty suggestion (low
// confidence) passes the raw bytes through verbatim: the extraction behaves
// exactly as it did before the detection layer existed.
func decodeZipEntryName(f *zip.File, charset string) (string, error) {
	if charset == "" {
		return f.Name, nil
	}
	name, err := zipname.DecodeName(f, charset)
	if err != nil {
		// Unreachable in pass 1 (the suggestion came from Inspect, which
		// validated every entry under it) — answered honestly as a typed
		// refusal, never swallowed.
		return "", errs.E(errs.CodeSchemaInvalid,
			"extract: an entry name does not decode under the detected archive encoding",
			"reason", "NAME_ENCODING", "entry", f.Name)
	}
	return name, nil
}

// cleanMemberName validates one archive member's name and answers the
// cleaned (slash-separated, trailing-slash-stripped) relative path plus
// whether the raw name carried a trailing slash (the zip face's directory
// convention; the tar face derives directories from the typeflag instead).
// Refusals are whole-archive: a name that cannot land inside the authorized
// destination scope refuses the extraction before any tree effect.
func cleanMemberName(name string) (string, bool, error) {
	if name == "" {
		return "", false, escape("empty member name")
	}
	if strings.IndexByte(name, 0) >= 0 {
		return "", false, escape("member name contains NUL")
	}
	// 前导 "./" 段是词法无操作(`tar czf x .` 的主流产物,join 语义上
	// 永不逃逸):剥除后按普通相对名清洗;内部 "." 段照旧逐字拒绝。
	for strings.HasPrefix(name, "./") {
		name = name[2:]
	}
	isDir := strings.HasSuffix(name, "/")
	name = strings.TrimSuffix(name, "/")
	if name == "" {
		// "/" named itself: the archive root is not a landable member.
		return "", false, escape("member name is the path root")
	}
	if strings.HasPrefix(name, "/") {
		return "", false, escape("absolute member name: " + name)
	}
	if driveLetterAbsolute(name) {
		return "", false, escape("drive-letter/UNC absolute member name: " + name)
	}
	segs := strings.Split(name, "/")
	for _, seg := range segs {
		switch seg {
		case "", ".", "..":
			return "", false, escape("member path escapes the destination scope (dot/empty segment): " + name)
		}
		if IsReservedSegment(seg) {
			return "", false, escape("member path enters a reserved namespace: " + name)
		}
		if len(seg) > maxSegmentBytes {
			return "", false, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("extract: member segment exceeds %d bytes: %s", maxSegmentBytes, name))
		}
	}
	return name, isDir, nil
}

// driveLetterAbsolute reports the cross-platform absolute forms (C:/..., x:\,
// \\server\share). On Linux these are ordinary (contained) names, but the
// extraction contract refuses them verbatim: an extraction that renders a
// Windows-absolute member as a local relative name is lying about the
// member's path, and the honest answer is a typed refusal.
func driveLetterAbsolute(name string) bool {
	if len(name) >= 3 && name[1] == ':' && (name[2] == '/' || name[2] == '\\') &&
		((name[0] >= 'A' && name[0] <= 'Z') || (name[0] >= 'a' && name[0] <= 'z')) {
		return true
	}
	if len(name) >= 2 && name[0] == '\\' && name[1] == '\\' {
		return true
	}
	return false
}

// escape is the uniform whole-archive escape refusal.
func escape(reason string) error {
	return errs.E(CodeArchiveEscape,
		"extract: archive member name would escape the authorized destination scope",
		"reason", reason)
}

// codeOf projects an arbitrary error onto the per-entry evidence vocabulary:
// typed errors carry their own code, anything else is IO_ERROR (never a
// swallowed, code-less failure row).
func codeOf(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		return string(e.Code)
	}
	return CodeIOError
}

// archiveFormat is the sniffed archive container family.
type archiveFormat uint8

const (
	fmtUnknown archiveFormat = iota
	fmtZip                   // zip local-header magic at offset 0
	fmtTarGz                 // gzip magic at offset 0, tar payload
	fmtTar                   // ustar magic at offset 257 (or all-zero lead-in)
)

// sniffArchiveFormat preads the pinned fd's first 512 bytes (pread: no
// offset state, no effect on the zip ReaderAt parse that may follow).
// Order: gzip (unambiguous), zip local/central/spanning magics, the tar
// magic at 257, then the all-zero lead-in of an empty tar. A plain tar
// whose first member is literally named "PK\x03\x04…" collides with the zip
// magic and answers the zip parse failure — pathological, typed
// SCHEMA_INVALID, documented here rather than layered fallback heuristics.
func sniffArchiveFormat(h *FileHandle) (archiveFormat, error) {
	var head [512]byte
	n, err := h.ReadAt(head[:], 0)
	if err != nil && err != io.EOF {
		return fmtUnknown, fmt.Errorf("extract: read archive head: %w", err)
	}
	b := head[:n]
	switch {
	case len(b) >= 2 && b[0] == 0x1f && b[1] == 0x8b:
		return fmtTarGz, nil
	case len(b) >= 4 && (string(b[:4]) == "PK\x03\x04" || string(b[:4]) == "PK\x05\x06" || string(b[:4]) == "PK\x07\x08"):
		return fmtZip, nil
	case len(b) >= 262 && string(b[257:262]) == "ustar":
		return fmtTar, nil
	}
	allZero := n > 0
	for _, c := range b {
		if c != 0 {
			allZero = false
			break
		}
	}
	if allZero {
		return fmtTar, nil // zero lead-in: the empty-tar shape
	}
	return fmtUnknown, errs.E(errs.CodeSchemaInvalid,
		"extract: the source is not a supported archive format (zip, tar.gz, tar)")
}

// errScanOverrun is the internal sentinel of the streaming-scan budget: the
// counting reader answers it once the stream has already yielded the scan
// budget's bytes.
var errScanOverrun = errors.New("files: the decompressed stream exceeded the extraction scan budget")

// countingReader bounds the bytes one streaming pass may pull from r.
type countingReader struct {
	r   io.Reader
	rem int64
}

func (c *countingReader) Read(p []byte) (int, error) {
	if c.rem <= 0 {
		return 0, errScanOverrun
	}
	if int64(len(p)) > c.rem {
		p = p[:c.rem]
	}
	n, err := c.r.Read(p)
	c.rem -= int64(n)
	return n, err
}

// scanByteBudget bounds the decompressed bytes one streaming pass may
// consume: the members' declared content is already gated by
// MaxTotalBytes, the entries term covers each member's non-content wire
// bytes (header block + padding + a PAX long-name record sized by this
// face's own segment/depth gates), and the tail slack covers the EOF
// blocks. Default configuration: an 8 GiB content ceiling plus a ~2 GiB
// framing ceiling — a gzip bomb's decompression work is pinned at ~10 GiB
// per scan instead of the 8 TiB a 1000:1 ratio over an 8 GiB source could
// demand. Small-cap configurations inherit the fixed entries×32 KiB term:
// the slack is the honest price of never false-refusing a legitimate
// PAX-heavy archive (documented trade, not a bug).
func (s *ExtractService) scanByteBudget() int64 {
	return s.cfg.MaxTotalBytes + int64(s.cfg.MaxEntries)*scanOverheadPerEntry + scanTailSlack
}

// openTarStream opens one fresh bounded tar stream over the pinned archive
// fd (pread-based; each pass opens its own — there is no decompressor state
// to reset, which is why tar costs two full decompressions across the two
// passes). The counting reader sits ABOVE the gzip reader: the budget
// bounds decompressed bytes, while the compressed side is already bounded
// by the archive source gate.
func openTarStream(h *FileHandle, size int64, gz bool, budget int64) (*tar.Reader, error) {
	var r io.Reader = io.NewSectionReader(handleReaderAt{h: h}, 0, size)
	if gz {
		zr, err := gzip.NewReader(r)
		if err != nil {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"extract: the source does not parse as a gzip stream")
		}
		r = zr
	}
	return tar.NewReader(&countingReader{r: r, rem: budget}), nil
}

// handleReaderAt adapts the opened, identity-anchored archive handle to the
// io.ReaderAt zip.NewReader needs. Reads are preads on the pinned fd — the
// parsed archive IS the opened object, never a re-resolved path.
type handleReaderAt struct{ h *FileHandle }

func (a handleReaderAt) ReadAt(p []byte, off int64) (int, error) { return a.h.ReadAt(p, off) }
