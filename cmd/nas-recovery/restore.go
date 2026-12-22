// restore.go — 数据库/配置恢复的 CLI 面(票面第 3 件)。dry-run 预览
// (-preview)与实际替库(-confirm + -anchor)分立;出口纪律:成功=
// stdout 回执,拒绝=rc!=0+stderr。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"naslo/internal/domain/recovery"
	"naslo/internal/errs"
)

func runRestore(args []string, deps dependencies) error {
	fs := flag.NewFlagSet("restore", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "/var/lib/naslo-content", "目标数据目录")
	archive := fs.String("archive", "", "配置归档(配置导出的 age 加密 tar)")
	identity := fs.String("identity", "", "age 身份文件")
	preview := fs.Bool("preview", false, "dry-run:验证归档+盘点目标+两臂差异,零写入")
	anchor := fs.String("anchor", "", "preview 输出的 manifest digest(决策锚)")
	confirm := fs.Bool("confirm", false, "显式确认替库")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	if *archive == "" || *identity == "" {
		return errs.E(errs.CodeSchemaInvalid,
			"restore requires -archive and -identity (先 -preview 复核,再 -anchor + -confirm 替库)")
	}
	ctx := context.Background()
	if *preview {
		p, err := recovery.PreviewRestore(ctx, deps.Vault, *dataDir, *archive, *identity)
		if err != nil {
			return err
		}
		printPreview(p)
		return nil
	}
	receipt, err := recovery.RestoreOffline(ctx, recovery.RestoreOptions{
		DataDir:      *dataDir,
		ArchivePath:  *archive,
		IdentityPath: *identity,
		Anchor:       *anchor,
		Confirm:      *confirm,
		Vault:        deps.Vault,
	})
	if err != nil {
		return err
	}
	printRestoreReceipt(receipt)
	return nil
}

// printPreview 打印 dry-run 预览(操作员复核面;manifest digest 即决策锚)。
func printPreview(p recovery.RestorePreview) {
	fmt.Println("nas-recovery restore -preview(dry-run,零写入)")
	fmt.Printf("  archive: schema=v%d incarnation=%s created=%s\n",
		p.Facts.SchemaVersion, p.Facts.DBIncarnation, p.Facts.CreatedAt)
	fmt.Printf("  snapshot: %d bytes digest=%s\n", p.Facts.SnapshotBytes, p.Facts.SnapshotDigest)
	fmt.Printf("  manifest-digest(决策锚): %s\n", p.Facts.ManifestDigest)
	fmt.Printf("  target: %s class=%s\n", "control-db", p.TargetClass)
	if p.TargetDetail != "" {
		fmt.Printf("  target detail: %s\n", p.TargetDetail)
	}
	fmt.Printf("  resources in export: %d (space/share/app/backup-task)\n", len(p.Exported))
	if p.TargetDiffDone {
		fmt.Printf("  diff: only-in-export=%d only-in-target=%d(未匹配项保持未匹配,不执行后端变更)\n",
			len(p.OnlyInExport), len(p.OnlyInTarget))
		for _, r := range p.OnlyInExport {
			fmt.Printf("    + %s %s %s\n", r.Kind, r.ID, r.Name)
		}
		for _, r := range p.OnlyInTarget {
			fmt.Printf("    - %s %s %s\n", r.Kind, r.ID, r.Name)
		}
	}
	fmt.Printf("  active sessions in target: %v(替库后旧会话整体作废;操作员需重新登录)\n", p.SessionsPresent)
	fmt.Printf("  下一步:复核以上事实后,带 -anchor %s -confirm 重跑\n", p.Facts.ManifestDigest)
}

func printRestoreReceipt(r recovery.RestoreReceipt) {
	fmt.Println("nas-recovery restore: OK")
	fmt.Printf("  db-incarnation: %s\n", r.DBIncarnation)
	fmt.Printf("  schema-version: %d\n", r.SchemaVersion)
	fmt.Printf("  snapshot-digest: %s\n", r.SnapshotDigest)
	fmt.Printf("  rollback-artifact: %s\n", r.RollbackArtifact)
	// 会话事实(naslo-avp:会话在控制库内):sessionsRevoked 是替库前
	// 活库可证明的 ACTIVE 会话数;候选库自带的 ACTIVE 行已在晋升前整体
	// 撤销(§13,恢复不复活旧登录)。措辞如实:0 也是如实(库缺席或本
	// 就无会话),不虚报也不隐瞒。
	fmt.Printf("  sessions revoked: %d(旧会话已全部作废;操作员需重新登录)\n", r.SessionsRevoked)
	if r.RecoveredInterrupted {
		fmt.Println("  recovered: 完成了一次中断的替库(marker 分类续跑)")
	}
	fmt.Println("  注意:秘密材料密封在数据目录的 secret-master.key 下;归档世界")
	fmt.Println("  的 secret_blobs 只有在原主密钥仍在位时才可开封。")
}
