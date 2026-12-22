package contentcore

// servicecredentials.go — PROTOCOL 供给腿的 Core 侧(naslo-7i4z;
// architecture.md §6.1/§1.1;naslo-lxg8 第 3 条预留的出射面随本票落地):
// 三件事,一个文件——
//
//  1. 统一账户视图的 PROTOCOL 适配器(managerProtocolAccounts,实现
//     api.ProtocolAccountAdminSurface):供给/启停/撤回/删除的多腿宿主
//     效应编排(passdb establish → 控制面记账 → SMB 配置收敛 → 逐项读
//     回,cmd/nasd(已退役,naslo-mht4)/protocol_accounts.go 的 split 镜像),身份域事实全部
//     经本进程的既有域函数读写 Core 库。
//  2. 凭据出射客户端(managerSMBAccounts,Core→Manager loopback):单账
//     号按需出射 + 无秘密的协调读(gates/reconcile/id-proof)。
//  3. service sharing 子树(/api/v1/service/sharing):SMB/SFTP/WEBDAV 渲
//     授权行的派生读面(Manager 渲染输入的授权行事实源;派生单点语义过
//     渡复制自 cmd/nasd(已退役,naslo-mht4)/storage_access_derive.go,nasd Phase 5 退役后本
//     面是唯一实现)。naslo-ipkw7.2 起 SFTP 词形放开(SFTPGo 面的授权行
//     事实源),naslo-ha7bc 起 WEBDAV 词形放开(WebDAV 面的授权行事实
//     源),三个词形共用同一派生函数。
//
// ── 凭据出射安全设计(裁决全文,与提交信息同文)────────────────────
//
// 路径:Admin 密码 → Core 的统一账户 API(api 层既有门:会话 + admin 角
// 色 + §12 reauth 步升 + 事后审计行,材料永不入审计)→ 本适配器内存瞬
// 间持有 → 单账号按需出射(loopback POST,服务令牌 + 服务级 actor 头)
// → Manager 的 SMB 账号服务面(sharingsmbaccounts.go)→ smb.Sync 的
// stdin 秘密卫生(helper SO_PEERCRED 动作族)→ 即弃。
//
//   - 最小暴露:出射动词只携带单账号(一个主体的 Unix 绑定 + 本次动作
//     的密码);没有列表出射、没有批量动词、没有查询型出射(本客户端的
//     GET 只有无秘密的 gates 读)。密码不落盘:Core 侧适配器 defer
//     clear;Naslo 不保存 SMB 明文密码或 NT hash(§6.1 既有裁决,v051
//     表结构同证——供给事实行无材料列)。
//   - 不落日志/错误:本文件的错误文本只携带状态码与路径,从不携带请求
//     体或应答体字节(出射失败的非 2xx 应答按 INTERNAL 结算,不回显原
//     文——与 coreclient 通道的折算不同,这里被转发的字节可能是密码的
//     回显面,fail-closed)。
//   - 审计行:管理动作的审计在 api 层既有发射(credential.set/reset/
//     remove,三态如实,operation 词汇外照实记中性事实)——本适配器不
//     重复记账同一事件,也不给出射单独造第二张账。
//   - Manager 侧不缓存落盘:Manager 的代次账本(smb_account_gates)只存
//     状态与代次(providers/smb account_ledger.go 文件头纪律);密码的
//     唯一宿主事实是 passdb 本身。
//   - 通道信任域:loopback + 服务令牌,与既有服务令牌传输(managerproxy
//     每请求携带部署秘密)同信任域;Core 与 Manager 同宿主,监听门
//     (loopback-only)是暴露面边界。
//
// ── 多腿编排的三态结算(operation 纪律)────────────────────────────
//
// 逐腿 SUCCEEDED/FAILED/UNCERTAIN,汇总词与 nasd 同(protocolOverall):
// 任一 FAILED = FAILED;任一非 SUCCEEDED = UNCERTAIN。UNCERTAIN 靠观察
// 收口:passdb 窗口的观察结算在 Manager 侧代次账本 + smb.Sync 的恢复逻
// 辑(NX-0048 门;下一次显式动作先观察解决上一窗,永不盲重试);控制面
// 供给事实只在 passdb 腿 SUCCEEDED 后记账(RecordProtocolCredential),
// 失败/不明都不记——记账与宿主效果两条腿不互相冒充。编排顺序与 nasd 逐
// 字同构:先改主体状态(授权派生随行)、再 passdb、再记账、再收敛、最
// 后读回——收敛读的授权行派生(本文件第 3 件事)因此能看到新记账的供给
// 事实,供给动作当场收敛而不是等下一轮渲染。
//
// ── 两本账的归属与合流(裁决)──────────────────────────────────────
//
//   - 代次门账本(smb_account_gates)归 Manager 库:「查门→宿主写→记
//     账」窗的串行化依赖 sqlite 写事务与宿主效应同进程,跨进程拆窗 =
//     门语义失效(NX-0048)。Manager 库跑完整迁移链,本表自 v024 在场。
//   - 供给事实(identity_protocol_credentials)归 Core 库(§1.1;v051)。
//     Manager 零 identity 写(identity_support_absent_test.go 的零行钉
//     保持:principals/credentials 在 Manager 库恒零)。
//   - 统一账户视图 = Core 事实 ⊕ Manager 门态:列表在本适配器内做一次
//     gates 通道读合并(Unix UID 寻址);Manager 不可达 = 整份列表
//     typed SERVER_BUSY fail-closed,绝不带半猜的行继续(纪律 5;api
//     层「任一行读取失败 typed 拒绝整份列表」同词)。
//
// ── 出射请求的授权形状(裁决)──────────────────────────────────────
//
// 出射客户端携带服务级 actor 头(core-smb-supply/ADMIN):api 层的
// ProtocolAccountAdminSurface 契约不携带终端主体(接口固定,nasd 共用),
// 适配器取不到 admin UID;终端主体的会话/admin/reauth 门已在 Core 侧完
// 成,actor 头如实声明「执行体是 Core 服务进程本身」,不伪造用户 UID。
// Manager 面的 admin 角色门(sharingsmbaccounts.go)是浏览器代理路径
// (/api/v1/manager/* → Manager /api/v1/*,真实 actor 头)的独立鉴权
// (§1.1「Manager 的每个 API 在服务端独立鉴权」),服务级 actor 对它如
// 实通过——它声明的就是进程事实。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"strings"
	"time"

	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/rights"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/ftpsftp"
	"naslo/internal/providers/smb"
	"naslo/internal/providers/webdav"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ── 1. service sharing 子树(SMB 渲染授权行的派生读面)────────────────

// serviceSharingAccessPath 是授权行派生读面的挂载路径(服务令牌门内;
// Manager 侧客户端 coreclient_sharing.go 同词钉住,任一侧漂移即红)。
const serviceSharingAccessPath = "/api/v1/service/sharing/protocol-access"

