package contentcore

// content_wiring.go — 内容索引/全文搜索面的装配接线(naslo-d9x.7;
// architecture.md §6.3「索引按目录开启…查询、摘要、缩略图和下载均按当前
// 权限检查;索引记录不授予文件访问权」)。域 internal/domain/content 与传输
// 面 internal/api/search.go 均已收口(40fccc6),本文件只做组合根的三件事:
//
//  1. 构造:content.NewService over 既有控制库 + 视根只读消费面。三个
//     端口在本组合根闭合(域不 import sharing/storage/audit,archtest 规则
//     (a)):contentFolderRoots 用 sharing 行解析 folder → 真实目录;
//     contentAuthorizer
//     以 files.read 词汇跑与 filesAuthorizer(wiring.go)同构的 fail-closed
//     判定链(词汇门 → 主体门 → principals 行门 → 授权行根门(naslo-gbbi)
//     → faccessat 内核读腿);domainAuditEmitter(audit_wiring.go,naslo-9v42)
//     把搜索管理审计事实投到 audit.AppendTx。
//  2. 传输面:api.NewSearchService(SearchSurface 适配器逐字段搬运,typed
//     拒绝逐字透传),/api/v1/search 族路由挂进 /api/v1 门内
//     (internal/api/search.go 文件头交接注记;RunPass 不落路由——它是
//     cmd 装配的后台循环驱动,见该文件头「不投影的域面」)。
//  3. 周期扫描循环:contentScanLoop 接 Assembly.Start 的观察循环组
//     (notifyWorkerLoop/uploadSweepLoop 同段姿势:有界 ticker、typed 失败
//     记日志不停摆、ctx 取消即退)。
//
// 组合根纪律:本文件只组装、只翻译类型,不承载域语义——启用登记的锚归一、
// 扫描窗口、FTS 词转义、逐候选授权的裁决全在域,本文件零复制。

import (
	"context"
	"log"
	"path"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/content"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/platform/faccess"
	"naslo/internal/sqlite"
)

// 编译期端口钉:四个适配器是域/传输面消费者小接口的结构性满足——若任一
// 端口改形,编译即红而不是装配静默漂移(wiring.go 同款纪律)。
var (
	_ content.FolderRoots = contentFolderRoots{}
	_ content.Authorizer  = contentAuthorizer{}
	_ api.SearchSurface   = searchSurface{}
	// naslo-d9x.8:预览/缩略图传输面跑在域引擎上。naslo-cqq9:files 读面
	// 的逐请求授权门是 wiring.go 的 filesReadAuthorizer(判定词形带
	// rootID,shf-* 根接授权行)——contentAuthorizer 满足的是内容搜索面的
	// content.Authorizer 词形(单一视根锚),自 naslo-4dt 起已不注入
	// files 读面,对根感知词形的 api.FilesReadAuthorizer 编译钉在此摘除。
	// naslo-gbbi:检索面按候选归属根接 authorizeSharedFolderGrantRead
	// (cqq9 落地的授权行判定链),与 files 读面同一求值器同一拒绝语义。
	_ api.PreviewSurface = previewSurface{}
)

// newContentAssembly 构造内容索引域服务与其搜索传输面。生产装配的唯一
// 入口(newAssembly 调用);Config 走域缺省(资源上限已由域测试钉死,
// 装配不另立第二套数值)。
func newContentAssembly(db *sqlite.DB, viewRoot string, sessions *auth.SessionStore, creds *auth.Store) (*api.SearchService, *content.Service, error) {
	svc, err := content.NewService(db,
		contentFolderRoots{db: db, viewRoot: viewRoot},
		contentAuthorizer{db: db, creds: creds, viewRoot: viewRoot},
		// 审计发射接缝（naslo-9v42，archtest 规则 (a)）：content 域声明
		// SearchAuditEvent 与词表字面量，audit.AppendTx 作为注入实现在
		// audit_wiring.go。
		domainAuditEmitter{},
		content.Config{})
	if err != nil {
		return nil, nil, err
	}
	searchSvc, err := api.NewSearchService(api.SearchDeps{
		Surface:  searchSurface{svc: svc, roots: contentFolderRoots{db: db, viewRoot: viewRoot}},
		Sessions: sessionResolverAdapter{Sessions: sessions, Creds: creds},
		// naslo-pkod:目录级索引启停/重建归 NAS Admin,当前角色逐次读;
		// Query 的逐候选 files.read 授权继续由内容域判定。
		Authorize: func(p api.SessionPrincipal) error {
			role, ok, err := identity.PrincipalRole(context.Background(), db, p.UID)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"search: index management requires the admin role", "principal", p.UID)
			}
			return nil
		},
	})
	if err != nil {
		return nil, nil, err
	}
	return searchSvc, svc, nil
}

