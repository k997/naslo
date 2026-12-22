package helper

// nas-helper 服务面：unix socket + SO_PEERCRED 门 + 严格帧循环 + 编译期
// registry 分发。连接级拒绝（身份门）typed 且先于任何请求字节；协议形状
// 违规拒绝后断连（对端编码器已坏）；语义拒绝（未注册动作、门、执行失败）
// 是决策不是传输错误，错误体携带结构化 decision，连接保持。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"syscall"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// socket 面的文件位常量。这是纵深防御，不是权威门（权威是 SO_PEERCRED
// allowlist）；与 scripts/systemd/nas-helper.service（RuntimeDirectoryMode、
// Group=naslo）和 internal/helper/doc.go 三方钉死一致（naslo-69j）。
//
// 0750 root:naslo 是授权调用方 nasd 可达的最小放宽：nasd 运行为
// naslo:naslo（scripts/systemd/nasd.service，install.sh useradd --gid
// naslo），生产 socket 目录/文件的组属主来自单元 Group=naslo。0700
// root:root 时代使 allow-uid 放行的 uid 物理不可达——连接与目录穿越
// 都进不来，uid 门形同虚设（naslo-9fu VM 实证，2026-10-07）。
const (
	// socketDirMode 是 socket 所在目录的权限位：组可穿越到达 socket，
	// other 不可见。
	socketDirMode = 0o750
	// socketFileMode 是 socket 文件的权限位：connect() 需要 socket 文件
	// 上的写位，组内可达，other 不可达。
	socketFileMode = 0o660
)

// ServerConfig 是服务面配置。所有字段必填（参数化常量由 cmd/nas-helper
// 从 flags 装配）；空 allowlist 拒绝启动——部署姿态必须显式点名授权
// 调用方（uid 0 无特殊地位）。
type ServerConfig struct {
	// SocketPath 是本机 unix socket（AF_UNIX 108 字节上限内）。
	SocketPath string
	// AllowUIDs 是唯一被接纳的对端 uid 集合；表外（含 0）一律拒绝。
	AllowUIDs []int
	// Registry 是编译期动作注册表（Types() 即边界陈述）。
	Registry *Registry
	// Runner 是进程 spawn 缝（cmd/nas-helper 注入生产实现）。
	Runner Runner
	// Audit 是逐动作审计缝（naslo-ykml，必填——特权执行器的取证面不是
	// 可选项）：每个请求帧恰一行、身份拒绝与帧级违规各一行，单行
	// key=value 词形（audit uid/id/action/decision/code/reason），不含
	// payload。生产注入 stdlib log（stderr → journald：journald 归 root、
	// 由其轮转/封存——防篡改与轮转引用既有日志设施，helper 进程内不重复
	// 造第二落盘面；部署可经本缝把行接往独立 append-only 落点）。
	Audit func(line string)
}

// Server 是 nas-helper 监听器。请求在单连接内串行（单连接单在途够用）；
// 各连接并发。
type Server struct {
	cfg   ServerConfig
	ln    net.Listener
	guard *singleInstanceGuard

	mu     sync.Mutex
	conns  map[net.Conn]struct{}
	closed bool
}

// Serve 校验配置、取单实例守卫、绑定 socket 并开始服务。返回即已监听；
// Close 收尾（移除 socket 文件，锁文件留下）。
func Serve(cfg ServerConfig) (*Server, error) {
	if cfg.SocketPath == "" {
		return nil, errs.E(CodeHelperConfigInvalid, "socket path is required")
	}
	if len(cfg.SocketPath) >= afUnixPathMax {
		return nil, errs.E(CodeHelperConfigInvalid,
			fmt.Sprintf("socket path exceeds the AF_UNIX %d byte limit (keep the state directory shallow)", afUnixPathMax))
	}
	if len(cfg.AllowUIDs) == 0 {
		return nil, errs.E(CodeHelperConfigInvalid,
			"AllowUIDs is empty: the deployment must name its authorized caller(s); uid 0 is refused like any other unlisted uid")
	}
	for _, uid := range cfg.AllowUIDs {
		if uid < 0 {
			return nil, errs.E(CodeHelperConfigInvalid, fmt.Sprintf("allowlist uid %d is negative", uid))
		}
	}
	if cfg.Registry == nil {
		return nil, errs.E(CodeHelperConfigInvalid, "registry is required")
	}
	if cfg.Runner == nil {
		return nil, errs.E(CodeHelperConfigInvalid, "runner is required")
	}
	if cfg.Audit == nil {
		return nil, errs.E(CodeHelperConfigInvalid,
			"audit sink is required: every privileged action is audited line-by-line (naslo-ykml); wire the stdlib log in the composition root")
	}
	guard, err := acquireSingleInstance(cfg.SocketPath)
	if err != nil {
		return nil, err
	}
	ln, bindErr := bindSocket(cfg.SocketPath)
	if bindErr != nil {
		guard.release()
		return nil, bindErr
	}
	s := &Server{cfg: cfg, ln: ln, guard: guard, conns: map[net.Conn]struct{}{}}
	go s.accept()
	return s, nil
}

