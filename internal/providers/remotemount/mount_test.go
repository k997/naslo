package remotemount

// 执行面单测:效果腿脚本化(nfs/smb control 的 run 缝同款),挂载表替身
// 充当内核事实——效果腿"改表"、观察腿"读表",同一纪律的测试投影。
// 真二进制的退出码/stderr 分诊不在单测里冒充:那是 2026-10-05 容器实弹
// 钉死的(doc.go/BD 票),分诊表逐字对齐实测文本。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// scriptedRun 记录每次效果调用的类名/argv/env/秘密,并按类名回放脚本结局。
type scriptedRun struct {
	calls  []string
	argsOf map[string][]string
	envOf  map[string][]string
	secret []byte
	// 全局脚本(单结局场景);类名脚本优先。
	script func(class string) (executil.Result, error, bool)
}

func newScriptedRun() *scriptedRun {
	return &scriptedRun{argsOf: map[string][]string{}, envOf: map[string][]string{}}
}

func (s *scriptedRun) run(ctx context.Context, class string, args, env []string) (executil.Result, error) {
	s.calls = append(s.calls, class)
	s.argsOf[class] = args
	s.envOf[class] = env
	if s.script != nil {
		if res, err, ok := s.script(class); ok {
			return res, err
		}
	}
	return executil.Result{ExitCode: 0}, nil
}

func (s *scriptedRun) runStdin(ctx context.Context, class string, args, env []string, secret []byte) (executil.Result, error) {
	s.calls = append(s.calls, class+"+stdin")
	s.argsOf[class] = args
	s.envOf[class] = env
	s.secret = append([]byte(nil), secret...)
	if s.script != nil {
		if res, err, ok := s.script(class); ok {
			return res, err
		}
	}
	return executil.Result{ExitCode: 0, StdinComplete: true}, nil
}

func (s *scriptedRun) called() int { return len(s.calls) }

// --- stat 替身(挂载点存在性腿) --------------------------------------

type fakeInfo struct{ mode fs.FileMode }

func (f fakeInfo) Name() string       { return "mp" }
func (f fakeInfo) Size() int64        { return 0 }
func (f fakeInfo) Mode() fs.FileMode  { return f.mode }
func (f fakeInfo) ModTime() time.Time { return time.Time{} }
func (f fakeInfo) IsDir() bool        { return f.mode.IsDir() }
func (f fakeInfo) Sys() any           { return nil }

func statDir(string) (os.FileInfo, error)        { return fakeInfo{mode: fs.ModeDir | 0o755}, nil }
func statFile(string) (os.FileInfo, error)       { return fakeInfo{mode: 0o644}, nil }
func statNotExist(string) (os.FileInfo, error)   { return nil, fs.ErrNotExist }
func statPermission(string) (os.FileInfo, error) { return nil, fs.ErrPermission }

// newTestMounter 装配一个全脚本化的执行器。
func newTestMounter(t *testing.T, table *tableStore, run *scriptedRun) *Mounter {
	t.Helper()
	o, err := NewObserver(table)
	if err != nil {
		t.Fatal(err)
	}
	m, err := NewMounter(o)
	if err != nil {
		t.Fatal(err)
	}
	m.StatTarget = statDir
	m.run = run.run
	m.runStdin = run.runStdin
	return m
}

func reasonOf(t *testing.T, err error) string {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) {
		t.Fatalf("want typed error, got %v", err)
	}
	return e.Details["reason"]
}

func TestMountPrechecksRefuseWithoutEffect(t *testing.T) {
	table := &tableStore{lines: []string{
		"30 1 0:20 / /mnt/local rw - ext4 /dev/sda1 rw",
	}}
	occupiedIntent := Intent{Protocol: ProtocolNFS, Server: "192.168.77.11",
		Export: "/srv/data", MountPoint: "/mnt/local"}
	cases := map[string]struct {
		stat func(string) (os.FileInfo, error)
		it   Intent
		want string
	}{
		"absent":        {statNotExist, nfsIntent(), ReasonMountPointAbsent},
		"not directory": {statFile, nfsIntent(), ReasonMountPointNotDirectory},
		"unreadable":    {statPermission, nfsIntent(), "MOUNT_POINT_UNOBSERVABLE"},
		"occupied":      {statDir, occupiedIntent, ReasonAlreadyMounted},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			run := newScriptedRun()
			m := newTestMounter(t, table, run)
			m.StatTarget = c.stat
			_, err := m.Mount(context.Background(), c.it, nil)
			if reasonOf(t, err) != c.want {
				t.Fatalf("reason = %s (%v), want %s", reasonOf(t, err), err, c.want)
			}
			if run.called() != 0 {
				t.Fatalf("refusal must be zero-effect, got calls %v", run.calls)
			}
		})
	}
	// 占用归因必须点名占用者(哪怕它是本地盘——叠挂拒绝不分族)。
	run := newScriptedRun()
	m := newTestMounter(t, table, run)
	_, err := m.Mount(context.Background(), occupiedIntent, nil)
	var e *errs.Error
	if !errors.As(err, &e) || !strings.Contains(e.Message, "ext4") {
		t.Fatalf("occupied refusal must attribute the occupier, got %v", err)
	}
}

