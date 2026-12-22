// check.go — 安装检查+数据目录权威态盘点(naslo-so9.1 票面第 1 件
// 「检查安装:库存在性分类」;恢复前 dry-run 盘点的操作员入口)。
package main

import (
	"flag"
	"fmt"
	"os"
	"path/filepath"

	"naslo/internal/domain/recovery"
)

// installPaths 是安装面探测路径(可被 flag 覆盖——打包/演练进假根)。
type installPaths struct {
	BinDir  string
	UnitDir string
}

// runCheck 盘点并打印报告;成功=stdout 正文 rc=0,数据目录不可达=typed
// 拒绝 rc!=0。零写入。
func runCheck(args []string) error {
	fs := flag.NewFlagSet("check", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	binDir := fs.String("bin-dir", "/usr/local/bin", "四程序所在目录")
	unitDir := fs.String("unit-dir", "/etc/systemd/system", "systemd 单元目录")
	dataDir := fs.String("data-dir", "/var/lib/naslo-content",
		"contentd 数据目录（内容控制库 naslo.db 所在；两进程拓扑 §1）")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	inv, err := recovery.Inventory(*dataDir)
	if err != nil {
		return fmt.Errorf("盘点数据目录: %w", err)
	}
	printInstallCheck(installPaths{BinDir: *binDir, UnitDir: *unitDir})
	printInventory(inv)
	return nil
}

// installBinNames / installUnitNames 是部署拓扑事实的盘点清单(两进程
// 形态,naslo-mht4):contentd + nas-manager 两个业务进程、helper、
// recovery——与 scripts/install.sh 的 BIN_NAMES/UNIT_NAMES 及
// recovery.UpgradePayloadNames 同一份台账。
var installBinNames = []string{"contentd", "nas-manager", "nas-helper", "nas-recovery"}

// printInstallCheck 报告四程序与四单元的在场事实(读文件系统,不调
// systemctl——救援环境里 systemd 未必在跑;enable 结构性保证以单元文件
// 无 [Install] 段核对)。
func printInstallCheck(paths installPaths) {
	fmt.Println("install:")
	for _, name := range installBinNames {
		p := filepath.Join(paths.BinDir, name)
		if info, err := os.Stat(p); err == nil && info.Mode().IsRegular() {
			fmt.Printf("  bin %s: present %s (%s)\n", name, p, info.Mode())
		} else {
			fmt.Printf("  bin %s: absent %s\n", name, p)
		}
	}
	for _, name := range installBinNames {
		p := filepath.Join(paths.UnitDir, name+".service")
		raw, err := os.ReadFile(p)
		switch {
		case err != nil:
			fmt.Printf("  unit %s: absent %s\n", name+".service", p)
		case name == "nas-recovery" && !hasInstallSection(raw):
			fmt.Printf("  unit %s: present %s (oneshot; 无 [Install] 段——结构性不可 enable)\n", name+".service", p)
		default:
			fmt.Printf("  unit %s: present %s\n", name+".service", p)
		}
	}
}

// hasInstallSection 核对单元文件是否带 [Install] 段(nas-recovery 单元
// 刻意没有;被加上了=安装面被改动,如实报告)。
func hasInstallSection(unit []byte) bool {
	for _, line := range splitLines(string(unit)) {
		if line == "[Install]" {
			return true
		}
	}
	return false
}

func splitLines(s string) []string {
	var out []string
	start := 0
	for i := 0; i < len(s); i++ {
		if s[i] == '\n' {
			out = append(out, trimCR(s[start:i]))
			start = i + 1
		}
	}
	if start < len(s) {
		out = append(out, trimCR(s[start:]))
	}
	return out
}

func trimCR(s string) string {
	if len(s) > 0 && s[len(s)-1] == '\r' {
		return s[:len(s)-1]
	}
	return s
}

// printInventory 报告数据目录权威态:控制库分类先行,成员逐一如实。
func printInventory(inv recovery.Report) {
	fmt.Printf("data-dir: %s (%s)\n", inv.DataDir, inv.DataDirMode)
	db := inv.DB
	fmt.Printf("  control-db: %s", db.Class)
	if db.SchemaVersion != 0 || db.Incarnation != "" {
		fmt.Printf(" schema=v%d incarnation=%s", db.SchemaVersion, short(db.Incarnation))
	}
	fmt.Printf(" binary-schema=v%d\n", db.BinaryVersion)
	if db.Detail != "" {
		fmt.Printf("  control-db detail: %s\n", db.Detail)
	}
	if db.Integrity != "" {
		fmt.Printf("  control-db integrity: %s; foreign-keys: %s\n", db.Integrity, db.ForeignKeys)
	}
	for _, f := range inv.Files {
		state := "absent"
		if f.Present {
			state = fmt.Sprintf("present %d bytes %s", f.Size, f.Mode)
		}
		fmt.Printf("  %s %s: %s — %s(%s)\n", f.Kind, f.Name, state, f.Note, f.Role)
	}
}

func short(s string) string {
	if len(s) > 12 {
		return s[:12] + "…"
	}
	return s
}
