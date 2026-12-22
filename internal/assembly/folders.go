package assembly

// folders.go — 共享目录事实面(Core /api/v1/roots/{uid}/folders 族)的
// 装配(naslo-cztn Phase 2,补 naslo-ujzr Phase 1 缺口;naslo-rmmf,GAP-02:
// 原 contentcore/folders_wiring.go 提升至本包,harness 与 contentd 共用
// 同一投影):api.RootsFoldersSurface 消费者小接口在本包闭合。写入全部走
// internal/domain/sharing 既有域函数,零裸 SQL:
//   - 创建:sharing.CreateFolder(空间存在性/路径重叠/名字唯一在域准入;
//     actor 的 share.create 域内不落审计——本面不经过 audited store,创建
//     事实经 folder 行本身与 GET 读回可观察);
//   - 更新:sharing.UpdateFolder(naslo-rmmf 补齐的 PUT 腿;域同事务完成
//     重叠校验/墓碑冻结/CAS 与写后读回);
//   - 删除:先做本面之上的引用预检(启用中的内容索引策略行 → typed
//     DEPENDENCY_BLOCKED;split 部署再加 Manager 台账跨库预检,见下),
//     再走 sharing.DeleteFolder(域守卫挡协议 binding/sync/backup/回收站;
//     share.delete 审计行随墓碑同事务)。
//
// 索引策略预检的归属裁决:sharing 域 delete_guard.go 把 content_index_
// policies 列为「记录在案、不阻塞的面」(策略是启用事实,不是数据引用;
// 墓碑 folder 的残留策略行归 content 域自己的清理路径)。本面的删除是
// Core-only 部署里 folder 的主要删除入口,而索引策略的唯一管理面
// (/api/v1/search)就在本进程——把「索引策略在用」作为本面的 fail-closed
// 预检,是装配层对「先解决上层引用再删除」(architecture.md §4.1)的
// 兑现,不是改写域守卫:域守卫继续对全部调用方保持其裁决。
//
// 跨库守卫腿(naslo-nqzj,2026-10-23 裁决;split 部署):Manager 库的
// share_bindings 台账行(folder_id 裸列引用 Core folder UID,naslo-lxg8)
// 是 Core 守卫看不见的引用面——Core 删除 folder 若不核对它,悬挂行会被
// 无声制造,而 Manager 渲染面(naslo-lxg8 落地的 fail-closed 兜底)对悬
// 挂行拒绝的是整份渲染输入:一条悬挂行毒化全部协议动词,直到该行被显式
// 删除。裁决 = 守卫腿:本面删除前经既有 Core→Manager 服务令牌通道
// (managerproxy.go 的身份契约)读 Manager 台账读面(GET
// /api/v1/sharing/folders/{uid}/bindings),任一行在场 → typed
// DEPENDENCY_BLOCKED 点名行(Enabled 与 Disabled 都算——停用不是移除,
// 域守卫同词);Manager 不可达/应答不可解析 → fail-closed 拒绝(SERVER_
// BUSY/INTERNAL——证据通道失效不是「无引用」,纪律 5;SERVER_BUSY 与代
// 理及 Manager→Core 通道的「上游暂不可用」同词同因);manager 接线缺席
// (nil)= Core-only 部署,Manager 库与台账本身不存在,预检腿缺席是可证
// 明的部署事实,不是降级。归属:跨进程核对是装配层能力,域守卫不增
// Manager 感知——与索引策略预检同一归属裁决。残余缝隙(Manager 挂接与
// Core 删除的并发窗,两库之间没有跨库事务)由 Manager 渲染兜底继续钉住
// (managercore TestManagerRenderRefusesDanglingLedgerRows)——两腿互补:
// 守卫腿关悬挂行的产生源,渲染兜底接竞态窗。
//
// 读回纪律(写后必观察):创建/更新应答是写后读回的行,不是内存构造;
// 归属核对(folder.SpaceUID == rootUID)在读回事实之上做。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"sort"
	"strings"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ManagerLedgerRef 是 split 部署的 Manager 台账预检对端寻址(BaseURL +
// 部署共享的服务令牌;与 contentcore.ManagerProxyWiring 同事实——装配层
// 自持形状,避免 assembly → contentcore 的反向依赖)。nil = Core-only:
// Manager 库与台账本身不存在,预检腿缺席是可证明的部署事实。
type ManagerLedgerRef struct {
	BaseURL *url.URL
	Token   string
}

// Manager 服务令牌通道的身份契约头(与 contentcore/managerproxy.go 及
// managercore/identity.go 同词钉:两侧各自持份常量,编译期不互依赖——
// 「同词」由各侧的钉子测试保证,漂移即鉴权失败而不是静默错配)。
const (
	managerLedgerServiceTokenHeader = "X-Naslo-Service-Token"
	managerLedgerActorUIDHeader     = "X-Naslo-Actor-UID"
	managerLedgerActorRoleHeader    = "X-Naslo-Actor-Role"
)

// 编译期端口钉:surface 是 api 消费者小接口的结构性满足——接口改形编译
// 即红,而不是装配静默漂移。
var _ api.RootsFoldersSurface = RootFoldersSurface{}

// RootFoldersSurface 实现 api.RootsFoldersSurface(sharing 域函数之上的投
// 影;索引策略预检见文件头)。Manager 是 split 部署的 Manager 台账预检
// 接线(跨库台账预检的对端寻址 + 服务令牌;nil = Core-only,预检腿缺席)。
type RootFoldersSurface struct {
	DB      *sqlite.DB
	Manager *ManagerLedgerRef
}

// ListRootFolders 列出该目录资源(空间)下的全部 Active folder。空间不
// 存在是 typed NOT_FOUND(与创建同一存在性事实;墓碑不进列表——名字复
// 用走重建路径,sharing 域裁决)。
func (s RootFoldersSurface) ListRootFolders(ctx context.Context, rootUID string) ([]api.FolderView, error) {
	if err := s.requireSpace(ctx, rootUID); err != nil {
		return nil, err
	}
	folders, err := sharing.ListFolders(ctx, s.DB)
	if err != nil {
		return nil, err
	}
	out := make([]api.FolderView, 0, len(folders))
	for _, f := range folders {
		if f.SpaceUID != rootUID {
			continue
		}
		out = append(out, ProjectFolder(f))
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Name != out[j].Name {
			return out[i].Name < out[j].Name
		}
		return out[i].UID < out[j].UID
	})
	return out, nil
}

