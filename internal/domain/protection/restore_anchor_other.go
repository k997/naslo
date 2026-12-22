//go:build !linux

package protection

// restore_anchor_other.go — 无 openat(O_NOFOLLOW) 原语族的平台的恢复执行
// 面诚实降级(naslo-o6gl,纪律 7「能力不完整就拒绝」):typed 拒绝,绝不
// 路径回退。恢复执行的全部目标触碰要求逐组件 no-follow 锚定原语;一个
// 只能按路径字符串写入的回退面会把 gate 与执行之间的 symlink 换名重新
// 变成逃逸——所以这里没有回退面。

import (
	"os"

	"naslo/internal/errs"
)

// errAnchorUnsupported 是 !linux 平台上恢复执行面每个动词的 typed 答案。
func errAnchorUnsupported() error {
	return errs.E(errs.CodeUnsupported,
		"protection: restore execution requires the anchored no-follow filesystem primitives (openat/O_NOFOLLOW family); this platform does not provide them",
		"reason", "RESTORE_ANCHOR_UNSUPPORTED")
}

func openRestoreRoot(hostPath string) (*restoreRoot, error) { return nil, errAnchorUnsupported() }

func (w *restoreWorkspace) probeRootRel(rel string) (anchorStat, error) {
	return anchorStat{}, errAnchorUnsupported()
}

func (w *restoreWorkspace) probeTargetRel(rel string) (anchorStat, error) {
	return anchorStat{}, errAnchorUnsupported()
}

func (w *restoreWorkspace) openRootRel(rel string) (*os.File, anchorStat, error) {
	return nil, anchorStat{}, errAnchorUnsupported()
}

func (w *restoreWorkspace) openTargetRel(rel string) (*os.File, anchorStat, error) {
	return nil, anchorStat{}, errAnchorUnsupported()
}

func (w *restoreWorkspace) ensureTargetDir() error { return errAnchorUnsupported() }

func (w *restoreWorkspace) mkdirAllTargetRel(rel string) error { return errAnchorUnsupported() }

func (w *restoreWorkspace) mkdirAllTargetRelMode(rel string, _ uint32) error {
	return errAnchorUnsupported()
}

func (w *restoreWorkspace) mkdirTargetRelMode(rel string, _ uint32) (bool, error) {
	return false, errAnchorUnsupported()
}

func (w *restoreWorkspace) chmodTargetRel(rel string, _ uint32) error {
	return errAnchorUnsupported()
}

func (w *restoreWorkspace) unlinkTargetRel(rel string) error { return errAnchorUnsupported() }

func (w *restoreWorkspace) ensureStagingDir(name string) error { return errAnchorUnsupported() }

func (w *restoreWorkspace) engineStagingPath() string { return "" }

func (w *restoreWorkspace) verifyEngineStagingPath() error { return errAnchorUnsupported() }

func (w *restoreWorkspace) cleanupStaging() error { return errAnchorUnsupported() }

func (w *restoreWorkspace) probeStaged(rel string) (anchorStat, error) {
	return anchorStat{}, errAnchorUnsupported()
}

func (w *restoreWorkspace) openStaged(rel string) (int, anchorStat, error) {
	return -1, anchorStat{}, errAnchorUnsupported()
}

func (w *restoreWorkspace) closeStaged(fd int) {}

func (w *restoreWorkspace) chmodStaged(fd int, perm uint32) error { return errAnchorUnsupported() }

func (w *restoreWorkspace) createStaged(rel string) (f *os.File, err error) {
	return nil, errAnchorUnsupported()
}

func (w *restoreWorkspace) mkdirStaged(rel string) error { return errAnchorUnsupported() }

func (w *restoreWorkspace) createStagedExclusive(rel string, perm uint32) (*os.File, error) {
	return nil, errAnchorUnsupported()
}

func (w *restoreWorkspace) publishLinkedFile(stagedRel, finalRel string, staged anchorStat) error {
	return errAnchorUnsupported()
}

func (w *restoreWorkspace) renameOverFinal(stagedRel, finalRel string, _ anchorStat) error {
	return errAnchorUnsupported()
}
