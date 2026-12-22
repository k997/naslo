package ftpsftp

// 文件面控制钉测:Apply 管线的真实文件 IO(临时目录,非 root 全绿)——
// 备份、原子写、读回复核、typed 拒绝、诚实回执。进程腿(重启语义)在
// vertical_test.go 以真二进制钉死。

import (
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func testSpec(t *testing.T) (Spec, ConfigInput, UsersInput) {
	t.Helper()
	root := t.TempDir()
	cfgIn := fixtureConfig()
	cfgIn.UsersDumpPath = filepath.Join(root, "users-dump.json")
	cfgIn.TemplatesPath = filepath.Join(root, "templates")
	usersIn := fixtureUsers()
	usersIn.Dir = filepath.Join(root, "share")
	return Spec{ConfigPath: filepath.Join(root, "sftpgo.json")}, cfgIn, usersIn
}

func TestApplyFirstGeneration(t *testing.T) {
	spec, cfgIn, usersIn := testSpec(t)
	r, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{})
	if err != nil {
		t.Fatal(err)
	}
	if r.State != StateApplied {
		t.Fatalf("state = %q (%s; err=%v), want applied", r.State, r.Detail, r.Err)
	}
	if !r.RestartPending {
		t.Fatal("the receipt must carry restart-pending: the backend does not hot-reload (pinned)")
	}
	if r.Observation.Availability != "Available" {
		t.Fatalf("file axes must fold Available, got %q (%+v)", r.Observation.Availability, r.Observation)
	}
	// 写后必观察:文件确实在盘上,且 digest 与回执一致。
	body, err := os.ReadFile(spec.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if digestOf(string(body)) != r.ConfigDigest {
		t.Fatal("on-disk config digest differs from the receipt")
	}
	dump, err := os.ReadFile(cfgIn.UsersDumpPath)
	if err != nil {
		t.Fatal(err)
	}
	if digestOf(string(dump)) != r.UsersDigest {
		t.Fatal("on-dump digest differs from the receipt")
	}
	// 首落盘:无备份对象。
	if _, err := os.Stat(spec.ConfigPath + ".bak"); !os.IsNotExist(err) {
		t.Fatalf("first apply must not leave a config backup: %v", err)
	}
}

func TestApplySecondGenerationBacksUp(t *testing.T) {
	spec, cfgIn, usersIn := testSpec(t)
	firstReceipt, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{})
	if err != nil {
		t.Fatal(err)
	}
	first, err := os.ReadFile(spec.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	// 第二代:FTP binding 移除(binding 停 = 渲染输入的进出)。基线 =
	// 第一代的确认 digest(§4.3:重验版本)。
	gen2 := cfgIn
	gen2.FTP = nil
	r, err := Apply(spec, gen2, usersIn, ApplyBaselines{ConfigDigest: firstReceipt.ConfigDigest, UsersDigest: firstReceipt.UsersDigest})
	if err != nil || r.State != StateApplied {
		t.Fatalf("second apply = %+v/%v", r, err)
	}
	bak, err := os.ReadFile(spec.ConfigPath + ".bak")
	if err != nil {
		t.Fatal(err)
	}
	if string(bak) != string(first) {
		t.Fatal("the backup must hold the previous generation byte-for-byte")
	}
	if digestOf(string(bak)) == r.ConfigDigest {
		t.Fatal("generation 2 must be a different digest")
	}
}

// TestApplyUnwritableTargetRefused:落盘点是一个目录 → 读取理解腿 typed
// 拒绝,零写入(config-mutation §1:理解不了现状就不写)。
func TestApplyUnwritableTargetRefused(t *testing.T) {
	spec, cfgIn, usersIn := testSpec(t)
	if err := os.MkdirAll(cfgIn.UsersDumpPath, 0o755); err != nil {
		t.Fatal(err)
	}
	r, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want typed INTERNAL", err)
	}
	if r.State != "" {
		t.Fatalf("a refused apply records nothing: %+v", r)
	}
	if _, err := os.Stat(spec.ConfigPath); !os.IsNotExist(err) {
		t.Fatalf("zero-touch: the config must not exist after the refusal: %v", err)
	}
}

