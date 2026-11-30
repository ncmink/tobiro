<script setup lang="ts">
import { computed, ref } from 'vue'

import AppModal from '@/components/AppModal.vue'

defineProps<{ name: string }>()

const emit = defineEmits<{ close: []; confirm: [] }>()

const ackExpose = ref(false)
const ackRoutes = ref(false)

const canSubmit = computed(() => ackExpose.value && ackRoutes.value)
</script>

<template>
  <AppModal title="Before you publish" subtitle="Start only after you understand what Cloudflare may expose." @close="emit('close')">
    <p class="text-sm text-ink-muted">
      Starting <strong class="text-ink">{{ name }}</strong> runs a local cloudflared connector using your tunnel token.
      Tobiro cannot see or validate every ingress route in your Cloudflare account.
    </p>
    <ul class="mt-4 space-y-3 text-sm text-ink">
      <li class="flex gap-2">
        <input id="ack-expose" v-model="ackExpose" type="checkbox" class="mt-0.5" />
        <label for="ack-expose">
          I understand this tunnel may expose local services to the internet according to routes configured in Cloudflare.
        </label>
      </li>
      <li class="flex gap-2">
        <input id="ack-routes" v-model="ackRoutes" type="checkbox" class="mt-0.5" />
        <label for="ack-routes">
          I have reviewed ingress routes for this tunnel in the Cloudflare Dashboard (routes may also change outside Tobiro).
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