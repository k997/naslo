// gateway.go — §5.8 播放资源网关。
//
// 契约(逐字执行):浏览器不拿 Jellyfin token,也不直接访问 Jellyfin
// URL。PlaybackInfo → nasd 验证 upstream 属于当前实例 → 短期 opaque
// ticket →(HLS/DASH playlist 中的子资源再 ticket 化)→ Browser 请求
// /api/media/resources/{ticket} → nasd 再次校验 Naslo session → 带普
// 通用户 Jellyfin token 流式访问 upstream。
//
// ticket 绑定(jellyfin.md §5.8 逐字表):
//
//	naslo_session_id / principal_uid / app_instance_uid /
//	backend_session_ref / upstream_resource / play_session_id /
//	expiry / method 与 range 约束
//
// 纪律(README §8 逐条):
//   - ticket 不包含明文 token 或 upstream URL(资源只存在 ticket 内);
//   - 每次资源请求重新校验 Naslo session 与绑定活性(撤销即断流);
//   - 只放行本集成在 PlaybackInfo 决策中登记的 scheme/host/path——
//     不存在 /api/proxy?url=<arbitrary>(禁止开放任意 URL 代理);
//   - 流式传输,不整文件读入内存;Range/If-Range 透传;保留合法的
//     Content-Range/Content-Length/Content-Type/ETag/Last-Modified/
//     Accept-Ranges;200/206/304/416 正确传递;
//   - 丢弃后端 Set-Cookie 与认证头;不跟随上游重定向(3xx typed 拒);
//   - 上游 401/403 不改用管理凭据重试(结构性:本文件只持有用户
//     session 面);
//   - m3u8 主清单/子清单/分片/解密密钥/字幕子资源全部再 ticket 化(密
//     钥与字幕子资源住在 #EXT-X-KEY / #EXT-X-MEDIA / #EXT-X-SESSION-KEY
//     注释行的 URI="…" 属性,词形 12.1.0 实测,gateway_hls_test.go 头
//     注存证;词表外带 URI 属性的 TAG 同路改写,改写后残留凭据词形的清
//     单整份 typed 拒绝,naslo-zeay);上游把用户 token 以 ApiKey= 明文
//     内嵌在各级 URL(实测)——改写时逐级剥除。
package jellyfin

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"fmt"
	"io"
	"log"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
)

// ticketTTL 是资源 ticket 的空闲寿命。通过 session 校验的资源请求会
// 滑动续期;长时间没有资源请求时 ticket 过期(§5.8 "短期有效")。
const ticketTTL = 10 * time.Minute

// maxPlaylistBytes 是 playlist 改写的读上限(HLS 清单是文本;超界 =
// 不是本契约的 playlist)。
const maxPlaylistBytes = 4 << 20

// maxActiveTickets 是进程内活跃 ticket 总量预算(naslo-ac4p)。预算计
// g.tickets 的全部条目:根票(播放/下载/图片)与 playlist 逐行子票住
// 同一 map——清单每次服务都为每行重铸子票,子票若不计数,持有效根票
// 者重放清单即可无界放大,「总量有界」不成立。清扫过期票后仍超预算 =
// typed SERVER_BUSY 拒绝新铸(诚实降级;不静默淘汰最旧——被淘汰者的
// 活动流会无声中断)。既有票的 lookup/renew 不受影响:续期不新增条
// 目,空闲票按 TTL 过期释放预算(拒绝的恢复条件可证明,非永久)。
// images 键与 tickets 的图片子集 1:1(purgeExpiredLocked 同步清孤儿),
// 不计第二份。
const maxActiveTickets = 64 << 10

