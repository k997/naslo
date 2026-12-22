package helper

// sharingauth.go — 签名路径授权围栏的 helper 侧验签面(naslo-hdexl;用户
// 2026-11-19 修正裁决:NFS+SMB 实施,Core 私钥签/Helper 公钥验)。
//
// 威胁模型与信任链:生产两进程形态下 Manager(nas-manager)是被威胁模型
// 假定为可攻破的非特权进程,而它经 helper 受控动作交付的 exports 片段与
// smb.conf 由 root 消费(exportfs/smbd)——没有权威约束时,被攻破的
// Manager 可令 root 导出/共享任意宿主目录(/etc 等)。本围栏把「哪些宿主
// 目录可进协议面」的权威从 Manager 收回 Core:
//
//	Core(contentd)持 ed25519 私钥(数据目录 0600,首装铸造)
//	  └─ 对「当前有效资源事实」(Active folder × 绑定根 × 真实根目录身份)
//	     签发短窗 token,经服务令牌协调通道(contentcore/servicepathauthority.go)
//	     交付 Manager
//	     └─ Manager 原样透传(helper payload 的 AuthorityTokens,无验签能
//	        力,也不需要——Manager 是被约束方)
//	       └─ helper 以部署钉定的公钥验签 + 验窗 + 验范围 + 验 nonce + 真实
//	          路径包含(no-follow 走链,禁字符串前缀),每条将落盘的内容路径
//	          必须被某有效 token 覆盖,否则零效应 typed 拒绝。
//
// 五条硬约束的落点:
//  ①签名来自 Core 当前有效资源事实——签发在 Core 侧(servicepathauthority.go
//    的当下观察);Manager 不得自签:私钥只存在于 Core 数据目录(0700 naslo
//    属主,Manager 无写通道),helper 只认部署钉定公钥下的签名。
//  ②绑 RootUID+FolderUID+实际根目录身份——token 词形六字段
//    (rootUid/folderUid/rootPath/rootIdentity/relPath/path),rootIdentity
//    用「dir:<st_dev>:<st_ino>」词(与登记期 observeRootDir 的 ledger 身份
//    锚同一词汇),helper 走链复验根身份。
//  ③有效期+操作范围+防重放——notBefore/expiresAt 短窗(Core 侧 -60s 斜
//    量/+5min 有效),scope 封闭词表(nfs.export/smb.share 防串用),随机
//    nonce + helper 侧 seen 集(同 token 二次到达即 REPLAY 拒绝)。
//  ④真实路径包含——no-follow 走链(mountprobe 同款机械):根身份比对 + 从
//    根逐组件走 relPath + 内容路径独立走链,三方同一 (dev,ino) 才算覆盖;
//    任何符号链接组件/缺席/走不动都 typed 拒绝,字符串前缀比较不参与判定。
//  ⑤协议独立授权不变——本围栏只钉「路径可进协议面」,NFS 的 client
//    pattern(rw|ro)与 SMB 的 valid users 授权行仍按既有面独立校验。
//
// Core-only 部署零影响:签发端点挂在服务令牌门内(contentcore 的 cfg.Manager
// 在场才装配),helper 的信任锚缺席 = 每次写动作 typed 拒绝(fail-closed,
// 不在注册期拒绝——Core 可能晚于 helper 铸钥;诚实缺席语义同「缺工具不
// 注册」,只是本面是运行期资源)。Manager 通道失败 typed 上抛,绝不按
// 「无 token 继续」降级(纪律 5)。
//
// 词形纪律:token JSON 字段与 wire 形是 Core(contentcore)与 helper 两侧
// 各持一份的部署契约——跨包不互 import 是仓内既有纪律(helper 是公共设施,
// 不依赖业务域;contentcore 不 import helper 是包既定事实),逐字同一性由
// sharingauth_parity_test.go 对照 contentcore 签发侧钉死(双向漂移单测层红)。

import (
	"crypto/ed25519"
	"encoding/base64"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"time"

	"naslo/internal/jsonx"
)

// 授权范围词表(wire-stable):一个 token 只对一种协议面的落盘动作有效,
// 跨协议串用(nfs.export token 喂 smb.config.write 等)一律 INVALID 拒绝。
// Manager 侧经 helper 的导出常量取词;contentcore 签发侧自持同字面
// (parity 钉测对照)。
const (
	SharingScopeNFSExport = "nfs.export"
	SharingScopeSMBShare  = "smb.share"
)

