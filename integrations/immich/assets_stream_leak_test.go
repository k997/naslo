package immich

// assets_stream_leak_test.go — naslo-zsiw 钉测:UploadAssetStream 的请求
// 构建失败路径不得泄漏写侧 goroutine(2026-10-08 全仓审查)。
//
// 注入缝:ctx=nil。NewRequestWithContext 对 nil Context 返回错误,而这
// 是该调用形状下唯一可达的构建失败面——方法是常量,URL 已过 probeBase
// 准入。观测:runtime.Stack 全量转储扫写侧闭包帧。go 语句创建的
// goroutine 自创建起(尚未调度也算)即以入口帧出现在栈转储里,泄漏者
// 永阻塞在无 reader 的 io.Pipe 写上、永不退出,所以函数同步返回后的单
// 次扫描在红绿两侧都确定成立,不靠 sleep/轮询:红=闭包帧在场,绿=该
// 路径根本不启动 goroutine、闭包帧自始缺席。

import (
	"runtime"
	"strings"
	"testing"
)

func TestUploadAssetStreamBuildFailureDoesNotLeakWriter(t *testing.T) {
	// ctx=nil:验证前置全过(bearer/filename/时间戳/src 齐备、base 可
	// 解析),失败必须恰好落在请求构建这一步。
	_, err := UploadAssetStream(nil, nil, "http://127.0.0.1:1", "tok",
		UploadMeta{Filename: "leak.bin", FileCreatedAt: "2026-10-09T00:00:00Z",
			FileModifiedAt: "2026-10-09T00:00:00Z"},
		"", "", strings.NewReader("payload"))
	if err == nil || !strings.Contains(err.Error(), "not buildable") {
		t.Fatalf("build failure not surfaced as the pinned typed error: %v", err)
	}

	buf := make([]byte, 1<<20)
	n := runtime.Stack(buf, true)
	if n == len(buf) {
		t.Fatal("goroutine dump truncated; leak observation unreliable")
	}
	dump := string(buf[:n])
	// 正向对照:转储机制本身可见本测试的帧,扫描不可静默失明。
	if !strings.Contains(dump, "TestUploadAssetStreamBuildFailureDoesNotLeakWriter") {
		t.Fatal("goroutine dump missing the test's own frame; scan mechanism broken")
	}
	if strings.Contains(dump, "UploadAssetStream.func") {
		t.Fatal("writer goroutine alive after request-build failure: leaked blocked on io.Pipe write, holding src")
	}
}
