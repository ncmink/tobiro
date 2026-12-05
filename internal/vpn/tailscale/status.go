package tailscale

import (
	"encoding/json"
	"fmt"
	"sort"
	"strconv"
	"strings"
	"time"

	"tobiro/internal/domain"
)

type userProfile struct {
	LoginName   string `json:"LoginName"`
	DisplayName string `json:"DisplayName"`
}

type peerNode struct {
	HostName       string    `json:"HostName"`
	DNSName        string    `json:"DNSName"`
	OS             string    `json:"OS"`
	UserID         int64     `json:"UserID"`
	TailscaleIPs   []string  `json:"TailscaleIPs"`
	CurAddr        string    `json:"CurAddr"`
	Relay          string    `json:"Relay"`
	PeerRelay      string    `json:"PeerRelay"`
	RxBytes        int64     `json:"RxBytes"`
	TxBytes        int64     `json:"TxBytes"`
	LastSeen       time.Time `json:"LastSeen"`
	Online         bool      `json:"Online"`
	ExitNode       bool      `json:"ExitNode"`
	ExitNodeOption bool      `json:"ExitNodeOption"`
	Active         bool      `json:"Active"`
	ShareeNode     bool      `json:"ShareeNode"`
	PrimaryRoutes  []string  `json:"PrimaryRoutes"`
	Tags           []string  `json:"Tags"`
}

type statusPayload struct {
	Version        string                 `json:"Version"`
	BackendState   string                 `json:"BackendState"`
	TailscaleIPs   []string               `json:"TailscaleIPs"`
	MagicDNSSuffix string                 `json:"MagicDNSSuffix"`
	Self           *peerNode              `json:"Self"`
	Peer           map[string]peerNode    `json:"Peer"`
	User           map[string]userProfile `json:"User"`
}

type statusReading struct {
	BackendState string
	AssignedIP   string
	Identity     string
	NeedsLogin   bool
	Detail       string
}

// MachineReading is a shared Tailscale daemon snapshot for several connections.
type MachineReading struct {
	BackendState string
	AssignedIP   string
	Identity     string
	NeedsLogin   bool
	Detail       string
}

func (r statusReading) machine() MachineReading {
	return MachineReading{
		BackendState: r.BackendState,
		AssignedIP:   r.AssignedIP,
		Identity:     r.Identity,
		NeedsLogin:   r.NeedsLogin,
		Detail:       r.Detail,
	}
}

func machineReading(m MachineReading) statusReading {
	return statusReading{
		BackendState: m.BackendState,
		AssignedIP:   m.AssignedIP,
		Identity:     m.Identity,
		NeedsLogin:   m.NeedsLogin,
		Detail:       m.Detail,
	}
}

func parseStatusJSON(raw string) statusReading {
	var payload statusPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil {
		return statusReading{Detail: "could not read Tailscale status"}
	}

	reading := statusReading{
		BackendState: payload.BackendState,
		AssignedIP:   firstIPv4(payload.TailscaleIPs),
		Identity:     loginName(payload),
	}
	if reading.AssignedIP == "" && payload.Self != nil {
		reading.AssignedIP = firstIPv4(payload.Self.TailscaleIPs)
	}

	switch payload.BackendState {
	case "NeedsLogin", "NeedsMachineAuth":
		reading.NeedsLogin = true
		reading.Detail = "Tailscale needs you to sign in."
	case "Stopped", "NoState":
		reading.Detail = "Tailscale is off."
	case "Starting":
		reading.Detail = "Tailscale is starting."
	case "Running":
		reading.Detail = "Tailscale is up."
	}
	return reading
}

func (r statusReading) VPNStatus() *domain.VPNStatus {
	return r.vpnStatusForProfile("", ActiveSwitch{})
}

// vpnStatusForProfile maps daemon state to a connection card. When vendorProfile
// is non-empty, Running counts as connected only if that resolved profile is selected.
func (r statusReading) vpnStatusForProfile(vendorProfile string, sw ActiveSwitch) *domain.VPNStatus {
	allowEmpty := len(sw.Accounts) <= 1
	return r.vpnStatusForProfileOptions(vendorProfile, sw, allowEmpty)
}

