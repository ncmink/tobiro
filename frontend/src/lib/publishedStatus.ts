import type { main } from '@/lib/bindings'

function isNgrokService(service: Pick<main.PublishedServiceView, 'provider'>) {
  return service.provider === 'ngrok'
}

export function publishedLink(
  service: Pick<main.PublishedServiceView, 'provider' | 'effectivePublicUrl' | 'publicUrl'>,
  runtime: main.PublishedServiceRuntimeView | null | undefined,
): string {
  // The list snapshot can lag behind runtime when an assigned endpoint goes away.
  if (isNgrokService(service) && runtime) {
    return runtime.process === 'running' ? runtime.confirmedPublicUrl?.trim() || '' : ''
  }
  return runtime?.confirmedPublicUrl?.trim() || service.effectivePublicUrl?.trim() || service.publicUrl?.trim() || ''
}

/** User-facing presentation labels — not a backend state machine. */
export type PublishedPresentation =
  | 'stopped'
  | 'starting'
  | 'connecting'
  | 'tunnel_connected'
  | 'waiting_for_local'
  | 'public_unverified'
  | 'reachable'
  | 'no_route'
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
  service: Pick<
    main.PublishedServiceView,
    'hasTunnelToken' | 'hasNgrokAuthtoken' | 'consentCurrent' | 'provider'
  >,
  runtime: main.PublishedServiceRuntimeView | null | undefined,
): PublishedStatusStyle {
  const process = processOf(runtime)
  const tunnel = tunnelOf(runtime)
  const origin = originOf(runtime)
  const pub = publicOf(runtime)
  const err = (runtime?.error ?? '').trim()

  if (isNgrokService(service)) {
    if (!service.hasNgrokAuthtoken) {
      return style(
        'needs_attention',
        'ngrok token needed',
        'warn',
        false,
        'configure_tunnel',
        'Add your ngrok authtoken to start publishing.',
      )
    }
  } else if (!service.hasTunnelToken) {
    return style('needs_attention', 'Connector token needed', 'warn', false, 'configure_tunnel', 'Add a Cloudflare connector token to start publishing.')
  }
  if (!service.consentCurrent) {
    return style('needs_attention', 'Review required', 'warn', false, 'consent', 'Review what will be publicly accessible before starting.')
  }

  if (process === 'stopping') {
    return style('stopping', 'Stopping', 'warn', true, 'none', 'Waiting for the local connector to exit.')
  }
  if (process === 'starting') {
    return style('starting', 'Starting', 'info', true, 'stop', 'Starting the tunnel.')
  }
  if (process === 'failed' || (process === 'stopped' && err)) {
    return style(
      'needs_attention',
      'Could not stay online',
      'bad',
      false,
      'retry',
      err || 'The connector stopped unexpectedly.',
    )
  }
  if (!process || process === 'stopped') {
    return style('stopped', 'Stopped', 'muted', false, 'start', 'Not running.')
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
          'Start your local app or check its address.',
        )
      }
      if (pub === 'reachable') {
        // The ngrok probe keeps 404 responses from the app reachable at the transport level.
        if (isNgrokService(service) && runtime?.detail?.startsWith('public HTTP 404 from the app')) {
          return style('no_route', 'No route at this URL', 'warn', false, 'none',
            'Tunnel works, but your app returns 404 here.')
        }
        return style('reachable', 'Reachable', 'ok', false, 'stop', 'The public link responded through the tunnel.')
      }
      if (pub === 'http_error') {
        return style(
          'public_error',
          'Public link returns an error',
          'warn',
          false,
          'verify_public',
          isNgrokService(service)
            ? 'The link returned an HTTP error. Check the published path and your app.'
            : 'The link returned an HTTP error. Check the published path and the Cloudflare route.',
        )
      }
      if (pub === 'unreachable') {
        return style(
          'needs_attention',
          'Public link unavailable',
          'warn',
          false,
          'verify_public',
          isNgrokService(service)
            ? 'Check whether the endpoint is online in ngrok, then check the link again.'
            : 'Check the public hostname and the Cloudflare route, then check the link again.',
        )
      }
      if (origin === 'available') {
        return style(
          'public_unverified',
          'Link not checked',
          'info',
          false,
          'verify_public',
          'Tunnel connected.',
        )
      }
      return style(
        'tunnel_connected',
        'Tunnel connected',
        'info',
        false,
        'stop',
        'Local app not confirmed yet.',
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
    else if (['needs_attention', 'public_error', 'no_route', 'waiting_for_local'].includes(status.id)) needsAttention += 1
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
      return 'Add token'
    case 'consent':
      return 'Review & start'
    case 'check_local':
      return 'Check local service'
    case 'verify_public':
      return 'Check link'
    default:
      return ''
  }
}
