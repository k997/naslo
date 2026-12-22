package support

// export.go — 一次性下载 grant(NX-0508②)+ 容量治理(NX-0508①)。
// 语义清单照旧仓 platform/supportbundle/export.go(docs/audit/nexora/
// reports/platform-misc.md §4.4),持久化按 naslo 裁决走文件 store
// (0600 文档、原子重写、严格解码 fail-closed;不加表,不碰迁移)。
//
// 一次性下载是机器强制的不变量,不是文档措辞:
//   - token 32 字节 CSPRNG(ids.NewHex 形态),store 只存 SHA-256,
//     比较恒定时间;
//   - enforced 消费:下载开始即 consumed + payload 释放(传输失败
//     不可观测,取保守方向);
//   - 拒绝阶梯定序 uid→token→consumed→expired:错 token 是身份问题
//     永远先查,失败尝试绝不消费 grant;consumed 优先于 expired
//     (consumed 的 grant 即使过了 TTL 也回答 consumed);
//   - 三态 Status available/consumed/expired 不互相冒充;
//   - 反枚举:actor 绑定——他人 uid 与未知 uid 对同一 grant 同一拒绝。
//
// 容量(NX-0508①):上限只计仍持有 payload 的活记录;tombstone
// (consumed/expired)独立保留 24h 供诚实读,过期后延迟 GC——把
// tombstone 计入容量 = 16 次导出后永久 busy(旧仓事故原样钉测)。

import (
	"crypto/sha256"
	"crypto/subtle"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"sync"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
)

// 导出面常量。
const (
	// MaxLiveGrants 是仍持有 payload 的活 grant 容量(旧仓同值:容量
	// 上界界定它保护的资源——payload 内存;NX-0508① 后容量只计活)。
	MaxLiveGrants = 16
	// TombstoneRetention 是 consumed/expired 记录的诚实保留期:期满才
	// GC,期满前 Status 必须如实回答三态。
	TombstoneRetention = 24 * time.Hour
	// MaxGrantTTL 是单次导出 TTL 的上界(与 tombstone 保留期同界:
	// 过期即成 tombstone,不该有比保留期更长的悬置期)。
	MaxGrantTTL = 24 * time.Hour
	// GrantFileName 是 grant store 文档名(位于装配注入的状态目录)。
	GrantFileName = "support-grants.json"
)

// GrantStatus 是下载 grant 的诚实三态。
type GrantStatus string

const (
	GrantAvailable GrantStatus = "available"
	GrantConsumed  GrantStatus = "consumed"
	GrantExpired   GrantStatus = "expired"
)

// GrantInfo 是 grant 的无 payload 投影(Status/Export 应答面);wire
// 投影由 api 层组自己的 DTO(时间走 jsonx 定宽格式)。
type GrantInfo struct {
	ID        string
	Level     Level
	Status    GrantStatus
	CreatedAt time.Time
	ExpiresAt time.Time
}

// storeRecord 是持久化文档里的一条 grant。RawToken 永不入此结构:
// 只存 TokenHash(SHA-256 hex)。
type storeRecord struct {
	ID         string `json:"id"`
	Actor      string `json:"actor"`
	Level      string `json:"level"`
	TokenHash  string `json:"tokenHash"`
	Status     string `json:"status"`
	CreatedAt  string `json:"createdAt"`
	ExpiresAt  string `json:"expiresAt"`
	ConsumedAt string `json:"consumedAt,omitempty"`
	Payload    []byte `json:"payload,omitempty"`
}

// storeDoc 是 grant store 的持久化文档形态。
type storeDoc struct {
	Format int           `json:"format"` // 恒 1;未知版本 fail-closed 拒载
	Grants []storeRecord `json:"grants"`
}

// Exporter 管理一次性下载 grant。并发安全;文件持久化,进程重启后
// 语义保留(consumed 仍 consumed、TTL 继续走)。
type Exporter struct {
	mu  sync.Mutex
	dir string
	now func() time.Time
}