func (r statusReading) vpnStatusForProfileOptions(vendorProfile string, sw ActiveSwitch, allowEmptyVendorMatch bool) *domain.VPNStatus {
	if r.BackendState == "" && r.Detail != "" && !r.NeedsLogin {
		return &domain.VPNStatus{Known: false, Detail: r.Detail}
	}

	target := strings.TrimSpace(vendorProfile)
	state := domain.StateDisconnected
	detail := r.Detail
	var resolved resolvedProfile

	if r.BackendState == "Running" {
		switch {
		case target != "":
			resolved = resolveProfile(sw.Accounts, target)
			switch resolved.Result {
			case resolveFound:
				if resolved.Account.Selected {
					state = domain.StateConnected
				}
			case resolveAmbiguous:
				detail = fmt.Sprintf(
					"Several Tailscale profiles on this machine match %q (same login). Pick a nickname or tailnet on this connection.",
					target,
				)
			case resolveNotFound:
				detail = fmt.Sprintf("Tailscale profile %q is not on this machine.", target)
			}
		case allowEmptyVendorMatch:
			state = domain.StateConnected
		}
	}

	if r.BackendState == "Running" && target != "" && state == domain.StateDisconnected && resolved.Result == resolveFound {
		active := sw.ActiveLabel(r.Identity)
		card := optionNameForAccount(resolved.Account, sw.Accounts)
		if active != "" {
			detail = fmt.Sprintf("Tailscale is up on %s; this connection is %s.", active, card)
		} else {
			detail = fmt.Sprintf("Tailscale is up on another profile; this connection is %s.", card)
		}
	}

	return &domain.VPNStatus{
		Known:      true,
		State:      state,
		AssignedIP: r.AssignedIP,
		Identity:   r.Identity,
		Detail:     detail,
	}
}

func loginName(payload statusPayload) string {
	if payload.Self != nil && payload.User != nil {
		id := fmt.Sprint(payload.Self.UserID)
		if u, ok := payload.User[id]; ok {
			if name := strings.TrimSpace(u.LoginName); name != "" {
				return name
			}
			if name := strings.TrimSpace(u.DisplayName); name != "" {
				return name
			}
		}
	}
	if len(payload.User) == 1 {
		for _, u := range payload.User {
			if name := strings.TrimSpace(u.LoginName); name != "" {
				return name
			}
		}
	}
	return ""
}

// devicesFromStatus lists this machine, then peers, in the same order as
// `tailscale status`. Mullvad location exit nodes and nodes shared into the
// tailnet are omitted, matching the CLI.
func devicesFromStatus(raw string) []domain.TailscaleDevice {
	var payload statusPayload
	if err := json.Unmarshal([]byte(raw), &payload); err != nil || payload.BackendState != "Running" {
		return nil
	}
	devices := make([]domain.TailscaleDevice, 0, 1+len(payload.Peer))
	if payload.Self != nil {
		devices = append(devices, deviceFromNode(*payload.Self, payload, true))
	}
	peers := make([]peerNode, 0, len(payload.Peer))
	for _, ps := range payload.Peer {
		if ps.ShareeNode || strings.HasSuffix(ps.DNSName, "mullvad.ts.net.") {
			continue
		}
		peers = append(peers, ps)
	}
	sort.SliceStable(peers, func(i, j int) bool {
		return comparePeers(peers[i], peers[j]) < 0
	})
	for _, ps := range peers {
		devices = append(devices, deviceFromNode(ps, payload, false))
	}
	return devices
}

func deviceFromNode(ps peerNode, payload statusPayload, self bool) domain.TailscaleDevice {
	login := deviceLogin(ps, payload.User)
	d := domain.TailscaleDevice{
		IP:         deviceIP(ps.TailscaleIPs),
		IPv6:       firstIPv6(ps.TailscaleIPs),
		Name:       deviceName(ps, payload.MagicDNSSuffix),
		DNSName:    strings.TrimSuffix(ps.DNSName, "."),
		Owner:      shortLogin(login),
		OwnerLogin: login,
		OS:         ps.OS,
		Online:     ps.Online || self,
		Self:       self,
		ExitNode:   ps.ExitNodeOption,
		Subnets:    nonEmpty(ps.PrimaryRoutes),
		Tags:       nonEmpty(ps.Tags),
		Status:     formatPeerStatus(ps),
	}
	if self {
		d.Version = shortVersion(payload.Version)
	}
	if !d.Online && !ps.LastSeen.IsZero() {
		d.LastSeen = ps.LastSeen.UTC().Format(time.RFC3339)
	}
	return d
}

// shortVersion trims the daemon's long version ("1.104.7-t1234-g…") to the release.
func shortVersion(v string) string {
	v = strings.TrimSpace(v)
	if i := strings.Index(v, "-"); i > 0 {
		return v[:i]
	}
	return v
}

func firstIPv6(ips []string) string {
	for _, ip := range ips {
		if ip = strings.TrimSpace(ip); strings.Contains(ip, ":") {
			return ip
		}
	}
	return ""
}

