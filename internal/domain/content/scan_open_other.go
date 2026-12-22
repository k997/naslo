//go:build !linux

package content

import (
	"os"

	"naslo/internal/errs"
)

// 索引读取腿要求 Linux O_NOFOLLOW 锚定打开 + fstat 复核。其他平台在提供
// 同等路径身份保证之前 fail-closed(helper 域 filewrite_other 同款姿态):
// 没有锚定就没有读取。
func openReadPinned(_, _ string, _, _ int64) (*os.File, error) {
	return nil, errs.E(errs.CodeUnsupported,
		"content: anchored candidate reads are unavailable without Linux no-follow opens")
}
