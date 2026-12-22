package restic

// SFTP 会话面(旧仓 NX-0195/G7 的剥壳移植:认证 token/凭据解析整体
// 剔除,留下的只有"已解析事实"——主机寻址 + 文件路径)。
//
// 传输以 typed 形态一次过桥:restic 用自己的引号感知分割器拆
// `sftp.command`,内联选项装不下带空格值,所以会话事实落进一个
// 由 MaterializeConfig 以 0600 + O_EXCL 物化的 ssh config 文件,argv
// 只携带一个 token 形态:
//
//	ssh -F <configFile> <hostAlias> -s sftp
//
// 失败封闭姿态由物化的 config 承载:未知/变更 host key 拒连
// (StrictHostKeyChecking=yes + 钉死的 UserKnownHostsFile),无交互
// 提示可挂起无头会话(BatchMode),只有批准的身份被使用
// (IdentitiesOnly)。密钥材料永不过 argv——argv 在 /proc/<pid>/cmdline
// 全球可读;config 文件权限 0600 本身就是授权姿态的一部分
// (validate 在 spawn 之前以 typed 拒绝暴露的 config)。

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"os"
	"path/filepath"
	"strings"

	"naslo/internal/errs"
)

// SFTPSession is one approved SFTP endpoint session. Every field is a
// resolved fact: identity addressing plus file PATHS (key material
// stays inside the 0600 files the caller materializes from its secret
// store — PS-011; this type never carries a secret value).
type SFTPSession struct {
	// Host is the endpoint DNS name or literal IP (never carrying
	// credentials, paths, quotes, whitespace, NUL, or flag shape).
	Host           string
	Port           int    // explicit 1..65535 — no implicit default
	Username       string // remote account (bare name)
	RemotePath     string // ABSOLUTE repository directory on the remote
	IdentityFile   string // absolute path to the private key material
	KnownHostsFile string // absolute path to the pinned known_hosts
	HostAlias      string // bare config stanza name the session connects through
}

// Validate refuses anything the typed face must not carry into a
// command (port of the旧仓 SFTPOptions.validate grammar).
func (s SFTPSession) Validate() error {
	switch {
	case s.Host == "" || len(s.Host) > 253:
		return newSchemaErr("the SFTP host must be a DNS name or literal IP of 1..253 bytes", "host", s.Host)
	case strings.ContainsAny(s.Host, "@/\\ \t\n\"'"):
		return newSchemaErr("the SFTP host must not carry credentials, paths, quotes or whitespace", "host", s.Host)
	case strings.HasPrefix(s.Host, "-"):
		return newSchemaErr("the SFTP host must not be flag-shaped", "host", s.Host)
	case s.Port < 1 || s.Port > 65535:
		return newSchemaErr("the SFTP port must be explicit 1..65535 (no implicit default)", "port", fmt.Sprint(s.Port))
	case s.Username == "" || len(s.Username) > 128:
		return newSchemaErr("the SFTP username must be 1..128 bytes", "user", s.Username)
	case strings.ContainsAny(s.Username, ":@ \t\n/\\\"'"):
		return newSchemaErr("the SFTP username must be a bare account name", "user", s.Username)
	case !strings.HasPrefix(s.RemotePath, "/") || strings.ContainsRune(s.RemotePath, 0):
		return newSchemaErr("the SFTP remote path must be an absolute path without NUL", "remotePath", s.RemotePath)
	case s.IdentityFile == "" || !filepath.IsAbs(s.IdentityFile) || strings.ContainsRune(s.IdentityFile, 0):
		return newSchemaErr("the SFTP identity file must be an absolute path", "identityFile", s.IdentityFile)
	case s.KnownHostsFile == "" || !filepath.IsAbs(s.KnownHostsFile) || strings.ContainsRune(s.KnownHostsFile, 0):
		return newSchemaErr("the SFTP known_hosts file must be an absolute path", "knownHostsFile", s.KnownHostsFile)
	case s.HostAlias == "" || len(s.HostAlias) > 128 || strings.ContainsAny(s.HostAlias, " \t\n'\"*?!"):
		return newSchemaErr("the SFTP host alias must be a bare config stanza name (no whitespace, quotes, globbing)", "hostAlias", s.HostAlias)
	case strings.HasPrefix(s.HostAlias, "-"):
		return newSchemaErr("the SFTP host alias must not be flag-shaped", "hostAlias", s.HostAlias)
	}
	return nil
}

// Location composes restic's SFTP location string from the declared
// facts (deterministic: the same session always composes the same
// location; it satisfies the --repo locationArg shape).
func (s SFTPSession) Location() string {
	return "sftp:" + s.Username + "@" + s.Host + ":" + s.RemotePath
}

