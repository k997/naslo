package apps

// immich_registration_test.go — immich 实例登记编排腿的真 docker 竖切
// (naslo-6xx.14):InstallImmich 起真 Immich v3.2.4 四服务栈,以生产装配
// 形状(cmd/nasd/photos_wiring.go newPhotosAssembly 同构:sqlite.DB +
// identity secret store 密封面 + 基址解析器)装配 internal/integrations/
// immich 服务,走 InitializeInstance 全编排(版本契约 → §6.3 门 →
// admin-sign-up → 写后观察 → 管理员登录 → scoped key → 密封 →
// PutInstance),随后钉死登记→消费闭环:
//
//	登记前 EstablishSession = typed NOT_FOUND(drift 门无判据);
//	登记后读回行(基线 closed、ConfigFingerprint=实测指纹)且密封的
//	管理 key 能开封打真上游受控面(Libraries,凭据面 x-api-key);
//	EnsureUser/EstablishSession 在登记数据上照常工作(门判「无漂移」);
//	同一登记行被指向另一个真·未初始化实例(第二栈)时,EstablishSession
//	的 §6.3 基线运行时比对门(6xx.13 SetupGateDrift)以真实登记基线判
//	出 typed configuration_drift——登记腿写入的判据被 drift 门实际消费。
//
// 门控与 immich_vertical_test 同姿势:docker 二进制 + daemon + 本地已缓
// 存策展镜像(无网主机 t.Skip 登记;竖切纪律:不真拉外网镜像)。两栈先
// 后起停(内存平面不叠两份四服务栈);alpine 仅用于清理容器以 root 写入
// 的 bind 文件。
//
// e2e harness 调用面的协调点:cmd/nasd-e2e 的 photos 模式随 /api/photos
// 挂载票落地(挂载在 cmd/nasd,本票禁区);挂载后其 provision() 对本编
// 排的调用与 media.go:204 的 jellyfin 同形(svc.InitializeInstance)。

import (
	"context"
	"errors"
	"fmt"
	"net/http"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"naslo/integrations/immich"
	"naslo/internal/domain/identity"
	"naslo/internal/errs"
	immichint "naslo/internal/integrations/immich"
	"naslo/internal/providers/container"
	"naslo/internal/sqlite"
)

