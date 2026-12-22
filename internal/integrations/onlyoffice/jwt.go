package onlyoffice

// jwt.go — 与 DS 共享密钥的 HS256 JWT 签发与验签(naslo-wsgw7)。
//
// 手写 stdlib HMAC 而不引第三方 JWT 库,与 files_token.go 同一裁决:
// 本仓对最小依赖的纪律;需要互操作的面只有 DS,算法被 DS 契约钉死
// (HS256),格式面极小且全部实机钉死(包注记)。三条纪律与
// files_token.go 同源:
//   - alg 头钉死 HS256:DS 只发/只收 HS256;其他 alg(含 none/RS 家族)
//     一律拒绝,不给 "alg 混淆" 留缝;
//   - 签名比较 hmac.Equal(constant-time);
//   - exp 带 30 秒钟容校验(DS 实测签发 iat/exp 五分钟窗;钟差容忍
//     是互操作事实,不是放行理由——超窗即拒)。

import (
	"crypto/hmac"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"
)

// jwtLeeway 是 exp 校验的钟差容忍(实测 DS 签发五分钟窗)。
const jwtLeeway = 30 * time.Second

// jwtNow 是 exp 校验的时钟(测试注入;fixture 钉测需要把"现在"拨回
// 捕获时刻——实机令牌的 iat/exp 是五分钟窗,捕获一小时后必然超窗)。
var jwtNow = time.Now

// jwtErr 是验签失败的统一错误(调用方落 typed 401;本包不区分"签名错"
// 与"格式坏"——对 DS 的应答没有更细的恢复动作,单一答案形状)。
var jwtErr = errors.New("onlyoffice: the JWT is not one this service accepts")

// jwtHeader 是签发与验签共同钉死的 alg/typ(DS 实测只发这一种)。
type jwtHeader struct {
	Alg string `json:"alg"`
	Typ string `json:"typ"`
}

func b64url(b []byte) string { return base64.RawURLEncoding.EncodeToString(b) }

func b64urlDecode(s string) ([]byte, error) { return base64.RawURLEncoding.DecodeString(s) }

// SignToken 把 payload 签成 HS256 JWT。payload 直接作为 JWT 的主体
// (实测 DS 接受 payload-is-body 形态:编辑配置对象与 {"c":"version"}
// 命令都按此形态被 DS 接受;{"payload":...} 包裹形态只在 DS 发来的
// 令牌上出现,见 unwrapCallback)。
func SignToken(secret []byte, payload any) (string, error) {
	head, err := json.Marshal(jwtHeader{Alg: "HS256", Typ: "JWT"})
	if err != nil {
		return "", fmt.Errorf("onlyoffice: encode jwt header: %w", err)
	}
	body, err := json.Marshal(payload)
	if err != nil {
		return "", fmt.Errorf("onlyoffice: encode jwt payload: %w", err)
	}
	signing := b64url(head) + "." + b64url(body)
	return signing + "." + b64url(hmacSHA256(secret, []byte(signing))), nil
}

// VerifyToken 验签并返回 RAW payload(调用方按自己的形状解码)。
// 顺序即语义:三点形 → base64 → alg 钉死 → 签名(constant-time)→
// JSON 形状 → exp。任何一步失败都是同一个 jwtErr——不给"部分有效"
// 的答案。
func VerifyToken(secret []byte, token string) ([]byte, error) {
	parts := strings.Split(token, ".")
	if len(parts) != 3 {
		return nil, jwtErr
	}
	headRaw, err := b64urlDecode(parts[0])
	if err != nil {
		return nil, jwtErr
	}
	var h jwtHeader
	if err := json.Unmarshal(headRaw, &h); err != nil || h.Alg != "HS256" || h.Typ != "JWT" {
		return nil, jwtErr
	}
	sig, err := b64urlDecode(parts[2])
	if err != nil {
		return nil, jwtErr
	}
	if !hmac.Equal(sig, hmacSHA256(secret, []byte(parts[0]+"."+parts[1]))) {
		return nil, jwtErr
	}
	bodyRaw, err := b64urlDecode(parts[1])
	if err != nil {
		return nil, jwtErr
	}
	// exp 在场即校验(DS 恒携带;自家签发可省略——省略 = 不过期,由
	// 调用方的 TTL 语义决定,不在本层发明第二套过期)。
	var claims struct {
		Exp int64 `json:"exp,omitempty"`
	}
	if err := json.Unmarshal(bodyRaw, &claims); err != nil {
		return nil, jwtErr
	}
	if claims.Exp != 0 && jwtNow().Add(jwtLeeway).Unix() >= claims.Exp {
		return nil, jwtErr
	}
	return bodyRaw, nil
}

