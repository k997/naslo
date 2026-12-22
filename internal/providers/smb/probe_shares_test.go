package smb

// probeShares 启用面分支矩阵钉测(naslo-gyv2):清单在册性轴只约束声明
// 可见(browsable)的启用 share。隐藏 share(Visible=false,browsable=no)
// 不进 smbclient -L 实例清单(Samba 4.25 实机行为,probevertical_test.go
// 隐藏腿同钉)——树连接与读写往返成立即 Verified,不得因清单缺席钉确证
// 负;声明可见的启用 share 缺席清单仍是确证负。三段 smbclient 通道走
// probe.go 注入缝脚本化(与 Control 的 seam 字段同姿势),不需要真 smbd;
// 真后端的两轴证据由竖切单独证明。

import (
	"context"
	"fmt"
	"os"
	"strings"
	"testing"
)

// admitInventory 脚本一段「树连接全放行、读写往返全过」的实例面:enum
// 只回报 inventory 里的名字(-g 行小写在册集,真实后端恒有 IPC$ 等条目,
// 故缺席腿用无关条目保持形状);rw 按验证往返语义造 readback 文件、删除
// 后如实报缺席。
func admitInventory(t *testing.T, inventory []string) {
	t.Helper()
	listed := map[string]bool{}
	for _, n := range inventory {
		listed[strings.ToLower(n)] = true
	}
	deleted := map[string]bool{}
	oldEnum, oldList, oldRW := probeEnumShares, probeClientList, probeClientRW
	probeEnumShares = func(context.Context, Spec, *AccessCredentials) (map[string]bool, string, bool) {
		return listed, fmt.Sprintf("share inventory enumerated (%d entries)", len(listed)), true
	}
	probeClientList = func(context.Context, Spec, *AccessCredentials, string) (string, error) {
		return "block listing", nil // 树连接放行
	}
	probeClientRW = func(_ context.Context, _ Spec, _ *AccessCredentials, _ string, op, localPath, remoteName string) (string, error) {
		switch op {
		case "put":
			return "", nil
		case "get":
			if deleted[remoteName] {
				// 删除后的缺席复核:exit≠0 + 线上 OBJECT_NAME_NOT_FOUND。
				return "NT_STATUS_OBJECT_NAME_NOT_FOUND", fmt.Errorf("smbclient exited 1")
			}
			// 读回往返:按唯一验证名重建载荷(与 verifyShareReadWrite 的
			// payload 逐字节同构)。
			payload := "naslo SMB access verification " + strings.TrimPrefix(remoteName, "naslo-verify-")
			if err := os.WriteFile(localPath, []byte(payload), 0o600); err != nil {
				t.Errorf("scripted read-back write: %v", err)
			}
			return "", nil
		case "del":
			deleted[remoteName] = true
			return "", nil
		default:
			t.Fatalf("scripted backend received an unexpected operation %q", op)
			return "", nil
		}
	}
	t.Cleanup(func() {
		probeEnumShares, probeClientList, probeClientRW = oldEnum, oldList, oldRW
	})
}

func TestProbeSharesInventoryAxisAppliesOnlyToVisibleShares(t *testing.T) {
	creds := &AccessCredentials{Username: "naslo-probe", Password: []byte("单元-矩阵-42")}
	spec := Spec{Address: "127.0.0.1", Port: 44445, ConfigPath: "/tmp/naslo-probe-matrix.conf"}

	cases := []struct {
		name       string
		visible    bool
		inventory  []string // smbclient -L 实例清单回报的无关条目
		enumOK     bool
		want       AccessOutcome
		wantDetail string // 要求出现在逐 share Detail 里的证据词(空 = 不查)
	}{
		{
			// naslo-gyv2 修复臂:隐藏 share 缺席清单是 browsable=no 的应有
			// 行为,不是访问面差异——树连接+读写往返成立必须 Verified。
			name:    "hidden share absent from inventory verifies via tree connect and round trip",
			visible: false, inventory: []string{"ipc$"}, enumOK: true,
			want: AccessVerified,
		},
		{
			name:    "visible share absent from inventory stays a proven negative",
			visible: true, inventory: []string{"ipc$"}, enumOK: true,
			want:       AccessNotVerified,
			wantDetail: "absent from the instance's share inventory",
		},
		{
			name:    "hidden share present in inventory verifies via round trip",
			visible: false, inventory: []string{"ipc$", "media"}, enumOK: true,
			want: AccessVerified,
		},
		{
			name:    "visible share present in inventory verifies via round trip",
			visible: true, inventory: []string{"ipc$", "media"}, enumOK: true,
			want: AccessVerified,
		},
		{
			// 两轴互不冒充的既有契约:列举通道失败不阻断逐 share 实连,
			// 隐藏 share 的结论由读写往返独立裁定。
			name:    "hidden share verifies on the round trip when enumeration is unavailable",
			visible: false, inventory: nil, enumOK: false,
			want: AccessVerified,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			admitInventory(t, tc.inventory)
			if !tc.enumOK {
				// 列举通道失败:enum 缝改答失败形态(enumOK=false)。
				probeEnumShares = func(context.Context, Spec, *AccessCredentials) (map[string]bool, string, bool) {
					return nil, "smbclient -L exited 1: NT_STATUS_UNSIMULATED", false
				}
			}
			in := RenderInput{Shares: []ShareSpec{{Name: "media", Path: "/srv/nas/media", Visible: tc.visible, ACLMode: ACLNative}}}
			res := probeShares(context.Background(), spec, in, creds)
			if res.Outcome != tc.want {
				t.Fatalf("access outcome = %q (%s), want %q", res.Outcome, res.Detail, tc.want)
			}
			if len(res.Shares) != 1 {
				t.Fatalf("the declared face must be exercised per share, got %+v", res.Shares)
			}
			item := res.Shares[0]
			if item.Outcome != tc.want {
				t.Fatalf("share %q outcome = %q (%s), want %q", item.Share, item.Outcome, item.Detail, tc.want)
			}
			if tc.wantDetail != "" && !strings.Contains(item.Detail, tc.wantDetail) {
				t.Fatalf("share %q detail %q must carry the inventory-absence evidence (%q)", item.Share, item.Detail, tc.wantDetail)
			}
			if tc.want == AccessVerified && !strings.Contains(item.Detail, "round-trip matched") {
				t.Fatalf("a Verified hidden share must earn it on the read/write round trip, detail = %q", item.Detail)
			}
		})
	}
}