func TestMountNFSSuccessSettlesFromReobservation(t *testing.T) {
	table := &tableStore{}
	run := newScriptedRun()
	m := newTestMounter(t, table, run)
	it := Intent{Protocol: ProtocolNFS, Server: "remotesrv", Export: "/srv/export",
		MountPoint: "/mnt/nfs3", Options: []string{"vers=3", "hard"}}
	run.script = func(class string) (executil.Result, error, bool) {
		if class != ClassNFSMount {
			return executil.Result{}, fmt.Errorf("unexpected class %s", class), false
		}
		// 效果腿改内核挂载表(测试投影:mutate then exit 0)。
		table.add(goldenNFS3Line)
		return executil.Result{ExitCode: 0}, nil, true
	}
	rc, err := m.Mount(context.Background(), it, nil)
	if err != nil {
		t.Fatalf("mount refused: %v", err)
	}
	if !rc.Observation.Mounted || rc.Observation.FSType != FSTypeNFS ||
		rc.Observation.Source != "remotesrv:/srv/export" {
		t.Fatalf("receipt = %+v", rc.Observation)
	}
	if run.called() != 1 {
		t.Fatalf("exactly one effect, got %v", run.calls)
	}
	want := []string{"-o", "vers=3,hard", "remotesrv:/srv/export", "/mnt/nfs3"}
	if got := run.argsOf[ClassNFSMount]; strings.Join(got, "\x00") != strings.Join(want, "\x00") {
		t.Fatalf("argv = %v, want %v", got, want)
	}
}

func TestMountExitZeroWithoutEntryIsUncertain(t *testing.T) {
	// ACK 不是证据:exit 0 而挂载表无条目 = 结果不明,绝不结算成已挂载。
	table := &tableStore{}
	run := newScriptedRun()
	m := newTestMounter(t, table, run)
	_, err := m.Mount(context.Background(), nfsIntent(), nil)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
		t.Fatalf("want OPERATION_UNCERTAIN, got %v", err)
	}
}

