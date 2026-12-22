package helper

// sharingauth_test.go — 签名路径授权围栏的钉测(naslo-hdexl)。五条拒绝腿
// (缺 token/坏签/过期/重放/根外路径)逐腿钉死,外加信任锚失格、根身份漂
// 移、符号链接走链、范围串用与绿腿。夹具是真实域函数:真 ed25519 密钥对
// + 真公钥文件 + 真临时目录树 + 真 no-follow 走链——签发用本包验证侧同
// 结构(signingauth 的 token 词形/wire 编码单点),Core 签发侧的逐字同一
// 性由 contentcore 侧 parity 钉测对照(servicepathauthority_test.go)。
//
// 修前红证据:围栏落地前 /etc 导出行与 /etc share path 均通过内容门
// (PASS = 漏洞在场,输出归档 /tmp/naslo-hdexl-red-prefence.log;钉测文件
// 已按红绿同进纪律由本文件替代)。

import (
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"errors"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// authorityFixture 是一台真实签发器:真 ed25519 密钥对 + 钉定公钥信任锚
// 文件 + 可拨时钟 + 授权根的真实临时树(root + folder)。
type authorityFixture struct {
	dir     string
	pubPath string
	priv    ed25519.PrivateKey
	now     time.Time

	rootPath   string // 授权根(真实存在)
	folderPath string // 授权 folder(真实存在,=rootPath/media)
	rootID     string // dir:<dev>:<ino> 的真实观察词
}

func newAuthorityFixture(t *testing.T) *authorityFixture {
	t.Helper()
	dir := t.TempDir()
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		t.Fatal(err)
	}
	pubPath := filepath.Join(dir, "authority.pub")
	if err := os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)+"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	root := filepath.Join(dir, "srv")
	folder := filepath.Join(root, "media")
	if err := os.MkdirAll(folder, 0o755); err != nil {
		t.Fatal(err)
	}
	f := &authorityFixture{
		dir:        dir,
		pubPath:    pubPath,
		priv:       priv,
		now:        time.Date(2026, 11, 20, 12, 0, 0, 0, time.UTC),
		rootPath:   root,
		folderPath: folder,
	}
	f.rootID = f.identity(t, root)
	return f
}

// identity 用与登记期 observeRootDir 同词汇观察一个目录的 dir:<dev>:<ino>。
func (f *authorityFixture) identity(t *testing.T, path string) string {
	t.Helper()
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		t.Fatal("stat carries no identity")
	}
	return fmt.Sprintf("dir:%d:%d", st.Dev, st.Ino)
}

// authority 构造钉定本夹具公钥、时钟可拨的验签面(闭包读 f.now——拨钟对
// 已构造的面生效)。
func (f *authorityFixture) authority() *SharingAuthority {
	a := NewSharingAuthority(f.pubPath)
	a.Now = func() time.Time { return f.now }
	return a
}

// token 按夹具的真实树铸一枚默认合法的 wire token;mut 在签名前改写词形
// (驱动坏签/过期/漂移等腿)。
func (f *authorityFixture) token(t *testing.T, mut func(*sharingAuthorityToken)) string {
	t.Helper()
	tok := sharingAuthorityToken{
		V:            sharingAuthorityVersion,
		Scope:        SharingScopeNFSExport,
		Issuer:       sharingAuthorityIssuer,
		RootUID:      "spc-test0000000000000001",
		FolderUID:    "shf-test0000000000000001",
		RootPath:     f.rootPath,
		RootIdentity: f.rootID,
		RelPath:      "media",
		Path:         filepath.Join(f.rootPath, "media"),
		Nonce:        f.nonce(t),
		NotBefore:    jsonx.FormatTime(f.now.Add(-sharingTestSkew)),
		ExpiresAt:    jsonx.FormatTime(f.now.Add(sharingTestValidity)),
	}
	if mut != nil {
		mut(&tok)
	}
	raw, err := jsonx.CanonicalJSON(tok)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(f.priv, raw)
	return sharingAuthorityWirePrefix +
		base64.RawURLEncoding.EncodeToString(raw) + "." +
		base64.RawURLEncoding.EncodeToString(sig)
}

