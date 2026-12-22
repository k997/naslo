package contentcore

// storageforeignrefs.go — 销毁预检的外域引用组合(naslo-zq3u;cmd/nasd(已退役,naslo-mht4)/
// storage_wiring.go 同名适配器的两进程落位):storage.ForeignReferenceSource
// 的生产实现,sharing/protection/sync 三腿同型问询。三域的台账都在 Core
// 自持库(§1.1:身份事实归 Core),销毁链(destroy_disk.go/destroy_zfs.go)
// 也在 Core 进程——组合件直读本库,零跨进程腿。腿集合是装配事实:新增
// 引用域必须扩本组合并同步 storageforeignrefs_test.go 的腿集钉测,漏扩 =
// 销毁面对该域失明。

import (
	"context"
	"fmt"
	"strings"

	"naslo/internal/domain/protection"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// sharingForeignReferences 实现 storage.ForeignReferenceSource:跨域引用
// 端口的 shared folder 腿——Active folder 的 SpaceUID 引用即命中(域
// ListFolders 是共享域的唯一读面;墓碑不引用——停止共享即释放)。
type sharingForeignReferences struct {
	db *sqlite.DB
}

func (s sharingForeignReferences) ReferencesOnSpace(ctx context.Context, spaceUID string) ([]storage.ReferenceHit, error) {
	folders, err := sharing.ListFolders(ctx, s.db)
	if err != nil {
		return nil, fmt.Errorf("contentd: shared folder references: %w", err)
	}
	var hits []storage.ReferenceHit
	for _, f := range folders {
		if f.SpaceUID != spaceUID {
			continue
		}
		hits = append(hits, storage.ReferenceHit{
			Kind: storage.RefKindForeign,
			UID:  f.UID,
			Note: "shared folder " + f.Name,
		})
	}
	return hits, nil
}

// backupForeignReferences 实现 storage.ForeignReferenceSource 的 protection
// 域腿(naslo-h6e5):backup_tasks 行没有空间 UID 列,source 只存绝对路径
// ——锚 = 目标空间的绑定挂载根(space_bindings.path),source 等于锚或落
// 锚下(字面前缀)即引用该空间。判定形状与 sharing/delete_guard.go
// backupTaskBlockersForFolder 同源(一个事实一个归属):字面比对,不
// Clean、不解析符号链接;app: 源词不以 / 起头,永不落锚下,天然不命中。
// 有任务行而无锚(绑定行缺席或绑定无路径)= 无法归类,逐任务行命中
// 「检查不完整」词条上屏——不能把未匹配当成无引用(§2;folder 守卫
// 同款 fail-closed 阻塞,这里折成 FOREIGN_REFERENCE 命中交销毁闸拒绝);
// 零任务行 = 可证明无引用。绑定行读失败(非 NotFound)是证据通道失灵,
// typed 上抛。
type backupForeignReferences struct {
	db *sqlite.DB
}

func (b backupForeignReferences) ReferencesOnSpace(ctx context.Context, spaceUID string) ([]storage.ReferenceHit, error) {
	tasks, err := protection.ListTasks(ctx, b.db)
	if err != nil {
		return nil, fmt.Errorf("contentd: backup task references: %w", err)
	}
	if len(tasks) == 0 {
		return nil, nil // 零任务行:可证明无引用
	}
	binding, err := storage.GetBinding(ctx, b.db, spaceUID)
	if err != nil && !errs.Is(err, errs.CodeNotFound) {
		return nil, fmt.Errorf("contentd: backup task references: load binding of %s: %w", spaceUID, err)
	}
	anchor := ""
	if err == nil {
		anchor = strings.TrimSpace(binding.Path)
	}
	var hits []storage.ReferenceHit
	for _, task := range tasks {
		switch {
		case anchor != "" && (task.Source == anchor || strings.HasPrefix(task.Source, anchor+"/")):
			hits = append(hits, storage.ReferenceHit{
				Kind: storage.RefKindForeign,
				UID:  task.UID,
				Note: "backup task " + task.Name + " (source " + task.Source + ")",
			})
		case anchor == "":
			hits = append(hits, storage.ReferenceHit{
				Kind: storage.RefKindForeign,
				UID:  task.UID,
				Note: "backup task " + task.Name + " (source " + task.Source + ") cannot be classified: the space carries no bound path; the reference check refuses fail-closed",
			})
		}
	}
	return hits, nil
}

// syncForeignReferences 实现 storage.ForeignReferenceSource 的 sync 域腿
// (naslo-h6e5):sync_jobs 端点按 storage UID 精确匹配(source_storage/
// destination_storage 两列;端点 scope 只在空间内寻址,空间整毁时任何端点
// 命中都是引用,scope 不参与判定)。任务行不分启用/停用全算——停用不是
// 移除(sharing/delete_guard.go sync_jobs 面同规)。读面 = 域只读查询面
// ListJobs(keyset 续页穷尽,不静默截断——overviewSyncJobs 同姿势);坏
// spec 行在域读面已 typed INTERNAL 整页拒绝,本腿原样上抛(fail closed)。
type syncForeignReferences struct {
	db *sqlite.DB
}

func (s syncForeignReferences) ReferencesOnSpace(ctx context.Context, spaceUID string) ([]storage.ReferenceHit, error) {
	store := domainsync.NewStore(s.db)
	var hits []storage.ReferenceHit
	q := domainsync.JobListQuery{Limit: domainsync.ListMaxLimit}
	for {
		jobs, hasMore, err := store.ListJobs(ctx, q)
		if err != nil {
			return nil, fmt.Errorf("contentd: sync job references: %w", err)
		}
		for _, j := range jobs {
			var sides []string
			if j.Source.StorageUID == spaceUID {
				sides = append(sides, "source")
			}
			if j.Destination.StorageUID == spaceUID {
				sides = append(sides, "destination")
			}
			if len(sides) == 0 {
				continue
			}
			hits = append(hits, storage.ReferenceHit{
				Kind: storage.RefKindForeign,
				UID:  j.UID,
				Note: "sync job " + j.UID + " (" + strings.Join(sides, "+") + " endpoint on this space)",
			})
		}
		if !hasMore || len(jobs) == 0 {
			return hits, nil
		}
		last := jobs[len(jobs)-1]
		q.AfterCreatedAt, q.AfterUID = last.CreatedAt, last.UID
	}
}

// composedForeignReferences 是销毁预检的外域引用组合(naslo-h6e5 收
// naslo-72la 留白;两进程落位 naslo-zq3u):sharing/protection/sync 三腿
// 同型问询,逐腿命中合并;任一腿读失败 typed 上抛——任一域「判不了」时
// 整组判不了,绝不把失败腿当成空腿(fail closed)。
type composedForeignReferences struct {
	sharing sharingForeignReferences
	backup  backupForeignReferences
	sync    syncForeignReferences
}

func (c composedForeignReferences) ReferencesOnSpace(ctx context.Context, spaceUID string) ([]storage.ReferenceHit, error) {
	var hits []storage.ReferenceHit
	for _, leg := range []storage.ForeignReferenceSource{c.sharing, c.backup, c.sync} {
		legHits, err := leg.ReferencesOnSpace(ctx, spaceUID)
		if err != nil {
			return nil, err
		}
		hits = append(hits, legHits...)
	}
	return hits, nil
}

// 编译期钉:组合件满足域端口,端口改形编译即红。
var _ storage.ForeignReferenceSource = composedForeignReferences{}

// newForeignReferences 是外域引用组合的单一构造点:销毁预检器与 zfs 销毁
// 器共用同一组合;装配与测试不各写一份。
func newForeignReferences(db *sqlite.DB) composedForeignReferences {
	return composedForeignReferences{
		sharing: sharingForeignReferences{db: db},
		backup:  backupForeignReferences{db: db},
		sync:    syncForeignReferences{db: db},
	}
}
