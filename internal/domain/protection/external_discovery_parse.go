package protection

// external_discovery_parse.go — 外部备份命令行的保守识别(naslo-dpt.9,
// 问答 G18「尽量发现/导入 restic/rclone/rsync」、architecture.md §8.1
// 「复用已有仓库和可识别配置…无法理解的任务只登记外部信息」)。
//
// 纪律 9 落点(实机钉死,不凭文档/记忆/想象写解析):
//
//   - 本文件的两张选项表逐词派生自真实二进制的 --help 输出(2026-10-08
//     本机逐字捕获,testdata/rsync-help-3.5.2.txt、testdata/restic-*.txt
//     为唯一出处):rsync 3.5.2(值选项 = help 行内带 =TYPE 的词;同条目
//     的短选项继承取值性,如 --rsh=COMMAND, -e)、restic 0.19.1(全局表 +
//     backup 子命令表;help 列内的尾置占位词 = 取值)。live 钉测
//     (external_discovery_live_test.go)重跑真二进制重推导两表并逐字节
//     对账 testdata,词形漂移即红。
//   - rclone 本机缺席(2026-10-08如实登记):没有任何 rclone 解析。
//     命中 "rclone" 词的行只登记 engine 词与原文,State 恒 OPAQUE,
//     判定恒 typed 拒(DISCOVERY_RCLONE_CHANNEL_UNPINNED)——绝不静默
//     折成别的工具,绝不伪造 rclone 入口(discipline 7,borg 先例)。
//
// 保守识别语义(票面「可解析出 repo/源目标的才登记,其余纯登记外部
// 信息」):任何 shell 会展开/替换/重解释的形状($、反引号、;|&<>()、
// 未加引号的通配符、不配对引号、续行符结尾)一律 UNPARSEABLE;未知
// 选项不带绑定值时无法判定它是否吞掉下一个位置参数 → UNPARSEABLE。
// 宁可 OPAQUE(纯登记),不可误parse(把选项值当路径登记)。识别不出的
// 命令词返回零值 finding,调用方计数不投影(视图声明自己没展示什么,
// external_service.go projectExternalBrowse 同款纪律)。

import (
	"path"
	"strings"
)

// 引擎词词汇(G18 三候选;restic 复用外部登记面的既有词)。
const (
	DiscoveryEngineRsync  = "rsync"
	DiscoveryEngineRestic = ExternalEngineRestic // "restic"
	DiscoveryEngineRclone = "rclone"
)

// maxDiscoveryLineBytes / maxDiscoveryTokens bound one candidate line:
// past these it is not a command line, it is a payload.
const (
	maxDiscoveryLineBytes = 8192
	maxDiscoveryTokens    = 256
)

// scriptFinding is the conservative parse of one discovered command line.
// engine "" = the line names no recognized backup tool (caller counts it,
// never projects it). parsed=false = engine word recognized but the line
// is outside the conservative grammar → external info only (State OPAQUE).
type scriptFinding struct {
	engine  string
	sub     string   // restic subcommand word ("backup"/"snapshots"/…)
	sources []string // positional sources (verbatim, never normalized)
	target  string   // --repo/-r value (restic) or last positional (rsync)
	parsed  bool
}

// shellToken is one word of a shell-split command line. glob marks tokens
// that carried an UNQUOTED glob character — the shell would have expanded
// it, so the word the tool actually saw is unknowable; such tokens poison
// every use (positional or option value).
type shellToken struct {
	text   string
	quoted bool // came out of quotes (literal)
	glob   bool // carried an unquoted glob/expansion character
}

