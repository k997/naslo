package apps

// upgradeofficial.go — 官方集成应用跨版本升级的生产接线(naslo-vpve):
// 把版本无关的 UpgradeTransaction(upgradejournal.go)接到真实世界上。
// 集成层只提供应用专有的三个钩子(快照/验证/恢复),其余腿全部落在域既
// 有机械上:Runtime 缝(Pull/Down/Up/Ps)、盘面放置(placeComposeFile/
// placeEnvFile/hashFile)、CAS 两段式。
//
// 与 jellyfin.go/immich.go 现有升级动词的关系:同版本内的声明更新
// (端口/身份/媒体挂载变化)走原 place → CAS → Up 路径——那不是在版本间
// 迁移,没有数据面代际风险;跨版本(矩阵声明的源→目标)走本驱动,
// journal 记录每个故障窗口的实际相位。判定只看观测到的声明代际与策展
// 目标代际是否不同:不同 = 跨版本,矩阵不认的来源 typed 拒绝(cqi3 窗口
// 1:未知/未验收版本直接拒绝,不用 health=200 放行)。
//
// 备份绑定事实(cqi3 窗口 3):备份目录逐文件记录 sha256、mode、size 与
// 旧代际镜像引用;fsync + 目录 fsync 后读回对账,证据未齐拒绝停旧应用。
// 备份 .env 是 0600(口令是凭据,不进证据/审计)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io"
	"net/http"
	"os"
	"path/filepath"
	"sort"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// officialUpgradeHooks 是集成层注入的应用专有腿(每个官方集成一份;
// 域不 import 集成包——钩子由动词文件装配,同 Runtime 缝的方向)。
type officialUpgradeHooks struct {
	// SnapshotData 取应用一致性数据快照并验证。proven=false = 快照在
	// 场但一致性不可证明(cqi3 窗口 5:不支持一致性备份则拒绝自动回退
	// 保证——升级前须有调用方的独立确认,见 UpgradeOptions)。
	SnapshotData func(ctx context.Context) (proven bool, err error)
	// VerifyNew 验证新代际:契约版本/主体隔离/核心读写全齐才通过
	// (窗口 10;单项通过不足)。返回的证据行进 journal。
	VerifyNew func(ctx context.Context) (evidence string, err error)
	// RollbackOld 执行恢复:旧声明+旧镜像重启并验证旧代际重新服务
	// (窗口 12;known=false = 不可证,保留备份与占用)。
	RollbackOld func(ctx context.Context) (known bool, err error)
}

// officialUpgradePlan 是一次跨版本升级的全部输入(动词层装配)。
type officialUpgradePlan struct {
	// FromGeneration / ToGeneration 是声明代际标识(进 journal)。
	FromGeneration string
	ToGeneration   string
	// Compose 是新 compose 声明字节(已由集成层渲染)。
	Compose string
	// EnvParams 是新 .env 的插值参数(端口/身份/口令;经 placeEnvFile
	// 的 0600 通道落盘,与安装动词同一机械)。
	EnvParams map[string]string
	// RollbackGuaranteeAccepted 声明调用方已确认:无证明一致的数据
	// 快照时,升级不可自动回退(cqi3 窗口 5 的"独立确认或阻断")。
	RollbackGuaranteeAccepted bool
	// TargetImageDigests 是目标代际镜像的固定 digest(版本支持矩阵的
	// 核对事实:镜像引用 → sha256)。注册表拒绝(镜像代理限流/离线部
	// 署)时,拉取腿以"本地镜像的 RepoDigest 与钉值逐字相等"证明目标
	// 镜像在场——固定 digest 由此是部署面可执行的判据,不只是上游核
	// 对注记。空表 = 无本地核对能力,注册表失败即失败。
	TargetImageDigests map[string]string
}

// officialUpgradeOutcome 是驱动的结算事实(动词层翻译成审计与回执)。
type officialUpgradeOutcome struct {
	Journal UpgradeJournal
	// Receipt 是最后一条 Runtime 回执(起新/停止/拉取的观察事实;
	// 停止窗口的失败也带它,调用方如实呈现)。
	Receipt RuntimeReceipt
}

