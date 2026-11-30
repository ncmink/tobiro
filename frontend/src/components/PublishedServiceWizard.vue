<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import AppModal from '@/components/AppModal.vue'
import IngressValidateHint from '@/components/IngressValidateHint.vue'
import PublishSetupScript from '@/components/PublishSetupScript.vue'
import TunnelConnectorTokenHint from '@/components/TunnelConnectorTokenHint.vue'
import { domain } from '@/lib/bindings'
import type { main } from '@/lib/bindings'
import { errorMessage } from '@/lib/state'

const props = defineProps<{
  saving?: boolean
  savingHint?: string
  error?: string
}>()

const emit = defineEmits<{
  close: []
  save: [input: main.PublishedServiceInputView]
}>()

type Preset = 'mcp' | 'web' | 'api' | 'custom'
type TunnelChoice = 'existing' | 'guided' | 'local_import'

const step = ref(1)
const preset = ref<Preset>('mcp')
const name = ref('')
const originUrl = ref('http://127.0.0.1:8788')
const endpointPath = ref('/mcp')
const tunnelChoice = ref<TunnelChoice>('existing')
const tunnelId = ref('')
const token = ref('')
/** When true, Save runs `cloudflared tunnel token` on this Mac (up to ~90s). */
const autoFetchToken = ref(false)
const configPath = ref('')
const localError = ref('')
const publicHost = ref('')
const autoReconnect = ref(false)
const startAtLaunch = ref(false)

const localTest = ref<'idle' | 'checking' | 'ok' | 'fail'>('idle')
const localTestDetail = ref('')

const presets: { id: Preset; title: string; blurb: string; path: string; origin: string }[] = [
  {
    id: 'mcp',
    title: 'MCP Server',
    blurb: 'Suggests an /mcp path. Tobiro does not implement MCP itself.',
    path: '/mcp',
    origin: 'http://127.0.0.1:8788',
  },
  {
    id: 'web',
    title: 'Web Application',
    blurb: 'Typical local web app on loopback.',
    path: '/',
    origin: 'http://127.0.0.1:3000',
  },
  {
    id: 'api',
    title: 'REST API',
    blurb: 'HTTP API on loopback.',
    path: '/',
    origin: 'http://127.0.0.1:8080',
  },
  {
    id: 'custom',
    title: 'Custom HTTP Service',
    blurb: 'Any loopback HTTP origin and path.',
    path: '/',
    origin: 'http://127.0.0.1:8788',
  },
]

watch(preset, (id) => {
  const p = presets.find((x) => x.id === id)
  if (!p) return
  endpointPath.value = p.path
  if (!name.value.trim()) originUrl.value = p.origin
})

const steps = [
  { n: 1, label: 'Service' },
  { n: 2, label: 'Tunnel' },
  { n: 3, label: 'Public URL' },
  { n: 4, label: 'Review' },
]

const canNext = computed(() => {
  if (step.value === 1) {
    try {
      const u = new URL(originUrl.value)
      return !!name.value.trim() && (u.hostname === '127.0.0.1' || u.hostname === 'localhost')
    } catch {
      return false
    }
  }
  if (step.value === 2) {
    if (tunnelChoice.value === 'local_import') return false
    return !!tunnelId.value.trim()
  }
  if (step.value === 3) return !!publicHost.value.trim()
  return true
})

function parseOrigin(raw: string) {
  const u = new URL(raw)
  return {
    originHost: u.hostname,
    originPort: Number(u.port || (u.protocol === 'https:' ? 443 : 80)),
    originPath: u.pathname === '/' ? '' : u.pathname,
  }
}

