package gerbera

// 文件面控制钉测:Apply 管线的真实文件 IO(临时目录,非 root 全绿)——
// 授权闸、基线重验、备份、原子写、读回复核、typed 拒绝、诚实回执。
// 容器腿(deploy/重建/门面结算)在 vertical_test.go 以真 docker 钉死。

import (
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

// newAuthzDB 铸授权面的一次性控制库(ftpsftp control_test.go 同款构造:
// 每份授权面一个空库,测试间的授权互不可见)。

func testPaths(t *testing.T) Paths {
	t.Helper()
	root := t.TempDir()
	return Paths{
		PlanPath:   filepath.Join(root, "plan.json"),
		ConfigPath: filepath.Join(root, "config.xml"),
	}
}

func TestApplyFirstGeneration(t *testing.T) {
	in := testInput()
	paths := testPaths(t)
	r, err := Apply(paths, in, ApplyBaselines{})
	if err != nil {
		t.Fatalf("apply: %v", err)
	}
	if r.State != StateApplied {
		t.Fatalf("first landing must apply, got state=%q detail=%q", r.State, r.Detail)
	}
	if !r.RestartPending {
		t.Fatal("the receipt must carry RestartPending (the backend has no config hot reload, pinned live)")
	}
	planBody, err := os.ReadFile(paths.PlanPath)
	if err != nil {
		t.Fatal(err)
	}
	configBody, err := os.ReadFile(paths.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if r.PlanDigest != sha256Sum(string(planBody)) || r.ConfigDigest != sha256Sum(string(configBody)) {
		t.Fatal("the receipt digests must equal the landed bytes")
	}
	// 文件面观察全正。
	if r.Observation.Availability != "Available" {
		t.Fatalf("the file axes must fold all-positive, got %+v", r.Observation)
	}
}

func TestApplyBaselineSeam(t *testing.T) {
	in := testInput()
	paths := testPaths(t)
	first, err := Apply(paths, in, ApplyBaselines{})
	if err != nil || first.State != StateApplied {
		t.Fatalf("first landing: %v %+v", err, first)
	}
	currentPlan, _ := os.ReadFile(paths.PlanPath)
	currentConfig, _ := os.ReadFile(paths.ConfigPath)
	baselines := ApplyBaselines{PlanDigest: sha256Sum(string(currentPlan)), ConfigDigest: sha256Sum(string(currentConfig))}

	// 同代际重提交(基线吻合):applied。
	in2 := in
	in2.FriendlyName = "naslo-media-v2"
	r, err := Apply(paths, in2, baselines)
	if err != nil || r.State != StateApplied {
		t.Fatalf("resubmit on the current generation must apply: %v %q", err, r.Detail)
	}

	// 外部漂移(手改 config):基于旧基线的提交 typed 拒绝、零触碰。
	currentConfig, _ = os.ReadFile(paths.ConfigPath)
	stale := baselines
	stale.ConfigDigest = first.ConfigDigest // 旧代际基线
	if err := os.WriteFile(paths.ConfigPath, []byte("hand edited"), 0o600); err != nil {
		t.Fatal(err)
	}
	before, _ := os.ReadFile(paths.PlanPath)
	_, err = Apply(paths, in2, stale)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("a stale submission must answer RESOURCE_VERSION_CONFLICT, got %v", err)
	}
	after, _ := os.ReadFile(paths.PlanPath)
	if string(before) != string(after) {
		t.Fatal("a refused apply must not touch any file")
	}
	// 拒绝携带当前观察 digest(observedDigest;重观察后基于新版重提交)。
	var ee *errs.Error
	if !errors.As(err, &ee) || ee.Details["observedDigest"] == "" {
		t.Fatalf("the refusal must carry the observed digest, got %v", err)
	}

	// 首落盘纪律:空基线要求文件必须不在场。
	paths2 := testPaths(t)
	if err := os.WriteFile(paths2.ConfigPath, []byte("<config/>"), 0o600); err != nil {
		t.Fatal(err)
	}
	if _, err := Apply(paths2, in, ApplyBaselines{}); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("a first landing over an existing file must be refused, got %v", err)
	}
}

