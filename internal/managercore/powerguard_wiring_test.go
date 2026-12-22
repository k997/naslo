package managercore

// powerguard_wiring_test.go — naslo-d6cch 钉测:UPS 安全关机的生产装配。
// 域库(power_guard 决策真值表 / nut 客户端)此前两条装配线都传 nil,
// Guard/PowerOff 全仓零消费者;本文件钉三件事:
//
//   - 健康快照携带 UPS 观察(/api/v1/status 的 ups 轴在装配后出现);
//   - 注入 FSD 观察 → Guard 触发 OnStop(装配的停止腿),审计行如实落
//     system.power;
//   - 审计写失败不阻止停止(§10「数据库写入失败不能阻止已明确必要的
//     本机安全动作」)。
//
// 停止腿恒由测试注入(OnGuardStop),绝不执行真实 shutdown;NUT 观察源
// 亦为脚本观察者,不碰真实网络。

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/system"
	"naslo/internal/sqlite"
)

// powerScriptedObserver 是可切换的 UPS 观察源(装配注入缝;不碰网络)。
type powerScriptedObserver struct {
	mu  sync.Mutex
	obs system.Observation
}

func (o *powerScriptedObserver) Observe(context.Context) system.Observation {
	o.mu.Lock()
	defer o.mu.Unlock()
	obs := o.obs
	if obs.ObservedAt.IsZero() {
		obs.ObservedAt = time.Now()
	}
	return obs
}

func (o *powerScriptedObserver) set(obs system.Observation) {
	o.mu.Lock()
	defer o.mu.Unlock()
	o.obs = obs
}

func freshPowerObs(condition system.Condition, raw string) system.Observation {
	return system.Observation{
		Condition: condition, RawStatus: raw, UpsName: "lab-ups",
		ObservedAt: time.Now(),
	}
}

