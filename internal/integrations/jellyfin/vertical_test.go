package jellyfin

// vertical_test.go — Jellyfin 深度集成全链竖切(naslo-6xx.6 验收:
// §5.2 实例初始化 → §5.3/§5.4 用户映射/策略/Quick Connect session →
// §5.5 媒体库与 §5.5.1 ACL → §5.6 浏览 → §5.7/§5.8 播放准备与资源网
// 关(含 Range/206 与 HLS 再 ticket 化)→ §5.9 播放状态/Resume →
// 凭据隔离实证 → §5.11 备份/恢复/恢复后重验;真 docker + 真
// jellyfin/jellyfin:12.1.0 镜像)。
//
// 门控与 internal/domain/apps 的 6xx.4 竖切同姿势:docker 二进制 +
// daemon + 本地已缓存策展镜像 + 宿主 ffmpeg(无网主机/缺工具 t.Skip
// 登记;竖切纪律:测试不真拉外网镜像)。媒体文件名不得含 "sample"
// ——实测:该词被上游解析器忽略(12.1.0 实机钉出);也不得是可被远程
// 元数据命中的词——"Feature.mp4" 在有网环境被 TMDb 命中改名索引(修前
// 红在案),素材名带随机后缀,上游无匹配时回退文件名,Name 确定性等于
// 基名(本机钉死)。
// 素材时长 8 分钟 > 上游 MinResumeDurationSeconds 缺省 300s(短片被视
// 为即播即完,Resume 恒空,同一批实测钉出)。
//
// 版本对齐(naslo-6xx.6 协调指令):容器镜像 = 策展固定 tag
// jellyfin/jellyfin:12.1.0(本地缓存,镜像 ID 6370ab0005b4,实测
// ServerVersion 12.1.0);reference/jellyfin-web 同为 12.1.0。契约
// (端点形状/字段名/错误行为)全部按该实机钉死;版本期望值统一走
// SupportedContract/supportedVersionPrefix,不散落字面量。
//
// 恢复腿(§5.11)在真实例上执行:创建备份 → POST /Backup/Restore →
// 等待实例回来 → VerifyInstance 重验(实例身份/版本/管理 key/用户映
// 射,§5.11 逐字的恢复后验证)。
//
// 预算形态(naslo-fs1e):三条真容器腿(vertical/matrix/playlist-streams)
// 各自起独立容器(名字、docker 动态宿主端口、宿主目录互不相通),以
// t.Parallel() 并行——慢源是每容器一次的完整供给(启动+健康等待+扫描
// 收敛+索引等待;修前快供日逐测试计时:pin2 235.2s + vertical 139.2s +
// matrix 129.4s = 503.8s,占包 510.3s 的 98.7%,单元腿合计 ~5s),串行让
// 供给耗时按三倍计,慢供日实测包墙钟 542.9s 距 go test 默认 10m 包超时
// 余量仅 9.5%。并行把包墙钟从三腿之和压到单腿之最,同一供给劣化按比例
// 作用于单腿,包级 10m 预算在慢供日也成立。供给耗时如实计入,不用
// sleep/timeout 掩盖;隔离重放入口见 Makefile test-vertical-jellyfin。
//
// 腿化(naslo-834p,2026-10-22):vertical 竖切函数 §5.2→§5.11 各腿拆
// t.Run 子测试(稳定英文腿名,-run 可单跑取证);装置(门控/素材/容
// 器/fixture)留父函数共享构建一次,成本与断言回归面不变;腿序 = 依
// 赖序(函数内共享状态块注逐腿列明),前置腿 Fatal 使前提缺席时,依
// 赖腿开头查前提并 t.Skipf 如实声明「前置腿失败或未运行,本腿跳
// 过」,不盲跑挂;任一子测试红仍红整个函数,取证面从整函数一次机
// 会改为逐腿归属。

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"sync/atomic"
	"syscall"
	"testing"
	"time"

	curated "naslo/integrations/jellyfin"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// jfContainerSeq 给真容器腿的容器名加进程内单调序号(naslo-fs1e):三条
// 腿并行各自起容器,序号保证名字在进程内确定性唯一,时间戳段保留跨进程
// 唯一性;角色段(vert/matrix/pin2)保留 docker ps 取证语义。
var jfContainerSeq atomic.Int64

func needRealDocker(t *testing.T) string {
	t.Helper()
	bin, err := exec.LookPath("docker")
	if err != nil {
		t.Skipf("docker binary not found (network-free vertical slices skip): %v", err)
	}
	if out, err := exec.Command(bin, "info", "--format", "ok").CombinedOutput(); err != nil {
		t.Skipf("docker daemon unreachable (network-free vertical slices skip): %v (%s)", err, out)
	}
	// 启动时孤儿清点(naslo-d64h/naslo-zb3i,批级卫生):回收被杀会话遗
	// 留的 nas-* compose 栈(防地址池耗尽连环红)与 naslo-jf-* 裸容器(本
	// 包各真容器腿的泄漏面,凭会话标签+标记证明属主已死才回收;活栈/
	// 无标记只报告)。
	testutil.ReapOrphanStacks(t, bin)
	needCachedImage(t, curated.Image)
	return bin
}

func needCachedImage(t *testing.T, image string) {
	t.Helper()
	out, err := exec.Command("docker", "images", "-q", image).Output()
	if err != nil || len(strings.TrimSpace(string(out))) == 0 {
		t.Skipf("image %q not cached locally (network-free vertical slices skip): %v", image, err)
	}
}

// requireFreeSpace 门控"宿主文件系统空闲量"类上游硬前提(naslo-ji7:
// 12.1.0 备份要求备份目录所在文件系统 ≥5GiB 空闲,容器日志逐字在案)。
// 空闲不足 = 环境前提缺席,与 needCachedImage 同姿势 t.Skip(逐字
// statfs 入账,无证据不归因);前提满足时调用方断言照常全跑。Bavail
// 是普通用户可用余量,与上游盘面检查同语义(测试容器以宿主 uid 运行)。
func requireFreeSpace(t *testing.T, dir string, min uint64) {
	t.Helper()
	var st syscall.Statfs_t
	if err := syscall.Statfs(dir, &st); err != nil {
		t.Fatalf("statfs %s: %v", dir, err)
	}
	free := st.Bavail * uint64(st.Bsize)
	if free < min {
		t.Skipf("upstream precondition unmet on this host: %s has %d bytes free, pinned 12.1.0 backup contract requires %d (statfs verbatim: bavail=%d bsize=%d); naslo-ji7",
			dir, free, min, st.Bavail, st.Bsize)
	}
}

func needFFmpeg(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skipf("host ffmpeg not found (real-media vertical legs skip): %v", err)
	}
}

type verticalFixture struct {
	t      *testing.T
	svc    *Service
	store  *Store
	sealer *sealerFake
	db     *sqlite.DB
	base   string
}

// verticalSessionReadback is the subset of Jellyfin 12.1.0 SessionInfoDto
// needed to verify playback state through the management endpoint. Field
// names follow reference/openapi/jellyfin-openapi-12.1.0.json exactly.
type verticalSessionReadback struct {
	UserID         string `json:"UserId"`
	NowPlayingItem *struct {
		ID string `json:"Id"`
	} `json:"NowPlayingItem"`
}

