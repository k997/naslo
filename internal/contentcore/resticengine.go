package contentcore

// resticEngine — protection.Engine 端口的生产适配器（naslo-1hp）。形状
// 来源：internal/domain/protection/vertical_test.go 的 resticAdapter
// （naslo-lrj.2 交接点钉住的装配形状，本文件把它上移到组合根），并按
// naslo-lrj.3 扩展的端口补齐 AnchoredItems / RestoreItem / RestoreExtract，
// 按 naslo-267/naslo-wpv 补齐可选批量动词 RestoreItems（N→1 spawn）。
// 领域永不 import Provider 包（architecture.md §2：领域服务 → 功能
// Provider 的协作经装配注入的小接口），类型投影在本组合根闭合。
//
// 错误翻译纪律（port.go 的契约逐字）：
//   - 读回否决族（provider 的 CodeHistoryUnknown/OBSERVATION_STALE，
//     见 readbackRefuted）→ join ErrReadbackRefuted：读回完成了且否决
//     锚点是内容证据类，域据此落证据/动 integrity；机制失败（引擎起不
//     来、spawn 拒绝、观察到的非零退出）原样透传，永不升级；
//   - 破坏类被杀（forget 的 EXEC_UNCERTAIN）→ ErrUncertain：三态纪律，
//     handler 把运行封存 interrupted 等重观察，永不盲重试（lrj.2 交接点）；
//   - 抽取被杀（restore 类 cancel-safe，EXEC_CANCELLED/EXEC_TIMEOUT/
//     EXEC_KILLED）→ ErrUncertain：端口句"A killed extraction wraps
//     ErrUncertain"。暂存产出范围从端口面不可证明；用户取消不受影响
//     ——runner 的 cancel-requested 优先级高于 handler 错误；
//   - 捕获被杀（backup 类 cancel-safe）→ typed 原样透传、不包
//     ErrUncertain：restic 的快照在收尾才提交，被杀的 backup 可证明
//     未产生快照（端口句"a cancel-safe kill … creates no snapshot"），
//     FAILED 是诚实终态，重跑即恢复；
//   - 只读腿（tag 重读/清单/快照集）的 kill 同样透传：可证明零副作用。
//
// 每个方法都是"读回优先"：facts 全部来自引擎自身的观察面（快照重列/
// 清单重推导/事后重列），安静的 stdout 回执不自证成功（§8.1）。

import (
	"context"
	"errors"
	"fmt"
	"path/filepath"
	"strings"

	"naslo/internal/domain/protection"
	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
	"naslo/internal/providers/restic"
	"naslo/internal/sqlite"
)

// resticEngine 把一个已开启的 restic 仓库会话适配成 protection.Engine。
// 会话开启（restic.New + LockVersion 资格腿）是装配的动作，本类型只
// 承载动词翻译。
type resticEngine struct {
	repo *restic.Repo
}

// 编译期钉（naslo-wpv）：生产引擎满足可选批量扩展接口 BatchRestorer。
// restore_service 的执行面以运行期类型断言探测批量动词
// （s.engine.(BatchRestorer)，naslo-267 落的缝）——引擎带上 RestoreItems
// 后该断言即命中，生产恢复自动走 1 spawn 批抽取，装配侧零改动；接口若
// 改形，编译即红而不是装配静默漂移。
var _ protection.BatchRestorer = resticEngine{}

// RepositoryLocation 披露引擎真实服务的仓库位置（naslo-mjeb：部署级
// 单仓库，引擎位置是恢复隔离门与运行准入门的事实源——restic provider
// 已有 Location 面，这里只是把它接到端口上）。nil 会话披露空串（引擎
// 不披露，消费方按「无法证明」处理；生产装配恒有已开启会话）。
func (a resticEngine) RepositoryLocation() string {
	if a.repo == nil {
		return ""
	}
	return a.repo.Location()
}

