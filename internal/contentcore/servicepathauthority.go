package contentcore

// servicepathauthority.go — 签名路径授权围栏的 Core 侧签发面(naslo-hdexl;
// 用户 2026-11-19 修正裁决:NFS+SMB 实施,Core 私钥签/Helper 公钥验):
// GET /api/v1/service/sharing/path-authority?scope=nfs.export|smb.share
//
// 权威语义:被攻破 Manager 可令 root helper 导出/共享任意宿主目录——本面
// 把「哪些宿主目录可进协议面」的权威从 Manager 收回 Core。签发永远来自
// Core 库的当前有效资源事实(约束①):Active shared_folders × 有绑定行的
// 空间 × 当下可观察的根目录身份;Manager 不携带任何签发能力(私钥只存在
// 于 Core 数据目录,Manager 无读无写)。token 经服务令牌门内本端点交付
// Manager,由 Manager 随 helper payload 原样透传,helper 以部署钉定的公钥
// 验签(词形契约的 helper 侧在 internal/helper/sharingauth.go;跨包不互
// import 是仓内既有纪律,逐字同一性由 parity 钉测双向钉死)。
//
// 身份词:rootIdentity = "dir:<st_dev>:<st_ino>"——与登记期
// observeRootDir(assembly/roots.go)落 space_bindings.FsUUID 的身份词汇同
// 一(「本地目录的稳定后端身份」)。签发期当下复验:ledger 已持 dir: 身份
// 的绑定(fslocal 登记)身份漂移 = 该根不是当前有效资源事实,跳过(不给
// token;Manager 渲染它的路径会在 helper 侧 UNCOVERED typed 拒绝——诚实
// 缺席,不签旧世界)。托管空间(Provider 非 fslocal,ledger 身份是 fs UUID)
// 的目录身份以签发期观察为准(helper 验的就是这个观察)。
//
// token 词形(与 helper 侧逐字段同形,parity 钉测):v/scope/issuer/rootUid/
// folderUid/rootPath/rootIdentity/relPath/path/nonce/notBefore/expiresAt。
// 签名 = ed25519 over canonical JSON 原文字节;wire =
// "v1." + b64rawurl(payload) + "." + b64rawurl(sig)(recovery 升级包的
// manifest.sig 同款:签精确字节,不经重序列化)。有效窗 -60s 斜量/+5min;
// nonce 128-bit 随机,helper seen 集防短窗重放(约束③)。
//
// 密钥面:首装铸造 ed25519 密钥对——私钥 <DataDir>/sharing-authority.key
// (0600,O_EXCL 拒绝覆盖),公钥 sharing-authority.pub(0600/0644 皆可:
// 防篡改的根据是文件钉在 Core 的 0700 StateDirectory 内,被攻破 Manager
// 对它零遍历零写;helper 侧要求「无组/他者写位」,umask 0077 产出的 0600
// 满足)。公钥每次启动从私钥重导出落盘——两侧永不失配。
//
// Core-only 部署零影响:本端点只在 cfg.Manager 在场时装配(serviceface 同
// 族);单进程罐头面/无 Manager 部署不构造本面,零行为变化。

