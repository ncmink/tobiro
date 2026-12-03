package sshsession

import "testing"

func TestTerminalInputBounds(t *testing.T) {
	const max = 64 * 1024
	if maxTermChunk > max {
		t.Fatalf("chunk size %d exceeds wire limit", maxTermChunk)
	}
	m := NewManager(nil, nil, nil, nil)
	if m.Write("missing", "", 0, make([]byte, max+1)) == nil {
		t.Fatal("oversize write accepted")
	}
}
