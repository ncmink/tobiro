package sshcore

import (
	"context"
	"strings"
	"testing"
)

type testAnswer string

func (a testAnswer) RequestKeyboardInteractive(context.Context, string, []string, []bool) ([]string, error) {
	return []string{string(a)}, nil
}
func TestInteractiveLimits(t *testing.T) {
	ctx := t.Context()
	q := []string{"Code?"}
	e := []bool{false}
	if a, err := challenge(ctx, "p", nil)("", "", q, e); err == nil || a != nil {
		t.Fatal("missing prompter must fail closed")
	}
	ask := challenge(ctx, "p", testAnswer("user input"))
	for i := 0; i < maxKeyboardPrompts; i++ {
		if _, err := ask("", "", q, e); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := ask("", "", q, e); err == nil {
		t.Fatal("repeated challenges exceeded budget")
	}
	if _, err := challenge(ctx, "p", testAnswer(strings.Repeat("x", maxKeyboardAnswerRunes+1)))("", "", q, e); err == nil {
		t.Fatal("unbounded answer")
	}
	cancelCtx, cancel := context.WithCancel(ctx)
	cancel()
	if _, err := challenge(cancelCtx, "p", testAnswer("late"))("", "", q, e); err == nil {
		t.Fatal("cancelled answer accepted")
	}
}
