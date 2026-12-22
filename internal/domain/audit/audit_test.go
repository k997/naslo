package audit

// 验收测试(naslo-uty.3,architecture.md §12 + docs/lessons):
//   - 审计失败回滚业务写:以"违 DDL 词汇 CHECK"的注入面让审计 INSERT
//     失败,断言业务主体未变更(同事务原子性);
//   - 拒绝审计路径:白名单外 action 被 typed 拒绝(auth.login_failure
//     只能走窄入口);空 actor 经 RecordLoginFailureTx 成功落库;
//   - 同事务形状:两个写入口签名钉死 *sql.Tx(编译期),业务与审计
//     在同一 Mutate 原子提交,不存在第二条事务路径;
//   - actor 不可靠:actor_id 落 NULL、source 记真实来源类型,不阻塞;
//   - v012 迁移:词汇与 Go 侧白名单钉一致,骨架行搬运不丢。

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/migrations"

	_ "modernc.org/sqlite"
)

func mustOpenDB(t *testing.T) *sqlite.DB {
	t.Helper()
	db, err := sqlite.Open(sqlite.Config{
		Path:      t.TempDir() + "/control.db",
		Bootstrap: true,
	})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	return db
}

// seedPrincipal 直插一条 ACTIVE LOCAL USER principals 行,作为"业务主体"
// 供回滚断言(principals 是 v003 形状,审计域不依赖 identity 域)。
func seedPrincipal(t *testing.T, db *sqlite.DB, uid, name string) {
	t.Helper()
	ctx := context.Background()
	now := jsonx.FormatTime(time.Unix(0, 0).UTC())
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO principals (id, source, type, name, state, created_at, updated_at)
			 VALUES (?, 'LOCAL', 'USER', ?, 'ACTIVE', ?, ?)`,
			uid, name, now, now)
		return err
	}); err != nil {
		t.Fatalf("seed principal: %v", err)
	}
}

func principalName(t *testing.T, db *sqlite.DB, uid string) string {
	t.Helper()
	var name string
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT name FROM principals WHERE id = ?", uid).Scan(&name)
	})
	if err != nil {
		t.Fatalf("read principal %s: %v", uid, err)
	}
	return name
}

func auditRowCount(t *testing.T, db *sqlite.DB) int {
	t.Helper()
	var n int
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			"SELECT count(*) FROM audit_events").Scan(&n)
	})
	if err != nil {
		t.Fatalf("count audit_events: %v", err)
	}
	return n
}

func getAuditRow(t *testing.T, db *sqlite.DB) (at, source string, actorID sql.NullString, action, result, target, details, createdAt string) {
	t.Helper()
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		return q.QueryRowContext(context.Background(),
			`SELECT id, at, source, actor_id, action, result, target, details_json, created_at
			 FROM audit_events LIMIT 1`).Scan(new(string), &at, &source, &actorID,
			&action, &result, &target, &details, &createdAt)
	})
	if err != nil {
		t.Fatalf("read audit row: %v", err)
	}
	return
}

// TestAuditFailureRollsBackBusiness:验收"审计失败回滚业务写"。注入面是
// 词汇 CHECK:绕过 Go 白名单直接向 audit_events INSERT 一个词汇集外的
// action('files.read'),DDL CHECK 在 SQL 层拒绝——业务 UPDATE 与这条
// 审计 INSERT 在同一 Mutate 里,事务原子性必须让业务主体回到原状,
// 且不得留下半条审计("不能为了原子幻觉建立跨后端事务机器"的反面:
// 审计与变更同事务,这里事务真的回滚)。
func TestAuditFailureRollsBackBusiness(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedPrincipal(t, db, "usr-audit-1", "alice")

	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			"UPDATE principals SET name = 'renamed' WHERE id = 'usr-audit-1'"); err != nil {
			return err
		}
		// 其余列全部合规——失败点只能是 action 的词汇 CHECK:
		// 'files.read' 不在 DDL CHECK 白名单内。
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-injected', ?, 'WEB', 'usr-audit-1', 'files.read', 'OK', 'media', '{}', ?)`,
			jsonx.FormatTime(time.Unix(0, 0).UTC()), jsonx.FormatTime(time.Unix(0, 0).UTC()))
		return err
	})
	if err == nil {
		t.Fatal("vocabulary-violating audit insert must fail the transaction")
	}
	// 注入错误来自 DDL CHECK(SQLITE_CONSTRAINT_CHECK),由 Mutate 原样
	// 带出并回滚整笔事务。
	if !strings.Contains(err.Error(), "CHECK constraint failed") {
		t.Fatalf("injected failure should be the vocabulary CHECK, got: %v", err)
	}
	if got := principalName(t, db, "usr-audit-1"); got != "alice" {
		t.Fatalf("audit insert failure must roll back the business write, principal name = %q, want %q", got, "alice")
	}
	if n := auditRowCount(t, db); n != 0 {
		t.Fatalf("rolled-back transaction left %d audit rows, want 0", n)
	}
}

