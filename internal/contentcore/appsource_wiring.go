package contentcore

// appsource_wiring.go — 官方应用编排端口的生产适配器(naslo-6tvn,
// naslo-bshq 遗留接线;architecture.md §8.1「官方应用执行对应后端支持的
// 停写/导出或一致快照」+ immich.md §6.14)。
//
// protection.AppSource 端口(internal/domain/protection/appsource.go)在
// 本组合根闭合。适配器三件套,全部组合既有面、零新抽象:
//
//  1. 集成实例记录读回:jellyfin_instances / immich_instances
//     (各集成 store 的 GetInstance——typed NOT_FOUND 逐字透传)+
//     apps 行(GetApp:DataDir 是原始数据根的记录面,Status 是运行前提)。
//  2. 密封凭据开启:实例行的密封引用(ManagementSecretRef/
//     BootstrapSecretRef)进组合文档;导出需要的上游凭据经 identity
//     secret store 开启(jellyfin 经 Service.BackupCreate 的控制面内部
//     开启,immich 在本适配器内 OpenSecret)——凭据明文永不出本文件,
//     端口面上只有密封引用(§12 敏感清单纪律)。
//  3. 卷绑定解析:原始数据根 = apps 行的 DataDir(jellyfin = §5.5
//     「/config 绑定」的应用自有面;immich = §6.2.1「dataDir 整体挂
//     server /data」的应用自有面——两个官方集成的非 Shared Folder 数据
//     全部在其下);external 依赖 = jellyfin 库绑定引用的 Shared Folder
//     (jellyfin_library_bindings.shared_folders → sharing.GetFolder →
//     space_bindings 挂载根锚,overviewSpaceAnchor/delete_guard 同源
//     锚事实)。immich 的 External Library 声明(§6.2.2)目前只活在
//     compose 声明里(NAS 不解析 compose,§7 最小面),本地无记录面,
//     external 恒空——声明面入账随 §6.12 library 控制面的记录面落地
//     再补,不在本适配器猜测。
//
// 导出的「写后必观察」(原则 1;端口契约):jellyfin = BackupCreate 之
// 后以 BackupManifest 读回该归档清单,版本事实取读回条目的
// ServerVersion(逐字);immich = 入队(204)之前先快照备份清单,之后
// 轮询 ListDatabaseBackups 至「清单外的新文件且 filesize>0」在场(矩阵
// #16 的观察姿势),版本事实 = 导出窗口内的 ServerVersion 探测(§6.14
// 产物 DTO 不带版本)。观察窗口耗尽/中断 = 结局不可证明,包
// protection.ErrUncertain(三态纪律,域据此封存 interrupted)。
//
// jellyfin 的控制面备份动词(Service.BackupCreate/BackupManifest)按
// 「恰好一个已登记实例」解析(service_media.go 头注;§5.12 路由清单不
// 含备份,本面供管理装配消费)——适配器在导出前钉唯一性门(GetInstance
// 按词寻址 + ListInstances 恰一行),实例不唯一时 typed 拒绝,绝不把
// 导出记到另一个实例头上。immich 的备份原语显式携带
// baseURL/client/key(按词寻址,天然无歧义)。
//
// 装配纪律:EnableAppSources 必须先于 RegisterKinds(wiring.go 备份段
// 同款接线纪律);设备身份复用 ensureMediaDeviceID(同一文件,装机稳
// 定 DeviceId——与 media 装配共用管理身份;用户 session 派生独立身份)。apps
// Service 是只读投影(GetApp 不触 Runtime,nil Runtime 是 Config 文档
// 允许的形状);主 appsSvc 在 wiring.go 更晚处装配(依赖容器引擎),
// 备份段先于此存在,这里不复用、另立只读实例。

