package sharing

// 协议撤权终止缝与两条撤权动词的钉测(naslo-6en;revocation.go 文件头的
// 三态如实合同)。核心钉:
//   - drained 只能来自腿自己的回执;腿缺席/协议不配/typed 拒绝/词汇外
//     回执一律 unknown 带范围与成因——降级永不谎报(纪律 5);
//   - RevokeBinding 先断后删、stale 先拒(不先打断连接)、行移除保持
//     DeleteBinding 的 CAS 语义;
//   - DrainBindingShares 对给定 binding 集逐条三态执行,单条失败不阻断
//     兄弟(可达集的枚举在装配组合根:naslo-oivm.4 起枚举基础=主体对空
//     间的 Storage 有效授权,cmd/nasd/wiring.go drainPrincipalProtocolShares
//     与 storage_grants_wiring.go 的覆盖差集钉测)。

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/sqlite"
)

// fakeDrainer 是协议腿替身:逐字记录收到的 binding,按预设脚本逐条应答
// (脚本耗尽后拒绝——域不得多打腿);errs 按调用序号注入 typed 拒绝。
type fakeDrainer struct {
	protocol string
	receipts []ShareDrainReceipt
	errs     map[int]error
	calls    []Binding
}

func (f *fakeDrainer) Protocol() string { return f.protocol }

func (f *fakeDrainer) DrainBindingShare(ctx context.Context, b Binding) (ShareDrainReceipt, error) {
	if len(f.calls) >= len(f.receipts) {
		return ShareDrainReceipt{}, fmt.Errorf("fakeDrainer: unexpected %d-th call", len(f.calls)+1)
	}
	f.calls = append(f.calls, b)
	if err := f.errs[len(f.calls)-1]; err != nil {
		return ShareDrainReceipt{}, err
	}
	return f.receipts[len(f.calls)-1], nil
}

// seedRevocationWorld 建一空间一 folder,挂 protocol=proto、公开名 share
// 的 binding(返回行,带 EntityVersion)。
func seedRevocationWorld(t *testing.T, db *sqlite.DB, proto, share string) Binding {
	t.Helper()
	seedSpace(t, db, "spc-rev", "disk-rev", "uuid-rev")
	f, err := CreateFolder(context.Background(), db, FolderSpec{Name: "rev-folder", SpaceUID: "spc-rev", Path: "media"})
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	b, _, err := CreateBinding(context.Background(), db, f.UID, BindingSpec{
		Protocol: proto, ShareName: share, AccessSemantics: SemanticsNative,
	})
	if err != nil {
		t.Fatalf("create binding: %v", err)
	}
	return b
}

func TestRevokeBindingDrainsThenDeletes(t *testing.T) {
	db := mustOpenDB(t)
	b := seedRevocationWorld(t, db, "SMB", "media-share")
	want := "the enumeration shows no remaining connections on the share; scope declared by the leg"
	leg := &fakeDrainer{protocol: "SMB", receipts: []ShareDrainReceipt{
		{State: DrainDrained, Share: "media-share", Detail: want},
	}}

	receipt, err := RevokeBinding(context.Background(), db, leg, b.UID, b.EntityVersion)
	if err != nil {
		t.Fatalf("RevokeBinding: %v", err)
	}
	// 回执逐字:三态 + 范围 + 成因 + 行身份落齐。
	if receipt.State != DrainDrained || receipt.Share != "media-share" || receipt.Detail != want {
		t.Fatalf("receipt = %+v, want drained/media-share/%q", receipt, want)
	}
	if receipt.BindingUID != b.UID || receipt.FolderUID != b.FolderUID {
		t.Fatalf("receipt identity = %s/%s, want %s/%s", receipt.BindingUID, receipt.FolderUID, b.UID, b.FolderUID)
	}
	// 腿收到的是整行 binding(share 名是 close-share 的目标)。
	if len(leg.calls) != 1 || leg.calls[0].ShareName != "media-share" || leg.calls[0].Protocol != "SMB" {
		t.Fatalf("leg calls = %+v", leg.calls)
	}
	// 行已移除(写后必观察读库,不信返回值)。
	if _, err := GetBinding(context.Background(), db, b.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding after revoke = %v, want NOT_FOUND", err)
	}
}

