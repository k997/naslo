package contentcore

// integration_sessions.go — 集成会话供给/撤销的生产编排(naslo-6xx.16)。
//
// 票面事实:EstablishSession/EnsureUser/RevokeSession 在 cmd/nasd 生产
// 装配零调用,任何 /api/media/*、/api/photos/* 数据请求因无绑定行得到
// mapping_missing 404(数据面整体不可达);登出只撤 naslo session,上游
// Jellyfin/Immich token 与绑定行在登出后全部存活。本文件补齐两侧编排:
//
// # 供给(装饰器,惰性触发)
//
// 触发时机 = 用户进入已启用应用的首次数据请求前(票面候选一):产品后
// 端面(mediBackendAdapter/photosBackendAdapter)之上包一层供给装饰器
// ——委托调用返回 typed mapping_missing(该 naslo session 还没有后端
// session)时,先 EstablishSession(该 session+principal,e2e 供给腿
// cmd/nasd-e2e/media.go grantSession 同形)再重试委托一次;第二次
// mapping_missing 原样上抛(不掩盖)。命中绑定行的热路径一次 typed 错
// 误都不发生,零额外开销。
//
// 两个装饰器同形、各自实现,不共享抽象(README §12 一个官方集成 = 一
// 个目录;i2w 裁决先例)。EstablishSession 的幂等性由触发条件保证:装饰
// 器只在 binding 缺席/陈旧(mapping_missing)时触发——jellyfin/
// immich 的 EstablishSession 都是 PutSessionBinding upsert(覆盖写),
// 对缺席绑定的建立天然幂等;不会对活绑定重复建立。
//
// EstablishSession 失败(上游不可达/Quick Connect 关闭 drift/使用权已
// 撤销)如实上抛该 typed 错误——首查的 mapping_missing 被建立失败取代,
// 不化妆不重试(三态纪律:失败就是失败,UNCERTAIN 原样浮出)。
//
// # 撤销(OnRevoke 级联)
//
// 在 wiring.go 既有 sessions.OnRevoke 观察者(SSE 关流)之外追加第二
// 个观察者:naslo session 撤销 → 逐集成撤销对应后端 session
// (RevokeSession)。键路设计(实现依据,先读后定):
//
//   - 两个集成绑定表(jellyfin_session_bindings/immich_session_bindings)
//     的主键 session_id 存的是**持久化哈希键 auth.TokenHashHex(原始
//     naslo session token)**(naslo-30m5:原始 token 从不落库,与
//     identity 会话域同一纪律)。折算点 = 生产供给装饰器的方法边界:
//     guard 把 cookie 原值放进 MediaAuth/PhotosAuth.SessionID(该值还是
//     在途流打标与事件面的词,不动),装饰器在下探查找链前就地折算
//     (integSessKeyedMediaAuth/integSessKeyedPhotosAuth),此后整条链
//     (adapter→service→store)只见哈希形态;e2e 罐头供给腿(cmd/nasd-e2e)
//     走裸装配不经装饰器,已同法折算(naslo-9inv:供给前折算+media_adapter
//     各入口 mediaKeyedAuth,其自用库同样只存哈希键);
//   - auth.OnRevoke 观察者拿到的是 (principalUID, tokenHash),其中
//     tokenHash = auth.TokenHashHex(原始 token) = SHA-256 hex——绑定行
//     的键与它同词,逐会话撤销 = 按 principal 枚举绑定行
//     (ListSessionBindingsOfPrincipal,两集成各自导出),键直接相等比对,
//     命中者 RevokeSession(b.SessionID)——不外溢同主体的其他会话;
//   - 存量行归一(normalizeIntegrationSessionBindingKeys):naslo-30m5
//     之前的行落的原始 token,装配期(mount 前,服务未接流)按「改写目标
//     可验证」规则一次性改写为哈希形态(改写后即 sessions.token_hash 本
//     尊;无主行保留原样,不可被哈希键链命中),失败即 mount 失败、启动
//     失败(fail-closed);可命中的行归一后恒为哈希形态,查找只认哈希;
//   - 空哈希 = 主体维度全撤(对齐既有 ClosePrincipalStreams 语义与
//     naslo-6xx.9 撤销使用权/禁用传播):逐行 RevokeSession,不限哈希
//     (DisablePrincipal 自己的集成腿在编排层另有全量后端撤销,两腿幂
//     等叠加,互不豁免)。
//
// 观察者契约:撤销提交后、所有锁外触发。本腿是 I/O 传播(上游 HTTP),
// 以脱离请求的 goroutine 执行,不阻塞撤销路径(SSE 观察者同步零 I/O,
// 语义见 wiring.go 既有注释);失败 = naslo 侧隔离已提交而上游 token
// 可能存活,按 §4.3:153 记录(日志带集成词/principal/错误原文),不回
// 滚、不重试、不伪装成功。RevokeSession 自带幂等(绑定缺席 = nil)与
// 写后读回(绑定删除后复读缺席,两集成 service 同款),本腿只逐行调用
// 并记录失败。
//
// logout.go 无需改动:登出走 SessionStore.Revoke(观察者在提交后触发),
// 本观察者自动命中(internal/api 是消费面,级联是装配事实)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"

	"naslo/internal/api"
	"naslo/internal/appstream"
	"naslo/internal/domain/audit"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
	immichint "naslo/internal/integrations/immich"
	jellyfinint "naslo/internal/integrations/jellyfin"
	"naslo/internal/integrations/sessionchange"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
	"time"
)

// integSessDisplayName 读主体的显示名(EstablishSession 的后端用户名素
// 材;名字不是关联键,稳定关联恒在映射表)。会话门刚用同一 creds 解析
// 过同一 principal,这里读不到是装配/存储破坏,typed 上抛(fail-closed,
// 不猜名字)。
func integSessDisplayName(ctx context.Context, creds *auth.Store, principalUID string) (string, error) {
	p, ok, err := creds.LookupUID(ctx, principalUID)
	if err != nil {
		return "", err
	}
	if !ok {
		return "", errs.E(errs.CodeInternal,
			"nasd: integration session supply: the session principal is not resolvable",
			"principal", principalUID)
	}
	return p.Name, nil
}

// integSessJellyfinMappingMissing 判 jellyfin 面 typed 缺席(九态词
// mapping_missing 钉在 Details["mediaError"],码 NOT_FOUND——jellyfin
// contract.go mediaErr 的发射形状;词读回即消费,不重造判据)。
func integSessJellyfinMappingMissing(err error) bool {
	var e *errs.Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Code == errs.CodeNotFound && e.Details["mediaError"] == "mapping_missing"
}

// integSessImmichMappingMissing 判 immich 面 typed 缺席(词钉在
// Details["photosError"],photos_error.go 的固定键;immich 侧 NOT_FOUND
// 全带词,含实例/绑定两类缺席——两者都该触发供给:实例缺席时
// EstablishSession 自己给出同型的诚实缺席,不掩盖)。
func integSessImmichMappingMissing(err error) bool {
	var e *errs.Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Code == errs.CodeNotFound && e.Details["photosError"] == "mapping_missing"
}

// integSessJellyfinAuthInvalid 判 jellyfin 面的上游凭据失效词
// (naslo-ecpcn ④):上游 401 由 contract.go upstreamError 唯一折算为
// DEPENDENCY_BLOCKED + mediaError=backend_auth_invalid。这是活绑定下的
// 现实过期形态(后端 session 空闲清理/密码轮换),与 mapping_missing 同
// 样可被 EstablishSession 的幂等重绑机件自愈——触发一次供给再重试一次
// 委托,失败照旧 typed 上浮,不循环。
func integSessJellyfinAuthInvalid(err error) bool {
	var e *errs.Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Code == errs.CodeDependencyBlocked && e.Details["mediaError"] == "backend_auth_invalid"
}

// integSessImmichAuthInvalid 是 photos 侧同形词(Details["photosError"] 键)。
func integSessImmichAuthInvalid(err error) bool {
	var e *errs.Error
	if !errors.As(err, &e) {
		return false
	}
	return e.Code == errs.CodeDependencyBlocked && e.Details["photosError"] == "backend_auth_invalid"
}

// --- 绑定键折算与存量归一(naslo-30m5)-----------------------------------

