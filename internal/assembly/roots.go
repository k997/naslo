package assembly

// roots.go — 目录资源登记面(Core /api/v1/roots 族)的域 → api 投影
// (naslo-rmmf,GAP-02:原 contentcore/roots_wiring.go 提升至本包——与
// SharingSurface/StorageSpaceSurface 同 pattern,harness(cmd/nasd-e2e)
// 与 contentd 共用同一装配事实,单进程罐头面不再复制一份投影)。
// api.RootsSurface 消费者小接口在本包闭合。
//
// 写入缝(报告裁决的单一事实来源):全部走 internal/domain/storage 的既有
// 域函数,零裸 SQL——
//   - 登记:storage.CreateSpaceWithBinding(空间行 + storage.create 审计行
//     + 绑定行同一写事务,naslo-ukf44 腿①:CreateSpace→AdoptSpace 两笔
//     事务的中间窗会留下无绑定的 External 行占名)。Core 无设备扫描
//     /helper,取不到文件系统 UUID;BindingSpec 的强身份字段携带登记时观
//     察到的本地目录身份 "dir:<st_dev>:<st_ino>"(与 storage 域导入面
//     ImportSnapshot 的 Device/Inode 同一身份词汇:「本地目录的稳定后端身
//     份」),Provider 词用 "fslocal"(nasd-e2e storage_seed.go 的同款先例
//     词)。这是域函数可表达范围内最诚实的身份:导入面(JudgeImport)落
//     的是 import_records 表、不产生 space_bindings 行——不产生绑定行的
//     空间对 Files 不可寻址(EffectiveStorageRW 只认绑定路径),故导入面
//     不适用于本面。
//   - 解除登记:storage.ReleaseSpace(WithSpaceAudit)——「停止管理」语义:
//     删绑定行、空间行转 External 保留(台账),不删数据、不删磁盘目录
//     (docs/lessons/storage.md §3)。
//   - 授权/撤权:storage.SetStorageGrant / DeleteStorageGrant(actor 审计行
//     在域内骑业务写事务)。
//
// 解除登记的 fail-closed 预检(阻塞清单 typed DEPENDENCY_BLOCKED 上抛,
// 不级联删):storage 授权行残留、sharing 共享目录引用、sync 任务端点引
// 用、protection 备份任务源引用(绑定路径归因,backupForeignReferences
// 同款字面前缀判定)。预检与 ReleaseSpace 同一 Mutate 事务(naslo-ukf44
// 腿②:预检是事务外独立读时,不推进空间 entity_version 的引用可落在预
// 检与解除之间而拦不住;§2「纯元数据移除在短事务中一并核对引用、目标版
// 本并完成移除」,域内 DeleteSpace/DeleteFolder 本就是事务内守卫)。

