<script setup lang="ts">
import { computed, nextTick, onMounted, onUnmounted, ref, watch } from 'vue'
import { RouterLink, useRoute, useRouter } from 'vue-router'

import { GetChangedHostKey, ListTailscaleDevices } from '@/api'
import type { domain, main } from '@/lib/bindings'
import BackButton from '@/components/BackButton.vue'
import ConnectDialog from '@/components/ConnectDialog.vue'
import ConnectionForm from '@/components/ConnectionForm.vue'
import ConnectionStatus from '@/components/ConnectionStatus.vue'
import CredentialForm from '@/components/CredentialForm.vue'
import DeleteConnectionDialog from '@/components/DeleteConnectionDialog.vue'
import DisconnectChainDialog from '@/components/DisconnectChainDialog.vue'
import ForwardList from '@/components/ForwardList.vue'
import HostKeyChangedDialog from '@/components/HostKeyChangedDialog.vue'
import ProviderIcon from '@/components/ProviderIcon.vue'
import SshConnectionSecurity from '@/components/SshConnectionSecurity.vue'
import SshTerminal from '@/components/SshTerminal.vue'
import TailscaleMachines from '@/components/TailscaleMachines.vue'
import TunnelSettings from '@/components/TunnelSettings.vue'
import { isSSHFamily, isSSHSession, isSSHTunnel } from '@/lib/sshKind'
import { connectionId, connectionTreeParentId, descendants, findNode, forest } from '@/lib/chain'
import {
  accountToConnectWith,
  canConnect,
  connectionCredentials,
  errorMessage,
  formatDuration,
  isActive,
} from '@/lib/state'
import { displayTags, normaliseStoredTags } from '@/lib/tags'
import { useConnectionsStore } from '@/stores/connections'
import { useFillShortcutStore } from '@/stores/fillShortcut'
import { useSessionsStore } from '@/stores/sessions'

const props = defineProps<{ id: string }>()

const route = useRoute()
const router = useRouter()
const store = useConnectionsStore()
const sessions = useSessionsStore()
const fillShortcut = useFillShortcutStore()

const connection = computed(() => store.byId(props.id))
const credentials = computed(() =>
  connection.value ? connectionCredentials(connection.value) : [],
)

const section = ref<'overview' | 'terminal' | 'accounts' | 'settings'>('overview')
const isTailscale = computed(() => connection.value?.profile.provider === 'tailscale')
const isSSH = computed(() => isSSHFamily(connection.value?.profile.kind))
const isSession = computed(() => isSSHSession(connection.value?.profile.kind))
const isTunnel = computed(() => isSSHTunnel(connection.value?.profile.kind))
const sections = computed(() => [
  { id: 'overview' as const, label: 'Overview' },
  ...(isSession.value ? [{ id: 'terminal' as const, label: 'Terminal' }] : []),
  ...(!connection.value?.managesOwnAccount ? [{ id: 'accounts' as const, label: 'Accounts' }] : []),
  { id: 'settings' as const, label: 'Settings' },
])
const showEditForm = ref(false)

async function openSSHSecuritySettings() {
  section.value = 'settings'
  await nextTick()
  document.getElementById('ssh-security-settings')?.scrollIntoView({ block: 'center' })
  document.getElementById('ssh-policy')?.focus({ preventScroll: true })
}
const editForm = ref<InstanceType<typeof ConnectionForm> | null>(null)
const tunnelSettings = ref<InstanceType<typeof TunnelSettings> | null>(null)
const credentialForm = ref<InstanceType<typeof CredentialForm> | null>(null)
const editingCredential = ref<domain.CredentialView | null>(null)
const showCredentialForm = ref(false)
const showConnectDialog = ref(false)
const pendingDisconnect = ref(false)

// fromPeer explains why this page appeared on its own, for the cases where no
// dialog opens with it. Without it the window jumps somewhere unasked.
const fromPeer = ref(false)
const showDeleteDialog = ref(false)
const pageError = ref('')
const startup = ref<domain.StartupState | null>(null)
const startupBusy = ref(false)
const diagnosis = ref<domain.NetworkDiagnosis | null>(null)
const tailscaleDevices = ref<domain.TailscaleDevice[]>([])
const tailscaleDetail = ref('')
const tailscaleLoaded = ref(false)
const copiedSecretRef = ref('')
let copiedSecretTimer: number | undefined
let diagnosisPoll: number | undefined

function secretRefOf(credential: domain.CredentialView): string {
  return credential.secretRef || `tobiro/${credential.profileId}/${credential.id}`
}

async function copySecretRef(credential: domain.CredentialView) {
  const refText = secretRefOf(credential)
  try {
    await navigator.clipboard.writeText(refText)
    copiedSecretRef.value = credential.id
    if (copiedSecretTimer !== undefined) window.clearTimeout(copiedSecretTimer)
    copiedSecretTimer = window.setTimeout(() => {
      copiedSecretRef.value = ''
    }, 1500)
  } catch {
    // Ignore clipboard rejection; the reference is still shown in the row and tooltip.
  }
}

