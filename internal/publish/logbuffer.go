package publish

import (
	"strings"
	"sync"

	"tobiro/internal/logging"
)

const defaultLogLineCap = 200

// logBuffer keeps the last N redacted log lines from cloudflared.
type logBuffer struct {
	mu      sync.Mutex
	lines   []string
	cap     int
	logger  *logging.Logger
	secrets []string
}

func newLogBuffer(log *logging.Logger, cap int) *logBuffer {
	if cap <= 0 {
		cap = defaultLogLineCap
	}
	return &logBuffer{cap: cap, logger: log}
}

func (b *logBuffer) protect(secret string) {
	if len(secret) < 3 {
		return
	}
	b.mu.Lock()
	b.secrets = append(b.secrets, secret)
	b.mu.Unlock()
}

func (b *logBuffer) appendLine(line string) {
	line = strings.TrimSpace(line)
	if line == "" {
		return
	}
	b.mu.Lock()
	defer b.mu.Unlock()
	redacted := b.logger.Redact(line)
	for _, s := range b.secrets {
		redacted = strings.ReplaceAll(redacted, s, "***")
	}
	redacted = scrubTokenLike(redacted)
	b.lines = append(b.lines, redacted)
	if len(b.lines) > b.cap {
		b.lines = append([]string(nil), b.lines[len(b.lines)-b.cap:]...)
	}
}

func (b *logBuffer) snapshot() []string {
	b.mu.Lock()
	defer b.mu.Unlock()
	out := make([]string, len(b.lines))
	copy(out, b.lines)
	return out
}

var tokenLike = strings.NewReplacer()

func scrubTokenLike(s string) string {
	// Cloudflare connector tokens are long base64-ish strings; mask obvious spans.
	if len(s) < 24 {
		return s
	}
	// Heuristic: eyJ prefix JWT / long alphanumeric runs after "token"
	if strings.Contains(strings.ToLower(s), "token") && len(s) > 40 {
		return "***"
	}
	return s
}