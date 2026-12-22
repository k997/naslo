// Package backupscan 是外部备份发现面的生产通道实现(naslo-dpt.9):
// 读宿主上 backup 形工具留下的配置与脚本面,产出原始命令行交域判定
// (internal/domain/protection external_discovery.go)。本包只搬运词与
// 出处——零 spawn、零写入、零词形判定;判定语义全部在域。
//
// 通道盘点(装配接线集;缺席/越预算都如实进状态行,不伪造行):
//
//   - SystemdTimerUnits:*.timer → [Timer] Unit= 指向的(或同基名的)
//     *.service 的 ExecStart= 行(续行按 systemd 词形拼接)。
//   - Crontabs:/etc/crontab、/etc/cron.d/*(系统词形,带用户列)与
//     /var/spool/cron/*(用户词形);注释、空行、环境赋值行跳过。
//   - ScriptFiles:装配声明的常见脚本路径(闭集),逐行产出;NUL 字节
//     探测跳过二进制。
//   - RcloneConfig:只探测 PATH 在场性。rclone 缺席 → BINARY_ABSENT;
//     在场 → PARSER_UNPINNED(词形未对真二进制钉死前拒绝解析,纪律 9;
//     本机 2026-10-08 无 rclone,缺席先例如实)。两种状态都零行——
//     绝不凭文档/记忆解析 rclone 配置。
//
// 生产装配(cmd/nasd,naslo-qipo)注入的正是本包通道(Default* 词的
// 目录集);真实 unit 词形的逐字样本钉在 testdata/units-real(宿主
// /usr/lib/systemd/system 逐字节拷贝,出处见 PROVENANCE)。
package backupscan

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"sort"
	"strings"

	"naslo/internal/domain/protection"
)

// 通道预算(越界 = 盘点如实截断,TRUNCATED 状态行,绝不静默丢弃)。
const (
	maxUnits          = 512
	maxCrontabFiles   = 512
	maxScriptFiles    = 512
	maxFileBytes      = 256 << 10
	binaryProbePrefix = 8 << 10 // NUL 探测窗口
)

// DefaultSystemdTimerDirs is the host's timer unit search order
// (administrator overrides first, vendor last — systemctl 同序).
func DefaultSystemdTimerDirs() []string {
	return []string{
		"/etc/systemd/system",
		"/usr/local/lib/systemd/system",
		"/usr/lib/systemd/system",
	}
}

// DefaultCrontabLocations is the host's crontab inventory:
// system-flavored files carry a user column, user-flavored do not.
func DefaultCrontabLocations() (system, user []string) {
	return []string{"/etc/crontab", "/etc/cron.d"},
		[]string{"/var/spool/cron/crontabs", "/var/spool/cron"}
}

// DefaultScriptPaths is the closed script-path set for the script-paths
// channel: the FHS local-admin script directories plus Debian's run-parts
// spines (the classic homes of backup jobs). The set is closed and
// assembly-passed — the channel reads only what is declared here, never
// roams the filesystem. Non-recursive per collectFiles.
func DefaultScriptPaths() []string {
	return []string{
		"/usr/local/sbin",
		"/usr/local/bin",
		"/etc/cron.hourly",
		"/etc/cron.daily",
		"/etc/cron.weekly",
		"/etc/cron.monthly",
	}
}

// --- systemd timer units -------------------------------------------------

type systemdTimerSource struct{ dirs []string }

// SystemdTimerUnits yields the ExecStart lines of every timer-driven
// service under dirs (search order = precedence; first unit wins).
func SystemdTimerUnits(dirs ...string) protection.DiscoverySource {
	return systemdTimerSource{dirs: dirs}
}

func (s systemdTimerSource) Channel() string { return protection.DiscoveryChannelSystemdTimer }