// runOfficialUpgrade 驱动一次跨版本升级:装配腿 → 跑事务 → 把停机世界
// 的事实交还动词层。事务自身不碰 apps 行的 CAS——CAS 由动词层在事务
// 成功后按既有纪律推进(升级成功才移动基线,失败/uncertain 行不动)。
func (s *Service) runOfficialUpgrade(ctx context.Context, uid string, plan officialUpgradePlan, hooks officialUpgradeHooks, opts UpgradeOptions) (officialUpgradeOutcome, error) {
	if s.runtime == nil {
		return officialUpgradeOutcome{}, errs.E(errs.CodeDependencyBlocked,
			"no container runtime is wired; the cross-version upgrade cannot be served",
			"uid", uid)
	}
	if len(plan.Compose) == 0 {
		return officialUpgradeOutcome{}, errs.E(errs.CodeSchemaInvalid,
			"the cross-version upgrade requires the new declaration bytes", "uid", uid)
	}
	composePath := filepath.Join(s.composeRoot, uid, composeFileName)
	envPath := filepath.Join(s.composeRoot, uid, envFileName)

	// pullNote 由拉取腿写入"注册表拒绝但钉值核对在场"的事实(见 drive 的
	// legSpec.note);事务在读回时把它追加进 journal 证据。placeNote 同款:
	// 放置腿写入备份绑定事实(备份目录 + 逐文件 digest),恢复腿据此对账。
	pullNote := ""
	placeNote := ""
	legs := UpgradeEffectLegs{
		PullImages: func(ctx context.Context) error {
			r := s.runtime.Pull(ctx, uid)
			if !r.Known && r.Err == nil {
				return errs.E(errs.CodeOperationUncertain,
					"image pull ended unobservable; only this attempt's staging is reclaimable",
					"uid", uid)
			}
			if r.Err == nil {
				return nil
			}
			// 注册表拒绝:目标镜像可能已在盘面(钉值核对)。逐张镜像读本地
			// RepoDigest 与矩阵钉值比对——全部相等才认定在场,任一等不上
			// 或读不可证,拉取失败原样成立(fail-closed,不猜)。
			evidence, perr := s.proveTargetImagesPresent(ctx, plan.TargetImageDigests)
			if perr != nil {
				return errors.Join(r.Err, perr)
			}
			pullNote = "registry refused the pull; target images proven present at the pinned digests (" + evidence + ")"
			return nil
		},
		PlaceFiles: func(ctx context.Context) (bool, error) {
			proven, note, err := s.backupAndPlaceDeclaration(ctx, uid, composePath, envPath, plan)
			placeNote = note
			return proven, err
		},
		SnapshotData: func(ctx context.Context) (bool, error) {
			proven := false
			if hooks.SnapshotData != nil {
				var err error
				proven, err = hooks.SnapshotData(ctx)
				if err != nil {
					return false, err
				}
			}
			// 无快照钩子 = 应用不声明数据快照能力:一致性不可证明。
			// cqi3 窗口 5:不支持一致性备份则拒绝自动回退保证——调用方
			// 未独立确认时阻断(缺资格不静默继续,原则 7)。
			if !proven && !opts.RollbackGuaranteeAccepted {
				return false, errs.E(errs.CodePreconditionRequired,
					"the application cannot prove a consistent data snapshot; automatic rollback is refused and the upgrade needs the explicit acceptance",
					"uid", uid)
			}
			return proven, nil
		},
		StopOld: func(ctx context.Context) (bool, error) {
			r := s.runtime.Down(ctx, uid)
			if !r.Known && r.Err == nil {
				return false, nil
			}
			return true, r.Err
		},
		StartNew: func(ctx context.Context) (bool, error) {
			r := s.runtime.Up(ctx, uid)
			if !r.Known && r.Err == nil {
				return false, nil
			}
			return true, r.Err
		},
		VerifyNew: func(ctx context.Context) (string, error) {
			if hooks.VerifyNew == nil {
				return "", errs.E(errs.CodeDependencyBlocked,
					"no verification hook is wired; the new generation cannot be proven", "uid", uid)
			}
			evidence, err := hooks.VerifyNew(ctx)
			if err != nil {
				return "", err
			}
			// 观察面交叉核验:引擎读回的服务必须全部 running(单项健康
			// 通过不足,窗口 10)。
			r := s.runtime.Ps(ctx, uid)
			if !r.Known {
				return "", errs.E(errs.CodeOperationUncertain,
					"the service read-back after the upgrade converge is unprovable", "uid", uid)
			}
			if r.Err != nil {
				return "", r.Err
			}
			if len(r.Services) == 0 {
				return "", errs.E(errs.CodeInternal,
					"the upgraded project presents no services; verification refuses", "uid", uid)
			}
			for _, svc := range r.Services {
				if svc.State != "running" {
					return "", errs.E(errs.CodeDependencyBlocked,
						fmt.Sprintf("service %s is %s after the converge; the upgrade is not verified", svc.Service, svc.State),
						"uid", uid, "service", svc.Service, "state", svc.State)
				}
			}
			return evidence, nil
		},
		RollbackOld: func(ctx context.Context) (bool, error) {
			if hooks.RollbackOld == nil {
				return false, errs.E(errs.CodeDependencyBlocked,
					"no rollback hook is wired; recovery cannot be proven", "uid", uid)
			}
			return hooks.RollbackOld(ctx)
		},
		Observe: func(ctx context.Context) (UpgradeObservation, error) {
			return s.observeUpgradeWorld(ctx, uid, composePath, plan.ToGeneration)
		},
	}
	tx := NewUpgradeTransaction(s.db, uid, legs).WithNotes(transactionNotes{pull: &pullNote, place: &placeNote})
	j, err := tx.Run(ctx, plan.FromGeneration, plan.ToGeneration)
	if err != nil {
		return officialUpgradeOutcome{Journal: j}, err
	}
	// 事务成功后读回最终服务面(起新腿的观察事实,供审计与回执)。
	r := s.runtime.Ps(ctx, uid)
	return officialUpgradeOutcome{Journal: j, Receipt: r}, nil
}

