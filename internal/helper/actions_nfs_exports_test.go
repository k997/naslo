package helper

// naslo-6om78② 钉测：NFS 受控动作族。内容门按 exports(5) 语法与渲染器
// 键集白名单逐行钉形；写腿走 fd 锚定原子写 + 读回复核；装载腿是钉死
// argv 的效果交付型动作（ACK 不是证据，结算归调用方三链观察）。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"os"
	"path/filepath"
	"reflect"
	"testing"
	"time"

	"naslo/internal/errs"
)

// nfsFragmentSample 是渲染器产物的同形样本（managed header + 一条导出
// 行；选项顺序与 baselineOptions 逐字一致）。
func nfsFragmentSample(path string) string {
	return nfsManagedHeaderPrefix + "pin-0000000000000000000001\n" +
		"# Every client spec carries the pinned baseline: sync, root_squash,\n" +
		"# no_subtree_check, secure (reserved client ports).\n" +
		path + " 192.168.77.0/24(rw,sync,root_squash,no_subtree_check,secure)\n"
}

// newNFSExportsRegistry 在临时父目录里登记本族（片段不预建 = 首落盘）。
// 返回的 authorityFixture 是真实签发器（真 ed25519 + 钉定公钥 + 真实授权
// 树）——naslo-hdexl 起写动作过签名路径授权围栏，绿腿须为真实存在的导出
// 路径铸 token（authorityFixture.token，scope 恒 nfs.export）。
func newNFSExportsRegistry(t *testing.T) (*Registry, string, string, *authorityFixture) {
	t.Helper()
	dir := t.TempDir()
	if err := os.Chmod(dir, 0o755); err != nil {
		t.Fatal(err)
	}
	fragment := filepath.Join(dir, "naslo.exports")
	fixture := newAuthorityFixture(t)
	registry := NewRegistry()
	registered, err := registry.RegisterNFSExportsFamily(NFSExportsTools{
		FragmentPath: fragment,
		ExportfsTool: testExecutable(t),
		Authority:    fixture.authority(),
	})
	if err != nil {
		t.Fatalf("register nfs exports family: %v", err)
	}
	want := []string{ActionNFSExportsWrite, ActionNFSExportfsReload}
	if !reflect.DeepEqual(registered, want) {
		t.Fatalf("registered = %v, want %v", registered, want)
	}
	return registry, dir, fragment, fixture
}

