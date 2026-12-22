//go:build linux

package syncfslocal

// transport.go — 域端口(SyncTransport + SyncDeleter + CapabilityProber)
// 在本机已登记 Storage Space 宿主目录上的落地(naslo-bfvli A 半)。
//
// 逐方法语义与 syncsftp 对齐(同一端口、同一 typed 词汇):
//
//	Identity   scope 目录的 (dev, ino) + storageUID + scope 的摘要;
//	           路径相同不证明同一对象,目录被整体替换即身份漂移。
//	Scan       scope 子树完整枚举;常规文件逐内容摘要(本端点类没有服务端
//	           内容版本,§8.2 判变依据是内容摘要)。预算/深度/rel 总长任一
//	           超轴答 Complete=false,绝不冒充完整枚举。
//	Read       打开源 inode → 整读一遍得内容摘要 → Seek 回起点交出 fd
//	           作为窗口;消费期逐块重算摘要,EOF 时与钉扎摘要比对,不符
//	           即 ErrSourceUnstable(内容级证据,不是 mtime/size 判变)。
//	WriteNoReplace    同目录暂存 → fsync → renameat2(RENAME_NOREPLACE) →
//	           目录 fsync → 写后观察(dev+ino+size)。目标已存在 =
//	           ErrDestinationOccupied,目标字节原样保留。
//	WriteConditionalReplace  围栏(重读目的端内容摘要 = expectedVersion)
//	           → 暂存 → fsync → 原子 rename 覆盖 → 目录 fsync → 观察。
//	           漂移 = ErrDestinationChanged,围栏先于任何暂存/建目录,
//	           目的端零写入。
//	Verify     重读目的端内容摘要;缺席 = ErrDestinationMissing。
//	DeleteConditional 围栏(重读内容摘要)→ unlinkat → 目录 fsync。
//	           漂移 = ErrDestinationChanged(零删除),缺席 = ErrDestinationMissing。
//
// 诚实边界(与 syncsftp 同族,本端点类不可关闭的残余窗):围栏读取与
// rename/unlink 之间目的端可被并发改写——本地文件系统没有按名字的
// compare-and-swap 原语。围栏通过后落地的并发写仍可能被本次发布覆盖
// (UPDATE 语义),删除同理;这与 §8.2「不承诺锁住任意外部写」及
// syncsftp 的登记一致,本文件不把窗口伪装成已关闭。
//
// 暂存命名空间:同目录 .naslo-sync-tmp-<uid>(与 syncsftp 同前缀)。
// 枚举面跳过它(transport 内部暂存不是端点内容),寻址面一律 typed 拒绝
// ——两个面互不放松。崩溃遗留的暂存物不与后续暂存撞名(每次新鲜 UID),
// 枚举面不可见;它是端点上的诚实遗留,不参与任何判定。

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"hash"
	"io"
	"sort"
	"strings"
	"sync"

	"golang.org/x/sys/unix"

	"naslo/internal/domain/storage"
	domainsync "naslo/internal/domain/sync"
	"naslo/internal/errs"
	"naslo/internal/ids"
)

// 编译期端口钉:接口改形编译即红,不静默漂移。
var (
	_ domainsync.SyncTransport    = (*Transport)(nil)
	_ domainsync.SyncDeleter      = (*Transport)(nil)
	_ domainsync.CapabilityProber = (*Transport)(nil)
	// 读窗必须实现 io.Closer(NX-0471 abandon 协议的适配器侧编译期钉:
	// 引擎的确定性放弃搭在 Closer 上,窗口类型改形不能让放弃静默退回
	// finalizer)。
	_ io.Closer = (*fileWindow)(nil)
)

// Transport 是本机 storage 端点 transport。每次调用独立解析 StorageUID →
// 绑定路径 → 打开并钉扎根目录;调用之间不缓存 fd(根被替换时下一次调用
// 即观察新身份,基线由引擎的身份钉扎判定)。
type Transport struct {
	db storage.ControlDB
	// maxScanEntries 是单次扫描的条目预算(测试缝;生产恒
	// DefaultMaxScanEntries)。
	maxScanEntries int
}

// New 装配一个本机 transport。db 是控制库;nil 时所有端点解析 typed
// INTERNAL 拒绝(fail closed)。
func New(db storage.ControlDB) *Transport {
	return &Transport{db: db, maxScanEntries: DefaultMaxScanEntries}
}

// Bound 报告 storageUID 是否指向本机已登记空间(装配层 local 分支的判定
// 事实)。错误语义与 ResolveRoot 一致:绑定读失败/绑定存在但路径为空
// 都是 typed 错误,绝不静默落到远端分支。
func (t *Transport) Bound(ctx context.Context, storageUID string) (bool, error) {
	_, bound, err := ResolveRoot(ctx, t.db, storageUID)
	return bound, err
}

// scopedRoot 是一次调用的端点解析结果:钉扎的根锚 + 已打开并复验的
// scope 目录 fd + 规范 scope。close 释放两个 fd。
type scopedRoot struct {
	root       *rootAnchor
	scopeFD    int
	scopeSegs  []string
	scopeCanon string
}