// --- content.FolderRoots(folder → 真实目录,sharing 事实) -------------------

// contentFolderRoots 用 sharing 域的事实解析 folder → 真实目录:共享目录
// 行的 Path 是空间视图根内的 canonical 相对路径(NormalizePath 落库:无
// ".."、无保留前缀),而存储导入面落地前全部空间共用唯一视根
// (ViewRootDirName,wiring.go 既定落点)——解析即 filepath.Join(viewRoot,
// folder.Path)。存储导入域接管根集合时只换本适配器(wiring.go
// ViewRootDirName 注释的「届时只换装配」),域不变。
//
// 墓碑裁决:Deleted 行是名字保留、路径释放的墓碑(sharing.DeleteFolder),
// 没有可索引的活目录——typed NOT_FOUND 拒绝,pass 把它记为该 folder 的
// per-folder 失败并继续(诚实留痕,不静默跳过、不猜路径)。未知 folder
// 的 typed NOT_FOUND 逐字透传。
type contentFolderRoots struct {
	db       *sqlite.DB
	viewRoot string
}

func (r contentFolderRoots) ResolveFolderRoot(ctx context.Context, folderUID string) (string, error) {
	f, err := sharing.GetFolder(ctx, r.db, folderUID)
	if err != nil {
		return "", err
	}
	if f.Status != sharing.FolderActive {
		return "", errs.E(errs.CodeNotFound,
			"content: folder is not active; it has no live directory to index",
			"folderUid", folderUID, "status", f.Status)
	}
	return filepath.Join(r.viewRoot, filepath.FromSlash(f.Path)), nil
}

// --- content.Authorizer(查询侧逐候选授权,files.read 词汇) ------------------

// contentAuthorizer 以 content.ActionRead(files.read)为唯一词汇跑
// fail-closed 判定链(naslo-oivm.2 重锚):
//  1. 词汇门:只有 files.read;缺词恒拒(content/service.go 的装配需求
//     注记:缺词的 authorizer 恒拒 → 查询恒空,fail-closed);
//  2. 主体门:auth 文件 store 可解析(身份事实);
//  3. 行门:控制面 principals 行存在且 ACTIVE(§6.1,DB 行是生命周期
//     权威,逐次读不缓存);
//  4. 根门(naslo-gbbi):候选归属的共享目录按授权行求权——启用契约钉死
//     锚 == sharing 行 canonical 路径,候选 joined 路径对 ACTIVE folder
//     的最长 canonical 前缀即归属根;归属根接 cqq9 落地的
//     authorizeSharedFolderGrantRead(admin 不收窄 → deny 优先、无行=拒)。
//     §6.2「登录成功、主体有效或路径位于已登记根中,均不能单独证明本次
//     访问已获授权」——faccessat 以 nasd 进程实测,不读授权行时经 NAS
//     写入的共享目录内容对无行用户可被检索命中(naslo-cqq9 同族缺口,
//     换了一个面);无归属/归属歧义/任何读失败与「未授权」同形拒绝,
//     不泄露目录存在性;
//  5. 内核腿:files.read 是「读意图且对象必须存在」——faccessat 三值问询,
//     ProvenYes 放行、ProvenNo 是已证实的无、Unknown(含 ENOENT:索引里
//     有而文件已不在)fail-closed 拒绝。这是「索引记录不授予文件访问权」
//     的装配兑现:快照滞后窗口内的已删文件在查询侧拿不到命中。授权行
//     根门在前、内核腿在后:产品授权层先答,内核存在性后证,两腿证据
//     互不冒充。
//
// 词表纪律:本词表是 content.Authorizer 端口的(单一动作),与
// filesAuthorizer.filesActions(批操作/回收站族)是两个端口的两张表,
// 不共表、不同步混注——「files.read 缺词恒拒」的裁决只认本表。
type contentAuthorizer struct {
	db    *sqlite.DB
	creds *auth.Store
	// viewRoot 是内核腿的解析根(与 filesAuthorizer.viewRoot 同一根:
	// OpenRoot 钉扎的视根;授权轴 = 锚连接后的视根相对路径)。
	viewRoot string
}

