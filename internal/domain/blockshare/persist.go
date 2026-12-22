package blockshare

// persist.go — Target 记录的持久层与装配装载（naslo-5rqx）。
//
// 为什么需要这一层：targetcli/nvmet 的真实效应经 saveconfig.json 持久
// （helper 侧每腿写后读回），产品记录此前只在进程内 Model 的 map 里
// ——重启后 Model 清空，CreateTarget 撞已存在内核 target、「后端名
// 永不复用」的墓碑承诺失效（票面调查结论）。本层把记录落控制库
// （blockshare_targets，v71），装配时经 LoadModel 重建 Model，并与
// 后端读回对账（reconcile.go）。
//
// 组合形态（未装配，epic naslo-55i 拆票接线）：Model 动词仍是纯进程
// 内聚合（model.go 不变）；服务/装配票在动词成功返回后调 PersistTarget
// 落同一快照——动词回执本身就是读回证实的观察（写后必观察已在动词内
// 完成），持久化是记录腿的落账。一次动词快照 = 一行单写（LUN/ACL 集
// 合走 JSON 列），RowsAffected 两段式只有一个判定面；同名不同 uid 的
// 写入撞 name UNIQUE（墓碑占名），typed ALREADY_EXISTS。
//
// 装载（LoadModel）fail-closed：任何一行解码失败是 typed INTERNAL——
// 带病装配等于把记录当没有继续（fail-open，拒绝），装配面以错误呈现
// 并进入恢复路径，而不是静默丢记录。

