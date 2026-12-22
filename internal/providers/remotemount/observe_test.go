package remotemount

// 观察面单测:扫描器以 testdata 的真机 golden(2026-10-05 容器内真实挂载
// 逐字捕获,证据链存 bd 票 naslo-d3z.4)为锚;投影/拒绝/探针用注入的
// 挂载表替身与脚本化 run 缝,不碰内核。

import (
	"context"
	"errors"
	"os"
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// tableStore 是可变的挂载表替身:测试里"效果腿"改表、"观察腿"读表,
// 模拟内核挂载表是唯一被写的东西。
type tableStore struct {
	mu      sync.Mutex
	lines   []string
	readErr error
}

func (t *tableStore) ReadMountTable(context.Context) (string, error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	if t.readErr != nil {
		return "", t.readErr
	}
	return strings.Join(t.lines, "\n") + "\n", nil
}

func (t *tableStore) add(line string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.lines = append(t.lines, line)
}

func (t *tableStore) removeMountPoint(mp string) {
	t.mu.Lock()
	defer t.mu.Unlock()
	var kept []string
	for _, l := range t.lines {
		if fields := strings.Fields(l); len(fields) > 4 && fields[4] == mp {
			continue
		}
		kept = append(kept, l)
	}
	t.lines = kept
}

func (t *tableStore) failWith(err error) {
	t.mu.Lock()
	defer t.mu.Unlock()
	t.readErr = err
}

// 真 golden 里的两行(逐字取自 testdata,词形锚)。
const (
	goldenNFS3Line  = "554 959 0:140 / /mnt/nfs3 rw,relatime - nfs remotesrv:/srv/export rw,vers=3,rsize=1048576,wsize=1048576,namlen=255,hard,nolock,fatal_neterrors=ENETDOWN:ENETUNREACH,proto=tcp,timeo=600,retrans=2,sec=sys,mountaddr=172.30.0.2,mountvers=3,mountport=20048,mountproto=udp,local_lock=all,addr=172.30.0.2"
	goldenCIFSLine  = "481 959 0:136 / /mnt/cifs rw,relatime - cifs //remotesrv/smbshare rw,vers=3.1.1,cache=strict,upcall_target=app,username=naslo,uid=0,noforceuid,gid=0,noforcegid,addr=172.30.0.2,file_mode=0755,dir_mode=0755,soft,nounix,serverino,mapposix,reparse=nfs,nativesocket,symlink=native,rsize=4194304,wsize=4194304,bsize=1048576,echo_interval=60,actimeo=1,closetimeo=1"
	goldenNFS4Style = "555 959 0:141 / /mnt/nfs4 rw,relatime - nfs4 remotesrv:/srv/export rw,vers=4.2,sec=sys,addr=172.30.0.2"
)

// loadGolden 读 testdata 的真机 golden 并剥掉注释行(注释是给人的证据链
// 头,不是挂载表行)。
func loadGolden(t *testing.T, name string) string {
	t.Helper()
	raw, err := os.ReadFile("testdata/" + name)
	if err != nil {
		t.Fatalf("golden %s unreadable: %v", name, err)
	}
	var kept []string
	for _, line := range strings.Split(string(raw), "\n") {
		if strings.HasPrefix(line, "#") {
			continue
		}
		kept = append(kept, line)
	}
	return strings.Join(kept, "\n")
}

func TestScanGoldenNFS3(t *testing.T) {
	entries := scanEntries(loadGolden(t, "mountinfo-nfs3.golden"))
	if len(entries) != 1 {
		t.Fatalf("golden scan = %d entries, want 1", len(entries))
	}
	e := entries[0]
	if e.MountPoint != "/mnt/nfs3" || e.FSType != FSTypeNFS ||
		e.Source != "remotesrv:/srv/export" {
		t.Fatalf("golden entry = %+v", e)
	}
	if !strings.Contains(e.Options, "vers=3") || strings.Contains(e.Options, "password") {
		t.Fatalf("golden options corrupted: %q", e.Options)
	}
}

func TestScanGoldenCIFS(t *testing.T) {
	entries := scanEntries(loadGolden(t, "mountinfo-cifs.golden"))
	if len(entries) != 1 {
		t.Fatalf("golden scan = %d entries, want 1", len(entries))
	}
	e := entries[0]
	if e.MountPoint != "/mnt/cifs" || e.FSType != FSTypeCIFS ||
		e.Source != "//remotesrv/smbshare" {
		t.Fatalf("golden entry = %+v", e)
	}
	// 秘密卫生:真条目带 username= 但永不带密码。
	if !strings.Contains(e.Options, "username=naslo") {
		t.Fatalf("golden options lost username: %q", e.Options)
	}
}

func TestScanEntriesOrderDedupAndTolerance(t *testing.T) {
	raw := strings.Join([]string{
		"30 1 0:20 / / rw - ext4 /dev/sda1 rw",                    // 本地族(在先)
		"31 1 0:21 / /mnt/nfs4 rw - nfs4 srv:/export rw,vers=4.2", // nfs4
		"32 1 0:22 / /mnt/x rw - tmpfs tmpfs rw",                  // 词表外夹层
		"33 1 0:23 / /mnt/nfs3 rw - nfs srv:/export rw,vers=3",    // nfs
		"34 1 0:24 / /mnt/nfs3 rw - nfs other:/export rw,vers=3",  // 叠挂:保留首条
		"", // 空行:噪声
		"36 1 0:25 /data /mnt/esc rw - nfs srv:/ex rw", // 正常行
		"37 1 0:26 / /mnt/nosuper rw - proc proc",      // 无 super 选项:合法
		"38 1 0:27 / /mnt/broken rw",                   // 无 "-" 分隔:噪声
	}, "\n")
	entries := scanEntries(raw)
	var got []string
	for _, e := range entries {
		got = append(got, e.MountPoint)
	}
	want := []string{"/", "/mnt/nfs4", "/mnt/x", "/mnt/nfs3", "/mnt/esc", "/mnt/nosuper"}
	if len(got) != len(want) {
		t.Fatalf("scan = %v, want %v", got, want)
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("scan order = %v, want %v (行序纪律)", got, want)
		}
	}
	// 叠挂首条:source 是第一个挂载者的。
	for _, e := range entries {
		if e.MountPoint == "/mnt/nfs3" && e.Source != "srv:/export" {
			t.Fatalf("stacked entry kept the wrong one: %+v", e)
		}
		if e.MountPoint == "/mnt/nosuper" && e.Options != "" {
			t.Fatalf("missing super options must yield empty options, got %q", e.Options)
		}
	}
}