const state = computed(() => sessions.sessionFor(props.id)?.state ?? connection.value?.state ?? 'disconnected')
const session = computed(() => sessions.sessionFor(props.id) ?? connection.value?.session)
const active = computed(() => isActive(state.value))
const capabilities = computed(() => connection.value?.capabilities)

const activeAccount = computed(() => {
  const credentialId = session.value?.credentialId
  if (!credentialId || !connection.value) return null
  return credentials.value.find((c) => c.id === credentialId) ?? null
})

const endpoint = computed(() => connection.value?.endpoint ?? '')

const profileTags = computed(() => {
  const p = connection.value?.profile
  if (!p) return []
  return displayTags(p.name, p.tags)
})
const hasCustomTags = computed(() => {
  const p = connection.value?.profile
  return p ? normaliseStoredTags(p.tags).length > 0 : false
})

function filterDashboardByTag(key: string, value: string) {
  router.push({ name: 'dashboard', query: { q: `${key}=${value}` } })
}

const forwards = computed(() => session.value?.forwards ?? [])

const tunnelRecovery = computed(() => session.value?.tunnelRecovery ?? null)
const showTunnelRecovery = computed(
  () =>
    isTunnel.value &&
    (state.value === 'recovering' ||
      state.value === 'recovery_waiting' ||
      state.value === 'recovery_blocked' ||
      state.value === 'degraded'),
)
const recoveryRetryBusy = ref(false)

function formatRetryAt(iso: string | undefined): string {
  if (!iso) return ''
  const at = new Date(iso).getTime()
  if (Number.isNaN(at)) return ''
  const delta = Math.max(0, Math.ceil((at - Date.now()) / 1000))
  if (delta <= 0) return 'now'
  return `in ${delta}s`
}

async function retryRecoveryNow() {
  recoveryRetryBusy.value = true
  try {
    await sessions.retryTunnelRecovery(props.id)
  } finally {
    recoveryRetryBusy.value = false
  }
}

const hostKeyChange = ref<domain.HostKeyChange | null>(null)
const showHostKeyReview = ref(false)

watch(
  [() => props.id, state, isSSH],
  async ([id, current, ssh]) => {
    if (!ssh || current !== 'failed') {
      hostKeyChange.value = null
      showHostKeyReview.value = false
      return
    }
    try {
      hostKeyChange.value = await GetChangedHostKey(id)
    } catch {
      hostKeyChange.value = null
    }
  },
  { immediate: true },
)

function hostKeyReplaced() {
  showHostKeyReview.value = false
  hostKeyChange.value = null
  if (connection.value) requestConnect(connection.value)
}

/** The connection this one is reached through, with its live state. */
const requires = computed(() => connection.value?.requires ?? null)
const jumpHost = computed(() => connection.value?.jumpHost ?? null)
const jumpHostState = computed(() => {
  const hop = jumpHost.value
  if (!hop) return 'disconnected'
  return sessions.sessionFor(hop.profileId)?.state ?? hop.state ?? 'disconnected'
})
const requiresState = computed(() => {
  const needed = requires.value
  if (!needed) return 'disconnected'
  return sessions.sessionFor(needed.profileId)?.state ?? needed.state ?? 'disconnected'
})

const activeDependents = computed(() => {
  const node = findNode(
    forest(store.connections, connectionId, connectionTreeParentId),
    props.id,
    connectionId,
  )
  if (!node) return []
  return descendants(node).filter((child) =>
    isActive(sessions.sessionFor(child.profile.id)?.state ?? child.state),
  )
})

function requestDisconnect() {
  if (activeDependents.value.length > 0) {
    pendingDisconnect.value = true
    return
  }
  void sessions.disconnect(props.id, isSession.value)
}

function confirmDisconnectAll() {
  pendingDisconnect.value = false
  void sessions.disconnect(props.id, isSession.value)
}

/**
 * Whether the saved port map has moved on from the running one.
 *
 * A live tunnel keeps the ports it bound at connect time, so saving an edit
 * while connected leaves the two disagreeing until the next connect. The list
 * shows what is actually bound; this says why it may not be what was just typed.
 */
const forwardsPending = computed(() => {
  if (!isSSH.value || state.value !== 'connected') return false
  const saved = connection.value?.profile.ssh?.forwards ?? []
  const shape = (list: readonly domain.PortForward[]) =>
    list.map((f) => `${f.localPort}:${f.remoteHost}:${f.remotePort}`).join(' ')
  return shape(saved) !== shape(forwards.value)
})

const connectable = computed(() => {
  const target = connection.value
  return target ? canConnect(target) : false
})

const needsSSHServerConfig = computed(() => {
  const p = connection.value?.profile
  if (!p || !isSSH.value) return false
  return !String(p.host ?? '').trim() || !String(p.ssh?.user ?? '').trim()
})

function openSettingsTab() {
  section.value = 'settings'
}

function openCredentialForm(credential: domain.CredentialView | null) {
  editingCredential.value = credential
  showCredentialForm.value = true
}

async function saveCredential(input: domain.CredentialInput) {
  try {
    if (editingCredential.value) {
      await store.updateCredential(editingCredential.value.id, input)
    } else {
      await store.addCredential(props.id, input)
    }
    showCredentialForm.value = false
    editingCredential.value = null
  } catch (err) {
    credentialForm.value?.fail(errorMessage(err, 'Could not save the account'))
  }
}

