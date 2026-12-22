//go:build !linux

package helper

import "naslo/internal/errs"

// walkUnderNoFollow 的非 Linux 词形:围栏的真实路径判定依赖 Linux 的
// O_NOFOLLOW 目录走链,非 Linux 构建如实陈述无此能力——gate 走
// UNCOVERED 拒绝(fail-closed,绝不放行)。
func walkUnderNoFollow(string, string) (*mountTargetIdentity, *mountTargetIdentity, error) {
	return nil, nil, errs.E(errs.CodeUnsupported,
		"helper: sharing path containment walks are unavailable without Linux no-follow directory operations")
}