// 清扫摊销(naslo-0r9p):put/putImage 每次铸造都持 g.mu 全表清扫过期
// 票时,一次大清单服务(servePlaylist 逐行 put;行数上限 ~
// maxPlaylistBytes/最短行)在锁内做 行数×O(票总量) 次迭代——满票存储
// 下千万次迭代,lookup/renew/serve 共用 g.mu 的全部媒体请求被串行阻塞。
// 摊销判定(maybePurgeLocked):距上次清扫超过 purgeInterval,或上次清
// 扫后累计插入达 purgeInsertBudget,二者其一到点才清扫。
//
// 预算推导(对照 reserveLocked 语义):清扫只删过期条目,活跃票永不被
// 挤掉(naslo-ac4p 的不淘汰语义不变);reserveLocked 按 len(g.tickets)
// 拒绝新铸,总量恒受 maxActiveTickets 硬封顶——清扫间隙里滞留的过期票
// 只是暂时占用预算计数,不能把存储推过上限。两次清扫之间至多
// purgeInsertBudget 次插入,摊到每次铸造的锁内成本 = O(1) 铸造 + 至多
// maxActiveTickets/purgeInsertBudget 次 map 迭代;一次 N 行清单服务的
// 持锁迭代 O(N×(该比值+1)),与票总量无关。滞留过期票最多使新铸提前
// 吃到 SERVER_BUSY,滞留时长受 purgeInterval 封顶:过期后
// purgeInterval 内的首次铸造即触发清扫释放预算——「预算随空闲票过期释
// 放」的恢复条件仍可证明,非永久拒绝(纪律 4)。
const (
	// purgeInterval 是时间维度的摊销阈值 = 过期票滞留(占用预算)的最
	// 坏时长。取 ticketTTL/10:远小于空闲寿命;清扫速率上限
	// (每 purgeInterval 至多一次 O(maxActiveTickets) 全表遍历)对锁
	// 预算可忽略。
	purgeInterval = ticketTTL / 10
	// purgeInsertBudget 是插入维度的摊销阈值:每 maxActiveTickets/16
	// 次插入至多一次全表清扫,摊到每次铸造至多 16 次 map 迭代。
	purgeInsertBudget = maxActiveTickets / 16
)

// Gateway 是播放资源网关。内存 ticket 存储是刻意的持久化取舍:ticket
// 是短命授权面(nasd 重启即失效,客户端重新 prepare 播放),协调状态
// 的持久面在 store.go——不把短命票据写成第二控制面(v025 表不收它)。
type Gateway struct {
	// resolve 在每次资源请求时解析(并隐式验证)naslo session 的当前
	// 后端用户 token:撤销/过期 → typed 拒绝 → 活动流被关闭(§5.8
	// "Naslo session 过期、撤销或权限变化时关闭活动流")。
	resolve func(ctx context.Context, sessionID, principalUID, instanceUID string) (userToken string, err error)

	// base 是上游实例基址(决策与取资源同一实例;装配注入)。
	base func(ctx context.Context, instanceUID string) (string, *http.Client, error)

	// prefix 是产品资源路由前缀(§5.12 GET /api/media/resources/{ticket};
	// playlist 改写产出该前缀的 URL,产品路由契约,非上游内部路由)。
	prefix string

	// identity 是安装级身份;资源请求按 ticket 的实例和 session 派生 DeviceId。
	// 上游请求的 DeviceId 恒在场;实测缺失即 ArgumentNullException。
	identity clientIdentity

	mu      sync.Mutex
	tickets map[string]resourceTicket
	images  map[imageTicketKey]string

	// 清扫摊销状态(naslo-0r9p;lastPurgeAt 零值使首次铸造必清扫):
	// insertsSincePurge 只计实际新增条目(putImage 去重命中不计——它不
	// 增长存储);purgeCount 是清扫实际执行计数,测试据此断言单次服务
	// 的持锁清扫有界(票面验收),生产逻辑不读。
	lastPurgeAt       time.Time
	insertsSincePurge int
	purgeCount        int

	now func() time.Time
}

type imageTicketKey struct {
	SessionID    string
	PrincipalUID string
	InstanceUID  string
	BackendRef   string
	ItemID       string
	ImageType    string
	ImageIndex   int
	Tag          string
}

// resourceTicket 是一张 ticket 的绑定面(§5.8 绑定表逐字)。
type resourceTicket struct {
	SessionID     string
	PrincipalUID  string
	InstanceUID   string
	BackendRef    string
	UpstreamPath  string // 容器内路径+查询(不含 scheme/host:只属于登记实例)
	UpstreamQuery url.Values
	PlaySessionID string
	ExpiresAt     time.Time
	AllowRange    bool
	IsPlaylist    bool // m3u8:响应体需要逐行再 ticket 化
	IsImage       bool // 图片路径来自 ImageURL 白名单,尺寸只允许受限 query
	ImageTag      string
}

// ImageTicketRequest 是经 ImageTags 验证后签发的单张图片请求。Index
// 仅用于 12.1 的多张 Backdrop 图,其余 imageType 不携带索引。
type ImageTicketRequest struct {
	ItemID string
	Type   string
	Index  *int
	Tag    string
}

// NewGateway 构造网关。resolve/base 的语义见字段注释;prefix 缺省为
// §5.12 产品路由。
func NewGateway(identity clientIdentity,
	resolve func(ctx context.Context, sessionID, principalUID, instanceUID string) (string, error),
	base func(ctx context.Context, instanceUID string) (string, *http.Client, error)) *Gateway {
	return &Gateway{
		resolve:  resolve,
		base:     base,
		prefix:   "/api/media/resources/",
		identity: identity,
		tickets:  make(map[string]resourceTicket),
		images:   make(map[imageTicketKey]string),
		now:      time.Now,
	}
}

