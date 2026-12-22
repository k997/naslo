package helper

// disk.partition.* 动作族（naslo-n15i）：受控的分区表初始化效应。与
// disk.format.<fs> / disk.wipe 同构形态——绝对路径工具 + typed payload →
// argv 渲染——并沿用同两破坏性纪律：
//
//   - 目标盘二次核验（pre-spawn 门）：与 format/wipe 族同一道门
//     （gateBlockTarget）。payload 携带调用方（领域安全闸）核验过的受控
//     盘证据（major:minor + serial + sizeBytes），helper 作为独立 root
//     进程在执行前按本机只读事实独立复核；目标及其闭包（分区/父盘）
//     当前在 mountinfo 或 /proc/swaps 上一律 TARGET_IN_USE——挂载中的盘
//     永不重建分区表。
//   - 写后必观察：parted exit 0 不是证据。主效应成功后强制跑 sfdisk -d
//     探针读回盘上实际分区表（sfdisk 脚本格式），解析出的 label/分区
//     清单与动作登记的期望不符、读不到表、探针起不来/非零退，一律
//     INVOCATION_UNCERTAIN（POST_PARTITION_UNPROVEN）。
//
// 三个动作（一个动作 = 一段 parted argv 词形，registry 的"动作=工具"
// 形态；parted 的 -s 词形全程无交互，绝不携带任何强制/忽略类旗标——
// 破坏性动词的每一次执行都由前门全额担保，写不动就让动作以观察到的
// 失败终态如实报错）：
//
//	disk.partition.mklabel — 重建分区表（gpt|dos 词表）；读回认账 =
//	  表 label 一致且零分区条目。
//	disk.partition.mkpart  — 单分区方案腿：整盘单分区（0%→100%，GPT 带
//	  payload 现铸的唯一分区名）。读回认账 = 恰好一条分区条目且 start/size 为
//	  正——条目数与 start/size 是本方案的后置条件，不是猜测。
//	disk.partition.rm      — 按序号删除分区。读回认账 = 该序号条目
//	  缺席（其余条目不动）。
//
// 目标引用与内核规范名：argv 的设备词来自 canonicalDevice 缝——按
// boot 期 major:minor 读 sysfs uevent 的 DEVNAME 渲染 /dev/<devname>
// （内核规范名）。分区条目的节点名（/dev/sdb1、/dev/nvme0n1p1）由
// 内核从规范名派生，sfdisk -d 的条目行原样携带它们——argv 与读回
// 因此同词形，收据里的 NodePath 就是真实内核节点（调用方对它格式化
// 时，format 族的门按 st_rdev+sysfs 独立复核同一身份）。直接用
// /dev/disk/by-id 或 /dev/block 词形会让 sfdisk -d 把条目名派生成
// "<给定名>1/p1"——不是真实节点，收据即谎。
//
// 幂等语义（诚实钉死）：本族零重试。mklabel/mkpart 对已初始化的盘再跑
// 会重建表/追加分区——重放语义归调用方的领域安全闸（空白盘四拒腿对
// 带签名/带分区的盘拒绝第二次效应），本族不替调用方裁决。调用方收到
// UNCERTAIN/失败不得隐式自动重试（世界可能已被改变，先观察）。

import (
	"fmt"
	"regexp"
	"sort"
	"strconv"
	"strings"
	"time"
)

// 动作名前缀与三个动作的 wire-stable 拼写唯一来源。
const (
	ActionPartitionPrefix = "disk.partition."

	ActionPartitionMkLabel = ActionPartitionPrefix + "mklabel"
	ActionPartitionMkPart  = ActionPartitionPrefix + "mkpart"
	ActionPartitionRm      = ActionPartitionPrefix + "rm"
)

// ReasonPostPartitionUnproven：parted 已执行而 sfdisk -d 读回不认账——
// 结果不明（INVOCATION_UNCERTAIN），绝不折成失败、绝不报成功。
const ReasonPostPartitionUnproven = "POST_PARTITION_UNPROVEN"

