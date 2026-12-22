package main

// appnet.go — e2e harness 的 appnet 隔离腿装配(naslo-b6o;cmd/nasd
// registerAndSealCommandClasses 的同款接线,appnet doc 声明的「生产装配
// 与 harness 同批」)。harness 当前没有 apps.Runtime 装配(生产同欠,
// 激活条件与 ensure 缝的形状见 cmd/nasd/wiring.go apps catalog 面的挂点
// 注释)——本文件只保证 harness 进程与生产同批持有编译期命令类:引擎
// 三事实(podman 在 PATH、非 root 会话、nft 探测可得)齐备则注册+显式
// Seal,缺任一 = 诚实缺席(使用时 typed EXEC_CLASS_UNREGISTERED →
// appnet.Ensure → DEPENDENCY_BLOCKED 拒启)。

import (
	"fmt"
	"os"
	"os/exec"
	"sync"

	"naslo/internal/executil"
	"naslo/internal/platform/appnet"
)

// appnetClassOnce 钉住注册+Seal 的进程级一次性(编译期注册表不是装配
// 实例的;测试进程多次 newHarness 不得重复注册/Seal 后注册)。
var appnetClassOnce sync.Once

func registerAppnetIsolationClass() {
	appnetClassOnce.Do(func() {
		podmanBin, err := exec.LookPath("podman")
		if err == nil && os.Getuid() > 0 {
			if _, rerr := appnet.RegisterExecClass(podmanBin, fmt.Sprintf("/run/user/%d", os.Getuid()), ""); rerr != nil {
				// 装配事实畸形是编程错误(路径全部由本函数构造),与
				// executil.Register 同姿态:第一次运行即炸,不静默漂移。
				panic(fmt.Sprintf("nasd-e2e: appnet isolation class registration: %v", rerr))
			}
		}
		// 显式 Seal(cmd/nasd 同款):类集合冻结成启动事实,迟到注册立即
		// panic;引擎事实缺席的诚实缺席臂同样被封进这个事实。
		executil.Seal()
	})
}
