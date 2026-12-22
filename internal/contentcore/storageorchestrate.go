package contentcore

// storageorchestrate.go — storage 创建/初始化/冗余/销毁族的跨进程编排缝
// (naslo-ca0d;冗余族 naslo-0o2m、销毁族 naslo-zq3u 同族接入):Core 侧的
// 域链装配体。编排裁决(本票的提交信息与 face_storage.go/storageforward.go/
// storagehost.go 文件头同文):
//
//   - 域链(SingleDiskCreator/DiskInitializer/RedundantSpaceCreator/
//     DestroyPrechecker/SpaceDestroyer/ZFSSpaceDestroyer)整体留在 Core:串
//     行闸、四拒腿闸(CheckDestructiveTargetVerdict)、引用装载(loadDevice
//     References)、登记台账事务(CreateManagedSpaceWithMountIntent/
//     CreateManagedSpaceWithZFSIntent 原子事务;销毁族的意图行
//     destroy_attempt 效应前落行)与结算 CAS(SettleMount/SettleZFSDataset
//     Mount/ReleaseSpace)单点在 Core 进程、真实事务落 Core 库——「闸引用
//     装载与结算单点」的裁决落点;台账写全部经 Core 自己的域函数,Manager
//     零直写、无双写。
//   - Manager 是宿主事实与效应的携带者:设备观察(扫描/退休/引用解析/
//     嵌套挂载/挂载表/fstab/stat)与 helper 特权动作族(mkfs/分区/挂载/
//     fstab/擦除/聚合受控命令族)经 /api/v1/service/storage-host/* 腿回取
//     (storagehost.go——cmd/nasd 同族装配适配器的过渡复制,Manager 零台
//     账)。冗余族的聚合效应与收据读回经 agg/call 腿的封闭类白名单投
//     nas-helper 的 storage.agg.<class> 受控动作族(root 执行),块设备后
//     端的上层格式化证据在 Manager 半现取(effects/aggregate/format 腿);
//     销毁族的擦除效应经 effects/wipe 腿,zfs 池销毁动词经 agg 腿的销毁
//     两类(naslo-zq3u)。
//   - 串行闸归属:闸与编排者同进程(Core 的 storage.NewCreateSerialGate
//     单实例,创建/初始化/冗余/销毁链共享)——跨链重叠设备集互斥在编排
//     单点成立;helper 侧对每次效应按本机只读事实二次核验目标证据,是物
//     理兜底,不承担互斥。
//
// 三态折叠(链内宿主腿的传输层落点,与 coreclient_storage.go 镜像同规):
//   - 效应腿:拨号层失败(连接未建立,请求未离开)= typed
//     DEPENDENCY_BLOCKED(零副作用,依赖恢复后显式重发);呼叫发出后失联/
//     应答不可解析 = typed OPERATION_UNCERTAIN(效应可能已落地,域链原样
//     上抛、零台账行,绝不自动重试);腿的 typed 信封逐字重建透传。
//   - 观察腿:任何通道失败 = typed SERVER_BUSY(证据通道不可用,域链拒绝,
//     不拿不完整的世界过闸)。
//   - 退休腿(invalidate):幂等内存标记,应答丢失按可证明的恢复条件处理
//     ——有界重试;重试耗尽进入「水位线未证实」状态,后续观察腿拒绝服务
//     直到重发成功(绝不在未证实退休的世界上继续效应链——三态纪律的
//     UNCERTAIN 收口:先观察或按可证明条件解决,永不盲继续)。

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"sync"
	"syscall"
	"time"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/jsonx"
	"naslo/internal/providers/btrfs"
	"naslo/internal/providers/lvm"
	"naslo/internal/providers/mdadm"
	"naslo/internal/providers/mergerfs"
	"naslo/internal/providers/zfs"
	"naslo/internal/sqlite"
)

// hostLegBodyMax 是宿主腿应答体的读上限(与台账协调通道同量级;扫描应答
// 是全设备向量,1MiB 覆盖 NAS 尺度设备数)。
const hostLegBodyMax = 1 << 20

// storageHostFSTabPath 是宿主 fstab 落点(与 Manager 侧 storagehost.go 的
// hostFSTabPathManager 同一宿主路径;漂移在 fstab.add 的 ExpectedHash 门
// fail-closed)。
const storageHostFSTabPath = "/etc/fstab"

// invalidateRetryAttempts 是退休腿应答丢失后的有界重试次数(幂等标记,
// 重发永远安全;耗尽即进 poison 态——诚实拒绝优于盲继续)。
const invalidateRetryAttempts = 3

// storageHostObservationBudget 是观察腿的通道预算(naslo-mbln7):观察腿
// 是宿主事实现取(扫描/挂载表/fstab/stat/目录内容,量级秒级),预算把
// 「Manager 监听在、/healthz 正常、storage-host 腿挂死」的假死形态从无限
// 期等响应头压成一个预算收口(boot 对账的启动延迟随之有上界)。生产 10s
// 覆盖慢而健康的全量扫描应答;包级变量仅为测试注入短预算(预算是通道装
// 配事实,不是协议常量)。绝不放大到共享 client 的全局超时——效应腿(mkfs/
// 长挂载/备份)靠调用方各自 ctx 预算(storageorchestrate runClass 同规),
// 全局 Timeout 会杀掉它们。
var storageHostObservationBudget = 10 * time.Second

// storageHostLegs 是宿主腿通道的 Core 侧客户端(零状态;并发安全)。对端
// 是 Manager 的 /api/v1/service/storage-host/* 子树,凭据与代理方向同值
// 共享的部署令牌。身份头携带进程身份(编排器的腿调用不是用户请求;授权
// 已在产品面的 admin 门完成,腿只执行已授权链的宿主段)。
type storageHostLegs struct {
	baseURL *url.URL
	client  *http.Client
	token   string
	// observeBudget 是观察腿的通道预算(构造时从包预算读取;client 保持
	// 零全局超时——预算的适用面只有观察腿,见 callObservation)。
	observeBudget time.Duration
}

// newStorageHostLegs 构造宿主腿通道。
func newStorageHostLegs(wiring *ManagerProxyWiring) *storageHostLegs {
	return &storageHostLegs{
		baseURL:       wiring.BaseURL,
		client:        &http.Client{},
		token:         wiring.Token,
		observeBudget: storageHostObservationBudget,
	}
}

// hostLegError 把通道错误分类为编排三态:拨号层失败(连接未建立)= 依赖
// 缺席;其余(发出后失联/中断)= 结果不明。与 nasd 适配器的 isDialFailure
// 同一分类原则——mkfs 不可能从线上召回,但从未离开的请求从未发生。
func hostLegError(err error) error {
	var opErr *net.OpError
	if errors.As(err, &opErr) && opErr.Op == "dial" {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("storage host legs: the manager is unreachable (%v); the request never left — recover the dependency and re-issue the flow", err))
	}
	if errors.Is(err, syscall.ECONNREFUSED) || errors.Is(err, syscall.EACCES) || errors.Is(err, syscall.ENOENT) {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("storage host legs: the manager is unreachable (%v); the request never left — recover the dependency and re-issue the flow", err))
	}
	return errs.E(errs.CodeOperationUncertain,
		fmt.Sprintf("storage host legs: the call was dispatched and the channel failed (%v); the effect may have landed — observe before re-issuing", err))
}

