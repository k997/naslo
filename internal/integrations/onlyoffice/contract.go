package onlyoffice

// contract.go — DS 实例探测与版本契约(naslo-wsgw7)。
//
// 探针与 jellyfin 的 ProbeInstance 同一裁决:实例身份/契约靠实测钉住,
// 不凭健康端点成功就宣称兼容。DS 的版本命令(POST /command,
// {"c":"version"},JWT 经 Authorization: Bearer 头)一箭双雕:正确密钥
// 回 {"error":0,"version":"10.0.0.169"},缺/错密钥回 {"error":6}——
// 一次探测同时证明可达性与共享密钥一致(实机钉死,HTTP 恒 200,
// 分诊只看 body 的 error 数字)。

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
)

// SupportedContract 是已验收的 DS 契约标识:主版本 ≥ 8(JWT 默认
// 强制、回调带 url 的现代形状;实机验证基线 10.0.0.169)。低版本
// typed 拒绝——未知/更老版本不因探测成功就标记兼容(jellyfin 同纪律)。
const SupportedContract = "onlyoffice-ds>=8"

// outboundTimeout 是对 DS 的出站预算(jellyfin newHTTPClient 同宽:
// 30s 墙钟;连接是操作员显式连接的实例,主机由操作员决定)。
const outboundTimeout = 30 * time.Second

// NewOutboundClient 构造对 DS 的出站客户端:不跟随重定向(上游 3xx
// 不得成为绕过 Naslo 判定的路径),预算钉死。CheckRedirect 钉死
// ErrUseLastResponse(naslo-keg72:注释早已承诺不跟随,实现此前漏钉——
// Go 缺省跟随最多 10 跳,3xx 应答会以非 2xx 收场被上层拒,但取数字节
// 已来自重定向目标;jellyfin/immich 出站面同款钉法)。
func NewOutboundClient() *http.Client {
	return &http.Client{
		Timeout: outboundTimeout,
		CheckRedirect: func(_ *http.Request, _ []*http.Request) error {
			return http.ErrUseLastResponse
		},
	}
}

// ProbeInstance 对 base 实测版本命令,返回版本字符串。typed 拒绝逐条:
// 基址形状 / 出站失败(依赖不可达)/ error!=0(含密钥不符,6)/
// 版本形状坏 / 契约外版本。
func ProbeInstance(ctx context.Context, client *http.Client, base, jwtSecret string) (string, error) {
	base = strings.TrimRight(base, "/")
	u, err := url.Parse(base)
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		return "", errs.E(errs.CodeSchemaInvalid,
			"onlyoffice: the document server base url must be an absolute http(s) url", "field", "baseUrl")
	}
	token, err := SignToken([]byte(jwtSecret), map[string]string{"c": "version"})
	if err != nil {
		return "", errs.E(errs.CodeInternal, "onlyoffice: sign the version probe: internal signing failure")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, base+"/command",
		strings.NewReader(`{"c":"version"}`))
	if err != nil {
		return "", errs.E(errs.CodeInternal, "onlyoffice: build the version probe request")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Authorization", "Bearer "+token)
	resp, err := client.Do(req)
	if err != nil {
		return "", errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("onlyoffice: the document server at %s did not answer the version probe: %v", base, err))
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode != http.StatusOK {
		return "", errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("onlyoffice: the document server answered the version probe with HTTP %d", resp.StatusCode))
	}
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 64<<10))
	if err != nil {
		return "", errs.E(errs.CodeDependencyBlocked, "onlyoffice: the version probe answer is unreadable")
	}
	var body struct {
		Error   int    `json:"error"`
		Version string `json:"version"`
	}
	if err := json.Unmarshal(raw, &body); err != nil {
		return "", errs.E(errs.CodeDependencyBlocked,
			"onlyoffice: the version probe answer is not a document server command answer")
	}
	if body.Error != 0 {
		// 6 = JWT 缺席/不符(实机):把"密钥不一致"与"不可达"分开
		// 报——操作员的动作不同(改密钥 vs 查网络)。
		if body.Error == 6 {
			return "", errs.E(errs.CodeDependencyBlocked,
				"onlyoffice: the document server rejected the JWT (error 6) — the shared secret does not match")
		}
		return "", errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("onlyoffice: the document server refused the version probe (error %d)", body.Error))
	}
	if body.Version == "" {
		return "", errs.E(errs.CodeDependencyBlocked,
			"onlyoffice: the version probe answer carries no version")
	}
	if !contractCovers(body.Version) {
		return "", errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("onlyoffice: the document server version %s is outside the supported contract (%s)",
				body.Version, SupportedContract))
	}
	return body.Version, nil
}

// contractCovers 判定版本是否落在 SupportedContract 内(主版本 ≥ 8;
// 版本形如 "10.0.0.169" 或 "10.0.0"——取首个数字段)。
func contractCovers(version string) bool {
	majorText := version
	if idx := strings.Index(version, "."); idx >= 0 {
		majorText = version[:idx]
	}
	major, err := strconv.Atoi(majorText)
	if err != nil {
		return false
	}
	return major >= 8
}

// EditFormats 是本集成声明可编辑的格式词表(小写扩展名;DS 10 实测
// 打开/保存的编辑集合,与本仓轻量编辑器(text/md/csv)分工:轻量
// 可编辑格式不进本表——完整引擎优先于轻量只读预览,但不夺走既有
// 轻量可编辑面)。pdf 不进:Files 面的 pdf.js 只读预览保留。
var EditFormats = []string{
	"docx", "doc", "odt", "rtf",
	"xlsx", "xls", "xlsm", "ods",
	"pptx", "ppt", "odp",
}

// EditFormatSet 是词表的集合投影(api 能力面逐请求用)。
func EditFormatSet() map[string]bool {
	out := make(map[string]bool, len(EditFormats))
	for _, f := range EditFormats {
		out[f] = true
	}
	return out
}

// DocumentTypeForExt 把扩展名映到 DS 的 documentType 词(实机钉死:
// word=文本文档、cell=电子表格、slide=演示文稿)。不在词表内 =
// false(调用方 UNSUPPORTED,绝不猜)。
func DocumentTypeForExt(ext string) (string, bool) {
	switch ext {
	case "docx", "doc", "odt", "rtf":
		return "word", true
	case "xlsx", "xls", "xlsm", "ods":
		return "cell", true
	case "pptx", "ppt", "odp":
		return "slide", true
	default:
		return "", false
	}
}
