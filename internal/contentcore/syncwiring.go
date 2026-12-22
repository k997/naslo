package contentcore

// syncwiring.go — sync 端点管理面的生产装配(naslo-v6y):把
// internal/providers/syncsftp 的 transport(naslo-dpt.7)接进引擎与
// HTTP 面的组合根。四件套:
//
//   - syncSealer:域 CredentialSealer 端口在 identity secret store 上的
//     零逻辑转调(purpose 绑进信封 AD;jfSealer/externalSealer 同构)。
//     明文只过调用帧——行、错误、日志只见密封引用。
//   - syncEndpointRegistry:sync_endpoints 行的进程内快照(原子指针,
//     写时复制;库行是权威,快照只是读加速)。装配期装载一次,API 登记/
//     删除时换快照——运行中的引擎在下一笔 transport 调用即看到新登记。
//     快照只存连接事实(不含凭据材料):材料按调用开封,重启天然成立。
//   - syncTransportLeg:domainsync.SyncTransport(+SyncDeleter
//     +CapabilityProber)的委托实现:每次调用把 selector 解析成单端点
//     transport。分支(naslo-bfvli A 半):uid 命中 storage binding → 本机
//     fslocal 适配器(internal/providers/syncfslocal,直接读绑定路径的宿
//     主文件树);命中 sync_endpoints 注册表 → SFTP(开封该端点的密封凭
//     据入内存,拨号帧结束即弃)。providers 包零改动(只读纪律)。
//     leg 仍是唯一 transport 类型:SyncDeleter/CapabilityProber/scratch
//     继续挂在 leg 上,不新增第二套 transport 替换它。
//   - syncEndpointsSurface:api.SyncEndpointsSurface 的实现——登记(域
//     形状门 + 密封 + 落库 + 域内重读 + 换快照)、删除(CAS + 换快照)、
//     能力三态查询(经 leg 探针,判定单一权威在域 CapabilityModeMatrix)。
//
// 凭据卫生:明文只出现在密封帧(CreateEndpoint 内)与拨号帧
// (transportFor 内),快照/行/日志/错误永不携带。
//
// TOFU 语义:登记必携操作员首连观察的 SHA256: 指纹(域词形门;平台不
// 盲采首连指纹——那是 MITM 面)。指纹落库事实化后,连接期不匹配由
// transport typed SFTP_HOST_KEY_MISMATCH 确定性拒绝,行内指纹绝不改写。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"sync/atomic"

	"naslo/internal/api"
	"naslo/internal/domain/identity"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
	"naslo/internal/providers/syncfslocal"
	"naslo/internal/providers/syncsftp"
	"naslo/internal/sqlite"
)

// 编译期钉:装配件各自满足域/API 端口;接口改形编译即红,不静默漂移。
var (
	_ domainsync.CredentialSealer = syncSealer{}
	_ domainsync.SyncTransport    = syncTransportLeg{}
	_ domainsync.SyncDeleter      = syncTransportLeg{}
	_ domainsync.CapabilityProber = syncTransportLeg{}
	_ api.SyncEndpointsSurface    = syncEndpointsSurface{}
)

// syncSealer 实现 domainsync.CredentialSealer:identity secret store
// 之上的零逻辑转调。明文只过这两帧,永不落行/日志(凭据卫生 canary 在
// 域面与 e2e 钉死)。
type syncSealer struct {
	db *sqlite.DB
	mk *identity.MasterKey
}

func (s syncSealer) Seal(ctx context.Context, ref, purpose string, plaintext []byte) error {
	_, err := identity.SealSecret(ctx, s.db, s.mk, ref, purpose, plaintext)
	return err
}

func (s syncSealer) Open(ctx context.Context, ref, purpose string) ([]byte, error) {
	return identity.OpenSecret(ctx, s.db, s.mk, ref, purpose)
}

// syncEndpointRegistry 是端点注册表的进程内快照:原子指针 + 写时复制,
// 元素是域注册行(连接事实 + 密封引用,永不含凭据材料)。库行是权威
// 事实;快照缺席某 uid 时 transport 侧 typed 拒绝(fail closed:未注册
// 端点不是空树)。
type syncEndpointRegistry struct {
	snap atomic.Pointer[map[string]domainsync.EndpointRecord]
}

// newSyncEndpointRegistry 装载库内全部端点行为初始快照。
func newSyncEndpointRegistry(records []domainsync.EndpointRecord) *syncEndpointRegistry {
	r := &syncEndpointRegistry{}
	reg := make(map[string]domainsync.EndpointRecord, len(records))
	for _, rec := range records {
		reg[rec.UID] = rec
	}
	r.snap.Store(&reg)
	return r
}

