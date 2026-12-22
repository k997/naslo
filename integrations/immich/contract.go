package immich

// contract.go — 实例契约探针(§6.1 契约基线 + §6.3 初始化门)。两个
// 端点在固定版本 OpenAPI(v3.2.4)均不设 security(实机钉死见 apps 的
// immich_vertical_test):
//
//   - GET /api/server/version → ServerVersionResponseDto(major/minor/
//     patch 必填;prerelease 可选)——实例身份与 backend_version 观察;
//   - GET /api/server/config → ServerConfigDto(isInitialized 必填,
//     共 13 属性;本面只取 isInitialized,最小 DTO,§7.3)——"只有
//     isInitialized == false 且确认实例由 naslo 新建时才执行初始化写
//     入"(§6.3;已初始化或外部导入实例不得执行初始化写入,README
//     §4.1)。
//
// 版本判定是本包的 fail-closed 纯函数(README §10.1:未知版本不能仅因
// 健康端点成功就标记兼容):ServerVersion 只如实观测,兼容与否由
// JudgeContract 对照 SupportedContract 判定——观测与判定分离,健康
// 成功本身永远不构成兼容证据。

import (
	"context"
	"fmt"
	"log"
	"net/http"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// Version 是 ServerVersionResponseDto 的完整 DTO(固定版本 OpenAPI:
// major/minor/patch/prerelease 四属性全必填)。
type Version struct {
	Major      int    `json:"major"`
	Minor      int    `json:"minor"`
	Patch      int    `json:"patch"`
	Prerelease string `json:"prerelease,omitempty"`
}

// SupportedContract 是已验收的上游 API 契约标识(README §3 状态模型
// supported_contract 字段;§6.1 基线 Immich 3.2,实钉 ContractVersion
// 3.2.4)。与 jellyfin 的 contract.go 同形状:契约线内(补丁版差异)可
// 服务;跨线 = 契约外,typed UNSUPPORTED(backend_contract_mismatch)。
const SupportedContract = "immich-3.2"

// JudgeContract 是版本→契约兼容的 fail-closed 判定器(README §10.1:
// 未知版本不得仅因健康端点成功标记兼容)。3.2 线内的稳定补丁版(实钉
// 基线 3.2.4 及其补丁演进)在契约内;跨线(3.1/3.3/4.x)与一切
// prerelease 构建都不是已验收契约,一律 typed UNSUPPORTED,消息携带
// 观测版本(原则 5:诚实拒绝,不静默放行)。
func JudgeContract(v Version) error {
	if v.Major == 3 && v.Minor == 2 && v.Prerelease == "" {
		return nil
	}
	return errs.E(errs.CodeUnsupported,
		fmt.Sprintf("immich instance reports version %s, outside the accepted %s contract",
			v.String(), SupportedContract),
		"observedVersion", v.String(), "supportedContract", SupportedContract)
}

// String 是语义版本的唯一定宽呈现(major.minor.patch[-prerelease])。
func (v Version) String() string {
	if v.Prerelease == "" {
		return fmt.Sprintf("%d.%d.%d", v.Major, v.Minor, v.Patch)
	}
	return fmt.Sprintf("%d.%d.%d-%s", v.Major, v.Minor, v.Patch, v.Prerelease)
}

// ServerVersion 观测一个实例的版本;非 200 或体不是钉定形状 = typed
// DEPENDENCY_BLOCKED,消息携带观测事实。兼容与否由 JudgeContract 判定
// (观测与判定分离):健康端点(ping)成功本身不构成兼容证据,README
// §10.1。
func ServerVersion(ctx context.Context, client *http.Client, baseURL string) (Version, error) {
	resp, body, err := probeGet(ctx, client, baseURL, VersionPath)
	if err != nil {
		return Version{}, err
	}
	if resp.StatusCode != http.StatusOK {
		// 上游体词不进客户端信封,只进服务端日志(naslo-9n2z0,同
		// control.go upstreamStatusError 的信封纪律)。
		log.Printf("immich: upstream %s answered HTTP %d: body %q", VersionPath, resp.StatusCode, clipBody(body))
		return Version{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich version probe refused: HTTP %d", resp.StatusCode))
	}
	var v Version
	if err := jsonx.DecodeStrict(body, &v); err != nil {
		return Version{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich version body is not the pinned shape (v%s contract): %v", ContractVersion, err))
	}
	return v, nil
}

// ServerConfig 是 ServerConfigDto 的完整平面 DTO(固定版本 OpenAPI:
// 13 个标量属性,isInitialized 必填;全字段类型化是为 DecodeStrict 的
// 未知字段拒绝——契约钉定形状之外一概不受)。产品面(§6.3 初始化门)
// 只消费 IsInitialized;其余字段是钉定契约的惰性载荷,不越过本包。
type ServerConfig struct {
	ExternalDomain            string `json:"externalDomain"`
	IsInitialized             bool   `json:"isInitialized"`
	IsOnboarded               bool   `json:"isOnboarded"`
	LoginPageMessage          string `json:"loginPageMessage"`
	MaintenanceMode           bool   `json:"maintenanceMode"`
	MapDarkStyleURL           string `json:"mapDarkStyleUrl"`
	MapLightStyleURL          string `json:"mapLightStyleUrl"`
	MinFaces                  int    `json:"minFaces"`
	OAuthAccountManagementURL string `json:"oauthAccountManagementUrl"`
	OAuthButtonText           string `json:"oauthButtonText"`
	PublicUsers               bool   `json:"publicUsers"`
	TrashDays                 int    `json:"trashDays"`
	UserDeleteDelay           int    `json:"userDeleteDelay"`
}

// ObserveServerConfig 观测一个实例的初始化门;非 200 或体不是钉定形状 =
// typed DEPENDENCY_BLOCKED。
func ObserveServerConfig(ctx context.Context, client *http.Client, baseURL string) (ServerConfig, error) {
	resp, body, err := probeGet(ctx, client, baseURL, ConfigPath)
	if err != nil {
		return ServerConfig{}, err
	}
	if resp.StatusCode != http.StatusOK {
		// 上游体词不进客户端信封,只进服务端日志(naslo-9n2z0,同
		// control.go upstreamStatusError 的信封纪律)。
		log.Printf("immich: upstream %s answered HTTP %d: body %q", ConfigPath, resp.StatusCode, clipBody(body))
		return ServerConfig{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich config probe refused: HTTP %d", resp.StatusCode))
	}
	var c ServerConfig
	if err := jsonx.DecodeStrict(body, &c); err != nil {
		return ServerConfig{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("immich config body is not the pinned shape (v%s contract): %v", ContractVersion, err))
	}
	return c, nil
}