// IssueTicket 由播放决策铸造根 ticket(PlaybackInfo 之后、客户端拿到
// 播放 URL 之前;Range 约束按资源类型钉:根播放资源允许 Range)。HEAD
// 不设票面开关:方法门在 ServeResource 放行 GET/HEAD,HEAD 等价同票
// GET 的头语义、无 body(naslo-6xx.32)——播放器以 Range/HEAD 探测。
func (g *Gateway) IssueTicket(dec PlaybackDecision, sessionID, principalUID, instanceUID, backendRef string) (string, error) {
	if dec.UpstreamPath == "" {
		return "", errs.E(errs.CodeInternal, "jellyfin: playback decision carries no upstream resource")
	}
	t := resourceTicket{
		SessionID:     sessionID,
		PrincipalUID:  principalUID,
		InstanceUID:   instanceUID,
		BackendRef:    backendRef,
		UpstreamPath:  dec.UpstreamPath,
		UpstreamQuery: dec.UpstreamQuery,
		PlaySessionID: dec.PlaySessionID,
		ExpiresAt:     g.now().Add(ticketTTL),
		AllowRange:    true,
		IsPlaylist:    strings.Contains(dec.Container, "m3u8") || strings.HasSuffix(strings.ToLower(dec.UpstreamPath), ".m3u8"),
	}
	return g.put(t)
}

// IssueDownloadTicket 为「下载原文件」铸造资源 ticket(naslo-6xx.6.2;
// §5.6 GET /Items/{itemId}/Download + §5.8 网关同机制——不发明第二条出
// 口:同一个 ticket 绑定面、同一条 resources 路由、同样的每次请求会话
// 重验)。上游的下载权限是真实执行点(EnableContentDownloading=false →
// 上游 403 typed 透传,§5.3);本方法只登记资源与绑定。
func (g *Gateway) IssueDownloadTicket(sessionID, principalUID, instanceUID, backendRef, itemID string) (string, error) {
	if itemID == "" {
		return "", errs.E(errs.CodeInternal, "jellyfin: download ticket requires an item id")
	}
	t := resourceTicket{
		SessionID:     sessionID,
		PrincipalUID:  principalUID,
		InstanceUID:   instanceUID,
		BackendRef:    backendRef,
		UpstreamPath:  "/Items/" + itemID + "/Download",
		UpstreamQuery: url.Values{},
		ExpiresAt:     g.now().Add(ticketTTL),
		AllowRange:    true,
	}
	return g.put(t)
}

// IssueImageTicket 只签发 Jellyfin 12.1 GetItemImage 白名单资源。服务层
// 先验证 Naslo session,tag 来自同一授权读取中的 ImageTags;客户端只
// 得到 opaque ticket 和 tag 缓存键,不能提交任意上游路径。
func (g *Gateway) IssueImageTicket(sc sessionContext, in ImageTicketRequest) (string, error) {
	if in.Tag == "" {
		return "", errs.E(errs.CodeSchemaInvalid, "jellyfin: image ticket requires an ImageTags cache tag")
	}
	path, query := ImageURL(in.ItemID, in.Type)
	if in.Index != nil {
		path, query = ImageURLAtIndex(in.ItemID, in.Type, *in.Index)
	}
	if path == "" || !imageResourcePath(path) {
		return "", errs.E(errs.CodeSchemaInvalid, "jellyfin: image ticket path is outside the 12.1 image route")
	}
	query.Set("tag", in.Tag)
	query.Set("quality", "96")
	t := resourceTicket{
		SessionID: sc.binding.SessionID, PrincipalUID: sc.binding.PrincipalUID,
		InstanceUID: sc.binding.AppInstanceUID, BackendRef: sc.binding.BackendSessionRef,
		UpstreamPath: path, UpstreamQuery: query, ExpiresAt: g.now().Add(ticketTTL),
		ImageTag: in.Tag, IsImage: true, AllowRange: true,
	}
	index := -1
	if in.Index != nil {
		index = *in.Index
	}
	id, err := g.putImage(imageTicketKey{
		SessionID: sc.binding.SessionID, PrincipalUID: sc.binding.PrincipalUID,
		InstanceUID: sc.binding.AppInstanceUID, BackendRef: sc.binding.BackendSessionRef,
		ItemID: in.ItemID, ImageType: in.Type, ImageIndex: index, Tag: in.Tag,
	}, t)
	if err != nil {
		return "", err
	}
	return g.prefix + id + "?" + url.Values{"tag": []string{in.Tag}}.Encode(), nil
}

func imageResourcePath(path string) bool {
	parts := strings.Split(path, "/")
	return len(parts) == 5 && parts[0] == "" && parts[1] == "Items" && validImageItemID(parts[2]) &&
		parts[3] == "Images" && validImageType(parts[4])
}

