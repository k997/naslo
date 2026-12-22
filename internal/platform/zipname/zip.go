// Package zipname 是 zip 条目名的编码检测/解码/建议层(naslo-k57p;
// architecture.md §6.2 归档解压写面的解码建议层)。
//
// 提取来源(Apache License 2.0, Copyright 2018 File Browser contributors):
// gtsteffaniak/filebrowser backend/internal/archiveencoding/zip.go,钉定
// commit 4bf1ba312ad0b78fa1c72639988cb3661a6494c2。许可证全文见上游仓库
// LICENSE(https://www.apache.org/licenses/LICENSE-2.0);本仓登记见
// THIRD_PARTY_NOTICES.md。相对上游的修改(其余逻辑与注释逐字保留):
//   - 包名 archiveencoding → zipname,落位 internal/platform/zipname
//     (纯解码格式能力,零域依赖,与 faccess/hw 等 platform 包同族);
//   - 新增 DecodeName:单条目按选定编码解码——files 域 extract.go 两段式
//     (预检/落地)需要逐条目复用同一解码,而非上游面向交互选择的
//     DecodeNames 一次性接口;
//   - 新增 Supported 判定(extract.go 的建议层对未知编码名的防御)。
//
// 语义要点(上游设计,与上游测试一起钉死):
//   - UTF-8 flag(0x800)优先;其次经 CRC 校验的 Info-ZIP Unicode Path
//     extra 字段(0x7075)——显式 Unicode 元数据永远压过回退编码猜测;
//   - 无元数据时按 7 编码候选(utf-8/cp932/gb18030/big5/euc-kr/cp437/
//     windows-1252)整包检测:任一条目解码失败(或解出 RuneError)即
//     该候选出局;有效 UTF-8 直接建议 utf-8;遗留编码按文字证据(假名
//     证日语、谚文证韩语;汉字不区分中日简繁,不作证据)计分,得分
//     ≥3 且无并列才给建议——否则建议为空(歧义,交由显式选择/按原文
//     字节处理,绝不凭低置信猜测改写名字);
//   - EUC-KR 的 CP949 扩展字节(含 cp932 假名对)不作韩语证据——
//     无关遗留字节在 CP949 下常解出谚文,属假证据。
//
// 本包是纯解码层:它只回答"这批字节按什么编码读、读出来是什么",
// 不做路径清洗(字节精确清洗与逃逸拒绝是 files 域 extract.go 的纪律,
// 永远在本层之后独立执行)。
package zipname

import (
	"archive/zip"
	"encoding/binary"
	"errors"
	"fmt"
	"hash/crc32"
	"strings"
	"unicode"
	"unicode/utf8"

	"golang.org/x/text/encoding"
	"golang.org/x/text/encoding/charmap"
	"golang.org/x/text/encoding/japanese"
	"golang.org/x/text/encoding/korean"
	"golang.org/x/text/encoding/simplifiedchinese"
	"golang.org/x/text/encoding/traditionalchinese"
)

// ErrEncoding indicates a filename encoding that needs a different user selection.
var ErrEncoding = errors.New("invalid ZIP filename encoding")

type codec struct {
	name     string
	encoding encoding.Encoding
}

var codecs = []codec{
	{"utf-8", nil},
	{"cp932", japanese.ShiftJIS},
	{"gb18030", simplifiedchinese.GB18030},
	{"big5", traditionalchinese.Big5},
	{"euc-kr", korean.EUCKR},
	{"cp437", charmap.CodePage437},
	{"windows-1252", charmap.Windows1252},
}

// Supported reports whether charset names a codec this package can decode with.
func Supported(charset string) bool {
	for _, c := range codecs {
		if c.name == charset {
			return true
		}
	}
	return false
}

// DecodeName answers one entry's decoded name under the chosen charset.
// charset must name a known codec (Supported): "" and unknown names are
// refused — the no-suggestion pass-through decision belongs to the caller,
// never to a silent default here. Explicit Unicode metadata (UTF-8 flag,
// CRC-verified Unicode Path field) always wins over the selected codec.
func DecodeName(f *zip.File, charset string) (string, error) {
	for _, c := range codecs {
		if c.name == charset {
			return decode(f, c)
		}
	}
	return "", fmt.Errorf("%w: unsupported encoding %s", ErrEncoding, charset)
}

// Candidate contains a bounded preview, decoded exactly as during extraction.
type Candidate struct {
	Encoding string   `json:"encoding"`
	Names    []string `json:"names"`
}

// Preview describes compatible encodings. An empty suggestion requires a choice;
// a heuristic suggestion is never a guarantee that the names are correct.
type Preview struct {
	Suggested  string      `json:"suggested"`
	Candidates []Candidate `json:"candidates"`
}

