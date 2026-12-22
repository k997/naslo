package api

// account_prefs.go — 当前主体的外观偏好自助面(naslo-6sw6)。
//
// 语言/主题/快捷键总开关此前只在浏览器 localStorage(web/src 的
// naslo.locale / naslo.theme / naslo.shortcuts.enabled);本面是它们
// 的服务端承接:跨设备跟随登录主体。与 push_devices.go/account_
// sessions.go 同族的自助面形状:
//
//	GET /api/v1/account/preferences
//	    本主体当前偏好。无落库记录答产品默认值(与 web 端 store 初始
//	    值逐字一致:en/light/启用),不补行——行只在首次 PUT 落地。
//	PUT /api/v1/account/preferences
//	    部分更新 upsert:请求体只携带要改的字段(指针形状,缺席 =
//	    保持现值;无记录时以产品默认为基),落库成功回完整投影。
//
// 形状纪律(自助面同款):
//   - 身份恒取会话 UID,transport 不收声明身份(请求体无 principal
//     字段,unknown-field 拒绝);
//   - 未认证 401(会话门先于一切形状/语义门);
//   - 错误全部复用 internal/errs 既有码:形状违规 SCHEMA_INVALID
//     (含未知字段/词汇外 locale/theme 形状越界/预算/Content-Type),不新造码;
//   - PUT 属 unsafe,CSRF 由装配层 CSRFMiddleware 把守;
//   - 写后必观察:PutPreferences 经 RETURNING 回读落库行,响应即
//     存储事实,不回显请求假设。
//
// 词汇边界(locale:qna/07 §I.1;theme:用户 2026-10-09 指示,bd
// naslo-2fsu,qna/07 §J):locale ∈ {en,zh}(语言集裁决不变);theme
// 从 {light,dark} 枚举放开为形状校验 ^[a-z][a-z0-9-]{0,31}$——服务端
// 只校验形状、不拥有主题目录(目录在前端主题 registry):目录外合法
// 形状 id(如 "ocean-dark")照常存储,未知 id 由前端诚实回退 light
// 基调渲染;「无系统跟随」仍是前端产品裁决,transport 层不据此拒绝
// 任何合法形状 id。light/dark 是内置主题,"light" 仍是产品默认值。

import (
	"context"
	"net/http"
	"regexp"
	"time"

	"naslo/internal/errs"
)

// MaxAccountPrefsBodyBytes 是偏好请求体预算(三个短字段 + JSON 外壳,
// 4 KiB 远够;与 push_devices 同预算)。
const MaxAccountPrefsBodyBytes = 4 << 10

// AccountPrefs 是一条偏好投影(落库事实,GET/PUT 共用)。
type AccountPrefs struct {
	Locale           string `json:"locale"`
	Theme            string `json:"theme"`
	ShortcutsEnabled bool   `json:"shortcutsEnabled"`
}

// AccountPrefsPatch 是 PUT 请求体:指针字段,缺席 = 不改(部分更新)。
// 无 principal/id/时间戳字段——主体来自会话,时间服务端铸造。
type AccountPrefsPatch struct {
	Locale           *string `json:"locale,omitempty"`
	Theme            *string `json:"theme,omitempty"`
	ShortcutsEnabled *bool   `json:"shortcutsEnabled,omitempty"`
}

// AccountPrefsStore 是偏好面的消费者小接口(装配在 SQLite
// user_preferences 表之上实现,prefs_wiring.go;typed 拒绝逐字透传)。
// PutPreferences upsert 并 RETURNING 落库行(写后必观察:响应即存储
// 事实);Preferences 的 found=false 表示无记录(端点答产品默认值)。
type AccountPrefsStore interface {
	Preferences(ctx context.Context, principal string) (AccountPrefs, bool, error)
	PutPreferences(ctx context.Context, principal string, p AccountPrefs, at time.Time) (AccountPrefs, error)
}

// accountPrefsLocales 是 locale 词汇白名单(qna/07 §I.1 语言集裁决的
// transport 半边;DDL CHECK 是另一半)。theme 没有词汇白名单:服务端
// 只做形状校验(accountPrefsThemePattern),主题目录在前端 registry。
var accountPrefsLocales = map[string]bool{"en": true, "zh": true}

