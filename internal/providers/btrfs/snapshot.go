package btrfs

// snapshot.go — 快照观察面与效应动词(naslo-d3z.9):subvolume list -s /
// subvolume show 的解析、SnapshotBackend(storage 域快照引擎窄缝的实现
// 体)与 SnapshotCreate 效应。词形钉死出处见 commands_snapshot.go 文件
// 头与本包 testdata/btrfs-snapshot-*.txt(纪律 9:实机词形,不凭文档)。
//
// 三态折叠(与 effects.go 同规):
//   - 非零退出 = DEPENDENCY_BLOCKED(stderr 首行逐字;实机拒绝形态
//     「Not a Btrfs subvolume」「Could not open」等 testdata 在案);
//   - exec 层错误(EXEC_CLASS_UNREGISTERED/EXEC_UNCERTAIN)typed 原样
//     上抛,由调用方按可用性/结局不明分诊,本面绝不折叠;
//   - 创建的读回认账在 storage 域引擎(重列 + show 只读旗标复核),
//     本面只提供事实,不冒充结算。

import (
	"context"
	"fmt"
	"strconv"
	"strings"
	"time"

	storage "naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/executil"
)

// SubvolumeSnapshot 是 subvolume list -s 的一行(快照子卷的原生事实)。
// CreatedAt 解析自 otime 列——实机双源钉死:otime 是「YYYY-MM-DD
// HH:MM:SS」的节点本地墙钟,不带时区词(Arch v7.1 容器 TZ=UTC 与
// Debian v6.14 节点 TZ=+0800 同一词形、各自本地时刻;VM 腿 2026-10-08
// 逐字在案)。按进程本地时区读入(nasd 进程的时区=节点时区,时刻即
// 真实)再归一 UTC;解析不到 = 零值,事实缺席不伪造时间。Path 是相对
// 查询挂载根的树内路径。
type SubvolumeSnapshot struct {
	ID        int
	CreatedAt time.Time
	Path      string
}

// SnapshotListReport 是一份快照行报告:行集 + 形态异常行计数(照 zfs
// ParseDatasetList 的 DatasetListReport 形状)。MalformedN>0 = 输出对
// 承诺形状的行解不完整:行集只是「解出来的部分」的事实,空集绝不是
// 「无快照」——消费方 fail-closed(naslo-i5vt;对照 mdstat
// FormatDrift「不认识的形状答 UNKNOWN 不答空集」)。
type SnapshotListReport struct {
	Rows       []SubvolumeSnapshot
	MalformedN int
}

// ParseSubvolumeListSnaps 解析「btrfs subvolume list -s <path>」全文:
// 「ID 256 gen 9 cgen 9 top level 5 otime 2026-10-07 17:09:00 path
// snapshot/snap-001」。空集 rc=0 空输出 = 空 Rows(合法空历史,不是
// 失败;实机形态 testdata/btrfs-subvol-list-snaps.txt)。otime 两 token
// 词形逐字钉死,本地时区读入(见上)。声称快照行词形(fields[0]=="ID")
// 而解不出承诺形状的行(ID 非整数/缺 path 段)计入 MalformedN,绝不
// 伪造条目、绝不静默丢弃(naslo-i5vt:省略行会让「无快照」假绿);与
// 快照行词形无关的散文/噪声行照旧跳过,不计 malformed。
func ParseSubvolumeListSnaps(raw string) SnapshotListReport {
	rep := SnapshotListReport{}
	for _, line := range strings.Split(raw, "\n") {
		fields := strings.Fields(strings.TrimSpace(line))
		if len(fields) == 0 || fields[0] != "ID" {
			continue
		}
		sv, err := parseSnapRow(fields)
		if err != nil {
			rep.MalformedN++
			continue
		}
		rep.Rows = append(rep.Rows, sv)
	}
	return rep
}

