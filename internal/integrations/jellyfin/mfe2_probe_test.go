package jellyfin

// mfe2_probe_test.go — naslo-mfe2 取证探针(真 docker,同包竖切装置;
// 常驻回归钉)。
//
// 被钉机制(探针逐拍实证,2026-10-13):add 204 之后用户面 ParentId
// 浏览面(产品读面)并非单调收敛——控制面凭据的读面先稳定在场,用户
// 面可长时间停在 count=1 的错误中间态(负载下秒级)。收口若只验证动
// 作条目在场,会被该中间态骗过,服务在产品读面仍错时返回成功——这就是
// playlist_streams_test collection contents 断言红的确切条件。本探针在
// 服务结算返回后 2.5s 双面逐拍(控制面在场词形 + 用户面 count:条目级
// 形态),用户面任一拍低于目标集合即红;修复(收口钉完整目标成员资格)
// 后恒绿。
//
// naslo-e1tr:并行压载(全包多容器)下 create 收口的 15s 窗曾被上游
// 用户面传播超窗(场红签名 "read-back did not settle within 15s";
// 窗内/窗外注入钉对在 playlist_settle_test)。处置:create 腿的
// OPERATION_UNCERTAIN 按「先观察」纪律恢复(见
// recoverCreateUncertainByObservation),探针机制断言不动;确定性复现
// 装置见 NASLO_MFE2_HOLD_USER_FACE_MS(env 门控 hold-back 代理)。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"net/http/httputil"
	"net/url"
	"os"
	"os/exec"
	"path/filepath"
	"regexp"
	"strconv"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	curated "naslo/integrations/jellyfin"
	"naslo/internal/errs"
)

func TestMfe2CollectionAddDualFaceProbeRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	needFFmpeg(t)
	t.Parallel()

	ctx := context.Background()
	base := t.TempDir()
	dataDir := filepath.Join(base, "appdata")
	mediaDir := filepath.Join(base, "media")
	for _, d := range []string{dataDir, mediaDir} {
		if err := os.MkdirAll(d, 0o755); err != nil {
			t.Fatalf("mkdir %s: %v", d, err)
		}
	}
	featureBase := fmt.Sprintf("NasloFeature%d", time.Now().UnixNano())
	secondBase := fmt.Sprintf("NasloSecond%d", time.Now().UnixNano())
	genMultiStreamMedia(t, mediaDir, featureBase, secondBase)

	baseURL, _ := startJellyfinContainer(t, bin, "mfe2probe",
		dataDir+":/config", mediaDir+":"+curated.MediaTarget("sf_movies")+":ro")
	waitHealthy(t, baseURL, 5*time.Minute)

	// naslo-e1tr 确定性复现装置(env 门控,缺省零开销直连):在容器前放
	// 一层反向代理,把「用户面 ParentId 浏览」从首个匹配请求起钉在收敛
	// 前形态({"Items":[],"TotalRecordCount":0})持续 hold——并行压载下
	// 上游用户面传播超出收口窗的确定性等价物(场红无法用真容器确定性
	// 复现:真传播延迟受宿主负载摆布;本装置把"超窗"变成受控事实)。
	// 匹配面审计(2026-10-20,本测试逐段):round-0 create 收口前唯一
	// GET /Items?ParentId 流量就是 settle 轮询——initialize/establish/
	// 建库/扫描/索引各段不发 ParentId 浏览,控制面在 create 返回前不发
	// ParentId 读;hold 过期后代理纯透传,后续轮次不受影响。
	if hold := os.Getenv("NASLO_MFE2_HOLD_USER_FACE_MS"); hold != "" {
		ms, err := strconv.Atoi(hold)
		if err != nil {
			t.Fatalf("NASLO_MFE2_HOLD_USER_FACE_MS must be an integer: %v", err)
		}
		baseURL = holdBackUserFaceProxy(t, baseURL, time.Duration(ms)*time.Millisecond)
	}
	fx := newVerticalFixture(t, baseURL)
	if _, err := fx.svc.InitializeInstance(ctx, "app-1", ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish alice: %v", err)
	}
	if _, err := fx.svc.MediaCreateLibrary(ctx, sessAuth("naslo-sess-1"), CreateLibraryInput{
		Name: "PinMovies", CollectionType: "movies",
		Folders: []SharedFolderRef{{ID: "sf_movies", MountPath: curated.MediaTarget("sf_movies"), AllowedPrincipals: []string{"principal-1"}}},
	}); err != nil {
		t.Fatalf("create library: %v", err)
	}
	if _, err := fx.svc.MediaScanLibrary(ctx, sessAuth("naslo-sess-1")); err != nil {
		t.Fatalf("scan: %v", err)
	}
	waitScanIdle(t, fx.mustControl(), 4*time.Minute)
	ids := waitIndexed(t, fx, featureBase, secondBase)
	featureID, secondID := ids[0], ids[1]
	m1, err := fx.store.GetUserMapping(ctx, "app-1", "principal-1")
	if err != nil {
		t.Fatalf("mapping: %v", err)
	}
	ctl := fx.mustControl()

	const rounds = 6
	var evidence []string
	for i := 0; i < rounds; i++ {
		collName := fmt.Sprintf("Probe%d-%d", time.Now().UnixNano(), i)
		coll, err := fx.svc.MediaCreateCollection(ctx, sessAuth("naslo-sess-1"), collName, []string{featureID})
		if err != nil {
			if !isCode(err, errs.CodeOperationUncertain) {
				t.Fatalf("collection create %d: %v", i, err)
			}
			// naslo-e1tr:并行压载(全包多容器)曾把上游用户面初始成员
			// 传播拉伸超 15s 收口窗,产品按三态纪律诚实报 OPERATION_
			// UNCERTAIN(窗语义钉:playlist_settle_test 窗内/窗外注入钉
			// 对)——这是预算事实,不是收口缺陷;本探针被钉的机制是
			// 「结算返回后的双面逐拍」,不断言窗口在任何宿主负载下都
			// 足够。对不确定按「先观察」纪律恢复:产品读面观察到完整
			// 初始成员资格才继续;观察不至照常 FAIL,不盲重试、不放大
			// 产品窗。
			coll = recoverCreateUncertainByObservation(t, fx, i, featureID, err)
		}
		t0 := time.Now()
		if err := fx.svc.MediaAddCollectionItems(ctx, sessAuth("naslo-sess-1"), coll.ID, []string{secondID}); err != nil {
			if !isCode(err, errs.CodeOperationUncertain) {
				t.Fatalf("collection add %d: %v", i, err)
			}
			// naslo-e1tr 同 create 腿(本腿超窗红证据:8hp5 受控饥饿档
			// testdata/naslo-8hp5-cpu-starvation-red.log):诚实不确定按
			// 「先观察」恢复——完整目标成员资格(创建条目∪新增)稳定
			// 在产品读面才继续;观察不至照常 FAIL。
			observeMembershipStreak2(t, fx, i, coll.ID, []string{featureID, secondID}, err)
			t.Logf("round %d: add settle exceeded the product window (load-induced); err=%v; full member set recovered by observation (naslo-e1tr)", i, err)
		}
		settleDur := time.Since(t0)

		// 结算返回后 2.5s 双面逐拍:控制面(与 in-settle 同面)与用户面
		// (产品读面,含条目级在场形态——F=创建时条目 S=新增条目,用于
		// 实钉「内容=仅新增项」中间态)。用户面任一拍 <2 = flake 的确切
		// 条件在案。
		var adminSeq, userSeq []string
		flap := false
		deadline := time.Now().Add(2500 * time.Millisecond)
		for time.Now().Before(deadline) {
			present, err := ctl.listedCollectionItems(ctx, m1.BackendUserID, coll.ID)
			if err != nil {
				t.Fatalf("admin-face read %d: %v", i, err)
			}
			adminSeq = append(adminSeq, membershipWord(present[featureID], present[secondID]))
			page, err := fx.svc.MediaItems(ctx, sessAuth("naslo-sess-1"), ItemsQuery{ParentID: coll.ID})
			if err != nil {
				t.Fatalf("user-face read %d: %v", i, err)
			}
			hasFeature, hasSecond := false, false
			for _, it := range page.Items {
				switch it.ID {
				case featureID:
					hasFeature = true
				case secondID:
					hasSecond = true
				}
			}
			userSeq = append(userSeq, fmt.Sprintf("%d:%s", page.TotalRecordCount, membershipWord(hasFeature, hasSecond)))
			if page.TotalRecordCount < 2 {
				flap = true
			}
			time.Sleep(30 * time.Millisecond)
		}
		summary := fmt.Sprintf("round %d settle=%v admin=[%s] user=[%s]",
			i, settleDur.Round(time.Millisecond), strings.Join(adminSeq, ""), strings.Join(userSeq, ","))
		t.Logf("%s", summary)
		evidence = append(evidence, summary)
		if flap {
			t.Fatalf("naslo-mfe2 mechanism caught: user-face view dropped below the added count AFTER the control-face settlement returned; rounds:\n%s",
				strings.Join(evidence, "\n"))
		}
		if err := fx.svc.MediaDeleteCollection(ctx, sessAuth("naslo-sess-1"), coll.ID); err != nil {
			t.Fatalf("collection delete %d: %v", i, err)
		}
	}
}

