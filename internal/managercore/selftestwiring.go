package managercore

// selftestwiring.go — SMART 自检面的自装配(naslo-cztn Phase 2;从
// cmd/nasd(已退役,naslo-mht4)/smartselftest_wiring.go 过渡复制,改包名,授权门换成 Manager
// 的身份契约头事实,预警发布腿按「通知归 Core」裁决换 no-op,纪律说明
// 随码保留)。
//
// smartctl 二进制裁决:bin 恒为 PATH 词 "smartctl",缺席不在装配期探测
// ——缺席的面照常上线,动词在使用时 typed UNSUPPORTED(422),客户端据
// 此隐藏入口。
//
// 通知裁决(§1.1 部署形态):notify 域归 Core——Manager 无自己的通知
// 面,自检 pass 的逐台结局不再向 notify 域发布( nasd 的
// SelftestPassHandlerReported(smartPub.onSelftestOutcome) 腿在 Manager
// 缺席)。结局事实仍留痕:pass 报告的 per-folder 字段经日志面呈现,日程
// 台账在 maintenance_tasks。useReported 的边沿/幂等语义归 Core 部署;
// Manager 用裸 pass handler(域双形状都受域测试钉死)。

import (
	"context"
	"log"
	"time"

	"naslo/internal/api"
	"naslo/internal/domain/system"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/platform/smart"
	"naslo/internal/sqlite"
)

// selftestSmartctlBin 是 smart 的向量形状头:ExecRunner 的注册类
// (smart.version/scan/info/health/selftest.*,naslo-mbi7)在 init() 用它
// LookPath 钉定绝对 Bin——spawn 走 executil 白名单,不查 PATH;注册缺席 =
// 使用时折回 ErrNotFound → typed UNSUPPORTED(契约保真)。
const selftestSmartctlBin = "smartctl"

// selftestMount 是自检面装配产物:传输面服务 + 日程宿主循环。
type selftestMount struct {
	svc   *api.SelftestService
	sched *system.MaintenanceScheduler
}

// mountSelftestWiring 自装配自检面。db 与会话解析必填(nil 是接线错误);
// helperCaller 是 SMART 命令通道(helper 缺席回落直 exec,与磁盘观察轴
// 同款)。
func mountSelftestWiring(db *sqlite.DB, sessions api.SessionResolver, smartRunner *smart.HelperRunner) (*selftestMount, error) {
	if db == nil {
		return nil, errs.E(errs.CodeInternal, "nas-manager: selftest wiring requires the control database")
	}
	facade, err := system.NewSelftestFacade(selftestSmartctlBin, smartRunner, nil)
	if err != nil {
		return nil, err
	}
	// SELFTEST handler 注册:到期 SELFTEST 任务交给域 pass handler;
	// MAINTENANCE/UPDATE 无消费者不注册(诚实 NO_HANDLER)。通知发布腿
	// 缺席(见文件头裁决)。
	handlers := map[string]system.TaskHandler{
		system.KindSelftest: facade.SelftestPassHandler(),
	}
	sched, err := system.NewMaintenanceScheduler(db, handlers, system.MaintenanceSchedulerConfig{}, nil)
	if err != nil {
		return nil, err
	}
	svc, err := api.NewSelftestService(api.SelftestDeps{
		Surface:   selftestSurface{facade: facade, db: db},
		Sessions:  sessions,
		Authorize: managerSelftestAdmin,
	})
	if err != nil {
		return nil, err
	}
	return &selftestMount{svc: svc, sched: sched}, nil
}

// start 启动日程宿主循环(Start 生命周期腿;失败拒绝上线)。
func (m *selftestMount) start(ctx context.Context) error {
	return m.sched.Start(ctx)
}

// stop 结束宿主循环并等待(Close 生命周期腿;幂等,域纪律)。
func (m *selftestMount) stop() {
	m.sched.Stop()
}

// selftestSurface 实现 api.SelftestSurface(nasd 同形:域自检面 +
// maintenance 登记宿主之上的逐字段投影)。
type selftestSurface struct {
	facade *system.SelftestFacade
	db     *sqlite.DB
}

func (s selftestSurface) Devices(ctx context.Context) ([]api.SelftestDeviceView, error) {
	devices, err := s.facade.Devices(ctx)
	if err != nil {
		return nil, err
	}
	out := make([]api.SelftestDeviceView, 0, len(devices))
	for _, d := range devices {
		out = append(out, api.SelftestDeviceView{
			Device:      d.Path,
			Type:        d.Type,
			Description: d.Description,
		})
	}
	return out, nil
}

func (s selftestSurface) Trigger(ctx context.Context, device, kind string) (api.SelftestRunView, error) {
	run, err := s.facade.Trigger(ctx, device, kind)
	if err != nil {
		return api.SelftestRunView{}, err
	}
	view := api.SelftestRunView{
		Device:     run.Device,
		Kind:       run.Kind,
		ExitCode:   run.ExitCode,
		Output:     run.TriggerOutput,
		ObservedAt: jsonx.FormatTime(run.ObservedAt),
	}
	if run.Readback != nil {
		view.Readback = &api.SelftestLogView{
			Device:     run.Readback.Device,
			Output:     run.Readback.Output,
			ExitCode:   run.Readback.ExitCode,
			ObservedAt: jsonx.FormatTime(run.Readback.ObservedAt),
		}
	}
	return view, nil
}

func (s selftestSurface) Results(ctx context.Context, device string) (api.SelftestLogView, error) {
	entry, err := s.facade.Results(ctx, device)
	if err != nil {
		return api.SelftestLogView{}, err
	}
	return api.SelftestLogView{
		Device:     entry.Device,
		Output:     entry.Output,
		ExitCode:   entry.ExitCode,
		ObservedAt: jsonx.FormatTime(entry.ObservedAt),
	}, nil
}

func (s selftestSurface) ListSchedules(ctx context.Context) ([]api.SelftestScheduleView, error) {
	tasks, err := system.ListTasks(ctx, s.db)
	if err != nil {
		return nil, err
	}
	// 只投影 SELFTEST 行:本面是自检日程面。
	var out []api.SelftestScheduleView
	for _, t := range tasks {
		if t.Kind != system.KindSelftest {
			continue
		}
		out = append(out, api.SelftestScheduleView{
			ID:         t.ID,
			Name:       t.Name,
			DailyAtUTC: t.Schedule.DailyAtUTC,
			LastSlot:   t.LastScheduledSlot,
		})
	}
	return out, nil
}

func (s selftestSurface) AddSchedule(ctx context.Context, name, dailyAtUTC string) (api.SelftestScheduleView, error) {
	// resourceKey 恒空:v027 的资源错峰键是「同一资源多任务轮转」词汇,
	// 自检日程 v1 不分资源,不发明占位键。
	task, err := system.AddTask(ctx, s.db, time.Now(),
		system.KindSelftest, name, system.Schedule{DailyAtUTC: dailyAtUTC}, "")
	if err != nil {
		return api.SelftestScheduleView{}, err
	}
	log.Printf("nas-manager assembly: selftest schedule %s registered (%s daily %s)",
		task.ID, task.Name, task.Schedule.DailyAtUTC)
	return api.SelftestScheduleView{
		ID:         task.ID,
		Name:       task.Name,
		DailyAtUTC: task.Schedule.DailyAtUTC,
		LastSlot:   task.LastScheduledSlot,
	}, nil
}

func (s selftestSurface) DeleteSchedule(ctx context.Context, id string) error {
	return system.UnregisterTask(ctx, s.db, id)
}
