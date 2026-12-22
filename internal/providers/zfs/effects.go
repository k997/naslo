package zfs

// 效应面(naslo-bene ZFS 放行腿):域聚合创建端口(storage.
// RedundantCreateEffect)的 zfs 实现——建池 → 建数据集 → 收据(池 GUID
// 读回 + 数据集 noauto fence 读回)。动词编排在 ops.go(同池串行、
// 原生态双检、核验后提交、三态诚实);本文件只做端口形状与产品词形闸。
//
// 链序与域 createZFS 对齐:
//
//	词形闸(布局词/成员/产品池名/挂载点)→ CreatePool(布局词进 argv
//	组词,旋钮+cachefile+池根 fence 钉死,GUID 读回认账)→
//	CreateDataset(canmount=noauto 模板 + 受控挂载点,fence 读回)→
//	收据(Backend=zfs,BackendIdentity=池 GUID,DeviceRef=数据集名,
//	Members=请求成员逐字回显)。
//
// 挂载不在本效应面:数据集显式挂载是结算腿的动词(MountDataset,
// canmount=noauto 下的显式编排)——域面 SettleZFSDatasetMount 经
// MountApplyOptions.ZFSDatasetMount 缝消费本包 Ops(装配经通道注入)。
//
// 边界陈述:装配位缺席时域面按 UNSUPPORTED 如实拒绝,不冒充(终态词
// 保留给真正不支持的装配)。

import (
	"context"
	"fmt"
	"regexp"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// EffectChannel 是聚合通道的窄接口(mdadm/lvm/btrfs/mergerfs 各包同形
// 独立声明,跨包不互 import;helperAggChannel 满足)。生产身份(nasd
// 非 root)对成员盘 open 即 EACCES——建池动词经 helper 以 root 执行
// (naslo-n1fi 法系;通道动作 storage.agg.<class> 与本包 executil 类
// 规格单源)。
type EffectChannel interface {
	RunClass(ctx context.Context, class string, args []string) (executil.Result, error)
}

// poolNamePattern 是产品铸造池名的词形("nsl-"+16 hex;域面铸造的同源
// 独立拼写——跨包不互 import 是仓内既有纪律)。小写十六进制无空白/
// 选项形,validZFSName 词形域天然通过。
var poolNamePattern = regexp.MustCompile(`^nsl-[0-9a-f]{16}$`)

// datasetLeaf 是池内数据集的产品词:一个池一个受管数据集(域面同词
// 独立拼写)。
const datasetLeaf = "data"

// AggregateEffects 是 zfs 池创建的效应面(实现域 storage.
// RedundantCreateEffect,装配经 redundantEffectRouter 按布局词分派到
// 此)。cachefile 是产品常量(装配注入;受控 cachefile 必需——池永不
// 进系统全局 zpool.cache,doc.go「受控 cachefile」节)。
type AggregateEffects struct {
	ops       *Ops
	cachefile string
}

// NewAggregateEffects 装配;依赖缺席是部署错误,typed 拒绝。
func NewAggregateEffects(ops *Ops, cachefile string) (*AggregateEffects, error) {
	if ops == nil {
		return nil, errs.E(errs.CodeInternal, "zfs: aggregate effects require the verb face (ops)")
	}
	if !validCachefile(cachefile) {
		return nil, errs.E(errs.CodeInternal,
			"zfs: aggregate effects require the controlled cachefile (a managed pool must never enter the host's global import cache)")
	}
	return &AggregateEffects{ops: ops, cachefile: cachefile}, nil
}

// CreateRedundant 实现域聚合效应端口:词形闸 → 建池 → 建数据集 →
// 收据。收据 Members = 建池收据的成员回显(读回序);身份自证 = 池
// GUID 读回(CreatePool 内核验后提交);DeviceRef = 数据集名(挂载
// 动词的寻址词)。
func (f *AggregateEffects) CreateRedundant(ctx context.Context, req storage.RedundantEffectRequest) (storage.RedundantCreateReceipt, error) {
	if req.Layout != storage.LayoutZFSSingle && req.Layout != storage.LayoutZFSMirror && req.Layout != storage.LayoutZFSRAIDZ2 {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("zfs: layout %q is not in the zfs vocabulary (%s/%s/%s)",
				req.Layout, storage.LayoutZFSSingle, storage.LayoutZFSMirror, storage.LayoutZFSRAIDZ2),
			"field", "layout", "layout", req.Layout)
	}
	if len(req.Members) == 0 {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"zfs: pool creation requires member disks", "field", "members")
	}
	if !poolNamePattern.MatchString(req.PoolName) {
		return storage.RedundantCreateReceipt{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("zfs: pool name %q is outside the product identity word form (minted by the domain, never client-supplied)", req.PoolName),
			"field", "poolName", "poolName", req.PoolName)
	}
	if err := validMountPoint(req.MountPoint); err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	pool, err := f.ops.CreatePool(ctx, CreatePoolRequest{
		Name:      req.PoolName,
		Layout:    req.Layout,
		Members:   append([]string(nil), req.Members...),
		Cachefile: f.cachefile,
	})
	if err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	dataset := req.PoolName + "/" + datasetLeaf
	if _, err := f.ops.CreateDataset(ctx, DatasetRequest{Name: dataset, MountPoint: req.MountPoint}); err != nil {
		return storage.RedundantCreateReceipt{}, err
	}
	return storage.RedundantCreateReceipt{
		Backend:         storage.BackendZFS,
		Layout:          req.Layout,
		BackendIdentity: pool.GUID,
		DeviceRef:       dataset,
		Members:         pool.Members,
	}, nil
}

