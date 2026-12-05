<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import AppModal from '@/components/AppModal.vue'
import IngressValidateHint from '@/components/IngressValidateHint.vue'
import { OpenNgrokAuthtokenDashboard, SetNgrokAuthtoken } from '@/api'
import { domain } from '@/lib/bindings'
import { errorMessage } from '@/lib/state'
import type { main } from '@/lib/bindings'

const props = defineProps<{
  service: main.PublishedServiceView
  running?: boolean
  saving?: boolean
  savingHint?: string
  error?: string
}>()

const emit = defineEmits<{
  close: []
  save: [input: main.PublishedServiceInputView]
}>()

const UUID_RE = /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/

const name = ref('')
const originUrl = ref('')
const publicHost = ref('')
const publicPath = ref('/')
const tunnelId = ref('')
const configPath = ref('')
const autoReconnect = ref(false)
const startAtLaunch = ref(false)

const replaceToken = ref(false)
const token = ref('')
const autoFetchToken = ref(false)
const editTunnel = ref(false)

const wholeOrigin = ref(false)
const replaceNgrokToken = ref(false)
const ngrokToken = ref('')
const ngrokError = ref('')

const submitted = ref(false)

const isNgrok = computed(() => props.service.provider === domain.PublishProvider.PublishProviderNgrok)

async function openNgrokDashboard() {
  ngrokError.value = ''
  try {
    await OpenNgrokAuthtokenDashboard()
  } catch (e) {
    ngrokError.value = errorMessage(e)
  }
}

function originFor(s: main.PublishedServiceView): string {
  if (s.provider === domain.PublishProvider.PublishProviderNgrok) {
    return `http://${s.originHost || '127.0.0.1'}:${s.originPort || 80}`
  }
  return s.originUrl || `http://${s.originHost}:${s.originPort || 80}${s.originPath || ''}`
}

function normalisePath(raw: string): string {
  const p = raw.trim() || '/'
  return p.startsWith('/') ? p : `/${p}`
}

function reset(s: main.PublishedServiceView) {
  name.value = s.name
  originUrl.value = originFor(s)
  publicHost.value = s.publicHostname
  publicPath.value = s.publicPath || '/'
  tunnelId.value = s.tunnelId
  configPath.value = s.tunnelConfigPath ?? ''
  autoReconnect.value = !!s.autoReconnect
  startAtLaunch.value = !!s.startAtLaunch
  replaceToken.value = false
  token.value = ''
  autoFetchToken.value = false
  editTunnel.value = false
  wholeOrigin.value = s.exposureScope === domain.ExposureScope.ExposureWholeOrigin
  replaceNgrokToken.value = false
  ngrokToken.value = ''
  ngrokError.value = ''
  submitted.value = false
}

watch(() => props.service, reset, { immediate: true })

function parseOrigin(raw: string) {
  const u = new URL(raw.trim())
  return {
    originHost: u.hostname,
    originPort: Number(u.port || 80),
    originPath: u.pathname === '/' ? '' : u.pathname,
  }
}

