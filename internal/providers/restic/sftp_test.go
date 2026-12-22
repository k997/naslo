package restic

// SFTP 会话族:typed 校验(旧仓 grammar 剥 token 后移植)、config
// 文本的纯函数钉法、0600 O_EXCL 物化与清理(secret 纪律,真实文件系统
// 腿,不需要 sshd)。

import (
	"os"
	"path/filepath"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func validSession() SFTPSession {
	return SFTPSession{
		Host:           "backup.example.com",
		Port:           2222,
		Username:       "naslo-backup",
		RemotePath:     "/srv/restic/photos",
		IdentityFile:   "/var/lib/naslo/keys/backup_ed25519",
		KnownHostsFile: "/var/lib/naslo/ssh/known_hosts",
		HostAlias:      "naslo-photos",
	}
}

func TestSFTPSessionValidateFailClosed(t *testing.T) {
	if err := validSession().Validate(); err != nil {
		t.Fatalf("the canonical session must validate: %v", err)
	}
	cases := []struct {
		name string
		mut  func(s *SFTPSession)
	}{
		{"empty host", func(s *SFTPSession) { s.Host = "" }},
		{"host with credentials", func(s *SFTPSession) { s.Host = "user@evil.example" }},
		{"host with path", func(s *SFTPSession) { s.Host = "evil.example/pwn" }},
		{"host with space", func(s *SFTPSession) { s.Host = "evil example" }},
		{"flag-shaped host", func(s *SFTPSession) { s.Host = "-oProxyCommand=touch" }},
		{"host over 253", func(s *SFTPSession) { s.Host = strings.Repeat("a", 254) }},
		{"port zero", func(s *SFTPSession) { s.Port = 0 }},
		{"port out of range", func(s *SFTPSession) { s.Port = 65536 }},
		{"empty username", func(s *SFTPSession) { s.Username = "" }},
		{"username with colon", func(s *SFTPSession) { s.Username = "evil:/x" }},
		{"username with at", func(s *SFTPSession) { s.Username = "evil@x" }},
		{"relative remote path", func(s *SFTPSession) { s.RemotePath = "srv/restic" }},
		{"relative identity file", func(s *SFTPSession) { s.IdentityFile = "keys/id" }},
		{"empty known hosts", func(s *SFTPSession) { s.KnownHostsFile = "" }},
		{"alias with space", func(s *SFTPSession) { s.HostAlias = "evil alias" }},
		{"alias with quote", func(s *SFTPSession) { s.HostAlias = "evil'alias" }},
		{"alias flag-shaped", func(s *SFTPSession) { s.HostAlias = "-oProxyCommand=x" }},
	}
	for _, tc := range cases {
		s := validSession()
		tc.mut(&s)
		if err := s.Validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: must be schema-refused, got %v", tc.name, err)
		}
	}
}

func TestSFTPCompositionsAreDeterministic(t *testing.T) {
	s := validSession()
	if got, want := s.Location(), "sftp:naslo-backup@backup.example.com:/srv/restic/photos"; got != want {
		t.Fatalf("location = %q, want %q", got, want)
	}
	cfgPath := "/var/lib/naslo/sftp/restic-sftp-abc.config"
	opt, err := s.CommandOption(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	wantOpt := "sftp.command=ssh -F '" + cfgPath + "' 'naslo-photos' -s sftp"
	if opt != wantOpt {
		t.Fatalf("option = %q, want %q", opt, wantOpt)
	}
	opts, err := s.Options(cfgPath)
	if err != nil || len(opts) != 1 || opts[0] != wantOpt {
		t.Fatalf("options = %v %v", opts, err)
	}
	// A quote-bearing config path (which would split the restic token)
	// is refused.
	if _, err := s.CommandOption("/tmp/evil'cfg"); err == nil {
		t.Fatal("a quote-bearing config path must be refused")
	}
	text := s.ConfigText()
	for _, want := range []string{
		"Host naslo-photos\n",
		"    HostName backup.example.com\n",
		"    Port 2222\n",
		"    User naslo-backup\n",
		"    IdentityFile /var/lib/naslo/keys/backup_ed25519\n",
		"    IdentitiesOnly yes\n",
		"    UserKnownHostsFile /var/lib/naslo/ssh/known_hosts\n",
		"    StrictHostKeyChecking yes\n",
		"    BatchMode yes\n",
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("config text misses %q:\n%s", want, text)
		}
	}
}

// TestSFTPMaterialize0600: the session config lands 0600 via O_EXCL,
// re-materializing over an existing file is a typed refusal (never an
// overwrite of secret-bearing material), cleanup removes it, and the
// mode pin survives umask.
func TestSFTPMaterialize0600(t *testing.T) {
	dir := t.TempDir()
	s := validSession()
	path, cleanup, err := MaterializeConfig(dir, s)
	if err != nil {
		t.Fatal(err)
	}
	defer func() {
		if err := cleanup(); err != nil {
			t.Errorf("cleanup: %v", err)
		}
	}()
	if filepath.Dir(path) != dir || !strings.HasPrefix(filepath.Base(path), "restic-sftp-") {
		t.Fatalf("unexpected materialization path %q", path)
	}
	fi, err := os.Stat(path)
	if err != nil {
		t.Fatal(err)
	}
	if fi.Mode().Perm() != 0o600 {
		t.Fatalf("session config mode = %v, want 0600", fi.Mode().Perm())
	}
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if string(data) != s.ConfigText() {
		t.Fatalf("materialized config is not the session text:\n%s", data)
	}
	// O_EXCL: the existing path is a typed ALREADY_EXISTS refusal, and
	// the refusal must not touch the existing bytes.
	_, _, err = MaterializeConfig(dir, s)
	if !errs.Is(err, errs.CodeAlreadyExists) {
		t.Fatalf("re-materializing an existing config must refuse typed, got %v", err)
	}
	// A different session gets a different path (facts digest).
	other := validSession()
	other.Port = 22
	otherPath, otherCleanup, err := MaterializeConfig(dir, other)
	if err != nil {
		t.Fatal(err)
	}
	if otherPath == path {
		t.Fatal("distinct sessions must not collide on one path")
	}
	if err := otherCleanup(); err != nil {
		t.Fatal(err)
	}
	// Cleanup removes; a second cleanup is idempotent (post-removal
	// absence is not a failure).
	if err := cleanup(); err != nil {
		t.Fatalf("cleanup must be idempotent: %v", err)
	}
	if _, err := os.Stat(path); !os.IsNotExist(err) {
		t.Fatalf("the materialized secret must be removed: %v", err)
	}
	// Invalid sessions are refused before touching the filesystem.
	if _, _, err := MaterializeConfig(dir, SFTPSession{}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("an invalid session must be schema-refused, got %v", err)
	}
	if _, _, err := MaterializeConfig("relative/dir", s); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("a relative dir must be schema-refused, got %v", err)
	}
}
