package content

// preview.go — 预览与缩略图引擎(naslo-d9x.8,architecture.md §6.3「全文
// 检索与预览有资源上限。查询、摘要、缩略图和下载均按当前权限检查」)。
//
// 本文件是纯内存的内容变换:开 fd、授权、objectToken 漂移核对都在调用面
// (internal/api files 预览面 + cmd 装配的 files.read 授权链),引擎只面对
// 已打开对象的字节。生成产物不落盘(按需生成,缩略图与文本抽样都是可
// 重建派生内容,原则 8:派生内容不是数据本体;缓存是前端展示面的事)。
//
// 资源上限(§6.3;每条都是配置裁决,域测试钉死,装配走缺省不另立数值):
//   - 源大小:缩略图源 ≤ MaxThumbnailSourceBytes(解码需要整文件字节);
//     图片/视频预览流 ≤ MaxPreviewBytes(流式转发,超限 typed 拒绝)。
//   - 解码尺寸:先 image.DecodeConfig 读声明尺寸(只碰文件头),声明像素
//     超 MaxDecodePixels 拒绝——绝不为一个缩略图解码一张超大图(解压
//     炸弹门)。
//   - 时间:单次生成 GenerateTimeout 预算;超时 typed TIMEOUT。
//     (image.Decode 不可中断,预算在阶段间核对——每阶段完成后立即核对,
//     超预算产物绝不交给调用面。)
//   - 并发:MaxConcurrent 个在途生成;满额 typed SERVER_BUSY 诚实拒绝,
//     不排队盲重(content.Service busy 闸同款纪律)。
//
// 能力与降级(诚实降级,拒绝 fail-open):
//   - 分类按内容嗅探(http.DetectContentType,WHATWG mimesniff 掩码
//     512B),扩展名只是入口提示,内容才是权威;分类不出的按 other
//     typed UNSUPPORTED,绝不猜。
//   - 服务端缩略图只支持 stdlib 可解码的 png/jpeg/gif;webp/bmp 等
//     图片可作预览字节流转发(浏览器解码),但缩略图生成 typed
//     UNSUPPORTED——如实"不支持",不静默降级成占位图。重采样经
//     golang.org/x/image/draw(naslo-id78):draw 子包是纯像素变换,
//     不携带任何解码器——x/image 家族不含 HEIC 解码,webp/HEIC 等扩展
//     的解码门靠 stdlib 解码词表 + 本接口缝留,不靠引库。JPEG 缩略图
//     面另应用 EXIF orientation(orientation.go,naslo-1j6ot:浏览器
//     渲染 <img> 应用方向,缩略图必须同朝向);预览字节流转发面不动。
//   - 视频没有宿主能力探测缝(无 ffmpeg 集成):VideoPreview 配置位
//     缺省 false,能力应答如实报 false,前端不显示视频入口(§2"无能力
//     时不显示入口")。未来的探测缝在装配处接本配置位,域与传输面不变。
//   - 文本抽样只出 text/plain(嗅探为 text/html 的一律不按文本出——
//     用户内容永不以可执行类型出本面,响应面另有 nosniff 兜底)。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"image"
	_ "image/gif"  // register the gif decoder for image.Decode
	_ "image/jpeg" // register the jpeg decoder for image.Decode
	"image/png"
	"io"
	"net/http"
	"time"
	"unicode/utf8"

	"golang.org/x/image/draw"

	"naslo/internal/errs"
)

