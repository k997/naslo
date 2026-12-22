package api

// files_token.go — objectToken 与分页 cursor 的服务端签名(naslo-d9x.3)。
//
// 机制承接旧仓 internal/domains/files/objecttoken.go(搬运重命名):
// MAC'd 的不透明证据,claims 全部服务端派生,客户端逐字回传;tokens are
// observations, not grants(TTL 10 分钟,远高于单请求、远低于长期权限)。
//
// 三条不可猜测性/不可伪造性纪律(docs/lessons/failures.md B6):
//   - 签名 = HMAC-SHA256(server key, 域前缀 || canonical claims JSON)
//     (域词并入 MAC 输入,naslo-w5b48:前缀只作字符串比对不进 MAC 时,
//     claims 形状重叠的域可互相改标);密钥来自
//     0600 密钥文件(密钥文件 0600 强制在构造期,fail-closed),任何
//     group/other 可读位即拒绝启动。
//   - objectToken 携带 16 字节 crypto/rand nonce:同一对象两次签发产生
//     不同 token(不可猜测、不可枚举)。
//   - 校验顺序:prefix → base64 → MAC(hmac.Equal, constant-time) →
//     strict decode → shape → expiry。任何一步失败都不给出"部分有效"。
//
// cursor 与 objectToken 是同一签名机器下的两个域(前缀隔离):cursor 绑定
// (rootID, path, 目录 dev/ino, after),失配统一 RESCAN_REQUIRED(410);
// objectToken 的过期/消失/漂移各自 typed(410),由调用方(files.go handlers)
// 落码。cursor 不设 TTL:目录 dev/ino 就是代际锚,重扫路径始终合法。

import (
	"crypto/hmac"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"io"
	"os"
	"strings"
	"time"

	"naslo/internal/errs"
)

const (
	objectTokenPrefix = "otok1."
	cursorPrefix      = "fcur1."
	tokenKeyMinBytes  = 32
	tokenKeyMaxBytes  = 4096

	// DefaultObjectTokenTTL bounds one observation. "观察,不是授权": a token
	// is useful to the client's next few requests, useless as a credential.
	DefaultObjectTokenTTL = 10 * time.Minute
)

// objectClaims is the signed payload of one objectToken. Everything inside is
// server-derived evidence — never client input. Mt/Sz carry the version axes
// (naslo-hgxs): an observation binds the VERSION it saw, so a same-inode
// in-place rewrite drifts the token (the download restarts whole instead of
// stitching range legs across versions). Tokens minted before the version
// pin decode with zero mtime/size and can never equal a live version — they
// refuse as OBJECT_DRIFTED (honest replan), never a loosened binding.
type objectClaims struct {
	V     int    `json:"v"`
	Root  string `json:"r"`
	Path  string `json:"p"`
	Dev   int64  `json:"d"`
	Ino   int64  `json:"i"`
	Mt    int64  `json:"mt,omitempty"`
	Sz    int64  `json:"sz,omitempty"`
	IsDir bool   `json:"di,omitempty"`
	Exp   int64  `json:"e"` // unix nanos, exclusive
	Nonce string `json:"n"`
}

// cursorClaims is the signed payload of one list continuation cursor
// (NX-0388): the tuple that identifies WHICH walk this cursor continues —
// and since naslo-nub6p the listing word form it was issued under (sort/
// order words plus the key half of the anchor). Pre-sort cursors decode
// with the empty words (= name/asc) and no key value, and stay honorable
// as exactly that shape.
type cursorClaims struct {
	V    int    `json:"v"`
	Root string `json:"r"`
	Path string `json:"p"`
	Dev  int64  `json:"d"`
	Ino  int64  `json:"i"`
	// Bt 是签发时走链目录的 statx 诞生时间(0 = 文件系统不报或旧词形
	// cursor);两侧都有时必须相等——ext4 同号复用下换入目录在此折为
	// 代际漂移(naslo-6tbiy)。
	Bt    int64  `json:"bt,omitempty"`
	After string `json:"af"`
	Sort  string `json:"so,omitempty"`
	Order string `json:"od,omitempty"`
	// Val is the anchor's sort-key value (size bytes / mtime Unix nanos);
	// always 0 for the name sorts, where the name is the whole anchor.
	// omitempty hides only the zero WORD — a size-0 anchor under a size
	// cursor is disambiguated by Sort itself.
	Val int64 `json:"kv,omitempty"`
}

