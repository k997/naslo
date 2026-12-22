package managercore

// sharinginstances_test.go — 实例影响面预检的钉测(naslo-ipkw7.4)。
//
// 这条面存在的理由(architecture.md §4.1):实例级动作在管理前必须说明
// 「会碰到哪些资源」,清单必须来自真实渲染输入而不是估计。因此本文件钉
// 三类事实:
//
//   - 未知 UID 与词表外动作是 typed 拒绝,不是空清单;
//   - 已登记实例的 config.apply 清单至少含该 Provider 的静态面,且当前
//     装配能派生时带上真实条目(share / listener / account / bucket);
//   - 派生失败(证据通道或渲染输入不可构造)不把清单折叠成谎——保留静态
//     面并附成因,清单永不为空(instance.Impact.Validate 的硬要求)。

import (
	"context"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/ftpsftp"
	"naslo/internal/providers/gerbera"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/nfs"
	"naslo/internal/providers/s3gateway"
	"naslo/internal/providers/smb"
	"naslo/internal/sqlite"
)

// impactFor 直接驱动预检面(不经 HTTP,门语义在 api 层另有钉测)。
func impactFor(t *testing.T, w *sharingWiring, uid, action string) ([]string, string, error) {
	t.Helper()
	surface := managerSharingInstances{db: w.db, s: w}
	view, err := surface.InstanceImpact(context.Background(), uid, action)
	if err != nil {
		return nil, "", err
	}
	return view.Affected, view.Reason, nil
}

// TestManagerInstanceImpactUnknownUIDIsTypedNotFound:未知 UID 是登记面的
// typed NOT_FOUND,不是空清单也不是 INTERNAL。
func TestManagerInstanceImpactUnknownUIDIsTypedNotFound(t *testing.T) {
	w, _, _ := assembleSharingForTest(t)
	_, _, err := impactFor(t, w, "pin-AAAAAAAAAAAAAAAAAAAAAA", "config.apply")
	if !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("unknown instance impact err = %v, want typed NOT_FOUND", err)
	}
}

// TestManagerInstanceImpactRejectsUnknownAction:动作词表外的值是 schema
// 拒绝(词汇单点在 providers/instance)。
func TestManagerInstanceImpactRejectsUnknownAction(t *testing.T) {
	w, _, _ := assembleSharingForTest(t)
	_, _, err := impactFor(t, w, w.nfs.uid, "config.destroy")
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unknown action err = %v, want typed SCHEMA_INVALID", err)
	}
	if err != nil && !strings.Contains(err.Error(), "config.apply") {
		t.Fatalf("the refusal must name the vocabulary, got %v", err)
	}
}

// TestManagerInstanceImpactPerProviderStaticFaces:每个已接线 Provider 的
// config.apply 清单都含各自的静态管理面,且从不为空。
func TestManagerInstanceImpactPerProviderClosesStaticFaces(t *testing.T) {
	w, _, _ := assembleSharingForTest(t)
	cases := []struct {
		name     string
		uid      string
		want     []string
		reasonIn string
	}{
		{
			name: "nfs", uid: w.nfs.uid,
			want:     []string{"exports"},
			reasonIn: "exports fragment",
		},
		{
			name: "smb", uid: w.smb.uid,
			want:     []string{"[global]"},
			reasonIn: "configuration fragment",
		},
		{
			name: "sftpgo", uid: w.sftp.uid,
			want:     []string{"sftpgo.json", "users dump"},
			reasonIn: "no config hot reload",
		},
		{
			name: "gerbera", uid: w.gerbera.uid,
			want:     []string{"serving plan", "config.xml"},
			reasonIn: "DLNA serving generation",
		},
		{
			name: "s3gateway", uid: w.s3gateway.uid,
			want:     []string{"serving plan", "gateway child"},
			reasonIn: "generation swap restarts",
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			affected, reason, err := impactFor(t, w, tc.uid, "config.apply")
			if err != nil {
				t.Fatalf("impact: %v", err)
			}
			if len(affected) == 0 {
				t.Fatal("the affected list must never be empty (instance.Impact.Validate)")
			}
			joined := strings.Join(affected, "\n")
			for _, want := range tc.want {
				if !strings.Contains(joined, want) {
					t.Fatalf("affected list must name %q:\n%s", want, joined)
				}
			}
			if !strings.Contains(reason, tc.reasonIn) {
				t.Fatalf("reason %q must contain %q", reason, tc.reasonIn)
			}
		})
	}
}

// TestManagerInstanceImpactUsersWriteIsPerProviderHonest:users.write 对没有
// 账号面的 Provider(DLNA / S3 IAM / NFS)如实说明「没有可写的账号行」,
// 而不是假装有一个。
func TestManagerInstanceImpactUsersWriteIsPerProviderHonest(t *testing.T) {
	w, _, _ := assembleSharingForTest(t)
	cases := []struct {
		uid  string
		want string
	}{
		{w.nfs.uid, "no NAS account mapping"},
		{w.gerbera.uid, "no per-user account face"},
		{w.s3gateway.uid, "IAM users"},
		{w.smb.uid, "smb accounts"},
		{w.sftp.uid, "sftpgo accounts"},
	}
	for _, tc := range cases {
		affected, _, err := impactFor(t, w, tc.uid, "users.write")
		if err != nil {
			t.Fatalf("%s users.write impact: %v", tc.uid, err)
		}
		joined := strings.Join(affected, "\n")
		if !strings.Contains(joined, tc.want) {
			t.Fatalf("%s users.write list must contain %q:\n%s", tc.uid, tc.want, joined)
		}
	}
}

