package immich

// assets_mutation_vertical_test.go — 资产写闭环的真 docker 竖切
// (naslo-6xx.18/6xx.20 验收;真 Immich v3.2.4 策展四服务栈)。
//
// 验收腿(逐字,全部写后读回断言,lessons 原则 1/9):
//	favorite → timeline favorite 过滤词视图可见;
//	删除(force=false)→ trash 过滤词桶可见 → restore 回时间线;
//	归档 → visibility=archive 桶可见 → 取消归档回时间线;
//	同一文件二次上传 → 第二次应答 status=duplicate;
//	check 命中重复 → 应答含既有 assetId(+isTrashed);
//	不支持的格式 → 上传面拒绝(观测事实逐字存证;v3.2.4 的
//	bulk-upload-check 只产 duplicate 拒绝,格式门在上传面——asset-
// media.service.ts@v3.2.4 实读,check 腿按观测如实断言)。
//
// 门控与 network_isolation_test.go 同姿势:docker 二进制 + daemon + 本地
// 已缓存策展镜像(无网主机 t.Skip 登记;测试不真拉外网镜像)。部署走
// 策展 Compose 原文 + .env(生产装配面同款);初始化(§6.3)→ 管理员
// session 建普通用户(§6.4)→ 用户 session(§6.5)全走本包客户端。