import (
	"context"
	"fmt"
	"net/http"
	"path/filepath"
	"sort"
	"time"

	immich "naslo/integrations/immich"
	"naslo/internal/domain/apps"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/protection"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	immichint "naslo/internal/integrations/immich"
	jellyfinint "naslo/internal/integrations/jellyfin"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// appSourcePollInterval/appSourcePollWindow 是 immich 备份作业入队后
// 「盘面在场」观察的节律(轮询间隔/窗口上界;矩阵 #16 真栈腿同数量级:
// 3s/3min)。测试注入收窄;窗口耗尽不是失败,是结局不可证明
// (ErrUncertain)。
const (
	appSourcePollInterval = 3 * time.Second
	appSourcePollWindow   = 3 * time.Minute
)

// nasdAppSource 是 AppSource 端口的生产适配器(值语义;全部字段装配期
// 构造后只读,方法并发安全——各 store/Service 各自持锁或无状态)。
type nasdAppSource struct {
	db     *sqlite.DB
	mk     *identity.MasterKey
	appsvc *apps.Service // 只读投影(GetApp;见文件头装配纪律)

	jf        *jellyfinint.Service
	jfStore   *jellyfinint.Store
	imStore   *immichint.Store
	imBaseURL func(ctx context.Context, appInstanceUID string) (string, *http.Client, error)

	pollInterval time.Duration
	pollWindow   time.Duration
}

// 编译期钉:端口改形编译即红。
var _ protection.AppSource = nasdAppSource{}

// newAppSourceAssembly 构造官方应用编排的生产适配器(wiring.go 备份段
// 在 RegisterKinds 之前调用;构造期 fail-closed——密封钥/设备身份/服务
// 任一构造失败 = 装配拒绝,不静默缺席)。
func newAppSourceAssembly(db *sqlite.DB, dataDir, composeRoot, ver string) (protection.AppSource, error) {
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(dataDir, identity.MasterKeyFileName))
	if err != nil {
		return nil, fmt.Errorf("nasd: app source sealing key: %w", err)
	}
	deviceID, err := ensureMediaDeviceID(dataDir)
	if err != nil {
		return nil, err
	}
	jfSvc, err := jellyfinint.NewService(jellyfinint.ServiceConfig{
		DB:       db,
		Sealer:   jfSealer{db: db, mk: mk},
		Identity: jellyfinint.NewIdentity("Naslo", "nasd", deviceID, ver),
		BaseURL:  jellyfinBaseURLResolver(composeRoot),
	})
	if err != nil {
		return nil, fmt.Errorf("nasd: app source jellyfin service: %w", err)
	}
	appsvc, err := apps.NewService(db, apps.Config{
		DataRoot:    filepath.Join(dataDir, "apps"),
		ComposeRoot: composeRoot,
	})
	if err != nil {
		return nil, fmt.Errorf("nasd: app source app registry: %w", err)
	}
	return nasdAppSource{
		db:        db,
		mk:        mk,
		appsvc:    appsvc,
		jf:        jfSvc,
		jfStore:   jellyfinint.NewStore(db),
		imStore:   immichint.NewStore(db),
		imBaseURL: photosBaseURLResolver(composeRoot),

		pollInterval: appSourcePollInterval,
		pollWindow:   appSourcePollWindow,
	}, nil
}

// DescribeAppSource 解析一个应用源的绑定:实例记录读回 + 密封凭据引用 +
// 原始数据根 + external 依赖(§6.14 的「版本匹配门」输入侧)。任何一件
// 解析不出 = typed 拒绝(诚实缺席,绝不折成空绑定继续)。
func (w nasdAppSource) DescribeAppSource(ctx context.Context, kind, appUID string) (protection.AppSourceBinding, error) {
	switch kind {
	case protection.AppSourceKindJellyfin:
		return w.describeJellyfin(ctx, kind, appUID)
	case protection.AppSourceKindImmich:
		return w.describeImmich(ctx, kind, appUID)
	default:
		return protection.AppSourceBinding{}, errs.E(errs.CodeSchemaInvalid,
			"nasd: app source kind is outside the vocabulary", "kind", kind)
	}
}

// appRowOf 读回应用行并钉运行前提:行在场(typed NOT_FOUND)、Active
// (卸载中的应用没有可保护的运行面)、DataDir 是绝对宿主路径(原始数
// 据根的记录事实,空/相对 = 记录缺损,typed 拒绝不猜)。
func (w nasdAppSource) appRowOf(ctx context.Context, kind, appUID string) (apps.App, error) {
	app, err := w.appsvc.GetApp(ctx, appUID)
	if err != nil {
		return apps.App{}, err
	}
	if app.Status != apps.StatusActive {
		return apps.App{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("the %s app instance is %s; backup requires an Active app", kind, app.Status),
			"appUid", appUID, "status", app.Status)
	}
	if app.DataDir == "" || !filepath.IsAbs(app.DataDir) {
		return apps.App{}, errs.E(errs.CodeSchemaInvalid,
			"the app row does not record an absolute data dir; the raw data root is unresolvable",
			"appUid", appUID, "dataDir", app.DataDir)
	}
	return app, nil
}

