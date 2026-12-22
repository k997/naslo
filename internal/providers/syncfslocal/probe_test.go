//go:build linux

package syncfslocal

// probe_test.go — 存在性探针的语义钉测(naslo-08ceh②):Probe 以
// Fstatat(AT_SYMLINK_NOFOLLOW) 回答源端 rel 的可映射性,零数据流、零
// 打开。三态:nil = 常规文件在场;ErrSourceAbsent = 可证缺席;非常规
// 对象(链接/fifo)与不可达按 typed 拒绝——绝不是缺席证据。
//
// 「零打开」的确定性证据:对 fifo 的探针即刻 typed 拒绝(修前消费面走
// Read——openLeaf 打开后再复验类型;两者词形一致,但探针从不进入打开
// 路径,本钉以词形与缺席划界为准)。

import (
	"context"
	"errors"
	"os"
	"path/filepath"
	"testing"

	"golang.org/x/sys/unix"

	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
)

func TestProbeAnswersPresenceTriState(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	src := f.boundRoot("probe-src", dir)
	ctx := context.Background()

	// 常规文件在场:nil。
	if err := os.WriteFile(filepath.Join(dir, "here.txt"), []byte("bytes"), 0o600); err != nil {
		t.Fatal(err)
	}
	if err := f.tr.Probe(ctx, src, "here.txt"); err != nil {
		t.Fatalf("probe of a present regular file must answer nil, got %v", err)
	}

	// 路径缺席:ErrSourceAbsent。
	if err := f.tr.Probe(ctx, src, "gone.txt"); !errors.Is(err, domainsync.ErrSourceAbsent) {
		t.Fatalf("probe of an absent path must be typed ErrSourceAbsent, got %v", err)
	}

	// 父目录缺席:同为可证缺席(与 Read 的缺席划界同形)。
	if err := f.tr.Probe(ctx, src, "no-such-dir/leaf.txt"); !errors.Is(err, domainsync.ErrSourceAbsent) {
		t.Fatalf("probe under an absent parent must be typed ErrSourceAbsent, got %v", err)
	}
}

func TestProbeRefusesNonRegularObjects(t *testing.T) {
	f := newFixture(t)
	dir := t.TempDir()
	src := f.boundRoot("probe-nonreg", dir)
	ctx := context.Background()

	// 符号链接:链接不映射(typed UNSUPPORTED,SYMLINK 词形)。
	if err := os.Symlink(filepath.Join(dir, "elsewhere"), filepath.Join(dir, "link.txt")); err != nil {
		t.Fatal(err)
	}
	err := f.tr.Probe(ctx, src, "link.txt")
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("probe of a symlink must be typed UNSUPPORTED, got %v", err)
	}

	// fifo:非常规对象(typed UNSUPPORTED,NON_REGULAR 词形)。
	if err := unix.Mkfifo(filepath.Join(dir, "pipe.fifo"), 0o600); err != nil {
		t.Fatal(err)
	}
	err = f.tr.Probe(ctx, src, "pipe.fifo")
	if !errs.Is(err, errs.CodeUnsupported) {
		t.Fatalf("probe of a fifo must be typed UNSUPPORTED, got %v", err)
	}
	if e, ok := err.(*errs.Error); !ok || e.Details["reason"] != "NON_REGULAR" {
		t.Fatalf("fifo refusal must carry the NON_REGULAR reason, got %v", err)
	}
}