// TestAppendTxRejectionIsTypedAndRollsBack:验收"拒绝审计路径"。白名单外
// 的 action(files.read、files.write)在 AppendTx 入口被 typed
// SCHEMA_INVALID 拒绝;由于 AppendTx 只收 *sql.Tx,拒绝发生在业务事务
// 内部——被拒事件不落审计,业务写也随事务回滚(拒绝=整笔作废,不产生
// "变更成功但审计缺席"的漂移,也不产生"审计了业务没做"的假事实)。
func TestAppendTxRejectionIsTypedAndRollsBack(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedPrincipal(t, db, "usr-audit-2", "bob")

	for _, action := range []Action{"files.read", "files.write", "storage.scan", ""} {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			if _, err := tx.ExecContext(ctx,
				"UPDATE principals SET name = 'renamed' WHERE id = 'usr-audit-2'"); err != nil {
				return err
			}
			return AppendTx(ctx, tx, Event{
				Source: SourceWeb, ActorID: "usr-audit-2", Action: action,
				Target: "media", Result: ResultOK,
			})
		})
		if err == nil {
			t.Fatalf("AppendTx accepted non-whitelisted action %q", action)
		}
		var se *errs.Error
		if !errors.As(err, &se) || se.Code != errs.CodeSchemaInvalid {
			t.Fatalf("AppendTx(%q) error = %v, want typed SCHEMA_INVALID", action, err)
		}
	}
	if got := principalName(t, db, "usr-audit-2"); got != "bob" {
		t.Fatalf("rejected audit must roll back the business write, name = %q, want %q", got, "bob")
	}
	if n := auditRowCount(t, db); n != 0 {
		t.Fatalf("rejected events must not reach the audit table, rows = %d", n)
	}

	// auth.login_failure 是窄入口专用 action:AppendTx 拒绝它并指名
	// RecordLoginFailureTx——两个入口在词汇上互斥,登录失败伪造不出
	// "业务审计",业务审计也冒充不了登录失败。
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		return AppendTx(ctx, tx, Event{
			Source: SourceWeb, Action: ActionAuthLoginFailure, Result: ResultDenied,
		})
	})
	var se *errs.Error
	if !errors.As(err, &se) || se.Code != errs.CodeSchemaInvalid ||
		!strings.Contains(se.Message, "RecordLoginFailureTx") {
		t.Fatalf("AppendTx(auth.login_failure) = %v, want typed rejection naming RecordLoginFailureTx", err)
	}
}

// TestSameTransactionShapeIsTheOnlyShape:验收"同事务形状"。两个写入口
// 的签名在编译期钉死为 *sql.Tx——包 API 里不存在接收 *sql.DB/ControlDB
// 的写函数,审计与变更在同一 Mutate 内原子提交。
func TestSameTransactionShapeIsTheOnlyShape(t *testing.T) {
	// 编译期形状钉:签名逐字匹配,*sql.DB/Querier 变体不存在。
	var _ func(context.Context, *sql.Tx, Event) error = AppendTx
	var _ func(context.Context, *sql.Tx, LoginFailure) error = RecordLoginFailureTx

	db := mustOpenDB(t)
	ctx := context.Background()
	seedPrincipal(t, db, "usr-audit-3", "carol")

	// 业务写(禁用主体)+ 审计落账在同一 Mutate:提交后两者同时可见,
	// 中间没有可被观测的"业务已改、审计未落"窗口。
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		if _, err := tx.ExecContext(ctx,
			"UPDATE principals SET state = 'DISABLED' WHERE id = 'usr-audit-3'"); err != nil {
			return err
		}
		return AppendTx(ctx, tx, Event{
			Source:  SourceWeb,
			ActorID: "usr-admin",
			Action:  ActionPrincipalDisable,
			Target:  "usr-audit-3",
			Result:  ResultOK,
			Details: map[string]string{"reason": "security_incident"},
		})
	})
	if err != nil {
		t.Fatalf("same-transaction business+audit: %v", err)
	}
	var state string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			"SELECT state FROM principals WHERE id = 'usr-audit-3'").Scan(&state)
	}); err != nil {
		t.Fatalf("read principal: %v", err)
	}
	if state != "DISABLED" {
		t.Fatalf("state = %q, want DISABLED", state)
	}
	if n := auditRowCount(t, db); n != 1 {
		t.Fatalf("audit rows = %d, want 1", n)
	}
	at, source, actorID, action, result, target, details, createdAt := getAuditRow(t, db)
	if source != "WEB" || action != "principal.disable" || result != "OK" || target != "usr-audit-3" {
		t.Fatalf("audit row fields: source=%q action=%q result=%q target=%q", source, action, result, target)
	}
	if actorID.String != "usr-admin" || !actorID.Valid {
		t.Fatalf("actor_id = %q (valid=%v), want usr-admin", actorID.String, actorID.Valid)
	}
	if len(at) != 30 || len(createdAt) != 30 {
		t.Fatalf("timestamps must be the 30-character fixed-width layout: at=%q created_at=%q", at, createdAt)
	}
	if details != `{"reason":"security_incident"}` {
		t.Fatalf("details_json = %q, want canonical JSON", details)
	}

	// nil tx 被 typed INTERNAL 拒绝:入口拒绝脱离事务的调用,而不是
	// 悄悄自开一条"第二事务"。
	if err := AppendTx(ctx, nil, Event{
		Source: SourceWeb, Action: ActionStorageDestroy, Result: ResultOK,
	}); err == nil {
		t.Fatal("AppendTx(nil tx) must be refused")
	} else {
		var se *errs.Error
		if !errors.As(err, &se) || se.Code != errs.CodeInternal {
			t.Fatalf("AppendTx(nil tx) = %v, want typed INTERNAL", err)
		}
	}
}

