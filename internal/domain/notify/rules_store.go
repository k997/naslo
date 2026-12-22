package notify

// rules_store.go — 订阅规则的持久面(naslo-04v)。规则是产品配置事实
// (channel 绑定与过滤条件),落 notify_rules 表(v022;裁决:SQLite 控
// 制面,§1 唯一控制面数据库——文件 store 会造第二个控制面存储,迁移
// 文件头注释即裁决记录)。此前规则住内存注册表,重启即失:重启后
// Enqueue 全部 typed NOT_FOUND,发布链静默断裂——持久化修复的就是这个
// 不诚实。
//
// 纪律(与 store.go 同款):写走单事务 Mutate + RowsAffected 两段式;
// 读走 db.Read 快照;时间列定宽 30 字符 jsonx UTC,不可解析 = 损坏的
// 存储事实,typed INTERNAL,绝不吞成零值;词汇/形状校验单点在
// ValidateRule(纯函数),本文件不复制语义,DDL CHECK 只做长度兜底。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// AddRule 校验并持久化一条订阅规则。任何校验违规 → typed SCHEMA_INVALID
// (逐条理由拼入消息),库里不落半条规则——拒绝是显式的,不是静默丢弃。
// uid 服务端铸造;注册顺序 = seq(自增,跨重启单调)。
//
// 审计(§12 notify.rule.add,naslo-i7ou.8):callers 携带已认证调用方
// (空 = 直接内部调用,source UNKNOWN、无 actor)。事件在插入+读回的
// 同一 Mutate 内发射,details 只装读回行的 recipient/channel/filter 摘要;
// 审计失败回滚规则写入(audit_tx.go 范式)。
func (s *Service) AddRule(ctx context.Context, r Rule, audit ...AuditContext) (Rule, error) {
	if problems := ValidateRule(r); len(problems) > 0 {
		return Rule{}, errs.E(errs.CodeSchemaInvalid,
			"notify: rule rejected: "+joinReasons(problems))
	}
	at := jsonx.FormatTime(s.clock().UTC())
	r.UID = ids.NewUID("nr-")
	var persisted Rule
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertNotifyRule(ctx, opdb.InsertNotifyRuleParams{
			Uid: r.UID, Name: r.Name, Recipient: r.Recipient, Channel: r.Channel,
			Severities: joinVocabulary(r.Selector.Severities), Kinds: joinVocabulary(r.Selector.Kinds),
			SubjectPrefix: r.Selector.SubjectPrefix, CreatedAt: at, UpdatedAt: at,
		})
		if err != nil {
			return err
		}
		// RowsAffected 两段式(纪律 2):n!=1 的落库不是成功。
		if n != 1 {
			return errs.E(errs.CodeInternal,
				fmt.Sprintf("notify: rule insert affected %d rows, want 1", n))
		}
		stored, err := opdb.New(tx).GetNotifyRuleByUID(ctx, r.UID)
		if err != nil {
			return err
		}
		if stored.Uid != r.UID || stored.Name != r.Name || stored.Recipient != r.Recipient ||
			stored.Channel != r.Channel || stored.Severities != joinVocabulary(r.Selector.Severities) ||
			stored.Kinds != joinVocabulary(r.Selector.Kinds) || stored.SubjectPrefix != r.Selector.SubjectPrefix ||
			stored.CreatedAt != at || stored.UpdatedAt != at {
			return errs.E(errs.CodeInternal, "notify: inserted rule differs from its transactional readback", "uid", r.UID)
		}
		persisted, err = mapNotifyRule(notifyRuleStoredRow{
			UID: stored.Uid, Name: stored.Name, Recipient: stored.Recipient, Channel: stored.Channel,
			Severities: stored.Severities, Kinds: stored.Kinds, SubjectPrefix: stored.SubjectPrefix,
			CreatedAt: stored.CreatedAt, UpdatedAt: stored.UpdatedAt,
		})
		if err != nil {
			return err
		}
		// 事件事实全部取自读回行(增加读回真实业务事实):摘要只投影
		// severity/category/对象引用范围三个已验证轴,凭据与正文无处可入。
		digest, err := notifyFilterDigest(persisted.Selector)
		if err != nil {
			return err
		}
		return appendNotifyAuditTx(ctx, tx, notifyAuditCaller(audit), auditActionNotifyRuleAdd,
			persisted.UID, auditResultOK, map[string]string{
				"phase":         "completed",
				"recipient_id":  persisted.Recipient,
				"channel":       persisted.Channel,
				"filter_digest": digest,
			})
	})
	if err != nil {
		return Rule{}, err
	}
	return persisted, nil
}

