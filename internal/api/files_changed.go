package api

// files_changed.go — files.changed 逐动词发布缝(naslo-nro6f,裁决源
// naslo-3ejxi):写动词生效后的跨窗口/跨会话刷新提示,沿 api 层先例
// (upload.go publishUploadChanged)在观察结果处发布。
//
// 覆盖面(逐动词最小全集):
//
//	mkdir/create            生效路径的父目录          (files_write.go)
//	rename                  源父目录 + 目标父目录     (files_write.go)
//	delete                  被删路径的父目录          (files_write.go)
//	update                  所在目录                  (files_update.go)
//	move(同根 200 腿)     源父目录 + 目标父目录     (files_write.go)
//	trash submit            源目录                    (trash.go)
//	trash restore           目标目录(恢复落点)      (trash.go)
//	copy/move/batch(202)   Operation 终态逐项证据   (files_batch_events.go)
//
// extract(files_extract.go 应答观察处,destDir 顶层帧)与 archive save
// (域 ArchiveService 经注入的 ArchiveChangePublisher,输出父目录帧)各自
// 发布;purge 不发(回收站命名空间不可浏览,
// 列表面也不依赖目录帧)。事件语义边界不变(internal/events/doc.go):
// 提示是尽力而为的刷新信号,不是事实通道;周期扫描仍是漏项的权威修复腿
// (internal/domain/content/doc.go)。
//
// 三条发布纪律(upload.go 同款,逐字沿用):
//
//  1. 发布在观察结果处:200 生效重读之后、typed 拒绝(零效果)不发;
//     OPERATION_UNCERTAIN(503)发布——发布窗口的效果已可见,客户端必须
//     刷新(upload UNCERTAIN 腿同裁决)。
//  2. 契约破坏不臆测:空根 / 空路径事实不成帧——猜一个目录比少一条提示
//     更糟(publishUploadChanged 的 PublishedPath 空腿同款)。
//  3. 节流 = 按单操作去重:同 (root, dir) 一帧,不加服务端合并窗口
//     (裁决钉死);连帧行为的合并是消费端(filesApp SSE handler)的义务。
//
// 发布门不在本文件:逐主体可见性(StorageCoverage fail-closed)在 SSE 出口
// 的过滤腿(events.go 三腿结构),发布点只负责把真实变化目录发上总线。

// changedPath is one change-frame candidate: the root id plus the changed
// directory's view-root-relative path ("" = the root itself; the read-plane
// vocabulary files.changed has always carried).
type changedPath struct {
	rootID string
	dirRel string
}

// changedDirOf derives a frame from one effective path fact: the frame
// directory is the fact's parent (a target at the root maps to "",
// parentRelDir 的约定)。An empty root or path fact is a gateway contract
// break — ok=false, never a guessed frame (纪律 2)。
func changedDirOf(rootID, rel string) (changedPath, bool) {
	if rootID == "" || rel == "" {
		return changedPath{}, false
	}
	return changedPath{rootID, parentRelDir(rel)}, true
}

// publishChangedDirs publishes one frame per distinct (root, dir) pair in
// first-seen order (纪律 3:按单操作去重,同目录一帧)。An empty root has
// no authorized word form downstream (fileChangedVisible 丢空根帧)——这里
// 同样不发。nil events = 不发布(提示绝不反客为主)。
func publishChangedDirs(events ChangePublisher, dirs []changedPath) {
	if events == nil || len(dirs) == 0 {
		return
	}
	seen := make(map[changedPath]struct{}, len(dirs))
	for _, d := range dirs {
		if d.rootID == "" {
			continue
		}
		if _, dup := seen[d]; dup {
			continue
		}
		seen[d] = struct{}{}
		events.PublishFileChanged(d.rootID, d.dirRel)
	}
}

// publishWriteFrames 是同步写动词的发布腿(FilesService 与 TrashService
// 共用):把一组生效路径事实折成父目录帧并按单操作去重。rels 里的空串是
// 契约破坏,跳过不臆测。
func publishWriteFrames(events ChangePublisher, rootID string, rels ...string) {
	if events == nil || rootID == "" {
		return
	}
	dirs := make([]changedPath, 0, len(rels))
	for _, rel := range rels {
		if d, ok := changedDirOf(rootID, rel); ok {
			dirs = append(dirs, d)
		}
	}
	publishChangedDirs(events, dirs)
}
