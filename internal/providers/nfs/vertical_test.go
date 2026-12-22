package nfs

// 真二进制竖切(naslo-0t4.4;形状照 smb vertical_test.go 裁剪)。全部腿打
// 真命令类:
//
//	渲染 → 片段落盘(备份/读回复核)→ exportfs -ra(装载)→ showmount
//	枚举 → 三链观察 → 片段 digest 全等 → 手改漂移 → 回写复现。
//
// 本机实测钉死(nfs-utils 3.1.1,2026-10-05 探测记录):
//   - /usr/sbin/exportfs、/usr/sbin/showmount 在位(LookPath 命中,类注册);
//   - 非 root 的 `exportfs -ra`:exit 1,stderr
//     "exportfs: could not open /var/lib/nfs/.etab.lock for locking:
//     errno 13 (Permission denied)"——装载腿是 root 域;
//   - 非 root 的 `exportfs -v`:stderr 打印同一个锁错误,但 exit 0——
//     exit code 永不单独作数,本包不经 -v 取证据;
//   - `showmount -e 127.0.0.1`(无 rpcbind):exit 1,stderr
//     "clnt_create: RPC: Unable to receive"——本机构建不带 errno 注,
//     无 errno 111 → Unknown(naslo-ptcm E:不可判定 ≠ 确证负;带注
//     构建的 errno 111/113 分诊钉测在 observer_test.go 样本矩阵);
//   - `showmount localhost`(无 rpcbind):exit 1,"RPC: Timed out"——
//     不可判定(Unknown)。负证据分诊按 stderr 内容,见 observer.go。
//
// root 全栈腿(rpcbind + rpc.nfsd + rpc.mountd 起服后 Apply → serving)
// 需要 euid 0 且 NFS 服务栈在位:非 root 宿主显式 t.Skip 登记原因(f7k.3
// euid=0 skip 先例)。非 root 宿主上能验的腿:渲染→写→读回复核→装载腿
// 确证失败→观察三链(L1 确证负/L2 确证负/L3 全等)→ provably-dead 回执
// ——这已经是真实管线竖切,只是 serving 极如实缺席。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/executil"
)

func requireClass(t *testing.T, class string) {
	t.Helper()
	if _, ok := executil.Lookup(class); !ok {
		t.Skipf("command class %q is not registered (binary absent on this host); the seam-level coverage runs in commands_test.go/control_test.go regardless", class)
	}
}

func verticalInput() RenderInput {
	return RenderInput{
		InstanceUID: verticalUID,
		Exports: []ExportSpec{{
			Path: "/srv/nas/vertical",
			Clients: []ClientSpec{
				{Pattern: "192.168.77.0/24"},
				{Pattern: "10.0.0.9", ReadOnly: true},
			},
		}},
	}
}

// verticalUID 是竖切钉测的固定实例 UID(pin- 前缀 + 22 字符;渲染标记
// 携带的身份半边)。
const verticalUID = "pin-vertical00000000000000"

