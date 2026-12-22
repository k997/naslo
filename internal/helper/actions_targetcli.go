package helper

// LIO (targetcli) configfs action family (naslo-ndrn). The wire surface is
// closed: IQNs, LUN ids, backstore names and backing references are typed
// fields; configfs paths are derived from the startup-pinned root. Every
// mutation follows the kernel recipe pinned by strace on the nas-block VM
// golden (targetcli 2.1.53, kernel 6.12.107+deb13-amd64 — see
// internal/providers/targetcli/testdata/) and is followed by an explicit
// `targetcli saveconfig` snapshot plus a fresh configfs + snapshot read.
// configfs itself is volatile; boot restore still requires the upstream
// rtslib-fb-targetctl.service (enabled on the golden) to be installed and
// enabled. The helper never parses targetcli stdout: the snapshot is opaque
// bytes and all read-back is direct configfs observation.

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"net/netip"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"sync"
	"syscall"
	"time"

	"naslo/internal/errs"
)

const (
	ActionTargetcliProbe           = "targetcli.probe"
	ActionTargetcliPortProbe       = "targetcli.port.probe"
	ActionTargetcliTargetCreate    = "targetcli.target.create"
	ActionTargetcliTargetDestroy   = "targetcli.target.destroy"
	ActionTargetcliTargetObserve   = "targetcli.target.observe"
	ActionTargetcliLunMap          = "targetcli.lun.map"
	ActionTargetcliLunUnmap        = "targetcli.lun.unmap"
	ActionTargetcliInitiatorGrant  = "targetcli.initiator.grant"
	ActionTargetcliInitiatorRevoke = "targetcli.initiator.revoke"
	ActionTargetcliConfigSave      = "targetcli.config.save"
	ActionTargetcliConfigInspect   = "targetcli.config.inspect"
)

const (
	DefaultTargetcliConfigFSRoot = "/sys/kernel/config/target"
	DefaultTargetcliConfigPath   = "/etc/rtslib-fb-target/saveconfig.json"
	// TargetcliISCSIPort 是域层钉扎的 iSCSI 监听端口（blockshare.PortISCSI
	// 同值；helper 自持常量，避免 import 域）。
	TargetcliISCSIPort = 3260
	// targetcliMaxLUN 是 LIO TPG 的 LUN id 上限（0..16383，rtslib 同款词表；
	// 与 nvmet 的 nsid 1..2^32-1 不同：iSCSI LUN 0 合法）。
	targetcliMaxLUN = 16383
	// targetcliBackstoreMaxLen 是 helper 受控 backstore 名的字节上限。
	targetcliBackstoreMaxLen = 64
	targetcliTimeout         = 45 * time.Second
	// targetcliTPG 是每个 target 的缺省 TPG 目录名（kernel 不自动建 TPG，
	// rtslib 显式 mkdir tpgt_1——strace 钉死）。
	targetcliTPG = "tpgt_1"
)

const (
	ReasonTargetcliUnavailable      = "TARGETCLI_CONFIGFS_UNAVAILABLE"
	ReasonTargetcliPortOccupied     = "TARGETCLI_PORT_OCCUPIED"
	ReasonTargetcliBackingOccupied  = "TARGETCLI_BACKING_OCCUPIED"
	ReasonTargetcliConfigUnverified = "TARGETCLI_CONFIG_UNVERIFIED"
	ReasonTargetcliObjectInvalid    = "TARGETCLI_OBJECT_INVALID"
)

// TargetcliTools contains deployment-pinned paths and listener identity.
// DeviceRoots is an explicit helper allowlist; no wire payload may widen it.
type TargetcliTools struct {
	ConfigFSRoot    string
	DeviceRoots     []string
	TargetcliTool   string
	PersistencePath string
	Address         string
}

type TargetcliEmptyPayload struct{}

type TargetcliIQNPayload struct {
	IQN string `json:"iqn"`
}

type TargetcliLunPayload struct {
	IQN     string `json:"iqn"`
	LUN     uint32 `json:"lun"`
	Backing string `json:"backing"`
	Kind    string `json:"kind"`
	// Name 是受控 backstore 名（provider 从卷身份确定性派生，必须落在
	// naslo- 前缀的安全 token 词表内）。
	Name string `json:"name"`
}

type TargetcliInitiatorPayload struct {
	IQN       string `json:"iqn"`
	Initiator string `json:"initiator"`
}

type TargetcliProbeResult struct {
	Available       bool   `json:"available"`
	Address         string `json:"address"`
	Port            int    `json:"port"`
	Persistence     string `json:"persistence"`
	PersistencePath string `json:"persistencePath"`
	Detail          string `json:"detail"`
}

type TargetcliPortProbeResult struct {
	Available bool   `json:"available"`
	Occupied  bool   `json:"occupied"`
	Detail    string `json:"detail,omitempty"`
}

type TargetcliLUNFact struct {
	LUN     uint32 `json:"lun"`
	Backing string `json:"backing"`
}

type TargetcliTargetFacts struct {
	IQN     string             `json:"iqn"`
	Present bool               `json:"present"`
	LUNs    []TargetcliLUNFact `json:"luns,omitempty"`
	ACLs    []string           `json:"acls,omitempty"`
}

type TargetcliConfigStatus struct {
	Present bool   `json:"present"`
	Bytes   int    `json:"bytes"`
	SHA256  string `json:"sha256,omitempty"`
}

// targetcliSequenceMu serializes a configfs mutation with its targetcli
// snapshot within this helper process. The helper itself is single-instance;
// external targetcli/configfs writers remain an observable drift source.
var targetcliSequenceMu sync.Mutex

var (
	targetcliLUNDirPattern = regexp.MustCompile(`^lun_(\d+)$`)
	targetcliHBAPattern    = regexp.MustCompile(`^([a-z]+)_(\d+)$`)
)

