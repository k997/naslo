package webhook

// 出站反 SSRF 目的校验——吸收 beszel internal/alerts/notification_client.go
// 的模式(MIT;来源与差异登记见 THIRD_PARTY_NOTICES.md)。两层防线,校验
// 的地址必须是实际连接的地址:
//
//   - Send 期(拨号前):解析目的主机全部 A/AAAA 记录逐个核验,任一命中
//     高危段即 typed 拒绝——混合公网/内网记录不赌 stdlib 挑拨哪条;
//   - 拨号期:缺省客户端的 Dialer.Control 对即将 connect 的地址复核
//     同一份高危段清单——预核与拨号之间 DNS rebinding 换出的答案也拒。
//
// 高危段:环回(127/8、::1)、私网(10/8、172.16/12、192.168/16、
// fc00::/7)、CGNAT(100.64/10)、链路本地(169.254/16、fe80::/10)、多播、
// 未指定(0.0.0.0、::)、IPv4 广播(255.255.255.255)、带 zone 的 IPv6。
// hostname 解析失败 = 拒绝出站(诚实降级,不 fail-open)。缺省客户端显式
// 禁用环境代理:代理在代理侧解析目标,会绕过本机 socket 上的校验。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"syscall"
	"time"

	"naslo/internal/errs"
)

// DestinationRefused 是出站目的拒绝:端点(或其解析出的地址)落在高危段,
// 渠道拒绝为其建立连接。这是确定性失败——重发不会改变端点解析出的地址
// 空间——实现 Permanent() 满足 notify worker 的终态分支(platform 不
// import domain,duck 类型);携带 errs 码 SCHEMA_INVALID(装配的端点
// 违反出站策略,与构造期端点形状门同族)。
type DestinationRefused struct {
	err *errs.Error
}

func (e *DestinationRefused) Error() string { return e.err.Error() }
func (e *DestinationRefused) Unwrap() error { return e.err }

// Permanent 报告这是另一次自动投递无法修复的失败(worker 记终态
// EXPIRED,不做确定性重试)。
func (e *DestinationRefused) Permanent() bool { return true }

// refuseDestination 统一构造拒绝:文本带原因与命中地址(「渠道不可用时
// 显示原因」的证据链)。
func refuseDestination(subject, addr, reason string) *DestinationRefused {
	return &DestinationRefused{err: errs.E(errs.CodeSchemaInvalid,
		fmt.Sprintf("webhook: endpoint %s refused: destination %s is %s", subject, addr, reason))}
}

// cgnatRange 是 CGNAT 共享地址空间(RFC 6598 100.64/10):Go 的
// IsPrivate 不含它,显式列禁。
var cgnatRange = &net.IPNet{IP: net.IPv4(100, 64, 0, 0), Mask: net.CIDRMask(10, 32)}

// classifyIP 报告 ip 为何不得作为出站目的("" = 放行)。清单 = beszel
// 的 private/loopback/unspecified/link-local/multicast/CGNAT 加显式
// IPv4 广播(v4-mapped IPv6 经 To4 谓词同样命中)。
func classifyIP(ip net.IP) string {
	switch {
	case ip.IsLoopback():
		return "loopback"
	case ip.IsPrivate():
		return "private"
	case ip.IsUnspecified():
		return "unspecified"
	case ip.IsLinkLocalUnicast(), ip.IsLinkLocalMulticast():
		return "link-local"
	case ip.IsMulticast():
		return "multicast"
	case ip.Equal(net.IPv4bcast):
		return "broadcast"
	case cgnatRange.Contains(ip):
		return "cgnat"
	}
	if v4 := ip.To4(); v4 != nil {
		switch {
		case v4[0] == 0:
			// RFC 6890 "this network": IsUnspecified above only matches
			// 0.0.0.0 itself — the rest of 0.0.0.0/8 answered as "public"
			// before this leg(smtpmail 同款 naslo-j7rj 裁决,两出站渠道
			// 同一高危段清单)。
			return "this-network (0.0.0.0/8)"
		case v4[0] >= 240:
			return "reserved (240.0.0.0/4)"
		case v4[0] == 192 && v4[1] == 0 && v4[2] == 2,
			v4[0] == 198 && v4[1] == 51 && v4[2] == 100,
			v4[0] == 203 && v4[1] == 0 && v4[2] == 113:
			return "documentation (RFC 5737)"
		}
	}
	return ""
}

