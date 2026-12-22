package sync

// 测试基建:fake transport(故障注入面随端口形状一并移植——旧仓考古:
// fakeTransport 的注入面远比被测架构更值得继承)+ 引擎 fixture(真实
// 控制库,testutil 基线克隆)。场景映射:§8.2 冲突矩阵逐腿 + NX-0501/
// 0537/0471 故障面。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"sort"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/testutil"
)

// ---------------------------------------------------------------------------
// fake transport
// ---------------------------------------------------------------------------

type fakeFile struct {
	Content []byte
	Version string
}

type fakeEndpoint struct {
	StorageUID  string
	Incarnation int64
	Identity    string
	Files       map[string]*fakeFile
	VersionSeq  int
	// Scope 是该端点的选择器 scope;只在同 UID 双 scope 形态(naslo-y4t9)
	// 下参与端点分派,两 UID 形态保持既有 UID 键控语义。
	Scope string
}

// endpointFor 按选择器解析端点。同 UID 双 scope 形态(准入只拒 scope
// 重叠,同 StorageUID 不重叠 scope 是获准组合)按 scope 分派——端点身份
// 与文件树都是 per-(storage,scope) 的;否则保持既有 UID 键控语义,
// def 是 UID 不命中时的既有缺省端。
func (ft *fakeTransport) endpointFor(ep EndpointSelector, def *fakeEndpoint) *fakeEndpoint {
	if ft.src.StorageUID == ft.dst.StorageUID {
		if ep.Scope == ft.dst.Scope {
			return ft.dst
		}
		return ft.src
	}
	if ep.StorageUID == ft.src.StorageUID {
		return ft.src
	}
	if ep.StorageUID == ft.dst.StorageUID {
		return ft.dst
	}
	return def
}

func (fe *fakeEndpoint) put(rel, content string) *fakeFile {
	fe.VersionSeq++
	f := &fakeFile{Content: []byte(content), Version: fmt.Sprintf("v%d", fe.VersionSeq)}
	fe.Files[rel] = f
	return f
}

func fakeDigest(b []byte) string {
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:])
}

