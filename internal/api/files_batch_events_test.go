//go:build linux

package api

// files_batch_events_test.go — Operation 终态 files.changed 发布钉测
// (naslo-nro6f)。钉的形状:
//
//	终态迁移(succeeded/failed/cancelled)才发布;queued/running 进度帧
//	与 interrupted(§9 非终态,结果不明)不发布;
//	逐项证据折叠:copy → 目标父目录;move → 源 + 目标父目录;delete →
//	源父目录;DONE 与 UNRESOLVED 项贡献,FAILED 项零贡献(全败无帧);
//	每目录一帧(单操作去重,first-seen 序);
//	files.trash.purge 与未注册 kind 不发布;载荷不可解码跳过;
//	证据通道失效跳过不发(诚实降级,绝不臆造帧);
//	全链竖切:真域 Service + 真 runner(带 bus)+ 适配器同形状证据面,
//	经 HTTP 批端点提交的 copy 在终态发布去重后的目录帧。
//
// 词汇纪律的钉测面:operation.changed 的 wire 字面量(topic/event 名/终态
// 词)在本包钉住,与 internal/operation/state.go 各由己方测试守卫。

import (
	"context"
	"encoding/json"
	"net/http"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/events"
	"naslo/internal/jsonx"
	"naslo/internal/operation"
	"naslo/internal/testutil"
)

// --- affectedDirsOfItems 的逐项折叠矩阵 ---------------------------------------

func TestAffectedDirsOfItems(t *testing.T) {
	cases := []struct {
		name  string
		items []FilesBatchItemEvidence
		want  [][2]string
	}{
		{
			name: "copy contributes destination parent only",
			items: []FilesBatchItemEvidence{
				{OpKind: FilesKindCopy, DstRootID: "sp2", DstRel: "out/a.bin", State: filesItemStateDone},
			},
			want: [][2]string{{"sp2", "out"}},
		},
		{
			name: "move contributes source and destination parents",
			items: []FilesBatchItemEvidence{
				{OpKind: FilesKindMove, SrcRootID: "sp1", SrcRel: "docs/a.bin", DstRootID: "sp2", DstRel: "out/a.bin", State: filesItemStateDone},
			},
			want: [][2]string{{"sp1", "docs"}, {"sp2", "out"}},
		},
		{
			name: "delete contributes source parent only",
			items: []FilesBatchItemEvidence{
				{OpKind: FilesKindDelete, SrcRootID: "sp1", SrcRel: "docs/a.bin", State: filesItemStateDone},
			},
			want: [][2]string{{"sp1", "docs"}},
		},
		{
			name: "same directory collapses into one frame (dedup)",
			items: []FilesBatchItemEvidence{
				{OpKind: FilesKindMove, SrcRootID: "sp1", SrcRel: "docs/a.bin", DstRootID: "sp1", DstRel: "docs/b.bin", State: filesItemStateDone},
				{OpKind: FilesKindMove, SrcRootID: "sp1", SrcRel: "docs/c.bin", DstRootID: "sp1", DstRel: "docs/d.bin", State: filesItemStateDone},
			},
			want: [][2]string{{"sp1", "docs"}},
		},
		{
			name: "unresolved item contributes (publish window)",
			items: []FilesBatchItemEvidence{
				{OpKind: FilesKindCopy, DstRootID: "sp2", DstRel: "out/a.bin", State: filesItemStateUnresolved},
			},
			want: [][2]string{{"sp2", "out"}},
		},
		{
			name: "failed item contributes nothing",
			items: []FilesBatchItemEvidence{
				{OpKind: FilesKindCopy, DstRootID: "sp2", DstRel: "out/a.bin", State: "FAILED"},
				{OpKind: FilesKindMove, SrcRootID: "sp1", SrcRel: "docs/a.bin", DstRootID: "sp2", DstRel: "out/a.bin", State: "FAILED"},
			},
			want: [][2]string{},
		},
		{
			name: "mixed verdicts keep only proven legs",
			items: []FilesBatchItemEvidence{
				{OpKind: FilesKindMove, SrcRootID: "sp1", SrcRel: "docs/ok.bin", DstRootID: "sp2", DstRel: "out/ok.bin", State: filesItemStateDone},
				{OpKind: FilesKindMove, SrcRootID: "sp1", SrcRel: "docs/bad.bin", DstRootID: "sp2", DstRel: "out/bad.bin", State: "FAILED"},
			},
			want: [][2]string{{"sp1", "docs"}, {"sp2", "out"}},
		},
		{
			name: "tree leg frame lands at the tree root's parent",
			items: []FilesBatchItemEvidence{
				{OpKind: FilesKindCopy, DstRootID: "sp2", DstRel: "out/tree", State: filesItemStateDone},
			},
			want: [][2]string{{"sp2", "out"}},
		},
		{
			name: "empty facts are skipped, never guessed",
			items: []FilesBatchItemEvidence{
				{OpKind: FilesKindCopy, DstRootID: "sp2", DstRel: "", State: filesItemStateDone},
				{OpKind: FilesKindDelete, SrcRootID: "", SrcRel: "docs/a.bin", State: filesItemStateDone},
				{OpKind: FilesKindCopy, DstRootID: "sp2", DstRel: "out/ok.bin", State: filesItemStateDone},
			},
			want: [][2]string{{"sp2", "out"}},
		},
		{
			name:  "no items",
			items: []FilesBatchItemEvidence{},
			want:  [][2]string{},
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			got := affectedDirsOfItems(tc.items)
			if len(got) != len(tc.want) {
				t.Fatalf("affected dirs = %v, want %v", got, tc.want)
			}
			for i, w := range tc.want {
				if got[i] != (changedPath{rootID: w[0], dirRel: w[1]}) {
					t.Fatalf("affected dirs[%d] = %v, want %v (all %v)", i, got[i], w, got)
				}
			}
		})
	}
}

