<script setup lang="ts">
import { computed, ref } from 'vue'

import AppModal from '@/components/AppModal.vue'

const props = defineProps<{ name: string; provider?: string }>()

const emit = defineEmits<{ close: []; confirm: [] }>()

const ackExpose = ref(false)
const ackRoutes = ref(false)
const ackExposure = ref(false)

const isNgrok = computed(() => props.provider === 'ngrok')

const canSubmit = computed(() => {
  if (!ackExpose.value) return false
  return isNgrok.value ? ackExposure.value : ackRoutes.value
})
</script>

<template>
  <AppModal
    :title="isNgrok ? 'Before you publish with ngrok' : 'Before you publish'"
    :subtitle="
      isNgrok
        ? 'Tobiro will open an HTTPS endpoint using your ngrok account.'
        : 'Start only after you understand what Cloudflare may expose.'
    "
    @close="emit('close')"
  >
    <p class="text-sm text-ink-muted">
      Starting <strong class="text-ink">{{ name }}</strong>
      <template v-if="isNgrok">
        runs the embedded ngrok agent with your authtoken. Traffic is exposed according to the scope you chose.
      </template>
      <template v-else>
        runs a local cloudflared connector using your tunnel token. Tobiro cannot see or validate every ingress route
        in your Cloudflare account.
      </template>
    </p>
    <ul class="mt-4 space-y-3 text-sm text-ink">
      <li class="flex gap-2">
        <input id="ack-expose" v-model="ackExpose" type="checkbox" class="mt-0.5" />
        <label for="ack-expose">
          I understand this publication may expose local services to the internet over HTTPS.
        </label>
      </li>
      <li v-if="isNgrok" class="flex gap-2">
        <input id="ack-exposure" v-model="ackExposure" type="checkbox" class="mt-0.5" />
        <label for="ack-exposure">
          I accept the exposure scope for this service (path-limited by default; whole-origin exposes every path on
          the port).
        </label>
      </li>
      <li v-else class="flex gap-2">
        <input id="ack-routes" v-model="ackRoutes" type="checkbox" class="mt-0.5" />
        <label for="ack-routes">
          I have reviewed ingress routes for this tunnel in the Cloudflare Dashboard (routes may also change outside
          Tobiro).
        </label>
      </li>
    </ul>
    <template #footer>
      <button type="button" class="btn-ghost" @click="emit('close')">Cancel</button>
      <button type="button" class="btn-brand" :disabled="!canSubmit" @click="emit('confirm')">
        Record acknowledgement
      </button>
    </template>
  </AppModal>
</template>