import (
	"context"
	"crypto/ed25519"
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"syscall"
	"time"

	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

// 授权范围词表(wire-stable;与 helper 的 SharingScope* 逐字同一,parity
// 钉测对照)与签发者/版本/窗/斜量常量。
const (
	sharingAuthorityScopeNFS = "nfs.export"
	sharingAuthorityScopeSMB = "smb.share"

	sharingAuthorityIssuer     = "naslo-contentd"
	sharingAuthorityVersion    = 1
	sharingAuthorityWirePrefix = "v1."

	sharingAuthorityValidity = 5 * time.Minute
	sharingAuthoritySkew     = 60 * time.Second
)

// 密钥文件名(与 helper.DefaultSharingAuthorityPubKey 的文件名段同词;
// 目录段 = Core 数据目录,cmd/contentd 的 -data-dir 缺省)。
const (
	sharingAuthorityPrivKeyName = "sharing-authority.key"
	sharingAuthorityPubKeyName  = "sharing-authority.pub"
)

// sharingAuthorityToken 是 token 的 JSON 词形(签发侧;helper 验签侧同形)。
type sharingAuthorityToken struct {
	V            int    `json:"v"`
	Scope        string `json:"scope"`
	Issuer       string `json:"issuer"`
	RootUID      string `json:"rootUid"`
	FolderUID    string `json:"folderUid"`
	RootPath     string `json:"rootPath"`
	RootIdentity string `json:"rootIdentity"`
	RelPath      string `json:"relPath"`
	Path         string `json:"path"`
	Nonce        string `json:"nonce"`
	NotBefore    string `json:"notBefore"`
	ExpiresAt    string `json:"expiresAt"`
}

// pathAuthorityFace 是签发面:私钥 + 时钟缝 + 台账读面。pubDir 是密钥所在
// 的数据目录(部署面词,测试经它定位信任锚文件)。
type pathAuthorityFace struct {
	db     *sqlite.DB
	priv   ed25519.PrivateKey
	now    func() time.Time
	pubDir string
}

// handler 是签发面的 mux(精确 method+path 分派)。
func (f *pathAuthorityFace) handler() http.Handler {
	mux := http.NewServeMux()
	mux.HandleFunc("GET /api/v1/service/sharing/path-authority", f.handle)
	return mux
}

// newServicePathAuthorityFace 构造签发面:密钥就位(缺则铸,在则读)+ 门内
// mux。构造失败 = typed 上抛(装配失败,不留半个面——签发能力缺席时本面
// 必须缺席而不是上线一个恒拒绝门:那会把故障推迟到第一次渲染)。
func newServicePathAuthorityFace(db *sqlite.DB, dataDir string) (http.Handler, error) {
	priv, err := ensureSharingAuthorityKey(dataDir)
	if err != nil {
		return nil, err
	}
	face := &pathAuthorityFace{db: db, priv: priv, now: time.Now, pubDir: dataDir}
	return face.handler(), nil
}

// handle 签发当前事实的 token 集。scope 是封闭词表;folder/根事实的解析
// 全在 Core(请求零文件夹清单——Manager 不能提名签发对象,权威面只认
// Core 自己的台账)。逐根当下观察身份,失格根跳过(其 folder 无 token,
// Manager 渲染它们会在 helper 侧 typed 拒绝);确定性序(folder UID)。
func (f *pathAuthorityFace) handle(w http.ResponseWriter, r *http.Request) {
	scope := r.URL.Query().Get("scope")
	switch scope {
	case sharingAuthorityScopeNFS, sharingAuthorityScopeSMB:
	default:
		writeManagerProxyError(w, errs.E(errs.CodeSchemaInvalid,
			"sharing path authority: scope must be one of the closed vocabulary (nfs.export, smb.share)",
			"field", "scope"))
		return
	}
	tokens, err := f.issue(r.Context(), scope)
	if err != nil {
		writeManagerProxyError(w, asTypedErr(err))
		return
	}
	writeLedgerJSON(w, http.StatusOK, map[string]any{
		"tokens":   tokens,
		"issuedAt": jsonx.FormatTime(f.now()),
	})
}

// issue 读当前事实并逐 folder 签发。任何台账读失败 typed 上抛——证据通
// 道失效不是「无可授权资源」(纪律 5)。
func (f *pathAuthorityFace) issue(ctx context.Context, scope string) ([]string, error) {
	folders, err := sharing.ListFolders(ctx, f.db)
	if err != nil {
		return nil, err
	}
	bindings, err := storage.ListBindings(ctx, f.db)
	if err != nil {
		return nil, err
	}
	bySpace := make(map[string]storage.Binding, len(bindings))
	for _, b := range bindings {
		bySpace[b.SpaceUID] = b
	}
	now := f.now()
	sort.Slice(folders, func(i, j int) bool { return folders[i].UID < folders[j].UID })
	out := make([]string, 0, len(folders))
	roots := make(map[string]rootObservation, len(bindings)) // SpaceUID → 每根一次观察
	for _, folder := range folders {
		root, ok := bySpace[folder.SpaceUID]
		if !ok || strings.TrimSpace(root.Path) == "" {
			continue // 无绑定行:不可寻址,不是已登记目录资源(Manager 渲染输入同缝)
		}
		observed := observeRootForAuthority(root, roots)
		if !observed.ok {
			continue // 根当下不可观察/身份漂移:不是当前有效资源事实,跳过
		}
		nonce := make([]byte, 16)
		if _, err := rand.Read(nonce); err != nil {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("sharing path authority: mint nonce: %v", err))
		}
		tok := sharingAuthorityToken{
			V:            sharingAuthorityVersion,
			Scope:        scope,
			Issuer:       sharingAuthorityIssuer,
			RootUID:      folder.SpaceUID,
			FolderUID:    folder.UID,
			RootPath:     observed.resolved,
			RootIdentity: observed.identity,
			RelPath:      folder.Path,
			Path:         filepath.Join(observed.resolved, folder.Path),
			Nonce:        hex.EncodeToString(nonce),
			NotBefore:    jsonx.FormatTime(now.Add(-sharingAuthoritySkew)),
			ExpiresAt:    jsonx.FormatTime(now.Add(sharingAuthorityValidity)),
		}
		wire, err := signPathAuthorityToken(f.priv, tok)
		if err != nil {
			return nil, err
		}
		out = append(out, wire)
	}
	return out, nil
}

