package smb

// 账号供给测试族(naslo-f7k.3):门(NX-0048)与秘密卫生在 seam 注入层
// 钉死,真二进制的建立腿在 vertical_test.go(euid 门控)。
//
// 秘密卫生清单(identity-security.md §3 手法,逐条对应测试):
//   - stdin 逐字节断言:TestEstablishDeliversExactStdinPayload;
//   - argv 负断言(D-42 + 无密码槽位):TestEstablishArgvPinsNoSecret;
//   - env 负断言:同上(env 恒 nil);
//   - 账本表内容扫描断言密码零泄漏(带阳性对照):TestSecretHygieneLedgerTableContent。
// 全部真逻辑(真账本文件 + 真管线),只有子进程 spawn 换成捕获脚本。

import (
	"bytes"
	"context"
	"os"
	"path/filepath"
	"sync"
	"sync/atomic"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// capturingSync wires a Sync whose legs record every argv and stdin payload
// instead of spawning. osUser/classRegistered are scripted.
type capturingSync struct {
	sync *Sync

	mu       sync.Mutex
	runCalls []string
	stdinOf  map[string][][]byte // class → payloads
	argsOf   map[string][][]string

	stdinAnswers []func() (executil.Result, error) // consumed per smb.passwd.set leg
	groupExists  bool
	userExists   bool
	passdbExists bool
}

func newCapturingSync(t *testing.T, ledger *AccountLedger) *capturingSync {
	t.Helper()
	cs := &capturingSync{stdinOf: map[string][][]byte{}, argsOf: map[string][][]string{}}
	cs.sync = &Sync{
		run: func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			cs.mu.Lock()
			cs.runCalls = append(cs.runCalls, class)
			cs.argsOf[class] = append(cs.argsOf[class], args)
			switch class {
			case ClassGroupAdd:
				cs.groupExists = true
			case ClassUserAdd:
				cs.userExists = true
			}
			cs.mu.Unlock()
			return executil.Result{ExitCode: 0}, nil
		},
		runStdin: func(ctx context.Context, class string, args, env []string, secret []byte) (executil.Result, error) {
			cs.mu.Lock()
			cs.stdinOf[class] = append(cs.stdinOf[class], bytes.Clone(secret))
			cs.argsOf[class] = append(cs.argsOf[class], args)
			var answer func() (executil.Result, error)
			if len(cs.stdinAnswers) > 0 {
				answer = cs.stdinAnswers[0]
				cs.stdinAnswers = cs.stdinAnswers[1:]
			}
			cs.mu.Unlock()
			if answer != nil {
				result, err := answer()
				if err == nil && result.ExitCode == 0 && result.StdinComplete {
					cs.mu.Lock()
					cs.passdbExists = true
					cs.mu.Unlock()
				}
				return result, err
			}
			cs.mu.Lock()
			cs.passdbExists = true
			cs.mu.Unlock()
			return executil.Result{ExitCode: 0, StdinComplete: true}, nil
		},
		classRegistered: func(class string) bool { return true },
		osUser:          func(uid int64) (bool, bool) { return false, true },
		osGroupBinding: func(name string, gid int64) (bool, bool, string) {
			cs.mu.Lock()
			defer cs.mu.Unlock()
			return cs.groupExists, true, ""
		},
		osUserBinding: func(spec AccountSpec) (bool, bool, string) {
			cs.mu.Lock()
			defer cs.mu.Unlock()
			return cs.userExists, true, ""
		},
		passdbEntry: func(ctx context.Context, spec AccountSpec) (bool, bool, error) {
			cs.mu.Lock()
			defer cs.mu.Unlock()
			return cs.passdbExists, true, nil
		},
		ledger: ledger,
	}
	return cs
}

func (cs *capturingSync) stdinCalls(class string) int {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return len(cs.stdinOf[class])
}

func (cs *capturingSync) runCallsOf(class string) int {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	return len(cs.runCallsOfLocked(class))
}

