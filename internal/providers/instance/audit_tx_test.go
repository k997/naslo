package instance

import (
	"context"
	"encoding/json"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

var auditCaller = AuditContext{Source: "API", ActorID: "u-admin"}

func auditFixture(t *testing.T, db *sqlite.DB) Record {
	t.Helper()
	rec, _, err := Register(context.Background(), db, Spec{
		UID: "pin-audit000000000000000ab", Provider: "smb", BackendIdentity: "fp-smb-audit",
		Creation: CreationExternal,
	})
	if err != nil {
		t.Fatalf("register fixture: %v", err)
	}
	return rec
}

func auditEvents(t *testing.T, db *sqlite.DB, action string) []opdb.ListAuditEventsRow {
	t.Helper()
	var rows []opdb.ListAuditEventsRow
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		rows, err = opdb.New(sqlite.ReadOnly{Querier: q}).ListAuditEvents(context.Background(),
			opdb.ListAuditEventsParams{
				FromAt: "", ToAt: "", Action: action, Source: "", Result: "",
				AfterAt: "", AfterID: "", PageLimit: 200,
			})
		return err
	})
	if err != nil {
		t.Fatalf("list audit events %s: %v", action, err)
	}
	return rows
}

func auditDetails(t *testing.T, row opdb.ListAuditEventsRow) map[string]string {
	t.Helper()
	var d map[string]string
	if err := json.Unmarshal([]byte(row.DetailsJson), &d); err != nil {
		t.Fatalf("decode details %s: %v", row.DetailsJson, err)
	}
	return d
}

func TestRegisterAuditFailureRollsBackRegistration(t *testing.T) {
	db := mustOpenDB(t)
	_, _, err := Register(context.Background(), db, Spec{
		Provider: "nativesvc", BackendIdentity: "fp-rollback", Creation: CreationExternal,
	}, RegisterAudit{Caller: auditCaller, Action: "weird.unknown.action", Details: map[string]string{}})
	if err == nil {
		t.Fatal("a non-whitelisted audit action must fail the registration")
	}
	if _, err := Resolve(context.Background(), db, "pin-rollback0000000000000a"); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("resolve after rollback = %v, want NOT_FOUND (the row rolled back with the event)", err)
	}
	if n := len(auditEvents(t, db, "weird.unknown.action")); n != 0 {
		t.Fatalf("rejected events = %d, want 0", n)
	}
}

func TestRetireAuditRecordsPreservationWithoutScopes(t *testing.T) {
	db := mustOpenDB(t)
	rec := auditFixture(t, db)
	retired, err := Retire(context.Background(), db, rec.UID, RetireAudit{
		Caller: auditCaller,
		Action: "nativesvc.retire",
		Details: func(retired Record) map[string]string {
			d := map[string]string{
				"identity_ref":       retired.BackendIdentity,
				"removed_scopes":     "",
				"resource_preserved": "true",
			}
			d["unit"] = "naslo-audit.service"
			return d
		},
	})
	if err != nil || retired.UID != rec.UID {
		t.Fatalf("retire = %+v/%v", retired, err)
	}
	rows := auditEvents(t, db, "nativesvc.retire")
	if len(rows) != 1 {
		t.Fatalf("nativesvc.retire events = %d, want 1", len(rows))
	}
	d := auditDetails(t, rows[0])
	want := map[string]string{
		"unit":               "naslo-audit.service",
		"identity_ref":       "fp-smb-audit",
		"removed_scopes":     "",
		"resource_preserved": "true",
	}
	for k, v := range want {
		if d[k] != v {
			t.Fatalf("retire details[%s] = %q, want %q (full details %v)", k, d[k], v, d)
		}
	}
	if len(d) != len(want) {
		t.Fatalf("retire details = %v, want exactly the §12 key set %v", d, want)
	}
}

