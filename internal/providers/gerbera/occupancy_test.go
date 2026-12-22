package gerbera

// 占用观察的钉测(naslo-lim.7;原则 9:解析面对真实 ss 输出钉死)。
// 样本:本宿主实跑 ss(iproute2)逐字节固化在 testdata/;合成行覆盖
// 表头两形状、无归属行、v6、netlink 撞车、不可读行。

import (
	"context"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

//go:embed testdata/ss-udp-real.txt
var realUDP []byte

//go:embed testdata/ss-tcp-real.txt
var realTCP []byte

func TestParseRealSSSamples(t *testing.T) {
	occ, err := ObserveOccupancy(context.Background(), func(ctx context.Context, args []string) (string, error) {
		if len(args) == 1 && args[0] == "-lunp" {
			return string(realUDP), nil
		}
		if len(args) == 1 && args[0] == "-lnp" {
			return string(realTCP), nil
		}
		return "", fmt.Errorf("unexpected args %v", args)
	}, 49494)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	// 真实样本(2026-10-07 本宿主):UDP 侧无 1900 占用,无不可读行
	// (断言随宿主状态漂移的脆弱性——重建样本时同步改断言;样本本身
	// 是钉死物,不入会话)。
	if occ.UDPOccupied {
		t.Fatalf("the real udp sample carries no :1900 row, got %+v", occ)
	}
	if occ.UnreadableRows != 0 {
		t.Fatalf("the real samples must parse clean, %d unreadable rows", occ.UnreadableRows)
	}
	if occ.TCPOccupied {
		t.Fatalf("the real tcp sample carries no :49494 row, got %+v", occ)
	}
}

func TestParseSSHoldsAndShapes(t *testing.T) {
	udp := strings.Join([]string{
		"State  Recv-Q Send-Q                Local Address:Port  Peer Address:PortProcess",
		`UNCONN 0      0                           0.0.0.0:1900       0.0.0.0:*    users:(("python3",pid=3152273,fd=3))`,
		"UNCONN 0      0                           0.0.0.0:39001      0.0.0.0:*    users:((\"condor_schedd\",pid=625601,fd=11))",
		"UNCONN 0      0                                  [::]:1900          [::]:*",
	}, "\n")
	tcp := strings.Join([]string{
		"Netid State  Recv-Q   Send-Q           Local Address:Port        Peer Address:PortProcess",
		`tcp   LISTEN 0        128                     10.0.0.172:49494         0.0.0.0:*    users:(("gerbera",pid=42,fd=7))`,
		"tcp   LISTEN 0        128                            [::]:49494              [::]:*",
		// netlink 行(实测形状):本地「端口」是 netlink pid,可能撞 inet
		// 端口数字(0:1900)——必须跳过,不算不可读。
		"nl    UNCONN 0        0                              0:1900                  *",
		// 不可读行(不合两种已知形状):如实计数。
		"garbage line without shape",
	}, "\n")
	var occ Occupancy
	parseSS(udp, func(local, holder string, readable bool) {
		if !readable {
			occ.UnreadableRows++
			return
		}
		if strings.HasSuffix(local, ":1900") {
			occ.UDPOccupied = true
			if holder != "" {
				occ.UDPHolders = append(occ.UDPHolders, holder)
			}
		}
	})
	parseSS(tcp, func(local, holder string, readable bool) {
		if !readable {
			occ.UnreadableRows++
			return
		}
		if strings.HasSuffix(local, ":49494") {
			occ.TCPOccupied = true
			if holder != "" {
				occ.TCPHolders = append(occ.TCPHolders, holder)
			}
		}
	})
	if !occ.UDPOccupied || len(occ.UDPHolders) != 1 || !strings.Contains(occ.UDPHolders[0], "python3") {
		t.Fatalf("udp parse drifted: %+v", occ)
	}
	// v6 无归属行:occupied 为真,归属如实缺席(测试侧不填)。
	if !occ.TCPOccupied || len(occ.TCPHolders) != 1 {
		t.Fatalf("tcp parse drifted: %+v", occ)
	}
	// netlink 撞车行被跳过;唯一的不可读行是合成 garbage。
	if occ.UnreadableRows != 1 {
		t.Fatalf("unreadable rows = %d, want 1 (the nl row is a known non-inet shape, not unreadable)", occ.UnreadableRows)
	}
}

func TestOccupancyDeployBlock(t *testing.T) {
	// TCP 占用 = typed RESOURCE_CONFLICT(libupnp 静默漂移端口的实测语义)。
	err := (Occupancy{TCPOccupied: true, TCPHolders: []string{`"python3",pid=3158966,fd=3`}}).DeployBlock()
	if !errs.Is(err, instance.CodeResourceConflict) {
		t.Fatalf("an occupied tcp port must be a typed conflict, got %v", err)
	}
	if !strings.Contains(err.Error(), "Bound to 49495") {
		t.Fatal("the refusal must carry the pinned backend evidence")
	}
	// UDP 1900 占用不是冲突(协作共存合法且不可区分;结算在门面观察)。
	if err := (Occupancy{UDPOccupied: true, UDPHolders: []string{"unattributed"}}).DeployBlock(); err != nil {
		t.Fatalf("an occupied ssdp port must not block the deploy, got %v", err)
	}
	if err := (Occupancy{}).DeployBlock(); err != nil {
		t.Fatalf("a free port must not block, got %v", err)
	}
}

func TestObserveOccupancyEvidenceMissing(t *testing.T) {
	// ss 不可用 = 证据没赚到,typed 上抛(绝不按「无占用」放行)。
	_, err := ObserveOccupancy(context.Background(), func(ctx context.Context, args []string) (string, error) {
		return "", errors.New("no ss class")
	}, 49494)
	if err == nil {
		t.Fatal("a failed ss leg must be refused, not folded into an all-clear")
	}
}
