package jellyfin

// matrix_test.go — §10.2 API 契约测试矩阵的真 docker 执行腿
// (naslo-6xx.8;README §10.2 表逐项可追溯)。门控与 vertical_test.go 同
// 姿势:docker 二进制 + daemon + 本地已缓存策展镜像即跑,否则 t.Skip
// 登记(竖切纪律:测试不真拉外网镜像)。
//
// 19 项矩阵(README §10.2;版本/实例识别是前置行,票面"18 项"自它以
// 下计)在两条真机腿 + 单元腿的落点:
//
//	#  能力               Jellyfin 落点                                  Immich 落点
//	1  版本/实例识别      vertical §5.2 + registration_test(登记)        apps immich_vertical + JudgeContract 单测
//	2  全新初始化         vertical §5.2                                  apps immich_vertical §6.3
//	3  管理 key          vertical §5.2(控制面可用)                     apps immich_vertical §6.3
//	4  创建普通用户       vertical §5.3                                  apps immich_vertical §6.4
//	5  用户 session       vertical §5.4                                  apps immich_vertical §6.5
//	6  双用户隔离         vertical §5.6(bob 不可见 alice 库)            本包矩阵腿 C(apps immich_matrix)
//	7  目录/存储绑定      vertical §5.5                                  apps immich_vertical §6.2.1(External 归 §6.12,VM 腿)
//	8  列表与详情         vertical §5.6                                  apps immich_matrix(assets 详情)
//	9  thumbnail         本矩阵腿 D(Images/Primary 字节)               apps immich_matrix(thumbnail 轮询)
//	10 搜索              vertical §5.6                                  apps immich_matrix(search/metadata)
//	11 上传              —(矩阵表 Jellyfin 列为 —)                      apps immich_matrix(§6.7)
//	12 播放              vertical §5.7/§5.8(HLS 转码段)                apps immich_matrix(video/playback)
//	13 Range/206         vertical §5.8                                  apps immich_matrix(original 206)
//	14 session 撤销      vertical(Logout→401)                          apps immich_vertical(logout→401)
//	15 用户禁用入口隔离   本矩阵腿 B(IsDisabled→401)                    apps immich_matrix(§6.5 全设备撤销→401)
//	16 backup            vertical §5.11                                 apps immich_matrix(naslo-1tw,真 docker)
//	17 restore           vertical §5.11                                 apps immich_matrix(naslo-1tw,恢复点重放手术)
//	18 上一受支持版本升级 registration_test(登记流:同线重登记/跨线拒)+
//	    apps 域升级动词竖切(声明收敛/数据保留,见 apps 两份 vertical)。
//	    跨版本真机腿待策展第一次前进:首个受支持版本没有前驱;vNext 登记
//	    后前驱即当前策展镜像(本地已缓存),按 tests/vm/scenarios/
//	    integrated-apps-contract.sh 骨架的真机腿执行。
//	19 drift 检测        本矩阵腿 A(QC 外关→configuration_drift)       apps immich_matrix(compose drift)
//
// 实机钉死(2026-10-05,12.1.0 真容器,证据 = 本矩阵腿的断言):
//   - Quick Connect 开关是 /System/Configuration 顶层 QuickConnectAvailable
//     (读全量-改位-写全量 204),翻转后 /QuickConnect/Enabled → false;
//   - 用户策略 IsDisabled=true(全量回写 204)后,该用户已发放 token
//     立即 401,重新启用不复活旧 session(撤销单向)。

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	curated "naslo/integrations/jellyfin"
	"naslo/internal/errs"
)

