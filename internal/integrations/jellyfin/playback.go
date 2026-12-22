// playback.go — §5.7 播放准备 + §5.9 播放状态。
//
// §5.7 契约(逐字执行):播放器上报能力,naslo 在 server 侧构造
// DeviceProfile;播放 URL 由 PlaybackInfo 返回值决定,不长期硬编码
// Jellyfin 内部 HLS 路由。实测钉死(12.1.0 真容器):
//
//   - POST /Items/{itemId}/PlaybackInfo?userId= 响应 = {PlaySessionId,
//     MediaSources};
//   - 转码时 MediaSources[].TranscodingUrl 由上游给出(master.m3u8 查
//     询串,内嵌用户 ApiKey——网关负责剥除并再 ticket 化);
//   - Direct play 时响应不含任何 URL,只有能力旗标;直接播放走公开的
//     /Videos/{itemId}/stream 路由(官方客户端同款行为;jellyfin.md
//     §5.7 的禁令针对"未公开 HLS 内部路径",stream 是公开 API 契约的
//     固定路由,实机 206/Range 钉死)——URL 的所有参数
//     (MediaSourceId/PlaySessionId/ETag)全部取自 PlaybackInfo 返回值。
package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"net/url"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// PlaybackCapabilities 是播放器上报的客户端能力(§5.7 列表;server 侧
// 据此构造 DeviceProfile,客户端不接触上游 DTO 词表)。
type PlaybackCapabilities struct {
	Containers       []string `json:"containers"`      // 浏览器/设备支持的 container
	VideoCodecs      []string `json:"videoCodecs"`     // 视频 codec
	AudioCodecs      []string `json:"audioCodecs"`     // 音频 codec
	HLS              bool     `json:"hls"`             // 支持 HLS
	SubtitleFormats  []string `json:"subtitleFormats"` // 字幕格式(External 交付)
	MaxWidth         int      `json:"maxWidth"`        // 上限消费词形见 buildDeviceProfile(CodecProfiles 条件词)
	MaxHeight        int      `json:"maxHeight"`       // 同上
	MaxBitrate       int64    `json:"maxBitrate"`      // 最大码率(bps)
	MaxAudioChannels int      `json:"maxAudioChannels"`
	// MediaSourceID 是多版本条目的版本选择(上游 MediaSourceInfo.Id;
	// 空 = 不指定,维持上游缺省序——历史行为逐字节保持)。上游事实
	// (12.1.0 OpenAPI 实钉,reference/openapi):POST /Items/{id}/
	// PlaybackInfo 接受 mediaSourceId query 参数,narrow 到该源。
	// naslo-6xx.27:api 层透传(MediaPlaybackRequest/adapter)是后续
	// 票;本字段先闭合集成面,零值路径对现有装配零影响。
	MediaSourceID string `json:"mediaSourceId"`
	// AudioStreamIndex / SubtitleStreamIndex 是切轨重建流的轨道索引
	// (naslo-w2uw;同一 OpenAPI 实钉:PlaybackInfo 接受同名 query 参数,
	// 字幕 -1 = 关)。指针零值(nil)= 不发参数——历史请求形状逐字节
	// 保持,与 MediaSourceID 同款姿势。
	AudioStreamIndex    *int `json:"audioStreamIndex,omitempty"`
	SubtitleStreamIndex *int `json:"subtitleStreamIndex,omitempty"`
}

// PlaybackDecision 是一次播放准备的产品结论(§5.7/§5.8 的集成面输出;
// 客户端只见 ticket URL,不见上游地址与 token)。
type PlaybackDecision struct {
	PlaySessionID string `json:"playSessionId"`
	MediaSourceID string `json:"mediaSourceId"`
	// Method 是 Transcode(转码 playlist)或 DirectPlay(公开 stream 路由)。
	Method string `json:"method"`
	// UpstreamPath / UpstreamQuery 是本次播放会话的根资源(来自
	// PlaybackInfo 返回值;只进网关,不进客户端)。
	UpstreamPath  string     `json:"-"`
	UpstreamQuery url.Values `json:"-"`
	Container     string     `json:"container,omitempty"`
	RunTimeTicks  *int64     `json:"runtimeTicks,omitempty"`
}

