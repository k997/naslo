package helper

// NVMe-oF configfs action family (naslo-hk3x). The wire surface is closed:
// NQNs, namespace ids, and backing references are typed fields; configfs paths
// are derived from the startup-pinned root. Every mutation is followed by
// nvmetcli's persistent snapshot write and a fresh configfs + snapshot read.
// configfs itself is volatile; boot restoration still requires the upstream
// nvmet.service to be installed and enabled.

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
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
	ActionNvmetProbe           = "nvmet.probe"
	ActionNvmetPortProbe       = "nvmet.port.probe"
	ActionNvmetTargetCreate    = "nvmet.target.create"
	ActionNvmetTargetDestroy   = "nvmet.target.destroy"
	ActionNvmetTargetObserve   = "nvmet.target.observe"
	ActionNvmetNamespaceMap    = "nvmet.namespace.map"
	ActionNvmetNamespaceUnmap  = "nvmet.namespace.unmap"
	ActionNvmetInitiatorGrant  = "nvmet.initiator.grant"
	ActionNvmetInitiatorRevoke = "nvmet.initiator.revoke"
	ActionNvmetConfigInspect   = "nvmet.config.inspect"
)

const (
	DefaultNvmetConfigFSRoot = "/sys/kernel/config/nvmet"
	DefaultNvmetConfigPath   = "/etc/nvmet/config.json"
	DefaultNvmetPortID       = 1
	NvmetTCPPort             = 4420
	nvmetTimeout             = 45 * time.Second
	configfsMagic            = 0x62656570
)

const (
	ReasonNvmetUnavailable      = "NVMET_CONFIGFS_UNAVAILABLE"
	ReasonNvmetPortOccupied     = "NVMET_PORT_OCCUPIED"
	ReasonNvmetBackingOccupied  = "NVMET_BACKING_OCCUPIED"
	ReasonNvmetConfigUnverified = "NVMET_CONFIG_UNVERIFIED"
	ReasonNvmetObjectInvalid    = "NVMET_OBJECT_INVALID"
)

var nvmetIDPattern = regexp.MustCompile(`^[0-9]+$`)

// NvmetTools contains deployment-pinned paths and listener identity. DeviceRoots
// is an explicit helper allowlist; no wire payload may widen it.
type NvmetTools struct {
	ConfigFSRoot    string
	DeviceRoots     []string
	NvmetcliTool    string
	PersistencePath string
	PortID          int
	Address         string
}

type NvmetEmptyPayload struct{}

type NvmetNQNPayload struct {
	NQN string `json:"nqn"`
}

type NvmetNamespacePayload struct {
	NQN     string `json:"nqn"`
	NSID    uint32 `json:"nsid"`
	Backing string `json:"backing"`
	Kind    string `json:"kind"`
}

type NvmetInitiatorPayload struct {
	NQN     string `json:"nqn"`
	HostNQN string `json:"hostNqn"`
}

type NvmetProbeResult struct {
	Available       bool   `json:"available"`
	PortID          int    `json:"portId"`
	Address         string `json:"address"`
	Port            int    `json:"port"`
	Persistence     string `json:"persistence"`
	PersistencePath string `json:"persistencePath"`
	Detail          string `json:"detail"`
}

type NvmetPortProbeResult struct {
	Available bool   `json:"available"`
	Occupied  bool   `json:"occupied"`
	Detail    string `json:"detail,omitempty"`
}

type NvmetLUNFact struct {
	NSID    uint32 `json:"nsid"`
	Backing string `json:"backing"`
}

type NvmetTargetFacts struct {
	NQN     string         `json:"nqn"`
	Present bool           `json:"present"`
	LUNs    []NvmetLUNFact `json:"luns,omitempty"`
	ACLs    []string       `json:"acls,omitempty"`
}

type NvmetConfigStatus struct {
	Present bool   `json:"present"`
	Bytes   int    `json:"bytes"`
	SHA256  string `json:"sha256,omitempty"`
}

// nvmetSequenceMu serializes a configfs mutation with its nvmetcli snapshot
// within this helper process. The helper itself is single-instance; external
// nvmetcli/configfs writers remain an observable drift source.
var nvmetSequenceMu sync.Mutex

