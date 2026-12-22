package gerbera

// face.go — L1 协议门面探测(naslo-lim.7;§5.2「配置可解析、reload 成功
// 和服务可用是三种不同证据」的门面腿)。DLNA 面的门面证据 = 声明端口上
// 的 description.xml:HTTP 取回 + friendlyName/UDN 与声明核对——端口有
// HTTP 但不是本实例(友好名/UDN 不符)= 端口身份与本 binding 不符,对
// 本面同为确证负;连接拒绝 = 无监听者,确证负;超时/不可解码 = 证据没
// 赚到,Unknown(ftpsftp ProbeBinding 同款三态,不可观察≠健康)。
//
// 实测钉死(2.5.0,doc.go):GET http://<ip>:<port>/upnp/description.xml
// → friendlyName = config <name>,UDN = config <udn>。门面核对只认
// description.xml 的形状。

import (
	"context"
	"errors"
	"fmt"
	"io"
	"net"
	"net/http"
	"regexp"
	"strconv"
	"syscall"
	"time"

	"naslo/internal/errs"
)

// 探测预算:单次取回的界(有门面证据,不是服务能力承诺)。
const (
	faceDialTimeout = 3 * time.Second
	faceFetchBudget = 5 * time.Second
	faceMaxBody     = 256 << 10
)

// FaceOutcome 是一次门面探测的三态结局。
type FaceOutcome string

const (
	// FaceServed:声明端口上有 description.xml,且 friendlyName/UDN 与
	// 声明一致——本实例的 DLNA 门面在线。
	FaceServed FaceOutcome = "Served"
	// FaceNotServed:确证负——连接拒绝、非 HTTP、或门面身份不符。
	FaceNotServed FaceOutcome = "NotServed"
	// FaceUnknown:证据没赚到(超时、不可解码)。不是负证据,永不折算
	// 成负。
	FaceUnknown FaceOutcome = "Unknown"
)

// FaceProbe 是门面探测的证据。
type FaceProbe struct {
	Outcome FaceOutcome `json:"outcome"`
	Detail  string      `json:"detail,omitempty"`
	// ObservedFriendlyName/ObservedUDN 是取回的门面身份(证据摘录;
	// Served 时与声明一致)。
	ObservedFriendlyName string `json:"observedFriendlyName,omitempty"`
	ObservedUDN          string `json:"observedUDN,omitempty"`
}

var (
	reFriendlyName = regexp.MustCompile(`<friendlyName>([^<]*)</friendlyName>`)
	reUDN          = regexp.MustCompile(`<UDN>([^<]*)</UDN>`)
)

