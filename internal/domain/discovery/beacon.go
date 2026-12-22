package discovery

// beacon.go — LAN 公告面：地址枚举（客户端候选宇宙的服务端镜像）、常量
// 公告应答器与跟随网卡事实的对账循环。本文件不 import 任何其他域包
// （archtest 规则 (a)），只依赖标准库。

import (
	"context"
	"fmt"
	"log"
	"net"
	"net/http"
	"sort"
	"strconv"
	"sync"
	"time"
)

// AnnouncePort 是客户端钉死的扫描端口（mobile/lib/src/lan/lan_discovery.dart
// subnetCandidates 的 `ports = const [8090]`）：公告必须落在客户端会探测的
// 端口上，否则公告对客户端不存在。管理面缺省也用 8090，但那是裸
// loopback 地址（§12 明文面裁决），与本公告面的逐非回环地址监听互斥不冲
// 突——具体 IP 的 bind 与 127.0.0.1 的 bind 是两个 socket。
const AnnouncePort = 8090

// healthPath 是客户端钉死的探测路径（healthzProbe：
// `baseUrl.replace(path: '/healthz')`）。
const healthPath = "/healthz"

// announceBody 是公告体的全部字节。常量、零动态事实：服务标识之外什么
// 都没有——NAS 名称、hostname、版本、序列号、用户事实、凭据/密钥零进
// 入（beacon_test 逐字节钉死；acceptance criteria「公告不泄露凭据/敏感
// 信息」的字节级落地）。
const announceBody = `{"service":"naslo"}`

// DefaultReconcileInterval 是公告循环的对账节律：DHCP 续租/网线更换后新
// 地址最迟一个节律内开始公告、消失地址最迟一个节律内停公告。数值是装
// 配裁决不是域语义（与 notify/upload 循环同款纪律）；对账本身是一次
// net.Interfaces 枚举 + 集合差，成本可忽略。
const DefaultReconcileInterval = 30 * time.Second

// AnnounceAddress 是单个地址是否属于公告集合的纯判定，逐字镜像客户端
// 的候选宇宙（subnetCandidatesFromAddresses：仅私有 IPv4——
// `(a == 10) || (a == 192 && b == 168) || (a == 172 && b >= 16 && b <= 31)`；
// 客户端只扫这个集合，公告面只覆盖这个集合）。回环（127/8）、链路本地、
// 公有地址、IPv6 一律不在内：IPv6 链路本地地址还内嵌 MAC 派生的接口
// 标识，公告它是无端泄漏；客户端反正不探测 v6。
func AnnounceAddress(ip net.IP) bool {
	v4 := ip.To4()
	if v4 == nil {
		return false
	}
	a, b := int(v4[0]), int(v4[1])
	return a == 10 || (a == 192 && b == 168) || (a == 172 && b >= 16 && b <= 31)
}

// AddressSource 枚举「当前应当公告的地址集」。生产实现是
// ProductionAddresses（net.Interfaces + 客户端镜像判定）；测试注入罐头
// （可绑定回环别名，机械面照常真 bind）。枚举必须完整：读不出完整地
// 址集就 typed 报错，绝不把残缺名单冒充完整事实（与 identity 域
// HostUserSource 同一纪律）。
type AddressSource func() ([]net.IP, error)

// ProductionAddresses 枚举宿主全部接口地址并按客户端镜像判定过滤。任一
// 接口的地址读取失败即整份失败：枚举不完整时「公告哪些地址」无从谈起，
// 调用方（Reconcile 的两条路径）各自按诚实边界处置。
func ProductionAddresses() ([]net.IP, error) {
	ifaces, err := net.Interfaces()
	if err != nil {
		return nil, fmt.Errorf("discovery: enumerate interfaces: %w", err)
	}
	var ips []net.IP
	for i := range ifaces {
		addrs, err := ifaces[i].Addrs()
		if err != nil {
			return nil, fmt.Errorf("discovery: addresses of interface %s: %w", ifaces[i].Name, err)
		}
		for _, a := range addrs {
			var ip net.IP
			switch v := a.(type) {
			case *net.IPNet:
				ip = v.IP
			case *net.IPAddr:
				ip = v.IP
			}
			if AnnounceAddress(ip) {
				ips = append(ips, ip)
			}
		}
	}
	return dedupeSorted(ips), nil
}

