package managercore

// instanceidentity_test.go — 首次落盘前的实例身份跨重启稳定性(naslo-myw74)。
//
// 缺陷:onDiskXxxInstanceUID 在受管文件不在场时直接 MintUID();首次落盘
// 之前的每次重启都铸新 UID。backend_identity = hash(路径 ⊕ UID),UID 变
// 则指纹变,(provider, backend_identity) 查重永不命中 → 每次重启都新增
// 一行 provider_instances(协议页出现 SFTPGo/SFTPGo 2/SFTPGo 3 幽灵后端)。
//
// 本文件钉死修复后的不变量:
//  1. 同一部署、同一配置路径、同一数据目录,连续装配(模拟重启)恒为同一
//     UID、同一 backend_identity、同一行——即使受管文件尚未落盘。
//  2. 受管文件在场且携带不同 managed UID = 新身份(§3.2 语义不破):待落
//     盘身份标记绝不压过在场 managed 标记。
//  3. 身份标记读写不可完成时装配 typed 拒绝(fail-closed),绝不静默铸新;
//     拒绝发生在登记写之前(provider_instances 零新增行)。
//
// 覆盖 SMB 与 SFTPGo 两个 Provider(其余同款装配函数共用
// instanceUIDBeforeLanding 助手,调用点清单见工票报告)。

import (
	"context"
	"errors"
	"io/fs"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/ftpsftp"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/smb"
	"naslo/internal/providers/webdav"
	"naslo/internal/sqlite"
)

// instanceRowsForTest 读回某 Provider 的全部登记行(确定性序由 List 保证)。
func instanceRowsForTest(t *testing.T, ctx context.Context, db *sqlite.DB, provider string) []instance.Record {
	t.Helper()
	recs, err := instance.List(ctx, db)
	if err != nil {
		t.Fatalf("instance.List: %v", err)
	}
	var out []instance.Record
	for _, rec := range recs {
		if rec.Provider == provider {
			out = append(out, rec)
		}
	}
	return out
}

// smbManagedConfigForTest 构造一份带 managed header(且 body 可解析)的
// smb.conf 字节:身份读回只看 header,parseConfig 正视它为一枚[global]。
func smbManagedConfigForTest(uid string) string {
	return "# Managed by naslo (smb provider). Do not edit: NAS-owned fragment. instance " + uid + "\n" +
		"[global]\nworkgroup = NASLO\n"
}

