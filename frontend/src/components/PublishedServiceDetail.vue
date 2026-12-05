<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import type { main } from '@/lib/bindings'
import BackButton from '@/components/BackButton.vue'
import IngressValidateHint from '@/components/IngressValidateHint.vue'
import {
  primaryActionLabel,
  publishedLink,
  publishedPresentation,
  publishedToneClasses,
  stageLabel,
} from '@/lib/publishedStatus'

const props = defineProps<{
  service: main.PublishedServiceView
  runtime: main.PublishedServiceRuntimeView | null
  cloudflared?: main.CloudflaredDetectView | null
  tab: 'overview' | 'config' | 'diagnostics'
  busy?: boolean
  verifying?: boolean
  copied?: boolean
  verifyDetail?: string
}>()

const emit = defineEmits<{
  close: []
  'update:tab': [tab: 'overview' | 'config' | 'diagnostics']
  primary: []
  stop: []
  restart: []
  edit: []
  verify: []
  copy: []
  open: []
  delete: []
}>()

const running = computed(() => {
  const p = props.runtime?.process
  return p === 'running' || p === 'starting'
})

type StageTone = 'ok' | 'warn' | 'bad' | 'muted'
function stageTone(value: string | undefined): StageTone {
  switch (value) {
    case 'running':
    case 'connected':
    case 'available':
    case 'reachable':
      return 'ok'
    case 'starting':
    case 'connecting':
    case 'checking':
    case 'stopping':
    case 'http_error':
      return 'warn'
    case 'failed':
    case 'unavailable':
    case 'unreachable':
      return 'bad'
    default:
      return 'muted'
  }
}
const stageDot: Record<StageTone, string> = {
  ok: 'bg-ok',
  warn: 'bg-warn',
  bad: 'bg-bad',
  muted: 'bg-ink-faint',
}
const stageText: Record<StageTone, string> = {
  ok: 'text-ok',
  warn: 'text-warn',
  bad: 'text-bad',
  muted: 'text-ink-muted',
}

const publicDetail = computed(() => {
  const d = props.runtime?.detail ?? ''
  return d.startsWith('public HTTP') || d.startsWith('public endpoint') ? d : ''
})

const status = computed(() => publishedPresentation(props.service, props.runtime))
const tone = computed(() => publishedToneClasses(status.value.tone))
const publicUrl = computed(() => publishedLink(props.service, props.runtime))
const canCheck = computed(() => props.runtime?.process === 'running' && !!publicUrl.value)
const heading = ref<HTMLElement | null>(null)

const isNgrok = computed(() => props.service.provider === 'ngrok')
const providerName = computed(() => isNgrok.value ? 'ngrok' : 'Cloudflare')

const pathStages = computed(() => {
  const rt = props.runtime
  return [
    {
      key: 'origin',
      title: 'Local service',
      observation: stageLabel('origin', rt?.origin),
      tone: stageTone(rt?.origin),
      detail: props.service.originUrl,
    },
    {
      key: 'process',
      title: 'Tobiro connector',
      observation: stageLabel('process', rt?.process),
      tone: stageTone(rt?.process),
      detail: isNgrok.value ? 'ngrok agent built into Tobiro' : 'cloudflared running on this Mac',
    },
    {
      key: 'tunnel',
      title: isNgrok.value ? 'ngrok edge' : 'Cloudflare tunnel',
      observation: stageLabel('tunnel', rt?.tunnel),
      tone: stageTone(rt?.tunnel),
      detail: isNgrok.value
        ? 'Session reported by the ngrok agent'
        : 'Edge connection reported by connector metrics',
    },
    {
      key: 'public',
      title: 'Public endpoint',
      observation: status.value.id === 'no_route' ? 'No route (404)' : stageLabel('public', rt?.public),
      tone: status.value.id === 'no_route' ? 'warn' as const : stageTone(rt?.public),
      detail: publicDetail.value || 'Checked over HTTPS without credentials',
    },
  ]
})

watch([() => props.service.id, heading], () => heading.value?.focus(), { flush: 'post' })
</script>

