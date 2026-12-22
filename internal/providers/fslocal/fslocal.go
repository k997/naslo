// fslocal Provider(naslo-v3u):"已有目录/本地文件系统"这类 Storage
// Space 后端的实现(architecture.md §5.1"已有目录、ext4/XFS 等:直接
// 导入文件树")。职责边界(§2:Provider 解决"该功能在这个后端如何
// 实现"):
//
//   - Discover:发现候选,只读呈现,永不授权(§4.1:发现是只读建议,
//     不写台账、不建空间、不授予任何管理权;方法签名不触 DB,读路径
//     在结构上就零落盘);
//   - Import:导入 = 与新建平等的产品层路径——选择候选后,按
//     "登记意图(落库)→ Prepare 盘点(事务外)→ Judge 落终态(单一
//     写事务)"执行。导入不移动、不重挂载、不重格式化数据:落库的
//     只是产品引用(storage_spaces + import_records),宿主目录与其中
//     全部字节原样保留(验收测试逐字节+inode 钉死);
//   - 两段 Prepare/Judge 的相分离(NX-0439,docs/lessons/
//     persistence.md §2):文件树遍历(Host I/O)在 Prepare 完成,
//     产出 storage.ImportSnapshot 数据 DTO;写事务只消费快照落行,
//     绝不在事务内遍历文件系统——34,941 项 ≈3.3s 的旧仓事故形态在
//     这里被类型上排除(Prepare 不接收事务句柄,Judge 不接收路径)。
//
// 盘点忠实搬运旧仓 cmd/nasd(已退役,naslo-mht4)/import_inventory_scan.go 的机制并按 naslo
// 词汇重命名:预算上限(fail closed,超限=不完整不是部分通过)、符号
// 链接永不跟随(WalkDir lstats;§5 读路径安全 IO-015)、逐条目 ctx 可
// 中断(取消的扫描答"不完整",扫描不能证明范围)、属主数字 ID 清单
// 升序去重。身份锚定(§3.2):目录的稳定后端身份是 (st_dev, st_ino)
// inode 对——路径只是访问位置,同路径不证明同对象,同 inode 必是同一
// 目录;重复导入挡在 domain/storage 的 import_records UNIQUE 路径键
// 与身份键上(typed IMPORT_BLOCKED)。
package fslocal

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"syscall"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// ProviderName 是登记在导入记录上的 Provider 实例身份(§3.2 后端绑定
// 词汇;与 domain/storage 的 Provider 字符串同一拼写)。
const ProviderName = "fslocal"

// DefaultMaxEntries 是单次盘点的条目预算:超限即答 INCOMPLETE(fail
// closed——扫描不完整证明不了范围,绝不在控制面事务里走无界宿主树;
// 旧仓 importInventoryMaxEntries 的具名暂定默认值)。
const DefaultMaxEntries = 65536

// DefaultObserveEvery 是盘点注入点(OnWalk)的默认触发节奏:每遍历
// 这么多条目回调一次。它是为"可计时/可计数地钉住扫描发生在事务外"
// 准备的测试注入缝;生产默认无回调。
const DefaultObserveEvery = 100

// Provider 是本地文件系统 Provider。DB 是控制面(装配层注入
// *sqlite.DB,满足 storage.ControlDB);MaxEntries/ObserveEvery 为 0
// 时取默认。OnWalk 是扫描阶段的注入点:每 ObserveEvery 条目以
// done=false 回调,遍历正常结束时以最终条目数 + done=true 回调一次
// (nil=无注入;回调只用于观察,不参与判定)。
type Provider struct {
	DB           storage.ControlDB
	MaxEntries   int
	ObserveEvery int
	OnWalk       func(entriesSoFar int, done bool)
}

// New 装配一个 Provider;db 是控制面句柄(nil 的 Provider 只允许
// Discover——Import 在打开意图前以 typed INTERNAL 拒绝)。
func New(db storage.ControlDB) *Provider {
	return &Provider{DB: db}
}

// Candidate 是一条发现候选:已存在目录的只读投影(发现候选台账的
// 负空间——呈现它不产生任何授权,§4.1 发现≠导入≠管理≠销毁)。
type Candidate struct {
	Path   string // 绝对、Clean 后的访问位置
	Name   string // basename(展示用;展示名与产品名无关)
	Device string // st_dev 的 major:minor(父拓扑身份)
	Inode  uint64 // st_ino(目录 inode 身份)
	UID    int    // 属主数字 ID(观察事实,授权属产品层)
	GID    int
	Mode   os.FileMode
}

