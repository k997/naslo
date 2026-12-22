package syncsftp

// transport 实现:域端口(SyncTransport + SyncDeleter + CapabilityProber)
// 在「另一台 NAS 的 SFTP 目录树」上的落地(naslo-dpt.7)。
//
// 端点注册表(Endpoint/Registry)由装配层注入:StorageUID → 连接事实
// (host/port/user/凭据/钉扎指纹/根路径)。凭据只在内存——永不落盘、
// 永不进 argv、永不进日志或错误串;注册持久化属装配面(cmd/nasd 接线,
// 本票不接线,需求记录在票报告)。
//
// 版本 token:本端点类没有服务端内容版本,Version = "sha256:<hex>"
// (内容摘要,§8.2 判变依据的第一形态)。mtime/size 只在窗口稳定性
// 证明里作「尺寸一致性」核对,绝不单独充当版本(§8.2 硬裁决)。
//
// 围栏写:临时文件(远端同目录 .naslo-sync-tmp-* 前缀,Scan 跳过——
// transport 内部暂存物不是端点内容)+ fsync@openssh.com + 发布 + 发布后
// re-stat 观察(写后必观察;观察不符是 OBSERVATION_STALE,绝不是成功)。
// 发布原语按动词语义分工:no-replace 创建用经典 SSH_FXP_RENAME
// (type 18;服务端对已存在目标确定性失败,绝不替换,naslo-1hh),
// 条件替换用 posix-rename@openssh.com(原子覆盖)。扩展缺席时写面
// typed UNSUPPORTED,对应模式由域能力矩阵禁用——不降级硬跑。

import (
	"context"
	"crypto/sha256"
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"os"
	"path"
	"path/filepath"
	"sort"
	"strings"
	"sync"
	"syscall"
	"time"

	"golang.org/x/crypto/ssh"

	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
	"naslo/internal/ids"
)

// CodeSFTPHostKeyMismatch 是宿主钥指纹不匹配的确定性 typed 码(安全
// 拒绝:绝不继续、绝不重试)。
const CodeSFTPHostKeyMismatch = errs.Code("SFTP_HOST_KEY_MISMATCH")

func init() {
	errs.Declare(CodeSFTPHostKeyMismatch)
	errs.Define(CodeSFTPHostKeyMismatch, 502, errs.Terminal)
}

// DefaultMaxScanEntries 是单次扫描的条目预算(与 fslocal 盘点预算同形
// ——fail closed:超限答 Complete=false,不完整扫描永远不是判定依据)。
const DefaultMaxScanEntries = 65536

// DefaultMaxFileReadBytes 是单文件读面的字节预算(naslo-08ceh):读窗
// (readStagedWindow)与逐文件摘要(hashFileByPath——Scan/Verify/写删
// 围栏共用)的实际字节一律封顶在此。量级对照同仓
// internal/domain/sync/rebaseline.go 的 maxRebaselineReadBytes=1<<30
// LimitReader 纪律(接纳面只认 1 GiB 内的对象);超限 typed
// SOURCE_UNSTABLE——摘要/窗口证明不了完整,绝不冒充。它防的是失控或
// 恶意端点类:「声明小尺寸、流式输出无限数据」把本地 scratch 与带宽
// 无界灌满(声明尺寸只是读后核对的事实,不是读前预算)。
const DefaultMaxFileReadBytes = 1 << 30

// maxFileReadBytes 是上面的测试缝(生产恒默认值;sessionIdleTimeout 的
// 包级 var 先例)。
var maxFileReadBytes = int64(DefaultMaxFileReadBytes)

// tempPrefix 是远端暂存物前缀;Scan 跳过它(transport 内部暂存不是
// 端点内容),崩溃遗留的暂存物因此在枚举面不可见、在下一次同名写入时
// 被 EXCL 语义挡住改名。枚举面的跳过先于词表校验(暂存名不进词表,
// naslo-b2fd:修前词表校验先于跳过分支,遗留暂存名使整扫 SCHEMA_INVALID,
// 与本注释承诺矛盾);寻址面(Read/Write/Delete 经 scopePath)对暂存名
// 一律 typed 拒绝,两个面互不放松。
const tempPrefix = ".naslo-sync-tmp-"

// windowPrefix 是本地读窗暂存文件的前缀(naslo-ty9o):读窗落在装配注入
// 的 scratch 根下,boot 清点(SweepScratchWindows)按前缀+属主回收崩溃
// 遗留——SIGKILL 不走 NX-0471 进程内放弃腿,finalizer 按裁决不参与,
// 前缀就是机器可读的回收事实。
const windowPrefix = "naslo-sftp-window-"

// ReasonScratchNotWired 是未注入 scratch 根的装配的诚实降级词
// (naslo-ty9o;restore_placement.go 的 RESTORE_ROOTS_NOT_WIRED 同族):
// 读窗必须落盘全量字节,装配缺席时 typed 拒绝——静默回落 /tmp 会把本票
// 修的无界崩溃泄漏原样带回(fail-closed,绝不 fail-open)。
const ReasonScratchNotWired = "SCRATCH_NOT_WIRED"

// DefaultDialTimeout 是拨号/握手预算。
const DefaultDialTimeout = 10 * time.Second

// DefaultSessionIdleTimeout 是会话级 IO 预算的 idle 形态(naslo-tu32):
// 一条会话上「没有完成任何请求/应答交换」持续超过该窗口,即判定远端
// 静默(黑洞/hang),看门狗关闭底层连接解除阻塞的管道读。
//
// 为什么是 idle 而不是总时长:一次 Scan 在一条会话上对预算上限
// (DefaultMaxScanEntries)逐文件 open/read/close——65536 个条目在
// 100ms RTT 的慢速链路上是小时级的合法单会话工作,任何量级的总时长
// 预算都会误杀它;而任何单个 SFTP 请求(含大写入后的 fsync 冲刷)在
// 健康端点上远低于 10 分钟。idle 以「远端多久没有交出任何应答」为
// 证据,健康但慢的会话每个请求都在续命,静默远端恰好在预算内暴露。
const DefaultSessionIdleTimeout = 10 * time.Minute

// sessionIdleTimeout 是上面的测试缝(生产恒默认值;同 bannerPeekTimeout
// 的包级 var 先例)。
var sessionIdleTimeout = DefaultSessionIdleTimeout

var bannerPeekTimeout = 3 * time.Second

// timeNow 供错误分类取截止时间(测试缝)。
var timeNow = time.Now

// Endpoint 是一个远端 SFTP 端点的注册事实。凭据字段只存活在内存。
type Endpoint struct {
	Host string
	Port int
	User string
	// Password 与 PrivateKeyPEM 二选一;两者都在内存注入。
	Password string
	// PrivateKeyPEM 是可选的客户端私钥(PEM);KeyPassphrase 为其口令。
	PrivateKeyPEM []byte
	KeyPassphrase string
	// HostKeyFingerprint 是钉扎的宿主钥指纹("SHA256:<base64>",OpenSSH
	// 拼写)。空指纹按注册不完整 typed 拒绝——没有「先连再看」的形状。
	HostKeyFingerprint string
	// Root 是端点在远端的根目录("" = 服务端默认目录)。
	Root string
}

// dialTimeout 返回拨号预算。
func (e Endpoint) dialTimeout() time.Duration { return DefaultDialTimeout }

// Registry 把 sync 端点选择器的 StorageUID 解析成远端连接事实。
type Registry map[string]Endpoint

// Transport 是 SFTP 远端端点 transport。并发安全(每次调用独立拨号;
// 正确性优先,连接复用属装配层优化)。
type Transport struct {
	endpoints      Registry
	maxScanEntries int
	// scratchDir 是装配注入的本地读窗 scratch 根(naslo-ty9o):Read 的
	// 全尺寸窗口落这里,绝不落 /tmp——长驻守护进程被杀(OOM/断电/升级)
	// 的遗留由 boot 清点按前缀+属主回收。空 = 本装配未接线,Read typed
	// 拒绝(ReasonScratchNotWired,fail-closed:无默认回落)。
	scratchDir string
	// raceHook 在写面围栏之后、发布之前与删面围栏之后、捕获之前注入
	// 远端交错(naslo-1hh / naslo-yl43 并发交错竖切专用:构造「围栏后
	// 并发创建/改写者」的确定性时序)。生产恒 nil,调用面只留 nil 判断;
	// 挂在 transport 实例上而非包级变量,竖切腿并行(naslo-wnrf)时钩子
	// 只对本实例生效,互不串扰。
	raceHook func()
}