// tokenKey is the loaded signing key.
type tokenKey struct {
	key []byte
}

// loadTokenKey reads the signing key from a file that must exist, be a
// regular file, and carry no group/other permission bits (0600 shape).
// Construction fails closed: a service that cannot prove its signing key is
// private does not start (密钥文件 0600; 权限不验证=未验证).
func loadTokenKey(path string) (*tokenKey, error) {
	if path == "" {
		return nil, errs.E(errs.CodeInternal, "api: files requires a token key file")
	}
	// Lstat + 显式拒 symlink(naslo-b69sb):os.Stat 跟随链接,0600 检查
	// 会作用在链接目标上——世界可读目录里的链接指向 0600 文件即可通过
	// 构造期检查,密钥可经链接名被替换;与全仓 O_NOFOLLOW 纪律同款。
	fi, err := os.Lstat(path)
	if err != nil {
		return nil, fmt.Errorf("api: files token key: %w", err)
	}
	if fi.Mode()&os.ModeSymlink != 0 {
		return nil, errs.E(errs.CodeInternal, "api: files token key must be a regular file, not a symbolic link")
	}
	if !fi.Mode().IsRegular() {
		return nil, errs.E(errs.CodeInternal, "api: files token key must be a regular file")
	}
	if fi.Mode().Perm()&0o077 != 0 {
		return nil, errs.E(errs.CodeInternal,
			"api: files token key must not be readable, writable, or executable by group or others (0600 required)")
	}
	f, err := os.Open(path)
	if err != nil {
		return nil, fmt.Errorf("api: open files token key: %w", err)
	}
	defer f.Close()
	buf, err := io.ReadAll(io.LimitReader(f, tokenKeyMaxBytes+1))
	if err != nil {
		return nil, fmt.Errorf("api: read files token key: %w", err)
	}
	// Trailing newline(s) are tolerable encodings, not key material.
	buf = []byte(strings.TrimRight(string(buf), "\r\n"))
	if len(buf) < tokenKeyMinBytes {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("api: files token key must be at least %d bytes", tokenKeyMinBytes))
	}
	if len(buf) > tokenKeyMaxBytes {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("api: files token key exceeds %d bytes", tokenKeyMaxBytes))
	}
	return &tokenKey{key: buf}, nil
}

// seal encodes claims and authenticates them. The domain prefix is part of
// the MAC input (naslo-w5b48): a string-only prefix check would let two
// domains with overlapping claim shapes be relabeled into each other.
func (k *tokenKey) seal(prefix string, claims any) (string, error) {
	blob, err := json.Marshal(claims)
	if err != nil {
		return "", errs.E(errs.CodeInternal, "api: encode signed claims: internal encoding failure")
	}
	mac := macWithDomain(k.key, prefix, blob)
	return prefix + base64.RawURLEncoding.EncodeToString(blob) + "." +
		base64.RawURLEncoding.EncodeToString(mac), nil
}

// open verifies prefix, MAC and JSON shape, returning the decoded claims.
// Every failure is indistinguishable on the wire (no "almost valid" answer).
func (k *tokenKey) open(prefix, raw string, v any) (bool, error) {
	rest, ok := strings.CutPrefix(raw, prefix)
	if !ok {
		return false, nil
	}
	blob64, mac64, ok := strings.Cut(rest, ".")
	if !ok {
		return false, nil
	}
	blob, err := base64.RawURLEncoding.DecodeString(blob64)
	if err != nil {
		return false, nil
	}
	mac, err := base64.RawURLEncoding.DecodeString(mac64)
	if err != nil {
		return false, nil
	}
	if !hmac.Equal(mac, macWithDomain(k.key, prefix, blob)) {
		return false, nil
	}
	if err := json.Unmarshal(blob, v); err != nil {
		return false, nil
	}
	return true, nil
}