// TestManagerSMBInstanceIdentityStableAcrossRestartsBeforeLanding(naslo-myw74
// 修前红):受管 smb.conf 尚未落盘(首落盘前的合法空态)时连续两次装配 =
// 同一部署的两次重启,必须是同一 UID / 同一 backend_identity / 同一登记行。
// 修前每次 MintUID,第二行必现。
func TestManagerSMBInstanceIdentityStableAcrossRestartsBeforeLanding(t *testing.T) {
	ctx := context.Background()
	db := openManagerTestDBForTest(t)
	dataDir := t.TempDir()
	caller, root := newScriptedSMBCallerForTest(t)
	cfg := &SMBConfig{Address: "127.0.0.1", Port: 1445, Root: root}

	first, err := assembleSMBFace(ctx, db, dataDir, cfg, caller, stubPathAuthority())
	if err != nil {
		t.Fatalf("first assembly: %v", err)
	}
	// 前置事实:首落盘前受管配置不在场(装配零宿主落笔)。
	if _, serr := os.Stat(first.spec.ConfigPath); !errors.Is(serr, fs.ErrNotExist) {
		t.Fatalf("precondition: the managed config must not exist before the first apply, stat = %v", serr)
	}

	second, err := assembleSMBFace(ctx, db, dataDir, cfg, caller, stubPathAuthority())
	if err != nil {
		t.Fatalf("second assembly (restart before the first landing): %v", err)
	}
	if second.uid != first.uid {
		t.Fatalf("restart before the first landing minted a new identity %s, want the persisted pre-landing uid %s", second.uid, first.uid)
	}

	rows := instanceRowsForTest(t, ctx, db, smb.ProviderKind)
	if len(rows) != 1 {
		t.Fatalf("provider_instances carries %d smb row(s) after two assemblies, want exactly one (each restart invented a new backend identity)", len(rows))
	}
	if rows[0].UID != first.uid {
		t.Fatalf("registration uid = %q, want %q", rows[0].UID, first.uid)
	}
	wantFP, err := smb.InstanceFingerprint(first.spec.ConfigPath, first.uid)
	if err != nil {
		t.Fatalf("smb.InstanceFingerprint: %v", err)
	}
	if rows[0].BackendIdentity != wantFP {
		t.Fatalf("backend identity = %q, want the same path⊕uid fingerprint %q", rows[0].BackendIdentity, wantFP)
	}
	if rows[0].IdentityState != instance.StateConfirmed || rows[0].CreationMarker != first.spec.ConfigPath {
		t.Fatalf("registration = %+v, want the Confirmed/NASCreated row pinned to the managed config", rows[0])
	}
	// 待落盘身份标记必须落在数据目录下、0600、内容即该 UID。
	markerPath := instanceIdentityMarkerPath(dataDir, smb.ProviderKind, first.spec.ConfigPath)
	fi, serr := os.Stat(markerPath)
	if serr != nil || !fi.Mode().IsRegular() {
		t.Fatalf("pre-landing identity marker %s missing: %v", markerPath, serr)
	}
	if mode := fi.Mode().Perm(); mode != 0o600 {
		t.Fatalf("pre-landing identity marker mode = %o, want 0600", mode)
	}
	raw, rerr := os.ReadFile(markerPath)
	if rerr != nil {
		t.Fatalf("read the pre-landing identity marker %s: %v", markerPath, rerr)
	}
	var ident struct {
		Provider       string `json:"provider"`
		IdentityAnchor string `json:"identityAnchor"`
		UID            string `json:"uid"`
	}
	if derr := jsonx.DecodeStrict(raw, &ident); derr != nil {
		t.Fatalf("pre-landing identity marker %s does not parse: %v (raw %q)", markerPath, derr, raw)
	}
	if ident.Provider != smb.ProviderKind || ident.IdentityAnchor != first.spec.ConfigPath || ident.UID != first.uid {
		t.Fatalf("pre-landing identity marker = %+v, want provider %q anchor %q uid %q", ident, smb.ProviderKind, first.spec.ConfigPath, first.uid)
	}
}

// TestManagerFTPSFTPInstanceIdentityStableAcrossRestartsBeforeLanding
// (naslo-myw74 修前红):SFTPGo 受控配置尚未落盘时的重启投影——同一
// dataDir 两次装配恒为同一 UID/指纹/一行。修前每次 MintUID,第二行必现。
func TestManagerFTPSFTPInstanceIdentityStableAcrossRestartsBeforeLanding(t *testing.T) {
	ctx := context.Background()
	db := openManagerTestDBForTest(t)
	_, coreClient := newFakeCoreChannelForTest(t)
	dataDir := t.TempDir()

	first, err := assembleFTPSFTPFace(ctx, db, coreClient, dataDir, nil)
	if err != nil {
		t.Fatalf("first assembly: %v", err)
	}
	if _, serr := os.Stat(first.spec.ConfigPath); !errors.Is(serr, fs.ErrNotExist) {
		t.Fatalf("precondition: the managed config must not exist before the first apply, stat = %v", serr)
	}
	second, err := assembleFTPSFTPFace(ctx, db, coreClient, dataDir, nil)
	if err != nil {
		t.Fatalf("second assembly (restart before the first landing): %v", err)
	}
	if second.uid != first.uid {
		t.Fatalf("restart before the first landing minted a new identity %s, want the persisted pre-landing uid %s", second.uid, first.uid)
	}
	rows := instanceRowsForTest(t, ctx, db, ftpsftp.ProviderKind)
	if len(rows) != 1 {
		t.Fatalf("provider_instances carries %d sftpgo row(s) after two assemblies, want exactly one", len(rows))
	}
	wantFP, err := ftpsftp.InstanceFingerprint(first.spec.ConfigPath, first.uid)
	if err != nil {
		t.Fatalf("ftpsftp.InstanceFingerprint: %v", err)
	}
	if rows[0].UID != first.uid || rows[0].BackendIdentity != wantFP {
		t.Fatalf("registration = %+v, want uid %q with the stable path⊕uid fingerprint %q", rows[0], first.uid, wantFP)
	}
}

