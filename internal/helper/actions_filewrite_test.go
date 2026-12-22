package helper

// 受控文件写动作族回归：白名单门（根内严格、符号链接逃逸、../ 逃逸、
// 缺席父目录、group/world 可写链、根自身）+ 原子写纪律（落盘、位保留、
// 覆盖、读回复核、UNCERTAIN 分类）。

import (
	"context"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"

	"naslo/internal/errs"
)

func TestGateWritePathAllowlistMatrix(t *testing.T) {
	root := t.TempDir()
	sub := filepath.Join(root, "sub")
	if err := os.MkdirAll(sub, 0o755); err != nil {
		t.Fatal(err)
	}
	roots := []string{root}

	t.Run("path strictly inside the root passes", func(t *testing.T) {
		if err := gateWritePath(roots, filepath.Join(sub, "smb.conf")); err != nil {
			t.Fatalf("inside-root path refused: %v", err)
		}
	})

	t.Run("absent final component passes (rename creates it)", func(t *testing.T) {
		if err := gateWritePath(roots, filepath.Join(sub, "new-file.conf")); err != nil {
			t.Fatalf("absent final component refused: %v", err)
		}
	})

	t.Run("path outside every root refuses", func(t *testing.T) {
		mustRefuseReason(t, gateWritePath(roots, "/etc/passwd"), ReasonPathNotInAllowedRoot)
	})

	t.Run("dot-dot escape refuses", func(t *testing.T) {
		escape := filepath.Join(sub, "..", "..", "etc", "passwd")
		mustRefuseReason(t, gateWritePath(roots, escape), ReasonPathNotInAllowedRoot)
	})

	t.Run("the root itself refuses (writes land strictly inside)", func(t *testing.T) {
		mustRefuseReason(t, gateWritePath(roots, root), ReasonPathNotInAllowedRoot)
	})

	t.Run("symlink component refuses", func(t *testing.T) {
		outside := t.TempDir()
		link := filepath.Join(sub, "escape")
		if err := os.Symlink(outside, link); err != nil {
			t.Fatal(err)
		}
		mustRefuseReason(t, gateWritePath(roots, filepath.Join(link, "x.conf")), ReasonPathSymlink)
	})

	t.Run("symlinked final component refuses", func(t *testing.T) {
		target := filepath.Join(root, "victim")
		if err := os.WriteFile(target, []byte("x"), 0o644); err != nil {
			t.Fatal(err)
		}
		link := filepath.Join(sub, "alias")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		mustRefuseReason(t, gateWritePath(roots, link), ReasonPathSymlink)
	})

	t.Run("absent parents are gate-allowed (the controlled write creates them, naslo-t55k)", func(t *testing.T) {
		if err := gateWritePath(roots, filepath.Join(root, "no", "such", "file.conf")); err != nil {
			t.Fatalf("absent parents refused: %v", err)
		}
	})

	t.Run("absent write root itself is gate-allowed (created inside the controlled action)", func(t *testing.T) {
		absent := filepath.Join(t.TempDir(), "made", "up", "root")
		if err := gateWritePath([]string{absent}, filepath.Join(absent, "x.conf")); err != nil {
			t.Fatalf("absent write root refused: %v", err)
		}
	})

	t.Run("intermediate component occupied by a regular file still refuses pre-effect", func(t *testing.T) {
		blocked := filepath.Join(root, "blocker")
		if err := os.WriteFile(blocked, []byte("not a dir"), 0o644); err != nil {
			t.Fatal(err)
		}
		mustRefuseReason(t, gateWritePath(roots, filepath.Join(blocked, "sub", "x.conf")), ReasonPathNotRegularFile)
	})

	t.Run("group/world writable directory in the chain refuses", func(t *testing.T) {
		loose := filepath.Join(root, "loose")
		if err := os.MkdirAll(loose, 0o755); err != nil {
			t.Fatal(err)
		}
		// MkdirAll 的 mode 过 umask；受限位判定要求显式 chmod。
		if err := os.Chmod(loose, 0o777); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(loose, 0o755) }) // TempDir 清理需要
		mustRefuseReason(t, gateWritePath(roots, filepath.Join(loose, "x.conf")), ReasonRootUnprotected)
	})

	t.Run("directory at the final position refuses", func(t *testing.T) {
		asDir := filepath.Join(root, "as-dir")
		if err := os.MkdirAll(asDir, 0o755); err != nil {
			t.Fatal(err)
		}
		mustRefuseReason(t, gateWritePath(roots, asDir), ReasonPathNotRegularFile)
	})

	t.Run("unprotected root refuses", func(t *testing.T) {
		bad := t.TempDir()
		if err := os.Chmod(bad, 0o777); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(bad, 0o755) })
		mustRefuseReason(t, gateWritePath([]string{bad}, filepath.Join(bad, "x.conf")), ReasonRootUnprotected)
	})
}