func (s systemdTimerSource) Scan(ctx context.Context) ([]protection.DiscoveredLine, protection.DiscoveryStatus, error) {
	deadline := ctxDeadline(ctx)
	timers, truncated := collectFiles(s.dirs, ".timer", maxUnits)
	var lines []protection.DiscoveredLine
	var notes []string
	for _, timerPath := range timers {
		if ctx.Err() != nil || deadline() {
			truncated = true
			break
		}
		data, capped, err := readCapped(timerPath)
		if err != nil {
			notes = append(notes, timerPath+": "+err.Error())
			truncated = true
			continue
		}
		if capped {
			notes = append(notes, readCapNote(timerPath))
			truncated = true
		}
		u := parseUnitFile(data)
		base := strings.TrimSuffix(filepath.Base(timerPath), ".timer")
		svcName := base + ".service"
		if u.unitRef != "" {
			svcName = firstWord(u.unitRef)
		}
		svcPath, ok := findUnit(s.dirs, svcName)
		if !ok {
			notes = append(notes, timerPath+": service unit "+svcName+" not found")
			continue
		}
		svc, capped, err := readCapped(svcPath)
		if err != nil {
			notes = append(notes, svcPath+": "+err.Error())
			truncated = true
			continue
		}
		if capped {
			notes = append(notes, readCapNote(svcPath))
			truncated = true
		}
		su := parseUnitFile(svc)
		for _, exec := range su.execStarts {
			line := strings.TrimSpace(exec)
			if line == "" {
				continue
			}
			lines = append(lines, protection.DiscoveredLine{Origin: svcPath, Line: line})
		}
	}
	return lines, timerStatus(truncated, notes), nil
}

func timerStatus(truncated bool, notes []string) protection.DiscoveryStatus {
	st := protection.DiscoveryStatus{OK: true, Reason: protection.DiscoveryStatusAvailable}
	if truncated {
		st.Reason = protection.DiscoveryStatusTruncated
	}
	if len(notes) > 0 {
		st.Detail = strings.Join(notes, "; ")
		if st.Reason == protection.DiscoveryStatusAvailable {
			st.Reason = protection.DiscoveryStatusTruncated
		}
	}
	return st
}

// unitFile is the parsed face of one systemd unit we care about.
type unitFile struct {
	execStarts []string
	unitRef    string // [Timer] Unit= reference word ("" = same basename)
}

// parseUnitFile is a minimal systemd unit reader: comments (`#`,`;`),
// continuation lines (odd trailing backslashes join the next line) and
// key=value pairs. Only ExecStart= and Unit= are kept; sections are not
// tracked (the two keys are unambiguous for our unit kinds).
func parseUnitFile(data []byte) unitFile {
	var u unitFile
	for _, raw := range splitLogicalLines(data) {
		line := strings.TrimSpace(raw)
		if line == "" || strings.HasPrefix(line, "#") || strings.HasPrefix(line, ";") {
			continue
		}
		key, value, ok := strings.Cut(line, "=")
		if !ok {
			continue
		}
		key = strings.TrimSpace(key)
		value = strings.TrimSpace(value)
		switch key {
		case "ExecStart":
			u.execStarts = append(u.execStarts, value)
		case "Unit":
			if u.unitRef == "" {
				u.unitRef = value
			}
		}
	}
	return u
}

// splitLogicalLines joins systemd continuation lines: a trailing odd
// number of backslashes folds the next line in, the backslash-newline
// itself becoming plain argument separation.
func splitLogicalLines(data []byte) []string {
	var out []string
	var b strings.Builder
	for _, raw := range strings.Split(string(data), "\n") {
		if trailingBackslashes(raw)%2 == 1 {
			b.WriteString(strings.TrimRight(raw, "\\"))
			b.WriteString(" ")
			continue
		}
		b.WriteString(raw)
		out = append(out, b.String())
		b.Reset()
	}
	if b.Len() > 0 {
		out = append(out, b.String())
	}
	return out
}

func trailingBackslashes(s string) int {
	n := 0
	for i := len(s) - 1; i >= 0 && s[i] == '\\'; i-- {
		n++
	}
	return n
}

func findUnit(dirs []string, name string) (string, bool) {
	for _, dir := range dirs {
		p := filepath.Join(dir, name)
		if fi, err := os.Stat(p); err == nil && fi.Mode().IsRegular() {
			return p, true
		}
	}
	return "", false
}

func firstWord(s string) string {
	if i := strings.IndexAny(s, " \t"); i >= 0 {
		return s[:i]
	}
	return s
}

// --- crontabs ------------------------------------------------------------

type crontabSource struct {
	system, user []string
}

// Crontabs yields candidate lines from the host's crontab files. System
// locations (/etc/crontab, /etc/cron.d) carry the user column flavor;
// user spool locations do not. Comments, blanks and environment
// assignments are skipped here (file bookkeeping, not judgment).
func Crontabs(system, user []string) protection.DiscoverySource {
	return crontabSource{system: system, user: user}
}

func (s crontabSource) Channel() string { return protection.DiscoveryChannelCrontab }