func hmacSHA256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

// CallbackBody 是 DS 回调体的消费投影(实机捕获形状的子集:只收本包
// 消费的字段,DS 的扩展字段不动它们——json.Decode 默认忽略未知键,
// 上游加字段不破坏解析;不收的字段不进投影,纪律 10)。
type CallbackBody struct {
	Key         string   `json:"key"`
	Status      int      `json:"status"`
	URL         string   `json:"url,omitempty"`
	ChangesURL  string   `json:"changesurl,omitempty"`
	FileType    string   `json:"filetype,omitempty"`
	LastSave    string   `json:"lastsave,omitempty"`
	NotModified bool     `json:"notmodified,omitempty"`
	Users       []string `json:"users,omitempty"`
}

// 回调状态词(实机钉死;0=键不存在 1=进入编辑 2=关闭待保存
// 3=保存出错 4=无更改关闭 6=强制保存)。本包只投影状态数字,语义
// 分诊在 api 面。
const (
	CallbackStatusEditing   = 1
	CallbackStatusSaveReady = 2
	CallbackStatusSaveError = 3
	CallbackStatusClosed    = 4
	CallbackStatusForceSave = 6
)

// UnwrapCallback 从两种实测传输形态解析回调体(实机:DS 同时以
// Authorization: Bearer 头与体内 token 字段携带同一 JWT;头形态是
// 7.2+ 默认契约,体字段是兼容兜底——顺序:头优先,缺席或验签失败
// 才落体字段,两处都缺席即拒绝)。JWT payload 的 {"payload":<体>}
// 包裹形态是 DS 发来令牌的实测形状,与 SignToken 的 payload-is-body
// 相互独立。失败 = jwtErr(调用方落 typed 401)。
func UnwrapCallback(secret []byte, authorization string, rawBody []byte) (CallbackBody, error) {
	const bearer = "Bearer "
	if strings.HasPrefix(authorization, bearer) {
		if body, err := VerifyToken(secret, strings.TrimSpace(authorization[len(bearer):])); err == nil {
			return decodeWrappedCallback(body)
		}
	}
	// 头形态缺席/失败:落体内 token 字段(DS 双携带,两处同一密钥)。
	var frame struct {
		Token string `json:"token"`
	}
	if err := json.Unmarshal(rawBody, &frame); err != nil || frame.Token == "" {
		return CallbackBody{}, jwtErr
	}
	body, err := VerifyToken(secret, frame.Token)
	if err != nil {
		return CallbackBody{}, err
	}
	return decodeWrappedCallback(body)
}

// decodeWrappedCallback 解开 {"payload":<回调体>} 包裹(实测形状;
// 无包裹键的令牌不是 DS 发出的回调令牌,拒绝)。
func decodeWrappedCallback(raw []byte) (CallbackBody, error) {
	var wrapped struct {
		Payload *CallbackBody `json:"payload"`
	}
	if err := json.Unmarshal(raw, &wrapped); err != nil || wrapped.Payload == nil {
		return CallbackBody{}, jwtErr
	}
	return *wrapped.Payload, nil
}
