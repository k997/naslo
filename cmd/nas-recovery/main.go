// Command nas-recovery 是本机恢复入口:安装检查+数据目录盘点(check)、
// 数据库/配置恢复(restore)、平文件回滚(rollback)、配置重置(reset)、
// 自升级(upgrade/upgrade-rollback/upgrade-build/upgrade-keygen);按需
// 运行,不依赖正常业务启动成功(docs/architecture.md §1、§13)。业务在
// internal/domain/recovery,本文件是组合根:只做 flag 解析、装配与
// CLI 出口纪律。
//
// 出口纪律(NX-0427,docs/audit/nexora/reports/cmd-misc-archtest.md):
// 拒绝 = rc!=0 + stderr 原因(typed 错误的「code: message; details」);
// 成功 = stdout 正文,stderr 空。每个子命令在测试里至少一对成功/拒绝
// 出口,拒绝后再断言「什么都没变」。
package main

import (
	"context"
	"errors"
	"fmt"
	"os"
	"sort"
	"strings"

	"naslo/internal/domain/recovery"
	"naslo/internal/errs"
	"naslo/internal/providers/configvault"
)

const version = "0.0.0-dev"

// dependencies 是 CLI 的装配缝:生产 main 注入真 configvault(age 命令
// 类在册时可用,缺席宿主按 typed EXEC_CLASS_UNREGISTERED 诚实降级);
// 测试注入明文直通替身。Health 是自升级的 health check 端口(缺省
// execSmokeHealth 真实冒烟腿;测试注入替身)。AppsFor 是安全模式的应用
// 面缝工厂(naslo-i3gp:生产 = newAppsQuiescer——控制库 + apps.Service
// + docker compose 引擎腿;测试注入替身工厂)。无 fail-open 默认。
type dependencies struct {
	Vault   recoveryArchiveVault
	Health  func(ctx context.Context) error
	AppsFor func(dataDir string) (recovery.AppQuiescer, error)
}

// recoveryArchiveVault 是域端口的本地别名(cmd 组装层可以同时看到域与
// provider,别名只是行宽礼貌)。
type recoveryArchiveVault = interface {
	Encrypt(ctx context.Context, recipient, inPath, outPath string) error
	DecryptFile(ctx context.Context, identityPath, archivePath, outPath string, maxPlaintext int64) error
}

func main() {
	deps := dependencies{
		Vault:   configvault.Vault{},
		AppsFor: newAppsQuiescer,
	}
	if err := run(os.Args[1:], deps); err != nil {
		fmt.Fprintln(os.Stderr, "nas-recovery:", renderErr(err))
		os.Exit(1)
	}
}

// renderErr 把 typed 错误渲染成「code: message; details…」单行(拒绝的
// stderr 形状;无码错误原样)。details 是脱敏的 key/value 上下文,按键
// 排序输出保证同一错误同一形状。
func renderErr(err error) string {
	var e *errs.Error
	if !errorsAs(err, &e) {
		return err.Error()
	}
	out := e.Error()
	if len(e.Details) == 0 {
		return out
	}
	keys := make([]string, 0, len(e.Details))
	for k := range e.Details {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+e.Details[k])
	}
	return out + " (" + strings.Join(parts, "; ") + ")"
}

// errorsAs 避免在组合根散写 errors.As 的类型断言样板。
func errorsAs(err error, target **errs.Error) bool {
	return errors.As(err, target)
}

// errsValidate 是错误词表完整性检查(声明而未定义的码不能上线)。
func errsValidate() error { return errs.Validate() }

func run(args []string, deps dependencies) error {
	if len(args) == 0 {
		usage(os.Stderr)
		return fmt.Errorf("缺少子命令")
	}
	switch args[0] {
	case "check":
		return runCheck(args[1:])
	case "cleanup":
		return runCleanup(args[1:])
	case "restore":
		return runRestore(args[1:], deps)
	case "rollback":
		return runRollback(args[1:])
	case "reset":
		return runReset(args[1:])
	case "diagnose":
		return runDiagnose(args[1:])
	case "safe-mode":
		return runSafeMode(args[1:], deps)
	case "upgrade":
		return runUpgrade(args[1:], deps)
	case "upgrade-rollback":
		return runUpgradeRollback(args[1:])
	case "upgrade-build":
		return runUpgradeBuild(args[1:])
	case "upgrade-keygen":
		return runUpgradeKeygen(args[1:])
	case "version":
		fmt.Println("nas-recovery", version)
		return nil
	case "help", "-h", "--help":
		usage(os.Stdout)
		return nil
	default:
		fmt.Fprintf(os.Stderr, "nas-recovery: 未知子命令 %q\n\n", args[0])
		usage(os.Stderr)
		return fmt.Errorf("未知子命令")
	}
}

