//go:build linux

package main

// faults_test.go — dir 作用域注入的竖切(naslo-2euo、naslo-lme7):粘性
// upload_commit_uncertain 与 once 的 files_permission_denied 收窄到目标
// 落点后,只咬路径标签匹配的调用,跨目录(并行用例的种入/上传/子目录列
// 举)零渗漏;staging 豁免与 once 消费语义不变(豁免只属于有「错窗口」
// 失败形状的 upload_commit_uncertain,见 faults.go 文件头)。

import (
	"errors"
	"testing"

	"naslo/internal/errs"
)

func TestUploadCommitUncertainDirScope(t *testing.T) {
	const viewRoot = ".e2e-data/data"
	t.Run("空 dir 保持全局语义(历史行为)", func(t *testing.T) {
		f := newFaultState()
		if err := f.arm(faultUploadCommitUncertain, false, ""); err != nil {
			t.Fatalf("arm: %v", err)
		}
		for _, label := range []string{viewRoot, viewRoot + "/0-imqf/page-e2e", "/abs/web/.e2e-data/data"} {
			if !f.uploadCommitUncertain(label) {
				t.Fatalf("global fault must bite %q", label)
			}
		}
	})
	t.Run("作用域只咬落点匹配目录,跨目录直通", func(t *testing.T) {
		f := newFaultState()
		if err := f.arm(faultUploadCommitUncertain, false, viewRoot); err != nil {
			t.Fatalf("arm: %v", err)
		}
		if !f.uploadCommitUncertain(viewRoot) {
			t.Fatal("scoped fault must bite its own dir")
		}
		if !f.uploadCommitUncertain("/abs/web/.e2e-data/data") {
			t.Fatal("scoped fault must bite the absolute form of the same dir")
		}
		if f.uploadCommitUncertain(viewRoot + "/0-imqf/page-e2e") {
			t.Fatal("scoped fault must not bite a nested sibling dir")
		}
		if f.uploadCommitUncertain(".e2e-data/data-old") {
			t.Fatal("scoped fault must respect the separator boundary")
		}
		if f.uploadCommitUncertain("0-imqf/sse-e2e") {
			t.Fatal("scoped fault must not bite an unrelated dir")
		}
	})
	t.Run("staging 目录恒放行(作用域内外一致)", func(t *testing.T) {
		f := newFaultState()
		if err := f.arm(faultUploadCommitUncertain, false, ""); err != nil {
			t.Fatalf("arm: %v", err)
		}
		if f.uploadCommitUncertain(viewRoot + "/" + stagingSegment + "/upl-1") {
			t.Fatal("staging dirs are exempt even under a global fault")
		}
	})
	t.Run("once 消费即失效且作用域外不消费", func(t *testing.T) {
		f := newFaultState()
		if err := f.arm(faultUploadCommitUncertain, true, viewRoot); err != nil {
			t.Fatalf("arm: %v", err)
		}
		if f.uploadCommitUncertain(viewRoot + "/0-imqf/page-e2e") {
			t.Fatal("out-of-scope commit must not consume the once fault")
		}
		if !f.uploadCommitUncertain(viewRoot) {
			t.Fatal("in-scope commit must consume the once fault")
		}
		if f.uploadCommitUncertain(viewRoot) {
			t.Fatal("once fault must be spent after consumption")
		}
	})
	t.Run("dir 用在没有路径上下文的 kind 上是 typed SCHEMA_INVALID", func(t *testing.T) {
		f := newFaultState()
		err := f.arm(faultArchiveStall, true, viewRoot)
		var e *errs.Error
		if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
			t.Fatalf("arm(archive_stall, dir) = %v, want SCHEMA_INVALID", err)
		}
		if _, ok := f.armed[faultArchiveStall]; ok {
			t.Fatal("rejected arm must not leave a fault behind")
		}
	})
}

// TestFilesPermissionDeniedDirScope 钉 files_permission_denied 的 dir 作用
// 域(naslo-lme7):arm 带视根时只咬「路径标签落点匹配」的读取(根列举的
// 标签即视根自身),子目录/无关目录直通且不消费 once;空 dir 保持全局
// 历史语义。红档:web/e2e 受控并发两半(round1 作用域外被咬、round2 自身
// 腿被盗 13× resolved hidden),web/test-artifacts/lme7-evidence/。
func TestFilesPermissionDeniedDirScope(t *testing.T) {
	const viewRoot = ".e2e-data/data"
	t.Run("空 dir 保持全局语义(历史行为)", func(t *testing.T) {
		f := newFaultState()
		if err := f.arm(faultFilesPermissionDenied, false, ""); err != nil {
			t.Fatalf("arm: %v", err)
		}
		for _, label := range []string{viewRoot, viewRoot + "/0-imqf/page-e2e", "/abs/web/.e2e-data/data", "0-imqf/sse-e2e"} {
			if f.filesPermissionDenied(label) == nil {
				t.Fatalf("global fault must bite %q", label)
			}
		}
	})
	t.Run("作用域只咬视根列举本身,子目录与无关目录直通", func(t *testing.T) {
		f := newFaultState()
		if err := f.arm(faultFilesPermissionDenied, false, viewRoot); err != nil {
			t.Fatalf("arm: %v", err)
		}
		if f.filesPermissionDenied(viewRoot) == nil {
			t.Fatal("scoped fault must bite its own root listing")
		}
		if f.filesPermissionDenied("/abs/web/.e2e-data/data") == nil {
			t.Fatal("scoped fault must bite the absolute form of the same root")
		}
		for _, label := range []string{
			viewRoot + "/0-imqf/page-e2e", // 并行用例的子目录列举
			viewRoot + "/0-imqf",          // 无关目录(隔代)
			".e2e-data/data-old",          // 分隔符边界:前缀撞上也不算
			"0-imqf/sse-e2e",              // 完全无关的相对形态
		} {
			if err := f.filesPermissionDenied(label); err != nil {
				t.Fatalf("scoped fault must not bite %q: %v", label, err)
			}
		}
	})
	t.Run("once 消费即失效且作用域外不消费", func(t *testing.T) {
		f := newFaultState()
		if err := f.arm(faultFilesPermissionDenied, true, viewRoot); err != nil {
			t.Fatalf("arm: %v", err)
		}
		if err := f.filesPermissionDenied(viewRoot + "/0-imqf/page-e2e"); err != nil {
			t.Fatalf("out-of-scope read must pass: %v", err)
		}
		if f.armed[faultFilesPermissionDenied].once != true {
			t.Fatal("out-of-scope read must not consume the once fault")
		}
		if f.filesPermissionDenied(viewRoot) == nil {
			t.Fatal("in-scope read must be denied")
		}
		if f.filesPermissionDenied(viewRoot) != nil {
			t.Fatal("once fault must be spent after consumption")
		}
	})
	t.Run("dir 用在自身 kind 上不再是 SCHEMA_INVALID(作用域合法)", func(t *testing.T) {
		f := newFaultState()
		if err := f.arm(faultFilesPermissionDenied, true, viewRoot); err != nil {
			t.Fatalf("arm(files_permission_denied, dir) = %v, want accepted", err)
		}
	})
}
