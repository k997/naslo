package apps

// catalog.go — App catalog 骨架(naslo-6xx.3,architecture.md §7):
// Compose 源(官方+第三方 URL)+ thin metadata(图标/描述/默认参数)+
// 安装向导(普通模式选少量参数,高级模式查看/透传真实声明)。
//
// 逐字裁决及其在本文件的落点:
//
//   - §7"官方与第三方源在同一界面展示来源;不发明 Verified/Community
//     认证等级":kind(Official|ThirdParty)是**来源标注(provenance)**
//     ——谁策展的这个目录,不是安全等级。词汇只有这两个词;列表按
//     name 排序、刻意不按 kind 分组(同一界面,不排成等级);来源上
//     没有第三个词,条目上没有 verified/community 字段(钉测守护)。
//     Official 标注只能经 OriginSystem 进入(官方目录地址是装配/
//     naslo-6xx.4 的系统事实);经用户 API 添加的源一律落 ThirdParty
//     ——用户添加的 URL 天然是用户自策源,标注不许自封。
//
//   - §7"App Store 使用 Compose 与薄元数据":条目 = compose 原文 +
//     图标/描述/版本 + 少量声明参数 + 可选入口声明。**本文件的准入只到
//     "这是一份有界、无 NUL 的文本"**(naslo-bvc 起 compose 语义解析
//     统一经窄适配层,在 Service.Install 准入段执行,见 composecheck.go
//     ——索引/条目的拉取与准入面不做 YAML 语义解释,providers/container
//     的「compose 从不被本包解析」红线不动)。
//
//   - 参数注入形状(票面:"参数→compose 渲染或参数注入形状,不发明
//     新模板语言"):**compose 原生 .env 插值**。条目的 compose 用
//     compose 自己的 ${VAR} 插值语法引用参数;安装时 NAS 把参数写成
//     compose 文件同目录的 .env(KEY=VALUE,排序确定),compose 引擎
//     在 up 时自己做插值。理由:
//       * providers/container 以 `compose -f <file> -p <project> up`
//         拉起、不带 --project-directory(argv.go builder 钉死的形状),
//         compose 的项目目录默认取 compose 文件所在目录——.env 是引擎
//         原生读取的插值源,零 provider 改动、零模板逻辑进 NAS;
//       * compose 文件保持源头逐字节原文(指纹基线 = 源头原文,漂移
//         检测语义不变),参数值不进 compose 文件;
//       * 声明参数的 default 值活在 compose 声明自身(${VAR:-default}),
//         thin metadata 的 Default 只是给向导展示的镜像;用户不提供
//         参数时 NAS 不写 .env,引擎原生取声明默认——默认值只有一个
//         事实来源(compose 声明),不是两处。
//     高级模式 = 用户看过"真实声明"后透传自己的 compose 原文(安
//     装输入的 Compose 覆盖,逐字节放置,不改写)——§7"高级模式查看
//     真实声明"。
//
//   - URL 准入裁决(票面:"§7 有没有白名单裁决;没有就最小"):§7
//     没有 URL 白名单/校验的裁决,取最小:https-only(目录订阅是会
//     被安装成容器的代码来源,明文信道不做)+ URL 有界(2048 字节)
//     + host 非空 + 拒绝内嵌 userinfo(凭据不进 URL);索引文档尺寸
//     上限(默认 4 MiB),条目 compose 沿用域的 MaxComposeBytes 预算。
//     测试用注入的 *http.Client 打 httptest 本地源,不真连外网。
//
// 事务与错误纪律与包内其余文件同款:源 CRUD 单写事务 + RowsAffected
// 两段式(0 行从不当成功);拉取/解析/写 .env 全在写事务之外(lessons
// 原则 3);远程文档 DecodeStrict 严格解码(未知字段 fail-closed 拒绝
// ——目录骨架期钉死形状,源升级破坏兼容是显式事件,不是静默忽略);
// 错误经 internal/errs 类型化,不新增 wire 码。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"net/http"
	"net/url"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// 来源标注词汇(app_catalog_sources.kind)。只有这两个词:来源标注,
// 不是认证等级(§7;钉测守护这个集合)。
const (
	SourceOfficial   = "Official"   // 系统策展(装配/6xx.4 事实;OriginSystem 才可标注)
	SourceThirdParty = "ThirdParty" // 用户自策(API 添加的源一律落此词)
)

// 源准入_origin(谁在添加:决定 Official 标注是否可得)。
type CatalogOrigin int

const (
	// OriginUser:经用户 API 添加;kind 强制 ThirdParty(标注不许自封)。
	OriginUser CatalogOrigin = iota
	// OriginSystem:装配/系统集成写入;Official 标注仅此处可得。
	OriginSystem
)

// 布局与预算上限(形状纪律与包内同款:有界数据面,越界 typed 拒)。
const (
	// MaxSourceNameBytes / MaxSourceURLBytes bound a source row.
	MaxSourceNameBytes = 200
	MaxSourceURLBytes  = 2048
	// MaxCatalogIndexBytes caps one fetched index document (bounded data
	// plane: a "catalog" beyond this is outside the envelope).
	MaxCatalogIndexBytes = 4 << 20
	// envFileName is the compose-native interpolation source placed NEXT
	// to the managed compose file (the project directory is the compose
	// file's directory — providers/container argv 钉死的形状).
	envFileName = ".env"
	// MaxEnvFileBytes caps the rendered .env content.
	MaxEnvFileBytes = 64 << 10
	// MaxParamsPerInstall bounds the parameter map; MaxParamNameBytes /
	// MaxParamValueBytes bound one entry (name grammar below is compose's
	// own interpolation-variable grammar).
	MaxParamsPerInstall = 32
	MaxParamNameBytes   = 64
	MaxParamValueBytes  = 4096
	// thin metadata budgets (description/icon/version are presentation
	// fields; oversized metadata is outside the envelope).
	MaxEntryDescriptionBytes = 2000
	MaxEntryIconBytes        = MaxSourceURLBytes
	MaxEntryVersionBytes     = 64
	MaxEntryNameBytes        = MaxSourceNameBytes
)