// TestApplyUnreadableExistingRefused:现有文件不可读 = 理解不了现状 →
// 零写入 typed 拒绝(config-mutation §1:无法保证不破坏时拒绝写入)。
func TestApplyUnreadableExistingRefused(t *testing.T) {
	if os.Geteuid() == 0 {
		t.Skip("the unreadable-file leg needs a non-root euid (root reads regardless of mode)")
	}
	spec, cfgIn, usersIn := testSpec(t)
	if err := os.WriteFile(spec.ConfigPath, []byte("previous"), 0o000); err != nil {
		t.Fatal(err)
	}
	r, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{ConfigDigest: digestOf("previous")})
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("err = %v, want typed INTERNAL", err)
	}
	if r.State != "" {
		t.Fatalf("a refused apply records nothing: %+v", r)
	}
	// 检查完回执再恢复权限读回:文件必须原样。
	if err := os.Chmod(spec.ConfigPath, 0o600); err != nil {
		t.Fatal(err)
	}
	got, err := os.ReadFile(spec.ConfigPath)
	if err != nil {
		t.Fatal(err)
	}
	if string(got) != "previous" {
		t.Fatal("the refused apply must leave the managed file untouched")
	}
}

// TestApplyTypedRenderRefusalIsZeroTouch:渲染拒绝(422)在触宿主之前。
func TestApplyTypedRenderRefusalIsZeroTouch(t *testing.T) {
	spec, cfgIn, usersIn := testSpec(t)
	bad := cfgIn
	bad.TemplatesPath = "relative-templates"
	r, err := Apply(spec, bad, usersIn, ApplyBaselines{})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("err = %v, want SCHEMA_INVALID", err)
	}
	if r.State != "" {
		t.Fatalf("a refused apply records nothing: %+v", r)
	}
	if _, err := os.Stat(spec.ConfigPath); !os.IsNotExist(err) {
		t.Fatalf("zero-touch: the config must not exist after a render refusal: %v", err)
	}
}

// TestApplyDetailCarriesRestartFact:applied 回执的 Detail 必须携带「无热
// 加载、重启归监督」的诚实事实(实测钉死的后端语义,不冒充生效)。
func TestApplyDetailCarriesRestartFact(t *testing.T) {
	spec, cfgIn, usersIn := testSpec(t)
	r, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{})
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(r.Detail, "restart") {
		t.Fatalf("the applied detail must name the restart duty: %q", r.Detail)
	}
}

func TestSpecValidate(t *testing.T) {
	if err := (Spec{ConfigPath: "rel"}).Validate(); err == nil {
		t.Fatal("relative config path must refuse")
	}
	if err := (Spec{ConfigPath: ""}).Validate(); err == nil {
		t.Fatal("empty config path must refuse")
	}
	if err := (Spec{ConfigPath: "/var/lib/naslo/sftpgo.json"}).Validate(); err != nil {
		t.Fatalf("valid spec: %v", err)
	}
}

// --- Apply 授权闸与基线重验(naslo-lim.2)----------------------------------

// TestApplyWithoutGrantIsRefusedWithImpact:只纳管 binding(已接线、零
// 授权)后,实例级写被 typed 拒绝,错误携带完整影响面(逐 listener、
// 共享用户 dump、共享字段)与所需范围(SharedConfig+SharedUsers)。

