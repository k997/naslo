package content

// orientation.go — JPEG EXIF orientation 的缩略图应用面(naslo-1j6ot)。
//
// stdlib image.Decode 不读不应用 EXIF orientation 标签;现代浏览器渲染
// <img> 却应用它 —— 同一张竖拍 JPEG,/files/read 原图在浏览器竖直显示
// 而 /files/thumbnail 横躺,两个面朝向不一致。本文件只补 JPEG 缩略图面:
// 解析 JPEG APP1 "Exif\0\0" 段的 TIFF IFD0 Orientation tag(0x0112),
// 在缩略图重采样之后做纯内存像素变换。预览字节流转发面绝不动(浏览器
// 已自行应用方向);png/gif/webp 无 EXIF 面,不受影响。变换不落盘,
// 符合「派生内容不按需重建之外零持久」的既有裁决。
//
// 应用点在 resize 之后:变换体量 ≤ ThumbnailEdge² 像素,不新增全尺寸
// 缓冲;方向变换是纯像素重排(坐标双射),与重采样可交换(核是可分离
// 的,"先旋再缩"与"先缩再旋"同尺寸同语义),先缩后旋只是省内存。
//
// 解析纪律(诚实降级,拒绝 fail-open):SOI/段链/TIFF/IFD 任一结构异常、
// 字节序未知、tag 类型非 SHORT、方向值越界(不在 1..8)一律答 0 = 无
// 方向 —— 畸形 EXIF 诚实忽略,缩略图绝不因 EXIF 失败。不引第三方 EXIF
// 库(许可面纪律):APP1/TIFF 解析面小(本文件),超界即弃。

import "image"

// exifOrientationTag is the TIFF IFD0 Orientation tag (EXIF R98).
const exifOrientationTag = 0x0112

// jpegOrientation walks the JPEG segment chain for the first APP1
// "Exif\0\0" segment and answers its IFD0 Orientation value (1..8), or
// 0 = 无可用方向(无段、无标签、畸形,一视同仁)。
func jpegOrientation(data []byte) uint16 {
	if len(data) < 4 || data[0] != 0xFF || data[1] != 0xD8 {
		return 0
	}
	pos := 2
	for len(data)-pos >= 4 {
		if data[pos] != 0xFF {
			return 0 // 段失步:链不可走,视同无方向
		}
		marker := data[pos+1]
		if marker == 0xFF {
			pos++ // 段间填充字节
			continue
		}
		if marker == 0xD8 || marker == 0x01 || (marker >= 0xD0 && marker <= 0xD7) {
			pos += 2 // 无长度字段的独立标记(TEM/SOI/RSTn)
			continue
		}
		if marker == 0xDA {
			return 0 // SOS:像素数据开始,EXIF 必须出现在这之前
		}
		segLen := int(data[pos+2])<<8 | int(data[pos+3])
		if segLen < 2 || pos+2+segLen > len(data) {
			return 0 // 段长度越界:结构畸形,视同无方向
		}
		if marker == 0xE1 && segLen >= 8 && string(data[pos+4:pos+10]) == "Exif\x00\x00" {
			return tiffOrientation(data[pos+10 : pos+2+segLen])
		}
		pos += 2 + segLen
	}
	return 0
}

// tiffOrientation reads the Orientation tag out of a TIFF stream (the APP1
// payload after "Exif\0\0"): II/MM 字节序 → IFD0 → tag 0x0112 的 SHORT
// 内联值。SHORT 是 EXIF 规定的唯一合法类型,非 SHORT 单值不合规范,视同
// 无方向;值越界(不在 1..8)同样视同无方向。
func tiffOrientation(b []byte) uint16 {
	if len(b) < 8 {
		return 0
	}
	var be bool
	switch string(b[0:2]) {
	case "II":
	case "MM":
		be = true
	default:
		return 0
	}
	// 偏移量统一按 uint64 读取:文件长度先验上界 32 MiB,但 32 位平台的
	// int 算术装不下任意 u32 字段值,全部先无符号核对再收敛回 int。
	get16 := func(off int) uint64 {
		if be {
			return uint64(b[off])<<8 | uint64(b[off+1])
		}
		return uint64(b[off]) | uint64(b[off+1])<<8
	}
	get32 := func(off int) uint64 {
		if be {
			return uint64(b[off])<<24 | uint64(b[off+1])<<16 |
				uint64(b[off+2])<<8 | uint64(b[off+3])
		}
		return uint64(b[off]) | uint64(b[off+1])<<8 |
			uint64(b[off+2])<<16 | uint64(b[off+3])<<24
	}
	if get16(2) != 42 {
		return 0
	}
	ifd0 := get32(4)
	if ifd0 < 8 || ifd0+2 > uint64(len(b)) {
		return 0
	}
	end := ifd0 + 2 + 12*get16(int(ifd0)) // IFD0 表末(含越界核对)
	if end > uint64(len(b)) {
		return 0
	}
	for e := ifd0 + 2; e+12 <= end; e += 12 {
		if get16(int(e)) != exifOrientationTag {
			continue
		}
		if get16(int(e)+2) != 3 || get32(int(e)+4) != 1 {
			return 0 // 非 SHORT 单值:不合 EXIF,视同无方向
		}
		v := uint16(get16(int(e) + 8)) // SHORT 值内联在 value 字段前 2 字节
		if v >= 1 && v <= 8 {
			return v
		}
		return 0
	}
	return 0
}

// applyOrientation rearranges src into its EXIF display orientation and
// answers a fresh RGBA; values outside 2..8 answer src unchanged. 方向表
// (EXIF R98「存储像素如何摆放才正确」):
//
//	2 mirror horizontal · 3 rotate 180 · 4 mirror vertical
//	5 transpose(主对角)· 6 rotate 90 CW · 7 transverse(反对角)
//	8 rotate 90 CCW
//
// 5..8 的显示宽高与存储互换。
func applyOrientation(src image.Image, orientation uint16) image.Image {
	if orientation < 2 || orientation > 8 {
		return src
	}
	b := src.Bounds()
	w, h := b.Dx(), b.Dy()
	dw, dh := w, h
	if orientation >= 5 {
		dw, dh = h, w
	}
	dst := image.NewRGBA(image.Rect(0, 0, dw, dh))
	for y := 0; y < dh; y++ {
		for x := 0; x < dw; x++ {
			sx, sy := orientedSource(orientation, x, y, w, h)
			dst.Set(x, y, src.At(b.Min.X+sx, b.Min.Y+sy))
		}
	}
	return dst
}

// orientedSource answers the stored pixel that displays at (dx, dy) under
// EXIF orientation o(存储宽高 w×h;o≥5 时显示宽高为 h×w)。
func orientedSource(o uint16, dx, dy, w, h int) (int, int) {
	switch o {
	case 2: // mirror horizontal
		return w - 1 - dx, dy
	case 3: // rotate 180
		return w - 1 - dx, h - 1 - dy
	case 4: // mirror vertical
		return dx, h - 1 - dy
	case 5: // transpose(沿主对角翻折)
		return dy, dx
	case 6: // rotate 90 CW
		return dy, h - 1 - dx
	case 7: // transverse(沿反对角翻折)
		return w - 1 - dy, h - 1 - dx
	case 8: // rotate 90 CCW
		return w - 1 - dy, dx
	default:
		return dx, dy
	}
}