func TestFileWritePayloadValidate(t *testing.T) {
	t.Run("default mode is 0600", func(t *testing.T) {
		p := FileWritePayload{Path: "/x/y", Content: []byte("a")}
		if err := p.validate(); err != nil {
			t.Fatalf("valid payload refused: %v", err)
		}
		if p.Mode != 0o600 {
			t.Fatalf("mode = %#o, want the 0600 default", p.Mode)
		}
	})
	t.Run("group/world bits refuse", func(t *testing.T) {
		p := FileWritePayload{Path: "/x/y", Mode: 0o646}
		mustRefuseReason(t, p.validate(), ReasonModeUnsafe)
	})
	t.Run("non-permission bits refuse", func(t *testing.T) {
		p := FileWritePayload{Path: "/x/y", Mode: 0o10777}
		mustRefuseReason(t, p.validate(), ReasonModeUnsafe)
	})
	t.Run("content budget", func(t *testing.T) {
		p := FileWritePayload{Path: "/x/y", Content: make([]byte, maxWriteContentBytes+1)}
		mustRefuseReason(t, p.validate(), ReasonWriteFailed)
	})
}

// TestWriteFileAtomicSecure 直接钉生产受控写实现（naslo-75w6 后包内唯一
// 写实现）：落盘/位保留/覆盖与失败分类。失败腿经 beforeCreateWriteDir
// 既有注入面钉 typed FAILED、零落盘零残留；readBack/syncDir seam 随其
// 载体（路径版 writeFileAtomic）删除——secure 实现的目录 fsync 与读回
// 是真实 fd 操作（filewrite_linux.go），不经包级 seam，其 UNCERTAIN 腿
// 的可注入性与删除前一致（两条 seam 只曾注入路径版实现）。
func TestWriteFileAtomicSecure(t *testing.T) {
	t.Run("writes, persists bits and reads back", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "smb.conf")
		res, err := writeFileAtomicSecure([]string{dir}, path, []byte("[global]"), 0o640)
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		if res.Bytes != len("[global]") || res.Path != path {
			t.Fatalf("result = %+v", res)
		}
		got, err := os.ReadFile(path)
		if err != nil || string(got) != "[global]" {
			t.Fatalf("read-back = %q (%v)", got, err)
		}
		fi, err := os.Stat(path)
		if err != nil || fi.Mode().Perm() != 0o640 {
			t.Fatalf("mode = %v (%v), want 0640", fi, err)
		}
	})

	t.Run("overwrite replaces the content atomically", func(t *testing.T) {
		dir := t.TempDir()
		path := filepath.Join(dir, "f")
		if err := os.WriteFile(path, []byte("old"), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, err := writeFileAtomicSecure([]string{dir}, path, []byte("new-content"), 0o600); err != nil {
			t.Fatalf("overwrite: %v", err)
		}
		got, _ := os.ReadFile(path)
		if string(got) != "new-content" {
			t.Fatalf("content = %q", got)
		}
	})

	t.Run("failed parent creation is typed FAILED with no residue and no target", func(t *testing.T) {
		base := t.TempDir()
		root := filepath.Join(base, "rw-root") // 根自身缺席：创建腿可注入
		prev := beforeCreateWriteDir
		beforeCreateWriteDir = func(string) error { return errors.New("eio") }
		t.Cleanup(func() { beforeCreateWriteDir = prev })
		_, err := writeFileAtomicSecure([]string{root}, filepath.Join(root, "f.conf"), []byte("x"), 0o600)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeInvocationFailed {
			t.Fatalf("err = %v, want %s", err, CodeInvocationFailed)
		}
		if e.Details["reason"] != ReasonWriteFailed {
			t.Fatalf("reason = %q, want %q", e.Details["reason"], ReasonWriteFailed)
		}
		if _, serr := os.Lstat(filepath.Join(root, "f.conf")); !errors.Is(serr, os.ErrNotExist) {
			t.Fatalf("target must be absent after a failed parent creation, stat err = %v", serr)
		}
		entries, rerr := os.ReadDir(base)
		if rerr != nil {
			t.Fatal(rerr)
		}
		for _, ent := range entries {
			if strings.HasPrefix(ent.Name(), ".naslo-helper-tmp-") {
				t.Fatalf("temp residue %q after a failed write", ent.Name())
			}
		}
	})
}

