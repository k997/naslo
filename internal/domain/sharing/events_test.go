package sharing

// events_test.go — 共享目录变更提示钉测(naslo-rc2 ②):四类提交后的状态
// 变化各发一词、词汇字面钉死、载荷最小形状、准入/冲突不发、nil 总线诚实
// 缺席。事件经真实 events.Bus 订阅侧验证(Publish 同步扇出契约:Publish
// 返回时事件已入队,无需等待)。

import (
	"context"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/events"
)

// TestFolderChangeEventVocabulary — 词汇字面钉(文件头词汇注的对偶面):
// topic 与四个事件名是 wire 词汇,字面变更必须显式过本测(SSE 端点
// internal/api/events.go 以同字面量声明过滤通道,events 契约:使用方常量、
// 无注册表)。
func TestFolderChangeEventVocabulary(t *testing.T) {
	if got, want := string(TopicSharing), "sharing"; got != want {
		t.Fatalf("topic = %q, want %q", got, want)
	}
	for got, want := range map[string]string{
		EventFolderCreated:       "sharing.folder.created",
		EventFolderUpdated:       "sharing.folder.updated",
		EventFolderDeleted:       "sharing.folder.deleted",
		EventFolderHiddenChanged: "sharing.folder.hidden_changed",
	} {
		if got != want {
			t.Fatalf("event name = %q, want %q", got, want)
		}
	}
}

// TestEncodeFolderChangeShape 钉预编码载荷:单行、canonical 键序、最小形状。
func TestEncodeFolderChangeShape(t *testing.T) {
	b := encodeFolderChange("shf-1")
	if strings.ContainsAny(string(b), "\n") {
		t.Fatalf("payload must be single-line: %q", b)
	}
	if want := `{"folderUid":"shf-1"}`; string(b) != want {
		t.Fatalf("payload = %s, want %s", b, want)
	}
}

// nextEvent 拉取订阅侧的下一条事件投递(超时即失败);返回 (topic, name, data)。
func nextEvent(t *testing.T, sub *events.Subscription) (events.Topic, string, string) {
	t.Helper()
	select {
	case d, ok := <-sub.Deliveries():
		if !ok {
			t.Fatal("subscription closed before the expected event")
		}
		if d.Kind != events.DeliveryEvent {
			t.Fatalf("delivery kind = %d, want DeliveryEvent (resync %q)", d.Kind, d.Reason)
		}
		return d.Event.Topic, d.Event.Name, string(d.Event.Data)
	case <-time.After(2 * time.Second):
		t.Fatal("timed out waiting for the published event")
		return "", "", ""
	}
}

// assertNoEvent 断言订阅侧在窗口内无投递(准入拒绝/nil 总线的诚实缺席面)。
func assertNoEvent(t *testing.T, sub *events.Subscription) {
	t.Helper()
	select {
	case d, ok := <-sub.Deliveries():
		if ok {
			t.Fatalf("unexpected delivery: topic=%s name=%s data=%s", d.Event.Topic, d.Event.Name, d.Event.Data)
		}
		t.Fatal("subscription closed without any publish")
	case <-time.After(100 * time.Millisecond):
	}
}