func TestNFSExportsFamilyRegistersThePinnedSurface(t *testing.T) {
	registry, _, _, _ := newNFSExportsRegistry(t)
	if types := registry.Types(); !reflect.DeepEqual(types, []string{ActionNFSExportfsReload, ActionNFSExportsWrite}) {
		t.Fatalf("Types() = %v, want the two NFS actions", types)
	}

	t.Run("missing fragment path keeps the family unregistered", func(t *testing.T) {
		r := NewRegistry()
		registered, err := r.RegisterNFSExportsFamily(NFSExportsTools{ExportfsTool: testExecutable(t)})
		if err != nil || len(registered) != 0 || len(r.Types()) != 0 {
			t.Fatalf("empty fragment path = (%v, %v), want honest absence", registered, err)
		}
	})
	t.Run("relative fragment path is a boot refusal", func(t *testing.T) {
		r := NewRegistry()
		if _, err := r.RegisterNFSExportsFamily(NFSExportsTools{FragmentPath: "etc/exports.d/x.exports"}); !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("relative path = %v, want %s", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("absent exportfs tool drops only the reload action", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		registered, err := r.RegisterNFSExportsFamily(NFSExportsTools{
			FragmentPath: filepath.Join(dir, "naslo.exports"),
			ExportfsTool: filepath.Join(dir, "missing-exportfs"),
		})
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(registered, []string{ActionNFSExportsWrite}) {
			t.Fatalf("registered = %v, want the write action only", registered)
		}
	})
	t.Run("a generic write root covering the fragment is a boot refusal", func(t *testing.T) {
		dir := t.TempDir()
		r := NewRegistry()
		if _, err := r.RegisterFileWriteFamily([]string{dir}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RegisterNFSExportsFamily(NFSExportsTools{
			FragmentPath: filepath.Join(dir, "naslo.exports"),
		}); !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("write root covering the fragment = %v, want %s (the content whitelist must not be bypassable)", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("a generic write root on the sibling glob directory is a boot refusal (naslo-nyu2k)", func(t *testing.T) {
		// F2 组合:自定义片段(/etc/exports)时,写根落在 /etc/exports.d
		// ——不是片段祖先,旧检查不拒;file.write 可在 glob 目录里落
		// evil.exports 被 exportfs 装载,内容门全旁路。
		fragmentDir := t.TempDir()
		r := NewRegistry()
		if _, err := r.RegisterFileWriteFamily([]string{"/etc/exports.d"}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RegisterNFSExportsFamily(NFSExportsTools{
			FragmentPath: filepath.Join(fragmentDir, "naslo.exports"),
		}); !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("write root on the sibling glob directory = %v, want %s (the *.exports glob face must not be bypassable)", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("a generic write root covering the exports main file is a boot refusal (naslo-nyu2k)", func(t *testing.T) {
		// /etc/exports 主文件是 exportfs 的固定消费面:写根覆盖它即可
		// 直接落任意 exports 词形,与片段无关。自定义片段(临时目录)
		// + 写根 /etc 的组合修前不拒。
		fragmentDir := t.TempDir()
		r := NewRegistry()
		if _, err := r.RegisterFileWriteFamily([]string{"/etc"}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RegisterNFSExportsFamily(NFSExportsTools{
			FragmentPath: filepath.Join(fragmentDir, "naslo.exports"),
		}); !errs.Is(err, CodeHelperConfigInvalid) {
			t.Fatalf("write root covering /etc/exports = %v, want %s (the main exports file is a consumption face)", err, CodeHelperConfigInvalid)
		}
	})
	t.Run("a write root strictly inside the fragment directory still registers (exportfs 不递归)", func(t *testing.T) {
		// 写根严格位于片段目录之内:exportfs 只装载 *.exports 一层,
		// 子目录不消费——这是合法形状,不得误拒(反钉)。
		fragmentDir := t.TempDir()
		sub := filepath.Join(fragmentDir, "sub")
		if err := os.Mkdir(sub, 0o755); err != nil {
			t.Fatal(err)
		}
		r := NewRegistry()
		if _, err := r.RegisterFileWriteFamily([]string{sub}); err != nil {
			t.Fatal(err)
		}
		if _, err := r.RegisterNFSExportsFamily(NFSExportsTools{
			FragmentPath: filepath.Join(fragmentDir, "naslo.exports"),
		}); err != nil {
			t.Fatalf("write root inside the fragment directory must register: %v", err)
		}
	})
}

func TestNFSExportsContentWhitelist(t *testing.T) {
	registry, _, fragment, fixture := newNFSExportsRegistry(t)
	entry, ok := registry.lookup(ActionNFSExportsWrite)
	if !ok {
		t.Fatal("nfs.exports.write is not registered")
	}
	// naslo-hdexl 起导出路径必须真实存在且被签名 token 覆盖:形状腿仍是纯
	// 词形判定(内容门先于授权门,拒绝腿不需要 token);绿腿为真实目录铸
	// token(fixture 的授权根 + media folder,nfs.export scope)。
	exportPath := fixture.folderPath

	refuse := func(t *testing.T, content string, wantReason string) {
		t.Helper()
		_, err := entry.prepare(mustJSON(t, NFSExportsPayload{Content: []byte(content)}))
		if !errs.Is(err, CodeHelperGateRefused) {
			t.Fatalf("content %q = %v, want %s", content, err, CodeHelperGateRefused)
		}
		var typed *errs.Error
		if !errors.As(err, &typed) || typed.Details["reason"] != wantReason {
			t.Fatalf("content %q refusal reason = %v, want %q", content, err, wantReason)
		}
	}

	t.Run("the renderer shape passes", func(t *testing.T) {
		if err := ValidateNFSExportsContent([]byte(nfsFragmentSample(exportPath))); err != nil {
			t.Fatalf("renderer-shaped content refused: %v", err)
		}
	})
	t.Run("an export line outside the option vocabulary is refused", func(t *testing.T) {
		refuse(t,
			exportPath+" 192.168.77.0/24(rw,sync,no_root_squash,no_subtree_check,secure)\n",
			ReasonNFSExportsContentInvalid)
	})
	t.Run("a foreign option is refused", func(t *testing.T) {
		refuse(t, exportPath+" *(rw,no_root_squash)\n", ReasonNFSExportsContentInvalid)
	})
	t.Run("an option list in a foreign order is refused", func(t *testing.T) {
		refuse(t, exportPath+" *(rw,root_squash,secure,sync,no_subtree_check)\n", ReasonNFSExportsContentInvalid)
	})
	t.Run("an unmanaged comment is refused", func(t *testing.T) {
		refuse(t, "# hello\n"+exportPath+" *(rw,sync,root_squash,no_subtree_check,secure)\n", ReasonNFSExportsContentInvalid)
	})
	t.Run("a non-absolute export path is refused", func(t *testing.T) {
		refuse(t, "srv/spaces/media *(rw,sync,root_squash,no_subtree_check,secure)\n", ReasonNFSExportsContentInvalid)
	})
	t.Run("the filesystem root is refused", func(t *testing.T) {
		refuse(t, "/ *(rw,sync,root_squash,no_subtree_check,secure)\n", ReasonNFSExportsContentInvalid)
	})
	t.Run("an escape in the export path is refused", func(t *testing.T) {
		refuse(t, "/srv/../etc *(rw,sync,root_squash,no_subtree_check,secure)\n", ReasonNFSExportsContentInvalid)
	})
	t.Run("a path carrying grammar structure is refused", func(t *testing.T) {
		refuse(t, "/srv/a b *(rw,sync,root_squash,no_subtree_check,secure)\n", ReasonNFSExportsContentInvalid)
	})
	t.Run("a bare comment-only fragment is refused", func(t *testing.T) {
		refuse(t, nfsManagedHeaderPrefix+"pin-0000000000000000000001\n", ReasonNFSExportsContentInvalid)
	})
	t.Run("content without a trailing newline is refused", func(t *testing.T) {
		refuse(t, exportPath+" *(rw,sync,root_squash,no_subtree_check,secure)", ReasonNFSExportsContentInvalid)
	})
	t.Run("an over-budget fragment is refused", func(t *testing.T) {
		big := make([]byte, maxNFSExportsBytes+1)
		for i := range big {
			big[i] = '#'
		}
		refuse(t, string(big), ReasonNFSExportsContentInvalid)
	})

	t.Run("a valid write lands atomically and reads back", func(t *testing.T) {
		content := []byte(nfsFragmentSample(exportPath))
		tokens := []string{fixture.token(t, nil)} // 真实目录的 nfs.export 授权
		eff, err := entry.prepare(mustJSON(t, NFSExportsPayload{Content: content, AuthorityTokens: tokens}))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		result, err := eff.direct(context.Background())
		if err != nil {
			t.Fatalf("write: %v", err)
		}
		res, ok := result.(NFSExportsWriteResult)
		if !ok || res.Path != fragment || res.Bytes != len(content) {
			t.Fatalf("write result = %#v, want the pinned fragment and byte count", result)
		}
		sum := sha256.Sum256(content)
		if res.SHA256 != hex.EncodeToString(sum[:]) {
			t.Fatalf("digest = %q, want the content digest %x", res.SHA256, sum)
		}
		got, err := os.ReadFile(fragment)
		if err != nil {
			t.Fatal(err)
		}
		if !reflect.DeepEqual(got, content) {
			t.Fatalf("fragment bytes = %q, want the written content", got)
		}
		info, err := os.Stat(fragment)
		if err != nil {
			t.Fatal(err)
		}
		if info.Mode().Perm() != 0o644 {
			t.Fatalf("fragment mode = %#o, want 0644 (exportfs must read it)", info.Mode().Perm())
		}
	})
	t.Run("a symlinked fragment is refused", func(t *testing.T) {
		dir := t.TempDir()
		target := filepath.Join(dir, "elsewhere")
		if err := os.WriteFile(target, []byte("x"), 0o600); err != nil {
			t.Fatal(err)
		}
		linkParent := t.TempDir()
		link := filepath.Join(linkParent, "naslo.exports")
		if err := os.Symlink(target, link); err != nil {
			t.Fatal(err)
		}
		r := NewRegistry()
		if _, err := r.RegisterNFSExportsFamily(NFSExportsTools{FragmentPath: link, Authority: fixture.authority()}); err != nil {
			t.Fatal(err)
		}
		e, _ := r.lookup(ActionNFSExportsWrite)
		eff, err := e.prepare(mustJSON(t, NFSExportsPayload{
			Content:         []byte(nfsFragmentSample(exportPath)),
			AuthorityTokens: []string{fixture.token(t, nil)},
		}))
		if err != nil {
			t.Fatalf("prepare: %v", err)
		}
		// 符号链接判定在 fd 锚定的写实现里（O_NOFOLLOW + AT_SYMLINK_NOFOLLOW
		// 的 target 核验）：运行效应腿才触达。
		if _, err := eff.direct(context.Background()); !errs.Is(err, CodeHelperGateRefused) {
			t.Fatalf("symlinked fragment = %v, want a gate refusal", err)
		}
	})
}

func TestNFSExportfsReloadIsAPinnedEffect(t *testing.T) {
	registry, _, _, _ := newNFSExportsRegistry(t)
	entry, ok := registry.lookup(ActionNFSExportfsReload)
	if !ok {
		t.Fatal("nfs.exportfs.reload is not registered")
	}
	eff, err := entry.prepare(mustJSON(t, NFSExportsPayload{}))
	if err != nil {
		t.Fatalf("prepare reload: %v", err)
	}
	if eff.spawn == nil || eff.spawn.Deliver == nil || !eff.spawn.Deliver.UncertainOnSignal {
		t.Fatalf("reload effect = %+v, want a signed-death-uncertain deliver spawn", eff)
	}
	if !reflect.DeepEqual(eff.spawn.Args, NFSExportfsReloadArgs()) || eff.spawn.Tool != testExecutable(t) {
		t.Fatalf("reload plan = %q %q, want the pinned argv and tool", eff.spawn.Tool, eff.spawn.Args)
	}
	if !reflect.DeepEqual(NFSExportfsReloadArgs(), []string{"-ra"}) {
		t.Fatalf("reload argv = %v, want [-ra] (providers/nfs ExportfsReloadArgs parity)", NFSExportfsReloadArgs())
	}
	// payload 面零自由度：任何字段名都被严格解码拒绝（NFSExportsPayload
	// 非空字段时 strict 解码只在形状对上才进入 validate）。
	if _, err := entry.prepare(mustJSON(t, NFSExportsPayload{Content: []byte("x")})); !errs.Is(err, CodeHelperGateRefused) {
		t.Fatalf("reload with a payload field = %v, want a gate refusal (argv is pinned at registration)", err)
	}
}

// TestNFSExportsTimeoutIsPinned 钉 reload 的类预算（慢装载不无限挂）。
func TestNFSExportsTimeoutIsPinned(t *testing.T) {
	if nfsExportfsReloadTimeout <= 0 || nfsExportfsReloadTimeout > time.Minute {
		t.Fatalf("reload timeout = %s, want a positive budget at or below one minute", nfsExportfsReloadTimeout)
	}
}
