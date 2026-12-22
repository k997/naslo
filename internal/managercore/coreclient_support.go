package managercore

// coreclient_support.go — support 协调通道的 Manager 侧客户端(naslo-
// uhpp):coreclient.go 钉死的通道契约之上,Core 域诊断来源按档收集的客
// 户端形状。对端是 Core 侧 /api/v1/service/support 子树(contentcore/
// servicesupport.go + serviceface.go 的服务令牌门);收集在 Core 侧经
// support.Builder.Collect 完成(与 Build 同一条收集/三态/渲染线,零业
// 务复制),Manager 只取条目投影,档位经请求路径跨通道——条目 content
// 在对端已按档定格(RedactedField 不跨进程,通道上只有最终形态)。
//
// 三态纪律与 coreclient_identity.go 同款:读动词失败 = 证据通道不可用 →
// typed SERVER_BUSY(词形见 collectEntries 消息——Build 把它逐字透传成
// 整包拒绝,绝不降级成单域包);对端 typed 错误信封逐字重建透传,裁决
// 权单点在对端域函数。

import (
	"context"
	"encoding/json"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/support"
)

// Core support 协调端点(serviceface.go 门内;路径同词钉住,任一侧漂移
// 即红)。档位是冻结词表(两值),走路径段而不是查询串——通道客户端只
// 需既有 Get 契约,不需要查询串拼接。
const coreSupportEntriesPath = "/api/v1/service/support/entries"

// coreSupportClient 是 Core 域来源按档收集的协调客户端(零状态,并发安
// 全;共享既有 CoreClient 的连接池与令牌)。
type coreSupportClient struct {
	core *CoreClient
}

// collect 按请求档收集 Core 域来源条目。对端条目的 content 已按档渲染、
// 错误/理由文本已按对端 Collect 语义预掩;Manager 侧 Build 的合并点再过
// 同一条幂等 mask 线(choke 保真)。写后必观察:对端应答自带的 level 词
// 回读核对——证据档位与请求档位不一致是通道破坏,typed INTERNAL,绝不
// 把错档证据当请求档合成。
func (c coreSupportClient) collect(ctx context.Context, level support.Level) ([]support.CollectedEntry, error) {
	var doc struct {
		Level   string                   `json:"level"`
		Entries []support.CollectedEntry `json:"entries"`
	}
	if err := c.get(ctx, coreSupportEntriesPath+"/"+string(level), &doc); err != nil {
		return nil, err
	}
	if doc.Level != string(level) {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("support coordination: the core answered level %q for a %q collection (the evidence does not match the request)", doc.Level, level))
	}
	return doc.Entries, nil
}

// get 通过既有 GET 通道取投影文档并严格解码(与 identityUsersClient.get
// 同一三态折叠;本文件自带错误词形——"support coordination",不与
// identity/storage 族的错误消息混穿)。
func (c coreSupportClient) get(ctx context.Context, path string, out any) error {
	status, body, err := c.core.Get(ctx, path)
	if err != nil {
		return errs.E(errs.CodeServerBusy,
			fmt.Sprintf("support coordination: the core is unreachable (%v)", err))
	}
	if status < 200 || status >= 300 {
		return coreSupportResponseError(status, body)
	}
	if err := jsonx.DecodeStrict(body, out); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("support coordination: the core answered an unparseable support document (status %d)", status))
	}
	return nil
}

// coreSupportResponseError 把对端错误应答折叠回 typed 错误:可解析的信封
// 逐字重建(typed 透传);解不出的应答是证据损坏,typed INTERNAL,不猜。
func coreSupportResponseError(status int, body []byte) error {
	var env errs.Envelope
	if err := json.Unmarshal(body, &env); err == nil && env.Error.Code != "" {
		return &errs.Error{Code: env.Error.Code, Message: env.Error.Message, Details: env.Error.Details}
	}
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("support coordination: the core answered status %d with an untyped body", status))
}
