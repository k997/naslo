package contentcore

// quota_wiring.go — 写面配额闸的内容面装配(naslo-ujzr 从 cmd/nasd(已退役,naslo-mht4)/
// storage_wiring.go 与 storage_quota_reserve.go 裁剪:filesQuotaGate/
// syncQuotaGate/restoreQuotaGate/quotaReservations 逐字保留,纪律说明随码;
// 管理面的 newStorageSpacesSurface 创建链不随 Core 复制,闸的安装在此成
// 立独立函数)。Core-only 部署没有配额登记面(storage quotas API 缺席),
// 空台账 = 不限制——闸是 vacuous 直通,语义不变,不是缺席。
//
// 昂贵计算不进写事务(NX-0439)纪律在此的兑现:du 走树在域面
// (storage.ObserveFolderUsage)的观察事务外,本适配只装载/判定/记账。

import (
	"context"
	"fmt"
	"log"
	"math"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"time"

	"naslo/internal/assembly"
	"naslo/internal/domain/files"
	"naslo/internal/domain/protection"
	"naslo/internal/domain/storage"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// quotaFreshnessBudget 是写面配额闸(filesQuotaGate)的证据新鲜度预算
// (naslo-6d0 范围 3;naslo-4dt 在 quotaUsageScanInterval 注释钉下的耦合
// 契约兑现):必须 > du walker 节律(quotaUsageScanInterval,5m)+ 最长
// 单 scope 走树时长——预算小于节律会把预算内的写入全部钎死在
// OBSERVATION_STALE(fail-closed 诚实但不可用)。走树时长无法静态钉死
// (部署树规模裁决),本值按 NAS 尺度目录树(全盘量级 du)留 15 分钟走
// 树余量;部署树超出该规模时按本契约上调,不改域语义。
const quotaFreshnessBudget = quotaUsageScanInterval + 15*time.Minute

// filesQuotaGate 实现 files.QuotaGate(naslo-6d0 闸装载,archtest 规则
// (a) 的装配闭合:files 写面只声明 QuotaWrite 消费侧端口,归因、claims
// 装载、纯判定、写后观察在本适配器闭合 over storage 域配额面)。
//
// scope 归因(naslo-1sij 多层合取口径):目标宿主绝对路径对已登记目录
// 事实做边界感知归因,命中「路径落在其下」的全部 Active 目录(含嵌套
// 空间拓扑下的祖先/中间层,最深命中在首)。写面合取与观察面 du 的跨嵌
// 套挂载计数同一批目录层(§5.1「一次经 NAS 的写入须同时通过所有已登记
// 适用层」),不再取最长前缀单胜者;归因未命中 = 目标不在任何目录 scope
// 之内,无适用登记层,直通。绑定行读失败上抛(fail-closed:证据通道失灵
// 不是"无限额")。
//
// 预留(naslo-vgqt):本适配器同时实现 files.QuotaReservationGate——受
// 理判定通过即把声明量入账(rs 引擎),后续判定以「台账 + 全部在途声明
// 量」裁决,N 路并发受理合计不越限。写后腿(RecordWriteUsage)在归因完
// 成即按 Holder 归还预留,预留绝不滞留(naslo-j00j)。
type filesQuotaGate struct {
	db *sqlite.DB
	// rs 是声明量预留引擎;nil = 未启用(测试直构形状):判定退回纯
	// 判定,预留/归还是空操作。
	rs *quotaReservations
	// wake 是 walker 循环的唤醒缝(naslo-j00j):写后不在请求路径内 await
	// 全树 du,仅非阻塞唤醒 quotaUsageLoop 尽快对目标 scope 落观察;nil =
	// 未接线(测试直构形状),台账按周期节律收敛。
	wake func(folderUID string)
	// loadFolderRoots 是归因世界装载缝(naslo-336j):缺省 nil = 单条
	// JOIN 读(ListSharingFolderHostRoots);测试注入计数替身钉「单次请
	// 求一次世界装载」的调用次数契约。
	loadFolderRoots func(ctx context.Context) ([]folderRootRow, error)
}

// folderRootRow 是归因世界的一行:Active 目录 × 其空间绑定的挂载根路径
// (root_path 空 = 空间无绑定行或绑定无路径,未命中事实由消费方跳过)。
type folderRootRow struct {
	FolderID   string
	FolderPath string
	RootPath   string
}

// loadFolderRootsFromDB 是归因世界的缺省装载:单条 JOIN 读(shared_folders
// × space_bindings,naslo-336j;修前形状 = ListFolders 全表 + 逐 folder
// GetBinding 的 N+1 读,每笔经 NAS 的写入都随 folder 数线性放大)。
func loadFolderRootsFromDB(ctx context.Context, db *sqlite.DB) ([]folderRootRow, error) {
	var rows []opdb.ListSharingFolderHostRootsRow
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		rows, err = opdb.New(sqlite.ReadOnly{Querier: q}).ListSharingFolderHostRoots(ctx)
		return err
	})
	if err != nil {
		return nil, fmt.Errorf("contentd: quota gate folder attribution: %w", err)
	}
	out := make([]folderRootRow, len(rows))
	for i, r := range rows {
		out[i] = folderRootRow{FolderID: r.FolderID, FolderPath: r.FolderPath, RootPath: r.RootPath}
	}
	return out, nil
}

