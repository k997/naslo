package recovery

// cleanup.go — 卸载面的 NAS 创建资源盘点与逐项确认清理(naslo-so9.4)。
//
// 契约(architecture.md §13):「卸载默认只移除 NAS 自身;cleanup 必须
// 逐项确认,只清理能证明 NAS 创建且可安全删除的痕迹,保留用户数据和
// 外部配置」;02-requirements §14:「清理 NAS 创建资源必须是明确
// cleanup 操作,并依据资源 ownership」。
//
// ownership 裁决(删除资源 ≠ 删除数据,工程纪律原则 8):
//   - fstab 条目:NAS 创建的充分证据 = mount_records 台账 APPLIED 行与
//     fstab managed 行按 (device, mount_point) 双字段精确命中(台账是
//     §3.2 创建归属轴的权威记录;PENDING 从未落盘、REMOVED 已撤,都
//     没有宿主效应)。判定与执行都复用 helper.FstabRemove 纯函数——
//     盘点 dry-run 与落盘同一把尺子;局部写保证外部行/opaque 行逐字节
//     保留。
//   - fstab 备份:helper 动作族的落盘命名 <fstab>.naslo-<UTC时间戳>.bak
//     (actions_fstab.go planWrite)是 NAS 创建的充分命名证据,不依赖库。
//   - 台账不可读 = 归属证据缺席:全部 fstab 条目按"无证据"保留并显式
//     警告,绝不退回按行形状猜 ownership(诚实降级,拒绝 fail-open,
//     原则 5)。
//   - 永久保留:无台账命中的条目(用户/外部写的,即使形状与 NAS 写的
//     完全一致——形状不是归属)、opaque 行、外部 *.bak、数据目录内
//     用户数据面;apps/apps-compose 只盘点引用(App 生命周期归
//     naslo-6xx.2,本面不执行 compose down、不删应用数据)。
//
// NAS 自身(四程序/四单元/运行时目录/令牌/账号)归 scripts/uninstall.sh
// 的默认移除面(so9.3 已落;两进程形态 naslo-mht4),本面不重复——本面只补
// 需要 ownership 判断的资源。SQL 读面按 layout.go 同一纪律原样复述(v009
// 迁移的建表列 + storage mountpersist.go ListMountRecords 的读面;archtest
// 规则 (a) 禁止 domain 包互 import,故不复用调用而以列清单对齐 + 真库钉测
// 钉住)。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/configarchive"
	"naslo/internal/errs"
	"naslo/internal/helper"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// CleanupStatus 是一条资源事实的处置分类(封闭词表)。
type CleanupStatus string

const (
	// CleanupRemove:能证明 NAS 创建,确认(-confirm)后移除。
	CleanupRemove CleanupStatus = "CLEANUP"
	// CleanupRetained:无归属证据或外部/用户数据——永久保留,显式列出。
	CleanupRetained CleanupStatus = "RETAINED"
	// CleanupNoEffect:台账有声明但宿主上无对应效应(从未落盘/已撤)——
	// 无需动作,如实呈报。
	CleanupNoEffect CleanupStatus = "NO_EFFECT"
	// CleanupInventoryOnly:只盘点引用,动作归其它票(6xx.2 App 卸载)。
	CleanupInventoryOnly CleanupStatus = "INVENTORY_ONLY"
)

// 资源种类词汇(CleanupItem.Kind)。
const (
	// KindFstabEntry:fstab 里的一条挂载条目(台账命中或外部)。
	KindFstabEntry = "fstab-entry"
	// KindFstabBackup:NAS 命名标记的 fstab 编辑备份。
	KindFstabBackup = "fstab-backup"
	// KindAppComposeRef:数据目录内的应用面引用(只盘点)。
	KindAppComposeRef = "app-compose-ref"
)

// CleanupItem 是一条资源事实。
type CleanupItem struct {
	Kind       string        `json:"kind"`
	Status     CleanupStatus `json:"status"`
	Path       string        `json:"path,omitempty"` // 文件类资源的绝对路径
	Device     string        `json:"device,omitempty"`
	MountPoint string        `json:"mountPoint,omitempty"`
	Detail     string        `json:"detail,omitempty"`
}

