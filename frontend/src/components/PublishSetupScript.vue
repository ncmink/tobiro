<script setup lang="ts">
import { computed, onUnmounted, ref, watch } from 'vue'

import { GetPublishSetupScript, SavePublishSetupScript } from '@/api'
import type { main } from '@/lib/bindings'
import { errorMessage } from '@/lib/state'

const props = defineProps<{
  name: string
  hostname: string
  origin: string
  path: string
}>()

type Platform = 'darwin' | 'linux' | 'windows'

const platforms: { id: Platform; label: string }[] = [
  { id: 'darwin', label: 'macOS' },
  { id: 'linux', label: 'Linux' },
  { id: 'windows', label: 'Windows' },
]

const platform = ref<Platform | ''>('')
const view = ref<main.PublishSetupScriptView | null>(null)
const error = ref('')
const notice = ref('')
let timer: number | undefined

const devicePlatform = computed(() => view.value?.devicePlatform ?? '')

function input(): main.PublishSetupInput {
  return {
    platform: platform.value,
    name: props.name,
    hostname: props.hostname,
    origin: props.origin,
    path: props.path,
  }
}

async function load() {
  try {
    const next = await GetPublishSetupScript(input())
    view.value = next
    if (!platform.value) platform.value = next.platform as Platform
    error.value = ''
  } catch (e) {
    error.value = errorMessage(e)
  }
}

watch(
  () => [platform.value, props.name, props.hostname, props.origin, props.path],
  () => {
    window.clearTimeout(timer)
    timer = window.setTimeout(() => void load(), 250)
  },
  { immediate: true },
)

onUnmounted(() => window.clearTimeout(timer))

async function copy() {
  if (!view.value) return
  await navigator.clipboard.writeText(view.value.pasteCommand)
  notice.value = `Copied. Paste it into ${view.value.shell === 'PowerShell' ? 'PowerShell' : 'Terminal'} and press Enter.`
}

async function save() {
  try {
    const path = await SavePublishSetupScript(input())
    if (path) notice.value = `Saved to ${path}. Run it with the command below.`
  } catch (e) {
    error.value = errorMessage(e)
  }
}
</script>

<template>
  <details class="rounded-xl border border-line p-3">
    <summary class="no-drag cursor-pointer text-sm font-medium text-ink">
      No tunnel yet? Create one with a script
    </summary>
    <div class="mt-3 space-y-3 text-sm">
      <p class="text-ink-muted">
        The script detects this device, installs or upgrades <code class="font-mono text-xs">cloudflared</code>
        (2025.4.0+) if needed, signs in with your own Cloudflare account, creates the tunnel, routes the public
        hostname, writes <code class="font-mono text-xs">~/.cloudflared/tobiro-&lt;name&gt;.yaml</code>, runs
        <code class="font-mono text-xs">ingress validate</code>, then prints the values for this form and copies the
        connector token to the clipboard. No API keys are requested.
      </p>

      <div class="flex flex-wrap gap-1.5" role="tablist">
        <button
          v-for="p in platforms"
          :key="p.id"
          type="button"
          role="tab"
          :aria-selected="platform === p.id"
          class="no-drag rounded-lg border px-2.5 py-1 text-xs font-medium transition"
          :class="platform === p.id ? 'border-brand bg-brand/10 text-ink' : 'border-line text-ink-muted hover:text-ink'"
          @click="platform = p.id"
        >
          {{ p.label }}<span v-if="devicePlatform === p.id" class="text-ink-faint"> · this device</span>
        </button>
      </div>

      <p v-if="error" class="rounded-xl bg-bad/10 px-3 py-2 text-xs text-bad">{{ error }}</p>

      <template v-if="view && !error">
        <pre
          class="max-h-40 overflow-auto rounded-xl border border-line bg-surface-2 p-3 font-mono text-[11px] leading-relaxed text-ink-muted"
        >{{ view.pasteCommand }}</pre>
        <div class="flex flex-wrap gap-2">
          <button type="button" class="btn-brand text-xs" @click="copy">Copy for terminal</button>
          <button type="button" class="btn-ghost text-xs" @click="save">Save script…</button>
        </div>
        <p class="text-xs text-ink-faint">
          Saved copy: <code class="font-mono">{{ view.runCommand }}</code>
        </p>
        <p v-if="!hostname" class="text-xs text-warn">
          Fill in the public hostname above first, or the script will ask for it.
        </p>
      </template>
      <p v-if="notice" class="text-xs text-ok">{{ notice }}</p>
    </div>
  </details>
</template>
