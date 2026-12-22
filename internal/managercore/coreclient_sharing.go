package managercore

// coreclient_sharing.go — CoreClient 之上的 folder 事实读取通道(naslo-
// lxg8,sharing 协议面的协调半边;naslo-qm26 通道归位):Manager 侧协议面
// 的渲染输入要消费 Core 库的 shared_folders 行(folder 事实归 Core,§1.1),
// 经预留的 X-Naslo-Service-Token 协调通道(coreclient.go)读 Core 服务令牌
// 门内的 sharing 事实投影子树(contentcore/servicefolders.go,serviceface.go
// 的通用门)——GET /api/v1/service/sharing/roots(目录资源登记投影,携带
// 绑定行的宿主绝对路径,即空间访问根)、GET
// /api/v1/service/sharing/roots/{uid}/folders(folder 事实,含 readOnly/
// protocolHidden/uiHidden 三维产品位)与 GET
// /api/v1/service/sharing/folders/{uid}(单 folder 读取,挂接动词的存在性
// 核验用)。
//
// 【naslo-qm26 归位裁决】本通道最初(naslo-lxg8)误指 Core 的既有会话面
// GET /api/v1/roots 族并声称服务门对其放行——两进程实跑证伪:Core 的服务
// 令牌门只覆盖 /api/v1/service/*,roots 族仍在会话 cookie 门后(admin 面),
// 通道 401 DOA(fake 对端自建令牌门掩盖了真实接收腿缺席)。修复按
// storageledger/serviceidentity 同族先例:Core 侧服务门内挂只读事实投影
// 子树,本客户端改指该子树;Core 的 /api/v1/roots 会话面(浏览器 admin
// 面)零变化。
//
// 本层对 folder 事实只读不写:Manager 对 Core folder 事实没有写动词(裁
// 决见 sharingwiring.go 文件头;创建/删除走 Core 自己的 folder 会话面)。
// 唯一的写动词是协议凭据供给事实的记账(RecordProtocolCredential,
// naslo-rfi4y):SFTP 的宿主供给腿在 Manager(sftpFace.SetUser 落
// sftpgo_accounts),记账回 Core 的 identity_protocol_credentials——宿主
// 效应先落、记账随后,与 SMB 链同一「两条腿」次序。
//
// 信封契约(两端钉法):应答体 = Core 的 writeLedgerJSON 形状
// ({"roots":[…]} / {"folders":[…]} / {"folder":{…}}),行形状 = api.RootView /
// api.FolderView 的逐字段镜像(独立类型零 import internal/api——managercore
// 已 import api,镜像仍取独立类型:通道 DTO 是部署契约,不是 api 包的
// 内部形状,漂移由钉测对齐);错误体 = {"error":{"code","message"}} 信封,
// 非 2xx 时解码已知 typed code 透传,解码不了的按 INTERNAL 结算并携带
// 状态码与原文——通道层不猜语义(fail-closed,纪律 5)。
//
// 传输三态词(naslo-lxg8 挂载轮对齐 8rsl 的通道纪律):读动词(GET)失
// 联 = 证据通道不可用 → typed SERVER_BUSY(RETRY_READ,与
// coreclient_storage.go 的读腿及 Core→Manager 代理的「上游暂不可用」同
// 词同因)——通道失效不是「没有 folder」,也不折叠成不可重试的 INTERNAL。
// 本通道只读不写:folder 事实的写动词在 Manager 面 typed UNSUPPORTED
// (sharingwiring.go),不存在经通道的盲重试写面。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"

	"naslo/internal/errs"
)

// coreSharingFactsSubtree 是 Core 侧 sharing 事实投影子树的基路径
// (contentcore/servicefolders.go 的挂载词,同词钉住任一侧漂移即契约破坏;
// Manager 侧测试 fake 对端经本常量构造路由——fake 与真实 Core 路由表同构
// 的锚,真实形状另由 contentcore 的 wire 钉测钉死)。
const coreSharingFactsSubtree = "/api/v1/service/sharing"

