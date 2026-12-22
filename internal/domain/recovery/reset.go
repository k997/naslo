package recovery

// reset.go — 配置重置(naslo-so9.5)。architecture.md §13:「重置 NAS
// 配置先预览失去的引用及保留项,保留空间数据,不触发格式化、目录清理
// 或外部配置重写」;02-requirements §19:「支持重置 NAS 配置但保留
// Storage Space 用户数据」。离线面(so9.1 同一前提:nasd 已停服;§13
// 「实际状态替换需停服」),CLI 出口在 cmd/nas-recovery。
//
// 语义:把数据目录的控制面退回「从未首装」状态——控制库(全部配置
// 世界:主体/凭据/会话/空间与绑定台账/共享/应用/备份任务/审计)整体
// 置换为缺席,首装窗口文件(principals.json)随之换出,下次 nasd 启动
// 走既有 auth.Bootstrap 路径铸造新的一次性 bootstrap 令牌,首装向导
// 建立新管理员凭据(验收标准「需新管理员凭据方可继续」= 复用既有
// bootstrap/admin 建立路径,不新造认证形状;identity 域零改动)。
//
// 失去/保留清单的唯一来源(逐条出处):
//
//	失去(换出,先留产物):控制库三件套(凭据/会话/引用全在库内,
//	  naslo-avp)、principals.json(纯 bootstrap 窗口;残留已消费的
//	  token 会令 O_EXCL 永不重铸,向导被锁死)、secret-master.key(密封
//	  材料;secret_blobs 随库消亡,残留主钥=悬空凭据材料)、token.key
//	  (objectToken HMAC 密钥;残留=旧世界签名令牌复活)、
//	  login_limits.json(旧世界限流快照)、state/(向导状态;不换出=
//	  completed 短路,新管理员无法建立)。
//	保留(零触碰,逐字节):data/(用户数据面,ViewRootDirName——
//	  Storage Space 用户数据与视根)、apps/、apps-compose/(应用数据
//	  根;引用随库丢失,生命周期归 naslo-6xx.2,cleanup.go 同一裁决)、
//	  tls/(TLS 证书代际;保留=不强迫客户端重信任)、support/(下载
//	  grant 有界 TTL 且兑换需 actor 绑定)、数据目录之外的一切(fstab/
//	  systemd 单元/provider 外部配置——结构上不可达:本面只收 dataDir
//	  一个路径,不收任何外部路径,无 exec)。
//
// 三段(仓库危险操作先例:restore 的 preview→anchor→confirm 同形):
//
//	PreviewReset   零写入:库分类 + 失去引用只读投影 + 保留项如实盘点
//	               + 决策锚(活库主文件 sha256;库缺席=字面 "absent")
//	Reset          确认门(-confirm=false=typed 428,零变更)→ 决策锚
//	               复核(库在预览后变过=typed 409)→ 在场 marker 拒绝
//	               (中断的 restore 先解决,rollback 同一裁决)→ 库归属
//	               门(no-schema/unreadable=归属不可证明,typed 拒绝——
//	               形状不是归属,cleanup.go 同一纪律)→ 换出(主文件先
//	               于 side file,restore 同序;全部改名进产物目录,零
//	               删除)→ 目录 fsync → 写后必观察。
//
// 崩溃窗口(重跑 Reset 幂等修复;产物目录每轮新建,互不覆盖):
//
//	W0 全员在位        → 完整换出
//	W1 部分已入产物目录 → 续:剩余成员照搬(锚改用新 preview 的
//	                     "absent"——主文件已不在场,分类如实)
//	W2 全员已换出、观察未完成 → 零改名,直接收口观察
//	任何中间态重启 nasd 都是操作员错误:中断态的恢复路径=重跑 reset
//	(回执与 UNCERTAIN 明示),不是带病启动。
//
// 三态:改名失败=确定性失败,回执携带已落事实+重跑收敛(明确恢复
// 路径);写后必观察不过(活路径残留成员/用户数据面在场→缺席)=typed
// OPERATION_UNCERTAIN,绝不折成伪终态。