// hostLegEnvelopeError 把对端 typed 信封逐字重建(裁决权单点在对端;解不
// 出的应答是证据损坏,typed INTERNAL,不猜)。
func hostLegEnvelopeError(status int, body []byte) error {
	var env errs.Envelope
	if err := json.Unmarshal(body, &env); err == nil && env.Error.Code != "" {
		return &errs.Error{Code: env.Error.Code, Message: env.Error.Message, Details: env.Error.Details}
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("storage host legs: the manager answered status %d with an untyped body", status))
}

// callEffect 投递效应腿(三态折叠见 hostLegError):2xx 之外的应答按信封
// 逐字重建;成功应答解不出 = 效应没有自证,OPERATION_UNCERTAIN。
func (l *storageHostLegs) callEffect(ctx context.Context, method, path string, in any, out any) error {
	body, err := l.call(ctx, method, path, in)
	if err != nil {
		return err
	}
	if out != nil {
		if err := jsonx.DecodeStrict(body, out); err != nil {
			return errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("storage host legs: the effect answered an unparseable receipt; the effect may have landed (%v)", err))
		}
	}
	return nil
}

// callObservation 投递观察腿:任何通道失败按 SERVER_BUSY 收口(证据通道
// 不可用),对端 typed 信封与 typed 通道词逐字透传。观察腿在通道单点就有
// 界(naslo-mbln7):调用方已带不晚于包预算的 deadline 时原样保留(更早
// 的期限先行生效),否则补包预算——五处 context.Background() 观察腿与
// boot 对账的信号 ctx(无 deadline)由此不再无限期等响应头。
func (l *storageHostLegs) callObservation(ctx context.Context, method, path string, in any, out any) error {
	callCtx := ctx
	if deadline, ok := ctx.Deadline(); !ok || time.Until(deadline) > l.observeBudget {
		var cancel context.CancelFunc
		callCtx, cancel = context.WithTimeout(ctx, l.observeBudget)
		defer cancel()
	}
	body, err := l.call(callCtx, method, path, in)
	if err != nil {
		if callCtx.Err() != nil {
			// 预算耗尽/调用方取消:观察腿零副作用,按「证据通道暂不可用」
			// 作答(SERVER_BUSY,可重试)——绝不折 UNCERTAIN(「勿重发」
			// 语义只属于效应腿);对端信封与 dial 类通道词的既有分类不受
			// 影响(能答话的通道不会带着耗尽的 ctx)。
			return errs.E(errs.CodeServerBusy,
				fmt.Sprintf("storage host legs: the observation budget ran out before an answer (%v); refresh and retry", callCtx.Err()))
		}
		var env errHostLegEnvelope
		if errors.As(err, &env) {
			return env.err // 对端 typed 信封(决策)逐字透传
		}
		var e *errs.Error
		if errors.As(err, &e) {
			return err // typed 通道词(依赖缺席等)逐字透传
		}
		// 其余通道失败:观察腿零副作用,统一按「证据通道暂不可用」作答
		// ——域链拒绝,可重试(与 UNCERTAIN 的「勿重发」语义相反)。
		return errs.E(errs.CodeServerBusy,
			fmt.Sprintf("storage host legs: the observation channel is unavailable (%v); refresh and retry", err))
	}
	if out != nil {
		if err := jsonx.DecodeStrict(body, out); err != nil {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("storage host legs: the manager answered an unparseable observation: %v", err))
		}
	}
	return nil
}

// errHostLegEnvelope 标记「对端答了非 2xx 的 typed 信封」(callObservation
// 据此透传而不是折 SERVER_BUSY/UNCERTAIN——对端决策不是通道事实)。
type errHostLegEnvelope struct{ err error }

func (e errHostLegEnvelope) Error() string { return e.err.Error() }

// Unwrap 保留 errors.As 链。
func (e errHostLegEnvelope) Unwrap() error { return e.err }

// call 是通道的单一形状:构造请求(令牌 + 进程身份头)、投递、按状态折叠。
// 返回 2xx 的原始应答体。非 2xx 折 hostLegEnvelopeError;通道错误折
// hostLegError。
func (l *storageHostLegs) call(ctx context.Context, method, path string, in any) ([]byte, error) {
	var payload []byte
	if in != nil {
		var err error
		if payload, err = jsonx.CanonicalJSON(in); err != nil {
			return nil, errs.E(errs.CodeInternal, "storage host legs: request encoding failed")
		}
	}
	u := l.baseURL.JoinPath(path)
	req, err := http.NewRequestWithContext(ctx, method, u.String(), bytes.NewReader(payload))
	if err != nil {
		return nil, errs.E(errs.CodeInternal, "storage host legs: request construction failed")
	}
	req.Header.Set(ManagerServiceTokenHeader, l.token)
	// 进程身份头:Manager 的服务令牌门要求成对的主体头(身份契约的传输
	// 形状)。腿调用不是用户请求——主体是编排进程,不是任何用户;授权裁决
	// 已在产品面的 admin 门完成,腿不消费主体事实。
	req.Header.Set(ManagerActorUIDHeader, "core-storage-orchestrator")
	req.Header.Set(ManagerActorRoleHeader, "ADMIN")
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	resp, err := l.client.Do(req)
	if err != nil {
		return nil, hostLegError(err)
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, hostLegBodyMax))
	if err != nil {
		return nil, errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("storage host legs: the answer was cut off (status %d); the effect may have landed", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return nil, errHostLegEnvelope{hostLegEnvelopeError(resp.StatusCode, body)}
	}
	return body, nil
}

// remoteScanPort 实现 storage.FreshScanSource 与 storage.ScanInvalidator:
// 扫描与退休水位线都落在 Manager 的协调器(同一个台账)。poison 是退休
// 未证实状态:invalidate 应答经有界重试仍失败时置位,此后 FreshScan 先
// 尝试重发(幂等,自愈),仍失败即拒绝观察——绝不在未证实退休的世界上
// 放行效应链(效应后的「写后必观察」可能拿到效应前扫描)。
type remoteScanPort struct {
	legs *storageHostLegs

	mu     sync.Mutex
	poison error
}

func newRemoteScanPort(legs *storageHostLegs) *remoteScanPort {
	return &remoteScanPort{legs: legs}
}

// ForceRefresh 宣告世界变更(效应后调用):有界重试;成功返回水位线,
// 耗尽置 poison 并返回零值水位线——域链的兜底钉因此不启用,但 FreshScan
// 的 poison 门拒绝一切后续观察(比零水位线更早、更诚实地拦住盲继续)。
func (p *remoteScanPort) ForceRefresh() time.Time {
	var last error
	for i := 0; i < invalidateRetryAttempts; i++ {
		var doc struct {
			Watermark time.Time `json:"watermark"`
		}
		if err := p.legs.callObservation(context.Background(), http.MethodPost,
			"/api/v1/service/storage-host/scan/invalidate", nil, &doc); err != nil {
			last = err
			continue
		}
		p.mu.Lock()
		p.poison = nil
		p.mu.Unlock()
		return doc.Watermark
	}
	p.mu.Lock()
	p.poison = last
	p.mu.Unlock()
	return time.Time{}
}

