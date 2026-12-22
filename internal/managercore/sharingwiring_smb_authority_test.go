package managercore

// sharingwiring_smb_authority_test.go — SMB 配写通道的签名路径授权围栏
// 钉测(naslo-nsw39,补 naslo-hdexl 的 SMB 半边):token 取词经 CoreClient
// 对 fakeCorePlane 的真 HTTP 链(签发面替身)原样随 payload 透传(Manager
// 零解析零验签)、备份动作零授权消费、取词失败 typed 拒绝零 helper 触达。
// NFS 半边的同款钉测在 sharingwiring_nfs_test.go /
// coreclient_sharing_authority_test.go——本文件对齐补齐,hdexl commit
// 声称的「拒绝腿全钉」自此对 Manager SMB 侧也成立。

import (
	"context"
	"encoding/json"
	"net/http/httptest"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/providers/smb"
)

// recordingSMBCaller 记录每次 helper 动作与载荷(回执按调用方给的脚本
// 回放;断言面是「动作被叫到、token 随载荷」的路由事实)。
type recordingSMBCaller struct {
	actions  []string
	payloads []helper.SMBConfigPayload
	reply    func(action string, payload helper.SMBConfigPayload) (json.RawMessage, error)
}

func (c *recordingSMBCaller) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	raw, err := json.Marshal(payload)
	if err != nil {
		return nil, err
	}
	var p helper.SMBConfigPayload
	if err := json.Unmarshal(raw, &p); err != nil {
		return nil, err
	}
	c.actions = append(c.actions, action)
	c.payloads = append(c.payloads, p)
	if c.reply == nil {
		return nil, errs.E(errs.CodeInternal, "recording smb caller: no reply scripted")
	}
	return c.reply(action, p)
}

// smbAuthorityTestSpec 构造最小可用的实例 spec(词形门只消费 ConfigPath)。
func smbAuthorityTestSpec(t *testing.T) smb.Spec {
	t.Helper()
	root := t.TempDir()
	spec := smb.Spec{
		Address:    "127.0.0.1",
		Port:       445,
		ConfigPath: filepath.Join(root, "smb.conf"),
		LogBase:    filepath.Join(root, "log"),
	}
	if err := spec.Validate(); err != nil {
		t.Fatalf("smb spec: %v", err)
	}
	return spec
}

// TestSMBHelperWriteDeliversAuthorityTokens:naslo-hdexl 的 SMB 半边——
// 配置写动作携带 smb.share scope 的签名 token 集随 payload 原样透传
// (经 CoreClient→fakeCorePlane 的真 HTTP 签发链);备份动作不消费授权
// 材料(内容身份门只认落盘现状)。
func TestSMBHelperWriteDeliversAuthorityTokens(t *testing.T) {
	spec := smbAuthorityTestSpec(t)
	core := &fakeCorePlane{token: testServiceToken, folders: map[string][]CoreFolder{}}
	core.setPathAuthorityTokens([]string{"v1.smb-stub-one", "v1.smb-stub-two"})
	srv := httptest.NewServer(core.handler())
	t.Cleanup(srv.Close)
	client, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}

	caller := &recordingSMBCaller{reply: func(action string, p helper.SMBConfigPayload) (json.RawMessage, error) {
		if action == helper.ActionSMBConfigWrite {
			return json.Marshal(helper.SMBConfigWriteResult{Path: spec.ConfigPath, Bytes: len(p.Content)})
		}
		return json.Marshal(helper.SMBConfigWriteResult{Path: spec.ConfigPath + ".bak", Bytes: len(p.Content)})
	}}
	write := smbHelperConfigWrite(caller, spec, client.GetPathAuthority)

	if err := write(spec.ConfigPath, []byte("[global]\n")); err != nil {
		t.Fatalf("config write = %v", err)
	}
	if len(caller.actions) != 1 || caller.actions[0] != helper.ActionSMBConfigWrite {
		t.Fatalf("actions = %v, want exactly the config write", caller.actions)
	}
	got := caller.payloads[0].AuthorityTokens
	if len(got) != 2 || got[0] != "v1.smb-stub-one" || got[1] != "v1.smb-stub-two" {
		t.Fatalf("payload tokens = %v, want the signed tokens riding the payload verbatim", got)
	}

	// 备份腿:不取词、零 token(备份动作的内容身份门不消费授权材料)。
	if err := write(spec.ConfigPath+".bak", []byte("[global]\n")); err != nil {
		t.Fatalf("backup write = %v", err)
	}
	if len(caller.actions) != 2 || caller.actions[1] != helper.ActionSMBConfigBackup {
		t.Fatalf("actions = %v, want the backup write second", caller.actions)
	}
	if toks := caller.payloads[1].AuthorityTokens; len(toks) != 0 {
		t.Fatalf("backup payload tokens = %v, want none (backups consume no authority material)", toks)
	}
}

// TestSMBHelperWriteRefusedWhenAuthorityUnreachable:取词失败 = 配写动词
// typed 拒绝,fail-closed——零 helper 触达(无授权就不写)。
func TestSMBHelperWriteRefusedWhenAuthorityUnreachable(t *testing.T) {
	spec := smbAuthorityTestSpec(t)
	caller := &recordingSMBCaller{reply: func(string, helper.SMBConfigPayload) (json.RawMessage, error) {
		return nil, errs.E(errs.CodeInternal, "the helper must not be reached without authority")
	}}
	failing := func(context.Context, string) ([]string, error) {
		return nil, errs.E(errs.CodeServerBusy, "the core is unreachable")
	}
	write := smbHelperConfigWrite(caller, spec, failing)
	if err := write(spec.ConfigPath, []byte("[global]\n")); !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("unreachable authority = %v, want %s", err, errs.CodeServerBusy)
	}
	if len(caller.actions) != 0 {
		t.Fatalf("helper actions = %v, want zero (no authority, no write)", caller.actions)
	}
}