// loadWriteClaims 是判定输入装载的单一形状(归因 → 逐层 du 增长分类 →
// claims 装载):EvaluateWrite 与 ReserveWrite 同一事实源,零复制。归因
// 未命中 = 无适用登记层,claims 空(直通/不入账)。
func (g filesQuotaGate) loadWriteClaims(ctx context.Context, w files.QuotaWrite) (growth, zero []storage.QuotaClaim, err error) {
	// 单次请求一次世界装载(naslo-336j):移动类 src+dest 两次归因共享同
	// 一份归因世界。
	world, err := g.loadAttributionWorld(ctx)
	if err != nil {
		return nil, nil, err
	}
	destHits := world.hitsUnder(w.DestAbs)
	if len(destHits) == 0 {
		return nil, nil, nil // 归因未命中:无适用登记层(未登记层不施加限制)
	}
	hostByUID := make(map[string]string, len(destHits))
	uids := make([]string, len(destHits))
	for i, hit := range destHits {
		uids[i] = hit.uid
		hostByUID[hit.uid] = hit.hostDir
	}
	claims, err := storage.WriteFaceClaims(ctx, g.db, uids, w.Principal)
	if err != nil {
		return nil, nil, err
	}
	// 逐层 du 增长分类(naslo-1sij,与观察面跨嵌套挂载计数同一口径)。
	srcDeepest := ""
	attributed := false
	if w.SrcAbs != "" {
		srcHits := world.hitsUnder(w.SrcAbs)
		if len(srcHits) > 0 {
			srcDeepest, attributed = srcHits[0].uid, true
		}
	}
	// USER 层零增长分类的空间粒度证据(naslo-zditj):USER 限额行按
	// (user, space) 登记(quota.go),同空间内 move 对该台账是零增长;
	// 零增长判定不得借用 SHARED_FOLDER 层的最深 folder 归因——同空间两
	// 个不同 folder scope 之间的 move 会被误分类为增长,全额记入 USER
	// 台账且无收敛腿,永久虚增。src 有归因且存在非 folder 层 claim(USER
	// 层)时,装载 src 最深归因目录的 scope 空间一次,与 claim.ScopeUID
	// (= dest 最深归因空间,WriteFaceClaims 派生)比较;读失败上抛
	// (fail-closed,与归因世界装载同纪律:证据通道失灵不是"无限制")。
	// SHARED_FOLDER 层判定语义不变:不同 folder 之间的 move 对 folder 层
	// 是真实增长。
	srcScope := ""
	needsSrcScope := false
	for _, claim := range claims {
		if _, isFolder := hostByUID[claim.Limit.SubjectUID]; !isFolder {
			needsSrcScope = true
			break
		}
	}
	if srcDeepest != "" && needsSrcScope {
		if srcScope, err = storage.FolderScope(ctx, g.db, srcDeepest); err != nil {
			return nil, nil, err
		}
	}
	growth, zero = []storage.QuotaClaim{}, []storage.QuotaClaim{}
	for _, claim := range claims {
		host, isFolder := hostByUID[claim.Limit.SubjectUID]
		switch {
		case isFolder && attributed && assembly.UnderRoot(host, w.SrcAbs) && assembly.UnderRoot(host, w.DestAbs):
			zero = append(zero, claim)
		case isFolder:
			growth = append(growth, claim)
		case srcDeepest != "" && srcDeepest == destHits[0].uid:
			zero = append(zero, claim)
		case srcScope != "" && srcScope == claim.Limit.ScopeUID:
			zero = append(zero, claim)
		default:
			growth = append(growth, claim)
		}
	}
	return growth, zero, nil
}

