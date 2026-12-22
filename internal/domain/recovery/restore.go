package recovery

// restore.go — 离线数据库/配置恢复(票面第 3 件:替库崩溃窗口排序复用;
// architecture.md §13「实际状态替换需停服,处理数据库及附属状态的一致
// 性并可从中断继续」+「凭据恢复后撤销旧会话」)。
//
// 前提:nasd 已停服(离线面不做进程编排——stop-service 是 systemd/操作
// 员腿,列 VM 清单)。停服前提配防御性证据面(naslo-n272):替换之前
// 的活库持有探针(liveprobe.go)——有进程持有活库即 typed 拒绝,零变更。
// 流程(全部拒绝先于任何变更,变更先于回执):
//
//	确认门 → 停服探针 → 解密验包(四道闸)→ 决策锚(preview 的
//	manifest digest)→ 活库 ACTIVE 会话只读盘点(回执事实,不变量不在
//	此)→ marker 先落盘
//	→ 活库三件套改名进回滚产物(主文件先于 side file——先改 wal 会
//	  孤儿化已提交帧)→ 清 stale side file → 候选晋升前撤销其 ACTIVE
//	  会话(「先灭后换」的 DB 等价物,§13)→ 提升候选 → 目录 fsync
//	→ 写后必观察(schema/化身/完整性/外键)→ 消费 marker。
//
// 崩溃窗口(每个中间态由重跑 RestoreOffline 幂等修复;测试移植自
// Nexora reality_test.go 的三窗口方法学):
//
//	W0  marker 缺席、活库在场               → 写 marker,完整替库
//	W0' marker 已写、置换未动(无产物)      → 完整重跑
//	W1  活库已进回滚产物、候选未提升        → 配对+提升(完成中断的替库)
//	W2  候选已提升、marker 未消费           → 验证+消费,报成功
//	W3  活库既非候选、回滚产物又在场        → typed RECOVERY_REQUIRED
//	                                        (marker 不明禁止自动二选一)

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"time"

	"naslo/internal/configarchive"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// RestoreOptions 是一次离线恢复的输入。
type RestoreOptions struct {
	// DataDir 是目标数据目录(显式输出目标;目录内被置换的一切都留
	// 产物,源数据零删除)。
	DataDir string
	// ArchivePath 是配置归档(protection 导出面的 age 加密 tar)。
	ArchivePath string
	// IdentityPath 是 age 身份文件。
	IdentityPath string
	// Anchor 是 preview 交付的 manifest digest(决策锚:preview→apply
	// 窗口内换包 = typed 冲突;空 = SCHEMA_INVALID)。
	Anchor string
	// Confirm 是操作员确认门(false = typed 428,零变更)。
	Confirm bool
	// Vault 是归档加解密端口(装配注入;nil = INTERNAL,fail-closed)。
	Vault ArchiveVault
	// LiveHoldProbe 是活库持有探针的可注入缝(naslo-n272):输入活库
	// 主文件路径,报告「是否有进程仍持有它」与线索词。nil = 生产探针
	// (liveprobe.go,fcntl 全文件写锁尝试——活 WAL 连接恒持主库 fcntl
	// 锁,实机钉死);held=true 时 RestoreOffline 在任何数据目录变更
	// 之前 typed 拒绝。
	LiveHoldProbe func(path string) (held bool, detail string)
}