// bindSocket 绑定 socket：守卫已证明路径无活监听，EADDRINUSE 只能来自
// 探针证明死亡的残留条目（崩溃残留/非套接字垃圾）——删除后重绑一次。
func bindSocket(socketPath string) (net.Listener, error) {
	dir := filepath.Dir(socketPath)
	if err := os.MkdirAll(dir, socketDirMode); err != nil {
		return nil, errs.E(CodeHelperGuardUnavailable, fmt.Sprintf("create %s: %v", dir, err))
	}
	// 已存在的目录被显式归位到 0750（systemd 按单元重建、或手工/旧版本
	// 残留的任何偏差都收回；组属主不由进程改写——chown 需要 root 特权且
	// 生产由单元 Group= 保障，进程内只负责权限位）。
	if err := os.Chmod(dir, socketDirMode); err != nil {
		return nil, errs.E(CodeHelperGuardUnavailable, fmt.Sprintf("chmod %s: %v", dir, err))
	}
	ln, err := net.Listen("unix", socketPath)
	if err != nil && errors.Is(err, syscall.EADDRINUSE) {
		// 守卫的探针已证明此条目死亡（活监听在 acquire 内 typed 拒绝）。
		if rmErr := os.Remove(socketPath); rmErr != nil {
			return nil, errs.E(CodeHelperGuardUnavailable, fmt.Sprintf("remove proven-dead socket entry %s: %v", socketPath, rmErr))
		}
		ln, err = net.Listen("unix", socketPath)
	}
	if err != nil {
		return nil, errs.E(CodeHelperGuardUnavailable, fmt.Sprintf("listen on %s: %v", socketPath, err))
	}
	// socket 0660：uid 门是权威，文件位是纵深防御；connect() 需要 socket
	// 文件上的写位，组内（生产 root:naslo）可达、other 不可达。
	if err := os.Chmod(socketPath, socketFileMode); err != nil {
		_ = ln.Close()
		return nil, errs.E(CodeHelperGuardUnavailable, fmt.Sprintf("chmod socket: %v", err))
	}
	return ln, nil
}

// Close 停止服务：关监听、断开在途连接、移除 socket 文件、释放 flock
// （锁文件刻意保留——见 singleinstance.go）。删除在守卫释放之前完成：
// 守卫在手期间后继 helper 不可能已完成绑定，Remove 删的只能是自己
// 的 socket（先证死才动条目，singleinstance.go 同纪律）；监听器默认
// unlink-on-close 可能已经完成了删除——ENOENT 即成功，不是错误。
func (s *Server) Close() error {
	s.mu.Lock()
	if s.closed {
		s.mu.Unlock()
		return nil
	}
	s.closed = true
	for conn := range s.conns {
		_ = conn.Close()
	}
	s.mu.Unlock()
	if err := s.ln.Close(); err != nil {
		return err
	}
	if err := os.Remove(s.cfg.SocketPath); err != nil && !errors.Is(err, os.ErrNotExist) {
		return err
	}
	s.guard.release()
	return nil
}

// SocketPath 返回绑定的路径（诊断素材）。
func (s *Server) SocketPath() string { return s.cfg.SocketPath }

func (s *Server) accept() {
	for {
		conn, err := s.ln.Accept()
		if err != nil {
			return // 监听已关
		}
		s.mu.Lock()
		if s.closed {
			s.mu.Unlock()
			_ = conn.Close()
			return
		}
		s.conns[conn] = struct{}{}
		s.mu.Unlock()
		go func() {
			defer func() {
				s.mu.Lock()
				delete(s.conns, conn)
				s.mu.Unlock()
				_ = conn.Close()
			}()
			s.serveConn(conn)
		}()
	}
}