// Key 是条目的稳定身份(测试与对账用):fstab-entry 按
// device|mountpoint,其余按路径。
func (it CleanupItem) Key() string {
	if it.Kind == KindFstabEntry {
		return it.Device + "|" + it.MountPoint
	}
	return it.Path
}

// CleanupPlan 是一次盘点(dry-run,零写入)。
type CleanupPlan struct {
	DataDir   string `json:"dataDir"`
	FSTabPath string `json:"fstabPath"`
	// FSTabAnchor 是 preview 时刻 fstab 内容的 sha256(hex;文件缺席 =
	// anchorAbsent 词面)——ApplyCleanup 执行前复核的决策锚(naslo-hc5x5,
	// 与 Reset 的 digest 锚/RestoreOffline 的 manifest 锚同一裁决)。空值
	// = 无锚(旧形状 plan/构造遗漏):有可撤项时 typed 拒绝要求重新盘点,
	// 绝不无锚执行破坏性撤除。
	FSTabAnchor string        `json:"fstabAnchor,omitempty"`
	DBClass     DBClass       `json:"dbClass"`
	Warnings    []string      `json:"warnings,omitempty"`
	Items       []CleanupItem `json:"items"`
}

// CleanupReceipt 是一次确认执行的回执(只计实际发生的动作)。
type CleanupReceipt struct {
	FSTabEntries int      `json:"fstabEntries"` // 实际撤除的 NAS fstab 条目数
	Backups      int      `json:"backups"`      // 实际移除的 NAS 备份数
	FSTabBackup  string   `json:"fstabBackup,omitempty"`
	Notes        []string `json:"notes,omitempty"`
}

// mountClaim 是 mount_records 行的只读投影。列清单出处:internal/sqlite/
// migrations/v009_mount_persistence.go(建表)+ internal/domain/storage/
// mountpersist.go ListMountRecords(读面);本包不得 import domain/storage
// (archtest 规则 (a)),以真库钉测钉住对齐。
type mountClaim struct {
	UID        string
	Device     string
	MountPoint string
	State      string
}

// 台账状态词汇(v009 CHECK 封闭三值;与 storage.MountState* 同源,
// 本包不 import domain,按 layout.go 纪律原样复述)。
const (
	mountClaimPending = "PENDING"
	mountClaimApplied = "APPLIED"
	mountClaimRemoved = "REMOVED"
)

// PlanCleanup 盘点 NAS 创建资源:零写入,产出逐项分类。fstab 或控制库
// 缺席都是合法现场(对应侧空盘点,不是错误)。
func PlanCleanup(ctx context.Context, dataDir, fstabPath string) (CleanupPlan, error) {
	if strings.TrimSpace(fstabPath) == "" {
		return CleanupPlan{}, errs.E(errs.CodeSchemaInvalid, "cleanup inventory requires the fstab path", "field", "fstabPath")
	}
	plan := CleanupPlan{DataDir: dataDir, FSTabPath: fstabPath}

	// 台账侧:管理控制库分类(与 Inventory 同一分类器)→ 读 APPLIED 声明。
	// 两进程拓扑(§1.1,naslo-mht4 部署迁移):mount_records 台账与 apps
	// 布局归 nas-manager 持有的管理控制库 naslo-manager.db(storage/apps
	// 是 Manager 域),不在 contentd 的 naslo.db 内——dataDir 指 Manager
	// 数据目录(/var/lib/naslo-manager),库文件名用 ManagerDBFileName。
	var claims []mountClaim
	claimsReadable := false
	dbFile := filepath.Join(dataDir, ManagerDBFileName)
	if _, statErr := os.Stat(dbFile); statErr != nil {
		plan.DBClass = DBClassAbsent
		claimsReadable = true // 没有库 = 没有声明(合法现场,不是证据缺席)
	} else {
		status := classifyControlDB(ctx, dbFile)
		plan.DBClass = status.Class
		got, claimErr := listMountClaims(ctx, dbFile)
		if claimErr != nil {
			plan.Warnings = append(plan.Warnings,
				fmt.Sprintf("mount_records unreadable (%s: %v): every fstab entry is treated as unproven and retained; no ownership judgment without the ledger (fail-closed)", status.Class, claimErr))
		} else {
			claims, claimsReadable = got, true
		}
	}

	// fstab 侧:读实际文件(缺席 = 无条目可盘)。决策锚在盘点源上冻结:
	// 锚的原料就是被分类的那份 raw,不是事后重读——分类与锚同一字节流。
	raw, readErr := os.ReadFile(fstabPath)
	switch {
	case readErr == nil:
		sum := sha256.Sum256(raw)
		plan.FSTabAnchor = hex.EncodeToString(sum[:])
		plan.classifyFSTab(string(raw), claims, claimsReadable)
	case os.IsNotExist(readErr):
		plan.FSTabAnchor = anchorAbsent
		plan.Warnings = append(plan.Warnings, fmt.Sprintf("fstab %s absent: no on-disk entries to inventory", fstabPath))
	default:
		return CleanupPlan{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("cannot read fstab at %s: %v", fstabPath, readErr),
			"reason", helper.ReasonFstabUnreadable)
	}

	// 备份侧:命名标记即证据(与 actions_fstab.go pruneFstabBackups 同一
	// 词形:前缀 <base>.naslo- 且后缀 .bak,不经 glob 元字符)。
	for _, p := range nasloBackupPaths(fstabPath) {
		plan.Items = append(plan.Items, CleanupItem{
			Kind: KindFstabBackup, Status: CleanupRemove, Path: p,
			Detail: "NAS 编辑备份(actions_fstab 落盘命名;含编辑前 fstab 原文,0600)",
		})
	}

	// 应用面:只盘点引用,动作归 6xx.2。
	for _, member := range []string{AppsDirName, AppsComposeDirName} {
		p := filepath.Join(dataDir, member)
		if _, err := os.Lstat(p); err == nil {
			plan.Items = append(plan.Items, CleanupItem{
				Kind: KindAppComposeRef, Status: CleanupInventoryOnly, Path: p,
				Detail: "App 生命周期归 naslo-6xx.2(App 卸载):本面只列引用,不 compose down、不删应用数据",
			})
		}
	}
	return plan, nil
}

