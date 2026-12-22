package restic

// S3 会话族(naslo-dpt.5):typed 校验(凭据值永不回显)、位置组合的
// 纯函数钉法、ParseS3Location 语法门(真二进制钉死的三种规范形态)、
// Config.New 的缝一致性(凭据缝只在 s3: 位置合法,位置必须是缝的
// 规范组合)。真二进制×真 S3 服务的竖切在 s3_vertical_test.go。

import (
	"strings"
	"testing"

	"naslo/internal/errs"
	"naslo/internal/executil"
)

func validS3Session() S3Session {
	return S3Session{
		Endpoint:  "backup.objects.internal:9000",
		Bucket:    "naslo-photos",
		Prefix:    "restic/repo-1",
		AccessKey: "naslo-backup-key",
		SecretKey: "naslo-S3-secret-9x7q",
		UseTLS:    false,
	}
}

func TestS3SessionValidateFailClosed(t *testing.T) {
	if err := validS3Session().Validate(); err != nil {
		t.Fatalf("the canonical session must validate: %v", err)
	}
	cases := []struct {
		name string
		mut  func(s *S3Session)
	}{
		{"empty endpoint", func(s *S3Session) { s.Endpoint = "" }},
		{"endpoint with scheme", func(s *S3Session) { s.Endpoint = "http://backup.objects.internal" }},
		{"endpoint with credentials", func(s *S3Session) { s.Endpoint = "key@backup.objects.internal" }},
		{"endpoint with path", func(s *S3Session) { s.Endpoint = "backup.objects.internal/pwn" }},
		{"endpoint flag-shaped", func(s *S3Session) { s.Endpoint = "-oProxyCommand=touch" }},
		{"endpoint double port", func(s *S3Session) { s.Endpoint = "h:9000:9000" }},
		{"endpoint port zero", func(s *S3Session) { s.Endpoint = "h:0" }},
		{"endpoint port overflow", func(s *S3Session) { s.Endpoint = "h:65536" }},
		{"endpoint port non-numeric", func(s *S3Session) { s.Endpoint = "h:9000x" }},
		{"endpoint only port", func(s *S3Session) { s.Endpoint = ":9000" }},
		{"empty bucket", func(s *S3Session) { s.Bucket = "" }},
		{"bucket too short", func(s *S3Session) { s.Bucket = "ab" }},
		{"bucket too long", func(s *S3Session) { s.Bucket = strings.Repeat("a", 64) }},
		{"bucket uppercase", func(s *S3Session) { s.Bucket = "Naslo-Photos" }},
		{"bucket underscore", func(s *S3Session) { s.Bucket = "naslo_photos" }},
		{"bucket consecutive dots", func(s *S3Session) { s.Bucket = "naslo..photos" }},
		{"bucket leading dot", func(s *S3Session) { s.Bucket = ".naslo-photos" }},
		{"bucket trailing hyphen", func(s *S3Session) { s.Bucket = "naslo-photos-" }},
		{"prefix leading slash", func(s *S3Session) { s.Prefix = "/restic" }},
		{"prefix trailing slash", func(s *S3Session) { s.Prefix = "restic/" }},
		{"prefix dot segment", func(s *S3Session) { s.Prefix = "restic/./repo" }},
		{"prefix dotdot segment", func(s *S3Session) { s.Prefix = "restic/../pwn" }},
		{"prefix empty segment", func(s *S3Session) { s.Prefix = "restic//repo" }},
		{"prefix illegal byte", func(s *S3Session) { s.Prefix = "restic repo" }},
		{"empty access key", func(s *S3Session) { s.AccessKey = "" }},
		{"access key with space", func(s *S3Session) { s.AccessKey = "naslo backup" }},
		{"access key control byte", func(s *S3Session) { s.AccessKey = "naslo\x01key" }},
		{"empty secret key", func(s *S3Session) { s.SecretKey = "" }},
		{"secret key newline", func(s *S3Session) { s.SecretKey = "naslo\nsecret" }},
		{"secret key NUL", func(s *S3Session) { s.SecretKey = "naslo\x00secret" }},
	}
	for _, tc := range cases {
		s := validS3Session()
		tc.mut(&s)
		if err := s.Validate(); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%s: must be schema-refused, got %v", tc.name, err)
		}
	}
	// The secret value never crosses an error face.
	s := validS3Session()
	s.SecretKey = "naslo-S3-secret-9x7q"
	s.Bucket = "UPPER"
	if err := s.Validate(); err == nil || strings.Contains(err.Error(), s.SecretKey) {
		t.Fatalf("validate must refuse without echoing the secret, got %v", err)
	}
}