// connFrameBudgetNanos 是逐连接单帧读写预算（naslo-v15z）的原子存储：
// serveConn 每帧 readFrame 前 SetReadDeadline(now+预算)、writeFrame 前
// SetWriteDeadline(now+预算)，预算到点把无进度的阻塞读/写折成错误，
// 连接 goroutine 随拒绝+断连收口——授权对端（或被攻破的 nasd）不能靠
// 发半帧挂死连接与 goroutine。帧预算是自己的常量（naslo-aqs0 后不再
// 引用客户端缺省呼叫预算——后者为覆盖慢动作族整体时长已提到 20 min，
// 帧级挂死防护不需要也不应跟随放宽）：helper 的慢效应（mkfs/wipefs
// 分钟级）发生在两个帧之间，动作执行完写出响应帧时 deadline 重新设置，
// 5 min 对单帧 IO 绰绰有余；一次调用的总时长预算归客户端
// defaultCallTimeout 管。deadline 只钉单帧、每帧前重设：慢而连续的
// 调用方不受惩罚。原子访问是必须的：Close 不等待在途连接
// goroutine 退出，测试注入缩窗/还原会与它们的逐帧读取并发。
var connFrameBudgetNanos atomic.Int64

// frameBudget 是单帧读写的挂死防护预算（naslo-v15z 原值保持）。
const frameBudget = 5 * time.Minute

// effectBudget 是进程内效应（direct/sequence 的 Apply/Persist/Verify 腿）
// 的单次执行预算（naslo-0jac8④）：这些腿不 spawn 子进程，无 Runner 的
// per-class timeout 兜底，挂死的内核/configfs 操作会占住连接 goroutine
// 直到客户端兜底断开。取宽预算——必须覆盖最长的动作族声明预算（format
// 15 min：它是 spawn 的父 ctx，短于类预算会把慢盘效应提前截断），又必须
// 留在客户端兜底呼叫预算（20 min）之内，让服务端先于客户端给出 typed
// 拒绝。不变量由 budget_invariant_test.go 钉住。
const effectBudget = 18 * time.Minute

func init() { connFrameBudgetNanos.Store(int64(frameBudget)) }

// connFrameBudget 返回当前逐帧读写预算。
func connFrameBudget() time.Duration { return time.Duration(connFrameBudgetNanos.Load()) }

// serveConn 服务一条连接：先过 SO_PEERCRED 门（拒绝帧写完即断——连接不
// 是授权），然后串行处理请求帧。身份拒绝与每个请求帧（执行或拒绝）各
// 产生一行审计（naslo-ykml）。
func (s *Server) serveConn(conn net.Conn) {
	uid, err := peerUID(conn)
	if err != nil || !admitUID(s.cfg.AllowUIDs, uid) {
		shown := uid
		if err != nil {
			shown = -1
		}
		s.auditf("audit uid=%d id=%q action=%q decision=%s", shown, "", "-", DecisionIdentityRefused)
		refusal := refusalResponse("", errs.E(CodeHelperIdentityRefused,
			fmt.Sprintf("peer uid %d is not on the helper allowlist; connection refused", shown)))
		_ = conn.SetWriteDeadline(time.Now().Add(connFrameBudget()))
		_ = writeFrame(conn, refusal) // 尽力而为：门是 SO_PEERCRED，不是这帧
		return
	}
	for {
		// 每帧读预算（naslo-v15z）：阻塞读必须挂在 deadline 上，半帧
		// 连接活不过一个预算窗。
		if dlErr := conn.SetReadDeadline(time.Now().Add(connFrameBudget())); dlErr != nil {
			return // deadline 都设不上：连接已死
		}
		raw, err := readFrame(conn, MaxRequestFrameBytes)
		if err != nil {
			if !isCleanEOF(err) {
				// 帧级违规：可读的拒绝后断连（对端编码器已坏，不容忍）。
				// 预算到点的挂死读也走这里：拒绝后断连即收口。
				s.auditf("audit uid=%d id=%q action=%q decision=%s", uid, "", "-", DecisionProtocolRefused)
				_ = conn.SetWriteDeadline(time.Now().Add(connFrameBudget()))
				_ = writeFrame(conn, refusalResponse("", err))
			}
			return
		}
		if !s.processFrame(conn, uid, raw) {
			return
		}
	}
}

