package support

// bundle_test.go — 注册来源制收集器钉测(identity-security.md §5 第 1
// 条)+ NX-0508③ 移植:TestSourceErrorTextIsRedacted 与
// TestBundleLintRefusesRawErrorFacts。

import (
	"context"
	"errors"
	"strings"
	"sync"
	"testing"
	"time"

	"naslo/internal/errs"
)

// fakeClock 是导出面共用的注入时钟(TTL 边界不 sleep)。
type fakeClock struct {
	mu sync.Mutex
	t  time.Time
}

func newFakeClock(start time.Time) *fakeClock { return &fakeClock{t: start} }

func (c *fakeClock) Now() time.Time {
	c.mu.Lock()
	defer c.mu.Unlock()
	return c.t
}

func (c *fakeClock) Advance(d time.Duration) {
	c.mu.Lock()
	defer c.mu.Unlock()
	c.t = c.t.Add(d)
}

func TestRegisterRejectsBadConfiguration(t *testing.T) {
	cases := []struct {
		name string
		run  func(b *Builder)
	}{
		{"duplicate name", func(b *Builder) {
			b.Register("src", func(context.Context, Level) (Content, error) { return nil, nil })
			b.Register("src", func(context.Context, Level) (Content, error) { return nil, nil })
		}},
		{"empty name", func(b *Builder) {
			b.Register("", func(context.Context, Level) (Content, error) { return nil, nil })
		}},
		{"nil function", func(b *Builder) {
			b.Register("src", nil)
		}},
	}
	for _, c := range cases {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: Register did not panic; configuration bugs must fail the first test run", c.name)
				}
			}()
			c.run(NewBuilder())
		}()
	}
}

func TestBuildPerSourceHonestTriState(t *testing.T) {
	b := NewBuilder()
	b.Register("ok-src", func(context.Context, Level) (Content, error) {
		return Content{"version": "1.2.3"}, nil
	})
	b.Register("failed-src", func(context.Context, Level) (Content, error) {
		return nil, errors.New("smartctl exited 4")
	})
	b.Register("withheld-src", func(context.Context, Level) (Content, error) {
		return nil, Withheld("UPS absent")
	})
	b.Register("panic-src", func(context.Context, Level) (Content, error) {
		panic("collector exploded")
	})
	doc, err := b.Build(context.Background(), LevelBasic)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	text := string(doc)
	for _, want := range []string{
		`"name":"ok-src"`, `"status":"ok"`, `"version":"1.2.3"`,
		`"name":"failed-src"`, `"status":"failed"`, `"error":"smartctl exited 4"`,
		`"name":"withheld-src"`, `"status":"withheld"`, `"reason":"UPS absent"`,
		`"name":"panic-src"`, `"status":"failed"`, `"error":"collector exploded"`,
	} {
		if !strings.Contains(text, want) {
			t.Errorf("bundle missing %s\ndoc: %s", want, text)
		}
	}
	// 一个来源挂了,包仍有价值:ok 来源的内容仍在包里。
	if !strings.Contains(text, "ok-src") || !strings.Contains(text, "failed-src") {
		t.Fatal("per-source entries vanished")
	}
}

func TestSourceErrorTextIsRedacted(t *testing.T) {
	// NX-0508③ 移植:失败来源的 raw 路径/IP 绝不进包;Build 是唯一
	// 合成点,mask 在那里发生。
	b := NewBuilder()
	b.Register("files", func(context.Context, Level) (Content, error) {
		return nil, errors.New("open " + rawPathFixture + ": permission denied")
	})
	b.Register("net", func(context.Context, Level) (Content, error) {
		return nil, errors.New("dial tcp " + rawIP4Fixture + ":9100: connect: connection refused")
	})
	for _, level := range []Level{LevelBasic, LevelAdmin} {
		doc, err := b.Build(context.Background(), level)
		if err != nil {
			t.Fatalf("level %s: build: %v", level, err)
		}
		text := string(doc)
		// 阳性对照:文档确实带着 failed 来源的条目(扫描器读真字节)。
		if !strings.Contains(text, `"status":"failed"`) {
			t.Fatalf("level %s: fixture entries missing from document", level)
		}
		for _, raw := range []string{rawPathFixture, rawIP4Fixture} {
			if strings.Contains(text, raw) {
				t.Errorf("level %s: bundle carries raw %q from a failed source", level, raw)
			}
		}
		if !strings.Contains(text, "<path>") || !strings.Contains(text, "<ip>") {
			t.Errorf("level %s: masked placeholders missing from failed entries", level)
		}
	}
}