func readVerticalSessions(ctx context.Context, ctl endpoint) ([]verticalSessionReadback, string, error) {
	raw, err := ctl.callBody(ctx, http.MethodGet, "/Sessions")
	if err != nil {
		return nil, string(raw), err
	}
	var sessions []verticalSessionReadback
	if err := json.Unmarshal(raw, &sessions); err != nil {
		return nil, string(raw), fmt.Errorf("decode Jellyfin SessionInfoDto array: %w", err)
	}
	return sessions, string(raw), nil
}

func newVerticalFixture(t *testing.T, baseURL string) *verticalFixture {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: t.TempDir() + "/control.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db (v025 chain): %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	fx := &verticalFixture{t: t, sealer: newSealerFake(), db: db, base: baseURL}
	fx.store = NewStore(db)
	svc, err := NewService(ServiceConfig{
		DB:       db,
		Sealer:   fx.sealer,
		Identity: clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "naslo-vertical", Version: "0.1.0"},
		BaseURL: func(ctx context.Context, appInstanceUID string) (string, *http.Client, error) {
			return baseURL, &http.Client{Timeout: 60 * time.Second}, nil
		},
	})
	if err != nil {
		t.Fatalf("new service: %v", err)
	}
	fx.svc = svc
	return fx
}

// mustControl 组装控制面端点(管理 key 从密封面开启;验证"管理 key 仅
// 控制面"的另一半:同一 key 在控制面可用)。
func (fx *verticalFixture) mustControl() endpoint {
	fx.t.Helper()
	st, err := fx.store.GetInstance(context.Background(), "app-1")
	if err != nil {
		fx.t.Fatal(err)
	}
	key, err := fx.sealer.Open(context.Background(), st.ManagementSecretRef, PurposeManagement)
	if err != nil {
		fx.t.Fatal(err)
	}
	return controlPlane(fx.base, &http.Client{Timeout: 60 * time.Second},
		clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "naslo-vertical", Version: "0.1.0"}, string(key))
}

func (fx *verticalFixture) bindingRef(sessionID string) string {
	b, err := fx.store.GetSessionBinding(context.Background(), sessionID)
	if err != nil {
		fx.t.Fatal(err)
	}
	return b.BackendSessionRef
}

// startJellyfinContainer 起一个真 Jellyfin 容器并返回控制面 baseURL 与容
// 器名(取证/日志面用)。宿主端口用 docker 动态分配(127.0.0.1::8096 →
// docker port 读回):三条腿并行(naslo-fs1e)时不再有 freePort 关闭后
// docker 绑定前的竞窗,docker 保证并行腿端口互不相撞。宿主目录经 mounts
// 逐腿独立传入,互不相通。容器用后即清(t.Cleanup rm -f);docker run
// 失败显式 FAIL 并登记原因(镜像已由 needRealDocker 预门控,run 失败不
// 是环境缺席)。容器名与会话标签走 testutil 裸容器合同(naslo-zb3i):
// 名字落 naslo-jf-* 清点命名空间,标签指向 TempDir 内的属主标记——被杀
// 会话(SIGKILL/超时,t.Cleanup 不运行)遗留的容器由下一轮竖切门的
// ReapOrphanStacks 凭标记可证明回收;正常收尾标记随 TempDir 消失。
func startJellyfinContainer(t *testing.T, bin, role string, mounts ...string) (string, string) {
	t.Helper()
	name := testutil.BareSessionContainerName(role, jfContainerSeq.Add(1))
	args := []string{"run", "-d", "--name", name, "-p", "127.0.0.1::8096",
		"--label", testutil.StampBareSession(t, t.TempDir())}
	for _, m := range mounts {
		args = append(args, "-v", m)
	}
	args = append(args, "--user", fmt.Sprintf("%d:%d", os.Getuid(), os.Getgid()), curated.Image)
	if out, err := exec.Command(bin, args...).CombinedOutput(); err != nil {
		t.Fatalf("docker run %s: %v (%s)", curated.Image, err, out)
	}
	t.Cleanup(func() { _ = exec.Command(bin, "rm", "-f", name).Run() })
	out, err := exec.Command(bin, "port", name, "8096").CombinedOutput()
	if err != nil {
		t.Fatalf("docker port 8096: %v (%s)", err, strings.TrimSpace(string(out)))
	}
	line := strings.TrimSpace(strings.Split(string(out), "\n")[0])
	idx := strings.LastIndex(line, ":")
	if idx < 0 {
		t.Fatalf("cannot parse docker port output: %q", line)
	}
	port, err := strconv.Atoi(strings.TrimSpace(line[idx+1:]))
	if err != nil {
		t.Fatalf("cannot parse port from %q: %v", line, err)
	}
	return fmt.Sprintf("http://127.0.0.1:%d", port), name
}

func TestJellyfinDeepIntegrationVerticalRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	needFFmpeg(t)
	// 三条真容器腿容器互不相通,并行收总时长(naslo-fs1e;预算形态见文件头)。
	t.Parallel()

	ctx := context.Background()
	base := t.TempDir()
	dataDir := filepath.Join(base, "appdata")
	mediaDir := filepath.Join(base, "media")
	// §5.5 多 SharedFolder 挂载腿的两个宿主原目录(每个 SF 一个;容器内
	// 落点是策展派生 MediaTarget(ID),与库创建 paths 同源)。
	mediaA := filepath.Join(base, "media-a")
	mediaB := filepath.Join(base, "media-b")
	for _, d := range []string{dataDir, mediaDir, mediaA, mediaB} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}

	// 素材命名钉(修 flaky,修前红逐字:2026-10-07 环境实机 "Feature.mp4"
	// 被上游 12.1.0 远程元数据命中改名索引为 "Late Night Double Feature"
	// ——TMDb 按 "Feature" 检索的首位真实影片,环境依赖,非本轮改动面;
	// 证据 /tmp/jf55-vertical-resume.log vertical_test.go §5.6 never
	// indexed)。文件名带随机后缀 = 远程匹配确定性失败,上游回退文件名,
	// Name 恒等于基名(实测回退行为本机钉死)。"sample" 一词仍回避
	// (该词被上游解析器忽略,12.1.0 实机钉出)。
	featureBase := fmt.Sprintf("NasloFeature%d", time.Now().UnixNano())
	feature := filepath.Join(mediaDir, featureBase+".mp4")
	gen := exec.Command("ffmpeg", "-hide_banner", "-loglevel", "error",
		"-f", "lavfi", "-i", "testsrc=duration=480:size=320x240:rate=10",
		"-f", "lavfi", "-i", "sine=frequency=440:duration=480",
		"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
		"-c:a", "aac", "-b:a", "48k", "-shortest", "-movflags", "+faststart", feature)
	if out, err := gen.CombinedOutput(); err != nil {
		t.Fatalf("ffmpeg generate: %v (%s)", err, out)
	}

	baseURL, name := startJellyfinContainer(t, bin, "vert",
		dataDir+":/config",
		// §5.5:每个被选择的 Shared Folder 一张只读绑定,容器内路径 =
		// 策展 MediaTarget 纯派生(与策展 compose 渲染的绑定落点同一函
		// 数;naslo-xvzz 后库创建 paths 钉恰等,主腿 sf_movies 同源)。
		mediaDir+":"+curated.MediaTarget("sf_movies")+":ro",
		mediaA+":"+curated.MediaTarget("sf_a")+":ro",
		mediaB+":"+curated.MediaTarget("sf_b")+":ro")
	waitHealthy(t, baseURL, 5*time.Minute)

	fx := newVerticalFixture(t, baseURL)
	enableSessionIdentityEvidence(fx)

	// ===== 腿化(naslo-834p):装置以上共享构建一次,以下逐腿 t.Run =====
	// 子测试不加 t.Parallel:腿序 = 依赖序,按声明序顺序执行。
	//   §5.2 init → st/ctl;§5.3/§5.4 users → m1/m2(sess-1/sess-2);
	//   §5.5 建库 → moviesLibCreated;§5.6 索引 → featureID;
	//   §5.7 直解 → plan/ticket;§5.8 直连腿消费 ticket(相互独立);
	//   §5.9 播放态消费 featureID+plan → playbackStarted/progressReported/pos
	//   (Resume 腿吃 progressReported,stop 腿吃 playbackStarted+pos);
	//   凭据隔离腿杀死并撤销 sess-1 —— 其后的 §5.11 备份/恢复只用 sess-2;
	//   §5.11 备份 → entry,恢复腿消费 entry+st+ctl+m2。
	// 各腿正文逐字保留(仅共享变量接线 :=→= 与缩进);前置腿 Fatal 使前
	// 提缺席时,依赖腿开头检查前提并在缺席时 t.Skipf 如实声明(-run 过滤
	// 单跑时前提同样缺席,同理让行),不盲跑挂;任一子测试红仍红整个函数。
	var (
		err              error
		st               InstanceState // §5.2 产出:实例状态(§5.11 恢复腿身份对账)
		ctl              endpoint      // §5.2 产出:管理 key 控制面
		m1, m2           UserMapping   // §5.3/§5.4 产出:alice/bob 映射
		moviesLibCreated bool          // §5.5 建库腿完成(feature 所在库)
		featureID        string        // §5.6 产出:索引收敛的影片 ID
		plan             PlaybackPlan  // §5.7 产出:直解计划(§5.9 start/stop 复用)
		ticket           string        // §5.7 产出:资源网关根 ticket(§5.8 直连腿复用)
		playbackStarted  bool          // §5.9 产出:start 已上报(stop 腿前提)
		progressReported bool          // §5.9 产出:progress 已上报(Resume 腿前提)
		pos              int64         // §5.9 产出:进度位置(stop 腿复用)
		entry            BackupEntry   // §5.11 产出:备份条目(恢复腿输入)
	)

	// ===== §5.2 新实例初始化(先读 → Startup → 管理 key,写后读回)=====
	t.Run("5.2-instance-init", func(t *testing.T) {
		st, err = fx.svc.InitializeInstance(ctx, "app-1", "")
		if err != nil {
			t.Fatalf("§5.2 initialize: %v", err)
		}
		if !versionWithinContract(st.BackendVersion) {
			t.Fatalf("§5.2 observed version %q outside %s", st.BackendVersion, SupportedContract)
		}
		if st.BackendInstanceID == "" || st.ManagementSecretRef == "" || st.BootstrapSecretRef == "" {
			t.Fatalf("§5.2 instance state incomplete: %+v", st)
		}
		if _, err := fx.svc.InitializeInstance(ctx, "app-1", ""); !isCode(err, errs.CodeAlreadyExists) {
			t.Fatalf("§5.2 second initialize not refused: %v", err)
		}
		ctl = fx.mustControl()
		if _, err := ctl.ListLibraries(ctx); err != nil {
			t.Fatalf("§5.2 management key unusable on the control plane: %v", err)
		}
	})

	// ===== §5.3/§5.4 用户映射 + 策略 + Quick Connect session =====
	// 依赖:§5.2(实例已初始化)。产出:m1/m2 —— sess-1/sess-2 会话与映射,后腿前提。
	t.Run("5.3-5.4-users-sessions-policy", func(t *testing.T) {
		if st.BackendInstanceID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.2 instance-init 未产出实例状态(BackendInstanceID 空)")
		}
		if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
			t.Fatalf("§5.4 establish alice: %v", err)
		}
		if err := fx.svc.EstablishSession(ctx, "naslo-sess-2", "principal-2", "Bob"); err != nil {
			t.Fatalf("§5.4 establish bob: %v", err)
		}
		m1, err = fx.store.GetUserMapping(ctx, "app-1", "principal-1")
		if err != nil {
			t.Fatalf("§5.3 mapping alice: %v", err)
		}
		m2, err = fx.store.GetUserMapping(ctx, "app-1", "principal-2")
		if err != nil {
			t.Fatalf("§5.3 mapping bob: %v", err)
		}
		if m1.BackendUserID == m2.BackendUserID {
			t.Fatal("§5.3 two principals share one backend user (isolation broken)")
		}
		for _, m := range []UserMapping{m1, m2} {
			u, err := ctl.GetUser(ctx, m.BackendUserID)
			if err != nil {
				t.Fatalf("§5.3 read-back user %s: %v", m.BackendUserID, err)
			}
			var policy map[string]any
			if err := json.Unmarshal(u.Policy, &policy); err != nil {
				t.Fatalf("§5.3 policy decode: %v", err)
			}
			if policy["IsAdministrator"] != false || policy["EnableAllFolders"] != false ||
				policy["EnableContentDeletion"] != false || policy["EnablePublicSharing"] != false ||
				policy["EnableMediaPlayback"] != true {
				t.Fatalf("§5.3 media policy not in effect upstream: %v", policy)
			}
		}
	})

	// ===== §5.5 媒体库 + §5.5.1 ACL 映射 =====
	// naslo-xvzz:库 mountPath 恒为 MediaTarget(ID) 纯派生(与容器绑定
	// 落点同源);非派生值在建库口 typed 422,本腿用合法派生值。
	// 依赖:§5.3/§5.4 m1(sess-1 会话)。产出:moviesLibCreated —— feature 所在库,索引腿前提。
	t.Run("5.5-library-create-readback", func(t *testing.T) {
		if m1.BackendUserID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.3/§5.4 users 腿未产出 alice 映射(sess-1 前提缺席)")
		}
		lv, err := fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
			Name: "NasloMovies", CollectionType: "movies",
			Folders: []SharedFolderRef{{ID: "sf_movies", MountPath: curated.MediaTarget("sf_movies"), AllowedPrincipals: []string{"principal-1"}}},
		})
		if err != nil {
			t.Fatalf("§5.5 create library: %v", err)
		}
		vfs, err := ctl.ListLibraries(ctx)
		if err != nil {
			t.Fatalf("§5.5 list upstream: %v", err)
		}
		found := false
		for _, vf := range vfs {
			if vf.Name == "NasloMovies" {
				found = true
				if len(vf.Locations) != 1 || vf.Locations[0] != curated.MediaTarget("sf_movies") || vf.CollectionType != "movies" {
					t.Fatalf("§5.5 library read-back mismatch: %+v", vf)
				}
			}
		}
		if !found {
			t.Fatalf("§5.5 library not listed upstream: %+v", vfs)
		}
		// 授权同步读回:alice 的 EnabledFolders 恒等于其有权库集合。
		pol, err := ctl.GetUser(ctx, m1.BackendUserID)
		if err != nil {
			t.Fatal(err)
		}
		var p1 map[string]any
		_ = json.Unmarshal(pol.Policy, &p1)
		if got := fmt.Sprint(p1["EnabledFolders"]); !strings.Contains(got, lv.UpstreamID) {
			t.Fatalf("§5.5 EnabledFolders not synced: %v (want %s)", got, lv.UpstreamID)
		}
		moviesLibCreated = true
	})

	// §5.5.1:同库不一致主体集 = typed 拒绝(Plan 步先于挂载面判定)。
	// 依赖:§5.3/§5.4 m1(sess-1 会话);与建库腿相互独立(Plan 步拒绝,无上游状态)。
	t.Run("5.5.1-mixed-principals-refused", func(t *testing.T) {
		if m1.BackendUserID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.3/§5.4 users 腿未产出 alice 映射(sess-1 前提缺席)")
		}
		if _, err := fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
			Name: "Mixed", CollectionType: "movies",
			Folders: []SharedFolderRef{
				{ID: "sf_a", MountPath: curated.MediaTarget("sf_a"), AllowedPrincipals: []string{"principal-1"}},
				{ID: "sf_b", MountPath: curated.MediaTarget("sf_b"), AllowedPrincipals: []string{"principal-2"}},
			},
		}); err == nil || !strings.Contains(err.Error(), "5.5.1") {
			t.Fatalf("§5.5.1 mixed principals not refused: %v", err)
		}
	})

	// §5.5 多 SharedFolder 挂载(挂载面真机钉死):一库两个 SF,容器内
	// 路径取策展派生落点 MediaTarget(ID)——与容器实际绑定(docker run
	// 的 -v)和策展 compose 渲染的落点同一函数;上游读回 Locations = 全
	// 部派生路径,绑定行与上游一致(无 drift)。
	// 依赖:§5.3/§5.4 m1(sess-1 会话);与建库腿相互独立(各自建各自的库)。
	t.Run("5.5-multi-sf-mount-drift", func(t *testing.T) {
		if m1.BackendUserID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.3/§5.4 users 腿未产出 alice 映射(sess-1 前提缺席)")
		}
		if _, err := fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
			Name: "NasloMulti", CollectionType: "movies",
			Folders: []SharedFolderRef{
				{ID: "sf_a", MountPath: curated.MediaTarget("sf_a"), AllowedPrincipals: []string{"principal-1"}},
				{ID: "sf_b", MountPath: curated.MediaTarget("sf_b"), AllowedPrincipals: []string{"principal-1"}},
			},
		}); err != nil {
			t.Fatalf("§5.5 multi-mount create: %v", err)
		}
		vfs, err := ctl.ListLibraries(ctx)
		if err != nil {
			t.Fatalf("§5.5 multi-mount list upstream: %v", err)
		}
		multiSeen := false
		for _, vf := range vfs {
			if vf.Name == "NasloMulti" {
				multiSeen = true
				if !sameStrings(vf.Locations, []string{curated.MediaTarget("sf_a"), curated.MediaTarget("sf_b")}) {
					t.Fatalf("§5.5 multi-mount read-back locations = %v, want both curated targets", vf.Locations)
				}
			}
		}
		if !multiSeen {
			t.Fatalf("§5.5 multi-mount library not listed upstream: %+v", vfs)
		}
		libs, err := fx.svc.MediaLibraries(ctx, sessAuth("naslo-sess-1"))
		if err != nil {
			t.Fatalf("§5.5 multi-mount binding list: %v", err)
		}
		driftSeen := map[string]string{}
		for _, l := range libs {
			driftSeen[l.Name] = l.Drift
		}
		if driftSeen["NasloMulti"] != "" || driftSeen["NasloMovies"] != "" {
			t.Fatalf("§5.5 bindings disagree with upstream (drift): %v", driftSeen)
		}
	})

	// 扫描:204 不是完成,等任务 Idle(§5.5 契约)。
	// 依赖:§5.3/§5.4 m1(sess-1 会话)。产出:扫描收敛(§5.6 索引腿的事实前提)。
	t.Run("5.5-scan-idle", func(t *testing.T) {
		if m1.BackendUserID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.3/§5.4 users 腿未产出 alice 映射(sess-1 前提缺席)")
		}
		if _, err := fx.svc.MediaScanLibrary(ctx, sessAuth("naslo-sess-1")); err != nil {
			t.Fatalf("§5.5 scan: %v", err)
		}
		waitScanIdle(t, ctl, 4*time.Minute)
	})

	// ===== §5.6 影音浏览 =====
	// 依赖:§5.5 建库腿(moviesLibCreated)。产出:featureID —— §5.6 详情/§5.7/§5.9 各腿前提。
	t.Run("5.6-index-convergence", func(t *testing.T) {
		if !moviesLibCreated {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.5 建库腿未完成(feature 无库可索引)")
		}
		deadline := time.Now().Add(3 * time.Minute)
		for featureID == "" {
			page, err := fx.svc.MediaItems(ctx, sessAuth("naslo-sess-1"), ItemsQuery{Recursive: true, IncludeItemTypes: "Movie"})
			if err != nil {
				t.Fatalf("§5.6 items: %v", err)
			}
			for _, it := range page.Items {
				if it.Name == featureBase {
					featureID = it.ID
				}
			}
			if featureID == "" {
				if time.Now().After(deadline) {
					t.Fatalf("§5.6 %s never indexed (%+v)", featureBase, page.Items)
				}
				time.Sleep(5 * time.Second)
			}
		}
	})

	// ===== §5.6 详情/搜索/首页 =====依赖:§5.6 索引腿 featureID。
	t.Run("5.6-browse-detail-search-home", func(t *testing.T) {
		if featureID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.6 索引腿未产出 featureID")
		}
		detail, err := fx.svc.MediaItem(ctx, sessAuth("naslo-sess-1"), featureID)
		if err != nil || detail.ID != featureID || detail.MediaType != "Video" {
			t.Fatalf("§5.6 item detail = %+v err=%v", detail, err)
		}
		if hits, err := fx.svc.MediaSearch(ctx, sessAuth("naslo-sess-1"), "Feat"); err != nil || len(hits) == 0 {
			t.Fatalf("§5.6 search = %v err=%v", hits, err)
		}
		home, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1"))
		if err != nil || len(home.Libraries) == 0 {
			t.Fatalf("§5.6 home = %+v err=%v", home, err)
		}
	})

	// 双用户隔离:bob 看不到 alice 的库(授权真实执行)。
	// 依赖:§5.5 建库腿(alice 的库必须在场,否则隔离断言空洞)+ m2(bob 会话)。
	t.Run("5.6-user-isolation", func(t *testing.T) {
		if !moviesLibCreated || m2.BackendUserID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:建库腿未完成或 bob 映射缺席(隔离断言无意义)")
		}
		bobHome, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-2", "principal-2"))
		if err != nil {
			t.Fatalf("§5.6 bob home: %v", err)
		}
		for _, lib := range bobHome.Libraries {
			if lib.Name == "NasloMovies" {
				t.Fatalf("§5.6 bob sees alice's library — EnabledFolders authorization broken: %+v", bobHome.Libraries)
			}
		}
	})

	// ===== §5.6 收藏/播放标记 =====依赖:§5.6 索引腿 featureID。
	t.Run("5.6-favorite-played", func(t *testing.T) {
		if featureID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.6 索引腿未产出 featureID")
		}
		if fav, err := fx.svc.MediaSetFavorite(ctx, sessAuth("naslo-sess-1"), featureID, true); err != nil || !fav {
			t.Fatalf("§5.6 favorite = %v err=%v", fav, err)
		}
		if played, err := fx.svc.MediaSetPlayed(ctx, sessAuth("naslo-sess-1"), featureID, true); err != nil || !played {
			t.Fatalf("§5.6 played = %v err=%v", played, err)
		}
		if _, err := fx.svc.MediaSetPlayed(ctx, sessAuth("naslo-sess-1"), featureID, false); err != nil {
			t.Fatalf("§5.6 unplayed: %v", err)
		}
	})

	// ===== §5.7/§5.8 播放准备 + 资源网关 =====
	// 依赖:§5.6 featureID。产出:plan(§5.9 start/stop 复用)+ ticket(§5.8 各直连腿复用)。
	t.Run("5.7-prepare-directplay", func(t *testing.T) {
		if featureID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.6 索引腿未产出 featureID")
		}
		plan, err = fx.svc.MediaPreparePlayback(ctx, sessAuth("naslo-sess-1"), featureID, PlaybackCapabilities{
			Containers: []string{"mp4"}, VideoCodecs: []string{"h264"}, AudioCodecs: []string{"aac"},
			HLS: true, MaxBitrate: 120000000,
		}, 0)
		if err != nil {
			t.Fatalf("§5.7 prepare: %v", err)
		}
		if plan.PlaySessionID == "" || !strings.HasPrefix(plan.ResourceURL, "/api/media/resources/") {
			t.Fatalf("§5.7 plan = %+v", plan)
		}
		ticket = strings.TrimPrefix(plan.ResourceURL, "/api/media/resources/")
	})

	// Range/206 直连腿(公开 stream 路由,经网关;头保留逐字断言)。
	// 依赖:§5.7 ticket。
	t.Run("5.8-range-206", func(t *testing.T) {
		if ticket == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.7 直解腿未产出 ticket")
		}
		rec := httptest.NewRecorder()
		req := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+ticket, nil)
		req.Header.Set("Range", "bytes=0-99")
		if err := fx.svc.Gateway().ServeResource(ctx, rec, req, "naslo-sess-1", "principal-1"); err != nil {
			t.Fatalf("§5.8 range request: %v", err)
		}
		if rec.Code != http.StatusPartialContent || rec.Body.Len() != 100 {
			t.Fatalf("§5.8 range = %d, %d bytes (want 206, 100)", rec.Code, rec.Body.Len())
		}
		if rec.Header().Get("Content-Range") == "" || rec.Header().Get("Accept-Ranges") != "bytes" {
			t.Fatalf("§5.8 range headers dropped: %v", rec.Header())
		}
	})

	// 416 直连腿(真容器,naslo-6xx.32):越界 Range 探测时长,上游 416
	// 连头直写——不折 DEPENDENCY_BLOCKED→409 信封(实机钉上游 416 形状)。
	// 依赖:§5.7 ticket。
	t.Run("5.8-416-probe", func(t *testing.T) {
		if ticket == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.7 直解腿未产出 ticket")
		}
		rec416 := httptest.NewRecorder()
		req416 := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+ticket, nil)
		req416.Header.Set("Range", "bytes=999999999-")
		if err := fx.svc.Gateway().ServeResource(ctx, rec416, req416, "naslo-sess-1", "principal-1"); err != nil {
			t.Fatalf("§5.8 416 probe surfaced as typed error: %v (%v)", err, errDetails(err))
		}
		if rec416.Code != http.StatusRequestedRangeNotSatisfiable {
			t.Fatalf("§5.8 416 probe = %d, want upstream 416 passed through", rec416.Code)
		}
		if rec416.Header().Get("Content-Range") == "" {
			t.Fatalf("§5.8 416 probe dropped Content-Range: %v", rec416.Header())
		}
	})

	// HEAD 直连腿(真容器,naslo-6xx.32):HEAD = 同票 GET 的头语义、零
	// body;带 Range 时状态语义与 GET 同源(206)。
	// 依赖:§5.7 ticket。
	t.Run("5.8-head-semantics", func(t *testing.T) {
		if ticket == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.7 直解腿未产出 ticket")
		}
		recH := httptest.NewRecorder()
		reqH := httptest.NewRequest(http.MethodHead, "/api/media/resources/"+ticket, nil)
		if err := fx.svc.Gateway().ServeResource(ctx, recH, reqH, "naslo-sess-1", "principal-1"); err != nil {
			t.Fatalf("§5.8 HEAD request: %v", err)
		}
		if recH.Code != http.StatusOK || recH.Body.Len() != 0 {
			t.Fatalf("§5.8 HEAD = %d, %d bytes (want 200, 0)", recH.Code, recH.Body.Len())
		}
		recHR := httptest.NewRecorder()
		reqHR := httptest.NewRequest(http.MethodHead, "/api/media/resources/"+ticket, nil)
		reqHR.Header.Set("Range", "bytes=0-99")
		if err := fx.svc.Gateway().ServeResource(ctx, recHR, reqHR, "naslo-sess-1", "principal-1"); err != nil {
			t.Fatalf("§5.8 HEAD range: %v", err)
		}
		if recHR.Code != http.StatusPartialContent || recHR.Body.Len() != 0 {
			t.Fatalf("§5.8 HEAD range = %d, %d bytes (want 206, 0)", recHR.Code, recHR.Body.Len())
		}
	})

	// 转码腿:播放器不上报任何直解能力(空 DirectPlay 面)→ 上游只能
	// 给 TranscodingUrl → HLS 三级再 ticket 化(实测:带直解能力时上游
	// 对 h264/aac 原生直解,不转码)。
	// 依赖:§5.6 featureID(tpPlan 本腿自产即消费,不跨腿)。
	t.Run("5.8-hls-transcode-reticket", func(t *testing.T) {
		if featureID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.6 索引腿未产出 featureID")
		}
		tpPlan, err := fx.svc.MediaPreparePlayback(ctx, sessAuth("naslo-sess-1"), featureID, PlaybackCapabilities{
			HLS: true,
		}, 0)
		if err != nil {
			t.Fatalf("§5.7 transcode prepare: %v", err)
		}
		if tpPlan.Method != "Transcode" {
			t.Fatalf("§5.7 expected the transcode face, got %+v", tpPlan)
		}
		master := gatewayGet(t, fx, tpPlan.ResourceURL)
		variant := ticketedLine(t, master, "master playlist child")
		variantBody := gatewayGet(t, fx, "/api/media/resources/"+variant)
		segment := ticketedLine(t, variantBody, "variant playlist segment")
		seg := gatewayGet(t, fx, "/api/media/resources/"+segment)
		if len(seg) == 0 {
			t.Fatal("§5.8 segment body is empty")
		}
	})

	// ticket 绑定:bob 用 alice 的 ticket = typed 拒绝。
	// 依赖:§5.7 ticket + m2(bob 会话)。
	t.Run("5.8-ticket-binding", func(t *testing.T) {
		if ticket == "" || m2.BackendUserID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:ticket 或 bob 映射缺席")
		}
		rec2 := httptest.NewRecorder()
		req2 := httptest.NewRequest(http.MethodGet, "/api/media/resources/"+ticket, nil)
		if err := fx.svc.Gateway().ServeResource(ctx, rec2, req2, "naslo-sess-2", "principal-2"); !isCode(err, errs.CodePermissionDenied) {
			t.Fatalf("§5.8 foreign session on ticket = %v", err)
		}
	})

	// ===== §5.9 播放状态 → Resume(Jellyfin 是事实来源)=====
	// 事件序列 = 实测钉死的两拍:start(0)→ progress(2min);只发 start
	// 不发 progress,上游不落 Resume 位置。位置 2min = 25%,高于上游
	// MinResumePct 缺省 5%(实测:低于该阈值的进度被上游丢弃,不入
	// Resume;12.1.0 对照实验钉出)。
	// 依赖:§5.6 featureID、§5.7 plan.PlaySessionID、m2(隔离校验)。产出:playbackStarted/progressReported/pos。
	t.Run("5.9-playback-state-sessions", func(t *testing.T) {
		if featureID == "" || plan.PlaySessionID == "" || m2.BackendUserID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:featureID/直解 plan 或 bob 映射缺席")
		}
		zero := int64(0)
		pos = int64(1_200_000_000) // 2min / 8min = 25%
		if err := fx.svc.MediaStartPlayback(ctx, sessAuth("naslo-sess-1"), PlayReport{ItemID: featureID, PlaySessionID: plan.PlaySessionID, PositionTicks: &zero, IsPaused: boolPtr(false), PlayMethod: "DirectPlay"}); err != nil {
			t.Fatalf("§5.9 start: %v", err)
		}
		playbackStarted = true
		if err := fx.svc.MediaPlaybackProgress(ctx, sessAuth("naslo-sess-1"), PlayReport{ItemID: featureID, PlaySessionID: plan.PlaySessionID, PositionTicks: &pos, IsPaused: boolPtr(false), PlayMethod: "DirectPlay"}); err != nil {
			t.Fatalf("§5.9 progress: %v", err)
		}
		progressReported = true
		// Management-plane readback pins the real SessionInfoDto shape and proves
		// that the playback report reached the session for Alice and this item.
		// /Sessions returns SessionInfoDto[]; each entry identifies UserId and its
		// current BaseItemDto through NowPlayingItem.Id (OpenAPI 12.1.0).
		var playingSessions []verticalSessionReadback
		var playingJSON string
		readbackEnd := time.Now().Add(20 * time.Second)
		readbackCtx, cancelReadback := context.WithDeadline(ctx, readbackEnd)
		defer cancelReadback()
		for time.Now().Before(readbackEnd) {
			var readErr error
			playingSessions, playingJSON, readErr = readVerticalSessions(readbackCtx, ctl)
			if readErr != nil {
				t.Fatalf("§5.9 GET /Sessions after start: %v; observed JSON=%s", readErr, playingJSON)
			}
			found := false
			for _, session := range playingSessions {
				if session.UserID == m1.BackendUserID && session.NowPlayingItem != nil && session.NowPlayingItem.ID == featureID {
					found = true
					break
				}
			}
			if found {
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		playingFound := false
		for _, session := range playingSessions {
			if session.UserID == m1.BackendUserID && session.NowPlayingItem != nil && session.NowPlayingItem.ID == featureID {
				playingFound = true
				break
			}
		}
		if !playingFound {
			t.Fatalf("§5.9 GET /Sessions did not show user %s playing item %s within 20s; observed JSON=%s", m1.BackendUserID, featureID, playingJSON)
		}
		verifySessionPlaybackIsolation(t, fx, ctl, featureID, plan, m1, m2)
	})

	// ===== §5.9 Resume 浮现 =====依赖:§5.9 播放态腿 progressReported(progress 未上报则 Resume 无从浮现)。
	t.Run("5.9-resume", func(t *testing.T) {
		if featureID == "" || !progressReported {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.9 progress 未上报,Resume 无从浮现")
		}
		resumed := false
		pollEnd := time.Now().Add(60 * time.Second)
		for !resumed && time.Now().Before(pollEnd) {
			h, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1"))
			if err != nil {
				t.Fatalf("§5.9 home for resume: %v", err)
			}
			for _, it := range h.Resume {
				if it.ID == featureID && it.PlaybackPosition != nil && *it.PlaybackPosition > 0 {
					resumed = true
				}
			}
			if !resumed {
				time.Sleep(5 * time.Second)
			}
		}
		if !resumed {
			// 失败取证(修前红纪律的观测事实):上游权威面与列表面的原文。
			var dbg strings.Builder
			if raw, err := ctl.callBody(ctx, "GET", "/UserItems/"+featureID+"/UserData", "userId", m1.BackendUserID); err == nil {
				dbg.WriteString("userdata=" + string(raw) + "; ")
			} else {
				dbg.WriteString(fmt.Sprintf("userdata err=%v; ", err))
			}
			if raw, err := ctl.callBody(ctx, "GET", "/UserItems/Resume", "userId", m1.BackendUserID, "Limit", "12"); err == nil {
				dbg.WriteString("resume-raw=" + string(raw) + "; ")
			} else {
				dbg.WriteString(fmt.Sprintf("resume err=%v; ", err))
			}
			t.Fatalf("§5.9 progress never surfaced as resumable state; %s", dbg.String())
		}
	})

	// ===== §5.9 停止与会话清场 =====依赖:§5.9 播放态腿 playbackStarted(pos 复用)。
	t.Run("5.9-stop-clears-sessions", func(t *testing.T) {
		if !playbackStarted {
			t.Skipf("前置腿失败或未运行,本腿跳过:§5.9 start 未上报,无从停止")
		}
		if err := fx.svc.MediaStopPlayback(ctx, sessAuth("naslo-sess-1"), PlayReport{ItemID: featureID, PlaySessionID: plan.PlaySessionID, PositionTicks: &pos, PlayMethod: "DirectPlay"}); err != nil {
			t.Fatalf("§5.9 stop: %v", err)
		}
		// A stopped device session may remain in /Sessions with NowPlayingItem=null;
		// require the target item to disappear from every session, so an orphaned
		// playback session cannot pass merely because Alice's row changed.
		var stoppedJSON string
		stopReadbackEnd := time.Now().Add(30 * time.Second)
		stopped := false
		stopReadbackCtx, cancelStopReadback := context.WithDeadline(ctx, stopReadbackEnd)
		defer cancelStopReadback()
		for time.Now().Before(stopReadbackEnd) {
			sessions, raw, readErr := readVerticalSessions(stopReadbackCtx, ctl)
			stoppedJSON = raw
			if readErr != nil {
				t.Fatalf("§5.9 GET /Sessions after stop: %v; observed JSON=%s", readErr, stoppedJSON)
			}
			stillPlaying := false
			for _, session := range sessions {
				if session.NowPlayingItem != nil && session.NowPlayingItem.ID == featureID {
					stillPlaying = true
					break
				}
			}
			if !stillPlaying {
				stopped = true
				break
			}
			time.Sleep(500 * time.Millisecond)
		}
		if !stopped {
			t.Fatalf("§5.9 GET /Sessions still reports item %s as NowPlaying after stop for 30s; observed JSON=%s", featureID, stoppedJSON)
		}
	})

	// ===== 凭据隔离实证(验收红线)=====
	// (1) 内容请求只走映射用户 session:直接在上游撤销该后端 session
	//     (用户自己的 token 调 POST /Sessions/Logout;实测 12.1.0 的撤
	//     销路由),随后的数据面请求吃上游 401 → typed DEPENDENCY_BLOCKED
	//     + backend_auth_invalid(401 归态,不透传成客户端 401)——
	//     不重建会话、不换管理凭据、不回退(README §8;结构性:数据面
	//     端点只从用户 session 构造,401 重试路径不存在)。
	// 依赖:m1(sess-1 绑定)。本腿上游登出并撤销 sess-1 —— 其后各腿只用 sess-2(§5.11 全程走 bob)。
	t.Run("credential-isolation-revoke", func(t *testing.T) {
		if m1.BackendUserID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:alice 映射缺席(sess-1 绑定前提)")
		}
		ref := fx.bindingRef("naslo-sess-1")
		origTok, err := fx.sealer.Open(ctx, ref, PurposeUserSession)
		if err != nil {
			t.Fatal(err)
		}
		if err := userSession(fx.base, &http.Client{Timeout: 30 * time.Second},
			clientIdentity{Client: "Naslo", Device: "nasd", DeviceID: "naslo-vertical", Version: "0.1.0"},
			string(origTok)).Logout(ctx); err != nil {
			t.Fatalf("isolation: upstream logout: %v", err)
		}
		if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); !isCode(err, errs.CodeDependencyBlocked) ||
			mediaState(err) != stateBackendAuthInvalid {
			t.Fatalf("isolation: dead user session not refused typed: %v", err)
		}
		// (2) 控制面在同一受损状态下照常工作:凭据层互不污染。
		if _, err := ctl.ListLibraries(ctx); err != nil {
			t.Fatalf("isolation: control plane poisoned by user session death: %v", err)
		}
		// (3) 撤销会话(§4.3):上游 session 已死,撤销按 401 幂等完成,
		//     绑定摘除并读回缺席。
		if err := fx.svc.RevokeSession(ctx, "naslo-sess-1"); err != nil {
			t.Fatalf("revoke: %v", err)
		}
		if err := fx.svc.RevokeSession(ctx, "naslo-sess-1"); err != nil {
			t.Fatalf("revoke not idempotent: %v", err)
		}
		if _, err := fx.svc.MediaHome(ctx, sessAuth("naslo-sess-1")); !isCode(err, errs.CodeNotFound) {
			t.Fatalf("revoked session still served: %v", err)
		}
	})

	// ===== §5.11 备份与恢复(真破坏腿 + 恢复后重验)=====
	// 前置一(naslo-ji7 根因,2026-10-06 容器日志取证实钉):12.1.0 备份
	// 有硬盘面前提——备份目录须 ≥5GiB 空闲,否则 500
	// "System.InvalidOperationException: The backup directory
	// '/config/data/backups' does not have at least '5GiB' free space"。
	// /config 绑定宿主临时目录(t.TempDir(),常为 tmpfs),空闲量贴着该
	// 红线随宿主状态波动 = 本腿历史时红时绿的机制(此前票面"扫描互斥"
	// 假设被该取证否证)。前提缺席 = 环境事实,与镜像未缓存同姿势
	// t.Skip 登记(带逐字 statfs),不伪造红绿;前提满足时断言照常全跑。
	// 依赖:m2(sess-2 备份会话)。产出:entry —— 恢复腿输入。
	t.Run("5.11-backup", func(t *testing.T) {
		if m2.BackendUserID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:bob 映射缺席(sess-2 备份会话前提)")
		}
		requireFreeSpace(t, dataDir, 5<<30)
		// 前置二(既钉互斥契约的执行面,事实归属 backup.go 头注 6xx.6 实钉:
		// 备份与库扫描互斥,先观察 ScanStatus 再创建):与 §5.5 同一形态轮询
		// ScheduledTasks 等扫描排空;等不到按诚实语义 FAIL(带逐字任务状态),
		// 不是 sleep 掩盖。
		waitScanIdle(t, ctl, 2*time.Minute)
		entry, err = fx.svc.BackupCreate(ctx, sessAuth("naslo-sess-2"))
		if err != nil {
			// 取证纪律(无证据不归因):上游 500 的响应体是泛化词("Error
			// processing request"),互斥等真实原因在容器日志(WRN/异常栈)。
			// 失败即逐字存档日志尾,判因以日志为准,不猜。
			if out, logErr := exec.Command(bin, "logs", "--tail", "120", name).CombinedOutput(); logErr == nil && len(out) > 0 {
				t.Fatalf("§5.11 backup create: %v\n--- jellyfin container log tail (verbatim) ---\n%s", err, out)
			}
			t.Fatalf("§5.11 backup create: %v", err)
		}
		list, err := fx.svc.BackupList(ctx, sessAuth("naslo-sess-2"))
		if err != nil || len(list) == 0 {
			t.Fatalf("§5.11 backup list = %+v err=%v", list, err)
		}
		manifest, err := fx.svc.BackupManifest(ctx, sessAuth("naslo-sess-2"), entry.Path)
		if err != nil || manifest.Path != entry.Path {
			t.Fatalf("§5.11 manifest = %+v err=%v", manifest, err)
		}
	})

	// ===== §5.11 恢复与恢复后重验(§5.11 逐字清单)=====依赖:§5.11 备份腿 entry、§5.2 st(身份对账)、m2。
	t.Run("5.11-restore-verify", func(t *testing.T) {
		if entry.Path == "" || st.BackendInstanceID == "" || m2.BackendUserID == "" {
			t.Skipf("前置腿失败或未运行,本腿跳过:备份腿未产出 entry(或实例状态/bob 映射缺席)")
		}
		_, err = fx.svc.BackupRestore(ctx, sessAuth("naslo-sess-2"), entry.Path)
		if err != nil {
			var e *errs.Error
			if !errors.As(err, &e) || e.Code != errs.CodeOperationUncertain ||
				!strings.Contains(e.Message, "re-verification pending") {
				t.Fatalf("§5.11 restore: %v", err)
			}
		}
		waitHealthy(t, baseURL, 5*time.Minute)
		verified, err := fx.svc.VerifyInstance(ctx, "app-1")
		if err != nil {
			t.Fatalf("§5.11 post-restore verification: %v", err)
		}
		if verified.BackendInstanceID != st.BackendInstanceID {
			t.Fatalf("§5.11 instance identity changed across restore: %s vs %s",
				verified.BackendInstanceID, st.BackendInstanceID)
		}
		if _, err := ctl.ListLibraries(ctx); err != nil {
			t.Fatalf("§5.11 management key invalid after restore: %v", err)
		}
		if u, err := ctl.GetUser(ctx, m2.BackendUserID); err != nil || u.Name == "" {
			t.Fatalf("§5.11 user mapping not restored: %v", err)
		}
	})
}