// envNameRe is compose's own interpolation-variable grammar: a parameter
// name is an environment key, nothing else (不发明新模板语言的名字语法).
var envNameRe = regexp.MustCompile(`^[A-Za-z_][A-Za-z0-9_]*$`)

// entryIDRe pins the catalog entry id shape (a stable, URL-safe slug the
// source curates; install requests reference entries by it).
var entryIDRe = regexp.MustCompile(`^[a-z0-9][a-z0-9-]{0,63}$`)

// CatalogSource 是一条 app_catalog_sources 行。
type CatalogSource struct {
	UID string
	// Name 是展示名。
	Name string
	// Kind ∈ Official|ThirdParty——来源标注,不是认证等级(§7)。
	Kind string
	// URL 是目录索引文档地址(https-only)。
	URL       string
	CreatedAt time.Time
	// StoreID is empty for a legacy v1 source and becomes immutable after the
	// first completely verified v2 snapshot.
	StoreID string
}

// CatalogSourceSpec 是添加源的输入(origin 决定 Official 标注可得性)。
type CatalogSourceSpec struct {
	Name string
	URL  string
}

// CatalogParam 是条目声明的一个向导参数(thin metadata;default 的
// 事实来源是 compose 声明自身,这里是向导展示镜像)。
type CatalogParam struct {
	Name        string
	Default     string
	Description string
	// Required = 安装时必须提供(缺省时 typed 拒,不猜)。
	Required bool
}

// CatalogEntryPoint 是条目声明的访问入口(§7"Core 返回连接信息";
// 骨架面:源头策展人声明服务端口与路径,安装结果据此给出入口 URL
// 形状。观测端口/健康按需再扩 Runtime,同 Logs/Health 的最小充分
// 纪律——6xx.2 交接点)。
type CatalogEntryPoint struct {
	Scheme string // http|https
	Port   int    // 1..65535
	Path   string // "/"-前缀
}

// CatalogEntry 是从源拉取解析出的一个条目(thin metadata + compose
// 原文;不落库,每次现拉)。
type CatalogEntry struct {
	ID          string
	Name        string
	Description string
	// Icon is an optional display URL; v2 icon bytes are verified before the URL is returned.
	Icon string
	// Thumbnail 和 Screenshots are verified v2 raster assets. v1 entries
	// leave them empty.
	Thumbnail   string
	Screenshots []CatalogScreenshot
	Version     string
	// Compose 是 compose 原文(安装时逐字节放置,不改写)。
	Compose string
	// Params 是向导声明参数(普通模式:少量参数;高级模式:compose 原文)。
	Params []CatalogParam
	// Entry 是可选访问入口声明(nil = 条目未声明入口,如实呈现)。
	Entry *CatalogEntryPoint
}

// CatalogScreenshot is an ordered v2 screenshot with its localized alt text.
type CatalogScreenshot struct {
	URL string `json:"url"`
	Alt string `json:"alt,omitempty"`
}

// catalogIndexDoc 是目录索引文档的 wire 形状(DecodeStrict:未知字段
// fail-closed 拒绝——骨架期钉死文档形状)。
type catalogIndexDoc struct {
	Entries []catalogEntryDoc `json:"entries"`
}

type catalogEntryDoc struct {
	ID          string             `json:"id"`
	Name        string             `json:"name"`
	Description string             `json:"description,omitempty"`
	Icon        string             `json:"icon,omitempty"`
	Version     string             `json:"version,omitempty"`
	Compose     string             `json:"compose"`
	Params      []catalogParamDoc  `json:"params,omitempty"`
	Entry       *catalogEntryPtDoc `json:"entry,omitempty"`
}

type catalogParamDoc struct {
	Name        string `json:"name"`
	Default     string `json:"default,omitempty"`
	Description string `json:"description,omitempty"`
	Required    bool   `json:"required,omitempty"`
}

type catalogEntryPtDoc struct {
	Scheme string `json:"scheme"`
	Port   int    `json:"port"`
	Path   string `json:"path"`
}

// CatalogInstallSpec 是安装向导的输入(普通模式:Params;高级模式:
// Compose 覆盖 = 用户透传的真实声明)。
type CatalogInstallSpec struct {
	SourceUID string
	EntryID   string
	// Name 覆盖展示名;空 = 条目名。
	Name string
	// Params 是普通模式选择的参数值;键必须是条目声明过的参数名。
	Params map[string]string
	// Compose 是高级模式的 compose 原文透传;空 = 条目原文。
	Compose string
	// CustomDataDir 可选(与 InstallSpec 同语义,§7 默认布局可换已有路径)。
	CustomDataDir string
	// Volumes 是可选的数据映射声明批(naslo-0g55d,QNA 02 F6=A:Generic
	// 安装时选择 Storage Space/Shared Folder;稳定产品引用,与 InstallSpec
	// .Volumes 同形状同预算,域准入逐条校验、同事务落行)。
	Volumes []VolumeSpec
	// AcceptSecurityDeviations 是高级模式 compose 覆盖里的高危安全姿态
	// 豁免开关(naslo-41uf1,InstallSpec 同名字段同语义)。
	AcceptSecurityDeviations bool
	// IdempotencyKey 可选幂等键(naslo-6p6;HTTP 面从 Idempotency-Key 头
	// 强制注入,空 = 无键直装,operation.New 的既有语义)。非空时安装经
	// catalog_ledger.go 的账本:同键同 canonical 形状重放接回原 apps 行,
	// 同键异形状 typed IDEMPOTENCY_KEY_REUSED。
	IdempotencyKey string
	// LocalePreference is the Accept-Language value used to select exact
	// catalog locale tags; an unsupported or untranslated locale falls back
	// to the source's declared default locale.
	LocalePreference string
}

// CatalogInstallResult 是向导安装的结果:产品记录 + 呈现面(条目与
// 来源标注;入口 URL 形状由传输面用请求 host 组装,域不猜主机名)。
type CatalogInstallResult struct {
	App    App
	Entry  CatalogEntry
	Source CatalogSource
}