func (g filesQuotaGate) EvaluateWrite(ctx context.Context, w files.QuotaWrite) error {
	growth, zero, err := g.loadWriteClaims(ctx, w)
	if err != nil {
		return err
	}
	now := time.Now()
	// zero 批先判(不占任何在途量),growth 批后判:合取语义与单批
	// EvaluateWrite 全同——任一适用层超限/证据失效即 typed 拒。
	if err := storage.EvaluateWrite(now, quotaFreshnessBudget, 0, zero...); err != nil {
		return err
	}
	return storage.EvaluateWrite(now, quotaFreshnessBudget, w.RequestedBytes, growth...)
}

// ReserveWrite 实现 files.QuotaReservationGate(naslo-vgqt):判定语义与
// EvaluateWrite 全同,通过即按 Holder 入账(rs 引擎;Holder 空 = 纯判定
// 的调用方,不入账);未启用引擎时退回纯判定。
func (g filesQuotaGate) ReserveWrite(ctx context.Context, w files.QuotaWrite) error {
	growth, zero, err := g.loadWriteClaims(ctx, w)
	if err != nil {
		return err
	}
	if len(growth) == 0 && len(zero) == 0 {
		return nil
	}
	now := time.Now()
	if g.rs == nil || w.Holder == "" {
		if err := storage.EvaluateWrite(now, quotaFreshnessBudget, 0, zero...); err != nil {
			return err
		}
		return storage.EvaluateWrite(now, quotaFreshnessBudget, w.RequestedBytes, growth...)
	}
	// zero 批以 requested=0 再判定(只判不占,rs 引擎语义),growth 批
	// 原子「垫在途 → 判 → 入账」。
	if err := g.rs.reserve(w.Holder, zero, 0, now, quotaFreshnessBudget); err != nil {
		return err
	}
	return g.rs.reserve(w.Holder, growth, w.RequestedBytes, now, quotaFreshnessBudget)
}

// ReleaseWrite 实现 files.QuotaReservationGate:按 Holder 整笔归还,
// 缺席键幂等(重启后恢复腿/Sweep 的归还都是空操作)。
func (g filesQuotaGate) ReleaseWrite(w files.QuotaWrite) {
	if g.rs == nil {
		return
	}
	g.rs.release(w.Holder)
}

// RecordWriteUsage 实现写后观察缝(naslo-j00j 裁决:全树 du 观察移出请求
// 路径):归因(索引读)→ USER 层写面台账记账(naslo-ii0m,DB 单写)→
// 预留结算,然后非阻塞唤醒 walker 循环。结局由 walker 腿逐条留痕,绝不
// 静默;按端口契约不返回错误,绝不翻转已落地写入的结局。
func (g filesQuotaGate) RecordWriteUsage(ctx context.Context, w files.QuotaWrite) {
	settle := func() {
		if g.rs != nil {
			g.rs.release(w.Holder)
		}
	}
	world, err := g.loadAttributionWorld(ctx)
	if err != nil {
		log.Printf("contentd quota usage: post-write attribution failed: %v", err)
		g.bookUserLedger(ctx, w, "", nil, settle)
		return
	}
	destHits := world.hitsUnder(w.DestAbs)
	if len(destHits) == 0 {
		// 归因未命中:受理时同样无 claims 可载,无 USER 台账可记。
		settle()
		return
	}
	uids := make([]string, len(destHits))
	for i, hit := range destHits {
		uids[i] = hit.uid
	}
	if claims, err := storage.WriteFaceClaims(ctx, g.db, uids, ""); err != nil {
		if !errs.Is(err, errs.CodeNotFound) {
			log.Printf("contentd quota usage: post-write claims load failed: %v", err)
		}
	} else if g.wake != nil {
		for _, claim := range claims {
			g.wake(claim.Limit.SubjectUID)
		}
	}
	if w.Principal != "" && w.RequestedBytes > 0 {
		g.bookUserLedger(ctx, w, destHits[0].uid, destHits, settle)
		return
	}
	settle()
}