// processFrame 处理单个已读请求帧并写出响应（naslo-adlc 自 serveConn
// 循环提取的单帧腿——最小重构，只为可测「帧缓冲处理后清零」）：handle
// + 审计行 + 响应写出，返回是否继续服务本连接（协议违规 / deadline 设
// 不上 / 写失败 = false）。raw 可能携带 base64 编码的 SMB 明文密码等
// 一次性密钥物料——处理与响应写完后 clear(raw) 交还，与客户端
// client.go 的 defer clear、runner 的一次性 stdin 纪律对称：同一密钥
// 材料两侧都清，不再交 GC 驻留 root 进程内存。清零安全的前提已核：
// handle→registry.prepare 经 jsonx.DecodeStrict 解码进 typed 结构
// （[]byte 字段 base64 解码为全新分配，不别名 raw；唯一别名
// req.Payload 只活在 handle 内），审计行不含 payload，响应体由新值
// 构建——响应写出后 raw 无任何读者。
func (s *Server) processFrame(conn net.Conn, uid int, raw []byte) bool {
	resp, fatal, action, subject := s.handle(raw)
	shown := action
	if shown == "" {
		shown = "-" // 解码失败的帧没有动作名；审计行不缺席
	}
	s.auditf("audit uid=%d id=%q action=%q %s%s", uid, resp.ID, shown, auditOutcome(resp), auditSubject(subject))
	// 每帧写预算：写侧对称——卡死的对端接收窗同样钉不住 goroutine。
	if dlErr := conn.SetWriteDeadline(time.Now().Add(connFrameBudget())); dlErr != nil {
		clear(raw)
		return false
	}
	writeErr := writeFrame(conn, resp)
	clear(raw) // 响应已写出（或写失败连接已死）：raw 的最后一个读者已结束
	return writeErr == nil && !fatal
}

// auditf 发一行审计（naslo-ykml）：缝必填于 Serve，直构 Server 的测试面
// 不经服务循环，此处对 nil 容忍。
func (s *Server) auditf(format string, args ...any) {
	if s.cfg.Audit != nil {
		s.cfg.Audit(fmt.Sprintf(format, args...))
	}
}

// auditOutcome 把一个响应折成审计行的事实尾：成功 = decision=OK；拒绝 =
// 封闭词表 decision + wire 码 + 稳定 reason token（若有）。不含 payload、
// 不含消息文本——单行 key=value，值经 %q 转义保证一行不被内容击穿。
func auditOutcome(resp Response) string {
	if resp.OK {
		return "decision=OK"
	}
	e := resp.Error
	line := fmt.Sprintf("decision=%s code=%s", e.Decision, e.Code)
	if reason := e.Details["reason"]; reason != "" {
		line += fmt.Sprintf(" reason=%q", reason)
	}
	return line
}

// auditSubject 渲染破坏性族审计行的主体尾段（naslo-33pu）：事后取证要
// 能从审计行回答「哪块盘被擦/哪个挂载点被卸/哪个文件被写」。空主体
// （非破坏动作、或没产出 effect 的拒绝——validate/gate 拒绝时 Plan 未
// 跑）零输出，既有行词形不变；非空渲染 subject=%q。主体不是 payload
// ——payload 物料不入行的纪律不变；超长主体截断加省略号（截断点在
// %q 转义前，任意字节都逃不出单行）。
func auditSubject(subject string) string {
	if subject == "" {
		return ""
	}
	if len(subject) > auditSubjectMaxBytes {
		subject = subject[:auditSubjectMaxBytes] + "…"
	}
	return fmt.Sprintf(" subject=%q", subject)
}

// auditSubjectMaxBytes 是审计行 subject 字段的字节预算（naslo-33pu）：
// major:minor 与常见路径远小于此；预算保证一行审计不被主体击穿。
const auditSubjectMaxBytes = 128

// isCleanEOF 区分连接正常收尾与帧级违规。
func isCleanEOF(err error) bool {
	return errors.Is(err, io.EOF) || errors.Is(err, io.ErrUnexpectedEOF)
}