// RegisterTargetcliFamily registers the closed LIO configfs action family. If
// targetcli is absent, no action is exposed: runtime-only configfs writes
// would be lost on restart. Configfs/module absence is reported at action time
// so the helper can start before the kernel target module is loaded.
func (r *Registry) RegisterTargetcliFamily(tools TargetcliTools) ([]string, error) {
	root := tools.ConfigFSRoot
	if root == "" {
		root = DefaultTargetcliConfigFSRoot
	}
	if !filepath.IsAbs(root) {
		return nil, errsConfig(fmt.Sprintf("targetcli configfs root %q must be absolute", root))
	}
	root = filepath.Clean(root)
	if len(tools.DeviceRoots) == 0 {
		return nil, errsConfig("targetcli needs at least one explicit backing device root")
	}
	roots := make([]string, 0, len(tools.DeviceRoots))
	for _, item := range tools.DeviceRoots {
		if !filepath.IsAbs(item) {
			return nil, errsConfig(fmt.Sprintf("targetcli device root %q must be absolute", item))
		}
		roots = append(roots, filepath.Clean(item))
	}
	if tools.Address == "" {
		tools.Address = "0.0.0.0"
	}
	addr, err := netip.ParseAddr(tools.Address)
	if err != nil || !addr.Is4() {
		return nil, errsConfig("targetcli portal address must be an IPv4 literal")
	}
	tools.Address = addr.String()
	if tools.PersistencePath == "" {
		tools.PersistencePath = DefaultTargetcliConfigPath
	}
	if !filepath.IsAbs(tools.PersistencePath) || filepath.Base(tools.PersistencePath) != "saveconfig.json" {
		return nil, errsConfig("targetcli persistence path must be an absolute saveconfig.json path")
	}
	tools.PersistencePath = filepath.Clean(tools.PersistencePath)
	cli, err := resolveTool(tools.TargetcliTool)
	if err != nil {
		return nil, err
	}
	if cli == "" {
		return nil, nil
	}
	register(r, TypedSpec[TargetcliEmptyPayload]{
		Name:     ActionTargetcliProbe,
		Validate: func(*TargetcliEmptyPayload) error { return nil },
		Plan: func(*TargetcliEmptyPayload) (effect, error) {
			return effect{direct: func(context.Context) (any, error) {
				if err := checkTargetcliRoot(root); err != nil {
					return TargetcliProbeResult{Available: false, Address: tools.Address,
						Port: TargetcliISCSIPort, Persistence: "snapshot-only",
						PersistencePath: tools.PersistencePath, Detail: err.Error()}, nil
				}
				return TargetcliProbeResult{Available: true, Address: tools.Address,
					Port: TargetcliISCSIPort, Persistence: "snapshot-only",
					PersistencePath: tools.PersistencePath,
					Detail:          "configfs changes persist only via explicit targetcli saveconfig; boot restore requires the upstream rtslib-fb-targetctl.service to be installed and enabled"}, nil
			}}, nil
		},
	})
	register(r, TypedSpec[TargetcliEmptyPayload]{
		Name: ActionTargetcliPortProbe,
		Plan: func(*TargetcliEmptyPayload) (effect, error) {
			return effect{direct: func(context.Context) (any, error) {
				targetcliSequenceMu.Lock()
				defer targetcliSequenceMu.Unlock()
				return probeTargetcliPort(root, tools.Address)
			}}, nil
		},
	})
	register(r, TypedSpec[TargetcliIQNPayload]{
		Name:     ActionTargetcliTargetCreate,
		Validate: func(p *TargetcliIQNPayload) error { return validateTargetcliIQN(p.IQN) },
		Plan: func(p *TargetcliIQNPayload) (effect, error) {
			return targetcliMutation(cli, tools.PersistencePath, func() (TargetcliTargetFacts, sequenceOutcome, error) {
				if err := checkTargetcliRoot(root); err != nil {
					return TargetcliTargetFacts{}, sequenceOutcome{}, err
				}
				return createTargetcliTarget(root, tools.Address, tools.PersistencePath, p.IQN)
			}, func() (TargetcliTargetFacts, error) { return observeTargetcliTargetUnlocked(root, p.IQN) },
				func(f TargetcliTargetFacts) bool { return f.Present })
		},
	})
	register(r, TypedSpec[TargetcliIQNPayload]{
		Name:     ActionTargetcliTargetDestroy,
		Validate: func(p *TargetcliIQNPayload) error { return validateTargetcliIQN(p.IQN) },
		Plan: func(p *TargetcliIQNPayload) (effect, error) {
			return targetcliMutation(cli, tools.PersistencePath, func() (TargetcliTargetFacts, sequenceOutcome, error) {
				if err := checkTargetcliRoot(root); err != nil {
					return TargetcliTargetFacts{}, sequenceOutcome{}, err
				}
				return destroyTargetcliTarget(root, tools.PersistencePath, p.IQN)
			}, func() (TargetcliTargetFacts, error) { return observeTargetcliTargetUnlocked(root, p.IQN) },
				func(f TargetcliTargetFacts) bool { return !f.Present })
		},
	})
	register(r, TypedSpec[TargetcliIQNPayload]{
		Name:     ActionTargetcliTargetObserve,
		Validate: func(p *TargetcliIQNPayload) error { return validateTargetcliIQN(p.IQN) },
		Plan: func(p *TargetcliIQNPayload) (effect, error) {
			return effect{direct: func(context.Context) (any, error) {
				return observeTargetcliTarget(root, p.IQN)
			}}, nil
		},
	})
	register(r, TypedSpec[TargetcliLunPayload]{
		Name: ActionTargetcliLunMap,
		Validate: func(p *TargetcliLunPayload) error {
			if err := validateTargetcliIQN(p.IQN); err != nil {
				return err
			}
			if p.LUN > targetcliMaxLUN {
				return gateRefuse(ReasonTargetcliObjectInvalid, "targetcli LUN id %d is outside the LIO range 0..%d", p.LUN, targetcliMaxLUN)
			}
			if p.Kind != "block-device" && p.Kind != "file" {
				return gateRefuse(ReasonTargetcliObjectInvalid, "targetcli backing kind %q is outside the closed vocabulary", p.Kind)
			}
			if err := validateTargetcliBackstoreName(p.Name); err != nil {
				return err
			}
			return validateMountPath(p.Backing, "backing")
		},
		Gates: []func(*TargetcliLunPayload) error{func(p *TargetcliLunPayload) error {
			return gateTargetcliBacking(roots, p.Backing, p.Kind)
		}},
		Plan: func(p *TargetcliLunPayload) (effect, error) {
			return targetcliMutation(cli, tools.PersistencePath, func() (TargetcliTargetFacts, sequenceOutcome, error) {
				if err := checkTargetcliRoot(root); err != nil {
					return TargetcliTargetFacts{}, sequenceOutcome{}, err
				}
				return mapTargetcliLun(root, tools.Address, tools.PersistencePath, p.IQN, p.LUN, p.Name, p.Backing, p.Kind)
			}, func() (TargetcliTargetFacts, error) { return observeTargetcliTargetUnlocked(root, p.IQN) },
				func(f TargetcliTargetFacts) bool { return targetcliFactsHaveLUN(f, p.LUN, p.Backing) })
		},
	})
	register(r, TypedSpec[TargetcliLunPayload]{
		Name: ActionTargetcliLunUnmap,
		Validate: func(p *TargetcliLunPayload) error {
			if err := validateTargetcliIQN(p.IQN); err != nil {
				return err
			}
			if p.LUN > targetcliMaxLUN {
				return gateRefuse(ReasonTargetcliObjectInvalid, "targetcli LUN id %d is outside the LIO range 0..%d", p.LUN, targetcliMaxLUN)
			}
			if p.Backing != "" || p.Kind != "" || p.Name != "" {
				return gateRefuse(ReasonTargetcliObjectInvalid, "targetcli lun unmap accepts only iqn and lun")
			}
			return nil
		},
		Plan: func(p *TargetcliLunPayload) (effect, error) {
			return targetcliMutation(cli, tools.PersistencePath, func() (TargetcliTargetFacts, sequenceOutcome, error) {
				if err := checkTargetcliRoot(root); err != nil {
					return TargetcliTargetFacts{}, sequenceOutcome{}, err
				}
				return unmapTargetcliLun(root, tools.PersistencePath, p.IQN, p.LUN)
			}, func() (TargetcliTargetFacts, error) { return observeTargetcliTargetUnlocked(root, p.IQN) },
				func(f TargetcliTargetFacts) bool { return !targetcliFactsHaveLUNID(f, p.LUN) })
		},
	})
	register(r, TypedSpec[TargetcliInitiatorPayload]{
		Name: ActionTargetcliInitiatorGrant,
		Validate: func(p *TargetcliInitiatorPayload) error {
			if err := validateTargetcliIQN(p.IQN); err != nil {
				return err
			}
			return validateTargetcliIQN(p.Initiator)
		},
		Plan: func(p *TargetcliInitiatorPayload) (effect, error) {
			return targetcliMutation(cli, tools.PersistencePath, func() (TargetcliTargetFacts, sequenceOutcome, error) {
				if err := checkTargetcliRoot(root); err != nil {
					return TargetcliTargetFacts{}, sequenceOutcome{}, err
				}
				return grantTargetcliInitiator(root, tools.PersistencePath, p.IQN, p.Initiator)
			}, func() (TargetcliTargetFacts, error) { return observeTargetcliTargetUnlocked(root, p.IQN) },
				func(f TargetcliTargetFacts) bool { return targetcliFactsHaveACL(f, p.Initiator) })
		},
	})
	register(r, TypedSpec[TargetcliInitiatorPayload]{
		Name: ActionTargetcliInitiatorRevoke,
		Validate: func(p *TargetcliInitiatorPayload) error {
			if err := validateTargetcliIQN(p.IQN); err != nil {
				return err
			}
			if p.Initiator == "" {
				return gateRefuse(ReasonTargetcliObjectInvalid, "initiator IQN is required")
			}
			return validateTargetcliIQN(p.Initiator)
		},
		Plan: func(p *TargetcliInitiatorPayload) (effect, error) {
			return targetcliMutation(cli, tools.PersistencePath, func() (TargetcliTargetFacts, sequenceOutcome, error) {
				if err := checkTargetcliRoot(root); err != nil {
					return TargetcliTargetFacts{}, sequenceOutcome{}, err
				}
				return revokeTargetcliInitiator(root, tools.PersistencePath, p.IQN, p.Initiator)
			}, func() (TargetcliTargetFacts, error) { return observeTargetcliTargetUnlocked(root, p.IQN) },
				func(f TargetcliTargetFacts) bool { return !targetcliFactsHaveACL(f, p.Initiator) })
		},
	})
	// targetcli.config.save：显式持久化当前 kernel 态（无 kernel 变更，
	// 仅快照 + 文件读回——独立保存可以与既有快照逐字节相同）。
	register(r, TypedSpec[TargetcliEmptyPayload]{
		Name: ActionTargetcliConfigSave,
		Plan: func(*TargetcliEmptyPayload) (effect, error) {
			return targetcliSaveSequence(cli, tools.PersistencePath)
		},
	})
	register(r, TypedSpec[TargetcliEmptyPayload]{
		Name: ActionTargetcliConfigInspect,
		Plan: func(*TargetcliEmptyPayload) (effect, error) {
			return effect{direct: func(context.Context) (any, error) {
				targetcliSequenceMu.Lock()
				defer targetcliSequenceMu.Unlock()
				return inspectTargetcliConfig(tools.PersistencePath)
			}}, nil
		},
	})
	return []string{ActionTargetcliProbe, ActionTargetcliPortProbe, ActionTargetcliTargetCreate,
		ActionTargetcliTargetDestroy, ActionTargetcliTargetObserve, ActionTargetcliLunMap,
		ActionTargetcliLunUnmap, ActionTargetcliInitiatorGrant, ActionTargetcliInitiatorRevoke,
		ActionTargetcliConfigSave, ActionTargetcliConfigInspect}, nil
}

