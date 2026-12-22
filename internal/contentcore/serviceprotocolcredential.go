package contentcore

// serviceprotocolcredential.go — 协议凭据供给事实的服务通道记账面
// (naslo-rfi4y):Manager 进程执行的协议账号供给(当前唯一消费者 =
// SFTPGo 账号面 sftpFace.SetUser)在宿主供给(sftpgo_accounts 落行)成功
// 后,把 (protocol, name) 记账到 Core 的 identity_protocol_credentials——
// PROTOCOL 臂的发射门(「有协议凭据供给的 ACTIVE PROTOCOL 主体」)以此
// 行为事实源,SMB 链在 Core 侧直接记账(servicecredentials.go
// SupplySMBAccount),SFTP 的供给腿在 Manager,记账经本通道回 Core。
//
// 记账语义(identity.RecordProtocolCredential 的契约):记账不执行供给,
// 只记录「供给事件已在宿主腿上发生」;调用方契约 = 宿主效应先落、记账随
// 后(与 SMB 链同一「宿主效应后记账」次序)。重复记账是覆盖(upsert)。
//
// 名字解析的诚实边界:Manager 只持账号名(SFTPGo 账号面的动词形状),
// 不持主体 UID(identity 事实归 Core,TestManagerIdentityFactsStayCore
// Owned 的钉)。本面按 (source=LOCAL, name) 自然键解析主体:
//   - 命中 PROTOCOL 主体 → 记账(recorded=true);
//   - 命中 USER/其他类别 → 什么都不记,recorded=false——协议凭据供给行
//     是 PROTOCOL 专用结构(RecordProtocolCredential 的类别门同词);
//     USER 臂的发射不需要供给事实,其 SFTP 凭据供给由 Manager 自持的
//     sftpgo_accounts 直接承载,这里没有要记的账;
//   - 无此名 → recorded=false——无主体的名字不可能出现在授权行派生集
//     (发射面前提是主体+授权),它没有 PROTOCOL 发射门可开,记账无事可
//     记。缺席是决定性答案,不是错误(与 identity.LookupLoginPrincipal
//     的三态同判据)。
//   - 读失败 typed 上抛——解析不出「有没有」时不许按「没有」继续(纪律 5)。
//
// 协议词门:只有已接线且经本通道记账的供给面可写——当前唯一是 SFTP
// (SMB 的记账在 Core 编排链内直调,不经本通道;给 SMB 开通道记账 =
// 无宿主效应的第二写入口,fail-closed)。与派生读面的协议词门
// (newServiceSharingFace)同词形:「无接线的词形不派生/不记账」。
//
// 安全边界(servicereauth.go 同族):端点在 /api/v1/service/* 的服务令
// 牌门内(serviceface.go),调用方是持有部署共享秘密的 Manager 进程;
// 供给的终端主体与管理角色门在 Manager 侧 api 面(SharingFTPSFTPAuthorizer
// + §12 步升)已裁,Core 不重复裁决角色——授权语义 = 服务令牌对端进程
// (serviceidentity.go 同款裁决)。请求体只携带账号名与协议词,无凭据材料。

import (
	"fmt"
	"net/http"
	"strings"

	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// serviceProtocolCredentialBodyBytes 是记账请求体的体积预算(协议词 +
// 账号名,远小于 identity import 的 64 KiB 档;2 KiB 只挡畸形体)。
const serviceProtocolCredentialBodyBytes = 2 << 10

// serviceProtocolCredentialRequest 是记账请求体。name 是协议账号名
// (principals.name 对 LOCAL 来源即账号名;创建面与供给面同名字)。
type serviceProtocolCredentialRequest struct {
	Protocol string `json:"protocol"`
	Name     string `json:"name"`
}

// newServiceProtocolCredentialFace 构造记账端点子树(method+path 精确分
// 派)。调用方是持有部署服务令牌的 Manager 进程(服务门在外层)。
func newServiceProtocolCredentialFace(db *sqlite.DB) http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("POST /api/v1/service/sharing/protocol-credential", func(w http.ResponseWriter, r *http.Request) {
		var req serviceProtocolCredentialRequest
		if !decodeServiceJSON(w, r, &req, serviceProtocolCredentialBodyBytes) {
			return
		}
		protocol := strings.ToUpper(strings.TrimSpace(req.Protocol))
		name := strings.TrimSpace(req.Name)
		if protocol != identity.ProtocolSFTP {
			writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("sharing: protocol %q has no wired supply leg that records through this channel; recordable here: SFTP only", protocol),
				"field", "protocol"))
			return
		}
		if name == "" {
			writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
				"sharing: the protocol credential recording requires an account name", "field", "name"))
			return
		}
		p, err := identity.FindPrincipal(r.Context(), db, identity.SourceLocal, name)
		switch {
		case errs.Is(err, errs.CodeNotFound):
			// 无此名:决定性「无事可记」(诚实缺席,不是错误)。
			writeLedgerJSON(w, http.StatusOK, map[string]any{"recorded": false})
			return
		case err != nil:
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		if p.Type != identity.TypeProtocol {
			// USER/其他类别:协议供给事实是 PROTOCOL 专用结构,没有要记的账。
			writeLedgerJSON(w, http.StatusOK, map[string]any{"recorded": false})
			return
		}
		if err := identity.RecordProtocolCredential(r.Context(), db, p.UID, protocol); err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		writeLedgerJSON(w, http.StatusOK, map[string]any{"recorded": true})
	})
	return mux
}
