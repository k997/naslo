//go:build linux

package files

// trash_c9pm_test.go — naslo-c9pm 回收站提交门序钉测。
//
// 攻击面:SubmitTrash 曾先答策略状态(policyGate → TRASH_DISABLED 409)再过
// 授权(authorize → PERMISSION_DENIED 403)。无授权主体可借两个错误码的差别
// 枚举 folderUid,区分哪些 Shared Folder 启用了回收站(仅策略状态泄露)。
// 修复钉:授权拒绝先于任何策略状态回答,与 extract.go:303-307(授权拒绝
// 先于存在性回答)同一纪律。红:无授权主体对启用/未启用 folder 提交,两者
// 必须同为 PERMISSION_DENIED(403)。

import (
	"testing"

	"naslo/internal/errs"
)

// TestC9PMAuthorizationOutranksPolicyState — 无授权主体对启用与未启用的
// folder 提交回收站,两个错误必须同为 PERMISSION_DENIED:先答 TRASH_DISABLED
// 即泄露该 folder 的回收站启用状态。
func TestC9PMAuthorizationOutranksPolicyState(t *testing.T) {
	f := newTrashFixture(t, Config{Authorizer: refusingAuthorizer{}})
	f.enable("folder-on")
	f.writeRel("a.txt", "unauthorized-submission-content")

	for _, folder := range []string{"folder-on", "folder-off"} {
		if _, err := f.svc.SubmitTrash(t.Context(), TrashRequest{
			Principal: "mallory", FolderUID: folder, RootID: testRootID, Path: "a.txt",
		}); !errs.Is(err, errs.CodePermissionDenied) {
			t.Fatalf("trash submission to %q by an unauthorized principal = %v, want PERMISSION_DENIED (403): the policy state must never be answered before the authorization refusal (extract.go 同钉)",
				folder, err)
		}
	}
}