// TestApplyExpectedDigestArms 基线重验四臂(§4.3「重验版本」):空基线
// 遇在场文件、陈旧基线遇漂移字节、基线相符照常、基线遇文件消失。
func TestApplyExpectedDigestArms(t *testing.T) {
	t.Run("empty baseline over existing config refuses", func(t *testing.T) {
		spec, cfgIn, usersIn := testSpec(t)
		if err := os.WriteFile(spec.ConfigPath, []byte("host edited this"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{})
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
		}
		got, _ := os.ReadFile(spec.ConfigPath)
		if string(got) != "host edited this" {
			t.Fatal("a baseline-refused apply must not touch the managed file")
		}
	})
	t.Run("stale config baseline refuses with observed digest", func(t *testing.T) {
		spec, cfgIn, usersIn := testSpec(t)
		if err := os.WriteFile(spec.ConfigPath, []byte("host edited this"), 0o600); err != nil {
			t.Fatal(err)
		}
		_, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{ConfigDigest: "deadbeef"})
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
		}
		if !strings.Contains(err.Error(), digestOf("host edited this")) {
			t.Fatalf("the refusal must carry the observed digest for resubmission: %v", err)
		}
	})
	t.Run("matching baselines proceed", func(t *testing.T) {
		spec, cfgIn, usersIn := testSpec(t)
		first, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{})
		if err != nil || first.State != StateApplied {
			t.Fatalf("first apply = %+v/%v", first, err)
		}
		second, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{ConfigDigest: first.ConfigDigest, UsersDigest: first.UsersDigest})
		if err != nil || second.State != StateApplied {
			t.Fatalf("resubmission on the current baseline = %+v/%v", second, err)
		}
	})
	t.Run("missing dump with baseline refuses", func(t *testing.T) {
		spec, cfgIn, usersIn := testSpec(t)
		_, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{UsersDigest: "deadbeef"})
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("err = %v, want RESOURCE_VERSION_CONFLICT (baseline claims a generation the disk no longer holds)", err)
		}
	})
}

// TestApplyExternalWriteDuringBackupPrepRefused(naslo-mpfl):基线核对后、
// 写入前(备份工件落定瞬间)外部字节落盘 → 备份落定后的基线再核对腿必须
// typed RESOURCE_VERSION_CONFLICT,绝不静默覆盖外部写入(s3gateway 手法
// naslo-1toy 补齐;修前根因:verifyBaseline 读1 与 backupForWrite 读2 是两次
// 独立读取,读2 字节不参与任何比对直接成为备份,检查后到写入无再核对)。
func TestApplyExternalWriteDuringBackupPrepRefused(t *testing.T) {
	spec, cfgIn, usersIn := testSpec(t)
	old := "{\"old\": \"config\"}\n"
	if err := os.WriteFile(spec.ConfigPath, []byte(old), 0o600); err != nil {
		t.Fatal(err)
	}
	foreign := "{\"external editor\": \"landed during the backup window\"}\n"
	fileIO := applyIO{readFile: os.ReadFile, writeFile: writeFileAtomic}
	atomicWrite := fileIO.writeFile
	fileIO.writeFile = func(path string, data []byte) error {
		if err := atomicWrite(path, data); err != nil {
			return err
		}
		if path == spec.ConfigPath+".bak" {
			// 备份工件落定的瞬间,外部编辑器写入管理文件——正好落在
			// 基线核对之后、本次写入之前的窗口里。
			return os.WriteFile(spec.ConfigPath, []byte(foreign), 0o600)
		}
		return nil
	}

	r, err := apply(fileIO, spec, cfgIn, usersIn,
		ApplyBaselines{ConfigDigest: digestOf(old)})
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("apply = %v, want typed RESOURCE_VERSION_CONFLICT", err)
	}
	if r.State != "" {
		t.Fatalf("a refused apply records nothing: %+v", r)
	}
	if got, rerr := os.ReadFile(spec.ConfigPath); rerr != nil || string(got) != foreign {
		t.Fatalf("the external write must survive verbatim: %q/%v", got, rerr)
	}
	if _, serr := os.Stat(cfgIn.UsersDumpPath); !os.IsNotExist(serr) {
		t.Fatal("a refused apply must leave the users dump untouched")
	}
	if bak, berr := os.ReadFile(spec.ConfigPath + ".bak"); berr != nil || string(bak) != old {
		t.Fatalf("the backup must hold the baseline-checked bytes, not the external bytes: %q/%v", bak, berr)
	}
}