func (a contentAuthorizer) Authorize(ctx context.Context, principal, action, rel string) error {
	if principal == "" || action != content.ActionRead {
		return errs.E(errs.CodePermissionDenied,
			"nasd: content search authorization refused", "action", action)
	}
	// naslo-avp:LookupUID 是 DB 触达读,三返——读失败与未命中同样
	// fail-closed 拒(wiring.go filesAuthorizer 同款)。
	if _, ok, err := a.creds.LookupUID(ctx, principal); err != nil || !ok {
		return errs.E(errs.CodePermissionDenied,
			"nasd: content search authorization refused", "principal", principal)
	}
	p, err := identity.GetPrincipal(ctx, a.db, principal)
	if err != nil || p.State != identity.StateActive {
		return errs.E(errs.CodePermissionDenied,
			"nasd: content search authorization refused", "principal", principal)
	}
	if rel != "" {
		// Storage 门(naslo-oivm.2):gbbi 的 folder grant 链退役——候选归属
		// Storage(bindings 最长前缀,平局不猜)按 EffectiveStorageRW 判权,
		// 与 files 读面同一事实源同一求值器(§5.1)。逐候选逐次读
		// (§6.1 不缓存):归属解析一次 ListFolders/ListBindings,归属
		// Storage 上 AuthorizeStorageRW 一次。
		spaceUID, ok, err := a.resolveCandidateStorage(ctx, rel)
		if err != nil || !ok {
			return errs.E(errs.CodePermissionDenied,
				"nasd: content search authorization refused (candidate resolves to no addressable storage)",
				"principal", principal, "path", rel)
		}
		if err := storage.AuthorizeStorageRW(ctx, a.db, principal, spaceUID); err != nil {
			return err
		}
		abs := filepath.Join(a.viewRoot, filepath.FromSlash(rel))
		verdict, detail := faccess.Access(abs, faccess.ModeRead)
		switch verdict {
		case faccess.ProvenYes:
			// 内核以本进程有效凭据实测放行(有,具证)。
		case faccess.ProvenNo:
			return errs.E(errs.CodePermissionDenied,
				"nasd: content search authorization refused (the kernel denies the access)",
				"action", action, "path", rel)
		default:
			// Unknown:证据通道没产结果(ENOENT/ELOOP/EIO…),整层不判
			// 定——fail-closed 拒绝,errno 文本进 detail(三态不互相冒充)。
			return errs.E(errs.CodePermissionDenied,
				"nasd: content search authorization could not obtain a kernel verdict (fail-closed)",
				"action", action, "path", rel, "detail", detail)
		}
	}
	return nil
}