// RegisterNvmetFamily registers the closed configfs action family. If nvmetcli
// is absent, no mutating action is exposed: runtime-only configfs writes would
// be lost on restart. Configfs/module absence is reported at action time so the
// helper can start before the kernel target module is loaded.
func (r *Registry) RegisterNvmetFamily(tools NvmetTools) ([]string, error) {
	root := tools.ConfigFSRoot
	if root == "" {
		root = DefaultNvmetConfigFSRoot
	}
	if !filepath.IsAbs(root) {
		return nil, errsConfig(fmt.Sprintf("nvmet configfs root %q must be absolute", root))
	}
	root = filepath.Clean(root)
	if len(tools.DeviceRoots) == 0 {
		return nil, errsConfig("nvmet needs at least one explicit backing device root")
	}
	roots := make([]string, 0, len(tools.DeviceRoots))
	for _, item := range tools.DeviceRoots {
		if !filepath.IsAbs(item) {
			return nil, errsConfig(fmt.Sprintf("nvmet device root %q must be absolute", item))
		}
		roots = append(roots, filepath.Clean(item))
	}
	if tools.PortID == 0 {
		tools.PortID = DefaultNvmetPortID
	}
	if tools.PortID < 1 || tools.PortID > 65535 {
		return nil, errsConfig("nvmet port id must be in 1..65535")
	}
	if tools.Address == "" {
		tools.Address = "0.0.0.0"
	}
	addr, err := netip.ParseAddr(tools.Address)
	if err != nil || !addr.Is4() {
		return nil, errsConfig("nvmet TCP address must be an IPv4 literal")
	}
	tools.Address = addr.String()
	if tools.PersistencePath == "" {
		tools.PersistencePath = DefaultNvmetConfigPath
	}
	if !filepath.IsAbs(tools.PersistencePath) || filepath.Base(tools.PersistencePath) != "config.json" {
		return nil, errsConfig("nvmet persistence path must be an absolute config.json path")
	}
	tools.PersistencePath = filepath.Clean(tools.PersistencePath)
	cli, err := resolveTool(tools.NvmetcliTool)
	if err != nil {
		return nil, err
	}
	if cli == "" {
		return nil, nil
	}
	port := strconv.Itoa(tools.PortID)
	addrFam := "ipv4"
	register(r, TypedSpec[NvmetEmptyPayload]{
		Name:     ActionNvmetProbe,
		Validate: func(*NvmetEmptyPayload) error { return nil },
		Plan: func(*NvmetEmptyPayload) (effect, error) {
			return effect{direct: func(context.Context) (any, error) {
				if err := checkNvmetRoot(root); err != nil {
					return NvmetProbeResult{Available: false, PortID: tools.PortID, Address: tools.Address,
						Port: NvmetTCPPort, Persistence: "snapshot-only", PersistencePath: tools.PersistencePath,
						Detail: err.Error()}, nil
				}
				return NvmetProbeResult{Available: true, PortID: tools.PortID, Address: tools.Address,
					Port: NvmetTCPPort, Persistence: "snapshot-only", PersistencePath: tools.PersistencePath,
					Detail: "configfs changes are snapshotted with nvmetcli save; boot restore requires the upstream nvmet.service to be installed and enabled"}, nil
			}}, nil
		},
	})
	register(r, TypedSpec[NvmetEmptyPayload]{
		Name: ActionNvmetPortProbe,
		Plan: func(*NvmetEmptyPayload) (effect, error) {
			return effect{direct: func(context.Context) (any, error) {
				nvmetSequenceMu.Lock()
				defer nvmetSequenceMu.Unlock()
				return probeNvmetPort(root, port, addrFam, tools.Address)
			}}, nil
		},
	})
	register(r, TypedSpec[NvmetNQNPayload]{
		Name:     ActionNvmetTargetCreate,
		Validate: func(p *NvmetNQNPayload) error { return validateNvmetNQN(p.NQN) },
		Plan: func(p *NvmetNQNPayload) (effect, error) {
			return nvmetMutation(cli, tools.PersistencePath, func() (NvmetTargetFacts, sequenceOutcome, error) {
				return createNvmetTarget(root, port, addrFam, tools.Address, tools.PersistencePath, p.NQN)
			}, func() (NvmetTargetFacts, error) { return observeNvmetTargetUnlocked(root, port, p.NQN) },
				func(f NvmetTargetFacts) bool { return f.Present })
		},
	})
	register(r, TypedSpec[NvmetNQNPayload]{
		Name:     ActionNvmetTargetDestroy,
		Validate: func(p *NvmetNQNPayload) error { return validateNvmetNQN(p.NQN) },
		Plan: func(p *NvmetNQNPayload) (effect, error) {
			return nvmetMutation(cli, tools.PersistencePath, func() (NvmetTargetFacts, sequenceOutcome, error) {
				return destroyNvmetTarget(root, port, addrFam, tools.Address, tools.PersistencePath, p.NQN)
			}, func() (NvmetTargetFacts, error) { return observeNvmetTargetUnlocked(root, port, p.NQN) },
				func(f NvmetTargetFacts) bool { return !f.Present })
		},
	})
	register(r, TypedSpec[NvmetNQNPayload]{
		Name:     ActionNvmetTargetObserve,
		Validate: func(p *NvmetNQNPayload) error { return validateNvmetNQN(p.NQN) },
		Plan: func(p *NvmetNQNPayload) (effect, error) {
			return effect{direct: func(context.Context) (any, error) { return observeNvmetTarget(root, port, p.NQN) }}, nil
		},
	})
	register(r, TypedSpec[NvmetNamespacePayload]{
		Name: ActionNvmetNamespaceMap,
		Validate: func(p *NvmetNamespacePayload) error {
			if err := validateNvmetNQN(p.NQN); err != nil {
				return err
			}
			if p.NSID == 0 {
				return gateRefuse(ReasonNvmetObjectInvalid, "nvmet namespace id 0 is reserved")
			}
			if p.Kind != "block-device" && p.Kind != "file" {
				return gateRefuse(ReasonNvmetObjectInvalid, "nvmet backing kind %q is outside the closed vocabulary", p.Kind)
			}
			return validateMountPath(p.Backing, "backing")
		},
		Gates: []func(*NvmetNamespacePayload) error{func(p *NvmetNamespacePayload) error { return gateNvmetBacking(roots, p.Backing, p.Kind) }},
		Plan: func(p *NvmetNamespacePayload) (effect, error) {
			return nvmetMutation(cli, tools.PersistencePath, func() (NvmetTargetFacts, sequenceOutcome, error) {
				return mapNvmetNamespace(root, port, tools.PersistencePath, p.NQN, p.NSID, p.Backing)
			}, func() (NvmetTargetFacts, error) { return observeNvmetTargetUnlocked(root, port, p.NQN) },
				func(f NvmetTargetFacts) bool { return factsHaveLUN(f, p.NSID, p.Backing) })
		},
	})
	register(r, TypedSpec[NvmetNamespacePayload]{
		Name: ActionNvmetNamespaceUnmap,
		Validate: func(p *NvmetNamespacePayload) error {
			if err := validateNvmetNQN(p.NQN); err != nil {
				return err
			}
			if p.NSID == 0 {
				return gateRefuse(ReasonNvmetObjectInvalid, "nvmet namespace id 0 is reserved")
			}
			if p.Backing != "" || p.Kind != "" {
				return gateRefuse(ReasonNvmetObjectInvalid, "nvmet namespace unmap accepts only nqn and nsid")
			}
			return nil
		},
		Plan: func(p *NvmetNamespacePayload) (effect, error) {
			return nvmetMutation(cli, tools.PersistencePath, func() (NvmetTargetFacts, sequenceOutcome, error) {
				return unmapNvmetNamespace(root, port, tools.PersistencePath, p.NQN, p.NSID)
			}, func() (NvmetTargetFacts, error) { return observeNvmetTargetUnlocked(root, port, p.NQN) },
				func(f NvmetTargetFacts) bool { return !factsHaveNSID(f, p.NSID) })
		},
	})
	register(r, TypedSpec[NvmetInitiatorPayload]{
		Name: ActionNvmetInitiatorGrant,
		Validate: func(p *NvmetInitiatorPayload) error {
			if err := validateNvmetNQN(p.NQN); err != nil {
				return err
			}
			return validateNvmetNQN(p.HostNQN)
		},
		Plan: func(p *NvmetInitiatorPayload) (effect, error) {
			return nvmetMutation(cli, tools.PersistencePath, func() (NvmetTargetFacts, sequenceOutcome, error) {
				return grantNvmetInitiator(root, port, tools.PersistencePath, p.NQN, p.HostNQN)
			}, func() (NvmetTargetFacts, error) { return observeNvmetTargetUnlocked(root, port, p.NQN) },
				func(f NvmetTargetFacts) bool { return factsHaveACL(f, p.HostNQN) })
		},
	})
	register(r, TypedSpec[NvmetInitiatorPayload]{
		Name: ActionNvmetInitiatorRevoke,
		Validate: func(p *NvmetInitiatorPayload) error {
			if err := validateNvmetNQN(p.NQN); err != nil {
				return err
			}
			if p.HostNQN == "" {
				return gateRefuse(ReasonNvmetObjectInvalid, "host NQN is required")
			}
			if err := validateNvmetNQN(p.HostNQN); err != nil {
				return err
			}
			return nil
		},
		Plan: func(p *NvmetInitiatorPayload) (effect, error) {
			return nvmetMutation(cli, tools.PersistencePath, func() (NvmetTargetFacts, sequenceOutcome, error) {
				return revokeNvmetInitiator(root, port, tools.PersistencePath, p.NQN, p.HostNQN)
			}, func() (NvmetTargetFacts, error) { return observeNvmetTargetUnlocked(root, port, p.NQN) },
				func(f NvmetTargetFacts) bool { return !factsHaveACL(f, p.HostNQN) })
		},
	})
	register(r, TypedSpec[NvmetEmptyPayload]{
		Name: ActionNvmetConfigInspect,
		Plan: func(*NvmetEmptyPayload) (effect, error) {
			return effect{direct: func(context.Context) (any, error) {
				nvmetSequenceMu.Lock()
				defer nvmetSequenceMu.Unlock()
				return inspectNvmetConfig(tools.PersistencePath)
			}}, nil
		},
	})
	return []string{ActionNvmetProbe, ActionNvmetPortProbe, ActionNvmetTargetCreate,
		ActionNvmetTargetDestroy, ActionNvmetTargetObserve, ActionNvmetNamespaceMap,
		ActionNvmetNamespaceUnmap, ActionNvmetInitiatorGrant, ActionNvmetInitiatorRevoke,
		ActionNvmetConfigInspect}, nil
}