// FindByTag 重列携带点 tag 的快照：恰好一条 → (id,true,nil)；零条 →
// (id,false,nil)（产物缺席）；多条 → typed 读回歧义，绝不挑一个。
func (a resticEngine) FindByTag(ctx context.Context, tag string) (string, bool, error) {
	snaps, err := a.repo.Snapshots(ctx, []string{tag})
	if err != nil {
		return "", false, err
	}
	var found []restic.Snapshot
	for _, s := range snaps {
		for _, t := range s.Tags {
			if t == tag {
				found = append(found, s)
				break
			}
		}
	}
	switch len(found) {
	case 0:
		return "", false, nil
	case 1:
		return found[0].ID, true, nil
	default:
		return "", false, errs.E(errs.CodeObservationStale,
			"more than one snapshot carries the point tag; the read-back is ambiguous", "tag", tag)
	}
}

// Capture 跑一次带 tag 的备份并把双事实如实上抛：restic exit 3 = 快照
// 已建 + 部分源不可读——回执有效 AND 错误包 ErrSourceErrors，两个真
// 事实不许折成一个（§8.1 失败项不能默默漏过）。被杀的 backup 透传
// typed kill（见文件头：可证明未产生快照）。
func (a resticEngine) Capture(ctx context.Context, source, tag string) (protection.CaptureFacts, error) {
	receipt, err := a.repo.Backup(ctx, source, []string{tag})
	facts := protection.CaptureFacts{
		SnapshotID:          receipt.SnapshotID,
		FilesNew:            receipt.FilesNew,
		FilesChanged:        receipt.FilesChanged,
		FilesUnmodified:     receipt.FilesUnmodified,
		TotalFilesProcessed: receipt.TotalFilesProcessed,
		TotalBytesProcessed: receipt.TotalBytesProcessed,
		DataAdded:           receipt.DataAdded,
	}
	if err != nil {
		if errors.Is(err, restic.ErrSourceErrors) {
			// 双事实：回执有效 AND 源错误随行。
			facts.SourceErrors = true
			return facts, errors.Join(protection.ErrSourceErrors, err)
		}
		return protection.CaptureFacts{}, err
	}
	return facts, nil
}

// AcceptCapture 派生验收清单：tag 重读唯一 → 根取自快照记录路径 →
// 清单重推导。首次推导就是锚定事件（adopt 的运行从未见过原始回执，
// 在这里现推导现锚定）。
func (a resticEngine) AcceptCapture(ctx context.Context, tag, wantID string) (protection.ReadbackFacts, error) {
	snaps, err := a.repo.Snapshots(ctx, []string{tag})
	if err != nil {
		return protection.ReadbackFacts{}, err
	}
	snap, err := restic.SelectSnapshotByTag(snaps, tag, wantID)
	if err != nil {
		return protection.ReadbackFacts{}, err
	}
	if len(snap.Paths) != 1 {
		// 单一捕获根门（provider VerifyReadback 同款，naslo-a7nf）：
		// 读回 JSON 记零路径的快照无根可派——索引前拒，零路径在
		// Paths[0] 上 panic 崩整个 nasd 进程（operation runner 无
		// recover）；多路径（手工塞多源备份的仓库）没有唯一根，静默
		// 取首条等于把锚定在半个清单上。
		return protection.ReadbackFacts{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("the snapshot records %d source paths; the acceptance manifest derives over exactly one capture root", len(snap.Paths)),
			"snapshotId", snap.ID)
	}
	entries, err := a.repo.Ls(ctx, snap.ID)
	if err != nil {
		return protection.ReadbackFacts{}, err
	}
	m, err := restic.DeriveManifest(snap.Paths[0], entries)
	if err != nil {
		return protection.ReadbackFacts{}, err
	}
	return protection.ReadbackFacts{
		SnapshotID:     snap.ID,
		Root:           m.Root,
		ManifestDigest: m.Digest(),
		Items:          len(m.Items),
	}, nil
}