func TestScanEscapedMountPoint(t *testing.T) {
	// /mnt/my\040share(空格转义)→ /mnt/my share。
	raw := "40 1 0:30 / /mnt/my\\040share rw - nfs srv:/export rw,vers=3"
	entries := scanEntries(raw)
	if len(entries) != 1 || entries[0].MountPoint != "/mnt/my share" {
		t.Fatalf("escaped mount point = %+v", entries)
	}
}

func TestObserveProjectsRemoteFamilyOnly(t *testing.T) {
	table := &tableStore{lines: []string{
		"30 1 0:20 / /mnt/local rw - ext4 /dev/sda1 rw",
		goldenNFS3Line,
	}}
	o, err := NewObserver(table)
	if err != nil {
		t.Fatal(err)
	}
	// 远程条目:Mounted=true。
	obs, err := o.Observe(context.Background(), "/mnt/nfs3")
	if err != nil || !obs.Mounted || obs.FSType != FSTypeNFS {
		t.Fatalf("remote observe = %+v, %v", obs, err)
	}
	// 词表外占用者:Mounted=false(不是远程条目),但不是错误。
	obs, err = o.Observe(context.Background(), "/mnt/local")
	if err != nil || obs.Mounted {
		t.Fatalf("foreign observe must be (Mounted=false, nil), got %+v, %v", obs, err)
	}
	// 没挂:观察事实,不是错误。
	obs, err = o.Observe(context.Background(), "/mnt/nothing")
	if err != nil || obs.Mounted || obs.MountPoint != "/mnt/nothing" {
		t.Fatalf("absent observe = %+v, %v", obs, err)
	}
}

func TestObserveReaderFailureFailsClosed(t *testing.T) {
	table := &tableStore{readErr: errors.New("proc gone")}
	o, _ := NewObserver(table)
	_, err := o.Observe(context.Background(), "/mnt/nfs3")
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeObservationStale {
		t.Fatalf("unreadable table must be OBSERVATION_STALE, got %v", err)
	}
}

func TestObserveAllOrderFamilyOnly(t *testing.T) {
	table := &tableStore{lines: []string{
		goldenNFS3Line,
		"30 1 0:20 / /mnt/local rw - ext4 /dev/sda1 rw",
		goldenCIFSLine,
		goldenNFS4Style,
	}}
	o, _ := NewObserver(table)
	obs, err := o.ObserveAll(context.Background())
	if err != nil {
		t.Fatal(err)
	}
	if len(obs) != 3 {
		t.Fatalf("ObserveAll = %d entries, want 3", len(obs))
	}
	wantMP := []string{"/mnt/nfs3", "/mnt/cifs", "/mnt/nfs4"}
	for i, o2 := range obs {
		if o2.MountPoint != wantMP[i] || !o2.Mounted {
			t.Fatalf("entry %d = %+v, want %s mounted (行序)", i, o2, wantMP[i])
		}
	}
}

