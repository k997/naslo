package contentcore

// btrfs_snapshot.go — btrfs 快照引擎的端口适配(naslo-ujzr 从 cmd/nasd(已退役,naslo-mht4)/
// storage_wiring.go 裁剪:btrfsSnapshotEngine/translateEngineErr/
// newBtrfsSnapshotEngine 逐字保留,纪律说明随码)。Core 的快照面随备份
// 引擎装配(EnableSnapshots);空间可用性观察折叠链(依赖设备扫描协调
// 器)是管理面腿,不随 Core 复制。

import (
	"context"
	"errors"
	"io"

	"naslo/internal/domain/protection"
	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/btrfs"
	"naslo/internal/sqlite"
)

// btrfsSnapshotEngine 把 storage.SpaceSnapshotEngine(btrfs 后端)适配成
// protection.SnapshotEngine(dpt.1 端口;ZFS 归 0t4.3)。
type btrfsSnapshotEngine struct {
	eng *storage.SpaceSnapshotEngine
}

// 编译期端口钉:适配器满足 dpt.1 端口,端口改形编译即红。
var _ protection.SnapshotEngine = btrfsSnapshotEngine{}

// newBtrfsSnapshotEngine 构造 btrfs 快照引擎的端口适配(db=控制库)。
func newBtrfsSnapshotEngine(db *sqlite.DB) protection.SnapshotEngine {
	eng, err := storage.NewSpaceSnapshotEngine(db, btrfs.NewSnapshotBackend())
	if err != nil {
		// backend 构造期必填;这里是常量注入,失败是接线 bug,启动即拒。
		panic("contentd: btrfs snapshot engine: " + err.Error())
	}
	return btrfsSnapshotEngine{eng: eng}
}

// translateEngineErr 把域引擎错误折成端口词汇:OPERATION_UNCERTAIN(读
// 回不认账的创建)与 EXEC_UNCERTAIN(创建中被杀——快照创建非
// cancel-safe,结局不可自证)都包 ErrUncertain(结局不可证明,先重观
// 察);其余 typed 决策逐字透传。
func translateEngineErr(err error) error {
	var e *errs.Error
	if errors.As(err, &e) &&
		(e.Code == errs.CodeOperationUncertain || e.Code == executil.CodeUncertain) {
		return errors.Join(protection.ErrUncertain, err)
	}
	return err
}

// ProbeSnapshotSupport 实现端口(probe-then-act 前腿;探测失败原样
// 上抛——不可观察≠不支持)。
func (a btrfsSnapshotEngine) ProbeSnapshotSupport(ctx context.Context, spaceUID string) (protection.SnapshotSupport, error) {
	support, err := a.eng.ProbeSnapshotSupport(ctx, spaceUID)
	if err != nil {
		return protection.SnapshotSupport{}, err
	}
	return protection.SnapshotSupport{Supported: support.Supported, Reason: support.Reason}, nil
}

// ListSnapshots 实现端口(后端原生历史是唯一真相)。
func (a btrfsSnapshotEngine) ListSnapshots(ctx context.Context, spaceUID string) ([]protection.SnapshotEntry, error) {
	entries, err := a.eng.ListSnapshots(ctx, spaceUID)
	if err != nil {
		return nil, translateEngineErr(err)
	}
	out := make([]protection.SnapshotEntry, len(entries))
	for i, e := range entries {
		out[i] = protection.SnapshotEntry{Name: e.Name, CreatedAt: e.CreatedAt}
	}
	return out, nil
}

// CreateSnapshot 实现端口(entry 来自引擎事后重列 + 只读旗标复核)。
func (a btrfsSnapshotEngine) CreateSnapshot(ctx context.Context, spaceUID string) (protection.SnapshotEntry, error) {
	entry, err := a.eng.CreateSnapshot(ctx, spaceUID)
	if err != nil {
		return protection.SnapshotEntry{}, translateEngineErr(err)
	}
	return protection.SnapshotEntry{Name: entry.Name, CreatedAt: entry.CreatedAt}, nil
}

// SnapshotEntries 实现端口(类型词 "file"/"dir" 同词表;特殊节点在
// 域引擎 typed 拒绝——NAMES_CONTENTS_ONLY 第一道门)。
func (a btrfsSnapshotEngine) SnapshotEntries(ctx context.Context, spaceUID, snapshotName, rel string) ([]protection.ManifestItem, error) {
	nodes, err := a.eng.SnapshotEntries(ctx, spaceUID, snapshotName, rel)
	if err != nil {
		return nil, translateEngineErr(err)
	}
	out := make([]protection.ManifestItem, len(nodes))
	for i, n := range nodes {
		out[i] = protection.ManifestItem{RelativePath: n.RelativePath, Type: n.Type, Size: n.Size}
	}
	return out, nil
}

// OpenSnapshotFile 实现端口(非破坏性历史读取:只读句柄)。
func (a btrfsSnapshotEngine) OpenSnapshotFile(ctx context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error) {
	rc, size, err := a.eng.OpenSnapshotFile(ctx, spaceUID, snapshotName, rel)
	if err != nil {
		return nil, 0, translateEngineErr(err)
	}
	return rc, size, nil
}