// CatalogDeps 是 catalog 的装配注入面。
type CatalogDeps struct {
	// Service 是安装路径(向导最终走 Install 的三段纪律)。
	Service *Service
	// HTTPClient 拉取索引用;nil → 带 30s 超时的默认客户端。测试注入
	// httptest 的本地客户端(不真连外网)。
	HTTPClient *http.Client
	// Now 铸时间戳;nil → time.Now。
	Now func() time.Time
	// MaxIndexBytes 覆盖索引文档预算;0 → MaxCatalogIndexBytes。
	MaxIndexBytes int
}

// Catalog 是 App catalog 骨架的域面:源 CRUD + 索引拉取解析 + 安装
// 向导。安装经由 Service.Install(单一安装路径;来源词汇归 catalog,
// 产品记录归 apps——6xx.2 交接点)。
type Catalog struct {
	svc           *Service
	client        *http.Client
	now           func() time.Time
	maxIndexBytes int
}

// NewCatalog 接线 catalog。Service 必填(fail-closed;没有安装路径的
// catalog 不允许存在)。
func NewCatalog(deps CatalogDeps) (*Catalog, error) {
	if deps.Service == nil {
		return nil, errs.E(errs.CodeInternal, "apps: catalog requires the app service")
	}
	client := deps.HTTPClient
	if client == nil {
		client = &http.Client{Timeout: 30 * time.Second}
	}
	// https-only 是源的准入裁决,重定向不得绕过它(2026-10-05 审查
	// 裁决):Go 默认 client 会跟随 3xx 降级到明文 http 或跳到带
	// userinfo 的 URL,索引就可能经准入从未批准的信道送达——而目录
	// 订阅是会被安装成容器的代码来源。每一跳都在此重过同一词汇
	// (typed 拒绝);注入 client 已带的 CheckRedirect 在本门之后保留。
	baseRedirect := client.CheckRedirect
	client.CheckRedirect = func(req *http.Request, via []*http.Request) error {
		if err := validateSourceURL(req.URL.String()); err != nil {
			return err
		}
		if baseRedirect != nil {
			return baseRedirect(req, via)
		}
		return nil
	}
	now := deps.Now
	if now == nil {
		now = time.Now
	}
	maxIndex := deps.MaxIndexBytes
	if maxIndex == 0 {
		maxIndex = MaxCatalogIndexBytes
	}
	return &Catalog{svc: deps.Service, client: client, now: now, maxIndexBytes: maxIndex}, nil
}

// --- 源 CRUD ---------------------------------------------------------------

// AddSource 订阅一个目录源。OriginUser 强制 ThirdParty 标注(用户添加
// 的 URL 天然用户自策;Official 不许自封);OriginSystem 是装配/6xx.4
// 的官方源接缝。同 URL 重复订阅是确定性冲突(typed ALREADY_EXISTS,
// UNIQUE 承载,TOCTOU-proof)。
func (c *Catalog) AddSource(ctx context.Context, spec CatalogSourceSpec, origin CatalogOrigin, callers ...AuditContext) (CatalogSource, error) {
	spec.Name = strings.TrimSpace(spec.Name)
	switch {
	case spec.Name == "":
		return CatalogSource{}, errs.E(errs.CodeSchemaInvalid, "source name must not be empty", "field", "name")
	case len(spec.Name) > MaxSourceNameBytes:
		return CatalogSource{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("source name exceeds the %d-byte budget", MaxSourceNameBytes), "field", "name")
	}
	if err := validateSourceURL(spec.URL); err != nil {
		return CatalogSource{}, err
	}
	kind := SourceThirdParty
	if origin == OriginSystem {
		kind = SourceOfficial
	}
	s := CatalogSource{
		UID:       ids.NewUID("appsrc-"),
		Name:      spec.Name,
		Kind:      kind,
		URL:       spec.URL,
		CreatedAt: c.now(),
	}
	if err := c.svc.db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).InsertAppCatalogSource(ctx, opdb.InsertAppCatalogSourceParams{
			ID: s.UID, Name: s.Name, Kind: s.Kind, Url: s.URL,
			CreatedAt: jsonx.FormatTime(s.CreatedAt),
		})
		if err != nil {
			return sqlite.MapUnique(err,
				fmt.Sprintf("catalog source %q is already subscribed", spec.URL))
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("apps: insert catalog source affected %d rows, want 1", n))
		}
		stored, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetAppCatalogSourceByID(ctx, s.UID)
		if err != nil {
			return errsInternal(fmt.Sprintf("apps: insert catalog source %s: read-back failed: %v", s.UID, err))
		}
		observed, err := catalogSourceFromDBRow(stored)
		if err != nil {
			return err
		}
		if observed.UID != s.UID || observed.Name != s.Name || observed.Kind != s.Kind ||
			observed.URL != s.URL || observed.StoreID != s.StoreID ||
			jsonx.FormatTime(observed.CreatedAt) != jsonx.FormatTime(s.CreatedAt) {
			return errsInternal(fmt.Sprintf("apps: insert catalog source %s: read-back differs from accepted values", s.UID))
		}
		s = observed
		return appendAppsAuditTx(ctx, tx, appsAuditCaller(callers), auditActionAppCatalogSourceAdd, s.UID, auditResultOK,
			map[string]string{
				"phase": "completed", "source_kind": s.Kind, "source_origin": catalogSourceOrigin(s.URL),
			})
	}); err != nil {
		return CatalogSource{}, err
	}
	return s, nil
}

// RemoveSource 取消订阅。零行是 typed NOT_FOUND(移除不是可重复授予);
// 已从该源安装的应用是独立产品记录,不受影响。
func (c *Catalog) RemoveSource(ctx context.Context, uid string) error {
	caller := AuditContext{Source: auditSourceUnknown}
	return c.RemoveSourceAudited(ctx, uid, caller)
}

