package managercore

// alertoutbox_test.go — manager 告警待投递队列的持久/投递钉测(naslo-m4m6
// Phase 2)。真实 sqlite(完整迁移链 v078 表)+ httptest 对端(Core 摄入
// 面),不掺假。钉住:
//   - Append 的持久幂等:同一 EventID 重放零新行、原载荷不被改写;
//     词形越界的事实 typed SCHEMA_INVALID 拒绝入队(明知不可投递的事实
//     不进队列腐烂);
//   - Flush 的三态结案:2xx 删行;422(模式错误永久失败)删行;网络/5xx
//     保留行并上抛(行序保持,下轮从队头续投);
//   - 满批连续排空:批次上界 64 不滞留积压;
//   - 发布缝闭环:发布失败→行留在 outbox→通道恢复→Flush 成功删行
//     (先持久后投递,行载荷就是投递载荷,发布键原样作 EventID);
//   - 不可投递事实经发布缝留痕结案(零行、零错误——不堵塞后续事实)。

import (
	"context"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"sync/atomic"
	"testing"

	"naslo/internal/domain/notify"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// outboxCoreStub 是可编程的 Core 摄入面对端:记录每次收到的载荷;按调用
// 序消费 statuses/closeAt 失败表(耗尽后以最后一个状态延续)。statuses
// 里放 0 = 模拟对端失联(panic http.ErrAbortHandler,连接中断)。
type outboxCoreStub struct {
	mu       sync.Mutex
	bodies   []string
	statuses []int
}

func (s *outboxCoreStub) handler() http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		b, _ := io.ReadAll(r.Body)
		s.mu.Lock()
		i := len(s.bodies)
		status := http.StatusAccepted
		if i < len(s.statuses) {
			status = s.statuses[i]
		} else if len(s.statuses) > 0 {
			status = s.statuses[len(s.statuses)-1]
		}
		s.bodies = append(s.bodies, string(b))
		s.mu.Unlock()
		if status == 0 {
			panic(http.ErrAbortHandler) // 对端失联:连接中断,无应答
		}
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		_, _ = w.Write([]byte(`{"accepted":true}`))
	})
}

func (s *outboxCoreStub) body(i int) string {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.bodies[i]
}

func (s *outboxCoreStub) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return len(s.bodies)
}

// newOutboxOnRealDB 构造真实完整迁移链库上的 outbox,core 指向 stub 的
// httptest 对端。
func newOutboxOnRealDB(t *testing.T, stub *outboxCoreStub) *alertOutbox {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: dir + "/naslo-manager-test.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open manager test db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	srv := httptest.NewServer(stub.handler())
	t.Cleanup(srv.Close)
	core, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	return newAlertOutbox(db, core)
}

func outboxFact(eventID string) notify.ManagementFact {
	return notify.ManagementFact{
		EventID:     eventID,
		Producer:    managerAlertProducer,
		IncidentKey: "smart-temp/dev/sda",
		Kind:        notify.KindAlert,
		Severity:    notify.SeverityWarning,
		SubjectRef:  "disk-/dev/sda",
		Reason:      "Disk temperature above threshold: /dev/sda",
		Summary:     "Disk /dev/sda reports 63 degC at 2026-10-25T08:00:00Z, at or above the warning threshold (60 degC).",
	}
}

// outboxRowCount 读队列行数(钉测的观察面)。
func outboxRowCount(t *testing.T, o *alertOutbox) int {
	t.Helper()
	var n int
	if err := o.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(), `SELECT count(*) FROM alert_outbox`).Scan(&n)
	}); err != nil {
		t.Fatalf("count alert_outbox: %v", err)
	}
	return n
}

// TestAlertOutboxAppendIsIdempotentByEventID 钉持久幂等:同 EventID 重放
// 零新行、原载荷不被改写;不同 EventID 各自成行。
func TestAlertOutboxAppendIsIdempotentByEventID(t *testing.T) {
	o := newOutboxOnRealDB(t, &outboxCoreStub{})
	ctx := context.Background()

	if err := o.Append(ctx, outboxFact("dwa-0000000000000000000001")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if n := outboxRowCount(t, o); n != 1 {
		t.Fatalf("rows after first append = %d, want 1", n)
	}
	if err := o.Append(ctx, outboxFact("dwa-0000000000000000000001")); err != nil {
		t.Fatalf("replay Append: %v", err)
	}
	if n := outboxRowCount(t, o); n != 1 {
		t.Fatalf("rows after replay = %d, want 1 (持久幂等,DO NOTHING)", n)
	}
	if err := o.Append(ctx, outboxFact("dwr-0000000000000000000002")); err != nil {
		t.Fatalf("Append second event: %v", err)
	}
	if n := outboxRowCount(t, o); n != 2 {
		t.Fatalf("rows after second event = %d, want 2", n)
	}
}

// TestAlertOutboxAppendRejectsUndeliverableFacts 钉词形守门:域校验越界的
// 事实 typed SCHEMA_INVALID 拒绝入队(零行)。
func TestAlertOutboxAppendRejectsUndeliverableFacts(t *testing.T) {
	o := newOutboxOnRealDB(t, &outboxCoreStub{})
	bad := outboxFact("short") // eventId 越下界
	err := o.Append(context.Background(), bad)
	if err == nil || !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("Append err = %v, want typed SCHEMA_INVALID", err)
	}
	if n := outboxRowCount(t, o); n != 0 {
		t.Fatalf("rows after rejected fact = %d, want 0", n)
	}
}