func TestS3LocationComposition(t *testing.T) {
	// 真二进制钉死的两种规范形态:非 TLS 必须显式 http:// scheme(裸
	// 形态被 restic 一律按 HTTPS 解释),TLS 形态无 scheme。
	http := validS3Session()
	if got, want := http.Location(), "s3:http://backup.objects.internal:9000/naslo-photos/restic/repo-1"; got != want {
		t.Fatalf("http location = %q, want %q", got, want)
	}
	tls := validS3Session()
	tls.UseTLS = true
	if got, want := tls.Location(), "s3:backup.objects.internal:9000/naslo-photos/restic/repo-1"; got != want {
		t.Fatalf("tls location = %q, want %q", got, want)
	}
	// No prefix → the bare bucket path.
	noPrefix := validS3Session()
	noPrefix.Prefix = ""
	if got, want := noPrefix.Location(), "s3:http://backup.objects.internal:9000/naslo-photos"; got != want {
		t.Fatalf("no-prefix location = %q, want %q", got, want)
	}
	// The location never carries credential material.
	loc := http.Location()
	for _, secret := range []string{http.AccessKey, http.SecretKey} {
		if strings.Contains(loc, secret) {
			t.Fatalf("location %q carries credential material", loc)
		}
	}
}

func TestParseS3Location(t *testing.T) {
	// The three pinned canonical forms round-trip into addressing facts
	// (credentials never parse out — they do not live in locations).
	cases := []struct {
		loc  string
		want S3Facts
	}{
		{"s3:http://h.test:9000/bkt", S3Facts{Endpoint: "h.test:9000", Bucket: "bkt", UseTLS: false}},
		{"s3:http://h.test:9000/bkt/p/r", S3Facts{Endpoint: "h.test:9000", Bucket: "bkt", Prefix: "p/r", UseTLS: false}},
		{"s3:h.test/bkt", S3Facts{Endpoint: "h.test", Bucket: "bkt", UseTLS: true}},
		{"s3:https://h.test/bkt/r", S3Facts{Endpoint: "h.test", Bucket: "bkt", Prefix: "r", UseTLS: true}},
	}
	for _, tc := range cases {
		got, err := ParseS3Location(tc.loc)
		if err != nil {
			t.Errorf("%q: unexpected refusal: %v", tc.loc, err)
			continue
		}
		if got != tc.want {
			t.Errorf("%q: facts = %+v, want %+v", tc.loc, got, tc.want)
		}
	}
	bad := []string{
		"", "/local/repo", "sftp:u@h:/srv",
		"s3:",                        // no body
		"s3:h.test",                  // no bucket
		"s3:http://h.test:9000/",     // no bucket
		"s3:http://key:secret@h/bkt", // credential face
		"s3:h.test/bkt?prenos=1",     // query face
		"s3:h.test/bkt#frag",         // fragment face
		"s3:h test/bkt",              // whitespace
		"s3:h.test//bkt",             // empty path segment
		"s3:h.test/bkt//p",           // empty prefix segment
		"s3:h.test/UPPER",            // bucket grammar
		"s3:h.test/bkt/../pwn",       // dotdot segment
		"s3:h.test:65536/bkt",        // port grammar
		"s3:/local/repo",             // local path shaped
	}
	for _, loc := range bad {
		if _, err := ParseS3Location(loc); !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("%q: must be schema-refused, got %v", loc, err)
		}
	}
}

