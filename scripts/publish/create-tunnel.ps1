# Tobiro — create a Cloudflare Named Tunnel for a Published Service (Windows).
#
# Uses your own Cloudflare login (`cloudflared tunnel login`). No API keys are
# requested and nothing is sent to Tobiro. At the end it prints the values for
# Tobiro's "Add published service" dialog and copies the connector token to the
# clipboard.
#
# Usage:
#   powershell -ExecutionPolicy Bypass -File create-tunnel.ps1 -Name tobiro-mcp `
#     -Hostname mcp.example.com -Origin http://127.0.0.1:17890 -Path /mcp
param(
  [string]$Name = "tobiro-mcp",
  [string]$Hostname = "",
  [string]$Origin = "http://127.0.0.1:17890",
  [string]$Path = "/mcp",
  [switch]$OverwriteDns
)
$ErrorActionPreference = "Stop"
$MinVersion = [version]"2025.4.0"

function Say($m)  { Write-Host "==> $m" -ForegroundColor Cyan }
function Warn($m) { Write-Host "!! $m" -ForegroundColor Yellow }
function Die($m)  { Write-Host "xx $m" -ForegroundColor Red; exit 1 }

# ---------------------------------------------------------------- device
$arch = $env:PROCESSOR_ARCHITECTURE
switch ($arch) {
  "AMD64" { $cfArch = "amd64" }
  "ARM64" { $cfArch = "amd64"; Warn "ARM64 Windows: using the amd64 build under emulation" }
  "x86"   { $cfArch = "386" }
  default { Die "Unsupported CPU architecture: $arch" }
}
Say "Device: windows/$cfArch ($([Environment]::OSVersion.VersionString))"

# ---------------------------------------------------------------- cloudflared
function Get-CfVersion($exe) {
  $out = & $exe --version 2>$null
  if ($out -match '(\d{4}\.\d+\.\d+)') { return [version]$Matches[1] }
  return $null
}

function Install-Cloudflared {
  if (Get-Command winget -ErrorAction SilentlyContinue) {
    Say "Installing/upgrading cloudflared with winget"
    winget install --id Cloudflare.cloudflared -e --silent --accept-source-agreements --accept-package-agreements | Out-Null
    winget upgrade --id Cloudflare.cloudflared -e --silent --accept-source-agreements --accept-package-agreements | Out-Null
    $env:Path = [Environment]::GetEnvironmentVariable("Path", "Machine") + ";" + [Environment]::GetEnvironmentVariable("Path", "User")
    $cmd = Get-Command cloudflared -ErrorAction SilentlyContinue
    if ($cmd) { return $cmd.Source }
  }
  $dir = Join-Path $env:LOCALAPPDATA "Programs\cloudflared"
  New-Item -ItemType Directory -Force -Path $dir | Out-Null
  $exe = Join-Path $dir "cloudflared.exe"
  $url = "https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-windows-$cfArch.exe"
  Say "Downloading $url"
  Invoke-WebRequest -UseBasicParsing -Uri $url -OutFile $exe
  Warn "Add $dir to PATH so Tobiro can find cloudflared (or set it in Tobiro)."
  return $exe
}

$cmd = Get-Command cloudflared -ErrorAction SilentlyContinue
$cf = if ($cmd) { $cmd.Source } else { Warn "cloudflared not found"; Install-Cloudflared }
$ver = Get-CfVersion $cf
if (-not $ver -or $ver -lt $MinVersion) {
  Warn "cloudflared $ver is older than $MinVersion (needed for --token-file)"
  $cf = Install-Cloudflared
  $ver = Get-CfVersion $cf
  if (-not $ver -or $ver -lt $MinVersion) { Die "cloudflared $ver is still too old; install $MinVersion+ manually" }
}
Say "cloudflared $ver at $cf"