func (s *scopedRoot) close() {
	if s == nil {
		return
	}
	if s.scopeFD >= 0 {
		_ = unix.Close(s.scopeFD)
		s.scopeFD = -1
	}
	if s.root != nil {
		s.root.close()
	}
}

// resolveScope 解析 selector 到打开并钉扎的 scope 目录。绑定缺失 = 该
// uid 不是本机端点(typed NOT_FOUND:调用方选错了分支);scope 目录
// 缺席/链接/跨挂载都按锚定纪律 typed 拒绝。
func (t *Transport) resolveScope(ctx context.Context, ep domainsync.EndpointSelector) (*scopedRoot, error) {
	if t == nil || t.db == nil {
		return nil, errs.E(errs.CodeInternal, "sync fslocal: transport is not assembled with a control database")
	}
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	rootPath, bound, err := ResolveRoot(ctx, t.db, ep.StorageUID)
	if err != nil {
		return nil, err
	}
	if !bound {
		return nil, errs.E(errs.CodeNotFound,
			"sync local endpoint is not addressable", "storageUid", ep.StorageUID)
	}
	scope := domainsync.CanonicalScopeOrEmpty(ep.Scope)
	scopeSegs, err := splitEndpointPath(scope, "")
	if err != nil {
		return nil, err
	}
	anchor, err := openRoot(rootPath)
	if err != nil {
		return nil, err
	}
	scopeFD, err := anchor.walkDirs(scopeSegs)
	if err != nil {
		anchor.close()
		return nil, err
	}
	return &scopedRoot{root: anchor, scopeFD: scopeFD, scopeSegs: scopeSegs, scopeCanon: scope}, nil
}

// resolveFile 解析 scope + rel 到 (父目录 fd, 叶子名)。父目录必须已在场:
// 读/验证/删除面不代建目录。返回的 parent fd 由调用方关闭。
func (s *scopedRoot) resolveFile(rel string) (int, string, error) {
	relSegs, err := splitEndpointPath("", rel)
	if err != nil {
		return -1, "", err
	}
	if len(relSegs) == 0 {
		return -1, "", errs.E(errs.CodeSchemaInvalid,
			"sync fslocal: file operations require a path below the endpoint scope")
	}
	segs := append(append([]string{}, s.scopeSegs...), relSegs...)
	parent, err := s.root.walkDirs(segs[:len(segs)-1])
	if err != nil {
		return -1, "", err
	}
	return parent, segs[len(segs)-1], nil
}

// ensureFile 解析 scope + rel 到 (父目录 fd, 叶子名),父目录链缺席即建
// (写面唯一代建点)。rel 必须命名一个文件:空 rel 会把 scope 自身当成
// 叶子寻址(写面绝不允许)。
func (s *scopedRoot) ensureFile(rel string) (int, string, error) {
	relSegs, err := splitEndpointPath("", rel)
	if err != nil {
		return -1, "", err
	}
	if len(relSegs) == 0 {
		return -1, "", errs.E(errs.CodeSchemaInvalid,
			"sync fslocal: writes require a file path below the endpoint scope")
	}
	segs := append(append([]string{}, s.scopeSegs...), relSegs...)
	return s.root.ensureParent(segs)
}

func versionToken(digestHex string) string { return "sha256:" + digestHex }

// digestOfToken 从版本 token 取回摘要;非法 token 返回 ""(围栏比对按
// 不等处理,绝不猜)。
func digestOfToken(token string) string {
	s, ok := strings.CutPrefix(token, "sha256:")
	if !ok {
		return ""
	}
	return s
}

// ---------------------------------------------------------------------------
// 身份
// ---------------------------------------------------------------------------

// Identity 读取端点的可验证身份:storageUID + 规范 scope + scope 目录的
// (dev, ino)。同一目录稳定;目录被整体替换(同路径换 inode)即漂移,引擎
// 按 ENDPOINT_IDENTITY_DRIFT 拒绝旧基线。Incarnation 恒 1:本端点类没有
// 额外的化身事实,漂移完全由 IdentityDigest 承担。
func (t *Transport) Identity(ctx context.Context, ep domainsync.EndpointSelector) (domainsync.EndpointIdentity, error) {
	scoped, err := t.resolveScope(ctx, ep)
	if err != nil {
		return domainsync.EndpointIdentity{}, err
	}
	defer scoped.close()
	var st unix.Stat_t
	if err := unix.Fstat(scoped.scopeFD, &st); err != nil {
		return domainsync.EndpointIdentity{}, fmt.Errorf("sync fslocal: fstat scope directory: %w", err)
	}
	// btime 进身份(naslo-6tbiy):ext4 会在整体替换 scope 目录后立刻复用
	// 刚释放的 inode 号(GitHub runner 实证),dev+ino 判异漏掉这次替换;
	// statx 诞生时间随新目录必然变化。不报 btime 的文件系统记 "0"(tmpfs
	// 本就不复用 inode 号,不弱化)。digest 输入形状变化使既有 fslocal 基
	// 线升级后首验漂移一次、按换端点语义重新配对——dev 阶段可接受。
	btime, _ := statxBtimeFd(scoped.scopeFD)
	raw, err := json.Marshal(map[string]string{
		"storageUid": ep.StorageUID,
		"scope":      scoped.scopeCanon,
		"dev":        fmt.Sprint(st.Dev),
		"ino":        fmt.Sprint(st.Ino),
		"btime":      fmt.Sprint(btime),
	})
	if err != nil {
		return domainsync.EndpointIdentity{}, fmt.Errorf("sync fslocal: encode endpoint identity: %w", err)
	}
	sum := sha256.Sum256(raw)
	return domainsync.EndpointIdentity{
		StorageUID:     ep.StorageUID,
		Incarnation:    1,
		IdentityDigest: "fslocal1-" + hex.EncodeToString(sum[:]),
	}, nil
}

