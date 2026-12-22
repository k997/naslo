package helper

// fstab 持久化动作族(naslo-te0):把"挂载持久化"的落盘腿收进编译期
// 命令面——fstab.add / fstab.remove。与 file.write 同族形态:不 spawn
// 子进程,直做受控文件写(受限根白名单 + 原子写 + 读回复核),在其上
// 加两条 fstab 专属纪律:
//   - 乐观并发前置:payload 必须携带 expectedHash(调用方观察到的当前
//     内容的 sha256)。摘要核对两道(naslo-jyr5):观察期(Plan,pre-spawn
//     门)与效应期(落盘前,同族互斥内紧贴备份写入)各重读一次并比对,
//     内容已变 → typed 拒绝(§4.3:拒绝基于过期观察的提交,绝不盲写);
//     同族串行使携带同一 expectedHash 的并发提交恰一落盘一拒绝;
//   - 备份先行:任何实际改动先把原始内容写到同目录
//     <path>.naslo-<timestamp>.bak(0600 内容、沿用原文件权限位),
//     备份成功后才动 fstab 本体——"保存轻量备份 → 执行变更"
//     (§4.3 局部流程)。无改动(changed=false)不落备份、不动文件。
//
// 编辑本体复用 fstab.go 的纯函数(局部修改目标行、逐字节保留未知行):
// 命令面只负责"看真"与"落盘",编辑语义在纯函数里测试。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"sync"
	"time"
)

// 动作名(wire-stable)。
const (
	ActionFstabAdd    = "fstab.add"
	ActionFstabRemove = "fstab.remove"
)

// 稳定的 fstab 族落盘侧 reason token(编辑侧 token 见 fstab.go)。
const (
	// ReasonFstabUnreadable:当前内容读不到——fstab 不存在/无权限/IO 错误。
	// 编辑的前置观察失败即 fail-closed 拒绝,绝不"当作空文件"落盘。
	ReasonFstabUnreadable = "FSTAB_UNREADABLE"
	// ReasonFstabStale:expectedHash 与当前内容不符——外部已改动,调用方
	// 的观察过期(REPLAN:重新观察后基于新内容重提交)。
	ReasonFstabStale = "FSTAB_STALE"
	// ReasonFstabTooLarge:当前内容超过有界预算(512 KiB),拒绝编辑。
	ReasonFstabTooLarge = "FSTAB_TOO_LARGE"
	// ReasonFstabNameInvalid:目标文件名不是 "fstab"——本动作族只编辑
	// fstab 文件,不接受任意路径写(file.write 的白名单才是通用落盘面)。
	ReasonFstabNameInvalid = "FSTAB_NAME_INVALID"
	// ReasonFstabHashInvalid:expectedHash 形状非法(必须 64 位小写十六进制;
	// 缺失=无前置条件的盲写,同样拒绝)。
	ReasonFstabHashInvalid = "FSTAB_HASH_INVALID"
)

// hashPattern 是 expectedHash 的封闭形状:64 位小写十六进制(sha256 hex)。
var hashPattern = regexp.MustCompile(`^[0-9a-f]{64}$`)

// maxFstabBackups 是单个 fstab 目标的备份保留上限(naslo-d1a 项7):每次
// 实际改动落一份 <path>.naslo-<ts>.bak,超出上限时最老的先淘汰——编辑面
// 的轮转保留策略,备份历史有界,不再无限累积。
const maxFstabBackups = 8

// FstabAddPayload 是 fstab.add 的 typed payload。Device/MountPoint/FSType/
// Options 定义目标条目;Dump/Pass 空 = "0"(目标行已存在时保留其原值)。
// ExpectedHash 必填:调用方落盘的当前内容 sha256(乐观并发前置)。
type FstabAddPayload struct {
	Path         string   `json:"path"`
	Device       string   `json:"device"`
	MountPoint   string   `json:"mountPoint"`
	FSType       string   `json:"fsType"`
	Options      []string `json:"options,omitempty"`
	Dump         string   `json:"dump,omitempty"`
	Pass         string   `json:"pass,omitempty"`
	ExpectedHash string   `json:"expectedHash"`
}

