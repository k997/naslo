//go:build linux

package main

// media.go — e2e Media 装配(naslo-6xx.6.2 项 1):/api/media 挂载 +
// harness 内 jellyfin 容器面。
//
// 门与环境:NASLO_E2E_MEDIA=1 显式开启(playwright webServer 命令固定,
// 环境变量经 shell 透传——不开则不挂载,web/e2e 的 spec 以 404 门自行
// 跳过,photos.spec.ts 同款门姿势)。开启时装配 fail-closed:docker 二
// 进制/守护进程、本地已缓存策展镜像(jellyfin/jellyfin:12.1.0)、宿主
// ffmpeg 缺一即拒绝启动(诚实红,不降级空挂)。
//
// 装配序(media 模式):
//  1. 数据目录下 media/ 生成样本(双音轨+内嵌字幕的 Feature.mp4、
//     浏览器续看用的简单 Resume-*.mp4、Second.mp4、外挂 .srt;
//     文件名不含 "sample"——该词被上游解析器
//     忽略,竖切实测钉出);
//  2. docker 起一次性容器(127.0.0.1 随机回环端口,--user 宿主 uid),
//     Close 时 docker rm -f;媒体绑定落点是策展 MediaTarget 纯派生
//     (/naslo/media/<id>:ro,与库创建 paths 同源——词形对齐生产派生,
//     naslo-2uf ①;引擎侧保持手跑 docker run,与 internal 竖切同姿势);
//  3. jellyfinint.Service 全真装配:密封面 = identity secret store 的
//     jfSealer 同形小适配(cmd/nasd/media_wiring.go 形状,包 main 不可
//     import,harness 侧重写);DeviceID 落 dataDir/media_device_id
//     (0600,首铸后复用,与生产同词汇);BaseURL 指向容器;AllowDownload
//     = true(e2e 罐头产品权限,§5.3"由产品权限决定"的确定形态);
//  4. 供给(显式、写后读回):InitializeInstance → EnableQuickConnect
//     → 供给主体建库(AllowedPrincipals 供给主体,库授权真实写入);
//  5. 会话授予钩子:media 模式下每个新 naslo session(登录/首装)显式
//     EstablishSession + 库 ACL 追加该主体 + SyncAllPolicies——"每个
//     e2e 主体可见媒体库"的罐头供给(与 cannedStorageProber 同纪律:
//     全真领域实现,只有供给决策是罐头)。绑定键经 auth.TokenHashHex
//     折算落库(绑定行只存哈希,与生产同词形;数据面同折见
//     media_adapter.go mediaKeyedAuth)。
//
// 诚实边界(有意不做):naslo session 撤销不联动 RevokeSession(容器生
// 命期被 harness 进程钉住,e2e 无长活会话泄漏面;生产装配的撤销接线属
// cmd/nasd 收口票)。授予失败 = 登录/首装 typed 失败(大声,不静默):
// media 模式的存在意义就是媒体链,依赖坏了就该立刻红。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"net"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"time"

	curated "naslo/integrations/jellyfin"
	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/errs"
	jellyfinint "naslo/internal/integrations/jellyfin"
	"naslo/internal/sqlite"
)

