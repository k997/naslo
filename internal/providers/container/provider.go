package container

// The provider face: one internal application ID resolves through the
// assembly-injected Registry to one Spec (compose file + derived project
// name), and every lifecycle verb runs through a registered executil
// command class settled by the single receipt helper (settle, receipt.go).
// The domain surface is the small Compose interface below so the apps 域
// (naslo-6xx.2) consumes the provider through injection, never through
// this struct's internals.
//
// Compose files are NEVER parsed by this package (最小面,§7): registration
// is (appID → absolute compose file) supplied by assembly; the engine's
// own ps/inspect output is the only parse surface (JSON the engine emits
// for machines).

import (
	"bufio"
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strconv"
	"strings"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// Spec is one registered application: its internal ID and the ABSOLUTE
// path of the compose file that defines it. The external project name is
// derived, never stored (naming.go) — one identity, one derivation. The
// single exception is the taken-over imported instance (naslo-q8s4p): its
// recorded ORIGINAL project name rides the record and replaces the
// derivation as the addressing word.
type Spec struct {
	AppID       string
	ComposeFile string
	// ProjectOverride is the recorded original compose project name of a
	// taken-over imported instance (naslo-q8s4p). Empty = derived naming.
	// The value source is pinned at BOTH layers (argv.go:150-152 的规矩):
	// the shape must ride RecordedProjectNamePattern, and the VALUE only
	// ever enters through the registry record — the registry adapters read
	// the apps row's compose_project (written by the import's live
	// verification, gated to Management=TakenOver rows). No call surface
	// can name a project.
	ProjectOverride string
}

// Validate pins the input shapes (fail-closed before any spawn).
func (s Spec) Validate() error {
	switch {
	case !validAppID(s.AppID):
		return errs.E(errs.CodeSchemaInvalid,
			"an app id must be a non-empty NUL-free string of at most 256 bytes", "appID", s.AppID)
	case s.ComposeFile == "":
		return errs.E(errs.CodeSchemaInvalid, "a container app requires its compose file path", "appID", s.AppID)
	case strings.HasPrefix(s.ComposeFile, "-"):
		return errs.E(errs.CodeSchemaInvalid, "the compose file path must not be flag-shaped", "appID", s.AppID, "path", s.ComposeFile)
	case strings.ContainsRune(s.ComposeFile, 0):
		return errs.E(errs.CodeSchemaInvalid, "the compose file path must not contain NUL", "appID", s.AppID)
	case !filepath.IsAbs(s.ComposeFile):
		return errs.E(errs.CodeSchemaInvalid, "the compose file path must be absolute", "appID", s.AppID, "path", s.ComposeFile)
	case len(s.ComposeFile) > 4096:
		return errs.E(errs.CodeSchemaInvalid, "the compose file path exceeds the 4096-byte budget", "appID", s.AppID)
	case s.ProjectOverride != "" && !IsRecordedProjectName(s.ProjectOverride):
		// naslo-q8s4p 值来源钉死的形状层:越出引擎项目文法的记录值不进
		// 任何 spawn(fail-closed;记录侧唯一写入点是导入的现场核验)。
		return errs.E(errs.CodeSchemaInvalid,
			"the recorded compose project override is outside the engine project-name grammar", "appID", s.AppID, "project", s.ProjectOverride)
	}
	return nil
}

// Registry is the minimal 发现/注册 face (装配注入): the apps domain owns
// the durable catalog; this package only resolves appID → Spec. NOT a
// compose-file parser product surface.
type Registry interface {
	// Lookup resolves one app id to its compose spec. ok=false 是「无此
	// uid / 无 compose 面」的确定性答案;err 非 nil 是记录存储自身的
	// 读取失败(控制库瞬时故障等)——两者不得混同(naslo-9ns7s):把
	// 读取失败折成 !ok 会让消费方答 NOT_FOUND,确定性Terminal词形
	// 误导重试策略。err 上抛时零引擎 spawn。
	Lookup(ctx context.Context, appID string) (Spec, bool, error)
}

// MapRegistry is the assembly-time in-memory registry (the minimal default).
type MapRegistry struct {
	mu    sync.RWMutex
	specs map[string]Spec
}

// NewMapRegistry builds an empty registry.
func NewMapRegistry() *MapRegistry {
	return &MapRegistry{specs: map[string]Spec{}}
}

// Register validates and records one application's compose binding.
func (m *MapRegistry) Register(s Spec) error {
	if err := s.Validate(); err != nil {
		return err
	}
	m.mu.Lock()
	defer m.mu.Unlock()
	if m.specs == nil {
		m.specs = map[string]Spec{}
	}
	m.specs[s.AppID] = s
	return nil
}

// Lookup resolves one internal app id.
func (m *MapRegistry) Lookup(_ context.Context, appID string) (Spec, bool, error) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	s, ok := m.specs[appID]
	return s, ok, nil
}