// readbackRefuted 把 provider 读回否决族翻译成端口的证据类
// （naslo-nhjh）：RESTIC_HISTORY_UNKNOWN / OBSERVATION_STALE 是「读回
// 完成了且否决锚点」——tag 重读缺席/歧义/ID 错位、清单逃逸、digest
// 漂移（lrj.3 分类），join protection.ErrReadbackRefuted 后域的
// verify/versions 面据此区分「内容证据」（FAILED 证据行 + integrity→
// DAMAGED / ANCHOR_DRIFT 披露）与「机制失败」（引擎起不来、spawn 拒
// 绝、观察到的非零退出——原样透传，机制失败不升级；port.go 的契约，
// errors.Join 保双事实可检）。
func readbackRefuted(err error) error {
	if err == nil {
		return nil
	}
	if errs.Is(err, restic.CodeHistoryUnknown) || errs.Is(err, errs.CodeObservationStale) {
		return errors.Join(protection.ErrReadbackRefuted, err)
	}
	return err
}

// VerifyAnchored 重推导清单并对照账本锚：读回可证明"还是那个点"，或
// typed 拒绝（digest 漂移 → 重观察，绝不继续）。provider 的否决族经
// readbackRefuted 升级为 ErrReadbackRefuted 证据类，其余原样透传。
func (a resticEngine) VerifyAnchored(ctx context.Context, tag, wantID, anchorDigest string) error {
	_, err := a.repo.Readback(ctx, tag, wantID, anchorDigest)
	return readbackRefuted(err)
}

// AnchoredItems 是同一读回纪律的返条目腿（naslo-lrj.3）：重读回、重
// 推导、对锚门控，返回锚定清单。每个 restore/verify 消费面自读回自对
// 锚（NX-0307：受理时的读回不证明执行这一次）。provider 的否决族同样
// 经 readbackRefuted 升级为 ErrReadbackRefuted 证据类。
func (a resticEngine) AnchoredItems(ctx context.Context, tag, wantID, anchorDigest string) (protection.AnchoredManifest, error) {
	m, err := a.repo.Readback(ctx, tag, wantID, anchorDigest)
	if err != nil {
		return protection.AnchoredManifest{}, readbackRefuted(err)
	}
	items := make([]protection.ManifestItem, 0, len(m.Items))
	for _, it := range m.Items {
		items = append(items, protection.ManifestItem{
			RelativePath: it.RelativePath,
			Type:         it.Type,
			Size:         it.Size,
			Mode:         it.Mode,
		})
	}
	return protection.AnchoredManifest{Root: m.Root, Items: items}, nil
}

// RestoreItem 把清单上的一个路径（绝对快照路径 root+"/"+rel）抽取进
// 调用方私有暂存目录。回执只是计数：引擎对匹配不上的 include 安静
// exit 0（真 restic 0.19 行为，竖切钉过），逐 item 证明是调用方对暂存
// 字节的读回。
func (a resticEngine) RestoreItem(ctx context.Context, snapshotID, stagingDir, include string) (protection.RestoreFacts, error) {
	return a.restore(ctx, snapshotID, stagingDir, []string{include})
}

// RestoreExtract 把整个快照抽取进调用方私有暂存目录（RESTORE_DRILL 的
// 验证腿：真走 restore 缝，逐 item 读回是调用方的事）。
func (a resticEngine) RestoreExtract(ctx context.Context, snapshotID, stagingDir string) (protection.RestoreFacts, error) {
	return a.restore(ctx, snapshotID, stagingDir, nil)
}

