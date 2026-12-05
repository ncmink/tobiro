<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import AppModal from '@/components/AppModal.vue'
import IngressValidateHint from '@/components/IngressValidateHint.vue'
import PublishSetupScript from '@/components/PublishSetupScript.vue'
import TunnelConnectorTokenHint from '@/components/TunnelConnectorTokenHint.vue'
import { HasNgrokAuthtoken, OpenNgrokAuthtokenDashboard, SetNgrokAuthtoken } from '@/api'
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

type TunnelChoice = 'existing' | 'guided' | 'local_import'
type EdgeProvider = 'ngrok' | 'cloudflare'

const edgeProvider = ref<EdgeProvider>('ngrok')
const step = ref(1)
const ngrokToken = ref('')
const name = ref('')
const originUrl = ref('http://127.0.0.1:8788')
const publishedPath = ref('/mcp')
const ngrokWholeOrigin = ref(false)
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
const ngrokAccountSaved = ref(false)
const ngrokDashboardBusy = ref(false)

async function refreshNgrokAccount() {
  try {
    ngrokAccountSaved.value = await HasNgrokAuthtoken()
  } catch {
    ngrokAccountSaved.value = false
  }
}

watch([step, edgeProvider], () => {
  if (step.value === 2 && edgeProvider.value === 'ngrok') void refreshNgrokAccount()
})

void refreshNgrokAccount()

async function openNgrokDashboard() {
  ngrokDashboardBusy.value = true
  localError.value = ''
  try {
    await OpenNgrokAuthtokenDashboard()
  } catch (e) {
    localError.value = errorMessage(e)
  } finally {
    ngrokDashboardBusy.value = false
  }
}

async function saveNgrokTokenIfPasted() {
  const t = ngrokToken.value.trim()
  if (!t) return
  await SetNgrokAuthtoken(t)
  ngrokToken.value = ''
  ngrokAccountSaved.value = true
}

const steps = computed(() =>
  edgeProvider.value === 'ngrok'
    ? [
        { n: 1, label: 'Service' },
        { n: 2, label: 'ngrok account' },
        { n: 3, label: 'Review' },
      ]
    : [
        { n: 1, label: 'Service' },
        { n: 2, label: 'Tunnel' },
        { n: 3, label: 'Public URL' },
        { n: 4, label: 'Review' },
      ],
)

const maxStep = computed(() => (edgeProvider.value === 'ngrok' ? 3 : 4))

function normalisePublishedPath(raw: string): string {
  let path = raw.trim() || '/'
  if (!path.startsWith('/')) path = `/${path}`
  return path === '/' ? '/' : path.replace(/\/+$/, '') || '/'
}

const canNext = computed(() => {
  if (step.value === 1) {
    try {
      const u = new URL(originUrl.value)
      if (u.pathname !== '/' && u.pathname !== '') return false
      if (u.search || u.hash) return false
      return !!name.value.trim() && (u.hostname === '127.0.0.1' || u.hostname === 'localhost')
    } catch {
      return false
    }
  }
  if (edgeProvider.value === 'ngrok') {
    if (step.value === 2) return ngrokAccountSaved.value || ngrokToken.value.trim().length > 8
    return true
  }
  if (step.value === 2) {
    if (tunnelChoice.value === 'local_import') return false
    return !!tunnelId.value.trim()
  }
  if (step.value === 3) return !!publicHost.value.trim()
  return true
})

function parseLoopbackAddress(raw: string) {
  const u = new URL(raw)
  return {
    originHost: u.hostname,
    originPort: Number(u.port || (u.protocol === 'https:' ? 443 : 80)),
  }
}

function localProbeURL() {
  const addr = parseLoopbackAddress(originUrl.value)
  const path = normalisePublishedPath(publishedPath.value)
  const u = new URL(`http://${addr.originHost}:${addr.originPort}`)
  u.pathname = path
  return u.toString()
}

const ngrokForwardPreview = computed(() => {
  const addr = parseLoopbackAddress(originUrl.value)
  const path = normalisePublishedPath(publishedPath.value)
  const local = `http://${addr.originHost}:${addr.originPort}${path === '/' ? '' : path}`
  const pub = `https://<assigned-on-start>${path === '/' ? '' : path}`
  return { local, pub }
})

async function testLocal() {
  localTest.value = 'checking'
  localTestDetail.value = ''
  try {
    const ctrl = new AbortController()
    const timer = window.setTimeout(() => ctrl.abort(), 2500)
    const res = await fetch(localProbeURL(), { signal: ctrl.signal, redirect: 'manual' })
    window.clearTimeout(timer)
    localTest.value = 'ok'
    localTestDetail.value = `Local app answered HTTP ${res.status} at ${localProbeURL()}.`
  } catch (e) {
    localTest.value = 'fail'
    localTestDetail.value = errorMessage(e) || 'No response from the local app at that address and path.'
  }
}

