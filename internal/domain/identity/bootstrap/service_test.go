package bootstrap

// First-install bootstrap acceptance tests (naslo-2j9 → naslo-avp 迁库):
// the four acceptance items of the issue — concurrent claim with exactly one
// winner, replay rejection, restored-world adoption without password reset,
// and classify-before-burn (failures never consume the token) — plus the
// TTL, compensation and lifecycle edges. 装置面是控制库(naslo-avp):每测试
// 一个 bootstrap 控制库 + master key;主体行与凭据行按生产形状落库
// (EnsureAdmin 镜像 = dbProvisioner替身,恢复世界 = 直造行+密封材料)。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"os"
	"path/filepath"
	"sync"
	"testing"
	"time"

	"naslo/internal/domain/identity"
	"naslo/internal/domain/identity/auth"
	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

const (
	goodPassword  = "correct horse battery staple"
	shortPassword = "tiny1234" // valid UTF-8, below the 12-character policy floor
)

// fakeIssuer is a SessionIssuer double recording every issuance; when
// fail is set every call fails (the establishment-half failure leg).
type fakeIssuer struct {
	mu     sync.Mutex
	issued []string
	epochs []int64
	fail   bool
}

func (f *fakeIssuer) IssueSession(_ context.Context, principalUID string, credentialEpoch int64, now time.Time) (string, error) {
	f.mu.Lock()
	defer f.mu.Unlock()
	if f.fail {
		return "", errors.New("fake issuer: session store offline")
	}
	f.issued = append(f.issued, principalUID)
	f.epochs = append(f.epochs, credentialEpoch)
	return "session-" + principalUID, nil
}

func (f *fakeIssuer) counts() (int, []int64) {
	f.mu.Lock()
	defer f.mu.Unlock()
	return len(f.issued), append([]int64(nil), f.epochs...)
}

// dbProvisioner 是生产 adminProvisioner 的测试同款:把认领后的 admin 镜像
// 进 principals 行(幂等;行已在即承认)。provisioner 必须非 nil(构造期
// typed 拒绝,见 NewService),测试全部走本替身。
type dbProvisioner struct {
	db *sqlite.DB
}

func (p *dbProvisioner) EnsureAdmin(ctx context.Context, uid, name string) error {
	if _, err := identity.CreatePrincipalWithUID(ctx, p.db, uid, identity.PrincipalSpec{
		Source: identity.SourceLocal,
		Type:   identity.TypeUser,
		Name:   name,
	}); err != nil && !errs.Is(err, errs.CodeAlreadyExists) {
		return err
	}
	return nil
}

// world 是 bootstrap 测试装置:文件窗 store + 控制库 + master key。
type world struct {
	t   *testing.T
	ctx context.Context
	dir string
	db  *sqlite.DB
	mk  *identity.MasterKey
	s   *auth.Store
}

func newWorld(t *testing.T) *world {
	t.Helper()
	dir := t.TempDir()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(t.TempDir(), identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("LoadOrCreateMasterKey: %v", err)
	}
	s, err := auth.Bootstrap(dir, db, mk)
	if err != nil {
		t.Fatalf("auth.Bootstrap: %v", err)
	}
	return &world{t: t, ctx: context.Background(), dir: dir, db: db, mk: mk, s: s}
}

// newService 装配服务;provisioner 必须非 nil(构造期 typed 拒绝,见
// NewService)。
func (w *world) newService(prov AdminProvisioner) (*Service, *fakeIssuer) {
	w.t.Helper()
	issuer := &fakeIssuer{}
	svc, err := NewService(w.s, issuer, prov)
	if err != nil {
		w.t.Fatalf("NewService: %v", err)
	}
	return svc, issuer
}

// dbCreatePrincipal 建一个可用主体行。
func (w *world) dbCreatePrincipal(uid, name string) {
	w.t.Helper()
	if _, err := identity.CreatePrincipalWithUID(w.ctx, w.db, uid, identity.PrincipalSpec{
		Source: identity.SourceLocal,
		Type:   identity.TypeUser,
		Name:   name,
	}); err != nil {
		w.t.Fatalf("create principal %s: %v", uid, err)
	}
}

