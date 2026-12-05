package update

import "time"

// AutoCheckPollInterval is how often a running app re-evaluates whether the
// daily check is due, so a window left open across midnight still checks.
const AutoCheckPollInterval = time.Hour

// DueForAutoCheck reports whether the automatic check has not run yet on
// now's local calendar day.
func DueForAutoCheck(lastCheckRFC3339 string, now time.Time) bool {
	if lastCheckRFC3339 == "" {
		return true
	}
	last, err := time.Parse(time.RFC3339, lastCheckRFC3339)
	if err != nil {
		return true
	}
	if last.After(now) {
		return true
	}
	ly, lm, ld := last.In(now.Location()).Date()
	ny, nm, nd := now.Date()
	return ly != ny || lm != nm || ld != nd
}