func TestS3ConfigSeamCoherence(t *testing.T) {
	s := validS3Session()
	pw := "repo-password"
	// The canonical composition is accepted.
	r, err := New(Config{Location: s.Location(), Password: pw, S3: &s})
	if err != nil {
		t.Fatalf("canonical S3 config refused: %v", err)
	}
	if r.Location() != s.Location() {
		t.Fatalf("location wiring lost: %q", r.Location())
	}
	// An s3: location without the credential seam is a typed pre-spawn
	// refusal (no anonymous repository, never a degraded run).
	if _, err := New(Config{Location: s.Location(), Password: pw}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("s3 location without seam must refuse typed, got %v", err)
	}
	// The seam is only valid on an s3: location.
	if _, err := New(Config{Location: "/srv/repo", Password: pw, S3: &s}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("seam on a local location must refuse typed, got %v", err)
	}
	// A non-canonical location (UseTLS flip) is a coherence refusal: the
	// argv face and the credential env must describe the same repository.
	flipped := s
	flipped.UseTLS = true
	if _, err := New(Config{Location: flipped.Location(), Password: pw, S3: &s}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("non-canonical location must refuse typed, got %v", err)
	}
	// An invalid session is refused before anything else.
	invalid := validS3Session()
	invalid.Bucket = "UPPER"
	if _, err := New(Config{Location: invalid.Location(), Password: pw, S3: &invalid}); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("invalid seam must refuse typed, got %v", err)
	}
}

// TestS3EnvIsTheOnlyCredentialChannel: the session env face carries the
// resolved pair under exactly the two whitelisted keys and nothing else;
// the location and the session's argv face never see credential material.
func TestS3EnvIsTheOnlyCredentialChannel(t *testing.T) {
	s := validS3Session()
	env := s.Env()
	if len(env) != 2 ||
		env[0] != envS3AccessKeyID+"="+s.AccessKey ||
		env[1] != envS3SecretAccessKey+"="+s.SecretKey {
		t.Fatalf("session env face is not the whitelisted pair: %v", env)
	}
	loc := s.Location()
	if strings.Contains(loc, s.AccessKey) || strings.Contains(loc, s.SecretKey) {
		t.Fatal("credential material must never reach the location face")
	}
	// No builder of ANY repository-bound class leaks the pair into argv
	// (argv is world-readable in /proc/<pid>/cmdline).
	locArg := s.Location()
	argvs := [][]string{
		InitArgs(locArg, "/srv/cache"),
		BackupArgs(locArg, "/srv/cache", []string{"naslo:point:u1"}, "/srv/src"),
		SnapshotsArgs(locArg, "", []string{"naslo:point:u1"}),
		LsArgs(locArg, "", fullID('a')),
		CatConfigArgs(locArg, ""),
		RestoreArgs(locArg, "", fullID('b'), "/srv/target", nil),
		ForgetArgs(locArg, "", []string{fullID('c')}),
		PruneArgs(locArg, ""),
		CheckArgs(locArg, "", true),
	}
	for i, argv := range argvs {
		for _, el := range argv {
			if strings.Contains(el, s.AccessKey) || strings.Contains(el, s.SecretKey) {
				t.Fatalf("builder %d leaks S3 credential material into argv element %q", i, el)
			}
		}
	}
}

// TestS3CredentialsRideEnvWhitelistOnly: the REAL child sees the resolved
// pair via the class env whitelist while host-process canary values never
// cross (the NX-0355 minimal explicit environment, S3 face).
func TestS3CredentialsRideEnvWhitelistOnly(t *testing.T) {
	t.Setenv(envS3AccessKeyID, "host-canary-access-must-not-inherit")
	t.Setenv(envS3SecretAccessKey, "host-canary-secret-must-not-inherit")
	t.Setenv("RESTIC_HOST_CANARY", "must-not-inherit")
	res, err := executil.Run(t.Context(), "test.restic-env-s3", nil, []string{
		envS3AccessKeyID + "=request-access",
		envS3SecretAccessKey + "=request-secret",
	})
	if err != nil {
		t.Fatal(err)
	}
	child := map[string]string{}
	for _, line := range strings.Split(string(res.Stdout), "\n") {
		if k, v, ok := strings.Cut(line, "="); ok && k != "" {
			child[k] = v
		}
	}
	if child[envS3AccessKeyID] != "request-access" || child[envS3SecretAccessKey] != "request-secret" {
		t.Fatalf("the resolved pair must cross via the env whitelist, child env: %v", child)
	}
	for _, canary := range []string{"host-canary-access-must-not-inherit", "host-canary-secret-must-not-inherit"} {
		for k, v := range child {
			if v == canary {
				t.Fatalf("host-process canary value leaked into the certified child as %s", k)
			}
		}
	}
	// A key outside the class whitelist is refused pre-spawn.
	if _, err := executil.Run(t.Context(), "test.restic-env-s3", nil,
		[]string{"SOME_SECRET=value"}); err == nil {
		t.Fatal("unwhitelisted env key must be refused")
	}
}
