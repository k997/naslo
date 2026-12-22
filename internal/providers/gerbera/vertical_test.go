package gerbera

// 真机竖切(naslo-lim.7 验收;docs/lessons 原则 9:后端行为实机钉死)。
// 隔离 Gerbera 2.5.0 真容器(docker.io/gerbera/gerbera@sha256:ae15b8ee…,
// 镜像在竖切前预拉取),以生产命令类(deploy/stop/state 的 executil 类,
// init 自注册)与生产 Lifecycle(authorize 缝 = 已授权面)驱动全链:
//
//	登记身份(plan 锚 + 指纹判据)→ plan 提交(ExpectedDigest 基线缝)
//	→ Apply(授权闸/备份/原子写/读回复核)→ Deploy(引擎闸/占用闸/
//	重建/门面结算)→ 门面 L1(description.xml 友好名/UDN 核对)→
//	SSDP M-SEARCH 发现(python 客户端替身,同一 wire 序列:发现→描述→
//	CDS 遍历→媒体字节拉取比对)→ 未授权内容不可见(授权边界)→
//	外部修改漂移(手改 config 的 L3 诊断)→ stop → 容器缺席。
//
// docker 缺席的宿主:显式 t.Skip 登记原因(不是绿,是环境缺席;解析与
// 证据形状在本包其余钉测独立钉死,不因跳过而缺)。
//
// DLNA 客户端口径(票面验收的替代口径,如实登记):真 DLNA 控点不在本
// 测试环境;SSDP NOTIFY/M-SEARCH 是 UDP 组播协议,本竖切以 python 脚本
// 实现 M-SEARCH 发现 → description.xml 取回 → CDS Browse 遍历 → res URL
// 字节拉取比对,与真客户端走同一 wire 序列,作为「DLNA 客户端发现并播
// 放授权内容」的最低等价。
//
// 端口纪律:声明端口与 SSDP 1900 由 freePort 与本机现状决定;UDP 1900
// 的外部占用不阻塞部署(实测协作共存合法,doc.go)——竖切对 1900 占用
// 只记录 Occupancy 事实,结算以门面为准。本竖切不重建非协作 1900 占用
// 腿(UPNP_E_SOCKET_BIND 重试循环已在本宿主 2026-10-07 实测逐字钉死于
// doc.go;重建需要长期持有 1900 的外部进程,污染共享宿主)。

import (
	"bytes"
	"context"
	"fmt"
	"io"
	"math/rand"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/executil"
	"naslo/internal/providers/instance"
	"naslo/internal/sqlite"
)

// 钉版镜像(2026-10-07 拉取;浮动 tag 是供应链谎言,plan 校验拒绝)。
const verticalImage = "gerbera/gerbera@sha256:ae15b8ee665d929405c0e634064ad371c3884840a909e5bac96517848ababc32"

// Gerbera is reached by its host interface address. Its local HTTP surface
// must not be sent through the developer machine's environment proxy.
var gerberaHTTPClient = &http.Client{Transport: &http.Transport{Proxy: nil}}

