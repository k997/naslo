package apps

// catalog_ledger.go — catalog 安装幂等账本(naslo-6p6)。
//
// 裁决与先例:安装向导是 sync resolve / backup restore / trash purge /
// ops cancel 之外漏掉幂等键门的第五面。本票照 sync.go 先例补齐——传输
// 面键门(缺席 428 / 超限 422,internal/api/catalog.go),账本语义照
// operation.Store.Create 的既有钉测:
//
//   - 账本未见该键 + 安装成功 → 结局记在键下;
//   - 同键 + 同 canonical 形状 → 重放:接回原 apps 行,不再执行(重复
//     不扩影响;响应丢失后的重试与首次执行同一 200 应答,客户端无法也
//     无需区分);
//   - 同键 + 异 canonical 形状 → typed IDEMPOTENCY_KEY_REUSED,什么都不
//     执行。
//
// canonical 形状:sourceUid+entryId+localePreference+params+customDataDir。
// 刻意不含展示名与 compose 覆盖:重试丢响应时用户改的往往就是展示名,
// 改名重试必须接回原应用行而不是装出第二个;高级模式的 compose 覆盖同
// 理不参与身份。参数 map 以 canonical JSON 参与哈希(encoding/json 键
// 序排序——语义相等的两次请求哈希相等,operation.requestHashOf 同款)。
//
// 重放的事实来源是账本行本身(app_uid + source 标注 + entry 快照):
// 不回源重拉条目(源头漂移/不可达都不得改写已录结局),不重读源行
// (取消订阅不影响重放应答)。被接回的 apps 行保留其当前状态——卸载后
// 的重放如实答出非活跃行,不伪称仍是安装时刻的活跃态,更不二次安装。
//
// 一致性边界(诚实降级,不 fail-open):账本行与 apps 行在同一单写事务
// 内原子提交(naslo-wcp1f,installFromCatalogKeyed 的 installTxExt 附加
// 写面)——「安装提交后、账本前」的 crash 窗口不存在:要么两行都在
// (重试按重放接回),要么都不在(重试全新安装)。快照 marshal 在事务外
// 完成,安装本体的「昂贵操作不进写事务」纪律不变(lessons 原则 3)。
// 并发同键的输家在账本 UNIQUE 处整体回滚(不再泄漏残余应用行),复读
// 账本按重放接回赢家的行(重放先于占用的 operation 语义);纯名字占用
// 查无账本行时占用逐字透传——无证据绝不把别人的应用行冒认成本键的
// 安装。域路径不再产生「apps 行在、账本行无」的状态;该状态若因外部
// 损坏/遗留两段式产物出现,同键重试得到 typed ALREADY_EXISTS(诚实拒绝,
// 绝不无证据冒认)。

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"path/filepath"
	"strings"
	"time"

	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// catalogInstallShape 是幂等键绑定的 canonical 形状(五字段;
// 字段序即哈希序,canonical JSON 决定字节)。
type catalogInstallShape struct {
	SourceUID        string            `json:"sourceUid"`
	EntryID          string            `json:"entryId"`
	LocalePreference string            `json:"localePreference"`
	Params           map[string]string `json:"params"`
	CustomDataDir    string            `json:"customDataDir"`
	// AcceptSecurityDeviations 进语义签名(naslo-41uf1):同键同声明但
	// 豁免态不同 = 不同形状,重放必须 IDEMPOTENCY_KEY_REUSED 而非接回。
	AcceptSecurityDeviations bool `json:"acceptSecurityDeviations"`
}

// catalogInstallRequestHash 计算安装请求的语义签名:sha256 over five fields
// canonical JSON。params nil 与空 map 同形(都是"无参数");customDataDir
// 经 filepath.Clean(与 Install 实际落盘的目录形状一致——重放接回的
// 就是那行)。
func catalogInstallRequestHash(spec CatalogInstallSpec) (string, error) {
	params := spec.Params
	if params == nil {
		params = map[string]string{}
	}
	dataDir := spec.CustomDataDir
	if dataDir != "" {
		dataDir = filepath.Clean(dataDir)
	}
	b, err := jsonx.CanonicalJSON(catalogInstallShape{
		SourceUID:                spec.SourceUID,
		EntryID:                  spec.EntryID,
		LocalePreference:         spec.LocalePreference,
		Params:                   params,
		CustomDataDir:            dataDir,
		AcceptSecurityDeviations: spec.AcceptSecurityDeviations,
	})
	if err != nil {
		return "", fmt.Errorf("apps: canonicalize catalog install request: %w", err)
	}
	sum := sha256.Sum256(b)
	return hex.EncodeToString(sum[:]), nil
}

