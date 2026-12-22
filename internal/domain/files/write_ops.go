//go:build linux

package files

// write_ops.go — 写面同步单对象动词(naslo-tijz,architecture.md §6.2):
// 新建文件夹、新建空文件、重命名(同根)、单对象删除。与批操作
// (service.go Submit:copy/move/delete 多选,进 Operation 框架)分工:
// 单对象、可同步证明结局的动词走本文件;多选/跨根/需要逐 item 证据账本
// 的走批操作。两族共用同一套锚定原语(writefs.go)与同一授权端口
// (OP-015 逐请求判权),不建立第二套写引擎。
//
// 安全纪律(与读面/批写面同一套,§6.2):
//   - 每次调用逐请求解析 rootId → 绑定宿主路径 → OpenRoot 钉扎
//     (O_NOFOLLOW + identity fstat),用毕即释;根身份不跨请求缓存;
//   - 对象解析只经锚定 fd 链(walkWrite/openDirSegment/openLeaf),路径
//     字符串从不参与对象解析;每个打开的 fd 逐段 dev 复验拒嵌套挂载逃逸;
//   - 授权先于任何存在性探测与命名空间效果(不接受用写入当观察预言机);
//   - 目标占用/源缺失/外来对象全是 typed 拒绝,绝不静默覆盖;
//   - 效果已发生而持久性未证 → CodeOperationUncertain(503),永不假装
//     成功;调用方重新观察后自行决定下一步,不盲重试。

import (
	"context"
	"errors"
	"fmt"
	"syscall"

	"golang.org/x/sys/unix"

	"naslo/internal/errs"
	"naslo/internal/ids"
)

// 写动词的授权动作词(与 executor.go Submit 的逐腿判权同一词汇;
// files.write 已存在于装配侧词表 filesActions)。
const (
	actionWrite  = "files.write"
	actionMove   = "files.move"
	actionDelete = "files.delete"
)

// 新建目录/空文件的权限位(受 umask 约束;0700 保留给 staging/trash 命名
// 空间,用户可见对象用常规位)。
const (
	writeDirPerm  = 0o755
	writeFilePerm = 0o644
)

// WriteResult 是一个同步写动词生效后的重读观察:对象在生效后的路径、
// 类型与尺寸。观察取自锚定树(写后必观察:效果以重新 probe 为准,不以
// 提交时的意图为准)。SrcPath 仅重命名携带(改名前的路径事实)。
type WriteResult struct {
	RootID  string `json:"rootId"`
	Path    string `json:"path"`
	SrcPath string `json:"srcPath,omitempty"`
	IsDir   bool   `json:"isDir"`
	Size    int64  `json:"size"`
}

// writeToken 是一次同步写动词握手的临时名 token(服务端确定,批内唯一)。
// 形状经 tempName 校验(仅本进程数据,不接受客户端提供)。
func writeToken() string { return ids.NewUID("fwt-") }