// TestRecordLoginFailureTxEmptyActor:验收"登录失败独立窄入口成功"——
// 空 actor(登录失败发生在认证前,没有 actor 可填)经 RecordLoginFailureTx
// 落库成功:同表、同词汇,action/result 由函数钉死,actor_id 为 NULL。
func TestRecordLoginFailureTxEmptyActor(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		return RecordLoginFailureTx(ctx, tx, LoginFailure{
			Source:    SourceWeb,
			LoginName: "admin",
			Reason:    "invalid_password",
		})
	}); err != nil {
		t.Fatalf("record login failure: %v", err)
	}
	if n := auditRowCount(t, db); n != 1 {
		t.Fatalf("audit rows = %d, want 1", n)
	}
	_, source, actorID, action, result, target, details, _ := getAuditRow(t, db)
	if actorID.Valid {
		t.Fatalf("login failure must carry no actor, actor_id = %q", actorID.String)
	}
	if source != "WEB" || action != "auth.login_failure" || result != "DENIED" {
		t.Fatalf("login-failure row: source=%q action=%q result=%q", source, action, result)
	}
	if target != "admin" || details != `{"reason":"invalid_password"}` {
		t.Fatalf("login-failure row: target=%q details=%q", target, details)
	}

	// 窄入口词汇校验:非法 source、空 reason 都是 typed 拒绝,不落行。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		return RecordLoginFailureTx(ctx, tx, LoginFailure{Source: SourceSystem, Reason: "x"})
	}); err == nil {
		t.Fatal("SYSTEM is not a login request surface")
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		return RecordLoginFailureTx(ctx, tx, LoginFailure{Source: SourceAPI, Reason: "  "})
	}); err == nil {
		t.Fatal("blank reason must be refused")
	}
	if n := auditRowCount(t, db); n != 1 {
		t.Fatalf("refused login-failure calls must not land rows, rows = %d, want 1", n)
	}
}

