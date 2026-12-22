// 身份判定决策表(可复用清单 #7:旧仓 internal/domains/storage/identity.go
// 的 Evaluate 决策表,按 naslo 词汇重命名并收敛为五值)。纯函数:零 IO、
// 零依赖(只 import 标准库),同输入恒同输出;不执行任何授予、不写台账、
// 不选择候选——歧义(多条候选匹配)从不自动选择,判定连同全部匹配证据
// 返回,由上层按 architecture.md §4.1"确认真实身份和范围"交用户裁决。
//
// 语义来源(docs/lessons/storage.md §1 身份锚定;architecture.md §3.2):
// 四层身份分离——NAS 稳定 ID、后端原生身份(fs-uuid/wwn/serial)、父拓扑
// (后备设备)、访问根(挂载路径)——本表比较后三层对应的观察证据;NAS 稳定
// ID 不在输入里,它是绑定行的主键,身份转换必须走显式 rebind。
// 路径、设备名、共享名永远不是身份:它们只参与"同一对象的字段是否移动"
// 的呈现判定(CHANGED),从不参与"是否同一对象"的强字段匹配。
//
// 词汇裁决:naslo 决策集冻结为五值 VERIFIED/MISSING/CHANGED/AMBIGUOUS/
// CLONE_CONFLICT。旧仓的 UNVERIFIABLE 语义(证据不足以证明任何一边)在
// 五值词汇里由 MISSING + Provisional=true 承载——缺席未获证明,消费方
// 必须刷新证据,绝不把 provisional 的 MISSING 当删除事实使用(诚实降级,
// 不 fail-open)。旧仓 INCARNATION_CONFLICT(世代冲突)属于快照世代/恢复
// 域,不进入空间身份判定,对应旧测试场景在移植文件中注明。
//
// 判定顺序与旧仓一致(评估顺序是语义的一部分):证据前提(coverage、
// 强字段在场)→ 多路合并(同设备多挂载=一个对象;多设备文件系统成员
// =一个对象,必须被证明)→ 克隆/歧义(独立匹配不合并)→ 开放冲突门
// → 强字段比对与辅助字段交叉核对 → 判定。原因(reasons)累加,从不坍缩
// 成单一标签。
package storage

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"strconv"
	"strings"

	"naslo/internal/errs"
)

// IdentityDecision 是身份判定词汇——冻结字符串。
type IdentityDecision string

const (
	// IdentityVerified:唯一强字段匹配,辅助字段(设备/fstype/位置)在
	// 两侧都记录处一致。绑定与真实对象关系成立,可继续呈现/写入。
	IdentityVerified IdentityDecision = "VERIFIED"
	// IdentityMissing:证据内没有任何候选与期望身份匹配。Provisional=true
	// 表示缺席未被证明(观察失败/覆盖不全/期望证据不足):消费方必须刷新,
	// 绝不据此认定资源消失。
	IdentityMissing IdentityDecision = "MISSING"
	// IdentityChanged:强身份唯一匹配(同一对象),但记录过的字段移动了
	// (后备设备更换/挂载位置改变/类型改变)。呈现变化,写操作按 §4.3
	// 拒绝旧基线提交;身份转换(重绑)是显式决策,不在判定内。
	IdentityChanged IdentityDecision = "CHANGED"
	// IdentityAmbiguous:多条候选与期望证据的弱(辅助)字段吻合,没有
	// 强字段匹配可以裁断哪条是期望对象——判定把全部匹配交给上层问用户,
	// 从不自动选择。
	IdentityAmbiguous IdentityDecision = "AMBIGUOUS"
	// IdentityCloneConflict:两条独立候选携带同一强身份(不同后备设备,
	// 多设备文件系统合并被排除)——克隆/别名冲突(旧仓 SD-02:两个真实
	// 对象共享一个 fs uuid)。永不"取第一个",交用户裁决。
	IdentityCloneConflict IdentityDecision = "CLONE_CONFLICT"
)