// rootObservation 是一次根观察的缓存(每 SpaceUID 只观察一次;ok=false =
// 失格,该根的 folder 拿不到 token)。
type rootObservation struct {
	resolved string
	identity string
	ok       bool
}

// observeRootForAuthority 对一个绑定的根做当下观察(EvalSymlinks + 目录确
// 认 + 身份),并对 ledger 已持 dir: 身份的绑定(fslocal 登记)复验漂移。
// 失格记入 memo(同根不再重试——同一请求窗内观察结果一致是诚实语义)。
func observeRootForAuthority(binding storage.Binding, memo map[string]rootObservation) rootObservation {
	spaceUID := binding.SpaceUID
	if cached, hit := memo[spaceUID]; hit {
		return cached
	}
	fail := func() rootObservation {
		obs := rootObservation{}
		memo[spaceUID] = obs
		return obs
	}
	clean := filepath.Clean(strings.TrimSpace(binding.Path))
	res, err := filepath.EvalSymlinks(clean)
	if err != nil {
		return fail()
	}
	fi, err := os.Stat(res)
	if err != nil || !fi.IsDir() {
		return fail()
	}
	st, ok := fi.Sys().(*syscall.Stat_t)
	if !ok {
		return fail()
	}
	id := fmt.Sprintf("dir:%d:%d", st.Dev, st.Ino)
	// ledger 已持 dir: 身份的绑定(fslocal 登记):身份漂移 = 登记的目录已
	// 被替换/挪动,不是当前有效资源事实,跳过。托管空间(ledger 身份是
	// fs UUID)无 dir: 锚可比,签发期观察即身份(约束②的「实际根目录身份」)。
	if strings.HasPrefix(binding.FsUUID, "dir:") && binding.FsUUID != id {
		return fail()
	}
	obs := rootObservation{resolved: res, identity: id, ok: true}
	memo[spaceUID] = obs
	return obs
}

// signPathAuthorityToken 把一枚 token 编成 wire 词形:canonical JSON →
// ed25519 over 原文字节 → "v1." + b64rawurl + "." + b64rawurl。
func signPathAuthorityToken(priv ed25519.PrivateKey, tok sharingAuthorityToken) (string, error) {
	raw, err := jsonx.CanonicalJSON(tok)
	if err != nil {
		return "", errs.E(errs.CodeInternal,
			fmt.Sprintf("sharing path authority: encode token for folder %s: %v", tok.FolderUID, err))
	}
	sig := ed25519.Sign(priv, raw)
	return sharingAuthorityWirePrefix +
		base64.RawURLEncoding.EncodeToString(raw) + "." +
		base64.RawURLEncoding.EncodeToString(sig), nil
}