// newServiceSharingOverlay 把 service sharing 子树叠在既有服务协调面前
// (naslo-7i4z 组合点):最长前缀胜出,sharing 子树归本文件,其余
// /api/v1/service/* 原样委托既有协调面(storage/identity 两子树行为零变
// 化)。manager 接线缺席(Core-only 部署)= overlay 不可存在:授权行派
// 生读面的唯一消费者是 Manager 的 SMB 渲染面,通道上无消费者的读面不是
// 诚实能力(lessons 原则 10)——原样返回 inner。
func newServiceSharingOverlay(db *sqlite.DB, manager *ManagerProxyWiring, inner http.Handler) http.Handler {
	if manager == nil {
		return inner
	}
	mux := http.NewServeMux()
	sharingFace := newServiceSharingFace(db)
	mux.Handle("/api/v1/service/sharing", sharingFace)
	mux.Handle("/api/v1/service/sharing/", sharingFace)
	mux.Handle("/api/v1/service/", inner)
	return mux
}

// newServiceSharingFace 构造授权行派生读面(method+path 精确分派)。调用
// 方是持有部署服务令牌的 Manager 进程(newServiceFace 的门在外层)。
func newServiceSharingFace(db *sqlite.DB) http.Handler {
	mux := http.NewServeMux()
	// SFTP 供给事实记账(naslo-rfi4y):Manager 的 SFTPGo 账号供给面落
	// sftpgo_accounts 后把 (SFTP, name) 记回——PROTOCOL 臂的发射门以此为
	// 事实源。与 protocol-access 同面同门(服务令牌在外层 newServiceFace)。
	mux.Handle("POST /api/v1/service/sharing/protocol-credential", newServiceProtocolCredentialFace(db))
	mux.HandleFunc("GET /api/v1/service/sharing/protocol-access", func(w http.ResponseWriter, r *http.Request) {
		spaceUID := strings.TrimSpace(r.URL.Query().Get("space"))
		protocol := strings.ToUpper(strings.TrimSpace(r.URL.Query().Get("protocol")))
		// folder 参数(naslo-0fohz):提供时按文件夹级授权覆盖派生该
		// folder 的协议面授权行(EffectiveFolderAccess;行 access 可为
		// RW 或 RO)。folder 的求值锚是 folder 行自身(覆盖行 + 所属空间
		// 底座),space 参数在 folder 路径只作配对陈述——错配不会放大
		// 授权:行集恒从 folder 事实求值,不读 space 参数。存在性锚先行:
		// 缺席/墓碑 typed NOT_FOUND(与 folder 事实投影面同一折算——派生
		// 面对缺席对象回「空行集」会把视图过期伪装成「无人被授权」)。
		folderUID := strings.TrimSpace(r.URL.Query().Get("folder"))
		if folderUID != "" {
			if err := requireFolderGrantTarget(r.Context(), db, folderUID); err != nil {
				writeManagerProxyError(w, asTypedErr(err))
				return
			}
		}
		if spaceUID == "" {
			writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
				"sharing: the protocol access query requires a space uid", "field", "space"))
			return
		}
		// 协议词门:只有本装配已接线的协议面(SMB/SFTP/WEBDAV)可派生——
		// 其他词形没有消费者,派生它们等于无主授权行出口(fail-closed,
		// 不发)。naslo-ipkw7.2:SFTP 臂随 Manager 的 SFTPGo 生产面接线放
		// 开;naslo-ha7bc:WEBDAV 臂随 Manager 的 WebDAV 生产面接线放开,
		// 与 SMB/SFTP 臂共用同一派生函数(零第二套授权语义)。
		if protocol != identity.ProtocolSMB && protocol != identity.ProtocolSFTP && protocol != identity.ProtocolWebDAV {
			writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("sharing: protocol %q has no wired render leg on this assembly; access rows are derivable for %s, %s and %s only", protocol, identity.ProtocolSMB, identity.ProtocolSFTP, identity.ProtocolWebDAV),
				"field", "protocol"))
			return
		}
		rows, err := protocolAccessRows(r.Context(), db, spaceUID, protocol, folderUID)
		if err != nil {
			writeManagerProxyError(w, asTypedErr(err))
			return
		}
		writeLedgerJSON(w, http.StatusOK, map[string]any{"rows": rows})
	})
	return mux
}

// protocolAccessRow 是派生出的一条协议面授权行(通道投影:账号名 → 产品
// 访问级)。空间级派生(naslo-oivm.4 语义)行 access 恒 RW——Storage 授权
// 的一级词汇,RO/DENY 随 share_grants 退役,nasd storageAccessRow 同形;
// 文件夹级派生(naslo-0fohz,folder 参数路径)行 access 可为 RW 或 RO——
// 文件夹覆盖词汇(storage.FolderAccessReadWrite/ReadOnly,字面与
// rights.ProductAccess 同词)。
type protocolAccessRow struct {
	Username string `json:"username"`
	Access   string `json:"access"`
}