// macWithDomain authenticates the domain prefix together with the claims
// blob: relabeling a token across domains (same key, overlapping claim
// shapes) fails the MAC by construction.
func macWithDomain(key []byte, prefix string, blob []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write([]byte(prefix))
	h.Write(blob)
	return h.Sum(nil)
}

func hmac_sha256(key, data []byte) []byte {
	h := hmac.New(sha256.New, key)
	h.Write(data)
	return h.Sum(nil)
}

// randomNonce returns 128 bits of crypto randomness as base64url.
func randomNonce() (string, error) {
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		return "", fmt.Errorf("api: crypto/rand: %w", err)
	}
	return base64.RawURLEncoding.EncodeToString(b[:]), nil
}

// mintObjectToken signs one observation: (root, path, version, expiry).
// The nonce makes tokens single-observation unique (unforgeable AND
// unguessable — two stats of the same object mint different tokens).
func (s *FilesService) mintObjectToken(rootID, path string, v ObjectVersion, isDir bool) (string, error) {
	nonce, err := randomNonce()
	if err != nil {
		return "", errs.E(errs.CodeInternal, "api: mint object token: randomness unavailable")
	}
	return s.key.seal(objectTokenPrefix, objectClaims{
		V: 1, Root: rootID, Path: path,
		Dev: v.Dev, Ino: v.Ino, Mt: v.MtimeNs, Sz: v.Size, IsDir: isDir,
		Exp: s.now().Add(s.ttl).UnixNano(), Nonce: nonce,
	})
}

// parseObjectToken verifies signature and shape, then the expiry boundary.
// Signature/shape failures are SCHEMA_INVALID (the token is not a token this
// service minted); expiry is the distinct typed OBJECT_TOKEN_EXPIRED.
func (s *FilesService) parseObjectToken(raw string) (objectClaims, *errs.Error) {
	var c objectClaims
	ok, err := s.key.open(objectTokenPrefix, raw, &c)
	if err != nil || !ok || c.V != 1 || c.Root == "" {
		return objectClaims{}, errs.E(errs.CodeSchemaInvalid,
			"files: objectToken is not a token this service issued", "field", "objectToken")
	}
	if s.now().UnixNano() >= c.Exp {
		return objectClaims{}, errs.E(CodeObjectTokenExpired,
			"files: the objectToken observation expired; stat the object again")
	}
	return c, nil
}

// issueCursor signs the continuation tuple (root, path, dir identity,
// after) plus the listing word form it was issued under (naslo-nub6p:
// sort/order + the key half of the anchor; name cursors carry Val 0).
func (s *FilesService) issueCursor(rootID, path string, dirID ObjectIdentity, after, sort, order string, val int64) (string, error) {
	return s.key.seal(cursorPrefix, cursorClaims{
		V: 1, Root: rootID, Path: path, Dev: dirID.Dev, Ino: dirID.Ino,
		Bt: dirID.BtimeNs, After: after,
		Sort: sort, Order: order, Val: val,
	})
}

// parseCursor verifies a continuation cursor. EVERY failure answers
// RESCAN_REQUIRED — a cursor the server cannot honor is, by the client's
// contract, a reason to restart the listing; there is no richer recovery and
// leaking signature-vs-garbage distinctions serves no caller (single answer
// shape, identity-security lesson).
func (s *FilesService) parseCursor(raw string) (cursorClaims, *errs.Error) {
	var c cursorClaims
	ok, err := s.key.open(cursorPrefix, raw, &c)
	if err != nil || !ok {
		return cursorClaims{}, rescanRequired("CURSOR_SIGNATURE_INVALID",
			"the cursor is not a signature this service issued")
	}
	if c.V != 1 || c.Root == "" {
		return cursorClaims{}, rescanRequired("CURSOR_MALFORMED",
			"the cursor is structurally unusable")
	}
	return c, nil
}