// CoreRoot 是 Core 目录资源登记行(api.RootView 的通道镜像;Path 是绑定
// 行事实的宿主绝对路径——Manager 渲染输入的空间访问根解析源)。
type CoreRoot struct {
	UID          string `json:"uid"`
	Name         string `json:"name"`
	Path         string `json:"path"`
	Provider     string `json:"provider"`
	Status       string `json:"status"`
	Availability string `json:"availability"`
	CreatedAt    string `json:"createdAt"`
}

// CoreFolder 是 Core folder 事实行(api.FolderView 的通道镜像)。
type CoreFolder struct {
	UID     string `json:"uid"`
	RootUID string `json:"rootUid"`
	Name    string `json:"name"`
	Path    string `json:"path"`
	// ReadOnly/ProtocolHidden/UIHidden 是 folder 行的产品位(渲染输入消
	// 费 readOnly;隐藏两维独立并行,naslo-lxg8 起随行)。
	ReadOnly       bool   `json:"readOnly"`
	ProtocolHidden bool   `json:"protocolHidden"`
	UIHidden       bool   `json:"uiHidden"`
	EntityVersion  int64  `json:"entityVersion"`
	CreatedAt      string `json:"createdAt"`
	UpdatedAt      string `json:"updatedAt"`
}

// ListRoots 读 Core 的目录资源登记投影(GET
// /api/v1/service/sharing/roots;Core 侧 rootRegistrySurface.ListRoots 的
// 通道投影——有绑定行的空间,宿主路径随行)。通道失联 typed SERVER_BUSY;
// 非 2xx 折算 typed 上抛——证据通道失效不是「没有目录资源」(纪律 5:
// 诚实降级,拒绝 fail-open)。
func (c *CoreClient) ListRoots(ctx context.Context) ([]CoreRoot, error) {
	status, body, err := c.Get(ctx, coreSharingFactsSubtree+"/roots")
	if err != nil {
		return nil, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: core folder channel: list roots: the core is unreachable (%v)", err))
	}
	if status != http.StatusOK {
		return nil, coreChannelError("list roots", status, body)
	}
	var doc struct {
		Roots []CoreRoot `json:"roots"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: core folder channel: roots reply is not the pinned envelope (status %d): %v", status, err))
	}
	return doc.Roots, nil
}

// ListRootFolders 读一个目录资源下的 folder 事实(GET
// /api/v1/service/sharing/roots/{uid}/folders;三维产品位随行)。资源在
// Core 不存在 → Core 的 typed NOT_FOUND 信封逐字透传。
func (c *CoreClient) ListRootFolders(ctx context.Context, rootUID string) ([]CoreFolder, error) {
	status, body, err := c.Get(ctx, coreSharingFactsSubtree+"/roots/"+rootUID+"/folders")
	if err != nil {
		return nil, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: core folder channel: list folders of %s: the core is unreachable (%v)", rootUID, err))
	}
	if status != http.StatusOK {
		return nil, coreChannelError(fmt.Sprintf("list folders of %s", rootUID), status, body)
	}
	var doc struct {
		Folders []CoreFolder `json:"folders"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: core folder channel: folders reply of %s is not the pinned envelope (status %d): %v", rootUID, status, err))
	}
	return doc.Folders, nil
}