type fakeTransport struct {
	src, dst *fakeEndpoint

	// 故障注入面。
	identityErr    map[string]error // storageUID → error
	scanErr        map[string]error
	partialSrcScan bool
	partialDstScan bool
	readErr        map[string]error
	// scanDigestOmit(storageUID:rel → true)让该对象的枚举条目产不出内容
	// 摘要(FileEntry.Digest=""——ports.go 契约的 transport 形状):行3
	// 红绿对照的「内容相等推不出证明」注入面。
	scanDigestOmit map[string]bool
	// mutateOnRead(rel → content)在 Read 时改写源文件并交出当前窗口:
	// 源在 run 的扫描与复制之间移动——逐 item 重验必须拒绝漂移窗口。
	mutateOnRead map[string]string
	// mutateOnDstRead(rel → content)同上,但作用于目的端读(双向反向
	// 传播的复制源是目的端,naslo-rd6.2;窗口重验的方向对偶注入面)。
	mutateOnDstRead map[string]string
	// writeErr(rel → error)在消费窗口之前拒绝写(fail-closed 写面:
	// 未证实提交的字节面)。
	writeErr map[string]error
	// windowWrap 非空时包装每个读窗口(NX-0471 的 spy 由此接入)。
	windowWrap func(rel string, r io.Reader) io.Reader

	writesNoReplace   int
	writesConditional int

	// 竞态钩子:对这些 rel 的写,一个并发目的端写者抢先落地,写拒绝。
	occupyOnWrite map[string]string // rel → 竞争者写入的内容
	driftOnWrite  map[string]bool   // rel → 竞争者只 bump 版本

	// 删除面钩子(naslo-dpt.6):driftOnDelete 在条件删除时先被并发写者
	// bump 版本(围栏拒绝);vanishOnVerify 在 Verify 时移除对象并答缺失
	// (扫描→重验窗的对象消失);deleteErr 在删除前注入 typed 故障。
	driftOnDelete   map[string]bool
	vanishOnVerify  map[string]bool
	deleteErr       map[string]error
	deletesExecuted int

	// corruptOnVerify(rel → content)在目的端 Verify 时原地改写内容并交出
	// 改写后的观察(version token 不动):「在场但内容可证不符」的注入面
	// (naslo-im2w verify 腿确定性分类的红绿对照——摘要不符腿)。
	corruptOnVerify map[string]string
	// bumpOtherOnVerify(verifiedRel → 并发漂移的 rel)在目的端 Verify
	// verifiedRel 成功后,由并发写者对另一 rel 只 bump 版本(naslo-e1859:
	// KEEP_BOTH 的「副本核验与原对象重读之间原对象漂移」确定性注入面)。
	bumpOtherOnVerify map[string]string

	// verifyErr(rel → error)在目的端 Verify 时注入 typed 之外的读故障
	// (naslo-i7ou.3:恢复观察的「无法证明在场或缺席」注入面——既非在场
	// 也非可证缺席的第三态)。
	verifyErr map[string]error

	// cancelPass 非空时在下一次目的端写时调用一次然后清空:pass context
	// 在 mid-apply 死亡(NX-0501 基础设施故障族;三段式崩溃窗口的注入点)。
	cancelPass func()

	// 能力探针注入面(naslo-dpt.7):caps 为 nil = fake 不实现探针端口
	// (本地适配器形状,预检跳过)。probeErr 是逐 endpoint 的预设错误;
	// probeCalls/scans 记录探针与扫描被调用的端点——能力 BLOCKED 时
	// 扫描必须零发生(不触碰端点树)的钉测面。
	caps       map[string]EndpointCapabilities
	probeErr   map[string]error
	probeCalls []string
	scans      []string

	// 存在性探针与源读计数(naslo-08ceh② 的钉测面):删除传播的源端缺失
	// 重验必须走 Probe(存在性原语,零数据流),绝不打开数据面读窗。
	// probes/sourceReads 记录 "uid:rel";reappearOnProbe 是「源端在扫描→
	// 探针窗重新出现」的注入面(修前该场景由 mutateOnRead 在 Read 时注入
	// ——探针成为存在性的判定原语后,复现必须发生在探针时刻)。
	probes          []string
	sourceReads     []string
	reappearOnProbe map[string]bool
}

func (ft *fakeTransport) raceLand(fe *fakeEndpoint, rel, content string, bumpOnly bool) {
	fe.VersionSeq++
	if old, ok := fe.Files[rel]; ok && bumpOnly {
		old.Version = fmt.Sprintf("v%d", fe.VersionSeq)
		return
	}
	fe.Files[rel] = &fakeFile{Content: []byte(content), Version: fmt.Sprintf("v%d", fe.VersionSeq)}
}

func newFakeTransport() *fakeTransport {
	return &fakeTransport{
		src:               &fakeEndpoint{StorageUID: "fs-src", Incarnation: 1, Identity: "src-ident-1", Files: map[string]*fakeFile{}, VersionSeq: 100},
		dst:               &fakeEndpoint{StorageUID: "fs-dst", Incarnation: 1, Identity: "dst-ident-1", Files: map[string]*fakeFile{}, VersionSeq: 200},
		identityErr:       map[string]error{},
		scanErr:           map[string]error{},
		readErr:           map[string]error{},
		scanDigestOmit:    map[string]bool{},
		mutateOnRead:      map[string]string{},
		mutateOnDstRead:   map[string]string{},
		writeErr:          map[string]error{},
		occupyOnWrite:     map[string]string{},
		driftOnWrite:      map[string]bool{},
		driftOnDelete:     map[string]bool{},
		vanishOnVerify:    map[string]bool{},
		deleteErr:         map[string]error{},
		corruptOnVerify:   map[string]string{},
		bumpOtherOnVerify: map[string]string{},
		verifyErr:         map[string]error{},
		probeErr:          map[string]error{},
		reappearOnProbe:   map[string]bool{},
	}
}