// NewTransport 装配一个 transport;registry 为 nil 时任何端点解析都
// typed 拒绝(fail closed:未注册端点不是空树)。scratchDir 是读窗的
// scratch 根(装配注入的数据面路径,cmd/nasd 落 <data-dir>/scratch):
// 空串合法构造但 Read 一律 typed 拒绝——窗口必须有落点,回落 /tmp 是
// 本票(naslo-ty9o)修的无界泄漏,不做。
func NewTransport(registry Registry, scratchDir string) *Transport {
	if registry == nil {
		registry = Registry{}
	}
	return &Transport{endpoints: registry, maxScanEntries: DefaultMaxScanEntries, scratchDir: scratchDir}
}

// endpointFor 解析选择器到注册端点。未知端点是配置错误(确定性的),
// 不是「不可达」。
func (t *Transport) endpointFor(ep domainsync.EndpointSelector) (Endpoint, error) {
	e, ok := t.endpoints[ep.StorageUID]
	if !ok {
		return Endpoint{}, errs.E(errs.CodeSchemaInvalid,
			"sftp transport has no registration for endpoint "+ep.StorageUID)
	}
	return e, nil
}

// scopePath 把端点根、scope 与相对路径拼成远端路径。root 是注册事实
// (整体保留,含绝对形态的前导斜杠);scope 与 rel 的每一段先过安全
// 校验(服务端给的文件名同样不可信:..、NUL、空段、暂存前缀一律拒绝)。
func scopePath(root, scope, rel string) (string, error) {
	validate := func(seg string) (string, error) {
		switch {
		case seg == "" || seg == ".":
			return "", nil
		case seg == "..":
			return "", errs.E(errs.CodeSchemaInvalid,
				`endpoint path must not contain ".." segments`)
		case strings.ContainsRune(seg, '\x00'):
			return "", errs.E(errs.CodeSchemaInvalid,
				"endpoint path must not contain NUL")
		case seg == tempPrefix || strings.HasPrefix(seg, tempPrefix):
			return "", errs.E(errs.CodeSchemaInvalid,
				"endpoint path must not address transport staging files")
		case len(seg) > 255:
			return "", errs.E(errs.CodeSchemaInvalid,
				"endpoint path segment exceeds 255 bytes")
		}
		return seg, nil
	}
	parts := []string{}
	if strings.TrimSpace(root) != "" {
		parts = append(parts, root)
	}
	for _, raw := range []string{scope, rel} {
		if raw == "" {
			continue
		}
		for _, piece := range strings.Split(raw, "/") {
			seg, err := validate(piece)
			if err != nil {
				return "", err
			}
			if seg != "" {
				parts = append(parts, seg)
			}
		}
	}
	return strings.Join(parts, "/"), nil
}

// withSession 在一个新拨号的 SFTP 会话上运行 fn,用毕关闭。
//
// 会话级 IO 看门狗(naslo-tu32):SSH 握手之后的一切通道 IO(子系统
// 协商、INIT、每个请求/应答)阻塞在无 deadline 的管道读上——ctx 取消
// 与远端静默都不被 x/crypto 的读路径感知。看门狗在 SSH 客户端建立时
// 起表:ctx 取消立即关闭底层连接(管道读随即以错误返回,错误沿调用链
// 上抛,调用方的资源释放因此必然执行);远端静默(无任何完成的应答)
// 持续超过 idle 预算同样关闭。ssh.Client.Close 关闭 mux 与全部通道,
// 阻塞中的 channel 读被 eof() 解除——这是解除阻塞读的唯一可靠机制。
func (t *Transport) withSession(ctx context.Context, ep Endpoint, fn func(c *sftpClient) error) error {
	client, err := dialSSH(ep)
	if err != nil {
		return err
	}
	defer client.Close()
	w := startSessionWatchdog(ctx, func() { _ = client.Close() })
	defer w.done()
	c, err := openSubsystem(client)
	if err != nil {
		return w.settle(err)
	}
	// 子系统协商 + INIT 是第一批应答:喂一记活动信号,idle 窗口从会话
	// 正式就绪起重新起算(协商本身被第一个窗口覆盖)。
	w.kicked()
	c.watchdog = w
	return w.settle(fn(c))
}

// errSessionIdle 是 idle 预算触发的 sentinel(细节由 settle 携带)。
var errSessionIdle = errors.New("no completed sftp response within the session idle budget")

// sessionWatchdog 是一条 SFTP 会话的 IO 看门狗:ctx 取消或远端静默超过
// idle 预算时,关闭底层 SSH 连接以解除阻塞的管道读。每个完成的请求/
// 应答交换经 kicked 续命(idle 的证据面,见 DefaultSessionIdleTimeout)。
type sessionWatchdog struct {
	stop    chan struct{} // 会话结束信号(withSession 关闭,终结看门狗)
	kick    chan struct{} // 活动信号(容量 1;非阻塞投递,永不阻塞 IO 路径)
	fired   chan error    // 触发原因(容量 1;settle 读取)
	closeFn func()
}

func startSessionWatchdog(ctx context.Context, closeConn func()) *sessionWatchdog {
	w := &sessionWatchdog{
		stop:    make(chan struct{}),
		kick:    make(chan struct{}, 1),
		fired:   make(chan error, 1),
		closeFn: closeConn,
	}
	go func() {
		timer := time.NewTimer(sessionIdleTimeout)
		defer timer.Stop()
		for {
			select {
			case <-ctx.Done():
				w.trigger(ctx.Err())
				return
			case <-timer.C:
				w.trigger(errSessionIdle)
				return
			case <-w.kick:
				if !timer.Stop() {
					select {
					case <-timer.C:
					default:
					} // 排空已到点的旧到期信号
				}
				timer.Reset(sessionIdleTimeout)
			case <-w.stop:
				return
			}
		}
	}()
	return w
}

// trigger 关闭底层连接并记录触发原因(看门狗只触发一次;原因供 settle
// 归因——看门狗击杀必须按依赖类瞬态呈现,绝不冒充能力裁决)。
//
// 次序是本函数的正确性承载(naslo-opk5o):先记因,后击杀。修前是先
// closeFn 后投递——closeFn 解除被击杀管道读的阻塞,读路径可以立即抵达
// settle;触发 goroutine 若尚未执行 fired 投递,settle 的非阻塞 reason()
// 读到 nil,击杀产生的 EOF 被留在 init 路径折成 CAPABILITY_UNUPPORTED
// (满载下 TestHungRemoteCtxCancelMustUnblockSession 间歇红的交错)。
// 修后:投递与 closeFn 在触发 goroutine 上按程序序先后完成,而任何击杀
// 产生的错误都以 closeFn 的关连接为存在前提(黑洞远端上一字不应答,读
// 只能被击杀解除)——「击杀产生的错误」必然看见已入账的原因,误诊窗
// 结构性地不存在;真实不支持端点的错误不依赖击杀,reason()==nil,settle
// 原样放行(既有分类钉测不误伤)。
func (w *sessionWatchdog) trigger(reason error) {
	select {
	case w.fired <- reason:
	default:
	}
	w.closeFn()
}

// kicked 投递一记活动信号(非阻塞:pending 信号已足够让看门狗续命)。
func (w *sessionWatchdog) kicked() {
	select {
	case w.kick <- struct{}{}:
	default:
	}
}

// done 终结看门狗 goroutine(withSession 离开时调用,恰好一次)。
func (w *sessionWatchdog) done() { close(w.stop) }

// reason 非阻塞读取触发原因(nil = 看门狗未触发)。
func (w *sessionWatchdog) reason() error {
	select {
	case r := <-w.fired:
		return r
	default:
		return nil
	}
}

// settle 对会话结果做看门狗归因:fn 已证明成功的结果不动(尾部触发的
// 关闭不追造成错误);失败结果若由看门狗击杀引起,按依赖类 typed 重新
// 呈现并携带真实原因——被击杀的读以 io.EOF 冒出时,init 路径会把它
// 误译成「端点不说 sftp」的能力裁决,静默远端不是能力缺失,是依赖故障
// (瞬态,无能力裁决;下一轮重新观察,绝不盲重试)。
func (w *sessionWatchdog) settle(err error) error {
	if err == nil {
		return nil
	}
	reason := w.reason()
	if reason == nil {
		return err
	}
	return errs.E(errs.CodeDependencyBlocked,
		"sftp: session watchdog closed the connection: "+reason.Error()+
			"; last io error: "+err.Error())
}

// ---------------------------------------------------------------------------
// 身份(§8.2:身份重建使基线失效)
// ---------------------------------------------------------------------------