// RestoreReceipt 是一次成功恢复的事实回执。
type RestoreReceipt struct {
	DBIncarnation  string `json:"dbIncarnation"`
	SchemaVersion  int64  `json:"schemaVersion"`
	SnapshotDigest string `json:"snapshotDigest"`
	ManifestDigest string `json:"manifestDigest"`
	// SessionsRevoked 是替库前活控制库里可证明的 ACTIVE 会话数——给
	// 操作员的「需重新登录」事实。DB 世界会话行在库内(naslo-avp):旧
	// 世界的行随整库置换消亡;新世界(候选库)自带的 ACTIVE 行在晋升
	// 前被整体撤销(revokeSessionsAndPushTargetsBeforePromotion;architecture.md §13
	// 「凭据恢复后撤销旧会话,不能复活旧登录」)。不变量不依赖本数:
	// 库缺席(W1 续跑)/不可读/查询失败一律如实记 0,绝不阻塞替库。
	SessionsRevoked int64 `json:"sessionsRevoked"`
	// RetiredIdentityRecords 是恢复后世界里钉在退休身份(已删主体,uid
	// 永不复用)名下的文件身份记录数(§6.1「恢复后需核对留存账号及文件
	// 身份记录」的报告半边;RETAIN 语义=健康形状,如实报告不拒绝——不
	// 转授由 uid 铸造纪律结构性保证)。留存账号半边(密封凭据/通行密钥/
	// 在途仪式 ↔ 主体行的配对)是替库后写后必观察的硬闸:拆散=UNCERTAIN,
	// marker 留场,重跑收口(见 verifyRestoredDB)。
	RetiredIdentityRecords int64 `json:"retiredIdentityRecords"`
	// PushTargetsRetired 是晋升前从候选库退役的旧推送目标行数(§13
	// 「不能复活旧推送目标」的直接事实:归档快照自带的 push_devices
	// 行原样晋升会让旧设备无需重新登记即恢复接收推送,含管理告警)。
	// 设备按 §11.3 正常重新登记。
	PushTargetsRetired   int64  `json:"pushTargetsRetired"`
	RollbackArtifact     string `json:"rollbackArtifact"` // 旧世界回滚产物主文件
	MarkerConsumed       bool   `json:"markerConsumed"`
	RecoveredInterrupted bool   `json:"recoveredInterrupted"` // 本次完成了一个中断的替库
}

// RestoreOffline 执行离线恢复。任何 typed 拒绝发生时数据目录零变更
// (确认门/验证/锚全过之前);任何失败发生在变更之后时,回执如实报告
// 已落的事实与回滚产物路径,绝不折成伪终态。
func RestoreOffline(ctx context.Context, opts RestoreOptions) (RestoreReceipt, error) {
	if opts.Vault == nil {
		return RestoreReceipt{}, errs.E(errs.CodeInternal, "recovery: archive vault is required (装配注入,无 fail-open 默认)")
	}
	if opts.DataDir == "" || opts.ArchivePath == "" || opts.IdentityPath == "" {
		return RestoreReceipt{}, errs.E(errs.CodeSchemaInvalid, "recovery: data-dir, archive and identity paths are required",
			"field", "dataDir/archivePath/identityPath")
	}
	if info, err := os.Stat(opts.DataDir); err != nil || !info.IsDir() {
		return RestoreReceipt{}, errs.E(errs.CodeNotFound, "recovery: data directory does not exist", "path", opts.DataDir)
	}
	// 确认门:替库替换整个控制库,无确认 typed 拒绝(428)。
	if !opts.Confirm {
		return RestoreReceipt{}, errs.E(errs.CodePreconditionRequired,
			"restore replaces the control database and requires explicit confirmation",
			"action", "restore", "confirm", "required")
	}

	// 防御性停服探针(naslo-n272):停服是 systemd/操作员腿,纯约定会被
	// 误操作击穿——nasd 仍持活库时替库会把它已打开 fd 指向回滚产物,
	// 新旧库脑裂。探针先于一切数据目录变更(含 recovery 目录与 marker):
	// 拒绝即 W0 零变更。生产探针的锁语义实机钉死,见 liveprobe.go。
	probe := opts.LiveHoldProbe
	if probe == nil {
		probe = probeLiveDBHeld
	}
	if held, detail := probe(dbPath(opts.DataDir)); held {
		return RestoreReceipt{}, errs.E(errs.CodePreconditionRequired,
			"the live control database is still held by a running process; nasd may still be running — stop it first (systemctl stop nasd) and rerun",
			"action", "restore", "probe", detail, "path", dbPath(opts.DataDir))
	}

	// 工作目录:数据目录之下(同文件系统,候选提升是改名不是跨盘拷贝)。
	// 失败时保留取证;成功时清理。
	recoveryDir := filepath.Join(opts.DataDir, RecoveryDirName)
	if err := os.MkdirAll(recoveryDir, 0o700); err != nil {
		return RestoreReceipt{}, fmt.Errorf("recovery: create recovery dir: %w", err)
	}
	workDir, err := os.MkdirTemp(recoveryDir, "restore-*")
	if err != nil {
		return RestoreReceipt{}, fmt.Errorf("recovery: create restore workdir: %w", err)
	}
	keepWorkDir := false
	defer func() {
		if !keepWorkDir {
			_ = os.RemoveAll(workDir)
		}
	}()

	// 解密验包(四道闸)。验证先于一切变更:坏包在会话与库未动时拒绝。
	facts, err := VerifyArchive(ctx, opts.Vault, opts.ArchivePath, opts.IdentityPath, workDir)
	if err != nil {
		return RestoreReceipt{}, err
	}
	// 决策锚:操作员确认过的 manifest 与现在解出的这一份必须同一。
	if opts.Anchor == "" {
		return RestoreReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"restore requires the previewed manifest digest as the decision anchor",
			"field", "anchor")
	}
	if opts.Anchor != facts.ManifestDigest {
		return RestoreReceipt{}, errs.E(errs.CodeVersionConflict,
			"config archive changed since the preview was approved; re-preview required",
			"approved", configarchive.ShortDigest(opts.Anchor), "present", configarchive.ShortDigest(facts.ManifestDigest))
	}

	// 操作员事实(只读盘点):替库前活库里可证明的 ACTIVE 会话数。库
	// 缺席(W1 续跑时的常态)/不可读/查询失败一律折叠为 0——会话不变
	// 量在「每条晋升路径的晋升前撤销」(revokeSessionsAndPushTargetsBeforePromotion,
	// 见 promoteCandidate),不在这个数;它只告诉操作员有多少旧登录被
	// 本轮替库作废,失败时绝不阻塞替库、也绝不虚报。
	revoked, err := countActiveSessions(ctx, dbPath(opts.DataDir))
	if err != nil {
		revoked = 0 // 折叠为 0:回执只报可证明的事实
	}
	// 从此处起数据目录将发生变更:失败时保留工作目录取证。
	keepWorkDir = true

	receipt := RestoreReceipt{
		DBIncarnation:    facts.DBIncarnation,
		SchemaVersion:    facts.SchemaVersion,
		SnapshotDigest:   facts.SnapshotDigest,
		ManifestDigest:   facts.ManifestDigest,
		SessionsRevoked:  revoked,
		RollbackArtifact: dbPath(opts.DataDir) + rollbackArtifactSuffix,
	}
	if err := replaceLiveDB(ctx, opts, facts, workDir, &receipt); err != nil {
		return receipt, err
	}
	keepWorkDir = false
	return receipt, nil
}

