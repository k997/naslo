//go:build linux

package files

// update_ops.go — 条件覆盖写动词(naslo-98xy,architecture.md §6.2):
// 对既有普通文件的整体内容替换,带版本前置条件(期望身份不符 → typed
// RESOURCE_VERSION_CONFLICT)。与既有面的分工:
//
//   - 新建文件内容走 TUS 上传面(upload.go,RENAME_NOREPLACE 发布,绝不
//     覆盖);本动词是唯一允许替换既有内容的写入通道——覆盖已有文件必须
//     重新检查目标版本(§6.2),期望身份就是这次检查的载体;
//   - mkdir/create/rename/delete 走 write_ops.go 的 token 临时名握手;
//     本动词与其共用同一套锚定原语(walkWrite/openLeaf/fstatAtNoFollow/
//     fsyncFdFn)与同一授权端口(files.write),不建第二套写引擎。
//
// 覆盖的收口(naslo-7we4):新内容先落在目标根的 staging 保留段
// (.naslo-staging,读面不可见——datapath.go reservedSegments),逐字节
// 写满并 fsync 后,在 staging 目录 fd 与目标父目录 fd 之间 renameat2。
// staging 与被替换对象同设备(ensureReservedRoot: oivm.3——保留段在各
// Storage 自己的树内),同 FS rename 的原子性由内核承担。落名分两腿:
//
//   - expect!=nil(条件覆盖)走 claim 握手,与 delete/move 的
//     RENAME_NOREPLACE+独占名重证同姿势:base 先 rename 到父目录内的
//     token 独占临时名(NOREPLACE),在独占名下复核期望身份——不符则
//     NOREPLACE 回搬恢复 + typed RESOURCE_VERSION_CONFLICT,同型替身绝
//     不销毁;复核通过才落 staging→base(同为 NOREPLACE),最后撤除独
//     占名下已被顶替的原对象。重证与落名之间换进 base 的替身只会顶住
//     落名腿(typed 冲突或 UNCERTAIN),修前 flags=0 静默毁替身的窗口
//     就此关闭。
//   - expect==nil 是文档化无条件替换(naslo-98xy):flags=0 原子替换,
//     调用方明示放弃版本守卫,行为不变。
//
// 失败形状:替换 rename 生效后的任何失败(撤除被顶替对象、父目录 fsync、
// 生效后观察)→ OPERATION_UNCERTAIN(效果可见、收尾或持久性未证,不假
// 装成功);此前的任何失败都已撤走 staging 暂存,claim 握手各失败腿先
// NOREPLACE 回搬恢复原名,回搬被并发占名顶住时不覆盖后来者,对象保留
// 在确定性独占名下并按 UNCERTAIN 结算(delete/move 握手同款)。
//
// 崩溃窗口:其一「暂存已写、替换未发生」,孤儿落在读面不可见的 staging
// 保留段内,由 sweepStaleUpdateTemps 在后续更新路过时按确定性前缀+时长
// 回收(前缀只有本进程铸造,活跃持有以秒计);其二仅条件覆盖腿——原对
// 象已认领到父目录内的 .naslo-upd-<token> 独占名、落名未发生,原对象留
// 在确定性临时名下(与 delete/move 的 .naslo-del-/.naslo-mov- 崩溃孤儿
// 同形;用户目录不进 sweep,循名可手工恢复)。

import (
	"bytes"
	"context"
	"errors"
	"fmt"
	"io"
	"os"
	"strings"
	"syscall"
	"time"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
)

// updateStagingPrefix 是更新暂存文件在 staging 保留段内的确定性名字前缀。
// 只有本进程铸造,且恒为平铺文件——上传/批操作的暂存是 <uid>/ 目录,两族
// 互不可见,sweep 按前缀+文件形状判定孤儿,不误伤他人命名空间。
const updateStagingPrefix = "upd-"

// updateTempMaxAge 界定孤儿回收的时长门槛:活跃更新对暂存文件的持有以
// 秒计,超过该时长的 upd-* 文件只能来自崩溃残留(时钟回拨按小时级余量
// 吸收)。
const updateTempMaxAge = time.Hour

