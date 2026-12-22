package s3gateway

// converge_test.go — 授权收敛注入缝的钉测(naslo-ppx):Apply 管线里收敛腿
// 的时序(就绪之后、最终观察之前)与失败折叠(交付失败不结算结局,Detail
// 如实携带,结局由观察裁决——写后必观察,SH-19)。生产缝(ApplyAuthorization
// × 真网关)的真机证据在 vertical_docker_test.go。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// TestApplyConvergenceRunsBetweenStartAndObserve 钉三件事:
//
//  1. 收敛缝恰被调用一次,且时序 = start 之后、最终观察之前(bucket policy
//     的 put 必须先于 L2 字节比对,否则首发带 grant 的 plan 恒假落 drifted);
//  2. 收敛交付失败不结算结局:回执状态仍由脚本化观察裁决,交付失败逐字进
//     Detail(ACK 不是证据);
//  3. 收敛腿未接线(nil)= 诚实缺席:管线照常,绝不冒充收敛成功。
func TestApplyConvergenceRunsBetweenStartAndObserve(t *testing.T) {
	for _, tc := range []struct {
		name       string
		converge   func(ctx context.Context, in RenderInput, client *Client) error
		wantInSpec bool
		wantDetail string
	}{
		{
			name:       "converge succeeds",
			converge:   func(ctx context.Context, in RenderInput, client *Client) error { return nil },
			wantInSpec: true,
		},
		{
			name: "converge delivery fails, observation decides",
			converge: func(ctx context.Context, in RenderInput, client *Client) error {
				return errors.New("put policy: connection reset")
			},
			wantInSpec: true,
			wantDetail: "authorization convergence delivery failed (put policy: connection reset); the outcome is decided by the re-observation, never by the delivery ack",
		},
		{
			name:       "convergence leg unwired (honest absence)",
			converge:   nil,
			wantInSpec: false,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			root := t.TempDir()
			in := observeInput()
			art, err := Render(in)
			if err != nil {
				t.Fatalf("render: %v", err)
			}
			ctl := NewControl(filepath.Join(root, "plan.plan"))
			ctl.ProofWindow = 2 * time.Second

			var order []string
			// 就绪等待窗拨的是 gen 端点:真监听器(一次性 HTTP 面)让
			// awaitReady 立刻可判定,本测试只关心管线时序。
			srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {}))
			defer srv.Close()
			ctl.start = func(ctx context.Context, planPath string, a Artifact, rin RenderInput, creds GatewayCredentials) (*generation, error) {
				order = append(order, "start")
				return &generation{cancel: func() {}, baseURL: srv.URL,
					planDigest: a.Digest, planBody: a.Body, done: make(chan struct{})}, nil
			}
			if tc.converge != nil {
				// 记录器包裹注入缝:钉时序 + 转交场景失败。nil 场景不注入
				// (真缺席,不是返回 nil 的假接线)。
				ctl.converge = func(ctx context.Context, in RenderInput, client *Client) error {
					order = append(order, "converge")
					return tc.converge(ctx, in, client)
				}
			}
			ctl.observe = func(ctx context.Context, in RenderInput, live LoadedFace) (Observation, error) {
				order = append(order, "observe")
				return Observation{Availability: "Available"}, nil
			}

			rec, err := ctl.Apply(context.Background(), in, GatewayCredentials{
				RootAccessKey: "AKIA01ROOTTESTKEY", RootSecretKey: "root-secret",
			}, "")
			if err != nil {
				t.Fatalf("apply: %v", err)
			}
			got := fmt.Sprint(order)
			if tc.wantInSpec {
				if got != "[start converge observe]" {
					t.Fatalf("pipeline order = %s, want [start converge observe] (convergence must land between readiness and the final observation)", got)
				}
			} else if got != "[start observe]" {
				t.Fatalf("pipeline order = %s, want [start observe] (unwired leg is an honest absence)", got)
			}
			if rec.State != StateServing {
				// 脚本观察全正 → serving;回执状态必须忠实于观察,不因收敛
				// 腿的成功/失败漂移(交付 ACK 不是证据)。
				t.Fatalf("state = %s (%s), want serving (the observation is the only verdict)", rec.State, rec.Detail)
			}
			if tc.wantDetail != "" && !strings.Contains(rec.Detail, tc.wantDetail) {
				t.Fatalf("detail = %q, want it to carry %q", rec.Detail, tc.wantDetail)
			}
			// 落盘读回:收敛腿不改变 plan 落盘语义。
			persisted, rerr := os.ReadFile(ctl.PlanPath)
			if rerr != nil || string(persisted) != art.Body {
				t.Fatalf("plan artifact not persisted byte-identically: %v", rerr)
			}
		})
	}
}