// countActiveSessions 只读统计一个库文件里的 ACTIVE 会话行(会话自
// naslo-avp 起是控制库 sessions 表的内容,不再有库旁会话店)。只开
// query-only 文件连接,零写入;失败上抛,语义由调用方定(回执折叠为
// 0,预览折叠为「无会话在场」——库损伤由 TargetClass 另行如实报告)。
// 旧 schema 的库没有 sessions 表:查询失败按同一折叠处理。
func countActiveSessions(ctx context.Context, path string) (int64, error) {
	q, err := sqlite.OpenReadOnlyFile(path)
	if err != nil {
		return 0, err
	}
	defer func() { _ = q.Close() }()
	n, err := opdb.New(sqlite.ReadOnly{Querier: q}).CountRecoveryActiveSessions(ctx)
	if err != nil {
		return 0, fmt.Errorf("recovery: count active sessions: %w", err)
	}
	return n, nil
}

// revokeSessionsAndPushTargetsBeforePromotion 在一个库文件被晋升为活控制
// 库之前,把它的 ACTIVE 会话行整体撤销、把 push_devices 行整体退役,并
// 返回两个计数。这是「先灭后换」在 DB 世界的等价物(文件店时代:会话店
// 改名进墓碑;naslo-avp 后:会话行随库走)——归档快照与回滚产物都自带
// ACTIVE 会话行与推送目标行,原样晋升就会复活旧登录与旧推送目标,违背
// architecture.md §13「凭据恢复后撤销旧会话……不能复活旧登录或旧推送
// 目标」与 §11.3(设备登记按会话主体范围处理)。每一条晋升路径
// (restore 的候选、rollback 的产物)都必须先过这里。
//
// 纪律:UPDATE/DELETE 走同一 Mutate 单事务,RowsAffected 两段式(err
// 上抛;行数为 0 是合法的「本就无行」);写后必观察——用读池独立重读
// ACTIVE 会话与设备计数,必须双 0;随后干净关闭(收掉 -wal/-shm,撤销
// 事务收回主文件),并核查 side file 确已收净——Close 之后调用方才允许
// 改名,先改名会丢撤销。任何一条不过=typed 错误,晋升中止(marker 留
// 场,重跑收敛;候选是本次运行新解包的,W1 续跑同样覆盖;产物库重跑再
// 撤销 0 行,幂等)。
//
// 打开用 sqlite.Open(候选/产物库已存在,不 Bootstrap):它会顺带把库
// 迁到本二进制的链尾 schema——用户裁决(2026-10-06 会话):当前无任何
// 生产部署,不为旧 schema 世界做防御分支;sqlc/goose 已裁决不引入。
func revokeSessionsAndPushTargetsBeforePromotion(ctx context.Context, path string) (sessions, pushTargets int64, err error) {
	db, err := sqlite.Open(sqlite.Config{Path: path})
	if err != nil {
		return 0, 0, errs.E(errs.CodeInternal,
			fmt.Sprintf("recovery: open database for pre-promotion session revocation: %v", err),
			"path", path)
	}
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		queries := opdb.New(tx)
		var err error
		sessions, err = queries.RevokeRecoveryActiveSessions(ctx)
		if err != nil {
			return fmt.Errorf("recovery: revoke sessions before promotion: %w", err)
		}
		pushTargets, err = queries.DeleteRecoveryPushDevices(ctx)
		if err != nil {
			return fmt.Errorf("recovery: retire push devices before promotion: %w", err)
		}
		return nil
	})
	if err != nil {
		_ = db.Close()
		// Mutate 失败=事务回滚,结局已知(库原样)——INTERNAL,不是
		// UNCERTAIN;晋升中止,重跑收敛。
		return 0, 0, errs.E(errs.CodeInternal,
			"recovery: revoke sessions and push targets before promotion", "cause", err.Error(), "path", path)
	}
	// 写后必观察:读池(独立连接、独立快照)重读实际状态,ACTIVE 会话
	// 与推送目标必须双 0——不过=晋升路径上留了可复活的旧目标,typed
	// 拒绝,绝不带病晋升。
	var leftSessions, leftDevices int64
	if rerr := db.Read(ctx, func(q sqlite.Querier) error {
		queries := opdb.New(sqlite.ReadOnly{Querier: q})
		var err error
		if leftSessions, err = queries.CountRecoveryActiveSessions(ctx); err != nil {
			return err
		}
		leftDevices, err = queries.CountRecoveryPushDevices(ctx)
		return err
	}); rerr != nil {
		_ = db.Close()
		// 撤销已提交而证明缺席:结局未证明——UNCERTAIN,重跑收口。
		return 0, 0, errs.E(errs.CodeOperationUncertain,
			"recovery: observe post-revocation session/push-target state", "cause", rerr.Error(), "path", path)
	}
	if leftSessions != 0 || leftDevices != 0 {
		_ = db.Close()
		return 0, 0, errs.E(errs.CodeInternal,
			fmt.Sprintf("recovery: %d ACTIVE sessions and %d push devices remain after pre-promotion revocation",
				leftSessions, leftDevices),
			"path", path)
	}
	if cerr := db.Close(); cerr != nil {
		// 撤销已提交、关闭不净:主文件里的事务是否收回未证明——UNCERTAIN。
		return 0, 0, errs.E(errs.CodeOperationUncertain,
			"recovery: close database after session revocation", "cause", cerr.Error(), "path", path)
	}
	// 干净关闭核查:-wal/-shm 在 Close 后仍在场=撤销事务未收回主文件,
	// 此时按主文件晋升会丢撤销(诚实拒绝优于静默丢写;重跑收敛)。
	for _, suffix := range []string{"-wal", "-shm"} {
		if _, err := os.Stat(path + suffix); err == nil {
			return 0, 0, errs.E(errs.CodeOperationUncertain,
				"database close left a side file behind; renaming would drop the session revocation",
				"path", path+suffix)
		} else if !os.IsNotExist(err) {
			return 0, 0, fmt.Errorf("recovery: stat %s: %w", path+suffix, err)
		}
	}
	return sessions, pushTargets, nil
}

