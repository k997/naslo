package smtpmail

import (
	"context"
	"fmt"
	"net"
	"net/netip"
	"syscall"

	"naslo/internal/errs"
)

// DestinationRefused is a deterministic relay policy failure.
type DestinationRefused struct{ err *errs.Error }

func (e *DestinationRefused) Error() string   { return e.err.Error() }
func (e *DestinationRefused) Unwrap() error   { return e.err }
func (e *DestinationRefused) Permanent() bool { return true }

func refuseDestination(addr, reason string) error {
	return &DestinationRefused{errs.E(errs.CodeSchemaInvalid,
		fmt.Sprintf("smtpmail: destination %s refused: %s", addr, reason))}
}

// This policy is local to SMTP: a literal host authorizes only itself; an
// explicit list authorizes exact DNS answers, never a subnet or first answer.
type relayPolicy struct {
	literal netip.Addr
	allowed map[netip.Addr]struct{}
}

func newRelayPolicy(host string, allowed []string) (relayPolicy, error) {
	p := relayPolicy{allowed: make(map[netip.Addr]struct{}, len(allowed))}
	if a, err := netip.ParseAddr(host); err == nil {
		p.literal = a
	}
	for _, value := range allowed {
		a, err := netip.ParseAddr(value)
		if err != nil {
			return p, errs.E(errs.CodeSchemaInvalid, "smtpmail: relay allowlist must contain exact IP addresses")
		}
		if reason := reservedReason(a); reason != "" {
			return p, refuseDestination(value, reason)
		}
		p.allowed[a.Unmap()] = struct{}{}
	}
	return p, nil
}

func reservedReason(a netip.Addr) string {
	if a.Zone() != "" {
		return "scoped IPv6"
	}
	a = a.Unmap()
	switch {
	case !a.IsValid():
		return "invalid address"
	case a.IsUnspecified():
		return "unspecified"
	case a.IsMulticast():
		return "multicast"
	case a.IsLinkLocalUnicast():
		return "link-local"
	case a == netip.MustParseAddr("255.255.255.255"):
		return "broadcast"
	case a.Is4() && a.As4()[0] == 0:
		// RFC 6890 "this network": IsUnspecified above only matches
		// 0.0.0.0 itself — the rest of 0.0.0.0/8 answered as "public"
		// before this leg (naslo-j7rj).
		return "this-network (0.0.0.0/8)"
	case a.Is4() && a.As4()[0] >= 240:
		return "reserved (240.0.0.0/4)"
	case docNetContains(a):
		return "documentation (RFC 5737 TEST-NET)"
	}
	return ""
}

// docNetPrefix is a combined matcher for the three RFC 5737 documentation
// prefixes (192.0.2.0/24, 198.51.100.0/24, 203.0.113.0/24) — Contains
// across the three is cheap enough at policy-check frequency; no netmask
// arithmetic of our own.
var docNetPrefixes = []netip.Prefix{
	netip.MustParsePrefix("192.0.2.0/24"),
	netip.MustParsePrefix("198.51.100.0/24"),
	netip.MustParsePrefix("203.0.113.0/24"),
}

func docNetContains(a netip.Addr) bool {
	for _, p := range docNetPrefixes {
		if p.Contains(a) {
			return true
		}
	}
	return false
}

var relayCGNAT = netip.MustParsePrefix("100.64.0.0/10")

func (p relayPolicy) check(a netip.Addr) error {
	if reason := reservedReason(a); reason != "" {
		return refuseDestination(a.String(), reason)
	}
	a = a.Unmap()
	if p.literal.IsValid() {
		if a != p.literal.Unmap() {
			return refuseDestination(a.String(), "outside configured literal relay")
		}
		return nil
	}
	if len(p.allowed) != 0 {
		if _, ok := p.allowed[a]; !ok {
			return refuseDestination(a.String(), "outside exact relay allowlist")
		}
		return nil
	}
	if a.IsLoopback() || a.IsPrivate() || relayCGNAT.Contains(a) {
		return refuseDestination(a.String(), "non-public relay requires an exact allowlist")
	}
	return nil
}

func (p relayPolicy) preflight(ctx context.Context, host string, lookup func(context.Context, string) ([]net.IP, error)) error {
	if p.literal.IsValid() {
		return p.check(p.literal)
	}
	ips, err := lookup(ctx, host)
	if err != nil {
		return fmt.Errorf("smtpmail: resolve relay: %w", err)
	}
	if len(ips) == 0 {
		return fmt.Errorf("smtpmail: resolve relay: no addresses")
	}
	for _, ip := range ips {
		a, ok := netip.AddrFromSlice(ip)
		if !ok {
			return fmt.Errorf("smtpmail: resolve relay: unusable address")
		}
		if err := p.check(a); err != nil {
			return err
		}
	}
	return nil
}

// Control sees the socket address immediately before connect, including a
// changed DNS answer between preflight and DialContext's own resolution.
func (p relayPolicy) control(_, address string, _ syscall.RawConn) error {
	a, err := netip.ParseAddrPort(address)
	if err != nil {
		return fmt.Errorf("smtpmail: invalid dial address: %w", err)
	}
	return p.check(a.Addr())
}
