//go:build !linux

package helper

import "naslo/internal/errs"

// mountprobe_other.go — mount 目标身份锚定/重走在非 Linux 宿主的
// fail-closed 形状（filewrite/mountpoint 的 secure 实现同族词形）：没有
// no-follow 逐段走链就没有身份保证，mount.add 在门期 typed 拒绝——绝不
// 按路径解析做特权效应的身份比对。
func walkMountTargetIdentity(string) (*mountTargetIdentity, error) {
	return nil, errs.E(errs.CodeUnsupported,
		"helper: mount target identity anchoring is unavailable without Linux no-follow directory operations")
}

func (mountTargetIdentity) deviceMatches(int, int) bool { return false }
