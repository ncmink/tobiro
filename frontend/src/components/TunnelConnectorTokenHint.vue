<script setup lang="ts">
import { computed } from 'vue'

const props = defineProps<{ tunnelId: string }>()

const id = computed(() => props.tunnelId.trim())
const looksLikeUuid = computed(() =>
  /^[0-9a-fA-F]{8}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{4}-[0-9a-fA-F]{12}$/.test(id.value),
)
</script>

<template>
  <div
    v-if="looksLikeUuid"
    class="rounded-xl border border-line bg-surface-0/60 px-3 py-2.5 text-xs text-ink-muted"
  >
    <p class="font-medium text-ink">Connector token</p>
    <p class="mt-1 leading-relaxed">
      Paste a connector token from the dashboard, or enable <strong class="text-ink">Fetch automatically on Save</strong>
      to run <code class="font-mono text-[11px]">cloudflared tunnel token {{ id }}</code> locally (requires
      <code class="font-mono text-[11px]">cloudflared tunnel login</code> first). At runtime Tobiro uses
      <code class="font-mono text-[11px]">--token-file</code>, not the token on the command line.
    </p>
    <p class="mt-2 leading-relaxed text-ink-faint">
      <strong class="text-ink-muted">Inactive</strong> in
      <a
        class="text-brand underline"
        href="https://dash.cloudflare.com/"
        target="_blank"
        rel="noopener noreferrer"
      >Cloudflare Dashboard</a>
      only means no connector is running yet. After Save, acknowledge risks, and <strong class="text-ink-muted">Start</strong>
      here — the tunnel should show active.
    </p>
  </div>
</template>