import (
	"context"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"naslo/internal/configarchive"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// anchorAbsent 是控制库缺席时的决策锚字面(库在预览后出现=409,与
// digest 锚同一把尺子)。
const anchorAbsent = "absent"

// resetMembers 是重置换出的控制面成员(相对 dataDir,顺序即执行序:
// 控制库主文件先于 side file——先改 wal 会孤儿化已提交帧,restore 的
// replaceLiveDB 同一纪律)。
var resetMembers = []string{
	ControlDBFileName,
	ControlDBFileName + "-wal",
	ControlDBFileName + "-shm",
	PrincipalsFileName,
	MasterKeyFileName,
	TokenKeyFileName,
	LoginLimitsFileName,
	StateDirName,
}

// resetRetainedNames 是保留面在权威态成员表(layout.go)里的子集,
// 保留语义各自标注;recovery/ 自身是本面产物目录的宿主。
var resetRetainedNames = map[string]bool{
	ViewRootDirName:    true, // 用户数据面:Storage Space 用户数据,永不触碰
	AppsDirName:        true, // 应用数据根:引用随库丢失,数据保留(6xx.2)
	AppsComposeDirName: true,
	TLSDirName:         true, // TLS 证书代际:保留,不强迫客户端重信任
	SupportDirName:     true, // support grant:TTL 有界且兑换需 actor 绑定
	RecoveryDirName:    true, // 恢复面自身(产物目录宿主)
}

// LostRef 是一族失去引用的只读投影事实。
type LostRef struct {
	Family string `json:"family"` // sessions-active | identities | mount-bindings | resources
	Count  int64  `json:"count"`
	// Detail 是投影失败的如实原因(fail-closed:读不出=如实说读不出,
	// 不折成 0——「0」与「不可知」是两个事实)。
	Detail string `json:"detail,omitempty"`
}

// ResetPreview 是 dry-run 预览:零写入。失去/保留两清单 + 决策锚。
type ResetPreview struct {
	DataDir string   `json:"dataDir"`
	DB      DBStatus `json:"controlDb"`
	// Anchor 是决策锚:活库主文件 sha256 hex;库缺席=字面 "absent"
	//(预览后库出现=执行期 409)。W1 续跑世界(主文件已换出)同答
	// absent,重跑收敛。
	Anchor string `json:"anchor"`
	// Lost 是失去引用的族级投影(库可读时逐一计数;不可读如实带原因)。
	Lost []LostRef `json:"lost"`
	// Resources 是资源级引用投影(space/share/app/backup-task,与
	// restore 预览同一投影词汇 collectResources;库不可读时缺席)。
	Resources []ResourceRef `json:"resources,omitempty"`
	// Retained 是保留项的如实盘点(Lstat,零触碰)。
	Retained []FileFact `json:"retained"`
	// Warnings:side file 在场(疑似未停净的 nasd)等操作员须知。
	Warnings []string `json:"warnings,omitempty"`
}

// PreviewReset 做 reset 的 dry-run:零写入数据目录。
func PreviewReset(ctx context.Context, dataDir string) (ResetPreview, error) {
	info, err := os.Stat(dataDir)
	switch {
	case os.IsNotExist(err):
		return ResetPreview{}, errs.E(errs.CodeNotFound, "recovery: data directory does not exist", "path", dataDir)
	case err != nil:
		return ResetPreview{}, fmt.Errorf("recovery: stat data directory: %w", err)
	case !info.IsDir():
		return ResetPreview{}, errs.E(errs.CodeSchemaInvalid, "recovery: data-dir is not a directory", "path", dataDir)
	}
	preview := ResetPreview{DataDir: dataDir}
	dbFile := dbPath(dataDir)
	preview.DB = classifyControlDB(ctx, dbFile)

	// 决策锚:活库主文件 digest;缺席=字面 absent(sha256File 的包装
	// 错误用 errors.Is 判缺失,os.IsNotExist 不解包)。
	digest, _, err := sha256File(dbFile)
	switch {
	case err == nil:
		preview.Anchor = digest
	case errors.Is(err, fs.ErrNotExist):
		preview.Anchor = anchorAbsent
	default:
		return ResetPreview{}, fmt.Errorf("recovery: digest control database: %w", err)
	}

	// 失去引用投影(只读;资源级清单与 restore 预览同一投影)。
	preview.Lost, preview.Resources = projectLostReferences(ctx, dbFile)

	// side file 在场=疑似未停净的 nasd(干净关闭会折叠并收掉 side
	// file):如实警告,离线前提由操作员保证。
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Lstat(dbFile + suffix); err == nil {
			preview.Warnings = append(preview.Warnings,
				"control database side file present ("+suffix+"); nasd does not appear to have shut down cleanly — verify the service is stopped before resetting")
		}
	}

	// 保留项盘点(权威态成员表的保留子集,如实 Lstat)。
	for _, m := range authoritativeMembers() {
		if !resetRetainedNames[m.Name] {
			continue
		}
		preview.Retained = append(preview.Retained, statMember(dataDir, m))
	}
	return preview, nil
}