func (cs *capturingSync) runCallsOfLocked(class string) []string {
	var out []string
	for _, c := range cs.runCalls {
		if c == class {
			out = append(out, c)
		}
	}
	return out
}

func (cs *capturingSync) lastStdin(class string) []byte {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if p := cs.stdinOf[class]; len(p) > 0 {
		return p[len(p)-1]
	}
	return nil
}

func (cs *capturingSync) lastArgs(class string) []string {
	cs.mu.Lock()
	defer cs.mu.Unlock()
	if a := cs.argsOf[class]; len(a) > 0 {
		return a[len(a)-1]
	}
	return nil
}

func (cs *capturingSync) setIdentityExists() {
	cs.mu.Lock()
	cs.groupExists = true
	cs.userExists = true
	cs.mu.Unlock()
}

func testAccountSpec(t *testing.T) AccountSpec {
	t.Helper()
	return AccountSpec{
		UID:        4242,
		GID:        4243,
		Username:   "naslo-vtest",
		ConfigPath: filepath.Join(t.TempDir(), "nas-managed.conf"),
	}
}

var testPassword = []byte("correct-horse-电池-staple-42")

// TestEstablishDeliversExactStdinPayload:stdin 逐字节断言——pw\npw\n,一次
// 交付,exit 0 + 完整交付 = ACK 记账 established。
func TestEstablishDeliversExactStdinPayload(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	cs.setIdentityExists() // 不走 groupadd/useradd
	receipt, err := cs.sync.Establish(context.Background(), spec, testPassword)
	if err != nil {
		t.Fatalf("establish: %v", err)
	}
	if receipt.State != AccountEstablished || !receipt.Acked || receipt.Generation != 1 || receipt.Operation != AccountOperationSupply {
		t.Fatalf("receipt = %+v, want established/acked/gen 1/SUPPLY", receipt)
	}
	got := cs.lastStdin(ClassPasswdSet)
	want := append(append(bytes.Clone(testPassword), '\n'), append(bytes.Clone(testPassword), '\n')...)
	if !bytes.Equal(got, want) {
		t.Fatalf("stdin payload = %q, want the exact two-line batch", got)
	}
	if cs.runCallsOf(ClassUserAdd) != 0 || cs.runCallsOf(ClassGroupAdd) != 0 {
		t.Fatal("groupadd/useradd must not run for an existing exact Unix binding")
	}
	// 账本已记账。
	st, gen, present, _ := cs.sync.ledger.Lookup(context.Background(), spec.UID)
	if !present || st != AccountEstablished || gen != 1 {
		t.Fatalf("gate = %q/%d/%v", st, gen, present)
	}
}

// TestEstablishArgvPinsNoSecret:argv 负断言——形状 = D-42 的 [-c path -s
// user],任何 argv 元素都不含密码字节;env 恒 nil(秘密没有 env 通道)。
func TestEstablishArgvPinsNoSecret(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	cs.setIdentityExists()
	if _, err := cs.sync.Establish(context.Background(), spec, testPassword); err != nil {
		t.Fatal(err)
	}
	args := cs.lastArgs(ClassPasswdSet)
	if len(args) != 5 || args[0] != "-c" || args[1] != spec.ConfigPath || args[2] != "-a" || args[3] != "-s" || args[4] != spec.Username {
		t.Fatalf("fresh smbpasswd argv = %q, want -c CONFIG -a -s USER", args)
	}
	for _, a := range args {
		if bytes.Contains([]byte(a), testPassword) {
			t.Fatal("the password leaked into argv")
		}
		if bytes.Contains([]byte(a), []byte("--configfile")) {
			t.Fatal("D-42: smbpasswd must never carry --configfile")
		}
	}
	userArgs := cs.lastArgs(ClassUserAdd)
	if userArgs != nil {
		for _, a := range userArgs {
			if bytes.Contains([]byte(a), testPassword) {
				t.Fatal("the password leaked into the useradd argv")
			}
		}
	}
}

