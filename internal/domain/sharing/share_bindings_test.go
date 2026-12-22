package sharing

// 协议 binding 验收测试(naslo-f7k.1,architecture.md §5.2):
//   - 多协议 binding 独立:同一 folder 多协议各一行,各自公开名/配置;
//   - 一个 binding 写入失败不回滚其他(注入:单腿 Mutate 故障,兄弟
//     binding 落库不受影响,folder 行原样);
//   - 协议权限语义冲突产告警数据:冲突场景产出 ConflictWarning,主
//     记录照常落库(不强行统一、不阻塞写入);
//   - 词汇/配置准入(旧仓 TestShareAdmissionRejections 的 JSON 纪律
//     由 BindingSpec.ConfigJSON 的 jsonx.DecodeStrict 承担:重复键、
//     未知结构、非法 JSON 全拒);
//   - 重复协议是确定性冲突(ALREADY_EXISTS,不重试);
//   - 对不存在/已删除 folder 的挂接拒绝。

import (
	"context"
	"database/sql"
	"errors"
	"fmt"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
)

func TestMapShareBindingColumns(t *testing.T) {
	created := jsonx.FormatTime(time.Date(2026, 10, 10, 12, 0, 0, 0, time.UTC))
	updated := jsonx.FormatTime(time.Date(2026, 10, 10, 12, 1, 0, 0, time.UTC))
	got, err := mapBindingColumns("shb-map", "shf-map", "SMB", "public-media",
		SemanticsWindowsACL, `{"browseable":false}`, BindingDisabled, 7, created, updated)
	if err != nil {
		t.Fatalf("mapBindingColumns: %v", err)
	}
	if got.UID != "shb-map" || got.FolderUID != "shf-map" || got.Protocol != "SMB" ||
		got.ShareName != "public-media" || got.AccessSemantics != SemanticsWindowsACL ||
		got.ConfigJSON != `{"browseable":false}` || got.Status != BindingDisabled || got.EntityVersion != 7 ||
		jsonx.FormatTime(got.CreatedAt) != created || jsonx.FormatTime(got.UpdatedAt) != updated {
		t.Fatalf("mapped binding columns = %+v", got)
	}
}

func mustSeedFolder(t *testing.T, db *sqlite.DB) Folder {
	t.Helper()
	ctx := context.Background()
	seedSpace(t, db, "spc-a", "disk-a", "uuid-a")
	f, err := CreateFolder(ctx, db, FolderSpec{Name: "media", SpaceUID: "spc-a", Path: "media"})
	if err != nil {
		t.Fatalf("seed folder: %v", err)
	}
	return f
}

// 验收:同 folder 多协议 binding 独立落行,权限语义不同即产冲突告警,
// 主记录照常落库(§5.2:警告不强行统一、不阻塞写入)。
func TestBindingRoundTripAndConflictWarnings(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	f := mustSeedFolder(t, db)

	smb, warnings, err := CreateBinding(ctx, db, f.UID, BindingSpec{
		Protocol: "smb", ShareName: "MediaShare", AccessSemantics: SemanticsWindowsACL,
		ConfigJSON: `{"guestOk": false}`,
	})
	if err != nil {
		t.Fatalf("create smb binding: %v", err)
	}
	if len(warnings) != 0 {
		t.Fatalf("single binding cannot conflict with itself: %+v", warnings)
	}
	if smb.Protocol != "SMB" || smb.ShareName != "MediaShare" ||
		smb.AccessSemantics != SemanticsWindowsACL || smb.Status != BindingEnabled ||
		smb.EntityVersion != 1 || smb.ConfigJSON != `{"guestOk": false}` {
		t.Fatalf("binding round-trip: %+v", smb)
	}

	nfs, warnings, err := CreateBinding(ctx, db, f.UID, BindingSpec{
		Protocol: "nfs", ShareName: "media-nfs", AccessSemantics: SemanticsPOSIXPortable,
	})
	if err != nil {
		t.Fatalf("create nfs binding: %v", err)
	}
	if len(warnings) != 1 {
		t.Fatalf("semantic clash must produce exactly 1 warning, got %+v", warnings)
	}
	w := warnings[0]
	if w.Kind != WarningSemanticsMismatch || w.FolderUID != f.UID {
		t.Fatalf("warning shape: %+v", w)
	}
	pair := map[string]bool{w.ProtocolA: true, w.ProtocolB: true}
	if !pair["SMB"] || !pair["NFS"] {
		t.Fatalf("warning must name both protocols: %+v", w)
	}
	if !strings.Contains(w.Detail, SemanticsWindowsACL) || !strings.Contains(w.Detail, SemanticsPOSIXPortable) {
		t.Fatalf("warning detail must name both semantics: %q", w.Detail)
	}
	// 冲突不阻塞写入:nfs 行照常落库。
	back, err := GetBinding(ctx, db, nfs.UID)
	if err != nil {
		t.Fatalf("conflicting binding row must persist: %v", err)
	}
	if back.FolderUID != f.UID {
		t.Fatalf("binding attachment: %+v", back)
	}
	// 呈现入口:FolderConflicts 从行重算同一告警(派生数据,单一事实源)。
	fromRows, err := FolderConflicts(ctx, db, f.UID)
	if err != nil {
		t.Fatalf("folder conflicts: %v", err)
	}
	if len(fromRows) != 1 || fromRows[0].Kind != WarningSemanticsMismatch {
		t.Fatalf("FolderConflicts = %+v, want 1 semantics-mismatch warning", fromRows)
	}
}