import (
	"context"
	"database/sql"
	"fmt"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"

	"naslo/internal/api"
	"naslo/internal/domain/files"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// rootRegistryProvider 是 root registry 登记的绑定 Provider 词(nasd-e2e
// storage_seed.go 的 fslocal 同款:本地已存在目录,无块设备管理关系)。
const rootRegistryProvider = "fslocal"

// UnderRoot 报告 abs 是否就是 root 本身或落在其下(段边界前缀判定)。
// 原 contentcore/surfaces.go 的包内形状(naslo-rmmf 随 roots 面提升):
// 配额归因(contentcore quota_wiring)与备份任务源归因(本文件
// deregisterBlockers)共用的纯函数,装配层单点持有。
func UnderRoot(root, abs string) bool {
	cleanRoot := filepath.Clean(root)
	cleanAbs := filepath.Clean(abs)
	return cleanAbs == cleanRoot || strings.HasPrefix(cleanAbs, cleanRoot+string(filepath.Separator))
}

// 编译期端口钉:surface 是 api 消费者小接口的结构性满足——接口改形编译
// 即红,而不是装配静默漂移。
var _ api.RootsSurface = RootRegistrySurface{}

// RootRegistrySurface 实现 api.RootsSurface(写入缝见文件头)。
type RootRegistrySurface struct {
	DB *sqlite.DB
	// NestedMounts 是登记前嵌套挂载观察端口(naslo-67zwb):与 storage
	// 创建链同一 NestedMountScanner 端口。nil 时默认直调 files 域生产实
	// 现 ScanNestedMountsFromProc(本包已 import files,非跨域;生产装配
	// 零缺口),测试经本缝注入替身钉注册期拒绝。
	NestedMounts storage.NestedMountScanner
}

// observeRootDir 是登记的写前观察(原则 1):目录必须真实存在且是目录;
// 返回其 (st_dev, st_ino) 身份对(绑定的强身份字段)。符号链接不跟随到
// 目录之外——EvalSymlinks 先解析,最终目标仍必须是目录。
func observeRootDir(path string) (devIno string, clean string, err error) {
	if !filepath.IsAbs(path) {
		return "", "", errs.E(errs.CodeSchemaInvalid,
			"roots: path must be an absolute host directory", "field", "path", "path", path)
	}
	clean = filepath.Clean(path)
	resolved, rerr := filepath.EvalSymlinks(clean)
	if rerr != nil {
		return "", "", errs.E(errs.CodeNotFound,
			fmt.Sprintf("roots: the directory to register does not resolve on this host: %v", rerr),
			"path", clean)
	}
	info, serr := os.Stat(resolved)
	if serr != nil {
		return "", "", errs.E(errs.CodeNotFound,
			fmt.Sprintf("roots: the directory to register is not observable: %v", serr),
			"path", clean)
	}
	if !info.IsDir() {
		return "", "", errs.E(errs.CodeSchemaInvalid,
			"roots: path is not a directory; the registry registers existing host directories only",
			"path", clean)
	}
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return "", "", errs.E(errs.CodeInternal,
			"roots: the host stat result carries no inode identity; the directory backend identity is unobservable",
			"path", clean)
	}
	// 身份词形与 storage 域导入面同词汇:st_dev:st_ino(「本地目录的稳定
	// 后端身份」);dir: 前缀钉住身份的来源是目录观察,不是文件系统 UUID。
	return fmt.Sprintf("dir:%d:%d", st.Dev, st.Ino), resolved, nil
}

// ListRoots 列出全部已登记目录资源(有绑定行的空间;确定性序:(name, uid))。
func (s RootRegistrySurface) ListRoots(ctx context.Context) ([]api.RootView, error) {
	spaces, err := storage.ListSpaces(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	bindings, err := storage.ListBindings(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	bySpace := make(map[string]storage.Binding, len(bindings))
	for _, b := range bindings {
		bySpace[b.SpaceUID] = b
	}
	out := make([]api.RootView, 0, len(spaces))
	for _, sp := range spaces {
		b, ok := bySpace[sp.UID]
		if !ok {
			continue // 无绑定行:不可寻址,不是已登记目录资源
		}
		out = append(out, api.RootView{
			UID:          sp.UID,
			Name:         sp.Name,
			Path:         strings.TrimSpace(b.Path),
			Provider:     b.Provider,
			Status:       sp.Management,
			Availability: sp.Availability,
			CreatedAt:    jsonx.FormatTime(sp.CreatedAt),
		})
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].UID < out[j].UID
	})
	return out, nil
}

