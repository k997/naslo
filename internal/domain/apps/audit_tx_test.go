package apps

import (
	"context"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

type appsAuditTestEvent struct {
	Source  string
	Actor   string
	Action  string
	Result  string
	Target  string
	Details map[string]string
}

func readAppsAuditEvents(t *testing.T, h *harness) []appsAuditTestEvent {
	t.Helper()
	var events []appsAuditTestEvent
	err := h.db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(), `SELECT source, actor_id, action, result, target, details_json
			FROM audit_events ORDER BY rowid`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var event appsAuditTestEvent
			var actor sql.NullString
			var details string
			if err := rows.Scan(&event.Source, &actor, &event.Action, &event.Result, &event.Target, &details); err != nil {
				return err
			}
			if actor.Valid {
				event.Actor = actor.String
			}
			if err := json.Unmarshal([]byte(details), &event.Details); err != nil {
				return err
			}
			events = append(events, event)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read app audit events: %v", err)
	}
	return events
}

func countAppsAuditAction(events []appsAuditTestEvent, action string) int {
	count := 0
	for _, event := range events {
		if event.Action == action {
			count++
		}
	}
	return count
}

// TestAppsAuditDetailKeysMatchAuditDomain pins the private per-action details
// allowlist (and the private public-key copy) to the audit domain's exported
// single source: exact set equality per action, so neither side can widen or
// narrow a key set unilaterally (naslo-5s1l — the private copy once grew
// residual_volumes/residual_volume_count while the central copy stayed stale).
func TestAppsAuditDetailKeysMatchAuditDomain(t *testing.T) {
	for action, keys := range appsAuditDetailKeys {
		want, scoped := audit.ManagementDetailKeys(audit.Action(action))
		if !scoped {
			t.Fatalf("apps audits %q, but the audit domain has no §12 entry for it", action)
		}
		for key := range keys {
			if _, ok := want[key]; !ok {
				t.Errorf("app action %s allows key %q outside the audit domain §12 allowlist", action, key)
			}
		}
		for key := range want {
			if !keys[key] {
				t.Errorf("app action %s is missing §12 allowlist key %q pinned by the audit domain", action, key)
			}
		}
	}
	public := audit.PublicManagementDetailKeys()
	for key := range appsAuditPublicDetailKeys {
		if _, ok := public[key]; !ok {
			t.Errorf("apps public detail key %q is outside the audit domain public set", key)
		}
	}
	for key := range public {
		if !appsAuditPublicDetailKeys[key] {
			t.Errorf("apps public detail key set is missing audit domain public key %q", key)
		}
	}
}

func TestAppsAuditActionVocabularyMatchesAuditDomain(t *testing.T) {
	got := map[string]string{
		"catalog.add":      auditActionAppCatalogSourceAdd,
		"catalog.remove":   auditActionAppCatalogSourceRemove,
		"install":          auditActionAppInstall,
		"start":            auditActionAppStart,
		"stop":             auditActionAppStop,
		"upgrade":          auditActionAppUpgrade,
		"uninstall":        auditActionAppUninstall,
		"data.delete":      auditActionAppDataDelete,
		"compose.import":   auditActionAppComposeImport,
		"compose.takeover": auditActionAppComposeTakeover,
	}
	want := map[string]string{
		"catalog.add":      string(audit.ActionAppCatalogSourceAdd),
		"catalog.remove":   string(audit.ActionAppCatalogSourceRemove),
		"install":          string(audit.ActionAppInstall),
		"start":            string(audit.ActionAppStart),
		"stop":             string(audit.ActionAppStop),
		"upgrade":          string(audit.ActionAppUpgrade),
		"uninstall":        string(audit.ActionAppUninstall),
		"data.delete":      string(audit.ActionAppDataDelete),
		"compose.import":   string(audit.ActionAppComposeImport),
		"compose.takeover": string(audit.ActionAppComposeTakeover),
	}
	for name, action := range got {
		if action != want[name] {
			t.Errorf("%s action = %q, audit domain has %q", name, action, want[name])
		}
	}
}