// 同语义 binding 不产告警。
func TestBindingNoWarningOnSameSemantics(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	f := mustSeedFolder(t, db)

	if _, w, err := CreateBinding(ctx, db, f.UID, BindingSpec{Protocol: "smb", ShareName: "s1", AccessSemantics: SemanticsNative}); err != nil || len(w) != 0 {
		t.Fatalf("smb: %+v %v", w, err)
	}
	if _, w, err := CreateBinding(ctx, db, f.UID, BindingSpec{Protocol: "webdav", ShareName: "s2", AccessSemantics: "Native"}); err != nil || len(w) != 0 {
		t.Fatalf("webdav (case-normalized to NATIVE) must not clash: %+v %v", w, err)
	}
}

// errInjected 是持久面注入的确定性失败(模拟单腿落库故障)。
var errInjected = errors.New("injected: single-leg write failure")

func TestBindingFailuresAreIndependent(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	f := mustSeedFolder(t, db)

	specs := []BindingSpec{
		{Protocol: "SMB", ShareName: "media-smb", AccessSemantics: SemanticsWindowsACL},
		{Protocol: "NFS", ShareName: "media-nfs", AccessSemantics: SemanticsPOSIXPortable},
		{Protocol: "WEBDAV", ShareName: "media-web", AccessSemantics: SemanticsNative},
	}
	inject := &faultDB{inner: db, failOnMutate: 2, failWith: errInjected}

	results := PublishBindings(ctx, inject, f.UID, specs)
	if len(results) != 3 {
		t.Fatalf("results = %d, want 3", len(results))
	}
	// 第二腿(SMB=1 落库成功,NFS 注入失败,WEBDAV=3 成功)。
	if results[0].Err != nil || results[2].Err != nil {
		t.Fatalf("sibling legs must succeed: %v / %v", results[0].Err, results[2].Err)
	}
	if !errors.Is(results[1].Err, errInjected) {
		t.Fatalf("injected leg err = %v, want %v", results[1].Err, errInjected)
	}
	// 兄弟落库不受影响:注入失败只消灭自己那条腿。
	list, err := ListBindings(ctx, db, f.UID)
	if err != nil {
		t.Fatalf("list bindings: %v", err)
	}
	if len(list) != 2 {
		t.Fatalf("sibling bindings must survive the injected leg: %+v", list)
	}
	var protocols []string
	for _, b := range list {
		if b.Protocol == "NFS" {
			t.Fatalf("injected leg must not persist: %+v", list)
		}
		protocols = append(protocols, b.Protocol)
	}
	if strings.Join(protocols, ",") != "SMB,WEBDAV" {
		t.Fatalf("survivors = %v, want SMB,WEBDAV", protocols)
	}
	// folder 主记录原样:失败腿从不触碰它。
	got, err := GetFolder(ctx, db, f.UID)
	if err != nil || got.Status != FolderActive || got.EntityVersion != 1 {
		t.Fatalf("folder changed under binding failures: %+v (%v)", got, err)
	}
	// 告警呈现于成功腿:兄弟落库后语义冲突照常产出(不阻塞写入)。
	if len(results[2].Warnings) == 0 {
		t.Fatalf("webdav leg must report the SMB/WEBDAV semantics clash: %+v", results[2])
	}
}

// faultDB 是 ControlDB 消费面上的故障注入:第 failOnMutate 次 Mutate
// 直接失败(不进事务),其余透传。它钉住验收场景:一个 binding 写入
// 失败,兄弟 binding 落库不受影响(§5.2:一个协议失败不阻断其他协议)。
type faultDB struct {
	inner        *sqlite.DB
	failOnMutate int // 1-based; 0 = never
	mutates      int
	failWith     error
}