// backupAndPlaceDeclaration 是放置腿(窗口 3/6):先把现有 compose/.env
// 备份到 journal 绑定的备份目录并逐文件读回对账,再原子放置新字节;备份
// 未证明 = 拒绝把混合代际当作可恢复。半套落盘的进程死亡由事务的不可
// 观察结局表达(窗口 6)。返回的 backupNote 是绑定事实的证据行(备份目录
// + 逐文件 name:sha256:size:mode)——经 transactionNotes.place 槽进 journal,
// 恢复腿按它对账(naslo-ippx:事实计算后丢弃 = 恢复没有可对账的已证材料)。
func (s *Service) backupAndPlaceDeclaration(ctx context.Context, uid, composePath, envPath string, plan officialUpgradePlan) (proven bool, backupNote string, err error) {
	now := time.Now()
	backupDir := filepath.Join(s.composeRoot, uid, fmt.Sprintf("upgrade-backup-%s", jsonx.FormatTime(now)))
	if err := os.MkdirAll(backupDir, 0o700); err != nil {
		return false, "", fmt.Errorf("apps: create upgrade backup dir: %w", err)
	}
	// 绑定事实:每个现存文件记录 sha256 + mode + size(dev/ino 由读回
	// 的 Stat 携带);缺文件不是错误——首次放置前盘面可以只有声明之一。
	var facts []backupFact
	for _, src := range []string{composePath, envPath} {
		info, err := os.Stat(src)
		if err != nil {
			if errors.Is(err, os.ErrNotExist) {
				continue
			}
			return false, "", fmt.Errorf("apps: stat declaration %s: %w", src, err)
		}
		digest, err := hashFile(src)
		if err != nil {
			return false, "", fmt.Errorf("apps: hash declaration %s: %w", src, err)
		}
		dst := filepath.Join(backupDir, filepath.Base(src))
		if err := copyFileSync(src, dst, 0o600); err != nil {
			return false, "", fmt.Errorf("apps: back up declaration %s: %w", src, err)
		}
		// 读回对账(写后必观察,原则 1):备份字节必须逐字节等于原件。
		backDigest, err := hashFile(dst)
		if err != nil {
			return false, "", fmt.Errorf("apps: hash backup %s: %w", dst, err)
		}
		if backDigest != digest {
			return false, "", errs.E(errs.CodeInternal,
				"the declaration backup did not read back byte-identical; refusing to place the new generation",
				"uid", uid, "file", filepath.Base(src))
		}
		facts = append(facts, backupFact{name: filepath.Base(src), sha256: digest, mode: info.Mode().Perm(), size: info.Size()})
	}
	// 目录 fsync:备份的耐久性先于任何新字节落盘。
	if err := syncDir(backupDir); err != nil {
		return false, "", fmt.Errorf("apps: fsync upgrade backup dir: %w", err)
	}
	// 放置新声明(原子替换 + 读回由 place* 内部保证)。
	if _, err := s.placeComposeFile(uid, plan.Compose); err != nil {
		return false, "", err
	}
	if err := s.placeEnvFile(uid, plan.EnvParams); err != nil {
		return false, "", err
	}
	// 读回对账:盘面字节必须等于本事务放置的字节(外部改写在此现形)。
	placed, err := hashFile(composePath)
	if err != nil {
		return false, "", fmt.Errorf("apps: read back placed compose: %w", err)
	}
	if placed != hashContent(plan.Compose) {
		return false, "", errs.E(errs.CodeOperationUncertain,
			"the placed declaration does not read back as this transaction's bytes; external drift, observing instead of continuing",
			"uid", uid)
	}
	return true, renderDeclarationBackup(backupDir, facts), nil
}

