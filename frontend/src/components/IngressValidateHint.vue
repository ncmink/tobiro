<script setup lang="ts">
import { computed, ref, watch } from 'vue'

import { PickTunnelConfigFile, ValidatePublishedIngress } from '@/api'
import type { main } from '@/lib/bindings'
import { errorMessage } from '@/lib/state'
import { ingressValidateCommand, tunnelConfigFilePath } from '@/lib/tunnelConfig'

const props = defineProps<{
  serviceName: string
  tunnelId?: string
  /** Full public URL, e.g. https://host/path — used for the `ingress rule` probe. */
  publicUrl?: string
  /** Auto-detected or saved effective path reported by the backend. */
  effectivePath?: string
  /** When false the path is shown read-only (Diagnostics tab). */
  editable?: boolean
  cloudflaredPath?: string
}>()

const configPath = defineModel<string>('configPath', { default: '' })

const validating = ref(false)
const result = ref<main.IngressValidationView | null>(null)
const failure = ref('')
const copied = ref(false)

const autoPath = computed(() => props.effectivePath || tunnelConfigFilePath(props.serviceName))
const shownPath = computed(() => configPath.value.trim() || autoPath.value)
const command = computed(() =>
  configPath.value.trim()
    ? `cloudflared tunnel --config ${configPath.value.trim()} ingress validate`
    : ingressValidateCommand(props.serviceName),
)

const fallsThrough = computed(() => /service:\s*http_status:\s*404/.test(result.value?.ruleOutput ?? ''))

watch([configPath, () => props.serviceName], () => {
  result.value = null
  failure.value = ''
})

async function validate() {
  validating.value = true
  result.value = null
  failure.value = ''
  try {
    result.value = await ValidatePublishedIngress({
      name: props.serviceName,
      tunnelId: props.tunnelId ?? '',
      tunnelConfigPath: configPath.value.trim(),
      cloudflaredPath: props.cloudflaredPath ?? '',
      publicUrl: props.publicUrl ?? '',
    })
  } catch (e) {
    failure.value = errorMessage(e)
  } finally {
    validating.value = false
  }
}

async function browse() {
  try {
    const picked = await PickTunnelConfigFile()
    if (picked) configPath.value = picked
  } catch (e) {
    failure.value = errorMessage(e)
  }
}

async function copy() {
  await navigator.clipboard.writeText(command.value)
  copied.value = true
  window.setTimeout(() => (copied.value = false), 2000)
}
</script>

<template>
  <div class="space-y-2">
    <div class="flex items-center justify-between gap-2">
      <label class="text-sm font-medium text-ink" for="ingress-config-path">cloudflared config</label>
      <span v-if="editable && !configPath.trim()" class="text-[11px] text-ink-faint">auto-detect</span>
    </div>

    <div v-if="editable" class="flex gap-2">
      <input
        id="ingress-config-path"
        v-model="configPath"
        spellcheck="false"
        :placeholder="autoPath"
        class="min-w-0 flex-1 rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none focus:border-brand"
      />
      <button type="button" class="btn-ghost shrink-0 text-xs" @click="browse">Browse…</button>
    </div>
    <p v-else class="break-all rounded-lg bg-surface-2 px-3 py-2 font-mono text-xs text-ink-muted">
      {{ shownPath || 'No config file — cloudflared runs with --url' }}
    </p>

    <div class="flex flex-wrap items-center gap-2">
      <button type="button" class="btn-brand text-xs" :disabled="validating" @click="validate">
        {{ validating ? 'Validating…' : 'Validate ingress' }}
      </button>
      <button
        v-if="editable && configPath.trim()"
        type="button"
        class="btn-ghost text-xs"
        @click="configPath = ''"
      >
        Use auto-detect
      </button>
      <button type="button" class="ml-auto text-[11px] text-ink-faint underline-offset-2 hover:underline" @click="copy">
        {{ copied ? 'Copied' : 'Copy command' }}
      </button>
    </div>

    <div
      v-if="result"
      class="rounded-xl border px-3 py-2 text-xs"
      :class="result.valid ? 'border-ok/30 bg-ok/10 text-ok' : 'border-bad/30 bg-bad/10 text-bad'"
    >
      <p class="font-medium">{{ result.valid ? 'Ingress rules are valid' : 'Ingress validation failed' }}</p>
      <p class="mt-0.5 break-all font-mono text-[10px] opacity-80">{{ result.configPath }}</p>
      <pre v-if="result.output" class="mt-1.5 whitespace-pre-wrap font-mono text-[11px]">{{ result.output }}</pre>
      <div v-if="result.ruleUrl" class="mt-2 border-t border-current/20 pt-2 text-ink-muted">
        <p>
          Rule matching <span class="font-mono text-[11px] text-ink">{{ result.ruleUrl }}</span>
        </p>
        <pre class="mt-1 whitespace-pre-wrap font-mono text-[11px] text-ink">{{ result.ruleOutput || '—' }}</pre>
        <p v-if="fallsThrough" class="mt-2 rounded-lg bg-warn/10 px-2 py-1.5 text-warn">
          This public URL hits the catch-all 404 rule, so requests will not reach your local service. Make the
          hostname/path here match a rule in the config (for example path <code class="font-mono">/mcp</code>).
        </p>
      </div>
    </div>
    <p v-if="failure" class="rounded-xl bg-bad/10 px-3 py-2 text-xs text-bad">{{ failure }}</p>
  </div>
</template>