// ReasonPartitionLabelUnsupported 是 payload label 不在本族词表的拒绝
// token（封闭词表 gpt|dos；与域侧消费同一 token,单一定义源在本包）。
const ReasonPartitionLabelUnsupported = "PARTITION_LABEL_UNSUPPORTED"

// 本族声明的子进程预算：parted 写表头/内核重读在超大盘上可停顿秒级到
// 分钟级（声明即契约，超时由 runner 杀整组并按三事实上报）；sfdisk -d
// 是毫秒级只读探针。
const (
	partitionFamilyTimeout = 10 * time.Minute
	partitionProbeTimeout  = time.Minute
)

// partitionLabels 是本族声明的分区表封闭词表：parted/sfdisk 的工具词形
// （gpt | dos）。域侧产品词（GPT/MBR）到工具词的映射归调用方。
var partitionLabels = []string{"gpt", "dos"}

// ReasonPartitionNameInvalid 是 mkpart payload 的 GPT 分区名不在产品词形
// 封闭集的拒绝 token(单一定义源在本包,域侧生成时经 ValidGPTPartitionName
// 同一谓词)。
const ReasonPartitionNameInvalid = "PARTITION_NAME_INVALID"

// GPT 分区名(PARTLABEL)词形:naslo- 前缀 + 16 个小写 hex(naslo-0cbx)。
// 分区名是 by-partlabel 稳定引用的键,由初始化链按次现铸、跨盘绝不复用
// ——固定词形(naslo-p1)会让第二块盘的破坏性效应落地后才发现 by-partlabel
// 解析到第一块盘分区(登记被拒、盘已清空),而两个同 label 分区让 udev
// by-partlabel 符号链接指派依赖枚举序、跨重启可翻转。词形封闭在本包:
// mkpart 的 argv 与域侧的稳定引用词形由同一谓词担保。
const gptPartitionNamePattern = `^naslo-[0-9a-f]{16}$`

var gptPartitionNameRe = regexp.MustCompile(gptPartitionNamePattern)

// GPTPartitionNamePrefix 是产品分区名词形前缀(域侧现铸词形的唯一来源;
// 与 gptPartitionNamePattern 的字面前缀同一事实)。
const GPTPartitionNamePrefix = "naslo-"

// partitionTypeMBR 是 MBR(dos)mkpart 的分区类型词(分区名概念的 MBR
// 对应物;族常量,不上 wire)。
const partitionTypeMBR = "primary"

// ValidGPTPartitionName 报告一个 GPT 分区名是否在本族声明的词形内
// (域侧生成与 payload 校验消费同一谓词,双侧永不漂移)。
func ValidGPTPartitionName(name string) bool { return gptPartitionNameRe.MatchString(name) }

// PartitionEvidence 是本族 payload 的证据段（facts 传递:helper 不 import
// 领域,二次核验锚定在同一组事实上）。与 FormatPayload 的证据段同构。
type PartitionEvidence struct {
	// Device 是目标的稳定设备引用(绝对路径;argv 渲染前经 canonicalDevice
	// 解析到内核规范名)。 MajorMinor 是 boot 期内核身份("8:0")——helper
	// 按 st_rdev 独立复核,canonicalDevice 也按它读 sysfs。
	MajorMinor string `json:"majorMinor"`
	// Serial 是观察身份字段(可空;两侧都记录时才参与比对)。
	Serial string `json:"serial,omitempty"`
	// SizeBytes 是观察容量(字节;sysfs size 512B 扇区数×512 独立复核)。
	SizeBytes int64 `json:"sizeBytes"`
	// Device 是目标引用(绝对路径,符号链接跟随解析到真实节点)。
	Device string `json:"device"`
}

// PartitionMkLabelPayload 是 disk.partition.mklabel 的 typed payload。
type PartitionMkLabelPayload struct {
	PartitionEvidence
	// Label 是分区表词(gpt|dos 工具词形;封闭词表)。
	Label string `json:"label"`
}