// dbSetPrincipalState 翻转主体行生命周期(INCOMPLETE 世界的施加动作)。
func (w *world) dbSetPrincipalState(uid, state string) {
	w.t.Helper()
	if err := identity.SetPrincipalState(w.ctx, w.db, uid, state); err != nil {
		w.t.Fatalf("set principal %s state %s: %v", uid, state, err)
	}
}

// dbSeedCredential 直造「已建立」世界的凭据半边:identity_credentials 行
// (epoch)+ 密封 PHC blob(材料与行,恢复世界的完整形状)。
func (w *world) dbSeedCredential(uid string, epoch int64, password string) {
	w.t.Helper()
	hash, err := auth.HashPassword(password)
	if err != nil {
		w.t.Fatalf("HashPassword: %v", err)
	}
	if _, err := identity.SealSecret(w.ctx, w.db, w.mk, "auth/password/"+uid, "auth.password", []byte(hash)); err != nil {
		w.t.Fatalf("SealSecret: %v", err)
	}
	err = w.db.Mutate(w.ctx, func(tx *sql.Tx) error {
		_, err := tx.ExecContext(w.ctx,
			`INSERT INTO identity_credentials (principal_uid, credential_epoch, password_ref, totp_ref, totp_pending_ref, updated_at)
			 VALUES (?, ?, ?, NULL, NULL, ?)
			 ON CONFLICT(principal_uid) DO UPDATE SET credential_epoch = excluded.credential_epoch`,
			uid, epoch, "auth/password/"+uid, jsonx.FormatTime(time.Now()))
		return err
	})
	if err != nil {
		w.t.Fatalf("seed credential row of %s: %v", uid, err)
	}
}

func TestFirstInstallEstablish(t *testing.T) {
	w := newWorld(t)
	svc, issuer := w.newService(&dbProvisioner{db: w.db})
	token := w.s.AdminToken()

	out, err := svc.Complete(w.ctx, token, goodPassword)
	if err != nil {
		t.Fatalf("Complete: %v", err)
	}
	if out.State != TargetAbsent {
		t.Fatalf("State = %q, want ABSENT", out.State)
	}
	if out.SessionToken == "" {
		t.Fatal("no session token issued")
	}
	if n, epochs := issuer.counts(); n != 1 || epochs[0] != 1 {
		t.Fatalf("issuer saw %d sessions epochs %v, want 1 session epoch 1", n, epochs)
	}
	// The token is consumed: the boot path no longer advertises it and a
	// fresh RequireFreshBootstrap refuses.
	if err := w.s.RequireFreshBootstrap(); err == nil {
		t.Fatal("claimed token reported fresh to boot")
	}
	// The password is set (epoch 1) and verifies; the provisioned row is
	// the usable identity.
	uid := out.UID
	epoch, err := w.s.CredentialEpoch(w.ctx, uid)
	if err != nil || epoch != 1 {
		t.Fatalf("credential epoch = %d, %v; want 1", epoch, err)
	}
	principal, ok, err := w.s.LookupUID(w.ctx, uid)
	if err != nil || !ok || principal.Name != "admin" {
		t.Fatalf("LookupUID(%s) = %+v, %v; want usable admin", uid, principal, ok)
	}
	// 登录链端到端:认领设的密码从 DB 面验证通过。
	if got, gotEpoch, ok := w.s.AuthenticatePassword(w.ctx, "admin", goodPassword); !ok || got.UID != uid || gotEpoch != 1 {
		t.Fatalf("post-claim login = %+v epoch=%d ok=%v", got, gotEpoch, ok)
	}
}

