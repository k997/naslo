package apps

// immich_matrix_test.go — §10.2 API 契约测试矩阵的 Immich 真 docker 执行
// 腿(naslo-6xx.8;README §10.2 表逐项可追溯,矩阵全表映射见
// internal/integrations/jellyfin/matrix_test.go 头注)。门控与
// immich_vertical_test 同姿势:docker 二进制 + daemon + 本地已缓存策展
// 镜像 + 宿主 ffmpeg(视频腿),缺任一 t.Skip 登记。
//
// 本文件承担的矩阵项:
//	#1  版本/实例识别:ServerVersion + JudgeContract(fail-closed 判定器
//	    在真版本上通过;健康成功本身不是证据)
//	#6  双用户隔离:B 看不到 A 的 asset(搜索空 + 详情拒)
//	#8  列表与详情:search/metadata(DB 直查)+ /assets/{id}
//	#9  thumbnail:抽帧/缩略图后台动作轮询至字节应答
//	#11 上传(§6.7):multipart 201,读回 id
//	#12 播放(视频):/assets/{id}/video/playback 字节面
//	#13 Range/206:original 的 Range 请求 → 206 + Content-Range
//	#15 用户禁用后的入口隔离(后端腿,§6.5 逐字):Immich 无非删除的
//	    用户停用态——隔离 = 全设备 session 撤销(DELETE /api/sessions)
//	    → 旧 token 401;用户删除被禁止(不入本腿)
//	#19 drift 检测:compose 声明外部修改 → ObserveCompose Changed →
//	    AcknowledgeCompose 收口(§4.4 的呈现事实;apps 域既有动词在
//	    Immich 官方应用上的真机实证)
//	#16 backup(§6.14):管理键入队 backup-database 作业(204=已入队)→
//	    轮询 ListDatabaseBackups 至备份文件在场(写后必观察)→ 下载字节面
//	#17 restore(§6.14):真破坏腿——备份字节在手后整栈 down,只清
//	    database 集群目录(library 原始数据/缩略图不动,§6.14:数据库备
//	    份不含原始文件),只起 database 重放 SQL,整栈回来后按 §6.14 恢
//	    复后清单重验(server config/版本、管理键、admin 与普通用户
//	    mapping、备份前 session、timeline/搜索、thumbnail、original
//	    Range/206、albums、恢复后 upload、people/memories/map 应答)。
//	    上游重放是 psql 原语(Naslo 恢复点编排面归恢复域票,不在本腿)。
// 其余项(#2/3/4/5/7/14/18)落点见 jellyfin matrix_test 头注。#16/17
// 在本文件(naslo-1tw,2026-10-07):矩阵腿打上游原语(backup.go 客户
// 端),Naslo 侧恢复点编排仍未立项,VM 场景腿归 tests/vm 轮。
//
// naslo-01lp 拆分治理(2026-10-22):原单函数 17 腿任一腿 t.Fatalf 即中
// 止整个函数、后续腿该轮全部未验证;现拆 t.Run 子测试,装置(门控/
// 安装/注册/起栈/Cleanup)仍共享构建一次,成本不变,故障定位粒度到腿。
// 腿序 = 声明序(subtest 不并行):#15 撤销 sessB、#19 改写 compose 基
// 线、#17 整栈重建是真实顺序副作用,不得重排。生产腿(版本判定/初始
// 化/双用户/上传/备份)红则其依赖腿本轮 UNVERIFIED,以显式归因快停
// ——不留 2-6 分钟的悬空轮询空转;非生产腿红不再中止后续腿。17 腿断
// 言逐字保留,不删不改。

import (
	"bytes"
	"compress/gzip"
	"context"
	"fmt"
	"image"
	"image/color"
	"image/png"
	"io"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/integrations/immich"
	"naslo/internal/providers/container"
)