// 判定随行的 typed reason 词汇(UPPER_SNAKE,全仓统一拼写,见
// architecture.md §4.2)。Reasons 是证据不是散文:消费方逐字上屏,无需
// 重推物理。
const (
	// ReasonEvidenceFailed:观察覆盖为 FAILED——没有任何可判定的证据集,
	// 缺席证明不了,存在也证明不了。
	ReasonEvidenceFailed = "EVIDENCE_FAILED"
	// ReasonEvidenceIncomplete:观察覆盖为 PARTIAL(半扫描)——不完整扫描
	// 证明不了唯一性,也证明不了缺席(SD-02)。
	ReasonEvidenceIncomplete = "EVIDENCE_INCOMPLETE"
	// ReasonExpectedIdentityMissing:期望侧没有携带任何强字段(fs-uuid/
	// wwn/serial 全空)——没有强字段就没有可核验的身份。
	ReasonExpectedIdentityMissing = "EXPECTED_IDENTITY_MISSING"
	// ReasonNoCandidateMatches:证据完整且期望身份成立,但没有任何候选
	// 与之匹配(缺席已证明,Provisional=false)。
	ReasonNoCandidateMatches = "NO_CANDIDATE_MATCHES"
	// ReasonAuxiliaryOnlyMatch:候选只与期望的辅助字段吻合(强字段缺席
	// 或不等)——同一对象与它的克隆/别名在辅助字段上不可区分。
	ReasonAuxiliaryOnlyMatch = "AUXILIARY_ONLY_MATCH"
	// ReasonMultipleIndependentMatches:多条独立候选携带同一强身份,
	// 多设备文件系统合并不适用于它们——克隆证据(SD-02)。
	ReasonMultipleIndependentMatches = "MULTIPLE_INDEPENDENT_MATCHES"
	// ReasonOpenCloneConflict:冲突台账里有针对期望身份的未关闭克隆
	// 冲突——在观察比对之前先行拦截(开放冲突不能被一次观察"洗白")。
	ReasonOpenCloneConflict = "OPEN_CLONE_CONFLICT"
	// ReasonOpenAmbiguousConflict:冲突台账里有针对期望身份的未关闭
	// 歧义冲突——同上,先行拦截,交用户裁决。
	ReasonOpenAmbiguousConflict = "OPEN_AMBIGUOUS_CONFLICT"
	// ReasonFstypeMismatch:文件系统类型两侧都记录且不等——同一强身份,
	// 类型字段变了。
	ReasonFstypeMismatch = "FSTYPE_MISMATCH"
	// ReasonDeviceRenamed:后备设备两侧都记录且不等(T3-12:重启后设备
	// 重新编号/换插槽)——呈现变化,要求显式重绑,从不静默重挂。
	ReasonDeviceRenamed = "DEVICE_RENAMED"
	// ReasonLocationMoved:访问位置两侧都记录且没有交集(旧仓
	// VIEW_ROOT_MISMATCH:批准视图根被换出)——锚定绑定的位置变了。
	ReasonLocationMoved = "LOCATION_MOVED"
	// ReasonLocationUnobserved:强身份对象在证据内存在,但没有任何挂载
	// 落在期望的后备设备上(A1:卷还在、挂载消失)——视图根不可观察,
	// MISSING(保留绑定,等待复现),绝不回退到裸路径。
	ReasonLocationUnobserved = "LOCATION_UNOBSERVED"
)

// IdentityCoverage 是判定消费的证据覆盖三态(领域自己的词汇,与设备扫描
// 的 DeviceCoverage 字符串相同但语义独立:身份判定只看"强字段证据是否
// 完整可信")。PARTIAL 与 FAILED 从不是空集证明:半扫描不能证明缺席
// (SD-02),FAILED 什么也证明不了。
type IdentityCoverage string