func dockerAvailable(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("docker"); err != nil {
		t.Skipf("docker absent on this host: %v (the vertical legs need a real gerbera container)", err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 15*time.Second)
	defer cancel()
	out, err := exec.CommandContext(ctx, "docker", "version", "--format", "{{.Server.Version}}").CombinedOutput()
	if err != nil {
		t.Skipf("docker daemon unreachable: %v: %s", err, bytes.TrimSpace(out))
	}
	if out, err := exec.Command("docker", "image", "inspect", verticalImage).CombinedOutput(); err != nil {
		t.Skipf("image %s not pre-pulled on this host: %v: %s (the vertical needs it; pull it and re-run)", verticalImage, err, bytes.TrimSpace(out))
	}
}

// verticalFixture 是一次竖切的全部素材(隔离目录 + 授权面 + 生产形状
// 文件面/生命周期)。
type verticalFixture struct {
	t         *testing.T
	root      string
	w         *gerberaTestWiring
	in        ConfigInput
	name      string
	authMedia string // 授权内容源目录
	deniedDir string // 未授权目录(绝不挂载)
	port      int
}

// gerberaTestWiring 是竖切的最小装配形状(登记 + 授权面 + 文件面 +
// 生产生命周期;cmd/nasd/gerberawiring.go 的生产装配在测试里以同构形状
// 驱动——装配函数在 main 包,本包按同一缝序驱动 Provider 面全链)。
type gerberaTestWiring struct {
	db      *sqlite.DB
	uid     string
	paths   Paths
	dataDir string
	life    Lifecycle
}

func newTestWiring(t *testing.T, root string) *gerberaTestWiring {
	t.Helper()
	dir, err := os.MkdirTemp("", "naslo-gerbera-vertical-authz-")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { os.RemoveAll(dir) })
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(dir, "authz.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open authz db: %v", err)
	}
	uid := instance.MintUID()
	fp, err := InstanceFingerprint(root, uid)
	if err != nil {
		t.Fatal(err)
	}
	if _, _, err := instance.Register(context.Background(), db, instance.Spec{
		UID: uid, Provider: ProviderKind, BackendIdentity: fp,
		Creation: instance.CreationNASCreated, CreationMarker: filepath.Join(root, "plan.json"),
	}); err != nil {
		t.Fatalf("register: %v", err)
	}
	configDir := filepath.Join(root, "config")
	dataDir := filepath.Join(root, "data")
	for _, d := range []string{configDir, dataDir} {
		if err := os.MkdirAll(d, 0o700); err != nil {
			t.Fatal(err)
		}
	}
	paths := Paths{PlanPath: filepath.Join(root, "plan.json"), ConfigPath: filepath.Join(configDir, "config.xml")}
	return &gerberaTestWiring{
		db: db, uid: uid, paths: paths, dataDir: dataDir,
		life: NewLifecycle(),
	}
}