// FstabRemovePayload 是 fstab.remove 的 typed payload。
type FstabRemovePayload struct {
	Path         string `json:"path"`
	Device       string `json:"device"`
	MountPoint   string `json:"mountPoint"`
	ExpectedHash string `json:"expectedHash"`
}

// FstabResult 是落盘回执:目标路径、备份路径(仅发生实际改动时非空)、
// 是否发生了改动。
type FstabResult struct {
	Path       string `json:"path"`
	BackupPath string `json:"backupPath,omitempty"`
	Changed    bool   `json:"changed"`
}

// fstab 族读盘 seam(测试注入;生产即 os 文件读取)。
var (
	readFstab = os.ReadFile
	statFstab = os.Stat
)

// fstabWriteMu 是 fstab 落盘的同族进程内互斥(naslo-jyr5):server 每连接
// 独立 goroutine,跨连接的动作并发无互斥——两条携带同一 expectedHash 的
// 并发提交若都靠观察期核对,双双过门、双双写盘,后写者静默覆盖前写者。
// 单锁(不按目标路径分锁):本族只编辑 fstab 文件,落盘稀有,串行代价可
// 忽略;锁内做效应期摘要复核 → 备份 → 本体写,复核与写入之间的窗口对
// 同族关闭。
var fstabWriteMu sync.Mutex

// RegisterFstabFamily 登记 fstab.add / fstab.remove。roots 是受限目录
// 白名单（如 /etc）：全部必须绝对路径，空名单 = 本族不注册（边界陈述：
// 这台 helper 不做 fstab 写）。mountRoots 是 NAS 管理挂载根白名单
// （与 RegisterMountFamily 的 ManagedRoots 同一部署事实，单一来源
// -mount-root）：条目的 mountPoint 必须严格位于至少一根之内——fstab
// 条目是开机 root 挂载的持久化身，开机挂载无任何防遮蔽语义，把任意
// device × 任意 mountPoint 持久化等于把「root 挂任意目录」写进开机
// 脚本；围栏 posture 与 mount.add/agg 族同一裁决（被攻破的调用方不能
// 令 root 持久化挂载管理树外目标）。空表 = 本族不注册（无围栏不开放）。
// 领域侧合法流（SettleMount/RemoveMount）的挂载点恒在管理根内，围栏
// 与合法流兼容。注册项共享同一份清洗后的 roots 闭包。
// 任一根与已登记的 file.write 根交叠的拒绝方向与写侧同向（naslo-d1a 项6
// 裁决:写根是 fstab 根的祖先或相等——fstab 本体与备份落进通用写面、
// 绕过本族 CAS+备份纪律——才是启动配置错误;fstab 根覆盖写根是安全形
// 状:fstab 本体与备份都落在 fstab 根直下,严格嵌套的写根触不到它们,
// naslo-t55k 生产 flag 形状 fstab-root /etc + write-root /etc/systemd/
// network 即此）。两族无论谁先注册,拒绝判定同向同果(与注册顺序无关);
// typed HELPER_CONFIG_INVALID 拒绝。
func (r *Registry) RegisterFstabFamily(roots, mountRoots []string) ([]string, error) {
	if len(roots) == 0 || len(mountRoots) == 0 {
		return nil, nil
	}
	cleaned := make([]string, 0, len(roots))
	for _, root := range roots {
		if !filepath.IsAbs(root) {
			return nil, errsConfig(fmt.Sprintf("fstab root %q must be an absolute path", root))
		}
		cleaned = append(cleaned, filepath.Clean(root))
	}
	mountCleaned := make([]string, 0, len(mountRoots))
	for _, root := range mountRoots {
		if !filepath.IsAbs(root) {
			return nil, errsConfig(fmt.Sprintf("managed mount root %q must be an absolute path", root))
		}
		mountCleaned = append(mountCleaned, filepath.Clean(root))
	}
	if err := refuseRootOverlap(r.writeRoots, cleaned, "write", "fstab"); err != nil {
		return nil, err
	}
	r.fstabRoots = append(r.fstabRoots, cleaned...)
	register(r, TypedSpec[FstabAddPayload]{
		Name: ActionFstabAdd,
		Validate: func(p *FstabAddPayload) error {
			return p.validate()
		},
		Gates: []func(*FstabAddPayload) error{
			func(p *FstabAddPayload) error { return gateFstabPath(cleaned, p.Path) },
			func(p *FstabAddPayload) error { return gateFstabMountPoint(p.MountPoint, mountCleaned) },
		},
		Plan: func(p *FstabAddPayload) (effect, error) {
			obs, err := observeFstab(p.Path, p.ExpectedHash)
			if err != nil {
				return effect{}, err
			}
			entry := FstabEntry{
				Device:     p.Device,
				MountPoint: p.MountPoint,
				FSType:     p.FSType,
				Options:    p.Options,
				Dump:       p.Dump,
				Pass:       p.Pass,
			}
			newContent, changed, err := FstabAdd(obs.content, entry)
			if err != nil {
				return effect{}, err
			}
			return obs.planWrite(cleaned, newContent, changed)
		},
	})
	register(r, TypedSpec[FstabRemovePayload]{
		Name: ActionFstabRemove,
		Validate: func(p *FstabRemovePayload) error {
			return p.validate()
		},
		Gates: []func(*FstabRemovePayload) error{
			func(p *FstabRemovePayload) error { return gateFstabPath(cleaned, p.Path) },
			func(p *FstabRemovePayload) error { return gateFstabMountPoint(p.MountPoint, mountCleaned) },
		},
		Plan: func(p *FstabRemovePayload) (effect, error) {
			obs, err := observeFstab(p.Path, p.ExpectedHash)
			if err != nil {
				return effect{}, err
			}
			newContent, changed, err := FstabRemove(obs.content, p.Device, p.MountPoint)
			if err != nil {
				return effect{}, err
			}
			return obs.planWrite(cleaned, newContent, changed)
		},
	})
	return []string{ActionFstabAdd, ActionFstabRemove}, nil
}