func nvmetMutation(cli, persistencePath string,
	apply func() (NvmetTargetFacts, sequenceOutcome, error),
	observe func() (NvmetTargetFacts, error),
	want func(NvmetTargetFacts) bool,
) (effect, error) {
	return effect{sequence: &sequenceEffect{
		Lock: &nvmetSequenceMu,
		Apply: func(context.Context) (any, error) {
			_, outcome, err := apply()
			if err != nil {
				// 效应已落 / 零效应拒绝：outcome 原样交出，由 execute 按
				// Landed 判定是否仍要重写快照（naslo-y1ndq）。
				return outcome, err
			}
			return outcome, nil
		},
		Persist: &spawnEffect{Tool: cli, Args: []string{"save", persistencePath}, Timeout: nvmetTimeout},
		Verify: func(_ context.Context, applied any) (any, error) {
			outcome, ok := applied.(sequenceOutcome)
			if !ok {
				return nil, errs.E(errs.CodeInternal, "nvmet sequence lost its apply facts")
			}
			facts, err := observe()
			if err != nil {
				return nil, err
			}
			if !want(facts) {
				return nil, fmt.Errorf("kernel read-back did not match the requested nvmet state")
			}
			status, err := inspectNvmetConfig(persistencePath)
			if err != nil {
				return nil, err
			}
			// 收敛路径（内核已是目标态，例如撤一个已缺席的 ACL）不要求
			// 快照字节变化——没有新事实可记；其余变更必须证明快照动了。
			if !status.Present || status.Bytes == 0 || status.SHA256 == "" ||
				(!outcome.Converged && status.SHA256 == outcome.Digest) {
				return nil, fmt.Errorf("nvmetcli snapshot read-back is missing or unchanged")
			}
			return facts, nil
		},
	}}, nil
}

func validateNvmetNQN(nqn string) error {
	if len(nqn) < 8 || len(nqn) > 223 || !strings.HasPrefix(nqn, "nqn.") {
		return gateRefuse(ReasonNvmetObjectInvalid, "NQN is not a safe configfs path token")
	}
	for i := 0; i < len(nqn); i++ {
		c := nqn[i]
		if c >= 'a' && c <= 'z' || c >= '0' && c <= '9' {
			continue
		}
		switch c {
		case '.', ':', '+', '-':
		default:
			return gateRefuse(ReasonNvmetObjectInvalid, "NQN contains a character outside the safe configfs token alphabet")
		}
	}
	return nil
}

// statfsType 返回路径所在文件系统类型（configfs 根校验的事实缝，naslo-y1ndq
// 竖切需要）：生产即 syscall.Statfs；测试注入普通 tmpfs 上的假 configfs 树，
// 使「已落变更 + 收尾失败」的整条 Apply/Persist 序列可在单元测试里跑完。
var statfsType = func(path string) (int64, error) {
	var fs syscall.Statfs_t
	if err := syscall.Statfs(path, &fs); err != nil {
		return 0, err
	}
	return int64(fs.Type), nil
}

func checkNvmetRoot(root string) error {
	if err := checkNoSymlinkPath(root, true); err != nil {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("nvmet configfs root %q is not a safe directory: %v", root, err),
			"reason", ReasonNvmetUnavailable, "path", root)
	}
	if fsType, err := statfsType(root); err != nil || fsType != configfsMagic {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("nvmet root %q is not mounted from configfs", root),
			"reason", ReasonNvmetUnavailable, "path", root)
	}
	for _, name := range []string{"subsystems", "ports", "hosts"} {
		path := filepath.Join(root, name)
		st, err := os.Lstat(path)
		if err != nil || !st.IsDir() || st.Mode()&os.ModeSymlink != 0 {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("nvmet configfs object %q is unavailable; load nvmet and mount configfs before using this provider", name),
				"reason", ReasonNvmetUnavailable, "path", path)
		}
	}
	return nil
}

// checkNoSymlinkPath walks a startup-pinned path with lstat so a symlinked
// configfs root or persistence parent cannot redirect privileged operations.
// Writable ancestors are rejected except sticky directories such as /tmp,
// whose entries remain protected by the directory owner.
func checkNoSymlinkPath(path string, requireLeaf bool) error {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path {
		return fmt.Errorf("path must be absolute and clean")
	}
	current := string(filepath.Separator)
	parts := strings.Split(strings.TrimPrefix(path, current), current)
	for index, part := range parts {
		if part == "" {
			continue
		}
		current = filepath.Join(current, part)
		info, err := os.Lstat(current)
		last := index == len(parts)-1
		if errors.Is(err, os.ErrNotExist) && last && !requireLeaf {
			return nil
		}
		if err != nil {
			return fmt.Errorf("lstat %q: %w", current, err)
		}
		stat, ok := info.Sys().(*syscall.Stat_t)
		stickyShared := info.Mode()&os.ModeSticky != 0 && info.Mode().Perm()&0o022 != 0
		if !ok || (int(stat.Uid) != os.Geteuid() && stat.Uid != 0 && !stickyShared) {
			return fmt.Errorf("path component %q is not owned by root or the helper user", current)
		}
		if info.Mode()&os.ModeSymlink != 0 {
			return fmt.Errorf("path component %q is a symlink", current)
		}
		if !last && !info.IsDir() {
			return fmt.Errorf("path component %q is not a directory", current)
		}
		if info.IsDir() && info.Mode().Perm()&0o022 != 0 && info.Mode()&os.ModeSticky == 0 {
			return fmt.Errorf("path component %q is writable by group or others", current)
		}
		if last && requireLeaf && !info.IsDir() {
			return fmt.Errorf("path %q is not a directory", current)
		}
	}
	return nil
}