// ServiceState is one service's observed state, read back from the engine's
// own machine-readable ps face (never from a quiet stdout).
type ServiceState struct {
	Service   string `json:"Service"`
	Container string `json:"Name"`
	Image     string `json:"Image"`
	State     string `json:"State"`
	Health    string `json:"Health"`
	ExitCode  int    `json:"ExitCode"`
}

// Health status values, presented exactly as the engine declares them
// (acceptance: 无 HEALTHCHECK 声明的服务如实呈现,不折算):
//
//	"healthy" / "unhealthy" / "starting"  the declared probe's states
//	"none"                                NO HEALTHCHECK is declared — an
//	                                      honest fact, never collapsed into
//	                                      "healthy", never a fabricated
//	                                      "unknown-healthy"
const (
	HealthHealthy   = "healthy"
	HealthUnhealthy = "unhealthy"
	HealthStarting  = "starting"
	HealthNone      = "none"
)

// ServiceHealth is one service's honestly-presented health fact.
type ServiceHealth struct {
	Service   string
	Container string
	Health    string
}

// Config is the assembly wiring.
type Config struct {
	// Bin is the ABSOLUTE docker binary path the classes were registered
	// for (the same bin RegisterClasses/init resolved). Required.
	Bin string
	// Registry resolves appID → Spec. Required for the domain verbs.
	Registry Registry
	// Run is the executil seam; nil uses executil.Run (production). The
	// receipt matrix tests inject scripted runners.
	Run RunFunc
	// Park receives every unprovable leg; nil uses a fresh MemoryPark.
	Park ParkSink
	// Env carries the class-whitelisted env keys (the DOCKER_HOST engine
	// address); values are KEY=VALUE built by the provider.
	Env map[string]string
	// MaxRedrive bounds the 同腿 re-sends: nil (unset) takes the default
	// 1; 0 disables redrive (the leg goes straight to Observe 裁决); cap 4.
	MaxRedrive *int
}

// Provider serves the compose lifecycle of registered applications.
type Provider struct {
	bin        string
	registry   Registry
	run        RunFunc
	park       ParkSink
	maxRedrive int
	env        []string
	now        func() time.Time

	// Engine identity state (engine.go, naslo-tp9): the one-time probe
	// latches docker-green or the podman refusal; a probe failure stays
	// uncached (the next verb re-probes). engineGate serializes the probe
	// and answers every domain verb before any lifecycle spawn.
	engineMu  sync.Mutex
	engine    EngineIdentity
	engineErr error
}

// New validates the wiring (fail-closed; nothing touches the engine).
func New(cfg Config) (*Provider, error) {
	if cfg.Bin == "" {
		return nil, errs.E(errs.CodeSchemaInvalid, "the container provider requires the docker binary path")
	}
	if !filepath.IsAbs(cfg.Bin) {
		return nil, errs.E(errs.CodeSchemaInvalid, "the docker binary path must be absolute", "bin", cfg.Bin)
	}
	if cfg.Registry == nil {
		return nil, errs.E(errs.CodeDependencyBlocked,
			"the container provider has no app registry wired — applications must be registered before their lifecycle is served")
	}
	maxRedrive := 1
	if cfg.MaxRedrive != nil {
		if *cfg.MaxRedrive < 0 || *cfg.MaxRedrive > 4 {
			return nil, errs.E(errs.CodeSchemaInvalid,
				"MaxRedrive must be between 0 (no redrive) and 4", "maxRedrive", strconv.Itoa(*cfg.MaxRedrive))
		}
		maxRedrive = *cfg.MaxRedrive
	}
	env := make([]string, 0, len(cfg.Env))
	for k, v := range cfg.Env {
		if k == "" || strings.ContainsRune(k, 0) || strings.ContainsRune(v, 0) {
			return nil, errs.E(errs.CodeSchemaInvalid, "env keys and values must be NUL-free", "key", k)
		}
		if k != envDockerHost {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("env key %q is not whitelisted for container classes", k), "key", k)
		}
		env = append(env, k+"="+v)
	}
	run := cfg.Run
	if run == nil {
		run = executil.Run
	}
	park := cfg.Park
	if park == nil {
		park = &MemoryPark{}
	}
	return &Provider{
		bin: cfg.Bin, registry: cfg.Registry, run: run, park: park,
		maxRedrive: maxRedrive, env: env, now: time.Now,
	}, nil
}

