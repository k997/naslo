// diagnose.go — 诊断/日志导出的操作员入口(naslo-i3gp):收集/脱敏/出站
// 门全部在 internal/domain/recovery 的 diagnose 面(复用 internal/support
// 的机器);本文件只做 flag 解析与出口纪律(NX-0427)。
package main

import (
	"context"
	"flag"
	"fmt"
	"os"

	"naslo/internal/domain/recovery"
	"naslo/internal/support"
)

func runDiagnose(args []string) error {
	fs := flag.NewFlagSet("diagnose", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "/var/lib/naslo-content", "数据目录")
	out := fs.String("out", "", "产物路径(缺省 <data-dir>/recovery/diagnostic-<时间戳>.json)")
	level := fs.String("level", string(support.LevelBasic), "脱敏档位:basic(缺省)|admin")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	rc, err := recovery.Diagnose(context.Background(), recovery.DiagnoseOptions{
		DataDir: *dataDir,
		OutPath: *out,
		Level:   support.Level(*level),
		Version: version,
	})
	if err != nil {
		return err
	}
	printDiagnoseReceipt(rc)
	return nil
}

// printDiagnoseReceipt 打印导出回执:产物路径、字节/摘要、脱敏档位与
// 来源闭集(闭集原样列出——包里能有什么,答案先亮给操作员)。
func printDiagnoseReceipt(rc recovery.DiagnoseReceipt) {
	fmt.Println("nas-recovery diagnose: OK")
	fmt.Printf("  artifact: %s\n", rc.Path)
	fmt.Printf("  bytes: %d  sha256: %s  level: %s\n", rc.Bytes, rc.SHA256, rc.Level)
	fmt.Printf("  sources(闭集): %s\n", commaJoin(rc.Sources))
	fmt.Println("  产物是带出去的:敏感清单(凭据材料/观察令牌/文件路径与文件名)")
	fmt.Println("  已在出站门执法;请勿在发送前手工往包里加内容。")
}