func TestCatalogSourceAuditUsesReadBackFactsAndRollsBackWithWrite(t *testing.T) {
	h := newHarness(t)
	catalog, err := NewCatalog(CatalogDeps{Service: h.svc})
	if err != nil {
		t.Fatal(err)
	}
	ctx := context.Background()
	caller := AuditContext{Source: auditSourceAPI, ActorID: "usr-admin"}
	const sourceURL = "https://catalog.example:8443/private/index.json?token=must-not-leak"
	source, err := catalog.AddSource(ctx, CatalogSourceSpec{Name: "private catalog", URL: sourceURL}, OriginUser, caller)
	if err != nil {
		t.Fatalf("add catalog source: %v", err)
	}
	if err := catalog.RemoveSourceAudited(ctx, source.UID, caller); err != nil {
		t.Fatalf("remove catalog source: %v", err)
	}
	var remaining int
	if err := h.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, "SELECT count(*) FROM app_catalog_sources WHERE id = ?", source.UID).Scan(&remaining)
	}); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("removed source rows = %d, want zero", remaining)
	}

	events := readAppsAuditEvents(t, h)
	if len(events) != 2 {
		t.Fatalf("catalog audit event count = %d, want add and remove", len(events))
	}
	for i, action := range []string{auditActionAppCatalogSourceAdd, auditActionAppCatalogSourceRemove} {
		event := events[i]
		if event.Source != auditSourceAPI || event.Actor != caller.ActorID || event.Action != action ||
			event.Result != auditResultOK || event.Target != source.UID || event.Details["phase"] != "completed" ||
			event.Details["source_kind"] != SourceThirdParty || event.Details["source_origin"] != "https://catalog.example:8443" {
			t.Fatalf("catalog event %d = %+v", i, event)
		}
		encoded, _ := json.Marshal(event.Details)
		if string(encoded) == "" || containsAnyAuditText(string(encoded), "private", "index.json", "token", "must-not-leak") {
			t.Fatalf("catalog event leaked URL details: %s", encoded)
		}
	}

	// A missing authenticated actor makes the transactional audit invalid;
	// the catalog row and event must both roll back.
	_, err = catalog.AddSource(ctx, CatalogSourceSpec{Name: "rollback", URL: "https://rollback.example/index.json"}, OriginUser,
		AuditContext{Source: auditSourceAPI})
	if err == nil {
		t.Fatal("source add without an actor unexpectedly succeeded")
	}
	if err := h.db.Read(ctx, func(q sqlite.Querier) error {
		return q.QueryRowContext(ctx, "SELECT count(*) FROM app_catalog_sources").Scan(&remaining)
	}); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Fatalf("catalog source insert survived audit rollback: %d rows", remaining)
	}
	if got := len(readAppsAuditEvents(t, h)); got != 2 {
		t.Fatalf("failed source write added an audit event: count=%d", got)
	}
}