const (
	CoverageComplete IdentityCoverage = "COMPLETE"
	CoveragePartial  IdentityCoverage = "PARTIAL"
	CoverageFailed   IdentityCoverage = "FAILED"
)

// multiDeviceKinds 是"一个文件系统跨多块后备设备"的类型白名单(旧仓
// NX-0393 的 btrfs 白名单):这些类型的成员设备各自携带同一强身份是
// 成员证据,不是克隆证据。合并要求两侧都"证明"该类型(强字段+白名单
// fstype);未证明的配对不合并,落进克隆判定(fail closed:缺失的
// fstype 无法区分一个多设备文件系统的成员与一个真克隆)。
var multiDeviceKinds = map[string]bool{
	"btrfs": true,
}

// IdentityEvidence 是一条文件系统身份证据:强字段(fs_uuid/wwn/serial)、
// 类型辅助字段与后备设备(独立性的判定基准)。Device 是稳定后备设备标识
// (boot 期内核 major:minor 由装配层保证与绑定行同一世代);设备名/标签
// 是别名,从不进入本结构。
type IdentityEvidence struct {
	Device string `json:"device"`
	FSUUID string `json:"fsUuid,omitempty"`
	WWN    string `json:"wwn,omitempty"`
	Serial string `json:"serial,omitempty"`
	Fstype string `json:"fstype,omitempty"`
}

// LocationEvidence 是一次挂载的访问位置证据:后备设备 + 文件系统内的
// 根位置。路径只是访问位置,不是身份(§3.2);它参与 CHANGED 呈现判定与
// 辅助匹配,从不单独证明"同一对象"。
type LocationEvidence struct {
	Device string `json:"device"`
	Path   string `json:"path"`
}

// OpenConflict 是冲突台账(上层持久化的未关闭冲突事实)投喂给判定的最
// 小形状:哪个原生身份、属于哪类冲突。纯函数不读库,由调用方在调用点
// 供给当前开放冲突集。
type OpenConflict struct {
	NativeIdentity string `json:"nativeIdentity"`
	Kind           string `json:"kind"` // OpenConflictClone / OpenConflictAmbiguous
}

// 开放冲突种类(对应旧仓 storage_conflicts.kind,按 naslo 词汇收敛:
// 旧 INCARNATION 世代冲突属快照/恢复域,不进空间身份判定)。
const (
	OpenConflictClone     = "CLONE"
	OpenConflictAmbiguous = "AMBIGUOUS"
)

// IdentityInput 是判定允许消费的全部事实。
type IdentityInput struct {
	// Expected 是绑定行记录的期望强字段(FSUUID/WWN/Serial 至少其一)。
	Expected IdentityEvidence
	// ExpectedDevice 是期望后备设备(父拓扑身份;"" 表示未记录,
	// 未记录字段不参与比对)。
	ExpectedDevice string
	// ExpectedPath 是批准访问位置(视图根;"" 表示未记录)。
	ExpectedPath string
	// Evidences 是观察到的文件系统身份证据集(同一文件系统经多条
	// 挂载暴露时出现多条同设备记录,判定合并为同一候选)。调用方只喂
	// 新鲜证据:时效性(freshness)是调用方的观察预算,不在纯函数内。
	Evidences []IdentityEvidence
	// Locations 是观察到的挂载位置。
	Locations []LocationEvidence
	// Coverage 是本次证据集的覆盖三态。
	Coverage IdentityCoverage
	// OpenConflicts 是当前 OPEN 的冲突事实(旧仓 identity_conflicts 的
	// 消费侧投影)。
	OpenConflicts []OpenConflict
}