// RestoreItems 把清单上的一组路径（绝对快照路径 root+"/"+rel，端口语法）
// 在一次引擎 spawn 里批量抽取进调用方私有暂存目录（naslo-wpv：naslo-267
// 批量动词的生产装配，形状=protection 竖切 resticAdapter.RestoreItems 的
// 同款映射——一次 repo.Restore 携带全部 include）。端口契约逐字：空
// include 集 = 零 spawn no-op，绝不整仓恢复；被杀抽取包 ErrUncertain
// （共享 restore 腿的 extractionUncertain 翻译，与 RestoreItem/Remove 同
// 一端口句读）。回执只是计数，逐 item 证明是调用方对暂存字节的读回
// （真 restic 0.19 对匹配不上的 include 安静 exit 0，多 include 并集
// 语义已由 protection 竖切实机钉死）。
func (a resticEngine) RestoreItems(ctx context.Context, snapshotID, stagingDir string, includes []string) (protection.RestoreFacts, error) {
	if len(includes) == 0 {
		return protection.RestoreFacts{}, nil
	}
	return a.restore(ctx, snapshotID, stagingDir, includes)
}

// Dump starts the provider's stdout-only extraction path. Unlike restore,
// restic never receives a destination pathname; the protection domain
// validates the stream against its anchored manifest and writes via pinned
// staging directory fds.
func (a resticEngine) Dump(ctx context.Context, snapshotID, name string) (protection.DumpStream, error) {
	stream, err := a.repo.Dump(ctx, snapshotID, name)
	if err != nil {
		return nil, extractionUncertain(err)
	}
	return resticDumpStream{stream: stream}, nil
}

type resticDumpStream struct{ stream *executil.Stream }

func (s resticDumpStream) Read(p []byte) (int, error) { return s.stream.Stdout.Read(p) }
func (s resticDumpStream) Close() error               { return s.stream.Stdout.Close() }
func (s resticDumpStream) Wait() error {
	_, err := s.stream.Wait()
	return extractionUncertain(err)
}

func (a resticEngine) restore(ctx context.Context, snapshotID, stagingDir string, include []string) (protection.RestoreFacts, error) {
	receipt, err := a.repo.Restore(ctx, snapshotID, stagingDir, include)
	if err != nil {
		return protection.RestoreFacts{}, extractionUncertain(err)
	}
	return protection.RestoreFacts{
		FilesRestored: receipt.FilesRestored,
		TotalFiles:    receipt.TotalFiles,
		BytesRestored: receipt.BytesRestored,
		TotalBytes:    receipt.TotalBytes,
	}, nil
}

// PresentSnapshots 重列仓库的快照 id 集合（执行前重验面：冻结决策集
// 经它过滤；缺席子集由同一次读回证实）。
func (a resticEngine) PresentSnapshots(ctx context.Context) (map[string]bool, error) {
	snaps, err := a.repo.Snapshots(ctx, nil)
	if err != nil {
		return nil, err
	}
	out := make(map[string]bool, len(snaps))
	for _, s := range snaps {
		out[s.ID] = true
	}
	return out, nil
}

// Remove 恰好 forget 冻结批准的全 id 集——无策略 flag 过这道面——并把
// 事后重列折进回执。被杀的 forget 是 EXEC_UNCERTAIN（forget 类声明非
// cancel-safe）：删了什么不可证明 → ErrUncertain，handler 封存
// interrupted，重观察收敛（lrj.2 交接点的 typed kill 翻译）。
func (a resticEngine) Remove(ctx context.Context, ids []string) (protection.RemovalReceipt, error) {
	receipt, err := a.repo.Forget(ctx, ids)
	if err != nil {
		return protection.RemovalReceipt{}, extractionUncertain(err)
	}
	return protection.RemovalReceipt{Removed: receipt.Removed, StillPresent: receipt.StillPresent}, nil
}

// Prune 是 pack 回收动词的生产装配（naslo-8dct.21）：provider 契约
// NOT cancel-safe——被杀的 prune 是 EXEC_UNCERTAIN（prune 类声明非
// cancel-safe），经 extractionUncertain 翻译包 ErrUncertain，调用方
// （protection 的 pack 回收阶段）封存 interrupted 等重观察，重试前
// Check 先行。回执只是命令完成词，不证明仓库完整性（§8.1 健康证据
// 独立归 Check）。
func (a resticEngine) Prune(ctx context.Context) (protection.PruneFacts, error) {
	receipt, err := a.repo.Prune(ctx)
	if err != nil {
		return protection.PruneFacts{}, extractionUncertain(err)
	}
	return protection.PruneFacts{CommandSucceeded: receipt.CommandSucceeded, Duration: receipt.Duration}, nil
}

