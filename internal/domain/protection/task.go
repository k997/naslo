package protection

// task.go — Backup Task 模型与持久化(naslo-lrj.2,architecture.md
// §8.1:"Backup Task 直接保存 Source、Target、Schedule、Retention。
// Target 可为本地、远程文件仓库或对象存储")。
//
// 落库形状(v015 backup_tasks):一行一个任务,日程与保留各存一列
// 能解释的 JSON 词汇(ParseSchedule/ParseRetention 是唯一解释点)。
// Target 只存仓库位置(本地绝对路径、sftp: 或 s3: URI 形状),永不存
// 凭据——凭据属密封凭据域,引擎会话由装配层打开(端口契约)。任务删除
// 不在本票面:删除资源 ≠ 删除数据,任务与恢复点账本的关系交产品层
// 后续裁决。
//
// last_scheduled_slot 是调度窗口的消费事实:单调 CAS
// (last < slot 才写)落库,消费后重启不回放(§11 不回放无限积压)。

import (
	"context"
	"database/sql"
	"errors"
	"strconv"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/sqlite"
	"naslo/internal/sqlite/opdb"
)

// BackupTask is one backup_tasks row: the product-level backup definition.
type BackupTask struct {
	UID               string
	Name              string
	Source            string // absolute source path, or an official app source word "app:<kind>:<appUid>" (naslo-bshq; shape-validated)
	Target            string // repository location: absolute local path, sftp: or s3: URI (shape only; never credentials)
	Schedule          Schedule
	Retention         Retention
	ScheduleJSON      string // stored vocabulary document (ParseSchedule's input shape)
	RetentionJSON     string
	Enabled           bool
	LastScheduledSlot string // consumed window; '' = never (monotone CAS)
	Revision          int64
	CreatedAt         string
	UpdatedAt         string
}

// TaskSpec is the admission input of CreateTask. ScheduleJSON and
// RetentionJSON are the raw vocabulary documents (parsed and re-pinned on
// admission — a stored word the scheduler cannot explain never lands).
type TaskSpec struct {
	Name          string
	Source        string
	Target        string
	ScheduleJSON  []byte
	RetentionJSON []byte
}

const (
	maxTaskName   = 256
	maxPathBudget = 4096
)

// CreateTask admits one Backup Task: validation is the 受理 gate (typed
// refusals before any write), the row lands in one single-writer
// transaction and is read back (写后必观察) inside the same transaction.
func CreateTask(ctx context.Context, db *sqlite.DB, spec TaskSpec) (BackupTask, error) {
	name := strings.TrimSpace(spec.Name)
	if name == "" || len(name) > maxTaskName {
		return BackupTask{}, errs.E(errs.CodeSchemaInvalid,
			"backup task requires a name of 1–256 bytes", "name", name)
	}
	if err := validateSource(spec.Source); err != nil {
		return BackupTask{}, err
	}
	if err := validateTarget(spec.Target); err != nil {
		return BackupTask{}, err
	}
	schedule, err := ParseSchedule(spec.ScheduleJSON)
	if err != nil {
		return BackupTask{}, err
	}
	retention, err := ParseRetention(spec.RetentionJSON)
	if err != nil {
		return BackupTask{}, err
	}

	uid := NewTaskUID()
	now := jsonx.FormatTime(time.Now())
	enabled := 1
	out := BackupTask{
		UID:           uid,
		Name:          name,
		Source:        spec.Source,
		Target:        spec.Target,
		Schedule:      schedule,
		Retention:     retention,
		ScheduleJSON:  string(spec.ScheduleJSON),
		RetentionJSON: string(spec.RetentionJSON),
		Enabled:       true,
		Revision:      1,
		CreatedAt:     now,
		UpdatedAt:     now,
	}
	err = db.Mutate(ctx, func(tx *sql.Tx) error {
		expected := out
		n, err := opdb.New(tx).InsertProtectionTask(ctx, opdb.InsertProtectionTaskParams{
			Uid: out.UID, Name: out.Name, Source: out.Source, Target: out.Target,
			ScheduleJson: out.ScheduleJSON, RetentionJson: out.RetentionJSON,
			Enabled: int64(enabled), CreatedAt: out.CreatedAt, UpdatedAt: out.UpdatedAt,
		})
		if err != nil {
			return err
		}
		if n != 1 {
			return errs.E(errs.CodeInternal, "protection: task insert affected rows != 1")
		}
		// 写后必观察: read the persisted row back inside the same
		// transaction; the constructed struct is never trusted over it.
		stored, err := opdb.New(tx).GetProtectionTask(ctx, uid)
		if err != nil {
			return err
		}
		out, err = protectionTaskFromValues(stored.Uid, stored.Name, stored.Source,
			stored.Target, stored.ScheduleJson, stored.RetentionJson, stored.Enabled,
			stored.LastScheduledSlot, stored.Revision, stored.CreatedAt, stored.UpdatedAt)
		if err != nil {
			return err
		}
		if out.UID != expected.UID || out.Name != expected.Name || out.Source != expected.Source ||
			out.Target != expected.Target || out.ScheduleJSON != expected.ScheduleJSON ||
			out.RetentionJSON != expected.RetentionJSON || out.Enabled != expected.Enabled ||
			out.LastScheduledSlot != expected.LastScheduledSlot || out.Revision != expected.Revision ||
			out.CreatedAt != expected.CreatedAt || out.UpdatedAt != expected.UpdatedAt {
			return errs.E(errs.CodeInternal,
				"protection: task insert read-back disagrees with accepted values; refusing", "uid", uid)
		}
		return nil
	})
	if err != nil {
		return BackupTask{}, err
	}
	return out, nil
}

