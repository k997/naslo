package apps

// fsops.go — apps 域的盘面步骤(naslo-6xx.2):compose 文件放置、指纹哈希、
// 数据目录准备与销毁。全部是昂贵 I/O,一律运行在写事务之外(lessons
// 原则 3);每一步写后必观察(原则 1:rename 后 stat、MkdirAll 后 stat、
// RemoveAll 后 stat 缺席),exit-0/nil error 从不当证据。
//
// 删除纪律:destroyDataDir 只在 DeleteData 的单独确认之后运行,且拒绝
// 销毁会波及 NAS 托管状态的目录("/、/etc /home /var /usr 系统根、本域
// 两个布局根或其祖先)——失败 closed,绝不扩大删除范围(原则 5/7;删除
// 资源≠删除数据,原则 8)。
//
// 自定义数据目录的属主标记(naslo-ogxt9):customDataDir 是用户在安装
// 向导里填的任意绝对路径,可以指向早已存在、装满用户数据的宿主目录
// (§7「默认布局可换为已有路径」)。「应用自有数据」的销毁语义不能对
// pre-existing 目录成立——因此 NAS 只对自己创建(或此前已打标)的
// customDataDir 落属主标记 .naslo-app-data(内容含 app UID;temp+fsync+
// rename+目录 fsync,写入后读回),DeleteData 只销毁标记属主与行 UID
// 一致的目录;无标记 = pre-existing 用户目录 → typed 拒绝,永不
// RemoveAll。默认布局(DataRoot/<uid>)由 NAS 布局派生,不接受用户
// 输入,继续由范围守卫保护。

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"os"
	"path/filepath"
	"strings"

	"naslo/internal/errs"
	"naslo/internal/ids"
)

// dataOwnershipMarkerFile 是 NAS 属主标记的文件名(只落在 NAS 自己创建
// 或此前已打标的 customDataDir 根;默认布局不落)。
const dataOwnershipMarkerFile = ".naslo-app-data"

// dataOwnershipMarkerHeader 是标记的格式词(v1)。标记是最小文本:首行
// 版本、次行 app=<uid>;解析严格,任何偏差都是「证据不可得」而不是
// 「没有标记」。
const dataOwnershipMarkerHeader = "naslo-app-data:v1"

// dataOwnershipMarkerContent 渲染标记字节(app UID 是唯一载荷)。
func dataOwnershipMarkerContent(uid string) string {
	return dataOwnershipMarkerHeader + "\napp=" + uid + "\n"
}

// parseDataOwnershipMarker 解析标记内容,返回 app UID。格式偏差 typed
// INTERNAL(写入方自己的字节不可解析 = 程序错误,不是删除授权)。
func parseDataOwnershipMarker(raw []byte) (string, error) {
	lines := strings.Split(string(raw), "\n")
	if len(lines) != 3 || lines[0] != dataOwnershipMarkerHeader ||
		!strings.HasPrefix(lines[1], "app=") || lines[2] != "" {
		return "", errsInternal("apps: data ownership marker is not in the v1 shape")
	}
	owner := strings.TrimPrefix(lines[1], "app=")
	if owner == "" || strings.ContainsAny(owner, " \t\r") {
		return "", errsInternal("apps: data ownership marker carries no valid app uid")
	}
	return owner, nil
}

// readDataOwnershipMarker 读标记并解析。缺席返回 ("", nil)——调用方按
// 「无标记的 pre-existing 目录」裁决;其余读/解析错误如实上抛(证据不可
// 得不是「没有标记」)。
func readDataOwnershipMarker(dir string) (string, error) {
	raw, err := os.ReadFile(filepath.Join(dir, dataOwnershipMarkerFile))
	if errors.Is(err, fs.ErrNotExist) {
		return "", nil
	}
	if err != nil {
		return "", fmt.Errorf("apps: read data ownership marker in %s: %w", dir, err)
	}
	return parseDataOwnershipMarker(raw)
}

