package api

// setup_storage_space.go — 首装向导「可选快速创建 Storage Space」步骤的
// 传输面(naslo-d3z.7,02-requirements §20:向导含「可选快速创建 Storage
// Space」一步,允许完全跳过 Storage 初始化)。
//
// 编排裁决(票面要求写明):本票不做向导作用域的 plan/create 端点,选择
// 「独立端点复用」——向导客户端在向导会话内直接驱动 d3z.1 既有端点:
//
//	POST /api/v1/storage/spaces/plan         方案展示(goal 由向导 UI 固定
//	                                         传 SINGLE_DISK;向导快创的
//	                                         执行只走 create-disk,结构上
//	                                         单盘限定——冗余目标问到方案
//	                                         面时,域面签发的诚实签字
//	                                         GOAL_NO_REDUNDANT_BACKEND 逐
//	                                         字呈现,向导不加任何会把它
//	                                         伪装成"本面向导不支持"的过滤)
//	POST /api/v1/storage/spaces/create-disk  创建执行
//
// 依据:bootstrap 签发的就是 d3z.1 两面 guard 所接受的同一会话
// (SessionCookieName,Path=/api/v1),两面同挂 /api/v1 CSRF 门
// (cmd/nasd(已退役,naslo-mht4)/wiring.go routes 表),storage-spaces 的 guard 只要求活会话、
// 不要求向导已完成——向导中途调用零新增授权面。四拒腿闸在域执行面
// (SingleDiskCreator.Create)背后:复用即不旁路,而任何"向导作用域
// create 端点"都是同效应的第二条路径(工程纪律 10:无新增需求不新增
// 抽象)。本文件只补齐既有端点覆盖不了的那件事:向导台账步骤——创建
// 结果的诚实记账与显式跳过。
//
// 记录纪律(写后必观察):POST /api/v1/setup/storage-space 收到 spaceUid
// 时,先经 StorageSpaceSurface.GetSpace 读回台账(存储页读面所用的同一
// 消费者小接口、装配层同一实现——消费衔接不新造查询),观察成功才记录
// {SET, spaceUid, name};typed NOT_FOUND(幽灵 uid)逐字透传且零记录。
// 跳过腿 {skip:true} 零读零效应;本面没有 create 方法,结构上不可能在此
// 产生创建效应。Spaces 未装配(nil)= 观察腿 501 诚实缺席(StorageProber
// nil 同款),跳过腿照常。
//
// 完成语义:§20 该步可选——完成时未作答的 storageSpace 按 SKIPPED 记账
// (未创建是事实),不进 missing、不进 defaultApplied(既有全跳过契约
// 钉死 defaultApplied 恰 3 项,TestWizardAllSkipped)。

import (
	"net/http"
	"strings"

	"naslo/internal/errs"
)

// StorageSpaceStep 记录快速创建步骤的答案:创建结果的空间事实(经台账
// 观察核实的 spaceUid 与行内 name)或显式跳过。本步骤永不出 DEFAULT
// (未作答在完成时按 SKIPPED 记账——"没有创建"没有默认值可填)。
type StorageSpaceStep struct {
	Source   StepSource `json:"source"`
	SpaceUID string     `json:"spaceUid,omitempty"`
	Name     string     `json:"name,omitempty"`
}

type storageSpaceRequest struct {
	Skip     bool   `json:"skip,omitempty"`
	SpaceUID string `json:"spaceUid,omitempty"`
}

// handleStorageSpace 记录快速创建步骤:跳过,或观察核实后的创建结果。
func (s *SetupService) handleStorageSpace(w http.ResponseWriter, r *http.Request, p SessionPrincipal) {
	var req storageSpaceRequest
	if !decodeJSON(w, r, "setup", &req, MaxSetupBodyBytes) {
		return
	}
	var step StorageSpaceStep
	if req.Skip {
		if strings.TrimSpace(req.SpaceUID) != "" {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: skip must not carry a spaceUid", "field", "spaceUid"))
			return
		}
		step = StorageSpaceStep{Source: StepSourceSkipped}
	} else {
		uid := strings.TrimSpace(req.SpaceUID)
		if !printableWithin(uid, 256) {
			writeError(w, "setup", errs.E(errs.CodeSchemaInvalid,
				"setup: spaceUid is required and must be at most 256 printable characters (or set skip=true)",
				"field", "spaceUid"))
			return
		}
		// 面缺席诚实 501:没有台账读面就不能核实创建结果,步骤仍可跳过。
		if s.spaces == nil {
			writeError(w, "setup", errs.E(errs.CodeNotImplemented,
				"setup: the storage ledger read face is not wired on this deployment; the step can be skipped"))
			return
		}
		// 写后必观察:记录的是台账行事实,不是客户端自称。typed 拒绝
		// (幽灵 uid 的 NOT_FOUND 等)逐字透传,零记录。
		view, err := s.spaces.GetSpace(r.Context(), uid)
		if err != nil {
			writeError(w, "setup", err)
			return
		}
		step = StorageSpaceStep{Source: StepSourceSet, SpaceUID: view.UID, Name: view.Name}
	}
	if !s.record(w, func(st *SetupState) { st.StorageSpace = step }) {
		return
	}
	s.writeStateResponse(w, r, p)
}