// tokenizeShell word-splits one command line the way a POSIX shell would,
// refusing everything it cannot do deterministically. ok=false means the
// line is UNPARSEABLE (opaque external info), never a best-effort guess.
func tokenizeShell(line string) ([]shellToken, bool) {
	var toks []shellToken
	var b strings.Builder
	quoted, inS, inD, glob := false, false, false, false
	flush := func() {
		if b.Len() > 0 || quoted {
			toks = append(toks, shellToken{text: b.String(), quoted: quoted, glob: glob})
			b.Reset()
			quoted, glob = false, false
		}
	}
	for i := 0; i < len(line); i++ {
		c := line[i]
		switch {
		case inS:
			if c == '\'' {
				inS, quoted = false, true
			} else {
				b.WriteByte(c)
			}
		case inD:
			switch c {
			case '"':
				inD, quoted = false, true
			case '\\':
				// Inside double quotes a backslash escapes only \$ \` \" \\
				// and newline; anything else keeps both bytes (literal).
				if i+1 >= len(line) {
					return nil, false
				}
				n := line[i+1]
				if n == '$' || n == '`' || n == '"' || n == '\\' {
					i++
					b.WriteByte(n)
				} else {
					b.WriteByte(c)
				}
			default:
				b.WriteByte(c)
			}
		case c == '\'':
			inS, quoted = true, true
		case c == '"':
			inD, quoted = true, true
		case c == '\\':
			if i+1 >= len(line) {
				return nil, false // trailing backslash: the line continues elsewhere
			}
			i++
			b.WriteByte(line[i])
			quoted = true
		case c == '$' || c == '`' || c == ';' || c == '|' || c == '&' ||
			c == '<' || c == '>' || c == '(' || c == ')':
			return nil, false // expansion or control: unknowable argv
		case c == '#' && b.Len() == 0 && !quoted:
			// word-start '#': the rest is a comment
			flush()
			return toks, true
		case c == ' ' || c == '\t' || c == '\n':
			flush()
		case c == '*' || c == '?' || c == '[':
			glob = true
			b.WriteByte(c)
		default:
			b.WriteByte(c)
		}
	}
	if inS || inD {
		return nil, false // unbalanced quotes
	}
	flush()
	return toks, true
}

// isVarAssignment reports whether t is a leading FOO=bar shell assignment
// (a common cron face: RESTIC_PASSWORD_FILE=… restic …).
func isVarAssignment(t string) bool {
	eq := strings.IndexByte(t, '=')
	if eq <= 0 {
		return false
	}
	for i := 0; i < eq; i++ {
		c := t[i]
		if !(c == '_' ||
			('a' <= c && c <= 'z') || ('A' <= c && c <= 'Z') ||
			(i > 0 && '0' <= c && c <= '9')) {
			return false
		}
	}
	return true
}

// parseScriptLine recognizes the backup-tool word and parses the rest
// conservatively. Engine word = basename of argv[0] (wrapper commands like
// sudo/env are NOT transparented — an unrecognized argv[0] is not a row);
// leading VAR=value assignments are transparent (shell semantics, common
// cron form). rclone word is recognized but never parsed (unpinned).
func parseScriptLine(line string) scriptFinding {
	if line == "" || len(line) > maxDiscoveryLineBytes {
		return scriptFinding{}
	}
	toks, ok := tokenizeShell(line)
	if !ok || len(toks) == 0 || len(toks) > maxDiscoveryTokens {
		return scriptFinding{}
	}
	i := 0
	for i < len(toks) && !toks[i].quoted && isVarAssignment(toks[i].text) {
		i++
	}
	if i >= len(toks) {
		return scriptFinding{}
	}
	switch path.Base(toks[i].text) {
	case DiscoveryEngineRsync:
		return parseRsyncArgs(toks[i+1:])
	case DiscoveryEngineRestic:
		return parseResticArgs(toks[i+1:])
	case DiscoveryEngineRclone:
		// Binary absent on the pinning host: no option table, no parse.
		// The word itself is the fact; everything else stays external info.
		return scriptFinding{engine: DiscoveryEngineRclone}
	default:
		return scriptFinding{}
	}
}