func (f *faultDB) Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error {
	f.mutates++
	if f.failOnMutate == f.mutates {
		return fmt.Errorf("%w", f.failWith)
	}
	return f.inner.Mutate(ctx, fn)
}

func (f *faultDB) Read(ctx context.Context, fn func(q sqlite.Querier) error) error {
	return f.inner.Read(ctx, fn)
}

// 重复挂接同一协议:确定性冲突 typed ALREADY_EXISTS(UNIQUE 兜底),
// 兄弟 binding 不受影响,失败腿不留行。
func TestBindingDuplicateProtocolRejected(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	f := mustSeedFolder(t, db)

	first, _, err := CreateBinding(ctx, db, f.UID, BindingSpec{Protocol: "smb", ShareName: "media", AccessSemantics: SemanticsNative})
	if err != nil {
		t.Fatalf("first binding: %v", err)
	}
	second, warnings, err := CreateBinding(ctx, db, f.UID, BindingSpec{Protocol: "NFS", ShareName: "media-nfs", AccessSemantics: SemanticsPOSIXPortable})
	if err != nil {
		t.Fatalf("nfs binding: %v", err)
	}
	if len(warnings) != 1 {
		t.Fatalf("expected the SMB/NFS clash, got %+v", warnings)
	}
	// 再来一条 SMB:协议 token 大小写归一后撞 UNIQUE。
	if _, _, err := CreateBinding(ctx, db, f.UID, BindingSpec{Protocol: "Smb", ShareName: "media2", AccessSemantics: SemanticsNative}); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate protocol: err = %v, want ALREADY_EXISTS", err)
	}
	// 失败腿不留行;兄弟原样。
	list, _ := ListBindings(ctx, db, f.UID)
	if len(list) != 2 {
		t.Fatalf("duplicate leg left rows: %+v", list)
	}
	if list[0].UID != first.UID || list[1].UID != second.UID {
		t.Fatalf("siblings disturbed: %+v", list)
	}
}

// 词汇与配置准入(typed SCHEMA_INVALID,不留行)。
func TestBindingValidationRejections(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	f := mustSeedFolder(t, db)

	cases := map[string]BindingSpec{
		"missing protocol":     {ShareName: "s", AccessSemantics: SemanticsNative},
		"missing share name":   {Protocol: "SMB", AccessSemantics: SemanticsNative},
		"unknown semantics":    {Protocol: "SMB", ShareName: "s", AccessSemantics: "NT_ACL"},
		"config not json":      {Protocol: "SMB", ShareName: "s", AccessSemantics: SemanticsNative, ConfigJSON: "yes"},
		"config array":         {Protocol: "SMB", ShareName: "s", AccessSemantics: SemanticsNative, ConfigJSON: "[1,2]"},
		"config trailing data": {Protocol: "SMB", ShareName: "s", AccessSemantics: SemanticsNative, ConfigJSON: `{"a":1}{"b":2}`},
	}
	for name, spec := range cases {
		if _, _, err := CreateBinding(ctx, db, f.UID, spec); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: err = %v, want SCHEMA_INVALID", name, err)
		}
	}
	list, _ := ListBindings(ctx, db, f.UID)
	if len(list) != 0 {
		t.Fatalf("rejected legs left rows: %+v", list)
	}
}

// 挂接目标:folder 不存在是 NOT_FOUND;对墓碑 folder 挂接是
// DEPENDENCY_BLOCKED(binding 不复活旧身份)。
func TestBindingTargetFolderGates(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	spec := BindingSpec{Protocol: "SMB", ShareName: "s", AccessSemantics: SemanticsNative}
	if _, _, err := CreateBinding(ctx, db, "shf-missing", spec); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing folder: err = %v, want NOT_FOUND", err)
	}
	f := mustSeedFolder(t, db)
	if err := DeleteFolder(ctx, db, f.UID, 1, ""); err != nil {
		t.Fatalf("delete: %v", err)
	}
	if _, _, err := CreateBinding(ctx, db, f.UID, spec); !errs.Is(err, errs.CodeDependencyBlocked) {
		t.Fatalf("binding onto a tombstone: err = %v, want DEPENDENCY_BLOCKED", err)
	}
}

// --- 启停动词(naslo-lzw;§5.2 最低契约「绑定启停」) -----------------------

