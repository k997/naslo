package storage

// destroy×migrate 并发交错钉测(naslo-4ais 立法, naslo-3bcc 修法):同一
// 空间/同一盘上销毁链与迁移链的并发交错,组合防线(helper TARGET_IN_USE
// 门是宿主侧最后一道,域级钉测不涉及)逐向 typed 拒绝、零效应:
//
//   - destroy 进行中提交 migrate(迁移目标 = 被销毁的同一块盘):销毁链
//     在飞持有共享串行闸的成员集键(naslo-3bcc),迁移链在自己的闸占用
//     点(源定位之后、行落库之前;naslo-jl8k 起键集 = {目标∪源})typed
//     OPERATION_IN_PROGRESS 拒绝——零效应、零台账行(被拒者付一次
//     观察,销毁链 (2.5) 同款);销毁链不受扰照常收敛。
//   - migrate 目标占用中提交 destroy:迁移链在飞持有共享串行闸的目标键
//     (切换已落、验证未竟),销毁的防线在预检内先于自己的闸占用:
//     naslo-pn43 起销毁引用腿纳入开放迁移行——本空间的 RUNNING 行直接
//     typed DEVICE_REFERENCED 拒绝(零效应;若引用腿缺席,决策锚复核
//     是下一道:切后世界的绑定/目标盘已改写,锚失配 409);迁移照常收敛
//     后,携带新预览锚的串行销毁照常执行(串行重放不被误伤,
//     create_gate.go 同款正反腿)。
//   - destroy 预检已过、迁移后到落行(naslo-jl8k 交错窗):销毁预检的
//     引用装载(开放迁移行)先于迁移行创建完成,销毁随后占成员集键——
//     此时迁移已持有{目标∪源}(源成员键并入同一张闸,与目标键一次性
//     原子占用),销毁的键占用撞上迁移的源键 → typed
//     OPERATION_IN_PROGRESS、零卸载、零擦除;迁移不受扰照常收敛。修前
//     迁移只持目标键,销毁占源盘键畅通无阻,越过引用防线 umount+wipe
//     源盘与复制读窗并发(当前 copy/swap 腿 NOT_IMPLEMENTED 暂无数据
//     丢失,闸设计有洞)。
//
// 立法沿革:naslo-4ais 曾裁「销毁链不补串行闸」——当时两条交错的所有
// 出口都是 fail-closed typed 拒绝,按纪律 10 不引入仅概括「以后可能需
// 要」的闸;naslo-3bcc(2026-10-18 全仓审查)确立该裁决的隐式前提:
// 互斥寄居在「绑定行在擦除全程在场」上,聚合销毁第一成员已擦、绑定行
// 仍在而世界已变的窗口里,一个以已擦成员为目标的新建创建链能过全部四
// 拒腿把 mkfs 打进在飞销毁的作用域(红证据 /tmp/naslo-3bcc-red.txt,
// destroy_gate_test.go 并发竖切)——绑定行语义即互斥,一行语义一变互斥
// 即失。修法:销毁链显式持闸(键=成员集),互斥不再依赖任何行的生命
// 周期。确定性窗口用阻塞替身提供(entered/release 通道,无 sleep、无
// 轮询),效应与观察的因果由世界现读型扫描替身闭合。

import (
	"context"
	"encoding/json"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/helper"
)

// blockingFstabCaller 是交错钉测的 helper 命令面替身:指定动作(fstab
// .remove)进入即发签并阻塞到 release——销毁链的卸载腿停在「撤条效应
// 在飞」:此刻挂载台账仍是 APPLIED(CAS 未到)、世界扫描未变,正是
// 「destroy 进行中」最早的可观测并发窗;其余动作照记放行。
type blockingFstabCaller struct {
	inner   *recordingCaller
	blockOn string
	entered chan struct{}
	release chan struct{}
}

func (c *blockingFstabCaller) Call(ctx context.Context, action string, payload any) (json.RawMessage, error) {
	if action == c.blockOn {
		c.entered <- struct{}{}
		<-c.release
	}
	return c.inner.Call(ctx, action, payload)
}

// blockingScanSource 是交错钉测的观察源包装:第 blockOn 次调用(1 起)
// 先发签并阻塞到 release,再照常透传底层源——把迁移链确定性停在
// phaseValidate 的重观察消费点(切换已落、链未出口、闸键仍持有)。
type blockingScanSource struct {
	inner   FreshScanSource
	blockOn int
	calls   int
	entered chan struct{}
	release chan struct{}
}