// integSessKeyedMediaAuth 把 guard 递来的原始会话 cookie 值就地折算为绑
// 定链持久化键:SessionID ← auth.TokenHashHex(SessionID)。生产供给装饰
// 器的每个**入口方法**(establish/establishAndRetry 之外的公开面)在下
// 探查找链(adapter→service→store)前先过本折算——折算每值恰好一次:
// establish 沿途拿到的是已折算副本,不再重折(重折 = 哈希的哈希,查找
// 永远漏配)。绑定表主键、全部查找与撤销级联从此只见哈希形态,原始
// token 不再进入任何持久化词。PrincipalUID 原样透传;在途流打标用的是
// guard 侧原值(media.go:854),与本折算互不相干。
func integSessKeyedMediaAuth(ma *api.MediaAuth) {
	ma.SessionID = auth.TokenHashHex(ma.SessionID)
}

// integSessKeyedPhotosAuth 是 photos 侧的同形折算(与 media 各自实现,
// 不共享抽象)。
func integSessKeyedPhotosAuth(pa *api.PhotosAuth) {
	pa.SessionID = auth.TokenHashHex(pa.SessionID)
}

// normalizeIntegrationSessionBindingKeys 把两张集成绑定表的存量行一次性
// 归一到哈希形态(启动期数据变换;迁移引擎是纯 SQL 注册表,SQLite 无
// sha256,归一必须在 Go 侧完成——跟随 prefs_wiring/sftpwiring 的组合根
// 一次性数据修复先例,不发明新迁移机制)。
//
// 三类判据(幂等的全部,逐行):
//   - session_id 已命中 identity sessions 表(v034,token_hash 主键,原始
//     token 从不落库的权威)某个 token_hash = 已是哈希形态,跳过;
//   - 否则 TokenHashHex(session_id) 命中某 token_hash = 该行是原始形态且
//     改写目标可验证(就是那个权威哈希),改写;
//   - 两者皆不命中 = 该行指向的会话已 GC/来源不明:改写目标无法验证,
//     原样保留——它不可再被哈希键查找/级联命中,也不在「存活会话 token」
//     的威胁面内(票面扫描断言同限定:不出现**可对上 identity 会话哈希**
//     的原始 token)。
//
// 词形判据不可用:原始 token(ids.NewHex(32))与 SHA-256 hex 同为 64 位
// 小写 hex。上述判据对每一行都确定:活会话行(任意状态,含 REVOKED/未
// GC 的 EXPIRED)首遍改写、第二遍因已成员而跳过——重复执行不二次哈希;
// 无主行恒不动。执行纪律:mount 前(服务未接流,无并发写)、逐表单事务
// 内读全表-逐行判-改写;失败 typed 上抛 → mount 失败 → 启动失败,绝不
// 带混合形态服务(查找只认哈希形态,归一必须在任何查找之前完成)。
func normalizeIntegrationSessionBindingKeys(ctx context.Context, db *sqlite.DB) error {
	tables := []struct {
		name     string
		list     func(context.Context, *opdb.Queries) ([]string, error)
		update   func(context.Context, *opdb.Queries, string, string) (int64, error)
		readBack func(context.Context, *opdb.Queries, string) (string, error)
	}{
		{
			name: "jellyfin_session_bindings",
			list: func(ctx context.Context, q *opdb.Queries) ([]string, error) {
				return q.ListNasdJellyfinSessionBindingKeys(ctx)
			},
			update: func(ctx context.Context, q *opdb.Queries, hashed, original string) (int64, error) {
				return q.UpdateNasdJellyfinSessionBindingKey(ctx, opdb.UpdateNasdJellyfinSessionBindingKeyParams{
					HashedSessionID: hashed, SessionID: original,
				})
			},
			readBack: func(ctx context.Context, q *opdb.Queries, key string) (string, error) {
				return q.GetNasdJellyfinSessionBindingKey(ctx, key)
			},
		},
		{
			name: "immich_session_bindings",
			list: func(ctx context.Context, q *opdb.Queries) ([]string, error) {
				return q.ListNasdImmichSessionBindingKeys(ctx)
			},
			update: func(ctx context.Context, q *opdb.Queries, hashed, original string) (int64, error) {
				return q.UpdateNasdImmichSessionBindingKey(ctx, opdb.UpdateNasdImmichSessionBindingKeyParams{
					HashedSessionID: hashed, SessionID: original,
				})
			},
			readBack: func(ctx context.Context, q *opdb.Queries, key string) (string, error) {
				return q.GetNasdImmichSessionBindingKey(ctx, key)
			},
		},
	}
	for _, table := range tables {
		if err := db.Mutate(ctx, func(tx *sql.Tx) error {
			queries := opdb.New(tx)
			keys, err := table.list(ctx, queries)
			if err != nil {
				return err
			}
			for _, key := range keys {
				presence, err := queries.GetNasdSessionTokenHashPresence(ctx, opdb.GetNasdSessionTokenHashPresenceParams{
					SessionID: key, HashedSessionID: auth.TokenHashHex(key),
				})
				if err != nil {
					return err
				}
				if presence.IsHashForm || !presence.IsVerifiable {
					continue // 已哈希(幂等跳过);或无主行(目标无法验证,保留原样)
				}
				hashed := auth.TokenHashHex(key)
				n, err := table.update(ctx, queries, hashed, key)
				if err != nil {
					return err
				}
				if n != 1 {
					return errs.E(errs.CodeInternal,
						fmt.Sprintf("nasd: normalize %s binding key affected %d rows, want 1", table.name, n))
				}
				stored, err := table.readBack(ctx, queries, hashed)
				if err != nil {
					return err
				}
				if stored != hashed {
					return errs.E(errs.CodeInternal,
						fmt.Sprintf("nasd: normalized %s binding key did not read back", table.name))
				}
			}
			return nil
		}); err != nil {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("nasd: normalize %s binding keys to the hashed form: %v", table.name, err))
		}
	}
	return nil
}

// --- 供给装饰器:jellyfin(media)侧 -------------------------------------

// jellyfinSupplyBackend 在 mediaBackendAdapter 之上实现供给装饰器:委托
// → typed mapping_missing → EstablishSession → 重试一次。实现全部三个
// 产品能力面(MediaBackend/Collections/Egress),api.NewMediaService 的
// 能力面类型断言在装饰器上照常成立。
type jellyfinSupplyBackend struct {
	inner mediaBackendAdapter
	jf    *jellyfinint.Service
	creds *auth.Store
}

// 编译期钉:装饰器结构性满足全部产品能力面(端口改形编译即红)。
var (
	_ api.MediaBackend            = jellyfinSupplyBackend{}
	_ api.MediaCollectionsBackend = jellyfinSupplyBackend{}
	_ api.MediaEgressBackend      = jellyfinSupplyBackend{}
	_ api.MediaShowsBackend       = jellyfinSupplyBackend{}
)

// establish 是供给腿(EstablishSession 全链:Quick Connect initiate →
// 管理面 authorize → authenticate → 绑定落库;EnsureUser 在链内)。失败
// typed 上抛,不掩盖首查缺席。
func (b jellyfinSupplyBackend) establish(ctx context.Context, ma api.MediaAuth) error {
	// ma 已在入口方法折算过哈希(折算每值恰好一次),此处不重折。
	name, err := integSessDisplayName(ctx, b.creds, ma.PrincipalUID)
	if err != nil {
		return err
	}
	return b.jf.EstablishSession(ctx, ma.SessionID, ma.PrincipalUID, name)
}

// integSessJellyfinSupplyTrigger 是 jellyfin 供给装饰器的唯一触发判定
// (mapping_missing 或 backend_auth_invalid;纯函数,钉测直接调用)。
func integSessJellyfinSupplyTrigger(err error) bool {
	return integSessJellyfinMappingMissing(err) || integSessJellyfinAuthInvalid(err)
}

// integSessImmichSupplyTrigger 是 photos 侧同形判定(读/流面公共入口;
// 上传面显式只认 mapping_missing,见 PhotosUpload 注)。
func integSessImmichSupplyTrigger(err error) bool {
	return integSessImmichMappingMissing(err) || integSessImmichAuthInvalid(err)
}

// supply 供给一次并重试委托一次;第二次同类拒绝原样上抛。触发词两种
// (naslo-ecpcn ④):mapping_missing(无绑定)与 backend_auth_invalid
// (活绑定背后的后端 session 失效——Jellyfin/Immich 都实际会发生)。两者
// 由同一幂等重绑机件(EstablishSession/session_rebind journal)收敛;
// 第二次同类拒绝照旧上浮,绝不循环。
// retry 由调用方闭包(委托形状各方法不同,零逻辑搬运)。
func (b jellyfinSupplyBackend) establishAndRetry(ctx context.Context, ma api.MediaAuth, firstErr error, retry func() error) error {
	if !integSessJellyfinSupplyTrigger(firstErr) {
		return firstErr
	}
	if err := b.establish(ctx, ma); err != nil {
		return err
	}
	return retry()
}

