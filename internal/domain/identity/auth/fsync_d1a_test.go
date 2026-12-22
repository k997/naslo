package auth

// d1a #1 持久性钉测(naslo-avp 后的残余文件持久路径):本包剩下的
// durable write 路径只有文件窗——Bootstrap 的 O_EXCL 创建、认领与回滚的
// persistLocked(atomic rename)。每条都必须 fsync 文件内容所在的目录条
// 目:文件数据 fsync 只保证内容落盘;目录条目 fsync 才保证"这个文件名
// 存在"这件事落电后仍在(掉电后 rename/create 可整体蒸发)。
// DB 路径(凭据/会话/TOTP)的持久性归 sqlite(WAL+FULL),不在本缝重复钉。
// seam = 包级 var syncDir(见 store.go):测试记录调用,真实 fsync
// 照常执行(seam 观察不跳过)。

import (
	"context"
	"os"
	"path/filepath"
	"testing"
	"time"
)

func TestDurableWritesFsyncContainingDirectory(t *testing.T) {
	var calls []string
	orig := syncDir
	syncDir = func(path string) error {
		calls = append(calls, path)
		return orig(path)
	}
	t.Cleanup(func() { syncDir = orig })

	// (1) Bootstrap 首建 principals 文件:目录条目必须钉住——首装时
	// 该文件是 admin 凭据的唯一副本。
	dir := t.TempDir()
	db := openTestControlDB(t)
	mk := mustMasterKey(t)
	s, err := Bootstrap(dir, db, mk)
	if err != nil {
		t.Fatalf("Bootstrap: %v", err)
	}
	if len(calls) != 1 || calls[0] != filepath.Join(dir, PrincipalsFileName) {
		t.Fatalf("Bootstrap fsync calls = %v, want exactly one on the new store file", calls)
	}

	// (2) 认领的文件半边(persist 提交点):rename 之后必须目录 fsync。
	// 认领整单完成(文件+DB),随后回滚又是一次文件 persist。
	now := time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC)
	token := s.AdminToken()
	if _, _, ok := s.ClaimBootstrapWithPassword(context.Background(), token, testPassword, now); !ok {
		t.Fatal("claim failed")
	}
	if len(calls) != 2 || calls[1] != s.path {
		t.Fatalf("claim persist fsync calls = %v, want a second one on the store path", calls)
	}

	// (3) 回滚的文件半边(补偿的持久化)。
	if ok, rbErr := s.RollbackBootstrapClaim(token); !ok || rbErr != nil {
		t.Fatalf("RollbackBootstrapClaim = %v, %v", ok, rbErr)
	}
	if len(calls) != 3 || calls[2] != s.path {
		t.Fatalf("rollback persist fsync calls = %v, want a third one on the store path", calls)
	}

	// 写后必观察:seam 未吞真实 fsync——文件落盘了。
	if _, err := os.Stat(s.path); err != nil {
		t.Fatalf("store file missing after seam-wrapped persist: %v", err)
	}
}
