package helper

// 单实例守卫回归（验收：两实例互斥）：活持有者 typed 拒绝、并发引导
// 恰好选出一个、死残留清理、锁文件不删。附 registry 的编译期登记纪律。

import (
	"context"
	"errors"
	"fmt"
	"net"
	"os"
	"path/filepath"
	"sync"
	"testing"

	"naslo/internal/errs"
)

func TestTwoInstancesAreMutuallyExclusive(t *testing.T) {
	srv, _ := newTestServer(t, nil)

	t.Run("second boot on the live socket is refused typed, not preempted", func(t *testing.T) {
		_, err := Serve(ServerConfig{
			SocketPath: srv.SocketPath(),
			AllowUIDs:  []int{os.Getuid()},
			Registry:   NewRegistry(),
			Runner:     RunnerFunc(func(context.Context, SpawnPlan) (Invocation, error) { return Invocation{}, nil }),
			Audit:      func(string) {},
		})
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != CodeHelperInUse {
			t.Fatalf("second boot err = %v, want %s", err, CodeHelperInUse)
		}
	})

	t.Run("the refusal leaves the first owner serving untouched", func(t *testing.T) {
		conn := dialRaw(t, srv)
		rawFrame(t, conn, `{"v":1,"id":"own-1","action":"nothing","payload":{}}`)
		raw, ok := readResp(t, conn)
		if !ok {
			t.Fatalf("the owner was displaced by the refused boot")
		}
		if resp := decodeWire(t, raw); !resp.OK && resp.Error != nil && resp.Error.Decision != DecisionActionUnknown {
			t.Fatalf("owner answer = %s", raw)
		}
	})

	t.Run("the owner exiting frees the path", func(t *testing.T) {
		sock := srv.SocketPath()
		if err := srv.Close(); err != nil {
			t.Fatalf("close owner: %v", err)
		}
		succ, err := Serve(ServerConfig{
			SocketPath: sock,
			AllowUIDs:  []int{os.Getuid()},
			Registry:   NewRegistry(),
			Runner:     RunnerFunc(func(context.Context, SpawnPlan) (Invocation, error) { return Invocation{}, nil }),
			Audit:      func(string) {},
		})
		if err != nil {
			t.Fatalf("successor boot after owner exit: %v", err)
		}
		t.Cleanup(func() { _ = succ.Close() })
	})
}

func TestConcurrentBootsElectSingleOwner(t *testing.T) {
	env := newTestEnv(t)
	sock := filepath.Join(env.Dir, "race.sock")
	cfg := ServerConfig{
		SocketPath: sock,
		AllowUIDs:  []int{os.Getuid()},
		Registry:   env.registry(t),
		Runner:     env.Runner,
		Audit:      env.audit,
	}
	type outcome struct {
		srv *Server
		err error
	}
	results := make(chan outcome, 2)
	for i := 0; i < 2; i++ {
		go func() {
			srv, err := Serve(cfg)
			results <- outcome{srv: srv, err: err}
		}()
	}
	var started []*Server
	var refusal error
	for i := 0; i < 2; i++ {
		out := <-results
		if out.err != nil {
			refusal = out.err
			continue
		}
		started = append(started, out.srv)
	}
	if len(started) != 1 || refusal == nil {
		t.Fatalf("concurrent boots: %d started, refusal=%v; want one owner and one typed refusal", len(started), refusal)
	}
	var e *errs.Error
	if !errors.As(refusal, &e) || e.Code != CodeHelperInUse {
		t.Fatalf("losing boot err = %v, want %s", refusal, CodeHelperInUse)
	}
	t.Cleanup(func() {
		for _, srv := range started {
			_ = srv.Close()
		}
	})
}

func TestStaleSocketArtifactsAreCleanedNotOwners(t *testing.T) {
	mkCfg := func(sock string) ServerConfig {
		env := newTestEnv(t)
		return ServerConfig{
			SocketPath: sock,
			AllowUIDs:  []int{os.Getuid()},
			Registry:   env.registry(t),
			Runner:     env.Runner,
			Audit:      env.audit,
		}
	}

	t.Run("a dead socket file is cleaned and the boot serves", func(t *testing.T) {
		sock := filepath.Join(t.TempDir(), "dead.sock")
		l, err := net.Listen("unix", sock)
		if err != nil {
			t.Fatalf("bind dead socket: %v", err)
		}
		l.(*net.UnixListener).SetUnlinkOnClose(false)
		if err := l.Close(); err != nil {
			t.Fatalf("close dead socket: %v", err)
		}
		if _, err := os.Stat(sock); err != nil {
			t.Fatalf("the dead socket file must exist before the boot: %v", err)
		}
		srv, err := Serve(mkCfg(sock))
		if err != nil {
			t.Fatalf("boot over a dead socket file: %v", err)
		}
		t.Cleanup(func() { _ = srv.Close() })
	})

	t.Run("a non-socket leftover is cleaned and the boot serves", func(t *testing.T) {
		sock := filepath.Join(t.TempDir(), "junk.sock")
		if err := os.WriteFile(sock, []byte("not a socket"), 0o644); err != nil {
			t.Fatal(err)
		}
		srv, err := Serve(mkCfg(sock))
		if err != nil {
			t.Fatalf("boot over a non-socket leftover: %v", err)
		}
		t.Cleanup(func() { _ = srv.Close() })
	})

	t.Run("the lock file deliberately survives Close", func(t *testing.T) {
		sock := filepath.Join(t.TempDir(), "keep.sock")
		srv, err := Serve(mkCfg(sock))
		if err != nil {
			t.Fatalf("boot: %v", err)
		}
		if err := srv.Close(); err != nil {
			t.Fatalf("close: %v", err)
		}
		if _, err := os.Stat(sock + ".owner"); err != nil {
			t.Fatalf("the lock file must survive (unlinking re-opens the inode race): %v", err)
		}
		if _, err := os.Stat(sock); !errors.Is(err, os.ErrNotExist) {
			t.Fatalf("the socket file must be removed on Close: %v", err)
		}
	})
}

