<script setup lang="ts">
import { computed, onMounted, reactive, ref, watch } from 'vue'

import { GetSSHCapabilities, ReadSSHCommand } from '@/api'
import AppSelect from '@/components/AppSelect.vue'
import { domain, type main } from '@/lib/bindings'
import {
  SSH_POLICY_OPTIONS,
  customKexFromText,
  customKexToText,
  policyViewToId,
  validateCustomKexLines,
  type SshPolicyId,
} from '@/lib/sshSecurity'
import { isSSHSession } from '@/lib/sshKind'
import { errorMessage } from '@/lib/state'
import { useConnectionsStore } from '@/stores/connections'

const props = defineProps<{ connection: main.ConnectionView }>()

const isSession = computed(() => isSSHSession(props.connection.profile.kind))
const store = useConnectionsStore()
const recoveryEnabled = computed(() => props.connection.profile.ssh?.autoRecovery?.enabled ?? false)
const switching = ref(false)
const switchError = ref('')
async function toggleRecovery() {
  if (switching.value || saving.value) return
  switching.value = true
  switchError.value = ''
  try {
    await store.setRecoveryEnabled(props.connection.profile.id, !recoveryEnabled.value)
  } catch (err) {
    switchError.value = errorMessage(err, 'Could not save auto recovery. Try again.')
  } finally {
    switching.value = false
  }
}

const emit = defineEmits<{ save: [input: domain.TunnelInput] }>()

const policyValues: Record<SshPolicyId, domain.SSHSecurityPolicy> = {
  automatic: domain.SSHSecurityPolicy.SSHPolicyAutomatic,
  prefer_pqc: domain.SSHSecurityPolicy.SSHPolicyPreferPQC,
  require_pqc: domain.SSHSecurityPolicy.SSHPolicyRequirePQC,
  custom: domain.SSHSecurityPolicy.SSHPolicyCustom,
}

/** One row of the forwards editor, kept as strings while it is being typed. */
interface ForwardRow {
  name: string
  localPort: number | string
  remoteHost: string
  remotePort: number | string
}

function rowsOf(connection: main.ConnectionView): ForwardRow[] {
  return (connection.profile.ssh?.forwards ?? []).map((f) => ({
    name: f.name,
    localPort: f.localPort,
    remoteHost: f.remoteHost,
    remotePort: f.remotePort,
  }))
}

function policyOf(connection: main.ConnectionView): SshPolicyId {
  return policyViewToId(connection.profile.ssh?.security?.policy)
}

const caps = ref<main.SSHCapabilitiesView | null>(null)

onMounted(async () => {
  try {
    caps.value = await GetSSHCapabilities()
  } catch {
    caps.value = null
  }
})

const form = reactive({
  host: props.connection.profile.host,
  port: props.connection.profile.port || 22,
  user: props.connection.profile.ssh?.user ?? '',
  forwards: rowsOf(props.connection) as ForwardRow[],
  securityPolicy: policyOf(props.connection),
  customKexText: customKexToText(props.connection.profile.ssh?.security?.kexAlgorithms),
  recoveryKeepalive: props.connection.profile.ssh?.autoRecovery?.keepaliveIntervalSeconds ?? 15,
  recoveryMissed: props.connection.profile.ssh?.autoRecovery?.maxMissedKeepalives ?? 3,
  recoveryInitial: props.connection.profile.ssh?.autoRecovery?.initialRetryDelaySeconds ?? 5,
  recoveryMax: props.connection.profile.ssh?.autoRecovery?.maxRetryDelaySeconds ?? 60,
})

