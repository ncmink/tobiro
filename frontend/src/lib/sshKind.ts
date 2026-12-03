export function isSSHTunnel(kind: string | undefined): boolean {
  return kind === 'ssh'
}

export function isSSHSession(kind: string | undefined): boolean {
  return kind === 'ssh_session'
}

export function isSSHFamily(kind: string | undefined): boolean {
  return isSSHTunnel(kind) || isSSHSession(kind)
}