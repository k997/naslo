package btrfs

// NewEffectsVia 的通道钉测(naslo-tr4p):创建效应与 filesystem show 收据
// 读回两腿都必须经注入的受控通道——生产身份直跑的 EACCES 伪因(n1fi 实
// 机钉死)从执行路径移除的前提是两条腿同通道;读回腿漏回进程内 executil
// 会让收据在非 root 身份下必 UNCERTAIN(show 设备行退化 MISSING,doc.go
// 实测形态)。

import (
	"context"
	"testing"

	storage "naslo/internal/domain/storage"
	"naslo/internal/executil"
)

// chanSpy 是 EffectChannel 的记录替身(按类返回脚本化结果)。
type chanSpy struct {
	results map[string]executil.Result
	classes []string
}

func (s *chanSpy) RunClass(_ context.Context, class string, _ []string) (executil.Result, error) {
	s.classes = append(s.classes, class)
	return s.results[class], nil
}

func TestNewEffectsViaRoutesBothLegsThroughChannel(t *testing.T) {
	const (
		member  = "/dev/disk/by-id/wwn-A"
		member2 = "/dev/disk/by-id/wwn-B"
	)
	mkfsOut := "btrfs-progs v6.14\nUUID:               4e29c7d9-5596-499b-87bf-96d058ffae28\n"
	showOut := "Label: 'none'  uuid: 4e29c7d9-5596-499b-87bf-96d058ffae28\n" +
		"\tTotal devices 2 FS bytes used 163840\n" +
		"\tdevid    1 size 536870912 used 129171456 path " + member + "\n" +
		"\tdevid    2 size 536870912 used 129171456 path " + member2 + "\n"
	spy := &chanSpy{results: map[string]executil.Result{
		ClassFSMkfs: {ExitCode: 0, Stdout: []byte(mkfsOut)},
		ClassFSShow: {ExitCode: 0, Stdout: []byte(showOut)},
	}}
	e := NewEffectsVia(spy)
	// 成员解析替身:成员引用与 show 设备行同锚(8:16),真实 stat 不搭。
	e.resolveMember = func(string) (string, error) { return "8:16", nil }
	receipt, err := e.CreateRedundant(context.Background(), storage.RedundantEffectRequest{
		Layout:  storage.LayoutBtrfsRAID1,
		Members: []string{member, member2},
	})
	if err != nil {
		t.Fatalf("CreateRedundant: %v", err)
	}
	if receipt.BackendIdentity != "4e29c7d9-5596-499b-87bf-96d058ffae28" {
		t.Fatalf("identity = %q, want the mkfs stdout UUID settled via the channel read-back", receipt.BackendIdentity)
	}
	if len(spy.classes) != 2 {
		t.Fatalf("channel calls = %v, want exactly the mkfs leg and the show read-back leg", spy.classes)
	}
	if spy.classes[0] != ClassFSMkfs || spy.classes[1] != ClassFSShow {
		t.Fatalf("channel calls = %v, want [%s %s] in order", spy.classes, ClassFSMkfs, ClassFSShow)
	}
}

// show 设备行的 MISSING 形态(doc.go 非 root 降级实测)在本通道下不会出
// 现:读回经通道以 root 执行——这里钉解析面对该形态的诚实(不冒充在场)
// 仍是既有语义,防通道化后回归。
func TestParseShowStillDistrustsMissingRows(t *testing.T) {
	raw := "Label: 'none'  uuid: u1\n\tTotal devices 1 FS bytes used 0\n" +
		"\tdevid    1 size 0 used 0 path /dev/sda2 MISSING\n"
	fss := ParseFilesystemShow(raw)
	if len(fss) != 1 || !fss[0].Incomplete() {
		t.Fatalf("parse = %+v, want the MISSING row pinned as incomplete", fss)
	}
	if len(fss[0].Devices) != 1 || !fss[0].Devices[0].Missing {
		t.Fatalf("devices = %+v, want the single missing row", fss[0].Devices)
	}
}