// 编译期钉:效应面满足域聚合端口,端口改形编译即红。
var _ storage.RedundantCreateEffect = (*AggregateEffects)(nil)

// DestroyOps 是 zfs 销毁链的域端口适配(naslo-yoj9):域面
// storage.ZFSPoolOps 的三个动词(身份读回/成员表/销毁)翻译到本包
// Ops。效应动词自带串行、身份重核、原生安静核与 gone 复核
// (ops.go DestroyPool 法系);适配层零判定、零缓存。
type DestroyOps struct {
	ops *Ops
}

// NewDestroyOps 装配销毁域端口适配;ops 缺席是部署错误。
func NewDestroyOps(ops *Ops) (*DestroyOps, error) {
	if ops == nil {
		return nil, errs.E(errs.CodeInternal, "zfs: destroy ops require the verb face")
	}
	return &DestroyOps{ops: ops}, nil
}

// ReadPoolGUID 实现 storage.ZFSPoolOps。
func (d DestroyOps) ReadPoolGUID(ctx context.Context, name string) (string, error) {
	return d.ops.ReadPoolGUID(ctx, name)
}

// PoolMemberPaths 实现 storage.ZFSPoolOps。
func (d DestroyOps) PoolMemberPaths(ctx context.Context, name string) ([]string, error) {
	return d.ops.PoolMemberPaths(ctx, name)
}

// DestroyPool 实现 storage.ZFSPoolOps(ConfirmGUID 逐字透传——销毁
// 确认门在域面预检与 Provider 面各核一次,同词)。
func (d DestroyOps) DestroyPool(ctx context.Context, req storage.ZFSPoolDestroyEffect) (storage.ZFSPoolDestroyReceipt, error) {
	receipt, err := d.ops.DestroyPool(ctx, DestroyPoolRequest{Name: req.PoolName, ConfirmGUID: req.ConfirmGUID})
	if err != nil {
		return storage.ZFSPoolDestroyReceipt{}, err
	}
	return storage.ZFSPoolDestroyReceipt{Name: receipt.Name, DestroyedGUID: receipt.DestroyedGUID}, nil
}

// 编译期钉:销毁适配满足域端口,端口改形编译即红。
var _ storage.ZFSPoolOps = DestroyOps{}

// BootOps 是 zfs boot 对账腿的域端口适配(naslo-hrw3):域面
// storage.ZFSBootOps 的两个动词(身份读/身份绑定导入)翻译到本包 Ops。
// cachefile 是装配注入的产品常量(与建池效应面同一受控 cachefile——
// 导入必须与建池钉在同一落点,池对全局 import cache 的隔离跨重启成立)。
// 适配层零判定、零缓存;导入动词自带串行、已导入核、GUID 认账与 -N
// fence 复核(ops.go ImportPool 法系)。
type BootOps struct {
	ops       *Ops
	cachefile string
}