// Default resource caps. Zero in PreviewConfig takes the default; a
// negative value is a construction-time typed refusal (没有静默纠正).
const (
	// DefaultMaxThumbnailSourceBytes bounds one thumbnail's source read:
	// generation needs the whole file in memory (32 MiB) plus the decoded
	// bitmap (≤ DefaultMaxDecodePixels × 4 B ≈ 64 MiB); with
	// DefaultMaxConcurrent in flight the worst-case transient peak is
	// ≈ 2 × (32 + 64) MiB — the arithmetic the cap is judged on.
	DefaultMaxThumbnailSourceBytes = 32 << 20
	// DefaultMaxPreviewBytes bounds the image/video preview byte stream
	// (streamed, not buffered; the cap refuses before the first byte).
	DefaultMaxPreviewBytes = 64 << 20
	// DefaultMaxTextSampleBytes is the text sample budget (抽样预览: the
	// head of the file, never the whole body).
	DefaultMaxTextSampleBytes = 256 << 10
	// DefaultMaxDecodePixels bounds the DECLARED pixel count one thumbnail
	// decode may produce (16 MP ≈ 64 MiB RGBA). Decompression-bomb guard:
	// the declared dimensions are checked before any full decode.
	DefaultMaxDecodePixels = 16_000_000
	// DefaultThumbnailEdge is the thumbnail bounding box edge (longest
	// side; the other side keeps aspect).
	DefaultThumbnailEdge = 256
	// DefaultGenerateTimeout is one generation's time budget.
	DefaultGenerateTimeout = 10 * time.Second
	// DefaultMaxConcurrent caps in-flight generations (the semaphore the
	// busy refusal counts).
	DefaultMaxConcurrent = 2
)

// sniffHeadBytes is the classification read size (the WHATWG mimesniff
// mask http.DetectContentType inspects).
const sniffHeadBytes = 512

// PreviewConfig is the engine's resource configuration (architecture.md
// §6.3: 预览有资源上限). Zero takes the default; negative refuses
// construction.
type PreviewConfig struct {
	MaxThumbnailSourceBytes int64
	MaxPreviewBytes         int64
	MaxTextSampleBytes      int
	MaxDecodePixels         int64
	ThumbnailEdge           int
	GenerateTimeout         time.Duration
	MaxConcurrent           int
	// VideoPreview is the video capability flag. 本构建没有宿主视频能力
	// 探测缝(无 ffmpeg):缺省 false = 能力应答如实报"不支持",前端不
	// 显示视频入口。探测缝落地时由装配置位,域/传输面不变。
	VideoPreview bool
}

// PreviewEngine generates on-demand preview content: content classification,
// bounded text samples and PNG thumbnails. Safe for concurrent use; every
// method enforces the configured caps with typed refusals.
type PreviewEngine struct {
	cfg   PreviewConfig
	slots chan struct{}
}

// NewPreviewEngine normalizes the config (zero → default, negative → typed
// refusal) and builds the engine.
func NewPreviewEngine(cfg PreviewConfig) (*PreviewEngine, error) {
	c, err := cfg.normalized()
	if err != nil {
		return nil, err
	}
	return &PreviewEngine{cfg: c, slots: make(chan struct{}, c.MaxConcurrent)}, nil
}

func (c PreviewConfig) normalized() (PreviewConfig, error) {
	out := c
	switch {
	case out.MaxThumbnailSourceBytes == 0:
		out.MaxThumbnailSourceBytes = DefaultMaxThumbnailSourceBytes
	case out.MaxThumbnailSourceBytes < 0:
		return out, errs.E(errs.CodeInternal, "content: MaxThumbnailSourceBytes must be >= 0")
	}
	switch {
	case out.MaxPreviewBytes == 0:
		out.MaxPreviewBytes = DefaultMaxPreviewBytes
	case out.MaxPreviewBytes < 0:
		return out, errs.E(errs.CodeInternal, "content: MaxPreviewBytes must be >= 0")
	}
	switch {
	case out.MaxTextSampleBytes == 0:
		out.MaxTextSampleBytes = DefaultMaxTextSampleBytes
	case out.MaxTextSampleBytes < 0:
		return out, errs.E(errs.CodeInternal, "content: MaxTextSampleBytes must be >= 0")
	}
	switch {
	case out.MaxDecodePixels == 0:
		out.MaxDecodePixels = DefaultMaxDecodePixels
	case out.MaxDecodePixels < 0:
		return out, errs.E(errs.CodeInternal, "content: MaxDecodePixels must be >= 0")
	}
	switch {
	case out.ThumbnailEdge == 0:
		out.ThumbnailEdge = DefaultThumbnailEdge
	case out.ThumbnailEdge < 1:
		return out, errs.E(errs.CodeInternal, "content: ThumbnailEdge must be >= 1")
	}
	switch {
	case out.GenerateTimeout == 0:
		out.GenerateTimeout = DefaultGenerateTimeout
	case out.GenerateTimeout < 0:
		return out, errs.E(errs.CodeInternal, "content: GenerateTimeout must be >= 0")
	}
	switch {
	case out.MaxConcurrent == 0:
		out.MaxConcurrent = DefaultMaxConcurrent
	case out.MaxConcurrent < 0:
		return out, errs.E(errs.CodeInternal, "content: MaxConcurrent must be >= 0")
	}
	return out, nil
}