// classifyFSTab 把 fstab 实际内容对照台账声明逐项分类(纯计算,零写)。
// claimsReadable=false(证据缺席)时全部条目 RETAINED——fail-closed。
func (p *CleanupPlan) classifyFSTab(content string, claims []mountClaim, claimsReadable bool) {
	entries := helper.FstabEntries(content)
	// APPLIED 声明 × managed 行:双字段精确命中 = NAS 创建(CLEANUP);
	// 命不中 = 声明已 stale(条目已不在),NO_EFFECT 如实呈报。
	hitClaims := make(map[string]bool)
	for _, e := range entries {
		if !claimsReadable {
			p.Items = append(p.Items, CleanupItem{
				Kind: KindFstabEntry, Status: CleanupRetained,
				Path: p.FSTabPath, Device: e.Device, MountPoint: e.MountPoint,
				Detail: "台账不可读,归属无法证明——按外部保留(fail-closed)",
			})
			continue
		}
		hit := false
		for _, claim := range claims {
			if claim.State != mountClaimApplied {
				continue
			}
			if claim.Device == e.Device && claim.MountPoint == e.MountPoint {
				hit = true
				hitClaims[claim.UID] = true
				p.Items = append(p.Items, CleanupItem{
					Kind: KindFstabEntry, Status: CleanupRemove,
					Path: p.FSTabPath, Device: e.Device, MountPoint: e.MountPoint,
					Detail: fmt.Sprintf("mount_records APPLIED %s(台账归属;确认后按双字段精确撤条,其余行逐字节保留)", claim.UID),
				})
				break
			}
		}
		if !hit {
			p.Items = append(p.Items, CleanupItem{
				Kind: KindFstabEntry, Status: CleanupRetained,
				Path: p.FSTabPath, Device: e.Device, MountPoint: e.MountPoint,
				Detail: "无台账命中(用户/外部条目;形状相同也不构成归属)——永久保留",
			})
		}
	}
	// 未命中的声明:PENDING(从未落盘)/REMOVED(已撤)/stale APPLIED
	// (条目已被撤)——都没有宿主效应,逐条呈报。
	for _, claim := range claims {
		if claim.State == mountClaimApplied && hitClaims[claim.UID] {
			continue
		}
		p.Items = append(p.Items, CleanupItem{
			Kind: KindFstabEntry, Status: CleanupNoEffect,
			Device: claim.Device, MountPoint: claim.MountPoint,
			Detail: noEffectDetail(claim),
		})
	}
}