// A save elsewhere — an import, another window, the connection being reloaded —
// should be reflected here rather than sitting behind stale fields. An edit in
// progress is left alone: overwriting what someone is typing is worse than
// showing them a value a moment out of date.
watch(
  () => props.connection.profile,
  (profile) => {
    if (dirty.value) return
    form.host = profile.host
    form.port = profile.port || 22
    form.user = profile.ssh?.user ?? ''
    form.forwards = rowsOf(props.connection)
    form.securityPolicy = policyOf(props.connection)
    form.customKexText = customKexToText(profile.ssh?.security?.kexAlgorithms)
    form.recoveryKeepalive = profile.ssh?.autoRecovery?.keepaliveIntervalSeconds ?? 15
    form.recoveryMissed = profile.ssh?.autoRecovery?.maxMissedKeepalives ?? 3
    form.recoveryInitial = profile.ssh?.autoRecovery?.initialRetryDelaySeconds ?? 5
    form.recoveryMax = profile.ssh?.autoRecovery?.maxRetryDelaySeconds ?? 60
  },
)

const policyHelp = computed(
  () => SSH_POLICY_OPTIONS.find((o) => o.id === form.securityPolicy) ?? SSH_POLICY_OPTIONS[0],
)

const saved = computed(() => {
  const profile = props.connection.profile
  return shape({
    host: profile.host,
    port: profile.port || 22,
    user: profile.ssh?.user ?? '',
    forwards: rowsOf(props.connection),
    securityPolicy: policyOf(props.connection),
    customKexText: customKexToText(props.connection.profile.ssh?.security?.kexAlgorithms),
    recoveryKeepalive: props.connection.profile.ssh?.autoRecovery?.keepaliveIntervalSeconds ?? 15,
    recoveryMissed: props.connection.profile.ssh?.autoRecovery?.maxMissedKeepalives ?? 3,
    recoveryInitial: props.connection.profile.ssh?.autoRecovery?.initialRetryDelaySeconds ?? 5,
    recoveryMax: props.connection.profile.ssh?.autoRecovery?.maxRetryDelaySeconds ?? 60,
  })
})

const dirty = computed(() => shape(form) !== saved.value)

/** A comparable rendering of the whole tunnel, used only to spot a change. */
function shape(state: {
  host: string
  port: number | string
  user: string
  forwards: ForwardRow[]
  securityPolicy: SshPolicyId
  customKexText: string
  recoveryKeepalive: number | string
  recoveryMissed: number | string
  recoveryInitial: number | string
  recoveryMax: number | string
}): string {
  const ports = state.forwards
    .map((f) => `${f.name}|${f.localPort}|${f.remoteHost}|${f.remotePort}`)
    .join(' ')
  return `${state.host.trim()}|${Number(state.port) || 22}|${state.user.trim()}|${ports}|${state.securityPolicy}|${state.customKexText.trim()}|${state.recoveryKeepalive}|${state.recoveryMissed}|${state.recoveryInitial}|${state.recoveryMax}`
}

const saving = ref(false)
const error = ref('')
const note = ref('')

function addForward() {
  form.forwards.push({ name: '', localPort: '', remoteHost: 'localhost', remotePort: '' })
}

function addAPIForward() {
  form.forwards.push({
    name: 'Kubernetes API',
    localPort: 16443,
    remoteHost: 'localhost',
    remotePort: 6443,
  })
}

function removeForward(index: number) {
  form.forwards.splice(index, 1)
}

function revert() {
  form.host = props.connection.profile.host
  form.port = props.connection.profile.port || 22
  form.user = props.connection.profile.ssh?.user ?? ''
  form.forwards = rowsOf(props.connection)
  form.securityPolicy = policyOf(props.connection)
  form.customKexText = customKexToText(props.connection.profile.ssh?.security?.kexAlgorithms)
  form.recoveryKeepalive = props.connection.profile.ssh?.autoRecovery?.keepaliveIntervalSeconds ?? 15
  form.recoveryMissed = props.connection.profile.ssh?.autoRecovery?.maxMissedKeepalives ?? 3
  form.recoveryInitial = props.connection.profile.ssh?.autoRecovery?.initialRetryDelaySeconds ?? 5
  form.recoveryMax = props.connection.profile.ssh?.autoRecovery?.maxRetryDelaySeconds ?? 60
  error.value = ''
  note.value = ''
}

/**
 * The paste field.
 *
 * The command is the artefact engineers actually pass around, so reading one
 * fills the whole section rather than asking for the same six values again. It
 * is parsed in Go, so the rules that accept it here are the ones that validate
 * it on save.
 */