// spec resolves one app through the registry and resolves its external
// project name — the ONLY naming path into the engine. The default is the
// deterministic derivation (naming.go); a taken-over imported instance's
// recorded original name (Spec.ProjectOverride, naslo-q8s4p) replaces it.
// The override's VALUE comes only from the registry record (the apps row's
// compose_project) — no caller can name a project.记录存储读取失败原样
// 上抛(域 typed 词形带 cause,零引擎 spawn),绝不折成 NOT_FOUND。
func (p *Provider) spec(ctx context.Context, appID string) (Spec, string, error) {
	spec, ok, err := p.registry.Lookup(ctx, appID)
	if err != nil {
		return Spec{}, "", err
	}
	if !ok {
		return Spec{}, "", errs.E(errs.CodeNotFound,
			"no container app is registered for this id", "appID", appID)
	}
	if err := spec.Validate(); err != nil {
		return Spec{}, "", err
	}
	project := ProjectName(spec.AppID)
	if spec.ProjectOverride != "" {
		project = spec.ProjectOverride
	}
	return spec, project, nil
}

// psReadback runs the authoritative ps leg and decodes the engine's
// machine-readable listing. This is the read-back every success settles on
// (成功以读回复核,不以静默 stdout)。
func (p *Provider) psReadback(ctx context.Context, spec Spec, project string) ([]ServiceState, error) {
	res, err := p.run(ctx, ClassComposePs, PsArgs(spec.ComposeFile, project), p.env)
	if err != nil {
		return nil, err
	}
	if res.ExitCode != 0 {
		return nil, exitErrorOf(Leg{Command: CmdPs, Class: ClassComposePs}, res)
	}
	return parseServiceLines(res.Stdout)
}

// --- the domain face -------------------------------------------------------

// Up converges one registered application to its declared state (detached)
// and settles on the ps read-back: every listed service RUNNING. An empty
// listing proves nothing (the compose file is never parsed here) and lands
// on the honest unprovable arm.
func (p *Provider) Up(ctx context.Context, appID string) (Receipt[[]ServiceState], error) {
	spec, project, err := p.spec(ctx, appID)
	if err != nil {
		return Receipt[[]ServiceState]{Command: CmdUp, AppID: appID}, err
	}
	if err := p.engineGate(ctx); err != nil {
		return Receipt[[]ServiceState]{Command: CmdUp, AppID: appID}, err
	}
	r := p.settle(ctx, Leg{Command: CmdUp, AppID: appID, Project: project, Class: ClassComposeUp},
		UpArgs(spec.ComposeFile, project), p.env,
		func(ctx context.Context, _ executil.Result) ([]ServiceState, error) {
			// The up receipt is the READ-BACK, not the exit-0 stdout:
			// every listed service RUNNING and the listing non-empty
			// (naslo-xgko0)——an exit-0 `up` whose read-back carries an
			// exited/crash-looping service or proves nothing is NOT a
			// proven success; the leg flows to the existing
			// re-drive → ps adjudication → park arms.
			states, err := p.psReadback(ctx, spec, project)
			if err != nil {
				return nil, err
			}
			if len(states) == 0 {
				return nil, fmt.Errorf("the ps read-back listed no service for the project")
			}
			for _, s := range states {
				if s.State != "running" {
					return nil, fmt.Errorf("service %q is %q, not running", s.Service, s.State)
				}
			}
			return states, nil
		},
		func(ctx context.Context) ([]ServiceState, bool) {
			states, err := p.psReadback(ctx, spec, project)
			if err != nil || len(states) == 0 {
				return nil, false
			}
			for _, s := range states {
				if s.State != "running" {
					return nil, false
				}
			}
			return states, true
		})
	return r, r.Err
}

