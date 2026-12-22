package system

// NUT(UPS)观察面(naslo-uty.1,docs/architecture.md §10 "UPS 安全关机
// 通过现有 UPS 后端获取可信状态";docs/reusable-code.md #45:旧仓
// internal/adapters/power/nut.go 的协议层与分类半搬运,包内归 system 域)。
//
// 本文件是协议观察面,不是决策面:它把 NUT 服务器(upsd,TCP 3493)的
// ups.status 转成 typed Condition,自己不做任何动作——FSD/OB+LB 到"停"
// 的联动在 power_guard.go 的纯判定函数。
//
// 边界诚实(本包 NOT 什么):
//   - 协议层纯 Go 实现,不依赖宿主安装 nut;读只读面——线上协议只用
//     LIST UPS 与 GET VAR(INSTCommands 读集),没有用户名/口令/命令入口:
//     NUT 的 SHUTDOWNCMD、upsc 之外的写面在本包在构造上不可达;
//   - 一切未知(服务器不可达、协议偏差、UPS 缺席/多义、不认识的
//     status token)是 typed Unknown + reason——从不猜 Online,也从不
//     猜紧急;
//   - ObservedAt 携带单调读数,新鲜度只在进程内判定;跨 boot 时间基
//     不在本切片(SYS-013 旧仓的 blocked 姿态保留:无跨 boot 期限承诺)。

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"strings"
	"time"
)

// Condition 是对一次 UPS status 读数的类型化分类。消费方(power guard)
// 只对已知条件动作,Unknown 永远不动作。
type Condition string

const (
	// ConditionOnline:市电在(OL),无待决事件。
	ConditionOnline Condition = "ONLINE"
	// ConditionOnBattery:电池供电(OB),电量尚未低。只告警,永不停机。
	ConditionOnBattery Condition = "ON_BATTERY"
	// ConditionLowBattery:低电量 token(LB)在场。是否构成紧急取决于
	// 同读的 OnBattery 事实:市电上的 LB 是电池健康告警,OB+LB 才是
	// 剩余续航告急。
	ConditionLowBattery Condition = "LOW_BATTERY"
	// ConditionForcedShutdown:NUT 的 FSD token——UPS master 已向全体
	// 客户端下达关机令。优先于其他一切分类。
	ConditionForcedShutdown Condition = "FORCED_SHUTDOWN"
	// ConditionUnknown:观察失败、语义歧义,或携带本实现不认识的
	// token。消费方不得据此动作(fail-closed:无 NUT/事件丢失/观察
	// 过期 = typed Unknown,不误动作)。
	ConditionUnknown Condition = "UNKNOWN"
)

// ObserveBudget 约束单次观察(dial + LIST UPS + GET VAR)的墙钟,当调用
// 方 context 不带 deadline 时生效。数值约束的是延迟,不是正确性——慢
// NUT 服务器是 Unknown,永远不是挂死。
const ObserveBudget = 2 * time.Second

// Observation 是一次类型化的 UPS 读数。
type Observation struct {
	// Condition 是原始 status 的分类;任何失败都是 typed Unknown
	// (绝不零值猜健康)。
	Condition Condition
	// OnBattery 是 OB token 的原始事实,与 ConditionLowBattery 合读:
	// 市电上的 LB 是告警,OB+LB 是紧急。
	OnBattery bool
	// UpsName 是读数来源的 UPS 名(unknown 时为 "")。
	UpsName string
	// RawStatus 是逐字 ups.status(审计/取证证据)。
	RawStatus string
	// Reason 是 typed Unknown 的原因(已知条件为 "")。
	Reason string
	// ObservedAt 给完成的读数盖章。进程生命周期内携带单调读数(新鲜
	// 度算术用单调钟);跨 boot 使用被阻断。
	ObservedAt time.Time
}

// Observer 是 power guard 消费的观察端口。
type Observer interface {
	Observe(ctx context.Context) Observation
}

// Client 是只读 NUT 客户端(upsc 的线上形态,无认证面)。
type Client struct {
	// addr 是 NUT 服务器 "host:port"(标准端口 3493)。
	addr string
	// ups 指定观察哪台 UPS。空 = 自动发现:恰好一台被上报的 UPS 才
	// 可用;零台或多台是 Unknown(fail-closed——守卫生命周期里没有
	// "猜哪台是目标"这回事)。
	ups string
}