// Mkdir 在 rootID 根下新建单层目录(父目录必须已存在;目标必须不存在)。
// 已存在 → CodeAlreadyExists;父目录缺失 → NOT_FOUND;权限 → 逐字透传。
func (s *Service) Mkdir(ctx context.Context, principal, rootID, rel string) (WriteResult, error) {
	clean, err := NormalizeRelPath(rel)
	if err != nil {
		return WriteResult{}, err
	}
	// 授权先于存在性探测:判权对象是待建目标路径(与批 copy 的目标腿同一
	// 动作词 files.write)。
	if err := s.cfg.Authorizer.Authorize(ctx, principal, actionWrite, rootID, clean); err != nil {
		return WriteResult{}, err
	}
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, rootID)
	if err != nil {
		return WriteResult{}, err
	}
	defer release()
	if st, perr := root.probe(clean); perr != nil {
		return WriteResult{}, perr
	} else if st.Present {
		return WriteResult{}, errs.E(errs.CodeAlreadyExists,
			"files: the target already exists: "+clean, "path", clean)
	}
	segs, err := splitRelWrite(clean)
	if err != nil {
		return WriteResult{}, err
	}
	if err := validateSegmentShape(segs[len(segs)-1]); err != nil {
		return WriteResult{}, err
	}
	parent, err := root.walkWrite(segs[:len(segs)-1])
	if err != nil {
		return WriteResult{}, err
	}
	defer parent.Close()
	// 配额判定(naslo-6d0):目录创建对 scope 的声明增长为 0 数据字节,按
	// 再判定腿过闸(超限/证据失效 typed 拒绝),不预留占用。
	if err := quotaRejudge(ctx, QuotaWrite{
		DestAbs:        root.Path() + "/" + clean,
		Principal:      principal,
		RequestedBytes: 0,
	}); err != nil {
		return WriteResult{}, err
	}
	if err := unix.Mkdirat(parent.fd, segs[len(segs)-1], writeDirPerm); err != nil {
		// 内核是占用的最终权威:probe 与 mkdirat 之间的并发建目录以
		// EEXIST 落定,绝不覆盖。
		if errors.Is(err, syscall.EEXIST) {
			return WriteResult{}, errs.E(errs.CodeAlreadyExists,
				"files: the target was taken during the create window: "+clean, "path", clean)
		}
		// 权限/父目录消失是确定性拒绝,typed 逐字(头注「权限 → 逐字
		// 透传」);真机实证:池根属主错置时 EACCES 曾裸包装成 500。
		var errno syscall.Errno
		if errors.As(err, &errno) {
			switch errno {
			case syscall.EACCES, syscall.EPERM:
				return WriteResult{}, errs.E(errs.CodePermissionDenied,
					"files: mkdir "+clean+": permission denied")
			case syscall.ENOENT:
				return WriteResult{}, errs.E(errs.CodeNotFound,
					"files: mkdir "+clean+": no such object")
			}
		}
		return WriteResult{}, fmt.Errorf("files: mkdir %s: %w", clean, err)
	}
	if err := fsyncFdFn(parent.fd); err != nil {
		// 目录已建成,持久性未证:UNCERTAIN,不假装成功也不回滚。
		return WriteResult{}, errs.E(errs.CodeOperationUncertain,
			"files: the directory was created but its durability proof failed: "+err.Error(),
			"path", clean)
	}
	st, err := root.probe(clean)
	if err != nil {
		return WriteResult{}, err
	}
	return WriteResult{RootID: rootID, Path: clean, IsDir: true, Size: st.ID.Size}, nil
}

// CreateFile 在 rootID 根下新建空文件(O_CREAT|O_EXCL 原子语义:目标必须
// 不存在)。已存在 → CodeAlreadyExists。文件内容经 TUS 上传面写入
// (upload.go),本动词只占位——它与上传共用 files.write 授权词。
func (s *Service) CreateFile(ctx context.Context, principal, rootID, rel string) (WriteResult, error) {
	clean, err := NormalizeRelPath(rel)
	if err != nil {
		return WriteResult{}, err
	}
	if err := s.cfg.Authorizer.Authorize(ctx, principal, actionWrite, rootID, clean); err != nil {
		return WriteResult{}, err
	}
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, rootID)
	if err != nil {
		return WriteResult{}, err
	}
	defer release()
	if st, perr := root.probe(clean); perr != nil {
		return WriteResult{}, perr
	} else if st.Present {
		return WriteResult{}, errs.E(errs.CodeAlreadyExists,
			"files: the target already exists: "+clean, "path", clean)
	}
	segs, err := splitRelWrite(clean)
	if err != nil {
		return WriteResult{}, err
	}
	if err := validateSegmentShape(segs[len(segs)-1]); err != nil {
		return WriteResult{}, err
	}
	parent, err := root.walkWrite(segs[:len(segs)-1])
	if err != nil {
		return WriteResult{}, err
	}
	defer parent.Close()
	if err := quotaRejudge(ctx, QuotaWrite{
		DestAbs:        root.Path() + "/" + clean,
		Principal:      principal,
		RequestedBytes: 0,
	}); err != nil {
		return WriteResult{}, err
	}
	fd, _, err := root.openLeaf(parent, segs[len(segs)-1],
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL, writeFilePerm)
	if err != nil {
		if errs.Is(err, errs.CodeAlreadyExists) {
			return WriteResult{}, errs.E(errs.CodeAlreadyExists,
				"files: the target was taken during the create window: "+clean, "path", clean)
		}
		return WriteResult{}, err
	}
	// 空文件的持久性:先 fsync 文件自身再 fsync 父目录(目录项)。任一侧
	// 失败 = 效果可见而持久性未证 → UNCERTAIN。
	if ferr := fsyncFdFn(fd); ferr != nil {
		_ = unix.Close(fd)
		return WriteResult{}, errs.E(errs.CodeOperationUncertain,
			"files: the file was created but its durability proof failed: "+ferr.Error(),
			"path", clean)
	}
	if err := unix.Close(fd); err != nil {
		return WriteResult{}, fmt.Errorf("files: close created file %s: %w", clean, err)
	}
	if err := fsyncFdFn(parent.fd); err != nil {
		return WriteResult{}, errs.E(errs.CodeOperationUncertain,
			"files: the file was created but its directory entry durability proof failed: "+err.Error(),
			"path", clean)
	}
	st, err := root.probe(clean)
	if err != nil {
		return WriteResult{}, err
	}
	return WriteResult{RootID: rootID, Path: clean, IsDir: false, Size: st.ID.Size}, nil
}