func nonEmpty(values []string) []string {
	out := make([]string, 0, len(values))
	for _, v := range values {
		if v = strings.TrimSpace(v); v != "" {
			out = append(out, v)
		}
	}
	return out
}

func deviceIP(ips []string) string {
	if ip := firstIPv4(ips); ip != "" {
		return ip
	}
	if len(ips) == 0 {
		return ""
	}
	return strings.TrimSpace(ips[0])
}

func deviceName(ps peerNode, suffix string) string {
	suffix = strings.TrimSpace(suffix)
	if ps.DNSName != "" && suffix != "" && strings.HasSuffix(ps.DNSName, suffix) {
		base := strings.TrimSuffix(strings.TrimSuffix(ps.DNSName, suffix), ".")
		if base != "" {
			return base
		}
	}
	if name := strings.TrimSpace(ps.HostName); name != "" {
		return name
	}
	return strings.Trim(ps.DNSName, ".")
}

func deviceLogin(ps peerNode, users map[string]userProfile) string {
	if ps.UserID == 0 || users == nil {
		return ""
	}
	u, ok := users[strconv.FormatInt(ps.UserID, 10)]
	if !ok {
		return ""
	}
	return strings.TrimSpace(u.LoginName)
}

func shortLogin(login string) string {
	if i := strings.Index(login, "@"); i >= 0 {
		return login[:i+1]
	}
	return login
}

func comparePeers(a, b peerNode) int {
	if a.DNSName != b.DNSName {
		return strings.Compare(a.DNSName, b.DNSName)
	}
	if a.HostName != b.HostName {
		return strings.Compare(a.HostName, b.HostName)
	}
	return strings.Compare(deviceIP(a.TailscaleIPs), deviceIP(b.TailscaleIPs))
}

// formatPeerStatus matches the Status column of `tailscale status`.
func formatPeerStatus(ps peerNode) string {
	anyTraffic := ps.TxBytes != 0 || ps.RxBytes != 0
	offline := ""
	if !ps.Online {
		offline = "; offline" + lastSeenSuffix(ps.LastSeen)
	}
	var b strings.Builder
	if !ps.Active {
		switch {
		case ps.ExitNode:
			b.WriteString("idle; exit node")
			b.WriteString(offline)
		case ps.ExitNodeOption:
			b.WriteString("idle; offers exit node")
			b.WriteString(offline)
		case anyTraffic:
			b.WriteString("idle")
			b.WriteString(offline)
		case !ps.Online:
			b.WriteString(strings.TrimPrefix(offline, "; "))
		default:
			b.WriteString("-")
		}
	} else {
		b.WriteString("active; ")
		if ps.ExitNode {
			b.WriteString("exit node; ")
		} else if ps.ExitNodeOption {
			b.WriteString("offers exit node; ")
		}
		switch {
		case ps.Relay != "" && ps.CurAddr == "" && ps.PeerRelay == "":
			fmt.Fprintf(&b, "relay %q", ps.Relay)
		case ps.CurAddr != "":
			fmt.Fprintf(&b, "direct %s", ps.CurAddr)
		case ps.PeerRelay != "":
			fmt.Fprintf(&b, "peer-relay %s", ps.PeerRelay)
		}
		if !ps.Online {
			b.WriteString(offline)
		}
	}
	status := strings.TrimSpace(strings.TrimRight(strings.TrimSpace(b.String()), ";"))
	if anyTraffic {
		status += fmt.Sprintf(", tx %d rx %d", ps.TxBytes, ps.RxBytes)
	}
	if status == "" {
		return "-"
	}
	return status
}

func lastSeenSuffix(t time.Time) string {
	if t.IsZero() {
		return ""
	}
	d := time.Since(t)
	if d < 0 {
		d = 0
	}
	switch {
	case d < time.Minute:
		return ", last seen just now"
	case d < time.Hour:
		return fmt.Sprintf(", last seen %dm ago", int(d.Minutes()))
	case d < 24*time.Hour:
		return fmt.Sprintf(", last seen %dh ago", int(d.Hours()))
	default:
		return fmt.Sprintf(", last seen %dd ago", int(d.Hours()/24))
	}
}

func firstIPv4(ips []string) string {
	for _, ip := range ips {
		ip = strings.TrimSpace(ip)
		if ip == "" || strings.Contains(ip, ":") {
			continue
		}
		return ip
	}
	return ""
}

func looksLikeDaemonDown(combined string) bool {
	msg := strings.ToLower(combined)
	return strings.Contains(msg, "failed to connect") ||
		strings.Contains(msg, "connection refused") ||
		strings.Contains(msg, "tailscaled")
}