import (
	"context"
	"database/sql"
	"fmt"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// ControlDB 是块共享域消费的持久面（sharing.ControlDB 同款消费者侧小
// 接口；naslo/internal/sqlite.DB 满足它，装配注入）。
type ControlDB interface {
	Mutate(ctx context.Context, fn func(tx *sql.Tx) error) error
	Read(ctx context.Context, fn func(q sqlite.Querier) error) error
}

// uidLen 是域内记录身份的定长（bs- 前缀 + 22 位 base64，ids.NewUID）。
const uidLen = len(uidPrefix) + 22

// lunRow / aclRow 是 luns_json / acls_json 的行内元素形（canonical JSON
// 数组；DecodeStrict 拒绝未知键，元素列集的变化在这里显式可见）。
type lunRow struct {
	LUN     int    `json:"lun"`
	Backing string `json:"backing"`
}

type aclRow struct {
	Initiator string `json:"initiator"`
}

// PersistTarget 落一个 target 记录快照（创建或更新同形：upsert 单行写，
// 冲突腿只可能撞 name UNIQUE——墓碑占名）。写入前先过 validateRecord
// （调用方手搓的记录不进库）；写入遵守 RowsAffected 两段式：err 先上抛，
// n!=1 是 typed INTERNAL（单行 upsert 不存在「0 行=未命中」的合法分支）。
func PersistTarget(ctx context.Context, db ControlDB, t Target) error {
	if err := validateRecord(t); err != nil {
		return err
	}
	lunsJSON, err := encodeLUNs(t.LUNs)
	if err != nil {
		return err
	}
	aclsJSON, err := encodeACLs(t.ACLs)
	if err != nil {
		return err
	}
	now := jsonx.FormatTime(time.Now())
	return db.Mutate(ctx, func(tx *sql.Tx) error {
		n, err := opdb.New(tx).UpsertBlockshareTarget(ctx, opdb.UpsertBlockshareTargetParams{
			ID: t.UID, Name: t.Name, State: string(t.State),
			LunsJson: string(lunsJSON), AclsJson: string(aclsJSON),
			CreatedAt: now, UpdatedAt: now,
		})
		if err != nil {
			return sqlite.MapUnique(err, fmt.Sprintf(
				"a blockshare record already carries the backend name %s; backend names are never reused", t.Name))
		}
		if n != 1 {
			return errsInternal(fmt.Sprintf("blockshare: persist target %s affected %d rows, want 1", t.UID, n))
		}
		return nil
	})
}

// LoadTargets 读回全部记录（含 destroyed 墓碑），created_at,id 确定性序
// （定宽时间戳字典序即时间序，lessons §4）。行解码失败是 typed INTERNAL
// （库行是本域写入的，解不开即库与代码版本漂移，fail-closed）。
func LoadTargets(ctx context.Context, db ControlDB) ([]Target, error) {
	var out []Target
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListBlockshareTargets(ctx)
		if err != nil {
			return fmt.Errorf("blockshare: list target records: %w", err)
		}
		for _, row := range rows {
			t, err := decodeRecord(row.ID, row.Name, row.State, row.LunsJson, row.AclsJson)
			if err != nil {
				return err
			}
			out = append(out, t)
		}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return out, nil
}

// LoadModel 装配时装载：从控制库读全部记录重建 Model（uid→记录、
// name→uid 含 destroyed 墓碑——「后端名永不复用」跨重启成立就在这里）。
// b/v 与 NewModel 同参（缝照常允许 nil，动词 typed 拒绝）。
func LoadModel(ctx context.Context, db ControlDB, b Backend, v VolumeSource) (*Model, error) {
	records, err := LoadTargets(ctx, db)
	if err != nil {
		return nil, err
	}
	m := NewModel(b, v)
	for _, t := range records {
		rec := t.clone()
		if _, dup := m.targets[rec.UID]; dup {
			return nil, errsInternal(fmt.Sprintf(
				"blockshare: control db carries duplicate target uid %s", rec.UID))
		}
		if _, dup := m.names[rec.Name]; dup {
			return nil, errsInternal(fmt.Sprintf(
				"blockshare: control db carries duplicate backend name %s", rec.Name))
		}
		m.targets[rec.UID] = &rec
		m.names[rec.Name] = rec.UID
	}
	return m, nil
}

// validateRecord 钉记录全形（PersistTarget 的写入前置，也是装载解码的
// 复核核心）：uid 定长词形、名字词形且协议词从名字派生（防手搓记录带
// 可漂移协议字段）、状态词表、LUN/ACL 集合不变量（升序唯一、引用词形、
// initiator 词随协议族）、destroyed 终态集合为空（撤销全链只在集合清空
// 后落终态）。违反是 typed SCHEMA_INVALID（调用方错误，不是库错误）。
func validateRecord(t Target) error {
	if len(t.UID) != uidLen || !strings.HasPrefix(t.UID, uidPrefix) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("target uid %q is outside the word form (%s + 22 chars)", t.UID, uidPrefix),
			"uid", t.UID)
	}
	proto, err := ValidateTargetName(t.Name)
	if err != nil {
		return err
	}
	if t.Protocol != proto {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("target %s carries protocol %q; the protocol word derives from the name and cannot drift", t.Name, t.Protocol),
			"uid", t.UID, "name", t.Name, "protocol", string(t.Protocol))
	}
	switch t.State {
	case StateCreated, StateMapped, StatePublished, StateDestroyed:
	default:
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("target %s carries state %q outside the state machine vocabulary", t.Name, t.State),
			"uid", t.UID, "name", t.Name, "state", string(t.State))
	}
	prevLUN := -1
	for _, e := range t.LUNs {
		if e.LUN < 0 {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("target %s maps negative lun %d", t.Name, e.LUN),
				"uid", t.UID, "name", t.Name, "lun", fmt.Sprint(e.LUN))
		}
		if int(e.LUN) <= prevLUN {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("target %s lun ids must be strictly ascending (lun %d after %d)", t.Name, e.LUN, prevLUN),
				"uid", t.UID, "name", t.Name, "lun", fmt.Sprint(e.LUN))
		}
		if !e.Backing.Valid() {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("target %s lun %d carries volume reference %q outside the reference word form", t.Name, e.LUN, e.Backing),
				"uid", t.UID, "name", t.Name, "lun", fmt.Sprint(e.LUN), "ref", string(e.Backing))
		}
		prevLUN = int(e.LUN)
	}
	for i, a := range t.ACLs {
		if err := ValidateInitiator(a.Initiator, proto); err != nil {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("target %s carries initiator %q outside the protocol family word form", t.Name, a.Initiator),
				"uid", t.UID, "name", t.Name, "initiator", a.Initiator)
		}
		if i > 0 && t.ACLs[i-1].Initiator >= a.Initiator {
			return errs.E(errs.CodeSchemaInvalid,
				fmt.Sprintf("target %s initiator names must be strictly ascending lexicographically (%q after %q)", t.Name, a.Initiator, t.ACLs[i-1].Initiator),
				"uid", t.UID, "name", t.Name, "initiator", a.Initiator)
		}
	}
	if t.State == StateDestroyed && (len(t.LUNs) > 0 || len(t.ACLs) > 0) {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("target %s is destroyed but still carries %d lun mappings and %d acls; the terminal state is written only after the reverse chain emptied both sets", t.Name, len(t.LUNs), len(t.ACLs)),
			"uid", t.UID, "name", t.Name, "state", string(t.State))
	}
	return nil
}