// protocolAccessRows 派生一个空间(或空间内一个文件夹)在给定协议上的协
// 议面授权行(naslo-oivm.4/naslo-8pdi 的派生语义;过渡复制自 cmd/nasd(已
// 退役,naslo-mht4)/storage_access_derive.go storageAccessRows——nasd
// Phase 5 退役后本面是唯一实现,纪律注释保留):
// USER 臂——RoleAdmin 的 ACTIVE USER 无条件发射(§6.1 能力矩阵「SMB 文件
// 访问:NAS Admin=全部 Storage」),其余 ACTIVE USER 按维度判定——
// folderUID 空 = 空间级(storage.EffectiveStorageRW 判定,行恒 RW);
// folderUID 非空 = 文件夹级(storage.EffectiveFolderAccess 判定,行 RW/RO
// 随覆盖);PROTOCOL 臂——有该协议凭据供给的 ACTIVE PROTOCOL 主体经同一
// 维度判定后发射(无供给不发射;协议账户无产品角色轴,无 admin 臂)。
// 求值零缓存(逐用户逐次读库);证据通道失效 fail-closed 上抛(纪律 5)。
func protocolAccessRows(ctx context.Context, db *sqlite.DB, spaceUID, protocol, folderUID string) ([]protocolAccessRow, error) {
	accounts, err := identity.ListUserAccounts(ctx, db, false)
	if err != nil {
		return nil, err
	}
	out := make([]protocolAccessRow, 0, len(accounts))
	names := map[string]string{}
	// 形状门按协议分派(naslo-rfi4y):派生哪个协议的授权行,名字就必须可
	// 被哪个协议面渲染——SMB 臂 smb.ValidateAccountName,SFTP 臂
	// ftpsftp.ValidateUsername(与 Manager 供给边界的渲染入口同一判定)。
	// 词表外的实参 fail-closed(无接线的协议没有形状门,派生等于无主出口;
	// 生产面在端点协议词门后就进不来,这里兜住直接调用)。contentcore 是
	// 装配层,import providers 与同文件既有的 smb 门同一分层(archtest 的
	// 规则 (a)-(f) 均不覆盖装配层)。
	validateAccountShape := func(protocol, name string) error {
		switch protocol {
		case identity.ProtocolSMB:
			return smb.ValidateAccountName(name)
		case identity.ProtocolSFTP:
			return ftpsftp.ValidateUsername(name)
		case identity.ProtocolWebDAV:
			return webdav.ValidatePrincipal(name)
		default:
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("protocol access derivation: protocol %q has no wired shape gate on this assembly", protocol),
				"field", "protocol")
		}
	}
	// emitAccount 是两臂共用的发射腿:授权判定(空间级 credentialCovered /
	// 文件夹级 EffectiveFolderAccess)→ 账号形状门(名字必须可被本协议面
	// 渲染;创建面已拒越形名,但 LINUX_LOCAL 导入等原始主体路径仍可携带
	// ——单点点名拒收)→ 跨臂一致性门(同账号名大小写不敏感唯一;一个
	// 账号门不能背两份授权)→ 授权行(空间级恒 RW;文件夹级 RW/RO 随
	// 覆盖词汇,fail-closed 折算)。
	emitAccount := func(name, uid, role string) error {
		if err := validateAccountShape(protocol, name); err != nil {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("protocol access derivation: principal %s carries account name %q that the %s protocol face cannot render (%v); disable the principal or drop its grant to unblock the face", uid, name, protocol, err),
				"spaceUid", spaceUID, "account", name, "principalUid", uid)
		}
		var emit bool
		var access rights.ProductAccess
		if folderUID == "" {
			covered, err := credentialCovered(ctx, db, uid, role, spaceUID)
			if err != nil {
				return err
			}
			emit, access = covered, rights.AccessReadWrite
		} else {
			word, covered, err := storage.EffectiveFolderAccess(ctx, db, folderUID, uid)
			if err != nil {
				return err
			}
			emit = covered
			switch rights.ProductAccess(word) {
			case rights.AccessReadWrite, rights.AccessReadOnly:
				access = rights.ProductAccess(word)
			default:
				if covered {
					// 求值器宣称覆盖但词汇外字面:域不变量破坏,fail-closed
					// 上抛(不发半猜的行)。
					return errs.E(errs.CodeInternal,
						fmt.Sprintf("protocol access derivation: folder %s evaluation for %s returned access %q outside the product vocabulary", folderUID, uid, word),
						"folderUid", folderUID, "account", name)
				}
				access = rights.AccessReadWrite // !emit 时占位,不发射
			}
		}
		if !emit {
			return nil
		}
		if prev, dup := names[strings.ToLower(name)]; dup && prev != uid {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("protocol access derivation: principals %s and %s share the account name %q (case-insensitive); one gate cannot carry two grants", prev, uid, name),
				"spaceUid", spaceUID, "account", name)
		}
		names[strings.ToLower(name)] = uid
		out = append(out, protocolAccessRow{Username: name, Access: string(access)})
		return nil
	}
	for _, acc := range accounts {
		// USER 臂候选 = ACTIVE USER(停用主体不是可供给的账号;APP 主体无
		// 协议账号,不在本面发射)。
		if acc.State != identity.StateActive || acc.Type != identity.TypeUser {
			continue
		}
		if err := emitAccount(acc.Name, acc.UID, acc.Role); err != nil {
			return nil, err
		}
	}
	// PROTOCOL 臂:有该协议凭据供给的 ACTIVE PROTOCOL 主体,同一授权判定、
	// 同一一致性门。协议词形外的实参空集(记录面 CHECK 是唯一写入口)。
	protocolAccounts, err := identity.ListProtocolAccounts(ctx, db, protocol)
	if err != nil {
		return nil, err
	}
	for _, acc := range protocolAccounts {
		if acc.State != identity.StateActive {
			continue
		}
		if err := emitAccount(acc.Name, acc.UID, ""); err != nil {
			return nil, err
		}
	}
	return out, nil
}

// credentialCovered 是空间级派生的授权判定(nasd storageCovered 同文):
// admin(RoleAdmin)无条件覆盖,其余主体经 storage.EffectiveStorageRW
// 判定空间是否被有效 RW 覆盖(直接 ∪ 组展开 ∪ 父级继承)。文件夹级派生
// 的判定是 storage.EffectiveFolderAccess(覆盖 → 空间底座 → 无,admin
// 恒 RW),见 protocolAccessRows。

// requireFolderGrantTarget 是 folder 参数的存在性锚(求值前置):引用
// 不存在或已墓碑的 folder 是 typed NOT_FOUND——与 folder 事实投影面
// (只投射 Active,缺席与墓碑同折算)同一语义;派生面对缺席对象回
// 「空行集」会把视图过期伪装成「无人被授权」(fail-open,禁)。
func requireFolderGrantTarget(ctx context.Context, db *sqlite.DB, folderUID string) error {
	var status string
	err := db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetFolderStorageGrantFolder(ctx, folderUID)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "shared folder not found", "folderUid", folderUID)
		}
		if err != nil {
			return fmt.Errorf("sharing: load shared folder %s: %w", folderUID, err)
		}
		status = row.Status
		return nil
	})
	if err != nil {
		return err
	}
	if status != sharing.FolderActive {
		return errs.E(errs.CodeNotFound, "shared folder not found", "folderUid", folderUID)
	}
	return nil
}
func credentialCovered(ctx context.Context, db *sqlite.DB, uid, role, spaceUID string) (bool, error) {
	if role != identity.RoleAdmin {
		set, err := storage.EffectiveStorageRW(ctx, db, uid)
		if err != nil {
			return false, err
		}
		_, ok := set[spaceUID]
		return ok, nil
	}
	return true, nil
}

// ── 2. 凭据出射客户端(Core→Manager loopback)────────────────────────

// managerSMBAccountsPath 是 Manager 侧 SMB 账号服务面的基路径
// (sharingsmbaccounts.go 同词钉住;任一侧漂移即红)。
const managerSMBAccountsPath = "/api/v1/sharing/smb"

// smbAccountsCallTimeout 是出射动作的单请求预算:establish 的宿主腿含
// useradd/smbpasswd spawn 与有界重观察,秒级预算会掐断合法收口——分钟
// 级只挡挂死(nasd 的同步编排无超时;通道上给进程级上限)。
const smbAccountsCallTimeout = 60 * time.Second

// managerSMBAccounts 是凭据出射与无秘密协调读的客户端(零状态,并发安
// 全;wiring 是 Manager 代理的同一部署事实:loopback 基址 + 服务令牌)。
type managerSMBAccounts struct {
	wiring *ManagerProxyWiring
}

// serviceActorUID/Role 是出射请求的服务级 actor 头(裁决见文件头「出射
// 请求的授权形状」:如实声明执行体是 Core 服务进程,不伪造用户 UID)。
const (
	serviceActorUID  = "core-smb-supply"
	serviceActorRole = identity.RoleAdmin
)

// smbAccountTarget 是出射动作的单账号寻址体(Manager 侧同形镜像)。
type smbAccountTarget struct {
	PrincipalUID string `json:"principalUid"`
	UnixName     string `json:"unixName"`
	UnixUID      int64  `json:"unixUid"`
	UnixGID      int64  `json:"unixGid"`
}

// managerSMBReceipt 是 Manager 宿主动作回执的通道镜像(providers/smb
// AccountReceipt 的投影字段;三态词汇逐字透传)。
type managerSMBReceipt struct {
	State      string   `json:"state"`
	Operation  string   `json:"operation"`
	Acked      bool     `json:"acked"`
	Generation int64    `json:"generation"`
	Outcome    string   `json:"outcome"`
	Completed  []string `json:"completed"`
	Detail     string   `json:"detail"`
}