func TestImmichContractMatrixRealDocker(t *testing.T) {
	// ===== 共享装置(构建一次):门控 + 安装 + 起栈 + 健康收敛 =====
	bin := needRealDocker(t)
	needFFmpegMatrix(t)
	for _, img := range []string{immich.Image, immich.MLImage, immich.DatabaseImage} {
		needCachedImage(t, img)
	}
	needCachedImage(t, strings.TrimPrefix(immich.RedisImage, "docker.io/"))
	needCachedImage(t, "alpine:3.20") // cleanup purge leg

	h := newHarness(t)
	base := filepath.Dir(h.dataRoot)
	purge := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, bin, "run", "--rm", "-v", base+":/purge",
			"alpine:3.20", "rm", "-rf", "/purge/data", "/purge/compose").CombinedOutput()
		if err != nil {
			t.Logf("cleanup purge: %v (%s)", err, out)
		}
	}
	t.Cleanup(purge)

	port1 := mustFreePort(t)
	app, err := h.svc.InstallImmich(context.Background(), ImmichInstallSpec{
		Name: "Immich", HostPort: port1, DBPassword: "Vt7Qm2wX9rKs4nZe",
	})
	if err != nil {
		t.Fatalf("install immich: %v", err)
	}
	reg := container.NewMapRegistry()
	if err := reg.Register(container.Spec{AppID: app.UID, ComposeFile: app.ComposePath}); err != nil {
		t.Fatalf("register compose spec: %v", err)
	}
	p, err := container.New(container.Config{Bin: bin, Registry: reg})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	h.installRuntime(providerRuntime{p: p})
	t.Cleanup(func() {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if _, err := h.svc.StopImmich(ctx, app.UID); err != nil {
			t.Logf("cleanup stop: %v", err)
		}
	})
	if _, err := h.svc.StartImmich(context.Background(), app.UID); err != nil {
		t.Fatalf("start immich: %v", err)
	}
	baseURL := fmt.Sprintf("http://127.0.0.1:%d", port1)
	client := &http.Client{Timeout: 10 * time.Second}
	pollImmichHealthy(t, client, baseURL, 12*time.Minute)

	// 腿间共享状态:生产腿写、消费腿读;腿序即依赖序(见头注)。
	var (
		admin     immich.Session
		userA     immich.ImmichUser // #6/#8 断言的 owner 事实
		userB     immich.ImmichUser
		sessA     immich.Session // #11/#8/#9/#12/#13/#16/#17 的会话面
		sessB     immich.Session // #6/#15 的会话面;#15 后即失效
		up        immich.UploadedAsset
		upV       immich.UploadedAsset
		vidLen    int // #11 mp4 字节数,#12 的对账事实
		album     immich.AlbumRecord
		key       string // #16 管理键,#17 备份重验沿用
		backups   []immich.DatabaseBackup
		backupRaw []byte // #16 下载面,#17 重放输入
	)

	// ===== 矩阵 #1:版本/实例识别 + fail-closed 判定器在真版本上 =====
	t.Run("matrix1-version-judge", func(t *testing.T) {
		v, err := immich.ServerVersion(context.Background(), client, baseURL)
		if err != nil {
			t.Fatalf("version probe (matrix #1): %v", err)
		}
		if err := immich.JudgeContract(v); err != nil {
			t.Fatalf("matrix #1: pinned upstream version %s refused by the judge: %v", v, err)
		}
		if v.String() != immich.ContractVersion {
			t.Fatalf("matrix #1: observed %s != pinned %s", v, immich.ContractVersion)
		}
		t.Logf("matrix #1 version verbatim: %s (contract %s)", v, immich.SupportedContract)
	})
	if t.Failed() {
		t.Fatalf("matrix #1 pinned-version leg failed: every later leg would probe an unpinned upstream; round aborted")
	}

	// §6.3 初始化(矩阵 #2/#3 的前置;全腿见 immich_vertical_test)。
	t.Run("matrix2-init-admin", func(t *testing.T) {
		if err := immich.AdminSignUp(context.Background(), client, baseURL, immich.AdminSignUpInput{
			Email: "naslo-system@users.invalid", Password: "Nq4Ld8Vw2rJs6mXe", Name: "Naslo System",
		}); err != nil {
			t.Fatalf("admin sign-up: %v", err)
		}
		var err error
		admin, err = immich.Login(context.Background(), client, baseURL,
			"naslo-system@users.invalid", "Nq4Ld8Vw2rJs6mXe")
		if err != nil {
			t.Fatalf("admin login: %v", err)
		}
	})
	if t.Failed() {
		t.Fatalf("admin init leg failed: user/session legs depend on the admin face; round aborted")
	}

	// ===== 矩阵 #4:普通用户 A + 独立 session =====
	t.Run("matrix4-userA-session", func(t *testing.T) {
		var err error
		userA, err = immich.CreateUser(context.Background(), client, baseURL, admin.AccessToken,
			immich.CreateUserInput{Email: "naslo-a@users.invalid", Password: "Uw5Rn8Kx3tYs7mQe",
				Name: "Matrix A", StorageLabel: "ma1"})
		if err != nil || userA.ID == "" {
			t.Fatalf("create user A: %+v err=%v", userA, err)
		}
		sessA, err = immich.Login(context.Background(), client, baseURL, "naslo-a@users.invalid", "Uw5Rn8Kx3tYs7mQe")
		if err != nil || sessA.UserID != userA.ID {
			t.Fatalf("login A: %+v err=%v", sessA, err)
		}
	})

	// ===== 矩阵 #5:普通用户 B + 独立 session =====
	t.Run("matrix5-userB-session", func(t *testing.T) {
		var err error
		userB, err = immich.CreateUser(context.Background(), client, baseURL, admin.AccessToken,
			immich.CreateUserInput{Email: "naslo-b@users.invalid", Password: "Xw5Rn8Kx3tYs7mQe",
				Name: "Matrix B", StorageLabel: "mb1"})
		if err != nil || userB.ID == "" || userB.ID == userA.ID {
			t.Fatalf("create user B: %+v err=%v (a=%s)", userB, err, userA.ID)
		}
		sessB, err = immich.Login(context.Background(), client, baseURL, "naslo-b@users.invalid", "Xw5Rn8Kx3tYs7mQe")
		if err != nil || sessB.UserID != userB.ID {
			t.Fatalf("login B: %+v err=%v", sessB, err)
		}
	})
	if t.Failed() {
		t.Fatalf("user session legs failed: upload/isolation legs depend on userA/userB sessions; round aborted")
	}

	// ===== 矩阵 #11:上传,腿一(png;真 PNG 字节)=====
	t.Run("matrix11-upload-png", func(t *testing.T) {
		now := time.Now()
		pngBytes := tinyPNG(t)
		var err error
		up, err = immich.UploadAsset(context.Background(), client, baseURL, sessA.AccessToken, immich.UploadAssetInput{
			AssetData: pngBytes, Filename: "matrix-dot.png", ContentType: "image/png",
			FileCreatedAt: now, FileModifiedAt: now,
		})
		if err != nil || up.ID == "" {
			t.Fatalf("matrix #11 upload png: %+v err=%v", up, err)
		}
		t.Logf("matrix #11 upload read-back: id=%s status=%s", up.ID, up.Status)
	})

	// ===== 矩阵 #11:上传,腿二(mp4;宿主 ffmpeg 真编码)=====
	t.Run("matrix11-upload-mp4", func(t *testing.T) {
		ffmpegBin, _ := exec.LookPath("ffmpeg")
		video := filepath.Join(t.TempDir(), "matrix-clip.mp4")
		if out, err := exec.Command(ffmpegBin, "-hide_banner", "-loglevel", "error",
			"-f", "lavfi", "-i", "testsrc=duration=2:size=160x120:rate=10",
			"-f", "lavfi", "-i", "sine=frequency=440:duration=2",
			"-c:v", "libx264", "-preset", "veryfast", "-pix_fmt", "yuv420p",
			"-c:a", "aac", "-b:a", "48k", "-shortest", "-movflags", "+faststart", video).CombinedOutput(); err != nil {
			t.Fatalf("ffmpeg generate: %v (%s)", err, out)
		}
		videoBytes, rerr := os.ReadFile(video)
		if rerr != nil {
			t.Fatal(rerr)
		}
		vidLen = len(videoBytes)
		var err error
		upV, err = immich.UploadAsset(context.Background(), client, baseURL, sessA.AccessToken, immich.UploadAssetInput{
			AssetData: videoBytes, Filename: "matrix-clip.mp4", ContentType: "video/mp4",
			FileCreatedAt: time.Now(), FileModifiedAt: time.Now(), DurationMillis: 2000,
		})
		if err != nil || upV.ID == "" {
			t.Fatalf("matrix #11 upload mp4: %+v err=%v", upV, err)
		}
	})
	if t.Failed() {
		t.Fatalf("upload legs failed: search/isolation/thumbnail/playback/range/backup/restore legs depend on the uploaded assets; round aborted")
	}

	// ===== 矩阵 #8:列表(search/metadata,DB 直查)=====
	t.Run("matrix8-search-readback", func(t *testing.T) {
		deadline := time.Now().Add(2 * time.Minute)
		var hits []immich.AssetBrief
		var err error
		dumped := false
		for {
			hits, err = immich.SearchAssetsByOriginalFileName(context.Background(), client, baseURL, sessA.AccessToken, "matrix-dot.png")
			if err == nil && len(hits) > 0 {
				break
			}
			if !dumped && time.Now().After(deadline.Add(-60*time.Second)) {
				// 取证(修前红纪律):详情面的 originalFileName 逐字观测
				// (GET /assets 不在本契约;详情就是文件名事实源)。
				dumped = true
				if d, derr := immich.AssetDetail(context.Background(), client, baseURL, sessA.AccessToken, up.ID); derr == nil {
					t.Logf("matrix #8 forensic detail: %+v", d)
				} else {
					t.Logf("matrix #8 forensic detail err: %v", derr)
				}
			}
			if time.Now().After(deadline) {
				t.Fatalf("matrix #8: uploaded asset never searchable (hits=%+v err=%v)", hits, err)
			}
			time.Sleep(3 * time.Second)
		}
		if len(hits) != 1 || hits[0].ID != up.ID || hits[0].OwnerID != userA.ID {
			t.Fatalf("matrix #8 search read-back = %+v (want %s@%s)", hits, up.ID, userA.ID)
		}
	})

	// ===== 矩阵 #8:详情(/assets/{id})=====
	t.Run("matrix8-detail", func(t *testing.T) {
		detail, err := immich.AssetDetail(context.Background(), client, baseURL, sessA.AccessToken, up.ID)
		if err != nil || detail.ID != up.ID || detail.OriginalFileName != "matrix-dot.png" {
			t.Fatalf("matrix #8 detail = %+v err=%v", detail, err)
		}
		t.Logf("matrix #8 detail verbatim: %+v", detail)
	})

	// ===== 矩阵 #6:双用户隔离,腿一(搜索空)=====
	t.Run("matrix6-isolation-search", func(t *testing.T) {
		bHits, err := immich.SearchAssetsByOriginalFileName(context.Background(), client, baseURL, sessB.AccessToken, "matrix-dot.png")
		if err != nil {
			t.Fatalf("matrix #6 B search: %v", err)
		}
		for _, hb := range bHits {
			if hb.ID == up.ID || hb.OwnerID == userA.ID {
				t.Fatalf("matrix #6: B sees A's private asset: %+v", bHits)
			}
		}
	})

	// ===== 矩阵 #6:双用户隔离,腿二(详情拒)=====
	t.Run("matrix6-isolation-detail", func(t *testing.T) {
		bCode, bBody := httpGetWithBearer(t, client, baseURL, "/api/assets/"+up.ID, sessB.AccessToken)
		// 隔离成立的词形是「带内拒绝」——Immich 3.2.4 实测对越权资产详情
		// 读答 400 + "Not found or no asset.read access"(2026-11-02 实机
		// 钉死;401/403/404 同为合法带内拒绝族)。5xx 是后端故障冒充隔离,
		// naslo-4eski 起不再计为通过(lesson 9:按实测词形钉,不猜)。
		switch {
		case bCode == http.StatusUnauthorized || bCode == http.StatusForbidden || bCode == http.StatusNotFound:
			t.Logf("matrix #6 B's read of A's asset verbatim: HTTP %d %s", bCode, clipVerbatim(bBody))
		case bCode == http.StatusBadRequest && strings.Contains(string(bBody), "no asset.read access"):
			t.Logf("matrix #6 B's read of A's asset verbatim (3.2.4 in-band refusal): HTTP %d %s", bCode, clipVerbatim(bBody))
		case bCode == http.StatusOK:
			t.Fatalf("matrix #6: B reads A's asset detail: %d %s", bCode, clipVerbatim(bBody))
		default:
			t.Fatalf("matrix #6: the isolation verdict must be an in-band refusal, got HTTP %d %s — a 5xx is a backend failure masquerading as isolation", bCode, clipVerbatim(bBody))
		}
	})

	// ===== 矩阵 #9:thumbnail(后台生成,轮询至字节)=====
	t.Run("matrix9-thumbnail", func(t *testing.T) {
		thumbDeadline := time.Now().Add(5 * time.Minute)
		var thumbCode, thumbLen int
		for {
			c, _, body, terr := immich.AssetFile(context.Background(), client, baseURL, sessA.AccessToken,
				"/api/assets/"+up.ID+"/thumbnail?size=thumbnail", nil)
			thumbCode = c
			// 契约是「真缩略图字节面可达」:1 字节或 HTML 错误页不算
			// (naslo-4eski)——内容类别必须落在图像/视频容器魔形内。
			if terr == nil && c == http.StatusOK && looksLikeMediaContainer(body) {
				thumbLen = len(body)
				break
			}
			if time.Now().After(thumbDeadline) {
				t.Fatalf("matrix #9: thumbnail never became a real image byte face (last HTTP %d err=%v body-prefix=%x)", thumbCode, terr, bodyPrefix(body))
			}
			time.Sleep(5 * time.Second)
		}
		t.Logf("matrix #9 thumbnail: HTTP %d, %d bytes", thumbCode, thumbLen)
	})

	// ===== 矩阵 #12:视频播放(video/playback 字节面)=====
	t.Run("matrix12-video-playback", func(t *testing.T) {
		playDeadline := time.Now().Add(5 * time.Minute)
		var playCode, playLen int
		for {
			c, _, body, perr := immich.AssetFile(context.Background(), client, baseURL, sessA.AccessToken,
				"/api/assets/"+upV.ID+"/video/playback", nil)
			playCode = c
			if perr == nil && c == http.StatusOK && looksLikeMediaContainer(body) {
				playLen = len(body)
				break
			}
			if time.Now().After(playDeadline) {
				t.Fatalf("matrix #12: video playback never became a real video byte face (last HTTP %d err=%v body-prefix=%x)", playCode, perr, bodyPrefix(body))
			}
			time.Sleep(5 * time.Second)
		}
		t.Logf("matrix #12 video playback: HTTP %d, %d bytes (uploaded %d)", playCode, playLen, vidLen)
	})

	// ===== 矩阵 #13:Range/206(原图)=====
	t.Run("matrix13-range-206", func(t *testing.T) {
		code, hdr, body, err := immich.AssetFile(context.Background(), client, baseURL, sessA.AccessToken,
			"/api/assets/"+up.ID+"/original", http.Header{"Range": []string{"bytes=0-9"}})
		if err != nil {
			t.Fatalf("matrix #13 range request: %v", err)
		}
		if code != http.StatusPartialContent || len(body) != 10 || hdr.Get("Content-Range") == "" {
			t.Fatalf("matrix #13: range = HTTP %d, %d bytes, Content-Range %q (want 206/10/bytes)", code, len(body), hdr.Get("Content-Range"))
		}
		t.Logf("matrix #13 verbatim: HTTP %d, Content-Range %q", code, hdr.Get("Content-Range"))
	})

	// ===== 矩阵 #15(后端腿,§6.5 逐字):全设备 session 撤销 =====
	// 顺序副作用:sessB 自此失效,后续腿不得再使用它。
	t.Run("matrix15-session-revocation", func(t *testing.T) {
		if err := immich.RevokeAllSessions(context.Background(), client, baseURL, sessB.AccessToken); err != nil {
			t.Fatalf("matrix #15 revoke all sessions: %v", err)
		}
		meCode, meBody := httpGetWithBearer(t, client, baseURL, "/api/users/me", sessB.AccessToken)
		if meCode != http.StatusUnauthorized {
			t.Fatalf("matrix #15: session survives all-device revocation: %d %s", meCode, clipVerbatim(meBody))
		}
		t.Logf("matrix #15 revoked token verbatim: HTTP %d %s", meCode, clipVerbatim(meBody))
	})

	// ===== 矩阵 #19:compose drift(外部修改 → 呈现 → 收口)=====
	t.Run("matrix19-compose-drift", func(t *testing.T) {
		d1, err := h.svc.ObserveCompose(context.Background(), app.UID)
		if err != nil || d1.State != DriftClean {
			t.Fatalf("matrix #19 precondition: drift = %+v err=%v", d1, err)
		}
		f, ferr := os.OpenFile(app.ComposePath, os.O_APPEND|os.O_WRONLY, 0o644)
		if ferr != nil {
			t.Fatal(ferr)
		}
		if _, werr := f.WriteString("\n# external touch (matrix #19)\n"); werr != nil {
			_ = f.Close()
			t.Fatal(werr)
		}
		_ = f.Close()
		d2, err := h.svc.ObserveCompose(context.Background(), app.UID)
		if err != nil || d2.State != DriftChanged {
			t.Fatalf("matrix #19: external edit not observed as Changed: %+v err=%v", d2, err)
		}
		if _, err := h.svc.AcknowledgeCompose(context.Background(), app.UID, app.EntityVersion, false); err != nil {
			t.Fatalf("matrix #19 acknowledge: %v", err)
		}
		d3, err := h.svc.ObserveCompose(context.Background(), app.UID)
		if err != nil || d3.State != DriftClean {
			t.Fatalf("matrix #19: acknowledged baseline not Clean: %+v err=%v", d3, err)
		}
	})

	// 卸载腿在 immich_vertical_test;#16/#17 走真破坏腿,排在最后,
	// 栈仍由 Cleanup 停止。

	// ===== 矩阵 #16:数据库备份(§6.14 原语;管理面 x-api-key)=====
	// 恢复重验的比对事实先于备份在场(§6.14 albums 腿的锚):建一个
	// 相册,恢复后以同 id+名字读回。
	t.Run("matrix16-database-backup", func(t *testing.T) {
		var err error
		album, err = immich.CreateAlbum(context.Background(), client, baseURL, sessA.AccessToken,
			"matrix-album", "pre-backup anchor")
		if err != nil || album.ID == "" {
			t.Fatalf("matrix #17 precondition album: %+v err=%v", album, err)
		}
		key, err = immich.CreateAPIKey(context.Background(), client, baseURL,
			admin.AccessToken, "naslo-matrix-backup", immich.ManagementPermissions)
		if err != nil || key == "" {
			t.Fatalf("matrix #16 precondition api key: secret=%q err=%v", key, err)
		}
		// 204 = 已入队,完成与否以下一轮列表为准(写后必观察,原则 1)。
		if err := immich.CreateDatabaseBackup(context.Background(), client, baseURL, key); err != nil {
			t.Fatalf("matrix #16 backup job enqueue: %v", err)
		}
		backupDeadline := time.Now().Add(3 * time.Minute)
		for {
			backups, err = immich.ListDatabaseBackups(context.Background(), client, baseURL, key)
			if err == nil && len(backups) > 0 && backups[0].Filesize > 0 {
				break
			}
			if time.Now().After(backupDeadline) {
				t.Fatalf("matrix #16: database backup never appeared (list=%+v err=%v)", backups, err)
			}
			time.Sleep(3 * time.Second)
		}
		t.Logf("matrix #16 backup list verbatim: %+v", backups)
		backupRaw = downloadBackup(t, client, baseURL, key, backups[0].Filename)
		if len(backupRaw) == 0 {
			t.Fatalf("matrix #16: downloaded backup %q is empty", backups[0].Filename)
		}
		t.Logf("matrix #16 VERDICT backup: filename=%s filesize=%d downloaded=%d bytes head=%x",
			backups[0].Filename, backups[0].Filesize, len(backupRaw), backupRaw[:min(8, len(backupRaw))])
	})
	if t.Failed() {
		t.Fatalf("matrix #16 backup leg failed: the restore leg needs backup bytes/key/album anchors; round aborted")
	}

	// ===== 矩阵 #17:恢复(§6.14 真破坏腿 + 恢复后重验)=====
	t.Run("matrix17-restore-battery", func(t *testing.T) {
		// (1) 整栈 down(库仍在写入的集群目录不是恢复基线,§6.14 逐字)。
		if _, err := h.svc.StopImmich(context.Background(), app.UID); err != nil {
			t.Fatalf("matrix #17 stop: %v", err)
		}
		// (2) 只清 database 集群目录(library/缩略图/上传面不动——§6.14:数
		// 据库备份不含照片/视频原始文件,恢复点的其余组成在本栈 bind 面上)。
		if _, err := os.Stat(filepath.Join(app.DataDir, "database")); err != nil {
			t.Fatalf("matrix #17 precondition: database dir absent: %v", err)
		}
		wipeCtx, wipeCancel := context.WithTimeout(context.Background(), 120*time.Second)
		out, werr := exec.CommandContext(wipeCtx, bin, "run", "--rm", "-v", base+":/purge",
			"alpine:3.20", "rm", "-rf", fmt.Sprintf("/purge/data/%s/database", app.UID)).CombinedOutput()
		wipeCancel()
		if werr != nil {
			t.Fatalf("matrix #17 cluster wipe: %v (%s)", werr, out)
		}
		// (3) 只起 database(psql 重放需要一个空集群;up argv 与 provider 钉
		// 的 UpArgs 同形,只是收敛到单服务)。
		upCtx, upCancel := context.WithTimeout(context.Background(), 3*time.Minute)
		dbOut, dbErr := composeCmd(upCtx, bin, app.ComposePath, container.ProjectName(app.UID), nil,
			"up", "-d", "--pull", "missing", immich.ServiceDatabase)
		upCancel()
		if dbErr != nil {
			t.Fatalf("matrix #17 database-only up: %v (%s)", dbErr, dbOut)
		}
		readyCtx, readyCancel := context.WithTimeout(context.Background(), 2*time.Minute)
		for pgReady := error(fmt.Errorf("not probed")); ; {
			pgCtx, pgCancel := context.WithTimeout(readyCtx, 10*time.Second)
			_, pgReady = composeCmd(pgCtx, bin, app.ComposePath, container.ProjectName(app.UID), nil,
				"exec", "-T", immich.ServiceDatabase, "pg_isready", "-U", immich.DatabaseUser)
			pgCancel()
			if pgReady == nil {
				break
			}
			if readyCtx.Err() != nil {
				readyCancel()
				t.Fatalf("matrix #17: postgres never became ready after wipe: %v", pgReady)
			}
			time.Sleep(2 * time.Second)
		}
		readyCancel()
		// (4) 备份字节 → SQL(观察驱动:gzip 魔数即解;dump 形态逐字存证,
		// 不凭文档猜)。
		sqlBytes := backupRaw
		if bytes.HasPrefix(backupRaw, []byte{0x1f, 0x8b}) {
			gz, gerr := gzip.NewReader(bytes.NewReader(backupRaw))
			if gerr != nil {
				t.Fatalf("matrix #17 gzip open: %v", gerr)
			}
			sqlBytes, gerr = io.ReadAll(io.LimitReader(gz, 1<<30))
			if gerr != nil {
				t.Fatalf("matrix #17 gzip read: %v", gerr)
			}
		}
		t.Logf("matrix #17 dump head verbatim: %s", clipVerbatim(string(sqlBytes[:min(len(sqlBytes), 512)])))
		// dumpall 形态自带 CREATE DATABASE(先摘掉 initdb 刚建的同名空库再
		// 重放);单库形态重放直连既有 immich 库。两条分支都是真重放,择路
		// 依据逐字在日志。
		replayArgs := []string{"exec", "-T", immich.ServiceDatabase, "psql", "-U", immich.DatabaseUser}
		if strings.Contains(string(sqlBytes), "CREATE DATABASE") {
			dropCtx, dropCancel := context.WithTimeout(context.Background(), time.Minute)
			dropOut, dropErr := composeCmd(dropCtx, bin, app.ComposePath, container.ProjectName(app.UID), nil,
				"exec", "-T", immich.ServiceDatabase, "psql", "-U", immich.DatabaseUser,
				"-c", fmt.Sprintf(`DROP DATABASE IF EXISTS "%s" WITH (FORCE);`, immich.DatabaseName))
			dropCancel()
			if dropErr != nil {
				t.Fatalf("matrix #17 pre-drop: %v (%s)", dropErr, dropOut)
			}
			t.Logf("matrix #17 dumpall form observed (CREATE DATABASE in dump); pre-dropped %q", immich.DatabaseName)
		} else {
			replayArgs = append(replayArgs, "-d", immich.DatabaseName)
			t.Logf("matrix #17 single-db form observed (no CREATE DATABASE in dump); replaying into %q", immich.DatabaseName)
		}
		repCtx, repCancel := context.WithTimeout(context.Background(), 5*time.Minute)
		repOut, repErr := composeCmd(repCtx, bin, app.ComposePath, container.ProjectName(app.UID), sqlBytes, replayArgs...)
		repCancel()
		if repErr != nil {
			t.Fatalf("matrix #17 replay: %v\n--- psql output (verbatim) ---\n%s", repErr, repOut)
		}
		t.Logf("matrix #17 replay output verbatim (clipped): %s", clipVerbatim(string(repOut)))
		// (5) 整栈回来,收敛健康。
		if _, err := h.svc.StartImmich(context.Background(), app.UID); err != nil {
			t.Fatalf("matrix #17 restart: %v", err)
		}
		pollImmichHealthy(t, client, baseURL, 10*time.Minute)

		// (6) §6.14 恢复后重验清单(本栈可实现的全集;External Library 无
		// 声明,people/memories 在本实例诚实缺席 = 空表应答)。
		// server config/版本。
		v2, err := immich.ServerVersion(context.Background(), client, baseURL)
		if err != nil || v2.String() != immich.ContractVersion {
			t.Fatalf("matrix #17 post-restore version = %s err=%v, want %s", v2, err, immich.ContractVersion)
		}
		// 管理键(备份前签发的 scoped key 随库回来)。
		aboutCode, aboutBody := httpGetWithHeader(t, client, baseURL, "/api/server/about", immich.APIKeyHeaderName, key)
		if aboutCode != http.StatusOK {
			t.Fatalf("matrix #17: management key refused after restore: %d %s", aboutCode, clipVerbatim(aboutBody))
		}
		// admin 与普通用户 mapping。
		if _, err := immich.Login(context.Background(), client, baseURL,
			"naslo-system@users.invalid", "Nq4Ld8Vw2rJs6mXe"); err != nil {
			t.Fatalf("matrix #17: admin mapping lost across restore: %v", err)
		}
		if _, err := immich.Login(context.Background(), client, baseURL,
			"naslo-a@users.invalid", "Uw5Rn8Kx3tYs7mQe"); err != nil {
			t.Fatalf("matrix #17: user A mapping lost across restore: %v", err)
		}
		if _, err := immich.Login(context.Background(), client, baseURL,
			"naslo-b@users.invalid", "Xw5Rn8Kx3tYs7mQe"); err != nil {
			t.Fatalf("matrix #17: user B mapping lost across restore: %v", err)
		}
		// 备份前发放的 session(库内行)随恢复回来。
		meCode, meBody := httpGetWithBearer(t, client, baseURL, "/api/users/me", sessA.AccessToken)
		if meCode != http.StatusOK {
			t.Fatalf("matrix #17: pre-backup session refused after restore: %d %s", meCode, clipVerbatim(meBody))
		}
		// timeline/搜索:备份前的资产以同 id、同 owner 读回。
		srchStart := time.Now()
		srchDeadline := time.Now().Add(3 * time.Minute)
		var hits2 []immich.AssetBrief
		for {
			hits2, err = immich.SearchAssetsByOriginalFileName(context.Background(), client, baseURL, sessA.AccessToken, "matrix-dot.png")
			if err == nil && len(hits2) > 0 {
				t.Logf("matrix #17 pre-backup asset searchable after %s", time.Since(srchStart).Round(time.Second))
				break
			}
			if time.Now().After(srchDeadline) {
				t.Fatalf("matrix #17: pre-backup asset never searchable after restore (hits=%+v err=%v)", hits2, err)
			}
			time.Sleep(3 * time.Second)
		}
		if len(hits2) != 1 || hits2[0].ID != up.ID || hits2[0].OwnerID != userA.ID {
			t.Fatalf("matrix #17 post-restore search = %+v (want %s@%s)", hits2, up.ID, userA.ID)
		}
		// thumbnail(library 面文件,未被恢复触碰)。
		thumbDeadline2 := time.Now().Add(3 * time.Minute)
		for {
			c, _, body, terr := immich.AssetFile(context.Background(), client, baseURL, sessA.AccessToken,
				"/api/assets/"+up.ID+"/thumbnail?size=thumbnail", nil)
			if terr == nil && c == http.StatusOK && len(body) > 0 {
				t.Logf("matrix #17 post-restore thumbnail: HTTP %d, %d bytes", c, len(body))
				break
			}
			if time.Now().After(thumbDeadline2) {
				t.Fatalf("matrix #17: thumbnail unavailable after restore (last HTTP %d err=%v)", c, terr)
			}
			time.Sleep(3 * time.Second)
		}
		// original 的 Range/206(原始字节面,§6.14 video Range 同机制)。
		code2, hdr2, body2, rerr := immich.AssetFile(context.Background(), client, baseURL, sessA.AccessToken,
			"/api/assets/"+up.ID+"/original", http.Header{"Range": []string{"bytes=0-9"}})
		if rerr != nil || code2 != http.StatusPartialContent || len(body2) != 10 || hdr2.Get("Content-Range") == "" {
			t.Fatalf("matrix #17 post-restore range: HTTP %d, %d bytes, hdr %q err=%v", code2, len(body2), hdr2.Get("Content-Range"), rerr)
		}
		// albums:备份前锚相册以同 id+名字读回。
		al2, err := immich.Album(context.Background(), client, baseURL, sessA.AccessToken, album.ID)
		if err != nil || al2.ID != album.ID || al2.Name != "matrix-album" {
			t.Fatalf("matrix #17 post-restore album = %+v err=%v (want %s)", al2, err, album.ID)
		}
		// people/memories/map 三面应答(本实例诚实缺席 = 空表)。
		if _, err := immich.People(context.Background(), client, baseURL, sessA.AccessToken); err != nil {
			t.Fatalf("matrix #17 people face: %v", err)
		}
		if _, err := immich.Memories(context.Background(), client, baseURL, sessA.AccessToken); err != nil {
			t.Fatalf("matrix #17 memories face: %v", err)
		}
		if _, err := immich.MapMarkers(context.Background(), client, baseURL, sessA.AccessToken); err != nil {
			t.Fatalf("matrix #17 map face: %v", err)
		}
		// upload:恢复后的写路径(上传 → 搜索读回)。字节必须逐次不同:上游
		// 按 checksum 去重(tinyPNG 的固定字节 = 与 matrix-dot.png 同 SHA-1,
		// 上游以 status="duplicate" 复用旧资产行,新行与作业都不发生——
		// run2 取证实钉:队列全零 + 搜索永空),恢复后写路径的证明要求一次
		// 真新资产,所以挑一个时间驱动的像素值。
		now2 := time.Now()
		up2Bytes := uniquePNG(t)
		up2, err := immich.UploadAsset(context.Background(), client, baseURL, sessA.AccessToken, immich.UploadAssetInput{
			AssetData: up2Bytes, Filename: "restore-dot.png", ContentType: "image/png",
			FileCreatedAt: now2, FileModifiedAt: now2,
		})
		if err != nil || up2.ID == "" {
			t.Fatalf("matrix #17 post-restore upload: %+v err=%v", up2, err)
		}
		// 写后必观察:去重判定词如实读回,恢复后的新写必须是 created——
		// duplicate 意味着校验和撞上旧库资产,该腿的事实就不成立。
		if up2.Status != "created" {
			t.Fatalf("matrix #17 post-restore upload verdict = %q (want created; duplicate means the bytes collided with a pre-restore asset)", up2.Status)
		}
		// 取证(无证据不归因):搜索迟迟不见时,作业队列状态、资产/EXIF 行、
		// server 日志尾逐字存档——机制判定以证据为准,不猜。
		forensic17 := func(stage string) {
			jobsCode, jobsBody := httpGetWithHeader(t, client, baseURL, "/api/jobs", immich.APIKeyHeaderName, key)
			t.Logf("matrix #17 forensic %s: /api/jobs HTTP %d %s", stage, jobsCode, clipVerbatim(jobsBody))
			fCtx, fCancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer fCancel()
			if qOut, qErr := composeCmd(fCtx, bin, app.ComposePath, container.ProjectName(app.UID), nil,
				"exec", "-T", immich.ServiceDatabase, "psql", "-U", immich.DatabaseUser, "-tAc",
				`SELECT a.id::text || ' status=' || a.status::text || ' exif=' || (e."assetId" IS NOT NULL)::text
				   FROM "asset" a LEFT JOIN "exif" e ON e."assetId" = a.id
				  WHERE a."originalFileName" = 'restore-dot.png';`); qErr == nil {
				t.Logf("matrix #17 forensic %s: asset row = %s", stage, clipVerbatim(string(qOut)))
			} else {
				t.Logf("matrix #17 forensic %s: asset row probe err: %v", stage, qErr)
			}
			if lOut, lErr := composeCmd(fCtx, bin, app.ComposePath, container.ProjectName(app.UID), nil,
				"logs", "--tail", "120", immich.ServiceServer); lErr == nil {
				t.Logf("matrix #17 forensic %s: server log tail:\n%s", stage, lOut)
			}
		}
		up2Start := time.Now()
		up2Deadline := time.Now().Add(6 * time.Minute)
		var up2Hits []immich.AssetBrief
		dumped17 := false
		for {
			up2Hits, err = immich.SearchAssetsByOriginalFileName(context.Background(), client, baseURL, sessA.AccessToken, "restore-dot.png")
			if err == nil && len(up2Hits) > 0 {
				t.Logf("matrix #17 post-restore upload searchable after %s", time.Since(up2Start).Round(time.Second))
				break
			}
			if !dumped17 && time.Now().After(up2Start.Add(3*time.Minute)) {
				dumped17 = true
				forensic17("3min-no-hit")
			}
			if time.Now().After(up2Deadline) {
				forensic17("deadline")
				t.Fatalf("matrix #17: post-restore upload never searchable in %s (hits=%+v err=%v)",
					time.Since(up2Start).Round(time.Second), up2Hits, err)
			}
			time.Sleep(3 * time.Second)
		}
		if len(up2Hits) != 1 || up2Hits[0].ID != up2.ID {
			t.Fatalf("matrix #17 post-restore upload read-back = %+v (want %s)", up2Hits, up2.ID)
		}
		t.Logf("matrix #17 VERDICT restore: db %d bytes replayed, stack healthy, §6.14 battery green (config/key/mapping/session/timeline/thumbnail/range/album/people/memories/map/upload)", len(backupRaw))
	})
}