func TestMountRefusalClassification(t *testing.T) {
	// stderr fixture 全部逐字取自 2026-10-05/06 容器实弹(doc.go 记录),
	// 不是凭印象的合成文本。
	cases := map[string]struct {
		exit   int
		stderr string
		want   string
	}{
		"cifs credential rejected":     {32, "mount error(13): Permission denied", ReasonCredentialRejected},
		"nfs host restriction":         {32, "mount.nfs: access denied by server while mounting remotesrv:/srv/private", ReasonRemoteDenied},
		"nfs unexported path":          {32, "mount.nfs: access denied by server while mounting remotesrv:/srv/nope", ReasonRemoteDenied},
		"connection refused":           {32, "mount.nfs: Connection refused", ReasonRemoteUnreachable},
		"mountd down (verbatim)":       {32, "mount.nfs: Connection refused for remotesrv:/srv/export on /mnt/pin-refused", ReasonRemoteUnreachable},
		"unreachable host":             {32, "mount.nfs: mount to server failed: No route to host", ReasonRemoteUnreachable},
		"cifs share absent":            {32, "mount error(2): No such file or directory", ReasonExportAbsent},
		"nfs ghost export (verbatim)":  {32, "mount.nfs: mounting remotesrv:/srv/ghost failed, reason given by server: No such file or directory", ReasonExportAbsent},
		"option rejected (verbatim)":   {32, "mount.nfs: an incorrect mount option was specified for /mnt/x", ReasonMountOptionRejected},
		"cifs option rejected":         {32, "mount error(22): Invalid argument", ReasonMountOptionRejected},
		"statd absent (verbatim)":      {32, "mount.nfs: rpc.statd is not running but is required for remote locking.\nmount.nfs: Either use '-o nolock' to keep locks local, or start statd.", ReasonServiceAbsent},
		"nfsd unregistered (verbatim)": {32, "mount.nfs: requested NFS version or transport protocol is not supported for /mnt/x", ReasonServiceAbsent},
		"cifs mountpoint absent":       {1, "Couldn't chdir to /mnt/cifs2: No such file or directory", ReasonMountPointAbsent},
		"unclassified":                 {32, "some totally novel kernel complaint", ReasonUnclassifiedRefusal},
		"unclassified exit code":       {32, "", ReasonUnclassifiedRefusal},
	}
	for name, c := range cases {
		t.Run(name, func(t *testing.T) {
			table := &tableStore{}
			run := newScriptedRun()
			m := newTestMounter(t, table, run)
			run.script = func(string) (executil.Result, error, bool) {
				return executil.Result{ExitCode: c.exit, Stderr: []byte(c.stderr)}, nil, true
			}
			_, err := m.Mount(context.Background(), nfsIntent(), nil)
			if reasonOf(t, err) != c.want {
				t.Fatalf("reason = %s (%v), want %s", reasonOf(t, err), err, c.want)
			}
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != CodeRemoteMountUnresolved {
				t.Fatalf("refusal code = %v, want %s", err, CodeRemoteMountUnresolved)
			}
			// detail 携带 stderr 首行(firstLine);多行 fixture 按首行断言。
			if !strings.Contains(e.Message, firstLine(c.stderr)) && c.stderr != "" {
				t.Fatalf("refusal must carry the stderr first line verbatim, got %q", e.Message)
			}
		})
	}
}

func TestMountKilledClassReobserves(t *testing.T) {
	t.Run("effect provably landed", func(t *testing.T) {
		// 类被杀但效果实际发生:重观察是决定性事实,结算成功(不盲重试)。
		table := &tableStore{}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		it := nfsIntent()
		it.MountPoint = "/mnt/nfs3"
		run.script = func(string) (executil.Result, error, bool) {
			table.add(goldenNFS3Line)
			return executil.Result{}, errs.E(executil.CodeUncertain, "killed"), true
		}
		rc, err := m.Mount(context.Background(), it, nil)
		if err != nil || !rc.Observation.Mounted {
			t.Fatalf("landed effect must settle, got %+v, %v", rc, err)
		}
		if run.called() != 1 {
			t.Fatalf("never blind-retry, calls = %v", run.calls)
		}
	})
	t.Run("effect provably absent", func(t *testing.T) {
		table := &tableStore{}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		run.script = func(string) (executil.Result, error, bool) {
			return executil.Result{}, errs.E(executil.CodeUncertain, "killed"), true
		}
		_, err := m.Mount(context.Background(), nfsIntent(), nil)
		if reasonOf(t, err) != ReasonMountInterrupted {
			t.Fatalf("want MOUNT_INTERRUPTED, got %v", err)
		}
		if run.called() != 1 {
			t.Fatalf("never blind-retry, calls = %v", run.calls)
		}
	})
	t.Run("re-observation itself broken", func(t *testing.T) {
		// 观察腿读不出挂载表:诚实上抛原始结局,不假装结论。表在写前
		// 观察时还可读,效果被杀之后才坏——只有重观察落到坏表上。
		table := &tableStore{}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		run.script = func(string) (executil.Result, error, bool) {
			table.failWith(errors.New("proc gone"))
			return executil.Result{}, errs.E(executil.CodeUncertain, "killed"), true
		}
		_, err := m.Mount(context.Background(), nfsIntent(), nil)
		if !errs.Is(err, executil.CodeUncertain) {
			t.Fatalf("original outcome must surface, got %v", err)
		}
	})
}