// put 铸造 opaque ticket(256-bit 随机;不含 token/URL 明文)。随机数
// 在锁外读取;持锁段只做清扫摊销判定、预算检查与一次 map 写
// (naslo-0r9p:不再每次铸造全表清扫)。
func (g *Gateway) put(t resourceTicket) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		// crypto/rand 失败是进程级灾难,panic 语义留给运行时;这里以
		// Internal typed 上抛不合适——put 只在持锁的铸造路径运行。
		panic("jellyfin gateway: ticket randomness unavailable: " + err.Error())
	}
	id := base64.RawURLEncoding.EncodeToString(raw)
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.maybePurgeLocked(now)
	if err := g.reserveLocked(); err != nil {
		return "", err
	}
	g.tickets[id] = t
	g.insertsSincePurge++
	return id, nil
}

func (g *Gateway) putImage(key imageTicketKey, t resourceTicket) (string, error) {
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		panic("jellyfin gateway: ticket randomness unavailable: " + err.Error())
	}
	newID := base64.RawURLEncoding.EncodeToString(raw)
	g.mu.Lock()
	defer g.mu.Unlock()
	now := g.now()
	g.maybePurgeLocked(now)
	if id, ok := g.images[key]; ok {
		if existing, ok := g.tickets[id]; ok && now.Before(existing.ExpiresAt) {
			// 去重命中:不新增条目,不消耗预算。
			return id, nil
		}
		delete(g.images, key)
	}
	if err := g.reserveLocked(); err != nil {
		return "", err
	}
	g.tickets[newID] = t
	g.images[key] = newID
	g.insertsSincePurge++
	return newID, nil
}

// reserveLocked 是铸造咽喉的预算检查(naslo-ac4p):清扫过期票后仍达
// 上限则拒绝新铸。SERVER_BUSY 是 naslo 自身容量限,不是上游故障,不
// 归九态词(归 backend_* 是不诚实归因)。调用方必须持 g.mu 且已完成
// 清扫摊销判定(maybePurgeLocked,naslo-0r9p):达上限被拒时清扫可能
// 尚未到点,滞留过期票至多占用预算 purgeInterval——拒绝窗口有界,恢复
// 条件可证明(见常量块推导)。
func (g *Gateway) reserveLocked() error {
	if len(g.tickets) >= maxActiveTickets {
		return errs.E(errs.CodeServerBusy,
			fmt.Sprintf("jellyfin: media ticket store is at its %d-ticket budget; existing tickets keep serving and the budget frees as idle tickets expire", maxActiveTickets))
	}
	return nil
}

// maybePurgeLocked 是清扫摊销判定(naslo-0r9p):插入数或距上次清扫时
// 长任一到点才做全表清扫,把单次铸造的锁内成本摊到 O(1)+常数次迭代
// (推导见 purgeInterval/purgeInsertBudget 常量块)。调用方必须持 g.mu;
// lastPurgeAt 零值保证首次铸造(进程重启后)必清扫。
func (g *Gateway) maybePurgeLocked(now time.Time) {
	if g.insertsSincePurge < purgeInsertBudget && now.Sub(g.lastPurgeAt) < purgeInterval {
		return
	}
	g.purgeExpiredLocked(now)
	g.lastPurgeAt = now
	g.insertsSincePurge = 0
	g.purgeCount++
}

func (g *Gateway) purgeExpiredLocked(now time.Time) {
	for id, t := range g.tickets {
		if now.After(t.ExpiresAt) {
			delete(g.tickets, id)
		}
	}
	for key, id := range g.images {
		if _, ok := g.tickets[id]; !ok {
			delete(g.images, key)
		}
	}
}

// lookup 读取一张未过期的 ticket(不存在/过期一律 resource_expired
// 语义的 typed NOT_FOUND,不区分两种失败——不给探测者额外信息)。
func (g *Gateway) lookup(id string) (resourceTicket, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	t, ok := g.tickets[id]
	if !ok || g.now().After(t.ExpiresAt) {
		return resourceTicket{}, false
	}
	return t, true
}

// renew 在 session 与主体绑定校验成功后延长 ticket 的空闲窗口。再次
// 检查过期和存储项，避免 session 校验期间 ticket 已过期或被移除时
// 仍接受请求。调用方必须先完成 resolve，撤销/禁用不能靠续期绕过。
func (g *Gateway) renew(id string) (resourceTicket, bool) {
	g.mu.Lock()
	defer g.mu.Unlock()
	t, ok := g.tickets[id]
	now := g.now()
	if !ok || now.After(t.ExpiresAt) {
		return resourceTicket{}, false
	}
	t.ExpiresAt = now.Add(ticketTTL)
	g.tickets[id] = t
	return t, true
}

