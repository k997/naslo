package immich

// users.go — 普通用户映射的客户端面(§6.4 创建、§6.5 session 生命周期
// 的撤销半边)。固定版本 OpenAPI(v3.2.4):
//
//	POST /api/admin/users   bearer(管理 key/session);创建普通用户。
//	GET  /api/admin/users   管理 key;全量用户观测(searchUsersAdmin)。
//	PUT  /api/admin/users/{id} 管理 key;部分更新(updateUserAdmin)。
//	POST /api/auth/logout   bearer(用户 session);注销当前 session。
//
// 身份纪律(§6.4):内部 email(naslo-<principal-uuid>@users.invalid)
// 只满足 Immich 唯一登录标识,不是 Naslo 人类身份主键;稳定关联是
// principal_uid → 返回的 Immich user UUID → 加密的口令引用,映射的
// 持久化在域层,不在本包。停用用户禁止删 Immich 用户(§6.5 逐字)——
// 撤权走 session 撤销,本包只提供 logout 这一撤销原语。
//
// 上游 4xx 是确定性失败如实上抛(约束冲突不重试,lessons 原则 6);
// email 撞已存在用户由上游 typed 拒绝,创建路径不预读探测(TOCTOU 面)
// ——半途失败的恢复探测(searchUsersAdmin + updateUserAdmin)是域层
// EnsureUser 的职责,不在创建原语内折叠。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log"
	"net/http"
	"strings"
	"time"

	"naslo/internal/errs"
)

// CreateUserInput 是 §6.4 的普通用户声明(推荐请求逐字:随机口令、
// shouldChangePassword=false、notify=false、isAdmin=false、storageLabel
// =稳定短 ID)。Password 复用 §6.3 的口令文法(同一字符集即同一注入面
// 文法;high-entropy-random-secret 的熵下限是调用方的生成职责)。
type CreateUserInput struct {
	Email                string
	Password             string
	Name                 string
	StorageLabel         string
	ShouldChangePassword bool
	Notify               bool
	IsAdmin              bool
}

// ImmichUser 是创建/读回的最小观测:UUID 是稳定映射键(§6.4),email/
// storageLabel 是写后读回的核对字段(原则 1)。
type ImmichUser struct {
	ID           string `json:"id"`
	Email        string `json:"email"`
	Name         string `json:"name"`
	StorageLabel string `json:"storageLabel"`
	IsAdmin      bool   `json:"isAdmin"`
}

// CreateUser 以管理凭据创建一个普通 Immich 用户并读回其 UUID。bearer
// 是管理 session/key(控制面;用户数据面从不如它,§2.2 凭据分层)。
// 宽响应 DTO(UserAdminResponseDto,18 属性含嵌套)按最小结构解码,
// id/email 为空 = 不是钉定契约形状,typed 拒。
func CreateUser(ctx context.Context, client *http.Client, baseURL, bearer string, in CreateUserInput) (ImmichUser, error) {
	switch {
	case bearer == "":
		return ImmichUser{}, errs.E(errs.CodeSchemaInvalid,
			"user creation requires a management bearer", "field", "bearer")
	case in.Email == "":
		return ImmichUser{}, errs.E(errs.CodeSchemaInvalid, "user email is required", "field", "email")
	case in.Name == "":
		return ImmichUser{}, errs.E(errs.CodeSchemaInvalid, "user name is required", "field", "name")
	}
	if err := ValidateDBPassword(in.Password); err != nil {
		return ImmichUser{}, err
	}
	return createUser(ctx, client, baseURL, in, func(req *http.Request) {
		req.Header.Set("Authorization", "Bearer "+bearer)
	})
}