// unicodeName prefers the UTF-8 flag, then a verified Info-ZIP Unicode Path field.
// A Unicode Path field is usable only when its version and original-name CRC match.
func unicodeName(f *zip.File) (string, bool) {
	if f.Flags&0x800 != 0 {
		return f.Name, true
	}
	extra := f.Extra
	for len(extra) >= 4 {
		tag := binary.LittleEndian.Uint16(extra)
		size := int(binary.LittleEndian.Uint16(extra[2:]))
		extra = extra[4:]
		if size > len(extra) {
			break
		}
		field := extra[:size]
		extra = extra[size:]
		if tag == 0x7075 && len(field) > 5 && field[0] == 1 &&
			binary.LittleEndian.Uint32(field[1:5]) == crc32.ChecksumIEEE([]byte(f.Name)) && utf8.Valid(field[5:]) {
			return string(field[5:]), true
		}
	}
	return "", false
}

func decode(f *zip.File, c codec) (string, error) {
	name, declared := unicodeName(f)
	if !declared {
		name = f.Name
		if c.encoding != nil {
			var err error
			name, err = c.encoding.NewDecoder().String(name)
			if err != nil || strings.ContainsRune(name, utf8.RuneError) {
				return "", fmt.Errorf("%w: cannot decode filename as %s", ErrEncoding, c.name)
			}
		}
	}
	if !utf8.ValidString(name) || strings.ContainsRune(name, 0) {
		return "", fmt.Errorf("%w: invalid filename for %s", ErrEncoding, c.name)
	}
	return name, nil
}

// Inspect considers all entry names without decompressing file contents. Candidate
// previews prefer names lacking Unicode metadata so that users can compare them.
func Inspect(files []*zip.File) Preview {
	result := Preview{Candidates: []Candidate{}}
	bestScore, tied := 0, false
	for _, c := range codecs {
		candidate := Candidate{Encoding: c.name, Names: []string{}}
		fallback := []string{}
		score, valid := 0, true
		for _, f := range files {
			name, err := decode(f, c)
			if err != nil {
				valid = false
				break
			}
			if len(fallback) < 5 {
				fallback = append(fallback, name)
			}
			if _, declared := unicodeName(f); !declared && !isASCII(f.Name) {
				if len(candidate.Names) < 5 {
					candidate.Names = append(candidate.Names, name)
				}
				// The EUC-KR decoder also accepts CP949 extension bytes, including
				// CP932 kana pairs. Do not use those bytes as Korean evidence.
				if c.name != "euc-kr" || isEUCKR(f.Name) {
					score += scriptEvidence(name, c.name)
				}
			}
		}
		if !valid {
			continue
		}
		if len(candidate.Names) == 0 {
			candidate.Names = fallback
		}
		result.Candidates = append(result.Candidates, candidate)
		// Valid UTF-8 (including metadata-backed names) needs no legacy guess.
		if c.name == "utf-8" {
			result.Suggested = c.name
		}
		if score > bestScore {
			bestScore, tied = score, false
			if result.Suggested != "utf-8" {
				result.Suggested = c.name
			}
		} else if score == bestScore && score > 0 {
			tied = true
		}
	}
	if result.Suggested != "utf-8" && (bestScore < 3 || tied) {
		result.Suggested = ""
	}
	return result
}

func isASCII(s string) bool {
	for i := 0; i < len(s); i++ {
		if s[i] >= utf8.RuneSelf {
			return false
		}
	}
	return true
}

// isEUCKR excludes CP949 extension sequences from automatic Korean suggestions.
func isEUCKR(raw string) bool {
	for i := 0; i < len(raw); i++ {
		if raw[i] < utf8.RuneSelf {
			continue
		}
		if raw[i] < 0xa1 || raw[i] > 0xfe || i+1 >= len(raw) || raw[i+1] < 0xa1 || raw[i+1] > 0xfe {
			return false
		}
		i++
	}
	return true
}

// Kana and Hangul give useful script evidence; Han alone does not distinguish
// Japanese, simplified Chinese and traditional Chinese. Half-width kana are not
// evidence: unrelated legacy bytes frequently decode to half-width kana.
func scriptEvidence(name, charset string) int {
	score := 0
	for _, r := range name {
		if charset == "cp932" && r < 0xff00 && (unicode.Is(unicode.Hiragana, r) || unicode.Is(unicode.Katakana, r)) {
			score++
		}
		if charset == "euc-kr" && unicode.Is(unicode.Hangul, r) {
			score++
		}
	}
	return score
}

// DecodeNames resolves the selection once for the entire archive. Explicit
// Unicode metadata always wins over the selected fallback encoding.
func DecodeNames(files []*zip.File, charset string) ([]string, error) {
	if charset == "" {
		charset = Inspect(files).Suggested
		if charset == "" {
			return nil, fmt.Errorf("%w: choose an encoding before extracting", ErrEncoding)
		}
	}
	for _, c := range codecs {
		if c.name != charset {
			continue
		}
		names := make([]string, 0, len(files))
		for _, f := range files {
			name, err := decode(f, c)
			if err != nil {
				return nil, err
			}
			names = append(names, name)
		}
		return names, nil
	}
	return nil, fmt.Errorf("%w: unsupported encoding %s", ErrEncoding, charset)
}
