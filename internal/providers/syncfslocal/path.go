package syncfslocal

// path.go — 端点路径词法(scope 与 rel 的逐段校验)。本文件与平台原语
// 无关,放在无 build tag 的文件里供两端共用。
//
// 校验轴(与 syncsftp.scopePath 的 validate 同词汇,再加「暂存前缀」与
// 「绝对路径/尾斜杠」):空段(除首尾可折叠的分隔)、"."、".."、NUL、
// 单段 >255 字节、rel 总长 >4096、段数 >256、暂存前缀。scope 已经过
// 域准入(CanonicalScopeOrEmpty),这里仍逐段复核——端点面的输入不可信,
// 而且 rel 来自对端扫描/账本,从不经过域准入。

import (
	"strings"

	"naslo/internal/errs"
)

const (
	maxSegmentBytes = 255
	maxPathBytes    = 4096
	maxPathSegments = 256
)

// splitEndpointPath 把 scope 与 rel 拼成一个已校验的相对段序列。空串
// 不产生段(scope 空 = 端点根)。absolute 为 true 的输入(前导斜杠)拒绝:
// 端点面只接受根相对路径,绝对路径是另一个寻址空间。
func splitEndpointPath(scope, rel string) ([]string, error) {
	var out []string
	for _, raw := range []string{scope, rel} {
		if raw == "" {
			continue
		}
		if strings.HasPrefix(raw, "/") || strings.HasSuffix(raw, "/") {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"sync fslocal: endpoint paths must be root-relative without leading or trailing slashes",
				"path", raw)
		}
		for _, seg := range strings.Split(raw, "/") {
			if err := validateSegment(seg); err != nil {
				return nil, err
			}
			out = append(out, seg)
		}
	}
	if len(out) > maxPathSegments {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"sync fslocal: endpoint path exceeds 256 segments")
	}
	if joined := strings.Join(out, "/"); len(joined) > maxPathBytes {
		return nil, errs.E(errs.CodeSchemaInvalid,
			"sync fslocal: endpoint path exceeds 4096 bytes")
	}
	return out, nil
}

// validateSegment 拒绝 openat 绝不能看到的名字:空、"."、".."、NUL、
// 超长、暂存前缀。暂存名空间是本产品在端点上的私有证据区(枚举面不可见)
// ——寻址面永不进入(与 syncsftp 的 tempPrefix 双面纪律同)。
func validateSegment(seg string) error {
	switch {
	case seg == "" || seg == ".":
		return errs.E(errs.CodeSchemaInvalid,
			"sync fslocal: endpoint path segment must be a plain name: "+seg)
	case seg == "..":
		return errs.E(errs.CodeSchemaInvalid,
			`sync fslocal: endpoint path must not contain ".." segments`)
	case strings.ContainsRune(seg, '\x00'):
		return errs.E(errs.CodeSchemaInvalid,
			"sync fslocal: endpoint path segment must not contain NUL")
	case seg == tempPrefix || strings.HasPrefix(seg, tempPrefix):
		return errs.E(errs.CodeSchemaInvalid,
			"sync fslocal: endpoint path must not address transport staging files")
	case len(seg) > maxSegmentBytes:
		return errs.E(errs.CodeSchemaInvalid,
			"sync fslocal: endpoint path segment exceeds 255 bytes")
	}
	return nil
}
