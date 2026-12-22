package protection

// snapshot_service.go — Snapshot 产品面的服务动词(naslo-dpt.1):
// 能力探测面、创建、列表、非破坏性历史读取。恢复(复制恢复/覆盖确认)
// 在 snapshot_restore.go。
//
// 纪律落点:
//
//   - 能力裁决单点:每个动词先 probe(probe-then-act)——无引擎装配或
//     探测不支持 = typed SNAPSHOT_UNSUPPORTED(409 Blocked),reason
//     逐字携带禁用词;禁用态链路(能力读面 + 全部动词拒绝)与支持态
//     链路同一服务面,不伪造入口(discipline 7)。
//   - 探测失败 ≠ 不支持:引擎探测调用本身失败(后端不可达)按错误上
//     抛,绝不折叠成禁用态——不可观察不是观察结果(诚实降级,拒绝
//     fail-open)。
//   - 创建是 §9 的简单原子动词,同步完成、不建 operation:结局不可证明
//     (引擎包 ErrUncertain)译成 typed OPERATION_UNCERTAIN——没有可封
//     存的运行行,客户端的去向是重观察(列表),永不盲重试。创建的
//     entry 来自引擎事后重列(读回优先),安静的回执在端口契约里就不
//     算数。
//   - 历史读取只读:SnapshotEntries/OpenSnapshotFile 走引擎只读观察面,
//     永不落任何写路径;相对路径语法单点复用 validateRelPath(与
//     backup manifest 同一套语法),逃逸/绝对/NUL 在域面 typed 拒绝。

import (
	"context"
	"errors"
	"fmt"
	"io"

	"naslo/internal/errs"
)

// EnableSnapshots 为服务接入快照引擎端口。必须在 RegisterKinds 之前调用
// (与 Start-after-Register 同族接线纪律:注册面在引擎缺席时也注册恢复
// kind——提交门在能力裁决处拒绝,handler 永不空跑)。重复接入或换引擎
// 是接线 bug,typed 拒绝。nil 引擎 = 显式不接入(全员禁用态,合法),
// 用 NoSnapshotEngine() 表达,不用裸 nil 防呆。
func (s *Service) EnableSnapshots(engine SnapshotEngine) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.snapshotEngine != nil {
		return errs.E(errs.CodeInternal, "protection: snapshot engine is already wired")
	}
	if s.runner != nil {
		return errs.E(errs.CodeInternal, "protection: EnableSnapshots must precede RegisterKinds")
	}
	s.snapshotEngine = engine
	return nil
}

// NoSnapshotEngine 是「本装配没有任何快照后端」的显式表达(全员禁用态
// 的诚实装配;与 nil 的区别只可读性,语义同)。
func NoSnapshotEngine() SnapshotEngine { return nil }

// snapshotEngineOf 返回当前引擎(nil = 未接入)。
func (s *Service) snapshotEngineOf() SnapshotEngine {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.snapshotEngine
}

// probeSnapshot 是全部快照动词的前腿:无引擎 → 禁用(NO_ENGINE);
// 探测调用失败 → 原样上抛(不可观察≠不支持);探测裁决不支持 → 禁用
// (引擎 reason 逐字透传)。返回 nil = 支持动词继续。
func (s *Service) probeSnapshot(ctx context.Context, engine SnapshotEngine, spaceUID string) error {
	if engine == nil {
		return errs.E(CodeSnapshotUnsupported,
			"snapshot capability is unavailable: no snapshot backend is wired",
			"spaceUid", spaceUID, "reason", ReasonSnapshotNoEngine)
	}
	support, err := engine.ProbeSnapshotSupport(ctx, spaceUID)
	if err != nil {
		return fmt.Errorf("protection: snapshot capability probe: %w", err)
	}
	if !support.Supported {
		reason := support.Reason
		if reason == "" {
			reason = ReasonSnapshotBackendUnsupported
		}
		return errs.E(CodeSnapshotUnsupported,
			fmt.Sprintf("space %s does not support snapshots", spaceUID),
			"spaceUid", spaceUID, "reason", reason)
	}
	return nil
}

