package apps

// catalog_vertical_test.go — catalog 全链竖切(naslo-6xx.3 验收:
// 从源安装→启动→访问入口)。
//
//   - TestCatalogVerticalRealDocker:真 docker 子进程全链——httptest
//     TLS 目录源 → 向导安装(参数 → .env)→ 经 Runtime 接缝注入的
//     container.Provider 真实 compose up → HTTP GET 参数选定端口上的
//     入口,断言响应体。引擎在参数选定的端口上答出标记 = .env 注入被
//     真引擎证明(compose 声明无 :-default,没有 .env 这条 up 必然
//     不成)。门控:docker 二进制 + daemon + 本地缓存 busybox:latest
//     (无网主机 t.Skip 登记,6xx.1 vertical 同姿势)。
//   - TestCatalogVerticalFakeRuntime:无 docker 主机的同链形状钉测
//     (fake Runtime 三值回执 + 入口 URL 形状),恒跑。
//
// 依赖方向说明:adapter 只存在于本测试文件(测试侧把 providers/
// container 经 apps.Runtime 接缝注入,证明接缝对真实 provider 成立);
// 生产适配器是装配债(naslo-6xx.2 close note:cmd/nasd 接线,6xx.4/
// 装配票),域生产文件依旧零 providers import。

import (
	"context"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/providers/container"
	"naslo/internal/testutil"
)

// providerRuntime is the test-side adapter container.Provider → apps.
// Runtime (the production assembly will own this mapping; the receipt
// three-value contract is passed through verbatim, never folded).
type providerRuntime struct {
	p *container.Provider
}

func (a providerRuntime) Up(ctx context.Context, appID string) RuntimeReceipt {
	return mapReceipt(a.p.Up(ctx, appID))
}

func (a providerRuntime) Down(ctx context.Context, appID string) RuntimeReceipt {
	return mapReceipt(a.p.Down(ctx, appID))
}

func (a providerRuntime) Ps(ctx context.Context, appID string) RuntimeReceipt {
	return mapReceipt(a.p.Ps(ctx, appID))
}

func (a providerRuntime) Logs(ctx context.Context, appID, service string, tail int) RuntimeReceipt {
	r, err := a.p.Logs(ctx, appID, service, tail)
	out := RuntimeReceipt{
		Command: r.Command, AppID: r.AppID, Known: r.Known, LogText: r.Observed, Err: err,
		Redriven: r.Redriven, Adjudicated: r.Adjudicated, Parked: r.Parked,
	}
	if out.Err == nil {
		out.Err = r.Err
	}
	return out
}

func (a providerRuntime) Upgrade(ctx context.Context, appID string) RuntimeReceipt {
	return mapReceipt(a.p.Upgrade(ctx, appID))
}

func (a providerRuntime) Pull(ctx context.Context, appID string) RuntimeReceipt {
	return mapReceipt(a.p.Pull(ctx, appID))
}

func (a providerRuntime) ImageDigest(ctx context.Context, imageRef string) RuntimeReceipt {
	r, err := a.p.ImageDigest(ctx, imageRef)
	out := RuntimeReceipt{Command: r.Command, AppID: r.AppID, Known: r.Known, Digest: r.Observed, Err: err}
	if out.Err == nil {
		out.Err = r.Err
	}
	return out
}

// ProjectVolumes 投影卷读回(naslo-mcod DeleteData 结算腿):卷名逐字搬运。
func (a providerRuntime) ProjectVolumes(ctx context.Context, appID string) RuntimeReceipt {
	r, err := a.p.ProjectVolumes(ctx, appID)
	out := RuntimeReceipt{
		Command: r.Command, AppID: r.AppID, Known: r.Known, Err: err,
		Redriven: r.Redriven, Adjudicated: r.Adjudicated, Parked: r.Parked,
	}
	for _, v := range r.Observed {
		out.Volumes = append(out.Volumes, v.Name)
	}
	if out.Err == nil {
		out.Err = r.Err
	}
	return out
}

// Mounts 投影真实挂载读回(naslo-0g55d 数据映射运行时确认腿):逐容器
// 逐挂载行(engine 原词)逐字段搬运。
func (a providerRuntime) Mounts(ctx context.Context, appID string) RuntimeReceipt {
	r, err := a.p.ContainerMounts(ctx, appID)
	out := RuntimeReceipt{
		Command: r.Command, AppID: r.AppID, Known: r.Known, Err: err,
		Redriven: r.Redriven, Adjudicated: r.Adjudicated, Parked: r.Parked,
	}
	for _, mo := range r.Observed {
		obs := MountObservation{Container: mo.Container}
		for _, m := range mo.Mounts {
			obs.Mounts = append(obs.Mounts, ContainerMountState{
				Type: m.Type, Name: m.Name, Source: m.Source, Destination: m.Destination,
				Mode: m.Mode, RW: m.RW, Propagation: m.Propagation,
			})
		}
		out.Mounts = append(out.Mounts, obs)
	}
	if out.Err == nil {
		out.Err = r.Err
	}
	return out
}