func (b jellyfinSupplyBackend) MediaHome(ctx context.Context, ma api.MediaAuth) (api.MediaHomeView, error) {
	integSessKeyedMediaAuth(&ma)
	view, err := b.inner.MediaHome(ctx, ma)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		view, rerr = b.inner.MediaHome(ctx, ma)
		return rerr
	}); err != nil {
		return api.MediaHomeView{}, err
	}
	return view, nil
}

func (b jellyfinSupplyBackend) MediaLibraries(ctx context.Context, ma api.MediaAuth) ([]api.MediaLibraryView, error) {
	integSessKeyedMediaAuth(&ma)
	libs, err := b.inner.MediaLibraries(ctx, ma)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		libs, rerr = b.inner.MediaLibraries(ctx, ma)
		return rerr
	}); err != nil {
		return nil, err
	}
	return libs, nil
}

func (b jellyfinSupplyBackend) MediaCreateLibrary(ctx context.Context, ma api.MediaAuth, name, collectionType string, folders []api.MediaLibraryFolder) (api.MediaLibraryView, error) {
	integSessKeyedMediaAuth(&ma)
	view, err := b.inner.MediaCreateLibrary(ctx, ma, name, collectionType, folders)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		view, rerr = b.inner.MediaCreateLibrary(ctx, ma, name, collectionType, folders)
		return rerr
	}); err != nil {
		return api.MediaLibraryView{}, err
	}
	return view, nil
}

func (b jellyfinSupplyBackend) MediaUpdateLibraryACL(ctx context.Context, ma api.MediaAuth, libraryUID string, allowedPrincipals []string) (api.MediaLibraryView, error) {
	integSessKeyedMediaAuth(&ma)
	view, err := b.inner.MediaUpdateLibraryACL(ctx, ma, libraryUID, allowedPrincipals)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		view, rerr = b.inner.MediaUpdateLibraryACL(ctx, ma, libraryUID, allowedPrincipals)
		return rerr
	}); err != nil {
		return api.MediaLibraryView{}, err
	}
	return view, nil
}

func (b jellyfinSupplyBackend) MediaDeleteLibrary(ctx context.Context, ma api.MediaAuth, libraryUID string) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.MediaDeleteLibrary(ctx, ma, libraryUID)
	return b.establishAndRetry(ctx, ma, err, func() error {
		return b.inner.MediaDeleteLibrary(ctx, ma, libraryUID)
	})
}

func (b jellyfinSupplyBackend) MediaScanLibrary(ctx context.Context, ma api.MediaAuth, libraryUID string) (api.MediaScanState, error) {
	integSessKeyedMediaAuth(&ma)
	st, err := b.inner.MediaScanLibrary(ctx, ma, libraryUID)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		st, rerr = b.inner.MediaScanLibrary(ctx, ma, libraryUID)
		return rerr
	}); err != nil {
		return api.MediaScanState{}, err
	}
	return st, nil
}

func (b jellyfinSupplyBackend) MediaScanStatus(ctx context.Context, ma api.MediaAuth) (api.MediaScanState, error) {
	integSessKeyedMediaAuth(&ma)
	st, err := b.inner.MediaScanStatus(ctx, ma)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		st, rerr = b.inner.MediaScanStatus(ctx, ma)
		return rerr
	}); err != nil {
		return api.MediaScanState{}, err
	}
	return st, nil
}

func (b jellyfinSupplyBackend) MediaItems(ctx context.Context, ma api.MediaAuth, f api.MediaItemsFilter) (api.MediaItemsPage, error) {
	integSessKeyedMediaAuth(&ma)
	page, err := b.inner.MediaItems(ctx, ma, f)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		page, rerr = b.inner.MediaItems(ctx, ma, f)
		return rerr
	}); err != nil {
		return api.MediaItemsPage{}, err
	}
	return page, nil
}

func (b jellyfinSupplyBackend) MediaItem(ctx context.Context, ma api.MediaAuth, itemID string) (api.MediaItemView, error) {
	integSessKeyedMediaAuth(&ma)
	it, err := b.inner.MediaItem(ctx, ma, itemID)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		it, rerr = b.inner.MediaItem(ctx, ma, itemID)
		return rerr
	}); err != nil {
		return api.MediaItemView{}, err
	}
	return it, nil
}

func (b jellyfinSupplyBackend) MediaSearch(ctx context.Context, ma api.MediaAuth, term string) ([]api.MediaItemView, error) {
	integSessKeyedMediaAuth(&ma)
	items, err := b.inner.MediaSearch(ctx, ma, term)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		items, rerr = b.inner.MediaSearch(ctx, ma, term)
		return rerr
	}); err != nil {
		return nil, err
	}
	return items, nil
}

func (b jellyfinSupplyBackend) MediaSetFavorite(ctx context.Context, ma api.MediaAuth, itemID string, on bool) (bool, error) {
	integSessKeyedMediaAuth(&ma)
	v, err := b.inner.MediaSetFavorite(ctx, ma, itemID, on)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		v, rerr = b.inner.MediaSetFavorite(ctx, ma, itemID, on)
		return rerr
	}); err != nil {
		return false, err
	}
	return v, nil
}

func (b jellyfinSupplyBackend) MediaSetPlayed(ctx context.Context, ma api.MediaAuth, itemID string, on bool) (bool, error) {
	integSessKeyedMediaAuth(&ma)
	v, err := b.inner.MediaSetPlayed(ctx, ma, itemID, on)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		v, rerr = b.inner.MediaSetPlayed(ctx, ma, itemID, on)
		return rerr
	}); err != nil {
		return false, err
	}
	return v, nil
}

func (b jellyfinSupplyBackend) MediaPreparePlayback(ctx context.Context, ma api.MediaAuth, itemID string, req api.MediaPlaybackRequest) (api.MediaPlaybackPlan, error) {
	integSessKeyedMediaAuth(&ma)
	plan, err := b.inner.MediaPreparePlayback(ctx, ma, itemID, req)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		plan, rerr = b.inner.MediaPreparePlayback(ctx, ma, itemID, req)
		return rerr
	}); err != nil {
		return api.MediaPlaybackPlan{}, err
	}
	return plan, nil
}

func (b jellyfinSupplyBackend) MediaStartPlayback(ctx context.Context, ma api.MediaAuth, itemID string, r api.MediaPlaybackReport) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.MediaStartPlayback(ctx, ma, itemID, r)
	return b.establishAndRetry(ctx, ma, err, func() error {
		return b.inner.MediaStartPlayback(ctx, ma, itemID, r)
	})
}

func (b jellyfinSupplyBackend) MediaPlaybackProgress(ctx context.Context, ma api.MediaAuth, itemID string, r api.MediaPlaybackReport) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.MediaPlaybackProgress(ctx, ma, itemID, r)
	return b.establishAndRetry(ctx, ma, err, func() error {
		return b.inner.MediaPlaybackProgress(ctx, ma, itemID, r)
	})
}

func (b jellyfinSupplyBackend) MediaStopPlayback(ctx context.Context, ma api.MediaAuth, itemID string, r api.MediaPlaybackReport) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.MediaStopPlayback(ctx, ma, itemID, r)
	return b.establishAndRetry(ctx, ma, err, func() error {
		return b.inner.MediaStopPlayback(ctx, ma, itemID, r)
	})
}

// ServeMediaResource 流式资源路由:首次 mapping_missing 发生在网关解析
// 绑定之时(任何字节写出之前),重试安全;建立失败/二次缺席 typed 上抛。
func (b jellyfinSupplyBackend) ServeMediaResource(w http.ResponseWriter, r *http.Request, ma api.MediaAuth, ticket string) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.ServeMediaResource(w, r, ma, ticket)
	return b.establishAndRetry(r.Context(), ma, err, func() error {
		return b.inner.ServeMediaResource(w, r, ma, ticket)
	})
}

func (b jellyfinSupplyBackend) MediaCreatePlaylist(ctx context.Context, ma api.MediaAuth, name string, itemIDs []string) (api.MediaItemView, error) {
	integSessKeyedMediaAuth(&ma)
	it, err := b.inner.MediaCreatePlaylist(ctx, ma, name, itemIDs)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		it, rerr = b.inner.MediaCreatePlaylist(ctx, ma, name, itemIDs)
		return rerr
	}); err != nil {
		return api.MediaItemView{}, err
	}
	return it, nil
}

