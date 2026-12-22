package managercore

// nativewiring.go — 非容器原生服务 Provider 生产装配(naslo-cztn
// Phase 2;从 cmd/nasd(已退役,naslo-mht4)/nativewiring.go 过渡复制,改包名,授权门换成
// Manager 的身份契约头事实,纪律说明随码保留;nasd 原样不动)。
//
// 装配链(§7;smbwiring.go 的装配链同构):
//   - 受控记录目录 <DataDir>/native(0700,组合根自建);
//   - 装配期从记录重建登记 + 尽力而为的身份核验(观察不冒充裁决);
//   - 观察类(nativesvc.is-active/is-enabled)在命令类注册+Seal 段注册
//     (wiring.go registerAndSealCommandClasses 的 Manager 裁剪);
//   - 启停腿经 nas-helper(svc.unit.start/stop 动作族);
//   - 投影适配(nativeSurface)→ api.NativeServicesSurface,路由挂
//     /api/v1/services 子树。
//
// 装配失败即拒绝上线(登记面/必要执行能力畸形是启动错误,不带病运行)。

import (
	"context"
	"errors"
	"fmt"
	"log"
	"os"
	"path/filepath"
	"sync"

	"naslo/internal/api"
	"naslo/internal/domain/audit"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/jsonx"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/native"
	"naslo/internal/sqlite"
)

// nativeStateDirName 是原生服务受控根在数据目录下的子目录名。
const nativeStateDirName = "native"

// nativeWiring 是装配完成的原生服务生产实例:控制面与受控记录
// 的一份组合。组合根内可见(竖切测试经它驱动全链)。
type nativeWiring struct {
	ctl *native.Control
	db  *sqlite.DB
	// recordsDir 是受控记录目录(身份锚的家)。
	recordsDir string
	// init 是宿主 init 系统(helper.DetectInit 单一定义源):影响面申报
	// 等投影按它措辞;分派本体在 native.Control。
	init helper.InitKind
}

// assembleNative 实例化生产原生服务 Provider。任何一步失败都上抛——装
// 配失败不留半个事实。helperCaller 是启停腿(*helper.Client 满足;测试
// 可注入替身)。
func assembleNative(ctx context.Context, db *sqlite.DB, dataDir string, helperCaller native.HelperCaller) (*nativeWiring, error) {
	// init 检测一次性做在装配期:探测不出(InitUnknown)不是装配错误
	// ——native 面以诚实缺席运行。
	initKind := helper.DetectInitDefault()
	dir := filepath.Join(dataDir, nativeStateDirName)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: native assembly: create controlled records directory %s: %v", dir, err))
	}
	ctl := native.NewControl(native.Config{
		DB:         db,
		RecordsDir: dir,
		Run:        native.ExecRunFunc(),
		Helper:     helperCaller,
		Init:       initKind,
	})
	// 装配期登记重建:记录是权威(NAS 自有身份锚),每条记录补登/复用
	// 一份登记行;锚可验时出示新鲜证据核对登记身份(尽力而为的观察
	// ——争执如实留痕,写闸才是强制点)。
	records, err := native.ListRecords(dir)
	if err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("nas-manager: native assembly: read records: %v", err))
	}
	for _, rec := range records {
		fp, err := native.InstanceFingerprint(rec.Unit, rec.Binary, rec.UID)
		if err != nil {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("nas-manager: native assembly: record %s: %v", rec.UID, err))
		}
		rec2, outcome, err := instance.Register(ctx, db, instance.Spec{
			UID:             rec.UID,
			Provider:        native.ProviderKind,
			BackendIdentity: fp,
			Creation:        instance.CreationExternal,
		})
		if err != nil {
			return nil, fmt.Errorf("nas-manager: native assembly: instance registration for %s: %w", rec.UID, err)
		}
		if ev, err := native.AttestRecord(rec); err == nil {
			if _, err := instance.VerifyIdentity(ctx, db, rec2.UID, ev); err != nil {
				log.Printf("nas-manager assembly: native service instance %s (%s) identity verification failed (%v); the dispute is on record and management writes stay refused", rec2.UID, outcome, err)
			}
		} else {
			log.Printf("nas-manager assembly: native service instance %s (%s) identity evidence unavailable (%v); management writes stay refused until re-registration", rec2.UID, outcome, err)
		}
		log.Printf("nas-manager assembly: native service %s registered (%s) (unit %s; management role checked at the manager's identity gate)",
			rec2.UID, outcome, rec.Unit)
	}
	return &nativeWiring{ctl: ctl, db: db, recordsDir: dir, init: initKind}, nil
}