func usage(w *os.File) {
	fmt.Fprintf(w, `nas-recovery %s — naslo 本机恢复入口(按需运行,业务进程停服前提下)

用法:
  nas-recovery <子命令> [参数]

子命令:
  check     安装检查+数据目录权威态盘点(零写入的 dry-run 盘点)
  cleanup   卸载资源盘点与确认清理(NAS 创建资源逐项 ownership 判定;
            缺省 dry-run 零写入,-confirm 才执行)
  restore   数据库/配置恢复(从配置导出归档;先灭会话,替库留回滚产物)
  rollback  平文件回滚(把替库留下的 .pre-restore 产物放回)
	reset     配置重置(保留 Storage Space 用户数据与外部配置;先预览
	            失去的引用与保留项,重置后需经首装向导建立新管理员凭据)
	diagnose  诊断/日志导出(注册来源闭集经收集+脱敏+lint+敏感清单
	            出站门,落成本地导出产物;发送前请复核)
	safe-mode 安全模式(进入:停止有权管理的实例并禁 NAS 管理应用
	            自启;External App 自主自启恒诚实呈现为未禁用;进入/
	            退出都显式,永不自动退出)
	version   打印版本
  help      显示本帮助

check flags:
  -bin-dir <path>    三程序所在目录(缺省 /usr/local/bin)
  -unit-dir <path>   systemd 单元目录(缺省 /etc/systemd/system)
  -data-dir <path>   数据目录(缺省 /var/lib/naslo-content)

cleanup flags:
  -fstab <path>      fstab 文件(缺省 /etc/fstab)
  -data-dir <path>   数据目录(缺省 /var/lib/naslo-content)
  -confirm           显式确认执行(缺省 dry-run,零写入)

restore flags:
  -archive <path>    配置归档(naslo 配置导出的 age 加密 tar)
  -identity <path>   age 身份文件
  -data-dir <path>   目标数据目录(缺省 /var/lib/naslo-content)
  -preview           dry-run:验证归档+盘点目标+两臂差异,零写入
  -anchor <hex>      preview 输出的 manifest digest(决策锚,替库必填)
  -confirm           显式确认替库(无确认 typed 拒绝)

rollback flags:
  -data-dir <path>   目标数据目录(缺省 /var/lib/naslo-content)
  -confirm           显式确认回滚(无确认 typed 拒绝)

	reset flags:
	  -data-dir <path>   目标数据目录(缺省 /var/lib/naslo-content)
	  -preview           dry-run:盘点失去的引用与保留项,零写入
	  -anchor <hex>      preview 输出的决策锚(活库 digest;库缺席=absent)
	  -confirm           显式确认执行(无确认 typed 拒绝)

diagnose flags:
  -data-dir <path>   数据目录(缺省 /var/lib/naslo-content)
  -out <path>        产物路径(缺省 <data-dir>/recovery/diagnostic-
                     <UTC 时间戳>.json;已存在=拒绝覆盖)
  -level <l>         脱敏档位:basic(缺省)|admin(操作员显式加细)

safe-mode flags:
  -data-dir <path>   数据目录(缺省 /var/lib/naslo-content)
  -enter             进入安全模式(停止有权管理的实例并禁 NAS 管理
                     应用自启;External App 自主自启不被假装禁用)
  -exit              退出安全模式(只解除模式,不重启任何应用)
  -confirm           显式确认(进入与退出都必填,缺省拒绝零写入)
  -reason <text>     进入缘由(入 marker)
  (无 -enter/-exit = 只读状态)

upgrade flags(自升级:验包→A/B 切换→health→失败自动回滚):
  -pkg <dir>         离线升级包目录(manifest.json+manifest.sig+三程序)
  -pubkey <path>     发布签名 ed25519 公钥文件(hex)
  -root <path>       A/B 版本根(缺省 /usr/local/lib/naslo)
  -data-dir <path>   数据目录(缺省 /var/lib/naslo-content)
  -preview           dry-run:验包+盘点布局/库侧/迁移范围,零写入
  -anchor <hex>      preview 输出的 manifest digest(决策锚,执行必填)
  -confirm           显式确认执行(无确认 typed 拒绝)

upgrade-rollback flags(迁移失败恢复路径;回滚先库后指针):
  -root <path>       A/B 版本根(缺省 /usr/local/lib/naslo)
  -data-dir <path>   数据目录(缺省 /var/lib/naslo-content)
  -confirm           显式确认回滚(无确认 typed 拒绝)

upgrade-build flags(离线升级包构建+真 ed25519 签名):
  -out <dir>         包输出目录
  -version <v>       版本号(releases/<version> 目录名,受限词形)
  -schema <n>        该版本自带的控制库 schema 版本
  -bin <spec>        contentd=路径,nas-manager=路径,nas-helper=路径,nas-recovery=路径(逗号分隔)
  -key <path>        ed25519 私钥文件(hex;upgrade-keygen 生成)

upgrade-keygen flags(发布签名密钥对;已存在拒绝覆盖):
  -priv <path>       私钥输出路径(0600)
  -pub <path>        公钥输出路径(0644)
  `, version)
}
