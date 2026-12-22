package webdav

// auththrottle.go — Basic 认证面的失败节流(naslo-s5y20)。
//
// 缺陷面:授权门(authz.go 的 CredentialFace)原本只承诺「未知主体与坏
// 口令不可区分 + 恒定时间比较」,没有任何失败节流;本 Provider 的监听
// 器是独立 net.Listen(server.go),不经 API mux——Web 登录面的
// LoginLimiter 与 SFTPGo 的后端防护都不覆盖它。非 loopback 暴露后,
// 同一主体/来源的 401 可以无限重试,即在线爆破 NAS 用户口令。
//
// 修复形状(票面双路之①):把「失败节流」写进 CredentialFace 合同,
// 并提供本包的可选节流包装 ThrottledCredentialFace。语义逐条对齐身份域
// LoginLimiter(docs/lessons/identity-security.md §2;本包不 import
// identity/auth:那是身份域的实现,节流在这里是协议面的准入义务,不是
// 复用它的类型):
//
//   - key = principal + "\x00" + peer(peer 是 socket 对端地址,永不读
//     X-Forwarded-For——forwardable header 不是来源事实);
//   - 1 分钟滚动窗内 5 次失败起,指数退避 1s→60s 封顶(每次新失败延长
//     当前退避);退避是延迟不是永久锁定(不做永久锁定导致的简单远程
//     拒绝服务);
//   - 退避窗口内直接拒绝,绝不调用内层核验(退避不得白得一次口令哈希
//     ——否则节流只放大攻击者的时间预算,不减少其哈希预算);
//   - 成功即清账(恢复立刻成立,不等计时器);
//   - 键集有界:满时先逐 IDLE 项,再逐最久未活动项,永逐调用者自己的
//     键(整表清空会让攻击者用合成键洗掉自己的退避——有界结构的淘汰
//     策略是安全属性)。
//
// 三态诚实:节流拒绝与认证边界上的未知主体/坏口令在 wire 上逐字同形
// (同一个 401 + 同一个常量挑战,authorizedFace 唯一出口),401 之外的
// 任何差异都会变成主体存在性信号。
//
// 装配义务(naslo-s5y20 双路之②):CredentialFace 的合同现在包含失败
// 节流;装配层必须把内层核验包进本包装(或提供等价语义的实现),并把
// 它接到 Control.Credentials。未接线 = 合同违反,不是可接受的缺省——
// doc.go 的装配义务清单把它列为重接线票的验收项。

import (
	"sync"
	"time"
)

// 节流参数(与 identity/auth 的登录面同档:5 次/分钟、1s→60s 封顶;
// 本包自己的常数是协议面合同的钉死值,测试逐字引用)。
const (
	// throttleFailuresPerMinute is the failure count inside the rolling
	// window before the backoff engages.
	throttleFailuresPerMinute = 5
	// throttleWindow is the rolling window for the failure count.
	throttleWindow = time.Minute
	// throttleBaseDelay is the first backoff level.
	throttleBaseDelay = time.Second
	// throttleMaxDelay caps the exponential backoff.
	throttleMaxDelay = 60 * time.Second
	// throttleMaxKeys bounds the tracked (principal, peer) keys.
	throttleMaxKeys = 65536
	// throttleMaxTrackedFailures bounds the per-key failure history: the
	// exponential level saturates far earlier (60s cap), so keeping more
	// than 64 timestamps buys nothing but memory.
	throttleMaxTrackedFailures = 64
)

// ThrottledCredentialFace 是 CredentialFace 的失败节流包装(可选类型,
// 由装配层接线;见 auththrottle.go 文件头)。它同时实现
// PeerCredentialFace:授权门优先走带 peer 的入口,节流键才是真实的
// (principal, 来源) 二元组。
//
// 直接调用 VerifyBasic(没有 peer 上下文)时peer 视作空串——键退化为
// 该主体一个全局桶。这仍是节流(不是 fail-open),但装配应通过授权门
// 的 PeerCredentialFace 入口使用它。
type ThrottledCredentialFace struct {
	inner CredentialFace

	mu   sync.Mutex
	keys map[string]*throttleAttempt
	// now is the clock seam (production = time.Now; white-box tests
	// replace it to pin the ladder without sleeps).
	now func() time.Time
}

// throttleAttempt is the per-key attack state.
type throttleAttempt struct {
	fails []time.Time // failure timestamps, pruned to the window
	until time.Time   // current backoff deadline (zero = none)
}

// NewThrottledCredentialFace wraps an inner verification face with the
// failure throttle. A nil inner face is refused by compileGeneration's
// existing wiring gate (an authorization face without a verifier must not
// serve); this constructor does not invent a permissive fallback.
func NewThrottledCredentialFace(inner CredentialFace) *ThrottledCredentialFace {
	return &ThrottledCredentialFace{
		inner: inner,
		keys:  make(map[string]*throttleAttempt),
		now:   time.Now,
	}
}

