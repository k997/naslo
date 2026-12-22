package content

// preview_test.go — 预览/缩略图引擎钉测(naslo-d9x.8)。资源上限逐条钉:
// 源大小、声明像素(解压炸弹门先于解码)、时间预算、并发预算;分类按
// 内容嗅探(扩展名从不进入引擎);失败全部 typed,没有静默降级。

import (
	"bytes"
	"context"
	"image"
	"image/color"
	"image/gif"
	"image/jpeg"
	"image/png"
	"io"
	"strings"
	"testing"
	"time"
	"unicode/utf8"

	"naslo/internal/errs"
)

// --- fixtures -----------------------------------------------------------------

func mkPNG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x), G: uint8(y), B: 0x40, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := png.Encode(&buf, img); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func mkJPEG(t *testing.T, w, h int) []byte {
	t.Helper()
	img := image.NewRGBA(image.Rect(0, 0, w, h))
	for y := 0; y < h; y++ {
		for x := 0; x < w; x++ {
			img.SetRGBA(x, y, color.RGBA{R: uint8(x % 256), G: uint8(y % 256), B: 0x20, A: 0xff})
		}
	}
	var buf bytes.Buffer
	if err := jpeg.Encode(&buf, img, &jpeg.Options{Quality: 80}); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func mkAnimatedGIF(t *testing.T, w, h int) []byte {
	t.Helper()
	pal := color.Palette{color.RGBA{A: 0xff}, color.RGBA{R: 0xff, A: 0xff}}
	g := &gif.GIF{}
	for i := 0; i < 2; i++ {
		img := image.NewPaletted(image.Rect(0, 0, w, h), pal)
		for y := 0; y < h; y++ {
			for x := 0; x < w; x++ {
				img.SetColorIndex(x, y, uint8((x+y+i)%2))
			}
		}
		g.Image = append(g.Image, img)
		g.Delay = append(g.Delay, 10)
	}
	var buf bytes.Buffer
	if err := gif.EncodeAll(&buf, g); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

// mkMP4 is a minimal ftyp box that passes the stdlib mp4 signature (box
// size 24, "ftyp" at 4, "mp42" major brand at 8 — probed against
// http.DetectContentType, not assumed from the spec text).
var mkMP4 = []byte{
	0x00, 0x00, 0x00, 0x18, 'f', 't', 'y', 'p', 'm', 'p', '4', '2',
	0x00, 0x00, 0x00, 0x00, 'i', 's', 'o', 'm', 'm', 'p', '4', '2',
}

var mkWebP = []byte{'R', 'I', 'F', 'F', 0, 0, 0, 0, 'W', 'E', 'B', 'P', 'V', 'P', '8', ' ', 0, 0, 0, 0}

func srcOf(data []byte) PreviewSource {
	return PreviewSource{Size: int64(len(data)), ReadAt: func(p []byte, off int64) (int, error) {
		if off >= int64(len(data)) {
			return 0, io.EOF
		}
		n := copy(p, data[off:])
		return n, nil
	}}
}

func newEngine(t *testing.T, cfg PreviewConfig) *PreviewEngine {
	t.Helper()
	e, err := NewPreviewEngine(cfg)
	if err != nil {
		t.Fatalf("NewPreviewEngine: %v", err)
	}
	return e
}

// --- config normalization -------------------------------------------------------

func TestPreviewConfigDefaultsAndNegativeRefusals(t *testing.T) {
	got, err := (PreviewConfig{}).normalized()
	if err != nil {
		t.Fatalf("zero config: %v", err)
	}
	if got.MaxThumbnailSourceBytes != DefaultMaxThumbnailSourceBytes ||
		got.MaxPreviewBytes != DefaultMaxPreviewBytes ||
		got.MaxTextSampleBytes != DefaultMaxTextSampleBytes ||
		got.MaxDecodePixels != DefaultMaxDecodePixels ||
		got.ThumbnailEdge != DefaultThumbnailEdge ||
		got.GenerateTimeout != DefaultGenerateTimeout ||
		got.MaxConcurrent != DefaultMaxConcurrent {
		t.Fatalf("zero config did not take the defaults: %+v", got)
	}
	for name, cfg := range map[string]PreviewConfig{
		"MaxThumbnailSourceBytes": {MaxThumbnailSourceBytes: -1},
		"MaxPreviewBytes":         {MaxPreviewBytes: -1},
		"MaxTextSampleBytes":      {MaxTextSampleBytes: -1},
		"MaxDecodePixels":         {MaxDecodePixels: -1},
		"ThumbnailEdge":           {ThumbnailEdge: -1},
		"GenerateTimeout":         {GenerateTimeout: -time.Second},
		"MaxConcurrent":           {MaxConcurrent: -1},
	} {
		if _, err := (PreviewConfig{}).normalized(); err != nil {
			t.Fatalf("sanity: %v", err)
		}
		if _, err := cfg.normalized(); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("negative %s accepted: %v", name, err)
		}
	}
	if _, err := NewPreviewEngine(PreviewConfig{ThumbnailEdge: 0, MaxConcurrent: 0}); err != nil {
		t.Fatalf("NewPreviewEngine(zero): %v", err)
	}
}

// --- classification -------------------------------------------------------------

func TestClassifyByContent(t *testing.T) {
	e := newEngine(t, PreviewConfig{})
	cases := []struct {
		name string
		data []byte
		kind PreviewKind
		mime string
	}{
		{"png", mkPNG(t, 8, 8), PreviewKindImage, "image/png"},
		{"jpeg", mkJPEG(t, 8, 8), PreviewKindImage, "image/jpeg"},
		{"gif", mkAnimatedGIF(t, 8, 8), PreviewKindImage, "image/gif"},
		{"webp", mkWebP, PreviewKindImage, "image/webp"},
		{"mp4", mkMP4, PreviewKindVideo, "video/mp4"},
		{"utf8 text", []byte("hello preview\n"), PreviewKindText, "text/plain; charset=utf-8"},
		{"empty object", nil, PreviewKindText, "text/plain; charset=utf-8"},
		{"html is not previewable text", []byte("<html><body><script>1</script></body></html>"), PreviewKindOther, ""},
		{"binary junk", []byte{0x00, 0x01, 0x02, 0x03, 0x7f, 0x00}, PreviewKindOther, ""},
	}
	for _, c := range cases {
		kind, mime, err := e.Classify(context.Background(), srcOf(c.data))
		if err != nil {
			t.Fatalf("%s: classify: %v", c.name, err)
		}
		if kind != c.kind || mime != c.mime {
			t.Fatalf("%s: classify = (%s, %q), want (%s, %q)", c.name, kind, mime, c.kind, c.mime)
		}
	}
	// A read failure is an error, never a guessed class.
	broken := PreviewSource{Size: 100, ReadAt: func([]byte, int64) (int, error) {
		return 0, context.DeadlineExceeded
	}}
	if _, _, err := e.Classify(context.Background(), broken); err == nil {
		t.Fatal("classify over a broken source must fail, not guess")
	}
}

// --- thumbnails -----------------------------------------------------------------

func decodePNGDims(t *testing.T, data []byte) (int, int) {
	t.Helper()
	img, err := png.Decode(bytes.NewReader(data))
	if err != nil {
		t.Fatalf("thumbnail is not a decodable PNG: %v", err)
	}
	b := img.Bounds()
	return b.Dx(), b.Dy()
}

func TestThumbnailScalesLargeImageIntoBoundingBox(t *testing.T) {
	e := newEngine(t, PreviewConfig{})
	out, err := e.Thumbnail(context.Background(), srcOf(mkPNG(t, 800, 600)))
	if err != nil {
		t.Fatalf("thumbnail: %v", err)
	}
	w, h := decodePNGDims(t, out)
	if w != DefaultThumbnailEdge || h != 600*DefaultThumbnailEdge/800 {
		t.Fatalf("thumbnail dims = %dx%d, want %dx192", w, h, DefaultThumbnailEdge)
	}
}

func TestThumbnailJPEGSource(t *testing.T) {
	e := newEngine(t, PreviewConfig{})
	out, err := e.Thumbnail(context.Background(), srcOf(mkJPEG(t, 400, 200)))
	if err != nil {
		t.Fatalf("thumbnail(jpeg): %v", err)
	}
	if w, h := decodePNGDims(t, out); w != DefaultThumbnailEdge || h != 128 {
		t.Fatalf("thumbnail(jpeg) dims = %dx%d, want 256x128 (2:1 aspect kept)", w, h)
	}
}

func TestThumbnailGIFFirstFrame(t *testing.T) {
	e := newEngine(t, PreviewConfig{})
	out, err := e.Thumbnail(context.Background(), srcOf(mkAnimatedGIF(t, 64, 64)))
	if err != nil {
		t.Fatalf("thumbnail(gif): %v", err)
	}
	if w, h := decodePNGDims(t, out); w != 64 || h != 64 {
		t.Fatalf("thumbnail(gif) dims = %dx%d, want 64x64 (within the box: pass-through)", w, h)
	}
}

func TestThumbnailSourceSizeBudgetRefused(t *testing.T) {
	e := newEngine(t, PreviewConfig{MaxThumbnailSourceBytes: 8})
	data := mkPNG(t, 32, 32)
	_, err := e.Thumbnail(context.Background(), srcOf(data))
	if !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("oversize source = %v, want PAYLOAD_TOO_LARGE", err)
	}
}

