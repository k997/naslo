package notify

// replay_worker_test.go — naslo-04v 审查发现的修前红测(2026-10-05):
//
//  R1 幂等重放必须接回原行:同 (idempotencyKey, rule) 在合并窗内重放,
//     现实现先走合并分支 → occurrences 虚增、Merged 谎报,接回语义丢失。
//  R2 fan-out 合并按规则定向:多规则命中同一 incident 时,合并 UPDATE
//     只按 incident_key 取最新一行 → 只递增了别的规则的记录,自己规则的
//     记录不计数。
//  R3 坏行不得饿死批次:created_at 损坏的 PENDING 行让 deliverOne 的
//     Get 返回 typed INTERNAL,RunOnce 现在 return err 中止整批——其后
//     到期行永远得不到投递。修法:跳过并计数,批次继续。

import (
	"context"
	"database/sql"
	"testing"
	"time"
)

func TestReplayInsideMergeWindowReturnsOriginalRow(t *testing.T) {
	f := newFx(t)
	msg := alertMessage()
	msg.IncidentKey = "inc-1"
	first := f.publish("key-1", msg)
	if !first.Created || len(first.UIDs) != 1 {
		t.Fatalf("first publish = %+v, want created=1 uid", first)
	}
	// Exact replay of the same fact (same idempotency key, same message)
	// inside the merge window: the durable answer is the ORIGINAL row,
	// zero new side effects. 修前红:合并分支先于幂等判定,occurrences
	// 被递增、Merged 被置 true。
	f.clock.Advance(time.Minute) // inside the 5m merge window
	replay := f.publish("key-1", msg)
	if replay.Created {
		t.Fatalf("replay created a new row: %+v", replay)
	}
	if replay.Merged {
		t.Fatalf("replay of an identical idempotency key reported Merged: the replay leg must return the original row, not a merge increment (%+v)", replay)
	}
	if len(replay.UIDs) != 1 || replay.UIDs[0] != first.UIDs[0] {
		t.Fatalf("replay uids = %v, want the original row %v", replay.UIDs, first.UIDs)
	}
	if n := f.rowCount(); n != 1 {
		t.Fatalf("row count after replay = %d, want 1", n)
	}
	rec := f.rec(first.UIDs[0])
	if rec.Occurrences != 1 {
		t.Fatalf("replay disturbed the original row: occurrences = %d, want 1 (零新副作用)", rec.Occurrences)
	}
}

func TestMergeWindowFanOutIncrementsPerRuleRow(t *testing.T) {
	f := newFx(t)
	// Second subscription for the same severity class, different recipient:
	// one ALERT fans out to one row per rule.
	oncall := f.addRule(Rule{
		Name:      "ops-2",
		Recipient: "usr-oncall",
		Selector:  Selector{Severities: []string{string(SeverityWarning)}},
		Channel:   "mem",
	})
	msg := alertMessage()
	msg.IncidentKey = "inc-1"
	first := f.publish("key-1", msg)
	if len(first.UIDs) != 2 {
		t.Fatalf("fan-out rows = %v, want 2", first.UIDs)
	}
	rowA := first.UIDs[0]
	rowB := first.UIDs[1]
	if f.rec(rowA).Recipient == oncall.Recipient {
		rowA, rowB = rowB, rowA // rowA = the default "ops" rule's row
	}

	// Second occurrence of the same incident, NEW idempotency key (a
	// distinct fact): merges into the most recent ALERT row of THIS rule.
	// Both rules must merge into their own rows — 修前红:合并 SELECT 不
	// 按规则过滤,只递增 seq 最大的那一行,另一规则的记录不动。
	f.clock.Advance(time.Minute) // inside the 5m merge window
	second := f.publish("key-2", msg)
	if !second.Merged {
		t.Fatalf("second publish = %+v, want merged (both rules merge)", second)
	}
	if got := f.rec(rowA).Occurrences; got != 2 {
		t.Fatalf("rule-1 row occurrences = %d, want 2: the fan-out merge must land on every matching rule's own row", got)
	}
	if got := f.rec(rowB).Occurrences; got != 2 {
		t.Fatalf("rule-2 row occurrences = %d, want 2", got)
	}
}

func TestWorkerSkipsCorruptRowWithoutStarvingBatch(t *testing.T) {
	f := newFx(t)
	first := f.publish("key-1", alertMessage())
	uid1 := first.UIDs[0]
	// Deterministic corruption of the storage fact: created_at becomes
	// undecodable, so deliverOne's Get typed-INTERNALs on this row.
	err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.ExecContext(context.Background(),
			"UPDATE notifications SET created_at = ? WHERE uid = ?",
			"not-a-time-not-a-time-00000000", uid1) // 30 字符:过 DDL CHECK,败于 jsonx.ParseTime
		return err
	})
	if err != nil {
		t.Fatalf("corrupt created_at: %v", err)
	}
	second := f.publish("key-2", alertMessage())
	uid2 := second.UIDs[0]

	stats, err := f.svc.RunOnce(context.Background(), f.clock.Now())
	if err != nil {
		t.Fatalf("RunOnce aborted the batch on a corrupt row: %v — later due rows starve (naslo-04v review R3)", err)
	}
	if stats.Sent != 1 {
		t.Fatalf("stats = %+v, want the healthy row delivered (sent=1)", stats)
	}
	if stats.Skipped < 1 {
		t.Fatalf("stats = %+v, want the corrupt row counted as skipped", stats)
	}
	sent := f.nb.sends()
	if len(sent) != 1 {
		t.Fatalf("notifier sends = %d, want exactly the healthy row", len(sent))
	}
	if got := f.rec(uid2); got.State != StateSent {
		t.Fatalf("healthy row state = %s, want SENT: the corrupt row must not abort its delivery", got.State)
	}
}
