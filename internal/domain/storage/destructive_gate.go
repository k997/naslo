package storage

import (
	"fmt"
	"sort"
	"strings"

	"naslo/internal/errs"
)

// 格式化/销毁的安全核对闸(naslo-d3z.1,architecture.md §5.1「格式化和
// 销毁之前重新核对设备身份、系统盘/使用情况和引用,观察不完整不能当成
// 空盘」)。
//
// 闸是一条纯判定:给定破坏性动词、计划时的设备期望与最新一次已结算
// 扫描 + NAS 侧引用事实,裁决"此刻能不能对这块盘动手"。四条拒绝腿,
// 任一命中 typed 拒绝、零效应:
//
//   1. 观察不完整(OBSERVATION_STALE / OBSERVATION_INCOMPLETE):nil 扫描、
//      PARTIAL/FAILED 覆盖——不完整扫描证明不了空盘也证明不了身份,
//      绝不读成"没有变化"(纪律 5:诚实降级,拒绝 fail-open);
//   2. 设备身份不符(DEVICE_IDENTITY_MISMATCH):身份字段(wwn/serial/
//      容量)与计划时不符、设备引用解析到别的盘、计划假定的空盘出现了
//      签名/占用、销毁时绑定强字段对不上盘上的文件系统(身份决策表
//      CHANGED/AMBIGUOUS/CLONE_CONFLICT);
//   3. 系统盘(SYSTEM_DEVICE_PROTECTED):候选判定为 SYSTEM(root/boot/
//      swap/控制面闭包)——SYSTEM 压过一切,两种动词都拒,判定 reasons
//      逐字透传(devicecandidate.go 的规则,本闸不重新实现);
//   4. 存在引用(DEVICE_REFERENCED):其他空间的绑定强字段、活跃挂载
//      记录(PENDING/APPLIED)、导入记录命中目标盘及其闭包;不可读的
//      挂载引用 fail closed 计入命中,悬空引用(设备已不在,lstat
//      NotExist)证明不指目标,不计入。
//
// 闸消费的"最新扫描"必须来自 DeviceScanCoordinator.EnsureFresh 之类的
// 有配额观察面(调用方在 GateInput.Scan 里带新鲜度裁决结果);本闸对
// nil/非 COMPLETE 覆盖一律拒绝,不做第二次时钟裁决。全部输入来自参数,
// 零 IO、零全局态,同输入恒同输出。
//
// 与 ExecuteXxx 的相分离:宿主观察/引用装载在服务腿(create_disk.go,
// 事务外),闸是事务外破坏性动作前最后的纯判定——拒绝即零写。

// 闸扩展的 wire 错误码。全部 409 + Blocked:拒绝是决策不是传输错误,
// 重试前必须先让世界回到可证明的状态(§4.1/§4.3)。
const (
	// CodeDeviceIdentityMismatch:目标盘与计划/绑定的身份不符(字段变动、
	// 引用指向别处、空盘假定失效、绑定身份对不上盘)。
	CodeDeviceIdentityMismatch errs.Code = "DEVICE_IDENTITY_MISMATCH"
	// CodeSystemDeviceProtected:目标盘是系统盘/控制面载体——产品永不
	// 对承载自身/系统的盘执行破坏性动词。
	CodeSystemDeviceProtected errs.Code = "SYSTEM_DEVICE_PROTECTED"
	// CodeDeviceReferenced:目标盘仍被 NAS 侧引用(绑定/活跃挂载/导入
	// 记录/外域引用),销毁范围不可证。
	CodeDeviceReferenced errs.Code = "DEVICE_REFERENCED"
)

func init() {
	errs.Declare(CodeDeviceIdentityMismatch)
	errs.Define(CodeDeviceIdentityMismatch, 409, errs.Blocked)
	errs.Declare(CodeSystemDeviceProtected)
	errs.Define(CodeSystemDeviceProtected, 409, errs.Blocked)
	errs.Declare(CodeDeviceReferenced)
	errs.Define(CodeDeviceReferenced, 409, errs.Blocked)
}

