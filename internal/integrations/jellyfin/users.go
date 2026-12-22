// users.go — §5.3 普通用户与策略。实测钉死的关键事实(证据见包注释):
//
//   - POST /Users/New {Name,Password} 返回完整用户(Id 是映射目标);
//   - POST /Users/{id}/Policy 必须携带完整 UserPolicy:缺
//     AuthenticationProviderId/PasswordResetProviderId 被上游 400 拒
//     (部分字段落空的策略写入根本不是契约的一部分);
//   - 所以策略写入是"读回全量 → 只改 naslo 关键键 → 原样回写 → 再读
//     回比对"(原则 1/2:写后必观察,204 不是证据)。
//
// naslo 关键策略(jellyfin.md §5.3 逐字表):
//
//	IsAdministrator=false IsDisabled=false
//	EnableAllFolders=false EnabledFolders=[授权的 library IDs]
//	EnableMediaPlayback=true EnableVideoPlaybackTranscoding=true
//	EnableAudioPlaybackTranscoding=true EnablePlaybackRemuxing=true
//	EnableContentDeletion=false EnableContentDownloading=<产品权限>
//	EnablePublicSharing=false
package jellyfin

import (
	"context"
	"encoding/json"
	"fmt"
	"net/http"

	"naslo/internal/errs"
)

// MediaPolicy 是 naslo 需要钉住的策略键集(§5.3 表)。其余 UserPolicy
// 字段由上游缺省持有,naslo 不发明自己不知道的策略知识。
type MediaPolicy struct {
	// EnabledFolderIDs 是允许访问的 Jellyfin library ID(§5.3
	// EnabledFolders);空 = 不授予任何库。
	EnabledFolderIDs []string
	// AllowDownload 决定 EnableContentDownloading(§5.3:由 Naslo 产品
	// 权限决定;UI 隐藏不构成授权控制)。
	AllowDownload bool
}

// jellyfinUser 是用户行的实测投影(POST /Users/New 与 GET /Users/{id}
// 同形状;Policy 原样持有 JSON 以支持无知识丢失的回写)。
type jellyfinUser struct {
	ID     string          `json:"Id"`
	Name   string          `json:"Name"`
	Policy json.RawMessage `json:"Policy"`
}

// CreateUser 建立 §5.3 普通用户并读回。返回 Jellyfin User.Id。
func (e endpoint) CreateUser(ctx context.Context, name, password string) (string, error) {
	var u jellyfinUser
	body, err := json.Marshal(struct {
		Name     string `json:"Name"`
		Password string `json:"Password"`
	}{name, password})
	if err != nil {
		return "", errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode user credentials: %v", err))
	}
	if err := e.call(ctx, http.MethodPost, "/Users/New", nil, body, &u); err != nil {
		return "", err
	}
	if u.ID == "" {
		return "", mediaErr(errs.CodeOperationUncertain, stateOperationUncertain,
			fmt.Sprintf("jellyfin accepted user creation for %q but the response lacks the user Id", name))
	}
	return u.ID, nil
}

// GetUser 读回用户(存在性/策略读取共用)。
func (e endpoint) GetUser(ctx context.Context, userID string) (jellyfinUser, error) {
	var u jellyfinUser
	if err := e.call(ctx, http.MethodGet, "/Users/"+userID, nil, nil, &u); err != nil {
		return jellyfinUser{}, err
	}
	return u, nil
}

// WriteMediaPolicy 把 §5.3 策略写进用户并读回验证。完整 UserPolicy 回
// 写(实测 400 事实);读回后逐键比对,不一致 = 写入未生效,如实上抛。
func (e endpoint) WriteMediaPolicy(ctx context.Context, userID string, p MediaPolicy) error {
	u, err := e.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	if len(u.Policy) == 0 {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin user %s answered without a policy; the policy contract cannot be served", userID))
	}
	var policy map[string]any
	if err := json.Unmarshal(u.Policy, &policy); err != nil {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin user policy is not the pinned contract JSON: %v", err))
	}

	folders := p.EnabledFolderIDs
	if folders == nil {
		folders = []string{}
	}
	policy["IsAdministrator"] = false
	policy["IsDisabled"] = false
	policy["EnableAllFolders"] = false
	policy["EnabledFolders"] = folders
	policy["EnableMediaPlayback"] = true
	policy["EnableVideoPlaybackTranscoding"] = true
	policy["EnableAudioPlaybackTranscoding"] = true
	policy["EnablePlaybackRemuxing"] = true
	policy["EnableContentDeletion"] = false
	policy["EnableContentDownloading"] = p.AllowDownload
	policy["EnablePublicSharing"] = false

	full, err := json.Marshal(policy)
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: re-encode policy: %v", err))
	}
	if err := e.call(ctx, http.MethodPost, "/Users/"+userID+"/Policy", nil, full, nil); err != nil {
		return err
	}

	// 写后读回,逐键比对(原则 1;上游 204 不是生效证据)。
	after, err := e.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	var observed map[string]any
	if err := json.Unmarshal(after.Policy, &observed); err != nil {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin user policy read-back is not the pinned contract JSON: %v", err))
	}
	want := map[string]any{
		"IsAdministrator":                false,
		"IsDisabled":                     false,
		"EnableAllFolders":               false,
		"EnableMediaPlayback":            true,
		"EnableVideoPlaybackTranscoding": true,
		"EnableAudioPlaybackTranscoding": true,
		"EnablePlaybackRemuxing":         true,
		"EnableContentDeletion":          false,
		"EnableContentDownloading":       p.AllowDownload,
		"EnablePublicSharing":            false,
	}
	// 读回比对失败 = 上游接受了写入但没按钉死契约生效(backend_contract_
	// mismatch:观测到的行为不在已验收契约内,原则 1/5,不装成功)。
	for k, v := range want {
		if observed[k] != v {
			return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
				fmt.Sprintf("jellyfin policy write did not take effect for user %s: %s observed %v, want %v",
					userID, k, observed[k], v))
		}
	}
	got, err := stringSlice(observed["EnabledFolders"])
	if err != nil {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin policy read-back has a non-list EnabledFolders for user %s", userID))
	}
	if !sameStrings(got, folders) {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin policy write did not take effect for user %s: EnabledFolders observed %v, want %v",
				userID, got, folders))
	}
	return nil
}