// 签发者/版本词(wire-stable;与 contentcore 签发侧逐字同一,parity 钉测)。
const (
	sharingAuthorityIssuer     = "naslo-contentd"
	sharingAuthorityVersion    = 1
	sharingAuthorityWirePrefix = "v1."
)

// DefaultSharingAuthorityPubKey 是信任锚公钥文件的部署缺省词:Core 数据
// 目录(contentd 的 StateDirectory=/var/lib/naslo-content,0700 naslo 属主)
// 内的 sharing-authority.pub。钉在 Core 数据目录内是信任锚的防篡改依据:
// 被攻破的 Manager( naslo-manager 属主)对 0700 naslo 目录零遍历零写,换
// 不了公钥;cmd/contentd 的 -data-dir 缺省与本词同源,漂移由静态钉测对照
// (deploy_smb_topology_test.go 的 DefaultSMBRoot 同款)。部署覆盖 contentd
// 数据目录时经 -sharing-auth-key 显式同值。
const DefaultSharingAuthorityPubKey = "/var/lib/naslo-content/sharing-authority.pub"

// 拒绝 reason token(Details["reason"],封闭词表,机器可分支)。
const (
	// ReasonSharingAuthorityUnavailable:信任锚缺席/失格(文件缺、符号链
	// 接、组/他者可写、非 hex、长度不对)——helper 没有可验签的公钥,
	// fail-closed 拒绝,绝不按「无围栏继续」。
	ReasonSharingAuthorityUnavailable = "SHARING_AUTHORITY_UNAVAILABLE"
	// ReasonSharingAuthorityInvalid:token 词形/签名/版本/签发者/范围/
	// 时间窗/字段自洽性任一不成立——不可信的授权材料零效应拒绝。
	ReasonSharingAuthorityInvalid = "SHARING_AUTHORITY_INVALID"
	// ReasonSharingAuthorityReplay:nonce 已见(同 token 短窗内二次到达)
	// ——重放是决策不是误用,拒绝。
	ReasonSharingAuthorityReplay = "SHARING_AUTHORITY_REPLAY"
	// ReasonSharingAuthorityRootDrift:token 签名的根目录身份走链不复立
	// (根缺席/换靶/符号链接/身份漂移)——签发时的世界已不在,授权材料
	// 不可信,拒绝。
	ReasonSharingAuthorityRootDrift = "SHARING_AUTHORITY_ROOT_DRIFT"
	// ReasonSharingAuthorityUncovered:某条将落盘的内容路径不被任何有效
	// token 覆盖(根外路径/换靶/缺席/未被授权)——零效应拒绝,这是围栏的
	// 主拒绝腿。
	ReasonSharingAuthorityUncovered = "SHARING_AUTHORITY_PATH_UNCOVERED"
)

// sharingAuthorityToken 是 token 的 JSON 词形(helper 验签侧;与
// contentcore/servicepathauthority.go 的签发结构逐字段同形,parity 钉测)。
// 编码 = sharingAuthorityWirePrefix + base64rawurl(canonical JSON) + "." +
// base64rawurl(ed25519 签名 over canonical JSON 原文字节)——签名对象是
// 精确字节,不经过任何重序列化(recovery 升级包 manifest.sig 同款)。
type sharingAuthorityToken struct {
	// V 是词形版本(恒 1;升级即新词形 + helper 侧显式收版)。
	V int `json:"v"`
	// Scope 是授权范围(封闭词表,nfs.export/smb.share)。
	Scope string `json:"scope"`
	// Issuer 是签发者词(恒 naslo-contentd;Manager 不是签发者)。
	Issuer string `json:"issuer"`
	// RootUID/FolderUID 是 Core 台账的资源身份(空间 spc-* / 共享 shf-*)。
	RootUID   string `json:"rootUid"`
	FolderUID string `json:"folderUid"`
	// RootPath 是根目录的解析后真实宿主路径(EvalSymlinks 结果,helper 可
	// no-follow 走链)。
	RootPath string `json:"rootPath"`
	// RootIdentity 是根目录身份(dir:<dev>:<ino>,与登记期 ledger 锚同词)。
	RootIdentity string `json:"rootIdentity"`
	// RelPath 是 folder 在空间视图根内的 canonical 相对路径。
	RelPath string `json:"relPath"`
	// Path 是被授权的宿主绝对路径(Join(RootPath, RelPath);与 RelPath 的
	// 自洽性是验签的一部分——三字段互证,不接受任何单字段独走)。
	Path string `json:"path"`
	// Nonce 是签发期随机(128-bit hex);helper 的 seen 集防短窗内重放。
	Nonce string `json:"nonce"`
	// NotBefore/ExpiresAt 是 RFC3339 UTC 时间窗(含两端)。
	NotBefore string `json:"notBefore"`
	ExpiresAt string `json:"expiresAt"`
}

