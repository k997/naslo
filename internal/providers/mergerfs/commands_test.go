package mergerfs

// 命令类 argv 白名单的负空间钉测(naslo-bene 产品词形:注册表形态下,
// 白名单外的 argv 在 spawn 之前被策略拒绝;/bin/true 是注册存在性垫片
// ——本机有真 mergerfs 时 init() 已按真路径注册,RegisterClasses 幂等
// 跳过,钉的是在册策略本身;两世界同一策略函数对象,cmd/nas-helper
// 通道执行端与 nasd 词形零漂移)。

import (
	"strings"
	"testing"

	"naslo/internal/executil"
)

func TestClassMountArgvPolicy(t *testing.T) {
	RegisterClasses(Tools{Mergerfs: "/bin/true", Fusermount3: "/bin/true"})
	cls, ok := executil.Lookup(ClassMount)
	if !ok {
		t.Fatal("mount class must be registrable (shim or real binary)")
	}
	if cls.CancelSafe {
		t.Fatal("FUSE mount's kill footprint is unprovable: the class must keep CancelSafe=false")
	}
	good := []string{"-o", "allow_other,default_permissions,fsname=" + testFSName, "/srv/b0:/srv/b1", "/mnt/agg"}
	if err := cls.Args(good); err != nil {
		t.Fatalf("product argv refused: %v", err)
	}
	banned := [][]string{
		// 旧词形(无 fsname):身份缺席不是产品词形。
		{"-o", "allow_other,default_permissions", "/srv/b0:/srv/b1", "/mnt/agg"},
		// fsname 空值/词形外值。
		{"-o", "allow_other,default_permissions,fsname=", "/srv/b0:/srv/b1", "/mnt/agg"},
		{"-o", "allow_other,default_permissions,fsname=MFS-UPPER", "/srv/b0:/srv/b1", "/mnt/agg"},
		{"-o", "allow_other,default_permissions,fsname=mfs 0123456789", "/srv/b0:/srv/b1", "/mnt/agg"},
		// 选项段多余/缺段/换序。
		{"-o", "rw,allow_other,default_permissions,fsname=" + testFSName, "/srv/b0:/srv/b1", "/mnt/agg"},
		{"-o", "default_permissions,allow_other,fsname=" + testFSName, "/srv/b0:/srv/b1", "/mnt/agg"},
		{"-o", "allow_other,default_permissions,fsname=" + testFSName + ",extra", "/srv/b0:/srv/b1", "/mnt/agg"},
		// argv 形状越界。
		{"-o", "allow_other,default_permissions,fsname=" + testFSName, "/srv/b0:/srv/b1"},
		{"-o", "allow_other,default_permissions,fsname=" + testFSName, "/srv/b0:/srv/b1", "/mnt/agg", "extra"},
		{"allow_other,default_permissions,fsname=" + testFSName, "/srv/b0:/srv/b1", "/mnt/agg"},
		// 分支表/挂载点词形外。
		{"-o", "allow_other,default_permissions,fsname=" + testFSName, "srv/relative", "/mnt/agg"},
		{"-o", "allow_other,default_permissions,fsname=" + testFSName, "/srv/b0:/srv/b0", "/mnt/agg"},
		{"-o", "allow_other,default_permissions,fsname=" + testFSName, "/srv/b0:has space", "/mnt/agg"},
		{"-o", "allow_other,default_permissions,fsname=" + testFSName, "/srv/b0:/srv/b1", "mnt/relative"},
	}
	for _, argv := range banned {
		if err := cls.Args(argv); err == nil {
			t.Fatalf("mount policy accepted %v", argv)
		}
	}
	// fsname 上界词形合法(64 字节)。
	long := "mfs-" + strings.Repeat("a", 60)
	if err := cls.Args([]string{"-o", "allow_other,default_permissions,fsname=" + long, "/srv/b0", "/mnt/agg"}); err != nil {
		t.Fatalf("64-byte fsname refused: %v", err)
	}
}

func TestClassUnmountArgvPolicy(t *testing.T) {
	RegisterClasses(Tools{Mergerfs: "/bin/true", Fusermount3: "/bin/true"})
	cls, ok := executil.Lookup(ClassUnmount)
	if !ok {
		t.Fatal("unmount class must be registrable (shim or real binary)")
	}
	if cls.CancelSafe {
		t.Fatal("FUSE unmount's kill footprint is unprovable: the class must keep CancelSafe=false")
	}
	if err := cls.Args([]string{"-u", "/mnt/agg"}); err != nil {
		t.Fatalf("product argv refused: %v", err)
	}
	for _, argv := range [][]string{
		{"-u"},
		{"-u", "mnt/relative"},
		{"-u", "/mnt/agg", "extra"},
		{"/mnt/agg"},
		{"-f", "/mnt/agg"},
	} {
		if err := cls.Args(argv); err == nil {
			t.Fatalf("unmount policy accepted %v", argv)
		}
	}
}