// applyProduction 是生产 Apply 全链(身份闸 → 基线缝 → 缝内 Apply):与
// cmd/nasd/gerberawiring.go 的 ApplyPlan 同缝序(装配函数在 main 包,
// 同缝序在 Provider 包复驱)。
func (w *gerberaTestWiring) applyProduction(t *testing.T, in ConfigInput) ApplyReceipt {
	t.Helper()
	ctx := context.Background()
	if _, statErr := os.Stat(w.paths.PlanPath); statErr == nil {
		ev, err := AttestInstance(w.paths.PlanPath)
		if err != nil {
			t.Fatalf("identity gate: %v", err)
		}
		if _, err := instance.AuthorizeWrite(ctx, w.db, w.uid, ev); err != nil {
			t.Fatalf("identity gate: %v", err)
		}
	}
	expectedPlan := ""
	if raw, err := os.ReadFile(w.paths.PlanPath); err == nil {
		expectedPlan = Digest(string(raw))
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	expectedConfig := ""
	if raw, err := os.ReadFile(w.paths.ConfigPath); err == nil {
		expectedConfig = Digest(string(raw))
	} else if !os.IsNotExist(err) {
		t.Fatal(err)
	}
	if expectedPlan == "" {
		// 首落盘:config 必须不在场(缝的空基线纪律)。
		if _, err := os.Stat(w.paths.ConfigPath); err == nil {
			os.Remove(w.paths.ConfigPath)
		}
	}
	r, err := Apply(w.paths, in, ApplyBaselines{PlanDigest: expectedPlan, ConfigDigest: expectedConfig})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	return r
}

func TestVerticalRealGerberaDLNA(t *testing.T) {
	dockerAvailable(t)
	ctx := context.Background()
	root := t.TempDir()

	authMedia := filepath.Join(root, "srv", "music")
	deniedDir := filepath.Join(root, "srv", "denied")
	if err := os.MkdirAll(authMedia, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.MkdirAll(deniedDir, 0o755); err != nil {
		t.Fatal(err)
	}
	seed := "naslo gerbera vertical probe - authorized content bytes\r\nID3\x00\x00\x00\x00\x00\x00\x00\x00\x00\x00"
	if err := os.WriteFile(filepath.Join(authMedia, "probe-track.mp3"), []byte(seed), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(deniedDir, "secret.txt"), []byte("unauthorized content must not be visible"), 0o644); err != nil {
		t.Fatal(err)
	}

	w := newTestWiring(t, root)
	port := verticalFreePort(t)
	in := ConfigInput{
		InstanceUID:  w.uid,
		FriendlyName: "naslo-vertical-media",
		Port:         port,
		Image:        verticalImage,
		Sources: []Source{
			{FolderUID: "sf-verticalauth00000000001", Name: "music", HostPath: authMedia},
		},
	}
	fx := &verticalFixture{t: t, root: root, w: w, in: in, name: mustContainerName(w.uid), authMedia: authMedia, deniedDir: deniedDir, port: port}

	// ── 1. plan 提交 + Apply(ExpectedDigest 基线缝)────────────────────
	r := w.applyProduction(t, in)
	if r.State != StateApplied {
		t.Fatalf("first landing must apply, got state=%q detail=%q", r.State, r.Detail)
	}

	// ── 2. 首落盘后身份证据可验(plan 锚)────────────────────────────
	ev, err := AttestInstance(w.paths.PlanPath)
	if err != nil {
		t.Fatalf("attest after landing: %v", err)
	}
	if _, err := instance.VerifyIdentity(ctx, w.db, w.uid, ev); err != nil {
		t.Fatalf("verify identity after landing: %v", err)
	}

	// ── 3. Deploy(引擎闸/占用闸/重建/门面结算)────────────────────────
	deploy, err := w.life.Deploy(ctx, fx.name, in, w.paths, w.dataDir, port)
	if err != nil {
		t.Fatalf("deploy: %v", err)
	}
	t.Cleanup(func() { _, _ = w.life.Stop(context.Background(), fx.name) })
	if deploy.State != "deployed" {
		t.Fatalf("deploy must settle deployed, got state=%q detail=%q occ=%+v", deploy.State, deploy.Detail, deploy.Occupancy)
	}
	// 回执的占用表是部署前观察(闸的输入):TCP 声明端口必须无占用
	// (否则 DeployBlock 已拒);UDP 1900 的占用在部署后观察核对。
	if deploy.Occupancy.TCPOccupied {
		t.Fatalf("the deploy ran with a foreign listener on the declared port: %+v", deploy.Occupancy)
	}
	t.Logf("deploy receipt: face=%s detail=%s pre-deploy occupancy=%+v", deploy.Face.Outcome, deploy.Detail, deploy.Occupancy)

	// ── 4. 完整观察(门面/文件/容器/占用轴)──────────────────────────
	obs, err := w.observeFull(ctx, in)
	if err != nil {
		t.Fatalf("observe: %v", err)
	}
	if obs.Availability != "Available" {
		t.Fatalf("the live instance must observe Available, got %q (face=%+v container=%+v)", obs.Availability, obs.Face, obs.Container)
	}
	if obs.Face.ObservedFriendlyName != in.FriendlyName {
		t.Fatalf("the face friendly name must equal the declared one, got %q", obs.Face.ObservedFriendlyName)
	}
	wantUDN, _ := UDN(w.uid)
	if obs.Face.ObservedUDN != wantUDN {
		t.Fatalf("the face UDN must be the uid derivation, got %q want %q", obs.Face.ObservedUDN, wantUDN)
	}
	// 实测:在跑的 gerbera 持 UDP 1900(ssdp join,0.0.0.0 与 [::] 行,
	// 无进程归属——容器进程对宿主 ss 不可归属)。
	if !obs.Occupancy.UDPOccupied {
		t.Fatalf("a live gerbera must hold UDP 1900 (ssdp join), got %+v", obs.Occupancy)
	}

	// ── 5. SSDP M-SEARCH 发现 + 描述 + CDS 遍历 + 媒体字节拉取(替代口径)──
	host := loopbackHost(t)
	discovered := fx.ssdpDiscover(host, "naslo-vertical-media")
	descURL := fmt.Sprintf("http://%s/upnp/description.xml", net.JoinHostPort(host, fmt.Sprint(port)))
	if discovered != descURL {
		t.Fatalf("ssdp discovery must answer the declared face, got %q want %q", discovered, descURL)
	}
	resURL := fx.cdsFirstItemResURL(host)
	got := fx.fetchBytes(resURL)
	if string(got) != seed {
		t.Fatalf("the media fetch must return byte-identical content, got %d bytes: %q", len(got), got)
	}
	t.Logf("playback leg: %s -> %d byte-identical bytes", resURL, len(got))

	// ── 6. 未授权内容不可见(授权边界)────────────────────────────────
	listing := fx.cdsFullListing(host)
	if strings.Contains(listing, "secret") {
		t.Fatalf("the unauthorized directory's content must not appear in the CDS tree:\n%s", listing)
	}
	// object id 直接猜测:缺席内容 404 形状。
	unknownURL := fmt.Sprintf("http://%s/media/object_id/424242/res_id/0/group/default/ext/file.txt", net.JoinHostPort(host, fmt.Sprint(port)))
	resp, err := gerberaHTTPClient.Get(unknownURL)
	if err != nil {
		t.Fatalf("guess fetch: %v", err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNotFound {
		t.Fatalf("a guessed object id must 404, got HTTP %d", resp.StatusCode)
	}

	// ── 7. 外部修改漂移(手改 config → L3 诊断;无热加载钉死)──────────
	handEdited := strings.Replace(string(mustRead(t, w.paths.ConfigPath)), "naslo-vertical-media", "hand-edited-name", 1)
	if err := os.WriteFile(w.paths.ConfigPath, []byte(handEdited), 0o600); err != nil {
		t.Fatal(err)
	}
	obs2, err := w.observeFull(ctx, in)
	if err != nil {
		t.Fatalf("observe after drift: %v", err)
	}
	if obs2.RenderedConfig.Outcome != BytesDrift || !strings.Contains(obs2.RenderedConfig.Diagnosis, "different managed values") {
		t.Fatalf("a hand edit must diagnose managed-value drift, got %+v", obs2.RenderedConfig)
	}
	// 运行中容器继续服务旧代际(无热加载,实测钉死):门面友好名不变。
	p, err := ProbeFace(ctx, "", port, "naslo-vertical-media", wantUDN)
	if err != nil {
		t.Fatal(err)
	}
	if p.Outcome != FaceServed {
		t.Fatalf("the running container must keep serving the old generation (no hot reload), got %+v", p)
	}

	// ── 8. 重提交(有意重基:读到的当前态就是提交基线)→ Deploy 重建 ──
	fixed := strings.Replace(handEdited, "hand-edited-name", "naslo-vertical-media", 1)
	if err := os.WriteFile(w.paths.ConfigPath, []byte(fixed), 0o600); err != nil {
		t.Fatal(err)
	}
	in2 := in
	in2.FriendlyName = "naslo-vertical-media-v2"
	r2 := w.applyProduction(t, in2)
	if r2.State != StateApplied {
		t.Fatalf("resubmit on the current generation must apply, got %q %q", r2.State, r2.Detail)
	}
	deploy2, err := w.life.Deploy(ctx, fx.name, in2, w.paths, w.dataDir, port)
	if err != nil {
		t.Fatalf("redeploy: %v", err)
	}
	if deploy2.State != "deployed" {
		t.Fatalf("redeploy must settle deployed, got %q %q", deploy2.State, deploy2.Detail)
	}
	if deploy2.Face == nil || deploy2.Face.ObservedFriendlyName != "naslo-vertical-media-v2" {
		t.Fatalf("the rebuilt container must serve the new generation, got %+v", deploy2.Face)
	}

	// ── 9. stop → 容器缺席(完成证明在观察)──────────────────────────
	st, err := w.life.Stop(ctx, fx.name)
	if err != nil {
		t.Fatalf("stop: %v", err)
	}
	if st.Present {
		t.Fatalf("the container must be absent after stop, got %+v", st)
	}
	deadline := time.Now().Add(10 * time.Second)
	for {
		conn, err := net.DialTimeout("tcp", net.JoinHostPort(host, fmt.Sprint(port)), time.Second)
		if err != nil {
			if !strings.Contains(err.Error(), "refused") {
				t.Fatalf("post-stop dial = %v, want connection refused", err)
			}
			break // refused = 无监听者(正面负证据)
		}
		conn.Close()
		if time.Now().After(deadline) {
			t.Fatal("the port still answers after the stop — the stop is not proven")
		}
		time.Sleep(200 * time.Millisecond)
	}
}

// observeFull 是竖切的完整观察(装配 observe 的同缝序)。
func (w *gerberaTestWiring) observeFull(ctx context.Context, in ConfigInput) (Observation, error) {
	planBytes, configBytes, err := ReadManagedFiles(w.paths)
	if err != nil {
		return Observation{}, err
	}
	obs, err := ObserveFiles(in, planBytes, configBytes)
	if err != nil {
		return Observation{}, err
	}
	st, err := w.life.State(ctx, mustContainerName(w.uid))
	if err != nil {
		return Observation{}, err
	}
	obs.Container = st
	occ, err := ObserveOccupancy(ctx, productionSSForTest, in.Port)
	if err != nil {
		return Observation{}, err
	}
	obs.Occupancy = occ
	face, err := ProbeFace(ctx, in.IP, in.Port, in.FriendlyName, mustUDN(in.InstanceUID))
	if err != nil {
		return Observation{}, err
	}
	obs.Face = &face
	obs.Availability = FoldObservation(obs)
	return obs, nil
}

// productionSSForTest 是生产 ss 缝(竖切跑真实占用观察)。
func productionSSForTest(ctx context.Context, args []string) (string, error) {
	class := ClassSSTCP
	if len(args) > 0 && args[0] == "-lunp" {
		class = ClassSSUDP
	}
	return runClassForTest(ctx, class, args)
}

func mustContainerName(uid string) string {
	name, err := ContainerName(uid)
	if err != nil {
		panic(err)
	}
	return name
}

func mustRead(t *testing.T, path string) []byte {
	t.Helper()
	raw, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// loopbackHost 返回门面/SSDP 探测用的宿主地址(host network 下 gerbera
// 绑定接口地址;127.0.0.1 的门面在通配形态不可证——实测绑定落在接口地
// 址,所以探测走接口地址)。
func loopbackHost(t *testing.T) string {
	t.Helper()
	conn, err := net.Dial("udp", "239.255.255.250:1900")
	if err != nil {
		t.Fatalf("no multicast-capable interface: %v", err)
	}
	host := conn.LocalAddr().(*net.UDPAddr).IP.String()
	conn.Close()
	return host
}

// ssdpDiscover 跑一轮 M-SEARCH,返回友好名匹配设备的 LOCATION(替代口径
// 的发现腿;python 不必要,同一 UDP wire 直接用 Go 实现,逐字核对行)。
func (fx *verticalFixture) ssdpDiscover(host, wantFriendly string) string {
	fx.t.Helper()
	sock, err := net.ListenPacket("udp4", ":0")
	if err != nil {
		fx.t.Fatalf("ssdp socket: %v", err)
	}
	defer sock.Close()
	msearch := strings.Join([]string{
		"M-SEARCH * HTTP/1.1",
		"HOST: 239.255.255.250:1900",
		`MAN: "ssdp:discover"`,
		"MX: 2",
		"ST: upnp:rootdevice",
		"", "",
	}, "\r\n")
	if _, err := sock.WriteTo([]byte(msearch), &net.UDPAddr{IP: net.ParseIP("239.255.255.250"), Port: 1900}); err != nil {
		fx.t.Fatalf("m-search send: %v", err)
	}
	buf := make([]byte, 4096)
	deadline := time.Now().Add(8 * time.Second)
	for time.Now().Before(deadline) {
		sock.SetReadDeadline(time.Now().Add(2 * time.Second))
		n, _, err := sock.ReadFrom(buf)
		if err != nil {
			continue
		}
		answer := string(buf[:n])
		if !strings.Contains(answer, "200 OK") {
			continue
		}
		loc := ""
		for _, line := range strings.Split(answer, "\r\n") {
			if strings.HasPrefix(strings.ToLower(line), "location:") {
				loc = strings.TrimSpace(line[len("location:"):])
			}
		}
		if loc == "" {
			continue
		}
		resp, err := gerberaHTTPClient.Get(loc)
		if err != nil {
			continue
		}
		body := make([]byte, 64<<10)
		m, _ := resp.Body.Read(body)
		resp.Body.Close()
		if strings.Contains(string(body[:m]), "<friendlyName>"+wantFriendly+"</friendlyName>") {
			return loc
		}
	}
	fx.t.Fatal("ssdp discovery answered no device with the declared friendly name")
	return ""
}

// cdsFirstItemResURL 遍历 CDS 树(发现腿同一 wire:SOAP Browse),返回
// 第一个 item 的 res URL;遍历带读就绪重试(启动扫描期间 libupnp 的
// HTTP 面可能短暂不可服务——实测 EOF/空树,导入完成即答)。
func (fx *verticalFixture) cdsFirstItemResURL(host string) string {
	fx.t.Helper()
	deadline := time.Now().Add(60 * time.Second)
	for {
		listing := fx.cdsFullListing(host)
		for _, line := range strings.Split(listing, "\n") {
			if strings.HasPrefix(line, "res=") {
				return strings.TrimPrefix(line, "res=")
			}
		}
		if time.Now().After(deadline) {
			fx.t.Fatalf("the CDS tree carries no item res URL within the readiness window:\n%s", listing)
		}
		time.Sleep(time.Second)
	}
}

func (fx *verticalFixture) fetchBytes(url string) []byte {
	fx.t.Helper()
	resp, err := gerberaHTTPClient.Get(url)
	if err != nil {
		fx.t.Fatalf("media fetch: %v", err)
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		fx.t.Fatalf("media fetch answered HTTP %d, want 200", resp.StatusCode)
	}
	var buf bytes.Buffer
	if _, err := buf.ReadFrom(resp.Body); err != nil {
		fx.t.Fatal(err)
	}
	return buf.Bytes()
}

// runClassForTest 是竖切的类执行腿(生产 executil;类由本包 init 自注册)。
func runClassForTest(ctx context.Context, class string, args []string) (string, error) {
	res, err := executil.Run(ctx, class, args, nil)
	if err != nil {
		return "", err
	}
	return string(res.Stdout), nil
}

// cdsFullListing 遍历 CDS 树(发现腿同一 wire:SOAP ContentDirectory:1
// #Browse,controlURL 相对服务器根——实测 /upnp/control/cds),返回逐行
// "CONTAINER/ITEM/res=..." 清单。DIDL-Lite 在 SOAP Result 内单层转义,
// 以 UTF-8 文本判读(res URL 行以 "res=" 前缀输出)。
func (fx *verticalFixture) cdsFullListing(host string) string {
	fx.t.Helper()
	base := fmt.Sprintf("http://%s", net.JoinHostPort(host, fmt.Sprint(fx.port)))
	cdsURL := base + "/upnp/control/cds"
	var out []string
	var walk func(objID string, depth int)
	walk = func(objID string, depth int) {
		if depth > 6 {
			return
		}
		soap := fmt.Sprintf(`<?xml version="1.0" encoding="utf-8"?>
<s:Envelope xmlns:s="http://schemas.xmlsoap.org/soap/envelope/" s:encodingStyle="http://schemas.xmlsoap.org/soap/encoding/">
 <s:Body><u:Browse xmlns:u="urn:schemas-upnp-org:service:ContentDirectory:1">
  <ObjectID>%s</ObjectID><BrowseFlag>BrowseDirectChildren</BrowseFlag>
  <Filter>*</Filter><StartingIndex>0</StartingIndex><RequestedCount>500</RequestedCount>
  <SortCriteria></SortCriteria></u:Browse></s:Body></s:Envelope>`, objID)
		req, err := http.NewRequestWithContext(context.Background(), http.MethodPost, cdsURL, strings.NewReader(soap))
		if err != nil {
			fx.t.Fatal(err)
		}
		req.Header.Set("Content-Type", `text/xml; charset="utf-8"`)
		req.Header.Set("SOAPACTION", `"urn:schemas-upnp-org:service:ContentDirectory:1#Browse"`)
		resp, err := gerberaHTTPClient.Do(req)
		if err != nil {
			// 启动扫描窗内的瞬态(EOF/连接重置):如实返回,由重试腿
			// 重新遍历;不是负证据。
			return
		}
		defer resp.Body.Close()
		if resp.StatusCode != http.StatusOK {
			fx.t.Fatalf("cds browse answered HTTP %d", resp.StatusCode)
		}
		raw, err := io.ReadAll(resp.Body)
		if err != nil {
			return
		}
		// Result 内是 XML 转义的 DIDL-Lite;以标签行扫描(单一固定形状,
		// 实测钉死;完整 XML 解析是观察面的职责,这里取证据摘录)。
		for _, line := range strings.Split(unescapeXML(string(raw)), "\n") {
			line = strings.TrimSpace(line)
			switch {
			case strings.HasPrefix(line, "<container id="):
				out = append(out, "CONTAINER "+xmlAttr(line, "id")+" "+xmlText(line, "dc:title"))
				if id := xmlAttr(line, "id"); id != "" {
					walk(id, depth+1)
				}
			case strings.HasPrefix(line, "<item id="):
				out = append(out, "ITEM "+xmlAttr(line, "id")+" "+xmlText(line, "dc:title"))
			case strings.HasPrefix(line, "<res"):
				// <res ...>URL</res>:取元素文本(res URL 行以 "res=" 前缀输出)。
				if i := strings.Index(line, ">"); i >= 0 {
					out = append(out, "res="+strings.TrimSuffix(line[i+1:], "</res>"))
				}
			}
		}
	}
	walk("0", 0)
	return strings.Join(out, "\n")
}

// unescapeXML 是 SOAP Result 的单层反转义(DIDL-Lite 摘录判读用)。
func unescapeXML(s string) string {
	r := strings.NewReplacer("&lt;", "<", "&gt;", ">", "&quot;", `"`, "&apos;", "'", "&amp;", "&")
	return r.Replace(s)
}

// xmlAttr 取 tag 文本中 key="value" 的 value(证据摘录;不是通用解析器)。
func xmlAttr(tag, key string) string {
	needle := key + `="`
	i := strings.Index(tag, needle)
	if i < 0 {
		return ""
	}
	rest := tag[i+len(needle):]
	j := strings.Index(rest, `"`)
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// xmlText 取 tag 内 <key>text</key> 的 text(证据摘录)。
func xmlText(tag, key string) string {
	i := strings.Index(tag, "<"+key+">")
	if i < 0 {
		return ""
	}
	rest := tag[i+len(key)+2:]
	j := strings.Index(rest, "</"+key+">")
	if j < 0 {
		return ""
	}
	return rest[:j]
}

// verticalFreePort 挑一个 49152..65535 内的空闲端口(后端 --help 逐字钉
// 的下限;本宿主临时端口区间 32768..60999,区间交集随内核定,所以直接
// 在 49152..65535 内探测绑定,绑上即空闲——不冒充常驻占有,部署窗内的
// 真实占用由部署闸的 ss 观察判定)。
func verticalFreePort(t *testing.T) int {
	t.Helper()
	for i := 0; i < 50; i++ {
		port := int(MinPort) + int(fastrand()%16000)
		ln, err := net.Listen("tcp", fmt.Sprintf("127.0.0.1:%d", port))
		if err != nil {
			continue // 被占:换下一个。
		}
		ln.Close()
		return port
	}
	t.Fatal("no free port in 49152..65535 after 50 tries")
	return 0
}

func fastrand() uint32 {
	var b [4]byte
	if _, err := crandRead(b[:]); err != nil {
		return uint32(time.Now().UnixNano())
	}
	return uint32(b[0])<<24 | uint32(b[1])<<16 | uint32(b[2])<<8 | uint32(b[3])
}

func crandRead(p []byte) (int, error) {
	return rand.Read(p)
}
