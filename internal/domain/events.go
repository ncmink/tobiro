package domain

// Event names emitted from Go to the Vue frontend over Wails runtime events.
//
// The interaction events (OTP, browser, certificate) exist so authentication
// can pause mid-flight and ask the user for something, without the backend ever
// persisting that answer.
const (
	EventSessionChanged     = "session:changed"
	EventProfileChanged     = "profile:changed"
	EventPublicationChanged = "publication:changed"
	EventLogAppended        = "log:appended"

	// EventConnectRequested is raised when another biebie.net application asks
	// for a connection to be brought up, over local IPC or a deep link. The UI
	// opens that connection and offers its accounts; it does not connect on its
	// own, because only the person at the keyboard can answer a password.
	EventConnectRequested = "peer:connect_requested"

	EventAuthenticationRequired = "auth:required"
	EventOTPRequired            = "auth:otp_required"

	// EventNativeFillPending is raised after the vendor login fields are visible
	// and before Tobiro types into them, so the user can cancel or wait out a
	// short countdown.
	EventNativeFillPending = "auth:native_fill_pending"

	// EventFillLoginResult reports the outcome of a ⌘I fill attempt for a toast.
	EventFillLoginResult = "fill:login_result"

	// EventFillLoginDetected is raised after Open client when a vendor username
	// field becomes visible, so the UI can suggest the fill shortcut.
	EventFillLoginDetected = "fill:login_detected"

	// EventUpdateAvailable is raised when a newer GitHub Release exists.
	EventUpdateAvailable = "app:update_available"

	// EventHostKeyReview asks the user to vouch for an SSH server nobody on
	// this machine has met before. It is the one moment where accepting is a
	// security decision rather than a convenience, so it is never answered
	// automatically.
	EventHostKeyReview = "auth:host_key_review"

	EventBrowserAuthenticationNeeded = "auth:browser_required"
	EventCertificateRequired         = "auth:certificate_required"
	EventPasswordExpired             = "auth:password_expired"
	EventConnectionFailed            = "connection:failed"

	EventSSHTerminalOutput = "ssh:terminal_output"
	EventSSHTerminalClosed = "ssh:terminal_closed"
)

// SSHTerminalOutput carries base64-encoded terminal bytes (untrusted).
type SSHTerminalOutput struct {
	SessionID  string `json:"sessionId"`
	Generation uint64 `json:"generation"`
	Sequence   uint64 `json:"sequence"`
	ProfileID  string `json:"profileId"`
	Data       string `json:"data"`
}

// SSHTerminalClosed signals the remote shell ended.
type SSHTerminalClosed struct {
	SessionID  string `json:"sessionId"`
	Generation uint64 `json:"generation"`
	ProfileID  string `json:"profileId"`
}

// InteractionRequest asks the UI for a transient value during authentication.
//
// The response (an OTP code, for example) is held in memory for the duration of
// the connect call only. It is never written to disk, never logged, and never
// stored in the credential store.
type InteractionRequest struct {
	SessionID string `json:"sessionId"`
	ProfileID string `json:"profileId"`
	Kind      string `json:"kind"`
	Prompt    string `json:"prompt"`
	Message   string `json:"message"`
}

const (
	InteractionOTP         = "otp"
	InteractionSSHKeyboard = "ssh_keyboard_interactive"
	InteractionBrowser     = "browser"
	InteractionCertificate = "certificate"
)

// HostKeyRequest asks the user whether an unrecognised SSH server is the one
// they meant to reach.
//
// It is only ever raised for a host that appears in no known_hosts file. A host
// whose key has *changed* is refused outright and never reaches the user as a
// question, because the one time that prompt matters is the one time nobody
// should be able to click through it.
type HostKeyRequest struct {
	ProfileID   string `json:"profileId"`
	Host        string `json:"host"`
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
	KnownHosts  string `json:"knownHosts"`
}

// HostKeyChange describes a known SSH server that answered with a different
// key than the one recorded in known_hosts. It is offered for review only after
// the connection has already been refused; replacing the key is a separate,
// explicit action bound to the exact fingerprint the user looked at.
type HostKeyChange struct {
	SessionID   string            `json:"sessionId"`
	Generation  uint64            `json:"generation"`
	ProfileID   string            `json:"profileId"`
	Host        string            `json:"host"`
	Algorithm   string            `json:"algorithm"`
	Fingerprint string            `json:"fingerprint"`
	KnownHosts  string            `json:"knownHosts"`
	Previous    []RecordedHostKey `json:"previous"`
}

// RecordedHostKey is one known_hosts entry that no longer matches the server.
type RecordedHostKey struct {
	Algorithm   string `json:"algorithm"`
	Fingerprint string `json:"fingerprint"`
	Line        int    `json:"line"`
}

// ConnectionFailedEvent is emitted when an attempt ends in StateFailed.
type ConnectionFailedEvent struct {
	SessionID string `json:"sessionId"`
	ProfileID string `json:"profileId"`
	Reason    string `json:"reason"`
}