// RegisterRoot 登记一个已存在的宿主目录。链序:写前观察(目录存在且是目
// 录,取身份)→ 重复登记挡板(同路径/同身份 typed ALREADY_EXISTS,域导入
// 面 ReasonAlreadyImported/ReasonIdentityAlreadyImported 同款语义)→
// 注册期嵌套挂载扫描(naslo-67zwb,§5.2「纳管前识别危险链接/嵌套挂载」
// ——datapath.go 头注宣称的注册期防线在本登记面成立)→ CreateSpaceWith
// Binding(空间行 + storage.create 审计行 + 绑定行同一写事务,naslo-ukf44
// 腿①:原 CreateSpace→AdoptSpace 两笔事务的中间窗——采纳腿失败或进程崩
// 溃——会留下无绑定的 External 行占名)→ 写后读回核对(GetBinding + 磁盘
// 身份复验,原则 1)。
func (s RootRegistrySurface) RegisterRoot(ctx context.Context, actor, name, path string) (api.RootView, error) {
	identity, clean, err := observeRootDir(path)
	if err != nil {
		return api.RootView{}, err
	}
	// 重复挡板:同路径/同目录身份的既有绑定(读侧域函数;真正的并发兜
	// 底是空间名 UNIQUE + space_bindings UNIQUE,两处都 typed 透传)。
	bindings, err := storage.ListBindings(ctx, s.DB)
	if err != nil {
		return api.RootView{}, err
	}
	spaces, err := storage.ListSpaces(ctx, s.DB)
	if err != nil {
		return api.RootView{}, err
	}
	names := make(map[string]string, len(spaces))
	for _, sp := range spaces {
		names[sp.UID] = sp.Name
	}
	for _, b := range bindings {
		switch {
		case strings.TrimSpace(b.Path) == clean:
			return api.RootView{}, errs.E(errs.CodeAlreadyExists,
				fmt.Sprintf("roots: path %s is already registered as %s (%s)", clean, names[b.SpaceUID], b.SpaceUID),
				"path", clean, "uid", b.SpaceUID,
				"reason", storage.ReasonAlreadyImported)
		case b.Provider == rootRegistryProvider && b.FsUUID == identity:
			return api.RootView{}, errs.E(errs.CodeAlreadyExists,
				fmt.Sprintf("roots: the directory at %s is already registered as %s (%s); the same directory at another path is the same object", clean, names[b.SpaceUID], b.SpaceUID),
				"path", clean, "uid", b.SpaceUID,
				"reason", storage.ReasonIdentityAlreadyImported)
		}
	}
	// 注册期嵌套挂载扫描(naslo-67zwb):创建链同款端口(storage.
	// NestedMountScanner)与同一拒绝事实源(storage.RefuseNestedMountsUnder
	// ——NESTED_MOUNTS / OBSERVATION_STALE 词汇单点)。扫描发生在一切台账
	// 写入之前:非空嵌套挂载 typed NESTED_MOUNTS 拒绝登记,零空间行零绑定
	// 行落库;挂载表读不出 typed OBSERVATION_STALE——证据通道失效不是
	// 「没有嵌套挂载」(纪律 5,不 fail-open)。比较对象是写前观察解析出
	// 的真实路径(mountinfo 行是内核真实路径,与 EvalSymlinks 结果同轴)。
	// 端口缺席(nil)默认直调 files 域生产实现 ScanNestedMountsFromProc:
	// 生产装配零缺口,替身注入只走测试缝。
	scanner := s.NestedMounts
	if scanner == nil {
		scanner = files.ScanNestedMountsFromProc
	}
	if err := storage.RefuseNestedMountsUnder(scanner, clean); err != nil {
		return api.RootView{}, err
	}
	// 产品身份 + 绑定行同一写事务(naslo-ukf44 腿①:消除「空间行已落、
	// 绑定行未落」的失败窗);storage.create 审计行骑同一事务(登记事实
	// 进 details:路径、目录身份、登记链)。
	space, binding, err := storage.CreateSpaceWithBinding(ctx, s.DB, storage.SpaceSpec{
		Name:         name,
		Management:   storage.ManagementExternal, // 纳管即本事务内的显式授权
		Availability: storage.AvailabilityUnknown,
	}, storage.BindingSpec{
		Provider: rootRegistryProvider,
		FsUUID:   identity,
		Path:     clean,
	}, storage.WithSpaceAudit(storage.SpaceAuditFact{
		Actor: actor,
		Details: map[string]string{
			"chain":     "root_registry",
			"path":      clean,
			"directory": identity,
		},
	}))
	if err != nil {
		return api.RootView{}, err
	}
	// 写后必观察(原则 1):绑定行读回逐字段核对 + 磁盘身份复验(登记
	// 窗口内目录被替换/删除 → 登记 Ledger 与磁盘事实失配,如实上抛,
	// 不留半个事实)。
	persisted, err := storage.GetBinding(ctx, s.DB, space.UID)
	if err != nil {
		return api.RootView{}, err
	}
	if persisted.UID != binding.UID || persisted.Provider != rootRegistryProvider ||
		persisted.FsUUID != identity || strings.TrimSpace(persisted.Path) != clean {
		return api.RootView{}, errs.E(errs.CodeInternal,
			"roots: the registered binding did not persist the observed facts",
			"uid", space.UID)
	}
	afterIdentity, _, afterErr := observeRootDir(clean)
	if afterErr != nil || afterIdentity != identity {
		after := "unobservable"
		if afterErr == nil {
			after = afterIdentity
		}
		return api.RootView{}, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("roots: the registered directory changed or vanished during registration (identity %s → %s)", identity, after),
			"path", clean)
	}
	return api.RootView{
		UID:          space.UID,
		Name:         space.Name,
		Path:         clean,
		Provider:     rootRegistryProvider,
		Status:       storage.ManagementManaged,
		Availability: space.Availability,
		CreatedAt:    jsonx.FormatTime(space.CreatedAt),
	}, nil
}