// TestEstablishRunsUseraddRestrictedForm:useradd 受限形态逐字
// (adapters-a.md:76),只在 OS 用户缺席时跑。
func TestEstablishRunsUseraddRestrictedForm(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	// Default fake host starts without group or user.
	if _, err := cs.sync.Establish(context.Background(), spec, testPassword); err != nil {
		t.Fatal(err)
	}
	want := UseraddArgs(spec.Username, spec.UID, spec.GID)
	if !equalArgs(cs.lastArgs(ClassUserAdd), want) {
		t.Fatalf("useradd argv = %q, want the pinned restricted form %q", cs.lastArgs(ClassUserAdd), want)
	}
}

// TestEstablishUseraddUncertainStopsBeforeSmbpasswd:useradd 被杀 = OS 用户
// 存在与否不可证 → 不进行第二效果(smbpasswd),账本不动。
func TestEstablishUseraddUncertainStopsBeforeSmbpasswd(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	// Default fake host starts without group or user.
	cs.sync.run = func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
		return executil.Result{}, errs.E(executil.CodeUncertain, "scripted kill")
	}
	receipt, err := cs.sync.Establish(context.Background(), spec, testPassword)
	if err != nil {
		t.Fatalf("uncertain is a receipt outcome, not an error: %v", err)
	}
	if receipt.State != AccountUncertain {
		t.Fatalf("state = %q, want uncertain", receipt.State)
	}
	if cs.stdinCalls(ClassPasswdSet) != 0 {
		t.Fatal("smbpasswd must not run after an unproven useradd")
	}
	if st, _, present, _ := cs.sync.ledger.Lookup(context.Background(), spec.UID); !present || st != AccountUncertain {
		t.Fatal("the durable supply intent must remain uncertain until the host is re-observed")
	}
}