func TestRevokeBindingStillConnectedHonest(t *testing.T) {
	db := mustOpenDB(t)
	b := seedRevocationWorld(t, db, "SMB", "media-share")
	want := "connections remain on the share after the delivery; a client may have reconnected — re-observe"
	leg := &fakeDrainer{protocol: "SMB", receipts: []ShareDrainReceipt{
		{State: DrainStillConnected, Share: "media-share", Detail: want},
	}}

	receipt, err := RevokeBinding(context.Background(), db, leg, b.UID, b.EntityVersion)
	if err != nil {
		t.Fatalf("RevokeBinding: %v", err)
	}
	// 确证未生效如实上抛,绝不化妆成 drained;行移除照常完成(先断后删
	// 的两段事实:回执陈述协议腿,nil error 表达行移除完成)。
	if receipt.State != DrainStillConnected || receipt.Detail != want {
		t.Fatalf("receipt = %+v, want still-connected with verbatim detail", receipt)
	}
	if _, err := GetBinding(context.Background(), db, b.UID); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("binding after revoke = %v, want NOT_FOUND", err)
	}
}

// 腿缺席/协议不配/动词被拒:unknown 带范围与成因,行照常移除——降级
// 不谎报(纪律 5 的三臂钉)。
func TestRevokeBindingUnknownArms(t *testing.T) {
	cases := []struct {
		name   string
		leg    *fakeDrainer
		wantIn string
	}{
		{
			name:   "leg absent",
			leg:    nil,
			wantIn: `no protocol drain leg is wired in this assembly; scope: client connections on share "media-share" (protocol SMB)`,
		},
		{
			name:   "protocol mismatch",
			leg:    &fakeDrainer{protocol: "NFS"},
			wantIn: `the wired drain leg handles protocol NFS, not SMB; scope: client connections on share "media-share"`,
		},
		{
			name: "verb refused zero side effect",
			leg: &fakeDrainer{protocol: "SMB", receipts: []ShareDrainReceipt{{State: DrainDrained}},
				errs: map[int]error{0: errors.New("share name rejected by the provider admission")}},
			wantIn: `the drain verb was refused with no side effect: share name rejected by the provider admission; scope: client connections on share "media-share"`,
		},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			db := mustOpenDB(t)
			b := seedRevocationWorld(t, db, "SMB", "media-share")
			var leg ShareDrainer // 腿缺席臂用接口零值(无类型 nil):nil *fakeDrainer 是另一回事
			if tc.leg != nil {
				leg = tc.leg
			}
			receipt, err := RevokeBinding(context.Background(), db, leg, b.UID, b.EntityVersion)
			if err != nil {
				t.Fatalf("RevokeBinding: %v", err)
			}
			if receipt.State != DrainUnknown {
				t.Fatalf("state = %q, want unknown (never lie)", receipt.State)
			}
			if receipt.Detail != tc.wantIn {
				t.Fatalf("detail = %q, want %q", receipt.Detail, tc.wantIn)
			}
			if receipt.Share != "media-share" {
				t.Fatalf("scope share = %q, want media-share (unknown carries scope)", receipt.Share)
			}
			if _, err := GetBinding(context.Background(), db, b.UID); !errs.Is(err, errs.CodeNotFound) {
				t.Fatalf("binding after revoke = %v, want NOT_FOUND", err)
			}
		})
	}
}

// 腿回执词汇外状态:合同破坏按 unknown 如实降格,原值与腿自述进成因——
// 绝不把陌生词当 drained。
func TestRevokeBindingAlienStateDegrades(t *testing.T) {
	db := mustOpenDB(t)
	b := seedRevocationWorld(t, db, "SMB", "media-share")
	leg := &fakeDrainer{protocol: "SMB", receipts: []ShareDrainReceipt{
		{State: DrainState("banana"), Share: "media-share", Detail: "leg claims victory"},
	}}

	receipt, err := RevokeBinding(context.Background(), db, leg, b.UID, b.EntityVersion)
	if err != nil {
		t.Fatalf("RevokeBinding: %v", err)
	}
	if receipt.State != DrainUnknown {
		t.Fatalf("state = %q, want unknown", receipt.State)
	}
	for _, want := range []string{"banana", "outside the three-state vocabulary", "leg claims victory"} {
		if !strings.Contains(receipt.Detail, want) {
			t.Fatalf("detail %q lacks %q", receipt.Detail, want)
		}
	}
}