func (ft *fakeTransport) Identity(_ context.Context, ep EndpointSelector) (EndpointIdentity, error) {
	if err := ft.identityErr[ep.StorageUID]; err != nil {
		return EndpointIdentity{}, err
	}
	if ft.src.StorageUID == ft.dst.StorageUID {
		// 同 UID 双 scope:两侧身份各自独立(per-(storage,scope))。
		fe := ft.endpointFor(ep, ft.src)
		return EndpointIdentity{StorageUID: fe.StorageUID, Incarnation: fe.Incarnation, IdentityDigest: fe.Identity}, nil
	}
	switch ep.StorageUID {
	case ft.src.StorageUID:
		return EndpointIdentity{StorageUID: ft.src.StorageUID, Incarnation: ft.src.Incarnation, IdentityDigest: ft.src.Identity}, nil
	case ft.dst.StorageUID:
		return EndpointIdentity{StorageUID: ft.dst.StorageUID, Incarnation: ft.dst.Incarnation, IdentityDigest: ft.dst.Identity}, nil
	}
	return EndpointIdentity{}, fmt.Errorf("unknown endpoint %s", ep.StorageUID)
}

// ProbeCapabilities 实现能力探针端口(naslo-dpt.7)。caps 未配置的端点
// 答全能力(fake 的默认 = 本地适配器结构性事实);probeErr 命中时按
// 注入错误作答。nil caps map = 不实现本端口(类型断言失败路径)。
func (ft *fakeTransport) ProbeCapabilities(_ context.Context, ep EndpointSelector) (EndpointCapabilities, error) {
	ft.probeCalls = append(ft.probeCalls, ep.StorageUID)
	if err := ft.probeErr[ep.StorageUID]; err != nil {
		return EndpointCapabilities{}, err
	}
	if c, ok := ft.caps[ep.StorageUID]; ok {
		return c, nil
	}
	return FullCapabilities(), nil
}

func (ft *fakeTransport) Scan(_ context.Context, ep EndpointSelector) (TreeScan, error) {
	ft.scans = append(ft.scans, ep.StorageUID)
	if err := ft.scanErr[ep.StorageUID]; err != nil {
		return TreeScan{}, err
	}
	fe := ft.endpointFor(ep, ft.src)
	rels := make([]string, 0, len(fe.Files))
	for rel := range fe.Files {
		rels = append(rels, rel)
	}
	sort.Strings(rels)
	entries := make([]FileEntry, 0, len(rels))
	for _, rel := range rels {
		f := fe.Files[rel]
		digest := fakeDigest(f.Content)
		if ft.scanDigestOmit[ep.StorageUID+":"+rel] {
			digest = "" // 枚举期产不出内容摘要(ports.go 契约的 "" 形状)
		}
		entries = append(entries, FileEntry{Rel: rel, Size: int64(len(f.Content)),
			Version: f.Version, Digest: digest})
	}
	complete := !(ep.StorageUID == ft.src.StorageUID && ft.partialSrcScan) &&
		!(ep.StorageUID == ft.dst.StorageUID && ft.partialDstScan)
	return TreeScan{ScanID: "scan-" + ep.StorageUID, Entries: entries, Complete: complete}, nil
}