// playbackInfoResponse 是 PlaybackInfo 响应的实测投影(只取集成需要
// 的字段;MediaSources 原文不越界)。
type playbackInfoResponse struct {
	PlaySessionId string `json:"PlaySessionId"`
	MediaSources  []struct {
		ID                   string `json:"Id"`
		Path                 string `json:"Path"`
		Container            string `json:"Container"`
		ETag                 string `json:"ETag"`
		RunTimeTicks         *int64 `json:"RunTimeTicks"`
		SupportsDirectPlay   bool   `json:"SupportsDirectPlay"`
		SupportsDirectStream bool   `json:"SupportsDirectStream"`
		SupportsTranscoding  bool   `json:"SupportsTranscoding"`
		TranscodingUrl       string `json:"TranscodingUrl"`
	} `json:"MediaSources"`
}

// PreparePlayback 执行 §5.7:server 侧构造 DeviceProfile,POST
// PlaybackInfo,并从返回值定出播放资源(Method + 根 URL)。
//
// 决策规则(转码决策不自行实现,§5.7 逐字):上游在 profile 约束下给
// 出旗标;TranscodingUrl 在场 = 转码面,取上游 URL;否则若上游判
// DirectPlay 可行 = 公开 stream 路由 + 返回值参数。两者都不成立时
// typed 拒绝(上游没给出可播放面,naslo 不发明第四条路)。
func (e endpoint) PreparePlayback(ctx context.Context, userID, itemID string, caps PlaybackCapabilities, startTimeTicks int64) (PlaybackDecision, error) {
	profile := buildDeviceProfile(caps)
	body, err := json.Marshal(struct {
		DeviceProfile      any   `json:"DeviceProfile"`
		StartTimeTicks     int64 `json:"StartTimeTicks"`
		IsPlayback         bool  `json:"IsPlayback"`
		AutoOpenLiveStream bool  `json:"AutoOpenLiveStream"`
		EnableDirectPlay   bool  `json:"EnableDirectPlay"`
		EnableDirectStream bool  `json:"EnableDirectStream"`
		EnableTranscoding  bool  `json:"EnableTranscoding"`
	}{profile, startTimeTicks, true, true, true, true, true})
	if err != nil {
		return PlaybackDecision{}, errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode playback info: %v", err))
	}

	v := url.Values{"userId": []string{userID}}
	// 多版本选择(naslo-6xx.27):指定了 MediaSourceId 就随 query 传给
	// 上游(12.1.0 OpenAPI 实钉:PlaybackInfo 接受 mediaSourceId query
	// 参数,narrow 到该源);缺省不发,保持历史请求形状。
	if caps.MediaSourceID != "" {
		v.Set("mediaSourceId", caps.MediaSourceID)
	}
	// 轨道索引(naslo-w2uw,同一 OpenAPI 实钉):显式指针才发参数,零值
	// 请求形状不变。
	if caps.AudioStreamIndex != nil {
		v.Set("audioStreamIndex", strconv.Itoa(*caps.AudioStreamIndex))
	}
	if caps.SubtitleStreamIndex != nil {
		v.Set("subtitleStreamIndex", strconv.Itoa(*caps.SubtitleStreamIndex))
	}
	var resp playbackInfoResponse
	if err := e.call(ctx, http.MethodPost, "/Items/"+itemID+"/PlaybackInfo", v, body, &resp); err != nil {
		return PlaybackDecision{}, err
	}
	if resp.PlaySessionId == "" || len(resp.MediaSources) == 0 {
		return PlaybackDecision{}, mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin PlaybackInfo for item %s lacks the pinned fields (PlaySessionId/MediaSources)", itemID))
	}
	// 源选择(naslo-6xx.27 决策注释):未指定 = 取上游缺省序首源(历史
	// 行为);其余源目前没有产品面——多版本"版本列表面"需要 api 层把
	// MediaSources 投影出去(MediaItemView/PlaybackRequest 透传),那是
	// 后续票,本包先把"选中的源"诚实闭合。指定了 = 按 Id 精确选中;
	// 应答缺该源是上游契约失约,typed 拒绝——绝不静默回退 [0](那会把
	// "选中的版本"偷换成"缺省版本",原则 5/8)。
	ms := resp.MediaSources[0]
	if caps.MediaSourceID != "" {
		selected := false
		for _, src := range resp.MediaSources {
			if src.ID == caps.MediaSourceID {
				ms = src
				selected = true
				break
			}
		}
		if !selected {
			return PlaybackDecision{}, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
				fmt.Sprintf("jellyfin PlaybackInfo for item %s answered without the requested mediaSourceId %q", itemID, caps.MediaSourceID))
		}
	}
	dec := PlaybackDecision{
		PlaySessionID: resp.PlaySessionId,
		MediaSourceID: ms.ID,
		Container:     ms.Container,
		RunTimeTicks:  ms.RunTimeTicks,
	}
	if ms.TranscodingUrl != "" {
		u, err := url.Parse(ms.TranscodingUrl)
		if err != nil {
			return PlaybackDecision{}, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
				fmt.Sprintf("jellyfin TranscodingUrl is not parseable: %v", err))
		}
		dec.Method = "Transcode"
		dec.UpstreamPath = u.Path
		dec.UpstreamQuery = u.Query()
		return dec, nil
	}
	if ms.SupportsDirectPlay || ms.SupportsDirectStream {
		// 公开 stream 路由(公开 API 契约;非 HLS 内部路径):参数全部
		// 来自 PlaybackInfo 返回值。
		dec.Method = "DirectPlay"
		dec.UpstreamPath = "/Videos/" + ms.ID + "/stream"
		q := url.Values{}
		q.Set("static", "true")
		q.Set("MediaSourceId", ms.ID)
		q.Set("PlaySessionId", resp.PlaySessionId)
		if ms.ETag != "" {
			q.Set("Tag", ms.ETag)
		}
		dec.UpstreamQuery = q
		return dec, nil
	}
	return PlaybackDecision{}, errs.E(errs.CodeUnsupported,
		fmt.Sprintf("jellyfin offers neither transcoding nor direct play for item %s under the reported capabilities", itemID))
}

