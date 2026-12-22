// upgrade.go — NAS 自升级的操作员入口(naslo-so9.2):离线升级包构建
// (upgrade-build,真 ed25519 签名)、密钥铸造(upgrade-keygen)、验包+
// 预览+切换(upgrade:preview→anchor→confirm 三段,reset/restore 同族)、
// 显式回滚(upgrade-rollback:迁移失败恢复路径)。判定与执行全部在
// internal/domain/recovery 的 upgrade 面;本文件只做 flag 解析、health
// 装配与出口纪律(NX-0427:成功=stdout 正文,拒绝=rc!=0+stderr 带码)。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/domain/recovery"
)

// runUpgrade 是 upgrade 子命令:preview(dry-run,零写入)或
// -anchor+-confirm 的执行。health 装配:显式注入优先(测试),缺省为
// 真实冒烟腿——执行切换后的 <root>/current/nasd version(新程序至少
// 能在本机跑起来);systemd 拉起 + /healthz 探活是部署/VM 腿,经
// domain 的 Health 端口由后续装配注入,不假装已覆盖。
func runUpgrade(args []string, deps dependencies) error {
	fs := flag.NewFlagSet("upgrade", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	pkg := fs.String("pkg", "", "离线升级包目录(manifest.json+manifest.sig+三程序)")
	pubkey := fs.String("pubkey", "", "发布签名 ed25519 公钥文件(hex)")
	root := fs.String("root", "/usr/local/lib/naslo", "A/B 版本根(含 releases/ 与 current 指针)")
	dataDir := fs.String("data-dir", "/var/lib/naslo-content",
		"contentd 数据目录(内容控制库 naslo.db;迁移对象;两进程拓扑 §1)")
	preview := fs.Bool("preview", false, "dry-run:验包+盘点布局/库侧/迁移范围,零写入")
	anchor := fs.String("anchor", "", "preview 输出的 manifest digest(决策锚,执行必填)")
	confirm := fs.Bool("confirm", false, "显式确认执行(缺省拒绝,零写入)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	ctx := context.Background()
	if *preview {
		p, err := recovery.PreviewUpgrade(ctx, *root, *dataDir, *pkg, *pubkey)
		if err != nil {
			return err
		}
		printUpgradePreview(p)
		return nil
	}
	health := deps.Health
	if health == nil {
		health = execSmokeHealth(filepath.Join(*root, "current"),
			[]string{"contentd", "nas-manager"})
	}
	receipt, err := recovery.ApplyUpgrade(ctx, recovery.UpgradeOptions{
		Root:       *root,
		DataDir:    *dataDir,
		PkgDir:     *pkg,
		PubKeyPath: *pubkey,
		Anchor:     *anchor,
		Confirm:    *confirm,
		Health:     health,
	})
	if err != nil {
		// 失败回执如实落在 stderr(已回滚/恢复点路径是操作员的下一步
		// 依据);出口纪律:拒绝=rc!=0+stderr,stdout 保持空。
		fmt.Fprintln(os.Stderr, "nas-recovery upgrade receipt(已落事实):")
		printUpgradeReceiptTo(os.Stderr, receipt)
		return err
	}
	printUpgradeReceipt(receipt)
	return nil
}

// execSmokeHealth 是缺省的真实 health 腿:逐个执行切换后版本目录里的
// 每个业务程序的 version(退出 0=新二进制在本机可跑:动态链接/架构/权限
// 的真实观察;两进程形态 contentd 与 nas-manager 都必须可跑——缺一即
// 切换后起不来);任一失败=unhealthy(触发域面的自动回滚)。15s 上界
// (组合根不引额外预算词汇,walk away 界线在这里显式)。
func execSmokeHealth(currentDir string, bins []string) func(context.Context) error {
	return func(ctx context.Context) error {
		c, cancel := context.WithTimeout(ctx, 15*time.Second)
		defer cancel()
		for _, name := range bins {
			binPath := filepath.Join(currentDir, name)
			out, err := exec.CommandContext(c, binPath, "version").CombinedOutput()
			if err != nil {
				return fmt.Errorf("%s version: %v: %s", binPath, err, strings.TrimSpace(string(out)))
			}
		}
		return nil
	}
}

// runUpgradeRollback 是显式回滚(迁移失败恢复路径;apply 的 health 失败
// 自动走同一域路径)。
func runUpgradeRollback(args []string) error {
	fs := flag.NewFlagSet("upgrade-rollback", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	root := fs.String("root", "/usr/local/lib/naslo", "A/B 版本根")
	dataDir := fs.String("data-dir", "/var/lib/naslo-content", "contentd 数据目录(内容控制库)")
	confirm := fs.Bool("confirm", false, "显式确认回滚(缺省拒绝,零写入)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	receipt, err := recovery.RollbackUpgrade(context.Background(), recovery.UpgradeRollbackOptions{
		Root:    *root,
		DataDir: *dataDir,
		Confirm: *confirm,
	})
	if err != nil {
		return err
	}
	fmt.Println("nas-recovery upgrade-rollback: OK")
	fmt.Printf("  restored release: %s\n", receipt.RestoredVersion)
	fmt.Printf("  control-db: schema=v%d incarnation=%s(恢复点回放后观察值)\n",
		receipt.SchemaVersion, short(receipt.DBIncarnation))
	fmt.Printf("  restore-point: %s (sha256=%s…)\n", receipt.RestorePointPath,
		short(receipt.RestorePointDigest))
	if receipt.AbortedBeforeSwitch {
		fmt.Println("  aborted-before-switch: 升级从未切换,库未被改写;marker 已收口")
	}
	for _, n := range receipt.Notes {
		fmt.Printf("  note: %s\n", n)
	}
	return nil
}

// runUpgradeBuild 构建一份离线升级包(真 ed25519 签名;格式唯一写入方
// 与唯一读取方同仓,包格式不漂移)。
func runUpgradeBuild(args []string) error {
	fs := flag.NewFlagSet("upgrade-build", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	out := fs.String("out", "", "包输出目录(manifest.json+manifest.sig+三程序)")
	version := fs.String("version", "", "版本号(releases/<version> 目录名;受限词形)")
	schema := fs.Int64("schema", -1, "该版本自带的控制库 schema 版本")
	binSpec := fs.String("bin", "",
		"四程序来源 contentd=路径,nas-manager=路径,nas-helper=路径,nas-recovery=路径(逗号分隔)")
	key := fs.String("key", "", "ed25519 私钥文件(hex;upgrade-keygen 生成)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	bin := map[string]string{}
	for _, kv := range strings.Split(*binSpec, ",") {
		if kv == "" {
			continue
		}
		name, path, ok := strings.Cut(kv, "=")
		if !ok || name == "" || path == "" {
			return fmt.Errorf("nas-recovery: -bin 形状非法 %q(要 name=path)", kv)
		}
		bin[name] = path
	}
	facts, err := recovery.BuildUpgradePackage(*out, recovery.BuildUpgradeOptions{
		Version:       *version,
		SchemaVersion: *schema,
		Bin:           bin,
		KeyPath:       *key,
	})
	if err != nil {
		return err
	}
	fmt.Println("nas-recovery upgrade-build: OK")
	fmt.Printf("  package: %s\n", *out)
	fmt.Printf("  version: %s schema=v%d\n", facts.Version, facts.SchemaVersion)
	for _, f := range facts.Files {
		fmt.Printf("  file: %s (%d bytes)\n", f.Name, f.Size)
	}
	fmt.Printf("  manifest-digest(决策锚): %s\n", facts.ManifestDigest)
	fmt.Println("  分发:整个包目录 + release 公钥;安装侧 upgrade -pkg <目录> -pubkey <公钥>")
	return nil
}

// runUpgradeKeygen 铸发布签名密钥对(私钥 0600,公钥 0644;已存在拒绝)。
func runUpgradeKeygen(args []string) error {
	fs := flag.NewFlagSet("upgrade-keygen", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	priv := fs.String("priv", "", "私钥输出路径(0600)")
	pub := fs.String("pub", "", "公钥输出路径(0644)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	pubHex, err := recovery.GenerateUpgradeKeyPair(*priv, *pub)
	if err != nil {
		return err
	}
	fmt.Println("nas-recovery upgrade-keygen: OK")
	fmt.Printf("  private: %s(0600,发布签发机密;丢失=无法再签同源包)\n", *priv)
	fmt.Printf("  public:  %s(0644,分发到每台 NAS 侧 verify)\n", *pub)
	fmt.Printf("  pubkey:  %s\n", pubHex)
	return nil
}

// printUpgradePreview 打印 dry-run 预览(操作员复核面):包事实+布局+
// 库侧+迁移范围+决策锚。
func printUpgradePreview(p recovery.UpgradePreview) {
	fmt.Println("nas-recovery upgrade -preview(dry-run,零写入)")
	fmt.Printf("  package: version=%s schema=v%d files=%d\n",
		p.Facts.Version, p.Facts.SchemaVersion, len(p.Facts.Files))
	fmt.Printf("  manifest-digest(决策锚): %s\n", p.Anchor)
	fmt.Printf("  layout: root=%s pointer=%s(%s)\n",
		p.Layout.Root, p.Layout.PointerVersion, p.Layout.PointerClass)
	if p.Layout.PointerDetail != "" {
		fmt.Printf("  layout detail: %s\n", p.Layout.PointerDetail)
	}
	db := p.ControlDB
	fmt.Printf("  control-db: class=%s schema=v%d binary-schema=v%d\n", db.Class, db.SchemaVersion, db.BinaryVersion)
	if db.Detail != "" {
		fmt.Printf("  control-db detail: %s\n", db.Detail)
	}
	fmt.Printf("  schema-gate: %s\n", p.SchemaGate)
	fmt.Printf("  side-files: %v; restore-marker: %v; upgrade-marker: %v; already-current: %v\n",
		p.SideFilesPresent, p.RestoreMarkerPresent, p.UpgradeMarkerPresent, p.AlreadyCurrent)
	for _, w := range p.Warnings {
		fmt.Printf("  WARNING: %s\n", w)
	}
	fmt.Printf("  下一步:停净 nasd,复核以上事实后,带 -anchor %s -confirm 重跑执行\n", p.Anchor)
}

// printUpgradeReceipt 打印执行回执到 stdout(成功形)。
func printUpgradeReceipt(r recovery.UpgradeReceipt) {
	printUpgradeReceiptTo(os.Stdout, r)
}

// printUpgradeReceiptTo 把回执写到一个出口(成功=stdout 正文;失败=stderr
// 侧已落事实——typed 码由出口纪律统一渲染)。
func printUpgradeReceiptTo(w *os.File, r recovery.UpgradeReceipt) {
	status := "OK"
	switch {
	case r.RolledBack:
		status = "FAILED(已自动回滚)"
	case r.AlreadyCurrent:
		status = "OK(已是目标版本)"
	}
	fmt.Fprintf(w, "nas-recovery upgrade: %s\n", status)
	if r.PreviousVersion != "" || r.TargetVersion != "" {
		fmt.Fprintf(w, "  release: %s -> %s\n", r.PreviousVersion, r.TargetVersion)
	}
	if r.RestorePointPath != "" {
		fmt.Fprintf(w, "  restore-point: %s (sha256=%s…)\n", r.RestorePointPath, short(r.RestorePointDigest))
	}
	if r.PreUpgradeSchema != 0 {
		fmt.Fprintf(w, "  pre-upgrade schema: v%d\n", r.PreUpgradeSchema)
	}
	fmt.Fprintf(w, "  switched: %v; health: %v; rolled-back: %v; recovered-interrupted: %v\n",
		r.Switched, r.HealthChecked, r.RolledBack, r.RecoveredInterrupted)
	for _, n := range r.Notes {
		fmt.Fprintf(w, "  note: %s\n", n)
	}
	if r.TargetVersion != "" && !r.RolledBack {
		fmt.Fprintln(w, "  恢复点与 marker 保留为回滚锚:新版本迁移失败时 upgrade-rollback 放回;")
		fmt.Fprintln(w, "  确认新版本稳定后可删除恢复点目录(recovery/upgrade-*)。")
	}
}
