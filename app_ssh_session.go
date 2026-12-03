package main

import (
	"context"
	"encoding/base64"
	"fmt"

	"github.com/wailsapp/wails/v3/pkg/application"
)

// ResizeSSHTerminal sets the PTY geometry for a connected SSH session profile.
func (a *App) ApproveSSHHostKey(ctx context.Context, requestID string) error {
	if err := terminalCaller(ctx); err != nil {
		return err
	}
	return a.bridge.answer(requestID, "host", promptAnswer{code: "accept"})
}

func (a *App) ResizeSSHTerminal(ctx context.Context, profileID, id string, generation uint64, cols, rows int) error {
	if err := terminalCaller(ctx); err != nil {
		return err
	}
	return a.sshSessions.Resize(profileID, id, generation, cols, rows)
}

// WriteSSHTerminal sends keystrokes to the remote shell (bytes are base64-encoded).
func (a *App) WriteSSHTerminal(ctx context.Context, profileID, id string, generation uint64, dataBase64 string) error {
	if err := terminalCaller(ctx); err != nil {
		return err
	}
	if len(dataBase64) > base64.StdEncoding.EncodedLen(65536) {
		return fmt.Errorf("terminal input is too large")
	}
	raw, err := base64.StdEncoding.DecodeString(dataBase64)
	if err != nil {
		return err
	}
	if len(raw) > 64*1024 {
		return fmt.Errorf("terminal input is too large")
	}
	return a.sshSessions.Write(profileID, id, generation, raw)
}

func (a *App) AckSSHTerminal(ctx context.Context, profileID, id string, generation, seq uint64) error {
	if err := terminalCaller(ctx); err != nil {
		return err
	}
	return a.sshSessions.Ack(profileID, id, generation, seq)
}
func (a *App) CloseSSHTerminal(ctx context.Context, profileID, id string, generation uint64) error {
	if err := terminalCaller(ctx); err != nil {
		return err
	}
	_, err := a.sshSessions.CloseAttempt(profileID, id, generation)
	return err
}
func terminalCaller(ctx context.Context) error {
	w, ok := ctx.Value(application.WindowKey).(application.Window)
	if !ok || w.Name() != mainWindow {
		return fmt.Errorf("terminal operations require the main application window")
	}
	return nil
}
