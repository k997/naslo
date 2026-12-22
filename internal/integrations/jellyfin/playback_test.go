// playback_test.go — §5.7 多版本 MediaSources 选择(naslo-6xx.27)的
// 钉测:fake 上游按实测 12.1.0 形状应答 PlaybackInfo,钉死三件事:
//
//  1. 指定 MediaSourceID → PlaybackInfo 请求携带 mediaSourceId query
//     参数(12.1.0 OpenAPI 实钉,reference/openapi),决策取匹配源
//     (DirectPlay 面的 stream 路由钉在该源上);
//  2. 指定源在转码面同样生效(TranscodingUrl 取自选中源);
//  3. 应答缺请求源 → typed 拒绝(诚实降级:绝不静默回退 [0],那会把
//     "选中的版本"偷换成"缺省版本");
//  4. 未指定(零值)→ 历史行为逐字节保持:不带 mediaSourceId 参数、
//     取缺省序首源。
package jellyfin

import (
	"context"
	"io"
	"net/http"
	"strings"
	"sync"
	"testing"

	"naslo/internal/errs"
)

// playbackInfoFixture 是多版本钉测的最小编排:真控制库 + fake 上游,
// /Items/item-1/PlaybackInfo 由本文件接管(记录请求,按脚本应答)。
type playbackInfoFixture struct {
	fx *serviceFixture

	mu          sync.Mutex
	sawQuery    map[string]string // 最后一次 PlaybackInfo 的 query
	sawBody     string
	nextAnswer  string
	answerCalls int
}

func newPlaybackInfoFixture(t *testing.T) *playbackInfoFixture {
	t.Helper()
	f := &playbackInfoFixture{fx: newServiceFixture(t)}
	ctx := context.Background()
	if _, err := f.fx.svc.InitializeInstance(ctx, f.fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	f.fx.up.qcEnabled = true
	if err := f.fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	// 多版本形状(实测 MediaSourceInfo 投影的两个源:mp4 直解 + mkv 转码)。
	f.nextAnswer = `{"PlaySessionId":"ps-v1","MediaSources":[` +
		`{"Id":"src-1","Container":"mp4","ETag":"e1","SupportsDirectPlay":true,"SupportsDirectStream":true},` +
		`{"Id":"src-2","Container":"mkv","ETag":"e2","SupportsDirectPlay":false,"SupportsDirectStream":false,` +
		`"SupportsTranscoding":true,"TranscodingUrl":"/Videos/item-1/master.m3u8?MediaSourceId=src-2&api_key=upstream-secret"}]}`

	base := f.fx.up.srv.Config.Handler
	f.fx.up.srv.Config.Handler = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/Items/item-1/PlaybackInfo" && r.Method == http.MethodPost {
			b, _ := io.ReadAll(r.Body)
			f.mu.Lock()
			q := map[string]string{}
			for k, vs := range r.URL.Query() {
				if len(vs) > 0 {
					q[k] = vs[0]
				}
			}
			f.sawQuery = q
			f.sawBody = string(b)
			f.answerCalls++
			answer := f.nextAnswer
			f.mu.Unlock()
			w.Header().Set("Content-Type", "application/json")
			_, _ = w.Write([]byte(answer))
			return
		}
		base.ServeHTTP(w, r)
	})
	t.Cleanup(f.fx.up.srv.Close)
	return f
}

func (f *playbackInfoFixture) prepare(t *testing.T, caps PlaybackCapabilities) (PlaybackDecision, error) {
	t.Helper()
	sc, err := f.fx.svc.sessionContextOf(context.Background(), sessAuth("naslo-sess-1"))
	if err != nil {
		t.Fatalf("session context: %v", err)
	}
	return sc.user.PreparePlayback(context.Background(), sc.mapping.BackendUserID, "item-1", caps, 0)
}

//  1. 版本选择上 wire:mediaSourceId 参数 + 决策钉在选中源(DirectPlay 面取
//     选中源的 stream 路由;这里把脚本切成双直解源,专钉选择本身)。
func TestPreparePlaybackSelectsRequestedMediaSource(t *testing.T) {
	f := newPlaybackInfoFixture(t)
	f.mu.Lock()
	f.nextAnswer = `{"PlaySessionId":"ps-v1","MediaSources":[` +
		`{"Id":"src-1","Container":"mp4","ETag":"e1","SupportsDirectPlay":true},` +
		`{"Id":"src-2","Container":"mp4","ETag":"e2","SupportsDirectPlay":true}]}`
	f.mu.Unlock()

	dec, err := f.prepare(t, PlaybackCapabilities{Containers: []string{"mp4"}, HLS: true, MediaSourceID: "src-2"})
	if err != nil {
		t.Fatalf("prepare with MediaSourceID: %v", err)
	}
	f.mu.Lock()
	gotParam := f.sawQuery["mediaSourceId"]
	gotUser := f.sawQuery["userId"]
	f.mu.Unlock()
	if gotParam != "src-2" {
		t.Fatalf("PlaybackInfo mediaSourceId param = %q, want src-2 (query %v)", gotParam, f.sawQuery)
	}
	if gotUser == "" {
		t.Fatalf("PlaybackInfo lost the userId query param: %v", f.sawQuery)
	}
	if dec.MediaSourceID != "src-2" || dec.Method != "DirectPlay" {
		t.Fatalf("decision = %+v, want src-2/DirectPlay", dec)
	}
	if dec.UpstreamPath != "/Videos/src-2/stream" || dec.UpstreamQuery.Get("MediaSourceId") != "src-2" {
		t.Fatalf("stream resource not pinned to the selected source: path=%q query=%v", dec.UpstreamPath, dec.UpstreamQuery)
	}
}