// FreshScan 取新鲜观察:poison 在场时先尝试重发退休标记(幂等自愈),
// 仍失败拒绝观察(SERVER_BUSY——证据通道不可用,不是「没有扫描」)。
func (p *remoteScanPort) FreshScan(ctx context.Context) (*storage.CommittedScan, bool, error) {
	p.mu.Lock()
	poisoned := p.poison != nil
	p.mu.Unlock()
	if poisoned {
		var doc struct {
			Watermark time.Time `json:"watermark"`
		}
		if err := p.legs.callObservation(ctx, http.MethodPost,
			"/api/v1/service/storage-host/scan/invalidate", nil, &doc); err != nil {
			return nil, false, errs.E(errs.CodeServerBusy,
				fmt.Sprintf("storage host legs: a previous effect retirement could not be confirmed (%v); the device world is unobservable until the channel recovers — observe nothing, re-issue nothing", err))
		}
		p.mu.Lock()
		p.poison = nil
		p.mu.Unlock()
	}
	var doc struct {
		Scan  *storage.CommittedScan `json:"scan"`
		Fresh bool                   `json:"fresh"`
	}
	if err := p.legs.callObservation(ctx, http.MethodGet,
		"/api/v1/service/storage-host/scan", nil, &doc); err != nil {
		return nil, false, err
	}
	return doc.Scan, doc.Fresh, nil
}

// remoteRefResolver 实现 storage.DeviceRefResolver:稳定引用 → boot 期
// major:minor。对端的错误类(notExist/permission)按原类重建——域引用腿
// 的三态分类(悬空 = 可证明不指目标;权限 = fail closed)跨通道保真。
type remoteRefResolver struct{ legs *storageHostLegs }

func (r remoteRefResolver) ResolveDeviceRef(ctx context.Context, ref string) (string, error) {
	var doc struct {
		Resolved   bool   `json:"resolved"`
		MajorMinor string `json:"majorMinor"`
		NotExist   bool   `json:"notExist"`
		Permission bool   `json:"permission"`
		Detail     string `json:"detail"`
	}
	if err := r.legs.callObservation(ctx, http.MethodPost,
		"/api/v1/service/storage-host/resolve-ref", map[string]string{"ref": ref}, &doc); err != nil {
		return "", err
	}
	if doc.Resolved {
		return doc.MajorMinor, nil
	}
	detail := fmt.Sprintf("resolve device ref %s: %s", ref, doc.Detail)
	switch {
	case doc.NotExist:
		return "", fmt.Errorf("%s: %w", detail, os.ErrNotExist)
	case doc.Permission:
		return "", fmt.Errorf("%s: %w", detail, os.ErrPermission)
	default:
		return "", errors.New(detail)
	}
}

// remoteNestedScanner 是 storage.NestedMountScanner(无 ctx 的函数端口)
// 的宿主半适配:纳管前嵌套挂载观察。端口形状不带 ctx(域函数端口的历史
// 形状),观察预算在 Manager 腿内(mountinfo 解析,有界)之外另有通道
// 预算兜底(callObservation 单点,naslo-mbln7——Background 观察腿不再无
// 限期等响应头);读失败上抛(域按 OBSERVATION_STALE 拒绝——证据通道失
// 效不是「没有嵌套挂载」)。
func remoteNestedScanner(legs *storageHostLegs) storage.NestedMountScanner {
	return func(mountRoot string) ([]string, error) {
		var doc struct {
			Nested []string `json:"nested"`
		}
		if err := legs.callObservation(context.Background(), http.MethodPost,
			"/api/v1/service/storage-host/nested-mounts", map[string]string{"under": mountRoot}, &doc); err != nil {
			return nil, err
		}
		return doc.Nested, nil
	}
}

// remoteFormatEffect 实现 storage.FormatEffect(整盘 mkfs 的宿主半)。
type remoteFormatEffect struct{ legs *storageHostLegs }

func (e remoteFormatEffect) FormatDevice(ctx context.Context, req storage.FormatRequest) (storage.FormatReceipt, error) {
	var receipt storage.FormatReceipt
	if err := e.legs.callEffect(ctx, http.MethodPost,
		"/api/v1/service/storage-host/effects/format", req, &receipt); err != nil {
		return storage.FormatReceipt{}, err
	}
	return receipt, nil
}

// remotePartitionEffect 实现 storage.PartitionEffect(建表/建分区的宿主半)。
type remotePartitionEffect struct{ legs *storageHostLegs }

func (e remotePartitionEffect) MakeLabel(ctx context.Context, req storage.MakeLabelRequest) (storage.PartitionLabelReceipt, error) {
	var receipt storage.PartitionLabelReceipt
	if err := e.legs.callEffect(ctx, http.MethodPost,
		"/api/v1/service/storage-host/effects/partition/mklabel", req, &receipt); err != nil {
		return storage.PartitionLabelReceipt{}, err
	}
	return receipt, nil
}

func (e remotePartitionEffect) MakePart(ctx context.Context, req storage.MakePartRequest) (storage.PartitionReceipt, error) {
	var receipt storage.PartitionReceipt
	if err := e.legs.callEffect(ctx, http.MethodPost,
		"/api/v1/service/storage-host/effects/partition/mkpart", req, &receipt); err != nil {
		return storage.PartitionReceipt{}, err
	}
	return receipt, nil
}

// remotePartitionFormatEffect 实现 storage.PartitionFormatEffect(分区文件
// 系统的宿主半;证据现取在 Manager 腿内完成,本适配只投递域请求)。
type remotePartitionFormatEffect struct{ legs *storageHostLegs }

func (e remotePartitionFormatEffect) FormatPartition(ctx context.Context, req storage.PartitionFormatRequest) (storage.FormatReceipt, error) {
	var receipt storage.FormatReceipt
	if err := e.legs.callEffect(ctx, http.MethodPost,
		"/api/v1/service/storage-host/effects/partition/format", req, &receipt); err != nil {
		return storage.FormatReceipt{}, err
	}
	return receipt, nil
}

// remoteMountCaller 实现 storage.MountCommandCaller(挂载/fstab 动作族的
// 宿主半;白名单在对端腿,本适配零裁决)。
type remoteMountCaller struct{ legs *storageHostLegs }

func (c remoteMountCaller) Call(ctx context.Context, action string, payload any) (json.RawMessage, error) {
	raw, err := jsonx.CanonicalJSON(payload)
	if err != nil {
		return nil, errs.E(errs.CodeInternal, "storage host legs: mount payload encoding failed")
	}
	var doc struct {
		Result json.RawMessage `json:"result"`
	}
	body := struct {
		Action  string          `json:"action"`
		Payload json.RawMessage `json:"payload"`
	}{Action: action, Payload: raw}
	if err := c.legs.callEffect(ctx, http.MethodPost,
		"/api/v1/service/storage-host/mount/call", body, &doc); err != nil {
		return nil, err
	}
	return doc.Result, nil
}

