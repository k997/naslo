package api

// appstream.go — Media/Photos 在途字节流的撤销联动缝(naslo-hy2a;
// architecture.md §7「NAS 会话失效、退出或用户禁用时拒绝新请求,关闭
// 对应活动流」)。
//
// 职责只有一个:流式 handler 在进入字节拷贝之前,把「取消本请求派生
// context」登记进活动流注册表(internal/appstream),流结束注销。派生
// context 即取消缝:两条流腿(jellyfin gateway.ServeResource 与
// immich StreamAssetFile)的上游请求与 io.Copy 全程由请求 context 驱动,
// 注册表取消 context = 上游请求中止 + 拷贝断 + 响应结束;既有每请求的
// session/principal/授权/上游 token 校验一条不动——本缝只关「已建立的
// 流」,不改变新请求的准入。
//
// 键词汇:登记键是持久化 token 哈希(TokenHash 从原始 cookie 算出,
// events.go 的 hub.SessionIDOf 同款——api 是公共设施不 import 域,
// archtest (e)),与 SessionStore.OnRevoke 单会话分支交给的哈希同一词;
// 主体键直接用 guard 解析出的 UID(OnRevoke 空哈希分支 = 主体全撤,
// events.Bus.ClosePrincipalStreams 同契约)。
//
// 装配语义(与 EventsService 的 TokenHash fail-closed 同思想、宽一档):
// Streams/TokenHash 缺席 = 本面未接撤销联动(隔离的 handler 测试装配可
// 如此),流不登记、行为与既有逐请求会话门一致;两者必须成对——给了
// 注册表不给哈希函数,流登记了也拆不到,构造期拒绝(fail-open 禁止)。
// 生产装配(cmd/nasd)恒成对注入,wiring 测试钉死。

import (
	"context"
	"net/http"

	"naslo/internal/appstream"
)

// trackRequestStream 把一个即将进入字节拷贝的请求登记进活动流注册表,
// 返回带派生 context 的请求与注销函数。登记失败是调用方不变式破坏
// (guard 之后 session/principal 不可能为空):返回 typed 错误,调用方
// 在写出任何字节前拒绝本请求——不放行拆不到的流(fail-closed)。
// streams 为 nil(面未接撤销联动)时原样放行、注销为空操作。
func trackRequestStream(r *http.Request, streams *appstream.Registry,
	tokenHash func(string) string, rawSession, principalUID string) (*http.Request, func(), error) {
	if streams == nil {
		return r, func() {}, nil
	}
	ctx, cancel := context.WithCancel(r.Context())
	unregister, err := streams.Register(tokenHash(rawSession), principalUID, cancel)
	if err != nil {
		cancel()
		return nil, nil, err
	}
	return r.WithContext(ctx), unregister, nil
}
