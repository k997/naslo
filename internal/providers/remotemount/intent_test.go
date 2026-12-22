package remotemount

// 意图面词形闸的单测:全部在效果之前拒绝,词表外的输入没有一条能活着
// 走到 argv(build_test.go 另以策略层互钉)。

import (
	"errors"
	"strings"
	"testing"

	"naslo/internal/errs"
)

func nfsIntent() Intent {
	return Intent{Protocol: ProtocolNFS, Server: "192.168.77.11", Export: "/srv/data", MountPoint: "/mnt/data"}
}

func cifsIntent() Intent {
	return Intent{Protocol: ProtocolCIFS, Server: "192.168.77.11", Export: "share",
		UserName: "naslo", Credential: "vault://keys/cifs-naslo", MountPoint: "/mnt/share"}
}

func wantSchemaInvalid(t *testing.T, err error) {
	t.Helper()
	var e *errs.Error
	if !errors.As(err, &e) || e.Code != errs.CodeSchemaInvalid {
		t.Fatalf("want SCHEMA_INVALID, got %v", err)
	}
}

func TestIntentValidateNFS(t *testing.T) {
	if err := nfsIntent().Validate(); err != nil {
		t.Fatalf("valid nfs intent refused: %v", err)
	}
	cases := map[string]Intent{
		"unknown protocol":  {Protocol: "cephfs", Server: "srv", Export: "/x", MountPoint: "/m"},
		"empty protocol":    {Server: "srv", Export: "/x", MountPoint: "/m"},
		"empty server":      {Protocol: ProtocolNFS, Export: "/x", MountPoint: "/m"},
		"server with colon": {Protocol: ProtocolNFS, Server: "[::1]:2049", Export: "/x", MountPoint: "/m"},
		"server whitespace": {Protocol: ProtocolNFS, Server: "srv bad", Export: "/x", MountPoint: "/m"},
		"server flag form":  {Protocol: ProtocolNFS, Server: "-o", Export: "/x", MountPoint: "/m"},
		"export relative":   {Protocol: ProtocolNFS, Server: "srv", Export: "srv/data", MountPoint: "/m"},
		"export dotdot":     {Protocol: ProtocolNFS, Server: "srv", Export: "/srv/../etc", MountPoint: "/m"},
		"export dot":        {Protocol: ProtocolNFS, Server: "srv", Export: "/srv/./data", MountPoint: "/m"},
		"export injection":  {Protocol: ProtocolNFS, Server: "srv", Export: "/srv/a b", MountPoint: "/m"},
		"export empty":      {Protocol: ProtocolNFS, Server: "srv", MountPoint: "/m"},
		"nfs with username": {Protocol: ProtocolNFS, Server: "srv", Export: "/x", UserName: "naslo", MountPoint: "/m"},
		"nfs with secret":   {Protocol: ProtocolNFS, Server: "srv", Export: "/x", Credential: "vault://k", MountPoint: "/m"},
		"relative mount":    {Protocol: ProtocolNFS, Server: "srv", Export: "/x", MountPoint: "mnt/data"},
		"empty mount":       {Protocol: ProtocolNFS, Server: "srv", Export: "/x"},
		"bad option":        {Protocol: ProtocolNFS, Server: "srv", Export: "/x", MountPoint: "/m", Options: []string{"injected,arg"}},
	}
	for name, it := range cases {
		t.Run(name, func(t *testing.T) {
			wantSchemaInvalid(t, it.Validate())
		})
	}
}

func TestIntentValidateCIFS(t *testing.T) {
	if err := cifsIntent().Validate(); err != nil {
		t.Fatalf("valid cifs intent refused: %v", err)
	}
	cases := map[string]Intent{
		"share empty":        {Protocol: ProtocolCIFS, Server: "srv", UserName: "u", Credential: "vault://k", MountPoint: "/m"},
		"share path form":    {Protocol: ProtocolCIFS, Server: "srv", Export: "a/b", UserName: "u", Credential: "vault://k", MountPoint: "/m"},
		"share dot":          {Protocol: ProtocolCIFS, Server: "srv", Export: ".", UserName: "u", Credential: "vault://k", MountPoint: "/m"},
		"share whitespace":   {Protocol: ProtocolCIFS, Server: "srv", Export: "a b", UserName: "u", Credential: "vault://k", MountPoint: "/m"},
		"username empty":     {Protocol: ProtocolCIFS, Server: "srv", Export: "share", Credential: "vault://k", MountPoint: "/m"},
		"username injection": {Protocol: ProtocolCIFS, Server: "srv", Export: "share", UserName: "u;p", Credential: "vault://k", MountPoint: "/m"},
		"credential empty":   {Protocol: ProtocolCIFS, Server: "srv", Export: "share", UserName: "u", MountPoint: "/m"},
		"credential space":   {Protocol: ProtocolCIFS, Server: "srv", Export: "share", UserName: "u", Credential: "vault://k p", MountPoint: "/m"},
		"credential newline": {Protocol: ProtocolCIFS, Server: "srv", Export: "share", UserName: "u", Credential: "vault://k\npass", MountPoint: "/m"},
	}
	for name, it := range cases {
		t.Run(name, func(t *testing.T) {
			wantSchemaInvalid(t, it.Validate())
		})
	}
}