// CreateRootFolder 创建 folder 并写后读回(写后必观察:应答是库内事实)。
// 空间存在性/路径重叠/名字唯一的准入单点在 sharing 域。产品位三元组
// 随请求整组落域(naslo-rmmf:Web 表单三格俱备,域 FolderSpec 同款缺省
// false)。
func (s RootFoldersSurface) CreateRootFolder(ctx context.Context, actor, rootUID string, req api.FolderCreateRequest) (api.FolderView, error) {
	if err := s.requireSpace(ctx, rootUID); err != nil {
		return api.FolderView{}, err
	}
	created, err := sharing.CreateFolder(ctx, s.DB, sharing.FolderSpec{
		Name:           req.Name,
		SpaceUID:       rootUID,
		Path:           req.Path,
		ReadOnly:       req.ReadOnly,
		ProtocolHidden: req.ProtocolHidden,
		UIHidden:       req.UIHidden,
	})
	if err != nil {
		return api.FolderView{}, err
	}
	// 写后读回:以库内行应答,不以构造值应答。
	persisted, err := sharing.GetFolder(ctx, s.DB, created.UID)
	if err != nil {
		return api.FolderView{}, err
	}
	return ProjectFolder(persisted), nil
}

// UpdateRootFolder 全量更新一个 Active folder 的产品元数据(改名/改路径/
// 改产品位三元组;naslo-rmmf 补齐的 PUT 腿——Manager 面 UpdateFolder 的
// UNSUPPORTED 拒词指向的本面路径)。归属核对先行(folder 不属于该 root
// 是 typed NOT_FOUND,不让更新动词在别人的资源上落笔),重叠校验/墓碑
// 冻结/CAS 与写后读回单点在 sharing 域(UpdateFolder 同事务读回实际行)。
func (s RootFoldersSurface) UpdateRootFolder(ctx context.Context, actor, rootUID, folderUID string, req api.FolderUpdateRequest, expectedVersion int64) (api.FolderView, error) {
	f, err := sharing.GetFolder(ctx, s.DB, folderUID)
	if err != nil {
		return api.FolderView{}, err
	}
	if f.SpaceUID != rootUID {
		return api.FolderView{}, errs.E(errs.CodeNotFound,
			fmt.Sprintf("folders: folder %s does not belong to root %s", folderUID, rootUID),
			"folderUid", folderUID, "rootUid", rootUID)
	}
	updated, err := sharing.UpdateFolder(ctx, s.DB, folderUID, sharing.FolderUpdateSpec{
		Name:           req.Name,
		Path:           req.Path,
		ReadOnly:       req.ReadOnly,
		ProtocolHidden: req.ProtocolHidden,
		UIHidden:       req.UIHidden,
	}, expectedVersion)
	if err != nil {
		return api.FolderView{}, err
	}
	return ProjectFolder(updated), nil
}