// TestFolderChangeEventsLifecycle 走一遍「创建 → 普通更新 → 隐藏翻转 →
// 删除」:每次成功提交恰发一词,载荷只带 folderUid。
func TestFolderChangeEventsLifecycle(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	sub, err := bus.Subscribe(events.SubOptions{Buffer: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	db := mustOpenDB(t)
	seedSpace(t, db, "sp-ev", "pool0", "")
	ctx := context.Background()

	f, err := CreateFolder(ctx, db, FolderSpec{Name: "docs", SpaceUID: "sp-ev", Path: "docs"}, WithEvents(bus))
	if err != nil {
		t.Fatalf("create: %v", err)
	}
	if topic, name, data := nextEvent(t, sub); topic != TopicSharing || name != EventFolderCreated || data != `{"folderUid":"`+f.UID+`"}` {
		t.Fatalf("created event = topic=%s name=%s data=%s", topic, name, data)
	}

	// 普通更新(隐藏两维未变)→ updated。
	if _, err := UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{
		Name: "docs2", Path: "docs", ReadOnly: true,
	}, f.EntityVersion, WithEvents(bus)); err != nil {
		t.Fatalf("update: %v", err)
	}
	if _, name, data := nextEvent(t, sub); name != EventFolderUpdated || data != `{"folderUid":"`+f.UID+`"}` {
		t.Fatalf("updated event = name=%s data=%s", name, data)
	}

	// 隐藏两维任一翻转 → hidden_changed(UIHidden 翻转,其余照抄当前行)。
	cur, err := GetFolder(ctx, db, f.UID)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{
		Name: cur.Name, Path: cur.Path, ReadOnly: cur.ReadOnly, UIHidden: true,
	}, cur.EntityVersion, WithEvents(bus)); err != nil {
		t.Fatalf("hidden update: %v", err)
	}
	if _, name, _ := nextEvent(t, sub); name != EventFolderHiddenChanged {
		t.Fatalf("hidden-flip event = %s, want %s", name, EventFolderHiddenChanged)
	}

	// 删除 → deleted;对墓碑的重读版本再删是确定性冲突(DEPENDENCY_BLOCKED
	// ——classifyFolderVersionConflict:版本相符而 status 已 Deleted),
	// 不发。
	if err := DeleteFolder(ctx, db, f.UID, f.EntityVersion+2, "", WithEvents(bus)); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, name, _ := nextEvent(t, sub); name != EventFolderDeleted {
		t.Fatalf("deleted event = %s, want %s", name, EventFolderDeleted)
	}
	err = DeleteFolder(ctx, db, f.UID, f.EntityVersion+3, "", WithEvents(bus))
	if !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("second delete err = %v, want DEPENDENCY_BLOCKED", err)
	}
	assertNoEvent(t, sub)
}

// TestFolderChangeEventsRefusedWritesStaySilent:准入拒绝(空间不存在)与
// stale CAS 都不是提交后的状态变化——不发。
func TestFolderChangeEventsRefusedWritesStaySilent(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	sub, err := bus.Subscribe(events.SubOptions{Buffer: 16})
	if err != nil {
		t.Fatal(err)
	}
	defer sub.Close()

	db := mustOpenDB(t)
	seedSpace(t, db, "sp-ev2", "pool0", "")
	ctx := context.Background()

	if _, err := CreateFolder(ctx, db, FolderSpec{Name: "x", SpaceUID: "sp-missing", Path: "x"}, WithEvents(bus)); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("create against missing space = %v, want NOT_FOUND", err)
	}
	assertNoEvent(t, sub)

	f, err := CreateFolder(ctx, db, FolderSpec{Name: "docs", SpaceUID: "sp-ev2", Path: "docs"}, WithEvents(bus))
	if err != nil {
		t.Fatal(err)
	}
	if _, name, _ := nextEvent(t, sub); name != EventFolderCreated {
		t.Fatalf("created event = %s", name)
	}
	if _, err := UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{
		Name: "docs-new", Path: "docs",
	}, f.EntityVersion-1, WithEvents(bus)); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale update = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	assertNoEvent(t, sub)
}

// TestFolderChangeEventsNilBusHonestAbsence:不注入总线(变参缺省)= 写照常
// 提交、不发提示(诚实缺席,ChangePublisher 先例);nil 显式注入同型。
func TestFolderChangeEventsNilBusHonestAbsence(t *testing.T) {
	db := mustOpenDB(t)
	seedSpace(t, db, "sp-ev3", "pool0", "")
	ctx := context.Background()

	f, err := CreateFolder(ctx, db, FolderSpec{Name: "docs", SpaceUID: "sp-ev3", Path: "docs"})
	if err != nil {
		t.Fatalf("create without bus: %v", err)
	}
	if _, err := UpdateFolder(ctx, db, f.UID, FolderUpdateSpec{
		Name: "docs", Path: "docs",
	}, f.EntityVersion, WithEvents(nil)); err != nil {
		t.Fatalf("update with nil bus: %v", err)
	}
	if err := DeleteFolder(ctx, db, f.UID, f.EntityVersion+1, ""); err != nil {
		t.Fatalf("delete without bus: %v", err)
	}
}
