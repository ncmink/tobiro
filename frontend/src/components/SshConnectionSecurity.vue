<script setup lang="ts">
import { computed } from 'vue'

import type { domain } from '@/lib/bindings'
import { policyLabel, policyViewToId, securityPresentation } from '@/lib/sshSecurity'

const props = defineProps<{
  security: domain.SSHConnectionSecurity | null | undefined
  state: string
  interactive?: boolean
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
  if ((!sec && !props.interactive) || (props.state !== 'connected' && props.state !== 'failed')) return []
  return [
    { label: 'Key exchange', value: sec?.keyExchange },
      { label: 'Host verification', value: sec?.verifiedHostFingerprint ? 'Verified' : 'Unknown' },
      { label: 'Verified host key (SHA256)', value: sec?.verifiedHostFingerprint || 'Unknown' },
      { label: 'Client authentication', value: sec?.clientAuthenticated ? 'Authenticated' : 'Unknown' },
      // The embedded client's callback runs before each attempt, not on final success.
      { label: 'Client authentication method', value: 'Unknown' },
    ...(props.interactive ? [{ label: 'Remote shell startup', value: props.state === 'connected' ? 'Started' : 'Unknown' }] : []),
    { label: props.interactive ? 'Host authentication algorithm' : 'Host authentication (classical)', value: sec?.hostKeyAlgorithm },
    { label: 'Encryption (client → server)', value: sec?.cipherClientToServer },
    { label: 'Encryption (server → client)', value: sec?.cipherServerToClient },
    { label: 'MAC (client → server)', value: sec?.macClientToServer },
    { label: 'MAC (server → client)', value: sec?.macServerToClient },
    { label: props.interactive ? 'Initial negotiation observed at' : 'Last negotiation observed at', value: negotiatedAt.value },
  ].filter((row) => props.interactive || row.value)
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
    class="ssh-security-card mt-4 rounded-xl border border-line bg-surface-2 px-4 py-3"
    :data-tone="presentation.tone"
    aria-label="Connection security"
  >
    <div class="ssh-security-card__header flex flex-wrap items-start justify-between gap-3">
      <h3 class="text-sm font-semibold text-ink">Connection security</h3>
      <span
        class="ssh-security-card__status inline-flex items-center rounded-full border px-2.5 py-0.5 text-xs font-semibold"
        :class="toneClass"
      >
        {{ interactive && security?.status === 'pqc_hybrid' && state === 'connected' ? 'Hybrid post-quantum key exchange' : presentation.label }}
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

    <details v-if="details.length" class="ssh-security-card__details mt-3 border-t border-line pt-2">
      <summary class="no-drag cursor-pointer py-1 text-xs font-medium text-ink focus-visible:outline-2 focus-visible:outline-brand">
        Technical details
      </summary>
      <dl class="mt-2 grid gap-3 break-words text-sm sm:grid-cols-2">
        <div v-for="row in details" :key="row.label" class="min-w-0">
          <dt class="text-xs text-ink-faint">{{ row.label }}</dt>
          <dd class="mt-0.5 break-all font-mono text-xs text-ink">{{ row.value || 'Unknown' }}</dd>
        </div>
      </dl>
    </details>
  </section>
</template>

<style scoped>
:global(:root:not([data-theme='light']) .ssh-security-card) {
  --ssh-status: #c1c3d4;
  background-color: #181920;
  border-color: #3a3b49;
}

:global(:root:not([data-theme='light']) .ssh-security-card[data-tone='ok']) {
  --ssh-status: #86efac;
}

:global(:root:not([data-theme='light']) .ssh-security-card[data-tone='warn']) {
  --ssh-status: #f5ce85;
}

:global(:root:not([data-theme='light']) .ssh-security-card[data-tone='bad']) {
  --ssh-status: #fda4af;
}

:global(:root:not([data-theme='light']) .ssh-security-card__header) {
  justify-content: flex-start;
  align-items: center;
  gap: 0.375rem 0.75rem;
  margin-bottom: 0.25rem;
}

:global(:root:not([data-theme='light']) .ssh-security-card__status) {
  gap: 0.375rem;
  color: var(--ssh-status);
  background-color: color-mix(in srgb, var(--ssh-status) 10%, transparent);
  border-color: color-mix(in srgb, var(--ssh-status) 35%, transparent);
}

:global(:root:not([data-theme='light']) .ssh-security-card__status::before) {
  content: '';
  width: 0.375rem;
  height: 0.375rem;
  border-radius: 50%;
  background-color: currentColor;
}

:global(:root:not([data-theme='light']) .ssh-security-card__details > summary) {
  color: #c1c3d4;
}

:global(:root:not([data-theme='light']) .ssh-security-card__details > summary:hover) {
  color: var(--color-ink);
}
</style>