// media 装配词汇(与 cmd/nasd 生产装配同词;实例/供给标识是 e2e 专属)。
const (
	// mediaDeviceIDFileName 与生产 media_wiring.go 同名同纪律。
	mediaDeviceIDFileName = "media_device_id"
	// e2eIdentityVersion 是媒体客户端身份的版本词(e2e 装配常量;上游
	// 活动列表呈现用,不参与契约判定)。
	e2eIdentityVersion = "0.0.0-e2e"
	// e2eMediaInstanceUID 是 harness 唯一的 jellyfin 应用实例标识。
	e2eMediaInstanceUID = "app-media-e2e"
	// 供给面:一条供给会话/主体建库,真实浏览器会话经授予钩子获得 ACL。
	e2eProvisionSession   = "naslo-e2e-media-provision"
	e2eProvisionPrincipal = "principal-media-provision"
	e2eMediaLibraryName   = "Movies"
	// e2eMediaSharedFolderID 是罐头唯一的 Naslo Shared Folder 稳定 ID。
	// 容器内挂载落点不手写:绑定与库创建 paths 都从策展 MediaTarget 纯
	// 派生(/naslo/media/<id>,§5.5 每 SF 一挂载恒 :ro),与生产 compose
	// 渲染同一函数产出——两侧同源,消第二套手写词(naslo-2uf ①;
	// internal/integrations/jellyfin/vertical_test.go 同款先例)。
	e2eMediaSharedFolderID = "sf_movies"
	// mediaUpstreamTimeout 与生产同值:上游是本机回环容器的单请求预算。
	mediaUpstreamTimeout = 60 * time.Second
	// e2eMediaEnv 是媒体模式的开关环境变量。
	e2eMediaEnv = "NASLO_E2E_MEDIA"
	// e2eMediaUpstreamDelayEnv 是 naslo-o72y 取证注入开关(装置,默认
	// 关):设为正整数毫秒时,上游 PlaybackInfo 单请求被延迟该时长,
	// 确定性编排 H1——prepare 已发出但 pending ≥10s(mediaUpstream
	// Timeout=60s 盖过 spec 的 10s 观察窗),复刻 o72y 首轮红逐字签名
	// (video 挂载 src=""、mediaTraffic:[]、duration NaN、prepare 无
	// response 无 requestfailed)。复现指令见 web/e2e/media.spec.ts
	// 文件头 naslo-o72y 段。不设/非正值 = 零行为差。
	e2eMediaUpstreamDelayEnv = "NASLO_E2E_MEDIA_UPSTREAM_DELAY_MS"
)

// mediaUpstreamDelayForTests 读 naslo-o72y 取证注入延迟;0 = 注入关。
func mediaUpstreamDelayForTests() time.Duration {
	ms, err := strconv.Atoi(os.Getenv(e2eMediaUpstreamDelayEnv))
	if err != nil || ms <= 0 {
		return 0
	}
	return time.Duration(ms) * time.Millisecond
}

// playbackInfoDelayTransport 是 o72y 取证注入的延迟面:只延迟
// POST …/PlaybackInfo(prepare 腿的上游单请求),其余上游流量零干预。
type playbackInfoDelayTransport struct {
	base  http.RoundTripper
	delay time.Duration
}

func (t playbackInfoDelayTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	if req.Method == http.MethodPost && strings.HasSuffix(req.URL.Path, "/PlaybackInfo") {
		select {
		case <-time.After(t.delay):
		case <-req.Context().Done():
			return nil, req.Context().Err()
		}
	}
	return t.base.RoundTrip(req)
}

// mediaModeEnabled 报告媒体模式(NASLO_E2E_MEDIA=1)。
func mediaModeEnabled() bool { return os.Getenv(e2eMediaEnv) == "1" }

// mediaAssembly 是 harness 的媒体装配(服务 + 供给状态 + 生命周期)。
type mediaAssembly struct {
	jf          *jellyfinint.Service
	store       *jellyfinint.Store
	instanceUID string
	// baseURL 是媒体腿发布的容器基址(127.0.0.1:随机端口;供给腿经
	// InitializeInstance 的显式基址参数交给集成服务——harness 知道
	// 端口,不依赖 compose env 解析,naslo-27se)。
	baseURL string
	handler http.Handler // api.CSRFMiddleware(api.MediaService.Handler())
	cleanup func() error // docker rm -f;幂等
}