// replaceLiveDB 是崩溃窗口排序的替库本体。窗口分类按活库状态+产物在
// 场(Nexora reality.go 原序;marker digest 对撞只在活库既非候选又有
// 回滚产物在场——无法解释的活库——时拒绝,marker 写毕、置换未动的
// 中断态必须能完整重跑):
//
//	marker 在场 + 活库缺席                     → W1:配对+提升(续)
//	marker 在场 + 活库==候选 digest            → W2:验证+消费(收口)
//	marker 在场 + 活库既非候选 + 回滚产物在场  → W3:typed 拒绝(不猜)
//	marker 在场 + 活库既非候选 + 无产物        → W0':完整重跑
//	marker 缺席                                → W0:写 marker → 完整替库
func replaceLiveDB(ctx context.Context, opts RestoreOptions, facts SnapshotFacts, workDir string, receipt *RestoreReceipt) error {
	live := dbPath(opts.DataDir)
	artifact := live + rollbackArtifactSuffix
	snapshot := filepath.Join(workDir, snapshotMemberName)

	// 在场 marker 分类:中断的替库在此收敛。
	marker, err := LoadCommitMarker(opts.DataDir)
	if err != nil {
		return err
	}
	if marker != nil {
		liveDigest, _, derr := sha256File(live)
		liveMissing := derr != nil && errors.Is(derr, fs.ErrNotExist)
		switch {
		case liveMissing:
			// W1:主文件已改名、候选未提升。先配对 side file(老世界的
			// WAL 属于回滚产物),再完成提升与收口。
			if err := pairArtifactSidecars(live, artifact); err != nil {
				return err
			}
			retired, retiredPush, perr := promoteCandidate(ctx, opts.DataDir, live, snapshot, facts)
			if perr != nil {
				return perr
			}
			receipt.RetiredIdentityRecords = retired
			receipt.PushTargetsRetired = retiredPush
			receipt.RecoveredInterrupted = true
			receipt.MarkerConsumed = true
			return nil
		case derr != nil:
			return fmt.Errorf("recovery: digest live database: %w", derr)
		case liveDigest == marker.SnapshotDigest:
			// W2:候选已提升,上次死在验证/消费之前。验证+消费即收口。
			retired, verr := verifyRestoredDB(ctx, opts.DataDir, facts)
			if verr != nil {
				return verr
			}
			receipt.RetiredIdentityRecords = retired
			if err := consumeCommitMarker(opts.DataDir); err != nil {
				return err
			}
			receipt.MarkerConsumed = true
			receipt.RecoveredInterrupted = true
			return nil
		}
		// 活库存在且不是这次候选:回滚产物在场=上一次替库已动过产物而
		// 活库却是第三种状态——marker 不明禁止自动二选一;无产物=marker
		// 已写、置换未动,完整重跑。
		if _, serr := os.Lstat(artifact); serr == nil {
			return recoveryRequired(
				"recovery commit marker does not match the live database and a rollback artifact is present; refusing to choose between them automatically",
				"markerDigest", configarchive.ShortDigest(marker.SnapshotDigest), "liveDigest", configarchive.ShortDigest(liveDigest))
		}
	} else if err := writeCommitMarker(opts.DataDir, CommitMarker{
		SchemaVersion:  markerSchemaVersion,
		SnapshotDigest: facts.SnapshotDigest,
		SnapshotBytes:  facts.SnapshotBytes,
		CreatedAt:      jsonx.FormatTime(time.Now()),
	}); err != nil {
		return err
	}

	// 完整替库(W0/W0'):活库主文件先改名(崩溃后 live 缺席=W1,可续),
	// 随后 side file——绝不先改 wal(先改 wal 会孤儿化已提交帧)。
	if _, err := os.Lstat(live); err == nil {
		if err := os.Rename(live, artifact); err != nil {
			return fmt.Errorf("recovery: keep rollback artifact: %w", err)
		}
	} else if !os.IsNotExist(err) {
		return fmt.Errorf("recovery: stat live database: %w", err)
	}
	if err := pairArtifactSidecars(live, artifact); err != nil {
		return err
	}
	retired, retiredPush, perr := promoteCandidate(ctx, opts.DataDir, live, snapshot, facts)
	if perr != nil {
		return perr
	}
	receipt.RetiredIdentityRecords = retired
	receipt.PushTargetsRetired = retiredPush
	receipt.MarkerConsumed = true
	return nil
}

