package ftpsftp

// 文件面控制(naslo-lim.4;docs/lessons/config-mutation.md §1 修改管线 +
// §2 原子发布全套;形状照 smb control.go 的 Apply 管线裁剪)。
//
// 诚实边界(文件头已钉,这里只重复对回执的约束):SFTPGo 无配置热加载
// (2.7.6 实测:运行中改配置,监听零变化)、无包内守护形态(executil
// Pdeathsig 排除)。因此 Apply 的结算上限 = 「两个 NAS 管理文件的字节
// 身份已是目标代际(读回复核)」;运行中实例是否已服务该代际,本包不可
// 证——回执恒携带 RestartPending,调用方(装配/VM)重启后以观察与协议
// 行为结算(HOST-006 同族:交付≠生效;观察不重放,SH-19:Apply 失败腿
// 不自动重试,确定性约束失败 typed 上抛)。
//
// 三态词汇沿用 smb ControlState(serving/provably-dead/unknown 不适用本
// 包——没有进程动词);Apply 回执的裁决词是文件面的:applied / unknown。
//   - applied:渲染→备份→原子写→读回复核 digest 全等→文件面观察全正。
//   - unknown:写后读回不过关、观察通道失败——不结算,只重观察,永不
//     盲重写。

import (
	"errors"
	"fmt"
	"io/fs"
	"os"
	"path/filepath"

	"naslo/internal/domain/storage"
	"naslo/internal/errs"
	"naslo/internal/providers/instance"
)

// Spec 是一个实例的文件面(装配注入)。
type Spec struct {
	// ConfigPath 是本实例的 sftpgo.json 绝对路径。渲染器写它,后端读它
	// (supervisor 经 --config-file 定位,实测支持任意名);实例身份即配
	// 置身份(instance.go)。
	ConfigPath string
}

// Validate pins the input shape (fail-closed before any IO).
func (s Spec) Validate() error {
	if err := validateConfigPathArg(s.ConfigPath); err != nil {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("ftpsftp spec: config path: %v", err), "path", s.ConfigPath)
	}
	return nil
}

// ApplyState 是 Apply 回执的文件面裁决。
type ApplyState string

const (
	// StateApplied:两个产物已落盘且读回复核全等,文件面观察全正。
	StateApplied ApplyState = "applied"
	// StateUnknown:结局不可结算(写后读回不过关/观察失败)。只重观察,
	// 永不盲重写。
	StateUnknown ApplyState = "unknown"
)

// ApplyReceipt 是 Apply 的回执。State=unknown 时 Err 非 nil 携带成因;
// applied 时 Observation 逐轴保留(L1 门面可能仍在服务旧代际——事实
// 如实并行,不折叠)。
type ApplyReceipt struct {
	State ApplyState `json:"state"`
	// ConfigDigest/UsersDigest 是本次渲染产物的 digest(目标代际身份)。
	ConfigDigest string `json:"configDigest"`
	UsersDigest  string `json:"usersDigest"`
	// RestartPending 恒 true:后端无热加载(实测钉死),运行中实例在
	// supervisor 重启前继续服务旧代际。本包不重启进程(宿主服务管理域)。
	RestartPending bool        `json:"restartPending"`
	Observation    Observation `json:"observation"`
	Err            error       `json:"-"`
	Detail         string      `json:"detail,omitempty"`
}

// ApplyBaselines 是调用方最后确认的两个文件基线 digest(§4.3「重验版本」
// 的期望基线;空 = 该文件首落盘——落盘前文件必须不在场)。Apply 逐文件
// 重验:不符 = 外部漂移,typed RESOURCE_VERSION_CONFLICT 携带当前观察
// digest,零写入。
type ApplyBaselines struct {
	// ConfigDigest 是 sftpgo.json 的期望基线(空 = 首落盘)。
	ConfigDigest string
	// UsersDigest 是用户 dump 的期望基线(空 = 首落盘)。
	UsersDigest string
}