// lostFamily 是族级投影的固定顺序(同一状态永远同一预览)。
var lostFamilies = []string{"sessions-active", "identities", "mount-bindings", "resources"}

// projectLostReferences 对控制库做族级只读投影。每族独立:一族失败
// 如实记 Detail,不上抛、不折 0(预览的职责是如实,不是闸——执行闸
// 在归属门)。资源级清单与 restore 预览共用 collectResources。
func projectLostReferences(ctx context.Context, path string) (lost []LostRef, resources []ResourceRef) {
	// 先按「不可知」起底:任一族读不出就保持这行(如实原因),绝不在
	// 投影失败时假装成 0。
	byFamily := map[string]*LostRef{}
	for _, f := range lostFamilies {
		byFamily[f] = &LostRef{Family: f, Count: -1, Detail: "control database unreadable"}
	}
	q, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		return flattenLost(byFamily), nil
	}
	defer func() { _ = q.Close() }()

	if refs, err := collectResources(ctx, q); err != nil {
		byFamily["resources"].Detail = err.Error()
	} else {
		resources = refs
		byFamily["resources"].Count, byFamily["resources"].Detail = int64(len(refs)), ""
	}
	queries := opdb.New(sqlite.ReadOnly{Querier: q})
	for family, count := range map[string]func(context.Context) (int64, error){
		"sessions-active": queries.CountRecoveryActiveSessions,
		"identities":      queries.CountRecoveryPrincipals,
		"mount-bindings":  queries.CountRecoveryAppliedMountRecords,
	} {
		n, err := count(ctx)
		if err != nil {
			byFamily[family].Detail = err.Error()
			continue
		}
		byFamily[family].Count, byFamily[family].Detail = n, ""
	}
	return flattenLost(byFamily), resources
}

// flattenLost 把族投影按固定顺序收平(同一状态永远同一预览)。
func flattenLost(byFamily map[string]*LostRef) []LostRef {
	out := make([]LostRef, 0, len(lostFamilies))
	for _, f := range lostFamilies {
		out = append(out, *byFamily[f])
	}
	return out
}

// ResetOptions 是一次配置重置的输入。
type ResetOptions struct {
	// DataDir 是目标数据目录(显式输出目标;换出的一切先留产物,零删除)。
	DataDir string
	// Anchor 是 preview 交付的决策锚(活库主文件 digest 或 "absent";
	// 预览后世界变过=typed 409;空=SCHEMA_INVALID)。
	Anchor string
	// Confirm 是操作员确认门(false=typed 428,零变更)。
	Confirm bool
}

// ResetReceipt 是一次配置重置的事实回执(部分失败时同样如实携带已落
// 事实——restore 的 (receipt, err) 同形)。
type ResetReceipt struct {
	// 换出前的活库事实(可读时;不可读如实留空)。
	DBIncarnation string `json:"dbIncarnation,omitempty"`
	SchemaVersion int64  `json:"schemaVersion,omitempty"`
	// Moved 是本轮实际换出的成员(相对 dataDir,执行序)。
	Moved []string `json:"moved"`
	// ArtifactDir 是旧世界产物目录(recovery/reset-*;可指认,不删除)。
	ArtifactDir string `json:"artifactDir"`
	// RetainedPresent 是执行后观察到的在场保留项(用户数据面在场的证明)。
	RetainedPresent []string `json:"retainedPresent"`
	// BootstrapRequired:控制面已退回「从未首装」——下次 nasd 启动将
	// 铸造新的一次性 bootstrap 令牌(principals.json),新管理员凭据
	// 须经首装向导建立(既有 bootstrap/admin 建立路径)。
	BootstrapRequired bool     `json:"bootstrapRequired"`
	Notes             []string `json:"notes,omitempty"`
}