// PartitionMkPartPayload 是 disk.partition.mkpart 的 typed payload。方案
// 固定:整盘单分区(0%→100%);Label 声明目标表词(mkpart 的 argv 按它
// 选择名字/类型参数)。GPT 方案必须携带 Name——分区名(PARTLABEL)按链
// 现铸唯一词形,域侧生成、本族按同一谓词校验(naslo-0cbx:固定词形跨盘
// 碰撞);MBR(dos)没有分区名,Name 必须为空。
type PartitionMkPartPayload struct {
	PartitionEvidence
	Label string `json:"label"`
	// Name 是 GPT 分区名(parted mkpart 的名字参数;udev 由此暴露
	// /dev/disk/by-partlabel/<Name>——域侧登记腿的跨重启稳定引用词形)。
	Name string `json:"name,omitempty"`
}

// PartitionRmPayload 是 disk.partition.rm 的 typed payload。
type PartitionRmPayload struct {
	PartitionEvidence
	// Number 是待删除的分区序号(1 起;内核序)。
	Number int `json:"number"`
}

// PartitionMkLabelResult 是建表的成功回执:探针读回的表词(写后必观察的
// 效应侧半)。
type PartitionMkLabelResult struct {
	Device     string `json:"device"`
	MajorMinor string `json:"majorMinor"`
	Label      string `json:"label"`
}

// PartitionMkPartResult 是建分区的成功回执:探针读回的唯一分区条目。
// NodePath 是条目行携带的内核节点名(argv 与读回同词形——canonicalDevice
// 的规范名),Number/StartSector/SizeSector 是表事实。
type PartitionMkPartResult struct {
	Device      string `json:"device"`
	MajorMinor  string `json:"majorMinor"`
	Label       string `json:"label"`
	NodePath    string `json:"nodePath"`
	Number      int    `json:"number"`
	StartSector int64  `json:"startSector"`
	SizeSector  int64  `json:"sizeSector"`
}

// PartitionRmResult 是删分区的成功回执:探针确认缺席的序号。
type PartitionRmResult struct {
	Device     string `json:"device"`
	MajorMinor string `json:"majorMinor"`
	Removed    int    `json:"removed"`
}

// PartitionTools 携带本族的工具绝对路径(参数化常量,部署可覆盖)。
// ProbeTool 是写后必观察探针(sfdisk -d);它缺席时整族不注册——没有读回
// 腿的分区动作不是本族开放的能力(纪律 7:能力不完整就拒绝,不静默降级)。
type PartitionTools struct {
	ProbeTool  string
	PartedTool string
}

// PartitionLabelSupported 报告一个表词是否在本族声明集内(nasd 侧适配
// 消费;false = 词表外,调用方给出 typed 拒绝)。
func PartitionLabelSupported(label string) bool {
	for _, have := range partitionLabels {
		if have == label {
			return true
		}
	}
	return false
}

