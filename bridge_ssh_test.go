package main

import (
	"context"
	"testing"
)

func TestSSHPromptPurposeAndExpiry(t *testing.T) {
	b := newUIBridge()
	ctx, cancel := context.WithCancel(t.Context())
	host, answers, end := b.await(ctx, "host")
	defer end()
	if b.resolveOTP(host, "accept") == nil || b.proceedInteraction(host) == nil {
		t.Fatal("cross-purpose approval accepted")
	}
	if err := b.answer(host, "host", promptAnswer{code: "accept"}); err != nil {
		t.Fatal(err)
	}
	if b.answer(host, "host", promptAnswer{code: "accept"}) == nil {
		t.Fatal("duplicate response accepted")
	}
	cancel()
	if _, err := wait(ctx, answers); err == nil {
		t.Fatal("approval survived cancellation")
	}
	if terminalCaller(context.Background()) == nil {
		t.Fatal("terminal allowed outside Wails window")
	}
}