// TestThumbnailResamplePixelBaseline:重采样像素基线(naslo-id78 画质
// 改判:手写 box 均值 → x/image/draw CatmullRom;既有钉测只钉尺寸,
// 本测补钉像素语义——线性渐变 4× 下采样后 CatmullRom 是近似线性插值,
// 采样点值随源坐标单调,角点随源渐变;不透明源全图 alpha=255;
// 半透明硬边不产生光晕溢出[预乘核,环形过冲被 clamp 在源值邻域])。
// 基线重录理由:显式画质改判(票面;修前红不适用,非 bug 修复)。
func TestThumbnailResamplePixelBaseline(t *testing.T) {
	// 长边入 256 盒:800×400 → 256×128(3.125× 下采样),R/G 通道是
	// x/y 线性渐变。
	src := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			src.SetRGBA(x, y, color.RGBA{R: uint8(x / 4), G: uint8(y / 2), B: 0x40, A: 0xff})
		}
	}
	out := resize(src, 256)
	rgba, ok := out.(*image.RGBA)
	if !ok {
		t.Fatalf("resample output = %T, want *image.RGBA", out)
	}
	b := rgba.Bounds()
	if b.Dx() != 256 || b.Dy() != 128 {
		t.Fatalf("resample dims = %dx%d, want 256x128", b.Dx(), b.Dy())
	}
	sample := func(x, y int) color.RGBA {
		return rgba.RGBAAt(b.Min.X+x, b.Min.Y+y)
	}
	// CatmullRom 是插值核:线性渐变经 3.125× 缩小,输出随源坐标近似
	// 线性,采样点值与映射坐标期望差在核纹波容差内(实测纹波 ≤2 级)。
	for _, c := range []struct{ x, y int }{{1, 1}, {128, 64}, {254, 126}} {
		got := sample(c.x, c.y)
		// 目标像素中心对应的源 x:srcX=(c.x+0.5)*800/256,want=srcX/4。
		want := ((c.x*2 + 1) * 800 / 256 / 2) / 4
		if int(got.R) < want-3 || int(got.R) > want+3 {
			t.Errorf("pixel(%d,%d).R = %d, want %d±3 (linear ramp through CatmullRom)", c.x, c.y, got.R, want)
		}
		if got.A != 0xff {
			t.Errorf("pixel(%d,%d).A = %d, want 255 (opaque source stays opaque)", c.x, c.y, got.A)
		}
	}
	// 单调性:左 < 中 < 右(R 渐变不被核过冲翻转)。
	if !(sample(20, 64).R < sample(128, 64).R && sample(128, 64).R < sample(236, 64).R) {
		t.Errorf("ramp not monotone: %d %d %d", sample(20, 64).R, sample(128, 64).R, sample(236, 64).R)
	}

	// 半透明硬边:左半 alpha=64、右半 alpha=255 的源,边上输出落在两值
	// 之间(预乘核的平滑过渡),且不出 0/255 端点溢出。
	half := image.NewRGBA(image.Rect(0, 0, 800, 400))
	for y := 0; y < 400; y++ {
		for x := 0; x < 800; x++ {
			a := uint8(64)
			if x >= 400 {
				a = 255
			}
			half.SetRGBA(x, y, color.RGBA{R: 0x80, G: 0x80, B: 0x80, A: a})
		}
	}
	hout := resize(half, 256)
	hrgba := hout.(*image.RGBA)
	mid := hrgba.RGBAAt(hrgba.Bounds().Min.X+128, hrgba.Bounds().Min.Y+64)
	if mid.A <= 64 || mid.A >= 255 {
		t.Errorf("hard alpha edge mid = %d, want strictly between 64 and 255 (smooth kernel, no halo clamp)", mid.A)
	}
}

