package notify

// 规则持久面验收(naslo-04v):
//   - 重启后仍在(关闭→重开同一库→ListRules 逐字段回到;发布链随规则
//     同活:AddRule→Enqueue→RunOnce→渠道收到);
//   - RemoveRule 撤销分发(既有记录不回滚;此后发布 typed NOT_FOUND);
//   - HasRules 是 ticker 装配的便宜谓词(有规则才转);
//   - v022 schema 契约:列集合、CHECK 负例、CSV 词汇轴往返。
//
// 全程注入时钟,无 sleep;迁移契约测试形状沿 v013_test.go。

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/migrations"
)

// reopenService 在同一路径上重开控制库并装配新 Service——「重启」的
// 域内替身:进程没了、库还在。
func reopenService(t *testing.T, path string, nb *fakeNotifier) (*Service, *fakeClock) {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{Path: path, Bootstrap: true})
	if err != nil {
		t.Fatalf("reopen control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	ck := newFakeClock()
	return New(Config{DB: db, Clock: ck.Now, Notifiers: map[string]Notifier{"mem": nb}}), ck
}

func TestRuleSurvivesRestartAndStillFansOut(t *testing.T) {
	ctx := t.Context()
	path := filepath.Join(t.TempDir(), "control.db")

	db, err := sqlite.Open(sqlite.Config{Path: path, Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	ck := newFakeClock()
	nb1 := &fakeNotifier{}
	svc1 := New(Config{DB: db, Clock: ck.Now, Notifiers: map[string]Notifier{"mem": nb1}})
	added, err := svc1.AddRule(ctx, Rule{
		Name: "ops", Recipient: "usr-admin",
		Selector: Selector{Severities: []string{string(SeverityWarning)}, Kinds: []string{string(KindAlert)}},
		Channel:  "mem",
	})
	if err != nil {
		t.Fatalf("add rule: %v", err)
	}
	if !strings.HasPrefix(added.UID, "nr-") || len(added.UID) != 25 {
		t.Fatalf("minted uid = %q, want nr-* with 25 chars", added.UID)
	}
	if added.CreatedAt.IsZero() || added.UpdatedAt.IsZero() {
		t.Fatalf("AddRule left timestamps zero: %+v", added)
	}
	if err := db.Close(); err != nil {
		t.Fatalf("close: %v", err)
	}

	// 重启:同路径重开,新 Service(新 fake 渠道)——规则必须还在,
	// 发布链必须随规则同活。
	nb2 := &fakeNotifier{}
	svc2, ck2 := reopenService(t, path, nb2)
	rules, err := svc2.ListRules(ctx)
	if err != nil {
		t.Fatalf("list rules after restart: %v", err)
	}
	if len(rules) != 1 {
		t.Fatalf("rules after restart = %d, want 1", len(rules))
	}
	got := rules[0]
	if got.UID != added.UID || got.Name != "ops" || got.Recipient != "usr-admin" || got.Channel != "mem" {
		t.Fatalf("persisted rule = %+v, want the added rule", got)
	}
	if len(got.Selector.Severities) != 1 || got.Selector.Severities[0] != string(SeverityWarning) ||
		len(got.Selector.Kinds) != 1 || got.Selector.Kinds[0] != string(KindAlert) {
		t.Fatalf("persisted selector = %+v, want CSV round-trip", got.Selector)
	}
	if got.CreatedAt.IsZero() || got.UpdatedAt.IsZero() {
		t.Fatalf("persisted timestamps zero: %+v", got)
	}

	res, err := svc2.Enqueue(ctx, "restart/1", alertMessage())
	if err != nil {
		t.Fatalf("publish after restart: %v", err)
	}
	if !res.Created || len(res.UIDs) != 1 {
		t.Fatalf("publish after restart = %+v, want 1 created", res)
	}
	if _, err := svc2.RunOnce(ctx, ck2.Now()); err != nil {
		t.Fatalf("RunOnce: %v", err)
	}
	sends := nb2.sends()
	if len(sends) != 1 || sends[0].IdempotencyKey != "restart/1/"+added.UID {
		t.Fatalf("channel sends = %+v, want exactly the fan-out delivery", sends)
	}
}

func TestRemoveRuleStopsFanOutKeepsFacts(t *testing.T) {
	f := newFx(t)
	ctx := t.Context()

	// 删除前:发布照常(fan-out 一条记录)。
	first := f.publish("rm/1", alertMessage())
	if len(first.UIDs) != 1 {
		t.Fatalf("publish before remove = %+v, want 1", first.UIDs)
	}
	rule := f.rules()[0]
	if err := f.svc.RemoveRule(ctx, rule.UID); err != nil {
		t.Fatalf("remove rule: %v", err)
	}

	// 删除后:注册表空,发布 typed NOT_FOUND(没人监听,显式不静默)。
	if rs := f.rules(); len(rs) != 0 {
		t.Fatalf("rules after remove = %d, want 0", len(rs))
	}
	if _, err := f.svc.Enqueue(ctx, "rm/2", alertMessage()); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("publish after remove = %v, want typed NOT_FOUND", err)
	}
	// 既有记录是已落的事实:不随规则删除回滚。
	if n := f.rowCount(); n != 1 {
		t.Fatalf("rows after remove = %d, want 1 (facts are not rolled back)", n)
	}
	// 未知 uid:typed NOT_FOUND。
	if err := f.svc.RemoveRule(ctx, "nr-DoesNotExist00000001"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("remove unknown rule = %v, want typed NOT_FOUND", err)
	}
}

func TestHasRulesGatesTickerPredicate(t *testing.T) {
	f := newFx(t)
	ctx := t.Context()

	// 空(测试清掉 fixture 的默认规则)→ false:装配循环据此休眠,
	// 不空转轮询(921 留的「有规则才转」域半边)。
	if err := f.svc.RemoveRule(ctx, f.rules()[0].UID); err != nil {
		t.Fatalf("remove default rule: %v", err)
	}
	has, err := f.svc.HasRules(ctx)
	if err != nil || has {
		t.Fatalf("HasRules(empty) = %v, %v; want false, nil", has, err)
	}
	f.addRule(validRule())
	has, err = f.svc.HasRules(ctx)
	if err != nil || !has {
		t.Fatalf("HasRules(after add) = %v, %v; want true, nil", has, err)
	}
}

func TestListRulesKeepsRegistrationOrder(t *testing.T) {
	f := newFx(t)
	f.addRule(Rule{Name: "second", Recipient: "usr-b",
		Selector: Selector{SubjectPrefix: "st-"}, Channel: "mem"})
	f.addRule(Rule{Name: "third", Recipient: "usr-c",
		Selector: Selector{Kinds: []string{string(KindRecovery)}}, Channel: "mem"})

	rs := f.rules()
	if len(rs) != 3 {
		t.Fatalf("rules = %d, want 3", len(rs))
	}
	// 注册顺序 = seq:fixture 默认规则第一,后续按 AddRule 序。
	for i, want := range []string{"ops", "second", "third"} {
		if rs[i].Name != want {
			t.Fatalf("rules[%d].Name = %q, want %q (registration order)", i, rs[i].Name, want)
		}
	}
	if rs[1].Selector.SubjectPrefix != "st-" || len(rs[2].Selector.Kinds) != 1 {
		t.Fatalf("selector axes lost in persistence: %+v %+v", rs[1].Selector, rs[2].Selector)
	}
}

func TestV022RulesSchemaContract(t *testing.T) {
	var v22 string
	for _, m := range migrations.Chain() {
		if m.Version == 22 {
			v22 = m.SQL
		}
	}
	if v22 == "" {
		t.Fatal("migration v22 not registered")
	}
	// 列集合钉死(10 列):Go 侧 scanRule/insertRuleSQL 的列知识两侧一致。
	for _, col := range []string{
		"seq", "uid", "name", "recipient", "channel",
		"severities", "kinds", "subject_prefix", "created_at", "updated_at",
	} {
		if !strings.Contains(v22, col) {
			t.Errorf("column %q missing from v022 notify_rules DDL", col)
		}
	}

	db := openControlDB(t)
	ctx := context.Background()
	ts := jsonx.FormatTime(time.Unix(0, 0).UTC())

	// 合法行落得进(CSV 词汇轴形状)。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO notify_rules (uid, name, recipient, channel, severities, kinds, subject_prefix, created_at, updated_at)
			 VALUES ('nr-Aa2Bb3Cc4Dd5Ee6Ff7Gg8h', 'ops', 'usr-admin', 'mem', 'INFO,WARNING', 'ALERT', 'st-', ?, ?)`,
			ts, ts)
		return err
	}); err != nil {
		t.Fatalf("valid rule row rejected: %v", err)
	}

	// CHECK 负例:形状外的 uid、超界 name、超长 channel 在 SQL 层拒绝。
	rejections := []struct {
		name string
		sql  string
	}{
		{"uid shape", `INSERT INTO notify_rules (uid, name, recipient, channel, created_at, updated_at)
			VALUES ('bad-uid', 'n', 'r', 'c', '` + ts + "', '" + ts + `')`},
		{"name over 128", `INSERT INTO notify_rules (uid, name, recipient, channel, created_at, updated_at)
			VALUES ('nr-Ba2Bb3Cc4Dd5Ee6Ff7Gg8h', '` + strings.Repeat("n", 129) + `', 'r', 'c', '` + ts + "', '" + ts + `')`},
		{"channel over 256", `INSERT INTO notify_rules (uid, name, recipient, channel, created_at, updated_at)
			VALUES ('nr-Ca2Bb3Cc4Dd5Ee6Ff7Gg8h', 'n', 'r', '` + strings.Repeat("c", 257) + `', '` + ts + "', '" + ts + `')`},
		{"severities over budget", `INSERT INTO notify_rules (uid, name, recipient, channel, severities, created_at, updated_at)
			VALUES ('nr-Da2Bb3Cc4Dd5Ee6Ff7Gg8h', 'n', 'r', 'c', '` + strings.Repeat("s", 65) + `', '` + ts + "', '" + ts + `')`},
		{"timestamp width", `INSERT INTO notify_rules (uid, name, recipient, channel, created_at, updated_at)
			VALUES ('nr-Ea2Bb3Cc4Dd5Ee6Ff7Gg8h', 'n', 'r', 'c', '2026-10-05', '` + ts + `')`},
	}
	for _, tc := range rejections {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx, tc.sql)
			return err
		})
		if err == nil {
			t.Errorf("%s: insert accepted, want CHECK rejection", tc.name)
		}
	}
}
