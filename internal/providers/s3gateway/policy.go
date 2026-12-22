package s3gateway

// 授权行 → 真实 S3 bucket policy(naslo-lim.5;§5.3「后端特有的对象元数据、
// 版本与权限语义由具体 Provider 解释」)。权限的活体机制是网关的 bucket
// policy(实机钉死:Principal=access key ID、Action=S3 动作枚举;ro 动作集
// 实时拒绝 PutObject,rw 集放行 Put/Delete,DeleteBucket 未授予即拒绝)。
// 本文件把 plan 的 grant 行确定性渲染成 policy 文档字节:
//
//   - 同一输入恒同字节(账户字节序、动作字节序、固定字段序、固定缩进);
//   - 文档字节经 PutBucketPolicy 上后端,GetBucketPolicy 原样返回所存
//     字符串(实机 roundtrip 逐字钉死)——观察面据此做字节级写后读比对;
//   - 空 grant 集 → 无文档(活体策略应缺席,NoSuchBucketPolicy 是正面
//     证据;缺席参数不回填,naslo-5cq);
//   - Resource 映射:每条语句同时携带 bucket ARN 与 bucket/* ARN(实机
//     验证的形状;强制语义在 Action 枚举,ro 集不含 PutObject 即拒绝写)。
//
// SID 形状:NAS + 四位序号(排序后位置,1 起)。确定性优先;人类可读性
// 不是本契约的一部分。

import (
	"fmt"
	"sort"
	"strings"
)

// grantVocabulary 是 NAS 配置面可授予的 S3 动作集——实机验证过的子集
// (v1.8.0 真容器:ro 集 {GetObject,ListBucket} 实时拒绝 PutObject,rw 集
// 放行 Put/Delete,DeleteBucket 未授予即拒绝;每词都在真机上跑过正/负腿)。
// 词汇外动作 typed 拒绝:不发明未经实机钉死的授权面(原则 9:后端行为
// 实机钉死;能力扩展 = 先实机验证、再扩词汇)。
var grantVocabulary = map[string]bool{
	"s3:GetObject":    true,
	"s3:PutObject":    true,
	"s3:DeleteObject": true,
	"s3:ListBucket":   true,
}

// grantVocabularyList 是词汇的确定性列表(错误文本用)。
func grantVocabularyList() string {
	acts := make([]string, 0, len(grantVocabulary))
	for a := range grantVocabulary {
		acts = append(acts, a)
	}
	sort.Strings(acts)
	return strings.Join(acts, ", ")
}

// bucketLevelActions 是作用于 bucket 本体(ARN 不带 /*)的动作;其余词汇
// 动作作用于对象(ARN 带 /*)。实机验证集:ListBucket 管枚举,Get/Put/
// DeleteObject 管对象。
var bucketLevelActions = map[string]bool{
	"s3:ListBucket": true,
}

// policyDocument renders the deterministic bucket policy bytes for one
// bucket's grant rows. Empty grants ⇒ empty bytes (no policy is the declared
// state; the caller applies absence by deleting/omitting, never by writing
// an empty document).
func policyDocument(bucket string, grants []Grant) string {
	if len(grants) == 0 {
		return ""
	}
	// 确定性自守:调用方传入的行序/动作序不信任,本函数内排序——同一
	// 授权集恒同字节,与渲染管线解耦。
	ordered := make([]Grant, len(grants))
	copy(ordered, grants)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].Account < ordered[j].Account })
	grants = ordered
	var b strings.Builder
	b.WriteString("{\n")
	b.WriteString("  \"Statement\": [\n")
	for i, g := range grants {
		bucketARN := fmt.Sprintf("arn:aws:s3:::%s", bucket)
		objectsARN := bucketARN + "/*"
		acts := make([]string, len(g.Actions))
		copy(acts, g.Actions)
		sort.Strings(acts)
		b.WriteString("    {\n")
		fmt.Fprintf(&b, "      \"Sid\": \"NAS%04d\",\n", i+1)
		b.WriteString("      \"Effect\": \"Allow\",\n")
		fmt.Fprintf(&b, "      \"Principal\": {\"AWS\": \"%s\"},\n", g.Account)
		fmt.Fprintf(&b, "      \"Action\": %s,\n", jsonStringArray(acts))
		// Resource:bucket 级与对象级 ARN 都在语句里(实机验证的形状);
		// 顺序固定 bucket 后 /*,与实机 roundtrip 样本同形。
		fmt.Fprintf(&b, "      \"Resource\": [\"%s\", \"%s\"]\n", bucketARN, objectsARN)
		if i < len(grants)-1 {
			b.WriteString("    },\n")
		} else {
			b.WriteString("    }\n")
		}
	}
	b.WriteString("  ]\n")
	b.WriteString("}")
	return b.String()
}

// jsonStringArray renders a JSON string array with fixed formatting (one
// line, sorted input assumed — callers pass grant-ordered actions).
func jsonStringArray(items []string) string {
	var b strings.Builder
	b.WriteString("[")
	for i, it := range items {
		if i > 0 {
			b.WriteString(", ")
		}
		b.WriteString("\"" + it + "\"")
	}
	b.WriteString("]")
	return b.String()
}