// Down removes one registered application. Idempotent: an already-absent
// project exits 0 and the read-back proves absence (the second down is a
// clean Known=true, never an error).
func (p *Provider) Down(ctx context.Context, appID string) (Receipt[[]ServiceState], error) {
	spec, project, err := p.spec(ctx, appID)
	if err != nil {
		return Receipt[[]ServiceState]{Command: CmdDown, AppID: appID}, err
	}
	if err := p.engineGate(ctx); err != nil {
		return Receipt[[]ServiceState]{Command: CmdDown, AppID: appID}, err
	}
	r := p.settle(ctx, Leg{Command: CmdDown, AppID: appID, Project: project, Class: ClassComposeDown},
		DownArgs(spec.ComposeFile, project), p.env,
		func(ctx context.Context, _ executil.Result) ([]ServiceState, error) {
			states, err := p.psReadback(ctx, spec, project)
			if err != nil {
				return nil, err
			}
			if len(states) != 0 {
				return nil, fmt.Errorf("%d container(s) still listed for the project after down", len(states))
			}
			return []ServiceState{}, nil
		},
		func(ctx context.Context) ([]ServiceState, bool) {
			states, err := p.psReadback(ctx, spec, project)
			if err != nil {
				return nil, false
			}
			return states, len(states) == 0
		})
	return r, r.Err
}

// Ps lists one application's observed service states.
func (p *Provider) Ps(ctx context.Context, appID string) (Receipt[[]ServiceState], error) {
	spec, project, err := p.spec(ctx, appID)
	if err != nil {
		return Receipt[[]ServiceState]{Command: CmdPs, AppID: appID}, err
	}
	if err := p.engineGate(ctx); err != nil {
		return Receipt[[]ServiceState]{Command: CmdPs, AppID: appID}, err
	}
	r := p.settle(ctx, Leg{Command: CmdPs, AppID: appID, Project: project, Class: ClassComposePs},
		PsArgs(spec.ComposeFile, project), p.env,
		func(_ context.Context, res executil.Result) ([]ServiceState, error) {
			return parseServiceLines(res.Stdout)
		},
		p.rerunAdjudicator([]ServiceState{}, func(res executil.Result) ([]ServiceState, error) {
			return parseServiceLines(res.Stdout)
		}, ClassComposePs, PsArgs(spec.ComposeFile, project)))
	return r, r.Err
}

// Logs reads a bounded log tail (1..10000 lines) of one application, all
// services or one named service. A truncated capture is an honest
// unprovable leg (bounded data plane), never a silently short tail.
func (p *Provider) Logs(ctx context.Context, appID, service string, tail int) (Receipt[string], error) {
	spec, project, err := p.spec(ctx, appID)
	if err != nil {
		return Receipt[string]{Command: CmdLogs, AppID: appID}, err
	}
	if !serviceRe.MatchString(service) && service != "" {
		return Receipt[string]{Command: CmdLogs, AppID: appID},
			errs.E(errs.CodeSchemaInvalid, "service name is outside the pinned grammar", "service", service)
	}
	if tail < 1 || tail > 10000 {
		return Receipt[string]{Command: CmdLogs, AppID: appID},
			errs.E(errs.CodeSchemaInvalid, "the log tail must be between 1 and 10000 lines")
	}
	// The gate sits AFTER the input bounds (invalid input never spawns,
	// even a probe) and before any lifecycle leg.
	if err := p.engineGate(ctx); err != nil {
		return Receipt[string]{Command: CmdLogs, AppID: appID}, err
	}
	args := LogsArgs(spec.ComposeFile, project, service, tail)
	r := p.settle(ctx, Leg{Command: CmdLogs, AppID: appID, Project: project, Class: ClassComposeLogs},
		args, p.env,
		func(_ context.Context, res executil.Result) (string, error) {
			if res.Truncated {
				return "", fmt.Errorf("log capture hit the class stdout limit: the tail is incomplete, not a whole read")
			}
			return string(res.Stdout), nil
		},
		p.rerunAdjudicator("", parseLogsStdout, ClassComposeLogs, args))
	return r, r.Err
}

