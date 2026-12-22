//go:build linux

package main

// faults.go — e2e 故障注入面(-faults 时挂载 POST/DELETE /e2e/faults)。
//
// **仅测试进程:生产装配绝不挂载**(cmd/nasd/naslo-226 没有这个面;生产
// 的故障演练走真实 IO 条件,不走注入)。注入按"离生产缝最近"的两条路选:
//
//   - files_permission_denied:fileGateway 适配器下次调用返回 typed
//     PERMISSION_DENIED("files: access to this root was revoked"),模拟
//     撤权后客户端的 403;once 消费即失效,否则保持到 DELETE。
//     dir 作用域(naslo-lme7):armed 时的 Dir 字段把注入收窄到「路径标签
//     落点匹配」的读取。标签是「视根 + rel」的全路径(faultFileGateway
//     折算;根列举 rel="" 的标签即视根自身),与 Dir 做分隔符边界后缀
//     匹配(绝对/相对形态都命中),不匹配的读取直通。理由:assembly.
//     FileGateway.PreCheck func() error 无 root/path 上下文,消费只能是
//     全局的;6 workers 共享一个 harness 时,arm 与自身腿之间任意 files
//     调用(并行用例的子目录列举/上传/缩略图)都会吞掉 once shot,arm
//     自身腿反而拿不到拒绝(round-full3 的 error box 13× resolved 但
//     hidden/空,naslo-lme7 在案;受控并发红档两半——作用域外调用被咬、
//     自身腿被盗——见 web/test-artifacts/lme7-evidence/)。作用域后 once
//     只被落域内的读取消费,跨用例渗漏断流。staging 豁免不适用:该缝只
//     接读取面,harness 流程没有经 gateway 的 staging 读取,撤权拒绝在
//     任何路径上都是合法语义,不存在「注入错窗口」的失败形状(对照
//     upload_commit_uncertain 的 staging 豁免理由:fsync 注入有错窗口)。
//
//   - upload_commit_uncertain:走 domain 的 UploadHooks.SyncDir 真实缝
//     (internal/domain/files/upload.go 的 Hooks 契约:覆盖目录 fsync)。
//     Commit 序中 rename 成功之后的目标目录 fsync 失败,正是 IO-001 的
//     发布窗口——upload_service.go 走 markUncertain → 账本 COMMIT_UNCERTAIN
//     → typed OPERATION_UNCERTAIN(503 + Uncertain 结果)。staging 目录的
//     fsync(重命名前、以及重命名后的尽力而为重刷)按 .naslo-staging 段
//     识别放行:注入它只会造成 rename 之前的 SERVER_BUSY(什么都没发布),
//     不是发布窗口。
//     dir 作用域(naslo-2euo):armed 时的 Dir 字段把注入收窄到「目标目录
//     落点匹配」的 commit——SyncDir label 与 Dir 做分隔符边界后缀匹配
//     (绝对/相对形态都命中),不匹配的目录直通。理由:once:false 的粘性
//     语义是 files-acceptance 不确定腿对自己 commit 的防盗保证,但无作用
//     域时它在整条用例期间咬住 harness 内全部 commit——6 workers 下并行
//     的 files-pagination(105 连发种入)与 files-sse-relist(种入)在
//     两轮全套里逐字吃到注入的 FSYNC_FAILED(COMMIT_UNCERTAIN 503),
//     结构性误伤在案(web/e2e 票 naslo-2euo 考古)。作用域后粘性只作用于
//     自己的目录,跨用例零渗漏。
//
//   - archive_stall(naslo-unoi):归档取消腿的确定性停靠。停靠点选在域
//     handler 的成员授权(internal/domain/files/archive_service.go handle:
//     deadlineCtx 之下的 Authorize 调用)——这是全链唯一带 ctx deadline
//     的授权调用(Submit/冻结扫描/OpenArchive 都走普通请求 ctx),据此
//     可以无竞地区分「handler 在飞行中」与「HTTP 面在读行」。armed 后
//     handler 停在该授权上直到其 ctx 取消并返回 ctx.Err():浏览器面点
//     取消(Runner.requestCancel 取消 operation ctx)→ handler 协作退出
//     → cancelRequested 胜出 → 落 cancelled。消费型(once 语义),POST
//     /e2e/faults once=true 即一次停靠。

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"path/filepath"
	"strings"
	"sync"

	"naslo/internal/api"
	"naslo/internal/assembly"
	"naslo/internal/domain/files"
	"naslo/internal/errs"
	"naslo/internal/jsonx"
)