// BookWriteFaceUsage 实现 files.QuotaLedgerGate(naslo-ii0m 的 batch 结算
// 记账腿):batch 链没有写后 du 观察,USER 台账没有收敛腿——落地一笔记
// 一笔。
func (g filesQuotaGate) BookWriteFaceUsage(ctx context.Context, w files.QuotaWrite) {
	if w.Principal == "" || w.RequestedBytes <= 0 {
		return
	}
	world, err := g.loadAttributionWorld(ctx)
	if err != nil {
		log.Printf("contentd quota ledger: attribution failed: %v", err)
		return
	}
	destHits := world.hitsUnder(w.DestAbs)
	if w.SrcAbs != "" {
		srcHits := world.hitsUnder(w.SrcAbs)
		if len(srcHits) > 0 && len(destHits) > 0 {
			if srcHits[0].uid == destHits[0].uid {
				return // 同目录移动:du 零增长,零记账
			}
			// 同空间跨目录 move 的零记账判定(naslo-zditj):USER 台账按
			// (user, space) 归因(naslo-ii0m),src 与 dest 归因到同一空
			// 间时该笔对该台账是零增长——零增长判定不借用最深 folder 归因
			// (同空间两个不同 folder scope 之间的 move 曾被全额误记 USER
			// 台账,无收敛腿,永久虚增)。scope 读失败按本腿既有缺席语义
			// 留痕不记账(与归因世界装载失败同款;记账是台账校准,不是写
			// 的一部分)。SHARED_FOLDER 层不在本腿记账,其 du 观察由
			// walker 收敛,不同 folder 之间的真实增长照常落账。
			srcScope, err := storage.FolderScope(ctx, g.db, srcHits[0].uid)
			if err != nil {
				log.Printf("contentd quota ledger: src scope attribution of %s failed: %v", w.SrcAbs, err)
				return
			}
			destScope, err := storage.FolderScope(ctx, g.db, destHits[0].uid)
			if err != nil {
				log.Printf("contentd quota ledger: dest scope attribution of %s failed: %v", w.DestAbs, err)
				return
			}
			if srcScope == destScope {
				return // 同空间移动:USER 台账零增长,零记账
			}
		}
	}
	g.bookUserLedger(ctx, w, "", destHits, func() {})
}

// bookUserLedger 是 USER 层台账记账的单一形状(nasd 同款,Core 保留)。
func (g filesQuotaGate) bookUserLedger(ctx context.Context, w files.QuotaWrite, folderUID string, destHits []folderHit, after func()) {
	if w.Principal == "" || w.RequestedBytes <= 0 {
		after()
		return
	}
	if folderUID == "" {
		if len(destHits) == 0 {
			after()
			return
		}
		folderUID = destHits[0].uid
	}
	scope, err := storage.FolderScope(ctx, g.db, folderUID)
	if err != nil {
		log.Printf("contentd quota ledger: post-write attribution of %s failed: %v", w.DestAbs, err)
		after()
		return
	}
	if err := storage.BookUserWriteFaceUsage(ctx, g.db, w.Principal, scope, w.RequestedBytes, time.Now()); err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			// 限额在写入期间被移除:台账跟着限额走,该笔不记账。
			log.Printf("contentd quota ledger: user limit for %s on %s is gone; write not booked", w.Principal, scope)
		} else {
			log.Printf("contentd quota ledger: booking %d bytes for %s on %s failed: %v",
				w.RequestedBytes, w.Principal, scope, err)
		}
		after()
		return
	}
	log.Printf("contentd quota ledger: booked %d bytes for %s on %s", w.RequestedBytes, w.Principal, scope)
	after()
}

// folderHit 是一次归因命中:Active 目录行 id 与其宿主真实位置。
type folderHit struct {
	uid     string
	hostDir string
}

// attributionWorld 是一次归因世界装载后的全部可归因目录位置(naslo-
// 336j):Active 目录 × 空间绑定挂载根的可解析宿主位置,按命中全序排好
// (宿主位置深者在前)。§5.1 合取口径(naslo-1sij):一次经 NAS 的写入须
// 同时通过「路径落在其下」的全部已登记目录层。请求内的多次归因共享一次
// 装载。
type attributionWorld []folderHit