// --- 词汇纪律钉测:operation.changed 的 wire 字面量 ----------------------------

// TestOperationWireWordsMatchTheFramework pins the notifier's wire literals
// against the framework's publishing side (events 契约:两侧字面量各由己方
// 测试钉住;这里消费侧的三个词与 state.go 的常量逐字一致)。
func TestOperationWireWordsMatchTheFramework(t *testing.T) {
	if string(topicOperationWire) != string(operation.TopicOperation) {
		t.Fatalf("topic wire word drifted: %q vs %q", topicOperationWire, operation.TopicOperation)
	}
	if operationChangedEventName != operation.EventNameChanged {
		t.Fatalf("event name wire word drifted: %q vs %q", operationChangedEventName, operation.EventNameChanged)
	}
	if operationStateSucceededStr != string(operation.StateSucceeded) ||
		operationStateFailedStr != string(operation.StateFailed) ||
		operationStateCancelledStr != string(operation.StateCancelled) {
		t.Fatal("terminal state wire words drifted from the §9 vocabulary")
	}
}

// --- 观察者经真总线的行为矩阵 --------------------------------------------------

type stubEvidence struct {
	items []FilesBatchItemEvidence
	err   error
	// mu 保护 consulted:证据读取由产品观察者在自有 goroutine 上发起
	// (FilesBatchChangeNotifier.Run → observe),测试的轮询与断言并发
	// 读同一计数——无锁即 CI race lane 的 DATA RACE(naslo-6tbiy)。
	mu        sync.Mutex
	consulted int
}

func (s *stubEvidence) ItemsOfOperation(context.Context, string) ([]FilesBatchItemEvidence, error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.consulted++
	return s.items, s.err
}

// calls 以锁读咨询次数(测试侧唯一合法读法,与 ItemsOfOperation 的递增
// 互斥)。
func (s *stubEvidence) calls() int {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.consulted
}

// publishOperationChanged mimics the runner's post-commit broadcast
// (internal/operation/runner.go publish:canonical JSON of EventPayload).
func publishOperationChanged(t *testing.T, bus *events.Bus, id, kind, state string) {
	t.Helper()
	data, err := jsonx.CanonicalJSON(map[string]any{
		"id": id, "kind": kind, "target": "files/batch " + id, "state": state,
		"progressDone": 1, "progressTotal": 1, "revision": 3,
	})
	if err != nil {
		t.Fatalf("encode payload: %v", err)
	}
	bus.Publish(topicOperationWire, operationChangedEventName, data)
}