// RemoveRule 撤销一条订阅规则(产品配置的删除,非账本 tombstone:既有
// 投递记录是已落的事实,不随规则删除回滚;此后的事实不再经它分发)。
// 未知 uid → typed NOT_FOUND。CAS 形状由 UNIQUE uid 一锤定音:影响行数
// 两段式,0 行 = 不存在,绝不当成功。
//
// 审计(§12 notify.rule.remove,naslo-i7ou.8):删除事件记录删除前核实
// 的事实——recipient/channel/filter 投影在删除前从库内行读回(删后无法
// 读回,必须删除前读),与删除动作同一 Mutate 落事件;审计失败回滚删除。
func (s *Service) RemoveRule(ctx context.Context, uid string, audit ...AuditContext) error {
	err := s.db.Mutate(ctx, func(tx *sql.Tx) error {
		// 删除前读回投影:recipient/channel/filter 的事实以库内行为准,
		// 时间列损坏照样 fail-closed(mapNotifyRule 的纪律不因删除放松)。
		priorRow, err := opdb.New(tx).GetNotifyRuleByUID(ctx, uid)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "notify: rule not found", "uid", uid)
		}
		if err != nil {
			return err
		}
		prior, err := mapNotifyRule(notifyRuleStoredRow{
			UID: priorRow.Uid, Name: priorRow.Name, Recipient: priorRow.Recipient, Channel: priorRow.Channel,
			Severities: priorRow.Severities, Kinds: priorRow.Kinds, SubjectPrefix: priorRow.SubjectPrefix,
			CreatedAt: priorRow.CreatedAt, UpdatedAt: priorRow.UpdatedAt,
		})
		if err != nil {
			return err
		}
		removed, err := opdb.New(tx).DeleteNotifyRule(ctx, uid)
		if err != nil {
			return err
		}
		if removed == 0 {
			return errs.E(errs.CodeNotFound, "notify: rule not found", "uid", uid)
		}
		if removed != 1 {
			return errs.E(errs.CodeInternal, "notify: rule delete affected an unexpected row count", "uid", uid, "affected", fmt.Sprint(removed))
		}
		// 删除后核验:行确实不在了(写后必观察的删除面)。
		if _, err := opdb.New(tx).GetNotifyRuleByUID(ctx, uid); !errors.Is(err, sql.ErrNoRows) {
			if err != nil {
				return err
			}
			return errs.E(errs.CodeInternal, "notify: deleted rule remains on transactional readback", "uid", uid)
		}
		digest, err := notifyFilterDigest(prior.Selector)
		if err != nil {
			return err
		}
		return appendNotifyAuditTx(ctx, tx, notifyAuditCaller(audit), auditActionNotifyRuleRemove,
			uid, auditResultOK, map[string]string{
				"phase":         "completed",
				"recipient_id":  prior.Recipient,
				"channel":       prior.Channel,
				"filter_digest": digest,
			})
	})
	return err
}