// 闸拒绝的 typed reason 词汇(UPPER_SNAKE;details["reason"] 逐字上屏)。
const (
	// ReasonGateObservationIncomplete:扫描缺席或覆盖不是 COMPLETE——
	// 观察不完整不得当成空盘,也不得当成"身份未变"。
	ReasonGateObservationIncomplete = "OBSERVATION_INCOMPLETE"
	// ReasonGateDeviceAbsent:COMPLETE 覆盖下目标盘缺席——缺席已确证
	// (NOT_FOUND;没有 PARTIAL 下的"可能还在")。
	ReasonGateDeviceAbsent = "DEVICE_ABSENT_FROM_COMPLETE_SCAN"
	// ReasonGateIdentityFieldsChanged:身份字段(wwn/serial/容量)与期望
	// 不符。
	ReasonGateIdentityFieldsChanged = "IDENTITY_FIELDS_CHANGED"
	// ReasonGateRefPointsElsewhere:设备引用解析到的盘不是目标盘。
	ReasonGateRefPointsElsewhere = "DEVICE_REF_POINTS_ELSEWHERE"
	// ReasonGateDeviceNoLongerBlank:计划假定空盘,观察发现签名/占用
	// ——计划以来世界变了。
	ReasonGateDeviceNoLongerBlank = "DEVICE_NO_LONGER_BLANK"
	// ReasonGateDeviceUnjudgeable:判定为 AMBIGUOUS/UNKNOWN——盘上有什么
	// 证明不了,破坏性动词拒绝。
	ReasonGateDeviceUnjudgeable = "DEVICE_UNJUDGEABLE"
	// ReasonGateAdvancedAuthorizationRequired:目标是高级准入类设备(usb 等
	// 非标准 transport,或证据不可分类)而请求未携带 advancedStorage 授权
	// (2026-10-21 设备分类裁决第4/5条;428 零效应,销毁确认门同法系)。
	ReasonGateAdvancedAuthorizationRequired = "ADVANCED_DEVICE_AUTHORIZATION_REQUIRED"
	// ReasonGateSharedOwnershipUnconfirmed:目标是共享访问类设备(iscsi/
	// nvme-fabric,或证据不可分类)而请求未携带 sharedOwnershipConfirmed
	// 归属确认——系统证明不了其他主机并发写的缺席,从不声称已排除
	// (裁决第8条)。
	ReasonGateSharedOwnershipUnconfirmed = "SHARED_DEVICE_OWNERSHIP_UNCONFIRMED"
	// ReasonGateForeignReferences:外域引用端口报告了命中(销毁动词)。
	ReasonGateForeignReferences = "FOREIGN_REFERENCES"
)

// GateVerb 是破坏性动词封闭词表。FORMAT(创建路径):目标必须是 COMPLETE
// 观察下的空白 ELIGIBLE 盘;DESTROY(销毁路径):目标必须与绑定强字段
// VERIFIED,占用(IN_USE)是预期状态。
type GateVerb string

const (
	GateFormat  GateVerb = "FORMAT"
	GateDestroy GateVerb = "DESTROY"
)

var gateVerbs = map[GateVerb]bool{GateFormat: true, GateDestroy: true}

// DeviceExpectation 是计划/绑定侧对目标盘的期望身份。MajorMinor 是必填
// 键(boot 期内核身份);强字段至少其一非空才可核验身份(FORMAT 期望
// wwn/serial 可全空——此时身份键只是 maj:min,类型上如实弱一档,拒绝
// 靠 Blank 假定与观察闭合)。Path 是 DESTROY 动词绑定的批准访问位置
// (空 = 未记录,不参与比对)。
type DeviceExpectation struct {
	MajorMinor string
	DeviceRef  string
	FSUUID     string
	WWN        string
	Serial     string
	SizeBytes  int64
	Path       string
	// Blank 是 FORMAT 动词的计划假定:目标是空盘。执行时观察必须仍然
	// 证明这一点(Judgement==ELIGIBLE)。
	Blank bool
}

// 引用种类(ReferenceHit.Kind,冻结字符串)。
const (
	RefKindSpaceBinding = "SPACE_BINDING"
	// RefKindNestedSpaceBinding:绑定路径严格位于被销毁空间绑定挂载根
	// 之内(naslo-qj995)——目录登记的嵌套空间,其数据随宿主文件系统
	// 的销毁一并失效,绑定行将悬空;销毁确认面必须看到它。
	RefKindNestedSpaceBinding = "NESTED_SPACE_BINDING"
	RefKindMountRecord        = "MOUNT_RECORD"
	RefKindImportRecord       = "IMPORT_RECORD"
	// RefKindMigrationRow:在途空间迁移行(naslo-pn43)——销毁会擦掉迁移
	// 的源/目标基座,RUNNING 行从此既无法结算又反向阻塞 DeleteSpace。
	RefKindMigrationRow = "MIGRATION_ROW"
	// RefKindForeign:外域引用(shared folder 等跨域事实),由装配层经
	// ForeignReferenceSource 端口供给——存储域看不见别的域,看不见就
	// 显式问,绝不假设"没有别的域"。
	RefKindForeign = "FOREIGN_REFERENCE"
)

// ReferenceHit 是一条引用命中:谁、按什么键命中。逐条上屏,消费方无需
// 重推物理。
type ReferenceHit struct {
	Kind string `json:"kind"`
	UID  string `json:"uid"`
	Note string `json:"note,omitempty"`
}

// mountRefClass 是挂载引用解析的三态分类。
type mountRefClass int

const (
	mountRefResolved   mountRefClass = iota // 解析到具体设备键
	mountRefAbsent                          // 引用悬空(设备不存在)——证明不指目标
	mountRefUnreadable                      // 解析失败(权限/IO)——证明不了,fail closed
)