// remoteMountTableReader 实现 storage.MountTableReader(挂载表读取的宿主半)。
type remoteMountTableReader struct{ legs *storageHostLegs }

func (r remoteMountTableReader) ReadMountTable(ctx context.Context) (string, error) {
	var doc struct {
		Table string `json:"table"`
	}
	if err := r.legs.callObservation(ctx, http.MethodGet,
		"/api/v1/service/storage-host/mount/table", nil, &doc); err != nil {
		return "", err
	}
	return doc.Table, nil
}

// remoteHostFacts 携带 MountApplyOptions 的文件事实缝(fstab 读取与
// lstat/stat):域探针的分类词形依赖错误类,宿主腿的结构化应答在 Core
// 侧按原类重建(os.ErrNotExist/os.ErrPermission 与 fs 包同值)。
type remoteHostFacts struct{ legs *storageHostLegs }

func (f remoteHostFacts) readFstab(path string) ([]byte, error) {
	var doc struct {
		OK     bool   `json:"ok"`
		Fstab  string `json:"fstab"`
		Detail string `json:"detail"`
	}
	if err := f.legs.callObservation(context.Background(), http.MethodGet,
		"/api/v1/service/storage-host/fstab", nil, &doc); err != nil {
		return nil, err
	}
	if !doc.OK {
		return nil, fmt.Errorf("fstab %s unreadable on the host: %s", path, doc.Detail)
	}
	return []byte(doc.Fstab), nil
}

func (f remoteHostFacts) statPath(path string, follow bool) (os.FileInfo, error) {
	var doc struct {
		OK         bool   `json:"ok"`
		Mode       uint32 `json:"mode"`
		Size       int64  `json:"size"`
		Rdev       uint64 `json:"rdev"`
		IsDir      bool   `json:"isDir"`
		NotExist   bool   `json:"notExist"`
		Permission bool   `json:"permission"`
		Detail     string `json:"detail"`
	}
	if err := f.legs.callObservation(context.Background(), http.MethodPost,
		"/api/v1/service/storage-host/stat", map[string]any{"path": path, "follow": follow}, &doc); err != nil {
		return nil, err
	}
	if !doc.OK {
		detail := fmt.Sprintf("stat %s: %s", path, doc.Detail)
		switch {
		case doc.NotExist:
			return nil, fmt.Errorf("%s: %w", detail, os.ErrNotExist)
		case doc.Permission:
			return nil, fmt.Errorf("%s: %w", detail, os.ErrPermission)
		default:
			return nil, errors.New(detail)
		}
	}
	return wireFileInfo{mode: os.FileMode(doc.Mode), size: doc.Size, rdev: doc.Rdev}, nil
}

// wireFileInfo 是宿主 stat 应答的 os.FileInfo 重建:域探针消费 Mode 位形
// (symlink/device/char/dir)与 Sys().(*syscall.Stat_t).Rdev(同 OS 同构建,
// huge dev_t 编码两侧一致);其余字段探针不消费,如实零值。
type wireFileInfo struct {
	mode os.FileMode
	size int64
	rdev uint64
}

func (f wireFileInfo) Name() string       { return "" }
func (f wireFileInfo) Size() int64        { return f.size }
func (f wireFileInfo) Mode() os.FileMode  { return f.mode }
func (f wireFileInfo) ModTime() time.Time { return time.Time{} }
func (f wireFileInfo) IsDir() bool        { return f.mode.IsDir() }
func (f wireFileInfo) Sys() any {
	return &syscall.Stat_t{Rdev: f.rdev}
}

// newStorageMountApplyOptions 装配挂载结算的宿主段(MountApplyOptions 的
// 域注入形状,创建链与 boot 对账腿同源):探针/fstab/挂载效应与扫描退休
// 缝都落 Manager 的 storage-host 腿;服务用户属主取本进程运行身份——
// contentd 以 User=naslo 运行,os.Getuid/Getgid 即部署账号,mountpoint.
// ensure 的 payload 携数字 id 跨进程,helper 按它 chown(naslo-bt4m)。
func newStorageMountApplyOptions(managerWiring *ManagerProxyWiring) storage.MountApplyOptions {
	legs := newStorageHostLegs(managerWiring)
	scans := newRemoteScanPort(legs)
	stale := storage.ScanInvalidator(scans)
	ownerUID, ownerGID := os.Getuid(), os.Getgid()
	return storage.MountApplyOptions{
		FSTabPath: storageHostFSTabPath,
		Caller:    remoteMountCaller{legs: legs},
		Reader:    remoteMountTableReader{legs: legs},
		Stale:     stale,
		LstatDevice: func(path string) (os.FileInfo, error) {
			return remoteHostFacts{legs: legs}.statPath(path, false)
		},
		StatTarget: func(path string) (os.FileInfo, error) {
			return remoteHostFacts{legs: legs}.statPath(path, true)
		},
		ReadFstab:          remoteHostFacts{legs: legs}.readFstab,
		MountpointOwnerUID: &ownerUID,
		MountpointOwnerGID: &ownerGID,
	}
}

// newFstabBootReconciler 装配 fstab 族挂载意图的 boot 对账腿(naslo-bt4m
// 的两进程接线):naslo-vxb3 的对账器曾在合一形态 nasd 装配驱动
// (Start boot 清点段),naslo-mht4 两进程迁移随 cmd/nasd 摘除而失线;
// 这里按原接线形态在 Core 恢复——台账单点在 Core 库(§9「重启由各领域
// 清点自己的未完成工作」的领域归属),观察与效应经创建链同一宿主腿通道
// (newStorageMountApplyOptions 同源选项、同一退休缝),不建独立 systemd
// unit(编排点裁决,naslo-hrw3 在案)。managerWiring 缺席是装配错误:没有
// 宿主腿的 boot 对账只能谎报观察与效应;构造失败即拒绝上线(端口校验
// fail-closed)。
func newFstabBootReconciler(db *sqlite.DB, managerWiring *ManagerProxyWiring) (*storage.FstabBootReconciler, error) {
	if managerWiring == nil {
		return nil, errs.E(errs.CodeInternal,
			"contentd: the fstab boot reconciler requires the manager wiring (base url + service token); a boot sweep without host legs can only lie about observations and effects")
	}
	return storage.NewFstabBootReconciler(db, newStorageMountApplyOptions(managerWiring))
}

// remoteAggCallDoc 是 agg/call 腿的请求体(Manager 侧 hostAggCallDoc 的
// 消费侧同形;类名常量单点在 providers/zfs,两侧各引其常量,零词形副本)。
// ConfirmGuid 是内容确认半边(naslo-hqxve):销毁类的呼叫携带域面已确认的
// 池 GUID,Manager 腿原样透传进 helper payload——helper spawn 前经只读
// 探针核对,不符/缺席 typed 拒绝零 spawn;本腿不解释该字段(与 argv 同
// 姿态),非销毁类留空(omitempty,恒不出现在 wire 上)。
type remoteAggCallDoc struct {
	Class       string   `json:"class"`
	Argv        []string `json:"argv"`
	ConfirmGuid string   `json:"confirmGuid,omitempty"`
}