// parseRsyncArgs parses the arguments after the rsync word. Grammar pinned
// by the real `rsync [OPTION]... SRC [SRC]... DEST` usage line: the LAST
// positional is the destination, the rest are sources.
func parseRsyncArgs(args []shellToken) scriptFinding {
	var pos []string
	for i := 0; i < len(args); i++ {
		t := args[i].text
		switch {
		case t == "--":
			for _, r := range args[i+1:] {
				if r.glob {
					return scriptFinding{engine: DiscoveryEngineRsync}
				}
				pos = append(pos, r.text)
			}
			i = len(args)
		case strings.HasPrefix(t, "--"):
			name, _, hasBound := strings.Cut(t[2:], "=")
			if rsyncLongTakesValue[name] {
				if hasBound {
					if args[i].glob {
						return scriptFinding{engine: DiscoveryEngineRsync}
					}
					continue
				}
				i++
				if i >= len(args) || args[i].glob {
					return scriptFinding{engine: DiscoveryEngineRsync}
				}
				continue
			}
			if rsyncLongNoValue[name] || strings.HasPrefix(t[2:], "no-") {
				continue // --no-OPTION family: pinned template in the real help
			}
			// Unknown long WITHOUT a bound value: whether it would consume
			// the next token is unknowable → opaque. With a bound value the
			// argv shape is still deterministic → continue.
			if !hasBound {
				return scriptFinding{engine: DiscoveryEngineRsync}
			}
		case len(t) >= 2 && t[0] == '-':
			letters := t[1:]
			last := len(letters) - 1
			for j := 0; j < len(letters); j++ {
				takes := rsyncShortTakesValue[letters[j]]
				known := rsyncShortTakesValue[letters[j]] || rsyncShortNoValue[letters[j]]
				if !known || (takes && j != last) {
					return scriptFinding{engine: DiscoveryEngineRsync}
				}
			}
			if rsyncShortTakesValue[letters[last]] {
				i++
				if i >= len(args) || args[i].glob {
					return scriptFinding{engine: DiscoveryEngineRsync}
				}
			}
		default:
			if args[i].glob {
				return scriptFinding{engine: DiscoveryEngineRsync}
			}
			pos = append(pos, t)
		}
	}
	if len(pos) < 2 {
		return scriptFinding{engine: DiscoveryEngineRsync} // rsync usage needs SRC… DEST
	}
	return scriptFinding{
		engine:  DiscoveryEngineRsync,
		sources: pos[:len(pos)-1],
		target:  pos[len(pos)-1],
		parsed:  true,
	}
}

// parseResticArgs parses the arguments after the restic word. Subcommand =
// first positional; it must be one of the real `restic --help` command
// words, else the line is opaque. Global flags are legal before and after
// the subcommand (persistent flags); backup-only flags only after
// "backup". The repository word comes from -r/--repo wherever it appears.
func parseResticArgs(args []shellToken) scriptFinding {
	f := scriptFinding{engine: DiscoveryEngineRestic}
	var pos []string
	grab := func(name string, v shellToken) {
		if name == "repo" {
			f.target = v.text
		}
	}
	for i := 0; i < len(args); i++ {
		tok := args[i]
		t := tok.text
		switch {
		case t == "--":
			for _, r := range args[i+1:] {
				if r.glob {
					return f
				}
				if f.sub == "" {
					return f // the first positional word must be the subcommand
				}
				pos = append(pos, r.text)
			}
			i = len(args)
		case strings.HasPrefix(t, "--") && len(t) > 2:
			name, bound, hasBound := strings.Cut(t[2:], "=")
			takes, known := resticGlobalLongValue[name]
			if !known {
				_, known = resticGlobalLongNoValue[name]
			}
			if !known && f.sub == "backup" {
				takes, known = resticBackupLongValue[name]
				if !known {
					_, known = resticBackupLongNoValue[name]
				}
			}
			if !known {
				return f
			}
			if takes {
				if hasBound {
					grab(name, shellToken{text: bound})
					continue
				}
				i++
				if i >= len(args) || args[i].glob {
					return f
				}
				grab(name, args[i])
			}
		case len(t) >= 2 && t[0] == '-':
			letters := t[1:]
			last := len(letters) - 1
			takesLast := false
			for j := 0; j < len(letters); j++ {
				ch := letters[j]
				takes := resticGlobalShortValue[ch]
				known := takes || resticGlobalShortNoValue[ch]
				if !known && f.sub == "backup" {
					takes = resticBackupShortValue[ch]
					known = takes || resticBackupShortNoValue[ch]
				}
				if !known || (takes && j != last) {
					return f
				}
				takesLast = j == last && takes
			}
			if takesLast {
				letter := letters[last]
				i++
				if i >= len(args) || args[i].glob {
					return f
				}
				if letter == 'r' {
					f.target = args[i].text
				}
			}
		default:
			if tok.glob {
				return f
			}
			if f.sub == "" {
				if !resticCommands[t] {
					return f // unknown subcommand word: opaque
				}
				f.sub = t
			} else {
				pos = append(pos, t)
			}
		}
	}
	switch {
	case f.sub == "":
		return f // no subcommand at all (e.g. bare `restic --help`)
	case f.sub == "backup":
		f.sources = pos
		f.parsed = true
	default:
		// non-backup subcommand: the repo word (when present) stays on the
		// row as an observation; no capture-task shape is claimed.
		f.parsed = true
	}
	return f
}