// DeregisterRoot 解除登记:引用预检与释放写同一 Mutate 事务(naslo-ukf44
// 腿②,architecture.md §2「纯元数据移除在短事务中一并核对引用、目标版本
// 并完成移除」——预检是事务外独立读时,不推进空间 entity_version 的引用
// (在册共享目录、同步端点、备份任务源)可落在预检与解除之间而拦不住;
// 域内 DeleteSpace/DeleteFolder 本就是事务内守卫,本装配路径不再例外)。
// fail-closed:阻塞清单 typed DEPENDENCY_BLOCKED 携阻塞清单上抛,不级联删
// (授权残留/sharing 共享目录引用/sync 任务端点引用/protection 备份任务
// 源引用——绑定路径归因,backupForeignReferences 同款字面前缀判定);读
// 失败 typed 上抛(证据通道失效不是「无引用」)。非本面登记的空间
// (Provider 不是 fslocal)不在本面的处置权内——typed 拒绝。
//
// 无绑定行的受控出路(naslo-ukf44 腿①):同事务化之前的登记链在「空间
// 行已落、绑定行未落」的失败窗(采纳腿失败/进程崩溃)会留下无绑定的
// External 行;空间名 UNIQUE(v005)使重登记无法覆盖,DeregisterRoot 的
// GetBinding 对它回答 NOT_FOUND——孤儿永久占名。行形判据:entity_version
// == 1 且 External——创建落 v1,纳管/释放/观察任一推进都会让版本 ≥2,故
// v1+无绑定 = 登记建行后从未有任何推进。出路 = DeleteSpace 的完整事务内
// 引用守卫(不发明新动词:引用未清 typed DEPENDENCY_BLOCKED 列清单),
// 给 delete_guard.go 的零产品调用动词本面这一个窄入口;已释放台账行
// (v2+ External 无绑定)不是孤儿,仍 NOT_FOUND。
//
// 判据是行形,不是登记来源(naslo-ukf44 腿①补):绑定行缺席时来源不可
// 考,行形(v1+External+无绑定)对「任何链」的遗留都成立,跨链照清——
// 安全边界是 DeleteSpace 的引用守卫,不是来源归属。腿①补把最后一个分步
// 登记链(disk-init 登记腿)同事务化之后,生产链不再产生新孤儿;本出路
// 命中的只会是历史遗留行(e2e 种子 cmd/nasd-e2e/storage_seed.go 仍刻意
// 落无绑定行,不走本面,不受影响)。
//
// 已知限制,如实写明而非疏漏(naslo-ukf44 腿①补):DeleteSpace 的
// backup_tasks 引用腿按三段裁决(naslo-d9x.10)——零任务行 = 可证无引
// 用;有绑定锚 = 逐行字面前缀归类;**有任务行而无绑定路径 = 检查不完整,
// fail-closed**。无绑定孤儿天然落第三段:库内存在任意备份任务行(与本空
// 间无关也算)时,本出路被 typed DEPENDENCY_BLOCKED 拒绝(blockers 词形含
// "reference check is incomplete"),行保留。这是既有守卫的裁决——不为
// 孤儿出路放宽守卫;先清/复核备份任务,出路自行恢复。
func (s RootRegistrySurface) DeregisterRoot(ctx context.Context, actor, uid string) error {
	return s.DB.Mutate(ctx, func(tx *sql.Tx) error {
		fx := registryTxFace{tx: tx}
		space, err := storage.GetSpace(ctx, fx, uid)
		if err != nil {
			return err
		}
		binding, err := storage.GetBinding(ctx, fx, uid)
		if errs.Is(err, errs.CodeNotFound) {
			// 无绑定行:孤儿受控出路(DeleteSpace 全守卫)或已释放台账
			// (NOT_FOUND)。
			if space.EntityVersion != 1 || space.Management != storage.ManagementExternal {
				return errs.E(errs.CodeNotFound,
					fmt.Sprintf("roots: space %s carries no binding to deregister", uid),
					"uid", uid)
			}
			_, err := storage.DeleteSpace(ctx, fx, uid, space.EntityVersion)
			return err
		}
		if err != nil {
			return err
		}
		if binding.Provider != rootRegistryProvider {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("roots: space %s (%s) was not registered through the root registry; its lifecycle belongs to the management plane that created it", uid, binding.Provider),
				"uid", uid, "provider", binding.Provider)
		}
		blockers, err := deregisterBlockers(ctx, tx, uid, strings.TrimSpace(binding.Path))
		if err != nil {
			return err
		}
		if len(blockers) > 0 {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("roots: space %s still carries active references; clear them before deregistering (data on disk is never touched by deregistration)", uid),
				append([]string{"uid", uid, "blockers", strings.Join(blockers, "; ")}, "count", fmt.Sprint(len(blockers)))...)
		}
		return storage.ReleaseSpace(ctx, fx, uid, space.EntityVersion, storage.WithSpaceAudit(storage.SpaceAuditFact{
			Actor: actor,
			Details: map[string]string{
				"chain": "root_registry",
				"path":  strings.TrimSpace(binding.Path),
			},
		}))
	})
}

