// reset.go — 配置重置的操作员入口(naslo-so9.5):失去/保留清单的
// dry-run 预览(-preview,零写入)与确认执行(-anchor + -confirm)。
// 判定与执行全部在 internal/domain/recovery 的 reset 面;本文件只做
// flag 解析与出口纪律(NX-0427:成功=stdout 正文,拒绝=rc!=0+stderr
// 带码原因)。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"naslo/internal/domain/recovery"
)

func runReset(args []string) error {
	fs := flag.NewFlagSet("reset", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "/var/lib/naslo-content",
		"contentd 数据目录（内容控制库；两进程拓扑 §1）")
	preview := fs.Bool("preview", false, "dry-run:盘点失去的引用与保留项,零写入")
	anchor := fs.String("anchor", "", "preview 输出的决策锚(活库 digest 或字面 absent)")
	confirm := fs.Bool("confirm", false, "显式确认执行(缺省拒绝,零写入)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	ctx := context.Background()
	if *preview {
		p, err := recovery.PreviewReset(ctx, *dataDir)
		if err != nil {
			return err
		}
		printResetPreview(p)
		return nil
	}
	receipt, err := recovery.Reset(ctx, recovery.ResetOptions{
		DataDir: *dataDir,
		Anchor:  *anchor,
		Confirm: *confirm,
	})
	if err != nil {
		return err
	}
	printResetReceipt(receipt)
	return nil
}

// printResetPreview 打印 dry-run 预览(操作员复核面):失去的引用与
// 保留项两清单 + 决策锚(architecture.md §13「先预览失去的引用及保留
// 项,保留空间数据,不触发格式化、目录清理或外部配置重写」)。
func printResetPreview(p recovery.ResetPreview) {
	fmt.Println("nas-recovery reset -preview(dry-run,零写入)")
	fmt.Printf("  control-db: class=%s schema=v%d\n", p.DB.Class, p.DB.SchemaVersion)
	if p.DB.Detail != "" {
		fmt.Printf("  control-db detail: %s\n", p.DB.Detail)
	}
	fmt.Printf("  anchor(决策锚): %s\n", p.Anchor)
	fmt.Println("  将失去(随控制库清空;旧世界保留为产物):")
	for _, lr := range p.Lost {
		if lr.Detail != "" {
			fmt.Printf("    - %s: 不可盘点(%s)\n", lr.Family, lr.Detail)
			continue
		}
		fmt.Printf("    - %s: %d\n", lr.Family, lr.Count)
	}
	for _, r := range p.Resources {
		fmt.Printf("      · %s %s %s\n", r.Kind, r.ID, r.Name)
	}
	fmt.Printf("    - 管理员与全部凭据/登录会话(会话是库内行);API token 与\n      objectToken 旧签名一并失效\n")
	fmt.Println("  将保留(零触碰):")
	for _, f := range p.Retained {
		state := "absent"
		if f.Present {
			state = fmt.Sprintf("present %d bytes", f.Size)
		}
		fmt.Printf("    + %s(%s): %s\n", f.Name, f.Role, state)
	}
	fmt.Println("    + 数据目录之外的一切:fstab、systemd 单元、provider 外部配置")
	fmt.Println("      ——本面只收 data-dir 一个路径,结构上不可达")
	for _, w := range p.Warnings {
		fmt.Printf("  WARNING: %s\n", w)
	}
	fmt.Printf("  下一步:复核以上事实后,带 -anchor %s -confirm 重跑执行;\n", p.Anchor)
	fmt.Println("  重置后需经首装向导建立新管理员凭据方可继续")
}

// printResetReceipt 打印执行回执(换出清单+产物目录+写后必观察结论)。
func printResetReceipt(r recovery.ResetReceipt) {
	fmt.Println("nas-recovery reset: OK")
	fmt.Printf("  artifact-dir: %s\n", r.ArtifactDir)
	for _, m := range r.Moved {
		fmt.Printf("  moved: %s\n", m)
	}
	if r.DBIncarnation != "" || r.SchemaVersion != 0 {
		fmt.Printf("  old world: schema=v%d incarnation=%s\n", r.SchemaVersion, r.DBIncarnation)
	}
	fmt.Printf("  retained: %s\n", commaJoin(r.RetainedPresent))
	for _, n := range r.Notes {
		fmt.Printf("  note: %s\n", n)
	}
	fmt.Println("  控制面已退回从未首装:下次 contentd 启动将铸造新的一次性 bootstrap")
	fmt.Println("  令牌(principals.json),需经首装向导建立新管理员凭据方可继续。")
	fmt.Println("  旧世界完整保留在产物目录(可指认,不删除)。")
}

// commaJoin 是回执打印的列表连接(组合根不引 strings 只为这一处)。
func commaJoin(list []string) string {
	out := ""
	for i, s := range list {
		if i > 0 {
			out += ", "
		}
		out += s
	}
	return out
}