func TestRegisterAuditRidesRegistrationTransaction(t *testing.T) {
	db := mustOpenDB(t)
	spec := Spec{UID: "pin-audit000000000000000ab", Provider: "nativesvc",
		BackendIdentity: "fp-native-audit", Creation: CreationExternal}
	rec, outcome, err := Register(context.Background(), db, spec, RegisterAudit{
		Caller: auditCaller,
		Action: "nativesvc.register",
		Details: map[string]string{
			"unit":         "naslo-audit.service",
			"identity_ref": "fp-native-audit",
		},
	})
	if err != nil || outcome != OutcomeRegistered {
		t.Fatalf("register = %s/%v", outcome, err)
	}
	rows := auditEvents(t, db, "nativesvc.register")
	if len(rows) != 1 {
		t.Fatalf("nativesvc.register events = %d, want 1", len(rows))
	}
	if rows[0].Target != rec.UID || rows[0].Source != "API" || rows[0].ActorID != "u-admin" {
		t.Fatalf("event = %+v", rows[0])
	}
	if d := auditDetails(t, rows[0]); d["unit"] != "naslo-audit.service" || d["identity_ref"] != "fp-native-audit" {
		t.Fatalf("details = %v", d)
	}
	// 复认(同 Provider 同指纹)即使带审计参数也不发射。
	if _, outcome, err := Register(context.Background(), db, spec, RegisterAudit{
		Caller: auditCaller, Action: "nativesvc.register",
		Details: map[string]string{"unit": "naslo-audit.service", "identity_ref": "fp-native-audit"},
	}); err != nil || outcome != OutcomeReused {
		t.Fatalf("re-register = %s/%v", outcome, err)
	}
	if n := len(auditEvents(t, db, "nativesvc.register")); n != 1 {
		t.Fatalf("events after reuse = %d, want 1 (a reuse records no registration fact)", n)
	}
}

func TestRetireAuditFailureRollsBackRetire(t *testing.T) {
	db := mustOpenDB(t)
	rec := auditFixture(t, db)
	_, err := Retire(context.Background(), db, rec.UID, RetireAudit{
		Caller: auditCaller, Action: "weird.unknown.action", // 白名单外:typed 拒绝
		Details: func(Record) map[string]string { return map[string]string{} },
	})
	if err == nil {
		t.Fatal("a non-whitelisted retire audit action must fail the retire")
	}
	if _, err := Resolve(context.Background(), db, rec.UID); err != nil {
		t.Fatalf("resolve after failed retire = %v, want the row restored by the rollback", err)
	}
	if n := len(auditEvents(t, db, "nativesvc.retire")); n != 0 {
		t.Fatalf("events after rollback = %d, want 0", n)
	}
}

func TestAuditDetailsExcludeCredentialMaterial(t *testing.T) {
	db := mustOpenDB(t)
	rec := auditFixture(t, db)
	if _, _, err := Register(context.Background(), db, Spec{
		UID: "pin-audit000000000000000cd", Provider: "nativesvc",
		BackendIdentity: "fp-native-register", Creation: CreationExternal,
	}, RegisterAudit{Caller: auditCaller, Action: "nativesvc.register",
		Details: map[string]string{"unit": "naslo-pin.service", "identity_ref": "fp-native-register"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := Retire(context.Background(), db, rec.UID, RetireAudit{
		Caller: auditCaller, Action: "nativesvc.retire",
		Details: func(r Record) map[string]string {
			return map[string]string{"unit": "naslo-pin.service",
				"identity_ref": r.BackendIdentity, "removed_scopes": "",
				"resource_preserved": "true"}
		},
	}); err != nil {
		t.Fatal(err)
	}
	want := map[string]map[string]string{
		"nativesvc.register": {"unit": "naslo-pin.service", "identity_ref": "fp-native-register"},
		// 退役授权存储后，新事件的 removed_scopes 保持兼容空值
		// (历史非空审计保持原样；现行退场不再清理授权行)
		//
		"nativesvc.retire": {"unit": "naslo-pin.service", "identity_ref": "fp-smb-audit", "removed_scopes": "", "resource_preserved": "true"},
	}
	for action, expected := range want {
		rows := auditEvents(t, db, action)
		if len(rows) != 1 {
			t.Fatalf("%s events = %d, want 1", action, len(rows))
		}
		d := auditDetails(t, rows[0])
		if len(d) != len(expected) {
			t.Fatalf("%s details = %v, want exactly %v", action, d, expected)
		}
		for k, v := range expected {
			if d[k] != v {
				t.Fatalf("%s details[%s] = %q, want %q", action, k, d[k], v)
			}
		}
		for k := range d {
			for _, secret := range []string{"password", "token", "secret", "credential", "cookie", "apikey", "seed", "private_key"} {
				if strings.Contains(k, secret) {
					t.Fatalf("%s details key %q is secret-shaped", action, k)
				}
			}
		}
	}
}