// registryTxFace 把一条进行中的写事务适配成各域的消费面小接口
// (storage.ControlDB / sharing.ControlDB / sync.DB 同构的 Mutate/Read;
// 读侧 sqlite.ReadOnly{Querier: tx} 同款窄适配):域函数在调用方事务上
// 原样执行——域包零改动、零裸 SQL,预检读与释放写观察同一事务状态
// (naslo-ukf44 腿②)。提交/回滚归外层 Mutate,本适配不做第二裁决。
type registryTxFace struct{ tx *sql.Tx }

func (t registryTxFace) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	return fn(t.tx)
}

func (t registryTxFace) Read(ctx context.Context, fn func(q sqlite.Querier) error) error {
	return fn(t.tx)
}

// deregisterBlockers 枚举解除登记的活跃引用(逐域读函数,零裸 SQL;全部
// 在调用方的解除事务上执行——naslo-ukf44 腿②:预检与 ReleaseSpace 观察
// 同一事务状态,读经 registryTxFace 窄适配进域函数,域包零改动;读失败
// typed 上抛 fail-closed——证据通道失效不是「无引用」):
//   - storage 授权行残留(先撤授权——撤权是显式动词,不级联);
//   - sharing 共享目录行引用该空间(Core 无共享面,行可能来自共享此库的
//     更完整部署:如实阻塞);
//   - sync 任务端点引用该空间(源/目的 StorageUID 命中);
//   - protection 备份任务源落该绑定路径树内(backupForeignReferences 同
//     款字面前缀判定:source == 绑定根或落其下;读经 storage.
//     ListBackupTaskSources——protection 域读函数只收 *sqlite.DB,进不了
//     装配事务,事实源同一张 backup_tasks 表)。
func deregisterBlockers(ctx context.Context, tx *sql.Tx, uid, path string) ([]string, error) {
	var blockers []string
	fx := registryTxFace{tx: tx}
	if grants, err := storage.ListStorageGrants(ctx, fx, uid); err != nil {
		return nil, err
	} else if len(grants) > 0 {
		subjects := make([]string, 0, len(grants))
		for _, g := range grants {
			subjects = append(subjects, g.Subject)
		}
		sort.Strings(subjects)
		blockers = append(blockers, fmt.Sprintf("storage grants remain: %s", strings.Join(subjects, ",")))
	}
	if folders, err := sharing.ListFolders(ctx, fx); err != nil {
		return nil, err
	} else {
		for _, f := range folders {
			if f.SpaceUID == uid && f.Status == sharing.FolderActive {
				blockers = append(blockers, fmt.Sprintf("shared folder %s (%s) references the space", f.UID, f.Name))
			}
		}
	}
	syncStore := domainsync.NewStore(fx)
	// 域读面的单页上限是 500(keyset 分页);预检窗只探第一页——超出
	// 单页的账本按「引用不可证明清零」阻塞(诚实 fail-closed,不静默放
	// 行探不到的页)。
	if jobs, hasMore, err := syncStore.ListJobs(ctx, domainsync.JobListQuery{Limit: 500}); err != nil {
		return nil, err
	} else {
		if hasMore {
			blockers = append(blockers, "the sync job ledger exceeds the 500-row precheck window; resolve or review jobs before deregistering")
		}
		for _, j := range jobs {
			if j.Source.StorageUID == uid || j.Destination.StorageUID == uid {
				blockers = append(blockers, fmt.Sprintf("sync job %s references the space", j.UID))
			}
		}
	}
	if sources, err := storage.ListBackupTaskSources(ctx, tx); err != nil {
		return nil, err
	} else if path != "" {
		for _, t := range sources {
			if UnderRoot(path, t.Source) {
				blockers = append(blockers, fmt.Sprintf("backup task %s (%s) captures content under the space", t.UID, t.Name))
			}
		}
	}
	return blockers, nil
}