// handle 处理一个请求帧：信封严格解码 → 协议级内省 → registry 查找 →
// pre-spawn 全门 → 执行。返回响应、"是否协议违规（写完拒绝即断连）"、
// 动作名（解码失败时为空串——审计行记 "-"；naslo-ykml）与动作主体
// （仅破坏性族产出 effect 后非空，进审计行尾段；naslo-33pu）。
func (s *Server) handle(raw []byte) (resp Response, fatal bool, action, subject string) {
	req, err := decodeRequestFrame(raw)
	if err != nil {
		return refusalResponse("", err), true, "", ""
	}
	action = req.Action
	if req.Action == ActionRegistryTypes {
		// 内省动词的 payload 同样封闭：必须是空对象。零效应应答。
		var empty struct{}
		if err := jsonx.DecodeStrict(req.Payload, &empty); err != nil {
			return refusalResponse(req.ID, err), true, action, "" // payload 形状违规：断连
		}
		return resultResponse(req.ID, RegistryTypesResult{Actions: s.cfg.Registry.Types()}), false, action, ""
	}
	entry, ok := s.cfg.Registry.lookup(req.Action)
	if !ok {
		// 未注册动作 = 边界陈述的 typed 拒绝；语义决策，连接保持。
		return refusalResponse(req.ID, errs.E(CodeActionUnknown,
			fmt.Sprintf("action %q is not registered on this helper; registered: %v", req.Action, s.cfg.Registry.Types()))), false, action, ""
	}
	eff, err := entry.prepare(req.Payload)
	if err != nil {
		var e *errs.Error
		if errors.As(err, &e) && e.Code == errs.CodeSchemaInvalid {
			return refusalResponse(req.ID, err), true, action, "" // payload 形状违规：断连
		}
		return refusalResponse(req.ID, err), false, action, "" // 门拒绝：决策，连接保持
	}
	result, execErr := s.execute(eff)
	return refusalWrap(req.ID, result, execErr), false, action, eff.subject
}