// updateClaimPrefix 是条件覆盖(expect!=nil)claim 握手在目标父目录内
// 铸造的独占临时名前缀(naslo-7we4;与 writefs.go 的 .naslo-del-/
// .naslo-mov- 同族):期望身份的权威重证在独占名下完成,重证与落名之间
// 换进 base 的同型替身只会顶住 NOREPLACE 的落名腿,绝不被静默替换。
const updateClaimPrefix = ".naslo-upd-"

// UpdateResult 是一次条件覆盖写生效后的重读观察:路径、新尺寸与新版本
// 身份。替换落的是新对象(新 inode/mtime/size),Version 由生效后的目标
// probe 取得(写后必观察:效果以重新 probe 为准),调用方以它续用下游
// 版本通道(objectToken/强 ETag 的证据形状与这里逐字段同构)。
type UpdateResult struct {
	RootID  string
	Path    string
	Size    int64
	Version FileIdentity
}

// UpdateFile 用 content 整体替换 rootID 根下 rel 指向的既有普通文件。
// expect 非 nil 时是硬前置条件:目标当前身份必须与期望逐字段相等,漂移
// typed RESOURCE_VERSION_CONFLICT(调用方重新观察后自行裁决,本动词绝不
// 替调用方覆盖);条件腿的最终重证与替换以 claim 握手收口(见文件头),
// 复核与落名之间换入的同型替身绝不被静默销毁(naslo-7we4)。expect 为
// nil 是显式无条件替换(调用方明示放弃版本守卫);授权先于一切存在性
// 探测。
func (s *Service) UpdateFile(ctx context.Context, principal, rootID, rel string, content []byte, expect *FileIdentity) (UpdateResult, error) {
	clean, err := NormalizeRelPath(rel)
	if err != nil {
		return UpdateResult{}, err
	}
	if err := s.cfg.Authorizer.Authorize(ctx, principal, actionWrite, rootID, clean); err != nil {
		return UpdateResult{}, err
	}
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, rootID)
	if err != nil {
		return UpdateResult{}, err
	}
	defer release()
	st, err := root.probe(clean)
	if err != nil {
		return UpdateResult{}, err
	}
	if !st.Present {
		return UpdateResult{}, errs.E(errs.CodeNotFound,
			"files: the object to update does not exist: "+clean, "path", clean)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG {
		// 目录与符号链接都拒绝(symlink 以 AT_SYMLINK_NOFOLLOW 观察为
		// S_IFLNK,绝不跟随):替换语义只对普通文件有定义。
		return UpdateResult{}, errs.E(errs.CodeUnsupported,
			"files: update replaces regular files only: "+clean, "path", clean, "reason", "NON_REGULAR")
	}
	if expect != nil && !st.ID.equal(*expect) {
		return UpdateResult{}, errs.E(errs.CodeVersionConflict,
			"files: the file changed since it was observed; re-observe before overwriting: "+clean,
			"path", clean)
	}
	segs, err := splitRelWrite(clean)
	if err != nil {
		return UpdateResult{}, err
	}
	base := segs[len(segs)-1]
	parent, err := root.walkWrite(segs[:len(segs)-1])
	if err != nil {
		return UpdateResult{}, err
	}
	defer parent.Close()

	// 配额闸(naslo-6d0/vgqt):单发写链——受理腿按声明量判定+预留,
	// 前效果失败腿显式归还;效果已落地的腿(成功/UNCERTAIN)交观察结算
	// (RecordWriteUsage 携带同一 Holder;quotaReserve 契约二选一,绝不
	// 两头都不管,单发链没有裁决面,泄漏即永久欠账)。
	holder := writeToken()
	qw := QuotaWrite{
		DestAbs:        root.Path() + "/" + clean,
		Principal:      principal,
		RequestedBytes: int64(len(content)),
		Holder:         holder,
	}
	releaseQuota, err := quotaReserve(ctx, qw)
	if err != nil {
		return UpdateResult{}, err
	}
	effectLanded := false
	defer func() {
		if !effectLanded {
			releaseQuota()
		}
	}()

	// 孤儿回收:路过时按确定性前缀+时长清理崩溃残留(见文件头)。
	sweepStaleUpdateTemps(root)

	// 写满 staging:O_EXCL 独占名 → 逐字节落盘 → fsync 文件自身(先证
	// 持久性再关 fd,顺序不可换)。写不满(短写/输入短缺)是调用方契约
	// 破坏,撤走暂存后 typed 拒绝。
	staging, releaseStaging, err := ensureReservedRoot(root.Path(), stagingNamespace)
	if err != nil {
		return UpdateResult{}, err
	}
	defer releaseStaging()
	tmpName := updateStagingPrefix + holder
	fd, _, err := staging.openLeaf(&staging.pin, tmpName,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, writeFilePerm)
	if err != nil {
		return UpdateResult{}, fmt.Errorf("files: update staging %s: %w", tmpName, err)
	}
	f := os.NewFile(uintptr(fd), tmpName)
	// 权限位跟随被替换对象(替换是同一对象的再内容化,不是新文件:
	// 0o7777 保真;属主沿进程身份,与 mkdir/create 同一面纪律)。
	if perr := unix.Fchmod(fd, uint32(st.Mode&0o7777)); perr != nil && !errors.Is(perr, syscall.EPERM) {
		_ = f.Close()
		_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
		return UpdateResult{}, fmt.Errorf("files: update preserve mode %s: %w", tmpName, perr)
	}
	n, cerr := io.Copy(f, bytes.NewReader(content))
	if cerr == nil && n != int64(len(content)) {
		cerr = io.ErrShortWrite
	}
	if cerr == nil {
		cerr = fsyncFdFn(fd)
	}
	if ferr := f.Close(); cerr == nil {
		cerr = ferr
	}
	if cerr != nil {
		_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
		return UpdateResult{}, fmt.Errorf("files: write update staging %s: %w", tmpName, cerr)
	}

	// 终闸:替换 rename 前的再判定(Mkdir/CreateFile 的 quotaRejudge 同
	// 位;预留闸在此以零增量自判,纯判定闸按同一输入重判)。
	if err := quotaRejudge(ctx, qw); err != nil {
		_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
		return UpdateResult{}, err
	}

	// 写前重证(快径):目标身份在 base 名上先行裁决(与落名同一钉扎父
	// 目录 fd)。漂移 → 撤暂存,typed 冲突,既有内容一个字节都不动;窗
	// 口内被删 → 同撤,typed NOT_FOUND。TOCTOU 收口不寄望本腿——权威
	// 重证在下方 claim 独占名下完成(naslo-7we4);本腿让常见漂移免受
	// 转名扰动,先行拒绝词形与修前一致。
	if expect != nil {
		st2, verr := fstatAtNoFollow(parent.fd, base)
		if verr != nil {
			_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
			if errors.Is(verr, syscall.ENOENT) {
				return UpdateResult{}, errs.E(errs.CodeNotFound,
					"files: the file vanished before the update landed: "+clean, "path", clean)
			}
			return UpdateResult{}, fmt.Errorf("files: update re-verify %s: %w", clean, verr)
		}
		if !identityOfStat(st2).equal(*expect) {
			_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
			return UpdateResult{}, errs.E(errs.CodeVersionConflict,
				"files: the file changed between observation and update: "+clean, "path", clean)
		}
	}

	// 落名。expect!=nil 走 claim 握手(naslo-7we4;deleteAnchored/
	// moveAnchored 的 RENAME_NOREPLACE+独占名重证姿势):认领 → 独占名下
	// 复核 → 落名 → 撤除被顶替者;expect==nil 是文档化无条件替换
	// (naslo-98xy),flags=0 原子替换,行为不变。
	claim := ""
	if expect != nil {
		claim, err = tempName(updateClaimPrefix, holder)
		if err != nil {
			_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
			return UpdateResult{}, err
		}
		// 认领腿:对象离开 base 名,进入只有本次更新触碰的独占名
		// (NOREPLACE:顶住临时名的外部对象绝不覆盖)。窗口内 base 被删
		// → ENOENT,typed NOT_FOUND(与快径腿同词形)。
		if cerr := unix.Renameat2(parent.fd, base, parent.fd, claim, unix.RENAME_NOREPLACE); cerr != nil {
			_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
			if errors.Is(cerr, syscall.ENOENT) {
				return UpdateResult{}, errs.E(errs.CodeNotFound,
					"files: the file vanished before the update landed: "+clean, "path", clean)
			}
			if occupiedErr(cerr) {
				return UpdateResult{}, fmt.Errorf("files: update claim refused: temp name %s occupied by an external object: %w", claim, cerr)
			}
			return UpdateResult{}, fmt.Errorf("files: update rename to claim %s: %w", clean, cerr)
		}
		// 独占名下的权威重证:名字下不是期望对象(窗口内换入的同型替
		// 身)→ NOREPLACE 回搬恢复(窗口内占名的后来者绝不因回搬被覆
		// 盖)+ typed 冲突;回搬被拒 = 效果部分发生 → UNCERTAIN,对象
		// 保留在独占名下绝不销毁(delete/move 握手同款恢复纪律)。
		st2, verr := fstatAtNoFollow(parent.fd, claim)
		if verr != nil {
			_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
			if rerr := unix.Renameat2(parent.fd, claim, parent.fd, base, unix.RENAME_NOREPLACE); rerr != nil {
				return UpdateResult{}, errs.E(errs.CodeOperationUncertain,
					fmt.Sprintf("files: update identity proof failed, restore refused (the object stays under %s): %v (rename back: %v)",
						claim, verr, rerr),
					"path", clean)
			}
			return UpdateResult{}, fmt.Errorf("files: update claim proof %s: %w", clean, verr)
		}
		if !identityOfStat(st2).equal(*expect) {
			_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
			if rerr := unix.Renameat2(parent.fd, claim, parent.fd, base, unix.RENAME_NOREPLACE); rerr != nil {
				return UpdateResult{}, errs.E(errs.CodeOperationUncertain,
					fmt.Sprintf("files: foreign object under the name (restore failed; it stays under %s): re-observe %s (rename back: %v)",
						claim, clean, rerr),
					"path", clean)
			}
			return UpdateResult{}, errs.E(errs.CodeVersionConflict,
				"files: the file changed between observation and update: "+clean, "path", clean)
		}
		// 落名腿:NOREPLACE。认领后 base 已空,正常必然落成;并发写者在
		// 空名上再落对象(含目录)时腿被拒——绝不销毁后来者,回搬恢复
		// 原名后按 typed 冲突上抛;回搬被拒则原对象留独占名下,UNCERTAIN。
		if lerr := unix.Renameat2(staging.pin.fd, tmpName, parent.fd, base, unix.RENAME_NOREPLACE); lerr != nil {
			_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
			if rerr := unix.Renameat2(parent.fd, claim, parent.fd, base, unix.RENAME_NOREPLACE); rerr != nil {
				return UpdateResult{}, errs.E(errs.CodeOperationUncertain,
					fmt.Sprintf("files: the update could not land and the original could not be restored (it stays under %s): %v (rename back: %v)",
						claim, lerr, rerr),
					"path", clean)
			}
			if occupiedErr(lerr) || errors.Is(lerr, syscall.ENOENT) {
				return UpdateResult{}, errs.E(errs.CodeVersionConflict,
					"files: the name changed during the update window; re-observe: "+clean, "path", clean)
			}
			return UpdateResult{}, fmt.Errorf("files: update rename %s: %w", clean, lerr)
		}
	} else {
		// 无条件替换腿(expect==nil,naslo-98xy 文档化语义,行为不变):
		// 同 FS rename(默认旗标 = 替换既有名)。目标在探测与 rename
		// 之间被换成目录/消失的竞态由内核拒绝,折成 typed 冲突。
		if err := unix.Renameat2(staging.pin.fd, tmpName, parent.fd, base, 0); err != nil {
			_ = unix.Unlinkat(staging.pin.fd, tmpName, 0)
			if occupiedErr(err) || errors.Is(err, syscall.ENOENT) {
				return UpdateResult{}, errs.E(errs.CodeVersionConflict,
					"files: the name changed during the update window; re-observe: "+clean, "path", clean)
			}
			return UpdateResult{}, fmt.Errorf("files: update rename %s: %w", clean, err)
		}
	}

	// 替换已生效:此后的失败是后效果证明腿(UNCERTAIN),不再报干净失败。
	effectLanded = true
	// 结算只走写后观察腿(naslo-jsywu):装配层的 RecordWriteUsage 实现内
	// 部已把 USER 层台账记入(quota_wiring.go 的 bookUserLedger),外层再
	// 调记账腿会同额双记——USER 台账无收敛腿,双记即永久虚增(与 upload
	// Commit/extract/archive 的单腿契约一致;batch 链才走 BookWriteFaceUsage,
	// 因为它没有写后观察)。
	settleQuota := func() {
		quotaRecordWriteUsage(ctx, qw)
	}
	// 撤除被顶替的原对象(claim 握手收尾腿):新内容已落 base,撤除是收
	// 尾而非效果本身;ENOENT = 已被并发行为移除,无事可做。其余失败 =
	// 效果已落而收尾未成 → UNCERTAIN,对象留在确定性独占名下循名可找回。
	if claim != "" {
		if uerr := unix.Unlinkat(parent.fd, claim, 0); uerr != nil && !errors.Is(uerr, syscall.ENOENT) {
			settleQuota()
			return UpdateResult{}, errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("files: the update took effect but removing the displaced original failed (it stays under %s): %v",
					claim, uerr),
				"path", clean)
		}
	}
	if err := fsyncFdFn(parent.fd); err != nil {
		settleQuota()
		return UpdateResult{}, errs.E(errs.CodeOperationUncertain,
			"files: the update took effect but its durability proof failed: "+err.Error(),
			"path", clean)
	}
	newSt, err := root.probe(clean)
	if err != nil {
		settleQuota()
		return UpdateResult{}, errs.E(errs.CodeOperationUncertain,
			"files: the update took effect but the post-effect observation failed: "+err.Error(),
			"path", clean)
	}
	settleQuota()
	return UpdateResult{RootID: rootID, Path: clean, Size: newSt.ID.Size, Version: newSt.ID}, nil
}