func (ft *fakeTransport) Read(_ context.Context, ep EndpointSelector, rel string) (SourceContent, error) {
	ft.sourceReads = append(ft.sourceReads, ep.StorageUID+":"+rel)
	if err := ft.readErr[ep.StorageUID+":"+rel]; err != nil {
		return SourceContent{}, err
	}
	wrap := func(r io.Reader) io.Reader {
		if ft.windowWrap == nil {
			return r
		}
		return ft.windowWrap(rel, r)
	}
	if repl, moving := ft.mutateOnRead[rel]; moving && ep.StorageUID == ft.src.StorageUID {
		f := ft.src.put(rel, repl)
		return SourceContent{Version: f.Version, Digest: fakeDigest(f.Content),
			Size: int64(len(f.Content)), Content: wrap(strings.NewReader(repl))}, nil
	}
	if repl, moving := ft.mutateOnDstRead[rel]; moving && ep.StorageUID == ft.dst.StorageUID {
		f := ft.dst.put(rel, repl)
		return SourceContent{Version: f.Version, Digest: fakeDigest(f.Content),
			Size: int64(len(f.Content)), Content: wrap(strings.NewReader(repl))}, nil
	}
	fe := ft.endpointFor(ep, ft.src)
	f, ok := fe.Files[rel]
	if !ok {
		return SourceContent{}, ErrSourceAbsent
	}
	return SourceContent{Version: f.Version, Digest: fakeDigest(f.Content),
		Size: int64(len(f.Content)), Content: wrap(strings.NewReader(string(f.Content)))}, nil
}

// Probe 实现存在性探针端口(naslo-08ceh②):零数据流的三态观察——nil =
// 常规文件在场;ErrSourceAbsent = 可证缺席;其余错误 = 无法证明。与 Read
// 同一读故障面(readErr 命中即按无法证明作答:传输层读故障同样让探针
// 无法区分缺席与不可读);reappearOnProbe 命中时对象在探针时刻回到端点
// (「扫描→探针窗重新出现」的注入面)并答在场。
func (ft *fakeTransport) Probe(_ context.Context, ep EndpointSelector, rel string) error {
	key := ep.StorageUID + ":" + rel
	ft.probes = append(ft.probes, key)
	if err := ft.readErr[key]; err != nil {
		return err
	}
	fe := ft.endpointFor(ep, ft.src)
	if ft.reappearOnProbe[key] {
		fe.put(rel, "resurrected-at-probe")
		return nil
	}
	if _, ok := fe.Files[rel]; ok {
		return nil
	}
	return ErrSourceAbsent
}

func (ft *fakeTransport) WriteNoReplace(_ context.Context, ep EndpointSelector, rel string, src SourceContent) (DestWriteResult, error) {
	fe := ft.endpointFor(ep, ft.dst)
	if err := ft.writeErr[rel]; err != nil {
		return DestWriteResult{}, err
	}
	if ft.cancelPass != nil {
		cancel := ft.cancelPass
		ft.cancelPass = nil
		cancel()
	}
	if content, raced := ft.occupyOnWrite[rel]; raced {
		ft.raceLand(fe, rel, content, false)
		return DestWriteResult{}, ErrDestinationOccupied
	}
	if _, exists := fe.Files[rel]; exists {
		return DestWriteResult{}, ErrDestinationOccupied
	}
	fe.VersionSeq++
	fe.Files[rel] = &fakeFile{Content: readAll(src), Version: fmt.Sprintf("v%d", fe.VersionSeq)}
	ft.writesNoReplace++
	return DestWriteResult{Version: fe.Files[rel].Version, Digest: src.Digest}, nil
}

func (ft *fakeTransport) WriteConditionalReplace(_ context.Context, ep EndpointSelector, rel, expectedVersion string, src SourceContent) (DestWriteResult, error) {
	fe := ft.endpointFor(ep, ft.dst)
	if err := ft.writeErr[rel]; err != nil {
		return DestWriteResult{}, err
	}
	if ft.driftOnWrite[rel] {
		ft.raceLand(fe, rel, "", true)
		return DestWriteResult{}, ErrDestinationChanged
	}
	if ft.cancelPass != nil {
		cancel := ft.cancelPass
		ft.cancelPass = nil
		cancel()
	}
	existing, ok := fe.Files[rel]
	if !ok || existing.Version != expectedVersion {
		return DestWriteResult{}, ErrDestinationChanged
	}
	fe.VersionSeq++
	fe.Files[rel] = &fakeFile{Content: readAll(src), Version: fmt.Sprintf("v%d", fe.VersionSeq)}
	ft.writesConditional++
	return DestWriteResult{Version: fe.Files[rel].Version, Digest: src.Digest}, nil
}