import (
	"bytes"
	"context"
	"crypto/sha1"
	"encoding/hex"
	"image"
	"image/color"
	"image/png"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

func TestAssetMutationTimelineRealDocker(t *testing.T) {
	bin := needDockerBinary(t)
	for _, img := range []string{Image, MLImage, DatabaseImage} {
		needCachedImage(t, img)
	}
	needCachedImage(t, strings.TrimPrefix(RedisImage, "docker.io/"))

	// ===== 部署:策展 compose + .env(生产装配面同款)=====
	base := t.TempDir()
	dataDir := filepath.Join(base, "immich-data")
	for _, d := range []string{dataDir, filepath.Join(dataDir, "database"), filepath.Join(dataDir, "model-cache")} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	// 容器以镜像缺省身份(root)写 bind 文件:TempDir 清理前先摘除
	// root 属主数据面(注册序在 compose down 之前,LIFO 使 purge 最后
	// 执行;network_isolation_test 同款)。
	purge := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, bin, "run", "--rm", "-v", base+":/purge",
			probeImage, "rm", "-rf", "/purge/immich-data").CombinedOutput()
		if err != nil {
			t.Logf("cleanup purge: %v (%s)", err, out)
		}
	}
	t.Cleanup(purge)
	decl, err := Compose(dataDir, nil)
	if err != nil {
		t.Fatalf("curated compose: %v", err)
	}
	port := freePort(t)
	proj := testProjectName(t)
	deployCuratedCompose(t, bin, filepath.Join(base, "compose"), proj, decl,
		"IMMICH_PORT="+itoaMut(port)+"\nIMMICH_DB_PASSWORD=Vt7Qm2wX9rKs4nZe\n")
	baseURL := "http://127.0.0.1:" + itoaMut(port)

	// 数据面健康门轮询(server 首启跑迁移,启动期拒连是诚实未就绪)。
	client := &http.Client{Timeout: 5 * time.Second}
	end := time.Now().Add(12 * time.Minute)
	var lastErr error
	for {
		if err := CheckHealth(context.Background(), client, baseURL); err == nil {
			break
		} else {
			lastErr = err
		}
		if time.Now().After(end) {
			t.Fatalf("immich never became healthy within the budget: %v", lastErr)
		}
		time.Sleep(3 * time.Second)
	}
	v, err := ServerVersion(context.Background(), client, baseURL)
	if err != nil || v.String() != ContractVersion {
		t.Fatalf("version probe = %s err=%v (pinned %s)", v, err, ContractVersion)
	}
	t.Logf("vertical upstream verbatim: ServerVersion=%s contract=%s image=%s", v, SupportedContract, Image)

	// ===== §6.3 初始化 + §6.4/§6.5 普通用户 session =====
	if err := AdminSignUp(context.Background(), client, baseURL, AdminSignUpInput{
		Email: "naslo-system@users.invalid", Password: "Nq4Ld8Vw2rJs6mXe", Name: "Naslo System",
	}); err != nil {
		t.Fatalf("admin sign-up: %v", err)
	}
	admin, err := Login(context.Background(), client, baseURL, "naslo-system@users.invalid", "Nq4Ld8Vw2rJs6mXe")
	if err != nil {
		t.Fatalf("admin login: %v", err)
	}
	user, err := CreateUser(context.Background(), client, baseURL, admin.AccessToken, CreateUserInput{
		Email: "naslo-mut@users.invalid", Password: "Uw5Rn8Kx3tYs7mQe", Name: "Mutation", StorageLabel: "mut1",
	})
	if err != nil || user.ID == "" {
		t.Fatalf("create user: %+v err=%v", user, err)
	}
	sess, err := Login(context.Background(), client, baseURL, "naslo-mut@users.invalid", "Uw5Rn8Kx3tYs7mQe")
	if err != nil || sess.UserID != user.ID {
		t.Fatalf("user login: %+v err=%v", sess, err)
	}
	tok := sess.AccessToken
	ctx := context.Background()

	// ===== 上传素材:真 PNG(可被上游索引;文件名带随机后缀语义)=====
	now := time.Date(2026, 10, 8, 8, 0, 0, 0, time.UTC)
	pngBytes := mutTinyPNG(t)
	up, err := UploadAsset(ctx, client, baseURL, tok, UploadAssetInput{
		AssetData: pngBytes, Filename: "mut-dot.png", FileCreatedAt: now, FileModifiedAt: now,
	})
	if err != nil || up.ID == "" {
		t.Fatalf("upload png: %+v err=%v", up, err)
	}
	t.Logf("upload #1 verbatim: id=%s status=%s (want created)", up.ID, up.Status)
	if up.Status != "created" {
		t.Fatalf("first upload status = %q, want created", up.Status)
	}

	// ===== 腿:check 命中重复 → 既有 assetId(+isTrashed)=====
	// 客户端侧 SHA-1 hex(§6.7 词法;上游 fromChecksum 兼容 base64/hex)。
	sum := mutSHA1Hex(t, pngBytes)
	checks, err := BulkUploadCheck(ctx, client, baseURL, tok, []UploadCheckItem{{ID: "client-1", Checksum: sum}})
	if err != nil {
		t.Fatalf("bulk upload check: %v", err)
	}
	t.Logf("check duplicate verbatim: %+v (action=reject reason=duplicate assetId=%s)", checks[0], up.ID)
	if len(checks) != 1 || checks[0].Action != "reject" || checks[0].Reason != "duplicate" ||
		checks[0].AssetID != up.ID || checks[0].ID != "client-1" {
		t.Fatalf("check duplicate drifted: %+v (want existing assetId %s carried)", checks, up.ID)
	}

	// ===== 腿:同一文件二次上传 → status=duplicate =====
	up2, err := UploadAsset(ctx, client, baseURL, tok, UploadAssetInput{
		AssetData: pngBytes, Filename: "mut-dot.png", FileCreatedAt: now, FileModifiedAt: now,
	})
	if err != nil {
		t.Fatalf("second upload: %v", err)
	}
	t.Logf("upload #2 verbatim: id=%s status=%s (want duplicate)", up2.ID, up2.Status)
	if up2.Status != "duplicate" || up2.ID != up.ID {
		t.Fatalf("second upload = %+v, want status=duplicate with id %s", up2, up.ID)
	}

	// ===== 腿:favorite → timeline favorite 过滤词视图可见 =====
	if _, err := UpdateAsset(ctx, client, baseURL, tok, up.ID, AssetPatch{IsFavorite: boolPtr(true)}); err != nil {
		t.Fatalf("favorite: %v", err)
	}
	rec, err := GetAsset(ctx, client, baseURL, tok, up.ID)
	if err != nil || !rec.IsFavorite {
		t.Fatalf("favorite read-back = %+v err=%v (写后必观察)", rec, err)
	}
	bucket := mutBucketOf(t, client, baseURL, tok, up, TimelineFilter{IsFavorite: boolPtr(true)})
	favRefs, err := TimelineBucketAssets(ctx, client, baseURL, tok, bucket, TimelineFilter{IsFavorite: boolPtr(true)})
	if err != nil {
		t.Fatalf("favorite bucket assets: %v", err)
	}
	if !mutHasAsset(favRefs, up.ID) {
		t.Fatalf("favorited asset %s not visible in favorite-filtered bucket %s: %+v", up.ID, bucket, favRefs)
	}
	t.Logf("favorite leg verbatim: bucket=%s favorite-filtered assets=%v", bucket, favRefs)

	// ===== 腿:归档 → visibility=archive 桶可见 → 取消归档回时间线 =====
	if _, err := UpdateAsset(ctx, client, baseURL, tok, up.ID, AssetPatch{Visibility: "archive"}); err != nil {
		t.Fatalf("archive: %v", err)
	}
	rec, err = GetAsset(ctx, client, baseURL, tok, up.ID)
	if err != nil || !rec.IsArchived {
		t.Fatalf("archive read-back = %+v err=%v", rec, err)
	}
	archRefs, err := TimelineBucketAssets(ctx, client, baseURL, tok, bucket, TimelineFilter{Visibility: "archive"})
	if err != nil {
		t.Fatalf("archive bucket assets: %v", err)
	}
	if !mutHasAsset(archRefs, up.ID) {
		t.Fatalf("archived asset %s not visible in visibility=archive bucket: %+v", up.ID, archRefs)
	}
	// 取消归档 → 主时间线词(visibility=timeline)可见。
	if _, err := UpdateAsset(ctx, client, baseURL, tok, up.ID, AssetPatch{Visibility: "timeline"}); err != nil {
		t.Fatalf("unarchive: %v", err)
	}
	rec, err = GetAsset(ctx, client, baseURL, tok, up.ID)
	if err != nil || rec.IsArchived {
		t.Fatalf("unarchive read-back = %+v err=%v", rec, err)
	}
	mainRefs, err := TimelineBucketAssets(ctx, client, baseURL, tok, bucket, TimelineFilter{Visibility: "timeline"})
	if err != nil || !mutHasAsset(mainRefs, up.ID) {
		t.Fatalf("unarchived asset not back in the timeline view: err=%v refs=%+v", err, mainRefs)
	}
	t.Logf("archive leg verbatim: archive-filtered=%v timeline-filtered=%v", archRefs, mainRefs)

	// ===== 描述写读回(单资产写)=====
	if _, err := UpdateAsset(ctx, client, baseURL, tok, up.ID, AssetPatch{Description: strPtr("vertical beach day")}); err != nil {
		t.Fatalf("description update: %v", err)
	}
	rec, err = GetAsset(ctx, client, baseURL, tok, up.ID)
	if err != nil || rec.Description != "vertical beach day" {
		t.Fatalf("description read-back = %+v err=%v", rec, err)
	}

	// ===== 腿:删除入回收站 → trash 过滤词桶可见 → restore 回时间线 =====
	if err := DeleteAssets(ctx, client, baseURL, tok, []string{up.ID}); err != nil {
		t.Fatalf("delete to trash: %v", err)
	}
	rec, err = GetAsset(ctx, client, baseURL, tok, up.ID)
	if err != nil || !rec.IsTrashed {
		t.Fatalf("trash read-back = %+v err=%v (force=false 必须是回收站,不是销毁)", rec, err)
	}
	trashRefs, err := TimelineBucketAssets(ctx, client, baseURL, tok, bucket, TimelineFilter{IsTrashed: boolPtr(true)})
	if err != nil {
		t.Fatalf("trash bucket assets: %v", err)
	}
	if !mutHasAsset(trashRefs, up.ID) {
		t.Fatalf("trashed asset %s not visible in isTrashed=true bucket %s: %+v", up.ID, bucket, trashRefs)
	}
	// 回收站的资产不在主时间线(visibility=timeline + 非 trash)。
	mainRefs, err = TimelineBucketAssets(ctx, client, baseURL, tok, bucket, TimelineFilter{Visibility: "timeline", IsTrashed: boolPtr(false)})
	if err != nil {
		t.Fatalf("main timeline after trash: %v", err)
	}
	if mutHasAsset(mainRefs, up.ID) {
		t.Fatalf("trashed asset %s still in the main timeline view: %+v", up.ID, mainRefs)
	}
	// restore → 回主时间线。
	if err := TrashRestoreAssets(ctx, client, baseURL, tok, []string{up.ID}); err != nil {
		t.Fatalf("restore: %v", err)
	}
	rec, err = GetAsset(ctx, client, baseURL, tok, up.ID)
	if err != nil || rec.IsTrashed {
		t.Fatalf("restore read-back = %+v err=%v", rec, err)
	}
	mainRefs, err = TimelineBucketAssets(ctx, client, baseURL, tok, bucket, TimelineFilter{Visibility: "timeline", IsTrashed: boolPtr(false)})
	if err != nil || !mutHasAsset(mainRefs, up.ID) {
		t.Fatalf("restored asset not back in the timeline: err=%v refs=%+v", err, mainRefs)
	}
	t.Logf("trash leg verbatim: trash-filtered=%v restored timeline=%v", trashRefs, mainRefs)

	// check 的 isTrashed 事实:再次入回收站后 check 应答 isTrashed=true。
	if err := DeleteAssets(ctx, client, baseURL, tok, []string{up.ID}); err != nil {
		t.Fatalf("re-trash: %v", err)
	}
	checks, err = BulkUploadCheck(ctx, client, baseURL, tok, []UploadCheckItem{{ID: "client-2", Checksum: sum}})
	if err != nil {
		t.Fatalf("check after trash: %v", err)
	}
	t.Logf("check trashed-duplicate verbatim: %+v", checks[0])
	if len(checks) != 1 || !checks[0].IsTrashed || checks[0].AssetID != up.ID {
		t.Fatalf("check isTrashed fact drifted: %+v", checks)
	}
	if err := TrashRestoreAssets(ctx, client, baseURL, tok, []string{up.ID}); err != nil {
		t.Fatalf("final restore: %v", err)
	}

	// ===== 腿:不支持的格式(v3.2.4 观测钉死)=====
	// 上游 v3.2.4 的 bulk-upload-check 只按 checksum 判重(asset-media.
	// service.ts@v3.2.4 实读:无文件名进 check 面),格式门在上传面。
	txt := []byte("this is not an image\n")
	txtSum := mutSHA1Hex(t, txt)
	txtChecks, err := BulkUploadCheck(ctx, client, baseURL, tok, []UploadCheckItem{{ID: "txt-1", Checksum: txtSum}})
	if err != nil {
		t.Fatalf("check text file: %v", err)
	}
	t.Logf("unsupported-format check observation verbatim: %+v (v3.2.4 check 面无格式门,如实记录)", txtChecks[0])
	if txtChecks[0].Reason != "" {
		t.Fatalf("unexpected check-side reject: %+v", txtChecks[0])
	}
	_, err = UploadAsset(ctx, client, baseURL, tok, UploadAssetInput{
		AssetData: txt, Filename: "mut-note.txt", FileCreatedAt: now, FileModifiedAt: now,
	})
	if err == nil {
		t.Fatal("text file upload accepted")
	}
	t.Logf("unsupported-format upload refusal verbatim: %v", err)
	if !strings.Contains(err.Error(), "400") {
		t.Fatalf("format refusal drifted: %v (want upstream 400 observation)", err)
	}
}