// writeDataOwnershipMarker 把 app UID 落为属主标记:同目录 temp + fsync +
// 原子 rename + 目录 fsync + 内容读回(写后必观察,原则 1)。既有标记
// (升级/重装场景)直接原子改写为新 UID——同一目录的属主身份永远只有
// 一个,旧 app 的 DeleteData 因此不能再销毁现属主的数据。
//
// 该函数不创建目录——目录创建是 prepareDataDir 的职责,调用序保证它在
// 后。
func writeDataOwnershipMarker(dir, uid string) error {
	final := filepath.Join(dir, dataOwnershipMarkerFile)
	want := []byte(dataOwnershipMarkerContent(uid))
	tmp := final + ".tmp-" + ids.NewHex(8)
	if err := os.WriteFile(tmp, want, 0o600); err != nil {
		return fmt.Errorf("apps: write data ownership marker %s: %w", tmp, err)
	}
	f, err := os.Open(tmp)
	if err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("apps: open data ownership marker temp %s: %w", tmp, err)
	}
	syncErr := f.Sync()
	closeErr := f.Close()
	if syncErr != nil || closeErr != nil {
		_ = os.Remove(tmp)
		if syncErr != nil {
			return fmt.Errorf("apps: fsync data ownership marker %s: %w", tmp, syncErr)
		}
		return fmt.Errorf("apps: close data ownership marker %s: %w", tmp, closeErr)
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return fmt.Errorf("apps: publish data ownership marker %s: %w", final, err)
	}
	if err := syncDir(dir); err != nil {
		return fmt.Errorf("apps: fsync data dir %s after marker publish: %w", dir, err)
	}
	got, err := os.ReadFile(final)
	if err != nil {
		return fmt.Errorf("apps: marker %s not observable after publish: %w", final, err)
	}
	if !bytes.Equal(got, want) {
		return errsInternal(fmt.Sprintf("apps: ownership marker %s read back differs from the written bytes", final))
	}
	return nil
}

