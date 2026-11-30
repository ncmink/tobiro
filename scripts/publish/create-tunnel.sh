#!/usr/bin/env bash
# Tobiro — create a Cloudflare Named Tunnel for a Published Service (macOS / Linux).
#
# Uses your own Cloudflare login (`cloudflared tunnel login`). No API keys are
# requested and nothing is sent to Tobiro. At the end it prints the values for
# Tobiro's "Add published service" dialog and copies the connector token to the
# clipboard when possible.
#
# Usage:
#   bash create-tunnel.sh --name tobiro-mcp --hostname kube-mcp.biebie.net \
#     --origin http://127.0.0.1:17890 --path /mcp
set -euo pipefail

MIN_VERSION="2025.4.0"
NAME="tobiro-mcp"
HOSTNAME_FQDN=""
DEFAULT_HOSTNAME="kube-mcp.biebie.net"
ORIGIN="http://127.0.0.1:17890"
ENDPOINT_PATH="/mcp"
OVERWRITE_DNS=0
CLOUDFLARED_DIR="${HOME}/.cloudflared"

say()  { printf '\033[1;34m==>\033[0m %s\n' "$*"; }
warn() { printf '\033[1;33m!!\033[0m %s\n' "$*" >&2; }
die()  { printf '\033[1;31mxx\033[0m %s\n' "$*" >&2; exit 1; }

while [ $# -gt 0 ]; do
  case "$1" in
    --name) NAME="${2:-}"; shift 2 ;;
    --hostname) HOSTNAME_FQDN="${2:-}"; shift 2 ;;
    --origin) ORIGIN="${2:-}"; shift 2 ;;
    --path) ENDPOINT_PATH="${2:-}"; shift 2 ;;
    --overwrite-dns) OVERWRITE_DNS=1; shift ;;
    -h|--help) sed -n '2,12p' "$0"; exit 0 ;;
    *) die "Unknown argument: $1" ;;
  esac
done

ask() {
  local prompt="$1" default="$2" reply
  if [ -r /dev/tty ]; then
    printf '%s [%s]: ' "$prompt" "$default" > /dev/tty
    read -r reply < /dev/tty || reply=""
  else
    reply=""
  fi
  printf '%s' "${reply:-$default}"
}