// execute 执行唯一允许的效果：spawn（经 Runner 缝，可随写后必观察
// probe）或进程内直做（受控文件写）。
func (s *Server) execute(eff effect) (any, error) {
	// 进程内效应预算（naslo-0jac8④）：direct/sequence 的各腿不 spawn 子进程，
	// 没有 Runner 的 per-class timeout 兜底；挂死的内核/configfs 操作会占住
	// 连接 goroutine 直到客户端兜底断开。宽预算覆盖慢速遍历，但有限。
	// spawn 腿仍按各自声明的类预算执行（Runner 收 plan.Timeout）；本 ctx 是
	// 它们的父 ctx——子进程预算到点先杀，父预算只兜底「连收割都挂死」。
	ctx, cancel := context.WithTimeout(context.Background(), effectBudget)
	defer cancel()
	switch {
	case eff.sequence != nil:
		seq := eff.sequence
		if seq.Apply == nil || seq.Persist == nil || seq.Verify == nil {
			return nil, errs.E(errs.CodeInternal, "registered sequence effect is incomplete")
		}
		if seq.Lock != nil {
			seq.Lock.Lock()
			defer seq.Lock.Unlock()
		}
		topic := seq.Topic
		if topic == "" {
			topic = "nvmet configfs"
		}
		applied, applyErr := seq.Apply(ctx)
		if applyErr != nil {
			// 效应已落 / 零效应拒绝的区分（naslo-y1ndq）：Apply 在内核
			// 变更之后的收尾腿失败时以 sequenceOutcome{Landed:true} 交付
			// ——内核态已变而快照仍是旧的，不重写就等于让重启把已撤销
			// ACL / 已销毁 target 从旧快照复活。此时继续 Persist 把已落状态
			// 如实写入，再把收尾错误折 UNCERTAIN（效应范围部分不可证）。
			// 其余形状（nil/Landed=false）是零效应拒绝：内核从未变更，绝不
			// 重写快照。
			if !sequenceLanded(applied) {
				return nil, applyErr
			}
			if err := s.persistSequenceSnapshot(ctx, seq, topic); err != nil {
				return nil, err
			}
			return nil, errsUncertain(ReasonStateUnreadable,
				fmt.Sprintf("%s changed and the snapshot was rewritten, but a closing leg could not prove its outcome: %v; re-observe before retry", topic, applyErr))
		}
		if err := s.persistSequenceSnapshot(ctx, seq, topic); err != nil {
			return nil, err
		}
		result, err := seq.Verify(ctx, applied)
		if err != nil {
			return nil, errsUncertain(ReasonStateUnreadable,
				fmt.Sprintf("%s changed and persistence ran, but read-back could not prove the result: %v", topic, err))
		}
		return result, nil
	case eff.spawn != nil:
		// 快照类附属资源的用后清理（naslo-4yt0 SMB passdb 配置快照）：
		// defer 到本函数返回（spawn 及随后的 probe 腿全部收尾）之后，
		// 无论终态如何都清走。
		if eff.spawn.Cleanup != nil {
			defer eff.spawn.Cleanup()
		}
		// 写前观察腿（naslo-n1wb FSUUID 匹配、naslo-lqcj 架构 §5.1 同门，
		// 合并终态两条路径共用）：破坏性 spawn 启动前的只读核对，不认账即
		// 零破坏性效应返回（preflight 是只读的，拒绝是确定性决策）。
		if eff.preflight != nil {
			if err := s.runPreflight(ctx, eff.preflight); err != nil {
				return nil, err
			}
		}
		// 效应前进程内重验腿（naslo-yp2s mount.add 目标身份重验）：与
		// preflight 同相位同判——不认账即确定性 typed 拒绝零 spawn（效应
		// 从未开始）。放在 preflight 之后、Runner 之前：离 spawn 最近的进
		// 程内观察，把「门→效应」竞窗收口到「重验→fork/exec」。
		if eff.prespawn != nil {
			if err := eff.prespawn.Verify(); err != nil {
				return nil, err
			}
		}
		inv, err := s.cfg.Runner.Run(ctx, SpawnPlan{
			Tool:    eff.spawn.Tool,
			Args:    eff.spawn.Args,
			Env:     SpawnEnv,
			Timeout: eff.spawn.Timeout,
			Stdin:   eff.spawn.Stdin,
			// 只读取数族的事实沿 stdout 读回（journal.read）；结局交付型
			// （storage.agg）的 stdout 是调用方解析契约的一半，同样捕获；
			// 写动作的 stdout 依旧不捕获（默认 /dev/null）。
			CaptureStdout: eff.spawn.Read != nil || eff.spawn.Deliver != nil,
		})
		if err != nil {
			// spawn 未发生（工具消失/启动失败）：确定性失败，无副作用。
			return nil, errs.E(CodeInvocationFailed,
				fmt.Sprintf("spawn of %s failed: %v", eff.spawn.Tool, err), "reason", ReasonSpawnFailed)
		}
		if inv.Uncertain {
			return nil, errs.E(CodeInvocationUncertain,
				fmt.Sprintf("outcome of %s cannot be stated: %s", eff.spawn.Tool, inv.UncertainReason),
				"reason", ReasonStateUnreadable)
		}
		if eff.spawn.Deliver != nil {
			return deliverAggOutcome(eff.spawn.Deliver, eff.spawn.Tool, inv)
		}
		if !inv.Succeeded() && !eff.spawn.Read.acceptsExit(inv.ExitCode) {
			return nil, invocationFailedError(eff.spawn.Tool, inv)
		}
		if eff.spawn.Read != nil {
			// 只读取数（naslo-uty.11）：读到的 stdout 是本动作的结果。
			// 解不出承诺的形状 = 读失败（typed，reason token 机器可查）。
			// ParseExit 变体（naslo-9qzj smart 族）：观察事实位掩码退出码
			// 已被 AcceptExits 认账，必须与 stdout 一起随结果如实携带。
			render := eff.spawn.Read.Parse
			if eff.spawn.Read.ParseExit != nil {
				exitCode := inv.ExitCode
				render = func(stdout string) (any, error) {
					return eff.spawn.Read.ParseExit(stdout, exitCode)
				}
			}
			if render == nil {
				return nil, errs.E(errs.CodeInternal, "read action declared no parse leg")
			}
			result, parseErr := render(inv.StdoutTail)
			if parseErr != nil {
				return nil, errsFailed(ReasonReadDecodeInvalid,
					fmt.Sprintf("%s output does not match the promised shape: %v", eff.spawn.Tool, parseErr))
			}
			return result, nil
		}
		if eff.probe == nil && eff.observe == nil {
			return struct{}{}, nil
		}
		if eff.probe != nil && eff.observe != nil {
			// 两种读回腿互斥（见 observeEffect 类型注释）；同时登记是
			// 登记侧程序错误，不是可裁决的运行时输入。
			return nil, errs.E(errs.CodeInternal,
				"registered action declared both a spawn probe and an in-process observe read-back")
		}
		if eff.probe != nil {
			return s.runProbe(ctx, eff.probe)
		}
		// 进程内写后必观察读回腿（naslo-yp2s mount.add）：效应已发生，
		// 读回不认账一律折 INVOCATION_UNCERTAIN——与 runProbe 同一折叠
		// 纪律，事实源不经子进程。
		if err := eff.observe.Observe(); err != nil {
			return nil, errsUncertain(eff.observe.UncertainReason, err.Error())
		}
		return struct{}{}, nil
	case eff.direct != nil:
		return eff.direct(ctx)
	default:
		return nil, errs.E(errs.CodeInternal, "registered action produced no effect")
	}
}