// managerSMBConnection 是 disable 连接终止腿的回执镜像(share 范围三态;
// unresolved 是未了结范围的逐 share 聚合文本)。
type managerSMBConnection struct {
	Outcome    string `json:"outcome"`
	Detail     string `json:"detail"`
	Unresolved string `json:"unresolved,omitempty"`
}

// managerSMBReconcile 是协议面收敛回执的通道镜像(三态 + 五态产品词)。
type managerSMBReconcile struct {
	State  string `json:"state"`
	Status string `json:"status"`
	Detail string `json:"detail"`
}

// managerSMBGate 是代次账本行的通道镜像(只读;账本从不携带凭据材料)。
type managerSMBGate struct {
	UID        int64  `json:"uid"`
	State      string `json:"state"`
	Generation int64  `json:"generation"`
	Operation  string `json:"operation"`
	Outcome    string `json:"outcome"`
	Detail     string `json:"detail"`
}

// call 是出射通道的单一执行点:JSON 体(可为 nil)→ 服务令牌 + 服务级
// actor 头 → 预算内单请求。错误纪律(裁决):错误文本只携带状态码与路
// 径——出射动词的请求体可能含密码、非 2xx 应答体可能是它的回显面,字节
// 都不过本函数的错误通道(fail-closed;与 coreclient 的「原文随行」折算
// 在此刻意不同)。
func (m *managerSMBAccounts) call(ctx context.Context, method, path string, body any, out any) error {
	u := m.wiring.BaseURL.JoinPath(path)
	var reader io.Reader
	if body != nil {
		raw, err := json.Marshal(body)
		if err != nil {
			return errs.E(errs.CodeInternal, fmt.Sprintf("smb supply: encode the %s request: %v", path, err))
		}
		reader = strings.NewReader(string(raw))
	}
	req, err := http.NewRequestWithContext(ctx, method, u.String(), reader)
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("smb supply: build the %s request: %v", path, err))
	}
	req.Header.Set(ManagerServiceTokenHeader, m.wiring.Token)
	req.Header.Set(ManagerActorUIDHeader, serviceActorUID)
	req.Header.Set(ManagerActorRoleHeader, serviceActorRole)
	if body != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	client := &http.Client{Timeout: smbAccountsCallTimeout}
	resp, err := client.Do(req)
	if err != nil {
		return errs.E(errs.CodeServerBusy,
			fmt.Sprintf("smb supply: the NAS manager is unreachable (%s %s)", method, path))
	}
	defer func() { _ = resp.Body.Close() }()
	raw, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("smb supply: read the %s reply: %v", path, err))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		// typed 信封逐字重建;信封缺席/解码失败按 INTERNAL 结算并只携带
		// 状态码——应答原文不过错误通道(可能是密码回显面)。
		var env errs.Envelope
		if jerr := json.Unmarshal(raw, &env); jerr == nil && env.Error.Code != "" {
			return &errs.Error{Code: env.Error.Code, Message: env.Error.Message, Details: env.Error.Details}
		}
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("smb supply: the manager answered %d on %s with an unpinned body", resp.StatusCode, path))
	}
	if out == nil {
		return nil
	}
	if err := jsonx.DecodeStrict(raw, out); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("smb supply: the manager %s reply is not the pinned envelope (status %d)", path, resp.StatusCode))
	}
	return nil
}

// establish 出射凭据建立/重置(单账号;body 含密码——本方法栈帧外不持
// 有它的任何拷贝,marshal 后的原始字节随请求体由 HTTP 栈持有至请求结束,
// 进程内无第二份持久化)。
func (m *managerSMBAccounts) establish(ctx context.Context, target smbAccountTarget, password string) (managerSMBReceipt, error) {
	var doc struct {
		Receipt managerSMBReceipt `json:"receipt"`
	}
	err := m.call(ctx, http.MethodPost, managerSMBAccountsPath+"/accounts/establish",
		map[string]any{
			"principalUid": target.PrincipalUID, "unixName": target.UnixName,
			"unixUid": target.UnixUID, "unixGid": target.UnixGID,
			"password": password,
		}, &doc)
	if err != nil {
		return managerSMBReceipt{}, err
	}
	return doc.Receipt, nil
}

// setState 出射 passdb 启停(含 Manager 侧 disable 的连接终止腿)。
func (m *managerSMBAccounts) setState(ctx context.Context, target smbAccountTarget, enabled bool) (managerSMBReceipt, managerSMBConnection, error) {
	var doc struct {
		Receipt    managerSMBReceipt    `json:"receipt"`
		Connection managerSMBConnection `json:"connection"`
	}
	err := m.call(ctx, http.MethodPost, managerSMBAccountsPath+"/accounts/state",
		map[string]any{
			"principalUid": target.PrincipalUID, "unixName": target.UnixName,
			"unixUid": target.UnixUID, "unixGid": target.UnixGID,
			"enabled": enabled,
		}, &doc)
	if err != nil {
		return managerSMBReceipt{}, managerSMBConnection{}, err
	}
	return doc.Receipt, doc.Connection, nil
}

// withdraw 出射 passdb 凭据撤回(Unix 身份绑定按 §6.1 保留)。
func (m *managerSMBAccounts) withdraw(ctx context.Context, target smbAccountTarget) (managerSMBReceipt, error) {
	var doc struct {
		Receipt managerSMBReceipt `json:"receipt"`
	}
	err := m.call(ctx, http.MethodPost, managerSMBAccountsPath+"/accounts/withdrawal",
		map[string]any{
			"principalUid": target.PrincipalUID, "unixName": target.UnixName,
			"unixUid": target.UnixUID, "unixGid": target.UnixGID,
		}, &doc)
	if err != nil {
		return managerSMBReceipt{}, err
	}
	return doc.Receipt, nil
}

// gates 读代次账本全表(统一账户视图的合流源)。
func (m *managerSMBAccounts) gates(ctx context.Context) ([]managerSMBGate, error) {
	var doc struct {
		Gates []managerSMBGate `json:"gates"`
	}
	err := m.call(ctx, http.MethodGet, managerSMBAccountsPath+"/accounts/gates", nil, &doc)
	if err != nil {
		return nil, err
	}
	return doc.Gates, nil
}

// reconcile 出射协议面收敛(无秘密的显式动词;供给记账之后的收敛点)。
func (m *managerSMBAccounts) reconcile(ctx context.Context) (managerSMBReconcile, error) {
	var doc struct {
		Reconcile managerSMBReconcile `json:"reconcile"`
	}
	err := m.call(ctx, http.MethodPost, managerSMBAccountsPath+"/reconcile", map[string]any{}, &doc)
	if err != nil {
		return managerSMBReconcile{}, err
	}
	return doc.Reconcile, nil
}

