// cleanup.go — 卸载资源清理的操作员入口(naslo-so9.4):NAS 创建资源的
// 逐项盘点(dry-run,零写入)与确认执行(-confirm)。判定与执行全部在
// internal/domain/recovery 的 cleanup 面;本文件只做 flag 解析、出口
// 纪律(NX-0427:成功=stdout 正文,拒绝=rc!=0+stderr 带码原因)。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"naslo/internal/domain/recovery"
)

// runCleanup 盘点并(经 -confirm)执行;缺省 dry-run。fstab/data-dir
// 可覆盖(打包/演练进假根,与 check 的 -bin-dir/-unit-dir 同一姿态)。
func runCleanup(args []string) error {
	fs := flag.NewFlagSet("cleanup", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	fstabPath := fs.String("fstab", "/etc/fstab", "fstab 文件路径")
	dataDir := fs.String("data-dir", "/var/lib/naslo-manager",
		"nas-manager 数据目录（mount_records 台账与 apps 布局所在；两进程拓扑 §1.1）")
	confirm := fs.Bool("confirm", false, "显式确认执行(缺省 dry-run,零写入)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	plan, err := recovery.PlanCleanup(context.Background(), *dataDir, *fstabPath)
	if err != nil {
		return err
	}
	printCleanupPlan(plan)
	if !*confirm {
		return nil
	}
	receipt, err := recovery.ApplyCleanup(context.Background(), plan)
	if err != nil {
		return err
	}
	printCleanupReceipt(receipt)
	return nil
}

func printCleanupPlan(plan recovery.CleanupPlan) {
	fmt.Printf("cleanup: fstab=%s data-dir=%s (control-db: %s)\n", plan.FSTabPath, plan.DataDir, plan.DBClass)
	for _, w := range plan.Warnings {
		fmt.Printf("  WARNING: %s\n", w)
	}
	for _, it := range plan.Items {
		switch it.Kind {
		case recovery.KindFstabEntry:
			fmt.Printf("  [%s] fstab %s -> %s — %s\n", it.Status, it.Device, it.MountPoint, it.Detail)
		default:
			fmt.Printf("  [%s] %s %s — %s\n", it.Status, it.Kind, it.Path, it.Detail)
		}
	}
	counts := map[recovery.CleanupStatus]int{}
	for _, it := range plan.Items {
		counts[it.Status]++
	}
	fmt.Printf("== CLEANUP PLAN: remove=%d retained=%d no-effect=%d inventory-only=%d ==\n",
		counts[recovery.CleanupRemove], counts[recovery.CleanupRetained],
		counts[recovery.CleanupNoEffect], counts[recovery.CleanupInventoryOnly])
	if planHasRemovable(plan) {
		fmt.Println("以上 CLEANUP 项仅盘点未执行;显式确认加 -confirm(外部条目与用户数据永不触碰)")
	}
}

func printCleanupReceipt(receipt recovery.CleanupReceipt) {
	if receipt.FSTabBackup != "" {
		fmt.Printf("  pre-cleanup fstab backup: %s\n", receipt.FSTabBackup)
	}
	if receipt.FSTabEntries == 0 && receipt.Backups == 0 {
		fmt.Print("== CLEANUP DONE: nothing to do ==\n")
		return
	}
	fmt.Printf("== CLEANUP DONE: fstab-entries=%d backups=%d ==\n", receipt.FSTabEntries, receipt.Backups)
}

func planHasRemovable(plan recovery.CleanupPlan) bool {
	for _, it := range plan.Items {
		if it.Status == recovery.CleanupRemove {
			return true
		}
	}
	return false
}