// IdentityVerdict 是一次身份判定的输出:五值状态 + 全部发现的原因 +
// 匹配证据的输入索引 + 缺席是否确证 + 绑定输入的确定性摘要。
// 本结构没有"选定候选"字段:歧义与克隆冲突下上层拿到的是全部匹配
// 证据(Matches),选择是用户的事(歧义绝不自动选择是决策表纪律)。
// Matches 索引的是 IdentityInput.Evidences——调用方的输入证据切片:
// 同一设备的多条证据合并为一个候选后,匹配索引仍指回产生该候选的输入
// 证据行(消费方按自己的证据序——与观察台账的设备行一一对应——解析
// Matches[0] 不错位,naslo-lgec)。
type IdentityVerdict struct {
	Decision    IdentityDecision `json:"decision"`
	Reasons     []string         `json:"reasons"`
	Matches     []int            `json:"matches,omitempty"`
	Provisional bool             `json:"provisional"`
	Digest      string           `json:"digest"`
}

// identityCandidate 是合并阶段的一个真实对象候选:一条文件系统记录
// (可能吸收了同设备多条记录与白名单多设备成员)+ 去重访问位置。
// idx 是 fs 记录在调用方输入证据切片里的下标:同设备多条证据合并时,
// 后到携带强字段的记录补全候选,idx 随 fs 一起前移——匹配索引始终
// 指回输入切片(naslo-lgec);devices 是候选经合并覆盖的全部后备设备
// (设备移动判定用集合成员,设备集在合并中累积);absorbed 标记被并入
// 他候选的成员记录——它们不再作为独立对象参与强匹配(否则一个多设备
// 文件系统的成员会被读成克隆)。
type identityCandidate struct {
	fs       IdentityEvidence
	idx      int
	devices  []string
	paths    []string
	absorbed bool
}