// sweepStaleUpdateTemps recovers crash orphans of the update face: any
// upd-* FILE in the root's staging segment older than updateTempMaxAge is
// provably dead (live updates hold their temp for seconds and the prefix is
// minted only by this process), so unlinking it cannot destroy anyone's live
// evidence. Upload/batch staging lives in per-uid DIRECTORIES and is not
// touched. Best-effort: a failed leg leaves the orphan for the next pass.
func sweepStaleUpdateTemps(root *Root) {
	fd, err := unix.Openat(root.pin.fd, stagingNamespace,
		unix.O_RDONLY|unix.O_DIRECTORY|unix.O_NOFOLLOW|unix.O_CLOEXEC, 0)
	if err != nil {
		return // no staging namespace (or transient refusal): nothing to sweep
	}
	// os.NewFile 无条件注册 GC finalizer(显式 Close 才清除);对同一 fd
	// 裸 unix.Close 会让 finalizer 在 fd 号被复用后关掉无关描述符——唯一
	// 正确姿势是让 os.File 自己 Close 恰好一次(fstatAtNoFollow/Unlinkat
	// 在 defer 前执行,不受影响)。
	sf := os.NewFile(uintptr(fd), stagingNamespace)
	defer sf.Close()
	entries, rerr := sf.ReadDir(-1)
	if rerr != nil {
		return
	}
	// Round(0) 先剥掉单调时钟读数:Add 在带单调读数的时间上只移单调、
	// 不动墙钟,而文件 mtime 比较走墙钟——不剥,门槛恒等于现在。
	cutoff := time.Now().Round(0).Add(-updateTempMaxAge)
	for _, de := range entries {
		name := de.Name()
		if !strings.HasPrefix(name, updateStagingPrefix) || de.IsDir() {
			continue
		}
		// 年龄证据沿钉扎 fd 的 fstatat 取(DirEntry.Info() 会拿 os.NewFile
		// 的显示名字相对进程 CWD 做 lstat——fd 面的事实不走那条路)。
		st, serr := fstatAtNoFollow(fd, name)
		if serr != nil || time.Unix(st.Mtim.Sec, st.Mtim.Nsec).After(cutoff) {
			continue
		}
		_ = unix.Unlinkat(fd, name, 0)
	}
}