// Identity 读取端点的可验证身份:(钉扎指纹, scope 规范 realpath) 的
// 摘要。同一注册下稳定;注册改指(换宿主/换路径)即漂移,引擎按
// ENDPOINT_IDENTITY_DRIFT 拒绝旧基线。Incarnation 恒 1:本端点类无
// 有状态化身事实,漂移判定完全由 IdentityDigest 承担(已登记边界:
// SFTP v3 观察不到远端 inode,同路径远端重铺不被识别为身份重建——
// 基线安全由逐 item 版本重验承担)。
func (t *Transport) Identity(ctx context.Context, ep domainsync.EndpointSelector) (domainsync.EndpointIdentity, error) {
	if err := ctx.Err(); err != nil {
		return domainsync.EndpointIdentity{}, err
	}
	e, err := t.endpointFor(ep)
	if err != nil {
		return domainsync.EndpointIdentity{}, err
	}
	var out domainsync.EndpointIdentity
	err = t.withSession(ctx, e, func(c *sftpClient) error {
		scopePath, err := scopePath(e.Root, ep.Scope, "")
		if err != nil {
			return err
		}
		real, err := c.realpath(scopePath)
		if err != nil {
			return err
		}
		b, err := json.Marshal(map[string]string{
			"hostKey": canonicalFingerprint(e.HostKeyFingerprint),
			"root":    real,
		})
		if err != nil {
			return err
		}
		sum := sha256.Sum256(b)
		out = domainsync.EndpointIdentity{
			StorageUID:     ep.StorageUID,
			Incarnation:    1,
			IdentityDigest: "sftp1-" + hex.EncodeToString(sum[:]),
		}
		return nil
	})
	return out, err
}

// ---------------------------------------------------------------------------
// 能力探针(三态;非破坏性)
// ---------------------------------------------------------------------------

// ProbeCapabilities 经真实协议观察回答端点能力:
//
//   - 拨号/子系统/INIT 失败:按可确定性分类——banner 非法或子系统缺席
//     是「可达但端点类不支持」(ErrCapabilityUnsupported,能力裁决);
//     其余(超时、凭据、网络)是瞬态,返回无裁决错误;
//   - scope realpath + 枚举首页成功:Enumeration=真观察;
//   - FencedWrite = 围栏双扩展(fsync + posix-rename)真实协商在案。
//     注意这是两个写动词的并集门控:no-replace 发布技术上只需 fsync +
//     核心 RENAME,条件替换还需 posix-rename;域端口只有单一开关,
//     按并集门控(naslo-1hh 登记,拆词属端口演进不在本票);
//   - ContentIdentity 恒真(客户端逐文件摘要);
//   - ConditionalDeletion 随枚举成立(条件删除 = 客户端围栏 + 核心
//     RENAME 捕获进暂存名 + 暂存名重验 + 核心 SSH_FXP_REMOVE——全部
//     核心原语,无扩展门槛;凭据级拒绝在运行面 typed 呈现,不是类
//     缺席)。
//
// 探针非破坏性:只读观察,不写端点。
func (t *Transport) ProbeCapabilities(ctx context.Context, ep domainsync.EndpointSelector) (domainsync.EndpointCapabilities, error) {
	if err := ctx.Err(); err != nil {
		return domainsync.EndpointCapabilities{}, err
	}
	e, err := t.endpointFor(ep)
	if err != nil {
		return domainsync.EndpointCapabilities{}, err
	}
	var caps domainsync.EndpointCapabilities
	err = t.withSession(ctx, e, func(c *sftpClient) error {
		scopePath, err := scopePath(e.Root, ep.Scope, "")
		if err != nil {
			return err
		}
		real, err := c.realpath(scopePath)
		if err != nil {
			return err
		}
		// 枚举首页:opendir + 一次 readdir(EOF 或任意页都是完整观察;
		// 空目录同样证明枚举能力)。
		h, err := c.opendir(real)
		if err != nil {
			return err
		}
		_, err = c.readdir(h)
		_ = c.closeHandle(h)
		if err != nil && !errors.Is(err, io.EOF) {
			return err
		}
		caps = domainsync.EndpointCapabilities{
			Enumeration:         true,
			ContentIdentity:     true,
			FencedWrite:         c.extensions[extFsync] != "" && c.extensions[extPosixRename] != "",
			ConditionalDeletion: true,
		}
		return nil
	})
	return caps, err
}

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// Scan 完整枚举 scope 文件树(只列常规文件;符号链接不跟随、transport
// 暂存物不可见)。逐文件读取计算内容摘要——本端点类的枚举期判变代价
// (§8.2:内容摘要用于判变;mtime/size 只是提示)。预算超限、任何条目
// 读取失败、或服务端给出不可校验的路径名,答案都是 Complete=false
// (fail closed:不完整扫描是 BLOCKED,不是部分通过)。
func (t *Transport) Scan(ctx context.Context, ep domainsync.EndpointSelector) (domainsync.TreeScan, error) {
	if err := ctx.Err(); err != nil {
		return domainsync.TreeScan{}, err
	}
	e, err := t.endpointFor(ep)
	if err != nil {
		return domainsync.TreeScan{}, err
	}
	scanID := "scan-" + ids.NewUID("sftp-")
	var out domainsync.TreeScan
	out.ScanID = scanID
	err = t.withSession(ctx, e, func(c *sftpClient) error {
		root, err := scopePath(e.Root, ep.Scope, "")
		if err != nil {
			return err
		}
		real, err := c.realpath(root)
		if err != nil {
			return err
		}
		entries, complete, err := t.walkScope(ctx, c, real)
		if err != nil {
			return err
		}
		out.Entries = entries
		out.Complete = complete
		return nil
	})
	return out, err
}