// Pull refreshes one registered project's images per the compose file as
// it stands (naslo-vpve: the cross-version upgrade's first leg, run
// before the new declaration is placed). Same settle discipline as
// Upgrade's leg 1: a definite failure (registry unreachable, image
// unresolvable) settles Known=true with its ExitError and is never
// re-sent; an unobservable kill parks. The pull ACK is not the upgrade —
// the receipt says "the images are present", never "the app is version
// X".
func (p *Provider) Pull(ctx context.Context, appID string) (Receipt[[]ServiceState], error) {
	spec, project, err := p.spec(ctx, appID)
	if err != nil {
		return Receipt[[]ServiceState]{Command: CmdPull, AppID: appID}, err
	}
	if err := p.engineGate(ctx); err != nil {
		return Receipt[[]ServiceState]{Command: CmdPull, AppID: appID}, err
	}
	r := p.settle(ctx, Leg{Command: CmdPull, AppID: appID, Project: project, Class: ClassComposePull},
		PullArgs(spec.ComposeFile, project), p.env,
		func(_ context.Context, res executil.Result) ([]ServiceState, error) {
			if res.Truncated {
				return nil, fmt.Errorf("pull capture hit the class stdout limit: the output is incomplete")
			}
			return nil, nil
		},
		p.rerunAdjudicator(nil, func(res executil.Result) ([]ServiceState, error) {
			if res.Truncated {
				return nil, fmt.Errorf("pull capture hit the class stdout limit: the output is incomplete")
			}
			return nil, nil
		}, ClassComposePull, PullArgs(spec.ComposeFile, project)))
	return r, r.Err
}

// Upgrade is the user-triggered app update (architecture.md §7 逐字:
// "Generic App 更新由用户触发"): two settled legs —
//
//  1. compose pull --ignore-buildable: refresh every pullable service's
//     image per the compose file AS IT STANDS (外部修改生效,§7 保留原文件;
//     buildable services are the engine's own skip — 采证见 ClassComposePull).
//  2. compose up -d --pull missing (the Up converge): the engine recreates
//     the containers whose image the pull moved; the ps read-back proves
//     the settled state, never the pull's stdout.
//
// Settlement is the receipt three-value contract on the CONVERGE leg: the
// Observed services are the read-back after up (the receipt claims "the
// project converged under the current images", never "the image is now
// version X" — §7 "不能只换旧镜像宣称回滚成功": no rollback is promised
// or performed here; data dirs and volumes are untouched by both legs).
//
// 重试纪律(破坏性面的边界): a DEFINITE failure (pull exits non-zero —
// registry unreachable, image unresolvable; up exits non-zero) settles
// Known=true with its ExitError and is NEVER re-sent — re-driving a
// decided failure is a blind retry (lessons 原则 6). The settle 重驱 arm
// fires only on UNOBSERVABLE kills (timeout/cancel/external kill), where
// the same idempotent re-send absorbs the interrupted leg — pull and up
// are both converging, so the arm stays bounded and honest. A pull failure
// short-circuits: the converge leg never runs on an unestablished
// precondition, and the project is left exactly as it stood.
func (p *Provider) Upgrade(ctx context.Context, appID string) (Receipt[[]ServiceState], error) {
	spec, project, err := p.spec(ctx, appID)
	if err != nil {
		return Receipt[[]ServiceState]{Command: CmdUpgrade, AppID: appID}, err
	}
	if err := p.engineGate(ctx); err != nil {
		return Receipt[[]ServiceState]{Command: CmdUpgrade, AppID: appID}, err
	}
	// Leg 1 — pull. The receipt's Observed is irrelevant (the converge
	// read-back is the authority); only its settlement facts matter. A
	// definite failure or unprovable pull is returned verbatim.
	pull := p.settle(ctx, Leg{Command: CmdUpgrade, AppID: appID, Project: project, Class: ClassComposePull},
		PullArgs(spec.ComposeFile, project), p.env,
		func(_ context.Context, res executil.Result) (string, error) {
			if res.Truncated {
				return "", fmt.Errorf("pull capture hit the class stdout limit: the output is incomplete")
			}
			return "", nil
		},
		p.rerunAdjudicator("", func(res executil.Result) (string, error) {
			if res.Truncated {
				return "", fmt.Errorf("pull capture hit the class stdout limit: the output is incomplete")
			}
			return "", nil
		}, ClassComposePull, PullArgs(spec.ComposeFile, project)))
	if !pull.Known || pull.Err != nil {
		out := Receipt[[]ServiceState]{Command: CmdUpgrade, AppID: appID,
			Known: pull.Known, Err: pull.Err,
			Redriven: pull.Redriven, Adjudicated: pull.Adjudicated, Parked: pull.Parked}
		return out, out.Err
	}
	// Leg 2 — converge (the Up shape under the upgrade leg name): success
	// settles on the ps read-back, all services RUNNING.
	r := p.settle(ctx, Leg{Command: CmdUpgrade, AppID: appID, Project: project, Class: ClassComposeUp},
		UpArgs(spec.ComposeFile, project), p.env,
		func(ctx context.Context, _ executil.Result) ([]ServiceState, error) {
			return p.psReadback(ctx, spec, project)
		},
		func(ctx context.Context) ([]ServiceState, bool) {
			states, err := p.psReadback(ctx, spec, project)
			if err != nil || len(states) == 0 {
				return nil, false
			}
			for _, s := range states {
				if s.State != "running" {
					return nil, false
				}
			}
			return states, true
		})
	r.Redriven += pull.Redriven
	if pull.Adjudicated {
		r.Adjudicated = true
	}
	if pull.Parked {
		r.Parked = true
	}
	return r, r.Err
}