func TestRequireRemoteMountRefusals(t *testing.T) {
	table := &tableStore{lines: []string{
		"30 1 0:20 / /mnt/local rw - ext4 /dev/sda1 rw",
		goldenNFS3Line,
	}}
	o, _ := NewObserver(table)
	ctx := context.Background()

	_, err := o.RequireRemoteMount(ctx, "/mnt/nothing")
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != ReasonNotMounted {
		t.Fatalf("absent want NOT_MOUNTED, got %v", err)
	}
	_, err = o.RequireRemoteMount(ctx, "/mnt/local")
	if !errors.As(err, &e) || e.Details["reason"] != ReasonNotRemoteMount {
		t.Fatalf("foreign want NOT_REMOTE_MOUNT, got %v", err)
	}
	entry, err := o.RequireRemoteMount(ctx, "/mnt/nfs3")
	if err != nil || !entry.Mounted || entry.FSType != FSTypeNFS {
		t.Fatalf("remote entry = %+v, %v", entry, err)
	}
}

func TestOccupiedSeesAnyFilesystem(t *testing.T) {
	table := &tableStore{lines: []string{
		"30 1 0:20 / /mnt/local rw - ext4 /dev/sda1 rw",
		goldenNFS3Line,
	}}
	o, _ := NewObserver(table)
	ctx := context.Background()

	occ, err := o.Occupied(ctx, "/mnt/local")
	if err != nil || !occ.Present || occ.FSType != "ext4" {
		t.Fatalf("local occupation = %+v, %v", occ, err)
	}
	occ, err = o.Occupied(ctx, "/mnt/nothing")
	if err != nil || occ.Present {
		t.Fatalf("free target = %+v, %v", occ, err)
	}
}

func TestUnescapeMountField(t *testing.T) {
	cases := map[string]string{
		"/mnt/plain":      "/mnt/plain",
		"/mnt/my\\040dir": "/mnt/my dir",
		"/mnt/tab\\011x":  "/mnt/tab\tx",
		"/mnt/bs\\134dir": "/mnt/bs\\dir",
		"/mnt/trunc\\04":  "/mnt/trunc\\04", // 非三位:原样
		"/mnt/esc\\0xy":   "/mnt/esc\\0xy",  // 非八进制:原样
	}
	for in, want := range cases {
		if got := unescapeMountField(in); got != want {
			t.Fatalf("unescape(%q) = %q, want %q", in, got, want)
		}
	}
}

// typedKill 构造一个 executil 效果腿被杀的脚本结局(nfs/smb control 同款)。
func typedKill(code errs.Code) func() (executil.Result, error) {
	return func() (executil.Result, error) {
		return executil.Result{}, errs.E(code, "killed before any exit status was observable")
	}
}

func exitCode(code int, stderr string) func() (executil.Result, error) {
	return func() (executil.Result, error) {
		return executil.Result{ExitCode: code, Stderr: []byte(stderr)}, nil
	}
}

func TestProbeOutcomes(t *testing.T) {
	table := &tableStore{lines: []string{
		"30 1 0:20 / /mnt/local rw - ext4 /dev/sda1 rw",
		goldenNFS3Line,
	}}
	o, _ := NewObserver(table)
	ctx := context.Background()

	setRun := func(f func() (executil.Result, error)) {
		o.run = func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			if class != ClassReachProbe {
				t.Fatalf("probe must use %s, got %s", ClassReachProbe, class)
			}
			return f()
		}
	}

	setRun(func() (executil.Result, error) { return executil.Result{ExitCode: 0}, nil })
	r, err := o.Probe(ctx, "/mnt/nfs3")
	if err != nil || !r.Reachable {
		t.Fatalf("stat ok = %+v, %v", r, err)
	}

	setRun(exitCode(1, "stat: cannot statx '/mnt/nfs3': Input/output error"))
	r, err = o.Probe(ctx, "/mnt/nfs3")
	if err != nil || r.Reachable || r.Reason != ReasonProbeFailed ||
		!strings.Contains(r.Detail, "Input/output error") {
		t.Fatalf("fast error = %+v, %v", r, err)
	}

	setRun(typedKill(executil.CodeTimeout))
	r, err = o.Probe(ctx, "/mnt/nfs3")
	if err != nil || r.Reachable || r.Reason != ReasonProbeNoAnswer {
		t.Fatalf("timeout = %+v, %v (硬挂载挂到被杀 = 预算内未应答)", r, err)
	}

	setRun(typedKill(executil.CodeUncertain))
	_, err = o.Probe(ctx, "/mnt/nfs3")
	if !errs.Is(err, executil.CodeUncertain) {
		t.Fatalf("non-probe kill must propagate as observation infrastructure failure, got %v", err)
	}

	// 词表外挂载点:探针拒绝触碰。
	_, err = o.Probe(ctx, "/mnt/local")
	var e *errs.Error
	if !errors.As(err, &e) || e.Details["reason"] != ReasonNotRemoteMount {
		t.Fatalf("foreign probe want NOT_REMOTE_MOUNT, got %v", err)
	}
}