func TestMountCIFSSecretChannel(t *testing.T) {
	table := &tableStore{}
	run := newScriptedRun()
	m := newTestMounter(t, table, run)
	secret := []byte("s3cret-no-newline")

	t.Run("empty secret refused pre-spawn", func(t *testing.T) {
		_, err := m.Mount(context.Background(), cifsIntent(), nil)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
			t.Fatalf("empty secret must be SCHEMA_INVALID, got %v", err)
		}
		if run.called() != 0 {
			t.Fatalf("zero-effect refusal, calls = %v", run.calls)
		}
	})

	t.Run("delivery shape", func(t *testing.T) {
		run.script = func(string) (executil.Result, error, bool) {
			table.add(goldenCIFSLine)
			return executil.Result{ExitCode: 0, StdinComplete: true}, nil, true
		}
		it := cifsIntent()
		it.MountPoint = "/mnt/cifs" // golden 条目的挂载点
		rc, err := m.Mount(context.Background(), it, secret)
		if err != nil {
			t.Fatalf("cifs mount refused: %v", err)
		}
		if !rc.Observation.Mounted || rc.Observation.FSType != FSTypeCIFS {
			t.Fatalf("receipt = %+v", rc.Observation)
		}
		argv := run.argsOf[ClassCIFSMount]
		joined := strings.Join(argv, " ")
		if !strings.Contains(joined, "user=naslo") {
			t.Fatalf("argv must carry user=, got %v", argv)
		}
		if strings.Contains(joined, "pass=") || strings.Contains(joined, "cred=") {
			t.Fatalf("argv must never carry secrets, got %v", argv)
		}
		env := run.envOf[ClassCIFSMount]
		if len(env) != 1 || env[0] != "PASSWD_FD=0" {
			t.Fatalf("env = %v, want only PASSWD_FD=0", env)
		}
		if string(run.secret) != string(secret) {
			t.Fatalf("secret bytes must reach the channel verbatim")
		}
	})

	t.Run("undelivered secret poisons exit 0", func(t *testing.T) {
		// StdinComplete=false 的"成功退出"不可信(f7k.3 消费纪律)。
		table2 := &tableStore{}
		run2 := newScriptedRun()
		m2 := newTestMounter(t, table2, run2)
		run2.script = func(string) (executil.Result, error, bool) {
			return executil.Result{ExitCode: 0, StdinComplete: false}, nil, true
		}
		_, err := m2.Mount(context.Background(), cifsIntent(), secret)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
			t.Fatalf("want OPERATION_UNCERTAIN, got %v", err)
		}
	})
}