// TestManagerHealthSnapshotCarriesUPSAxis 钉 UPS 观察进入健康快照(修前
// healthSource 以 nil UPS 装配,UPS 恒为 nil,status 的 ups 轴恒缺席)。
// 观察源缺席时客户端仍产出 typed UNKNOWN——「不可观察」也是有轴的事实。
func TestManagerHealthSnapshotCarriesUPSAxis(t *testing.T) {
	dir := t.TempDir()
	obs := &powerScriptedObserver{}
	obs.set(freshPowerObs(system.ConditionOnline, "OL"))
	asm, err := Build(AssemblyConfig{
		DataDir: dir, Version: "test-manager", ServiceToken: testServiceToken,
		CoreURL: deadCoreURL(t), UPS: obs,
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })

	ctx, cancel := context.WithTimeout(context.Background(), 10*time.Second)
	defer cancel()
	snap, err := asm.health.Get(ctx)
	if err != nil {
		t.Fatalf("health refresh: %v", err)
	}
	if !snap.Known {
		t.Fatalf("health snapshot not known after a forced refresh")
	}
	if snap.Value.UPS == nil {
		t.Fatalf("manager health snapshot carries no UPS observation: the status ups axis can never appear")
	}
	if snap.Value.UPS.Condition != system.ConditionOnline {
		t.Fatalf("UPS condition = %q, want ONLINE", snap.Value.UPS.Condition)
	}

	// 传输面:装配后的 /api/v1/status 携带 ups 轴(admin 门)。
	rec := doManager(t, asm.Handler, http.MethodGet, "/api/v1/status", "", adminHeaders(), "")
	if rec.Code != http.StatusOK {
		t.Fatalf("GET /api/v1/status = %d body %s", rec.Code, rec.Body.String())
	}
	var view struct {
		UPS *struct {
			Condition string `json:"condition"`
			UpsName   string `json:"upsName"`
		} `json:"ups"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &view); err != nil {
		t.Fatalf("decode status view: %v", err)
	}
	if view.UPS == nil || view.UPS.Condition != string(system.ConditionOnline) {
		t.Fatalf("status ups axis = %+v, want ONLINE observation", view.UPS)
	}
}

// TestManagerUPSGuardStopsOnceOnForcedShutdown 钉装配的 stop 腿:注入 FSD
// 观察 → Guard 判定 ActionStop → OnStop 恰好一次,决策与结算审计行落地。
func TestManagerUPSGuardStopsOnceOnForcedShutdown(t *testing.T) {
	dir := t.TempDir()
	obs := &powerScriptedObserver{}
	obs.set(freshPowerObs(system.ConditionForcedShutdown, "FSD"))
	stopped := make(chan system.Observation, 4)
	asm, err := Build(AssemblyConfig{
		DataDir: dir, Version: "test-manager", ServiceToken: testServiceToken,
		CoreURL: deadCoreURL(t), UPS: obs,
		OnGuardStop: func(o system.Observation, reason string) { stopped <- o },
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	// 节律收窄到毫秒级:测试盯的是决策链(观察→判定→停止),不是
	// 生产 5s 节律本身;事件等待仍有上限,不用 sleep 断言。
	asm.guard.Interval = 10 * time.Millisecond
	asm.guard.Freshness = time.Minute

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel(); _ = asm.Close() })
	if err := asm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	select {
	case o := <-stopped:
		if o.Condition != system.ConditionForcedShutdown {
			t.Fatalf("OnStop observation = %q, want FORCED_SHUTDOWN", o.Condition)
		}
	case <-time.After(10 * time.Second):
		t.Fatalf("FSD observation never reached the wired stop leg: the manager guard is not assembled")
	}
	// 第二次 critical 不再触发(Guard 生命周期恰好一次)。
	select {
	case <-stopped:
		t.Fatalf("guard fired OnStop more than once")
	case <-time.After(100 * time.Millisecond):
	}

	// 审计:决策行(authorized)与结算行(completed)各一条,system.power。
	rows := readManagerPowerAudit(t, asm.db)
	if len(rows) < 2 {
		t.Fatalf("power audit rows = %d (%+v), want authorized + completed", len(rows), rows)
	}
	if rows[0].phase != "authorized" || rows[0].result != "OK" {
		t.Fatalf("first power audit row = %+v, want authorized/OK", rows[0])
	}
	last := rows[len(rows)-1]
	if last.phase != "completed" || last.result != "OK" {
		t.Fatalf("settlement power audit row = %+v, want completed/OK", last)
	}
}

// TestManagerUPSGuardStopProceedsWhenAuditFails 钉 §10 硬要求:审计写失败
// 不得换走 fail-safe 动作。库在 FSD 见诸观察之前关闭,审计必失败。
func TestManagerUPSGuardStopProceedsWhenAuditFails(t *testing.T) {
	dir := t.TempDir()
	obs := &powerScriptedObserver{}
	obs.set(freshPowerObs(system.ConditionOnline, "OL"))
	stopped := make(chan struct{}, 4)
	asm, err := Build(AssemblyConfig{
		DataDir: dir, Version: "test-manager", ServiceToken: testServiceToken,
		CoreURL: deadCoreURL(t), UPS: obs,
		OnGuardStop: func(system.Observation, string) { stopped <- struct{}{} },
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	asm.guard.Interval = 10 * time.Millisecond
	asm.guard.Freshness = time.Minute

	ctx, cancel := context.WithCancel(context.Background())
	t.Cleanup(func() { cancel() })
	if err := asm.Start(ctx); err != nil {
		t.Fatalf("Start: %v", err)
	}
	// 关库先于 FSD 切换:此后任何一轮观察的审计写都必然失败。
	if err := asm.db.Close(); err != nil {
		t.Fatalf("close manager db: %v", err)
	}
	obs.set(freshPowerObs(system.ConditionForcedShutdown, "FSD"))
	select {
	case <-stopped:
	case <-time.After(10 * time.Second):
		t.Fatalf("audit write failure blocked the fail-safe stop")
	}
}

// managerPowerAuditRow 是审计行的测试投影。
type managerPowerAuditRow struct {
	result string
	phase  string
	detail map[string]string
}

func readManagerPowerAudit(t *testing.T, db *sqlite.DB) []managerPowerAuditRow {
	t.Helper()
	var out []managerPowerAuditRow
	err := db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(),
			`SELECT result, details_json FROM audit_events WHERE action = 'system.power' ORDER BY rowid`)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var row managerPowerAuditRow
			var details string
			var raw sql.NullString
			if err := rows.Scan(&row.result, &raw); err != nil {
				return err
			}
			if raw.Valid {
				details = raw.String
			}
			if err := json.Unmarshal([]byte(details), &row.detail); err != nil {
				return err
			}
			row.phase = row.detail["phase"]
			out = append(out, row)
		}
		return rows.Err()
	})
	if err != nil {
		t.Fatalf("read power audit rows: %v", err)
	}
	return out
}