// RemoveSourceAudited is the authenticated management path. It reads the
// source facts before deletion and commits them with the deletion event.
func (c *Catalog) RemoveSourceAudited(ctx context.Context, uid string, caller AuditContext) error {
	return c.svc.db.Mutate(ctx, func(tx *sql.Tx) error {
		priorRow, err := opdb.New(sqlite.ReadOnly{Querier: tx}).GetAppCatalogSourceByID(ctx, uid)
		if errors.Is(err, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "no such catalog source", "uid", uid)
		}
		if err != nil {
			return fmt.Errorf("apps: load catalog source before removal: %w", err)
		}
		prior, err := catalogSourceFromDBRow(priorRow)
		if err != nil {
			return err
		}
		n, err := opdb.New(tx).DeleteAppCatalogSource(ctx, uid)
		if err != nil {
			return fmt.Errorf("apps: remove catalog source: %w", err)
		}
		if n != 1 {
			if n != 0 {
				return errsInternal(fmt.Sprintf("apps: remove catalog source affected %d rows, want 1", n))
			}
			return errs.E(errs.CodeNotFound, "no such catalog source", "uid", uid)
		}
		_, err = opdb.New(sqlite.ReadOnly{Querier: tx}).GetAppCatalogSourceByID(ctx, uid)
		if err == nil {
			return errsInternal(fmt.Sprintf("apps: removed catalog source %s remains after delete", uid))
		}
		if !errors.Is(err, sql.ErrNoRows) {
			return errsInternal(fmt.Sprintf("apps: remove catalog source %s: absence read-back failed: %v", uid, err))
		}
		return appendAppsAuditTx(ctx, tx, caller, auditActionAppCatalogSourceRemove, prior.UID, auditResultOK,
			map[string]string{
				"phase": "completed", "source_kind": prior.Kind, "source_origin": catalogSourceOrigin(prior.URL),
			})
	})
}

func catalogSourceOrigin(raw string) string {
	u, err := url.Parse(raw)
	if err != nil || u.Scheme == "" || u.Hostname() == "" {
		return ""
	}
	host := u.Hostname()
	if strings.Contains(host, ":") {
		host = "[" + host + "]"
	}
	if port := u.Port(); port != "" {
		return u.Scheme + "://" + host + ":" + port
	}
	// 无端口的 https 记有效缺省 443;其他词形(现行准入已拒 https 外
	// 的一切 scheme,仅历史遗留行可携带)不发明端口——错误的端点事实
	// 比缺席更糟(naslo-88ok)。
	if u.Scheme == "https" {
		return u.Scheme + "://" + host + ":443"
	}
	return u.Scheme + "://" + host
}

// ListSources 返回全部源,按 name 排序——刻意不按 kind 分组/排前:
// 官方与第三方在同一界面展示来源,不排成等级(§7)。
func (c *Catalog) ListSources(ctx context.Context) ([]CatalogSource, error) {
	var out []CatalogSource
	err := c.svc.db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListAppCatalogSources(ctx)
		if err != nil {
			return fmt.Errorf("apps: list catalog sources: %w", err)
		}
		for _, row := range rows {
			s, err := catalogSourceFromDBRow(row)
			if err != nil {
				return err
			}
			out = append(out, s)
		}
		return nil
	})
	return out, err
}

// validateSourceURL pins the URL admission ruling (最小:https-only +
// 有界 + host 非空 + 拒绝内嵌凭据;§7 无白名单裁决,见文件头注)。
func validateSourceURL(raw string) error {
	switch {
	case raw == "":
		return errs.E(errs.CodeSchemaInvalid, "source url is required", "field", "url")
	case len(raw) > MaxSourceURLBytes:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("source url exceeds the %d-byte budget", MaxSourceURLBytes), "field", "url")
	case strings.ContainsRune(raw, 0):
		return errs.E(errs.CodeSchemaInvalid, "source url must not contain NUL", "field", "url")
	}
	u, err := url.Parse(raw)
	if err != nil {
		return errs.E(errs.CodeSchemaInvalid, "source url is not parseable", "field", "url")
	}
	switch {
	case u.Scheme != "https":
		return errs.E(errs.CodeSchemaInvalid, "source url must be https", "field", "url")
	case u.Host == "":
		return errs.E(errs.CodeSchemaInvalid, "source url must name a host", "field", "url")
	case u.User != nil:
		return errs.E(errs.CodeSchemaInvalid, "source url must not embed credentials", "field", "url")
	}
	return nil
}

// --- 索引拉取与解析 ---------------------------------------------------------

// FetchIndex 拉取并解析一个源的目录索引(每次现拉,不落库不缓存:
// 源头改了就是改了)。全部错误 typed:源不存在 NOT_FOUND;上游不可读
// DEPENDENCY_BLOCKED(逐字带状态码,不折叠);越界 PAYLOAD_TOO_LARGE;
// 形状违规 SCHEMA_INVALID。返回按 ID 稳定排序(同一文档,同一顺序)。
func (c *Catalog) FetchIndex(ctx context.Context, sourceUID string) ([]CatalogEntry, error) {
	return c.FetchIndexLocale(ctx, sourceUID, "")
}

// FetchIndexLocale selects a v2 translation using exact locale tags from an
// Accept-Language-style preference list. An empty preference uses the
// catalog's default locale. The v1 wire shape and values are unchanged.
func (c *Catalog) FetchIndexLocale(ctx context.Context, sourceUID, localePreference string) ([]CatalogEntry, error) {
	src, err := c.getSource(ctx, sourceUID)
	if err != nil {
		return nil, err
	}
	return c.fetchIndexForLocale(ctx, src, localePreference)
}

// fetchIndexFor 是 FetchIndex 的已观察源半边:GetEntry 传入自己已读的
// 同一行,避免源行双读(naslo-d1a 项17)。
func (c *Catalog) fetchIndexFor(ctx context.Context, src CatalogSource) ([]CatalogEntry, error) {
	return c.fetchIndexForLocale(ctx, src, "")
}

func (c *Catalog) fetchIndexForLocale(ctx context.Context, src CatalogSource, localePreference string) ([]CatalogEntry, error) {
	req, err := http.NewRequestWithContext(ctx, http.MethodGet, src.URL, nil)
	if err != nil {
		return nil, errs.E(errs.CodeSchemaInvalid, "catalog source url is not requestable", "field", "url")
	}
	resp, err := c.client.Do(req)
	if err != nil {
		return nil, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("catalog source %q is unreadable: %v", src.Name, err), "uid", src.UID)
	}
	defer func() { _ = resp.Body.Close() }()
	if resp.StatusCode < 200 || resp.StatusCode > 299 {
		return nil, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("catalog source answered HTTP %d", resp.StatusCode), "uid", src.UID, "status", fmt.Sprint(resp.StatusCode))
	}
	body, tooLarge, err := readCatalogHTTPBody(resp, int64(c.maxIndexBytes))
	if err != nil {
		return nil, errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("catalog source %q body unreadable: %v", src.Name, err), "uid", src.UID)
	}
	if tooLarge {
		return nil, errs.E(errs.CodePayloadTooLarge,
			fmt.Sprintf("catalog index exceeds the %d-byte budget", c.maxIndexBytes), "uid", src.UID)
	}
	indexURL := req.URL
	if resp.Request != nil && resp.Request.URL != nil {
		indexURL = resp.Request.URL
	}
	return c.parseCatalogIndex(ctx, src, body, localePreference, indexURL)
}

