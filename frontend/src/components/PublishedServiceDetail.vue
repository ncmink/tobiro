<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import type { main } from '@/lib/bindings'
import IngressValidateHint from '@/components/IngressValidateHint.vue'
import {
  primaryActionLabel,
  publishedPresentation,
  publishedToneClasses,
  stageLabel,
} from '@/lib/publishedStatus'

const props = defineProps<{
  service: main.PublishedServiceView
  runtime: main.PublishedServiceRuntimeView | null
  busy?: boolean
  verifying?: boolean
  copied?: boolean
  verifyDetail?: string
}>()

const emit = defineEmits<{
  close: []
  primary: []
  start: []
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

/** Shown as a call-to-action card only when the next step is not just Start/Stop. */
const needsAction = computed(() => !['start', 'stop', 'none'].includes(status.value.primary))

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
  if (props.verifyDetail) return props.verifyDetail
  const d = props.runtime?.detail ?? ''
  return d.startsWith('public HTTP') || d.startsWith('public endpoint') ? d : ''
})

const tab = ref<'overview' | 'config' | 'activity' | 'diagnostics'>('overview')
const status = computed(() => publishedPresentation(props.service, props.runtime))
const tone = computed(() => publishedToneClasses(status.value.tone))

const publicUrl = computed(() => {
  const host = props.service.publicHostname?.trim().toLowerCase()
  if (!host) return ''
  let path = (props.service.publicPath ?? '').trim() || '/'
  if (!path.startsWith('/')) path = `/${path}`
  return `https://${host}${path === '/' ? '' : path}`
})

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
      detail: 'cloudflared running on this Mac',
    },
    {
      key: 'tunnel',
      title: 'Cloudflare tunnel',
      observation: stageLabel('tunnel', rt?.tunnel),
      tone: stageTone(rt?.tunnel),
      detail: 'Edge connection reported by connector metrics',
    },
    {
      key: 'public',
      title: 'Public endpoint',
      observation: stageLabel('public', rt?.public),
      tone: stageTone(rt?.public),
      detail: publicDetail.value || 'Probed over HTTPS from this Mac, without credentials',
    },
  ]
})

const stopExplanation = computed(() => {
  const rt = props.runtime
  if (!rt || rt.process !== 'stopped') return ''
  if (rt.error?.trim()) return `Stopped after an unexpected exit: ${rt.error}`
  return 'Connector is stopped. Tobiro does not infer whether you stopped it or it exited from older logs.'
})

watch(
  () => props.service.id,
  () => {
    tab.value = 'overview'
  },
)
</script>