// remoteAggOutcome 是聚合结局交付的 wire 形状(helper.AggResult 的消费侧
// 同形——contentcore 不 import helper 是包既定事实,词形按字段名钉;
// 结局交付型动作的 stdout 是调用方解析契约的一半,截断词逐字随行)。
type remoteAggOutcome struct {
	ExitCode        int    `json:"exitCode"`
	Stdout          string `json:"stdout"`
	Stderr          string `json:"stderr"`
	StdoutTruncated bool   `json:"stdoutTruncated"`
	StderrTruncated bool   `json:"stderrTruncated"`
}

// aggChannelMargin 是呼叫预算在类超时之外的传输余量(nasd 通道适配同值):
// 类自身超时由 helper 按同一批 Class 规格执行,本余量只承载数据面。
const aggChannelMargin = time.Minute

// aggClassBudget 是五 Provider 命令类预算的查表单点(naslo-0o2m):预算
// 常量单源在各 Provider(RegisterClasses 与 ClassBudget 消费同一份记录,
// 与 executil 注册表解耦——通道侧进程不必装工具也拿得到同一份预算),
// 本查表只折叠,零词形副本。五词表都不认的类 = ok false。
func aggClassBudget(class string) (time.Duration, bool) {
	if budget, ok := zfs.ClassBudget(class); ok {
		return budget, true
	}
	if budget, ok := mdadm.ClassBudget(class); ok {
		return budget, true
	}
	if budget, ok := lvm.ClassBudget(class); ok {
		return budget, true
	}
	if budget, ok := btrfs.ClassBudget(class); ok {
		return budget, true
	}
	return mergerfs.ClassBudget(class)
}

// remoteAggChannel 实现 zfs.EffectChannel(naslo-rtam;zfs boot 对账链的
// 池/数据集动词通道)与 btrfs/mdadm/lvm/mergerfs 各包 EffectChannel
// (naslo-0o2m;冗余创建链的聚合效应与收据读回通道)——五包窄接口同形
// 独立声明,本适配一个实现同满足:命令类呼叫经 Manager 的 storage-host
// agg 腿投递到 nas-helper 既有 storage.agg.<class> 受控动作族——执行端、
// argv 白名单与 nasd 通道零漂移(同批类规格单源),零新特权路径。
// executil.Result 形状保持:Provider 效应面的既有三态结算(非零退出=
// DEPENDENCY_BLOCKED/读回不认账=OPERATION_UNCERTAIN/kill=EXEC_UNCERTAIN)
// 零改动;通道层三态折叠(拨号失败=DEPENDENCY_BLOCKED、typed 信封逐字、
// 应答解不出结局=OPERATION_UNCERTAIN)由 callEffect 收口,本适配零二次
// 解释。
type remoteAggChannel struct {
	legs *storageHostLegs
}

// RunClass 经 agg 腿执行一次命令类呼叫,结果保持 executil.Result 形状
// (nasd 通道适配同形;预算 = 类超时 + 传输余量——预算是 providers 各包
// 的装配常量(ClassBudget,aggClassBudget 查表单点),与进程内 executil
// 注册表解耦:通道侧进程不必装后端工具,executil 在册与否是执行端事实
// 不是预算事实)。类不在五 Provider 词表 = 本适配 typed 拒绝,一个字节
// 都不出门。
func (c remoteAggChannel) RunClass(ctx context.Context, class string, args []string) (executil.Result, error) {
	return c.runClass(ctx, class, args, "")
}

// RunClassConfirmed 是内容确认半边的通道投递(naslo-hqxve,zfs.
// ConfirmChannel 的实现):confirm 非空的销毁类呼叫把域面已确认的池 GUID
// 放进请求体——Manager 腿原样透传进 helper payload,helper spawn 前经只
// 读探针精确比对,不符/缺席 typed 拒绝零 spawn。预算与三态折叠同 RunClass
// (同一执行缝,只多一个透传字段)。
func (c remoteAggChannel) RunClassConfirmed(ctx context.Context, class string, args []string, confirm string) (executil.Result, error) {
	return c.runClass(ctx, class, args, confirm)
}

func (c remoteAggChannel) runClass(ctx context.Context, class string, args []string, confirm string) (executil.Result, error) {
	budget, ok := aggClassBudget(class)
	if !ok {
		return executil.Result{}, errs.E(executil.CodeClassUnregistered,
			fmt.Sprintf("agg channel: command class %q is not in the provider vocabulary", class),
			"class", class)
	}
	callCtx, cancel := context.WithTimeout(ctx, budget+aggChannelMargin)
	defer cancel()
	var doc struct {
		Result remoteAggOutcome `json:"result"`
	}
	if err := c.legs.callEffect(callCtx, http.MethodPost,
		"/api/v1/service/storage-host/agg/call",
		remoteAggCallDoc{Class: class, Argv: append([]string(nil), args...), ConfirmGuid: confirm}, &doc); err != nil {
		return executil.Result{}, err
	}
	return executil.Result{
		Stdout:    []byte(doc.Result.Stdout),
		Stderr:    []byte(doc.Result.Stderr),
		ExitCode:  doc.Result.ExitCode,
		Truncated: doc.Result.StdoutTruncated || doc.Result.StderrTruncated,
	}, nil
}

// remoteDirEntries 是目录内容观察的宿主半适配(naslo-rtam):storage-host
// dir-entries 腿 → zfs S8 目标探针的 readDir 缝形状。探针只消费「条目非
// 空/错误类」;条目名透传(诊断),截断响应必非空(上界已过判定线,截断
// 不改变任何判定词)。错误类按原类重建(os.ErrNotExist/os.ErrPermission
// ——remoteHostFacts.statPath 同一重建纪律)。
func remoteDirEntries(legs *storageHostLegs) func(string) ([]os.DirEntry, error) {
	return func(path string) ([]os.DirEntry, error) {
		var doc struct {
			OK         bool     `json:"ok"`
			Entries    []string `json:"entries"`
			Truncated  bool     `json:"truncated"`
			NotExist   bool     `json:"notExist"`
			Permission bool     `json:"permission"`
			Detail     string   `json:"detail"`
		}
		if err := legs.callObservation(context.Background(), http.MethodPost,
			"/api/v1/service/storage-host/dir-entries", map[string]string{"path": path}, &doc); err != nil {
			return nil, err
		}
		if !doc.OK {
			detail := fmt.Sprintf("read dir %s: %s", path, doc.Detail)
			switch {
			case doc.NotExist:
				return nil, fmt.Errorf("%s: %w", detail, os.ErrNotExist)
			case doc.Permission:
				return nil, fmt.Errorf("%s: %w", detail, os.ErrPermission)
			default:
				return nil, errors.New(detail)
			}
		}
		entries := make([]os.DirEntry, 0, len(doc.Entries))
		for _, name := range doc.Entries {
			entries = append(entries, remoteDirEntry(name))
		}
		return entries, nil
	}
}