func TestApplyCreatesRollingBackup(t *testing.T) {
	in := testInput()
	paths := testPaths(t)
	first, err := Apply(paths, in, ApplyBaselines{})
	if err != nil || first.State != StateApplied {
		t.Fatalf("first landing: %v state=%q detail=%q obs=%+v", err, first.State, first.Detail, first.Observation)
	}
	// 首落盘无备份对象。
	if _, err := os.Stat(paths.PlanPath + ".bak"); !os.IsNotExist(err) {
		t.Fatal("a first landing must not create a backup (nothing to roll back)")
	}
	currentPlan, _ := os.ReadFile(paths.PlanPath)
	currentConfig, _ := os.ReadFile(paths.ConfigPath)
	in2 := in
	in2.FriendlyName = "naslo-media-v2"
	if _, err := Apply(paths, in2, ApplyBaselines{
		PlanDigest: sha256Sum(string(currentPlan)), ConfigDigest: sha256Sum(string(currentConfig)),
	}); err != nil {
		t.Fatalf("second landing: %v", err)
	}
	bakPlan, err := os.ReadFile(paths.PlanPath + ".bak")
	if err != nil || string(bakPlan) != string(currentPlan) {
		t.Fatal("the second landing must roll the previous generation into <path>.bak")
	}
}

func TestApplyInputShapeRefused(t *testing.T) {
	in := testInput()
	in.Port = 80 // 后端 --help 逐字钉的下限之下。
	paths := testPaths(t)
	if _, err := Apply(paths, in, ApplyBaselines{}); err == nil {
		t.Fatal("an out-of-contract port must be refused before any IO")
	}
	if _, err := os.Stat(paths.PlanPath); !os.IsNotExist(err) {
		t.Fatal("the shape refusal must be zero-touch")
	}
}

// --- §4.3 失败恢复钉测(naslo-i2w 横切验收;ftpsftp control_test.go 同款
// 形状:IO 缝脚本化。恢复发生在写文件/读回段,与 reload 无关——本后端
// 无热加载,回执 RestartPending 恒真语义不在本族改动面)。-------------------

// scriptedApplyIO 按 (path, 第几次读/写) 脚本化 Apply 管线的文件 IO。
type scriptedApplyIO struct {
	reads  map[string][][]byte // path → 逐次读到的字节
	readsN map[string]int
	// writeFail:第 path 的第几次写返回错误(1 起);其余写成功。
	writeFail   map[string]int
	writesN     map[string]int
	writeBodies map[string][]byte
}

func newScriptedApplyIO() *scriptedApplyIO {
	return &scriptedApplyIO{
		reads:       map[string][][]byte{},
		readsN:      map[string]int{},
		writeFail:   map[string]int{},
		writesN:     map[string]int{},
		writeBodies: map[string][]byte{},
	}
}

func (s *scriptedApplyIO) readFile(path string) ([]byte, error) {
	seq := s.reads[path]
	n := s.readsN[path]
	s.readsN[path] = n + 1
	if n >= len(seq) {
		if len(seq) == 0 {
			return nil, fs.ErrNotExist
		}
		return seq[len(seq)-1], nil
	}
	return seq[n], nil
}

func (s *scriptedApplyIO) writeFile(path string, data []byte) error {
	s.writesN[path]++
	s.writeBodies[path] = append([]byte(nil), data...)
	if s.writeFail[path] == s.writesN[path] {
		return errs.E(errs.CodeInternal, "simulated write failure")
	}
	return nil
}

// face 把脚本缝装配成 Apply 管线的 applyIO 值。
func (s *scriptedApplyIO) face() applyIO {
	return applyIO{readFile: s.readFile, writeFile: s.writeFile}
}

// restoreFixture 是第二代 Apply 的脚本底座:两文件已有旧代际字节,基线 =
// 旧代际 digest;渲染产物取真渲染(读回脚本用它的逐字字节)。
type restoreFixture struct {
	io        *scriptedApplyIO
	paths     Paths
	in        ConfigInput
	oldPlan   string
	oldCfg    string
	baselines ApplyBaselines
	artPlan   Artifact
	artConfig Artifact
}