// DeleteRootFolder 删除 folder:索引策略引用预检(fail-closed)→ 跨库台
// 账预检(split 部署,本地引用之后——本地拒绝不依赖 Manager 在场)→ 域
// 守卫 + 墓碑 CAS(sharing.DeleteFolder,If-Match 乐观并发,share.delete
// 审计行随墓碑同事务)。folder 不属于该 root 是 typed NOT_FOUND(归属事
// 实,不让删除动词在别人的资源上落笔)。
func (s RootFoldersSurface) DeleteRootFolder(ctx context.Context, actor, rootUID, folderUID string, expectedVersion int64) error {
	f, err := sharing.GetFolder(ctx, s.DB, folderUID)
	if err != nil {
		return err
	}
	if f.SpaceUID != rootUID {
		return errs.E(errs.CodeNotFound,
			fmt.Sprintf("folders: folder %s does not belong to root %s", folderUID, rootUID),
			"folderUid", folderUID, "rootUid", rootUID)
	}
	if err := s.blockedByEnabledIndexPolicy(ctx, folderUID); err != nil {
		return err
	}
	if err := s.blockedByManagerLedger(ctx, actor, folderUID); err != nil {
		return err
	}
	return sharing.DeleteFolder(ctx, s.DB, folderUID, expectedVersion, actor)
}

// blockedByEnabledIndexPolicy 是删除的索引策略引用预检:该 folder 有
// enabled=1 的 content_index_policies 行 → typed DEPENDENCY_BLOCKED(先停
// 用索引再删除;禁用动词是显式的,不级联)。读失败 typed 上抛——证据通
// 道失效不是「无引用」(纪律 5)。
func (s RootFoldersSurface) blockedByEnabledIndexPolicy(ctx context.Context, folderUID string) error {
	var enabled bool
	err := s.DB.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetContentIndexPolicy(ctx, folderUID)
		if errors.Is(err, sql.ErrNoRows) {
			return nil
		}
		if err != nil {
			return fmt.Errorf("folders: load index policy for %s: %w", folderUID, err)
		}
		enabled = row.Enabled == 1
		return nil
	})
	if err != nil {
		return err
	}
	if enabled {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("folders: folder %s has an enabled content index policy; disable indexing before deleting", folderUID),
			"folderUid", folderUID)
	}
	return nil
}

// managerLedgerPrecheckTimeout 是跨库台账预检的单请求预算(Manager 与 Core
// 同宿主 loopback;秒级预算只挡挂死,不做产品级超时语义——与代理的拨号预算
// managerProxyDialBudget 同值同因,naslo-la9x 后两词分立)。
const managerLedgerPrecheckTimeout = 3 * time.Second