func TestImmichRegistrationRealDocker(t *testing.T) {
	bin := needRealDocker(t)
	for _, img := range []string{immich.Image, immich.MLImage, immich.DatabaseImage} {
		needCachedImage(t, img)
	}
	needCachedImage(t, strings.TrimPrefix(immich.RedisImage, "docker.io/"))
	needCachedImage(t, "alpine:3.20") // cleanup purge leg

	h := newHarness(t)
	base := filepath.Dir(h.dataRoot)
	purge := func() {
		ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
		defer cancel()
		out, err := exec.CommandContext(ctx, bin, "run", "--rm", "-v", base+":/purge",
			"alpine:3.20", "rm", "-rf", "/purge/data", "/purge/compose").CombinedOutput()
		if err != nil {
			t.Logf("cleanup purge: %v (%s)", err, out)
		}
	}
	t.Cleanup(purge)

	const (
		appUID    = "app-photos-e2e"
		principal = "prn-registration"
	)
	port1, port2 := mustFreePort(t), mustFreePort(t)

	// 两个栈先后起停:登记腿在 A(真初始化),drift 腿把同一登记行指向
	// B(真·未初始化实例,baseline.go drift 语义的「指向别一实例」)。
	appA, err := h.svc.InstallImmich(context.Background(), ImmichInstallSpec{
		Name: "Immich Registration A", HostPort: port1, DBPassword: "Vt7Qm2wX9rKs4nZe",
	})
	if err != nil {
		t.Fatalf("install immich A: %v", err)
	}
	appB, err := h.svc.InstallImmich(context.Background(), ImmichInstallSpec{
		Name: "Immich Registration B", HostPort: port2, DBPassword: "Vt7Qm2wX9rKs4nZe",
	})
	if err != nil {
		t.Fatalf("install immich B: %v", err)
	}
	// 一个引擎装配承载两个应用(同一 compose 引擎面;逐应用起停)。
	reg := container.NewMapRegistry()
	for _, app := range []App{appA, appB} {
		if err := reg.Register(container.Spec{AppID: app.UID, ComposeFile: app.ComposePath}); err != nil {
			t.Fatalf("register compose spec %s: %v", app.UID, err)
		}
	}
	p, err := container.New(container.Config{Bin: bin, Registry: reg})
	if err != nil {
		t.Fatalf("new provider: %v", err)
	}
	h.installRuntime(providerRuntime{p: p})
	stopStack := func(app App, label string) {
		ctx, cancel := context.WithTimeout(context.Background(), 90*time.Second)
		defer cancel()
		if _, err := h.svc.StopImmich(ctx, app.UID); err != nil {
			t.Logf("cleanup stop %s: %v", label, err)
		}
	}
	t.Cleanup(func() { stopStack(appA, "A"); stopStack(appB, "B") })

	urlA := fmt.Sprintf("http://127.0.0.1:%d", port1)
	urlB := fmt.Sprintf("http://127.0.0.1:%d", port2)
	client := &http.Client{Timeout: 10 * time.Second}

	// 生产装配形状(cmd/nasd/photos_wiring.go newPhotosAssembly 同构;包
	// apps 不可 import cmd,测试侧重写密封适配):真 identity secret store。
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(h.dataRoot, identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("identity master key: %v", err)
	}
	sealer := registrationSealer{db: h.db, mk: mk}
	newSvc := func(baseURL string) *immichint.Service {
		t.Helper()
		svc, err := immichint.NewService(immichint.ServiceConfig{
			DB:      h.db,
			Sealer:  sealer,
			BaseURL: func(context.Context, string) (string, *http.Client, error) { return baseURL, client, nil },
		})
		if err != nil {
			t.Fatalf("new immich service: %v", err)
		}
		return svc
	}
	svc := newSvc(urlA)

	// ===== 栈 A:登记腿 =====
	if _, err := h.svc.StartImmich(context.Background(), appA.UID); err != nil {
		t.Fatalf("start immich A: %v", err)
	}
	pollImmichHealthy(t, client, urlA, 12*time.Minute)

	// 登记前:实例表为空,drift 门无判据可判(typed NOT_FOUND =
	// mapping_missing 的诚实缺席)。
	if err := svc.EstablishSession(context.Background(), "sess-pre", principal); !isNotFoundT(t, err) {
		t.Fatalf("pre-registration establish = %v, want typed NOT_FOUND", err)
	}

	// §6.3 登记编排全链(生产调用面;media.go:204 的 jellyfin 同形)。
	st, err := svc.InitializeInstance(context.Background(), appUID, "")
	if err != nil {
		t.Fatalf("initialize instance: %v", err)
	}
	t.Logf("§6.3 registration read-back: id=%s version=%s contract=%s baseline=%s fingerprint=%s",
		st.BackendInstanceID, st.BackendVersion, st.SupportedContract, st.AllowSetupBaseline, st.ConfigFingerprint)

	// 写后读回(原则 1):登记行逐列落在持久面。
	row, err := immichint.NewStore(h.db).GetInstance(context.Background(), appUID)
	if err != nil || row != st {
		t.Fatalf("registration not persisted verbatim: got %+v err=%v, want %+v", row, err, st)
	}
	if row.AllowSetupBaseline != immichint.SetupClosed || row.ConfigFingerprint == "" {
		t.Fatalf("registration baseline/fingerprint = %q/%q, want closed + observed fingerprint",
			row.AllowSetupBaseline, row.ConfigFingerprint)
	}
	// 与真机观测对账:登记的版本/身份指纹就是本机真栈的实测。
	v, err := immich.ServerVersion(context.Background(), client, urlA)
	if err != nil || v.String() != row.BackendVersion ||
		row.ConfigFingerprint != immich.SupportedContract+"/"+v.String()+"/"+row.BackendInstanceID {
		t.Fatalf("fingerprint does not match the live stack: v=%s row=%+v err=%v", v, row, err)
	}

	// 密封的生产消费:管理 key 经真 identity secret store 开封,以
	// x-api-key 打真上游受控面(Libraries;凭据面实机钉死)。
	mgmtKey, err := sealer.Open(context.Background(), row.ManagementSecretRef, immichint.PurposeManagement)
	if err != nil {
		t.Fatalf("open sealed management key: %v", err)
	}
	libs, err := immich.Libraries(context.Background(), client, urlA, string(mgmtKey))
	if err != nil {
		t.Fatalf("sealed management key refused by the live control plane: %v", err)
	}
	t.Logf("§6.3 sealed management key consumed by the live control plane: %d libraries", len(libs))
	// bootstrap 密封可开封(recovery secret;purpose 隔离由 identity 面
	// 强制,错 purpose 打不开)。
	if boot, err := sealer.Open(context.Background(), row.BootstrapSecretRef, immichint.PurposeBootstrap); err != nil || len(boot) < 16 {
		t.Fatalf("sealed bootstrap secret unreadable: len=%d err=%v", len(boot), err)
	}

	// 登记数据的消费腿:映射用户开通(管理 key 面)+ session 建立(§6.5)
	// 在真实登记行上照常工作——6xx.13 的 drift 门判「无漂移」,不假阳。
	if _, err := svc.EnsureUser(context.Background(), principal, "Registration User"); err != nil {
		t.Fatalf("ensure user on the registered instance: %v", err)
	}
	if err := svc.EstablishSession(context.Background(), "sess-live", principal); err != nil {
		t.Fatalf("establish session on the registered instance: %v", err)
	}

	// ===== 栈 B:drift 闭环(同一登记行 → 真·未初始化实例)=====
	stopStack(appA, "A") // 内存平面不叠两份四服务栈
	if _, err := h.svc.StartImmich(context.Background(), appB.UID); err != nil {
		t.Fatalf("start immich B: %v", err)
	}
	// B 是全新实例:isInitialized=false(体词逐字存证,drift 判据的真实性)。
	pollImmichHealthy(t, client, urlB, 12*time.Minute)
	freshCfg, err := immich.ObserveServerConfig(context.Background(), client, urlB)
	if err != nil || freshCfg.IsInitialized {
		t.Fatalf("stack B is not a fresh uninitialized instance: %+v err=%v", freshCfg, err)
	}
	t.Logf("§6.3 stack B config verbatim gate: isInitialized=false (fresh instance on %s)", urlB)

	// 同一登记行、指向另一个未初始化实例:EstablishSession 的 §6.3 基线
	// 运行时比对门以登记腿写入的 closed 基线判出 typed configuration_
	// drift(观测/登记证据进 details)——登记→drift 门的消费闭环。
	driftSvc := newSvc(urlB)
	err = driftSvc.EstablishSession(context.Background(), "sess-drift", principal)
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeDependencyBlocked ||
		e.Details["photosError"] != "configuration_drift" {
		t.Fatalf("re-pointed establish = %v, want DEPENDENCY_BLOCKED photosError=configuration_drift", err)
	}
	if e.Details["observed"] == "" || e.Details["recorded"] == "" {
		t.Fatalf("drift error lacks observed/recorded evidence: %v", e.Details)
	}
	t.Logf("§6.3 drift gate verdict on real registration data: observed=%q recorded=%q",
		e.Details["observed"], e.Details["recorded"])
}

// registrationSealer 是 identity secret store 的消费侧小适配(生产形状同
// cmd/nasd/photos_wiring.go immichSealer;包 apps 不可 import cmd,测试侧
// 重写)。
type registrationSealer struct {
	db *sqlite.DB
	mk *identity.MasterKey
}

func (s registrationSealer) Seal(ctx context.Context, ref, purpose string, plaintext []byte) error {
	_, err := identity.SealSecret(ctx, s.db, s.mk, ref, purpose, plaintext)
	return err
}

func (s registrationSealer) Open(ctx context.Context, ref, purpose string) ([]byte, error) {
	return identity.OpenSecret(ctx, s.db, s.mk, ref, purpose)
}

// isNotFoundT 是 typed NOT_FOUND 的测试助手(登记前诚实缺席的判定)。
func isNotFoundT(t *testing.T, err error) bool {
	t.Helper()
	var e *errs.Error
	return err != nil && errors.As(err, &e) && e.Code == errs.CodeNotFound
}