// RegisterPartitionFamily 登记分区表动作族。工具启动期解析:parted 或
// sfdisk 缺文件都让整族不注册(调用得到 typed unknown-action 拒绝;一个
// 工具服务全部三个动作,部分注册只会伪装能力);相对路径是配置形状错误,
// boot 拒绝(绝不走 PATH)。返回实际注册的动作名(boot 日志素材)。
func (r *Registry) RegisterPartitionFamily(tools PartitionTools) ([]string, error) {
	if tools.PartedTool == "" {
		return nil, nil // 未点名:整族不注册(边界陈述保持诚实)
	}
	partedBin, err := resolveTool(tools.PartedTool)
	if err != nil {
		return nil, err
	}
	if partedBin == "" {
		return nil, nil // 缺 parted:整族不注册(诚实缺席)
	}
	if tools.ProbeTool == "" {
		return nil, nil // 无 sfdisk:没有读回腿,整族不开(诚实缺席)
	}
	probeBin, err := resolveTool(tools.ProbeTool)
	if err != nil {
		return nil, err
	}
	if probeBin == "" {
		return nil, nil // 探针文件缺席:同上,整族不开
	}
	register(r, TypedSpec[PartitionMkLabelPayload]{
		Name: ActionPartitionMkLabel,
		Tool: partedBin,
		Validate: func(p *PartitionMkLabelPayload) error {
			return p.validate()
		},
		Gates: []func(*PartitionMkLabelPayload) error{
			func(p *PartitionMkLabelPayload) error {
				return gateBlockTarget(p.Device, p.MajorMinor, p.Serial, p.SizeBytes)
			},
		},
		Plan: func(p *PartitionMkLabelPayload) (effect, error) {
			device, err := canonicalDevice(p.MajorMinor)
			if err != nil {
				return effect{}, err
			}
			return effect{
				// 主体入审计行（naslo-33pu）：重建了哪块盘的分区表，
				// 取证面从 major:minor 回答。
				subject: p.MajorMinor,
				spawn: &spawnEffect{
					Tool:    partedBin,
					Args:    mklabelArgv(device, p.Label),
					Timeout: partitionFamilyTimeout,
				},
				probe: &probeEffect{
					Tool:            probeBin,
					Args:            []string{"-d", device},
					Timeout:         partitionProbeTimeout,
					UncertainReason: ReasonPostPartitionUnproven,
					Parse: func(stdout string) (any, error) {
						dump, parseErr := parseSfdiskDump(stdout)
						if parseErr != nil {
							return nil, parseErr
						}
						if dump.Label != p.Label || len(dump.Entries) != 0 {
							return nil, fmt.Errorf("partition table after mklabel carries label %q with %d entries, want %q with none",
								dump.Label, len(dump.Entries), p.Label)
						}
						return PartitionMkLabelResult{Device: p.Device, MajorMinor: p.MajorMinor, Label: dump.Label}, nil
					},
				},
			}, nil
		},
	})
	register(r, TypedSpec[PartitionMkPartPayload]{
		Name: ActionPartitionMkPart,
		Tool: partedBin,
		Validate: func(p *PartitionMkPartPayload) error {
			return p.validate()
		},
		Gates: []func(*PartitionMkPartPayload) error{
			func(p *PartitionMkPartPayload) error {
				return gateBlockTarget(p.Device, p.MajorMinor, p.Serial, p.SizeBytes)
			},
		},
		Plan: func(p *PartitionMkPartPayload) (effect, error) {
			device, err := canonicalDevice(p.MajorMinor)
			if err != nil {
				return effect{}, err
			}
			return effect{
				// 主体入审计行（naslo-33pu）：对哪块盘建了分区。
				subject: p.MajorMinor,
				spawn: &spawnEffect{
					Tool:    partedBin,
					Args:    mkpartArgv(device, p.Label, p.Name),
					Timeout: partitionFamilyTimeout,
				},
				probe: &probeEffect{
					Tool:            probeBin,
					Args:            []string{"-d", device},
					Timeout:         partitionProbeTimeout,
					UncertainReason: ReasonPostPartitionUnproven,
					Parse: func(stdout string) (any, error) {
						dump, parseErr := parseSfdiskDump(stdout)
						if parseErr != nil {
							return nil, parseErr
						}
						// 单分区方案的后置条件:恰好一条条目,start/size 为正。
						if dump.Label != p.Label || len(dump.Entries) != 1 {
							return nil, fmt.Errorf("partition table after mkpart carries label %q with %d entries, want %q with exactly one",
								dump.Label, len(dump.Entries), p.Label)
						}
						entry := dump.Entries[0]
						if entry.StartSector <= 0 || entry.SizeSector <= 0 {
							return nil, fmt.Errorf("partition entry %s carries start=%d size=%d; a partition without extents is not a created partition",
								entry.NodePath, entry.StartSector, entry.SizeSector)
						}
						return PartitionMkPartResult{
							Device: p.Device, MajorMinor: p.MajorMinor, Label: dump.Label,
							NodePath: entry.NodePath, Number: entry.Number,
							StartSector: entry.StartSector, SizeSector: entry.SizeSector,
						}, nil
					},
				},
			}, nil
		},
	})
	register(r, TypedSpec[PartitionRmPayload]{
		Name: ActionPartitionRm,
		Tool: partedBin,
		Validate: func(p *PartitionRmPayload) error {
			return p.validate()
		},
		Gates: []func(*PartitionRmPayload) error{
			func(p *PartitionRmPayload) error {
				return gateBlockTarget(p.Device, p.MajorMinor, p.Serial, p.SizeBytes)
			},
		},
		Plan: func(p *PartitionRmPayload) (effect, error) {
			device, err := canonicalDevice(p.MajorMinor)
			if err != nil {
				return effect{}, err
			}
			return effect{
				// 主体入审计行（naslo-33pu）：删了哪块盘上的分区。
				subject: p.MajorMinor,
				spawn: &spawnEffect{
					Tool:    partedBin,
					Args:    rmArgv(device, p.Number),
					Timeout: partitionFamilyTimeout,
				},
				probe: &probeEffect{
					Tool:            probeBin,
					Args:            []string{"-d", device},
					Timeout:         partitionProbeTimeout,
					UncertainReason: ReasonPostPartitionUnproven,
					Parse: func(stdout string) (any, error) {
						dump, parseErr := parseSfdiskDump(stdout)
						if parseErr != nil {
							return nil, parseErr
						}
						for _, entry := range dump.Entries {
							if entry.Number == p.Number {
								return nil, fmt.Errorf("partition entry %s (number %d) is still present after rm", entry.NodePath, entry.Number)
							}
						}
						return PartitionRmResult{Device: p.Device, MajorMinor: p.MajorMinor, Removed: p.Number}, nil
					},
				},
			}, nil
		},
	})
	return []string{ActionPartitionMkLabel, ActionPartitionMkPart, ActionPartitionRm}, nil
}

