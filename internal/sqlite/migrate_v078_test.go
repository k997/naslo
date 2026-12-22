package sqlite

// v078 alert_outbox(naslo-m4m6 Phase 2,manager 告警待投递队列)的验收钉
// 测:表随完整迁移链就位,持久边界的词形 CHECK 逐条拒收越界行——id 是
// ao- 前缀 UID(与 ids.NewUID("ao-") 同词形)、event_id 是发布键(8..128,
// UNIQUE 幂等)、payload 是非空 JSON(json_valid)、created_at 定宽 30。
// 写入走生成的 opdb 查询(与产品同一通道):插入幂等(DO NOTHING 重放零
// 新行、原载荷不被改写)、删行按 event_id 结案。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"testing"

	"naslo/internal/sqlite/opdb"
)

const v078ValidPayload = `{"eventId":"dwa-0000000000000000000001","incidentKey":"smart-temp/dev/sda","kind":"ALERT","severity":"WARNING","subjectRef":"disk-/dev/sda","reason":"Disk temperature above threshold: /dev/sda","summary":"Disk /dev/sda reports 63 °C"}`

// v078Insert 是钉测的插入通道:opdb 生成查询,返回受影响行数。
func v078Insert(t *testing.T, db *DB, id, eventID, payload, createdAt string) int64 {
	t.Helper()
	var n int64
	err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
		rows, err := opdb.New(tx).InsertAlertOutboxDoNothing(context.Background(),
			opdb.InsertAlertOutboxDoNothingParams{ID: id, EventID: eventID, Payload: payload, CreatedAt: createdAt})
		if err != nil {
			return err
		}
		n = rows
		return nil
	})
	if err != nil {
		t.Fatalf("insert alert outbox row (event %s): %v", eventID, err)
	}
	return n
}

// v078ID 是钉测用的合法行 id(ao- 前缀 + 22 字符 = 25,ids.NewUID 同词形)。
func v078ID(i int) string { return fmt.Sprintf("ao-%022d", i) }

func v078ValidID() string { return v078ID(0) }

// TestV078AlertOutboxShape 钉词形 CHECK:越界行逐条 typed 拒收,合法行
// 入队。
func TestV078AlertOutboxShape(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	const at = "2026-10-25T08:00:00.000000000Z"

	if n := v078Insert(t, db, v078ValidID(), "dwa-0000000000000000000001", v078ValidPayload, at); n != 1 {
		t.Fatalf("first insert affected %d rows, want 1", n)
	}
	for _, tc := range []struct {
		name                 string
		id, eventID, payload string
	}{
		{"id without the ao- prefix", "xx-0000000000000000000000a", "dwa-0000000000000000000002", v078ValidPayload},
		{"id with the wrong length", "ao-short", "dwa-0000000000000000000002", v078ValidPayload},
		{"event id below the 8-byte floor", v078ID(1), "dwa-abc", v078ValidPayload},
		{"event id above the 128-byte ceiling", v078ID(2), "dwa-" + strings.Repeat("x", 130), v078ValidPayload},
		{"payload is not JSON", v078ID(3), "dwa-0000000000000000000002", "not json at all"},
		{"payload is empty", v078ID(4), "dwa-0000000000000000000002", ""},
		{"created_at off the fixed 30-char layout", v078ID(5), "dwa-0000000000000000000002", v078ValidPayload},
	} {
		createdAt := at
		if tc.name == "created_at off the fixed 30-char layout" {
			createdAt = "2026-10-25T08:00:00Z"
		}
		err := db.Mutate(context.Background(), func(tx *sql.Tx) error {
			_, err := opdb.New(tx).InsertAlertOutboxDoNothing(context.Background(),
				opdb.InsertAlertOutboxDoNothingParams{ID: tc.id, EventID: tc.eventID, Payload: tc.payload, CreatedAt: createdAt})
			return err
		})
		if err == nil {
			t.Errorf("%s: row accepted, want a CHECK rejection", tc.name)
		}
	}
}

// TestV078AlertOutboxIdempotentInsert 钉队列的持久幂等:同一 event_id 重
// 放零新行且原载荷不被改写(第一个持久的事实是投递事实源);不同
// event_id 正常入队;按 event_id 删行结案后可重入队。
func TestV078AlertOutboxIdempotentInsert(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()
	const at = "2026-10-25T08:00:00.000000000Z"
	const event = "dwa-0000000000000000000001"
	if n := v078Insert(t, db, v078ValidID(), event, v078ValidPayload, at); n != 1 {
		t.Fatalf("first insert affected %d rows, want 1", n)
	}

	// 同 event_id 重放:DO NOTHING,零新行。
	if n := v078Insert(t, db, v078ID(1), event, `{"eventId":"other"}`, at); n != 0 {
		t.Fatalf("replay affected %d rows, want 0 (DO NOTHING)", n)
	}
	// 原载荷不被重放改写。
	var payload string
	if err := db.Read(ctx, func(q Querier) error {
		return q.QueryRowContext(ctx, `SELECT payload FROM alert_outbox WHERE event_id = ?`, event).Scan(&payload)
	}); err != nil {
		t.Fatalf("read back payload: %v", err)
	}
	if payload != v078ValidPayload {
		t.Fatalf("payload mutated by the replay: %q", payload)
	}

	// 删行结案,重入队是新行(投递语义:结案后同键事实重新开账)。
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := opdb.New(tx).DeleteAlertOutboxByEventID(ctx, event)
		return err
	})
	if err != nil {
		t.Fatalf("delete: %v", err)
	}
	if n := v078Insert(t, db, v078ID(2), event, v078ValidPayload, at); n != 1 {
		t.Fatalf("reinsert after settle affected %d rows, want 1", n)
	}
}

// TestV078AlertOutboxListOrder 钉投递序:created_at 定宽列的升序
// (字典序=时间序),同刻行按 id 稳定排序。
func TestV078AlertOutboxListOrder(t *testing.T) {
	db := mustOpenFresh(t, t.TempDir())
	ctx := context.Background()
	rows := []struct {
		id, at string
	}{
		{v078ID(11), "2026-10-25T08:00:01.000000000Z"},
		{v078ID(10), "2026-10-25T08:00:00.000000000Z"},
		{v078ID(13), "2026-10-25T08:00:02.000000000Z"},
		{v078ID(12), "2026-10-25T08:00:01.000000000Z"},
	}
	for i, r := range rows {
		if n := v078Insert(t, db, r.id, eventIDN(i), v078ValidPayload, r.at); n != 1 {
			t.Fatalf("seed row %d affected %d rows, want 1", i, n)
		}
	}
	var got []string
	if err := db.Read(ctx, func(q Querier) error {
		rset, err := opdb.New(ReadOnly{Querier: q}).ListAlertOutbox(ctx, 64)
		if err != nil {
			return err
		}
		for _, row := range rset {
			got = append(got, row.ID)
		}
		return nil
	}); err != nil {
		t.Fatalf("list: %v", err)
	}
	want := []string{v078ID(10), v078ID(11), v078ID(12), v078ID(13)}
	if len(got) != len(want) {
		t.Fatalf("listed %d rows, want %d", len(got), len(want))
	}
	for i := range want {
		if got[i] != want[i] {
			t.Fatalf("row %d = %s, want %s (created_at asc, id tiebreak)", i, got[i], want[i])
		}
	}
}

func eventIDN(i int) string {
	const digits = "0123456789"
	return "dwa-000000000000000000000" + string(digits[i%len(digits)])
}