func (ft *fakeTransport) Verify(_ context.Context, ep EndpointSelector, rel string) (ObservedFile, error) {
	fe := ft.endpointFor(ep, ft.dst)
	if ep.StorageUID == ft.dst.StorageUID {
		if err := ft.verifyErr[rel]; err != nil {
			return ObservedFile{}, err
		}
		if ft.vanishOnVerify[rel] {
			// 扫描→重验窗的对象消失:先移除再答缺失(冻结事实漂移的注入面)。
			delete(fe.Files, rel)
			return ObservedFile{}, ErrDestinationMissing
		}
		if corrupt, ok := ft.corruptOnVerify[rel]; ok {
			if f := fe.Files[rel]; f != nil {
				// 内容原地漂移,version token 不动:观察成功但摘要离开
				// 本轮拷贝 pin(确定性内容不符,非基础设施噪音)。
				f.Content = []byte(corrupt)
			}
		}
	}
	f, ok := fe.Files[rel]
	if !ok {
		return ObservedFile{}, ErrDestinationMissing
	}
	observed := ObservedFile{Version: f.Version, Digest: fakeDigest(f.Content),
		Size: int64(len(f.Content))}
	if other, ok := ft.bumpOtherOnVerify[rel]; ok {
		// 观察成功交出后,并发写者漂移另一对象(版本 bump,内容不动)。
		ft.raceLand(fe, other, "", true)
	}
	return observed, nil
}

// DeleteConditional 实现镜像删除端口(naslo-dpt.6):围栏钉 expectedVersion,
// durable 之后才移除。双向删除(naslo-rd6.2)对两侧端点同形——幸存副本
// 在哪侧就删哪侧,本 fake 按 ep 解析端点(与写面同款)。driftOnDelete 在
// 条件删除时先被并发写者 bump 版本(围栏拒绝);deleteErr 注入端点故障。
func (ft *fakeTransport) DeleteConditional(_ context.Context, ep EndpointSelector, rel, expectedVersion string) error {
	fe := ft.endpointFor(ep, ft.dst)
	if err := ft.deleteErr[rel]; err != nil {
		return err
	}
	if ft.driftOnDelete[rel] {
		ft.raceLand(fe, rel, "", true)
		return ErrDestinationChanged
	}
	existing, ok := fe.Files[rel]
	if !ok {
		return ErrDestinationMissing
	}
	if existing.Version != expectedVersion {
		return ErrDestinationChanged
	}
	delete(fe.Files, rel)
	ft.deletesExecuted++
	return nil
}

func readAll(src SourceContent) []byte {
	b, _ := io.ReadAll(src.Content)
	return b
}

// ---------------------------------------------------------------------------
// fixture
// ---------------------------------------------------------------------------

type engineFixture struct {
	t   *testing.T
	ft  *fakeTransport
	db  *sqlite.DB
	eng *Engine
	seq int
	job string
}

func newEngineFixture(t *testing.T) *engineFixture {
	t.Helper()
	db := testutil.OpenControlClone(t)
	ft := newFakeTransport()
	f := &engineFixture{t: t, ft: ft, db: db}
	f.eng = NewEngine(EngineDeps{DB: db, Transport: ft})
	return f
}

// createJob 经域内准入创建一个 MVP 任务(source scope=srcScope,
// destination scope=dstScope)。
func (f *engineFixture) createJob(name, srcScope, dstScope string, filters ...*FilterSpec) string {
	f.t.Helper()
	var filter *FilterSpec
	if len(filters) > 0 {
		filter = filters[0]
	}
	store := NewStore(f.db)
	job, err := store.CreateJob(context.Background(), "job-"+name, Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: srcScope, Filters: filter},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: dstScope},
		Direction:      DirectionONE_WAY,
		ConflictPolicy: ConflictFAIL,
		DeletePolicy:   DeleteKEEP_REMOTE,
		FilterRevision: 1,
	})
	if err != nil {
		f.t.Fatalf("create job %s: %v", name, err)
	}
	f.job = job.UID
	return job.UID
}