// --- §4.3 失败恢复(naslo-i2w 横切验收钉测;IO 缝脚本化)--------------------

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
	spec      Spec
	cfgIn     ConfigInput
	usersIn   UsersInput
	oldCfg    string
	oldDump   string
	baselines ApplyBaselines
	artCfg    Artifact
	artUsers  Artifact
}

func newRestoreFixture(t *testing.T) restoreFixture {
	t.Helper()
	spec, cfgIn, usersIn := testSpec(t)
	f := restoreFixture{
		io:      newScriptedApplyIO(),
		spec:    spec,
		cfgIn:   cfgIn,
		usersIn: usersIn,
		oldCfg:  "{\"old\": \"config\"}\n",
		oldDump: "{\"old\": \"users\"}\n",
	}
	art, err := RenderConfig(cfgIn)
	if err != nil {
		t.Fatal(err)
	}
	f.artCfg = art
	artU, err := RenderUsers(usersIn)
	if err != nil {
		t.Fatal(err)
	}
	f.artUsers = artU
	f.baselines = ApplyBaselines{ConfigDigest: digestOf(f.oldCfg), UsersDigest: digestOf(f.oldDump)}
	return f
}

// TestApplyDumpWriteFailureRestoresConfig:dump 写确证失败 → 整份变更按
// 失败结算;dump 裁决 = 旧字节仍在(变更未落盘,无需恢复),config 一并
// 回滚(§4.3:一次 Apply 是一份逻辑变更,不留半份新代际在盘),恢复后
// 读回 = 旧配置逐字。
func TestApplyDumpWriteFailureRestoresConfig(t *testing.T) {
	f := newRestoreFixture(t)
	f.io.reads[f.spec.ConfigPath] = [][]byte{
		[]byte(f.oldCfg), []byte(f.oldCfg), // 基线、备份后再核对
		[]byte(f.artCfg.Body), // 回滚裁决:config 仍是本次写入
		[]byte(f.oldCfg),      // 恢复读回:旧配置逐字
	}
	f.io.reads[f.cfgIn.UsersDumpPath] = [][]byte{
		[]byte(f.oldDump), []byte(f.oldDump), // 基线、备份后再核对
		[]byte(f.oldDump), // dump 裁决:旧字节仍在(写入未落地)
	}
	f.io.writeFail[f.cfgIn.UsersDumpPath] = 1

	r, err := apply(f.io.face(), f.spec, f.cfgIn, f.usersIn, f.baselines)
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), f.cfgIn.UsersDumpPath) {
		t.Fatalf("apply = %v, want the typed dump write failure", err)
	}
	if r.State != StateUnknown {
		t.Fatalf("state = %q, want unknown (not applied; Err carries the definite facts)", r.State)
	}
	if !strings.Contains(r.Detail, "unchanged-old") {
		t.Fatalf("dump verdict must be unchanged-old: %q", r.Detail)
	}
	if !strings.Contains(r.Detail, "rollback of the config half: restored") {
		t.Fatalf("config rollback must be restored: %q", r.Detail)
	}
	// 恢复写:config 被写回旧字节;dump 无恢复写(裁决 = 未落盘,无需恢复)。
	if got := string(f.io.writeBodies[f.spec.ConfigPath]); got != f.oldCfg {
		t.Fatalf("config restore wrote %q, want the previous bytes verbatim", got)
	}
	if n := f.io.writesN[f.cfgIn.UsersDumpPath]; n != 1 {
		t.Fatalf("dump writes = %d, want exactly 1 (no restore write for an unchanged-old verdict)", n)
	}
}