func TestIntentSourceRendering(t *testing.T) {
	if got := nfsIntent().Source(); got != "192.168.77.11:/srv/data" {
		t.Fatalf("nfs source %q", got)
	}
	if got := cifsIntent().Source(); got != "//192.168.77.11/share" {
		t.Fatalf("cifs source %q", got)
	}
}

func TestIntentSecretValidated(t *testing.T) {
	if !cifsIntent().SecretValidated() {
		t.Fatal("cifs intent with a reference must be secret-validated")
	}
	if nfsIntent().SecretValidated() {
		t.Fatal("nfs intent must never be secret-validated")
	}
}

func TestIntentSecretRefBound(t *testing.T) {
	long := strings.Repeat("a", 257)
	wantSchemaInvalid(t, SecretRef(long).validate())
	if err := SecretRef(strings.Repeat("a", 256)).validate(); err != nil {
		t.Fatalf("256-byte reference refused: %v", err)
	}
}

func TestNormalizeMountPoint(t *testing.T) {
	got, err := normalizeMountPoint("  /mnt/data/  ")
	if err != nil || got != "/mnt/data" {
		t.Fatalf("normalize = %q, %v", got, err)
	}
	if _, err := normalizeMountPoint("mnt/data"); err == nil {
		t.Fatal("relative mount point accepted")
	}
	if _, err := normalizeMountPoint("   "); err == nil {
		t.Fatal("blank mount point accepted")
	}
}

func TestOptionVocabulary(t *testing.T) {
	ok := map[string][]string{
		"nfs bare":         {"ro", "hard", "noatime", "proto=tcp"},
		"nfs vers enum":    {"vers=3", "vers=4.1", "vers=4.2"},
		"nfs keyed number": {"timeo=600", "retrans=2", "port=2049"},
		"cifs bare":        {"soft", "iocharset=utf8", "noexec"},
		"cifs vers enum":   {"vers=2.1", "vers=3.0", "vers=3.1.1"},
		"cifs modes":       {"file_mode=0755", "dir_mode=755", "uid=0", "gid=4294967294"},
		"empty":            nil,
	}
	for name, opts := range ok {
		for _, p := range []Protocol{ProtocolNFS, ProtocolCIFS} {
			if p == ProtocolNFS && strings.HasPrefix(name, "cifs") {
				continue
			}
			if p == ProtocolCIFS && strings.HasPrefix(name, "nfs") {
				continue
			}
			if err := validateOptions(p, opts); err != nil {
				t.Fatalf("%s/%s refused: %v", name, p, err)
			}
		}
	}
	bad := map[string]struct {
		p    Protocol
		opts []string
	}{
		"nfs vers 4":          {ProtocolNFS, []string{"vers=4"}},
		"nfs vers 4.0":        {ProtocolNFS, []string{"vers=4.0"}},
		"nfs timeo zero":      {ProtocolNFS, []string{"timeo=0"}},
		"nfs timeo overflow":  {ProtocolNFS, []string{"timeo=99999999999"}},
		"nfs timeo negative":  {ProtocolNFS, []string{"timeo=-1"}},
		"nfs unknown key":     {ProtocolNFS, []string{"context=system_u"}},
		"nfs secret in opts":  {ProtocolNFS, []string{"sec=krb5"}},
		"cifs vers 1.0":       {ProtocolCIFS, []string{"vers=1.0"}},
		"cifs pass injection": {ProtocolCIFS, []string{"pass=x"}},
		"cifs cred injection": {ProtocolCIFS, []string{"credentials=/etc/creds"}},
		"cifs bad mode":       {ProtocolCIFS, []string{"file_mode=0999"}},
		"cifs bad gid":        {ProtocolCIFS, []string{"gid=-1"}},
		"empty member":        {ProtocolNFS, []string{""}},
		"unknown bare":        {ProtocolCIFS, []string{"auto"}},
	}
	for name, c := range bad {
		if err := validateOptions(c.p, c.opts); err == nil {
			t.Fatalf("%s accepted", name)
		} else {
			wantSchemaInvalid(t, err)
		}
	}
}

func TestRenderOptionsPreservesOrder(t *testing.T) {
	got := renderOptions([]string{"ro", "vers=3", "hard"})
	if got != "ro,vers=3,hard" {
		t.Fatalf("rendered %q", got)
	}
	if renderOptions(nil) != "" {
		t.Fatal("empty options must render empty (no -o)")
	}
}