// DeviceReferences 是闸消费的 NAS 侧引用事实。服务腿从台账装载
// (ListBindings/ListMountRecords/ListImportRecords),挂载记录的设备
// 引用经 DeviceRefResolver 解析成 major:minor 键后供给。
type DeviceReferences struct {
	// ExcludeSpaceUID:销毁动词豁免本空间自己的行(它就是要销毁的对象);
	// 空串 = 不豁免(FORMAT 动词对任何引用不豁免)。
	ExcludeSpaceUID string
	// Foreign 是外域引用命中(装配层端口供给;非空即命中)。
	Foreign []ReferenceHit
	// Bindings/Mounts/Imports 是台账行原样(Mounts 只需含活跃记录;闸
	// 再按状态过滤 REMOVED)。
	Bindings []Binding
	Mounts   []MountRecord
	Imports  []ImportRecord
	// OpenMigrations 是全部仍开放的迁移行(RUNNING/UNCERTAIN/
	// COMMIT_UNCERTAIN;naslo-pn43)。本空间的行不随 ExcludeSpaceUID 豁免
	// ——销毁动词豁免的是「本空间自己的绑定/挂载/导入行」(它们随销毁
	// 一并消失),而在途迁移行是未决操作:擦掉源/目标基座后它既无法
	// 结算,又反过来永久阻塞 DeleteSpace(delete_guard 同一语义)。
	OpenMigrations []SpaceMigration
	// ExcludeMigrationUID 豁免一条迁移行自身:迁移的 phasePrepare 要对
	// 自己的目标盘过 FORMAT 闸,它自己的在途行天然指向该目标——那是
	// 这条迁移的工作事实,不是第三方引用(修前自引用误拒把每条迁移的
	// 目标准备都变成 PREPARE_GATE_REFUSED)。其余入口(销毁/创建)不设
	// 豁免:别人的在途迁移就是引用。
	ExcludeMigrationUID string
	// ResolvedRefKeys:挂载记录的设备引用路径 → 解析出的 major:minor
	// (仅对解析成功的记录;键是引用路径原文)。
	ResolvedRefKeys map[string]string
	// ResolvedBindingPaths 是绑定字面路径的真实路径解析结果(space_uid →
	// EvalSymlinks 后的规范真实路径;装载面解析,闸保持零 IO 纯判定——
	// ResolvedRefKeys 同款形状)。仅解析成功的条目在册;缺席(解析失败/
	// 未装载)= 真实路径不可证,嵌套绑定腿按 fail-closed 处置(naslo-ukf44
	// 腿③,§5.1:祖先关系按规范化真实路径确定,不可证 ≠ 不嵌套)。
	ResolvedBindingPaths map[string]string
	// UnreadableMountRefs:解析失败(非 NotExist)的挂载记录 UID 清单
	// ——证明不了不指目标,fail closed 计入命中。
	UnreadableMountRefs []string
}

// DeviceAuthorization 是请求级高级准入授权(2026-10-21 设备分类裁决
// 第5/8/10条):授权绑定本请求的目标设备集合——成员身份由既有身份腿在
// 执行期对最新观察重核,任一字段漂移即 409 重新授权;域不持久化授权,
// 跨请求不复用。零值 = 未授权(标准类设备无需授权,零值放行)。
type DeviceAuthorization struct {
	// Advanced 授权高级准入类设备(usb 等非标准 transport;证据不可分类
	// 的设备同路径,裁决第5条)。
	Advanced bool
	// SharedOwnershipConfirmed 确认共享访问类设备(iscsi/nvme-fabric;
	// 证据不可分类的设备证明不了非共享)的本机使用归属。系统不声称已
	// 排除其他主机的并发写(裁决第8条)。
	SharedOwnershipConfirmed bool
}

// GateInput 是闸允许消费的全部事实。
type GateInput struct {
	Verb GateVerb
	// Expected 是计划/绑定侧期望身份。
	Expected DeviceExpectation
	// Scan 是调用方经有配额观察面取得的最新已结算扫描(含新鲜度裁决;
	// nil = 没有可判定观察,拒绝)。
	Scan *CommittedScan
	// ResolvedRefKey 是 Expected.DeviceRef 经引用解析端口的解析键
	// (DeviceRef 为空时忽略;空串 = 解析不到目标)。
	ResolvedRefKey string
	// References 是 NAS 侧引用事实。
	References DeviceReferences
	// Authorization 是请求级高级准入授权(FORMAT 动词消费;销毁链走锚
	// 绑定,不消费本字段)。零值 = 未授权。
	Authorization DeviceAuthorization
}

// CheckDestructiveTarget 运行安全核对闸。返回 nil = 放行(破坏性动作
// 可以继续);任何返回都是 typed 拒绝,零效应。纯函数:零 IO,同输入
// 恒同输出。
func CheckDestructiveTarget(in GateInput) error {
	_, err := CheckDestructiveTargetVerdict(in)
	return err
}