type nativeSurface struct {
	w *nativeWiring
}

// nativeListStateConcurrency 是列表实时态扇出的并发上界(逐台实时态 =
// 两次 systemctl spawn;读面没有理由突破 4 路并发)。
const nativeListStateConcurrency = 4

func (s nativeSurface) ListServices(ctx context.Context) ([]api.NativeServiceView, error) {
	rows, err := s.w.ctl.List(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.NativeServiceView, len(rows))
	for i, row := range rows {
		v, err := s.view(row)
		if err != nil {
			return nil, err
		}
		out[i] = v
	}
	// 实时态内附:有界并发扇出,单台失败不拖垮整表——该行两轴 nil 语义
	// 由 StateWord 承载,绝不猜 active/enabled 词。
	sem := make(chan struct{}, nativeListStateConcurrency)
	var wg sync.WaitGroup
	for i := range out {
		wg.Add(1)
		go func(i int) {
			defer wg.Done()
			sem <- struct{}{}
			defer func() { <-sem }()
			active, enabled := s.listState(ctx, out[i].UID)
			out[i].Active = active
			out[i].Enabled = enabled
		}(i)
	}
	wg.Wait()
	return out, nil
}

// listState 是一台服务的实时态观察:任何失败都折叠成 known:false +
// detail,与单实例端点的 WordFact 投影同一诚实词汇。
func (s nativeSurface) listState(ctx context.Context, uid string) (*api.NativeServiceStateWord, *api.NativeServiceStateWord) {
	_, obs, err := s.w.ctl.State(ctx, uid)
	if err != nil {
		detail := stateErrorDetail(err)
		return &api.NativeServiceStateWord{Known: false, Detail: detail},
			&api.NativeServiceStateWord{Known: false, Detail: detail}
	}
	active := nativeStateWord(obs.Active)
	enabled := nativeStateWord(obs.Enabled)
	return &active, &enabled
}

// stateErrorDetail 把 typed 拒绝折叠成 detail 词(诊断面;非 typed 错误
// 折叠成稳定 INTERNAL 词,不泄露底层错误)。
func stateErrorDetail(err error) string {
	var e *errs.Error
	if errors.As(err, &e) {
		return string(e.Code) + ": " + e.Message
	}
	return string(errs.CodeInternal) + ": observation channel failed"
}

func (s nativeSurface) RegisterService(ctx context.Context, actorID, unit, binary string) (api.NativeServiceView, error) {
	rec, err := s.w.ctl.Register(ctx, nativeAuditCaller(actorID), unit, binary)
	if err != nil {
		return api.NativeServiceView{}, err
	}
	row, err := instance.Resolve(ctx, s.w.db, rec.UID)
	if err != nil {
		return api.NativeServiceView{}, err
	}
	return s.view(row)
}

func (s nativeSurface) ServiceState(ctx context.Context, uid string) (api.NativeServiceStateView, error) {
	rec, obs, err := s.w.ctl.State(ctx, uid)
	if err != nil {
		return api.NativeServiceStateView{}, err
	}
	return api.NativeServiceStateView{
		UID:     uid,
		Unit:    rec.Unit,
		Active:  nativeStateWord(obs.Active),
		Enabled: nativeStateWord(obs.Enabled),
	}, nil
}

// StartService/StopService 将真实会话主体写入独立生命周期审计。
// 域回执的执行阶段与实际观察决定 preflight/completed 和结果三态。
func (s nativeSurface) StartService(ctx context.Context, actorID, uid string) (api.NativeServiceControlView, error) {
	return s.drive(ctx, actorID, uid, audit.ActionNativesvcStart, s.w.ctl.Start)
}

func (s nativeSurface) StopService(ctx context.Context, actorID, uid string) (api.NativeServiceControlView, error) {
	return s.drive(ctx, actorID, uid, audit.ActionNativesvcStop, s.w.ctl.Stop)
}