// Health presents each service's health exactly as the engine declares it:
// the authoritative face is docker inspect's Health.Status — a service with
// NO HEALTHCHECK answers "none" (honest, 不折算 healthy, 不发明
// "unknown-healthy"); a declared probe reports healthy/unhealthy/starting.
// A container whose health cannot be read back settles Known=false and
// parks — the provider fabricates no status for the unreadable.
func (p *Provider) Health(ctx context.Context, appID string) (Receipt[[]ServiceHealth], error) {
	spec, project, err := p.spec(ctx, appID)
	if err != nil {
		return Receipt[[]ServiceHealth]{Command: CmdHealth, AppID: appID}, err
	}
	if err := p.engineGate(ctx); err != nil {
		return Receipt[[]ServiceHealth]{Command: CmdHealth, AppID: appID}, err
	}
	// The enumeration leg is itself a settle leg: unobservable enumerations
	// re-drive, adjudicate and PARK (不静默丢弃) exactly like any other —
	// no container names are trustworthy without a proven listing.
	psArgs := PsArgs(spec.ComposeFile, project)
	er := p.settle(ctx, Leg{Command: CmdHealth, AppID: appID, Project: project, Class: ClassComposePs},
		psArgs, p.env,
		func(_ context.Context, res executil.Result) ([]ServiceState, error) {
			return parseServiceLines(res.Stdout)
		},
		p.rerunAdjudicator[[]ServiceState](nil, parsePSResult, ClassComposePs, psArgs))
	states := er.Observed
	if !er.Known {
		return Receipt[[]ServiceHealth]{Command: CmdHealth, AppID: appID,
				Known: false, Parked: er.Parked, Redriven: er.Redriven},
			RuntimeUnavailable(fmt.Sprintf("container health for app %q: the service enumeration is unobservable (the ps re-read never answered)", appID))
	}
	out := make([]ServiceHealth, 0, len(states))
	r := Receipt[[]ServiceHealth]{Command: CmdHealth, AppID: appID, Redriven: er.Redriven, Adjudicated: er.Adjudicated}
	known := true
	for _, st := range states {
		args := InspectHealthArgs(st.Container)
		ir := p.settle(ctx, Leg{Command: CmdHealth, AppID: appID, Project: project, Class: ClassInspectHealth},
			args, p.env,
			func(_ context.Context, res executil.Result) (string, error) {
				return parseHealthStatus(res.Stdout)
			},
			p.rerunAdjudicator(HealthNone, func(res executil.Result) (string, error) {
				return parseHealthStatus(res.Stdout)
			}, ClassInspectHealth, args))
		h := ServiceHealth{Service: st.Service, Container: st.Container}
		if ir.Known {
			h.Health = ir.Observed
			r.Redriven += ir.Redriven
			if ir.Adjudicated {
				r.Adjudicated = true
			}
		} else {
			known = false
			r.Parked = true
			r.Redriven += ir.Redriven
			if r.Err == nil {
				r.Err = ir.Err
			}
		}
		out = append(out, h)
	}
	r.Known = known
	r.Observed = out
	return r, r.Err
}