// ensureSharingAuthorityKey 读或铸造签发私钥(0600,O_EXCL 拒绝覆盖),
// 并把公钥从私钥重导出落盘(两侧永不失配)。
func ensureSharingAuthorityKey(dataDir string) (ed25519.PrivateKey, error) {
	if dataDir == "" {
		return nil, errs.E(errs.CodeInternal, "contentd: sharing path authority requires the data directory")
	}
	privPath := filepath.Join(dataDir, sharingAuthorityPrivKeyName)
	pubPath := filepath.Join(dataDir, sharingAuthorityPubKeyName)
	if raw, err := os.ReadFile(privPath); err == nil {
		key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
		if err != nil || len(key) != ed25519.PrivateKeySize {
			return nil, errs.E(errs.CodeInternal,
				"contentd: the sharing authority key file is not a hex ed25519 private key",
				"path", privPath)
		}
		pub, ok := ed25519.PrivateKey(key).Public().(ed25519.PublicKey)
		if !ok {
			return nil, errs.E(errs.CodeInternal,
				"contentd: the sharing authority key does not derive an ed25519 public key", "path", privPath)
		}
		if err := writeSharingAuthorityPubKey(pubPath, pub); err != nil {
			return nil, err
		}
		return ed25519.PrivateKey(key), nil
	} else if !os.IsNotExist(err) {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("contentd: the sharing authority key file is unreadable: %v", err), "path", privPath)
	}
	pub, priv, err := ed25519.GenerateKey(rand.Reader)
	if err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("contentd: mint the sharing authority key: %v", err))
	}
	f, err := os.OpenFile(privPath, os.O_WRONLY|os.O_CREATE|os.O_EXCL, 0o600)
	if err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("contentd: create the sharing authority key: %v", err), "path", privPath)
	}
	if _, err := f.Write([]byte(hex.EncodeToString(priv) + "\n")); err != nil {
		_ = f.Close()
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("contentd: write the sharing authority key: %v", err), "path", privPath)
	}
	if err := f.Close(); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("contentd: close the sharing authority key: %v", err), "path", privPath)
	}
	if err := writeSharingAuthorityPubKey(pubPath, pub); err != nil {
		return nil, err
	}
	return priv, nil
}

// writeSharingAuthorityPubKey 把公钥 hex 单行落盘(重导出;umask 0077 下
// 落成 0600 naslo 属主——helper 只要求无组/他者写位,防篡改由 Core 数据
// 目录的 0700 属主隔离承担)。
func writeSharingAuthorityPubKey(pubPath string, pub ed25519.PublicKey) error {
	if err := os.WriteFile(pubPath, []byte(hex.EncodeToString(pub)+"\n"), 0o600); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("contentd: write the sharing authority public key: %v", err), "path", pubPath)
	}
	return nil
}

// newServicePathAuthorityOverlay 把签发端点叠在既有服务协调面前(同族包装
// 器形状,最长前缀胜出):本面只拦截精确的 path-authority 词,其余
// /api/v1/service/* 原样委托既有面,行为零变化。method+path 精确分派:
// GET 是签发者的方法(Manager 侧消费者 coreclient_sharing.go 走 GET);
// 同族面「未注册方法一律 405」在本覆盖层必须显式登记拒绝臂——"/" 委托臂
// 存在时,serve mux 的自动 405(路径在别的 Method 下有注册)不会触发,
// 单加 "GET /…" 限定会让其余方法漏进委托臂(naslo-h3cee②;钉测
// TestPathAuthorityOverlayDispatchesIssuerMethod 用 418 inner 捕捉过这个
// 漏斗)。
func newServicePathAuthorityOverlay(face http.Handler, inner http.Handler) http.Handler {
	mux := http.NewServeMux()
	mux.Handle("GET /api/v1/service/sharing/path-authority", face)
	mux.HandleFunc("/api/v1/service/sharing/path-authority", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Allow", http.MethodGet)
		http.Error(w, http.StatusText(http.StatusMethodNotAllowed), http.StatusMethodNotAllowed)
	})
	mux.Handle("/", inner)
	return mux
}
