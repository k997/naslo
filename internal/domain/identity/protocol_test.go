package identity

// protocol.go 的验收测试(naslo-8pdi):
//   - CreateProtocolAccount:LOCAL/PROTOCOL/ACTIVE 登记,pro- 前缀 UID,
//     (source,name) 唯一键下同源同名 typed ALREADY_EXISTS;
//   - RecordProtocolCredential:供给事实记账(upsert 覆盖、updated_at
//     前进),类型/词汇门 typed 拒;
//   - ListProtocolAccounts:按协议过滤、确定性序、state 原样携带;
//   - DeletePrincipal:协议凭据供给行是主体自身属性,随主体销毁
//     (CountPrincipalOwnedRows 不变量含新表)。

import (
	"context"
	"testing"
	"time"

	"naslo/internal/errs"
)

// TestCreateProtocolAccount pins the registration shape of the protocol
// account type.
func TestCreateProtocolAccount(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	p, err := CreateProtocolAccount(ctx, db, "  immich-smb  ")
	if err != nil {
		t.Fatalf("create protocol account: %v", err)
	}
	if p.Source != SourceLocal || p.Type != TypeProtocol || p.State != StateActive || p.Name != "immich-smb" {
		t.Fatalf("protocol account shape: %+v", p)
	}
	if got := p.UID[:4]; got != "pro-" {
		t.Fatalf("protocol account uid prefix = %q, want pro-", got)
	}
	stored, err := GetPrincipal(ctx, db, p.UID)
	if err != nil {
		t.Fatalf("get protocol account: %v", err)
	}
	if stored.Type != TypeProtocol || stored.Name != "immich-smb" {
		t.Fatalf("stored protocol account: %+v", stored)
	}
	// (source,name) 唯一键:同源同名是 ALREADY_EXISTS——协议账号与既有
	// 用户名不合并也不共存于同一来源。
	if _, err := CreateProtocolAccount(ctx, db, "immich-smb"); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate protocol account: err = %v, want typed ALREADY_EXISTS", err)
	}
	// 名字规范化:空白名仍是空名,拒绝。
	if _, err := CreateProtocolAccount(ctx, db, "   "); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("blank protocol account name: err = %v, want typed SCHEMA_INVALID", err)
	}
}

func TestCreateProtocolAccountWithUnixBindingIsAtomicAndBindingSurvivesDelete(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	account, err := CreateProtocolAccountWithUnixBinding(ctx, db, "movie-index", 24001, 24002)
	if err != nil {
		t.Fatalf("create bound protocol account: %v", err)
	}
	if _, err := CreateProtocolAccountWithUnixBinding(ctx, db, "conflicting-index", 24001, 24003); !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("duplicate host UID binding error = %v, want ALREADY_EXISTS", err)
	}
	rows, err := ListIdentityAccounts(ctx, db)
	if err != nil {
		t.Fatal(err)
	}
	if len(rows) != 1 || rows[0].UID != account.UID {
		t.Fatalf("failed binding insert left a partial principal: %+v", rows)
	}
	if err := SetPrincipalState(ctx, db, account.UID, StateDisabled); err != nil {
		t.Fatal(err)
	}
	if _, err := DeleteProtocolAccount(ctx, db, account.UID, UserDeleteResolution{}); err != nil {
		t.Fatalf("delete protocol principal: %v", err)
	}
	binding, err := GetProtocolUnixBinding(ctx, db, account.UID)
	if err != nil {
		t.Fatalf("read retained Unix identity tombstone: %v", err)
	}
	if binding.UnixName != "movie-index" || binding.UnixUID != 24001 || binding.UnixGID != 24002 {
		t.Fatalf("retired Unix binding = %+v", binding)
	}
}