// TestApplyDumpWriteFailureKeepsDriftedConfig:回滚裁决发现 config 已被
// 外部落笔(既非本次写入也非备份)→ 绝不自动覆盖,保留实际状态,两份
// digest 在 Detail 可见。
func TestApplyDumpWriteFailureKeepsDriftedConfig(t *testing.T) {
	f := newRestoreFixture(t)
	foreign := "{\"external editor was here\": true}\n"
	f.io.reads[f.spec.ConfigPath] = [][]byte{
		[]byte(f.oldCfg), []byte(f.oldCfg),
		[]byte(foreign), // 回滚裁决:config 已被外部字节替换
	}
	f.io.reads[f.cfgIn.UsersDumpPath] = [][]byte{
		[]byte(f.oldDump), []byte(f.oldDump),
		[]byte(f.oldDump),
	}
	f.io.writeFail[f.cfgIn.UsersDumpPath] = 1

	r, err := apply(f.io.face(), f.spec, f.cfgIn, f.usersIn, f.baselines)
	if !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("apply = %v, want typed INTERNAL", err)
	}
	if !strings.Contains(r.Detail, "rollback of the config half: kept-drift") ||
		!strings.Contains(r.Detail, "no automatic overwrite") {
		t.Fatalf("config rollback must keep the drifted state: %q", r.Detail)
	}
	if !strings.Contains(r.Detail, f.artCfg.Digest) {
		t.Fatalf("detail must carry this submission's digest: %q", r.Detail)
	}
	if n := f.io.writesN[f.spec.ConfigPath]; n != 1 {
		t.Fatalf("config writes = %d, want exactly 1 (a drifted file is never overwritten)", n)
	}
}

// TestApplyConfigWriteFailureUnchangedOld:config 写确证失败且裁决读到旧
// 字节 = 变更未落盘,实际状态已是旧配置;dump 零触碰(管线止步)。
func TestApplyConfigWriteFailureUnchangedOld(t *testing.T) {
	f := newRestoreFixture(t)
	f.io.reads[f.spec.ConfigPath] = [][]byte{
		[]byte(f.oldCfg), []byte(f.oldCfg), // 基线、备份后再核对
		[]byte(f.oldCfg), // 裁决:旧字节仍在
	}
	f.io.reads[f.cfgIn.UsersDumpPath] = [][]byte{
		[]byte(f.oldDump), []byte(f.oldDump), // 基线、备份后再核对
	}
	f.io.writeFail[f.spec.ConfigPath] = 1

	r, err := apply(f.io.face(), f.spec, f.cfgIn, f.usersIn, f.baselines)
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), f.spec.ConfigPath) {
		t.Fatalf("apply = %v, want the typed config write failure", err)
	}
	if r.State != StateUnknown {
		t.Fatalf("state = %q, want unknown", r.State)
	}
	if !strings.Contains(r.Detail, "unchanged-old") {
		t.Fatalf("config verdict must be unchanged-old: %q", r.Detail)
	}
	if n := f.io.writesN[f.cfgIn.UsersDumpPath]; n != 0 {
		t.Fatalf("dump writes = %d, want 0 (the pipeline stops at the failed first file)", n)
	}
	if n := f.io.readsN[f.cfgIn.UsersDumpPath]; n != 2 {
		t.Fatalf("dump reads = %d, want 2 (baseline + post-backup re-verify only)", n)
	}
}