// GetTask loads one task by uid; an unknown uid is a typed NOT_FOUND.
func GetTask(ctx context.Context, db *sqlite.DB, uid string) (BackupTask, error) {
	var out BackupTask
	err := db.Read(ctx, func(q sqlite.Querier) error {
		row, err := opdb.New(sqlite.ReadOnly{Querier: q}).GetProtectionTask(ctx, uid)
		if err != nil {
			return err
		}
		out, err = protectionTaskFromValues(row.Uid, row.Name, row.Source, row.Target,
			row.ScheduleJson, row.RetentionJson, row.Enabled, row.LastScheduledSlot,
			row.Revision, row.CreatedAt, row.UpdatedAt)
		return err
	})
	if errors.Is(err, sql.ErrNoRows) {
		return BackupTask{}, errs.E(errs.CodeNotFound, "backup task not found", "uid", uid)
	}
	if err != nil {
		return BackupTask{}, err
	}
	return out, nil
}

// ListTasks returns every task (enabled and disabled), oldest first.
func ListTasks(ctx context.Context, db *sqlite.DB) ([]BackupTask, error) {
	var out []BackupTask
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListProtectionTasks(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			t, err := protectionTaskFromValues(row.Uid, row.Name, row.Source, row.Target,
				row.ScheduleJson, row.RetentionJson, row.Enabled, row.LastScheduledSlot,
				row.Revision, row.CreatedAt, row.UpdatedAt)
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

// EnabledTasks returns the scheduler's working set (enabled = 1).
func EnabledTasks(ctx context.Context, db *sqlite.DB) ([]BackupTask, error) {
	var out []BackupTask
	err := db.Read(ctx, func(q sqlite.Querier) error {
		rows, err := opdb.New(sqlite.ReadOnly{Querier: q}).ListEnabledProtectionTasks(ctx)
		if err != nil {
			return err
		}
		for _, row := range rows {
			t, err := protectionTaskFromValues(row.Uid, row.Name, row.Source, row.Target,
				row.ScheduleJson, row.RetentionJson, row.Enabled, row.LastScheduledSlot,
				row.Revision, row.CreatedAt, row.UpdatedAt)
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

// consumeSlot records the schedule-window consumption fact: monotone CAS,
// last < slot only. The boolean reports whether THIS call consumed the
// window; false = already consumed or stale (a replay or a lost admission
// race — both correct outcomes, never an error, never silently folded:
// the caller logs the fact).
func consumeSlot(ctx context.Context, db *sqlite.DB, uid, slot string) (bool, error) {
	consumed := false
	err := db.Mutate(ctx, func(tx *sql.Tx) error {
		updatedAt := jsonx.FormatTime(time.Now())
		n, err := opdb.New(tx).ConsumeProtectionTaskSlotCAS(ctx, opdb.ConsumeProtectionTaskSlotCASParams{
			Slot: slot, UpdatedAt: updatedAt, Uid: uid,
		})
		if err != nil {
			return err
		}
		// RowsAffected 两段式: the driver-level read must surface, and 0
		// rows is a REAL outcome here (窗口已被消费) — reported, not folded
		// into success silently.
		if n > 1 {
			return errs.E(errs.CodeInternal,
				"protection: task slot CAS affected more than one row", "uid", uid, "rows", strconv.FormatInt(n, 10))
		}
		consumed = n == 1
		if consumed {
			stored, err := opdb.New(tx).GetProtectionTask(ctx, uid)
			if err != nil {
				return err
			}
			if stored.LastScheduledSlot != slot || stored.UpdatedAt != updatedAt {
				return errs.E(errs.CodeInternal,
					"protection: task slot read-back disagrees with consumed write; refusing",
					"uid", uid, "slot", slot, "stored", stored.LastScheduledSlot, "updatedAt", stored.UpdatedAt)
			}
		}
		return nil
	})
	if err != nil {
		return false, err
	}
	return consumed, nil
}

func protectionTaskFromValues(uid, name, source, target, scheduleJSON, retentionJSON string,
	enabled int64, lastScheduledSlot string, revision int64, createdAt, updatedAt string) (BackupTask, error) {
	t := BackupTask{
		UID: uid, Name: name, Source: source, Target: target,
		Enabled: enabled == 1, ScheduleJSON: scheduleJSON, RetentionJSON: retentionJSON,
		LastScheduledSlot: lastScheduledSlot, Revision: revision,
		CreatedAt: createdAt, UpdatedAt: updatedAt,
	}
	s, err := ParseSchedule([]byte(scheduleJSON))
	if err != nil {
		return BackupTask{}, errs.E(errs.CodeInternal,
			"stored backup schedule is outside the vocabulary", "uid", t.UID, "cause", err.Error())
	}
	t.Schedule = s
	r, err := ParseRetention([]byte(retentionJSON))
	if err != nil {
		return BackupTask{}, errs.E(errs.CodeInternal,
			"stored backup retention is outside the vocabulary", "uid", t.UID, "cause", err.Error())
	}
	t.Retention = r
	if !slotIsWellFormed(t.LastScheduledSlot) {
		return BackupTask{}, errs.E(errs.CodeInternal,
			"stored last_scheduled_slot is malformed", "uid", t.UID, "slot", t.LastScheduledSlot)
	}
	return t, nil
}

// validateSource pins the source shape: an absolute path OR an official
// app source word (naslo-bshq,app:<kind>:<uid>) within the byte budget,
// never flag-shaped, never NUL-bearing. The path grammar is the one the
// engine's argv whitelist enforces at spawn; the app word grammar is
// pinned in appsource.go — the word itself never reaches the engine (the
// run resolves the app's raw-data capture root through the AppSource
// port). Both shapes are refused here one gate earlier, at 受理.
func validateSource(source string) error {
	switch {
	case source == "":
		return errs.E(errs.CodeSchemaInvalid, "backup task requires a source path or an app source word")
	case strings.HasPrefix(source, appSourcePrefix):
		// 应用源词:官方应用备份任务(编排语义 appsource.go)。词法门
		// 在受理;应用在册性/端口在场的深门在运行(handleRun 的 typed
		// 拒绝词)——任务删除资源不删数据,卸载的应用只让运行诚实失败。
		return validateAppSourceWord(source)
	case !strings.HasPrefix(source, "/"):
		return errs.E(errs.CodeSchemaInvalid, "backup source must be an absolute path or an app source word (app:<kind>:<appUid>)", "source", source)
	case strings.HasPrefix(source, "-"):
		return errs.E(errs.CodeSchemaInvalid, "backup source must not start with '-' (flag-shaped)", "source", source)
	case strings.ContainsRune(source, 0):
		return errs.E(errs.CodeSchemaInvalid, "backup source must not contain NUL")
	case len(source) > maxPathBudget:
		return errs.E(errs.CodeSchemaInvalid, "backup source exceeds the 4096-byte path budget")
	}
	return nil
}

// validateTarget pins the target shape: the repository location only —
// an absolute local path, an sftp: URI, or an s3: URI (the Provider's
// session grammar; naslo-dpt.5 对象存储目标). Credentials never cross
// this field (密封凭据属身份域) — a credential-bearing s3 form (userinfo
// "@") is outside the vocabulary, refused here one gate earlier than the
// engine's argv whitelist.
func validateTarget(target string) error {
	switch {
	case target == "":
		return errs.E(errs.CodeSchemaInvalid, "backup task requires a target repository location")
	case strings.HasPrefix(target, "-"):
		return errs.E(errs.CodeSchemaInvalid, "backup target must not start with '-' (flag-shaped)", "target", target)
	case strings.ContainsRune(target, 0):
		return errs.E(errs.CodeSchemaInvalid, "backup target must not contain NUL")
	case len(target) > maxPathBudget:
		return errs.E(errs.CodeSchemaInvalid, "backup target exceeds the 4096-byte budget")
	case strings.HasPrefix(target, "s3:"):
		// The stored shape is the engine's canonical location word only:
		// non-empty body, no credential face (never "@..."), no query/
		// fragment face. The deep grammar (endpoint/bucket[/prefix]) is
		// the Provider's ParseS3Location enforcement point; the domain
		// pins the credential-free shape it stores.
		switch {
		case target == "s3:":
			return errs.E(errs.CodeSchemaInvalid,
				"backup target s3: location requires its endpoint/bucket body", "target", target)
		case strings.ContainsAny(target, "@?#"):
			return errs.E(errs.CodeSchemaInvalid,
				"backup target is a location word and never carries credentials, query or fragment faces", "target", target)
		}
		return nil
	case !strings.HasPrefix(target, "/") && !strings.HasPrefix(target, "sftp:"):
		return errs.E(errs.CodeSchemaInvalid,
			"backup target must be an absolute local path, an sftp: URI or an s3: URI", "target", target)
	}
	return nil
}