// Reset 执行配置重置。任何 typed 拒绝发生时数据目录零变更(确认门/
// 锚复核/marker/归属门全过之前);失败发生在换出中途时,回执如实携带
// 已换出事实,重跑收敛(产物目录每轮新建,续跑不覆盖);写后必观察
// 不过=typed OPERATION_UNCERTAIN,绝不折成伪终态。
func Reset(ctx context.Context, opts ResetOptions) (ResetReceipt, error) {
	if opts.DataDir == "" {
		return ResetReceipt{}, errs.E(errs.CodeSchemaInvalid, "recovery: data-dir is required", "field", "dataDir")
	}
	info, err := os.Stat(opts.DataDir)
	switch {
	case os.IsNotExist(err):
		return ResetReceipt{}, errs.E(errs.CodeNotFound, "recovery: data directory does not exist", "path", opts.DataDir)
	case err != nil:
		return ResetReceipt{}, fmt.Errorf("recovery: stat data directory: %w", err)
	case !info.IsDir():
		return ResetReceipt{}, errs.E(errs.CodeSchemaInvalid, "recovery: data-dir is not a directory", "path", opts.DataDir)
	}
	// 确认门:重置清空整个配置世界,无确认 typed 拒绝(428)。
	if !opts.Confirm {
		return ResetReceipt{}, errs.E(errs.CodePreconditionRequired,
			"reset clears the control plane and requires explicit confirmation",
			"action", "reset", "confirm", "required")
	}
	// 决策锚:操作员确认过的世界与现在这份必须是同一个(restore 的
	// manifest 锚同一裁决;锚词形校验随之:空=SCHEMA_INVALID)。
	if opts.Anchor == "" {
		return ResetReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"reset requires the previewed anchor as the decision anchor", "field", "anchor")
	}
	dbFile := dbPath(opts.DataDir)
	digest, _, err := sha256File(dbFile)
	switch {
	case err == nil:
		if opts.Anchor != digest {
			return ResetReceipt{}, errs.E(errs.CodeVersionConflict,
				"control database changed since the preview was approved; re-preview required",
				"approved", configarchive.ShortDigest(opts.Anchor), "present", configarchive.ShortDigest(digest))
		}
	case errors.Is(err, fs.ErrNotExist):
		if opts.Anchor != anchorAbsent {
			return ResetReceipt{}, errs.E(errs.CodeVersionConflict,
				"the control database present at preview time is gone; re-preview required",
				"approved", configarchive.ShortDigest(opts.Anchor), "present", anchorAbsent)
		}
	default:
		return ResetReceipt{}, fmt.Errorf("recovery: digest control database: %w", err)
	}
	// 中断的 restore 先解决(marker 不明禁止自动二选一:重置与续跑的
	// 替库对「活库状态」的解释互相冲突,不允许并存;rollback 同一裁决)。
	if marker, err := LoadCommitMarker(opts.DataDir); err != nil {
		return ResetReceipt{}, err
	} else if marker != nil {
		return ResetReceipt{}, recoveryRequired(
			"a restore commit marker is present; finish or resolve the interrupted restore before resetting",
			"action", "reset")
	}

	// 归属门:换出前必须能证明这台库是我们的。no-schema(有对象而无
	// nas_meta)= 外部/异库文件,形状不是归属(cleanup.go 同一纪律);
	// unreadable = 归属证据缺席,诚实拒绝而非按「大概是坏的」处置。
	// 其余类(含 bootstrap-interrupted/newer——重置正是 downgrade
	// unsupported 世界的逃生门)与缺席都是合法重置对象。
	status := classifyControlDB(ctx, dbFile)
	receipt := ResetReceipt{SchemaVersion: status.SchemaVersion, DBIncarnation: status.Incarnation}
	switch status.Class {
	case DBClassNoSchema:
		return receipt, recoveryRequired(
			"the file at the control database path carries no nas_meta schema (foreign or external file); ownership cannot be proven — refusing to reset",
			"class", string(DBClassNoSchema), "path", dbFile)
	case DBClassUnreadable:
		return receipt, recoveryRequired(
			"the control database cannot be opened; ownership cannot be proven — refusing to reset",
			"class", string(DBClassUnreadable), "detail", status.Detail, "path", dbFile)
	}

	// 产物目录:recovery/ 之下(同文件系统改名;每轮新建,续跑不覆盖
	// 上轮产物;空目录是中断轮的如实取证)。
	recoveryDir := filepath.Join(opts.DataDir, RecoveryDirName)
	if err := os.MkdirAll(recoveryDir, 0o700); err != nil {
		return receipt, fmt.Errorf("recovery: create recovery dir: %w", err)
	}
	artifactDir, err := os.MkdirTemp(recoveryDir, "reset-*")
	if err != nil {
		return receipt, fmt.Errorf("recovery: create reset artifact dir: %w", err)
	}
	receipt.ArtifactDir = artifactDir
	// 用户数据面的重置前在场事实(写后必观察的对照锚:缺席→缺席是
	// 如实注记;在场→缺席是世界被外力动过,UNCERTAIN)。
	dataPlaneBefore := memberPresent(opts.DataDir, ViewRootDirName)

	// 换出:按 resetMembers 序改名进产物目录(主文件先于 side file);
	// ENOENT 各自可忍(缺席成员=无可换出;W1/W2 续跑的常态)。零删除:
	// 一切旧世界文件只改名,从不 os.Remove。
	for _, name := range resetMembers {
		live := filepath.Join(opts.DataDir, filepath.FromSlash(name))
		if _, err := os.Lstat(live); err != nil {
			if os.IsNotExist(err) {
				continue
			}
			return receipt, fmt.Errorf("recovery: stat %s: %w", name, err)
		}
		if err := os.Rename(live, filepath.Join(artifactDir, filepath.Base(name))); err != nil {
			return receipt, fmt.Errorf("recovery: move %s into %s: %w", name, artifactDir, err)
		}
		receipt.Moved = append(receipt.Moved, name)
	}
	if len(receipt.Moved) == 0 {
		receipt.Notes = append(receipt.Notes,
			"no control-plane members were present; nothing was moved (already reset or fresh install)")
	}
	if err := syncDir(opts.DataDir); err != nil {
		return receipt, err
	}

	// 写后必观察:活路径上控制面成员必须全部缺席(残留=换出未完成,
	// 重跑收敛——UNCERTAIN 而非伪成功);用户数据面在场→缺席=世界被
	// 外力动过,UNCERTAIN,绝不静默。保留项逐一如实回执。
	if err := observeReset(ctx, opts.DataDir, dataPlaneBefore, &receipt); err != nil {
		return receipt, err
	}
	receipt.BootstrapRequired = true
	return receipt, nil
}