// newMediaAssembly 执行 media 模式全装配;任何一步失败都清理已起容器再
// 上抛(启动失败的进程不留容器)。
func newMediaAssembly(db *sqlite.DB, dataDir string, sessions *auth.SessionStore, creds *auth.Store) (*mediaAssembly, error) {
	dockerBin, err := requireDocker()
	if err != nil {
		return nil, err
	}
	requireCachedImage(dockerBin)
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nasd-e2e: media mode requires host ffmpeg (sample generation): %v", err))
	}

	mediaDir := filepath.Join(dataDir, "media")
	if err := os.MkdirAll(mediaDir, 0o700); err != nil {
		return nil, fmt.Errorf("nasd-e2e: create media dir: %w", err)
	}
	if err := genSampleMedia(mediaDir); err != nil {
		return nil, err
	}

	port, err := freeTCPPort()
	if err != nil {
		return nil, err
	}
	name := fmt.Sprintf("naslo-e2e-jellyfin-%d", time.Now().UnixNano())
	run := exec.Command(dockerBin, "run", "-d", "--name", name,
		"-p", fmt.Sprintf("127.0.0.1:%d:8096", port),
		"-v", mediaBindSpec(mediaDir),
		"--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()),
		curated.Image)
	if out, err := run.CombinedOutput(); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nasd-e2e: media mode docker run %s: %v (%s)", curated.Image, err, out))
	}
	// 容器即起即注册急清理(naslo-ngm6):装配窗口(健康等待/供给,分钟级)
	// 内进程被信号/父死打断时,终止协程据此释放容器——彼时 harness.Close
	// 尚未装配。与下方 m.cleanup 双发安全(幂等,已删容器二次 rm 报错被忽)。
	registerEmergencyClean(func() { _ = exec.Command(dockerBin, "rm", "-f", name).Run() })
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port)
	if err := waitJellyfinHealthy(baseURL, 2*time.Minute); err != nil {
		_ = exec.Command(dockerBin, "rm", "-f", name).Run()
		return nil, err
	}

	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(dataDir, identity.MasterKeyFileName))
	if err != nil {
		_ = exec.Command(dockerBin, "rm", "-f", name).Run()
		return nil, fmt.Errorf("nasd-e2e: identity master key: %w", err)
	}
	deviceID, err := ensureMediaDeviceID(dataDir)
	if err != nil {
		_ = exec.Command(dockerBin, "rm", "-f", name).Run()
		return nil, err
	}
	jfSvc, err := jellyfinint.NewService(jellyfinint.ServiceConfig{
		DB:       db,
		Sealer:   jfSealer{db: db, mk: mk},
		Identity: jellyfinint.NewIdentity("Naslo", "nasd", deviceID, e2eIdentityVersion),
		BaseURL: func(_ context.Context, _ string) (string, *http.Client, error) {
			// 容器在装配期已就绪;BaseURL 解析器恒答容器基址(§5.12 单实例)。
			client := &http.Client{Timeout: mediaUpstreamTimeout}
			if d := mediaUpstreamDelayForTests(); d > 0 {
				// naslo-o72y 取证注入(默认关,见 e2eMediaUpstreamDelayEnv)。
				base := http.DefaultTransport
				if client.Transport != nil {
					base = client.Transport
				}
				client.Transport = playbackInfoDelayTransport{base: base, delay: d}
			}
			return baseURL, client, nil
		},
		// 罐头产品权限(§5.3:EnableContentDownloading 由产品权限决定;
		// e2e 的确定形态 = 允许,下载腿据此钉真实放行面)。
		AllowDownload: func(_ context.Context, _ string) (bool, error) { return true, nil },
	})
	if err != nil {
		_ = exec.Command(dockerBin, "rm", "-f", name).Run()
		return nil, fmt.Errorf("nasd-e2e: jellyfin service: %w", err)
	}

	m := &mediaAssembly{
		jf:          jfSvc,
		store:       jellyfinint.NewStore(db),
		instanceUID: e2eMediaInstanceUID,
		baseURL:     baseURL,
		cleanup: func() error {
			return exec.Command(dockerBin, "rm", "-f", name).Run()
		},
	}
	if err := m.provision(); err != nil {
		_ = m.cleanup()
		return nil, err
	}
	mediaSvc, err := api.NewMediaService(api.MediaDeps{
		Backend:  mediaBackendAdapter{jf: jfSvc},
		Sessions: assembly.SessionResolverAdapter{Sessions: sessions, Creds: creds},
		// 管理授权门(naslo-6xx.11):与生产 media_wiring.go 同形——当前
		// 产品词汇下持 rights.RightManageMedia 的主体 = ADMIN 角色(e2e 的
		// bootstrap admin 经 adminProvisioner 持该角色),拒绝 typed
		// PERMISSION_DENIED 带 principal。缺门 = 构造期红(fail-closed)。
		Authorize: func(ctx context.Context, uid string) error {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return err
			}
			if !ok || role != identity.RoleAdmin {
				return errs.E(errs.CodePermissionDenied,
					"media: managing the media app requires the admin role ("+rights.RightManageMedia+")",
					"principal", uid)
			}
			return nil
		},
		// 使用权门(naslo-uw6y):与生产同词同形——持产品角色(ADMIN/USER)
		// 的 NAS 用户主体放行,协议账户/无角色主体 typed 拒绝。
		AuthorizeUse: func(ctx context.Context, uid string) error {
			role, ok, err := identity.PrincipalRole(ctx, db, uid)
			if err != nil {
				return err
			}
			if !ok || (role != identity.RoleAdmin && role != identity.RoleUser) {
				return errs.E(errs.CodePermissionDenied,
					"media: using the media app requires the app usage right ("+rights.RightUseMedia+")",
					"principal", uid)
			}
			return nil
		},
	})
	if err != nil {
		_ = m.cleanup()
		return nil, fmt.Errorf("nasd-e2e: media api: %w", err)
	}
	m.handler = api.CSRFMiddleware(mediaSvc.Handler())
	return m, nil
}

