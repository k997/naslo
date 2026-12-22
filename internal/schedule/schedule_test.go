package schedule

// schedule_test.go — 共享 slot 数学的钉测(naslo-2p7)。三域既有测试
// (sync/protection/system schedule_test.go)继续在各自包内钉同样的数学;
// 这里钉的是共享包自身的形状:词汇封闭、slot 边界、存储词读形与
// ParseStored 的域名词注入(拒绝文本以调用方的名词开头)。

import (
	"encoding/json"
	"strings"
	"testing"
	"time"

	"naslo/internal/errs"
)

func TestValidateVocabulary(t *testing.T) {
	valid := []string{
		"",      // manual-only(零值)
		"00:00", // midnight UTC
		"23:59", // last minute
		"09:05",
	}
	for _, word := range valid {
		if err := (Schedule{DailyAtUTC: word}).Validate(); err != nil {
			t.Errorf("Validate(%q) = %v, want nil", word, err)
		}
	}
	invalid := []string{
		"0:00",     // unpadded hour
		"24:00",    // hour out of range
		"12:60",    // minute out of range
		"12:00:00", // seconds face
		"0900",     // no face separator
		"ab:cd",    // not digits
	}
	for _, word := range invalid {
		if err := (Schedule{DailyAtUTC: word}).Validate(); err == nil {
			t.Errorf("Validate(%q) accepted", word)
		} else if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("Validate(%q) = %v, want typed SCHEMA_INVALID", word, err)
		}
	}
}

func TestLatestDueSlot(t *testing.T) {
	if _, due := (Schedule{}).LatestDueSlot(time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)); due {
		t.Fatal("manual schedule produced a slot")
	}

	daily := Schedule{DailyAtUTC: "03:00"}
	cases := []struct {
		now  time.Time
		want string
	}{
		// 未到期:今天的点火时刻未到,最近到期 slot 是昨天。
		{time.Date(2026, 10, 5, 2, 59, 59, 0, time.UTC), "20261004"},
		// 到期:点火时刻当天 slot 到期。
		{time.Date(2026, 10, 5, 3, 0, 0, 0, time.UTC), "20261005"},
		{time.Date(2026, 10, 5, 23, 59, 0, 0, time.UTC), "20261005"},
		// 零点边界。
		{time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), "20261004"},
		// 月/年边界。
		{time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), "20251231"},
		{time.Date(2026, 3, 1, 2, 0, 0, 0, time.UTC), "20260228"},
		// 错过窗口:停机一周仍恰见一个到期 slot(最多补 1 次)。
		{time.Date(2026, 10, 12, 9, 0, 0, 0, time.UTC), "20261012"},
	}
	for _, c := range cases {
		got, due := daily.LatestDueSlot(c.now)
		if !due {
			t.Fatalf("daily schedule reported no due slot at %s", c.now)
		}
		if got != c.want {
			t.Errorf("LatestDueSlot(%s) = %s, want %s", c.now, got, c.want)
		}
	}

	// 非 UTC 输入按 UTC 墙钟投影(§10:宿主 timezone 不改变日程语义)。
	east := time.FixedZone("UTC+8", 8*60*60)
	got, _ := daily.LatestDueSlot(time.Date(2026, 10, 5, 10, 59, 0, 0, east)) // 02:59Z
	if got != "20261004" {
		t.Errorf("LatestDueSlot(02:59Z via UTC+8) = %s, want 20261004", got)
	}
}

func TestSlotOfTimeAndWellFormed(t *testing.T) {
	if got := SlotOfTime(time.Date(2026, 10, 5, 23, 59, 0, 0, time.UTC)); got != "20261005" {
		t.Errorf("SlotOfTime = %q, want 20261005", got)
	}
	for _, s := range []string{"", "20261005"} {
		if !SlotIsWellFormed(s) {
			t.Errorf("SlotIsWellFormed(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"2026105", "2026-10-05", "20261005 ", "abcdefgh"} {
		if SlotIsWellFormed(s) {
			t.Errorf("SlotIsWellFormed(%q) = true, want false", s)
		}
	}
}

func TestParseStoredClosedVocabulary(t *testing.T) {
	valid := []string{
		`{}`,
		`{"dailyAtUtc":"00:00"}`,
		`{"dailyAtUtc":"23:59"}`,
	}
	for _, raw := range valid {
		if _, err := ParseStored([]byte(raw), "backup schedule"); err != nil {
			t.Errorf("ParseStored(%s) = %v, want nil", raw, err)
		}
	}
	invalid := []string{
		`null`,
		`[]`,
		`{"dailyAtUtc":"0:00"}`,
		`{"dailyAtUtc":"24:00"}`,
		`{"weeklyAtUtc":"mon"}`, // unknown field
		`{"dailyAtUtc":"09:00","extra":1}`,
	}
	for _, raw := range invalid {
		if _, err := ParseStored([]byte(raw), "backup schedule"); err == nil {
			t.Errorf("ParseStored(%s) accepted", raw)
		} else if !errs.Is(err, errs.CodeSchemaInvalid) {
			t.Errorf("ParseStored(%s) = %v, want typed SCHEMA_INVALID", raw, err)
		}
	}
	// 空文档:不是对象,门在解码前拒绝。
	if _, err := ParseStored(nil, "backup schedule"); !errs.Is(err, errs.CodeSchemaInvalid) {
		t.Errorf("ParseStored(nil) = %v, want typed SCHEMA_INVALID", err)
	}
}

func TestParseStoredNounInjected(t *testing.T) {
	// 域对象名词由调用方注入,拒绝文本以名词开头——"backup schedule" 与
	// "maintenance schedule" 的差异是域准入词汇,不进共享包。
	for _, noun := range []string{"backup schedule", "maintenance schedule"} {
		_, err := ParseStored([]byte(`null`), noun)
		if err == nil {
			t.Fatalf("ParseStored(null, %q) accepted", noun)
		}
		if !strings.Contains(err.Error(), noun+" must be a JSON object") {
			t.Errorf("refusal %q does not carry the domain noun %q", err.Error(), noun)
		}
	}
}

func TestJSONRoundTrip(t *testing.T) {
	raw := []byte(`{"dailyAtUtc":"04:30"}`)
	s, err := ParseStored(raw, "backup schedule")
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	if string(b) != `{"dailyAtUtc":"04:30"}` {
		t.Fatalf("marshal = %s, want the stored word verbatim", b)
	}
	again, err := ParseStored(b, "backup schedule")
	if err != nil {
		t.Fatal(err)
	}
	if again != s {
		t.Fatalf("round trip changed the schedule: %v -> %v", s, again)
	}
}

// 钉 naslo-y38x:HH:MM 词形闸逐字节 ASCII 数字——fmt.Sscanf 不要求消费
// 完输入,"1a:3x"/"+1:30"/" 1:30"/"0x:0x" 修前都能通过 len==2 检查解析
// 成功进入存储词表(实测),违背「只存能解释的词形」。
func TestParseDailyAtRejectsNonDigitGlyphs(t *testing.T) {
	for _, bad := range []string{"1a:30", "+1:30", " 1:30", "0x:0x", "1 :30", "10:3 ", "1_:30", "10:，0"} {
		if _, _, err := parseDailyAt(bad); err == nil {
			t.Fatalf("parseDailyAt(%q) accepted a non-digit glyph; the lexical gate must refuse it", bad)
		}
	}
	for _, good := range []string{"00:00", "23:59", "09:05"} {
		if _, _, err := parseDailyAt(good); err != nil {
			t.Fatalf("parseDailyAt(%q) = %v, want accepted", good, err)
		}
	}
}