// walkScope 深度优先枚举(确定性升序;每目录条目排序后入栈)。
//
// 资源预算(naslo-prt7)对远端(失控或恶意)树三轴封顶:①条目预算对
// 每个判定为端点内容的条目(目录、常规文件、可判定类型的非常规
// 文件)递减——只数常规文件时巨量空目录/病态深度可无界展开;②深度
// 上限;③child rel 总长上限(复用域 scope 4096 词形)。任一轴到点
// complete=false 如实呈现,绝不冒充完整枚举。
func (t *Transport) walkScope(ctx context.Context, c *sftpClient, root string) ([]domainsync.FileEntry, bool, error) {
	const (
		maxWalkDepth  = 64
		maxWalkRelLen = 4096
	)
	type frame struct {
		abs string // 远端绝对目录
		rel string // scope 相对目录("" = scope 根)
	}
	out := []domainsync.FileEntry{}
	complete := true
	budget := t.maxScanEntries
	frames := []frame{{abs: root, rel: ""}}

	pushDir := func(abs, rel string) error {
		h, err := c.opendir(abs)
		if err != nil {
			return err
		}
		defer c.closeHandle(h) //nolint:errcheck // 关闭失败的目录句柄不改变枚举事实
		var names []name
		for {
			page, err := c.readdir(h)
			if errors.Is(err, io.EOF) {
				break
			}
			if err != nil {
				return err
			}
			names = append(names, page...)
			// 单目录条目名驻留上限(naslo-685gm):页数无界,失控服务器可用
			// 单目录巨量条目把 names 撑到 OOM(整进程守护倒下,不只本扫
			// 描)。上限取扫描预算的 2 倍:预算内的合法扫描(含预算耗尽
			// 时「已证条目照常返回」的部分答案语义)不受影响,而单目录
			// 条目数一旦远超整个扫描预算,它在本预算内就不可能被完整消
			// 费——诚实记不完整并停止本目录驻留,不静默截断冒充完整枚举。
			if len(names) > 2*t.maxScanEntries {
				complete = false
				return nil
			}
		}
		sort.Slice(names, func(i, j int) bool { return names[i].Filename < names[j].Filename })
		for _, n := range names {
			switch n.Filename {
			case ".", "..":
				continue
			}
			// 暂存前缀:枚举面不可见 = 不是端点内容,连词表校验都不做
			//(naslo-b2fd)。裁决依据:tempPrefix 名空间是本产品在端点上
			// 的私有证据区,transport.go 的 tempPrefix 文档承诺「崩溃遗留
			// 的暂存物在枚举面不可见」——不可见即不判定、不校验。跳过对
			// 一切条目类型成立(本产品只以常规文件暂存,带前缀的目录/链接
			// 只能是外来占名):保留名空间整体不递归,绝不把外来暂存名下
			// 的内容提升为端点内容;这与 scopePath 对一切寻址动词拒绝暂存
			// 段(读写删永不寻址暂存区)互为对称的两个面。
			if strings.HasPrefix(n.Filename, tempPrefix) {
				continue
			}
			childRel := n.Filename
			if rel != "" {
				childRel = rel + "/" + n.Filename
			}
			// 深度/rel 总长轴:超轴的子树如实记不完整,不递归。
			depth := 1
			for _, r := range childRel {
				if r == '/' {
					depth++
				}
			}
			if depth > maxWalkDepth || len(childRel) > maxWalkRelLen {
				complete = false
				continue
			}
			// 服务端给的路径名不可信:不可校验的名字使扫描不完整
			//(绝不静默跳过——缺失证明不了范围)。
			if _, err := scopePath(root, "", childRel); err != nil {
				return errs.E(errs.CodeSchemaInvalid,
					"server offered a path name outside the endpoint vocabulary",
					"name", safeNameForLog(n.Filename))
			}
			switch {
			case n.Attrs.isSymlink():
				// 符号链接不跟随、不作为内容枚举(§5 IO-015 读路径纪律
				// 的同步面形状)。它们是完整枚举里有意识的不映射,不是
				// 缺失——但同样是「端点上真实占名的条目」,同样递减条目
				// 轴(naslo-685gm):symlink 风暴与目录/文件风暴同族,不
				// 递减的 continue 会让预算对它零约束。
				if budget <= 0 {
					complete = false
					return nil
				}
				budget--
				continue
			case n.Attrs.isDir():
				// 条目轴对目录同样递减(naslo-prt7):空目录风暴必须在
				// 预算内终止。
				if budget <= 0 {
					complete = false
					return nil
				}
				budget--
				frames = append(frames, frame{abs: abs + "/" + n.Filename, rel: childRel})
			case n.Attrs.isRegular():
				if budget <= 0 {
					complete = false
					return nil
				}
				budget--
				digest, size, err := hashFileByPath(ctx, c, abs+"/"+n.Filename)
				if err != nil {
					if errors.Is(err, errSFTPNoSuchFile) {
						// 扫描窗内被删除:枚举无法证明该条目状态——不完整。
						complete = false
						continue
					}
					return err
				}
				out = append(out, domainsync.FileEntry{
					Rel:     childRel,
					Size:    size,
					Version: versionToken(digest),
					Digest:  digest,
				})
			default:
				// 非常规文件(设备/套接字/fifo):不是同步内容;类型不可
				// 判定(attrs 缺 perms)时按不完整处置。
				if !n.Attrs.HasPerms {
					complete = false
				}
				if budget <= 0 {
					complete = false
					return nil
				}
				budget--
			}
		}
		return nil
	}

	for len(frames) > 0 {
		if err := ctx.Err(); err != nil {
			return nil, false, err
		}
		f := frames[len(frames)-1]
		frames = frames[:len(frames)-1]
		if err := pushDir(f.abs, f.rel); err != nil {
			return nil, false, err
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return out, complete, nil
}

// maxZeroDataChunks 是同一偏移上连续 0 字节 DATA 的容忍界(naslo-tr3so①):
// v3 读取面以 EOF STATUS(或错误)终止,0 字节 DATA 不是终止信号;真发
// 0 字节 DATA 的服务器类允许在 EOF 前零星出现(每次非空 DATA 重置计数),
// 但永不前进的病态服务器必须被拒绝而不是无界续读。
const maxZeroDataChunks = 4

// zeroDataUnstableErr 构造 0 字节 DATA 永不终止的 typed 拒绝:摘要证明不
// 了完整,绝不冒充(SOURCE_UNSTABLE 词族——§8.2「transport 无法证明稳定
// 时报错」的读取面形状)。
func zeroDataUnstableErr() error {
	return fmt.Errorf("%w: server answered zero-length DATA without an EOF status; the digest cannot be proven complete",
		domainsync.ErrSourceUnstable)
}

// hashFileByPath 打开并读取整个文件,返回内容摘要与字节数。读取受每文件
// 字节预算(maxFileReadBytes,naslo-08ceh①)封顶:枚举期摘要、Verify 复检
// 与写/删围栏共用本原语——超限服务器类(声明尺寸撒谎或纯粹巨大)在预算
// 处 typed SOURCE_UNSTABLE,摘要证明不了完整,绝不冒充枚举/围栏事实。
func hashFileByPath(ctx context.Context, c *sftpClient, p string) (string, int64, error) {
	h, err := c.open(p, pflagsRead)
	if err != nil {
		return "", 0, err
	}
	defer c.closeHandle(h) //nolint:errcheck // 读路径的句柄关闭失败不影响已读事实
	hasher := sha256.New()
	var off uint64
	var count int64
	zeros := 0
	for {
		if err := ctx.Err(); err != nil {
			return "", 0, err
		}
		chunk, err := c.readAt(h, off)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			return "", 0, err
		}
		if len(chunk) == 0 {
			// 0 字节 DATA 不是 EOF(naslo-tr3so①):把它当 EOF 会把「短
			// DATA 服务器类」静默截断成自洽的部分摘要(size=count 自洽,
			// 污染枚举事实)。以 EOF STATUS 或错误为唯一终止;同一偏移的
			// 连续 0 字节 DATA 超界 = 读取面永不前进,typed SOURCE_UNSTABLE。
			zeros++
			if zeros > maxZeroDataChunks {
				return "", 0, zeroDataUnstableErr()
			}
			continue
		}
		zeros = 0
		if count+int64(len(chunk)) > maxFileReadBytes {
			// 读前预算(naslo-08ceh①):实际字节到点即 typed 拒绝——服务
			// 端尺寸声明不参与预算(它是读后核对的事实,不是读前证据),
			// 「报小尺寸、流式输出无限数据」的服务器类在这里被确定性截停。
			return "", 0, fmt.Errorf("%w: file streams past the per-file read budget (%d bytes); the digest cannot be proven complete",
				domainsync.ErrSourceUnstable, maxFileReadBytes)
		}
		hasher.Write(chunk)
		count += int64(len(chunk))
		off += uint64(len(chunk))
	}
	return hex.EncodeToString(hasher.Sum(nil)), count, nil
}

func versionToken(digestHex string) string { return "sha256:" + digestHex }

// digestOfToken 从版本 token 取回摘要("");非法 token 返回 ""(围栏
// 比对按不等处理,绝不猜)。
func digestOfToken(token string) string {
	if s, ok := strings.CutPrefix(token, "sha256:"); ok {
		return s
	}
	return ""
}

// ---------------------------------------------------------------------------
// 读
// ---------------------------------------------------------------------------

// regularFileFence 是寻址面(Read/Verify/DeleteConditional)的「链接不映射」
// 围栏(naslo-twpdy)。修前围栏走 v3 STAT——解引用语义,与枚举面(Scan 用
// readdir 自带 attrs 的 lstat 语义、符号链接有意识不映射)不一致:远端在
// Scan 之后、寻址之前把文件换成指向 scope 外的符号链接时,STAT 交出链接
// 目标的 regular 类型,类型围栏通过,OPEN(解引用)把 scope 外内容读穿
// 界面(TOCTOU 越界面)。围栏形状:
//
//  1. LSTAT(不解引用)的类型必须 regular——链接本体按非常规内容 typed
//     拒绝,与 Scan 的「链接不映射」同词汇;
//  2. READLINK 成功(非空目标)即独立 symlink 证据,typed 拒绝——防
//     「LSTAT 与 STAT 同实现」的服务器失真类;失败(任何 STATUS,含
//     OP_UNSUPPORTED)= 不是链接,按 LSTAT 事实结算。
//
// 两腿都过才放行后续的 open/read。缺席不由本函数裁决:errSFTPNoSuchFile
// sentinel 原样上抛,调用面按各自 typed 缺席词映射(ErrSourceAbsent /
// ErrDestinationMissing)。围栏与后续 open 之间仍是 TOCTOU 族窗口(与本
// transport 已登记的围栏→动作窗同族,SFTP v3 无 compare-and-swap 原语,
// 已知边界;本围栏收窄的是「换靶即读穿」的全开窗)。
func (c *sftpClient) regularFileFence(p, rel string) (attrs, error) {
	st, err := c.lstat(p)
	if err != nil {
		return attrs{}, err
	}
	if !st.isRegular() {
		return attrs{}, errs.E(errs.CodeNotFound,
			"sftp: source path is not a regular file; symbolic links are never mapped content",
			"rel", rel)
	}
	if target, rerr := c.readlink(p); rerr == nil && target != "" {
		return attrs{}, errs.E(errs.CodeNotFound,
			"sftp: path answers READLINK; symbolic links are never mapped content",
			"rel", rel)
	}
	return st, nil
}

// Read 打开源文件的稳定读窗口:全量落盘到本地暂存文件(摘要随读计算),
// 窗口的 Version/Digest 就是这份字节的真实身份。窗口实现 io.Closer
// (NX-0471 放弃协议):消费、放弃、EOF 自关闭都确定性删除暂存文件。
func (t *Transport) Read(ctx context.Context, ep domainsync.EndpointSelector, rel string) (domainsync.SourceContent, error) {
	if err := ctx.Err(); err != nil {
		return domainsync.SourceContent{}, err
	}
	e, err := t.endpointFor(ep)
	if err != nil {
		return domainsync.SourceContent{}, err
	}
	// scratch 门先于拨号(naslo-ty9o):未接线装配的 Read 零网络动作即
	// typed 拒绝——读窗必须有数据面落点,/tmp 回落是被修掉的泄漏。
	if t.scratchDir == "" {
		return domainsync.SourceContent{}, errs.E(errs.CodeDependencyBlocked,
			"sftp: read windows are refused: this assembly wires no local scratch root (SCRATCH_NOT_WIRED)",
			"reason", ReasonScratchNotWired)
	}
	var out domainsync.SourceContent
	err = t.withSession(ctx, e, func(c *sftpClient) error {
		out, err = t.readStagedWindow(c, e.Root, ep.Scope, rel)
		return err
	})
	return out, err
}

// readStagedWindow 在一条已建立的会话上跑 Read 的稳定读窗状态机
// (deleteFenced/writeConditionalFenced 同款拆分缝,naslo-ty9o):会话
// 拨号留在 Read,状态机单独成面,供 wire 层脚本服务器在不拨号的客户端
// 上驱动真实窗口创建(崩溃遗留钉测读它的落点)。
func (t *Transport) readStagedWindow(c *sftpClient, root, scope, rel string) (domainsync.SourceContent, error) {
	p, err := scopePath(root, scope, rel)
	if err != nil {
		return domainsync.SourceContent{}, err
	}
	// 链接不映射围栏(naslo-twpdy):LSTAT 类型必须 regular + READLINK
	// 不成功,替换修前的 STAT(解引用)围栏——换靶 symlink 绝不读穿。
	st, err := c.regularFileFence(p, rel)
	if err != nil {
		if errors.Is(err, errSFTPNoSuchFile) {
			// typed 缺席划界(2026-10-07 审查 P2-1):删除传播的源
			// 缺席探针只认这个词,其余读错误不是缺席证据。
			return domainsync.SourceContent{}, domainsync.ErrSourceAbsent
		}
		return domainsync.SourceContent{}, err
	}
	// 读前预算(naslo-08ceh①):声明的尺寸超过每文件预算时在开流之前
	// typed 拒绝——零 scratch、零数据面请求。诚实的大文件不进入无界落盘
	// (对照 rebaseline.go maxRebaselineReadBytes 同量级纪律:超出该量级
	// 的对象本来就不在被接纳的 item 形态内)。
	if st.HasSize && st.Size > uint64(maxFileReadBytes) {
		return domainsync.SourceContent{}, fmt.Errorf("%w: declared size %d exceeds the per-file read budget (%d bytes); refusing to stage an unbounded window",
			domainsync.ErrSourceUnstable, st.Size, maxFileReadBytes)
	}
	// 单趟读取:字节同时落盘与进摘要——交出的窗口与 Version/Digest
	// 必然是同一份字节(两段读会留「读期间被改写」的不可证窗口)。窗口
	// 落装配注入的 scratch 根(naslo-ty9o),前缀即 boot 清点的回收面。
	tmp, err := os.CreateTemp(t.scratchDir, windowPrefix)
	if err != nil {
		return domainsync.SourceContent{}, err
	}
	w := &stagedWindow{file: tmp}
	h, err := c.open(p, pflagsRead)
	if err != nil {
		w.Close()
		return domainsync.SourceContent{}, err
	}
	hasher := sha256.New()
	var off uint64
	var count int64
	zeros := 0
	for {
		chunk, err := c.readAt(h, off)
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			c.closeHandle(h) //nolint:errcheck
			w.Close()
			return domainsync.SourceContent{}, err
		}
		if len(chunk) == 0 {
			// 0 字节 DATA 不是 EOF(naslo-tr3so①,与 hashFileByPath 同一
			// 终止纪律):以 EOF STATUS 或错误为唯一终止,连续 0 字节 DATA
			// 超界 = 读取面永不前进,typed SOURCE_UNSTABLE。
			zeros++
			if zeros > maxZeroDataChunks {
				c.closeHandle(h) //nolint:errcheck
				w.Close()
				return domainsync.SourceContent{}, zeroDataUnstableErr()
			}
			continue
		}
		zeros = 0
		if count+int64(len(chunk)) > maxFileReadBytes {
			// 读前预算落在每个分页上(naslo-08ceh①):声明尺寸只是读后
			// 核对的事实,不是读前证据——恶意/失控服务器「报小尺寸、流式
			// 输出无限数据」时,实际字节在预算处确定性截停,scratch 不再
			// 被无界灌满。清理照走既有错误路径(w.Close 删除暂存,零残留)。
			c.closeHandle(h) //nolint:errcheck
			w.Close()
			return domainsync.SourceContent{}, fmt.Errorf("%w: source streamed past the per-file read budget (%d bytes) without an EOF; the declared size cannot be trusted",
				domainsync.ErrSourceUnstable, maxFileReadBytes)
		}
		if _, err := tmp.Write(chunk); err != nil {
			c.closeHandle(h) //nolint:errcheck
			w.Close()
			return domainsync.SourceContent{}, err
		}
		hasher.Write(chunk)
		count += int64(len(chunk))
		off += uint64(len(chunk))
	}
	c.closeHandle(h) //nolint:errcheck // 读路径的句柄关闭失败不影响已读事实
	if st.HasSize && st.Size != uint64(count) {
		// stat 与读窗字节不一致:源在读取期间移动,无法证明稳定窗口
		//(§8.2:transport 无法证明稳定时报错)。
		w.Close()
		return domainsync.SourceContent{}, fmt.Errorf("%w: size changed during read", domainsync.ErrSourceUnstable)
	}
	if _, err := tmp.Seek(0, io.SeekStart); err != nil {
		w.Close()
		return domainsync.SourceContent{}, err
	}
	digest := hex.EncodeToString(hasher.Sum(nil))
	return domainsync.SourceContent{
		Version: versionToken(digest),
		Digest:  digest,
		Size:    count,
		Content: w,
	}, nil
}