// proveID 出射协议账号数字 ID 的宿主占用证明:proved=true 未占用;
// proved=false 确定被占用(Core 烧号续配,确定性事实不是错误);其余
// typed 拒绝(NSS 无法证明或查询通道失效——分配面拒绝创建,fail-closed)。
func (m *managerSMBAccounts) proveID(ctx context.Context, id int64) (bool, string, error) {
	var doc struct {
		Proved bool   `json:"proved"`
		Reason string `json:"reason"`
	}
	err := m.call(ctx, http.MethodPost, managerSMBAccountsPath+"/protocol-id-proof",
		map[string]any{"id": id}, &doc)
	if err != nil {
		return false, "", err
	}
	return doc.Proved, doc.Reason, nil
}

// ── 3. 统一账户视图的 PROTOCOL 适配器(naslo-7i4z split 形态)────────

// managerProtocolAccounts 实现 api.ProtocolAccountAdminSurface:身份域事
// 实经既有域函数读写 Core 库,passdb 宿主效应经出射客户端委派 Manager,
// 编排顺序与 nasd 的 protocolAccountAdminAdapter 逐字同构。组装点在
// wiring.go(cfg.Manager 在场才注入;Core-only 部署保持 nil——api 面对
// PROTOCOL 动作 typed 拒绝,诚实缺席)。
type managerProtocolAccounts struct {
	db        *sqlite.DB
	allocator *identity.Allocator
	manager   *managerSMBAccounts
}

var _ api.ProtocolAccountAdminSurface = managerProtocolAccounts{}

// ListIdentityAccounts 是统一账户视图:USER/PROTOCOL 行来自 Core 库的
// identity.ListIdentityAccounts(gate 列在本库恒空——代次账本归
// Manager),门态经一次 gates 通道读按 Unix UID 合流;includeApps 补 APP
// 行。Manager 不可达 = 整份列表 typed SERVER_BUSY(「任一行读取失败
// typed 拒绝整份列表」的通道延伸;半猜的门态是 fail-open)。
func (a managerProtocolAccounts) ListIdentityAccounts(ctx context.Context, includeApps bool) ([]api.UserAccountView, error) {
	rows, err := identity.ListIdentityAccounts(ctx, a.db)
	if err != nil {
		return nil, err
	}
	gates, err := a.manager.gates(ctx)
	if err != nil {
		return nil, err
	}
	byUID := make(map[int64]managerSMBGate, len(gates))
	for _, g := range gates {
		byUID[g.UID] = g
	}
	out := make([]api.UserAccountView, 0, len(rows))
	for _, row := range rows {
		view := api.UserAccountView{
			UID: row.UID, Source: row.Source, Type: row.Type, Name: row.Name,
			State: row.State, Role: row.Role, CreatedAt: jsonx.FormatTime(row.CreatedAt),
			SMBSupplied: row.SMBSupplied, UnixName: row.UnixName, UnixUID: row.UnixUID,
			UnixGID: row.UnixGID,
		}
		if g, ok := byUID[row.UnixUID]; ok {
			view.SMBGateState = g.State
			view.SMBOperation = g.Operation
			view.SMBOutcome = g.Outcome
			view.SMBDetail = g.Detail
		}
		out = append(out, view)
	}
	if includeApps {
		apps, err := identity.ListUserAccounts(ctx, a.db, true)
		if err != nil {
			return nil, err
		}
		for _, row := range apps {
			if row.Type != identity.TypeApp {
				continue
			}
			out = append(out, api.UserAccountView{
				UID: row.UID, Source: row.Source, Type: row.Type, Name: row.Name,
				State: row.State, Role: row.Role, CreatedAt: jsonx.FormatTime(row.CreatedAt),
			})
		}
	}
	return out, nil
}

// CreateProtocolAccount 创建 PROTOCOL 主体:名字形状门(与账号供给字母
// 表同门)→ 数字 ID 分配(分配器归 Core 库;「未被宿主 NSS 占用」的证明
// 经出射客户端委派 Manager——naslo-ecg1 的 split 形态;确定被占用的候选
// 烧号续配,无法证明 = 拒绝创建)→ 原子落主体 + Unix 绑定。
func (a managerProtocolAccounts) CreateProtocolAccount(ctx context.Context, name string) (api.PrincipalView, error) {
	if a.db == nil || a.allocator == nil {
		return api.PrincipalView{}, errs.E(errs.CodeInternal, "identity: protocol account allocator is unavailable")
	}
	if err := smb.ValidateAccountName(name); err != nil {
		return api.PrincipalView{}, errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("identity: SMB account name: %v", err), "field", "name")
	}
	uid, err := a.allocateProvedProtocolID(ctx)
	if err != nil {
		return api.PrincipalView{}, err
	}
	gid, err := a.allocateProvedProtocolID(ctx)
	if err != nil {
		return api.PrincipalView{}, err
	}
	p, err := identity.CreateProtocolAccountWithUnixBinding(ctx, a.db, name, uid, gid)
	if err != nil {
		return api.PrincipalView{}, err
	}
	return assembly.ImportedPrincipalViewOf(p), nil
}

// allocateProvedProtocolID 保持分配器的单调历史,烧掉任何被宿主占用的候
// 选(nasd allocateUnusedProtocolID 的 split 形态:占用证明是宿主本地事
// 实,经出射客户端委派 Manager;ID 数值本身 kind-blind,两个命名空间都
// 未占用才能成为 UID 或 GID)。Manager 不可达/无法证明 = typed 拒绝——
// 证明不了「未占用」就不许分配(纪律 5,绝不当作未占用继续)。
func (a managerProtocolAccounts) allocateProvedProtocolID(ctx context.Context) (int64, error) {
	for {
		id, err := a.allocator.Allocate(ctx)
		if err != nil {
			return 0, err
		}
		if id > 1<<31-1 {
			return 0, errs.E(errs.CodeDependencyBlocked, "identity: allocated SMB Unix ID exceeds the host range; numeric IDs remain reserved")
		}
		proved, reason, err := a.manager.proveID(ctx, id)
		if err != nil {
			return 0, err
		}
		if !proved && reason == "occupied" {
			continue
		}
		if !proved {
			return 0, errs.E(errs.CodeInternal,
				fmt.Sprintf("identity: the manager refused to prove unix id %d unoccupied (reason %q); allocation is refused", id, reason))
		}
		return id, nil
	}
}

// AccountType 折算主体类别(api 层的 PROTOCOL 分派依据;主体存在性事实)。
func (a managerProtocolAccounts) AccountType(ctx context.Context, uid string) (string, error) {
	p, err := identity.GetPrincipal(ctx, a.db, uid)
	if err != nil {
		return "", err
	}
	return p.Type, nil
}