// GetEntry 取一个条目(向导详情/高级模式展示真实声明)。缺席是 typed
// NOT_FOUND(如实:源头此刻没有这个条目)。源行只读一次(naslo-d1a
// 项17:原先 getSource + FetchIndex 各读一行,同一行双读)。
func (c *Catalog) GetEntry(ctx context.Context, sourceUID, entryID string) (CatalogEntry, CatalogSource, error) {
	return c.GetEntryLocale(ctx, sourceUID, entryID, "")
}

// GetEntryLocale is GetEntry with v2 localization selected from the supplied
// exact locale preference list.
func (c *Catalog) GetEntryLocale(ctx context.Context, sourceUID, entryID, localePreference string) (CatalogEntry, CatalogSource, error) {
	src, err := c.getSource(ctx, sourceUID)
	if err != nil {
		return CatalogEntry{}, CatalogSource{}, err
	}
	entries, err := c.fetchIndexForLocale(ctx, src, localePreference)
	if err != nil {
		return CatalogEntry{}, CatalogSource{}, err
	}
	for _, e := range entries {
		if e.ID == entryID {
			return e, src, nil
		}
	}
	return CatalogEntry{}, CatalogSource{}, errs.E(errs.CodeNotFound,
		fmt.Sprintf("catalog source %q declares no entry %q", src.Name, entryID), "entryId", entryID)
}

// getSource 载入一条源行(缺席 typed NOT_FOUND;corrupt kind fail-closed)。
func (c *Catalog) getSource(ctx context.Context, uid string) (CatalogSource, error) {
	var s CatalogSource
	err := c.svc.db.Read(ctx, func(q sqlite.Querier) error {
		row, scanErr := opdb.New(sqlite.ReadOnly{Querier: q}).GetAppCatalogSourceByID(ctx, uid)
		if errors.Is(scanErr, sql.ErrNoRows) {
			return errs.E(errs.CodeNotFound, "no such catalog source", "uid", uid)
		}
		if scanErr != nil {
			return fmt.Errorf("apps: load catalog source %s: %w", uid, scanErr)
		}
		s, scanErr = catalogSourceFromDBRow(row)
		if scanErr != nil {
			return scanErr
		}
		return nil
	})
	return s, err
}

func catalogSourceFromDBRow(row opdb.AppCatalogSource) (CatalogSource, error) {
	s := CatalogSource{UID: row.ID, Name: row.Name, Kind: row.Kind, URL: row.Url, StoreID: row.StoreID}
	switch s.Kind {
	case SourceOfficial, SourceThirdParty:
	default:
		return CatalogSource{}, errsInternal(fmt.Sprintf("apps: catalog source %s has corrupt kind %q", s.UID, s.Kind))
	}
	if s.StoreID != "" && !entryIDRe.MatchString(s.StoreID) {
		return CatalogSource{}, errsInternal(fmt.Sprintf("apps: catalog source %s has corrupt store_id %q", s.UID, s.StoreID))
	}
	var err error
	s.CreatedAt, err = jsonx.ParseTime(row.CreatedAt)
	if err != nil {
		return CatalogSource{}, errsInternal(fmt.Sprintf("apps: catalog source %s has corrupt created_at %q", s.UID, row.CreatedAt))
	}
	return s, nil
}

// validate 准入一个条目文档(thin metadata 各字段的形状预算;compose
// 只到"有界、无 NUL"的准入层,不做语义解释)。
func (d catalogEntryDoc) validate() (CatalogEntry, error) {
	e := CatalogEntry{
		ID:          d.ID,
		Name:        strings.TrimSpace(d.Name),
		Description: d.Description,
		Icon:        d.Icon,
		Version:     d.Version,
		Compose:     d.Compose,
	}
	switch {
	case !entryIDRe.MatchString(e.ID):
		return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog entry id %q is outside the pinned grammar", e.ID), "field", "id")
	case e.Name == "":
		return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog entry %s has no name", e.ID), "field", "name")
	case len(e.Name) > MaxEntryNameBytes:
		return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog entry %s name exceeds the %d-byte budget", e.ID, MaxEntryNameBytes), "field", "name")
	case len(e.Description) > MaxEntryDescriptionBytes:
		return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog entry %s description exceeds the %d-byte budget", e.ID, MaxEntryDescriptionBytes), "field", "description")
	case len(e.Icon) > MaxEntryIconBytes:
		return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog entry %s icon exceeds the %d-byte budget", e.ID, MaxEntryIconBytes), "field", "icon")
	case len(e.Version) > MaxEntryVersionBytes:
		return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog entry %s version exceeds the %d-byte budget", e.ID, MaxEntryVersionBytes), "field", "version")
	}
	if e.Icon != "" {
		if err := validateSourceURL(e.Icon); err != nil {
			return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog entry %s icon must be an https url", e.ID), "field", "icon")
		}
	}
	switch {
	case e.Compose == "":
		return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog entry %s has no compose declaration", e.ID), "field", "compose")
	case strings.ContainsRune(e.Compose, 0):
		return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog entry %s compose must not contain NUL", e.ID), "field", "compose")
	case len(e.Compose) > MaxComposeBytes:
		return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog entry %s compose exceeds the %d-byte budget", e.ID, MaxComposeBytes), "field", "compose")
	}
	if len(d.Params) > MaxParamsPerInstall {
		return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("catalog entry %s declares %d params, budget is %d", e.ID, len(d.Params), MaxParamsPerInstall),
			"field", "params")
	}
	seen := map[string]struct{}{}
	for _, p := range d.Params {
		switch {
		case !envNameRe.MatchString(p.Name):
			return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog entry %s param name %q is outside the compose variable grammar", e.ID, p.Name), "field", "params")
		case len(p.Name) > MaxParamNameBytes:
			return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog entry %s param name exceeds the %d-byte budget", e.ID, MaxParamNameBytes), "field", "params")
		case len(p.Default) > MaxParamValueBytes:
			return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog entry %s param default exceeds the %d-byte budget", e.ID, MaxParamValueBytes), "field", "params")
		case strings.ContainsAny(p.Default, "\x00\n"):
			return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog entry %s param default must not contain NUL or newline", e.ID), "field", "params")
		case len(p.Description) > MaxEntryDescriptionBytes:
			return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog entry %s param description exceeds the %d-byte budget", e.ID, MaxEntryDescriptionBytes), "field", "params")
		}
		if _, dup := seen[p.Name]; dup {
			return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog entry %s declares param %q twice", e.ID, p.Name), "field", "params")
		}
		seen[p.Name] = struct{}{}
		e.Params = append(e.Params, CatalogParam{
			Name: p.Name, Default: p.Default, Description: p.Description, Required: p.Required,
		})
	}
	if d.Entry != nil {
		switch d.Entry.Scheme {
		case "http", "https":
		default:
			return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog entry %s entry scheme must be http or https", e.ID), "field", "entry")
		}
		if d.Entry.Port < 1 || d.Entry.Port > 65535 {
			return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog entry %s entry port must be 1..65535", e.ID), "field", "entry")
		}
		if !strings.HasPrefix(d.Entry.Path, "/") || len(d.Entry.Path) > MaxSourceURLBytes {
			return CatalogEntry{}, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("catalog entry %s entry path must be a \"/\"-prefixed bounded path", e.ID), "field", "entry")
		}
		e.Entry = &CatalogEntryPoint{Scheme: d.Entry.Scheme, Port: d.Entry.Port, Path: d.Entry.Path}
	}
	return e, nil
}

