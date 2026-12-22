// Package ids 生成稳定标识符：NAS 产品身份与后端身份分开，路径、共享名、
// 容器名相同不证明是同一对象（architecture.md §3.2）。UID 服务端生成、
// 从不复用；随机源退化时必须失败而不是产出可碰撞的标识符。
package ids

import (
	"crypto/rand"
	"encoding/base64"
	"encoding/hex"
	"fmt"
)

// NewUID mints a fresh identifier: the kind prefix plus 16 crypto-random
// bytes in raw-URL base64 (22 characters, 25 total with the prefix).
// Identifiers are never reused. The prefix is a lowercase [a-z0-9]*-
// constant owned by the domain; an invalid prefix is a programmer error and
// panics so tests catch it instead of persisting malformed identifiers.
func NewUID(prefix string) string {
	if !validPrefix(prefix) {
		panic(fmt.Sprintf("ids: invalid UID prefix %q (want lowercase [a-z0-9]+-)", prefix))
	}
	var b [16]byte
	if _, err := rand.Read(b[:]); err != nil {
		// Identifier uniqueness is a correctness requirement, not a
		// best-effort optimization; a degraded random source must not
		// produce colliding identifiers.
		panic(fmt.Sprintf("ids: crypto/rand unavailable: %v", err))
	}
	return prefix + base64.RawURLEncoding.EncodeToString(b[:])
}

// NewHex returns n crypto-random bytes as 2n lowercase hex characters —
// the shape of resource-version tokens, epochs and session tokens. A new
// token is minted on every observable change or boundary; tokens are opaque
// to clients.
func NewHex(n int) string {
	if n <= 0 {
		panic(fmt.Sprintf("ids: NewHex byte count %d must be positive", n))
	}
	b := make([]byte, n)
	if _, err := rand.Read(b); err != nil {
		panic(fmt.Sprintf("ids: crypto/rand unavailable: %v", err))
	}
	return hex.EncodeToString(b)
}

// validPrefix reports whether s is a non-empty lowercase [a-z0-9]+ sequence
// ending in '-'.
func validPrefix(s string) bool {
	if len(s) < 2 || s[len(s)-1] != '-' {
		return false
	}
	for _, r := range s[:len(s)-1] {
		if !(r >= 'a' && r <= 'z' || r >= '0' && r <= '9') {
			return false
		}
	}
	return true
}
