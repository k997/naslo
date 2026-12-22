package support

// export_test.go — 一次性下载 grant 钉测: NX-0508②( enforced one-shot
// + 拒绝阶梯)与 NX-0508①( 容量只计活 + tombstone 延迟 GC)移植,加上
// 持久化面的 token 卫生(identity-security.md §3 手法:哈希在场阳性
// 对照 + raw 零出现)。

import (
	"context"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

func testExporter(t *testing.T, clock *fakeClock) *Exporter {
	t.Helper()
	e, err := NewExporter(t.TempDir(), clock.Now)
	if err != nil {
		t.Fatalf("new exporter: %v", err)
	}
	return e
}

func testPayload(t *testing.T, b *Builder) []byte {
	t.Helper()
	doc, err := b.Build(context.Background(), LevelBasic)
	if err != nil {
		t.Fatalf("build payload: %v", err)
	}
	return doc
}

func mustExport(t *testing.T, e *Exporter, actor string) (GrantInfo, string) {
	t.Helper()
	info, token, err := e.Export(actor, LevelBasic, []byte(`{"format":"x"}`), time.Hour)
	if err != nil {
		t.Fatalf("export: %v", err)
	}
	return info, token
}

// --- NX-0508②: enforced one-shot ------------------------------------------

func TestDownloadGrantIsOneShot(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)
	info, token := mustExport(t, e, "usr-admin")

	payload, err := e.Open("usr-admin", info.ID, token)
	if err != nil {
		t.Fatalf("first open: %v", err)
	}
	if string(payload) != `{"format":"x"}` {
		t.Fatalf("first open payload = %q", payload)
	}

	// 同 token 第二次:CONSUMED,永不二发。
	_, err = e.Open("usr-admin", info.ID, token)
	if !errs.Is(err, CodeGrantConsumed) {
		t.Fatalf("second open err = %v, want SUPPORT_GRANT_CONSUMED", err)
	}
	// 读面诚实:consumed,不冒充 available/expired。
	st, err := e.Status("usr-admin", info.ID)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if st.Status != GrantConsumed {
		t.Fatalf("status = %q, want consumed", st.Status)
	}
	// store 不再持有 payload(消费即释放)。
	if b, rerr := os.ReadFile(filepath.Join(e.dir, GrantFileName)); rerr == nil {
		if strings.Contains(string(b), "format") && strings.Contains(string(b), `"payload":"ey`) {
			// payload 是 base64;粗查原文形态不落盘。
			t.Error("store still carries the payload after consumption")
		}
	}
}

func TestWrongTokenNeverConsumes(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)
	info, token := mustExport(t, e, "usr-admin")

	// 阶梯第二步:错 token = UNAUTHORIZED,grant 不被消费。
	for i := 0; i < 3; i++ {
		if _, err := e.Open("usr-admin", info.ID, "wrong-token-"+string(rune('a'+i))); !errs.Is(err, errs.CodeUnauthorized) {
			t.Fatalf("attempt %d: err = %v, want UNAUTHORIZED", i, err)
		}
	}
	st, err := e.Status("usr-admin", info.ID)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if st.Status != GrantAvailable {
		t.Fatalf("failed attempts consumed the grant: status = %q", st.Status)
	}
	// 之后正确 token 仍然一次可用(错 token 永不烧掉 grant)。
	if _, err := e.Open("usr-admin", info.ID, token); err != nil {
		t.Fatalf("correct token after wrong attempts: %v", err)
	}
}

func TestLadderForeignAndUnknownActorSameAnswer(t *testing.T) {
	// 阶梯第一步:他人的 id 与不存在的 id 同一回答(存在性不外泄)。
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)
	info, _ := mustExport(t, e, "usr-alice")

	_, errForeign := e.Open("usr-bob", info.ID, "whatever")
	_, errUnknown := e.Open("usr-bob", "sbg-does-not-exist", "whatever")
	if !errs.Is(errForeign, errs.CodeNotFound) || !errs.Is(errUnknown, errs.CodeNotFound) {
		t.Fatalf("foreign/unknown: %v / %v, want NOT_FOUND both", errForeign, errUnknown)
	}
	if errForeign.Error() != errUnknown.Error() {
		t.Fatalf("refusals differ (enumeration oracle):\n%q\n%q", errForeign, errUnknown)
	}
	// Status 同规。
	if _, err := e.Status("usr-bob", info.ID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("foreign status err = %v, want NOT_FOUND", err)
	}
}