// reSign 用夹具私钥对改写后的词形重签(坏签腿之外的正向变体都要重签)。
func (f *authorityFixture) reSign(t *testing.T, tok sharingAuthorityToken) string {
	t.Helper()
	raw, err := jsonx.CanonicalJSON(tok)
	if err != nil {
		t.Fatal(err)
	}
	sig := ed25519.Sign(f.priv, raw)
	return sharingAuthorityWirePrefix +
		base64.RawURLEncoding.EncodeToString(raw) + "." +
		base64.RawURLEncoding.EncodeToString(sig)
}

func (f *authorityFixture) nonce(t *testing.T) string {
	t.Helper()
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		t.Fatal(err)
	}
	return hex.EncodeToString(b[:])
}

// 测试窗(与生产词无耦合;生产词在 contentcore 签发侧钉)。
const (
	sharingTestSkew     = 60 * time.Second
	sharingTestValidity = 5 * time.Minute
)

func gateReason(t *testing.T, err error) string {
	t.Helper()
	var typed *errs.Error
	if !errors.As(err, &typed) {
		t.Fatalf("error %v is not a typed refusal", err)
	}
	return typed.Details["reason"]
}

// TestSharingAuthorityGateLegs 逐腿钉五条硬约束的 helper 侧落点。
func TestSharingAuthorityGateLegs(t *testing.T) {
	f := newAuthorityFixture(t)
	goodToken := f.token(t, nil)

	expect := func(t *testing.T, wantReason string, err error) {
		t.Helper()
		if !errs.Is(err, CodeHelperGateRefused) {
			t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
		}
		if got := gateReason(t, err); got != wantReason {
			t.Fatalf("reason = %q, want %q", got, wantReason)
		}
	}

	t.Run("the green leg accepts a covered real path", func(t *testing.T) {
		a := f.authority()
		if err := a.Verify(SharingScopeNFSExport, []string{goodToken}, []string{f.folderPath}); err != nil {
			t.Fatalf("covered path = %v, want acceptance", err)
		}
	})
	t.Run("a nil authority refuses everything (no trust anchor configured)", func(t *testing.T) {
		var a *SharingAuthority
		expect(t, ReasonSharingAuthorityUnavailable,
			a.Verify(SharingScopeNFSExport, []string{goodToken}, []string{f.folderPath}))
	})
	t.Run("a missing trust anchor file refuses (fail closed)", func(t *testing.T) {
		a := NewSharingAuthority(filepath.Join(f.dir, "absent.pub"))
		a.Now = func() time.Time { return f.now }
		expect(t, ReasonSharingAuthorityUnavailable,
			a.Verify(SharingScopeNFSExport, []string{goodToken}, []string{f.folderPath}))
	})
	t.Run("a symlinked or group-writable trust anchor refuses", func(t *testing.T) {
		link := filepath.Join(f.dir, "link.pub")
		if err := os.Symlink(f.pubPath, link); err != nil {
			t.Fatal(err)
		}
		writable := filepath.Join(f.dir, "writable.pub")
		if err := os.WriteFile(writable, nil, 0o664); err != nil {
			t.Fatal(err)
		}
		for _, p := range []string{link, writable} {
			a := NewSharingAuthority(p)
			a.Now = func() time.Time { return f.now }
			expect(t, ReasonSharingAuthorityUnavailable,
				a.Verify(SharingScopeNFSExport, []string{goodToken}, []string{f.folderPath}))
		}
	})

	// ── 坏签 ─────────────────────────────────────────────────────────
	t.Run("a tampered payload is refused", func(t *testing.T) {
		parts := strings.Split(strings.TrimPrefix(goodToken, sharingAuthorityWirePrefix), ".")
		raw, err := base64.RawURLEncoding.DecodeString(parts[0])
		if err != nil {
			t.Fatal(err)
		}
		raw[len(raw)-1] ^= 0x01
		tampered := sharingAuthorityWirePrefix +
			base64.RawURLEncoding.EncodeToString(raw) + "." + parts[1]
		a := f.authority()
		expect(t, ReasonSharingAuthorityInvalid,
			a.Verify(SharingScopeNFSExport, []string{tampered}, []string{f.folderPath}))
	})
	t.Run("a signature from another key is refused", func(t *testing.T) {
		other := newAuthorityFixture(t)
		expect(t, ReasonSharingAuthorityInvalid,
			f.authority().Verify(SharingScopeNFSExport, []string{other.token(t, nil)}, []string{f.folderPath}))
	})
	t.Run("a malformed wire word is refused", func(t *testing.T) {
		a := f.authority()
		for _, bad := range []string{"", "v1.notbase64.sig", "v9." + strings.TrimPrefix(goodToken, sharingAuthorityWirePrefix), sharingAuthorityWirePrefix + "extra." + goodToken} {
			expect(t, ReasonSharingAuthorityInvalid,
				a.Verify(SharingScopeNFSExport, []string{bad}, []string{f.folderPath}))
		}
	})
	t.Run("a foreign scope or issuer or version is refused", func(t *testing.T) {
		a := f.authority()
		expect(t, ReasonSharingAuthorityInvalid,
			a.Verify(SharingScopeSMBShare, []string{goodToken}, []string{f.folderPath}))
		expect(t, ReasonSharingAuthorityInvalid,
			a.Verify(SharingScopeNFSExport, []string{
				f.token(t, func(tok *sharingAuthorityToken) { tok.Issuer = "nas-manager" })}, []string{f.folderPath}))
		expect(t, ReasonSharingAuthorityInvalid,
			a.Verify(SharingScopeNFSExport, []string{
				f.token(t, func(tok *sharingAuthorityToken) { tok.V = 2 })}, []string{f.folderPath}))
	})

	// ── 有效窗 ───────────────────────────────────────────────────────
	t.Run("an expired token window is refused", func(t *testing.T) {
		a := f.authority()
		expired := f.token(t, func(tok *sharingAuthorityToken) {
			tok.Nonce = f.nonce(t)
			tok.NotBefore = jsonx.FormatTime(f.now.Add(-2 * time.Hour))
			tok.ExpiresAt = jsonx.FormatTime(f.now.Add(-time.Hour))
		})
		expect(t, ReasonSharingAuthorityInvalid,
			a.Verify(SharingScopeNFSExport, []string{expired}, []string{f.folderPath}))
	})
	t.Run("a not-yet-valid token is refused", func(t *testing.T) {
		a := f.authority()
		future := f.token(t, func(tok *sharingAuthorityToken) {
			tok.Nonce = f.nonce(t)
			tok.NotBefore = jsonx.FormatTime(f.now.Add(time.Hour))
			tok.ExpiresAt = jsonx.FormatTime(f.now.Add(2 * time.Hour))
		})
		expect(t, ReasonSharingAuthorityInvalid,
			a.Verify(SharingScopeNFSExport, []string{future}, []string{f.folderPath}))
	})

	// ── 重放 ─────────────────────────────────────────────────────────
	t.Run("re-presenting a token is a replay refusal", func(t *testing.T) {
		a := f.authority()
		if err := a.Verify(SharingScopeNFSExport, []string{goodToken}, []string{f.folderPath}); err != nil {
			t.Fatalf("first presentation = %v, want acceptance", err)
		}
		expect(t, ReasonSharingAuthorityReplay,
			a.Verify(SharingScopeNFSExport, []string{goodToken}, []string{f.folderPath}))
	})

	// ── 根外路径与真实包含 ───────────────────────────────────────────
	t.Run("a path outside any signed root is refused (the main fence leg)", func(t *testing.T) {
		a := f.authority()
		// 每腿新鲜 token(重放拒绝是独立腿;本腿只钉覆盖判定)。
		expect(t, ReasonSharingAuthorityUncovered,
			a.Verify(SharingScopeNFSExport, []string{f.token(t, nil)}, []string{"/etc"}))
		expect(t, ReasonSharingAuthorityUncovered,
			a.Verify(SharingScopeNFSExport, []string{f.token(t, nil)}, []string{f.rootPath}))
		expect(t, ReasonSharingAuthorityUncovered,
			a.Verify(SharingScopeNFSExport, []string{f.token(t, nil)}, []string{filepath.Join(f.rootPath, "media", "deeper")}))
	})
	t.Run("a missing token for a present path is refused", func(t *testing.T) {
		a := f.authority()
		expect(t, ReasonSharingAuthorityUncovered,
			a.Verify(SharingScopeNFSExport, nil, []string{f.folderPath}))
	})
	t.Run("a symlinked content path is refused (no prefix games survive)", func(t *testing.T) {
		link := filepath.Join(f.rootPath, "alias")
		if err := os.Symlink(f.folderPath, link); err != nil {
			t.Fatal(err)
		}
		a := f.authority()
		expect(t, ReasonSharingAuthorityUncovered,
			a.Verify(SharingScopeNFSExport, []string{f.token(t, nil)}, []string{link}))
	})
	t.Run("a symlinked relPath component is a root drift refusal", func(t *testing.T) {
		// folder 本身是符号链接:签发时的世界(root/media)在验证时被换成
		// 指出根的链接——token 的权威材料先立,走链撞链接即 ROOT_DRIFT,
		// 内容路径怎么写都不再有被授权的机会。
		evil := filepath.Join(f.dir, "evil")
		if err := os.MkdirAll(evil, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(f.folderPath, filepath.Join(f.dir, "media.moved")); err != nil {
			t.Fatal(err)
		}
		if err := os.Symlink(evil, f.folderPath); err != nil {
			t.Fatal(err)
		}
		a := f.authority()
		expect(t, ReasonSharingAuthorityRootDrift,
			a.Verify(SharingScopeNFSExport, []string{goodToken}, []string{f.folderPath}))
	})
	t.Run("a replaced root directory is a root drift refusal", func(t *testing.T) {
		fresh := newAuthorityFixture(t)
		replacement := filepath.Join(fresh.dir, "replacement")
		if err := os.MkdirAll(replacement, 0o755); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(fresh.rootPath, filepath.Join(fresh.dir, "srv.moved")); err != nil {
			t.Fatal(err)
		}
		if err := os.Rename(replacement, fresh.rootPath); err != nil {
			t.Fatal(err)
		}
		// 签发时的身份(旧世界)签名仍真,但根已被换靶:材料先立即拒绝。
		old := fresh.token(t, nil)
		a := fresh.authority()
		expect(t, ReasonSharingAuthorityRootDrift,
			a.Verify(SharingScopeNFSExport, []string{old}, []string{fresh.folderPath}))
	})
	t.Run("a signed identity that lies is refused without walking", func(t *testing.T) {
		lying := f.token(t, func(tok *sharingAuthorityToken) {
			tok.RootIdentity = "dir:999999:999999"
		})
		expect(t, ReasonSharingAuthorityRootDrift,
			f.authority().Verify(SharingScopeNFSExport, []string{lying}, []string{f.folderPath}))
	})
	t.Run("incoherent token fields are refused", func(t *testing.T) {
		incoherent := f.token(t, func(tok *sharingAuthorityToken) {
			tok.Path = filepath.Join(f.rootPath, "elsewhere")
		})
		expect(t, ReasonSharingAuthorityInvalid,
			f.authority().Verify(SharingScopeNFSExport, []string{incoherent}, []string{f.folderPath}))
	})
}

// TestSharingAuthorityExtractors 钉内容路径提取(NFS 导出行/SMB share path)。
func TestSharingAuthorityExtractors(t *testing.T) {
	f := newAuthorityFixture(t)
	frag := nfsFragmentSample(f.folderPath)
	paths := nfsExportEntryPaths([]byte(frag))
	if len(paths) != 1 || paths[0] != f.folderPath {
		t.Fatalf("nfs paths = %v, want [%s]", paths, f.folderPath)
	}
	conf := "[global]\n  server role = standalone server\n" +
		"[media]\n  path = " + f.folderPath + "\n  read only = yes\n" +
		"[Media]\n  PATH = " + filepath.Join(f.rootPath, "second") + "\n"
	smb := smbShareEntryPaths([]byte(conf))
	if len(smb) != 2 || smb[0] != f.folderPath || smb[1] != filepath.Join(f.rootPath, "second") {
		t.Fatalf("smb paths = %v, want the two share paths", smb)
	}
	if got := smbShareEntryPaths([]byte("[global]\n  path = /not/a/share\n")); len(got) != 0 {
		t.Fatalf("global-section path = %v, want none", got)
	}
}

// TestSharingAuthorityFenceViaRegistry 两族的全链围栏钉(真实 registry 动
// 作 prepare 层,内容门之后授权门):绿腿 = 真实目录的 token 覆盖真实路径;
// 根外路径/缺 token/范围串用在授权门零效应 typed 拒绝。
func TestSharingAuthorityFenceViaRegistry(t *testing.T) {
	t.Run("nfs.exports.write accepts only token-covered real paths", func(t *testing.T) {
		registry, _, _, fixture := newNFSExportsRegistry(t)
		entry, ok := registry.lookup(ActionNFSExportsWrite)
		if !ok {
			t.Fatal("nfs.exports.write is not registered")
		}
		content := []byte(nfsFragmentSample(fixture.folderPath))
		if _, err := entry.prepare(mustJSON(t, NFSExportsPayload{
			Content:         content,
			AuthorityTokens: []string{fixture.token(t, nil)},
		})); err != nil {
			t.Fatalf("covered write = %v, want acceptance", err)
		}
		outside := []byte(nfsFragmentSample("/etc"))
		expect := func(t *testing.T, payload NFSExportsPayload, want string) {
			t.Helper()
			_, err := entry.prepare(mustJSON(t, payload))
			if !errs.Is(err, CodeHelperGateRefused) {
				t.Fatalf("err = %v, want %s", err, CodeHelperGateRefused)
			}
			if got := gateReason(t, err); got != want {
				t.Fatalf("reason = %q, want %q", got, want)
			}
		}
		expect(t, NFSExportsPayload{Content: outside, AuthorityTokens: []string{fixture.token(t, nil)}},
			ReasonSharingAuthorityUncovered)
		expect(t, NFSExportsPayload{Content: content}, ReasonSharingAuthorityUncovered)
	})
	t.Run("smb.config.write accepts only token-covered share paths", func(t *testing.T) {
		fixture := newAuthorityFixture(t)
		root := smbInstanceTestTree(t)
		dir := t.TempDir()
		fake := func(name string) string {
			p := filepath.Join(dir, name)
			if err := os.WriteFile(p, []byte("#!/bin/sh\nexit 0\n"), 0o755); err != nil {
				t.Fatal(err)
			}
			return p
		}
		r := NewRegistry()
		if _, err := r.RegisterSMBInstanceFamily(root, SMBInstanceTools{
			SmbcontrolTool: fake("smbcontrol"), SmbstatusTool: fake("smbstatus"),
			Authority: fixture.authority(),
		}); err != nil {
			t.Fatal(err)
		}
		entry, ok := r.lookup(ActionSMBConfigWrite)
		if !ok {
			t.Fatal("smb.config.write is not registered")
		}
		conf := func(path string) []byte {
			return []byte("[global]\n  server role = standalone server\n  lock directory = " +
				filepath.Join(root, "state", "lock") + "\n[media]\n  path = " + path + "\n  read only = yes\n")
		}
		smbToken := func(t *testing.T) string {
			return fixture.token(t, func(tok *sharingAuthorityToken) { tok.Scope = SharingScopeSMBShare })
		}
		good := SMBConfigPayload{Content: conf(fixture.folderPath), AuthorityTokens: []string{smbToken(t)}}
		if _, err := entry.prepare(mustJSON(t, good)); err != nil {
			t.Fatalf("covered write = %v, want acceptance", err)
		}
		// 根外路径(携带有效 smb.share token,但 /etc 不被任何签发覆盖)。
		// 每腿新鲜 token:重放拒绝是独立腿(nonce 已被上一腿消费)。
		bad := SMBConfigPayload{Content: conf("/etc"), AuthorityTokens: []string{smbToken(t)}}
		if _, err := entry.prepare(mustJSON(t, bad)); !errs.Is(err, CodeHelperGateRefused) || gateReason(t, err) != ReasonSharingAuthorityUncovered {
			t.Fatalf("/etc share path = %v, want %s", err, ReasonSharingAuthorityUncovered)
		}
		// nfs.export 的 token 串用进 smb.config.write = 范围拒绝。
		cross := SMBConfigPayload{Content: conf(fixture.folderPath), AuthorityTokens: []string{fixture.token(t, nil)}}
		if _, err := entry.prepare(mustJSON(t, cross)); !errs.Is(err, CodeHelperGateRefused) || gateReason(t, err) != ReasonSharingAuthorityInvalid {
			t.Fatalf("cross-scope token = %v, want %s", err, ReasonSharingAuthorityInvalid)
		}
	})
}

// TestNFSReloadRefusesAuthorityTokens:装载动作不消费授权材料(协议形状)。
func TestNFSReloadRefusesAuthorityTokens(t *testing.T) {
	registry, _, _, _ := newNFSExportsRegistry(t)
	entry, ok := registry.lookup(ActionNFSExportfsReload)
	if !ok {
		t.Fatal("nfs.exportfs.reload is not registered")
	}
	if _, err := entry.prepare(mustJSON(t, NFSExportsPayload{AuthorityTokens: []string{"v1.x.y"}})); !errs.Is(err, CodeHelperGateRefused) {
		t.Fatalf("reload with tokens = %v, want a typed refusal", err)
	}
}
