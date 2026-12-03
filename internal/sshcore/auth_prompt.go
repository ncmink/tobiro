package sshcore

import (
	"context"
	"errors"
	"fmt"
	"time"

	"golang.org/x/crypto/ssh"
)

const (
	maxKeyboardPrompts     = 8
	maxKeyboardAnswerRunes = 512
)

// AuthPrompter asks the user for keyboard-interactive answers during one connect attempt.
// Answers must not be logged or stored.
type AuthPrompter interface {
	RequestKeyboardInteractive(ctx context.Context, profileID string, questions []string, echos []bool) ([]string, error)
}

func challenge(ctx context.Context, profileID string, prompter AuthPrompter) ssh.KeyboardInteractiveChallenge {
	var deadline time.Time
	budget := maxKeyboardPrompts
	return func(name, instruction string, questions []string, echos []bool) ([]string, error) {
		if prompter == nil {
			return nil, errors.New("keyboard-interactive authentication requires the trusted Tobiro prompt; open the app and connect again")
		}
		if deadline.IsZero() {
			deadline = time.Now().Add(2 * time.Minute)
		}
		budget -= max(1, len(questions))
		if budget < 0 || len(questions) != len(echos) || len(name) > 1024 || len(instruction) > 4096 {
			return nil, errors.New("SSH challenge exceeds authentication limits")
		}
		for _, q := range questions {
			if len(q) > 1024 {
				return nil, errors.New("SSH challenge text too long")
			}
		}
		pctx, cancel := context.WithDeadline(ctx, deadline)
		defer cancel()
		if err := pctx.Err(); err != nil {
			return nil, err
		}
		answers, err := prompter.RequestKeyboardInteractive(pctx, profileID, questions, echos)
		if err != nil {
			return nil, err
		}
		if err := pctx.Err(); err != nil {
			return nil, err
		}
		if len(answers) != len(questions) {
			return nil, errors.New("wrong number of SSH challenge responses")
		}
		for i, a := range answers {
			if len(a) > 4*maxKeyboardAnswerRunes || len([]rune(a)) > maxKeyboardAnswerRunes {
				return nil, fmt.Errorf("response to prompt %d is too long", i+1)
			}
		}
		return answers, nil
	}
}