// TestAlertOutboxFlushThreeOutcomes 钉三态结案:2xx 删行;422(模式错误
// 永久失败)删行且不重试;503 保留行并上抛;对端失联(网络)保留行并
// 上抛。
func TestAlertOutboxFlushThreeOutcomes(t *testing.T) {
	ctx := context.Background()

	// 2xx:入队→投递→行删,载荷即持久事实。
	stub200 := &outboxCoreStub{statuses: []int{http.StatusAccepted}}
	o200 := newOutboxOnRealDB(t, stub200)
	if err := o200.Append(ctx, outboxFact("dwa-0000000000000000000001")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if err := o200.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if n := outboxRowCount(t, o200); n != 0 {
		t.Fatalf("rows after 2xx flush = %d, want 0 (成功即删)", n)
	}
	if got := stub200.body(0); !strings.Contains(got, `"eventId":"dwa-0000000000000000000001"`) {
		t.Fatalf("delivered payload = %q, want the persisted fact payload", got)
	}

	// 4xx:永久拒绝删行留痕(不重试,Flush 不报错——结案非失败)。
	stub422 := &outboxCoreStub{statuses: []int{http.StatusUnprocessableEntity}}
	o422 := newOutboxOnRealDB(t, stub422)
	if err := o422.Append(ctx, outboxFact("dwa-0000000000000000000002")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if err := o422.Flush(ctx); err != nil {
		t.Fatalf("Flush with a permanent rejection = %v, want nil (模式错误重试不自愈,结案非失败)", err)
	}
	if n := outboxRowCount(t, o422); n != 0 {
		t.Fatalf("rows after 4xx flush = %d, want 0 (删行留痕)", n)
	}
	if stub422.calls() != 1 {
		t.Fatalf("4xx delivered %d times, want exactly 1 (不重试)", stub422.calls())
	}

	// 5xx:保留行,Flush 上抛。
	stub503 := &outboxCoreStub{statuses: []int{http.StatusServiceUnavailable}}
	o503 := newOutboxOnRealDB(t, stub503)
	if err := o503.Append(ctx, outboxFact("dwa-0000000000000000000003")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if err := o503.Flush(ctx); err == nil {
		t.Fatal("Flush with a 5xx = nil error, want the transient failure surfaced")
	}
	if n := outboxRowCount(t, o503); n != 1 {
		t.Fatalf("rows after 5xx flush = %d, want 1 (保留行待下轮)", n)
	}

	// 网络(对端失联):保留行,Flush 上抛。
	stubNet := &outboxCoreStub{statuses: []int{0}}
	oNet := newOutboxOnRealDB(t, stubNet)
	if err := oNet.Append(ctx, outboxFact("dwa-0000000000000000000004")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if err := oNet.Flush(ctx); err == nil {
		t.Fatal("Flush against a severed channel = nil error, want the transport failure surfaced")
	}
	if n := outboxRowCount(t, oNet); n != 1 {
		t.Fatalf("rows after a network failure = %d, want 1", n)
	}
}

// TestAlertOutboxFlushPreservesQueueOrder 钉队序与让位:队头投递失败时停
// 止本轮,后面的行保持 created_at 序;通道恢复后从队头按序续投。
func TestAlertOutboxFlushPreservesQueueOrder(t *testing.T) {
	var fail atomic.Bool
	stub := &outboxCoreStub{}
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"SERVER_BUSY"}}`))
			return
		}
		b, _ := io.ReadAll(r.Body)
		stub.mu.Lock()
		stub.bodies = append(stub.bodies, string(b))
		stub.mu.Unlock()
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"accepted":true}`))
	}))
	t.Cleanup(srv.Close)
	o := newOutboxOnRealDBWithServer(t, srv)
	ctx := context.Background()
	events := []string{"dwa-0000000000000000000001", "dwa-0000000000000000000002", "dwa-0000000000000000000003"}
	for _, e := range events {
		if err := o.Append(ctx, outboxFact(e)); err != nil {
			t.Fatalf("Append %s: %v", e, err)
		}
	}
	fail.Store(true)
	if err := o.Flush(ctx); err == nil {
		t.Fatal("first Flush = nil error, want the queue-head failure surfaced")
	}
	if n := outboxRowCount(t, o); n != 3 {
		t.Fatalf("rows after the failed pass = %d, want 3 (队头失败,全队列让位)", n)
	}
	fail.Store(false)
	if err := o.Flush(ctx); err != nil {
		t.Fatalf("second Flush: %v", err)
	}
	if n := outboxRowCount(t, o); n != 0 {
		t.Fatalf("rows after recovery = %d, want 0", n)
	}
	for i, e := range events {
		if got := stub.body(i); !strings.Contains(got, fmt.Sprintf("dwa-000000000000000000000%d", i+1)) {
			t.Fatalf("delivery %d payload = %q, want event %s in queue order", i, got, e)
		}
	}
}