// Rename 在同一根内重命名/移位(src 与 dst 同属 rootID)。语义与批 move
// 的同根腿一致:token 临时名握手(rename→身份证明→rename,RENAME_NOREPLACE
// 原子不覆盖),但同步返回。目标占用 → ALREADY_EXISTS;源在窗口内被换成
// 外来对象 → VERSION_CONFLICT(重新观察,绝不移动替身);源消失 → NOT_FOUND;
// 效果部分发生(对象已离开源名且回搬失败)→ UNCERTAIN。跨根移动请用批
// 操作(move/copy),rename 原语只在单一钉扎根内有定义。
func (s *Service) Rename(ctx context.Context, principal, rootID, srcRel, dstRel string) (WriteResult, error) {
	src, err := NormalizeRelPath(srcRel)
	if err != nil {
		return WriteResult{}, err
	}
	dst, err := NormalizeRelPath(dstRel)
	if err != nil {
		return WriteResult{}, err
	}
	if src == dst {
		return WriteResult{}, errs.E(errs.CodeSchemaInvalid,
			"files: source equals destination: "+src, "src", src, "dst", dst)
	}
	// 两腿分别判权(与批 move 同):源 files.move,目标 files.write。
	if err := s.cfg.Authorizer.Authorize(ctx, principal, actionMove, rootID, src); err != nil {
		return WriteResult{}, err
	}
	if err := s.cfg.Authorizer.Authorize(ctx, principal, actionWrite, rootID, dst); err != nil {
		return WriteResult{}, err
	}
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, rootID)
	if err != nil {
		return WriteResult{}, err
	}
	defer release()
	srcStat, err := root.probe(src)
	if err != nil {
		return WriteResult{}, err
	}
	if !srcStat.Present {
		return WriteResult{}, errs.E(errs.CodeNotFound,
			"files: the source does not exist: "+src, "src", src)
	}
	if dstStat, perr := root.probe(dst); perr != nil {
		return WriteResult{}, perr
	} else if dstStat.Present {
		// 同步重命名不覆盖:占用即拒绝(与批 move 的 TARGET_OCCUPIED 同一
		// 产品语义;要覆盖的调用方先删目标再重命名)。
		return WriteResult{}, errs.E(errs.CodeAlreadyExists,
			"files: the destination already exists: "+dst, "dst", dst)
	}
	_, partial, err := root.moveAnchoredFor(src, dst, writeToken(), srcStat.ID)
	if err != nil {
		return WriteResult{}, renameErr(err, partial, src, dst)
	}
	st, err := root.probe(dst)
	if err != nil {
		return WriteResult{}, err
	}
	return WriteResult{RootID: rootID, Path: dst, SrcPath: src, IsDir: st.Mode&unix.S_IFMT == unix.S_IFDIR, Size: st.ID.Size}, nil
}

// renameErr 把 moveAnchoredFor 的哨兵错误折成 wire 词汇(与批 move 的
// 逐 item 结算同一映射,只是同步返回)。
func renameErr(err error, partial bool, src, dst string) error {
	switch {
	case errors.Is(err, errTargetOccupied):
		return errs.E(errs.CodeAlreadyExists,
			"files: the destination was taken during the rename window: "+dst, "dst", dst)
	case errors.Is(err, errSourceMissing):
		return errs.E(errs.CodeNotFound,
			"files: the source vanished during the rename window: "+src, "src", src)
	case errors.Is(err, errForeignObject):
		// 名字下的对象已不是 probe 时那一个:重新观察,绝不移动替身。
		return errs.E(errs.CodeVersionConflict,
			"files: the object under the source name changed between observation and rename: "+src,
			"src", src)
	case partial:
		// 对象已离开源名且回搬失败:效果部分发生,归因未决。
		return errs.E(errs.CodeOperationUncertain,
			"files: the rename left the source name and could not be restored: "+err.Error(),
			"src", src, "dst", dst)
	default:
		return err
	}
}