func newRestoreFixture(t *testing.T) restoreFixture {
	t.Helper()
	f := restoreFixture{
		io:      newScriptedApplyIO(),
		paths:   testPaths(t),
		in:      testInput(),
		oldPlan: "{\"old\": \"plan\"}\n",
		oldCfg:  "<config>old</config>\n",
	}
	art, err := RenderPlan(f.in)
	if err != nil {
		t.Fatal(err)
	}
	f.artPlan = art
	artC, err := RenderConfig(f.in)
	if err != nil {
		t.Fatal(err)
	}
	f.artConfig = artC
	f.baselines = ApplyBaselines{PlanDigest: sha256Sum(f.oldPlan), ConfigDigest: sha256Sum(f.oldCfg)}
	return f
}

// TestApplyConfigWriteFailureRestoresPlan:config(第二文件)写确证失败 →
// 整份变更按失败结算;config 裁决 = 旧字节仍在(变更未落盘,无需恢复),
// plan 一并回滚(§4.3:一次 Apply 是一份逻辑变更,不留半份新代际在盘),
// 恢复后读回 = 旧 plan 逐字。
func TestApplyConfigWriteFailureRestoresPlan(t *testing.T) {
	f := newRestoreFixture(t)
	f.io.reads[f.paths.PlanPath] = [][]byte{
		[]byte(f.oldPlan), []byte(f.oldPlan), // 基线、备份后再核对
		[]byte(f.artPlan.Body), // 回滚裁决:plan 仍是本次写入
		[]byte(f.oldPlan),      // 恢复读回:旧 plan 逐字
	}
	f.io.reads[f.paths.ConfigPath] = [][]byte{
		[]byte(f.oldCfg), []byte(f.oldCfg), // 基线、备份后再核对
		[]byte(f.oldCfg), // config 裁决:旧字节仍在(写入未落地)
	}
	f.io.writeFail[f.paths.ConfigPath] = 1

	r, err := apply(f.io.face(), f.paths, f.in, f.baselines)
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), f.paths.ConfigPath) {
		t.Fatalf("apply = %v, want the typed config write failure", err)
	}
	if r.State != StateUnknown {
		t.Fatalf("state = %q, want unknown (not applied; Err carries the definite facts)", r.State)
	}
	if !strings.Contains(r.Detail, "unchanged-old") {
		t.Fatalf("config verdict must be unchanged-old: %q", r.Detail)
	}
	if !strings.Contains(r.Detail, "rollback of the plan half: restored") {
		t.Fatalf("plan rollback must be restored: %q", r.Detail)
	}
	// 恢复读回:plan 被写回旧字节;config 无恢复写(裁决 = 未落盘,无需恢复)。
	if got := string(f.io.writeBodies[f.paths.PlanPath]); got != f.oldPlan {
		t.Fatalf("plan restore wrote %q, want the previous bytes verbatim", got)
	}
	if n := f.io.writesN[f.paths.ConfigPath]; n != 1 {
		t.Fatalf("config writes = %d, want exactly 1 (no restore write for an unchanged-old verdict)", n)
	}
}