async function next() {
  if (!canNext.value) return
  localError.value = ''
  if (step.value === 2 && edgeProvider.value === 'ngrok') {
    try {
      await saveNgrokTokenIfPasted()
    } catch (e) {
      localError.value = errorMessage(e)
      return
    }
  }
  step.value = Math.min(maxStep.value, step.value + 1)
}

function back() {
  step.value = Math.max(1, step.value - 1)
}

function originPathForStore(path: string) {
  return path === '/' ? '' : path
}

async function submit() {
  localError.value = ''
  const addr = parseLoopbackAddress(originUrl.value)
  const path = normalisePublishedPath(publishedPath.value)
  const originPath = originPathForStore(path)

  if (edgeProvider.value === 'ngrok') {
    try {
      await saveNgrokTokenIfPasted()
    } catch (e) {
      localError.value = errorMessage(e)
      return
    }
    if (!ngrokAccountSaved.value) {
      localError.value = 'Save your ngrok authtoken on the account step before publishing.'
      return
    }
    const exposure = ngrokWholeOrigin.value
      ? domain.ExposureScope.ExposureWholeOrigin
      : domain.ExposureScope.ExposurePathOnly
    const input: main.PublishedServiceInputView = {
      name: name.value.trim(),
      provider: domain.PublishProvider.PublishProviderNgrok,
      tunnelId: '',
      tunnelName: '',
      authMode: domain.TunnelAuthMode.TunnelAuthRemotelyManagedToken,
      originHost: addr.originHost,
      originPort: addr.originPort,
      originPath,
      publicHostname: '',
      publicPath: path,
      cloudflaredPath: '',
      tunnelConfigPath: '',
      metricsListen: '',
      ngrokDomainMode: domain.NgrokDomainMode.NgrokDomainAssigned,
      ngrokEndpointUrl: '',
      exposureScope: exposure,
      autoReconnect: autoReconnect.value,
      startAtLaunch: startAtLaunch.value,
      notes: '',
      tunnelToken: '',
      fetchTunnelToken: false,
    }
    emit('save', input)
    return
  }

  const pasted = token.value.trim()
  if (!pasted && !autoFetchToken.value) {
    localError.value =
      'Paste a connector token from Cloudflare Dashboard, or turn on automatic fetch on step Tunnel.'
    return
  }
  const input: main.PublishedServiceInputView = {
    name: name.value.trim(),
    provider: domain.PublishProvider.PublishProviderCloudflare,
    tunnelId: tunnelId.value.trim(),
    tunnelName: '',
    authMode: domain.TunnelAuthMode.TunnelAuthRemotelyManagedToken,
    originHost: addr.originHost,
    originPort: addr.originPort,
    originPath,
    publicHostname: publicHost.value.trim(),
    publicPath: path,
    cloudflaredPath: '',
    tunnelConfigPath: configPath.value.trim(),
    metricsListen: '',
    ngrokDomainMode: domain.NgrokDomainMode.NgrokDomainAssigned,
    ngrokEndpointUrl: '',
    exposureScope: domain.ExposureScope.ExposurePathOnly,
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
  const path = normalisePublishedPath(publishedPath.value)
  return `https://${host}${path === '/' ? '' : path}`
})
</script>

