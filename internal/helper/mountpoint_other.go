//go:build !linux

package helper

import "naslo/internal/errs"

// mountpoint_other.go — mountpoint.ensure 效应在非 Linux 宿主的 fail-
// closed 形状（filewrite 的 secure 实现同族词形）：目录/属主建立没有
// no-follow 锚定操作就不开放——绝不按路径解析目录组件做特权建立。

func ensureMountpointDir(_ string, _, _ int) (MountpointResult, error) {
	return MountpointResult{}, errs.E(errs.CodeUnsupported,
		"helper: mountpoint.ensure is unavailable without Linux no-follow directory operations")
}
