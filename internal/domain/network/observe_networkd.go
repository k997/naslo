package network

// networkd 配置事实面:`networkctl status <link> --no-pager` 的解析
// (naslo-dz8.1 批 3 产品腿,observe.go 的 NetworkdSource)。
//
// 解析纪律(原则 9):纯函数,逐字节钉在真实样本上
// (testdata/networkctl-status-nas-a.txt 管理态 /
// networkctl-status-lo-unmanaged.txt 未管理态,nas-a 真机逐字节采集,
// 2026-10-08)。实机钉定的形状事实:
//   - 块头:`● <索引>: <链路名>`(● 是 U+25CF);
//   - 配置事实行:`Network File: <路径>`;未管理链路的观测词是 `n/a`
//     (lo 实采)——n/a 不进台账(链路无 networkd 配置可寻址);
//   - 台账值 = 生效 .network 文件的完整路径(naslo-t55k 实机重钉:
//     systemd 257.13 的 networkd 对 /run 常驻的 .network 不合并 /etc 侧
//     的 <name>.d drop-in——`networkctl cat` 的磁盘合成视图与装载器行为
//     分裂,2026-10-10 nas-a restart 钉死;drop-in 必须写在生效文件同
//     目录,故路径必须整条携带,只留 basename 会把写面钉死在错误的盘上)。
//
// 消费面:DHCP 写意图的预检显式检查本面(HaveNetworkd/NetworkdConfigs;
// 面缺席 = 源未实现(无 networkctl 宿主)或失败,fail-closed 拒绝——纪律
// 5/7)。匹配语义之外的行(Link File:/State:/日志行)按观察噪声跳过。

import (
	"strings"

	"naslo/internal/errs"
)

// parseNetworkdDHCP 扫生效 .network 文件文本的 DHCP= 标量词(naslo-ptcm
// G:回退词取自计划冻结时的观察台账,architecture.md §10)。systemd.network
// 的标量键后写胜、且 DHCP= 只在 [Network] 段有效——逐段跟踪,[Network]
// 段内的最后一个 DHCP= 赋值即生效词;其他段或段外的 DHCP= 是 networkd
// 不消费的形状,不取。无词 = ""(词条缺席 = 原文件不开 DHCP)。词值原样
// 携带,词表校验归消费面(frozenDHCPWord),解析不猜语义。
func parseNetworkdDHCP(raw string) string {
	word := ""
	section := ""
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimSpace(line)
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if strings.HasPrefix(line, "[") && strings.HasSuffix(line, "]") {
			section = line
			continue
		}
		if section != "[Network]" {
			continue
		}
		if w, ok := strings.CutPrefix(line, "DHCP="); ok {
			word = strings.TrimSpace(w)
		}
	}
	return word
}

// ParseNetworkctlStatus 解析 `networkctl status <link> --no-pager` 全文为
// 每链路(内核设备名)→ 生效 .network 文件完整路径的台账。未管理链路
// (Network File: n/a)不进台账;无当前块头的配置行 = typed 协议偏差
// (Terminal——重试永不自愈)。
func ParseNetworkctlStatus(raw string) (map[string]string, error) {
	out := map[string]string{}
	current := ""
	for _, line := range strings.Split(raw, "\n") {
		line = strings.TrimRight(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if strings.HasPrefix(trimmed, "●") {
			fields := strings.Fields(trimmed)
			// 块头词形:`● <索引>: <链路名>`(实采;索引带冒号)。
			if len(fields) < 3 || !strings.HasSuffix(fields[1], ":") {
				return nil, errs.E(CodeObservationMalformed,
					"network: networkctl status block header does not match the pinned format",
					"line", truncateForDetail(line))
			}
			current = fields[2]
			continue
		}
		if rest, ok := strings.CutPrefix(trimmed, "Network File:"); ok {
			if current == "" {
				return nil, errs.E(CodeObservationMalformed,
					"network: networkctl status carries a config-file line before any link block",
					"line", truncateForDetail(line))
			}
			p := strings.TrimSpace(rest)
			if p == "" || p == "n/a" {
				continue // 未管理链路:无配置文件可寻址,不进台账
			}
			out[current] = p
		}
		// 其余行(Link File:/State:/日志行等):观察噪声,跳过。
	}
	return out, nil
}