// backupFact 是放置腿记下的一个备份绑定事实(恢复腿的对账材料)。
type backupFact struct {
	name   string
	sha256 string
	size   int64
	mode   os.FileMode
}

// declarationBackupPrefix 是绑定事实证据行的词头(parse 按它定位)。
const declarationBackupPrefix = "declaration backup at "

// renderDeclarationBackup 把绑定事实渲染成一行证据:备份目录路径与逐文件
// name:sha256:size:mode 同一渲染点(facts 按 [compose, env] 固定序渲染,
// 证据行确定)。空表 = 无可绑定文件(首次放置前盘面空),返回空串不占槽。
func renderDeclarationBackup(dir string, facts []backupFact) string {
	if len(facts) == 0 {
		return ""
	}
	parts := make([]string, 0, len(facts))
	for _, f := range facts {
		parts = append(parts, fmt.Sprintf(" %s:sha256:%s:size:%d:mode:%04o", f.name, f.sha256, f.size, f.mode))
	}
	return declarationBackupPrefix + dir + ":" + strings.Join(parts, ",")
}

// parseDeclarationBackup 从 journal 证据链解析放置腿的绑定事实。没有该行
// = 没有可对账的恢复材料(fail-closed:恢复拒绝,不 glob 猜目录)。
func parseDeclarationBackup(evidence string) (dir string, facts []backupFact, ok bool) {
	for _, seg := range strings.Split(evidence, " | ") {
		if !strings.HasPrefix(seg, declarationBackupPrefix) {
			continue
		}
		rest := strings.TrimPrefix(seg, declarationBackupPrefix)
		dirFiles := strings.SplitN(rest, ": ", 2)
		if len(dirFiles) != 2 {
			return "", nil, false
		}
		for _, item := range strings.Split(dirFiles[1], ",") {
			parts := strings.Split(strings.TrimSpace(item), ":")
			if len(parts) != 7 || parts[1] != "sha256" || parts[3] != "size" || parts[5] != "mode" {
				return "", nil, false
			}
			size, serr := strconv.ParseInt(parts[4], 10, 64)
			if serr != nil {
				return "", nil, false
			}
			mode, merr := strconv.ParseUint(parts[6], 8, 32)
			if merr != nil {
				return "", nil, false
			}
			facts = append(facts, backupFact{name: parts[0], sha256: parts[2], size: size, mode: os.FileMode(mode)})
		}
		return dirFiles[0], facts, len(facts) > 0
	}
	return "", nil, false
}