// GateVerdict 是闸的结构化产出:放行时零值;引用腿拒绝时携带逐条命中
// (上屏/展示消费,错误 details 里另有定宽文本形)。
type GateVerdict struct {
	Hits []ReferenceHit `json:"hits,omitempty"`
}

// CheckDestructiveTargetVerdict 是闸的结构化变体:verdict 始终返回
// (拒绝时携带引用命中清单),err 为 nil 即放行。
func CheckDestructiveTargetVerdict(in GateInput) (GateVerdict, error) {
	if !gateVerbs[in.Verb] {
		return GateVerdict{}, errs.E(errs.CodeSchemaInvalid,
			"destructive verb is not in the closed vocabulary (FORMAT/DESTROY)",
			"field", "verb", "verb", string(in.Verb))
	}
	if !validDeviceString(in.Expected.MajorMinor) {
		return GateVerdict{}, errs.E(errs.CodeSchemaInvalid,
			"destructive target must be a major:minor kernel identity",
			"field", "majorMinor", "majorMinor", in.Expected.MajorMinor)
	}
	// (1) 观察前提:没有扫描或覆盖不是 COMPLETE,证明不了任何一边。
	if in.Scan == nil || in.Scan.Coverage != DeviceCoverageComplete {
		return GateVerdict{}, gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
			"the destructive gate requires complete device observation; an incomplete scan proves nothing about the target")
	}
	// (2) 定位目标:COMPLETE 覆盖下缺席已确证(NOT_FOUND,没有"可能还在")。
	device, judged, found := findJudgedDevice(in.Scan, in.Expected.MajorMinor)
	if !found {
		return GateVerdict{}, gateRefuse(errs.CodeNotFound, ReasonGateDeviceAbsent,
			"device %s is absent from the complete scan: its absence is proven", in.Expected.MajorMinor)
	}
	// (3) 系统盘:SYSTEM 压过一切,两种动词都拒;judgement reasons 逐字透传。
	if judged.Judgement == DeviceSystem {
		return GateVerdict{}, errs.E(CodeSystemDeviceProtected,
			fmt.Sprintf("device %s carries the system/control plane and is never a destructive target",
				in.Expected.MajorMinor),
			judgementDetails(judged)...)
	}
	// (4) 设备引用指向核验(两动词同闸):引用解析到的盘必须就是目标盘。
	if in.Expected.DeviceRef != "" && in.ResolvedRefKey != in.Expected.MajorMinor {
		return GateVerdict{}, gateRefuse(CodeDeviceIdentityMismatch, ReasonGateRefPointsElsewhere,
			"device reference %s resolves to %q, not the target %s",
			in.Expected.DeviceRef, in.ResolvedRefKey, in.Expected.MajorMinor)
	}
	// (5) 动词专属身份/状态腿。
	switch in.Verb {
	case GateFormat:
		// (5a) 高级准入授权腿(2026-10-21 设备分类裁决第4/5/8条):分类
		// 不是安全判定,标准类设备无此闸;高级类(usb 等非标准 transport)
		// 要求请求级 advancedStorage 授权,共享访问类(iscsi/nvme-fabric)
		// 与证据不可分类的设备另要求归属确认。零效应 428(销毁确认门同
		// 法系)。身份/系统盘/占用/引用/覆盖各腿不受本授权影响——它们
		// 不得被任何授权覆盖(裁决第9条)。
		advanced, shared := deviceAuthorizationRequirement(judged.Device)
		if advanced && !in.Authorization.Advanced {
			return GateVerdict{}, errs.E(errs.CodePreconditionRequired,
				fmt.Sprintf("device %s is an advanced-class storage device (transport %q): destructive creation requires explicit advanced authorization on this request",
					in.Expected.MajorMinor, judged.Device.Transport),
				"reason", ReasonGateAdvancedAuthorizationRequired,
				"field", "advancedStorage", "deviceClass", judged.Device.DeviceClass)
		}
		if shared && !in.Authorization.SharedOwnershipConfirmed {
			return GateVerdict{}, errs.E(errs.CodePreconditionRequired,
				fmt.Sprintf("device %s may be accessible by multiple hosts (transport %q): confirm this host's ownership on the request; the system never claims other-host writes are excluded",
					in.Expected.MajorMinor, judged.Device.Transport),
				"reason", ReasonGateSharedOwnershipUnconfirmed,
				"field", "sharedOwnershipConfirmed", "deviceClass", judged.Device.DeviceClass)
		}
		if err := checkFormatIdentity(in.Expected, judged); err != nil {
			return GateVerdict{}, err
		}
	default: // GateDestroy
		if err := checkDestroyIdentity(in.Expected, device, judged, in.Scan); err != nil {
			return GateVerdict{}, err
		}
	}
	// (6) 引用腿(最后:命中清单要携带全部前腿已通过的事实)。
	hits := append([]ReferenceHit{}, in.References.Foreign...)
	hits = append(hits, CollectReferenceHits(device, deviceClosureKeys(in.Scan, device),
		deviceClosureUUIDs(in.Scan, device), in.References)...)
	if len(hits) > 0 {
		reason := ReasonGateReferenced
		if len(in.References.Foreign) > 0 {
			reason = ReasonGateForeignReferences
		}
		return GateVerdict{Hits: hits}, errs.E(CodeDeviceReferenced,
			fmt.Sprintf("device %s is still referenced; the destructive scope cannot be proven",
				in.Expected.MajorMinor),
			"reason", reason,
			"referenceHits", compactHits(hits))
	}
	return GateVerdict{}, nil
}

