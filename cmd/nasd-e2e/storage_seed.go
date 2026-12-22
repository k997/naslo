//go:build linux

package main

// storage_seed.go — e2e 确定性种子:两条 StorageSpace 行(naslo-53j.4 e2e
// 验收腿的前置事实)。harness 纪律与 cannedStorageProber 同型:罐头夹具,
// 只属于 e2e 进程,不是生产装配;经域函数(CreateSpace/AdoptSpace/
// ObserveSpace)落行,不手写 SQL——种子走的就是产品写入路径。
//
// 为什么必须种子:存储空间的 HTTP 创建面(plan/create-disk)不在 e2e
// harness 挂载(需要真实块设备),而 SharedFolder 导入(POST /api/v1/
// sharing/folders)要求 spaceUid 已存在(域 validateSpaceRefTx typed
// NOT_FOUND)。没有种子,「导入已有目录→开 SMB」的 UI 全链腿无从起步。
//
// 种子形态(域词汇如实):
//   - vault(Managed):AdoptSpace 落 fslocal 绑定(强身份 fsUuid+访问
//     路径),再 ObserveSpace 推进 observed_revision——confirmed=0 vs
//     observed=3,SpaceDrift=true。这是 §4.3 drift 三栏 UI 的「外部修改
//     已被观察记录」事实基座(观察写面无 HTTP 端点,种子即外部修改的
//     罐头替身)。
//   - archive(External):纯观察行,恒无 drift(§4.2)——列表腿的对照。
//
// 幂等:reuseExistingServer 复用运行中 harness 时库里有行,跳过;全新
// .e2e-data 才落种。种子失败=启动失败(fail-closed,不留半个事实)。

import (
	"context"
	"fmt"
	"path/filepath"
	"strings"

	"naslo/internal/domain/storage"
	"naslo/internal/providers/ftpsftp"
	"naslo/internal/providers/gerbera"
	"naslo/internal/providers/instance"
	"naslo/internal/providers/nfs"
	"naslo/internal/providers/s3gateway"
	"naslo/internal/providers/smb"
	"naslo/internal/providers/webdav"
	"naslo/internal/sqlite"
)

// seedStorageSpaceNames 是种子空间的稳定名字(e2e 用例按名字取 uid,不
// 硬编码 ids 铸造的随机后缀)。
const (
	seedSpaceVault   = "vault"
	seedSpaceArchive = "archive"
)

func seedStorageSpaces(db *sqlite.DB, vaultPath string) (string, error) {
	ctx := context.Background()
	existing, err := storage.ListSpaces(ctx, db)
	if err != nil {
		return "", fmt.Errorf("nasd-e2e: seed: list spaces: %w", err)
	}
	if len(existing) > 0 {
		// 复用运行中的 harness:种子(或后续用例)已建立事实。vault 是
		// 第一个种子;复用形态按名字找回它的 uid(调用方把 files 根寻址
		// 对齐到它,naslo-5ms8)。
		for _, sp := range existing {
			if sp.Name == seedSpaceVault {
				return sp.UID, nil
			}
		}
		return "", nil
	}

	vault, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{
		Name:         seedSpaceVault,
		Management:   storage.ManagementExternal, // 纳管走 AdoptSpace(显式授权)
		Availability: storage.AvailabilityAvailable,
	})
	if err != nil {
		return "", fmt.Errorf("nasd-e2e: seed: create %s: %w", seedSpaceVault, err)
	}
	if _, err := storage.AdoptSpace(ctx, db, vault.UID, vault.EntityVersion, storage.BindingSpec{
		Provider: "fslocal",
		FsUUID:   "e2e-vault-fs-uuid",
		Path:     vaultPath,
	}); err != nil {
		return "", fmt.Errorf("nasd-e2e: seed: adopt %s: %w", seedSpaceVault, err)
	}
	// 外部修改的罐头替身:观察推进到 revision 3,基线停在 0 → drift。
	if err := storage.ObserveSpace(ctx, db, vault.UID, 3, storage.AvailabilityAvailable, vault.EntityVersion+1); err != nil {
		return "", fmt.Errorf("nasd-e2e: seed: observe %s: %w", seedSpaceVault, err)
	}

	if _, err := storage.CreateSpace(ctx, db, storage.SpaceSpec{
		Name:         seedSpaceArchive,
		Management:   storage.ManagementExternal,
		Availability: storage.AvailabilityAvailable,
	}); err != nil {
		return "", fmt.Errorf("nasd-e2e: seed: create %s: %w", seedSpaceArchive, err)
	}
	return vault.UID, nil
}