// 验收:启停是 Enabled/Disabled 事实切换——翻转前进 entity_version 并
// 带读回;同一目标态幂等收敛(零写入、版本不动);stale 提交 typed
// RESOURCE_VERSION_CONFLICT 携带当前版本;缺行 NOT_FOUND。
func TestBindingToggleVerbs(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	f := mustSeedFolder(t, db)
	b, _, err := CreateBinding(ctx, db, f.UID, BindingSpec{
		Protocol: "smb", ShareName: "Media", AccessSemantics: SemanticsNative,
	})
	if err != nil {
		t.Fatalf("create binding: %v", err)
	}

	// 停用:事实翻转,读回行携带新事实与前进的版本(写后必观察)。
	disabled, err := DisableBinding(ctx, db, b.UID, b.EntityVersion)
	if err != nil {
		t.Fatalf("disable: %v", err)
	}
	if disabled.Status != BindingDisabled || disabled.EntityVersion != b.EntityVersion+1 {
		t.Fatalf("disabled = %+v, want Disabled at version %d", disabled, b.EntityVersion+1)
	}
	// 库内事实读回核对(不信任回执单独作证)。
	if row, err := GetBinding(ctx, db, b.UID); err != nil || row.Status != BindingDisabled {
		t.Fatalf("stored row after disable = %+v (%v), want Disabled", row, err)
	}

	// 幂等:同目标态重复提交收敛,版本不再前进。
	again, err := DisableBinding(ctx, db, b.UID, disabled.EntityVersion)
	if err != nil {
		t.Fatalf("idempotent disable: %v", err)
	}
	if again.Status != BindingDisabled || again.EntityVersion != disabled.EntityVersion {
		t.Fatalf("idempotent disable = %+v, want zero-write convergence at version %d", again, disabled.EntityVersion)
	}

	// stale 提交:typed RESOURCE_VERSION_CONFLICT 携带当前版本。(同目标
	// 态的 stale 提交走幂等收敛臂——事实已成立,不是竞态;跨态的 stale
	// 提交才进 CAS 拒绝。)
	stale, err := EnableBinding(ctx, db, b.UID, b.EntityVersion)
	if !errs.Is(err, errs.CodeVersionConflict) {
		t.Fatalf("stale disable err = %v, want RESOURCE_VERSION_CONFLICT", err)
	}
	if stale != (Binding{}) {
		t.Fatalf("stale submission must return a zero binding, got %+v", stale)
	}
	if !strings.Contains(err.Error(), "current "+fmt.Sprint(disabled.EntityVersion)) {
		t.Fatalf("conflict must carry the current version: %v", err)
	}

	// 重新启用:回到 Enabled,版本再前进一格。
	enabled, err := EnableBinding(ctx, db, b.UID, disabled.EntityVersion)
	if err != nil {
		t.Fatalf("enable: %v", err)
	}
	if enabled.Status != BindingEnabled || enabled.EntityVersion != disabled.EntityVersion+1 {
		t.Fatalf("enabled = %+v, want Enabled at version %d", enabled, disabled.EntityVersion+1)
	}
	// 幂等启用同样零写入。
	if again, err := EnableBinding(ctx, db, b.UID, enabled.EntityVersion); err != nil ||
		again.EntityVersion != enabled.EntityVersion {
		t.Fatalf("idempotent enable = %+v (%v), want convergence", again, err)
	}

	// 缺行:typed NOT_FOUND(0 行不是成功)。
	if _, err := EnableBinding(ctx, db, "shb-missing", 1); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("missing binding err = %v, want NOT_FOUND", err)
	}
}

// 验收:启停不改变 binding 的其余事实(公开名/语义/配置/授权行照旧),
// 版本 CAS 只由启停动词自身前进——相邻写(update)不被启停吞掉。
func TestBindingTogglePreservesFacts(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	f := mustSeedFolder(t, db)
	b, _, err := CreateBinding(ctx, db, f.UID, BindingSpec{
		Protocol: "smb", ShareName: "Media", AccessSemantics: SemanticsPOSIXPortable,
		ConfigJSON: `{"browseable": true}`,
	})
	if err != nil {
		t.Fatalf("create binding: %v", err)
	}
	disabled, err := DisableBinding(ctx, db, b.UID, b.EntityVersion)
	if err != nil {
		t.Fatalf("disable: %v", err)
	}
	if disabled.ShareName != b.ShareName || disabled.AccessSemantics != b.AccessSemantics ||
		disabled.ConfigJSON != b.ConfigJSON || disabled.FolderUID != b.FolderUID {
		t.Fatalf("toggle must preserve every other fact: %+v vs %+v", disabled, b)
	}
	if disabled.UpdatedAt.Before(b.UpdatedAt) {
		t.Fatalf("updated_at must move forward: %v < %v", disabled.UpdatedAt, b.UpdatedAt)
	}
}
