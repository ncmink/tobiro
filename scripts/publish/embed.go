// Package publishscripts embeds the Cloudflare tunnel setup scripts offered in
// the Add published service dialog.
package publishscripts

import _ "embed"

//go:embed create-tunnel.sh
var Bash string

//go:embed create-tunnel.ps1
var PowerShell string