// resticCommands is the closed subcommand vocabulary, word-for-word the
// "Available Commands"/"Advanced Options"/"Additional Commands" lists of
// the real restic 0.19.1 --help (testdata/restic-help-0.19.1.txt).
var resticCommands = map[string]bool{
	"backup": true, "cache": true, "cat": true, "check": true,
	"copy": true, "diff": true, "dump": true, "find": true,
	"forget": true, "init": true, "key": true, "list": true,
	"ls": true, "migrate": true, "mount": true, "prune": true,
	"recover": true, "repair": true, "restore": true, "rewrite": true,
	"snapshots": true, "stats": true, "tag": true, "unlock": true,
	"features": true, "options": true, "generate": true, "help": true,
	"version": true,
}

// --- 选项表(实机钉死,生成与对账规则见文件头与 live 钉测) ---------------
//
// rsync 3.5.2(--help 逐词,2026-11-06 本机捕获;testdata/rsync-help-3.5.2.txt):
// 值选项 = help 行内带 =TYPE 的长选项;同条目短选项继承取值性。
// restic 0.19.1(--help / backup --help;testdata/restic-*-help-0.19.1.txt):
// help 列内尾置占位词的旗标取值,短选项随条目继承。

var rsyncLongNoValue = map[string]bool{
	"8-bit-output": true, "acls": true, "append": true, "append-verify": true,
	"archive": true, "atimes": true, "backup": true, "blocking-io": true,
	"checksum": true, "compress": true, "copy-devices": true, "copy-dirlinks": true,
	"copy-links": true, "copy-unsafe-links": true, "crtimes": true, "cvs-exclude": true,
	"del": true, "delay-symlinks": true, "delay-updates": true,
	"delete": true, "delete-after": true,
	"delete-before": true, "delete-delay": true, "delete-during": true,
	"delete-excluded": true, "delete-missing-args": true, "devices": true,
	"dirs": true, "drop-D": true, "dry-run": true, "executability": true,
	"existing": true, "fake-super": true, "force": true, "from0": true,
	"fsync": true, "fuzzy": true, "group": true, "hard-links": true,
	"help": true, "human-readable": true, "i-r": true, "ignore-errors": true,
	"ignore-existing": true, "ignore-missing-args": true, "ignore-non-existing": true,
	"ignore-times": true, "inc-recursive": true, "inplace": true,
	"insecure-links": true, "ipv4": true, "ipv6": true, "itemize-changes": true,
	"keep-dirlinks": true, "links": true, "list-only": true, "mkpath": true,
	"munge-links": true, "numeric-ids": true,
	"old-args": true, "old-d": true, "old-dirs": true, "omit-dir-times": true,
	"omit-link-times": true, "one-file-system": true, "open-noatime": true,
	"owner": true, "partial": true, "perms": true, "preallocate": true,
	"progress": true, "prune-empty-dirs": true, "quiet": true,
	"recursive": true, "relative": true, "remove-source-files": true,
	"safe-links": true, "secluded-args": true, "size-only": true,
	"sparse": true, "specials": true, "stats": true, "super": true,
	"times": true, "trust-sender": true, "update": true, "verbose": true,
	"version": true, "whole-file": true, "write-devices": true, "xattrs": true,
}