// VerifyBasic is the CredentialFace entry(pointless peer context: the key
// degrades to the principal's global bucket; still throttled).
func (f *ThrottledCredentialFace) VerifyBasic(principal, password string) bool {
	return f.VerifyBasicFromPeer(principal, password, "")
}

// VerifyBasicFromPeer is the PeerCredentialFace entry: the throttle key is
// (principal, peer). The peer is the socket peer (authorizedFace derives
// it from r.RemoteAddr; never a forwardable header).
func (f *ThrottledCredentialFace) VerifyBasicFromPeer(principal, password, peer string) bool {
	if f == nil || f.inner == nil {
		return false
	}
	key := throttleKey(principal, peer)
	now := f.now()
	if f.retryAfter(key, now) > 0 {
		// 退避窗口内:不调用内层核验(退避不得白得哈希)。
		return false
	}
	if f.inner.VerifyBasic(principal, password) {
		f.recordSuccess(key)
		return true
	}
	f.recordFailure(key, now)
	return false
}

// throttleKey builds the throttle key from principal and peer (NUL is not
// a legal principal byte: authz.go's ValidatePrincipal rejects control
// characters, so the join is unambiguous).
func throttleKey(principal, peer string) string {
	return principal + "\x00" + peer
}

// retryAfter reports how long the key must wait (0 = allowed now).
func (f *ThrottledCredentialFace) retryAfter(key string, now time.Time) time.Duration {
	f.mu.Lock()
	defer f.mu.Unlock()
	a, ok := f.keys[key]
	if !ok || now.After(a.until) {
		return 0
	}
	return a.until.Sub(now)
}

// recordFailure counts one failed attempt and extends the exponential
// backoff once the threshold is reached.
func (f *ThrottledCredentialFace) recordFailure(key string, now time.Time) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.evictLocked(key, now)
	a := f.keys[key]
	if a == nil {
		a = &throttleAttempt{}
		f.keys[key] = a
	}
	cutoff := now.Add(-throttleWindow)
	kept := a.fails[:0]
	for _, t := range a.fails {
		if t.After(cutoff) {
			kept = append(kept, t)
		}
	}
	a.fails = append(kept, now)
	if len(a.fails) > throttleMaxTrackedFailures {
		a.fails = append([]time.Time(nil), a.fails[len(a.fails)-throttleMaxTrackedFailures:]...)
	}
	if len(a.fails) >= throttleFailuresPerMinute {
		level := uint(len(a.fails) - throttleFailuresPerMinute)
		delay := throttleBaseDelay << level
		if delay > throttleMaxDelay || delay <= 0 { // cap and overflow guard
			delay = throttleMaxDelay
		}
		a.until = now.Add(delay)
	}
}

// recordSuccess clears the key: recovery is immediate on success.
func (f *ThrottledCredentialFace) recordSuccess(key string) {
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.keys, key)
}

// evictLocked makes room for one more key without wiping live state: idle
// entries first, then the least-recently-active ones, never the caller's
// own key.
func (f *ThrottledCredentialFace) evictLocked(self string, now time.Time) {
	if len(f.keys) < throttleMaxKeys {
		return
	}
	for k, a := range f.keys {
		if k == self {
			continue
		}
		if now.After(a.until) && len(a.fails) == 0 {
			delete(f.keys, k)
			if len(f.keys) < throttleMaxKeys {
				return
			}
		}
	}
	for len(f.keys) >= throttleMaxKeys {
		oldestKey := ""
		var oldest time.Time
		for k, a := range f.keys {
			if k == self {
				continue
			}
			var act time.Time
			if len(a.fails) > 0 {
				act = a.fails[len(a.fails)-1]
			}
			if oldestKey == "" || act.Before(oldest) {
				oldestKey, oldest = k, act
			}
		}
		if oldestKey == "" {
			// Only the caller's own key remains (degenerate single-key map).
			return
		}
		delete(f.keys, oldestKey)
	}
}

// PeerCredentialFace is the OPTIONAL peer-aware extension of
// CredentialFace (ThrottledCredentialFace implements it): the face gets
// the socket peer so its failure throttle can key on (principal, peer).
// authorizedFace prefers this entry whenever the wired face carries it.
//
// 合同:peer 是请求的 socket 对端地址(r.RemoteAddr 的 host 部分),永
// 不来自 X-Forwarded-For 一类可转发的 header;实现方必须把认证失败按
// (principal, peer) 节流,并保持未知主体/坏口令/节流拒绝三者同形。
type PeerCredentialFace interface {
	VerifyBasicFromPeer(principal, password, peer string) bool
}