// ---------------------------------------------------------------------------
// 能力探针(三态;非破坏性)
// ---------------------------------------------------------------------------

// ProbeCapabilities 经真实观察回答端点能力:根/scope 可打开 + 枚举首页
// 可读(空目录同样证明枚举能力)。本端点类的其余能力是结构性事实(内容
// 摘要、RENAME_NOREPLACE、条件删除),因此成功即 FullCapabilities;探查
// 失败是端点不可达(瞬态),绝不冒充「能力缺失」——本适配器永不返回
// ErrCapabilityUnsupported(本地文件系统没有「端点类不支持」的形态)。
func (t *Transport) ProbeCapabilities(ctx context.Context, ep domainsync.EndpointSelector) (domainsync.EndpointCapabilities, error) {
	scoped, err := t.resolveScope(ctx, ep)
	if err != nil {
		return domainsync.EndpointCapabilities{}, err
	}
	defer scoped.close()
	if _, err := readDirNames(scoped.scopeFD); err != nil {
		return domainsync.EndpointCapabilities{}, err
	}
	return domainsync.FullCapabilities(), nil
}

// ---------------------------------------------------------------------------
// 枚举
// ---------------------------------------------------------------------------

// Scan 完整枚举 scope 文件树:只列常规文件(目录由路径隐含),符号链接
// 不跟随、不作为内容枚举,transport 暂存前缀不可见。逐文件读取计算内容
// 摘要——本端点类的枚举期判变代价。预算/深度/rel 总长超轴、或扫描窗内
// 条目消失,答案都是 Complete=false(fail closed:不完整扫描永远不是
// keep/删除判断的依据);不可读子树/硬读失败是错误上抛,不是部分答案。
func (t *Transport) Scan(ctx context.Context, ep domainsync.EndpointSelector) (domainsync.TreeScan, error) {
	scoped, err := t.resolveScope(ctx, ep)
	if err != nil {
		return domainsync.TreeScan{}, err
	}
	defer scoped.close()
	budget := t.maxScanEntries
	if budget <= 0 {
		budget = DefaultMaxScanEntries
	}
	out := []domainsync.FileEntry{}
	complete := true
	if err := t.walkScope(ctx, scoped.root, scoped.scopeFD, "", 1, &budget, &complete, &out); err != nil {
		if cerr := ctx.Err(); cerr != nil {
			return domainsync.TreeScan{}, cerr
		}
		return domainsync.TreeScan{}, err
	}
	sort.Slice(out, func(i, j int) bool { return out[i].Rel < out[j].Rel })
	return domainsync.TreeScan{
		ScanID:   "scan-" + ids.NewUID("fslocal-"),
		Entries:  out,
		Complete: complete,
	}, nil
}

// maxWalkDepth 是枚举深度上限(与 syncsftp 同值)。
const maxWalkDepth = 64