// TestConcurrentEstablishExactlyOneWinner is acceptance item 1: N goroutines
// present the same live token simultaneously; the claim's store-lock CAS
// (no read-then-write window) must crown exactly one.
func TestConcurrentEstablishExactlyOneWinner(t *testing.T) {
	w := newWorld(t)
	svc, issuer := w.newService(&dbProvisioner{db: w.db})
	token := w.s.AdminToken()

	const n = 16
	var wg sync.WaitGroup
	outcomes := make(chan Outcome, n)
	errsCh := make(chan error, n)
	start := make(chan struct{})
	for i := 0; i < n; i++ {
		wg.Add(1)
		go func() {
			defer wg.Done()
			<-start
			out, err := svc.Complete(w.ctx, token, goodPassword)
			if err == nil {
				outcomes <- out
			} else {
				errsCh <- err
			}
		}()
	}
	close(start)
	wg.Wait()
	close(outcomes)
	close(errsCh)

	var wins []Outcome
	for out := range outcomes {
		wins = append(wins, out)
	}
	if len(wins) != 1 {
		t.Fatalf("winners = %d, want exactly 1", len(wins))
	}
	var rejectCount int
	for err := range errsCh {
		if !errs.Is(err, errs.CodeUnauthorized) {
			t.Fatalf("loser error = %v, want UNAUTHORIZED", err)
		}
		rejectCount++
	}
	if rejectCount != n-1 {
		t.Fatalf("losers = %d, want %d", rejectCount, n-1)
	}
	if count, epochs := issuer.counts(); count != 1 || epochs[0] != 1 {
		t.Fatalf("issuer issued %d sessions, want exactly 1", count)
	}
	epoch, err := w.s.CredentialEpoch(w.ctx, wins[0].UID)
	if err != nil || epoch != 1 {
		t.Fatalf("credential epoch = %d, %v; want exactly 1 (password set once)", epoch, err)
	}
}

// TestReplayRejected is acceptance item 2: a second Complete with the same
// token — even with a fresh password — is refused and changes nothing.
func TestReplayRejected(t *testing.T) {
	w := newWorld(t)
	svc, issuer := w.newService(&dbProvisioner{db: w.db})
	token := w.s.AdminToken()
	uid, login, ok := w.s.BootstrapIdentity()
	if !ok || login == "" {
		t.Fatal("no live bootstrap identity")
	}

	out, err := svc.Complete(w.ctx, token, goodPassword)
	if err != nil {
		t.Fatalf("first Complete: %v", err)
	}
	if out.UID != uid {
		t.Fatalf("uid = %q, want %q", out.UID, uid)
	}

	// Replay with the same token: refused with the single public answer.
	if _, err := svc.Complete(w.ctx, token, goodPassword); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("replay Complete = %v, want UNAUTHORIZED", err)
	}
	if _, err := svc.Complete(w.ctx, token, "a different good password!!"); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("replay-with-new-password Complete = %v, want UNAUTHORIZED", err)
	}
	// Nothing moved: still one session, credential epoch stays 1.
	if count, _ := issuer.counts(); count != 1 {
		t.Fatalf("issuer issued %d sessions after replays, want 1", count)
	}
	epoch, err := w.s.CredentialEpoch(w.ctx, uid)
	if err != nil || epoch != 1 {
		t.Fatalf("credential epoch after replays = %d, %v; want 1", epoch, err)
	}
}