async function saveConnection(input: domain.ProfileInput) {
  try {
    await store.updateConnection(props.id, input)
    showEditForm.value = false
  } catch (err) {
    editForm.value?.fail(errorMessage(err, 'Could not save the connection'))
  }
}

async function saveTunnel(input: domain.TunnelInput) {
  try {
    await store.saveTunnel(props.id, input)
    tunnelSettings.value?.done()
  } catch (err) {
    tunnelSettings.value?.fail(
      errorMessage(err, isSession.value ? 'Could not save SSH settings' : 'Could not save the tunnel'),
    )
  }
}

async function removeCredential(credential: domain.CredentialView) {
  pageError.value = ''
  try {
    await store.removeCredential(credential.id)
  } catch (err) {
    pageError.value = errorMessage(err, 'Could not delete the account')
  }
}

async function deleteConnection() {
  pageError.value = ''
  try {
    await store.removeConnection(props.id)
    showDeleteDialog.value = false
    await router.push({ name: 'dashboard' })
  } catch (err) {
    pageError.value = errorMessage(err, 'Could not delete the connection')
  }
}

function deleteDependents() {
  if (!connection.value) return []
  return store.connections
    .filter((c) => c.profile.requires === connection.value!.profile.id)
    .map((c) => ({ name: c.profile.name }))
}

function requestConnect(target: main.ConnectionView) {
  sessions.clearError(props.id)
  const account = accountToConnectWith(target)
  if (account === null) {
    showConnectDialog.value = true
    return
  }
  void sessions.connect(props.id, account)
}

async function confirmConnect(credentialId: string) {
  showConnectDialog.value = false
  await sessions.connect(props.id, credentialId)
  await store.refresh()
}

function requestOpenNative(target: main.ConnectionView) {
  sessions.clearError(props.id)
  void sessions.openNativeClient(props.id, '')
}

async function loadStartup() {
  if (!connection.value?.capabilities.canControlStartup) {
    startup.value = null
    return
  }
  try {
    startup.value = await store.clientStartup(props.id)
  } catch (err) {
    pageError.value = errorMessage(err, 'Could not read start-at-login')
  }
}

async function toggleStartup(enabled: boolean) {
  startupBusy.value = true
  pageError.value = ''
  try {
    startup.value = await store.setClientStartup(props.id, enabled)
  } catch (err) {
    pageError.value = errorMessage(err, 'Could not change start-at-login')
    await loadStartup()
  } finally {
    startupBusy.value = false
  }
}

/**
 * Honours a request from another Biebie application, which arrives as
 * `?connect=1` after App.vue collects it from Go.
 *
 * The connection is opened and armed, not started. The intent came from outside
 * this application, so the click that raises a tunnel stays here — and the
 * account chooser only appears when there is actually an account to choose,
 * rather than as a dialog with nothing in it.
 */
watch(
  [() => route.query.connect, connection],
  ([asked, target]) => {
    if (!asked || !target) return

    // Cleared straight away, so reloading the view or navigating back does not
    // reopen a dialog the user has already dismissed.
    void router.replace({ name: 'connection', params: { id: props.id } })
    fromPeer.value = true

    if (isActive(state.value)) return
    if (!target.capabilities.canConnect) return
    if (!target.capabilities.supportsPassword) return
    if (connectionCredentials(target).length === 0) return
    showConnectDialog.value = true
  },
  { immediate: true },
)

watch(() => props.id, () => {
  fromPeer.value = false
  section.value = 'overview'
  showEditForm.value = false
  showCredentialForm.value = false
  showDeleteDialog.value = false
  pageError.value = ''
  tailscaleDevices.value = []
  tailscaleDetail.value = ''
  tailscaleLoaded.value = false
  void sessions.rememberNativeFillProfile(props.id)
  void loadStartup()
  void loadDiagnosis()
  void loadTailscaleDevices()
})

watch(state, () => {
  void loadDiagnosis()
  void loadTailscaleDevices()
})

async function loadTailscaleDevices() {
  if (!isTailscale.value || state.value !== 'connected') {
    tailscaleDevices.value = []
    tailscaleDetail.value = ''
    tailscaleLoaded.value = false
    return
  }
  try {
    const result = await ListTailscaleDevices(props.id)
    if (!isTailscale.value || state.value !== 'connected') return
    tailscaleDevices.value = result.devices ?? []
    tailscaleDetail.value = result.devices?.length ? '' : result.detail
    tailscaleLoaded.value = true
  } catch (err) {
    tailscaleDevices.value = []
    tailscaleDetail.value = errorMessage(err)
    tailscaleLoaded.value = true
  }
}

async function loadDiagnosis() {
  if (state.value !== 'connected') {
    diagnosis.value = null
    return
  }
  try {
    const result = await store.networkDiagnosis(props.id)
    diagnosis.value = result.known ? result : null
  } catch {
    diagnosis.value = null
  }
}