func TestWithheldReasonIsMasked(t *testing.T) {
	b := NewBuilder()
	b.Register("sneaky", func(context.Context, Level) (Content, error) {
		return nil, Withheld("config missing at " + rawPathFixture)
	})
	doc, err := b.Build(context.Background(), LevelBasic)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	text := string(doc)
	if strings.Contains(text, rawPathFixture) {
		t.Fatal("withheld reason carries a raw path")
	}
	if !strings.Contains(text, "<path>") {
		t.Fatal("withheld reason was not masked")
	}
}

func TestBuildRejectsInvalidLevel(t *testing.T) {
	b := NewBuilder()
	b.Register("x", func(context.Context, Level) (Content, error) { return Content{}, nil })
	if _, err := b.Build(context.Background(), Level("verbose")); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("invalid level err = %v, want SCHEMA_INVALID", err)
	}
}

func TestBuildAdminLevelShowsFinerForms(t *testing.T) {
	b := NewBuilder()
	b.Register("paths", func(context.Context, Level) (Content, error) {
		return Content{"log": RedactPath(rawPathFixture)}, nil
	})
	basic, err := b.Build(context.Background(), LevelBasic)
	if err != nil {
		t.Fatalf("basic build: %v", err)
	}
	admin, err := b.Build(context.Background(), LevelAdmin)
	if err != nil {
		t.Fatalf("admin build: %v", err)
	}
	if strings.Contains(string(basic), "notes.txt") {
		t.Fatal("basic level shows the admin form")
	}
	if !strings.Contains(string(admin), "notes.txt") {
		t.Fatal("admin level does not show the basename form")
	}
	if !strings.Contains(string(basic), `"level":"basic"`) || !strings.Contains(string(admin), `"level":"admin"`) {
		t.Fatal("document does not carry its own level")
	}
}

func TestBuildUnrenderableContentDegradesOneSourceOnly(t *testing.T) {
	// 非法值类型:该来源诚实落 failed(固定短语),其余来源与整包
	// 不受影响,lint 仍扫最终字节。
	b := NewBuilder()
	b.Register("broken", func(context.Context, Level) (Content, error) {
		return Content{"bad": struct{ X int }{X: 1}}, nil
	})
	b.Register("good", func(context.Context, Level) (Content, error) {
		return Content{"n": int64(1)}, nil
	})
	doc, err := b.Build(context.Background(), LevelBasic)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	text := string(doc)
	if !strings.Contains(text, `"name":"broken"`) || !strings.Contains(text, "internal: source content is not renderable") {
		t.Errorf("broken source not honestly failed:\n%s", text)
	}
	if !strings.Contains(text, `"name":"good"`) {
		t.Fatal("sibling source vanished")
	}
}

func TestIsWithheldClassification(t *testing.T) {
	plain := errors.New("plain")
	if IsWithheld(plain) {
		t.Fatal("plain error classified as withheld")
	}
	w := Withheld("reason")
	if !IsWithheld(w) {
		t.Fatal("withheld error not classified")
	}
	if got := WithheldReason(w); got != "reason" {
		t.Fatalf("reason = %q", got)
	}
	if WithheldReason(plain) != "" || WithheldReason(nil) != "" {
		t.Fatal("non-withheld must carry no reason")
	}
}

// ---- 档位通道与跨域合并(naslo-uhpp)------------------------------------

func TestRegisterDomainRejectsBadConfiguration(t *testing.T) {
	cases := []struct {
		name string
		run  func(b *Builder)
	}{
		{"duplicate name", func(b *Builder) {
			b.RegisterDomain("core", func(context.Context, Level) ([]CollectedEntry, error) { return nil, nil })
			b.RegisterDomain("core", func(context.Context, Level) ([]CollectedEntry, error) { return nil, nil })
		}},
		{"empty name", func(b *Builder) {
			b.RegisterDomain("", func(context.Context, Level) ([]CollectedEntry, error) { return nil, nil })
		}},
		{"nil function", func(b *Builder) {
			b.RegisterDomain("core", nil)
		}},
	}
	for _, c := range cases {
		func() {
			defer func() {
				if recover() == nil {
					t.Errorf("%s: RegisterDomain did not panic; configuration bugs must fail the first test run", c.name)
				}
			}()
			c.run(NewBuilder())
		}()
	}
}

