package managercore

// smbsecret.go — SMB 出射口令的落点形状(naslo-b00r9)。
//
// 出射面的口令 wire 形状是 JSON 字符串,但落点不得是 Go string:string
// 不可变,encoding/json 解进 string 字段的明文拷贝会驻留堆至 GC,清零
// 纪律(文件头「凭据出射安全设计」)对它永远不生效。本文件把口令的
// JSON string token 直接解码成 []byte——全程无 string 中间体,明文的
// 每一份([]byte 落点、请求体 raw)都有属主且都能被清零。
//
// 对照 helper 侧同场景纪律:SMBPasswdPayload.Password 全程 []byte、帧
// clear(raw)、stdin 用后即清(actions_smb_account.go);本文件把 manager
// 的入站解码面收口到同一纪律。

import (
	"fmt"
	"unicode/utf16"
	"unicode/utf8"

	"naslo/internal/errs"
)

// smbSecretBytes 是出射口令的解码落点:自定义 UnmarshalJSON 把 JSON
// string token 逐字解码成字节,不做 string 化。JSON null 解为 nil(空
// 口令),由口令形状边统一拒绝。
type smbSecretBytes []byte

func (s *smbSecretBytes) UnmarshalJSON(token []byte) error {
	if string(token) == "null" {
		*s = nil
		return nil
	}
	pw, err := unquoteJSONStringBytes(token)
	if err != nil {
		return err
	}
	*s = pw
	return nil
}

// unquoteJSONStringBytes 解码一个完整 JSON 字符串 token(含引号)为
// 字节,语义按 RFC 8259:标准单字符转义 + \uXXXX(含合法代理对)。两类
// 形状破损 typed 拒绝,不继承 encoding/json 的 U+FFFD 静默替换:孤代理
// 与无效 UTF-8 原始字节——口令逐字节敏感,静默改写比 typed 拒绝更危险
// (装出来的口令与用户输入的口令不一致,而双方都以为一致)。
func unquoteJSONStringBytes(token []byte) ([]byte, error) {
	reject := func(format string, args ...any) ([]byte, error) {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb accounts: the password is not a valid JSON string: %s", fmt.Sprintf(format, args...)))
	}
	if len(token) < 2 || token[0] != '"' || token[len(token)-1] != '"' {
		return reject("token is not a JSON string")
	}
	body := token[1 : len(token)-1]
	out := make([]byte, 0, len(body))
	for i := 0; i < len(body); {
		c := body[i]
		switch {
		case c == '"':
			return reject("unescaped quote inside the string")
		case c < 0x20:
			return reject("raw control byte 0x%02x inside the string", c)
		case c == '\\':
			i++
			if i >= len(body) {
				return reject("truncated escape sequence")
			}
			switch body[i] {
			case '"':
				out = append(out, '"')
				i++
			case '\\':
				out = append(out, '\\')
				i++
			case '/':
				out = append(out, '/')
				i++
			case 'b':
				out = append(out, '\b')
				i++
			case 'f':
				out = append(out, '\f')
				i++
			case 'n':
				out = append(out, '\n')
				i++
			case 'r':
				out = append(out, '\r')
				i++
			case 't':
				out = append(out, '\t')
				i++
			case 'u':
				i++
				if i+4 > len(body) {
					return reject("truncated \\u escape")
				}
				hi, ok := hex4(body[i:])
				if !ok {
					return reject("invalid \\u escape hex digits")
				}
				i += 4
				r := rune(hi)
				if utf16.IsSurrogate(r) {
					// 代理对必须成对:高代随后紧跟低代;孤代理拒绝。
					if i+6 > len(body) || body[i] != '\\' || body[i+1] != 'u' {
						return reject("lone surrogate \\u%04x without a low surrogate", hi)
					}
					lo, ok := hex4(body[i+2:])
					if !ok {
						return reject("invalid low surrogate hex digits")
					}
					if hi >= 0xD800 && hi <= 0xDBFF {
						if lo < 0xDC00 || lo > 0xDFFF {
							return reject("high surrogate \\u%04x followed by non-low-surrogate \\u%04x", hi, lo)
						}
					} else {
						return reject("low surrogate \\u%04x without a preceding high surrogate", hi)
					}
					i += 6
					r = utf16.DecodeRune(rune(hi), rune(lo))
				}
				out = utf8.AppendRune(out, r)
			default:
				return reject("unknown escape character %q", body[i])
			}
		default:
			// 原始字节必须已是合法 UTF-8:逐 rune 走一遍,坏字节拒绝
			// (合格字节原样保留,转义与原样的同字符产出同一字节)。
			r, size := utf8.DecodeRune(body[i:])
			if r == utf8.RuneError && size == 1 {
				return reject("invalid UTF-8 byte 0x%02x inside the string", body[i])
			}
			out = append(out, body[i:i+size]...)
			i += size
		}
	}
	return out, nil
}

// hex4 解析四个十六进制位(Unicode 转义的固定宽度)。
func hex4(b []byte) (int, bool) {
	if len(b) < 4 {
		return 0, false
	}
	v := 0
	for i := 0; i < 4; i++ {
		c := b[i]
		var d int
		switch {
		case c >= '0' && c <= '9':
			d = int(c - '0')
		case c >= 'a' && c <= 'f':
			d = int(c-'a') + 10
		case c >= 'A' && c <= 'F':
			d = int(c-'A') + 10
		default:
			return 0, false
		}
		v = v<<4 | d
	}
	return v, true
}

// smbEstablishRequest 是 establish 出射的请求体形状(命名类型供钉测
// 反射检查:口令落点是 smbSecretBytes,不是 string)。
type smbEstablishRequest struct {
	smbAccountTarget
	Password smbSecretBytes `json:"password"`
}