// promoteCandidate 清 stale side file、候选晋升前撤销其 ACTIVE 会话、
// 提升候选、目录 fsync、写后必观察(含身份连续性硬闸与「文件身份记录」
// 报告半边的退休身份计数)、消费 marker(提升后的收尾序列;失败时
// marker 留场,重跑收口)。
func promoteCandidate(ctx context.Context, dataDir, live, snapshot string, facts SnapshotFacts) (retiredIdentity, retiredPushTargets int64, err error) {
	// 防御:提升前活路径上不得残留旧库的任何 side file(残留 WAL 配新
	// 主文件会损坏恢复出的库;recovery.md §5.9)。
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Remove(live + suffix); err != nil && !os.IsNotExist(err) {
			return 0, 0, fmt.Errorf("recovery: remove stale %s: %w", suffix, err)
		}
	}
	// 晋升前撤销候选库的 ACTIVE 会话并退役其推送目标(§13;「先灭后换」
	// 的 DB 等价物)。必须先于改名:候选还在工作目录原名上,撤销事务经
	// 干净关闭收回主文件后才允许动它。会话撤销数(候选自带的)不进回执
	// ——回执的 sessionsRevoked 报的是替库前活库的会话数,两个数各报各
	// 的事实;推送目标退役数进回执(它就是「被阻止复活的旧推送目标」
	// 的直接事实,活库的设备行随整库置换消亡,没有第二个来源)。
	_, retiredPushTargets, err = revokeSessionsAndPushTargetsBeforePromotion(ctx, snapshot)
	if err != nil {
		return 0, 0, err
	}
	// 属主对齐(naslo-wyb):候选晋升前对齐数据目录属主——root 操作员
	// 形状下替库同样会把 root 属主落活路径(nasd 开不开库的源头)。
	// 改名前失败=确定性拒绝,marker 留场,重跑收敛(撤销幂等,重复
	// 对齐=零动作)。
	if err := alignOwnership(snapshot, dataDir); err != nil {
		return 0, 0, err
	}
	// 提升候选(同文件系统改名)。
	if err := os.Rename(snapshot, live); err != nil {
		return 0, 0, fmt.Errorf("recovery: promote candidate: %w", err)
	}
	if err := syncDir(dataDir); err != nil {
		return 0, 0, err
	}
	// 写后必观察:恢复后的库必须自我证明(含身份连续性);不过=typed
	// OPERATION_UNCERTAIN,marker 留场(保护窗开着,重跑收口或人工裁决)。
	retired, verr := verifyRestoredDB(ctx, dataDir, facts)
	if verr != nil {
		return 0, 0, verr
	}
	return retired, retiredPushTargets, consumeCommitMarker(dataDir)
}

