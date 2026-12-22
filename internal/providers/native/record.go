package native

// record.go — 受控管理片段：NAS 自有的一份登记记录文件
// <DataDir>/native/<uid>.json（0700 目录 / 0600 文件，nasd 运行 uid 持
// 有）。它是本 Provider 的持久身份锚（§3.2「原生部署的持久实例标识及其
// 控制配置/数据存储的对应关系」——本 Provider 的实例身份就是这个记录
// 存储），与 SMB 的托管 smb.conf 同位：UID 嵌在记录体里，出示证据时从
// 这里读回（identity.go AttestInstance）。
//
// 宿主侧的 unit 文件不由 NAS 持有也不改写（登记已有服务 = 建立关联，
// 不是接管文件，qna 03 B.9）；本记录只声明「NAS 管理这一份关联」。

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"
	"sort"
	"strings"
	"time"

	"naslo/internal/errs"
	"naslo/internal/jsonx"
	"naslo/internal/providers/instance"
)

// recordVersion 是记录体版本：字段集变更必须升版（严格解码拒未知字段，
// 旧版本按原版本重验，不假装新版本能认出旧记录）。
const recordVersion = 1

// recordFileName 是一条记录在受控目录内的文件名（按铸造 UID 键——unit
// 名进文件名要再逃逸一层，不值得；unit 名在记录体里）。
func recordFileName(uid string) string { return uid + ".json" }

// Record 是一份受控管理记录：登记一个宿主原生服务的关联声明。
type Record struct {
	// V 是记录体版本（recordVersion；严格解码钉死）。
	V int `json:"v"`
	// UID 是登记面铸造的实例 ID（进身份指纹的判据；lim.2 先例）。
	UID string `json:"uid"`
	// Unit 是宿主 systemd service unit 名（词形门 = helper 单一定义源）。
	Unit string `json:"unit"`
	// Binary 是登记的二进制路径（可为空：已有服务导入不发明数据）。
	Binary string `json:"binary,omitempty"`
	// CreatedAt 是记录首落盘时刻（jsonx 时间串）。
	CreatedAt string `json:"createdAt"`
}

// validate 冻结记录形状：版本、UID 形状、unit 词形、binary 词形。
func (r Record) validate() error {
	if r.V != recordVersion {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("native service record version %d is not recognized (want %d)", r.V, recordVersion))
	}
	if err := instance.ValidUID(r.UID); err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("native service record: %v", err), "field", "uid")
	}
	// 记录词形 = 三 init 并集（initsys.go ValidateRecordUnitWord）：记录
	// 是身份锚，init 检测漂移不得使记录不可读（否则撤权清理也被堵死）；
	// init 严格词形在各执行门前独立收口。
	if err := ValidateRecordUnitWord(r.Unit); err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("native service record: %v", err), "field", "unit")
	}
	if err := ValidateBinaryPath(r.Binary); err != nil {
		return err
	}
	if _, err := jsonx.ParseTime(r.CreatedAt); err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			"native service record has a corrupt createdAt", "field", "createdAt")
	}
	return nil
}

// SaveRecord 把记录首落盘（受控目录，0600）。发布是原子的（naslo-hn2i；
// writeFileAtomic，smb/nfs 包同款逐字裁剪——跨 Provider 不互 import 是
// 既有裁决）：崩溃窗口不再产出半截 uid.json 毒化整个登记面（ListRecords
// 任一记录解不开即整表拒绝，fail-closed 保持）。temp 名以 .tmp-* 结尾，
// 崩溃残骸不被 ListRecords 当记录（只认 *.json）。
//
// 首写排他语义保持：同名记录已存在是铸造冲突，typed 拒绝，不是 upsert。
// 直写 O_EXCL 换成落盘前的存在性检查——rename 没有 O_EXCL 形，排他由本
// 检查与调用方包级互斥承载（Register 的记录检查段 List→Save 全程持
// registerMu，见 control.go）；SaveRecord 只从该段与钉测调用。
func SaveRecord(recordsDir string, rec Record) error {
	if err := rec.validate(); err != nil {
		return err
	}
	raw, err := jsonx.CanonicalJSON(rec)
	if err != nil {
		return errs.E(errs.CodeInternal, fmt.Sprintf("native service record: encode: %v", err))
	}
	path := filepath.Join(recordsDir, recordFileName(rec.UID))
	if _, err := os.Lstat(path); err == nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("native service: write record %s: record already exists (a fresh mint never overwrites; retire the existing registration first)", path))
	} else if !errors.Is(err, fs.ErrNotExist) {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("native service: write record %s: %v", path, err))
	}
	if err := writeFileAtomic(path, raw); err != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("native service: write record %s: %v", path, err))
	}
	return nil
}