func (b jellyfinSupplyBackend) MediaUpdatePlaylist(ctx context.Context, ma api.MediaAuth, playlistID, name string) (api.MediaItemView, error) {
	integSessKeyedMediaAuth(&ma)
	it, err := b.inner.MediaUpdatePlaylist(ctx, ma, playlistID, name)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		it, rerr = b.inner.MediaUpdatePlaylist(ctx, ma, playlistID, name)
		return rerr
	}); err != nil {
		return api.MediaItemView{}, err
	}
	return it, nil
}

func (b jellyfinSupplyBackend) MediaDeletePlaylist(ctx context.Context, ma api.MediaAuth, playlistID string) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.MediaDeletePlaylist(ctx, ma, playlistID)
	return b.establishAndRetry(ctx, ma, err, func() error {
		return b.inner.MediaDeletePlaylist(ctx, ma, playlistID)
	})
}

func (b jellyfinSupplyBackend) MediaPlaylistItems(ctx context.Context, ma api.MediaAuth, playlistID string) (api.MediaItemsPage, error) {
	integSessKeyedMediaAuth(&ma)
	page, err := b.inner.MediaPlaylistItems(ctx, ma, playlistID)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		page, rerr = b.inner.MediaPlaylistItems(ctx, ma, playlistID)
		return rerr
	}); err != nil {
		return api.MediaItemsPage{}, err
	}
	return page, nil
}

func (b jellyfinSupplyBackend) MediaAddPlaylistItems(ctx context.Context, ma api.MediaAuth, playlistID string, itemIDs []string) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.MediaAddPlaylistItems(ctx, ma, playlistID, itemIDs)
	return b.establishAndRetry(ctx, ma, err, func() error {
		return b.inner.MediaAddPlaylistItems(ctx, ma, playlistID, itemIDs)
	})
}

func (b jellyfinSupplyBackend) MediaRemovePlaylistItems(ctx context.Context, ma api.MediaAuth, playlistID string, itemIDs []string) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.MediaRemovePlaylistItems(ctx, ma, playlistID, itemIDs)
	return b.establishAndRetry(ctx, ma, err, func() error {
		return b.inner.MediaRemovePlaylistItems(ctx, ma, playlistID, itemIDs)
	})
}

func (b jellyfinSupplyBackend) MediaCreateCollection(ctx context.Context, ma api.MediaAuth, name string, itemIDs []string) (api.MediaItemView, error) {
	integSessKeyedMediaAuth(&ma)
	it, err := b.inner.MediaCreateCollection(ctx, ma, name, itemIDs)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		it, rerr = b.inner.MediaCreateCollection(ctx, ma, name, itemIDs)
		return rerr
	}); err != nil {
		return api.MediaItemView{}, err
	}
	return it, nil
}

func (b jellyfinSupplyBackend) MediaDeleteCollection(ctx context.Context, ma api.MediaAuth, collectionID string) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.MediaDeleteCollection(ctx, ma, collectionID)
	return b.establishAndRetry(ctx, ma, err, func() error {
		return b.inner.MediaDeleteCollection(ctx, ma, collectionID)
	})
}

func (b jellyfinSupplyBackend) MediaAddCollectionItems(ctx context.Context, ma api.MediaAuth, collectionID string, itemIDs []string) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.MediaAddCollectionItems(ctx, ma, collectionID, itemIDs)
	return b.establishAndRetry(ctx, ma, err, func() error {
		return b.inner.MediaAddCollectionItems(ctx, ma, collectionID, itemIDs)
	})
}

func (b jellyfinSupplyBackend) MediaRemoveCollectionItems(ctx context.Context, ma api.MediaAuth, collectionID string, itemIDs []string) error {
	integSessKeyedMediaAuth(&ma)
	err := b.inner.MediaRemoveCollectionItems(ctx, ma, collectionID, itemIDs)
	return b.establishAndRetry(ctx, ma, err, func() error {
		return b.inner.MediaRemoveCollectionItems(ctx, ma, collectionID, itemIDs)
	})
}

func (b jellyfinSupplyBackend) MediaPrepareDownload(ctx context.Context, ma api.MediaAuth, itemID string) (api.MediaDownloadPlan, error) {
	integSessKeyedMediaAuth(&ma)
	plan, err := b.inner.MediaPrepareDownload(ctx, ma, itemID)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		plan, rerr = b.inner.MediaPrepareDownload(ctx, ma, itemID)
		return rerr
	}); err != nil {
		return api.MediaDownloadPlan{}, err
	}
	return plan, nil
}

// Shows 族读面(naslo-6xx.35)的供给委托:与其余读面同形(委托 →
// typed mapping_missing → EstablishSession → 重试一次;零逻辑)。

func (b jellyfinSupplyBackend) MediaNextUp(ctx context.Context, ma api.MediaAuth, f api.MediaNextUpFilter) (api.MediaItemsPage, error) {
	integSessKeyedMediaAuth(&ma)
	page, err := b.inner.MediaNextUp(ctx, ma, f)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		page, rerr = b.inner.MediaNextUp(ctx, ma, f)
		return rerr
	}); err != nil {
		return api.MediaItemsPage{}, err
	}
	return page, nil
}

func (b jellyfinSupplyBackend) MediaSimilar(ctx context.Context, ma api.MediaAuth, itemID string) (api.MediaItemsPage, error) {
	integSessKeyedMediaAuth(&ma)
	page, err := b.inner.MediaSimilar(ctx, ma, itemID)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		page, rerr = b.inner.MediaSimilar(ctx, ma, itemID)
		return rerr
	}); err != nil {
		return api.MediaItemsPage{}, err
	}
	return page, nil
}

func (b jellyfinSupplyBackend) MediaSeasons(ctx context.Context, ma api.MediaAuth, seriesID string) (api.MediaItemsPage, error) {
	integSessKeyedMediaAuth(&ma)
	page, err := b.inner.MediaSeasons(ctx, ma, seriesID)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		page, rerr = b.inner.MediaSeasons(ctx, ma, seriesID)
		return rerr
	}); err != nil {
		return api.MediaItemsPage{}, err
	}
	return page, nil
}

func (b jellyfinSupplyBackend) MediaEpisodes(ctx context.Context, ma api.MediaAuth, seriesID, seasonID string) (api.MediaItemsPage, error) {
	integSessKeyedMediaAuth(&ma)
	page, err := b.inner.MediaEpisodes(ctx, ma, seriesID, seasonID)
	if err := b.establishAndRetry(ctx, ma, err, func() error {
		var rerr error
		page, rerr = b.inner.MediaEpisodes(ctx, ma, seriesID, seasonID)
		return rerr
	}); err != nil {
		return api.MediaItemsPage{}, err
	}
	return page, nil
}

// --- 供给装饰器:immich(photos)侧 ---------------------------------------

// immichSupplyBackend 在 photosBackendAdapter 之上实现供给装饰器(与
// jellyfinSupplyBackend 同形、各自实现,不共享抽象)。immich 的供给腿比
// jellyfin 多一步:EstablishSession 不内含 EnsureUser(映射缺席 = 同型
// typed 缺席),供给 = EnsureUser(映射幂等)→ EstablishSession(登录
// +绑定 upsert)。
type immichSupplyBackend struct {
	inner photosBackendAdapter
	svc   *immichint.Service
	creds *auth.Store
}

var _ api.PhotosBackend = immichSupplyBackend{}

// establish 是供给腿(映射幂等 + 登录绑定)。失败 typed 上抛。
func (b immichSupplyBackend) establish(ctx context.Context, pa api.PhotosAuth) error {
	// pa 已在入口方法折算过哈希(折算每值恰好一次),此处不重折。
	name, err := integSessDisplayName(ctx, b.creds, pa.PrincipalUID)
	if err != nil {
		return err
	}
	if _, err := b.svc.EnsureUser(ctx, pa.PrincipalUID, name); err != nil {
		return err
	}
	return b.svc.EstablishSession(ctx, pa.SessionID, pa.PrincipalUID)
}

// establishAndRetry 的触发词与 jellyfin 同票同形(naslo-ecpcn ④):
// mapping_missing 与 backend_auth_invalid(Immich 90 天空闲 session 清理
// 的真实形态)都触发一次 EstablishSession(journal 幂等)再重试委托一次;
// 第二次同类拒绝原样上浮。读面与流面共用(流面失败在任何字节写出之前
// 分类,重试安全)。
func (b immichSupplyBackend) establishAndRetry(ctx context.Context, pa api.PhotosAuth, firstErr error, retry func() error) error {
	if !integSessImmichSupplyTrigger(firstErr) {
		return firstErr
	}
	if err := b.establish(ctx, pa); err != nil {
		return err
	}
	return retry()
}