// ConfigText renders the ssh config stanza for the session. The text is
// pure and deterministic: the same session always renders byte-identical
// config, which is what makes the digest-derived filename stable.
func (s SFTPSession) ConfigText() string {
	var b strings.Builder
	b.WriteString("Host " + s.HostAlias + "\n")
	b.WriteString("    HostName " + s.Host + "\n")
	fmt.Fprintf(&b, "    Port %d\n", s.Port)
	b.WriteString("    User " + s.Username + "\n")
	b.WriteString("    IdentityFile " + s.IdentityFile + "\n")
	b.WriteString("    IdentitiesOnly yes\n")
	b.WriteString("    UserKnownHostsFile " + s.KnownHostsFile + "\n")
	b.WriteString("    StrictHostKeyChecking yes\n")
	b.WriteString("    BatchMode yes\n")
	return b.String()
}

// CommandOption composes the restic `-o sftp.command=...` option for
// one materialized config file path. Every variable byte is a validated
// token; the session facts themselves live inside the config file.
// (configFile must be the MaterializeConfig output for this session.)
func (s SFTPSession) CommandOption(configFile string) (string, error) {
	if configFile == "" || !filepath.IsAbs(configFile) || strings.ContainsAny(configFile, "'\t\n") {
		return "", newSchemaErr("the SFTP config file path must be absolute and quote-free", "configFile", configFile)
	}
	return "sftp.command=ssh -F '" + configFile + "' '" + s.HostAlias + "' -s sftp", nil
}

// Options returns the class-shaped `-o` option values for one
// materialized config (Config.Options inputs; the transport never
// rides anywhere else).
func (s SFTPSession) Options(configFile string) ([]string, error) {
	opt, err := s.CommandOption(configFile)
	if err != nil {
		return nil, err
	}
	return []string{opt}, nil
}

// sessionFactsDigest keys the materialized filename on the session's
// resolved facts: the same session re-materializes to the same path
// (deterministic), and a different session can never collide with an
// existing materialization (O_EXCL would refuse the collision anyway).
func (s SFTPSession) sessionFactsDigest() string {
	sum := sha256.Sum256([]byte(strings.Join([]string{
		s.Host, fmt.Sprint(s.Port), s.Username, s.RemotePath,
		s.IdentityFile, s.KnownHostsFile, s.HostAlias,
	}, "\x00")))
	return hex.EncodeToString(sum[:16])
}

// MaterializeConfig writes the session's ssh config into dir as a
// 0600, O_EXCL file and returns its path plus a cleanup func. This is
// the secret discipline leg (旧仓 PS-011 物化面):
//
//   - O_CREATE|O_EXCL: an existing path is a typed ALREADY_EXISTS
//     refusal — materialize never overwrites, never follows;
//   - 0600 pinned with Chmod after the umask-affected create, then
//     verified by stat: an exposed config is a typed failure that
//     removes what it wrote;
//   - cleanup removes the file; a removal failure is typed (secret
//     material left on disk is a fact, never swallowed).
//
// The caller keeps Config.Options(path) for the transport wiring.
func MaterializeConfig(dir string, s SFTPSession) (string, func() error, error) {
	if err := s.Validate(); err != nil {
		return "", nil, err
	}
	if dir == "" || !filepath.IsAbs(dir) || strings.ContainsRune(dir, 0) {
		return "", nil, newSchemaErr("the SFTP config materialization dir must be an absolute path", "dir", dir)
	}
	path := filepath.Join(dir, "restic-sftp-"+s.sessionFactsDigest()+".config")
	f, err := os.OpenFile(path, os.O_CREATE|os.O_EXCL|os.O_WRONLY, 0o600)
	if err != nil {
		if os.IsExist(err) {
			return "", nil, errs.E(errs.CodeAlreadyExists,
				"the SFTP session config is already materialized; refusing to overwrite secret-bearing material",
				"configFile", path)
		}
		return "", nil, fmt.Errorf("restic sftp: create the session config: %w", err)
	}
	if _, werr := f.WriteString(s.ConfigText()); werr != nil {
		f.Close()
		os.Remove(path)
		return "", nil, fmt.Errorf("restic sftp: write the session config: %w", werr)
	}
	if cerr := f.Close(); cerr != nil {
		os.Remove(path)
		return "", nil, fmt.Errorf("restic sftp: close the session config: %w", cerr)
	}
	// Pin the mode explicitly: the 0600 in OpenFile is umask-filtered,
	// and an exposed secret file is a typed failure — remove on the spot.
	if err := os.Chmod(path, 0o600); err != nil {
		os.Remove(path)
		return "", nil, fmt.Errorf("restic sftp: pin the session config mode: %w", err)
	}
	fi, err := os.Stat(path)
	if err != nil {
		os.Remove(path)
		return "", nil, fmt.Errorf("restic sftp: stat the session config: %w", err)
	}
	if fi.Mode().Perm() != 0o600 {
		os.Remove(path)
		return "", nil, errs.E(errs.CodeSchemaInvalid,
			"the SFTP session config must be 0600 (it names the pinned identity material)",
			"configFile", path, "mode", fi.Mode().Perm().String())
	}
	cleanup := func() error {
		if err := os.Remove(path); err != nil && !os.IsNotExist(err) {
			return fmt.Errorf("restic sftp: remove the session config %s: %w", path, err)
		}
		return nil
	}
	return path, cleanup, nil
}
