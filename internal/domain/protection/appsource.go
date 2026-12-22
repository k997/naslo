package protection

// appsource.go — 官方应用恢复点的编排面(naslo-bshq,architecture.md
// §8.1「官方应用执行对应后端支持的停写/导出或一致快照,恢复点包含相互
// 匹配的数据库、配置、原始数据及版本信息;跨空间分别取快照不自动构成
// 一致恢复点」+ docs/integrated-apps/immich.md §6.14)。
//
// 现状与本面的边界(审计实证,2026-10-09):两个官方集成的应用级备份
// 事实面已交付——internal/integrations/jellyfin/backup.go(真 docker 竖
// 切 PASS;POST /Backup/Create 互斥扫描 typed 词、盘面前提属部署事实;
// restore 事实在场:POST /Backup/Restore,集成服务面 Service.BackupRestore
// 触发后上游重启 + VerifyInstance 重验,service_media.go)
// 与 integrations/immich/backup.go(矩阵腿 #16 backup 原语真栈 PASS;#17
// restore 是 psql 原语,NOT Naslo 动词——immich 事实面无 restore)。
// 它们只提供「应用备份事实」;把它们组合成单一 Naslo 恢复点的编排面
// 在本文件(两处头注显式声明的边界,票 naslo-bshq)。
//
// 编排语义(§6.14 备份顺序 = 时序约束,顺序错了不成恢复点):
//
//	应用停写/导出(AppSource.ExportAppBackup;§6.14「创建数据库备份」)
//	→ 取得/固定原始数据一致读取视图(acquireCaptureView,dpt.8)
//	→ 原始数据捕获(引擎 Capture,§6.14「备份 Managed Library」)
//	→ 记录版本、映射与 external 依赖(AppComposition,§6.14 末步)
//
// 「版本信息相互匹配」的校验语义(先设计后钉测):应用备份产物的自报
// 版本(jellyfin = 备份条目 ServerVersion 逐字;immich = 导出窗口内的
// ServerVersion 探测,产物 DTO 本身不带版本)必须与集成元数据记录的实
// 例版本(jellyfin_instances/immich_instances.backend_version 的装配投
// 影)逐字节相等,且两者非空——不匹配是确定性失败(CodeVersionConflict
// + APP_VERSION_MISMATCH 词):组合将「不相互匹配的版本信息」记进恢复
// 点是伪造,绝不落账;导出在前的失败运行在版本修复后同 runKey 重跑收敛。
//
// 组合入账形状(按既有 recovery_points 形状的最小一致方案,账本零加列
// 零迁移):应用任务自己的恢复点行照旧锚定原始数据捕获(引擎快照 +
// manifest digest);应用组成以 receipt 文档的新增 app 块随行落账——
// 产物引用/版本、密封凭据引用、原始数据源、external 依赖的既有保护状
// 态。单一恢复点 = 一行:原始数据半边是引擎锚定事实,应用半边是组合事
// 实。应用备份产物字节驻留在应用自有数据面(容器卷),其引用与版本入
// 账;产物字节向 Naslo 仓库的二次拷贝不是本面(诚实边界,见票面汇报)。
//
// 恢复方向的半边语义:含应用组成的恢复点,原始数据半边经既有恢复面
// (restore.go,逐 item 隔离发布)原样可还原;应用半边的还原按 kind 如
// 实披露(AppRestoreStatus)——jellyfin 上游 restore 事实在场但现场实例
// 还原是覆盖类动作,编排还原不在本面;immich 事实面无 restore 动词。
// 预览(App/AppRestore 字段)把两者亮给用户,绝不冒充可还原。
//
// 采纳腿(adopt)对应用任务诚实拒绝:引擎侧产物在场但账本无行时,组合
// 的顺序(导出先于捕获)不可证明——伪造顺序就是伪造恢复点。拒绝词
// APP_COMPOSITION_ORDER_UNPROVABLE;新 runKey 的干净重跑是收敛路径。
//
// 分层:本域不 import 两个集成包(archtest (a));应用绑定知识(实例记
// 录、密封凭据引用、原始数据卷路径、external 依赖)由装配经 AppSource
// 端口注入,端口实现负责凭据开启(永不出明文,§12:组合只携带密封引
// 用)与「写后必观察」(导出动词返回前以集成的读回面证实产物在场)。

