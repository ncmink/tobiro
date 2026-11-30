<script setup lang="ts">
import AppModal from '@/components/AppModal.vue'

defineProps<{ name: string; running: boolean }>()

const emit = defineEmits<{ close: []; confirm: [] }>()
</script>

<template>
  <AppModal
    :title="`Delete “${name}”?`"
    subtitle="The profile and stored tunnel token are removed from this device."
    @close="emit('close')"
  >
    <p v-if="running" class="text-sm text-warn">
      This service is running. Tobiro will stop the owned cloudflared process before deletion.
    </p>
    <p class="text-sm text-ink-muted">
      The public hostname may still be reachable if other tunnel replicas or connectors remain active in your account.
    </p>
    <template #footer>
      <button type="button" class="btn-ghost" @click="emit('close')">Cancel</button>
      <button type="button" class="btn-danger" @click="emit('confirm')">Delete</button>
    </template>
  </AppModal>
</template>