// Check 是结构性健康观察腿的生产装配（naslo-8dct.21）：--read-data 不
// 开（结构/索引级证据就是本消费面的裁决词——数据完整性验证是
// RESTORE_DRILL 的独立腿，两者不混）。
func (a resticEngine) Check(ctx context.Context) (protection.CheckFacts, error) {
	receipt, err := a.repo.Check(ctx, false)
	if err != nil {
		return protection.CheckFacts{}, err
	}
	return protection.CheckFacts{NumErrors: receipt.NumErrors, SuggestRepairIndex: receipt.SuggestRepairIndex}, nil
}

// extractionUncertain 把 executil 的 typed kill 家族翻译成
// protection.ErrUncertain。restore/forget 两个类的 kill 都按端口的
// "unprovable outcome" 行处理（分别见端口 RestoreItem/Remove 的句读
// 与 lrj.2 交接点）；start 拒绝（EXEC_START_FAILED：子进程从未存在，
// 可证零副作用）与观察到的非零退出原样透传。EXEC_UNCERTAIN 对
// cancel-safe 的 restore 类不可达，一并覆盖是防类声明漂移的同一翻译。
func extractionUncertain(err error) error {
	if err == nil {
		return nil
	}
	for _, code := range []errs.Code{
		executil.CodeUncertain, executil.CodeCancelled, executil.CodeTimeout, executil.CodeKilled,
	} {
		if errs.Is(err, code) {
			return fmt.Errorf("%w: %s", protection.ErrUncertain, err.Error())
		}
	}
	return err
}

// ---- Backup 一致性读视图解析器(naslo-dpt.8,§8.1「可用时先取快照获取
// 稳定读取视图」)-----------------------------------------------------------
//
// backupViewResolver 是 protection.CaptureViewResolver 的本组合根适配:
// source 路径 → 空间、空间 → 快照读视图宿主路径的存储绑定知识属装配层
// (archtest 规则 (a):protection 域看不见 storage 域;与 resticEngine
// 同族的类型投影,在本文件闭合)。
//
// 寻址语义(逐字契约):
//   - ViewSpace 在 space_bindings 上做最长前缀匹配(源=绑定路径或其树内
//     后代);只服务 Provider=btrfs 的绑定——视图命名空间词(snapshot/)
//     是 btrfs 快照引擎家族的形状(d3z.9),其他后端的引擎落地时在装配
//     处扩族,域面零改动。不在任何可服务空间上 = found=false(域的
//     LIVE_FILE/SOURCE_OFF_SNAPSHOT_SPACE 腿);绑定读失败 = 错误上抛
//     (域按机制失败 typed 拒绝,绝不折成"当作不在空间上继续")。
//   - ViewPath 以同一绑定事实拼 <挂载根>/snapshot/<名字>(storage.
//     SnapshotNamespace 单点;名字来自引擎读回,越界词形 typed 拒绝)。
//
// 接线(主会话件,wiring.go 并行在途):EnableSnapshots 调用点之后加
//
//	if err := backupSvc.EnableCaptureViews(newBackupViewResolver(db)); err != nil {
//		return fail(fmt.Errorf("nasd: capture view wiring: %w", err))
//	}
//
// 注:释放能力(SnapshotViewRelease)在 btrfs 端口缺席(d3z.9 逐字:
// 「删除不在本票端口」),生产装配因此走域的 LIVE_FILE/
// SNAPSHOT_VIEW_RELEASE_UNAVAILABLE 腿——Provider 删除类落地后装配
// 无需再改,dpt.8 域面按能力组合门自动激活视图腿。
type backupViewResolver struct {
	db *sqlite.DB
}

// 编译期端口钉:适配器满足 CaptureViewResolver,端口改形编译即红。
var _ protection.CaptureViewResolver = backupViewResolver{}