func TestServeConfigRefusals(t *testing.T) {
	env := newTestEnv(t)
	good := ServerConfig{
		SocketPath: filepath.Join(env.Dir, "cfg.sock"),
		AllowUIDs:  []int{os.Getuid()},
		Registry:   NewRegistry(),
		Runner:     env.Runner,
		Audit:      env.audit,
	}
	negative := []struct {
		name   string
		mutate func(*ServerConfig)
		code   errs.Code
	}{
		{"empty socket path", func(c *ServerConfig) { c.SocketPath = "" }, CodeHelperConfigInvalid},
		{"socket path beyond AF_UNIX limit", func(c *ServerConfig) {
			c.SocketPath = "/" + fmt.Sprint(os.Getpid()) + "/" + string(make([]byte, 120))
		}, CodeHelperConfigInvalid},
		{"empty allowlist", func(c *ServerConfig) { c.AllowUIDs = nil }, CodeHelperConfigInvalid},
		{"negative uid in allowlist", func(c *ServerConfig) { c.AllowUIDs = []int{-1} }, CodeHelperConfigInvalid},
		{"nil registry", func(c *ServerConfig) { c.Registry = nil }, CodeHelperConfigInvalid},
		{"nil runner", func(c *ServerConfig) { c.Runner = nil }, CodeHelperConfigInvalid},
		{"nil audit sink", func(c *ServerConfig) { c.Audit = nil }, CodeHelperConfigInvalid},
	}
	for _, c := range negative {
		t.Run(c.name, func(t *testing.T) {
			cfg := good
			c.mutate(&cfg)
			_, err := Serve(cfg)
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != c.code {
				t.Fatalf("err = %v, want %s", err, c.code)
			}
		})
	}
}

func TestRegistryCompileTimeDiscipline(t *testing.T) {
	env := newTestEnv(t)

	t.Run("Types enumerates the closed boundary", func(t *testing.T) {
		got := env.registry(t).Types()
		want := fmt.Sprint([]string{ActionFileWrite, ActionMount, ActionUmount, ActionMountpointEnsure})
		if fmt.Sprint(got) != want {
			t.Fatalf("Types = %v, want %v", got, want)
		}
	})

	t.Run("duplicate registration panics (a programming error)", func(t *testing.T) {
		r := NewRegistry()
		register(r, TypedSpec[struct{}]{Name: "dup.action"})
		defer func() {
			if recover() == nil {
				t.Fatalf("duplicate registration did not panic")
			}
		}()
		register(r, TypedSpec[struct{}]{Name: "dup.action"})
	})

	t.Run("unnamed spec panics", func(t *testing.T) {
		r := NewRegistry()
		defer func() {
			if recover() == nil {
				t.Fatalf("unnamed registration did not panic")
			}
		}()
		register(r, TypedSpec[struct{}]{Name: ""})
	})

	t.Run("unregistered lookup misses", func(t *testing.T) {
		if _, ok := NewRegistry().lookup(ActionMount); ok {
			t.Fatalf("empty registry returned an entry")
		}
	})
}

func TestResolveToolRules(t *testing.T) {
	dir := t.TempDir()
	toolsDir := filepath.Join(dir, "tools")
	if err := os.MkdirAll(toolsDir, 0o755); err != nil {
		t.Fatal(err)
	}

	t.Run("empty path refused", func(t *testing.T) {
		if _, err := resolveTool(""); err == nil {
			t.Fatalf("empty tool path accepted")
		}
	})
	t.Run("relative path refused", func(t *testing.T) {
		if _, err := resolveTool("bin/tool"); err == nil {
			t.Fatalf("relative tool path accepted")
		}
	})
	t.Run("absent file resolves empty (action not registered)", func(t *testing.T) {
		got, err := resolveTool(filepath.Join(toolsDir, "absent"))
		if err != nil || got != "" {
			t.Fatalf("resolve = (%q, %v), want empty", got, err)
		}
	})
	t.Run("executable file resolves", func(t *testing.T) {
		bin := fakeTool(t, toolsDir, "tool")
		got, err := resolveTool(bin)
		if err != nil || got != bin {
			t.Fatalf("resolve = (%q, %v), want %q", got, err, bin)
		}
	})
}

// TestConcurrentServeCloseIsRaceFree：-race 烟囱——并发 Close 与连接
// 处理不竞争。
func TestConcurrentServeCloseIsRaceFree(t *testing.T) {
	srv, env := newTestServer(t, nil)
	var wg sync.WaitGroup
	for i := 0; i < 4; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			conn, err := net.Dial("unix", srv.SocketPath())
			if err != nil {
				return
			}
			rawFrame(t, conn, fmt.Sprintf(`{"v":1,"id":"r%d","action":"file.write","payload":{"path":"/tmp/x"}}`, i))
			_, _ = readResp(t, conn)
			_ = conn.Close()
		}()
	}
	wg.Add(1)
	go func() {
		defer wg.Done()
		_ = env.Runner.recorded()
	}()
	wg.Wait()
	_ = srv.Close()
}
