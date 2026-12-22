package smb

// 账号供给(naslo-f7k.3;docs/audit/nexora/reports/adapters-a.md:76/128/
// 133-134 sync.go 提取;docs/lessons/config-mutation.md §7;docs/lessons/
// identity-security.md §3)。
//
// 两条路径 + 门(NX-0048):
//
//	Establish          显式建立:调用方递入明文密码(内存瞬间)→ OS 用户
//	                   腿(useradd 受限形态,若缺)→ smbpasswd -c <config>
//	                   -s <user> stdin 灌 pw\npw\n → 记账 established。
//	ProvisionPlaceholder 占位供给:32 字节 crypto/rand 占位密码(hex 编码
//	                   满足 stdin 行框架)只进 stdin 即弃;已建立/不确定的
//	                   凭据 typed 拒绝(占位永不覆盖真实凭据)。
//
// 门 = 每账号互斥(per-account mutex)+ 代次账本(AccountLedger);查门→
// 写→记账全在锁内,ACK 也在窗内(adapters-a.md:134:ACK 在互斥窗内)。
//
// 秘密卫生(identity-security.md §3 的落地面):
//   - 密码只进 stdin:绝不进 argv、env、错误消息、日志、账本(argv 负
//     断言 + stdin 逐字节断言 + 账本表内容扫描带阳性对照,sync_test.go);
//   - 组合缓冲(密码+\n ×2)经 RunWithStdin 的一次性契约在写后清零;调用
//     方递入的明文缓冲由调用方清零(本包不触碰调用方内存);
//   - 占位密码生成即用即弃,从不落盘。
//
// 证据上限:exit 0 + StdinComplete 是"ACK + 完整交付"=本票内最强证据,
// 仍不是"凭据已生效"的证明——passdb 写盘与协议效力证明由调用方组合
// ObserveLoaded / f7k.5 的协议腿(写后必观察,config-mutation §1)。

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"os/user"
	"strconv"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// AccountSpec 是一个 SMB 账号的供给面(装配/消费方注入)。
type AccountSpec struct {
	// UID 是 NAS 数字身份(账本键)。分配纪律(单调高水位/墓碑/kind-blind/
	// 预留段)属身份域,本包不重复实现——只钉"正整数"的形状。
	UID int64
	// GID 是持久绑定的专属主组 ID。协议账户使用同名私有组作为 primary
	// group，删除主体时保留该组与数字身份墓碑。
	GID int64
	// Username 是 OS+Samba 共用的账号名(useradd 与 smbpasswd 同名投影;
	// 形状 = commands.go 的 accountNamePattern,两工具接受面的交集)。
	Username string
	// ConfigPath 是实例的 smb.conf 绝对路径(smbpasswd -c 的定位:passdb
	// 的 private dir 由配置划界)。
	ConfigPath string
}

func (s AccountSpec) Validate() error {
	switch {
	case s.UID <= 0:
		return errs.E(errs.CodeSchemaInvalid, "smb account: uid must be a positive integer", "uid", strconv.FormatInt(s.UID, 10))
	case s.UID > 1<<31-1:
		return errs.E(errs.CodeSchemaInvalid, "smb account: uid exceeds the OS uid range", "uid", strconv.FormatInt(s.UID, 10))
	}
	if s.GID <= 0 || s.GID > 1<<31-1 {
		return errs.E(errs.CodeSchemaInvalid, "smb account: gid must be a positive 32-bit integer", "gid", strconv.FormatInt(s.GID, 10))
	}
	if err := validateAccountName(s.Username); err != nil {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("smb account: %v", err), "name", s.Username)
	}
	if err := configPathArg(s.ConfigPath); err != nil {
		return errs.E(errs.CodeSchemaInvalid, fmt.Sprintf("smb account: config path: %v", err), "path", s.ConfigPath)
	}
	return nil
}

