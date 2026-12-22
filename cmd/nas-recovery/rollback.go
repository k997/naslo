// rollback.go — 平文件回滚的 CLI 面(替库留下的 .pre-restore 产物放回)。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"naslo/internal/domain/recovery"
)

func runRollback(args []string) error {
	fs := flag.NewFlagSet("rollback", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "/var/lib/naslo-content", "目标数据目录")
	confirm := fs.Bool("confirm", false, "显式确认回滚")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	receipt, err := recovery.RollbackOffline(context.Background(), recovery.RollbackOptions{
		DataDir: *dataDir,
		Confirm: *confirm,
	})
	if err != nil {
		return err
	}
	if receipt.AlreadyRolledBack {
		fmt.Println("nas-recovery rollback: 已回滚(幂等重跑,无文件被搬运)")
	} else {
		fmt.Println("nas-recovery rollback: OK")
	}
	fmt.Printf("  db-incarnation: %s\n", receipt.DBIncarnation)
	fmt.Printf("  schema-version: %d\n", receipt.SchemaVersion)
	fmt.Printf("  discarded-artifact: %s(被置换下的恢复世界,可指认)\n", receipt.DiscardedArtifact)
	return nil
}