// walkScope 深度优先枚举一个已打开的目录。depth 是当前目录的层数
// (scope 根 = 1)。dirFD 归调用方拥有。
//
// 条目轴与 syncsftp 一致:每个判定为端点内容的条目(目录、常规文件、
// 符号链接、非常规文件)都递减预算——只数常规文件时巨量空目录/链接
// 风暴可无界展开。深度与 rel 总长超轴如实记不完整,不递归、不报错。
func (t *Transport) walkScope(ctx context.Context, root *rootAnchor, dirFD int, rel string, depth int, budget *int,
	complete *bool, out *[]domainsync.FileEntry,
) error {
	if err := ctx.Err(); err != nil {
		return err
	}
	entries, err := readDirNames(dirFD)
	if err != nil {
		return err
	}
	sort.Strings(entries)
	for _, name := range entries {
		if err := ctx.Err(); err != nil {
			return err
		}
		if name == "." || name == ".." {
			continue
		}
		// 暂存前缀:枚举面不可见 = 不是端点内容(与寻址面的拒绝互为
		// 对称的两个面)。
		if strings.HasPrefix(name, tempPrefix) {
			continue
		}
		childRel := name
		if rel != "" {
			childRel = rel + "/" + name
		}
		if len(childRel) > maxPathBytes || strings.Count(childRel, "/")+1 > maxPathSegments || len(name) > maxSegmentBytes {
			*complete = false
			continue
		}
		if depth+1 > maxWalkDepth {
			*complete = false
			continue
		}
		if *budget <= 0 {
			*complete = false
			return nil
		}
		*budget--
		st, err := statEntry(dirFD, name)
		if err != nil {
			if errors.Is(err, errAbsent) {
				// 扫描窗内被删除:该条目状态不可证 → 不完整。
				*complete = false
				continue
			}
			return fmt.Errorf("sync fslocal: observe %s: %w", childRel, err)
		}
		switch {
		case st.Mode&unix.S_IFMT == unix.S_IFLNK:
			// 符号链接不跟随、不作为内容枚举(与 fslocal 盘点纪律同);
			// 它是端点上真实占名的条目,已递减预算。
			continue
		case st.Mode&unix.S_IFMT == unix.S_IFDIR:
			childFD, err := root.openDirChild(dirFD, name)
			if err != nil {
				if errors.Is(err, errAbsent) {
					*complete = false
					continue
				}
				return err
			}
			err = t.walkScope(ctx, root, childFD, childRel, depth+1, budget, complete, out)
			_ = unix.Close(childFD)
			if err != nil {
				return err
			}
			// 子树因深度/rel 总长超轴被记为不完整时,继续枚举兄弟条目:
			// 已证条目照常返回,不完整只是 Complete=false(syncsftp 的部分
			// 答案语义同形)。预算耗尽由上面的 *budget<=0 分支在下一次迭代
			// 终止枚举。
		case st.Mode&unix.S_IFMT == unix.S_IFREG:
			digest, size, err := t.hashEntry(ctx, root, dirFD, name, childRel)
			if err != nil {
				if errors.Is(err, errAbsent) {
					*complete = false
					continue
				}
				return err
			}
			*out = append(*out, domainsync.FileEntry{
				Rel: childRel, Size: size,
				Version: versionToken(digest), Digest: digest,
			})
		default:
			// 非常规文件(设备/fifo/套接字):不是同步内容。
			continue
		}
	}
	return nil
}

// hashEntry 打开并摘要一个枚举条目。缺席(窗内消失)以 errAbsent 返回,
// 由调用面记为不完整;内容在读取期间变化是错误(无法证明枚举事实)。
func (t *Transport) hashEntry(ctx context.Context, root *rootAnchor, dirFD int, name, rel string) (string, int64, error) {
	fd, _, err := root.openLeaf(dirFD, name)
	if err != nil {
		return "", 0, err
	}
	defer func() { _ = unix.Close(fd) }()
	digest, size, _, err := hashFileStable(ctx, fd, rel)
	if err != nil {
		return "", 0, err
	}
	return digest, size, nil
}

// ---------------------------------------------------------------------------
// 读(稳定窗口)
// ---------------------------------------------------------------------------

// Read 打开源文件的稳定读窗口。两段读的结构:
//
//  1. 从打开的 inode 整读一遍,前后 fstat 指纹一致且字节数等于 stat size
//     → 内容摘要成立(Version/Digest 的唯一来源);
//  2. Seek 回起点,把同一个 fd 交给调用方;窗口在消费期逐块重算摘要,
//     EOF 时与 (1) 的摘要比对,不符即 ErrSourceUnstable。
//
// 因此交出的字节与 Version/Digest 是同一份内容级事实;mtime/size 只作
// 窗口稳定性的辅助证据,绝不单独充当版本。窗口 Close 幂等,EOF 自关闭
// 与引擎的 abandon 协议(NX-0471)可组合。
func (t *Transport) Read(ctx context.Context, ep domainsync.EndpointSelector, rel string) (domainsync.SourceContent, error) {
	scoped, err := t.resolveScope(ctx, ep)
	if err != nil {
		return domainsync.SourceContent{}, err
	}
	defer scoped.close()
	parent, name, err := scoped.resolveFile(rel)
	if err != nil {
		if errors.Is(err, errAbsent) {
			// 父目录缺席同样是源缺席(不是读故障)。
			return domainsync.SourceContent{}, domainsync.ErrSourceAbsent
		}
		return domainsync.SourceContent{}, err
	}
	defer func() { _ = unix.Close(parent) }()
	fd, _, err := scoped.root.openLeaf(parent, name)
	if err != nil {
		if errors.Is(err, errAbsent) {
			// typed 缺席划界:删除传播的源缺席探针只认这个词,其余读错误
			// (权限/IO)不是缺席证据(§8.2 末行)。
			return domainsync.SourceContent{}, domainsync.ErrSourceAbsent
		}
		return domainsync.SourceContent{}, err
	}
	digest, size, _, err := hashFileStable(ctx, fd, rel)
	if err != nil {
		_ = unix.Close(fd)
		return domainsync.SourceContent{}, err
	}
	if _, err := unix.Seek(fd, 0, io.SeekStart); err != nil {
		_ = unix.Close(fd)
		return domainsync.SourceContent{}, fmt.Errorf("sync fslocal: rewind read window: %w", err)
	}
	return domainsync.SourceContent{
		Version: versionToken(digest),
		Digest:  digest,
		Size:    size,
		Content: &fileWindow{fd: fd, hasher: sha256.New(), wantDigest: digest, wantSize: size},
	}, nil
}

