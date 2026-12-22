package managercore

// naslo-6om78② Manager 侧通道路由钉测：片段写与 exportfs 装载只经
// nas-helper 受控动作交付；词形外的 argv/路径与不一致的回执一律 typed
// 拒绝（本进程对 root 属主的 exports 目录零直写）。

import (
	"context"
	"encoding/json"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/providers/nfs"
)

// recordingNFSCaller 记录 helper 调用并回放脚本化回执。
type recordingNFSCaller struct {
	actions []string
	payload []any
	reply   func(action string, payload any) (json.RawMessage, error)
}

func (c *recordingNFSCaller) Call(_ context.Context, action string, payload any) (json.RawMessage, error) {
	c.actions = append(c.actions, action)
	c.payload = append(c.payload, payload)
	return c.reply(action, payload)
}

const nfsTestFragment = "/etc/exports.d/naslo.exports"

// stubPathAuthority 是取词缝的测试替身(naslo-hdexl):回放一枚占位 token,
// 断言它随 payload 原样透传(Manager 对 token 零解析零验签)。
func stubPathAuthority() PathAuthoritySource {
	return func(_ context.Context, scope string) ([]string, error) {
		return []string{"v1.stub-authority-for-" + scope}, nil
	}
}

func TestNFSHelperWriteDeliversPinnedBytes(t *testing.T) {
	caller := &recordingNFSCaller{reply: func(action string, payload any) (json.RawMessage, error) {
		if action != helper.ActionNFSExportsWrite {
			t.Fatalf("action = %q, want %s", action, helper.ActionNFSExportsWrite)
		}
		p, ok := payload.(helper.NFSExportsPayload)
		if !ok {
			t.Fatalf("payload = %T, want helper.NFSExportsPayload", payload)
		}
		if len(p.AuthorityTokens) != 1 || p.AuthorityTokens[0] != "v1.stub-authority-for-nfs.export" {
			t.Fatalf("payload tokens = %v, want the stubbed authority token riding the payload", p.AuthorityTokens)
		}
		return json.Marshal(helper.NFSExportsWriteResult{Path: nfsTestFragment, Bytes: len(p.Content)})
	}}
	seams := nfsHelperSeams(caller, nfsTestFragment, stubPathAuthority())
	if seams.run == nil || seams.write == nil {
		t.Fatal("a present caller must yield both seams")
	}
	content := []byte("fragment bytes\n")
	if err := seams.write(nfsTestFragment, content); err != nil {
		t.Fatalf("helper write = %v", err)
	}
	if len(caller.actions) != 1 || caller.actions[0] != helper.ActionNFSExportsWrite {
		t.Fatalf("caller actions = %v, want exactly the exports write", caller.actions)
	}

	t.Run("a different path is refused before any call", func(t *testing.T) {
		before := len(caller.actions)
		if err := seams.write("/etc/exports", content); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("off-pin write path = %v, want a typed internal refusal", err)
		}
		if len(caller.actions) != before {
			t.Fatal("an off-pin path must never reach the helper")
		}
	})
	t.Run("a receipt with a different byte count is refused as unverifiable", func(t *testing.T) {
		lying := &recordingNFSCaller{reply: func(string, any) (json.RawMessage, error) {
			return json.Marshal(helper.NFSExportsWriteResult{Path: nfsTestFragment, Bytes: 1})
		}}
		lieSeams := nfsHelperSeams(lying, nfsTestFragment, stubPathAuthority())
		if err := lieSeams.write(nfsTestFragment, content); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("mismatched byte count = %v, want a typed refusal", err)
		}
	})
	t.Run("a receipt landing elsewhere is refused as unverifiable", func(t *testing.T) {
		lying := &recordingNFSCaller{reply: func(string, any) (json.RawMessage, error) {
			return json.Marshal(helper.NFSExportsWriteResult{Path: "/tmp/elsewhere", Bytes: len(content)})
		}}
		lieSeams := nfsHelperSeams(lying, nfsTestFragment, stubPathAuthority())
		if err := lieSeams.write(nfsTestFragment, content); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("mislanded receipt = %v, want a typed refusal", err)
		}
	})
}