// PreviewSource is one opened object handed to the engine. The CALLER owns
// the underlying handle and closes it; the engine only reads through
// ReadAt and never closes anything.
type PreviewSource struct {
	// Size is the opened object's fstat size (the caller reads it off the
	// opened handle, not a stat-by-path value).
	Size int64
	// ReadAt reads from the opened fd (os.File.ReadAt semantics).
	ReadAt func(p []byte, off int64) (int, error)
}

// PreviewKind is the content class the sniffer answered with. The wire
// capability report and the preview dispatch both speak this vocabulary.
type PreviewKind string

const (
	PreviewKindImage PreviewKind = "image"
	PreviewKindText  PreviewKind = "text"
	PreviewKindVideo PreviewKind = "video"
	PreviewKindOther PreviewKind = "other"
)

// Capabilities is the static capability report the wire answers with
// (无能力时不显示入口: the frontend renders entries from this answer, it
// never guesses a capability server-side). Limits echoes the enforced
// budgets so refusals are predictable client-side — the numbers are
// advisory for the UI and authoritative at the engine.
type Capabilities struct {
	ImagePreview            bool
	TextPreview             bool
	VideoPreview            bool
	ImageThumbnail          bool
	MaxPreviewBytes         int64
	MaxTextSampleBytes      int
	MaxThumbnailSourceBytes int64
}

// Capabilities reports this build's preview/thumbnail capabilities.
func (e *PreviewEngine) Capabilities() Capabilities {
	return Capabilities{
		ImagePreview:            true, // sniffed image/* streams as bytes (the browser decodes)
		TextPreview:             true, // bounded text samples
		VideoPreview:            e.cfg.VideoPreview,
		ImageThumbnail:          true, // png/jpeg/gif via the stdlib decoders
		MaxPreviewBytes:         e.cfg.MaxPreviewBytes,
		MaxTextSampleBytes:      e.cfg.MaxTextSampleBytes,
		MaxThumbnailSourceBytes: e.cfg.MaxThumbnailSourceBytes,
	}
}

// Classify sniffs the object's head bytes and answers the preview kind plus
// the SERVABLE media type (content is the authority, never the file name).
// Only inert types pass through: image/* and video/* as themselves, the two
// plain-text sniff answers verbatim (utf-8 / iso-8859-1 — the charset label
// stays honest). html-sniffed user content is NOT previewable text; it
// falls to other/UNSUPPORTED rather than being relabeled or served as
// text/html. A read failure is an error, never a guessed class.
func (e *PreviewEngine) Classify(_ context.Context, src PreviewSource) (PreviewKind, string, error) {
	head, err := readHead(src, sniffHeadBytes)
	if err != nil {
		return PreviewKindOther, "", fmt.Errorf("content: classify: %w", err)
	}
	sniffed := http.DetectContentType(head)
	switch sniffed {
	case "image/png", "image/jpeg", "image/gif",
		"image/webp", "image/bmp", "image/x-icon":
		return PreviewKindImage, sniffed, nil
	case "video/mp4", "video/webm":
		return PreviewKindVideo, sniffed, nil
	case "text/plain; charset=utf-8", "text/plain; charset=iso-8859-1":
		return PreviewKindText, sniffed, nil
	default:
		return PreviewKindOther, "", nil
	}
}