# ---------------------------------------------------------------- inputs
if (-not $Hostname) {
  $def = "kube-mcp.biebie.net"
  $Hostname = Read-Host "Public hostname [$def]"
  if (-not $Hostname) { $Hostname = $def }
}
if (-not $Hostname) { Die "A public hostname is required" }
if ($Name -notmatch '^[A-Za-z0-9._-]{1,64}$') { Die "Tunnel name may only use letters, digits, . _ -" }
if ($Hostname -notmatch '^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$') { Die "Invalid hostname: $Hostname" }
if ($Origin -notmatch '^http://(127\.0\.0\.1|localhost|\[::1\]):\d+') { Die "Origin must be a loopback URL such as http://127.0.0.1:17890" }

# ---------------------------------------------------------------- login
$cert = if ($env:TUNNEL_ORIGIN_CERT) { $env:TUNNEL_ORIGIN_CERT } else { Join-Path $env:USERPROFILE ".cloudflared\cert.pem" }
if (-not (Test-Path $cert)) {
  Say "Opening the browser to authorise cloudflared for your Cloudflare zone"
  & $cf tunnel login
}

# ---------------------------------------------------------------- tunnel
function Find-TunnelId {
  $json = & $cf tunnel list --name $Name --output json 2>$null
  if (-not $json) { return $null }
  $items = $json | ConvertFrom-Json
  if ($items -and $items.Count -gt 0) { return $items[0].id }
  return $null
}

$tunnelId = Find-TunnelId
if ($tunnelId) {
  Say "Reusing existing tunnel $Name ($tunnelId)"
} else {
  Say "Creating tunnel $Name"
  & $cf tunnel create $Name | Out-Null
  $tunnelId = Find-TunnelId
  if (-not $tunnelId) { Die "Tunnel was created but its UUID could not be read" }
}

$ingressPath = if ($Path) { if ($Path.StartsWith("/")) { $Path } else { "/$Path" } } else { "/" }
$base = $Origin.TrimEnd("/")
$serviceUrl = if ($ingressPath -eq "/") { $base } elseif ($base.EndsWith($ingressPath)) { $base } else { "$base$ingressPath" }
$cfDir = Join-Path $env:USERPROFILE ".cloudflared"
$configFile = Join-Path $cfDir "tobiro-$Name.yaml"
$credFile = Join-Path $cfDir "$tunnelId.json"
New-Item -ItemType Directory -Force -Path $cfDir | Out-Null
if (-not (Test-Path $credFile)) { Warn "Missing $credFile" }

$config = @"
# Managed by Tobiro scripts/publish/create-tunnel.ps1
tunnel: $tunnelId
credentials-file: $credFile
ingress:
  - hostname: $Hostname
    path: $ingressPath
    service: $serviceUrl
  - service: http_status:404
"@
Say "Writing ingress config $configFile"
Set-Content -Path $configFile -Value $config -Encoding UTF8
& $cf tunnel --config $configFile ingress validate
if ($LASTEXITCODE -ne 0) { Die "ingress config invalid: $configFile" }

Say "DNS CNAME $Hostname"
$routeArgs = @("tunnel", "route", "dns")
if ($OverwriteDns) { $routeArgs += "--overwrite-dns" }
& $cf @routeArgs $tunnelId $Hostname
if ($LASTEXITCODE -ne 0) {
  Warn "DNS route failed. Re-run with -OverwriteDns or fix DNS in the Cloudflare Dashboard."
}

$token = (& $cf tunnel token $tunnelId | Out-String).Trim()
if (-not $token) { Die "Could not fetch the connector token" }
Set-Clipboard -Value $token

Write-Host ""
Write-Host "Paste these into Tobiro -> Published Services -> Add service:"
Write-Host ""
Write-Host "  Service name        $Name"
Write-Host "  Tunnel UUID         $tunnelId"
Write-Host "  Connector token     (copied to clipboard)"
Write-Host "  Local origin URL    $serviceUrl"
Write-Host "  Public hostname     $Hostname"
Write-Host "  Endpoint path       $ingressPath"
Write-Host ""
Write-Host "Ingress config        $configFile"
Write-Host "Public URL (Grok)     https://${Hostname}${ingressPath}"
Write-Host ""
Write-Host "Keep the token private. Tobiro stores it in the OS credential store."
Write-Host ""
Write-Host "Cloudflare Dashboard may show this tunnel as Inactive until a connector runs (Start in Tobiro)."
Write-Host "That does not mean creation failed."