// waitForPublish polls the recording publisher until want frames have
// arrived (the notifier consumes on its own goroutine).
func waitForPublish(t *testing.T, pub *recordingPublisher, want int) [][2]string {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if calls := pub.recorded(); len(calls) >= want {
			return calls
		}
		time.Sleep(5 * time.Millisecond)
	}
	calls := pub.recorded()
	t.Fatalf("timed out waiting for %d frame(s); got %v", want, calls)
	return nil
}

// waitForEvidenceCalls polls the stub evidence face until the notifier has
// consulted it want times. 证据读取同步发生在 observe() 的发布决定之前,
// calls 达到期望值 = 该 delivery 的帧决定已经做出(FIFO:更早的 delivery
// 也已全部处理完)——负命题(「此后不再有帧」)由此可确定性证明,不需要
// 计时静默窗(naslo-sj41t:旧 sleep 证否定手法在慢机/-race 下漏检假绿,
// 快机上白烧墙钟)。
func waitForEvidenceCalls(t *testing.T, ev *stubEvidence, want int) {
	t.Helper()
	deadline := time.Now().Add(2 * time.Second)
	for time.Now().Before(deadline) {
		if ev.calls() >= want {
			return
		}
		time.Sleep(5 * time.Millisecond)
	}
	t.Fatalf("timed out waiting for %d evidence call(s); got %d", want, ev.calls())
}

// assertRecordedExactly asserts the recorded frame list is exactly want,
// with no settle window: 在正同步(waitForPublish/waitForEvidenceCalls)
// 之后,本观察者唯一产帧源是总线 delivery 的顺序消费——正证据已证明相
// 关 delivery 处理完毕,更早的 delivery 按 FIFO 不可能再补帧,后续没有
// 待处理 delivery 就没有未来帧。加 sleep 只会引入假阴性窗口。
func assertRecordedExactly(t *testing.T, pub *recordingPublisher, want int) {
	t.Helper()
	if calls := pub.recorded(); len(calls) != want {
		t.Fatalf("published %v, want exactly %d frame(s)", calls, want)
	}
}