// SetProtocolAccountState 停用/启用编排(nasd 同构):主体状态(Core 库
// ——授权派生随行)→ passdb 启停出射(有供给事实才动宿主)→ 配置收敛
// 出射 → 主体与供给/门态读回。逐腿三态,汇总词如实。
func (a managerProtocolAccounts) SetProtocolAccountState(ctx context.Context, uid, state string) (api.SMBAccountEffectView, error) {
	if state != identity.StateActive && state != identity.StateDisabled {
		return api.SMBAccountEffectView{}, errs.E(errs.CodeSchemaInvalid, "identity: state must be ACTIVE or DISABLED", "field", "state")
	}
	p, err := identity.GetPrincipal(ctx, a.db, uid)
	if err != nil {
		return api.SMBAccountEffectView{}, err
	}
	if p.Type != identity.TypeProtocol {
		return api.SMBAccountEffectView{}, errs.E(errs.CodeSchemaInvalid, "identity: protocol lifecycle applies to PROTOCOL accounts only", "uid", uid)
	}
	binding, err := identity.GetProtocolUnixBinding(ctx, a.db, uid)
	if err != nil {
		return api.SMBAccountEffectView{}, err
	}
	target := smbAccountTarget{PrincipalUID: uid, UnixName: binding.UnixName, UnixUID: binding.UnixUID, UnixGID: binding.UnixGID}
	view := api.SMBAccountEffectView{State: state, SupplyOutcome: "SUCCEEDED", ConfigurationOutcome: "UNCERTAIN", ConnectionOutcome: "SUCCEEDED", Completed: []string{}}
	if err := identity.SetPrincipalState(ctx, a.db, uid, state); err != nil {
		view.ConfigurationOutcome = protocolOutcomeFromError(err)
		view.ConnectionOutcome = "UNCERTAIN"
		view.Outcome = protocolOverall(view)
		view.Detail = "principal state write did not complete: " + err.Error()
		return view, nil
	}
	view.Completed = append(view.Completed, "principal-state")

	row, gateState, factErr := a.accountProjection(ctx, uid)
	if factErr != nil {
		view.SupplyOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, "could not read back protocol account supply facts: "+factErr.Error())
	} else if !row.SMBSupplied && (gateState == "" || gateState == "withdrawn") {
		view.SupplyOutcome = "SUCCEEDED"
		view.Completed = append(view.Completed, "smb-credential-not-supplied")
		view.Detail = appendDetail(view.Detail, "no SMB credential is recorded; no passdb enable/disable action was needed")
	} else {
		wantEnabled := row.SMBSupplied && state == identity.StateActive
		if !row.SMBSupplied {
			view.SupplyOutcome = "UNCERTAIN"
			view.Detail = appendDetail(view.Detail, fmt.Sprintf("SMB gate %q exists without a recorded credential supply fact; disabling host authentication fail-closed", gateState))
		}
		gateMatches := gateState == "established" && wantEnabled || gateState == "disabled" && !wantEnabled
		if !gateMatches {
			receipt, connection, effectErr := a.manager.setState(ctx, target, wantEnabled)
			if effectErr != nil {
				view.SupplyOutcome = protocolOutcomeFromError(effectErr)
				view.ConnectionOutcome = "UNCERTAIN"
				view.Detail = appendDetail(view.Detail, "SMB passdb state change was refused: "+effectErr.Error())
			} else {
				view.Generation = receipt.Generation
				view.SupplyOutcome = smbOutcomeWord(receipt.Outcome)
				view.Completed = append(view.Completed, receipt.Completed...)
				view.Detail = appendDetail(view.Detail, receipt.Detail)
				view.ConnectionOutcome = connection.Outcome
				if connection.Unresolved != "" {
					view.Detail = appendDetail(view.Detail, "SMB connection termination is UNCERTAIN for share scope: "+connection.Unresolved)
				} else {
					view.Detail = appendDetail(view.Detail, connection.Detail)
				}
			}
		} else {
			view.SupplyOutcome = "SUCCEEDED"
			view.Completed = append(view.Completed, "smb-passdb-state")
		}
	}

	// SMB 准入文件在主体状态与 passdb 状态都落定后才收敛(enable:passdb
	// 就绪前文件保持关闭;disable:主体状态已把该账号移出发射集)。
	a.foldReconcile(ctx, &view)

	if state == identity.StateDisabled && view.ConnectionOutcome == "SUCCEEDED" && !containsString(view.Completed, "smb-passdb-state") && !containsString(view.Completed, "smb-credential-not-supplied") {
		// passdb 腿没跑(UNCERTAIN 供给态)但状态是 disable:连接终止面无
		// 从证明,如实降 UNCERTAIN(nasd 同词)。
		view.ConnectionOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, "SMB connection termination is UNCERTAIN because the passdb leg did not settle")
	}
	readback, readErr := identity.GetPrincipal(ctx, a.db, uid)
	if readErr != nil || readback.State != state {
		view.ConfigurationOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, "principal lifecycle readback did not match the requested state")
		if readErr != nil {
			view.Detail = appendDetail(view.Detail, readErr.Error())
		}
	} else if !containsString(view.Completed, "principal-state-readback") {
		view.Completed = append(view.Completed, "principal-state-readback")
	}
	if final, gate, err := a.accountProjection(ctx, uid); err != nil {
		view.SupplyOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, "SMB supply state readback failed: "+err.Error())
	} else if final.SMBSupplied {
		wantGate := "established"
		if state == identity.StateDisabled {
			wantGate = "disabled"
		}
		if gate != wantGate {
			view.SupplyOutcome = "UNCERTAIN"
			view.Detail = appendDetail(view.Detail, fmt.Sprintf("SMB passdb readback is %q, want %q", gate, wantGate))
		} else if !containsString(view.Completed, "smb-passdb-state-readback") {
			view.Completed = append(view.Completed, "smb-passdb-state-readback")
		}
	} else if gate == "disabled" || gate == "withdrawn" || gate == "" {
		view.Completed = append(view.Completed, "smb-supply-state-readback")
	} else {
		view.SupplyOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, fmt.Sprintf("SMB gate %q exists without a recorded credential supply fact", gate))
	}
	view.Outcome = protocolOverall(view)
	return view, nil
}