// mutBucketOf 读回资产所在日期桶(以收藏/归档/回收站过滤词各自的桶集合
// 为准;桶词 YYYY-MM-DD 如实透传)。
func mutBucketOf(t *testing.T, client *http.Client, baseURL, tok string, up UploadedAsset, f TimelineFilter) string {
	t.Helper()
	buckets, err := TimelineBuckets(context.Background(), client, baseURL, tok, f)
	if err != nil || len(buckets) == 0 {
		t.Fatalf("buckets under filter %+v = %+v err=%v", f, buckets, err)
	}
	for _, b := range buckets {
		refs, err := TimelineBucketAssets(context.Background(), client, baseURL, tok, b.TimeBucket, f)
		if err != nil {
			t.Fatalf("bucket %s assets: %v", b.TimeBucket, err)
		}
		if mutHasAsset(refs, up.ID) {
			return b.TimeBucket
		}
	}
	t.Fatalf("asset %s not found in any bucket under filter %+v (%+v)", up.ID, f, buckets)
	return ""
}

func mutHasAsset(refs []AssetRef, id string) bool {
	for _, r := range refs {
		if r.ID == id {
			return true
		}
	}
	return false
}

// mutTinyPNG 生成一张 2x2 真 PNG(上游索引管得到的最小素材)。
func mutTinyPNG(t *testing.T) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, 2, 2))
	img.Set(0, 0, color.RGBA{R: 255, A: 255})
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatalf("png encode: %v", err)
	}
	return buf.Bytes()
}

// mutSHA1Hex 是 §6.7 的客户端侧 SHA-1(十六进制词法)。
func mutSHA1Hex(t *testing.T, b []byte) string {
	t.Helper()
	sum := sha1.Sum(b)
	return hex.EncodeToString(sum[:])
}

// itoaMut 是测试内的十进制端口词法。
func itoaMut(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