func (b immichSupplyBackend) PhotosTimelineBuckets(ctx context.Context, pa api.PhotosAuth, f api.PhotosTimelineFilter) ([]api.PhotosTimelineBucketView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosTimelineBuckets(ctx, pa, f)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosTimelineBuckets(ctx, pa, f)
		return rerr
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosTimelineBucket(ctx context.Context, pa api.PhotosAuth, timeBucket string, f api.PhotosTimelineFilter) (api.PhotosTimelineBucketView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosTimelineBucket(ctx, pa, timeBucket, f)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosTimelineBucket(ctx, pa, timeBucket, f)
		return rerr
	}); err != nil {
		return api.PhotosTimelineBucketView{}, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosAsset(ctx context.Context, pa api.PhotosAuth, assetID string) (api.PhotosAssetView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosAsset(ctx, pa, assetID)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosAsset(ctx, pa, assetID)
		return rerr
	}); err != nil {
		return api.PhotosAssetView{}, err
	}
	return out, nil
}

// 缩略图/原图/视频是流式路由:首次 mapping_missing 发生在解析绑定
// 之时(任何字节写出之前),重试安全。
func (b immichSupplyBackend) ServePhotosThumbnail(w http.ResponseWriter, r *http.Request, pa api.PhotosAuth, assetID, size string) error {
	integSessKeyedPhotosAuth(&pa)
	err := b.inner.ServePhotosThumbnail(w, r, pa, assetID, size)
	return b.establishAndRetry(r.Context(), pa, err, func() error {
		return b.inner.ServePhotosThumbnail(w, r, pa, assetID, size)
	})
}

func (b immichSupplyBackend) ServePhotosOriginal(w http.ResponseWriter, r *http.Request, pa api.PhotosAuth, assetID string) error {
	integSessKeyedPhotosAuth(&pa)
	err := b.inner.ServePhotosOriginal(w, r, pa, assetID)
	return b.establishAndRetry(r.Context(), pa, err, func() error {
		return b.inner.ServePhotosOriginal(w, r, pa, assetID)
	})
}

func (b immichSupplyBackend) ServePhotosVideo(w http.ResponseWriter, r *http.Request, pa api.PhotosAuth, assetID string) error {
	integSessKeyedPhotosAuth(&pa)
	err := b.inner.ServePhotosVideo(w, r, pa, assetID)
	return b.establishAndRetry(r.Context(), pa, err, func() error {
		return b.inner.ServePhotosVideo(w, r, pa, assetID)
	})
}

func (b immichSupplyBackend) PhotosUpdateAssets(ctx context.Context, pa api.PhotosAuth, assetIDs []string, u api.PhotosAssetUpdate) error {
	integSessKeyedPhotosAuth(&pa)
	err := b.inner.PhotosUpdateAssets(ctx, pa, assetIDs, u)
	return b.establishAndRetry(ctx, pa, err, func() error {
		return b.inner.PhotosUpdateAssets(ctx, pa, assetIDs, u)
	})
}

func (b immichSupplyBackend) PhotosUpdateAsset(ctx context.Context, pa api.PhotosAuth, assetID string, u api.PhotosAssetUpdate) (api.PhotosAssetView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosUpdateAsset(ctx, pa, assetID, u)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosUpdateAsset(ctx, pa, assetID, u)
		return rerr
	}); err != nil {
		return api.PhotosAssetView{}, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosTrashAssets(ctx context.Context, pa api.PhotosAuth, assetIDs []string) error {
	integSessKeyedPhotosAuth(&pa)
	err := b.inner.PhotosTrashAssets(ctx, pa, assetIDs)
	return b.establishAndRetry(ctx, pa, err, func() error {
		return b.inner.PhotosTrashAssets(ctx, pa, assetIDs)
	})
}

func (b immichSupplyBackend) PhotosUploadCheck(ctx context.Context, pa api.PhotosAuth, req api.PhotosUploadCheckRequest) (api.PhotosUploadCheckResult, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosUploadCheck(ctx, pa, req)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosUploadCheck(ctx, pa, req)
		return rerr
	}); err != nil {
		return api.PhotosUploadCheckResult{}, err
	}
	return out, nil
}

// PhotosUpload 的供给触发词只有 mapping_missing(naslo-ecpcn ④ 的显式
// 例外):上传体是一次性流,首腿失败后 body 已被消费——backend_auth_invalid
// 触发的「重绑后重试」会用空/半截字节再传一次,那是数据面错误而不是自愈。
// 失效凭据如实上浮,用户重传即走新供给(mapping_missing 时首腿死在解析
// 绑定、一个字节都没读,重试安全——与流面同一前提)。
func (b immichSupplyBackend) PhotosUpload(ctx context.Context, pa api.PhotosAuth,
	meta api.PhotosUploadMeta, contentType string, body io.Reader) (api.PhotosUploadResult, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosUpload(ctx, pa, meta, contentType, body)
	if !integSessImmichMappingMissing(err) {
		return out, err
	}
	if err := b.establish(ctx, pa); err != nil {
		return api.PhotosUploadResult{}, err
	}
	out, err = b.inner.PhotosUpload(ctx, pa, meta, contentType, body)
	return out, err
}

func (b immichSupplyBackend) PhotosAlbums(ctx context.Context, pa api.PhotosAuth) ([]api.PhotosAlbumView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosAlbums(ctx, pa)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosAlbums(ctx, pa)
		return rerr
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosCreateAlbum(ctx context.Context, pa api.PhotosAuth, name, description string) (api.PhotosAlbumView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosCreateAlbum(ctx, pa, name, description)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosCreateAlbum(ctx, pa, name, description)
		return rerr
	}); err != nil {
		return api.PhotosAlbumView{}, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosAlbum(ctx context.Context, pa api.PhotosAuth, albumID string) (api.PhotosAlbumView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosAlbum(ctx, pa, albumID)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosAlbum(ctx, pa, albumID)
		return rerr
	}); err != nil {
		return api.PhotosAlbumView{}, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosUpdateAlbum(ctx context.Context, pa api.PhotosAuth, albumID string, name, description *string) (api.PhotosAlbumView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosUpdateAlbum(ctx, pa, albumID, name, description)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosUpdateAlbum(ctx, pa, albumID, name, description)
		return rerr
	}); err != nil {
		return api.PhotosAlbumView{}, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosDeleteAlbum(ctx context.Context, pa api.PhotosAuth, albumID string) error {
	integSessKeyedPhotosAuth(&pa)
	err := b.inner.PhotosDeleteAlbum(ctx, pa, albumID)
	return b.establishAndRetry(ctx, pa, err, func() error {
		return b.inner.PhotosDeleteAlbum(ctx, pa, albumID)
	})
}

func (b immichSupplyBackend) PhotosAddAlbumAssets(ctx context.Context, pa api.PhotosAuth, albumID string, assetIDs []string) (api.PhotosAlbumView, []api.PhotosAlbumAssetResultView, error) {
	integSessKeyedPhotosAuth(&pa)
	album, results, err := b.inner.PhotosAddAlbumAssets(ctx, pa, albumID, assetIDs)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		album, results, rerr = b.inner.PhotosAddAlbumAssets(ctx, pa, albumID, assetIDs)
		return rerr
	}); err != nil {
		return api.PhotosAlbumView{}, nil, err
	}
	return album, results, nil
}

func (b immichSupplyBackend) PhotosRemoveAlbumAssets(ctx context.Context, pa api.PhotosAuth, albumID string, assetIDs []string) (api.PhotosAlbumView, []api.PhotosAlbumAssetResultView, error) {
	integSessKeyedPhotosAuth(&pa)
	album, results, err := b.inner.PhotosRemoveAlbumAssets(ctx, pa, albumID, assetIDs)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		album, results, rerr = b.inner.PhotosRemoveAlbumAssets(ctx, pa, albumID, assetIDs)
		return rerr
	}); err != nil {
		return api.PhotosAlbumView{}, nil, err
	}
	return album, results, nil
}

func (b immichSupplyBackend) PhotosAlbumShareUsers(ctx context.Context, pa api.PhotosAuth, albumID string) ([]api.PhotosAlbumShareUserView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosAlbumShareUsers(ctx, pa, albumID)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosAlbumShareUsers(ctx, pa, albumID)
		return rerr
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosShareAlbum(ctx context.Context, pa api.PhotosAuth, albumID, userID, role string) (api.PhotosAlbumView, string, error) {
	integSessKeyedPhotosAuth(&pa)
	album, status, err := b.inner.PhotosShareAlbum(ctx, pa, albumID, userID, role)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		album, status, rerr = b.inner.PhotosShareAlbum(ctx, pa, albumID, userID, role)
		return rerr
	}); err != nil {
		return api.PhotosAlbumView{}, "", err
	}
	return album, status, nil
}