// noEffectDetail 解释 NO_EFFECT 的原因(状态词汇与 v009 同源)。
func noEffectDetail(claim mountClaim) string {
	switch claim.State {
	case mountClaimPending:
		return "台账 PENDING:意图从未落盘(SettleMount 才写 fstab)——无宿主效应"
	case mountClaimRemoved:
		return "台账 REMOVED:条目已撤或意图已弃——无宿主效应"
	default:
		return "台账 APPLIED 但 fstab 已无对应条目(被外部或此前清理撤除)——无宿主效应"
	}
}

// listMountClaims 只读拉取全部台账行(列清单见 mountClaim 注)。
func listMountClaims(ctx context.Context, path string) ([]mountClaim, error) {
	q, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		return nil, err
	}
	defer func() { _ = q.Close() }()
	rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListRecoveryMountClaims(ctx)
	if err != nil {
		return nil, err
	}
	var out []mountClaim
	for _, row := range rows {
		out = append(out, mountClaim{UID: row.ID, Device: row.Device, MountPoint: row.MountPoint, State: row.State})
	}
	return out, nil
}

// nasloBackupPaths 列出目标的 NAS 命名备份(与 actions_fstab.go 的
// planWrite 落盘命名、pruneFstabBackups 的词形判定同源:前缀
// <base>.naslo-、后缀 .bak)。ReadDir 而非 filepath.Glob:路径里的
// glob 元字符是数据,不是模式。
func nasloBackupPaths(fstabPath string) []string {
	dir := filepath.Dir(fstabPath)
	prefix := filepath.Base(fstabPath) + ".naslo-"
	entries, err := os.ReadDir(dir)
	if err != nil {
		return nil
	}
	var out []string
	for _, e := range entries {
		if name := e.Name(); strings.HasPrefix(name, prefix) && strings.HasSuffix(name, ".bak") {
			out = append(out, filepath.Join(dir, name))
		}
	}
	return out
}