// Probe 以轻量存在性观察回答源端 rel 是否仍是可映射的常规文件(naslo-
// 08ceh②;与 syncsftp 同一 typed 词形):Fstatat(AT_SYMLINK_NOFOLLOW)
// 零数据流、零打开——存在性提问绝不开读窗。三态:nil = 常规文件在场;
// ErrSourceAbsent = 可证缺席(路径或父目录缺席);其余错误 = 无法证明
// (链接/fifo/设备与不可达——绝不是缺席证据,消费面按 §8.2 末行处置)。
func (t *Transport) Probe(ctx context.Context, ep domainsync.EndpointSelector, rel string) error {
	scoped, err := t.resolveScope(ctx, ep)
	if err != nil {
		return err
	}
	defer scoped.close()
	parent, name, err := scoped.resolveFile(rel)
	if err != nil {
		if errors.Is(err, errAbsent) {
			// 父目录缺席同样是源缺席(与 Read 的缺席划界同形)。
			return domainsync.ErrSourceAbsent
		}
		return err
	}
	defer func() { _ = unix.Close(parent) }()
	var st unix.Stat_t
	if err := unix.Fstatat(parent, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		mapped := mapOpenErr(parent, "probe", name, err)
		if errors.Is(mapped, errAbsent) {
			return domainsync.ErrSourceAbsent
		}
		return mapped
	}
	switch st.Mode & unix.S_IFMT {
	case unix.S_IFREG:
		return nil
	case unix.S_IFLNK:
		// 链接不映射(与枚举面/寻址面同词汇):链接本体不是端点内容。
		return symlinkErr("probe", name)
	default:
		return errs.E(errs.CodeUnsupported,
			"sync fslocal: "+name+": not a regular file", "reason", "NON_REGULAR")
	}
}

// fileWindow 是一个已打开 inode 的读窗:逐块交付字节、累计摘要,EOF 时
// 校验整窗仍是 Read 钉扎的那份内容。Close 幂等关闭 fd。
type fileWindow struct {
	mu         sync.Mutex
	fd         int
	closed     bool
	hasher     hash.Hash
	read       int64
	wantDigest string
	wantSize   int64
}

func (w *fileWindow) Read(p []byte) (int, error) {
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.closed {
		return 0, io.EOF
	}
	if len(p) == 0 {
		return 0, nil
	}
	n, err := unix.Read(w.fd, p)
	if n > 0 {
		w.hasher.Write(p[:n])
		w.read += int64(n)
	}
	switch {
	case errors.Is(err, unix.EINTR):
		return n, nil
	case err != nil:
		return n, err
	case n > 0:
		return n, nil
	}
	// n == 0 且无错误:本地常规文件到达末尾。整窗摘要必须仍是钉扎的那份。
	got := hex.EncodeToString(w.hasher.Sum(nil))
	if got != w.wantDigest || w.read != w.wantSize {
		_ = w.closeLocked()
		return 0, fmt.Errorf("%w: source bytes changed after the read window was pinned", domainsync.ErrSourceUnstable)
	}
	_ = w.closeLocked()
	return 0, io.EOF
}

func (w *fileWindow) Close() error {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.closeLocked()
}

func (w *fileWindow) closeLocked() error {
	if w.closed {
		return nil
	}
	w.closed = true
	if w.fd < 0 {
		return nil
	}
	err := unix.Close(w.fd)
	w.fd = -1
	return err
}

// ---------------------------------------------------------------------------
// 写(围栏纪律;写后必观察)
// ---------------------------------------------------------------------------

// stageWindow 把源窗口写入 parentFD 下的同目录暂存文件(摘要随写计算),
// fsync 后返回 (暂存名, 摘要, 字节数, 暂存 fd)。任何失败都回收暂存物
// ——常规错误路径不把全尺寸副本留给端点盘面。返回的 fd 归调用方,调用
// 方在发布前关闭它(关闭失败即发布前失败)。
func stageWindow(ctx context.Context, parentFD int, src domainsync.SourceContent) (string, string, int64, int, error) {
	if src.Content == nil {
		return "", "", 0, -1, errs.E(errs.CodeSchemaInvalid, "sync fslocal: source window carries no content")
	}
	name := tempPrefix + ids.NewUID("stg-")
	fd, err := unix.Openat(parentFD, name,
		unix.O_WRONLY|unix.O_CREAT|unix.O_EXCL|unix.O_NOFOLLOW|unix.O_CLOEXEC, filePerm)
	if err != nil {
		return "", "", 0, -1, mapOpenErr(parentFD, "create staging file", name, err)
	}
	cleanup := func(cause error) (string, string, int64, int, error) {
		_ = unix.Close(fd)
		_ = unix.Unlinkat(parentFD, name, 0)
		return "", "", 0, -1, cause
	}
	h := sha256.New()
	buf := make([]byte, 128*1024)
	var count int64
	zeroReads := 0
	for {
		if err := ctx.Err(); err != nil {
			return cleanup(err)
		}
		n, rerr := src.Content.Read(buf)
		if n > 0 {
			zeroReads = 0
			if werr := writeAllFD(fd, buf[:n]); werr != nil {
				return cleanup(fmt.Errorf("sync fslocal: stage window: %w", werr))
			}
			h.Write(buf[:n])
			count += int64(n)
		} else if rerr == nil {
			// 源窗口在非 EOF 处持续空读:不前进的窗口必须拒绝,绝不无界
			// 自旋(syncsftp 的 0 字节 DATA 纪律同族)。
			zeroReads++
			if zeroReads > 4 {
				return cleanup(fmt.Errorf("%w: the source window made no progress", domainsync.ErrSourceUnstable))
			}
		}
		if errors.Is(rerr, io.EOF) {
			break
		}
		if rerr != nil {
			return cleanup(rerr)
		}
	}
	if err := unix.Fsync(fd); err != nil {
		return cleanup(fmt.Errorf("sync fslocal: fsync staging file: %w", err))
	}
	var st unix.Stat_t
	if err := unix.Fstat(fd, &st); err != nil {
		return cleanup(fmt.Errorf("sync fslocal: fstat staging file: %w", err))
	}
	if st.Size != count {
		return cleanup(errs.E(errs.CodeInternal,
			fmt.Sprintf("sync fslocal: staging file holds %d bytes, wrote %d", st.Size, count)))
	}
	return name, hex.EncodeToString(h.Sum(nil)), count, fd, nil
}