func TestConsumedPrecedesExpired(t *testing.T) {
	// 阶梯定序:consumed 检查在 expired 之前——消费过的事实不因时间
	// 流逝改口。
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)
	info, token := mustExport(t, e, "usr-admin")
	if _, err := e.Open("usr-admin", info.ID, token); err != nil {
		t.Fatalf("first open: %v", err)
	}
	clock.Advance(2 * time.Hour) // 越过 TTL
	_, err := e.Open("usr-admin", info.ID, token)
	if !errs.Is(err, CodeGrantConsumed) {
		t.Fatalf("err = %v, want CONSUMED (not EXPIRED)", err)
	}
}

func TestExpiredGrantHonestStatus(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)
	info, token := mustExport(t, e, "usr-admin")

	clock.Advance(time.Hour) // 恰在 TTL:已过期
	st, err := e.Status("usr-admin", info.ID)
	if err != nil {
		t.Fatalf("status: %v", err)
	}
	if st.Status != GrantExpired {
		t.Fatalf("status at TTL = %q, want expired (三态不冒充)", st.Status)
	}
	if _, err := e.Open("usr-admin", info.ID, token); !errs.Is(err, CodeGrantExpired) {
		t.Fatalf("open err = %v, want SUPPORT_GRANT_EXPIRED", err)
	}
	// TTL 边界内侧一刻仍可用(不提前判死)。
	clock2 := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e2 := testExporter(t, clock2)
	info2, token2 := mustExport(t, e2, "usr-admin")
	clock2.Advance(time.Hour - time.Nanosecond)
	if _, err := e2.Open("usr-admin", info2.ID, token2); err != nil {
		t.Fatalf("open just before TTL: %v", err)
	}
}

// --- NX-0508①: 容量只计活 + tombstone 延迟 GC ------------------------------

func TestExportCapacityCountsLiveGrantsOnly(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)

	type grant struct {
		id, token string
	}
	var grants []grant
	for i := 0; i < MaxLiveGrants; i++ {
		info, token, err := e.Export("usr-admin", LevelBasic, []byte(`{"n":1}`), 24*time.Hour)
		if err != nil {
			t.Fatalf("export %d: %v", i, err)
		}
		grants = append(grants, grant{info.ID, token})
	}
	// 16 个活 grant 占满:第 17 个 = SERVER_BUSY。
	if _, _, err := e.Export("usr-admin", LevelBasic, []byte(`{"n":1}`), time.Hour); !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("over-capacity err = %v, want SERVER_BUSY", err)
	}
	// 全部消费掉:tombstone 不占容量,新导出立即可用(NX-0508① 的
	// 「16 次导出后永久 busy」在这里证伪)。
	for _, g := range grants {
		if _, err := e.Open("usr-admin", g.id, g.token); err != nil {
			t.Fatalf("consume %s: %v", g.id, err)
		}
	}
	if _, _, err := e.Export("usr-admin", LevelBasic, []byte(`{"n":1}`), time.Hour); err != nil {
		t.Fatalf("export after consuming all: %v", err)
	}
}

func TestExportCapacityCountsExpiredGrantsAsDead(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)
	for i := 0; i < MaxLiveGrants; i++ {
		if _, _, err := e.Export("usr-admin", LevelBasic, []byte(`{"n":1}`), time.Hour); err != nil {
			t.Fatalf("export %d: %v", i, err)
		}
	}
	clock.Advance(2 * time.Hour) // 全部过期(懒标 + payload 释放)
	if _, _, err := e.Export("usr-admin", LevelBasic, []byte(`{"n":1}`), time.Hour); err != nil {
		t.Fatalf("export after TTL sweep: %v", err)
	}
}

func TestTombstoneRetentionBoundsTheStore(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)

	// consumed tombstone:24h 内诚实 CONSUMED,期满 GC 后 NOT_FOUND。
	info, token := mustExport(t, e, "usr-alice")
	if _, err := e.Open("usr-alice", info.ID, token); err != nil {
		t.Fatalf("consume: %v", err)
	}
	clock.Advance(TombstoneRetention - time.Minute)
	if st, err := e.Status("usr-alice", info.ID); err != nil || st.Status != GrantConsumed {
		t.Fatalf("consumed tombstone before retention: %v %+v", err, st)
	}
	clock.Advance(2 * time.Minute)
	if _, err := e.Status("usr-alice", info.ID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("consumed tombstone after retention err = %v, want NOT_FOUND (GC)", err)
	}

	// available grant 长命过 consumed 的保留期:只要 TTL 未到就不删
	// (TTL 与保留期同界,故用 24h TTL;到期后 tombstone 从过期时刻
	// 起算再保 24h)。
	info2, token2, err := e.Export("usr-bob", LevelBasic, []byte(`{"n":1}`), 24*time.Hour)
	if err != nil {
		t.Fatalf("export long: %v", err)
	}
	clock.Advance(TombstoneRetention) // +24h:TTL 到,成 expired tombstone
	if st, err := e.Status("usr-bob", info2.ID); err != nil || st.Status != GrantExpired {
		t.Fatalf("expired at TTL: %v %+v", err, st)
	}
	clock.Advance(TombstoneRetention - time.Minute)
	if st, err := e.Status("usr-bob", info2.ID); err != nil || st.Status != GrantExpired {
		t.Fatalf("expired tombstone just before retention: %v %+v", err, st)
	}
	clock.Advance(2 * time.Minute)
	if _, err := e.Status("usr-bob", info2.ID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("expired tombstone err = %v, want NOT_FOUND after 24h retention", err)
	}
	_ = token2
}