// stagedWindow 是本地暂文件的读窗:Close 幂等删除;EOF 自关闭与 abandon
// 协议可组合(NX-0471:窗口必须能被确定性释放,finalizer 不参与)。
type stagedWindow struct {
	file   *os.File
	closed bool
	mu     sync.Mutex
}

func (w *stagedWindow) Read(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, io.EOF
	}
	n, err := w.file.Read(p)
	if errors.Is(err, io.EOF) {
		w.closeLocked()
	}
	return n, err
}

func (w *stagedWindow) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closeLocked()
}

func (w *stagedWindow) closeLocked() error {
	if w.closed {
		return nil
	}
	w.closed = true
	err := w.file.Close()
	if rmErr := os.Remove(w.file.Name()); rmErr != nil && !os.IsNotExist(rmErr) && err == nil {
		err = rmErr
	}
	return err
}

// Probe 以轻量存在性观察回答源端 rel 是否仍是可映射的常规文件(naslo-
// 08ceh②):LSTAT + READLINK 围栏(regularFileFence)零数据流、零字节
// 传输——存在性提问绝不开读窗(修前该提问走 Read:整个源文件先全量下载
// 进 scratch 窗口再确定性放弃)。三态:nil = 在场;ErrSourceAbsent = 可证
// 缺席(路径与父目录缺席);其余错误 = 无法证明(链接/非常规对象/不可达
// ——绝不是缺席证据,消费面按 §8.2 末行处置)。
func (t *Transport) Probe(ctx context.Context, ep domainsync.EndpointSelector, rel string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e, err := t.endpointFor(ep)
	if err != nil {
		return err
	}
	return t.withSession(ctx, e, func(c *sftpClient) error {
		return t.probeFenced(c, e.Root, ep.Scope, rel)
	})
}

// probeFenced 在一条已建立的会话上跑 Probe 的围栏观察(与 readStagedWindow
// /verifyFenced/deleteFenced 同款的会话面/状态机面拆分,供 wire 层脚本服
// 务器在不拨号的客户端上钉测请求形状)。
func (t *Transport) probeFenced(c *sftpClient, root, scope, rel string) error {
	p, err := scopePath(root, scope, rel)
	if err != nil {
		return err
	}
	if _, err := c.regularFileFence(p, rel); err != nil {
		if errors.Is(err, errSFTPNoSuchFile) {
			return domainsync.ErrSourceAbsent
		}
		return err
	}
	return nil
}

// ---------------------------------------------------------------------------
// 写(围栏纪律;写后必观察)
// ---------------------------------------------------------------------------

// ensureParent 逐段补齐父目录(mkdir + exists 幂等观察)。
func ensureParent(c *sftpClient, root, scope, rel string) error {
	dir := path.Dir(rel)
	if dir == "." || dir == "" {
		return nil
	}
	segments := strings.Split(dir, "/")
	current := ""
	for _, seg := range segments {
		if current == "" {
			current = seg
		} else {
			current = current + "/" + seg
		}
		p, err := scopePath(root, scope, current)
		if err != nil {
			return err
		}
		err = c.mkdir(p)
		if err == nil {
			continue
		}
		// mkdir 失败:写后必观察——目录已在(并发创建)则继续;否则失败上抛。
		ok, _, werr := c.exists(p)
		if werr != nil {
			return werr
		}
		if !ok {
			return err
		}
	}
	return nil
}