// dedupeSorted 去重（同一地址可同时出现在多个接口）并按地址字符串排序
// ——公告集合是一个事实，确定性呈现便于钉测与日志对读。
func dedupeSorted(ips []net.IP) []net.IP {
	seen := make(map[string]net.IP, len(ips))
	keys := make([]string, 0, len(ips))
	for _, ip := range ips {
		key := ip.String()
		if _, ok := seen[key]; !ok {
			seen[key] = ip
			keys = append(keys, key)
		}
	}
	sort.Strings(keys)
	out := make([]net.IP, 0, len(keys))
	for _, key := range keys {
		out = append(out, seen[key])
	}
	return out
}

// Beacon 是 LAN 公告面：在 source 给出的每个地址的 AnnouncePort 上应答
// GET /healthz，并按节律对账网卡事实。零值不可用，经 NewBeacon 构造。
type Beacon struct {
	port    int
	source  AddressSource
	handler http.Handler

	mu       sync.Mutex
	bound    map[string]*announceListener // IP 字符串 → 监听（不含端口：端口恒为 port）
	failures []string                     // 最近一次对账的逐地址 bind 失败（观察事实）
}

// announceListener 是一个已公告地址的监听与服务器。
type announceListener struct {
	server *http.Server
}

// NewBeacon 构造公告面。source 为 nil 或 port 非正是装配期程序错误，构造
// 即 panic（与 observe.NewCache/system.NewHealthSource 同姿态——装配层
// 缺省已把 port 归一到 AnnouncePort，零值漏到这里是接线 bug 不是运行态）。
func NewBeacon(port int, source AddressSource) *Beacon {
	if source == nil {
		panic("discovery: nil address source — the beacon has nothing to announce")
	}
	if port <= 0 {
		panic("discovery: announce port must be positive — the client scans a pinned port")
	}
	b := &Beacon{
		port:   port,
		source: source,
		bound:  make(map[string]*announceListener),
	}
	mux := http.NewServeMux()
	mux.HandleFunc(healthPath, b.serveHealth)
	b.handler = mux
	return b
}