func probeNvmetPort(root, portID, family, address string) (NvmetPortProbeResult, error) {
	if err := checkNvmetRoot(root); err != nil {
		return NvmetPortProbeResult{Available: false}, err
	}
	occupied, detail, err := nvmetPortOccupied(root, portID, family, address)
	if err != nil {
		return NvmetPortProbeResult{Available: false}, err
	}
	return NvmetPortProbeResult{Available: true, Occupied: occupied, Detail: detail}, nil
}

func nvmetPortOccupied(root, portID, family, address string) (bool, string, error) {
	ports := filepath.Join(root, "ports")
	entries, err := os.ReadDir(ports)
	if err != nil {
		return false, "", nvmetReadError(ports, err)
	}
	ownPresent := false
	for _, entry := range entries {
		path := filepath.Join(ports, entry.Name())
		info, statErr := os.Lstat(path)
		if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return false, "", nvmetUncertain(fmt.Sprintf("configfs port entry %q is not a readable directory", entry.Name()))
		}
		trtype, readErr := readNvmetAttr(path, "addr_trtype")
		if readErr != nil {
			return false, "", nvmetReadError(filepath.Join(path, "addr_trtype"), readErr)
		}
		service, readErr := readNvmetAttr(path, "addr_trsvcid")
		if readErr != nil {
			return false, "", nvmetReadError(filepath.Join(path, "addr_trsvcid"), readErr)
		}
		if entry.Name() == portID {
			if trtype != "tcp" || service != strconv.Itoa(NvmetTCPPort) {
				return true, fmt.Sprintf("configured port id %s already has a different transport or service", portID), nil
			}
			gotFamily, e1 := readNvmetAttr(path, "addr_adrfam")
			gotAddress, e2 := readNvmetAttr(path, "addr_traddr")
			if e1 != nil || e2 != nil {
				return false, "", nvmetUncertain("configured nvmet port has unreadable address attributes")
			}
			if gotFamily != family || gotAddress != address {
				return true, fmt.Sprintf("port id %s is already configured with a different address", portID), nil
			}
			ownPresent = true
			continue
		}
		if trtype == "tcp" && service == strconv.Itoa(NvmetTCPPort) {
			return true, fmt.Sprintf("configfs port %s already uses TCP service %d", entry.Name(), NvmetTCPPort), nil
		}
	}
	if ownPresent {
		return false, "the configured nvmet port already uses this address", nil
	}
	// naslo-4y00：外来套接字的占用判定改读内核监听表——bind 试探有
	// Listen→close→mkdir 竞窗，且探测自身短暂占用 4420 是可观察副作用。
	return tcpPortListenConflict(address, NvmetTCPPort)
}

func createNvmetTarget(root, portID, family, address, persistencePath, nqn string) (NvmetTargetFacts, sequenceOutcome, error) {
	if err := checkNvmetRoot(root); err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	if _, err := os.Lstat(filepath.Join(root, "subsystems", nqn)); err == nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeAlreadyExists, "nvmet subsystem already exists", "nqn", nqn)
	} else if !errors.Is(err, os.ErrNotExist) {
		return NvmetTargetFacts{}, sequenceOutcome{}, nvmetReadError(nqn, err)
	}
	occupied, detail, err := nvmetPortOccupied(root, portID, family, address)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	if occupied {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeDependencyBlocked, detail, "reason", ReasonNvmetPortOccupied, "port", strconv.Itoa(NvmetTCPPort))
	}
	oldDigest, err := beforeNvmetMutation(persistencePath)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	mutated := false
	portPath := filepath.Join(root, "ports", portID)
	if _, err := os.Lstat(portPath); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(portPath, 0o700); err != nil {
			return nvmetApplyFailure(oldDigest, false, "create port", err)
		}
		mutated = true
		for _, item := range [][2]string{{"addr_trtype", "tcp"}, {"addr_adrfam", family}, {"addr_traddr", address}, {"addr_trsvcid", strconv.Itoa(NvmetTCPPort)}} {
			if err := writeNvmetAttr(portPath, item[0], item[1]); err != nil {
				return nvmetApplyFailure(oldDigest, mutated, "configure port", err)
			}
		}
	} else if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, nvmetReadError(portPath, err)
	}
	subsystemsPath := filepath.Join(root, "subsystems")
	subsystemPath := filepath.Join(subsystemsPath, nqn)
	if err := os.Mkdir(subsystemPath, 0o700); err != nil {
		return nvmetApplyFailure(oldDigest, mutated, "create subsystem", err)
	}
	mutated = true
	if err := writeNvmetAttr(subsystemPath, "attr_allow_any_host", "0"); err != nil {
		return nvmetApplyFailure(oldDigest, mutated, "disable allow-any-host", err)
	}
	linkPath := filepath.Join(portPath, "subsystems", nqn)
	if err := os.Symlink(subsystemPath, linkPath); err != nil {
		return nvmetApplyFailure(oldDigest, mutated, "link subsystem to port", err)
	}
	facts, err := observeNvmetTargetUnlocked(root, portID, nqn)
	if err != nil || !facts.Present {
		return nvmetLandedUncertain(oldDigest, "subsystem create did not read back as present")
	}
	return facts, sequenceOutcome{Digest: oldDigest}, nil
}

func destroyNvmetTarget(root, portID, family, address, persistencePath, nqn string) (NvmetTargetFacts, sequenceOutcome, error) {
	current, err := observeNvmetTargetUnlocked(root, portID, nqn)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	if !current.Present {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "nvmet subsystem is absent", "nqn", nqn)
	}
	if len(current.LUNs) != 0 || len(current.ACLs) != 0 {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeDependencyBlocked, "nvmet subsystem must have no namespaces or allowed hosts before destroy", "nqn", nqn)
	}
	oldDigest, err := beforeNvmetMutation(persistencePath)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	link := filepath.Join(root, "ports", portID, "subsystems", nqn)
	if err := os.Remove(link); err != nil {
		return nvmetApplyFailure(oldDigest, false, "unlink subsystem from port", err)
	}
	if err := removeNvmetSubsystemDir(filepath.Join(root, "subsystems", nqn)); err != nil {
		return nvmetApplyFailure(oldDigest, true, "remove subsystem", err)
	}
	// naslo-gzml：末个 subsystem 摘除后回收无引用的 port 目录——内核监听
	// 随 port 目录存活，只摘 subsystem 会留下 4420 监听与快照残留。回收
	// 不成立或读不过（目录残留/监听仍在/表不可读）时，销毁事实本身已
	// 证明但收尾证据不可收割，按 UNCERTAIN 交付（与 revoke 的孤儿 host
	// 清理同款语义）。
	// naslo-y1ndq：此刻子系统已摘除（内核态已变），必须把 Landed 标记带
	// 出——持久化腿仍要跑，把「子系统已不存在」如实写进快照，否则重启
	// 会由旧快照复活已销毁的 target。
	if err := retireNvmetPortIfUnreferenced(root, portID, family, address); err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{Digest: oldDigest, Landed: true},
			nvmetUncertain(fmt.Sprintf("nvmet port reclaim after destroying the last subsystem is unproven: %v", err))
	}
	return NvmetTargetFacts{NQN: nqn, Present: false}, sequenceOutcome{Digest: oldDigest}, nil
}