// targetcliMutation couples one direct, allowlisted LIO configfs mutation to
// the pinned `targetcli saveconfig` snapshot and a fresh configfs + snapshot
// read-back. A successful save exit is never accepted as proof: Verify must
// read the kernel state and the saved file back before the action succeeds.
func targetcliMutation(cli, persistencePath string,
	apply func() (TargetcliTargetFacts, sequenceOutcome, error),
	observe func() (TargetcliTargetFacts, error),
	want func(TargetcliTargetFacts) bool,
) (effect, error) {
	return effect{sequence: &sequenceEffect{
		Lock: &targetcliSequenceMu,
		Apply: func(context.Context) (any, error) {
			_, outcome, err := apply()
			if err != nil {
				// 效应已落 / 零效应拒绝：outcome 原样交出，由 execute 按
				// Landed 判定是否仍要重写快照（naslo-y1ndq）。
				return outcome, err
			}
			return outcome, nil
		},
		Persist: &spawnEffect{Tool: cli, Args: []string{"saveconfig", persistencePath}, Timeout: targetcliTimeout},
		Verify: func(_ context.Context, applied any) (any, error) {
			outcome, ok := applied.(sequenceOutcome)
			if !ok {
				return nil, errs.E(errs.CodeInternal, "targetcli sequence lost its apply facts")
			}
			facts, err := observe()
			if err != nil {
				return nil, err
			}
			if !want(facts) {
				return nil, fmt.Errorf("kernel read-back did not match the requested LIO state")
			}
			status, err := inspectTargetcliConfig(persistencePath)
			if err != nil {
				return nil, err
			}
			// 收敛路径（内核已是目标态）不要求快照字节变化；其余变更必须
			// 证明快照动了。
			if !status.Present || status.Bytes == 0 || status.SHA256 == "" ||
				(!outcome.Converged && status.SHA256 == outcome.Digest) {
				return nil, fmt.Errorf("targetcli snapshot read-back is missing or unchanged")
			}
			return facts, nil
		},
	}}, nil
}

// targetcliSaveSequence is the standalone save action: no kernel mutation, so
// unlike targetcliMutation the snapshot digest is allowed to stay identical —
// the proof is a readable, non-empty snapshot file after the pinned save
// command reported success.
func targetcliSaveSequence(cli, persistencePath string) (effect, error) {
	return effect{sequence: &sequenceEffect{
		Lock:    &targetcliSequenceMu,
		Topic:   "LIO configfs",
		Apply:   func(context.Context) (any, error) { return struct{}{}, nil },
		Persist: &spawnEffect{Tool: cli, Args: []string{"saveconfig", persistencePath}, Timeout: targetcliTimeout},
		Verify: func(context.Context, any) (any, error) {
			status, err := inspectTargetcliConfig(persistencePath)
			if err != nil {
				return nil, err
			}
			if !status.Present || status.Bytes == 0 || status.SHA256 == "" {
				return nil, fmt.Errorf("targetcli saveconfig produced no readable snapshot")
			}
			return status, nil
		},
	}}, nil
}

func validateTargetcliIQN(iqn string) error {
	if len(iqn) < 8 || len(iqn) > 223 || !strings.HasPrefix(iqn, "iqn.") {
		return gateRefuse(ReasonTargetcliObjectInvalid, "IQN is not a safe configfs path token")
	}
	for i := 0; i < len(iqn); i++ {
		c := iqn[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			continue
		}
		switch c {
		case '.', ':', '+', '-':
		default:
			return gateRefuse(ReasonTargetcliObjectInvalid, "IQN contains a character outside the safe configfs token alphabet")
		}
	}
	return nil
}

// validateTargetcliBackstoreName pins helper-created backstore names to the
// naslo- prefixed safe token alphabet so a wire payload can neither collide
// with foreign storage objects nor traverse configfs paths.
func validateTargetcliBackstoreName(name string) error {
	if len(name) == 0 || len(name) > targetcliBackstoreMaxLen || !strings.HasPrefix(name, "naslo-") {
		return gateRefuse(ReasonTargetcliObjectInvalid, "backstore name must be a naslo- prefixed token of at most %d bytes", targetcliBackstoreMaxLen)
	}
	for i := 0; i < len(name); i++ {
		c := name[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			continue
		}
		switch c {
		case '-', '_', '.':
		default:
			return gateRefuse(ReasonTargetcliObjectInvalid, "backstore name contains a character outside the safe configfs token alphabet")
		}
	}
	return nil
}

func checkTargetcliRoot(root string) error {
	if err := checkNoSymlinkPath(root, true); err != nil {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("targetcli configfs root %q is not a safe directory: %v", root, err),
			"reason", ReasonTargetcliUnavailable, "path", root)
	}
	if fsType, err := statfsType(root); err != nil || fsType != configfsMagic {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("targetcli root %q is not mounted from configfs", root),
			"reason", ReasonTargetcliUnavailable, "path", root)
	}
	for _, name := range []string{"core", "iscsi"} {
		path := filepath.Join(root, name)
		st, err := os.Lstat(path)
		if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("LIO configfs object %q is unavailable; load target_core_mod and iscsi_target_mod and mount configfs before using this provider", name),
				"reason", ReasonTargetcliUnavailable, "path", path)
		}
	}
	return nil
}

func probeTargetcliPort(root, address string) (TargetcliPortProbeResult, error) {
	if err := checkTargetcliRoot(root); err != nil {
		return TargetcliPortProbeResult{Available: false}, err
	}
	occupied, detail, err := targetcliPortOccupied(root, address)
	if err != nil {
		return TargetcliPortProbeResult{Available: false}, err
	}
	return TargetcliPortProbeResult{Available: true, Occupied: occupied, Detail: detail}, nil
}

// targetcliPortOccupied mirrors the nvmet port probe with the LIO reality
// (pinned on the golden): configfs portals are refcounted across the whole
// fabric — two targets share one 0.0.0.0:3260 np and one listening socket —
// so an exact addr:port np means "free (shared)", a same-port
// different-address np is a conflict (0.0.0.0 and a specific IP are mutually
// exclusive, kernel EINVAL), and any foreign socket is decided from the
// kernel listen tables (naslo-4y00: no temporary bind — the probe must not
// occupy 3260 itself nor race Listen→close→mkdir).
func targetcliPortOccupied(root, address string) (bool, string, error) {
	own := address + ":" + strconv.Itoa(TargetcliISCSIPort)
	entries, err := targetcliPortalEntries(root)
	if err != nil {
		return false, "", err
	}
	ownFound := false
	for _, entry := range entries {
		if entry.name == own {
			ownFound = true
			continue
		}
		if entry.port == TargetcliISCSIPort {
			return true, fmt.Sprintf("configfs portal %s already uses TCP service %d", entry.name, TargetcliISCSIPort), nil
		}
	}
	if ownFound {
		return false, "the configured portal already serves this address (fabric portals are refcounted)", nil
	}
	return tcpPortListenConflict(address, TargetcliISCSIPort)
}

type targetcliPortalEntry struct {
	name string
	port int
}

// targetcliPortalEntries reads every iscsi/*/tpgt_*/np entry name in the
// pinned "<ipv4>:<port>" word form; anything else is an uncertain drift.
func targetcliPortalEntries(root string) ([]targetcliPortalEntry, error) {
	iscsi := filepath.Join(root, "iscsi")
	targets, err := os.ReadDir(iscsi)
	if err != nil {
		return nil, targetcliReadError(iscsi, err)
	}
	var entries []targetcliPortalEntry
	for _, target := range targets {
		// iscsi fabric 层还钉着 cpus_allowed_list / discovery_auth / lio_version
		// 等属性条目（实测空态词形）；只有目录是 target。
		if !target.IsDir() || target.Type()&fs.ModeSymlink != 0 {
			continue
		}
		tpg := filepath.Join(iscsi, target.Name(), targetcliTPG, "np")
		portals, err := os.ReadDir(tpg)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, targetcliReadError(tpg, err)
		}
		for _, portal := range portals {
			ip, portText, found := strings.Cut(portal.Name(), ":")
			if !found {
				return nil, targetcliUncertain("configfs portal entry %q is outside the <ipv4>:<port> word form", portal.Name())
			}
			port, parseErr := strconv.Atoi(portText)
			addr, addrErr := netip.ParseAddr(ip)
			if parseErr != nil || addrErr != nil || !addr.Is4() || port < 1 || port > 65535 {
				return nil, targetcliUncertain("configfs portal entry %q is outside the <ipv4>:<port> word form", portal.Name())
			}
			entries = append(entries, targetcliPortalEntry{name: portal.Name(), port: port})
		}
	}
	return entries, nil
}