// Discover 只读发现一个已有目录:解析路径、lstat(符号链接不跟随)、
// 投影为 Candidate。零 DB 访问(结构上不触 p.DB),零写入,零授权
// ——"发现候选只读投影永不授权"在方法签名上成立。
// 拒绝形状:非绝对路径/空 → SCHEMA_INVALID;不存在 → NOT_FOUND;
// 存在但不是目录(含符号链接)→ SCHEMA_INVALID reason NOT_A_DIRECTORY
// (与旧仓 mounttarget 探针"非目录拒绝"同词汇)。
func (p *Provider) Discover(ctx context.Context, path string) (Candidate, error) {
	if err := ctx.Err(); err != nil {
		return Candidate{}, err
	}
	cleaned, mode, st, err := statDirectory(path)
	if err != nil {
		return Candidate{}, err
	}
	return Candidate{
		Path:   cleaned,
		Name:   filepath.Base(cleaned),
		Device: deviceString(st.Dev),
		Inode:  st.Ino,
		UID:    int(st.Uid),
		GID:    int(st.Gid),
		Mode:   mode.Type(), // info.Mode() 的 Go 位型(st_mode 是 POSIX 位型,不可直接转型)
	}, nil
}

// Prepare 是导入两段式的第一段(扫描腿,旧仓 PrepareImportInventories
// 的对应物):在写事务外遍历目录,盘点规模、属主数字 ID 清单与 inode
// 身份,产出 ImportSnapshot。它不接收任何事务句柄——Host I/O 在类型
// 上就进不了写事务(NX-0439 相分离的结构化钉法)。
//
// fail-closed 语义(与旧仓 walkInventoryIDs 一致):任何遍历错误(不可
// 读子树、不可解码 stat)、预算超限、ctx 取消,答案都是 Complete=false
// ——部分扫描永远不是通过;Judge 会拒绝不完整快照(OBSERVATION_STALE,
// 刷新重扫后重试)。返回的 error 是遍历失败的原因(取消时是 ctx.Err);
// Complete=true 只在遍历完整结束时成立。完整结束还包括盘点后身份复验
// (naslo-mv9r):walk 结束后重 lstat 入口,inode 对与快照不一致 →
// typed VERSION_CONFLICT(DIRECTORY_INCARNATION_CHANGED)——walk 中被
// 整体换身的目录产不出可落账的快照。
func (p *Provider) Prepare(ctx context.Context, dirPath string) (storage.ImportSnapshot, error) {
	if err := ctx.Err(); err != nil {
		return storage.ImportSnapshot{}, err
	}
	cleaned, _, st, err := statDirectory(dirPath)
	if err != nil {
		return storage.ImportSnapshot{}, err
	}
	snap := storage.ImportSnapshot{
		Path:   cleaned,
		Device: deviceString(st.Dev),
		Inode:  st.Ino,
	}
	budget := p.maxEntries()
	overBudget := false
	var entries int64
	var totalBytes int64
	uidSet := map[int]bool{}
	gidSet := map[int]bool{}
	every := p.observeEvery()
	walkErr := filepath.WalkDir(cleaned, func(itemPath string, d fs.DirEntry, err error) error {
		if ctx.Err() != nil {
			return ctx.Err() // 取消:停止遍历,盘点不完整
		}
		if err != nil {
			return err // 不可读子树:扫描不完整,不产部分通过
		}
		if budget <= 0 {
			overBudget = true
			return fs.SkipAll // 预算是天花板不是目标
		}
		budget--
		info, err := d.Info()
		if err != nil {
			return err
		}
		st, ok := info.Sys().(*syscall.Stat_t)
		if !ok {
			return fmt.Errorf("fslocal: inventory walk: unsupported stat result at %s", itemPath)
		}
		entries++
		uidSet[int(st.Uid)] = true
		gidSet[int(st.Gid)] = true
		if d.Type().IsRegular() {
			totalBytes += st.Size
		}
		if p.OnWalk != nil && entries%int64(every) == 0 {
			p.OnWalk(int(entries), false)
		}
		return nil
	})
	snap.EntryCount = entries
	snap.TotalBytes = totalBytes
	snap.UIDs = sortedKeys(uidSet)
	snap.GIDs = sortedKeys(gidSet)
	switch {
	case walkErr == nil && !overBudget:
		// 盘点后身份复验(naslo-mv9r):walk 进行中目录被整体 rename 顶替
		// (同路径换 inode)时路径解析跨世代——条目可能混两代,walk 还能
		// "完整"走完,但快照锚定的是 walk 开始时的身份,落账即陈旧。
		// walk 正常结束后再 lstat 入口,与快照身份对不一致即 typed 拒绝
		// (与 Import 的准入→盘点核验同形);JudgeImport 在写事务内只消费
		// 快照身份(零宿主 I/O),复验必须在产快照的这一腿完成。
		if _, _, stEnd, err := statDirectory(cleaned); err != nil {
			return snap, err
		} else if snap.Device != deviceString(stEnd.Dev) || snap.Inode != stEnd.Ino {
			return snap, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("directory %s changed identity during inventory (%s:%d -> %s:%d)",
					cleaned, snap.Device, snap.Inode, deviceString(stEnd.Dev), stEnd.Ino),
				"reason", "DIRECTORY_INCARNATION_CHANGED")
		}
		snap.Complete = true
		if p.OnWalk != nil {
			p.OnWalk(int(entries), true) // 扫描腿结束(计时锚点)
		}
		return snap, nil
	case walkErr == nil && overBudget:
		// 预算超限:规模事实如实保留,完整性诚实为 false,不是错误。
		return snap, nil
	case walkErr != nil && errors.Is(walkErr, fs.SkipAll):
		return snap, nil
	case walkErr != nil && ctx.Err() != nil:
		return snap, fmt.Errorf("fslocal: inventory walk cancelled: %w", ctx.Err())
	default:
		return snap, fmt.Errorf("fslocal: inventory walk: %w", walkErr)
	}
}