// Apply 是配置变更的完整管线(授权→基线重验→备份→备份后再核对→原子写
// →读回复核→观察):
//
//	影响面验证（目标、动作、全部受影响资源）；角色授权在 NAS Admin 管理入口
//	→ 渲染两个产物(纯函数,输入形状 bug 在触宿主前 typed 422)
//	→ 基线重验 + 读取理解:每个文件单次读取,当前字节 digest 必须等于
//	  申报基线(空基线 = 文件必须不在场);不符 = 外部漂移,typed
//	  RESOURCE_VERSION_CONFLICT 携带当前观察 digest——拒绝旧提交,重观察
//	  后基于新版重提交,绝不静默覆盖;其它读失败 = 理解不了现状 → 不写,
//	  fail closed。读到的字节留存为备份物料(备份字节 = 基线核对字节,
//	  不存在第二份不参与比对的读)
//	→ 备份:基线核对腿读到的旧字节各自落为 <path>.bak(首落盘无备份
//	  对象)
//	→ 备份后再核对:重读两个文件,基线必须仍然成立(首落盘也必须仍然
//	  不在场;不符 = 备份期间外部写入已确认,typed 拒绝零覆盖——
//	  s3gateway 手法 naslo-1toy,naslo-mpfl 对齐)
//	→ 原子写渲染产物(0600,temp+fsync+rename 全套)
//	→ 读回复核:两个文件的 digest 必须等于渲染 digest,否则拒绝结算
//	→ 文件面观察(尽力而为)→ 回执
//
// 失败恢复(§4.3,naslo-i2w):确证失败的腿(任一文件写入失败/读回不过
// 关)之后,整份变更按失败结算,逐文件裁决——仅当确认该文件未被外部继
// 续修改(当前字节仍等于本次写入)时自动恢复该文件的备份,恢复后读回
// 必须逐字复现旧配置;第二文件失败时第一文件一并回滚(一次 Apply 是一
// 份逻辑变更,不留半份新代际在盘)。窗口内外部落笔已确认或不可判读时
// 绝不自动覆盖,保留实际状态,写入/观察两份 digest 在回执 Detail 可见。
// 观察腿失败/不全正不恢复——文件字节已读回核验,观察是事实呈现,不是
// 写入失败。
//
// 备份是 NAS 管理痕迹:单份滚动,ownership 清理属卸载流程(本票不含)。
func Apply(spec Spec, cfgIn ConfigInput, usersIn UsersInput, baselines ApplyBaselines) (ApplyReceipt, error) {
	return apply(productionIO(), spec, cfgIn, usersIn, baselines)
}

// applyIO 是 Apply 管线的文件 IO 缝(生产 = os.ReadFile/writeFileAtomic;
// 失败腿钉测脚本化)。Apply 的导出签名不变(装配层照旧)。
type applyIO struct {
	readFile  func(path string) ([]byte, error)
	writeFile func(path string, data []byte) error
}

func productionIO() applyIO {
	return applyIO{readFile: os.ReadFile, writeFile: writeFileAtomic}
}