// validate 是 payload 的词形/证据形状校验(注册期机器校验的声明即契约)。
func (p *PartitionEvidence) validate() error {
	if err := validateMountPath(p.Device, "device"); err != nil {
		return err
	}
	for i := 0; i < len(p.Device); i++ {
		if p.Device[i] == '@' {
			return gateRefuse(ReasonPathForbiddenChars,
				"device %q contains '@' (device references never carry it; privilege.md §2 name discipline)", p.Device)
		}
	}
	if !majorMinorPattern.MatchString(p.MajorMinor) {
		return gateRefuse(ReasonTargetIdentityMismatch,
			"majorMinor %q is not a major:minor kernel identity", p.MajorMinor)
	}
	if p.SizeBytes <= 0 {
		return gateRefuse(ReasonTargetIdentityMismatch,
			"sizeBytes %d is not a positive observation; an evidence-free partition action is a blind one", p.SizeBytes)
	}
	return nil
}

func (p *PartitionMkLabelPayload) validate() error {
	if err := p.PartitionEvidence.validate(); err != nil {
		return err
	}
	return validatePartitionLabel(p.Label)
}

func (p *PartitionMkPartPayload) validate() error {
	if err := p.PartitionEvidence.validate(); err != nil {
		return err
	}
	if err := validatePartitionLabel(p.Label); err != nil {
		return err
	}
	// 分区名词形随表词分流:GPT 必须携带产品封闭词形内的分区名;
	// MBR 没有分区名,携带即词形错误(诚实拒绝,不静默丢弃)。
	switch p.Label {
	case "gpt":
		if !ValidGPTPartitionName(p.Name) {
			return gateRefuse(ReasonPartitionNameInvalid,
				"mkpart partition name %q is not in the product vocabulary (naslo- + 16 lowercase hex): the partition name is the by-partlabel identity key and must be unique per initialization", p.Name)
		}
		return nil
	default: // dos
		if p.Name != "" {
			return gateRefuse(ReasonPartitionNameInvalid,
				"mkpart carries a partition name with a %q table: MBR partitions have no name", p.Label)
		}
		return nil
	}
}

func (p *PartitionRmPayload) validate() error {
	if err := p.PartitionEvidence.validate(); err != nil {
		return err
	}
	if p.Number < 1 {
		return gateRefuse(ReasonTargetIdentityMismatch,
			"partition number %d is not a 1-based kernel partition index", p.Number)
	}
	return nil
}

// validatePartitionLabel 钉死表词封闭词表。
func validatePartitionLabel(label string) error {
	if !PartitionLabelSupported(label) {
		return gateRefuse(ReasonPartitionLabelUnsupported,
			"partition table label %q is not in the family vocabulary (gpt/dos)", label)
	}
	return nil
}

