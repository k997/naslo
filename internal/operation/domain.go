package operation

// 冲突域判定(docs/lessons/operations.md §3):点分分层祖先匹配——
// `a.b` 与 `a.b.c` 相交;`a` 与 `a.b` 相交;`a.c` 与 `a.b` 不相交;
// 同名相交。纯函数、无 I/O、无共享状态:DDL 只存 JSON 数组,相交
// 判定全在这里——单活动围栏(同一 target/冲突域同时至多一个非终态
// 操作,含 interrupted 保留占用)在 store 层调用它。

import "strings"

// domainIntersects reports whether two dotted domain names intersect:
// equality, a is a dot-boundary ancestor of b, or b is an ancestor of a.
// The empty name intersects nothing (it is not a usable scope).
func domainIntersects(a, b string) bool {
	if a == "" || b == "" {
		return false
	}
	if a == b {
		return true
	}
	return hasDomainPrefix(a, b) || hasDomainPrefix(b, a)
}

// hasDomainPrefix reports whether a is a strict dot-boundary prefix of b
// ("a" ⊂ "a.b", never "a" ⊂ "ab").
func hasDomainPrefix(a, b string) bool {
	return strings.HasPrefix(b, a+".")
}

// domainsIntersect reports whether two conflict-domain lists share any
// intersecting pair. An empty list intersects nothing.
func domainsIntersect(a, b []string) bool {
	for _, x := range a {
		for _, y := range b {
			if domainIntersects(x, y) {
				return true
			}
		}
	}
	return false
}