// --- 安装向导 ---------------------------------------------------------------

// InstallFromCatalog 是安装向导的域面:从源条目安装一个 Generic 应用。
//
//	普通模式:Params 提供声明参数的值 → 渲染为 compose 同目录 .env
//	(引擎原生插值;声明了 Required 而未提供的值 typed 拒);
//	高级模式:Compose 非空 = 用户看过真实声明后的原文透传(逐字节
//	放置,不改写;来源 compose 被覆盖是用户的显式输入,不是 NAS 行为)。
//
// 幂等(naslo-6p6):spec.IdempotencyKey 非空时经安装账本
// (catalog_ledger.go)——同键同 canonical 形状重放接回原 apps 行(响应
// 丢失后的重试与首次执行同一应答,重复不扩影响),同键异形状 typed
// IDEMPOTENCY_KEY_REUSED;键检查先于任何执行(回源取条目、落盘、装容器
// 都不发生)。空键 = 无键直装(HTTP 面已强制键,空键只属非 HTTP 调用方,
// operation.New 同语义)。
//
// 安装本体走 Service.Install(三段纪律:compose 放置 + .env 放置在事务
// 外,单写事务落 apps 行;失败补偿沿 Install 既有路径——.env 在托管
// compose 目录内,随目录一起补偿)。来源标注留在 catalog(源行),不
// 进 apps 行:安装完成后应用是独立产品记录(票面词汇:来源词汇归
// catalog,Install 的来源词汇=Kind,归 apps)。
func (c *Catalog) InstallFromCatalog(ctx context.Context, spec CatalogInstallSpec, callers ...AuditContext) (CatalogInstallResult, error) {
	caller := appsAuditCaller(callers)
	if spec.IdempotencyKey == "" {
		return c.installFromCatalogOnce(ctx, spec, caller)
	}
	return c.installFromCatalogKeyed(ctx, spec, caller)
}

// installFromCatalogKeyed 是带键安装:账本检查先于一切执行;结局与
// apps 行在同一单写事务内原子落账(naslo-wcp1f)——「安装提交后、账本
// 前」的 crash 窗口不存在:要么两行都在(重试按重放接回),要么都不在
// (重试全新安装)。名字占用(ALREADY_EXISTS)在带键路径下先复读账本
// ——并发同键的赢家落账后,输家的安装事务在账本 UNIQUE 处整体回滚
// (不再泄漏残余应用行),按重放接回同一行(operation 语义:重放先于
// 占用);账本确无此键的名字占用逐字透传(诚实:无证据表明那是本键装
// 的,绝不冒认)。
func (c *Catalog) installFromCatalogKeyed(ctx context.Context, spec CatalogInstallSpec, caller AuditContext) (CatalogInstallResult, error) {
	hash, err := catalogInstallRequestHash(spec)
	if err != nil {
		return CatalogInstallResult{}, err
	}
	row, found, err := lookupCatalogInstallLedger(ctx, c.svc.db, spec.IdempotencyKey)
	if err != nil {
		return CatalogInstallResult{}, err
	}
	if found {
		if row.RequestHash != hash {
			return CatalogInstallResult{}, errs.E(errs.CodeIdempotencyKeyReused,
				fmt.Sprintf("idempotency key %q was already used for a different catalog install request", spec.IdempotencyKey),
				"field", "Idempotency-Key")
		}
		return c.replayCatalogInstall(ctx, row)
	}
	// 同事务账本写面:entry 快照在解析段冻结,app uid 由事务回调携带;
	// 快照 marshal 在事务外完成(昂贵计算不进写事务,lessons 原则 3)。
	r, err := c.resolveCatalogInstall(ctx, spec, caller)
	if err != nil {
		return CatalogInstallResult{}, err
	}
	entryJS, err := catalogEntrySnapshot(r.entry)
	if err != nil {
		return CatalogInstallResult{}, err
	}
	res, err := c.installResolvedCatalog(ctx, spec, r, func(app App, tx *sql.Tx) error {
		return writeCatalogInstallLedgerTx(ctx, tx, catalogInstallLedgerRow{
			IdempotencyKey: spec.IdempotencyKey,
			RequestHash:    hash,
			AppUID:         app.UID,
			SourceUID:      r.src.UID,
			SourceKind:     r.src.Kind,
			Entry:          r.entry,
			CreatedAt:      c.now(),
		}, entryJS)
	})
	if err != nil {
		var e *errs.Error
		if errors.As(err, &e) && e.Code == errs.CodeAlreadyExists {
			// 占用复读:账本键占用(并发同键赢家的整体回滚)——同形状
			// 重放接回先落账的行,异形状 typed KEY_REUSED(键被复用于
			// 不同请求);纯名字占用查无账本行,占用是真实占用,逐字
			// 透传(无证据不冒认)。
			row2, found2, lerr := lookupCatalogInstallLedger(ctx, c.svc.db, spec.IdempotencyKey)
			if lerr != nil {
				return CatalogInstallResult{}, lerr
			}
			if found2 && row2.RequestHash != hash {
				return CatalogInstallResult{}, errs.E(errs.CodeIdempotencyKeyReused,
					fmt.Sprintf("idempotency key %q was already used for a different catalog install request", spec.IdempotencyKey),
					"field", "Idempotency-Key")
			}
			if found2 {
				return c.replayCatalogInstall(ctx, row2)
			}
		}
		return CatalogInstallResult{}, err
	}
	return res, nil
}

