package hw

// 接线状态(2026-10-19 更新):ObserveListeners 已有生产消费者——helper 的
// nvmet/targetcli 端口占用判定(naslo-4y00,替代 bind 试探);ObserveTCPListeners
// 仍零生产消费者;lim.3(真实资源冲突检测)接线时继续按"二取一,不留双实现"
// 裁决 providers/instance 的监听矩阵与本面。

// 服务监听观察：/proc/net/tcp 与 /proc/net/tcp6 的监听套接字解析
// （复用旧仓 smb prober.go 的按端口面孔与 legacyobserve.go 的全表面孔，
// 同一行纪律：十六进制地址按 32 位字反转，地址宽度证明地址族，uid 列
// 随行携带——没有该列的行不携带属主事实，绝不猜属主）。
//
// 边界纪律：只读 procfs、固定表、无调用方提供路径；行界内截断的表如实
// 报告为 PARTIAL，绝不把静默缩小的观察假装成完整。

import (
	"context"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"os"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// /proc/net 的地址族常量。本包自己的词汇（platform 不 import domain），
// 值与旧仓 sharing 域的常量一致以便逐字对照测试。
const (
	FamilyIPv4 = "IPV4"
	FamilyIPv6 = "IPV6"
)

// Listener 是一个 LISTEN 态 TCP 套接字的观察事实。
type Listener struct {
	// Family 是地址族（FamilyIPv4 / FamilyIPv6）。
	Family string `json:"family"`
	// Address 是解码后的监听地址（如 "127.0.0.1"、"::"）。
	Address string `json:"address"`
	Port    int    `json:"port"`
	// OwnerUID 是套接字属主的 uid 列原文。表没有该列时为空——
	// "不可归属"如实表达，绝不猜属主。
	OwnerUID string `json:"ownerUid,omitempty"`
	// Source 是该事实来自的表（/proc/net/tcp 等）。
	Source string `json:"source,omitempty"`
}

// maxListenerScanRows 是一次全表扫描的每表结构界（超限如实报告不完整，
// 绝不截断后证明无人持有）。触界把扫描降级为 PARTIAL。
const maxListenerScanRows = 8192

// ListenerScan 是一次全表监听套接字枚举：原始事实 + 扫描自身的覆盖陈述。
type ListenerScan struct {
	Coverage  Coverage   `json:"coverage"`
	Facts     []Listener `json:"facts,omitempty"`
	SourceErr []string   `json:"sourceErr,omitempty"`
}

// procNetTables 是受支持的两个 TCP 表（固定，无调用方提供的路径）。
var procNetTables = []struct {
	name   string
	family string
}{
	{"/proc/net/tcp", FamilyIPv4},
	{"/proc/net/tcp6", FamilyIPv6},
}

// ObserveListeners 读取一个端口上当前 LISTEN 的 TCP 套接字（按端口面孔）。
// tcp6 表缺席（内核无 IPv6）是合法缺席：该族没有监听者。其他读失败返回
// typed 错误——不可用的观察必须显式失败，绝不空枚举假装没人监听。
func (r *Real) ObserveListeners(ctx context.Context, port int) ([]Listener, error) {
	if port < 1 || port > 65535 {
		return nil, errs.E(errs.CodeSchemaInvalid, "port out of range",
			"port", fmt.Sprint(port))
	}
	read := r.readProcNet()
	_ = ctx // 读取是一次有界 procfs 直读；没有需要让位的阻塞等待
	var out []Listener
	for _, source := range procNetTables {
		raw, err := read(source.name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				// 该内核没有此表（如无 IPv6）：该族没有监听者。
				continue
			}
			return nil, errs.E(CodeProbeUnavailable,
				fmt.Sprintf("read %s: %v", source.name, err))
		}
		out = append(out, parseProcNetListeners(string(raw), source.family, port)...)
	}
	return out, nil
}