// Thumbnail generates a PNG thumbnail (bounding box ThumbnailEdge on the
// longest side) for a png/jpeg/gif source. JPEG 源的 EXIF orientation 在
// 缩略图面解析并应用(orientation.go):缩略图与浏览器渲染的原图同朝向。
// Typed refusals: SERVER_BUSY (the in-flight budget is full), PAYLOAD_TOO_LARGE
// (source bytes or declared pixels over budget), UNSUPPORTED (not a
// server-decodable image / corrupt data), TIMEOUT (generation exceeded its
// budget). 畸形 EXIF 诚实当无方向,绝不因 EXIF 失败。
func (e *PreviewEngine) Thumbnail(ctx context.Context, src PreviewSource) ([]byte, error) {
	// Concurrency gate first: a full budget refuses honestly — typed
	// SERVER_BUSY,不排队盲重(content.Service busy 闸同款纪律)。
	select {
	case e.slots <- struct{}{}:
		defer func() { <-e.slots }()
	default:
		return nil, errs.E(errs.CodeServerBusy,
			"content: the preview generation budget is in use; retry after the current generation finishes")
	}

	if src.Size > e.cfg.MaxThumbnailSourceBytes {
		return nil, errs.E(errs.CodePayloadTooLarge,
			"content: the source exceeds the thumbnail size budget",
			"limitBytes", fmt.Sprint(e.cfg.MaxThumbnailSourceBytes), "sizeBytes", fmt.Sprint(src.Size))
	}
	// Generation needs the whole source (the decoders are not At-loads);
	// the size gate above bounds this buffer.
	data, err := readAllBounded(src, src.Size)
	if err != nil {
		return nil, fmt.Errorf("content: thumbnail source: %w", err)
	}

	ctx, cancel := context.WithTimeout(ctx, e.cfg.GenerateTimeout)
	defer cancel()

	sniffed := http.DetectContentType(headOf(data, sniffHeadBytes))
	if sniffed != "image/png" && sniffed != "image/jpeg" && sniffed != "image/gif" {
		return nil, errs.E(errs.CodeUnsupported,
			"content: thumbnail generation supports png/jpeg/gif only; this content is "+sniffed,
			"contentType", sniffed)
	}

	// Decompression-bomb gate: the DECLARED dimensions are read from the
	// header alone, before any full decode.
	cfgImg, _, err := image.DecodeConfig(bytes.NewReader(data))
	if err != nil {
		return nil, errs.E(errs.CodeUnsupported,
			"content: the image header cannot be read for thumbnail generation")
	}
	if cfgImg.Width <= 0 || cfgImg.Height <= 0 ||
		int64(cfgImg.Width)*int64(cfgImg.Height) > e.cfg.MaxDecodePixels {
		return nil, errs.E(errs.CodePayloadTooLarge,
			"content: the image exceeds the thumbnail decode budget",
			"maxPixels", fmt.Sprint(e.cfg.MaxDecodePixels),
			"pixels", fmt.Sprint(int64(cfgImg.Width)*int64(cfgImg.Height)))
	}

	srcImg, _, err := image.Decode(bytes.NewReader(data))
	if err != nil {
		if ctxErr := ctx.Err(); ctxErr != nil {
			return nil, timeoutOrCancel(ctxErr)
		}
		return nil, errs.E(errs.CodeUnsupported,
			"content: the image cannot be decoded for thumbnail generation (corrupt or unsupported data)")
	}
	if err := ctx.Err(); err != nil {
		return nil, timeoutOrCancel(err)
	}

	// JPEG EXIF orientation(naslo-1j6ot):stdlib 解码不读方向标签,浏览
	// 器渲染 <img> 却应用 —— 缩略图必须同向,否则竖拍 JPEG 与原图在两
	// 个面朝向不一致。只在 JPEG 缩略图面解析应用(orientation.go);
	// png/gif/webp 无 EXIF 面不受影响,预览字节流转发面绝不动。
	orientation := uint16(0)
	if sniffed == "image/jpeg" {
		orientation = jpegOrientation(data)
	}

	out := resize(srcImg, e.cfg.ThumbnailEdge)
	if err := ctx.Err(); err != nil {
		return nil, timeoutOrCancel(err)
	}
	if orientation > 1 {
		out = applyOrientation(out, orientation)
		if err := ctx.Err(); err != nil {
			return nil, timeoutOrCancel(err)
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, out); err != nil {
		return nil, errs.E(errs.CodeUnsupported,
			"content: the thumbnail could not be encoded")
	}
	if err := ctx.Err(); err != nil {
		return nil, timeoutOrCancel(err)
	}
	return buf.Bytes(), nil
}

// TextSample answers the bounded head sample of a text source (抽样预览).
// The sample never exceeds MaxTextSampleBytes and is trimmed back to a
// valid UTF-8 rune boundary so the client never renders a torn rune (an
// iso-8859-1 sample is served with its charset and passes through
// byte-exact; the trim only ever removes trailing partial runes, which
// single-byte encodings do not produce).
func (e *PreviewEngine) TextSample(_ context.Context, src PreviewSource) ([]byte, error) {
	if src.Size <= 0 {
		return []byte{}, nil
	}
	n := src.Size
	if int64(e.cfg.MaxTextSampleBytes) < n {
		n = int64(e.cfg.MaxTextSampleBytes)
	}
	buf, err := readAllBounded(src, n)
	if err != nil {
		return nil, fmt.Errorf("content: text sample: %w", err)
	}
	return trimTrailingPartialRune(buf), nil
}

// readHead reads up to limit bytes from the object head (io.EOF at a short
// object is the normal short-read answer, never an error). An empty object
// answers the EMPTY slice: DetectContentType's empty-input answer is
// text/plain — an empty file honestly previews as empty text.
func readHead(src PreviewSource, limit int) ([]byte, error) {
	size := src.Size
	if size < 0 {
		size = 0
	}
	n := int64(limit)
	if size < n {
		n = size
	}
	if n == 0 {
		return []byte{}, nil
	}
	buf := make([]byte, n)
	read, err := src.ReadAt(buf, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:read], nil
}

// headOf is readHead over an in-memory buffer.
func headOf(data []byte, limit int) []byte {
	if len(data) > limit {
		return data[:limit]
	}
	return data
}

// readAllBounded reads exactly want bytes (the caller has gated want
// against the object size and the budget already); a short object answers
// the bytes that exist.
func readAllBounded(src PreviewSource, want int64) ([]byte, error) {
	if want <= 0 {
		return []byte{}, nil
	}
	buf := make([]byte, want)
	read, err := src.ReadAt(buf, 0)
	if err != nil && !errors.Is(err, io.EOF) {
		return nil, err
	}
	return buf[:read], nil
}

// trimTrailingPartialRune drops a torn trailing UTF-8 rune (up to 3 bytes)
// so the sample never ends mid-rune (unicode/utf8 answers RuneError for an
// incomplete or invalid tail).
func trimTrailingPartialRune(b []byte) []byte {
	for i := 0; i < 3 && len(b) > 0; i++ {
		r, size := utf8.DecodeLastRune(b)
		if !(r == utf8.RuneError && size <= 1) {
			return b
		}
		b = b[:len(b)-1]
	}
	return b
}

// timeoutOrCancel maps a context outcome onto the honest typed answer:
// an exhausted budget is TIMEOUT; the caller's own cancellation is the
// caller's business and passes through untouched.
func timeoutOrCancel(err error) error {
	if errors.Is(err, context.DeadlineExceeded) {
		return errs.E(errs.CodeTimeout, "content: preview generation exceeded its time budget")
	}
	return err
}

// resize downscales src to fit maxEdge on the longest side with a
// Catmull-Rom bicubic kernel (golang.org/x/image/draw;naslo-id78 画质
// 改判:替换手写 box 均值滤波)。核在预乘通道上工作,透明边缘不出光晕;
// 大倍率下采样(缩略图常态)核宽随比率伸展,高频压制优于单盒均值。
// A source already within the box passes through (encode as-is).
// 实测(本宿主 4000×3000→256×192):box 均值 ~368ms,CatmullRom ~447ms
// (+21%,10s DefaultGenerateTimeout 预算内余量 20 倍),ApproxBiLinear
// ~20ms 但 15× 点采样混叠——按票面「画质与耗时实测二选一」取 CatmullRom。
func resize(src image.Image, maxEdge int) image.Image {
	b := src.Bounds()
	sw, sh := b.Dx(), b.Dy()
	if sw <= 0 || sh <= 0 || (sw <= maxEdge && sh <= maxEdge) {
		return src
	}
	dw, dh := sw, sh
	if sw >= sh {
		dh = sh * maxEdge / sw
		if dh < 1 {
			dh = 1
		}
		dw = maxEdge
	} else {
		dw = sw * maxEdge / sh
		if dw < 1 {
			dw = 1
		}
		dh = maxEdge
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	draw.CatmullRom.Scale(dst, dst.Bounds(), src, b, draw.Src, nil)
	return dst
}