// createUser 是用户创建的公共形状(体词 = UserAdminCreateDto 逐字;凭据
// 头由调用面注入:管理 session 走 Bearer,scoped key 走 x-api-key)。
func createUser(ctx context.Context, client *http.Client, baseURL string, in CreateUserInput,
	setCredential func(*http.Request)) (ImmichUser, error) {
	u, err := probeBase(baseURL, "/api/admin/users")
	if err != nil {
		return ImmichUser{}, err
	}
	body, merr := json.Marshal(struct {
		Email                string `json:"email"`
		Password             string `json:"password"`
		Name                 string `json:"name"`
		StorageLabel         string `json:"storageLabel,omitempty"`
		ShouldChangePassword bool   `json:"shouldChangePassword"`
		Notify               bool   `json:"notify"`
		IsAdmin              bool   `json:"isAdmin"`
	}{in.Email, in.Password, in.Name, in.StorageLabel, in.ShouldChangePassword, in.Notify, in.IsAdmin})
	if merr != nil {
		return ImmichUser{}, errs.E(errs.CodeInternal, "immich: encode user creation")
	}
	req, rerr := http.NewRequestWithContext(ctx, http.MethodPost, u, bytes.NewReader(body))
	if rerr != nil {
		return ImmichUser{}, errs.E(errs.CodeSchemaInvalid, "immich request is not buildable")
	}
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Accept", "application/json")
	setCredential(req)
	if client == nil {
		client = defaultHTTPClient(15 * time.Second)
	}
	resp, derr := client.Do(req)
	if derr != nil {
		// 传输错文本可携带上游 host:port(§12 宿主敏感),不进信封——
		// 只进服务端日志(naslo-9n2z0 腿②,同 control.go 信封纪律)。
		log.Printf("immich: user creation is unreachable: %v", derr)
		return ImmichUser{}, errs.E(errs.CodeDependencyBlocked, "immich user creation is unreachable")
	}
	defer func() { _ = resp.Body.Close() }()
	raw, rerr := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes+1))
	if rerr != nil {
		log.Printf("immich: user creation response is unreadable: %v", rerr)
		return ImmichUser{}, errs.E(errs.CodeDependencyBlocked, "immich user creation response is unreadable")
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return ImmichUser{}, upstreamStatusError("/api/admin/users", resp.StatusCode, raw)
	}
	var out ImmichUser
	if err := json.Unmarshal(raw, &out); err != nil {
		// 上游体词不进客户端信封,只进服务端日志(naslo-9n2z0,同
		// control.go upstreamStatusError 的信封纪律);分诊回退措辞族保留。
		log.Printf("immich: user creation answered with a body outside the pinned contract shape: body %q", clipBody(raw))
		return ImmichUser{}, errs.E(errs.CodeDependencyBlocked,
			"immich user creation response is not the pinned contract shape")
	}
	switch {
	case out.ID == "":
		return ImmichUser{}, errs.E(errs.CodeDependencyBlocked,
			"immich user creation answered without a user id (not the pinned contract shape)")
	case out.Email == "":
		return ImmichUser{}, errs.E(errs.CodeDependencyBlocked,
			"immich user creation answered without an email (not the pinned contract shape)")
	}
	return out, nil
}

// CreateUserWithKey 是 CreateUser 的管理 key 面(x-api-key,轮 1 实钉:
// scoped key 不走 Bearer)。体词与拒绝纪律同 CreateUser,共享同一钉定
// 形状;服务的用户开通面(§6.4)用这一面。
func CreateUserWithKey(ctx context.Context, client *http.Client, baseURL, apiKey string, in CreateUserInput) (ImmichUser, error) {
	return createUser(ctx, client, baseURL, in, func(req *http.Request) {
		req.Header.Set(APIKeyHeaderName, apiKey)
	})
}

// SearchAdminUsersWithKey 观测后端全量用户(GET /api/admin/users,
// searchUsersAdmin;管理 key,adminUser.read)。固定版本契约无 email 过滤
// 参数(id/withDeleted 而已)——按 email 找用户是调用方在观测集上做精确
// 匹配;这是 §6.4 半途失败恢复的探测面(naslo-c4yr),不是创建路径的
// 预读。应答 UserAdminResponseDto[](18 属性全必填)按最小结构解码,
// 每元素 id/email 为空 = 不是钉定契约形状,typed 拒。
func SearchAdminUsersWithKey(ctx context.Context, client *http.Client, baseURL, apiKey string) ([]ImmichUser, error) {
	if apiKey == "" {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"user search requires a management api key", "field", "apiKey")
	}
	var out []ImmichUser
	if err := apiKeyDoJSON(ctx, client, baseURL, http.MethodGet, "/api/admin/users", apiKey, nil, exact(http.StatusOK), &out); err != nil {
		return nil, err
	}
	for i, u := range out {
		if u.ID == "" || u.Email == "" {
			return nil, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("immich user search answered an entry without id/email at index %d (not the pinned contract shape)", i))
		}
	}
	return out, nil
}