// snapshot 返回当前快照(永不 nil)。
func (r *syncEndpointRegistry) snapshot() map[string]domainsync.EndpointRecord {
	reg := r.snap.Load()
	if reg == nil {
		return map[string]domainsync.EndpointRecord{}
	}
	return *reg
}

// apply 登记事实进快照(copy-on-write;并发读者持旧快照直至自然结束,
// 无锁竞争)。
func (r *syncEndpointRegistry) apply(rec domainsync.EndpointRecord) {
	old := r.snapshot()
	reg := make(map[string]domainsync.EndpointRecord, len(old)+1)
	for k, v := range old {
		reg[k] = v
	}
	reg[rec.UID] = rec
	r.snap.Store(&reg)
}

// remove 从快照摘除一个 uid(缺席是幂等成功:库行是权威,快照只是
// 读加速)。
func (r *syncEndpointRegistry) remove(uid string) {
	old := r.snapshot()
	if _, ok := old[uid]; !ok {
		return
	}
	reg := make(map[string]domainsync.EndpointRecord, len(old)-1)
	for k, v := range old {
		if k != uid {
			reg[k] = v
		}
	}
	r.snap.Store(&reg)
}

// transportFor 把 selector 解析成单端点 transport:快照命中后开封该端
// 点的密封凭据(仅内存,拨号帧结束即弃)。未注册 uid 返回空注册表
// transport——syncsftp 侧对它 typed SCHEMA_INVALID(fail-closed:未注册
// 端点不是空树)。开封失败(密封引用缺席/主钥代次漂移)typed 透传。
// scratch 是读窗暂存根(naslo-ty9o):构造注入 syncsftp transport,读窗
// 落数据面 scratch,boot 清点按前缀+属主回收崩溃遗留。
func (r *syncEndpointRegistry) transportFor(ctx context.Context, sealer syncSealer, scratch, uid string) (*syncsftp.Transport, error) {
	rec, ok := r.snapshot()[uid]
	if !ok {
		return syncsftp.NewTransport(nil, scratch), nil
	}
	material, err := sealer.Open(ctx, rec.CredentialRef, domainsync.PurposeSFTPCredential)
	if err != nil {
		return nil, err
	}
	ep := syncsftp.Endpoint{
		Host: rec.Host, Port: rec.Port, User: rec.Username,
		HostKeyFingerprint: rec.HostKeyFingerprint,
		Root:               rec.Root,
	}
	switch rec.AuthMethod {
	case domainsync.EndpointAuthPassword:
		ep.Password = string(material)
	case domainsync.EndpointAuthPrivateKey:
		// 复合材料拆分(naslo-jp03):携带口令的加密私钥在登记时以
		// PEM+NUL+口令 入封;无 NUL 的材料是裸 PEM(修复前的既有密封
		// blob)。口令不回填 = 登记成功、每次拨号 PassphraseMissingError
		// 折成误导性 UNAUTHORIZED。
		ep.PrivateKeyPEM, ep.KeyPassphrase = domainsync.SplitPrivateKeyMaterial(material)
	default:
		// 行内认证方式词形由表 CHECK 与域准入把守;此处缺省即拒——
		// 未知词汇的行不猜测材料形态(fail closed)。
		return nil, errs.E(errs.CodeSchemaInvalid,
			"sync: endpoint row carries an unknown auth method",
			"uid", uid, "authMethod", rec.AuthMethod)
	}
	return syncsftp.NewTransport(syncsftp.Registry{uid: ep}, scratch), nil
}

// syncTransportLeg 是引擎视角的 transport:每次调用把 selector 解析成
// 单端点 transport 并委托。SyncDeleter/CapabilityProber 随实现一并
// 提供——引擎的类型断言直接命中,授权/预检纪律照常生效。
//
// 分支判定(naslo-bfvli A 半):uid 命中 space_bindings → 本机
// syncfslocal 适配器;否则走 sync_endpoints 的 SFTP leg。判定只认绑定
// 事实(不是 uid 前缀):绑定读失败是 typed 错误,绝不静默转投远端。
type syncTransportLeg struct {
	db      *sqlite.DB
	reg     *syncEndpointRegistry
	sealer  syncSealer
	scratch string // 读窗暂存根(naslo-ty9o,装配注入;仅 SFTP 分支消费)
}

// syncEndpointTransport 是分支后单端点 transport 的公共形状:域端口三件
// 套(SyncTransport + SyncDeleter + CapabilityProber)。两个实现都结构性
// 满足,leg 只做委托。
type syncEndpointTransport interface {
	domainsync.SyncTransport
	domainsync.SyncDeleter
	domainsync.CapabilityProber
}

