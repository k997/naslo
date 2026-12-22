package gerbera

// occupancy.go — 真实端口占用观察(naslo-lim.7 验收:端口冲突按真实占用
// 判定,实测 ss 而非臆测;architecture.md §5.2「冲突按实际 listen
// address/port……检查现有占用及本次拟增加的占用」)。
//
// 实测钉死(原则 9,2026-10-07 本宿主 ss(iproute2)实跑,样本逐字固化
// 在 testdata/ss-*.txt,解析面逐行钉死):
//   - `ss -lunp`(UDP 监听)现代形状:表头含 Netid 列,行形
//     「UNCONN 0 0 0.0.0.0:1900 0.0.0.0:* users:(("python3",pid=…))」;
//     无进程归属的行(权限/命名空间)如实无 users 尾段。
//   - `ss -lnp`(TCP 监听)行形「tcp LISTEN 0 128 10.0.0.172:49494
//     0.0.0.0:* users:(("python3",pid=…))」;v6 地址在 [ ] 内。
//   - 旧版 ss 无 Netid 列(「State Recv-Q Send-Q Local …」):解析面按
//     「先跳过至多两个非整数词,随后两个整数(Recv-Q/Send-Q),下一个
//     词是本地地址:端口」两种形状通吃;连这个形状都不合的行 = 不可读,
//     如实计数,不静默丢弃(证据没赚到不是负证据)。
//
// 判定(后端真实语义,doc.go 实测段):
//   - TCP 声明端口的外部占用 = 确定性冲突(typed RESOURCE_CONFLICT,
//     部署闸拒绝):libupnp 被占时会静默漂移端口("Bound to 49495,
//     requested: 49494" 逐字)——声明端口永远不服务,部署前的占用核查
//     是唯一诚实的闸。TCP 监听是排他语义,占用即可判定。
//   - UDP 1900(SSDP 组播)的外部占用 = 观察事实、不是冲突:协作
//     (reuseaddr)占用者共存合法(实测),非协作占用者阻塞(实测
//     UPNP_E_SOCKET_BIND 重试循环);ss 不暴露 reuseaddr,两种占用者
//     从占用表不可区分——绝不臆测判定,结算交给部署后的门面观察。
//
// 调用 ss 经命令类(obs 类,commands.go;只读、CancelSafe)。运行器经
// 注入缝(测试脚本化输出;生产 = executil.Run)。

import (
	"context"
	"fmt"
	"strconv"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/instance"
)

// ssPort 是 SSDP 组播端口(UPnP DeviceArchitecture 2.0 钉死;实测本包的
// 观察目标)。
const ssPort = 1900

// Occupancy 是一轮端口占用观察的事实。
type Occupancy struct {
	// UDPOccupied:UDP 1900 至少一行占用(含归属则记 holder)。
	UDPOccupied bool `json:"udpOccupied"`
	// UDPHolders 是 1900 行的归属摘录(不可归属的行计「unattributed」)。
	UDPHolders []string `json:"udpHolders,omitempty"`
	// TCPOccupied:声明端口至少一行监听(部署前 = 外部占用;部署后 =
	// 本实例的门面,冲突判定不适用)。
	TCPOccupied bool     `json:"tcpOccupied"`
	TCPHolders  []string `json:"tcpHolders,omitempty"`
	// UnreadableRows 是不符合已知形状的行数(证据没赚到,如实计数)。
	UnreadableRows int `json:"unreadableRows,omitempty"`
}

// SSRunner 是占用观察的执行缝(导出;装配传 ProductionSS,测试脚本化)。
type SSRunner func(ctx context.Context, args []string) (string, error)

// ssRunner 是占用观察的执行缝(包内别名,判定面统一走导出类型)。
type ssRunner = SSRunner

// ProductionSS 是占用观察的生产形状(只读 ss 类;类未注册 = typed 诚实
// 缺席, ObserveOccupancy 按「看不全」上抛)。
func ProductionSS(ctx context.Context, args []string) (string, error) {
	class := ClassSSTCP
	if len(args) > 0 && args[0] == "-lunp" {
		class = ClassSSUDP
	}
	res, err := executil.Run(ctx, class, args, nil)
	if err != nil {
		return "", err
	}
	return string(res.Stdout), nil
}

// ObserveOccupancy 跑一轮真实占用观察:UDP 1900(ss -lunp)与声明端口
// (ss -lnp)。ss 不可用(类未注册/命令失败)= 证据没赚到,typed 上抛
// ——占用事实缺席时调用方按「看不全」处理,不按「无占用」放行(诚实
// 降级;fail-closed 的部署闸在 deploy.go)。
func ObserveOccupancy(ctx context.Context, run ssRunner, port int) (Occupancy, error) {
	udpOut, err := run(ctx, []string{"-lunp"})
	if err != nil {
		return Occupancy{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("gerbera occupancy: the ss (udp) leg did not answer: %v", err))
	}
	tcpOut, err := run(ctx, []string{"-lnp"})
	if err != nil {
		return Occupancy{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("gerbera occupancy: the ss (tcp) leg did not answer: %v", err))
	}
	occ := Occupancy{}
	parseSS(udpOut, func(local, holder string, readable bool) {
		if !readable {
			occ.UnreadableRows++
			return
		}
		if !strings.HasSuffix(local, ":"+strconv.Itoa(ssPort)) {
			return
		}
		occ.UDPOccupied = true
		if holder == "" {
			holder = "unattributed"
		}
		occ.UDPHolders = append(occ.UDPHolders, holder)
	})
	parseSS(tcpOut, func(local, holder string, readable bool) {
		if !readable {
			occ.UnreadableRows++
			return
		}
		if !strings.HasSuffix(local, ":"+strconv.Itoa(port)) {
			return
		}
		occ.TCPOccupied = true
		if holder == "" {
			holder = "unattributed"
		}
		occ.TCPHolders = append(occ.TCPHolders, holder)
	})
	return occ, nil
}