func mapReceipt(r container.Receipt[[]container.ServiceState], err error) RuntimeReceipt {
	out := RuntimeReceipt{
		Command: r.Command, AppID: r.AppID, Known: r.Known, Err: err,
		Redriven: r.Redriven, Adjudicated: r.Adjudicated, Parked: r.Parked,
	}
	for _, s := range r.Observed {
		out.Services = append(out.Services, ServiceState{
			Service: s.Service, Container: s.Container, Image: s.Image,
			State: s.State, Health: s.Health, ExitCode: s.ExitCode,
		})
	}
	return out
}

// needRealDocker gates the real-engine leg: binary + reachable daemon +
// locally cached busybox:latest (network-free hosts skip with a recorded
// reason; 竖切纪律:不真拉外网镜像)。
func needRealDocker(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("docker")
	if err != nil {
		t.Skip("docker binary not available")
	}
	probeCtx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	if out, err := exec.CommandContext(probeCtx, bin, "version", "--format", "{{.Server.Version}}").CombinedOutput(); err != nil {
		t.Skipf("docker daemon not reachable: %v (%s)", err, out)
	}
	out, err := exec.Command(bin, "images", "-q", verticalImage).Output()
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		t.Skipf("image %q not cached locally (network-free vertical slices skip): %v", verticalImage, err)
	}
	// 启动时孤儿清点(naslo-d64h):被杀会话遗留的 nas-* compose 栈在起本
	// 轮栈之前回收(证据充分才回收:会话标记属主已死;活栈/无标记只报告)。
	// 不回收的遗留正是地址池耗尽连环红的根因。
	testutil.ReapOrphanStacks(t, bin)
	return bin
}

const (
	verticalImage     = "busybox:latest"
	verticalMarker    = "naslo-catalog-e2e"
	verticalParamName = "E2E_PORT"
)

// verticalIndex builds a one-entry catalog document whose compose serves
// an HTTP marker on ${E2E_PORT}:80 — the host port exists ONLY through
// the .env the wizard renders (no :-default in the declaration).
func verticalIndex(port int) string {
	compose := fmt.Sprintf(`services:
  web:
    image: %s
    command: ["sh", "-c", "mkdir -p /www && echo %s > /www/index.html && exec busybox httpd -f -p 80 -h /www"]
    ports:
      - "${%s}:80"
`, verticalImage, verticalMarker, verticalParamName)
	return fmt.Sprintf(`{
  "entries": [
    {
      "id": "e2e-web",
      "name": "Catalog E2E Web",
      "description": "vertical slice entry",
      "version": "1.0.0",
      "compose": %q,
      "params": [{"name": %q, "description": "host port", "required": true}],
      "entry": {"scheme": "http", "port": %d, "path": "/"}
    }
  ]
}`, compose, verticalParamName, port)
}

// mustFreePort grabs a free loopback port for the compose publish.
func mustFreePort(t *testing.T) int {
	t.Helper()
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		t.Fatalf("grab free port: %v", err)
	}
	port := l.Addr().(*net.TCPAddr).Port
	_ = l.Close()
	return port
}

// installVerticalEntry drives the wizard against the httptest TLS source
// and returns the result plus the entry URL shape the metadata declares.
func installVerticalEntry(t *testing.T, h *harness, port int) (CatalogInstallResult, string) {
	t.Helper()
	srv := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		_, _ = w.Write([]byte(verticalIndex(port)))
	}))
	t.Cleanup(srv.Close)
	c, err := NewCatalog(CatalogDeps{Service: h.svc, HTTPClient: srv.Client()})
	if err != nil {
		t.Fatalf("new catalog: %v", err)
	}
	src, err := c.AddSource(context.Background(),
		CatalogSourceSpec{Name: "e2e feed", URL: srv.URL}, OriginUser)
	if err != nil {
		t.Fatalf("add source: %v", err)
	}
	res, err := c.InstallFromCatalog(context.Background(), CatalogInstallSpec{
		SourceUID: src.UID,
		EntryID:   "e2e-web",
		Params:    map[string]string{verticalParamName: fmt.Sprint(port)},
	})
	if err != nil {
		t.Fatalf("wizard install: %v", err)
	}
	return res, fmt.Sprintf("http://127.0.0.1:%d/", port)
}