// Fault kinds(POST /e2e/faults body 的 kind 词汇)。
const (
	faultFilesPermissionDenied = "files_permission_denied"
	faultUploadCommitUncertain = "upload_commit_uncertain"
	faultArchiveStall          = "archive_stall"
)

// maxFaultsBodyBytes 是故障注入请求的 body 预算(信封式拒绝,与 api 面同
// 姿态;端点本身不鉴权——它只在 -faults 测试进程挂载,loopback 专用)。
const maxFaultsBodyBytes = 8 << 10

// faultCall 记录一个就绪故障:once 消费即失效,否则保持到 DELETE 清除。
// dir 是目标落点作用域(见文件头):files_permission_denied 按读取路径、
// upload_commit_uncertain 按 commit 落点做分隔符边界后缀匹配;空 = 全局
// (历史语义)。archive_stall 无路径上下文,带 dir 是 typed SCHEMA_INVALID。
type faultCall struct {
	once bool
	dir  string
}

// faultState 承载就绪的故障。并发安全:files gateway 与 upload hooks 在
// 请求 goroutine 里消费,故障面在 handler goroutine 里注册。
type faultState struct {
	mu    sync.Mutex
	armed map[string]faultCall
}

func newFaultState() *faultState {
	return &faultState{armed: map[string]faultCall{}}
}

