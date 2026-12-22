package contentcore

// storageforeignrefs_test.go — 销毁预检外域引用组合的行为竖切与装配快照
// (naslo-zq3u;cmd/nasd storage_destroy_foreignrefs_wiring_test.go 的两进程
// 落位):newForeignReferences 构造的组合对 sharing/protection/sync 三面
// 引用逐腿命中——各域引用存在时组合必须报命中(销毁预检据此
// DEVICE_REFERENCED 拒绝),而不是只报 sharing 一腿放行其余;命中按空间
// 归属不串;任一腿读面失灵 typed 上抛,组合不带部分答案。装配快照钉住
// 预检器与 zfs 销毁器持有完整三腿组合——将来新引用域落地批改装配
// (增腿/换腿/漏接)时快照 diff 变红,逼装配改动显式核对(漏扩 = 销毁
// 面对该域失明)。

import (
	"context"
	"net/http/httptest"
	"path/filepath"
	"reflect"
	"strings"
	"testing"

	"naslo/internal/domain/protection"
	"naslo/internal/domain/sharing"
	"naslo/internal/domain/storage"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/sqlite"
)

// seedForeignReferenceSpace 种一个带绑定路径的空间与三个外域引用
// (sharing folder、protection backup task、sync job 端点),返回目标
// 空间与另一对照空间(其上各有一份自己的引用,跨空间不串的对照组)。
// 两个空间的锚取自同一 t.TempDir() 根(每次调用返回不同目录,锚与任务
// source 必须共用一次调用的结果才能形成真实的锚定关系)。
func seedForeignReferenceSpace(t *testing.T, db *sqlite.DB) (target, other storage.Space, anchor string) {
	t.Helper()
	ctx := context.Background()
	base := t.TempDir()
	anchor = filepath.Join(base, "vault")
	otherAnchor := filepath.Join(base, "other")
	target, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{Name: "destroy-target"})
	if err != nil {
		t.Fatalf("create target space: %v", err)
	}
	if _, err := storage.AdoptSpace(ctx, db, target.UID, target.EntityVersion, storage.BindingSpec{
		Provider: "fslocal", FsUUID: "uuid-h6e5-target", Path: anchor,
	}); err != nil {
		t.Fatalf("adopt target space: %v", err)
	}
	if _, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "films", SpaceUID: target.UID, Path: "films"}); err != nil {
		t.Fatalf("create folder on target: %v", err)
	}
	if _, err := protection.CreateTask(ctx, db, protection.TaskSpec{
		Name: "films-backup", Source: filepath.Join(anchor, "films"), Target: filepath.Join(base, "repo"),
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	}); err != nil {
		t.Fatalf("seed backup task on target: %v", err)
	}
	other, err = storage.CreateSpace(ctx, db, storage.SpaceSpec{Name: "other-space"})
	if err != nil {
		t.Fatalf("create other space: %v", err)
	}
	if _, err := storage.AdoptSpace(ctx, db, other.UID, other.EntityVersion, storage.BindingSpec{
		Provider: "fslocal", FsUUID: "uuid-h6e5-other", Path: otherAnchor,
	}); err != nil {
		t.Fatalf("adopt other space: %v", err)
	}
	if _, err := sharing.CreateFolder(ctx, db, sharing.FolderSpec{
		Name: "elsewhere", SpaceUID: other.UID, Path: "elsewhere"}); err != nil {
		t.Fatalf("create folder on other: %v", err)
	}
	if _, err := protection.CreateTask(ctx, db, protection.TaskSpec{
		Name: "other-backup", Source: filepath.Join(otherAnchor, "docs"), Target: filepath.Join(base, "repo2"),
		ScheduleJSON: []byte(`{}`), RetentionJSON: []byte(`{}`),
	}); err != nil {
		t.Fatalf("seed backup task on other: %v", err)
	}
	if _, err := domainsync.NewStore(db).CreateJob(ctx, "", domainsync.Spec{
		Source:         domainsync.EndpointRef{StorageUID: target.UID},
		Destination:    domainsync.EndpointRef{StorageUID: other.UID},
		Direction:      domainsync.DirectionONE_WAY,
		ConflictPolicy: domainsync.ConflictFAIL,
		DeletePolicy:   domainsync.DeleteKEEP_REMOTE,
		FilterRevision: 1,
	}); err != nil {
		t.Fatalf("seed sync job across both spaces: %v", err)
	}
	return target, other, anchor
}