// TestRecordProtocolCredential pins the supply-fact recording: type gate,
// recordable vocabulary gate, upsert overwrite, and readback.
func TestRecordProtocolCredential(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	p, err := CreateProtocolAccount(ctx, db, "immich-smb")
	if err != nil {
		t.Fatalf("create protocol account: %v", err)
	}
	if err := RecordProtocolCredential(ctx, db, p.UID, ProtocolSMB); err != nil {
		t.Fatalf("record protocol credential: %v", err)
	}
	// 重复记账是覆盖(每 (主体,协议) 至多一行)。
	time.Sleep(time.Millisecond)
	if err := RecordProtocolCredential(ctx, db, p.UID, ProtocolSMB); err != nil {
		t.Fatalf("re-record protocol credential: %v", err)
	}
	accounts, err := ListProtocolAccounts(ctx, db, ProtocolSMB)
	if err != nil {
		t.Fatalf("list protocol accounts: %v", err)
	}
	if len(accounts) != 1 || accounts[0].UID != p.UID {
		t.Fatalf("protocol accounts after double record: %+v, want exactly %s", accounts, p.UID)
	}
	// 词形门:记录面开放 SMB 与 SFTP(v051+v082 CHECK 同源),词表外词形
	// 仍拒——WEBDAV 是尚未接线的预留词形(naslo-bv87),记录面不开。
	if err := RecordProtocolCredential(ctx, db, p.UID, ProtocolWebDAV); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("record WEBDAV protocol credential: err = %v, want typed SCHEMA_INVALID", err)
	}
	// 类别门:协议凭据不挂 USER。
	u, err := CreateUser(ctx, db, UserCreateSpec{Name: "alice"})
	if err != nil {
		t.Fatalf("create user: %v", err)
	}
	if err := RecordProtocolCredential(ctx, db, u.UID, ProtocolSMB); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("record protocol credential on user: err = %v, want typed SCHEMA_INVALID", err)
	}
	// 不存在的主体:NOT_FOUND 透传。
	if err := RecordProtocolCredential(ctx, db, "pro-missing00000000", ProtocolSMB); !errs.Is(err, errs.CodeNotFound) {
		t.Fatalf("record on missing principal: err = %v, want typed NOT_FOUND", err)
	}
}