// partedLabelWord 把族词表词翻译成 parted 的工具词:族词表锚在 sfdisk
// 的读回词形(探针比对用它),而 parted 对 MBR 的工具词是 msdos(实机钉:
// parted 对 "dos" 答「无效的字组」)。gpt 两侧同词。
func partedLabelWord(label string) string {
	if label == "dos" {
		return "msdos"
	}
	return label
}

// mklabelArgv 渲染 parted 建表参数(不含 argv[0]):-s(脚本,无交互)+
// 设备 + mklabel + 表词。纯函数,钉测防止任何"顺手加个强制旗标"回归。
func mklabelArgv(device, label string) []string {
	return []string{"-s", device, "mklabel", partedLabelWord(label)}
}

// mkpartArgv 渲染 parted 建分区参数(不含 argv[0]):-s -a optimal(脚本,
// 无交互;对齐声明) + 设备 + mkpart + 名字/类型词(按表词:GPT 分区名
// ——payload 携带的现铸唯一词形,validate 已按封闭谓词核过;MBR 分区类
// 型词) + 0% 100%(整盘单分区方案)。
func mkpartArgv(device, label, name string) []string {
	partitionWord := name
	if label == "dos" {
		partitionWord = partitionTypeMBR
	}
	return []string{"-s", "-a", "optimal", device, "mkpart", partitionWord, "0%", "100%"}
}

// rmArgv 渲染 parted 删分区参数(不含 argv[0])。
func rmArgv(device string, number int) []string {
	return []string{"-s", device, "rm", strconv.Itoa(number)}
}

// PartitionEntry 是 sfdisk -d 读回里的一条分区条目(表事实,不是产品
// 承诺)。Number 是从条目节点名的尾随数字解析的内核分区序号。
type PartitionEntry struct {
	NodePath    string
	Number      int
	StartSector int64
	SizeSector  int64
}

// partitionTableDump 是一次 sfdisk -d 读回的解析结果。Label 是表词
// (gpt|dos;其他词形 = 读回不是承诺的形状)。
type partitionTableDump struct {
	Label   string
	Device  string
	Entries []PartitionEntry
}

// parseSfdiskDump 解析 sfdisk -d 的脚本格式输出:
//
//	label: gpt
//	label-id: ...
//	device: /dev/sdb
//	unit: sectors
//	first-lba: 2048
//	...
//	/dev/sdb1 : start=     2048, size=  ..., type=..., uuid=...
//
// 只依赖机器格式(label:/device:/条目行的 " : start="),不依赖任何本地
// 化消息(警告/错误是本地化散文,绝不参与解析)。条目名按尾随数字解析
// 分区序号(/dev/sdb1→1、/dev/nvme0n1p2→2、/dev/loop0p1→1)。
func parseSfdiskDump(stdout string) (partitionTableDump, error) {
	var dump partitionTableDump
	for _, line := range strings.Split(stdout, "\n") {
		line = strings.TrimSuffix(line, "\r")
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		if key, value, ok := strings.Cut(trimmed, ":"); ok && !strings.Contains(key, " ") {
			switch strings.TrimSpace(key) {
			case "label":
				label := strings.TrimSpace(value)
				if !PartitionLabelSupported(label) {
					return partitionTableDump{}, fmt.Errorf("dump label %q is not in the family vocabulary (gpt/dos)", label)
				}
				dump.Label = label
				continue
			case "device":
				dump.Device = strings.TrimSpace(value)
				continue
			}
		}
		// 条目行:"<节点名> : start=…, size=…, …"(键=值 段从 start= 起;
		// 实机词形,2026-10-10 真实 sfdisk 钉)。非条目行(空行/警告散文)
		// 不带 " : " 分隔,天然跳过。
		if start, rest, ok := strings.Cut(trimmed, " : "); ok && strings.HasPrefix(rest, "start=") {
			nodePath := strings.TrimSpace(start)
			if nodePath == "" {
				return partitionTableDump{}, fmt.Errorf("partition entry line %q carries no device name", trimmed)
			}
			number, numErr := partitionNumberOfNode(nodePath)
			if numErr != nil {
				return partitionTableDump{}, numErr
			}
			startSector, sizeSector, extentsErr := parsePartitionExtents(rest)
			if extentsErr != nil {
				return partitionTableDump{}, extentsErr
			}
			dump.Entries = append(dump.Entries, PartitionEntry{
				NodePath: nodePath, Number: number,
				StartSector: startSector, SizeSector: sizeSector,
			})
		}
	}
	if dump.Label == "" {
		return partitionTableDump{}, fmt.Errorf("dump carries no label line")
	}
	// 条目按序号升序(同输入恒同输出;内核顺序即文件序,这里只是钉死)。
	sort.SliceStable(dump.Entries, func(i, j int) bool {
		return dump.Entries[i].Number < dump.Entries[j].Number
	})
	return dump, nil
}

