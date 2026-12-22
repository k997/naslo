package blockshare

// volume.go — LUN 映射引用的卷（存储对象）引用词与存在性缝（naslo-kl4r）。
//
// 块共享不进 Storage Space/Shared Folder 模型（§5.4），但 LUN 的 backing
// 终究是某个存储对象。域内只做引用词形校验；「这个词指向的对象此刻是否
// 存在、可否引用、落到哪个具体 backing」是 storage 侧知识，经 VolumeSource
// 缝注入（装配把 storage 域的读面适配进来，域间零 import——archtest
// 规则 (a)；alias.go「消费者声明、装配注入」同款）。
//
// 三态纪律（原则 5）：缝返回 (ok=false, err=nil) 是「缺席」的枚举级
// 证明（typed NOT_FOUND）；err != nil 是证据通道失败（unknown），绝不
// 折算成缺席继续走。缝缺席（nil）是装配缺口，typed 拒绝而不是当作
// 「全部卷不存在」或跳过校验（诚实降级，拒绝 fail-open）。

import (
	"context"
	"path/filepath"
	"unicode"

	"naslo/internal/errs"
)

// VolumeRef 引用一个存储对象（卷）的产品身份词。域内词形校验只钉
// 「引用词」的形状：非空、无空白字符——哪些 id 空间是合法的卷、对象
// 是否存在，是 VolumeSource 缝的词汇与断言（引用词形与存在性断言
// 留给装配侧缝隙注入，本域不 import storage）。
type VolumeRef string

// Valid 报告引用词是否满足域内词形。
func (r VolumeRef) Valid() bool {
	if r == "" {
		return false
	}
	for _, c := range r {
		if unicode.IsSpace(c) {
			return false
		}
	}
	return true
}

// BackingKind 是解析后 backing 的封闭词表：块设备节点或普通文件
// （LIO 的 block/fileio 与 nvmet 的 device/file 两个后端族的共同词汇）。
type BackingKind string

const (
	BackingBlockDevice BackingKind = "block-device"
	BackingFile        BackingKind = "file"
)

// backingKinds 是 backing 封闭词表。
var backingKinds = map[BackingKind]bool{
	BackingBlockDevice: true,
	BackingFile:        true,
}

// Valid 报告 k 是否在 backing 词表内。
func (k BackingKind) Valid() bool { return backingKinds[k] }

// ResolvedVolume 是 VolumeSource 缝的存在性证明产物：一个此刻存在、
// 可引用的存储对象，连同 Provider enact 所需的具体 backing。Path 必须
// 是绝对路径（宿主主机词，configfs 面消费的就是它）。
type ResolvedVolume struct {
	UID  string      // 卷的存储侧稳定身份（回显引用词指向的对象）
	Kind BackingKind // block-device 或 file
	Path string      // 绝对设备节点或文件路径
}

// VolumeSource 是卷存在性与解析缝（消费者侧小接口，装配注入）：
// MapVolume 在 enact 之前经它证明引用对象存在。
type VolumeSource interface {
	// ResolveVolume 解析引用词。三态如实：
	//   (rv, true, nil)  → 对象存在且可引用，rv 是具体 backing；
	//   (rv, false, nil) → 对象缺席（枚举级证明；消费方 typed NOT_FOUND）；
	//   (rv, false, err) → 证据通道失败（unknown；绝不折算成缺席，
	//                      消费方原样上抛）。
	ResolveVolume(ctx context.Context, ref VolumeRef) (ResolvedVolume, bool, error)
}

// validateResolved 复核缝产物满足合同：Kind 在封闭词表内、Path 为
// 绝对路径。合同破坏是装配 bug，typed INTERNAL（不是产品拒绝——
// 产品不该看到形状不合法的解析产物）。
func validateResolved(rv ResolvedVolume) error {
	switch {
	case !rv.Kind.Valid():
		return errs.E(errs.CodeInternal,
			"blockshare: volume seam returned a backing kind outside the closed vocabulary",
			"reason", ReasonBackingInvalid, "kind", string(rv.Kind))
	case !filepath.IsAbs(rv.Path):
		return errs.E(errs.CodeInternal,
			"blockshare: volume seam returned a non-absolute backing path",
			"reason", ReasonBackingInvalid, "path", rv.Path)
	}
	return nil
}