// ticketIDFromPath 从产品路由路径解析 ticket id。
func (g *Gateway) ticketIDFromPath(path string) string {
	return strings.TrimPrefix(path, g.prefix)
}

// streamClient 派生流式面客户端(naslo-lflo):基址客户端带 JSON 控制面
// 的墙钟预算(newHTTPClient 30s Timeout),而播放/下载是整文件长传输
// (§5.6 Direct Play/Download)——Go http.Client.Timeout 覆盖读取响应体
// 全过程,流式面沿用墙钟会把 >30s 的长流拦腰截断。流式面克隆并摘除
// 墙钟;ctx 取消仍逐请求传播(请求经 NewRequestWithContext 构造,
// net/http 的 Cancel/Close 行为不变,gateway_stream_cancel_test.go 钉;
// immich 集成同款形状)。JSON 控制面(endpoint.call)不经过本面,墙钟
// 保持。
func streamClient(c *http.Client) *http.Client {
	if c == nil {
		return nil
	}
	s := *c
	s.Timeout = 0
	s.CheckRedirect = c.CheckRedirect
	return &s
}

// ServeResource 是 GET/HEAD /api/media/resources/{ticket} 的服务面。
// sessionID/principalUID 由 API 层的 Naslo session 门解析后传入(每次
// 资源请求重新校验,§8.3);本方法做 ticket 绑定校验、以映射用户 token
// 流式访问上游,并把响应写回 w。
//
// 错误一律 typed 上抛(API 层渲染 errs 信封);流一旦开始(上游 2xx 且
// 已写响应头)就不再报错——写一半的失败以 io 上抛由 net/http 关断连接。
func (g *Gateway) ServeResource(ctx context.Context, w http.ResponseWriter, r *http.Request, sessionID, principalUID string) error {
	ticketID := g.ticketIDFromPath(r.URL.Path)
	t, ok := g.lookup(ticketID)
	if !ok {
		return mediaErr(errs.CodeNotFound, stateResourceExpired,
			"media resource ticket is unknown or expired")
	}
	if t.SessionID != sessionID || t.PrincipalUID != principalUID {
		return mediaErr(errs.CodePermissionDenied, statePermissionDenied,
			"media resource ticket is bound to another session")
	}
	// 方法门:GET 与 HEAD 放行(mux 的 GET 模式本就同时匹配 HEAD)。
	// HEAD 是 RFC 9110 §9.3.2 的 GET 头语义——按 GET 路径处理,只在写
	// 侧抑制 body;其余方法 typed 405(naslo-6xx.32)。
	head := r.Method == http.MethodHead
	if r.Method != http.MethodGet && !head {
		return errs.E(errs.CodeMethodNotAllowed, "media resources answer GET or HEAD only")
	}
	if t.IsImage && !imageResourcePath(t.UpstreamPath) {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			"media image ticket points outside the pinned Jellyfin image route")
	}
	upstreamQuery := t.UpstreamQuery
	if t.IsImage {
		var err error
		upstreamQuery, err = imageRequestQuery(r.URL.Query(), t)
		if err != nil {
			return err
		}
	}

	// 每次(重)取当前用户 token:撤销/过期在此断流。
	token, err := g.resolve(ctx, t.SessionID, t.PrincipalUID, t.InstanceUID)
	if err != nil {
		return err
	}
	// 有活动资源请求才续期,且 session 复验必须先成功;票据不能延长
	// 会话本身的期限或越过撤销/禁用。
	t, ok = g.renew(ticketID)
	if !ok {
		return mediaErr(errs.CodeNotFound, stateResourceExpired,
			"media resource ticket is unknown or expired")
	}
	baseURL, client, err := g.base(ctx, t.InstanceUID)
	if err != nil {
		return err
	}
	// naslo-lflo:基址客户端携带 JSON 控制面的墙钟,流式面克隆并摘除
	// (见 streamClient);不摘除时长流在墙钟处截断,且 serveStream 按设
	// 计吞掉拷贝错误,客户端只看到连接断掉。
	client = streamClient(client)

	// 上游请求:路径+查询来自 ticket(非客户端输入);Range/If-Range
	// 透传;凭据是用户 token(§8:不带管理 key)。
	u := strings.TrimRight(baseURL, "/") + t.UpstreamPath
	q := url.Values{}
	for k, vs := range upstreamQuery {
		if k == "ApiKey" || k == "api_key" {
			continue // 上游内嵌凭据逐级剥除(实测 TranscodingUrl 事实)
		}
		q[k] = vs
	}
	u += "?" + q.Encode()
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u, nil)
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid, "media upstream request is not buildable")
	}
	identity := sessionIdentity(g.identity, t.InstanceUID, t.SessionID)
	req.Header.Set("Authorization", authHeader(identity.Client, identity.Device, identity.DeviceID, identity.Version, token))
	for _, h := range []string{"Range", "If-Range"} {
		if v := r.Header.Get(h); v != "" {
			if h == "Range" && !t.AllowRange {
				return mediaErr(errs.CodePermissionDenied, statePermissionDenied,
					"media resource does not allow range requests")
			}
			req.Header.Set(h, v)
		}
	}

	resp, err := client.Do(req)
	if err != nil {
		// 传输错 %v 可携带上游 host:port(§12 宿主敏感),不进信封——
		// 只进服务端日志(naslo-9n2z0 腿②,同 contract.go 信封纪律)。
		log.Printf("media: upstream resource fetch is unreachable: %v", err)
		return mediaErr(errs.CodeDependencyBlocked, stateBackendUnavailable,
			"media upstream is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()

	// 3xx 不跟随(§8:后端 redirect 不得成为绕过路径)——上游行为在钉死
	// 契约之外(backend_contract_mismatch);4xx/5xx typed 上抛(401/403
	// 绝不换管理凭据重试)。
	if resp.StatusCode == http.StatusMultipleChoices || resp.StatusCode == http.StatusMovedPermanently ||
		resp.StatusCode == http.StatusFound || resp.StatusCode == http.StatusSeeOther ||
		resp.StatusCode == http.StatusUseProxy || resp.StatusCode == http.StatusTemporaryRedirect ||
		resp.StatusCode == http.StatusPermanentRedirect {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("media upstream answered with an unexpected redirect %d; not followed", resp.StatusCode))
	}
	// 上游 416 与 200/206/304 同一直写面(头注「416 正确传递」;naslo-
	// 6xx.32):播放器以越界 Range 探测媒体时长,416 + Content-Range:
	// bytes */total 是探测语义本体,折进 upstreamError 会被归一成
	// DEPENDENCY_BLOCKED→客户端 409 信封,探测降级成故障。
	if resp.StatusCode == http.StatusRequestedRangeNotSatisfiable {
		return g.serveStream(w, resp, head)
	}
	if resp.StatusCode < 200 || (resp.StatusCode >= 300 && resp.StatusCode != http.StatusNotModified) {
		return upstreamError(t.UpstreamPath, resp)
	}

	// playlist 改写:m3u8 逐行再 ticket 化(子清单/分片/字幕同一授权
	// 边界)。
	ct := resp.Header.Get("Content-Type")
	if t.IsPlaylist || strings.Contains(ct, "mpegurl") {
		return g.servePlaylist(ctx, w, t, resp, head)
	}
	return g.serveStream(w, resp, head)
}