const errors = computed(() => {
  const out: Partial<Record<'name' | 'origin' | 'host' | 'path' | 'tunnel' | 'token' | 'config', string>> = {}
  const cfg = configPath.value.trim()
  if (cfg && !/^(\/|~\/|[A-Za-z]:[\\/])/.test(cfg)) out.config = 'Use an absolute path or one starting with ~/'
  else if (cfg && !/\.ya?ml$/i.test(cfg)) out.config = 'Config must be a .yml or .yaml file.'
  if (!name.value.trim()) out.name = 'Name is required.'
  try {
    const u = new URL(originUrl.value.trim())
    const host = u.hostname
    if (u.protocol !== 'http:') out.origin = 'Use plain http:// — TLS is terminated at the public edge.'
    else if (!['127.0.0.1', 'localhost', '::1', '[::1]'].includes(host))
      out.origin = 'Only loopback origins are allowed (127.0.0.1 or localhost).'
  } catch {
    out.origin = 'Enter a full URL, e.g. http://127.0.0.1:8788'
  }
  if (/[?#\s]/.test(publicPath.value)) out.path = 'Path cannot contain spaces, ? or #.'
  if (isNgrok.value) {
    if (!props.service.hasNgrokAuthtoken && !ngrokToken.value.trim())
      out.token = 'Paste your ngrok authtoken.'
    return out
  }
  const host = publicHost.value.trim()
  if (!host) out.host = 'Public hostname is required.'
  else if (!/^[A-Za-z0-9]([A-Za-z0-9.-]*[A-Za-z0-9])?$/.test(host) || !host.includes('.'))
    out.host = 'Enter a hostname only, without https:// or a path.'
  if (!UUID_RE.test(tunnelId.value.trim())) out.tunnel = 'Tunnel UUID looks invalid.'
  const needsToken = replaceToken.value || !props.service.hasTunnelToken
  if (needsToken && !token.value.trim() && !autoFetchToken.value)
    out.token = 'Paste a connector token or enable automatic fetch.'
  return out
})

const valid = computed(() => Object.keys(errors.value).length === 0)

function showError(key: keyof typeof errors.value) {
  return submitted.value || key === 'token' ? errors.value[key] : ''
}

const publicPreview = computed(() => {
  const path = normalisePath(publicPath.value)
  const suffix = path === '/' ? '' : path
  if (isNgrok.value) {
    const live = props.service.effectivePublicUrl?.trim()
    if (live) {
      try {
        const u = new URL(live)
        return `${u.origin}${suffix}`
      } catch {
        return live
      }
    }
    return `https://<assigned-on-start>${suffix}`
  }
  const host = publicHost.value.trim().toLowerCase()
  if (!host) return ''
  return `https://${host}${suffix}`
})

const currentWholeOrigin = computed(() => props.service.exposureScope === domain.ExposureScope.ExposureWholeOrigin)

const changed = computed(() => {
  const s = props.service
  return {
    name: name.value.trim() !== s.name,
    origin: originUrl.value.trim() !== originFor(s),
    host: !isNgrok.value && publicHost.value.trim().toLowerCase() !== s.publicHostname,
    path: normalisePath(publicPath.value) !== normalisePath(s.publicPath || '/'),
    tunnel: !isNgrok.value && tunnelId.value.trim() !== s.tunnelId,
    config: !isNgrok.value && configPath.value.trim() !== (s.tunnelConfigPath ?? ''),
    exposure: isNgrok.value && wholeOrigin.value !== currentWholeOrigin.value,
    autoReconnect: autoReconnect.value !== !!s.autoReconnect,
    startAtLaunch: startAtLaunch.value !== !!s.startAtLaunch,
    token: replaceToken.value && (!!token.value.trim() || autoFetchToken.value),
    ngrokToken: isNgrok.value && !!ngrokToken.value.trim(),
  }
})

const dirty = computed(() => Object.values(changed.value).some(Boolean))
const sensitiveChange = computed(
  () =>
    changed.value.origin ||
    changed.value.host ||
    changed.value.path ||
    changed.value.tunnel ||
    changed.value.config ||
    changed.value.exposure,
)

async function submit() {
  submitted.value = true
  if (!valid.value || !dirty.value || props.saving) return
  const s = props.service
  const o = parseOrigin(originUrl.value)

  if (isNgrok.value) {
    ngrokError.value = ''
    const pastedNgrok = ngrokToken.value.trim()
    if (pastedNgrok) {
      try {
        await SetNgrokAuthtoken(pastedNgrok)
      } catch (e) {
        ngrokError.value = errorMessage(e)
        return
      }
    }
    const path = normalisePath(publicPath.value)
    emit('save', {
      name: name.value.trim(),
      provider: domain.PublishProvider.PublishProviderNgrok,
      tunnelId: '',
      tunnelName: '',
      authMode: domain.TunnelAuthMode.TunnelAuthRemotelyManagedToken,
      originHost: o.originHost,
      originPort: o.originPort,
      originPath: path === '/' ? '' : path,
      publicHostname: '',
      publicPath: path,
      cloudflaredPath: '',
      tunnelConfigPath: '',
      metricsListen: '',
      ngrokDomainMode: s.ngrokDomainMode ?? domain.NgrokDomainMode.NgrokDomainAssigned,
      ngrokEndpointUrl: s.ngrokEndpointUrl ?? '',
      exposureScope: wholeOrigin.value
        ? domain.ExposureScope.ExposureWholeOrigin
        : domain.ExposureScope.ExposurePathOnly,
      autoReconnect: autoReconnect.value,
      startAtLaunch: startAtLaunch.value,
      notes: s.notes ?? '',
      tunnelToken: '',
      fetchTunnelToken: false,
    })
    return
  }

  const pasted = token.value.trim()
  const needsToken = replaceToken.value || !s.hasTunnelToken
  emit('save', {
    name: name.value.trim(),
    provider: s.provider ?? domain.PublishProvider.PublishProviderCloudflare,
    tunnelId: tunnelId.value.trim(),
    tunnelName: s.tunnelName ?? '',
    authMode: domain.TunnelAuthMode.TunnelAuthRemotelyManagedToken,
    originHost: o.originHost,
    originPort: o.originPort,
    originPath: o.originPath,
    publicHostname: publicHost.value.trim(),
    publicPath: normalisePath(publicPath.value),
    cloudflaredPath: s.cloudflaredPath ?? '',
    tunnelConfigPath: configPath.value.trim(),
    metricsListen: s.metricsListen ?? '',
    ngrokDomainMode: s.ngrokDomainMode ?? domain.NgrokDomainMode.NgrokDomainAssigned,
    ngrokEndpointUrl: s.ngrokEndpointUrl ?? '',
    exposureScope: s.exposureScope ?? domain.ExposureScope.ExposurePathOnly,
    autoReconnect: autoReconnect.value,
    startAtLaunch: startAtLaunch.value,
    notes: s.notes ?? '',
    tunnelToken: needsToken ? pasted : '',
    fetchTunnelToken: needsToken && !pasted && autoFetchToken.value,
  })
}

const inputClass =
  'w-full rounded-xl border bg-surface-2 px-3 py-2 text-ink outline-none transition focus:border-brand'
function fieldClass(err?: string, mono = false) {
  return [inputClass, err ? 'border-bad/60' : 'border-line', mono ? 'font-mono text-xs' : 'text-sm']
}
</script>

<template>
  <AppModal title="Edit published service" :subtitle="service.name" width="max-w-2xl" @close="emit('close')">
    <form id="published-edit-form" class="space-y-5" novalidate @submit.prevent="submit">
      <div
        v-if="running"
        class="flex items-start gap-2 rounded-xl border border-warn/30 bg-warn/10 px-3 py-2.5 text-xs text-warn"
      >
        <span aria-hidden="true">●</span>
        <span>This service is running. Saving stops the connector — start it again afterwards.</span>
      </div>

      <section class="space-y-3">
        <h3 class="text-xs font-semibold uppercase tracking-wide text-ink-faint">General</h3>
        <div>
          <label class="mb-1.5 flex items-center gap-2 text-sm font-medium text-ink" for="pub-name">
            Name
            <span v-if="changed.name" class="rounded-full bg-brand/15 px-1.5 text-[10px] text-brand">edited</span>
          </label>
          <input id="pub-name" v-model="name" :class="fieldClass(showError('name'))" />
          <p v-if="showError('name')" class="mt-1 text-xs text-bad">{{ showError('name') }}</p>
        </div>
      </section>

      <section class="space-y-3 rounded-2xl border border-line bg-surface-0/40 p-4">
        <h3 class="text-xs font-semibold uppercase tracking-wide text-ink-faint">Connection path</h3>

        <div>
          <label class="mb-1.5 flex items-center gap-2 text-sm font-medium text-ink" for="pub-origin">
            Local service
            <span v-if="changed.origin" class="rounded-full bg-brand/15 px-1.5 text-[10px] text-brand">edited</span>
          </label>
          <input
            id="pub-origin"
            v-model="originUrl"
            spellcheck="false"
            placeholder="http://127.0.0.1:8788"
            :class="fieldClass(showError('origin'), true)"
          />
          <p v-if="showError('origin')" class="mt-1 text-xs text-bad">{{ showError('origin') }}</p>
        </div>

        <div v-if="isNgrok">
          <label class="mb-1.5 flex items-center gap-2 text-sm font-medium text-ink" for="pub-ngrok-path">
            Published path
            <span v-if="changed.path" class="rounded-full bg-brand/15 px-1.5 text-[10px] text-brand">edited</span>
          </label>
          <input
            id="pub-ngrok-path"
            v-model="publicPath"
            spellcheck="false"
            placeholder="/mcp"
            :class="fieldClass(showError('path'), true)"
          />
          <p v-if="showError('path')" class="mt-1 text-xs text-bad">{{ showError('path') }}</p>
          <label class="mt-3 flex cursor-pointer items-start gap-2 text-sm text-ink">
            <input v-model="wholeOrigin" type="checkbox" class="mt-1" />
            <span>
              Expose the entire local port (all paths)
              <span v-if="changed.exposure" class="ml-1 rounded-full bg-brand/15 px-1.5 text-[10px] text-brand">edited</span>
            </span>
          </label>
        </div>

        <div v-if="!isNgrok" class="grid gap-3 sm:grid-cols-[1fr_9rem]">
          <div>
            <label class="mb-1.5 flex items-center gap-2 text-sm font-medium text-ink" for="pub-host">
              Public hostname
              <span v-if="changed.host" class="rounded-full bg-brand/15 px-1.5 text-[10px] text-brand">edited</span>
            </label>
            <input
              id="pub-host"
              v-model="publicHost"
              spellcheck="false"
              placeholder="api.example.com"
              :class="fieldClass(showError('host'))"
            />
          </div>
          <div>
            <label class="mb-1.5 flex items-center gap-2 text-sm font-medium text-ink" for="pub-path">
              Path
              <span v-if="changed.path" class="rounded-full bg-brand/15 px-1.5 text-[10px] text-brand">edited</span>
            </label>
            <input
              id="pub-path"
              v-model="publicPath"
              spellcheck="false"
              placeholder="/mcp"
              :class="fieldClass(showError('path'), true)"
            />
          </div>
        </div>
        <p v-if="!isNgrok && (showError('host') || showError('path'))" class="text-xs text-bad">
          {{ showError('host') || showError('path') }}
        </p>
        <p
          v-if="publicPreview"
          class="truncate rounded-lg bg-surface-2 px-3 py-2 font-mono text-xs text-brand"
          :title="publicPreview"
        >
          {{ publicPreview }}
        </p>

        <div v-if="!isNgrok" class="border-t border-line pt-3">
          <IngressValidateHint
            v-model:config-path="configPath"
            editable
            :service-name="name || service.name"
            :tunnel-id="tunnelId"
            :public-url="publicPreview"
            :effective-path="configPath.trim() ? '' : service.effectiveConfigPath"
            :cloudflared-path="service.cloudflaredPath"
          />
          <p v-if="showError('config')" class="mt-1 text-xs text-bad">{{ showError('config') }}</p>
          <p v-if="changed.config" class="mt-1 text-[11px] text-brand">Config path edited</p>
        </div>

        <div
          v-if="sensitiveChange"
          class="rounded-xl border border-info/30 bg-info/10 px-3 py-2 text-xs text-info"
        >
          You'll review exposure again before the next start.
        </div>
      </section>

      <section v-if="isNgrok" class="space-y-3 rounded-2xl border border-line bg-surface-0/40 p-4">
        <h3 class="text-xs font-semibold uppercase tracking-wide text-ink-faint">ngrok account</h3>
        <div class="flex items-center justify-between gap-3">
          <div>
            <p class="text-sm font-medium text-ink">Authtoken</p>
            <p class="mt-0.5 text-xs" :class="service.hasNgrokAuthtoken ? 'text-ok' : 'text-bad'">
              {{ service.hasNgrokAuthtoken ? 'Saved in Keychain' : 'Missing — the service cannot start' }}
            </p>
          </div>
          <button
            v-if="service.hasNgrokAuthtoken"
            type="button"
            class="btn-ghost shrink-0 text-xs"
            @click="((replaceNgrokToken = !replaceNgrokToken), (ngrokToken = ''))"
          >
            {{ replaceNgrokToken ? 'Keep current' : 'Replace' }}
          </button>
        </div>
        <div v-if="replaceNgrokToken || !service.hasNgrokAuthtoken" class="space-y-2">
          <button type="button" class="btn-ghost -ml-1 px-2 py-0.5 text-xs text-brand" @click="openNgrokDashboard">
            Open ngrok authtoken page
          </button>
          <input
            v-model="ngrokToken"
            type="password"
            autocomplete="off"
            spellcheck="false"
            placeholder="Paste from the ngrok dashboard"
            :class="fieldClass(showError('token'), true)"
          />
          <p v-if="showError('token')" class="text-xs text-bad">{{ showError('token') }}</p>
        </div>
        <p v-if="ngrokError" class="text-xs text-bad">{{ ngrokError }}</p>
      </section>

      <section v-else class="space-y-3 rounded-2xl border border-line bg-surface-0/40 p-4">
        <h3 class="text-xs font-semibold uppercase tracking-wide text-ink-faint">Cloudflare tunnel</h3>

        <div class="flex items-start justify-between gap-3">
          <div class="min-w-0 flex-1">
            <p class="text-sm font-medium text-ink">
              Tunnel UUID
              <span v-if="changed.tunnel" class="ml-1 rounded-full bg-brand/15 px-1.5 text-[10px] text-brand">edited</span>
            </p>
            <input
              v-if="editTunnel"
              v-model="tunnelId"
              spellcheck="false"
              class="mt-1.5"
              :class="fieldClass(showError('tunnel'), true)"
            />
            <p v-else class="mt-0.5 break-all font-mono text-xs text-ink-muted">{{ tunnelId }}</p>
            <p v-if="showError('tunnel')" class="mt-1 text-xs text-bad">{{ showError('tunnel') }}</p>
          </div>
          <button v-if="!editTunnel" type="button" class="btn-ghost shrink-0 text-xs" @click="editTunnel = true">
            Change
          </button>
        </div>

        <div class="border-t border-line pt-3">
          <div class="flex items-center justify-between gap-3">
            <div>
              <p class="text-sm font-medium text-ink">Connector token</p>
              <p class="mt-0.5 text-xs" :class="service.hasTunnelToken ? 'text-ok' : 'text-bad'">
                {{ service.hasTunnelToken ? 'Stored in Keychain' : 'Missing — the service cannot start' }}
              </p>
            </div>
            <button
              v-if="service.hasTunnelToken"
              type="button"
              class="btn-ghost shrink-0 text-xs"
              @click="replaceToken = !replaceToken; token = ''; autoFetchToken = false"
            >
              {{ replaceToken ? 'Keep current' : 'Replace' }}
            </button>
          </div>
          <div v-if="replaceToken || !service.hasTunnelToken" class="mt-3 space-y-2">
            <input
              v-model="token"
              type="password"
              autocomplete="off"
              placeholder="Paste connector token from Cloudflare"
              :class="fieldClass(showError('token'), true)"
            />
            <label class="flex cursor-pointer items-start gap-2 text-xs text-ink-muted">
              <input v-model="autoFetchToken" type="checkbox" class="mt-0.5" :disabled="!!token.trim()" />
              <span>
                Fetch with <code class="font-mono text-[11px]">cloudflared tunnel token</code> on Save instead
                (needs <code class="font-mono text-[11px]">cloudflared tunnel login</code>, up to 90s)
              </span>
            </label>
            <p v-if="showError('token')" class="text-xs text-bad">{{ showError('token') }}</p>
          </div>
        </div>
      </section>

      <section class="space-y-2">
        <h3 class="text-xs font-semibold uppercase tracking-wide text-ink-faint">Behavior</h3>
        <label class="flex cursor-pointer items-center justify-between gap-3 rounded-xl border border-line bg-surface-2 px-3 py-2.5">
          <span>
            <span class="block text-sm text-ink">Auto reconnect</span>
            <span class="block text-xs text-ink-faint">
              {{
                isNgrok
                  ? 'Reconnect if it drops.'
                  : 'Restart cloudflared if it exits.'
              }}
            </span>
          </span>
          <input v-model="autoReconnect" type="checkbox" class="h-4 w-4" />
        </label>
        <label class="flex cursor-pointer items-center justify-between gap-3 rounded-xl border border-line bg-surface-2 px-3 py-2.5">
          <span>
            <span class="block text-sm text-ink">Start when Tobiro launches</span>
          </span>
          <input v-model="startAtLaunch" type="checkbox" class="h-4 w-4" />
        </label>
      </section>

      <p v-if="error" class="rounded-xl bg-bad/10 px-3 py-2 text-sm text-bad">{{ error }}</p>
      <p
        v-if="saving && savingHint"
        class="rounded-xl border border-brand/30 bg-brand/10 px-3 py-2 text-sm text-brand"
      >
        {{ savingHint }}
      </p>
    </form>

    <template #footer>
      <p class="mr-auto self-center text-xs text-ink-faint">
        {{ dirty ? 'Unsaved changes' : 'No changes' }}
      </p>
      <button type="button" class="btn-ghost" :disabled="saving" @click="emit('close')">Cancel</button>
      <button type="submit" form="published-edit-form" class="btn-brand" :disabled="saving || !dirty">
        {{ saving ? (savingHint ? 'Working…' : 'Saving…') : 'Save changes' }}
      </button>
    </template>
  </AppModal>
</template>