// TestApplyConfigWriteFailureKeepsDriftedPlan:回滚裁决发现 plan 已被外部
// 落笔(既非本次写入也非备份)→ 绝不自动覆盖,保留实际状态,两份
// digest 在 Detail 可见。
func TestApplyConfigWriteFailureKeepsDriftedPlan(t *testing.T) {
	f := newRestoreFixture(t)
	foreign := "{\"external editor was here\": true}\n"
	f.io.reads[f.paths.PlanPath] = [][]byte{
		[]byte(f.oldPlan), []byte(f.oldPlan),
		[]byte(foreign), // 回滚裁决:plan 已被外部字节替换
	}
	f.io.reads[f.paths.ConfigPath] = [][]byte{
		[]byte(f.oldCfg), []byte(f.oldCfg),
		[]byte(f.oldCfg),
	}
	f.io.writeFail[f.paths.ConfigPath] = 1

	r, err := apply(f.io.face(), f.paths, f.in, f.baselines)
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("apply = %v, want typed INTERNAL", err)
	}
	if !strings.Contains(r.Detail, "rollback of the plan half: kept-drift") ||
		!strings.Contains(r.Detail, "no automatic overwrite") {
		t.Fatalf("plan rollback must keep the drifted state: %q", r.Detail)
	}
	if !strings.Contains(r.Detail, f.artPlan.Digest) {
		t.Fatalf("detail must carry this submission's digest: %q", r.Detail)
	}
	if n := f.io.writesN[f.paths.PlanPath]; n != 1 {
		t.Fatalf("plan writes = %d, want exactly 1 (a drifted file is never overwritten)", n)
	}
}

// TestApplyPlanWriteFailureUnchangedOld:plan(第一文件)写确证失败且裁决
// 读到旧字节 = 变更未落盘,实际状态已是旧配置;config 零触碰(管线止步)。
func TestApplyPlanWriteFailureUnchangedOld(t *testing.T) {
	f := newRestoreFixture(t)
	f.io.reads[f.paths.PlanPath] = [][]byte{
		[]byte(f.oldPlan), []byte(f.oldPlan), // 基线、备份后再核对
		[]byte(f.oldPlan), // 裁决:旧字节仍在
	}
	f.io.reads[f.paths.ConfigPath] = [][]byte{
		[]byte(f.oldCfg), []byte(f.oldCfg), // 基线、备份后再核对
	}
	f.io.writeFail[f.paths.PlanPath] = 1

	r, err := apply(f.io.face(), f.paths, f.in, f.baselines)
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), f.paths.PlanPath) {
		t.Fatalf("apply = %v, want the typed plan write failure", err)
	}
	if r.State != StateUnknown {
		t.Fatalf("state = %q, want unknown", r.State)
	}
	if !strings.Contains(r.Detail, "unchanged-old") {
		t.Fatalf("plan verdict must be unchanged-old: %q", r.Detail)
	}
	if n := f.io.writesN[f.paths.ConfigPath]; n != 0 {
		t.Fatalf("config writes = %d, want 0 (the pipeline stops at the failed first file)", n)
	}
	if n := f.io.readsN[f.paths.ConfigPath]; n != 2 {
		t.Fatalf("config reads = %d, want 2 (baseline + post-backup re-verify only)", n)
	}
}

// TestApplyPlanWriteFailureFirstLandingClearedFileKeepsDrift(naslo-etq1):
// 首落盘(无备份)写确证失败 + 裁决时文件已被外部清空为 0 字节——首落盘的
// 旧态是「文件不在场」,不是空文件,裁决不得误报 unchanged-old(它会声称
// 「变更从未落盘、现场即旧态」误导恢复操作)。字节序陷阱:bytesEqual(空,
// nil) == true,须由 backup != nil 前置守卫(smb/nfs 同款)挡回 kept-drift。
func TestApplyPlanWriteFailureFirstLandingClearedFileKeepsDrift(t *testing.T) {
	paths := testPaths(t)
	in := testInput()
	readsN := map[string]int{}
	writesN := map[string]int{}
	io := applyIO{
		readFile: func(path string) ([]byte, error) {
			readsN[path]++
			if path == paths.PlanPath && readsN[path] >= 3 {
				// 第 3 读 = 写失败后的恢复裁决腿:失败的写入未落地,
				// 外部行为已把文件清空为 0 字节(在场、非本次写入)。
				return []byte{}, nil
			}
			// 基线核对与备份后再核对:首落盘,文件必须不在场。
			return nil, fs.ErrNotExist
		},
		writeFile: func(path string, data []byte) error {
			writesN[path]++
			return errs.E(errs.CodeInternal, "simulated first-landing write failure")
		},
	}

	r, err := apply(io, paths, in, ApplyBaselines{})
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), paths.PlanPath) {
		t.Fatalf("apply = %v, want the typed plan write failure", err)
	}
	if r.State != StateUnknown {
		t.Fatalf("state = %q, want unknown", r.State)
	}
	if strings.Contains(r.Detail, "unchanged-old") {
		t.Fatalf("first landing has no previous generation — unchanged-old would claim the 0-byte file IS the old state: %q", r.Detail)
	}
	if !strings.Contains(r.Detail, "kept-drift") {
		t.Fatalf("a first-landing file externally cleared to 0 bytes must adjudicate kept-drift: %q", r.Detail)
	}
	if n := writesN[paths.PlanPath]; n != 1 {
		t.Fatalf("plan writes = %d, want exactly 1 (the failed attempt; no restore object exists to write)", n)
	}
}