const command = ref('')
const reading = ref(false)

async function readCommand() {
  if (command.value.trim() === '') return
  reading.value = true
  error.value = ''
  note.value = ''
  try {
    const parsed = await ReadSSHCommand(command.value)
    form.host = parsed.profile.host
    form.port = parsed.profile.port
    form.user = parsed.profile.ssh.user
    form.forwards = (parsed.profile.ssh.forwards ?? []).map((f) => ({
      name: f.name,
      localPort: f.localPort,
      remoteHost: f.remoteHost,
      remotePort: f.remotePort,
    }))
    command.value = ''
    note.value = parsed.privateKeyPath
      ? `Filled in. The key ${parsed.privateKeyPath} can be added in Accounts.`
      : 'Filled in from the command. Check it over, then save.'
  } catch (err) {
    error.value = errorMessage(err, 'Could not read that command')
  } finally {
    reading.value = false
  }
}

function submit() {
  if (switching.value || saving.value) return
  error.value = ''
  note.value = ''

  if (!form.host.trim()) {
    error.value = 'Enter the SSH server address (host or IP).'
    return
  }
  if (!form.user.trim()) {
    error.value = 'Enter the SSH username for this connection.'
    return
  }

  if (!isSession.value) {
    for (const row of form.forwards) {
      if (!Number(row.localPort) || !Number(row.remotePort)) {
        error.value = 'Every forwarded port needs a port on this machine and one on the far side.'
        return
      }
    }
  }

  if (form.securityPolicy === 'custom') {
    const customErr = validateCustomKexLines(form.customKexText)
    if (customErr) {
      error.value = customErr
      return
    }
  }

  const security: domain.SSHSecuritySettings = {
    policy: policyValues[form.securityPolicy],
    kexAlgorithms:
      form.securityPolicy === 'custom' ? customKexFromText(form.customKexText) : [],
  }

  saving.value = true
  emit(
    'save',
    {
      host: form.host.trim(),
      port: Number(form.port) || 22,
      ssh: {
        user: form.user.trim(),
        security,
        autoRecovery: {
          enabled: !isSession.value && recoveryEnabled.value,
          keepaliveIntervalSeconds: Number(form.recoveryKeepalive) || 15,
          maxMissedKeepalives: Number(form.recoveryMissed) || 3,
          initialRetryDelaySeconds: Number(form.recoveryInitial) || 5,
          maxRetryDelaySeconds: Number(form.recoveryMax) || 60,
        },
        forwards: isSession.value
          ? []
          : form.forwards.map((row) => ({
          name: row.name.trim(),
          localPort: Number(row.localPort),
          remoteHost: row.remoteHost.trim() || 'localhost',
          remotePort: Number(row.remotePort),
        })),
      },
    } as unknown as domain.TunnelInput,
  )
}

defineExpose({
  done() {
    saving.value = false
    error.value = ''
      note.value = 'Saved.'
  },
  fail(message: string) {
    error.value = message
    saving.value = false
  },
})
</script>