func apply(io applyIO, spec Spec, cfgIn ConfigInput, usersIn UsersInput, baselines ApplyBaselines) (ApplyReceipt, error) {
	// 两份受管产物(config + users dump)不得别名同一路径(naslo-597q9):
	// 基线重验、备份与读回复核都以「两份不同文件」为前提,同路径时第二
	// 次写覆盖第一次,读回必失败,恢复裁决会把「自己刚写的另一份产物」
	// 误诊为 kept-drift(外部漂移),配置面留下 users dump 字节——形状门
	// 在触盘之前拒绝。
	if spec.ConfigPath == cfgIn.UsersDumpPath {
		return ApplyReceipt{}, errs.E(errs.CodeSchemaInvalid,
			"ftpsftp apply: the config file and the users dump must not alias one path",
			"path", spec.ConfigPath)
	}
	if err := spec.Validate(); err != nil {
		return ApplyReceipt{}, err
	}
	affected := make([]string, 0, len(cfgIn.SFTP)+len(cfgIn.FTP)+3)
	for _, b := range cfgIn.SFTP {
		affected = append(affected, fmt.Sprintf("sftp listener %s:%d", b.Address, b.Port))
	}
	for _, b := range cfgIn.FTP {
		affected = append(affected, fmt.Sprintf("ftp listener %s:%d (%s)", b.Address, b.Port, b.TLSMode))
	}
	affected = append(affected, "sftpgo.json (shared protocol face: httpd off, data provider wiring)",
		"users dump (shared accounts and directory mappings across protocols)",
		"host keys, templates path and passive port range (shared fields)")
	if err := (instance.Impact{
		InstanceUID: cfgIn.InstanceUID,
		Provider:    ProviderKind,
		Action:      instance.ActionConfigApply,
		Affected:    affected,
		Reason:      "one apply rewrites the whole sftpgo.json (all protocol listeners and shared fields) and the shared users dump",
	}).Validate(); err != nil {
		return ApplyReceipt{}, err
	}
	// 用户 dump 的落盘位置由渲染输入携带(data_provider.name),与配置
	// 同目录不是必须;但两个路径都必须是绝对路径形状(typed 门已保证)。
	artCfg, err := RenderConfig(cfgIn)
	if err != nil {
		return ApplyReceipt{}, err
	}
	artUsers, err := RenderUsers(usersIn)
	if err != nil {
		return ApplyReceipt{}, err
	}
	receipt := ApplyReceipt{
		ConfigDigest:   artCfg.Digest,
		UsersDigest:    artUsers.Digest,
		RestartPending: true,
	}

	// 基线重验 + 读取理解(§4.3):先于任何备份/写入——漂移拒绝零触碰。
	// 同一次读取的字节留存为备份物料(s3gateway 手法:备份字节 = 基线核对
	// 字节,不存在第二份不参与任何比对的读取)。
	cfgBackup, err := verifyBaseline(io, spec.ConfigPath, baselines.ConfigDigest)
	if err != nil {
		return ApplyReceipt{}, err
	}
	usersBackup, err := verifyBaseline(io, cfgIn.UsersDumpPath, baselines.UsersDigest)
	if err != nil {
		return ApplyReceipt{}, err
	}

	// 备份:基线核对腿读到的旧字节落为 <path>.bak(单份滚动;确证失败腿
	// 的恢复物料)。首落盘无备份对象。
	if err := backupCurrent(io, spec.ConfigPath, cfgBackup); err != nil {
		return receipt, err
	}
	if err := backupCurrent(io, cfgIn.UsersDumpPath, usersBackup); err != nil {
		return receipt, err
	}

	// 备份落定后重读两个文件再核对一次基线(s3gateway 手法 naslo-1toy,
	// naslo-mpfl 对齐):防把基线检查与备份期间发生的外部写入覆盖掉;首
	// 落盘也必须仍然不在场。不符 = typed 拒绝——本管线对管理文件零写入
	// (仅落了 .bak 管理痕迹),重观察后基于新版重提交,绝不静默覆盖。
	if err := reverifyAfterBackup(io, spec.ConfigPath, baselines.ConfigDigest, cfgBackup != nil); err != nil {
		return ApplyReceipt{}, err
	}
	if err := reverifyAfterBackup(io, cfgIn.UsersDumpPath, baselines.UsersDigest, usersBackup != nil); err != nil {
		return ApplyReceipt{}, err
	}

	// 执行:原子写两个产物。任一确证失败 → 整份变更按失败结算,§4.3
	// 逐文件恢复裁决(第二文件失败时第一文件一并回滚)。
	if err := io.writeFile(spec.ConfigPath, []byte(artCfg.Body)); err != nil {
		return cfgWriteFailureReceipt(io, receipt, spec.ConfigPath, artCfg, cfgBackup, err)
	}
	if err := io.writeFile(cfgIn.UsersDumpPath, []byte(artUsers.Body)); err != nil {
		r := ApplyReceipt{State: StateUnknown, ConfigDigest: receipt.ConfigDigest, UsersDigest: receipt.UsersDigest}
		r.Detail = joinDetail(r.Detail, adjudicate(io, cfgIn.UsersDumpPath, artUsers.Digest, usersBackup))
		r.Detail = joinDetail(r.Detail, "rollback of the config half: "+adjudicate(io, spec.ConfigPath, artCfg.Digest, cfgBackup))
		return r, errs.E(errs.CodeInternal, fmt.Sprintf("ftpsftp apply: write of %q failed: %v", cfgIn.UsersDumpPath, err))
	}

	// 读回复核:写完的文件必须 digest 复现渲染产物,否则拒绝结算。
	// 不过关 → §4.3 恢复裁决(整份变更按失败结算;已写盘的另一文件一并
	// 回滚裁决)。
	configBack, verr := io.readFile(spec.ConfigPath)
	if verr != nil || digestOf(string(configBack)) != artCfg.Digest {
		r := ApplyReceipt{State: StateUnknown, ConfigDigest: receipt.ConfigDigest, UsersDigest: receipt.UsersDigest}
		r.Detail = joinDetail(r.Detail, adjudicate(io, spec.ConfigPath, artCfg.Digest, cfgBackup))
		r.Detail = joinDetail(r.Detail, "rollback of the users dump half: "+adjudicate(io, cfgIn.UsersDumpPath, artUsers.Digest, usersBackup))
		return r, errs.E(errs.CodeInternal, fmt.Sprintf("ftpsftp apply: read-back of %q does not reproduce the rendered digest (read error: %v)", spec.ConfigPath, verr))
	}
	usersBack, verr := io.readFile(cfgIn.UsersDumpPath)
	if verr != nil || digestOf(string(usersBack)) != artUsers.Digest {
		r := ApplyReceipt{State: StateUnknown, ConfigDigest: receipt.ConfigDigest, UsersDigest: receipt.UsersDigest}
		r.Detail = joinDetail(r.Detail, adjudicate(io, cfgIn.UsersDumpPath, artUsers.Digest, usersBackup))
		r.Detail = joinDetail(r.Detail, "rollback of the config half: "+adjudicate(io, spec.ConfigPath, artCfg.Digest, cfgBackup))
		return r, errs.E(errs.CodeInternal, fmt.Sprintf("ftpsftp apply: read-back of %q does not reproduce the rendered digest (read error: %v)", cfgIn.UsersDumpPath, verr))
	}

	// 文件面观察(尽力而为;观察通道失败不撤回已核验的落盘事实)。L1
	// 门面不进 Apply 结算:运行中实例的协议门面是独立 Observe 的事实,
	// 与文件轴互不冒充。
	obs := Observation{}
	if oerr := observeFiles(&obs, cfgIn, usersIn, configBack, usersBack); oerr != nil {
		receipt.State = StateUnknown
		receipt.Detail = joinDetail(receipt.Detail, fmt.Sprintf("post-apply observation failed: %v; the write is read-back verified but unobserved", oerr))
		receipt.Err = oerr
		return receipt, nil
	}
	receipt.Observation = obs
	if obs.Availability != storage.AvailabilityAvailable {
		receipt.State = StateUnknown
		receipt.Detail = joinDetail(receipt.Detail,
			"the files hold the new generation (read-back verified) but the file axes are not all-positive: "+obs.Availability)
		return receipt, nil
	}
	receipt.State = StateApplied
	receipt.Detail = "both files hold the new generation (read-back verified); " +
		"the backend does not watch its config (pinned live on 2.7.6) — a supervisor restart is required before the running instance serves it"
	return receipt, nil
}