// TestApplyPlanReadbackDriftKeepsState:plan 读回复核不过关且裁决读到外部
// 字节 → 不结算(unknown),绝不自动覆盖;已写盘的 config 一并回滚裁决
// (仍是本次写入 → 恢复,读回 = 旧 config 逐字)。
func TestApplyPlanReadbackDriftKeepsState(t *testing.T) {
	f := newRestoreFixture(t)
	foreign := "{\"tampered\": 1}\n"
	f.io.reads[f.paths.PlanPath] = [][]byte{
		[]byte(f.oldPlan), []byte(f.oldPlan), // 基线、备份后再核对
		[]byte(foreign), // 读回复核:不是渲染产物
		[]byte(foreign), // 恢复裁决:仍是外部字节
	}
	f.io.reads[f.paths.ConfigPath] = [][]byte{
		[]byte(f.oldCfg), []byte(f.oldCfg), // 基线、备份后再核对
		[]byte(f.artConfig.Body), // config 回滚裁决:仍是本次写入 → 恢复
		[]byte(f.oldCfg),         // 恢复读回:旧 config 逐字
	}

	r, err := apply(f.io.face(), f.paths, f.in, f.baselines)
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), "read-back") {
		t.Fatalf("apply = %v, want the typed read-back refusal", err)
	}
	if r.State != StateUnknown {
		t.Fatalf("state = %q, want unknown", r.State)
	}
	if !strings.Contains(r.Detail, "kept-drift") {
		t.Fatalf("plan verdict must be kept-drift: %q", r.Detail)
	}
	if !strings.Contains(r.Detail, "rollback of the config half: restored") {
		t.Fatalf("the written config must be rolled back: %q", r.Detail)
	}
	if got := string(f.io.writeBodies[f.paths.ConfigPath]); got != f.oldCfg {
		t.Fatalf("config restore wrote %q, want the previous bytes verbatim", got)
	}
	if n := f.io.writesN[f.paths.ConfigPath]; n != 2 {
		t.Fatalf("config writes = %d, want 2 (the apply write + the restore write)", n)
	}
}

// TestApplyConfigReadbackDriftKeepsState:config 读回复核不过关且裁决读到
// 外部字节 → 不结算(unknown);已写盘的 plan 一并回滚裁决(仍是本次写入
// → 恢复,读回 = 旧 plan 逐字)。
func TestApplyConfigReadbackDriftKeepsState(t *testing.T) {
	f := newRestoreFixture(t)
	foreign := "<config>tampered</config>\n"
	f.io.reads[f.paths.PlanPath] = [][]byte{
		[]byte(f.oldPlan), []byte(f.oldPlan), // 基线、备份后再核对
		[]byte(f.artPlan.Body), // plan 读回复核:本次写入
		[]byte(f.artPlan.Body), // plan 回滚裁决:仍是本次写入 → 恢复
		[]byte(f.oldPlan),      // 恢复读回:旧 plan 逐字
	}
	f.io.reads[f.paths.ConfigPath] = [][]byte{
		[]byte(f.oldCfg), []byte(f.oldCfg), // 基线、备份后再核对
		[]byte(foreign), // 读回复核:不是渲染产物
		[]byte(foreign), // 恢复裁决:仍是外部字节
	}

	r, err := apply(f.io.face(), f.paths, f.in, f.baselines)
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), "read-back") {
		t.Fatalf("apply = %v, want the typed read-back refusal", err)
	}
	if r.State != StateUnknown {
		t.Fatalf("state = %q, want unknown", r.State)
	}
	if !strings.Contains(r.Detail, "kept-drift") {
		t.Fatalf("config verdict must be kept-drift: %q", r.Detail)
	}
	if !strings.Contains(r.Detail, "rollback of the plan half: restored") {
		t.Fatalf("the written plan must be rolled back: %q", r.Detail)
	}
	if got := string(f.io.writeBodies[f.paths.PlanPath]); got != f.oldPlan {
		t.Fatalf("plan restore wrote %q, want the previous bytes verbatim", got)
	}
	if n := f.io.writesN[f.paths.PlanPath]; n != 2 {
		t.Fatalf("plan writes = %d, want 2 (the apply write + the restore write)", n)
	}
}