// SharingAuthority 是本进程的验签面:部署钉定的公钥路径 + 时钟缝 +
// nonce seen 集。一次构造、两族(NFS/SMB)共用;nil 值 = 无信任锚,门
// fail-closed(Verify 对 nil 接收者拒绝)。
type SharingAuthority struct {
	// PubKeyPath 是信任锚公钥文件的绝对路径(部署给定;空 = 无锚)。
	PubKeyPath string
	// Now 是时钟缝(生产 time.Now;测试钉死时刻驱动过期/未生效腿)。
	Now func() time.Time
	// nonces 是 nonce seen 集(进程内存活;短窗 token 的重放窗与其一致)。
	nonces authorityNonces
}

// NewSharingAuthority 构造验签面。路径即部署的信任锚词;缺文件不在这里
// 拒绝(注册期拒绝会让 helper 启动次序绑架 Core 首装铸钥)——缺锚的拒绝
// 落在每次写动作的 gate 上(fail-closed,typed 可见)。
func NewSharingAuthority(pubKeyPath string) *SharingAuthority {
	return &SharingAuthority{
		PubKeyPath: pubKeyPath,
		Now:        time.Now,
	}
}

// authorityNonces 是 nonce seen 集:同 nonce 的 token 在其有效窗内二次到
// 达即重放。条目随窗过期剪枝(剪枝是内存纪律,不是重放放行——过期 nonce
// 的 token 本身已过窗,走 INVALID 腿)。
type authorityNonces struct {
	mu   sync.Mutex
	seen map[string]time.Time
}

// mark 原子地检查并登记一个 nonce:已见 = typed 重放;首见登记其窗终点。
func (n *authorityNonces) mark(nonce string, expiresAt time.Time, now time.Time) error {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.seen == nil {
		n.seen = make(map[string]time.Time)
	}
	for k, exp := range n.seen {
		if exp.Before(now) {
			delete(n.seen, k)
		}
	}
	if _, dup := n.seen[nonce]; dup {
		return fmt.Errorf("nonce %s was already presented within its validity window", nonce)
	}
	n.seen[nonce] = expiresAt
	return nil
}

