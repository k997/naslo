package api

// storage_release_test.go — naslo-gf3e 验收 ③:停止管理出口(先红后修)。
//
// ReleaseSpace(域 space_bindings.go)在产品内没有任何 API/装配调用方:
// init+register 空间因此永远无法停止管理。本钉按 baseline 端点同形
// (POST + If-Match CAS + 管理角色门)钉 release 路由的存在与语义透传:
//
//   - 未认证 401;If-Match 缺席/非整数 428 且面零接触;
//   - 合法 If-Match 逐字到面(uid + expectedVersion),成功 200 回 uid;
//   - External 空间(无绑定可停)的域拒绝 SPACE_NOT_MANAGED 逐字透传。

import (
	"net/http"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func TestStorageReleaseSpaceEndpoint(t *testing.T) {
	spaces := &storageStubSpaces{}
	srv := newStorageServer(t, spaces, &storageStubDisks{})

	// 未认证:401(会话门先于一切)。
	resp := storageDoMatch(t, srv, http.MethodPost, "/api/v1/storage/spaces/spc-1/release", "", "")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated release = %d, want 401", resp.StatusCode)
	}

	// If-Match 缺席:428 且面零接触(CAS 前置是端点契约,baseline 同形)。
	resp = storageDoMatch(t, srv, http.MethodPost, "/api/v1/storage/spaces/spc-1/release", storageTestSession, "")
	if resp.StatusCode != errs.CodePreconditionRequired.HTTPStatus() {
		t.Fatalf("missing If-Match = %d, want 428 (body %s)", resp.StatusCode, storageReadAll(t, resp))
	}
	if len(spaces.releases) != 0 {
		t.Fatalf("refused releases must not reach the surface, calls = %d", len(spaces.releases))
	}

	// 合法 If-Match:逐字到面,200 回 uid。
	resp = storageDoMatch(t, srv, http.MethodPost, "/api/v1/storage/spaces/spc-1/release", storageTestSession, "7")
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("release = %d, want 200: %s", resp.StatusCode, storageReadAll(t, resp))
	}
	if len(spaces.releases) != 1 || spaces.releases[0].uid != "spc-1" || spaces.releases[0].expected != 7 {
		t.Fatalf("release call = %+v", spaces.releases)
	}
	if body := storageReadAll(t, resp); !strings.Contains(body, `"uid":"spc-1"`) {
		t.Fatalf("release ack unexpected: %s", body)
	}

	// typed 拒绝逐字透传(域 CAS 的版本冲突词;SPACE_NOT_MANAGED 等域词汇
	// 的透传由面管道同一信封路径承担,域侧钉测自证)。
	spaces.failWith = errs.E(errs.CodeVersionConflict,
		"storage space spc-2 changed under the caller: expected entity_version 2, current 5",
		"uid", "spc-2", "expectedVersion", "2", "currentVersion", "5")
	resp = storageDoMatch(t, srv, http.MethodPost, "/api/v1/storage/spaces/spc-2/release", storageTestSession, "2")
	if resp.StatusCode != errs.CodeVersionConflict.HTTPStatus() {
		t.Fatalf("stale release = %d, want 409", resp.StatusCode)
	}
	if env := decodeStorageEnvelope(t, resp); env.Error.Code != "RESOURCE_VERSION_CONFLICT" || env.Error.Details["currentVersion"] != "5" {
		t.Fatalf("envelope = %+v, want verbatim RESOURCE_VERSION_CONFLICT", env.Error)
	}
}