// TestCollectCarriesLevelAndRendersPerLevel 钉档位通道的两半:
//   - SourceFunc 收到请求档位(跨域通道把 level 送到收集侧的契约);
//   - Collect 的 content 已按档渲染(RedactedField 定格为 Form(level))
//     ——跨域通道上只有最终形态,RedactedField 本体不跨进程。
func TestCollectCarriesLevelAndRendersPerLevel(t *testing.T) {
	b := NewBuilder()
	var seen Level
	b.Register("probe", func(_ context.Context, level Level) (Content, error) {
		seen = level
		return Content{"log": RedactPath(rawPathFixture)}, nil
	})
	basic, err := b.Collect(context.Background(), LevelBasic)
	if err != nil {
		t.Fatalf("collect basic: %v", err)
	}
	if seen != LevelBasic {
		t.Fatalf("source saw level %q, want basic", seen)
	}
	if len(basic) != 1 || basic[0].Name != "probe" || basic[0].Status != SourceOK {
		t.Fatalf("basic entries = %+v, want one ok probe entry", basic)
	}
	if basic[0].Content["log"] != "<path>" {
		t.Fatalf("basic content = %+v, want the fully redacted form (the channel must never carry the field itself)", basic[0].Content)
	}
	admin, err := b.Collect(context.Background(), LevelAdmin)
	if err != nil {
		t.Fatalf("collect admin: %v", err)
	}
	if seen != LevelAdmin || admin[0].Content["log"] != "notes.txt" {
		t.Fatalf("admin collect: seen=%q content=%+v, want the requested level and the basename form", seen, admin[0].Content)
	}
	if _, err := b.Collect(context.Background(), Level("verbose")); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Fatalf("invalid level collect err = %v, want SCHEMA_INVALID", err)
	}
}

func TestCollectPerSourceHonestTriState(t *testing.T) {
	b := NewBuilder()
	b.Register("ok-src", func(context.Context, Level) (Content, error) {
		return Content{"version": "1.2.3"}, nil
	})
	b.Register("failed-src", func(context.Context, Level) (Content, error) {
		return nil, errors.New("open " + rawPathFixture + ": permission denied")
	})
	b.Register("withheld-src", func(context.Context, Level) (Content, error) {
		return nil, Withheld("UPS absent")
	})
	entries, err := b.Collect(context.Background(), LevelBasic)
	if err != nil {
		t.Fatalf("collect: %v", err)
	}
	if len(entries) != 3 {
		t.Fatalf("entries = %d, want 3", len(entries))
	}
	if entries[0].Status != SourceOK || entries[0].Content["version"] != "1.2.3" {
		t.Fatalf("ok entry = %+v", entries[0])
	}
	if entries[1].Status != SourceFailed || entries[1].ErrText != "open <path>: permission denied" {
		t.Fatalf("failed entry = %+v, want the masked text", entries[1])
	}
	if entries[2].Status != SourceWithheld || entries[2].Reason != "UPS absent" {
		t.Fatalf("withheld entry = %+v", entries[2])
	}
}

// TestBuildMergesDomainEntries 钉出口合并:域条目带 <domain>/ 前缀并入
// 来源列表,排在本地条目之后;域条目的 RedactedField(同进程注册的域
// 源)仍按请求档渲染——渲染 choke 对域条目同样成立。
func TestBuildMergesDomainEntries(t *testing.T) {
	b := NewBuilder()
	b.Register("version", func(context.Context, Level) (Content, error) {
		return Content{"version": "2.0.0"}, nil
	})
	b.RegisterDomain("core", func(_ context.Context, level Level) ([]CollectedEntry, error) {
		return []CollectedEntry{
			{Name: "ledger", Status: SourceOK, Content: Content{"path": RedactPath(rawPathFixture)}},
			{Name: "quiet", Status: SourceWithheld, Reason: "feature disabled"},
		}, nil
	})
	basic, err := b.Build(context.Background(), LevelBasic)
	if err != nil {
		t.Fatalf("build basic: %v", err)
	}
	text := string(basic)
	for _, want := range []string{
		`"name":"version"`, `"name":"core/ledger"`, `"path":"<path>"`,
		`"name":"core/quiet"`, `"status":"withheld"`, `"reason":"feature disabled"`,
	} {
		if !strings.Contains(text, want) {
			t.Fatalf("bundle missing %s\ndoc: %s", want, text)
		}
	}
	if strings.Contains(text, "notes.txt") {
		t.Fatal("domain entry leaked the admin form at basic level")
	}
	admin, err := b.Build(context.Background(), LevelAdmin)
	if err != nil {
		t.Fatalf("build admin: %v", err)
	}
	if !strings.Contains(string(admin), `"path":"notes.txt"`) {
		t.Fatalf("admin bundle does not show the domain entry's finer form:\n%s", admin)
	}
}