// TestRecordSFTPProtocolCredential(naslo-rfi4y):v082 扩 CHECK 后 SFTP
// 词形与 SMB 同一记账动词——记录、发射读按协议过滤、撤回,三段全链。
func TestRecordSFTPProtocolCredential(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	p, err := CreateProtocolAccount(ctx, db, "sftp-bot")
	if err != nil {
		t.Fatalf("create protocol account: %v", err)
	}
	if err := RecordProtocolCredential(ctx, db, p.UID, ProtocolSFTP); err != nil {
		t.Fatalf("record SFTP protocol credential: %v", err)
	}
	// 发射门按协议过滤:SFTP 行只进 SFTP 的读,SMB 读如实空集。
	sftpAccounts, err := ListProtocolAccounts(ctx, db, ProtocolSFTP)
	if err != nil {
		t.Fatalf("list sftp protocol accounts: %v", err)
	}
	if len(sftpAccounts) != 1 || sftpAccounts[0].UID != p.UID {
		t.Fatalf("sftp protocol accounts = %+v, want exactly %s", sftpAccounts, p.UID)
	}
	smbAccounts, err := ListProtocolAccounts(ctx, db, ProtocolSMB)
	if err != nil {
		t.Fatalf("list smb protocol accounts: %v", err)
	}
	if len(smbAccounts) != 0 {
		t.Fatalf("smb protocol accounts = %+v, want empty (no SMB supply was recorded)", smbAccounts)
	}
	// 撤回:同词形进同词形出,撤回后读如实空集。
	if err := WithdrawProtocolCredential(ctx, db, p.UID, ProtocolSFTP); err != nil {
		t.Fatalf("withdraw SFTP protocol credential: %v", err)
	}
	empty, err := ListProtocolAccounts(ctx, db, ProtocolSFTP)
	if err != nil {
		t.Fatalf("list sftp protocol accounts after withdrawal: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("sftp protocol accounts after withdrawal = %+v, want empty", empty)
	}
}

// TestListProtocolAccounts pins the emission-side read: protocol filter,
// deterministic order, states carried (the caller applies the ACTIVE gate),
// and the reserved word's decisive empty set.
func TestListProtocolAccounts(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	a, err := CreateProtocolAccount(ctx, db, "immich")
	if err != nil {
		t.Fatal(err)
	}
	b, err := CreateProtocolAccount(ctx, db, "jellyfin")
	if err != nil {
		t.Fatal(err)
	}
	for _, p := range []string{a.UID, b.UID} {
		if err := RecordProtocolCredential(ctx, db, p, ProtocolSMB); err != nil {
			t.Fatal(err)
		}
	}
	// 无供给的协议主体不在列(供给前提)。
	if _, err := CreateProtocolAccount(ctx, db, "bare"); err != nil {
		t.Fatal(err)
	}
	// DISABLED 主体仍在列(state 原样携带,活性门归调用方)。
	c, err := CreateProtocolAccount(ctx, db, "archived")
	if err != nil {
		t.Fatal(err)
	}
	if err := RecordProtocolCredential(ctx, db, c.UID, ProtocolSMB); err != nil {
		t.Fatal(err)
	}
	if err := SetPrincipalState(ctx, db, c.UID, StateDisabled); err != nil {
		t.Fatal(err)
	}
	accounts, err := ListProtocolAccounts(ctx, db, ProtocolSMB)
	if err != nil {
		t.Fatalf("list protocol accounts: %v", err)
	}
	if len(accounts) != 3 {
		t.Fatalf("protocol accounts = %+v, want 3 (immich, jellyfin, archived)", accounts)
	}
	if accounts[0].Name != "archived" || accounts[1].Name != "immich" || accounts[2].Name != "jellyfin" {
		t.Fatalf("protocol account order = %q,%q,%q, want deterministic (source, name, id)",
			accounts[0].Name, accounts[1].Name, accounts[2].Name)
	}
	if accounts[0].State != StateDisabled {
		t.Fatalf("archived account state = %q, want DISABLED carried verbatim", accounts[0].State)
	}
	// 预留词形(WEBDAV,尚未接线):决定性空集——记录面 CHECK 是唯一写入
	// 口,库里不可能有词形外的行(naslo-rfi4y 起 SFTP 已开放,空集钉在
	// 仍未接线的 WEBDAV 上)。
	empty, err := ListProtocolAccounts(ctx, db, ProtocolWebDAV)
	if err != nil {
		t.Fatalf("list webdav protocol accounts: %v", err)
	}
	if len(empty) != 0 {
		t.Fatalf("webdav protocol accounts = %+v, want the decisive empty set (supply face not open)", empty)
	}
}

// TestDeleteProtocolAccountDestroysSupplyRows:协议凭据供给行是主体自身
// 属性——DeletePrincipal 销毁主体即销毁供给行(CountPrincipalOwnedRows
// 不变量含新表),删除后同名可再登记(UID 从不复用,新行新 UID)。
func TestDeleteProtocolAccountDestroysSupplyRows(t *testing.T) {
	db := mustOpenDB(t)
	ctx := context.Background()
	p, err := CreateProtocolAccount(ctx, db, "immich-smb")
	if err != nil {
		t.Fatal(err)
	}
	if err := RecordProtocolCredential(ctx, db, p.UID, ProtocolSMB); err != nil {
		t.Fatal(err)
	}
	if _, err := DeletePrincipal(ctx, db, p.UID); err != nil {
		t.Fatalf("delete protocol account: %v", err)
	}
	remaining, err := ListProtocolAccounts(ctx, db, ProtocolSMB)
	if err != nil {
		t.Fatal(err)
	}
	if len(remaining) != 0 {
		t.Fatalf("protocol accounts after delete = %+v, want empty (supply rows are the principal's own attributes)", remaining)
	}
	if _, err := CreateProtocolAccount(ctx, db, "immich-smb"); err != nil {
		t.Fatalf("re-register same name after delete: %v", err)
	}
}