// replayCatalogInstall 接回账本行记录的安装结局:原 apps 行(GetApp 连
// 卸载行也读——重放如实呈现行的当前状态,不伪称活跃,更不二次安装)+
// 账本里的来源标注与条目快照(不回源重拉)。账本指向的 apps 行物理缺席
// 是损坏状态,typed INTERNAL fail-closed——绝不静默重装覆盖它。
func (c *Catalog) replayCatalogInstall(ctx context.Context, row catalogInstallLedgerRow) (CatalogInstallResult, error) {
	app, err := c.svc.GetApp(ctx, row.AppUID)
	if err != nil {
		var e *errs.Error
		if errors.As(err, &e) && e.Code == errs.CodeNotFound {
			return CatalogInstallResult{}, errsInternal(
				fmt.Sprintf("apps: catalog install ledger points at missing app row %s", row.AppUID))
		}
		return CatalogInstallResult{}, err
	}
	return CatalogInstallResult{
		App:    app,
		Entry:  row.Entry,
		Source: CatalogSource{UID: row.SourceUID, Kind: row.SourceKind},
	}, nil
}

// installFromCatalogOnce 是无键安装本体(键分发前的既有路径,可变参为空
// = 无同事务附加写面,行为逐字保留)。
func (c *Catalog) installFromCatalogOnce(ctx context.Context, spec CatalogInstallSpec, caller AuditContext, txExt ...installTxExt) (CatalogInstallResult, error) {
	r, err := c.resolveCatalogInstall(ctx, spec, caller)
	if err != nil {
		return CatalogInstallResult{}, err
	}
	return c.installResolvedCatalog(ctx, spec, r, txExt...)
}

// resolvedCatalogInstall 是安装前解析产物(条目/来源/展示名/参数/审计)。
// keyed 路径在解析与执行之间构造同事务账本写面(entry 快照在手,app uid
// 由事务回调携带)——拆两段让账本行拿得到条目快照,又不重复回源。
type resolvedCatalogInstall struct {
	entry  CatalogEntry
	src    CatalogSource
	name   string
	params map[string]string
	audit  appInstallAudit
}

// resolveCatalogInstall 做安装前的全部只读解析:条目回源定形、展示名
// 决定、参数对齐渲染、审计详情。零盘面/库写入,失败 typed 拒绝零副作用。
func (c *Catalog) resolveCatalogInstall(ctx context.Context, spec CatalogInstallSpec, caller AuditContext) (resolvedCatalogInstall, error) {
	entry, src, err := c.GetEntryLocale(ctx, spec.SourceUID, spec.EntryID, spec.LocalePreference)
	if err != nil {
		return resolvedCatalogInstall{}, err
	}
	name := strings.TrimSpace(spec.Name)
	if name == "" {
		name = entry.Name
	}
	params, err := resolveInstallParams(entry, spec.Params)
	if err != nil {
		return resolvedCatalogInstall{}, err
	}
	audit := appInstallAudit{
		caller: caller,
		details: map[string]string{
			"source_ref": src.UID,
			"app_kind":   KindGeneric,
		},
	}
	if entry.Version != "" {
		audit.details["target_version"] = entry.Version
	}
	return resolvedCatalogInstall{entry: entry, src: src, name: name, params: params, audit: audit}, nil
}

// installResolvedCatalog 执行已解析的安装:compose/.env 放置(事务外)+
// apps 行单写事务(可选同事务附加写面)。高级模式的 compose 覆盖在此
// 落定——真实声明的用户透传,逐字节放置不改写。
func (c *Catalog) installResolvedCatalog(ctx context.Context, spec CatalogInstallSpec, r resolvedCatalogInstall, txExt ...installTxExt) (CatalogInstallResult, error) {
	compose := r.entry.Compose
	if spec.Compose != "" {
		compose = spec.Compose // 高级模式:真实声明的用户透传
	}
	app, err := c.svc.installWithAudit(ctx, InstallSpec{
		Name:                     r.name,
		Kind:                     KindGeneric,
		ComposeContent:           compose,
		Params:                   r.params,
		CustomDataDir:            spec.CustomDataDir,
		Volumes:                  spec.Volumes,
		AcceptSecurityDeviations: spec.AcceptSecurityDeviations,
	}, r.audit, txExt...)
	if err != nil {
		return CatalogInstallResult{}, err
	}
	return CatalogInstallResult{App: app, Entry: r.entry, Source: r.src}, nil
}