// parseSnapRow 解析一条 ID 行的字段段(承诺形状:ID <int> … path <非空
// 尾段>;ID 解析错误不再静默折 0——naslo-i5vt)。
func parseSnapRow(fields []string) (SubvolumeSnapshot, error) {
	var sv SubvolumeSnapshot
	if len(fields) < 4 {
		return sv, fmt.Errorf("ID row carries fewer than 4 fields")
	}
	id, err := strconv.Atoi(fields[1])
	if err != nil {
		return sv, fmt.Errorf("ID %q does not parse as an integer", fields[1])
	}
	sv.ID = id
	i := 2
	for i < len(fields) {
		switch fields[i] {
		case "otime":
			// otime 2026-10-07 17:09:00(两 token 词形;节点本地墙钟)
			if i+2 < len(fields) {
				if t, err := time.ParseInLocation("2006-01-02 15:04:05",
					fields[i+1]+" "+fields[i+2], time.Local); err == nil {
					sv.CreatedAt = t.UTC()
				}
			}
			i += 3
		case "path":
			sv.Path = strings.Join(fields[i+1:], " ")
			i = len(fields)
		default:
			i++
		}
	}
	if sv.Path == "" {
		return sv, fmt.Errorf("ID row carries no path segment")
	}
	return sv, nil
}

// SubvolumeShow 是 subvolume show 的探测投影(rc=0 才有;探测量子:
// 是否 subvolume + 只读旗标)。
type SubvolumeShow struct {
	ReadOnly bool
}

// ParseSubvolumeShow 解析 show 全文的 Flags 行(实机词形:「Flags:
// -」= 可写;「Flags: readonly」= 只读;testdata/btrfs-subvol-show.txt)。
func ParseSubvolumeShow(raw string) SubvolumeShow {
	for _, line := range strings.Split(raw, "\n") {
		trimmed := strings.TrimSpace(line)
		key, val, ok := strings.Cut(trimmed, ":")
		if !ok || strings.TrimSpace(key) != "Flags" {
			continue
		}
		return SubvolumeShow{ReadOnly: strings.TrimSpace(val) == "readonly"}
	}
	return SubvolumeShow{}
}

// SubvolShow 实现 show 观察腿。rc!=0 不是观察失败而是可观察裁决
// (「Not a Btrfs subvolume」「not a btrfs filesystem」testdata 在案):
// 返回 (stdout, rc, nil),由 SnapshotBackend 译成 Exists=false 的探测
// 量子;exec 层错误(EXEC_CLASS_UNREGISTERED 等)typed 原样上抛。
func (ExecObserver) SubvolShow(ctx context.Context, path string) (string, int, error) {
	res, err := executil.Run(ctx, ClassSubvolShow, []string{"subvolume", "show", path}, nil)
	if err != nil {
		return "", 0, err
	}
	return string(res.Stdout), res.ExitCode, nil
}

// SubvolSnapshotList 实现 list -s 观察腿(非零退出 = typed
// OBSERVATION_STALE,与既有观察族同规)。
func (ExecObserver) SubvolSnapshotList(ctx context.Context, path string) (string, error) {
	res, err := executil.Run(ctx, ClassSubvolListSnaps, []string{"subvolume", "list", "-s", path}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassSubvolListSnaps, res)
}

// SnapshotCreate 是快照创建效应(subvolume snapshot -r <src> <dst>)。
// 三态:非零退出 = DEPENDENCY_BLOCKED(stderr 首行逐字,确定性约束
// 拒绝不重试);exec 层错误(EXEC_UNCERTAIN 等)原样上抛(创建中被
// 杀的结局不可自证,先重列,纪律 4/6);exit 0 只是世界已动的事实,
// 结算由调用方读回(重列+只读旗标复核)承担。
func SnapshotCreate(ctx context.Context, run cmdRunner, src, dst string) error {
	args := []string{"subvolume", "snapshot", "-r", src, dst}
	res, err := run(ctx, ClassSubvolSnapshot, args)
	if err != nil {
		return err
	}
	if res.ExitCode != 0 {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("btrfs: %s exited %d: %s", ClassSubvolSnapshot, res.ExitCode, firstLine(res.Stderr, res.Stdout)),
			"class", ClassSubvolSnapshot)
	}
	return nil
}