// AccountReceipt 是一条供给路径的三值回执:State=uncertain/Establish 的
// uncertain 臂 ⇔ Known=false(结局不可证);typed 拒绝(门、形状、工具
// 缺席)以 Err 呈现且零主机副作用。
type AccountReceipt struct {
	// State 是记账结局:established / placeholder / uncertain;拒绝时为零值。
	State AccountState `json:"state"`
	// Operation identifies the observed durable operation kind (SUPPLY/RESET/…).
	Operation AccountOperation `json:"operation,omitempty"`
	// Acked: stdin 命令观察到 exit 0 且 stdin 完整交付(ACK≠证明,见文件头)。
	Acked bool `json:"acked"`
	// Generation 是记账后的代次(0 = 未记账)。
	Generation int64          `json:"generation"`
	Outcome    AccountOutcome `json:"outcome,omitempty"`
	Completed  []string       `json:"completed,omitempty"`
	Err        error          `json:"-"`
	Detail     string         `json:"detail,omitempty"`
}

// Sync 是账号供给动词的载体(注入缝姿势与 Control 一致)。
type Sync struct {
	// run 是 useradd 腿的注入缝(生产 = executil.Run)。
	run func(ctx context.Context, class string, args, env []string) (executil.Result, error)
	// runStdin 是 smbpasswd 腿的注入缝(生产 = executil.RunWithStdin)。
	runStdin func(ctx context.Context, class string, args, env []string, secret []byte) (executil.Result, error)
	// classRegistered 是工具缺席预检注入缝。
	classRegistered func(class string) bool
	// osUser 返回 OS 用户的证据态:存在/缺席/不可证。不可证时拒绝
	// useradd(诚实降级:缺席不可证就不许"补建",principle 5)。
	osUser         func(uid int64) (exists bool, known bool)
	osGroupBinding func(name string, gid int64) (exists bool, known bool, conflict string)
	osUserBinding  func(spec AccountSpec) (exists bool, known bool, conflict string)
	passdbEntry    func(ctx context.Context, spec AccountSpec) (exists bool, known bool, err error)
	privileged     SMBPrivilegedCaller
	ledger         *AccountLedger
	locks          accountLocks
	now            func() time.Time
}

// SMBPrivilegedCaller is the only production route for host writes. The
// narrow helper registry owns the fixed command shapes and SO_PEERCRED gate.
type SMBPrivilegedCaller interface {
	Call(ctx context.Context, action string, payload any) (json.RawMessage, error)
}

// NewSync builds the production sync face over an assembly-injected ledger.
func NewSync(ledger *AccountLedger) *Sync {
	s := &Sync{
		run: func(ctx context.Context, class string, args, env []string) (executil.Result, error) {
			return executil.Run(ctx, class, args, env)
		},
		runStdin: func(ctx context.Context, class string, args, env []string, secret []byte) (executil.Result, error) {
			return executil.RunWithStdin(ctx, class, args, env, secret)
		},
		classRegistered: func(class string) bool { _, ok := executil.Lookup(class); return ok },
		osUser:          lookupOSUser,
		ledger:          ledger,
		now:             time.Now,
	}
	s.osGroupBinding = lookupOSGroupBinding
	s.osUserBinding = lookupOSUserBinding
	s.passdbEntry = s.lookupPassdbEntryExec
	return s
}

func NewSyncWithHelper(ledger *AccountLedger, caller SMBPrivilegedCaller) *Sync {
	if caller == nil {
		panic("smb: privileged account actions require nas-helper")
	}
	s := NewSync(ledger)
	s.privileged = caller
	return s
}

// lookupOSUser 是默认的 OS 用户证据面:os/user 查权威数据(/etc/passwd 及
// NSS 后面的事实——D-41:身份判定查权威数据,永不用命名约定)。
// UnknownUserIdError = 缺席的确证;其它错误 = 不可证。
func lookupOSUser(uid int64) (exists bool, known bool) {
	_, err := user.LookupId(strconv.FormatInt(uid, 10))
	var unknown user.UnknownUserIdError
	switch {
	case err == nil:
		return true, true
	case errors.As(err, &unknown):
		return false, true
	default:
		return false, false
	}
}

func lookupOSGroupBinding(name string, gid int64) (exists bool, known bool, conflict string) {
	byName, nameErr := user.LookupGroup(name)
	if nameErr != nil {
		if _, ok := nameErr.(user.UnknownGroupError); !ok {
			return false, false, ""
		}
	}
	byID, idErr := user.LookupGroupId(strconv.FormatInt(gid, 10))
	if idErr != nil {
		if _, ok := idErr.(user.UnknownGroupIdError); !ok {
			return false, false, ""
		}
	}
	if nameErr == nil {
		got, err := strconv.ParseInt(byName.Gid, 10, 32)
		if err != nil {
			return false, false, ""
		}
		if got != gid {
			return true, true, "the Unix group name is bound to a different GID"
		}
	}
	if idErr == nil && byID.Name != name {
		return true, true, "the Unix GID is bound to a different group name"
	}
	return nameErr == nil && idErr == nil, true, ""
}