// GetFolder 读一条 Core folder 事实(GET
// /api/v1/service/sharing/folders/{uid};单次通道调用,挂接动词的存在性
// 核验与单点投影用——不再全集聚合)。Core 面只投射 Active folder:缺席
// 与墓碑都在 Core 侧折算 typed NOT_FOUND,信封逐字透传(事实通道不泄露
// 墓碑,Manager 投影恒 Active 的契约不裂缝)。
func (c *CoreClient) GetFolder(ctx context.Context, uid string) (CoreFolder, error) {
	status, body, err := c.Get(ctx, coreSharingFactsSubtree+"/folders/"+uid)
	if err != nil {
		return CoreFolder{}, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: core folder channel: get folder of %s: the core is unreachable (%v)", uid, err))
	}
	if status != http.StatusOK {
		return CoreFolder{}, coreChannelError(fmt.Sprintf("get folder of %s", uid), status, body)
	}
	var doc struct {
		Folder CoreFolder `json:"folder"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return CoreFolder{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: core folder channel: folder reply of %s is not the pinned envelope (status %d): %v", uid, status, err))
	}
	return doc.Folder, nil
}

// PathAuthoritySource 是签名路径授权围栏的取词缝(naslo-hdexl):给定授权
// 范围词(helper.SharingScope* 的封闭词表),返回 Core 当前事实的签名 token
// 集原样透传给 helper。生产实现 = CoreClient.GetPathAuthority;测试注入
// 替身。Manager 对 token 零解析零验签——Manager 是被约束方,不是权威。
type PathAuthoritySource func(ctx context.Context, scope string) ([]string, error)

// GetPathAuthority 读 Core 的签名路径授权 token 集(GET
// /api/v1/service/sharing/path-authority?scope=…;Core 侧
// servicepathauthority.go 的签发面,服务令牌门内)。Core 签发永远来自它
// 自己的当前资源事实(Active folder × 绑定根 × 当下根目录身份),Manager
// 不能提名签发对象。token 是不透明字符串,原样随 helper payload 透传。
// 通道纪律同族:失联 typed SERVER_BUSY(证据通道失效不是「没有授权」,
// 纪律 5,fail-closed 不降级);非 2xx typed 信封逐字透传(Core 侧 scoped
// 拒绝/台账读失败都是它已裁决的词汇);信封形状漂移按 INTERNAL 结算。
func (c *CoreClient) GetPathAuthority(ctx context.Context, scope string) ([]string, error) {
	status, body, err := c.Get(ctx, coreSharingFactsSubtree+"/path-authority?scope="+urlQueryEscape(scope))
	if err != nil {
		return nil, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: core sharing channel: path authority (%s): the core is unreachable (%v)", scope, err))
	}
	if status != http.StatusOK {
		return nil, coreChannelError(fmt.Sprintf("path authority (%s)", scope), status, body)
	}
	var doc struct {
		Tokens []string `json:"tokens"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: core sharing channel: path authority reply (%s) is not the pinned envelope (status %d): %v", scope, status, err))
	}
	return doc.Tokens, nil
}

// CoreProtocolAccessRow 是一条协议面授权行的通道镜像(naslo-7i4z;SMB
// 渲染输入的 valid users 事实源)。Username 是主体的账号名,Access 是
// 产品访问级词汇——空间级派生恒 RW(Storage 有效授权的一级词汇),文件
// 夹级派生(naslo-0fohz)可为 RW 或 RO(文件夹覆盖词汇);派生单点在
// Core 侧 service sharing 子树。
type CoreProtocolAccessRow struct {
	Username string `json:"username"`
	Access   string `json:"access"`
}

// ListProtocolAccessRows 读一个空间在给定协议上的协议面授权行派生投影
// (GET /api/v1/service/sharing/protocol-access;派生单点在 Core——
// USER/PROTOCOL 两臂的授权语义是 identity+storage 域事实的组合,Manager
// 不复制求值)。通道失联 typed SERVER_BUSY;非 2xx 折算 typed 上抛——
// 证据通道失效不是「无人被授权」(纪律 5)。
func (c *CoreClient) ListProtocolAccessRows(ctx context.Context, spaceUID, protocol string) ([]CoreProtocolAccessRow, error) {
	return c.listProtocolAccessRows(ctx, spaceUID, "", protocol)
}

// ListProtocolAccessRowsForFolder 读一个文件夹在给定协议上的协议面授权行
// 派生投影(naslo-0fohz:GET protocol-access 增 &folder= 参数;行 access
// 随文件夹级覆盖可为 RW/RO,逐主体覆盖空间授权,派生单点在 Core)。
// folder 在 Core 不存在 → typed NOT_FOUND 信封逐字透传;通道纪律与空间级
// 变体同一(fail-closed,不降级)。
func (c *CoreClient) ListProtocolAccessRowsForFolder(ctx context.Context, spaceUID, folderUID, protocol string) ([]CoreProtocolAccessRow, error) {
	return c.listProtocolAccessRows(ctx, spaceUID, folderUID, protocol)
}