// checkFormatIdentity 是 FORMAT 的身份/状态腿:期望字段逐项重核 + 空盘
// 假定必须仍然成立(Blank=true 要求 Judgement==ELIGIBLE;SYSTEM 已在
// 前腿拒绝)。Blank=false 表示计划显式声明目标非空(重格式化类动词):
// 签名状态不再是拒绝腿,系统盘/身份/引用三闸照常。
func checkFormatIdentity(exp DeviceExpectation, judged JudgedDevice) error {
	if mismatch := identityFieldMismatch(exp, judged.Device); mismatch != "" {
		return gateRefuse(CodeDeviceIdentityMismatch, ReasonGateIdentityFieldsChanged,
			"device %s is not the planned target: %s", exp.MajorMinor, mismatch)
	}
	if exp.Blank && judged.Judgement != DeviceEligible {
		// IN_USE/AMBIGUOUS/UNKNOWN:计划假定的空盘不再成立(签名出现、
		// 占用、或判定不可解释)。携带判定与 reasons,拒绝即零效应。
		return errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("device %s was planned as a blank disk but now judges %s",
				exp.MajorMinor, judged.Judgement),
			append([]string{"reason", ReasonGateDeviceNoLongerBlank}, judgementDetails(judged)...)...)
	}
	return nil
}

// checkDestroyIdentity 是 DESTROY 的身份腿:绑定强字段对盘上文件系统
// 重核(身份决策表;判据与纳管同一张表,不另起炉灶)。证据集覆盖目标盘
// 及其闭包全部分区行——绑定文件系统可能坐在分区上(naslo-gf3e);证据
// 既已按闭包取域,期望侧不再钉后备设备(分区匹配是合法的锚定形状)。
func checkDestroyIdentity(exp DeviceExpectation, device ObservedDevice, judged JudgedDevice, scan *CommittedScan) error {
	// 判定为 AMBIGUOUS/UNKNOWN:盘上有什么证明不了,破坏性动词拒绝
	// (IN_USE 是销毁对象的预期状态,放行)。
	if judged.Judgement == DeviceAmbiguous || judged.Judgement == DeviceUnknown {
		return errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("device %s judges %s: what it holds cannot be proven",
				exp.MajorMinor, judged.Judgement),
			append([]string{"reason", ReasonGateDeviceUnjudgeable}, judgementDetails(judged)...)...)
	}
	closureKeys := deviceClosureKeys(scan, device)
	var evidence []IdentityEvidence
	for _, row := range scanDeviceRows(scan) {
		if row.MajorMinor == device.MajorMinor || containsString(closureKeys, row.MajorMinor) {
			evidence = append(evidence, EvidenceFromObservedDevice(row))
		}
	}
	var locations []LocationEvidence
	for _, m := range scan.Mounts {
		if containsString(closureKeys, m.Device) {
			locations = append(locations, LocationEvidence{Device: m.Device, Path: m.MountPoint})
		}
	}
	verdict := EvaluateIdentity(IdentityInput{
		Expected: IdentityEvidence{
			Device: exp.MajorMinor, FSUUID: exp.FSUUID, WWN: exp.WWN, Serial: exp.Serial,
		},
		ExpectedPath: exp.Path,
		Evidences:    evidence,
		Locations:    locations,
		Coverage:     CoverageComplete, // 覆盖已在前腿确证
	})
	switch verdict.Decision {
	case IdentityVerified:
		return nil
	case IdentityMissing:
		if verdict.Provisional {
			return gateRefuse(errs.CodeObservationStale, ReasonGateObservationIncomplete,
				"the bound filesystem cannot be confirmed on device %s: %s",
				exp.MajorMinor, joinReasons(verdict.Reasons))
		}
		return gateRefuse(errs.CodeNotFound, ReasonGateDeviceAbsent,
			"the bound filesystem is not present on device %s: %s",
			exp.MajorMinor, joinReasons(verdict.Reasons))
	default: // CHANGED / AMBIGUOUS / CLONE_CONFLICT
		return errs.E(CodeDeviceIdentityMismatch,
			fmt.Sprintf("device %s does not verify against the bound identity (%s): %s",
				exp.MajorMinor, verdict.Decision, joinReasons(verdict.Reasons)),
			"reason", ReasonGateIdentityFieldsChanged,
			"decision", string(verdict.Decision), "reasons", joinReasons(verdict.Reasons))
	}
}