// TestManagerInstanceIdentityFollowsReplacedManagedMarker(naslo-myw74 回归):
// 受管文件在场且携带不同 managed UID = 另一份受管内容 = 新身份(§3.2:同
// 路径重建携带不同 UID 强制重新登记)。待落盘身份标记不得压过它——这是
// 修复后最容易写反的一条分支。
func TestManagerInstanceIdentityFollowsReplacedManagedMarker(t *testing.T) {
	ctx := context.Background()
	db := openManagerTestDBForTest(t)
	dataDir := t.TempDir()
	caller, root := newScriptedSMBCallerForTest(t)
	cfg := &SMBConfig{Address: "127.0.0.1", Port: 1445, Root: root}

	first, err := assembleSMBFace(ctx, db, dataDir, cfg, caller, stubPathAuthority())
	if err != nil {
		t.Fatalf("first assembly: %v", err)
	}
	// 外部替换/另一代 NAS 产物:同路径受管文件携带不同的合法 UID。
	replacement := instance.MintUID()
	if replacement == first.uid {
		t.Fatal("precondition: the replacement uid must differ from the first mint")
	}
	if err := os.MkdirAll(filepath.Dir(first.spec.ConfigPath), 0o750); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(first.spec.ConfigPath, []byte(smbManagedConfigForTest(replacement)), 0o640); err != nil {
		t.Fatal(err)
	}

	second, err := assembleSMBFace(ctx, db, dataDir, cfg, caller, stubPathAuthority())
	if err != nil {
		t.Fatalf("assembly over the replaced managed config: %v", err)
	}
	if second.uid != replacement {
		t.Fatalf("assembly adopted uid %s over the on-disk managed marker %s; the in-file marker is the identity fact when the file is present", second.uid, replacement)
	}
	rows := instanceRowsForTest(t, ctx, db, smb.ProviderKind)
	if len(rows) != 2 {
		t.Fatalf("provider_instances carries %d smb row(s) after a replaced managed marker, want 2 (the old registration stays for explicit retirement)", len(rows))
	}
	// 受管文件再被移走(未落盘态)→ 标记里已刷新成 replacement,重启不再
	// 铸第三份身份;随后文件带原 UID 回来 → 复认回原行(file 是权威)。
	if err := os.Remove(first.spec.ConfigPath); err != nil {
		t.Fatal(err)
	}
	third, err := assembleSMBFace(ctx, db, dataDir, cfg, caller, stubPathAuthority())
	if err != nil {
		t.Fatalf("assembly after the managed config was removed: %v", err)
	}
	if third.uid != replacement {
		t.Fatalf("assembly after removing the managed config minted %s, want the persisted marker uid %s", third.uid, replacement)
	}
	if err := os.WriteFile(first.spec.ConfigPath, []byte(smbManagedConfigForTest(first.uid)), 0o640); err != nil {
		t.Fatal(err)
	}
	fourth, err := assembleSMBFace(ctx, db, dataDir, cfg, caller, stubPathAuthority())
	if err != nil {
		t.Fatalf("assembly over the original managed config: %v", err)
	}
	if fourth.uid != first.uid {
		t.Fatalf("assembly minted %s over the original on-disk marker %s", fourth.uid, first.uid)
	}
	if n := len(instanceRowsForTest(t, ctx, db, smb.ProviderKind)); n != 2 {
		t.Fatalf("provider_instances carries %d smb row(s) after the identity round-trip, want 2 (no ghost rows)", n)
	}
}

