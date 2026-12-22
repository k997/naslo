package storage

// quota_walker.go — NAS 写面配额的 du 用量观察(naslo-4dt)。quota.go 头注
// 的契约在此兑现:「观察源=文件系统本身(du 语义的台账聚合);生产 walker
// 归装配层 Provider 面,本文件只定义端口与台账」——分工:
//
//   - 走树与落账在本文件(域面):du 语义实现 + scope→目录解析 + 逐 scope
//     RecordUsage。scope→目录解析通过固定 opdb 查询读
//     shared_folders/space_bindings(不 import sharing 包,域包零 import);
//   - 时机归装配(cmd/nasd 循环组的有界轮询,装配常量节律):用量数字无
//     实时性承诺,新鲜度预算由消费方(写面闸 naslo-6d0 的 EvaluateWrite
//     调用方)逐次声明,本面只保证「读回的每个数字携带自己的 observedAt」。
//
// 观察语义(全部钉测,quota_walker_test.go):
//   - du 语义 = GNU du 缺省:Lstat 不穿 symlink;每个走到的条目——目录、
//     常规文件、symlink、FIFO/socket/设备——计入自身 st_blocks*512(分配
//     块,非 apparent size)。symlink 自身占的块计入、目标绝不跟随(GNU
//     du 9.12 实测:btrfs symlink 自占 4096B,tmpfs 内联 symlink 0 块;
//     「非 regular 零计入」不是 du 缺省,是本文件曾凭印象写错的语义,
//     naslo-066o 用实机 du 对账揭穿);同一 (dev,ino) 一次树内
//     只计一次(硬链接首见者胜)。
//   - observedAt = 走树开始时刻:走树期间树在变,证据的最老端是起点,
//     新鲜度预算按最老可能真相裁决——不按走完时刻虚报新鲜。
//   - 三态逐 scope(纪律 4/5):目录不可解析或走树失败 → typed skip 留痕,
//     绝不落部分数字(部分 du 冒充全量是谎报);台账缺席 = 闸按
//     OBSERVATION_STALE fail-closed 拒绝,诚实而不是可用性假象。限额行在
//     落账前被并发删除(登记面删除竞态)→ skip LIMIT_GONE,如实呈现。
//   - 层面:本 walker 只观察 NAS 写面两层的 SHARED_FOLDER 半边 = 目录整
//     树 du;USER 层按 (用户, 空间) 登记、用量归因锚在 NAS 写面台账
//     (naslo-ii0m:写面结算腿逐笔记账,不走 du 走树——M1 的 NAS-managed
//     用户没有磁盘 uid 可枚举(identity/delete_guard.go:POSIX inode 属主
//     控制库不可枚举),且写面进程身份是服务账号,磁盘属主与写入主体
//     无关,uid 过滤的契约锚与属主归因双双缺席);SPACE 层归后端原生强
//     制(ZFS,naslo-0t4.3 面),不在本 walker 词表(登记即被能力端口签
//     字,观察与生命周期归后端面)。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"strings"
	"syscall"
	"time"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// UsageObservation 是一次成功的 scope 用量观察(台账落账的事实投影)。
type UsageObservation struct {
	Layer      QuotaLayer
	SubjectUID string
	ScopeUID   string
	// Dir 是被走的真实目录(证据可回查;路径是访问位置,§3.2)。
	Dir        string
	Bytes      int64
	ObservedAt time.Time
}

// UsageSkip 是一次未落账的 scope 观察(typed 留痕,报告面逐条携带)。
type UsageSkip struct {
	Layer      QuotaLayer
	SubjectUID string
	ScopeUID   string
	// Reason 是 skip 词汇常量;Detail 是证据文本(缺席事实/错误链)。
	Reason string
	Detail string
}

// UsageWalkReport 是一轮观察的逐 scope 结局(全部留痕,绝不静默)。
type UsageWalkReport struct {
	Observed []UsageObservation
	Skipped  []UsageSkip
}

// skip 词汇(报告/日志留痕用;读回面不出现)。
const (
	// SkipFolderNotActive:限额主体目录行缺席或非 Active(墓碑/遗留行)
	// ——没有在册目录就没有可观察的树。
	SkipFolderNotActive = "FOLDER_NOT_ACTIVE"
	// SkipSpaceNoBindingPath:目录所属空间无绑定行或绑定无路径——共享
	// 目录真实位置无法解析(smbwiring spaceHostRoot 同一缺席事实)。
	SkipSpaceNoBindingPath = "SPACE_NO_BINDING_PATH"
	// SkipUserNoPosixAnchor:USER 层的属主归因锚缺席——限额行没有可归
	// 因的属主锚(NAS-managed 用户无可枚举磁盘 uid,登记面也没有为它锚
	// 定写面台账),写面闸对这种限额如实拒绝而非折算为零(naslo-ii0m;
	// 词形保留作拒绝 wire 词,证据语义见 EvaluateWrite USER 腿)。
	SkipUserNoPosixAnchor = "USER_LAYER_NO_POSIX_ANCHOR"
	// SkipWalkFailed:走树失败(目录缺席/不可读/不是目录)——结果不是
	// 数字,是失败;台账保持缺席或旧值,闸按预算裁决。
	SkipWalkFailed = "WALK_FAILED"
	// SkipLimitGone:走树成功而落账时限额行已被并发删除(登记面删除
	// 竞态)——观察跟着限额走,没有限额的观察没有语义。
	SkipLimitGone = "LIMIT_GONE"
	// SkipLayerOutOfVocabulary:限额行携带本 walker 词表之外的层(防御性
	// 出口;列表查询已按层过滤,出现即词表漂移)。
	SkipLayerOutOfVocabulary = "LAYER_OUT_OF_VOCABULARY"
)