// TestUnresolvedActorDoesNotBlockAudit:验收"actor 不可靠不阻塞"。身份
// 解析失败(ActorID 为空)的高危事件照常落库:actor_id NULL(读侧呈现
// "unknown"),source 记真实来源类型——审计记录可证的事实,不猜身份。
// EXTERNAL 来源同理:外部修改没有 NAS 身份,可识别的外部身份进 details。
func TestUnresolvedActorDoesNotBlockAudit(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		return AppendTx(ctx, tx, Event{
			Source: SourceWeb, ActorID: "", // 会话主体解析失败
			Action: ActionCredentialReset, Target: "usr-7", Result: ResultDenied,
			Details: map[string]string{"reason": "token_expired"},
		})
	}); err != nil {
		t.Fatalf("append with unresolved actor: %v", err)
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		return AppendTx(ctx, tx, Event{
			Source: SourceExternal, ActorID: "",
			Action: ActionStorageDestroy, Target: "pool-1", Result: ResultOK,
			Details: map[string]string{"external_actor": "smb-guest"},
		})
	}); err != nil {
		t.Fatalf("append external event: %v", err)
	}

	var rows int
	err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT count(*) FROM audit_events WHERE actor_id IS NULL AND source IN ('WEB','EXTERNAL')`).Scan(&rows)
	})
	if err != nil {
		t.Fatalf("count null-actor rows: %v", err)
	}
	if rows != 2 {
		t.Fatalf("null-actor rows = %d, want 2", rows)
	}

	// EXTERNAL/UNKNOWN 伪装 NAS 身份被 typed 拒绝(§12 的 unknown/external
	// 词汇:外部修改记 external,不冒充 principal)。
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		return AppendTx(ctx, tx, Event{
			Source: SourceExternal, ActorID: "usr-guest",
			Action: ActionShareDelete, Result: ResultOK,
		})
	})
	var se *errs.Error
	if !errors.As(err, &se) || se.Code != errs.CodeSchemaInvalid {
		t.Fatalf("EXTERNAL with actor_id = %v, want typed SCHEMA_INVALID", err)
	}
}

// TestVocabularyGuards:source/result 词汇、details 边界与脱敏在写入口
// 就被 typed 拒绝,不产生半条事实。
func TestVocabularyGuards(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()

	cases := []struct {
		name string
		ev   Event
	}{
		{"unknown source", Event{Source: Source("BROWSER"), Action: ActionShareDelete, Result: ResultOK}},
		{"unknown result", Event{Source: SourceWeb, Action: ActionShareDelete, Result: Result("MAYBE")}},
		{"control char in target", Event{Source: SourceWeb, Action: ActionShareDelete, Result: ResultOK, Target: "a\nb"}},
		{"control char in actor", Event{Source: SourceWeb, ActorID: "usr\x00x", Action: ActionShareDelete, Result: ResultOK}},
		{"secret key", Event{Source: SourceWeb, Action: ActionShareDelete, Result: ResultOK,
			Details: map[string]string{"admin_password": "x"}}},
		{"uppercase detail key", Event{Source: SourceWeb, Action: ActionShareDelete, Result: ResultOK,
			Details: map[string]string{"Reason": "x"}}},
		{"too many detail keys", Event{Source: SourceWeb, Action: ActionShareDelete, Result: ResultOK,
			Details: manyKeys(maxDetailKeys + 1)}},
	}
	for _, tc := range cases {
		err := db.Mutate(ctx, func(tx *sql.Tx) error {
			return AppendTx(ctx, tx, tc.ev)
		})
		var se *errs.Error
		if !errors.As(err, &se) || se.Code != errs.CodeSchemaInvalid {
			t.Fatalf("%s: AppendTx = %v, want typed SCHEMA_INVALID", tc.name, err)
		}
	}
	if n := auditRowCount(t, db); n != 0 {
		t.Fatalf("rejected events must not land, rows = %d", n)
	}

	// Details 以 canonical JSON 落库:键排序、无 HTML 转义、字节确定。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		return AppendTx(ctx, tx, Event{
			Source: SourceWeb, Action: ActionStorageDestroy, Target: "pool-2", Result: ResultFailed,
			Details: map[string]string{"zeta": "1", "alpha": "2", "note": "path & name"},
		})
	}); err != nil {
		t.Fatalf("append: %v", err)
	}
	_, _, _, _, _, _, details, _ := getAuditRow(t, db)
	if details != `{"alpha":"2","note":"path & name","zeta":"1"}` {
		t.Fatalf("details_json = %q, want canonical ordering", details)
	}
}

func manyKeys(n int) map[string]string {
	m := make(map[string]string, n)
	for i := 0; i < n; i++ {
		m[string(rune('a'+i%26))+string(rune('a'+i%26))+itoa(i)] = "v"
	}
	return m
}

func itoa(i int) string {
	if i == 0 {
		return "0"
	}
	var b []byte
	for i > 0 {
		b = append([]byte{byte('0' + i%10)}, b...)
		i /= 10
	}
	return string(b)
}

// TestVocabularyMatchesDDL 把 Go 侧白名单与 DDL 的 CHECK 钉成一份词汇:
// 任何一侧增删词元而另一侧未同步,本测试即红(词汇分裂=旧仓第二事实源
// 事故族,docs/lessons/failures.md D-20/D-21 同族)。词汇的 CHECK 随迁移
// 演进(v012 铸造,v013 notify.requeue、v044 principal.invalidate 各追加
// 一词),故在整条迁移链上搜索——任何一版的 CHECK 里有该词元即算在场;
// Go 侧白名单与全部 CHECK 版本的并集不一致仍然是红。
func TestVocabularyMatchesDDL(t *testing.T) {
	var chain strings.Builder
	for _, m := range migrations.Chain() {
		chain.WriteString(m.SQL)
		chain.WriteString("\n")
	}
	v12 := chain.String()
	// 每个白名单 action + 窄入口 action 都必须在 DDL 词汇表里。
	for a := range auditableActions {
		if !strings.Contains(v12, "'"+string(a)+"'") {
			t.Errorf("auditable action %q missing from the audit CHECK vocabulary (chain)", a)
		}
	}
	for _, a := range []string{string(ActionAuthLoginFailure), "legacy.record"} {
		if !strings.Contains(v12, "'"+a+"'") {
			t.Errorf("action %q missing from the audit CHECK vocabulary (chain)", a)
		}
	}
	for s := range sourceVocabulary {
		if !strings.Contains(v12, "'"+string(s)+"'") {
			t.Errorf("source %q missing from the audit CHECK vocabulary (chain)", s)
		}
	}
	for r := range resultVocabulary {
		if !strings.Contains(v12, "'"+string(r)+"'") {
			t.Errorf("result %q missing from the audit CHECK vocabulary (chain)", r)
		}
	}
}

func TestLatestAuditVocabularyMatchesGoExactly(t *testing.T) {
	// 词汇的最新承载迁移 = 链上最高版本且带 audit action CHECK 的那条
	// (v12 首建,v74/v77 扩展);硬编码版本号会让下一次词汇扩展静默失锚。
	var latest string
	var latestVersion int64
	for _, m := range migrations.Chain() {
		if !strings.Contains(m.SQL, "action TEXT NOT NULL CHECK (action IN (") {
			continue
		}
		if m.Version > latestVersion {
			latest, latestVersion = m.SQL, m.Version
		}
	}
	if latest == "" {
		t.Fatal("no audit action CHECK migration in the chain")
	}

	actionSQL := checkVocabulary(t, latest, "action TEXT NOT NULL CHECK (action IN (")
	wantActions := make(map[string]bool, len(auditableActions)+3)
	for action := range auditableActions {
		wantActions[string(action)] = true
	}
	for _, action := range []string{string(ActionAuthLoginFailure), "notify.requeue", "legacy.record"} {
		wantActions[action] = true
	}
	if len(managementDetailKeys) != 51 {
		t.Fatalf("new management actions = %d, want 51", len(managementDetailKeys))
	}
	if got := len(actionSQL); got != len(wantActions) {
		t.Fatalf("v062 DDL action count = %d, want %d", got, len(wantActions))
	}
	for action := range wantActions {
		if !actionSQL[action] {
			t.Errorf("v060 DDL action %q missing from Go vocabulary", action)
		}
	}
	for action := range actionSQL {
		if !wantActions[action] {
			t.Errorf("v060 DDL contains unapproved action %q", action)
		}
	}

	resultSQL := checkVocabulary(t, latest, "result TEXT NOT NULL CHECK (result IN (")
	if len(resultSQL) != len(resultVocabulary) {
		t.Fatalf("v060 DDL result count = %d, want %d", len(resultSQL), len(resultVocabulary))
	}
	for result := range resultVocabulary {
		if !resultSQL[string(result)] {
			t.Errorf("v060 DDL result %q missing from Go vocabulary", result)
		}
	}
	for result := range resultSQL {
		if _, ok := resultVocabulary[Result(result)]; !ok {
			t.Errorf("v060 DDL contains unapproved result %q", result)
		}
	}
}

func checkVocabulary(t *testing.T, sql, marker string) map[string]bool {
	t.Helper()
	start := strings.Index(sql, marker)
	if start < 0 {
		t.Fatalf("DDL missing CHECK marker %q", marker)
	}
	body := sql[start+len(marker):]
	end := strings.Index(body, "))")
	if end < 0 {
		t.Fatalf("DDL CHECK for %q is unterminated", marker)
	}
	body = body[:end]
	words := strings.Split(body, "'")
	vocab := make(map[string]bool)
	for i := 1; i < len(words); i += 2 {
		vocab[words[i]] = true
	}
	return vocab
}

func TestNewManagementActionDetailAllowlist(t *testing.T) {
	if got := len(managementDetailKeys); got != 51 {
		t.Fatalf("management details action count = %d, want 51", got)
	}
	for action, keys := range managementDetailKeys {
		for key := range keys {
			if err := validateEvent(Event{
				Source: SourceWeb, Action: action, Result: ResultOK,
				Details: map[string]string{key: "fact"},
			}); err != nil {
				t.Errorf("%s must accept action detail key %q: %v", action, key, err)
			}
		}
		for key := range publicManagementDetailKeys {
			value := "fact"
			if key == "phase" {
				value = "authorized"
			}
			if err := validateEvent(Event{
				Source: SourceWeb, Action: action, Result: ResultOK,
				Details: map[string]string{key: value},
			}); err != nil {
				t.Errorf("%s must accept public detail key %q: %v", action, key, err)
			}
		}
		if err := validateEvent(Event{
			Source: SourceWeb, Action: action, Result: ResultOK,
			Details: map[string]string{"request_echo": "unapproved"},
		}); err == nil {
			t.Errorf("%s accepted an unapproved details key", action)
		} else {
			var se *errs.Error
			if !errors.As(err, &se) || se.Code != errs.CodeSchemaInvalid {
				t.Errorf("%s unapproved details key error = %v, want typed SCHEMA_INVALID", action, err)
			}
		}
	}

	if err := validateEvent(Event{
		Source: SourceWeb, Action: ActionAppStart, Result: ResultOK,
		Details: map[string]string{"migration_id": "mig-1"},
	}); err == nil {
		t.Fatal("an action-specific key from another action must be refused")
	}
	for _, details := range []map[string]string{nil, {"reason": "  "}} {
		if err := validateEvent(Event{
			Source: SourceWeb, Action: ActionTrashPurge, Result: ResultUncertain,
			Details: details,
		}); err == nil {
			t.Errorf("non-OK management result with details %v must require a non-empty reason", details)
		}
	}
	if err := validateEvent(Event{
		Source: SourceWeb, Action: ActionTrashPurge, Result: ResultUncertain,
		Details: map[string]string{"reason": "operation_outcome_unobserved", "phase": "later"},
	}); err == nil {
		t.Fatal("management phase outside the architecture vocabulary must be refused")
	}
}

// TestSessionRevokeDetailAllowlist 钉 session.revoke 的 §12 作用域键集
// (naslo-mfc5):该 action 登记专属白名单后,白名单外的 details 键在写入口
// 就被 typed 拒绝,不再只受通用 validateDetails 边界约束。既有写方形状同钉:
// wiring.go sessionRevocationAuditor(API,OK 零 details;FAILED 带 typed
// reason)与 integration_sessions.go recordUncertainBackendRevocation
// (SYSTEM,UNCERTAIN,backend/instance/principal/reason)——登记不得回退写方。
func TestSessionRevokeDetailAllowlist(t *testing.T) {
	ok := Event{Source: SourceAPI, ActorID: "usr-1", Action: ActionSessionRevoke, Target: "sess-1", Result: ResultOK}
	if err := validateEvent(ok); err != nil {
		t.Fatalf("plain OK revocation rejected: %v", err)
	}
	uncertain := Event{Source: SourceSystem, Action: ActionSessionRevoke, Target: "sess-1", Result: ResultUncertain,
		Details: map[string]string{
			"backend": "smb", "instance": "ins-1", "principal": "usr-1", "reason": "cascade revoke timed out",
		}}
	if err := validateEvent(uncertain); err != nil {
		t.Fatalf("UNCERTAIN cascade writer shape rejected: %v", err)
	}
	failed := ok
	failed.Result = ResultFailed
	failed.Details = map[string]string{"reason": "session_not_found"}
	if err := validateEvent(failed); err != nil {
		t.Fatalf("FAILED revocation with a typed reason rejected: %v", err)
	}
	if err := validateEvent(Event{Source: SourceSystem, Action: ActionSessionRevoke, Result: ResultUncertain}); err == nil {
		t.Fatal("UNCERTAIN revocation without a reason must be refused")
	}
	for _, key := range []string{"note", "session_token", "payload"} {
		ev := ok
		ev.Details = map[string]string{key: "x"}
		err := validateEvent(ev)
		if err == nil {
			t.Fatalf("session.revoke accepted out-of-set detail key %q", key)
		}
		var se *errs.Error
		if !errors.As(err, &se) || se.Code != errs.CodeSchemaInvalid {
			t.Fatalf("out-of-set key %q error = %v, want typed SCHEMA_INVALID", key, err)
		}
	}
}

// TestStoragePoolLifecycleDetailAllowlist 钉 storage.export/storage.
// import-exported 的 §12 作用域键集(naslo-f0sv):backend/pool/pool_guid
// (storage.destroy zfs 腿的键形态;export/import 无 attempt 台账与成员
// 腿,不携带 attempt/members);越集键 typed 拒绝。
func TestStoragePoolLifecycleDetailAllowlist(t *testing.T) {
	for _, action := range []Action{ActionStorageExport, ActionStorageImportExported} {
		ev := Event{Source: SourceAPI, ActorID: "usr-admin", Action: action, Target: "spc-1", Result: ResultOK,
			Details: map[string]string{"backend": "zfs", "pool": "nsl-0123456789abcdef", "pool_guid": "13584463017994821389"}}
		if err := validateEvent(ev); err != nil {
			t.Fatalf("%s settle-fact shape rejected: %v", action, err)
		}
		for _, key := range []string{"note", "members", "attempt", "device"} {
			bad := ev
			bad.Details = map[string]string{"backend": "zfs", key: "x"}
			err := validateEvent(bad)
			if err == nil {
				t.Fatalf("%s accepted out-of-set detail key %q", action, key)
			}
			var se *errs.Error
			if !errors.As(err, &se) || se.Code != errs.CodeSchemaInvalid {
				t.Fatalf("%s out-of-set key %q error = %v, want typed SCHEMA_INVALID", action, key, err)
			}
		}
	}
}

func TestAppendTxUncertainResultWritesAndReadsBack(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	event := Event{
		Source: SourceAPI, ActorID: "usr-audit-uncertain",
		Action: ActionSearchReindex, Target: "search:enabled_folders",
		Result: ResultUncertain,
		Details: map[string]string{
			"phase": "completed", "reason": "operation_outcome_unobserved",
			"operation_id": "op-reindex-1", "scope_digest": "digest-1", "folder_count": "2",
		},
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error { return AppendTx(ctx, tx, event) }); err != nil {
		t.Fatalf("append uncertain management result: %v", err)
	}
	var action, result, details string
	if err := db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx,
			`SELECT action, result, details_json FROM audit_events WHERE target = ?`, event.Target).
			Scan(&action, &result, &details)
	}); err != nil {
		t.Fatalf("read uncertain result: %v", err)
	}
	if action != string(event.Action) || result != string(ResultUncertain) {
		t.Fatalf("read back action/result = %q/%q, want %q/%q", action, result, event.Action, ResultUncertain)
	}
	if details != `{"folder_count":"2","operation_id":"op-reindex-1","phase":"completed","reason":"operation_outcome_unobserved","scope_digest":"digest-1"}` {
		t.Fatalf("read back details = %q, want the canonical event facts", details)
	}
}

// TestV012CarriesSkeletonRows 验证 v012 对 v2 骨架的搬运:骨架期若存在
// 直插行,逐行带进新表一行不丢——白名单外 action 落 'legacy.record'
// 专用词汇,source 记 'UNKNOWN'(骨架行无来源事实),actor 文本保留在
// actor_id 供取证(§9:必要恢复证据不依赖审计文本反查,这里连反查都
// 不需要)。
func TestV012CarriesSkeletonRows(t *testing.T) {
	path := t.TempDir() + "/legacy.db"
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = raw.Close() }()
	ctx := context.Background()

	// 升序回放到 v11:骨架期 audit_events 是 v2 形状。v12 及之后的版本
	// 必须在骨架行落库后按序应用——v13(通知)起,后续迁移可能引用 v12
	// 的列形状(如 source),提前应用会假红。
	for _, m := range migrations.Chain() {
		if m.Version >= 12 {
			continue
		}
		if _, err := raw.ExecContext(ctx, m.SQL); err != nil {
			t.Fatalf("apply migration v%d: %v", m.Version, err)
		}
	}
	now := jsonx.FormatTime(time.Unix(0, 0).UTC())
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO audit_events (id, at, actor, action, target, details_json, created_at)
		 VALUES ('ae-legacy-1', ?, 'usr-root', 'some.legacy.action', '/srv/data', '{"why":"skeleton"}', ?)`,
		now, now); err != nil {
		t.Fatalf("insert v2-shape skeleton row: %v", err)
	}
	// 白名单内形状的骨架行:action 原样保留。
	if _, err := raw.ExecContext(ctx,
		`INSERT INTO audit_events (id, at, actor, action, target, details_json, created_at)
		 VALUES ('ae-legacy-2', ?, 'usr-admin', 'principal.delete', NULL, '{}', ?)`,
		now, now); err != nil {
		t.Fatalf("insert whitelisted skeleton row: %v", err)
	}

	for _, m := range migrations.Chain() {
		if m.Version >= 12 {
			if _, err := raw.ExecContext(ctx, m.SQL); err != nil {
				t.Fatalf("apply migration v%d: %v", m.Version, err)
			}
		}
	}

	var n int
	if err := raw.QueryRowContext(ctx, "SELECT count(*) FROM audit_events").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 2 {
		t.Fatalf("carried rows = %d, want 2 (no row loss in v012 rebuild)", n)
	}
	var id, source, action, target string
	if err := raw.QueryRowContext(ctx,
		`SELECT id, source, action, target FROM audit_events WHERE id = 'ae-legacy-1'`).
		Scan(&id, &source, &action, &target); err != nil {
		t.Fatalf("read legacy row 1: %v", err)
	}
	if source != "UNKNOWN" || action != "legacy.record" || target != "/srv/data" {
		t.Fatalf("legacy row mapping: source=%q action=%q target=%q", source, action, target)
	}
	if err := raw.QueryRowContext(ctx,
		`SELECT action FROM audit_events WHERE id = 'ae-legacy-2'`).Scan(&action); err != nil {
		t.Fatalf("read legacy row 2: %v", err)
	}
	if action != "principal.delete" {
		t.Fatalf("whitelisted legacy action = %q, want principal.delete", action)
	}
}