// imageRequestQuery preserves the Jellyfin ImageTags value as the cache key
// while allowing only bounded fill dimensions supplied by the browser's CSS
// size × devicePixelRatio. It cannot override imageIndex, tag, item id or type.
func imageRequestQuery(in url.Values, t resourceTicket) (url.Values, error) {
	allowed := map[string]bool{"tag": true, "fillWidth": true, "fillHeight": true, "quality": true}
	for key, values := range in {
		if !allowed[key] || len(values) != 1 {
			return nil, errs.E(errs.CodeSchemaInvalid, "jellyfin: image request contains an unsupported query parameter", "field", key)
		}
	}
	if in.Get("tag") == "" || in.Get("tag") != t.ImageTag {
		return nil, errs.E(errs.CodeSchemaInvalid, "jellyfin: image cache tag does not match its ticket", "field", "tag")
	}
	if rawQuality := in.Get("quality"); rawQuality != "" && rawQuality != "96" {
		return nil, errs.E(errs.CodeSchemaInvalid, "jellyfin: image quality is pinned to Jellyfin Web 12.1 default", "field", "quality")
	}
	out := make(url.Values, len(t.UpstreamQuery)+2)
	for key, values := range t.UpstreamQuery {
		out[key] = append([]string(nil), values...)
	}
	for _, key := range []string{"fillWidth", "fillHeight"} {
		if raw := in.Get(key); raw != "" {
			n, err := strconv.Atoi(raw)
			if err != nil || n < 1 || n > 16384 {
				return nil, errs.E(errs.CodeSchemaInvalid, "jellyfin: image fill dimension is outside the supported range", "field", key)
			}
			out.Set(key, strconv.Itoa(n))
		}
	}
	return out, nil
}