// serveHealth 是公告应答：GET → 200 + 常量体；非 GET → 405（客户端钉死
// 的方法语义："200 = alive, 405 = wrong method"，与 nasd 管理面 /healthz
// 同词形）；其余路径 → 404（公告面不是 API 面，/api/v1 一概不存在）。
// 应答不读请求体、不读任何可变状态、不写日志——公告内容与请求方无关，
// 对任何探测者输出逐字节相同。
func (b *Beacon) serveHealth(w http.ResponseWriter, req *http.Request) {
	if req.Method != http.MethodGet {
		http.Error(w, "method not allowed", http.StatusMethodNotAllowed)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(http.StatusOK)
	_, _ = w.Write([]byte(announceBody))
}

// Handler 返回公告 HTTP 面（测试直驱；生产监听由 Reconcile 装配）。
func (b *Beacon) Handler() http.Handler { return b.handler }

// Reconcile 执行一轮对账：枚举 → 与在监集合做差 → 关停消失地址、绑定
// 新地址。返回 error 仅表达「枚举失败」（观察不完整，既有监听保持不动
// ——它们仍是真实事实）；逐地址 bind 失败不是 error，作为观察事实记入
// Snapshot 并留痕日志，其余地址照常公告。并发安全。
func (b *Beacon) Reconcile() error {
	want, err := b.source()
	if err != nil {
		return fmt.Errorf("discovery: enumerate announce addresses: %w", err)
	}
	wantSet := make(map[string]net.IP, len(want))
	for _, ip := range want {
		wantSet[ip.String()] = ip
	}

	b.mu.Lock()
	defer b.mu.Unlock()
	// 消失地址：停公告（probe-only 面，无在途状态值得排空——被掐断的
	// 探测本就该答「不在」）。
	for key, ln := range b.bound {
		if _, ok := wantSet[key]; ok {
			continue
		}
		_ = ln.server.Close()
		delete(b.bound, key)
		log.Printf("discovery: beacon ceased announcing on %s (address no longer present)", b.addrOf(key))
	}
	// 新地址：绑定并公告；bind 失败 typed 留痕（已在监的地址不受影响）。
	var failures []string
	for key := range wantSet {
		if _, ok := b.bound[key]; ok {
			continue
		}
		ln, err := net.Listen("tcp", b.addrOf(key))
		if err != nil {
			failures = append(failures, fmt.Sprintf("%s: %v", b.addrOf(key), err))
			continue
		}
		// 无鉴权 LAN 面取最紧超时剖面：慢头部 5s、写 10s、空闲 30s、
		// 头部上限 4KB。公告应答是常量体，写超时不可能被合法流量触发。
		srv := &http.Server{
			Handler:           b.handler,
			ReadHeaderTimeout: 5 * time.Second,
			WriteTimeout:      10 * time.Second,
			IdleTimeout:       30 * time.Second,
			MaxHeaderBytes:    4096,
		}
		go func() { _ = srv.Serve(ln) }() // Serve 只在 Close 后返回，错误即关停事实
		b.bound[key] = &announceListener{server: srv}
		log.Printf("discovery: beacon announcing on %s", b.addrOf(key))
	}
	for _, f := range failures {
		log.Printf("discovery: beacon bind failed on %s (typed observation failure; other announce addresses unaffected)", f)
	}
	b.failures = failures
	return nil
}

// Run 驱动对账循环直至 ctx 取消；退出时关停全部公告监听（循环组纪律：
// 调用方 Close 等 Run 返回后公告面已不存在）。节律间枚举失败保留既有
// 公告集合并留痕——「读不到网卡」不是「没有网卡」，下一拍重试（瞬态
// 失败不盲扩、不假跑）。
func (b *Beacon) Run(ctx context.Context, interval time.Duration) {
	defer b.Close()
	ticker := time.NewTicker(interval)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			return
		case <-ticker.C:
		}
		if err := b.Reconcile(); err != nil {
			log.Printf("discovery: beacon reconcile failed, previous announce set kept: %v", err)
		}
	}
}

// Snapshot 观察公告面的实际监听状态（写后必观察的读侧：Announcing 是
// 真实在监的地址，不是想公告的地址；Failures 是最近一轮对账的逐地址
// bind 失败）。宿主没有 RFC1918 地址时 Announcing 为空——那是诚实缺席
// 的事实形态，不是错误。
func (b *Beacon) Snapshot() Snapshot {
	b.mu.Lock()
	defer b.mu.Unlock()
	snap := Snapshot{
		Announcing: make([]string, 0, len(b.bound)),
		Failures:   append([]string(nil), b.failures...),
	}
	for key := range b.bound {
		snap.Announcing = append(snap.Announcing, b.addrOf(key))
	}
	sort.Strings(snap.Announcing)
	return snap
}

// Snapshot 是公告面监听状态的一次观察。
type Snapshot struct {
	// Announcing 是当前真实在监的公告地址（ip:port，排序确定）。
	Announcing []string
	// Failures 是最近一轮对账中逐地址 bind 失败的 typed 留痕。
	Failures []string
}

// Close 关停全部公告监听（幂等；生产路径由 Run 的 ctx 退出触发）。
func (b *Beacon) Close() {
	b.mu.Lock()
	defer b.mu.Unlock()
	for key, ln := range b.bound {
		_ = ln.server.Close()
		delete(b.bound, key)
	}
	b.failures = nil
}

func (b *Beacon) addrOf(ip string) string {
	return net.JoinHostPort(ip, strconv.Itoa(b.port))
}