// dirExists reports whether path is a REAL directory, judged by os.Lstat
// (naslo-3tnw6:存在性判定不读穿). A symbolic link is a refuse, not a
// follow: NAS 在它无法拥有的目录形状上不落标记、不创建内容,更不通过
// 链接写目标——读穿会把「指向目录的链接」当合法数据目录接纳,而该形状
// 的销毁语义(链接摘除 ≠ 目标消失)根本不成立。Missing is (false, nil);
// any other stat failure is an error (evidence unavailable, never
// "absent").
func dirExists(path string) (bool, error) {
	info, err := os.Lstat(path)
	if errors.Is(err, fs.ErrNotExist) {
		return false, nil
	}
	if err != nil {
		return false, fmt.Errorf("apps: stat data dir %s: %w", path, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return false, errs.E(errs.CodeSchemaInvalid,
			"data path is a symbolic link; NAS only accepts a real directory it can own and prove",
			"path", path)
	}
	if !info.IsDir() {
		return false, errs.E(errs.CodeSchemaInvalid, "data path exists but is not a directory", "path", path)
	}
	return true, nil
}

// claimCustomDataDir 记录 customDataDir 的属主事实(naslo-ogxt9)。existed
// 是本次安装前该路径是否已存在。返回值:
//
//	priorOwner 改动前的标记属主("" = 原本无标记)
//	newMarker  true = 本次安装新建了标记(此前无标记);false = 改写了既有
//	           标记或什么都没做
//
// 三臂:
//
//   - 本次由 NAS 创建(不存在)→ 落标记(含 app UID);此时目录要么空,
//     要么只含引擎/用户随后写入的内容,没有 pre-existing 数据的歧义;
//   - 已存在且带标记 → 属主改写为本次 app(卸载后重装/接管同一目录;
//     旧属主的 DeleteData 随即被 owned 门拒绝);
//   - 已存在且无标记 → pre-existing 用户目录:字节零触碰、不落标记。
//     安装照常(用户明确选它),但 DeleteData 会 typed 拒绝——「应用
//     自有数据」的销毁语义对它不成立。
func claimCustomDataDir(dir, uid string, existed bool) (priorOwner string, newMarker bool, err error) {
	if !existed {
		return "", true, writeDataOwnershipMarker(dir, uid)
	}
	owner, err := readDataOwnershipMarker(dir)
	if err != nil {
		return "", false, err
	}
	if owner == "" {
		return "", false, nil
	}
	if owner == uid {
		return owner, false, nil
	}
	return owner, false, writeDataOwnershipMarker(dir, uid)
}

// installClaim 是 claimCustomDataDir 在安装流程里的记账形状:失败补偿
// 只需知道「本次新建的标记」与「被改写前的属主」。
type installClaim struct {
	// dir 是被 claim 的目录;"" = 没有自定义目录。
	dir string
	// newMarker:本次安装新建了标记——拒绝安装时摘除它。
	newMarker bool
	// priorOwner:改写前的属主(非空表示标记此前已在场)——拒绝安装时
	// 把属主还原,避免一个失败的重装把前一 app 的销毁授权偷走。
	priorOwner string
}

// claimInstallDataDir 执行 claim 并返回补偿记账。
func claimInstallDataDir(dir, uid string, existed bool) (installClaim, error) {
	prior, created, err := claimCustomDataDir(dir, uid, existed)
	if err != nil {
		return installClaim{}, err
	}
	return installClaim{dir: dir, newMarker: created, priorOwner: prior}, nil
}

// compensate 撤销本次安装对标记的改动(失败补偿:只撤自己写的那一份,
// 用户目录内容零触碰;标记已缺席时幂等)。
func (c installClaim) compensate() {
	if c.dir == "" {
		return
	}
	if c.priorOwner != "" {
		_ = writeDataOwnershipMarker(c.dir, c.priorOwner)
		return
	}
	if c.newMarker {
		_ = os.Remove(filepath.Join(c.dir, dataOwnershipMarkerFile))
	}
}

// refuseSymlinkDataDir 是 symlink 根的 typed 拒绝(naslo-3tnw6):记录
// 在案的 data_dir 是符号链接 = 不可证销毁形态——os.RemoveAll 只摘链接,
// 链接目标原地存活,而销毁后的缺席观察会把「链接缺席」误证为「数据缺
// 席」,data_absent=true 虚报落账。独立原因词 symlink_root(不是
// no_ownership_marker:这是销毁形态不合格,不是属主证据缺失);链接与
// 目标零触碰,绝不 RemoveAll(原则 5:诚实降级,拒绝 fail-open)。
func refuseSymlinkDataDir(path string) error {
	return errs.E(errs.CodeDependencyBlocked,
		fmt.Sprintf("refusing to destroy %q: the recorded data dir is a symbolic link, not a real directory; a removal would only detach the link while the linked tree survives elsewhere, so the destruction cannot be proven — nothing is touched", path),
		"path", path, "reason", "symlink_root")
}

// requireOwnedCustomDataDir 是 DeleteData 的属主门(naslo-ogxt9):
// customDataDir 只有在标记在场且属主就是本 app 时才是「应用自有数据」。
// 无标记 = pre-existing 用户目录,typed 拒绝(带原因),绝不 RemoveAll;
// 标记属主不一致 = 目录已被另一个 app 接管,同样拒绝;标记不可解析 =
// 证据不可得,按 INTERNAL fail-closed(原则 5:不把读不了当没有)。
//
// 存在性判定按 os.Lstat(naslo-3tnw6):symlink 根不读穿——标记属主与
// 数据都在链接另一侧,属主门读到的任何"事实"都不可证为销毁授权;拒绝
// 形态与默认布局同一道门(refuseSymlinkDataDir)。目录已缺席时放行:销
// 毁可能已在上一次尝试完成(标记随目录一起消失),幂等重试只差记录结
// 算(destroyDataDir 对缺席路径幂等)——这不是「新授权」,而是对已发生
// 事实的补结算。
func requireOwnedCustomDataDir(dir, uid string) error {
	info, err := os.Lstat(dir)
	if errors.Is(err, fs.ErrNotExist) {
		return nil
	} else if err != nil {
		return fmt.Errorf("apps: stat data dir %s for the ownership gate: %w", dir, err)
	}
	if info.Mode()&os.ModeSymlink != 0 {
		return refuseSymlinkDataDir(dir)
	}
	owner, err := readDataOwnershipMarker(dir)
	if err != nil {
		return err
	}
	switch {
	case owner == "":
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("refusing to destroy %q: it carries no NAS ownership marker, so it is a pre-existing user directory rather than app-owned data; the directory is left untouched", dir),
			"path", dir, "reason", "no_ownership_marker")
	case owner != uid:
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("refusing to destroy %q: its NAS ownership marker names app %s, not this app (%s); the directory is left untouched", dir, owner, uid),
			"path", dir, "owner", owner, "reason", "foreign_ownership_marker")
	}
	return nil
}

// hashContent is the fingerprint of compose content the domain itself
// places (the bytes are in hand; the write-back is verified by placeCompose
// File's stat, so no re-read is needed for the baseline).
func hashContent(content string) string {
	sum := sha256.Sum256([]byte(content))
	return hex.EncodeToString(sum[:])
}

// hashFile streams one file's sha256 fingerprint. A file beyond the compose
// budget is outside the envelope (typed PAYLOAD_TOO_LARGE), never silently
// hashed-from-a-prefix.
func hashFile(path string) (string, error) {
	f, err := os.Open(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return "", errs.E(errs.CodeNotFound, "compose file does not exist", "path", path)
		}
		return "", fmt.Errorf("apps: open compose file %s: %w", path, err)
	}
	defer f.Close()
	h := sha256.New()
	n, err := io.Copy(h, io.LimitReader(f, MaxComposeBytes+1))
	if err != nil {
		return "", fmt.Errorf("apps: hash compose file %s: %w", path, err)
	}
	if n > MaxComposeBytes {
		return "", errs.E(errs.CodePayloadTooLarge,
			fmt.Sprintf("compose file exceeds the %d-byte budget", MaxComposeBytes), "path", path)
	}
	return hex.EncodeToString(h.Sum(nil)), nil
}