// NewExporter 准备 grant store:dir 以 0700 建目录(幂等)。时钟注入
// 供测试走 TTL 边界不 sleep。
func NewExporter(dir string, now func() time.Time) (*Exporter, error) {
	if dir == "" {
		return nil, errs.E(errs.CodeInternal, "support: grant store requires a directory")
	}
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return nil, fmt.Errorf("support: create grant store directory: %w", err)
	}
	if now == nil {
		now = time.Now
	}
	return &Exporter{dir: dir, now: now}, nil
}

// Export 落一个新 grant:payload 必须已是 Build(+lint)产物——导出
// 边界是字符串真正离开系统的位置,这里再跑一次 lint 整包门(同一条
// 线跑两遍是 belt-and-suspenders,不是第二条规则)。返回 grant 信息
// 与**一次性明文 token**(只此一次;store 只落哈希)。
func (e *Exporter) Export(actor string, level Level, payload []byte, ttl time.Duration) (GrantInfo, string, error) {
	if actor == "" {
		return GrantInfo{}, "", errs.E(errs.CodeSchemaInvalid, "support: export requires an actor", "field", "actor")
	}
	if !level.Valid() {
		return GrantInfo{}, "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("support: level must be %q or %q", LevelBasic, LevelAdmin), "field", "level")
	}
	if len(payload) == 0 {
		return GrantInfo{}, "", errs.E(errs.CodeSchemaInvalid, "support: export payload is empty", "field", "payload")
	}
	if ttl <= 0 || ttl > MaxGrantTTL {
		return GrantInfo{}, "", errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("support: ttl must be within (0, %s]", MaxGrantTTL), "field", "ttl")
	}
	if err := Lint(payload); err != nil {
		return GrantInfo{}, "", errs.E(errs.CodeInternal, err.Error())
	}

	e.mu.Lock()
	defer e.mu.Unlock()
	doc, err := e.loadLocked()
	if err != nil {
		return GrantInfo{}, "", err
	}
	e.sweepLocked(doc, e.now())

	// 容量只计活(仍持有 payload 的 available 记录)——tombstone 不占
	// 容量(NX-0508①)。满 = typed SERVER_BUSY(等 tombstone GC,不
	// 驱逐别人的 grant 换容量)。
	live := 0
	for i := range doc.Grants {
		if doc.Grants[i].Status == string(GrantAvailable) {
			live++
		}
	}
	if live >= MaxLiveGrants {
		return GrantInfo{}, "", errs.E(errs.CodeServerBusy,
			"support: export capacity is occupied by live grants; retry after they are downloaded or expire")
	}

	raw := ids.NewHex(32)
	now := e.now()
	rec := storeRecord{
		ID:        ids.NewUID("sbg-"),
		Actor:     actor,
		Level:     string(level),
		TokenHash: grantTokenHash(raw),
		Status:    string(GrantAvailable),
		CreatedAt: jsonx.FormatTime(now),
		ExpiresAt: jsonx.FormatTime(now.Add(ttl)),
		Payload:   append([]byte(nil), payload...),
	}
	doc.Grants = append(doc.Grants, rec)
	if err := e.persistLocked(doc); err != nil {
		return GrantInfo{}, "", err
	}
	return recordInfo(rec), raw, nil
}

// Status 读一个 grant 的诚实三态。阶梯第一步(uid→(actor,id)):陌生
// id 与他人的 id 同一回答(NOT_FOUND,同一条消息——存在性不外泄),
// 不消费任何状态。
func (e *Exporter) Status(actor, id string) (GrantInfo, error) {
	e.mu.Lock()
	defer e.mu.Unlock()
	doc, err := e.loadLocked()
	if err != nil {
		return GrantInfo{}, err
	}
	e.sweepLocked(doc, e.now())
	rec, ok := findLocked(doc, actor, id)
	if !ok {
		return GrantInfo{}, noSuchGrant()
	}
	return recordInfo(rec), nil
}

