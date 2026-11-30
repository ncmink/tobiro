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
  verifyDetail?: string
}>()

const emit = defineEmits<{
  close: []
  primary: []
  restart: []
  edit: []
  verify: []
  copy: []
  open: []
  delete: []
}>()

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
      title: 'Local service',
      observation: stageLabel('origin', rt?.origin),
      detail: 'Loopback origin Tobiro probes while the connector is running.',
    },
    {
      title: 'Tobiro connector',
      observation: stageLabel('process', rt?.process),
      detail: 'Owned cloudflared process. Not every running process means the public URL works.',
    },
    {
      title: 'Cloudflare tunnel',
      observation: stageLabel('tunnel', rt?.tunnel),
      detail: 'Edge connectivity reported by the connector metrics.',
    },
    {
      title: 'Public endpoint',
      observation: stageLabel('public', rt?.public),
      detail: 'Only changes after an explicit Verify. Historical success is not shown as current health.',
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
    <header class="flex items-start justify-between gap-3 border-b border-line px-4 py-3">
      <div class="min-w-0">
        <p class="text-[10px] font-semibold uppercase tracking-[0.18em] text-brand">Service</p>
        <h2 class="truncate text-lg font-semibold text-ink">{{ service.name }}</h2>
        <p class="mt-1 truncate font-mono text-xs text-ink-muted">{{ service.publicUrl || service.publicHostname }}</p>
        <p class="mt-2 inline-flex items-center gap-1.5 rounded-full px-2 py-0.5 text-[11px] font-medium" :class="tone.chip">
          <span class="h-1.5 w-1.5 rounded-full" :class="[tone.dot, status.busy ? 'animate-pulse' : '']" />
          {{ status.label }}
        </p>
        <p class="mt-2 text-xs text-ink-muted">{{ status.hint }}</p>
      </div>
      <button type="button" class="btn-ghost shrink-0 text-xs" @click="emit('close')">Close</button>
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
        <ol class="space-y-0">
          <li v-for="(stage, i) in pathStages" :key="stage.title" class="relative flex gap-3 pb-4">
            <div class="flex w-4 flex-col items-center">
              <span class="mt-1 h-2.5 w-2.5 rounded-full bg-brand" />
              <span v-if="i < pathStages.length - 1" class="mt-1 w-px flex-1 bg-line" />
            </div>
            <div class="min-w-0 flex-1">
              <div class="flex flex-wrap items-baseline justify-between gap-2">
                <p class="text-sm font-semibold text-ink">{{ stage.title }}</p>
                <p class="text-xs font-medium text-ink-muted">{{ stage.observation }}</p>
              </div>
              <p class="mt-1 text-xs text-ink-faint">{{ stage.detail }}</p>
            </div>
          </li>
        </ol>

        <p v-if="stopExplanation" class="rounded-xl border border-line bg-surface-2 px-3 py-2 text-xs text-ink-muted">
          {{ stopExplanation }}
        </p>
        <p v-if="runtime?.error" class="rounded-xl border border-bad/30 bg-bad/10 px-3 py-2 text-xs text-bad">{{ runtime.error }}</p>
        <p v-else-if="runtime?.detail" class="text-xs text-ink-muted">{{ runtime.detail }}</p>
        <p v-if="verifyDetail" class="text-xs text-ink-muted">Verify: {{ verifyDetail }}</p>

        <div class="flex flex-wrap gap-2">
          <button
            v-if="status.primary !== 'none'"
            type="button"
            class="btn-brand text-xs"
            :disabled="busy"
            @click="emit('primary')"
          >
            {{ primaryActionLabel(status.primary) }}
          </button>
          <button type="button" class="btn-ghost text-xs" @click="emit('copy')">Copy public URL</button>
          <button type="button" class="btn-ghost text-xs" @click="emit('verify')">Verify endpoint</button>
          <button type="button" class="btn-ghost text-xs" @click="emit('open')">Open public URL</button>
        </div>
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