// downloadBackup 取一个数据库备份文件的字节面(x-api-key 管理面;非 200
// 即死,字节保真不经 string)。
func downloadBackup(t *testing.T, client *http.Client, baseURL, key, filename string) []byte {
	t.Helper()
	req, err := http.NewRequest(http.MethodGet, strings.TrimRight(baseURL, "/")+immich.DownloadDatabaseBackupPath(filename), nil)
	if err != nil {
		t.Fatalf("build backup download: %v", err)
	}
	req.Header.Set(immich.APIKeyHeaderName, key)
	resp, err := client.Do(req)
	if err != nil {
		t.Fatalf("backup download: %v", err)
	}
	defer resp.Body.Close()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<30))
	if err != nil {
		t.Fatalf("backup download read: %v", err)
	}
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("backup download = HTTP %d (%d bytes) for %q", resp.StatusCode, len(raw), filename)
	}
	return raw
}

// composeCmd 以与 provider 钉死的 composeGlobalArgs 同形前缀驱动一次
// compose 子命令(测试侧直驱引擎,与清理腿的 docker run 同姿势);
// stdin 非空则喂入(psql 重放面)。
func composeCmd(ctx context.Context, bin, composeFile, project string, stdin []byte, args ...string) ([]byte, error) {
	cmd := exec.CommandContext(ctx, bin,
		append([]string{"compose", "-f", composeFile, "-p", project}, args...)...)
	if len(stdin) > 0 {
		cmd.Stdin = bytes.NewReader(stdin)
	}
	return cmd.CombinedOutput()
}