<template>
  <section class="rounded-2xl border border-line bg-surface-1">
    <header class="border-b border-line px-6 py-4">
      <h2 class="text-base font-semibold text-ink">{{ isSession ? 'SSH server' : 'Server & ports' }}</h2>
      <p class="mt-0.5 text-xs leading-relaxed text-ink-muted">
        {{
          isSession
            ? 'Configure the SSH destination and security options. Changes apply on the next connection.'
            : 'Changes to the SSH server and saved port mappings apply the next time you connect.'
        }}
      </p>
    </header>

    <form class="space-y-4 px-6 py-5" @submit.prevent="submit">
      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="tunnel-command">
          Paste an ssh command <span class="font-normal text-ink-faint">(optional)</span>
        </label>
        <div class="flex gap-2">
          <input
            id="tunnel-command"
            v-model="command"
            type="text"
            spellcheck="false"
            placeholder="ssh -N -L 16443:localhost:6443 server1@172.16.20.65"
            class="w-full min-w-0 rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none transition placeholder:text-ink-faint focus:border-brand"
            @keydown.enter.prevent="readCommand"
          />
          <button
            type="button"
            class="no-drag shrink-0 rounded-xl border border-line-strong px-3 py-2 text-sm font-medium text-ink transition hover:border-brand/60 hover:text-brand disabled:opacity-50"
            :disabled="reading || command.trim() === ''"
            @click="readCommand"
          >
            {{ reading ? 'Reading…' : 'Fill in' }}
          </button>
        </div>
      </div>

      <div class="grid grid-cols-[1fr_120px] gap-3">
        <div>
          <label class="mb-1.5 block text-sm font-medium text-ink" for="tunnel-host">
            SSH server
          </label>
          <input
            id="tunnel-host"
            v-model="form.host"
            type="text"
            placeholder="172.16.20.65"
            spellcheck="false"
            class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-sm text-ink outline-none transition placeholder:text-ink-faint focus:border-brand"
          />
        </div>
        <div>
          <label class="mb-1.5 block text-sm font-medium text-ink" for="tunnel-port">Port</label>
          <input
            id="tunnel-port"
            v-model.number="form.port"
            type="number"
            min="1"
            max="65535"
            class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-sm text-ink outline-none transition focus:border-brand"
          />
        </div>
      </div>

      <div>
        <label class="mb-1.5 block text-sm font-medium text-ink" for="tunnel-user">SSH username</label>
        <input
          id="tunnel-user"
          v-model="form.user"
          type="text"
          placeholder="server1"
          spellcheck="false"
          class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-sm text-ink outline-none transition placeholder:text-ink-faint focus:border-brand"
        />
        <p class="mt-1.5 text-xs leading-relaxed text-ink-muted">
          All accounts for this tunnel use this SSH username. Manage passwords and keys in Accounts.
        </p>
      </div>

      <div v-if="!isSession">
        <div class="mb-1.5 flex items-center justify-between">
          <span class="text-sm font-medium text-ink">Saved port mappings</span>
          <div class="flex gap-2">
            <button
              type="button"
              class="no-drag rounded-lg border border-line-strong px-2.5 py-1 text-xs font-medium text-ink-muted transition hover:border-brand/60 hover:text-brand"
              @click="addAPIForward"
            >
              + Kubernetes API
            </button>
            <button
              type="button"
              class="no-drag rounded-lg border border-line-strong px-2.5 py-1 text-xs font-medium text-ink-muted transition hover:border-brand/60 hover:text-brand"
              @click="addForward"
            >
              + Port
            </button>
          </div>
        </div>

        <div v-if="form.forwards.length" class="space-y-2">
          <div
            v-for="(row, index) in form.forwards"
            :key="index"
            class="rounded-xl border border-line bg-surface-2 p-2.5"
          >
            <div class="flex items-center gap-2">
              <input
                v-model="row.name"
                type="text"
                placeholder="What this is for"
                class="min-w-0 flex-1 rounded-lg border border-line bg-surface-1 px-2.5 py-1.5 text-xs text-ink outline-none transition placeholder:text-ink-faint focus:border-brand"
              />
              <button
                type="button"
                class="no-drag shrink-0 rounded-lg px-2 py-1.5 text-xs font-medium text-ink-faint transition hover:bg-bad/10 hover:text-bad"
                @click="removeForward(index)"
              >
                Remove
              </button>
            </div>
            <div class="mt-2 grid gap-3 sm:grid-cols-[auto_1fr]">
              <div>
              <label :for="`local-port-${index}`" class="block text-xs text-ink-muted">On this device</label>
              <span class="font-mono text-xs">127.0.0.1:</span>
              <input
                :id="`local-port-${index}`"
                v-model="row.localPort"
                type="number"
                min="1"
                max="65535"
                placeholder="16443"
                class="w-24 rounded-lg border border-line bg-surface-1 px-2.5 py-1.5 font-mono text-xs text-ink outline-none transition placeholder:text-ink-faint focus:border-brand"
              />
              </div>
              <div>
              <span class="block text-xs text-ink-muted">Destination from the SSH server</span>
              <div class="flex items-center gap-1">
              <input
                aria-label="Destination host"
                v-model="row.remoteHost"
                type="text"
                placeholder="localhost"
                spellcheck="false"
                class="min-w-0 flex-1 rounded-lg border border-line bg-surface-1 px-2.5 py-1.5 font-mono text-xs text-ink outline-none transition placeholder:text-ink-faint focus:border-brand"
              />
              <span class="shrink-0 text-xs text-ink-faint">:</span>
              <input
                aria-label="Destination port"
                v-model="row.remotePort"
                type="number"
                min="1"
                max="65535"
                placeholder="6443"
                class="w-24 rounded-lg border border-line bg-surface-1 px-2.5 py-1.5 font-mono text-xs text-ink outline-none transition placeholder:text-ink-faint focus:border-brand"
              />
              </div>
              </div>
            </div>
          </div>
        </div>

        <p v-else class="rounded-xl border border-dashed border-line px-3 py-4 text-center text-xs text-ink-muted">
          No local ports are configured. Add a port mapping if you need to reach a service through this tunnel.
        </p>

        <p class="mt-1.5 text-xs leading-relaxed text-ink-muted">
          In the destination field, <span class="font-mono">localhost</span> means the SSH server itself.
        </p>
      </div>

      <div id="ssh-security-settings" class="space-y-3 rounded-xl border border-line bg-surface-2 p-4">
        <div>
          <h3 class="text-sm font-semibold text-ink">SSH security</h3>
          <p class="mt-1 text-xs leading-relaxed text-ink-muted">
            Choose whether to allow standard SSH when the server does not support Post-Quantum key exchange.
            Changes take effect the next time you connect.
          </p>
        </div>
        <label class="block text-sm font-medium text-ink" for="ssh-policy">Key exchange policy</label>
        <AppSelect id="ssh-policy" v-model="form.securityPolicy" aria-describedby="ssh-policy-help">
          <option v-for="opt in SSH_POLICY_OPTIONS" :key="opt.id" :value="opt.id">
            {{ opt.label }}
          </option>
        </AppSelect>
        <p id="ssh-policy-help" class="text-xs leading-relaxed text-ink-muted">{{ policyHelp.description }}</p>
        <p v-if="policyHelp.warn" class="rounded-xl border border-warn/30 bg-warn/10 px-3 py-2 text-xs text-warn">
          {{ policyHelp.warn }}
        </p>
        <p v-if="form.securityPolicy === 'require_pqc' && caps && !caps.pqcAvailable?.length" class="text-xs text-bad">
          This Tobiro build cannot offer Post-Quantum key exchange. This policy will block connections.
        </p>
        <div v-if="form.securityPolicy === 'custom'">
          <label class="mb-1.5 block text-sm font-medium text-ink" for="ssh-custom-kex">
            Key exchange algorithms
          </label>
          <textarea
            id="ssh-custom-kex"
            v-model="form.customKexText"
            rows="4"
            spellcheck="false"
            placeholder="mlkem768x25519-sha256&#10;curve25519-sha256"
            class="w-full rounded-xl border border-line bg-surface-2 px-3 py-2 font-mono text-xs text-ink outline-none transition placeholder:text-ink-faint focus:border-brand"
          />
          <p class="mt-1 text-xs text-ink-faint">One name per line or comma-separated.</p>
        </div>
        <details v-if="caps" class="text-xs leading-relaxed text-ink-muted">
          <summary class="no-drag cursor-pointer py-1 font-medium text-ink focus-visible:outline-2 focus-visible:outline-brand">
            What Tobiro supports on this device
          </summary>
          <p class="mt-1 break-words">
            Post-Quantum algorithms:
            <span class="font-mono">{{ caps.pqcAvailable?.join(', ') || 'None on this build' }}</span>
          </p>
          <p class="mt-1 break-words">{{ caps.engineName }} {{ caps.engineVersion }}</p>
          <p v-if="form.securityPolicy === 'custom'" class="mt-1 break-words">
            Supported list: <span class="font-mono">{{ caps.supportedKex?.join(', ') }}</span>
          </p>
          <p class="mt-1">To see what the server actually used, check Overview after connecting.</p>
        </details>
      </div>

      <div v-if="!isSession" class="space-y-3 rounded-xl border border-line bg-surface-2 p-4">
        <div class="flex items-start justify-between gap-4">
          <div>
            <h3 id="recovery-label" class="text-sm font-semibold text-ink">Reconnect automatically if disconnected</h3>
            <p aria-live="polite" class="mt-1 text-xs leading-relaxed text-ink-muted">
              {{ switching ? 'Saving…' : recoveryEnabled
                ? 'On. If this tunnel drops, Tobiro will try to reconnect. No restart needed.'
                : 'Off. If this tunnel drops, reconnect manually.' }}
            </p>
          </div>
          <button type="button" role="switch" aria-labelledby="recovery-label" :aria-checked="recoveryEnabled"
            :disabled="saving || switching" @click="toggleRecovery"
            class="no-drag inline-flex h-6 w-11 shrink-0 items-center rounded-full border border-line-strong px-0.5 focus-visible:outline-2 focus-visible:outline-brand disabled:opacity-50"
            :class="recoveryEnabled ? 'justify-end bg-brand' : 'justify-start bg-surface-1'">
            <span class="size-4 rounded-full" :class="recoveryEnabled ? 'bg-white' : 'bg-ink-muted'" />
          </button>
        </div>
        <p v-if="switchError" role="alert" class="text-xs text-bad">{{ switchError }}</p>
        <details>
          <summary class="no-drag cursor-pointer text-xs font-medium text-ink-muted">Advanced recovery settings</summary>
          <p class="my-2 text-xs text-ink-muted">Use Save tunnel to apply timing changes.</p>
        <div class="grid gap-3 sm:grid-cols-2">
          <label class="block text-xs text-ink-muted">
            Keepalive interval (seconds)
            <input v-model.number="form.recoveryKeepalive" type="number" min="5" max="300" class="mt-1 w-full rounded-xl border border-line bg-surface-1 px-3 py-2 text-sm text-ink" />
          </label>
          <label class="block text-xs text-ink-muted">
            Max missed keepalives
            <input v-model.number="form.recoveryMissed" type="number" min="1" max="20" class="mt-1 w-full rounded-xl border border-line bg-surface-1 px-3 py-2 text-sm text-ink" />
          </label>
          <label class="block text-xs text-ink-muted">
            Initial retry delay (seconds)
            <input v-model.number="form.recoveryInitial" type="number" min="1" max="300" class="mt-1 w-full rounded-xl border border-line bg-surface-1 px-3 py-2 text-sm text-ink" />
          </label>
          <label class="block text-xs text-ink-muted">
            Max retry delay (seconds)
            <input v-model.number="form.recoveryMax" type="number" min="1" max="600" class="mt-1 w-full rounded-xl border border-line bg-surface-1 px-3 py-2 text-sm text-ink" />
          </label>
        </div>
        </details>
      </div>

      <p v-if="error" class="rounded-xl bg-bad/10 px-3 py-2 text-sm text-bad">{{ error }}</p>
      <p v-else-if="note" class="text-xs text-ok">{{ note }}</p>

      <div class="flex items-center justify-end gap-2 border-t border-line pt-4">
        <button
          v-if="dirty"
          type="button"
          class="no-drag rounded-xl px-4 py-2 text-sm font-medium text-ink-muted transition hover:bg-ink/5 hover:text-ink"
          @click="revert"
        >
          Discard changes
        </button>
        <button
          type="submit"
          class="no-drag rounded-xl bg-brand px-4 py-2 text-sm font-semibold text-surface-1 transition hover:bg-brand-strong disabled:opacity-50"
          :disabled="switching || saving || !dirty"
        >
          {{ saving ? 'Saving…' : 'Save tunnel' }}
        </button>
      </div>
    </form>
  </section>
</template>