// serveStream 流式转发单一资源:只保留合法头,不缓冲整文件。
// Content-Disposition 属下载出口的合法内容头(实测:上游 Download 响应
// 携带 attachment; filename=...,12.1.0 钉死);播放资源不携带,透传无害。
// head(RFC 9110 §9.3.2)与 304 同面:状态与头照写,body 一字节不发。
// 字节响应一律补 X-Content-Type-Options: nosniff(internal/api/
// files_preview.go 同款响应面纪律,naslo-zp23:上游 Content-Type 原样透传
// 时,nosniff 封掉同源浏览器的类型嗅探混淆面;immich 流面同款)。
// Cache-Control 同票在册(naslo-ecpcn ①,jellyfin 同形评估):上游声明的
// 缓存可缓存性原样到达浏览器,产品面不悄悄剥掉。
func (g *Gateway) serveStream(w http.ResponseWriter, resp *http.Response, head bool) error {
	for _, h := range []string{"Content-Type", "Content-Length", "Content-Range", "Accept-Ranges", "ETag", "Last-Modified", "Content-Disposition", "Cache-Control"} {
		if v := resp.Header.Get(h); v != "" {
			w.Header().Set(h, v)
		}
	}
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(resp.StatusCode)
	if head || resp.StatusCode == http.StatusNotModified {
		return nil
	}
	// 流式拷贝:io.Copy 的 32KiB 窗口不整文件缓冲(§8:有界缓冲);
	// 拷贝中途失败只报给写侧,响应已提交。
	_, _ = io.Copy(w, resp.Body)
	return nil
}

// servePlaylist 读入(有界)m3u8,把每个子资源引用解析为同边界的子
// ticket 并改写为产品资源 URL:非注释行,与一切带 URI=" 属性的 # 注释
// 行(解密密钥、字幕、fMP4 初始化段等同居 TAG 行;词表不限,见
// hlsTagURISpan),走同一改写路径;上游各级 URL 内嵌的 ApiKey 在解析中
// 自然剥除。改写完成后整份终检:仍残留上游凭据词形的清单 typed 拒绝
// (naslo-zeay:词表外词形不得当安全透传,纪律 5;静默剥除会改写未建模
// TAG 的语义,拒绝才诚实)。head 时改写与终检照 GET 全跑(同工同拒绝
// 面),只抑制最终 body 写出(naslo-6xx.32)。
func (g *Gateway) servePlaylist(ctx context.Context, w http.ResponseWriter, t resourceTicket, resp *http.Response, head bool) error {
	raw, err := io.ReadAll(io.LimitReader(resp.Body, maxPlaylistBytes+1))
	if err != nil {
		// 读错 %v 可携带连接地址词(§12 宿主敏感),不进信封——只进服务
		// 端日志(naslo-9n2z0 腿②)。
		log.Printf("media: upstream playlist is unreadable: %v", err)
		return mediaErr(errs.CodeDependencyBlocked, stateBackendUnavailable,
			"media playlist is unreadable")
	}
	if len(raw) > maxPlaylistBytes {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("media playlist exceeds the %d-byte budget", maxPlaylistBytes))
	}
	lines := strings.Split(string(raw), "\n")
	for i, line := range lines {
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "#") {
			// 子资源可以住在任何 TAG 注释行:URI="…" 属性与非注释行同边界
			// 再 ticket 化,行内其余部分逐字保留;无 URI 属性行原样透传
			// (naslo-6xx.19:跳过整个注释行会把上游 ApiKey 透传给客户端;
			// naslo-zeay:词表外带 URI 的 TAG 同路改写,不设白名单)。
			if start, end, ok := hlsTagURISpan(trimmed); ok {
				u, err := g.playlistChildURL(ctx, t, trimmed[start:end])
				if err != nil {
					return err
				}
				lines[i] = trimmed[:start] + u + trimmed[end:]
			}
			continue
		}
		u, err := g.playlistChildURL(ctx, t, trimmed)
		if err != nil {
			return err
		}
		lines[i] = u
	}
	// fail-closed 终检:产品资源 URL 不含查询串,正常改写不会命中凭据
	// 词形;命中 = 上游清单携带了改写缝之外的凭据形状(词表外属性),整
	// 份 typed 拒绝,一字节不出发。
	body := strings.Join(lines, "\n")
	if leak := residualCredentialWord(body); leak != "" {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("media playlist carries an upstream credential outside the pinned vocabulary (%s); refused", leak))
	}
	w.Header().Set("Content-Type", "application/vnd.apple.mpegurl")
	w.Header().Set("Content-Length", fmtInt(sumLen(lines)))
	// naslo-zp23:改写后的清单也是字节响应,与 serveStream 同款 nosniff。
	w.Header().Set("X-Content-Type-Options", "nosniff")
	w.WriteHeader(http.StatusOK)
	if !head {
		_, _ = io.WriteString(w, body)
	}
	return nil
}