// stageToTemp 把源窗口写进远端同目录暂存文件(摘要随写计算),fsync
// 后关闭。返回(远端暂存路径, 摘要 hex, 字节数)。
func stageToTemp(ctx context.Context, c *sftpClient, dir string, src domainsync.SourceContent) (string, string, int64, error) {
	tmp := dir + "/" + tempPrefix + ids.NewUID("stg-")
	h, err := c.open(tmp, pflagsWrite|pflagsCreat|pflagsExcl)
	if err != nil {
		return "", "", 0, err
	}
	cleanup := func(errArg error) (string, string, int64, error) {
		_ = c.closeHandle(h)
		_ = c.remove(tmp) // best-effort:暂存物在崩溃面已是可接受遗留
		return "", "", 0, errArg
	}
	hasher := sha256.New()
	var off uint64
	var count int64
	buf := make([]byte, writeChunk)
	for {
		if err := ctx.Err(); err != nil {
			return cleanup(err)
		}
		n, rerr := src.Content.Read(buf)
		if n > 0 {
			hasher.Write(buf[:n])
			if err := c.writeAt(h, off, buf[:n]); err != nil {
				return cleanup(err)
			}
			off += uint64(n)
			count += int64(n)
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return cleanup(rerr)
		}
	}
	if err := c.fsync(h); err != nil {
		return cleanup(err)
	}
	if err := c.closeHandle(h); err != nil {
		_ = c.remove(tmp)
		return "", "", 0, err
	}
	digest := hex.EncodeToString(hasher.Sum(nil))
	return tmp, digest, count, nil
}

// WriteNoReplace 创建 rel:暂存 → 围栏(目的不存在)→ 经典
// SSH_FXP_RENAME(type 18)发布 → 发布后 re-stat 观察。no-replace 由
// 发布原语本身背书:目的地在围栏之后被并发创建时,服务端对 RENAME
// 确定性失败(OpenSSH 对常规文件的 race-free link-based rename,EEXIST
// → SSH_FX_FAILURE;真机竖切钉死,TestVerticalSFTPRenameSemantics),
// 拒绝经写后观察分类为 ErrDestinationOccupied,绝不替换(§8.2:不自动
// 覆盖)——stat 围栏退化为快速分类路径,不再是唯一护栏(修前该窗是
// check-then-act:围栏后并发创建者被 posix-rename 静默覆盖,红测在案)。
// 诚实边界(naslo-1hh):RENAME 的 no-overwrite 语义按 OpenSSH PROTOCOL
// 属实现自选,本 transport 的钉扎类是 OpenSSH;把 RENAME 实现成
// rename(2) 覆盖语义的服务端类不受 wire 原语背书,围栏+发布后观察仍
// 三态处置,但「绝不替换」在该类上未被钉死——引入该类端点前必须先补
// 该类的实机钉测。posix-rename(覆盖语义)只归 WriteConditionalReplace。
func (t *Transport) WriteNoReplace(ctx context.Context, ep domainsync.EndpointSelector, rel string, src domainsync.SourceContent) (domainsync.DestWriteResult, error) {
	if err := ctx.Err(); err != nil {
		return domainsync.DestWriteResult{}, err
	}
	e, err := t.endpointFor(ep)
	if err != nil {
		return domainsync.DestWriteResult{}, err
	}
	var out domainsync.DestWriteResult
	err = t.withSession(ctx, e, func(c *sftpClient) error {
		p, err := scopePath(e.Root, ep.Scope, rel)
		if err != nil {
			return err
		}
		if err := ensureParent(c, e.Root, ep.Scope, rel); err != nil {
			return err
		}
		tmp, digest, count, err := stageToTemp(ctx, c, path.Dir(p), src)
		if err != nil {
			return err
		}
		// 围栏:发布前重验目的地不存在(stat-absent fence)。真正的
		// no-replace 主张由 RENAME 原语在发布点原子作出;围栏只给常见
		// 占用面一个不带暂存转储的快速分类。
		exists, _, err := c.exists(p)
		if err != nil {
			// 围栏读瞬态失败与占用同姿回收暂存(naslo-2es20):已上传的全
			// 尺寸暂存副本不留给远端盘——「崩溃遗留」才是登记可接受的窗,
			// 常规错误路径不在此列。
			_ = c.remove(tmp)
			return err
		}
		if exists {
			_ = c.remove(tmp)
			return domainsync.ErrDestinationOccupied
		}
		// naslo-1hh 竖切缝:围栏之后、发布之前——这正是并发创建者插入
		// 的时序点(生产恒 nil)。
		if t.raceHook != nil {
			t.raceHook()
		}
		if err := c.rename(tmp, p); err != nil {
			// RENAME 失败:写后必观察分类——目标在场(并发创建赢了
			// 竞态)是 ErrDestinationOccupied;观察不到目标则失败另有
			// 原因,按主错误原样上抛(绝不猜)。
			_ = c.remove(tmp)
			if pexists, _, eerr := c.exists(p); eerr == nil && pexists {
				return domainsync.ErrDestinationOccupied
			}
			return err
		}
		// 写后必观察:发布对象必须以 staged 字节的尺寸在场。
		return observePublished(c, p, count, digest, &out)
	})
	return out, err
}

// WriteConditionalReplace 仅在目的端内容仍显示 expectedVersion 时替换:
// 暂存 → 围栏(重读目的端全量摘要,与期望 token 逐一比对)→
// posix-rename 原子发布(有意覆盖;posix-rename 只归本动词)→ 发布后
// re-stat 观察。版本漂移是 ErrDestinationChanged,写绝不盲覆盖。
//
// 诚实边界:围栏是 check-then-act——重读摘要与发布之间目的端被并发
// 改写时,发布仍会替换那个更晚的对象(UPDATE 覆盖更晚对象;引擎侧
// ErrDestinationChanged → settleRacedItem 的冲突处置接不到这个交错,
// 它只发生在围栏通过之后)。SFTP v3 无 compare-and-swap 原语,该窗在
// 本端点类上不可关闭,已登记;发布后观察核对的是本次写入字节自身的
// 在场与尺寸,无法追溯这次漂移。
//
// 捕获改名收窄的评估结论(naslo-y02y;删除侧 naslo-yl43 技术的写侧
// 适用性):不移植。删除侧收窄成立的结构性原因是破坏性动作(remove)
// 可以改指到只有本产品寻址的私有暂存名——公开路径在捕获后的占用者
// 天然存活,残余窗被锁进私有名空间。写侧的发布动作(posix-rename
// tmp→p)必须寻址公开路径本身,捕获协议(fence → rename p→cap →
// 重验 cap → 发布 tmp→p → remove cap)的残余窗 [捕获→发布] 仍全开在
// 公开路径上——任何并发写者都能落进去被发布覆盖,窗宽不小于修前
// (重验 cap 是发布前新增的一整趟读),三个结构性代价还都是净新增:
//  1. 发布原语不变,收窄只护住 [fence→捕获] 子窗,总窗反而加宽;
//  2. 捕获使公开路径出现真实缺席窗 [捕获→发布]:posix-rename 原本
//     是原子换入、路径上恒有对象,捕获协议却让并发读者(对端
//     Scan/Verify)观察到缺席——可观察性倒退;
//  3. 删除侧没有的结算面:拒绝路径的放回被更新占用挡住 → 捕获物
//     滞留(同删除侧),发布成功后 remove(cap) 失败 → 旧对象滞留
//     暂存名空间——写侧此前零暂存遗留的结算形状被打破。
//
// 结论:本窗维持「本端点类不可关闭」的原登记,登记理由由「评估前
// 未评估」升级为「评估后不可收窄」(naslo-y02y;钉测
// TestWriteConditionalReplacePublishWindowIsTheRegisteredResidual 把
// 残余窗的形状钉成证据,未来改动这些语义必须是显式裁决)。
// 状态机面拆分(与删除侧 deleteFenced 同款,naslo-y02y 钉测缝):会话
// 拨号留在本方法,围栏状态机进 writeConditionalFenced 供 wire 层脚本服
// 务器注入确定性交错。
func (t *Transport) WriteConditionalReplace(ctx context.Context, ep domainsync.EndpointSelector, rel, expectedVersion string, src domainsync.SourceContent) (domainsync.DestWriteResult, error) {
	if err := ctx.Err(); err != nil {
		return domainsync.DestWriteResult{}, err
	}
	e, err := t.endpointFor(ep)
	if err != nil {
		return domainsync.DestWriteResult{}, err
	}
	var out domainsync.DestWriteResult
	err = t.withSession(ctx, e, func(c *sftpClient) error {
		return t.writeConditionalFenced(ctx, c, e.Root, ep.Scope, rel, expectedVersion, src, &out)
	})
	return out, err
}