// ObserveTCPListeners 枚举全部 LISTEN 态 TCP 套接字（全表面孔，两个表、
// 所有端口）。覆盖逐源折叠：
//
//   - 可读且未截断的表覆盖其地址族；
//   - fs.ErrNotExist 的表是内核事实（该族在此内核没有套接字表）——
//     记为 note，不是错误；
//   - 其他读错误或行界截断是覆盖缺口；
//   - 每个源都有缺口 → FAILED；任一缺口 → PARTIAL；否则 FULL。
//
// 扫描永不返回 error：源缺口是覆盖事实（有值 | 覆盖降级），由消费方按
// Coverage 分级。
func (r *Real) ObserveTCPListeners(ctx context.Context) *ListenerScan {
	read := r.readProcNet()
	_ = ctx
	scan := &ListenerScan{Coverage: CoverageFull}
	sources, failed := 0, 0
	for _, source := range procNetTables {
		raw, err := read(source.name)
		if err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				scan.SourceErr = append(scan.SourceErr, fmt.Sprintf(
					"%s absent: this kernel has no %s socket table (nothing to observe for the family)",
					source.name, source.family))
				sources++
				continue
			}
			scan.SourceErr = append(scan.SourceErr,
				fmt.Sprintf("%s unreadable: %v", source.name, err))
			sources++
			failed++
			continue
		}
		sources++
		rows, truncated := parseAllProcNetListeners(string(raw), source.family, source.name)
		scan.Facts = append(scan.Facts, rows...)
		if truncated {
			scan.SourceErr = append(scan.SourceErr, fmt.Sprintf(
				"%s exceeded the %d-row scan bound: the table was not read to its end — the scan is honestly incomplete",
				source.name, maxListenerScanRows))
			scan.Coverage = CoveragePartial
		}
	}
	if failed > 0 {
		scan.Coverage = CoveragePartial
	}
	if sources > 0 && failed == sources {
		// 每个源都失败：无可判定集合。
		scan.Coverage = CoverageFailed
	}
	return scan
}

func (r *Real) readProcNet() func(string) ([]byte, error) {
	if r.ReadProcNet != nil {
		return r.ReadProcNet
	}
	return os.ReadFile
}

// parseProcNetListeners 解码一张 procfs tcp 表：LISTEN 态（0A）且端口匹配
// 的每个 local_address。表头之后的畸形行跳过（行是观察样本，单行坏不构成
// 源失败）。
func parseProcNetListeners(table, family string, port int) []Listener {
	var out []Listener
	for i, line := range strings.Split(table, "\n") {
		if i == 0 || strings.TrimSpace(line) == "" {
			continue // 表头
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		host, listenPort, found := strings.Cut(fields[1], ":")
		if !found {
			continue
		}
		p, err := strconv.ParseUint(listenPort, 16, 16)
		if err != nil || int(p) != port {
			continue
		}
		if fields[3] != "0A" { // TCP_LISTEN
			continue
		}
		addr, ok := procNetListener(family, host, port, fields)
		if !ok {
			continue
		}
		out = append(out, addr)
	}
	return out
}

// parseAllProcNetListeners 解码整张 procfs tcp 表：所有 LISTEN 态（0A）行、
// 不限端口，以 maxListenerScanRows 为界。行纪律与按端口解析器相同。
// truncated 报告触界。
func parseAllProcNetListeners(table, family, source string) (facts []Listener, truncated bool) {
	expectedWidth := 8
	if family == FamilyIPv6 {
		expectedWidth = 32
	}
	for i, line := range strings.Split(table, "\n") {
		if len(facts) == maxListenerScanRows {
			return facts, true
		}
		if i == 0 || strings.TrimSpace(line) == "" {
			continue // 表头
		}
		fields := strings.Fields(line)
		if len(fields) < 4 {
			continue
		}
		host, listenPort, found := strings.Cut(fields[1], ":")
		if !found || len(host) != expectedWidth {
			continue
		}
		p, err := strconv.ParseUint(listenPort, 16, 16)
		if err != nil {
			continue
		}
		if fields[3] != "0A" { // TCP_LISTEN
			continue
		}
		addr, ok := procNetListener(family, host, int(p), fields)
		if !ok {
			continue
		}
		addr.Source = source
		facts = append(facts, addr)
	}
	return facts, false
}

// procNetListener 汇装一行 LISTEN 记录：地址宽度必须证明地址族（8 个十六
// 进制字符属于 tcp，32 个属于 tcp6——宽度不符的行属于别的表）；uid 列
// （proc(5) 布局的索引 7）随行携带，没有该列的行不携带属主事实。
func procNetListener(family, host string, port int, fields []string) (Listener, bool) {
	expectedWidth := 8
	if family == FamilyIPv6 {
		expectedWidth = 32
	}
	if len(host) != expectedWidth {
		return Listener{}, false
	}
	addr := decodeProcNetAddress(host)
	if addr == "" {
		return Listener{}, false
	}
	var ownerUID string
	if len(fields) > 7 {
		ownerUID = fields[7]
	}
	return Listener{Family: family, Address: addr, Port: port, OwnerUID: ownerUID}, true
}

// decodeProcNetAddress 解码 procfs 十六进制地址：IPv4 一个小端 32 位字，
// IPv6 四个——net.IP 做规范解码。
func decodeProcNetAddress(hexAddr string) string {
	raw, err := hex.DecodeString(hexAddr)
	if err != nil {
		return ""
	}
	be := make([]byte, len(raw))
	for i := 0; i+4 <= len(raw); i += 4 {
		be[i], be[i+1], be[i+2], be[i+3] = raw[i+3], raw[i+2], raw[i+1], raw[i]
	}
	if len(be) != 4 && len(be) != 16 {
		return ""
	}
	return net.IP(be).String()
}