// verifyBaseline 是一个文件的基线重验 + 读取理解(§4.3「重验版本」):
// expected 空 = 首落盘,文件必须不在场;否则当前字节 digest 必须等于
// expected。不符 = 外部漂移,typed RESOURCE_VERSION_CONFLICT 携带当前观察
// digest——调用方重观察、基于新版重提交,本管线零触碰。读失败(非缺失)
// = 理解不了现状,fail-closed 拒绝。返回读到的当前字节(首落盘 = nil):
// 单次读取,同一份字节既核基线也落备份,不存在第二份不参与比对的读。
func verifyBaseline(io applyIO, path, expected string) ([]byte, error) {
	current, rerr := io.readFile(path)
	switch {
	case rerr == nil:
		observed := digestOf(string(current))
		if observed != expected {
			return nil, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("ftpsftp apply: the managed file at %q changed outside this submission (expected baseline %q, observed %q); the stale submission is refused — re-observe and resubmit on the current generation", path, baselineOf(expected), observed),
				"path", path, "observedDigest", observed)
		}
		return current, nil
	case errors.Is(rerr, fs.ErrNotExist):
		if expected != "" {
			return nil, errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("ftpsftp apply: the managed file at %q is gone since the caller's baseline %q; the stale submission is refused — re-observe and resubmit", path, expected),
				"path", path, "observedDigest", "")
		}
		return nil, nil
	default:
		return nil, errs.E(errs.CodeInternal,
			fmt.Sprintf("ftpsftp apply: %q is unreadable; nothing was written (fail closed): %v", path, rerr))
	}
}

