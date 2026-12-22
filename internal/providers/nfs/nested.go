package nfs

// nested.go — 导出集的嵌套祖先检测(naslo-uwy6;docs/architecture.md
// §5.2:224「嵌套导出须提示权限范围和文件系统边界风险」)。
//
// 产品事实(票面取证):同一片片段文件导出父子路径(如 /data 与
// /data/sub)时,按 exports(5) 语义父导出的客户端可经父路径访问子目录
// 内容——子目录对其他客户端的窄授权不构成对父客户端的边界;跨文件系统
// 的嵌套边界行为亦不同。产品不提示,用户按子导出客户端清单推断访问范围
// 会失真。这是提示缺口,不是数据逃逸:检测只做路径祖先判定,两种风险
// (权限范围/文件系统边界)由调用方的呈现层原文携带,是否补 fsid 由实机
// 竖切钉死后另行裁决(纪律 9)。
//
// 纯函数:零 IO、零环境读取;输入是装配层组装的 ExportSpec 集(宿主侧
// 绝对路径已解析),输出是成对父子路径清单(确定性序:父路径字节序,
// 同父按子路径)。规范化:逐路径 filepath.Clean 后按路径段边界判祖先
// (前缀 + 段边界字符 '/'),不做字符串前缀误判(/data 不是 /database
// 的祖先)。

import (
	"path/filepath"
	"sort"
	"strings"
)

// NestedExportPair 是导出集中一对父子路径:ParentPath 是 ChildPath 的
// 祖先(按路径段边界)。
type NestedExportPair struct {
	ParentPath string
	ChildPath  string
}

// NestedExports 对导出集做规范化路径祖先检测,返回全部父子对(去重、
// 确定性序:父路径字节序,同父按子路径)。无嵌套 = nil。路径重复(渲染
// 入口会 typed 拒绝的形状)不产生自配对。
func NestedExports(exports []ExportSpec) []NestedExportPair {
	seen := make(map[NestedExportPair]bool)
	for i := range exports {
		parent := filepath.Clean(exports[i].Path)
		for j := range exports {
			if i == j {
				continue
			}
			child := filepath.Clean(exports[j].Path)
			if nestedExportAncestor(parent, child) {
				seen[NestedExportPair{ParentPath: parent, ChildPath: child}] = true
			}
		}
	}
	if len(seen) == 0 {
		return nil
	}
	out := make([]NestedExportPair, 0, len(seen))
	for p := range seen {
		out = append(out, p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].ParentPath != out[j].ParentPath {
			return out[i].ParentPath < out[j].ParentPath
		}
		return out[i].ChildPath < out[j].ChildPath
	})
	return out
}

// nestedExportAncestor 判定 parent 是否 child 的祖先(按路径段边界):
// 前缀命中且前缀终止在段边界('/' 或整串相等);相等不算祖先(同路径
// 重复是渲染入口的拒绝形状,不在此冒充嵌套)。"/" 恒是祖先,但渲染入口
// 钉死不导出根——防御性保留该判定(根之下一切皆嵌套,如实提示)。
func nestedExportAncestor(parent, child string) bool {
	if parent == "" || child == "" || parent == child {
		return false
	}
	if !strings.HasPrefix(child, parent) {
		return false
	}
	return len(child) == len(parent) || child[len(parent)] == '/'
}