func TestAppInstallAndLifecycleAuditFollowDatabaseAndRuntimeReadBack(t *testing.T) {
	h := newHarness(t)
	ctx := context.Background()
	caller := AuditContext{Source: auditSourceAPI, ActorID: "usr-admin"}
	app, err := h.svc.installWithAudit(ctx, InstallSpec{
		Name: "audited-app", Kind: KindGeneric,
		ComposeContent: "services:\n  web:\n    image: nginx:1.27\n",
	}, appInstallAudit{caller: caller, action: auditActionAppInstall, details: map[string]string{
		"source_ref": "catalog:entry", "app_kind": KindGeneric, "target_version": "1.2.3",
	}})
	if err != nil {
		t.Fatalf("audited install: %v", err)
	}
	runtime := &fakeRuntime{
		up: func(uid string) RuntimeReceipt {
			return okReceipt("up", uid, ServiceState{Service: "web", Image: "nginx:1.27", State: "running"})
		},
		down: func(uid string) RuntimeReceipt {
			return okReceipt("down", uid)
		},
		ps: func(uid string) RuntimeReceipt {
			return okReceipt("ps", uid, ServiceState{Service: "web", Image: "nginx:1.27", State: "running"})
		},
		upgrade: func(uid string) RuntimeReceipt {
			return okReceipt("upgrade", uid, ServiceState{Service: "web", Image: "nginx:1.28", State: "running"})
		},
	}
	h.installRuntime(runtime)
	if _, err := h.svc.Start(ctx, app.UID, caller); err != nil {
		t.Fatalf("start: %v", err)
	}
	if _, err := h.svc.Stop(ctx, app.UID, caller); err != nil {
		t.Fatalf("stop: %v", err)
	}
	if _, err := h.svc.Upgrade(ctx, app.UID, app.EntityVersion, true, caller); err != nil {
		t.Fatalf("upgrade: %v", err)
	}
	callCount := len(runtime.calls)
	if _, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion+1, caller); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale uninstall version error = %v, want VERSION_CONFLICT", err)
	}
	if len(runtime.calls) != callCount {
		t.Fatalf("stale uninstall reached runtime: before=%v after=%v", callCount, runtime.calls)
	}
	writeFile(t, filepath.Join(app.DataDir, "keep-uninstall"), "preserved")
	uninstalled, err := h.svc.Uninstall(ctx, app.UID, app.EntityVersion, caller)
	if err != nil {
		t.Fatalf("uninstall: %v", err)
	}
	if _, err := os.Stat(filepath.Join(app.DataDir, "keep-uninstall")); err != nil {
		t.Fatalf("uninstall did not preserve app data: %v", err)
	}
	if _, err := h.svc.DeleteData(ctx, app.UID, uninstalled.EntityVersion-1, true, caller); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale data-delete version error = %v, want VERSION_CONFLICT", err)
	}
	if _, err := os.Stat(filepath.Join(app.DataDir, "keep-uninstall")); err != nil {
		t.Fatalf("stale data-delete confirmation touched app data: %v", err)
	}
	destroyed, err := h.svc.DeleteData(ctx, app.UID, uninstalled.EntityVersion, true, caller)
	if err != nil {
		t.Fatalf("delete app data: %v", err)
	}
	if destroyed.App.DataDestroyedAt.IsZero() || destroyed.App.EntityVersion != uninstalled.EntityVersion+1 {
		t.Fatalf("deleted app record = %+v", destroyed)
	}
	if _, err := os.Stat(app.DataDir); !os.IsNotExist(err) {
		t.Fatalf("app data still present after delete: %v", err)
	}

	events := readAppsAuditEvents(t, h)
	var byAction = map[string][]appsAuditTestEvent{}
	for _, event := range events {
		byAction[event.Action] = append(byAction[event.Action], event)
		if event.Source != auditSourceAPI || event.Actor != caller.ActorID || event.Target != app.UID {
			t.Fatalf("event lost caller or app identity: %+v", event)
		}
	}
	for _, action := range []string{
		auditActionAppInstall, auditActionAppStart, auditActionAppStop,
		auditActionAppUpgrade, auditActionAppUninstall, auditActionAppDataDelete,
	} {
		wantCount := 2
		phaseOffset := 0
		if action == auditActionAppUninstall || action == auditActionAppDataDelete {
			wantCount = 3
			phaseOffset = 1
			if byAction[action][0].Result != auditResultDenied || byAction[action][0].Details["phase"] != "preflight" {
				t.Fatalf("%s stale-version event = %+v", action, byAction[action][0])
			}
		}
		if len(byAction[action]) != wantCount {
			t.Fatalf("%s events = %+v, want %d events", action, byAction[action], wantCount)
		}
		if byAction[action][phaseOffset].Details["phase"] != "authorized" || byAction[action][phaseOffset+1].Details["phase"] != "completed" {
			t.Fatalf("%s phases = %+v", action, byAction[action])
		}
	}
	if byAction[auditActionAppStart][1].Details["observed_state"] != "running" ||
		byAction[auditActionAppStop][1].Details["observed_state"] != "absent" {
		t.Fatalf("start/stop read-back states = %+v / %+v", byAction[auditActionAppStart], byAction[auditActionAppStop])
	}
	if byAction[auditActionAppUpgrade][0].Details["prior_version"] != "1.27" ||
		byAction[auditActionAppUpgrade][1].Details["observed_version"] != "1.28" ||
		byAction[auditActionAppUpgrade][1].Details["target_version"] != "" {
		t.Fatalf("upgrade version facts = %+v", byAction[auditActionAppUpgrade])
	}
	uninstallCompletion := byAction[auditActionAppUninstall][2]
	if uninstallCompletion.Details["expected_version"] != "1" ||
		uninstallCompletion.Details["observed_version"] != "2" ||
		uninstallCompletion.Details["data_preserved"] != "true" {
		t.Fatalf("uninstall completion = %+v", uninstallCompletion)
	}
	deleteDetails := byAction[auditActionAppDataDelete][2].Details
	if deleteDetails["data_absent"] != "true" || deleteDetails["expected_version"] != "2" || deleteDetails["observed_version"] != "3" {
		t.Fatalf("data deletion completion = %+v", deleteDetails)
	}
	if _, err := hex.DecodeString(deleteDetails["data_scope_digest"]); err != nil || len(deleteDetails["data_scope_digest"]) != 64 {
		t.Fatalf("data scope digest = %q, want non-secret sha256", deleteDetails["data_scope_digest"])
	}
}