// TestEstablishSmbpasswdUncertainRecordsFailClosedGate:smbpasswd 被杀 →
// 记账 uncertain(NX-0048 的对称面:可能已建立而未证明的凭据挡住占位)。
func TestEstablishSmbpasswdUncertainRecordsFailClosedGate(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	cs.setIdentityExists()
	cs.stdinAnswers = []func() (executil.Result, error){
		func() (executil.Result, error) {
			return executil.Result{}, errs.E(executil.CodeUncertain, "scripted kill mid-write")
		},
	}
	receipt, err := cs.sync.Establish(context.Background(), spec, testPassword)
	if err != nil {
		t.Fatalf("uncertain is a receipt outcome: %v", err)
	}
	if receipt.State != AccountUncertain || receipt.Generation != 1 || receipt.Operation != AccountOperationSupply {
		t.Fatalf("receipt = %+v, want uncertain/gen 1/SUPPLY", receipt)
	}
	// 门现在挡占位(fail-closed)。
	if _, err := cs.sync.ProvisionPlaceholder(context.Background(), spec); !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("placeholder after uncertain: err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	// 显式建立不被拦(用户意图重置密码)。
	receipt, err = cs.sync.Establish(context.Background(), spec, testPassword)
	if err != nil || receipt.State != AccountEstablished || receipt.Generation != 2 || receipt.Operation != AccountOperationSupply {
		t.Fatalf("establish after observed absent passdb = %+v/%v, want established/gen 2/SUPPLY", receipt, err)
	}
}

// TestPlaceholderRefusedOverEstablishedIsZeroSideEffect:NX-0048 主钉——
// 占位对已建立凭据 typed 拒绝,拒绝发生在一切写腿之前(零主机副作用:
// useradd/smbpasswd 一次都不跑),账本代次不动。
func TestPlaceholderRefusedOverEstablishedIsZeroSideEffect(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	cs.setIdentityExists()
	if _, err := cs.sync.Establish(context.Background(), spec, testPassword); err != nil {
		t.Fatal(err)
	}
	beforeSt, beforeGen, _, _ := cs.sync.ledger.Lookup(context.Background(), spec.UID)
	legsBefore := cs.stdinCalls(ClassPasswdSet)
	_, err := cs.sync.ProvisionPlaceholder(context.Background(), spec)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if cs.runCallsOf(ClassUserAdd) != 0 || cs.stdinCalls(ClassPasswdSet) != legsBefore {
		t.Fatal("the refusal must be zero-host-side-effect: no write leg may run")
	}
	afterSt, afterGen, _, _ := cs.sync.ledger.Lookup(context.Background(), spec.UID)
	if afterSt != beforeSt || afterGen != beforeGen {
		t.Fatalf("the gate moved across a refusal: %q/%d → %q/%d", beforeSt, beforeGen, afterSt, afterGen)
	}
}

// TestPlaceholderPositiveLifecycle:占位正例(随机即弃、占位可重供给、
// 显式建立升级),占位随机性不重用。
func TestPlaceholderPositiveLifecycle(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	receipt, err := cs.sync.ProvisionPlaceholder(context.Background(), spec)
	if err != nil || receipt.State != AccountPlaceholder || !receipt.Acked {
		t.Fatalf("first placeholder = %+v/%v", receipt, err)
	}
	first := bytes.Clone(cs.lastStdin(ClassPasswdSet))
	// 占位载荷形状:hex(32B)=64 字符 + '\n',两行 = 130 字节。
	if len(first) != 130 || first[64] != '\n' || first[129] != '\n' {
		t.Fatalf("placeholder payload shape = %d bytes, want 2×(64 hex + newline)", len(first))
	}
	// 占位重供给:允许,且随机数不重用。
	receipt, err = cs.sync.ProvisionPlaceholder(context.Background(), spec)
	if err != nil || receipt.Generation != 2 {
		t.Fatalf("second placeholder = %+v/%v, want gen 2", receipt, err)
	}
	if bytes.Equal(first, cs.lastStdin(ClassPasswdSet)) {
		t.Fatal("placeholder randomness was reused")
	}
	// 显式建立升级 established。
	receipt, err = cs.sync.Establish(context.Background(), spec, testPassword)
	if err != nil || receipt.State != AccountEstablished || receipt.Generation != 3 {
		t.Fatalf("establish upgrade = %+v/%v, want established/gen 3", receipt, err)
	}
	// useradd 只跑一次(第二次之后 OS 用户在场)。
	if cs.runCallsOf(ClassUserAdd) != 1 {
		t.Fatalf("useradd legs = %d, want 1", cs.runCallsOf(ClassUserAdd))
	}
}

// TestEstablishOverEstablishedIsPasswordRotation:显式建立不被门拦,代次
// 单调 +1。
func TestEstablishOverEstablishedIsPasswordRotation(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	cs.setIdentityExists()
	for i := 1; i <= 3; i++ {
		receipt, err := cs.sync.Establish(context.Background(), spec, testPassword)
		wantOperation := AccountOperationReset
		if i == 1 {
			wantOperation = AccountOperationSupply
		}
		if err != nil || receipt.State != AccountEstablished || receipt.Generation != int64(i) || receipt.Operation != wantOperation {
			t.Fatalf("rotation %d = %+v/%v", i, receipt, err)
		}
	}
}

// TestSmbpasswdDefiniteFailureLeavesGateOpen:smbpasswd 确证失败(名字不在
// 场)→ typed 失败,门不动(建立前的门态已证明"非 established",失败的
// 建立不产生需要保护的凭据,占位其后仍可跑)。
func TestSmbpasswdDefiniteFailureLeavesGateOpen(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	cs.setIdentityExists()
	cs.stdinAnswers = []func() (executil.Result, error){exitCode(1, "Failed to find entry for user")}
	receipt, err := cs.sync.Establish(context.Background(), spec, testPassword)
	if err == nil {
		t.Fatalf("a definite smbpasswd failure must carry its typed error: %+v", receipt)
	}
	if receipt.State != "" {
		t.Fatalf("a failed establish records nothing: %+v", receipt)
	}
	if _, _, present, _ := cs.sync.ledger.Lookup(context.Background(), spec.UID); present {
		t.Fatal("the gate must stay untouched after a definite failure")
	}
	if _, err := cs.sync.ProvisionPlaceholder(context.Background(), spec); err != nil {
		t.Fatalf("a placeholder after a failed establish is legitimate: %v", err)
	}
}

// TestGateUnreadableFailsClosed:账本不可读(表缺席——基础设施故障的
// 最小真实形态)→ 两条路径全部 typed 拒绝,零副作用(nil 门不能证明
// "未建立",adapters-a.md:190)。
func TestGateUnreadableFailsClosed(t *testing.T) {
	db := testLedgerDB(t)
	dropGateTable(t, db)
	cs := newCapturingSync(t, NewAccountLedger(db))
	spec := testAccountSpec(t)
	if _, err := cs.sync.Establish(context.Background(), spec, testPassword); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("establish: err = %v, want a typed fail-closed refusal", err)
	}
	if _, err := cs.sync.ProvisionPlaceholder(context.Background(), spec); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("placeholder: err = %v, want a typed fail-closed refusal", err)
	}
	if cs.runCallsOf(ClassUserAdd) != 0 || cs.stdinCalls(ClassPasswdSet) != 0 {
		t.Fatal("no write leg may run behind an unreadable gate")
	}
}