// blockedByManagerLedger 是删除的跨库引用预检(naslo-nqzj;split 部署,
// 裁决见文件头):Manager 库 share_bindings 台账对 folder UID 的引用是本
// 库守卫(delete_guard.go 的「控制库外引用面」台账部分)看不见的行,本
// 面经既有 Core→Manager 服务令牌通道读 Manager 的 bindings 读面。任一行
// 在场 → typed DEPENDENCY_BLOCKED 点名行;通道失联 → typed SERVER_BUSY、
// 应答不可解析/非 200 → 透传或 INTERNAL——通道失效不是「无引用」
// (纪律 5,拒绝 fail-open)。零副作用:预检在 sharing.DeleteFolder 之前
// ,拒绝时墓碑未落。manager 接线缺席 = Core-only 部署(无台账可查)。
// actor 是已过本面管理角色门的会话主体:身份头按代理契约(managerproxy.
// go)注入经核实的主体事实——UID 随 actor,Role = ADMIN(删除动词的
// admin 门后事实,与代理对浏览器请求的注入同一契约)。
func (s RootFoldersSurface) blockedByManagerLedger(ctx context.Context, actor, folderUID string) error {
	if s.Manager == nil {
		return nil
	}
	u := s.Manager.BaseURL.JoinPath("/api/v1/sharing/folders/" + folderUID + "/bindings")
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("folders: build the manager ledger query for folder %s: %v", folderUID, err))
	}
	req.Header.Set(managerLedgerServiceTokenHeader, s.Manager.Token)
	req.Header.Set(managerLedgerActorUIDHeader, actor)
	req.Header.Set(managerLedgerActorRoleHeader, identity.RoleAdmin)
	client := &http.Client{Timeout: managerLedgerPrecheckTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return errs.E(errs.CodeServerBusy,
			fmt.Sprintf("folders: folder %s cannot be deleted: the manager binding ledger could not be consulted (the NAS manager is unreachable); an unconsultable ledger cannot prove the absence of references, so the delete was refused with zero side effects — retry when the manager is back", folderUID),
			"folderUid", folderUID)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("folders: read the manager ledger reply for folder %s: %v", folderUID, err))
	}
	if resp.StatusCode != http.StatusOK {
		// Manager 的 typed 信封逐字透传(managercore coreclient_sharing 的
		// coreChannelError 同款折算;信封缺席/解码失败按 INTERNAL 结算,
		// 不猜不吞)。
		var env struct {
			Error struct {
				Code    string `json:"code"`
				Message string `json:"message"`
			} `json:"error"`
		}
		if jerr := json.Unmarshal(body, &env); jerr == nil && strings.TrimSpace(env.Error.Code) != "" {
			return errs.E(errs.Code(env.Error.Code),
				fmt.Sprintf("folders: the manager binding ledger for folder %s answered %d: %s", folderUID, resp.StatusCode, env.Error.Message),
				"folderUid", folderUID)
		}
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("folders: the manager binding ledger for folder %s answered %d with an unpinned body: %s", folderUID, resp.StatusCode, strings.TrimSpace(string(body))),
			"folderUid", folderUID)
	}
	// 应答形状 = api 共享面的 bindings 读面信封({"bindings":[…]});本预检
	// 只消费点名行所需的四列,逐字段镜像零 import。
	var doc struct {
		Bindings []struct {
			UID       string `json:"uid"`
			Protocol  string `json:"protocol"`
			ShareName string `json:"shareName"`
			Status    string `json:"status"`
		} `json:"bindings"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("folders: the manager ledger reply for folder %s is not the pinned envelope; the delete was refused because an unreadable ledger cannot prove the absence of references: %v", folderUID, err),
			"folderUid", folderUID)
	}
	if len(doc.Bindings) == 0 {
		return nil
	}
	rows := make([]string, 0, len(doc.Bindings))
	for _, b := range doc.Bindings {
		rows = append(rows,
			fmt.Sprintf("manager share_bindings: %s binding %s (%q, %s) is still attached to this folder on the NAS manager ledger", b.Protocol, b.UID, b.ShareName, b.Status))
	}
	return errs.E(errs.CodeDependencyBlocked,
		fmt.Sprintf("folders: folder %s has %d unsettled reference(s) on the manager binding ledger; delete the bindings on the manager sharing face first", folderUID, len(rows)),
		"folderUid", folderUID, "blockers", strings.Join(rows, "; "))
}

// requireSpace 是空间存在性事实(只读;与 sharing 域创建准入同一事实,
// 让列表/删除在空间缺席时给出同一 typed NOT_FOUND,而不是空列表伪装成
// 「空间存在但没有 folder」)。
func (s RootFoldersSurface) requireSpace(ctx context.Context, rootUID string) error {
	var n int64
	err := s.DB.Read(ctx, func(q sqlite.Querier) error {
		var err error
		n, err = opdb.New(sqlite.ReadOnly{Querier: q}).GetSharingSpaceReferenceCount(ctx, rootUID)
		return err
	})
	if err != nil {
		return fmt.Errorf("folders: load space %s: %w", rootUID, err)
	}
	if n == 0 {
		return errs.E(errs.CodeNotFound, "folders: the referenced directory resource does not exist", "rootUid", rootUID)
	}
	return nil
}

// ProjectFolder 是 sharing.Folder → api.FolderView 的逐字段投影(naslo-
// lxg8 起携带产品位三元组:split 部署的 Manager 协议面经本面读取 folder
// 事实,渲染输入消费 readOnly——目录写保护承诺;隐藏两维独立并行)。
func ProjectFolder(f sharing.Folder) api.FolderView {
	return api.FolderView{
		UID:            f.UID,
		RootUID:        f.SpaceUID,
		Name:           f.Name,
		Path:           f.Path,
		ReadOnly:       f.ReadOnly,
		ProtocolHidden: f.ProtocolHidden,
		UIHidden:       f.UIHidden,
		EntityVersion:  f.EntityVersion,
		CreatedAt:      jsonx.FormatTime(f.CreatedAt),
		UpdatedAt:      jsonx.FormatTime(f.UpdatedAt),
	}
}

// ── 文件夹级授权覆盖(naslo-0fohz;storage 域 folder_grants 函数之上的
// 投影,写缝纪律与文件头一致:零裸 SQL,actor 审计行骑域写事务)──────

// requireFolderInRoot 是 folder 归属核对(与 Update/Delete 同一形状):
// folder 不属于该 root 是 typed NOT_FOUND,不让授权动词在别人的资源上
// 落笔;域动词自身的存在性/墓碑裁定在其后同事务发生。
func (s RootFoldersSurface) requireFolderInRoot(ctx context.Context, rootUID, folderUID string) error {
	f, err := sharing.GetFolder(ctx, s.DB, folderUID)
	if err != nil {
		return err
	}
	if f.SpaceUID != rootUID {
		return errs.E(errs.CodeNotFound,
			fmt.Sprintf("folders: folder %s does not belong to root %s", folderUID, rootUID),
			"folderUid", folderUID, "rootUid", rootUID)
	}
	return nil
}

// ListFolderGrants 列出一个 folder 的授权覆盖行(域读函数;主体字典序由
// 域保证)。
func (s RootFoldersSurface) ListFolderGrants(ctx context.Context, rootUID, folderUID string) ([]api.FolderGrantView, error) {
	if err := s.requireFolderInRoot(ctx, rootUID, folderUID); err != nil {
		return nil, err
	}
	rows, err := storage.ListFolderGrants(ctx, s.DB, folderUID)
	if err != nil {
		return nil, err
	}
	out := make([]api.FolderGrantView, len(rows))
	for i, r := range rows {
		out[i] = ProjectFolderGrant(r, rootUID)
	}
	return out, nil
}

// GrantFolder 设(或覆盖)一条文件夹授权行(storage.folder.grant 审计行
// 骑域写事务;upsert 语义与词汇/主体校验单点在域)。
func (s RootFoldersSurface) GrantFolder(ctx context.Context, actor, rootUID, folderUID, subject, access string) (api.FolderGrantView, error) {
	if err := s.requireFolderInRoot(ctx, rootUID, folderUID); err != nil {
		return api.FolderGrantView{}, err
	}
	row, err := storage.SetFolderGrant(ctx, s.DB, folderUID, subject, access, actor)
	if err != nil {
		return api.FolderGrantView{}, err
	}
	return ProjectFolderGrant(row, rootUID), nil
}

// RevokeFolder 移除一条文件夹授权行(storage.folder.revoke 审计行骑域写
// 事务)。
func (s RootFoldersSurface) RevokeFolder(ctx context.Context, actor, rootUID, folderUID, subject string) error {
	if err := s.requireFolderInRoot(ctx, rootUID, folderUID); err != nil {
		return err
	}
	return storage.DeleteFolderGrant(ctx, s.DB, folderUID, subject, actor)
}

// ProjectFolderGrant 是 storage.FolderGrantRow → api.FolderGrantView 的
// 逐字段投影(rootUID 是调用方已核对的空间归属)。
func ProjectFolderGrant(r storage.FolderGrantRow, rootUID string) api.FolderGrantView {
	return api.FolderGrantView{
		UID:       rootUID,
		FolderUID: r.FolderUID,
		Subject:   r.Subject,
		Access:    r.Access,
		CreatedAt: jsonx.FormatTime(r.CreatedAt),
		UpdatedAt: jsonx.FormatTime(r.UpdatedAt),
	}
}