// statFile stats one path, typed NOT_FOUND when absent (an import of a
// missing file is a caller mistake, not a success).
func statFile(path string) (os.FileInfo, error) {
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return nil, errs.E(errs.CodeNotFound, "compose file does not exist", "path", path)
		}
		return nil, fmt.Errorf("apps: stat compose file %s: %w", path, err)
	}
	return info, nil
}

// validateExternalMediaDir 是外部媒体 bind 源的单路径预检核(naslo-2uf
// ②,用户裁决:typed 拒绝)。声明进 compose 字节的宿主原目录必须已存在
// 且为目录,缺席 NOT_FOUND、非目录 SCHEMA_INVALID(typed;不静默跳过、
// 不预创建——NAS 不预创建媒体源的既有纪律不变)。这条预检同时是"防
// 引擎代建"的防线:缺席路径在任何渲染/盘面步骤/spawn 之前已拒,容器
// 引擎永远看不到缺席 bind 源,"引擎把缺席路径建成空目录"的形态被排除。
// 顺序纪律:先 validateAbsPath(app.go 既有宿主路径形状门,复用词表——
// 非绝对路径 SCHEMA_INVALID,绝不对进程 CWD 相关的相对路径 stat)再
// stat,保证拒绝码与 CWD 无关;存在性语义照域既有路径纪律
// (storage/mountprobe.go:引用先展开):os.Stat 跟随符号链接——指向
// 目录的符号链接通过(bind 源是解析后的目录),悬空链接按缺席拒。
// 其余 stat 错误(权限面等)如实上抛原错,不折算。形状的其余部分
// (引号/控制字节等 YAML 注入面)仍由策展渲染文法裁决,此处不复制。
func validateExternalMediaDir(field string, i int, path string) error {
	if err := validateAbsPath(path, field); err != nil {
		return err
	}
	info, err := os.Stat(path)
	if err != nil {
		if errors.Is(err, fs.ErrNotExist) {
			return errs.E(errs.CodeNotFound,
				fmt.Sprintf("%s[%d] host path does not exist; an external media directory must exist before install", field, i),
				"field", field, "index", fmt.Sprint(i), "path", path)
		}
		return fmt.Errorf("apps: stat %s[%d] host path %s: %w", field, i, path, err)
	}
	if !info.IsDir() {
		return errs.E(errs.CodeSchemaInvalid,
			fmt.Sprintf("%s[%d] host path exists but is not a directory", field, i),
			"field", field, "index", fmt.Sprint(i), "path", path)
	}
	return nil
}

// placeComposeFile publishes the managed compose file for one app:
// MkdirAll the app's compose dir, write a temp file in the SAME directory,
// atomically rename onto compose.yaml, then verify presence (写后必观察).
// Content is stored byte-exact — Generic Compose 保留原文件,绝不改写.
// 受限权限面(naslo-d1a 项14):目录 0700、文件 0600——compose 声明是
// 凭据载体面(内联环境常见敏感值),与 .env 及 Immich 集成路径的 0600
// 先例同规。
func (s *Service) placeComposeFile(uid, content string) (string, error) {
	dir := filepath.Join(s.composeRoot, uid)
	if err := os.MkdirAll(dir, 0o700); err != nil {
		return "", fmt.Errorf("apps: create compose dir %s: %w", dir, err)
	}
	final := filepath.Join(dir, composeFileName)
	tmp := final + ".tmp-" + ids.NewHex(8)
	if err := os.WriteFile(tmp, []byte(content), 0o600); err != nil {
		return "", fmt.Errorf("apps: write compose temp file %s: %w", tmp, err)
	}
	if err := os.Rename(tmp, final); err != nil {
		_ = os.Remove(tmp)
		return "", fmt.Errorf("apps: publish compose file %s: %w", final, err)
	}
	if _, err := os.Stat(final); err != nil {
		return "", fmt.Errorf("apps: compose file %s not observable after publish: %w", final, err)
	}
	return final, nil
}