// ProbeFace 对声明端点做一次门面探测。address 空 = 通配:实测 libupnp
// 把通配落成具体接口地址(ss 只见接口地址行,回环无监听——2026-10-07
// 竖切钉死),所以探测目标 = 主出接口地址(UDP 拨号到 SSDP 组播组取本
// 地端点,不发包;取不到再退回环,边界如实记在 Detail)。返回的 error
// 只在输入形状非法(422)时非 nil;探测跑成但无定论是观察事实,进
// Outcome。
func ProbeFace(ctx context.Context, address string, port int, wantFriendlyName, wantUDN string) (FaceProbe, error) {
	if port < 1 || port > 65535 {
		return FaceProbe{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("face probe port out of range: %d", port), "port", strconv.Itoa(port))
	}
	target := address
	note := ""
	if target == "" {
		target = primaryIPv4()
		if target == "" {
			target = "127.0.0.1"
			note = "wildcard face: no primary interface address found, probed via loopback; "
		} else {
			note = fmt.Sprintf("wildcard face probed via the primary interface address %s (libupnp binds specific addresses, pinned live); ", target)
		}
	}
	p := FaceProbe{}
	hostPort := net.JoinHostPort(target, strconv.Itoa(port))

	// TCP 门面先行(连接拒绝 = 确证负,与 HTTP 取回分开取证)。
	d := net.Dialer{Timeout: faceDialTimeout}
	conn, err := d.DialContext(ctx, "tcp", hostPort)
	if err != nil {
		if errors.Is(err, syscall.ECONNREFUSED) {
			p.Outcome = FaceNotServed
			p.Detail = note + "connection refused (no listener)"
			return p, nil
		}
		p.Outcome = FaceUnknown
		p.Detail = note + fmt.Sprintf("dial did not decide: %v", err)
		return p, nil
	}
	conn.Close()

	// HTTP 取回(transport 用独立拨号地址,不认环境代理——门面证据不
	// 走可被环境改变的路)。
	client := &http.Client{
		Transport: &http.Transport{DialContext: d.DialContext, Proxy: nil},
		Timeout:   faceFetchBudget,
	}
	url := fmt.Sprintf("http://%s/upnp/description.xml", hostPort)
	req, rerr := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if rerr != nil {
		return FaceProbe{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("gerbera face probe: request build cannot fail for a pinned shape: %v", rerr))
	}
	resp, err := client.Do(req)
	if err != nil {
		p.Outcome = FaceUnknown
		p.Detail = note + fmt.Sprintf("description fetch did not decide: %v", err)
		return p, nil
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		p.Outcome = FaceNotServed
		p.Detail = note + fmt.Sprintf("description fetch answered HTTP %d (the port serves something else or nothing)", resp.StatusCode)
		return p, nil
	}
	text, rerr := readBounded(resp.Body, faceMaxBody)
	if rerr != nil {
		if errors.Is(rerr, errBodyOverBudget) {
			p.Outcome = FaceNotServed
			p.Detail = note + "description body exceeds the evidence budget"
			return p, nil
		}
		p.Outcome = FaceUnknown
		p.Detail = note + fmt.Sprintf("description body unreadable: %v", rerr)
		return p, nil
	}
	name := reFriendlyName.FindStringSubmatch(text)
	udn := reUDN.FindStringSubmatch(text)
	if name == nil || udn == nil {
		p.Outcome = FaceNotServed
		p.Detail = note + "the answer carries no friendlyName/UDN: the port serves something else"
		return p, nil
	}
	p.ObservedFriendlyName, p.ObservedUDN = name[1], udn[1]
	if p.ObservedFriendlyName != wantFriendlyName || p.ObservedUDN != wantUDN {
		p.Outcome = FaceNotServed
		p.Detail = note + fmt.Sprintf("face identity mismatch (observed friendlyName %q UDN %q, declared friendlyName %q UDN %q): the port serves a different instance",
			p.ObservedFriendlyName, p.ObservedUDN, wantFriendlyName, wantUDN)
		return p, nil
	}
	p.Outcome = FaceServed
	p.Detail = note + "description.xml answered with the declared friendly name and UDN"
	return p, nil
}

// primaryIPv4 返回主出接口的 IPv4 地址(UDP 拨号到 SSDP 组播组只取本地
// 端点,不发包;路由不可达 = 空串,调用方退回环)。
func primaryIPv4() string {
	conn, err := net.Dial("udp4", "239.255.255.250:1900")
	if err != nil {
		return ""
	}
	defer conn.Close()
	addr := conn.LocalAddr().(*net.UDPAddr)
	if addr.IP == nil || addr.IP.IsLoopback() || addr.IP.To4() == nil {
		return ""
	}
	return addr.IP.String()
}

// errBodyOverBudget:描述体超出证据预算(确证非本面形状)。
var errBodyOverBudget = errors.New("description body exceeds the evidence budget")

// readBounded 读取至多 max 字节;超出预算返回 errBodyOverBudget。
func readBounded(r io.Reader, max int) (string, error) {
	buf, err := io.ReadAll(io.LimitReader(r, int64(max)+1))
	if err != nil {
		return "", err
	}
	if len(buf) > max {
		return "", errBodyOverBudget
	}
	return string(buf), nil
}