// decodeRecord 把一行库词解回 Target。协议词从名字重新派生（库不存
// 协议列，names.go 裁决）；任何一腿失败是 typed INTERNAL（库行不是
// 调用方输入，解不开即库与代码漂移）。
func decodeRecord(id, name, state, lunsJSON, aclsJSON string) (Target, error) {
	proto, err := ValidateTargetName(name)
	if err != nil {
		return Target{}, errsInternal(fmt.Sprintf(
			"blockshare: target row %s carries backend name %q outside the product word form", id, name))
	}
	t := Target{UID: id, Name: name, Protocol: proto, State: TargetState(state)}

	var luns []lunRow
	if err := jsonx.DecodeStrict([]byte(lunsJSON), &luns); err != nil {
		return Target{}, errsInternal(fmt.Sprintf(
			"blockshare: target row %s has a corrupt luns set: %v", id, err))
	}
	for _, e := range luns {
		t.LUNs = append(t.LUNs, LUNMap{LUN: LUNID(e.LUN), Backing: VolumeRef(e.Backing)})
	}

	var acls []aclRow
	if err := jsonx.DecodeStrict([]byte(aclsJSON), &acls); err != nil {
		return Target{}, errsInternal(fmt.Sprintf(
			"blockshare: target row %s has a corrupt acls set: %v", id, err))
	}
	for _, a := range acls {
		t.ACLs = append(t.ACLs, ACL{Initiator: a.Initiator})
	}

	// 库词复核走与写入同一套不变量；此处失败是 INTERNAL（行是本域写入的）。
	if err := validateRecord(t); err != nil {
		return Target{}, errsInternal(fmt.Sprintf(
			"blockshare: target row %s violates the record invariants: %v", id, err))
	}
	return t, nil
}

// encodeLUNs / encodeACLs 把集合渲染成 canonical JSON 数组（空集是 []，
// 不是 null——DB CHECK 钉 json_type='array'，空集的 [] 是其成员）。
func encodeLUNs(luns []LUNMap) ([]byte, error) {
	if len(luns) == 0 {
		return []byte("[]"), nil
	}
	rows := make([]lunRow, len(luns))
	for i, e := range luns {
		rows[i] = lunRow{LUN: int(e.LUN), Backing: string(e.Backing)}
	}
	b, err := jsonx.CanonicalJSON(rows)
	if err != nil {
		return nil, errsInternal(fmt.Sprintf("blockshare: encode lun set: %v", err))
	}
	return b, nil
}

func encodeACLs(acls []ACL) ([]byte, error) {
	if len(acls) == 0 {
		return []byte("[]"), nil
	}
	rows := make([]aclRow, len(acls))
	for i, a := range acls {
		rows[i] = aclRow{Initiator: a.Initiator}
	}
	b, err := jsonx.CanonicalJSON(rows)
	if err != nil {
		return nil, errsInternal(fmt.Sprintf("blockshare: encode acl set: %v", err))
	}
	return b, nil
}

// errsInternal builds a typed INTERNAL error for package invariants (a bug
// or an unusable store, never a caller mistake).
func errsInternal(msg string) error {
	return errs.E(errs.CodeInternal, msg)
}