// backupCurrent 把基线核对腿读到的旧字节落为 <path>.bak(单份滚动)。
// 首落盘(current == nil)无备份对象;备份字节留存为确证失败腿的恢复
// 物料。
func backupCurrent(io applyIO, path string, current []byte) error {
	if current == nil {
		return nil
	}
	if berr := io.writeFile(path+".bak", current); berr != nil {
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("ftpsftp apply: backup of %q failed: %v; the managed file was not modified", path, berr))
	}
	return nil
}

// reverifyAfterBackup 是备份落定后的基线再核对(s3gateway 手法 naslo-1toy,
// naslo-mpfl 对齐):重读当前文件——有基线(hadPrior)的必须仍等于基线
// digest;首落盘必须仍然不在场。不符 = 备份期间外部写入已确认,typed
// RESOURCE_VERSION_CONFLICT——管理文件零覆盖,重观察后基于新版重提交。
// 读失败(非缺失)= 理解不了现状,fail-closed 拒绝。
func reverifyAfterBackup(io applyIO, path, expected string, hadPrior bool) error {
	latest, lerr := io.readFile(path)
	switch {
	case lerr == nil:
		observed := digestOf(string(latest))
		if !hadPrior || observed != expected {
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("ftpsftp apply: the managed file at %q changed while its backup was being prepared (expected baseline %q, observed %q); the write is refused", path, baselineOf(expected), observed),
				"path", path, "observedDigest", observed)
		}
		return nil
	case errors.Is(lerr, fs.ErrNotExist):
		if hadPrior || expected != "" {
			return errs.E(errs.CodeVersionConflict,
				fmt.Sprintf("ftpsftp apply: the managed file at %q disappeared while its backup was being prepared; the write is refused", path),
				"path", path, "observedDigest", "")
		}
		return nil
	default:
		return errs.E(errs.CodeInternal,
			fmt.Sprintf("ftpsftp apply: %q became unreadable while its backup was being prepared; the write is refused (fail closed): %v", path, lerr))
	}
}

// baselineOf 是拒绝文案里的基线呈现:空基线显示为 first-landing 词。
func baselineOf(expected string) string {
	if expected == "" {
		return "(first landing)"
	}
	return expected
}

// --- §4.3 失败恢复(确证失败腿的恢复裁决;naslo-i2w)----------------------

