package managercore

// coreclient_storage.go — storage 台账协调通道的 Manager 侧客户端
// (naslo-8rsl):coreclient.go 钉死的通道契约之上,space 台账读写动词的
// 客户端形状。对端是 Core 侧 /api/v1/service/storage 子树(contentcore/
// storageledger.go + serviceface.go 的服务令牌门);台账行写经 Core 自己
// 的域函数落 Core 库,Manager 只发协调请求、不直写 Core 库。
//
// 三态纪律在传输层的落点:
//   - 读动词(GET)失败 = 证据通道不可用 → typed SERVER_BUSY(RETRY_READ,
//     与 Core→Manager 代理的「上游暂不可用」同词同因,镜像方向);
//   - 写动词(POST)呼叫发出后失联/应答不可解析 = typed
//     OPERATION_UNCERTAIN——CAS 效应可能已在 Core 台账落地,消费方先观
//     察(GET 详情)再决定,绝不盲重试;
//   - 对端 typed 错误信封(如 RESOURCE_VERSION_CONFLICT)逐字重建透传,
//     授权裁决权(CAS/存在性)单点在对端域函数。

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"

	"naslo/internal/api"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// Core 台账协调端点(serviceface.go 门内;路径同词钉住,任一侧漂移即红)。
const (
	coreLedgerSpacesPath      = "/api/v1/service/storage/spaces"
	coreLedgerSpacePathFmt    = "/api/v1/service/storage/spaces/%s"
	coreLedgerBaselineFmt     = "/api/v1/service/storage/spaces/%s/baseline"
	coreLedgerReleaseFmt      = "/api/v1/service/storage/spaces/%s/release"
	coreLedgerResponseBodyMax = 1 << 20
)

// spaceLedgerClient 是 space 台账的协调客户端(零状态,并发安全;core
// 共享既有 CoreClient 的连接池与令牌)。
type spaceLedgerClient struct {
	core *CoreClient
}

// coordinationWriteBody 是写动词的请求体(对端 coordinationLedgerBody 同
// 词形:expectedVersion 是 CAS 锚,actorUid 是审计行主体)。
type coordinationWriteBody struct {
	ExpectedVersion int64  `json:"expectedVersion"`
	ActorUID        string `json:"actorUid,omitempty"`
}

// get 通过既有 GET 通道取台账行并严格解码。
func (l spaceLedgerClient) get(ctx context.Context, path string, out any) error {
	status, body, err := l.core.Get(ctx, path)
	if err != nil {
		return errs.E(errs.CodeServerBusy,
			fmt.Sprintf("storage ledger coordination: the core is unreachable (%v)", err))
	}
	if status < 200 || status >= 300 {
		return coreLedgerResponseError(status, body)
	}
	if err := jsonx.DecodeStrict(body, out); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("storage ledger coordination: the core answered an unparseable ledger document (status %d)", status))
	}
	return nil
}

// post 发写动词(本文件的通道扩展:coreclient.go 只许读不许改,POST 伸
// 缩在本文件内,复用同一 client/令牌/超时)。返回经三态折叠的 error。
func (l spaceLedgerClient) post(ctx context.Context, path string, in any, out any) error {
	payload, err := jsonx.CanonicalJSON(in)
	if err != nil {
		return errs.E(errs.CodeInternal, "storage ledger coordination: request encoding failed")
	}
	u := l.core.baseURL.JoinPath(path)
	req, err := http.NewRequestWithContext(ctx, http.MethodPost, u.String(), bytes.NewReader(payload))
	if err != nil {
		return errs.E(errs.CodeInternal, "storage ledger coordination: request construction failed")
	}
	req.Header.Set(serviceTokenHeader, l.core.token)
	req.Header.Set("Content-Type", "application/json")
	resp, err := l.core.client.Do(req)
	if err != nil {
		// 呼叫已发出而通道失联:CAS 效应可能已落地,UNCERTAIN 是唯一诚实
		// 词——消费方观察后决定,不盲重试(三态纪律)。
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("storage ledger coordination: the write was dispatched and the channel failed (%v); the effect may have landed — observe before re-submitting", err))
	}
	defer func() { _ = resp.Body.Close() }()
	body, err := io.ReadAll(io.LimitReader(resp.Body, coreLedgerResponseBodyMax))
	if err != nil {
		return errs.E(errs.CodeOperationUncertain,
			fmt.Sprintf("storage ledger coordination: the answer was cut off (status %d); the effect may have landed — observe before re-submitting", resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return coreLedgerResponseError(resp.StatusCode, body)
	}
	if out != nil {
		if err := jsonx.DecodeStrict(body, out); err != nil {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("storage ledger coordination: the core answered an unparseable receipt (status %d)", resp.StatusCode))
		}
	}
	return nil
}

// coreLedgerResponseError 把对端错误应答折叠回 typed 错误:可解析的信封
// 逐字重建(typed 透传,CAS 语义保真);解不出的应答是证据损坏,typed
// INTERNAL,不猜。
func coreLedgerResponseError(status int, body []byte) error {
	var env errs.Envelope
	if err := json.Unmarshal(body, &env); err == nil && env.Error.Code != "" {
		return &errs.Error{Code: env.Error.Code, Message: env.Error.Message, Details: env.Error.Details}
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("storage ledger coordination: the core answered status %d with an untyped body", status))
}

// listSpaces 取全部空间行(完整事实:逐行含绑定或如实 null)。
func (l spaceLedgerClient) listSpaces(ctx context.Context) ([]api.StorageSpaceDetailView, error) {
	var doc struct {
		Spaces []api.StorageSpaceDetailView `json:"spaces"`
	}
	if err := l.get(ctx, coreLedgerSpacesPath, &doc); err != nil {
		return nil, err
	}
	return doc.Spaces, nil
}

// getSpace 取单空间详情(typed NOT_FOUND 逐字透传)。
func (l spaceLedgerClient) getSpace(ctx context.Context, uid string) (api.StorageSpaceDetailView, error) {
	var detail api.StorageSpaceDetailView
	if err := l.get(ctx, fmt.Sprintf(coreLedgerSpacePathFmt, uid), &detail); err != nil {
		return api.StorageSpaceDetailView{}, err
	}
	return detail, nil
}

// confirmBaseline 基线确认(CAS;stale 提交对端回 RESOURCE_VERSION_CONFLICT,
// 携带当前版本,逐字透传)。
func (l spaceLedgerClient) confirmBaseline(ctx context.Context, uid string, expectedVersion int64, actorUID string) error {
	var receipt struct {
		UID string `json:"uid"`
	}
	return l.post(ctx, fmt.Sprintf(coreLedgerBaselineFmt, uid),
		coordinationWriteBody{ExpectedVersion: expectedVersion, ActorUID: actorUID}, &receipt)
}

// releaseSpace 停止管理(CAS;Managed → External + 绑定行删除,不删数据)。
func (l spaceLedgerClient) releaseSpace(ctx context.Context, uid string, expectedVersion int64) error {
	var receipt struct {
		UID string `json:"uid"`
	}
	return l.post(ctx, fmt.Sprintf(coreLedgerReleaseFmt, uid),
		coordinationWriteBody{ExpectedVersion: expectedVersion}, &receipt)
}
