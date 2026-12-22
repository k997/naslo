package storage

// destroy_attempt.go — 空间销毁在途尝试台账的链本体接线(naslo-8dct.13
// S-4;v066 storage_destroy_attempts 的消费面,2026-10-22 裁决按已落地
// 地基的既定设计继续)。
//
// 缺口(确定性复现
// TestDestroyAggregateSecondMemberFailureLeavesDetachedManagedBinding):
// 多成员聚合销毁的链序是「卸载腿(umount+撤条)→ 逐成员擦除 → 写后必
// 观察 → 台账结算」,第二成员效应前拒绝时,第一成员已擦、挂载已退场,
// 而空间与绑定保持 Managed——重试预检按身份决策表 A1(对象在、挂载
// 消失)typed NOT_FOUND 拒绝,普通销毁路径永久不可达,空间卡死在部分
// 销毁态。
//
// 接线形状(裁决四件):
//   - 效应前落行:预检+串行闸+锚复核之后、卸载腿之前——持久授权
//     (anchor)+ 成员身份钉(members_json:major:minor/serial/size)+
//     绑定身份(FsUUID)。任何后续失败/崩溃留下 RUNNING 行。
//   - 逐成员认账:每笔擦除收据核验后即时 CAS 追加 wiped_json
//     (RecordStorageDestroyAttemptWiped,WHERE state='RUNNING');
//   - SettleCAS 与 ReleaseSpace 同事务(WithDestroyAttemptSettlement
//     缝):空间 External、绑定删除、尝试行 SETTLED 三者原子——事务
//     回滚则行保持 RUNNING、空间保持 Managed,两者永不失配;
//   - 重入语义:Destroy 对 RUNNING 行走续作腿(destroy_disk.go
//     resumeDestroy)——按 wiped_json 认账跳过已清成员;未认账成员以
//     新鲜观察裁决(空白 = 崩溃丢进度的权威补认,零效应;仍带绑定签名
//     = 续跑擦除;身份钉失配/携带外来签名/成员缺席 = typed 拒绝)。
//     身份钉不匹配(锚/绑定 FsUUID/成员 serial+size)typed 拒绝,无盲
//     重试。RUNNING 行永远路由续作腿,不发生「新链替换旧行」——进度
//     一旦存在就不被丢弃(预检对部分销毁态按 A1 拒绝,正常链起跑面与
//     RUNNING 行互斥,部分唯一索引是并发护栏不是替换路径)。
//
// 台账行形态的权威注释见 v066 迁移文件;本文件只做域侧投影与读写。

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"naslo/internal/errs"
	"naslo/internal/ids"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// destroyAttemptStateRunning / destroyAttemptStateSettled 是 v066 DDL 的
// 状态闭词表(CHECK 钉死;与迁移注释同源)。
const (
	destroyAttemptStateRunning = "RUNNING"
	destroyAttemptStateSettled = "SETTLED"
)

// destroyAttemptMember 是 members_json 的元素形态:效应前钉下的成员
// 身份(major:minor + serial + sizeBytes)——跨尝试的持久成员身份,续作
// 按它核对「成员还在不在、还是不是那块盘」。字段序即 JSON 序(结构体
// 序固定,编码确定)。
type destroyAttemptMember struct {
	MajorMinor string `json:"majorMinor"`
	Serial     string `json:"serial"`
	SizeBytes  int64  `json:"sizeBytes"`
}

// destroyAttempt 是一条在途尝试行的域投影。
type destroyAttempt struct {
	UID      string
	SpaceUID string
	Anchor   string
	FsUUID   string
	Provider string
	Members  []destroyAttemptMember
	Wiped    []string
}

// openDestroyAttempt 读空间的开放(RUNNING)尝试行。没有开放行 = 正常
// 链(	found=false);行存在但 JSON 不合形 = 台账内部冲突,typed
// INTERNAL(fail closed,不猜进度)。
func openDestroyAttempt(ctx context.Context, db ControlDB, spaceUID string) (destroyAttempt, bool, error) {
	var row opdb.GetOpenStorageDestroyAttemptRow
	err := db.Read(ctx, func(q sqlite.Querier) error {
		var rerr error
		row, rerr = opdb.New(sqlite.ReadOnly{Querier: q}).GetOpenStorageDestroyAttempt(ctx, spaceUID)
		return rerr
	})
	if errors.Is(err, sql.ErrNoRows) {
		return destroyAttempt{}, false, nil
	}
	if err != nil {
		return destroyAttempt{}, false, fmt.Errorf("storage: read open destroy attempt for %s: %w", spaceUID, err)
	}
	attempt, err := parseDestroyAttempt(row.Uid, row.SpaceUid, row.Anchor, row.FsUuid, row.Provider, row.MembersJson, row.WipedJson)
	if err != nil {
		return destroyAttempt{}, false, err
	}
	return attempt, true, nil
}

// parseDestroyAttempt 把行值折成域投影;members_json/wiped_json 不合形
// (非数组/元素字段缺席)是台账损坏,typed INTERNAL。
func parseDestroyAttempt(uid, spaceUID, anchor, fsUUID, provider, membersJSON, wipedJSON string) (destroyAttempt, error) {
	attempt := destroyAttempt{UID: uid, SpaceUID: spaceUID, Anchor: anchor, FsUUID: fsUUID, Provider: provider}
	if err := json.Unmarshal([]byte(membersJSON), &attempt.Members); err != nil || len(attempt.Members) == 0 {
		return destroyAttempt{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("storage: destroy attempt %s carries an unusable member pin set %q", uid, membersJSON),
			"attempt", uid)
	}
	for _, pin := range attempt.Members {
		if pin.MajorMinor == "" {
			return destroyAttempt{}, errs.E(errs.CodeInternal,
				fmt.Sprintf("storage: destroy attempt %s carries a member pin without a major:minor", uid),
				"attempt", uid)
		}
	}
	if err := json.Unmarshal([]byte(wipedJSON), &attempt.Wiped); err != nil {
		return destroyAttempt{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("storage: destroy attempt %s carries an unusable wiped set %q", uid, wipedJSON),
			"attempt", uid)
	}
	return attempt, nil
}

