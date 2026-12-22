package instance

// 实例协调面(naslo-lim.3;architecture.md §4.3「修改与冲突方案」):
// 同一实例内的 NAS 配置写入、binding 启停/删除和实例 cleanup 串行,
// 不同 Feature 的入口不能绕过这份协调。
//
// 形状:进程内单例 Coordinator(装配注入一份),两张同键(instance UID)
// 状态:实例互斥、共同配置版本(configversion.go)。资源占用记账面
// 曾挂在第三张表上,零生产调用方,已删除(naslo-1w1f)——跨实例资源
// 冲突判定按架构由各 Provider 实际观察承担,登记的占用不是观察。
//
// 选型(per-instance keying):与 internal/providers/smb sync.go 的
// accountLocks(per-account 互斥)同形——按需创建、永不删除;实例数有
// 界(上界 = provider_instances 行数),锁表无泄漏面。临界区必须覆盖
// §4.3 局部流程全程(读→备→重验→执行→再观察),其中后端写入与写后
// 观察发生在任何 DB 事务之外,所以互斥用显式进程内锁,不借用 sqlite 写
// 事务的串行化(BEGIN IMMEDIATE 只串行化库行,串不住真实后端动作)。
// 诚实边界:这是单 nasd 进程内的协调;多进程部署的实例级互斥不在本面。

import (
	"context"
	"fmt"
	"strings"
	"sync"

	"naslo/internal/errs"
)

// Coordinator 是实例协调面:同一实例的全部入口(binding 写入、启停、
// cleanup、观察发布)共用它。锁按需创建、永不删除(accountLocks
// 形态,见上)。
type Coordinator struct {
	mu    sync.Mutex
	locks map[string]*sync.Mutex // instance UID → 实例互斥
	cfgs  map[string]configState // instance UID → 共同配置版本
	// ledger 是共同配置版本纪元的持久化底线(见 configversion.go)。
	// nil = 仅进程内(重启归 1 的诚实旧形状)。
	ledger EpochLedger
}

// configState 是共同配置版本的进程内状态(见 configversion.go)。
type configState struct {
	version ConfigVersion
}

// NewCoordinator 铸生产协调面(纪元仅进程内;持久底线见
// NewCoordinatorWithLedger)。
func NewCoordinator() *Coordinator {
	return &Coordinator{
		locks: map[string]*sync.Mutex{},
		cfgs:  map[string]configState{},
	}
}

// NewCoordinatorWithLedger 铸带持久纪元底线的协调面(naslo-tper):启动
// 时把持久 (指纹, 纪元) 载入进程内状态——重启后纪元从上次落账处续起,
// 绝不归 1,同指纹折叠跨重启成立。装载失败即装配失败(typed 上抛,fail
// -closed:不带一份读不到底线的持久账本上线,也不静默降级成进程内)。
func NewCoordinatorWithLedger(ctx context.Context, ledger EpochLedger) (*Coordinator, error) {
	if ledger == nil {
		return NewCoordinator(), nil
	}
	loaded, err := ledger.LoadInstanceConfigVersions(ctx)
	if err != nil {
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("instance: the durable config version floor could not be loaded; assembly refuses to start with an unreadable epoch ledger: %v", err))
	}
	cfgs := make(map[string]configState, len(loaded))
	for uid, v := range loaded {
		if err := validInstanceUID(uid); err != nil {
			return nil, err
		}
		if v.Epoch == 0 || strings.TrimSpace(v.Fingerprint) == "" {
			return nil, errs.E(errs.CodeInternal,
				fmt.Sprintf("instance: the durable config version row for %s is not a settled publication (epoch %d, fingerprint %q)", uid, v.Epoch, v.Fingerprint))
		}
		cfgs[uid] = configState{version: v}
	}
	return &Coordinator{locks: map[string]*sync.Mutex{}, cfgs: cfgs, ledger: ledger}, nil
}

// validInstanceUID 钉协调键形状:必须是 registry 铸的稳定实例 ID。判定
// 与登记面/授权面共用同一 ValidUID(走样 = 互斥静默分裂,typed 拒绝不猜)。
func validInstanceUID(uid string) error {
	return ValidUID(uid)
}

// Lock 取实例互斥。返回的 unlock 必须被调用(通常 defer);同一实例的
// 写入/启停/cleanup 临界区全程持锁(§4.3),不同实例互不阻塞。
func (c *Coordinator) Lock(uid string) (func(), error) {
	if err := validInstanceUID(uid); err != nil {
		return nil, err
	}
	c.mu.Lock()
	m, ok := c.locks[uid]
	if !ok {
		m = &sync.Mutex{}
		c.locks[uid] = m
	}
	c.mu.Unlock()
	m.Lock()
	return m.Unlock, nil
}
