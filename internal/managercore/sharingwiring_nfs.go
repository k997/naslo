package managercore

// NFS 受控通道的 Manager 侧适配（naslo-6om78）：生产两进程形态下
// /etc/exports.d 是 root:root 0755、exportfs -ra 需要 root，非特权 Manager
// 直做必然 EACCES。本文件按 SMB 实例面的先例（sharingwiring_smb.go 的
// smbHelperConfigWrite / smbHelperDeliver）把两件事折成 helper 受控动作：
//
//	nfs.exports.write   —— 内容门（渲染器键集白名单）+ fd 锚定原子写；
//	nfs.exportfs.reload —— 钉死 argv 的 exportfs -ra 装载。
//
// 边界纪律与 SMB 同源：Manager 对 root 属主的 exports 片段零直写；落点
// 由 helper 注册期钉死，Manager 只交付字节（payload 无路径面）。回执按
// 两段式核对——helper 声称的落盘路径与字节数必须与本次载荷一致。
//
// 放宽 /etc/exports.d 给 manager 写是明确禁区：exports 行由 root exportfs
// 装载，把零内容门的 root 消费配置面交给被攻破的 Manager 正是 SMB 侧
// naslo-lx95 关掉的攻击形状。

import (
	"context"
	"encoding/json"
	"fmt"

	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/helper"
	"naslo/internal/providers/nfs"
)

// nfsHelperSeams 构造经 nas-helper 的 NFS 受控缝。helper 的
// -nfs-exports-path 必须与本装配的片段路径同值——不同值时 helper 写回执
// 的落点核对 typed 拒绝（部署一致性兜底，SMB 同款）。authority 是签名路
// 径授权围栏的取词缝（naslo-hdexl）：写前取 Core 当前事实的 nfs.export
// token 集，随 payload 原样透传；取词失败 typed 上抛（证据通道失效不是
// 「无授权继续」，纪律 5）。
func nfsHelperSeams(caller formatCommandCaller, fragmentPath string, authority PathAuthoritySource) nfsSeams {
	if caller == nil {
		return nfsSeams{}
	}
	return nfsSeams{
		run: func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			switch class {
			case nfs.ClassExportfsReload:
				if len(args) != 1 || args[0] != "-ra" || len(env) != 0 {
					return executil.Result{}, errs.E(errs.CodeInternal,
						fmt.Sprintf("nfs: class %q argv %q env %q does not match the pinned reload shape; the manager form delivers only helper-vetted argv",
							class, args, env))
				}
				return nfsHelperDeliver(ctx, caller, helper.ActionNFSExportfsReload, helper.NFSExportsPayload{})
			default:
				return executil.Result{}, errs.E(errs.CodeUnsupported,
					fmt.Sprintf("nfs class %q is not deliverable by the manager form: only the pinned exportfs reload rides the helper channel (observation classes stay in-process)", class))
			}
		},
		write: func(path string, data []byte) error {
			if path != fragmentPath {
				return errs.E(errs.CodeInternal,
					fmt.Sprintf("nfs: write path %q is not the pinned managed fragment %q; the manager form has no direct write face on the root-owned exports directory",
						path, fragmentPath))
			}
			// 签名路径授权围栏（naslo-hdexl 约束①）：token 由 Core 签发，
			// Manager 只取词透传；helper 验签验窗验范围验 nonce 验真实路径。
			// authority 缺席（未接线）= 写动词 typed 拒绝——围栏不是可选
			// 优化，是没有它就没有可共享路径授权。
			tokens, err := authority(context.Background(), helper.SharingScopeNFSExport)
			if err != nil {
				// typed 逐字上抛(通道词族:SERVER_BUSY/透传信封);不重包裹
				// ——取词失败码就是它的裁决词(fail-closed,无授权不写)。
				return err
			}
			raw, err := caller.Call(context.Background(), helper.ActionNFSExportsWrite, helper.NFSExportsPayload{Content: data, AuthorityTokens: tokens})
			if err != nil {
				return err
			}
			var res helper.NFSExportsWriteResult
			if err := json.Unmarshal(raw, &res); err != nil {
				return errs.E(errs.CodeInternal,
					fmt.Sprintf("nfs: helper write result for %s is unreadable: %v", path, err))
			}
			if res.Path != path {
				return errs.E(errs.CodeInternal,
					fmt.Sprintf("nfs: helper write landed at %q, want %q; the fragment state is unproven and the write is refused as unverifiable", res.Path, path))
			}
			if res.Bytes != len(data) {
				return errs.E(errs.CodeInternal,
					fmt.Sprintf("nfs: helper write of %s reports %d bytes, payload carried %d; the write is refused as unverifiable", path, res.Bytes, len(data)))
			}
			return nil
		},
	}
}

// nfsHelperDeliver 交付一个效果发出型 NFS helper 动作：helper 的 AggResult
// （观察到的退出码/双捕获）折回 executil.Result 形状，Control 的既有腿语义
// 零漂移；helper 的 UNCERTAIN 码（死于信号/击杀）原样上抛。
func nfsHelperDeliver(ctx context.Context, caller formatCommandCaller, action string, payload any) (executil.Result, error) {
	raw, err := caller.Call(ctx, action, payload)
	if err != nil {
		return executil.Result{}, err
	}
	var res helper.AggResult
	if err := json.Unmarshal(raw, &res); err != nil {
		return executil.Result{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("nfs helper action %s result is unreadable: %v", action, err))
	}
	return executil.Result{ExitCode: res.ExitCode, Stdout: []byte(res.Stdout), Stderr: []byte(res.Stderr)}, nil
}
