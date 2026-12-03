package domain

import "context"

// SSHAttempt identifies one in-process attempt; it is correlation data, not a credential.
type SSHAttempt struct {
	SessionID  string `json:"sessionId,omitempty"`
	Generation uint64 `json:"generation,omitempty"`
}
type sshAttemptKey struct{}

func WithSSHAttempt(ctx context.Context, s VPNSession) context.Context {
	return context.WithValue(ctx, sshAttemptKey{}, SSHAttempt{SessionID: s.ID, Generation: s.Generation})
}
func SSHAttemptFrom(ctx context.Context) SSHAttempt {
	a, _ := ctx.Value(sshAttemptKey{}).(SSHAttempt)
	return a
}
