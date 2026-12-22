package jellyfin

// service_collection_owner_test.go — naslo-au18 钉测:collection(BoxSet)
// 写动词经管理 key,上游不做属主校验(12.1 无创建者面;对照 Immich 有
// album members 的 owner 角色),属主断言必须在 naslo 服务面。双用户
// 单测:用户 A(principal-1)建合集,用户 B(principal-2)delete/add/
// remove → typed PERMISSION_DENIED(permission_denied 词),且拒绝零上游
// 副作用;属主操作正常。真容器双用户腿(vertical/matrix)另行安排,
// 不在本票(待实机)。

import (
	"context"
	"testing"

	"naslo/internal/errs"
)

func TestCollectionWriteVerbsAreOwnerGated(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish alice: %v", err)
	}
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-2", "principal-2", "Bob"); err != nil {
		t.Fatalf("establish bob: %v", err)
	}

	coll, err := fx.svc.MediaCreateCollection(ctx, sessAuth("naslo-sess-1"), "AliceColl", []string{"movie-1"})
	if err != nil {
		t.Fatalf("alice creates collection: %v", err)
	}
	bob := sessAuth("naslo-sess-2", "principal-2")

	// 非属主三写动词一律 typed 拒绝(修前:管理 key 直通上游,B 的删除
	// 真实生效——跨用户破坏面)。
	if err := fx.svc.MediaDeleteCollection(ctx, bob, coll.ID); !isCode(err, errs.CodePermissionDenied) || mediaState(err) != statePermissionDenied {
		t.Fatalf("bob deletes alice's collection = %v, want typed PERMISSION_DENIED + permission_denied (naslo-au18)", err)
	}
	if err := fx.svc.MediaAddCollectionItems(ctx, bob, coll.ID, []string{"movie-2"}); !isCode(err, errs.CodePermissionDenied) || mediaState(err) != statePermissionDenied {
		t.Fatalf("bob adds to alice's collection = %v, want typed PERMISSION_DENIED + permission_denied (naslo-au18)", err)
	}
	if err := fx.svc.MediaRemoveCollectionItems(ctx, bob, coll.ID, []string{"movie-1"}); !isCode(err, errs.CodePermissionDenied) || mediaState(err) != statePermissionDenied {
		t.Fatalf("bob removes from alice's collection = %v, want typed PERMISSION_DENIED + permission_denied (naslo-au18)", err)
	}

	// 拒绝零上游副作用:合集与初始成员完整在场。
	page, err := fx.svc.MediaItems(ctx, sessAuth("naslo-sess-1"), ItemsQuery{ParentID: coll.ID})
	if err != nil || page.TotalRecordCount != 1 {
		t.Fatalf("collection after bob's refused writes = %+v err=%v, want 1 member intact", page, err)
	}

	// 属主操作正常:add → remove → delete 全生命周期。
	if err := fx.svc.MediaAddCollectionItems(ctx, sessAuth("naslo-sess-1"), coll.ID, []string{"movie-2"}); err != nil {
		t.Fatalf("owner add: %v", err)
	}
	if err := fx.svc.MediaRemoveCollectionItems(ctx, sessAuth("naslo-sess-1"), coll.ID, []string{"movie-2"}); err != nil {
		t.Fatalf("owner remove: %v", err)
	}
	if err := fx.svc.MediaDeleteCollection(ctx, sessAuth("naslo-sess-1"), coll.ID); err != nil {
		t.Fatalf("owner delete: %v", err)
	}
	if _, err := fx.svc.MediaItem(ctx, sessAuth("naslo-sess-1"), coll.ID); !isCode(err, errs.CodeNotFound) {
		t.Fatalf("collection after owner delete = %v, want typed NOT_FOUND", err)
	}
}

// 未登记合集(naslo 之外创建的 BoxSet)的写动词同样 fail-closed 拒绝:
// 属主门的事实源是 naslo 侧登记,不是上游可见性。
func TestCollectionWriteVerbsRefuseUnregisteredCollections(t *testing.T) {
	fx := newServiceFixture(t)
	ctx := context.Background()
	if _, err := fx.svc.InitializeInstance(ctx, fx.appUID, ""); err != nil {
		t.Fatalf("initialize: %v", err)
	}
	fx.up.qcEnabled = true
	if err := fx.svc.EstablishSession(ctx, "naslo-sess-1", "principal-1", "Alice"); err != nil {
		t.Fatalf("establish alice: %v", err)
	}
	// 上游原生 BoxSet(不经 naslo 创建,无属主登记)。
	fx.up.collections["coll-foreign"] = []string{"movie-1"}
	fx.up.collectionNames["coll-foreign"] = "AdminMade"

	if err := fx.svc.MediaDeleteCollection(ctx, sessAuth("naslo-sess-1"), "coll-foreign"); !isCode(err, errs.CodePermissionDenied) {
		t.Fatalf("delete of an unregistered collection = %v, want typed PERMISSION_DENIED (naslo-au18)", err)
	}
	if err := fx.svc.MediaAddCollectionItems(ctx, sessAuth("naslo-sess-1"), "coll-foreign", []string{"movie-2"}); !isCode(err, errs.CodePermissionDenied) {
		t.Fatalf("add to an unregistered collection = %v, want typed PERMISSION_DENIED (naslo-au18)", err)
	}
	if err := fx.svc.MediaRemoveCollectionItems(ctx, sessAuth("naslo-sess-1"), "coll-foreign", []string{"movie-1"}); !isCode(err, errs.CodePermissionDenied) {
		t.Fatalf("remove from an unregistered collection = %v, want typed PERMISSION_DENIED (naslo-au18)", err)
	}
	// 拒绝零上游副作用:原生合集与成员仍完整。
	if members := fx.up.collections["coll-foreign"]; len(members) != 1 || members[0] != "movie-1" {
		t.Fatalf("foreign collection mutated despite refusal: %v", members)
	}
}