// sequenceLanded 报告失败 Apply 的结果是否声明「内核效应已落」：只有
// sequenceOutcome{Landed:true} 这一种形状会把快照重写条件打开
// （naslo-y1ndq）。裸摘要/nil 等其他形状保持「失败=零效应」的原读法，任何
// 后续改动的误用都退回安全的零写入侧。
func sequenceLanded(applied any) bool {
	switch v := applied.(type) {
	case sequenceOutcome:
		return v.Landed
	case *sequenceOutcome:
		return v != nil && v.Landed
	default:
		return false
	}
}

// persistSequenceSnapshot 跑序列的持久化腿：spawn 起不来/未确认快照一律
// 折 INVOCATION_UNCERTAIN——内核态已变而快照没写成，重启恢复源与内核分叉
// （naslo-y1ndq 的根因形状）。成功返回 nil，由调用方继续 Verify 或折叠
// 收尾错误。
func (s *Server) persistSequenceSnapshot(ctx context.Context, seq *sequenceEffect, topic string) error {
	inv, err := s.cfg.Runner.Run(ctx, SpawnPlan{
		Tool:    seq.Persist.Tool,
		Args:    seq.Persist.Args,
		Env:     SpawnEnv,
		Timeout: seq.Persist.Timeout,
		Stdin:   seq.Persist.Stdin,
	})
	if err != nil {
		return errsUncertain(ReasonStateUnreadable,
			fmt.Sprintf("%s was changed but persistence command %s could not start: %v; re-observe before retry", topic, seq.Persist.Tool, err))
	}
	if inv.Uncertain || !inv.Succeeded() {
		return errsUncertain(ReasonStateUnreadable,
			fmt.Sprintf("%s was changed but persistence command %s did not confirm a saved snapshot; re-observe before retry", topic, seq.Persist.Tool))
	}
	return nil
}

// runPreflight 执行破坏性 spawn 之前的只读观察腿：探针必须跑出一个可
// 观察的终态且 Decide 认账，破坏性效应才允许启动。探针起不来/超时击杀/
// 终态不可收割都按 STATE_UNREADABLE 折成确定性门拒绝——读腿没有副作用，
// "判不了"不是"可以擦"，绝不折成 UNCERTAIN（那是效应可能已落地的词形）。
func (s *Server) runPreflight(ctx context.Context, pre *preflightEffect) error {
	if pre.Decide == nil {
		return errs.E(errs.CodeInternal, "registered preflight effect declared no decide leg")
	}
	inv, err := s.cfg.Runner.Run(ctx, SpawnPlan{
		Tool:    pre.Tool,
		Args:    pre.Args,
		Env:     SpawnEnv,
		Timeout: pre.Timeout,
		// 观察事实沿 stdout 读回（写前匹配的 UUID export）。
		CaptureStdout: true,
	})
	if err != nil {
		return gateRefuse(ReasonStateUnreadable,
			"preflight %s could not start: %v (the destructive effect never started; refusing to run it unverified)",
			pre.Tool, err)
	}
	if inv.Uncertain || inv.Signaled || inv.Killed {
		return gateRefuse(ReasonStateUnreadable,
			"preflight %s reached no observable terminal state (uncertain=%v signaled=%v killed=%v); refusing to start the destructive effect unverified",
			pre.Tool, inv.Uncertain, inv.Signaled, inv.Killed)
	}
	return pre.Decide(inv.ExitCode, inv.StdoutTail)
}

// deliverAggOutcome 渲染结局交付型动作（storage.agg 族）的结果：观察到
// 的退出码 + 有界双捕获原样交付（exit 0 与非 0 同为观察事实——后端命令
// 对占用/约束的确定性拒绝是调用方效应面要逐字结算的真实回答，本包不预
// 替它折成失败）；死于信号/超时击杀按 deliverOutcome.UncertainOnSignal
// 分词（效应类 UNCERTAIN——副作用范围不可证；只读类 FAILED——死亡即终
// 态）。截断按捕获契约标记（StdoutTruncatedMark 前缀），调用方据此把
// 吃不全的输出按观察失败处理。
func deliverAggOutcome(d *deliverOutcome, tool string, inv Invocation) (any, error) {
	if inv.Signaled || inv.Killed {
		if d != nil && d.UncertainOnSignal {
			return nil, errs.E(CodeInvocationUncertain,
				fmt.Sprintf("%s was killed before exit: the class is not cancel-safe — side-effect extent is unproven, re-observe, never blind-retry", tool),
				"reason", ReasonStateUnreadable, "killed", "true")
		}
		details := []string{"reason", ReasonAggDiedBeforeExit}
		if inv.Signaled {
			details = append(details, "signal", inv.Signal)
		} else {
			details = append(details, "killed", "true")
		}
		return nil, errs.E(CodeInvocationFailed,
			fmt.Sprintf("%s died before reporting an outcome (terminal death observed)", tool), details...)
	}
	out := AggResult{
		ExitCode:        inv.ExitCode,
		Stdout:          inv.StdoutTail,
		Stderr:          inv.StderrTail,
		StdoutTruncated: strings.HasPrefix(inv.StdoutTail, StdoutTruncatedMark),
		StderrTruncated: strings.HasPrefix(inv.StderrTail, StdoutTruncatedMark),
	}
	return out, nil
}