// identityFieldMismatch 逐项比对两侧都记录的身份字段,返回第一条失配
// 的可读描述(全符 = "")。字段缺席(一侧未记录)不参与比对。
func identityFieldMismatch(exp DeviceExpectation, device ObservedDevice) string {
	if exp.WWN != "" && device.WWN != "" && exp.WWN != device.WWN {
		return "wwn changed (" + exp.WWN + " -> " + device.WWN + ")"
	}
	if exp.Serial != "" && device.Serial != "" && exp.Serial != device.Serial {
		return "serial changed (" + exp.Serial + " -> " + device.Serial + ")"
	}
	if exp.SizeBytes > 0 && device.SizeBytes > 0 && exp.SizeBytes != device.SizeBytes {
		return "size changed"
	}
	return ""
}

// ReasonGateReferenced 是引用腿的基础 reason token(与 FOREIGN_REFERENCES
// 区分外域来源)。
const ReasonGateReferenced = "DEVICE_REFERENCES_PRESENT"

// CollectReferenceHits 在台账引用事实上匹配目标盘及其闭包(纯函数)。
// 目标键 = 目盘 major:minor + 全部闭包设备键;绑定强字段对目标 UUID 与
// 闭包内全部文件系统 UUID 匹配。命中按 (Kind, UID) 排序:同输入恒同
// 输出(上屏序确定)。
func CollectReferenceHits(target ObservedDevice, closureKeys, closureUUIDs []string, refs DeviceReferences) []ReferenceHit {
	exclude := refs.ExcludeSpaceUID
	isTargetKey := func(key string) bool {
		if key == target.MajorMinor {
			return true
		}
		for _, k := range closureKeys {
			if k == key {
				return true
			}
		}
		return false
	}
	isTargetUUID := func(uuid string) bool {
		if uuid == "" {
			return false
		}
		if uuid == target.UUID {
			return true
		}
		for _, u := range closureUUIDs {
			if u == uuid {
				return true
			}
		}
		return false
	}

	var hits []ReferenceHit
	// matchedSpaces 记录绑定腿命中的空间(迁移行据此判定:非豁免空间的
	// 在途迁移,若其空间绑定正踩在目标闭包上,迁移行同样命中)。
	matchedSpaces := map[string]bool{}
	// 被销毁空间自己的绑定路径(naslo-qj995 路径寄生腿的锚):目录登记
	// 空间的绑定身份是 dir:<dev>:<ino>,与承载磁盘的强字段无任何交集,
	// 只按 UUID/WWN/Serial 匹配对「路径寄生在目标空间树内的其他登记空
	// 间」结构性失明——物理擦除落地后嵌套空间数据随宿主文件系统签名
	// 一并失效,绑定行悬空。祖先关系按解析后真实路径裁决(naslo-ukf44
	// 腿③,§5.1:经未解析路径纳管的绑定字面嵌套与真实嵌套可以分叉,字
	// 面比对看不见承载);解析结果由装载面供给(ResolvedBindingPaths,
	// 本闸保持零 IO 纯判定)。任一侧真实路径不可证(缺席)= fail-closed
	// 按可能嵌套命中——销毁范围不可证就阻塞,不把不可证读成不嵌套(纪
	// 律 5)。FORMAT 动词不豁免任何空间,exclude 为空(或豁免空间无绑定
	// 路径)时本腿不活跃(裸设备目标没有空间绑定路径可言)。
	anchorPresent := false
	for _, b := range refs.Bindings {
		if exclude != "" && b.SpaceUID == exclude && b.Path != "" {
			anchorPresent = true
		}
	}
	_, anchorResolved := refs.ResolvedBindingPaths[exclude]
	for _, b := range refs.Bindings {
		if b.SpaceUID == exclude {
			continue
		}
		switch nested, note := nestedUnderAnchor(b, anchorPresent, anchorResolved, refs); {
		case isTargetUUID(b.FsUUID):
			matchedSpaces[b.SpaceUID] = true
			hits = append(hits, ReferenceHit{Kind: RefKindSpaceBinding, UID: b.UID,
				Note: "binding fs_uuid " + b.FsUUID})
		case b.WWN != "" && b.WWN == target.WWN:
			matchedSpaces[b.SpaceUID] = true
			hits = append(hits, ReferenceHit{Kind: RefKindSpaceBinding, UID: b.UID,
				Note: "binding wwn " + b.WWN})
		case b.Serial != "" && b.Serial == target.Serial:
			matchedSpaces[b.SpaceUID] = true
			hits = append(hits, ReferenceHit{Kind: RefKindSpaceBinding, UID: b.UID,
				Note: "binding serial " + b.Serial})
		case b.Path != "" && nested:
			matchedSpaces[b.SpaceUID] = true
			hits = append(hits, ReferenceHit{Kind: RefKindNestedSpaceBinding, UID: b.UID,
				Note: note})
		}
	}
	for _, m := range refs.Mounts {
		if m.State != MountStatePending && m.State != MountStateApplied {
			continue // REMOVED 是死信,不是引用
		}
		if m.SpaceID == exclude {
			continue
		}
		if isTargetKey(refs.ResolvedRefKeys[m.Device]) {
			hits = append(hits, ReferenceHit{Kind: RefKindMountRecord, UID: m.UID,
				Note: "active mount record for " + m.Device})
		}
	}
	for _, uid := range refs.UnreadableMountRefs {
		hits = append(hits, ReferenceHit{Kind: RefKindMountRecord, UID: uid,
			Note: "mount record reference unreadable: fail closed"})
	}
	for _, rec := range refs.Imports {
		if rec.SpaceUID == exclude {
			continue
		}
		if isTargetKey(rec.Device) {
			hits = append(hits, ReferenceHit{Kind: RefKindImportRecord, UID: rec.UID,
				Note: "import record on device " + rec.Device})
		}
	}
	// 在途迁移行(naslo-pn43):三类命中——①被销毁空间自己的在途行
	// (绑定腿被 ExcludeSpaceUID 豁免,但迁移行不豁免:擦盘会把它变成永
	// 远无法结算又永久阻塞 DeleteSpace 的悬死行);②迁移目标设备正踩在
	// 目标闭包上(销毁迁移的目标基座);③其空间绑定已命中目标的其他空
	// 间在途行(源基座被销毁)。终态行是台账,装载面不供给。
	for _, mig := range refs.OpenMigrations {
		if mig.UID != "" && mig.UID == refs.ExcludeMigrationUID {
			continue // 本迁移自身的在途行(见字段注释)
		}
		switch {
		case mig.SpaceUID == exclude:
			hits = append(hits, ReferenceHit{Kind: RefKindMigrationRow, UID: mig.UID,
				Note: "open migration " + mig.UID + " (phase " + mig.Phase + ", outcome " + mig.Outcome + ") belongs to the space being destroyed"})
		case isTargetKey(mig.TargetMajorMinor):
			hits = append(hits, ReferenceHit{Kind: RefKindMigrationRow, UID: mig.UID,
				Note: "open migration " + mig.UID + " targets this device (phase " + mig.Phase + ", outcome " + mig.Outcome + ")"})
		case matchedSpaces[mig.SpaceUID]:
			hits = append(hits, ReferenceHit{Kind: RefKindMigrationRow, UID: mig.UID,
				Note: "open migration " + mig.UID + " runs on a space bound to this device (phase " + mig.Phase + ", outcome " + mig.Outcome + ")"})
		}
	}
	sort.Slice(hits, func(i, j int) bool {
		if hits[i].Kind != hits[j].Kind {
			return hits[i].Kind < hits[j].Kind
		}
		return hits[i].UID < hits[j].UID
	})
	return hits
}