// gatewayGet 经网关取一个资源(固定会话事实;生产中该事实由 api 门解析)。
func gatewayGet(t *testing.T, fx *verticalFixture, path string) string {
	t.Helper()
	rec := httptest.NewRecorder()
	req := httptest.NewRequest(http.MethodGet, path, nil)
	if err := fx.svc.Gateway().ServeResource(context.Background(), rec, req, "naslo-sess-1", "principal-1"); err != nil {
		t.Fatalf("gateway %s: %v", path, err)
	}
	if rec.Code != http.StatusOK {
		t.Fatalf("gateway %s = %d (%s)", path, rec.Code, rec.Body.String())
	}
	return rec.Body.String()
}

func ticketedLine(t *testing.T, playlist, what string) string {
	t.Helper()
	for _, line := range strings.Split(playlist, "\n") {
		line = strings.TrimSpace(line)
		if line != "" && !strings.HasPrefix(line, "#") {
			return strings.TrimPrefix(line, "/api/media/resources/")
		}
	}
	t.Fatalf("%s has no resource line:\n%s", what, playlist)
	return ""
}

func waitHealthy(t *testing.T, baseURL string, deadline time.Duration) {
	t.Helper()
	client := &http.Client{Timeout: 3 * time.Second}
	end := time.Now().Add(deadline)
	var last string
	for {
		err := curated.CheckHealth(context.Background(), client, baseURL)
		if err == nil {
			return
		}
		last = err.Error()
		if time.Now().After(end) {
			t.Fatalf("instance never answered healthy within %s: %s", deadline, last)
		}
		time.Sleep(3 * time.Second)
	}
}

