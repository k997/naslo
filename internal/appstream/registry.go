// Package appstream 是官方应用(Media/Photos)在途字节流的活动注册表:
// 流式 handler 在进入字节拷贝前把「取消本请求派生 context」登记进注册表,
// 会话撤销/主体全撤/会话到期三类事件凭登记键(session token 哈希、主体
// UID)取消匹配的在途流——architecture.md §7「NAS 会话失效、退出或用户
// 禁用时拒绝新请求,关闭对应活动流」的字节流半边(SSE 拆流见
// internal/events,注册表形状与之同款:取消只投递信号,永不等待流结束、
// 永不做 I/O)。
//
// 键词汇与撤销事件的载荷对齐:sessionID = 持久化 token 哈希
// (auth.TokenHashHex,SessionStore.OnRevoke 单会话分支交给的就是它;
// api 层经注入的 TokenHash 从原始 cookie 算出,events.go 同款——api 是
// 公共设施不 import 域);principalUID = 主体 UID(OnRevoke 空哈希分支 =
// 该主体全部会话消亡,events.Bus.ClosePrincipalStreams 同契约)。
//
// 并发契约:Register/Unregister/Cancel* 全部只取注册表自身锁,取消函数
// 一律在锁外调用——context 取消会同步运行 AfterFunc 等回调,持锁调用可
// 能与回调内的再入死锁;撤销路径(OnRevoke 观察者)因此永不阻塞。
package appstream

import (
	"context"
	"sync"

	"naslo/internal/errs"
)

// stream 是一条在途流的登记项。cancel 取消该请求的派生 context(下游
// 上游请求与 io.Copy 全程由它驱动);登记项凭指针身份在双索引里成对出入。
type stream struct {
	sessionID    string
	principalUID string
	cancel       context.CancelFunc
}

// Registry 是活动流的取消注册表。零值不可用,经 NewRegistry 构造。
type Registry struct {
	mu sync.Mutex
	// bySession/byPrincipal 是同一登记项集合的两个索引(session 维度
	// 供单会话撤销与到期清扫,principal 维度供主体全撤);空集合即删,
	// 长运行不积键。
	bySession   map[string]map[*stream]struct{}
	byPrincipal map[string]map[*stream]struct{}
}

// NewRegistry 构造空注册表。
func NewRegistry() *Registry {
	return &Registry{
		bySession:   make(map[string]map[*stream]struct{}),
		byPrincipal: make(map[string]map[*stream]struct{}),
	}
}

// Register 登记一条在途流,返回注销函数(流结束后调用;幂等,与 Cancel*
// 并发安全——谁先摘除谁生效,后到者空操作)。sessionID/principalUID/cancel
// 任一为空是调用方不变式破坏(guard 之后的请求三者恒在场):typed 拒绝,
// 不登记拆不到的流(fail-closed;调用方据此在写字节前拒绝本请求)。
func (r *Registry) Register(sessionID, principalUID string, cancel context.CancelFunc) (func(), error) {
	if sessionID == "" || principalUID == "" || cancel == nil {
		return nil, errs.E(errs.CodeInternal,
			"appstream: stream registration requires session id, principal uid and cancel")
	}
	st := &stream{sessionID: sessionID, principalUID: principalUID, cancel: cancel}
	r.mu.Lock()
	defer r.mu.Unlock()
	if r.bySession[sessionID] == nil {
		r.bySession[sessionID] = make(map[*stream]struct{})
	}
	r.bySession[sessionID][st] = struct{}{}
	if r.byPrincipal[principalUID] == nil {
		r.byPrincipal[principalUID] = make(map[*stream]struct{})
	}
	r.byPrincipal[principalUID][st] = struct{}{}
	return func() { r.remove(st) }, nil
}

// CancelSession 取消 sessionID 名下全部在途流并返回取消数。空 id 恒 0
// 不通配(空哈希不是「全部」——那是 CancelPrincipal 的事件;未登记流
// 不属于任何会话,绝不能被它误伤)。
func (r *Registry) CancelSession(sessionID string) int {
	if sessionID == "" {
		return 0
	}
	return r.cancelBy(func(st *stream) bool { return st.sessionID == sessionID },
		func() map[*stream]struct{} { return r.bySession[sessionID] })
}

// CancelPrincipal 取消 principalUID 名下全部在途流(跨其所有会话)并
// 返回取消数。空 uid 恒 0 不通配(events.Bus.ClosePrincipalStreams 同款)。
func (r *Registry) CancelPrincipal(principalUID string) int {
	if principalUID == "" {
		return 0
	}
	return r.cancelBy(func(st *stream) bool { return st.principalUID == principalUID },
		func() map[*stream]struct{} { return r.byPrincipal[principalUID] })
}

// cancelBy 在锁内摘除 candidates 里命中 match 的登记项,锁外逐个调用
// 取消函数(取消可能同步运行回调,持锁调用有再入死锁风险),返回取消数。
// 摘除与 Unregister 竞态安全:remove 幂等,同一登记项只被摘一次、取消
// 只被调用一次。
func (r *Registry) cancelBy(match func(*stream) bool, candidates func() map[*stream]struct{}) int {
	r.mu.Lock()
	var targets []*stream
	for st := range candidates() {
		if match(st) {
			targets = append(targets, st)
		}
	}
	for _, st := range targets {
		r.removeLocked(st)
	}
	r.mu.Unlock()
	for _, st := range targets {
		st.cancel()
	}
	return len(targets)
}

// remove 摘除一条登记项(注销路径);幂等。
func (r *Registry) remove(st *stream) {
	r.mu.Lock()
	defer r.mu.Unlock()
	r.removeLocked(st)
}

// removeLocked 摘除登记项并清空双索引的空集合;调用方必须持锁。
func (r *Registry) removeLocked(st *stream) {
	if set := r.bySession[st.sessionID]; set != nil {
		delete(set, st)
		if len(set) == 0 {
			delete(r.bySession, st.sessionID)
		}
	}
	if set := r.byPrincipal[st.principalUID]; set != nil {
		delete(set, st)
		if len(set) == 0 {
			delete(r.byPrincipal, st.principalUID)
		}
	}
}