// findDeviceRow 在观察全向量里按 major:minor 找一行(分区/holder 行在
// 内;缺席 = false)。
func findDeviceRow(scan *CommittedScan, majorMinor string) (ObservedDevice, bool) {
	for _, d := range scanDeviceRows(scan) {
		if d.MajorMinor == majorMinor {
			return d, true
		}
	}
	return ObservedDevice{}, false
}

// topLevelAncestor 沿 ParentMajorMinor 上行,返回该行所属的顶层候选
// (scan.Judged 里的行;行自身已是候选时原样返回)。销毁的作用域是顶层
// 真实设备:分区锚定的绑定文件系统把销毁目标带回整盘(naslo-gf3e);
// 父链出向量(不完整投影)时就地停住,不猜更高的祖先。
func topLevelAncestor(scan *CommittedScan, row ObservedDevice) ObservedDevice {
	cur := row
	for steps := 0; steps <= len(scanDeviceRows(scan)); steps++ {
		if _, _, ok := findJudgedDevice(scan, cur.MajorMinor); ok {
			return cur
		}
		if cur.ParentMajorMinor == "" {
			return cur
		}
		parent, ok := findDeviceRow(scan, cur.ParentMajorMinor)
		if !ok {
			return cur
		}
		cur = parent
	}
	return cur
}

// findJudgedDevice 在扫描台账里按 major:minor 找设备与其判定。
func findJudgedDevice(scan *CommittedScan, majorMinor string) (ObservedDevice, JudgedDevice, bool) {
	for _, j := range scan.Judged {
		if j.Device.MajorMinor == majorMinor {
			return j.Device, j, true
		}
	}
	return ObservedDevice{}, JudgedDevice{}, false
}