// AdminUserUpdate 是 updateUserAdmin 的最小提交面(只提交要改的字段;
// v3.2.4 服务端语义是部分更新——{...dto} 展开,缺席字段不动,password
// 字段即口令重置原语,bcrypt 在上游)。Password 沿用 §6.3/§6.4 口令
// 文法;ShouldChangePassword 恒 false(§6.4 推荐请求逐字)。
type AdminUserUpdate struct {
	Password             string
	Name                 string
	StorageLabel         string
	ShouldChangePassword bool
}

// UpdateUserWithKey 以管理 key 部分更新一个用户并读回(PUT
// /api/admin/users/{id},updateUserAdmin;adminUser.update;应答 200
// UserAdminResponseDto,无 password 回显)。固定版本契约里该端点带
// deprecated 标记(v3 端点重组的既成事实;3.2.4 内无非 deprecated 的替
// 代——备选 PATCH 处理器被排除在公开契约外),实钉行为以本函数钉测与
// 真栈竖切为准;契约线前进时随 ContractVersion 整体重验。userID 是
// Immich user UUID(词法校验拒路径注入)。
func UpdateUserWithKey(ctx context.Context, client *http.Client, baseURL, apiKey, userID string, in AdminUserUpdate) (ImmichUser, error) {
	switch {
	case apiKey == "":
		return ImmichUser{}, errs.E(errs.CodeSchemaInvalid,
			"user update requires a management api key", "field", "apiKey")
	case userID == "":
		return ImmichUser{}, errs.E(errs.CodeSchemaInvalid, "user update requires the backend user id", "field", "userID")
	case strings.ContainsAny(userID, "/?#"):
		return ImmichUser{}, errs.E(errs.CodeSchemaInvalid,
			"user update refuses a backend user id that is not a plain path word", "field", "userID")
	case in.Name == "":
		return ImmichUser{}, errs.E(errs.CodeSchemaInvalid, "user update name is required", "field", "name")
	}
	if err := ValidateDBPassword(in.Password); err != nil {
		return ImmichUser{}, err
	}
	var out ImmichUser
	body := struct {
		Password             string `json:"password"`
		Name                 string `json:"name"`
		StorageLabel         string `json:"storageLabel,omitempty"`
		ShouldChangePassword bool   `json:"shouldChangePassword"`
	}{in.Password, in.Name, in.StorageLabel, in.ShouldChangePassword}
	if err := apiKeyDoJSON(ctx, client, baseURL, http.MethodPut, "/api/admin/users/"+userID, apiKey, body, exact(http.StatusOK), &out); err != nil {
		return ImmichUser{}, err
	}
	switch {
	case out.ID == "":
		return ImmichUser{}, errs.E(errs.CodeDependencyBlocked,
			"immich user update answered without a user id (not the pinned contract shape)")
	case out.Email == "":
		return ImmichUser{}, errs.E(errs.CodeDependencyBlocked,
			"immich user update answered without an email (not the pinned contract shape)")
	}
	return out, nil
}

// Logout 注销 bearer 对应的 Immich session(§6.5:每个 Naslo session 的
// 后端 session 撤销原语;读回确认是调用方职责——登出后再打受保护端点
// 应 401,那是 §6.5 验收的观察面)。
func Logout(ctx context.Context, client *http.Client, baseURL, bearer string) error {
	if bearer == "" {
		return errs.E(errs.CodeSchemaInvalid, "logout requires the session bearer", "field", "bearer")
	}
	return postJSON(ctx, client, baseURL, "/api/auth/logout", bearer,
		struct{}{}, nil)
}

// SessionUserID observes the actual bearer session through the protected
// current-user endpoint. A 401 is returned unchanged for retirement checks;
// an empty identity is a contract failure, never evidence of a usable session.
func SessionUserID(ctx context.Context, client *http.Client, baseURL, bearer string) (string, error) {
	if bearer == "" {
		return "", errs.E(errs.CodeSchemaInvalid, "session observation requires a bearer")
	}
	var user struct {
		ID string `json:"id"`
	}
	if err := bearerGetJSON(ctx, client, baseURL, "/api/users/me", bearer, &user); err != nil {
		return "", err
	}
	if user.ID == "" {
		return "", errs.E(errs.CodeDependencyBlocked, "immich current-user observation lacks its user id")
	}
	return user.ID, nil
}