// buildDeviceProfile 把播放器能力构造成上游 DeviceProfile(server 侧,
// §5.7;字段词表是上游契约的,经实测与官方客户端行为钉死)。实测
// (12.1.0):profile 内的 Container/VideoCodec/AudioCodec 是逗号连接
// 的字符串,不是数组(数组被上游 JsonStringConverter 400 拒)。
//
// 维度与声道上限的消费词形(naslo-ptcm C 落实,逐字钉在
// reference/openapi/jellyfin-openapi-12.1.0.json;修前三字段被静默丢弃
// ——假能力开关):
//   - MaxWidth/MaxHeight:上游没有直排宽高标量词(DeviceProfile/Trans
//     codingProfile 属性表均无),条件词形是 pinned schema 里唯一的逐
//     profile 宽高词——CodecProfiles[]{Type:Video, Conditions[]{
//     Condition:LessThanEqual, Property:Width|Height, Value}}(Property
//     词表含 Width/Height;Value 是字符串词形)。 profile 约束交上游决
//     策引擎消费(§5.7 逐字:转码决策不自行实现);条件对上游决策的行
//     为钉测归真容器竖切(与 DirectPlayProfiles 同族)。
//   - MaxAudioChannels:TranscodingProfiles[].MaxAudioChannels(直排标
//     量词,pinned schema);DirectPlayProfiles 无对应词,HLS 缺席(无
//     转码 profile)时如实无消费点,不发明。
func buildDeviceProfile(caps PlaybackCapabilities) map[string]any {
	p := map[string]any{}
	if len(caps.Containers) > 0 || len(caps.VideoCodecs) > 0 || len(caps.AudioCodecs) > 0 {
		dp := map[string]any{"Type": "Video"}
		if len(caps.Containers) > 0 {
			dp["Container"] = strings.Join(caps.Containers, ",")
		}
		if len(caps.VideoCodecs) > 0 {
			dp["VideoCodec"] = strings.Join(caps.VideoCodecs, ",")
		}
		if len(caps.AudioCodecs) > 0 {
			dp["AudioCodec"] = strings.Join(caps.AudioCodecs, ",")
		}
		p["DirectPlayProfiles"] = []any{dp}
	}
	if caps.MaxWidth > 0 || caps.MaxHeight > 0 {
		var conds []any
		if caps.MaxWidth > 0 {
			conds = append(conds, map[string]any{
				"Condition": "LessThanEqual", "Property": "Width", "Value": strconv.Itoa(caps.MaxWidth),
			})
		}
		if caps.MaxHeight > 0 {
			conds = append(conds, map[string]any{
				"Condition": "LessThanEqual", "Property": "Height", "Value": strconv.Itoa(caps.MaxHeight),
			})
		}
		p["CodecProfiles"] = []any{map[string]any{"Type": "Video", "Conditions": conds}}
	}
	if caps.HLS {
		tp := map[string]any{
			"Container": "ts", "Type": "Video", "Protocol": "hls",
		}
		if len(caps.VideoCodecs) > 0 {
			tp["VideoCodec"] = strings.Join(caps.VideoCodecs, ",")
		}
		if len(caps.AudioCodecs) > 0 {
			tp["AudioCodec"] = strings.Join(caps.AudioCodecs, ",")
		}
		if caps.MaxAudioChannels > 0 {
			tp["MaxAudioChannels"] = caps.MaxAudioChannels
		}
		p["TranscodingProfiles"] = []any{tp}
	}
	if caps.MaxBitrate > 0 {
		p["MaxStreamingBitrate"] = caps.MaxBitrate
	}
	if len(caps.SubtitleFormats) > 0 {
		subs := make([]any, 0, len(caps.SubtitleFormats))
		for _, f := range caps.SubtitleFormats {
			subs = append(subs, map[string]any{"Format": f, "Method": "External"})
		}
		p["SubtitleProfiles"] = subs
	}
	return p
}