func (s nativeSurface) drive(ctx context.Context, actor, uid string, action audit.Action,
	verb func(context.Context, string) (native.ControlReceipt, error)) (api.NativeServiceControlView, error) {
	rc, err := verb(ctx, uid)
	desired := "started"
	if action == audit.ActionNativesvcStop {
		desired = "stopped"
	}
	details := map[string]string{"desired_state": desired}
	if rc.Unit != "" {
		details["unit"] = rc.Unit
	}
	if rc.ActiveKnown {
		details["observed_state"] = rc.ActiveWord
	}
	if rc.UnitType != "" {
		details["unit_type"] = rc.UnitType
	}
	result := audit.ResultUncertain
	switch rc.State {
	case native.ControlSucceeded:
		result = audit.ResultOK
	case native.ControlFailed:
		result = audit.ResultFailed
	}
	appendLifecycleAudit(ctx, s.w.db, actor, uid, action, rc.Executed, result, details, err)
	if err != nil {
		return api.NativeServiceControlView{}, err
	}
	return api.NativeServiceControlView{
		UID: rc.UID, Unit: rc.Unit, Verb: rc.Verb, State: string(rc.State),
		ActiveWord: rc.ActiveWord, ActiveKnown: rc.ActiveKnown, Detail: rc.Detail,
	}, nil
}

// ServiceImpact 影响面预检(不落副作用):登记存在性单点在登记面、动作
// 词汇只认 process.start/stop。
func (s nativeSurface) ServiceImpact(ctx context.Context, uid, action string) (api.NativeServiceImpactView, error) {
	row, err := instance.Resolve(ctx, s.w.db, uid)
	if err != nil {
		return api.NativeServiceImpactView{}, err
	}
	reason, affected, ok := s.impactDeclaration(ctx, uid, action)
	if !ok {
		return api.NativeServiceImpactView{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("native service action %q is not in the vocabulary (process.start, process.stop); a registered native service carries no whole-config or shared-user face", action),
			"field", "action")
	}
	return api.NativeServiceImpactView{
		InstanceUID: uid,
		Provider:    row.Provider,
		Action:      action,
		Affected:    affected,
		Reason:      reason,
	}, nil
}

// impactDeclaration 是本 Provider 的影响面如实申报(名词按宿主 init 措
// 辞)。
func (s nativeSurface) impactDeclaration(ctx context.Context, uid, action string) (string, []string, bool) {
	var verb string
	switch action {
	case "process.start":
		verb = "start"
	case "process.stop":
		verb = "stop"
	default:
		return "", nil, false
	}
	resource := "host service"
	family := "helper service action family"
	if s.w.init == helper.InitSystemd {
		resource = "systemd unit"
		family = "helper systemctl action family"
	}
	unit := fmt.Sprintf("the registered native service instance %s", uid)
	if rec, err := s.w.ctl.LoadRecord(uid); err == nil {
		unit = fmt.Sprintf("%s %s (registered native service process)", resource, rec.Unit)
	}
	return fmt.Sprintf("the %s leg reaches the registered host service process via the %s", verb, family),
		[]string{unit}, true
}

// nativeAuditCaller 把会话主体折算成管理审计的来源上下文:本面全部骑
// Manager API 面,来源词与字面量同 audit.SourceAPI。
func nativeAuditCaller(actorID string) instance.AuditContext {
	return instance.AuditContext{Source: "API", ActorID: actorID}
}

func (s nativeSurface) RetireService(ctx context.Context, actorID, uid string) (api.NativeServiceRetireView, error) {
	rr, err := s.w.ctl.Retire(ctx, nativeAuditCaller(actorID), uid)
	if err != nil {
		return api.NativeServiceRetireView{}, err
	}
	return api.NativeServiceRetireView{
		UID:           uid,
		Unit:          rr.Unit,
		RowExisted:    rr.RowExisted,
		RecordRemoved: rr.RecordRemoved,
	}, nil
}

// view 组装一份登记投影:记录可读时带 unit/binary(身份锚是权威);
// 记录缺席(清理中断的孤儿行)时 unit 如实空缺——不猜。
func (s nativeSurface) view(row instance.Record) (api.NativeServiceView, error) {
	v := api.NativeServiceView{
		UID:           row.UID,
		IdentityState: string(row.IdentityState),
		DisputeReason: row.DisputeReason,
		Creation:      string(row.Creation),
		CreatedAt:     jsonx.FormatTime(row.CreatedAt),
		UpdatedAt:     jsonx.FormatTime(row.UpdatedAt),
	}
	if rec, err := s.w.ctl.LoadRecord(row.UID); err == nil {
		v.Unit = rec.Unit
		v.Binary = rec.Binary
	}
	return v, nil
}

// nativeStateWord 投影一条状态词事实(wire 标签与域面 WordFact 逐字一
// 致,逐字段搬运)。
func nativeStateWord(f native.WordFact) api.NativeServiceStateWord {
	return api.NativeServiceStateWord{Word: f.Word, Known: f.Known, NotFound: f.NotFound, Detail: f.Detail}
}

var _ api.NativeServicesSurface = nativeSurface{}
