package instance

// configversion_durable_test.go — 纪元持久底线的域面钉测(naslo-tper):
// 装配带 EpochLedger 时,重启后纪元从底线续起绝不归 1,同指纹折叠跨重
// 启成立;发布落账先于内存,落账失败 = 发布未发生(进程内状态不动,
// 绝不出现「内存已发布、持久还停在上次」的半个事实)。

import (
	"context"
	"errors"
	"sync"
	"testing"

	"naslo/internal/errs"
)

// fakeEpochLedger 是可编程持久底线:内存映射承载 (uid → 版本),按需回
// 落账失败。
type fakeEpochLedger struct {
	mu    sync.Mutex
	rows  map[string]ConfigVersion
	fail  error
	saved []ConfigVersion
}

func (l *fakeEpochLedger) LoadInstanceConfigVersions(context.Context) (map[string]ConfigVersion, error) {
	if l.fail != nil {
		return nil, l.fail
	}
	out := make(map[string]ConfigVersion, len(l.rows))
	for k, v := range l.rows {
		out[k] = v
	}
	return out, nil
}

func (l *fakeEpochLedger) AdvanceInstanceConfigVersion(_ context.Context, uid, fingerprint string, epoch uint64) error {
	if l.fail != nil {
		return l.fail
	}
	l.mu.Lock()
	defer l.mu.Unlock()
	if cur, ok := l.rows[uid]; ok && epoch <= cur.Epoch {
		return errs.E(errs.CodeInternal, "fake ledger: non-advancing epoch")
	}
	v := ConfigVersion{Epoch: epoch, Fingerprint: fingerprint}
	l.rows[uid] = v
	l.saved = append(l.saved, v)
	return nil
}

// TestDurableEpochResumesFromFloorAfterRestart — 重启形状:新进程的协调
// 面从持久底线装载;同指纹再发布折叠到同一版本(changed=false,不为重
// 启推进纪元);新指纹从底线 +1 续起(绝不归 1)。
func TestDurableEpochResumesFromFloorAfterRestart(t *testing.T) {
	ctx := context.Background()
	uid := testUID(7)
	ledger := &fakeEpochLedger{rows: map[string]ConfigVersion{
		uid: {Epoch: 7, Fingerprint: "gen-7"},
	}}

	// 重启 #1:装载底线;未发布即读到底线版本(纪元不回退)。
	c, err := NewCoordinatorWithLedger(ctx, ledger)
	if err != nil {
		t.Fatalf("durable coordinator: %v", err)
	}
	if v, ok := c.InstanceConfig(uid); !ok || v.Epoch != 7 || v.Fingerprint != "gen-7" {
		t.Fatalf("after restart the durable floor must be the visible version, got (%+v, %v)", v, ok)
	}

	// 同指纹折叠跨重启成立。
	v, changed, err := c.PublishConfig(ctx, uid, "gen-7")
	if err != nil {
		t.Fatalf("republish the floored fingerprint: %v", err)
	}
	if changed || v.Epoch != 7 {
		t.Fatalf("the same fingerprint after restart must fold to the floored version, got (epoch %d, changed %v)", v.Epoch, changed)
	}

	// 新指纹:纪元从底线续起。
	v, changed, err = c.PublishConfig(ctx, uid, "gen-8")
	if err != nil || !changed || v.Epoch != 8 {
		t.Fatalf("new fingerprint after restart = (epoch %d, changed %v, err %v), want (8, true, nil)", v.Epoch, changed, err)
	}
	if len(ledger.saved) != 1 || ledger.saved[0].Epoch != 8 {
		t.Fatalf("the advance must be persisted exactly once, saved=%+v", ledger.saved)
	}

	// 重启 #2:纪元 8 不归 1。
	c2, err := NewCoordinatorWithLedger(ctx, ledger)
	if err != nil {
		t.Fatalf("second coordinator: %v", err)
	}
	if v, ok := c2.InstanceConfig(uid); !ok || v.Epoch != 8 {
		t.Fatalf("the second restart must resume at epoch 8, got (%+v, %v)", v, ok)
	}
}

// TestPublishConfigFailsClosedWhenLedgerRefuses — 落账失败:typed 上抛,
// 进程内状态不动(发布未发生;后续发布按原纪元 +1 重试落账)。
func TestPublishConfigFailsClosedWhenLedgerRefuses(t *testing.T) {
	ctx := context.Background()
	uid := testUID(8)
	ledger := &fakeEpochLedger{rows: map[string]ConfigVersion{
		uid: {Epoch: 4, Fingerprint: "gen-4"},
	}}
	c, err := NewCoordinatorWithLedger(ctx, ledger)
	if err != nil {
		t.Fatalf("durable coordinator: %v", err)
	}
	ledger.fail = errors.New("script: disk refuses")

	if _, changed, err := c.PublishConfig(ctx, uid, "gen-5"); err == nil || changed {
		t.Fatalf("a failed persist must refuse the publication, got (changed %v, err %v)", changed, err)
	}
	if v, ok := c.InstanceConfig(uid); !ok || v.Epoch != 4 || v.Fingerprint != "gen-4" {
		t.Fatalf("the in-process state must stay at the durable floor after a refused publish, got (%+v, %v)", v, ok)
	}

	// 落账恢复后:同一发布按底线 +1 落成(内存从未跳过失败的那步)。
	ledger.fail = nil
	v, changed, err := c.PublishConfig(ctx, uid, "gen-5")
	if err != nil || !changed || v.Epoch != 5 {
		t.Fatalf("recovered publish = (epoch %d, changed %v, err %v), want (5, true, nil)", v.Epoch, changed, err)
	}
}

// TestDurableCoordinatorRefusesUnreadableFloor — 底线装载失败/坏行:
// 装配失败(fail-closed),不静默降级成进程内协调面。
func TestDurableCoordinatorRefusesUnreadableFloor(t *testing.T) {
	ctx := context.Background()
	t.Run("load failure refuses", func(t *testing.T) {
		ledger := &fakeEpochLedger{fail: errors.New("script: db closed")}
		if _, err := NewCoordinatorWithLedger(ctx, ledger); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("an unreadable floor must refuse assembly, got %v", err)
		}
	})
	t.Run("unsettled row refuses", func(t *testing.T) {
		uid := testUID(9)
		ledger := &fakeEpochLedger{rows: map[string]ConfigVersion{uid: {Epoch: 0, Fingerprint: "gen-x"}}}
		if _, err := NewCoordinatorWithLedger(ctx, ledger); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("an unsettled floor row must refuse assembly, got %v", err)
		}
	})
	t.Run("nil ledger is the honest in-process shape", func(t *testing.T) {
		c, err := NewCoordinatorWithLedger(ctx, nil)
		if err != nil {
			t.Fatalf("nil ledger: %v", err)
		}
		if _, ok := c.InstanceConfig(testUID(10)); ok {
			t.Fatal("a nil ledger must start with an empty in-process state")
		}
	})
}