// removeNvmetSubsystemDir 是 subsystem 目录的移除缝：生产即 os.Remove
// （configfs rmdir 会随目录回收 default group：namespaces/allowed_hosts）；
// 测试注入按 configfs rmdir 语义仿真的 tmpfs 移除（naslo-y1ndq 竖切需要
// 在假树上跑完 destroy 的收尾腿）。
var removeNvmetSubsystemDir = os.Remove

// removeNvmetPortDir 是 port 目录的移除缝：生产即 os.Remove（configfs 的
// rmdir 由内核回收 default 属性并随 port 摘除监听）；测试注入按 configfs
// rmdir 语义仿真的 tmpfs 移除（default 属性随目录自动清理）。
var removeNvmetPortDir = os.Remove

// retireNvmetPortIfUnreferenced 收回一个不再被任何 subsystem 链接引用、且
// 地址身份与本部署配置一致的 nvmet port 目录（naslo-gzml）。身份读不出或
// 不匹配、或仍有 subsystem 链接时对象保持原样——删除授权只属于可证明归
// 属且无引用的对象。移除后双重读回（写后必观察）：port 目录必须缺席，
// 且内核监听表上不得再压住 address:4420 的 LISTEN 事实（port 目录与监
// 听在内核里同生死；目录已摘而监听仍在是行为漂移，或外来套接字新占——
// 二者不可区分，均按证据不可收割如实上抛）。
func retireNvmetPortIfUnreferenced(root, portID, family, address string) error {
	portPath := filepath.Join(root, "ports", portID)
	if _, err := os.Lstat(portPath); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	for _, item := range [][2]string{
		{"addr_trtype", "tcp"},
		{"addr_adrfam", family},
		{"addr_traddr", address},
		{"addr_trsvcid", strconv.Itoa(NvmetTCPPort)},
	} {
		got, readErr := readNvmetAttr(portPath, item[0])
		if readErr != nil {
			return fmt.Errorf("port %s identity attr %s is unreadable: %w", portID, item[0], readErr)
		}
		if got != item[1] {
			// 不是本部署配置的端口：不产生删除授权，保持原样。
			return nil
		}
	}
	links, err := os.ReadDir(filepath.Join(portPath, "subsystems"))
	if err != nil {
		return fmt.Errorf("port %s subsystem links are unreadable: %w", portID, err)
	}
	if len(links) != 0 {
		return nil // 仍被引用：port 是在役共享对象，留下
	}
	if err := removeNvmetPortDir(portPath); err != nil {
		return fmt.Errorf("port %s reclaim failed: %w", portID, err)
	}
	if _, err := os.Lstat(portPath); errors.Is(err, os.ErrNotExist) {
		occupied, detail, conflictErr := tcpPortListenConflict(address, NvmetTCPPort)
		if conflictErr != nil {
			return fmt.Errorf("port %s reclaim read-back of the listen tables failed: %w", portID, conflictErr)
		}
		if occupied {
			return fmt.Errorf("port %s was reclaimed but the service port is still listening: %s", portID, detail)
		}
		return nil
	} else if err != nil {
		return fmt.Errorf("port %s reclaim read-back failed: %w", portID, err)
	}
	return fmt.Errorf("port %s remained after reclaim", portID)
}

func mapNvmetNamespace(root, portID, persistencePath, nqn string, nsid uint32, backing string) (NvmetTargetFacts, sequenceOutcome, error) {
	current, err := observeNvmetTargetUnlocked(root, portID, nqn)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	if !current.Present {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "nvmet subsystem is absent", "nqn", nqn)
	}
	if factsHaveNSID(current, nsid) {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeAlreadyExists, "nvmet namespace id already exists", "nsid", strconv.FormatUint(uint64(nsid), 10))
	}
	if path, used, err := nvmetBackingUse(root, backing, nqn, nsid); err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	} else if used {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeAlreadyExists, "nvmet backing is already assigned to another namespace", "reason", ReasonNvmetBackingOccupied, "backing", path)
	}
	// 身份锚定腿(naslo-3k52v):写前观察 backing 的 inode 身份——门期
	// EvalSymlinks 词形核验到这里隔着一个可写窗,词形未漂而对象已换的
	// 情况在 enable 后由 post-stat 比对折 UNCERTAIN。此刻 stat 失败 =
	// 门后对象已消失,零效应如实拒绝。
	preID, err := statBackingID(backing)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound,
			"nvmet backing vanished between the gate and the effect; nothing was mapped", "backing", backing)
	}
	oldDigest, err := beforeNvmetMutation(persistencePath)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	namespace := filepath.Join(root, "subsystems", nqn, "namespaces", strconv.FormatUint(uint64(nsid), 10))
	if err := os.Mkdir(namespace, 0o700); err != nil {
		return nvmetApplyFailure(oldDigest, false, "create namespace", err)
	}
	if err := writeNvmetAttr(namespace, "device_path", backing); err != nil {
		return nvmetApplyFailure(oldDigest, true, "set namespace backing", err)
	}
	if err := writeNvmetAttr(namespace, "enable", "1"); err != nil {
		return nvmetApplyFailure(oldDigest, true, "enable namespace", err)
	}
	facts, err := observeNvmetTargetUnlocked(root, portID, nqn)
	if err != nil || !factsHaveLUN(facts, nsid, backing) {
		return nvmetLandedUncertain(oldDigest, "namespace map did not read back as enabled with the requested backing")
	}
	// enable 后身份复核(naslo-3k52v):内核按路径解析 device_path 的时刻
	// 在写与 enable 之间;post-stat 与 pre-stat 不同一对象 = 窗口内换靶,
	// namespace 可能已持有非门核验目标——效果不可证,折 UNCERTAIN(残余
	// 「换出→open→换回」微窗见 backing_identity.go 的诚实边界)。
	postID, err := statBackingID(backing)
	drifted := err != nil
	if err == nil {
		drifted, err = preID.same(postID)
	}
	if err != nil || !drifted {
		return nvmetLandedUncertain(oldDigest,
			"the backing path drifted to a different object across the enable window (identity mismatch); the namespace may hold an unverified target — re-observe before relying on it")
	}
	return facts, sequenceOutcome{Digest: oldDigest}, nil
}