func lookupOSUserBinding(spec AccountSpec) (exists bool, known bool, conflict string) {
	byName, nameErr := user.Lookup(spec.Username)
	if nameErr != nil {
		if _, ok := nameErr.(user.UnknownUserError); !ok {
			return false, false, ""
		}
	}
	byID, idErr := user.LookupId(strconv.FormatInt(spec.UID, 10))
	if idErr != nil {
		if _, ok := idErr.(user.UnknownUserIdError); !ok {
			return false, false, ""
		}
	}
	if nameErr == nil {
		gotUID, uidErr := strconv.ParseInt(byName.Uid, 10, 32)
		gotGID, gidErr := strconv.ParseInt(byName.Gid, 10, 32)
		if uidErr != nil || gidErr != nil {
			return false, false, ""
		}
		if gotUID != spec.UID || gotGID != spec.GID {
			return true, true, "the Unix account name is bound to a different UID/GID"
		}
	}
	if idErr == nil && byID.Username != spec.Username {
		return true, true, "the Unix UID is bound to a different account name"
	}
	return nameErr == nil && idErr == nil, true, ""
}

func (s *Sync) lookupPassdbEntryExec(ctx context.Context, spec AccountSpec) (bool, bool, error) {
	if !s.classRegistered(ClassPasswdList) {
		return false, false, classAbsent(ClassPasswdList)
	}
	res, err := s.run(ctx, ClassPasswdList, PdbeditListArgs(spec.ConfigPath), nil)
	defer func() {
		for i := range res.Stdout {
			res.Stdout[i] = 0
		}
		for i := range res.Stderr {
			res.Stderr[i] = 0
		}
	}()
	if err != nil {
		return false, false, err
	}
	if res.ExitCode != 0 {
		return false, false, legDefiniteFailure(ClassPasswdList, res, nil)
	}
	if res.Truncated {
		return false, false, errs.E(errs.CodeInternal, "smb account: pdbedit output was truncated; passdb absence is unprovable")
	}
	names, err := parsePdbeditNames(string(res.Stdout))
	if err != nil {
		return false, false, errs.E(errs.CodeInternal, fmt.Sprintf("smb account: pdbedit output is malformed: %v", err))
	}
	for _, name := range names {
		if name == spec.Username {
			return true, true, nil
		}
	}
	return false, true, nil
}

func parsePdbeditNames(output string) ([]string, error) {
	var names []string
	for _, line := range strings.Split(strings.TrimSpace(output), "\n") {
		if line == "" {
			continue
		}
		name, _, ok := strings.Cut(line, ":")
		if !ok {
			return nil, fmt.Errorf("record has no colon separator")
		}
		if err := validateAccountName(name); err != nil {
			return nil, fmt.Errorf("invalid account name")
		}
		names = append(names, name)
	}
	return names, nil
}

// accountLocks 是每账号互斥(per-account keying):两条写路径共享同一把
// per-uid 锁;查门→写→记账在锁内。锁按需创建、永不删除(账号数有界)。
type accountLocks struct {
	mu    sync.Mutex
	locks map[int64]*sync.Mutex
}

func (l *accountLocks) lock(uid int64) func() {
	l.mu.Lock()
	if l.locks == nil {
		l.locks = map[int64]*sync.Mutex{}
	}
	m, ok := l.locks[uid]
	if !ok {
		m = &sync.Mutex{}
		l.locks[uid] = m
	}
	l.mu.Unlock()
	m.Lock()
	return m.Unlock
}