func (l syncTransportLeg) transportFor(ctx context.Context, uid string) (syncEndpointTransport, error) {
	local := syncfslocal.New(l.db)
	bound, err := local.Bound(ctx, uid)
	if err != nil {
		return nil, err
	}
	if bound {
		return local, nil
	}
	return l.reg.transportFor(ctx, l.sealer, l.scratch, uid)
}

func (l syncTransportLeg) Identity(ctx context.Context, ep domainsync.EndpointSelector) (domainsync.EndpointIdentity, error) {
	t, err := l.transportFor(ctx, ep.StorageUID)
	if err != nil {
		return domainsync.EndpointIdentity{}, err
	}
	return t.Identity(ctx, ep)
}

func (l syncTransportLeg) Scan(ctx context.Context, ep domainsync.EndpointSelector) (domainsync.TreeScan, error) {
	t, err := l.transportFor(ctx, ep.StorageUID)
	if err != nil {
		return domainsync.TreeScan{}, err
	}
	return t.Scan(ctx, ep)
}

func (l syncTransportLeg) Read(ctx context.Context, ep domainsync.EndpointSelector, rel string) (domainsync.SourceContent, error) {
	t, err := l.transportFor(ctx, ep.StorageUID)
	if err != nil {
		return domainsync.SourceContent{}, err
	}
	return t.Read(ctx, ep, rel)
}

func (l syncTransportLeg) Probe(ctx context.Context, ep domainsync.EndpointSelector, rel string) error {
	t, err := l.transportFor(ctx, ep.StorageUID)
	if err != nil {
		return err
	}
	return t.Probe(ctx, ep, rel)
}

func (l syncTransportLeg) WriteNoReplace(ctx context.Context, ep domainsync.EndpointSelector, rel string, src domainsync.SourceContent) (domainsync.DestWriteResult, error) {
	t, err := l.transportFor(ctx, ep.StorageUID)
	if err != nil {
		return domainsync.DestWriteResult{}, err
	}
	return t.WriteNoReplace(ctx, ep, rel, src)
}

func (l syncTransportLeg) WriteConditionalReplace(ctx context.Context, ep domainsync.EndpointSelector, rel, expectedVersion string, src domainsync.SourceContent) (domainsync.DestWriteResult, error) {
	t, err := l.transportFor(ctx, ep.StorageUID)
	if err != nil {
		return domainsync.DestWriteResult{}, err
	}
	return t.WriteConditionalReplace(ctx, ep, rel, expectedVersion, src)
}

func (l syncTransportLeg) Verify(ctx context.Context, ep domainsync.EndpointSelector, rel string) (domainsync.ObservedFile, error) {
	t, err := l.transportFor(ctx, ep.StorageUID)
	if err != nil {
		return domainsync.ObservedFile{}, err
	}
	return t.Verify(ctx, ep, rel)
}

func (l syncTransportLeg) DeleteConditional(ctx context.Context, ep domainsync.EndpointSelector, rel, expectedVersion string) error {
	t, err := l.transportFor(ctx, ep.StorageUID)
	if err != nil {
		return err
	}
	return t.DeleteConditional(ctx, ep, rel, expectedVersion)
}

func (l syncTransportLeg) ProbeCapabilities(ctx context.Context, ep domainsync.EndpointSelector) (domainsync.EndpointCapabilities, error) {
	t, err := l.transportFor(ctx, ep.StorageUID)
	if err != nil {
		return domainsync.EndpointCapabilities{}, err
	}
	return t.ProbeCapabilities(ctx, ep)
}

// syncEndpointsSurface 实现 api.SyncEndpointsSurface。凭据明文只活在
// 密封帧(域 CreateEndpoint 内)与拨号帧(leg transportFor 内),本
// 结构与快照都不留存。
type syncEndpointsSurface struct {
	store    *domainsync.EndpointStore
	registry *syncEndpointRegistry
	leg      syncTransportLeg
}

// projectEndpoint 把域行投影成 API 视图(逐字段搬运;凭据引用不在
// wire 形状里——write-only 事实)。
func projectEndpoint(rec domainsync.EndpointRecord) api.SyncEndpointView {
	return api.SyncEndpointView{
		UID: rec.UID, Name: rec.Name, Host: rec.Host, Port: rec.Port,
		Username: rec.Username, AuthMethod: rec.AuthMethod,
		HostKeyFingerprint: rec.HostKeyFingerprint, Root: rec.Root,
		CreatedAt: rec.CreatedAt, UpdatedAt: rec.UpdatedAt,
	}
}

// ListEndpoints 投影登记簿全列表。
func (s syncEndpointsSurface) ListEndpoints(ctx context.Context) ([]api.SyncEndpointView, error) {
	rows, err := s.store.ListEndpoints(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.SyncEndpointView, len(rows))
	for i, r := range rows {
		out[i] = projectEndpoint(r)
	}
	return out, nil
}