<template>
  <AppModal
    title="Publish a local service"
    :subtitle="
      edgeProvider === 'ngrok'
        ? 'No domain required — ngrok assigns HTTPS when online.'
        : 'Four short steps. Routes stay in your Cloudflare account.'
    "
    width="max-w-2xl"
    @close="emit('close')"
  >
    <div class="mb-4 grid gap-2 sm:grid-cols-2">
      <button
        type="button"
        class="rounded-xl border px-3 py-3 text-left transition"
        :class="edgeProvider === 'ngrok' ? 'border-brand bg-brand/10' : 'border-line bg-surface-2'"
        @click="((edgeProvider = 'ngrok'), (step = 1))"
      >
        <p class="text-sm font-semibold text-ink">ngrok (no domain)</p>
        <p class="mt-1 text-xs text-ink-muted">Quick public link from your ngrok account.</p>
      </button>
      <button
        type="button"
        class="rounded-xl border px-3 py-3 text-left transition"
        :class="edgeProvider === 'cloudflare' ? 'border-brand bg-brand/10' : 'border-line bg-surface-2'"
        @click="((edgeProvider = 'cloudflare'), (step = 1))"
      >
        <p class="text-sm font-semibold text-ink">Cloudflare tunnel</p>
        <p class="mt-1 text-xs text-ink-muted">Your own domain.</p>
      </button>
    </div>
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
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-name">Service name</label>
        <input
          id="wiz-name"
          v-model="name"
          required
          placeholder="A label you will recognize in this list"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 text-sm text-ink outline-none focus:border-brand"
        />
      </div>
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-origin">Local service address</label>
        <input
          id="wiz-origin"
          v-model="originUrl"
          spellcheck="false"
          placeholder="http://127.0.0.1:8788"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-brand"
        />
        <p class="mt-1 text-xs text-ink-faint">Host and port only.</p>
      </div>
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-path">Published path</label>
        <input
          id="wiz-path"
          v-model="publishedPath"
          spellcheck="false"
          placeholder="/mcp"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-brand"
        />
      </div>
      <p
        v-if="edgeProvider === 'ngrok'"
        class="rounded-xl border border-line bg-surface-0/40 px-3 py-2 font-mono text-[11px] text-ink-muted"
      >
        {{ ngrokForwardPreview.pub }} → {{ ngrokForwardPreview.local }}
      </p>
      <details v-if="edgeProvider === 'ngrok'" class="rounded-xl border border-line bg-surface-2 p-3 text-sm text-ink">
        <summary class="cursor-pointer font-medium">Advanced exposure</summary>
        <label class="mt-3 flex cursor-pointer items-start gap-2">
          <input v-model="ngrokWholeOrigin" type="checkbox" class="mt-1" />
          <span>Expose the entire port (all paths)</span>
        </label>
      </details>
      <div class="flex flex-wrap items-center gap-2">
        <button type="button" class="btn-ghost text-xs" :disabled="localTest === 'checking'" @click="testLocal">
          {{ localTest === 'checking' ? 'Testing…' : 'Test local connection' }}
        </button>
        <p v-if="localTest === 'ok'" class="text-xs text-ok">{{ localTestDetail }}</p>
        <p v-else-if="localTest === 'fail'" class="text-xs text-warn">{{ localTestDetail }}</p>
      </div>
    </div>

    <div v-else-if="step === 2 && edgeProvider === 'ngrok'" class="space-y-4">
      <button type="button" class="btn-ghost -ml-1 px-2 py-0.5 text-sm text-brand" :disabled="ngrokDashboardBusy" @click="openNgrokDashboard">
        {{ ngrokDashboardBusy ? 'Opening…' : 'Get your ngrok authtoken ↗' }}
      </button>
      <p v-if="ngrokAccountSaved" class="rounded-xl border border-ok/30 bg-ok/10 px-3 py-2 text-xs text-ok">
        Token already saved — leave empty to keep it.
      </p>
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-ngrok-token">Paste authtoken here</label>
        <input
          id="wiz-ngrok-token"
          v-model="ngrokToken"
          type="password"
          autocomplete="off"
          spellcheck="false"
          placeholder="Paste from the ngrok dashboard"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-brand"
        />
      </div>
      <p v-if="localError" class="rounded-xl bg-bad/10 px-3 py-2 text-sm text-bad">{{ localError }}</p>
    </div>

    <div v-else-if="step === 2 && edgeProvider === 'cloudflare'" class="space-y-4">
      <div class="space-y-2">
        <label class="flex cursor-pointer gap-3 rounded-xl border border-line bg-surface-2 p-3">
          <input v-model="tunnelChoice" type="radio" value="existing" class="mt-1" />
          <span>
            <span class="block text-sm font-semibold text-ink">Use an existing tunnel</span>
          </span>
        </label>
        <label class="flex cursor-pointer gap-3 rounded-xl border border-line bg-surface-2 p-3">
          <input v-model="tunnelChoice" type="radio" value="guided" class="mt-1" />
          <span>
            <span class="block text-sm font-semibold text-ink">Set up a new tunnel</span>
            <span class="mt-1 block text-xs text-ink-muted">Run the setup script, then paste the tunnel UUID.</span>
          </span>
        </label>
        <label class="flex cursor-pointer gap-3 rounded-xl border border-line bg-surface-2/60 p-3 opacity-80">
          <input v-model="tunnelChoice" type="radio" value="local_import" class="mt-1" />
          <span>
            <span class="block text-sm font-semibold text-ink">Import a local tunnel config</span>
            <span class="mt-1 block text-xs text-warn">Not supported yet.</span>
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
          <p class="mt-1 text-xs text-ink-faint">Saved in Keychain.</p>
        </div>
        <label class="flex cursor-pointer items-start gap-2 rounded-xl border border-line bg-surface-2 p-3 text-sm text-ink">
          <input v-model="autoFetchToken" type="checkbox" class="mt-1" :disabled="!!token.trim()" />
          <span>
            <span class="font-medium">Fetch token automatically on Save</span>
            <span class="mt-1 block text-xs text-warn">
              Needs <code class="font-mono text-[11px]">cloudflared tunnel login</code>. Can take up to 90s.
            </span>
          </span>
        </label>
        <PublishSetupScript
          v-if="tunnelChoice === 'guided'"
          :name="name"
          :hostname="publicHost || 'public.example.com'"
          :origin="localProbeURL()"
          :path="publishedPath"
        />
      </div>
    </div>

    <div v-else-if="step === 3 && edgeProvider === 'ngrok'" class="space-y-3 text-sm">
      <dl class="grid gap-2 rounded-xl border border-line bg-surface-2 p-4">
        <div class="flex justify-between gap-4">
          <dt class="text-ink-muted">Provider</dt>
          <dd class="text-ink">ngrok (assigned domain)</dd>
        </div>
        <div class="flex justify-between gap-4">
          <dt class="text-ink-muted">Name</dt>
          <dd class="text-ink">{{ name }}</dd>
        </div>
        <div class="flex justify-between gap-4">
          <dt class="text-ink-muted">Local app</dt>
          <dd class="font-mono text-xs text-ink">{{ ngrokForwardPreview.local }}</dd>
        </div>
        <div class="flex justify-between gap-4">
          <dt class="text-ink-muted">Public URL</dt>
          <dd class="font-mono text-xs text-brand">{{ ngrokForwardPreview.pub }}</dd>
        </div>
        <div v-if="ngrokWholeOrigin" class="flex justify-between gap-4">
          <dt class="text-ink-muted">Exposure</dt>
          <dd class="text-warn">Entire port</dd>
        </div>
      </dl>
      <label class="flex items-center gap-2 text-sm text-ink">
        <input v-model="autoReconnect" type="checkbox" />
        Auto reconnect if the endpoint drops
      </label>
      <label class="flex items-center gap-2 text-sm text-ink">
        <input v-model="startAtLaunch" type="checkbox" />
        Start when Tobiro launches
      </label>
      <p v-if="localError" class="rounded-xl bg-bad/10 px-3 py-2 text-sm text-bad">{{ localError }}</p>
      <p v-if="error" class="rounded-xl bg-bad/10 px-3 py-2 text-sm text-bad">{{ error }}</p>
    </div>

    <div v-else-if="step === 3 && edgeProvider === 'cloudflare'" class="space-y-4">
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-host">Public hostname</label>
        <input
          id="wiz-host"
          v-model="publicHost"
          placeholder="api.example.com"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 text-sm text-ink outline-none focus:border-brand"
        />
      </div>
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="wiz-pubpath">Public path</label>
        <input
          id="wiz-pubpath"
          v-model="publishedPath"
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

    <div v-else-if="step === 4 && edgeProvider === 'cloudflare'" class="space-y-3 text-sm">
      <dl class="grid gap-2 rounded-xl border border-line bg-surface-2 p-4">
        <div class="flex justify-between gap-4">
          <dt class="text-ink-muted">Name</dt>
          <dd class="text-ink">{{ name }}</dd>
        </div>
        <div class="flex justify-between gap-4">
          <dt class="text-ink-muted">Local app</dt>
          <dd class="font-mono text-xs text-ink">{{ localProbeURL() }}</dd>
        </div>
        <div class="flex justify-between gap-4">
          <dt class="text-ink-muted">Tunnel UUID</dt>
          <dd class="font-mono text-xs text-ink">{{ tunnelId }}</dd>
        </div>
        <div class="flex justify-between gap-4">
          <dt class="text-ink-muted">Public URL</dt>
          <dd class="font-mono text-xs text-brand">{{ publicPreview }}</dd>
        </div>
        <div class="flex justify-between gap-4">
          <dt class="text-ink-muted">Connector token</dt>
          <dd class="text-ink">
            {{ token.trim() ? 'Pasted token' : autoFetchToken ? 'Fetch via cloudflared on save' : 'Not set' }}
          </dd>
        </div>
      </dl>
      <p v-if="localError" class="rounded-xl bg-bad/10 px-3 py-2 text-sm text-bad">{{ localError }}</p>
      <p v-if="error" class="rounded-xl bg-bad/10 px-3 py-2 text-sm text-bad">{{ error }}</p>
      <p v-if="saving && savingHint" class="rounded-xl border border-brand/30 bg-brand/10 px-3 py-2 text-sm text-brand">
        {{ savingHint }}
      </p>
    </div>

    <template #footer>
      <button type="button" class="btn-ghost" @click="emit('close')">Cancel</button>
      <button v-if="step > 1" type="button" class="btn-ghost" :disabled="saving" @click="back">Back</button>
      <button v-if="step < maxStep" type="button" class="btn-brand" :disabled="!canNext" @click="next">Continue</button>
      <button v-else type="button" class="btn-brand" :disabled="saving || !canNext" @click="submit">
        {{ saving ? (savingHint ? 'Working…' : 'Saving…') : 'Save service' }}
      </button>
    </template>
  </AppModal>
</template>