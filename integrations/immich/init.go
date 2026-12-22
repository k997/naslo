package immich

// init.go — 新实例初始化客户端(§6.3)。固定版本 OpenAPI(v3.2.4):
//
//	POST /api/auth/admin-sign-up  无 security;仅未初始化实例可成(重复
//	                              初始化是上游 typed 拒绝——已初始化或
//	                              外部导入实例不得执行初始化写入,README
//	                              §4.1;本客户端如实上抛非 2xx 观测)。
//	POST /api/auth/login          无 security;返回 accessToken(普通
//	                              用户与管理员同形,§6.5 的用户 session
//	                              也走这里)。
//	POST /api/api-keys            bearer;scoped key(§6.3:管理 key 只
//	                              授予实际需要的权限,不得默认 all)。
//
// 全部是纯函数:http.Client 由调用方注入;零持久化、零重试(上游 4xx
// 是确定性失败,不盲重试——lessons 原则 6;瞬态归传输层)。错误消息只
// 携带观测到的状态码与上游 message 摘要,凭据(密码/accessToken/secret)
// 永不进错误。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"time"

	"naslo/internal/errs"
)

// ManagementPermissions 是 §6.3 管理键的最小权限集(策展事实;逐字对
// 固定版本 OpenAPI 的 Permission 枚举核对,168 项之外引用即上游拒绝)。
// 扩权需要新的管理能力证据,不得默认 all(§6.3 逐字)。
var ManagementPermissions = []string{
	"adminUser.create",
	"adminUser.read",
	"adminUser.update",

	"library.create",
	"library.read",
	"library.update",
	"library.delete",
	"library.statistics",

	"job.create",
	"job.read",

	"queue.read",

	"backup.list",
	"backup.download",
	"backup.upload",
	"backup.delete",

	"maintenance",

	"server.about",
	"server.storage",
	"server.statistics",
	"server.versionCheck",
}

// AdminSignUpInput 是 §6.3 的初始化管理员声明。Email 用
// naslo-system@users.invalid 形状的内部标识(§6.3 逐字);Password 由
// 调用方生成的高熵随机值(本包按 DB 口令同一字符集文法准入——A-Za-z0-9,
// 同为进入 JSON body 与上游校验的注入面)。
type AdminSignUpInput struct {
	Email    string `json:"email"`
	Password string `json:"password"`
	Name     string `json:"name"`
}

// AdminSignUp 在未初始化实例上注册管理员。任何非 2xx(含"已初始化")
// 都 typed DEPENDENCY_BLOCKED 如实上抛——初始化门(config.isInitialized
// == false + 确认实例由 naslo 新建)是调用方的职责,本客户端不代替
// 判断,只保证"调了且上游受了"才返回 nil(原则 1:写后必观察)。
func AdminSignUp(ctx context.Context, client *http.Client, baseURL string, in AdminSignUpInput) error {
	if err := ValidateDBPassword(in.Password); err != nil {
		return err
	}
	switch {
	case in.Email == "":
		return errs.E(errs.CodeSchemaInvalid, "admin email is required", "field", "email")
	case in.Name == "":
		return errs.E(errs.CodeSchemaInvalid, "admin name is required", "field", "name")
	}
	var out struct {
		ID string `json:"id"`
	}
	if err := postJSON(ctx, client, baseURL, "/api/auth/admin-sign-up", "", in, &out); err != nil {
		return err
	}
	if out.ID == "" {
		return errs.E(errs.CodeDependencyBlocked,
			"immich admin sign-up answered without a user id (not the pinned contract shape)")
	}
	return nil
}

// Session 是 /api/auth/login 的最小观测(accessToken 是后续用户数据面
// 的唯一凭据,§6.5;其余字段不越过本包)。
type Session struct {
	AccessToken string
	UserID      string
	IsAdmin     bool
}

// Login 以 email+password 建立一个 session(§6.3 管理员、§6.5 普通用户
// 同一端点;返回后凭据归属与生命周期由调用方管理——管理 key 与用户
// session 必须分层,README §2.2)。
func Login(ctx context.Context, client *http.Client, baseURL, email, password string) (Session, error) {
	switch {
	case email == "":
		return Session{}, errs.E(errs.CodeSchemaInvalid, "login email is required", "field", "email")
	case password == "":
		return Session{}, errs.E(errs.CodeSchemaInvalid, "login password is required", "field", "password")
	}
	var out struct {
		AccessToken string `json:"accessToken"`
		UserID      string `json:"userId"`
		IsAdmin     bool   `json:"isAdmin"`
	}
	if err := postJSON(ctx, client, baseURL, "/api/auth/login", "",
		struct {
			Email    string `json:"email"`
			Password string `json:"password"`
		}{email, password}, &out); err != nil {
		return Session{}, err
	}
	switch {
	case out.AccessToken == "":
		return Session{}, errs.E(errs.CodeDependencyBlocked,
			"immich login answered without an access token (not the pinned contract shape)")
	case out.UserID == "":
		return Session{}, errs.E(errs.CodeDependencyBlocked,
			"immich login answered without a user id (not the pinned contract shape)")
	}
	return Session{AccessToken: out.AccessToken, UserID: out.UserID, IsAdmin: out.IsAdmin}, nil
}

