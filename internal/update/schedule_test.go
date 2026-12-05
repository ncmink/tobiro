package update

import (
	"testing"
	"time"
)

func TestDueForAutoCheck(t *testing.T) {
	bkk := time.FixedZone("ICT", 7*3600)
	now := time.Date(2026, 12, 5, 9, 0, 0, 0, bkk)
	cases := []struct {
		name string
		last string
		want bool
	}{
		{"never checked", "", true},
		{"unparsable", "yesterday", true},
		{"earlier today", time.Date(2026, 12, 5, 0, 30, 0, 0, bkk).Format(time.RFC3339), false},
		{"yesterday under 24h ago", time.Date(2026, 12, 4, 10, 0, 0, 0, bkk).Format(time.RFC3339), true},
		{"stored in UTC, same local day", time.Date(2026, 12, 5, 1, 0, 0, 0, time.UTC).Format(time.RFC3339), false},
		{"stored in UTC, previous local day", time.Date(2026, 12, 4, 16, 59, 0, 0, time.UTC).Format(time.RFC3339), true},
		{"clock moved back", time.Date(2026, 12, 6, 9, 0, 0, 0, bkk).Format(time.RFC3339), true},
	}
	for _, tc := range cases {
		if got := DueForAutoCheck(tc.last, now); got != tc.want {
			t.Errorf("%s: DueForAutoCheck(%q) = %v, want %v", tc.name, tc.last, got, tc.want)
		}
	}
}
