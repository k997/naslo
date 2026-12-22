//go:build linux

package files

// roots.go — 写面多根寻址的消费侧小接口(naslo-oivm.3,architecture.md
// §6.2「所有操作由后端按当前 Storage 有效授权校验」):
//
// oivm.2 之后 Files 读面 rootId 的唯一词形是 Storage 空间 UID(spc-*,
// roots 枚举面签发);本票把六条写链(upload/trash/extract/versions/
// batch/backup-restore 恢复目标)从单一 'data' 视根钉切到同一词形。
// files 域不 import storage 域(archtest 规则 (a)),rootId → 绑定宿主
// 路径的求值在装配闭合(cmd/nasd 以 storage.GetBinding 实现本接口,
// 与读面 storageRootsGateway.open 同一事实源:绑定缺席/空路径 =
// 不可寻址,typed NOT_FOUND,不泄露目录存在性)。
//
// 纪律不变:解析出的宿主路径仍只用于 OpenRoot 钉扎(O_NOFOLLOW + fstat
// 锚),写面对象一律经锚定 fd 链逐段解析(naslo-dq6)——路径字符串永远
// 不是解析轴,根逐请求重钉(§5.1「每次访问重新核对 Storage 根身份、
// 绑定、挂载状态和底层权限」)。重钉只证「本次请求内对象不变」;「是不是
// 账本登记的那一个」由 RootAnchorResolver 的锚在钉扎后比对(naslo-m3p0i
// ——此前写面只重钉不核对,同路径替身目录静默继承旧空间授权)。

import (
	"context"
	"errors"
	"fmt"
	"os"

	"naslo/internal/errs"
)

// RootResolver 是写面的根寻址端口:rootId(spc-* Storage 空间 UID)→
// 绑定宿主路径。nil 注入是构造错误——写面没有寻址事实源不允许存在
// (fail-closed,Authorizer 同纪律)。
type RootResolver interface {
	// RootPath 解析一根的绑定宿主路径。无绑定行/空路径返回 typed
	// NOT_FOUND(与读面同词形:不可寻址,不泄露存在性);读失败逐字
	// 上抛(fail-closed,证据通道失效不是「没有这个根」)。
	RootPath(ctx context.Context, rootID string) (string, error)
	// RootPaths 枚举全部有绑定空间(rootId → 宿主路径)。回收站孤儿
	// 扫描等启动清点腿消费;空 map 是诚实空态,读失败逐字上抛。
	RootPaths(ctx context.Context) (map[string]string, error)
}

// RootAnchor 是账本对一个根对象的身份锚(dev+ino):登记时铸造的目录
// 身份事实。零值不可用——无锚的空间由 RootAnchorResolver 以 ok=false
// 表达,不拿零值去比对。
type RootAnchor struct {
	Dev, Ino int64
}

// RootAnchorResolver 是 RootResolver 的身份半边:把 rootId 解析成账本
// 登记的根对象身份锚。单独成接口而不并入 RootResolver,是为了不改既有
// 寻址端口的形状;生产装配(contentcore storageRootsResolver)恒实现本
// 接口并以编译期断言钉住——钉扎后不核对的根只存在于测试替身里。
type RootAnchorResolver interface {
	// RootAnchor 返回账本对该根登记的目录身份锚。以 fs UUID 等非目录
	// 身份为锚的托管空间无可比对象,返回 ok=false(行为不随锚复核改变);
	// 读失败逐字上抛,锚词形损坏是存储完整性事实(typed,不当作无锚)。
	RootAnchor(ctx context.Context, rootID string) (anchor RootAnchor, ok bool, err error)
}

// ReasonRootIdentityDrift:钉扎到的根不是账本登记的那个对象——同路径下
// 的目录已被替换或挪走重建(新 inode),或挂载已不在(底层目录透出)。
// 旧空间的授权不跟随替身(§3.2「路径、共享名…相同不证明是同一对象…
// 不能因重新挂载或同名重建而继承旧授权」、§5.1「身份异常时…标为不可用
// 并报告」):拒绝即报告,空间保持不可用直到根身份被重新确认。
// DEPENDENCY_BLOCKED:条件不消除,重试无益。
const ReasonRootIdentityDrift = "ROOT_IDENTITY_DRIFT"

