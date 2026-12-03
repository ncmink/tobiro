<script setup lang="ts">
import { ref } from 'vue'

import { ReplaceHostKey } from '@/api'
import AppModal from '@/components/AppModal.vue'
import type { domain } from '@/lib/bindings'
import { errorMessage } from '@/lib/state'

const props = defineProps<{ change: domain.HostKeyChange }>()

const emit = defineEmits<{ close: []; replaced: [] }>()

const replacing = ref(false)
const error = ref('')

async function replace() {
  replacing.value = true
  error.value = ''
  try {
    await ReplaceHostKey(props.change.profileId, props.change.fingerprint,props.change.sessionId,props.change.generation)
    emit('replaced')
  } catch (err) {
    error.value = errorMessage(err, 'Could not replace the host key')
  } finally {
    replacing.value = false
  }
}
</script>

<template>
  <AppModal
    title="This server's key has changed"
    subtitle="The connection was refused because the server no longer matches the key recorded for it."
    width="max-w-lg"
    @close="emit('close')"
  >
    <div class="space-y-4">
      <div>
        <p class="text-xs text-ink-faint">Server</p>
        <p class="mt-0.5 font-mono text-sm text-ink">{{ change.host }}</p>
      </div>

      <div>
        <p class="text-xs text-ink-faint">Recorded key{{ (change.previous?.length ?? 0) > 1 ? 's' : '' }}</p>
        <p
          v-for="old in change.previous ?? []"
          :key="old.line"
          class="mt-0.5 font-mono text-sm leading-relaxed break-all text-ink-muted line-through decoration-bad/60"
        >
          {{ old.fingerprint }} <span class="no-underline text-ink-faint">({{ old.algorithm }}, line {{ old.line }})</span>
        </p>
      </div>

      <div>
        <p class="text-xs text-ink-faint">Key the server presented now ({{ change.algorithm }})</p>
        <p class="mt-0.5 font-mono text-sm leading-relaxed break-all text-ink">{{ change.fingerprint }}</p>
      </div>

      <!-- A rebuilt server and an attacker in the middle look identical from
           here; only the server's owner can tell them apart. -->
      <p class="rounded-xl border border-bad/40 bg-bad/10 px-3 py-2.5 text-xs leading-relaxed text-ink">
        Only continue if the server's owner confirms it was rebuilt or its key was rotated, and the new
        fingerprint above matches the one they give you. If you cannot confirm it, something else may be
        answering at this address — cancel.
      </p>

      <p class="text-xs leading-relaxed text-ink-muted">
        Replacing removes the old entry from
        <span class="font-mono">{{ change.knownHosts }}</span>
        (a copy is kept as <span class="font-mono">{{ change.knownHosts }}.old</span>) and records the new key.
      </p>

      <p v-if="error" role="alert" class="rounded-xl bg-bad/10 px-3 py-2 text-sm text-bad">{{ error }}</p>
    </div>

    <template #footer>
      <button type="button" class="btn-ghost" @click="emit('close')">Cancel</button>
      <button type="button" class="btn-brand" :disabled="replacing" @click="replace">
        {{ replacing ? 'Replacing…' : 'Replace key and connect' }}
      </button>
    </template>
  </AppModal>
</template>