// Open 是一次性下载的强制点:阶梯定序 uid→token→consumed→expired。
// 成功 = 消费(状态落 consumed、payload 从 store 释放)并把 payload
// 交给调用方去写响应——调用方写失败不可观测,消费已发生(保守方向)。
func (e *Exporter) Open(actor, id, token string) ([]byte, error) {
	if actor == "" || id == "" {
		return nil, noSuchGrant()
	}
	e.mu.Lock()
	defer e.mu.Unlock()
	doc, err := e.loadLocked()
	if err != nil {
		return nil, err
	}
	e.sweepLocked(doc, e.now())
	i, ok := findIndexLocked(doc, actor, id)
	if !ok {
		// 阶梯第一步:陌生 id 与他人 id 同一回答,绝不区分。
		return nil, noSuchGrant()
	}
	rec := doc.Grants[i]

	// 第二步:token 是身份问题,永远先于状态检查;错 token 不消费。
	if subtle.ConstantTimeCompare([]byte(grantTokenHash(token)), []byte(rec.TokenHash)) != 1 {
		return nil, errs.E(errs.CodeUnauthorized, "support: invalid download token")
	}
	// 第三步:consumed 优先于 expired——消费过的事实不因时间流逝
	// 改口成 expired。
	if rec.Status == string(GrantConsumed) {
		return nil, errs.E(CodeGrantConsumed, "support: grant has already been consumed")
	}
	now := e.now()
	if !now.Before(parseTimeOr(rec.ExpiresAt, now)) {
		// 懒标过期 + 释放 payload(sweep 因时钟能推也会做,双保险),
		// 落盘让「expired」跨重启成立。
		rec.Status = string(GrantExpired)
		rec.Payload = nil
		doc.Grants[i] = rec
		if err := e.persistLocked(doc); err != nil {
			return nil, err
		}
		return nil, errs.E(CodeGrantExpired, "support: grant has expired")
	}
	// enforced 消费:状态落 consumed、payload 从 store 释放;返回值
	// 交给 HTTP 面写响应(下载开始 = 已消费)。
	rec.Status = string(GrantConsumed)
	rec.ConsumedAt = jsonx.FormatTime(now)
	payload := rec.Payload
	rec.Payload = nil
	doc.Grants[i] = rec
	if err := e.persistLocked(doc); err != nil {
		return nil, err
	}
	return payload, nil
}

// ---- 内部:存储与治理 -----------------------------------------------------

func noSuchGrant() error {
	return errs.E(errs.CodeNotFound, "support: no such export grant")
}

func findLocked(doc *storeDoc, actor, id string) (storeRecord, bool) {
	i, ok := findIndexLocked(doc, actor, id)
	if !ok {
		return storeRecord{}, false
	}
	return doc.Grants[i], true
}

func findIndexLocked(doc *storeDoc, actor, id string) (int, bool) {
	if actor == "" || id == "" {
		return 0, false
	}
	for i := range doc.Grants {
		if doc.Grants[i].Actor == actor && doc.Grants[i].ID == id {
			return i, true
		}
	}
	return 0, false
}

// sweepLocked 治理:懒标过期(available 且过 TTL → expired + 释放
// payload),tombstone 保留 TombstoneRetention 后删除。容量之外的第
// 二条独立治理线(NX-0508① 修复形态)。
func (e *Exporter) sweepLocked(doc *storeDoc, now time.Time) {
	kept := doc.Grants[:0]
	for _, rec := range doc.Grants {
		switch rec.Status {
		case string(GrantAvailable):
			if !now.Before(parseTimeOr(rec.ExpiresAt, now.Add(TombstoneRetention))) {
				rec.Status = string(GrantExpired)
				rec.Payload = nil
				// 落到 expired 分支统一判保留期(本 tick 可能即删:
				// TTL 与保留期同界时,过期即期满)。
			} else {
				kept = append(kept, rec)
				continue
			}
			terminal := parseTimeOr(rec.ExpiresAt, now)
			if now.Sub(terminal) > TombstoneRetention {
				continue // 删除
			}
			kept = append(kept, rec)
		case string(GrantConsumed):
			if now.Sub(parseTimeOr(rec.ConsumedAt, now)) > TombstoneRetention {
				continue
			}
			kept = append(kept, rec)
		case string(GrantExpired):
			if now.Sub(parseTimeOr(rec.ExpiresAt, now)) > TombstoneRetention {
				continue
			}
			kept = append(kept, rec)
		default:
			// 词表外状态是存储损坏:fail-closed 拒载发生在 loadLocked;
			// 这里兜底删除,不让坏行永久占档。
			continue
		}
	}
	doc.Grants = kept
}

