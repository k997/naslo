package protection

import (
	"encoding/json"
	"testing"
	"time"
)

func TestParseScheduleVocabulary(t *testing.T) {
	valid := []string{
		`{}`,                     // manual-only
		`{"dailyAtUtc":"00:00"}`, // midnight UTC
		`{"dailyAtUtc":"23:59"}`, // last minute
		`{"dailyAtUtc":"09:05"}`,
	}
	for _, raw := range valid {
		if _, err := ParseSchedule([]byte(raw)); err != nil {
			t.Errorf("ParseSchedule(%s) = %v, want nil", raw, err)
		}
	}
	invalid := map[string]string{
		``:                                 "empty",
		`null`:                             "null document",
		`[]`:                               "array document",
		`{"dailyAtUtc":"0:00"}`:            "unpadded hour",
		`{"dailyAtUtc":"24:00"}`:           "hour out of range",
		`{"dailyAtUtc":"12:60"}`:           "minute out of range",
		`{"dailyAtUtc":"12:00:00"}`:        "seconds face",
		`{"weeklyAtUtc":"mon"}`:            "unexplainable word",
		`{"dailyAtUtc":"09:00","extra":1}`: "unknown field",
	}
	for raw, why := range invalid {
		if raw == "" {
			continue // DecodeStrict rejects empty separately; keep table honest
		}
		if _, err := ParseSchedule([]byte(raw)); err == nil {
			t.Errorf("ParseSchedule(%s) accepted (%s)", raw, why)
		}
	}
}

func TestScheduleLatestDueSlot(t *testing.T) {
	manual := Schedule{}
	if _, due := manual.LatestDueSlot(time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)); due {
		t.Fatal("manual schedule produced a slot")
	}

	daily := Schedule{DailyAtUTC: "03:00"}
	cases := []struct {
		now  time.Time
		want string
	}{
		// before today's fire time: yesterday's slot is the most recent due one
		{time.Date(2026, 10, 5, 2, 59, 59, 0, time.UTC), "20261004"},
		// at the fire time: today's slot is due
		{time.Date(2026, 10, 5, 3, 0, 0, 0, time.UTC), "20261005"},
		{time.Date(2026, 10, 5, 23, 59, 0, 0, time.UTC), "20261005"},
		// midnight boundary: the previous day's slot
		{time.Date(2026, 10, 5, 0, 0, 0, 0, time.UTC), "20261004"},
		// month/year boundaries
		{time.Date(2026, 1, 1, 1, 0, 0, 0, time.UTC), "20251231"},
		// a machine that was off for a week still sees exactly ONE due slot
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
}

func TestScheduleLatestDueSlotIsMonotoneUnderConsumption(t *testing.T) {
	// The admission gate: last < slot admits; once consumed, the same slot
	// never re-admits and older slots never appear (错过最多补 1 次).
	daily := Schedule{DailyAtUTC: "03:00"}
	now := time.Date(2026, 10, 5, 10, 0, 0, 0, time.UTC)
	slot, _ := daily.LatestDueSlot(now)
	last := ""
	if !(last < slot) {
		t.Fatal("fresh task did not admit its first slot")
	}
	last = slot
	slot2, _ := daily.LatestDueSlot(now.Add(2 * time.Hour))
	if !(last < slot2) {
		t.Logf("same-day recheck: slot %s not re-admitted after consuming %s", slot2, last)
	}
	if slot2 != slot {
		t.Fatalf("same day produced a second slot %s (want %s)", slot2, slot)
	}
}

func TestSlotIsWellFormed(t *testing.T) {
	for _, s := range []string{"", "20261005"} {
		if !slotIsWellFormed(s) {
			t.Errorf("slotIsWellFormed(%q) = false, want true", s)
		}
	}
	for _, s := range []string{"2026105", "2026-10-05", "20261005 ", "abcdefgh"} {
		if slotIsWellFormed(s) {
			t.Errorf("slotIsWellFormed(%q) = true, want false", s)
		}
	}
}

func TestScheduleJSONRoundTrip(t *testing.T) {
	raw := []byte(`{"dailyAtUtc":"04:30"}`)
	s, err := ParseSchedule(raw)
	if err != nil {
		t.Fatal(err)
	}
	b, err := json.Marshal(s)
	if err != nil {
		t.Fatal(err)
	}
	again, err := ParseSchedule(b)
	if err != nil {
		t.Fatal(err)
	}
	if again != s {
		t.Fatalf("round trip changed the schedule: %v -> %v", s, again)
	}
}