// prepareDataDir ensures the data directory exists and IS a directory
// (verified, not assumed — MkdirAll on an existing file path fails here).
//
// 模式位 0700(naslo-cm0a 加固裁决,与上方 compose 面 0700/0600 同一纪律:
// 应用自有数据面是凭据/隐私载体——jellyfin config 内含其自身令牌,immich
// 数据面是用户照片库;0755 的 others r-x 就是宿主本地用户的遍历/读取面)。
// 容器可达性按实机钉死(lessons 原则 9,rootful Docker 29.2.1 + 策展镜像
// tag,实验记录见票 naslo-cm0a notes):
//   - immich(server/ML/PG 缺省 uid 0;PG entrypoint 以 root chown 999 +
//     chmod 700 后 su postgres):root 穿 DAC,0700 nasd 属主不断写;
//   - jellyfin(身份恒为 ${JELLYFIN_USER:?} 声明的数字 uid):实机钉死
//     失配 uid 对 0755 本就无写权(others 只有 r-x),唯一可写形态 =
//     声明 uid==属主,该形态在 0700 保留完整 owner rwx——收紧不消灭任何
//     现在可用的形态。
//
// mode 只在创建时生效:MkdirAll 不改动已存在目录(CustomDataDir 的用户
// 原目录保持用户自己的模式位事实)。
func prepareDataDir(path string) error {
	if err := os.MkdirAll(path, 0o700); err != nil {
		return fmt.Errorf("apps: create data dir %s: %w", path, err)
	}
	info, err := os.Stat(path)
	if err != nil {
		return fmt.Errorf("apps: data dir %s not observable after prepare: %w", path, err)
	}
	if !info.IsDir() {
		return errs.E(errs.CodeSchemaInvalid, "data path exists but is not a directory", "path", path)
	}
	return nil
}

// destroyDataDir removes the recorded data directory tree and verifies its
// absence afterwards (删除后必观察). Only called behind DeleteData's
// explicit confirmation and scope guard.
func destroyDataDir(path string) error {
	if err := os.RemoveAll(path); err != nil {
		return fmt.Errorf("apps: destroy data dir %s: %w", path, err)
	}
	if _, err := os.Stat(path); !errors.Is(err, fs.ErrNotExist) {
		if err != nil {
			return fmt.Errorf("apps: observe data dir %s after destroy: %w", path, err)
		}
		return errsInternal(fmt.Sprintf("apps: data dir %s still present after destroy", path))
	}
	return nil
}

// checkDestroyScope refuses to destroy a directory that would take
// NAS-managed state with it: the filesystem root, a host system root
// (/etc /home /var /usr — naslo-ogxt9 拒删表), or either layout root or any
// of its ancestors. A user-confirmed deletion still never widens its blast
// radius beyond the recorded app-owned directory.
//
// 系统根是精确路径匹配,不是前缀匹配:它挡住「整个 /etc」这一档的误填
// (安装向导里把 customDataDir 填成系统根),同时不误伤这些根下的具体
// 应用数据目录(/home/<user>/app-data 是合法的用户选择)——越深的路径由
// 属主标记门(naslo-ogxt9)裁决,不靠词形猜测。
func (s *Service) checkDestroyScope(dir string) error {
	clean := filepath.Clean(dir)
	refuse := func(what string) error {
		return errs.E(errs.CodeDependencyBlocked,
			fmt.Sprintf("refusing to destroy %q: it would take %s with it", clean, what),
			"path", clean)
	}
	if clean == string(filepath.Separator) || clean == "." {
		return refuse("the filesystem root")
	}
	for _, sysRoot := range []string{"/etc", "/home", "/var", "/usr"} {
		if clean == sysRoot {
			return refuse("the host system root " + sysRoot)
		}
	}
	for name, root := range map[string]string{"the data layout root": s.dataRoot, "the compose layout root": s.composeRoot} {
		rel, err := filepath.Rel(clean, root)
		if err != nil {
			return refuse(name) // incomparable paths: refuse, never guess
		}
		if rel == "." || !strings.HasPrefix(rel, "..") {
			return refuse(name) // root == dir, or root lies INSIDE dir
		}
	}
	return nil
}

// removeDirTree removes one directory tree — the managed compose dir of a
// REFUSED install (it only ever holds files this call created for an
// unrecorded uid; the record is absent so nothing product-reachable points
// here). Best-effort compensation: errors are swallowed, the original
// failure is the caller's answer.
func removeDirTree(path string) error { return os.RemoveAll(path) }

// removeDirIfEmpty removes a directory only while it is still empty
// (os.Remove fails on non-empty dirs — the natural guard that makes this
// compensation unable to destroy app data).
func removeDirIfEmpty(path string) error { return os.Remove(path) }