// resolveCandidateStorage 把候选的视根相对 joined 路径解析到归属的
// Storage(naslo-oivm.2;resolveCandidateFolder 的 gbbi 形状退役)。两段
// 归属,事实与判定:
//  1. 候选 → 归属 ACTIVE 共享目录(沿用原最长 canonical 前缀判定:启用
//     契约钉死锚 == sharing 行 canonical 路径,域以 join(锚, 候选 rel) 调
//     本判定;只认 ACTIVE 行,墓碑(路径释放)与未注册路径同形「无归属」;
//     最长前缀唯一归属,两条 ACTIVE 行同路径(创建准入按 backing 挡重叠,
//     同长同径只剩库内损坏一种来路)归属判不了 → ok=false,不猜一边);
//  2. 候选 → 归属 Storage(bindings 最长前缀):候选宿主位置 = 目录所在
//     空间的绑定挂载根 + joined 路径(锚==sharing 行 canonical 路径,是
//     绑定根相对形),全部非空绑定路径中含该宿主位置的最深者为归属
//     Storage——嵌套 Storage(§5.1「可任意嵌套」)落在目录之内时,子树
//     内的候选归属最深一层:子级授权不向上传播,判浅了会误拒仅授权
//     子级的主体。相等路径的两条绑定(同路径两空间分不出父子)归属判
//     不了 → ok=false,平局不猜沿用。目录所在空间无绑定/空路径 → 候选
//     没有可寻址宿主位置,ok=false。
//
// 读失败 typed 上抛(fail-closed),与「未授权」同收拒绝答案。
func (a contentAuthorizer) resolveCandidateStorage(ctx context.Context, rel string) (string, bool, error) {
	folders, err := sharing.ListFolders(ctx, a.db)
	if err != nil {
		return "", false, err
	}
	var bestFolder sharing.Folder
	bestPath := ""
	found, tie := false, false
	for _, f := range folders {
		if f.Status != sharing.FolderActive {
			continue
		}
		if f.Path != rel && !strings.HasPrefix(rel, f.Path+"/") {
			continue
		}
		switch {
		case !found || len(f.Path) > len(bestPath):
			bestFolder, bestPath, found, tie = f, f.Path, true, false
		case len(f.Path) == len(bestPath):
			tie = true // 同长同径的第二条 ACTIVE 行:归属歧义,不猜。
		}
	}
	if tie || !found {
		return "", false, nil
	}
	binding, err := storage.GetBinding(ctx, a.db, bestFolder.SpaceUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return "", false, nil // 无绑定:候选没有可寻址宿主位置(同缺席事实)
		}
		return "", false, err
	}
	hostRoot := strings.TrimSpace(binding.Path)
	if hostRoot == "" {
		return "", false, nil
	}
	// 候选宿主位置:绑定挂载根 + joined(锚是绑定根相对形)。
	hostDir := filepath.Clean(filepath.Join(hostRoot, filepath.FromSlash(rel)))
	bindings, err := storage.ListBindings(ctx, a.db)
	if err != nil {
		return "", false, err
	}
	spaceUID, deepest := "", ""
	tie = false
	for _, b := range bindings {
		p := strings.TrimSpace(b.Path)
		if p == "" {
			continue
		}
		p = filepath.Clean(p)
		if p != hostDir && !strings.HasPrefix(hostDir, p+string(filepath.Separator)) {
			continue
		}
		switch {
		case deepest == "" || len(p) > len(deepest):
			spaceUID, deepest, tie = b.SpaceUID, p, false
		case len(p) == len(deepest):
			tie = true // 相等路径的两条绑定:同路径分不出父子,归属歧义不猜。
		}
	}
	if tie {
		return "", false, nil
	}
	return spaceUID, spaceUID != "", nil
}

// --- api.PreviewSurface(域引擎 → 传输面投影,naslo-d9x.8) -------------------

// newPreviewEngine 构造预览/缩略图引擎(naslo-d9x.8):纯内存内容变换,
// Config 走域缺省(资源上限已由域测试钉死,装配不另立第二套数值)。
// VideoPreview 留 false:本构建没有宿主视频能力探测缝(无 ffmpeg 集成),
// 能力应答如实报"不支持",前端不显示视频入口;探测缝落地时在装配处
// 置位,域与传输面不变。
func newPreviewEngine() (*content.PreviewEngine, error) {
	return content.NewPreviewEngine(content.PreviewConfig{})
}

// previewSurface 实现 api.PreviewSurface:域 PreviewEngine 四动词的逐字段
// 投影(能力应答、分类、缩略图、文本抽样),typed 拒绝逐字透传。
type previewSurface struct {
	engine *content.PreviewEngine
}

func (p previewSurface) Capabilities() api.PreviewCapabilities {
	c := p.engine.Capabilities()
	return api.PreviewCapabilities{
		Preview:   api.PreviewKindCaps{Image: c.ImagePreview, Text: c.TextPreview, Video: c.VideoPreview},
		Thumbnail: api.ThumbnailKindCaps{Image: c.ImageThumbnail},
		Limits: api.PreviewLimits{
			MaxPreviewBytes:         c.MaxPreviewBytes,
			MaxTextSampleBytes:      c.MaxTextSampleBytes,
			MaxThumbnailSourceBytes: c.MaxThumbnailSourceBytes,
		},
	}
}