// loadPublicKey 读部署钉定的信任锚:regular 文件、非符号链接、组/他者
// 零写位(0600/0644 词形都在 accepted 集——防篡改的根据是文件钉在 Core
// 的 0700 数据目录内,模式检查是纵深)、hex 单行、恰 ed25519 公钥长。
func (a *SharingAuthority) loadPublicKey() (ed25519.PublicKey, error) {
	if a.PubKeyPath == "" {
		return nil, fmt.Errorf("no trust anchor is configured for this deployment")
	}
	fi, err := os.Lstat(a.PubKeyPath)
	if err != nil {
		return nil, fmt.Errorf("trust anchor %q is not readable: %v", a.PubKeyPath, err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, fmt.Errorf("trust anchor %q is a symlink; refusing to follow it", a.PubKeyPath)
	}
	if !fi.Mode().IsRegular() {
		return nil, fmt.Errorf("trust anchor %q is not a regular file", a.PubKeyPath)
	}
	if fi.Mode().Perm()&0o022 != 0 {
		return nil, fmt.Errorf("trust anchor %q is group/world writable (%04o); the anchored shape is 0600 or 0644", a.PubKeyPath, fi.Mode().Perm())
	}
	raw, err := os.ReadFile(a.PubKeyPath)
	if err != nil {
		return nil, fmt.Errorf("trust anchor %q could not be read: %v", a.PubKeyPath, err)
	}
	if len(raw) > 4096 {
		return nil, fmt.Errorf("trust anchor %q is over the key file budget", a.PubKeyPath)
	}
	key, err := hex.DecodeString(strings.TrimSpace(string(raw)))
	if err != nil {
		return nil, fmt.Errorf("trust anchor %q is not hex", a.PubKeyPath)
	}
	if len(key) != ed25519.PublicKeySize {
		return nil, fmt.Errorf("trust anchor %q has %d bytes, want %d (ed25519 public key)", a.PubKeyPath, len(key), ed25519.PublicKeySize)
	}
	return ed25519.PublicKey(key), nil
}

// verifyTokenWire 验一枚 token 的 wire 词形:前缀/分段/解码 → 签名(ed25519
// over 解出的原文)→ 严格 JSON 解码 → 版本/签发者/范围/窗/字段自洽。
// 返回的 token 已通过全部词形与密码学检查(不含 nonce 与路径覆盖)。
func (a *SharingAuthority) verifyTokenWire(pub ed25519.PublicKey, scope, wire string) (sharingAuthorityToken, error) {
	if !strings.HasPrefix(wire, sharingAuthorityWirePrefix) {
		return sharingAuthorityToken{}, fmt.Errorf("token does not carry the %q wire prefix", sharingAuthorityWirePrefix)
	}
	parts := strings.Split(strings.TrimPrefix(wire, sharingAuthorityWirePrefix), ".")
	if len(parts) != 2 {
		return sharingAuthorityToken{}, fmt.Errorf("token is not `payload.signature` after the wire prefix")
	}
	raw, err := base64.RawURLEncoding.DecodeString(parts[0])
	if err != nil {
		return sharingAuthorityToken{}, fmt.Errorf("token payload is not base64url: %v", err)
	}
	sig, err := base64.RawURLEncoding.DecodeString(parts[1])
	if err != nil {
		return sharingAuthorityToken{}, fmt.Errorf("token signature is not base64url: %v", err)
	}
	if len(sig) != ed25519.SignatureSize {
		return sharingAuthorityToken{}, fmt.Errorf("signature is %d bytes, want %d", len(sig), ed25519.SignatureSize)
	}
	if !ed25519.Verify(pub, raw, sig) {
		return sharingAuthorityToken{}, fmt.Errorf("signature does not verify under the deployed trust anchor")
	}
	var tok sharingAuthorityToken
	if err := jsonx.DecodeStrict(raw, &tok); err != nil {
		return sharingAuthorityToken{}, fmt.Errorf("token payload carries fields outside the pinned wordform: %v", err)
	}
	switch {
	case tok.V != sharingAuthorityVersion:
		return sharingAuthorityToken{}, fmt.Errorf("token version %d, want %d", tok.V, sharingAuthorityVersion)
	case tok.Issuer != sharingAuthorityIssuer:
		return sharingAuthorityToken{}, fmt.Errorf("token issuer %q, want %q (the manager is not an issuer)", tok.Issuer, sharingAuthorityIssuer)
	case tok.Scope != scope:
		return sharingAuthorityToken{}, fmt.Errorf("token scope %q, want %q (scopes never cross protocols)", tok.Scope, scope)
	case tok.RootUID == "" || tok.FolderUID == "":
		return sharingAuthorityToken{}, fmt.Errorf("token carries an empty rootUid or folderUid")
	case !authorityPathShapeOK(tok.RootPath):
		return sharingAuthorityToken{}, fmt.Errorf("token rootPath %q is not a clean absolute host path", tok.RootPath)
	case !authorityRelPathShapeOK(tok.RelPath):
		return sharingAuthorityToken{}, fmt.Errorf("token relPath %q is not a clean relative path", tok.RelPath)
	case !authorityPathShapeOK(tok.Path):
		return sharingAuthorityToken{}, fmt.Errorf("token path %q is not a clean absolute host path", tok.Path)
	case tok.Path != filepath.Join(tok.RootPath, tok.RelPath):
		return sharingAuthorityToken{}, fmt.Errorf("token path %q disagrees with Join(rootPath, relPath) = %q; the three fields must cohere",
			tok.Path, filepath.Join(tok.RootPath, tok.RelPath))
	case !strings.HasPrefix(tok.RootIdentity, "dir:"):
		return sharingAuthorityToken{}, fmt.Errorf("token rootIdentity %q is not the dir:<dev>:<ino> identity word", tok.RootIdentity)
	case tok.Nonce == "" || len(tok.Nonce) > 64:
		return sharingAuthorityToken{}, fmt.Errorf("token nonce is absent or over budget")
	}
	notBefore, err := time.Parse(time.RFC3339, tok.NotBefore)
	if err != nil {
		return sharingAuthorityToken{}, fmt.Errorf("token notBefore %q is not RFC3339", tok.NotBefore)
	}
	expiresAt, err := time.Parse(time.RFC3339, tok.ExpiresAt)
	if err != nil {
		return sharingAuthorityToken{}, fmt.Errorf("token expiresAt %q is not RFC3339", tok.ExpiresAt)
	}
	if !expiresAt.After(notBefore) {
		return sharingAuthorityToken{}, fmt.Errorf("token window is empty or inverted (notBefore %s, expiresAt %s)", tok.NotBefore, tok.ExpiresAt)
	}
	now := a.Now()
	if now.Before(notBefore) {
		return sharingAuthorityToken{}, fmt.Errorf("token is not yet valid (notBefore %s)", tok.NotBefore)
	}
	if now.After(expiresAt) {
		return sharingAuthorityToken{}, fmt.Errorf("token expired at %s", tok.ExpiresAt)
	}
	return tok, nil
}

// authorize 验整份 token 集:任何一枚无效 = 整次调用拒绝(不容忍夹带的
// 废料——授权集是权威材料,不是尽力而为集合)。逐枚过 wire 验证后登记
// nonce(seen 集),返回已验证的授权材料。
func (a *SharingAuthority) authorize(scope string, tokens []string) ([]sharingAuthorityToken, error) {
	pub, err := a.loadPublicKey()
	if err != nil {
		return nil, gateRefuse(ReasonSharingAuthorityUnavailable,
			"the sharing path authority has no usable trust anchor: %v", err)
	}
	now := a.Now()
	out := make([]sharingAuthorityToken, 0, len(tokens))
	for i, wire := range tokens {
		tok, err := a.verifyTokenWire(pub, scope, wire)
		if err != nil {
			return nil, gateRefuse(ReasonSharingAuthorityInvalid, "authority token %d: %v", i+1, err)
		}
		expiresAt, _ := time.Parse(time.RFC3339, tok.ExpiresAt)
		if err := a.nonces.mark(tok.Nonce, expiresAt, now); err != nil {
			return nil, gateRefuse(ReasonSharingAuthorityReplay,
				"authority token %d (folder %s): %v; a presented token is never re-presentable, re-fetch authority from the core", i+1, tok.FolderUID, err)
		}
		out = append(out, tok)
	}
	return out, nil
}

// Verify 是围栏门(NFS/SMB 落盘动作共用;导出面同时是跨进程 parity 钉测
// 的消费点——contentcore 签发侧的 token 必须被本面接受,词形契约漂移任一
// 侧即红):token 集全部有效(验签/窗/范围/nonce)→ 每枚 token 的权威材
// 料先立(根身份走链比对 + relPath no-follow 走链,约束②④)→ 每条内容
// 路径被某枚已立权的真实目录覆盖(三方同一 (dev,ino),约束④)。nil 接收
// 者 = 部署未配置信任锚,fail-closed 拒绝(Core-only 部署不走本面;两进程
// 部署由 cmd/nas-helper 显式构造)。
//
// 顺序裁决:权威材料先于内容路径。token 的签名世界(根身份/relPath)是
// 授权的前提——它不复立(根被换靶/挪走/链接化)时整次调用 ROOT_DRIFT 拒
// 绝,哪怕内容路径也走不动:被换过的世界里没有任何东西可信。字符串前缀
// 比较不参与任何判定。
func (a *SharingAuthority) Verify(scope string, tokens []string, contentPaths []string) error {
	if a == nil {
		return gateRefuse(ReasonSharingAuthorityUnavailable,
			"the sharing path authority has no trust anchor configured for this deployment; the helper refuses every privileged protocol-face write (fail closed, naslo-hdexl)")
	}
	authorized, err := a.authorize(scope, tokens)
	if err != nil {
		return err
	}
	folders := make([]mountTargetIdentity, 0, len(authorized))
	for i := range authorized {
		tok := &authorized[i]
		rootID, folderID, err := walkUnderNoFollow(tok.RootPath, tok.RelPath)
		if err != nil {
			return gateRefuse(ReasonSharingAuthorityRootDrift,
				"authority token for folder %s: its signed root %q and relPath %q do not re-establish under the no-follow walk: %v (the signed world is gone; re-fetch authority)",
				tok.FolderUID, tok.RootPath, tok.RelPath, err)
		}
		if fmt.Sprintf("dir:%d:%d", rootID.Dev, rootID.Ino) != tok.RootIdentity {
			return gateRefuse(ReasonSharingAuthorityRootDrift,
				"authority token for folder %s: its root %q walks to dir:%d:%d, not the signed identity %s; the registered directory was replaced or moved",
				tok.FolderUID, tok.RootPath, rootID.Dev, rootID.Ino, tok.RootIdentity)
		}
		folders = append(folders, *folderID)
	}
	for _, p := range contentPaths {
		if !authorityPathShapeOK(p) {
			return gateRefuse(ReasonSharingAuthorityUncovered,
				"content path %q is not a clean absolute host path; nothing is written", p)
		}
		contentID, err := walkMountTargetIdentity(p)
		if err != nil {
			return gateRefuse(ReasonSharingAuthorityUncovered,
				"content path %q does not resolve to a real directory under the no-follow walk: %v (a path the helper cannot establish is a path it must not authorize)", p, err)
		}
		covered := false
		for _, folderID := range folders {
			if contentID.Dev == folderID.Dev && contentID.Ino == folderID.Ino {
				covered = true
				break
			}
		}
		if !covered {
			return gateRefuse(ReasonSharingAuthorityUncovered,
				"content path %q (real identity dev=%d ino=%d) is not covered by any valid authority token: only directories the core currently signs may enter the privileged protocol face",
				p, contentID.Dev, contentID.Ino)
		}
	}
	return nil
}

// authorityPathShapeOK 钉绝对路径的词形(围栏自己的形状兜底,与动作内容
// 门独立):绝对、Clean 后等于自身、非文件系统根、无 ".."。
func authorityPathShapeOK(p string) bool {
	switch {
	case p == "", !strings.HasPrefix(p, "/"), len(p) > 4096,
		strings.Contains(p, ".."), p == "/":
		return false
	}
	return filepath.Clean(p) == p
}

// authorityRelPathShapeOK 钉相对路径的词形:非空、无 ".."、无绝对词形、
// 组件无空/"."(与 sharing 域 NormalizePath 的产出同形)。
func authorityRelPathShapeOK(p string) bool {
	switch {
	case p == "", strings.HasPrefix(p, "/"), len(p) > 4096:
		return false
	}
	if filepath.Clean(p) != p || strings.Contains(p, "..") {
		return false
	}
	for _, seg := range strings.Split(p, "/") {
		if seg == "" || seg == "." || seg == ".." {
			return false
		}
	}
	return true
}

// nfsExportEntryPaths 提取 exports 内容的导出行路径(调用前内容白名单门
// 已验形,这里只取字段;注释行/空行跳过)。
func nfsExportEntryPaths(content []byte) []string {
	var out []string
	for _, line := range strings.Split(strings.TrimSuffix(string(content), "\n"), "\n") {
		if line == "" || strings.HasPrefix(line, "#") {
			continue
		}
		if fields := strings.Fields(line); len(fields) >= 2 {
			out = append(out, fields[0])
		}
	}
	return out
}

// smbShareEntryPaths 提取 smb.conf 的 share 段 path= 值(调用前内容白名
// 单门已验形)。[global] 段不携带 path 键(键表门保证),本函数只认
// 非 global 段的 path=。
func smbShareEntryPaths(content []byte) []string {
	var out []string
	inGlobal := true
	for _, line := range strings.Split(string(content), "\n") {
		trimmed := strings.TrimLeft(line, " \t")
		trimmed = strings.TrimRight(trimmed, " \t\r")
		if trimmed == "" || strings.HasPrefix(trimmed, "#") || strings.HasPrefix(trimmed, ";") {
			continue
		}
		if strings.HasPrefix(trimmed, "[") && strings.HasSuffix(trimmed, "]") {
			name := strings.TrimSpace(trimmed[1 : len(trimmed)-1])
			inGlobal = strings.EqualFold(name, "global")
			continue
		}
		if key, value, ok := strings.Cut(trimmed, "="); ok && !inGlobal &&
			strings.EqualFold(strings.TrimSpace(key), "path") {
			out = append(out, strings.TrimSpace(value))
		}
	}
	return out
}