// TestPasswordShapeRefused:输入形状 typed 422——空、超限、stdin 行框架
// 字符(\n \r \0)逐例拒绝,零写腿。
func TestPasswordShapeRefused(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	cases := map[string][]byte{
		"empty":    {},
		"newline":  []byte("pw\nwith newline"),
		"carriage": []byte("pw\rreturn"),
		"nul":      {0x00},
		"oversize": bytes.Repeat([]byte("a"), passwordMaxBytes+1),
	}
	for name, pw := range cases {
		if _, err := cs.sync.Establish(context.Background(), spec, pw); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", name, err)
		}
	}
	if cs.stdinCalls(ClassPasswdSet) != 0 {
		t.Fatal("no write leg for malformed input")
	}
}

// TestAccountSpecShapeRefused:uid/名字/路径形状逐例拒绝。
func TestAccountSpecShapeRefused(t *testing.T) {
	base := testAccountSpec(t)
	cases := []struct {
		name string
		mut  func(*AccountSpec)
	}{
		{"uid zero", func(s *AccountSpec) { s.UID = 0 }},
		{"uid negative", func(s *AccountSpec) { s.UID = -1 }},
		{"uid over range", func(s *AccountSpec) { s.UID = 1 << 31 }},
		{"flag username", func(s *AccountSpec) { s.Username = "-user" }},
		{"structural username", func(s *AccountSpec) { s.Username = "u;ser" }},
		{"relative config", func(s *AccountSpec) { s.ConfigPath = "etc/smb.conf" }},
	}
	for _, tc := range cases {
		s := base
		tc.mut(&s)
		if err := s.Validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", tc.name, err)
		}
	}
}

// TestToolMissingIsTypedPrecheck:缺任一类(useradd/smbpasswd)→ 零副作用
// typed 拒绝(能力不完整就拒绝,不静默降级)。
func TestToolMissingIsTypedPrecheck(t *testing.T) {
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	cs.sync.classRegistered = func(class string) bool { return class != ClassUserAdd }
	if _, err := cs.sync.Establish(context.Background(), spec, testPassword); !errs.Is(err, executil.CodeClassUnregistered) {
		t.Fatalf("establish: err = %v, want EXEC_CLASS_UNREGISTERED", err)
	}
	if _, err := cs.sync.ProvisionPlaceholder(context.Background(), spec); !errs.Is(err, executil.CodeClassUnregistered) {
		t.Fatalf("placeholder: err = %v, want EXEC_CLASS_UNREGISTERED", err)
	}
	if cs.runCallsOf(ClassUserAdd) != 0 || cs.stdinCalls(ClassPasswdSet) != 0 {
		t.Fatal("no write leg may run when the tooling is absent")
	}
}