// pairArtifactSidecars 把活路径上的 -wal/-shm 改名进回滚产物(主文件
// 之后调用;ENOENT 各自可忍)。幂等:残留即在,重复调用无害。
func pairArtifactSidecars(live, artifact string) error {
	for _, suffix := range []string{"-wal", "-shm"} {
		if err := os.Rename(live+suffix, artifact+suffix); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("recovery: pair rollback %s: %w", suffix, err)
		}
	}
	return nil
}

// verifyRestoredDB 是替库后的写后必观察:重新打开实际状态,schema/化身
// 与归档事实相等、完整性与外键干净、留存账号的身份配对完整(身份连续
// 性硬闸,configarchive.ValidateDBState 闸 5——§6.1 的「留存账号」核对
// 半边;拆散=撕裂/异源世界,换库结局未证明)。通过后把「文件身份记录」
// 报告半边的退休身份计数带回给调用方(§6.1 显式报告,不拒绝)。任何一
// 条不过=换库结局未证明。
func verifyRestoredDB(ctx context.Context, dataDir string, facts SnapshotFacts) (int64, error) {
	q, err := sqlite.OpenReadOnlyFile(dbPath(dataDir))
	if err != nil {
		return 0, errs.E(errs.CodeOperationUncertain,
			"restored database failed verification", "cause", err.Error(),
			"rollbackArtifact", dbPath(dataDir)+rollbackArtifactSuffix)
	}
	defer func() { _ = q.Close() }()
	if err := configarchive.ValidateDBState(ctx, q, archiveManifest{
		Format:        ArchiveFormat,
		FormatVersion: ArchiveFormatVersion,
		SchemaVersion: facts.SchemaVersion,
		DBIncarnation: facts.DBIncarnation,
		DBRole:        facts.DBRole,
	}, archiveNamespace); err != nil {
		return 0, errs.E(errs.CodeOperationUncertain,
			"restored database failed verification",
			"cause", err.Error(),
			"rollbackArtifact", dbPath(dataDir)+rollbackArtifactSuffix)
	}
	retired, err := configarchive.CountRetiredIdentityRecords(ctx, q)
	if err != nil {
		return 0, errs.E(errs.CodeOperationUncertain,
			"restored database failed verification",
			"cause", err.Error(),
			"rollbackArtifact", dbPath(dataDir)+rollbackArtifactSuffix)
	}
	return retired, nil
}

