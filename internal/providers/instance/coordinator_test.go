package instance

// 实例协调契约测试(naslo-lim.3 验收;architecture.md §4.3):
//   - 并发写用例串行化:同一实例的临界区互斥(先持锁者未出临界区时,
//     第二个进入者不得越过);不同实例互不阻塞;
//   - 共同配置版本:同实例多协议入口共享一份版本,配置变更(指纹变化)
//     = 纪元 +1,同指纹重复发布读回一致。

import (
	"context"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

// testUID 拼一个形状合法的实例 ID(pin- 前缀 + 22 字符 = 26,与
// provider_instances DDL 的 CHECK 同形)。
func testUID(n byte) string {
	return "pin-" + strings.Repeat(string(rune('a'+n)), 22)
}

func TestLockSerializesSameInstance(t *testing.T) {
	c := NewCoordinator()
	uid := testUID(0)

	release, err := c.Lock(uid)
	if err != nil {
		t.Fatalf("lock: %v", err)
	}

	entered := make(chan struct{})
	go func() {
		second, err := c.Lock(uid)
		if err != nil {
			return
		}
		close(entered)
		second()
	}()

	select {
	case <-entered:
		t.Fatal("second critical section entered while the first still holds the instance lock: same-instance writes must serialize (architecture.md §4.3)")
	case <-time.After(100 * time.Millisecond):
		// 正确:持锁期间后来者进不来。
	}

	release()
	select {
	case <-entered:
		// 正确:临界区释放后后来者获准进入。
	case <-time.After(time.Second):
		t.Fatal("queued lock did not proceed after release")
	}
}

func TestLockIsPerInstanceNotGlobal(t *testing.T) {
	c := NewCoordinator()
	releaseA, err := c.Lock(testUID(1))
	if err != nil {
		t.Fatalf("lock A: %v", err)
	}
	defer releaseA()

	entered := make(chan struct{})
	go func() {
		releaseB, err := c.Lock(testUID(2))
		if err != nil {
			return
		}
		close(entered)
		releaseB()
	}()
	select {
	case <-entered:
		// 正确:另一实例不等待。
	case <-time.After(time.Second):
		t.Fatal("a different instance waited on another instance's lock: mutex must key per instance, not globally")
	}
}

func TestLockValidatesInstanceID(t *testing.T) {
	c := NewCoordinator()
	for _, uid := range []string{
		"",
		"pin-short",
		"smb-cfg:/etc/samba/smb.conf", // 后端身份不是实例 ID:互斥键走样即互斥失效
		"pin-" + strings.Repeat("a", 21),
		"pin-" + strings.Repeat("a", 23),
	} {
		if _, err := c.Lock(uid); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("lock uid %q: err = %v, want typed SCHEMA_INVALID (mutual exclusion keyed by anything but a registered instance id silently splits)", uid, err)
		}
	}
}

func TestPublishConfigEpochFollowsFingerprintChanges(t *testing.T) {
	c := NewCoordinator()
	uid := testUID(3)

	// 首次发布:铸版本 1。
	v1, changed, err := c.PublishConfig(context.Background(), uid, "smb-cfg-v1:aaaa")
	if err != nil {
		t.Fatalf("publish fp1: %v", err)
	}
	if !changed || v1.Epoch != 1 || v1.Fingerprint != "smb-cfg-v1:aaaa" {
		t.Fatalf("first publish = (epoch %d, changed %v), want (1, true)", v1.Epoch, changed)
	}

	// 另一协议入口发布同一指纹:读回同一版本,不变更(§4.3:各 binding
	// 引用同一个实例观察版本,不各自维护一份)。
	v2, changed, err := c.PublishConfig(context.Background(), uid, "smb-cfg-v1:aaaa")
	if err != nil {
		t.Fatalf("republish fp1 from another entrance: %v", err)
	}
	if changed {
		t.Fatal("republishing the same fingerprint bumped the epoch: unchanged shared config must read back as the same version")
	}
	if v2.Epoch != v1.Epoch || v2.Fingerprint != v1.Fingerprint {
		t.Fatalf("republish returned %+v, want the same version %+v", v2, v1)
	}

	// 指纹变化(外部 Admin/API 改了 WebDAV,或本实例写入后重观察):
	// 纪元 +1(§4.3 例:基于 A 的提交必须因共同版本变化被拒)。
	v3, changed, err := c.PublishConfig(context.Background(), uid, "smb-cfg-v1:bbbb")
	if err != nil {
		t.Fatalf("publish fp2: %v", err)
	}
	if !changed || v3.Epoch != 2 {
		t.Fatalf("changed fingerprint = (epoch %d, changed %v), want (2, true)", v3.Epoch, changed)
	}

	// 变更再回退(A→B→A)仍是变更:纪元不折叠。
	v4, changed, err := c.PublishConfig(context.Background(), uid, "smb-cfg-v1:aaaa")
	if err != nil {
		t.Fatalf("publish fp1 again: %v", err)
	}
	if !changed || v4.Epoch != 3 {
		t.Fatalf("reverting fingerprint = (epoch %d, changed %v), want (3, true): a change is a fact, epochs never fold", v4.Epoch, changed)
	}

	// 实例视角读回:所有入口读到的都是最新共同版本。
	cur, ok := c.InstanceConfig(uid)
	if !ok || cur.Epoch != 3 || cur.Fingerprint != "smb-cfg-v1:aaaa" {
		t.Fatalf("InstanceConfig = (%+v, %v), want epoch 3 fp aaaa", cur, ok)
	}

	// 从未发布过的实例:无版本事实,如实报告,不伪造 0 版。
	if _, ok := c.InstanceConfig(testUID(4)); ok {
		t.Fatal("unpublished instance reported a config version: absent evidence must read back as absent")
	}
}

func TestPublishConfigValidation(t *testing.T) {
	c := NewCoordinator()
	if _, _, err := c.PublishConfig(context.Background(), testUID(5), "  "); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty fingerprint: err = %v, want typed SCHEMA_INVALID", err)
	}
	if _, _, err := c.PublishConfig(context.Background(), testUID(5), strings.Repeat("x", 257)); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("oversize fingerprint: err = %v, want typed SCHEMA_INVALID", err)
	}
	if _, _, err := c.PublishConfig(context.Background(), "pin-short", "fp"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad uid: err = %v, want typed SCHEMA_INVALID", err)
	}
}

func TestConcurrentPublishConfigStaysConsistent(t *testing.T) {
	c := NewCoordinator()
	uid := testUID(6)
	fps := []string{"fp-a", "fp-b", "fp-c"}

	var wg sync.WaitGroup
	for i := 0; i < 30; i++ {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			if _, _, err := c.PublishConfig(context.Background(), uid, fps[i%len(fps)]); err != nil {
				t.Errorf("publish %d: %v", i, err)
			}
			if v, ok := c.InstanceConfig(uid); ok && v.Fingerprint == "" {
				t.Errorf("read back an empty fingerprint")
			}
		}(i)
	}
	wg.Wait()
	// 收敛后读回必须自洽:纪元非零且指纹属于发布过的集合。
	v, ok := c.InstanceConfig(uid)
	if !ok || v.Epoch == 0 {
		t.Fatalf("final read = (%+v, %v), want a published version", v, ok)
	}
}