func (b immichSupplyBackend) PhotosUnshareAlbum(ctx context.Context, pa api.PhotosAuth, albumID, userID string) (api.PhotosAlbumView, string, error) {
	integSessKeyedPhotosAuth(&pa)
	album, status, err := b.inner.PhotosUnshareAlbum(ctx, pa, albumID, userID)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		album, status, rerr = b.inner.PhotosUnshareAlbum(ctx, pa, albumID, userID)
		return rerr
	}); err != nil {
		return api.PhotosAlbumView{}, "", err
	}
	return album, status, nil
}

func (b immichSupplyBackend) PhotosSearch(ctx context.Context, pa api.PhotosAuth, f api.PhotosSearchFilter) (api.PhotosSearchResult, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosSearch(ctx, pa, f)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosSearch(ctx, pa, f)
		return rerr
	}); err != nil {
		return api.PhotosSearchResult{}, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosPeople(ctx context.Context, pa api.PhotosAuth) ([]api.PhotosPersonView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosPeople(ctx, pa)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosPeople(ctx, pa)
		return rerr
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosPerson(ctx context.Context, pa api.PhotosAuth, personID string) (api.PhotosPersonView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosPerson(ctx, pa, personID)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosPerson(ctx, pa, personID)
		return rerr
	}); err != nil {
		return api.PhotosPersonView{}, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosMemories(ctx context.Context, pa api.PhotosAuth) ([]api.PhotosMemoryView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosMemories(ctx, pa)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosMemories(ctx, pa)
		return rerr
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosMap(ctx context.Context, pa api.PhotosAuth) ([]api.PhotosMapMarkerView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosMap(ctx, pa)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosMap(ctx, pa)
		return rerr
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosLibraries(ctx context.Context, pa api.PhotosAuth) ([]api.PhotosLibraryView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosLibraries(ctx, pa)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosLibraries(ctx, pa)
		return rerr
	}); err != nil {
		return nil, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosCreateLibrary(ctx context.Context, pa api.PhotosAuth, req api.PhotosLibraryCreate) (api.PhotosLibraryView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosCreateLibrary(ctx, pa, req)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosCreateLibrary(ctx, pa, req)
		return rerr
	}); err != nil {
		return api.PhotosLibraryView{}, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosUpdateLibrary(ctx context.Context, pa api.PhotosAuth, libraryID string, req api.PhotosLibraryUpdate) (api.PhotosLibraryView, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosUpdateLibrary(ctx, pa, libraryID, req)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosUpdateLibrary(ctx, pa, libraryID, req)
		return rerr
	}); err != nil {
		return api.PhotosLibraryView{}, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosDeleteLibrary(ctx context.Context, pa api.PhotosAuth, libraryID string) error {
	integSessKeyedPhotosAuth(&pa)
	err := b.inner.PhotosDeleteLibrary(ctx, pa, libraryID)
	return b.establishAndRetry(ctx, pa, err, func() error {
		return b.inner.PhotosDeleteLibrary(ctx, pa, libraryID)
	})
}

func (b immichSupplyBackend) PhotosScanLibrary(ctx context.Context, pa api.PhotosAuth, libraryID string) (api.PhotosScanState, error) {
	integSessKeyedPhotosAuth(&pa)
	out, err := b.inner.PhotosScanLibrary(ctx, pa, libraryID)
	if err := b.establishAndRetry(ctx, pa, err, func() error {
		var rerr error
		out, rerr = b.inner.PhotosScanLibrary(ctx, pa, libraryID)
		return rerr
	}); err != nil {
		return api.PhotosScanState{}, err
	}
	return out, nil
}

func (b immichSupplyBackend) PhotosTrashRestore(ctx context.Context, pa api.PhotosAuth, assetIDs []string) error {
	integSessKeyedPhotosAuth(&pa)
	err := b.inner.PhotosTrashRestore(ctx, pa, assetIDs)
	return b.establishAndRetry(ctx, pa, err, func() error {
		return b.inner.PhotosTrashRestore(ctx, pa, assetIDs)
	})
}

func (b immichSupplyBackend) PhotosTrashEmpty(ctx context.Context, pa api.PhotosAuth) error {
	integSessKeyedPhotosAuth(&pa)
	err := b.inner.PhotosTrashEmpty(ctx, pa)
	return b.establishAndRetry(ctx, pa, err, func() error {
		return b.inner.PhotosTrashEmpty(ctx, pa)
	})
}

// --- 撤销级联(OnRevoke 观察者的两条集成腿,同形各自实现)--------------

// revokeJellyfinBackendSessions 是 jellyfin 撤销级联腿:按 principal 枚
// 举绑定行(全部已登记实例),哈希命中(tokenHash 非空时)或主体维度
// (tokenHash 为空)逐行 RevokeSession。任何失败只记录(§4.3:153:隔离
// 已提交,记录未了结事实),不上抛不重试——观察者没有应答路径,失败让
// 它可见就是编排侧的全部诚实。
func revokeJellyfinBackendSessions(db *sqlite.DB, jf *jellyfinint.Service, principalUID, tokenHash string) {
	ctx := context.Background() // 脱离触发撤销的请求(观察者契约,README §4.3)
	store := jellyfinint.NewStore(db)
	instances, err := store.ListInstances(ctx)
	if err != nil {
		log.Printf("nasd: jellyfin session cascade: instance enumeration failed; upstream sessions may outlive the naslo-side isolation (operation_uncertain): principal=%s err=%v",
			principalUID, err)
		return
	}
	for _, st := range instances {
		bindings, err := store.ListSessionBindingsOfPrincipal(ctx, st.AppInstanceUID, principalUID)
		if err != nil {
			log.Printf("nasd: jellyfin session cascade: binding enumeration failed (operation_uncertain): principal=%s instance=%s err=%v",
				principalUID, st.AppInstanceUID, err)
			continue
		}
		pending, err := (sessionchange.Store{DB: db, Kind: "jellyfin"}).List(ctx, st.AppInstanceUID, principalUID)
		if err != nil {
			log.Printf("nasd: jellyfin session cascade: pending credential enumeration failed (operation_uncertain): principal=%s err=%v", principalUID, err)
			continue
		}
		sessionIDs := make(map[string]struct{})
		for _, binding := range bindings {
			sessionIDs[binding.SessionID] = struct{}{}
		}
		for _, change := range pending {
			sessionIDs[change.SessionID] = struct{}{}
		}
		for sessionID := range sessionIDs {
			if tokenHash != "" && sessionID != tokenHash {
				continue // 其他 naslo 会话的绑定:逐会话撤销不外溢(绑定键与 tokenHash 同词,直接相等)
			}
			if err := jf.RevokeSession(ctx, sessionID); err != nil {
				log.Printf("nasd: jellyfin session cascade: backend session revocation failed (operation_uncertain; the naslo session is already dead): principal=%s err=%v",
					principalUID, err)
				recordUncertainBackendRevocation(ctx, db, "jellyfin", st.AppInstanceUID, principalUID, sessionID, err)
			}
		}
	}
}

// revokeImmichBackendSessions 是 immich 撤销级联腿(与 jellyfin 腿同形、
// 各自实现;immich.md §6.5:登出撤销该 session 的 Immich accessToken,
// 读回确认由 RevokeSession 内建的绑定删除后复读与真竖切的上游读回钉)。
func revokeImmichBackendSessions(db *sqlite.DB, svc *immichint.Service, principalUID, tokenHash string) {
	ctx := context.Background()
	store := immichint.NewStore(db)
	instances, err := store.ListInstances(ctx)
	if err != nil {
		log.Printf("nasd: immich session cascade: instance enumeration failed; upstream sessions may outlive the naslo-side isolation (operation_uncertain): principal=%s err=%v",
			principalUID, err)
		return
	}
	for _, st := range instances {
		bindings, err := store.ListSessionBindingsOfPrincipal(ctx, st.AppInstanceUID, principalUID)
		if err != nil {
			log.Printf("nasd: immich session cascade: binding enumeration failed (operation_uncertain): principal=%s instance=%s err=%v",
				principalUID, st.AppInstanceUID, err)
			continue
		}
		pending, err := (sessionchange.Store{DB: db, Kind: "immich"}).List(ctx, st.AppInstanceUID, principalUID)
		if err != nil {
			log.Printf("nasd: immich session cascade: pending credential enumeration failed (operation_uncertain): principal=%s err=%v", principalUID, err)
			continue
		}
		sessionIDs := make(map[string]struct{})
		for _, binding := range bindings {
			sessionIDs[binding.SessionID] = struct{}{}
		}
		for _, change := range pending {
			sessionIDs[change.SessionID] = struct{}{}
		}
		for sessionID := range sessionIDs {
			if tokenHash != "" && sessionID != tokenHash {
				continue // 绑定键与 tokenHash 同词,直接相等
			}
			if err := svc.RevokeSession(ctx, sessionID); err != nil {
				log.Printf("nasd: immich session cascade: backend session revocation failed (operation_uncertain; the naslo session is already dead): principal=%s err=%v",
					principalUID, err)
				recordUncertainBackendRevocation(ctx, db, "immich", st.AppInstanceUID, principalUID, sessionID, err)
			}
		}
	}
}

// recordUncertainBackendRevocation 把级联撤销失败的未了结事实落 audit_events
// (naslo-d1f6):上游撤销已进入执行而效果无法证明 = §12 审计 result 词汇的
// UNCERTAIN 唯一语义,行词为 action=session.revoke + result=UNCERTAIN——
// 该词汇对(action 与 result 词)在迁移链 DDL CHECK(v012 铸造、v062 收尾)
// 与域白名单里均已存在,零迁移零新表。载体裁决依据:
//
//   - journal 过渡行(sessionchange,REVOKING)是机器恢复态:下一拍级联按
//     pending 行重试,但结算是 DeleteIntegrationSessionChange——台账随了结
//     消失,不构成可查询的事实台账;且无任何 operator 查询面。
//   - audit_events 追加恒存,读回面现成:管理员经既有
//     GET /api/v1/audit-events?action=session.revoke&result=UNCERTAIN
//     随时重新观察(重新观察入口 = 至少可查询,零新端点)。
//   - 写入形状同 wiring.go sessionRevocationAuditor 的事后落账先例:独立
//     Mutate 包 audit.AppendTx;审计写失败只记日志 loudly,不回滚不重试
//     ——上游撤销已发生,观察者无应答路径;此时未了结事实退回仅进程日志,
//     与修复前同级,不更糟。
//
// source=SYSTEM、actor 缺席:级联在脱离请求的观察者 goroutine 里跑,原撤销
// 的触发者此处不可解析(doc.go「宁可 actor 缺席,不可伪造 actor」);主体、
// 实例、后端词与失败原因进 details。枚举失败腿(instance/binding/pending)
// 不落 UNCERTAIN:§12 词汇契约钉死 UNCERTAIN 仅用于「副作用已进入执行」,
// 未知集合的撤销从未派发,记 UNCERTAIN 是词汇污染,维持日志留痕。
func recordUncertainBackendRevocation(ctx context.Context, db *sqlite.DB, backend, instanceUID, principalUID, sessionID string, cause error) {
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		return audit.AppendTx(ctx, tx, audit.Event{
			Source: audit.SourceSystem,
			Action: audit.ActionSessionRevoke,
			Target: sessionID,
			Result: audit.ResultUncertain,
			Details: map[string]string{
				"backend":   backend,
				"instance":  instanceUID,
				"principal": principalUID,
				"reason":    auditSingleLineReason(cause),
			},
		})
	})
	if err != nil {
		log.Printf("nasd: %s session cascade: uncertain-revocation audit write failed (unresolved fact only in the process log): session=%s principal=%s err=%v",
			backend, sessionID, principalUID, err)
	}
}

// auditSingleLineReason 把上游错误渲染成审计可收的单行 reason(控制字符折
// 空格,512 字节封顶,断尾按 UTF-8 回退):validateFreeText 拒控制字符与
// 超限自由文本,直接透传 err.Error() 会因上游报文换行/超长把整条未了结
// 事实挡在审计门外——截断只丢修饰,不丢「谁/哪条/为何未了结」。
func auditSingleLineReason(cause error) string {
	s := strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7f {
			return ' '
		}
		return r
	}, cause.Error())
	if len(s) > 512 {
		s = strings.ToValidUTF8(s[:512], "")
	}
	return s
}