func waitScanIdle(t *testing.T, ctl endpoint, deadline time.Duration) {
	t.Helper()
	end := time.Now().Add(deadline)
	for {
		st, err := ctl.ScanStatus(context.Background())
		if err == nil && !st.Running {
			return
		}
		if time.Now().After(end) {
			t.Fatalf("scan never settled within %s (state %+v err %v)", deadline, st, err)
		}
		time.Sleep(5 * time.Second)
	}
}

func boolPtr(b bool) *bool { return &b }

// TestJellyfinProvisioningRecoveryRealDocker — naslo-ykch 供给收敛真容器腿。
// 钉死三件 12.1.0 事实(2026-10-20 手工实钉在案,本腿持续守护):
//  1. 重名 POST /Users/New 确定性回 HTTP 400——修前楔死面:半途失败后
//     重试再建同名必撞此墙(对照 immich v3.2.4 "Email is not available");
//  2. 映射缺席(半途失败态:上游用户已在、本地映射未落)先按内部登录名
//     探测 → 收敛接管:轮换后端口令 → 重写映射 → §5.3 策略同步,不建
//     第二个同名用户;
//  3. 口令轮换真实生效:占用者原口令即死(AuthenticateByName 401),收
//     敛后 Quick Connect 供给会话照常建立(产品路径全通)。
func TestJellyfinProvisioningRecoveryRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	t.Parallel()

	ctx := context.Background()
	base := t.TempDir()
	dataDir := filepath.Join(base, "appdata")
	if err := os.MkdirAll(dataDir, 0o755); err != nil {
		t.Fatalf("mkdir %s: %v", dataDir, err)
	}
	baseURL, _ := startJellyfinContainer(t, bin, "prov", dataDir+":/config")
	waitHealthy(t, baseURL, 5*time.Minute)
	fx := newVerticalFixture(t, baseURL)

	if _, err := fx.svc.InitializeInstance(ctx, "app-1", ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	ctl := fx.mustControl()

	const principal, display = "principal-prov", "Alice"
	name := backendUserName(display, principal)

	// 事实 1:重名建号 = 确定性 400(不猜上游行为,逐字断言观测)。
	firstPw, err := RandomSecret()
	if err != nil {
		t.Fatal(err)
	}
	orphanID, err := ctl.CreateUser(ctx, name, firstPw)
	if err != nil {
		t.Fatalf("first create: %v", err)
	}
	secondPw, err := RandomSecret()
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ctl.CreateUser(ctx, name, secondPw); !strings.Contains(fmt.Sprint(err), "400") {
		t.Fatalf("duplicate-name create = %v, want the pinned HTTP 400 refusal (wedge, not a second user)", err)
	}

	// 事实 2:半途失败态(上游孤儿在、映射未落)重入 → 探测接管收敛。
	m, err := fx.svc.EnsureUser(ctx, "unused", principal, display)
	if err != nil {
		t.Fatalf("recovery provisioning: %v", err)
	}
	if m.BackendUserID != orphanID || m.BackendName != name {
		t.Fatalf("converged mapping = %+v, want the adopted orphan %s/%s", m, orphanID, name)
	}
	raw, err := ctl.callBody(ctx, http.MethodGet, "/Users")
	if err != nil {
		t.Fatalf("list users: %v", err)
	}
	var list []jellyfinUser
	if err := json.Unmarshal(raw, &list); err != nil {
		t.Fatalf("decode user list: %v", err)
	}
	sameName := 0
	for _, u := range list {
		if u.Name == name {
			sameName++
		}
	}
	if sameName != 1 {
		t.Fatalf("upstream holds %d users named %q, want exactly 1 (adopt, not create)", sameName, name)
	}
	// §5.3 策略在真例上收敛(缺省 EnableAllFolders=true 必须被压掉)。
	observed, err := ctl.GetUser(ctx, orphanID)
	if err != nil {
		t.Fatalf("read back adopted user: %v", err)
	}
	var policy map[string]any
	if err := json.Unmarshal(observed.Policy, &policy); err != nil {
		t.Fatalf("decode adopted policy: %v", err)
	}
	if policy["IsAdministrator"] != false || policy["EnableAllFolders"] != false ||
		policy["EnableContentDownloading"] != false || policy["EnablePublicSharing"] != false {
		t.Fatalf("§5.3 policy not converged on the adopted user: %v", policy)
	}

	// 事实 3:占用者原口令已死(轮换生效的上游观测)。
	anon := userSession(baseURL, newHTTPClient(), clientIdentity{
		Client: "Naslo", Device: "nasd", DeviceID: "naslo-prov-observe", Version: "0.1.0"}, "")
	if _, err := anon.AuthenticateByName(ctx, name, firstPw); !isCode(err, errs.CodeDependencyBlocked) {
		t.Fatalf("orphan's original password survived the adoption rotation: %v", err)
	}
	// 收敛后的产品路径全通:Quick Connect 供给会话照常建立。
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-prov", principal, display); err != nil {
		t.Fatalf("establish after adoption: %v", err)
	}
}