func createTargetcliTarget(root, address, persistencePath, iqn string) (TargetcliTargetFacts, sequenceOutcome, error) {
	targetPath := filepath.Join(root, "iscsi", iqn)
	if _, err := os.Lstat(targetPath); err == nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeAlreadyExists, "LIO target already exists", "iqn", iqn)
	} else if !errors.Is(err, os.ErrNotExist) {
		return TargetcliTargetFacts{}, sequenceOutcome{}, targetcliReadError(iqn, err)
	}
	occupied, detail, err := targetcliPortOccupied(root, address)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	if occupied {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeDependencyBlocked, detail, "reason", ReasonTargetcliPortOccupied, "port", strconv.Itoa(TargetcliISCSIPort))
	}
	oldDigest, err := beforeTargetcliMutation(persistencePath)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	// 配方出处：testdata/configfs-recipes-strace.txt（target 段）。kernel 不
	// 自动建 TPG，也不自动建 portal（缺省 portal 是 targetcli/rtslib 的行为，
	// 不是 kernel 的）；np/<addr>:<port> 的 mkdir 就是 bind 本身。
	tpgPath := filepath.Join(targetPath, targetcliTPG)
	if err := os.Mkdir(targetPath, 0o700); err != nil {
		return targetcliApplyFailure(oldDigest, false, "create target", err)
	}
	if err := os.Mkdir(tpgPath, 0o700); err != nil {
		return targetcliApplyFailure(oldDigest, true, "create TPG", err)
	}
	if err := writeTargetAttr(tpgPath, "enable", "1"); err != nil {
		return targetcliApplyFailure(oldDigest, true, "enable TPG", err)
	}
	// rtslib 建 TPG 时显式写 authentication=0（strace 钉死）；再显式钉
	// generate_node_acls=0——ACL 白名单语义不依赖 kernel 缺省。
	if err := writeTargetAttr(filepath.Join(tpgPath, "attrib"), "authentication", "0"); err != nil {
		return targetcliApplyFailure(oldDigest, true, "disable TPG authentication", err)
	}
	if err := writeTargetAttr(filepath.Join(tpgPath, "attrib"), "generate_node_acls", "0"); err != nil {
		return targetcliApplyFailure(oldDigest, true, "enforce ACL-only logins", err)
	}
	portalPath := filepath.Join(tpgPath, "np", address+":"+strconv.Itoa(TargetcliISCSIPort))
	if err := os.Mkdir(portalPath, 0o700); err != nil {
		return targetcliApplyFailure(oldDigest, true, "create network portal", err)
	}
	facts, err := readTargetcliTargetFacts(root, iqn)
	if err != nil || !facts.Present {
		return targetcliLandedUncertain(oldDigest, "target create did not read back as present with an enabled TPG")
	}
	return facts, sequenceOutcome{Digest: oldDigest}, nil
}

func destroyTargetcliTarget(root, persistencePath, iqn string) (TargetcliTargetFacts, sequenceOutcome, error) {
	current, err := readTargetcliTargetFacts(root, iqn)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	if !current.Present {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "LIO target is absent", "iqn", iqn)
	}
	if len(current.LUNs) != 0 || len(current.ACLs) != 0 {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeDependencyBlocked, "LIO target must have no LUN mappings or ACLs before destroy", "iqn", iqn)
	}
	oldDigest, err := beforeTargetcliMutation(persistencePath)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	// 销毁顺序出处：testdata/configfs-recipes-strace.txt（销毁配方段）。
	// np/<addr>:<port> 与 lun_N/acl 不是 default group，必须先摘；tpgt_1 与
	// iscsi/<iqn> 的 rmdir 由 kernel fabric 回调清掉空的缺省子目录（实测）。
	tpgPath := filepath.Join(root, "iscsi", iqn, targetcliTPG)
	portals, err := os.ReadDir(filepath.Join(tpgPath, "np"))
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, targetcliReadError(filepath.Join(tpgPath, "np"), err)
	}
	for _, portal := range portals {
		if err := os.Remove(filepath.Join(tpgPath, "np", portal.Name())); err != nil {
			return targetcliApplyFailure(oldDigest, false, "remove network portal", err)
		}
	}
	if err := os.Remove(tpgPath); err != nil {
		return targetcliApplyFailure(oldDigest, true, "remove TPG", err)
	}
	if err := os.Remove(filepath.Join(root, "iscsi", iqn)); err != nil {
		return targetcliApplyFailure(oldDigest, true, "remove target", err)
	}
	return TargetcliTargetFacts{IQN: iqn, Present: false}, sequenceOutcome{Digest: oldDigest}, nil
}

func mapTargetcliLun(root, address, persistencePath, iqn string, lun uint32, name, backing, kind string) (TargetcliTargetFacts, sequenceOutcome, error) {
	current, err := readTargetcliTargetFacts(root, iqn)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	if !current.Present {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "LIO target is absent", "iqn", iqn)
	}
	if targetcliFactsHaveLUNID(current, lun) {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeAlreadyExists, "LIO lun id already exists", "lun", strconv.FormatUint(uint64(lun), 10))
	}
	// backing 占用扫描在一切 mutation 之前：同一 backing（设备按 rdev、文件
	// 按 dev:ino 身份）不得被本映射之外的任何 storage object 持有。对块设备，
	// kernel 的独占 claim 是第二道闸（enable 写入对被占设备直接 I/O error）。
	if user, used, scanErr := targetcliBackingUse(root, iqn, lun, backing); scanErr != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, scanErr
	} else if used {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeAlreadyExists,
			"LIO backing is already held by another storage object", "reason", ReasonTargetcliBackingOccupied, "backing", user)
	}
	oldDigest, err := beforeTargetcliMutation(persistencePath)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	bsDir, err := ensureTargetcliBackstore(root, name, backing, kind)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	lunPath := filepath.Join(root, "iscsi", iqn, targetcliTPG, "lun", "lun_"+strconv.FormatUint(uint64(lun), 10))
	if err := os.Mkdir(lunPath, 0o700); err != nil {
		return targetcliApplyFailure(oldDigest, true, "create lun", err)
	}
	if err := os.Symlink(bsDir, filepath.Join(lunPath, name)); err != nil {
		return targetcliApplyFailure(oldDigest, true, "link storage object into lun", err)
	}
	// rtslib 不变量：每个既有 ACL 都要有这条 LUN 的映射（strace 钉死）。
	aclRoot := filepath.Join(root, "iscsi", iqn, targetcliTPG, "acls")
	acls, err := os.ReadDir(aclRoot)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, targetcliReadError(aclRoot, err)
	}
	for _, acl := range acls {
		if err := linkTargetcliAclLun(aclRoot, acl.Name(), lunPath, lun); err != nil {
			return targetcliApplyFailure(oldDigest, true, "map lun into ACL", err)
		}
	}
	facts, err := readTargetcliTargetFacts(root, iqn)
	if err != nil || !targetcliFactsHaveLUN(facts, lun, backing) {
		return targetcliLandedUncertain(oldDigest, "lun map did not read back with the requested backing")
	}
	return facts, sequenceOutcome{Digest: oldDigest}, nil
}

func unmapTargetcliLun(root, persistencePath, iqn string, lun uint32) (TargetcliTargetFacts, sequenceOutcome, error) {
	current, err := readTargetcliTargetFacts(root, iqn)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	if !current.Present {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "LIO target is absent", "iqn", iqn)
	}
	if !targetcliFactsHaveLUNID(current, lun) {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "LIO lun id is absent", "lun", strconv.FormatUint(uint64(lun), 10))
	}
	bsDir, err := targetcliLunBackingDir(root, iqn, lun)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	oldDigest, err := beforeTargetcliMutation(persistencePath)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	if err := unmapTargetcliLunDirs(root, iqn, lun); err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	// backstore 是 provider 为卷建的受控对象：最后一条 fabric 引用摘除后
	// 一并销毁（零残留）。仍被别的 target 映射的 backstore 是合法共享，留下。
	if err := destroyTargetcliBackstoreIfOrphaned(root, bsDir); err != nil {
		return targetcliLandedUncertain(oldDigest, "lun unmap could not retire its storage object: %v", err)
	}
	facts, err := readTargetcliTargetFacts(root, iqn)
	if err != nil || targetcliFactsHaveLUNID(facts, lun) {
		return targetcliLandedUncertain(oldDigest, "lun unmap did not read back as absent")
	}
	return facts, sequenceOutcome{Digest: oldDigest}, nil
}