// EvaluateIdentity 运行身份决策表。纯函数:零 IO,同输入恒同输出。
func EvaluateIdentity(in IdentityInput) IdentityVerdict {
	d := IdentityVerdict{Decision: IdentityMissing}
	addReason := func(r string) {
		for _, have := range d.Reasons {
			if have == r {
				return
			}
		}
		d.Reasons = append(d.Reasons, r)
	}

	// (1) 证据前提:FAILED 什么都证明不了;PARTIAL(半扫描)证明不了
	// 唯一性也证明不了缺席——MISSING 且缺席未确证(Provisional),
	// 绝不 VERIFIED。未知覆盖词汇按最弱档处理(fail closed)。
	switch in.Coverage {
	case CoverageFailed:
		addReason(ReasonEvidenceFailed)
		d.Provisional = true
		return d.finish(in)
	case CoveragePartial:
		addReason(ReasonEvidenceIncomplete)
		d.Provisional = true
		return d.finish(in)
	case CoverageComplete:
		// 进入判定。
	default:
		addReason(ReasonEvidenceIncomplete)
		d.Provisional = true
		return d.finish(in)
	}

	// (2) 期望强字段在场:全空则没有可核验的身份。
	if in.Expected.FSUUID == "" && in.Expected.WWN == "" && in.Expected.Serial == "" {
		addReason(ReasonExpectedIdentityMissing)
		d.Provisional = true
		return d.finish(in)
	}

	// (3) 多路合并:同一后备设备上的多条文件系统记录是一个真实对象
	// (多条挂载共享同一 superblock;后到的携带强字段的记录补全先前
	// 空强字段的记录)。
	byDevice := make(map[string]*identityCandidate, len(in.Evidences))
	var candidates []*identityCandidate
	for i, fs := range in.Evidences {
		c, ok := byDevice[fs.Device]
		if !ok {
			c = &identityCandidate{fs: fs, idx: i, devices: []string{fs.Device}}
			byDevice[fs.Device] = c
			candidates = append(candidates, c)
		} else if fs.FSUUID != "" && c.fs.FSUUID == "" {
			c.fs = fs
			c.idx = i
		}
	}
	// 多设备文件系统成员合并(白名单类型,两侧强字段相等且类型被
	// 证明):成员设备并入首见候选的设备集,成员记录标记 absorbed——
	// 一个逻辑文件系统从不因成员数而被读成多个独立对象。位置证据按
	// 后备设备(经 byDevice 重定向)挂到所属候选上。
	byKey := make(map[string]*identityCandidate)
	for _, c := range candidates {
		if c.fs.FSUUID != "" && multiDeviceKinds[c.fs.Fstype] {
			key := c.fs.FSUUID + "\x00" + c.fs.Fstype
			if base, ok := byKey[key]; ok {
				base.devices = append(base.devices, c.fs.Device)
				c.absorbed = true
				byDevice[c.fs.Device] = base
				continue
			}
			byKey[key] = c
		}
	}
	for _, loc := range in.Locations {
		if c, ok := byDevice[loc.Device]; ok {
			dup := false
			for _, p := range c.paths {
				if p == loc.Path {
					dup = true
					break
				}
			}
			if !dup {
				c.paths = append(c.paths, loc.Path)
			}
		}
	}

	// (4) 强字段匹配与克隆判定:匹配只读 fs uuid。两条独立候选携带
	// 同一 fs uuid 且多设备合并不适用于它们(类型未证明为多设备文件
	// 系统)——独立对象共享同一文件系统身份是克隆证据,永不"取第一个",
	// 全部匹配进证据。匹配索引记输入证据下标(c.idx),不是去重后的
	// 候选序(naslo-lgec)。
	var matches []*identityCandidate
	var matchIdx []int
	var aux []*identityCandidate
	var auxIdx []int
	for _, c := range candidates {
		if c.absorbed {
			continue // 已并入某逻辑文件系统的白名单成员,不是独立对象
		}
		if c.fs.FSUUID != "" {
			if in.Expected.FSUUID != "" && c.fs.FSUUID == in.Expected.FSUUID {
				matches = append(matches, c)
				matchIdx = append(matchIdx, c.idx)
			}
			continue
		}
		// 强字段缺席的候选:只与期望的辅助字段(wwn/serial/位置)
		// 比较,永不参与"同一对象"的强匹配。
		if auxiliaryMatch(c, in.Expected, in.ExpectedPath) {
			aux = append(aux, c)
			auxIdx = append(auxIdx, c.idx)
		}
	}
	if len(matches) > 1 {
		addReason(ReasonMultipleIndependentMatches)
		d.Decision = IdentityCloneConflict
		d.Matches = matchIdx
		return d.finish(in)
	}

	// (5) 开放冲突门:未关闭的克隆/歧义冲突在观察比对之前拦截
	// (一次观察不能"洗白"在册冲突;旧仓 TestEvaluateOpenConflictsGate)。
	if id := expectedNativeIdentity(in.Expected); id != "" {
		for _, cf := range in.OpenConflicts {
			if cf.NativeIdentity != id {
				continue
			}
			switch cf.Kind {
			case OpenConflictClone:
				addReason(ReasonOpenCloneConflict)
				d.Decision = IdentityCloneConflict
				d.Matches = matchIdx
				return d.finish(in)
			case OpenConflictAmbiguous:
				addReason(ReasonOpenAmbiguousConflict)
				d.Decision = IdentityAmbiguous
				d.Matches = unionIdx(auxIdx, matchIdx)
				return d.finish(in)
			}
		}
	}

	// (6) 判定。
	switch {
	case len(matches) == 1:
		c := matches[0]
		// 强字段比对通过后的辅助字段交叉核对(两侧都记录才比较;
		// 旧仓评估顺序:fstype → 父拓扑 → 视图根)。
		if in.Expected.Fstype != "" && c.fs.Fstype != "" && c.fs.Fstype != in.Expected.Fstype {
			addReason(ReasonFstypeMismatch)
			d.Decision = IdentityChanged
			d.Matches = matchIdx
			return d.finish(in)
		}
		if in.ExpectedDevice != "" && c.fs.Device != "" && !containsString(c.devices, in.ExpectedDevice) {
			// 设备更换:同一强身份出现在期望设备集之外的后备设备上
			// (T3-12)。合并候选的设备集覆盖其全部成员设备。
			addReason(ReasonDeviceRenamed)
			d.Decision = IdentityChanged
			d.Matches = matchIdx
			return d.finish(in)
		}
		if in.ExpectedPath != "" {
			if len(c.paths) == 0 {
				// A1:对象在、挂载消失——视图根不可观察。MISSING,
				// 保留绑定等待复现;绝不回退到裸路径。
				addReason(ReasonLocationUnobserved)
				d.Decision = IdentityMissing
				d.Matches = matchIdx
				return d.finish(in)
			}
			anchored := false
			for _, p := range c.paths {
				if p == in.ExpectedPath {
					anchored = true
					break
				}
			}
			if !anchored {
				addReason(ReasonLocationMoved)
				d.Decision = IdentityChanged
				d.Matches = matchIdx
				return d.finish(in)
			}
		}
		for range aux {
			// 强身份已证实,未证实的辅助匹配如实入账(对象存在,同时
			// 存在无法裁断归属的辅助证据——消费方知情;addReason 去重)。
			addReason(ReasonAuxiliaryOnlyMatch)
		}
		d.Decision = IdentityVerified
		d.Matches = matchIdx
		return d.finish(in)
	case len(matches) == 0 && len(aux) > 1:
		// 多条候选只与期望的辅助字段吻合:同一对象的别名与它的克隆
		// 在辅助字段上不可区分——AMBIGUOUS,全部匹配交上层问用户,
		// 从不自动选择。
		addReason(ReasonAuxiliaryOnlyMatch)
		d.Decision = IdentityAmbiguous
		d.Matches = auxIdx
		return d.finish(in)
	case len(matches) == 0 && len(aux) == 1:
		// 唯一候选也只与辅助字段吻合:证据不足以证明"同一对象"
		// (路径/名称相同不证明身份),也证明不了缺席——MISSING,
		// 缺席未确证,上层刷新强字段证据后重判。
		addReason(ReasonAuxiliaryOnlyMatch)
		d.Decision = IdentityMissing
		d.Provisional = true
		d.Matches = auxIdx
		return d.finish(in)
	default:
		addReason(ReasonNoCandidateMatches)
		d.Decision = IdentityMissing
		return d.finish(in)
	}
}

