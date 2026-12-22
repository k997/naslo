package remotemount

// CIFS 凭据裁决(naslo-d3z.4):秘密的唯一通道是 stdin。
//
// 事实基础(2026-10-05,cifs-utils 7.8 实测,证据存 bd 票):
//   - mount.cifs 支持 PASSWD_FD=<fd>:从给定文件描述符读密码。本包恒以
//     PASSWD_FD=0 + executil.RunWithStdin 的一次性管道投递;
//   - 密码字节被逐字使用:实测带尾部 "\n" 的投递就是 error(13) Permission
//     denied——本包因此从不追加换行,密钥字节按调用方给定的原样投递;
//   - stderr 从不回显密码(实测钉死),错误文本可以安全上屏。
//
// 被否决的通道(及否决理由):
//   - argv 的 pass= 选项:进程表(/proc/<pid>/cmdline)是全员可读的
//     秘密泄露面——永不使用;cifsMountArgsPolicy 在 argv 白名单层再加
//     一道 pass=/cred= 前缀拒绝(双防线);
//   - 环境变量 PASSWD:凭据值经 env 传递没有 stdin 的一次性清零语义
//     (RunWithStdin 在每个返回路径上原地清零缓冲)——不用;
//   - cred= 凭据文件(0600):把明文落盘,哪怕 0600 也制造了一份需要
//     生命周期管理的秘密副本(创建/轮换/销毁/备份泄漏面);stdin 面
//     已满足同一需求,落盘通道没有存在的理由。cifs 词表因此没有
//     credentials= 选项(mount.cifs 的 credentials 文件内含明文密码)。
//
// NFS 不携带秘密:AUTH_SYS 的身份来自宿主 uid/gid(§5.1「使用宿主挂载
// 机制与凭据」的 nfs 侧语义);sec=krb5 这类真凭据协议不在本轮范围,
// 意图词表对 nfs 意图上的凭据字段 typed 拒绝(见 intent.go)。

import (
	"fmt"

	"naslo/internal/errs"
)

// cifsCredentialEnvKey / cifsCredentialEnvValue 是投递通道的静态形状:
// PASSWD_FD=0(从 stdin 读密码)。值是一个文件描述符编号,不是秘密;
// 键在 cifs.mount.add 类的 EnvKeys 白名单里(commands.go 注册),秘密
// 字节本身只走 RunWithStdin 的管道。
const (
	cifsCredentialEnvKey   = "PASSWD_FD"
	cifsCredentialEnvValue = "0"
)

// cifsSecretBudget 校验密钥字节词形:非空、不超过类的 stdin 预算。空密码
// 不是本包的词形:typed 拒绝,匿名共享走远端 guest 语义的显式选项(不在
// 本轮词表),不发明隐式空密码。
func cifsSecretBudget(secret []byte) error {
	switch {
	case len(secret) == 0:
		return errs.E(errs.CodeSchemaInvalid,
			"cifs mount requires the secret bytes resolved from the credential reference (empty secret refused; anonymous access is not in the vocabulary)",
			"field", "secret")
	case len(secret) > CIFSStdinMax:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("secret exceeds the %d-byte stdin budget", CIFSStdinMax),
			"field", "secret")
	}
	return nil
}

// cifsDelivery 渲染 cifs 挂载的投递形状:argv(含 user= 注入)与静态
// env(PASSWD_FD=0)。秘密字节本身不经此函数——由 Mounter 的 stdin 缝
// (生产 = executil.RunWithStdin)在 spawn 时经管道投递并在每个返回路径
// 上原地清零;StdinComplete=false 的"成功退出"不得当 ACK(见 mount.go
// 的结算腿)。
func cifsDelivery(it Intent) (argv, env []string, err error) {
	argv, err = CIFSMountArgs(it)
	if err != nil {
		return nil, nil, err
	}
	return argv, []string{cifsCredentialEnvKey + "=" + cifsCredentialEnvValue}, nil
}