var rsyncLongTakesValue = map[string]bool{
	"address": true, "backup-dir": true, "block-size": true, "bwlimit": true,
	"checksum-choice": true, "checksum-seed": true, "chmod": true, "chown": true,
	"compare-dest": true, "compress-choice": true, "compress-level": true,
	"compress-threads": true, "confine-root": true, "contimeout": true,
	"copy-as": true, "copy-dest": true, "debug": true, "early-input": true,
	"exclude": true, "exclude-from": true, "files-from": true, "filter": true,
	"groupmap": true, "iconv": true, "include": true, "include-from": true,
	"info": true, "link-dest": true, "log-file": true, "log-file-format": true,
	"max-alloc": true, "max-delete": true, "max-size": true, "min-size": true,
	"modify-window": true, "nice": true, "only-write-batch": true, "out-format": true,
	"outbuf": true, "partial-dir": true, "password-file": true, "port": true,
	"protocol": true, "read-batch": true, "remote-option": true, "rsh": true,
	"rsync-path": true, "skip-compress": true, "sockopts": true, "stderr": true,
	"stop-after": true, "stop-at": true, "suffix": true, "temp-dir": true,
	"timeout": true, "usermap": true, "write-batch": true,
}

var rsyncShortNoValue = map[byte]bool{
	'0': true, '4': true, '6': true, '8': true, 'a': true, 'A': true, 'b': true,
	'c': true, 'C': true, 'd': true, 'D': true, 'E': true, 'F': true, 'g': true,
	'h': true, 'H': true, 'i': true, 'I': true, 'J': true, 'k': true, 'K': true,
	'l': true, 'L': true, 'm': true, 'n': true, 'N': true, 'o': true, 'O': true,
	'p': true, 'P': true, 'q': true, 'r': true, 'R': true, 's': true, 'S': true,
	't': true, 'u': true, 'U': true, 'v': true, 'V': true, 'W': true, 'x': true,
	'X': true, 'y': true, 'z': true,
}

var rsyncShortTakesValue = map[byte]bool{
	'@': true, 'B': true, 'M': true, 'T': true, 'e': true, 'f': true,
}

var resticGlobalLongNoValue = map[string]bool{
	"cleanup-cache": true, "help": true, "insecure-no-password": true,
	"insecure-tls": true, "json": true, "no-cache": true,
	"no-extra-verify": true, "no-lock": true, "quiet": true, "verbose": true,
}

var resticGlobalLongValue = map[string]bool{
	"cacert": true, "cache-dir": true, "compression": true,
	"http-user-agent": true, "key-hint": true, "limit-download": true,
	"limit-upload": true, "option": true, "pack-size": true,
	"password-command": true, "password-file": true, "repo": true,
	"repository-file": true, "retry-lock": true, "stuck-request-timeout": true,
	"tls-client-cert": true,
}

var resticGlobalShortNoValue = map[byte]bool{
	'h': true, 'q': true, 'v': true,
}

var resticGlobalShortValue = map[byte]bool{
	'o': true, 'p': true, 'r': true,
}

var resticBackupLongNoValue = map[string]bool{
	"cleanup-cache": true, "dry-run": true, "exclude-caches": true,
	"force": true, "help": true, "ignore-ctime": true, "ignore-inode": true,
	"insecure-no-password": true, "insecure-tls": true, "json": true,
	"no-cache": true, "no-extra-verify": true, "no-lock": true,
	"no-scan": true, "one-file-system": true, "quiet": true,
	"skip-if-unchanged": true, "stdin": true, "stdin-from-command": true,
	"verbose": true, "with-atime": true,
}

var resticBackupLongValue = map[string]bool{
	"cacert": true, "cache-dir": true, "compression": true, "exclude": true,
	"exclude-file": true, "exclude-if-present": true, "exclude-larger-than": true,
	"files-from": true, "files-from-raw": true, "files-from-verbatim": true,
	"group-by": true, "host": true, "http-user-agent": true, "iexclude": true,
	"iexclude-file": true, "key-hint": true, "limit-download": true,
	"limit-upload": true, "option": true, "pack-size": true, "parent": true,
	"password-command": true, "password-file": true, "read-concurrency": true,
	"repo": true, "repository-file": true, "retry-lock": true,
	"stdin-filename": true, "stuck-request-timeout": true, "tag": true,
	"time": true, "tls-client-cert": true,
}

var resticBackupShortNoValue = map[byte]bool{
	'f': true, 'h': true, 'n': true, 'q': true, 'v': true, 'x': true,
}

var resticBackupShortValue = map[byte]bool{
	'H': true, 'e': true, 'g': true, 'o': true, 'p': true, 'r': true,
}