// seedSharingInstances 是共享实例登记的确定性种子(共享 UI 内部化,
// naslo-0jxys/naslo-8rwsk 的前置事实):桌面 harness 的 manager 面是罐头
// (无真实 nas-manager 装配,见 harness.go /api/v1/manager/* 的罐头声明),
// provider_instances 表天然为空——共享绑定表单的协议下拉按「已登记实例」
// 渲染,无实例时的诚实空态是设计行为;没有行,「导入已有目录→开 SMB/NFS」
// 的 UI 全链腿(storage-sharing.spec)无从起步。
//
// 种子走产品写入路径:instance.Register 与生产 manager 装配同一登记面
// (sharingwiring 的 smb/nfs 装配同款调用),六 provider 与生产装配同集
// (smb/nfs/webdav/sftpgo/gerbera/s3gateway;其中四个有文件夹 binding
// 消费面,gerbera/s3gateway 只作为登记事实出现)。身份指纹与创建标记是
// 罐头夹具——登记面只验形状,e2e 世界里没有真实后端可出示证据。
//
// 幂等:复用运行中 harness 时 (provider, backend_identity) 查重走
// OutcomeReused,不重复落行;种子失败=启动失败(fail-closed,不留半个
// 事实)。无审计:装配期补登不是管理决定(与生产装配同判)。
func seedSharingInstances(db *sqlite.DB, dataDir string) error {
	ctx := context.Background()
	// UID 形状钉死:pin- 前缀 + 22 字符 = 26(ValidUID;走样 = 互斥/授权
	// 静默分裂)。tag 定差异,A 补齐——确定性,跨 run 稳定。
	seedUID := func(tag string) string {
		const totalLen = 26
		return "pin-" + tag + strings.Repeat("A", totalLen-len("pin-")-len(tag))
	}
	for _, s := range []struct {
		tag    string
		kind   string
		marker string
	}{
		{tag: "e2esmb", kind: smb.ProviderKind, marker: filepath.Join(dataDir, "canned-instances", "smb.conf")},
		{tag: "e2enfs", kind: nfs.ProviderKind, marker: filepath.Join(dataDir, "canned-instances", "naslo.exports")},
		{tag: "e2ewebdav", kind: webdav.ProviderKind, marker: filepath.Join(dataDir, "canned-instances", "webdav")},
		{tag: "e2esftpgo", kind: ftpsftp.ProviderKind, marker: filepath.Join(dataDir, "canned-instances", "sftpgo.json")},
		{tag: "e2egerbera", kind: gerbera.ProviderKind, marker: filepath.Join(dataDir, "canned-instances", "gerbera")},
		{tag: "e2es3gateway", kind: s3gateway.ProviderKind, marker: filepath.Join(dataDir, "canned-instances", "s3gateway")},
	} {
		spec := instance.Spec{
			UID:             seedUID(s.tag),
			Provider:        s.kind,
			BackendIdentity: "e2e-canned-" + s.kind + "-identity",
			Creation:        instance.CreationNASCreated,
			CreationMarker:  s.marker,
		}
		if _, _, err := instance.Register(ctx, db, spec); err != nil {
			return fmt.Errorf("nasd-e2e: seed: instance %s: %w", s.kind, err)
		}
	}
	return nil
}
