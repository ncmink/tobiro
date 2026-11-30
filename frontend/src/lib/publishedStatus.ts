import type { main } from '@/lib/bindings'

/** User-facing presentation labels — not a backend state machine. */
export type PublishedPresentation =
  | 'stopped'
  | 'starting'
  | 'connecting'
  | 'tunnel_connected'
  | 'waiting_for_local'
  | 'public_unverified'
  | 'reachable'
  | 'public_error'
  | 'reconnecting'
  | 'needs_attention'
  | 'stopping'
  | 'unknown'

export type PublishedPrimaryAction =
  | 'start'
  | 'stop'
  | 'retry'
  | 'configure_tunnel'
  | 'consent'
  | 'check_local'
  | 'verify_public'
  | 'none'

export interface PublishedStatusStyle {
  id: PublishedPresentation
  label: string
  tone: 'muted' | 'info' | 'ok' | 'warn' | 'bad'
  busy: boolean
  primary: PublishedPrimaryAction
  hint: string
}

function processOf(rt: main.PublishedServiceRuntimeView | null | undefined) {
  return rt?.process ?? ''
}

function tunnelOf(rt: main.PublishedServiceRuntimeView | null | undefined) {
  return rt?.tunnel ?? ''
}

function originOf(rt: main.PublishedServiceRuntimeView | null | undefined) {
  return rt?.origin ?? ''
}

function publicOf(rt: main.PublishedServiceRuntimeView | null | undefined) {
  return rt?.public ?? ''
}

/**
 * Derive a single human-readable status from independent process / tunnel /
 * origin / public observations. Never treats "tunnel connected" as publicly
 * reachable.
 */
export function publishedPresentation(
  service: Pick<main.PublishedServiceView, 'hasTunnelToken' | 'consentCurrent'>,
  runtime: main.PublishedServiceRuntimeView | null | undefined,
): PublishedStatusStyle {
  const process = processOf(runtime)
  const tunnel = tunnelOf(runtime)
  const origin = originOf(runtime)
  const pub = publicOf(runtime)
  const err = (runtime?.error ?? '').trim()

  if (!service.hasTunnelToken) {
    return style('needs_attention', 'Configure tunnel', 'warn', false, 'configure_tunnel', 'Add a connector token before starting.')
  }
  if (!service.consentCurrent) {
    return style('needs_attention', 'Needs attention', 'warn', false, 'consent', 'Acknowledge publication risks before starting.')
  }

  if (process === 'stopping') {
    return style('stopping', 'Stopping', 'warn', true, 'none', 'Waiting for the local connector to exit.')
  }
  if (process === 'starting') {
    return style('starting', 'Starting', 'info', true, 'none', 'Starting the local connector.')
  }
  if (process === 'failed' || (process === 'stopped' && err)) {
    return style(
      'needs_attention',
      'Needs attention',
      'bad',
      false,
      'retry',
      err || 'The connector stopped unexpectedly.',
    )
  }
  if (!process || process === 'stopped') {
    return style('stopped', 'Stopped', 'muted', false, 'start', 'The connector is not running.')
  }

  if (process === 'running') {
    if (tunnel === 'failed' || (tunnel === 'disconnected' && err)) {
      return style('needs_attention', 'Needs attention', 'bad', false, 'retry', err || 'The tunnel could not stay connected.')
    }
    if (tunnel === 'connecting' || tunnel === 'unknown' || tunnel === '') {
      return style('connecting', 'Connecting', 'info', true, 'stop', 'Waiting for the tunnel to establish.')
    }
    if (tunnel === 'disconnected') {
      return style('reconnecting', 'Reconnecting', 'warn', true, 'stop', 'The connector is running but the tunnel dropped.')
    }
    if (tunnel === 'connected') {
      if (origin === 'unavailable') {
        return style(
          'waiting_for_local',
          'Waiting for local service',
          'warn',
          false,
          'check_local',
          'Tunnel is up, but the local origin did not answer.',
        )
      }
      if (pub === 'reachable') {
        return style('reachable', 'Reachable', 'ok', false, 'stop', 'The public URL answered through the tunnel.')
      }
      if (pub === 'http_error') {
        return style(
          'public_error',
          'Public URL returns an error',
          'warn',
          false,
          'verify_public',
          'The tunnel works, but this URL returns 404/5xx. Check the public path against the ingress rules or the app routes.',
        )
      }
      if (pub === 'unreachable') {
        return style(
          'needs_attention',
          'Needs attention',
          'warn',
          false,
          'verify_public',
          'Public probe failed. Confirm DNS and Cloudflare ingress routes.',
        )
      }
      if (origin === 'available') {
        return style(
          'public_unverified',
          'Public endpoint not verified',
          'info',
          false,
          'verify_public',
          'Tunnel and local origin look fine. Verify the public URL when ready.',
        )
      }
      return style(
        'tunnel_connected',
        'Tunnel connected',
        'info',
        false,
        'stop',
        'Tunnel is connected. Local origin has not been confirmed yet.',
      )
    }
  }

  return style('unknown', 'Unknown', 'muted', false, 'none', 'Waiting for observations.')
}