// recoverCreateUncertainByObservation 以「结果不明先观察」纪律恢复 create
// 收口的 OPERATION_UNCERTAIN(naslo-e1tr)。合集 ID 回收走错误词形解析:
// waitForSettledWithWindow 的 what = "member set of collection <id> (items
// …)"(同包词形,vertical/streams 测试同姿势引用错误消息;格式漂移 →
// 解析失败 → 照常 FAIL,不会静默错认)。按名列表查回已实测钉死不可行
// (2026-10-20 注入轮诊断:用户面与控制面的 /Items 递归列表均 0 合集,
// 60s 持续;按 ID 直读不受影响——场红均证明 BoxSet 读回先行通过),故
// 解析出的 ID 经产品读面按 ID 直读核验(Type=BoxSet)后,再按
// observeMembershipStreak2 确认完整初始成员资格稳定在场。观察不至(收口
// 真缺陷/上游真死)照常 FAIL;不盲重试、不放大产品窗。
func recoverCreateUncertainByObservation(t *testing.T, fx *verticalFixture, round int, memberID string, origErr error) MediaItem {
	t.Helper()
	ctx := context.Background()
	m := regexp.MustCompile(`member set of collection ([0-9a-fA-F]{32}) `).FindStringSubmatch(origErr.Error())
	if m == nil {
		t.Fatalf("collection create %d: settle window exceeded and the collection id is not recoverable from the typed message: %v", round, origErr)
	}
	collectionID := m[1]
	deadline := time.Now().Add(60 * time.Second)
	var diag string
	for time.Now().Before(deadline) {
		it, err := fx.svc.MediaItem(ctx, sessAuth("naslo-sess-1"), collectionID)
		if err == nil && it.Type == "BoxSet" {
			observeMembershipStreak2(t, fx, round, collectionID, []string{memberID}, origErr)
			t.Logf("round %d: create settle exceeded the product window (load-induced); err=%v; collection %s recovered by observation (naslo-e1tr)",
				round, origErr, collectionID)
			return it
		}
		if err != nil {
			diag = fmt.Sprintf("item read: %v", err)
		} else {
			diag = fmt.Sprintf("item read: type %q, want BoxSet", it.Type)
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("collection create %d: settle window exceeded and collection %s never became readable on the product read face within 60s: %v (%s)",
		round, collectionID, origErr, diag)
	return MediaItem{}
}

// observeMembershipStreak2 观察(不写)合集成员资格在产品读面稳定收敛:
// 与产品收口同级的稳定语义(连续两拍、间隔 250ms)。add 腿收口的
// OPERATION_UNCERTAIN 与 create 腿恢复的成员资格确认共用本观察
// (naslo-e1tr;两腿均有超窗红证据:e1tr 场红=create、8hp5 受控饥饿红=
// add,testdata/naslo-8hp5-cpu-starvation-red.log)。观察不至照常 FAIL。
func observeMembershipStreak2(t *testing.T, fx *verticalFixture, round int, collectionID string, memberIDs []string, origErr error) {
	t.Helper()
	ctx := context.Background()
	deadline := time.Now().Add(60 * time.Second)
	streak := 0
	for time.Now().Before(deadline) {
		if page, err := fx.svc.MediaItems(ctx, sessAuth("naslo-sess-1"), ItemsQuery{ParentID: collectionID}); err == nil {
			present := make(map[string]bool, len(page.Items))
			for _, m := range page.Items {
				present[m.ID] = true
			}
			ok := true
			for _, id := range memberIDs {
				if !present[id] {
					ok = false
					break
				}
			}
			if ok {
				streak++
				if streak >= 2 {
					return
				}
			} else {
				streak = 0
			}
		}
		time.Sleep(250 * time.Millisecond)
	}
	t.Fatalf("round %d: settle window exceeded and the member set of collection %s (items %s) never became stably observable on the product read face within 60s: %v",
		round, collectionID, strings.Join(memberIDs, ","), origErr)
}

func boolWord(b bool) string {
	if b {
		return "Y"
	}
	return "n"
}

// holdBackUserFaceProxy 在 baseURL 前放一层确定性 hold-back 代理
// (naslo-e1tr 复现装置):首个「GET /Items?ParentId=…」响应起,把该面
// 的 200 JSON 应答改写成收敛前空集形态并持续 hold,之后纯透传。用途:
// 在真容器上确定性地制造「用户面成员资格传播超出收口窗」,驱动探针的
// 负载敏感路径(见测试正文 env 门控说明)。
func holdBackUserFaceProxy(t *testing.T, baseURL string, hold time.Duration) string {
	t.Helper()
	target, err := url.Parse(baseURL)
	if err != nil {
		t.Fatalf("parse %s: %v", baseURL, err)
	}
	proxy := httputil.NewSingleHostReverseProxy(target)
	var armed atomic.Bool
	var holdUntil atomic.Int64
	proxy.ModifyResponse = func(resp *http.Response) error {
		r := resp.Request
		if r == nil || r.Method != http.MethodGet || r.URL.Path != "/Items" || r.URL.Query().Get("ParentId") == "" {
			return nil
		}
		if armed.CompareAndSwap(false, true) {
			holdUntil.Store(time.Now().Add(hold).UnixNano())
		}
		if time.Now().UnixNano() < holdUntil.Load() {
			const empty = `{"Items":[],"TotalRecordCount":0}`
			resp.Header.Del("Content-Encoding") // 改写体是明文 JSON,残留 gzip 头会把客户端解码打成 DEPENDENCY_BLOCKED
			resp.Body = io.NopCloser(strings.NewReader(empty))
			resp.ContentLength = int64(len(empty))
			resp.Header.Set("Content-Length", strconv.Itoa(len(empty)))
			resp.Header.Set("Content-Type", "application/json")
		}
		return nil
	}
	srv := httptest.NewServer(proxy)
	t.Cleanup(srv.Close)
	return srv.URL
}

// membershipWord 记录单拍的双条目在场形态(F=创建时条目,S=新增条目;
// "-S" = 仅新增项的中间态,"F-" = 新增未传播,"--" = 全空)。
func membershipWord(hasFeature, hasSecond bool) string {
	w := ""
	w += boolWord(hasFeature)
	w += boolWord(hasSecond)
	return w
}

// exec 引用占位:startJellyfinContainer 由其他文件提供 docker 二进制,
// 本文件的 exec 引用仅保 vet 对 import 面稳定(装置面可能调整后重跑)。
var _ = exec.Command
