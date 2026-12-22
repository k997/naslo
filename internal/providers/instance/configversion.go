package instance

// 共同配置版本管理(naslo-lim.3;architecture.md §4.3):
//
// 「多个 binding 共享配置时,后端观察版本以已登记实例的共同配置变更范围
// 为准,各 binding 保留自己的产品版本和协议确认投影,引用同一个实例观察
// 版本;不各自维护一份可以独立覆盖整份配置的版本。版本由具体 Provider
// 根据原生 generation/条件写版本或实际配置指纹形成……不以单个协议投影
// 或 NAS 自增计数代替。」
//
// 形状:Provider 出示共同配置面指纹(判据归 Provider——原生 generation、
// 条件写版本或实际配置指纹的合成,必须覆盖关联协议的共同配置面与安全
// 依赖);本面把「指纹变化」折叠成单调纪元:
//   - 同一指纹经任何协议入口重复发布 → 同一版本,changed=false
//     (§4.3:各协议视角读回一致,不各自维护一份);
//   - 指纹变化(本实例写入后重观察、或外部 Admin/API 改动后观察)→
//     纪元 +1(含回退 A→B→A:变更是事实,计数不折叠)。
// 调用方据此拒绝基于旧版本的覆盖提交(RESOURCE_VERSION_CONFLICT 语义
// 归调用方;本面只铸版本事实)。
//
// 纪元的持久底线(naslo-tper):装配注入 EpochLedger 时,纪元与指纹映射
// 以控制库为底线——启动装载(重启后从上次落账处续起,绝不归 1)、发布
// 落账(先落账后进内存:落账失败 = 发布未发生,进程内状态不动)。同指
// 纹折叠因此跨重启成立:重启后对同一指纹的再发布折叠到持久版本,
// changed=false。ledger 缺席(NewCoordinator)= 仅进程内,重启归 1——
// 诚实登记的旧形状,不冒充持久。持久拒文件漂移仍由 Provider 自己的
// managed_config_baselines 指纹承担;此映射不冒充那份基线账本。

import (
	"context"
	"strings"
	"time"

	"naslo/internal/errs"
)

// ConfigVersion 是一次共同配置发布后的实例观察版本。
type ConfigVersion struct {
	// Epoch 随指纹变化单调 +1(首次发布 = 1;装配持久底线时从底线续起)。
	Epoch uint64
	// Fingerprint 是 Provider 出示的共同配置面指纹(不透明;判据归
	// Provider,本面不解释)。
	Fingerprint string
	// UpdatedAt 是本版本落面的时刻(UTC)。
	UpdatedAt time.Time
}

// EpochLedger 是共同配置版本纪元的持久化底线(消费者侧小接口,装配在
// 控制库之上闭合;本域不 import 存储实现)。两个方法都以 uid 为键。
type EpochLedger interface {
	// LoadInstanceConfigVersions 返回全部持久 (uid, fingerprint, epoch)
	// 行(装配期一次性装载;行数 = 已登记实例量级)。
	LoadInstanceConfigVersions(ctx context.Context) (map[string]ConfigVersion, error)
	// AdvanceInstanceConfigVersion 把 (uid, fingerprint, epoch) 落成持久
	// 底线:只前进(目标 epoch 不大于持久值 = 类型化不变量破坏,绝不静
	// 默当成功);落账后按写后必观察读回核验是实现方的纪律。
	AdvanceInstanceConfigVersion(ctx context.Context, uid, fingerprint string, epoch uint64) error
}

// PublishConfig 发布一次共同配置观察:指纹与当前版本相同 → 返回既有
// 版本(false);不同(或首发布)→ 纪元 +1(true)。多协议入口并发/交错
// 发布同一指纹读回同一版本。装配带 ledger 时,纪元前进先落持久底线:
// 落账失败 = 本发布未发生(typed 上抛,进程内状态不动——绝不出现「内
// 存已发布、持久还停在上次」的半个事实,否则重启回退一个已对调用方宣
// 布过的纪元)。
func (c *Coordinator) PublishConfig(ctx context.Context, uid, fingerprint string) (ConfigVersion, bool, error) {
	if err := validInstanceUID(uid); err != nil {
		return ConfigVersion{}, false, err
	}
	fingerprint = strings.TrimSpace(fingerprint)
	if fingerprint == "" {
		return ConfigVersion{}, false, errs.E(errs.CodeSchemaInvalid,
			"config version publication requires the provider-formed shared-config fingerprint; a version without config evidence is not a version",
			"uid", uid)
	}
	if len(fingerprint) > 256 {
		return ConfigVersion{}, false, errs.E(errs.CodeSchemaInvalid,
			"shared-config fingerprint exceeds 256 characters",
			"uid", uid)
	}
	c.mu.Lock()
	defer c.mu.Unlock()
	cur := c.cfgs[uid]
	if cur.version.Fingerprint == fingerprint && cur.version.Epoch != 0 {
		return cur.version, false, nil
	}
	v := ConfigVersion{
		Epoch:       cur.version.Epoch + 1,
		Fingerprint: fingerprint,
		UpdatedAt:   time.Now().UTC(),
	}
	if c.ledger != nil {
		if err := c.ledger.AdvanceInstanceConfigVersion(ctx, uid, v.Fingerprint, v.Epoch); err != nil {
			return ConfigVersion{}, false, err
		}
	}
	c.cfgs[uid] = configState{version: v}
	return v, true, nil
}

// InstanceConfig 读实例当前共同版本;从未发布过 = (零, false)——证据
// 缺席如实呈现,不伪造 0 版。装配带 ledger 时,持久底线在构造期已载入:
// 重启后未发布即读到底线版本(纪元不回退,指纹折叠跨重启成立)。
func (c *Coordinator) InstanceConfig(uid string) (ConfigVersion, bool) {
	c.mu.Lock()
	defer c.mu.Unlock()
	st, ok := c.cfgs[uid]
	return st.version, ok && st.version.Epoch != 0
}