async function testLocal() {
  localTest.value = 'checking'
  localTestDetail.value = ''
  try {
    const ctrl = new AbortController()
    const timer = window.setTimeout(() => ctrl.abort(), 2500)
    const res = await fetch(originUrl.value, { signal: ctrl.signal, redirect: 'manual' })
    window.clearTimeout(timer)
    localTest.value = 'ok'
    localTestDetail.value = `Local origin answered HTTP ${res.status}. This only checks loopback reachability.`
  } catch (e) {
    localTest.value = 'fail'
    localTestDetail.value = errorMessage(e) || 'No response from the local origin.'
  }
}

function next() {
  if (!canNext.value) return
  step.value = Math.min(4, step.value + 1)
}

function back() {
  step.value = Math.max(1, step.value - 1)
}

function submit() {
  localError.value = ''
  const pasted = token.value.trim()
  if (!pasted && !autoFetchToken.value) {
    localError.value =
      'Paste a connector token from Cloudflare Dashboard, or turn on automatic fetch on step Tunnel.'
    return
  }
  const o = parseOrigin(originUrl.value)
  const path = endpointPath.value.trim() || '/'
  const input: main.PublishedServiceInputView = {
    name: name.value.trim(),
    provider: domain.PublishProvider.PublishProviderCloudflare,
    tunnelId: tunnelId.value.trim(),
    tunnelName: '',
    authMode: domain.TunnelAuthMode.TunnelAuthRemotelyManagedToken,
    originHost: o.originHost,
    originPort: o.originPort,
    originPath: o.originPath,
    publicHostname: publicHost.value.trim(),
    publicPath: path,
    cloudflaredPath: '',
    tunnelConfigPath: configPath.value.trim(),
    metricsListen: '',
    autoReconnect: autoReconnect.value,
    startAtLaunch: startAtLaunch.value,
    notes: '',
    tunnelToken: pasted,
    fetchTunnelToken: !pasted && autoFetchToken.value,
  }
  emit('save', input)
}

const publicPreview = computed(() => {
  const host = publicHost.value.trim().toLowerCase()
  if (!host) return ''
  let path = endpointPath.value.trim() || '/'
  if (!path.startsWith('/')) path = `/${path}`
  return `https://${host}${path === '/' ? '' : path}`
})
</script>