// SnapshotCapability 读一个空间的能力裁决(禁用态呈现面:reason 逐字
// 携带,不伪造支持)。探测调用失败把错误如实上抛——能力未知与能力
// 缺席是两个事实。
func (s *Service) SnapshotCapability(ctx context.Context, spaceUID string) (SnapshotSupport, error) {
	engine := s.snapshotEngineOf()
	if engine == nil {
		return SnapshotSupport{Supported: false, Reason: ReasonSnapshotNoEngine}, nil
	}
	support, err := engine.ProbeSnapshotSupport(ctx, spaceUID)
	if err != nil {
		return SnapshotSupport{}, fmt.Errorf("protection: snapshot capability probe: %w", err)
	}
	if !support.Supported && support.Reason == "" {
		support.Reason = ReasonSnapshotBackendUnsupported
	}
	return support, nil
}

// ListSnapshots 读回一个空间的原生快照历史(后端原生历史是唯一真相)。
func (s *Service) ListSnapshots(ctx context.Context, spaceUID string) ([]SnapshotEntry, error) {
	engine := s.snapshotEngineOf()
	if err := s.probeSnapshot(ctx, engine, spaceUID); err != nil {
		return nil, err
	}
	entries, err := engine.ListSnapshots(ctx, spaceUID)
	if err != nil {
		return nil, fmt.Errorf("protection: snapshot list: %w", err)
	}
	return entries, nil
}

// CreateSnapshot 创建一个快照(§9 简单原子动词,同步完成):entry 来自
// 引擎事后重列;结局不可证明译成 typed OPERATION_UNCERTAIN——客户端的
// 去向是重观察(列表),永不盲重试。
func (s *Service) CreateSnapshot(ctx context.Context, spaceUID string) (SnapshotEntry, error) {
	engine := s.snapshotEngineOf()
	if err := s.probeSnapshot(ctx, engine, spaceUID); err != nil {
		return SnapshotEntry{}, err
	}
	entry, err := engine.CreateSnapshot(ctx, spaceUID)
	if err != nil {
		if errors.Is(err, ErrUncertain) {
			return SnapshotEntry{}, errs.E(errs.CodeOperationUncertain,
				"snapshot creation outcome cannot be proven; re-observe the snapshot list before any retry",
				"spaceUid", spaceUID)
		}
		return SnapshotEntry{}, fmt.Errorf("protection: snapshot create: %w", err)
	}
	if entry.Name == "" {
		// 无名字的创建回执是未证实的创建——引擎契约的读回优先在此钉死,
		// 绝不把安静回执当成功(no-false-completion)。
		return SnapshotEntry{}, errs.E(errs.CodeDependencyBlocked,
			"snapshot creation produced no observed snapshot name; the creation is unproven",
			"spaceUid", spaceUID)
	}
	return entry, nil
}

// ReadSnapshotEntries 非破坏性历史读取:快照内一个路径的观察(目录 →
// 子项清单,文件 → 单节点)。纯读,永不落写路径。
func (s *Service) ReadSnapshotEntries(ctx context.Context, spaceUID, snapshotName, rel string) ([]ManifestItem, error) {
	engine := s.snapshotEngineOf()
	if err := s.probeSnapshot(ctx, engine, spaceUID); err != nil {
		return nil, err
	}
	if err := snapshotRelPath(rel); err != nil {
		return nil, err
	}
	nodes, err := engine.SnapshotEntries(ctx, spaceUID, snapshotName, rel)
	if err != nil {
		return nil, fmt.Errorf("protection: snapshot read %q: %w", snapshotName, err)
	}
	return nodes, nil
}

// OpenSnapshotFile 非破坏性历史读取(文件内容):引擎只读句柄 + 引擎
// 报告的字节数。句柄由调用方关闭。
func (s *Service) OpenSnapshotFile(ctx context.Context, spaceUID, snapshotName, rel string) (io.ReadCloser, int64, error) {
	engine := s.snapshotEngineOf()
	if err := s.probeSnapshot(ctx, engine, spaceUID); err != nil {
		return nil, 0, err
	}
	if err := snapshotRelPath(rel); err != nil {
		return nil, 0, err
	}
	rc, size, err := engine.OpenSnapshotFile(ctx, spaceUID, snapshotName, rel)
	if err != nil {
		return nil, 0, fmt.Errorf("protection: snapshot file %q: %w", snapshotName, err)
	}
	if size < 0 {
		rc.Close()
		return nil, 0, errs.E(errs.CodeInternal,
			"snapshot file read reported a negative size; the engine read-back is unusable",
			"path", rel)
	}
	return rc, size, nil
}

// snapshotRelPath 钉快照内相对路径语法:根是空串,其余与 backup 的
// manifest 相对路径同一套(validateRelPath 复用——同语法不另起炉灶)。
func snapshotRelPath(rel string) error {
	if rel == "" {
		return nil
	}
	return validateRelPath(rel)
}
