package jsonx

import "time"

// TimeLayout is the fixed-width UTC timestamp layout used for every new
// timestamp column and wire field. The constant-width nanosecond fraction
// keeps lexicographic TEXT ordering equal to chronological order, so SQL
// min()/max() on timestamp columns stays correct.
const TimeLayout = "2006-01-02T15:04:05.000000000Z07:00"

// FormatTime renders t in the canonical storage layout.
func FormatTime(t time.Time) string { return t.UTC().Format(TimeLayout) }

// ParseTime parses a timestamp stored in the canonical layout ONLY: the
// fixed-width 9-digit fraction is required. This is deliberately stricter
// than RFC3339 — canonical-form timestamps double as cursor anchors whose
// ordering is lexicographic on the fixed-width layout, so values other
// tooling might write (second precision, shorter or longer fractions) are
// refused here, never silently accepted.
func ParseTime(s string) (time.Time, error) {
	return time.Parse(TimeLayout, s)
}