// DeployBlock 返回部署闸的判定:声明端口被外部监听 = typed
// RESOURCE_CONFLICT(libupnp 静默漂移端口的实测语义,doc.go)。UDP 1900
// 的占用不是冲突(协作共存合法且不可区分,结算在门面观察)。
func (o Occupancy) DeployBlock() error {
	if !o.TCPOccupied {
		return nil
	}
	holders := o.TCPHolders
	if len(holders) > 3 {
		holders = append(holders[:3], fmt.Sprintf("…(+%d more)", len(o.TCPHolders)-3))
	}
	return errs.E(instance.CodeResourceConflict,
		fmt.Sprintf("gerbera deploy: the declared port is already listened on (%s); libupnp would silently drift to another port (pinned live on 2.5.0: \"Bound to 49495, requested: 49494\"), so the deployment is refused — free the port or declare another one",
			strings.Join(holders, ", ")),
		"reason", string(instance.ConflictListenOverlap))
}

// parseSS 逐行解析一份 ss 监听输出,对每个可读行回调 (本地地址:端口,
// 归属摘录)。行形(实测两种):现代带 Netid 列(至多两个非整数头词)与
// 旧版无 Netid(一个非整数头词);其后恒为 Recv-Q/Send-Q 两个整数、本地
// 地址:端口、对端;尾段 users:((...)) 为归属(缺席如实传空)。
// 已知非 IP 监听族显式跳过(实测 `-lnp` 混杂:nl=netlink、u_*=unix、
// p_*=packet、icmp6;netlink 行的本地「端口」是 nl pid,可能与 inet 端口
// 数字撞车 0:1900——不算不可读,已知形状已知非目标)。mptcp 监听与 tcp
// 同占端口空间,照读。不合已知形状的行如实计数(证据没赚到不是负证据)。
func parseSS(out string, fn func(local, holder string, readable bool)) {
	for _, line := range strings.Split(out, "\n") {
		line = strings.TrimRight(line, " \t\r")
		if line == "" {
			continue
		}
		fields := strings.Fields(line)
		if len(fields) > 0 && nonInetFamily(fields[0]) {
			continue
		}
		if strings.Contains(line, "Netid") && strings.Contains(line, "Local") {
			continue // 表头(现代形状)。
		}
		if strings.HasPrefix(line, "State") {
			continue // 表头(新旧形状)。
		}
		local, holder, ok := parseSSRow(line)
		fn(local, holder, ok)
	}
}

// nonInetFamily 判 ss 的第一列是否为非 IP 监听族(实测样本的封闭清单;
// 前缀族按前缀判,字面族按字面判)。
func nonInetFamily(netid string) bool {
	switch {
	case netid == "nl" || netid == "icmp" || netid == "icmp6":
		return true
	case strings.HasPrefix(netid, "u_"), strings.HasPrefix(netid, "p_"):
		return true
	}
	return false
}

// parseSSRow 解析单行:先跳过至多两个非整数词(Netid/State),随后必须
// 是两个整数(Recv-Q/Send-Q),下一个词是本地地址:端口;users:((...))
// 段提取归属。不合形状 → ok=false(不可读行,不猜测)。
func parseSSRow(line string) (local, holder string, ok bool) {
	toks := strings.Fields(line)
	i := 0
	for skipped := 0; i < len(toks) && skipped < 2; skipped++ {
		if _, err := strconv.Atoi(toks[i]); err != nil {
			i++
			continue
		}
		break
	}
	if i+2 >= len(toks) {
		return "", "", false
	}
	rq, err1 := strconv.Atoi(toks[i])
	sq, err2 := strconv.Atoi(toks[i+1])
	if err1 != nil || err2 != nil || rq < 0 || sq < 0 {
		return "", "", false
	}
	local = toks[i+2]
	if !strings.Contains(local, ":") {
		return "", "", false
	}
	if u := strings.Index(line, "users:(("); u >= 0 {
		holder = excerptSSHolder(line[u:])
	}
	return local, holder, true
}

// excerptSSHolder 从 users:((("python3",pid=3152273,fd=3))) 摘出可读
// 归属("python3",pid=3152273);多进程行如实截断摘录(证据摘录不是
// 全量记账)。
func excerptSSHolder(seg string) string {
	end := strings.Index(seg, "))")
	if end >= 0 {
		seg = seg[:end]
	}
	seg = strings.TrimPrefix(seg, "users:((")
	if len(seg) > 120 {
		seg = seg[:120]
	}
	return seg
}