// restoreDeclarationFromBackup 是恢复腿的声明材料还原(pre-start-rollback
// /restore-required 的执行面):按 journal 的已证绑定事实恢复声明文件。
// 复核先于放回——每个备份文件对证据里的 sha256 重算,一字节之差即 typed
// 拒绝(备份在场不等于备份可信);证据缺席同样拒绝(没有已证事实就没有
// 恢复,不 glob 猜目录)。放回后读回对账,mode 按记录恢复。
func (s *Service) restoreDeclarationFromBackup(ctx context.Context, uid string) (string, error) {
	var row opdb.AppUpgradeJournal
	rerr := s.db.Read(ctx, func(q sqlite.Querier) error {
		var qerr error
		row, qerr = opdb.New(sqlite.ReadOnly{Querier: q}).GetLatestUpgradeJournalByApp(ctx, uid)
		return qerr
	})
	if rerr != nil {
		if errors.Is(rerr, sql.ErrNoRows) {
			return "", errs.E(errs.CodeNotFound,
				"apps: no upgrade journal exists for this app; nothing proves a backup", "uid", uid)
		}
		return "", rerr
	}
	j, jerr := journalFromRow(row)
	if jerr != nil {
		return "", jerr
	}
	dir, facts, ok := parseDeclarationBackup(j.Evidence)
	if !ok {
		return "", errs.E(errs.CodeDependencyBlocked,
			"apps: the journal records no proven backup facts; restore refuses without provenance",
			"uid", uid, "journalId", j.ID)
	}
	for _, f := range facts {
		digest, derr := hashFile(filepath.Join(dir, f.name))
		if derr != nil {
			return "", errs.E(errs.CodeDependencyBlocked,
				"apps: the backup "+f.name+" cannot be read for verification",
				"uid", uid, "journalId", j.ID, "file", f.name)
		}
		if digest != f.sha256 {
			return "", errs.E(errs.CodeDependencyBlocked,
				"apps: the backup "+f.name+" does not match the digest proven at place time; restore refuses",
				"uid", uid, "journalId", j.ID, "file", f.name, "reason", "BACKUP_DIGEST_MISMATCH")
		}
	}
	for _, f := range facts {
		dst := filepath.Join(s.composeRoot, uid, f.name)
		if cerr := copyFileSync(filepath.Join(dir, f.name), dst, f.mode); cerr != nil {
			return "", fmt.Errorf("apps: restore declaration %s: %w", f.name, cerr)
		}
		if merr := os.Chmod(dst, f.mode); merr != nil {
			return "", fmt.Errorf("apps: restore declaration mode %s: %w", f.name, merr)
		}
		// 放回后读回对账(写后必观察,原则 1)。
		back, herr := hashFile(dst)
		if herr != nil {
			return "", fmt.Errorf("apps: read back restored %s: %w", f.name, herr)
		}
		if back != f.sha256 {
			return "", errs.E(errs.CodeInternal,
				"apps: the restored "+f.name+" did not read back as the proven backup",
				"uid", uid, "file", f.name)
		}
	}
	return fmt.Sprintf("declarations restored from the proven backup at %s (%d files re-verified)", dir, len(facts)), nil
}