// classifyAddrPort 复核一个已解析地址;zone 非空(scoped IPv6,链路局部
// 作用域)直接拒。
func classifyAddrPort(addr netip.Addr) string {
	if addr.Zone() != "" {
		return "scoped (zone) IPv6"
	}
	return classifyIP(net.IP(addr.AsSlice()))
}

// lookupIPFunc 是目的解析的抽象缝:生产用系统解析器,测试替身直接给
// 地址清单。
type lookupIPFunc func(ctx context.Context, host string) ([]net.IP, error)

// checkDestinationWith 核验 host 的全部解析地址。literal IP 不经 DNS;
// hostname 解析失败是瞬态的诚实失败(不 fail-open 出站,也不伪造永久
// 拒绝——解析器故障会被 worker 有界重试治好);解析成功时任一地址命中
// 高危段即 typed 拒绝。
func checkDestinationWith(ctx context.Context, host string, lookup lookupIPFunc) error {
	if addr, err := netip.ParseAddr(host); err == nil {
		if reason := classifyAddrPort(addr); reason != "" {
			return refuseDestination(host, addr.String(), reason)
		}
		return nil
	}
	ips, err := lookup(ctx, host)
	if err != nil {
		return fmt.Errorf("webhook: endpoint host %q does not resolve: %w", host, err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("webhook: endpoint host %q does not resolve: no addresses", host)
	}
	for _, ip := range ips {
		addr, ok := netip.AddrFromSlice(ip)
		if !ok {
			return fmt.Errorf("webhook: endpoint host %q resolved an unusable address", host)
		}
		if reason := classifyAddrPort(addr); reason != "" {
			return refuseDestination(host, addr.String(), reason)
		}
	}
	return nil
}

// checkDestination 是 Send 期拨号前的全量核验(系统解析器)。
func checkDestination(ctx context.Context, u *url.URL) error {
	return checkDestinationWith(ctx, u.Hostname(), func(ctx context.Context, host string) ([]net.IP, error) {
		return net.DefaultResolver.LookupIP(ctx, "ip", host)
	})
}

// controlDialAddress 是缺省客户端的 Dialer.Control:对即将 connect 的
// 地址复核同一份高危段清单。「校验的地址 = 实际连接的地址」在这一层
// 成立——Control 检查的就是 connect 要用的那个地址。
func controlDialAddress(_, address string, _ syscall.RawConn) error {
	ap, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("webhook: dial address %q is not ip:port", address)
	}
	if reason := classifyAddrPort(ap.Addr()); reason != "" {
		return refuseDestination(address, ap.Addr().String(), reason)
	}
	return nil
}

// newValidatingClient 构建缺省(生产)客户端:目的校验随传输面——
// Dialer.Control 拨号期复核,Proxy 显式 nil(环境代理在代理侧解析目标,
// 会绕过本机 socket 上的校验)。各时限沿用渠道 Timeout(有界等待纪律)。
func newValidatingClient(timeout time.Duration) *http.Client {
	dialer := &net.Dialer{
		Timeout: timeout,
		// Control checks each resolved address immediately before connecting.
		Control: controlDialAddress,
	}
	return &http.Client{
		Timeout: timeout,
		Transport: &http.Transport{
			Proxy:               nil,
			DialContext:         dialer.DialContext,
			TLSHandshakeTimeout: timeout,
			IdleConnTimeout:     90 * time.Second,
		},
	}
}