// TestAdoptExistingAdminNoPasswordReset is acceptance item 3 (恢复世界):
// a restored control DB whose admin already holds a password credential is
// ADOPTED — session for the existing uid, password intact, token burned
// exactly once.
func TestAdoptExistingAdminNoPasswordReset(t *testing.T) {
	oldPassword := "old-admin-password-42"
	const restoredUID = "usr-restored-admin-uid"
	w := newWorld(t)
	// 恢复世界:主体行(ACTIVE)+ 凭据半边(epoch 3 的密封材料)。
	w.dbCreatePrincipal(restoredUID, "admin")
	w.dbSeedCredential(restoredUID, 3, oldPassword)
	token := ids.NewHex(32)
	// 文件窗原样换上恢复世界的记录(token + mint stamp;凭据材料已是 DB
	// 事实,文件不再携带)。
	writeWindowFile(t, w.dir, windowDoc{
		uid:           restoredUID,
		name:          "admin",
		token:         token,
		tokenIssuedAt: jsonx.FormatTime(time.Now().UTC()),
	})
	s, err := auth.Bootstrap(w.dir, w.db, w.mk)
	if err != nil {
		t.Fatalf("auth.Bootstrap: %v", err)
	}
	w.s = s
	svc, issuer := w.newService(&dbProvisioner{db: w.db})

	out, err := svc.Complete(w.ctx, token, "")
	if err != nil {
		t.Fatalf("Complete adopt: %v", err)
	}
	if out.State != TargetEstablished {
		t.Fatalf("State = %q, want ESTABLISHED", out.State)
	}
	if out.UID != restoredUID {
		t.Fatalf("session bound to uid %q, want the existing %q", out.UID, restoredUID)
	}
	if count, epochs := issuer.counts(); count != 1 || epochs[0] != 3 {
		t.Fatalf("issuer issued %d sessions epochs %v, want 1 at epoch 3", count, epochs)
	}
	// 不得重置密码: the existing credential survives verbatim (epoch 3,
	// the old password verifies over the DB chain).
	epoch, err := w.s.CredentialEpoch(w.ctx, restoredUID)
	if err != nil || epoch != 3 {
		t.Fatalf("credential epoch = %d, %v; want 3 (untouched)", epoch, err)
	}
	if _, _, ok := w.s.AuthenticatePassword(w.ctx, "admin", oldPassword); !ok {
		t.Fatal("old password no longer verifies over the restored DB chain")
	}
	// The token is consumed by the adoption: a replay finds a dead token
	// and issues nothing.
	if _, err := svc.Complete(w.ctx, token, ""); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("adopt replay = %v, want UNAUTHORIZED", err)
	}
	if count, _ := issuer.counts(); count != 1 {
		t.Fatalf("issuer issued %d sessions after replay, want 1", count)
	}
}

// TestAdoptRejectsNewPassword: the wizard must not smuggle a password into
// the adoption path — refused SCHEMA_INVALID and, critically, the token
// stays live (failures never burn).
func TestAdoptRejectsNewPassword(t *testing.T) {
	const restoredUID = "usr-restored-2"
	w := newWorld(t)
	w.dbCreatePrincipal(restoredUID, "admin")
	w.dbSeedCredential(restoredUID, 2, "existing-secret-12345")
	token := ids.NewHex(32)
	writeWindowFile(t, w.dir, windowDoc{
		uid:           restoredUID,
		name:          "admin",
		token:         token,
		tokenIssuedAt: jsonx.FormatTime(time.Now().UTC()),
	})
	s, err := auth.Bootstrap(w.dir, w.db, w.mk)
	if err != nil {
		t.Fatalf("auth.Bootstrap: %v", err)
	}
	w.s = s
	svc, issuer := w.newService(&dbProvisioner{db: w.db})

	if _, err := svc.Complete(w.ctx, token, "attacker-chosen-123"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("Complete = %v, want SCHEMA_INVALID", err)
	}
	if count, _ := issuer.counts(); count != 0 {
		t.Fatalf("issuer issued %d sessions, want 0", count)
	}
	// Token NOT burned: a corrected presentation (empty password) still
	// completes the adoption.
	if err := w.s.RequireFreshBootstrap(); err != nil {
		t.Fatalf("token was burned by a refused adoption: %v", err)
	}
	if _, err := svc.Complete(w.ctx, token, ""); err != nil {
		t.Fatalf("corrected adoption failed: %v", err)
	}
}