// loadAttributionWorld 装载归因世界:装载缝(loadFolderRoots,缺省单条
// JOIN 读)→ 跳过无绑定/无路径的未命中事实 → 按命中全序排序。装载失败
// 上抛(fail-closed:证据通道失灵不是"无限额")。
func (g filesQuotaGate) loadAttributionWorld(ctx context.Context) (attributionWorld, error) {
	loader := g.loadFolderRoots
	if loader == nil {
		loader = func(ctx context.Context) ([]folderRootRow, error) {
			return loadFolderRootsFromDB(ctx, g.db)
		}
	}
	rows, err := loader(ctx)
	if err != nil {
		return nil, err
	}
	world := make(attributionWorld, 0, len(rows))
	for _, r := range rows {
		root := strings.TrimSpace(r.RootPath)
		if root == "" {
			continue // 无绑定/绑定无路径:目录无可解析宿主位置(walker 同款缺席事实)
		}
		world = append(world, folderHit{
			uid:     r.FolderID,
			hostDir: filepath.Join(root, filepath.FromSlash(r.FolderPath)),
		})
	}
	sort.SliceStable(world, func(i, j int) bool {
		if len(world[i].hostDir) != len(world[j].hostDir) {
			return len(world[i].hostDir) > len(world[j].hostDir)
		}
		if world[i].hostDir != world[j].hostDir {
			return world[i].hostDir < world[j].hostDir
		}
		return world[i].uid < world[j].uid
	})
	return world, nil
}

// hitsUnder 返回落在 abs 之下的全部归因命中(最深在前;世界序保持)。
func (w attributionWorld) hitsUnder(abs string) []folderHit {
	if abs == "" || !filepath.IsAbs(abs) {
		return nil
	}
	clean := filepath.Clean(abs)
	var hits []folderHit
	for _, h := range w {
		if assembly.UnderRoot(h.hostDir, clean) {
			hits = append(hits, h)
		}
	}
	return hits
}

// restoreQuotaGate 实现 protection.RestoreQuotaGate(naslo-hyrb 恢复发布
// 腿的闸装载):filesQuotaGate 之上的零逻辑形状适配。恢复无主体轴:基础
// 设施动作,不携带 USER 层判定输入。
type restoreQuotaGate struct{ filesQuotaGate }

func (g restoreQuotaGate) EvaluateWrite(ctx context.Context, destAbs string, requestedBytes int64) error {
	return g.filesQuotaGate.EvaluateWrite(ctx, files.QuotaWrite{
		DestAbs:        destAbs,
		RequestedBytes: requestedBytes,
	})
}

func (g restoreQuotaGate) RecordWriteUsage(ctx context.Context, destAbs string) {
	g.filesQuotaGate.RecordWriteUsage(ctx, files.QuotaWrite{DestAbs: destAbs})
}

// syncQuotaGate 实现 domainsync.QuotaGate(naslo-hyrb applyItem 受理腿的
// 闸装载):端点 selector → 宿主绝对路径的解析在本适配器,判定与
// restoreQuotaGate 同源。本地端点 = 已导入空间的绑定路径 + scope + rel;
// 无绑定行(远端注册表 uid 或空间无可解析宿主位置)按归因未命中直通——
// 远端端点不是 NAS 写面,§5.1 的合取只约束经 NAS 的写入者。绑定读失败上
// 抛(fail-closed)。
type syncQuotaGate struct{ filesQuotaGate }

func (g syncQuotaGate) EvaluateWrite(ctx context.Context, dest domainsync.EndpointSelector, rel string, requestedBytes int64) error {
	abs, err := g.endpointAbs(ctx, dest, rel)
	if err != nil {
		return err
	}
	if abs == "" {
		return nil // 远端端点/无可解析宿主位置:非 NAS 写面,直通
	}
	return g.filesQuotaGate.EvaluateWrite(ctx, files.QuotaWrite{
		DestAbs:        abs,
		RequestedBytes: requestedBytes,
	})
}

// endpointAbs 把写目标端点解析成宿主绝对路径;空串 = 无本地写面。
func (g syncQuotaGate) endpointAbs(ctx context.Context, dest domainsync.EndpointSelector, rel string) (string, error) {
	if dest.StorageUID == "" {
		return "", nil
	}
	binding, err := storage.GetBinding(ctx, g.db, dest.StorageUID)
	if errs.Is(err, errs.CodeNotFound) {
		return "", nil // 不是已导入空间(远端注册表 uid):无 NAS 写面
	}
	if err != nil {
		return "", fmt.Errorf("contentd: sync quota gate load binding of %s: %w", dest.StorageUID, err)
	}
	root := strings.TrimSpace(binding.Path)
	if root == "" {
		return "", nil // 绑定无路径:写入到不了,quota 无从适用(walker 同款缺席事实)
	}
	parts := []string{root}
	if dest.Scope != "" {
		parts = append(parts, filepath.FromSlash(dest.Scope))
	}
	if rel != "" {
		parts = append(parts, filepath.FromSlash(rel))
	}
	return filepath.Join(parts...), nil
}