// RootIdentityDriftError 是替身根的 typed 拒绝(读面、写面、恢复目标、文件
// 历史同一词形;错误文本只携带空间 UID,不带宿主路径,不带面名前缀——
// 各面逐字透传)。
func RootIdentityDriftError(rootID string) error {
	return errs.E(errs.CodeDependencyBlocked,
		"the registered directory was replaced — the space is unavailable until its root identity is re-confirmed",
		"rootId", rootID, "reason", ReasonRootIdentityDrift)
}

// isRootIdentityDrift 报告 err 是否正是替身根拒绝(清扫/对账腿据此跳过
// 该根;其余错误——含锚读失败——照旧上抛,证据通道失效不是「可以清」)。
func isRootIdentityDrift(err error) bool {
	var typed *errs.Error
	return errors.As(err, &typed) && typed.Details["reason"] == ReasonRootIdentityDrift
}

// verifyRootAnchor 核对已钉扎的根就是账本登记的那个对象(比对取自钉扎
// fd 的 fstat,与随后一切对象解析同一轴,不存在「核对另一次打开」的
// 窗口)。resolver 不提供身份半边(测试替身)或该根无目录锚 = 无可核对
// 事实,原样放行;有锚且不等 = typed 拒绝,调用方必须释放锚并在任何
// 命名空间效果之前停止。
func verifyRootAnchor(ctx context.Context, roots RootResolver, rootID string, root *Root) error {
	anchored, ok := roots.(RootAnchorResolver)
	if !ok {
		return nil
	}
	anchor, has, err := anchored.RootAnchor(ctx, rootID)
	if err != nil {
		return err
	}
	if !has {
		return nil
	}
	if root.Identity().SameObject(FileIdentity{Dev: anchor.Dev, Ino: anchor.Ino}) {
		return nil
	}
	return RootIdentityDriftError(rootID)
}

// resolveStorageRoot 解析、钉扎并核对一根:resolver 求值 → OpenRoot
// (O_NOFOLLOW + fstat 锚)→ 账本身份锚比对。除钉扎根外返回解析出的宿主
// 路径——保留段定位(ensureReservedRoot)与配额归因的绝对路径拼装消费
// 它,且必须在核对通过之后才允许据此在根下建任何东西;核对失败即释放
// 锚(替身目录零触碰)。
func resolveStorageRoot(ctx context.Context, roots RootResolver, rootID string) (*Root, string, func(), error) {
	path, err := roots.RootPath(ctx, rootID)
	if err != nil {
		return nil, "", nil, err
	}
	root, err := OpenRoot(path)
	if err != nil {
		return nil, "", nil, fmt.Errorf("files: pin root %s: %w", rootID, err)
	}
	if err := verifyRootAnchor(ctx, roots, rootID, root); err != nil {
		_ = root.Close()
		return nil, "", nil, err
	}
	return root, path, func() { _ = root.Close() }, nil
}

// openStorageRoot 解析、钉扎并核对一根(解析出的宿主路径不外露)。
// 返回的 release 释放锚(调用方 defer);符号链接根/非目录根由 OpenRoot
// typed 拒(与读面同一钉扎语义),替身根由锚比对 typed 拒。
func openStorageRoot(ctx context.Context, roots RootResolver, rootID string) (*Root, func(), error) {
	root, _, release, err := resolveStorageRoot(ctx, roots, rootID)
	return root, release, err
}

// ensureReservedRoot 在根下创建保留段目录(0700)并返回钉扎锚:上传/解压
// 暂存与回收站隔离槽都在各 Storage 自己的保留段内——发布/恢复 rename
// 与被发布对象同设备,原子性由同 FS rename 语义承担(oivm.3 ①②)。
func ensureReservedRoot(hostRoot, segment string) (*Root, func(), error) {
	dir := hostRoot + string(os.PathSeparator) + segment
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, nil, fmt.Errorf("files: create %s root: %w", segment, err)
	}
	root, err := OpenRoot(dir)
	if err != nil {
		return nil, nil, fmt.Errorf("files: pin %s root: %w", segment, err)
	}
	return root, func() { _ = root.Close() }, nil
}