// TestClassifyBeforeBurn is the core of D-24a: every failure BEFORE the
// atomic claim — policy rejection, empty password, bogus token, expired
// window — leaves the live token intact.
func TestClassifyBeforeBurn(t *testing.T) {
	t.Run("short password policy refusal keeps token live", func(t *testing.T) {
		w := newWorld(t)
		svc, issuer := w.newService(&dbProvisioner{db: w.db})
		token := w.s.AdminToken()
		if _, err := svc.Complete(w.ctx, token, shortPassword); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("Complete = %v, want SCHEMA_INVALID", err)
		}
		if err := w.s.RequireFreshBootstrap(); err != nil {
			t.Fatalf("token burned by a policy refusal: %v", err)
		}
		if count, _ := issuer.counts(); count != 0 {
			t.Fatalf("issuer issued %d sessions, want 0", count)
		}
	})
	// naslo-ju8xx:首装口令含控制字符必须在授权动作之前按同一 schema 拒绝
	// (login/auth.go loginFieldWithin 的字节判据)——API 面 handleBootstrap
	// 只校验 token 形状,域策略放行即铸出永远无法通过 /login 的口令
	// (422 恒锁,只能宿主级恢复)。拒绝不得烧 token(D-24a 同测)。
	t.Run("control-character password refusal keeps token live", func(t *testing.T) {
		w := newWorld(t)
		svc, issuer := w.newService(&dbProvisioner{db: w.db})
		token := w.s.AdminToken()
		if _, err := svc.Complete(w.ctx, token, "first\ninstall-1"); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("Complete = %v, want SCHEMA_INVALID", err)
		}
		if err := w.s.RequireFreshBootstrap(); err != nil {
			t.Fatalf("token burned by a control-character password refusal: %v", err)
		}
		if count, _ := issuer.counts(); count != 0 {
			t.Fatalf("issuer issued %d sessions, want 0", count)
		}
	})
	t.Run("empty password keeps token live", func(t *testing.T) {
		w := newWorld(t)
		svc, _ := w.newService(&dbProvisioner{db: w.db})
		token := w.s.AdminToken()
		if _, err := svc.Complete(w.ctx, token, ""); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Fatalf("Complete = %v, want SCHEMA_INVALID", err)
		}
		if err := w.s.RequireFreshBootstrap(); err != nil {
			t.Fatalf("token burned by an empty-password refusal: %v", err)
		}
	})
	t.Run("bogus token is refused and the live token survives", func(t *testing.T) {
		w := newWorld(t)
		svc, issuer := w.newService(&dbProvisioner{db: w.db})
		live := w.s.AdminToken()
		bogus := ids.NewHex(32)
		if _, err := svc.Complete(w.ctx, bogus, goodPassword); !errs.Is(err, errs.CodeUnauthorized) {
			t.Fatalf("Complete(bogus) = %v, want UNAUTHORIZED", err)
		}
		if count, _ := issuer.counts(); count != 0 {
			t.Fatalf("issuer issued %d sessions, want 0", count)
		}
		if w.s.AdminToken() != live {
			t.Fatal("live token mutated by a refused claim")
		}
		if _, err := svc.Complete(w.ctx, live, goodPassword); err != nil {
			t.Fatalf("live token failed after a refused bogus claim: %v", err)
		}
	})
	t.Run("expired window refuses and never revives", func(t *testing.T) {
		const expiredUID = "usr-expired"
		w := newWorld(t)
		w.dbCreatePrincipal(expiredUID, "admin")
		token := ids.NewHex(32)
		writeWindowFile(t, w.dir, windowDoc{
			uid:           expiredUID,
			name:          "admin",
			token:         token,
			tokenIssuedAt: jsonx.FormatTime(time.Now().UTC().Add(-auth.BootstrapTTL - time.Minute)),
		})
		s, err := auth.Bootstrap(w.dir, w.db, w.mk)
		if err != nil {
			t.Fatalf("auth.Bootstrap: %v", err)
		}
		w.s = s
		svc, issuer := w.newService(&dbProvisioner{db: w.db})
		if _, err := svc.Complete(w.ctx, token, goodPassword); !errs.Is(err, errs.CodeUnauthorized) {
			t.Fatalf("Complete(expired) = %v, want UNAUTHORIZED", err)
		}
		if count, _ := issuer.counts(); count != 0 {
			t.Fatalf("issuer issued %d sessions, want 0", count)
		}
		// The record is unclaimed — the refusal consumed nothing.
		uid, _, ok := w.s.BootstrapIdentity()
		if !ok || uid != expiredUID {
			t.Fatalf("BootstrapIdentity after expiry = %q, %v; want the unclaimed record", uid, ok)
		}
	})
}