// CreateAPIKey 以管理员 session 建立一把 scoped key(§6.3)。permissions
// 由调用方显式声明(策展面用 ManagementPermissions;本客户端不兜底权
// 限集合——权限多一分都要显式授权,§7 QNA F8)。返回 key 的 secret
// (固定版本契约:201 顶层 secret;只在本次响应出现,调用方即封存,
// 上游不再可读)。
func CreateAPIKey(ctx context.Context, client *http.Client, baseURL, bearer, name string, permissions []string) (string, error) {
	switch {
	case bearer == "":
		return "", errs.E(errs.CodeSchemaInvalid, "api key creation requires a bearer session", "field", "bearer")
	case len(permissions) == 0:
		return "", errs.E(errs.CodeSchemaInvalid,
			"api key creation requires at least one permission (a key without scope is not a scoped key)",
			"field", "permissions")
	}
	for _, p := range permissions {
		if p == "all" {
			return "", errs.E(errs.CodeSchemaInvalid,
				`the "all" permission must not be granted to the management key (§6.3 逐字)`,
				"field", "permissions")
		}
	}
	var out struct {
		Secret string `json:"secret"`
	}
	if err := postJSON(ctx, client, baseURL, "/api/api-keys", bearer,
		struct {
			Name        string   `json:"name,omitempty"`
			Permissions []string `json:"permissions"`
		}{name, permissions}, &out); err != nil {
		return "", err
	}
	if out.Secret == "" {
		return "", errs.E(errs.CodeDependencyBlocked,
			"immich api key creation answered without a secret (not the pinned contract shape)")
	}
	return out.Secret, nil
}

// postJSON 是控制面写入的公共形状:application/json body、可选 bearer、
// 有界响应读、观测事实进错误(2xx 才算上游受了;非 2xx 携带上游
// message 摘要,不折叠)。
func postJSON(ctx context.Context, client *http.Client, baseURL, path, bearer string, in, out any) error {
	u, err := probeBase(baseURL, path)
	if err != nil {
		return err
	}
	if client == nil {
		client = defaultHTTPClient(10 * time.Second)
	}
	body, err := json.Marshal(in)
	if err != nil {
		return errs.E(errs.CodeInternal, "immich control-plane request is not encodable")
	}
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid, "immich control-plane request is not buildable")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	if bearer != "" {
		req.Header.Set("Authorization", "Bearer "+bearer)
	}
	resp, err := client.Do(req)
	if err != nil {
		// 传输错文本与路由不进信封(naslo-9n2z0 腿②),只进服务端日志;
		// 分诊措辞族 "is unreachable" 保留。
		log.Printf("immich: upstream %s is unreachable: %v", path, err)
		return errs.E(errs.CodeDependencyBlocked, "immich control plane is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
	if err != nil {
		log.Printf("immich: upstream %s response is unreadable: %v", path, err)
		return errs.E(errs.CodeDependencyBlocked, "immich control-plane response is unreadable")
	}
	// 有界数据面(naslo-l60k):超预算显式 typed 拒绝,不落形状漂移词。
	if len(raw) > MaxProbeBodyBytes {
		log.Printf("immich: upstream %s response exceeds the %d-byte budget", path, MaxProbeBodyBytes)
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich response exceeds the %d-byte budget (not the declared endpoint)", MaxProbeBodyBytes))
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return upstreamStatusError(path, resp.StatusCode, raw)
	}
	if out == nil {
		return nil
	}
	if err := json.Unmarshal(raw, out); err != nil {
		// 形状漂移的观测细节(路由/体片段)只进服务端日志,信封保留分诊
		// 回退措辞族与状态码——上游体词不进 wire 细节(naslo-9n2z0,同
		// control.go upstreamStatusError 的信封纪律)。
		log.Printf("immich: upstream %s answered HTTP %d with a body outside the pinned contract shape: body %q",
			path, resp.StatusCode, clipBody(raw))
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich response is not the pinned contract shape: HTTP %d", resp.StatusCode))
	}
	return nil
}