// TestManagerInstanceIdentityAnchorRoundTrip(naslo-myw74):部署锚点改走再
// 改回时,必须复认原身份且不新增行。标记文件按「Provider + 锚点摘要」
// 命名(一锚点一份底账),单文件方案会在改锚点时覆盖先前锚点的记录,改回
// 后只能铸第三份身份 → 多一行幽灵登记。这条测试是那个设计选择的钉子。
//
// 用 WebDAV 作载体:它的身份锚点就是纯部署事实(监听端点标签 address:port),
// 改锚点不需要触碰任何受管文件,是「锚点变化」最干净的模型。
func TestManagerInstanceIdentityAnchorRoundTrip(t *testing.T) {
	ctx := context.Background()
	env := assembleWebDAVForTest(t)
	db := env.db

	first := env.face.uid
	firstFP, err := webdav.InstanceFingerprint("127.0.0.1", env.port, first)
	if err != nil {
		t.Fatalf("InstanceFingerprint: %v", err)
	}
	if n := len(instanceRowsForTest(t, ctx, db, webdav.ProviderKind)); n != 1 {
		t.Fatalf("provider_instances carries %d webdav row(s) after the first assembly, want 1", n)
	}

	// 锚点 A → B:另一份监听面,必须换身份(新行)。
	otherPort := webdavFreePort(t)
	second, err := assembleWebDAVFace(ctx, db, env.face.core, env.dataDir,
		&WebDAVConfig{Address: "127.0.0.1", Port: otherPort})
	if err != nil {
		t.Fatalf("assembly at the second endpoint: %v", err)
	}
	defer second.Shutdown()
	if second.uid == first {
		t.Fatal("an anchor change must mint a new instance identity")
	}
	if n := len(instanceRowsForTest(t, ctx, db, webdav.ProviderKind)); n != 2 {
		t.Fatalf("provider_instances carries %d webdav row(s) after the anchor change, want 2", n)
	}

	// 锚点 B → A:改回原锚点,必须复认原 UID 与原指纹,不铸第三份。
	third, err := assembleWebDAVFace(ctx, db, env.face.core, env.dataDir,
		&WebDAVConfig{Address: "127.0.0.1", Port: env.port})
	if err != nil {
		t.Fatalf("assembly back at the original endpoint: %v", err)
	}
	defer third.Shutdown()
	if third.uid != first {
		t.Fatalf("returning to the original anchor minted %s, want the marker's original identity %s (the per-anchor marker was overwritten or ignored)", third.uid, first)
	}
	rows := instanceRowsForTest(t, ctx, db, webdav.ProviderKind)
	if len(rows) != 2 {
		t.Fatalf("provider_instances carries %d webdav row(s) after the anchor round-trip, want 2 (no ghost row)", len(rows))
	}
	for _, rec := range rows {
		if rec.UID != first {
			continue
		}
		if rec.BackendIdentity != firstFP {
			t.Fatalf("the restored registration's backend identity = %q, want the original %q", rec.BackendIdentity, firstFP)
		}
		if rec.IdentityState != instance.StateConfirmed {
			t.Fatalf("the restored registration is %s, want Confirmed", rec.IdentityState)
		}
	}
}