func (p previewSurface) Classify(ctx context.Context, src api.PreviewSource) (api.PreviewKind, string, error) {
	kind, mime, err := p.engine.Classify(ctx, content.PreviewSource{Size: src.Size, ReadAt: src.ReadAt})
	if err != nil {
		return "", "", err
	}
	return api.PreviewKind(kind), mime, nil
}

func (p previewSurface) Thumbnail(ctx context.Context, src api.PreviewSource) ([]byte, error) {
	return p.engine.Thumbnail(ctx, content.PreviewSource{Size: src.Size, ReadAt: src.ReadAt})
}

func (p previewSurface) TextSample(ctx context.Context, src api.PreviewSource) ([]byte, error) {
	return p.engine.TextSample(ctx, content.PreviewSource{Size: src.Size, ReadAt: src.ReadAt})
}

// --- api.SearchSurface(域面 → 传输面投影) -----------------------------------

// searchSurface 实现 api.SearchSurface(internal/api/search.go 文件头的
// 「装配适配器逐字段搬运」):五个域动词逐字透传,视图逐字段投影,typed
// 拒绝零改写。
//
// 操作者契约(anchorRel)的机械强制(naslo-pdwn4):启用请求的 anchorRel
// 是该 folder 的视根相对锚,必须与 sharing 行的 canonical 路径一致(与
// 回收站策略同一契约;锚改变需重新启用,域重新钉锚)。此前该契约只有
// 注释陈述——锚错填为另一 folder 的路径且该路径下存在同 rel 名文件时,
// joined 路径可通过 Storage 授权+faccessat,folder A 文件的正文 snippet
// 对只授权 B 的主体可见(deny→allow 窗口);组合根在此逐字比对
// sharing 行 Path,不一致 typed 拒绝,不再依赖操作者自觉。扫描根永远按
// sharing 行解析(contentFolderRoots)。
type searchSurface struct {
	svc   *content.Service
	roots contentFolderRoots
}

func (s searchSurface) EnablePolicy(ctx context.Context, actor, folderUID, spaceUID, anchorRel string) error {
	f, err := sharing.GetFolder(ctx, s.roots.db, folderUID)
	if err != nil {
		return err
	}
	if path.Clean("/"+anchorRel) != path.Clean("/"+f.Path) {
		return errs.E(errs.CodeSchemaInvalid,
			"content: the enable anchor must equal the folder's canonical path (the operator contract is enforced, not assumed)",
			"folderUid", folderUID, "anchorRel", anchorRel, "canonicalPath", f.Path)
	}
	return s.svc.EnableIndex(ctx, folderUID, spaceUID, anchorRel, actor)
}

func (s searchSurface) DisablePolicy(ctx context.Context, actor, folderUID string) error {
	return s.svc.DisableIndex(ctx, folderUID, actor)
}

func (s searchSurface) Query(ctx context.Context, principal, raw string, folderUIDs []string, limit int) (api.SearchResultView, error) {
	res, err := s.svc.Search(ctx, content.Query{
		Principal:  principal,
		Raw:        raw,
		FolderUIDs: folderUIDs,
		Limit:      limit,
	})
	if err != nil {
		return api.SearchResultView{}, err
	}
	return projectSearchResult(res), nil
}

func (s searchSurface) Reindex(ctx context.Context, actor, folderUID string) (api.SearchReindexView, error) {
	rep, err := s.svc.Reindex(ctx, folderUID, actor)
	if err != nil {
		return api.SearchReindexView{}, err
	}
	out := api.SearchReindexView{Folders: make([]api.SearchFolderPassView, 0, len(rep.Folders)), AuditWarning: rep.AuditWarning}
	for _, fp := range rep.Folders {
		out.Folders = append(out.Folders, api.SearchFolderPassView{
			FolderUID:       fp.FolderUID,
			Indexed:         fp.Indexed,
			Unchanged:       fp.Unchanged,
			SkippedType:     fp.SkippedType,
			SkippedOversize: fp.SkippedOversize,
			Removed:         fp.Removed,
			Swept:           fp.Swept,
			WindowExhausted: fp.WindowExhausted,
			WalkCapped:      fp.WalkCapped,
			Error:           fp.Error,
		})
	}
	return out, nil
}