// validate 是 fstab.add 的词形/词表校验(路径、条目字段、前置哈希形状)。
func (p *FstabAddPayload) validate() error {
	if err := validateFstabPayloadShape(p.Path, p.ExpectedHash); err != nil {
		return err
	}
	return ValidateFstabEntry(FstabEntry{
		Device:     p.Device,
		MountPoint: p.MountPoint,
		FSType:     p.FSType,
		Options:    p.Options,
		Dump:       p.Dump,
		Pass:       p.Pass,
	})
}

// validate 是 fstab.remove 的词形校验。
func (p *FstabRemovePayload) validate() error {
	if err := validateFstabPayloadShape(p.Path, p.ExpectedHash); err != nil {
		return err
	}
	return validateFstabRefs(p.Device, p.MountPoint)
}

// validateFstabPayloadShape 钉住两动作共有的字段形状:目标是绝对路径
// 且基名必须为 "fstab"(本族只编辑 fstab 文件),expectedHash 必须是
// 64 位小写十六进制摘要。
func validateFstabPayloadShape(path, expectedHash string) error {
	if err := validateMountPath(path, "path"); err != nil {
		return err
	}
	if filepath.Base(path) != "fstab" {
		return fstabRefuse(ReasonFstabNameInvalid,
			"target %q is not named \"fstab\": this action family edits fstab files only", path)
	}
	if !hashPattern.MatchString(expectedHash) {
		return fstabRefuse(ReasonFstabHashInvalid,
			"expectedHash must be 64 lowercase hex characters (the caller's observed content digest); a write without that precondition is blind")
	}
	return nil
}