// TestApplyConfigWriteFailureFirstLandingClearedFileKeepsDrift(naslo-etq1):
// 首落盘(无备份)写确证失败 + 裁决时文件已被外部清空为 0 字节——首落盘的
// 旧态是「文件不在场」,不是空文件,裁决不得误报 unchanged-old(它会声称
// 「变更从未落盘、现场即旧态」误导恢复操作)。字节序陷阱:bytesEqual(空,
// nil) == true,须由 backup != nil 前置守卫(smb/nfs 同款)挡回 kept-drift。
func TestApplyConfigWriteFailureFirstLandingClearedFileKeepsDrift(t *testing.T) {
	spec, cfgIn, usersIn := testSpec(t)
	readsN := map[string]int{}
	writesN := map[string]int{}
	io := applyIO{
		readFile: func(path string) ([]byte, error) {
			readsN[path]++
			if path == spec.ConfigPath && readsN[path] >= 3 {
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

	r, err := apply(io, spec, cfgIn, usersIn, ApplyBaselines{})
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), spec.ConfigPath) {
		t.Fatalf("apply = %v, want the typed config write failure", err)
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
	if n := writesN[spec.ConfigPath]; n != 1 {
		t.Fatalf("config writes = %d, want exactly 1 (the failed attempt; no restore object exists to write)", n)
	}
}

// TestApplyConfigReadbackDriftKeepsState:config 读回复核不过关且裁决读到
// 外部字节 → 不结算(unknown),绝不自动覆盖;已写盘的 dump 一并回滚裁决
// (仍是本次写入 → 恢复,读回 = 旧配置逐字)。
func TestApplyConfigReadbackDriftKeepsState(t *testing.T) {
	f := newRestoreFixture(t)
	foreign := "{\"tampered\": 1}\n"
	f.io.reads[f.spec.ConfigPath] = [][]byte{
		[]byte(f.oldCfg), []byte(f.oldCfg), // 基线、备份后再核对
		[]byte(foreign), // 读回复核:不是渲染产物
		[]byte(foreign), // 恢复裁决:仍是外部字节
	}
	f.io.reads[f.cfgIn.UsersDumpPath] = [][]byte{
		[]byte(f.oldDump), []byte(f.oldDump), // 基线、备份后再核对
		[]byte(f.artUsers.Body), // dump 回滚裁决:仍是本次写入 → 恢复
		[]byte(f.oldDump),       // 恢复读回:旧配置逐字
	}

	r, err := apply(f.io.face(), f.spec, f.cfgIn, f.usersIn, f.baselines)
	if !errs.Is(err, errs.CodeInternal) || !strings.Contains(err.Error(), "read-back") {
		t.Fatalf("apply = %v, want the typed read-back refusal", err)
	}
	if r.State != StateUnknown {
		t.Fatalf("state = %q, want unknown", r.State)
	}
	if !strings.Contains(r.Detail, "kept-drift") {
		t.Fatalf("config verdict must be kept-drift: %q", r.Detail)
	}
	if !strings.Contains(r.Detail, "rollback of the users dump half: restored") {
		t.Fatalf("the written dump must be rolled back: %q", r.Detail)
	}
	if got := string(f.io.writeBodies[f.cfgIn.UsersDumpPath]); got != f.oldDump {
		t.Fatalf("dump restore wrote %q, want the previous bytes verbatim", got)
	}
	if n := f.io.writesN[f.cfgIn.UsersDumpPath]; n != 2 {
		t.Fatalf("dump writes = %d, want 2 (the apply write + the restore write)", n)
	}
}

// TestApplyAliasedProductPathsRefusedBeforeIO 钉形状门(naslo-597q9):
// config 与 users dump 别名同一路径时,基线重验/备份/读回的「两份不同
// 文件」前提不成立——同路径第二次写覆盖第一次,恢复裁决把自家产物误
// 诊为 kept-drift。修前该形状直达 IO;修后 typed 422 零触盘。
func TestApplyAliasedProductPathsRefusedBeforeIO(t *testing.T) {
	spec, cfgIn, usersIn := testSpec(t)
	cfgIn.UsersDumpPath = spec.ConfigPath
	_, err := Apply(spec, cfgIn, usersIn, ApplyBaselines{})
	if !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("aliased apply = %v, want SCHEMA_INVALID (zero IO)", err)
	}
	if _, rerr := os.Stat(spec.ConfigPath); !os.IsNotExist(rerr) {
		t.Fatalf("aliased apply touched the disk: %v", rerr)
	}
}
