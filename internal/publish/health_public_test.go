package publish

import (
	"testing"

	"tobiro/internal/domain"
)

func TestClassifyPublicStatus(t *testing.T) {
	cases := map[int]domain.PublicVerification{
		200: domain.PublicReachable,
		401: domain.PublicReachable,
		405: domain.PublicReachable,
		404: domain.PublicHTTPError,
		500: domain.PublicHTTPError,
		502: domain.PublicUnreachable,
		530: domain.PublicUnreachable,
	}
	for code, want := range cases {
		if got, _ := classifyPublicStatus(code); got != want {
			t.Errorf("HTTP %d: got %s want %s", code, got, want)
		}
	}
}
