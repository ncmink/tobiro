import assert from 'node:assert/strict'
import { describe, it } from 'node:test'

import type { main } from '@/lib/bindings'

import { publishedLink, publishedPresentation, summarisePublished } from './publishedStatus.ts'

function service(partial: Partial<main.PublishedServiceView> = {}): main.PublishedServiceView {
  return {
    id: 's1',
    name: 'Travois',
    provider: 'cloudflare' as main.PublishedServiceView['provider'],
    tunnelId: 'uuid',
    authMode: 'remotely_managed_token' as main.PublishedServiceView['authMode'],
    secretRef: 'tobiro/s1/tunnel',
    originHost: '127.0.0.1',
    originPort: 8788,
    publicHostname: 'travosis-mcp.biebie.net',
    metricsListen: '127.0.0.1:0',
    configRevision: 1,
    createdAt: '',
    updatedAt: '',
    hasTunnelToken: true,
    hasNgrokAuthtoken: false,
    originUrl: 'http://127.0.0.1:8788',
    publicUrl: 'https://travosis-mcp.biebie.net',
    effectivePublicUrl: 'https://travosis-mcp.biebie.net',
    consentCurrent: true,
    ...partial,
  }
}

function runtime(partial: Partial<main.PublishedServiceRuntimeView>): main.PublishedServiceRuntimeView {
  return {
    serviceId: 's1',
    process: 'stopped',
    tunnel: 'unknown',
    origin: 'unknown',
    public: 'unverified',
    logTail: [],
    ...partial,
  }
}

describe('publishedPresentation', () => {
  it('asks for a connector token before anything else', () => {
    const status = publishedPresentation(service({ hasTunnelToken: false }), null)
    assert.equal(status.primary, 'configure_tunnel')
  })

  it('treats a Cloudflare public HTTP 404 as an error, not reachable', () => {
    const status = publishedPresentation(
      service(),
      runtime({ process: 'running', tunnel: 'connected', origin: 'available', public: 'http_error' }),
    )
    assert.equal(status.id, 'public_error')
    assert.equal(status.tone, 'warn')
  })

  it('distinguishes an ngrok app 404 from an offline link and a reachable route', () => {
    const svc = service({ provider: 'ngrok' as main.PublishedServiceView['provider'], hasNgrokAuthtoken: true })
    const online = runtime({ process: 'running', tunnel: 'connected', origin: 'available', public: 'reachable' })
    const noRoute = { ...online, detail: 'public HTTP 404 from the app — tunnel works; this path has no route in the app' }
    assert.equal(publishedPresentation(svc, noRoute).id, 'no_route')
    assert.equal(publishedPresentation(svc, online).id, 'reachable')
    const offline = publishedPresentation(svc, { ...online, public: 'unreachable', detail: 'public HTTP 404 — ngrok edge error ERR_NGROK_3200' })
    assert.equal(offline.label, 'Public link unavailable')
    assert.doesNotMatch(offline.hint, /Cloudflare/)
    assert.deepEqual(summarisePublished([svc], { [svc.id]: noRoute }), {
      total: 1, reachable: 0, needsAttention: 1, stopped: 0,
    })
  })

  it('does not treat a connected tunnel as publicly reachable', () => {
    const status = publishedPresentation(
      service(),
      runtime({
        process: 'running',
        tunnel: 'connected',
        origin: 'available',
        public: 'unverified',
      }),
    )
    assert.equal(status.id, 'public_unverified')
    assert.equal(/reachable/i.test(status.label), false)
  })

  it('waits for the local service when origin is down', () => {
    const status = publishedPresentation(
      service(),
      runtime({
        process: 'running',
        tunnel: 'connected',
        origin: 'unavailable',
        public: 'unverified',
      }),
    )
    assert.equal(status.id, 'waiting_for_local')
    assert.equal(status.primary, 'check_local')
  })

  it('marks stopped without an error as stopped', () => {
    const status = publishedPresentation(service(), runtime({ process: 'stopped' }))
    assert.equal(status.id, 'stopped')
    assert.equal(status.primary, 'start')
  })

  it('marks stopped with an error as needs attention', () => {
    const status = publishedPresentation(
      service(),
      runtime({ process: 'stopped', error: 'exit status 1' }),
    )
    assert.equal(status.id, 'needs_attention')
    assert.equal(status.primary, 'retry')
  })

  it('preserves an arbitrary public hostname in presentation inputs', () => {
    const svc = service({ publicHostname: 'travosis-mcp.biebie.net' })
    assert.equal(svc.publicHostname, 'travosis-mcp.biebie.net')
  })
})

describe('publishedLink', () => {
  it('uses the confirmed ngrok link and discards an old link when the endpoint stops', () => {
    const svc = service({
      provider: 'ngrok' as main.PublishedServiceView['provider'],
      publicUrl: '',
      effectivePublicUrl: 'https://old.ngrok-free.app/',
    })
    const current = 'https://current.ngrok-free.app/health'
    assert.equal(publishedLink(svc, runtime({ process: 'running', confirmedPublicUrl: current })), current)
    assert.equal(publishedLink(svc, runtime({ process: 'starting' })), '')
    assert.equal(publishedLink(svc, runtime({ process: 'running' })), '')
    assert.equal(publishedLink(svc, runtime({ process: 'stopped' })), '')
  })

  it('keeps the configured Cloudflare link when the connector is stopped', () => {
    const svc = service()
    assert.equal(publishedLink(svc, runtime({ process: 'stopped' })), svc.publicUrl)
  })
})

describe('summarisePublished', () => {
  it('counts reachable only from verified public probes', () => {
    const services = [service({ id: 'a' }), service({ id: 'b' }), service({ id: 'c' })]
    const runtimes = {
      a: runtime({
        serviceId: 'a',
        process: 'running',
        tunnel: 'connected',
        origin: 'available',
        public: 'reachable',
      }),
      b: runtime({
        serviceId: 'b',
        process: 'running',
        tunnel: 'connected',
        origin: 'available',
        public: 'unverified',
      }),
      c: runtime({ serviceId: 'c', process: 'stopped' }),
    }
    assert.deepEqual(summarisePublished(services, runtimes), {
      total: 3,
      reachable: 1,
      needsAttention: 0,
      stopped: 1,
    })
  })
})