// writeFileAtomic 原子发布一个记录文件（naslo-hn2i；smb/nfs 包同款逐字
// 裁剪，跨 Provider 不互 import）：同目录 temp → 0600 → write → fsync →
// close → rename → fsync(dir)。两个 fsync 缺一不可（前者防撕裂文档，后
// 者防 rename 本身丢）；失败路径清理 temp。被 ListRecords/LoadRecord 读
// 的文件必须这样发布——直写是 open(O_TRUNC)+write 两段 syscall，崩溃窗
// 口留下半截文档。
func writeFileAtomic(path string, data []byte) error {
	dir := filepath.Dir(path)
	tmp, err := os.CreateTemp(dir, "."+filepath.Base(path)+".tmp-")
	if err != nil {
		return err
	}
	tmpName := tmp.Name()
	cleanup := true
	defer func() {
		if cleanup {
			os.Remove(tmpName)
		}
	}()
	if err := tmp.Chmod(0o600); err != nil {
		tmp.Close()
		return err
	}
	if _, err := tmp.Write(data); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Sync(); err != nil {
		tmp.Close()
		return err
	}
	if err := tmp.Close(); err != nil {
		return err
	}
	if err := os.Rename(tmpName, path); err != nil {
		return err
	}
	cleanup = false
	d, err := os.Open(dir)
	if err != nil {
		return err
	}
	defer d.Close()
	return d.Sync()
}

// LoadRecord 读回一份记录（严格解码；缺席 = fs.ErrNotExist 原样上抛，
// 调用方按锚缺席分诊）。损坏记录 fail-closed（typed），绝不把理解不了
// 的字节当缺席。
func LoadRecord(recordsDir, uid string) (Record, error) {
	if err := instance.ValidUID(uid); err != nil {
		return Record{}, err
	}
	raw, err := os.ReadFile(filepath.Join(recordsDir, recordFileName(uid)))
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return Record{}, err
		}
		return Record{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("native service: read record %s: %v", uid, err))
	}
	var rec Record
	if err := jsonx.DecodeStrict(raw, &rec); err != nil {
		return Record{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("native service: record %s does not parse as a managed record: %v", uid, err))
	}
	if err := rec.validate(); err != nil {
		return Record{}, err
	}
	if rec.UID != uid {
		return Record{}, errs.E(errs.CodeInternal,
			fmt.Sprintf("native service: record file for %s carries uid %q; the anchor is inconsistent", uid, rec.UID))
	}
	return rec, nil
}

// DeleteRecord 删除一份记录；缺席是幂等缺席（清理不存在的东西不改变事
// 实）。UID 形状非法 typed 拒绝（不拼路径）。
func DeleteRecord(recordsDir, uid string) error {
	if err := instance.ValidUID(uid); err != nil {
		return err
	}
	if err := os.Remove(filepath.Join(recordsDir, recordFileName(uid))); err != nil && !errors.Is(err, fs.ErrNotExist) {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("native service: delete record %s: %v", uid, err))
	}
	return nil
}

// ListRecords 读回受控目录内全部记录（确定性序，按 UID）。目录缺席 =
// 空集（首登记前的合法空态）；损坏记录 fail-closed typed 拒绝（理解不
// 了的登记状态不静默跳过——那正是「可被静默继承的授权载体」的形状）。
func ListRecords(recordsDir string) ([]Record, error) {
	entries, err := os.ReadDir(recordsDir)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, nil
		}
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("native service: read records dir %s: %v", recordsDir, err))
	}
	var out []Record
	for _, e := range entries {
		if e.IsDir() || filepath.Ext(e.Name()) != ".json" {
			continue
		}
		uid := strings.TrimSuffix(e.Name(), ".json")
		rec, err := LoadRecord(recordsDir, uid)
		if err != nil {
			return nil, err
		}
		out = append(out, rec)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UID < out[j].UID })
	return out, nil
}

// NewRecord 铸一条新记录（UID 由登记面铸造，时间由调用方给——组装与
// 测试同一形状）。
func NewRecord(uid, unit, binary string, now time.Time) Record {
	return Record{
		V:         recordVersion,
		UID:       uid,
		Unit:      unit,
		Binary:    binary,
		CreatedAt: jsonx.FormatTime(now),
	}
}