// remoteDirEntry 是宿主条目名的 os.DirEntry 重建:探针只消费条目计数,
// 其余方法如实零值(wireFileInfo 同款重建纪律)。
type remoteDirEntry string

func (e remoteDirEntry) Name() string               { return string(e) }
func (e remoteDirEntry) IsDir() bool                { return false }
func (e remoteDirEntry) Type() os.FileMode          { return 0 }
func (e remoteDirEntry) Info() (os.FileInfo, error) { return nil, os.ErrNotExist }

// remoteZFSImportAllowlist 实现 storage.ZFSImportAllowlist(naslo-rtam;
// cmd/nasd zfsImportAllowlist 的两进程落位):新鲜扫描(storage-host scan
// 腿,与创建链同一退休缝)→ zfs_member 分区行(标签坐在成员盘 -part1 上,
// devicecandidate.go 同一事实面)→ member-refs 腿反解稳定 by-id/by-path
// 引用(方向与 resolve-ref 腿相反,宿主半在 Manager)。白名单不按池归属
// 过滤:扫描侧 UUID 与十进制池 GUID 的词形等价无逐字实机样本(destroy_
// zfs.go 文件头同一取证),池身份由导入收据 GUID==台账 GUID 钉死。零成员
// 解析(世界无 zfs 签名)= 诚实空集,由域面按「池缺席的 typed 观察」处置,
// 行不盲改;扫描/解析失败 = typed 上抛(观察通道失灵,fail-closed),
// 绝不部分白名单。
type remoteZFSImportAllowlist struct {
	scans storage.FreshScanSource
	legs  *storageHostLegs
}

func (a remoteZFSImportAllowlist) ImportMemberRefs(ctx context.Context) ([]string, error) {
	scan, _, err := a.scans.FreshScan(ctx)
	if err != nil {
		return nil, fmt.Errorf("contentd: zfs import allowlist: fresh scan: %w", err)
	}
	if scan == nil {
		return nil, errs.E(errs.CodeObservationStale,
			"contentd: zfs import allowlist: no settled device scan in this boot generation; the member world is unobserved")
	}
	majorMinors := make([]string, 0, len(scan.Devices))
	for _, row := range scan.Devices {
		if row.Fstype == storage.ZFSMemberFSType {
			majorMinors = append(majorMinors, row.MajorMinor)
		}
	}
	if len(majorMinors) == 0 {
		return nil, nil // 诚实空集:世界无 zfs 成员签名(池缺席的观察面)
	}
	var doc struct {
		Refs     []string `json:"refs"`
		Complete bool     `json:"complete"`
	}
	if err := a.legs.callObservation(ctx, http.MethodPost,
		"/api/v1/service/storage-host/member-refs",
		map[string]any{"majorMinors": majorMinors}, &doc); err != nil {
		return nil, err
	}
	if !doc.Complete || len(doc.Refs) != len(majorMinors) {
		return nil, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("contentd: zfs import allowlist: %d zfs member row(s) resolve to no stable by-id/by-path reference; the member evidence is incomplete",
				len(majorMinors)))
	}
	return doc.Refs, nil
}

// zfsCachefilePath 派生受控 cachefile 落点并确保 zfs 状态目录在场(nasd
// 同规:数据目录下的 zfs 状态子目录,0700;受管池永不进系统全局
// zpool.cache,providers/zfs doc.go「受控 cachefile」节)。目录建不出是
// 装配错误(构造失败即拒绝上线)。
func zfsCachefilePath(dataDir string) (string, error) {
	dir := filepath.Join(dataDir, "zfs")
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("contentd: zfs state dir: %w", err)
	}
	return filepath.Join(dir, "cachefile"), nil
}

// newZFSRemoteOps 装配通道化 zfs Ops(naslo-rtam 接线配方,boot 对账腿与
// 冗余创建面共用——同构装配单点,零配方漂移):池动词与数据集挂载效应经
// agg 腿(远程Agg 通道),S8 目标探针的 lstat/readDir 投到宿主观察腿
// (Core 进程内 os 实现看不见宿主世界),挂载表读回走创建链同一 Reader 缝。
func newZFSRemoteOps(legs *storageHostLegs, mountOpts storage.MountApplyOptions) (*zfs.Ops, error) {
	return zfs.NewOpsViaProbes(remoteAggChannel{legs: legs}, mountOpts.Reader,
		mountOpts.LstatDevice, remoteDirEntries(legs))
}

// newZFSBootReconciler 装配 zfs 台账的 boot 对账腿(naslo-rtam 的两进程
// 接线;naslo-hrw3 的对账器曾在合一形态 nasd 装配由 Start boot 清点段
// 驱动,naslo-mht4 两进程迁移随 cmd/nasd 摘除而失线,fstab 侧先例 naslo-
// bt4m 同族恢复):台账单点在 Core 库(§9「重启由各领域清点自己的未完成
// 工作」的领域归属);池动词(身份读/身份绑定导入)与数据集挂载效应经
// Manager 的 agg 腿走 nas-helper 既有 storage.agg.zfs.* 受控动作族——
// 执行端与 argv 白名单和 nasd 通道单源,零新特权路径;观察(挂载表/stat/
// 扫描/目录内容/成员引用)经既有观察腿(newStorageMountApplyOptions 同源
// 选项、同一退休缝)。受控 cachefile 从 Core 数据目录派生(导入必须钉受控
// 落点,池对全局 import cache 的隔离跨重启成立)。不建独立 systemd unit
// (编排点裁决,naslo-hrw3 在案)。managerWiring 缺席是装配错误:没有宿主
// 腿的 boot 对账只能谎报观察与效应;构造失败即拒绝上线(端口校验
// fail-closed)。
func newZFSBootReconciler(db *sqlite.DB, managerWiring *ManagerProxyWiring, dataDir string) (*storage.ZFSBootReconciler, error) {
	if managerWiring == nil {
		return nil, errs.E(errs.CodeInternal,
			"contentd: the zfs boot reconciler requires the manager wiring (base url + service token); a boot sweep without host legs can only lie about observations and effects")
	}
	legs := newStorageHostLegs(managerWiring)
	mountOpts := newStorageMountApplyOptions(managerWiring)
	// 池动词与数据集挂载效应同一通道化 Ops(nasd 同构;配方单点
	// newZFSRemoteOps):效应经 agg 腿,S8 目标探针的 lstat/readDir 投到
	// 宿主观察腿,挂载表读回走创建链同一 Reader 缝。
	zfsOps, err := newZFSRemoteOps(legs, mountOpts)
	if err != nil {
		return nil, fmt.Errorf("contentd: zfs boot ops: %w", err)
	}
	cachefile, err := zfsCachefilePath(dataDir)
	if err != nil {
		return nil, err
	}
	zfsBootOps, err := zfs.NewBootOps(zfsOps, cachefile)
	if err != nil {
		return nil, fmt.Errorf("contentd: zfs boot ops: %w", err)
	}
	mountOpts.ZFSDatasetMount = zfsOps
	return storage.NewZFSBootReconciler(db, zfsBootOps,
		remoteZFSImportAllowlist{scans: newRemoteScanPort(legs), legs: legs}, mountOpts)
}