// SetUserDisabled 写 IsDisabled 策略位并读回验证(§10.2"用户禁用后的
// 入口隔离"的后端腿:12.1.0 实机钉死——策略写 204 后该用户已发放的
// token 立即 401,且重新启用不复活旧 session;naslo 入口隔离是身份域
// 的事实,这里只承担后端半边)。完整 UserPolicy 回写(实测 400 事实)
// 与写后读回同 WriteMediaPolicy 纪律。
func (e endpoint) SetUserDisabled(ctx context.Context, userID string, disabled bool) error {
	u, err := e.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	if len(u.Policy) == 0 {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin user %s answered without a policy; the disable write cannot be served", userID))
	}
	var policy map[string]any
	if err := json.Unmarshal(u.Policy, &policy); err != nil {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin user policy is not the pinned contract JSON: %v", err))
	}
	policy["IsDisabled"] = disabled
	full, err := json.Marshal(policy)
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: re-encode policy: %v", err))
	}
	if err := e.call(ctx, http.MethodPost, "/Users/"+userID+"/Policy", nil, full, nil); err != nil {
		return err
	}
	after, err := e.GetUser(ctx, userID)
	if err != nil {
		return err
	}
	var observed map[string]any
	if err := json.Unmarshal(after.Policy, &observed); err != nil {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin user policy read-back is not the pinned contract JSON: %v", err))
	}
	if observed["IsDisabled"] != disabled {
		return mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin disable write did not take effect for user %s: IsDisabled observed %v, want %v",
				userID, observed["IsDisabled"], disabled))
	}
	return nil
}

// FindUserByName 按名字找用户(naslo-ykch:供给半途失败后按内部登录名探
// 测上游既有用户的恢复探测面;名字不是关联键,稳定关联恒走映射,
// README §3)。实测钉死(真容器 12.1.0,2026-10-20):GET /Users 直接返回
// 裸用户行数组(含 Name/Id/Policy),不是 {"Items":[...]} 包装;精确串匹配,
// 不做大小写折叠——折叠会把变体名的外部用户拉进接管面。
func (e endpoint) FindUserByName(ctx context.Context, name string) (jellyfinUser, bool, error) {
	var users []jellyfinUser
	if err := e.call(ctx, http.MethodGet, "/Users", nil, nil, &users); err != nil {
		return jellyfinUser{}, false, err
	}
	for _, u := range users {
		if u.Name == name {
			return u, true, nil
		}
	}
	return jellyfinUser{}, false, nil
}

// classifyOccupyingUser 观测占用内部登录名的用户是否管理员(naslo-ykch:
// 管理员 = 非供给产物,typed 拒绝接管——管理员口令轮换越权)。策略行缺
// 席/不可解析 = 证据不可读,fail-closed typed 拒绝(原则 5),不猜。
func classifyOccupyingUser(u jellyfinUser) (isAdmin bool, err error) {
	if len(u.Policy) == 0 {
		return false, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin user %s (%q) answered without a policy; cannot classify the occupier of the internal login name", u.ID, u.Name))
	}
	var policy map[string]any
	if err := json.Unmarshal(u.Policy, &policy); err != nil {
		return false, mediaErr(errs.CodeDependencyBlocked, stateBackendContractMismatch,
			fmt.Sprintf("jellyfin user policy is not the pinned contract JSON: %v", err))
	}
	return policy["IsAdministrator"] == true, nil
}

// ResetUserPassword 把用户的后端口令轮换到调用方给的新材料。实测钉死
// (真容器 12.1.0,2026-10-20):POST /Users/{id}/Password 携带
// {"Id","NewPw","ResetPassword":false} 回 204,旧口令即死(401)、新口令
// 即活(200)——供给收敛接管时以此杀死占用者残留凭据(口令写面无读回
// 端点,204 ⇒ 生效的契约事实由 vertical_test.go 真容器腿持续守护:旧口
// 令死亡 + 收敛后 Quick Connect 供给会话可用逐字断言)。
func (e endpoint) ResetUserPassword(ctx context.Context, userID, newPassword string) error {
	body, err := json.Marshal(struct {
		ID            string `json:"Id"`
		NewPw         string `json:"NewPw"`
		ResetPassword bool   `json:"ResetPassword"`
	}{userID, newPassword, false})
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("jellyfin: encode password reset: %v", err))
	}
	return e.call(ctx, http.MethodPost, "/Users/"+userID+"/Password", nil, body, nil)
}

// stringSlice / sameStrings 是读回比对的私有助手。
func stringSlice(v any) ([]string, error) {
	raw, ok := v.([]any)
	if !ok {
		if v == nil {
			return []string{}, nil
		}
		return nil, fmt.Errorf("not a list")
	}
	out := make([]string, 0, len(raw))
	for _, e := range raw {
		s, ok := e.(string)
		if !ok {
			return nil, fmt.Errorf("list holds a non-string")
		}
		out = append(out, s)
	}
	return out, nil
}

func sameStrings(a, b []string) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}
