package syncsftp

// session_watchdog_test.go — 会话级 IO 看门狗(naslo-tu32)的钉测。
//
// 票面缺陷:readFrame(wire.go)阻塞于 ssh.Session 的 stdout 管道,无任何
// deadline——ClientConfig.Timeout 只覆盖拨号+握手,ctx 取消也不中断该读。
// 远端「accept 后停发响应」(黑洞/hang)使调用永久挂死:全局 worker slot
// 永不释放、调度循环串行阻塞。
//
// 本文件用真实 ssh 库起一个进程内假服务端(真实 TCP、真实 SSH 握手、真实
// 宿主钥、真实 subsystem 请求应答),然后一字节应答都不发——服务端可控的
// 确定性挂起注入,不依赖 docker 竖切。两条挂起形状都被钉住:
//
//	subsystem 请求永不应答 → 客户端阻塞在 RequestSubsystem(openSubsystem 阶段);
//	subsystem 应答 OK 后黑洞 → 客户端阻塞在 init 的 readFrame(线协议阶段)。
//
// 修前红:带取消 ctx 的 Identity 在两种形状下都不返回(取消不中断管道读),
// 测试以有界等待钉出「挂死」这一事实(逐字 FAIL 输出在案)。

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"errors"
	"net"
	"strings"
	"sync"
	"testing"
	"time"

	"golang.org/x/crypto/ssh"

	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
)

// hungRemoteServer 是「accept 后停发响应」的假 SSH 服务端:握手与通道
// 协商照常答(客户端因此越过拨号预算,精确落进无 deadline 的会话 IO),
// sftp 子系统请求之后的全部 SFTP 应答一个字节都不发。
type hungRemoteServer struct {
	addr        string
	fingerprint string
	// replySubsystem=false 时连 subsystem 请求也不应答(RequestSubsystem
	// 阻塞形状);true 时答 OK 然后黑洞(init/readFrame 阻塞形状)。
	replySubsystem bool
	// subsystemSeen 在服务端第一次收到 sftp subsystem 请求时关闭
	//(确定性就绪信号:测试据此取消 ctx,不用真实 sleep)。
	subsystemSeen chan struct{}
	once          sync.Once
}

// startHungRemote 起一个挂起远端。host key 是进程内新生成的 ed25519
// (测试一次性材料),指纹按注册词形钉扎进客户端。
func startHungRemote(t *testing.T, replySubsystem bool) *hungRemoteServer {
	t.Helper()
	_, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatalf("generate host key: %v", err)
	}
	signer, err := ssh.NewSignerFromKey(priv)
	if err != nil {
		t.Fatalf("host key signer: %v", err)
	}
	cfg := &ssh.ServerConfig{
		// 认证面不是本票对象:接受一切口令,让客户端确定性地走到子系统阶段。
		PasswordCallback: func(ssh.ConnMetadata, []byte) (*ssh.Permissions, error) {
			return nil, nil
		},
	}
	cfg.AddHostKey(signer)

	ln, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("listen: %v", err)
	}
	t.Cleanup(func() { _ = ln.Close() })
	sum := sha256.Sum256(signer.PublicKey().Marshal())
	s := &hungRemoteServer{
		addr:           ln.Addr().String(),
		fingerprint:    "SHA256:" + base64.RawStdEncoding.EncodeToString(sum[:]),
		replySubsystem: replySubsystem,
		subsystemSeen:  make(chan struct{}),
	}
	go func() {
		for {
			conn, aerr := ln.Accept()
			if aerr != nil {
				return
			}
			go s.serveConn(conn, cfg)
		}
	}()
	return s
}

func (s *hungRemoteServer) serveConn(conn net.Conn, cfg *ssh.ServerConfig) {
	sconn, chans, reqs, err := ssh.NewServerConn(conn, cfg)
	if err != nil {
		return
	}
	defer sconn.Close()
	go ssh.DiscardRequests(reqs)
	for ch := range chans {
		if ch.ChannelType() != "session" {
			_ = ch.Reject(ssh.UnknownChannelType, "hung server: session channels only")
			continue
		}
		channel, chReqs, aerr := ch.Accept()
		if aerr != nil {
			continue
		}
		s.blackHole(channel, chReqs)
	}
}