// writeConditionalFenced 在一条已建立的会话上执行条件替换的围栏状态机
// (结构见 WriteConditionalReplace 的契约注释;out 只在发布成功后携带
// 本次写入字节的身份)。
func (t *Transport) writeConditionalFenced(ctx context.Context, c *sftpClient, root, scope, rel, expectedVersion string, src domainsync.SourceContent, out *domainsync.DestWriteResult) error {
	p, err := scopePath(root, scope, rel)
	if err != nil {
		return err
	}
	if err := ensureParent(c, root, scope, rel); err != nil {
		return err
	}
	tmp, digest, count, err := stageToTemp(ctx, c, path.Dir(p), src)
	if err != nil {
		return err
	}
	// 围栏:目的端当前内容摘要必须仍等于期望 token。本端点类的版本
	// 是内容摘要,fence = 重读对侧 + 逐字节摘要(§8.2:「写前重验
	// 对侧」;mtime/size 提示不作数)。
	current, _, err := hashFileByPath(ctx, c, p)
	if err != nil {
		// 围栏读失败一律回收暂存(naslo-2es20):NO_SUCH_FILE 腿既有回收,
		// 瞬态读故障(看门狗击杀/网络中断/权限)同姿——否则远端盘被不可
		// 见的 .naslo-sync-tmp-* 全尺寸副本无界侵蚀。
		_ = c.remove(tmp)
		if errors.Is(err, errSFTPNoSuchFile) {
			return domainsync.ErrDestinationChanged
		}
		return err
	}
	if want := digestOfToken(expectedVersion); want == "" || want != current {
		_ = c.remove(tmp)
		return domainsync.ErrDestinationChanged
	}
	if err := c.posixRename(tmp, p); err != nil {
		_ = c.remove(tmp)
		return err
	}
	return observePublished(c, p, count, digest, out)
}

// observePublished 是发布后的观察:对象必须在场且尺寸与写入事实一致;
// 观察不符是 OBSERVATION_STALE(结果不明,绝不冒充成功)。
func observePublished(c *sftpClient, p string, count int64, digest string, out *domainsync.DestWriteResult) error {
	exists, st, err := c.exists(p)
	if err != nil {
		return err
	}
	if !exists {
		return errs.E(errs.CodeObservationStale, "sftp: published object is absent at re-read", "path", p)
	}
	if st.HasSize && st.Size != uint64(count) {
		return errs.E(errs.CodeObservationStale,
			fmt.Sprintf("sftp: published size %d does not match written %d", st.Size, count))
	}
	out.Version = versionToken(digest)
	out.Digest = digest
	return nil
}

// ---------------------------------------------------------------------------
// 验证与条件删除
// ---------------------------------------------------------------------------

// Verify 为 VERIFYING 阶段重读目的端文件:重读全量内容摘要(写后必
// 观察的复检面)。缺失是 ErrDestinationMissing。
func (t *Transport) Verify(ctx context.Context, ep domainsync.EndpointSelector, rel string) (domainsync.ObservedFile, error) {
	if err := ctx.Err(); err != nil {
		return domainsync.ObservedFile{}, err
	}
	e, err := t.endpointFor(ep)
	if err != nil {
		return domainsync.ObservedFile{}, err
	}
	var out domainsync.ObservedFile
	err = t.withSession(ctx, e, func(c *sftpClient) error {
		out, err = t.verifyFenced(ctx, c, e.Root, ep.Scope, rel)
		return err
	})
	return out, err
}

// verifyFenced 在一条已建立的会话上跑 Verify 的围栏状态机(与
// deleteFenced/readStagedWindow 同款的会话面/状态机面拆分,naslo-twpdy:
// 链接不映射围栏经 wire 层脚本服务器钉测)。缺失映射 ErrDestinationMissing;
// 换靶 symlink 在围栏处 typed 拒绝——绝不把解引用的 scope 外内容摘要
// 冒充目的端观察。
func (t *Transport) verifyFenced(ctx context.Context, c *sftpClient, root, scope, rel string) (domainsync.ObservedFile, error) {
	p, err := scopePath(root, scope, rel)
	if err != nil {
		return domainsync.ObservedFile{}, err
	}
	st, err := c.regularFileFence(p, rel)
	if err != nil {
		if errors.Is(err, errSFTPNoSuchFile) {
			return domainsync.ObservedFile{}, domainsync.ErrDestinationMissing
		}
		return domainsync.ObservedFile{}, err
	}
	digest, count, err := hashFileByPath(ctx, c, p)
	if err != nil {
		if errors.Is(err, errSFTPNoSuchFile) {
			return domainsync.ObservedFile{}, domainsync.ErrDestinationMissing
		}
		return domainsync.ObservedFile{}, err
	}
	if st.HasSize && st.Size != uint64(count) {
		return domainsync.ObservedFile{}, errs.E(errs.CodeObservationStale, "sftp: size changed during verify", "rel", rel)
	}
	return domainsync.ObservedFile{Version: versionToken(digest), Digest: digest, Size: count}, nil
}

// DeleteConditional 仅在目的端内容仍显示 expectedVersion 时删除 rel
// (与条件替换同一围栏纪律)。漂移是 ErrDestinationChanged;对象已消失
// 是 ErrDestinationMissing(引擎按冻结事实漂移处置,绝不是成功删除)。
// 删除后的缺席复核归引擎(applyDeleteItem 的写后必观察面)。
//
// 围栏→动作窗的结构性收窄(naslo-yl43):修前本动词是 fence(重读摘要)
// → remove(公开路径)的 check-then-act——重验与 remove 之间目的端被并发
// 置换/新增时,remove 删掉的是并发新内容(§8.2「一侧删除,另一侧已修改
// → 删除/修改冲突,保留修改内容」被撕破;写侧同族窗已在
// WriteConditionalReplace 登记为不可关闭)。SFTP v3 没有 handle 相对
// remove,但本动词不必接受同窗:先用经典 SSH_FXP_RENAME(核心原语;目标
// 是带新鲜 UID 的暂存名,必不存在)把目的端对象原子捕获进本 transport
// 的私有暂存名空间,再在暂存名上重验摘要,最后 remove 暂存名。决定性
// 验证与删除动作因此背靠背发生在只有本产品寻址的名空间上;并发写者只能
// 落在公开路径——捕获物重验不符即删除被拒并经 no-replace RENAME 原子
// 放回,删除后落地的新内容则天然存活。代价:授权删除经两次全量读
// (路径面围栏 + 捕获面重验)——正确性优先的诚实成本,与写面暂存同族。
//
// 诚实边界(删除侧同族窗的登记):
//   - 重验(暂存名)→ remove(暂存名)之间,只有能写进 tempPrefix 私有
//     名空间的对手才能插入交错。该名空间是本产品在端点上的私有证据区
//     (见 tempPrefix 注释),对合法同步写者关闭;该剩余窗与 §8.2「不承诺
//     锁住任意外部写」一致,在此登记为删除侧不可关闭的残余。
//   - 放回依赖经典 RENAME 的 no-replace 语义——OpenSSH 钉扎类的实机
//     钉测事实(TestVerticalSFTPRenameSemantics;与 WriteNoReplace 共用
//     同一登记,其他服务端类引入前必须先补实机钉测)。放回被更新的占用
//     挡住时,捕获物滞留暂存名空间(未删除、枚举面不可见),删除仍按
//     ErrDestinationChanged 拒绝并携带滞留说明;放回失败且公开路径状态
//     不可证时按 OBSERVATION_STALE 结算(结果不明,绝不冒充成功或拒绝)。
//   - 捕获后本进程崩溃会遗留一个暂存名对象——已登记的暂存遗留语义
//     (枚举面不可见;新鲜 UID 不与后续暂存碰撞)。
func (t *Transport) DeleteConditional(ctx context.Context, ep domainsync.EndpointSelector, rel, expectedVersion string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	e, err := t.endpointFor(ep)
	if err != nil {
		return err
	}
	return t.withSession(ctx, e, func(c *sftpClient) error {
		return t.deleteFenced(ctx, c, e.Root, ep.Scope, rel, expectedVersion)
	})
}