// TestApplyExternalWriteDuringBackupPrepRefused(naslo-mpfl):基线核对后、
// 写入前(备份工件落定瞬间)外部字节落盘 → 备份落定后的基线再核对腿必须
// typed RESOURCE_VERSION_CONFLICT,绝不静默覆盖外部写入(s3gateway 手法
// naslo-1toy 补齐;修前根因:verifyBaseline 读1 与 backupForWrite 读2 是两次
// 独立读取,读2 字节不参与任何比对直接成为备份,检查后到写入无再核对)。
func TestApplyExternalWriteDuringBackupPrepRefused(t *testing.T) {
	in := testInput()
	paths := testPaths(t)
	oldPlan := "{\"old\": \"plan\"}\n"
	if err := os.WriteFile(paths.PlanPath, []byte(oldPlan), 0o600); err != nil {
		t.Fatal(err)
	}
	foreign := "{\"external editor\": \"landed during the backup window\"}\n"
	fileIO := applyIO{readFile: os.ReadFile, writeFile: writeFileAtomic}
	atomicWrite := fileIO.writeFile
	fileIO.writeFile = func(path string, data []byte) error {
		if err := atomicWrite(path, data); err != nil {
			return err
		}
		if path == paths.PlanPath+".bak" {
			// 备份工件落定的瞬间,外部编辑器写入 plan——正好落在基线
			// 核对之后、本次写入之前的窗口里。
			return os.WriteFile(paths.PlanPath, []byte(foreign), 0o600)
		}
		return nil
	}

	r, err := apply(fileIO, paths, in,
		ApplyBaselines{PlanDigest: sha256Sum(oldPlan)})
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("apply = %v, want typed RESOURCE_VERSION_CONFLICT", err)
	}
	if r.State != "" {
		t.Fatalf("a refused apply records nothing: %+v", r)
	}
	if got, rerr := os.ReadFile(paths.PlanPath); rerr != nil || string(got) != foreign {
		t.Fatalf("the external write must survive verbatim: %q/%v", got, rerr)
	}
	if _, serr := os.Stat(paths.ConfigPath); !os.IsNotExist(serr) {
		t.Fatal("a refused apply must leave the config untouched")
	}
	if bak, berr := os.ReadFile(paths.PlanPath + ".bak"); berr != nil || string(bak) != oldPlan {
		t.Fatalf("the backup must hold the baseline-checked bytes, not the external bytes: %q/%v", bak, berr)
	}
}

// TestPathsValidateRejectsAliasedProducts 钉形状门(naslo-597q9):plan 与
// config.xml 别名同一路径时 Apply 的两份产物前提不成立——形状门在触盘
// 之前 typed 422。
func TestPathsValidateRejectsAliasedProducts(t *testing.T) {
	p := Paths{PlanPath: "/var/lib/naslo-gerbera/x/plan.json", ConfigPath: "/var/lib/naslo-gerbera/x/plan.json"}
	if err := p.Validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("aliased paths = %v, want SCHEMA_INVALID", err)
	}
}