// newNotifierHarness wires a real bus, a recording publisher and a stub
// evidence face; the notifier consumes on its own goroutine and stops with
// the test.
func newNotifierHarness(t *testing.T, evidence FilesBatchEvidence) (*events.Bus, *recordingPublisher, *FilesBatchChangeNotifier) {
	t.Helper()
	bus := events.NewBus(events.BusOptions{})
	t.Cleanup(bus.Close)
	pub := &recordingPublisher{}
	notifier, err := NewFilesBatchChangeNotifier(FilesBatchChangeDeps{
		Bus: bus, Events: pub, Evidence: evidence,
	})
	if err != nil {
		t.Fatalf("notifier: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go notifier.Run(ctx)
	return bus, pub, notifier
}

func TestNotifierPublishesTerminalFrames(t *testing.T) {
	ev := &stubEvidence{items: []FilesBatchItemEvidence{
		{OpKind: FilesKindMove, SrcRootID: "sp1", SrcRel: "docs/a.bin", DstRootID: "sp2", DstRel: "out/a.bin", State: filesItemStateDone},
	}}
	bus, pub, _ := newNotifierHarness(t, ev)

	// 非终态迁移(queued→running 进度帧)不发布、不触证据;interrupted
	// 是 §9 非终态(结果不明),不在其上发布。负证明不在这里拍快照——
	// 终态帧的正同步按 FIFO 证明这三条 delivery 都已被消费且没产帧。
	publishOperationChanged(t, bus, "op-1", FilesKindMove, "queued")
	publishOperationChanged(t, bus, "op-1", FilesKindMove, "running")
	publishOperationChanged(t, bus, "op-1", FilesKindMove, "interrupted")

	// 终态迁移发布:源 + 目标各一帧。
	publishOperationChanged(t, bus, "op-1", FilesKindMove, "succeeded")
	calls := waitForPublish(t, pub, 2)
	if calls[0] != [2]string{"sp1", "docs"} || calls[1] != [2]string{"sp2", "out"} {
		t.Fatalf("terminal frames = %v, want (sp1,docs),(sp2,out)", calls)
	}
	// 正同步之后的确定性负证明:此前全部 delivery(含三条非终态)均已
	// 消费,帧数恰为终态的两帧;证据只被终态读取一次。
	assertRecordedExactly(t, pub, 2)
	if ev.calls() != 1 {
		t.Fatalf("evidence consulted %d time(s), want 1 (non-terminal migrations never consult it)", ev.calls())
	}
}

func TestNotifierIgnoresOtherKindsAndShapes(t *testing.T) {
	ev := &stubEvidence{}
	bus, pub, _ := newNotifierHarness(t, ev)

	// purge 不发(回收站命名空间不可浏览);其余 kind 不是本缝的事实。
	publishOperationChanged(t, bus, "op-purge", "files.trash.purge", "succeeded")
	publishOperationChanged(t, bus, "op-backup", "protection.backup.run", "succeeded")
	publishOperationChanged(t, bus, "op-x", FilesKindCopy, "weird-state")
	// 非 operation.changed 名(bus 其他事件)不发布。
	bus.Publish(TopicFiles, filesChangedEventName, encodeFileChanged("sp1", ""))
	// 载荷不可解码 = 发布方契约破坏:跳过不发。
	bus.Publish(topicOperationWire, operationChangedEventName, []byte("{not-json"))
	// FIFO 探针:一条合格终态事件(stub 证据零贡献项 → 零帧、一次证据
	// 读取)作为正同步点——它被处理即证明此前全部被忽略 delivery 均已
	// 消费且零帧。
	publishOperationChanged(t, bus, "op-probe", FilesKindCopy, "succeeded")
	waitForEvidenceCalls(t, ev, 1)
	assertRecordedExactly(t, pub, 0)
}

func TestNotifierAllFailedOperationPublishesNothing(t *testing.T) {
	// 全败:零 DONE/UNRESOLVED 项 → 无帧(裁决:FAILED 全败无帧)。
	ev := &stubEvidence{items: []FilesBatchItemEvidence{
		{OpKind: FilesKindCopy, DstRootID: "sp2", DstRel: "out/a.bin", State: "FAILED"},
	}}
	bus, pub, _ := newNotifierHarness(t, ev)
	publishOperationChanged(t, bus, "op-fail", FilesKindCopy, "failed")
	// 证据读取先于发布决定且同步:calls==1 即该 delivery 的帧决定已做出。
	waitForEvidenceCalls(t, ev, 1)
	assertRecordedExactly(t, pub, 0)
}

func TestNotifierEvidenceFailurePublishesNothing(t *testing.T) {
	ev := &stubEvidence{err: errs.E(errs.CodeInternal, "evidence channel is broken")}
	bus, pub, _ := newNotifierHarness(t, ev)
	publishOperationChanged(t, bus, "op-err", FilesKindCopy, "succeeded")
	waitForEvidenceCalls(t, ev, 1)
	assertRecordedExactly(t, pub, 0)
}

func TestNotifierConstructionFailsClosed(t *testing.T) {
	bus := events.NewBus(events.BusOptions{})
	defer bus.Close()
	pub := &recordingPublisher{}
	if _, err := NewFilesBatchChangeNotifier(FilesBatchChangeDeps{Events: pub, Evidence: &stubEvidence{}}); err == nil {
		t.Fatal("missing bus must refuse construction")
	}
	if _, err := NewFilesBatchChangeNotifier(FilesBatchChangeDeps{Bus: bus, Evidence: &stubEvidence{}}); err == nil {
		t.Fatal("missing publisher must refuse construction")
	}
	if _, err := NewFilesBatchChangeNotifier(FilesBatchChangeDeps{Bus: bus, Events: pub}); err == nil {
		t.Fatal("missing evidence face must refuse construction")
	}
}

// --- 全链竖切:真域 + 真 runner + 同形状证据适配器 -----------------------------

// batchEventsEvidence 是 contentcore/filesBatchEventEvidence 的测试同形状
// (操作行 → params $.batchUid → 域证据列投影)。
type batchEventsEvidence struct {
	svc   *files.Service
	store *operation.Store
}

func (a batchEventsEvidence) ItemsOfOperation(ctx context.Context, operationUID string) ([]FilesBatchItemEvidence, error) {
	op, err := a.store.Get(ctx, operationUID)
	if err != nil {
		return nil, err
	}
	var params struct {
		BatchUID string `json:"batchUid"`
	}
	if err := json.Unmarshal(op.Params, &params); err != nil || params.BatchUID == "" {
		return nil, errs.E(errs.CodeInternal, "batch-events-test: params do not name a batch uid")
	}
	items, err := a.svc.Ledger().Items(ctx, params.BatchUID)
	if err != nil {
		return nil, err
	}
	out := make([]FilesBatchItemEvidence, 0, len(items))
	for _, it := range items {
		out = append(out, FilesBatchItemEvidence{
			OpKind: it.OpKind, SrcRootID: it.SrcRootID, SrcRel: it.SrcRel,
			DstRootID: it.DstRootID, DstRel: it.DstRel, State: it.State,
		})
	}
	return out, nil
}

// newFilesBatchEventsEnv 是批终态竖切环境:真域 Service + 带 bus 的真
// runner + 观察者 + 发布记录桩。HTTP 面与 filesWriteEnv 同形;返回环境与
// 发布记录桩(断言面)。
func newFilesBatchEventsEnv(t *testing.T) (*filesWriteEnv, *recordingPublisher) {
	t.Helper()
	e := newFilesEnv(t)
	other := t.TempDir()
	db := testutil.OpenControlClone(t)
	domain, err := files.NewService(db, files.Config{
		Roots:       filesWriteRoots{"sp1": e.dir, "sp2": other},
		Authorizer:  filesWriteAllowAll{},
		Auditor:     filesWriteAuditEmitter{},
		YieldWindow: files.DefaultYieldWindow,
	})
	if err != nil {
		t.Fatalf("files.NewService: %v", err)
	}
	bus := events.NewBus(events.BusOptions{})
	t.Cleanup(bus.Close)
	runner := operation.NewRunner(db, bus)
	if err := domain.RegisterKinds(runner); err != nil {
		t.Fatalf("RegisterKinds: %v", err)
	}
	if err := runner.Start(t.Context()); err != nil {
		t.Fatalf("runner start: %v", err)
	}
	t.Cleanup(func() { runner.Stop(t.Context()) })
	pub := &recordingPublisher{}
	notifier, err := NewFilesBatchChangeNotifier(FilesBatchChangeDeps{
		Bus: bus, Events: pub,
		Evidence: batchEventsEvidence{svc: domain, store: operation.NewStore(db)},
	})
	if err != nil {
		t.Fatalf("notifier: %v", err)
	}
	ctx, cancel := context.WithCancel(t.Context())
	t.Cleanup(cancel)
	go notifier.Run(ctx)
	var eventsPub ChangePublisher = pub
	svc, err := NewFilesService(FilesDeps{
		Gateway:        e.gateway,
		Sessions:       filesStubSessions{},
		RootsSource:    filesStubRootsSource{entries: []FilesRootEntry{{ID: "sp1", Name: "Storage 1"}, {ID: "sp2", Name: "Storage 2"}}},
		TokenKeyFile:   writeKeyFile(t, 0o600),
		Now:            e.clock.Now,
		Preview:        e.preview,
		ReadAuthorizer: e.auth,
		WriteGateway:   filesWriteDomainGateway{svc: domain},
		BatchGateway:   filesBatchDomainGateway{svc: domain},
		Events:         eventsPub,
	})
	if err != nil {
		t.Fatalf("NewFilesService: %v", err)
	}
	e.svc, e.handler = svc, svc.Handler()
	return &filesWriteEnv{filesEnv: e, runner: runner, domain: domain, other: other}, pub
}

// TestBatchOperationTerminalPublishesDedupedFrames is the full-stack pin:
// an accepted two-item copy batch lands terminal and the notifier publishes
// the destination parent once (per-operation dedup) — the FAILED item
// (occupied destination) contributes nothing.
func TestBatchOperationTerminalPublishesDedupedFrames(t *testing.T) {
	env, pub := newFilesBatchEventsEnv(t)
	env.write(t, "a.txt", "alpha")
	env.write(t, "b.txt", "beta")
	env.write(t, "out/occupied.bin", "do-not-replace")

	// 已接纳的 copy Operation(202):item1 a.txt→out/kept.bin(DONE),
	// item2 b.txt→out/occupied.bin(目标已被占 → FAILED)。
	rec := env.postWithKey("/api/v1/files/batch", map[string]any{
		"kind": "files.copy", "rootId": "sp1", "dstRootId": "sp1",
		"items": []map[string]string{
			{"src": "a.txt", "dst": "out/kept.bin"},
			{"src": "b.txt", "dst": "out/occupied.bin"},
		},
	}, env.sess(), "idem-batch-events-1")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("batch submit = %d body=%s, want 202", rec.Code, rec.Body.String())
	}

	// 终态帧:目标父目录 "out" 一帧(DONE 项);FAILED 项零贡献(其父
	// 目录同为 "out",若错误贡献会多出一帧;根目录帧("")同理不该出现)。
	calls := waitForPublish(t, pub, 1)
	if len(calls) != 1 || calls[0] != [2]string{"sp1", "out"} {
		t.Fatalf("batch terminal frames = %v, want exactly one (sp1, out)", calls)
	}
	// 终态帧的正同步即本操作唯一产帧源的完成证明:本环境只有这一个
	// operation,帧数恰为一,无静默窗。
	assertRecordedExactly(t, pub, 1)
}

// TestFailedBatchPublishesNothing is the full-stack all-failed pin: a copy
// batch whose only item hits an occupied destination lands failed with zero
// DONE/UNRESOLVED rows — no frame at all.
func TestFailedBatchPublishesNothing(t *testing.T) {
	env, pub := newFilesBatchEventsEnv(t)
	env.write(t, "a.txt", "alpha")
	env.write(t, "out/occupied.bin", "do-not-replace")
	rec := env.postWithKey("/api/v1/files/batch", map[string]any{
		"kind": "files.copy", "rootId": "sp1", "dstRootId": "sp1",
		"items": []map[string]string{{"src": "a.txt", "dst": "out/occupied.bin"}},
	}, env.sess(), "idem-batch-events-2")
	if rec.Code != http.StatusAccepted {
		t.Fatalf("batch submit = %d body=%s, want 202", rec.Code, rec.Body.String())
	}
	// 负命题的正同步探针:再提交一个必产一帧的成功批,等它的帧到达
	// ——FIFO 证明全败批的终态 delivery 已被消费且零帧(若全败批错误产
	// 帧,帧数会是 2)。
	env.write(t, "c.txt", "charlie")
	recProbe := env.postWithKey("/api/v1/files/batch", map[string]any{
		"kind": "files.copy", "rootId": "sp1", "dstRootId": "sp1",
		"items": []map[string]string{{"src": "c.txt", "dst": "out/ok-probe.bin"}},
	}, env.sess(), "idem-batch-events-2-probe")
	if recProbe.Code != http.StatusAccepted {
		t.Fatalf("probe batch submit = %d body=%s, want 202", recProbe.Code, recProbe.Body.String())
	}
	waitForPublish(t, pub, 1)
	assertRecordedExactly(t, pub, 1)
}

// TestOperationPayloadGolden pins the consumer-side payload decode against
// the framework's canonical one-line JSON (shape drift answers "skip, no
// frames" — this test keeps that honest path pinned to the REAL shape).
func TestOperationPayloadGolden(t *testing.T) {
	golden := `{"id":"op-1","kind":"files.move","target":"files/batch op-1","state":"succeeded","progressDone":1,"progressTotal":1,"revision":3}`
	var p operationChangedPayload
	if err := json.NewDecoder(strings.NewReader(golden)).Decode(&p); err != nil {
		t.Fatalf("decode golden: %v", err)
	}
	if p.ID != "op-1" || p.Kind != FilesKindMove || p.State != "succeeded" {
		t.Fatalf("golden decode = %+v", p)
	}
}