func TestCatalogVerticalFakeRuntime(t *testing.T) {
	h := newHarness(t)
	port := 18234
	// fake 回执带一个 running 服务(三值契约的 Known=true 臂,读回形状
	// 与 provider 逐字一致)。
	running := func(command, appID string) RuntimeReceipt {
		return okReceipt(command, appID, ServiceState{Service: "web", Container: "c", State: "running"})
	}
	h.installRuntime(&fakeRuntime{
		up:   func(appID string) RuntimeReceipt { return running("up", appID) },
		down: func(appID string) RuntimeReceipt { return okReceipt("down", appID) },
		ps:   func(appID string) RuntimeReceipt { return running("ps", appID) },
	})
	res, entryURL := installVerticalEntry(t, h, port)

	// 安装产物:compose 原文 + 参数 .env(缺一不可的全链起点)。
	placed, err := os.ReadFile(res.App.ComposePath)
	if err != nil {
		t.Fatalf("read placed compose: %v", err)
	}
	if !strings.Contains(string(placed), verticalParamName) {
		t.Fatalf("placed compose lost the parameter reference: %q", placed)
	}
	env, err := os.ReadFile(filepath.Join(filepath.Dir(res.App.ComposePath), envFileName))
	if err != nil {
		t.Fatalf("read .env: %v", err)
	}
	if string(env) != verticalParamName+"='18234'\n" {
		t.Fatalf(".env bytes = %q", env)
	}

	// 启动:Runtime 三值回执如实(Known=true,服务 running)。
	rec, err := h.svc.Start(context.Background(), res.App.UID)
	if err != nil {
		t.Fatalf("start: %v", err)
	}
	if !rec.Known || len(rec.Services) != 1 || rec.Services[0].State != "running" {
		t.Fatalf("start receipt = %+v", rec)
	}

	// 访问入口:URL 形状来自条目声明(scheme/port/path)。
	if entryURL != "http://127.0.0.1:18234/" {
		t.Fatalf("entry url = %q", entryURL)
	}
	if res.Entry.Entry == nil || res.Entry.Entry.Port != port || res.Entry.Entry.Path != "/" {
		t.Fatalf("entry metadata = %+v", res.Entry.Entry)
	}
}

func TestCatalogVerticalRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	h := newHarness(t)
	port := mustFreePort(t)
	res, entryURL := installVerticalEntry(t, h, port)

	// 真引擎装配:测试侧把 provider 经 Runtime 接缝注入(生产适配器属
	// 装配债;见文件头注)。compose 注册用安装落盘的托管 compose 文件。
	reg := container.NewMapRegistry()
	if err := reg.Register(container.Spec{AppID: res.App.UID, ComposeFile: res.App.ComposePath}); err != nil {
		t.Fatalf("register compose spec: %v", err)
	}
	p, err := container.New(container.Config{Bin: bin, Registry: reg})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	h.installRuntime(providerRuntime{p: p})
	t.Cleanup(func() {
		if _, err := h.svc.Stop(context.Background(), res.App.UID); err != nil {
			t.Logf("cleanup stop: %v", err)
		}
	})

	// 全链第 2 步:启动。成功以 ps 读回复核(引擎事实,不以 stdout)。
	rec, err := h.svc.Start(context.Background(), res.App.UID)
	if err != nil {
		t.Fatalf("start: %v (receipt=%+v)", err, rec)
	}
	if !rec.Known || len(rec.Services) != 1 || rec.Services[0].State != "running" {
		t.Fatalf("start receipt = %+v", rec)
	}

	// 全链第 3 步:访问入口。HTTP GET 参数选定的端口——引擎在参数端口
	// 上答出标记 = .env 注入被真引擎证明(声明无 :-default,没有 .env
	// 这条 up 不会成);入口 URL 形状来自条目 thin metadata。
	client := &http.Client{Timeout: 5 * time.Second}
	resp, err := client.Get(entryURL)
	if err != nil {
		t.Fatalf("GET entry %s: %v", entryURL, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("GET entry %s = HTTP %d, want 200", entryURL, resp.StatusCode)
	}
	buf := make([]byte, 256)
	n, _ := resp.Body.Read(buf)
	if !strings.Contains(string(buf[:n]), verticalMarker) {
		t.Fatalf("entry body = %q, want the vertical marker", buf[:n])
	}

	// 观察面:基本状态靠引擎读回呈现(§7)。
	obs, err := h.svc.ObserveRuntime(context.Background(), res.App.UID)
	if err != nil || !obs.Known || obs.Services[0].State != "running" {
		t.Fatalf("observe = %+v err=%v", obs, err)
	}

	// 停止:Down 后 ps 读回证明项目缺席(幂等拆除,引擎读回)。
	stop, err := h.svc.Stop(context.Background(), res.App.UID)
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if !stop.Known || len(stop.Services) != 0 {
		t.Fatalf("stop receipt = %+v, want proven absence", stop)
	}
}