// deleteFenced 在一条已建立的会话上执行条件删除的围栏状态机(会话面
// 与状态机面拆分,供 wire 层钉测注入确定性交错;收窄结构见
// DeleteConditional 的登记)。
func (t *Transport) deleteFenced(ctx context.Context, c *sftpClient, root, scope, rel, expectedVersion string) error {
	p, err := scopePath(root, scope, rel)
	if err != nil {
		return err
	}
	// 链接不映射围栏(naslo-twpdy):换靶 symlink 不是被授权删除的对象
	// ——typed 拒绝,零捕获零删除(缺席仍按 typed 缺席词映射)。删除的
	// 决定面在捕获后的私有名空间重验,但路径面先拒绝非映射内容。
	if _, err := c.regularFileFence(p, rel); err != nil {
		if errors.Is(err, errSFTPNoSuchFile) {
			return domainsync.ErrDestinationMissing
		}
		return err
	}
	// 路径面围栏:常见漂移/缺席在这里不带任何路径扰动地拒绝(快速面,
	// 与收窄前的语义逐字相同)。
	current, _, err := hashFileByPath(ctx, c, p)
	if err != nil {
		if errors.Is(err, errSFTPNoSuchFile) {
			return domainsync.ErrDestinationMissing
		}
		return err
	}
	if want := digestOfToken(expectedVersion); want == "" || want != current {
		return domainsync.ErrDestinationChanged
	}
	// naslo-yl43 竖切缝:围栏之后、捕获之前——并发改写者的确定性时序点
	// (生产恒 nil;与写面的缝同族)。
	if t.raceHook != nil {
		t.raceHook()
	}
	// 捕获:公开路径对象原子改入私有暂存名空间。目标是带新鲜 UID 的
	// 暂存名(必不存在),经典 RENAME 在此不存在覆盖面。
	staging := path.Dir(p) + "/" + tempPrefix + ids.NewUID("del-")
	if err := c.rename(p, staging); err != nil {
		// 围栏后对象消失:typed 缺席交引擎按冻结事实漂移处置;对象仍在
		// 场则失败另有原因,按主错误原样上抛(绝不猜)。
		if stillThere, _, werr := c.exists(p); werr == nil && !stillThere {
			return domainsync.ErrDestinationMissing
		}
		return err
	}
	// 捕获面重验:删除的决定性条件在暂存名上重证。并发置换若赢了
	// 「围栏→捕获」窗,被捕获的正是置换者,在这里暴露并触发拒绝+放回。
	captured, _, err := hashFileByPath(ctx, c, staging)
	if err != nil {
		return t.restoreCaptured(c, p, staging, err)
	}
	if captured != current {
		return t.restoreCaptured(c, p, staging, domainsync.ErrDestinationChanged)
	}
	// 动作:重验与删除背靠背发生在私有名空间上;此刻之后落在公开路径
	// 的新内容与本动作无交集,天然存活。
	if err := c.remove(staging); err != nil {
		return t.restoreCaptured(c, p, staging, err)
	}
	return nil
}

// restoreCaptured 尽力把捕获进暂存名的对象放回公开路径(no-replace:
// 公开路径已有新内容时确定性失败,绝不覆盖)。放回成功按 cause 结算
// (世界回到调用前形状);放回被新占用挡住仍按 cause 结算,并如实携带
// 滞留说明(捕获物未删除,滞留在枚举面不可见的暂存名空间);放回失败
// 且公开路径状态不可证 = 结果不明,OBSERVATION_STALE(三态纪律:绝不
// 冒充成功,也绝不冒充一次干净的拒绝)。
func (t *Transport) restoreCaptured(c *sftpClient, p, staging string, cause error) error {
	if rerr := c.rename(staging, p); rerr == nil {
		return cause
	}
	occupied, _, eerr := c.exists(p)
	if eerr == nil && occupied {
		return fmt.Errorf("%w; the displaced object is stranded under the transport staging namespace (not deleted; a newer object occupies the path)", cause)
	}
	return errs.E(errs.CodeObservationStale,
		"sftp: conditional delete could neither execute nor restore the captured object",
		"path", p, "staging", staging, "cause", cause.Error())
}

// ---------------------------------------------------------------------------
// 本地 scratch 的崩溃回收(naslo-ty9o)
// ---------------------------------------------------------------------------

// SweepScratchWindows 是本地读窗 scratch 的 boot 清点腿(naslo-ty9o):
// SIGKILL 不走 NX-0471 进程内放弃腿(finalizer 按裁决不参与),窗口遗留
// 由启动时按「前缀 + 属主」回收——只删 scratch 根下名为 windowPrefix*
// 且属主为当前 euid 的常规文件;配置错的共享根里别人的同名文件不归本
// 清点(属主检查是防线,前缀+属主两个条件都命中才删)。返回清理数
// (启动事实,调用方写后必观察留痕)。
func SweepScratchWindows(root string) (int, error) {
	return sweepScratchByPrefix(root, windowPrefix)
}

// sweepScratchByPrefix 是共享的清点核:遍历 root 直接子项,删「命中
// 前缀 + 属主为当前 euid 的常规文件」。类型非常规文件跳过(窗口按构造
// 恒为常规文件;目录/链接是异形,不猜内容)。root 缺席 = 空答案(装配
// 从未创建过 scratch,自然没有遗留);读取失败原样上抛(fail-closed,
// 清点不了就报告,绝不冒充清点过)。
func sweepScratchByPrefix(root, prefix string) (int, error) {
	if root == "" {
		return 0, errs.E(errs.CodeSchemaInvalid, "sftp: scratch sweep requires the wired scratch root")
	}
	entries, err := os.ReadDir(root)
	if err != nil {
		if os.IsNotExist(err) {
			return 0, nil // 根从未被创建:没有遗留可清(装配缺席的空答案)
		}
		return 0, err
	}
	removed := 0
	for _, e := range entries {
		if !strings.HasPrefix(e.Name(), prefix) || !e.Type().IsRegular() {
			continue
		}
		p := filepath.Join(root, e.Name())
		if !ownedByCurrentEUID(p) {
			continue
		}
		if err := os.Remove(p); err != nil {
			return removed, err
		}
		removed++
	}
	return removed, nil
}

// ownedByCurrentEUID 报告 path 是否属主为当前有效 uid(Lstat,不追链接;
// POSIX 属主事实缺席按「非本进程属主」处置——防线向不删一侧收)。
func ownedByCurrentEUID(path string) bool {
	fi, err := os.Lstat(path)
	if err != nil {
		return false
	}
	sys, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return false
	}
	return sys.Uid == uint32(os.Geteuid())
}

// ---------------------------------------------------------------------------
// 指纹钉扎
// ---------------------------------------------------------------------------

// normalizeFingerprint / pinnedFingerprint:接受 "SHA256:<base64>"
// (OpenSSH 拼写,标准或无 padding)并解码为裸摘要字节。
func normalizeFingerprint(fp string) (string, error) {
	s := strings.TrimSpace(fp)
	if s == "" {
		return "", errs.E(errs.CodeSchemaInvalid,
			"sftp endpoint registration must pin a host key fingerprint (SHA256:...)",
			"field", "hostKeyFingerprint")
	}
	if !strings.HasPrefix(s, "SHA256:") {
		return "", errs.E(errs.CodeSchemaInvalid,
			"sftp host key fingerprint must use the SHA256: form", "field", "hostKeyFingerprint")
	}
	raw, err := base64.StdEncoding.DecodeString(strings.TrimSuffix(strings.TrimPrefix(s, "SHA256:"), "="))
	if err != nil {
		// 无 padding 形态(OpenSSH 默认)重试。
		raw, err = base64.RawStdEncoding.DecodeString(strings.TrimSuffix(strings.TrimPrefix(s, "SHA256:"), "="))
		if err != nil {
			return "", errs.E(errs.CodeSchemaInvalid,
				"sftp host key fingerprint is not decodable base64", "field", "hostKeyFingerprint")
		}
	}
	if len(raw) != sha256.Size {
		return "", errs.E(errs.CodeSchemaInvalid,
			"sftp host key fingerprint must be a SHA-256 digest", "field", "hostKeyFingerprint")
	}
	return "SHA256:" + base64.RawStdEncoding.EncodeToString(raw), nil
}

// pinnedFingerprint 解码注册表里的指纹(规范化形态)。
func pinnedFingerprint(fp string) ([sha256.Size]byte, error) {
	var out [sha256.Size]byte
	norm, err := normalizeFingerprint(fp)
	if err != nil {
		return out, err
	}
	raw, _ := base64.RawStdEncoding.DecodeString(strings.TrimPrefix(norm, "SHA256:"))
	copy(out[:], raw)
	return out, nil
}

// fingerprintMatches 对比钉扎指纹与对端公钥(常数时间不等价;长度恒
// 定的摘要比较,拒绝早退无侧信道)。
func fingerprintMatches(pinned [sha256.Size]byte, key ssh.PublicKey) bool {
	sum := sha256.Sum256(key.Marshal())
	var diff byte
	for i := range pinned {
		diff |= pinned[i] ^ sum[i]
	}
	return diff == 0
}

// canonicalFingerprint 返回注册指纹的规范化拼写(身份摘要输入)。
func canonicalFingerprint(fp string) string {
	norm, err := normalizeFingerprint(fp)
	if err != nil {
		return "invalid"
	}
	return norm
}

// safeNameForLog 把服务端给的文件名裁剪成可入日志的安全形态(不回显
// 超长/二进制内容)。
func safeNameForLog(n string) string {
	const cap = 32
	if len(n) > cap {
		n = n[:cap] + "…"
	}
	return strings.Map(func(r rune) rune {
		if r < 0x20 || r == 0x7F {
			return '�'
		}
		return r
	}, n)
}