// TestJellyfinContractMatrixRealDocker 一次容器启动走完矩阵的三个缺口腿:
// A 外部 drift(Quick Connect 外关 → 开通 typed 拒绝)、B 用户禁用入口
// 隔离(后端腿)、C thumbnail/resource(Images/Primary 字节面)。
func TestJellyfinContractMatrixRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	// 三条真容器腿容器互不相通,并行收总时长(naslo-fs1e;预算形态见
	// vertical_test.go 文件头)。
	t.Parallel()

	ctx := context.Background()
	base := t.TempDir()
	dataDir := filepath.Join(base, "appdata")
	mediaDir := filepath.Join(base, "media")
	pageProbeDir := filepath.Join(base, "page-probe")
	for _, d := range []string{dataDir, mediaDir, pageProbeDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	// 短素材即可:thumbnail 腿要一个有海报的条目,不需要 Resume 时长。
	// 素材命名钉(与 vertical_test.go 同款修法,修前红在案):明文
	// "Feature.mp4" 在有网环境被 TMDb 命中改名索引,matrix #8 的
	// Name=="Feature" 断言假红;文件名带随机后缀 = 远程匹配确定性
	// 失败,上游回退文件名,Name 恒等于基名。"sample" 一词仍回避
	// (被上游解析器忽略,12.1.0 实机钉出)。
	featureBase := fmt.Sprintf("NasloFeature%d", time.Now().UnixNano())
	feature := filepath.Join(mediaDir, featureBase+".mp4")
	gen := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=30:size=320x240:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=30",
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "48k", "-shortest", "-movflags", "+faststart", feature)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate: %v (%s)", err, out)
	}

	// naslo-xvzz:容器内挂载落点与库创建 paths 同为策展 MediaTarget 纯
	// 派生(§5.5 两侧同源,建库口已钉恰等)。
	baseURL, _ := startJellyfinContainer(t, bin, "matrix",
		dataDir+":/config",
		mediaDir+":"+curated.MediaTarget("sf_movies")+":ro",
		pageProbeDir+":"+curated.MediaTarget("sf_page_probe")+":ro")
	waitHealthy(t, baseURL, 5*time.Minute)

	fx := newVerticalFixture(t, baseURL)

	// 矩阵 #1 前置:实例识别 + 版本契约钉(ProbeInstance;健康通过且
	// 版本在 12.1 线内才可能走到这里)。
	st, err := fx.svc.InitializeInstance(ctx, "app-1", "")
	if err != nil {
		t.Fatalf("initialize (matrix #1/#2/#3): %v", err)
	}
	if !versionWithinContract(st.BackendVersion) || st.SupportedContract != SupportedContract {
		t.Fatalf("matrix #1 registration = %+v", st)
	}
	ctl := fx.mustControl()
	if _, err := ctl.ListLibraries(ctx); err != nil {
		t.Fatalf("management key unusable (matrix #3): %v", err)
	}

	// 矩阵 #4/#5:普通用户 + session(alice;bob 供 drift 腿)。
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish alice (matrix #4/#5): %v", err)
	}
	m1, err := fx.store.GetUserMapping(ctx, "app-1", "principal-1")
	if err != nil {
		t.Fatal(err)
	}

	// 矩阵 #7/#8 前置:库绑定 + 扫描收敛 + 条目索引(thumbnail 的载体)。
	// 实机钉死(2026-10-05,12.1.0 真容器,容器日志逐字在案):网络隔离
	// 宿主上 TMDb 元数据抓取挂起(HttpClient 100s 超时)会让整个元数据
	// 管线失败,连带的本地视频抽帧海报也不产生(ImageTags 恒空)——
	// thumbnail 腿用上游本地图片约定 <name>-poster.jpg 供给主图,与网络
	// 无关、确定性成立;抽帧海报依赖上游 provider 管线,是部署事实不是
	// 本契约的断言面。
	// 本地海报约定 <name>-poster.jpg 跟随基名(腿 C 的确定性主图供给)。
	poster := filepath.Join(mediaDir, featureBase+"-poster.jpg")
	genPoster := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=1:size=320x240:rate=1",
		"-frames:v", "1", poster, "-y")
	if out, err := genPoster.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg poster: %v (%s)", err, out)
	}
	// Matrix #8 also pins the 100-item default against a real Jellyfin 12.1.0
	// server: create 101 local photos so an omitted ItemsQuery.Limit must
	// return one bounded page while TotalRecordCount still reports all items.
	photoBytes, err := os.ReadFile(poster)
	if err != nil {
		t.Fatalf("read page-probe photo: %v", err)
	}
	for i := 0; i < DefaultItemsPageSize+1; i++ {
		path := filepath.Join(pageProbeDir, fmt.Sprintf("Photo-%03d.jpg", i))
		if err := os.WriteFile(path, photoBytes, 0o644); err != nil {
			t.Fatalf("write page-probe photo %d: %v", i, err)
		}
	}
	if _, err := fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
		Name: "NasloMovies", CollectionType: "movies",
		Folders: []SharedFolderRef{{ID: "sf_movies", MountPath: curated.MediaTarget("sf_movies"), AllowedPrincipals: []string{"principal-1"}}},
	}); err != nil {
		t.Fatalf("create library (matrix #7): %v", err)
	}
	pageProbe, err := fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
		Name: "NasloPageProbe", CollectionType: "homevideos",
		Folders: []SharedFolderRef{{ID: "sf_page_probe", MountPath: curated.MediaTarget("sf_page_probe"), AllowedPrincipals: []string{"principal-1"}}},
	})
	if err != nil {
		t.Fatalf("create page-probe library: %v", err)
	}
	if _, err := fx.svc.MediaScanLibrary(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("scan: %v", err)
	}
	waitScanIdle(t, ctl, 4*time.Minute)
	page, err := fx.svc.MediaItems(ctx, sessAuth("naslo-sess-1"), ItemsQuery{
		ParentID: pageProbe.UpstreamID, Recursive: true, IncludeItemTypes: "Photo",
	})
	if err != nil {
		t.Fatalf("items without explicit limit (matrix #8 page bound): %v", err)
	}
	if len(page.Items) != DefaultItemsPageSize || page.TotalRecordCount != DefaultItemsPageSize+1 {
		t.Fatalf("items without explicit limit = page %d / total %d, want %d / %d",
			len(page.Items), page.TotalRecordCount, DefaultItemsPageSize, DefaultItemsPageSize+1)
	}
	t.Logf("matrix #8 default page: %d items / %d total, Limit=%d", len(page.Items), page.TotalRecordCount, DefaultItemsPageSize)
	var featureID string
	deadline := time.Now().Add(3 * time.Minute)
	for featureID == "" {
		page, err := fx.svc.MediaItems(ctx, sessAuth("naslo-sess-1"), ItemsQuery{Recursive: true, IncludeItemTypes: "Movie"})
		if err != nil {
			t.Fatalf("items (matrix #8): %v", err)
		}
		for _, it := range page.Items {
			if it.Name == featureBase {
				featureID = it.ID
			}
		}
		if featureID == "" {
			if time.Now().After(deadline) {
				t.Fatalf("matrix #8: %s never indexed (%+v)", featureBase, page.Items)
			}
			time.Sleep(5 * time.Second)
		}
	}

	// ===== 腿 C(矩阵 #9):ImageTags → image ticket → gateway bytes =====
	// 使用真实 12.1 DTO 回传的 ImageTags 缓存键铸图片 ticket,再通过
	// 与播放共用的资源网关读取图像字节;不直连 Jellyfin 图片 URL。
	thumbDeadline := time.Now().Add(3 * time.Minute)
	var thumbCode int
	var thumbBody []byte
	var thumbTag string
	var thumbURL string
	for {
		detail, detailErr := fx.svc.MediaItem(ctx, sessAuth("naslo-sess-1"), featureID)
		if detailErr == nil {
			thumbTag = detail.ImageTags["Primary"]
			if thumbTag != "" {
				tickets, ticketErr := fx.svc.MediaImageTickets(ctx, sessAuth("naslo-sess-1"), []ImageTicketRequest{{
					ItemID: featureID, Type: "Primary", Tag: thumbTag,
				}})
				if ticketErr != nil {
					t.Fatalf("matrix #9: issue image ticket from ImageTags: %v", ticketErr)
				}
				thumbURL = tickets[0]
				resourceURL, parseErr := url.Parse(thumbURL)
				if parseErr != nil {
					t.Fatalf("matrix #9: parse image resource ticket URL: %v", parseErr)
				}
				query := resourceURL.Query()
				query.Set("fillWidth", "320")
				query.Set("fillHeight", "240")
				query.Set("quality", "96")
				resourceURL.RawQuery = query.Encode()
				req := httptest.NewRequest(http.MethodGet, resourceURL.String(), nil)
				rec := httptest.NewRecorder()
				serveErr := fx.svc.Gateway().ServeResource(ctx, rec, req, "naslo-sess-1", "principal-1")
				thumbCode = rec.Code
				thumbBody = rec.Body.Bytes()
				if serveErr == nil && thumbCode == http.StatusOK && len(thumbBody) > 0 {
					break
				}
			}
		}
		if time.Now().After(thumbDeadline) {
			t.Fatalf("matrix #9: ticketed thumbnail never became available (tag=%q, last HTTP %d, %d bytes, detail error=%v)", thumbTag, thumbCode, len(thumbBody), detailErr)
		}
		time.Sleep(5 * time.Second)
	}
	t.Logf("matrix #9 ticketed thumbnail: path=/api/media/resources/{ticket}?tag=%s, upstream ImageTags tag=%s, HTTP %d, %d bytes", thumbTag, thumbTag, thumbCode, len(thumbBody))

	// ===== 腿 B(矩阵 #15):用户禁用后的入口隔离(后端腿)=====
	// 控制面写 IsDisabled=true(读回验证);该用户已发放的 token 立即
	// 401(实机钉死),数据面 typed DEPENDENCY_BLOCKED + backend_auth_
	// invalid(上游 401 归态,不透传成客户端 401),不换管理凭据重试。
	if err := ctl.SetUserDisabled(ctx, m1.BackendUserID, true); err != nil {
		t.Fatalf("matrix #15 disable write: %v", err)
	}
	if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); !isCode(err, errs.CodeDependencyBlocked) ||
		mediaState(err) != stateBackendAuthInvalid {
		t.Fatalf("matrix #15: disabled user's live token not refused typed: %v", err)
	}
	// 同态下控制面照常工作(凭据层互不污染)。
	if _, err := ctl.ListLibraries(ctx); err != nil {
		t.Fatalf("matrix #15: control plane poisoned by user disable: %v", err)
	}

	// ===== 腿 A(矩阵 #19):drift 检测 =====
	// 外部修改(绕开 naslo 直接写上游管理面)= 用户经上游界面改配置的
	// 同效事实:读全量 /System/Configuration → 顶层 QuickConnectAvailable
	// 翻 false → 全量写回(204)→ /QuickConnect/Enabled 观测为 false。
	cfg := rawGetJSON(ctx, t, ctl, "/System/Configuration")
	cfg["QuickConnectAvailable"] = false
	body, err := json.Marshal(cfg)
	if err != nil {
		t.Fatal(err)
	}
	if err := ctl.call(ctx, http.MethodPost, "/System/Configuration", nil, body, nil); err != nil {
		t.Fatalf("matrix #19 external config write: %v", err)
	}
	if enabled, err := ctl.QuickConnectEnabled(ctx); err != nil || enabled {
		t.Fatalf("matrix #19: QuickConnect not observed disabled after external flip (enabled=%v err=%v)", enabled, err)
	}
	// 开通路径 typed drift 拒绝(mediaError=configuration_drift 的结构化
	// 词,与单元腿同判据),绝不回退管理员会话(§5.4 逐字);这里是真机
	// 外部修改的 drift 事实。
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-2", "principal-2", "Bob"); err == nil ||
		errDetails(err)["mediaError"] != "configuration_drift" {
		t.Fatalf("matrix #19: externally disabled quick connect not refused as drift: %v", err)
	}
}

// dataPlane 以一个 naslo session 的绑定 token 组数据面端点(矩阵腿直用;
// 生产等价面由 Service 会话解析承担)。
func (fx *verticalFixture) dataPlane(sessionID string) endpoint {
	fx.t.Helper()
	ref := fx.bindingRef(sessionID)
	tok, err := fx.sealer.Open(context.Background(), ref, PurposeUserSession)
	if err != nil {
		fx.t.Fatal(err)
	}
	return userSession(fx.base, &http.Client{Timeout: 30 * time.Second},
		clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "naslo-vertical", Version: "0.1.0"},
		string(tok))
}

// rawGetJSON 读一个控制面 JSON 端点为对象(矩阵腿的外部修改面)。
func rawGetJSON(ctx context.Context, t *testing.T, e endpoint, path string) map[string]any {
	t.Helper()
	raw, err := e.callBody(ctx, http.MethodGet, path)
	if err != nil {
		t.Fatalf("GET %s: %v", path, err)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		t.Fatalf("GET %s body: %v", path, err)
	}
	return out
}