func recordInfo(rec storeRecord) GrantInfo {
	return GrantInfo{
		ID:        rec.ID,
		Level:     Level(rec.Level),
		Status:    GrantStatus(rec.Status),
		CreatedAt: parseTimeOr(rec.CreatedAt, time.Time{}),
		ExpiresAt: parseTimeOr(rec.ExpiresAt, time.Time{}),
	}
}

// parseTimeOr 解析定宽时间戳;损坏值回退 fallback(调用方决定语义)。
func parseTimeOr(s string, fallback time.Time) time.Time {
	t, err := jsonx.ParseTime(s)
	if err != nil {
		return fallback
	}
	return t
}

func grantTokenHash(rawToken string) string {
	sum := sha256.Sum256([]byte(rawToken))
	return hex.EncodeToString(sum[:])
}

// loadLocked 读持久化文档。缺失文件 = 空 store(文档化初始态);形状
// 或版本不对 fail-closed 拒绝(半份文档绝不当作空 store 继续跑)。
func (e *Exporter) loadLocked() (*storeDoc, error) {
	raw, err := os.ReadFile(filepath.Join(e.dir, GrantFileName))
	if err != nil {
		if os.IsNotExist(err) {
			return &storeDoc{Format: 1}, nil
		}
		return nil, fmt.Errorf("support: read grant store: %w", err)
	}
	var doc storeDoc
	if err := jsonx.DecodeStrict(raw, &doc); err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("support: grant store rejected: %v", err))
	}
	if doc.Format != 1 {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("support: grant store format %d unsupported", doc.Format))
	}
	for i := range doc.Grants {
		rec := &doc.Grants[i]
		switch GrantStatus(rec.Status) {
		case GrantAvailable, GrantConsumed, GrantExpired:
		default:
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("support: grant store record %d carries status %q outside the vocabulary", i, rec.Status))
		}
		if rec.TokenHash == "" || rec.Actor == "" || rec.ID == "" {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("support: grant store record %d is incomplete", i))
		}
	}
	return &doc, nil
}

// persistLocked 原子重写持久化文档:temp + fsync + rename,0600
// (rename 是提交点;失败则文件保持原样)。
func (e *Exporter) persistLocked(doc *storeDoc) error {
	path := filepath.Join(e.dir, GrantFileName)
	buf, err := jsonx.CanonicalJSON(doc)
	if err != nil {
		return fmt.Errorf("support: encode grant store: %w", err)
	}
	tmp := path + ".tmp"
	f, err := os.OpenFile(tmp, os.O_WRONLY|os.O_CREATE|os.O_TRUNC, 0o600)
	if err != nil {
		return fmt.Errorf("support: create %s: %w", tmp, err)
	}
	if _, err := f.Write(append(buf, '\n')); err != nil {
		_ = f.Close()
		return fmt.Errorf("support: write %s: %w", tmp, err)
	}
	if err := f.Sync(); err != nil {
		_ = f.Close()
		return fmt.Errorf("support: sync %s: %w", tmp, err)
	}
	if err := f.Close(); err != nil {
		return fmt.Errorf("support: close %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, path); err != nil {
		return fmt.Errorf("support: rename %s: %w", tmp, err)
	}
	return nil
}