// TestManagerInstanceIdentityMarkerFailClosed(naslo-myw74 修前红):待落盘
// 身份标记读不出可理解内容或写不下去时,装配必须 typed 拒绝且零新增行
// ——静默铸新正是本缺陷的脏行来源(docs/lessons 纪律 5:证据失效不得
// fail-open)。
func TestManagerInstanceIdentityMarkerFailClosed(t *testing.T) {
	t.Run("marker directory is not a directory", func(t *testing.T) {
		ctx := context.Background()
		db := openManagerTestDBForTest(t)
		_, coreClient := newFakeCoreChannelForTest(t)
		dataDir := t.TempDir()
		if err := os.WriteFile(filepath.Join(dataDir, instanceIdentityDirName), []byte("not a directory"), 0o600); err != nil {
			t.Fatal(err)
		}
		before := countProviderInstancesForTest(t, ctx, db, ftpsftp.ProviderKind)
		_, err := assembleFTPSFTPFace(ctx, db, coreClient, dataDir, nil)
		if err == nil {
			t.Fatal("assembly with an unusable pre-landing identity marker path: err = nil, want the typed refusal")
		}
		if !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("unusable marker path err = %v, want typed INTERNAL", err)
		}
		if after := countProviderInstancesForTest(t, ctx, db, ftpsftp.ProviderKind); after != before {
			t.Fatalf("the refused assembly wrote %d provider_instances row(s), want zero (no half facts)", after-before)
		}
	})

	t.Run("marker directory unwritable", func(t *testing.T) {
		if os.Geteuid() == 0 {
			t.Skip("root bypasses directory permission bits; the unwritable-marker leg needs a non-root host")
		}
		ctx := context.Background()
		db := openManagerTestDBForTest(t)
		_, coreClient := newFakeCoreChannelForTest(t)
		dataDir := t.TempDir()
		dir := filepath.Join(dataDir, instanceIdentityDirName)
		if err := os.MkdirAll(dir, 0o500); err != nil {
			t.Fatal(err)
		}
		t.Cleanup(func() { _ = os.Chmod(dir, 0o700) })
		before := countProviderInstancesForTest(t, ctx, db, ftpsftp.ProviderKind)
		_, err := assembleFTPSFTPFace(ctx, db, coreClient, dataDir, nil)
		if err == nil {
			t.Fatal("assembly whose pre-landing identity marker cannot be written: err = nil, want the typed fail-closed refusal (minting an unpersisted uid is the defect)")
		}
		if !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("unwritable marker err = %v, want typed INTERNAL", err)
		}
		if after := countProviderInstancesForTest(t, ctx, db, ftpsftp.ProviderKind); after != before {
			t.Fatalf("the refused assembly wrote %d provider_instances row(s), want zero", after-before)
		}
	})

	t.Run("corrupt marker", func(t *testing.T) {
		ctx := context.Background()
		db := openManagerTestDBForTest(t)
		_, coreClient := newFakeCoreChannelForTest(t)
		dataDir := t.TempDir()
		configPath := filepath.Join(dataDir, sftpStateDirName, "sftpgo.json")
		marker := instanceIdentityMarkerPath(dataDir, ftpsftp.ProviderKind, configPath)
		if err := os.MkdirAll(filepath.Dir(marker), 0o700); err != nil {
			t.Fatal(err)
		}
		if err := os.WriteFile(marker, []byte("host-edited-not-a-uid\n"), 0o600); err != nil {
			t.Fatal(err)
		}
		before := countProviderInstancesForTest(t, ctx, db, ftpsftp.ProviderKind)
		_, err := assembleFTPSFTPFace(ctx, db, coreClient, dataDir, nil)
		if err == nil {
			t.Fatal("assembly over a corrupt pre-landing identity marker: err = nil, want the typed refusal (the marker must never be silently re-minted)")
		}
		if !errs.Is(err, errs.CodeVersionConflict) {
			t.Fatalf("corrupt marker err = %v, want typed RESOURCE_VERSION_CONFLICT", err)
		}
		if after := countProviderInstancesForTest(t, ctx, db, ftpsftp.ProviderKind); after != before {
			t.Fatalf("the refused assembly wrote %d provider_instances row(s), want zero", after-before)
		}
		raw, rerr := os.ReadFile(marker)
		if rerr != nil || string(raw) != "host-edited-not-a-uid\n" {
			t.Fatalf("the refusal must leave the foreign marker bytes in place, got %q (%v)", raw, rerr)
		}
	})
}
