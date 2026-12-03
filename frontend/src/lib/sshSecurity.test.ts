import assert from 'node:assert/strict'
import { describe, it } from 'node:test'

import {
  customKexFromText,
  securityPresentation,
  validateCustomKexLines,
} from './sshSecurity.ts'
import { coerceSession } from './state.ts'

describe('sshSecurity', () => {
  it('validates custom kex names', () => {
    assert.equal(validateCustomKexLines('mlkem768x25519-sha256'), null)
    assert.ok(validateCustomKexLines(''))
    assert.ok(validateCustomKexLines('BAD NAME'))
  })

  it('parses custom kex lines', () => {
    assert.deepEqual(customKexFromText('a\nb, c'), ['a', 'b', 'c'])
  })

  it('keeps negotiated security from live Wails events and clears it on disconnect', () => {
    const security = {
      status: 'pqc_hybrid',
      policy: 'prefer_pqc',
      keyExchange: 'mlkem768x25519-sha256',
      verifiedHostFingerprint: 'SHA256:test',
      clientAuthenticated: true,
      remoteEndpoint: 'example.test:22',
    }
    const live = coerceSession(JSON.stringify([{ profileId: 'target', state: 'connected', sshSecurity: security }]))
    assert.deepEqual(live?.sshSecurity, security)
    assert.equal(securityPresentation(live?.sshSecurity, 'connected').label, 'Post-Quantum active')
    assert.equal(coerceSession({ profileId: 'target', state: 'disconnected' })?.sshSecurity, null)
    assert.equal(securityPresentation(security, 'disconnected').label, 'Not connected')
  })

  it('distinguishes standard SSH, unavailable telemetry, and policy refusal', () => {
    assert.equal(securityPresentation({ status: 'classical_only' }, 'connected').label, 'Standard SSH')
    assert.equal(securityPresentation(null, 'connected').label, 'Not reported')
    assert.equal(securityPresentation(null, 'failed').label, 'Connection failed')
    assert.equal(securityPresentation({ status: 'policy_rejected' }, 'failed').label, 'Blocked by policy')
  })
})