// --- 校验与卫生 --------------------------------------------------------------

func TestExportValidatesInputs(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)
	if _, _, err := e.Export("", LevelBasic, []byte(`{}`), time.Hour); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty actor err = %v", err)
	}
	if _, _, err := e.Export("usr-a", Level("loud"), []byte(`{}`), time.Hour); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("bad level err = %v", err)
	}
	if _, _, err := e.Export("usr-a", LevelBasic, nil, time.Hour); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("empty payload err = %v", err)
	}
	if _, _, err := e.Export("usr-a", LevelBasic, []byte(`{}`), 0); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("zero ttl err = %v", err)
	}
	if _, _, err := e.Export("usr-a", LevelBasic, []byte(`{}`), MaxGrantTTL+time.Minute); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("over-max ttl err = %v", err)
	}
}

func TestExportBoundaryRerunsLint(t *testing.T) {
	// 导出边界是字符串真正离开系统的位置:未经 Build 的 raw 载荷在这
	// 里被整包拒绝(belt-and-suspenders,同一条 lint 线)。
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)
	raw := []byte(`{"sources":[{"name":"x","status":"failed","error":"open /home/alice/secret/notes.txt: denied"}]}`)
	if _, _, err := e.Export("usr-a", LevelBasic, raw, time.Hour); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("raw payload export err = %v, want INTERNAL (lint gate)", err)
	}
}

func TestGrantStoreKeepsHashOnly(t *testing.T) {
	// token 卫生(identity-security.md §3 手法):store 字节里哈希在
	// 场(阳性对照:证明读的是真字节、写真的落了),raw token 零出现。
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	e := testExporter(t, clock)
	_, token := mustExport(t, e, "usr-admin")

	b, err := os.ReadFile(filepath.Join(e.dir, GrantFileName))
	if err != nil {
		t.Fatalf("read store: %v", err)
	}
	if strings.Contains(string(b), token) {
		t.Fatal("grant store carries the raw token; only its SHA-256 may rest")
	}
	if !strings.Contains(string(b), grantTokenHash(token)) {
		t.Fatal("positive control failed: token hash absent from store; the clean verdict above is void")
	}
}

func TestGrantStoreSurvivesRestart(t *testing.T) {
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	dir := t.TempDir()
	e, err := NewExporter(dir, clock.Now)
	if err != nil {
		t.Fatalf("exporter: %v", err)
	}
	info, token := mustExport(t, e, "usr-admin")
	if _, err := e.Open("usr-admin", info.ID, token); err != nil {
		t.Fatalf("consume: %v", err)
	}

	// 「重启」:同一目录新开 Exporter,同一时钟。consumed 仍 consumed。
	e2, err := NewExporter(dir, clock.Now)
	if err != nil {
		t.Fatalf("reopened exporter: %v", err)
	}
	st, err := e2.Status("usr-admin", info.ID)
	if err != nil {
		t.Fatalf("status after restart: %v", err)
	}
	if st.Status != GrantConsumed {
		t.Fatalf("status after restart = %q, want consumed (一次性语义跨重启)", st.Status)
	}
	if _, err := e2.Open("usr-admin", info.ID, token); !errs.Is(err, CodeGrantConsumed) {
		t.Fatalf("open after restart err = %v, want CONSUMED", err)
	}
}

func TestGrantStoreRejectsCorruptDocument(t *testing.T) {
	// 半份/异形 store 文档 fail-closed 拒绝,绝不当作空 store 继续跑。
	clock := newFakeClock(time.Date(2026, 10, 5, 12, 0, 0, 0, time.UTC))
	dir := t.TempDir()
	if err := os.WriteFile(filepath.Join(dir, GrantFileName), []byte(`{"format":1,"grants":[`), 0o600); err != nil {
		t.Fatal(err)
	}
	e, err := NewExporter(dir, clock.Now)
	if err != nil {
		t.Fatalf("exporter: %v", err)
	}
	if _, err := e.Status("usr-a", "sbg-x"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("truncated store err = %v, want SCHEMA_INVALID", err)
	}
	if _, _, err := e.Export("usr-a", LevelBasic, []byte(`{}`), time.Hour); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("export against corrupt store err = %v, want SCHEMA_INVALID", err)
	}
}