onMounted(() => {
  void loadStartup()
  void loadDiagnosis()
  void loadTailscaleDevices()
  diagnosisPoll = window.setInterval(() => {
    if (state.value === 'connected') {
      void loadDiagnosis()
      void loadTailscaleDevices()
    }
  }, 8_000)
})

onUnmounted(() => {
  if (diagnosisPoll !== undefined) window.clearInterval(diagnosisPoll)
  if (copiedSecretTimer !== undefined) window.clearTimeout(copiedSecretTimer)
})

</script>

<template>
  <div v-if="!connection" class="py-20 text-center">
    <p class="text-ink-muted">This connection no longer exists.</p>
    <RouterLink :to="{ name: 'dashboard' }" class="back-link mt-3">
      Back to connections
    </RouterLink>
  </div>

  <div v-else class="mx-auto w-full max-w-5xl space-y-5">

    <!--
      Says why the window came forward on its own. It stays until the connection
      is up, because until then the request has not been acted on and the notice
      is still the explanation for what the user is looking at.
    -->
    <p
      v-if="fromPeer && !active"
      class="flex items-start gap-2 rounded-xl border border-brand/30 bg-brand/10 px-4 py-3 text-sm text-ink"
    >
      <span aria-hidden="true">&rarr;</span>
      <span>Another Biebie app asked to connect this.</span>
    </p>

    <!-- Overview -->
    <section class="rounded-2xl border border-line bg-surface-1 p-6">
      <div class="flex flex-wrap items-start justify-between gap-4">
        <div class="flex min-w-0 items-start gap-4">
          <BackButton :to="{ name: 'dashboard' }" />
          <ProviderIcon
            v-if="!isSSH"
            :provider="connection.profile.provider"
          />
          <div class="min-w-0">
            <div class="flex flex-wrap items-center gap-2">
              <h1 class="text-xl font-bold text-ink">{{ connection.profile.name }}</h1>
              <span
                v-if="connection.profile.group"
                class="rounded-full bg-surface-2 px-2.5 py-0.5 text-xs text-ink-muted"
                :title="
                  connection.hidden
                    ? 'This group is hidden from the connection list'
                    : 'Connection group'
                "
              >
                {{ connection.profile.group }}{{ connection.hidden ? ' · hidden' : '' }}
              </span>
            </div>
            <p class="mt-0.5 text-sm text-ink-muted">{{ connection.providerName }}</p>
            <p class="mt-0.5 break-all font-mono text-xs text-ink-muted">{{ endpoint }}</p>
          </div>
        </div>

        <div class="flex flex-wrap items-center gap-2">
          <ConnectionStatus :state="state" class="mr-2" />
          <button
            v-if="(active && capabilities?.canDisconnect) || (isSession && sessions.isBusy(id))"
            type="button"
            class="no-drag rounded-xl border border-line-strong px-4 py-2 text-sm font-medium text-ink transition hover:border-bad/60 hover:text-bad disabled:opacity-50"
            :disabled="sessions.isBusy(id) && !isSession"
            @click="requestDisconnect"
          >
            {{ isSession && sessions.isBusy(id) ? 'Cancel connection' : activeDependents.length ? 'Disconnect all' : 'Disconnect' }}
          </button>
          <button
            v-else-if="!active && connectable"
            type="button"
            class="no-drag rounded-xl bg-brand px-4 py-2 text-sm font-semibold text-surface-1 transition hover:bg-brand-strong disabled:opacity-50"
            :disabled="sessions.isBusy(id)"
            @click="requestConnect(connection)"
          >
            Connect
          </button>
          <button
            v-if="capabilities?.canOpenNativeClient"
            type="button"
            class="no-drag rounded-xl border border-line-strong px-4 py-2 text-sm font-medium text-ink transition hover:border-brand/60 hover:text-brand"
            @click="requestOpenNative(connection)"
          >
            {{ capabilities.nativeClientLabel || (connection.profile.provider === 'forcepoint' ? 'Open Forcepoint' : 'Open client') }}
          </button>
          <p
            v-if="capabilities?.canFillNativeLogin"
            class="w-full text-xs text-ink-muted"
          >
            Press {{ fillShortcut.display }} in the login window to fill it.
          </p>
          <button
            type="button"
            class="no-drag rounded-xl border px-4 py-2 text-sm font-medium transition disabled:cursor-not-allowed disabled:opacity-40"
            :class="
              active
                ? 'border-line text-ink-faint'
                : 'border-bad/30 bg-bad/10 text-bad hover:border-bad/60 hover:bg-bad/20'
            "
            :disabled="active"
            :title="active ? 'Disconnect before deleting this connection' : 'Delete this connection'"
            @click="showDeleteDialog = true"
          >
            Delete
          </button>
        </div>
      </div>

    </section>

    <nav class="flex gap-1 border-b border-line" aria-label="Connection sections">
      <button
        v-for="item in sections"
        :key="item.id"
        type="button"
        :aria-pressed="section === item.id"
        class="no-drag rounded-t-lg border-b-2 px-4 py-3 text-sm font-semibold transition focus-visible:outline-2 focus-visible:outline-brand"
        :class="section === item.id ? 'border-brand text-brand' : 'border-transparent text-ink-muted hover:bg-surface-2 hover:text-ink'"
        @click="section = item.id"
      >{{ item.label }}</button>
    </nav>

    <section v-show="section === 'overview'" aria-label="Connection overview" class="rounded-2xl border border-line bg-surface-1 p-6">
      <p
        v-if="needsSSHServerConfig"
        class="mb-4 flex flex-wrap items-center justify-between gap-3 rounded-xl border border-warn/30 bg-warn/10 px-4 py-3 text-sm text-ink"
      >
        <span>Set the SSH server and username first.</span>
        <button type="button" class="no-drag rounded-lg bg-brand px-3 py-1.5 text-xs font-semibold text-surface-1" @click="openSettingsTab">
          Open Settings
        </button>
      </p>
      <h2 class="text-base font-semibold text-ink">Current session</h2>
      <p v-if="!active && !isSSH" class="mt-2 text-sm text-ink-muted">Not connected.</p>
      <p v-else-if="session?.detail" class="mt-2 text-sm text-ink-muted">{{ session.detail }}</p>
      <div
        v-if="showTunnelRecovery"
        class="mt-4 rounded-xl border border-line bg-surface-2 px-4 py-3 text-sm text-ink"
      >
        <p class="font-semibold">Tunnel auto recovery</p>
        <p v-if="tunnelRecovery?.dependencyDetail" class="mt-1 text-ink-muted">
          {{ tunnelRecovery.dependencyDetail }}
        </p>
        <p v-else-if="tunnelRecovery?.blockedReason" class="mt-1 text-bad">
          {{ tunnelRecovery.blockedReason }}
        </p>
        <p v-else-if="session?.detail" class="mt-1 text-ink-muted">{{ session.detail }}</p>
        <dl class="mt-3 grid gap-2 text-xs text-ink-muted sm:grid-cols-2">
          <div v-if="tunnelRecovery?.attempt">
            <dt class="text-ink-faint">Attempt</dt>
            <dd class="mt-0.5 font-mono text-ink">{{ tunnelRecovery.attempt }}</dd>
          </div>
          <div v-if="tunnelRecovery?.nextRetryAt">
            <dt class="text-ink-faint">Next retry</dt>
            <dd class="mt-0.5 text-ink">{{ formatRetryAt(tunnelRecovery.nextRetryAt) }}</dd>
          </div>
          <div v-if="tunnelRecovery?.lastDisconnect">
            <dt class="text-ink-faint">Last loss</dt>
            <dd class="mt-0.5 text-ink">{{ tunnelRecovery.lastDisconnect }}</dd>
          </div>
        </dl>
        <div class="mt-3 flex flex-wrap gap-2">
          <button
            v-if="state === 'recovery_blocked' || state === 'recovery_waiting'"
            type="button"
            class="no-drag rounded-lg bg-brand px-3 py-1.5 text-xs font-semibold text-surface-1 disabled:opacity-50"
            :disabled="recoveryRetryBusy || sessions.isBusy(id)"
            @click="retryRecoveryNow"
          >
            Retry now
          </button>
          <button
            type="button"
            class="no-drag rounded-lg border border-line px-3 py-1.5 text-xs font-semibold text-ink"
            :disabled="sessions.isBusy(id)"
            @click="requestDisconnect"
          >
            Stop recovery
          </button>
        </div>
      </div>
      <SshConnectionSecurity
        v-if="isSSH"
        :interactive="isSession"
        :security="session?.sshSecurity"
        :state="state"
        :saved-policy="connection.profile.ssh?.security?.policy"
        @settings="openSSHSecuritySettings"
      />
      <!-- The order this connection has to be reached in. It is shown whatever
           the state, because it is the answer to "why did Connect start
           something else". -->
      <div
        v-if="requires"
        class="mt-5 flex items-start gap-3 rounded-xl border border-line bg-surface-2 px-4 py-3"
      >
        <div class="min-w-0 flex-1">
          <p class="text-xs text-ink-faint">Reached through</p>
          <RouterLink
            :to="{ name: 'connection', params: { id: requires.profileId } }"
            class="no-drag text-sm font-medium text-ink underline-offset-2 transition hover:text-brand hover:underline"
          >
            {{ requires.name }}
          </RouterLink>
        </div>
        <ConnectionStatus :state="requiresState" />
      </div>

      <div
        v-if="jumpHost"
        class="mt-5 flex items-start gap-3 rounded-xl border border-line bg-surface-2 px-4 py-3"
      >
        <div class="min-w-0 flex-1">
          <p class="text-xs text-ink-faint">Jump host</p>
          <RouterLink
            :to="{ name: 'connection', params: { id: jumpHost.profileId } }"
            class="no-drag text-sm font-medium text-ink underline-offset-2 transition hover:text-brand hover:underline"
          >
            {{ jumpHost.name }}
          </RouterLink>
        </div>
        <ConnectionStatus :state="jumpHostState" />
      </div>

      <dl v-if="state === 'connected'" class="mt-6 grid gap-4 border-t border-line pt-5 sm:grid-cols-4">
        <div>
          <dt class="text-xs text-ink-faint">Account</dt>
          <dd class="mt-1 text-sm text-ink">
            {{
              connection.managesOwnAccount
                ? (session?.identity || 'This machine')
                : (activeAccount?.label ?? 'Signed in via vendor client')
            }}
          </dd>
          <dd
            v-if="!connection.managesOwnAccount && activeAccount?.username && activeAccount.username !== activeAccount.label"
            class="font-mono text-xs text-ink-faint"
          >
            {{ activeAccount.username }}
          </dd>
        </div>
        <div v-if="isSession">
          <dt class="text-xs text-ink-faint">Remote SSH endpoint</dt>
          <dd class="mt-1 break-all font-mono text-sm text-ink">{{ session?.sshSecurity?.remoteEndpoint || 'Unknown' }}</dd>
        </div>
        <div v-else>
          <dt class="text-xs text-ink-faint">{{ isSSH ? 'Listening on' : 'Assigned IP' }}</dt>
          <dd class="mt-1 font-mono text-sm text-ink">{{ session?.assignedIp || '—' }}</dd>
        </div>
        <div v-if="!isSession">
          <dt class="text-xs text-ink-faint">Interface</dt>
          <dd class="mt-1 font-mono text-sm text-ink">{{ session?.interface || '—' }}</dd>
        </div>
        <div>
          <dt class="text-xs text-ink-faint">Duration</dt>
          <dd class="mt-1 font-mono text-sm text-ink">
            {{ formatDuration(sessions.durationFor(id)) }}
          </dd>
        </div>
      </dl>

      <div v-if="!isSession && state === 'connected' && forwards.length" class="mt-5 border-t border-line pt-5">
        <p class="mb-2 text-xs font-medium text-ink-faint">Forwarded ports</p>
        <ForwardList v-if="isTunnel" :forwards="forwards" :server="connection.profile.host" />

        <!-- Editing a live tunnel is allowed, so what was saved can differ from
             what is bound. Saying so is the difference between a puzzling list
             and one the engineer knows to expect. -->
        <p
          v-if="forwardsPending"
          class="mt-2 rounded-xl border border-brand/30 bg-brand/10 px-3 py-2 text-xs leading-relaxed text-ink"
        >
          Edited since connecting — reconnect to apply.
        </p>
      </div>

      <div
        v-if="state === 'connected' && diagnosis"
        class="mt-5 rounded-xl border px-4 py-3"
        :class="
          diagnosis.capturesAllTraffic
            ? 'border-warn/40 bg-warn/10'
            : 'border-ok/30 bg-ok/10'
        "
      >
        <p
          class="text-sm font-semibold"
          :class="diagnosis.capturesAllTraffic ? 'text-warn' : 'text-ok'"
        >
          {{ diagnosis.summary }}
        </p>
        <p class="mt-1 text-xs leading-relaxed text-ink-muted">{{ diagnosis.detail }}</p>
      </div>

      <div class="mt-6 border-t border-line pt-5">
        <div class="flex items-center justify-between gap-3">
          <h2 class="text-sm font-semibold text-ink">Tags</h2>
          <button
            type="button"
            class="no-drag rounded-lg border border-line px-2.5 py-1 text-xs font-medium text-ink-muted transition hover:border-brand/50 hover:text-brand"
            @click="showEditForm = true"
          >
            {{ hasCustomTags ? 'Edit tags' : '+ Add tag' }}
          </button>
        </div>

        <div class="mt-3 flex flex-wrap items-center gap-2">
          <button
            v-for="tag in profileTags"
            :key="tag.key"
            type="button"
            class="group no-drag inline-flex max-w-full items-center overflow-hidden rounded-lg border border-line bg-surface-2 text-xs transition hover:border-brand/50"
            :title="`Filter connections by ${tag.key}=${tag.value}`"
            @click="filterDashboardByTag(tag.key, tag.value)"
          >
            <span class="shrink-0 border-r border-line bg-surface-3 px-2.5 py-1 font-mono text-[11px] font-medium text-ink-muted transition group-hover:text-brand">
              {{ tag.key }}
            </span>
            <span class="max-w-64 truncate px-2.5 py-1 font-medium text-ink">
              {{ tag.value || '—' }}
            </span>
          </button>
        </div>
      </div>
    </section>

    <TailscaleMachines
      v-if="isTailscale"
      v-show="section === 'overview'"
      :devices="tailscaleDevices"
      :connected="state === 'connected'"
      :loaded="tailscaleLoaded"
      :detail="tailscaleDetail"
    />

    <!-- Accounts -->
    <section v-if="!connection.managesOwnAccount" v-show="section === 'accounts'" aria-label="Saved accounts" class="rounded-2xl border border-line bg-surface-1">
      <header class="flex flex-wrap items-center justify-between gap-3 border-b border-line px-6 py-4">
        <div>
          <h2 class="text-base font-semibold text-ink">Accounts</h2>
          <p v-if="isSSH" class="mt-0.5 text-xs text-ink-muted">The SSH username is set in Settings.</p>
        </div>
        <button
          type="button"
          class="no-drag rounded-xl border border-line-strong px-3.5 py-1.5 text-sm font-medium text-ink transition hover:border-brand/60 hover:text-brand"
          @click="openCredentialForm(null)"
        >
          + Add account
        </button>
      </header>

      <ul v-if="credentials.length" class="divide-y divide-line">
        <li
          v-for="credential in credentials"
          :key="credential.id"
          class="flex flex-wrap items-center gap-4 px-6 py-4"
        >
          <div class="min-w-0 flex-1">
            <p class="truncate font-medium text-ink">{{ credential.label }} <span v-if="credential.isDefault" class="ml-2 rounded bg-brand/10 px-2 py-0.5 text-xs font-normal text-brand">Default</span></p>
            <p class="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-ink-muted">
              <template v-if="!isSSH && credential.username">
                <span class="font-mono">{{ credential.username }}</span>
                <span aria-hidden="true">&middot;</span>
              </template>
              <span :class="credential.authMethod !== 'password' || credential.hasPassword ? 'text-ok' : 'text-warn'">
                {{ credential.authMethod === 'password' ? (credential.hasPassword ? 'Password saved in Keychain' : 'No password saved') : credential.authMethod === 'ssh_key' ? (credential.hasPassword ? 'SSH key · passphrase saved in Keychain' : 'SSH key') : credential.authMethod === 'ssh_key_password' ? (credential.hasLoginPassword ? 'SSH key + password saved in Keychain' : 'SSH key + password · password missing') : credential.authMethod }}
              </span>
            </p>
            <p v-if="credential.hasPassword" class="mt-1.5">
              <button
                type="button"
                class="no-drag inline-flex max-w-full items-center gap-2 rounded-lg border border-line/80 bg-surface-0/60 px-2.5 py-1 text-left text-[11px] text-ink-muted transition hover:border-line-strong hover:text-ink"
                :title="`Service: Tobiro · Account: ${secretRefOf(credential)}`"
                @click="copySecretRef(credential)"
              >
                <span class="truncate font-mono">{{ secretRefOf(credential) }}</span>
                <span
                  class="shrink-0 font-sans font-medium"
                  :class="copiedSecretRef === credential.id ? 'text-ok' : 'text-ink-faint'"
                >
                  {{ copiedSecretRef === credential.id ? 'Copied' : 'Copy' }}
                </span>
              </button>
            </p>
          </div>

          <div class="flex flex-wrap items-center gap-2">
            <div class="text-actions">
              <button
                v-if="!credential.isDefault"
                type="button"
                class="no-drag"
                @click="store.makeDefaultCredential(credential.id)"
              >
                Make default
              </button>
              <button type="button" class="no-drag" @click="openCredentialForm(credential)">
                Edit
              </button>
            </div>
            <button
              type="button"
              class="no-drag rounded-lg px-2.5 py-1.5 text-xs font-medium text-bad border border-bad/30 bg-bad/10 transition hover:border-bad/60 hover:bg-bad/20 focus-visible:outline-2 focus-visible:outline-offset-2 focus-visible:outline-bad"
              @click="removeCredential(credential)"
            >
              Delete
            </button>
          </div>
        </li>
      </ul>

      <!-- A tunnel with no account is not stuck: it falls back to the agent,
           which is how most engineers already reach these servers. -->
      <p v-else class="px-6 py-10 text-center text-sm text-ink-muted">
        {{
          isSSH
            ? 'No saved accounts — your SSH agent is used.'
            : 'No accounts yet. Add one to connect.'
        }}
      </p>
    </section>

    <section
      v-show="section === 'terminal' && isSession"
      aria-label="SSH terminal"
      class="rounded-2xl border border-line bg-surface-1 p-4"
    >
      <SshTerminal v-if="active && isSession && session" :key="session.id" :profile-id="id" :session-id="session.id" :generation="session.generation ?? 0" :active="state === 'connected'" />
      <p v-else class="text-sm text-ink-muted">Connect to open the remote terminal.</p>
    </section>

    <div v-show="section === 'settings'" class="space-y-5" aria-label="Connection settings">
      <section class="flex flex-wrap items-center justify-between gap-4 rounded-2xl border border-line bg-surface-1 p-6">
        <div>
          <h2 class="text-base font-semibold text-ink">Connection details</h2>
        </div>
        <button type="button" class="no-drag rounded-lg border border-line-strong px-4 py-2 text-sm font-medium text-ink hover:border-brand" @click="showEditForm = true">Edit details</button>
      </section>
      <TunnelSettings
        v-if="isSSH"
        :key="id"
        ref="tunnelSettings"
        :connection="connection"
        @save="saveTunnel"
      />
    <!-- Client detection. A tunnel is implemented in this application, so there
         is no installed client to have found or missed. -->
    <section v-if="!isSSH" class="rounded-2xl border border-line bg-surface-1 p-6">
      <h2 class="text-base font-semibold text-ink">Installed client</h2>
      <p v-if="capabilities?.notes" class="mt-2 text-xs leading-relaxed text-ink-muted">{{ capabilities.notes }}</p>
      <dl class="mt-4 grid gap-4 sm:grid-cols-3">
        <div>
          <dt class="text-xs text-ink-faint">Status</dt>
          <dd class="mt-1 text-sm" :class="connection.client.installed ? 'text-ok' : 'text-warn'">
            {{ connection.client.installed ? 'Detected' : 'Not found' }}
          </dd>
        </div>
        <div>
          <dt class="text-xs text-ink-faint">Version</dt>
          <dd class="mt-1 font-mono text-sm text-ink">{{ connection.client.version || '—' }}</dd>
        </div>
        <div>
          <dt class="text-xs text-ink-faint">Control</dt>
          <dd class="mt-1 text-sm text-ink">
            {{ capabilities?.canConnect ? 'Command line' : 'Native client' }}
          </dd>
        </div>
      </dl>
      <p v-if="connection.client.path" class="mt-4 truncate font-mono text-xs text-ink-faint">
        {{ connection.client.path }}
      </p>

      <div
        v-if="capabilities?.canControlStartup && startup"
        class="mt-5 flex items-center justify-between gap-4 rounded-xl border border-line bg-surface-2 px-4 py-3"
      >
        <div class="min-w-0">
          <p class="text-sm font-medium text-ink">Open at login</p>
          <p class="mt-0.5 text-xs leading-relaxed text-ink-muted">{{ startup.detail }}</p>
        </div>
        <button
          type="button"
          role="switch"
          :aria-checked="startup.enabled"
          :disabled="startupBusy"
          class="no-drag relative h-6 w-11 shrink-0 rounded-full transition disabled:opacity-50"
          :class="startup.enabled ? 'bg-brand' : 'bg-line-strong'"
          @click="toggleStartup(!startup.enabled)"
        >
          <span
            class="absolute top-0.5 left-0.5 h-5 w-5 rounded-full bg-white shadow transition"
            :class="startup.enabled ? 'translate-x-5' : 'translate-x-0'"
          />
        </button>
      </div>
    </section>

    <!-- Danger zone -->
    <section class="flex flex-wrap items-center justify-between gap-3 rounded-2xl border border-line bg-surface-1 px-6 py-4">
      <div>
        <h2 class="text-sm font-semibold text-ink">Delete connection</h2>
        <p class="mt-0.5 text-xs text-ink-muted">Also removes its accounts and passwords.</p>
      </div>
      <button
        type="button"
        class="no-drag rounded-xl px-4 py-2 text-sm font-medium text-bad border border-bad/30 bg-bad/10 transition hover:border-bad/60 hover:bg-bad/20 disabled:cursor-not-allowed disabled:opacity-40"
        :disabled="active"
        :title="active ? 'Disconnect before deleting this connection' : undefined"
        @click="showDeleteDialog = true"
      >
        Delete connection…
      </button>
    </section>

    </div>

    <p v-if="sessions.errorFor(id)" role="alert" class="rounded-xl bg-bad/10 px-4 py-3 text-sm text-bad">{{ sessions.errorFor(id) }}</p>
    <div
      v-if="hostKeyChange"
      class="flex flex-wrap items-center justify-between gap-3 rounded-xl border border-bad/40 bg-bad/10 px-4 py-3"
    >
      <p class="min-w-0 flex-1 text-sm text-ink">
        The host key for {{ hostKeyChange.host }} changed.
      </p>
      <button
        type="button"
        class="no-drag rounded-lg border border-bad/40 px-3 py-1.5 text-sm font-medium text-bad transition hover:border-bad/70 hover:bg-bad/20"
        @click="showHostKeyReview = true"
      >
        Review new host key…
      </button>
    </div>
    <p v-if="pageError" class="rounded-xl bg-bad/10 px-4 py-3 text-sm text-bad">{{ pageError }}</p>

    <ConnectionForm
      v-if="showEditForm"
      ref="editForm"
      :connection="connection"
      :providers="store.bootstrap?.providers ?? []"
      :groups="store.groupNames"
      :connections="store.connections"
      @close="showEditForm = false"
      @save="saveConnection"
    />

    <CredentialForm
      v-if="showCredentialForm"
      ref="credentialForm"
      :credential="editingCredential"
      :auth-methods="store.bootstrap?.authMethods ?? []"
      :kind="connection.profile.kind || 'vpn'"
      @close="showCredentialForm = false"
      @save="saveCredential"
    />

    <ConnectDialog
      v-if="showConnectDialog"
      :connection="connection"
      @close="showConnectDialog = false"
      @connect="confirmConnect"
    />

    <DisconnectChainDialog
      v-if="pendingDisconnect && connection"
      :parent-name="connection.profile.name"
      :dependents="activeDependents.map((c) => ({ name: c.profile.name }))"
      @close="pendingDisconnect = false"
      @confirm="confirmDisconnectAll"
    />

    <HostKeyChangedDialog
      v-if="showHostKeyReview && hostKeyChange"
      :change="hostKeyChange"
      @close="showHostKeyReview = false"
      @replaced="hostKeyReplaced"
    />

    <DeleteConnectionDialog
      v-if="showDeleteDialog && connection"
      :name="connection.profile.name"
      :dependents="deleteDependents()"
      @close="showDeleteDialog = false"
      @confirm="deleteConnection"
    />
  </div>
</template>