func TestUnmountFlow(t *testing.T) {
	ctx := context.Background()

	t.Run("not mounted", func(t *testing.T) {
		table := &tableStore{}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		err := m.Unmount(ctx, "/mnt/nothing")
		if reasonOf(t, err) != ReasonNotMounted || run.called() != 0 {
			t.Fatalf("want NOT_MOUNTED zero-effect, got %v calls=%v", err, run.calls)
		}
	})

	t.Run("foreign mount untouched", func(t *testing.T) {
		table := &tableStore{lines: []string{
			"30 1 0:20 / /mnt/local rw - ext4 /dev/sda1 rw",
		}}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		err := m.Unmount(ctx, "/mnt/local")
		if reasonOf(t, err) != ReasonNotRemoteMount || run.called() != 0 {
			t.Fatalf("want NOT_REMOTE_MOUNT zero-effect, got %v calls=%v", err, run.calls)
		}
	})

	t.Run("busy target (umount.nfs verbatim)", func(t *testing.T) {
		table := &tableStore{lines: []string{goldenNFS3Line}}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		run.script = func(class string) (executil.Result, error, bool) {
			if class != ClassNFSUmount {
				t.Fatalf("nfs entry must unmount via %s, got %s", ClassNFSUmount, class)
			}
			// 实测逐字:umount.nfs(nfs-utils)忙 = "device is busy" exit 16。
			return executil.Result{ExitCode: 16, Stderr: []byte("umount.nfs: /mnt/nfs3: device is busy")}, nil, true
		}
		err := m.Unmount(ctx, "/mnt/nfs3")
		if reasonOf(t, err) != ReasonTargetBusy {
			t.Fatalf("want TARGET_BUSY, got %v", err)
		}
		// busy 不是卸载成立:条目必须还在(脚本没动表)。
		if occ, _ := table.ReadMountTable(ctx); !strings.Contains(occ, "/mnt/nfs3") {
			t.Fatal("busy refusal must not have removed the entry")
		}
	})

	t.Run("busy target (util-linux umount verbatim)", func(t *testing.T) {
		table := &tableStore{lines: []string{goldenCIFSLine}}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		run.script = func(class string) (executil.Result, error, bool) {
			if class != ClassCIFSUmount {
				t.Fatalf("cifs entry must unmount via %s, got %s", ClassCIFSUmount, class)
			}
			// 实测逐字:util-linux umount 忙 = "target is busy." exit 32。
			return executil.Result{ExitCode: 32, Stderr: []byte("umount: /mnt/cifs: target is busy.")}, nil, true
		}
		if err := m.Unmount(ctx, "/mnt/cifs"); reasonOf(t, err) != ReasonTargetBusy {
			t.Fatalf("want TARGET_BUSY, got %v", err)
		}
	})

	t.Run("success settles from reobservation", func(t *testing.T) {
		table := &tableStore{lines: []string{goldenCIFSLine}}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		run.script = func(class string) (executil.Result, error, bool) {
			if class != ClassCIFSUmount {
				t.Fatalf("cifs entry must unmount via %s, got %s", ClassCIFSUmount, class)
			}
			table.removeMountPoint("/mnt/cifs")
			return executil.Result{ExitCode: 0}, nil, true
		}
		if err := m.Unmount(ctx, "/mnt/cifs"); err != nil {
			t.Fatalf("unmount refused: %v", err)
		}
		argv := run.argsOf[ClassCIFSUmount]
		if len(argv) != 1 || argv[0] != "/mnt/cifs" {
			t.Fatalf("umount argv = %v", argv)
		}
	})

	t.Run("exit 0 with persistent entry is uncertain", func(t *testing.T) {
		table := &tableStore{lines: []string{goldenNFS3Line}}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		run.script = func(string) (executil.Result, error, bool) {
			return executil.Result{ExitCode: 0}, nil, true // ACK 了但表没动
		}
		err := m.Unmount(ctx, "/mnt/nfs3")
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain {
			t.Fatalf("want OPERATION_UNCERTAIN, got %v", err)
		}
	})

	t.Run("unclassified refusal carries stderr", func(t *testing.T) {
		table := &tableStore{lines: []string{goldenNFS3Line}}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		run.script = func(string) (executil.Result, error, bool) {
			return executil.Result{ExitCode: 32, Stderr: []byte("umount: bad state")}, nil, true
		}
		err := m.Unmount(ctx, "/mnt/nfs3")
		if reasonOf(t, err) != ReasonUnclassifiedRefusal {
			t.Fatalf("want UNCLASSIFIED_REFUSAL, got %v", err)
		}
	})

	// naslo-udxt4:卸载命令被杀与 Mount 同纪律——重观察结算三态。
	t.Run("killed class, effect provably landed", func(t *testing.T) {
		table := &tableStore{lines: []string{goldenNFS3Line}}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		run.script = func(string) (executil.Result, error, bool) {
			table.removeMountPoint("/mnt/nfs3")
			return executil.Result{}, errs.E(executil.CodeUncertain, "killed"), true
		}
		if err := m.Unmount(ctx, "/mnt/nfs3"); err != nil {
			t.Fatalf("landed effect must settle, got %v", err)
		}
		if run.called() != 1 {
			t.Fatalf("never blind-retry, calls = %v", run.calls)
		}
	})
	t.Run("killed class, effect provably absent", func(t *testing.T) {
		table := &tableStore{lines: []string{goldenNFS3Line}}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		run.script = func(string) (executil.Result, error, bool) {
			return executil.Result{}, errs.E(executil.CodeUncertain, "killed"), true
		}
		err := m.Unmount(ctx, "/mnt/nfs3")
		if reasonOf(t, err) != ReasonUnmountInterrupted {
			t.Fatalf("want UNMOUNT_INTERRUPTED, got %v", err)
		}
		if run.called() != 1 {
			t.Fatalf("never blind-retry, calls = %v", run.calls)
		}
	})
	t.Run("killed class, re-observation itself broken", func(t *testing.T) {
		table := &tableStore{lines: []string{goldenNFS3Line}}
		run := newScriptedRun()
		m := newTestMounter(t, table, run)
		run.script = func(string) (executil.Result, error, bool) {
			table.failWith(errors.New("proc gone"))
			return executil.Result{}, errs.E(executil.CodeUncertain, "killed"), true
		}
		err := m.Unmount(ctx, "/mnt/nfs3")
		if !errs.Is(err, executil.CodeUncertain) {
			t.Fatalf("original outcome must surface, got %v", err)
		}
	})
}

func TestMounterRequiresObserver(t *testing.T) {
	if _, err := NewMounter(nil); err == nil {
		t.Fatal("observer-less mounter must refuse construction (纪律 7)")
	}
	if _, err := NewObserver(nil); err == nil {
		t.Fatal("reader-less observer must refuse construction")
	}
}
