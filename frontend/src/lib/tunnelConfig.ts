/** Mirrors Go `setupTunnelName` for `~/.cloudflared/tobiro-<name>.yaml` paths. */
export function setupTunnelName(name: string): string {
  let slug = ''
  for (const ch of name.trim()) {
    if (
      (ch >= 'a' && ch <= 'z') ||
      (ch >= '0' && ch <= '9') ||
      ch === '-' ||
      ch === '.' ||
      ch === '_'
    ) {
      slug += ch
    } else if (ch >= 'A' && ch <= 'Z') {
      slug += ch.toLowerCase()
    } else if (ch === ' ') {
      slug += '-'
    }
  }
  slug = slug.replace(/^[-.]+|[-.]+$/g, '')
  if (!slug) return 'tobiro-mcp'
  return slug.slice(0, 64)
}

export function tunnelConfigFilePath(serviceName: string): string {
  return `~/.cloudflared/tobiro-${setupTunnelName(serviceName)}.yaml`
}

export function ingressValidateCommand(serviceName: string): string {
  const cfg = tunnelConfigFilePath(serviceName)
  return `cloudflared tunnel --config ${cfg} ingress validate`
}

export function ingressRuleCommand(serviceName: string, publicUrl: string): string {
  const cfg = tunnelConfigFilePath(serviceName)
  const url = publicUrl.trim()
  if (!url) return ''
  return `cloudflared tunnel --config ${cfg} ingress rule ${JSON.stringify(url)}`
}