// Establish 显式建立一个账号的凭据。password 是调用方内存里的明文(瞬间
// 递入):本包复制进 stdin 组合缓冲(写后即清零),不触碰调用方原缓冲
// (调用方自行清零)。门不拦显式建立:established→established 是用户的
// 密码重置意图,placeholder→established 是升级,uncertain→established 是
// 以已知凭据覆盖不确定态——三者都是意图,不是事故。
func (s *Sync) Establish(ctx context.Context, spec AccountSpec, password []byte) (AccountReceipt, error) {
	if err := spec.Validate(); err != nil {
		return AccountReceipt{}, err
	}
	if err := validatePassword(password); err != nil {
		return AccountReceipt{}, err
	}
	unlock := s.locks.lock(spec.UID)
	defer unlock()
	return s.provision(ctx, spec, password, AccountEstablished)
}

// ProvisionPlaceholder 占位供给一个账号:32 字节 crypto/rand 占位密码
// (hex 编码 = 64 字符,无换行——stdin 行框架安全)只进 stdin 即弃。
// 门(NX-0048):established/uncertain 前 typed 拒绝,零主机副作用(拒绝
// 发生在 useradd/smbpasswd 一切写腿之前);placeholder→placeholder 允许
// (旧占位本就是无人知道的随机数,重供给不毁任何真实凭据)。
func (s *Sync) ProvisionPlaceholder(ctx context.Context, spec AccountSpec) (AccountReceipt, error) {
	if err := spec.Validate(); err != nil {
		return AccountReceipt{}, err
	}
	if err := s.precheckAccountActions(ctx); err != nil {
		return AccountReceipt{}, err
	}
	unlock := s.locks.lock(spec.UID)
	defer unlock()
	// 查门(fail-closed)。
	st, gen, present, err := s.ledger.Lookup(ctx, spec.UID)
	if err != nil {
		return AccountReceipt{}, gateUnreadable(spec, err)
	}
	if AccountBlocksPlaceholder(st, present) {
		// NX-0048:占位不得覆盖已建立(或可能已建立而未证明)的凭据。
		// 零主机副作用:门在一切写腿之前。
		return AccountReceipt{}, errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("smb account: placeholder provisioning refused for uid %d (%s): the gate holds %s at generation %d — a placeholder never overwrites an established credential",
				spec.UID, spec.Username, st, gen),
			"uid", strconv.FormatInt(spec.UID, 10), "gateState", string(st))
	}
	// 32 字节随机占位:生成即用即弃,从不落盘。raw 清零,hex 形态随
	// RunWithStdin 的一次性契约清零。
	raw := make([]byte, 32)
	if _, err := rand.Read(raw); err != nil {
		return AccountReceipt{}, errs.E(errs.CodeInternal, fmt.Sprintf("smb account: placeholder randomness failed: %v", err))
	}
	placeholder := make([]byte, hex.EncodedLen(len(raw)))
	hex.Encode(placeholder, raw)
	for i := range raw {
		raw[i] = 0
	}
	defer func() {
		for i := range placeholder {
			placeholder[i] = 0
		}
	}()
	return s.provision(ctx, spec, placeholder, AccountPlaceholder)
}

// gateUnreadable folds a gate read failure into the typed fail-closed
// refusal (adapters-a.md:124:门不可读时 fail-closed——nil 门不能证明
// "未建立")。
func gateUnreadable(spec AccountSpec, err error) error {
	return errs.E(errs.CodeInternal,
		fmt.Sprintf("smb account: the gate ledger for uid %d is unreadable — refusing every credential write (fail closed): %v", spec.UID, err),
		"uid", strconv.FormatInt(spec.UID, 10))
}

// validatePassword pins the input shape: non-empty, within the class's
// password budget, and free of every stdin line-framing character.
// smbpasswd -s 按行读两遍——密码含 \n/\r 会破框架(提前截断/伪造第二行),
// 含 NUL 会截断 C 字符串;这些是 typed 422,不是清洗(渲染器同纪律)。
// 空密码必败(null passwords = no 是渲染常量)且语义上是事故,拒绝。
func validatePassword(password []byte) error {
	switch {
	case len(password) == 0:
		return errs.E(errs.CodeSchemaInvalid, "smb account: the password must not be empty")
	case len(password) > passwordMaxBytes:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("smb account: the password exceeds the %d-byte input budget", passwordMaxBytes))
	}
	for _, b := range password {
		if b == '\n' || b == '\r' || b == 0 {
			return errs.E(errs.CodeSchemaInvalid,
				"smb account: the password carries a stdin line-framing character (CR/LF/NUL)")
		}
	}
	return nil
}