import (
	"context"
	"encoding/json"
	"fmt"
	"path/filepath"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// 应用源 kind 词汇(source 词与组合文档共用;两种官方集成,不加不猜)。
const (
	AppSourceKindJellyfin = "jellyfin"
	AppSourceKindImmich   = "immich"
)

const appSourcePrefix = "app:"

// typed 词(诚实缺席与顺序拒绝;组合文档与失败消息逐字携带)。
const (
	// ReasonAppSourceNotWired:本装配未接入 AppSource 端口——应用编排
	// 面整体缺席的诚实原因(运行拒绝,受理词法仍成立)。
	ReasonAppSourceNotWired = "APP_SOURCE_NOT_WIRED"
	// ReasonAppAdoptOrderUnprovable:引擎产物在场但组合顺序不可证明——
	// 采纳腿对应用任务的拒绝词。
	ReasonAppAdoptOrderUnprovable = "APP_COMPOSITION_ORDER_UNPROVABLE"
	// appVersionMismatchWord:版本不匹配的 detail 词(确定性失败)。
	appVersionMismatchWord = "APP_VERSION_MISMATCH"
)

// 恢复方向 app 腿的能力词(预览 AppRestore.reason 逐字上屏)。
const (
	// ReasonAppRestoreJellyfinNotOrchestrated:jellyfin 上游 restore 事实
	// 在场(POST /Backup/Restore + 恢复后重验),但现场实例还原是覆盖类
	// 动作(上游接受后服务端重启),其编排与确认语义不在本面——诚实边
	// 界,不是能力断言缺席。
	ReasonAppRestoreJellyfinNotOrchestrated = "APP_RESTORE_UPSTREAM_NOT_ORCHESTRATED"
	// ReasonAppRestoreImmichFactAbsent:immich 事实面无 restore 动词
	// (矩阵 #17 的 SQL 重放是 psql 原语,不是 Naslo 动词)。
	ReasonAppRestoreImmichFactAbsent = "APP_RESTORE_FACT_ABSENT"
)

// MaxAppArtifactJSON bounds the artifact facts document embedded in a
// composition: it is one upstream summary, never a log.
const MaxAppArtifactJSON = 8192

// appUIDShape 校验 app 实例 UID 形状:ids.NewUID("app-") = "app-" 前缀 +
// 22 个 base64url 字符(26 总长,同 bkt-/bpt- 的派生)。词法级形状钉
// (本域不 import ids 的运行时)。
func appUIDShape(uid string) bool {
	const prefix, total = "app-", 26
	if len(uid) != total || uid[:len(prefix)] != prefix {
		return false
	}
	for i := len(prefix); i < len(uid); i++ {
		c := uid[i]
		switch {
		case c >= 'a' && c <= 'z', c >= 'A' && c <= 'Z', c >= '0' && c <= '9', c == '-', c == '_':
		default:
			return false
		}
	}
	return true
}

// appSourceKind 校验 kind 词汇。
func appSourceKind(kind string) bool {
	return kind == AppSourceKindJellyfin || kind == AppSourceKindImmich
}

// AppSourceWord 渲染一个应用源 source 词(规范形:app:<kind>:<uid>)。
func AppSourceWord(kind, appUID string) (string, error) {
	switch {
	case !appSourceKind(kind):
		return "", errs.E(errs.CodeSchemaInvalid, "app source kind is outside the vocabulary", "kind", kind)
	case !appUIDShape(appUID):
		return "", errs.E(errs.CodeSchemaInvalid, "app source requires a well-formed app instance uid", "appUid", appUID)
	}
	return appSourcePrefix + kind + ":" + appUID, nil
}

// ParseAppSource 解释一个 source 词:非 app: 前缀 = 路径词(ok=false,
// 寻常事实);app: 前缀但不合文法 = typed SCHEMA_INVALID(存量/入参的
// 坏词绝不静默当路径)。
func ParseAppSource(source string) (kind, appUID string, ok bool, err error) {
	if !strings.HasPrefix(source, appSourcePrefix) {
		return "", "", false, nil
	}
	rest := source[len(appSourcePrefix):]
	i := strings.IndexByte(rest, ':')
	if i < 0 {
		return "", "", false, errs.E(errs.CodeSchemaInvalid,
			"app source word requires app:<kind>:<appUid>", "source", source)
	}
	kind, appUID = rest[:i], rest[i+1:]
	if strings.Contains(appUID, ":") {
		return "", "", false, errs.E(errs.CodeSchemaInvalid,
			"app source word carries more than three segments", "source", source)
	}
	switch {
	case !appSourceKind(kind):
		return "", "", false, errs.E(errs.CodeSchemaInvalid,
			"app source kind is outside the vocabulary", "kind", kind)
	case !appUIDShape(appUID):
		return "", "", false, errs.E(errs.CodeSchemaInvalid,
			"app source requires a well-formed app instance uid", "appUid", appUID)
	}
	return kind, appUID, true, nil
}

// AppSourceOf 读出一条任务的官方应用源(ok=false = 路径任务)。存量行
// 里的坏词是 typed 内部错误(存储词汇外,同 stored schedule 姿态)。
func AppSourceOf(t BackupTask) (kind, appUID string, ok bool, err error) {
	k, u, ok, err := ParseAppSource(t.Source)
	if err != nil {
		return "", "", false, errs.E(errs.CodeInternal,
			"stored backup source is an app word outside the vocabulary", "uid", t.UID, "cause", err.Error())
	}
	return k, u, ok, nil
}

// validateAppSourceWord 是应用词的受理文法门(validateSource 的应用腿)。
func validateAppSourceWord(source string) error {
	if _, _, _, err := ParseAppSource(source); err != nil {
		return err
	}
	if len(source) > maxPathBudget {
		return errs.E(errs.CodeSchemaInvalid, "app source word exceeds the 4096-byte budget")
	}
	return nil
}

// AppCredentialRef 是一个密封凭据引用(purpose + ref):组合只携带引用,
// 凭据明文永不越过端口面(§12 敏感清单纪律;密封机制属 identity 域)。
type AppCredentialRef struct {
	Purpose string `json:"purpose"`
	Ref     string `json:"ref"`
}

// AppExternalDependency 是应用引用的一处外部数据根(immich External
// Library 的 Shared Folder;jellyfin 的媒体 Shared Folder):原始数据在
// 被捕获的原始数据源之外,组合按 §6.14 末步「记录 external dependency
// 及其独立数据保护状态」如实记观察。
type AppExternalDependency struct {
	Name  string   `json:"name"`
	Paths []string `json:"paths"`
}

// AppSourceBinding 是装配解析出的一个应用源绑定(集成元数据 + 密封凭据
// 引用 + 原始数据源)。全部字段是装配侧读取实例记录/卷绑定的事实投影;
// 原始数据源必须恰好解析出一个捕获根(零/多个 = typed 拒绝在适配器,
// 不猜不挑)。
type AppSourceBinding struct {
	Kind              string
	AppUID            string
	BackendInstanceID string // 集成元数据:上游实例身份指纹
	BackendVersion    string // 集成元数据:已观察的上游版本(匹配门的一侧)
	SupportedContract string // 集成元数据:已验收契约标识
	CredentialRefs    []AppCredentialRef
	RawDataSource     string // 原始数据的捕获根(绝对宿主路径)
	External          []AppExternalDependency
}

// AppBackupArtifact 是一次应用备份的已观察事实。「Version 必填」是端口
// 契约:导出窗口内产物的版本证词(jellyfin = 条目自报;immich = 窗口内
// 探测)——空版本的产物证明不了「版本信息相互匹配」,组合拒绝。
// Receipt 是上游事实文档的逐字投影(有界 canonical 单行 JSON)。
// Ref 是产物在上游数据面的引用(容器内路径/文件名,逐字)。
type AppBackupArtifact struct {
	Ref     string
	Version string
	Receipt string
}

// AppSource 是官方应用编排的装配端口(kind 显式过面:一个适配器可服务
// 两种官方集成,也可只接一种)。
//
// 契约:
//   - DescribeAppSource 解析绑定;未知应用 typed NOT_FOUND,读失败 typed
//     上抛——解析不了就停,绝不折成空绑定继续(fail-open 拒绝)。
//   - ExportAppBackup 执行应用后端支持的停写/导出,且返回前必须以集成
//     自己的读回面证实产物在场(写后必观察,原则 1:上游回执/204 都不
//     自证);上游互斥(扫描运行中)与盘面前提的 typed 词逐字透传;结局
//     不可证明包 ErrUncertain。导出是写动作:调用方(域)钉它在视图获
//     取之前(§6.14 顺序),失败即运行失败——产物已在应用数据面但组合
//     未成,重跑会再次导出(应用侧备份是无害的幂等产物)。
type AppSource interface {
	DescribeAppSource(ctx context.Context, kind, appUID string) (AppSourceBinding, error)
	ExportAppBackup(ctx context.Context, kind, appUID string) (AppBackupArtifact, error)
}

// NoAppSources 是「本装配不接入应用编排面」的显式表达(与
// NoCaptureViewResolver 同姿态:可读性,语义同 nil)。
func NoAppSources() AppSource { return nil }

// EnableAppSources 为服务接入官方应用编排端口。必须在 RegisterKinds 之前
// 调用(与 EnableSnapshots/EnableCaptureViews 同款接线纪律);重复接入是
// 接线 bug,typed 拒绝。nil = 显式不接入:应用任务的运行 typed 拒绝
// (ReasonAppSourceNotWired 逐字),受理词法不受影响。
func (s *Service) EnableAppSources(src AppSource) error {
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.appSource != nil {
		return errs.E(errs.CodeInternal, "protection: app source port is already wired")
	}
	if s.runner != nil {
		return errs.E(errs.CodeInternal, "protection: EnableAppSources must precede RegisterKinds")
	}
	s.appSource = src
	return nil
}

func (s *Service) appSourceOf() AppSource {
	s.mu.Lock()
	defer s.mu.Unlock()
	return s.appSource
}

// --- 组合文档(receipt 的 app 块) -----------------------------------------

// external 保护状态词(组合文档 AppExternalState.state;观察事实,逐字)。
const (
	AppExternalCovered     = "COVERED"
	AppExternalUnprotected = "UNPROTECTED"
)

// MaxAppExternalPaths bounds the external dependency path examination per
// composition(有界观察,超出如实收窄在装配侧的依赖声明预算)。
const MaxAppExternalPaths = 16

// AppExternalState 是一处 external 依赖在本组合时刻的既有保护状态观察:
// COVERED 携带覆盖它的最新合格恢复点(观察规则:全部覆盖任务里最新捕
// 获的 ACTIVE+PRESENT+HEALTHY 行);UNPROTECTED 是诚实缺席(§6.14 的
// 「独立数据保护状态」是记录事实,不是本面补做的授权)。
type AppExternalState struct {
	Name       string   `json:"name"`
	Paths      []string `json:"paths"`
	State      string   `json:"state"`
	TaskUID    string   `json:"taskUid,omitempty"`
	PointUID   string   `json:"pointUid,omitempty"`
	CapturedAt string   `json:"capturedAt,omitempty"`
}

// AppComposition 是一个恢复点的应用组成(receipt 文档的 "app" 块;恢复
// 预览与点视图按此披露)。RecordedVersion 与 ArtifactVersion 是「版本信
// 息相互匹配」的两词——组合门强制逐字节相等后落账。
type AppComposition struct {
	Kind              string             `json:"kind"`
	AppUID            string             `json:"appUid"`
	BackendInstanceID string             `json:"backendInstanceId,omitempty"`
	SupportedContract string             `json:"supportedContract,omitempty"`
	ArtifactVersion   string             `json:"artifactVersion"`
	RecordedVersion   string             `json:"recordedVersion"`
	Credentials       []AppCredentialRef `json:"credentials"`
	RawDataSource     string             `json:"rawDataSource"`
	Artifact          json.RawMessage    `json:"artifact,omitempty"`
	External          []AppExternalState `json:"external,omitempty"`
}

// validate 是组合落账前的完整门:身份、版本两词、原始数据源、凭据引用、
// 产物文档预算。组合不出门缺一件(能力不完整就拒绝)。
func (c *AppComposition) validate() error {
	switch {
	case !appSourceKind(c.Kind):
		return errs.E(errs.CodeSchemaInvalid, "app composition kind is outside the vocabulary", "kind", c.Kind)
	case !appUIDShape(c.AppUID):
		return errs.E(errs.CodeSchemaInvalid, "app composition requires a well-formed app uid", "appUid", c.AppUID)
	case c.ArtifactVersion == "":
		return errs.E(errs.CodeSchemaInvalid, "app composition requires the artifact version fact")
	case c.RecordedVersion == "":
		return errs.E(errs.CodeSchemaInvalid, "app composition requires the recorded version fact")
	case !filepath.IsAbs(c.RawDataSource):
		return errs.E(errs.CodeSchemaInvalid, "app composition requires an absolute raw data source", "rawDataSource", c.RawDataSource)
	}
	for _, cred := range c.Credentials {
		if cred.Purpose == "" || cred.Ref == "" {
			return errs.E(errs.CodeSchemaInvalid, "app composition credential references must carry purpose and ref")
		}
	}
	if len(c.Artifact) > MaxAppArtifactJSON {
		return errs.E(errs.CodeSchemaInvalid, "app composition artifact document exceeds the budget",
			"limitBytes", fmt.Sprint(MaxAppArtifactJSON))
	}
	if len(c.Artifact) > 0 && !json.Valid(c.Artifact) {
		return errs.E(errs.CodeSchemaInvalid, "app composition artifact document is not JSON")
	}
	for _, ext := range c.External {
		if ext.State != AppExternalCovered && ext.State != AppExternalUnprotected {
			return errs.E(errs.CodeSchemaInvalid, "app composition external state word is outside the vocabulary", "state", ext.State)
		}
	}
	return nil
}

// matchAppVersions 是「版本信息相互匹配」的组合门:产物版本与集成记录
// 版本必须都非空且逐字节相等。不匹配 = 确定性失败(CodeVersionConflict,
// APP_VERSION_MISMATCH 词)——绝不重试,绝不把不匹配的组合记进账本。
func matchAppVersions(artifactVersion, recordedVersion string) error {
	switch {
	case recordedVersion == "":
		return errs.E(errs.CodeSchemaInvalid, "app composition requires the binding's recorded version")
	case artifactVersion == "" || artifactVersion != recordedVersion:
		return errs.E(errs.CodeVersionConflict,
			fmt.Sprintf("app backup artifact version %q does not match the integration's recorded instance version %q; the composition is refused (%s)",
				artifactVersion, recordedVersion, appVersionMismatchWord),
			"reason", appVersionMismatchWord,
			"artifactVersion", artifactVersion, "recordedVersion", recordedVersion)
	}
	return nil
}

// composeAppComposition 组装本轮的组合文档:绑定 + 产物 + external 观察
// (§6.14 末步「记录版本、映射和 external dependency」)。版本门在这里
// 过(导出之后、任何存储触碰之前);组合完整性(validate)是落账前的
// 最后一道门。绑定身份与任务源词的一致性由运行面先行核对(handleRun)。
func composeAppComposition(binding AppSourceBinding, artifact AppBackupArtifact, external []AppExternalState) (*AppComposition, error) {
	comp := &AppComposition{
		Kind:              binding.Kind,
		AppUID:            binding.AppUID,
		BackendInstanceID: binding.BackendInstanceID,
		SupportedContract: binding.SupportedContract,
		ArtifactVersion:   artifact.Version,
		RecordedVersion:   binding.BackendVersion,
		Credentials:       binding.CredentialRefs,
		RawDataSource:     binding.RawDataSource,
		External:          external,
	}
	if artifact.Receipt != "" {
		comp.Artifact = json.RawMessage(artifact.Receipt)
	}
	if err := matchAppVersions(comp.ArtifactVersion, comp.RecordedVersion); err != nil {
		return nil, err
	}
	if err := comp.validate(); err != nil {
		return nil, err
	}
	return comp, nil
}

// AppCompositionOf 从存量 receipt 读回应用组成(装配投影面;恢复预览同
// 源)。nil = 无应用组成的寻常事实——路径任务与 dpt.8 之前的存量
// receipt。app 块在场但畸形是 typed 内部错误(存量词汇外,不静默当路径
// 点)。整个 receipt 的既有键(capture/consistency 及更早形状)不在此解释。
func AppCompositionOf(receiptJSON string) (*AppComposition, error) {
	var doc map[string]json.RawMessage
	if err := json.Unmarshal([]byte(receiptJSON), &doc); err != nil {
		return nil, errs.E(errs.CodeInternal,
			"stored recovery point receipt is not a JSON document", "cause", err.Error())
	}
	raw, ok := doc["app"]
	if !ok {
		return nil, nil
	}
	var comp AppComposition
	if err := jsonx.DecodeStrict(raw, &comp); err != nil {
		return nil, errs.E(errs.CodeInternal,
			"stored app composition is outside the receipt vocabulary", "cause", err.Error())
	}
	// 存量词汇门:在场的 app 块必须是落账时的完整组合(组合门在落账前
	// 强制过 validate——存量块不合格是存储词汇外,typed 内部错误)。
	if err := comp.validate(); err != nil {
		return nil, errs.E(errs.CodeInternal,
			"stored app composition fails its own admission gate", "cause", err.Error())
	}
	return &comp, nil
}

// externalProtectionStates 观察一组 external 依赖的既有保护状态(§6.14
// 末步;组合时刻的账本读回,不是授权也不是补做)。路径 examination 有
// 界(MaxAppExternalPaths);覆盖判定与 versions 面同源(pathUnderSource
// + restoreEligible),最新捕获者胜(确定性观察规则,tie-break uid)。
func (s *Service) externalProtectionStates(ctx context.Context, deps []AppExternalDependency) ([]AppExternalState, error) {
	out := make([]AppExternalState, 0, len(deps))
	budget := MaxAppExternalPaths
	for _, dep := range deps {
		state := AppExternalState{Name: dep.Name, State: AppExternalUnprotected}
		if len(dep.Paths) > budget {
			dep.Paths = dep.Paths[:budget]
		}
		budget -= len(dep.Paths)
		for _, p := range dep.Paths {
			newest, found, err := s.newestCoveringPoint(ctx, p)
			if err != nil {
				return nil, err
			}
			if found && (state.State == AppExternalUnprotected || newest.point.CapturedAt > state.CapturedAt ||
				(newest.point.CapturedAt == state.CapturedAt && newest.point.UID > state.PointUID)) {
				state.State = AppExternalCovered
				state.TaskUID = newest.task.UID
				state.PointUID = newest.point.UID
				state.CapturedAt = newest.point.CapturedAt
			}
		}
		state.Paths = append([]string(nil), dep.Paths...)
		out = append(out, state)
	}
	return out, nil
}

// newestCoveringPoint 找覆盖 abs 路径的最新合格恢复点(观察,不挑不猜:
// 全部覆盖任务逐一读回,最新 captured_at 胜)。
func (s *Service) newestCoveringPoint(ctx context.Context, abs string) (typeNewestPoint, bool, error) {
	var newest typeNewestPoint
	found := false
	tasks, err := ListTasks(ctx, s.db)
	if err != nil {
		return typeNewestPoint{}, false, err
	}
	for _, task := range tasks {
		if !pathUnderSource(task.Source, abs) {
			continue
		}
		points, err := PointsByTask(ctx, s.db, task.UID)
		if err != nil {
			return typeNewestPoint{}, false, err
		}
		for _, p := range points {
			if restoreEligible(p) != nil {
				continue // 受损/缺席/已清理的点不充数(§8.1)
			}
			if !found || p.CapturedAt > newest.point.CapturedAt ||
				(p.CapturedAt == newest.point.CapturedAt && p.UID > newest.point.UID) {
				newest = typeNewestPoint{task: task, point: p}
				found = true
			}
		}
	}
	return newest, found, nil
}

type typeNewestPoint struct {
	task  BackupTask
	point RecoveryPoint
}

// AppRestoreAvailability 是恢复方向 app 腿的能力披露(§8.1「恢复前展示
// ……依赖」):本面恢复的是恢复点的原始数据半边(既有逐 item 隔离恢复
// 面,语义零改动);应用半边的编排还原能力如实按 kind 披露。
type AppRestoreAvailability struct {
	Available bool   `json:"available"`
	Reason    string `json:"reason,omitempty"`
}

// AppRestoreStatus 报告一种官方应用的 app 腿还原能力词:
//   - jellyfin:上游 restore 事实在场(POST /Backup/Restore,上游接受后
//     服务端重启;集成服务面 Service.BackupRestore + VerifyInstance 持恢
//     复后重验——service_media.go),但现场实例还原是覆盖类动作,其编排
//     与确认语义不在本面(APP_RESTORE_UPSTREAM_NOT_ORCHESTRATED);
//   - immich:事实面无 restore 动词(矩阵 #17 的 SQL 重放是 psql 原语,
//     不是 Naslo 动词)(APP_RESTORE_FACT_ABSENT)。
//
// 两个词都是诚实缺席——本面不发明事实面没有的动词。
func AppRestoreStatus(kind string) (available bool, reason string, err error) {
	switch kind {
	case AppSourceKindJellyfin:
		return false, ReasonAppRestoreJellyfinNotOrchestrated, nil
	case AppSourceKindImmich:
		return false, ReasonAppRestoreImmichFactAbsent, nil
	default:
		return false, "", errs.E(errs.CodeSchemaInvalid, "app restore status kind is outside the vocabulary", "kind", kind)
	}
}