func (s crontabSource) Scan(ctx context.Context) ([]protection.DiscoveredLine, protection.DiscoveryStatus, error) {
	deadline := ctxDeadline(ctx)
	var lines []protection.DiscoveredLine
	var truncated bool
	var notes []string
	emit := func(path string, flavor bool) {
		if len(lines) >= maxCrontabFiles*64 {
			truncated = true
			return
		}
		data, capped, err := readCapped(path)
		if err != nil {
			notes = append(notes, path+": "+err.Error())
			// 单文件读错误与 timer 通道同置降级(naslo-stbv):被跳过的
			// crontab 让盘点不完整,通道不得继续声明 AVAILABLE。
			truncated = true
			return
		}
		if capped {
			notes = append(notes, readCapNote(path))
			truncated = true
		}
		for _, raw := range strings.Split(string(data), "\n") {
			line := strings.TrimSpace(raw)
			if line == "" || strings.HasPrefix(line, "#") || isCrontabEnvLine(line) {
				continue
			}
			lines = append(lines, protection.DiscoveredLine{Origin: path, Line: line, UserColumn: flavor})
		}
	}
	files, trunc1 := collectFiles(s.system, "", maxCrontabFiles)
	t2, trunc2 := collectFiles(s.user, "", maxCrontabFiles)
	files = append(files, t2...)
	truncated = trunc1 || trunc2
	for _, p := range files {
		if ctx.Err() != nil || deadline() {
			truncated = true
			break
		}
		flavor := true
		for _, u := range s.user {
			if p == u || strings.HasPrefix(p, u+string(filepath.Separator)) {
				flavor = false
				break
			}
		}
		emit(p, flavor)
	}
	st := protection.DiscoveryStatus{OK: true, Reason: protection.DiscoveryStatusAvailable}
	if truncated {
		st.Reason = protection.DiscoveryStatusTruncated
	}
	if len(files) == 0 {
		st.Reason = protection.DiscoveryStatusNoFiles
		st.OK = false
	}
	if len(notes) > 0 {
		st.Detail = strings.Join(notes, "; ")
	}
	return lines, st, nil
}

// isCrontabEnvLine matches the vixie-cron environment assignment face
// (`NAME=value`, spaces around `=` allowed).
func isCrontabEnvLine(line string) bool {
	i := strings.IndexByte(line, '=')
	if i <= 0 {
		return false
	}
	head := strings.TrimRight(line[:i], " \t")
	if head == "" || strings.ContainsAny(head, " \t") {
		return false // "0 2 * * * x = y" is not an assignment
	}
	for j := 0; j < len(head); j++ {
		c := head[j]
		if !(c == '_' || ('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') ||
			(j > 0 && '0' <= c && c <= '9')) {
			return false
		}
	}
	return true
}

// --- declared script paths ----------------------------------------------

type scriptFilesSource struct{ paths []string }

// ScriptFiles yields every line of the regular files under the declared
// closed path set (assembly's inventory decision). Files carrying NUL in
// the first 8 KiB are binary and skipped (counted in the status detail).
func ScriptFiles(paths ...string) protection.DiscoverySource {
	return scriptFilesSource{paths: paths}
}

func (s scriptFilesSource) Channel() string { return protection.DiscoveryChannelScriptPaths }

func (s scriptFilesSource) Scan(ctx context.Context) ([]protection.DiscoveredLine, protection.DiscoveryStatus, error) {
	deadline := ctxDeadline(ctx)
	files, truncated := collectFiles(s.paths, "", maxScriptFiles)
	var lines []protection.DiscoveredLine
	skipped := 0
	var notes []string
	for _, p := range files {
		if ctx.Err() != nil || deadline() {
			truncated = true
			break
		}
		data, capped, err := readCapped(p)
		if err != nil {
			notes = append(notes, p+": "+err.Error())
			// 同 Crontabs:读错误置降级(naslo-stbv),跳过的脚本不得
			// 让通道声明盘点完整。
			truncated = true
			continue
		}
		if capped {
			notes = append(notes, readCapNote(p))
			truncated = true
		}
		if bytes.IndexByte(data[:min(len(data), binaryProbePrefix)], 0) >= 0 {
			skipped++
			continue
		}
		for _, raw := range strings.Split(string(data), "\n") {
			line := strings.TrimSpace(raw)
			if line == "" {
				continue
			}
			lines = append(lines, protection.DiscoveredLine{Origin: p, Line: line})
		}
	}
	st := protection.DiscoveryStatus{OK: true, Reason: protection.DiscoveryStatusAvailable}
	switch {
	case len(files) == 0:
		st.Reason = protection.DiscoveryStatusNoFiles
		st.OK = false
	case truncated:
		st.Reason = protection.DiscoveryStatusTruncated
	}
	if skipped > 0 {
		st.Detail = fmtAppendNotes(notes, "skipped-binary-files:"+itoa(skipped))
	} else if len(notes) > 0 {
		st.Detail = strings.Join(notes, "; ")
	}
	return lines, st, nil
}