func needFFmpegMatrix(t *testing.T) {
	t.Helper()
	if _, err := exec.LookPath("ffmpeg"); err != nil {
		t.Skipf("host ffmpeg not found (video matrix leg skip): %v", err)
	}
}

// tinyPNG 生成一个真实 PNG 字节面(4x4 红;上传与 Range 的素材)。字节
// 是确定的:同函数两次调用同 SHA-1——恢复腿的"真新资产"必须用
// uniquePNG(上游按 checksum 去重,同字节上传以 duplicate 复用旧行,
// run2 取证实钉)。
func tinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	for x := 0; x < 4; x++ {
		for y := 0; y < 4; y++ {
			img.Set(x, y, color.RGBA{R: 200, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

// uniquePNG 是 tinyPNG 的时间变体(首像素红色分量随纳秒走,字节面逐次
// 不同):恢复后写路径腿用,保证上游去重判定只能是 created。
func uniquePNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 4, 4))
	seed := uint8(time.Now().UnixNano())
	for x := 0; x < 4; x++ {
		for y := 0; y < 4; y++ {
			img.Set(x, y, color.RGBA{R: 100 + seed%100, A: 255})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

// looksLikeMediaContainer 报告字节前缀是否落在已知媒体容器魔形内
// (naslo-4eski:矩阵腿的「字节面可达」断言从 len>0 收紧到内容类别——
// JPEG/WebP/PNG 缩略图与 MP4/WebM 视频;词形按 Immich 12.x 实际产出)。
func looksLikeMediaContainer(body []byte) bool {
	return mediaContainerKind(body) != ""
}

// mediaContainerKind 识别已知容器魔形,返回词形(空 = 不认识)。
func mediaContainerKind(body []byte) string {
	switch {
	case len(body) >= 3 && body[0] == 0xFF && body[1] == 0xD8 && body[2] == 0xFF:
		return "jpeg"
	case len(body) >= 12 && string(body[0:4]) == "RIFF" && string(body[8:12]) == "WEBP":
		return "webp"
	case len(body) >= 8 && string(body[0:8]) == "\x89PNG\r\n\x1a\n":
		return "png"
	case len(body) >= 12 && string(body[4:8]) == "ftyp":
		return "mp4"
	case len(body) >= 4 && string(body[0:4]) == "1A45DFA3":
		return "webm/mkv"
	default:
		return ""
	}
}

// bodyPrefix 返回至多 16 字节的十六进制前缀(失败日志取证用)。
func bodyPrefix(body []byte) []byte {
	if len(body) > 16 {
		return body[:16]
	}
	return body
}
