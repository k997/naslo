package managercore

// coreclient_sharing_authority_test.go — 签名路径授权通道钉测(naslo-
// hdexl):GetPathAuthority 的信封形状、typed 通道词族与取词失败腿。通道
// 失效是「证据通道不可用」(SERVER_BUSY),不是「没有授权」;Core 侧 typed
// 信封逐字透传(纪律 5,fail-closed 不降级)。

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

func TestGetPathAuthorityChannel(t *testing.T) {
	seenScopes := map[string]int{}
	core := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get(serviceTokenHeader) != testServiceToken {
			w.WriteHeader(http.StatusUnauthorized)
			return
		}
		if r.URL.Path != "/api/v1/service/sharing/path-authority" {
			w.WriteHeader(http.StatusNotFound)
			_, _ = w.Write([]byte(`{"error":{"code":"NOT_FOUND","message":"no such route"}}`))
			return
		}
		scope := r.URL.Query().Get("scope")
		seenScopes[scope]++
		if scope != helper.SharingScopeNFSExport && scope != helper.SharingScopeSMBShare {
			w.WriteHeader(http.StatusUnprocessableEntity)
			_, _ = w.Write([]byte(`{"error":{"code":"SCHEMA_INVALID","message":"fake core: scope is outside the closed vocabulary"}}`))
			return
		}
		w.Write([]byte(`{"tokens":["v1.sig-one","v1.sig-two"],"issuedAt":"2026-11-20T12:00:00.000000000Z"}`))
	}))
	defer core.Close()
	c, err := NewCoreClient(core.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}

	tokens, err := c.GetPathAuthority(t.Context(), helper.SharingScopeNFSExport)
	if err != nil {
		t.Fatalf("GetPathAuthority: %v", err)
	}
	if len(tokens) != 2 || tokens[0] != "v1.sig-one" {
		t.Fatalf("tokens = %v, want the pinned envelope tokens verbatim", tokens)
	}

	// Core 侧 typed 拒绝逐字透传(scope 词表外)。
	if _, err := c.GetPathAuthority(t.Context(), "ftp.export"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("foreign scope = %v, want a typed SCHEMA_INVALID passthrough", err)
	}

	// 通道失效 = SERVER_BUSY(证据通道不可用,不是「没有授权」)。
	c2, err := NewCoreClient("http://127.0.0.1:1", testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient(unreachable): %v", err)
	}
	if _, err := c2.GetPathAuthority(t.Context(), helper.SharingScopeSMBShare); !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("unreachable core = %v, want %s", err, errs.CodeServerBusy)
	}
}

// TestNFSHelperWriteRefusedWhenAuthorityUnreachable:取词失败 = 写动词 typed
// 拒绝,fail-closed——零 helper 触达(无授权就不写)。
func TestNFSHelperWriteRefusedWhenAuthorityUnreachable(t *testing.T) {
	caller := &recordingNFSCaller{reply: func(string, any) (json.RawMessage, error) {
		return json.Marshal(helper.NFSExportsWriteResult{Path: nfsTestFragment, Bytes: 1})
	}}
	failing := func(context.Context, string) ([]string, error) {
		return nil, errs.E(errs.CodeServerBusy, "the core is unreachable")
	}
	seams := nfsHelperSeams(caller, nfsTestFragment, failing)
	before := len(caller.actions)
	if err := seams.write(nfsTestFragment, []byte("content\n")); !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("authority failure = %v, want the typed channel error verbatim", err)
	}
	if len(caller.actions) != before {
		t.Fatal("a failed authority fetch must never reach the helper (no authority, no write)")
	}
}