func grantTargetcliInitiator(root, persistencePath, iqn, initiator string) (TargetcliTargetFacts, sequenceOutcome, error) {
	current, err := readTargetcliTargetFacts(root, iqn)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	if !current.Present {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "LIO target is absent", "iqn", iqn)
	}
	if targetcliFactsHaveACL(current, initiator) {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeAlreadyExists, "LIO initiator ACL already exists", "initiator", initiator)
	}
	oldDigest, err := beforeTargetcliMutation(persistencePath)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	aclRoot := filepath.Join(root, "iscsi", iqn, targetcliTPG, "acls")
	if err := os.Mkdir(filepath.Join(aclRoot, initiator), 0o700); err != nil {
		return targetcliApplyFailure(oldDigest, false, "create ACL", err)
	}
	// rtslib 不变量：新 ACL 要映射 TPG 的每一条既有 LUN（strace 钉死）。
	lunRoot := filepath.Join(root, "iscsi", iqn, targetcliTPG, "lun")
	luns, err := os.ReadDir(lunRoot)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, targetcliReadError(lunRoot, err)
	}
	for _, entry := range luns {
		match := targetcliLUNDirPattern.FindStringSubmatch(entry.Name())
		if match == nil {
			return TargetcliTargetFacts{}, sequenceOutcome{}, targetcliUncertain("lun tree contains an entry outside the lun_<id> word form")
		}
		lun, parseErr := strconv.ParseUint(match[1], 10, 32)
		if parseErr != nil {
			return TargetcliTargetFacts{}, sequenceOutcome{}, targetcliUncertain("lun tree contains an out-of-range lun id")
		}
		if err := linkTargetcliAclLun(aclRoot, initiator, filepath.Join(lunRoot, entry.Name()), uint32(lun)); err != nil {
			return targetcliApplyFailure(oldDigest, true, "map existing lun into ACL", err)
		}
	}
	facts, err := readTargetcliTargetFacts(root, iqn)
	if err != nil || !targetcliFactsHaveACL(facts, initiator) {
		return targetcliLandedUncertain(oldDigest, "ACL create did not read back")
	}
	return facts, sequenceOutcome{Digest: oldDigest}, nil
}

func revokeTargetcliInitiator(root, persistencePath, iqn, initiator string) (TargetcliTargetFacts, sequenceOutcome, error) {
	current, err := readTargetcliTargetFacts(root, iqn)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	if !current.Present {
		return TargetcliTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "LIO target is absent", "iqn", iqn)
	}
	if !targetcliFactsHaveACL(current, initiator) {
		// ACL 已缺席、记录仍 granted 的收敛路径（naslo-y1ndq，与 nvmet
		// revoke 同款）：撤一条已不存在的 ACL 是幂等收敛，不是失败。
		// 持久化腿照跑（旧快照可能仍序列化这条 ACL），允许字节不变。
		oldDigest, err := beforeTargetcliMutation(persistencePath)
		if err != nil {
			return TargetcliTargetFacts{}, sequenceOutcome{}, err
		}
		return current, sequenceOutcome{Digest: oldDigest, Converged: true}, nil
	}
	oldDigest, err := beforeTargetcliMutation(persistencePath)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, err
	}
	// 摘除顺序与 unmap 同源（strace 钉死）：先逐个摘 ACL 的 lun 映射
	// （unlink + rmdir），再 rmdir ACL 本身（attrib/auth 是 default group，
	// kernel 回调自动清）。
	aclDir := filepath.Join(root, "iscsi", iqn, targetcliTPG, "acls", initiator)
	mappings, err := os.ReadDir(aclDir)
	if err != nil {
		return TargetcliTargetFacts{}, sequenceOutcome{}, targetcliReadError(aclDir, err)
	}
	for _, entry := range mappings {
		if targetcliLUNDirPattern.FindStringSubmatch(entry.Name()) == nil {
			continue // ACL 自身的 attrib/auth 子目录不是 LUN 映射
		}
		lunDir := filepath.Join(aclDir, entry.Name())
		if err := removeTargetcliDirTreeLinks(lunDir); err != nil {
			return targetcliApplyFailure(oldDigest, true, "unmap ACL lun", err)
		}
		if err := os.Remove(lunDir); err != nil {
			return targetcliApplyFailure(oldDigest, true, "remove ACL lun mapping", err)
		}
	}
	if err := os.Remove(aclDir); err != nil {
		return targetcliApplyFailure(oldDigest, true, "remove ACL", err)
	}
	facts, err := readTargetcliTargetFacts(root, iqn)
	if err != nil || targetcliFactsHaveACL(facts, initiator) {
		return targetcliLandedUncertain(oldDigest, "ACL remove did not read back as absent")
	}
	return facts, sequenceOutcome{Digest: oldDigest}, nil
}

// writeTargetcliBlockBackstoreRecipe writes the iblock attribute sequence
// exactly as rtslib does (strace-pinned, testdata/configfs-recipes-strace.txt):
// udev_path attr, control "udev_path=<dev>", control "readonly=0".
func writeTargetcliBlockBackstoreRecipe(bsDir, dev string) error {
	if err := writeTargetAttr(bsDir, "udev_path", dev); err != nil {
		return err
	}
	if err := writeTargetAttr(bsDir, "control", "udev_path="+dev); err != nil {
		return err
	}
	return writeTargetAttr(bsDir, "control", "readonly=0")
}

// writeTargetcliFileBackstoreRecipe writes the fileio attribute sequence
// (strace-pinned) with the product's write-through default: control
// "fd_dev_name=<path>,fd_dev_size=<size>", attrib emulate_write_cache=0,
// control "fd_buffered_io=0", udev_path attr. targetcli's own default is
// write-back; we pin write-through explicitly (iblock's kernel default is
// write-through too, so both kinds agree).
func writeTargetcliFileBackstoreRecipe(bsDir, path string, size int64) error {
	if err := writeTargetAttr(bsDir, "control", fmt.Sprintf("fd_dev_name=%s,fd_dev_size=%d", path, size)); err != nil {
		return err
	}
	if err := writeTargetAttr(filepath.Join(bsDir, "attrib"), "emulate_write_cache", "0"); err != nil {
		return err
	}
	if err := writeTargetAttr(bsDir, "control", "fd_buffered_io=0"); err != nil {
		return err
	}
	return writeTargetAttr(bsDir, "udev_path", path)
}

// linkTargetcliAclLun creates one ACL lun_<id> mapping exactly as rtslib does
// (strace-pinned): mkdir acl lun_<id>, symlink the TPG lun dir into it, and
// write write_protect=0.
func linkTargetcliAclLun(aclRoot, initiator, tpgLunPath string, lun uint32) error {
	aclLun := filepath.Join(aclRoot, initiator, "lun_"+strconv.FormatUint(uint64(lun), 10))
	if err := os.Mkdir(aclLun, 0o700); err != nil {
		return err
	}
	return linkTargetcliAclLunMapping(aclLun, tpgLunPath)
}

// linkTargetcliAclLunMapping fills a pre-created ACL lun_<id> directory with
// the mapping link and its write_protect word.
func linkTargetcliAclLunMapping(aclLun, tpgLunPath string) error {
	if err := os.Symlink(tpgLunPath, filepath.Join(aclLun, filepath.Base(tpgLunPath)+"-link")); err != nil {
		return err
	}
	return writeTargetAttr(aclLun, "write_protect", "0")
}