// RestorePreview 是 dry-run 预览:归档事实 + 目标现状 + 两臂差异。
// 零变更。
type RestorePreview struct {
	Facts SnapshotFacts `json:"facts"`
	// 归档侧资源投影(恢复后的世界里将存在的绑定承载行,计数级如实)。
	Exported []ResourceRef `json:"exported"`
	// 目标可投影时(current 类)的两臂差异;不可投影时 TargetClass
	// 如实给出原因——缺失/损坏的目标不猜差异。
	OnlyInExport   []ResourceRef `json:"onlyInExport,omitempty"`
	OnlyInTarget   []ResourceRef `json:"onlyInTarget,omitempty"`
	TargetDiffDone bool          `json:"targetDiffDone"`
	TargetClass    DBClass       `json:"targetClass"`
	TargetDetail   string        `json:"targetDetail,omitempty"`
	// SessionsPresent:目标控制库带着可证明的 ACTIVE 会话(替库后旧
	// 会话整体作废;候选库的 ACTIVE 行在晋升前撤销——操作员需重新
	// 登录)。任何读取失败(库缺席/不可读/无表)=不报在场——预览零
	// 变更,库损伤由 TargetClass 另行如实报告。
	SessionsPresent bool `json:"sessionsPresent"`
}

// PreviewRestore 做 restore 的 dry-run:解密验包、投影两臂、盘点目标,
// 零写入数据目录(工作目录由调用方给临时盘)。
func PreviewRestore(ctx context.Context, vault ArchiveVault, dataDir, archivePath, identityPath string) (RestorePreview, error) {
	workDir, err := os.MkdirTemp("", "naslo-recovery-preview-*")
	if err != nil {
		return RestorePreview{}, fmt.Errorf("recovery: create preview workdir: %w", err)
	}
	defer func() { _ = os.RemoveAll(workDir) }()
	facts, err := VerifyArchive(ctx, vault, archivePath, identityPath, workDir)
	if err != nil {
		return RestorePreview{}, err
	}
	exported, err := projectSnapshotResources(ctx, filepath.Join(workDir, snapshotMemberName))
	if err != nil {
		return RestorePreview{}, err
	}
	preview := RestorePreview{Facts: facts, Exported: exported}
	// 会话在场:目标活库里可证明的 ACTIVE 会话数(只读)。任何错误折叠
	// 为不报在场——预览零变更;目标库的损伤与否 TargetClass 已另行如实
	// 报告,不在会话计数里重复定罪。
	if n, err := countActiveSessions(ctx, dbPath(dataDir)); err == nil && n > 0 {
		preview.SessionsPresent = true
	}
	status := classifyControlDB(ctx, dbPath(dataDir))
	preview.TargetClass = status.Class
	preview.TargetDetail = status.Detail
	if status.Class == DBClassCurrent {
		target, err := projectFileResources(ctx, dbPath(dataDir))
		if err != nil {
			return RestorePreview{}, err
		}
		preview.OnlyInExport, preview.OnlyInTarget = diffResources(exported, target)
		preview.TargetDiffDone = true
	}
	return preview, nil
}