func (s *blockingScanSource) FreshScan(ctx context.Context) (*CommittedScan, bool, error) {
	s.calls++
	if s.calls == s.blockOn {
		s.entered <- struct{}{}
		<-s.release
	}
	return s.inner.FreshScan(ctx)
}

// TestDestroyInFlightRefusesConcurrentMigrateOnSameDisk 钉第一向:销毁
// 在飞(卸载腿的撤条效应阻塞——挂载台账仍 APPLIED、扫描未变,成员集键
// 已在飞持有)时,同一空间、以同一块盘为目标的迁移提交——迁移在自己的
// 闸占用点(源定位之后、行落库之前;naslo-jl8k 起键集 = {目标∪源})typed
// OPERATION_IN_PROGRESS 拒绝,零效应、零台账行(拒绝先于迁移行创建,
// 被拒者付一次观察);销毁链放行后照常收敛。
func TestDestroyInFlightRefusesConcurrentMigrateOnSameDisk(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	space, rec, mp := seedDestroyableSpace(t, db, true)
	staging := t.TempDir()

	gate := NewCreateSerialGate() // 生产形状:创建族、迁移面与销毁链共享同一张装配闸
	d, _, wipe, _, _ := newTestDestroyer(t, db, testForeignSource{}, destroyScanAt(mp), destroyScanAt(mp), wipedScan())
	d.gate = gate // 包内直注:销毁链接入共享装配闸(naslo-3bcc;生产装配形状由装配钉测钉死)
	fstab := &blockingFstabCaller{inner: &recordingCaller{}, blockOn: helper.ActionFstabRemove,
		entered: make(chan struct{}, 1), release: make(chan struct{})}
	d.mount.Caller = fstab

	engine := &treeCopyEngine{}
	swap := &fakeSwapEffect{targetMM: "8:16"}
	format := &fakeFormatEffect{receipt: FormatReceipt{DeviceRef: testDeviceRef, FSType: "ext4", FSUUID: "fresh-tgt"}}
	m, _ := newTestMigrator(t, db, []*CommittedScan{destroyScanAt(mp)},
		&fakeQuiescenceProbe{proven: true}, engine, swap, mp, gate)
	m.format = format

	plan, err := d.Preview(ctx, space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	done := make(chan error, 1)
	go func() {
		_, err := d.Destroy(ctx, DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
		done <- err
	}()
	<-fstab.entered // 卸载腿在飞:预检/闸占用/锚复核已过,成员键在飞持有。

	// naslo-3bcc 的事实:在飞的销毁持有目标盘键(互斥显式化,不再寄居
	// 「绑定行在擦除全程在场」的隐式事实)。
	if !gate.IsHeld("8:16") {
		t.Fatal("the in-flight destroy must hold the shared gate key on its member set")
	}

	// 后到者:同一空间、同一块盘作为迁移目标。共享闸的互斥:迁移的键
	// 占用(词形之后)撞上在飞销毁的键 → typed OPERATION_IN_PROGRESS,
	// 观察消费、效应、台账行全部为零。
	run, err := m.Migrate(ctx, space.UID, MigrateSpaceRequest{
		DeviceMajorMinor: "8:16", DeviceRef: testDeviceRef,
		ExpectedWWN: "W-16", ExpectedSerial: "S-16", ExpectedSizeBytes: 1 << 40,
		FSType: "ext4", StagingMountPoint: staging,
	})
	if !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("concurrent migrate err = %v, want typed OPERATION_IN_PROGRESS", err)
	}
	_ = run

	// 零效应:格式化/复制/换挂/擦除一律零调用。
	if len(format.calls) != 0 || engine.calls != 0 || len(swap.calls) != 0 || wipe.calls != 0 {
		t.Fatalf("refused migrate ran effects: format %v copy %d swap %v wipe %d",
			format.calls, engine.calls, swap.calls, wipe.calls)
	}
	// 零台账:闸拒绝先于迁移行创建(词形之后、观察消费之前的占用点)。
	rows, err := ListMigrationsBySpace(ctx, db, space.UID)
	if err != nil {
		t.Fatalf("list migrations: %v", err)
	}
	if len(rows) != 0 {
		t.Fatalf("migration ledger = %+v, want zero rows (the gate refusal precedes row creation)", rows)
	}

	// 销毁链不受扰:放行后照常收敛(撤条完成、擦除恰好一次、停止管理)。
	close(fstab.release)
	if err := <-done; err != nil {
		t.Fatalf("destroy after the interleave: %v", err)
	}
	if wipe.calls != 1 {
		t.Fatalf("wipe calls = %d, want exactly 1", wipe.calls)
	}
	final, err := GetSpace(ctx, db, space.UID)
	if err != nil || final.Management != ManagementExternal {
		t.Fatalf("space = %+v err=%v, want External after the undisturbed destroy", final, err)
	}
	if _, err := GetBinding(ctx, db, space.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding err = %v, want NOT_FOUND after the destroy", err)
	}
	got, err := GetMountRecord(ctx, db, rec.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("mount record = %s err=%v, want REMOVED", got.State, err)
	}
}

// TestMigrateTargetOccupiedRefusesConcurrentDestroyByAnchor 钉第二向:
// 迁移在飞(共享串行闸的目标键被持,链停在切换后的验证观察点)时,同
// 空间提交携带切前预览锚的销毁——销毁的闸占用在预检之后(naslo-3bcc:
// 成员键只能从预检结算的观察来),而预检内 naslo-pn43 的引用腿纳入开
// 放迁移行:本空间的 RUNNING 行直接 typed DEVICE_REFERENCED 拒绝(先于
// 销毁自己的键占用,零效应;引用腿之外,决策锚复核是下一道:切后世界
// 的绑定/目标盘已改写,锚失配 409)。迁移收敛后携带新预览锚的串行销毁
// 照常执行——它的键占用此刻已被迁移出口释放(串行重放不被误伤)。
func TestMigrateTargetOccupiedRefusesConcurrentDestroyByAnchor(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	srcDir, staging := t.TempDir(), t.TempDir()
	space, _, _ := seedMigratableSpace(t, db, srcDir)

	gate := NewCreateSerialGate()
	migScans := []*CommittedScan{
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:32"),
	}
	m, _ := newTestMigrator(t, db, migScans, &fakeQuiescenceProbe{proven: true},
		&treeCopyEngine{}, &fakeSwapEffect{targetMM: "8:32"}, srcDir, gate)
	park := &blockingScanSource{inner: m.scans, blockOn: 3,
		entered: make(chan struct{}, 1), release: make(chan struct{})}
	m.scans = park

	// 切前世界预览:锚覆盖 8:16/pool-fs 的世界快照。
	wipedWorld := gateScan(DeviceCoverageComplete,
		[]ObservedDevice{migSourceDevice(), migTargetDevice("", "")}, nil, []string{"254:1"})
	d, _, wipe, _, _ := newTestDestroyer(t, db, testForeignSource{},
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:32"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:32"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:32"),
		wipedWorld)
	plan, err := d.Preview(ctx, space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}

	// 迁移在飞:停在第 3 笔观察(切换已落:绑定 fresh-tgt@8:32、目标
	// 挂载记录 APPLIED、闸键仍持有)。
	done := make(chan error, 1)
	go func() {
		run, err := m.Migrate(ctx, space.UID, migReq(staging))
		if err == nil {
			done <- nil
			_ = run
			return
		}
		done <- err
	}()
	<-park.entered
	if !gate.IsHeld("8:32") {
		t.Fatal("the in-flight migration must hold the shared gate key on its target")
	}

	// 后到者:携带切前锚的销毁。它的键占用在预检之后(naslo-3bcc),而
	// 预检的引用腿(naslo-pn43)纳入在途迁移行——本空间的 RUNNING 行
	// 直接 typed DEVICE_REFERENCED 拒绝(先于销毁自己的闸占用,同一零
	// 效应;引用腿之外决策锚复核兜底)。
	if _, err := d.Destroy(ctx, DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true}); !errs.Is(err, CodeDeviceReferenced) {
		t.Fatalf("concurrent destroy err = %v, want typed DEVICE_REFERENCED (open migration row in the reference leg)", err)
	}
	// 零效应:擦除零调用;双侧台账原样(迁移行 RUNNING、绑定 fresh-tgt、
	// 目标挂载记录 APPLIED、空间 Managed)。
	if wipe.calls != 0 {
		t.Fatalf("anchor-refused destroy ran the wipe: %v", wipe.requests)
	}
	rows, err := ListMigrationsBySpace(ctx, db, space.UID)
	if err != nil || len(rows) != 1 || rows[0].Outcome != string(MigrationOutcomeRunning) {
		t.Fatalf("migration rows = %+v err=%v, want the single RUNNING row untouched", rows, err)
	}
	binding, err := GetBinding(ctx, db, space.UID)
	if err != nil || binding.FsUUID != "fresh-tgt" {
		t.Fatalf("binding = %+v err=%v, want the switched fresh-tgt row intact", binding, err)
	}
	final, err := GetSpace(ctx, db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space = %+v err=%v, want still Managed", final, err)
	}
	records, err := ListMountRecords(ctx, db)
	if err != nil {
		t.Fatalf("list mount records: %v", err)
	}
	targetSettled := false
	for _, r := range records {
		if r.SpaceID == space.UID && r.Device == migTargetRef && r.State == MountStateApplied {
			targetSettled = true
		}
	}
	if !targetSettled {
		t.Fatalf("mount records = %+v, want the settled target record intact", records)
	}

	// 迁移收敛:放行后照常 SUCCEEDED(串行重放不被并发交错误伤)。
	close(park.release)
	if err := <-done; err != nil {
		t.Fatalf("migrate after the interleave: %v", err)
	}

	// 串行销毁:切后世界的新预览新锚,照常执行(拒绝是锚的,不是楔死的)。
	plan2, err := d.Preview(ctx, space.UID)
	if err != nil {
		t.Fatalf("re-preview: %v", err)
	}
	out, err := d.Destroy(ctx, DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan2.Anchor, Confirm: true})
	if err != nil {
		t.Fatalf("serial destroy after the migration settled: %v", err)
	}
	if out.Space.Management != ManagementExternal {
		t.Fatalf("space = %s, want External after the serial destroy", out.Space.Management)
	}
	if wipe.calls != 1 {
		t.Fatalf("wipe calls = %d, want exactly 1 (the refused attempt stays zero-effect)", wipe.calls)
	}
}