// auxiliaryMatch 报告一条无强字段候选是否与期望的辅助字段(wwn/serial/
// 位置)吻合。位置匹配经由后备设备归属到该候选的挂载集合。
func auxiliaryMatch(c *identityCandidate, expected IdentityEvidence, expectedPath string) bool {
	if expected.WWN != "" && c.fs.WWN != "" && c.fs.WWN == expected.WWN {
		return true
	}
	if expected.Serial != "" && c.fs.Serial != "" && c.fs.Serial == expected.Serial {
		return true
	}
	if expectedPath != "" {
		for _, p := range c.paths {
			if p == expectedPath {
				return true
			}
		}
	}
	return false
}

// containsString reports whether list contains v.
func containsString(list []string, v string) bool {
	for _, s := range list {
		if s == v {
			return true
		}
	}
	return false
}

// expectedNativeIdentity 是期望对象在冲突台账里的身份键:fs uuid 优先,
// 依次回退 wwn、serial(与强字段在场顺序一致)。
func expectedNativeIdentity(e IdentityEvidence) string {
	switch {
	case e.FSUUID != "":
		return e.FSUUID
	case e.WWN != "":
		return e.WWN
	default:
		return e.Serial
	}
}

// unionIdx 合并两组匹配证据索引(去重、保持升序)——开放歧义冲突下
// 证据集是"全部可关联候选",不只是辅助匹配。
func unionIdx(a, b []int) []int {
	out := make([]int, 0, len(a)+len(b))
	seen := make(map[int]bool, len(a)+len(b))
	for _, group := range [][]int{a, b} {
		for _, v := range group {
			if !seen[v] {
				seen[v] = true
				out = append(out, v)
			}
		}
	}
	return out
}