func unmapNvmetNamespace(root, portID, persistencePath, nqn string, nsid uint32) (NvmetTargetFacts, sequenceOutcome, error) {
	current, err := observeNvmetTargetUnlocked(root, portID, nqn)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	if !current.Present {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "nvmet subsystem is absent", "nqn", nqn)
	}
	if !factsHaveNSID(current, nsid) {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "nvmet namespace id is absent", "nsid", strconv.FormatUint(uint64(nsid), 10))
	}
	oldDigest, err := beforeNvmetMutation(persistencePath)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	namespace := filepath.Join(root, "subsystems", nqn, "namespaces", strconv.FormatUint(uint64(nsid), 10))
	if err := writeNvmetAttr(namespace, "enable", "0"); err != nil {
		return nvmetApplyFailure(oldDigest, true, "disable namespace", err)
	}
	if err := os.Remove(namespace); err != nil {
		return nvmetApplyFailure(oldDigest, true, "remove namespace", err)
	}
	facts, err := observeNvmetTargetUnlocked(root, portID, nqn)
	if err != nil || factsHaveNSID(facts, nsid) {
		return nvmetLandedUncertain(oldDigest, "namespace unmap did not read back as absent")
	}
	return facts, sequenceOutcome{Digest: oldDigest}, nil
}

func grantNvmetInitiator(root, portID, persistencePath, nqn, hostNQN string) (NvmetTargetFacts, sequenceOutcome, error) {
	current, err := observeNvmetTargetUnlocked(root, portID, nqn)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	if !current.Present {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "nvmet subsystem is absent", "nqn", nqn)
	}
	if factsHaveACL(current, hostNQN) {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeAlreadyExists, "nvmet host is already allowed", "hostNqn", hostNQN)
	}
	oldDigest, err := beforeNvmetMutation(persistencePath)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	hostPath := filepath.Join(root, "hosts", hostNQN)
	if _, err := os.Lstat(hostPath); errors.Is(err, os.ErrNotExist) {
		if err := os.Mkdir(hostPath, 0o700); err != nil {
			return nvmetApplyFailure(oldDigest, false, "create host", err)
		}
	} else if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, nvmetReadError(hostPath, err)
	}
	link := filepath.Join(root, "subsystems", nqn, "allowed_hosts", hostNQN)
	if err := os.Symlink(hostPath, link); err != nil {
		return nvmetApplyFailure(oldDigest, true, "grant host", err)
	}
	facts, err := observeNvmetTargetUnlocked(root, portID, nqn)
	if err != nil || !factsHaveACL(facts, hostNQN) {
		return nvmetLandedUncertain(oldDigest, "allowed-host link did not read back")
	}
	return facts, sequenceOutcome{Digest: oldDigest}, nil
}

func revokeNvmetInitiator(root, portID, persistencePath, nqn, hostNQN string) (NvmetTargetFacts, sequenceOutcome, error) {
	current, err := observeNvmetTargetUnlocked(root, portID, nqn)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	if !current.Present {
		return NvmetTargetFacts{}, sequenceOutcome{}, errs.E(errs.CodeNotFound, "nvmet subsystem is absent", "nqn", nqn)
	}
	if !factsHaveACL(current, hostNQN) {
		// ACL 已缺席、记录仍 granted 的收敛路径（naslo-y1ndq）：撤一条
		// 已经不存在的链接是幂等的收敛动作，不是失败。旧读法在这里
		// NOT_FOUND，产品记录永远停在 granted，Revoke/TearDown 再也走不
		// 下去（ReconcileRecords 只报 ACL_MISSING 无出路）。收敛路径照样
		// 跑持久化腿（旧快照可能仍序列化着这条 ACL），但允许快照字节不变
		// ——内核态与请求态一致，没有新事实可记。
		oldDigest, err := beforeNvmetMutation(persistencePath)
		if err != nil {
			return NvmetTargetFacts{}, sequenceOutcome{}, err
		}
		// 残留的孤儿 host 对象一并收尾（上一轮清理失败的残留形状）。
		if err := removeOrphanNvmetHost(root, hostNQN); err != nil {
			return nvmetLandedUncertain(oldDigest, fmt.Sprintf("nvmet host object cleanup after convergent revoke failed: %v", err))
		}
		return current, sequenceOutcome{Digest: oldDigest, Converged: true}, nil
	}
	oldDigest, err := beforeNvmetMutation(persistencePath)
	if err != nil {
		return NvmetTargetFacts{}, sequenceOutcome{}, err
	}
	link := filepath.Join(root, "subsystems", nqn, "allowed_hosts", hostNQN)
	if err := os.Remove(link); err != nil {
		return nvmetApplyFailure(oldDigest, false, "revoke host", err)
	}
	facts, err := observeNvmetTargetUnlocked(root, portID, nqn)
	if err != nil || factsHaveACL(facts, hostNQN) {
		return nvmetLandedUncertain(oldDigest, "allowed-host link remained after revoke")
	}
	// 实机钉测（naslo-hk3x）：configfs 的 hosts/<nqn> 全局对象在 allowed_hosts
	// 链接撤销后仍留驻，nvmetcli save 会把它逐次序列化进快照——不清理则
	// configfs 与快照永不回到空态。无引用时顺带删除；删除失败按 UNCERTAIN
	// 交付（requested fact 已证明，残留证据不可收割）。
	if err := removeOrphanNvmetHost(root, hostNQN); err != nil {
		return nvmetLandedUncertain(oldDigest, fmt.Sprintf("nvmet host object cleanup after revoke failed: %v", err))
	}
	return facts, sequenceOutcome{Digest: oldDigest}, nil
}

// removeOrphanNvmetHost removes the global hosts/<nqn> configfs object once no
// subsystem links it anymore. Removal is proven by a fresh read-back; a host
// object still referenced by any allowed_hosts entry is kept untouched.
func removeOrphanNvmetHost(root, hostNQN string) error {
	hostPath := filepath.Join(root, "hosts", hostNQN)
	if _, err := os.Lstat(hostPath); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	subsystems, err := os.ReadDir(filepath.Join(root, "subsystems"))
	if err != nil {
		return err
	}
	for _, subsystem := range subsystems {
		if !subsystem.IsDir() {
			continue
		}
		allowedRoot := filepath.Join(root, "subsystems", subsystem.Name(), "allowed_hosts")
		entries, err := os.ReadDir(allowedRoot)
		if errors.Is(err, os.ErrNotExist) {
			continue
		} else if err != nil {
			return err
		}
		for _, entry := range entries {
			if verifyConfigfsLink(filepath.Join(allowedRoot, entry.Name()), hostPath) == nil {
				return nil // 仍有子系统引用：对象保持原样
			}
		}
	}
	if err := os.Remove(hostPath); err != nil {
		return err
	}
	if _, err := os.Lstat(hostPath); errors.Is(err, os.ErrNotExist) {
		return nil
	} else if err != nil {
		return err
	}
	return fmt.Errorf("host object %q remained after removal", hostNQN)
}

func observeNvmetTarget(root, portID, nqn string) (NvmetTargetFacts, error) {
	nvmetSequenceMu.Lock()
	defer nvmetSequenceMu.Unlock()
	return observeNvmetTargetUnlocked(root, portID, nqn)
}