// TestBuildDomainFailureRefusesWholeBundle 钉三态:域收集失败=整包
// typed 拒绝(通道错误逐字透传),绝不降级成单域包伪装完整。
func TestBuildDomainFailureRefusesWholeBundle(t *testing.T) {
	b := NewBuilder()
	b.Register("version", func(context.Context, Level) (Content, error) {
		return Content{"version": "2.0.0"}, nil
	})
	b.RegisterDomain("core", func(context.Context, Level) ([]CollectedEntry, error) {
		return nil, errs.E(errs.CodeServerBusy, "support coordination: the core is unreachable")
	})
	doc, err := b.Build(context.Background(), LevelBasic)
	if err == nil || !errs.Is(err, errs.CodeServerBusy) {
		t.Fatalf("build err = %v, want typed SERVER_BUSY refusal", err)
	}
	if doc != nil {
		t.Fatalf("a refused bundle must produce no bytes, got %d", len(doc))
	}
}

func TestBuildDomainEntryShapeBreaches(t *testing.T) {
	t.Run("status outside the vocabulary degrades one entry", func(t *testing.T) {
		b := NewBuilder()
		b.RegisterDomain("core", func(context.Context, Level) ([]CollectedEntry, error) {
			return []CollectedEntry{
				{Name: "ghost", Status: "secret"},
				{Name: "real", Status: SourceOK, Content: Content{"n": int64(1)}},
			}, nil
		})
		doc, err := b.Build(context.Background(), LevelBasic)
		if err != nil {
			t.Fatalf("build: %v", err)
		}
		text := string(doc)
		if !strings.Contains(text, `"name":"core/ghost"`) ||
			!strings.Contains(text, `"error":"internal: source status outside the vocabulary"`) {
			t.Fatalf("out-of-vocabulary entry not honestly failed:\n%s", text)
		}
		if !strings.Contains(text, `"name":"core/real"`) {
			t.Fatal("sibling domain entry vanished")
		}
	})
	t.Run("empty entry name is a typed refusal", func(t *testing.T) {
		b := NewBuilder()
		b.RegisterDomain("core", func(context.Context, Level) ([]CollectedEntry, error) {
			return []CollectedEntry{{Status: SourceOK, Content: Content{}}}, nil
		})
		if _, err := b.Build(context.Background(), LevelBasic); !errs.Is(err, errs.CodeInternal) {
			t.Fatalf("build err = %v, want typed INTERNAL (contract shape breach)", err)
		}
	})
}

// TestBuildMasksForeignErrorText 钉 choke 点保真:域条目的 error/reason
// 文本即使绕过通道对端的预掩,也在 Build 的合并点被掩掉——域外文本进
// 文档的唯一通道仍经过同一条线。
func TestBuildMasksForeignErrorText(t *testing.T) {
	b := NewBuilder()
	b.RegisterDomain("core", func(context.Context, Level) ([]CollectedEntry, error) {
		return []CollectedEntry{
			{Name: "failing", Status: SourceFailed, ErrText: "read " + rawPathFixture + " via " + rawIP4Fixture},
			{Name: "declining", Status: SourceWithheld, Reason: "config missing at " + rawPathFixture},
		}, nil
	})
	doc, err := b.Build(context.Background(), LevelBasic)
	if err != nil {
		t.Fatalf("build: %v", err)
	}
	text := string(doc)
	for _, raw := range []string{rawPathFixture, rawIP4Fixture} {
		if strings.Contains(text, raw) {
			t.Fatalf("bundle carries raw %q from a domain entry", raw)
		}
	}
	if !strings.Contains(text, `<path>`) || !strings.Contains(text, `<ip>`) {
		t.Fatalf("masked placeholders missing from domain entries:\n%s", text)
	}
}