// listProtocolAccessRows 是两条变体共用的通道执行体(folderUID 空 = 空间
// 级查询;非空 = 文件夹级查询)。
func (c *CoreClient) listProtocolAccessRows(ctx context.Context, spaceUID, folderUID, protocol string) ([]CoreProtocolAccessRow, error) {
	q := "/api/v1/service/sharing/protocol-access?space=" + urlQueryEscape(spaceUID) + "&protocol=" + urlQueryEscape(protocol)
	if folderUID != "" {
		q += "&folder=" + urlQueryEscape(folderUID)
	}
	status, body, err := c.Get(ctx, q)
	if err != nil {
		return nil, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: core sharing channel: protocol access rows of %s: the core is unreachable (%v)", spaceUID, err))
	}
	if status != http.StatusOK {
		return nil, coreChannelError(fmt.Sprintf("protocol access rows of %s", spaceUID), status, body)
	}
	var doc struct {
		Rows []CoreProtocolAccessRow `json:"rows"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: core sharing channel: protocol access reply of %s is not the pinned envelope (status %d): %v", spaceUID, status, err))
	}
	return doc.Rows, nil
}

// urlQueryEscape 是单值查询参数的百分号编码(net/url.QueryEscape 的本地
// 别名;coreclient_sharing 的路径参数是 UID 词形,查询值同门编码)。
func urlQueryEscape(v string) string {
	return url.QueryEscape(v)
}

// RecordProtocolCredential 把一次协议账号供给事实记账回 Core(POST
// /api/v1/service/sharing/protocol-credential;naslo-rfi4y):宿主供给
// (sftpgo_accounts 落行)已成功后的记账腿,Core 按 (source=LOCAL, name)
// 解析 PROTOCOL 主体落 identity_protocol_credentials。应答 {"recorded":
// bool} 如实透传——recorded=false 是 Core 的决定性「无事可记」(名字不
// 是 PROTOCOL 主体:USER 臂的供给不需要供给事实/名字无主体),不是错误。
// 通道失联 typed SERVER_BUSY;非 2xx 折算 typed 上抛(coreChannelError 的
// 信封透传)——记账腿失败不回滚供给,处置(日志+detail)在调用方
// SetUser,与 SMB 链的记账失败折算同一形状。
func (c *CoreClient) RecordProtocolCredential(ctx context.Context, protocol, name string) (bool, error) {
	payload, err := json.Marshal(map[string]string{"protocol": protocol, "name": name})
	if err != nil {
		return false, errs.E(errs.CodeInternal, fmt.Sprintf("nas-manager: core sharing channel: encode the protocol credential recording: %v", err))
	}
	u := c.baseURL.JoinPath(coreSharingFactsSubtree + "/protocol-credential")
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return false, errs.E(errs.CodeInternal, fmt.Sprintf("nas-manager: core sharing channel: build the protocol credential recording: %v", err))
	}
	req.Header.Set(serviceTokenHeader, c.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := c.client.Do(req)
	if err != nil {
		return false, errs.E(errs.CodeServerBusy,
			fmt.Sprintf("nas-manager: core sharing channel: record the protocol credential: the core is unreachable (%v)", err))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxCoreReplyBytes))
	if err != nil {
		return false, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: core sharing channel: read the protocol credential reply: %v", err))
	}
	if resp.StatusCode != http.StatusOK {
		return false, coreChannelError("record the protocol credential", resp.StatusCode, body)
	}
	var doc struct {
		Recorded bool `json:"recorded"`
	}
	if err := json.Unmarshal(body, &doc); err != nil {
		return false, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: core sharing channel: protocol credential reply is not the pinned envelope (status %d): %v", resp.StatusCode, err))
	}
	return doc.Recorded, nil
}

// coreChannelError 把 Core 的非 2xx 应答折算成 typed 错误:信封里的
// code 是 Core 侧已裁决的 typed 词汇(NOT_FOUND 等),逐字透传;信封
// 缺席/解码失败按 INTERNAL 结算并携带状态码与原文——不猜、不吞。
func coreChannelError(what string, status int, body []byte) error {
	var env struct {
		Error struct {
			Code    string `json:"code"`
			Message string `json:"message"`
		} `json:"error"`
	}
	if err := json.Unmarshal(body, &env); err == nil && strings.TrimSpace(env.Error.Code) != "" {
		return errs.E(errs.Code(env.Error.Code),
			fmt.Sprintf("nas-manager: core folder channel: %s answered %d: %s", what, status, env.Error.Message))
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("nas-manager: core folder channel: %s answered %d with an unpinned body: %s", what, status, strings.TrimSpace(string(body))))
}
