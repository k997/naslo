package notify

// 合并窗验收(§11.3 "相同故障合并并控制发送频率"):
//   - 纯函数逐边界钉死:4:59 合并、5:00 起新告警;
//   - 存储集成:5 分钟内多条告警合成一条记录、计数递增;
//   - 恢复通知不合并(每条恢复都是独立事实)。

import (
	"testing"
	"time"
)

// ---- 旧场景:合并窗纯函数边界(4:59 vs 5:01 钉死)----

func TestShouldAlertPureBoundary(t *testing.T) {
	t0 := time.Date(2026, 10, 4, 12, 0, 0, 0, time.UTC)

	cases := []struct {
		name string
		last time.Time
		at   time.Time
		want bool // true = 发新告警;false = 合并计数
	}{
		{"first occurrence (no history)", time.Time{}, t0, true},
		{"inside window: 4:59", t0, t0.Add(4*time.Minute + 59*time.Second), false},
		{"boundary: exactly 5:00", t0, t0.Add(5 * time.Minute), true},
		{"outside window: 5:01", t0, t0.Add(5*time.Minute + time.Second), true},
		{"same instant", t0, t0, true},
		{"clock skew backwards", t0, t0.Add(-time.Second), true},
	}
	for _, tc := range cases {
		if got := ShouldAlert(tc.last, tc.at, MergeWindow); got != tc.want {
			t.Errorf("%s: ShouldAlert = %v, want %v", tc.name, got, tc.want)
		}
	}
}

// ---- 存储集成:窗口内合并为一条,计数递增 ----

func TestMergeWindowFoldsOccurrences(t *testing.T) {
	f := newFx(t)
	alert := alertMessage()
	alert.IncidentKey = "disk-1"

	first := f.publish("occ-1", alert)
	uid := first.UIDs[0]
	if !first.Created || first.Merged {
		t.Fatalf("first occurrence = %+v, want Created", first)
	}
	if n := f.rowCount(); n != 1 {
		t.Fatalf("rows after first = %d, want 1", n)
	}

	// +4:59:窗口内 → 折进同一条记录,计数递增,不重发。
	f.clock.Advance(4*time.Minute + 59*time.Second)
	second := f.publish("occ-2", alert)
	if second.Created {
		t.Fatalf("in-window occurrence must not create a row: %+v", second)
	}
	if !second.Merged {
		t.Fatalf("in-window occurrence must merge: %+v", second)
	}
	if len(second.UIDs) != 1 || second.UIDs[0] != uid {
		t.Fatalf("merged into %v, want the existing %s", second.UIDs, uid)
	}
	if n := f.rowCount(); n != 1 {
		t.Fatalf("rows after merge = %d, want 1", n)
	}
	if rec := f.rec(uid); rec.Occurrences != 2 {
		t.Fatalf("occurrences = %d, want 2", rec.Occurrences)
	}

	// +5:01(距上一条 ALERT 记录,窗口已过)→ 新告警记录。
	f.clock.Advance(2 * time.Second)
	third := f.publish("occ-3", alert)
	if !third.Created {
		t.Fatalf("post-window occurrence must create a new alert: %+v", third)
	}
	if third.Merged {
		t.Fatalf("post-window occurrence must not merge: %+v", third)
	}
	if n := f.rowCount(); n != 2 {
		t.Fatalf("rows = %d, want 2", n)
	}
	// 新记录的合并窗锚点是它自己的首告时刻。
	if rec := f.rec(third.UIDs[0]); !rec.LastAlertAt.Equal(f.clock.Now()) {
		t.Fatalf("new alert last_alert_at = %v, want %v", rec.LastAlertAt, f.clock.Now())
	}
	if rec := f.rec(uid); rec.Occurrences != 2 {
		t.Fatalf("the merged record must keep its own count: %d, want 2", rec.Occurrences)
	}

	// 投递:两条记录各发一次,合并记录携带累计次数(消费端看到
	// "3 次故障 → 2 条通知")。
	if _, err := f.svc.RunOnce(t.Context(), f.clock.Now()); err != nil {
		t.Fatalf("run: %v", err)
	}
	sends := f.nb.sends()
	if len(sends) != 2 {
		t.Fatalf("sends = %d, want 2", len(sends))
	}
	counts := map[string]int{}
	for _, n := range sends {
		counts[n.UID] = n.Occurrences
	}
	if counts[uid] != 2 {
		t.Fatalf("merged notification carries occurrences = %d, want 2", counts[uid])
	}
	if counts[third.UIDs[0]] != 1 {
		t.Fatalf("new notification carries occurrences = %d, want 1", counts[third.UIDs[0]])
	}
}

// ---- 合并只作用于同一 incident_key ----

func TestMergeScopedToIncidentKey(t *testing.T) {
	f := newFx(t)
	a := alertMessage()
	a.IncidentKey = "disk-A"
	b := alertMessage()
	b.IncidentKey = "disk-B"

	fa := f.publish("inc-a", a)
	fb := f.publish("inc-b", b)
	if fa.Merged || fb.Merged {
		t.Fatalf("distinct incident keys must not merge: %+v / %+v", fa, fb)
	}
	if n := f.rowCount(); n != 2 {
		t.Fatalf("rows = %d, want 2 (separate groups)", n)
	}
}

// ---- 恢复通知不参与合并 ----

func TestRecoveryIsNeverMerged(t *testing.T) {
	f := newFx(t)
	rec := alertMessage()
	rec.Kind = KindRecovery
	rec.IncidentKey = "disk-C"

	r1 := f.publish("rec-1", rec)
	f.clock.Advance(time.Minute)
	r2 := f.publish("rec-2", rec)
	if r1.Merged || r2.Merged {
		t.Fatalf("recovery facts are distinct: merges = %v / %v", r1.Merged, r2.Merged)
	}
	if n := f.rowCount(); n != 2 {
		t.Fatalf("rows = %d, want 2 (recovery never folded)", n)
	}
}