// gateFstabPath 复用受控文件写的受限根门(链上符号链接/world 可写
// 目录/缺席父目录全部 typed 拒链)。
func gateFstabPath(roots []string, path string) error {
	return gateWritePath(roots, filepath.Clean(path))
}

// gateFstabMountPoint 是 fstab 条目 mountPoint 的管理根围栏(与
// gateMountAddTarget 同一 posture、同一部署事实):fstab 条目是开机
// root 挂载的持久化身,开机挂载无防遮蔽语义,围栏把可持久化的挂载点
// 收窄到 NAS 管理挂载树内。词形判定与 pathInManagedRoots 一致。
func gateFstabMountPoint(mountPoint string, mountRoots []string) error {
	if !pathInManagedRoots(mountPoint, mountRoots) {
		return fstabRefuse(ReasonTargetNotManaged,
			"fstab mount point %q is outside the managed mount roots %v; the helper only persists mounts inside the roots it manages", mountPoint, mountRoots)
	}
	return nil
}

// fstabObservation 是 Plan 阶段对目标文件的一次真实观察:内容、摘要
// 前置校验通过后的原始字节与可沿用的权限位。expectedHash 随观察携带,
// 供效应期摘要复核(naslo-jyr5)——观察与写入之间没有互斥的窗口里内容
// 可能已被并发编辑改变。
type fstabObservation struct {
	path         string
	content      string
	mode         uint32
	expectedHash string
}

// observeFstab 是落盘前的全部读侧门:读取当前内容(fail-closed:读不到
// 就是拒绝,不当空文件)、大小封顶、摘要 CAS、权限位核查。全部发生在
// 任何持久写之前(pre-spawn 全门纪律)。
func observeFstab(path, expectedHash string) (fstabObservation, error) {
	raw, err := readFstab(path)
	if err != nil {
		return fstabObservation{}, fstabRefuse(ReasonFstabUnreadable,
			"cannot read current fstab at %q (the edit's base observation is missing): %v", path, err)
	}
	if len(raw) > maxWriteContentBytes {
		return fstabObservation{}, fstabRefuse(ReasonFstabTooLarge,
			"fstab at %q is %d bytes, beyond the %d byte editing budget", path, len(raw), maxWriteContentBytes)
	}
	content := string(raw)
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != expectedHash {
		return fstabObservation{}, fstabRefuse(ReasonFstabStale,
			"fstab at %q changed under the caller (digest %s…, observed %s…): re-observe and resubmit",
			path, truncateHex(expectedHash), truncateHex(got))
	}
	fi, err := statFstab(path)
	if err != nil {
		return fstabObservation{}, fstabRefuse(ReasonFstabUnreadable,
			"fstab at %q vanished between read and stat: %v", path, err)
	}
	mode := fi.Mode()
	if !mode.IsRegular() {
		return fstabObservation{}, fstabRefuse(ReasonFstabUnreadable,
			"fstab at %q is not a regular file", path)
	}
	if mode.Perm()&0o022 != 0 {
		return fstabObservation{}, fstabRefuse(ReasonModeUnsafe,
			"fstab at %q is group/world writable (mode %s); refusing to edit an unprotected file", path, mode.Perm())
	}
	return fstabObservation{path: path, content: content, mode: uint32(mode.Perm()), expectedHash: expectedHash}, nil
}

// recheckDigest 是效应期的摘要复核(naslo-jyr5 第二道,observeFstab 的
// pre-spawn 门是第一道):紧贴备份写入之前重读目标并比对 expectedHash
// ——不符即 FSTAB_STALE(基于过期观察的提交,REPLAN),零落盘。必须在
// fstabWriteMu 持有期间调用,复核与写入之间的窗口才对同族关闭。
func (o fstabObservation) recheckDigest() error {
	raw, err := readFstab(o.path)
	if err != nil {
		return fstabRefuse(ReasonFstabUnreadable,
			"cannot re-read fstab at %q before writing (the effect-time digest recheck is blind): %v", o.path, err)
	}
	sum := sha256.Sum256(raw)
	if got := hex.EncodeToString(sum[:]); got != o.expectedHash {
		return fstabRefuse(ReasonFstabStale,
			"fstab at %q changed between observation and effect (digest %s…, now %s…): re-observe and resubmit",
			o.path, truncateHex(o.expectedHash), truncateHex(got))
	}
	return nil
}

