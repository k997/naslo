package mdadm

// NewEffectsVia 的通道钉测(naslo-tr4p):创建效应与 --detail 收据读回两
// 腿都必须经注入的受控通道——mdadm 对非 root 连只读检视都确定性拒绝
// ("must be super-user",doc.go 实测),读回腿漏回进程内 executil 会让收
// 据在生产身份下必 OBSERVATION_STALE。节点选点(/proc/mdstat + /dev)零
// 特权,保留进程内直读(不经通道)是既有装配事实。

import (
	"context"
	"io/fs"
	"os"
	"testing"

	"naslo/internal/executil"
)

// viaChannel 把既有 effectFixture 的 runner 适配成 EffectChannel(签名同
// 形;记录类呼叫序列)。
type viaChannel struct {
	f       *effectFixture
	classes []string
}

func (c *viaChannel) RunClass(ctx context.Context, class string, args []string) (executil.Result, error) {
	c.classes = append(c.classes, class)
	return c.f.runner(ctx, class, args)
}

func TestNewEffectsViaRoutesCreateAndDetailThroughChannel(t *testing.T) {
	f := newCreateFixture(t)
	ch := &viaChannel{f: f}
	e := NewEffectsVia(ch)
	// 节点选点两源是进程内零特权直读(不经通道):注入既有替身事实。
	f2 := newCreateFixture(t)
	e.mdstat = ReaderFunc(func(context.Context) (string, error) { return f2.mdstatRaw, nil })
	e.devNodes = func() ([]os.DirEntry, error) {
		out := make([]os.DirEntry, 0, len(f2.devNames))
		for _, n := range f2.devNames {
			out = append(out, fakeDirEntry{name: n})
		}
		return out, nil
	}
	e.resolveMember = func(ref string) (string, error) {
		mm, ok := f2.resolve[ref]
		if !ok {
			return "", fs.ErrNotExist
		}
		return mm, nil
	}
	receipt, err := e.CreateRedundant(context.Background(), reqRaid1())
	if err != nil {
		t.Fatalf("CreateRedundant: %v", err)
	}
	if receipt.BackendIdentity != "4da886f9:7b153b10:161612e9:d8c0f6eb" {
		t.Fatalf("identity = %q, want the --detail ARRAY UUID settled via the channel read-back", receipt.BackendIdentity)
	}
	if len(ch.classes) != 2 || ch.classes[0] != ClassCreate || ch.classes[1] != ClassDetailRead {
		t.Fatalf("channel calls = %v, want [%s %s] in order (创建效应+收据读回同通道)", ch.classes, ClassCreate, ClassDetailRead)
	}
}