// projectSearchResult 是域 SearchResult → api.SearchResultView 的逐字段
// 投影(命中列表、DeniedCount/CandidatesExamined/Limited 的诚实计数原样
// 搬运——资源上限与授权过滤的可见面,投影不复算;FolderPath/Anchored 是
// 域折算的锚路径,逐字搬运,naslo-rc2 ①)。
func projectSearchResult(res content.SearchResult) api.SearchResultView {
	hits := make([]api.SearchHitView, 0, len(res.Hits))
	for _, h := range res.Hits {
		hits = append(hits, api.SearchHitView{
			FolderUID:  h.FolderUID,
			Rel:        h.Rel,
			Snippet:    h.Snippet,
			FolderPath: h.FolderPath,
			Anchored:   h.Anchored,
		})
	}
	return api.SearchResultView{
		Hits:               hits,
		DeniedCount:        res.DeniedCount,
		CandidatesExamined: res.CandidatesExamined,
		Limited:            res.Limited,
	}
}

// --- 周期扫描循环(Start 观察循环组的第四个成员) -----------------------------

// contentScanInterval 是内容索引周期扫描的有界轮询间隔(naslo-d9x.7 接线;
// 域 doc.go 裁决 3:files 域没有事件发布面,v1 形态是周期扫描,由 cmd 装配
// 的有界轮询循环驱动)。数值是配置裁决而非域语义:索引滞后上界 = 间隔 +
// 单 pass 时长;5min 让 §17「已索引文件」入口的陈旧窗口有界,又不至于对
// 文件树做 30s 级的反复走查(每 pass 成本由域窗口钉死,空登记 = 一条
// 索引查询的廉价探测)。
const contentScanInterval = 5 * time.Minute

// contentScanLoop 是内容索引周期扫描的生产驱动(naslo-d9x.7 接线):每
// tick 调一次 RunPass(增量 upsert + 完整走完树时的删除清腿)。
//
// 门控裁决(对照 naslo-d1a #18 的循环停摆判据「有消费者可观察的副作用才
// 值得轮询」):不设 HasRules 式第二层门——域没有导出策略探针,而空登记
// 的 RunPass 就是一条 enabled=1 的索引 SELECT,扫描本身即工作集探测
// (uploadSweepLoop 同款:廉价探测不设门);真正的目录级开关在域策略表
// (content_index_policies,无策略行/enabled=0 的 folder 不进 pass)。
//
// typed 失败纪律:enabledPolicies 读失败记日志留痕、不吞、不停摆(下一
// 拍可继续);per-folder 失败不冒泡——域把它记进报告的 Error 字段,本循
// 环逐 folder 留痕。索引有事实变化(Indexed/Removed>0)或窗口截断时留痕
// (写后必观察的日志面);无事的安静拍不刷日志。ctx 取消即退(循环组纪
// 律:Close 在 runner 之前等 loopsDone)。
func contentScanLoop(ctx context.Context, svc *content.Service, interval time.Duration) {
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		rep, err := svc.RunPass(ctx)
		if err != nil {
			log.Printf("nasd content scan: pass failed: %v", err)
			continue
		}
		logContentPass(rep)
	}
}

// logContentPass 把一轮 pass 的保留意见与事实变化逐 folder 留痕(报告顺序
// 即域 enabledPolicies 的 folder_uid 序,日志确定可 diff)。
func logContentPass(rep content.PassReport) {
	for _, fp := range rep.Folders {
		if fp.Error != "" {
			log.Printf("nasd content scan: folder %s pass kept a reservation: %s", fp.FolderUID, fp.Error)
			continue
		}
		if fp.Indexed > 0 || fp.Removed > 0 || fp.WindowExhausted {
			log.Printf("nasd content scan: folder %s indexed %d, removed %d, window exhausted %v",
				fp.FolderUID, fp.Indexed, fp.Removed, fp.WindowExhausted)
		}
	}
}