// runProbe 执行写后必观察读回腿：主效应已成功落地，此刻探针的任何
// 不认账都是结果不明（INVOCATION_UNCERTAIN）——起不来、非零退出、
// 解析不出期望身份，一律不当作失败、更不当作成功；调用方（领域）先
// 观察世界，绝不盲重试（纪律 4/6）。
func (s *Server) runProbe(ctx context.Context, probe *probeEffect) (any, error) {
	inv, err := s.cfg.Runner.Run(ctx, SpawnPlan{
		Tool:          probe.Tool,
		Args:          probe.Args,
		Env:           SpawnEnv,
		Timeout:       probe.Timeout,
		CaptureStdout: true, // 探针的事实沿 stdout 读回（有界尾巴）
	})
	if err != nil {
		return nil, errsUncertain(probe.UncertainReason,
			fmt.Sprintf("post-effect probe of %s could not start: %v", probe.Tool, err))
	}
	if inv.Uncertain {
		return nil, errsUncertain(probe.UncertainReason,
			fmt.Sprintf("outcome of post-effect probe %s cannot be stated: %s", probe.Tool, inv.UncertainReason))
	}
	if probe.AbsentIsSuccess {
		// 缺席型探针（naslo-eh4 擦除族）:缺席终态(exit 2)是第一认账
		// 形态。exit 0 落给 Parse 裁决(naslo-5nhu 第二面):分区节点承载
		// 表保留时 blkid 恒 exit 0,零签名与否由 export 内容证明——簿记
		// (PART_ENTRY_*)非使用签名,内容签名仍在则 Parse 拒绝。其余退出
		// 码(非 0 非 2)/信号/结果不明照旧一律 uncertain,绝不折成成功。
		if !inv.Uncertain && !inv.Signaled && inv.ExitCode != probeAbsentExitCode && inv.ExitCode != 0 {
			return nil, errsUncertain(probe.UncertainReason,
				fmt.Sprintf("post-effect probe %s did not confirm the intended absence (exit %d)", probe.Tool, inv.ExitCode))
		}
		// exit 0 声称有观察却零输出:无证据可裁决——exit 0 的认账形态是
		// 可解释的簿记-only export,不是空输出(空输出只配 exit 2)。
		if inv.ExitCode == 0 && strings.TrimSpace(inv.StdoutTail) == "" {
			return nil, errsUncertain(probe.UncertainReason,
				fmt.Sprintf("post-effect probe %s exited 0 without an export: absence is unproven", probe.Tool))
		}
	} else if !inv.Succeeded() {
		return nil, errsUncertain(probe.UncertainReason,
			fmt.Sprintf("post-effect probe %s did not confirm the new state (exit %d)", probe.Tool, inv.ExitCode))
	}
	result, parseErr := probe.Parse(inv.StdoutTail)
	if parseErr != nil {
		return nil, errsUncertain(probe.UncertainReason,
			fmt.Sprintf("post-effect probe %s does not confirm the intended effect: %v", probe.Tool, parseErr))
	}
	return result, nil
}

// invocationFailedError 把观察到的失败终态渲染成带三事实的错误。
func invocationFailedError(tool string, inv Invocation) error {
	details := []string{}
	if inv.Signaled {
		details = append(details, "signal", inv.Signal)
	} else {
		details = append(details, "exitCode", fmt.Sprint(inv.ExitCode))
	}
	if inv.Killed {
		details = append(details, "killed", "true")
	}
	tail := inv.StderrTail
	if len(tail) > 1024 {
		tail = tail[len(tail)-1024:]
	}
	if tail != "" {
		details = append(details, "stderrTail", tail)
	}
	return errs.E(CodeInvocationFailed,
		fmt.Sprintf("%s reported failure (terminal state observed)", tool), details...)
}

// refusalWrap 把执行结果或错误归一为响应。
func refusalWrap(id string, result any, err error) Response {
	if err != nil {
		return refusalResponse(id, err)
	}
	return resultResponse(id, result)
}