// provision 执行供给(全部显式写后读回;失败即装配失败)。
func (m *mediaAssembly) provision() error {
	ctx := context.Background()
	// 显式基址参数(naslo-27se):媒体腿发布的容器基址——harness 知道
	// 端口,集成服务不再经 compose env 解析器寻址(该路径在此装配不可见)。
	if _, err := m.jf.InitializeInstance(ctx, m.instanceUID, m.baseURL); err != nil {
		return fmt.Errorf("nasd-e2e: jellyfin initialize: %w", err)
	}
	if err := m.jf.EnableQuickConnect(ctx); err != nil {
		return fmt.Errorf("nasd-e2e: jellyfin quick connect enable: %w", err)
	}
	if err := m.jf.EstablishSession(ctx, e2eProvisionSession, e2eProvisionPrincipal, "Media Provision"); err != nil {
		return fmt.Errorf("nasd-e2e: jellyfin provision session: %w", err)
	}
	if _, err := m.jf.MediaCreateLibrary(ctx, e2eProvisionSess(), jellyfinint.CreateLibraryInput{
		Name:           e2eMediaLibraryName,
		CollectionType: "movies",
		Folders: []jellyfinint.SharedFolderRef{{
			ID: e2eMediaSharedFolderID,
			// 库创建 paths 与容器绑定同一策展派生(§5.5:MediaTarget 纯
			// 派生,compose 渲染与库创建两侧永不漂移)。
			MountPath:         curated.MediaTarget(e2eMediaSharedFolderID),
			AllowedPrincipals: []string{e2eProvisionPrincipal},
		}},
	}); err != nil {
		return fmt.Errorf("nasd-e2e: jellyfin provision library: %w", err)
	}
	// 扫描 + 等索引就绪(§5.5:204 不是扫描完成;以真实 items 面观察收口)。
	// 续看 clip 是新增素材,故等待其随机名前缀出现,不以旧的两部样片
	// 达到数量阈值就提前宣布准备完成。
	if _, err := m.jf.MediaScanLibrary(ctx, e2eProvisionSess()); err != nil {
		return fmt.Errorf("nasd-e2e: jellyfin provision scan: %w", err)
	}
	deadline := time.Now().Add(3 * time.Minute)
	for {
		page, err := m.jf.MediaItems(ctx, e2eProvisionSess(), jellyfinint.ItemsQuery{
			Recursive: true, IncludeItemTypes: "Movie",
		})
		if err != nil {
			return fmt.Errorf("nasd-e2e: jellyfin provision index: %w", err)
		}
		var names []string
		resumeIndexed := false
		for _, item := range page.Items {
			names = append(names, item.Name)
			if strings.HasPrefix(item.Name, "Resume") {
				resumeIndexed = true
			}
		}
		if resumeIndexed {
			return nil
		}
		if time.Now().After(deadline) {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("nasd-e2e: jellyfin provision indexed %d movies after the deadline, resume fixture is absent (indexed names=%q)", page.TotalRecordCount, names))
		}
		time.Sleep(3 * time.Second)
	}
}