// digestPrefix 与旧仓 evidence digest 形态一致:sha256: + 64 位小写
// 十六进制。摘要把判定绑定到其精确输入(证据簿记,不是内容完整性承诺;
// 旧仓 DATA-017 注记)。
func (d *IdentityVerdict) finish(in IdentityInput) IdentityVerdict {
	payload, err := json.Marshal(struct {
		Input   IdentityInput    `json:"input"`
		State   IdentityDecision `json:"decision"`
		Reasons []string         `json:"reasons"`
	}{Input: in, State: d.Decision, Reasons: d.Reasons})
	if err != nil {
		// 固定形状不可达;保持函数全覆盖(fail-safe:摘要不缺席)。
		payload = []byte(string(d.Decision) + "|" + in.Expected.FSUUID)
	}
	sum := sha256.Sum256(payload)
	d.Digest = "sha256:" + hex.EncodeToString(sum[:])
	return *d
}

// CodeIdentityAmbiguous 扩展 wire 错误词汇:身份存在多条无法裁断的
// 候选匹配(歧义/克隆)。§4.1:确认真实身份和范围由用户裁决——409 +
// Blocked(等待用户输入,不自动选择,不自动重试)。
const CodeIdentityAmbiguous errs.Code = "IDENTITY_AMBIGUOUS"

func init() {
	errs.Declare(CodeIdentityAmbiguous)
	errs.Define(CodeIdentityAmbiguous, 409, errs.Blocked)
}

// AdmissionVerdict 把判定映射为纳管准入决策(纯映射,零 IO):
//   - VERIFIED → nil(放行);
//   - AMBIGUOUS/CLONE_CONFLICT → typed IDENTITY_AMBIGUOUS,携带全部
//     匹配证据索引——上层据此问用户,绝不自动选择;
//   - provisional MISSING → typed OBSERVATION_STALE(证据不足,刷新
//     后重判;缺席未确证,不得按删除处理);
//   - 确证 MISSING → typed NOT_FOUND(资源在观察中缺席,绑定保留,
//     销毁不在本路径);
//   - CHANGED → typed RESOURCE_VERSION_CONFLICT(同一对象,呈现变化;
//     §4.3 写路径按新基线重新提交)。
func AdmissionVerdict(v IdentityVerdict) error {
	matches := matchesDetail(v.Matches)
	switch v.Decision {
	case IdentityVerified:
		return nil
	case IdentityAmbiguous, IdentityCloneConflict:
		return errs.E(CodeIdentityAmbiguous,
			"identity evidence admits multiple candidate matches; a user must confirm which object is the bound one",
			"decision", string(v.Decision), "matches", matches, "reasons", reasonsDetail(v.Reasons))
	case IdentityMissing:
		if v.Provisional {
			return errs.E(errs.CodeObservationStale,
				"identity evidence is incomplete; the resource's absence is not proven",
				"decision", string(v.Decision), "reasons", reasonsDetail(v.Reasons))
		}
		return errs.E(errs.CodeNotFound,
			"the bound resource was not found in complete observation coverage",
			"decision", string(v.Decision), "reasons", reasonsDetail(v.Reasons))
	default: // IdentityChanged
		return errs.E(errs.CodeVersionConflict,
			"the bound object is present but a recorded identity field has moved",
			"decision", string(v.Decision), "reasons", reasonsDetail(v.Reasons))
	}
}

func matchesDetail(ms []int) string {
	parts := make([]string, len(ms))
	for i, m := range ms {
		parts[i] = strconv.Itoa(m)
	}
	return strings.Join(parts, ",")
}

func reasonsDetail(rs []string) string {
	return strings.Join(rs, ",")
}