// LayerUsageObservable 报告本构建的用量观察通道对某 NAS 写面层是否在位
// (读回面 WriteFaceUsable 投影的单源事实):SHARED_FOLDER 走树观察在位
// (naslo-4dt);USER 层写面台账在位(naslo-ii0m——登记锚定 + 写面结算
// 记账,语义见 BookUserWriteFaceUsage/EvaluateWrite);SPACE 层归后端原
// 生强制,不进 NAS 写面闸,本词不对其表态(词表之外的层如实答 false)。
func LayerUsageObservable(layer QuotaLayer) bool {
	return layer == QuotaLayerSharedFolder || layer == QuotaLayerUser
}

// ObserveQuotaUsage 跑一轮完整观察:列出全部 NAS 写面层限额,逐 scope 解析
// 真实目录、du 走树、RecordUsage。返回逐 scope 结局报告(调用方留痕);
// 控制面读失败(限额列表/落账的 DB 错误)是整轮失败——证据通道失灵不是
// 「零限额」;单 scope 的目录级失败只 skip 该 scope,不拦其他 scope
// (一个空间挂载异常不拔掉其他空间的台账)。
func ObserveQuotaUsage(ctx context.Context, db ControlDB) (UsageWalkReport, error) {
	limits, err := listNASWriteFaceQuotas(ctx, db)
	if err != nil {
		return UsageWalkReport{}, err
	}
	rep := UsageWalkReport{Observed: []UsageObservation{}, Skipped: []UsageSkip{}}
	for _, limit := range limits {
		layer := QuotaLayer(limit.Layer)
		skip := func(reason, detail string) {
			rep.Skipped = append(rep.Skipped, UsageSkip{
				Layer: layer, SubjectUID: limit.SubjectUID, ScopeUID: limit.ScopeUID,
				Reason: reason, Detail: detail,
			})
		}
		switch layer {
		case QuotaLayerSharedFolder:
		default:
			skip(SkipLayerOutOfVocabulary, "layer outside the NAS write-face walker vocabulary")
			continue
		}
		dir, reason, detail, ok, err := sharedFolderHostDir(ctx, db, limit.SubjectUID)
		if err != nil {
			return rep, err
		}
		if !ok {
			skip(reason, detail)
			continue
		}
		started := time.Now()
		bytes, err := walkDU(ctx, dir)
		if err != nil {
			skip(SkipWalkFailed, err.Error())
			continue
		}
		if err := RecordUsage(ctx, db, layer, limit.SubjectUID, limit.ScopeUID,
			Usage{Bytes: bytes, ObservedAt: started}); err != nil {
			if errs.Is(err, errs.CodeNotFound) {
				skip(SkipLimitGone, "the quota limit row was deleted while the walk ran")
				continue
			}
			return rep, err
		}
		rep.Observed = append(rep.Observed, UsageObservation{
			Layer: layer, SubjectUID: limit.SubjectUID, ScopeUID: limit.ScopeUID,
			Dir: dir, Bytes: bytes, ObservedAt: started,
		})
	}
	return rep, nil
}