// adjudicate 是单文件的失败恢复裁决(§4.3「变更失败后仅在确认未被外部
// 继续修改时自动恢复本次备份;否则保留实际状态和差异供用户处理」):变更
// 确证失败后读该文件当前字节并与两份已知字节比对——
//
//   - 仍等于本次写入 digest → 确认窗口内外部零落笔 → 自动恢复备份,恢复
//     后读回必须逐字复现旧配置(写后必观察同样适用于恢复本身);恢复写
//     失败或读回不逐字 = 恢复未成立,保留实际状态并如实记录;
//   - 等于备份字节(旧配置)→ 本次变更确证未落盘,实际状态已是旧配置,
//     无需恢复;
//   - 首落盘(无备份)且文件仍是本次写入 → 没有可恢复的前身,保留现场
//     供检查(诚实:不发明"删掉了就算恢复");
//   - 两者皆非 → 窗口内外部落笔已确认 → 绝不自动覆盖,保留实际状态,
//     本次写入与实际观察两份 digest 入 Detail(差异可见);
//   - 现状读失败 → 无法确认 → 同上保留。
//
// 返回的 Detail 由调用方并接进回执(裁决词置首,便于逐字断言)。
func adjudicate(io applyIO, path, writtenDigest string, backup []byte) string {
	current, rerr := io.readFile(path)
	if rerr != nil {
		return "kept-unreadable: the current file could not be read for the restore adjudication (" + rerr.Error() + "); the actual state is kept — re-observe, never blind-restore"
	}
	observed := digestOf(string(current))
	switch {
	case observed == writtenDigest:
		if backup == nil {
			return fmt.Sprintf("kept-no-backup: the file holds this attempt's bytes (observed %q) and there is no pre-change backup (first landing); the failed generation stays on disk for inspection", observed)
		}
		if werr := io.writeFile(path, backup); werr != nil {
			return fmt.Sprintf("restore-failed: the restore of the previous generation failed (%v); the file keeps this attempt's bytes (observed %q) — re-observe, never blind-retry", werr, observed)
		}
		if back, berr := io.readFile(path); berr != nil || !bytesEqual(back, backup) {
			return fmt.Sprintf("restore-failed: the restored file does not read back as the previous bytes (read error: %v); the file state is unproven — re-observe", berr)
		}
		return fmt.Sprintf("restored: the previous generation was restored (read-back verified byte-for-byte, digest %q)", digestOf(string(backup)))
	// backup != nil 前置:bytesEqual(空, nil) == true——首落盘无旧代际,
	// 被外部清空为 0 字节的文件不是「旧配置」,须落 kept-drift(naslo-etq1)。
	case backup != nil && bytesEqual(current, backup):
		return fmt.Sprintf("unchanged-old: the file still holds the previous bytes (observed %q); the change provably never landed", observed)
	default:
		return fmt.Sprintf("kept-drift: the file changed outside this attempt (this submission %q, observed %q); the actual state is kept with the difference visible — no automatic overwrite", writtenDigest, observed)
	}
}

// cfgWriteFailureReceipt 结算配置写确证失败腿:dump 尚未触碰,只裁决配置
// 文件本身(整份变更按失败结算,State=unknown 不冒充任何生效)。
func cfgWriteFailureReceipt(io applyIO, r ApplyReceipt, cfgPath string, artCfg Artifact, cfgBackup []byte, werr error) (ApplyReceipt, error) {
	r.State = StateUnknown
	r.Detail = joinDetail(r.Detail, adjudicate(io, cfgPath, artCfg.Digest, cfgBackup))
	return r, errs.E(errs.CodeInternal, fmt.Sprintf("ftpsftp apply: write of %q failed: %v", cfgPath, werr))
}

// bytesEqual 是 []byte 逐字相等(恢复读回复核用;语义 = 旧配置逐字)。
func bytesEqual(a, b []byte) bool {
	if len(a) != len(b) {
		return false
	}
	for i := range a {
		if a[i] != b[i] {
			return false
		}
	}
	return true
}

// writeFileAtomic 原子发布一个文件(config-mutation §2 全套;与 smb 同款
// 纪律:同目录 temp → 0600 → write → fsync → close → rename → fsync(dir);
// 被并发读的文件必须这样发布,NX-0133)。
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

// Digest 与渲染器/观察器同一 SHA-256 hex 摘要(digestOf 的导出面):装配
// 的基线缝在临界区内现读文件字节铸 ExpectedDigest,与 Apply 的基线重验、
// 回执 digest 按构造可比。
func Digest(body string) string { return digestOf(body) }

func joinDetail(a, b string) string {
	if a == "" {
		return b
	}
	return a + "; " + b
}