// accountPrefsThemePattern 是 theme id 形状(qna/07 §J,用户 2026-10-09
// 指示):^[a-z][a-z0-9-]{0,31}$。包级单例编译一次;形状内不裁决主题
// 目录,越界(空串/大写/空格/非法字符/超 32)才拒绝。
var accountPrefsThemePattern = regexp.MustCompile(`^[a-z][a-z0-9-]{0,31}$`)

// defaultAccountPrefs 是产品默认值,与 web 端 store 初始值逐字一致
// (i18n.ts initialLocale / theme.ts initialTheme /
// shortcuts.ts parseShortcutsEnabled)。改默认 = 两端同批改。
func defaultAccountPrefs() AccountPrefs {
	return AccountPrefs{Locale: "en", Theme: "light", ShortcutsEnabled: true}
}

// AccountPrefsDeps 是装配注入面(构造期 fail-closed:没有会话门的
// 偏好面不允许存在)。
type AccountPrefsDeps struct {
	Store    AccountPrefsStore
	Sessions SessionResolver
	Now      func() time.Time // nil → time.Now
}

// AccountPrefsService 服务 /api/v1/account/preferences。
type AccountPrefsService struct {
	store    AccountPrefsStore
	sessions SessionResolver
	now      func() time.Time
}

// NewAccountPrefsService 接线偏好自助面。
func NewAccountPrefsService(deps AccountPrefsDeps) (*AccountPrefsService, error) {
	if deps.Store == nil {
		return nil, errs.E(errs.CodeInternal, "api: account preferences require a store")
	}
	if deps.Sessions == nil {
		return nil, errs.E(errs.CodeInternal, "api: account preferences require a session resolver")
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	return &AccountPrefsService{store: deps.Store, sessions: deps.Sessions, now: now}, nil
}

// Handler 构建本面路由。方法+路径模式让未注册方法一律 405。
func (s *AccountPrefsService) Handler() http.Handler {
	mux := http.NewServeMux()
	g := newSessionGate(s.sessions, s.now, "account")
	mux.Handle("GET /api/v1/account/preferences", g.session(s.serveGet))
	mux.Handle("PUT /api/v1/account/preferences", g.session(s.servePut))
	return mux
}

// serveGet 回本主体当前偏好;无落库记录答产品默认值(200,不是
// 404——「从未改过」不是错误,是默认状态)。
func (s *AccountPrefsService) serveGet(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	prefs, found, err := s.store.Preferences(r.Context(), principal.UID)
	if err != nil {
		writeError(w, "account", err)
		return
	}
	if !found {
		prefs = defaultAccountPrefs()
	}
	writeJSON(w, http.StatusOK, prefs)
}

// servePut 受理部分更新:会话门 → 严格解码 → 以现值(无记录则产品
// 默认)为基合并 → locale 词汇与 theme 形状校验 → upsert,200 回落库
// 投影。
func (s *AccountPrefsService) servePut(w http.ResponseWriter, r *http.Request, principal SessionPrincipal) {
	var patch AccountPrefsPatch
	if !decodeJSON(w, r, "account", &patch, MaxAccountPrefsBodyBytes) {
		return
	}
	base, found, err := s.store.Preferences(r.Context(), principal.UID)
	if err != nil {
		writeError(w, "account", err)
		return
	}
	if !found {
		base = defaultAccountPrefs()
	}
	if patch.Locale != nil {
		base.Locale = *patch.Locale
	}
	if patch.Theme != nil {
		base.Theme = *patch.Theme
	}
	if patch.ShortcutsEnabled != nil {
		base.ShortcutsEnabled = *patch.ShortcutsEnabled
	}
	if !accountPrefsLocales[base.Locale] {
		writeError(w, "account", errs.E(errs.CodeSchemaInvalid,
			"account: preference locale must be one of en, zh"))
		return
	}
	if !accountPrefsThemePattern.MatchString(base.Theme) {
		writeError(w, "account", errs.E(errs.CodeSchemaInvalid,
			"account: preference theme must match [a-z][a-z0-9-]{0,31}"))
		return
	}
	stored, err := s.store.PutPreferences(r.Context(), principal.UID, base, s.now())
	if err != nil {
		writeError(w, "account", err)
		return
	}
	writeJSON(w, http.StatusOK, stored)
}