// --- 活动流撤销/到期联动(naslo-hy2a;architecture.md §7 字节流半边)-----

// streamRevocationObserver 是 Media/Photos 在途流的撤销观察者(装配把它
// 注册进 SessionStore.OnRevoke):单会话撤销(非空哈希)→ CancelSession,
// 主体全撤(空哈希 = 该主体全部会话消亡的 OnRevoke 契约)→ CancelPrincipal
// ——键词汇一致:api 层给在途流打的是 auth.TokenHashHex(cookie) 标,
// 观察者收到的哈希分支凭同一词命中。
//
// 纪律:同步零 I/O——撤销回调里只投递 context 取消信号(注册表纯内存),
// 不 join 流 goroutine、不等上游网络 I/O(SSE 关流观察者同款;上游会话
// 撤销腿另在异步观察者里跑)。取消后的流收尾(上游请求中止、拷贝断、
// 响应关)由各自 goroutine 异步完成,永不拖慢撤销路径。
func streamRevocationObserver(streams *appstream.Registry) func(principalUID, tokenHash string) {
	return func(principalUID, tokenHash string) {
		if tokenHash == "" {
			streams.CancelPrincipal(principalUID)
			return
		}
		streams.CancelSession(tokenHash)
	}
}

// sweepExpiredStreams 是会话到期的在途流清扫单步(装配侧周期循环的步进
// 函数,时钟注入,测试可直接调用):到期判定在域是纯惰性(Resolve 拒绝
// 时才标 EXPIRED),在途流不再发请求永远等不来那次判定——本步从 DB(行
// 是唯一权威:他处活动推进滑窗后同会话自然落出查询)取「事实上已过期」
// 的 ACTIVE 会话哈希,逐个取消注册表里的匹配在途流。EXPIRED 状态的持久
// 化仍归域的惰性路径,本步只读不写。查询失败记日志不停摆(下一拍重扫;
// 撤销路径的即时联动不受影响,到期清扫只是它的节律补充)。
func sweepExpiredStreams(ctx context.Context, sessions *auth.SessionStore, streams *appstream.Registry, now time.Time) int {
	hashes, err := sessions.ExpiredSessionHashes(ctx, now)
	if err != nil {
		log.Printf("nasd: appstream expiry sweep: session probe failed; in-flight streams kept until next tick: %v", err)
		return 0
	}
	n := 0
	for _, h := range hashes {
		n += streams.CancelSession(h)
	}
	return n
}

// sseProbeTimeout 约束 SSE 会话存续复验的哈希行读(一条主键读的上界;
// 求值卡死只吊住它自己那条流),可见性求值 visibilityEvalTimeout 同量级。
const sseProbeTimeout = 5 * time.Second

// sseSessionProbe 是 SSE 活动流的会话存续复验缝(naslo-g9yb;
// architecture.md §7「NAS 会话失效……关闭对应活动流」的到期半边,SSE
// 流那条):SSE 流建立后只鉴权一次,会话到期判定在域是纯惰性(只在
// 下一次 HTTP 请求 Resolve 时标 EXPIRED),静默长流永远等不来那次判
// 定——Hub 在订阅起点与心跳节拍上经本缝复验订阅打标的会话 token 哈希
// (SessionIDOf/TokenHashHex 同词)。复验走 SessionAlive 只读面:不滑
// idle 窗、不标终态——复验不是续命。判定见单步 sseSessionProbeStep
// (时钟注入,测试直接调用):已验证的会话消亡 → 非 nil error(流写
// RESYNC 归还客户端重读状态);行读失败记日志不放行也不拆流,下一拍
// 重验(sweepExpiredStreams 同裁决:基础设施失败不是已验证的会话消亡,
// 盲拆会把瞬态读故障放大成全线拆流)。
func sseSessionProbe(sessions *auth.SessionStore) func(string) error {
	return func(tokenHash string) error {
		ctx, cancel := context.WithTimeout(context.Background(), sseProbeTimeout)
		defer cancel()
		return sseSessionProbeStep(ctx, sessions, tokenHash, time.Now())
	}
}

// sseSessionProbeStep 是 SSE 会话存续复验的单步(时钟注入,
// sweepExpiredStreams 同姿势)。
func sseSessionProbeStep(ctx context.Context, sessions *auth.SessionStore, tokenHash string, now time.Time) error {
	alive, err := sessions.SessionAlive(ctx, tokenHash, now)
	if err != nil {
		log.Printf("nasd: sse session probe: session row read failed; stream kept until the next tick: %v", err)
		return nil
	}
	if !alive {
		return errs.E(errs.CodeUnauthorized,
			"nasd: the session riding this event stream is no longer alive")
	}
	return nil
}