func TestRevokeBindingStaleVersionRefusedBeforeDrain(t *testing.T) {
	db := mustOpenDB(t)
	b := seedRevocationWorld(t, db, "SMB", "media-share")
	leg := &fakeDrainer{protocol: "SMB", receipts: []ShareDrainReceipt{{State: DrainDrained}}}

	_, err := RevokeBinding(context.Background(), db, leg, b.UID, b.EntityVersion+1)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if len(leg.calls) != 0 {
		t.Fatalf("leg called %d time(s) on a stale submission; stale revocations must not touch clients", len(leg.calls))
	}
	if _, err := GetBinding(context.Background(), db, b.UID); err != nil {
		t.Fatalf("binding must survive the refused revoke, got %v", err)
	}
}

func TestRevokeBindingMissingRow(t *testing.T) {
	db := mustOpenDB(t)
	leg := &fakeDrainer{protocol: "SMB", receipts: []ShareDrainReceipt{{State: DrainDrained}}}
	if _, err := RevokeBinding(context.Background(), db, leg, "shb-missing", 1); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("err = %v, want NOT_FOUND", err)
	}
	if len(leg.calls) != 0 {
		t.Fatalf("leg called on a missing row: %+v", leg.calls)
	}
}

// 空集:没有可终止的连接,诚实空回执(不是错误),零腿调用。
func TestDrainBindingSharesEmptySet(t *testing.T) {
	leg := &fakeDrainer{protocol: "SMB", receipts: nil}
	receipts, err := DrainBindingShares(context.Background(), leg, nil)
	if err != nil {
		t.Fatalf("DrainBindingShares: %v", err)
	}
	if len(receipts) != 0 {
		t.Fatalf("receipts = %+v, want empty", receipts)
	}
	// nil 腿 + 空集同样空回执(没有可终止的连接时,腿缺席与否不改变结局)。
	receipts, err = DrainBindingShares(context.Background(), nil, nil)
	if err != nil || len(receipts) != 0 {
		t.Fatalf("nil-leg empty set = (%+v, %v), want (empty, nil)", receipts, err)
	}
}

// 单条失败不阻断兄弟:第一条 typed 拒绝折算 unknown 带成因,第二条照常
// drained。
func TestDrainBindingSharesOneFailureKeepsGoing(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-rev", "disk-rev", "uuid-rev")
	f1, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-rev", Path: "media"})
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	f2, err := CreateFolder(ctx, db, FolderSpec{Name: "media2", SpaceUID: "spc-rev", Path: "media2"})
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	b1, _, err := CreateBinding(ctx, db, f1.UID, BindingSpec{Protocol: "SMB", ShareName: "share-1", AccessSemantics: SemanticsNative})
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	b2, _, err := CreateBinding(ctx, db, f2.UID, BindingSpec{Protocol: "SMB", ShareName: "share-2", AccessSemantics: SemanticsNative})
	if err != nil {
		t.Fatalf("binding: %v", err)
	}

	leg := &fakeDrainer{protocol: "SMB",
		receipts: []ShareDrainReceipt{
			{State: DrainUnknown, Share: "share-1", Detail: "unobservable"},
			{State: DrainDrained, Share: "share-2", Detail: "clean"},
		},
		errs: map[int]error{0: errors.New("smbcontrol refused")},
	}
	receipts, err := DrainBindingShares(ctx, leg, []Binding{b1, b2})
	if err != nil {
		t.Fatalf("DrainBindingShares: %v", err)
	}
	if len(receipts) != 2 {
		t.Fatalf("receipts = %+v, want both", receipts)
	}
	if receipts[0].State != DrainUnknown || receipts[0].Detail == "" {
		t.Fatalf("receipt[0] = %+v, want unknown with cause", receipts[0])
	}
	if receipts[1].State != DrainDrained {
		t.Fatalf("receipt[1] = %+v, want drained (sibling kept going)", receipts[1])
	}
}

// nil 腿带非空集是装配 bug:typed INTERNAL,不进腿。
func TestDrainBindingSharesNilLegGuard(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	seedSpace(t, db, "spc-rev", "disk-rev", "uuid-rev")
	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-rev", Path: "media"})
	if err != nil {
		t.Fatalf("create folder: %v", err)
	}
	b, _, err := CreateBinding(ctx, db, f.UID, BindingSpec{Protocol: "SMB", ShareName: "share-1", AccessSemantics: SemanticsNative})
	if err != nil {
		t.Fatalf("binding: %v", err)
	}
	if _, err := DrainBindingShares(ctx, nil, []Binding{b}); !errs.Is(err, errs.CodeInternal) {
		t.Fatalf("nil leg err = %v, want INTERNAL", err)
	}
}