// catalogInstallLedgerRow 是一条 app_catalog_installs 账本行(entry 已从
// entry_json 快照复原)。
type catalogInstallLedgerRow struct {
	IdempotencyKey string
	RequestHash    string
	AppUID         string
	SourceUID      string
	SourceKind     string
	Entry          CatalogEntry
	CreatedAt      time.Time
}

// lookupCatalogInstallLedger 按键载入账本行。缺席返回 found=false(不是
// 错误);entry 快照或标注词损坏是 fail-closed 的 INTERNAL(账本指向的
// 事实不可信时绝不继续,更绝不退回"再装一次")。
func lookupCatalogInstallLedger(ctx context.Context, db ControlDB, key string) (row catalogInstallLedgerRow, found bool, err error) {
	err = db.Read(ctx, func(q sqlite.Querier) error {
		var readFound bool
		row, readFound, _, err = readCatalogInstallLedger(ctx, q, key)
		found = readFound
		return nil
	})
	if err != nil {
		return catalogInstallLedgerRow{}, false, err
	}
	return row, found, nil
}

func readCatalogInstallLedger(ctx context.Context, q sqlite.Querier, key string) (catalogInstallLedgerRow, bool, string, error) {
	stored, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetAppCatalogInstallByIdempotencyKey(ctx, key)
	if errors.Is(err, sql.ErrNoRows) {
		return catalogInstallLedgerRow{}, false, "", nil
	}
	if err != nil {
		return catalogInstallLedgerRow{}, false, "", fmt.Errorf("apps: load catalog install ledger: %w", err)
	}
	// Map each stored field explicitly; entry_json stays a JSON text column
	// and is decoded by the existing fail-closed snapshot validator below.
	row := catalogInstallLedgerRow{
		IdempotencyKey: stored.IdempotencyKey,
		RequestHash:    stored.RequestHash,
		AppUID:         stored.AppUid,
		SourceUID:      stored.SourceUid,
		SourceKind:     stored.SourceKind,
	}
	if row.CreatedAt, err = jsonx.ParseTime(stored.CreatedAt); err != nil {
		return catalogInstallLedgerRow{}, false, "", errsInternal(fmt.Sprintf("apps: catalog install ledger key %q has corrupt created_at %q", row.IdempotencyKey, stored.CreatedAt))
	}
	entry, err := catalogEntryFromSnapshot(stored.EntryJson)
	if err != nil {
		return catalogInstallLedgerRow{}, false, "", err
	}
	row.Entry = entry
	switch row.SourceKind {
	case SourceOfficial, SourceThirdParty:
	default:
		return catalogInstallLedgerRow{}, false, "", errsInternal(fmt.Sprintf("apps: catalog install ledger key %q has corrupt source_kind %q", row.IdempotencyKey, row.SourceKind))
	}
	return row, true, stored.EntryJson, nil
}

// recordCatalogInstallLedger 把结局记在键下(独立 Mutate;测试播种/直调
// 面消费。生产 keyed 安装走 installFromCatalogKeyed 的同事务写面,
// naslo-wcp1f)。键撞 UNIQUE(并发同键的另一请求先落)映射为 typed
// ALREADY_EXISTS,由调用方复读账本裁决重放/拒绝——本函数不做语义判断,
// 只诚实报告"键已被占用"。
func recordCatalogInstallLedger(ctx context.Context, db ControlDB, row catalogInstallLedgerRow) error {
	entryJS, err := catalogEntrySnapshot(row.Entry)
	if err != nil {
		return err
	}
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		return writeCatalogInstallLedgerTx(ctx, tx, row, entryJS)
	})
}