// --- 装配点(供 wiring.go 调用)------------------------------------------

// mountMediaAssembly 在 newMediaAssembly 产物之上安装供给装饰器:newMedia
// Assembly 构建的 api 面挎的是裸投影适配器,本函数以同一集成服务重建同
// 一 api 面(依赖同形:session 门与授权门同词),Backend 换成供给装饰器
// ——重建的服务不持有任何资源,被替换的内层面是纯值(无 goroutine/无
// 文件),装配期替换零泄漏。授权门与 media_wiring.go 内联门同形(本票写
// 集不含该文件):当前产品词汇下持 rights.RightManageMedia 的主体 =
// ADMIN 角色,角色逐次读不缓存。
//
// streams(naslo-hy2a):在途流注册表,必传(编译期钉死生产装配——撤销/
// 到期联动是 §7 的硬要求,不允许新装配静默缺席;竖切等隔离装配传 nil,
// api 面行为与逐请求会话门一致)。传入即与 TokenHash 成对注入 api 面。
func mountMediaAssembly(db *sqlite.DB, dataDir, composeRoot, ver string,
	sessions *auth.SessionStore, creds *auth.Store, streams *appstream.Registry) (*api.MediaService, *jellyfinint.Service, error) {
	// 存量绑定键归一先于一切供给/查找(naslo-30m5):两表(含另一侧
	// photos,photos mount 可能因应用未启用而不装配)在接流前必须恒为
	// 哈希形态;归一失败 = 启动失败,不带混合形态服务。
	if err := normalizeIntegrationSessionBindingKeys(context.Background(), db); err != nil {
		return nil, nil, err
	}
	_, jfSvc, err := newMediaAssembly(db, dataDir, composeRoot, ver, sessions, creds)
	if err != nil {
		return nil, nil, err
	}
	deps := api.MediaDeps{
		Backend: jellyfinSupplyBackend{
			inner: mediaBackendAdapter{jf: jfSvc},
			jf:    jfSvc,
			creds: creds,
		},
		Sessions:     sessionResolverAdapter{Sessions: sessions, Creds: creds},
		Authorize:    mediaManageAuthorizer(db),
		AuthorizeUse: mediaUsageAuthorizer(db),
	}
	if streams != nil {
		deps.Streams = streams
		deps.TokenHash = auth.TokenHashHex
	}
	mediaSvc, err := api.NewMediaService(deps)
	if err != nil {
		return nil, nil, err
	}
	return mediaSvc, jfSvc, nil
}

// mediaManageAuthorizer 与 media_wiring.go newMediaAssembly 的管理授权门
// 同形(naslo-6xx.11:官方应用的管理权与用户内容权分开授权;本票写集不
// 含该文件,供给装配点重建 api 面时以同形闭包注入;词与拒绝语义逐字一
// 致,principal_roles 行逐次读不缓存)。
func mediaManageAuthorizer(db *sqlite.DB) func(ctx context.Context, uid string) error {
	return func(ctx context.Context, uid string) error {
		role, ok, err := identity.PrincipalRole(ctx, db, uid)
		if err != nil {
			return err
		}
		if !ok || role != identity.RoleAdmin {
			return errs.E(errs.CodePermissionDenied,
				"media: managing the media app requires the admin role ("+rights.RightManageMedia+")",
				"principal", uid)
		}
		return nil
	}
}

// mediaUsageAuthorizer 是媒体应用使用权的逐请求授权门(naslo-uw6y;
// architecture.md §7:应用专用 API 入口逐请求复验「会话、用户状态和应用
// 授权」——会话与用户状态由会话门复验,本门补应用授权)。装配 identity
// 权利事实:当前产品词汇下持 rights.RightUseMedia(media.use)的主体 =
// 持产品角色(ADMIN/USER)的 NAS 用户主体——逐 App 使用权授权词表尚未
// 落地,登录用户主体即持权;协议专用账户无角色,typed 拒绝(architecture
// .md §6.1 能力表「使用 App:协议专用账户=否」)。principal_roles 行逐次
// 读不缓存(管理门同款);拒绝 typed PERMISSION_DENIED 带 principal。
func mediaUsageAuthorizer(db *sqlite.DB) func(ctx context.Context, uid string) error {
	return func(ctx context.Context, uid string) error {
		role, ok, err := identity.PrincipalRole(ctx, db, uid)
		if err != nil {
			return err
		}
		if !ok || (role != identity.RoleAdmin && role != identity.RoleUser) {
			return errs.E(errs.CodePermissionDenied,
				"media: using the media app requires the app usage right ("+rights.RightUseMedia+")",
				"principal", uid)
		}
		return nil
	}
}

// mountPhotosAssembly 在 newPhotosAssembly 产物之上安装供给装饰器
// (mountMediaAssembly 同款裁决:重建 api 面,Backend 换供给装饰器)。
// 授权门与 photos_wiring.go 内联门同形(rights.RightManagePhotos =
// ADMIN 角色)。streams 语义见 mountMediaAssembly(naslo-hy2a:必传,
// 编译期钉死生产装配;隔离装配传 nil)。
func mountPhotosAssembly(db *sqlite.DB, dataDir, composeRoot string,
	sessions *auth.SessionStore, creds *auth.Store, streams *appstream.Registry,
	publishers ...api.PhotosChangePublisher) (*api.PhotosService, *immichint.Service, error) {
	// 存量绑定键归一(mountMediaAssembly 同注:幂等,重复归一是无害的
	// 成员扫描;失败 = 启动失败)。
	if err := normalizeIntegrationSessionBindingKeys(context.Background(), db); err != nil {
		return nil, nil, err
	}
	_, imSvc, err := newPhotosAssembly(db, dataDir, composeRoot, sessions, creds)
	if err != nil {
		return nil, nil, err
	}
	var publisher api.PhotosChangePublisher
	if len(publishers) > 0 {
		publisher = publishers[0]
	}
	deps := api.PhotosDeps{
		Backend: immichSupplyBackend{
			inner: photosBackendAdapter{svc: imSvc, db: db},
			svc:   imSvc,
			creds: creds,
		},
		Sessions:     sessionResolverAdapter{Sessions: sessions, Creds: creds},
		Events:       publisher,
		Authorize:    photosManageAuthorizer(db),
		AuthorizeUse: photosUsageAuthorizer(db),
	}
	if streams != nil {
		deps.Streams = streams
		deps.TokenHash = auth.TokenHashHex
	}
	photosSvc, err := api.NewPhotosService(deps)
	if err != nil {
		return nil, nil, err
	}
	return photosSvc, imSvc, nil
}

// photosManageAuthorizer 与 photos_wiring.go newPhotosAssembly 的管理授
// 权门同形(见 mediaManageAuthorizer 注)。
func photosManageAuthorizer(db *sqlite.DB) func(ctx context.Context, uid string) error {
	return func(ctx context.Context, uid string) error {
		role, ok, err := identity.PrincipalRole(ctx, db, uid)
		if err != nil {
			return err
		}
		if !ok || role != identity.RoleAdmin {
			return errs.E(errs.CodePermissionDenied,
				"photos: managing the photos app requires the admin role ("+rights.RightManagePhotos+")",
				"principal", uid)
		}
		return nil
	}
}

// photosUseRightHeld 是相册应用使用权(RightUsePhotos)的同源事实判定
// 核:主体角色 ∈ {ADMIN, USER}。photosUsageAuthorizer(逐请求授权门)与
// 分享目标的资格过滤/拒绝(photos_wiring.go,naslo-syks5)共用这一个
// 事实源——两处判定不漂移。
func photosUseRightHeld(ctx context.Context, db *sqlite.DB, uid string) (bool, error) {
	role, ok, err := identity.PrincipalRole(ctx, db, uid)
	if err != nil {
		return false, err
	}
	return ok && (role == identity.RoleAdmin || role == identity.RoleUser), nil
}

// photosUsageAuthorizer 是相册应用使用权的逐请求授权门(naslo-uw6y;
// mediaUsageAuthorizer 同形,词与拒绝逐字一致,rights.RightUsePhotos)。
func photosUsageAuthorizer(db *sqlite.DB) func(ctx context.Context, uid string) error {
	return func(ctx context.Context, uid string) error {
		held, err := photosUseRightHeld(ctx, db, uid)
		if err != nil {
			return err
		}
		if !held {
			return errs.E(errs.CodePermissionDenied,
				"photos: using the photos app requires the app usage right ("+rights.RightUsePhotos+")",
				"principal", uid)
		}
		return nil
	}
}
