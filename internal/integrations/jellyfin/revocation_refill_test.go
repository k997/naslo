package jellyfin

// revocation_refill_test.go — naslo-l60k 批量驱逐的「在途回填」防线钉测:
// evictPrincipalTokens 必须与 forgetCachedUserToken(service.go 既定防
// 线)同一强度——升 tokenEpoch + 清 LRU,而不是裸 delete。并发 userToken
// 的 Sealer.Open 在途时执行撤权,撤权完成后进程缓存(tokens 与 tokenLRU)
// 不得含该 ref:userToken 回填竞争段的 epoch 门是唯一防线,只 delete 不
// 升 epoch 的批量驱逐放行在途回填(§4.3:150 撤权即关入口,缓存残留明文
// 是同一不变量的另一半)。

import (
	"context"
	"testing"
)

// gatedSealer 在指定 ref 的 Open 上设闸:进入即发信号并阻塞到放行,其余
// Seal/Open 直通内层密封面(把「Open 在途」钉成确定性交错,不靠时序)。
type gatedSealer struct {
	inner   CredentialSealer
	gateRef string
	entered chan struct{}
	release chan struct{}
}

func (g *gatedSealer) Seal(ctx context.Context, ref, purpose string, plaintext []byte) error {
	return g.inner.Seal(ctx, ref, purpose, plaintext)
}

func (g *gatedSealer) Open(ctx context.Context, ref, purpose string) ([]byte, error) {
	if ref == g.gateRef {
		g.entered <- struct{}{}
		<-g.release
	}
	return g.inner.Open(ctx, ref, purpose)
}

// evictCachedTokenForTest 把一个 ref 从进程缓存(tokens+LRU)白盒摘除,
// 构造 userToken 的 cache-miss 前置。
func evictCachedTokenForTest(t *testing.T, s *Service, ref string) {
	t.Helper()
	s.tokMu.Lock()
	defer s.tokMu.Unlock()
	delete(s.tokens, ref)
	for i, candidate := range s.tokenLRU {
		if candidate != ref {
			continue
		}
		copy(s.tokenLRU[i:], s.tokenLRU[i+1:])
		s.tokenLRU[len(s.tokenLRU)-1] = ""
		s.tokenLRU = s.tokenLRU[:len(s.tokenLRU)-1]
		break
	}
}

func TestRevokeAccessEvictsInFlightRefill(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish: %v", err)
	}
	binding, err := fx.store.GetSessionBinding(ctx, "naslo-sess-1")
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	ref := binding.BackendSessionRef

	// 白盒构造 cache-miss 前置:EstablishSession 的 finishSessionRebind →
	// credentialEndpoint → userToken 已把 ref 灌进进程缓存;先清掉,让下面
	// 的 userToken 走 未命中 → Sealer.Open 在途窗(等价于进程重启/LRU 淘
	// 汰后第一笔请求的自然未命中)。
	evictCachedTokenForTest(t, fx.svc, ref)

	// 密封面在 gateRef 的 Open 上设闸。
	gate := &gatedSealer{inner: fx.sealer, gateRef: ref,
		entered: make(chan struct{}), release: make(chan struct{})}
	fx.svc.cfg.Sealer = gate

	type refill struct {
		tok string
		err error
	}
	done := make(chan refill, 1)
	go func() {
		tok, err := fx.svc.userToken(ctx, ref)
		done <- refill{tok, err}
	}()
	<-gate.entered // Open 已在途:此刻缓存无 ref、epoch 未动

	if err := fx.svc.RevokeAccess(ctx, fx.appUID, "principal-1"); err != nil {
		t.Fatalf("revoke access: %v", err)
	}
	close(gate.release) // 放行开封:回填的缓存竞争发生在撤权完成之后
	r := <-done
	if r.err != nil {
		t.Fatalf("in-flight open: %v", r.err)
	}
	if r.tok == "" {
		t.Fatal("in-flight open returned no token (caller keeps the single-use plaintext)")
	}

	fx.svc.tokMu.Lock()
	_, cached := fx.svc.tokens[ref]
	lruHit := false
	for _, candidate := range fx.svc.tokenLRU {
		if candidate == ref {
			lruHit = true
		}
	}
	fx.svc.tokMu.Unlock()
	if cached || lruHit {
		t.Fatalf("revoked ref re-entered the process cache after revocation (cached=%t lru=%t)", cached, lruHit)
	}
}