// Import 是导入的产品层路径(与新建平等,architecture.md §4.1):
//  1. OpenImportIntent——意图先行,登记行落库(纯 SQL,零宿主 I/O);
//  2. Prepare——遍历盘点在写事务外进行,产出快照;
//  3. JudgeImport——单一写事务内消费快照,落 storage_spaces +
//     import_records 并把意图 CAS 到 SETTLED。
//
// 任何一步失败都不留悬挂的假终态:Prepare 不完整/Judge 被拒时,Provider
// 尽力(Abandon)履行意图的清理义务,路径释放给下一次导入;Abandon 也
// 失败(如进程被杀)则意图留在 OPEN——诚实的 orphan 记录,带清理义务,
// 挡下同路径后续导入直至显式清理(绝不静默顶掉在途记录)。
//
// 拒绝形状(typed):Provider 未装配控制面 → INTERNAL;目录不存在 →
// NOT_FOUND;非目录 → SCHEMA_INVALID;路径重复/身份重复 →
// IMPORT_BLOCKED;盘点不完整 → OBSERVATION_STALE;空间名冲突 →
// ALREADY_EXISTS。导入全程不写宿主:不移动、不重挂载、不重格式化
// (验收测试:导入前后逐字节、inode、mtime、目录计数全部不变)。
func (p *Provider) Import(ctx context.Context, name, dirPath string) (storage.ImportRecord, storage.Space, error) {
	if p == nil || p.DB == nil {
		return storage.ImportRecord{}, storage.Space{},
			errs.E(errs.CodeInternal, "fslocal: provider is not assembled with a control database")
	}
	cleaned, _, st, err := statDirectory(dirPath)
	if err != nil {
		return storage.ImportRecord{}, storage.Space{}, err
	}
	intent, err := storage.OpenImportIntent(ctx, p.DB, ProviderName, cleaned)
	if err != nil {
		return storage.ImportRecord{}, storage.Space{}, err
	}
	snap, err := p.Prepare(ctx, cleaned)
	if err != nil {
		p.abandonIntent(ctx, intent.UID)
		return storage.ImportRecord{}, storage.Space{}, err
	}
	if !snap.Complete {
		p.abandonIntent(ctx, intent.UID)
		return storage.ImportRecord{}, storage.Space{},
			errs.E(errs.CodeObservationStale,
				fmt.Sprintf("import inventory scan did not complete for %s", cleaned),
				"reason", storage.ReasonInventoryIncomplete,
				"path", cleaned,
				"entries_scanned", strconv.FormatInt(snap.EntryCount, 10))
	}
	// 身份锚定核验:意图登记与盘点之间目录被替换(旧 inode 消失/换
	// 挂载)时快照与 statDirectory 的入口身份必须一致,不一致即拒绝
	// ——路径相同不证明同一对象(§3.2)。盘点进行中→结束的窗口由
	// Prepare 的盘点后复验覆盖(naslo-mv9r,同 typed 词汇)。
	if snap.Device != deviceString(st.Dev) || snap.Inode != st.Ino {
		p.abandonIntent(ctx, intent.UID)
		return storage.ImportRecord{}, storage.Space{},
			errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("directory %s changed identity between admission and inventory (%s:%d -> %s:%d)",
					cleaned, deviceString(st.Dev), st.Ino, snap.Device, snap.Inode),
				"reason", "DIRECTORY_INCARNATION_CHANGED")
	}
	record, space, err := storage.JudgeImport(ctx, p.DB, intent.UID, name, snap)
	if err != nil {
		p.abandonIntent(ctx, intent.UID)
		return storage.ImportRecord{}, storage.Space{}, err
	}
	return record, space, nil
}