// credentialRefs 是实例行的密封凭据引用投影(引用过面,明文永不出)。
func credentialRefs(mgmtRef, bootRef, mgmtPurpose, bootPurpose string) []protection.AppCredentialRef {
	refs := make([]protection.AppCredentialRef, 0, 2)
	if mgmtRef != "" {
		refs = append(refs, protection.AppCredentialRef{Purpose: mgmtPurpose, Ref: mgmtRef})
	}
	if bootRef != "" {
		refs = append(refs, protection.AppCredentialRef{Purpose: bootPurpose, Ref: bootRef})
	}
	return refs
}

func (w nasdAppSource) describeJellyfin(ctx context.Context, kind, appUID string) (protection.AppSourceBinding, error) {
	app, err := w.appRowOf(ctx, kind, appUID)
	if err != nil {
		return protection.AppSourceBinding{}, err
	}
	st, err := w.jfStore.GetInstance(ctx, appUID)
	if err != nil {
		return protection.AppSourceBinding{}, err // typed NOT_FOUND 逐字(mapping_missing)
	}
	external, err := w.jellyfinExternalLibraries(ctx, appUID)
	if err != nil {
		return protection.AppSourceBinding{}, err
	}
	return protection.AppSourceBinding{
		Kind:              kind,
		AppUID:            appUID,
		BackendInstanceID: st.BackendInstanceID,
		BackendVersion:    st.BackendVersion,
		SupportedContract: st.SupportedContract,
		CredentialRefs: credentialRefs(st.ManagementSecretRef, st.BootstrapSecretRef,
			jellyfinint.PurposeManagement, jellyfinint.PurposeBootstrap),
		RawDataSource: app.DataDir,
		External:      external,
	}, nil
}

func (w nasdAppSource) describeImmich(ctx context.Context, kind, appUID string) (protection.AppSourceBinding, error) {
	app, err := w.appRowOf(ctx, kind, appUID)
	if err != nil {
		return protection.AppSourceBinding{}, err
	}
	st, err := w.imStore.GetInstance(ctx, appUID)
	if err != nil {
		return protection.AppSourceBinding{}, err // typed NOT_FOUND 逐字(mapping_missing)
	}
	// external 恒空:External Library 声明只有 compose 记录面(文件头
	// 「卷绑定解析」段的诚实边界;不解析 compose,不猜)。
	return protection.AppSourceBinding{
		Kind:              kind,
		AppUID:            appUID,
		BackendInstanceID: st.BackendInstanceID,
		BackendVersion:    st.BackendVersion,
		SupportedContract: st.SupportedContract,
		CredentialRefs: credentialRefs(st.ManagementSecretRef, st.BootstrapSecretRef,
			immichint.PurposeManagement, immichint.PurposeBootstrap),
		RawDataSource: app.DataDir,
	}, nil
}

// jellyfinExternalLibraries 解析 jellyfin 库绑定引用的 Shared Folder 宿
// 主路径(§6.14 末步 external 依赖的声明事实):库绑定行是产品记录面
// (MediaCreateLibrary 落),Shared Folder 宿主路径 = 所属空间的
// space_bindings 挂载根锚 + 空间内相对路径(delete_guard/overview 的
// 同源锚 join)。锚缺席/共享已墓碑 = 声明事实不可解,typed 拒绝(依赖
// 记录缺损不是「无依赖」,绝不静默当零依赖)。
func (w nasdAppSource) jellyfinExternalLibraries(ctx context.Context, appUID string) ([]protection.AppExternalDependency, error) {
	bindings, err := w.jfStore.ListLibraryBindings(ctx, appUID)
	if err != nil {
		return nil, err
	}
	seen := map[string]bool{}
	ids := make([]string, 0, len(bindings))
	for _, b := range bindings {
		for _, id := range b.SharedFolders {
			if id == "" || seen[id] {
				continue
			}
			seen[id] = true
			ids = append(ids, id)
		}
	}
	sort.Strings(ids) // 确定性顺序(绑定行序不承诺)
	if len(ids) == 0 {
		return nil, nil
	}
	bindingsBySpace, err := storage.ListBindings(ctx, w.db)
	if err != nil {
		return nil, err
	}
	out := make([]protection.AppExternalDependency, 0, len(ids))
	for _, id := range ids {
		folder, err := sharing.GetFolder(ctx, w.db, id)
		if err != nil {
			// 库绑定引用的共享已不可寻(墓碑外的缺席 = 记录悬空):
			// typed 拒绝,依赖状态无法在不存在的行上观察。
			return nil, errs.E(errs.CodeDependencyBlocked,
				"the jellyfin library binding references a shared folder that is not resolvable; resolve the library binding first",
				"sharedFolder", id, "cause", err.Error())
		}
		if folder.Status != sharing.FolderActive {
			return nil, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("the jellyfin library binding references a %s shared folder (tombstone); resolve the library binding first", folder.Status),
				"sharedFolder", id, "status", folder.Status)
		}
		anchor := ""
		for _, b := range bindingsBySpace {
			if b.SpaceUID == folder.SpaceUID {
				anchor = b.Path
				break
			}
		}
		if anchor == "" {
			return nil, errs.E(errs.CodeNotFound,
				"the external dependency's space carries no bound mount root; its protection state is unobservable",
				"sharedFolder", id, "spaceUid", folder.SpaceUID)
		}
		out = append(out, protection.AppExternalDependency{
			Name:  folder.Name,
			Paths: []string{filepath.Join(anchor, folder.Path)},
		})
	}
	return out, nil
}