// NewClient 构造一个只读 NUT 客户端。ups 为空时自动发现唯一上报的
// UPS;配置的显式名字缺失同样是 Unknown,不会回落到别的条目。
func NewClient(addr, ups string) *Client {
	return &Client{addr: addr, ups: ups}
}

// Observe 读取 UPS 状态并返回 typed 观察。每一种失败模式——dial、
// 超时、协议偏差、ERR 应答、UPS 缺席/多义、无法识别的 token——都是
// ConditionUnknown 带原因。
func (c *Client) Observe(ctx context.Context) Observation {
	if _, ok := ctx.Deadline(); !ok {
		var cancel context.CancelFunc
		ctx, cancel = context.WithTimeout(ctx, ObserveBudget)
		defer cancel()
	}
	var d net.Dialer
	conn, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return unknownf("connect %s: %v", c.addr, err)
	}
	defer conn.Close()
	// 整个交换共用一个 deadline:答到一半停住的 NUT 服务器是 Unknown,
	// 永远不是挂死。
	if deadline, ok := ctx.Deadline(); ok {
		_ = conn.SetDeadline(deadline)
	}
	r := bufio.NewReader(conn)

	ups := c.ups
	if ups == "" {
		ups, err = discoverUPS(ctx, r, conn)
		if err != nil {
			return unknownf("discover ups: %v", err)
		}
	} else if err := checkUPSNamed(ctx, r, conn, ups); err != nil {
		return unknownf("named ups %q: %v", ups, err)
	}

	status, err := readVar(ctx, r, conn, ups, "ups.status")
	if err != nil {
		return unknownf("read ups.status: %v", err)
	}
	condition, onBattery, reason := ClassifyStatus(status)
	return Observation{
		Condition:  condition,
		OnBattery:  onBattery,
		UpsName:    ups,
		RawStatus:  status,
		Reason:     reason,
		ObservedAt: time.Now(),
	}
}

// ClassifyStatus 把空格分隔的 ups.status token 序列映射到 typed 条件。
// 先收集全部 token 再判定,分类与 token 顺序无关;FSD 优先于一切(主
// 机的关机令不被其他 token 降级)。LB 的紧急性是消费方的策略读法
// (OnBattery 事实),不是分类器的决定。
func ClassifyStatus(raw string) (Condition, bool, string) {
	tokens := strings.Fields(raw)
	if len(tokens) == 0 {
		return ConditionUnknown, false, "empty ups.status"
	}
	var hasOL, hasOB, hasLB, hasFSD bool
	for _, tok := range tokens {
		switch tok {
		case "OL":
			hasOL = true
		case "OB":
			hasOB = true
		case "LB":
			hasLB = true
		case "FSD":
			hasFSD = true
		}
	}
	if hasFSD {
		return ConditionForcedShutdown, hasOB, ""
	}
	switch {
	case hasOB && hasLB:
		return ConditionLowBattery, true, ""
	case hasOB:
		return ConditionOnBattery, true, ""
	case hasLB:
		// 市电上的 LB:电池健康告警,市电仍在——停在这里是 fail-closed
		// 姿态禁止的误动作。OnBattery=false 让消费方把它留在告警级。
		return ConditionLowBattery, false, ""
	case hasOL:
		return ConditionOnline, false, ""
	default:
		// 本实现不认识且没有任何已知 token(OFF、BYPASS、HB、CAL…)
		// :typed Unknown——fail-closed,从不猜健康。
		return ConditionUnknown, false, fmt.Sprintf("unrecognized status tokens %q", raw)
	}
}

// discoverUPS 运行 LIST UPS 并返回唯一被上报的 UPS 名;零台或多台是
// 错误(调用方记成 typed Unknown)。
func discoverUPS(ctx context.Context, r *bufio.Reader, conn net.Conn) (string, error) {
	names, err := listUPS(ctx, r, conn)
	if err != nil {
		return "", err
	}
	switch len(names) {
	case 1:
		return names[0], nil
	case 0:
		return "", fmt.Errorf("server reports no UPS (fail-closed: nothing to observe is not ONLINE)")
	default:
		return "", fmt.Errorf("ambiguous: server reports %d UPS (%q) and no explicit name is configured", len(names), strings.Join(names, ","))
	}
}

// checkUPSNamed 运行 LIST UPS 并要求配置的名字在上报集合内——配置过
// 的名字消失了是 Unknown,绝不改猜别的条目。
func checkUPSNamed(ctx context.Context, r *bufio.Reader, conn net.Conn, ups string) error {
	names, err := listUPS(ctx, r, conn)
	if err != nil {
		return err
	}
	for _, n := range names {
		if n == ups {
			return nil
		}
	}
	return fmt.Errorf("not in the server's reported set %q", strings.Join(names, ","))
}