// grantSession 把一个新 naslo session 开通成 media session(EstablishSession
// + 库 ACL 追加 + 策略同步)。授予是真实上游写(EstablishSession 全链),
// 只有"谁可见"的决策是罐头。
//
// 绑定键折算(naslo-30m5 词形纪律,naslo-9inv 收口):sessionID 在
// EstablishSession 前就地折算为 auth.TokenHashHex(原始 token)——绑定
// 表主键只存哈希形态,原始 token 从不落库,与生产供给装饰器的折算词形
// 一致(cmd/nasd/integration_sessions.go;数据面的同折在 media_adapter.go
// 的 mediaKeyedAuth,查找链与绑定键同词,折算每值恰好一次)。供应会话
// e2eProvisionSession 不在此列:它是合成词、不是任何 naslo 会话 token,
// 且 api 会话门先 ResolveSession 才构造 MediaAuth,该词不可能从门进
// Backend——供给链直接以原词调用 jf,自用自洽,不入 30m5 纪律词域。
func (m *mediaAssembly) grantSession(sessionID, principalUID string) error {
	ctx := context.Background()
	if err := m.jf.EstablishSession(ctx, auth.TokenHashHex(sessionID), principalUID, "E2E User"); err != nil {
		return err
	}
	bindings, err := m.store.ListLibraryBindings(ctx, m.instanceUID)
	if err != nil {
		return err
	}
	for _, b := range bindings {
		granted := false
		for _, p := range b.AllowedPrincipals {
			if p == principalUID {
				granted = true
				break
			}
		}
		if granted {
			continue
		}
		b.AllowedPrincipals = append(b.AllowedPrincipals, principalUID)
		if _, err := m.store.PutLibraryBinding(ctx, b); err != nil {
			return err
		}
	}
	return m.jf.SyncAllPolicies(ctx, m.instanceUID)
}

// grantHook 是会话签发路径的授予包装(登录/首装共用)。
type grantHook func(sessionID, principalUID string) error

// mediaSessionIssuer 包装登录签发(签名 = api.LoginSessionIssuer)。
type mediaSessionIssuer struct {
	inner api.LoginSessionIssuer
	grant grantHook
}

func (a mediaSessionIssuer) IssueSession(principalUID string, credentialEpoch int64, now time.Time) (string, error) {
	raw, err := a.inner.IssueSession(principalUID, credentialEpoch, now)
	if err != nil {
		return "", err
	}
	if err := a.grant(raw, principalUID); err != nil {
		// 会话行已签发但登录按失败应答(大声):media 模式下媒体链坏了
		// 必须立刻红,不发半可用会话(原则 5:诚实拒绝,不静默降级)。
		return "", fmt.Errorf("nasd-e2e: media session establishment failed: %w", err)
	}
	return raw, nil
}

// mediaBootstrapIssuer 包装首装签发(签名 = api.BootstrapIssuer)。
type mediaBootstrapIssuer struct {
	inner api.BootstrapIssuer
	grant grantHook
}

func (a mediaBootstrapIssuer) Complete(ctx context.Context, token, password string) (api.BootstrapOutcome, error) {
	out, err := a.inner.Complete(ctx, token, password)
	if err != nil {
		return api.BootstrapOutcome{}, err
	}
	if err := a.grant(out.SessionToken, out.UID); err != nil {
		return api.BootstrapOutcome{}, fmt.Errorf("nasd-e2e: media session establishment failed: %w", err)
	}
	return out, nil
}