// SupplySMBAccount 是凭据出射的编排主腿:验证(ACTIVE PROTOCOL)→ 单账
// 号出射 establish → 记账(仅 SUCCEEDED)→ 配置收敛出射 → 逐项读回。
// 密码材料只经本腿出射:不持久化、不落日志/错误/detail/审计,不进 argv
// (与 §8.1 restic 凭据同款纪律——不做用后清零,Go string 不可证清零,
// clear 只覆盖本腿的 byte 副本,是纵深卫生不是保证;措辞对齐既有裁决)。
func (a managerProtocolAccounts) SupplySMBAccount(ctx context.Context, uid, password string) (api.SMBAccountEffectView, error) {
	p, err := identity.GetPrincipal(ctx, a.db, uid)
	if err != nil {
		return api.SMBAccountEffectView{}, err
	}
	if p.Type != identity.TypeProtocol {
		return api.SMBAccountEffectView{}, errs.E(errs.CodeSchemaInvalid, "identity: SMB supply applies to PROTOCOL accounts only", "uid", uid)
	}
	if p.State != identity.StateActive {
		return api.SMBAccountEffectView{}, errs.E(errs.CodePreconditionRequired, "identity: enable the protocol account before supplying SMB credentials", "uid", uid)
	}
	binding, err := identity.GetProtocolUnixBinding(ctx, a.db, uid)
	if err != nil {
		return api.SMBAccountEffectView{}, err
	}
	target := smbAccountTarget{PrincipalUID: uid, UnixName: binding.UnixName, UnixUID: binding.UnixUID, UnixGID: binding.UnixGID}
	secret := []byte(password)
	defer clear(secret)
	receipt, err := a.manager.establish(ctx, target, password)
	if err != nil {
		return api.SMBAccountEffectView{}, err
	}
	view := api.SMBAccountEffectView{
		Generation: receipt.Generation, Outcome: smbOutcomeWord(receipt.Outcome),
		Operation:     receipt.Operation,
		SupplyOutcome: smbOutcomeWord(receipt.Outcome), ConfigurationOutcome: "UNCERTAIN",
		ConnectionOutcome: "SUCCEEDED", Completed: append([]string(nil), receipt.Completed...), Detail: receipt.Detail,
	}
	if receipt.Outcome != "SUCCEEDED" {
		view.Outcome = protocolOverall(view)
		return view, nil
	}
	if err := identity.RecordProtocolCredential(ctx, a.db, uid, identity.ProtocolSMB); err != nil {
		view.ConfigurationOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, "SMB host supply succeeded but control-plane supply fact could not be recorded: "+err.Error())
		view.Outcome = protocolOverall(view)
		return view, nil
	}
	view.Completed = append(view.Completed, "smb-supply-fact")
	a.foldReconcile(ctx, &view)
	view.ConnectionOutcome = "SUCCEEDED"
	view.Detail = appendDetail(view.Detail, "credential supply does not terminate existing SMB connections")
	if final, gate, readErr := a.accountProjection(ctx, uid); readErr != nil {
		view.ConfigurationOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, "SMB account facts could not be read back after supply: "+readErr.Error())
	} else if !final.SMBSupplied || gate != "established" {
		view.SupplyOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, fmt.Sprintf("SMB supply readback mismatch: supplied=%t gate=%q", final.SMBSupplied, gate))
	} else {
		view.Completed = append(view.Completed, "smb-supply-fact-readback")
	}
	view.Outcome = protocolOverall(view)
	return view, nil
}

// WithdrawSMBAccount 是凭据撤回编排(nasd 同构):先 disable(关新认证、
// 结束存量连接、收敛准入)→ passdb 撤回出射 → 撤供给事实记账 → 收敛 →
// 读回。disable 未完全观察时不撤(nasd 同词)。
func (a managerProtocolAccounts) WithdrawSMBAccount(ctx context.Context, uid string) (api.SMBAccountEffectView, error) {
	p, err := identity.GetPrincipal(ctx, a.db, uid)
	if err != nil {
		return api.SMBAccountEffectView{}, err
	}
	if p.Type != identity.TypeProtocol {
		return api.SMBAccountEffectView{}, errs.E(errs.CodeSchemaInvalid, "identity: SMB withdrawal applies to PROTOCOL accounts only", "uid", uid)
	}
	stateView, err := a.SetProtocolAccountState(ctx, uid, identity.StateDisabled)
	if err != nil {
		return api.SMBAccountEffectView{}, err
	}
	if stateView.Outcome != "SUCCEEDED" {
		stateView.Detail = appendDetail(stateView.Detail, "SMB credential withdrawal did not run because disable/admission/connection stages were not fully observed")
		return stateView, nil
	}
	binding, err := identity.GetProtocolUnixBinding(ctx, a.db, uid)
	if err != nil {
		return api.SMBAccountEffectView{}, err
	}
	receipt, err := a.manager.withdraw(ctx, smbAccountTarget{PrincipalUID: uid, UnixName: binding.UnixName, UnixUID: binding.UnixUID, UnixGID: binding.UnixGID})
	if err != nil {
		return api.SMBAccountEffectView{}, err
	}
	view := api.SMBAccountEffectView{State: identity.StateDisabled, Generation: receipt.Generation,
		SupplyOutcome: smbOutcomeWord(receipt.Outcome), ConfigurationOutcome: "UNCERTAIN", ConnectionOutcome: stateView.ConnectionOutcome,
		Completed: append(append([]string(nil), stateView.Completed...), receipt.Completed...), Detail: appendDetail(stateView.Detail, receipt.Detail)}
	if receipt.Outcome != "SUCCEEDED" {
		view.Outcome = protocolOverall(view)
		return view, nil
	}
	if err := identity.WithdrawProtocolCredential(ctx, a.db, uid, identity.ProtocolSMB); err != nil {
		view.ConfigurationOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, "host passdb credential is absent but the control-plane supply fact could not be withdrawn: "+err.Error())
		view.Outcome = protocolOverall(view)
		return view, nil
	}
	a.foldReconcile(ctx, &view)
	if final, gate, readErr := a.accountProjection(ctx, uid); readErr != nil {
		view.ConfigurationOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, "SMB account facts could not be read back after withdrawal: "+readErr.Error())
	} else if final.SMBSupplied || gate != "withdrawn" {
		view.SupplyOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, fmt.Sprintf("SMB withdrawal readback mismatch: supplied=%t gate=%q", final.SMBSupplied, gate))
	} else {
		view.Completed = append(view.Completed, "smb-withdrawal-fact-readback")
	}
	view.Outcome = protocolOverall(view)
	return view, nil
}

// ProtocolDeletionHoldings 是删除预检(PROTOCOL 型限定;门态合并进生命
// 周期视图——Manager 不可达 typed 上抛,预检不带半猜的门态)。
func (a managerProtocolAccounts) ProtocolDeletionHoldings(ctx context.Context, uid string) (api.UserDeletionHoldingsView, error) {
	p, err := identity.GetPrincipal(ctx, a.db, uid)
	if err != nil {
		return api.UserDeletionHoldingsView{}, err
	}
	if p.Type != identity.TypeProtocol {
		return api.UserDeletionHoldingsView{}, errs.E(errs.CodeSchemaInvalid, "identity: protocol deletion preflight applies to PROTOCOL accounts only", "uid", uid)
	}
	preflight, err := identity.GetProtocolAccountDeletionPreflight(ctx, a.db, uid)
	if err != nil {
		return api.UserDeletionHoldingsView{}, err
	}
	holdings := preflight.Holdings
	out := api.UserDeletionHoldingsView{UID: uid, Blockers: append([]string{}, holdings.Blockers...), RequiresResolution: holdings.RequiresResolution}
	account, gate, err := a.accountProjection(ctx, uid)
	if err != nil {
		return api.UserDeletionHoldingsView{}, err
	}
	out.Lifecycle = &api.AccountDeletionLifecycleView{
		ActiveNasloSessions:               preflight.ActiveSessions,
		PrincipalDisableRequired:          p.State != identity.StateDisabled,
		SMBWithdrawalRequired:             account.SMBSupplied || gate != "" && gate != "withdrawn",
		SMBSupplied:                       account.SMBSupplied,
		SMBGateState:                      protocolGateState(gate),
		ConnectionTerminationScope:        api.AccountDeletionConnectionScopeShare,
		OtherClientTreesMayBeDisconnected: true,
		UnixIdentityBindingRetained:       true,
		HostUnixAccountDeleted:            false,
		FilesDeleted:                      false,
	}
	return out, nil
}