// Delete 永久删除 rootID 根下的单个对象(直接删除,不进回收站——回收站
// 语义是 SubmitTrash 的独立动词,两不混淆)。非目录走 token 握手
// (rename→身份证明→unlink,与批 delete 的逐 item 执行同一原语);目录走
// 有界 deepest-first 删除(removeTreeAnchored,与清空/purge 同一原语)。
// 已发生部分副作用而结果不明确时保留 UNCERTAIN,绝不盲重试。
func (s *Service) Delete(ctx context.Context, principal, rootID, rel string) (WriteResult, error) {
	clean, err := NormalizeRelPath(rel)
	if err != nil {
		return WriteResult{}, err
	}
	if err := s.cfg.Authorizer.Authorize(ctx, principal, actionDelete, rootID, clean); err != nil {
		return WriteResult{}, err
	}
	root, release, err := openStorageRoot(ctx, s.cfg.Roots, rootID)
	if err != nil {
		return WriteResult{}, err
	}
	defer release()
	st, err := root.probe(clean)
	if err != nil {
		return WriteResult{}, err
	}
	if !st.Present {
		return WriteResult{}, errs.E(errs.CodeNotFound,
			"files: the object does not exist: "+clean, "path", clean)
	}
	segs, err := splitRelWrite(clean)
	if err != nil {
		return WriteResult{}, err
	}
	if st.Mode&unix.S_IFMT == unix.S_IFDIR {
		budget := maxRecursiveDeleteEntries
		if err := root.removeTreeAnchoredAttested(clean, &budget, st.ID); err != nil {
			if errors.Is(err, errForeignObject) {
				// probe 之后名字下的目录已被并发换成替身(rmdir+mkdir 等):
				// VERSION_CONFLICT typed 拒绝,替身树原样保留,重新观察后再
				// 决定——绝不删替身(与文件腿 deleteAnchored、批删除
				// runDelete 的既有身份复核同一纪律,naslo-4hgk)。
				return WriteResult{}, errs.E(errs.CodeVersionConflict,
					"files: the object under the name changed between observation and delete: "+clean,
					"path", clean)
			}
			// 目录树删除是多步效果:失败时现场保留(有界预算耗尽/不可解名),
			// 已删部分可由调用方重新列举观察——错误本身就是证据。
			return WriteResult{}, errs.E(errs.CodeOperationUncertain,
				"files: the directory deletion did not complete; re-observe the tree before retrying: "+err.Error(),
				"path", clean)
		}
		// 树已删,目录项的持久性在此证明(naslo-lfe2h):removeUnder 全程
		// 无 fsync——staging 清理等调用方故意不证,同步单删必须自己补,
		// 与批删除 runDelete(executor.go)的 fsyncDirRel 收口、非目录腿
		// deleteAnchored 握手内 fsync、本文件 Mkdir/CreateFile 同一契约
		// (文件头注:效果已发生而持久性未证 → CodeOperationUncertain,
		// 永不假装成功)。fsyncDirRel("")= 根自身,顶层删除同形。
		if err := root.fsyncDirRel(parentRel(clean)); err != nil {
			return WriteResult{}, errs.E(errs.CodeOperationUncertain,
				"files: the directory tree was deleted but its parent's durability proof failed: "+err.Error(),
				"path", clean)
		}
		return WriteResult{RootID: rootID, Path: clean, IsDir: true}, nil
	}
	deleted, err := root.deleteAnchored(segs[:len(segs)-1], segs[len(segs)-1], writeToken(), st.ID)
	if err != nil {
		if publishApplied(err) {
			// unlink 已落地,仅持久性证明失败:未决,不假装成功。
			return WriteResult{}, errs.E(errs.CodeOperationUncertain,
				"files: the delete took effect but its durability proof failed: "+err.Error(),
				"path", clean)
		}
		if errors.Is(err, errForeignObject) {
			return WriteResult{}, errs.E(errs.CodeVersionConflict,
				"files: the object under the name changed between observation and delete: "+clean,
				"path", clean)
		}
		return WriteResult{}, err
	}
	if !deleted {
		// 名字在窗口内消失:不是本次调用删的,归因未决。
		return WriteResult{}, errs.E(errs.CodeOperationUncertain,
			"files: the object vanished during the delete window; the deletion's attribution is unprovable",
			"path", clean)
	}
	return WriteResult{RootID: rootID, Path: clean, IsDir: false}, nil
}