// resolveInstallParams 对齐声明与提供:未声明键 typed 拒(向导不给
// 编外参数开口);Required 而未提供/提供空 typed 拒(不猜不默认);
// 提供值有界、无 NUL/换行(.env 的 KEY=VALUE 行形状)。未提供的可选
// 参数不进 .env——compose 声明的 ${VAR:-default} 原生兜底,默认值只有
// 一个事实来源。
func resolveInstallParams(entry CatalogEntry, provided map[string]string) (map[string]string, error) {
	if len(provided) > MaxParamsPerInstall {
		return nil, errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("%d params provided, budget is %d", len(provided), MaxParamsPerInstall), "field", "params")
	}
	declared := map[string]CatalogParam{}
	for _, p := range entry.Params {
		declared[p.Name] = p
	}
	out := make(map[string]string, len(provided))
	for name, value := range provided {
		p, ok := declared[name]
		if !ok {
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param %q is not declared by catalog entry %s", name, entry.ID), "field", "params", "name", name)
		}
		switch {
		case strings.ContainsRune(value, 0):
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param %q must not contain NUL", name), "field", "params", "name", name)
		case strings.ContainsAny(value, "\r\n"):
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param %q must not contain newlines (one KEY=VALUE per line)", name), "field", "params", "name", name)
		case len(value) > MaxParamValueBytes:
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param %q exceeds the %d-byte budget", name, MaxParamValueBytes), "field", "params", "name", name)
		case p.Required && strings.TrimSpace(value) == "":
			return nil, errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param %q is required by catalog entry %s", name, entry.ID), "field", "params", "name", name)
		}
		out[name] = value
	}
	for _, p := range entry.Params {
		if p.Required {
			if _, ok := out[p.Name]; !ok {
				return nil, errs.E(errs.CodeSchemaInvalid,
					fmt.Sprintf("param %q is required by catalog entry %s", p.Name, entry.ID), "field", "params", "name", p.Name)
			}
		}
	}
	return out, nil
}

// --- 参数注入:compose 原生 .env --------------------------------------------

// buildEnvFile renders the KEY=VALUE document, keys sorted (同一参数集,
// 同一字节;指纹/盘面断言确定)。空 map 渲染为空串(调用方对空 map
// 不落盘:声明默认由 compose 原生兜底)。
//
// 值一律单引号包裹并转义内嵌单引号(' → \';2026-10-05 审查裁决,
// naslo-7uztq 修正转义词形):compose 的 dotenv 文法对裸值会剥首尾空白、
// 把 “ #”之后当行内注释、对引号开头的值重新按引号语义解释——用户在
// 向导里输入的密码/端口会被静默改写。单引号值是逐字面量(无插值、
// 无注释剥离),引擎插值结果与向导输入逐字一致。转义词形必须是
// compose-go dotenv 解析器的 skip-escaped-quote 语义(\' 终止单引号值
// 后跳过一个 \”),不是 shell 的 '\”——shell 词形会被该解析器读成
// 值截断+整文件语法错误(compose-go v2.16.1 实测,naslo-7uztq),
// 引擎所有腿(up/ps/pull)随之失败。词形由真解析器竖切钉死
// (TestBuildEnvFileRealDotenvRoundTrip)。
func buildEnvFile(params map[string]string) (string, error) {
	if len(params) == 0 {
		return "", nil
	}
	keys := make([]string, 0, len(params))
	for k := range params {
		if !envNameRe.MatchString(k) {
			return "", errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param name %q is outside the compose variable grammar", k), "field", "params")
		}
		keys = append(keys, k)
	}
	sort.Strings(keys)
	var b strings.Builder
	for _, k := range keys {
		b.WriteString(k)
		b.WriteByte('=')
		b.WriteByte('\'')
		b.WriteString(strings.ReplaceAll(params[k], "'", `\'`))
		b.WriteByte('\'')
		b.WriteByte('\n')
	}
	if b.Len() > MaxEnvFileBytes {
		return "", errs.E(errs.CodePayloadTooLarge,
			fmt.Sprintf("rendered env file exceeds the %d-byte budget", MaxEnvFileBytes))
	}
	return b.String(), nil
}

// validateInstallParams 是 InstallSpec.Params 的准入钩子(app.go 调用):
// 参数只属于 Generic 安装(向导产物;ExternalCompose 导入不带参数,
// Official 归集成代码);名字语法与值形状在此冻结。
func validateInstallParams(kind string, params map[string]string) error {
	if len(params) == 0 {
		return nil
	}
	if kind != KindGeneric {
		return errs.E(errs.CodeSchemaInvalid,
			"install params belong to Generic (catalog wizard) installs only", "field", "params")
	}
	if len(params) > MaxParamsPerInstall {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("%d params provided, budget is %d", len(params), MaxParamsPerInstall), "field", "params")
	}
	for name, value := range params {
		switch {
		case !envNameRe.MatchString(name):
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param name %q is outside the compose variable grammar", name), "field", "params", "name", name)
		case len(name) > MaxParamNameBytes:
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param name exceeds the %d-byte budget", MaxParamNameBytes), "field", "params", "name", name)
		case strings.ContainsRune(value, 0):
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param %q must not contain NUL", name), "field", "params", "name", name)
		case strings.ContainsAny(value, "\r\n"):
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param %q must not contain newlines", name), "field", "params", "name", name)
		case len(value) > MaxParamValueBytes:
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("param %q exceeds the %d-byte budget", name, MaxParamValueBytes), "field", "params", "name", name)
		}
	}
	return nil
}

// placeEnvFile 把参数落成 compose 同目录的 .env(写后必观察:rename 后
// stat 在场)。只在有参数时落盘;与 placeComposeFile 同目录同纪律
// (temp + 同目录原子改名 + 观察在场)。失败沿 Install 的补偿路径:目录
// 是本次创建的托管 compose 目录,整目录补偿。
func (s *Service) placeEnvFile(uid string, params map[string]string) error {
	content, err := buildEnvFile(params)
	if err != nil {
		return err
	}
	if content == "" {
		return nil
	}
	dir := filepath.Join(s.composeRoot, uid)
	final := filepath.Join(dir, envFileName)
	tmp := final + ".tmp-" + ids.NewHex(8)
	// .env 是凭据载体面(参数值常为口令/API key),0600 落盘——与 Immich
	// 集成路径的既有 0600 先例同规(naslo-d1a 项14;此前 0644 是缺口)。
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return fmt.Errorf("apps: write env temp file %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("apps: publish env file %s: %w", final, err)
	}
	if _, err := os.Stat(final); err != nil {
		return fmt.Errorf("apps: env file %s not observable after publish: %w", final, err)
	}
	return nil
}