// blockingRefResolver 是 naslo-jl8k 交错钉测的销毁预检观察缝包装:第
// blockOn 次调用(1 起)先发签并阻塞到 release,再照常透传底层解析——
// 把销毁链确定性停在预检 loadDeviceReferences 的挂载引用解析腿。此刻
// ListOpenSpaceMigrations 已读毕(装载序在引用解析之前,create_disk.go
// loadDeviceReferences):返回的引用事实定格为「无开放迁移行」的旧世
// 界,而预检尚未返回——正是「销毁预检已过、迁移行尚不存在」的交错窗。
type blockingRefResolver struct {
	inner   DeviceRefResolver
	blockOn int
	calls   int
	entered chan struct{}
	release chan struct{}
}

func (r *blockingRefResolver) ResolveDeviceRef(ctx context.Context, ref string) (string, error) {
	r.calls++
	if r.calls == r.blockOn {
		r.entered <- struct{}{}
		<-r.release
	}
	return r.inner.ResolveDeviceRef(ctx, ref)
}

// TestDestroyPrecheckedThenMigrateHoldsSourceKeyRefusesDestroy 钉第三向
// (naslo-jl8k):销毁预检的引用装载以「无迁移行」收尾(替身阻塞钉死装
// 载完成、预检未返回的窗口),迁移随后落行并持{目标∪源}键——销毁继续
// 走到自己的 (2.5) 键占用时撞上迁移的源键,typed OPERATION_IN_PROGRESS
// 拒绝:零卸载、零擦除、零台账变更;迁移不受扰照常收敛 SUCCEEDED。修前
// 迁移只持目标键,销毁占源盘键畅通,umount+wipe 会与复制读窗并发。
func TestDestroyPrecheckedThenMigrateHoldsSourceKeyRefusesDestroy(t *testing.T) {
	ctx := context.Background()
	db := mustOpenDB(t)
	srcDir, staging := t.TempDir(), t.TempDir()
	space, _, srcRecord := seedMigratableSpace(t, db, srcDir)

	gate := NewCreateSerialGate() // 生产形状:迁移面与销毁链共享同一张装配闸
	migScans := []*CommittedScan{
		migScan(srcDir, "", "", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:16"),
		migScan(srcDir, "fresh-tgt", "ext4", "8:32"),
	}
	m, _ := newTestMigrator(t, db, migScans, &fakeQuiescenceProbe{proven: true},
		&treeCopyEngine{}, &fakeSwapEffect{targetMM: "8:32"}, srcDir, gate)
	park := &blockingScanSource{inner: m.scans, blockOn: 3,
		entered: make(chan struct{}, 1), release: make(chan struct{})}
	m.scans = park

	// 销毁器:预览与执行期预检各消费一笔切前世界(源盘 pool-fs 在管、
	// 产品路径由 8:16 承载);引用解析替身在预览后换入,阻塞点 = 执行期
	// 预检的装载腿(种子世界恰一条 APPLIED 挂载记录,每次预检一笔解析)。
	d, _, wipe, _, caller := newTestDestroyer(t, db, testForeignSource{},
		destroyScanAt(srcDir), destroyScanAt(srcDir))
	d.gate = gate // 包内直注:销毁链接入共享装配闸(naslo-3bcc;与第一向同款)
	plan, err := d.Preview(ctx, space.UID)
	if err != nil {
		t.Fatalf("preview: %v", err)
	}
	refPark := &blockingRefResolver{inner: d.pre.refs, blockOn: 1,
		entered: make(chan struct{}, 1), release: make(chan struct{})}
	d.pre.refs = refPark

	// 销毁起步:停在预检引用装载腿——开放迁移行已读毕(零行),预检
	// 尚未返回、(2.5) 键占用未发生。
	done := make(chan error, 1)
	go func() {
		_, err := d.Destroy(ctx, DestroySpaceRequest{SpaceUID: space.UID, Anchor: plan.Anchor, Confirm: true})
		done <- err
	}()
	<-refPark.entered

	// 后到者:同空间迁移(源 8:16 → 目标 8:32)落行进入链内,停在第 3
	// 笔观察(切换已落、行 RUNNING、闸键仍持有)。键集 = {目标∪源}
	// (naslo-jl8k):源成员键与销毁的成员集键同一词形(major:minor)。
	migDone := make(chan error, 1)
	go func() {
		_, err := m.Migrate(ctx, space.UID, migReq(staging))
		migDone <- err
	}()
	<-park.entered
	if !gate.IsHeld("8:32") || !gate.IsHeld("8:16") {
		t.Fatal("the in-flight migration must hold the shared gate keys on both its target and its source member")
	}
	rows, err := ListMigrationsBySpace(ctx, db, space.UID)
	if err != nil || len(rows) != 1 || rows[0].Outcome != string(MigrationOutcomeRunning) {
		t.Fatalf("migration rows = %+v err=%v, want the single RUNNING row of the in-flight migration", rows, err)
	}

	// 放行销毁预检:引用事实是阻塞前读毕的旧世界(无迁移行),四拒腿
	// 照常放行——但 (2.5) 的成员集键占用撞上迁移的源键 → typed
	// OPERATION_IN_PROGRESS,零卸载、零擦除。
	close(refPark.release)
	if err := <-done; !errs.Is(err, errs.CodeOperationInProgress) {
		t.Fatalf("concurrent destroy err = %v, want typed OPERATION_IN_PROGRESS (the migration holds the source member key)", err)
	}
	if wipe.calls != 0 {
		t.Fatalf("refused destroy ran the wipe: %v", wipe.requests)
	}
	if len(caller.actions) != 0 {
		t.Fatalf("refused destroy touched the mount ledger legs: %v (want zero unmount effects)", caller.actions)
	}
	// 台账原样:空间在管、绑定与源挂载记录未动。
	final, err := GetSpace(ctx, db, space.UID)
	if err != nil || final.Management != ManagementManaged {
		t.Fatalf("space = %+v err=%v, want still Managed", final, err)
	}
	binding, err := GetBinding(ctx, db, space.UID)
	if err != nil || binding.FsUUID != "fresh-tgt" {
		t.Fatalf("binding = %+v err=%v, want the switched fresh-tgt row intact", binding, err)
	}
	got, err := GetMountRecord(ctx, db, srcRecord.UID)
	if err != nil || got.State != MountStateRemoved {
		t.Fatalf("source mount record = %s err=%v, want REMOVED (unmounted by the settled migration, not by the refused destroy)", got.State, err)
	}

	// 迁移不受扰:放行后照常收敛 SUCCEEDED。
	close(park.release)
	if err := <-migDone; err != nil {
		t.Fatalf("migrate after the interleave: %v", err)
	}
}