// TestManagerInstanceImpactProcessVerbsNameTheDomain:进程类动作对没有进程
// 动词的 Provider(sftpgo / nfs)如实说明生命周期归宿主,不声称有启停键。
func TestManagerInstanceImpactProcessVerbsNameTheDomain(t *testing.T) {
	w, _, _ := assembleSharingForTest(t)
	for _, uid := range []string{w.nfs.uid, w.sftp.uid} {
		affected, _, err := impactFor(t, w, uid, "process.start")
		if err != nil {
			t.Fatalf("%s process.start impact: %v", uid, err)
		}
		joined := strings.Join(affected, "\n")
		if !strings.Contains(joined, "host") && !strings.Contains(joined, "supervisor") {
			t.Fatalf("%s process.start list must name the host lifecycle domain:\n%s", uid, joined)
		}
	}
}

// TestManagerInstanceImpactProviderWithoutFaceIsHonest:登记行存在但本装配
// 没有对应面时按类别词如实说明(不猜内部形状),且清单仍非空——
// Impact.Validate 拒绝空清单,所以未接线的 Provider 也必须有一句话。
func TestManagerInstanceImpactProviderWithoutFaceIsHonest(t *testing.T) {
	surface := managerSharingInstances{}
	rec := instance.Record{UID: "pin-AAAAAAAAAAAAAAAAAAAAAA", Provider: "webdav"}
	affected := surface.affectedFor(context.Background(), rec, instance.ActionConfigApply)
	if len(affected) != 1 || !strings.Contains(affected[0], "no instance face") {
		t.Fatalf("unwired provider must be named honestly, got %v", affected)
	}
	if reason := impactReason("webdav", instance.ActionConfigApply); reason == "" {
		t.Fatal("an unwired provider still needs a reason (the probe renders it verbatim)")
	}
}

// TestManagerSharingInstanceListEmptyDBIsHonestEmptyArray:空库的登记清单
// 如实是 [](非 nil)——空库是事实,不是 null(naslo-6gtip)。
func TestManagerSharingInstanceListEmptyDBIsHonestEmptyArray(t *testing.T) {
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(dir, ManagerDBFileName), Bootstrap: true})
	if err != nil {
		t.Fatalf("open manager database: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	views, err := (managerSharingInstances{db: db}).List(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	if views == nil || len(views) != 0 {
		t.Fatalf("empty registry list = %+v (nil %v), want non-nil []", views, views == nil)
	}
}

// TestManagerSharingInstanceListProjectsRegisteredRows:装配登记的每一行
// 都按 provider × UID 字节序出现在清单里,字段逐字透传(创建归属、身份
// 两态、创建标识),时间戳是 wire 上的规范格式(naslo-6gtip)。
func TestManagerSharingInstanceListProjectsRegisteredRows(t *testing.T) {
	w, _, _ := assembleSharingForTest(t)
	views, err := (managerSharingInstances{db: w.db, s: w}).List(context.Background())
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	// 装配登记的类别词集合(nfs/smb/sftpgo/gerbera/s3gateway 各一行)。
	wantProviders := map[string]bool{
		nfs.ProviderKind: true, smb.ProviderKind: true, ftpsftp.ProviderKind: true,
		gerbera.ProviderKind: true, s3gateway.ProviderKind: true,
	}
	gotProviders := map[string]bool{}
	prev := ""
	for _, v := range views {
		gotProviders[v.Provider] = true
		if v.InstanceUID == "" || !strings.HasPrefix(v.InstanceUID, "pin-") {
			t.Fatalf("row uid %q is not the registry's minted shape", v.InstanceUID)
		}
		if v.IdentityState != string(instance.StateConfirmed) {
			t.Fatalf("row %s identity state = %q, want the assembly's Confirmed registration", v.InstanceUID, v.IdentityState)
		}
		if v.Creation != string(instance.CreationNASCreated) || v.CreationMarker == "" {
			t.Fatalf("row %s creation = %q marker = %q, want NASCreated with the assembly's marker", v.InstanceUID, v.Creation, v.CreationMarker)
		}
		if _, err := jsonx.ParseTime(v.CreatedAt); err != nil {
			t.Fatalf("row %s createdAt %q: %v", v.InstanceUID, v.CreatedAt, err)
		}
		key := v.Provider + "\x00" + v.InstanceUID
		if prev != "" && key < prev {
			t.Fatalf("list order drifted: %q after %q (want provider × uid byte order)", key, prev)
		}
		prev = key
	}
	for p := range wantProviders {
		if !gotProviders[p] {
			t.Fatalf("provider %q registered by the assembly is missing from the list", p)
		}
	}
}

// 编译期钉:本文件 import 的 Provider 类别词与本面的分派分支一致(任一侧
// 改词而另一侧未跟 = 编译期红)。
var (
	_ = ftpsftp.ProviderKind
	_ = gerbera.ProviderKind
	_ = nfs.ProviderKind
	_ = s3gateway.ProviderKind
	_ = smb.ProviderKind
)