// abandonIntent 履行失败导入的清理义务:OPEN → ABANDONED。尽力语义
// ——放弃调用自身失败(并发结算、DB 不可用)时意图留在 OPEN,成为
// 可见的 orphan 记录继续占用路径,由后续清理处置;绝不静默消失。
// 用 WithoutCancel:调用方取消(如关机)也要把已失败意图的台账结清。
func (p *Provider) abandonIntent(ctx context.Context, intentUID string) {
	if p == nil || p.DB == nil {
		return
	}
	_, _ = storage.AbandonImportIntent(context.WithoutCancel(ctx), p.DB, intentUID)
}

// statDirectory 校验并 lstat 一个已有目录:绝对 + Clean 路径形态,
// lstat(符号链接不跟随——指向目录的符号链接不是目录,旧仓 IO-015
// 不跟随越界的导入侧形态),必须是目录。返回 (cleaned, info.Mode(),
// stat, error):mode 用 FileInfo.Mode() 的 Go 位型(POSIX st_mode 的
// 位布局与 os.FileMode 不同,不可直接转型)。
func statDirectory(path string) (string, fs.FileMode, syscall.Stat_t, error) {
	cleaned, err := normalizePath(path)
	if err != nil {
		return "", 0, syscall.Stat_t{}, err
	}
	info, err := os.Lstat(cleaned)
	if errors.Is(err, fs.ErrNotExist) {
		return "", 0, syscall.Stat_t{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("directory %s does not exist", cleaned), "path", cleaned)
	}
	if err != nil {
		return "", 0, syscall.Stat_t{}, fmt.Errorf("fslocal: stat %s: %w", cleaned, err)
	}
	if !info.IsDir() {
		return "", 0, syscall.Stat_t{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("import target %s is not a directory (symlinks are not followed)", cleaned),
			"reason", "NOT_A_DIRECTORY", "path", cleaned)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", 0, syscall.Stat_t{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("fslocal: unsupported stat result for %s", cleaned), "path", cleaned)
	}
	return cleaned, info.Mode(), *st, nil
}

// normalizePath 冻结路径形态:非空、绝对、Clean(与 domain 的登记键
// 同一规范化,两侧收敛到同一字符串)。
func normalizePath(path string) (string, error) {
	trimmed := filepath.Clean(path)
	if path == "" || trimmed == "." || !filepath.IsAbs(trimmed) {
		return "", errs.E(errs.CodeSchemaInvalid,
			"fslocal import requires a non-empty absolute directory path",
			"field", "path", "path", path)
	}
	return trimmed, nil
}

// deviceString 解码 st_dev 为 major:minor(Linux 内核 makedev 编码;
// 与 devicesweep/hw 观察的 "8:1" 形态拼写一致)。
func deviceString(dev uint64) string {
	major := (dev >> 8 & 0xfff) | (dev >> 32 & 0xfffffff0)
	minor := (dev & 0xff) | (dev >> 12 & 0xfff00)
	return strconv.FormatUint(major, 10) + ":" + strconv.FormatUint(minor, 10)
}

// sortedKeys 返回集合键的升序切片(确定性陈述形态,旧仓 sortedKeys
// 同形;落库的属主清单依赖稳定顺序)。
func sortedKeys(m map[int]bool) []int {
	out := make([]int, 0, len(m))
	for k := range m {
		out = append(out, k)
	}
	sort.Ints(out)
	return out
}

func (p *Provider) maxEntries() int {
	if p == nil || p.MaxEntries <= 0 {
		return DefaultMaxEntries
	}
	return p.MaxEntries
}

func (p *Provider) observeEvery() int {
	if p == nil || p.ObserveEvery <= 0 {
		return DefaultObserveEvery
	}
	return p.ObserveEvery
}