// publishNoReplace 把暂存名原子发布到最终名,no-replace 由
// RENAME_NOREPLACE 原语背书(目的地在暂存之后被并发创建时内核确定性拒绝
// ——绝不替换;§8.2「不自动覆盖」)。文件系统不支持该标志时 typed
// UNSUPPORTED(fail closed,绝不回落 stat+rename 的非原子形状)。
func publishNoReplace(parentFD int, staging, name string) error {
	err := unix.Renameat2(parentFD, staging, parentFD, name, unix.RENAME_NOREPLACE)
	if err == nil {
		return nil
	}
	switch {
	case errors.Is(err, unix.EEXIST), errors.Is(err, unix.EISDIR),
		errors.Is(err, unix.ENOTDIR), errors.Is(err, unix.ENOTEMPTY):
		return domainsync.ErrDestinationOccupied
	case errors.Is(err, unix.ENOSYS), errors.Is(err, unix.EINVAL), errors.Is(err, unix.EOPNOTSUPP):
		return errs.E(errs.CodeUnsupported,
			"sync fslocal: the destination filesystem does not support RENAME_NOREPLACE; a no-replace publish cannot be proven",
			"reason", "RENAME_NOREPLACE_UNSUPPORTED")
	}
	return fmt.Errorf("sync fslocal: publish no-replace: %w", err)
}

// observePublished 是发布后的写后必观察:最终名的对象必须仍是本次写入的
// 那个 inode(dev+ino 与暂存 fd 一致)、尺寸等于写入字节数、且仍在端点
// device 上。观察不符是 OBSERVATION_STALE(结果不明,绝不冒充成功)。
func observePublished(root *rootAnchor, parentFD int, name string, staged unix.Stat_t, count int64,
	digest string, out *domainsync.DestWriteResult,
) error {
	var st unix.Stat_t
	if err := unix.Fstatat(parentFD, name, &st, unix.AT_SYMLINK_NOFOLLOW); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return errs.E(errs.CodeObservationStale,
				"sync fslocal: published object is absent at re-read", "name", name)
		}
		return fmt.Errorf("sync fslocal: observe published object: %w", err)
	}
	if st.Mode&unix.S_IFMT != unix.S_IFREG || st.Dev != staged.Dev || st.Ino != staged.Ino || st.Size != count {
		return errs.E(errs.CodeObservationStale,
			"sync fslocal: the name does not resolve to the object this write installed",
			"name", name, "expectedSize", fmt.Sprint(count), "observedSize", fmt.Sprint(st.Size))
	}
	if st.Dev != root.dev {
		return errs.E(errs.CodeObservationStale,
			"sync fslocal: the published object sits outside the endpoint device", "name", name)
	}
	out.Version = versionToken(digest)
	out.Digest = digest
	return nil
}

// statxBtimeFd 读 fd 钉住对象的 statx 诞生时间纳秒;不报 STATX_BTIME 的
// 文件系统/内核回 0(naslo-6tbiy,与 helper/files 的 btime 半边同语义)。
func statxBtimeFd(fd int) (int64, bool) {
	var sx unix.Statx_t
	if err := unix.Statx(fd, "", unix.AT_EMPTY_PATH, unix.STATX_BTIME, &sx); err != nil {
		return statxBtimeViaProcFd(fd)
	}
	if sx.Mask&unix.STATX_BTIME == 0 {
		return statxBtimeViaProcFd(fd)
	}
	return int64(sx.Btime.Sec)*1_000_000_000 + int64(sx.Btime.Nsec), true
}

// statxBtimeViaProcFd 经 /proc/self/fd 路径形态 statx 同一对象(naslo-6tbiy):
// AT_EMPTY_PATH 在部分环境不交付 btime 而 path 形态交付;读的仍是 fd 钉住
// 的对象,无二次解析窗。
func statxBtimeViaProcFd(fd int) (int64, bool) {
	var sx unix.Statx_t
	if err := unix.Statx(unix.AT_FDCWD, fmt.Sprintf("/proc/self/fd/%d", fd), 0, unix.STATX_BTIME, &sx); err != nil {
		return 0, false
	}
	if sx.Mask&unix.STATX_BTIME == 0 {
		return 0, false
	}
	return int64(sx.Btime.Sec)*1_000_000_000 + int64(sx.Btime.Nsec), true
}