// TestV048VocabularyExtension 验收 v048 的 CHECK 扩词(naslo-duik:
// credential.remove / storage.create / share.grant / share.revoke 四词;
// notify v013_test 同族形状):
//   - 四个新词在整条迁移链应用后都写进得去(CHECK 已扩,写后必观察);
//   - 词集外动作照旧被 CHECK 拒绝(扩词不放松白名单);
//   - 既有行原样带过:v047 形状下播种老词行 → 应用 v048 重表搬迁 →
//     逐行在场一行不丢(v048 的 INSERT..SELECT 与 v044 逐字同形)。
func TestV048VocabularyExtension(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	ts := jsonx.FormatTime(time.Unix(0, 0).UTC())

	// 新词四枚逐个落库(裸 SQL 直插,不走 AppendTx 白名单——本测试钉的
	// 是 DDL CHECK,不是 Go 白名单;Go 侧由 TestVocabularyMatchesDDL 钉)。
	for _, action := range []string{
		"credential.remove", "storage.create", "share.grant", "share.revoke",
	} {
		if err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
				 VALUES (?, ?, 'API', NULL, ?, 'OK', 'x', '{}', ?)`,
				"ae-v48-"+action, ts, action, ts)
			return err
		}); err != nil {
			t.Fatalf("%s must be in the v048 audit vocabulary: %v", action, err)
		}
	}
	// 词集外动作照旧被拒。
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-v48-bad', ?, 'API', NULL, 'credential.delete', 'OK', 'x', '{}', ?)`, ts, ts)
		return err
	}); err == nil {
		t.Error("out-of-vocabulary audit action must stay refused after v048")
	}

	// 搬运零丢失:v047 形状(新词尚未入 CHECK)下播种老词行,再单步应用
	// v48,行逐行带过、action 原样。
	path := t.TempDir() + "/pre48.db"
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = raw.Close() }()
	bctx := context.Background()
	for _, m := range migrations.Chain() {
		if m.Version >= 48 {
			break
		}
		if _, err := raw.ExecContext(bctx, m.SQL); err != nil {
			t.Fatalf("apply migration v%d: %v", m.Version, err)
		}
	}
	for _, action := range []string{"storage.destroy", "role.grant", "credential.set"} {
		if _, err := raw.ExecContext(bctx,
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES (?, ?, 'WEB', 'usr-old', ?, 'OK', 't', '{}', ?)`,
			"ae-pre48-"+action, ts, action, ts); err != nil {
			t.Fatalf("seed pre-v48 row %s: %v", action, err)
		}
	}
	// 预 v048 形状下新词进不去(扩词前的白名单收紧是基线事实)。
	if _, err := raw.ExecContext(bctx,
		`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
		 VALUES ('ae-pre48-new', ?, 'API', NULL, 'share.grant', 'OK', 'x', '{}', ?)`, ts, ts); err == nil {
		t.Fatal("share.grant must be refused by the pre-v048 CHECK")
	}
	var v48SQL string
	for _, m := range migrations.Chain() {
		if m.Version == 48 {
			v48SQL = m.SQL
			break
		}
	}
	if v48SQL == "" {
		t.Fatal("migration v48 missing from the chain")
	}
	if _, err := raw.ExecContext(bctx, v48SQL); err != nil {
		t.Fatalf("apply v48: %v", err)
	}
	var n int
	if err := raw.QueryRowContext(bctx, "SELECT count(*) FROM audit_events").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 3 {
		t.Fatalf("carried rows = %d, want 3 (no row loss in v048 rebuild)", n)
	}
	var actorID string
	if err := raw.QueryRowContext(bctx,
		`SELECT actor_id FROM audit_events WHERE action = 'storage.destroy'`).Scan(&actorID); err != nil {
		t.Fatalf("read carried row: %v", err)
	}
	if actorID != "usr-old" {
		t.Fatalf("carried actor_id = %q, want verbatim usr-old", actorID)
	}
}

// TestV050VocabularyExtension 验收 v050 的 CHECK 扩词(naslo-oivm.1:
// storage.grant / storage.revoke 两词;v048 同族形状):
//   - 两个新词在整条迁移链应用后都写进得去(CHECK 已扩,写后必观察);
//   - 词集外动作照旧被 CHECK 拒绝(扩词不放松白名单);
//   - 既有行原样带过:v049 形状下播种老词行 → 应用 v050 重表搬迁 →
//     逐行在场一行不丢(v050 的 INSERT..SELECT 与 v048 逐字同形)。
func TestV050VocabularyExtension(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	ts := jsonx.FormatTime(time.Unix(0, 0).UTC())

	for _, action := range []string{"storage.grant", "storage.revoke"} {
		if err := db.Mutate(ctx, func(tx *sql.Tx) error {
			_, err := tx.ExecContext(ctx,
				`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
				 VALUES (?, ?, 'API', NULL, ?, 'OK', 'x', '{}', ?)`,
				"ae-v50-"+action, ts, action, ts)
			return err
		}); err != nil {
			t.Fatalf("%s must be in the v050 audit vocabulary: %v", action, err)
		}
	}
	if err := db.Mutate(ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(ctx,
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES ('ae-v50-bad', ?, 'API', NULL, 'storage.delete', 'OK', 'x', '{}', ?)`, ts, ts)
		return err
	}); err == nil {
		t.Error("out-of-vocabulary audit action must stay refused after v050")
	}

	// 搬运零丢失:v049 形状(新词尚未入 CHECK)下播种老词行,再单步应用
	// v50,行逐行带过、action 原样。
	path := t.TempDir() + "/pre50.db"
	raw, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatalf("open raw db: %v", err)
	}
	defer func() { _ = raw.Close() }()
	bctx := context.Background()
	for _, m := range migrations.Chain() {
		if m.Version >= 50 {
			break
		}
		if _, err := raw.ExecContext(bctx, m.SQL); err != nil {
			t.Fatalf("apply migration v%d: %v", m.Version, err)
		}
	}
	for _, action := range []string{"storage.create", "share.grant", "role.grant"} {
		if _, err := raw.ExecContext(bctx,
			`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
			 VALUES (?, ?, 'WEB', 'usr-old', ?, 'OK', 't', '{}', ?)`,
			"ae-pre50-"+action, ts, action, ts); err != nil {
			t.Fatalf("seed pre-v50 row %s: %v", action, err)
		}
	}
	if _, err := raw.ExecContext(bctx,
		`INSERT INTO audit_events (id, at, source, actor_id, action, result, target, details_json, created_at)
		 VALUES ('ae-pre50-new', ?, 'API', NULL, 'storage.grant', 'OK', 'x', '{}', ?)`, ts, ts); err == nil {
		t.Fatal("storage.grant must be refused by the pre-v050 CHECK")
	}
	var v50SQL string
	for _, m := range migrations.Chain() {
		if m.Version == 50 {
			v50SQL = m.SQL
			break
		}
	}
	if v50SQL == "" {
		t.Fatal("migration v50 missing from the chain")
	}
	if _, err := raw.ExecContext(bctx, v50SQL); err != nil {
		t.Fatalf("apply v50: %v", err)
	}
	var n int
	if err := raw.QueryRowContext(bctx, "SELECT count(*) FROM audit_events").Scan(&n); err != nil {
		t.Fatalf("count: %v", err)
	}
	if n != 3 {
		t.Fatalf("carried rows = %d, want 3 (no row loss in v050 rebuild)", n)
	}
	var actorID string
	if err := raw.QueryRowContext(bctx,
		`SELECT actor_id FROM audit_events WHERE action = 'storage.create'`).Scan(&actorID); err != nil {
		t.Fatalf("read carried row: %v", err)
	}
	if actorID != "usr-old" {
		t.Fatalf("carried actor_id = %q, want verbatim usr-old", actorID)
	}
}