// newBackupViewResolver 构造视图解析器(db=控制库,绑定事实源)。
func newBackupViewResolver(db *sqlite.DB) protection.CaptureViewResolver {
	return backupViewResolver{db: db}
}

// viewBinding 解析空间 UID → 可服务绑定(空间在册、Provider=btrfs、路径
// 非空);其余 typed NOT_FOUND(解析不了就停,不猜)。
func (r backupViewResolver) viewBinding(ctx context.Context, spaceUID string) (storage.Binding, error) {
	bindings, err := storage.ListBindings(ctx, r.db)
	if err != nil {
		return storage.Binding{}, fmt.Errorf("nasd: backup view resolver: %w", err)
	}
	for _, b := range bindings {
		if b.SpaceUID != spaceUID {
			continue
		}
		if b.Provider != storage.BackendBtrfs || strings.TrimSpace(b.Path) == "" {
			return storage.Binding{}, errs.E(errs.CodeNotFound,
				"nasd: space is not serviceable by the wired snapshot engine family",
				"spaceUid", spaceUID, "provider", b.Provider)
		}
		return b, nil
	}
	return storage.Binding{}, errs.E(errs.CodeNotFound, "nasd: space has no backend binding", "spaceUid", spaceUID)
}

// ViewSpace 实现端口:最长前缀匹配(源=绑定根或其树内后代),只服务
// btrfs 绑定(文件头)。
func (r backupViewResolver) ViewSpace(ctx context.Context, source string) (string, bool, error) {
	bindings, err := storage.ListBindings(ctx, r.db)
	if err != nil {
		return "", false, fmt.Errorf("nasd: backup view resolver: %w", err)
	}
	src := filepath.Clean(source)
	best := ""
	var uid string
	for _, b := range bindings {
		if b.Provider != storage.BackendBtrfs || strings.TrimSpace(b.Path) == "" {
			continue
		}
		root := filepath.Clean(b.Path)
		if src != root && !strings.HasPrefix(src, root+string(filepath.Separator)) {
			continue
		}
		if len(root) >= len(best) {
			best, uid = root, b.SpaceUID
		}
	}
	if uid == "" {
		return "", false, nil
	}
	return uid, true, nil
}

// ViewPath 实现端口:<挂载根>/<snapshot 命名空间>/<快照名>。名字来自
// 引擎读回,防御性词形门(单段、非相对、无控制字符、非旗形、有界)先于
// 一切拼路径——typed SCHEMA_INVALID,不产生逃逸形状。
func (r backupViewResolver) ViewPath(ctx context.Context, spaceUID, snapshotName string) (string, error) {
	b, err := r.viewBinding(ctx, spaceUID)
	if err != nil {
		return "", err
	}
	switch {
	case snapshotName == "":
		return "", errs.E(errs.CodeSchemaInvalid, "nasd: snapshot name is required")
	case strings.ContainsAny(snapshotName, "/\\"):
		return "", errs.E(errs.CodeSchemaInvalid, "nasd: snapshot name must be a single path segment", "name", snapshotName)
	case snapshotName == "." || snapshotName == "..":
		return "", errs.E(errs.CodeSchemaInvalid, "nasd: snapshot name must not be a relative segment", "name", snapshotName)
	case strings.ContainsAny(snapshotName, "\x00\r\n\t"):
		return "", errs.E(errs.CodeSchemaInvalid, "nasd: snapshot name must not carry control characters", "name", snapshotName)
	case strings.HasPrefix(snapshotName, "-"):
		return "", errs.E(errs.CodeSchemaInvalid, "nasd: snapshot name must not start with '-' (flag-shaped)", "name", snapshotName)
	case len(snapshotName) > 128:
		return "", errs.E(errs.CodeSchemaInvalid, "nasd: snapshot name exceeds the 128-byte budget", "name", snapshotName)
	}
	return filepath.Join(filepath.Clean(b.Path), storage.SnapshotNamespace, snapshotName), nil
}