normalize_path() {
  local p="${ENDPOINT_PATH:-/}"
  [ -z "$p" ] && p="/"
  [[ "$p" == /* ]] || p="/$p"
  printf '%s' "$p"
}

# Loopback service URL used in ingress (Biebie Kube MCP: …/mcp).
ingress_service_url() {
  local path base
  path="$(normalize_path)"
  base="${ORIGIN%%/}"
  if [ "$path" = "/" ]; then
    printf '%s' "$base"
    return
  fi
  if [[ "$base" == *"$path" ]]; then
    printf '%s' "$base"
    return
  fi
  printf '%s%s' "$base" "$path"
}

# ---------------------------------------------------------------- device
OS="$(uname -s)"
ARCH="$(uname -m)"
case "$OS" in
  Darwin) PLATFORM="darwin" ;;
  Linux)  PLATFORM="linux" ;;
  *) die "Unsupported OS: $OS (use create-tunnel.ps1 on Windows)" ;;
esac
case "$ARCH" in
  x86_64|amd64) CF_ARCH="amd64" ;;
  arm64|aarch64) CF_ARCH="arm64" ;;
  armv7l|armv6l|arm) CF_ARCH="arm" ;;
  i386|i686) CF_ARCH="386" ;;
  *) die "Unsupported CPU architecture: $ARCH" ;;
esac
say "Device: $PLATFORM/$CF_ARCH ($(uname -r))"

# ---------------------------------------------------------------- cloudflared
version_of() {
  "$1" --version 2>/dev/null | grep -Eo '[0-9]{4}\.[0-9]+\.[0-9]+' | head -n1
}

version_ok() {
  local IFS=.
  # shellcheck disable=SC2206
  local have=($1) need=($MIN_VERSION)
  for i in 0 1 2; do
    [ "${have[$i]:-0}" -gt "${need[$i]}" ] && return 0
    [ "${have[$i]:-0}" -lt "${need[$i]}" ] && return 1
  done
  return 0
}

install_cloudflared() {
  if [ "$PLATFORM" = "darwin" ] && command -v brew >/dev/null 2>&1; then
    say "Installing/upgrading cloudflared with Homebrew"
    brew install cloudflared >/dev/null 2>&1 || true
    brew upgrade cloudflared >/dev/null 2>&1 || true
    CF="$(command -v cloudflared || true)"
    return
  fi
  local bin_dir="$HOME/.local/bin" url
  mkdir -p "$bin_dir"
  if [ "$PLATFORM" = "darwin" ]; then
    url="https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-darwin-${CF_ARCH}.tgz"
    say "Downloading $url"
    curl -fsSL "$url" | tar -xz -C "$bin_dir" cloudflared
  else
    url="https://github.com/cloudflare/cloudflared/releases/latest/download/cloudflared-linux-${CF_ARCH}"
    say "Downloading $url"
    curl -fsSL -o "$bin_dir/cloudflared" "$url"
  fi
  chmod 0755 "$bin_dir/cloudflared"
  CF="$bin_dir/cloudflared"
  case ":$PATH:" in
    *":$bin_dir:"*) ;;
    *) warn "Add $bin_dir to PATH so Tobiro can find cloudflared (or set it in Tobiro)." ;;
  esac
}

CF="$(command -v cloudflared || true)"
if [ -z "$CF" ]; then
  warn "cloudflared not found"
  install_cloudflared
fi
[ -n "$CF" ] && [ -x "$CF" ] || die "cloudflared could not be installed"
VER="$(version_of "$CF")"
if [ -z "$VER" ] || ! version_ok "$VER"; then
  warn "cloudflared ${VER:-unknown} is older than $MIN_VERSION (needed for --token-file)"
  install_cloudflared
  VER="$(version_of "$CF")"
  version_ok "$VER" || die "cloudflared $VER is still too old; install $MIN_VERSION+ manually"
fi
say "cloudflared $VER at $CF"

# ---------------------------------------------------------------- inputs
[ -n "$HOSTNAME_FQDN" ] || HOSTNAME_FQDN="$(ask 'Public hostname' "$DEFAULT_HOSTNAME")"
[ -n "$HOSTNAME_FQDN" ] || die "A public hostname is required"
echo "$NAME" | grep -Eq '^[A-Za-z0-9._-]{1,64}$' || die "Tunnel name may only use letters, digits, . _ -"
echo "$HOSTNAME_FQDN" | grep -Eq '^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$' || die "Invalid hostname: $HOSTNAME_FQDN"
case "$ORIGIN" in
  http://127.0.0.1:*|http://localhost:*|http://\[::1\]:*) ;;
  *) die "Origin must be a loopback URL such as http://127.0.0.1:17890" ;;
esac

# ---------------------------------------------------------------- login
CERT="${TUNNEL_ORIGIN_CERT:-$HOME/.cloudflared/cert.pem}"
if [ ! -f "$CERT" ]; then
  say "Opening the browser to authorise cloudflared for your Cloudflare zone"
  "$CF" tunnel login
fi

# ---------------------------------------------------------------- tunnel
find_tunnel_id() {
  "$CF" tunnel list --name "$NAME" --output json 2>/dev/null \
    | grep -Eo '"id": *"[0-9a-f-]{36}"' | head -n1 | grep -Eo '[0-9a-f-]{36}' || true
}

TUNNEL_ID="$(find_tunnel_id)"
if [ -n "$TUNNEL_ID" ]; then
  say "Reusing existing tunnel $NAME ($TUNNEL_ID)"
else
  say "Creating tunnel $NAME"
  "$CF" tunnel create "$NAME" >/dev/null
  TUNNEL_ID="$(find_tunnel_id)"
  [ -n "$TUNNEL_ID" ] || die "Tunnel was created but its UUID could not be read"
fi

SERVICE_URL="$(ingress_service_url)"
ORIGIN_BASE="${ORIGIN%%/}"
INGRESS_PATH="$(normalize_path)"
CONFIG_FILE="${CLOUDFLARED_DIR}/tobiro-${NAME}.yaml"
CRED_FILE="${CLOUDFLARED_DIR}/${TUNNEL_ID}.json"
mkdir -p "$CLOUDFLARED_DIR"
if [ ! -f "$CRED_FILE" ]; then
  warn "Missing ${CRED_FILE}; if the tunnel is new, run: $CF tunnel create ${NAME}"
fi

say "Writing ingress config ${CONFIG_FILE}"
cat >"$CONFIG_FILE" <<YAML
# Managed by Tobiro scripts/publish/create-tunnel.sh — used via --config when Tobiro starts cloudflared.
tunnel: ${TUNNEL_ID}
credentials-file: ${CRED_FILE}
ingress:
  - hostname: ${HOSTNAME_FQDN}
    path: ${INGRESS_PATH}
    service: ${ORIGIN_BASE}
  - service: http_status:404
YAML
chmod 0600 "$CONFIG_FILE"

if ! "$CF" tunnel --config "$CONFIG_FILE" ingress validate; then
  die "ingress config is invalid — fix ${CONFIG_FILE}"
fi
if rule="$("$CF" tunnel --config "$CONFIG_FILE" ingress rule "https://${HOSTNAME_FQDN}${INGRESS_PATH}" 2>/dev/null)"; then
  say "Ingress rule match: ${rule:-ok}"
fi

say "DNS CNAME ${HOSTNAME_FQDN} → tunnel ${TUNNEL_ID}"
ROUTE_ARGS=(tunnel route dns)
[ "$OVERWRITE_DNS" = "1" ] && ROUTE_ARGS+=(--overwrite-dns)
if ! "$CF" "${ROUTE_ARGS[@]}" "$TUNNEL_ID" "$HOSTNAME_FQDN"; then
  warn "DNS route failed. Re-run with --overwrite-dns or fix DNS in the Cloudflare Dashboard."
fi

TOKEN="$("$CF" tunnel token "$TUNNEL_ID" | tr -d '\r\n')"
[ -n "$TOKEN" ] || die "Could not fetch the connector token"

COPIED=""
if command -v pbcopy >/dev/null 2>&1; then printf '%s' "$TOKEN" | pbcopy && COPIED=1
elif command -v wl-copy >/dev/null 2>&1; then printf '%s' "$TOKEN" | wl-copy && COPIED=1
elif command -v xclip >/dev/null 2>&1; then printf '%s' "$TOKEN" | xclip -selection clipboard && COPIED=1
fi

cat <<EOF

Paste these into Tobiro → Published Services → Add service:

  Service name        $NAME
  Tunnel UUID         $TUNNEL_ID
  Connector token     $( [ -n "$COPIED" ] && echo "(copied to clipboard)" || echo "$TOKEN" )
  Local origin URL    $SERVICE_URL
  Public hostname     $HOSTNAME_FQDN
  Endpoint path       $INGRESS_PATH

Ingress config      $CONFIG_FILE
Public URL (Grok)   https://${HOSTNAME_FQDN}${INGRESS_PATH}

Keep the token private. Tobiro stores it in the OS credential store.

Cloudflare Dashboard may show this tunnel as Inactive until a connector runs (Start in Tobiro).
That does not mean creation failed.
EOF