// observeUpgradeWorld 是只读观察腿:当前世界事实(新/旧代际是否在服务、
// 盘面是否是新代际)。代际按声明文件的镜像引用与目标代际比对判定——
// 记录的事实(声明)与活的事实(引擎读回)分开呈现,不互相顶替。
func (s *Service) observeUpgradeWorld(ctx context.Context, uid, composePath, toGeneration string) (UpgradeObservation, error) {
	obs := UpgradeObservation{}
	r := s.runtime.Ps(ctx, uid)
	if !r.Known {
		return obs, errs.E(errs.CodeOperationUncertain,
			"the service read-back is unprovable; the upgrade world cannot be observed", "uid", uid)
	}
	for _, svc := range r.Services {
		if svc.State != "running" {
			continue
		}
		if svc.Image == "" {
			continue
		}
		if versionFromImageRef(svc.Image) == toGeneration {
			obs.NewServing = true
		} else {
			obs.OldServing = true
		}
	}
	onDisk, err := declarationGeneration(composePath)
	if err != nil {
		return obs, err
	}
	obs.FilesAreNewGeneration = onDisk != "" && onDisk == toGeneration
	// 数据迁移可能性:新代际在服务即可能已迁移(启动即可能)。
	obs.DataMigrationPossible = obs.NewServing
	return obs, nil
}

// declarationGeneration 从盘面 compose 声明读出镜像代际(本集成自己的
// 渲染形状:server 服务下第一条 image: 行)。声明缺席 = 空串(首次放置
// 前的诚实事实)。
func declarationGeneration(composePath string) (string, error) {
	raw, err := os.ReadFile(composePath)
	if err != nil {
		if errors.Is(err, os.ErrNotExist) {
			return "", nil
		}
		return "", fmt.Errorf("apps: read declaration for generation: %w", err)
	}
	return firstImageTag(string(raw)), nil
}

// copyFileSync 复制一个文件并 fsync 其字节(备份耐久性,原则 3:昂贵/
// 关键写不进推断)。
func copyFileSync(src, dst string, mode os.FileMode) error {
	raw, err := os.ReadFile(src)
	if err != nil {
		return err
	}
	if err := os.WriteFile(dst, raw, mode); err != nil {
		return err
	}
	f, err := os.Open(dst)
	if err != nil {
		return err
	}
	defer f.Close()
	return f.Sync()
}

// syncDir fsync 一个目录(目录项的耐久性;备份"落盘"的证据)。
func syncDir(dir string) error {
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// firstImageTag 从本集成自己渲染的 compose 声明里读出第一个 image:
// 引用的 tag(渲染顺序把 server 服务放在首位——Jellyfin 单服务、Immich
// 四服务栈的 server 第一,故第一行即数据面服务的代际标记)。声明里没有
// image: 行 = 空串(诚实:没有可判读的代际)。
func firstImageTag(compose string) string {
	for _, line := range strings.Split(compose, "\n") {
		trimmed := strings.TrimSpace(line)
		if !strings.HasPrefix(trimmed, "image:") {
			continue
		}
		ref := strings.TrimSpace(strings.TrimPrefix(trimmed, "image:"))
		return versionFromImageRef(ref)
	}
	return ""
}

// probeWait 是验证腿的就绪轮询预算:应用启动期(Jellyfin 的
// Degraded/loading、Immich 的迁移窗口)是诚实的"未就绪",不是失败;
// 确定性拒绝(契约词不符/非 2xx/连接层之外的错误)立即失败,不无限重试
// (纪律 6)。窗口 10 的全齐验证发生在就绪之后。
const (
	probeWaitDeadline = 3 * time.Minute
	probeWaitInterval = 3 * time.Second
)

// httpProbe 是一次有界 GET(验证腿的数据面探针;契约体词由调用方逐字
// 判定,不在此折算)。超时/非 2xx/超体都是 typed 拒绝——验证面不猜。
// 3xx 单独 typed 拒绝(CODE_DEPENDENCY_BLOCKED):探针不跟随重定向,
// 窗口 10 的验证证据只能来自登记端点本身——302 可把探针劫到登记实例
// 之外,跟随重定向等于放行伪造体词(naslo-ukzbs;集成侧全部出站客户端
// 同款裁决)。调用方以 errs.Is 区分该确定性拒绝与连接层未就绪。
func httpProbe(ctx context.Context, url string) ([]byte, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, url, nil)
	if err != nil {
		return nil, err
	}
	resp, err := probeClient.Do(req)
	if err != nil {
		return nil, err
	}
	defer resp.Body.Close()
	body, err := io.ReadAll(io.LimitReader(resp.Body, MaxProbeBodyBytes))
	if err != nil {
		return nil, err
	}
	if resp.StatusCode >= 300 && resp.StatusCode <= 399 {
		return nil, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("probe %s answered HTTP %d; the verification probe does not follow redirects", url, resp.StatusCode))
	}
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, fmt.Errorf("probe %s answered HTTP %d", url, resp.StatusCode)
	}
	return body, nil
}