// TestThumbnailLargeImageEncodingBudget:大图下采样编码预算钉测
// (naslo-id78 验收②)——产品预算 DefaultGenerateTimeout(10s)内,
// 12MP 源(缺省 MaxDecodePixels 内)完整走解码→CatmullRom→PNG 编码。
// 实测基线 ~0.5s(本宿主),20 倍余量;重采样劣化超阈在此变红。
func TestThumbnailLargeImageEncodingBudget(t *testing.T) {
	skipCPUBudgetOnRace(t) // -race 插桩下预算不可评估,让位理由见 racebudget_on_test.go
	e := newEngine(t, PreviewConfig{})
	done := make(chan error, 1)
	go func() {
		_, err := e.Thumbnail(context.Background(), srcOf(mkPNG(t, 4000, 3000)))
		done <- err
	}()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("12MP thumbnail: %v", err)
		}
	case <-time.After(DefaultGenerateTimeout):
		t.Fatal("12MP thumbnail exceeded DefaultGenerateTimeout (resample budget regression)")
	}
}

// The declared-pixels gate runs BEFORE any full decode: a valid header
// over budget is PAYLOAD_TOO_LARGE even when the body could never decode
// (the budget refusal must not depend on the body's validity).
func TestThumbnailDeclaredPixelsGateBeforeDecode(t *testing.T) {
	e := newEngine(t, PreviewConfig{MaxDecodePixels: 4})
	// Full 8x8 IHDR header, body truncated after it: the header alone
	// declares 64 pixels (> 4 budget).
	over := append([]byte{}, mkPNG(t, 8, 8)[:33]...)
	if _, err := e.Thumbnail(context.Background(), srcOf(over)); !errs.Is(err, errs.CodePayloadTooLarge) {
		t.Fatalf("declared-pixels over budget = %v, want PAYLOAD_TOO_LARGE", err)
	}
	// Same bytes with a generous budget: the decode failure surfaces honestly
	// as UNSUPPORTED (the gate order is pinned by the two refusals being
	// different codes for the same bytes).
	loose := newEngine(t, PreviewConfig{})
	if _, err := loose.Thumbnail(context.Background(), srcOf(over)); !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("same bytes with budget = %v, want UNSUPPORTED (corrupt body)", err)
	}
}

