import type { domain } from '@/lib/bindings'

export type SshPolicyId = 'automatic' | 'prefer_pqc' | 'require_pqc' | 'custom'

export function policyViewToId(raw: domain.SSHSecurityPolicy | undefined): SshPolicyId {
  return raw || 'automatic'
}

export interface PolicyOption {
  id: SshPolicyId
  label: string
  description: string
  warn?: string
}

export const SSH_POLICY_OPTIONS: PolicyOption[] = [
  {
    id: 'automatic',
    label: 'Automatic (recommended)',
    description: 'Uses Tobiro’s defaults. Tries Post-Quantum first and allows standard SSH if the server needs it.',
  },
  {
    id: 'prefer_pqc',
    label: 'Prefer Post-Quantum',
    description: 'Explicitly prioritizes Post-Quantum key exchange. Standard SSH is still allowed as a fallback.',
  },
  {
    id: 'require_pqc',
    label: 'Require Post-Quantum',
    description: 'Connects only if both sides can use Post-Quantum key exchange. No standard SSH fallback.',
    warn: 'Servers without compatible ML-KEM support will not connect.',
  },
  {
    id: 'custom',
    label: 'Custom (advanced)',
    description: 'Offers only the algorithms you list, in order.',
    warn: 'The server must support at least one of the listed algorithms.',
  },
]

const kexNamePattern = /^[a-z0-9][a-z0-9.@+-]{0,63}$/

export function validateCustomKexLines(raw: string): string | null {
  const lines = raw
    .split(/[\n,]+/)
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean)
  if (lines.length === 0) {
    return 'Enter at least one key exchange algorithm.'
  }
  if (lines.length > 16) {
    return 'At most 16 algorithms.'
  }
  const seen = new Set<string>()
  for (const line of lines) {
    if (!kexNamePattern.test(line)) {
      return `Invalid name: ${line}`
    }
    if (seen.has(line)) {
      return `Duplicate: ${line}`
    }
    seen.add(line)
  }
  return null
}

export function customKexFromText(raw: string): string[] {
  return raw
    .split(/[\n,]+/)
    .map((s) => s.trim().toLowerCase())
    .filter(Boolean)
}

export function customKexToText(list: string[] | null | undefined): string {
  return (list ?? []).join('\n')
}

export type SecurityTone = 'ok' | 'warn' | 'muted' | 'bad'

export interface SecurityPresentation {
  label: string
  tone: SecurityTone
  hint: string
}

export function securityPresentation(
  sec: { status: string; error?: string } | undefined | null,
  state: string,
): SecurityPresentation {
  if (state === 'disconnected' || state === 'disconnecting') {
    return { label: 'Not connected', tone: 'muted', hint: 'Connect to see what this server supports.' }
  }
  if (state === 'failed' && sec?.status !== 'policy_rejected') {
    return { label: 'Connection failed', tone: 'muted', hint: 'No active SSH session.' }
  }
  if (state === 'connecting') {
    return sec?.status === 'negotiating'
      ? { label: 'Checking server…', tone: 'muted', hint: 'Negotiating SSH key exchange.' }
      : { label: 'Connecting…', tone: 'muted', hint: 'Waiting for the SSH tunnel to be ready.' }
  }
  if (!sec) {
    return { label: 'Not reported', tone: 'muted', hint: 'Tobiro could not confirm what key exchange this session used.' }
  }
  switch (sec.status) {
    case 'pqc_hybrid':
      return {
        label: 'Post-Quantum active',
        tone: 'ok',
        hint: 'This session used hybrid Post-Quantum key exchange. Server and account authentication are unchanged.',
      }
    case 'classical_only':
      return {
        label: 'Standard SSH',
        tone: 'warn',
        hint: 'This session is encrypted, but did not use Post-Quantum key exchange.',
      }
    case 'negotiating':
      return { label: 'Negotiating…', tone: 'muted', hint: 'Handshake in progress.' }
    case 'policy_rejected':
      return {
        label: 'Blocked by policy',
        tone: 'bad',
        hint: sec.error || 'The security policy blocked this connection.',
      }
    case 'disconnected':
      return { label: 'Disconnected', tone: 'muted', hint: 'No active SSH session.' }
    default:
      return { label: 'Unknown', tone: 'muted', hint: 'Negotiation details are unavailable.' }
  }
}

export function policyLabel(policy: string | undefined): string {
  const p = (policy || 'automatic').trim() as SshPolicyId
  return SSH_POLICY_OPTIONS.find((o) => o.id === p)?.label.replace(/ \(.+\)$/, '') ?? p
}