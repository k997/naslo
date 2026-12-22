package zfs

// 观察面:zpool/zfs 只读报告类的原始读出(命令类在 commands.go;解析在
// facts.go——原始渲染与本包之间零加工,解析纪律单点归 facts.go)。

import (
	"context"
	"fmt"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

// Observer 是只读读端口(生产经命令类;测试注入 golden 原始渲染)。方法
// 返回 RAW stdout,不含任何解析。
type Observer interface {
	// PoolStatusJSON 是 zpool status -j --json-int <pool> 的原始渲染。
	PoolStatusJSON(ctx context.Context, pool string) (string, error)
	// PoolPropertyValue 是 zpool get -H -p -o value <prop> <pool> 的原始
	// 单值渲染(词表外属性 = 词形拒绝)。
	PoolPropertyValue(ctx context.Context, pool, property string) (string, error)
	// PoolListRaw 是 zpool list -H -p -o name,guid,size,free 的原始渲染
	// (诚实空集 = rc 0 + "no pools available" 词面,不是空渲染——实机
	// 2.3.9 逐字,VM 轮 leg1;testdata/zpool-list-empty.txt。zpool import
	// 无池同形:"no pools available to import"。空集判定不得只看渲染是否
	// 为空串)。
	PoolListRaw(ctx context.Context) (string, error)
	// DatasetPropertyValue 是 zfs get -H -p -o value <prop> <target> 的
	// 原始单值渲染(目标可为数据集或 ds@snap)。
	DatasetPropertyValue(ctx context.Context, target, property string) (string, error)
	// DatasetListRaw 是 zfs list -H -p -r -o name,mounted,canmount,
	// mountpoint <pool> 的原始渲染(fence 复核的消费面)。
	DatasetListRaw(ctx context.Context, pool string) (string, error)
	// SnapshotListRaw 是 zfs list -H -p -t snapshot -o name,guid,creation
	// <target> 的原始渲染。
	SnapshotListRaw(ctx context.Context, target string) (string, error)
}

// ExecObserver 是经 executil 命令类的生产 Observer。
type ExecObserver struct{}

// PoolStatusJSON 实现 Observer。
func (ExecObserver) PoolStatusJSON(ctx context.Context, pool string) (string, error) {
	res, err := executil.Run(ctx, ClassPoolStatus, []string{"status", "-j", "--json-int", pool}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassPoolStatus, res)
}

// PoolPropertyValue 实现 Observer。
func (ExecObserver) PoolPropertyValue(ctx context.Context, pool, property string) (string, error) {
	res, err := executil.Run(ctx, ClassPoolGet,
		[]string{"get", "-H", "-p", "-o", "value", property, pool}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassPoolGet, res)
}

// PoolListRaw 实现 Observer。
func (ExecObserver) PoolListRaw(ctx context.Context) (string, error) {
	res, err := executil.Run(ctx, ClassPoolList,
		[]string{"list", "-H", "-p", "-o", "name,guid,size,free"}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassPoolList, res)
}

// DatasetPropertyValue 实现 Observer。
func (ExecObserver) DatasetPropertyValue(ctx context.Context, target, property string) (string, error) {
	res, err := executil.Run(ctx, ClassDatasetGet,
		[]string{"get", "-H", "-p", "-o", "value", property, target}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassDatasetGet, res)
}

// DatasetListRaw 实现 Observer。
func (ExecObserver) DatasetListRaw(ctx context.Context, pool string) (string, error) {
	res, err := executil.Run(ctx, ClassDatasetList,
		[]string{"list", "-H", "-p", "-r", "-o", "name,mounted,canmount,mountpoint", pool}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassDatasetList, res)
}

// SnapshotListRaw 实现 Observer。
func (ExecObserver) SnapshotListRaw(ctx context.Context, target string) (string, error) {
	res, err := executil.Run(ctx, ClassSnapshotList,
		[]string{"list", "-H", "-p", "-t", "snapshot", "-o", "name,guid,creation", target}, nil)
	if err != nil {
		return "", err
	}
	return checkedStdout(ClassSnapshotList, res)
}

// checkedStdout 把非零退出归类为 typed OBSERVATION_STALE(带 stderr 首行;
// zpool/zfs 对名字不存在/权限不足各有一族诊断,退出码只做成败分诊——
// 「池不存在」的 gone 复核消费非零退出,不经此口)。
func checkedStdout(class string, res executil.Result) (string, error) {
	if res.ExitCode != 0 {
		msg := strings.TrimSpace(string(res.Stderr))
		if i := strings.IndexByte(msg, '\n'); i >= 0 {
			msg = msg[:i]
		}
		const max = 256
		if len(msg) > max {
			msg = msg[:max]
		}
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("zfs: %s exited %d: %s", class, res.ExitCode, msg))
	}
	return string(res.Stdout), nil
}

// propertyValue 读一帧 -H -p -o value 渲染:首行 trim 即值;多行/空渲染
// 如实拒绝(zpool/zfs 的该形态是单行)。
func propertyValue(raw string) (string, error) {
	lines := strings.Split(strings.TrimSpace(raw), "\n")
	if len(lines) != 1 || strings.TrimSpace(lines[0]) == "" {
		return "", errs.E(errs.CodeObservationStale,
			fmt.Sprintf("zfs: property read expected exactly one value line, got %d lines", len(lines)))
	}
	return strings.TrimSpace(lines[0]), nil
}
