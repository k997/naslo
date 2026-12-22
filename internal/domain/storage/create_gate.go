// create 族的进程内串行闸(naslo-dvd6,architecture.md §9「同一设备、
// 后端配置或任务的冲突动作串行」)。
//
// 缺陷链:两个并发 create(同盘单盘 ×2,或成员集重叠的冗余创建)各自
// 消费同一笔 COMPLETE 扫描——观察面没有按消费者串行的配额,它只保证
// 观察本身的真实与新鲜;四拒腿对同一笔观察同时放行,破坏性效应(mkfs/
// 聚合)各执行一次,后落盘者胜出结算,先落盘者写后观察对不上收据身份
// → typed OBSERVATION_STALE 拒绝零台账行。空间/绑定不会双份(强字段与
// 唯一名收口),但破坏性效应双重执行本身就是违规。
//
// 裁决:按设备键(boot 期内核身份 major:minor 集合)的进程内串行闸。
// 键形状 = major:minor 十进制对(闸词形与四拒腿同一身份锚,见
// validDeviceString);粒度 = 键集有交集即互斥(8:16 在飞时,{8:16} 与
// {8:16,8:32} 互斥,{8:32} 与 {8:16} 无关)。闸在词形校验之后、新鲜
// 观察消费之前占用——被拒者连扫描配额都不消耗;语义是非阻塞 try 占用:
// 重叠即 typed 拒绝,绝不排队静等(等待会把「操作进行中」伪装成慢,
// 且操作员需要的是立即的重试决策点)。
//
// 词形:typed 码用域内既有词表里表达「操作进行中」的词——errs 词表的
// OPERATION_IN_PROGRESS(errs.go,409 Conflict),不新增码、不新增 reason
// token(§4.2 单词表纪律:再造同义词就是词表膨胀);details 携带冲突
// 设备键供操作员定位。
//
// 幂等重放不误伤:闸只在请求生命周期内持有( acquire→defer release,
// 链出口必释放);前一请求完全结束后的显式重发(重试/重放)进闸时键已
// 空闲,照常走完整链——它的拒绝/放行由既有防线裁决(效应后重观察 +
// 空盘闸 DEVICE_NO_LONGER_BLANK,create_disk_posteffect_test.go 钉死),
// 闸绝不把串行重放读成并发冲突。
//
// 先例:进程内互斥的域内先例是 DeviceScanCoordinator 的在飞扫描配额
// (devicesweep.go 的 sync.Mutex 单飞);本闸是同一法系在创建链的按键
// 推广。既有 Operation 占用面(internal/operation 占用围栏,
// OPERATION_IN_PROGRESS)是 DB 持久化的异步队列框架,消费方是跨会话
// 的任务队列;创建族是同步进程内链(storage_spaces.go「不发 202」),
// 进程内闸与它词形同源、机制各安其位。
//
// 进驻面(naslo-3bcc 扩员):本闸的持有方从创建族扩到空间销毁链——
// 单盘 create、冗余 create、迁移、磁盘初始化、销毁五条破坏性链共享
// 同一张装配闸。销毁链的占用键 = 预检结算的聚合成员集;在此之前销毁
// 与 create 的互斥只由「绑定行在擦除全程在场」的隐式事实间接保证
// (销毁预检依赖绑定行,create 的空白闸看见绑定签名),绑定行语义一变
// 即失去——互斥现在是显式键占用,不寄居在任何一行的生命周期上。
// Acquire 的持有者描述词因此是「in-flight destructive operation」,
// 不再单指 create。迁移链的占用键 = 目标键 ∪ 源成员键(naslo-jl8k:
// 源定位之后一并原子占用,占用点同理只能在源键可知之后)。
package storage

import (
	"sync"

	"naslo/internal/errs"
)

// CreateSerialGate 是 create 族的进程内串行闸:按设备键(major:minor
// 集合)互斥,重叠键集的并发创建后到者 typed 拒绝。零值不可用,经
// NewCreateSerialGate 构造;Acquire/release 全并发安全。
type CreateSerialGate struct {
	mu   sync.Mutex
	held map[string]bool // 在飞创建占用的设备键(major:minor)
}

// NewCreateSerialGate 构造串行闸。
func NewCreateSerialGate() *CreateSerialGate {
	return &CreateSerialGate{held: map[string]bool{}}
}

// Acquire 以非阻塞 try 语义占用键集:全部键空闲则一并占用并返回链出口
// 必须恰好调用一次的 release;任一键已被在飞创建持有则 typed
// OPERATION_IN_PROGRESS(带冲突设备键),零占用。检查与占用在同一临界
// 区内完成(原子,无等待、无死锁);键集内重复键去重,空串键跳过
// (调用点的词形校验已拒绝空键,这里如实不占)。
func (g *CreateSerialGate) Acquire(keys []string) (func(), error) {
	g.mu.Lock()
	defer g.mu.Unlock()
	seen := make(map[string]bool, len(keys))
	ordered := make([]string, 0, len(keys))
	for _, k := range keys {
		if k == "" || seen[k] {
			continue
		}
		seen[k] = true
		ordered = append(ordered, k)
	}
	for _, k := range ordered {
		if g.held[k] {
			return nil, errs.E(errs.CodeOperationInProgress,
				"device "+k+" is already held by an in-flight destructive operation (create/migrate/disk-init/destroy); concurrent destructive operations on overlapping device sets are refused and must be re-issued after the holder settles",
				"device", k)
		}
	}
	for _, k := range ordered {
		g.held[k] = true
	}
	return func() {
		g.mu.Lock()
		defer g.mu.Unlock()
		for _, k := range ordered {
			delete(g.held, k)
		}
	}, nil
}

// IsHeld 报告一个键当前是否被在飞创建持有(观测缝,钉测与装配自检用)。
func (g *CreateSerialGate) IsHeld(key string) bool {
	g.mu.Lock()
	defer g.mu.Unlock()
	return g.held[key]
}
