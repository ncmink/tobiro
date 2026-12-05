package tailscale

import (
	"strings"
	"testing"
	"time"

	"tobiro/internal/domain"
)

func TestParseStatusRunning(t *testing.T) {
	raw := `{
		"BackendState": "Running",
		"TailscaleIPs": ["100.64.1.23", "fd7a:115c:a1e0::1"],
		"Self": {"TailscaleIPs": ["100.64.1.23"], "Online": true, "UserID": 42},
		"User": {"42": {"ID": 42, "LoginName": "ming@biebie.net", "DisplayName": "Ming"}}
	}`
	got := parseStatusJSON(raw).VPNStatus()
	if !got.Known || got.State != domain.StateConnected {
		t.Fatalf("state = %+v, want connected", got)
	}
	if got.AssignedIP != "100.64.1.23" {
		t.Fatalf("ip = %q, want 100.64.1.23", got.AssignedIP)
	}
	if got.Identity != "ming@biebie.net" {
		t.Fatalf("identity = %q, want ming@biebie.net", got.Identity)
	}
}

func TestParseStatusPrefersSelfIPv4(t *testing.T) {
	raw := `{
		"BackendState": "Running",
		"TailscaleIPs": ["fd7a:115c:a1e0::1"],
		"Self": {"TailscaleIPs": ["100.99.0.8", "fd7a:115c:a1e0::8"]}
	}`
	got := parseStatusJSON(raw)
	if got.AssignedIP != "100.99.0.8" {
		t.Fatalf("ip = %q, want 100.99.0.8", got.AssignedIP)
	}
}

func TestParseStatusStopped(t *testing.T) {
	got := parseStatusJSON(`{"BackendState":"Stopped"}`).VPNStatus()
	if !got.Known || got.State != domain.StateDisconnected {
		t.Fatalf("state = %+v, want disconnected", got)
	}
}

func TestParseStatusNeedsLogin(t *testing.T) {
	reading := parseStatusJSON(`{"BackendState":"NeedsLogin"}`)
	if !reading.NeedsLogin {
		t.Fatal("expected NeedsLogin")
	}
	got := reading.VPNStatus()
	if got.State != domain.StateDisconnected {
		t.Fatalf("state = %s, want disconnected until signed in", got.State)
	}
}

func TestParseStatusSoleUserFallback(t *testing.T) {
	raw := `{
		"BackendState": "Running",
		"User": {"99": {"LoginName": "only@example.com"}}
	}`
	got := parseStatusJSON(raw)
	if got.Identity != "only@example.com" {
		t.Fatalf("identity = %q, want only@example.com", got.Identity)
	}
}

func TestParseStatusInvalidJSON(t *testing.T) {
	got := parseStatusJSON("not-json").VPNStatus()
	if got.Known {
		t.Fatal("unknown JSON must not clobber tracked state")
	}
}

func TestDevicesFromStatus(t *testing.T) {
	seen := time.Now().Add(-17 * 24 * time.Hour).UTC().Format(time.RFC3339)
	raw := `{
		"Version": "1.104.7-t0123abcd-g456",
		"BackendState": "Running",
		"MagicDNSSuffix": "example.ts.net.",
		"Self": {
			"HostName": "macbook",
			"DNSName": "macbook.example.ts.net.",
			"OS": "macOS",
			"UserID": 7,
			"TailscaleIPs": ["100.73.156.110"],
			"Online": true
		},
		"Peer": {
			"b": {
				"HostName": "phone",
				"DNSName": "phone.example.ts.net.",
				"OS": "iOS",
				"UserID": 7,
				"TailscaleIPs": ["100.121.7.3"],
				"Online": false,
				"LastSeen": "` + seen + `"
			},
			"a": {
				"HostName": "nas",
				"DNSName": "nas.example.ts.net.",
				"OS": "linux",
				"UserID": 7,
				"TailscaleIPs": ["100.93.249.95"],
				"Online": true,
				"Active": true,
				"ExitNodeOption": true,
				"PrimaryRoutes": ["192.168.1.0/24"],
				"CurAddr": "192.168.1.163:41641",
				"TxBytes": 225112,
				"RxBytes": 191136
			},
			"mullvad": {
				"DNSName": "se-sto.mullvad.ts.net.",
				"OS": "linux",
				"ExitNodeOption": true,
				"Online": true
			},
			"shared": {
				"HostName": "shared",
				"DNSName": "shared.example.ts.net.",
				"ShareeNode": true,
				"Online": true
			}
		},
		"User": {"7": {"LoginName": "nc_minkz@example.com"}}
	}`
	got := devicesFromStatus(raw)
	if len(got) != 3 {
		t.Fatalf("len = %d, want self + 2 peers (mullvad and sharee omitted)", len(got))
	}
	if !got[0].Self || got[0].Name != "macbook" || got[0].IP != "100.73.156.110" || got[0].Owner != "nc_minkz@" || got[0].Status != "-" {
		t.Fatalf("self = %+v", got[0])
	}
	if got[0].Version != "1.104.7" || got[0].OwnerLogin != "nc_minkz@example.com" || got[0].DNSName != "macbook.example.ts.net" {
		t.Fatalf("self details = %+v", got[0])
	}
	if got[1].Name != "nas" || got[1].Status != "active; offers exit node; direct 192.168.1.163:41641, tx 225112 rx 191136" {
		t.Fatalf("nas = %+v", got[1])
	}
	if !got[1].ExitNode || len(got[1].Subnets) != 1 || got[1].Version != "" || got[1].LastSeen != "" {
		t.Fatalf("nas details = %+v", got[1])
	}
	if got[2].Name != "phone" || !strings.HasPrefix(got[2].Status, "offline, last seen 17d ago") || got[2].Online || got[2].LastSeen == "" {
		t.Fatalf("phone = %+v", got[2])
	}
}

func TestDevicesFromStatusStopped(t *testing.T) {
	if devicesFromStatus(`{"BackendState":"Stopped"}`) != nil {
		t.Fatal("stopped tailscale has no device list")
	}
}

func TestLooksLikeDaemonDown(t *testing.T) {
	if !looksLikeDaemonDown("Failed to connect to local Tailscale daemon") {
		t.Fatal("expected daemon-down detection")
	}
}