// --- rclone config (honest absence face) ---------------------------------

type rcloneSource struct{}

// RcloneConfig probes the rclone binary's presence and never parses
// anything: absent → BINARY_ABSENT, present → PARSER_UNPINNED (no word
// forms have been pinned against a real binary; discipline 9 — no parsing
// from documentation, memory or imagination). Zero rows either way.
func RcloneConfig() protection.DiscoverySource { return rcloneSource{} }

func (rcloneSource) Channel() string { return protection.DiscoveryChannelRcloneConfig }

func (rcloneSource) Scan(ctx context.Context) ([]protection.DiscoveredLine, protection.DiscoveryStatus, error) {
	st := protection.DiscoveryStatus{Channel: protection.DiscoveryChannelRcloneConfig}
	if _, err := exec.LookPath("rclone"); err != nil {
		st.Reason = protection.DiscoveryStatusBinaryAbsent
		st.Detail = "rclone binary is not on PATH; the rclone discovery channel serves no rows (honest absence)"
	} else {
		st.Reason = protection.DiscoveryStatusParserUnpinned
		st.Detail = "rclone is present but its config/serve word forms are not pinned against this binary yet (discipline 9); parsing is a follow-up ticket"
	}
	return nil, st, nil
}

// --- shared file plumbing -------------------------------------------------

// collectFiles gathers regular files under paths (a path is a file or a
// directory whose immediate entries are taken, non-recursive), suffix-
// filtered when suffix != "", capped and deterministically ordered.
func collectFiles(paths []string, suffix string, cap int) (files []string, truncated bool) {
	seen := map[string]bool{}
	for _, p := range paths {
		fi, err := os.Stat(p)
		if err != nil {
			continue
		}
		var candidates []string
		switch {
		case fi.Mode().IsRegular():
			candidates = []string{p}
		case fi.IsDir():
			entries, err := os.ReadDir(p)
			if err != nil {
				continue
			}
			for _, e := range entries {
				if e.Type().IsRegular() {
					candidates = append(candidates, filepath.Join(p, e.Name()))
				}
			}
		}
		sort.Strings(candidates)
		for _, c := range candidates {
			if suffix != "" && !strings.HasSuffix(c, suffix) {
				continue
			}
			if seen[c] {
				continue
			}
			seen[c] = true
			if len(files) >= cap {
				truncated = true
				return files, truncated
			}
			files = append(files, c)
		}
	}
	return files, truncated
}

// readCapped reads at most maxFileBytes of a file and reports truncation
// honestly (naslo-3pkb): truncated=true means the file continues past the
// cap and the tail is dropped — the channel turns that into a per-file
// note (Status.Detail), never a silent drop. A mid-read I/O failure is a
// typed read error (the partial head is not silently settled as complete);
// an empty file keeps the io.EOF error face.
func readCapped(path string) (data []byte, truncated bool, err error) {
	f, err := os.Open(path)
	if err != nil {
		return nil, false, err
	}
	defer f.Close()
	buf := make([]byte, maxFileBytes+1)
	n, rerr := io.ReadFull(f, buf)
	if rerr == nil {
		return buf[:maxFileBytes], true, nil // cap+1 bytes: the file continues
	}
	if n == 0 && rerr == io.EOF {
		return nil, false, nil // 空文件是零行事实,不是读错误(/etc/cron.d 空占位常见)
	}
	if rerr != io.ErrUnexpectedEOF {
		return nil, false, rerr // a real read failure
	}
	return buf[:n], false, nil // the whole file fit under the cap
}

// readCapNote 是单文件读帽截断的登记词形(naslo-3pkb):截断文件所在的
// 通道把它计入 notes → Status.Detail,与既有 TRUNCATED 语义合流。
func readCapNote(path string) string {
	return path + ": truncated at " + itoa(maxFileBytes>>10) + "KiB"
}

func ctxDeadline(ctx context.Context) func() bool {
	return func() bool { return ctx.Err() != nil }
}

func fmtAppendNotes(notes []string, extra string) string {
	all := append(append([]string(nil), notes...), extra)
	return strings.Join(all, "; ")
}

func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