// ApplyCleanup 执行盘点结论里 Status=CLEANUP 的项(调用方先展示
// dry-run、拿到显式确认;CLI 侧 -confirm 即确认,与 restore/rollback
// 同一约定)。写后必观察:落盘后重读逐字节核对;幂等可重入。
func ApplyCleanup(ctx context.Context, plan CleanupPlan) (CleanupReceipt, error) {
	var receipt CleanupReceipt

	// fstab 条目:全部 NAS 声明在最新内容上一次性撤完(单次备份+单次
	// 原子写;changed 全 false = 现场已清,零副作用幂等回执)。
	removable := removableEntries(plan)
	if len(removable) > 0 {
		// 决策锚(naslo-hc5x5):操作员确认过的 fstab 与现在这份必须是
		// 同一个(Reset 的 digest 锚同一裁决)。锚复核读即执行读——一次
		// 读入既复核锚又供撤除使用,校验与效应之间不留第二扇窗。
		if plan.FSTabAnchor == "" {
			return receipt, errs.E(errs.CodeSchemaInvalid,
				"cleanup requires the previewed fstab anchor as the decision anchor; re-inventory required",
				"field", "fstabAnchor")
		}
		raw, err := os.ReadFile(plan.FSTabPath)
		present := anchorAbsent
		switch {
		case err == nil:
			sum := sha256.Sum256(raw)
			present = hex.EncodeToString(sum[:])
		case !errors.Is(err, fs.ErrNotExist):
			return receipt, fmt.Errorf("cleanup: read fstab at %s: %w", plan.FSTabPath, err)
		}
		if plan.FSTabAnchor != present {
			return receipt, errs.E(errs.CodeVersionConflict,
				"fstab changed since the preview was approved; re-inventory required",
				"approved", configarchive.ShortDigest(plan.FSTabAnchor),
				"present", configarchive.ShortDigest(present))
		}
		if err != nil {
			// 锚核对为 absent 却仍有可撤项:预览时缺席不会有 fstab 条目,
			// 不是合法盘点产物——fail-closed,不猜。
			return receipt, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("cannot read fstab at %s: %v", plan.FSTabPath, err),
				"reason", helper.ReasonFstabUnreadable)
		}
		info, err := os.Stat(plan.FSTabPath)
		if err != nil || !info.Mode().IsRegular() {
			return receipt, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("fstab at %s is not a regular file", plan.FSTabPath),
				"reason", helper.ReasonFstabUnreadable)
		}
		mode := info.Mode().Perm()
		if mode&0o022 != 0 {
			return receipt, errs.E(errs.CodeUnsupported,
				fmt.Sprintf("fstab at %s is group/world writable (mode %s); refusing to edit an unprotected file", plan.FSTabPath, mode),
				"reason", helper.ReasonModeUnsafe)
		}
		content := string(raw)
		changedTotal := false
		changedEntries := 0
		for _, e := range removable {
			// FstabRemove 的词形门对损坏台账(声明含空白/控制字符——生产
			// 不变量是 settle 门保证 APPLIED 声明词形合法)是 fail-closed
			// 拒绝:宁可不清,不猜测着清。
			next, changed, err := helper.FstabRemove(content, e.Device, e.MountPoint)
			if err != nil {
				return receipt, fmt.Errorf("cleanup: fstab remove %s -> %s: %w", e.Device, e.MountPoint, err)
			}
			if changed {
				changedTotal = true
				changedEntries++
			}
			content = next
		}
		if changedTotal {
			backupPath := fmt.Sprintf("%s.naslo-%s.bak", plan.FSTabPath, time.Now().UTC().Format("20060102T150405.000000000Z"))
			// 备份先行:备份写失败 = 主文件未被触碰的确定性失败(无中间态)。
			if err := atomicWriteFile(backupPath, raw, 0o600); err != nil {
				return receipt, fmt.Errorf("cleanup: pre-cleanup fstab backup: %w", err)
			}
			if err := atomicWriteFile(plan.FSTabPath, []byte(content), mode); err != nil {
				return receipt, fmt.Errorf("cleanup: fstab write: %w", err)
			}
			// 写后必观察:重读逐字节核对(写后必观察,原则 1)。
			after, err := os.ReadFile(plan.FSTabPath)
			if err != nil {
				return receipt, errs.E(errs.CodeOperationUncertain,
					fmt.Sprintf("fstab at %s unreadable after cleanup write: %v", plan.FSTabPath, err))
			}
			if string(after) != content {
				return receipt, errs.E(errs.CodeOperationUncertain,
					fmt.Sprintf("fstab at %s does not match the computed content after cleanup", plan.FSTabPath))
			}
			receipt.FSTabEntries = changedEntries
			receipt.FSTabBackup = backupPath
		} else {
			receipt.Notes = append(receipt.Notes, "claimed entries already absent from fstab; nothing written (idempotent)")
		}
	}

	// 备份:只动盘点清单里指认的路径(白名单,不现场重推)。
	for _, it := range plan.Items {
		if it.Kind != KindFstabBackup || it.Status != CleanupRemove {
			continue
		}
		if err := os.Remove(it.Path); err != nil && !os.IsNotExist(err) {
			return receipt, fmt.Errorf("cleanup: remove backup %s: %w", it.Path, err)
		}
		if _, err := os.Lstat(it.Path); err == nil {
			return receipt, errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("backup %s still present after removal", it.Path))
		}
		receipt.Backups++
	}
	return receipt, nil
}

// removableEntries 取出 fstab-entry 里 Status=CLEANUP 的声明(执行白名单)。
func removableEntries(plan CleanupPlan) []CleanupItem {
	var out []CleanupItem
	for _, it := range plan.Items {
		if it.Kind == KindFstabEntry && it.Status == CleanupRemove {
			out = append(out, it)
		}
	}
	return out
}

// atomicWriteFile 是本包的原子落盘原语(临时文件+fsync+rename;恢复面
// 与清理面共用同一纪律:中间态不可见)。helper 的同名原语不导出,跨
// 包复制一个十几行的原语并各自钉测,好过为此扩大 helper 公共面。
func atomicWriteFile(path string, data []byte, perm os.FileMode) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, ".naslo-cleanup-*")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	defer func() { _ = os.Remove(tmpName) }()
	if _, err := tmp.Write(data); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Chmod(perm); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		_ = tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	if d, err := os.Open(dir); err == nil {
		_ = d.Sync()
		_ = d.Close()
	}
	return nil
}