func observeNvmetTargetUnlocked(root, portID, nqn string) (NvmetTargetFacts, error) {
	if err := checkNvmetRoot(root); err != nil {
		return NvmetTargetFacts{}, err
	}
	path := filepath.Join(root, "subsystems", nqn)
	info, err := os.Lstat(path)
	if errors.Is(err, os.ErrNotExist) {
		link := filepath.Join(root, "ports", portID, "subsystems", nqn)
		if _, linkErr := os.Lstat(link); errors.Is(linkErr, os.ErrNotExist) {
			return NvmetTargetFacts{NQN: nqn, Present: false}, nil
		} else if linkErr != nil {
			return NvmetTargetFacts{}, nvmetReadError(link, linkErr)
		}
		return NvmetTargetFacts{}, nvmetUncertain("port links to an absent subsystem")
	} else if err != nil {
		return NvmetTargetFacts{}, nvmetReadError(path, err)
	}
	if err != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
		return NvmetTargetFacts{}, nvmetUncertain("subsystem path is not a configfs directory")
	}
	link := filepath.Join(root, "ports", portID, "subsystems", nqn)
	if err := verifyConfigfsLink(link, path); err != nil {
		return NvmetTargetFacts{}, nvmetUncertain("subsystem exists but its configured port link cannot be proven: " + err.Error())
	}
	facts := NvmetTargetFacts{NQN: nqn, Present: true}
	nsRoot := filepath.Join(path, "namespaces")
	namespaces, err := os.ReadDir(nsRoot)
	if err != nil {
		return NvmetTargetFacts{}, nvmetReadError(nsRoot, err)
	}
	for _, entry := range namespaces {
		if !entry.IsDir() || !nvmetIDPattern.MatchString(entry.Name()) {
			return NvmetTargetFacts{}, nvmetUncertain("namespace tree contains an entry outside the numeric namespace-id shape")
		}
		id64, err := strconv.ParseUint(entry.Name(), 10, 32)
		if err != nil || id64 == 0 {
			return NvmetTargetFacts{}, nvmetUncertain("namespace tree contains an invalid namespace id")
		}
		nsPath := filepath.Join(nsRoot, entry.Name())
		enabled, err := readNvmetAttr(nsPath, "enable")
		if err != nil {
			return NvmetTargetFacts{}, nvmetReadError(filepath.Join(nsPath, "enable"), err)
		}
		backing, err := readNvmetAttr(nsPath, "device_path")
		if err != nil {
			return NvmetTargetFacts{}, nvmetReadError(filepath.Join(nsPath, "device_path"), err)
		}
		if enabled != "1" {
			return NvmetTargetFacts{}, nvmetUncertain("namespace exists but is not enabled; state is not a mapped product fact")
		}
		facts.LUNs = append(facts.LUNs, NvmetLUNFact{NSID: uint32(id64), Backing: backing})
	}
	allowedRoot := filepath.Join(path, "allowed_hosts")
	hosts, err := os.ReadDir(allowedRoot)
	if err != nil {
		return NvmetTargetFacts{}, nvmetReadError(allowedRoot, err)
	}
	for _, host := range hosts {
		if err := validateNvmetNQN(host.Name()); err != nil {
			return NvmetTargetFacts{}, nvmetUncertain("allowed-host tree contains an unsafe host NQN")
		}
		if err := verifyConfigfsLink(filepath.Join(allowedRoot, host.Name()), filepath.Join(root, "hosts", host.Name())); err != nil {
			return NvmetTargetFacts{}, nvmetUncertain("allowed-host entry is not a proven configfs host link: " + err.Error())
		}
		facts.ACLs = append(facts.ACLs, host.Name())
	}
	sort.Slice(facts.LUNs, func(i, j int) bool { return facts.LUNs[i].NSID < facts.LUNs[j].NSID })
	sort.Strings(facts.ACLs)
	return facts, nil
}

func gateNvmetBacking(roots []string, path, kind string) error {
	if strings.ContainsRune(path, 0) || filepath.Clean(path) != path {
		return gateRefuse(ReasonNvmetObjectInvalid, "backing path must be an absolute canonical path")
	}
	resolved, err := filepath.EvalSymlinks(path)
	if err != nil {
		return gateRefuse(ReasonNvmetObjectInvalid, "backing path %q cannot be resolved: %v", path, err)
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
		return gateRefuse(ReasonNvmetObjectInvalid, "backing path %q is outside the configured device roots", path)
	}
	if resolved != path {
		return gateRefuse(ReasonNvmetObjectInvalid, "backing path %q is not canonical; resolve it before mapping", path)
	}
	fi, err := os.Stat(resolved)
	if err != nil {
		return gateRefuse(ReasonNvmetObjectInvalid, "backing path %q cannot be stated: %v", path, err)
	}
	switch kind {
	case "file":
		if !fi.Mode().IsRegular() {
			return gateRefuse(ReasonNvmetObjectInvalid, "file backing %q is not a regular file", path)
		}
		// naslo-8u98：零长文件在零效应期确定性拒绝（词形对照 targetcli 族
		// gateTargetcliBacking 的 Size==0 门）。放行到 enable 才被内核拒绝
		// 时 namespace 目录已建，只能折 UNCERTAIN。
		if fi.Size() == 0 {
			return gateRefuse(ReasonNvmetObjectInvalid, "file backing %q is empty; nvmet refuses zero-size backing files", path)
		}
	case "block-device":
		if fi.Mode()&os.ModeDevice == 0 || fi.Mode()&os.ModeCharDevice != 0 {
			return gateRefuse(ReasonNvmetObjectInvalid, "block backing %q is not a block device", path)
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
				return errs.E(errs.CodeDependencyBlocked, "nvmet block backing is mounted or used as swap",
					"reason", ReasonNvmetBackingOccupied, "backing", path)
			}
			return err
		}
	}
	return nil
}

func pathWithin(root, path string) bool {
	rel, err := filepath.Rel(root, path)
	return err == nil && rel != ".." && !strings.HasPrefix(rel, ".."+string(filepath.Separator))
}

func nvmetBackingUse(root, backing, currentNQN string, nsid uint32) (string, bool, error) {
	subsystems, err := os.ReadDir(filepath.Join(root, "subsystems"))
	if err != nil {
		return "", false, nvmetReadError(filepath.Join(root, "subsystems"), err)
	}
	for _, subsystem := range subsystems {
		subsystemPath := filepath.Join(root, "subsystems", subsystem.Name())
		info, statErr := os.Lstat(subsystemPath)
		if statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
			return "", false, nvmetUncertain("subsystem tree contains an entry that is not a readable configfs directory")
		}
		dir := filepath.Join(subsystemPath, "namespaces")
		entries, err := os.ReadDir(dir)
		if err != nil {
			return "", false, nvmetReadError(dir, err)
		}
		for _, entry := range entries {
			if !nvmetIDPattern.MatchString(entry.Name()) {
				return "", false, nvmetUncertain("namespace tree contains an unrecognized entry during backing conflict scan")
			}
			id64, parseErr := strconv.ParseUint(entry.Name(), 10, 32)
			namespacePath := filepath.Join(dir, entry.Name())
			info, statErr := os.Lstat(namespacePath)
			if parseErr != nil || id64 == 0 || strconv.FormatUint(id64, 10) != entry.Name() || statErr != nil || !info.IsDir() || info.Mode()&os.ModeSymlink != 0 {
				return "", false, nvmetUncertain("namespace tree contains an unrecognized configfs namespace entry")
			}
			if subsystem.Name() == currentNQN && uint32(id64) == nsid {
				continue
			}
			used, err := readNvmetAttr(namespacePath, "device_path")
			if err != nil {
				return "", false, nvmetReadError(filepath.Join(namespacePath, "device_path"), err)
			}
			same, err := sameBackingIdentity(used, backing)
			if err != nil {
				return "", false, nvmetUncertain("existing nvmet namespace backing identity is unreadable: " + err.Error())
			}
			if same {
				return used, true, nil
			}
		}
	}
	return "", false, nil
}

