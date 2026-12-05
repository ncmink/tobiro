package domain

// TailscaleDevice is one machine from `tailscale status` for the tailnet
// that is active on this connection.
type TailscaleDevice struct {
	IP      string `json:"ip"`
	IPv6    string `json:"ipv6"`
	Name    string `json:"name"`
	DNSName string `json:"dnsName"`
	// Owner is the login trimmed to "user@" like the CLI; OwnerLogin is the full login.
	Owner      string   `json:"owner"`
	OwnerLogin string   `json:"ownerLogin"`
	OS         string   `json:"os"`
	Version    string   `json:"version"`
	Online     bool     `json:"online"`
	Self       bool     `json:"self"`
	ExitNode   bool     `json:"exitNode"`
	Subnets    []string `json:"subnets"`
	Tags       []string `json:"tags"`
	LastSeen   string   `json:"lastSeen"`
	Status     string   `json:"status"`
}

// TailscaleDevices is the device list for one Tailscale connection.
// Known is false when status could not be read. Devices is empty when this
// connection's tailnet is not the one currently up.
type TailscaleDevices struct {
	Known   bool              `json:"known"`
	Detail  string            `json:"detail"`
	Devices []TailscaleDevice `json:"devices"`
}