<template>
  <aside aria-labelledby="publication-detail-title" class="min-w-0 rounded-xl border border-line bg-surface-1">
    <header class="space-y-2 px-4 pb-2 pt-3">
      <BackButton class="lg:hidden" label="Back to all services" @click="emit('close')" />
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <h2 id="publication-detail-title" ref="heading" tabindex="-1" class="wrap-anywhere text-lg font-semibold text-ink">{{ service.name }}</h2>
          <p class="text-xs text-ink-muted">{{ providerName }}</p>
        </div>
        <div class="flex shrink-0 items-center gap-1.5">
          <button
            v-if="running"
            type="button"
            class="btn-ghost text-xs"
            :disabled="busy || runtime?.process === 'stopping'"
            @click="emit('stop')"
          >
            {{ busy ? 'Stopping…' : 'Stop' }}
          </button>
          <button v-else-if="status.primary !== 'none'" type="button" class="btn-brand text-xs" :disabled="busy" @click="emit('primary')">
            {{ busy ? 'Working…' : primaryActionLabel(status.primary) }}
          </button>
          <button
            type="button"
            class="hidden h-8 w-8 place-items-center rounded-lg text-ink-muted hover:bg-surface-2 hover:text-ink lg:grid"
            aria-label="Close service details"
            @click="emit('close')"
          >
            <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </div>
      </div>

    </header>

    <nav class="flex flex-wrap gap-1 border-b border-line px-3 py-2" aria-label="Service details">
      <button
        v-for="t in [
          ['overview', 'Overview'],
          ['config', 'Settings'],
          ['diagnostics', 'Diagnostics'],
        ] as const"
        :key="t[0]"
        type="button"
        class="no-drag rounded-lg px-2.5 py-2 text-sm font-medium"
        :class="tab === t[0] ? 'bg-brand/15 text-brand' : 'text-ink-muted hover:bg-surface-2'"
        :aria-current="tab === t[0] ? 'true' : undefined"
        @click="emit('update:tab', t[0])"
      >
        {{ t[1] }}
      </button>
    </nav>

    <div class="px-4 py-4">
      <div v-if="tab === 'overview'" class="space-y-4">
        <div class="rounded-xl border border-line bg-surface-0 p-3">
          <div class="flex flex-wrap items-center justify-between gap-2">
            <h3 class="text-sm font-semibold text-ink">Public link</h3>
            <span class="inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-xs font-medium" :class="tone.chip">
              <span class="h-1.5 w-1.5 rounded-full" :class="tone.dot" aria-hidden="true" />
              {{ status.label }}
            </span>
          </div>
          <p v-if="publicUrl" class="mt-2 select-text wrap-anywhere font-mono text-xs text-ink">{{ publicUrl }}</p>
          <p v-else-if="isNgrok" class="mt-2 text-sm text-ink-muted">The link appears once ngrok is online.</p>
          <p class="mt-2 wrap-anywhere text-sm text-ink-muted">{{ status.hint }}</p>
          <div v-if="publicUrl || status.id === 'waiting_for_local' || (running && status.primary === 'retry')" class="mt-2.5 flex flex-wrap items-center gap-1">
            <button
              v-if="publicUrl"
              type="button"
              :class="status.id === 'reachable' ? 'btn-brand' : 'btn-ghost'"
              @click="emit('copy')"
            >
              {{ copied ? 'Copied' : 'Copy link' }}
            </button>
            <button v-if="publicUrl" type="button" class="btn-ghost" @click="emit('open')">Open in browser</button>
            <button v-if="canCheck" type="button" class="btn-ghost" :disabled="verifying" @click="emit('verify')">
              {{ verifying ? 'Checking…' : 'Check link' }}
            </button>
            <button v-if="status.id === 'waiting_for_local'" type="button" class="btn-ghost" @click="emit('update:tab', 'diagnostics')">
              Check local service
            </button>
            <button v-if="running && status.primary === 'retry'" type="button" class="btn-ghost" :disabled="busy" @click="emit('restart')">
              Restart
            </button>
          </div>
          <p v-if="verifyDetail" role="status" class="mt-2 wrap-anywhere border-t border-line pt-2 text-xs text-ink-muted">
            Last manual check: {{ verifyDetail }}
          </p>
        </div>

        <div class="flex flex-wrap items-center justify-between gap-2 px-1">
          <div class="min-w-0">
            <h3 class="text-sm font-semibold text-ink">Local service</h3>
            <p class="mt-0.5 wrap-anywhere font-mono text-xs text-ink-muted">{{ service.originUrl }}</p>
          </div>
          <button type="button" class="btn-ghost" @click="emit('edit')">Edit service</button>
        </div>
      </div>

      <dl v-else-if="tab === 'config'" class="space-y-3 text-sm">
        <div>
          <dt class="text-xs text-ink-muted">Provider</dt>
          <dd class="text-ink">{{ isNgrok ? (service.ngrokDomainMode === 'explicit' ? 'ngrok (custom domain)' : 'ngrok (assigned domain)') : 'Cloudflare Named Tunnel' }}</dd>
        </div>
        <div>
          <dt class="text-xs text-ink-muted">Local service</dt>
          <dd class="wrap-anywhere font-mono text-xs text-ink">{{ service.originUrl }}</dd>
        </div>
        <div v-if="isNgrok && service.ngrokEndpointUrl">
          <dt class="text-xs text-ink-muted">ngrok endpoint</dt>
          <dd class="wrap-anywhere font-mono text-xs text-ink">{{ service.ngrokEndpointUrl }}</dd>
        </div>
        <div v-if="!isNgrok">
          <dt class="text-xs text-ink-muted">Public hostname</dt>
          <dd class="wrap-anywhere font-mono text-xs text-ink">{{ service.publicHostname }}</dd>
        </div>
        <div>
          <dt class="text-xs text-ink-muted">Published path</dt>
          <dd class="wrap-anywhere font-mono text-xs text-ink">{{ service.publicPath || '/' }}</dd>
        </div>
        <div v-if="isNgrok">
          <dt class="text-xs text-ink-muted">Exposure</dt>
          <dd class="text-ink">{{ service.exposureScope === 'whole_origin' ? 'Entire local port' : 'Published path only' }}</dd>
        </div>
        <div v-else>
          <dt class="text-xs text-ink-muted">Tunnel UUID</dt>
          <dd class="wrap-anywhere font-mono text-xs text-ink">{{ service.tunnelId }}</dd>
        </div>
        <div>
          <dt class="text-xs text-ink-muted">{{ isNgrok ? 'ngrok authtoken' : 'Connector token' }}</dt>
          <dd class="text-ink">{{ (isNgrok ? service.hasNgrokAuthtoken : service.hasTunnelToken) ? 'Stored securely' : 'Missing' }}</dd>
        </div>
        <div class="flex flex-wrap items-center justify-between gap-2 pt-2">
          <button type="button" class="btn-brand" @click="emit('edit')">Edit service</button>
          <button type="button" class="btn-ghost text-bad" @click="emit('delete')">Delete service</button>
        </div>
      </dl>

      <div v-else class="space-y-4">
        <div class="flex flex-wrap items-center justify-between gap-2">
          <h3 class="text-sm font-semibold text-ink">Connection checks</h3>
          <div class="flex flex-wrap gap-1">
            <button
              v-if="canCheck"
              type="button"
              class="btn-ghost text-xs"
              :disabled="verifying"
              @click="emit('verify')"
            >
              {{ verifying ? 'Checking…' : 'Check link' }}
            </button>
            <button v-if="running" type="button" class="btn-ghost text-xs" :disabled="busy" @click="emit('restart')">Restart</button>
          </div>
        </div>
        <ol>
          <li v-for="(stage, i) in pathStages" :key="stage.key" class="relative flex gap-3 pb-4 last:pb-0">
            <div class="flex w-3 flex-col items-center">
              <span class="mt-1.5 h-2.5 w-2.5 shrink-0 rounded-full" :class="stageDot[stage.tone]" />
              <span v-if="i < pathStages.length - 1" class="mt-1 w-px flex-1 bg-line" />
            </div>
            <div class="min-w-0 flex-1">
              <div class="flex items-baseline justify-between gap-2">
                <p class="text-sm font-medium text-ink">{{ stage.title }}</p>
                <p class="text-xs font-medium" :class="stageText[stage.tone]">{{ stage.observation }}</p>
              </div>
              <p class="mt-0.5 wrap-anywhere text-xs text-ink-muted">{{ stage.detail }}</p>
            </div>
          </li>
        </ol>

        <p v-if="verifyDetail" role="status" class="wrap-anywhere text-xs text-ink-muted">Last manual check: {{ verifyDetail }}</p>
        <p v-if="runtime?.error" class="wrap-anywhere rounded-xl border border-bad/30 bg-bad/10 px-3 py-2 text-xs text-bad">{{ runtime.error }}</p>
        <p v-if="runtime?.startedAt" class="text-xs text-ink-muted">Connector started at {{ runtime.startedAt }}</p>
        <div v-if="!isNgrok" class="rounded-xl border border-line bg-surface-0/60 p-3">
          <p v-if="service.cloudflaredPath" class="mb-2 wrap-anywhere text-xs text-ink-muted">
            cloudflared: {{ service.cloudflaredPath }}
          </p>
          <p v-else-if="cloudflared" class="mb-2 wrap-anywhere text-xs" :class="cloudflared.supported ? 'text-ink-muted' : 'text-warn'">
            {{ cloudflared.supported
              ? cloudflared.version || 'cloudflared is installed'
              : cloudflared.message || 'cloudflared is missing or unsupported' }}
          </p>
          <IngressValidateHint
            :config-path="service.tunnelConfigPath ?? ''"
            :service-name="service.name"
            :tunnel-id="service.tunnelId"
            :public-url="publicUrl"
            :effective-path="service.effectiveConfigPath"
            :cloudflared-path="service.cloudflaredPath"
          />
          <button type="button" class="mt-2 text-[11px] text-brand underline" @click="emit('edit')">
            Change config path…
          </button>
        </div>
        <div>
          <p class="text-xs text-ink-muted">Recent connector log lines (sanitized). Use these for diagnosis only.</p>
          <pre class="max-h-72 overflow-auto whitespace-pre-wrap rounded-xl border border-line bg-surface-0 p-3 font-mono text-[10px] text-ink-faint">{{
            (runtime?.logTail ?? []).join('\n') || 'No log lines yet.'
          }}</pre>
        </div>
      </div>
    </div>
  </aside>
</template>