function style(
  id: PublishedPresentation,
  label: string,
  tone: PublishedStatusStyle['tone'],
  busy: boolean,
  primary: PublishedPrimaryAction,
  hint: string,
): PublishedStatusStyle {
  return { id, label, tone, busy, primary, hint }
}

export function publishedToneClasses(tone: PublishedStatusStyle['tone']): { text: string; dot: string; chip: string } {
  switch (tone) {
    case 'ok':
      return { text: 'text-ok', dot: 'bg-ok', chip: 'bg-ok/10 text-ok' }
    case 'warn':
      return { text: 'text-warn', dot: 'bg-warn', chip: 'bg-warn/10 text-warn' }
    case 'bad':
      return { text: 'text-bad', dot: 'bg-bad', chip: 'bg-bad/10 text-bad' }
    case 'info':
      return { text: 'text-info', dot: 'bg-info', chip: 'bg-info/10 text-info' }
    default:
      return { text: 'text-ink-muted', dot: 'bg-ink-faint', chip: 'bg-surface-2 text-ink-muted' }
  }
}

export function stageLabel(kind: 'process' | 'tunnel' | 'origin' | 'public', value: string | undefined): string {
  const v = value || 'unknown'
  switch (kind) {
    case 'process':
      if (v === 'running') return 'Running'
      if (v === 'starting') return 'Starting'
      if (v === 'stopping') return 'Stopping'
      if (v === 'failed') return 'Failed'
      if (v === 'stopped') return 'Stopped'
      return 'Unknown'
    case 'tunnel':
      if (v === 'connected') return 'Connected'
      if (v === 'connecting') return 'Connecting'
      if (v === 'disconnected') return 'Disconnected'
      if (v === 'failed') return 'Failed'
      return 'Unknown'
    case 'origin':
      if (v === 'available') return 'Reachable'
      if (v === 'unavailable') return 'Unreachable'
      if (v === 'checking') return 'Checking'
      return 'Unknown'
    case 'public':
      if (v === 'reachable') return 'Reachable'
      if (v === 'http_error') return 'HTTP error'
      if (v === 'unreachable') return 'Unreachable'
      if (v === 'unverified') return 'Not verified'
      return 'Unknown'
  }
}

export interface PublishedSummary {
  total: number
  reachable: number
  needsAttention: number
  stopped: number
}

export function summarisePublished(
  services: main.PublishedServiceView[],
  runtimes: Record<string, main.PublishedServiceRuntimeView | undefined>,
): PublishedSummary {
  let reachable = 0
  let needsAttention = 0
  let stopped = 0
  for (const svc of services) {
    const status = publishedPresentation(svc, runtimes[svc.id])
    if (status.id === 'reachable') reachable += 1
    else if (status.id === 'needs_attention' || status.id === 'public_error') needsAttention += 1
    else if (status.id === 'stopped') stopped += 1
  }
  return { total: services.length, reachable, needsAttention, stopped }
}

export function primaryActionLabel(action: PublishedPrimaryAction): string {
  switch (action) {
    case 'start':
      return 'Start'
    case 'stop':
      return 'Stop'
    case 'retry':
      return 'Retry'
    case 'configure_tunnel':
      return 'Configure tunnel'
    case 'consent':
      return 'Acknowledge risks'
    case 'check_local':
      return 'Check local service'
    case 'verify_public':
      return 'Verify again'
    default:
      return ''
  }
}
