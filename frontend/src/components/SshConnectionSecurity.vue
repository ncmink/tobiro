<script setup lang="ts">
import { computed } from 'vue'

import type { domain } from '@/lib/bindings'
import { policyLabel, policyViewToId, securityPresentation } from '@/lib/sshSecurity'

const props = defineProps<{
  security: domain.SSHConnectionSecurity | null | undefined
  state: string
  savedPolicy?: domain.SSHSecurityPolicy
}>()

const emit = defineEmits<{ settings: [] }>()
const presentation = computed(() => securityPresentation(props.security, props.state))
const policyPending = computed(() => props.state === 'connected' && !!props.security &&
  policyViewToId(props.savedPolicy) !== policyViewToId(props.security.policy))
const negotiatedAt = computed(() => {
  const raw = props.security?.negotiatedAt
  if (!raw) return ''
  const date = new Date(raw)
  return Number.isNaN(date.getTime()) ? '' : date.toLocaleString()
})
const details = computed(() => {
  const sec = props.security
  if (!sec || (props.state !== 'connected' && props.state !== 'failed')) return []
  return [
    { label: 'Key exchange', value: sec.keyExchange },
    { label: 'Host authentication (classical)', value: sec.hostKeyAlgorithm },
    { label: 'Encryption (client → server)', value: sec.cipherClientToServer },
    { label: 'Encryption (server → client)', value: sec.cipherServerToClient },
    { label: 'MAC (client → server)', value: sec.macClientToServer },
    { label: 'MAC (server → client)', value: sec.macServerToClient },
    { label: 'Negotiated at', value: negotiatedAt.value },
  ].filter((row) => row.value)
})

const toneClass = computed(() => {
  switch (presentation.value.tone) {
    case 'ok':
      return 'bg-ok/15 text-ok border-ok/30'
    case 'warn':
      return 'bg-warn/15 text-warn border-warn/30'
    case 'bad':
      return 'bg-bad/15 text-bad border-bad/30'
    default:
      return 'bg-surface-2 text-ink-muted border-line'
  }
})
</script>

<template>
  <section
    class="mt-4 rounded-xl border border-line bg-surface-2 px-4 py-3"
    aria-label="Connection security"
  >
    <div class="flex flex-wrap items-start justify-between gap-3">
      <h3 class="text-sm font-semibold text-ink">Connection security</h3>
      <span
        class="inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold"
        :class="toneClass"
      >
        {{ presentation.label }}
      </span>
    </div>
    <p class="mt-1 text-sm leading-relaxed text-ink-muted">{{ presentation.hint }}</p>
    <p class="mt-2 text-xs text-ink-muted">
      {{ state === 'connected' && security ? 'Session policy:' : 'Saved policy:' }}
      <span class="font-medium text-ink">{{ policyLabel(state === 'connected' && security ? security.policy : savedPolicy) }}</span>
      <button
        type="button"
        class="no-drag ml-2 font-medium text-brand underline underline-offset-2 focus-visible:outline-2 focus-visible:outline-brand"
        @click="emit('settings')"
      >
        Edit policy
      </button>
    </p>
    <p v-if="policyPending" class="mt-2 text-xs text-ink-muted">
      Reconnect to use your saved policy: {{ policyLabel(savedPolicy) }}.
    </p>

    <details v-if="details.length" class="mt-3 border-t border-line pt-2">
      <summary class="no-drag cursor-pointer py-1 text-xs font-medium text-ink focus-visible:outline-2 focus-visible:outline-brand">
        Technical details
      </summary>
      <dl class="mt-2 grid gap-3 break-words text-sm sm:grid-cols-2">
        <div v-for="row in details" :key="row.label" class="min-w-0">
          <dt class="text-xs text-ink-faint">{{ row.label }}</dt>
          <dd class="mt-0.5 font-mono text-xs text-ink">{{ row.value }}</dd>
        </div>
      </dl>
    </details>
  </section>
</template>