// TestEstablishmentFailureCompensates: a provisioning failure AFTER the
// atomic claim rolls the claim back (token restored to live, no credential
// row written) — the claim is all-or-nothing with its establishment half.
func TestEstablishmentFailureCompensates(t *testing.T) {
	t.Run("provisioner failure", func(t *testing.T) {
		w := newWorld(t)
		svc, issuer := w.newService(failProvisioner{})
		token := w.s.AdminToken()
		if _, err := svc.Complete(w.ctx, token, goodPassword); err == nil {
			t.Fatal("Complete succeeded despite a failing provisioner")
		}
		if count, _ := issuer.counts(); count != 0 {
			t.Fatalf("issuer issued %d sessions, want 0", count)
		}
		if err := w.s.RequireFreshBootstrap(); err != nil {
			t.Fatalf("token was not restored after the failed establishment: %v", err)
		}
		uid, _, ok := w.s.BootstrapIdentity()
		if !ok {
			t.Fatal("the bootstrap record is not live after compensation")
		}
		if epoch, err := w.s.CredentialEpoch(w.ctx, uid); err != nil || epoch != 0 {
			t.Fatalf("credential epoch = %d, %v; want 0 (no credential row for a rolled-back claim)", epoch, err)
		}
		// The restored token is fully live: a clean retry establishes.
		svc2, _ := w.newService(&dbProvisioner{db: w.db})
		if _, err := svc2.Complete(w.ctx, token, goodPassword); err != nil {
			t.Fatalf("retry after compensation failed: %v", err)
		}
	})
	t.Run("session issue failure", func(t *testing.T) {
		w := newWorld(t)
		issuer := &fakeIssuer{fail: true}
		svc, err := NewService(w.s, issuer, &dbProvisioner{db: w.db})
		if err != nil {
			t.Fatalf("NewService: %v", err)
		}
		token := w.s.AdminToken()
		if _, err := svc.Complete(w.ctx, token, goodPassword); err == nil {
			t.Fatal("Complete succeeded despite a failing session issuer")
		}
		if err := w.s.RequireFreshBootstrap(); err != nil {
			t.Fatalf("token was not restored after the failed session issue: %v", err)
		}
	})
}

// TestIncompleteLifecycleRefused: a bootstrap record whose control-plane
// row is outside the usable lifecycle (a DISABLED admin row — the DB is the
// lifecycle authority since naslo-avp) refuses the claim fail-closed — no
// credential, no session, token untouched.
func TestIncompleteLifecycleRefused(t *testing.T) {
	const disabledUID = "usr-disabled"
	w := newWorld(t)
	w.dbCreatePrincipal(disabledUID, "admin")
	w.dbSetPrincipalState(disabledUID, identity.StateDisabled)
	token := ids.NewHex(32)
	writeWindowFile(t, w.dir, windowDoc{
		uid:           disabledUID,
		name:          "admin",
		token:         token,
		tokenIssuedAt: jsonx.FormatTime(time.Now().UTC()),
	})
	s, err := auth.Bootstrap(w.dir, w.db, w.mk)
	if err != nil {
		t.Fatalf("auth.Bootstrap: %v", err)
	}
	w.s = s
	svc, issuer := w.newService(&dbProvisioner{db: w.db})
	_, err = svc.Complete(w.ctx, token, goodPassword)
	if !errs.Is(err, errs.CodePreconditionRequired) {
		t.Fatalf("Complete(disabled) = %v, want PRECONDITION_REQUIRED", err)
	}
	if count, _ := issuer.counts(); count != 0 {
		t.Fatalf("issuer issued %d sessions, want 0", count)
	}
	if err := w.s.RequireFreshBootstrap(); err != nil {
		t.Fatalf("token burned by a refused claim: %v", err)
	}
}