// listUPS 发送 LIST UPS 并解析 BEGIN/END 框住的应答。
func listUPS(ctx context.Context, r *bufio.Reader, conn net.Conn) ([]string, error) {
	if err := writeLine(ctx, conn, "LIST UPS"); err != nil {
		return nil, err
	}
	line, err := readLine(ctx, r)
	if err != nil {
		return nil, err
	}
	if line != "BEGIN LIST UPS" {
		return nil, fmt.Errorf("expected BEGIN LIST UPS, got %q", line)
	}
	var names []string
	for {
		line, err = readLine(ctx, r)
		if err != nil {
			return nil, err
		}
		switch {
		case line == "END LIST UPS":
			return names, nil
		case strings.HasPrefix(line, "ERR "):
			return nil, fmt.Errorf("%s", line)
		case strings.HasPrefix(line, "UPS "):
			rest := strings.TrimPrefix(line, "UPS ")
			if i := strings.Index(rest, ` "`); i >= 0 {
				rest = rest[:i]
			}
			if rest == "" {
				return nil, fmt.Errorf("malformed UPS entry %q", line)
			}
			names = append(names, rest)
		default:
			return nil, fmt.Errorf("unexpected line %q", line)
		}
	}
}

// readVar 发送 GET VAR <ups> <var> 并解析单条 VAR 应答。
func readVar(ctx context.Context, r *bufio.Reader, conn net.Conn, ups, variable string) (string, error) {
	if err := writeLine(ctx, conn, "GET VAR "+ups+" "+variable); err != nil {
		return "", err
	}
	line, err := readLine(ctx, r)
	if err != nil {
		return "", err
	}
	if strings.HasPrefix(line, "ERR ") {
		return "", fmt.Errorf("%s", line)
	}
	prefix := `VAR ` + ups + ` ` + variable + ` "`
	if !strings.HasPrefix(line, prefix) || !strings.HasSuffix(line, `"`) {
		return "", fmt.Errorf("unexpected reply %q", line)
	}
	return strings.TrimSuffix(strings.TrimPrefix(line, prefix), `"`), nil
}

// writeLine 发送一条协议行。
func writeLine(ctx context.Context, conn net.Conn, line string) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	_, err := fmt.Fprintf(conn, "%s\n", line)
	return err
}

// maxLineBytes 给一条 NUT 协议线上界(旧仓 NX-0506④)。真实 upsd 的
// 应答(BEGIN/END 框架行、VAR 行)远在其下;不设界的 ReadString 会让
// 恶意或损坏的对端用一条无限长的线撑爆读缓冲。
const maxLineBytes = 8 * 1024

// readLine 读取一条协议线(经 conn deadline 感知上下文),拒绝超过
// maxLineBytes 的线。线通过 ReadSlice 消费,超过 8 KiB 预算的内容
// 从不进入缓冲。
func readLine(ctx context.Context, r *bufio.Reader) (string, error) {
	type result struct {
		line string
		err  error
	}
	// bufio.ReadString 阻塞在 conn 的 deadline(来自同一 ctx)上,
	// 读不会活过上下文;goroutine 只是把 deadline 约束的读从调用方
	// 栈上挪开。
	ch := make(chan result, 1)
	go func() {
		var buf []byte
		for {
			frag, err := r.ReadSlice('\n')
			if len(buf)+len(frag) > maxLineBytes {
				ch <- result{"", fmt.Errorf("nut: protocol line exceeds %d bytes", maxLineBytes)}
				return
			}
			buf = append(buf, frag...)
			switch err {
			case nil:
				ch <- result{line: strings.TrimRight(string(buf), "\r\n")}
				return
			case bufio.ErrBufferFull:
				// 线超出 bufio 窗口:继续消费,直到它的换行或预算尽头。
			default:
				ch <- result{line: strings.TrimRight(string(buf), "\r\n"), err: err}
				return
			}
		}
	}()
	select {
	case res := <-ch:
		return res.line, res.err
	case <-ctx.Done():
		return "", ctx.Err()
	}
}

// unknownf 构造 typed Unknown 观察(零时刻:从未完成的读不存在单调
// 盖章——stale 判定对它无意义)。
func unknownf(format string, args ...any) Observation {
	return Observation{
		Condition: ConditionUnknown,
		Reason:    fmt.Sprintf(format, args...),
	}
}