// blackHole 吃掉会话通道上的全部请求与数据、永不写应答:subsystem 请求
// 之后的远端就是一个黑洞(首次请求关 subsystemSeen 作就绪信号)。
func (s *hungRemoteServer) blackHole(channel ssh.Channel, reqs <-chan *ssh.Request) {
	defer channel.Close()
	for req := range reqs {
		if req.Type == "subsystem" {
			s.once.Do(func() { close(s.subsystemSeen) })
			if s.replySubsystem {
				_ = req.Reply(true, nil)
			}
			continue
		}
		if req.WantReply {
			_ = req.Reply(true, nil)
		}
	}
}

// endpoint 造指向挂起远端的注册端点(指纹钉扎本服务端的一次性宿主钥)。
func (s *hungRemoteServer) endpoint() Endpoint {
	host, portStr, _ := net.SplitHostPort(s.addr)
	port := 0
	for _, c := range portStr {
		port = port*10 + int(c-'0')
	}
	return Endpoint{
		Host: host, Port: port, User: "hung", Password: "irrelevant",
		HostKeyFingerprint: s.fingerprint, Root: "/srv",
	}
}

// boundedIdentity 在有界等待内跑一次 Identity;returned=false = 5s 内
// 没有返回(挂死事实,修前红)。
func boundedIdentity(t *testing.T, tr *Transport, ctx context.Context) (err error, returned bool) {
	t.Helper()
	done := make(chan error, 1)
	go func() {
		_, cerr := tr.Identity(ctx, domainsync.EndpointSelector{StorageUID: "hung"})
		done <- cerr
	}()
	select {
	case e := <-done:
		return e, true
	case <-time.After(5 * time.Second):
		return nil, false
	}
}

// assertWatchdogKill 钉看门狗击杀的归类纪律(naslo-tu32):typed
// DEPENDENCY_BLOCKED(依赖类瞬态,无能力裁决),错误串携带真实触发原因。
func assertWatchdogKill(t *testing.T, err error) {
	t.Helper()
	if err == nil {
		t.Fatal("a hung remote must surface an error, not success")
	}
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("a watchdog kill must settle typed DEPENDENCY_BLOCKED, got %v", err)
	}
	// 静默远端不是能力缺失:看门狗击杀绝不冒充 ErrCapabilityUnsupported
	//(init 的 EOF 路径天然产生能力词,settle 必须拦住它)。
	if errors.Is(err, domainsync.ErrCapabilityUnsupported) {
		t.Fatalf("a hung remote is a dependency failure, not a capability verdict: %v", err)
	}
}

// TestWatchdogKillReasonIsRecordedBeforeTheKill — naslo-opk5o 修前红(确定性
// 交错,无 sleep 无负载依赖):trigger 的修前次序是「先 closeFn 后记因」——
// closeFn 解除被击杀管道读的阻塞,读路径可以立即抵达 settle;若原因此刻还
// 没入账(触发 goroutine 尚未执行 fired 投递),击杀产生的 EOF 被留在 settle
// 外面的 init 路径折成 CAPABILITY_UNSUPPORTED——满载下 TestHungRemoteCtx-
// CancelMustUnblockSession 间歇红的交错形状(票面逐字红:「a watchdog kill
// must settle typed DEPENDENCY_BLOCKED, got CAPABILITY_UNSUPPORTED: ...
// sftp subsystem is not available: EOF」)。
//
// 本测试把该交错同步化:closeFn 就是「被击杀会话的错误结算点」,在击杀动作
// 内联驱动 settle(生产中由解除阻塞的读路径异步抵达;时序依赖相同)。修前:
// settle 看到的是未入账状态 → 裸能力词,红;修后(击杀记录先于击杀动作):
// settle 必然看到「看门狗已击杀」这一自有事实 → typed DEPENDENCY_BLOCKED 且
// 携带真实原因。机制论证:修后 fired 投递与 closeFn 在触发 goroutine 上按程
// 序序先后完成,而任何击杀产生的错误都以 closeFn 的关连接为存在前提
// (黑洞远端上一字不应答,读只能被击杀解除),故「击杀产生的错误」必然看见
// 已入账的原因——窗口结构性地不存在,不靠调度运气。
//
// 触发腿(naslo-6tbiy):ctx 取消由看门狗 goroutine 自己消费——trigger 与
// settle 都在该 goroutine 上内联完成,与生产击杀路径同形。closeFn 收尾关闭
// killObserved 作就绪门:等待它即确定性证明看门狗 goroutine 已进入 select
// 循环(其 sessionIdleTimeout 初始读已完成)并完成击杀——测试结束后不再
// 存在会对该包级测试缝发起延迟读的遗留协程(修前 context.Background()+
// 不终结的看门狗 goroutine 未调度即跨测试残留,与 idle 预算测试的包级变量
// 写在慢 runner 上构成 DATA RACE);有界等待同时钉住「ctx 取消必须触发击
// 杀」,永不靠 sleep 掩盖。
func TestWatchdogKillReasonIsRecordedBeforeTheKill(t *testing.T) {
	killObserved := make(chan struct{})
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	var settled error
	ran := false
	var w *sessionWatchdog
	w = startSessionWatchdog(ctx, func() {
		// 击杀点同步驱动会话错误结算:被击杀的管道读以 EOF 冒出,init
		// 路径把它包成能力词(修前间歇红的词形)。
		ran = true
		settled = w.settle(capabilityUnsupported("peer did not speak the sftp protocol: EOF"))
		close(killObserved)
	})
	cancel()
	select {
	case <-killObserved:
	case <-time.After(5 * time.Second):
		t.Fatal("RED (naslo-tu32): the watchdog never fired on ctx cancellation — the kill leg is broken")
	}
	if !ran || settled == nil {
		t.Fatal("the killed session's error path never ran inside the kill")
	}
	assertWatchdogKill(t, settled)
	if !strings.Contains(settled.Error(), "context canceled") {
		t.Fatalf("the honest kill reason must ride the settled error, got %v", settled)
	}
}