// parsePartitionExtents 从条目行的 start=/size= 键值段解析扇区区间。
func parsePartitionExtents(rest string) (int64, int64, error) {
	var start, size int64
	haveStart, haveSize := false, false
	for _, field := range strings.Split(rest, ",") {
		key, value, ok := strings.Cut(strings.TrimSpace(field), "=")
		if !ok {
			continue // type=/uuid=/name= 等带引号或裸词的段不参与
		}
		switch strings.TrimSpace(key) {
		case "start":
			n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if err != nil {
				return 0, 0, fmt.Errorf("partition start %q is not a sector number", value)
			}
			start, haveStart = n, true
		case "size":
			n, err := strconv.ParseInt(strings.TrimSpace(value), 10, 64)
			if err != nil {
				return 0, 0, fmt.Errorf("partition size %q is not a sector count", value)
			}
			size, haveSize = n, true
		}
	}
	if !haveStart || !haveSize {
		return 0, 0, fmt.Errorf("partition entry carries no start/size pair")
	}
	return start, size, nil
}

// partitionNumberOfNode 从分区节点名解析内核序号:尾随数字段
// (/dev/sdb1→1、/dev/nvme0n1p2→2、/dev/loop0p1→1)。尾随数字是这个
// 名字族里唯一稳定的序号载体(sfdisk 的条目名 = 父盘名 + 内核分区后缀)。
func partitionNumberOfNode(nodePath string) (int, error) {
	end := len(nodePath)
	for end > 0 && nodePath[end-1] >= '0' && nodePath[end-1] <= '9' {
		end--
	}
	if end == len(nodePath) {
		return 0, fmt.Errorf("partition node %q carries no trailing partition number", nodePath)
	}
	n, err := strconv.Atoi(nodePath[end:])
	if err != nil || n < 1 {
		return 0, fmt.Errorf("partition node %q carries an unusable partition number", nodePath)
	}
	return n, nil
}

// canonicalDevice 把 boot 期内核身份解析为内核规范设备名(/dev/<DEVNAME>;
// sysfs uevent 的 DEVNAME 是内核自己的命名)。分区动作的 argv 与读回同
// 词形全靠它:parted/sfdisk 的分区条目名由内核规范名派生,给 by-id 或
// /dev/block 词形只会让读回条目名变成不存在的路径。
var canonicalDevice = func(majMinor string) (string, error) {
	raw, err := sysfsBlockFile(majMinor, "uevent")
	if err != nil {
		return "", gateRefuse(ReasonStateUnreadable,
			"sysfs uevent of %s unreadable: %v (the device cannot be pinned to a kernel canonical name)", majMinor, err)
	}
	devname := ""
	for _, line := range strings.Split(string(raw), "\n") {
		if key, value, ok := strings.Cut(strings.TrimSpace(line), "="); ok && key == "DEVNAME" {
			devname = strings.TrimSpace(value)
		}
	}
	if devname == "" || strings.Contains(devname, "/") {
		return "", gateRefuse(ReasonStateUnreadable,
			"sysfs uevent of %s carries no usable DEVNAME: the kernel name is the only word parted and sfdisk agree on", majMinor)
	}
	return "/dev/" + devname, nil
}
