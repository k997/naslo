package syncfslocal

// resolve.go — 端点解析:StorageUID → storage.GetBinding 的宿主路径
// (naslo-bfvli A 半「端点解析」)。本文件不依赖平台原语,供装配层在
// local/SFTP 分支判定处直接调用。
//
// 词形(与 contentcore.restoreRootResolver 同族):绑定行缺席且无路径 =
// 不可寻址,typed NOT_FOUND;「uid 不是本机已登记空间」不是一个错误答案
// ——装配层要据此落到 sync_endpoints 分支——因此 ResolveRoot 用 bound
// 布尔把两者分开,错误只表达「看起来是本机端点却不可用」的确定性事实。
// 绑定读失败(库不可用/行损坏)逐字上抛:fail-closed,绝不把「读不到
// 证据」当成「没有本地端点」而静默转投远端注册表。

import (
	"context"
	"strings"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
)

// ResolveRoot 解析一个 StorageUID 的本机端点根路径。返回值:
//
//   - (path, true, nil):该 uid 是本机已登记空间且绑定路径非空,path 是
//     宿主目录(binding.Path 去首尾空白);
//   - ("", false, nil):该 uid 没有空间绑定行(远端同步端点或未知 uid)
//     ——装配层据此走 sync_endpoints 的 SFTP 分支,这是分支判定事实,不是
//     本机端点的错误;
//   - ("", false, err):绑定行存在但路径为空(不可寻址,typed NOT_FOUND,
//     与 restoreRootResolver 同词形),或绑定读失败(原样上抛)。
//
// db 为 nil 是装配错误,typed INTERNAL(fail closed:没有控制库就证明不了
// 任何端点形态)。
func ResolveRoot(ctx context.Context, db storage.ControlDB, storageUID string) (root string, bound bool, err error) {
	if db == nil {
		return "", false, errs.E(errs.CodeInternal,
			"sync fslocal: endpoint resolution requires a control database")
	}
	if err := ctx.Err(); err != nil {
		return "", false, err
	}
	binding, err := storage.GetBinding(ctx, db, storageUID)
	if err != nil {
		if errs.Is(err, errs.CodeNotFound) {
			return "", false, nil // 不是已登记空间:不是本机端点
		}
		return "", false, err
	}
	path := strings.TrimSpace(binding.Path)
	if path == "" {
		// 绑定存在但无宿主位置:该 uid 确实指向本机空间,却不可寻址。
		// typed 拒绝,绝不回落到 SFTP 分支(否则一个空绑定的空间会被
		// 当成远端 uid,错误归因)。
		return "", false, errs.E(errs.CodeNotFound,
			"sync local endpoint is not addressable", "storageUid", storageUID)
	}
	return path, true, nil
}