// TestComposedForeignReferencesAsksEveryForeignFace 钉三腿组合的验收面
// (装配同款构造点):逐腿命中、归属不串、读面失灵 fail closed。
func TestComposedForeignReferencesAsksEveryForeignFace(t *testing.T) {
	ctx := context.Background()
	db, err := sqlite.Open(sqlite.Config{Path: filepath.Join(t.TempDir(), "control.db"), Bootstrap: true})
	if err != nil {
		t.Fatalf("open control db: %v", err)
	}
	t.Cleanup(func() { _ = db.Close() })
	target, other, _ := seedForeignReferenceSpace(t, db)

	var leg storage.ForeignReferenceSource = newForeignReferences(db)

	t.Run("every domain holding a reference on the target is asked", func(t *testing.T) {
		hits, err := leg.ReferencesOnSpace(ctx, target.UID)
		if err != nil {
			t.Fatalf("ReferencesOnSpace: %v", err)
		}
		// 目标空间三面引用各一:sharing folder + backup task(源锚定
		// 目标)+ sync job(source 端点指向目标)。
		if len(hits) != 3 {
			t.Fatalf("ReferencesOnSpace(%s) = %d hit(s), want 3 (sharing folder, backup task, sync job endpoint): %+v", target.UID, len(hits), hits)
		}
		backupOnTarget, syncOnTarget := false, false
		for _, h := range hits {
			if h.Kind != storage.RefKindForeign {
				t.Fatalf("hit %+v kind = %s, want %s", h, h.Kind, storage.RefKindForeign)
			}
			if h.Note == "" {
				t.Fatalf("hit %+v carries no evidence note; the blocker must name its evidence (逐引用列证据)", h)
			}
			if strings.Contains(h.Note, "backup task films-backup") {
				backupOnTarget = true
			}
			if strings.Contains(h.Note, "source endpoint") {
				syncOnTarget = true
			}
		}
		if !backupOnTarget {
			t.Fatalf("no backup-task hit among %v; the protection leg must fire for a task anchored under the target's bound path (naslo-h6e5)", hits)
		}
		if !syncOnTarget {
			t.Fatalf("no sync-job hit among %v; the sync leg must fire for an endpoint on the target space (naslo-h6e5)", hits)
		}
	})

	t.Run("attribution does not bleed across spaces", func(t *testing.T) {
		hits, err := leg.ReferencesOnSpace(ctx, other.UID)
		if err != nil {
			t.Fatalf("ReferencesOnSpace: %v", err)
		}
		// 对照空间:自己的 folder + 自己的 backup task + 上面那条 sync
		// job 的 destination 端点 = 3 命中;目标的引用不串进来。
		if len(hits) != 3 {
			t.Fatalf("ReferencesOnSpace(%s) = %d hit(s), want 3 (the other space's own folder/task/destination endpoint): %+v", other.UID, len(hits), hits)
		}
		for _, h := range hits {
			if strings.Contains(h.Note, "films-backup") {
				t.Fatalf("hit %+v belongs to the target space but was reported for %s; attribution must not bleed", h, other.UID)
			}
		}
	})

	t.Run("a broken read face fails closed with no partial answer", func(t *testing.T) {
		broken := newForeignReferences(db)
		_ = db.Close()
		hits, err := broken.ReferencesOnSpace(ctx, target.UID)
		if err == nil {
			t.Fatal("ReferencesOnSpace on a closed db returned nil error: any leg's failed probe must fail the whole composition closed (naslo-h6e5)")
		}
		if len(hits) != 0 {
			t.Fatalf("ReferencesOnSpace returned hits %v alongside an error; a fail-closed refusal carries no partial answer", hits)
		}
	})
}

// TestDestroyChainsComposeTheForeignReferenceLegs 钉装配快照:预检器与 zfs
// 销毁器持有的外域引用端口都是完整三腿组合(不是部分腿的变体,更不是
// nil)——组合形状变了(新引用域落地/漏接)即红,逼装配改动显式核对。
func TestDestroyChainsComposeTheForeignReferenceLegs(t *testing.T) {
	stub := newStubHostManager(t)
	host := httptest.NewServer(stub.handler())
	defer host.Close()
	wiring, err := ManagerProxyFromFlags(host.URL, serviceToken)
	if err != nil {
		t.Fatalf("manager wiring: %v", err)
	}
	asm, err := buildForTest(t, AssemblyConfig{DataDir: t.TempDir(), Version: "test-core", Manager: wiring})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	chains, err := newStorageOrchestrators(asm.db, wiring, t.TempDir())
	if err != nil {
		t.Fatalf("newStorageOrchestrators: %v", err)
	}
	composedType := reflect.TypeOf(composedForeignReferences{})
	pre := reflect.ValueOf(chains.prechecker).Elem().FieldByName("foreign")
	if !pre.IsValid() || pre.IsNil() || pre.Elem().Type() != composedType {
		t.Fatalf("DestroyPrechecker.foreign = %v, want the full composedForeignReferences; the destroy precheck no longer asks every foreign face", pre)
	}
	zpre := reflect.ValueOf(chains.zfsDestroyer).Elem().FieldByName("foreign")
	if !zpre.IsValid() || zpre.IsNil() || zpre.Elem().Type() != composedType {
		t.Fatalf("ZFSSpaceDestroyer.foreign = %v, want the full composedForeignReferences; the zfs destroy chain no longer asks every foreign face", zpre)
	}
	// 块设备销毁器经注入的同一预检器实例消费组合(不各写一份)。
	dpre := reflect.ValueOf(chains.destroyer).Elem().FieldByName("pre")
	if !dpre.IsValid() || dpre.IsNil() {
		t.Fatal("SpaceDestroyer.pre is nil: the destroy chain runs without the precheck gate")
	}
	if dpre.UnsafePointer() != reflect.ValueOf(chains.prechecker).UnsafePointer() {
		t.Fatal("SpaceDestroyer holds a separate DestroyPrechecker instance; the precheck gate must be one composition")
	}
}