// SnapshotBackend 实现 storage.SpaceSnapshotBackend(快照引擎的命令缝;
// storage 域永不 import 本包,适配在装配层注入——与 effects.go 消费
// storage 词表的反向通道互补,两侧都是域 ↔ Provider 的既定方向)。
// 全部依赖构造期注入,测试替身可换。
type SnapshotBackend struct {
	show   func(ctx context.Context, path string) (string, int, error)
	list   func(ctx context.Context, path string) (string, error)
	create func(ctx context.Context, src, dst string) error
}

// NewSnapshotBackend 装配生产快照命令缝(executil 命令类;类缺席时
// exec 层 typed EXEC_CLASS_UNREGISTERED 原样上抛,引擎按可用性缺席
// 分诊,不冒充可观察裁决)。
func NewSnapshotBackend() *SnapshotBackend {
	return &SnapshotBackend{
		show:   ExecObserver{}.SubvolShow,
		list:   ExecObserver{}.SubvolSnapshotList,
		create: func(ctx context.Context, src, dst string) error { return SnapshotCreate(ctx, execRun, src, dst) },
	}
}

// Show 实现 storage.SpaceSnapshotBackend:rc=0 → (Exists:true,
// ReadOnly:flags);rc!=0 → 可观察裁决 (Exists:false)(「Not a Btrfs
// subvolume」「not a btrfs filesystem」,testdata 在案);exec 层错误
// 原样上抛。
func (b SnapshotBackend) Show(ctx context.Context, path string) (storage.SnapshotSubvolumeInfo, error) {
	raw, rc, err := b.show(ctx, path)
	if err != nil {
		return storage.SnapshotSubvolumeInfo{}, err
	}
	if rc != 0 {
		return storage.SnapshotSubvolumeInfo{Exists: false}, nil
	}
	return storage.SnapshotSubvolumeInfo{Exists: true, ReadOnly: ParseSubvolumeShow(raw).ReadOnly}, nil
}

// ListSnapshotSubvolumes 实现 storage.SpaceSnapshotBackend:后端原生
// 快照子卷全集(不做命名空间过滤——命名空间语义归域;空集 = 空
// slice)。词形漂移的行集折 typed 观察不完整(OBSERVATION_STALE):
// 「没解出来的部分」不是「无快照」的事实,fail-closed(naslo-i5vt;
// 照 zfs datasetFenceReport 的 MalformedN 折叠形状)。
func (b SnapshotBackend) ListSnapshotSubvolumes(ctx context.Context, path string) ([]storage.SnapshotSubvolume, error) {
	raw, err := b.list(ctx, path)
	if err != nil {
		return nil, err
	}
	rep := ParseSubvolumeListSnaps(raw)
	if rep.MalformedN > 0 {
		return nil, errs.E(errs.CodeObservationStale,
			fmt.Sprintf("btrfs: snapshot list of %s carries %d malformed line(s); the history cannot be read as complete",
				path, rep.MalformedN))
	}
	out := make([]storage.SnapshotSubvolume, 0, len(rep.Rows))
	for _, s := range rep.Rows {
		name := s.Path
		if i := strings.LastIndexByte(name, '/'); i >= 0 {
			name = name[i+1:]
		}
		out = append(out, storage.SnapshotSubvolume{Name: name, CreatedAt: s.CreatedAt, RelPath: s.Path})
	}
	return out, nil
}

// CreateSnapshotSubvolume 实现 storage.SpaceSnapshotBackend(三态折叠
// 在 SnapshotCreate)。
func (b SnapshotBackend) CreateSnapshotSubvolume(ctx context.Context, src, dst string) error {
	return b.create(ctx, src, dst)
}