// ListRules 按注册顺序(seq)返回全部规则。空注册表 = 空切片不是 nil
// (集合永远可迭代,§12 契约)。
func (s *Service) ListRules(ctx context.Context) ([]Rule, error) {
	var rules []Rule
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListNotifyRules(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			r, err := mapNotifyRule(notifyRuleStoredRow{
				UID: row.Uid, Name: row.Name, Recipient: row.Recipient, Channel: row.Channel,
				Severities: row.Severities, Kinds: row.Kinds, SubjectPrefix: row.SubjectPrefix,
				CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt,
			})
			if err != nil {
				return err
			}
			rules = append(rules, r)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	if rules == nil {
		rules = []Rule{}
	}
	return rules, nil
}

// HasRules 是 worker 生产 ticker 的便宜谓词(装配「有规则才转」的门):
// 一个 EXISTS,不拖规则内容。装配循环据此决定轮询还是休眠——空注册表
// 上空转轮询是 invented policy(921 留下的指引,naslo-04v 兑现域半边)。
func (s *Service) HasRules(ctx context.Context) (bool, error) {
	var has bool
	err := s.db.Read(ctx, func(q sqlite.Querier) error {
		var err error
		has, err = opdb.New(sqlite.ReadOnly{Querier: q}).HasNotifyRules(ctx)
		return err
	})
	if err != nil {
		return false, err
	}
	return has, nil
}

// MessageClass 区分消息的投递面(naslo-rgaty,§11.3「投递范围由 Core 按
// 告警分类与用户角色决定;管理告警默认仅面向管理员」)。
//
// 分类依据是消息的**来源面**,不是 severity/kind 启发式:域里唯一的管理面
// 入口是 IngestManagementFact(ManagementFact,管理面经服务令牌上报的系
// 统事实);Enqueue 是用户面发布入口(异常登录告警等)。severity 分不出
// 两类——SMART 故障是 WARNING、异常登录也是 WARNING,按级别收紧要么漏掉
// 真实管理告警、要么误伤用户面事实。来源面是既有的、结构化的分类事实。
type MessageClass string

const (
	// MessageClassUser 是用户面发布(Enqueue):不做收件人角色过滤。
	MessageClassUser MessageClass = "USER"
	// MessageClassManagement 是管理面事实摄入(IngestManagementFact):
	// 命中规则的收件人必须是可证的活跃管理员,否则逐条跳过并计数留痕。
	MessageClassManagement MessageClass = "MANAGEMENT"
)

// matchedRules filters the persisted registry against one message
// (注册顺序;一条消息可命中多条规则 → fan-out 多条记录)。读失败原样
// 上抛:发布不得把「读不出规则」冒充「没有规则订阅」(诚实降级,拒绝
// fail-open——两种情况一个答 NOT_FOUND 就是说谎)。
//
// 管理类(naslo-rgaty 强读法)追加收件人角色门:命中规则的 recipient 不
// 是可证的活跃管理员 → 跳过该规则并计入 suppressed(调用面把计数带进
// EnqueueResult,审计/回执可断言)。角色证据通道失效原样上抛(fail-
// closed:读不出角色 ≠ 可以投);装配未注入角色缝时,只要有管理类命中就
// typed 拒绝——绝不让「不知道角色」默认放行。
//
// 一致性形状:规则读在 Enqueue 的写事务之外(与既有发布形状一致)。读
// 后规则被增删的窗口是良性的:新规则本拍不生效(它没订阅这拍的事实),
// 刚删的规则可能收到最后一拍(记录已是事实)——都不破坏 at-least-once。
func (s *Service) matchedRules(ctx context.Context, msg Message, class MessageClass) ([]Rule, int, error) {
	rules, err := s.ListRules(ctx)
	if err != nil {
		return nil, 0, err
	}
	adminByRecipient := map[string]bool{}
	var out []Rule
	suppressed := 0
	for _, r := range rules {
		if !r.Matches(msg) {
			continue
		}
		if class == MessageClassManagement {
			allowed, ok := adminByRecipient[r.Recipient]
			if !ok {
				if s.recipientAdmin == nil {
					return nil, 0, errs.E(errs.CodeInternal,
						"notify: management-class delivery has no recipient role evidence seam wired; refusing to fan out management facts unfiltered",
						"recipient", r.Recipient)
				}
				admin, rerr := s.recipientAdmin(ctx, r.Recipient)
				if rerr != nil {
					return nil, 0, rerr
				}
				allowed = admin
				adminByRecipient[r.Recipient] = admin
			}
			if !allowed {
				suppressed++
				continue
			}
		}
		out = append(out, r)
	}
	return out, suppressed, nil
}

// joinVocabulary 把词汇轴存成 CSV("WARNING,ERROR"):词元来自固定词汇
// 表,单行大写、不含逗号,CSV 可逆。空轴 = ""。
func joinVocabulary(words []string) string {
	return strings.Join(words, ",")
}

// splitVocabulary 是 joinVocabulary 的逆:"" = 空轴(合法缺席,非损坏)。
func splitVocabulary(csv string) []string {
	if csv == "" {
		return nil
	}
	return strings.Split(csv, ",")
}

// mapNotifyRule transfers all selected fields and keeps stored timestamp
// corruption fail-closed.
type notifyRuleStoredRow struct {
	UID, Name, Recipient, Channel, Severities, Kinds, SubjectPrefix string
	CreatedAt, UpdatedAt                                            string
}

func mapNotifyRule(row notifyRuleStoredRow) (Rule, error) {
	r := Rule{
		UID: row.UID, Name: row.Name, Recipient: row.Recipient, Channel: row.Channel,
		Selector: Selector{Severities: splitVocabulary(row.Severities), Kinds: splitVocabulary(row.Kinds), SubjectPrefix: row.SubjectPrefix},
	}
	for _, c := range []struct {
		label string
		raw   string
		dst   *time.Time
	}{
		{"created_at", row.CreatedAt, &r.CreatedAt},
		{"updated_at", row.UpdatedAt, &r.UpdatedAt},
	} {
		t, err := jsonx.ParseTime(c.raw)
		if err != nil {
			return Rule{}, errs.E(errs.CodeInternal,
				fmt.Sprintf("notify: stored rule %s is undecodable", c.label), "uid", r.UID)
		}
		*c.dst = t
	}
	return r, nil
}