// TestVerticalApplyPipelineNonRoot:非 root 宿主上的真实管线竖切——渲染
// → 片段落盘 → 读回复核 → 真实 exportfs 装载腿(root 域,确证失败)→
// 真实 showmount 观察腿 → provably-dead 三态回执。
func TestVerticalApplyPipelineNonRoot(t *testing.T) {
	requireClass(t, ClassExportfsReload)
	requireClass(t, ClassShowmountQuery)
	if os.Geteuid() == 0 {
		t.Skip("on a root host the reload leg succeeds and this pin would mislead; the root full-stack leg is TestVerticalApplyFullStack")
	}

	root := t.TempDir()
	spec := Spec{
		FragmentPath: filepath.Join(root, "naslo.exports"),
		Address:      "127.0.0.1",
	}
	ctl := NewControl()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()

	receipt, err := ctl.Apply(ctx, spec, verticalInput(), "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	// 非 root:装载腿确证失败(exit 1,etab 锁)→ provably-dead。
	if receipt.State != StateProvablyDead {
		t.Fatalf("receipt = %+v, want provably-dead (non-root exportfs is root-gated)", receipt)
	}
	if receipt.Err == nil || !strings.Contains(receipt.Err.Error(), "exited 1") {
		t.Fatalf("receipt.Err = %v, want the observed exportfs exit 1", receipt.Err)
	}
	// 三链逐轴:片段文件身份全等(L3),L1 表询问通道损坏(非 root 的
	// exportfs -v exit 0 却打 etab 锁错误 → Unknown,不是确证负),服务
	// 面确证负(L2,本机无 rpcbind)。
	obs := receipt.Observation
	if obs.Rendered.Outcome != RenderedMatch {
		t.Fatalf("L3 = %s (%s), want Match (the written fragment is the rendered generation)", obs.Rendered.Outcome, obs.Rendered.Diagnosis)
	}
	if obs.Loaded.Outcome != ExportListUnknown {
		t.Fatalf("L1 = %s (%s), want Unknown (non-root exportfs -v prints the etab-lock diagnostic)", obs.Loaded.Outcome, obs.Loaded.Detail)
	}
	if obs.Served.Outcome != NotServed && obs.Served.Outcome != ServedUnknown {
		t.Fatalf("L2 = %s (%s), want NotServed (no rpcbind) or Unknown", obs.Served.Outcome, obs.Served.Detail)
	}
}

// TestVerticalNegativeArmsPinned:本机 nfs-utils 的真实负行为钉测——
// exportfs -ra 非 root exit 1;exportfs -v 非 root exit 0 却打锁错误
// (L1 分诊 Unknown 的实机依据);showmount 无 rpcbind 的分诊映射。若宿主
// 环境变化(起了 NFS 栈 / 装了 rpcbind),对应臂显式 skip,不误报。
func TestVerticalNegativeArmsPinned(t *testing.T) {
	requireClass(t, ClassExportfsReload)
	requireClass(t, ClassShowmountQuery)
	ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
	defer cancel()

	ack, err := ReloadExports(ctx)
	if os.Geteuid() == 0 {
		t.Skip("exportfs is root-gated on this host profile; the non-root exit-1 pin is the point of this test")
	}
	if err != nil {
		t.Fatalf("reload channel: %v", err)
	}
	if ack.Acked || !strings.Contains(ack.Detail, "Permission denied") {
		t.Fatalf("non-root exportfs -ra = %+v, want a refused ack with the etab-lock denial", ack)
	}

	// L1 只读腿的实机依据:非 root 的 -v exit 0 + stderr 锁错误 → 通道
	// 损坏 Unknown(exit code 永不单独作数)。
	l1, err := ListLoadedTable(ctx, []string{"/naslo-vertical"})
	if err != nil {
		t.Fatalf("list channel: %v", err)
	}
	if l1.Outcome != ExportListUnknown || !strings.Contains(l1.Detail, "Permission denied") {
		t.Fatalf("non-root exportfs -v = %+v, want Unknown with the etab-lock denial", l1)
	}

	l2, err := QueryExports(ctx, "127.0.0.1")
	if err != nil {
		t.Fatalf("probe channel: %v", err)
	}
	switch l2.Outcome {
	case NotServed:
		// 带注构建(errno 111 / Program not registered):确证负。
	case ServedUnknown:
		// 本机构建词形 "clnt_create: RPC: Unable to receive" 不带 errno
		// 注——无 errno 111 不结算确证负(naslo-ptcm E:不可判定 ≠ 确
		// 证负),诚实 Unknown。
	case Served:
		t.Skip("an NFS service answers on this host now; the negative-arm pin is N/A")
	default:
		t.Fatalf("showmount against 127.0.0.1 = %+v, want NotServed or Unknown on a host without rpcbind", l2)
	}
}

// TestVerticalFragmentDigestDriftAndRestore:文件级证据腿(无需 root)——
// 手改管理值 → L3 漂移;回写渲染产物 → digest 复现(观察机制可复算)。
func TestVerticalFragmentDigestDriftAndRestore(t *testing.T) {
	root := t.TempDir()
	spec := Spec{FragmentPath: filepath.Join(root, "naslo.exports"), Address: "127.0.0.1"}
	art, err := Render(verticalInput())
	if err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(spec.FragmentPath, []byte(art.Body), 0o600); err != nil {
		t.Fatal(err)
	}

	// 手改管理值(客户端 pattern 改一字符)→ 漂移。
	handEdited := strings.Replace(art.Body, "192.168.77.0/24", "192.168.77.0/28", 1)
	if err := os.WriteFile(spec.FragmentPath, []byte(handEdited), 0o600); err != nil {
		t.Fatal(err)
	}
	fragment, err := os.ReadFile(spec.FragmentPath)
	if err != nil {
		t.Fatal(err)
	}
	r, err := CompareRendered(verticalInput(), fragment)
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != RenderedDrift || !strings.Contains(r.Diagnosis, "changed managed entries") {
		t.Fatalf("hand-edited value = %+v, want Drift with changed-values diagnosis", r)
	}

	// 回写渲染产物 → Match(可复算)。
	if err := os.WriteFile(spec.FragmentPath, []byte(art.Body), 0o600); err != nil {
		t.Fatal(err)
	}
	fragment, err = os.ReadFile(spec.FragmentPath)
	if err != nil {
		t.Fatal(err)
	}
	r, err = CompareRendered(verticalInput(), fragment)
	if err != nil {
		t.Fatal(err)
	}
	if r.Outcome != RenderedMatch {
		t.Fatalf("restored fragment = %+v, want Match", r)
	}
}

// TestVerticalApplyFullStack:euid 0 且 NFS 服务栈在位的宿主上的完整
// serving 竖切(Applied→装载 ACK→showmount 枚举含本片段导出→serving;
// 再 Apply 空片段→枚举缺导出→provably-dead)。非 root / 无服务栈宿主
// 显式 skip,原因登记在案。
func TestVerticalApplyFullStack(t *testing.T) {
	requireClass(t, ClassExportfsReload)
	requireClass(t, ClassShowmountQuery)
	if os.Geteuid() != 0 {
		t.Skip("the serving leg needs euid 0: exportfs -ra writes /var/lib/nfs/etab and the kernel export table (pinned live on this host: non-root exits 1 with 'Permission denied' on the etab lock); the non-root pipeline coverage runs in TestVerticalApplyPipelineNonRoot regardless")
	}
	// 服务栈预检:mountd 不应答则本宿主无法证明 serving(诚实跳过,
	// 不伪造服务)。
	l2, err := QueryExports(context.Background(), "127.0.0.1")
	if err != nil {
		t.Fatalf("probe channel: %v", err)
	}
	if l2.Outcome != Served {
		t.Skipf("no live NFS service answering on this host (showmount = %s: %s); the serving proof needs rpcbind+nfsd+mountd", l2.Outcome, l2.Detail)
	}

	root := t.TempDir()
	spec := Spec{FragmentPath: filepath.Join(root, "naslo.exports"), Address: "127.0.0.1"}
	ctl := NewControl()
	ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
	defer cancel()

	receipt, err := ctl.Apply(ctx, spec, verticalInput(), "")
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if receipt.State != StateServing || !receipt.LoadKnown {
		t.Fatalf("receipt = %+v, want serving with LoadKnown", receipt)
	}
	if receipt.Observation.Served.Outcome != Served {
		t.Fatalf("L2 = %+v, want the served list to carry the NAS export", receipt.Observation.Served)
	}

	// binding 停用 = 导出移出片段 → Apply 空片段 → 回执 serving(空代
	// 落地:提供面在应答),而实际效果的负向证据 = 枚举里不再有本导出
	// 路径(逐轴事实,折叠不回写)。基线 = 当前片段的重观察 digest
	// (§4.3:调用方基于最后确认的代际重提交)。
	onDisk, err := os.ReadFile(spec.FragmentPath)
	if err != nil {
		t.Fatal(err)
	}
	empty, err := ctl.Apply(ctx, spec, RenderInput{InstanceUID: verticalUID}, digestOf(string(onDisk)))
	if err != nil {
		t.Fatalf("apply empty: %v", err)
	}
	if empty.State != StateServing {
		t.Fatalf("empty-fragment receipt = %+v, want serving (the empty generation is live)", empty)
	}
	if _, stillThere := empty.Observation.Served.Paths["/srv/nas/vertical"]; stillThere {
		t.Fatal("the unbound export must be absent from the served list")
	}
}