// 2. 转码面同理:TranscodingUrl 取自选中源,不是 [0]。
func TestPreparePlaybackSelectedSourceOnTranscodeFace(t *testing.T) {
	f := newPlaybackInfoFixture(t)

	dec, err := f.prepare(t, PlaybackCapabilities{HLS: true, MediaSourceID: "src-2"})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	if dec.Method != "Transcode" {
		t.Fatalf("method = %q, want Transcode from the selected source", dec.Method)
	}
	if dec.MediaSourceID != "src-2" {
		t.Fatalf("decision MediaSourceID = %q, want src-2", dec.MediaSourceID)
	}
	if dec.UpstreamPath != "/Videos/item-1/master.m3u8" {
		t.Fatalf("transcode path = %q, want the selected source's TranscodingUrl path", dec.UpstreamPath)
	}
}

//  3. 应答缺请求源 → typed 拒绝,不回退 [0](把"选中"偷换成"缺省"=
//     假成功)。
func TestPreparePlaybackRefusesMissingRequestedSource(t *testing.T) {
	f := newPlaybackInfoFixture(t)

	dec, err := f.prepare(t, PlaybackCapabilities{HLS: true, MediaSourceID: "nope"})
	if !isCode(err, errs.CodeDependencyBlocked) {
		t.Fatalf("missing requested source: err = %v, want typed %v", err, errs.CodeDependencyBlocked)
	}
	if errDetails(err)["mediaError"] != stateBackendContractMismatch {
		t.Fatalf("missing requested source: details = %v, want %s", errDetails(err), stateBackendContractMismatch)
	}
	if dec.Method != "" || dec.MediaSourceID != "" {
		t.Fatalf("refused prepare leaked a decision: %+v", dec)
	}
}

// 4. 零值 = 历史行为逐字节保持:不带 mediaSourceId 参数,取缺省序首源。
func TestPreparePlaybackWithoutSourceKeepsDefaultBehavior(t *testing.T) {
	f := newPlaybackInfoFixture(t)

	dec, err := f.prepare(t, PlaybackCapabilities{HLS: true})
	if err != nil {
		t.Fatalf("prepare: %v", err)
	}
	f.mu.Lock()
	_, hadParam := f.sawQuery["mediaSourceId"]
	f.mu.Unlock()
	if hadParam {
		t.Fatalf("unspecified prepare must not send mediaSourceId: %v", f.sawQuery)
	}
	if dec.MediaSourceID != "src-1" || dec.Method != "DirectPlay" {
		t.Fatalf("default decision = %+v, want src-1/DirectPlay (upstream default order)", dec)
	}
	if !strings.Contains(f.sawBody, "DeviceProfile") {
		t.Fatalf("prepare body lost the DeviceProfile: %s", f.sawBody)
	}
}

//  5. 轨道索引上 wire(naslo-w2uw;12.1.0 OpenAPI 实钉,reference/openapi:
//     POST /Items/{id}/PlaybackInfo 接受 audioStreamIndex/subtitleStreamIndex
//     query 参数——切轨重建流的集成面入口):显式指定时逐字透传,且不得
//     扰动源选择(缺省序首源照常)。
func TestPreparePlaybackSendsTrackIndices(t *testing.T) {
	f := newPlaybackInfoFixture(t)
	audio, subtitle := 2, 5

	dec, err := f.prepare(t, PlaybackCapabilities{HLS: true, AudioStreamIndex: &audio, SubtitleStreamIndex: &subtitle})
	if err != nil {
		t.Fatalf("prepare with track indices: %v", err)
	}
	f.mu.Lock()
	gotAudio := f.sawQuery["audioStreamIndex"]
	gotSubtitle := f.sawQuery["subtitleStreamIndex"]
	f.mu.Unlock()
	if gotAudio != "2" || gotSubtitle != "5" {
		t.Fatalf("PlaybackInfo track indices = audio %q subtitle %q, want 2/5 (query %v)", gotAudio, gotSubtitle, f.sawQuery)
	}
	if dec.MediaSourceID != "src-1" || dec.Method != "DirectPlay" {
		t.Fatalf("decision = %+v, want src-1/DirectPlay (indices must not perturb source selection)", dec)
	}
}