func TestComposeImportAuditUsesOnlyDeclarationProjection(t *testing.T) {
	h := newHarness(t)
	composePath := filepath.Join(t.TempDir(), "compose.yaml")
	const compose = "services:\n  app:\n    image: alpine:3.20\n    environment:\n      DB_PASSWORD: never-log-this\n    volumes:\n      - /private/host/path:/data:ro\n"
	writeFile(t, composePath, compose)
	h.svc.observer = okObserver(EngineContainer{
		ID: "bbbbbbbbbbbb", Name: "external-stack-1", Image: "alpine:3.20", State: "running",
		Project: "observed-project", ComposePath: composePath,
	})
	app, err := h.svc.ImportRunning(context.Background(), ImportRunningSpec{
		Name: "external-stack", ComposePath: composePath, Project: "observed-project",
		ContainerIDs: []string{"bbbbbbbbbbbb"},
	}, AuditContext{Source: auditSourceAPI, ActorID: "usr-admin"})
	if err != nil {
		t.Fatalf("audited compose import: %v", err)
	}
	events := readAppsAuditEvents(t, h)
	if len(events) != 2 {
		t.Fatalf("compose import emitted %d events, want authorization and completion", len(events))
	}
	for _, event := range events {
		if event.Action != auditActionAppComposeImport || event.Target != app.UID ||
			event.Details["project_ref"] != "observed-project" || event.Details["source_kind"] != "running_compose" {
			t.Fatalf("compose import emitted wrong action or target: %+v", event)
		}
		encoded, _ := json.Marshal(event.Details)
		if containsAnyAuditText(string(encoded), "never-log-this", "/private/host/path", composePath) {
			t.Fatalf("compose audit leaked a secret or host path: %s", encoded)
		}
		if event.Details["declaration_digest"] == "" {
			t.Fatalf("compose audit omitted its declaration digest: %+v", event)
		}
	}
}

func containsAnyAuditText(value string, fragments ...string) bool {
	for _, fragment := range fragments {
		if strings.Contains(value, fragment) {
			return true
		}
	}
	return false
}