// installQuotaGates 装三个包级配额闸(files/protection/sync;nasd 的装
// 配点骑 newStorageSpacesSurface,Core 的存储装配面缺席,安装独立成缝)。
// 注入点先于 serve 监听执行,写面首笔写入之前闸已就位;包级缝一次性注
// 入,nil 忽略(拆线不换语义)。预留引擎单一实例:全部写面闸投影共享同
// 一笔在途账目。
func installQuotaGates(db *sqlite.DB, wake func(folderUID string)) {
	gateReservations := newQuotaReservations()
	writeFaceGate := filesQuotaGate{db: db, rs: gateReservations, wake: wake}
	files.SetQuotaGate(writeFaceGate)
	// 恢复发布腿与 sync 受理腿的同批接线(naslo-hyrb):同一判定面按两域
	// 端口形状投影。
	protection.SetRestoreQuotaGate(restoreQuotaGate{writeFaceGate})
	domainsync.SetQuotaGate(syncQuotaGate{writeFaceGate})
}

// --- 声明量预留引擎(naslo-vgqt;storage_quota_reserve.go 逐字保留) ---------
//
// 6d0 的闸是纯判定:usage 读台账 → 判定 → 放行,判定与效果落地、效果
// 落地与台账观察之间都没有占用语义——N 路并发写各读同一笔 usage 逐路
// 放行,合计可越限。本引擎把「判定通过」升级为「判定通过 + 声明量
// 入账」:后续判定的 usage 以「台账数字 + 全部在途声明量」裁决,已受理
// 未观察的字节不再隐形。

// quotaReservations 是声明量预留账目(进程内;filesQuotaGate 持有)。
type quotaReservations struct {
	mu     sync.Mutex
	holds  map[string]map[string]int64
	scoped map[string]int64
}

func newQuotaReservations() *quotaReservations {
	return &quotaReservations{
		holds:  map[string]map[string]int64{},
		scoped: map[string]int64{},
	}
}

// quotaClaimKey 是 claim 的自然键(层 × 主体 × scope;判定与归还同键)。
func quotaClaimKey(c storage.QuotaClaim) string {
	return c.Limit.Layer + "\x00" + c.Limit.SubjectUID + "\x00" + c.Limit.ScopeUID
}

// reserve 原子地「垫在途 → 纯判定 → 入账」:判定用台账 usage + 该 claim
// 全部在途合计;拒绝零入账,RequestedBytes=0 只判不占。
func (r *quotaReservations) reserve(holder string, claims []storage.QuotaClaim, requested int64, now time.Time, budget time.Duration) error {
	r.mu.Lock()
	defer r.mu.Unlock()
	padded := make([]storage.QuotaClaim, len(claims))
	for i, c := range claims {
		inFlight := r.scoped[quotaClaimKey(c)]
		// 垫在途合计的加法不得溢出为负(naslo-b3jl):usage 观察可在预留
		// 持有期增长、限额也可被调低,台账 + 在途翻过 MaxInt64 时真实消耗
		// 必已越过任何可表示限额——typed 超限拒绝。
		if c.Usage.Bytes > math.MaxInt64-inFlight {
			return errs.E(storage.CodeStorageQuotaExceeded,
				fmt.Sprintf("observed usage plus in-flight reservations exceed the representable quota of %s %s (scope %s)",
					c.Limit.Layer, c.Limit.SubjectUID, c.Limit.ScopeUID),
				"layer", c.Limit.Layer,
				"subjectUid", c.Limit.SubjectUID, "scopeUid", c.Limit.ScopeUID)
		}
		c.Usage.Bytes += inFlight
		padded[i] = c
	}
	if err := storage.EvaluateWrite(now, budget, requested, padded...); err != nil {
		return err
	}
	if requested == 0 {
		return nil // 再判定腿:以当前占用自判,不新增占用
	}
	book, ok := r.holds[holder]
	if !ok {
		book = map[string]int64{}
		r.holds[holder] = book
	}
	for _, c := range claims {
		key := quotaClaimKey(c)
		book[key] += requested
		r.scoped[key] += requested
	}
	return nil
}

// release 按 Holder 归还全部入账;缺席键幂等。
func (r *quotaReservations) release(holder string) {
	r.mu.Lock()
	defer r.mu.Unlock()
	for key, n := range r.holds[holder] {
		left := r.scoped[key] - n
		if left > 0 {
			r.scoped[key] = left
		} else {
			delete(r.scoped, key)
		}
	}
	delete(r.holds, holder)
}