// --- 环境前提与宿主工具 -----------------------------------------------------

// mediaBindSpec 是罐头容器的一张媒体绑定词(生产 compose 渲染同源:
// 宿主原目录 → MediaTarget(SF ID):ro;§5.5 每 SF 一挂载恒只读,容器
// 内路径是策展纯派生,不是手写词——naslo-2uf ①)。
func mediaBindSpec(mediaDir string) string {
	return mediaDir + ":" + curated.MediaTarget(e2eMediaSharedFolderID) + ":ro"
}

// requireDocker 校验 docker 二进制与守护进程(media 模式硬前提)。
func requireDocker() (string, error) {
	bin, err := exec.LookPath("docker")
	if err != nil {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("nasd-e2e: media mode requires docker: %v", err))
	}
	if out, err := exec.Command(bin, "info", "--format", "ok").CombinedOutput(); err != nil {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("nasd-e2e: media mode requires a reachable docker daemon: %v (%s)", err, out))
	}
	return bin, nil
}

// requireCachedImage 校验策展镜像本地已缓存(竖切纪律:不拉外网镜像)。
func requireCachedImage(dockerBin string) {
	out, err := exec.Command(dockerBin, "images", "-q", curated.Image).Output()
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		panic("nasd-e2e: media mode requires the curated image cached locally: " +
			curated.Image + " (network-free discipline: images are pre-pulled, not fetched at run time)")
	}
}

// freeTCPPort 要一个回环空闲端口(监听即关,竞态窗口可接受:容器绑定的
// 是宿主转发表的同一端口,失败在 docker run 显式红)。
func freeTCPPort() (int, error) {
	l, err := net.Listen("tcp", "127.0.0.1:0")
	if err != nil {
		return 0, fmt.Errorf("nasd-e2e: alloc media port: %w", err)
	}
	defer func() { _ = l.Close() }()
	return l.Addr().(*net.TCPAddr).Port, nil
}

// waitJellyfinHealthy 等容器健康并核对契约版本(与 ProbeInstance 同钉:
// 版本不在 12.1 线 = 装配失败,不给 e2e 留一个契约外的上游)。
func waitJellyfinHealthy(baseURL string, deadline time.Duration) error {
	client := &http.Client{Timeout: 5 * time.Second}
	deadlineTime := time.Now().Add(deadline)
	var last string
	for time.Now().Before(deadlineTime) {
		resp, err := client.Get(baseURL + "/System/Info/Public")
		if err == nil {
			raw := make([]byte, 4096)
			n, _ := resp.Body.Read(raw)
			_ = resp.Body.Close()
			if resp.StatusCode == http.StatusOK && strings.Contains(string(raw[:n]), `"Version":"12.1`) {
				return nil
			}
			last = fmt.Sprintf("status=%d body=%s", resp.StatusCode, strings.TrimSpace(string(raw[:n])))
		} else {
			last = err.Error()
		}
		time.Sleep(2 * time.Second)
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("nasd-e2e: jellyfin container did not become healthy within %s (last: %s)", deadline, last))
}