// insertDestroyAttempt 效应前落行(块设备链形态:身份与成员集取自块设备
// 预检产出)。语义与护栏见 insertDestroyAttemptRow。
func insertDestroyAttempt(ctx context.Context, db ControlDB, spaceUID, anchor string, pre DestroyPrecheck) (string, error) {
	return insertDestroyAttemptRow(ctx, db, spaceUID, anchor, pre.Binding.FsUUID, pre.Binding.Provider, pre.Members)
}

// insertDestroyAttemptRow 是效应前落行的共享实现(块设备链与 zfs 链同一
// 形状):持久授权(锚)+ 绑定身份钉(fsUUID;zfs 半边 = 池 GUID 词形,
// 与 j5r3 引用腿闭包的成员签名同一词源)+ 成员身份钉(members_json)。
// RowsAffected 两段式(n==1);开放占用部分唯一索引的违例映射
// CodeAlreadyExists(并发护栏:同空间已有 RUNNING 行——正常分流下不可
// 达,索引仍兜底)。
func insertDestroyAttemptRow(ctx context.Context, db ControlDB, spaceUID, anchor, fsUUID, provider string, members []ObservedDevice) (string, error) {
	pins := make([]destroyAttemptMember, 0, len(members))
	for _, m := range members {
		pins = append(pins, destroyAttemptMember{MajorMinor: m.MajorMinor, Serial: m.Serial, SizeBytes: m.SizeBytes})
	}
	membersJSON, err := json.Marshal(pins)
	if err != nil {
		return "", errs.E(errs.CodeInternal, fmt.Sprintf("storage: encode destroy attempt member pins: %v", err))
	}
	id := ids.NewUID("datt-")
	now := jsonx.FormatTime(time.Now().UTC())
	var n int64
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		var ierr error
		n, ierr = opdb.New(tx).InsertStorageDestroyAttempt(ctx, opdb.InsertStorageDestroyAttemptParams{
			ID: id, SpaceUid: spaceUID, Anchor: anchor, FsUuid: fsUUID,
			Provider: provider, MembersJson: string(membersJSON), WipedJson: "[]",
			State: destroyAttemptStateRunning, CreatedAt: now, UpdatedAt: now,
		})
		return ierr
	})
	if err != nil {
		return "", sqlite.MapUnique(err,
			fmt.Sprintf("space %s already carries an open destroy attempt; resume or settle it first", spaceUID))
	}
	if n != 1 {
		return "", errsInternal(fmt.Sprintf("storage: insert destroy attempt affected %d rows, want 1", n))
	}
	return id, nil
}

// recordDestroyMemberWiped 认账一笔成员进度(CAS:WHERE state='RUNNING')。
// wiped 是追加后的全量集(链内单调追加,内存权威写回)。n==0 = 行已非
// RUNNING(并发结算/行丢失)——typed 冲突上抛,绝不当作已认账。
func recordDestroyMemberWiped(ctx context.Context, db ControlDB, attemptUID string, wiped []string) error {
	wipedJSON, err := json.Marshal(wiped)
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("storage: encode destroy attempt progress: %v", err))
	}
	var n int64
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		var ierr error
		n, ierr = opdb.New(tx).RecordStorageDestroyAttemptWiped(ctx, opdb.RecordStorageDestroyAttemptWipedParams{
			WipedJson: string(wipedJSON), UpdatedAt: jsonx.FormatTime(time.Now().UTC()), ID: attemptUID,
		})
		return ierr
	})
	if err != nil {
		return err
	}
	if n != 1 {
		return errs.E(errs.CodeOperationInProgress,
			fmt.Sprintf("destroy attempt %s is no longer RUNNING; its progress cannot be acknowledged", attemptUID),
			"attempt", attemptUID)
	}
	return nil
}

// settleDestroyAttemptTx 在调用方结算事务内落 SETTLED(ReleaseSpace 经
// WithDestroyAttemptSettlement 缝调用;与空间 External + 绑定删除同事务
// 原子)。n==0 = 行已非 RUNNING 或缺席——typed 冲突,事务回滚(空间
// 保持 Managed,两者永不失配)。
func settleDestroyAttemptTx(ctx context.Context, tx *sql.Tx, attemptUID, updatedAt string) error {
	n, err := opdb.New(tx).SettleStorageDestroyAttemptCAS(ctx, opdb.SettleStorageDestroyAttemptCASParams{
		UpdatedAt: updatedAt, ID: attemptUID,
	})
	if err != nil {
		return fmt.Errorf("storage: settle destroy attempt %s: %w", attemptUID, err)
	}
	if n != 1 {
		return errs.E(errs.CodeOperationInProgress,
			fmt.Sprintf("destroy attempt %s is no longer RUNNING; it cannot settle with this release", attemptUID),
			"attempt", attemptUID)
	}
	return nil
}

// memberPinMatches 核对观察行与成员身份钉:钉的非空字段(serial、
// sizeBytes>0)必须逐字相等——钉空白的字段不参与比对(预检观察未携带
// 的强字段按空钉,与身份决策表「字段缺席不参与比对」同语义)。
func memberPinMatches(pin destroyAttemptMember, row ObservedDevice) bool {
	if pin.Serial != "" && pin.Serial != row.Serial {
		return false
	}
	if pin.SizeBytes > 0 && pin.SizeBytes != row.SizeBytes {
		return false
	}
	return true
}
