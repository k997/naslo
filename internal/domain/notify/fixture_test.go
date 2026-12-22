package notify

// 测试 fixture:每测试一个 bootstrap 控制库(链含 v013)、注入时钟
// (全程无 sleep)、fake Notifier 记录调用(真实渠道属后续票)。
// 时间全部走 fakeClock:退避、租约、生命周期、合并窗边界都在注入
// 时刻上钉死。

import (
	"context"
	"database/sql"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"naslo/internal/sqlite"
)

func openControlDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      filepath.Join(t.TempDir(), "control.db"),
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// fakeClock 注入时钟:可 Advance/Set,全部域代码经 s.clock 读时。
type fakeClock struct {
	mu  sync.Mutex
	now time.Time
}

func newFakeClock() *fakeClock {
	return &fakeClock{now: time.Date(2026, 10, 4, 0, 0, 0, 0, time.UTC)}
}

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.now
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = c.now.Add(d)
}

func (c *fakeClock) Set(t time.Time) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.now = t
}

// fakeNotifier 记录全部 Send 调用(验收:测试 fake 记录调用;真实
// email/webhook 渠道属后续票)。sendErr 控制渠道通断;crashKeys 是
// at-least-once 崩溃注入:命中键的记录在"发送成功后、落账前"被 simulated
// crash 截停。
type fakeNotifier struct {
	mu        sync.Mutex
	sent      []Notification
	sendErr   error
	crashKeys map[string]bool
}

func (f *fakeNotifier) Send(_ context.Context, n Notification) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sent = append(f.sent, n)
	return f.sendErr
}

func (f *fakeNotifier) setErr(err error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.sendErr = err
}

func (f *fakeNotifier) setCrash(key string, on bool) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.crashKeys == nil {
		f.crashKeys = map[string]bool{}
	}
	f.crashKeys[key] = on
}

func (f *fakeNotifier) crashFor(rec Record) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	// 按发布方逻辑键命中:记录幂等键形如 "<逻辑键>/<规则uid>",
	// 注入崩溃针对整个逻辑键下的全部投递。
	if f.crashKeys[rec.IdempotencyKey] {
		return true
	}
	for i := 0; i < len(rec.IdempotencyKey); i++ {
		if rec.IdempotencyKey[i] != '/' {
			continue
		}
		if f.crashKeys[rec.IdempotencyKey[:i]] {
			return true
		}
	}
	return false
}

func (f *fakeNotifier) sends() []Notification {
	f.mu.Lock()
	defer f.mu.Unlock()
	return append([]Notification(nil), f.sent...)
}

func (f *fakeNotifier) countFor(idempotencyKey string) int {
	f.mu.Lock()
	defer f.mu.Unlock()
	n := 0
	for _, s := range f.sent {
		if s.IdempotencyKey == idempotencyKey {
			n++
		}
	}
	return n
}

// fx 是一个测试装置:db + clock + fake notifier + service + 一条默认
// 规则(WARNING 级 → "mem" 渠道,接收人 usr-admin)。
type fx struct {
	t     *testing.T
	db    *sqlite.DB
	clock *fakeClock
	nb    *fakeNotifier
	svc   *Service
}

// fxSelfRecipient 是 fixture 默认规则的接收主体;个人面(naslo-smuz)
// 的查询/已读钉测以此为"本人"。
const fxSelfRecipient = "usr-admin"

// fxOtherRecipient 是个人面隔离钉测的第二主体。
const fxOtherRecipient = "usr-other"

func newFx(t *testing.T) *fx {
	t.Helper()
	f := &fx{t: t, db: openControlDB(t), clock: newFakeClock(), nb: &fakeNotifier{}}
	f.svc = New(Config{
		DB:             f.db,
		Clock:          f.clock.Now,
		Notifiers:      map[string]Notifier{"mem": f.nb},
		CrashAfterSend: f.nb.crashFor,
	})
	f.addRule(Rule{
		Name:      "ops",
		Recipient: fxSelfRecipient,
		Selector:  Selector{Severities: []string{string(SeverityWarning)}},
		Channel:   "mem",
	})
	return f
}

func (f *fx) addRule(r Rule) Rule {
	f.t.Helper()
	got, err := f.svc.AddRule(context.Background(), r)
	if err != nil {
		f.t.Fatalf("add rule %q: %v", r.Name, err)
	}
	return got
}

// rules 读取当前持久规则表,失败即 t.Fatal(Rules 的读面替身:规则持久
// 化后列表经 db.Read,需要显式 ctx)。
func (f *fx) rules() []Rule {
	f.t.Helper()
	rs, err := f.svc.ListRules(context.Background())
	if err != nil {
		f.t.Fatalf("list rules: %v", err)
	}
	return rs
}

func alertMessage() Message {
	return Message{
		Title:      "disk degraded",
		Body:       "SMART reports reallocated sectors",
		Severity:   SeverityWarning,
		Kind:       KindAlert,
		SubjectRef: "st-1",
	}
}

// publish 发布一条消息,失败即 t.Fatal。
func (f *fx) publish(key string, msg Message) EnqueueResult {
	f.t.Helper()
	res, err := f.svc.Enqueue(context.Background(), key, msg)
	if err != nil {
		f.t.Fatalf("enqueue %q: %v", key, err)
	}
	return res
}

// rec 读取一条记录,失败即 t.Fatal。
func (f *fx) rec(uid string) Record {
	f.t.Helper()
	r, err := f.svc.Get(context.Background(), uid)
	if err != nil {
		f.t.Fatalf("get %s: %v", uid, err)
	}
	return r
}

// rowCount 统计站内记录总数(证明合并"不新增记录"、幂等"不重复")。
func (f *fx) rowCount() int {
	f.t.Helper()
	var n int
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT count(*) FROM notifications").Scan(&n)
	})
	if err != nil {
		f.t.Fatalf("count notifications: %v", err)
	}
	return n
}

func (f *fx) countAudit(action string) int {
	f.t.Helper()
	var n int
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT count(*) FROM audit_events WHERE action = ?", action).Scan(&n)
	})
	if err != nil {
		f.t.Fatalf("count audit_events: %v", err)
	}
	return n
}

func (f *fx) auditRow(action string) (source string, actor sql.NullString, target, details string) {
	f.t.Helper()
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT source, actor_id, target, details_json FROM audit_events WHERE action = ?`,
			action).Scan(&source, &actor, &target, &details)
	})
	if err != nil {
		f.t.Fatalf("read audit row %s: %v", action, err)
	}
	return
}
