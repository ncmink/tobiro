package cloudflare

import "errors"

// ErrNotInstalled is returned when cloudflared cannot be found.
var ErrNotInstalled = errors.New("cloudflared not installed")