// remoteRedundantFormatEffect 实现 storage.FormatEffect 的聚合产物格式化
// 腿(naslo-0o2m;块设备后端 mdadm/LVM 的上层文件系统):聚合设备不在扫描
// 台账,域按收据引用调用且不带可复核证据——证据现取归宿主半(Manager 腿
// 内按引用 stat+sysfs 现取,storagehost.go 的 redundantFormatEffect 同一
// 适配),本适配只投递域请求。三态折叠由 callEffect 与对端适配收口,零
// 二次解释。
type remoteRedundantFormatEffect struct{ legs *storageHostLegs }

func (e remoteRedundantFormatEffect) FormatDevice(ctx context.Context, req storage.FormatRequest) (storage.FormatReceipt, error) {
	var receipt storage.FormatReceipt
	if err := e.legs.callEffect(ctx, http.MethodPost,
		"/api/v1/service/storage-host/effects/aggregate/format", req, &receipt); err != nil {
		return storage.FormatReceipt{}, err
	}
	return receipt, nil
}

// remoteDestroyEffect 实现 storage.DestroyEffect(擦除效应的宿主半,
// naslo-zq3u;cmd/nasd helperDestroyEffect 的两进程落位):证据前置在
// Manager 腿内完成(无闸核验证据的呼叫在对端就被 typed 拒),三态折叠
// 由 callEffect 与对端适配收口,本适配零二次解释。
type remoteDestroyEffect struct{ legs *storageHostLegs }

func (e remoteDestroyEffect) WipeDevice(ctx context.Context, req storage.DestroyRequest) (storage.DestroyReceipt, error) {
	var receipt storage.DestroyReceipt
	if err := e.legs.callEffect(ctx, http.MethodPost,
		"/api/v1/service/storage-host/effects/wipe", req, &receipt); err != nil {
		return storage.DestroyReceipt{}, err
	}
	return receipt, nil
}

// 编译期钉:宿主半适配满足域擦除效应端口,端口改形编译即红。
var _ storage.DestroyEffect = remoteDestroyEffect{}

// remoteRedundantRouter 是聚合效应端口的布局分派面(naslo-0o2m;cmd/nasd
// redundantEffectRouter 的两进程落位):按域冻结词表 LayoutBackend 把
// RedundantEffectRequest 路由到后端 Provider 效应面。各效应面都实现
// storage.RedundantCreateEffect 且自带三态结算(非零退出=DEPENDENCY_
// BLOCKED stderr 逐字/读回不认账=OPERATION_UNCERTAIN/kill=EXEC_UNCERTAIN
// ——providers 各包钉测),本分派面只做分派,不折叠任何后端决策。
//
// 与 nasd 分派面的差异(装配形态使然,逐字登记):
//   - 无分派前聚合通道预检(nasd preflightAggregationChannel):那个预检
//     防的是「特权腿缺席时生产身份直跑必拒的必败路径」(naslo-tr4p/n1fi
//     ——合一形态里存在直跑路径);两进程下效应只有宿主腿一条路,类不在
//     Manager 封闭表 = 通道层 typed 拒绝、动作不在 helper = 执行端 typed
//     拒绝,都逐字透传——没有直跑路径,预检没有消费者(纪律 10),不移植;
//   - 无 nil 效应面分支:五个效应面在装配期构造,构造失败即拒绝上线
//     (fail-closed),缺席不冒充缺席词(缺席词留给诚实缺席的装配)。
//
// mdadm/lvm/btrfs 效应面经 NewEffectsVia(通道化,读回腿同经特权通道——
// 收据可结算的前提);mergerfs 聚合腿的挂载效应经同一 agg 腿(分支不是
// 盘,通道成员证据门对空集空过;分支表读回走原生 xattr——两进程部署
// contentd 与宿主同机,只读 xattr 无特权,合一形态同一适配);zfs 池腿
// 经通道化 Ops(受控 cachefile,与 boot 对账腿同构)。节点选点(/proc/
// mdstat + /dev)与成员引用解析(os.Stat)零特权,Provider 面保留进程内
// 直读(NewEffectsVia 既有裁决)。
type remoteRedundantRouter struct {
	mdadm    *mdadm.Effects
	lvm      *lvm.Effects
	btrfs    *btrfs.Effects
	mergerfs storage.RedundantCreateEffect
	zfs      storage.RedundantCreateEffect
}

// CreateRedundant 实现 storage.RedundantCreateEffect:布局词 → 后端效应面
// 分派(恰好一次;后端三态决策逐字上抛)。
func (r remoteRedundantRouter) CreateRedundant(ctx context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	backend, ok := storage.LayoutBackend(req.Layout)
	if !ok {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("redundant layout %q is not in the product vocabulary", req.Layout),
			"field", "layout", "layout", req.Layout)
	}
	switch backend {
	case storage.BackendMDADM:
		return r.mdadm.CreateRedundant(ctx, req)
	case storage.BackendLVM:
		return r.lvm.CreateRedundant(ctx, req)
	case storage.BackendBtrfs:
		return r.btrfs.CreateRedundant(ctx, req)
	case storage.BackendMergerfs:
		return r.mergerfs.CreateRedundant(ctx, req)
	case storage.BackendZFS:
		return r.zfs.CreateRedundant(ctx, req)
	default:
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeUnsupported,
			fmt.Sprintf("layout %q has no executable aggregation effect in this assembly: the %s effect leg is not delivered by this build", req.Layout, backend),
			"layout", req.Layout, "backend", backend)
	}
}

// 编译期钉:分派面满足域聚合效应端口,端口改形编译即红。
var _ storage.RedundantCreateEffect = remoteRedundantRouter{}

// storageOrchestrators 是 Core 侧域链装配体(创建/初始化/冗余/销毁四族):
// 真实 Core 库(台账单点)+ Core 本地串行闸(跨链互斥单点,四链共享同一
// 实例——nasd 装配同裁决)+ 宿主腿远端适配。
type storageOrchestrators struct {
	creator     *storage.SingleDiskCreator
	initializer *storage.DiskInitializer
	redundant   *storage.RedundantSpaceCreator
	// prechecker/destroyer/zfsDestroyer 是销毁族三件(naslo-zq3u):预检
	// 闸与块设备销毁链/zfs 池销毁链;串行闸与创建族共享同一实例(成员集
	// 键互斥,destroy_migrate_interleave_test.go 同一法系)。
	prechecker   *storage.DestroyPrechecker
	destroyer    *storage.SpaceDestroyer
	zfsDestroyer *storage.ZFSSpaceDestroyer
	// gate 是四族共享的串行闸(装配钉测缝:TestStorageCreateFamilyShares
	// SerialGate 断言同源)。
	gate *storage.CreateSerialGate
}