// ExportAppBackup 执行应用后端支持的停写/导出,返回前以集成的读回面证
// 实产物在场(端口契约:回执不自证)。上游互斥(jellyfin 扫描运行中)
// 等 typed 词逐字透传;结局不可证明包 protection.ErrUncertain。
func (w nasdAppSource) ExportAppBackup(ctx context.Context, kind, appUID string) (protection.AppBackupArtifact, error) {
	switch kind {
	case protection.AppSourceKindJellyfin:
		return w.exportJellyfin(ctx, appUID)
	case protection.AppSourceKindImmich:
		return w.exportImmich(ctx, appUID)
	default:
		return protection.AppBackupArtifact{}, errs.E(errs.CodeSchemaInvalid,
			"nasd: app source kind is outside the vocabulary", "kind", kind)
	}
}

// exportJellyfin 是 §5.11 的导出腿:控制面动词(管理 key;sessionID 参
// 数被 Service 忽略——service_media.go 头注「本面供 apps/管理装配消
// 费」)+ BackupManifest 读回(写后必观察)+ 版本事实取读回条目逐字。
func (w nasdAppSource) exportJellyfin(ctx context.Context, appUID string) (protection.AppBackupArtifact, error) {
	if _, err := w.jfStore.GetInstance(ctx, appUID); err != nil {
		return protection.AppBackupArtifact{}, err // typed NOT_FOUND 逐字
	}
	// 唯一性门:控制面动词按「恰好一个已登记实例」解析(resolveInstance
	// 语义);不唯一时导出无法钉到请求的 uid,typed 拒绝不猜。
	instances, err := w.jfStore.ListInstances(ctx)
	if err != nil {
		return protection.AppBackupArtifact{}, err
	}
	if len(instances) != 1 {
		return protection.AppBackupArtifact{}, errs.E(errs.CodeAlreadyExists,
			"the jellyfin backup control verbs resolve exactly one registered instance; refusing an ambiguous export",
			"registered", fmt.Sprint(len(instances)), "appUid", appUID)
	}
	entry, err := w.jf.BackupCreate(ctx, jellyfinint.SessionAuth{}) // 控制面动词:无数据面会话(service_media.go 头注)
	if err != nil {
		// 上游应答了但没给出归档路径(operation_uncertain):归档在不在
		// 上游数据面不可证明——UNCERTAIN,不是失败(三态纪律)。
		if errs.Is(err, errs.CodeOperationUncertain) {
			return protection.AppBackupArtifact{},
				fmt.Errorf("jellyfin backup creation outcome cannot be proven: %w", protection.ErrUncertain)
		}
		return protection.AppBackupArtifact{}, err // 扫描互斥等 typed 词逐字透传
	}
	// 写后必观察(原则 1):200 不自证,归档自己的清单读回才是事实。
	manifest, err := w.jf.BackupManifest(ctx, jellyfinint.SessionAuth{}, entry.Path)
	if err != nil {
		return protection.AppBackupArtifact{}, fmt.Errorf("jellyfin backup read-back: %w", err)
	}
	if manifest.Path != entry.Path {
		return protection.AppBackupArtifact{}, errs.E(errs.CodeDependencyBlocked,
			"jellyfin backup read-back answered a different archive; the created artifact is not observed",
			"created", entry.Path, "observed", manifest.Path)
	}
	if manifest.ServerVersion == "" {
		return protection.AppBackupArtifact{}, errs.E(errs.CodeDependencyBlocked,
			"jellyfin backup read-back carries no server version; the artifact version fact is unprovable",
			"path", manifest.Path)
	}
	receipt, err := jsonx.CanonicalJSON(manifest)
	if err != nil {
		return protection.AppBackupArtifact{}, errs.E(errs.CodeInternal,
			"nasd: jellyfin backup receipt is not renderable", "cause", err.Error())
	}
	return protection.AppBackupArtifact{
		Ref:     manifest.Path,
		Version: manifest.ServerVersion,
		Receipt: string(receipt),
	}, nil
}