// ensureTargetcliBackstore returns the configfs dir of the named storage
// object, creating it with the pinned rtslib recipe when absent. A
// pre-existing object must reference the same backing identity; a disabled
// object from an interrupted sequence is re-enabled (the exact missing recipe
// step) before use.
func ensureTargetcliBackstore(root, name, backing, kind string) (string, error) {
	plugin := targetcliPluginForKind(kind)
	existing, existingPlugin, err := findTargetcliBackstore(root, name)
	if err != nil {
		return "", err
	}
	if existing != "" {
		if existingPlugin != plugin {
			return "", errs.E(errs.CodeAlreadyExists,
				"LIO storage object name is already used by another backstore plugin", "reason", ReasonTargetcliBackingOccupied, "name", name)
		}
		used, err := readTargetAttr(existing, "udev_path")
		if err != nil {
			return "", targetcliReadError(filepath.Join(existing, "udev_path"), err)
		}
		same, err := sameBackingIdentity(used, backing)
		if err != nil {
			return "", targetcliUncertain("existing storage object backing identity is unreadable: %v", err)
		}
		if !same {
			return "", errs.E(errs.CodeAlreadyExists,
				"LIO storage object name already maps a different backing", "reason", ReasonTargetcliBackingOccupied, "name", name, "backing", used)
		}
		enabled, err := readTargetAttr(existing, "enable")
		if err != nil {
			return "", targetcliReadError(filepath.Join(existing, "enable"), err)
		}
		if enabled != "1" {
			if err := writeTargetAttr(existing, "enable", "1"); err != nil {
				return "", targetcliUncertain("re-enabling an interrupted storage object failed: %v", err)
			}
		}
		return existing, nil
	}
	coreDir := filepath.Join(root, "core")
	index, err := nextFreeHBAIndex(coreDir, plugin)
	if err != nil {
		return "", err
	}
	// 身份锚定腿(naslo-3k52v):写前观察 backing 的路径身份——门期
	// EvalSymlinks 词形核验到这里隔着一个可写窗,词形未漂而对象已换的情况
	// 在 enable 后由 post-stat 比对折 UNCERTAIN(backing_identity.go)。
	preID, err := statBackingID(backing)
	if err != nil {
		return "", targetcliApplyError(false, "stat backing before configuring the storage object", err)
	}
	hba := filepath.Join(coreDir, fmt.Sprintf("%s_%d", plugin, index))
	if err := os.Mkdir(hba, 0o700); err != nil {
		return "", targetcliApplyError(false, "create backstore hba", err)
	}
	bsDir := filepath.Join(hba, name)
	if err := os.Mkdir(bsDir, 0o700); err != nil {
		return "", targetcliApplyError(true, "create storage object", err)
	}
	switch kind {
	case "block-device":
		if err := writeTargetcliBlockBackstoreRecipe(bsDir, backing); err != nil {
			return "", targetcliApplyError(true, "configure block storage object", err)
		}
	case "file":
		info, statErr := os.Stat(backing)
		if statErr != nil {
			return "", targetcliApplyError(true, "stat file backing", statErr)
		}
		if err := writeTargetcliFileBackstoreRecipe(bsDir, backing, info.Size()); err != nil {
			return "", targetcliApplyError(true, "configure file storage object", err)
		}
	default:
		return "", gateRefuse(ReasonTargetcliObjectInvalid, "backing kind %q is outside the closed vocabulary", kind)
	}
	// kernel 的 enable 写入是设备独占 claim 的真正落点：被占设备在这里以
	// I/O error 拒绝（实测词形），目录已存在——结果不明，先观察。
	if err := writeTargetAttr(bsDir, "enable", "1"); err != nil {
		return "", targetcliUncertain("storage object enable was refused by the kernel (backing may be exclusively held): %v", err)
	}
	wwn, err := newTargetcliWWN()
	if err != nil {
		return "", targetcliUncertain("unit serial generation failed after the storage object was created: %v", err)
	}
	if err := writeTargetAttr(filepath.Join(bsDir, "wwn"), "vpd_unit_serial", wwn+"\n"); err != nil {
		return "", targetcliApplyError(true, "set unit serial", err)
	}
	if err := writeTargetAttr(filepath.Join(bsDir, "attrib"), "emulate_model_alias", "1"); err != nil {
		return "", targetcliApplyError(true, "set model alias", err)
	}
	enabled, err := readTargetAttr(bsDir, "enable")
	if err != nil {
		return "", targetcliReadError(filepath.Join(bsDir, "enable"), err)
	}
	if enabled != "1" {
		return "", targetcliUncertain("storage object did not read back as enabled")
	}
	// enable 后身份复核(naslo-3k52v):内核按路径解析 fd_dev_name/udev_path
	// 的时刻在写与 enable 之间;post-stat 与 pre-stat 不同一对象 = 窗口内
	// 换靶,storage object 可能已持有非门核验目标——效果不可证,折
	// UNCERTAIN(「换出→open→换回」微窗的诚实边界见 backing_identity.go)。
	postID, err := statBackingID(backing)
	drifted := err != nil
	if err == nil {
		drifted, err = preID.same(postID)
	}
	if err != nil || !drifted {
		return "", targetcliUncertain(
			"the backing path drifted to a different object across the enable window (identity mismatch); the storage object may hold an unverified target — re-observe before relying on it")
	}
	return bsDir, nil
}

// destroyTargetcliBackstoreIfOrphaned removes a provider-owned storage object
// (and its private hba dir, which targetcli itself leaves behind) once no
// fabric lun symlink resolves to it. A backstore still mapped elsewhere is
// legitimate sharing and is left in place.
func destroyTargetcliBackstoreIfOrphaned(root, bsDir string) error {
	links, err := targetcliFabricLunLinks(root)
	if err != nil {
		return err
	}
	for _, link := range links {
		if link.resolved == bsDir {
			return nil
		}
	}
	if err := os.Remove(bsDir); err != nil {
		return err
	}
	hba := filepath.Dir(bsDir)
	entries, err := os.ReadDir(hba)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Name() == "hba_info" || entry.Name() == "hba_mode" {
			continue
		}
		return fmt.Errorf("hba dir %s still holds %s", hba, entry.Name())
	}
	return os.Remove(hba)
}

type targetcliLunLink struct {
	linkPath string
	resolved string
}

// targetcliFabricLunLinks resolves every symlink under every
// iscsi/*/tpgt_*/lun/lun_*/ directory to its absolute configfs target.
func targetcliFabricLunLinks(root string) ([]targetcliLunLink, error) {
	iscsi := filepath.Join(root, "iscsi")
	targets, err := os.ReadDir(iscsi)
	if err != nil {
		return nil, targetcliReadError(iscsi, err)
	}
	var links []targetcliLunLink
	for _, target := range targets {
		// 同 portal 扫描：fabric 层属性条目不是 target。
		if !target.IsDir() || target.Type()&fs.ModeSymlink != 0 {
			continue
		}
		lunRoot := filepath.Join(iscsi, target.Name(), targetcliTPG, "lun")
		luns, err := os.ReadDir(lunRoot)
		if errors.Is(err, fs.ErrNotExist) {
			continue
		}
		if err != nil {
			return nil, targetcliReadError(lunRoot, err)
		}
		for _, lun := range luns {
			lunDir := filepath.Join(lunRoot, lun.Name())
			entries, err := os.ReadDir(lunDir)
			if err != nil {
				return nil, targetcliReadError(lunDir, err)
			}
			for _, entry := range entries {
				if entry.Type()&fs.ModeSymlink == 0 {
					continue
				}
				linkPath := filepath.Join(lunDir, entry.Name())
				resolved, err := resolveTargetcliLink(linkPath)
				if err != nil {
					return nil, targetcliUncertain("fabric lun link %s cannot be resolved: %v", linkPath, err)
				}
				links = append(links, targetcliLunLink{linkPath: linkPath, resolved: resolved})
			}
		}
	}
	return links, nil
}

// resolveTargetcliLink resolves a configfs symlink (the kernel stores it
// relative) to a clean absolute path.
func resolveTargetcliLink(linkPath string) (string, error) {
	got, err := os.Readlink(linkPath)
	if err != nil {
		return "", err
	}
	if !filepath.IsAbs(got) {
		got = filepath.Join(filepath.Dir(linkPath), got)
	}
	return filepath.EvalSymlinks(got)
}

// targetcliLunBackingDir resolves the storage object dir behind one mapped
// lun: the unmap orphan check needs the identity, not just the word.
func targetcliLunBackingDir(root, iqn string, lun uint32) (string, error) {
	lunDir := filepath.Join(root, "iscsi", iqn, targetcliTPG, "lun", "lun_"+strconv.FormatUint(uint64(lun), 10))
	entries, err := os.ReadDir(lunDir)
	if err != nil {
		return "", targetcliReadError(lunDir, err)
	}
	var links []string
	for _, entry := range entries {
		if entry.Type()&fs.ModeSymlink != 0 {
			links = append(links, entry.Name())
		}
	}
	if len(links) != 1 {
		return "", targetcliUncertain("lun_%d carries %d storage object links, want exactly one", lun, len(links))
	}
	return resolveTargetcliLink(filepath.Join(lunDir, links[0]))
}

// unmapTargetcliLunDirs removes one lun mapping in the rtslib-pinned order:
// ACL mappings first (unlink + rmdir), then the TPG lun link and directory.
func unmapTargetcliLunDirs(root, iqn string, lun uint32) error {
	lunText := strconv.FormatUint(uint64(lun), 10)
	aclRoot := filepath.Join(root, "iscsi", iqn, targetcliTPG, "acls")
	acls, err := os.ReadDir(aclRoot)
	if err != nil {
		return targetcliReadError(aclRoot, err)
	}
	for _, acl := range acls {
		aclLun := filepath.Join(aclRoot, acl.Name(), "lun_"+lunText)
		if err := removeTargetcliDirTreeLinks(aclLun); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return err
		}
		if err := os.Remove(aclLun); err != nil {
			if errors.Is(err, fs.ErrNotExist) {
				continue
			}
			return err
		}
	}
	tpgLun := filepath.Join(root, "iscsi", iqn, targetcliTPG, "lun", "lun_"+lunText)
	if err := removeTargetcliDirTreeLinks(tpgLun); err != nil {
		return err
	}
	return os.Remove(tpgLun)
}

// removeTargetcliDirTreeLinks unlinks every symlink inside a configfs
// directory (lun_<id> dirs hold exactly one storage object link).
func removeTargetcliDirTreeLinks(dir string) error {
	entries, err := os.ReadDir(dir)
	if err != nil {
		return err
	}
	for _, entry := range entries {
		if entry.Type()&fs.ModeSymlink == 0 {
			continue
		}
		if err := os.Remove(filepath.Join(dir, entry.Name())); err != nil {
			return err
		}
	}
	return nil
}

func observeTargetcliTarget(root, iqn string) (TargetcliTargetFacts, error) {
	targetcliSequenceMu.Lock()
	defer targetcliSequenceMu.Unlock()
	return observeTargetcliTargetUnlocked(root, iqn)
}

func observeTargetcliTargetUnlocked(root, iqn string) (TargetcliTargetFacts, error) {
	if err := checkTargetcliRoot(root); err != nil {
		return TargetcliTargetFacts{}, err
	}
	return readTargetcliTargetFacts(root, iqn)
}