// memberPresent 观察一个权威态成员的在场的(Lstat,零写入)。
func memberPresent(dataDir, name string) bool {
	_, err := os.Lstat(filepath.Join(dataDir, filepath.FromSlash(name)))
	return err == nil
}

// observeReset 是重置后的写后必观察(原则 1:写后必观察;回执就地
// 填充 RetainedPresent/Notes)。活路径残留成员=typed UNCERTAIN 带重跑
// 路径;用户数据面在场→缺席=typed UNCERTAIN(不是本面任何动作能解释
// 的结局,如实上抛);缺席→缺席=如实注记(本就无可保留)。
func observeReset(ctx context.Context, dataDir string, dataPlaneBefore bool, receipt *ResetReceipt) error {
	for _, name := range resetMembers {
		live := filepath.Join(dataDir, filepath.FromSlash(name))
		if _, err := os.Lstat(live); err == nil {
			return errs.E(errs.CodeOperationUncertain,
				"control-plane member still present after reset; rerun reset to complete the interrupted move",
				"member", name, "artifactDir", receipt.ArtifactDir)
		} else if !os.IsNotExist(err) {
			return errs.E(errs.CodeOperationUncertain,
				"cannot observe control-plane member after reset",
				"member", name, "cause", err.Error())
		}
	}
	// 控制库缺席自证:分类器直接读盘(库缺席=DBClassAbsent,既是观察
	// 也是「配置世界已清空」的读回证据)。
	after := classifyControlDB(ctx, dbPath(dataDir))
	if after.Class != DBClassAbsent {
		return errs.E(errs.CodeOperationUncertain,
			"control database still observable after reset; rerun reset to complete",
			"class", string(after.Class), "detail", after.Detail)
	}
	for _, m := range authoritativeMembers() {
		if !resetRetainedNames[m.Name] {
			continue
		}
		fact := statMember(dataDir, m)
		if fact.Present {
			receipt.RetainedPresent = append(receipt.RetainedPresent, fact.Name)
			continue
		}
		// 数据面成员的缺席要先对账:重置前在场→缺席是本面解释不了的
		// 结局(typed UNCERTAIN);其余缺席(含数据面本就不在场)走
		// 公共尾行如实注记。
		if m.Name == ViewRootDirName && dataPlaneBefore {
			return errs.E(errs.CodeOperationUncertain,
				"user data plane present before reset is missing after reset; the data directory was modified by something outside this operation",
				"member", ViewRootDirName)
		}
		receipt.Notes = append(receipt.Notes, fmt.Sprintf("retained member %s was not present (nothing to retain)", m.Name))
	}
	return nil
}