// probeClient / MaxProbeBodyBytes 是验证腿的探针预算(数据面契约体词
// 是小 JSON;超界即不是本契约的端点)。CheckRedirect 返回
// ErrUseLastResponse:3xx 原样交给 httpProbe typed 拒绝,不跟随。
var probeClient = &http.Client{
	Timeout: 10 * time.Second,
	CheckRedirect: func(*http.Request, []*http.Request) error {
		return http.ErrUseLastResponse
	},
}

const MaxProbeBodyBytes = 1 << 20

// pollProbe 轮询一个契约判据直到就绪或预算耗尽。ready 返回 (ok, retry):
// ok=true 即就绪;retry=true 且 ok=false = 诚实的未就绪(启动期),继续
// 等;两者皆假 = 确定性拒绝,立即失败。判据由调用方给(体词逐字判定,
// 不在此折算)。
func pollProbe(ctx context.Context, ready func(context.Context) (ok bool, retry bool, err error)) error {
	deadline := time.Now().Add(probeWaitDeadline)
	for {
		ok, retry, err := ready(ctx)
		switch {
		case ok:
			return nil
		case err != nil:
			return err
		case !retry:
			return errs.E(errs.CodeDependencyBlocked,
				"the data-plane probe refused the contract deterministically; not retrying")
		}
		if !time.Now().Before(deadline) {
			return errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("the data plane never reached the contract within %s", probeWaitDeadline))
		}
		select {
		case <-ctx.Done():
			return ctx.Err()
		case <-time.After(probeWaitInterval):
		}
	}
}

// jellyfinStarting 是 Jellyfin 启动期健康体词的实机钉死词表(integrations/
// jellyfin/health.go 逐字:同一端点启动期回 200 + 这些体词,"200 即健康"
// 是错的)。轮询只在这些词与连接层未就绪上继续,其余体词立即失败。
func jellyfinStarting(body string) bool {
	switch {
	case strings.HasPrefix(body, "Degraded"):
		return true
	case strings.HasPrefix(body, "Jellyfin Server is loading"):
		return true
	}
	return false
}

// proveTargetImagesPresent 逐张核对目标镜像的本地 digest 与版本支持矩阵
// 的钉值(注册表拒绝时的在场证明)。全部相等才返回证据行;任一缺席、读不
// 可证或钉值不符 = typed 拒绝——拉取失败原样成立,不猜(fail-closed)。
func (s *Service) proveTargetImagesPresent(ctx context.Context, pinned map[string]string) (string, error) {
	if len(pinned) == 0 {
		return "", errs.E(errs.CodeDependencyBlocked,
			"the version support matrix pins no target image digests; a refused pull cannot be proven locally")
	}
	refs := make([]string, 0, len(pinned))
	for ref := range pinned {
		refs = append(refs, ref)
	}
	sort.Strings(refs) // 证据行确定(声明顺序不是事实)
	var proven []string
	for _, ref := range refs {
		want := pinned[ref]
		r := s.runtime.ImageDigest(ctx, ref)
		if !r.Known {
			return "", errs.E(errs.CodeOperationUncertain,
				fmt.Sprintf("the local digest of %s is unprovable; the refused pull stands", ref), "uid", ref)
		}
		if r.Err != nil {
			return "", r.Err
		}
		if r.Digest == "" || r.Digest != want {
			return "", errs.E(errs.CodeDependencyBlocked,
				fmt.Sprintf("local image %s does not carry the pinned digest", ref),
				"ref", ref, "observed", r.Digest, "pinned", want)
		}
		proven = append(proven, ref+"@"+r.Digest)
	}
	return strings.Join(proven, " "), nil
}