// ListGrants 列出目录资源的授权行(域读函数;主体字典序由域保证)。
// ListGrants 列出目录资源的授权行与继承来源标注(域读函数;主体字典序
// 由域保证)。继承标注(naslo-rmmf):§6.1「展示父级继承来源」的读面随
// 直接行同面应答——管理台该展示在生产只有一个来源(Manager 授权路由
// 不挂载),Core 面不呈现即产品信息静默丢失。域 ListInheritedGrants 与
// 直接行同一事实源(绑定路径段边界前缀判定,相等不算后代)。
func (s RootRegistrySurface) ListGrants(ctx context.Context, uid string) (api.RootGrantsView, error) {
	rows, err := storage.ListStorageGrants(ctx, s.DB, uid)
	if err != nil {
		return api.RootGrantsView{}, err
	}
	out := make([]api.RootGrantView, len(rows))
	for i, r := range rows {
		out[i] = api.RootGrantView{
			UID:       r.SpaceUID,
			Subject:   r.Subject,
			CreatedAt: jsonx.FormatTime(r.CreatedAt),
			UpdatedAt: jsonx.FormatTime(r.UpdatedAt),
		}
	}
	inherited, err := storage.ListInheritedGrants(ctx, s.DB, uid)
	if err != nil {
		return api.RootGrantsView{}, err
	}
	inh := make([]api.StorageGrantInheritanceView, len(inherited))
	for i, g := range inherited {
		inh[i] = api.StorageGrantInheritanceView{
			Subject:         g.Subject,
			SourceSpaceUID:  g.SourceSpaceUID,
			SourceSpaceName: g.SourceSpaceName,
			SourceSpacePath: g.SourceSpacePath,
		}
	}
	return api.RootGrantsView{Grants: out, Inherited: inh}, nil
}

// GrantRoot 授予某主体对该目录资源的 RW(storage.grant 审计行骑域写事务;
// Core-only 无 SMB 传播腿——授权行是唯一事实,协议渲染腿由更完整部署闭
// 合,诚实缺席)。
func (s RootRegistrySurface) GrantRoot(ctx context.Context, actor, uid, subject string) (api.RootGrantView, error) {
	row, err := storage.SetStorageGrant(ctx, s.DB, uid, subject, actor)
	if err != nil {
		return api.RootGrantView{}, err
	}
	return api.RootGrantView{
		UID:       row.SpaceUID,
		Subject:   row.Subject,
		CreatedAt: jsonx.FormatTime(row.CreatedAt),
		UpdatedAt: jsonx.FormatTime(row.UpdatedAt),
	}, nil
}

// RevokeRoot 撤回某主体对该目录资源的 RW(storage.revoke 审计行骑域写事务)。
func (s RootRegistrySurface) RevokeRoot(ctx context.Context, actor, uid, subject string) error {
	return storage.DeleteStorageGrant(ctx, s.DB, uid, subject, actor)
}