// TestClassifyIsReadOnly pins the Classify contract: it never mutates the
// store, so a repeated classification of the same live token returns the
// same ABSENT answer indefinitely (首装世界:行未镜像、凭据未设)。
func TestClassifyIsReadOnly(t *testing.T) {
	w := newWorld(t)
	svc, _ := w.newService(&dbProvisioner{db: w.db})
	token := w.s.AdminToken()
	for i := 0; i < 3; i++ {
		c, err := svc.Classify(w.ctx, token)
		if err != nil {
			t.Fatalf("Classify: %v", err)
		}
		if c.State != TargetAbsent {
			t.Fatalf("Classify state = %q, want ABSENT", c.State)
		}
	}
	if err := w.s.RequireFreshBootstrap(); err != nil {
		t.Fatalf("Classify mutated the store: %v", err)
	}
}

func TestEmptyTokenRefused(t *testing.T) {
	w := newWorld(t)
	svc, issuer := w.newService(&dbProvisioner{db: w.db})
	if _, err := svc.Complete(w.ctx, "", goodPassword); !errs.Is(err, errs.CodeUnauthorized) {
		t.Fatalf("Complete(empty token) = %v, want UNAUTHORIZED", err)
	}
	if count, _ := issuer.counts(); count != 0 {
		t.Fatalf("issuer issued %d sessions, want 0", count)
	}
}

func TestNewServiceGuards(t *testing.T) {
	w := newWorld(t)
	prov := &dbProvisioner{db: w.db}
	if _, err := NewService(nil, &fakeIssuer{}, prov); err == nil {
		t.Fatal("NewService accepted a nil store")
	}
	if _, err := NewService(w.s, nil, prov); err == nil {
		t.Fatal("NewService accepted a nil session issuer")
	}
}

// TestNewServiceRejectsNilProvisioner pins the honest M1 posture
// (naslo-avp): a service without an admin provisioner cannot exist. The
// control DB is the identity authority — session issuance walks
// authority.UsablePrincipal → the DB principals row — so a nil provisioner
// would let the first-install claim mint a credential (and burn the one-time
// token) for a principal that has no row, and the very session the wizard
// hands the operator would be refused as invalid. The same posture as the
// nil-session-issuer guard: construction fails typed, not the operator at
// login time.
func TestNewServiceRejectsNilProvisioner(t *testing.T) {
	w := newWorld(t)
	if _, err := NewService(w.s, &fakeIssuer{}, nil); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("NewService(nil provisioner) = %v, want typed INTERNAL (construction refusal)", err)
	}
}

// --- 文件窗 fixture --------------------------------------------------------
//
// 恢复/边界世界的文件窗直接写盘(naslo-avp 后窗口只有 uid/name/loginName/
// token/numericId/tokenIssuedAt/bootstrapClaimed;凭据材料是 DB 事实,
// 由 dbSeedCredential 造)。

type windowDoc struct {
	uid           string
	name          string
	token         string
	tokenIssuedAt string
	numericID     int
}

func writeWindowFile(t *testing.T, dir string, doc windowDoc) {
	t.Helper()
	rec := map[string]any{
		"uid":       doc.uid,
		"name":      doc.name,
		"loginName": "admin",
		"token":     doc.token,
		"rights":    []string{"system.manage"}, // 遗留字段:装载容忍
	}
	if doc.tokenIssuedAt != "" {
		rec["tokenIssuedAt"] = doc.tokenIssuedAt
	}
	if doc.numericID != 0 {
		rec["numericId"] = doc.numericID
	}
	pf := map[string]any{"principals": []any{rec}}
	buf, err := json.MarshalIndent(pf, "", "  ")
	if err != nil {
		t.Fatalf("marshal store: %v", err)
	}
	path := filepath.Join(dir, auth.PrincipalsFileName)
	if err := os.WriteFile(path, buf, 0o600); err != nil {
		t.Fatalf("write %s: %v", path, err)
	}
}

type failProvisioner struct{}

func (failProvisioner) EnsureAdmin(ctx context.Context, uid, name string) error {
	return errors.New("fake provisioner: control DB down")
}
