<script setup lang="ts">
import type { RouteLocationRaw } from 'vue-router'
import { RouterLink } from 'vue-router'

withDefaults(defineProps<{ to?: RouteLocationRaw; label?: string }>(), {
  to: undefined,
  label: 'Back to connections',
})

const emit = defineEmits<{ click: [] }>()
</script>

<template>
  <RouterLink v-if="to" :to="to" class="no-drag icon-action shrink-0" :aria-label="label" :title="label">
    <svg fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true">
      <path stroke-linecap="round" stroke-linejoin="round" d="M15 18l-6-6 6-6" />
    </svg>
  </RouterLink>
  <button v-else type="button" class="no-drag icon-action shrink-0" :aria-label="label" :title="label" @click="emit('click')">
    <svg fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2" aria-hidden="true">
      <path stroke-linecap="round" stroke-linejoin="round" d="M15 18l-6-6 6-6" />
    </svg>
  </button>
</template>