<template>
  <aside class="flex h-full min-h-0 flex-col rounded-2xl border border-line bg-surface-1">
    <header class="space-y-3 border-b border-line px-4 py-3">
      <div class="flex items-start justify-between gap-3">
        <div class="min-w-0">
          <h2 class="truncate text-lg font-semibold text-ink">{{ service.name }}</h2>
          <p class="mt-1 inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[11px] font-medium" :class="tone.chip">
            <span class="h-1.5 w-1.5 rounded-full" :class="[tone.dot, status.busy ? 'animate-pulse' : '']" />
            {{ status.label }}
          </p>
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
          <button v-else type="button" class="btn-brand text-xs" :disabled="busy" @click="emit('start')">
            {{ busy ? 'Starting…' : 'Start' }}
          </button>
          <button
            type="button"
            class="grid h-8 w-8 place-items-center rounded-lg text-ink-faint hover:bg-surface-2 hover:text-ink"
            aria-label="Close"
            @click="emit('close')"
          >
            <svg class="h-4 w-4" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </div>
      </div>

      <div
        v-if="service.publicUrl"
        class="flex items-center gap-1 rounded-xl border border-line bg-surface-2 py-1 pl-3 pr-1"
      >
        <span class="min-w-0 flex-1 truncate font-mono text-xs text-ink" :title="service.publicUrl">
          {{ service.publicUrl }}
        </span>
        <button
          type="button"
          class="rounded-lg px-2 py-1 text-xs text-ink-muted hover:bg-surface-1 hover:text-ink"
          @click="emit('copy')"
        >
          {{ copied ? 'Copied' : 'Copy' }}
        </button>
        <button
          type="button"
          class="rounded-lg px-2 py-1 text-xs text-brand hover:bg-surface-1"
          @click="emit('open')"
        >
          Open ↗
        </button>
      </div>
    </header>

    <nav class="flex gap-1 border-b border-line px-2 py-2">
      <button
        v-for="t in [
          ['overview', 'Overview'],
          ['config', 'Configuration'],
          ['activity', 'Activity'],
          ['diagnostics', 'Diagnostics'],
        ] as const"
        :key="t[0]"
        type="button"
        class="rounded-lg px-2.5 py-1.5 text-xs font-medium"
        :class="tab === t[0] ? 'bg-brand/15 text-brand' : 'text-ink-muted hover:bg-surface-2'"
        @click="tab = t[0]"
      >
        {{ t[1] }}
      </button>
    </nav>

    <div class="min-h-0 flex-1 overflow-y-auto px-4 py-4">
      <div v-if="tab === 'overview'" class="space-y-4">
        <div
          v-if="needsAction"
          class="rounded-xl border px-3 py-3"
          :class="status.tone === 'bad' ? 'border-bad/30 bg-bad/10' : 'border-warn/30 bg-warn/10'"
        >
          <p class="text-sm font-medium" :class="tone.text">{{ status.label }}</p>
          <p class="mt-1 text-xs text-ink-muted">{{ status.hint }}</p>
          <div class="mt-2.5 flex flex-wrap gap-2">
            <button
              type="button"
              class="btn-brand text-xs"
              :disabled="busy || verifying"
              @click="emit('primary')"
            >
              {{ verifying && status.primary === 'verify_public' ? 'Verifying…' : primaryActionLabel(status.primary) }}
            </button>
            <button
              v-if="status.id === 'public_error'"
              type="button"
              class="btn-ghost text-xs"
              @click="emit('edit')"
            >
              Edit path / config
            </button>
          </div>
        </div>
        <p v-else class="text-xs text-ink-muted">{{ status.hint }}</p>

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
              <p class="mt-0.5 break-all text-xs text-ink-faint">{{ stage.detail }}</p>
              <button
                v-if="stage.key === 'public' && running"
                type="button"
                class="mt-1.5 text-xs text-brand hover:underline disabled:opacity-50"
                :disabled="verifying"
                @click="emit('verify')"
              >
                {{ verifying ? 'Verifying…' : 'Verify now' }}
              </button>
            </div>
          </li>
        </ol>

        <p v-if="stopExplanation" class="rounded-xl border border-line bg-surface-2 px-3 py-2 text-xs text-ink-muted">
          {{ stopExplanation }}
        </p>
        <p v-if="runtime?.error" class="rounded-xl border border-bad/30 bg-bad/10 px-3 py-2 text-xs text-bad">{{ runtime.error }}</p>
      </div>

      <dl v-else-if="tab === 'config'" class="space-y-3 text-sm">
        <div>
          <dt class="text-xs text-ink-faint">Provider</dt>
          <dd class="text-ink">Cloudflare Named Tunnel</dd>
        </div>
        <div>
          <dt class="text-xs text-ink-faint">Local origin</dt>
          <dd class="font-mono text-xs text-ink">{{ service.originUrl }}</dd>
        </div>
        <div>
          <dt class="text-xs text-ink-faint">Public hostname</dt>
          <dd class="font-mono text-xs text-ink">{{ service.publicHostname }}</dd>
        </div>
        <div>
          <dt class="text-xs text-ink-faint">Public path</dt>
          <dd class="font-mono text-xs text-ink">{{ service.publicPath || '/' }}</dd>
        </div>
        <div>
          <dt class="text-xs text-ink-faint">Tunnel UUID</dt>
          <dd class="break-all font-mono text-xs text-ink">{{ service.tunnelId }}</dd>
        </div>
        <div>
          <dt class="text-xs text-ink-faint">Connector credential</dt>
          <dd class="text-ink">{{ service.hasTunnelToken ? 'Stored securely (not shown)' : 'Missing' }}</dd>
        </div>
        <div class="flex flex-wrap gap-2 pt-2">
          <button type="button" class="btn-ghost text-xs" @click="emit('edit')">Edit service</button>
          <button type="button" class="btn-ghost text-xs text-bad" @click="emit('delete')">Delete service</button>
        </div>
      </dl>

      <div v-else-if="tab === 'activity'" class="space-y-2 text-sm text-ink-muted">
        <p>Current status: <span :class="tone.text">{{ status.label }}</span></p>
        <p v-if="runtime?.startedAt">Connector started at {{ runtime.startedAt }}</p>
        <p v-else>No active connector start time.</p>
        <p class="text-xs text-ink-faint">
          Successful historical tunnel logs are not treated as proof that the service is reachable now.
        </p>
        <button type="button" class="btn-ghost text-xs" :disabled="busy" @click="emit('restart')">Restart</button>
      </div>

      <div v-else class="space-y-3">
        <div class="rounded-xl border border-line bg-surface-0/60 p-3">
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