//  6. 轨道索引零值(指针 nil)= 参数不发——历史请求形状逐字节保持
//     (mediaSourceId 同款姿势,naslo-6xx.27)。
func TestPreparePlaybackWithoutTrackIndicesKeepsQueryShape(t *testing.T) {
	f := newPlaybackInfoFixture(t)

	if _, err := f.prepare(t, PlaybackCapabilities{HLS: true}); err != nil {
		t.Fatalf("prepare: %v", err)
	}
	f.mu.Lock()
	_, hadAudio := f.sawQuery["audioStreamIndex"]
	_, hadSubtitle := f.sawQuery["subtitleStreamIndex"]
	_, hadSource := f.sawQuery["mediaSourceId"]
	f.mu.Unlock()
	if hadAudio || hadSubtitle || hadSource {
		t.Fatalf("zero-value prepare must not send selection params: %v", f.sawQuery)
	}
}

// TestBuildDeviceProfileConsumesDimensionCaps(naslo-ptcm C):上报的
// MaxWidth/MaxHeight/MaxAudioChannels 必须真实进入 DeviceProfile 的上游
// 合法词形,不得静默丢弃(假能力开关纪律)。词形逐字钉在
// reference/openapi/jellyfin-openapi-12.1.0.json:
//   - MaxWidth/MaxHeight → CodecProfiles[].Conditions[](Property 词表含
//     Width/Height,Condition=LessThanEqual)——上游没有直排宽高标量词,
//     条件词形是 pinned schema 里唯一的逐 profile 宽高词;
//   - MaxAudioChannels → TranscodingProfiles[].MaxAudioChannels(直排
//     标量词;DirectPlayProfiles 无对应词,HLS 缺席时如实无消费点)。
func TestBuildDeviceProfileConsumesDimensionCaps(t *testing.T) {
	caps := PlaybackCapabilities{
		Containers:       []string{"mp4", "webm"},
		HLS:              true,
		MaxWidth:         1280,
		MaxHeight:        720,
		MaxAudioChannels: 2,
	}
	p := buildDeviceProfile(caps)

	cps, ok := p["CodecProfiles"].([]any)
	if !ok || len(cps) != 1 {
		t.Fatalf("declared width/height caps must produce exactly one CodecProfiles entry: %+v", p)
	}
	cp, ok := cps[0].(map[string]any)
	if !ok || cp["Type"] != "Video" {
		t.Fatalf("codec profile = %+v, want a Video-type entry", cps[0])
	}
	conds, ok := cp["Conditions"].([]any)
	if !ok || len(conds) != 2 {
		t.Fatalf("codec profile conditions = %+v, want Width and Height entries", cp["Conditions"])
	}
	wantProps := map[string]string{"Width": "1280", "Height": "720"}
	for _, c := range conds {
		cm, ok := c.(map[string]any)
		if !ok {
			t.Fatalf("condition = %+v, want a map", c)
		}
		if cm["Condition"] != "LessThanEqual" {
			t.Fatalf("condition %v must be LessThanEqual", cm)
		}
		prop, _ := cm["Property"].(string)
		wantVal, declared := wantProps[prop]
		if !declared {
			t.Fatalf("unexpected condition property %q", prop)
		}
		if cm["Value"] != wantVal {
			t.Fatalf("%s condition value = %v, want %q", prop, cm["Value"], wantVal)
		}
		delete(wantProps, prop)
	}
	if len(wantProps) != 0 {
		t.Fatalf("missing dimension conditions: %v", wantProps)
	}

	tps := p["TranscodingProfiles"].([]any)
	tp := tps[0].(map[string]any)
	if tp["MaxAudioChannels"] != 2 {
		t.Fatalf("transcoding profile MaxAudioChannels = %v, want 2", tp["MaxAudioChannels"])
	}

	// 不声明(零值)的客户端:不得出现维度词——零值路径的 profile 形状
	// 逐字节保持。
	plain := buildDeviceProfile(PlaybackCapabilities{Containers: []string{"mp4"}, HLS: true})
	if _, present := plain["CodecProfiles"]; present {
		t.Fatalf("zero-value caps must not emit CodecProfiles: %+v", plain)
	}
	plainTP := plain["TranscodingProfiles"].([]any)[0].(map[string]any)
	if _, present := plainTP["MaxAudioChannels"]; present {
		t.Fatalf("zero-value caps must not emit MaxAudioChannels: %+v", plainTP)
	}
}