// readTargetcliTargetFacts scans one target's configfs subtree without the
// root admission check (the public observe path runs that first) so tests can
// pin the scan word forms against a fake tree.
func readTargetcliTargetFacts(root, iqn string) (TargetcliTargetFacts, error) {
	targetPath := filepath.Join(root, "iscsi", iqn)
	info, err := os.Lstat(targetPath)
	if errors.Is(err, os.ErrNotExist) {
		return TargetcliTargetFacts{IQN: iqn, Present: false}, nil
	}
	if err != nil {
		return TargetcliTargetFacts{}, targetcliReadError(targetPath, err)
	}
	if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return TargetcliTargetFacts{}, targetcliUncertain("target path is not a configfs directory")
	}
	tpgPath := filepath.Join(targetPath, targetcliTPG)
	tpgInfo, err := os.Lstat(tpgPath)
	if errors.Is(err, os.ErrNotExist) {
		return TargetcliTargetFacts{}, targetcliUncertain("target exists without its default TPG")
	}
	if err != nil {
		return TargetcliTargetFacts{}, targetcliReadError(tpgPath, err)
	}
	if !tpgInfo.IsDir() {
		return TargetcliTargetFacts{}, targetcliUncertain("default TPG path is not a configfs directory")
	}
	enabled, err := readTargetAttr(tpgPath, "enable")
	if err != nil {
		return TargetcliTargetFacts{}, targetcliReadError(filepath.Join(tpgPath, "enable"), err)
	}
	if enabled != "1" {
		return TargetcliTargetFacts{}, targetcliUncertain("TPG exists but is not enabled; state is not a mapped product fact")
	}
	facts := TargetcliTargetFacts{IQN: iqn, Present: true}
	lunRoot := filepath.Join(tpgPath, "lun")
	luns, err := os.ReadDir(lunRoot)
	if err != nil {
		return TargetcliTargetFacts{}, targetcliReadError(lunRoot, err)
	}
	for _, entry := range luns {
		match := targetcliLUNDirPattern.FindStringSubmatch(entry.Name())
		if match == nil {
			return TargetcliTargetFacts{}, targetcliUncertain("lun tree contains an entry outside the lun_<id> word form")
		}
		id, parseErr := strconv.ParseUint(match[1], 10, 32)
		if parseErr != nil || id > targetcliMaxLUN {
			return TargetcliTargetFacts{}, targetcliUncertain("lun tree contains an out-of-range lun id")
		}
		lunDir := filepath.Join(lunRoot, entry.Name())
		lunEntries, err := os.ReadDir(lunDir)
		if err != nil {
			return TargetcliTargetFacts{}, targetcliReadError(lunDir, err)
		}
		var links []string
		for _, lunEntry := range lunEntries {
			if lunEntry.Type()&fs.ModeSymlink != 0 {
				links = append(links, lunEntry.Name())
			}
		}
		if len(links) != 1 {
			return TargetcliTargetFacts{}, targetcliUncertain("lun_%d carries %d storage object links, want exactly one", id, len(links))
		}
		bsDir, err := resolveTargetcliLink(filepath.Join(lunDir, links[0]))
		if err != nil {
			return TargetcliTargetFacts{}, targetcliUncertain("lun_%d storage object link cannot be resolved: %v", id, err)
		}
		rel, relErr := filepath.Rel(filepath.Join(root, "core"), bsDir)
		if relErr != nil || rel == ".." || strings.HasPrefix(rel, ".."+string(filepath.Separator)) {
			return TargetcliTargetFacts{}, targetcliUncertain("lun_%d resolves outside the configfs core tree", id)
		}
		backing, err := readTargetAttr(bsDir, "udev_path")
		if err != nil {
			return TargetcliTargetFacts{}, targetcliReadError(filepath.Join(bsDir, "udev_path"), err)
		}
		if backing == "" {
			return TargetcliTargetFacts{}, targetcliUncertain("lun_%d storage object carries no backing identity", id)
		}
		facts.LUNs = append(facts.LUNs, TargetcliLUNFact{LUN: uint32(id), Backing: backing})
	}
	aclRoot := filepath.Join(tpgPath, "acls")
	acls, err := os.ReadDir(aclRoot)
	if err != nil {
		return TargetcliTargetFacts{}, targetcliReadError(aclRoot, err)
	}
	for _, acl := range acls {
		if !acl.IsDir() || acl.Type()&fs.ModeSymlink != 0 {
			return TargetcliTargetFacts{}, targetcliUncertain("ACL tree contains an entry that is not a configfs directory")
		}
		if err := validateTargetcliIQN(acl.Name()); err != nil {
			return TargetcliTargetFacts{}, targetcliUncertain("ACL tree contains an entry outside the IQN word form")
		}
		facts.ACLs = append(facts.ACLs, acl.Name())
	}
	sort.Slice(facts.LUNs, func(i, j int) bool { return facts.LUNs[i].LUN < facts.LUNs[j].LUN })
	sort.Strings(facts.ACLs)
	return facts, nil
}

// gateTargetcliBacking is the pre-mutation backing gate: closed device roots,
// canonical path, kind/type match, and — for block devices — a mounted/swap
// check plus an exclusive-open probe (the same O_EXCL probe rtslib runs) so a
// device claimed by any backstore is refused before any configfs byte is
// written.
func gateTargetcliBacking(roots []string, path, kind string) error {
	if strings.ContainsRune(path, 0) || filepath.Clean(path) != path {
		return gateRefuse(ReasonTargetcliObjectInvalid, "backing path must be an absolute canonical path")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return gateRefuse(ReasonTargetcliObjectInvalid, "backing path %q cannot be resolved: %v", path, err)
	}
	allowed := false
	for _, root := range roots {
		resolvedRoot, rootErr := filepath.EvalSymlinks(root)
		if rootErr != nil {
			continue
		}
		if pathWithin(root, path) && pathWithin(resolvedRoot, resolved) {
			allowed = true
			break
		}
	}
	if !allowed {
		return gateRefuse(ReasonTargetcliObjectInvalid, "backing path %q is outside the configured device roots", path)
	}
	if resolved != path {
		return gateRefuse(ReasonTargetcliObjectInvalid, "backing path %q is not canonical; resolve it before mapping", path)
	}
	fi, err := os.Stat(resolved)
	if err != nil {
		return gateRefuse(ReasonTargetcliObjectInvalid, "backing path %q cannot be stated: %v", path, err)
	}
	switch kind {
	case "file":
		if !fi.Mode().IsRegular() {
			return gateRefuse(ReasonTargetcliObjectInvalid, "file backing %q is not a regular file", path)
		}
		if fi.Size() == 0 {
			return gateRefuse(ReasonTargetcliObjectInvalid, "file backing %q is empty; LIO refuses zero-size fileio objects", path)
		}
	case "block-device":
		if fi.Mode()&os.ModeDevice == 0 || fi.Mode()&os.ModeCharDevice != 0 {
			return gateRefuse(ReasonTargetcliObjectInvalid, "block backing %q is not a block device", path)
		}
		key, err := deviceNumberOfPath(resolved)
		if err != nil {
			return gateRefuse(ReasonStateUnreadable, "block backing %q device identity is unreadable: %v", path, err)
		}
		closure, err := blockClosureKeys(key)
		if err != nil {
			return gateRefuse(ReasonStateUnreadable, "block backing %q device closure is unreadable: %v", path, err)
		}
		if err := gateFormatTargetNotInUse(key, closure); err != nil {
			var typed *errs.Error
			if errors.As(err, &typed) && typed.Details["reason"] == ReasonTargetInUse {
				return errs.E(errs.CodeDependencyBlocked, "LIO block backing is mounted or used as swap",
					"reason", ReasonTargetcliBackingOccupied, "backing", path)
			}
			return err
		}
		busy, busyErr := pathExclusivelyOpen(resolved)
		if busyErr != nil {
			return gateRefuse(ReasonStateUnreadable, "block backing %q exclusivity probe failed: %v", path, busyErr)
		}
		if busy {
			return errs.E(errs.CodeDependencyBlocked, "LIO block backing is exclusively held by another backstore or process",
				"reason", ReasonTargetcliBackingOccupied, "backing", path)
		}
	}
	return nil
}

// pathExclusivelyOpen reports whether an exclusive open of path fails — the
// same probe rtslib's is_dev_in_use uses (O_EXCL), typed as a boolean.
func pathExclusivelyOpen(path string) (bool, error) {
	f, err := os.OpenFile(path, os.O_RDONLY|syscall.O_EXCL|syscall.O_NONBLOCK, 0)
	if err == nil {
		return false, f.Close()
	}
	if errors.Is(err, syscall.EBUSY) {
		return true, nil
	}
	return false, err
}