// WriteNoReplace 创建 rel:同目录暂存 → fsync → RENAME_NOREPLACE 发布 →
// 目录 fsync → 写后观察。已存在目标是 ErrDestinationOccupied(目标字节
// 原样保留,绝不替换);暂存在分类后被回收。
func (t *Transport) WriteNoReplace(ctx context.Context, ep domainsync.EndpointSelector, rel string,
	src domainsync.SourceContent,
) (domainsync.DestWriteResult, error) {
	scoped, err := t.resolveScope(ctx, ep)
	if err != nil {
		return domainsync.DestWriteResult{}, err
	}
	defer scoped.close()
	parent, name, err := scoped.ensureFile(rel)
	if err != nil {
		return domainsync.DestWriteResult{}, err
	}
	defer func() { _ = unix.Close(parent) }()

	staging, digest, count, tmpFD, err := stageWindow(ctx, parent, src)
	if err != nil {
		return domainsync.DestWriteResult{}, err
	}
	var staged unix.Stat_t
	if err := unix.Fstat(tmpFD, &staged); err != nil {
		_ = unix.Close(tmpFD)
		_ = unix.Unlinkat(parent, staging, 0)
		return domainsync.DestWriteResult{}, fmt.Errorf("sync fslocal: fstat staging file: %w", err)
	}
	if err := unix.Close(tmpFD); err != nil {
		_ = unix.Unlinkat(parent, staging, 0)
		return domainsync.DestWriteResult{}, fmt.Errorf("sync fslocal: close staging file: %w", err)
	}
	if err := publishNoReplace(parent, staging, name); err != nil {
		_ = unix.Unlinkat(parent, staging, 0)
		return domainsync.DestWriteResult{}, err
	}
	if err := unix.Fsync(parent); err != nil {
		return domainsync.DestWriteResult{}, errs.E(errs.CodeObservationStale,
			"sync fslocal: the publish landed but the directory durability is unproven", "name", name)
	}
	var out domainsync.DestWriteResult
	if err := observePublished(scoped.root, parent, name, staged, count, digest, &out); err != nil {
		return domainsync.DestWriteResult{}, err
	}
	return out, nil
}

// WriteConditionalReplace 仅在目的端内容仍显示 expectedVersion 时替换:
// 围栏(重读目的端全量摘要 = expectedVersion)→ 暂存 → fsync → 原子
// rename 覆盖 → 目录 fsync → 写后观察。漂移(含目的端在围栏处缺席)是
// ErrDestinationChanged,且围栏先于任何暂存与建目录动作——漂移路径对
// 目的端零写入。
func (t *Transport) WriteConditionalReplace(ctx context.Context, ep domainsync.EndpointSelector, rel, expectedVersion string,
	src domainsync.SourceContent,
) (domainsync.DestWriteResult, error) {
	scoped, err := t.resolveScope(ctx, ep)
	if err != nil {
		return domainsync.DestWriteResult{}, err
	}
	defer scoped.close()
	parent, name, err := scoped.resolveFile(rel)
	if err != nil {
		if errors.Is(err, errAbsent) {
			// 父目录缺席 = 目的端对象缺席:冻结版本已漂移。
			return domainsync.DestWriteResult{}, domainsync.ErrDestinationChanged
		}
		return domainsync.DestWriteResult{}, err
	}
	defer func() { _ = unix.Close(parent) }()

	expect := digestOfToken(expectedVersion)
	if expect == "" {
		return domainsync.DestWriteResult{}, domainsync.ErrDestinationChanged
	}
	current, err := currentDigest(ctx, scoped.root, parent, name)
	switch {
	case errors.Is(err, errAbsent):
		return domainsync.DestWriteResult{}, domainsync.ErrDestinationChanged
	case err != nil:
		if errors.Is(err, domainsync.ErrSourceUnstable) {
			// 目的端在围栏读取期间被改写:期望版本不再可证 → 漂移。
			return domainsync.DestWriteResult{}, domainsync.ErrDestinationChanged
		}
		return domainsync.DestWriteResult{}, err
	case current != expect:
		return domainsync.DestWriteResult{}, domainsync.ErrDestinationChanged
	}

	staging, digest, count, tmpFD, err := stageWindow(ctx, parent, src)
	if err != nil {
		return domainsync.DestWriteResult{}, err
	}
	var staged unix.Stat_t
	if err := unix.Fstat(tmpFD, &staged); err != nil {
		_ = unix.Close(tmpFD)
		_ = unix.Unlinkat(parent, staging, 0)
		return domainsync.DestWriteResult{}, fmt.Errorf("sync fslocal: fstat staging file: %w", err)
	}
	if err := unix.Close(tmpFD); err != nil {
		_ = unix.Unlinkat(parent, staging, 0)
		return domainsync.DestWriteResult{}, fmt.Errorf("sync fslocal: close staging file: %w", err)
	}
	// 原子覆盖(rename 语义;本动词有意替换围栏钉扎的对象)。
	if err := unix.Renameat2(parent, staging, parent, name, 0); err != nil {
		_ = unix.Unlinkat(parent, staging, 0)
		return domainsync.DestWriteResult{}, fmt.Errorf("sync fslocal: publish replacement: %w", err)
	}
	if err := unix.Fsync(parent); err != nil {
		return domainsync.DestWriteResult{}, errs.E(errs.CodeObservationStale,
			"sync fslocal: the replacement landed but the directory durability is unproven", "name", name)
	}
	var out domainsync.DestWriteResult
	if err := observePublished(scoped.root, parent, name, staged, count, digest, &out); err != nil {
		return domainsync.DestWriteResult{}, err
	}
	return out, nil
}