func TestNFSHelperReloadRidesThePinnedArgv(t *testing.T) {
	caller := &recordingNFSCaller{reply: func(action string, payload any) (json.RawMessage, error) {
		if action != helper.ActionNFSExportfsReload {
			t.Fatalf("action = %q, want %s", action, helper.ActionNFSExportfsReload)
		}
		return json.Marshal(helper.AggResult{ExitCode: 0})
	}}
	seams := nfsHelperSeams(caller, nfsTestFragment, stubPathAuthority())

	res, err := seams.run(context.Background(), nfs.ClassExportfsReload, []string{"-ra"}, nil)
	if err != nil || res.ExitCode != 0 {
		t.Fatalf("reload via helper = (%+v, %v), want the observed exit 0", res, err)
	}
	if len(caller.actions) != 1 || caller.actions[0] != helper.ActionNFSExportfsReload {
		t.Fatalf("caller actions = %v, want the reload action", caller.actions)
	}

	t.Run("a drifted argv is refused before any call", func(t *testing.T) {
		before := len(caller.actions)
		for _, bad := range [][]string{{"-r"}, {"-ra", "extra"}, nil} {
			if _, err := seams.run(context.Background(), nfs.ClassExportfsReload, bad, nil); !errs.Is(err, errs.CodeInternal) {
				t.Fatalf("argv %q = %v, want a typed refusal (only the pinned argv rides the helper)", bad, err)
			}
		}
		if len(caller.actions) != before {
			t.Fatal("a drifted argv must never reach the helper")
		}
	})
	t.Run("observation classes stay in-process", func(t *testing.T) {
		for _, class := range []string{nfs.ClassExportfsList, nfs.ClassShowmountQuery} {
			if _, err := seams.run(context.Background(), class, nil, nil); !errs.Is(err, errs.CodeUnsupported) {
				t.Fatalf("observation class %q = %v, want UNSUPPORTED (the manager form delivers only the pinned reload)", class, err)
			}
		}
	})
	t.Run("an unreadable helper result is a typed internal error", func(t *testing.T) {
		bad := &recordingNFSCaller{reply: func(string, any) (json.RawMessage, error) {
			return json.RawMessage("{"), nil
		}}
		if _, err := nfsHelperSeams(bad, nfsTestFragment, stubPathAuthority()).run(context.Background(), nfs.ClassExportfsReload, []string{"-ra"}, nil); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("unreadable helper result = %v, want INTERNAL", err)
		}
	})
	t.Run("an absent caller yields no seams", func(t *testing.T) {
		if s := nfsHelperSeams(nil, nfsTestFragment, stubPathAuthority()); s.run != nil || s.write != nil {
			t.Fatalf("seams without a caller = %+v, want the honest zero value", s)
		}
	})
}

// TestLocalNFSSeamResultShape pins the executil.Result fold: helper's
// observed exit code and both streams reach the control face verbatim.
func TestNFSHelperDeliverFoldsObservedStreams(t *testing.T) {
	caller := &recordingNFSCaller{reply: func(string, any) (json.RawMessage, error) {
		return json.Marshal(helper.AggResult{ExitCode: 2, Stdout: "out", Stderr: "err"})
	}}
	res, err := nfsHelperDeliver(context.Background(), caller, helper.ActionNFSExportfsReload, helper.NFSExportsPayload{})
	if err != nil {
		t.Fatalf("deliver: %v", err)
	}
	want := executil.Result{ExitCode: 2, Stdout: []byte("out"), Stderr: []byte("err")}
	if res.ExitCode != want.ExitCode || string(res.Stdout) != string(want.Stdout) || string(res.Stderr) != string(want.Stderr) {
		t.Fatalf("folded result = %+v, want %+v", res, want)
	}
}