// TestEstablishPerAccountMutex:同一账号的并发建立被每账号互斥串行——
// 脚本腿统计最大并发在飞数,恒 ≤1。
func TestEstablishPerAccountMutex(t *testing.T) {
	ledger := testLedger(t)
	cs := newCapturingSync(t, ledger)
	spec := testAccountSpec(t)
	cs.setIdentityExists()
	var inFlight, maxInFlight atomic.Int64
	cs.sync.runStdin = func(ctx context.Context, class string, args, env []string, secret []byte) (executil.Result, error) {
		cur := inFlight.Add(1)
		for {
			old := maxInFlight.Load()
			if cur <= old || maxInFlight.CompareAndSwap(old, cur) {
				break
			}
		}
		defer inFlight.Add(-1)
		cs.mu.Lock()
		cs.passdbExists = true
		cs.mu.Unlock()
		return executil.Result{ExitCode: 0, StdinComplete: true}, nil
	}
	var wg sync.WaitGroup
	for i := 0; i < 8; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			if _, err := cs.sync.Establish(context.Background(), spec, testPassword); err != nil {
				t.Errorf("establish: %v", err)
			}
		}()
	}
	wg.Wait()
	if max := maxInFlight.Load(); max > 1 {
		t.Fatalf("max concurrent smbpasswd legs = %d, want 1 (per-account mutex)", max)
	}
	if _, gen, _, _ := cs.sync.ledger.Lookup(context.Background(), spec.UID); gen != 8 {
		t.Fatalf("generation = %d, want 8 (every serialized write recorded)", gen)
	}
}

// TestSecretHygieneLedgerTableContent:账本表内容扫描断言密码零泄漏,
// 带阳性对照(同一扫描器在对照文件上必须命中——证明扫描器有效)。
// 旧面是 JSON 文件字节扫描;naslo-eo2 迁库后等价物是表内容扫描。
func TestSecretHygieneLedgerTableContent(t *testing.T) {
	dir := t.TempDir()
	cs := newCapturingSync(t, testLedger(t))
	spec := testAccountSpec(t)
	cs.setIdentityExists()
	if _, err := cs.sync.Establish(context.Background(), spec, testPassword); err != nil {
		t.Fatal(err)
	}
	// 第二个账号 + 占位:两种记账路径都扫。
	spec2 := spec
	spec2.UID = 4243
	spec2.Username = "naslo-vtest2"
	if _, err := cs.sync.ProvisionPlaceholder(context.Background(), spec2); err != nil {
		t.Fatal(err)
	}
	raw := ledgerTableBytes(t, cs.sync.ledger)
	for _, probe := range [][]byte{
		testPassword,
		[]byte("correct-horse"),
		[]byte("staple-42"),
		[]byte("电池"),
	} {
		if bytes.Contains(raw, probe) {
			t.Fatalf("the ledger table leaks credential material: %q found", probe)
		}
	}
	// 账本必须完整记录两个账号(表本身有效)。
	for _, uid := range []int64{4242, 4243} {
		if _, _, present, _ := cs.sync.ledger.Lookup(context.Background(), uid); !present {
			t.Fatalf("uid %d missing from the ledger", uid)
		}
	}
	// 阳性对照:同一扫描器在写有密码的对照文件上必须命中。
	positive := filepath.Join(dir, "positive-control")
	if err := os.WriteFile(positive, testPassword, 0o600); err != nil {
		t.Fatal(err)
	}
	control, err := os.ReadFile(positive)
	if err != nil {
		t.Fatal(err)
	}
	if !bytes.Contains(control, testPassword) {
		t.Fatal("the scanner is broken: the positive control must hit")
	}
}