// PlayReport 是 §5.9 的播放状态上报(字段表逐字;继续观看/观看历史以
// Jellyfin 状态为事实来源)。
type PlayReport struct {
	ItemID              string `json:"itemId"`
	PlaySessionID       string `json:"playSessionId"`
	PositionTicks       *int64 `json:"positionTicks,omitempty"`
	IsPaused            *bool  `json:"isPaused,omitempty"`
	VolumeLevel         *int   `json:"volumeLevel,omitempty"`
	AudioStreamIndex    *int   `json:"audioStreamIndex,omitempty"`
	SubtitleStreamIndex *int   `json:"subtitleStreamIndex,omitempty"`
	PlayMethod          string `json:"playMethod,omitempty"`
}

// reportBody 把 PlayReport 投影为上游事件体(字段名逐字钉死)。
func (r PlayReport) reportBody() ([]byte, error) {
	m := map[string]any{
		"ItemId":        r.ItemID,
		"PlaySessionId": r.PlaySessionID,
	}
	if r.PositionTicks != nil {
		m["PositionTicks"] = *r.PositionTicks
	}
	if r.IsPaused != nil {
		m["IsPaused"] = *r.IsPaused
	}
	if r.VolumeLevel != nil {
		m["VolumeLevel"] = *r.VolumeLevel
	}
	if r.AudioStreamIndex != nil {
		m["AudioStreamIndex"] = *r.AudioStreamIndex
	}
	if r.SubtitleStreamIndex != nil {
		m["SubtitleStreamIndex"] = *r.SubtitleStreamIndex
	}
	if r.PlayMethod != "" {
		m["PlayMethod"] = r.PlayMethod
	}
	b, err := json.Marshal(m)
	if err != nil {
		return nil, errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode play report: %v", err))
	}
	return b, nil
}

// ReportPlaybackStart / Progress / Stopped 是 §5.9 三事件(全部数据面
// 用户 session;上游 204)。
func (e endpoint) ReportPlaybackStart(ctx context.Context, r PlayReport) error {
	b, err := r.reportBody()
	if err != nil {
		return err
	}
	return e.call(ctx, http.MethodPost, "/Sessions/Playing", nil, b, nil)
}

func (e endpoint) ReportPlaybackProgress(ctx context.Context, r PlayReport) error {
	b, err := r.reportBody()
	if err != nil {
		return err
	}
	return e.call(ctx, http.MethodPost, "/Sessions/Playing/Progress", nil, b, nil)
}

func (e endpoint) ReportPlaybackStopped(ctx context.Context, r PlayReport) error {
	b, err := r.reportBody()
	if err != nil {
		return err
	}
	return e.call(ctx, http.MethodPost, "/Sessions/Playing/Stopped", nil, b, nil)
}