// TestControlledWriteCreatesAbsentParents 钉受控写的父目录创建（naslo-t55k）：
// 缺席的父目录链（含白名单根自身）在受控动作内以 0750 创建、创建后全链
// 复验、文件原子落盘。DHCP drop-in 的 <.network>.d 即此形状。
func TestControlledWriteCreatesAbsentParents(t *testing.T) {
	root := filepath.Join(t.TempDir(), "rw-root") // 根自身也缺席
	r := NewRegistry()
	if _, err := r.RegisterFileWriteFamily([]string{root}); err != nil {
		t.Fatal(err)
	}
	entry, ok := r.lookup(ActionFileWrite)
	if !ok {
		t.Fatal("file.write not registered")
	}
	target := filepath.Join(root, "systemd", "network", "10-eth0.network.d", "naslo-dhcp.conf")
	eff, err := entry.prepare([]byte(fmt.Sprintf(`{"path":%q,"content":%q,"mode":%d}`, target, "aGk=", 0o644))) // "hi"
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	// umask 钉 022：创建位断言不随测试进程环境漂移。
	prevUmask := syscall.Umask(0o022)
	t.Cleanup(func() { syscall.Umask(prevUmask) })
	res, err := eff.direct(context.Background())
	if err != nil {
		t.Fatalf("direct: %v", err)
	}
	if got := res.(FileWriteResult); got.Path != target || got.Bytes != 2 {
		t.Fatalf("result = %+v", got)
	}
	if blob, rerr := os.ReadFile(target); rerr != nil || string(blob) != "hi" {
		t.Fatalf("read-back = %q (%v)", blob, rerr)
	}
	// 目录链逐级观察：真实目录、0755（umask 022 下逐字；消费方守护进程
	// 要读内容——systemd-networkd 以 systemd-network 用户跑,naslo-t55k
	// 实机钉死 0750 目录使 drop-in 被静默无视）、非组写。
	cur := root
	for _, part := range []string{"systemd", "network", "10-eth0.network.d"} {
		cur = filepath.Join(cur, part)
		fi, err := os.Lstat(cur)
		if err != nil || !fi.IsDir() {
			t.Fatalf("created parent %q: (%v, isDir=%v)", cur, err, fi != nil && fi.IsDir())
		}
		if got := fi.Mode().Perm(); got != 0o755 {
			t.Fatalf("created parent %q mode = %#o, want 0755 (address plane readable by consumer daemons; gateWritePath only refuses group/world WRITE)", cur, got)
		}
	}
	fi, err := os.Lstat(target)
	if err != nil || !fi.Mode().IsRegular() || fi.Mode().Perm() != 0o644 {
		t.Fatalf("target = (%v, %v), want regular 0644", fi, err)
	}
}

// TestControlledWriteParentCreationFailure 钉父目录创建失败的分类：typed
// FAILED（目标未写，幂等重试安全），不报成功、不留目标文件。
func TestControlledWriteParentCreationFailure(t *testing.T) {
	root := filepath.Join(t.TempDir(), "rw-root")
	r := NewRegistry()
	if _, err := r.RegisterFileWriteFamily([]string{root}); err != nil {
		t.Fatal(err)
	}
	entry, _ := r.lookup(ActionFileWrite)
	target := filepath.Join(root, "a", "b", "c.conf")
	eff, err := entry.prepare([]byte(fmt.Sprintf(`{"path":%q,"content":%q}`, target, "aGk=")))
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	prev := beforeCreateWriteDir
	beforeCreateWriteDir = func(string) error { return errors.New("eio") }
	t.Cleanup(func() { beforeCreateWriteDir = prev })
	_, err = eff.direct(context.Background())
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != CodeInvocationFailed {
		t.Fatalf("err = %v, want %s", err, CodeInvocationFailed)
	}
	if e.Details["reason"] != ReasonWriteFailed {
		t.Fatalf("reason = %q, want %q", e.Details["reason"], ReasonWriteFailed)
	}
	if _, serr := os.Lstat(target); !errors.Is(serr, os.ErrNotExist) {
		t.Fatalf("target must be absent after a failed parent creation, got (%v)", serr)
	}
}

func TestRegisterFileWriteFamilyConfig(t *testing.T) {
	t.Run("empty whitelist registers nothing", func(t *testing.T) {
		r := NewRegistry()
		registered, err := r.RegisterFileWriteFamily(nil)
		if err != nil || registered != nil {
			t.Fatalf("empty whitelist = (%v, %v), want no registration", registered, err)
		}
		if _, ok := r.lookup(ActionFileWrite); ok {
			t.Fatalf("file.write registered without any root")
		}
	})

	t.Run("relative root is a boot refusal", func(t *testing.T) {
		r := NewRegistry()
		_, err := r.RegisterFileWriteFamily([]string{"rel/root"})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperConfigInvalid {
			t.Fatalf("err = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})

	t.Run("direct effect round trip through the registry", func(t *testing.T) {
		root := t.TempDir()
		r := NewRegistry()
		if _, err := r.RegisterFileWriteFamily([]string{root}); err != nil {
			t.Fatal(err)
		}
		entry, ok := r.lookup(ActionFileWrite)
		if !ok {
			t.Fatal("file.write not registered")
		}
		target := filepath.Join(root, "out.conf")
		eff, err := entry.prepare([]byte(fmt.Sprintf(`{"path":%q,"content":%q}`, target, "aGk="))) // "hi"
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		if eff.spawn != nil {
			t.Fatalf("file.write must be a direct effect, got spawn %+v", eff.spawn)
		}
		res, err := eff.direct(context.Background())
		if err != nil {
			t.Fatalf("direct: %v", err)
		}
		if got := res.(FileWriteResult); got.Bytes != 2 || got.Path != target {
			t.Fatalf("result = %+v", got)
		}
	})
}