// DeleteProtocolAccount 是删除编排(nasd 同构):删除就绪预检 → disable
// → 撤回(两腿任一未 SUCCEEDED 即 typed 停止,主体保留在 disabled 态)
// → 主体删除(§C13 决议;宿主 Unix 账户与数字绑定墓碑保留)。
func (a managerProtocolAccounts) DeleteProtocolAccount(ctx context.Context, uid, mode, targetUID string) error {
	resolution := identity.UserDeleteResolution{Mode: mode, TargetUID: targetUID}
	if err := identity.ValidateProtocolAccountDeleteReadiness(ctx, a.db, uid, resolution); err != nil {
		return err
	}
	p, err := identity.GetPrincipal(ctx, a.db, uid)
	if err != nil {
		return err
	}
	if p.Type != identity.TypeProtocol {
		return errs.E(errs.CodeSchemaInvalid, "identity: protocol deletion applies to PROTOCOL accounts only", "uid", uid)
	}
	state, err := a.SetProtocolAccountState(ctx, uid, identity.StateDisabled)
	if err != nil {
		return err
	}
	if state.Outcome != "SUCCEEDED" {
		return errs.E(errs.CodeOperationUncertain,
			"identity: protocol deletion stopped because disable, admission or connection termination was not fully observed",
			"outcome", state.Outcome, "completed", strings.Join(state.Completed, ","), "detail", state.Detail)
	}
	withdrawal, err := a.WithdrawSMBAccount(ctx, uid)
	if err != nil {
		return err
	}
	if withdrawal.Outcome != "SUCCEEDED" {
		return errs.E(errs.CodeOperationUncertain,
			"identity: protocol deletion stopped because SMB passdb withdrawal or configuration readback did not succeed",
			"outcome", withdrawal.Outcome, "completed", strings.Join(withdrawal.Completed, ","), "detail", withdrawal.Detail)
	}
	_, err = identity.DeleteProtocolAccount(ctx, a.db, uid, resolution)
	if err != nil {
		outcome := "FAILED"
		code := errs.CodeDependencyBlocked
		var typed *errs.Error
		if errors.As(err, &typed) {
			code = typed.Code
			if typed.Code == errs.CodeOperationUncertain {
				outcome = "UNCERTAIN"
			}
		} else {
			outcome = "UNCERTAIN"
			code = errs.CodeOperationUncertain
		}
		return errs.E(code,
			fmt.Sprintf("identity: protocol disable and SMB withdrawal completed, but principal-delete %s; the account remains disabled and its Unix binding and data are retained: %v", outcome, err),
			"outcome", outcome, "principalDeleteOutcome", outcome,
			"completed", "protocol-disable,smb-credential-withdrawal",
			"failedStage", "principal-delete", "cause", err.Error())
	}
	return nil
}

// accountProjection 是单账号的供给/门态读回(Core 供给事实 + Manager 门
// 态一次合流;NOT_FOUND 点名缺席)。
func (a managerProtocolAccounts) accountProjection(ctx context.Context, uid string) (identity.IdentityAccount, string, error) {
	rows, err := identity.ListIdentityAccounts(ctx, a.db)
	if err != nil {
		return identity.IdentityAccount{}, "", err
	}
	var row *identity.IdentityAccount
	for i := range rows {
		if rows[i].UID == uid {
			row = &rows[i]
			break
		}
	}
	if row == nil {
		return identity.IdentityAccount{}, "", errs.E(errs.CodeNotFound, "identity: protocol account was not present in the account readback", "uid", uid)
	}
	gates, err := a.manager.gates(ctx)
	if err != nil {
		return identity.IdentityAccount{}, "", err
	}
	for _, g := range gates {
		if g.UID == row.UnixUID {
			return *row, g.State, nil
		}
	}
	return *row, "", nil
}

// foldReconcile 把配置收敛腿的三态折进 effect 视图(serving = SUCCEEDED;
// provably-dead = FAILED;其余 = UNCERTAIN——nasd 同词)。
func (a managerProtocolAccounts) foldReconcile(ctx context.Context, view *api.SMBAccountEffectView) {
	apply, err := a.manager.reconcile(ctx)
	switch {
	case err != nil:
		view.ConfigurationOutcome = protocolOutcomeFromError(err)
		view.Detail = appendDetail(view.Detail, "SMB configuration did not converge: "+err.Error())
	case apply.State == "serving":
		view.ConfigurationOutcome = "SUCCEEDED"
		view.Completed = append(view.Completed, "smb-configuration")
	case apply.State == "provably-dead":
		view.ConfigurationOutcome = "FAILED"
		view.Detail = appendDetail(view.Detail, "SMB configuration is not serving: "+apply.Detail)
	default:
		view.ConfigurationOutcome = "UNCERTAIN"
		view.Detail = appendDetail(view.Detail, "SMB configuration outcome is uncertain: "+apply.Detail)
	}
}

// smbOutcomeWord 把宿主回执的结局词折算成 effect 视图词汇(词汇外的值保
// 守折 UNCERTAIN——不把未知观察记成成功,也不冒充确定性失败)。
func smbOutcomeWord(outcome string) string {
	switch outcome {
	case "SUCCEEDED", "FAILED":
		return outcome
	default:
		return "UNCERTAIN"
	}
}

// protocolOverall 是 effect 视图的汇总词(nasd protocolOverallOutcome
// 同文):任一 FAILED = FAILED;任一非 SUCCEEDED = UNCERTAIN。
func protocolOverall(view api.SMBAccountEffectView) string {
	if view.SupplyOutcome == "FAILED" || view.ConfigurationOutcome == "FAILED" || view.ConnectionOutcome == "FAILED" {
		return "FAILED"
	}
	if view.SupplyOutcome != "SUCCEEDED" || view.ConfigurationOutcome != "SUCCEEDED" || view.ConnectionOutcome != "SUCCEEDED" {
		return "UNCERTAIN"
	}
	return "SUCCEEDED"
}

func protocolOutcomeFromError(err error) string {
	if errs.Is(err, errs.CodeOperationUncertain) {
		return "UNCERTAIN"
	}
	return "FAILED"
}

func appendDetail(current, next string) string {
	if next == "" {
		return current
	}
	if current == "" {
		return next
	}
	return current + "; " + next
}

func containsString(values []string, target string) bool {
	for _, value := range values {
		if value == target {
			return true
		}
	}
	return false
}

// protocolGateState 是删除预检的门态词投影(nasd
// protocolDeletionSMBGateState 同文;词汇外保守 unknown)。
func protocolGateState(state string) api.AccountDeletionSMBGateState {
	switch strings.ToLower(strings.TrimSpace(state)) {
	case "":
		return api.AccountDeletionSMBGateNone
	case "placeholder":
		return api.AccountDeletionSMBGatePlaceholder
	case "established":
		return api.AccountDeletionSMBGateEstablished
	case "uncertain":
		return api.AccountDeletionSMBGateUncertain
	case "disabled":
		return api.AccountDeletionSMBGateDisabled
	case "withdrawn":
		return api.AccountDeletionSMBGateWithdrawn
	default:
		return api.AccountDeletionSMBGateUnknown
	}
}