// createMirrorJob 经域内准入创建一个镜像模式任务(naslo-dpt.6):
// MIRROR_UPDATE(仅更新,KEEP_REMOTE)或 MIRROR_MIRROR(镜像含删除,
// MIRROR)。镜像模式无冲突面(ConflictPolicy 空)。
func (f *engineFixture) createMirrorJob(name, srcScope, dstScope, mode string) string {
	f.t.Helper()
	deletePolicy := DeleteKEEP_REMOTE
	if mode == ModeMirrorMirror {
		deletePolicy = DeleteMIRROR
	}
	store := NewStore(f.db)
	job, err := store.CreateJob(context.Background(), "job-"+name, Spec{
		Source:         EndpointRef{StorageUID: "fs-src", Scope: srcScope},
		Destination:    EndpointRef{StorageUID: "fs-dst", Scope: dstScope},
		Direction:      DirectionONE_WAY,
		Mode:           mode,
		ConflictPolicy: "",
		DeletePolicy:   deletePolicy,
		FilterRevision: 1,
	})
	if err != nil {
		f.t.Fatalf("create mirror job %s: %v", name, err)
	}
	f.job = job.UID
	return job.UID
}

// authorize 对镜像任务执行显式删除传播授权(预期成功的形状)。
func (f *engineFixture) authorize(jobUID string) MirrorDeletionAuthorization {
	f.t.Helper()
	res, err := f.eng.AuthorizeMirrorDeletion(context.Background(), jobUID)
	if err != nil {
		f.t.Fatalf("authorize %s: %v", jobUID, err)
	}
	return res
}

// mirrorRun 执行一轮镜像 pass(不带 legacy 的零删除断言;SERVER_BUSY 瞬态
// 同 passTransient 纪律)。
func (f *engineFixture) mirrorRun(jobUID string) (RunResult, error) {
	f.t.Helper()
	return passTransient(f.t, "RunSync(mirror)", func() (RunResult, error) {
		return f.eng.RunSync(context.Background(), jobUID)
	})
}

// runPassTransient 只重试 typed SERVER_BUSY(共享写面在套件负载下的合法
// 瞬态);OPERATION_IN_PROGRESS 是另一类 typed 词且绝不重试——单 run
// 卫兵正是若干钉测钉的语义,重试卫兵等于把钉的语义重试掉。
func passTransient(t *testing.T, op string, run func() (RunResult, error)) (RunResult, error) {
	t.Helper()
	deadline := time.Now().Add(30 * time.Second)
	for {
		res, err := run()
		if err == nil || !errs.Is(err, errs.CodeServerBusy) {
			return res, err
		}
		if time.Now().After(deadline) {
			return RunResult{}, fmt.Errorf("%s: still %v after the full retry budget (machine load vs semantic refusal: attribute only against wall time)", op, err)
		}
		time.Sleep(2 * time.Millisecond)
	}
}

// run 执行一轮预期成功的 pass;MVP run 产生/执行删除即 fatal(结构不变量)。
func (f *engineFixture) run(jobUID string) RunResult {
	f.t.Helper()
	res, err := passTransient(f.t, "RunSync", func() (RunResult, error) {
		return f.eng.RunSync(context.Background(), jobUID)
	})
	if err != nil {
		f.t.Fatalf("RunSync: %v", err)
	}
	if res.Coverage.DeletionsExecuted != 0 || res.Coverage.DeletionsPlanned != 0 {
		f.t.Fatalf("MVP run planned/executed deletions: %+v", res.Coverage)
	}
	return res
}