// exportImmich 是 §6.14 的导出腿:管理面原语(x-api-key 经 identity
// secret store 开启,明文只在本函数内)→ 入队 → 轮询清单至清单外的新
// 备份在场(写后必观察)→ 导出窗口内的 ServerVersion 探测(产物 DTO
// 不带版本,immich.md §6.14)。
func (w nasdAppSource) exportImmich(ctx context.Context, appUID string) (protection.AppBackupArtifact, error) {
	st, err := w.imStore.GetInstance(ctx, appUID)
	if err != nil {
		return protection.AppBackupArtifact{}, err // typed NOT_FOUND 逐字
	}
	keyRaw, err := identity.OpenSecret(ctx, w.db, w.mk, st.ManagementSecretRef, immichint.PurposeManagement)
	if err != nil {
		return protection.AppBackupArtifact{}, err
	}
	baseURL, client, err := w.imBaseURL(ctx, appUID)
	if err != nil {
		return protection.AppBackupArtifact{}, err
	}
	key := string(keyRaw)

	// 入队前的清单快照:「本轮导出」的产物 = 快照之外的新文件(上游无
	// 导出回执凭据,唯一可钉的在场判据)。
	before, err := immich.ListDatabaseBackups(ctx, client, baseURL, key)
	if err != nil {
		return protection.AppBackupArtifact{}, fmt.Errorf("immich backup list before enqueue: %w", err)
	}
	prior := make(map[string]bool, len(before))
	for _, b := range before {
		prior[b.Filename] = true
	}
	// 204 = 已入队,完成与否以下一轮列表为准(backup.go 头注逐字)。
	if err := immich.CreateDatabaseBackup(ctx, client, baseURL, key); err != nil {
		return protection.AppBackupArtifact{}, fmt.Errorf("immich backup enqueue: %w", err)
	}

	deadline := time.Now().Add(w.pollWindow)
	var observed *immich.DatabaseBackup
	for {
		backups, listErr := immich.ListDatabaseBackups(ctx, client, baseURL, key)
		if listErr == nil {
			for i := range backups {
				b := backups[i]
				if b.Filesize > 0 && !prior[b.Filename] {
					observed = &b
					break
				}
			}
		}
		if observed != nil {
			break
		}
		if ctx.Err() != nil || time.Now().After(deadline) {
			// 入队已被上游接受而盘面在场未被观察到:导出结局不可证明
			// (可能仍在进行)——UNCERTAIN,绝不折叠成伪终态。
			return protection.AppBackupArtifact{},
				fmt.Errorf("immich database backup never appeared within the observation window (enqueue was accepted); the export outcome cannot be proven: %w", protection.ErrUncertain)
		}
		if !sleepContext(ctx, w.pollInterval) {
			return protection.AppBackupArtifact{},
				fmt.Errorf("immich database backup observation interrupted: %w", protection.ErrUncertain)
		}
	}

	// 版本事实 = 导出窗口内的 ServerVersion 探测(逐字;版本匹配门的
	// 一侧由域与登记行比对)。
	v, err := immich.ServerVersion(ctx, client, baseURL)
	if err != nil {
		return protection.AppBackupArtifact{}, fmt.Errorf("immich backup version probe: %w", err)
	}
	receipt, err := jsonx.CanonicalJSON(*observed)
	if err != nil {
		return protection.AppBackupArtifact{}, errs.E(errs.CodeInternal,
			"nasd: immich backup receipt is not renderable", "cause", err.Error())
	}
	return protection.AppBackupArtifact{
		Ref:     observed.Filename,
		Version: v.String(),
		Receipt: string(receipt),
	}, nil
}

// sleepContext 睡一个间隔或直到 ctx 结束;false = ctx 已结束。
func sleepContext(ctx context.Context, d time.Duration) bool {
	timer := time.NewTimer(d)
	defer timer.Stop()
	select {
	case <-ctx.Done():
		return false
	case <-timer.C:
		return true
	}
}
