package contentcore

// sync_branch_pin_test.go — 装配缝的分支钉(naslo-bfvli A 半「装配缝」条):
// syncTransportLeg 的 transportFor 以 space_bindings 为分支事实——
//
//   - 本机已登记空间 uid → providers/syncfslocal(宿主文件树,无 SFTP 拨号);
//   - 未登记 uid → 原 syncsftp leg(空注册表 transport 的 typed
//     SCHEMA_INVALID 原样保留,不被本地适配器截成「空树」)。
//
// 这是「不要新建第二 transport 替换 leg」的落地证据:分支发生在 leg 内部,
// leg 仍是唯一的 SyncTransport/SyncDeleter/CapabilityProber 装配体。

import (
	"context"
	"os"
	"path/filepath"
	"testing"

	"naslo/internal/domain/identity"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
)

// branchLeg 构造一个不含远端注册表的 leg(sealer 只在命中远端行时被使用,
// 本测试的远端腿走「无注册」的空注册表路径)。
func branchLeg(t *testing.T, asm *Assembly, dir string) syncTransportLeg {
	t.Helper()
	return syncTransportLeg{
		db:      asm.db,
		reg:     newSyncEndpointRegistry(nil),
		sealer:  syncSealer{db: asm.db},
		scratch: filepath.Join(dir, "scratch"),
	}
}

// TestSyncTransportLegBranchesOnStorageBinding:本机 uid 走 local 分支,
// 未登记 uid 仍走 SFTP 分支,两者都不静默互窜。
func TestSyncTransportLegBranchesOnStorageBinding(t *testing.T) {
	dir := t.TempDir()
	asm, err := buildForTest(t, AssemblyConfig{
		DataDir:      dir,
		Version:      "test-core",
		LANDiscovery: LANDiscoveryWiring{Disabled: true},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	h := asm.Handler
	admin := coreWizard(t, asm)

	localDir := filepath.Join(dir, "branch-local")
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(filepath.Join(localDir, "a.txt"), []byte("alpha"), 0o600); err != nil {
		t.Fatal(err)
	}
	localUID := registerRoot(t, h, admin, "branch-local", localDir)

	leg := branchLeg(t, asm, dir)
	ctx := context.Background()

	// 本机绑定 uid:local 分支可观察(Scan 命中宿主文件树,无拨号、无凭据)。
	localTS, err := leg.transportFor(ctx, localUID)
	if err != nil {
		t.Fatalf("transportFor(local uid): %v", err)
	}
	scan, err := localTS.Scan(ctx, domainsync.EndpointSelector{StorageUID: localUID})
	if err != nil {
		t.Fatalf("local branch scan: %v", err)
	}
	if !scan.Complete || len(scan.Entries) != 1 || scan.Entries[0].Rel != "a.txt" {
		t.Fatalf("local branch scan = %+v, want the host tree's a.txt", scan)
	}

	// 未登记 uid:远端分支(空注册表 transport)保持既有 typed 拒绝,
	// 不被本地分支截走。
	if _, err := leg.Scan(ctx, domainsync.EndpointSelector{StorageUID: "sep-not-registered"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("leg scan of unknown uid err = %v, want typed SCHEMA_INVALID (SFTP leg, no registration)", err)
	}
	remoteTS, err := leg.transportFor(ctx, "sep-not-registered")
	if err != nil {
		t.Fatalf("transportFor(unknown uid): %v", err)
	}
	if _, err := remoteTS.Identity(ctx, domainsync.EndpointSelector{StorageUID: "sep-not-registered"}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("unknown uid identity err = %v, want typed SCHEMA_INVALID", err)
	}
}

// TestSyncTransportLegKeepsSFTPBranchForRegisteredEndpoints:已登记的
// sync_endpoints uid 仍走 SFTP leg——分支事实只认 space_bindings,远端
// 登记行不会被本地适配器吃掉;拨号失败是依赖故障(typed 非 SCHEMA_INVALID
// 的非本地错误),证明路由确实落在 SFTP 面。
func TestSyncTransportLegKeepsSFTPBranchForRegisteredEndpoints(t *testing.T) {
	dir := t.TempDir()
	asm, err := buildForTest(t, AssemblyConfig{
		DataDir:      dir,
		Version:      "test-core",
		LANDiscovery: LANDiscoveryWiring{Disabled: true},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })

	// 与 Build 同一把控制库主钥(重开既有文件,不铸新钥)。
	mk, err := identity.LoadOrCreateMasterKey(filepath.Join(dir, identity.MasterKeyFileName))
	if err != nil {
		t.Fatalf("master key: %v", err)
	}
	store := domainsync.NewEndpointStore(asm.db)
	rec, err := store.CreateEndpoint(context.Background(), syncSealer{db: asm.db, mk: mk}, domainsync.EndpointSpec{
		Name: "remote-branch", Host: "127.0.0.1", Port: 1, Username: "sync",
		AuthMethod: domainsync.EndpointAuthPassword, Password: "unused",
		// 任意合法的 32 字节 SHA256 指纹(登记词形门只验可解码性;本测试
		// 不拨号成功,宿钥比对不会发生)。
		HostKeyFingerprint: "SHA256:AAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAAA",
	})
	if err != nil {
		t.Fatalf("register endpoint: %v", err)
	}
	leg := syncTransportLeg{
		db:      asm.db,
		reg:     newSyncEndpointRegistry([]domainsync.EndpointRecord{rec}),
		sealer:  syncSealer{db: asm.db, mk: mk},
		scratch: filepath.Join(dir, "scratch"),
	}
	_, err = leg.Identity(context.Background(), domainsync.EndpointSelector{StorageUID: rec.UID})
	if err == nil {
		t.Fatal("identity against a closed port must fail")
	}
	if errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("registered endpoint fell through to the no-registration path: %v", err)
	}
}

// TestSyncTransportLegLocalBranchCarriesDeleterAndProber:leg 的两个可选
// 端口不被分支拆散——local 分支结果结构性满足 SyncDeleter 与
// CapabilityProber(引擎的类型断言直接命中,授权/预检纪律照常生效)。
func TestSyncTransportLegLocalBranchCarriesDeleterAndProber(t *testing.T) {
	dir := t.TempDir()
	asm, err := buildForTest(t, AssemblyConfig{
		DataDir:      dir,
		Version:      "test-core",
		LANDiscovery: LANDiscoveryWiring{Disabled: true},
	})
	if err != nil {
		t.Fatalf("Build: %v", err)
	}
	t.Cleanup(func() { _ = asm.Close() })
	h := asm.Handler
	admin := coreWizard(t, asm)

	localDir := filepath.Join(dir, "port-local")
	if err := os.MkdirAll(localDir, 0o755); err != nil {
		t.Fatal(err)
	}
	localUID := registerRoot(t, h, admin, "port-local", localDir)

	leg := branchLeg(t, asm, dir)
	ctx := context.Background()
	localTS, err := leg.transportFor(ctx, localUID)
	if err != nil {
		t.Fatalf("transportFor(local uid): %v", err)
	}
	if _, ok := interface{}(localTS).(domainsync.SyncDeleter); !ok {
		t.Fatal("local branch lost the SyncDeleter port")
	}
	caps, err := localTS.ProbeCapabilities(ctx, domainsync.EndpointSelector{StorageUID: localUID})
	if err != nil {
		t.Fatalf("local branch probe: %v", err)
	}
	if caps != domainsync.FullCapabilities() {
		t.Fatalf("local branch capabilities = %+v, want FullCapabilities", caps)
	}
}