// planWrite 把"写备份 → 写新内容"渲染成 direct effect。changed=false
// 是零副作用幂等回执:不落备份、不动目标,只报告现状。落盘走 fd 锚定
// 的 writeFileAtomicSecure(naslo-2q1x,actions_filewrite.go 同款):门
// (路径观察)到效应之间的父目录符号链接替换窗口由效应期的逐段
// O_NOFOLLOW 目录 fd 关闭,不再按路径解析任何目录组件。
func (o fstabObservation) planWrite(roots []string, newContent string, changed bool) (effect, error) {
	if !changed {
		return effect{direct: func(context.Context) (any, error) {
			return FstabResult{Path: o.path, Changed: false}, nil
		}}, nil
	}
	backupPath := fmt.Sprintf("%s.naslo-%s.bak", o.path, time.Now().UTC().Format("20060102T150405.000000000Z"))
	contentBytes := []byte(newContent)
	originalBytes := []byte(o.content)
	return effect{direct: func(ctx context.Context) (any, error) {
		// 同族串行 + 效应期摘要复核(naslo-jyr5):锁内先复核(不符即
		// FSTAB_STALE,零落盘)再写,两条同 expectedHash 的并发提交恰一
		// 落盘一拒绝,后写者不再静默覆盖前写者。
		fstabWriteMu.Lock()
		defer fstabWriteMu.Unlock()
		if err := o.recheckDigest(); err != nil {
			return FstabResult{}, err
		}
		// 备份先行:备份写失败 = 主文件未被触碰的确定性失败(无中间态)。
		if _, err := writeFileAtomicSecure(roots, backupPath, originalBytes, 0o600); err != nil {
			return FstabResult{}, err
		}
		if _, err := writeFileAtomicSecure(roots, o.path, contentBytes, o.mode); err != nil {
			return FstabResult{}, err
		}
		// 保留策略(naslo-d1a 项7):新备份已落,把本目标的历史备份轮转到
		// maxFstabBackups 份,最老的先淘汰。卫生性 best-effort:淘汰失败
		// 不改变本次已提交的编辑结局(主写已成功,报成功是事实),下一轮
		// 改动重试轮转。
		pruneFstabBackups(o.path)
		return FstabResult{Path: o.path, BackupPath: backupPath, Changed: true}, nil
	}}, nil
}

// pruneFstabBackups 把目标 path 的 <path>.naslo-*.bak 备份轮转到保留
// maxFstabBackups 份最新(文件名的 UTC 定宽时间戳使字典序=时间序,最老
// 的先淘汰)。仅触碰本目标的备份文件名形态;错误忽略(见 planWrite)。
func pruneFstabBackups(path string) {
	dir := filepath.Dir(path)
	prefix := filepath.Base(path) + ".naslo-"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return
	}
	var baks []string
	for _, e := range entries {
		if name := e.Name(); strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".bak") {
			baks = append(baks, filepath.Join(dir, name))
		}
	}
	if len(baks) <= maxFstabBackups {
		return
	}
	sort.Strings(baks)
	for _, stale := range baks[:len(baks)-maxFstabBackups] {
		_ = os.Remove(stale)
	}
}

// truncateHex 取摘要前 12 位进错误文本(诊断信息,不泄露完整内容形态)。
func truncateHex(hexStr string) string {
	if len(hexStr) > 12 {
		return hexStr[:12]
	}
	return hexStr
}