// RegisterEndpoint 受理登记:域形状门 → 密封 → 落库(域内重读观察)→
// 换快照(登记即可见)→ 投影。空 PEM 不投影成材料([]byte("") 也是
// 非空切片,域的二选一门按在场事实裁决)。
func (s syncEndpointsSurface) RegisterEndpoint(ctx context.Context, principal string, in api.SyncEndpointCreate) (api.SyncEndpointView, error) {
	var keyPEM []byte
	if in.PrivateKeyPem != "" {
		keyPEM = []byte(in.PrivateKeyPem)
	}
	rec, err := s.store.CreateEndpoint(ctx, syncSealer{db: s.leg.sealer.db, mk: s.leg.sealer.mk}, domainsync.EndpointSpec{
		Name: in.Name, Host: in.Host, Port: in.Port, Username: in.Username,
		AuthMethod: in.AuthMethod, Password: in.Password,
		PrivateKeyPEM: keyPEM, KeyPassphrase: in.KeyPassphrase,
		HostKeyFingerprint: in.HostKeyFingerprint, Root: in.Root,
	}, domainsync.AuditContext{Source: domainsync.AuditSourceAPI, ActorID: principal})
	if err != nil {
		return api.SyncEndpointView{}, err
	}
	s.registry.apply(rec)
	return projectEndpoint(rec), nil
}

// DeleteEndpoint 移除登记(CAS;未知 uid typed NOT_FOUND 透传)并换
// 快照。密封信封在域面同一写事务内随行销毁(naslo-ggo4:行与信封同生
// 共死;v038 时代的「不回删」裁决已收回)。
func (s syncEndpointsSurface) DeleteEndpoint(ctx context.Context, principal, uid string) error {
	if err := s.store.DeleteEndpoint(ctx, uid,
		domainsync.AuditContext{Source: domainsync.AuditSourceAPI, ActorID: principal}); err != nil {
		return err
	}
	s.registry.remove(uid)
	return nil
}

// EndpointCapabilities 对真实端点跑能力探针,三态如实投影(判定单一
// 权威在域:CapabilityModeMatrix 消费探针事实,本面零发明):
//
//   - 探针成功 → CAPABILITIES_PROVEN + 能力事实 + 模式矩阵;
//   - ErrCapabilityUnsupported → ENDPOINT_CAPABILITY_UNSUPPORTED
//     (可达但端点类不支持,确定性能力裁决);
//   - 其余(不可达/凭据/宿主钥不匹配)→ ENDPOINT_UNAVAILABLE,
//     Detail 携带 typed 码词——「现在连不上」永远不被记成「没有能力」。
func (s syncEndpointsSurface) EndpointCapabilities(ctx context.Context, uid string) (api.SyncEndpointCapabilitiesView, error) {
	if _, err := s.store.GetEndpoint(ctx, uid); err != nil {
		return api.SyncEndpointCapabilitiesView{}, err
	}
	caps, err := s.leg.ProbeCapabilities(ctx, domainsync.EndpointSelector{StorageUID: uid})
	switch {
	case err == nil:
		facts := api.SyncEndpointCapabilityFacts{
			Enumeration:         caps.Enumeration,
			FencedWrite:         caps.FencedWrite,
			ContentIdentity:     caps.ContentIdentity,
			ConditionalDeletion: caps.ConditionalDeletion,
		}
		gates := domainsync.CapabilityModeMatrix(caps, caps)
		out := api.SyncEndpointCapabilitiesView{
			UID:          uid,
			Verdict:      api.SyncEndpointVerdictProven,
			Capabilities: &facts,
			ModeGates:    make([]api.SyncModeGate, len(gates)),
		}
		for i, g := range gates {
			out.ModeGates[i] = api.SyncModeGate{Mode: g.Mode, Enabled: g.Enabled, Reason: g.Reason}
		}
		return out, nil
	case errors.Is(err, domainsync.ErrCapabilityUnsupported):
		return api.SyncEndpointCapabilitiesView{
			UID: uid, Verdict: api.SyncEndpointVerdictUnsupported,
			Detail: probeDetail(err),
		}, nil
	default:
		return api.SyncEndpointCapabilitiesView{
			UID: uid, Verdict: api.SyncEndpointVerdictUnavailable,
			Detail: probeDetail(err),
		}, nil
	}
}

// probeDetail 把探针失败原因压成一句可入应答的诊断(typed 码词 + 截断
// 消息;errs 信封纪律保证消息不带凭据材料)。
func probeDetail(err error) string {
	msg := err.Error()
	if len(msg) > 240 {
		msg = strings.TrimSpace(msg[:240])
	}
	var e *errs.Error
	if errors.As(err, &e) {
		return fmt.Sprintf("%s: %s", e.Code, msg)
	}
	return msg
}