// TestSyncConflictResolveDetailKeysMirrorRuntime 钉死 §12 镜像表与 sync 域
// 运行时词表(service.go syncAuditDetails)在 sync.conflict.resolve 上逐键
// 一致:completed 阶段实际写入 abandoned_count(resolveop.go
// settleResolveOperation),镜像表不得漂移(naslo-s1do)。
func TestSyncConflictResolveDetailKeysMirrorRuntime(t *testing.T) {
	keys, ok := managementDetailKeys[ActionSyncConflictResolve]
	if !ok {
		t.Fatal("managementDetailKeys missing ActionSyncConflictResolve")
	}
	for _, key := range []string{
		"selection_digest", "selection_count", "decision_summary",
		"resolved_count", "pending_count", "failed_count", "abandoned_count",
	} {
		if _, ok := keys[key]; !ok {
			t.Errorf("ActionSyncConflictResolve detail keys missing %q (sync 域运行时词表已含该键)", key)
		}
	}
	if got := len(keys); got != 7 {
		t.Errorf("ActionSyncConflictResolve detail key count = %d, want 7", got)
	}
}

func TestLifecycleDetailIsolation(t *testing.T) {
	for _, action := range []Action{ActionNativesvcStart, ActionNativesvcStop, ActionSharingGerberaDeploy, ActionSharingGerberaStop} {
		for _, key := range []string{"stderr", "host_path", "raw_config", "error_text"} {
			if err := validateEvent(Event{Source: SourceAPI, ActorID: "actor", Action: action, Result: ResultOK, Details: map[string]string{key: "private"}}); err == nil {
				t.Errorf("%s accepted %s", action, key)
			}
		}
	}
	if err := validateEvent(Event{Source: SourceAPI, ActorID: "actor", Action: ActionNativesvcStart, Result: ResultOK, Details: map[string]string{"container_state": "running"}}); err == nil {
		t.Fatal("native accepted container details")
	}
	if err := validateEvent(Event{Source: SourceAPI, ActorID: "actor", Action: ActionSharingGerberaDeploy, Result: ResultOK, Details: map[string]string{"unit": "x.service"}}); err == nil {
		t.Fatal("gerbera accepted unit details")
	}
}