// TestHungRemoteCtxCancelMustUnblockSession — 修前红:远端 subsystem 之后
// 一字不应答,ctx 取消后 Identity 必须在有界时间内带着 typed 依赖错误返回
// (看门狗关闭底层连接,解除阻塞的管道读)。修前取消不中断该读,调用挂死,
// 本测试以 5s 有界等待钉出红。
func TestHungRemoteCtxCancelMustUnblockSession(t *testing.T) {
	srv := startHungRemote(t, true)
	tr := NewTransport(Registry{"hung": srv.endpoint()}, t.TempDir())

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-srv.subsystemSeen // 远端已收到子系统请求:客户端此刻正阻塞在会话 IO
		cancel()
	}()
	err, returned := boundedIdentity(t, tr, ctx)
	if !returned {
		t.Fatal("RED (naslo-tu32): Identity never returned after ctx cancellation — the session io read blocks forever on a silent remote")
	}
	assertWatchdogKill(t, err)
	t.Logf("ctx-cancel leg settled: %v", err)
}

// TestHungRemoteSubsystemNoReplyCtxCancelMustUnblock — 第二种挂起形状:
// 连 subsystem 请求都不应答(客户端阻塞在 RequestSubsystem 的通道等待,
// 还没进线协议)。看门狗在 SSH 客户端建立时起表,覆盖整个 openSubsystem
// 阶段——ctx 取消同样必须解除阻塞。
func TestHungRemoteSubsystemNoReplyCtxCancelMustUnblock(t *testing.T) {
	srv := startHungRemote(t, false)
	tr := NewTransport(Registry{"hung": srv.endpoint()}, t.TempDir())

	ctx, cancel := context.WithCancel(context.Background())
	go func() {
		<-srv.subsystemSeen // 服务端已收到 subsystem 请求且永不答复
		cancel()
	}()
	err, returned := boundedIdentity(t, tr, ctx)
	if !returned {
		t.Fatal("RED (naslo-tu32): Identity never returned after ctx cancellation — the subsystem request wait blocks forever")
	}
	assertWatchdogKill(t, err)
}

// TestHungRemoteIdleBudgetMustUnblockWithoutCallerDeadline — 调用方不带
// deadline(调度循环的 loop ctx 正是这种形状):远端静默超过会话 idle
// 预算,看门狗必须自行击杀,不依赖任何调用方取消。idle 预算经包级测试缝
// 收缩(生产恒 DefaultSessionIdleTimeout)。
func TestHungRemoteIdleBudgetMustUnblockWithoutCallerDeadline(t *testing.T) {
	srv := startHungRemote(t, true)
	tr := NewTransport(Registry{"hung": srv.endpoint()}, t.TempDir())

	orig := sessionIdleTimeout
	sessionIdleTimeout = 300 * time.Millisecond
	t.Cleanup(func() { sessionIdleTimeout = orig })

	err, returned := boundedIdentity(t, tr, context.Background())
	if !returned {
		t.Fatal("RED (naslo-tu32): Identity never returned — a silent remote holds the session forever when the caller carries no deadline")
	}
	assertWatchdogKill(t, err)
	if !strings.Contains(err.Error(), "idle budget") {
		t.Fatalf("the idle kill must carry its honest reason, got %v", err)
	}
	t.Logf("idle-budget leg settled: %v", err)
}