// currentDigest 打开并摘要父目录 fd 下的一个常规文件(寻址面围栏)。
// 缺席以 errAbsent 返回;符号链接/非常规对象是 typed 拒绝(绝不把解引用
// 的内容冒充目的端观察);读取期间内容变化是 ErrSourceUnstable。
func currentDigest(ctx context.Context, root *rootAnchor, parentFD int, name string) (string, error) {
	fd, _, err := root.openLeaf(parentFD, name)
	if err != nil {
		return "", err
	}
	defer func() { _ = unix.Close(fd) }()
	digest, _, _, err := hashFileStable(ctx, fd, name)
	if err != nil {
		return "", err
	}
	return digest, nil
}

// ---------------------------------------------------------------------------
// 验证与条件删除
// ---------------------------------------------------------------------------

// Verify 为 VERIFYING 阶段重读目的端文件:重读全量内容摘要(写后必观察
// 的复检面)。缺失是 ErrDestinationMissing;读取期间对象变化按
// OBSERVATION_STALE 结算(观察不成立,绝不冒充内容证据)。
func (t *Transport) Verify(ctx context.Context, ep domainsync.EndpointSelector, rel string) (domainsync.ObservedFile, error) {
	scoped, err := t.resolveScope(ctx, ep)
	if err != nil {
		return domainsync.ObservedFile{}, err
	}
	defer scoped.close()
	parent, name, err := scoped.resolveFile(rel)
	if err != nil {
		if errors.Is(err, errAbsent) {
			return domainsync.ObservedFile{}, domainsync.ErrDestinationMissing
		}
		return domainsync.ObservedFile{}, err
	}
	defer func() { _ = unix.Close(parent) }()
	fd, _, err := scoped.root.openLeaf(parent, name)
	if err != nil {
		if errors.Is(err, errAbsent) {
			return domainsync.ObservedFile{}, domainsync.ErrDestinationMissing
		}
		return domainsync.ObservedFile{}, err
	}
	defer func() { _ = unix.Close(fd) }()
	digest, size, _, err := hashFileStable(ctx, fd, rel)
	if err != nil {
		if errors.Is(err, domainsync.ErrSourceUnstable) {
			return domainsync.ObservedFile{}, errs.E(errs.CodeObservationStale,
				"sync fslocal: size or content changed during verify", "rel", rel)
		}
		return domainsync.ObservedFile{}, err
	}
	return domainsync.ObservedFile{Version: versionToken(digest), Digest: digest, Size: size}, nil
}

// DeleteConditional 仅在目的端内容仍显示 expectedVersion 时删除 rel:
// 围栏(重读内容摘要)→ unlinkat → 目录 fsync。漂移是
// ErrDestinationChanged(零删除);对象在围栏处缺席是
// ErrDestinationMissing(冻结事实已漂移,绝不是成功删除)。
func (t *Transport) DeleteConditional(ctx context.Context, ep domainsync.EndpointSelector, rel, expectedVersion string) error {
	scoped, err := t.resolveScope(ctx, ep)
	if err != nil {
		return err
	}
	defer scoped.close()
	parent, name, err := scoped.resolveFile(rel)
	if err != nil {
		if errors.Is(err, errAbsent) {
			return domainsync.ErrDestinationMissing
		}
		return err
	}
	defer func() { _ = unix.Close(parent) }()

	expect := digestOfToken(expectedVersion)
	if expect == "" {
		return domainsync.ErrDestinationChanged
	}
	current, err := currentDigest(ctx, scoped.root, parent, name)
	switch {
	case errors.Is(err, errAbsent):
		return domainsync.ErrDestinationMissing
	case err != nil:
		if errors.Is(err, domainsync.ErrSourceUnstable) {
			return domainsync.ErrDestinationChanged
		}
		return err
	case current != expect:
		return domainsync.ErrDestinationChanged
	}
	if err := unix.Unlinkat(parent, name, 0); err != nil {
		if errors.Is(err, unix.ENOENT) {
			return domainsync.ErrDestinationMissing
		}
		return fmt.Errorf("sync fslocal: conditional delete: %w", err)
	}
	if err := unix.Fsync(parent); err != nil {
		return errs.E(errs.CodeObservationStale,
			"sync fslocal: the delete landed but the directory durability is unproven", "rel", rel)
	}
	return nil
}