// genSampleMedia 生成 e2e 素材:Feature.mp4(双音轨+内嵌字幕,60s)、
// Resume-<随机后缀>.mp4(无字幕,480s)、外挂 Feature.en.srt 和
// Second.mp4(30s)。文件名不含 "sample"(上游解析器忽略该词——竖切实
// 测钉出)。Resume 素材超过默认 MinResumeDurationSeconds(300s),并只含
// 浏览器可直放的 H.264/AAC,供真实 pagehide/续看 E2E 使用。
func genSampleMedia(mediaDir string) error {
	srt := "1\n00:00:00,000 --> 00:00:05,000\nHello from the e2e harness\n\n2\n00:00:05,000 --> 00:00:10,000\nSecond cue\n"
	if err := os.WriteFile(filepath.Join(mediaDir, "Feature.en.srt"), []byte(srt), 0o644); err != nil {
		return fmt.Errorf("nasd-e2e: write srt: %w", err)
	}
	feature := filepath.Join(mediaDir, "Feature.mp4")
	gen := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=60:size=320x240:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=60",
		"-f", "lavfi", "-i", "sine=frequency=880:duration=60",
		"-i", filepath.Join(mediaDir, "Feature.en.srt"),
		"-map", "0:v", "-map", "1:a", "-map", "2:a", "-map", "3:s",
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "48k",
		"-c:s", "mov_text",
		"-metadata:s:a:0", "language=eng", "-metadata:s:a:0", "title=English Stereo",
		"-metadata:s:a:1", "language=jpn", "-metadata:s:a:1", "title=Japanese Mono",
		"-metadata:s:s:0", "language=eng",
		"-movflags", "+faststart", feature)
	if out, err := gen.CombinedOutput(); err != nil {
		return fmt.Errorf("nasd-e2e: ffmpeg generate Feature.mp4: %v (%s)", err, out)
	}
	resume := filepath.Join(mediaDir, fmt.Sprintf("Resume-%d.mp4", time.Now().UnixNano()))
	genResume := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=480:size=320x240:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=480",
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "48k", "-shortest", "-movflags", "+faststart", resume)
	if out, err := genResume.CombinedOutput(); err != nil {
		return fmt.Errorf("nasd-e2e: ffmpeg generate resume fixture: %v (%s)", err, out)
	}
	second := filepath.Join(mediaDir, "Second.mp4")
	gen2 := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=30:size=320x240:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=30",
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "48k", "-shortest", "-movflags", "+faststart", second)
	if out, err := gen2.CombinedOutput(); err != nil {
		return fmt.Errorf("nasd-e2e: ffmpeg generate Second.mp4: %v (%s)", err, out)
	}
	return nil
}

// ensureMediaDeviceID 与生产 media_wiring.go 同形(包 main 不可 import,
// harness 重写;错误前缀换 nasd-e2e):首铸 32 hex 落 0600,重启复用。
func ensureMediaDeviceID(dataDir string) (string, error) {
	path := filepath.Join(dataDir, mediaDeviceIDFileName)
	if raw, err := os.ReadFile(path); err == nil {
		id := strings.TrimSpace(string(raw))
		if id != "" {
			return id, nil
		}
		return "", errs.E(errs.CodeInternal,
			"nasd-e2e: media device id file is empty; refusing to re-key a wiped identity",
			"path", path)
	} else if !errors.Is(err, fs.ErrNotExist) {
		return "", fmt.Errorf("nasd-e2e: read media device id: %w", err)
	}
	raw := make([]byte, 16)
	if _, err := rand.Read(raw); err != nil {
		return "", fmt.Errorf("nasd-e2e: generate media device id: %w", err)
	}
	id := hex.EncodeToString(raw)
	f, err := os.OpenFile(path, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		if errors.Is(err, os.ErrExist) {
			return ensureMediaDeviceID(dataDir)
		}
		return "", fmt.Errorf("nasd-e2e: create media device id: %w", err)
	}
	if _, err := f.WriteString(id); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("nasd-e2e: write media device id: %w", err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return "", fmt.Errorf("nasd-e2e: sync media device id: %w", err)
	}
	if err := f.Close(); err != nil {
		return "", fmt.Errorf("nasd-e2e: close media device id: %w", err)
	}
	return id, nil
}

// jfSealer 与生产 media_wiring.go 同形(identity secret store 转调;
// ref/purpose 语义逐字透传)。
type jfSealer struct {
	db identity.ControlDB
	mk *identity.MasterKey
}

func (s jfSealer) Seal(ctx context.Context, ref, purpose string, plaintext []byte) error {
	_, err := identity.SealSecret(ctx, s.db, s.mk, ref, purpose, plaintext)
	return err
}

func (s jfSealer) Open(ctx context.Context, ref, purpose string) ([]byte, error) {
	return identity.OpenSecret(ctx, s.db, s.mk, ref, purpose)
}