// arm 注册一次故障;kind 未知名是 typed SCHEMA_INVALID(端点词表钉死,
// 不接受拼错悄悄变 no-op);dir 只属于 files_permission_denied 与
// upload_commit_uncertain(各自的目标落点作用域),别的 kind 带上它同样
// SCHEMA_INVALID(同理不静默吞)。
func (f *faultState) arm(kind string, once bool, dir string) error {
	switch kind {
	case faultFilesPermissionDenied, faultUploadCommitUncertain, faultArchiveStall:
	default:
		return errs.E(errs.CodeSchemaInvalid, "e2e: unknown fault kind", "kind", kind)
	}
	if dir != "" && kind == faultArchiveStall {
		return errs.E(errs.CodeSchemaInvalid, "e2e: dir scope only applies to files_permission_denied and upload_commit_uncertain", "kind", kind)
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	f.armed[kind] = faultCall{once: once, dir: dir}
	return nil
}

// clear 撤销全部就绪故障。
func (f *faultState) clear() {
	f.mu.Lock()
	defer f.mu.Unlock()
	f.armed = map[string]faultCall{}
}

// clearKind 只清一个 kind 的就绪故障(naslo-6tbiy):workers 并行下故障
// 库是跨用例共享面,用例收尾的全清会把并行用例的粘性注入一起拆掉(runner
// 二轮实证:acceptance 的 upload_commit_uncertain 粘性注入被并行 archive
// 用例收尾的 DELETE 全清拆掉,UNCERTAIN 腿整条不再发生)。kind 为空 =
// 全清(兼容既有"收尾清场"语义)。
func (f *faultState) clearKind(kind string) {
	if kind == "" {
		f.clear()
		return
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	delete(f.armed, kind)
}

// validateKind 复用 arm 的词表校验(DELETE 按 kind 清除同表钉死,拼错
// 不许悄悄变 no-op)。
func (f *faultState) validateKind(kind string) error {
	switch kind {
	case faultFilesPermissionDenied, faultUploadCommitUncertain, faultArchiveStall:
		return nil
	default:
		return errs.E(errs.CodeSchemaInvalid, "e2e: unknown fault kind", "kind", kind)
	}
}

// take 消费一次就绪故障:命中返回 true;once 故障命中即失效。
func (f *faultState) take(kind string) bool {
	f.mu.Lock()
	defer f.mu.Unlock()
	call, ok := f.armed[kind]
	if !ok {
		return false
	}
	if call.once {
		delete(f.armed, kind)
	}
	return true
}

// filesPermissionDenied 在 files_permission_denied 就绪且路径标签落域内时
// 返回 typed 拒绝。作用域(空 = 全局;非空 = 分隔符边界后缀匹配,与
// uploadCommitUncertain 的 dir 作用域同源)与 once 消费在同一临界区内:
// 并发读取不会双双命中同一次 once 故障,作用域外的读取不消费(naslo-lme7)。
func (f *faultState) filesPermissionDenied(path string) error {
	f.mu.Lock()
	defer f.mu.Unlock()
	call, ok := f.armed[faultFilesPermissionDenied]
	if !ok {
		return nil
	}
	if call.dir != "" && !hasDirBoundarySuffix(path, call.dir) {
		return nil
	}
	if call.once {
		delete(f.armed, faultFilesPermissionDenied)
	}
	return errs.E(errs.CodePermissionDenied, "files: access to this root was revoked")
}

// uploadCommitUncertain 报告该目录 fsync 是否注入失败:staging 目录恒放行
// (见文件头注释),其余目录先过 dir 作用域(空 = 全局;非空 = 分隔符边界
// 后缀匹配),命中即注入。作用域判定与 once 消费在同一临界区内,并发
// commit 不会双双命中同一次 once 故障。
func (f *faultState) uploadCommitUncertain(dir string) bool {
	for _, seg := range strings.Split(filepath.ToSlash(dir), "/") {
		if seg == stagingSegment {
			return false
		}
	}
	f.mu.Lock()
	defer f.mu.Unlock()
	call, ok := f.armed[faultUploadCommitUncertain]
	if !ok {
		return false
	}
	if call.dir != "" && !hasDirBoundarySuffix(dir, call.dir) {
		return false
	}
	if call.once {
		delete(f.armed, faultUploadCommitUncertain)
	}
	return true
}

// hasDirBoundarySuffix 报告 label 是否以 dir 为分隔符边界的后缀(相等或
// 「/dir」结尾):「.e2e-data/data」命中「.e2e-data/data」与
// 「/abs/web/.e2e-data/data」,不命中「.e2e-data/data-old」或
// 「.e2e-data/data/0-imqf/page-e2e」。
func hasDirBoundarySuffix(label, dir string) bool {
	if label == dir {
		return true
	}
	return strings.HasSuffix(label, string(filepath.Separator)+dir)
}

// archiveStall 报告 archive_stall 是否就绪(消费型:命中即失效)。停靠
// 语义见文件头;调用方(harnessArchiveAuthorizer)只在带 deadline 的
// 授权调用上消费。
func (f *faultState) archiveStall() bool {
	return f.take(faultArchiveStall)
}

// uploadFaultHooks 把 upload_commit_uncertain 接到 domain 的真实缝
// (UploadHooks.SyncDir);-faults 关闭时 faultState 永不就绪,hooks 恒
// 直通真实 fsync。
func uploadFaultHooks(f *faultState) files.UploadHooks {
	return files.UploadHooks{
		SyncDir: func(dir string) error {
			if f.uploadCommitUncertain(dir) {
				return errors.New("e2e: injected destination-directory fsync failure")
			}
			return nil
		},
	}
}

// faultFileGateway 把 files_permission_denied 的作用域判定接到每次读取的
// 路径上(naslo-lme7):assembly.FileGateway 的 PreCheck func() error 无
// root/path 上下文,经它消费只能是全局的(见文件头);网关三方法签名自带
// (rootID, rel),在此折算「视根 + rel」的全路径标签交给 faultState 判定,
// 拒绝逐字透传。-faults 关闭时 faultState 永不就绪,恒直通。生产装配不
// 经此包装(裸用 assembly.FileGateway,PreCheck 恒 nil)。
type faultFileGateway struct {
	inner  assembly.FileGateway
	faults *faultState
	// root 是视根路径(与 -data-dir 同词形,相对/绝对皆可):标签 =
	// 视根 + rel,与 arm 侧 Dir 的形态经分隔符边界后缀匹配对齐。
	root string
}

// label 折算该次调用的全路径标签;rel 为空(根列举)时标签即视根自身。
func (g faultFileGateway) label(rel string) string {
	if rel == "" {
		return g.root
	}
	return filepath.Join(g.root, filepath.FromSlash(rel))
}

func (g faultFileGateway) StatObject(ctx context.Context, rootID, rel string) (api.ObjectInfo, api.ObjectIdentity, error) {
	if err := g.faults.filesPermissionDenied(g.label(rel)); err != nil {
		return api.ObjectInfo{}, api.ObjectIdentity{}, err
	}
	return g.inner.StatObject(ctx, rootID, rel)
}

func (g faultFileGateway) OpenObject(ctx context.Context, rootID, rel string) (api.ObjectHandle, error) {
	if err := g.faults.filesPermissionDenied(g.label(rel)); err != nil {
		return nil, err
	}
	return g.inner.OpenObject(ctx, rootID, rel)
}

func (g faultFileGateway) ListDir(ctx context.Context, rootID, rel, after string, limit int) (
	[]api.DirEntry, string, bool, api.ObjectIdentity, error) {
	if err := g.faults.filesPermissionDenied(g.label(rel)); err != nil {
		return nil, "", false, api.ObjectIdentity{}, err
	}
	return g.inner.ListDir(ctx, rootID, rel, after, limit)
}

// faultRequest 是 POST /e2e/faults 的 body。Dir 仅 files_permission_denied
// 与 upload_commit_uncertain 接受:目标落点(分隔符边界后缀匹配,绝对/
// 相对形态皆可);空 = 全局。
type faultRequest struct {
	Kind string `json:"kind"`
	Once bool   `json:"once,omitempty"`
	Dir  string `json:"dir,omitempty"`
}

// faultServer serves POST /e2e/faults(arm)与 DELETE /e2e/faults(clear)。
type faultServer struct {
	state *faultState
}

func (s *faultServer) ServeHTTP(w http.ResponseWriter, r *http.Request) {
	switch r.Method {
	case http.MethodPost:
		body, err := io.ReadAll(io.LimitReader(r.Body, maxFaultsBodyBytes+1))
		if err != nil {
			writeFaultError(w, errs.E(errs.CodeMalformedBody, "e2e: request body unreadable"))
			return
		}
		if len(body) > maxFaultsBodyBytes {
			writeFaultError(w, errs.E(errs.CodePayloadTooLarge, "e2e: request body exceeds the limit"))
			return
		}
		var req faultRequest
		if err := jsonx.DecodeStrict(body, &req); err != nil {
			writeFaultError(w, err)
			return
		}
		if err := s.state.arm(req.Kind, req.Once, req.Dir); err != nil {
			writeFaultError(w, err)
			return
		}
		writeFaultJSON(w, http.StatusOK, map[string]any{"armed": req.Kind, "once": req.Once})
	case http.MethodDelete:
		// ?kind=<kind> 只清该 kind(naslo-6tbiy):并行用例各自收尾各自的
		// 注入,互不拆台;无参 = 全清(兼容既有清场语义)。
		kind := r.URL.Query().Get("kind")
		if kind != "" {
			if err := s.state.validateKind(kind); err != nil {
				writeFaultError(w, err)
				return
			}
		}
		s.state.clearKind(kind)
		writeFaultJSON(w, http.StatusOK, map[string]any{"cleared": true, "kind": kind})
	default:
		w.Header().Set("Allow", "POST, DELETE")
		writeFaultError(w, errs.E(errs.CodeMethodNotAllowed, "e2e: faults surface requires POST or DELETE"))
	}
}

func writeFaultJSON(w http.ResponseWriter, status int, v any) {
	data, err := json.Marshal(v)
	if err != nil {
		http.Error(w, `{"error":{"code":"INTERNAL","message":"response encoding failed"}}`,
			http.StatusInternalServerError)
		return
	}
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_, _ = w.Write(data)
}

// writeFaultError 渲染标准信封;非 typed 错误收敛为稳定 INTERNAL。
func writeFaultError(w http.ResponseWriter, err error) {
	var e *errs.Error
	if errors.As(err, &e) {
		writeFaultJSON(w, e.Code.HTTPStatus(), e.Envelope())
		return
	}
	writeFaultJSON(w, errs.CodeInternal.HTTPStatus(),
		errs.E(errs.CodeInternal, "e2e: internal error").Envelope())
}