// scanDeviceRows 返回闭包/证据集消费的全设备行(观察全向量,分区/holder
// 节点在内;naslo-gf3e)。行向量缺席的台账形状(手造扫描)回退判定
// 行——顶层盘语义不变,只是分区不可见的旧世界。
func scanDeviceRows(scan *CommittedScan) []ObservedDevice {
	if scan == nil {
		return nil
	}
	if len(scan.Devices) > 0 {
		return scan.Devices
	}
	rows := make([]ObservedDevice, 0, len(scan.Judged))
	for _, j := range scan.Judged {
		rows = append(rows, j.Device)
	}
	return rows
}

// deviceClosureKeys 计算目标盘的闭包设备键:自身 + 全部后代(分区/成员,
// 全深度)。绑定与导入记录可能坐在分区上,引用匹配必须覆盖闭包,不只整盘
// 节点;行源是观察全向量(scanDeviceRows)——判定候选集只含顶层盘,对
// 分区锚定的引用结构性失明(naslo-gf3e)。
func deviceClosureKeys(scan *CommittedScan, target ObservedDevice) []string {
	rows := scanDeviceRows(scan)
	children := make(map[string][]string, len(rows))
	for _, d := range rows {
		if d.ParentMajorMinor != "" {
			children[d.ParentMajorMinor] = append(children[d.ParentMajorMinor], d.MajorMinor)
		}
	}
	keys := []string{target.MajorMinor}
	stack := []string{target.MajorMinor}
	for len(stack) > 0 {
		node := stack[len(stack)-1]
		stack = stack[:len(stack)-1]
		for _, c := range children[node] {
			if !containsString(keys, c) {
				keys = append(keys, c)
				stack = append(stack, c)
			}
		}
	}
	return keys
}

// deviceClosureUUIDs 收集闭包内观察到的全部文件系统 UUID(绑定强字段
// 的匹配键集;去重、确定序随扫描投影)。
func deviceClosureUUIDs(scan *CommittedScan, target ObservedDevice) []string {
	keys := deviceClosureKeys(scan, target)
	var uuids []string
	seen := map[string]bool{}
	for _, d := range scanDeviceRows(scan) {
		if d.UUID == "" || seen[d.UUID] {
			continue
		}
		if containsString(keys, d.MajorMinor) {
			seen[d.UUID] = true
			uuids = append(uuids, d.UUID)
		}
	}
	return uuids
}

// judgementDetails 把候选判定的 reasons 变成 typed details 对(全字符串)。
func judgementDetails(j JudgedDevice) []string {
	return []string{"judgement", string(j.Judgement), "reasons", joinReasons(j.Reasons)}
}

// compactHits 把命中清单压成定宽文本形(kind:uid 逗号串;错误 details
// 只承载字符串,结构形走 GateVerdict)。
func compactHits(hits []ReferenceHit) string {
	parts := make([]string, len(hits))
	for i, h := range hits {
		parts[i] = h.Kind + ":" + h.UID
	}
	return strings.Join(parts, ",")
}

// nestedUnderAnchor 判定候选绑定是否(可能)寄生在被销毁空间的绑定挂载
// 根之内,并给出可回查 note(§5.1 真实路径祖先,naslo-ukf44 腿③;真实
// 路径解析事实由 DeviceReferences.ResolvedBindingPaths 供给)。语义:
//   - 双侧真实路径可证:严格段边界后代 → true,note 逐字沿用既有词形
//     (绑定行字面路径,记录形状原样);相等不算后代(同真实路径由豁免
//     /强字段腿管辖);
//   - 任一侧不可证(解析失败/未装载,anchorResolved=false 或 map 缺席)
//     → true(fail-closed:不可证 ≠ 不嵌套,纪律 5),note 携带不可证事
//     实,上屏可回查。
//
// 本腿不活跃时(anchor 缺席/FORMAT 动词)由调用方的 anchorPresent 短路。
func nestedUnderAnchor(candidate Binding, anchorPresent, anchorResolved bool, refs DeviceReferences) (bool, string) {
	if !anchorPresent {
		return false, ""
	}
	candidateReal, candidateOK := refs.ResolvedBindingPaths[candidate.SpaceUID]
	if !anchorResolved || !candidateOK {
		return true, "binding path " + candidate.Path +
			" does not resolve on this host (real path unprovable); treated as possibly nested under the destroyed space mount root (fail closed)"
	}
	if !RealUnderAncestor(candidateReal, refs.ResolvedBindingPaths[refs.ExcludeSpaceUID]) {
		return false, ""
	}
	return true, "binding path nested under the destroyed space mount root " + candidate.Path
}

// joinReasons 把 reason token 清单拼成定宽串(空清单 = "")。
func joinReasons(rs []string) string {
	out := ""
	for i, r := range rs {
		if i > 0 {
			out += ","
		}
		out += r
	}
	return out
}

// gateRefuse 构造带 typed reason 的闸拒绝(409 Blocked 词汇,reason
// token 进 details)。
func gateRefuse(code errs.Code, reason, format string, args ...any) error {
	return errs.E(code, fmt.Sprintf(format, args...), "reason", reason)
}