// itemCounts 装载 item 账本与 OPEN 冲突数。
func (f *engineFixture) itemCounts(jobUID string) (map[string]ItemRow, int, int) {
	f.t.Helper()
	var items map[string]ItemRow
	var open int
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		var err error
		items, err = listItemsTx(context.Background(), q, jobUID)
		if err != nil {
			return err
		}
		open, err = countOpenConflictsTx(context.Background(), q, jobUID)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
	conflicts := 0
	for _, row := range items {
		if row.State == ItemConflict {
			conflicts++
		}
	}
	return items, conflicts, open
}

// latestHead 返回任务最近记录的头(任意有效性)。
func (f *engineFixture) latestHead(jobUID string) (HeadRecord, bool) {
	f.t.Helper()
	head, ok, err := (dbHistory{db: f.db}).LatestHead(context.Background(), jobUID)
	if err != nil {
		f.t.Fatalf("latest head: %v", err)
	}
	return head, ok
}

// runsOfJob 装载任务全部 run 行。
func (f *engineFixture) runsOfJob(jobUID string) []RunRow {
	f.t.Helper()
	var out []RunRow
	err := f.db.Read(context.Background(), func(q sqlite.Querier) error {
		rows, err := q.QueryContext(context.Background(),
			`SELECT uid, job_uid, source_identity_digest, destination_identity_digest,
			        scan_id, coverage_json, baseline_head, state, created_at, updated_at
			 FROM sync_runs WHERE job_uid = ? ORDER BY created_at, uid`, jobUID)
		if err != nil {
			return err
		}
		defer rows.Close()
		for rows.Next() {
			var r RunRow
			var cov, created, updated string
			if err := rows.Scan(&r.UID, &r.JobUID, &r.SourceIdentity, &r.DestinationIdentity,
				&r.ScanID, &cov, &r.BaselineHead, &r.State, &created, &updated); err != nil {
				return err
			}
			if err := json.Unmarshal([]byte(covOrDefault(cov)), &r.Coverage); err != nil {
				return err
			}
			r.CreatedAt = parseTimeOrNow(created)
			r.UpdatedAt = parseTimeOrNow(updated)
			out = append(out, r)
		}
		return rows.Err()
	})
	if err != nil {
		f.t.Fatal(err)
	}
	return out
}

// activeRunRow 返回任务的非终态 run 行(若有)。
func (f *engineFixture) activeRunRow(jobUID string) (RunRow, bool) {
	f.t.Helper()
	for _, r := range f.runsOfJob(jobUID) {
		if !terminalRunStates[r.State] {
			return r, true
		}
	}
	return RunRow{}, false
}

// backdateActiveRun 把非终态 run 行的 updated_at 拨老(NX-0501 恢复判定
// 读原始时间戳)。
func (f *engineFixture) backdateActiveRun(jobUID string, age time.Duration) {
	f.t.Helper()
	err := f.db.Mutate(context.Background(), func(tx *sql.Tx) error {
		_, err := tx.Exec(
			`UPDATE sync_runs SET updated_at = ?
			 WHERE job_uid = ? AND state IN ('IDLE','SCANNING','PLANNED','APPLYING','VERIFYING')`,
			jsonx.FormatTime(time.Now().UTC().Add(-age)), jobUID)
		return err
	})
	if err != nil {
		f.t.Fatal(err)
	}
}

// assertDestBytes 断言目的端恰好持有 wanted 的文件与字节。
func (f *engineFixture) assertDestBytes(want map[string]string) {
	f.t.Helper()
	got := map[string]string{}
	for rel, file := range f.ft.dst.Files {
		got[rel] = string(file.Content)
	}
	if fmt.Sprint(got) != fmt.Sprint(want) {
		f.t.Fatalf("destination mutated: got %v, want %v", got, want)
	}
}

// writesTotal 是 transport 写计数(某阶段零破坏证据)。
func (f *engineFixture) writesTotal() int {
	return f.ft.writesNoReplace + f.ft.writesConditional
}