// targetcliBackingUse scans every fabric lun link for a storage object whose
// backing identity equals this mapping's backing outside the current
// (target, lun). Identity is device rdev for block devices and dev:ino for
// files (sameBackingIdentity), so aliases of one device cannot double-map.
func targetcliBackingUse(root, currentIQN string, currentLUN uint32, backing string) (string, bool, error) {
	links, err := targetcliFabricLunLinks(root)
	if err != nil {
		return "", false, err
	}
	for _, link := range links {
		if isTargetcliTPGLunPath(root, link.linkPath, currentIQN, currentLUN) {
			continue
		}
		used, err := readTargetAttr(link.resolved, "udev_path")
		if err != nil {
			return "", false, targetcliUncertain("existing storage object backing identity is unreadable: %v", err)
		}
		same, err := sameBackingIdentity(used, backing)
		if err != nil {
			return "", false, targetcliUncertain("existing storage object backing identity is unreadable: %v", err)
		}
		if same {
			return used, true, nil
		}
	}
	return "", false, nil
}

func isTargetcliTPGLunPath(root, linkPath, iqn string, lun uint32) bool {
	want := filepath.Join(root, "iscsi", iqn, targetcliTPG, "lun",
		"lun_"+strconv.FormatUint(uint64(lun), 10))
	return strings.HasPrefix(linkPath, want+string(filepath.Separator))
}

// nextFreeHBAIndex returns the smallest free <plugin>_<N> hba index. rtslib
// puts every storage object into its own fresh hba dir (strace-pinned); a
// second object inside an existing hba leaves the kernel enable write failing
// with an I/O error (same evidence).
func nextFreeHBAIndex(coreDir, plugin string) (int, error) {
	entries, err := os.ReadDir(coreDir)
	if err != nil {
		return 0, targetcliReadError(coreDir, err)
	}
	used := map[int]bool{}
	for _, entry := range entries {
		match := targetcliHBAPattern.FindStringSubmatch(entry.Name())
		if match == nil || match[1] != plugin {
			continue
		}
		index, parseErr := strconv.Atoi(match[2])
		if parseErr != nil {
			return 0, targetcliUncertain("hba tree contains an entry outside the <plugin>_<index> word form")
		}
		used[index] = true
	}
	for index := 0; ; index++ {
		if !used[index] {
			return index, nil
		}
	}
}

// findTargetcliBackstore locates a storage object by name across both
// backstore plugins and returns its configfs dir and plugin word.
func findTargetcliBackstore(root, name string) (dir string, plugin string, err error) {
	coreDir := filepath.Join(root, "core")
	entries, err := os.ReadDir(coreDir)
	if err != nil {
		return "", "", targetcliReadError(coreDir, err)
	}
	for _, entry := range entries {
		match := targetcliHBAPattern.FindStringSubmatch(entry.Name())
		if match == nil || (match[1] != "iblock" && match[1] != "fileio") {
			continue
		}
		candidate := filepath.Join(coreDir, entry.Name(), name)
		info, statErr := os.Lstat(candidate)
		if errors.Is(statErr, fs.ErrNotExist) {
			continue
		}
		if statErr != nil {
			return "", "", targetcliReadError(candidate, statErr)
		}
		if !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", "", targetcliUncertain("storage object path %q is not a configfs directory", candidate)
		}
		return candidate, match[1], nil
	}
	return "", "", nil
}

func targetcliPluginForKind(kind string) string {
	if kind == "file" {
		return "fileio"
	}
	return "iblock"
}

// newTargetcliWWN mints a random UUID-formatted unit serial (the same shape
// rtslib writes to wwn/vpd_unit_serial).
func newTargetcliWWN() (string, error) {
	var uuid [16]byte
	if _, err := rand.Read(uuid[:]); err != nil {
		return "", err
	}
	uuid[6] = (uuid[6] & 0x0f) | 0x40
	uuid[8] = (uuid[8] & 0x3f) | 0x80
	return fmt.Sprintf("%x-%x-%x-%x-%x", uuid[0:4], uuid[4:6], uuid[6:8], uuid[8:10], uuid[10:16]), nil
}

func beforeTargetcliMutation(path string) (string, error) {
	status, err := inspectTargetcliConfig(path)
	if err != nil {
		return "", err
	}
	return status.SHA256, nil
}

func inspectTargetcliConfig(path string) (TargetcliConfigStatus, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Base(path) != "saveconfig.json" {
		return TargetcliConfigStatus{}, errs.E(errs.CodeDependencyBlocked,
			"targetcli persistence path must be a clean absolute saveconfig.json path", "reason", ReasonTargetcliConfigUnverified)
	}
	if err := checkNoSymlinkPath(filepath.Dir(path), true); err != nil {
		return TargetcliConfigStatus{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("targetcli persistence directory %q is unsafe or unavailable: %v", filepath.Dir(path), err),
			"reason", ReasonTargetcliConfigUnverified)
	}
	if info, err := os.Lstat(path); err == nil {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 ||
			!ok || (int(stat.Uid) != os.Geteuid() && stat.Uid != 0) {
			return TargetcliConfigStatus{}, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("targetcli persistence file %q is not a private helper-owned regular file", path),
				"reason", ReasonTargetcliConfigUnverified)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return TargetcliConfigStatus{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("cannot inspect targetcli persistence file %q: %v", path, err),
			"reason", ReasonTargetcliConfigUnverified)
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return TargetcliConfigStatus{}, nil
	}
	if err != nil {
		return TargetcliConfigStatus{}, errs.E(errs.CodeDependencyBlocked, fmt.Sprintf("cannot read targetcli persistence file %q: %v", path, err), "reason", ReasonTargetcliConfigUnverified)
	}
	sum := sha256.Sum256(raw)
	return TargetcliConfigStatus{Present: true, Bytes: len(raw), SHA256: hex.EncodeToString(sum[:])}, nil
}

func readTargetAttr(dir, name string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

func writeTargetAttr(dir, name, value string) error {
	// O_TRUNC 与 rtslib 的 strace 词形逐字一致（configfs 属性写不关心文件
	// “长度”，普通文件 fake 树上则保证覆写）；刻意不带 O_CREAT——属性文件
	// 必须已由 kernel/configfs 或部署提供，拼错的属性名就地失败（fail-closed）。
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY|os.O_TRUNC, 0)
	if err != nil {
		return err
	}
	n, werr := f.Write([]byte(value))
	cerr := f.Close()
	if werr != nil {
		return werr
	}
	if n != len(value) {
		return io.ErrShortWrite
	}
	return cerr
}

func targetcliReadError(path string, err error) error {
	return errs.E(errs.CodeOperationUncertain, fmt.Sprintf("LIO configfs read of %q failed: %v", path, err), "reason", ReasonTargetcliConfigUnverified)
}

func targetcliUncertain(format string, args ...any) error {
	return errs.E(CodeInvocationUncertain, fmt.Sprintf(format, args...), "reason", ReasonTargetcliConfigUnverified)
}

// targetcliApplyFailure 把一次 Apply 内的失败按「configfs 是否已变更」打包
// 成三元组（naslo-y1ndq）：changed=true 携带 Landed 标记，execute 仍会重写
// 快照，避免重启从旧快照复活已落的变更；changed=false 是零效应拒绝。
func targetcliApplyFailure(oldDigest string, changed bool, operation string, err error) (TargetcliTargetFacts, sequenceOutcome, error) {
	return TargetcliTargetFacts{}, sequenceOutcome{Digest: oldDigest, Landed: changed}, targetcliApplyError(changed, operation, err)
}

// targetcliLandedUncertain 是「变更已落、收尾证据不可收割」的三元组：持久化
// 腿仍要跑，错误随后折 UNCERTAIN。
func targetcliLandedUncertain(oldDigest, format string, args ...any) (TargetcliTargetFacts, sequenceOutcome, error) {
	return TargetcliTargetFacts{}, sequenceOutcome{Digest: oldDigest, Landed: true}, targetcliUncertain(format, args...)
}

func targetcliApplyError(changed bool, operation string, err error) error {
	if changed {
		return targetcliUncertain("LIO %s failed after configfs changed: %v", operation, err)
	}
	if errors.Is(err, os.ErrExist) {
		return errs.E(errs.CodeAlreadyExists, fmt.Sprintf("LIO %s conflicts with an existing configfs object", operation))
	}
	return errs.E(errs.CodeDependencyBlocked, fmt.Sprintf("LIO %s was refused by configfs: %v", operation, err), "reason", ReasonTargetcliConfigUnverified)
}

func targetcliFactsHaveLUNID(f TargetcliTargetFacts, id uint32) bool {
	for _, item := range f.LUNs {
		if item.LUN == id {
			return true
		}
	}
	return false
}

func targetcliFactsHaveLUN(f TargetcliTargetFacts, id uint32, backing string) bool {
	for _, item := range f.LUNs {
		if item.LUN == id && item.Backing == backing {
			return true
		}
	}
	return false
}

func targetcliFactsHaveACL(f TargetcliTargetFacts, initiator string) bool {
	for _, item := range f.ACLs {
		if item == initiator {
			return true
		}
	}
	return false
}