func sameBackingIdentity(left, right string) (bool, error) {
	l, err := statBackingID(left)
	if err != nil {
		return false, err
	}
	r, err := statBackingID(right)
	if err != nil {
		return false, err
	}
	return l.same(r)
}

func beforeNvmetMutation(path string) (string, error) {
	status, err := inspectNvmetConfig(path)
	if err != nil {
		return "", err
	}
	return status.SHA256, nil
}

func inspectNvmetConfig(path string) (NvmetConfigStatus, error) {
	if !filepath.IsAbs(path) || filepath.Clean(path) != path || filepath.Base(path) != "config.json" {
		return NvmetConfigStatus{}, errs.E(errs.CodeDependencyBlocked,
			"nvmet persistence path must be a clean absolute config.json path", "reason", ReasonNvmetConfigUnverified)
	}
	if err := checkNoSymlinkPath(filepath.Dir(path), true); err != nil {
		return NvmetConfigStatus{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("nvmet persistence directory %q is unsafe or unavailable: %v", filepath.Dir(path), err),
			"reason", ReasonNvmetConfigUnverified)
	}
	if info, err := os.Lstat(path); err == nil {
		stat, ok := info.Sys().(*syscall.Stat_t)
		if info.Mode()&os.ModeSymlink != 0 || !info.Mode().IsRegular() || info.Mode().Perm()&0o022 != 0 ||
			!ok || (int(stat.Uid) != os.Geteuid() && stat.Uid != 0) {
			return NvmetConfigStatus{}, errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("nvmet persistence file %q is not a private helper-owned regular file", path),
				"reason", ReasonNvmetConfigUnverified)
		}
	} else if !errors.Is(err, os.ErrNotExist) {
		return NvmetConfigStatus{}, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("cannot inspect nvmet persistence file %q: %v", path, err),
			"reason", ReasonNvmetConfigUnverified)
	}
	raw, err := os.ReadFile(path)
	if errors.Is(err, os.ErrNotExist) {
		return NvmetConfigStatus{}, nil
	}
	if err != nil {
		return NvmetConfigStatus{}, errs.E(errs.CodeDependencyBlocked, fmt.Sprintf("cannot read nvmet persistence file %q: %v", path, err), "reason", ReasonNvmetConfigUnverified)
	}
	sum := sha256.Sum256(raw)
	return NvmetConfigStatus{Present: true, Bytes: len(raw), SHA256: hex.EncodeToString(sum[:])}, nil
}

func readNvmetAttr(dir, name string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, name))
	if err != nil {
		return "", err
	}
	return strings.TrimSpace(string(raw)), nil
}

func writeNvmetAttr(dir, name, value string) error {
	f, err := os.OpenFile(filepath.Join(dir, name), os.O_WRONLY, 0)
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

func verifyConfigfsLink(link, want string) error {
	got, err := os.Readlink(link)
	if err != nil {
		return err
	}
	if !filepath.IsAbs(got) {
		got = filepath.Join(filepath.Dir(link), got)
	}
	got, err = filepath.EvalSymlinks(got)
	if err != nil {
		return err
	}
	want, err = filepath.EvalSymlinks(want)
	if err != nil {
		return err
	}
	if filepath.Clean(got) != filepath.Clean(want) {
		return fmt.Errorf("link %q resolves to %q, want %q", link, got, want)
	}
	return nil
}

func nvmetReadError(path string, err error) error {
	return errs.E(errs.CodeOperationUncertain, fmt.Sprintf("nvmet configfs read of %q failed: %v", path, err), "reason", ReasonNvmetConfigUnverified)
}

func nvmetUncertain(message string) error {
	return errs.E(CodeInvocationUncertain, message, "reason", ReasonNvmetConfigUnverified)
}

// nvmetApplyFailure 把一次 Apply 内的失败按「configfs 是否已变更」打包成
// 三元组（naslo-y1ndq）：changed=true 携带 Landed 标记，execute 仍会重写
// 快照，避免重启从旧快照复活已落的变更；changed=false 是零效应拒绝，绝不
// 触碰快照。
func nvmetApplyFailure(oldDigest string, changed bool, operation string, err error) (NvmetTargetFacts, sequenceOutcome, error) {
	return NvmetTargetFacts{}, sequenceOutcome{Digest: oldDigest, Landed: changed}, nvmetApplyError(changed, operation, err)
}

// nvmetLandedUncertain 是「变更已落、收尾证据不可收割」的三元组：持久化
// 腿仍要跑（快照必须反映已落内核态），错误随后折 UNCERTAIN。
func nvmetLandedUncertain(oldDigest, message string) (NvmetTargetFacts, sequenceOutcome, error) {
	return NvmetTargetFacts{}, sequenceOutcome{Digest: oldDigest, Landed: true}, nvmetUncertain(message)
}

func nvmetApplyError(changed bool, operation string, err error) error {
	if changed {
		return nvmetUncertain(fmt.Sprintf("nvmet %s failed after configfs changed: %v", operation, err))
	}
	if errors.Is(err, os.ErrExist) {
		return errs.E(errs.CodeAlreadyExists, fmt.Sprintf("nvmet %s conflicts with an existing configfs object", operation))
	}
	return errs.E(errs.CodeDependencyBlocked, fmt.Sprintf("nvmet %s was refused by configfs: %v", operation, err), "reason", ReasonNvmetConfigUnverified)
}

func factsHaveNSID(f NvmetTargetFacts, id uint32) bool {
	for _, item := range f.LUNs {
		if item.NSID == id {
			return true
		}
	}
	return false
}

func factsHaveLUN(f NvmetTargetFacts, id uint32, backing string) bool {
	for _, item := range f.LUNs {
		if item.NSID == id && item.Backing == backing {
			return true
		}
	}
	return false
}

func factsHaveACL(f NvmetTargetFacts, host string) bool {
	for _, item := range f.ACLs {
		if item == host {
			return true
		}
	}
	return false
}