// NewBootOps 装配 boot 域端口适配;ops 缺席/cachefile 词形不符是部署
// 错误,typed 拒绝。
func NewBootOps(ops *Ops, cachefile string) (*BootOps, error) {
	if ops == nil {
		return nil, errs.E(errs.CodeInternal, "zfs: boot ops require the verb face")
	}
	if !validCachefile(cachefile) {
		return nil, errs.E(errs.CodeInternal,
			"zfs: boot ops require the controlled cachefile (the import must pin the same controlled cache the create pinned)")
	}
	return &BootOps{ops: ops, cachefile: cachefile}, nil
}

// ReadPoolGUID 实现 storage.ZFSBootOps:池缺席 = typed OBSERVATION_STALE
// (观测到缺席),transport 错误原样上抛。
func (b BootOps) ReadPoolGUID(ctx context.Context, name string) (string, error) {
	return b.ops.ReadPoolGUID(ctx, name)
}

// ImportPool 实现 storage.ZFSBootOps:期望 GUID=台账 GUID(身份绑定导入,
// 收据 GUID 认账),成员白名单逐字透传(-d 节点,never -a)。返回导入
// 收据的池 GUID。
func (b BootOps) ImportPool(ctx context.Context, name, expectedGUID string, members []string) (string, error) {
	receipt, err := b.ops.ImportPool(ctx, ImportPoolRequest{
		Name: name, ExpectedGUID: expectedGUID,
		Members: append([]string(nil), members...), Cachefile: b.cachefile,
	})
	if err != nil {
		return "", err
	}
	return receipt.GUID, nil
}

// 编译期钉:boot 适配满足域端口,端口改形编译即红。
var _ storage.ZFSBootOps = BootOps{}

// ExportOps 是 zfs export 腿的域端口适配(naslo-rir3):域面
// storage.ZFSExportPoolOps(身份读/受控卸出)与 storage.ZFSImportPoolOps
// (身份绑定导入)翻译到本包 Ops。cachefile 是装配注入的产品常量(与
// 建池/boot 导入同一受控 cachefile——导入必须钉在与建池相同的落点)。
// 适配层零判定、零缓存;卸出动词自带串行与 gone 复核,导入动词自带
// 串行、已导入核、GUID 认账与 -N fence 复核(ops.go 法系)。
type ExportOps struct {
	ops       *Ops
	cachefile string
}

// NewExportOps 装配 export 域端口适配;ops 缺席/cachefile 词形不符是部署
// 错误,typed 拒绝。
func NewExportOps(ops *Ops, cachefile string) (*ExportOps, error) {
	if ops == nil {
		return nil, errs.E(errs.CodeInternal, "zfs: export ops require the verb face")
	}
	if !validCachefile(cachefile) {
		return nil, errs.E(errs.CodeInternal,
			"zfs: export ops require the controlled cachefile (the import must pin the same controlled cache the create pinned)")
	}
	return &ExportOps{ops: ops, cachefile: cachefile}, nil
}

// ReadPoolGUID 实现 storage.ZFSExportPoolOps。
func (e ExportOps) ReadPoolGUID(ctx context.Context, name string) (string, error) {
	return e.ops.ReadPoolGUID(ctx, name)
}

// ExportPool 实现 storage.ZFSExportPoolOps(受控卸出,逐字透传)。
func (e ExportOps) ExportPool(ctx context.Context, name string) error {
	return e.ops.ExportPool(ctx, name)
}

// ImportPool 实现 storage.ZFSImportPoolOps:期望 GUID=台账 GUID(身份绑定
// 导入,收据 GUID 认账),成员白名单逐字透传(-d 节点,never -a)。返回
// 导入收据的池 GUID。
func (e ExportOps) ImportPool(ctx context.Context, name, expectedGUID string, members []string) (string, error) {
	receipt, err := e.ops.ImportPool(ctx, ImportPoolRequest{
		Name: name, ExpectedGUID: expectedGUID,
		Members: append([]string(nil), members...), Cachefile: e.cachefile,
	})
	if err != nil {
		return "", err
	}
	return receipt.GUID, nil
}

// 编译期钉:export 适配满足两个域端口,端口改形编译即红。
var (
	_ storage.ZFSExportPoolOps = ExportOps{}
	_ storage.ZFSImportPoolOps = ExportOps{}
)