// writeCatalogInstallLedgerTx 是账本行的单事务写面(insert + RowsAffected
// 两段式 + 写后读回核对)。两个消费方:recordCatalogInstallLedger 的独立
// Mutate,与 installFromCatalogKeyed 的安装事务附加写(naslo-wcp1f——
// apps 行与账本行原子提交,crash 窗口不存在)。键撞 UNIQUE 映射为 typed
// ALREADY_EXISTS 逐字上抛,由调用方裁决;快照 marshal 由调用方在事务外
// 完成(昂贵计算不进写事务,lessons 原则 3)。
func writeCatalogInstallLedgerTx(ctx context.Context, tx *sql.Tx, row catalogInstallLedgerRow, entryJS string) error {
	n, err := opdb.New(tx).InsertAppCatalogInstall(ctx, opdb.InsertAppCatalogInstallParams{
		IdempotencyKey: row.IdempotencyKey, RequestHash: row.RequestHash,
		AppUid: row.AppUID, SourceUid: row.SourceUID, SourceKind: row.SourceKind,
		EntryJson: entryJS, CreatedAt: jsonx.FormatTime(row.CreatedAt),
	})
	if err != nil {
		return sqlite.MapUnique(err,
			fmt.Sprintf("catalog install idempotency key %q already has a recorded install", row.IdempotencyKey))
	}
	if n != 1 {
		return errsInternal(fmt.Sprintf("apps: record catalog install ledger affected %d rows, want 1", n))
	}
	observed, found, observedEntryJSON, err := readCatalogInstallLedger(ctx, tx, row.IdempotencyKey)
	if err != nil {
		return errsInternal(fmt.Sprintf("apps: record catalog install ledger %q: read-back failed: %v", row.IdempotencyKey, err))
	}
	if !found || observed.IdempotencyKey != row.IdempotencyKey || observed.RequestHash != row.RequestHash ||
		observed.AppUID != row.AppUID || observed.SourceUID != row.SourceUID || observed.SourceKind != row.SourceKind ||
		jsonx.FormatTime(observed.CreatedAt) != jsonx.FormatTime(row.CreatedAt) || observedEntryJSON != entryJS {
		return errsInternal(fmt.Sprintf("apps: record catalog install ledger %q: read-back differs from accepted values", row.IdempotencyKey))
	}
	return nil
}

// catalogEntrySnapshot 把条目冻结为账本快照(经 catalogEntryDoc 的钉死
// wire 形状——快照与源索引文档同一定形,不发明第二套)。
func catalogEntrySnapshot(e CatalogEntry) (string, error) {
	doc := catalogEntrySnapshotDoc{
		catalogEntryDoc: catalogEntryDoc{
			ID: e.ID, Name: e.Name, Description: e.Description,
			Icon: e.Icon, Version: e.Version, Compose: e.Compose,
		},
		Thumbnail:   e.Thumbnail,
		Screenshots: e.Screenshots,
	}
	for _, p := range e.Params {
		doc.Params = append(doc.Params, catalogParamDoc{
			Name: p.Name, Default: p.Default, Description: p.Description, Required: p.Required,
		})
	}
	if e.Entry != nil {
		doc.Entry = &catalogEntryPtDoc{Scheme: e.Entry.Scheme, Port: e.Entry.Port, Path: e.Entry.Path}
	}
	b, err := json.Marshal(doc)
	if err != nil {
		return "", fmt.Errorf("apps: snapshot catalog entry %s: %w", e.ID, err)
	}
	return string(b), nil
}

// catalogEntryFromSnapshot 复原账本快照。快照是安装时刻已准入的事实,
// 重放时经同一 validate() 复核;任何复原失败都是账本损坏——typed
// INTERNAL fail-closed,绝不把坏账本降级成"重新安装"。
func catalogEntryFromSnapshot(snapshot string) (CatalogEntry, error) {
	var doc catalogEntrySnapshotDoc
	if err := jsonx.DecodeStrict([]byte(snapshot), &doc); err != nil {
		return CatalogEntry{}, errsInternal(fmt.Sprintf("apps: catalog install entry snapshot is corrupt: %v", err))
	}
	entry, err := doc.catalogEntryDoc.validate()
	if err != nil {
		return CatalogEntry{}, errsInternal(fmt.Sprintf("apps: catalog install entry snapshot failed re-admission: %v", err))
	}
	for _, rawURL := range append([]string{doc.Thumbnail}, screenshotURLs(doc.Screenshots)...) {
		if rawURL == "" {
			continue
		}
		if err := validateSourceURL(rawURL); err != nil || len(rawURL) > MaxSourceURLBytes {
			return CatalogEntry{}, errsInternal("apps: catalog install entry snapshot contains an invalid asset URL")
		}
	}
	for _, screenshot := range doc.Screenshots {
		if len(screenshot.Alt) > MaxEntryDescriptionBytes || strings.ContainsRune(screenshot.Alt, 0) {
			return CatalogEntry{}, errsInternal("apps: catalog install entry snapshot contains invalid screenshot alt text")
		}
	}
	entry.Thumbnail = doc.Thumbnail
	entry.Screenshots = doc.Screenshots
	return entry, nil
}

type catalogEntrySnapshotDoc struct {
	catalogEntryDoc
	Thumbnail   string              `json:"thumbnail,omitempty"`
	Screenshots []CatalogScreenshot `json:"screenshots,omitempty"`
}

func screenshotURLs(screenshots []CatalogScreenshot) []string {
	urls := make([]string, len(screenshots))
	for i, screenshot := range screenshots {
		urls[i] = screenshot.URL
	}
	return urls
}