// newStorageOrchestrators 装配 Core 侧的创建/初始化/冗余/销毁域链:真实
// Core 库(台账单点)+ Core 本地串行闸(跨链互斥单点,四链共享同一实例
// ——nasd 装配同裁决)+ 宿主腿远端适配。域构造器的端口校验 fail-closed
// (带病配置拒绝上线)。managerWiring 为 nil 是装配错误:没有宿主腿的编排
// 器只能谎报观察或谎成效应。挂载根用产品默认(/srv/spaces——产品词形,与
// nasd 装配同词)。dataDir 派生 zfs 受控 cachefile 落点(冗余创建面的 zfs
// 池腿与 boot 对账腿同一纪律:池永不进系统全局 zpool.cache)。
func newStorageOrchestrators(db *sqlite.DB, managerWiring *ManagerProxyWiring, dataDir string) (*storageOrchestrators, error) {
	if managerWiring == nil {
		return nil, errs.E(errs.CodeInternal,
			"contentd: the storage orchestrators require the manager wiring (base url + service token); a chain face without host legs can only lie about observations and effects")
	}
	legs := newStorageHostLegs(managerWiring)
	scans := newRemoteScanPort(legs)
	refs := remoteRefResolver{legs: legs}
	stale := storage.ScanInvalidator(scans)
	// 挂载结算的宿主段(探针/fstab/挂载效应/挂载点 ensure)与 boot 对账
	// 腿同源:同一腿通道、同一退休缝、同一服务用户属主(域 MountApply-
	// Options 的注入形状,nasd 装配同构)。
	mountOpts := newStorageMountApplyOptions(managerWiring)
	gate := storage.NewCreateSerialGate()
	creator, err := storage.NewSingleDiskCreator(db,
		scans,
		remoteFormatEffect{legs: legs},
		refs,
		stale,
		mountOpts,
		remoteNestedScanner(legs),
		gate)
	if err != nil {
		return nil, fmt.Errorf("contentd: single-disk creator: %w", err)
	}
	initializer, err := storage.NewDiskInitializer(db,
		scans,
		remotePartitionEffect{legs: legs},
		remotePartitionFormatEffect{legs: legs},
		refs,
		stale,
		mountOpts,
		remoteNestedScanner(legs),
		gate)
	if err != nil {
		return nil, fmt.Errorf("contentd: disk initializer: %w", err)
	}
	// 冗余创建面(naslo-0o2m;cmd/nasd storage_wiring.go 的两进程落位):
	// 聚合效应经布局分派面走 Provider 效应面,五后端的效应与收据读回腿
	// 都经 agg 腿(nas-helper storage.agg.<class> 受控动作族,root 执行);
	// 块设备后端(mdadm/LVM)的上层格式化腿经聚合产物格式化腿(证据现取
	// 在 Manager 半);zfs 池腿的通道化 Ops 与 boot 对账腿同构(受控
	// cachefile 从 Core 数据目录派生),同一 Ops 注入挂载选项的
	// ZFSDatasetMount 缝(canmount=noauto 数据集的结算动词);ScanInvalidator
	// 与扫描源同一退休缝;串行闸与单盘/初始化链共享同一实例。
	zfsOps, err := newZFSRemoteOps(legs, mountOpts)
	if err != nil {
		return nil, fmt.Errorf("contentd: redundant zfs ops: %w", err)
	}
	cachefile, err := zfsCachefilePath(dataDir)
	if err != nil {
		return nil, err
	}
	zfsEffects, err := zfs.NewAggregateEffects(zfsOps, cachefile)
	if err != nil {
		return nil, fmt.Errorf("contentd: zfs aggregate effects: %w", err)
	}
	mergerfsEffects, err := mergerfs.NewAggregateEffects(remoteAggChannel{legs: legs},
		mountOpts.Reader, mergerfs.NativeXattrLister{})
	if err != nil {
		return nil, fmt.Errorf("contentd: mergerfs aggregate effects: %w", err)
	}
	redundantMountOpts := mountOpts
	redundantMountOpts.ZFSDatasetMount = zfsOps
	redundant, err := storage.NewRedundantSpaceCreator(db,
		scans,
		remoteRedundantRouter{
			mdadm:    mdadm.NewEffectsVia(remoteAggChannel{legs: legs}),
			lvm:      lvm.NewEffectsVia(remoteAggChannel{legs: legs}),
			btrfs:    btrfs.NewEffectsVia(remoteAggChannel{legs: legs}),
			mergerfs: mergerfsEffects,
			zfs:      zfsEffects,
		},
		remoteRedundantFormatEffect{legs: legs},
		refs,
		stale,
		redundantMountOpts,
		remoteNestedScanner(legs),
		gate)
	if err != nil {
		return nil, fmt.Errorf("contentd: redundant space creator: %w", err)
	}
	// 销毁族(naslo-zq3u;cmd/nasd storage_wiring.go 销毁器块的两进程落位):
	// 外域引用组合(sharing/protection/sync 三域台账同在 Core 库,直读零
	// 跨进程腿,storageforeignrefs.go)注入预检器与 zfs 销毁器(构造期
	// fail-closed——看不见的域不等于不存在);擦除效应经 effects/wipe 腿
	// (证据前置与三态折叠在对端适配);zfs 池动词复用冗余面同一通道化
	// Ops(身份读回类与 boot 链同表,成员表读与池销毁两类随本票开入 agg
	// 白名单);池成员表的稳定引用解析复用 refs 同一宿主腿(StableDeviceRef
	// Resolver 与 DeviceRefResolver 同一方法形);ScanInvalidator 与扫描源
	// 同一退休缝(「签名缺席」的确认必是效应后重观察);串行闸与创建族
	// 共享同一实例(跨链重叠设备集互斥单点在 Core)。
	foreignRefs := newForeignReferences(db)
	prechecker, err := storage.NewDestroyPrechecker(db, scans, refs, foreignRefs)
	if err != nil {
		return nil, fmt.Errorf("contentd: destroy prechecker: %w", err)
	}
	destroyEffect := remoteDestroyEffect{legs: legs}
	destroyer, err := storage.NewSpaceDestroyer(db,
		scans,
		destroyEffect,
		stale,
		prechecker,
		mountOpts,
		gate)
	if err != nil {
		return nil, fmt.Errorf("contentd: space destroyer: %w", err)
	}
	zfsDestroyOps, err := zfs.NewDestroyOps(zfsOps)
	if err != nil {
		return nil, fmt.Errorf("contentd: zfs destroy ops: %w", err)
	}
	zfsDestroyer, err := storage.NewZFSSpaceDestroyer(db,
		scans,
		zfsDestroyOps,
		refs,
		destroyEffect,
		stale,
		foreignRefs,
		gate)
	if err != nil {
		return nil, fmt.Errorf("contentd: zfs space destroyer: %w", err)
	}
	return &storageOrchestrators{
		creator:      creator,
		initializer:  initializer,
		redundant:    redundant,
		prechecker:   prechecker,
		destroyer:    destroyer,
		zfsDestroyer: zfsDestroyer,
		gate:         gate,
	}, nil
}
