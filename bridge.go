package main

import (
	"context"
	"errors"
	"fmt"
	"sync"
	"time"

	"github.com/google/uuid"
	"github.com/wailsapp/wails/v3/pkg/application"

	"tobiro/internal/domain"
	"tobiro/internal/logging"
	"tobiro/internal/session"
)

type uiBridge struct {
	pendingMu sync.Mutex
	pending   map[string]pendingPrompt
}
type pendingPrompt struct {
	kind    string
	answers chan promptAnswer
	ctx     context.Context
}

type promptAnswer struct {
	code      string
	cancelled bool
}

func newUIBridge() *uiBridge {
	return &uiBridge{pending: make(map[string]pendingPrompt)}
}

func (b *uiBridge) Notify(event string, payload any) {
	app := application.Get()
	if app == nil {
		return
	}
	app.Event.Emit(event, payload)
}

func (b *uiBridge) present() {
	presentMainWindow()
}

func (b *uiBridge) requestConnect(profileID string) {
	b.present()
	b.Notify(domain.EventConnectRequested, ConnectRequestView{ProfileID: profileID})
}

const nativeFillCountdownSeconds = 5

const hostKeyPromptTimeout = 2 * time.Minute

const maxInteractionResponseRunes = 512

func (b *uiBridge) RequestKeyboardInteractive(ctx context.Context, profileID string, questions []string, echos []bool) ([]string, error) {
	answers := make([]string, len(questions))
	for i, q := range questions {
		answer, err := b.RequestOTP(ctx, domain.InteractionRequest{ProfileID: profileID, Kind: domain.InteractionSSHKeyboard, Prompt: "SSH authentication", Message: q})
		if err != nil {
			return nil, err
		}
		answers[i] = answer
	}
	return answers, nil
}

func (b *uiBridge) RequestOTP(ctx context.Context, req domain.InteractionRequest) (string, error) {
	requestID, answers, release := b.await(ctx, "otp")
	defer release()

	b.Notify(domain.EventOTPRequired, OTPRequestView{
		SessionID: domain.SSHAttemptFrom(ctx).SessionID, Generation: domain.SSHAttemptFrom(ctx).Generation,
		RequestID: requestID,
		ProfileID: req.ProfileID,
		Prompt:    defaultText(req.Prompt, "One-time code"),
		Message:   req.Message,
	})

	answer, err := wait(ctx, answers)
	if err != nil {
		return "", err
	}
	return answer.code, nil
}

func (b *uiBridge) AwaitNativeFill(ctx context.Context, req domain.NativeFillRequest) error {
	requestID, answers, release := b.await(ctx, "native")
	defer release()

	b.present()
	b.Notify(domain.EventNativeFillPending, NativeFillPendingView{
		RequestID:        requestID,
		ProfileID:        req.ProfileID,
		ConnectionName:   req.ProfileName,
		HasPassword:      req.HasPassword,
		CountdownSeconds: nativeFillCountdownSeconds,
	})

	_, err := wait(ctx, answers)
	return err
}

func (b *uiBridge) ConfirmHostKey(ctx context.Context, req domain.HostKeyRequest) (bool, error) {
	promptCtx, cancel := context.WithTimeout(ctx, hostKeyPromptTimeout)
	defer cancel()
	requestID, answers, release := b.await(promptCtx, "host")
	defer release()

	b.present()
	b.Notify(domain.EventHostKeyReview, HostKeyRequestView{
		SessionID: domain.SSHAttemptFrom(ctx).SessionID, Generation: domain.SSHAttemptFrom(ctx).Generation,
		RequestID:   requestID,
		ProfileID:   req.ProfileID,
		Host:        req.Host,
		Algorithm:   req.Algorithm,
		Fingerprint: req.Fingerprint,
		KnownHosts:  req.KnownHosts,
	})

	answer, err := wait(promptCtx, answers)
	if err != nil {
		if errors.Is(err, domain.ErrInteractionCancelled) {
			return false, nil
		}
		return false, err
	}
	return answer.code == "accept" && promptCtx.Err() == nil, nil
}

func (b *uiBridge) await(ctx context.Context, kind string) (string, chan promptAnswer, func()) {
	requestID := uuid.NewString()
	answers := make(chan promptAnswer, 1)

	b.pendingMu.Lock()
	b.pending[requestID] = pendingPrompt{kind, answers, ctx}
	b.pendingMu.Unlock()

	return requestID, answers, func() {
		b.pendingMu.Lock()
		delete(b.pending, requestID)
		b.pendingMu.Unlock()
	}
}

func wait(ctx context.Context, answers chan promptAnswer) (promptAnswer, error) {
	select {
	case <-ctx.Done():
		return promptAnswer{}, fmt.Errorf("the connection attempt was cancelled")
	case answer := <-answers:
		if ctx.Err() != nil {
			return promptAnswer{}, ctx.Err()
		}
		if answer.cancelled {
			return promptAnswer{}, domain.ErrInteractionCancelled
		}
		return answer, nil
	}
}

func (b *uiBridge) proceedInteraction(requestID string) error {
	return b.answer(requestID, "native", promptAnswer{})
}
func (b *uiBridge) answer(requestID, kind string, answer promptAnswer) error {
	b.pendingMu.Lock()
	defer b.pendingMu.Unlock()
	p, ok := b.pending[requestID]
	if !ok || p.ctx.Err() != nil || (!answer.cancelled && p.kind != kind) {
		return fmt.Errorf("this prompt is no longer waiting for an answer")
	}
	delete(b.pending, requestID)
	p.answers <- answer
	return nil
}

func (b *uiBridge) resolveOTP(requestID, code string) error {
	if len(code) > 4*maxInteractionResponseRunes || len([]rune(code)) > maxInteractionResponseRunes {
		return fmt.Errorf("the response is too long")
	}
	return b.answer(requestID, "otp", promptAnswer{code: code})
}

func (b *uiBridge) cancelInteraction(requestID string) error {
	return b.answer(requestID, "", promptAnswer{cancelled: true})
}

func (b *uiBridge) onSessionChanged(s domain.VPNSession) {
	b.Notify(domain.EventSessionChanged, s.View())
}

func (b *uiBridge) onLogAppended(entry logging.Entry) {
	b.Notify(domain.EventLogAppended, entry)
}

func (b *uiBridge) wire(log *logging.Logger, sessions *session.Manager) {
	log.SetSink(b.onLogAppended)
	sessions.AddObserver(b.onSessionChanged)
}

func defaultText(value, fallback string) string {
	if value == "" {
		return fallback
	}
	return value
}