func TestThumbnailUndecodableImageFormatRefused(t *testing.T) {
	e := newEngine(t, PreviewConfig{})
	// A webp image is a servable preview but NOT a server-decodable
	// thumbnail: honest UNSUPPORTED, never a placeholder.
	_, err := e.Thumbnail(context.Background(), srcOf(mkWebP))
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("webp thumbnail = %v, want UNSUPPORTED", err)
	}
}

func TestThumbnailBusyRefusalWhenBudgetFull(t *testing.T) {
	e := newEngine(t, PreviewConfig{MaxConcurrent: 1})
	// Occupy the single slot: the next generation refuses with SERVER_BUSY
	// (no queuing, no blind retry — content.Service busy 闸同款).
	e.slots <- struct{}{}
	defer func() { <-e.slots }()
	done := make(chan error, 1)
	go func() {
		_, err := e.Thumbnail(context.Background(), srcOf(mkPNG(t, 16, 16)))
		done <- err
	}()
	select {
	case err := <-done:
		if !errs.Is(err, errs.CodeServerBusy) {
			t.Fatalf("busy thumbnail = %v, want SERVER_BUSY", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("busy thumbnail blocked instead of refusing (queuing is not the contract)")
	}
}

func TestThumbnailTimeoutRefusal(t *testing.T) {
	// A negative budget is a construction refusal, never a silent default.
	if _, err := NewPreviewEngine(PreviewConfig{GenerateTimeout: -1}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("negative timeout accepted: %v", err)
	}
	e := newEngine(t, PreviewConfig{GenerateTimeout: time.Nanosecond})
	_, err := e.Thumbnail(context.Background(), srcOf(mkPNG(t, 64, 64)))
	if !errs.Is(err, errs.CodeTimeout) {
		t.Fatalf("expired budget = %v, want TIMEOUT", err)
	}
}

// --- text samples ----------------------------------------------------------------

func TestTextSampleBoundedAndRuneAligned(t *testing.T) {
	// The boundary lands mid-rune: the sample trims back to a valid rune
	// edge and never exceeds the budget.
	unit := strings.Repeat("汉", 100) // 3 bytes each
	cfg := PreviewConfig{MaxTextSampleBytes: 100}
	e := newEngine(t, cfg)
	sample, err := e.TextSample(context.Background(), PreviewSource{
		Size: int64(len(unit)), ReadAt: func(p []byte, off int64) (int, error) {
			n := copy(p, unit[off:])
			return n, nil
		},
	})
	if err != nil {
		t.Fatalf("text sample: %v", err)
	}
	if len(sample) > cfg.MaxTextSampleBytes {
		t.Fatalf("sample exceeds budget: %d", len(sample))
	}
	if !utf8.Valid(sample) {
		t.Fatal("sample is not valid UTF-8 (torn rune leaked)")
	}
	if !strings.HasPrefix(unit, string(sample)) {
		t.Fatal("sample is not the head of the content")
	}
	if len(sample)%3 != 0 {
		t.Fatalf("sample cut a rune: %d bytes", len(sample))
	}
}

func TestTextSampleShortAndEmpty(t *testing.T) {
	e := newEngine(t, PreviewConfig{})
	sample, err := e.TextSample(context.Background(), srcOf([]byte("小文件")))
	if err != nil {
		t.Fatalf("short sample: %v", err)
	}
	if string(sample) != "小文件" {
		t.Fatalf("short sample = %q", sample)
	}
	empty, err := e.TextSample(context.Background(), PreviewSource{Size: 0, ReadAt: func([]byte, int64) (int, error) {
		return 0, io.EOF
	}})
	if err != nil || len(empty) != 0 {
		t.Fatalf("empty sample = %q, %v", empty, err)
	}
}

// --- EXIF orientation(naslo-1j6ot)-------------------------------------------------

// exifTIFF builds a minimal TIFF stream: 8-byte header (II/MM magic, 42,
// IFD0 at offset 8) + IFD0 with a single Orientation entry (tag 0x0112,
// SHORT, count 1, inline value) + null next-IFD pointer.
func exifTIFF(t *testing.T, byteOrder string, orientation uint16) []byte {
	t.Helper()
	var b []byte
	switch byteOrder {
	case "II":
		b = []byte{
			'I', 'I', 0x2A, 0x00,
			0x08, 0x00, 0x00, 0x00,
			0x01, 0x00,
			0x12, 0x01, 0x03, 0x00, 0x01, 0x00, 0x00, 0x00,
			byte(orientation), byte(orientation >> 8), 0x00, 0x00,
			0x00, 0x00, 0x00, 0x00,
		}
	case "MM":
		b = []byte{
			'M', 'M', 0x00, 0x2A,
			0x00, 0x00, 0x00, 0x08,
			0x00, 0x01,
			0x01, 0x12, 0x00, 0x03, 0x00, 0x00, 0x00, 0x01,
			0x00, byte(orientation), 0x00, 0x00,
			0x00, 0x00, 0x00, 0x00,
		}
	default:
		t.Fatalf("bad TIFF byte order %q", byteOrder)
	}
	return b
}

// withEXIFApp1 splices an APP1 segment carrying "Exif\0\0" + tiff right
// after the JPEG SOI (where real cameras write EXIF).
func withEXIFApp1(jpeg, tiff []byte) []byte {
	payload := append([]byte("Exif\x00\x00"), tiff...)
	n := len(payload) + 2
	seg := []byte{0xFF, 0xE1, byte(n >> 8), byte(n)}
	out := make([]byte, 0, len(jpeg)+len(seg)+len(payload))
	out = append(out, jpeg[:2]...)
	out = append(out, seg...)
	out = append(out, payload...)
	return append(out, jpeg[2:]...)
}

func withEXIFOrientation(t *testing.T, jpeg []byte, byteOrder string, orientation uint16) []byte {
	t.Helper()
	return withEXIFApp1(jpeg, exifTIFF(t, byteOrder, orientation))
}

func TestThumbnailJPEGAppliesEXIFOrientation(t *testing.T) {
	e := newEngine(t, PreviewConfig{})
	// 400x200 横躺存储 + orientation=6(旋转 90°CW 才正):浏览器渲染
	// <img> 应用方向,原图竖着显示;缩略图必须同向 —— 长边方向翻转,
	// 128x256,而不是按存储像素的 256x128。
	src := withEXIFOrientation(t, mkJPEG(t, 400, 200), "II", 6)
	out, err := e.Thumbnail(context.Background(), srcOf(src))
	if err != nil {
		t.Fatalf("thumbnail(jpeg exif o=6): %v", err)
	}
	if w, h := decodePNGDims(t, out); w != 128 || h != DefaultThumbnailEdge {
		t.Fatalf("thumbnail(jpeg exif o=6) dims = %dx%d, want 128x256 (display orientation, stored 400x200)", w, h)
	}
}

func TestThumbnailJPEGOrientationBigEndianRotateCCW(t *testing.T) {
	// MM 字节序(TIFF 大端)+ orientation=8(旋转 90° CCW):同为长边
	// 方向翻转面,大端解析路径同 II 面一致。
	e := newEngine(t, PreviewConfig{})
	src := withEXIFOrientation(t, mkJPEG(t, 400, 200), "MM", 8)
	out, err := e.Thumbnail(context.Background(), srcOf(src))
	if err != nil {
		t.Fatalf("thumbnail(jpeg exif MM o=8): %v", err)
	}
	if w, h := decodePNGDims(t, out); w != 128 || h != DefaultThumbnailEdge {
		t.Fatalf("thumbnail(jpeg exif MM o=8) dims = %dx%d, want 128x256", w, h)
	}
}

func TestThumbnailJPEGInBoxOrientation(t *testing.T) {
	// 盒内直通路径(resize 原样返回解码原对象)也要应用方向;解码产物是
	// YCbCr,方向变换走 At/Set 通用面。100x50 o=6 → 50x100。
	e := newEngine(t, PreviewConfig{})
	src := withEXIFOrientation(t, mkJPEG(t, 100, 50), "II", 6)
	out, err := e.Thumbnail(context.Background(), srcOf(src))
	if err != nil {
		t.Fatalf("thumbnail(jpeg in-box exif o=6): %v", err)
	}
	if w, h := decodePNGDims(t, out); w != 50 || h != 100 {
		t.Fatalf("thumbnail(jpeg in-box exif o=6) dims = %dx%d, want 50x100", w, h)
	}
}

func TestThumbnailJPEGMalformedEXIFIgnored(t *testing.T) {
	// 畸形 EXIF 诚实忽略:任一语义损坏都答无方向,缩略图照常生成,按
	// 存储像素出图(不旋转、不失败)。容器级损坏(段长度撒谎)属于
	// corrupt JPEG,走既有 UNSUPPORTED 面,不在本表。
	e := newEngine(t, PreviewConfig{})
	base := mkJPEG(t, 400, 200)
	zeros := make([]byte, 26)
	badMagic := append([]byte("XX"), exifTIFF(t, "II", 6)[2:]...)
	badType := func() []byte {
		b := exifTIFF(t, "II", 6)
		b[12] = 0x04 // 第一个 entry 的类型字段 SHORT(3) → LONG(4):不合 EXIF
		return b
	}()
	overflowedIFD := func() []byte {
		b := exifTIFF(t, "II", 6)
		b[8] = 0x02 // 声称 2 个 entry,实际只有 1 个的体量
		return b
	}()
	for name, data := range map[string][]byte{
		"garbage TIFF body":  withEXIFApp1(base, zeros),
		"unknown byte order": withEXIFApp1(base, badMagic),
		"orientation 0":      withEXIFOrientation(t, base, "II", 0),
		"orientation 9":      withEXIFOrientation(t, base, "II", 9),
		"non-SHORT tag type": withEXIFApp1(base, badType),
		"IFD overflows body": withEXIFApp1(base, overflowedIFD),
	} {
		out, err := e.Thumbnail(context.Background(), srcOf(data))
		if err != nil {
			t.Fatalf("%s: malformed EXIF must not fail the thumbnail: %v", name, err)
		}
		if w, h := decodePNGDims(t, out); w != DefaultThumbnailEdge || h != 128 {
			t.Fatalf("%s: dims = %dx%d, want 256x128 (no orientation applied)", name, w, h)
		}
	}
}

// TestApplyOrientationAllEight:方向变换面逐值钉死。存储 3×2(A B C /
// D E F,六像素全异,任意翻折/旋转都可区分),按 EXIF R98 期望表核对
// 输出网格与宽高互换(5..8)。
func TestApplyOrientationAllEight(t *testing.T) {
	cells := []color.RGBA{
		{0xA0, 0x00, 0x00, 0xff}, {0xB0, 0x00, 0x00, 0xff}, {0xC0, 0x00, 0x00, 0xff},
		{0xD0, 0x00, 0x00, 0xff}, {0xE0, 0x00, 0x00, 0xff}, {0xF0, 0x00, 0x00, 0xff},
	}
	letters := "ABCDEF"
	src := image.NewRGBA(image.Rect(0, 0, 3, 2))
	for i, c := range cells {
		src.SetRGBA(i%3, i/3, c)
	}
	letter := func(img image.Image, x, y int) byte {
		r, g, b, a := img.At(x, y).RGBA()
		for i, c := range cells {
			cr, cg, cb, ca := c.RGBA()
			if r == cr && g == cg && b == cb && a == ca {
				return letters[i]
			}
		}
		return '?'
	}
	want := map[uint16]struct {
		w, h int
		grid string
	}{
		1: {3, 2, "ABC/DEF"},
		2: {3, 2, "CBA/FED"},
		3: {3, 2, "FED/CBA"},
		4: {3, 2, "DEF/ABC"},
		5: {2, 3, "AD/BE/CF"},
		6: {2, 3, "DA/EB/FC"},
		7: {2, 3, "FC/EB/DA"},
		8: {2, 3, "CF/BE/AD"},
	}
	for o, tc := range want {
		got := applyOrientation(src, o)
		b := got.Bounds()
		if b.Dx() != tc.w || b.Dy() != tc.h {
			t.Fatalf("orientation %d dims = %dx%d, want %dx%d", o, b.Dx(), b.Dy(), tc.w, tc.h)
		}
		var sb strings.Builder
		for y := 0; y < tc.h; y++ {
			if y > 0 {
				sb.WriteByte('/')
			}
			for x := 0; x < tc.w; x++ {
				sb.WriteByte(letter(got, x, y))
			}
		}
		if sb.String() != tc.grid {
			t.Fatalf("orientation %d grid = %s, want %s", o, sb.String(), tc.grid)
		}
	}
	// 越界/未知方向值:原样返回,不变换。
	if applyOrientation(src, 0) != src || applyOrientation(src, 9) != src {
		t.Fatal("unknown orientation value must answer the source unchanged")
	}
}

// TestJPEGOrientationParseEdges:APP1/TIFF 解析面逐例钉死(管线面已由
// Thumbnail 各测覆盖,本测钉解析器的取值与弃值边界)。
func TestJPEGOrientationParseEdges(t *testing.T) {
	base := mkJPEG(t, 8, 8)
	if got := jpegOrientation(base); got != 0 {
		t.Fatalf("plain jpeg orientation = %d, want 0 (no EXIF segment)", got)
	}
	for _, bo := range []string{"II", "MM"} {
		if got := jpegOrientation(withEXIFOrientation(t, base, bo, 6)); got != 6 {
			t.Fatalf("orientation(%s o=6) = %d, want 6", bo, got)
		}
	}
	// 值越界视同无方向。
	for _, o := range []uint16{0, 9} {
		if got := jpegOrientation(withEXIFOrientation(t, base, "II", o)); got != 0 {
			t.Fatalf("orientation(o=%d) = %d, want 0 (out of range)", o, got)
		}
	}
	// APP1 存在但不是 EXIF 签名(XMP 等):跳过继续找,找不到答 0。
	n := len("XMP\x00junk") + 2
	nonExif := append([]byte{}, base[:2]...)
	nonExif = append(nonExif, 0xFF, 0xE1, byte(n>>8), byte(n))
	nonExif = append(nonExif, "XMP\x00junk"...)
	nonExif = append(nonExif, base[2:]...)
	if got := jpegOrientation(nonExif); got != 0 {
		t.Fatalf("non-EXIF APP1 orientation = %d, want 0", got)
	}
	// 结构残缺一律 0,绝不 panic:截断的 SOI、越界的段长度。
	for name, data := range map[string][]byte{
		"truncated head": {0xFF, 0xD8, 0x00},
		"not a jpeg":     []byte("plain text"),
		"segment length lies": func() []byte {
			b := withEXIFApp1(base, exifTIFF(t, "II", 6))
			b[4] = 0xFF // APP1 长度字段谎报越界
			return b
		}(),
		"empty": nil,
	} {
		if got := jpegOrientation(data); got != 0 {
			t.Fatalf("%s: orientation = %d, want 0 (malformed structure)", name, got)
		}
	}
}

// --- capabilities ------------------------------------------------------------------

func TestCapabilitiesReport(t *testing.T) {
	// 本构建缺省:视频无探测缝 → 如实 false(前端不显示视频入口)。
	def := newEngine(t, PreviewConfig{}).Capabilities()
	if !def.ImagePreview || !def.TextPreview || !def.ImageThumbnail {
		t.Fatalf("static capabilities missing: %+v", def)
	}
	if def.VideoPreview {
		t.Fatal("video preview must be false without a capability seam (诚实降级)")
	}
	if def.MaxPreviewBytes != DefaultMaxPreviewBytes ||
		def.MaxTextSampleBytes != DefaultMaxTextSampleBytes ||
		def.MaxThumbnailSourceBytes != DefaultMaxThumbnailSourceBytes {
		t.Fatalf("capability limits did not echo the enforced budgets: %+v", def)
	}
	// The seam lands as a config bit: same domain, same wire, flipped answer.
	on := newEngine(t, PreviewConfig{VideoPreview: true}).Capabilities()
	if !on.VideoPreview {
		t.Fatal("VideoPreview config bit did not flip the capability report")
	}
}