// listNASWriteFaceQuotas 列出 walker 词表内的限额(SHARED_FOLDER;USER
// 层台账归写面结算腿记账,SPACE 层是后端原生语义——都不进 du 走树)。
// 确定序。
func listNASWriteFaceQuotas(ctx context.Context, db ControlDB) ([]QuotaLimit, error) {
	var out []QuotaLimit
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).StorageListFolderWalkQuotas(ctx)
		if err != nil {
			return fmt.Errorf("storage: list write-face quota limits: %w", err)
		}
		for _, row := range rows {
			l, err := quotaLimitFromQueryFields(row.Uid, row.Layer, row.SubjectUid, row.ScopeUid,
				row.LimitBytes, row.EntityVersion, row.CreatedAt, row.UpdatedAt)
			if err != nil {
				return err
			}
			out = append(out, l)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// sharedFolderHostDir 解析 SHARED_FOLDER 限额主体的真实目录:Active 目录行
// (SQL 直读,setQuotaTx 同一先例)+ 所属空间的绑定挂载根(smbwiring
// spaceHostRoot 的同源事实)。目录行缺席/墓碑与绑定缺席是 typed skip 事实
// (ok=false 携带 skip 词与证据文本),不是错误。
func sharedFolderHostDir(ctx context.Context, db ControlDB, folderUID string) (dir, reason, detail string, ok bool, err error) {
	var spaceUID, folderPath, status string
	err = db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).StorageGetSharedFolderUsageFacts(ctx, folderUID)
		if errors.Is(err, sql.ErrNoRows) {
			return errSkipFact(SkipFolderNotActive, "folder row absent")
		}
		if err != nil {
			return fmt.Errorf("storage: load shared folder %s for usage walk: %w", folderUID, err)
		}
		spaceUID, folderPath, status = row.SpaceID, row.Path, row.Status
		if status != "Active" { // 与 setQuotaTx 同一先例:字面量,不 import sharing
			return errSkipFact(SkipFolderNotActive, fmt.Sprintf("folder status is %s", status))
		}
		return nil
	})
	if err != nil {
		var sf *skipFact
		if errors.As(err, &sf) {
			return "", sf.reason, sf.detail, false, nil
		}
		return "", "", "", false, err
	}
	binding, err := GetBinding(ctx, db, spaceUID)
	if errs.Is(err, errs.CodeNotFound) {
		return "", SkipSpaceNoBindingPath,
			fmt.Sprintf("space %s carries no backend binding", spaceUID), false, nil
	}
	if err != nil {
		return "", "", "", false, fmt.Errorf("storage: load binding of space %s for usage walk: %w", spaceUID, err)
	}
	root := strings.TrimSpace(binding.Path)
	if root == "" {
		return "", SkipSpaceNoBindingPath,
			fmt.Sprintf("the backend binding of space %s records no access path", spaceUID), false, nil
	}
	// 共享目录真实位置 = 空间绑定挂载根 + 空间内路径(smbwiring
	// renderInput 的同款 Join;folder.Path 是空间内 canonical 相对路径)。
	return filepath.Join(root, filepath.FromSlash(folderPath)), "", "", true, nil
}

// skipFact 是 scope 级缺席事实的内部信号(与 DB 错误分流:缺席=skip,
// 通道失灵=整轮失败),携带 skip 词与证据文本。
type skipFact struct {
	reason string
	detail string
}

func (e *skipFact) Error() string { return e.reason + ": " + e.detail }

func errSkipFact(reason, detail string) error { return &skipFact{reason: reason, detail: detail} }

// walkDU 是 du 语义的目录聚合(production du):Lstat 不穿 symlink;每个
// 走到的条目(目录、常规文件、symlink、FIFO/socket/设备)计入自身
// st_blocks*512——GNU du 缺省对 lstat 到的一切条目计分配块,symlink 绝
// 不跟随但自身占的块计入(btrfs symlink 自占 4096B,tmpfs 内联 symlink
// 0 块);同 (dev,ino) 硬链接一次树内只计一次。任何一次读失败(目录
// 不可读/条目竞态消失)整树失败——部分数字绝不冒充全量;ctx 取消随
// WalkDir 传播。根必须是目录(指向文件是解析事实漂移,typed 拒绝不猜)。
func walkDU(ctx context.Context, dir string) (int64, error) {
	fi, err := os.Lstat(dir)
	if err != nil {
		return 0, fmt.Errorf("storage: du target %s: %w", dir, err)
	}
	if !fi.IsDir() {
		return 0, fmt.Errorf("storage: du target %s is not a directory (%s)", dir, fi.Mode())
	}
	var total int64
	counted := map[string]bool{} // "dev:ino" — 已计入的条目(硬链接去重)
	err = filepath.WalkDir(dir, func(path string, d fs.DirEntry, err error) error {
		if err != nil {
			return err // 一次读不成,整树失败:宁缺毋假
		}
		if err := ctx.Err(); err != nil {
			return err
		}
		info, err := d.Info() // Lstat 语义:WalkDir 绝不跟随 symlink
		if err != nil {
			return err
		}
		blocks, key, err := statBlocksKeyed(info)
		if err != nil {
			return err
		}
		if counted[key] {
			return nil // 硬链接:同 (dev,ino) 首见者胜(du 树内语义)
		}
		counted[key] = true
		total += blocks
		return nil
	})
	if err != nil {
		return 0, fmt.Errorf("storage: du walk %s: %w", dir, err)
	}
	return total, nil
}

// statBlocksKeyed 从一次 Lstat 的 Sys 取分配块字节数(st_blocks*512 语义)
// 附带 (dev,ino) 去重键。
func statBlocksKeyed(info fs.FileInfo) (int64, string, error) {
	st, ok := info.Sys().(*syscall.Stat_t)
	if !ok {
		return 0, "", fmt.Errorf("storage: du walk: unsupported stat type %T", info.Sys())
	}
	return st.Blocks * 512, fmt.Sprintf("%d:%d", st.Dev, st.Ino), nil
}