// rerunAdjudicator builds the Observe arm for a READ leg (ps/logs/inspect):
// the authority is the same idempotent read re-run through the same seam.
func (p *Provider) rerunAdjudicator[T any](zero T, parse func(executil.Result) (T, error),
	class string, args []string) AdjudicateFunc[T] {
	return func(ctx context.Context) (T, bool) {
		res, err := p.run(ctx, class, args, p.env)
		if err != nil || res.ExitCode != 0 {
			return zero, false
		}
		v, perr := parse(res)
		if perr != nil {
			return zero, false
		}
		return v, true
	}
}

// --- engine output parsers (the only parse faces) -------------------------

// parseServiceLines decodes the engine's newline-delimited JSON ps output.
// An empty stdout is an empty listing (a project with no containers — the
// honest fact "absent", not a parse failure).
// parsePSResult adapts the ps JSON decoder to the settle parse/adjudicate
// shape (stdout in, observed service states out).
func parsePSResult(res executil.Result) ([]ServiceState, error) {
	return parseServiceLines(res.Stdout)
}

// parseServiceLines decodes the engine's newline-delimited JSON ps output.
// An empty stdout is an empty listing (a project with no containers — the
// honest fact "absent", not a parse failure).
//
// 引擎方言登记(naslo-d1a 项15):本解析面钉的是 NDJSON 行流方言——
// `docker compose ps --format json` 每行一个 JSON 对象、无数组包裹。实证
// (2026-10-05,本机 docker + Docker Compose version 5.0.2,字节级采证):
// 空项目输出 0 字节(数组方言会打 `[]`),运行中项目输出每行一个 JSON
// 对象。若未来引擎版本漂移为 JSON 数组方言,逐行 unmarshal 会整体失败 →
// parse 错误 → settle 的诚实不可证臂(重驱/裁决/park),可用性受损而非
// 完整性受损(不会把数组误读成零服务)。升级 compose 引擎前必须重采此证。
func parseServiceLines(stdout []byte) ([]ServiceState, error) {
	var out []ServiceState
	sc := bufio.NewScanner(strings.NewReader(string(stdout)))
	sc.Buffer(make([]byte, 0, 64<<10), 4<<20)
	for sc.Scan() {
		line := strings.TrimSpace(sc.Text())
		if line == "" {
			continue
		}
		var s ServiceState
		if err := json.Unmarshal([]byte(line), &s); err != nil {
			return nil, fmt.Errorf("ps line %q is not engine JSON: %w", truncate(line), err)
		}
		if s.Service == "" || s.Container == "" {
			return nil, fmt.Errorf("ps entry %q lacks the service/container identity", truncate(line))
		}
		out = append(out, s)
	}
	if err := sc.Err(); err != nil {
		return nil, fmt.Errorf("ps output unreadable: %w", err)
	}
	return out, nil
}

// parseLogsStdout is the logs leg's parse (shared by the attempt arm and
// the rerun adjudicator): a truncated capture never settles Known=true.
func parseLogsStdout(res executil.Result) (string, error) {
	if res.Truncated {
		return "", fmt.Errorf("log capture hit the class stdout limit: the tail is incomplete, not a whole read")
	}
	return string(res.Stdout), nil
}

// parseHealthStatus maps one `docker inspect --format {{json .State.Health}}`
// answer to the honest health fact:
//
//	"null"                      → HealthNone  (no HEALTHCHECK declared)
//	{"Status":"healthy|..."}    → that status verbatim
//	anything else               → error (unprovable; settle parks the leg)
func parseHealthStatus(stdout []byte) (string, error) {
	s := strings.TrimSpace(string(stdout))
	if s == "null" {
		return HealthNone, nil
	}
	var h struct {
		Status string `json:"Status"`
	}
	if err := json.Unmarshal([]byte(s), &h); err != nil {
		return "", fmt.Errorf("health output %q is not the engine health JSON: %w", truncate(s), err)
	}
	switch h.Status {
	case HealthHealthy, HealthUnhealthy, HealthStarting:
		return h.Status, nil
	default:
		return "", fmt.Errorf("health status %q is outside the engine vocabulary", h.Status)
	}
}

func truncate(s string) string {
	if len(s) > 120 {
		return s[:120] + "…"
	}
	return s
}

// The apps 域 consumes this provider through its OWN consumer-side seam
// (internal/domain/apps.Runtime, naslo-6xx.2) — the interface lives with
// its consumer, so no provider-side Compose interface is declared here
// (naslo-d1a 项17: the unused one had zero consumers and was removed).
