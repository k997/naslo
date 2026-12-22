package migrations

// v43:Shared Folder 隐藏两维(naslo-e55;qna/02 §B10、
// docs/02-requirements-summary.md §6「协议层隐藏与 NAS UI 隐藏分开」)。
// shared_folders 追加两个独立的产品开关列:
//
//   - protocol_hidden:「Network/protocol hidden」维——置位时协议面把本
//     共享渲染为网络不可见;SMB renderer 的可解析词是 browseable=no
//     (browsable 别名,消费点在装配 renderInput)。它约束的是协议层的
//     浏览可见性,不动 NAS 自己的管理界面。
//   - ui_hidden:「NAS UI hidden」维——置位时产品列表视图不列出本共享。
//     它只约束呈现层,不动协议面的渲染。
//
// 两维分开设置、互不派生(qna/02 §B10 用户裁决):协议可见但界面不列出、
// 界面列出但协议不可浏览,都是合法组合。
//
// 形状:INTEGER NOT NULL DEFAULT 0 CHECK (0,1),与 read_only 同款。缺省
// 0 = 不隐藏——v008 起的既有 f7k 数据行补 0 后行为逐字不变(既有共享
// 照常渲染/照常列出,不破坏任何在途绑定);ALTER TABLE ADD COLUMN 携带
// 常量缺省,不改既有行(v021/v035 同款加列形状)。
const sharingFolderHiddenV43 = `
ALTER TABLE shared_folders ADD COLUMN protocol_hidden INTEGER NOT NULL DEFAULT 0 CHECK (protocol_hidden IN (0,1));
ALTER TABLE shared_folders ADD COLUMN ui_hidden INTEGER NOT NULL DEFAULT 0 CHECK (ui_hidden IN (0,1))`

func init() {
	register(Migration{Version: 43, SQL: sharingFolderHiddenV43})
}
