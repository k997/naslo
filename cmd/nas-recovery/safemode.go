// safemode.go — 安全模式的操作员入口(naslo-i3gp):进入/退出/状态。
// 判定与执行在 internal/domain/recovery 的 safemode 面;本文件只做
// flag 解析、缝的装配(AppsFor 工厂)与出口纪律(NX-0427)。
//
// 语义(架构 §13 :514,保守裁决钉明):进入显式(-confirm)、退出显式
// (-confirm)、永不自动退出——模式存续以数据目录的 recovery/safe-mode
// .json 为唯一事实,重启后仍在;退出不重启任何应用。
package main

import (
	"context"
	"errors"
	"flag"
	"fmt"
	"os"

	"naslo/internal/domain/recovery"
)

func runSafeMode(args []string, deps dependencies) error {
	fs := flag.NewFlagSet("safe-mode", flag.ContinueOnError)
	fs.SetOutput(os.Stderr)
	dataDir := fs.String("data-dir", "/var/lib/naslo-content",
		"contentd 数据目录（内容控制库；两进程拓扑 §1）")
	enter := fs.Bool("enter", false, "进入安全模式(停止有权管理的实例并禁其自启)")
	exit := fs.Bool("exit", false, "退出安全模式(只解除模式,不重启任何应用)")
	confirm := fs.Bool("confirm", false, "显式确认(进入与退出都必填)")
	reason := fs.String("reason", "", "进入缘由(入 marker)")
	if err := fs.Parse(args); err != nil {
		return err
	}
	if err := errsValidate(); err != nil {
		return err
	}
	if *enter && *exit {
		return fmt.Errorf("safe-mode: -enter 与 -exit 互斥")
	}
	ctx := context.Background()
	switch {
	case *exit:
		prev, err := recovery.ExitSafeMode(ctx, *dataDir, recovery.SafeModeExitOptions{Confirm: *confirm})
		if err != nil {
			return err
		}
		printSafeModeExit(prev)
		return nil
	case *enter:
		if deps.AppsFor == nil {
			return errors.New("safe-mode: the app quiesce seam is not wired (assembly bug)")
		}
		apps, err := deps.AppsFor(*dataDir)
		if err != nil {
			return err
		}
		st, err := recovery.EnterSafeMode(ctx, *dataDir, recovery.SafeModeOptions{
			Confirm: *confirm, Reason: *reason, Apps: apps,
		})
		if err != nil {
			return err
		}
		printSafeModeState(st)
		return nil
	default:
		st, err := recovery.LoadSafeMode(*dataDir)
		if err != nil {
			return err
		}
		if st == nil {
			fmt.Println("safe mode: inactive(进入:safe-mode -enter -confirm;退出显式,永不自动退出)")
			return nil
		}
		printSafeModeState(*st)
		return nil
	}
}

// printSafeModeState 打印模式状态与逐应用事实(诚实呈现:External 的
// 自主自启永远带出「未被禁用」一行,不冒充)。
func printSafeModeState(st recovery.SafeModeState) {
	fmt.Printf("safe mode active(自 %s;进入显式、退出显式、永不自动退出)\n", st.EnteredAt)
	if st.Reason != "" {
		fmt.Printf("  reason: %s\n", st.Reason)
	}
	for _, f := range st.Apps {
		switch {
		case f.AutostartPrevented && f.Stopped:
			fmt.Printf("  %s %s [%s]: stopped; autostart prevented(NAS 管理应用:停机+禁自启)\n",
				f.Kind, f.Name, f.Outcome)
		case f.AutonomousStartRemains:
			fmt.Printf("  %s %s [%s]: stopped=%v; autonomous start remains NOT disabled(External App 自主自启未被禁用——诚实呈现)\n",
				f.Kind, f.Name, f.Outcome, f.Stopped)
		case f.Outcome == recovery.AppStopWithheld:
			fmt.Printf("  %s %s [%s]: withheld(%s)\n", f.Kind, f.Name, f.Outcome, f.Detail)
		default:
			fmt.Printf("  %s %s [%s]: NOT stopped(%s)\n", f.Kind, f.Name, f.Outcome, f.Detail)
		}
	}
	fmt.Println("  模式期间:业务进程开机路径在自动启动任何 NAS 管理应用前必须先读本模式")
	fmt.Println("  (recovery/safe-mode.json);恢复域自身不会启动任何应用。")
}

func printSafeModeExit(prev recovery.SafeModeState) {
	fmt.Printf("safe mode exited(此前自 %s;应用不会自动重启,恢复启动是显式的用户动作)\n", prev.EnteredAt)
}