// residualCredentialWord 返回清单文本里第一处上游凭据词形(实测词形
// ApiKey= 及其等价拼写;大小写不敏感,fail-closed 从宽)。无残留返回空。
func residualCredentialWord(body string) string {
	lower := strings.ToLower(body)
	for _, word := range []string{"apikey=", "api_key="} {
		if strings.Contains(lower, word) {
			return word
		}
	}
	return ""
}

// hlsTagURISpan 在一行 HLS TAG(# 开头的注释行)里定位子资源 URI 属性:
// 不设 TAG 词表白名单——RFC 8216 给一批 TAG 定义了 URI 属性(EXT-X-KEY
// §4.3.3.4 / EXT-X-SESSION-KEY §4.3.4.5 / EXT-X-MEDIA §4.3.4.1 / EXT-X-
// MAP §4.3.2.5(fMP4 初始化段)/ EXT-X-I-FRAME-STREAM-INF §4.3.4.3 /
// EXT-X-SESSION-DATA §4.3.4.4),LL-HLS 还有 EXT-X-PART 等;上游把用户
// token 以 ApiKey= 明文内嵌在各级 URL(实测),凡带 URI 属性的 TAG 行都
// 按同一路径再 ticket 化,漏一个词形就是一次凭据外泄(naslo-zeay)。在
// 引号外找 URI=" 并返回引号内值的半开区间(实测:EXT-X-MEDIA 的 URI 属
// 性住在属性列表中部,其后还有 LANGUAGE 等;HLS 带引号属性值内不允许再
// 出现引号,引号外扫描不会误入其他属性值);无 URI 属性、空值一律
// ok=false(调用方原样保留该行,残漏凭据由 servePlaylist 终检 typed 拒)。
func hlsTagURISpan(line string) (start, end int, ok bool) {
	inQuotes := false
	for i := 0; i < len(line); i++ {
		switch {
		case line[i] == '"':
			inQuotes = !inQuotes
		case !inQuotes && strings.HasPrefix(line[i:], `URI="`):
			v := i + len(`URI="`)
			j := strings.IndexByte(line[v:], '"')
			if j <= 0 {
				return 0, 0, false
			}
			return v, v + j, true
		}
	}
	return 0, 0, false
}

// playlistChildURL 把清单内一个子资源引用(相对路径 / 绝对路径 / 同实
// 例绝对 URL)解析为同边界的子 ticket 并返回产品资源 URL。边界与非注
// 释行逐字同款(§8.5:只接受登记实例的 host;相对引用按父清单所在目
// 录解析;子清单按 .m3u8 后缀再判),非注释行与 TAG 行 URI 共用,不发明
// 第二条改写路径。
func (g *Gateway) playlistChildURL(ctx context.Context, t resourceTicket, refStr string) (string, error) {
	ref, err := url.Parse(refStr)
	if err != nil {
		return "", mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("media playlist holds an unparseable resource reference: %v", err))
	}
	childPath := ref.Path
	if !strings.HasPrefix(childPath, "/") {
		// 相对引用按父清单所在目录解析(HLS 子清单/分片是相对行,实测)。
		dir := t.UpstreamPath[:strings.LastIndex(t.UpstreamPath, "/")+1]
		childPath = dir + childPath
	}
	if ref.Host != "" {
		base, _, err := g.base(ctx, t.InstanceUID)
		if err != nil {
			return "", err
		}
		bu, err := url.Parse(strings.TrimRight(base, "/") + "/")
		if err != nil || bu.Host != ref.Host {
			// 上游签发的清单引用了登记实例之外的主机:契约外内容。
			return "", mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
				"media playlist references a foreign host; refused")
		}
	}
	child := t
	child.UpstreamPath = childPath
	child.UpstreamQuery = ref.Query()
	child.IsPlaylist = strings.HasSuffix(strings.ToLower(childPath), ".m3u8")
	// 子资源独立拥有完整空闲窗口;不能继承 playlist 父票可能即将到期
	// 的截止时间。后续子资源请求仍逐次复验当前 Naslo session。
	child.ExpiresAt = g.now().Add(ticketTTL)
	id, err := g.put(child)
	if err != nil {
		// 预算耗尽(含子票同计数,见 maxActiveTickets):整份清单 typed
		// 拒绝,一字节不出发(改写在 WriteHeader 之前全部完成)。
		return "", err
	}
	return g.prefix + id, nil
}

// sumLen / fmtInt 是改写清单的字节账(小文本面,精确 Content-Length)。
func sumLen(lines []string) int {
	n := len(lines) - 1 // \n 计数
	for _, l := range lines {
		n += len(l)
	}
	return n
}

func fmtInt(n int) string {
	return strconv.Itoa(n)
}