// newOutboxOnRealDBWithServer 同 newOutboxOnRealDB,但对端由调用方持有
// (需要按请求内容编程应答的钉测用)。
func newOutboxOnRealDBWithServer(t *testing.T, srv *httptest.Server) *alertOutbox {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: dir + "/naslo-manager-test.db", Bootstrap: true})
	if err != nil {
		t.Fatalf("open manager test db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	core, err := NewCoreClient(srv.URL, testServiceToken)
	if err != nil {
		t.Fatalf("NewCoreClient: %v", err)
	}
	return newAlertOutbox(db, core)
}

// TestAlertOutboxDrainsBeyondBatchLimit 钉满批连续排空:75 行一次 Flush
// 全部投出(单批 64 的上界不滞留积压)。
func TestAlertOutboxDrainsBeyondBatchLimit(t *testing.T) {
	var calls atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		calls.Add(1)
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"accepted":true}`))
	}))
	t.Cleanup(srv.Close)
	o := newOutboxOnRealDBWithServer(t, srv)
	ctx := context.Background()
	const total = alertOutboxBatchLimit + 11
	for i := 0; i < total; i++ {
		if err := o.Append(ctx, outboxFact(fmt.Sprintf("dwa-%022d", i))); err != nil {
			t.Fatalf("Append %d: %v", i, err)
		}
	}
	if n := outboxRowCount(t, o); n != total {
		t.Fatalf("rows before flush = %d, want %d", n, total)
	}
	if err := o.Flush(ctx); err != nil {
		t.Fatalf("Flush: %v", err)
	}
	if n := outboxRowCount(t, o); n != 0 {
		t.Fatalf("rows after drain = %d, want 0", n)
	}
	if got := int(calls.Load()); got != total {
		t.Fatalf("deliveries = %d, want %d (每行一次,满批连续排空)", got, total)
	}
}

// TestAlertOutboxPublishFactClosedLoop 钉发布缝闭环(naslo-m4m6 的「先持
// 久后投递」):发布失败→错误上抛、行留在 outbox(载荷=事实词形,发布
// 键原样作 EventID)→通道恢复→Flush 成功删行。不可投递的事实经发布缝
// 留痕结案(零行、零错误——不堵塞后续事实)。
func TestAlertOutboxPublishFactClosedLoop(t *testing.T) {
	var fail atomic.Bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if fail.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
			_, _ = w.Write([]byte(`{"error":{"code":"SERVER_BUSY"}}`))
			return
		}
		w.WriteHeader(http.StatusAccepted)
		_, _ = w.Write([]byte(`{"accepted":true}`))
	}))
	t.Cleanup(srv.Close)
	o := newOutboxOnRealDBWithServer(t, srv)
	ctx := context.Background()

	fail.Store(true)
	const key = "dwa-0000000000000000000042"
	if _, err := o.publishFact(ctx, key, notify.Message{
		Title:       "Disk temperature above threshold: /dev/sda",
		Body:        "Disk /dev/sda reports 63 degC.",
		Severity:    notify.SeverityWarning,
		Kind:        notify.KindAlert,
		SubjectRef:  "disk-/dev/sda",
		IncidentKey: "smart-temp/dev/sda",
	}); err == nil {
		t.Fatal("publishFact against a failing core = nil error, want the transient failure (发布器按同键挂起)")
	}
	if n := outboxRowCount(t, o); n != 1 {
		t.Fatalf("rows after the failed publish = %d, want 1 (失败留行)", n)
	}
	// 行载荷是事实词形(标题去 producer 前缀作 Reason,发布键原样作
	// EventID)——投递载荷即持久载荷。
	var payload string
	if err := o.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListAlertOutbox(ctx, alertOutboxBatchLimit)
		if err != nil {
			return err
		}
		if len(rows) != 1 {
			t.Fatalf("queued rows = %d, want the persisted fact", len(rows))
		}
		payload = rows[0].Payload
		return nil
	}); err != nil {
		t.Fatalf("read outbox: %v", err)
	}
	for _, fact := range []string{
		`"eventId":"` + key + `"`,
		`"incidentKey":"smart-temp/dev/sda"`,
		`"kind":"ALERT"`, `"severity":"WARNING"`, `"subjectRef":"disk-/dev/sda"`,
		`"reason":"Disk temperature above threshold: /dev/sda"`, `"summary":"Disk /dev/sda reports 63 degC."`,
	} {
		if !strings.Contains(payload, fact) {
			t.Fatalf("payload %q lacks the fact %q", payload, fact)
		}
	}

	// 通道恢复:节律 Flush 成功,行删,闭环完成。
	fail.Store(false)
	if err := o.Flush(ctx); err != nil {
		t.Fatalf("Flush after recovery: %v", err)
	}
	if n := outboxRowCount(t, o); n != 0 {
		t.Fatalf("rows after the recovered flush = %d, want 0 (成功即删,闭环)", n)
	}

	// 不可投递事实(Reason 越上界,128)经发布缝留痕结案:零行、零错
	// 误——不进发布器挂起,不堵塞后续事实。
	if _, err := o.publishFact(ctx, "dwa-0000000000000000000043", notify.Message{
		Title:       strings.Repeat("x", 129),
		Kind:        notify.KindAlert,
		Severity:    notify.SeverityWarning,
		SubjectRef:  "disk-/dev/sdb",
		IncidentKey: "smart-temp/dev/sdb",
	}); err != nil {
		t.Fatalf("publishFact with an undeliverable fact = %v, want a logged settle (nil)", err)
	}
	if n := outboxRowCount(t, o); n != 0 {
		t.Fatalf("rows after the undeliverable fact = %d, want 0", n)
	}
}

// kickPending 观察唤醒通道是否留有待处理信号(腿②的观察面:同一通道
// 容量 1,Append 之外无生产者)。
func kickPending(o *alertOutbox) bool {
	select {
	case <-o.kick:
		return true
	default:
		return false
	}
}

// TestAlertOutboxKickTracksCommittedRows 钉腿②的唤醒语义:kick 只对已
// 提交的新行生效——Append 成功(新行)后恰有一个信号;同 EventID 幂等
// 重放(DO NOTHING,零新行)不留新信号;持久失败(事务未提交)零信号
// (失败路径取 ctx 已取消——BeginTx 即拒,回调不执行,是进程内唯一可
// 确定性构造的 Mutate 失败;回调成功后提交失败才有新旧行为的差异,该
// 路径与 mutate.go 的 SQLITE_IOERR 同类:真实 IO 失败不可进程内移植复
// 现,故本钉测钉的是契约形状——信号与提交结果一致——不是那条不可达
// 差异的修前红)。
func TestAlertOutboxKickTracksCommittedRows(t *testing.T) {
	o := newOutboxOnRealDB(t, &outboxCoreStub{})
	ctx := context.Background()

	if kickPending(o) {
		t.Fatal("fresh outbox carries a kick signal before any Append")
	}
	if err := o.Append(ctx, outboxFact("dwa-0000000000000000000001")); err != nil {
		t.Fatalf("Append: %v", err)
	}
	if !kickPending(o) {
		t.Fatal("committed insert left no kick signal (唤醒只对已提交的新行生效)")
	}
	if err := o.Append(ctx, outboxFact("dwa-0000000000000000000001")); err != nil {
		t.Fatalf("replay Append: %v", err)
	}
	if kickPending(o) {
		t.Fatal("idempotent replay (no new row) produced a kick signal")
	}

	cancelCtx, cancel := context.WithCancel(context.Background())
	cancel()
	if err := o.Append(cancelCtx, outboxFact("dwa-0000000000000000000002")); err == nil {
		t.Fatal("Append with a canceled context = nil error, want the persistence failure")
	}
	if kickPending(o) {
		t.Fatal("failed Append (transaction not committed) left a kick signal")
	}
}

// TestFactReasonFromTitle 钉标题→Reason 投影:producer 前缀剥一次(防
// Core 侧叠出 manager: manager: 双前缀),无前缀标题逐字保留。
func TestFactReasonFromTitle(t *testing.T) {
	if got := factReasonFromTitle("manager: overheat"); got != "overheat" {
		t.Fatalf("prefix strip = %q, want %q", got, "overheat")
	}
	if got := factReasonFromTitle("Disk temperature above threshold: /dev/sda"); got != "Disk temperature above threshold: /dev/sda" {
		t.Fatalf("plain title mutated: %q", got)
	}
	if got := factReasonFromTitle("manager"); got != "manager" {
		t.Fatalf("bare producer stripped: %q", got)
	}
}
