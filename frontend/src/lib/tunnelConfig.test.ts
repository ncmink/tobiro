import assert from 'node:assert/strict'
import { describe, it } from 'node:test'

import { ingressValidateCommand, setupTunnelName, tunnelConfigFilePath } from './tunnelConfig.ts'

describe('tunnelConfig', () => {
  it('slug matches setup script --name', () => {
    assert.equal(setupTunnelName('Travosis MCP'), 'travosis-mcp')
    assert.equal(tunnelConfigFilePath('travosis-mcp'), '~/.cloudflared/tobiro-travosis-mcp.yaml')
  })

  it('builds validate command', () => {
    assert.equal(
      ingressValidateCommand('travosis-mcp'),
      'cloudflared tunnel --config ~/.cloudflared/tobiro-travosis-mcp.yaml ingress validate',
    )
  })
})