<template>
  <AppModal title="Publish a local service" subtitle="Four short steps. Routes stay in your Cloudflare account." width="max-w-2xl" @close="emit('close')">
    <ol class="mb-5 flex flex-wrap gap-2">
      <li
        v-for="s in steps"
        :key="s.n"
        class="inline-flex items-center gap-2 rounded-full px-2.5 py-1 text-xs font-medium"
        :class="s.n === step ? 'bg-brand/15 text-brand' : s.n < step ? 'bg-ok/10 text-ok' : 'bg-surface-2 text-ink-faint'"
      >
        <span class="grid h-5 w-5 place-items-center rounded-full bg-surface-0/40 text-[10px]">{{ s.n }}</span>
        {{ s.label }}
      </li>
    </ol>

    <div v-if="step === 1" class="space-y-4">
      <p class="text-sm text-ink-muted">Presets only fill convenient defaults. Tobiro does not implement MCP, HTTP APIs, or your app.</p>
      <div class="grid gap-2 sm:grid-cols-2">
        <button
          v-for="p in presets"
          :key="p.id"
          type="button"
          class="rounded-xl border px-3 py-3 text-left transition"
          :class="preset === p.id ? 'border-brand bg-brand/10' : 'border-line bg-surface-2 hover:border-line-strong'"
          @click="preset = p.id"
        >
          <p class="text-sm font-semibold text-ink">{{ p.title }}</p>
          <p class="mt-1 text-xs text-ink-muted">{{ p.blurb }}</p>
        </button>
      </div>
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-name">Service name</label>
        <input
          id="wiz-name"
          v-model="name"
          required
          placeholder="Travois"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 text-sm text-ink outline-none focus:border-brand"
        />
      </div>
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-origin">Local origin URL</label>
        <input
          id="wiz-origin"
          v-model="originUrl"
          spellcheck="false"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-brand"
        />
        <p class="mt-1 text-xs text-ink-faint">Loopback only (127.0.0.1 / localhost). Tobiro does not scan local ports.</p>
      </div>
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-path">Endpoint path</label>
        <input
          id="wiz-path"
          v-model="endpointPath"
          spellcheck="false"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-brand"
        />
      </div>
      <div class="flex flex-wrap items-center gap-2">
        <button type="button" class="btn-ghost text-xs" :disabled="localTest === 'checking'" @click="testLocal">
          {{ localTest === 'checking' ? 'Testing…' : 'Test local connection' }}
        </button>
        <p v-if="localTest === 'ok'" class="text-xs text-ok">{{ localTestDetail }}</p>
        <p v-else-if="localTest === 'fail'" class="text-xs text-warn">{{ localTestDetail }}</p>
      </div>
    </div>

    <div v-else-if="step === 2" class="space-y-4">
      <p class="text-sm text-ink-muted">
        Tobiro stores a connector token and runs cloudflared locally. A Tunnel UUID alone is not enough to connect.
      </p>
      <div class="space-y-2">
        <label class="flex cursor-pointer gap-3 rounded-xl border border-line bg-surface-2 p-3">
          <input v-model="tunnelChoice" type="radio" value="existing" class="mt-1" />
          <span>
            <span class="block text-sm font-semibold text-ink">Connect an existing remotely managed tunnel</span>
            <span class="mt-1 block text-xs text-ink-muted">Paste the tunnel UUID and optionally the connector token from Cloudflare Dashboard.</span>
          </span>
        </label>
        <label class="flex cursor-pointer gap-3 rounded-xl border border-line bg-surface-2 p-3">
          <input v-model="tunnelChoice" type="radio" value="guided" class="mt-1" />
          <span>
            <span class="block text-sm font-semibold text-ink">Set up a new tunnel with guided instructions</span>
            <span class="mt-1 block text-xs text-ink-muted">Use Tobiro’s setup script, then come back with the tunnel UUID.</span>
          </span>
        </label>
        <label class="flex cursor-pointer gap-3 rounded-xl border border-line bg-surface-2/60 p-3 opacity-80">
          <input v-model="tunnelChoice" type="radio" value="local_import" class="mt-1" />
          <span>
            <span class="block text-sm font-semibold text-ink">Import a locally managed tunnel config</span>
            <span class="mt-1 block text-xs text-warn">Not supported yet. Local credentials JSON is not a remotely managed connector token.</span>
          </span>
        </label>
      </div>

      <div v-if="tunnelChoice !== 'local_import'" class="space-y-3">
        <div>
          <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-tunnel">Tunnel UUID</label>
          <input
            id="wiz-tunnel"
            v-model="tunnelId"
            spellcheck="false"
            class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-brand"
          />
          <TunnelConnectorTokenHint class="mt-2" :tunnel-id="tunnelId" />
        </div>
        <div>
          <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-token">Connector token</label>
          <input
            id="wiz-token"
            v-model="token"
            type="password"
            autocomplete="off"
            placeholder="Paste from Cloudflare → Tunnels → your tunnel → Configure"
            class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-brand"
          />
          <p class="mt-1 text-xs text-ink-faint">Stored in the OS credential store. Never shown again in plain text after save.</p>
        </div>
        <label class="flex cursor-pointer items-start gap-2 rounded-xl border border-line bg-surface-2 p-3 text-sm text-ink">
          <input v-model="autoFetchToken" type="checkbox" class="mt-1" :disabled="!!token.trim()" />
          <span>
            <span class="font-medium">Fetch token automatically on Save</span>
            <span class="mt-1 block text-xs text-warn">
              Runs <code class="font-mono text-[11px]">cloudflared tunnel token</code> on this Mac. Needs
              <code class="font-mono text-[11px]">cloudflared tunnel login</code> first. Can take up to 90 seconds —
              Saving… will look idle until it finishes.
            </span>
          </span>
        </label>
        <PublishSetupScript
          v-if="tunnelChoice === 'guided'"
          :name="name"
          :hostname="publicHost || 'example.biebie.net'"
          :origin="originUrl"
          :path="endpointPath"
        />
      </div>
    </div>

    <div v-else-if="step === 3" class="space-y-4">
      <p class="text-sm text-ink-muted">
        Enter the public hostname exactly as configured in Cloudflare. Tobiro will not rename or “correct” it.
      </p>
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-host">Public hostname</label>
        <input
          id="wiz-host"
          v-model="publicHost"
          placeholder="travosis-mcp.biebie.net"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 text-sm text-ink outline-none focus:border-brand"
        />
      </div>
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-pubpath">Public path</label>
        <input
          id="wiz-pubpath"
          v-model="endpointPath"
          spellcheck="false"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-brand"
        />
      </div>
      <div class="rounded-xl border border-line bg-surface-0/40 p-3">
        <IngressValidateHint
          v-model:config-path="configPath"
          editable
          :service-name="name"
          :tunnel-id="tunnelId"
          :public-url="publicPreview || ''"
        />
      </div>
      <p v-if="publicPreview" class="rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-brand">
        {{ publicPreview }}
      </p>
      <label class="flex items-center gap-2 text-sm text-ink">
        <input v-model="autoReconnect" type="checkbox" />
        Auto reconnect if the connector exits
      </label>
      <label class="flex items-center gap-2 text-sm text-ink">
        <input v-model="startAtLaunch" type="checkbox" />
        Start when Tobiro launches
      </label>
    </div>

    <div v-else class="space-y-3 text-sm">
      <dl class="grid gap-2 rounded-xl border border-line bg-surface-2 p-4">
        <div class="flex justify-between gap-4"><dt class="text-ink-muted">Name</dt><dd class="text-ink">{{ name }}</dd></div>
        <div class="flex justify-between gap-4"><dt class="text-ink-muted">Local origin</dt><dd class="font-mono text-xs text-ink">{{ originUrl }}</dd></div>
        <div class="flex justify-between gap-4"><dt class="text-ink-muted">Tunnel UUID</dt><dd class="font-mono text-xs text-ink">{{ tunnelId }}</dd></div>
        <div class="flex justify-between gap-4"><dt class="text-ink-muted">Public URL</dt><dd class="font-mono text-xs text-brand">{{ publicPreview }}</dd></div>
        <div class="flex justify-between gap-4">
          <dt class="text-ink-muted">Connector token</dt>
          <dd class="text-ink">
            {{ token.trim() ? 'Pasted token' : autoFetchToken ? 'Fetch via cloudflared on save' : 'Not set' }}
          </dd>
        </div>
      </dl>
      <p class="text-xs text-ink-muted">
        After save you still need to acknowledge publication risks before the first Start. Tobiro never claims the public URL is healthy until you verify it.
      </p>
      <p v-if="localError" class="rounded-xl bg-bad/10 px-3 py-2 text-sm text-bad">{{ localError }}</p>
      <p v-if="error" class="rounded-xl bg-bad/10 px-3 py-2 text-sm text-bad">{{ error }}</p>
      <p v-if="saving && savingHint" class="rounded-xl border border-brand/30 bg-brand/10 px-3 py-2 text-sm text-brand">
        {{ savingHint }}
      </p>
    </div>

    <template #footer>
      <button type="button" class="btn-ghost" @click="emit('close')">Cancel</button>
      <button v-if="step > 1" type="button" class="btn-ghost" :disabled="saving" @click="back">Back</button>
      <button v-if="step < 4" type="button" class="btn-brand" :disabled="!canNext" @click="next">Continue</button>
      <button v-else type="button" class="btn-brand" :disabled="saving || !canNext" @click="submit">
        {{ saving ? (savingHint ? 'Working…' : 'Saving…') : 'Save service' }}
      </button>
    </template>
  </AppModal>
</template>
